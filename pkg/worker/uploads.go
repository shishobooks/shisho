package worker

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gabriel-vasile/mimetype"
	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/plugins"
	"github.com/shishobooks/shisho/pkg/search"
	"github.com/shishobooks/shisho/pkg/uploads"
)

// The worker is how an Upload reads its files and adds them (ADR 0040): it
// parses them with the parsers a Scan uses, plugins' included, and imports
// them through the Scan's own path with enrichers off. While a Book is being
// added its folder is claimed, so neither a Scan nor the folder monitor
// imports a file there first, groups it by folder, or enriches it.

// ParseUpload reads the metadata of a file held for an Upload, as a Scan
// would read it in a Library. A DRM-protected file returns
// mediafile.ErrDRMProtected, and one whose contents aren't the type its
// name says returns uploads.ErrMislabeled, as a Scan checks before
// converting it.
// Its Title is the one a Scan would give a Book of it on its own: the
// metadata's, else one from name, the file's name as chosen.
func (w *Worker) ParseUpload(ctx context.Context, path, name, fileType string) (*mediafile.ParsedMetadata, error) {
	if _, expected, err := checkExpectedMimeType(path); err != nil {
		return nil, err
	} else if !expected {
		return nil, uploads.ErrMislabeled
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
// made. Files placed in one folder join one Book, or the Book opts names. A
// supplement is recorded as one of that Book's, as a Scan records the
// supplements in a Book's folder, and a main file the Scan's rules would
// make a supplement, as a PDF named like a map, stays a main file.
func (w *Worker) ImportUpload(ctx context.Context, libraryID int, path string, opts uploads.ImportOptions) (fileID, bookID int, err error) {
	if opts.Supplement {
		return w.importUploadedSupplement(ctx, libraryID, path, opts.IntoBookID)
	}
	result, err := w.scanInternal(ctx, ScanOptions{FilePath: path, LibraryID: libraryID, IntoBookID: opts.IntoBookID, SkipPlugins: true}, nil)
	if err != nil {
		return 0, 0, err
	}
	if result == nil || result.File == nil || result.Book == nil {
		return 0, 0, errors.Errorf("%s wasn't imported", path)
	}
	if result.File.FileRole == models.FileRoleSupplement {
		if err := w.bookService.PromoteSupplementToMain(ctx, result.File.ID); err != nil {
			return 0, 0, err
		}
	}
	return result.File.ID, result.Book.ID, nil
}

// importUploadedSupplement records the file at path as a supplement of
// bookID, or finds the one importing a main file beside it recorded.
func (w *Worker) importUploadedSupplement(ctx context.Context, libraryID int, path string, bookID int) (int, int, error) {
	if bookID == 0 {
		return 0, 0, errors.Errorf("%s is a supplement of no book", path)
	}
	existing, err := w.bookService.RetrieveFile(ctx, books.RetrieveFileOptions{Filepath: &path, LibraryID: &libraryID})
	if err == nil {
		if existing.BookID != bookID {
			return 0, 0, errors.Errorf("%s was imported into book %d, not %d", path, existing.BookID, bookID)
		}
		return existing.ID, existing.BookID, nil
	}
	if !errors.Is(err, errcodes.NotFound("File")) {
		return 0, 0, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return 0, 0, errors.WithStack(err)
	}
	modTime := info.ModTime()
	file := &models.File{
		LibraryID:      libraryID,
		BookID:         bookID,
		Filepath:       path,
		FileType:       models.FileTypeForPath(path),
		FileRole:       models.FileRoleSupplement,
		FilesizeBytes:  info.Size(),
		FileModifiedAt: &modTime,
	}
	if err := w.bookService.CreateFile(ctx, file); err != nil {
		return 0, 0, err
	}
	return file.ID, bookID, nil
}

// UploadConverters names the input converters of a Library that a held
// file named name, at path, is offered to, in the Library's order, as
// scope/id.
func (w *Worker) UploadConverters(ctx context.Context, libraryID int, name, path string) ([]string, error) {
	if w.pluginManager == nil {
		return []string{}, nil
	}
	runtimes, err := w.pluginManager.GetOrderedRuntimes(ctx, models.PluginHookInputConverter, libraryID)
	if err != nil {
		return nil, err
	}
	converters, err := uploadConverters(runtimes, name, path)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, c := range converters {
		names = append(names, c.key)
	}
	return names, nil
}

// uploadConverters are the converters among runtimes, in order, that an
// uploaded file named name, at path, is offered to: those that read its
// extension, as in a Scan. One with a built-in extension is converted only
// when its contents aren't of that type, such as a .cbz that is really a
// RAR, so it goes only to converters that read what it really is.
// It fails when the file can't be read to tell what it is.
func uploadConverters(runtimes []*plugins.Runtime, name, path string) ([]*inputConverter, error) {
	ext := fileExtension(name)
	expected, builtIn := extensionsToScan["."+ext]
	mislabeled := ""
	if builtIn {
		mtype, err := mimetype.DetectFile(path)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		if _, ok := expected[mtype.String()]; !ok {
			mislabeled = mtype.String()
		}
	}
	var out []*inputConverter
	for _, c := range newInputConverters(runtimes) {
		if c.handles(ext) && (!builtIn || (mislabeled != "" && c.readsMIME(mislabeled))) {
			out = append(out, c)
		}
	}
	return out, nil
}

// ConvertUpload offers the file at source to a Library's input converters
// that read its type, in order, and moves the first file one makes, of a
// type Shisho opens, into a folder in dir. It returns that file and the
// converter, or "" for both when none made one. Nothing is recorded: the
// file is held for an Upload, and RecordUploadConversion records it once
// it's added.
func (w *Worker) ConvertUpload(ctx context.Context, libraryID int, source, dir string) (string, string, error) {
	if w.pluginManager == nil {
		return "", "", nil
	}
	runtimes, err := w.pluginManager.GetOrderedRuntimes(ctx, models.PluginHookInputConverter, libraryID)
	if err != nil {
		return "", "", err
	}
	log := logger.FromContext(ctx)
	converters, err := uploadConverters(runtimes, source, source)
	if err != nil {
		return "", "", err
	}
	for _, c := range converters {
		output, err := w.convertUploadWith(ctx, c, source, dir)
		if err != nil {
			log.Warn("converter failed on an uploaded file", plugins.LogData(c.rt.Scope(), c.rt.PluginID(), logger.Data{"path": source, "error": err.Error()}))
			continue
		}
		if output != "" {
			return output, c.key, nil
		}
	}
	return "", "", nil
}

// convertUploadWith runs one converter on source, as a Scan does, and moves
// what it made into dir when Shisho opens it. Nothing is recorded, a time
// out included: a converter is offered an uploaded file only when it's
// checked and when its Book goes to a Library with other converters.
func (w *Worker) convertUploadWith(ctx context.Context, c *inputConverter, source, dir string) (string, error) {
	targetDir, err := fileutils.MkdirTemp(dir, ".convert-*", 0o700)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(targetDir)
	run := w.runConverter(ctx, c, source, targetDir)
	switch run.outcome {
	case runMade:
	case runNoMIME, runFailed:
		return "", run.err
	case runStrayOutput:
		return "", errors.Errorf("the converter's output %s isn't a file it made", run.output)
	case runUndeclaredType:
		return "", errors.Errorf("the converter made %s, which isn't a type it declares", filepath.Base(run.output))
	case runWrongMIME, runNothingToDo, runDeclined:
		return "", nil
	}
	if !w.UploadFileTypeSupported(models.FileTypeForPath(run.output)) {
		return "", errors.Errorf("the converter made %s, which Shisho doesn't open", filepath.Base(run.output))
	}
	// A folder of its own, since what it made may have the source's name,
	// as when a RAR named .cbz is repacked as a .cbz.
	outDir, err := fileutils.MkdirTemp(dir, ".converted-*", 0o700)
	if err != nil {
		return "", err
	}
	dest := filepath.Join(outDir, filepath.Base(run.output))
	if err := fileutils.MoveNoReplace(run.output, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// RecordUploadConversion records that converter (scope/id) made output
// from source, both placed in a Library by an Upload, as a Scan records a
// conversion it made: no later Scan converts source again.
func (w *Worker) RecordUploadConversion(ctx context.Context, converter, source, output string) error {
	if w.pluginManager == nil || w.pluginService == nil {
		return nil
	}
	scope, id, _ := strings.Cut(converter, "/")
	rt := w.pluginManager.GetRuntime(scope, id)
	if rt == nil {
		return errors.Errorf("converter %s isn't loaded", converter)
	}
	attempt, err := w.pluginService.CurrentConversionAttempt(ctx, rt)
	if err != nil {
		return err
	}
	stat, err := os.Stat(source)
	if err != nil {
		return errors.WithStack(err)
	}
	record := &models.PluginConversion{
		Scope:            scope,
		PluginID:         id,
		SourcePath:       source,
		SourceSize:       stat.Size(),
		SourceModifiedAt: stat.ModTime(),
		PluginVersion:    attempt.Version,
		CodeHash:         attempt.CodeHash,
		SettingsHash:     attempt.SettingsHash,
		Outcome:          models.PluginConversionConverted,
		OutputPath:       &output,
		OutputPlaced:     new(true),
	}
	if placed, err := os.Stat(output); err == nil {
		record.SetOutput(placed)
	}
	w.conversionMu.Lock()
	defer w.conversionMu.Unlock()
	return w.pluginService.SaveConversion(ctx, record)
}

// DeletesConvertedOriginals reports whether converter's originals are
// deleted once converted, by its setting.
func (w *Worker) DeletesConvertedOriginals(ctx context.Context, converter string) (bool, error) {
	if w.pluginManager == nil {
		return false, nil
	}
	scope, id, _ := strings.Cut(converter, "/")
	return w.pluginManager.DeletesOriginals(ctx, scope, id)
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
