package uploads

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/gabriel-vasile/mimetype"
	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// Input Conversions run before the review (ADR 0040), with the converters
// of the Library a Book is going to, in that Library's order, so what the
// user reviews is what's added. The original is held until the Book is
// added, and converted again only when the Book goes to a Library whose
// converters for its type, or their order, differ.

// conversion is what a Library's converters made of an uploaded file.
type conversion struct {
	storageID string
	fileType  string
	size      int64
	with      convertedWith
}

// convertedWith names the converters that made a file: the Library's that
// read its type, in order, and the one whose output it is. From is what
// the original was, as a type such as rar.
type convertedWith struct {
	Order []string `json:"order"`
	By    string   `json:"by"`
	From  string   `json:"from,omitempty"`
}

func (c *conversion) apply(f *models.UploadFile) {
	// A struct of strings always marshals.
	raw, _ := json.Marshal(c.with)
	with := string(raw)
	f.ConvertedStorageID = &c.storageID
	f.ConvertedFileType = &c.fileType
	f.ConvertedSize = &c.size
	f.ConvertedWith = &with
}

func clearConversion(f *models.UploadFile) {
	f.ConvertedStorageID, f.ConvertedFileType, f.ConvertedSize, f.ConvertedWith = nil, nil, nil, nil
}

func withOf(f *models.UploadFile) convertedWith {
	var with convertedWith
	if f.ConvertedWith != nil {
		if err := json.Unmarshal([]byte(*f.ConvertedWith), &with); err != nil {
			// Only apply writes it, so this never happens.
			logger.New().Warn("an uploaded file's converters can't be read", logger.Data{"upload_file_id": f.ID, "error": err.Error()})
			return convertedWith{}
		}
	}
	if with.From == "" && f.FileType != nil {
		with.From = *f.FileType
	}
	return with
}

// convertedPath is where a converted file is held.
func (s *Service) convertedPath(storageID string) string {
	return filepath.Join(s.dir(), storageID)
}

// withExtension is name with the extension of the converted file held
// under storageID, the name a converted file is read and added under.
func withExtension(name, storageID string) string {
	return strings.TrimSuffix(name, models.FileExtensionForPath(name)) + strings.ToLower(models.FileExtensionForPath(storageID))
}

// removeConverted deletes a held converted file and its record.
func (s *Service) removeConverted(storageID string) {
	for _, path := range []string{s.convertedPath(storageID), s.convertedPath(storageID) + ".info"} {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			logger.New().Warn("failed to delete a converted upload", logger.Data{"path": path, "error": err.Error()})
		}
	}
}

// startingLibrary is the Library a file not yet in a Book is going to: the
// Book "Add files" was chosen on's, else where the Upload's new Books
// start. It's 0 when there's none.
func (s *Service) startingLibrary(ctx context.Context, upload *models.Upload) (int, error) {
	if upload.BookID != nil {
		book := &models.Book{}
		err := s.db.NewSelect().Model(book).Column("library_id").Where("b.id = ?", *upload.BookID).Scan(ctx)
		if err == nil {
			return book.LibraryID, nil
		}
		if !isNoRows(err) {
			return 0, errors.WithStack(err)
		}
	}
	if upload.LibraryID != nil {
		return *upload.LibraryID, nil
	}
	return 0, nil
}

// convertFor converts a file Shisho can't open with libraryID's
// converters. It reports whether a converter of any Library the user can
// access reads its type, so it can be added from one, unless this one has
// converters for it that made nothing of it, which says the file is what
// can't be converted.
func (s *Service) convertFor(ctx context.Context, user *models.User, f *models.UploadFile, libraryID int) (*conversion, bool, error) {
	if libraryID != 0 {
		conv, err := s.convert(ctx, f, libraryID)
		if err != nil {
			return nil, false, err
		}
		if conv != nil {
			return conv, true, nil
		}
		order, err := s.importer.UploadConverters(ctx, libraryID, f.Name, s.heldPath(f))
		if err != nil {
			return nil, false, err
		}
		if len(order) > 0 {
			return nil, false, nil
		}
	}
	if user == nil {
		return nil, false, nil
	}
	libs, err := s.accessibleLibraries(ctx, user)
	if err != nil {
		return nil, false, err
	}
	for _, id := range libs {
		names, err := s.importer.UploadConverters(ctx, id, f.Name, s.heldPath(f))
		if err != nil {
			return nil, false, err
		}
		if len(names) > 0 {
			return nil, true, nil
		}
	}
	return nil, false, nil
}

func (s *Service) accessibleLibraries(ctx context.Context, user *models.User) ([]int, error) {
	if ids := user.GetAccessibleLibraryIDs(); ids != nil {
		return ids, nil
	}
	var ids []int
	err := s.db.NewSelect().Model((*models.Library)(nil)).Column("id").Order("id").Scan(ctx, &ids)
	return ids, errors.WithStack(err)
}

// convert offers the held file to libraryID's converters, under its own
// name, since a converter may name what it makes after it, and holds what
// the first to convert it made. It's nil when none did.
func (s *Service) convert(ctx context.Context, f *models.UploadFile, libraryID int) (*conversion, error) {
	order, err := s.importer.UploadConverters(ctx, libraryID, f.Name, s.heldPath(f))
	if err != nil || len(order) == 0 {
		return nil, err
	}
	work, err := fileutils.MkdirTemp(s.dir(), ".convert-*", 0o700)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	source := filepath.Join(work, placedName(f))
	if err := os.Link(s.heldPath(f), source); err != nil {
		if err := fileutils.CopyNoReplace(s.heldPath(f), source); err != nil {
			return nil, err
		}
	}
	output, by, err := s.importer.ConvertUpload(ctx, libraryID, source, work)
	if err != nil || output == "" {
		return nil, err
	}
	storageID, err := newStorageID(output)
	if err != nil {
		return nil, err
	}
	held := s.convertedPath(storageID)
	// The record first, so clearing upload_dir after a restart finds it.
	if err := fileutils.WriteFileAtomic(held+".info", []byte(`{"ID":"`+storageID+`"}`), 0o600); err != nil {
		return nil, err
	}
	if err := fileutils.MoveFile(output, held); err != nil {
		s.removeConverted(storageID)
		return nil, err
	}
	info, err := os.Stat(held)
	if err != nil {
		s.removeConverted(storageID)
		return nil, errors.WithStack(err)
	}
	return &conversion{
		storageID: storageID,
		fileType:  models.FileTypeForPath(output),
		size:      info.Size(),
		with:      convertedWith{Order: order, By: by, From: originalKind(source, *f.FileType)},
	}, nil
}

// originalKind is what a converted file was: its type, or for a type
// Shisho opens, since only a file that isn't what its name says is
// converted, what it is instead, such as rar for a .cbz.
func originalKind(path, fileType string) string {
	if models.IsBuiltInFileType(fileType) {
		if mtype, err := mimetype.DetectFile(path); err == nil && mtype.Extension() != "" {
			return strings.TrimPrefix(mtype.Extension(), ".")
		}
	}
	return fileType
}

// reconvert converts again, in the background, each convertible file of the
// Books in bookIDs whose Library's converters for its type differ from
// those that made what it holds. Such a file is converting until then, and
// its Book can't be added. Callers don't hold the Upload's lock.
func (s *Service) reconvert(ctx context.Context, upload *models.Upload, bookIDs []int) error {
	if len(bookIDs) == 0 {
		return nil
	}
	unlock := s.lock(upload.ID)
	var files []*models.UploadFile
	err := s.db.NewSelect().Model(&files).
		Join("JOIN upload_books AS ub ON ub.id = uf.upload_book_id").
		Where("uf.upload_book_id IN (?)", bun.List(bookIDs)).
		Where("uf.convertible").
		Where("uf.status IN (?)", bun.List([]string{models.UploadFileStatusReady, models.UploadFileStatusConverting})).
		Where("ub.status = ?", models.UploadBookStatusReview).
		Scan(ctx)
	if err != nil {
		unlock()
		return errors.WithStack(err)
	}
	r, err := s.loadReview(ctx, s.db, upload)
	unlock()
	if err != nil {
		return err
	}
	libraryOf := map[int]int{}
	for _, b := range r.books {
		libraryOf[b.ID] = r.libraryOf(b)
	}
	for _, f := range files {
		libraryID := libraryOf[*f.UploadBookID]
		order := []string{}
		if libraryID != 0 {
			order, err = s.importer.UploadConverters(ctx, libraryID, f.Name, s.heldPath(f))
			if err != nil {
				return err
			}
		}
		if f.Status == models.UploadFileStatusReady && slices.Equal(order, withOf(f).Order) && (len(order) == 0) == (f.ConvertedStorageID == nil) {
			continue
		}
		if err := s.startConverting(ctx, upload, f.ID); err != nil {
			return err
		}
	}
	return nil
}

// startConverting drops what a file holds converted and converts it again
// in the background for the Library its Book goes to now, unless that
// Library's converters made what it holds. The Library is read under the
// Upload's lock, since the Book may have gone elsewhere since its caller
// looked.
func (s *Service) startConverting(ctx context.Context, upload *models.Upload, fileID int) error {
	unlock := s.lock(upload.ID)
	defer unlock()
	r, err := s.loadReview(ctx, s.db, upload)
	if err != nil {
		return err
	}
	var current *models.UploadFile
	for _, f := range r.files {
		if f.ID == fileID {
			current = f
		}
	}
	if current == nil || current.Status != models.UploadFileStatusReady && current.Status != models.UploadFileStatusConverting || current.UploadBookID == nil {
		return nil
	}
	// Never under a Book being added, which places what the file holds.
	book := r.book(*current.UploadBookID)
	if book == nil || book.Status != models.UploadBookStatusReview {
		return nil
	}
	libraryID := r.libraryOf(book)
	order := []string{}
	if libraryID != 0 {
		if order, err = s.importer.UploadConverters(ctx, libraryID, current.Name, s.heldPath(current)); err != nil {
			return err
		}
	}
	if current.Status == models.UploadFileStatusReady && slices.Equal(order, withOf(current).Order) && (len(order) == 0) == (current.ConvertedStorageID == nil) {
		return nil
	}
	old := current.ConvertedStorageID
	clearConversion(current)
	current.Status, current.UpdatedAt = models.UploadFileStatusConverting, s.now()
	if _, err := s.db.NewUpdate().Model(current).Column("status", "converted_storage_id", "converted_file_type", "converted_size", "converted_with", "updated_at").WherePK().Exec(ctx); err != nil {
		return errors.WithStack(err)
	}
	if old != nil {
		s.removeConverted(*old)
	}
	s.publish(upload)
	s.background(func(ctx context.Context) { s.finishConverting(ctx, upload.ID, fileID, libraryID) })
	return nil
}

// finishConverting converts a file that's converting for libraryID, unless
// its Book has gone to another Library since, which converts it in turn.
func (s *Service) finishConverting(ctx context.Context, uploadID, fileID, libraryID int) {
	select {
	case s.checking <- struct{}{}:
		defer func() { <-s.checking }()
	case <-ctx.Done():
		return
	}
	log := logger.FromContext(ctx)
	f := &models.UploadFile{}
	if err := s.db.NewSelect().Model(f).Where("uf.id = ?", fileID).Scan(ctx); err != nil {
		if !isNoRows(err) && ctx.Err() == nil {
			log.Err(err).Error("failed to find an uploaded file to convert", logger.Data{"upload_file_id": fileID})
		}
		return
	}
	var conv *conversion
	var metadata *mediafile.ParsedMetadata
	if libraryID != 0 {
		var err error
		conv, err = s.convert(ctx, f, libraryID)
		if err != nil && ctx.Err() == nil {
			log.Err(err).Error("failed to convert an uploaded file", logger.Data{"upload_file_id": fileID})
		}
	}
	if conv != nil {
		// Read as the first conversion was, so what's added is what Shisho
		// can open, and its Book is matched by what it says.
		var err error
		metadata, err = s.importer.ParseUpload(ctx, s.convertedPath(conv.storageID), withExtension(f.Name, conv.storageID), conv.fileType)
		if err != nil {
			if ctx.Err() == nil {
				log.Warn("an uploaded file's conversion can't be opened", logger.Data{"upload_file_id": fileID, "error": err.Error()})
			}
			s.removeConverted(conv.storageID)
			conv = nil
		}
	}
	if ctx.Err() != nil {
		if conv != nil {
			s.removeConverted(conv.storageID)
		}
		return
	}
	unlock := s.lock(uploadID)
	defer unlock()
	// What was made is dropped when the file no longer wants it, or it
	// can't be recorded; the next start converts a file left converting.
	discard := func(err error) {
		if err != nil && !isNoRows(err) {
			log.Err(err).Error("failed to record a converted upload", logger.Data{"upload_file_id": fileID})
		}
		if conv != nil {
			s.removeConverted(conv.storageID)
		}
	}
	current := &models.UploadFile{}
	if err := s.db.NewSelect().Model(current).Where("uf.id = ?", fileID).Scan(ctx); err != nil || current.Status != models.UploadFileStatusConverting || current.ConvertedStorageID != nil {
		discard(err)
		return
	}
	upload := &models.Upload{ID: uploadID}
	if err := s.db.NewSelect().Model(upload).WherePK().Scan(ctx); err != nil {
		discard(err)
		return
	}
	var book *models.UploadBook
	// The Book takes the converted file's title and authors when that's
	// its one main file, so it's matched by what's added.
	retitle := false
	if current.UploadBookID != nil {
		r, err := s.loadReview(ctx, s.db, upload)
		if err != nil {
			discard(err)
			return
		}
		book = r.book(*current.UploadBookID)
		if book != nil && r.libraryOf(book) != libraryID {
			// Sent elsewhere meanwhile, or its library's Book was deleted:
			// converted again for where it goes now, once this lets go.
			discard(nil)
			s.background(func(ctx context.Context) {
				if err := s.startConverting(ctx, upload, fileID); err != nil && ctx.Err() == nil {
					log.Err(err).Error("failed to convert an uploaded file again", logger.Data{"upload_file_id": fileID})
				}
			})
			return
		}
		if book != nil && !current.Supplement {
			// Named for it only when it's the Book's one main file, not
			// one left out as a copy.
			mains, itself := 0, false
			for _, g := range r.included(book.ID) {
				if !g.Supplement {
					mains++
					itself = itself || g.ID == current.ID
				}
			}
			retitle = mains == 1 && itself
		}
	}
	columns := []string{"status", "converted_storage_id", "converted_file_type", "converted_size", "converted_with", "updated_at"}
	if conv != nil {
		conv.apply(current)
		title := strings.TrimSpace(metadata.Title)
		current.Title, current.Authors, current.Identifiers = &title, bookAuthors(metadata.Authors), models.StringList{}
		for _, id := range metadata.Identifiers {
			current.Identifiers = append(current.Identifiers, id.Type+":"+id.Value)
		}
		columns = append(columns, "title", "authors", "identifiers")
		if retitle = retitle && title != ""; retitle {
			book.Title, book.Authors, book.UpdatedAt = title, current.Authors, s.now()
		}
	} else {
		retitle = false
	}
	current.Status, current.UpdatedAt = models.UploadFileStatusReady, s.now()
	// Loaded before the transaction, which holds the one connection.
	user, err := s.uploadUser(ctx, upload)
	if err == nil {
		err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if _, err := tx.NewUpdate().Model(current).Column(columns...).WherePK().Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
			if retitle {
				if _, err := tx.NewUpdate().Model(book).Column("title", "authors", "updated_at").WherePK().Exec(ctx); err != nil {
					return errors.WithStack(err)
				}
			}
			if current.UploadBookID == nil {
				return nil
			}
			return s.rematch(ctx, tx, upload, user, map[int]bool{*current.UploadBookID: true})
		})
	}
	if err != nil {
		discard(err)
		return
	}
	s.publish(upload)
}
