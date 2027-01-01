package uploads

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// Create starts an Upload of the files the browser is about to send. A user
// has one Upload open at a time: one an Add completed is finished first,
// and otherwise ErrUploadOpen is returned. Hidden files, Shisho's
// own sidecars and covers, and files the supplement exclusion patterns
// match are left out. Empty files are listed as damaged and never sent. A
// file of a type Shisho can't open is sent, since a converter may make a
// Book's file of it, or it may be a supplement.
//
// From "Add files", payload.BookID names the library's Book every file
// goes to.
func (s *Service) Create(ctx context.Context, user *models.User, payload CreateUploadPayload) (UploadResponse, error) {
	s.ensureRecovered(ctx)
	if err := s.disabledFor(ctx, user); err != nil {
		return UploadResponse{}, err
	}

	if err := s.endIfDone(ctx, user); err != nil {
		return UploadResponse{}, err
	}

	now := s.now()
	var files []*models.UploadFile
	for _, in := range payload.Files {
		name := filepath.Base(filepath.Clean("/" + strings.ReplaceAll(in.Name, "\\", "/")))
		folder := cleanFolder(in.Folder)
		if s.skipped(name, folder) {
			continue
		}
		storageID, err := newStorageID(name)
		if err != nil {
			return UploadResponse{}, err
		}
		file := &models.UploadFile{
			CreatedAt:   now,
			UpdatedAt:   now,
			Position:    len(files) + 1,
			StorageID:   storageID,
			Name:        name,
			Folder:      folder,
			Size:        in.Size,
			ModifiedAt:  in.ModifiedAt,
			Status:      models.UploadFileStatusWaiting,
			Authors:     models.StringList{},
			Identifiers: models.StringList{},
			Narrators:   models.StringList{},
		}
		fileType := models.FileTypeForPath(name)
		file.FileType = &fileType
		if in.Size == 0 {
			file.Status, file.Problem = models.UploadFileStatusProblem, ptr(models.UploadFileProblemDamaged)
		}
		files = append(files, file)
	}
	if len(files) == 0 {
		return UploadResponse{}, ErrNoneUploadable
	}

	startLibrary := payload.LibraryID
	if payload.BookID != nil {
		found, err := libraryBooks(ctx, s.db, []int{*payload.BookID})
		if err != nil {
			return UploadResponse{}, err
		}
		book, ok := found[*payload.BookID]
		if !ok || !user.HasLibraryAccess(book.LibraryID) {
			return UploadResponse{}, ErrLibraryBookNotFound
		}
		startLibrary = &book.LibraryID
	}
	libraryID, libraryPathID, err := s.startingDestination(ctx, user, startLibrary)
	if err != nil {
		return UploadResponse{}, err
	}
	metadata, err := s.lastMetadata(ctx, user)
	if err != nil {
		return UploadResponse{}, err
	}
	upload := &models.Upload{
		CreatedAt:     now,
		UpdatedAt:     now,
		UserID:        user.ID,
		Status:        models.UploadStatusOpen,
		ActiveAt:      now,
		LibraryID:     libraryID,
		LibraryPathID: libraryPathID,
		BookID:        payload.BookID,
		Metadata:      metadata,
	}
	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewInsert().Model(upload).Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		for _, f := range files {
			f.UploadID = upload.ID
		}
		for chunk := range slices.Chunk(files, 500) {
			if _, err := tx.NewInsert().Model(&chunk).Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	})
	if err != nil {
		if isUniqueViolation(err) {
			return UploadResponse{}, ErrUploadOpen
		}
		return UploadResponse{}, err
	}
	s.publish(upload)
	return s.buildUploadResponse(ctx, upload)
}

// skipped reports whether a chosen file is left out of an Upload: hidden
// files and files in hidden folders, Shisho's sidecars and covers, and
// files the supplement exclusion patterns match.
func (s *Service) skipped(name, folder string) bool {
	if strings.HasPrefix(name, ".") {
		return true
	}
	for part := range strings.SplitSeq(folder, "/") {
		if strings.HasPrefix(part, ".") {
			return true
		}
	}
	lower := strings.ToLower(name)
	for _, pattern := range fileutils.ShishoSpecialFilePatterns {
		if matched, _ := filepath.Match(pattern, lower); matched {
			return true
		}
	}
	for _, pattern := range s.cfg.SupplementExcludePatterns {
		if strings.HasPrefix(pattern, ".") && strings.HasPrefix(name, pattern) {
			return true
		}
		if matched, _ := filepath.Match(pattern, name); matched || name == pattern {
			return true
		}
	}
	return false
}

// cleanFolder is the folder path a file was chosen in, with forward
// slashes and without empty or relative parts.
func cleanFolder(folder string) string {
	var parts []string
	for part := range strings.SplitSeq(strings.ReplaceAll(folder, "\\", "/"), "/") {
		part = strings.TrimSpace(part)
		if part == "" || part == "." || part == ".." {
			continue
		}
		parts = append(parts, part)
	}
	return strings.Join(parts, "/")
}

// newStorageID names a held file: random, so it says nothing of the user
// or the file, with the file's extension so it can be read by its type.
// storageIDPattern matches the names newStorageID makes.
var storageIDPattern = regexp.MustCompile(`^[0-9a-f]{32}(\.[^/]+)?$`)

func newStorageID(name string) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", errors.WithStack(err)
	}
	return hex.EncodeToString(b) + strings.ToLower(models.FileExtensionForPath(name)), nil
}

// endIfDone ends the user's open Upload when an Add completed it, and
// returns ErrUploadOpen when none has. One whose files were all taken out
// waits for the user, who can still put them back.
func (s *Service) endIfDone(ctx context.Context, user *models.User) error {
	for {
		existing, err := s.openUpload(ctx, s.db, user.ID)
		if errors.Is(err, ErrNoUpload) {
			return nil
		}
		if err != nil {
			return err
		}
		done, err := s.endLockedIfDone(ctx, user, existing.ID)
		if err != nil || done {
			return err
		}
		// Another request replaced the Upload first: check the new one.
	}
}

// endLockedIfDone is endIfDone for one Upload, under its lock. It returns
// false when the user's open Upload is no longer that one.
func (s *Service) endLockedIfDone(ctx context.Context, user *models.User, uploadID int) (bool, error) {
	unlock := s.lock(uploadID)
	defer unlock()
	// Read again under the lock, which a change may have held.
	existing, err := s.openUpload(ctx, s.db, user.ID)
	if errors.Is(err, ErrNoUpload) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if existing.ID != uploadID {
		return false, nil
	}
	if _, adding := s.adding.Load(existing.ID); adding {
		return false, ErrUploadOpen
	}
	r, err := s.loadReview(ctx, s.db, existing)
	if err != nil {
		return false, err
	}
	if !r.complete() {
		return false, ErrUploadOpen
	}
	return true, s.end(ctx, existing)
}

// hasPending reports whether an Upload still has a file to arrive, be
// checked, or be sorted into a Book, or a Book to add.
func (s *Service) hasPending(ctx context.Context, upload *models.Upload) (bool, error) {
	r, err := s.loadReview(ctx, s.db, upload)
	if err != nil {
		return false, err
	}
	return r.pending(), nil
}

// lastMetadata is the user's last choice of how Books get their metadata,
// which a new Upload starts on, and Identify the first time.
func (s *Service) lastMetadata(ctx context.Context, user *models.User) (string, error) {
	var last []string
	err := s.db.NewSelect().Model((*models.Upload)(nil)).Column("metadata").
		Where("user_id = ?", user.ID).
		Order("created_at DESC", "id DESC").
		Limit(1).
		Scan(ctx, &last)
	if err != nil {
		return "", errors.WithStack(err)
	}
	if len(last) == 0 {
		return models.UploadMetadataIdentify, nil
	}
	return last[0], nil
}

func ptr[T any](v T) *T { return &v }
