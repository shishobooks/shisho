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
	"github.com/shishobooks/shisho/pkg/bookmatch"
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
	path := s.heldPath(file)
	sum, sumErr := hashFile(path)
	var metadata *mediafile.ParsedMetadata
	parseErr := sumErr
	if parseErr == nil {
		fileType := ""
		if file.FileType != nil {
			fileType = *file.FileType
		}
		metadata, parseErr = s.importer.ParseUpload(ctx, path, file.Name, fileType)
	}
	if ctx.Err() != nil {
		// Shisho is stopping. The file is checked again on the next start.
		return nil
	}

	unlock := s.lock(file.UploadID)
	defer unlock()
	upload := &models.Upload{ID: file.UploadID}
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
		if _, err := s.db.NewUpdate().Model(file).Column("status", "problem", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		s.removeHeld(file)
	} else {
		file.Status = models.UploadFileStatusReady
		file.Sha256 = &sum
		title := strings.TrimSpace(metadata.Title)
		file.Title = &title
		file.Authors = bookAuthors(metadata.Authors)
		file.Identifiers = models.StringList{}
		for _, id := range metadata.Identifiers {
			file.Identifiers = append(file.Identifiers, id.Type+":"+id.Value)
		}
		err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if _, err := tx.NewUpdate().Model(file).Column("status", "sha256", "title", "authors", "identifiers", "updated_at").WherePK().Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
			return s.regroup(ctx, tx, upload)
		})
		if err != nil {
			return err
		}
	}
	if err := s.touch(ctx, s.db, upload, false); err != nil {
		return err
	}
	s.publish(upload)
	return nil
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

// regroup gives each ready file not yet in a Book one: the Book in the
// review whose files are of the same book by title and author, as
// bookmatch groups them, or a new Book. A file already in a Book never
// moves, and none joins a Book that was taken out or added.
func (s *Service) regroup(ctx context.Context, db bun.IDB, upload *models.Upload) error {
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
		if f.Status == models.UploadFileStatusReady || f.Status == models.UploadFileStatusAdded {
			grouped = append(grouped, f)
		}
	}
	groups := groupFiles(grouped)
	for i, f := range grouped {
		if f.UploadBookID != nil || f.Status != models.UploadFileStatusReady {
			continue
		}
		bookID, err := s.bookFor(ctx, db, upload, grouped, groups, i, bookStatus)
		if err != nil {
			return err
		}
		f.UploadBookID = &bookID
		f.UpdatedAt = s.now()
		if _, err := db.NewUpdate().Model(f).Column("upload_book_id", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	return nil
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
