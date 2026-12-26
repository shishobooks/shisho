package uploads

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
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
	copyOf := 0
	if parseErr == nil && user != nil {
		copyOf, err = findCopy(ctx, s.db, user, file.Size, sum, nil)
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
		}
		file.Convertible = convertible
		if conv != nil {
			conv.apply(file)
		}
		if copyOf != 0 {
			file.CopyOfFileID = &copyOf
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
				"converted_storage_id", "converted_file_type", "converted_size", "converted_with",
				"copy_of_file_id", "copy_of_upload_file_id", "copy_answer", "updated_at",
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
// taken out or added. Questions are asked again only of Books the user
// hasn't answered.
func (s *Service) regroup(ctx context.Context, db bun.IDB, upload *models.Upload, user *models.User) error {
	if upload.BookID != nil {
		return s.groupIntoBook(ctx, db, upload, *upload.BookID)
	}
	touched := map[int]bool{}
	r, err := s.loadReview(ctx, db, upload)
	if err != nil {
		return err
	}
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

	r, err = s.loadReview(ctx, db, upload)
	if err != nil {
		return err
	}
	asBooks := map[int]bool{}
	for _, f := range r.files {
		if f.Status != models.UploadFileStatusReady || f.UploadBookID != nil || !candidate(f) {
			continue
		}
		if f.Folder != "" && r.folderArriving(f.Folder) {
			continue
		}
		pdf := r.canBeMain(f)
		if book := r.folderBook(f.Folder, pdf); book != nil {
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
	return s.rematch(ctx, db, upload, user, touched)
}

// group puts each ready file not in a Book that take accepts into one, by
// title and author.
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
	for _, b := range books {
		bookStatus[b.ID] = b.Status
	}
	var grouped []*models.UploadFile
	for _, f := range files {
		switch {
		case f.UploadBookID != nil && f.Supplement:
			// A supplement says nothing of which book its Book is.
		case f.UploadBookID != nil && (f.Status == models.UploadFileStatusReady || f.Status == models.UploadFileStatusAdded || f.Status == models.UploadFileStatusConverting):
			grouped = append(grouped, f)
		case f.UploadBookID == nil && f.Status == models.UploadFileStatusReady && take(f):
			grouped = append(grouped, f)
		}
	}
	groups := groupFiles(grouped)
	for i, f := range grouped {
		if f.UploadBookID != nil {
			continue
		}
		bookID, err := s.bookFor(ctx, db, upload, grouped, groups, i, bookStatus)
		if err != nil {
			return err
		}
		touched[bookID] = true
		f.UploadBookID = &bookID
		f.UpdatedAt = s.now()
		if _, err := db.NewUpdate().Model(f).Column("upload_book_id", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	return nil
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
			target, err = s.bookGoingTo(ctx, db, upload, r, bookID)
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
// Book bookID, made when there's none.
func (s *Service) bookGoingTo(ctx context.Context, db bun.IDB, upload *models.Upload, r *review, bookID int) (*models.UploadBook, error) {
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
		Answer: ptr(models.UploadBookAnswerExisting),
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
	for _, f := range r.files {
		if f.Status != models.UploadFileStatusWaiting && f.Status != models.UploadFileStatusChecking {
			continue
		}
		if other, _, _ := strings.Cut(f.Folder, "/"); other == top {
			return true
		}
	}
	return false
}

// folderBook is the Book in the review that the main files in folder, or
// in the nearest folder above it with any, all belong to, nil when they
// make more than one or there are none. For a PDF, one of them must be
// something other than a PDF, as a Scan requires.
func (r *review) folderBook(folder string, pdf bool) *models.UploadBook {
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
			if found && *bookID != *f.UploadBookID {
				return nil
			}
			found, bookID = true, f.UploadBookID
			if t := mainType(f); t != models.FileTypePDF {
				nonPDF = true
			}
		}
		if !found {
			continue
		}
		book := r.book(*bookID)
		if book == nil || book.Status != models.UploadBookStatusReview || (pdf && !nonPDF) {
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

// bookFor is the Book file i of files joins: the first Book in the review
// that a file of its group is in, or a new Book named for it.
func (s *Service) bookFor(ctx context.Context, db bun.IDB, upload *models.Upload, files []*models.UploadFile, groups []int, i int, bookStatus map[int]string) (int, error) {
	for j, other := range files {
		if groups[j] != groups[i] || other.UploadBookID == nil {
			continue
		}
		if bookStatus[*other.UploadBookID] != models.UploadBookStatusReview {
			continue
		}
		// A Book named by a file with no authors takes the first that has
		// them.
		if len(files[i].Authors) > 0 {
			_, err := db.NewUpdate().Model((*models.UploadBook)(nil)).
				Set("authors = ?", files[i].Authors).
				Set("updated_at = ?", s.now()).
				Where("id = ?", *other.UploadBookID).
				Where("authors = '[]'").
				Exec(ctx)
			if err != nil {
				return 0, errors.WithStack(err)
			}
		}
		return *other.UploadBookID, nil
	}
	f := files[i]
	now := s.now()
	book := &models.UploadBook{
		CreatedAt:     now,
		UpdatedAt:     now,
		UploadID:      upload.ID,
		Title:         fileTitle(f),
		Authors:       f.Authors,
		Status:        models.UploadBookStatusReview,
		LibraryID:     upload.LibraryID,
		LibraryPathID: upload.LibraryPathID,
	}
	if book.Authors == nil {
		book.Authors = models.StringList{}
	}
	if _, err := db.NewInsert().Model(book).Exec(ctx); err != nil {
		return 0, errors.WithStack(err)
	}
	bookStatus[book.ID] = book.Status
	return book.ID, nil
}

// fileTitle is the title a file gives its Book: its metadata's, else its
// name without the extension.
func fileTitle(f *models.UploadFile) string {
	if f.Title != nil && *f.Title != "" {
		return *f.Title
	}
	return strings.TrimSuffix(f.Name, models.FileExtensionForPath(f.Name))
}

// groupFiles groups files by the book they're of, by title and author or a
// shared identifier, and returns each file's group.
func groupFiles(files []*models.UploadFile) []int {
	keys := make([]bookmatch.Key, len(files))
	for i, f := range files {
		identity := bookmatch.Identity{Title: fileTitle(f), Authors: f.Authors, TitleOnly: len(f.Authors) == 0}
		for _, id := range f.Identifiers {
			if kind, value, ok := strings.Cut(id, ":"); ok {
				identity.Identifiers = append(identity.Identifiers, bookmatch.Identifier{Type: kind, Value: value})
			}
		}
		keys[i] = bookmatch.Prepare(identity)
	}
	return bookmatch.Group(keys)
}
