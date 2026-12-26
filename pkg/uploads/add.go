package uploads

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/auth"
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

// Add adds every Book in the review that can be added now, one at a time
// in the background, while the rest keep arriving. Nothing is added while
// a question is unanswered.
func (s *Service) Add(ctx context.Context, user *models.User, payload ChangePayload) (UploadResponse, error) {
	return s.change(ctx, user, payload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		r, err := s.loadReview(ctx, tx, upload)
		if err != nil {
			return err
		}
		if r.questionsLeft() > 0 {
			return ErrQuestionsOpen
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
		_, err = tx.NewUpdate().Model((*models.UploadBook)(nil)).
			Set("status = ?", models.UploadBookStatusQueued).
			Set("error = NULL").
			Set("updated_at = ?", s.now()).
			Where("id IN (?)", bun.List(ids)).
			Exec(ctx)
		if err != nil {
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
		if err := s.touch(ctx, s.db, upload, false); err != nil {
			logger.FromContext(ctx).Err(err).Error("failed to record activity on an upload")
		}
		unlock()
		s.publish(upload)
	}
}

// placement is one file a Book's file puts in its Library: the file
// itself, or what it was converted to and, when kept, its original.
type placement struct {
	held   string
	placed *string
	fileID *int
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
	// Main files first, so the Book is made of one, and a supplement is
	// never in the folder an import looks through for them.
	slices.SortStableFunc(files, func(a, b *models.UploadFile) int {
		switch {
		case a.Supplement == b.Supplement:
			return 0
		case b.Supplement:
			return -1
		}
		return 1
	})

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

	if target != nil {
		lib = target.Library
	} else {
		if book.LibraryID == nil || book.LibraryPathID == nil {
			return &addError{reason: "Choose where this book goes."}
		}
		var libPath *models.LibraryPath
		lib, libPath, err = s.destination(ctx, user, *book.LibraryID, *book.LibraryPathID)
		switch {
		case errors.Is(err, ErrNoLibraryAccess):
			return &addError{reason: "You can no longer add books to this library."}
		case errors.Is(err, ErrDestination):
			return &addError{reason: "This library folder is gone. Choose another."}
		case err != nil:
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

	// Each converted file's original is kept beside it, unless its
	// converter deletes originals.
	keep := map[int]bool{}
	var size int64
	for _, f := range files {
		if f.ConvertedStorageID == nil {
			size += f.Size
			continue
		}
		size += *f.ConvertedSize
		deletes, err := s.importer.DeletesConvertedOriginals(ctx, withOf(f).By)
		if err != nil {
			return err
		}
		if !deletes {
			keep[f.ID] = true
			size += f.Size
		}
	}

	var folder string
	if target != nil {
		place, err := placeOf(target)
		if err != nil {
			return err
		}
		// Never outside its Library's folders, as when one was removed
		// from the Library while its Books stay.
		if place.rootPath == "" {
			return &addError{reason: "This book isn't in any of its library's folders."}
		}
		folder, root = place.dir, place.rootPath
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
		folder, release, err = s.makeFolder(ctx, root, book, files)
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
	for _, f := range files {
		if target != nil {
			s.placing.Lock()
		}
		err := s.addFile(ctx, f, folder, lib, target, keep[f.ID], taken, &bookID, claim)
		if target != nil {
			s.placing.Unlock()
		}
		if err != nil {
			return err
		}
	}
	if err := s.importer.OrganizeUploadedBook(ctx, bookID, lib.OrganizeFileStructure); err != nil {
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
		return errors.WithStack(err)
	})
	if err != nil {
		return err
	}
	for _, f := range files {
		if f.ConvertedStorageID != nil && !keep[f.ID] {
			s.removeHeld(f)
		}
	}
	return nil
}

// addFile places one file of a Book, and its original when it's a
// converted file whose original is kept, and imports them into the Book
// bookID points at, which the first file makes when it's 0. claim protects
// each path from Scans until the Book is added.
func (s *Service) addFile(ctx context.Context, f *models.UploadFile, folder string, lib *models.Library, target *models.Book, keep bool, taken map[string]bool, bookID *int, claim func(string)) error {
	existing := target != nil
	name := placedName(f)
	if f.ConvertedStorageID != nil {
		name = withExtension(name, *f.ConvertedStorageID)
	}
	final, err := s.freePath(ctx, folder, name, taken, existing)
	if err != nil {
		return err
	}
	claim(final)
	var original string
	columns := []string{"placed_path", "updated_at"}
	if keep {
		if original, err = s.freePath(ctx, folder, placedName(f), taken, existing); err != nil {
			return err
		}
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
	fileID, importedBook, err := s.importer.ImportUpload(ctx, lib.ID, final, ImportOptions{IntoBookID: *bookID, Supplement: f.Supplement})
	if err != nil {
		return err
	}
	f.FileID, f.UpdatedAt = &fileID, s.now()
	if _, err := s.db.NewUpdate().Model(f).Column("file_id", "updated_at").WherePK().Exec(ctx); err != nil {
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
				// Nor a File's, as one gone from disk that no Scan has
				// removed yet.
				known, err := s.db.NewSelect().Model((*models.File)(nil)).Where("filepath = ?", path).Exists(ctx)
				if err != nil {
					return "", errors.WithStack(err)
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
	for _, f := range files {
		if (f.CopyOfFileID != nil && !lost[*f.CopyOfFileID]) || f.Sha256 == nil {
			continue
		}
		copyOf, err := findCopy(ctx, s.db, user, f.Size, *f.Sha256, ownFiles)
		if err != nil {
			return err
		}
		if copyOf == 0 {
			continue
		}
		f.CopyOfFileID, f.CopyAnswer, f.UpdatedAt = &copyOf, nil, s.now()
		if _, err := s.db.NewUpdate().Model(f).Column("copy_of_file_id", "copy_answer", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		copies++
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
	return &addError{reason: "The book you chose to add these files to is gone. They'll make a new book unless you choose another."}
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
		if book.Authors == nil {
			book.Authors = models.StringList{}
		}
		return
	}
}

// makeFolder makes the Book's own folder in the Library path, named as an
// organized Book's folder is and never one that exists or a Book has, and
// claims it from Scans and the folder monitor until release is called.
func (s *Service) makeFolder(ctx context.Context, root string, book *models.UploadBook, files []*models.UploadFile) (string, func(), error) {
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
			return "", nil, errors.WithStack(err)
		}
		if held {
			continue
		}
		release := s.importer.ClaimUploadFolder(dir)
		if err := os.Mkdir(dir, 0o755); err != nil {
			release()
			if os.IsExist(err) {
				continue
			}
			return "", nil, errors.WithStack(err)
		}
		return dir, release, nil
	}
	return "", nil, errors.Errorf("no free folder name for %q in %s", base, root)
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
	for _, f := range files {
		if !f.Supplement {
			takeBack(f, s.placements(f)[0])
		}
	}
	for _, f := range files {
		if !back[f.ID] {
			continue
		}
		f.PlacedPath, f.OriginalPlacedPath, f.FileID, f.OriginalFileID, f.UpdatedAt = nil, nil, nil, nil, s.now()
		if _, err := s.db.NewUpdate().Model(f).Column("placed_path", "original_placed_path", "file_id", "original_file_id", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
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
