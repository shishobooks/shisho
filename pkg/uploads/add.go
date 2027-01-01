package uploads

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// interruptedError is the reason a Book that was being added when Shisho
// stopped gives in the review.
const interruptedError = "Shisho stopped while this book was being added. Add it again."

// addError is a reason a Book couldn't be added, which the review shows.
// reconvert converts its files again once it's back in the review.
type addError struct {
	reason    string
	reconvert bool
}

func (e *addError) Error() string { return e.reason }

// Add adds every Book in the review, one at a time in the background,
// once every file has arrived and been checked and every question is
// answered. The matches the user takes are kept, to be applied as each
// Book is added; a File whose match isn't taken keeps its own metadata.
func (s *Service) Add(ctx context.Context, user *models.User, payload AddPayload) (UploadResponse, error) {
	if len(payload.Matches) > 0 {
		if err := identifyDenied(user); err != nil {
			return UploadResponse{}, err
		}
	}
	return s.changeAs(ctx, user, payload.ChangePayload, true, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		r, err := s.loadReview(ctx, tx, upload)
		if err != nil {
			return err
		}
		if r.questionsLeft() > 0 {
			return ErrQuestionsOpen
		}
		if !r.reviewReady() {
			return ErrNotReady
		}
		var ids []int
		for _, b := range r.books {
			if r.addable(b) {
				ids = append(ids, b.ID)
			}
		}
		if len(ids) == 0 {
			return ErrNothingReady
		}
		if err := s.takeMatches(ctx, tx, upload, payload.Matches); err != nil {
			return err
		}
		_, err = tx.NewUpdate().Model((*models.UploadBook)(nil)).
			Set("status = ?", models.UploadBookStatusQueued).
			Set("error = NULL").
			Set("updated_at = ?", s.now()).
			Where("id IN (?)", bun.List(ids)).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		upload.Reviewing = false
		if _, err := tx.NewUpdate().Model(upload).Column("reviewing").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		if _, running := s.adding.LoadOrStore(upload.ID, true); !running {
			uploadID := upload.ID
			s.background(func(ctx context.Context) { s.runAdder(ctx, uploadID) })
		}
		return nil
	})
}

// runAdder adds an Upload's queued Books one at a time until none is left.
func (s *Service) runAdder(ctx context.Context, uploadID int) {
	for {
		unlock := s.lock(uploadID)
		book := &models.UploadBook{}
		err := s.db.NewSelect().Model(book).
			Where("ub.upload_id = ?", uploadID).
			Where("ub.status = ?", models.UploadBookStatusQueued).
			Order("ub.id").
			Limit(1).
			Scan(ctx)
		if err != nil {
			s.adding.Delete(uploadID)
			unlock()
			if !isNoRows(err) && ctx.Err() == nil {
				logger.FromContext(ctx).Err(err).Error("failed to find the next uploaded book to add")
			}
			return
		}
		book.Status, book.UpdatedAt = models.UploadBookStatusAdding, s.now()
		_, err = s.db.NewUpdate().Model(book).Column("status", "updated_at").WherePK().Exec(ctx)
		upload := &models.Upload{ID: uploadID}
		if err == nil {
			err = s.db.NewSelect().Model(upload).WherePK().Scan(ctx)
		}
		unlock()
		if err != nil {
			s.adding.Delete(uploadID)
			logger.FromContext(ctx).Err(err).Error("failed to start adding an uploaded book")
			return
		}
		s.publish(upload)

		addErr := s.addBook(ctx, upload, book)
		if ctx.Err() != nil {
			// Shisho is stopping. The next start returns the Book to the
			// review.
			s.adding.Delete(uploadID)
			return
		}
		if addErr != nil {
			var reason *addError
			if !errors.As(addErr, &reason) {
				logger.FromContext(ctx).Err(addErr).Error("failed to add an uploaded book", logger.Data{"upload_book_id": book.ID})
				reason = &addError{reason: "Shisho couldn't add this book. The server log says why."}
			}
			if err := s.rollback(ctx, book, reason.reason); err != nil {
				logger.FromContext(ctx).Err(err).Error("failed to take back an uploaded book", logger.Data{"upload_book_id": book.ID})
			} else if reason.reconvert {
				if err := s.reconvert(ctx, upload, []int{book.ID}); err != nil && ctx.Err() == nil {
					logger.FromContext(ctx).Err(err).Error("failed to convert an uploaded book's files again", logger.Data{"upload_book_id": book.ID})
				}
			}
		}
		unlock = s.lock(uploadID)
		convert, err := s.placeWaiting(ctx, upload)
		if err != nil {
			logger.FromContext(ctx).Err(err).Error("failed to place uploaded files that waited for their book", logger.Data{"upload_book_id": book.ID})
		}
		if err := s.touch(ctx, s.db, upload, false); err != nil {
			logger.FromContext(ctx).Err(err).Error("failed to record activity on an upload")
		}
		unlock()
		s.publish(upload)
		if err := s.reconvert(ctx, upload, convert); err != nil && ctx.Err() == nil {
			logger.FromContext(ctx).Err(err).Error("failed to convert uploaded files that waited for their book", logger.Data{"upload_id": uploadID})
		}
	}
}

// placeWaiting gives a Book to the files that waited while their Book, or
// their folder's, was being added. It returns the Books that convertible
// ones joined, which the caller converts them for once it lets go of the
// Upload's lock, since they were checked for the Upload's own Library. The
// caller holds the lock.
func (s *Service) placeWaiting(ctx context.Context, upload *models.Upload) ([]int, error) {
	var waiting []int
	err := s.db.NewSelect().Model((*models.UploadFile)(nil)).Column("id").
		Where("uf.upload_id = ?", upload.ID).
		Where("uf.status = ?", models.UploadFileStatusReady).
		Where("uf.upload_book_id IS NULL").
		Scan(ctx, &waiting)
	if err != nil || len(waiting) == 0 {
		return nil, errors.WithStack(err)
	}
	if err := s.db.NewSelect().Model(upload).WherePK().Scan(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	// Nil for an owner since deactivated, whose files are still placed.
	user, err := s.uploadUser(ctx, upload)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		return s.regroup(ctx, tx, upload, user)
	}); err != nil {
		return nil, err
	}
	var convert []int
	err = s.db.NewSelect().Model((*models.UploadFile)(nil)).
		Distinct().Column("uf.upload_book_id").
		Where("uf.id IN (?)", bun.List(waiting)).
		Where("uf.convertible").
		Where("uf.upload_book_id IS NOT NULL").
		Scan(ctx, &convert)
	return convert, errors.WithStack(err)
}

// placement is one file a Book's file puts in its Library: the file
// itself, or what it was converted to and, when kept, its original.
type placement struct {
	held   string
	placed *string
	fileID *int
}

// audioPlan is one audiobook of a Book being added: its Tracks in play
// order, and the library File they join, when they join one.
type audioPlan struct {
	audiobook *models.UploadAudiobook
	tracks    []*models.UploadFile
	join      *models.File
	order     []string
}

// placements are the files f put, or puts, in a Library, the file a
// Book's File is made of first.
func (s *Service) placements(f *models.UploadFile) []placement {
	if f.ConvertedStorageID == nil {
		return []placement{{held: s.heldPath(f), placed: f.PlacedPath, fileID: f.FileID}}
	}
	return []placement{
		{held: s.convertedPath(*f.ConvertedStorageID), placed: f.PlacedPath, fileID: f.FileID},
		{held: s.heldPath(f), placed: f.OriginalPlacedPath, fileID: f.OriginalFileID},
	}
}

// addBook places one Book's files in its Library and imports them: in a
// folder of its own for a new Book, or with the files of the library's Book
// it goes to. Access, the destination, free space, and what Shisho asked
// about are checked again first, since any can have changed since the Book
// was reviewed.
func (s *Service) addBook(ctx context.Context, upload *models.Upload, book *models.UploadBook) error {
	user, err := auth.LoadUser(ctx, s.db, auth.LoadUserOptions{ID: &upload.UserID})
	if err != nil {
		if isNoRows(err) {
			return &addError{reason: "You can no longer add books."}
		}
		return err
	}
	if !user.HasPermission(models.ResourceUploads, models.OperationWrite) {
		return &addError{reason: "You can no longer add books."}
	}

	var files []*models.UploadFile
	err = s.db.NewSelect().Model(&files).
		Where("uf.upload_book_id = ?", book.ID).
		Where("uf.status = ?", models.UploadFileStatusReady).
		// Not copies left out, as leftOut says.
		Where("uf.copy_answer IS NULL OR uf.copy_answer != ? OR (uf.copy_of_file_id IS NULL AND uf.copy_of_upload_file_id IS NULL)", models.UploadCopyAnswerLeaveOut).
		Order("uf.position").
		Scan(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	if len(files) == 0 {
		return &addError{reason: "This book has no files left to add."}
	}
	mainFirst(files)

	if book.TargetBookID == nil && book.Answer != nil && *book.Answer == models.UploadBookAnswerExisting {
		// Deleted since it was chosen, which clears the choice.
		return s.targetGone(ctx, book, files)
	}
	var (
		lib    *models.Library
		target *models.Book
		root   string
	)
	if book.TargetBookID != nil {
		found, err := libraryBooks(ctx, s.db, []int{*book.TargetBookID})
		if err != nil {
			return err
		}
		target = found[*book.TargetBookID]
		if target == nil || target.Library == nil {
			return s.targetGone(ctx, book, files)
		}
		if !user.HasLibraryAccess(target.LibraryID) {
			// In a library the user lost, which the page says makes a new
			// Book of it.
			if err := s.clearTarget(ctx, s.db, book, files); err != nil {
				return err
			}
			target = nil
		}
	}
	if err := s.recheck(ctx, user, book, files); err != nil {
		return err
	}
	plans, err := s.audioPlans(ctx, upload, book, files)
	if err != nil {
		return err
	}

	if target != nil {
		lib = target.Library
	} else {
		var libPath *models.LibraryPath
		if lib, libPath, err = s.newBookDestination(ctx, user, book); err != nil {
			return err
		}
		root = libPath.Filepath
	}
	// What a file holds converted is its Library's converters' work, unless
	// the Book went to another Library just before it was queued.
	for _, f := range files {
		if !f.Convertible || (f.Supplement && f.ConvertedStorageID == nil) {
			continue
		}
		order, err := s.importer.UploadConverters(ctx, lib.ID, f.Name, s.heldPath(f))
		if err != nil {
			return err
		}
		if !slices.Equal(order, withOf(f).Order) || (len(order) == 0) != (f.ConvertedStorageID == nil) {
			return &addError{reason: "This book's files are converting again for its library. Add it once they're done.", reconvert: true}
		}
	}

	keep, err := s.keptOriginals(ctx, files)
	if err != nil {
		return err
	}
	var size int64
	for _, f := range files {
		if f.ConvertedStorageID == nil {
			size += f.Size
			continue
		}
		size += *f.ConvertedSize
		if keep[f.ID] {
			size += f.Size
		}
	}

	var folder, readFolderAs string
	if target != nil {
		if folder, root, err = targetFolder(target); err != nil {
			return err
		}
		readFolderAs = numberedAs(folder, target)
	}
	if reason := pathProblem(root); reason != nil {
		return &addError{reason: *reason}
	}
	if !sameDisk(s.dir(), root) {
		free, err := s.freeSpace(root)
		if err != nil {
			return err
		}
		if free-size < FreeSpaceReserve {
			return &addError{reason: "There isn't enough free space in the library folder for this book."}
		}
	}

	if target == nil {
		var release func()
		folder, readFolderAs, release, err = s.makeFolder(ctx, root, book, files)
		if err != nil {
			return err
		}
		defer release()
		book.Folder = &folder
		book.UpdatedAt = s.now()
		if _, err := s.db.NewUpdate().Model(book).Column("folder", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}

	// Each file is placed and imported before the next is placed, so a
	// file still to come is never in the folder an import looks through for
	// supplements. A converted file's original goes first, to be found
	// beside it as a Scan finds one.
	taken := map[string]bool{}
	bookID := 0
	if target != nil {
		bookID = target.ID
	}
	// Beside an existing Book's files, each name is claimed from Scans and
	// the monitor until the Book is added, since the folder isn't.
	var claims []func()
	defer func() {
		for _, release := range claims {
			release()
		}
	}()
	claim := func(path string) {
		if target != nil {
			claims = append(claims, s.importer.ClaimUploadFolder(path))
		}
	}
	addOne := func(f *models.UploadFile, opts ImportOptions) error {
		if target != nil {
			s.placing.Lock()
			defer s.placing.Unlock()
		}
		opts.ReadFolderAs = readFolderAs
		return s.addFile(ctx, f, folder, lib, target, keep[f.ID], taken, &bookID, claim, opts)
	}
	order := metadataOrder(user, book, detailsOrder(lib.CoverAspectRatio, detailsChoice(book.DetailsFileID, plans)))
	ebooks, audio, supplements, audioFirst := importOrder(files, plans, order)
	addEbooks := func() error {
		for _, f := range ebooks {
			if err := addOne(f, ImportOptions{}); err != nil {
				return err
			}
		}
		return nil
	}
	if !audioFirst {
		if err := addEbooks(); err != nil {
			return err
		}
	}
	var recordings []int
	if target != nil {
		for _, lf := range target.Files {
			if lf.FileRole == models.FileRoleMain && models.IsAudiobookFileType(lf.FileType) {
				recordings = append(recordings, lf.ID)
			}
		}
	}
	var groups [][]int
	for _, p := range audio {
		// Never a Track of another recording of the Book, nor of an
		// audiobook added before it.
		var own, trackIDs []int
		for _, f := range p.tracks {
			keepFiles := slices.DeleteFunc(slices.Clone(recordings), func(id int) bool { return slices.Contains(own, id) })
			if err := addOne(f, ImportOptions{KeepFileIDs: keepFiles, OneOfTracks: len(p.tracks) > 1}); err != nil {
				return err
			}
			if f.FileID != nil && !slices.Contains(own, *f.FileID) {
				own = append(own, *f.FileID)
			}
			if f.TrackID != nil {
				trackIDs = append(trackIDs, *f.TrackID)
			}
		}
		recordings = append(recordings, own...)
		groups = append(groups, trackIDs)
	}
	if audioFirst {
		if err := addEbooks(); err != nil {
			return err
		}
	}
	if len(groups) > 0 {
		if err := s.importer.ArrangeUploadedAudio(ctx, bookID, groups); err != nil {
			return err
		}
		if err := s.recordTrackFiles(ctx, files); err != nil {
			return err
		}
	}
	for _, f := range supplements {
		if err := addOne(f, ImportOptions{}); err != nil {
			return err
		}
	}
	if err := s.importer.OrganizeUploadedBook(ctx, bookID, lib.OrganizeFileStructure); err != nil {
		return err
	}
	joined := map[int]bool{}
	for _, p := range plans {
		if p.join == nil {
			continue
		}
		if err := s.joinTracks(ctx, p, lib, taken, claim); err != nil {
			return err
		}
		for _, f := range p.tracks {
			joined[f.ID] = true
		}
	}

	// The matches the user took, once the Book's files are in it and
	// organized, so a match that renames it organizes it again.
	outcomes, err := s.applyMatches(ctx, user, files, bookID, lib.CoverAspectRatio, upload.MatchesSkipped)
	if err != nil {
		return err
	}
	// Asked before the transaction, which holds the one connection.
	identifies, err := s.importer.IdentifiesInLibrary(ctx, lib.ID)
	if err != nil {
		return err
	}
	unlock := s.lock(upload.ID)
	defer unlock()
	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		now := s.now()
		book.Status, book.BookID, book.Error, book.UpdatedAt = models.UploadBookStatusAdded, &bookID, nil, now
		if _, err := tx.NewUpdate().Model(book).Column("status", "book_id", "error", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		ids := make([]int, len(files))
		for i, f := range files {
			ids[i] = f.ID
		}
		_, err := tx.NewUpdate().Model((*models.UploadFile)(nil)).
			Set("status = ?", models.UploadFileStatusAdded).
			Set("updated_at = ?", now).
			Where("id IN (?)", bun.List(ids)).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		if !identifies {
			// Nothing to choose, so nothing is listed.
			return nil
		}
		// An audiobook's choice is its first Track's in play order, as the
		// review has it.
		leads := map[int]bool{}
		for _, p := range plans {
			leads[p.tracks[0].ID] = true
		}
		return s.queueMetadata(ctx, tx, user, book, target == nil, files, leads, joined, outcomes, order)
	})
	if err != nil {
		return err
	}
	s.startFilling(upload.ID)
	for _, f := range files {
		if f.ConvertedStorageID != nil && !keep[f.ID] {
			s.removeHeld(f)
		}
	}
	return nil
}

// targetFolder is the folder files joining a library's Book go in, and the
// Library path it's in.
func targetFolder(target *models.Book) (folder, root string, err error) {
	place, err := placeOf(target)
	if err != nil {
		return "", "", err
	}
	// Never outside its Library's folders, as when one was removed from the
	// Library while its Books stay.
	if place.rootPath == "" {
		return "", "", &addError{reason: "This book isn't in any of its library's folders."}
	}
	return place.dir, place.rootPath, nil
}

// newBookDestination is the Library and Library path a new Book goes to,
// or the reason it can't go there.
func (s *Service) newBookDestination(ctx context.Context, user *models.User, book *models.UploadBook) (*models.Library, *models.LibraryPath, error) {
	if book.LibraryID == nil || book.LibraryPathID == nil {
		return nil, nil, &addError{reason: "Choose where this book goes."}
	}
	lib, libPath, err := s.destination(ctx, user, *book.LibraryID, *book.LibraryPathID)
	switch {
	case errors.Is(err, ErrNoLibraryAccess):
		return nil, nil, &addError{reason: "You can no longer add books to this library."}
	case errors.Is(err, ErrDestination):
		return nil, nil, &addError{reason: "This library folder is gone. Choose another."}
	case err != nil:
		return nil, nil, err
	}
	return lib, libPath, nil
}

// mainFirst sorts a Book's files main files first, so the Book is made of
// one, and a supplement is never in the folder an import looks through for
// them.
func mainFirst(files []*models.UploadFile) {
	slices.SortStableFunc(files, func(a, b *models.UploadFile) int {
		switch {
		case a.Supplement == b.Supplement:
			return 0
		case b.Supplement:
			return -1
		}
		return 1
	})
}

// keptOriginals are the converted files whose originals are kept beside
// what they were converted to: every one but those whose converter deletes
// originals.
func (s *Service) keptOriginals(ctx context.Context, files []*models.UploadFile) (map[int]bool, error) {
	keep := map[int]bool{}
	for _, f := range files {
		if f.ConvertedStorageID == nil {
			continue
		}
		deletes, err := s.importer.DeletesConvertedOriginals(ctx, withOf(f).By)
		if err != nil {
			return nil, err
		}
		if !deletes {
			keep[f.ID] = true
		}
	}
	return keep, nil
}

// importOrder is the order a Book's files are imported in: its ebooks and
// comics, and its audiobooks with each one's Tracks in the order they
// play, each in the Book's metadataOrder (order), then supplements. The
// first file imported names the Book, so audioFirst says an audiobook
// sets its details, and the audiobooks go before the ebooks. An audiobook
// whose Tracks join a library's File isn't among them: they join it once
// the Book is organized. files are main files first, as addBook sorts
// them.
func importOrder(files []*models.UploadFile, plans []audioPlan, order func(a, b *models.UploadFile) int) (ebooks []*models.UploadFile, audio []audioPlan, supplements []*models.UploadFile, audioFirst bool) {
	inAudio := map[int]bool{}
	for _, p := range plans {
		for _, f := range p.tracks {
			inAudio[f.ID] = true
		}
		if p.join == nil {
			audio = append(audio, p)
		}
	}
	for _, f := range files {
		switch {
		case f.Supplement:
			supplements = append(supplements, f)
		case !inAudio[f.ID]:
			ebooks = append(ebooks, f)
		}
	}
	slices.SortStableFunc(ebooks, order)
	slices.SortStableFunc(audio, func(a, b audioPlan) int { return order(a.tracks[0], b.tracks[0]) })
	audioFirst = len(audio) > 0 && (len(ebooks) == 0 || order(audio[0].tracks[0], ebooks[0]) < 0)
	return ebooks, audio, supplements, audioFirst
}

// placedPaths are where f goes in folder, and where its original goes
// beside it when keep is set: by its name made safe, numbered past the
// names taken by the Book's earlier files and, beside an existing Book's
// files, by what's there. A converted file takes the extension of what it
// was converted to, and a new Book keeps an audiobook's disc folders.
func (s *Service) placedPaths(ctx context.Context, f *models.UploadFile, folder string, existing, keep bool, taken map[string]bool) (final, original string, err error) {
	name := placedName(f)
	if f.ConvertedStorageID != nil {
		name = withExtension(name, *f.ConvertedStorageID)
	}
	if disc := discFolder(f); disc != "" && !existing {
		// A new Book keeps its audiobook's disc folders, which a Scan
		// reads as the Book's, so Tracks of the same name stay apart.
		name = disc + "/" + name
	}
	if final, err = s.freePath(ctx, folder, name, taken, existing); err != nil || !keep {
		return final, "", err
	}
	original, err = s.freePath(ctx, folder, placedName(f), taken, existing)
	return final, original, err
}

// addFile places one file of a Book, and its original when it's a
// converted file whose original is kept, and imports them into the Book
// bookID points at, which the first file makes when it's 0. claim protects
// each path from Scans until the Book is added.
func (s *Service) addFile(ctx context.Context, f *models.UploadFile, folder string, lib *models.Library, target *models.Book, keep bool, taken map[string]bool, bookID *int, claim func(string), opts ImportOptions) error {
	existing := target != nil
	final, original, err := s.placedPaths(ctx, f, folder, existing, keep, taken)
	if err != nil {
		return err
	}
	claim(final)
	columns := []string{"placed_path", "updated_at"}
	if keep {
		claim(original)
		f.OriginalPlacedPath = &original
		columns = append(columns, "original_placed_path")
	}
	f.PlacedPath, f.UpdatedAt = &final, s.now()
	if _, err := s.db.NewUpdate().Model(f).Column(columns...).WherePK().Exec(ctx); err != nil {
		return errors.WithStack(err)
	}
	if original != "" {
		if err := s.place(s.heldPath(f), original, existing); err != nil {
			s.unplaced(ctx, f, s.heldPath(f), &f.OriginalPlacedPath, "original_placed_path")
			return err
		}
	}
	held := s.heldPath(f)
	if f.ConvertedStorageID != nil {
		held = s.convertedPath(*f.ConvertedStorageID)
	}
	if err := s.place(held, final, existing); err != nil {
		s.unplaced(ctx, f, held, &f.PlacedPath, "placed_path")
		return err
	}
	// The held files' records go with them. An original deleted once
	// converted is held until the Book is added, so it can be taken back.
	removeInfo(held)
	if original != "" {
		removeInfo(s.heldPath(f))
	}

	if s.beforeImport != nil {
		s.beforeImport(final)
	}
	opts.IntoBookID, opts.Supplement = *bookID, f.Supplement
	fileID, importedBook, err := s.importer.ImportUpload(ctx, lib.ID, final, opts)
	if err != nil {
		return err
	}
	f.FileID, f.UpdatedAt = &fileID, s.now()
	if isAudio(f) {
		// The Track it became, so it's found again once its File is
		// combined, reordered, or organized.
		f.TrackID, err = s.trackAt(ctx, final)
		if err != nil {
			return err
		}
	}
	if _, err := s.db.NewUpdate().Model(f).Column("file_id", "track_id", "updated_at").WherePK().Exec(ctx); err != nil {
		return errors.WithStack(err)
	}
	if *bookID != 0 && importedBook != *bookID {
		return errors.Errorf("the files of upload file %d were imported as different books", f.ID)
	}
	*bookID = importedBook
	if original == "" {
		return nil
	}
	// Found beside its copy already, or recorded now, and kept by its File
	// so it's found again once organizing renames it.
	originalID, _, err := s.importer.ImportUpload(ctx, lib.ID, original, ImportOptions{IntoBookID: *bookID, Supplement: true})
	if err != nil {
		return err
	}
	f.OriginalFileID, f.UpdatedAt = &originalID, s.now()
	if _, err := s.db.NewUpdate().Model(f).Column("original_file_id", "updated_at").WherePK().Exec(ctx); err != nil {
		return errors.WithStack(err)
	}
	// So no Scan converts the original again. One deleted needs no record,
	// as a Scan keeps none.
	return s.importer.RecordUploadConversion(ctx, withOf(f).By, original, final)
}

// removeInfo deletes the record of a held file that's been placed.
func removeInfo(held string) {
	if err := os.Remove(held + ".info"); err != nil && !os.IsNotExist(err) {
		logger.New().Warn("failed to delete an uploaded file's record", logger.Data{"path": held + ".info", "error": err.Error()})
	}
}

// place moves a held file to final in a Library, by a hidden name first so
// it's never taken for a Book's file while partly copied. Beside an
// existing Book's files, the hidden name is claimed from Scans and the
// monitor until the move is done, as addBook claims the final one.
func (s *Service) place(held, final string, claim bool) error {
	temp := tempPath(final)
	if claim {
		defer s.importer.ClaimUploadFolder(temp)()
	}
	// A disc folder of the Book's own folder, claimed with it.
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return errors.WithStack(err)
	}
	if err := fileutils.MoveFile(held, temp); err != nil {
		return err
	}
	if err := fileutils.MoveNoReplace(temp, final); err != nil {
		// Taken meanwhile: what's there isn't this file, so it goes back
		// and nothing at final is taken back for it.
		if back := fileutils.MoveFile(temp, held); back != nil {
			return errors.Wrap(back, err.Error())
		}
		return err
	}
	return nil
}

// unplaced forgets where a file that went back to upload_dir unplaced was
// to go, so taking the Book back never removes what's there instead.
func (s *Service) unplaced(ctx context.Context, f *models.UploadFile, held string, path **string, column string) {
	if _, err := os.Stat(held); err != nil {
		return
	}
	*path, f.UpdatedAt = nil, s.now()
	if _, err := s.db.NewUpdate().Model(f).Column(column, "updated_at").WherePK().Exec(ctx); err != nil {
		logger.FromContext(ctx).Err(err).Error("failed to forget where an uploaded file was to go", logger.Data{"upload_file_id": f.ID})
	}
}

// freePath is the path a file named name takes in folder: numbered when an
// earlier file of the Book took the name or, in an existing Book's folder,
// a file there or a File has it.
func (s *Service) freePath(ctx context.Context, folder, name string, taken map[string]bool, existing bool) (string, error) {
	for range 1000 {
		candidate := uniqueName(name, taken)
		path := filepath.Join(folder, candidate)
		if !existing {
			return path, nil
		}
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			if _, err := os.Lstat(tempPath(path)); os.IsNotExist(err) {
				// Nor a File's or a Track's, as one gone from disk that no
				// Scan has removed yet.
				known, err := s.db.NewSelect().Model((*models.File)(nil)).Where("filepath = ?", path).Exists(ctx)
				if err != nil {
					return "", errors.WithStack(err)
				}
				if !known {
					known, err = s.db.NewSelect().Model((*models.FileTrack)(nil)).Where("filepath = ?", path).Exists(ctx)
					if err != nil {
						return "", errors.WithStack(err)
					}
				}
				if !known {
					return path, nil
				}
			}
		} else if err != nil {
			return "", errors.WithStack(err)
		}
	}
	return "", errors.Errorf("no free name for %q in %s", name, folder)
}

// recheck asks again, before a Book is added, what Shisho asked about it
// when it last looked: whether a library has its files or the Book itself
// now, as when another Upload or a Scan added them meanwhile. Something new
// keeps the Book in the review with a question to answer.
func (s *Service) recheck(ctx context.Context, user *models.User, book *models.UploadBook, files []*models.UploadFile) error {
	// What this Upload added itself is nothing new, as a Book split from
	// another, or a file chosen twice and added both times.
	var ownFiles, ownBooks []int
	err := s.db.NewSelect().Model((*models.UploadFile)(nil)).ColumnExpr("file_id").
		Where("upload_id = ?", book.UploadID).Where("file_id IS NOT NULL").
		UnionAll(s.db.NewSelect().Model((*models.UploadFile)(nil)).ColumnExpr("original_file_id").
			Where("upload_id = ?", book.UploadID).Where("original_file_id IS NOT NULL")).
		Scan(ctx, &ownFiles)
	if err != nil {
		return errors.WithStack(err)
	}
	err = s.db.NewSelect().Model((*models.UploadBook)(nil)).Column("book_id").
		Where("upload_id = ?", book.UploadID).Where("id != ?", book.ID).Where("book_id IS NOT NULL").
		Scan(ctx, &ownBooks)
	if err != nil {
		return errors.WithStack(err)
	}
	// A copy of a File the user lost access to may have another copy they
	// can still reach.
	lost, err := unreachableCopies(ctx, s.db, user, files)
	if err != nil {
		return err
	}
	copies := 0
	// An audiobook is a copy only when every Track is a copy of a Track of
	// one File.
	newAudio := map[int]bool{}
	for _, f := range files {
		if (f.CopyOfFileID != nil && !lost[*f.CopyOfFileID]) || f.Sha256 == nil {
			continue
		}
		found, err := findCopy(ctx, s.db, user, f.Size, *f.Sha256, ownFiles)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			continue
		}
		f.CopyOfFileID, f.CopyOfFileIDs, f.CopyAnswer, f.UpdatedAt = &found[0], found, nil, s.now()
		if _, err := s.db.NewUpdate().Model(f).Column("copy_of_file_id", "copy_of_file_ids", "copy_answer", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		if isAudio(f) && f.UploadAudiobookID != nil {
			newAudio[*f.UploadAudiobookID] = true
			continue
		}
		copies++
	}
	for id := range newAudio {
		var tracks []*models.UploadFile
		for _, f := range files {
			if isAudio(f) && f.UploadAudiobookID != nil && *f.UploadAudiobookID == id {
				tracks = append(tracks, f)
			}
		}
		if err := s.settleCopy(ctx, s.db, user, tracks, lost); err != nil {
			return err
		}
		if copyOfAll(tracks, lost) != 0 {
			copies++
		}
	}
	if copies > 0 {
		return &addError{reason: "A library has a copy of a file of this book now. Choose whether to add it."}
	}
	if book.TargetBookID != nil {
		return nil
	}
	match, err := findMatch(ctx, s.db, user, book, files, ownBooks)
	if err != nil {
		return err
	}
	if match == 0 || (book.MatchBookID != nil && *book.MatchBookID == match) {
		return nil
	}
	book.MatchBookID, book.Answer, book.UpdatedAt = &match, nil, s.now()
	if _, err := s.db.NewUpdate().Model(book).Column("match_book_id", "answer", "updated_at").WherePK().Exec(ctx); err != nil {
		return errors.WithStack(err)
	}
	return &addError{reason: "A library has this book now. Choose whether to add these files to it."}
}

// targetGone returns a Book whose library Book was deleted to the review,
// asking again where its files go.
func (s *Service) targetGone(ctx context.Context, book *models.UploadBook, files []*models.UploadFile) error {
	if err := s.clearTarget(ctx, s.db, book, files); err != nil {
		return err
	}
	return &addError{reason: "The book you chose to add these files to is gone, so they'll make a new book. To add them to another, use Move to another book."}
}

// clearTarget makes a Book a new one of files, no longer asked about or
// joining a library's Book.
func (s *Service) clearTarget(ctx context.Context, db bun.IDB, book *models.UploadBook, files []*models.UploadFile) error {
	book.TargetBookID, book.MatchBookID, book.Answer, book.UpdatedAt = nil, nil, nil, s.now()
	nameAfterFiles(book, files)
	_, err := db.NewUpdate().Model(book).Column("target_book_id", "match_book_id", "answer", "title", "authors", "updated_at").WherePK().Exec(ctx)
	return errors.WithStack(err)
}

// nameAfterFiles names a Book as a new Book of files is: after its first
// main file. One that was to join a library's Book had that Book's name.
func nameAfterFiles(book *models.UploadBook, files []*models.UploadFile) {
	for _, f := range files {
		if f.Supplement {
			continue
		}
		book.Title, book.Authors = fileTitle(f), f.Authors
		if isAudio(f) && f.UploadAudiobookID != nil {
			var tracks []*models.UploadFile
			for _, t := range files {
				if isAudio(t) && t.UploadAudiobookID != nil && *t.UploadAudiobookID == *f.UploadAudiobookID {
					tracks = append(tracks, t)
				}
			}
			book.Title = audiobookTitle(tracks, false)
		}
		if book.Authors == nil {
			book.Authors = models.StringList{}
		}
		return
	}
}

// makeFolder makes the Book's own folder in the Library path, named as an
// organized Book's folder is and never one that exists or a Book has, and
// claims it from Scans and the folder monitor until release is called.
// When the name had to be numbered, it also returns the name it would
// have had.
func (s *Service) makeFolder(ctx context.Context, root string, book *models.UploadBook, files []*models.UploadFile) (string, string, func(), error) {
	var release func()
	dir, readAs, err := s.freeFolder(ctx, root, book, files, func(dir string) (bool, error) {
		release = s.importer.ClaimUploadFolder(dir)
		if err := os.Mkdir(dir, 0o755); err != nil {
			release()
			if os.IsExist(err) {
				return false, nil
			}
			return false, errors.WithStack(err)
		}
		return true, nil
	})
	if err != nil {
		return "", "", nil, err
	}
	return dir, readAs, release, nil
}

// freeFolder is the folder in root a new Book of files gets: named as an
// organized Book's folder is, and numbered past one a Book has or take
// refuses, as one that exists. take is offered each free name in turn.
// When the name had to be numbered, it also returns the name it would
// have had.
func (s *Service) freeFolder(ctx context.Context, root string, book *models.UploadBook, files []*models.UploadFile, take func(dir string) (bool, error)) (string, string, error) {
	fileType := ""
	if files[0].FileType != nil {
		fileType = *files[0].FileType
	}
	base := fileutils.GenerateOrganizedFolderName(fileutils.OrganizedNameOptions{
		AuthorNames: book.Authors,
		Title:       book.Title,
		FileType:    fileType,
	})
	for n := 1; n < 1000; n++ {
		name := base
		if n > 1 {
			name = fmt.Sprintf("%s (%d)", base, n)
		}
		dir := filepath.Join(root, name)
		held, err := s.db.NewSelect().Model((*models.Book)(nil)).Where("filepath = ?", dir).Exists(ctx)
		if err != nil {
			return "", "", errors.WithStack(err)
		}
		if held {
			continue
		}
		ok, err := take(dir)
		if err != nil {
			return "", "", err
		}
		switch {
		case !ok:
			continue
		case n > 1:
			return dir, base, nil
		}
		return dir, "", nil
	}
	return "", "", errors.Errorf("no free folder name for %q in %s", base, root)
}

// numberedFolder is a folder name makeFolder numbered, from (2) to (999).
var numberedFolder = regexp.MustCompile(`^(.+) \(([2-9]|[1-9][0-9]{1,2})\)$`)

// numberedAs is the name a Book's folder would have had when it's numbered
// as makeFolder numbers one, named for the Book, so the files added to it
// later are named as its first were.
func numberedAs(dir string, b *models.Book) string {
	m := numberedFolder.FindStringSubmatch(filepath.Base(dir))
	if m == nil {
		return ""
	}
	for _, fileType := range append(mainFileTypes(b), "") {
		name := fileutils.GenerateOrganizedFolderName(fileutils.OrganizedNameOptions{
			AuthorNames: authorNames(b),
			Title:       b.Title,
			FileType:    fileType,
		})
		if name == m[1] {
			return name
		}
	}
	return ""
}

// placedName is the name a file is given in its Book's folder: its own,
// made safe. An organizing Library renames it afterwards.
func placedName(f *models.UploadFile) string {
	ext := models.FileExtensionForPath(f.Name)
	stem := fileutils.SanitizeFilename(strings.TrimSuffix(f.Name, ext))
	if stem == "" {
		stem = "Untitled"
	}
	return stem + strings.ToLower(ext)
}

// uniqueName is name, numbered when an earlier file of the Book took it.
func uniqueName(name string, taken map[string]bool) string {
	ext := models.FileExtensionForPath(name)
	stem := strings.TrimSuffix(name, ext)
	candidate := name
	for n := 2; taken[strings.ToLower(candidate)]; n++ {
		candidate = fmt.Sprintf("%s (%d)%s", stem, n, ext)
	}
	taken[strings.ToLower(candidate)] = true
	return candidate
}

// removeEmptyFolder removes dir if it's an empty folder, and leaves it
// otherwise: when it isn't there or holds anything, or something else, as a
// file or a link, took its name.
func removeEmptyFolder(dir string) error {
	info, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return errors.WithStack(err)
	}
	if !info.IsDir() {
		return nil
	}
	err = os.Remove(dir)
	if err == nil || os.IsNotExist(err) || errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, syscall.EEXIST) {
		return nil
	}
	return errors.WithStack(err)
}

// tempPath is where a file is moved before it takes its name in a Library,
// hidden so it's never taken for a Book's file while partly copied.
func tempPath(final string) string {
	return filepath.Join(filepath.Dir(final), "."+filepath.Base(final)+".shisho-upload")
}

// rollback takes back what adding a Book did, returning its files to
// upload_dir and the Book to the review with reason. Only what Shisho made
// is removed: the Files it imported and the folder it made, when empty.
func (s *Service) rollback(ctx context.Context, book *models.UploadBook, reason string) error {
	var files []*models.UploadFile
	err := s.db.NewSelect().Model(&files).
		Where("uf.upload_book_id = ?", book.ID).
		Where("uf.status = ?", models.UploadFileStatusReady).
		Scan(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	var release func()
	if book.Folder != nil {
		release = s.importer.ClaimUploadFolder(*book.Folder)
		defer release()
	}
	var failed error
	// Temporary copies are hidden files, which cleaning up a Book's folder
	// deletes, so each is taken back before any File is removed.
	for _, f := range files {
		for _, p := range s.placements(f) {
			if err := s.takeBackTemp(p); err != nil {
				failed = err
			}
		}
	}
	// Supplements and kept originals first: removing a Book's last main
	// File removes the Book, and with it the records that find them once
	// organizing has renamed them.
	back := map[int]bool{}
	for _, f := range files {
		back[f.ID] = true
	}
	takeBack := func(f *models.UploadFile, p placement) {
		if err := s.takeBack(ctx, p); err != nil {
			failed = err
			back[f.ID] = false
			return
		}
		if _, err := os.Stat(p.held); err != nil {
			failed = errors.Errorf("%s wasn't taken back", f.Name)
			back[f.ID] = false
		}
	}
	for _, f := range files {
		for i, p := range s.placements(f) {
			if f.Supplement || i > 0 {
				takeBack(f, p)
			}
		}
	}
	tracked, err := s.takeBackTracks(ctx, files)
	if err != nil {
		failed = err
	}
	for _, f := range files {
		if tracked[f.ID] {
			if _, err := os.Stat(s.placements(f)[0].held); err != nil {
				failed = errors.Errorf("%s wasn't taken back", f.Name)
				back[f.ID] = false
			}
			continue
		}
		if !f.Supplement {
			p := s.placements(f)[0]
			if isAudio(f) {
				// A Track taken back already, as when Shisho stopped after
				// it left its File: the File the record still names isn't
				// removed for it.
				if _, err := os.Stat(p.held); err == nil {
					continue
				}
				joined, err := s.joinedLibraryFile(ctx, f)
				if err != nil {
					failed = err
					back[f.ID] = false
					continue
				}
				if joined {
					p.fileID = nil
				}
			}
			takeBack(f, p)
		}
	}
	// Disc folders, read before the placed paths are cleared: a new Book's,
	// and one a disc that joined a library's File was put in, which may be
	// the library's own.
	var discDirs, joinedDirs []string
	for _, f := range files {
		if f.PlacedPath == nil || !isAudio(f) {
			continue
		}
		dir := filepath.Dir(*f.PlacedPath)
		ours := book.Folder != nil && discFolder(f) != "" && fileutils.PathInside(dir, *book.Folder) && dir != *book.Folder
		joined := book.Folder == nil && models.IsDiscFolder(filepath.Base(dir), filepath.Base(filepath.Dir(dir)))
		if ours && !slices.Contains(discDirs, dir) {
			discDirs = append(discDirs, dir)
		}
		if joined && !slices.Contains(joinedDirs, dir) {
			joinedDirs = append(joinedDirs, dir)
		}
	}
	for _, f := range files {
		if !back[f.ID] {
			continue
		}
		f.PlacedPath, f.OriginalPlacedPath, f.FileID, f.OriginalFileID, f.TrackID, f.UpdatedAt = nil, nil, nil, nil, nil, s.now()
		if _, err := s.db.NewUpdate().Model(f).Column("placed_path", "original_placed_path", "file_id", "original_file_id", "track_id", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	// Disc folders first, which keep the Book's folder from looking empty.
	// Only empty ones go, so a library's own disc folder stays, with
	// whatever it holds.
	for _, dir := range discDirs {
		if _, err := fileutils.CleanupEmptyDirectory(dir, fileutils.DirectoryCleanupPatterns()...); err != nil {
			logger.FromContext(ctx).Warn("failed to remove an uploaded disc folder", logger.Data{"folder": dir, "error": err.Error()})
		}
	}
	for _, dir := range joinedDirs {
		if err := removeEmptyFolder(dir); err != nil {
			logger.FromContext(ctx).Warn("failed to remove an uploaded disc folder", logger.Data{"folder": dir, "error": err.Error()})
		}
	}
	if book.Folder != nil {
		if _, err := fileutils.CleanupEmptyDirectory(*book.Folder, fileutils.DirectoryCleanupPatterns()...); err != nil {
			logger.FromContext(ctx).Warn("failed to remove an uploaded book's folder", logger.Data{"folder": *book.Folder, "error": err.Error()})
		}
	}
	if failed != nil {
		reason = "Shisho couldn't add this book or take it back. The server log says why."
	}
	book.Status, book.Error, book.Folder, book.BookID, book.UpdatedAt = models.UploadBookStatusReview, &reason, nil, nil, s.now()
	if _, err := s.db.NewUpdate().Model(book).Column("status", "error", "folder", "book_id", "updated_at").WherePK().Exec(ctx); err != nil {
		return errors.WithStack(err)
	}
	return failed
}

// joinedLibraryFile reports whether the File an audio file's record names
// is the library's File its audiobook was answered to join as Tracks, which
// taking the file back must never remove.
func (s *Service) joinedLibraryFile(ctx context.Context, f *models.UploadFile) (bool, error) {
	if f.FileID == nil || f.UploadAudiobookID == nil {
		return false, nil
	}
	joined, err := s.db.NewSelect().Model((*models.UploadAudiobook)(nil)).
		Where("id = ?", *f.UploadAudiobookID).
		Where("join_file_id = ?", *f.FileID).
		Where("answer = ?", models.UploadAudiobookAnswerTracks).
		Exists(ctx)
	return joined, errors.WithStack(err)
}

// takeBackTemp returns a placed file's temporary copy to upload_dir. While
// it's there it's the whole file, and the placed name is a copy of it cut
// short or the same file linked, which is removed. A file there that isn't
// one of these, as one another program put there, is left alone.
func (s *Service) takeBackTemp(p placement) error {
	if p.placed == nil {
		return nil
	}
	held, final, temp := p.held, *p.placed, tempPath(*p.placed)
	if _, err := os.Stat(temp); err != nil {
		return nil
	}
	if _, err := os.Stat(held); err == nil {
		return errors.Errorf("%s and %s both exist", temp, held)
	}
	ours, err := copyOf(final, temp)
	if err != nil {
		return err
	}
	if err := fileutils.MoveFile(temp, held); err != nil {
		return err
	}
	if ours {
		if err := os.Remove(final); err != nil && !os.IsNotExist(err) {
			return errors.WithStack(err)
		}
	}
	return nil
}

// copyOf reports whether path is the file at whole, linked, or a copy of
// its first bytes.
func copyOf(path, whole string) (bool, error) {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, errors.WithStack(err)
	}
	wholeInfo, err := os.Stat(whole)
	if err != nil {
		return false, errors.WithStack(err)
	}
	if os.SameFile(info, wholeInfo) {
		return true, nil
	}
	if info.Size() > wholeInfo.Size() {
		return false, nil
	}
	a, err := os.Open(path)
	if err != nil {
		return false, errors.WithStack(err)
	}
	defer a.Close()
	b, err := os.Open(whole)
	if err != nil {
		return false, errors.WithStack(err)
	}
	defer b.Close()
	bufA, bufB := make([]byte, 64<<10), make([]byte, 64<<10)
	for {
		n, errA := io.ReadFull(a, bufA)
		if n > 0 {
			if _, err := io.ReadFull(b, bufB[:n]); err != nil {
				return false, errors.WithStack(err)
			}
			if !bytes.Equal(bufA[:n], bufB[:n]) {
				return false, nil
			}
		}
		if errors.Is(errA, io.EOF) || errors.Is(errA, io.ErrUnexpectedEOF) {
			return true, nil
		}
		if errA != nil {
			return false, errors.WithStack(errA)
		}
	}
}

// takeBack returns one placed file of a Book that couldn't be finished to
// upload_dir, removing the File it was imported as, wherever organizing
// moved it. A temporary copy is taken back first, by takeBackTemp.
func (s *Service) takeBack(ctx context.Context, p placement) error {
	fileID := p.fileID
	if fileID == nil && p.placed != nil {
		// Imported before its File was recorded, as when Shisho stopped
		// right after, or found beside another file.
		known := &models.File{}
		err := s.db.NewSelect().Model(known).Where("filepath = ?", *p.placed).Scan(ctx)
		if err == nil {
			fileID = &known.ID
		} else if !isNoRows(err) {
			return errors.WithStack(err)
		}
	}
	if fileID != nil {
		if err := s.importer.RemoveUploadedFile(ctx, *fileID, p.held); err != nil && !isNoRows(err) {
			return err
		}
	}
	if p.placed == nil {
		return nil
	}
	if _, err := os.Stat(p.held); err == nil {
		// Taken back already, by its File's removal or from its
		// temporary copy.
		return nil
	}
	if _, err := os.Stat(*p.placed); err != nil {
		return nil
	}
	return fileutils.MoveFile(*p.placed, p.held)
}

// discFolder is the disc folder an audio file was chosen in, made safe for
// a name on disk, "" when it wasn't in one.
func discFolder(f *models.UploadFile) string {
	if !isAudio(f) || audioFolder(f.Folder) == f.Folder {
		return ""
	}
	return fileutils.SanitizeFilename(filepath.Base(f.Folder))
}

// trackAt is the id of the Track at path, nil when no File has one there.
func (s *Service) trackAt(ctx context.Context, path string) (*int, error) {
	var id int
	err := s.db.NewSelect().Model((*models.FileTrack)(nil)).Column("id").Where("filepath = ?", path).Limit(1).Scan(ctx, &id)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return &id, nil
}

// recordTrackFiles records the File each audio file's Track is in, which
// combining Files changes.
func (s *Service) recordTrackFiles(ctx context.Context, files []*models.UploadFile) error {
	for _, f := range files {
		if f.TrackID == nil {
			continue
		}
		var fileID int
		err := s.db.NewSelect().Model((*models.FileTrack)(nil)).Column("file_id").Where("id = ?", *f.TrackID).Scan(ctx, &fileID)
		if err != nil {
			return errors.WithStack(err)
		}
		if f.FileID != nil && *f.FileID == fileID {
			continue
		}
		f.FileID, f.UpdatedAt = &fileID, s.now()
		if _, err := s.db.NewUpdate().Model(f).Column("file_id", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	return nil
}

// audioPlans are the audiobooks of a Book being added, of its files.
func (s *Service) audioPlans(ctx context.Context, upload *models.Upload, book *models.UploadBook, files []*models.UploadFile) ([]audioPlan, error) {
	r, err := s.loadReview(ctx, s.db, upload)
	if err != nil {
		return nil, err
	}
	adding := map[int]*models.UploadFile{}
	for _, f := range files {
		adding[f.ID] = f
	}
	var plans []audioPlan
	joined := map[int]bool{}
	for _, a := range r.audiobooksOf(book.ID) {
		if r.joinChanged(a) {
			return nil, &addError{reason: "The audiobook this book has in the library changed. Choose again what to do with these Tracks."}
		}
		// One the library's Book has had since, as another Upload added
		// it, is asked about before these Tracks go beside it.
		if a.Answer == nil && r.joinFile(a) != nil && (book.Answer == nil || *book.Answer != models.UploadBookAnswerNew) {
			return nil, &addError{reason: "The book in the library has an audiobook these Tracks could join now. Choose what to do with them."}
		}
		p := audioPlan{audiobook: a}
		for _, t := range r.tracks(a) {
			if f := adding[t.ID]; f != nil {
				p.tracks = append(p.tracks, f)
			}
		}
		if len(p.tracks) == 0 {
			continue
		}
		if r.joinsAsTracks(a) {
			p.join = r.joinFile(a)
			p.order = r.joinOrder(a, p.join)
			if joined[p.join.ID] {
				return nil, &addError{reason: "Two audiobooks of this book are to be added as Tracks of one file. Combine them first."}
			}
			joined[p.join.ID] = true
		}
		plans = append(plans, p)
	}
	return plans, nil
}

// joinTracks places an audiobook's Tracks beside the library File they
// join and adds them to it, where the user put them among its own.
func (s *Service) joinTracks(ctx context.Context, p audioPlan, lib *models.Library, taken map[string]bool, claim func(string)) error {
	// Where the File's first Track is now, after organizing.
	var first string
	err := s.db.NewSelect().Model((*models.FileTrack)(nil)).Column("filepath").
		Where("file_id = ?", p.join.ID).Order("sort_order").Limit(1).Scan(ctx, &first)
	if err != nil {
		if isNoRows(err) {
			return &addError{reason: "The audiobook these Tracks were to join is gone. Choose again where they go."}
		}
		return errors.WithStack(err)
	}
	var roots []string
	for _, lp := range lib.LibraryPaths {
		roots = append(roots, lp.Filepath)
	}
	dir := fileutils.AudioBookDir(first, roots)
	byID := map[int]*models.UploadFile{}
	for _, f := range p.tracks {
		byID[f.ID] = f
	}
	listed := make([]int, 0, len(p.join.Tracks))
	for _, t := range p.join.Tracks {
		listed = append(listed, t.ID)
	}
	slots := make([]TrackSlot, 0, len(p.order))
	var added []*models.UploadFile
	s.placing.Lock()
	defer s.placing.Unlock()
	for _, key := range p.order {
		slot, ok := keySlot(key)
		if !ok {
			return errors.Errorf("%q isn't a place among an audiobook's Tracks", key)
		}
		if slot.TrackID != nil {
			slots = append(slots, TrackSlot{TrackID: *slot.TrackID})
			continue
		}
		f := byID[*slot.FileID]
		if f == nil {
			return errors.Errorf("upload file %d isn't a Track of this audiobook", *slot.FileID)
		}
		// Never a converted file, which joinFile leaves out.
		held := s.heldPath(f)
		final, err := s.freePath(ctx, filepath.Join(dir, joinFolder(f, p.join.Tracks, dir)), placedName(f), taken, true)
		if err != nil {
			return err
		}
		claim(final)
		f.PlacedPath, f.UpdatedAt = &final, s.now()
		if _, err := s.db.NewUpdate().Model(f).Column("placed_path", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		if err := s.place(held, final, true); err != nil {
			s.unplaced(ctx, f, held, &f.PlacedPath, "placed_path")
			return err
		}
		removeInfo(held)
		slots = append(slots, TrackSlot{Path: final})
		added = append(added, f)
	}
	// How the File was grouped, for taking the Tracks back to restore.
	grouping := p.join.Grouping
	p.audiobook.JoinGrouping, p.audiobook.UpdatedAt = &grouping, s.now()
	if _, err := s.db.NewUpdate().Model(p.audiobook).Column("join_grouping", "updated_at").WherePK().Exec(ctx); err != nil {
		return errors.WithStack(err)
	}
	// Each file names its Track once it's stored, before it's renamed.
	record := func(ids []int) error {
		for i, f := range added {
			f.FileID, f.TrackID, f.UpdatedAt = &p.join.ID, &ids[i], s.now()
			if _, err := s.db.NewUpdate().Model(f).Column("file_id", "track_id", "updated_at").WherePK().Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	}
	_, err = s.importer.JoinUploadedTracks(ctx, p.join.ID, listed, slots, record)
	if errors.Is(err, books.ErrStaleAudioRegroup) {
		return &addError{reason: "The audiobook these Tracks join changed since you placed them. Check where they go again."}
	}
	if errors.Is(err, books.ErrReorderUnknownLength) {
		return &addError{reason: "Shisho can't tell how long a Track of this audiobook is, so it can't place new Tracks among them."}
	}
	return err
}

// joinFolder is the folder within the Book folder dir that an upload file
// joining the File of tracks goes in, "" for dir itself: beside Tracks in
// disc folders, a disc goes in one of its own, named for the folder it was
// chosen in when that's a disc folder, as "CD2" chosen alone. Never one
// that's a link, which could lead out of the library.
func joinFolder(f *models.UploadFile, tracks []*models.FileTrack, dir string) string {
	inDiscs := false
	for _, t := range tracks {
		inDiscs = inDiscs || filepath.Dir(t.Filepath) != dir
	}
	base := path.Base(f.Folder)
	if !inDiscs || f.Folder == "" || !models.IsDiscFolder(base, filepath.Base(dir)) {
		return ""
	}
	name := fileutils.SanitizeFilename(base)
	if info, err := os.Lstat(filepath.Join(dir, name)); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return ""
	}
	return name
}

// takeBackTracks returns the audio files of a Book that couldn't be
// finished that became Tracks to upload_dir, File by File, wherever
// combining or organizing moved them, and drops them from their Files. A
// File left with no Track is removed, and one they joined keeps the rest,
// grouped as the join found it. It returns the files it took back.
func (s *Service) takeBackTracks(ctx context.Context, files []*models.UploadFile) (map[int]bool, error) {
	byFile := map[int]map[int]string{}
	var order []int
	done := map[int]bool{}
	for _, f := range files {
		if !isAudio(f) || f.PlacedPath == nil {
			continue
		}
		trackID := f.TrackID
		if trackID == nil {
			// Imported before its Track was recorded.
			var err error
			if trackID, err = s.trackAt(ctx, *f.PlacedPath); err != nil {
				return done, err
			}
		}
		if trackID == nil {
			continue
		}
		var fileID int
		err := s.db.NewSelect().Model((*models.FileTrack)(nil)).Column("file_id").Where("id = ?", *trackID).Scan(ctx, &fileID)
		if isNoRows(err) {
			continue
		}
		if err != nil {
			return done, errors.WithStack(err)
		}
		if byFile[fileID] == nil {
			byFile[fileID] = map[int]string{}
			order = append(order, fileID)
		}
		byFile[fileID][*trackID] = s.placements(f)[0].held
		done[f.ID] = true
	}
	var failed error
	for _, fileID := range order {
		grouping, err := s.joinGrouping(ctx, files, fileID)
		if err != nil {
			failed = err
			continue
		}
		if err := s.importer.RemoveUploadedTracks(ctx, fileID, byFile[fileID], grouping); err != nil {
			failed = err
		}
	}
	return done, failed
}

// joinGrouping is the grouping the library File fileID had when an
// audiobook of files joined it as Tracks, or "" when none joined it.
func (s *Service) joinGrouping(ctx context.Context, files []*models.UploadFile, fileID int) (string, error) {
	var ids []int
	for _, f := range files {
		if f.UploadAudiobookID != nil && !slices.Contains(ids, *f.UploadAudiobookID) {
			ids = append(ids, *f.UploadAudiobookID)
		}
	}
	if len(ids) == 0 {
		return "", nil
	}
	var grouping string
	err := s.db.NewSelect().Model((*models.UploadAudiobook)(nil)).Column("join_grouping").
		Where("id IN (?)", bun.List(ids)).
		Where("join_file_id = ?", fileID).
		Where("answer = ?", models.UploadAudiobookAnswerTracks).
		Where("join_grouping IS NOT NULL").
		Limit(1).
		Scan(ctx, &grouping)
	if isNoRows(err) {
		return "", nil
	}
	return grouping, errors.WithStack(err)
}
