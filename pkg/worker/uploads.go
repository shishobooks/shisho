package worker

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/search"
)

// The worker is how an Upload reads its files and adds them (ADR 0040): it
// parses them with the parsers a Scan uses, plugins' included, and imports
// them through the Scan's own path with enrichers off. While a Book is being
// added its folder is claimed, so neither a Scan nor the folder monitor
// imports a file there first, groups it by folder, or enriches it.

// ErrUploadMislabeled is a file whose contents aren't the type its name
// says, which the parser would refuse or misread.
var ErrUploadMislabeled = errors.New("the file's contents aren't the type its name says")

// ParseUpload reads the metadata of a file held for an Upload, as a Scan
// would read it in a Library. A DRM-protected file returns
// mediafile.ErrDRMProtected.
// Its Title is the one a Scan would give a Book of it on its own: the
// metadata's, else one from name, the file's name as chosen.
func (w *Worker) ParseUpload(ctx context.Context, path, name, fileType string) (*mediafile.ParsedMetadata, error) {
	if _, expected, err := checkExpectedMimeType(path); err != nil {
		return nil, err
	} else if !expected {
		return nil, ErrUploadMislabeled
	}
	metadata, err := w.parseFileMetadata(ctx, path, fileType)
	if err != nil {
		return nil, err
	}
	if metadata == nil {
		metadata = &mediafile.ParsedMetadata{}
	}
	metadata.Title = deriveInitialTitle(name, true, metadata)
	return metadata, nil
}

// UploadFileTypeSupported reports whether a file of fileType can be added
// as a Book's main file: a built-in ebook or comic type, or one a plugin's
// file parser opens.
func (w *Worker) UploadFileTypeSupported(fileType string) bool {
	if models.IsBuiltInFileType(fileType) {
		return true
	}
	if w.pluginManager == nil {
		return false
	}
	_, ok := w.pluginManager.RegisteredFileExtensions()[fileType]
	return ok
}

// ImportUpload imports a file an Upload placed in a Library, through the
// Scan's import path with enrichers off, and returns the File and Book it
// made. Files placed in one folder join one Book.
func (w *Worker) ImportUpload(ctx context.Context, libraryID int, path string) (fileID, bookID int, err error) {
	result, err := w.scanInternal(ctx, ScanOptions{FilePath: path, LibraryID: libraryID, SkipPlugins: true}, nil)
	if err != nil {
		return 0, 0, err
	}
	if result == nil || result.File == nil || result.Book == nil {
		return 0, 0, errors.Errorf("%s wasn't imported", path)
	}
	return result.File.ID, result.Book.ID, nil
}

// OrganizeUploadedBook names and places a Book an Upload added the way a
// Scan would in a Library that organizes its files, indexes it for search,
// and queues the hashes a Scan queues for new Files.
func (w *Worker) OrganizeUploadedBook(ctx context.Context, bookID int, organize bool) error {
	book, err := w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &bookID})
	if err != nil {
		return err
	}
	if organize {
		if err := w.bookService.UpdateBook(ctx, book, books.UpdateBookOptions{OrganizeFiles: true}); err != nil {
			return err
		}
		book, err = w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &bookID})
		if err != nil {
			return err
		}
		for _, f := range book.Files {
			w.ignoreMonitorPath(f.Filepath)
		}
	}
	if w.searchService != nil {
		// Importing a new file leaves its indexing to the caller, as the
		// monitor does for a Book it creates. With no earlier relations,
		// every one the Book has is indexed.
		log := logger.FromContext(ctx)
		w.indexBookRelations(ctx, book, bookRelationsSnapshot{}, func(msg string, data logger.Data) { log.Warn(msg, data) })
		w.searchService.ReindexAffected(ctx, &search.Affected{BookIDs: []int{book.ID}})
	}
	if err := EnsureHashGenerationJob(ctx, w.jobService, book.LibraryID); err != nil {
		logger.FromContext(ctx).Warn("failed to ensure hash generation job", logger.Data{"error": err.Error()})
	}
	return nil
}

// RemoveUploadedFile takes back a File an Upload added when its Book can't
// be finished: it moves the file to heldPath and removes the File through
// the Scan's path for a file gone from disk, which deletes the Book with
// its last File and cleans up the folder.
func (w *Worker) RemoveUploadedFile(ctx context.Context, fileID int, heldPath string) error {
	file, err := w.bookService.RetrieveFile(ctx, books.RetrieveFileOptions{ID: &fileID})
	if errors.Is(err, errcodes.NotFound("File")) {
		// Removed already, as by a Scan.
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := os.Stat(file.Filepath); err == nil {
		if err := fileutils.MoveFile(file.Filepath, heldPath); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return errors.WithStack(err)
	}
	_, err = w.scanInternal(ctx, ScanOptions{FileID: fileID}, nil)
	return err
}

// uploadClaims are the folders Uploads are adding Books to.
type uploadClaims struct {
	mu   sync.RWMutex
	dirs map[string]int
}

// ClaimUploadFolder keeps Scans and the folder monitor out of dir until
// release is called: a Scan counts the files there as present but leaves
// them alone, and the monitor ignores them.
func (w *Worker) ClaimUploadFolder(dir string) (release func()) {
	dir = filepath.Clean(dir)
	w.uploadClaims.mu.Lock()
	if w.uploadClaims.dirs == nil {
		w.uploadClaims.dirs = map[string]int{}
	}
	w.uploadClaims.dirs[dir]++
	w.uploadClaims.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			w.uploadClaims.mu.Lock()
			defer w.uploadClaims.mu.Unlock()
			if w.uploadClaims.dirs[dir]--; w.uploadClaims.dirs[dir] <= 0 {
				delete(w.uploadClaims.dirs, dir)
			}
		})
	}
}

// claimedByUpload reports whether path is in, or is, a folder an Upload is
// adding a Book to.
func (w *Worker) claimedByUpload(path string) bool {
	w.uploadClaims.mu.RLock()
	defer w.uploadClaims.mu.RUnlock()
	if len(w.uploadClaims.dirs) == 0 {
		return false
	}
	path = filepath.Clean(path)
	for dir := range w.uploadClaims.dirs {
		if path == dir || strings.HasPrefix(path, dir+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// uploadExpiryInterval is how often Uploads idle too long are ended.
const uploadExpiryInterval = time.Hour

// startUploads picks up the Uploads Shisho stopped partway through, says
// why uploading is off when it is, and ends idle Uploads from then on.
func (w *Worker) startUploads() {
	if w.uploads == nil {
		return
	}
	w.uploads.Recover(w.ctx)
	if reason, err := w.uploads.DisabledReason(w.ctx); err != nil {
		w.log.Err(err).Warn("failed to check the upload folder")
	} else if reason != nil {
		w.log.Warn(*reason)
	}
	go func() {
		ticker := time.NewTicker(uploadExpiryInterval)
		defer ticker.Stop()
		for {
			if err := w.uploads.Expire(w.ctx); err != nil && w.ctx.Err() == nil {
				w.log.Err(err).Error("failed to end idle uploads")
			}
			select {
			case <-w.ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}
