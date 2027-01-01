package uploads

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/bookmatch"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// check reads a file that has fully arrived: what it says about its Book,
// or why it can't be added. A file Shisho can read joins the review, with
// the other files of its Book.
func (s *Service) check(ctx context.Context, fileID int) {
	select {
	case s.checking <- struct{}{}:
		defer func() { <-s.checking }()
	case <-ctx.Done():
		return
	}
	log := logger.FromContext(ctx)
	if err := s.checkFile(ctx, fileID); err != nil && ctx.Err() == nil {
		log.Err(err).Error("failed to check an uploaded file", logger.Data{"upload_file_id": fileID})
	}
}

func (s *Service) checkFile(ctx context.Context, fileID int) error {
	file := &models.UploadFile{}
	if err := s.db.NewSelect().Model(file).Where("uf.id = ?", fileID).Scan(ctx); err != nil {
		if isNoRows(err) {
			return nil
		}
		return errors.WithStack(err)
	}
	if file.Status != models.UploadFileStatusChecking {
		return nil
	}
	upload := &models.Upload{ID: file.UploadID}
	if err := s.db.NewSelect().Model(upload).WherePK().Scan(ctx); err != nil {
		if isNoRows(err) {
			return nil
		}
		return errors.WithStack(err)
	}
	user, err := s.uploadUser(ctx, upload)
	if err != nil {
		return err
	}

	path := s.heldPath(file)
	sum, sumErr := hashFile(path)
	fileType := ""
	if file.FileType != nil {
		fileType = *file.FileType
	}
	var metadata *mediafile.ParsedMetadata
	var conv *conversion
	convertible := false
	parseErr := sumErr
	if parseErr == nil {
		supported := s.importer.UploadFileTypeSupported(fileType)
		if supported {
			metadata, parseErr = s.importer.ParseUpload(ctx, path, file.Name, fileType)
		}
		if !supported || errors.Is(parseErr, ErrMislabeled) {
			// Only an input converter makes it a Book's file, so it's
			// converted now with the Library it's going to's converters,
			// and what they made is read instead.
			libraryID, err := s.startingLibrary(ctx, upload)
			if err != nil {
				return err
			}
			conv, convertible, err = s.convertFor(ctx, user, file, libraryID)
			if err != nil {
				return err
			}
			if conv != nil {
				metadata, parseErr = s.importer.ParseUpload(ctx, s.convertedPath(conv.storageID), withExtension(file.Name, conv.storageID), conv.fileType)
				if parseErr != nil {
					s.removeConverted(conv.storageID)
					conv = nil
				}
			} else if convertible {
				// Another of the user's Libraries converts it, once it's
				// going there.
				metadata, parseErr = nil, nil
			}
		}
	}
	var copies []int
	if parseErr == nil && user != nil {
		copies, err = findCopy(ctx, s.db, user, file.Size, sum, nil)
		if err != nil && ctx.Err() == nil {
			return err
		}
	}
	if ctx.Err() != nil {
		// Shisho is stopping. The file is checked again on the next start.
		if conv != nil {
			s.removeConverted(conv.storageID)
		}
		return nil
	}

	unlock := s.lock(file.UploadID)
	defer unlock()
	if err := s.db.NewSelect().Model(upload).WherePK().Scan(ctx); err != nil {
		if isNoRows(err) {
			return nil
		}
		return errors.WithStack(err)
	}
	// The file may have been taken out while it was read.
	current := &models.UploadFile{}
	if err := s.db.NewSelect().Model(current).Where("uf.id = ?", fileID).Scan(ctx); err != nil {
		if isNoRows(err) {
			return nil
		}
		return errors.WithStack(err)
	}
	if current.Status != models.UploadFileStatusChecking {
		if conv != nil {
			s.removeConverted(conv.storageID)
		}
		return nil
	}

	now := s.now()
	file.UpdatedAt = now
	if parseErr != nil {
		problem := models.UploadFileProblemDamaged
		if errors.Is(parseErr, mediafile.ErrDRMProtected) {
			problem = models.UploadFileProblemDRM
		}
		file.Status, file.Problem = models.UploadFileStatusProblem, &problem
		err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if _, err := tx.NewUpdate().Model(file).Column("status", "problem", "updated_at").WherePK().Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
			// Files in its folder no longer wait for it.
			return s.regroup(ctx, tx, upload, user)
		})
		if err != nil {
			return err
		}
		s.removeHeld(file)
	} else {
		file.Status = models.UploadFileStatusReady
		file.Sha256 = &sum
		file.Authors = models.StringList{}
		file.Identifiers = models.StringList{}
		if metadata != nil {
			title := strings.TrimSpace(metadata.Title)
			file.Title = &title
			file.Authors = bookAuthors(metadata.Authors)
			for _, id := range metadata.Identifiers {
				file.Identifiers = append(file.Identifiers, id.Type+":"+id.Value)
			}
			if models.IsAudiobookFileType(fileType) {
				audioFields(file, metadata)
			}
		}
		file.Convertible = convertible
		if conv != nil {
			conv.apply(file)
		}
		if len(copies) > 0 {
			file.CopyOfFileID, file.CopyOfFileIDs = &copies[0], copies
		}
		err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			// The same file chosen twice is left out once.
			first := &models.UploadFile{}
			err := tx.NewSelect().Model(first).
				Where("uf.upload_id = ?", file.UploadID).
				Where("uf.id != ?", file.ID).
				Where("uf.sha256 = ?", sum).
				Where("uf.status IN (?)", bun.List([]string{models.UploadFileStatusReady, models.UploadFileStatusConverting, models.UploadFileStatusAdded})).
				Order("uf.id").
				Limit(1).
				Scan(ctx)
			if err != nil && !isNoRows(err) {
				return errors.WithStack(err)
			}
			if err == nil {
				file.CopyOfUploadFileID = &first.ID
				file.CopyAnswer = ptr(models.UploadCopyAnswerLeaveOut)
			}
			if _, err := tx.NewUpdate().Model(file).Column(
				"status", "sha256", "title", "authors", "identifiers", "convertible",
				"album", "narrators", "disc_number", "track_number", "duration_seconds", "track_title",
				"converted_storage_id", "converted_file_type", "converted_size", "converted_with",
				"copy_of_file_id", "copy_of_file_ids", "copy_of_upload_file_id", "copy_answer", "updated_at",
			).WherePK().Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
			return s.regroup(ctx, tx, upload, user)
		})
		if err != nil {
			return err
		}
	}
	if err := s.touch(ctx, s.db, upload, false); err != nil {
		return err
	}
	s.publish(upload)
	if file.Convertible && file.Status == models.UploadFileStatusReady {
		// Its Book may go to a Library with other converters than the one
		// it was converted for.
		s.background(func(ctx context.Context) {
			current := &models.UploadFile{}
			if err := s.db.NewSelect().Model(current).Where("uf.id = ?", fileID).Scan(ctx); err != nil || current.UploadBookID == nil {
				return
			}
			if err := s.reconvert(ctx, upload, []int{*current.UploadBookID}); err != nil && ctx.Err() == nil {
				logger.FromContext(ctx).Err(err).Error("failed to convert an uploaded file again")
			}
		})
	}
	return nil
}

// audioFields records what an audio file's tags say: its album, narrators,
// disc and track numbers, length, and own title.
func audioFields(file *models.UploadFile, md *mediafile.ParsedMetadata) {
	optional := func(s string) *string {
		if s = strings.TrimSpace(s); s == "" {
			return nil
		}
		return &s
	}
	file.Album = optional(md.Album)
	file.TrackTitle = optional(md.TrackTitle)
	file.DiscNumber, file.TrackNumber = md.DiscNumber, md.TrackNumber
	file.Narrators = models.StringList{}
	for _, n := range md.Narrators {
		if n = strings.TrimSpace(n); n != "" {
			file.Narrators = append(file.Narrators, n)
		}
	}
	if md.Duration > 0 {
		seconds := md.Duration.Seconds()
		file.DurationSeconds = &seconds
	}
}

// uploadUser is the Upload's user, nil when the user is gone.
func (s *Service) uploadUser(ctx context.Context, upload *models.Upload) (*models.User, error) {
	user, err := auth.LoadUser(ctx, s.db, auth.LoadUserOptions{ID: &upload.UserID})
	if isNoRows(err) {
		return nil, nil
	}
	return user, err
}

// bookAuthors are the names a file credits as its Book's authors: its
// writers, or every name when none is marked a writer, as a comic's credits
// can be.
func bookAuthors(authors []mediafile.ParsedAuthor) models.StringList {
	out := models.StringList{}
	for _, a := range authors {
		if name := strings.TrimSpace(a.Name); name != "" && (a.Role == "" || a.Role == "writer") {
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		for _, a := range authors {
			if name := strings.TrimSpace(a.Name); name != "" {
				out = append(out, name)
			}
		}
	}
	return out
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", errors.WithStack(err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", errors.WithStack(err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// regroup gives each ready file not yet in a Book one, and asks again
// which Book in a library the Books it touched are.
//
// A file Shisho can open joins the Book in the review whose files are of
// the same book by title and author, as bookmatch groups them, or a new
// Book. Any other file in a folder, and a PDF named like a map in a folder
// with a book that isn't a PDF, is a supplement of the Book the folder's
// files make, once the folder has arrived, when they make one; otherwise
// it can't be added, and the PDF is a Book of its own. From "Add files",
// every file joins that Book, as a supplement when Shisho can't open it.
//
// A file already in a Book never moves, and none joins a Book that was
// taken out. One whose Book, or folder's Book, is being added waits for
// it, and one whose Book was added joins the library's Book it became, in
// a Book of the review going to it. Questions are asked again only of
// Books the user hasn't answered.
func (s *Service) regroup(ctx context.Context, db bun.IDB, upload *models.Upload, user *models.User) error {
	if upload.BookID != nil {
		r, err := s.loadReview(ctx, db, upload)
		if err != nil {
			return err
		}
		before := pdfSupplementsBefore(r)
		if err := s.groupIntoBook(ctx, db, upload, *upload.BookID); err != nil {
			return err
		}
		if err := s.assignAudiobooks(ctx, db, upload); err != nil {
			return err
		}
		return s.demotePDFSupplements(ctx, db, upload, before, map[int]bool{})
	}
	// Audio files make audiobooks first, which join Books whole.
	if err := s.assignAudiobooks(ctx, db, upload); err != nil {
		return err
	}
	touched := map[int]bool{}
	r, err := s.loadReview(ctx, db, upload)
	if err != nil {
		return err
	}
	before := pdfSupplementsBefore(r)
	candidate := func(f *models.UploadFile) bool {
		if !r.canBeMain(f) {
			return true
		}
		return f.Folder != "" && f.FileType != nil && *f.FileType == models.FileTypePDF &&
			fileutils.LooksLikePDFSupplement(f.Name, s.cfg.PDFSupplementFilenames)
	}
	if err := s.group(ctx, db, upload, touched, func(f *models.UploadFile) bool { return !candidate(f) }); err != nil {
		return err
	}
	// Books merged, their audiobooks are proposed again together.
	if err := s.assignAudiobooks(ctx, db, upload); err != nil {
		return err
	}

	r, err = s.loadReview(ctx, db, upload)
	if err != nil {
		return err
	}
	// An audiobook that's a copy as a whole names the File it copies once
	// its last Track is in, which can make its Book another library Book.
	for _, a := range r.audiobooks {
		if b := r.audiobookBook(a); b != nil && r.audiobookCopyOf(r.audiobookFiles(a.ID)) != 0 {
			touched[b.ID] = true
		}
	}
	// Top folders with a book's file waiting for a Book being added, which
	// says what Book the rest of the folder joins once it has one.
	waitingTops := map[string]bool{}
	for _, f := range r.files {
		if f.Status == models.UploadFileStatusReady && f.UploadBookID == nil && !candidate(f) && f.Folder != "" {
			top, _, _ := strings.Cut(f.Folder, "/")
			waitingTops[top] = true
		}
	}
	asBooks := map[int]bool{}
	for _, f := range r.files {
		if f.Status != models.UploadFileStatusReady || f.UploadBookID != nil || !candidate(f) {
			continue
		}
		if f.Folder != "" && r.folderArriving(f.Folder) {
			continue
		}
		if top, _, _ := strings.Cut(f.Folder, "/"); f.Folder != "" && waitingTops[top] {
			continue
		}
		pdf := r.canBeMain(f)
		if book := r.folderBook(f.Folder, pdf); book != nil {
			switch book.Status {
			case models.UploadBookStatusQueued, models.UploadBookStatusAdding:
				// Placed once it's added, or back in the review.
				continue
			case models.UploadBookStatusAdded:
				book, err = s.bookGoingTo(ctx, db, upload, r, *book.BookID, book)
				if err != nil {
					return err
				}
			}
			f.UploadBookID, f.Supplement, f.UpdatedAt = &book.ID, true, s.now()
			if _, err := db.NewUpdate().Model(f).Column("upload_book_id", "supplement", "updated_at").WherePK().Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
			continue
		}
		if pdf {
			asBooks[f.ID] = true
			continue
		}
		f.Status, f.Problem, f.UpdatedAt = models.UploadFileStatusProblem, ptr(models.UploadFileProblemUnsupported), s.now()
		if _, err := db.NewUpdate().Model(f).Column("status", "problem", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	if len(asBooks) > 0 {
		if err := s.group(ctx, db, upload, touched, func(f *models.UploadFile) bool { return asBooks[f.ID] }); err != nil {
			return err
		}
	}
	if err := s.demotePDFSupplements(ctx, db, upload, before, touched); err != nil {
		return err
	}
	return s.rematch(ctx, db, upload, user, touched)
}

// pdfSupplementState is what demotePDFSupplements compares against: the
// files already in a Book, and the Books that already had a main file that
// isn't a PDF, before a regroup placed any file.
type pdfSupplementState struct {
	placed map[int]bool
	had    map[int]bool
}

func pdfSupplementsBefore(r *review) pdfSupplementState {
	st := pdfSupplementState{placed: map[int]bool{}, had: map[int]bool{}}
	for _, f := range r.files {
		if f.UploadBookID != nil {
			st.placed[f.ID] = true
		}
	}
	for _, b := range r.books {
		st.had[b.ID] = r.hasNonPDFMain(b)
	}
	return st
}

// hasNonPDFMain reports whether a Book has a main file that isn't a PDF, or
// joins a Book in a library, as a scan's PDF Auto-Demotion asks of a book
// directory.
func (r *review) hasNonPDFMain(b *models.UploadBook) bool {
	if b.TargetBookID != nil {
		return true
	}
	for _, f := range r.byBook[b.ID] {
		if inBook(f) && !leftOut(f) && !f.Supplement && r.canBeMain(f) && mainType(f) != models.FileTypePDF {
			return true
		}
	}
	return false
}

// promoteLonePDFSupplements makes main files again the PDFs named like
// supplements of a Book in the review left with no main file, as one no
// longer said to be a library's Book: they're all it has.
func (s *Service) promoteLonePDFSupplements(ctx context.Context, db bun.IDB, upload *models.Upload, bookID int) error {
	r, err := s.loadReview(ctx, db, upload)
	if err != nil {
		return err
	}
	b := r.book(bookID)
	if b == nil || b.Status != models.UploadBookStatusReview || b.TargetBookID != nil {
		return nil
	}
	files := r.included(b.ID)
	if slices.ContainsFunc(files, func(f *models.UploadFile) bool { return !f.Supplement && r.canBeMain(f) }) {
		return nil
	}
	for _, f := range files {
		if f.Status != models.UploadFileStatusReady || mainType(f) != models.FileTypePDF || !r.canBeMain(f) ||
			!fileutils.LooksLikePDFSupplement(f.Name, s.cfg.PDFSupplementFilenames) {
			continue
		}
		f.Supplement, f.UpdatedAt = false, s.now()
		if _, err := db.NewUpdate().Model(f).Column("supplement", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	return nil
}

// demotePDFSupplements makes a PDF named like a supplement one of its
// Book's supplements, as a scan does, whether or not it came in a folder:
// when it first joins a Book with a main file that isn't a PDF, or its Book
// first gets one. A PDF already in a Book that has one keeps its role, so
// one the user made a main file or moved there stays as it is.
func (s *Service) demotePDFSupplements(ctx context.Context, db bun.IDB, upload *models.Upload, before pdfSupplementState, touched map[int]bool) error {
	if len(s.cfg.PDFSupplementFilenames) == 0 {
		return nil
	}
	r, err := s.loadReview(ctx, db, upload)
	if err != nil {
		return err
	}
	for _, b := range r.books {
		if b.Status != models.UploadBookStatusReview || !r.hasNonPDFMain(b) {
			continue
		}
		for _, f := range r.byBook[b.ID] {
			if f.Status != models.UploadFileStatusReady || f.Supplement || mainType(f) != models.FileTypePDF ||
				!fileutils.LooksLikePDFSupplement(f.Name, s.cfg.PDFSupplementFilenames) {
				continue
			}
			if before.placed[f.ID] && before.had[b.ID] {
				continue
			}
			f.Supplement, f.UpdatedAt = true, s.now()
			if _, err := db.NewUpdate().Model(f).Column("supplement", "updated_at").WherePK().Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
			touched[b.ID] = true
		}
	}
	return nil
}

// group puts each ready file not in a Book that take accepts into one, by
// title and author. An audiobook's files go into one Book together.
func (s *Service) group(ctx context.Context, db bun.IDB, upload *models.Upload, touched map[int]bool, take func(*models.UploadFile) bool) error {
	books, err := s.uploadBooks(ctx, db, upload.ID)
	if err != nil {
		return err
	}
	files, err := s.uploadFiles(ctx, db, upload.ID)
	if err != nil {
		return err
	}
	bookStatus := map[int]string{}
	byID := map[int]*models.UploadBook{}
	for _, b := range books {
		bookStatus[b.ID] = b.Status
		byID[b.ID] = b
	}
	var units []*unit
	byAudiobook := map[int]*unit{}
	for _, f := range files {
		switch {
		case f.UploadBookID != nil && f.Supplement:
			// A supplement says nothing of which book its Book is.
			continue
		case f.UploadBookID != nil && (f.Status == models.UploadFileStatusReady || f.Status == models.UploadFileStatusAdded || f.Status == models.UploadFileStatusConverting):
		case f.UploadBookID == nil && f.Status == models.UploadFileStatusReady && take(f):
		default:
			continue
		}
		if f.UploadAudiobookID != nil && isAudio(f) {
			if u := byAudiobook[*f.UploadAudiobookID]; u != nil {
				u.files = append(u.files, f)
				if u.bookID == nil {
					u.bookID = f.UploadBookID
				}
				continue
			}
			u := &unit{files: []*models.UploadFile{f}, bookID: f.UploadBookID, audiobook: true}
			byAudiobook[*f.UploadAudiobookID] = u
			units = append(units, u)
			continue
		}
		units = append(units, &unit{files: []*models.UploadFile{f}, bookID: f.UploadBookID})
	}
	arriving := arrivingTops(files)
	for _, u := range units {
		for _, f := range u.files {
			top, _, _ := strings.Cut(f.Folder, "/")
			u.arriving = u.arriving || (u.audiobook && arriving[top])
		}
	}
	groups := groupUnits(units)
	var r *review
	for i, u := range units {
		if u.bookID == nil {
			// A file of a Book being added waits for it, and one of a Book
			// added joins the library's Book it became, as it would have
			// joined it before.
			// An audiobook still arriving is titled by its album only for
			// now, so it joins nothing on that.
			if b := sameBookOut(units, groups, i, byID); b != nil && !u.arriving {
				if b.Status != models.UploadBookStatusAdded {
					continue
				}
				if r == nil {
					if r, err = s.loadReview(ctx, db, upload); err != nil {
						return err
					}
				}
				if b.BookID != nil && !r.unreachable[*b.BookID] {
					to, err := s.bookGoingTo(ctx, db, upload, r, *b.BookID, b)
					if err != nil {
						return err
					}
					bookStatus[to.ID], byID[to.ID] = to.Status, to
					u.bookID = &to.ID
				}
			}
		}
		if u.bookID == nil {
			bookID, err := s.bookFor(ctx, db, upload, units, groups, i, bookStatus)
			if err != nil {
				return err
			}
			touched[bookID] = true
			u.bookID = &bookID
		}
		for _, f := range u.files {
			if f.UploadBookID != nil {
				continue
			}
			touched[*u.bookID] = true
			f.UploadBookID = u.bookID
			f.UpdatedAt = s.now()
			if _, err := db.NewUpdate().Model(f).Column("upload_book_id", "updated_at").WherePK().Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
		}
	}
	if err := s.retitleAudiobookBooks(ctx, db, books, files, units, touched); err != nil {
		return err
	}
	return s.mergeAudiobookBooks(ctx, db, upload, books, files, units, groups, touched)
}

// mergeAudiobookBooks moves an audiobook whose Book Shisho made for it alone
// into the Book of the same book by title and author, as once its Tracks
// after the first gave it its title. A Book the user answered or sent
// elsewhere stays.
func (s *Service) mergeAudiobookBooks(ctx context.Context, db bun.IDB, upload *models.Upload, books []*models.UploadBook, files []*models.UploadFile, units []*unit, groups []int, touched map[int]bool) error {
	byID := map[int]*models.UploadBook{}
	for _, b := range books {
		byID[b.ID] = b
	}
	// Every file a Book has, as one taken out, which the review lists in it.
	held := map[int]int{}
	for _, f := range files {
		if f.UploadBookID != nil {
			held[*f.UploadBookID]++
		}
	}
	proposed := func(b *models.UploadBook) bool {
		return b != nil && b.Status == models.UploadBookStatusReview && b.Answer == nil && b.TargetBookID == nil
	}
	// An audiobook the user moved, split, combined, ordered, or answered
	// about stays in its Book, as one they made a separate book.
	var kept []int
	if err := db.NewSelect().Model((*models.UploadAudiobook)(nil)).Column("id").
		Where("upload_id = ?", upload.ID).
		Where("pinned OR answer IS NOT NULL").
		Scan(ctx, &kept); err != nil {
		return errors.WithStack(err)
	}
	for i, u := range units {
		if !u.audiobook || u.bookID == nil || slices.Contains(kept, *u.files[0].UploadAudiobookID) {
			continue
		}
		b := byID[*u.bookID]
		if !proposed(b) || held[b.ID] != len(u.files) {
			continue
		}
		for j, other := range units {
			if j == i || groups[j] != groups[i] || other.bookID == nil || *other.bookID == b.ID {
				continue
			}
			into := byID[*other.bookID]
			if into == nil || into.Status != models.UploadBookStatusReview ||
				!equalPtr(into.LibraryID, b.LibraryID) || !equalPtr(into.LibraryPathID, b.LibraryPathID) {
				continue
			}
			for _, f := range u.files {
				f.UploadBookID, f.UpdatedAt = &into.ID, s.now()
				if _, err := db.NewUpdate().Model(f).Column("upload_book_id", "updated_at").WherePK().Exec(ctx); err != nil {
					return errors.WithStack(err)
				}
			}
			b.Status = models.UploadBookStatusRemoved
			if _, err := db.NewDelete().Model(b).WherePK().Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
			held[into.ID] += held[b.ID]
			held[b.ID] = 0
			delete(touched, b.ID)
			touched[into.ID] = true
			u.bookID = &into.ID
			break
		}
	}
	return nil
}

func equalPtr[T comparable](a, b *T) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// retitleAudiobookBooks names a new Book made only of an audiobook after
// all of its Tracks so far: its first Track alone named it after that
// Track, and Tracks arriving later join it without a name of their own.
func (s *Service) retitleAudiobookBooks(ctx context.Context, db bun.IDB, books []*models.UploadBook, files []*models.UploadFile, units []*unit, touched map[int]bool) error {
	byID := map[int]*models.UploadBook{}
	for _, b := range books {
		byID[b.ID] = b
	}
	for _, u := range units {
		if !u.audiobook || u.bookID == nil {
			continue
		}
		b := byID[*u.bookID]
		if b == nil || b.Status != models.UploadBookStatusReview || b.TargetBookID != nil || b.Answer != nil {
			continue
		}
		audiobookID := *u.files[0].UploadAudiobookID
		only := true
		for _, f := range files {
			if f.UploadBookID != nil && *f.UploadBookID == b.ID && !f.Supplement && inBook(f) &&
				(f.UploadAudiobookID == nil || *f.UploadAudiobookID != audiobookID) {
				only = false
			}
		}
		if title := u.title(); only && title != b.Title {
			// Asked again whether it's a Book in a library, by its name.
			touched[b.ID] = true
			b.Title, b.UpdatedAt = title, s.now()
			if _, err := db.NewUpdate().Model(b).Column("title", "updated_at").WherePK().Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
		}
	}
	return nil
}

// unit is what joins a Book whole: one file, or an audiobook's files.
// arriving is whether more of an audiobook's folder may still arrive.
type unit struct {
	files     []*models.UploadFile
	bookID    *int
	audiobook bool
	arriving  bool
}

// title is the title the unit gives a Book.
func (u *unit) title() string {
	if u.audiobook {
		return audiobookTitle(u.files, u.arriving)
	}
	return fileTitle(u.files[0])
}

// authors are the authors the unit gives a Book: its first file's that
// names any.
func (u *unit) authors() models.StringList {
	for _, f := range u.files {
		if len(f.Authors) > 0 {
			return f.Authors
		}
	}
	return models.StringList{}
}

// groupIntoBook puts every ready file not in a Book into the one Book of
// the review going to the library's Book bookID, as from "Add files": a
// file Shisho can't open, or one this Library can't convert, as a
// supplement.
func (s *Service) groupIntoBook(ctx context.Context, db bun.IDB, upload *models.Upload, bookID int) error {
	r, err := s.loadReview(ctx, db, upload)
	if err != nil {
		return err
	}
	var target *models.UploadBook
	for _, f := range r.files {
		if f.Status != models.UploadFileStatusReady || f.UploadBookID != nil {
			continue
		}
		if target == nil {
			target, err = s.bookGoingTo(ctx, db, upload, r, bookID, nil)
			if err != nil {
				return err
			}
		}
		main := r.canBeMain(f) && (!f.Convertible || f.ConvertedStorageID != nil)
		f.UploadBookID, f.Supplement, f.UpdatedAt = &target.ID, !main, s.now()
		if _, err := db.NewUpdate().Model(f).Column("upload_book_id", "supplement", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	return nil
}

// bookGoingTo is the Book in the review whose files go to the library's
// Book bookID, made when there's none, with the metadata choice of from,
// the Book of the Upload it continues, when there's one.
func (s *Service) bookGoingTo(ctx context.Context, db bun.IDB, upload *models.Upload, r *review, bookID int, from *models.UploadBook) (*models.UploadBook, error) {
	for _, b := range r.books {
		if b.Status == models.UploadBookStatusReview && b.TargetBookID != nil && *b.TargetBookID == bookID {
			return b, nil
		}
	}
	found, err := libraryBooks(ctx, db, []int{bookID})
	if err != nil {
		return nil, err
	}
	lib, ok := found[bookID]
	if !ok {
		return nil, ErrLibraryBookNotFound
	}
	now := s.now()
	book := &models.UploadBook{
		CreatedAt:     now,
		UpdatedAt:     now,
		UploadID:      upload.ID,
		Title:         lib.Title,
		Authors:       models.StringList(authorNames(lib)),
		Status:        models.UploadBookStatusReview,
		LibraryID:     &lib.LibraryID,
		LibraryPathID: libraryPathOf(lib),
		TargetBookID:  &bookID,
		// Chosen by the user, so it isn't asked about, though an answer
		// says a Book deleted since is gone.
		Answer:   ptr(models.UploadBookAnswerExisting),
		Metadata: upload.Metadata,
	}
	if from != nil {
		// As the Book of the Upload it continues was to get its metadata.
		book.Metadata = from.Metadata
	}
	if _, err := db.NewInsert().Model(book).Exec(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	r.books = append(r.books, book)
	return book, nil
}

// folderArriving reports whether a file in the same top folder as folder is
// still arriving or being checked, so what the folder's files make isn't
// known yet.
func (r *review) folderArriving(folder string) bool {
	top, _, _ := strings.Cut(folder, "/")
	return r.arrivingTops()[top]
}

// arrivingTops are the top folders of files still arriving or being
// checked, found in one pass, so checking an audiobook of many Tracks
// doesn't read every file once for each Track.
func (r *review) arrivingTops() map[string]bool {
	return arrivingTops(r.files)
}

// arrivingTops are the top folders of the files still arriving or being
// checked.
func arrivingTops(files []*models.UploadFile) map[string]bool {
	tops := map[string]bool{}
	for _, f := range files {
		if f.Status == models.UploadFileStatusWaiting || f.Status == models.UploadFileStatusChecking {
			top, _, _ := strings.Cut(f.Folder, "/")
			tops[top] = true
		}
	}
	return tops
}

// folderBook is the Book in the review that the main files in folder, or
// in the nearest folder above it with any, all belong to, whether or not
// it has been added, nil when they make more than one or there are none.
// For a PDF, one of them must be something other than a PDF, as a Scan
// requires.
func (r *review) folderBook(folder string, pdf bool) *models.UploadBook {
	// Books going to the library Book that another became are that one.
	same := func(id int) [2]int {
		if b := r.book(id); b != nil {
			return destination(b)
		}
		return [2]int{0, id}
	}
	beingAdded := func(id int) bool {
		b := r.book(id)
		return b != nil && (b.Status == models.UploadBookStatusQueued || b.Status == models.UploadBookStatusAdding)
	}
	for dir := folder; dir != ""; dir = parentFolder(dir) {
		var bookID *int
		nonPDF := false
		found := false
		for _, f := range r.files {
			if f.UploadBookID == nil || f.Supplement || !inBook(f) {
				continue
			}
			if f.Folder != dir && !strings.HasPrefix(f.Folder, dir+"/") {
				continue
			}
			if found && same(*bookID) != same(*f.UploadBookID) {
				return nil
			}
			// One of them being added is waited for.
			if !found || beingAdded(*f.UploadBookID) {
				bookID = f.UploadBookID
			}
			found = true
			if t := mainType(f); t != models.FileTypePDF {
				nonPDF = true
			}
		}
		if !found {
			continue
		}
		book := r.book(*bookID)
		if book == nil || book.Status == models.UploadBookStatusRemoved || (pdf && !nonPDF) {
			return nil
		}
		// Deleting the library's Book it became clears book_id, and the
		// folder then has no Book to join, as when the user can no longer
		// reach its library.
		if book.Status == models.UploadBookStatusAdded && (book.BookID == nil || r.unreachable[*book.BookID]) {
			return nil
		}
		return book
	}
	return nil
}

func parentFolder(folder string) string {
	i := strings.LastIndex(folder, "/")
	if i < 0 {
		return ""
	}
	return folder[:i]
}

// mainType is the type f is added as: what it was converted to, else its
// own.
func mainType(f *models.UploadFile) string {
	if f.ConvertedFileType != nil {
		return *f.ConvertedFileType
	}
	if f.FileType != nil {
		return *f.FileType
	}
	return ""
}

// rematch asks again which Book in a library each Book in bookIDs is,
// unless the user has said where its files go.
func (s *Service) rematch(ctx context.Context, db bun.IDB, upload *models.Upload, user *models.User, bookIDs map[int]bool) error {
	if user == nil || len(bookIDs) == 0 {
		return nil
	}
	r, err := s.loadReview(ctx, db, upload)
	if err != nil {
		return err
	}
	for _, b := range r.books {
		if !bookIDs[b.ID] || b.Status != models.UploadBookStatusReview || b.Answer != nil || b.TargetBookID != nil {
			continue
		}
		match, err := findMatch(ctx, db, user, b, r.included(b.ID), nil)
		if err != nil {
			return err
		}
		var next *int
		if match != 0 {
			next = &match
		}
		if equalIDs(next, b.MatchBookID) {
			continue
		}
		b.MatchBookID, b.UpdatedAt = next, s.now()
		if _, err := db.NewUpdate().Model(b).Column("match_book_id", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	return nil
}

func equalIDs(a, b *int) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// bookFor is the Book unit i of units joins: the first Book in the review
// that a unit of its group is in, or a new Book named for it.
func (s *Service) bookFor(ctx context.Context, db bun.IDB, upload *models.Upload, units []*unit, groups []int, i int, bookStatus map[int]string) (int, error) {
	u := units[i]
	for j, other := range units {
		if groups[j] != groups[i] || other.bookID == nil {
			continue
		}
		if bookStatus[*other.bookID] != models.UploadBookStatusReview {
			continue
		}
		// A Book named by a file with no authors takes the first that has
		// them.
		if authors := u.authors(); len(authors) > 0 {
			_, err := db.NewUpdate().Model((*models.UploadBook)(nil)).
				Set("authors = ?", authors).
				Set("updated_at = ?", s.now()).
				Where("id = ?", *other.bookID).
				Where("authors = '[]'").
				Exec(ctx)
			if err != nil {
				return 0, errors.WithStack(err)
			}
		}
		return *other.bookID, nil
	}
	now := s.now()
	book := &models.UploadBook{
		CreatedAt:     now,
		UpdatedAt:     now,
		UploadID:      upload.ID,
		Title:         u.title(),
		Authors:       u.authors(),
		Status:        models.UploadBookStatusReview,
		LibraryID:     upload.LibraryID,
		LibraryPathID: upload.LibraryPathID,
		Metadata:      upload.Metadata,
	}
	if _, err := db.NewInsert().Model(book).Exec(ctx); err != nil {
		return 0, errors.WithStack(err)
	}
	bookStatus[book.ID] = book.Status
	return book.ID, nil
}

// sameBookOut is the Book of the Upload that a unit of unit i's group is in
// and that has left the review to be added, when none of the group is in a
// Book still in the review. When the group's Books go to more than one
// Book, as editions the user made separate Books, it's nil, and the user
// is asked which, if any, the unit is.
func sameBookOut(units []*unit, groups []int, i int, byID map[int]*models.UploadBook) *models.UploadBook {
	var out *models.UploadBook
	for j, other := range units {
		if j == i || groups[j] != groups[i] || other.bookID == nil {
			continue
		}
		b := byID[*other.bookID]
		if b == nil {
			continue
		}
		switch b.Status {
		case models.UploadBookStatusReview:
			return nil
		case models.UploadBookStatusQueued, models.UploadBookStatusAdding, models.UploadBookStatusAdded:
			if out == nil {
				out = b
			} else if destination(out) != destination(b) {
				return nil
			}
		}
	}
	return out
}

// destination is the Book in a library that a Book of the Upload became,
// or goes to, or the Book itself when it's still to be made one.
func destination(b *models.UploadBook) [2]int {
	if b.Status == models.UploadBookStatusAdded && b.BookID != nil {
		return [2]int{1, *b.BookID}
	}
	if b.Status != models.UploadBookStatusRemoved && b.Status != models.UploadBookStatusAdded && b.TargetBookID != nil {
		return [2]int{1, *b.TargetBookID}
	}
	return [2]int{0, b.ID}
}

// fileTitle is the title a file gives its Book: its metadata's, else its
// name without the extension.
func fileTitle(f *models.UploadFile) string {
	if f.Title != nil && *f.Title != "" {
		return *f.Title
	}
	return strings.TrimSuffix(f.Name, models.FileExtensionForPath(f.Name))
}

// groupUnits groups units by the book they're of, by title and author or a
// shared identifier, and returns each unit's group.
func groupUnits(units []*unit) []int {
	keys := make([]bookmatch.Key, len(units))
	for i, u := range units {
		authors := u.authors()
		identity := bookmatch.Identity{Title: u.title(), Authors: authors, TitleOnly: len(authors) == 0}
		for _, f := range u.files {
			for _, id := range f.Identifiers {
				if kind, value, ok := strings.Cut(id, ":"); ok {
					identity.Identifiers = append(identity.Identifiers, bookmatch.Identifier{Type: kind, Value: value})
				}
			}
		}
		keys[i] = bookmatch.Prepare(identity)
	}
	return bookmatch.Group(keys)
}
