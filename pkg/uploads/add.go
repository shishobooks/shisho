package uploads

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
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
type addError struct{ reason string }

func (e *addError) Error() string { return e.reason }

// Add adds every Book in the review whose files have all arrived, one at a
// time in the background, while the rest keep arriving.
func (s *Service) Add(ctx context.Context, user *models.User, payload ChangePayload) (UploadResponse, error) {
	queued := 0
	resp, err := s.change(ctx, user, payload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		res, err := tx.NewUpdate().Model((*models.UploadBook)(nil)).
			Set("status = ?", models.UploadBookStatusQueued).
			Set("error = NULL").
			Set("updated_at = ?", s.now()).
			Where("upload_id = ?", upload.ID).
			Where("status = ?", models.UploadBookStatusReview).
			Where("library_path_id IS NOT NULL").
			Where("EXISTS (SELECT 1 FROM upload_files WHERE upload_book_id = ub.id AND status = ?)", models.UploadFileStatusReady).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return ErrNothingReady
		}
		queued = int(n)
		if _, running := s.adding.LoadOrStore(upload.ID, true); !running {
			uploadID := upload.ID
			s.background(func(ctx context.Context) { s.runAdder(ctx, uploadID) })
		}
		return nil
	})
	if err == nil && queued == 0 {
		return resp, ErrNothingReady
	}
	return resp, err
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
				reason = &addError{"Shisho couldn't add this book. The server log says why."}
			}
			if err := s.rollback(ctx, book, reason.reason); err != nil {
				logger.FromContext(ctx).Err(err).Error("failed to take back an uploaded book", logger.Data{"upload_book_id": book.ID})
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

// addBook places one Book's files in a folder of its own in its Library and
// imports them. Access, the destination, and free space are checked again
// first, since any can have changed since the Book was reviewed.
func (s *Service) addBook(ctx context.Context, upload *models.Upload, book *models.UploadBook) error {
	user, err := auth.LoadUser(ctx, s.db, auth.LoadUserOptions{ID: &upload.UserID})
	if err != nil {
		if isNoRows(err) {
			return &addError{"You can no longer add books."}
		}
		return err
	}
	if !user.HasPermission(models.ResourceUploads, models.OperationWrite) {
		return &addError{"You can no longer add books."}
	}
	if book.LibraryID == nil || book.LibraryPathID == nil {
		return &addError{"Choose where this book goes."}
	}
	lib, libPath, err := s.destination(ctx, user, *book.LibraryID, *book.LibraryPathID)
	switch {
	case errors.Is(err, ErrNoLibraryAccess):
		return &addError{"You can no longer add books to this library."}
	case errors.Is(err, ErrDestination):
		return &addError{"This library folder is gone. Choose another."}
	case err != nil:
		return err
	}
	if reason := pathProblem(libPath.Filepath); reason != nil {
		return &addError{*reason}
	}

	var files []*models.UploadFile
	err = s.db.NewSelect().Model(&files).
		Where("uf.upload_book_id = ?", book.ID).
		Where("uf.status = ?", models.UploadFileStatusReady).
		Order("uf.position").
		Scan(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	if len(files) == 0 {
		return &addError{"This book has no files left to add."}
	}
	var size int64
	for _, f := range files {
		size += f.Size
	}
	if !sameDisk(s.dir(), libPath.Filepath) {
		free, err := s.freeSpace(libPath.Filepath)
		if err != nil {
			return err
		}
		if free-size < FreeSpaceReserve {
			return &addError{"There isn't enough free space in the library folder for this book."}
		}
	}

	folder, release, err := s.makeFolder(ctx, libPath.Filepath, book, files)
	if err != nil {
		return err
	}
	defer release()
	book.Folder = &folder
	book.UpdatedAt = s.now()
	if _, err := s.db.NewUpdate().Model(book).Column("folder", "updated_at").WherePK().Exec(ctx); err != nil {
		return errors.WithStack(err)
	}

	// Each file is placed and imported before the next is placed, so a
	// file still to come is never in the folder an import looks through for
	// supplements.
	taken := map[string]bool{}
	bookID := 0
	for _, f := range files {
		final := filepath.Join(folder, uniqueName(placedName(f), taken))
		f.PlacedPath, f.UpdatedAt = &final, s.now()
		if _, err := s.db.NewUpdate().Model(f).Column("placed_path", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		temp := tempPath(final)
		if err := fileutils.MoveFile(s.heldPath(f), temp); err != nil {
			return err
		}
		if err := fileutils.MoveNoReplace(temp, final); err != nil {
			return err
		}
		s.removeHeld(f)

		if s.beforeImport != nil {
			s.beforeImport(*f.PlacedPath)
		}
		fileID, importedBook, err := s.importer.ImportUpload(ctx, lib.ID, *f.PlacedPath)
		if err != nil {
			return err
		}
		f.FileID, f.UpdatedAt = &fileID, s.now()
		if _, err := s.db.NewUpdate().Model(f).Column("file_id", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		if bookID != 0 && importedBook != bookID {
			return errors.Errorf("the files of upload book %d were imported as different books", book.ID)
		}
		bookID = importedBook
	}
	if err := s.importer.OrganizeUploadedBook(ctx, bookID, lib.OrganizeFileStructure); err != nil {
		return err
	}

	unlock := s.lock(upload.ID)
	defer unlock()
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		now := s.now()
		book.Status, book.BookID, book.Error, book.UpdatedAt = models.UploadBookStatusAdded, &bookID, nil, now
		if _, err := tx.NewUpdate().Model(book).Column("status", "book_id", "error", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		_, err := tx.NewUpdate().Model((*models.UploadFile)(nil)).
			Set("status = ?", models.UploadFileStatusAdded).
			Set("updated_at = ?", now).
			Where("upload_book_id = ?", book.ID).
			Where("status = ?", models.UploadFileStatusReady).
			Exec(ctx)
		return errors.WithStack(err)
	})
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
		if err := s.takeBackTemp(f); err != nil {
			failed = err
		}
	}
	for _, f := range files {
		if err := s.takeBack(ctx, f); err != nil {
			failed = err
			continue
		}
		if _, err := os.Stat(s.heldPath(f)); err != nil {
			failed = errors.Errorf("%s wasn't taken back", f.Name)
			continue
		}
		f.PlacedPath, f.FileID, f.UpdatedAt = nil, nil, s.now()
		if _, err := s.db.NewUpdate().Model(f).Column("placed_path", "file_id", "updated_at").WherePK().Exec(ctx); err != nil {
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

// takeBackTemp returns a file's temporary copy to upload_dir. While it's
// there it's the whole file, and the placed name is a copy of it cut short
// or the same file linked, which is removed. A file there that isn't one of
// these, as one another program put there, is left alone.
func (s *Service) takeBackTemp(f *models.UploadFile) error {
	if f.PlacedPath == nil {
		return nil
	}
	held, final, temp := s.heldPath(f), *f.PlacedPath, tempPath(*f.PlacedPath)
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

// takeBack returns one file of a Book that couldn't be finished to
// upload_dir, removing the File it was imported as, wherever organizing
// moved it. A temporary copy is taken back first, by takeBackTemp.
func (s *Service) takeBack(ctx context.Context, f *models.UploadFile) error {
	held := s.heldPath(f)
	fileID := f.FileID
	if fileID == nil && f.PlacedPath != nil {
		// Imported before its File was recorded, as when Shisho stopped
		// right after.
		known := &models.File{}
		err := s.db.NewSelect().Model(known).Where("filepath = ?", *f.PlacedPath).Scan(ctx)
		if err == nil {
			fileID = &known.ID
		} else if !isNoRows(err) {
			return errors.WithStack(err)
		}
	}
	if fileID != nil {
		if err := s.importer.RemoveUploadedFile(ctx, *fileID, held); err != nil && !isNoRows(err) {
			return err
		}
	}
	if f.PlacedPath == nil {
		return nil
	}
	if _, err := os.Stat(held); err == nil {
		// Taken back already, by its File's removal or from its
		// temporary copy.
		return nil
	}
	if _, err := os.Stat(*f.PlacedPath); err != nil {
		return nil
	}
	return fileutils.MoveFile(*f.PlacedPath, held)
}
