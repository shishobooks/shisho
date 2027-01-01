package worker

import (
	"archive/zip"
	"context"
	"database/sql"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/gabriel-vasile/mimetype"
	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/aliases"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/cbz"
	"github.com/shishobooks/shisho/pkg/chapters"
	"github.com/shishobooks/shisho/pkg/covers"
	"github.com/shishobooks/shisho/pkg/epub"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/htmlutil"
	"github.com/shishobooks/shisho/pkg/joblogs"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/mobi"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp4"
	"github.com/shishobooks/shisho/pkg/orphanguard"
	"github.com/shishobooks/shisho/pkg/pdf"
	"github.com/shishobooks/shisho/pkg/plugins"
	"github.com/shishobooks/shisho/pkg/search"
	"github.com/shishobooks/shisho/pkg/seriesnum"
	"github.com/shishobooks/shisho/pkg/sidecar"
	"github.com/shishobooks/shisho/pkg/sortname"
)

// RelationshipUpdates holds all relationship data to be updated for a book.
// This enables bulk inserts for better scan performance. When used in parallel
// processing, callers should use ScanCache.LockBook to prevent race conditions.
type RelationshipUpdates struct {
	Authors    []*models.Author
	Narrators  []*models.Narrator
	BookGenres []*models.BookGenre
	BookTags   []*models.BookTag
	BookSeries []*models.BookSeries

	// Delete flags indicate which relationships should be cleared before inserting new ones
	DeleteAuthors   bool
	DeleteNarrators bool
	DeleteGenres    bool
	DeleteTags      bool
	DeleteSeries    bool

	// FileID is required when DeleteNarrators is true (narrators are per-file)
	FileID int
}

// UpdateBookRelationships updates all book relationships using the books service methods.
// A relationship flagged for deletion is replaced in place, so rows whose
// values the scan read again keep their ids and are left unwritten, and a
// Resync that reads the same values records nothing in the change log (ADR
// 0023). Unflagged relationships are only inserted.
// This method should be called with appropriate locking when used in parallel processing.
func (w *Worker) UpdateBookRelationships(ctx context.Context, bookID int, updates RelationshipUpdates) error {
	if updates.DeleteAuthors {
		if err := w.bookService.ReplaceAuthors(ctx, bookID, updates.Authors); err != nil {
			return errors.Wrap(err, "failed to replace authors")
		}
	} else if err := w.bookService.BulkCreateAuthors(ctx, updates.Authors); err != nil {
		return errors.Wrap(err, "failed to insert authors")
	}
	if updates.DeleteNarrators && updates.FileID != 0 {
		if err := w.bookService.ReplaceNarrators(ctx, updates.FileID, updates.Narrators); err != nil {
			return errors.Wrap(err, "failed to replace narrators")
		}
	} else if err := w.bookService.BulkCreateNarrators(ctx, updates.Narrators); err != nil {
		return errors.Wrap(err, "failed to insert narrators")
	}
	if updates.DeleteGenres {
		if err := w.bookService.ReplaceBookGenres(ctx, bookID, updates.BookGenres); err != nil {
			return errors.Wrap(err, "failed to replace genres")
		}
	} else if err := w.bookService.BulkCreateBookGenres(ctx, updates.BookGenres); err != nil {
		return errors.Wrap(err, "failed to insert genres")
	}
	if updates.DeleteTags {
		if err := w.bookService.ReplaceBookTags(ctx, bookID, updates.BookTags); err != nil {
			return errors.Wrap(err, "failed to replace tags")
		}
	} else if err := w.bookService.BulkCreateBookTags(ctx, updates.BookTags); err != nil {
		return errors.Wrap(err, "failed to insert tags")
	}
	if updates.DeleteSeries {
		if err := w.bookService.ReplaceBookSeries(ctx, bookID, updates.BookSeries); err != nil {
			return errors.Wrap(err, "failed to replace series")
		}
	} else if err := w.bookService.BulkCreateBookSeries(ctx, updates.BookSeries); err != nil {
		return errors.Wrap(err, "failed to insert series")
	}

	return nil
}

// ErrInvalidScanOptions is returned when ScanOptions validation fails.
var ErrInvalidScanOptions = errors.New("exactly one of FilePath, FileID, or BookID must be set")

// ScanOptions configures a scan operation.
//
// Entry points are mutually exclusive - exactly one of FilePath, FileID, or BookID must be set:
//   - FilePath: Batch scan mode - discover or create file/book records by path.
//     Requires LibraryID to be set.
//   - FileID: Single file resync - file already exists in DB. If the file no longer
//     exists on disk, it will be deleted from the database.
//   - BookID: Book resync - scan all files belonging to the book. If the book has
//     no files, it will be deleted.
type ScanOptions struct {
	// Entry points (mutually exclusive - exactly one must be set)
	FilePath string // Batch scan: discover/create by path
	FileID   int    // Single file resync: file already in DB
	BookID   int    // Book resync: scan all files in book

	// Context (required for FilePath mode)
	LibraryID int
	// IntoBookID is the Book a new file joins (FilePath mode), as an Upload
	// adding a file to a Book chosen for it. Without it, the file's folder
	// and name decide.
	IntoBookID int

	// Behavior
	ForceRefresh  bool // Bypass priority checks, overwrite all metadata
	SkipPlugins   bool // Skip enricher plugins, use only file-embedded metadata
	Reset         bool // Wipe all metadata before scanning (reset to file-only state)
	BookResetDone bool // Book-level wipe already done by scanBook (skip in scanFileByID)
	// ScanUnchanged sends a known main File whose size and modified time
	// haven't changed through scanFileByID anyway (FilePath mode only), as
	// the library-wide Scan for new metadata does. Without it, a batch scan
	// skips such a File. A cache is required, as ProcessScanJob passes.
	ScanUnchanged bool
	// Reimport marks a File already in the library imported again as new,
	// because its Book went missing (scanOrphanedFile), so a scan that
	// enriches known Files with one plugin limits it the same way.
	Reimport bool
	// DeferOrganize stops scanFileByID from moving the File or its Book
	// (FileID mode), for a caller that organizes once its whole batch is
	// done, so Files still queued at their old paths stay where they are.
	DeferOrganize bool

	// Logging (optional, for batch scan job context)
	JobLog *joblogs.JobLogger
}

// ScanResult contains the results of a scan operation.
//
// For single file scans (FilePath or FileID mode), the File and Book fields contain
// the scanned/updated records. FileCreated indicates whether a new file record was
// created: in FilePath mode, or in FileID mode when the file's Book was missing
// and the file was imported again (see scanOrphanedFile). FileDeleted and
// BookDeleted indicate whether records were removed because the file no longer
// exists on disk or was replaced by a DRM-protected copy.
//
// For book scans (BookID mode), the Files slice contains the results for each
// individual file in the book. The top-level Book field contains the updated book
// record (unless BookDeleted is true).
type ScanResult struct {
	// For single file scans
	File        *models.File // The scanned/updated file (nil if deleted)
	Book        *models.Book // The parent book (nil if deleted)
	FileCreated bool         // True if file was newly created
	BookCreated bool         // True if the file's Book was newly created for it (FilePath mode)
	FileDeleted bool         // True if the file record was deleted (gone from disk, or DRM-protected)
	BookDeleted bool         // True if book was also deleted (was last file)

	// For book scans (multiple files)
	Files []*ScanResult // Results for each file in the book (BookID mode only)
}

// scanInternal is the unified entry point for all scan operations using internal types.
//
// It validates that exactly one of FilePath, FileID, or BookID is set in options,
// then routes to the appropriate internal handler:
//   - FilePath: scanFileByPath (batch scan mode)
//   - FileID: scanFileByID (single file resync)
//   - BookID: scanBook (book resync)
//
// The optional cache parameter enables shared entity lookups across parallel file processing.
// When cache is nil, direct service calls are used (backward compatible).
//
// The public Scan method wraps this to implement books.Scanner.
//
// FilePath mode never organizes files (scanFileCore runs with isResync=false).
// A caller in that mode must organize the returned books itself when the
// library has OrganizeFileStructure on, as ProcessScanJob and the monitor do,
// or new files stay where they landed.
//
//nolint:unparam // cache will be used in parallel scan mode (Task 2)
func (w *Worker) scanInternal(ctx context.Context, opts ScanOptions, cache *ScanCache) (*ScanResult, error) {
	// What the import finds or creates is kept from orphan cleanup until
	// it's linked.
	ctx, endImport := orphanguard.Begin(ctx, w.db)
	defer endImport()
	// Count how many entry points are set
	entryPoints := 0
	if opts.FilePath != "" {
		entryPoints++
	}
	if opts.FileID != 0 {
		entryPoints++
	}
	if opts.BookID != 0 {
		entryPoints++
	}

	// Validate exactly one entry point
	if entryPoints != 1 {
		return nil, ErrInvalidScanOptions
	}

	// Route to appropriate handler
	switch {
	case opts.FilePath != "":
		return w.scanFileByPath(ctx, opts, cache)
	case opts.FileID != 0:
		return w.scanFileByID(ctx, opts, cache)
	case opts.BookID != 0:
		return w.scanBook(ctx, opts, cache)
	default:
		// This should never happen due to validation above
		return nil, ErrInvalidScanOptions
	}
}

// fileContentChanged reports whether a file's on-disk content differs from
// what was last scanned into the DB (see fileStatChanged). ForceRefresh
// forces a "changed" result so the caller re-parses metadata. A stat failure
// returns true along with the error.
func fileContentChanged(path string, existing *models.File, forceRefresh bool) (bool, error) {
	if forceRefresh {
		return true, nil
	}
	stat, err := os.Stat(path)
	if err != nil {
		return true, err
	}
	return fileStatChanged(stat, existing), nil
}

// fileStatChanged reports whether stat differs from the size and mtime the
// last scan stored for existing. Mtime is truncated to seconds, since SQLite
// drops sub-second precision. A missing FileModifiedAt counts as changed,
// since we can't reason about it.
//
// A file flagged unreadable also counts as changed, so it is always
// re-parsed. A failed parse leaves the stored size/mtime at their last good
// values, so a repair that restores both (e.g. cp -p from a backup) would
// otherwise look unchanged and the flag would never clear.
func fileStatChanged(stat os.FileInfo, existing *models.File) bool {
	if existing.ScanError != nil || existing.FileModifiedAt == nil {
		return true
	}
	if stat.Size() != existing.FilesizeBytes {
		return true
	}
	return !stat.ModTime().Truncate(time.Second).Equal(existing.FileModifiedAt.Truncate(time.Second))
}

// invalidatePageCaches drops a file's cached CBZ and PDF page images. Both
// caches are keyed by file ID only, so after the file changes on disk the
// page endpoint would otherwise keep serving the old file's pages. Removing a
// directory that does not exist is a no-op, so this does not check the type.
//
// A failure is logged, not returned: a cache directory that cannot be cleared
// must not stop the scan from recording the file's new metadata. The stale
// renders then stay in the server cache until the next refresh or content
// change clears them.
func (w *Worker) invalidatePageCaches(fileID int, logWarn func(msg string, data logger.Data)) {
	if w.cbzPageCache != nil {
		if err := w.cbzPageCache.Invalidate(fileID); err != nil {
			logWarn("failed to invalidate cached CBZ pages", logger.Data{"file_id": fileID, "error": err.Error()})
		}
	}
	if w.pdfPageCache != nil {
		if err := w.pdfPageCache.Invalidate(fileID); err != nil {
			logWarn("failed to invalidate cached PDF pages", logger.Data{"file_id": fileID, "error": err.Error()})
		}
	}
}

// scanFileByPath handles batch scan mode - discovering or creating file/book records by path.
// If the file already exists in DB, delegates to scanFileByID.
// If the file doesn't exist on disk, returns nil (skip silently).
// If the file exists on disk but not in DB, creates a new file/book record.
func (w *Worker) scanFileByPath(ctx context.Context, opts ScanOptions, cache *ScanCache) (*ScanResult, error) {
	// Validate LibraryID is required for path-based scan
	if opts.LibraryID == 0 {
		return nil, errors.New("LibraryID required for FilePath mode")
	}

	// An audio file is a Track of a File its Book directory's regroup
	// decides. A scan that didn't regroup the directory yet does so first,
	// and a Track other than its File's first scans that File.
	if isAudioPath(opts.FilePath) {
		var handled bool
		var result *ScanResult
		var err error
		ctx, result, handled, err = w.scanAudioPathOutsidePlan(ctx, opts, cache)
		if handled {
			return result, err
		}
	}

	// Fast path: check pre-loaded cache for known file (avoids per-file DB query)
	if cache != nil {
		if existingFile := cache.GetKnownFile(opts.FilePath); existingFile != nil {
			// Supplement files share scannable extensions (.pdf/.epub/.cbz/.m4b)
			// with main files, so the walk picks them up — but they have no
			// metadata to rescan and must not be routed through the main-file
			// creation path (which would try to insert a duplicate row and hit
			// UNIQUE(filepath, library_id)). The supplement is already tracked,
			// so we just need to keep its fingerprint in sync with its content:
			// if the supplement's bytes changed on disk, drop the stored
			// fingerprint so the next hash generation job recomputes it, and
			// drop its cached page images, since supplement PDFs and CBZs can
			// be opened in the reader.
			if existingFile.FileRole == models.FileRoleSupplement && isLegacyAudioSupplement(existingFile) {
				// A Book directory's regroup turns these into Tracks; one
				// directly in a library root becomes a File of its own.
				roots, rootsErr := w.resolveLibraryRootPaths(ctx, opts.LibraryID, cache)
				if rootsErr == nil && isLibraryRoot(filepath.Dir(opts.FilePath), roots) {
					if err := w.bookService.PromoteAudioSupplementToMain(ctx, existingFile); err != nil {
						return nil, errors.Wrap(err, "make MP3 supplement an audiobook File")
					}
					scanInfo(logger.FromContext(ctx), opts.JobLog)("MP3 supplement becomes an audiobook File", logger.Data{"file_id": existingFile.ID, "path": existingFile.Filepath})
					existingFile.FileRole = models.FileRoleMain
					existingFile.FileModifiedAt = nil
					return w.scanFileByID(ctx, ScanOptions{FileID: existingFile.ID, JobLog: opts.JobLog}, cache)
				}
			}
			if existingFile.FileRole == models.FileRoleSupplement {
				stat, statErr := os.Stat(opts.FilePath)
				if statErr == nil && (opts.ForceRefresh || fileStatChanged(stat, existingFile)) {
					if w.fingerprintService != nil {
						if err := w.fingerprintService.DeleteForFile(ctx, existingFile.ID); err != nil {
							return nil, errors.Wrap(err, "invalidate stale supplement fingerprints")
						}
					}
					w.invalidatePageCaches(existingFile.ID, scanWarn(ctx, logger.FromContext(ctx), opts.JobLog))
					// Record the new size and mtime. Supplements are created
					// without an mtime, so without this every scan would count
					// them as changed and wipe their cached pages again. The
					// update also bumps updated_at, the page URL's cache key.
					modTime := stat.ModTime()
					existingFile.FileModifiedAt = &modTime
					existingFile.FilesizeBytes = stat.Size()
					if err := w.bookService.UpdateFile(ctx, existingFile, books.UpdateFileOptions{
						Columns: []string{"file_modified_at", "filesize_bytes"},
					}); err != nil {
						return nil, errors.Wrap(err, "record supplement size and mtime")
					}
				}
				return &ScanResult{File: existingFile}, nil
			}
			// File exists in DB — check if it changed on disk. If size/mtime
			// match what's stored, the content hasn't changed and we can skip
			// both re-parsing and fingerprint invalidation.
			changed, changedErr := w.knownFileChanged(ctx, opts.FilePath, existingFile, opts.ForceRefresh)
			if changedErr == nil && !changed {
				if opts.ScanUnchanged {
					return w.scanFileByID(ctx, ScanOptions{
						FileID:        existingFile.ID,
						DeferOrganize: true,
						JobLog:        opts.JobLog,
					}, cache)
				}
				if result, err := w.checkUnchangedFileDRM(ctx, existingFile, opts, cache); result != nil || err != nil {
					return result, err
				}
				w.countUnchangedFileWords(ctx, existingFile, opts)
				return &ScanResult{File: existingFile, Book: existingFile.Book}, nil
			}
			// File content changed (or we can't tell) — invalidate stale
			// fingerprints so the next hash generation job recomputes them
			// against the new content, then delegate to scanFileByID. A
			// regroup already did it for an audiobook File, whose hash is its
			// first Track's, and only when that Track's content changed.
			if w.fingerprintService != nil && !regroupOwnsHash(ctx, existingFile) {
				if err := w.fingerprintService.DeleteForFile(ctx, existingFile.ID); err != nil {
					return nil, errors.Wrap(err, "invalidate stale fingerprints")
				}
			}
			return w.scanFileByID(ctx, ScanOptions{
				FileID:       existingFile.ID,
				ForceRefresh: opts.ForceRefresh,
				SkipPlugins:  opts.SkipPlugins,
				JobLog:       opts.JobLog,
			}, cache)
		}
	} else {
		// No cache — fall back to per-file DB query (single-file rescan path)
		existingFile, err := w.bookService.RetrieveFile(ctx, books.RetrieveFileOptions{
			Filepath:  &opts.FilePath,
			LibraryID: &opts.LibraryID,
		})
		if err != nil && !errors.Is(err, errcodes.NotFound("File")) {
			return nil, errors.Wrap(err, "failed to check if file exists")
		}
		if existingFile != nil {
			// Same change-detection shortcut as the cache-hit path: if the
			// file's size/mtime match what's in the DB, the content is
			// unchanged and we must not invalidate its fingerprint.
			changed, changedErr := w.knownFileChanged(ctx, opts.FilePath, existingFile, opts.ForceRefresh)
			if changedErr == nil && !changed {
				if result, err := w.checkUnchangedFileDRM(ctx, existingFile, opts, cache); result != nil || err != nil {
					return result, err
				}
				w.countUnchangedFileWords(ctx, existingFile, opts)
				return &ScanResult{File: existingFile, Book: existingFile.Book}, nil
			}
			// File content changed (or we can't tell) — invalidate stale
			// fingerprints before delegating, unless a regroup did.
			if w.fingerprintService != nil && !regroupOwnsHash(ctx, existingFile) {
				if err := w.fingerprintService.DeleteForFile(ctx, existingFile.ID); err != nil {
					return nil, errors.Wrap(err, "invalidate stale fingerprints")
				}
			}
			return w.scanFileByID(ctx, ScanOptions{
				FileID:       existingFile.ID,
				ForceRefresh: opts.ForceRefresh,
				SkipPlugins:  opts.SkipPlugins,
				JobLog:       opts.JobLog,
			}, cache)
		}
	}

	// A file the cache doesn't know may have been imported since the cache
	// was loaded, as an Upload adds Books while a Scan runs. It's known now,
	// so it isn't imported again.
	if cache != nil {
		known, err := w.bookService.RetrieveFile(ctx, books.RetrieveFileOptions{
			Filepath:  &opts.FilePath,
			LibraryID: &opts.LibraryID,
		})
		if err != nil && !errors.Is(err, errcodes.NotFound("File")) {
			return nil, errors.Wrap(err, "failed to check if file exists")
		}
		if known != nil {
			return &ScanResult{File: known, Book: known.Book}, nil
		}
	}

	// File doesn't exist in DB - check if it exists on disk
	_, err := os.Stat(opts.FilePath)
	if os.IsNotExist(err) {
		// File doesn't exist on disk - skip silently
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrap(err, "failed to stat file")
	}

	// File exists on disk but not in DB - parse metadata and create new record
	return w.scanFileCreateNew(ctx, opts, cache)
}

// scanFileByID handles single file resync - file already exists in DB.
// If the file no longer exists on disk, or was replaced by a DRM-protected
// copy, deletes the file record (and book if it was the last file).
func (w *Worker) scanFileByID(ctx context.Context, opts ScanOptions, cache *ScanCache) (*ScanResult, error) {
	log := logger.FromContext(ctx)

	logWarn := scanWarn(ctx, log, opts.JobLog)

	logInfo := scanInfo(log, opts.JobLog)

	// Retrieve file with relations from DB
	file, err := w.bookService.RetrieveFileWithRelations(ctx, opts.FileID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to retrieve file")
	}

	// An audiobook File's Tracks are decided by its Book directory's
	// regroup, which may also merge it into another File or move its first
	// Track, so that comes first.
	if isMainAudioFile(file) {
		var target int
		ctx, target, err = w.ensureAudioRegroup(ctx, file, logInfo, logWarn)
		if err != nil {
			// Without the regroup, the File's first Track being gone says
			// nothing of its others, so nothing below may delete it.
			return nil, errors.Wrap(err, "failed to group audio files into Files")
		}
		if target != file.ID {
			logInfo("file was merged into another audiobook File, scanning that File", logger.Data{"file_id": file.ID, "into_file_id": target})
			opts.FileID = target
			// A refresh or reset asked for the merged File, not the one it
			// joined, whose edited metadata the merge kept.
			opts.ForceRefresh = false
			opts.Reset = false
			return w.scanFileByID(ctx, opts, cache)
		}
		file, err = w.bookService.RetrieveFileWithRelations(ctx, opts.FileID)
		if err != nil {
			return nil, errors.Wrap(err, "failed to retrieve file")
		}
	}
	// audioTracks are an audiobook File's Tracks, nil for any other File.
	var audioTracks []*models.FileTrack
	if isMainAudioFile(file) {
		audioTracks = audioFileTracks(ctx, file)
	}

	// Get parent book to check file count
	book, err := w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &file.BookID})
	if errors.Is(err, errcodes.NotFound("Book")) {
		return w.scanOrphanedFile(ctx, file, opts, cache, logInfo, logWarn)
	}
	if err != nil {
		return nil, errors.Wrap(err, "failed to retrieve parent book")
	}

	// Check if file exists on disk
	fileStat, err := os.Stat(file.Filepath)
	if os.IsNotExist(err) {
		logInfo("file no longer exists on disk, deleting record", logger.Data{"file_id": file.ID, "path": file.Filepath})
		return w.removeFileRecord(ctx, file, book, cache, logInfo, logWarn)
	}

	// If stat returned an error other than NotExist, return it
	if err != nil {
		return nil, errors.Wrap(err, "failed to stat file")
	}

	// Drop the file's cached page images when its content changed, or when a
	// refresh or reset re-reads it from scratch. This runs before parsing so
	// enrichers that request pages see the new file. A successful scan below
	// then bumps updated_at, the cache key the frontend puts on page URLs
	// (see app/utils/pageUrl.ts), so browsers refetch the pages too. A failed
	// parse bumps it as well, through recordFileScanError.
	if opts.ForceRefresh || opts.Reset || fileStatChanged(fileStat, file) {
		w.invalidatePageCaches(file.ID, logWarn)
	}

	// Recover a missing cover before parsing, from what needs no parse: a
	// cover file the database doesn't know about yet, or the page the user
	// picked. Registering a cover on disk first lets the DRM and reset paths
	// below delete it, and a picked page comes back even when the parse
	// fails. A cover only the parser can supply is extracted after the parse
	// below, from its result, so the file is parsed once.
	coverNeedsParse, err := w.recoverMissingCover(ctx, file, opts.JobLog)
	if err != nil {
		logWarn("failed to recover missing cover", logger.Data{"file_id": file.ID, "error": err.Error()})
	}

	// Decide whether the cached file sidecar should be discarded before
	// scanFileCore reads it. The sidecar overrides file metadata (sidecar has
	// higher priority), so a stale sidecar from a previous scan will revert
	// freshly-extracted values (chapters, narrators, identifiers, etc.). Drop
	// it when:
	//   - Reset mode handles its own wipe via resetBookFileState below.
	//   - Refresh mode ("re-scan as if this were the first time") — wipe so
	//     re-derivation from file/plugins actually takes effect.
	//   - Scan mode when the file on disk has changed since we last recorded
	//     its size/mtime — the cached sidecar is stale extraction data and
	//     would mask the new file's metadata.
	//
	// The decision is made here, but the sidecar is only removed once the new
	// file has actually been parsed. If the replacement file is unreadable
	// (e.g. a truncated zip), the old sidecar is the last on-disk record of
	// the file's metadata and must not be thrown away.
	discardSidecar := false
	if !opts.Reset && file.FileRole != models.FileRoleSupplement {
		// Only treat the file as "swapped" on positive evidence of change. A
		// nil FileModifiedAt means we don't know — could be a pre-migration
		// row whose sidecar we shouldn't discard.
		fileSwapped := file.FileModifiedAt != nil &&
			(fileStat.Size() != file.FilesizeBytes ||
				!fileStat.ModTime().Truncate(time.Second).Equal(file.FileModifiedAt.Truncate(time.Second)))
		if audioTracks != nil {
			// An audiobook File's size is its Tracks' total, so it changed
			// when its Track list or a Track did.
			fileSwapped = file.FileModifiedAt != nil && w.audioFileChanged(ctx, file, audioTracks)
		}
		discardSidecar = opts.ForceRefresh || fileSwapped
	}

	// File exists on disk - parse metadata
	// For supplements (PDF, txt, etc.), derive minimal metadata from filename since they don't have embedded metadata
	var metadata *mediafile.ParsedMetadata
	// What the file's parser returned, for cover recovery below. Supplements
	// skip the parser here, so recovery parses them itself.
	var parsed *mediafile.ParsedMetadata
	if file.FileRole == models.FileRoleSupplement {
		// Supplements get their name from the filename (without extension)
		filename := filepath.Base(file.Filepath)
		nameWithoutExt := strings.TrimSuffix(filename, models.FileExtensionForPath(filename))
		metadata = &mediafile.ParsedMetadata{
			Title:      nameWithoutExt,
			DataSource: models.DataSourceFilepath,
		}
	} else {
		var err error
		if audioTracks != nil {
			metadata, err = w.parseAudioFile(ctx, file.FileType, audioTracks)
			if err == nil {
				// A File made main again with no Track stored, as one
				// directly in a library root that no regroup reaches, gets
				// its Track now.
				storeTracks := w.bookService.UpdateTrackRows
				if len(file.Tracks) == 0 {
					storeTracks = func(ctx context.Context, tracks []*models.FileTrack) error {
						return w.bookService.CreateFileTracks(ctx, file, tracks)
					}
				}
				if updateErr := storeTracks(ctx, audioTracks); updateErr != nil {
					logWarn("failed to store audio file tags", logger.Data{"file_id": file.ID, "error": updateErr.Error()})
				}
			}
		} else {
			metadata, err = w.parseFileMetadata(ctx, file.Filepath, file.FileType)
		}
		if errors.Is(err, mediafile.ErrDRMProtected) {
			// A DRM-protected file is never in the library, however it got
			// here, so its record goes. The file is still on disk, which
			// keeps removeFileRecord from taking its cover and sidecar, so
			// they go here: a DRM-free copy put in its place would otherwise
			// adopt the old cover instead of its own. The Book's sidecar,
			// named after the file or its folder, stays for that copy.
			logDRMSkip(file.Filepath, logWarn)
			logInfo("file is DRM-protected, deleting record", logger.Data{"file_id": file.ID, "path": file.Filepath})
			w.removeFileCoverAndSidecar(ctx, file, logWarn)
			return w.removeFileRecord(ctx, file, book, cache, logInfo, logWarn)
		}
		if err != nil {
			w.recordFileScanError(ctx, file, err, logWarn)
			// A file that is on disk but unparseable is one the user must
			// repair, which a resync reports as a 422. Anything else is a
			// server fault.
			if isUnparseableFile(err) {
				return nil, errors.WithStack(fmt.Errorf("%w: %w", books.ErrFileUnreadable, err))
			}
			return nil, errors.Wrap(err, "failed to parse file metadata")
		}
		parsed = metadata
	}

	if discardSidecar {
		removeFileSidecar(file.Filepath, logWarn)
	}

	// The file parsed, so any error recorded by an earlier scan is stale,
	// and the parse checked it for DRM.
	w.clearFileScanError(ctx, file, logWarn)
	if file.DRMCheckPending && file.FileRole == models.FileRoleMain {
		w.markDRMChecked(ctx, file.ID, logWarn)
	}

	// Reset mode deletes the cover and extracts it again below.
	if coverNeedsParse && !opts.Reset {
		if err := w.saveParsedCover(ctx, file, parsed, opts.JobLog); err != nil {
			logWarn("failed to recover missing cover", logger.Data{"file_id": file.ID, "error": err.Error()})
		}
	}

	// A Book's Files rescan one at a time, so each one loads what the one
	// before it stored and compares its sidecars with that (dropSidecarCopies)
	// rather than with a stale copy.
	if cache != nil {
		unlock := cache.LockBookPath(book.Filepath, file.LibraryID)
		defer unlock()
	}

	// Reload the parent book for scanFileCore. Recovering the cover and
	// clearing the scan error above update this file, which book.Files holds.
	book, err = w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &file.BookID})
	if err != nil {
		return nil, errors.Wrap(err, "failed to retrieve parent book")
	}

	// The File and its Book were already in the library. The parser's source
	// is taken before enrichment adds plugin sources.
	state := fileScanState{bookKnown: true, fileKnown: true, parserSource: metadata.DataSource}
	_, fileRules := state.rules(opts.ForceRefresh)

	// Reset mode: wipe metadata and apply filepath fallbacks
	if opts.Reset {
		// Determine if this is a root-level file.
		// For directory-based books, the file's Book directory (its parent,
		// or a disc folder's parent) equals book.Filepath. For root-level
		// files, the file's parent dir is a library path, not book.Filepath.
		fileDir := filepath.Dir(file.Filepath)
		if audioTracks != nil {
			fileDir = fileutils.AudioBookDir(file.Filepath, nil)
		}
		isRootLevelFile := fileDir != book.Filepath

		// Apply filepath fallbacks so title/authors are populated even if file has none
		applyFilepathFallbacks(metadata, file.Filepath, book.Filepath, file.FileType, isRootLevelFile)

		// Wipe book and file metadata.
		// If BookResetDone is set (called from scanBook), skip the book-level wipe
		// because scanBook already did it once for all files.
		if err := w.resetBookFileState(ctx, book, file, opts.BookResetDone); err != nil {
			return nil, errors.Wrap(err, "failed to reset book/file state")
		}

		// Reload book and file after wipe (relations were deleted)
		book, err = w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &file.BookID})
		if err != nil {
			return nil, errors.Wrap(err, "failed to reload book after reset")
		}
		file, err = w.bookService.RetrieveFileWithRelations(ctx, file.ID)
		if err != nil {
			return nil, errors.Wrap(err, "failed to reload file after reset")
		}

		// Re-extract cover from the already-parsed metadata (resetBookFileState
		// deleted the cover file from disk and cleared the DB columns).
		coverFilename, coverMime, _, coverErr := w.extractAndSaveCover(ctx, file.Filepath, metadata, opts.JobLog)
		if coverErr != nil {
			logWarn("failed to extract cover after reset", logger.Data{"error": coverErr.Error()})
		} else if coverFilename != "" {
			coverSource := metadata.SourceForField("cover")
			file.CoverImageFilename = &coverFilename
			file.CoverMimeType = &coverMime
			file.CoverSource = &coverSource
			if metadata.CoverPage != nil {
				file.CoverPage = metadata.CoverPage
			}
			if err := w.bookService.UpdateFile(ctx, file, books.UpdateFileOptions{
				Columns: []string{"cover_image_filename", "cover_mime_type", "cover_source", "cover_page"},
			}); err != nil {
				logWarn("failed to update cover after reset", logger.Data{"error": err.Error()})
			}
		}
	}

	// Run metadata enrichers after parsing. The File is already in the
	// library, so a scan that enriches with one plugin runs only that one.
	if !opts.SkipPlugins {
		metadata = w.runMetadataEnrichers(ctx, metadata, file, book, file.LibraryID, opts.JobLog, knownFileEnricher(ctx), opts.ForceRefresh)
	}

	// Apply enricher cover if it's higher resolution than the current cover
	w.upgradeEnricherCover(ctx, metadata, file, fileRules, opts.JobLog)

	// Use scanFileCore for all metadata updates, sidecars, and search index
	// This is a resync (FileID mode), so pass isResync=true to enable book
	// organization, unless the caller organizes after its batch. isResync
	// also reindexes search, which a deferring caller (a full scan) rebuilds
	// at its end anyway.
	result, err := w.scanFileCore(ctx, file, book, metadata, opts.ForceRefresh, state, !opts.DeferOrganize, opts.JobLog, cache)
	if err != nil {
		return nil, err
	}

	// Update stored mod time and size so future rescans can skip unchanged
	// files. The write bumps updated_at, which keys cover and page URLs and
	// moves the Book in the change log, so it's skipped when neither changed.
	// A refresh or reset of a page-based file writes it anyway: it dropped the
	// cached pages above, and bytes can change under the same size and mtime,
	// so browsers must refetch the pages too.
	pagesReread := (opts.ForceRefresh || opts.Reset) && models.IsPageBasedFileType(file.FileType)
	if audioTracks != nil {
		// An audiobook File stores its Tracks' total size and latest mtime.
		size, modTime := tracksSize(audioTracks), tracksModTime(audioTracks)
		if modTime != nil && (file.FilesizeBytes != size || file.FileModifiedAt == nil || !file.FileModifiedAt.Truncate(time.Second).Equal(modTime.Truncate(time.Second))) {
			file.FileModifiedAt = modTime
			file.FilesizeBytes = size
			if updateErr := w.bookService.UpdateFile(ctx, file, books.UpdateFileOptions{
				Columns: []string{"file_modified_at", "filesize_bytes"},
			}); updateErr != nil {
				logWarn("failed to update file mod time", logger.Data{"error": updateErr.Error()})
			}
		}
	} else if fileStat != nil && (pagesReread || fileStatChanged(fileStat, file)) {
		modTime := fileStat.ModTime()
		file.FileModifiedAt = &modTime
		file.FilesizeBytes = fileStat.Size()
		if updateErr := w.bookService.UpdateFile(ctx, file, books.UpdateFileOptions{
			Columns: []string{"file_modified_at", "filesize_bytes"},
		}); updateErr != nil {
			logWarn("failed to update file mod time", logger.Data{"error": updateErr.Error()})
		}
	}

	return result, nil
}

// removeFileRecord deletes the record of a file that can no longer be part of
// the library: it is gone from disk, or it was replaced by a DRM-protected
// copy. When it was the Book's last main file, a supplement of a main-eligible
// type is promoted, or else the Book and its supplements are deleted. The
// file's cover and sidecar go, and the Book's sidecar when the Book goes.
// Empty directories are cleaned up and the search index drops what was
// removed.
func (w *Worker) removeFileRecord(ctx context.Context, file *models.File, book *models.Book, cache *ScanCache, logInfo, logWarn func(string, logger.Data)) (*ScanResult, error) {
	// Files that directory cleanup removes with an empty directory (Shisho
	// covers and sidecars plus OS junk). Never the user's exclude patterns.
	cleanupIgnoredPatterns := fileutils.DirectoryCleanupPatterns()

	// During a full scan another worker may be adding a file to this Book
	// under the same lock. Hold it so the Book is not deleted underneath
	// that file, and re-read the Book's files once it is held.
	if cache != nil {
		unlock := cache.LockBookPath(book.Filepath, book.LibraryID)
		defer unlock()
		reloaded, err := w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &book.ID})
		if err != nil {
			return nil, errors.Wrap(err, "failed to reload book before removing file")
		}
		book = reloaded
	}

	fileDir := filepath.Dir(file.Filepath)
	bookPath := book.Filepath

	// The book's books_fts row lists the file's path and narrators, and a
	// promoted supplement changes them again. When no main file remains
	// the book is deleted, and its book_series rows CASCADE away, so
	// collect its Series first.
	affected := w.searchService.CollectAffected(ctx, search.Affected{BookIDs: []int{book.ID}})
	defer w.searchService.ReindexAffected(ctx, affected)

	// The file's record is deleted only when its Book stays. When the Book
	// goes too, deleting it takes its files, so users' Read-throughs of it
	// keep the file's identifiers (ADR 0034).
	deleteRecord := func() error {
		return errors.Wrap(w.bookService.DeleteFile(ctx, file.ID), "failed to delete file record")
	}

	// Check if any main files remain for this book
	var hasMainFiles bool
	for _, f := range book.Files {
		if f.ID != file.ID && f.FileRole == models.FileRoleMain {
			hasMainFiles = true
			break
		}
	}

	bookDeleted := false
	if hasMainFiles {
		if err := deleteRecord(); err != nil {
			return nil, err
		}
		w.removeFileLeftovers(ctx, file, logWarn)
		// Other main files exist, just clean up empty dirs. Only climb from
		// inside the book's folder: a book keyed by a file or a synthetic
		// path has no folder to stop at, and the climb would run past it.
		if fileDir != bookPath && fileutils.IsWithin(fileDir, bookPath) {
			if err := fileutils.CleanupEmptyParentDirectoriesContext(ctx, fileDir, bookPath, cleanupIgnoredPatterns...); err != nil {
				logWarn("failed to cleanup empty directories", logger.Data{"path": fileDir, "error": err.Error()})
			}
		}
	} else {
		// No main files remain - check if we can promote a supplement
		supportedTypes := make(map[string]struct{})
		for _, fileType := range models.BuiltInFileTypes {
			supportedTypes[fileType] = struct{}{}
		}
		if w.pluginManager != nil {
			for ext := range w.pluginManager.RegisteredFileExtensions() {
				supportedTypes[ext] = struct{}{}
			}
		}

		// Collect remaining supplements (excluding the deleted file)
		var supplements []*models.File
		for i := range book.Files {
			f := book.Files[i]
			if f.ID != file.ID && f.FileRole == models.FileRoleSupplement {
				supplements = append(supplements, f)
			}
		}

		// Try to promote a supplement with a supported file type
		var promoted bool
		for _, supp := range supplements {
			if _, supported := supportedTypes[supp.FileType]; supported {
				if err := w.bookService.PromoteSupplementToMain(ctx, supp.ID); err != nil {
					logWarn("failed to promote supplement to main", logger.Data{"file_id": supp.ID, "error": err.Error()})
				} else {
					logInfo("promoted supplement to main file", logger.Data{"file_id": supp.ID, "book_id": book.ID})
					promoted = true
				}
				break
			}
		}

		if promoted {
			if err := deleteRecord(); err != nil {
				return nil, err
			}
			w.removeFileLeftovers(ctx, file, logWarn)
		} else {
			// No promotable supplements - delete the book, which deletes its
			// files' records, the supplements' included
			bookDeleted = true
		}

		if bookDeleted {
			if err := w.bookService.DeleteBook(ctx, book.ID); err != nil {
				return nil, errors.Wrap(err, "failed to delete orphaned book")
			}
			logInfo("deleted orphaned book", logger.Data{"book_id": book.ID})
			// The Book's supplements went with it; those gone from disk
			// take their leftovers too.
			w.removeFileLeftovers(ctx, file, logWarn)
			for _, f := range supplements {
				w.removeFileLeftovers(ctx, f, logWarn)
			}
			w.removeDeletedBookSidecar(ctx, book, []*models.File{file}, logWarn)

			// Clean up empty directories up to library path
			library, libErr := w.libraryService.RetrieveLibrary(ctx, libraries.RetrieveLibraryOptions{
				ID: &book.LibraryID,
			})
			if libErr == nil && library != nil {
				for _, libPath := range library.LibraryPaths {
					if fileutils.IsWithin(bookPath, libPath.Filepath) {
						if err := fileutils.CleanupEmptyParentDirectoriesContext(ctx, bookPath, libPath.Filepath, cleanupIgnoredPatterns...); err != nil {
							logWarn("failed to cleanup empty directories", logger.Data{"path": bookPath, "error": err.Error()})
						}
						break
					}
				}
			}
		} else if fileDir != bookPath && fileutils.IsWithin(fileDir, bookPath) {
			if err := fileutils.CleanupEmptyParentDirectoriesContext(ctx, fileDir, bookPath, cleanupIgnoredPatterns...); err != nil {
				logWarn("failed to cleanup empty directories", logger.Data{"path": fileDir, "error": err.Error()})
			}
		}
	}

	// Return a minimal Book stub so callers (e.g. the monitor) can track
	// the deleted book's ID even though the row no longer exists. The
	// deferred ReindexAffected above drops its search row.
	var bookStub *models.Book
	if bookDeleted {
		bookStub = &models.Book{ID: book.ID}
	}
	return &ScanResult{
		FileDeleted: true,
		BookDeleted: bookDeleted,
		Book:        bookStub,
	}, nil
}

// scanOrphanedFile handles a file row whose Book no longer exists, which a
// Book delete leaves behind when it runs without foreign keys. The row is
// deleted, and once the Book has no file rows left, so are its other rows
// (authors, series links, and the like). A file still on disk is then
// scanned as newly discovered, so it is imported as a new Book. Deleting the
// rows one file at a time lets each sibling file of the missing Book take
// the same path when it is scanned.
func (w *Worker) scanOrphanedFile(ctx context.Context, file *models.File, opts ScanOptions, cache *ScanCache, logInfo, logWarn func(msg string, data logger.Data)) (*ScanResult, error) {
	logInfo("file belongs to a missing book, deleting record", logger.Data{"file_id": file.ID, "book_id": file.BookID, "path": file.Filepath})

	// The missing Book may still have a search row and Series that list it.
	affected := w.searchService.CollectAffected(ctx, search.Affected{BookIDs: []int{file.BookID}})
	defer w.searchService.ReindexAffected(ctx, affected)

	if err := w.bookService.DeleteFile(ctx, file.ID); err != nil {
		return nil, errors.Wrap(err, "failed to delete orphaned file record")
	}
	siblings, err := w.bookService.ListFiles(ctx, books.ListFilesOptions{BookID: &file.BookID})
	if err != nil {
		return nil, errors.Wrap(err, "failed to list the missing book's files")
	}
	if len(siblings) == 0 {
		if err := w.bookService.DeleteOrphanedBookChildren(ctx, file.BookID); err != nil {
			return nil, errors.Wrap(err, "failed to delete the missing book's rows")
		}
	}

	_, err = os.Stat(file.Filepath)
	if os.IsNotExist(err) {
		w.removeFileLeftovers(ctx, file, logWarn)
		return &ScanResult{FileDeleted: true}, nil
	}
	if err != nil {
		return nil, errors.Wrap(err, "failed to stat file")
	}

	logInfo("importing file of a missing book as a new book", logger.Data{"path": file.Filepath})
	result, err := w.scanFileCreateNew(ctx, ScanOptions{
		FilePath:     file.Filepath,
		LibraryID:    file.LibraryID,
		ForceRefresh: opts.ForceRefresh,
		SkipPlugins:  opts.SkipPlugins,
		Reimport:     true,
		JobLog:       opts.JobLog,
	}, cache)
	if err == nil && result == nil {
		// The file was not imported (it is DRM-protected), so all that
		// happened is the record's removal.
		return &ScanResult{FileDeleted: true}, nil
	}
	return result, err
}

// scanBook handles book resync - scan all files belonging to the book.
// It loops through all files in the book, calling scanFileByID for each.
// If the book has no files, it deletes the book from the database.
// Errors from individual file scans are logged and skipped (don't fail entire book scan).
func (w *Worker) scanBook(ctx context.Context, opts ScanOptions, cache *ScanCache) (*ScanResult, error) {
	log := logger.FromContext(ctx)

	logWarn := scanWarn(ctx, log, opts.JobLog)

	logInfo := scanInfo(log, opts.JobLog)

	// Fetch book with files from DB
	book, err := w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &opts.BookID})
	if err != nil {
		return nil, errors.Wrap(err, "failed to retrieve book")
	}

	// Regroup the Book's audio files first: Files may merge, gain or lose
	// Tracks, or move to another Book, so the Book is read again after.
	if i := slices.IndexFunc(book.Files, isMainAudioFile); i >= 0 {
		var target int
		ctx, target, err = w.ensureAudioRegroup(ctx, book.Files[i], logInfo, logWarn)
		if err != nil {
			logWarn("failed to group audio files into Files", logger.Data{"book_id": book.ID, "error": err.Error()})
		}
		book, err = w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &opts.BookID})
		if errors.Is(err, errcodes.NotFound("Book")) && target != 0 {
			// The Book merged into the Book of the File its File joined;
			// that Book is the one to scan.
			joined, fileErr := w.bookService.RetrieveFile(ctx, books.RetrieveFileOptions{ID: &target})
			if fileErr != nil {
				return nil, errors.Wrap(fileErr, "failed to retrieve joined file")
			}
			logInfo("book merged into the Book of its audiobook, scanning that Book", logger.Data{"book_id": opts.BookID, "into_book_id": joined.BookID})
			opts.BookID = joined.BookID
			book, err = w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &opts.BookID})
		}
		if err != nil {
			return nil, errors.Wrap(err, "failed to retrieve book")
		}
	}

	// If book has no files, delete it
	if len(book.Files) == 0 {
		logInfo("book has no files, deleting", logger.Data{"book_id": book.ID})
		bookPath := book.Filepath

		// The delete CASCADEs the book's book_series rows away, so collect
		// its Series first. The reindex drops the book's own row.
		affected := w.searchService.CollectAffected(ctx, search.Affected{BookIDs: []int{book.ID}})
		defer w.searchService.ReindexAffected(ctx, affected)

		// Delete book
		if err := w.bookService.DeleteBook(ctx, book.ID); err != nil {
			return nil, errors.Wrap(err, "failed to delete empty book")
		}

		// Clean up empty directories up to library path
		cleanupIgnoredPatterns := fileutils.DirectoryCleanupPatterns()
		library, libErr := w.libraryService.RetrieveLibrary(ctx, libraries.RetrieveLibraryOptions{
			ID: &book.LibraryID,
		})
		if libErr == nil && library != nil {
			// Find which library path contains this book
			for _, libPath := range library.LibraryPaths {
				if fileutils.IsWithin(bookPath, libPath.Filepath) {
					if err := fileutils.CleanupEmptyParentDirectoriesContext(ctx, bookPath, libPath.Filepath, cleanupIgnoredPatterns...); err != nil {
						logWarn("failed to cleanup empty directories", logger.Data{"path": bookPath, "error": err.Error()})
					}
					break
				}
			}
		}

		return &ScanResult{BookDeleted: true}, nil
	}

	// When resetting, wipe book-level metadata once before iterating files.
	// Per-file calls below pass BookResetDone: opts.Reset so they skip the
	// book-level wipe (which we've already done here).
	if opts.Reset {
		if err := w.resetBookState(ctx, book); err != nil {
			return nil, errors.Wrap(err, "failed to reset book state")
		}
	}

	// Drop the book sidecar so previously-cached book-level fields (subtitle,
	// description, authors, etc.) don't get re-applied as higher-priority
	// "sidecar" data on the next scan. Done once at the book level rather
	// than per-file because the book sidecar is shared across files. Fires in
	// Reset (matches the wipe semantics) and Refresh ("as if first time")
	// modes — Scan mode preserves the sidecar since other files in the book
	// may not have changed.
	if opts.Reset || opts.ForceRefresh {
		removeBookSidecar(book, logWarn)
	}

	// Initialize file results
	fileResults := make([]*ScanResult, 0, len(book.Files))

	// The Book's Files are scanned with the metadata owner last, so a
	// refresh or reset ends with its values. A Book of several Files is
	// organized once, after all of them: a File scanned earlier would
	// otherwise rename the Book's folder after its own values, moving the
	// Tracks an audiobook owner's scan has planned, so that scan fails and
	// the Book keeps the other File's details.
	ownerID := bookMetadataOwnerID(book, nil)
	ordered := filesWithOwnerLast(book)
	organizeAfter := len(ordered) > 1
	fileCtx := ctx
	if organizeAfter {
		fileCtx = withBookOrganizeDeferred(ctx)
	}
	scanFile := func(fileID int) (*ScanResult, error) {
		return w.scanFileByID(fileCtx, ScanOptions{
			FileID:        fileID,
			ForceRefresh:  opts.ForceRefresh,
			SkipPlugins:   opts.SkipPlugins,
			Reset:         opts.Reset,
			BookResetDone: opts.Reset,
			JobLog:        opts.JobLog,
		}, cache)
	}
	for _, file := range ordered {
		fileResult, err := scanFile(file.ID)
		if err != nil {
			logWarn("failed to scan file in book, continuing", logger.Data{
				"file_id": file.ID,
				"book_id": book.ID,
				"error":   err.Error(),
			})
			continue
		}

		// If file deletion caused book deletion, return immediately
		if fileResult.BookDeleted {
			return fileResult, nil
		}

		fileResults = append(fileResults, fileResult)
	}

	// Reload book with updated data
	reloadedBook, err := w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &opts.BookID})
	if err != nil {
		return nil, errors.Wrap(err, "failed to reload book after scanning files")
	}

	// The owner was gone from disk, so its scan deleted it and the oldest
	// File left took over, after the loop scanned that File as a non-owner.
	// It is scanned again as the owner.
	if next := bookMetadataOwnerID(reloadedBook, nil); next != 0 && next != ownerID {
		fileResult, err := scanFile(next)
		switch {
		case err != nil:
			logWarn("failed to scan file in book, continuing", logger.Data{
				"file_id": next,
				"book_id": book.ID,
				"error":   err.Error(),
			})
		case fileResult.BookDeleted:
			return fileResult, nil
		default:
			for i, r := range fileResults {
				if r.File != nil && r.File.ID == next {
					fileResults[i] = fileResult
				}
			}
		}
	}

	if organizeAfter {
		library, err := w.libraryService.RetrieveLibrary(ctx, libraries.RetrieveLibraryOptions{ID: &book.LibraryID})
		if err != nil {
			logWarn("failed to retrieve library for book organization", logger.Data{"book_id": book.ID, "error": err.Error()})
		} else if library.OrganizeFileStructure {
			reloadedBook, err = w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &opts.BookID})
			if err != nil {
				return nil, errors.Wrap(err, "failed to reload book for organization")
			}
			if err := w.bookService.UpdateBook(ctx, reloadedBook, books.UpdateBookOptions{OrganizeFiles: true}); err != nil {
				logWarn("failed to organize book files after scan", logger.Data{"book_id": book.ID, "error": err.Error()})
			}
		}
	}
	reloadedBook, err = w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &opts.BookID})
	if err != nil {
		return nil, errors.Wrap(err, "failed to reload book after scanning files")
	}

	return &ScanResult{
		Book:  reloadedBook,
		Files: fileResults,
	}, nil
}

// bookOrganizeDeferredKey marks a context whose caller organizes the Book
// itself once all of its Files are scanned (scanBook).
type bookOrganizeDeferredKey struct{}

// withBookOrganizeDeferred marks ctx so scanFileCore leaves the File's and
// the Book's paths alone during a resync, while still reindexing search as
// a resync does. DeferOrganize skips both, for a full scan that rebuilds
// search at its end.
func withBookOrganizeDeferred(ctx context.Context) context.Context {
	return context.WithValue(ctx, bookOrganizeDeferredKey{}, true)
}

func bookOrganizeDeferred(ctx context.Context) bool {
	deferred, _ := ctx.Value(bookOrganizeDeferredKey{}).(bool)
	return deferred
}

// scanFileCore updates a file and its parent book with parsed metadata.
// This handles book scalar field updates (Title, SortTitle, Subtitle, Description)
// and book relationship updates (Authors, Series, Genres, Tags).
// File updates (narrators, identifiers) are handled in separate tasks.
//
// Parameters:
//   - file: The file record to update (must already exist in DB)
//   - book: The parent book record to update (must already exist in DB)
//   - metadata: Parsed metadata from the file (can be nil, in which case no updates are made)
//   - forceRefresh: If true, bypass priority checks and overwrite all fields
//   - state: Whether the file was already in the library and whether its
//     contents changed, which decide the scan's rules (see scanRules) and
//     whether its sidecars may hold Shisho's own copies (dropSidecarCopies).
//   - isResync: True if this is a single file/book resync (not a full library scan).
//     When true, book organization (folder rename) is performed immediately after
//     title/author changes. When false (batch scan), organization is skipped to
//     avoid renaming directories while other files are still being discovered.
//   - cache: Optional ScanCache for shared entity lookups. When nil, direct service
//     calls are used.
//
// Returns a ScanResult with the updated file and book records.
func (w *Worker) scanFileCore(
	ctx context.Context,
	file *models.File,
	book *models.Book,
	metadata *mediafile.ParsedMetadata,
	forceRefresh bool,
	state fileScanState,
	isResync bool,
	jobLog *joblogs.JobLogger,
	cache *ScanCache,
) (*ScanResult, error) {
	bookRules, fileRules := state.rules(forceRefresh)
	log := logger.FromContext(ctx)

	logWarn := scanWarn(ctx, log, jobLog)

	logInfo := scanInfo(log, jobLog)

	// If no metadata, nothing to update
	if metadata == nil {
		return &ScanResult{File: file, Book: book}, nil
	}

	// A resync reindexes the book and every series it was or is in when it
	// returns, including on an error after some writes committed. It also
	// captures which people, genres, and tags were attached, so only the
	// newly attached ones get their own rows rewritten. Skipped for
	// non-resync scans and for a changed file a full ProcessScanJob hands to
	// scanFileByID, since RebuildAllIndexes runs at the end of the scan.
	indexSearch := isResync && !searchRebuildPending(ctx)
	var oldRels bookRelationsSnapshot
	if indexSearch {
		oldRels = snapshotBookRelations(book, file)
		affected := w.searchService.CollectAffected(ctx, search.Affected{BookIDs: []int{book.ID}})
		defer w.searchService.ReindexAffected(ctx, affected)
	}

	sidecarSource := models.DataSourceSidecar

	// A rename or merge may have left the Book's sidecars naming a resource by
	// its old name. They are rewritten from what is stored before being read,
	// or skipped when they can't be, so a stale name never comes back (ADR
	// 0027).
	sidecarsTrusted := w.bookService.RewriteSidecarsIfStale(ctx, book)

	// Read sidecar files if they exist (higher priority than file metadata)
	// Sidecars can override file metadata but not manual user edits
	bookSidecarData, err := sidecar.ReadBookSidecarFromModel(book, file)
	if err != nil {
		logWarn("failed to read book sidecar", logger.Data{"error": err.Error()})
	}
	fileSidecarData, err := sidecar.ReadFileSidecar(file.Filepath)
	if err != nil {
		logWarn("failed to read file sidecar", logger.Data{"error": err.Error()})
	}
	if !sidecarsTrusted {
		bookSidecarData, fileSidecarData = nil, nil
	}
	// A known Book's and File's sidecars were written by Shisho from what is
	// stored, so only the fields that differ came from somewhere else.
	if state.bookKnown {
		dropSidecarCopies(bookSidecarData, nil, book, nil)
	}
	if state.fileKnown {
		dropSidecarCopies(nil, fileSidecarData, nil, file)
	}

	bookUpdateOpts := books.UpdateBookOptions{Columns: []string{}}
	bookTitleChanged := false
	authorsChanged := false

	// Supplements should not update book-level metadata (title, authors, series, etc.)
	// They only update file-level metadata (name, URL, narrators, etc.)
	isMainFile := file.FileRole != models.FileRoleSupplement

	// Collect relationship updates for batch processing
	var relUpdates RelationshipUpdates
	relUpdates.FileID = file.ID // Needed for narrator updates

	// Book-level updates: only for main files, not supplements
	if isMainFile {
		// Only the file that supplies the book's details may replace
		// book-level values that embedded metadata set; see
		// bookMetadataOwnerID and keepsOwnersBookValue.
		ownsBook := bookMetadataOwnerID(book, file) == file.ID
		// Title (from metadata)
		title := strings.TrimSpace(metadata.Title)
		titleSource := metadata.SourceForField("title")
		// Normalize series number indicators (e.g., "#007" -> "v7", "Ch.5" -> "c5") for CBZ files only when
		// the title came from the file itself or its path. Plugin/sidecar/manual
		// titles are user-curated and must not be rewritten
		// (e.g., "Naruto Vol. 1" must not become "Naruto v1").
		if models.GetDataSourcePriority(titleSource) >= models.DataSourceFileMetadataPriority {
			if normalizedTitle, unit, hasNumber := fileutils.NormalizeSeriesNumberInTitle(title, file.FileType); hasNumber {
				title = normalizedTitle
				applySeriesNumberUnit(metadata, unit, titleSource)
			}
		}
		if !bookRules.keepsOwnersBookValue(ownsBook, titleSource, book.TitleSource) && shouldUpdateScalar(title, book.Title, titleSource, book.TitleSource, bookRules) {
			logInfo("updating book title", logger.Data{"from": book.Title, "to": title})
			book.Title = title
			book.TitleSource = titleSource
			bookUpdateOpts.Columns = append(bookUpdateOpts.Columns, "title", "title_source")
			bookTitleChanged = true

			// Regenerate sort title
			newSortTitle := sortname.ForTitle(title)
			if !bookRules.keepsOwnersBookValue(ownsBook, titleSource, book.SortTitleSource) && shouldUpdateScalar(newSortTitle, book.SortTitle, titleSource, book.SortTitleSource, bookRules) {
				book.SortTitle = newSortTitle
				book.SortTitleSource = titleSource
				bookUpdateOpts.Columns = append(bookUpdateOpts.Columns, "sort_title", "sort_title_source")
			}
		}
		// Title (from sidecar - can override filepath-sourced data)
		if bookSidecarData != nil && bookSidecarData.Title != "" {
			if shouldApplySidecarScalar(bookSidecarData.Title, book.Title, book.TitleSource, forceRefresh) {
				logInfo("updating book title from sidecar", logger.Data{"from": book.Title, "to": bookSidecarData.Title})
				book.Title = bookSidecarData.Title
				book.TitleSource = sidecarSource
				bookUpdateOpts.Columns = appendIfMissing(bookUpdateOpts.Columns, "title", "title_source")
				bookTitleChanged = true

				// Regenerate sort title
				newSortTitle := sortname.ForTitle(bookSidecarData.Title)
				if shouldApplySidecarScalar(newSortTitle, book.SortTitle, book.SortTitleSource, forceRefresh) {
					book.SortTitle = newSortTitle
					book.SortTitleSource = sidecarSource
					bookUpdateOpts.Columns = appendIfMissing(bookUpdateOpts.Columns, "sort_title", "sort_title_source")
				}
			}
		}

		// Subtitle (from metadata)
		subtitle := strings.TrimSpace(metadata.Subtitle)
		if subtitle != "" {
			existingSubtitle := ""
			existingSubtitleSource := ""
			if book.Subtitle != nil {
				existingSubtitle = *book.Subtitle
			}
			if book.SubtitleSource != nil {
				existingSubtitleSource = *book.SubtitleSource
			}
			subtitleSource := metadata.SourceForField("subtitle")
			if !bookRules.keepsOwnersBookValue(ownsBook, subtitleSource, existingSubtitleSource) && shouldUpdateScalar(subtitle, existingSubtitle, subtitleSource, existingSubtitleSource, bookRules) {
				logInfo("updating book subtitle", logger.Data{"from": existingSubtitle, "to": subtitle})
				book.Subtitle = &subtitle
				book.SubtitleSource = &subtitleSource
				bookUpdateOpts.Columns = append(bookUpdateOpts.Columns, "subtitle", "subtitle_source")
			}
		}
		// Subtitle (from sidecar)
		if bookSidecarData != nil && bookSidecarData.Subtitle != nil && *bookSidecarData.Subtitle != "" {
			existingSubtitle := ""
			existingSubtitleSource := ""
			if book.Subtitle != nil {
				existingSubtitle = *book.Subtitle
			}
			if book.SubtitleSource != nil {
				existingSubtitleSource = *book.SubtitleSource
			}
			if shouldApplySidecarScalar(*bookSidecarData.Subtitle, existingSubtitle, existingSubtitleSource, forceRefresh) {
				logInfo("updating book subtitle from sidecar", logger.Data{"from": existingSubtitle, "to": *bookSidecarData.Subtitle})
				book.Subtitle = bookSidecarData.Subtitle
				book.SubtitleSource = &sidecarSource
				bookUpdateOpts.Columns = appendIfMissing(bookUpdateOpts.Columns, "subtitle", "subtitle_source")
			}
		}

		// Description (from metadata) — strip HTML so enricher-provided markup
		// doesn't leak into the stored description. Matches the sidecar branch
		// below and the identify apply path.
		description := htmlutil.StripTags(strings.TrimSpace(metadata.Description))
		if description != "" {
			existingDescription := ""
			existingDescriptionSource := ""
			if book.Description != nil {
				existingDescription = *book.Description
			}
			if book.DescriptionSource != nil {
				existingDescriptionSource = *book.DescriptionSource
			}
			descSource := metadata.SourceForField("description")
			if !bookRules.keepsOwnersBookValue(ownsBook, descSource, existingDescriptionSource) && shouldUpdateScalar(description, existingDescription, descSource, existingDescriptionSource, bookRules) {
				logInfo("updating book description", nil)
				book.Description = &description
				book.DescriptionSource = &descSource
				bookUpdateOpts.Columns = append(bookUpdateOpts.Columns, "description", "description_source")
			}
		}
		// Description (from sidecar, strip HTML for clean display)
		if bookSidecarData != nil && bookSidecarData.Description != nil && *bookSidecarData.Description != "" {
			sanitizedDesc := htmlutil.StripTags(strings.TrimSpace(*bookSidecarData.Description))
			existingDescription := ""
			existingDescriptionSource := ""
			if book.Description != nil {
				existingDescription = *book.Description
			}
			if book.DescriptionSource != nil {
				existingDescriptionSource = *book.DescriptionSource
			}
			if sanitizedDesc != "" && shouldApplySidecarScalar(sanitizedDesc, existingDescription, existingDescriptionSource, forceRefresh) {
				logInfo("updating book description from sidecar", nil)
				book.Description = &sanitizedDesc
				book.DescriptionSource = &sidecarSource
				bookUpdateOpts.Columns = appendIfMissing(bookUpdateOpts.Columns, "description", "description_source")
			}
		}

		// Apply book column updates if any
		if len(bookUpdateOpts.Columns) > 0 {
			if err := w.bookService.UpdateBook(ctx, book, bookUpdateOpts); err != nil {
				return nil, errors.Wrap(err, "failed to update book")
			}
		}

		// Update authors relationship (from metadata)
		if len(metadata.Authors) > 0 {
			authorNames := make([]string, 0, len(metadata.Authors))
			for _, a := range metadata.Authors {
				authorNames = append(authorNames, a.Name)
			}
			existingAuthorNames := make([]string, 0, len(book.Authors))
			for _, a := range book.Authors {
				if a.Person != nil {
					existingAuthorNames = append(existingAuthorNames, a.Person.Name)
				}
			}

			authorSource := metadata.SourceForField("authors")
			if !bookRules.keepsOwnersBookValue(ownsBook, authorSource, book.AuthorSource) && shouldUpdateRelationship(authorNames, existingAuthorNames, authorSource, book.AuthorSource, bookRules) {
				logInfo("updating authors", logger.Data{"new_count": len(metadata.Authors), "old_count": len(book.Authors)})

				// Collect authors for batch insert (replaces immediate delete + create)
				relUpdates.DeleteAuthors = true
				relUpdates.Authors = nil // Clear any previous collection
				for i, parsedAuthor := range metadata.Authors {
					var person *models.Person
					var err error
					if cache != nil {
						person, err = cache.GetOrCreatePerson(ctx, parsedAuthor.Name, book.LibraryID, w.personService)
					} else {
						person, err = w.personService.FindOrCreatePerson(ctx, parsedAuthor.Name, book.LibraryID)
					}
					if err != nil {
						logWarn("failed to find/create person for author", logger.Data{"name": parsedAuthor.Name, "error": err.Error()})
						continue
					}
					var role *string
					if parsedAuthor.Role != "" {
						role = &parsedAuthor.Role
					}
					relUpdates.Authors = append(relUpdates.Authors, &models.Author{
						BookID:    book.ID,
						PersonID:  person.ID,
						Role:      role,
						SortOrder: i + 1,
					})
				}

				// Update author source
				book.AuthorSource = authorSource
				if err := w.bookService.UpdateBook(ctx, book, books.UpdateBookOptions{Columns: []string{"author_source"}}); err != nil {
					return nil, errors.Wrap(err, "failed to update author source")
				}
				authorsChanged = true
			}
		}
		// Update authors relationship (from sidecar)
		if bookSidecarData != nil && len(bookSidecarData.Authors) > 0 {
			sidecarAuthorNames := make([]string, 0, len(bookSidecarData.Authors))
			for _, a := range bookSidecarData.Authors {
				sidecarAuthorNames = append(sidecarAuthorNames, a.Name)
			}
			existingAuthorNames := make([]string, 0, len(book.Authors))
			for _, a := range book.Authors {
				if a.Person != nil {
					existingAuthorNames = append(existingAuthorNames, a.Person.Name)
				}
			}

			if shouldApplySidecarRelationship(sidecarAuthorNames, existingAuthorNames, book.AuthorSource, forceRefresh) {
				logInfo("updating authors from sidecar", logger.Data{"new_count": len(bookSidecarData.Authors), "old_count": len(book.Authors)})

				// Collect authors for batch insert (replaces any metadata collection)
				relUpdates.DeleteAuthors = true
				relUpdates.Authors = nil // Clear previous collection
				for i, sidecarAuthor := range bookSidecarData.Authors {
					var person *models.Person
					var err error
					if cache != nil {
						person, err = cache.GetOrCreatePerson(ctx, sidecarAuthor.Name, book.LibraryID, w.personService)
					} else {
						person, err = w.personService.FindOrCreatePerson(ctx, sidecarAuthor.Name, book.LibraryID)
					}
					if err != nil {
						logWarn("failed to find/create person for author", logger.Data{"name": sidecarAuthor.Name, "error": err.Error()})
						continue
					}
					relUpdates.Authors = append(relUpdates.Authors, &models.Author{
						BookID:    book.ID,
						PersonID:  person.ID,
						Role:      sidecarAuthor.Role,
						SortOrder: i + 1,
					})
				}

				// Update author source
				book.AuthorSource = sidecarSource
				if err := w.bookService.UpdateBook(ctx, book, books.UpdateBookOptions{Columns: []string{"author_source"}}); err != nil {
					return nil, errors.Wrap(err, "failed to update author source")
				}
				authorsChanged = true
			}
		}

		// Update series relationship (from metadata). books.series_source is
		// the membership collection's own provenance; a Series name's source
		// says nothing about who attached this Book to it.
		if metadata.Series != "" {
			existingSeriesSource := ""
			if book.SeriesSource != nil {
				existingSeriesSource = *book.SeriesSource
			}

			// A renamed Series whose old name is an Alias is the same Series,
			// so compare by its current name instead of replacing the
			// membership on every scan.
			metadata.Series = w.canonicalAttachedSeriesName(ctx, metadata.Series, book)
			seriesSource := metadata.SourceForField("series")
			if !bookRules.keepsOwnersBookValue(ownsBook, seriesSource, existingSeriesSource) && shouldUpdateParsedSeries(metadata, book.BookSeries, existingSeriesSource, bookRules) {
				logInfo("updating series", logger.Data{"new_count": 1, "old_count": len(book.BookSeries)})

				// Collect series for batch insert (replaces immediate delete + create)
				relUpdates.DeleteSeries = true
				relUpdates.BookSeries = nil // Clear any previous collection
				var seriesRecord *models.Series
				var err error
				if cache != nil {
					seriesRecord, err = cache.GetOrCreateSeries(ctx, metadata.Series, book.LibraryID, seriesSource, w.seriesService)
				} else {
					seriesRecord, err = w.seriesService.FindOrCreateSeries(ctx, metadata.Series, book.LibraryID, seriesSource)
				}
				if err != nil {
					logWarn("failed to find/create series", logger.Data{"name": metadata.Series, "error": err.Error()})
				} else {
					seriesNumber, seriesNumberEnd, seriesNumberUnit := seriesnum.Group(
						metadata.SeriesNumber, metadata.SeriesNumberEnd, metadata.SeriesNumberUnit,
					)
					relUpdates.BookSeries = append(relUpdates.BookSeries, &models.BookSeries{
						BookID:           book.ID,
						SeriesID:         seriesRecord.ID,
						Series:           seriesRecord,
						SeriesNumber:     seriesNumber,
						SeriesNumberEnd:  seriesNumberEnd,
						SeriesNumberUnit: seriesNumberUnit,
						SortOrder:        1,
					})

					// Update series membership source
					book.SeriesSource = &seriesSource
					if err := w.bookService.UpdateBook(ctx, book, books.UpdateBookOptions{Columns: []string{"series_source"}}); err != nil {
						return nil, errors.Wrap(err, "failed to update series source")
					}
				}
			}
		}
		// Update series relationship (from sidecar)
		if bookSidecarData != nil && len(bookSidecarData.Series) > 0 {
			hasSidecarSeriesNames := false
			for i := range bookSidecarData.Series {
				if bookSidecarData.Series[i].Name == "" {
					continue
				}
				hasSidecarSeriesNames = true
				bookSidecarData.Series[i].Name = w.canonicalAttachedSeriesName(ctx, bookSidecarData.Series[i].Name, book)
			}
			existingSeries := book.BookSeries
			existingSeriesSource := ""
			if book.SeriesSource != nil {
				existingSeriesSource = *book.SeriesSource
			}
			// Compare the sidecar against any metadata replacement staged above,
			// not only the stale stored relations. This lets the higher-priority
			// sidecar cancel a lower-priority replacement in the same scan.
			if relUpdates.DeleteSeries {
				existingSeries = relUpdates.BookSeries
				existingSeriesSource = metadata.SourceForField("series")
			}

			if hasSidecarSeriesNames && shouldApplySeriesSidecar(bookSidecarData.Series, existingSeries, existingSeriesSource, forceRefresh) {
				logInfo("updating series from sidecar", logger.Data{"new_count": len(bookSidecarData.Series), "old_count": len(book.BookSeries)})

				// Collect series for batch insert (replaces any metadata collection)
				relUpdates.DeleteSeries = true
				relUpdates.BookSeries = nil // Clear previous collection
				for i, sidecarSeries := range bookSidecarData.Series {
					if sidecarSeries.Name == "" {
						continue
					}
					var seriesRecord *models.Series
					var err error
					if cache != nil {
						seriesRecord, err = cache.GetOrCreateSeries(ctx, sidecarSeries.Name, book.LibraryID, sidecarSource, w.seriesService)
					} else {
						seriesRecord, err = w.seriesService.FindOrCreateSeries(ctx, sidecarSeries.Name, book.LibraryID, sidecarSource)
					}
					if err != nil {
						logWarn("failed to find/create series", logger.Data{"name": sidecarSeries.Name, "error": err.Error()})
						continue
					}
					seriesNumber, seriesNumberEnd, seriesNumberUnit := seriesnum.Group(
						sidecarSeries.Number, sidecarSeries.NumberEnd, sidecarSeries.Unit,
					)
					relUpdates.BookSeries = append(relUpdates.BookSeries, &models.BookSeries{
						BookID:           book.ID,
						SeriesID:         seriesRecord.ID,
						Series:           seriesRecord,
						SeriesNumber:     seriesNumber,
						SeriesNumberEnd:  seriesNumberEnd,
						SeriesNumberUnit: seriesNumberUnit,
						SortOrder:        i + 1,
					})
				}

				// Update series membership source
				book.SeriesSource = &sidecarSource
				if err := w.bookService.UpdateBook(ctx, book, books.UpdateBookOptions{Columns: []string{"series_source"}}); err != nil {
					return nil, errors.Wrap(err, "failed to update series source")
				}
			}
		}

		// Update genres relationship (from metadata)
		if len(metadata.Genres) > 0 {
			existingGenreNames := make([]string, 0, len(book.BookGenres))
			existingGenreSource := ""
			if book.GenreSource != nil {
				existingGenreSource = *book.GenreSource
			}
			for _, bg := range book.BookGenres {
				if bg.Genre != nil {
					existingGenreNames = append(existingGenreNames, bg.Genre.Name)
				}
			}

			// Genres are an unordered set; canonicalize both sides
			// alphabetically so the order-sensitive comparison treats
			// permutations as equal and avoids spurious updates.
			sort.Strings(metadata.Genres)
			sort.Strings(existingGenreNames)

			genreSource := metadata.SourceForField("genres")
			if !bookRules.keepsOwnersBookValue(ownsBook, genreSource, existingGenreSource) && shouldUpdateRelationship(metadata.Genres, existingGenreNames, genreSource, existingGenreSource, bookRules) {
				logInfo("updating genres", logger.Data{"new_count": len(metadata.Genres), "old_count": len(book.BookGenres)})

				// Collect genres for batch insert (replaces immediate delete + create)
				relUpdates.DeleteGenres = true
				relUpdates.BookGenres = nil // Clear any previous collection
				for _, genreName := range metadata.Genres {
					var genreRecord *models.Genre
					var err error
					if cache != nil {
						genreRecord, err = cache.GetOrCreateGenre(ctx, genreName, book.LibraryID, w.genreService)
					} else {
						genreRecord, err = w.genreService.FindOrCreateGenre(ctx, genreName, book.LibraryID)
					}
					if err != nil {
						logWarn("failed to find/create genre", logger.Data{"name": genreName, "error": err.Error()})
						continue
					}
					relUpdates.BookGenres = append(relUpdates.BookGenres, &models.BookGenre{
						BookID:  book.ID,
						GenreID: genreRecord.ID,
					})
				}

				// Update genre source
				book.GenreSource = &genreSource
				if err := w.bookService.UpdateBook(ctx, book, books.UpdateBookOptions{Columns: []string{"genre_source"}}); err != nil {
					return nil, errors.Wrap(err, "failed to update genre source")
				}
			}
		}
		// Update genres relationship (from sidecar)
		if bookSidecarData != nil && len(bookSidecarData.Genres) > 0 {
			existingGenreNames := make([]string, 0, len(book.BookGenres))
			existingGenreSource := ""
			if book.GenreSource != nil {
				existingGenreSource = *book.GenreSource
			}
			for _, bg := range book.BookGenres {
				if bg.Genre != nil {
					existingGenreNames = append(existingGenreNames, bg.Genre.Name)
				}
			}

			// Genres are an unordered set; sort both sides so the
			// order-sensitive comparison ignores whatever order the sidecar
			// lists them in.
			sort.Strings(bookSidecarData.Genres)
			sort.Strings(existingGenreNames)

			if shouldApplySidecarRelationship(bookSidecarData.Genres, existingGenreNames, existingGenreSource, forceRefresh) {
				logInfo("updating genres from sidecar", logger.Data{"new_count": len(bookSidecarData.Genres), "old_count": len(book.BookGenres)})

				// Collect genres for batch insert (replaces any metadata collection)
				relUpdates.DeleteGenres = true
				relUpdates.BookGenres = nil // Clear previous collection
				for _, genreName := range bookSidecarData.Genres {
					var genreRecord *models.Genre
					var err error
					if cache != nil {
						genreRecord, err = cache.GetOrCreateGenre(ctx, genreName, book.LibraryID, w.genreService)
					} else {
						genreRecord, err = w.genreService.FindOrCreateGenre(ctx, genreName, book.LibraryID)
					}
					if err != nil {
						logWarn("failed to find/create genre", logger.Data{"name": genreName, "error": err.Error()})
						continue
					}
					relUpdates.BookGenres = append(relUpdates.BookGenres, &models.BookGenre{
						BookID:  book.ID,
						GenreID: genreRecord.ID,
					})
				}

				// Update genre source
				book.GenreSource = &sidecarSource
				if err := w.bookService.UpdateBook(ctx, book, books.UpdateBookOptions{Columns: []string{"genre_source"}}); err != nil {
					return nil, errors.Wrap(err, "failed to update genre source")
				}
			}
		}

		// Update tags relationship (from metadata)
		if len(metadata.Tags) > 0 {
			existingTagNames := make([]string, 0, len(book.BookTags))
			existingTagSource := ""
			if book.TagSource != nil {
				existingTagSource = *book.TagSource
			}
			for _, bt := range book.BookTags {
				if bt.Tag != nil {
					existingTagNames = append(existingTagNames, bt.Tag.Name)
				}
			}

			// Tags are an unordered set; canonicalize both sides
			// alphabetically so the order-sensitive comparison is stable.
			sort.Strings(metadata.Tags)
			sort.Strings(existingTagNames)

			tagSource := metadata.SourceForField("tags")
			if !bookRules.keepsOwnersBookValue(ownsBook, tagSource, existingTagSource) && shouldUpdateRelationship(metadata.Tags, existingTagNames, tagSource, existingTagSource, bookRules) {
				logInfo("updating tags", logger.Data{"new_count": len(metadata.Tags), "old_count": len(book.BookTags)})

				// Collect tags for batch insert (replaces immediate delete + create)
				relUpdates.DeleteTags = true
				relUpdates.BookTags = nil // Clear any previous collection
				for _, tagName := range metadata.Tags {
					var tagRecord *models.Tag
					var err error
					if cache != nil {
						tagRecord, err = cache.GetOrCreateTag(ctx, tagName, book.LibraryID, w.tagService)
					} else {
						tagRecord, err = w.tagService.FindOrCreateTag(ctx, tagName, book.LibraryID)
					}
					if err != nil {
						logWarn("failed to find/create tag", logger.Data{"name": tagName, "error": err.Error()})
						continue
					}
					relUpdates.BookTags = append(relUpdates.BookTags, &models.BookTag{
						BookID: book.ID,
						TagID:  tagRecord.ID,
					})
				}

				// Update tag source
				book.TagSource = &tagSource
				if err := w.bookService.UpdateBook(ctx, book, books.UpdateBookOptions{Columns: []string{"tag_source"}}); err != nil {
					return nil, errors.Wrap(err, "failed to update tag source")
				}
			}
		}
		// Update tags relationship (from sidecar)
		if bookSidecarData != nil && len(bookSidecarData.Tags) > 0 {
			existingTagNames := make([]string, 0, len(book.BookTags))
			existingTagSource := ""
			if book.TagSource != nil {
				existingTagSource = *book.TagSource
			}
			for _, bt := range book.BookTags {
				if bt.Tag != nil {
					existingTagNames = append(existingTagNames, bt.Tag.Name)
				}
			}

			// Tags are an unordered set; sort both sides so the order-sensitive
			// comparison ignores whatever order the sidecar lists them in.
			sort.Strings(bookSidecarData.Tags)
			sort.Strings(existingTagNames)

			if shouldApplySidecarRelationship(bookSidecarData.Tags, existingTagNames, existingTagSource, forceRefresh) {
				logInfo("updating tags from sidecar", logger.Data{"new_count": len(bookSidecarData.Tags), "old_count": len(book.BookTags)})

				// Collect tags for batch insert (replaces any metadata collection)
				relUpdates.DeleteTags = true
				relUpdates.BookTags = nil // Clear previous collection
				for _, tagName := range bookSidecarData.Tags {
					var tagRecord *models.Tag
					var err error
					if cache != nil {
						tagRecord, err = cache.GetOrCreateTag(ctx, tagName, book.LibraryID, w.tagService)
					} else {
						tagRecord, err = w.tagService.FindOrCreateTag(ctx, tagName, book.LibraryID)
					}
					if err != nil {
						logWarn("failed to find/create tag", logger.Data{"name": tagName, "error": err.Error()})
						continue
					}
					relUpdates.BookTags = append(relUpdates.BookTags, &models.BookTag{
						BookID: book.ID,
						TagID:  tagRecord.ID,
					})
				}

				// Update tag source
				book.TagSource = &sidecarSource
				if err := w.bookService.UpdateBook(ctx, book, books.UpdateBookOptions{Columns: []string{"tag_source"}}); err != nil {
					return nil, errors.Wrap(err, "failed to update tag source")
				}
			}
		}
	} // end if isMainFile

	// ==========================================================================
	// File updates (applies to both main files and supplements)
	// ==========================================================================

	fileUpdateOpts := books.UpdateFileOptions{Columns: []string{}}

	// File name (from metadata title)
	// For CBZ: use generateCBZFileName which handles series+number formatting
	// For M4B/EPUB: use the title directly as the file name
	var newFileName string
	if file.FileType == models.FileTypeCBZ {
		filename := filepath.Base(file.Filepath)
		newFileName = generateCBZFileName(metadata, filename)
	} else if metadata.Title != "" {
		// For M4B and EPUB, use the title as the file name
		newFileName = strings.TrimSpace(metadata.Title)
	}
	if newFileName != "" {
		existingName := ""
		existingNameSource := ""
		if file.Name != nil {
			existingName = *file.Name
		}
		if file.NameSource != nil {
			existingNameSource = *file.NameSource
		}
		nameSource := metadata.SourceForField("title")
		if shouldUpdateScalar(newFileName, existingName, nameSource, existingNameSource, fileRules) {
			logInfo("updating file name", logger.Data{"from": existingName, "to": newFileName})
			file.Name = &newFileName
			file.NameSource = &nameSource
			fileUpdateOpts.Columns = append(fileUpdateOpts.Columns, "name", "name_source")
		}
	}
	// File name (from sidecar)
	if fileSidecarData != nil && fileSidecarData.Name != nil && *fileSidecarData.Name != "" {
		existingName := ""
		existingNameSource := ""
		if file.Name != nil {
			existingName = *file.Name
		}
		if file.NameSource != nil {
			existingNameSource = *file.NameSource
		}
		if shouldApplySidecarScalar(*fileSidecarData.Name, existingName, existingNameSource, forceRefresh) {
			logInfo("updating file name from sidecar", logger.Data{"from": existingName, "to": *fileSidecarData.Name})
			file.Name = fileSidecarData.Name
			file.NameSource = &sidecarSource
			fileUpdateOpts.Columns = appendIfMissing(fileUpdateOpts.Columns, "name", "name_source")
		}
	}

	// URL (from metadata)
	if metadata.URL != "" {
		existingURL := ""
		existingURLSource := ""
		if file.URL != nil {
			existingURL = *file.URL
		}
		if file.URLSource != nil {
			existingURLSource = *file.URLSource
		}
		urlSource := metadata.SourceForField("url")
		if shouldUpdateScalar(metadata.URL, existingURL, urlSource, existingURLSource, fileRules) {
			logInfo("updating file URL", logger.Data{"from": existingURL, "to": metadata.URL})
			file.URL = &metadata.URL
			file.URLSource = &urlSource
			fileUpdateOpts.Columns = append(fileUpdateOpts.Columns, "url", "url_source")
		}
	}
	// URL (from sidecar)
	if fileSidecarData != nil && fileSidecarData.URL != nil && *fileSidecarData.URL != "" {
		existingURL := ""
		existingURLSource := ""
		if file.URL != nil {
			existingURL = *file.URL
		}
		if file.URLSource != nil {
			existingURLSource = *file.URLSource
		}
		if shouldApplySidecarScalar(*fileSidecarData.URL, existingURL, existingURLSource, forceRefresh) {
			logInfo("updating file URL from sidecar", logger.Data{"from": existingURL, "to": *fileSidecarData.URL})
			file.URL = fileSidecarData.URL
			file.URLSource = &sidecarSource
			fileUpdateOpts.Columns = appendIfMissing(fileUpdateOpts.Columns, "url", "url_source")
		}
	}

	// ReleaseDate (from metadata)
	if metadata.ReleaseDate != nil {
		existingReleaseDateSource := ""
		if file.ReleaseDateSource != nil {
			existingReleaseDateSource = *file.ReleaseDateSource
		}
		// Convert dates to strings for comparison
		newDateStr := metadata.ReleaseDate.Format("2006-01-02")
		existingDateStr := ""
		if file.ReleaseDate != nil {
			existingDateStr = file.ReleaseDate.Format("2006-01-02")
		}
		releaseDateSource := metadata.SourceForField("releaseDate")
		if shouldUpdateScalar(newDateStr, existingDateStr, releaseDateSource, existingReleaseDateSource, fileRules) {
			logInfo("updating file release date", logger.Data{"from": existingDateStr, "to": newDateStr})
			file.ReleaseDate = metadata.ReleaseDate
			file.ReleaseDateSource = &releaseDateSource
			fileUpdateOpts.Columns = append(fileUpdateOpts.Columns, "release_date", "release_date_source")
		}
	}
	// ReleaseDate (from sidecar)
	if fileSidecarData != nil && fileSidecarData.ReleaseDate != nil && *fileSidecarData.ReleaseDate != "" {
		existingReleaseDateSource := ""
		if file.ReleaseDateSource != nil {
			existingReleaseDateSource = *file.ReleaseDateSource
		}
		existingDateStr := ""
		if file.ReleaseDate != nil {
			existingDateStr = file.ReleaseDate.Format("2006-01-02")
		}
		if shouldApplySidecarScalar(*fileSidecarData.ReleaseDate, existingDateStr, existingReleaseDateSource, forceRefresh) {
			// Parse sidecar date string
			if parsedDate, err := time.Parse("2006-01-02", *fileSidecarData.ReleaseDate); err == nil {
				logInfo("updating file release date from sidecar", logger.Data{"from": existingDateStr, "to": *fileSidecarData.ReleaseDate})
				file.ReleaseDate = &parsedDate
				file.ReleaseDateSource = &sidecarSource
				fileUpdateOpts.Columns = appendIfMissing(fileUpdateOpts.Columns, "release_date", "release_date_source")
			} else {
				logWarn("failed to parse sidecar release date", logger.Data{"date": *fileSidecarData.ReleaseDate, "error": err.Error()})
			}
		}
	}

	// Language (from metadata)
	if metadata.Language != nil && *metadata.Language != "" {
		existingLanguage := ""
		existingLanguageSource := ""
		if file.Language != nil {
			existingLanguage = *file.Language
		}
		if file.LanguageSource != nil {
			existingLanguageSource = *file.LanguageSource
		}
		langSource := metadata.SourceForField("language")
		if shouldUpdateScalar(*metadata.Language, existingLanguage, langSource, existingLanguageSource, fileRules) {
			logInfo("updating file language", logger.Data{"from": existingLanguage, "to": *metadata.Language})
			file.Language = metadata.Language
			file.LanguageSource = &langSource
			fileUpdateOpts.Columns = append(fileUpdateOpts.Columns, "language", "language_source")
		}
	}
	// Language (from sidecar)
	if fileSidecarData != nil && fileSidecarData.Language != nil && *fileSidecarData.Language != "" {
		existingLanguage := ""
		existingLanguageSource := ""
		if file.Language != nil {
			existingLanguage = *file.Language
		}
		if file.LanguageSource != nil {
			existingLanguageSource = *file.LanguageSource
		}
		if shouldApplySidecarScalar(*fileSidecarData.Language, existingLanguage, existingLanguageSource, forceRefresh) {
			logInfo("updating file language from sidecar", logger.Data{"from": existingLanguage, "to": *fileSidecarData.Language})
			file.Language = fileSidecarData.Language
			file.LanguageSource = &sidecarSource
			fileUpdateOpts.Columns = appendIfMissing(fileUpdateOpts.Columns, "language", "language_source")
		}
	}

	// Abridged (from metadata)
	if metadata.Abridged != nil {
		existingAbridgedSource := ""
		if file.AbridgedSource != nil {
			existingAbridgedSource = *file.AbridgedSource
		}
		newAbridgedStr := "false"
		if *metadata.Abridged {
			newAbridgedStr = "true"
		}
		existingAbridgedStr := ""
		if file.Abridged != nil {
			if *file.Abridged {
				existingAbridgedStr = "true"
			} else {
				existingAbridgedStr = "false"
			}
		}
		abridgedSource := metadata.SourceForField("abridged")
		if shouldUpdateScalar(newAbridgedStr, existingAbridgedStr, abridgedSource, existingAbridgedSource, fileRules) {
			logInfo("updating file abridged", logger.Data{"from": existingAbridgedStr, "to": newAbridgedStr})
			file.Abridged = metadata.Abridged
			file.AbridgedSource = &abridgedSource
			fileUpdateOpts.Columns = append(fileUpdateOpts.Columns, "abridged", "abridged_source")
		}
	}
	// Abridged (from sidecar)
	if fileSidecarData != nil && fileSidecarData.Abridged != nil {
		existingAbridgedSource := ""
		if file.AbridgedSource != nil {
			existingAbridgedSource = *file.AbridgedSource
		}
		newAbridgedStr := "false"
		if *fileSidecarData.Abridged {
			newAbridgedStr = "true"
		}
		existingAbridgedStr := ""
		if file.Abridged != nil {
			if *file.Abridged {
				existingAbridgedStr = "true"
			} else {
				existingAbridgedStr = "false"
			}
		}
		if shouldApplySidecarScalar(newAbridgedStr, existingAbridgedStr, existingAbridgedSource, forceRefresh) {
			logInfo("updating file abridged from sidecar", logger.Data{"from": existingAbridgedStr, "to": newAbridgedStr})
			file.Abridged = fileSidecarData.Abridged
			file.AbridgedSource = &sidecarSource
			fileUpdateOpts.Columns = appendIfMissing(fileUpdateOpts.Columns, "abridged", "abridged_source")
		}
	}

	// Reading Direction (from metadata, then sidecar). Only a Page-based File
	// has one.
	if models.IsPageBasedFileType(file.FileType) {
		existingDirection := ""
		if file.ReadingDirection != nil {
			existingDirection = *file.ReadingDirection
		}
		existingDirectionSource := ""
		if file.ReadingDirectionSource != nil {
			existingDirectionSource = *file.ReadingDirectionSource
		}
		if metadata.ReadingDirection != nil && models.IsReadingDirection(*metadata.ReadingDirection) {
			directionSource := metadata.SourceForField("readingDirection")
			if shouldUpdateScalar(*metadata.ReadingDirection, existingDirection, directionSource, existingDirectionSource, fileRules) {
				logInfo("updating file reading direction", logger.Data{"from": existingDirection, "to": *metadata.ReadingDirection})
				file.ReadingDirection = metadata.ReadingDirection
				file.ReadingDirectionSource = &directionSource
				fileUpdateOpts.Columns = appendIfMissing(fileUpdateOpts.Columns, "reading_direction", "reading_direction_source")
				existingDirection, existingDirectionSource = *file.ReadingDirection, directionSource
			}
		}
		if fileSidecarData != nil && fileSidecarData.ReadingDirection != nil && models.IsReadingDirection(*fileSidecarData.ReadingDirection) {
			if shouldApplySidecarScalar(*fileSidecarData.ReadingDirection, existingDirection, existingDirectionSource, forceRefresh) {
				logInfo("updating file reading direction from sidecar", logger.Data{"from": existingDirection, "to": *fileSidecarData.ReadingDirection})
				file.ReadingDirection = fileSidecarData.ReadingDirection
				file.ReadingDirectionSource = &sidecarSource
				fileUpdateOpts.Columns = appendIfMissing(fileUpdateOpts.Columns, "reading_direction", "reading_direction_source")
			}
		}
	}

	// Publisher (from metadata)
	publisherName := strings.TrimSpace(metadata.Publisher)
	if publisherName != "" {
		existingPublisherName := ""
		existingPublisherSource := ""
		if file.Publisher != nil {
			existingPublisherName = file.Publisher.Name
		}
		if file.PublisherSource != nil {
			existingPublisherSource = *file.PublisherSource
		}
		pubSource := metadata.SourceForField("publisher")
		if shouldUpdateScalar(publisherName, existingPublisherName, pubSource, existingPublisherSource, fileRules) {
			var publisher *models.Publisher
			var err error
			if cache != nil {
				publisher, err = cache.GetOrCreatePublisher(ctx, publisherName, book.LibraryID, w.publisherService)
			} else {
				publisher, err = w.publisherService.FindOrCreatePublisher(ctx, publisherName, book.LibraryID)
			}
			if err != nil {
				logWarn("failed to find/create publisher", logger.Data{"publisher": publisherName, "error": err.Error()})
			} else {
				logInfo("updating file publisher", logger.Data{"from": existingPublisherName, "to": publisherName})
				file.PublisherID = &publisher.ID
				file.PublisherSource = &pubSource
				fileUpdateOpts.Columns = append(fileUpdateOpts.Columns, "publisher_id", "publisher_source")
			}
		}
	}
	// Publisher (from sidecar)
	if fileSidecarData != nil && fileSidecarData.Publisher != nil && *fileSidecarData.Publisher != "" {
		existingPublisherName := ""
		existingPublisherSource := ""
		if file.Publisher != nil {
			existingPublisherName = file.Publisher.Name
		}
		if file.PublisherSource != nil {
			existingPublisherSource = *file.PublisherSource
		}
		if shouldApplySidecarScalar(*fileSidecarData.Publisher, existingPublisherName, existingPublisherSource, forceRefresh) {
			var publisher *models.Publisher
			var err error
			if cache != nil {
				publisher, err = cache.GetOrCreatePublisher(ctx, *fileSidecarData.Publisher, book.LibraryID, w.publisherService)
			} else {
				publisher, err = w.publisherService.FindOrCreatePublisher(ctx, *fileSidecarData.Publisher, book.LibraryID)
			}
			if err != nil {
				logWarn("failed to find/create publisher", logger.Data{"publisher": *fileSidecarData.Publisher, "error": err.Error()})
			} else {
				logInfo("updating file publisher from sidecar", logger.Data{"from": existingPublisherName, "to": *fileSidecarData.Publisher})
				file.PublisherID = &publisher.ID
				file.PublisherSource = &sidecarSource
				fileUpdateOpts.Columns = appendIfMissing(fileUpdateOpts.Columns, "publisher_id", "publisher_source")
			}
		}
	}

	// Update audiobook-specific fields (M4B) - these always come from file metadata
	if metadata.Duration > 0 {
		durationSeconds := metadata.Duration.Seconds()
		if file.AudiobookDurationSeconds == nil || *file.AudiobookDurationSeconds != durationSeconds {
			file.AudiobookDurationSeconds = &durationSeconds
			fileUpdateOpts.Columns = appendIfMissing(fileUpdateOpts.Columns, "audiobook_duration_seconds")
		}
	}
	if metadata.BitrateBps > 0 {
		if file.AudiobookBitrateBps == nil || *file.AudiobookBitrateBps != metadata.BitrateBps {
			file.AudiobookBitrateBps = &metadata.BitrateBps
			fileUpdateOpts.Columns = appendIfMissing(fileUpdateOpts.Columns, "audiobook_bitrate_bps")
		}
	}
	if metadata.Codec != "" {
		if file.AudiobookCodec == nil || *file.AudiobookCodec != metadata.Codec {
			file.AudiobookCodec = &metadata.Codec
			fileUpdateOpts.Columns = appendIfMissing(fileUpdateOpts.Columns, "audiobook_codec")
		}
	}

	// Update page count (CBZ) - always comes from file metadata
	if metadata.PageCount != nil {
		if file.PageCount == nil || *file.PageCount != *metadata.PageCount {
			file.PageCount = metadata.PageCount
			fileUpdateOpts.Columns = appendIfMissing(fileUpdateOpts.Columns, "page_count")
		}
	}

	// Update word count (main reflowable ebooks) - always comes from file
	// metadata, so a parse that couldn't count the content clears the count
	// the File's old content had; the next scan tries again unless the
	// content is at fault. It's written apart from the other columns, since
	// a count alone isn't an edit that should move updated_at, and only to a
	// File still main: a supplement's text isn't counted.
	failed := metadata.WordCount == nil && metadata.WordCountFailed
	if file.FileRole == models.FileRoleMain && models.IsReflowableFileType(file.FileType) &&
		!sameWordCount(file, metadata.WordCount, failed) {
		if metadata.WordCount == nil {
			logWarn("could not count words", logger.Data{"filepath": file.Filepath})
		}
		if err := w.storeWordCount(ctx, file, metadata.WordCount, failed, "file_role = 'main'"); err != nil {
			return nil, errors.Wrap(err, "failed to update word count")
		}
	}

	// Apply file column updates
	if len(fileUpdateOpts.Columns) > 0 {
		if err := w.bookService.UpdateFile(ctx, file, fileUpdateOpts); err != nil {
			return nil, errors.Wrap(err, "failed to update file")
		}
	}

	// Reorganize file on disk if library has OrganizeFileStructure enabled.
	// Only do this during resyncs - during full scans, organization is deferred to post-scan phase.
	// This handles two cases:
	// 1. fileNameChanged=true: the file.Name in DB changed, so we need to rename the file on disk
	// 2. fileNameChanged=false but current filename differs from expected: e.g., stripping
	//    author prefix from files that still have it (like "[Author] Title.epub" -> "Title.epub")
	// A File of several Tracks renames every Track to its numbered name.
	if isResync && !bookOrganizeDeferred(ctx) {
		library, err := w.libraryService.RetrieveLibrary(ctx, libraries.RetrieveLibraryOptions{
			ID: &book.LibraryID,
		})
		if err != nil {
			logWarn("failed to retrieve library for file organization", logger.Data{"error": err.Error()})
		} else if library.OrganizeFileStructure {
			organizeOpts := w.fileOrganizeOptions(ctx, file, book)

			if file.IsMultiTrack() {
				// Disk and database agree whatever fails inside.
				if err := w.bookService.OrganizeTrackFile(ctx, file, fileutils.AudioBookDir(file.Filepath, libraryRoots(library)), organizeOpts, false); err != nil {
					logWarn("failed to rename Tracks after name change", logger.Data{"file_id": file.ID, "error": err.Error()})
				}
			} else {
				// Rename the file
				// Use RenameOrganizedFileOnly to avoid renaming the book sidecar.
				// File-level changes (name) should not affect a folder book's
				// sidecar; only book-level changes (title, author) rename it.
				// RecordOrganizedFilepath carries the sidecar of a book keyed by
				// the file.
				newPath, err := fileutils.RenameOrganizedFileOnly(file.Filepath, organizeOpts)
				if err != nil {
					logWarn("failed to rename file after name change", logger.Data{
						"file_id": file.ID,
						"path":    file.Filepath,
						"error":   err.Error(),
					})
				} else if newPath != file.Filepath {
					logInfo("renamed file after name change", logger.Data{
						"file_id":  file.ID,
						"old_path": file.Filepath,
						"new_path": newPath,
					})
					// Record the new path and cover filename (covers are renamed by
					// the rename function). A failure is logged and the rename
					// undone inside, leaving file at its old path.
					_ = w.bookService.RecordOrganizedFilepath(ctx, file, file.Filepath, newPath, false)
				}
			}
		}
	}

	// Update narrators (for M4B files, from metadata)
	if len(metadata.Narrators) > 0 {
		existingNarratorSource := ""
		if file.NarratorSource != nil {
			existingNarratorSource = *file.NarratorSource
		}
		existingNarratorNames := make([]string, 0, len(file.Narrators))
		for _, n := range file.Narrators {
			if n.Person != nil {
				existingNarratorNames = append(existingNarratorNames, n.Person.Name)
			}
		}

		narratorSource := metadata.SourceForField("narrators")
		if shouldUpdateRelationship(metadata.Narrators, existingNarratorNames, narratorSource, existingNarratorSource, fileRules) {
			logInfo("updating narrators", logger.Data{"new_count": len(metadata.Narrators), "old_count": len(file.Narrators)})

			// Collect narrators for batch insert (replaces immediate delete + create)
			relUpdates.DeleteNarrators = true
			relUpdates.Narrators = nil // Clear any previous collection
			for i, narratorName := range metadata.Narrators {
				var person *models.Person
				var err error
				if cache != nil {
					person, err = cache.GetOrCreatePerson(ctx, narratorName, book.LibraryID, w.personService)
				} else {
					person, err = w.personService.FindOrCreatePerson(ctx, narratorName, book.LibraryID)
				}
				if err != nil {
					logWarn("failed to find/create person for narrator", logger.Data{"name": narratorName, "error": err.Error()})
					continue
				}
				relUpdates.Narrators = append(relUpdates.Narrators, &models.Narrator{
					FileID:    file.ID,
					PersonID:  person.ID,
					SortOrder: i + 1,
				})
			}

			// Update narrator source
			file.NarratorSource = &narratorSource
			if err := w.bookService.UpdateFile(ctx, file, books.UpdateFileOptions{Columns: []string{"narrator_source"}}); err != nil {
				return nil, errors.Wrap(err, "failed to update narrator source")
			}
		}
	}
	// Update narrators (from sidecar)
	if fileSidecarData != nil && len(fileSidecarData.Narrators) > 0 {
		sidecarNarratorNames := make([]string, 0, len(fileSidecarData.Narrators))
		for _, n := range fileSidecarData.Narrators {
			sidecarNarratorNames = append(sidecarNarratorNames, n.Name)
		}
		existingNarratorSource := ""
		if file.NarratorSource != nil {
			existingNarratorSource = *file.NarratorSource
		}
		existingNarratorNames := make([]string, 0, len(file.Narrators))
		for _, n := range file.Narrators {
			if n.Person != nil {
				existingNarratorNames = append(existingNarratorNames, n.Person.Name)
			}
		}

		if shouldApplySidecarRelationship(sidecarNarratorNames, existingNarratorNames, existingNarratorSource, forceRefresh) {
			logInfo("updating narrators from sidecar", logger.Data{"new_count": len(fileSidecarData.Narrators), "old_count": len(file.Narrators)})

			// Collect narrators for batch insert (replaces any metadata collection)
			relUpdates.DeleteNarrators = true
			relUpdates.Narrators = nil // Clear previous collection
			for i, sidecarNarrator := range fileSidecarData.Narrators {
				var person *models.Person
				var err error
				if cache != nil {
					person, err = cache.GetOrCreatePerson(ctx, sidecarNarrator.Name, book.LibraryID, w.personService)
				} else {
					person, err = w.personService.FindOrCreatePerson(ctx, sidecarNarrator.Name, book.LibraryID)
				}
				if err != nil {
					logWarn("failed to find/create person for narrator", logger.Data{"name": sidecarNarrator.Name, "error": err.Error()})
					continue
				}
				relUpdates.Narrators = append(relUpdates.Narrators, &models.Narrator{
					FileID:    file.ID,
					PersonID:  person.ID,
					SortOrder: i + 1,
				})
			}

			// Update narrator source
			file.NarratorSource = &sidecarSource
			if err := w.bookService.UpdateFile(ctx, file, books.UpdateFileOptions{Columns: []string{"narrator_source"}}); err != nil {
				return nil, errors.Wrap(err, "failed to update narrator source")
			}
		}
	}

	// Acquire per-book lock to prevent concurrent updates when multiple files
	// belonging to the same book are processed in parallel. This lock covers:
	// - Relationship updates (authors, series, genres, tags, narrators)
	// - Search index updates
	if cache != nil {
		unlock := cache.LockBook(book.ID)
		defer unlock()
	}

	// Batch update all collected relationships (authors, series, genres, tags, narrators)
	if relUpdates.DeleteAuthors || relUpdates.DeleteSeries || relUpdates.DeleteGenres || relUpdates.DeleteTags || relUpdates.DeleteNarrators {
		if err := w.UpdateBookRelationships(ctx, book.ID, relUpdates); err != nil {
			logWarn("failed to update book relationships", logger.Data{"error": err.Error()})
		}
	}

	// Reorganize after path-affecting relationships have been persisted. The
	// earlier filename check runs before narrator updates, so narrator-only
	// changes need this pass even when a sibling file already restored authors.
	// Full scans defer organization until discovery and processing finish.
	narratorsChanged := models.IsAudiobookFileType(file.FileType) && relUpdates.DeleteNarrators
	// Series numbers are part of organized folder names whenever the book has
	// a main CBZ (the organizer's own rule for hybrid books), so a restored or
	// replaced membership is path-affecting even when the scanned file is
	// the book's EPUB.
	seriesChanged := relUpdates.DeleteSeries && bookHasMainCBZ(book, file)
	if isMainFile && (bookTitleChanged || authorsChanged || narratorsChanged || seriesChanged) && isResync && !bookOrganizeDeferred(ctx) {
		book, err = w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &book.ID})
		if err != nil {
			logWarn("failed to reload book for organization", logger.Data{"error": err.Error()})
		} else {
			if err := w.bookService.UpdateBook(ctx, book, books.UpdateBookOptions{OrganizeFiles: true}); err != nil {
				logWarn("failed to organize book files after metadata change", logger.Data{
					"book_id": book.ID,
					"error":   err.Error(),
				})
			} else {
				book, err = w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &book.ID})
				if err != nil {
					logWarn("failed to reload book after organization", logger.Data{"error": err.Error()})
				}
				file, err = w.bookService.RetrieveFileWithRelations(ctx, file.ID)
				if err != nil {
					logWarn("failed to reload file after organization", logger.Data{"error": err.Error()})
				}
			}
		}
	}

	// Update identifiers (from metadata)
	if len(metadata.Identifiers) > 0 {
		existingIdentifierSource := ""
		if file.IdentifierSource != nil {
			existingIdentifierSource = *file.IdentifierSource
		}
		existingIdentifierValues := fileIdentifierKeys(file.Identifiers)
		newIdentifierValues := parsedIdentifierKeys(metadata.Identifiers)

		identifierSource := metadata.SourceForField("identifiers")
		updateIdentifiers := shouldUpdateRelationship(newIdentifierValues, existingIdentifierValues, identifierSource, existingIdentifierSource, fileRules)
		if !updateIdentifiers && equalStringSlices(newIdentifierValues, existingIdentifierValues) {
			updateIdentifiers = identifierAttributionStale(file.Identifiers, existingIdentifierSource, metadata.Identifiers, identifierSource, forceRefresh)
		}
		if updateIdentifiers {
			logInfo("updating identifiers", logger.Data{"new_count": len(metadata.Identifiers), "old_count": len(file.Identifiers)})

			// Delete existing identifiers
			if err := w.bookService.DeleteFileIdentifiers(ctx, file.ID); err != nil {
				return nil, errors.Wrap(err, "failed to delete existing identifiers")
			}

			// Create new identifiers in bulk
			fileIdentifiers := make([]*models.FileIdentifier, 0, len(metadata.Identifiers))
			for _, id := range metadata.Identifiers {
				entrySource := id.Source
				if entrySource == "" {
					entrySource = identifierSource
				}
				fileIdentifiers = append(fileIdentifiers, &models.FileIdentifier{
					FileID: file.ID,
					Type:   id.Type,
					Value:  id.Value,
					Source: entrySource,
				})
			}
			if err := w.bookService.BulkCreateFileIdentifiers(ctx, fileIdentifiers); err != nil {
				logWarn("failed to create identifiers", logger.Data{"error": err.Error()})
			}

			// Update identifier source
			file.IdentifierSource = &identifierSource
			if err := w.bookService.UpdateFile(ctx, file, books.UpdateFileOptions{Columns: []string{"identifier_source"}}); err != nil {
				return nil, errors.Wrap(err, "failed to update identifier source")
			}
		}
	}
	// Update identifiers (from sidecar)
	if fileSidecarData != nil && len(fileSidecarData.Identifiers) > 0 {
		sidecarIdentifierValues := sidecarIdentifierKeys(fileSidecarData.Identifiers)
		existingIdentifierSource := ""
		if file.IdentifierSource != nil {
			existingIdentifierSource = *file.IdentifierSource
		}
		existingIdentifierValues := fileIdentifierKeys(file.Identifiers)

		if shouldApplySidecarRelationship(sidecarIdentifierValues, existingIdentifierValues, existingIdentifierSource, forceRefresh) {
			logInfo("updating identifiers from sidecar", logger.Data{"new_count": len(fileSidecarData.Identifiers), "old_count": len(file.Identifiers)})

			// Delete existing identifiers
			if err := w.bookService.DeleteFileIdentifiers(ctx, file.ID); err != nil {
				return nil, errors.Wrap(err, "failed to delete existing identifiers")
			}

			// Create new identifiers from sidecar in bulk
			fileIdentifiers := make([]*models.FileIdentifier, 0, len(fileSidecarData.Identifiers))
			for _, id := range fileSidecarData.Identifiers {
				fileIdentifiers = append(fileIdentifiers, &models.FileIdentifier{
					FileID: file.ID,
					Type:   id.Type,
					Value:  id.Value,
					Source: sidecarSource,
				})
			}
			if err := w.bookService.BulkCreateFileIdentifiers(ctx, fileIdentifiers); err != nil {
				logWarn("failed to create identifiers", logger.Data{"error": err.Error()})
			}

			// Update identifier source
			file.IdentifierSource = &sidecarSource
			if err := w.bookService.UpdateFile(ctx, file, books.UpdateFileOptions{Columns: []string{"identifier_source"}}); err != nil {
				return nil, errors.Wrap(err, "failed to update identifier source")
			}
		}
	}

	// ==========================================================================
	// Update chapters (from metadata)
	// ==========================================================================

	if len(metadata.Chapters) > 0 {
		existingChapterSource := file.ChapterSource
		chapterSource := metadata.SourceForField("chapters")

		// Plugin file parsers can return chapters with a negative start
		// page. Drop them here, as the sidecar path does, so every
		// source is covered and no invalid chapter reaches the database.
		parsedChapters, droppedChapters := dropNegativeStartPageChapters(metadata.Chapters)
		shouldUpdate := chapters.ShouldUpdateChapters(parsedChapters, chapterSource, existingChapterSource, forceRefresh)
		if droppedChapters > 0 {
			// "stored" tells whether the remaining chapters replaced the
			// file's chapters, or lost on priority (or were all dropped).
			logWarn("dropping chapters with a negative start page", logger.Data{
				"path":           file.Filepath,
				"chapter_source": chapterSource,
				"dropped_count":  droppedChapters,
				"stored":         shouldUpdate,
			})
		}

		if shouldUpdate {
			logInfo("updating chapters", logger.Data{"chapter_count": len(parsedChapters)})

			// Replace all chapters with new ones from metadata
			replaced, err := w.chapterService.ReplaceChapters(ctx, file.ID, parsedChapters)
			if err != nil {
				return nil, errors.Wrap(err, "failed to replace chapters")
			}

			// Update chapter source on file. Unchanged chapters under the
			// same source leave the file as it is, so a Resync that reads
			// the same chapters changes nothing (ADR 0023).
			if replaced || file.ChapterSource == nil || *file.ChapterSource != chapterSource {
				file.ChapterSource = &chapterSource
				if err := w.bookService.UpdateFile(ctx, file, books.UpdateFileOptions{Columns: []string{"chapter_source"}}); err != nil {
					return nil, errors.Wrap(err, "failed to update chapter source")
				}
			}
		}
	}

	// Update chapters (from sidecar)
	if fileSidecarData != nil && len(fileSidecarData.Chapters) > 0 {
		// Convert sidecar chapters to ParsedChapter format
		sidecarChapters := convertSidecarChapters(fileSidecarData.Chapters)

		if chapters.ShouldUpdateChapters(sidecarChapters, sidecarSource, file.ChapterSource, forceRefresh) {
			logInfo("updating chapters from sidecar", logger.Data{"chapter_count": len(sidecarChapters)})

			// Replace all chapters with new ones from sidecar
			replaced, err := w.chapterService.ReplaceChapters(ctx, file.ID, sidecarChapters)
			if err != nil {
				return nil, errors.Wrap(err, "failed to replace chapters from sidecar")
			}

			// Update chapter source on file. Chapters the sidecar holds
			// unchanged are Shisho's own copy of the stored ones (ADR 0027),
			// so they keep the source they were stored under.
			if replaced {
				file.ChapterSource = &sidecarSource
				if err := w.bookService.UpdateFile(ctx, file, books.UpdateFileOptions{Columns: []string{"chapter_source"}}); err != nil {
					return nil, errors.Wrap(err, "failed to update chapter source")
				}
			}
		}
	}

	// Update cover page (from sidecar) for page-based formats (CBZ, PDF).
	// This restores user-selected cover page from sidecar after library rescans.
	if fileSidecarData != nil && fileSidecarData.CoverPage != nil && models.IsPageBasedFileType(file.FileType) {
		existingCoverSource := ""
		if file.CoverSource != nil {
			existingCoverSource = *file.CoverSource
		}

		// Check if we should apply sidecar (don't override manual selections)
		// Sidecar has priority 1, manual has priority 0 (lower = higher priority)
		sidecarPriority := models.GetDataSourcePriority(models.DataSourceSidecar)
		existingPriority := models.GetDataSourcePriority(existingCoverSource)
		if existingCoverSource == "" {
			existingPriority = models.GetDataSourcePriority(models.DataSourceFilepath)
		}

		// Only apply if sidecar has equal or higher priority than existing source
		// and the cover page is different (or not set)
		shouldApply := !forceRefresh && sidecarPriority <= existingPriority
		isDifferent := file.CoverPage == nil || *file.CoverPage != *fileSidecarData.CoverPage

		if shouldApply && isDifferent {
			fromPage := file.CoverPage
			page := *fileSidecarData.CoverPage
			extractErr, updateErr := w.applyPageCover(ctx, file, page, sidecarSource)
			switch {
			case extractErr != nil:
				logWarn("failed to extract cover page from sidecar", logger.Data{
					"error":      extractErr.Error(),
					"cover_page": page,
				})
			case updateErr != nil:
				return nil, errors.Wrap(updateErr, "failed to update cover page from sidecar")
			default:
				logInfo("updating cover page from sidecar", logger.Data{
					"from_page": fromPage,
					"to_page":   page,
				})
			}
		}
	}

	// Update cover page (from plugin-supplied metadata) for page-based formats.
	// Plugin enrichers (and plugin fileParsers) can identify a cover page that
	// isn't the file parser's default (typically page 0); apply their value
	// when the source priority allows.
	//
	// This branch only fires for plugin-sourced CoverPage. The file parser's
	// own default (cbz_metadata / pdf_metadata) is already written by
	// scanFileCreateNew, and re-applying it here would silently revert a
	// user's page-picker selection on any forced rescan — see
	// TestRecoverMissingCover_RespectsCoverPage. Sidecar-sourced CoverPage is
	// handled by the dedicated sidecar branch above.
	metadataCoverSource := metadata.SourceForField("cover")
	isPluginCoverSource := strings.HasPrefix(metadataCoverSource, models.DataSourcePluginPrefix)
	if metadata.CoverPage != nil && models.IsPageBasedFileType(file.FileType) && isPluginCoverSource {
		existingCoverSource := ""
		if file.CoverSource != nil {
			existingCoverSource = *file.CoverSource
		}

		metadataPriority := fileRules.priority(metadataCoverSource)
		existingPriority := fileRules.priority(existingCoverSource)

		shouldApply := metadataPriority <= existingPriority &&
			!fileRules.keepsStoredPluginValue(metadataPriority, existingPriority)
		isDifferent := file.CoverPage == nil || *file.CoverPage != *metadata.CoverPage

		if shouldApply && isDifferent {
			page := *metadata.CoverPage
			// Bounds guard — mirrors persistMetadata's handling so scan-path
			// warnings are just as actionable as the identify-apply path.
			switch {
			case page < 0:
				logWarn("plugin-provided cover page is negative, skipping", logger.Data{
					"cover_page": page,
					"source":     metadataCoverSource,
				})
			case file.PageCount == nil:
				logWarn("cover page skipped: page count unknown", logger.Data{
					"cover_page": page,
					"source":     metadataCoverSource,
				})
			case page >= *file.PageCount:
				logWarn("plugin-provided cover page is out of range, skipping", logger.Data{
					"cover_page": page,
					"page_count": *file.PageCount,
					"source":     metadataCoverSource,
				})
			default:
				fromPage := file.CoverPage
				extractErr, updateErr := w.applyPageCover(ctx, file, page, metadataCoverSource)
				switch {
				case extractErr != nil:
					logWarn("failed to extract cover page from metadata", logger.Data{
						"error":      extractErr.Error(),
						"cover_page": page,
						"source":     metadataCoverSource,
					})
				case updateErr != nil:
					return nil, errors.Wrap(updateErr, "failed to update cover page from metadata")
				default:
					logInfo("updating cover page from metadata", logger.Data{
						"from_page": fromPage,
						"to_page":   page,
						"source":    metadataCoverSource,
					})
				}
			}
		}
	}

	// ==========================================================================
	// Write sidecar files
	// ==========================================================================

	// Reload book and file with full relations before writing sidecars
	reloadedBook, err := w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &book.ID})
	if err != nil {
		logWarn("failed to reload book for sidecar", logger.Data{"error": err.Error()})
	} else {
		// For root-level files with OrganizeFileStructure enabled, pre-create
		// the synthetic organized folder so the soon-to-run organize step can
		// move the file into it and the book sidecar lands at the final path.
		// When OrganizeFileStructure is disabled, WriteBookSidecarFromModel's
		// fallback anchors the sidecar next to the file, so no MkdirAll here.
		// If MkdirAll fails (permissions, etc.) we still attempt the write —
		// the fallback will anchor next to the file so metadata isn't silently
		// lost, just ends up at the pre-organize path.
		if info, statErr := os.Stat(reloadedBook.Filepath); statErr != nil || !info.IsDir() {
			lib, libErr := w.libraryService.RetrieveLibrary(ctx, libraries.RetrieveLibraryOptions{
				ID: &reloadedBook.LibraryID,
			})
			if libErr != nil {
				logWarn("failed to retrieve library for sidecar", logger.Data{"error": libErr.Error()})
			} else if lib.OrganizeFileStructure {
				if mkdirErr := os.MkdirAll(reloadedBook.Filepath, 0755); mkdirErr != nil {
					logWarn("failed to create book directory for sidecar", logger.Data{"error": mkdirErr.Error()})
				}
			}
		}

		if err := sidecar.WriteBookSidecarFromModel(reloadedBook); err != nil {
			logWarn("failed to write book sidecar", logger.Data{"error": err.Error()})
		}
		book = reloadedBook
	}

	reloadedFile, err := w.bookService.RetrieveFileWithRelations(ctx, file.ID)
	if err != nil {
		logWarn("failed to reload file for sidecar", logger.Data{"error": err.Error()})
	} else {
		if err := sidecar.WriteFileSidecarFromModel(reloadedFile); err != nil {
			logWarn("failed to write file sidecar", logger.Data{"error": err.Error()})
		}
		file = reloadedFile
	}

	// ==========================================================================
	// Update search index
	// ==========================================================================

	// Only update search index for individual resyncs. For full library scans,
	// RebuildAllIndexes is called at the end of ProcessScanJob. The book and
	// its series are reindexed by the deferred ReindexAffected set up with
	// the snapshot above. People, genres, tags, and publishers created via
	// FindOrCreate* during this resync still need their own rows: their FTS
	// tables have no triggers, so a new row is invisible to the FTS-backed
	// list/search endpoints until something indexes it.
	if indexSearch {
		w.indexBookRelations(ctx, book, oldRels, logWarn)
	}

	// ==========================================================================
	// Safety-net recompute of reviewed state
	// ==========================================================================
	//
	// Relationship rows (narrators, authors, genres, tags, series, identifiers)
	// are bulk-inserted via UpdateBookRelationships *after* the per-relationship
	// source-column UpdateFile/UpdateBook calls that trigger recompute. Those
	// earlier triggers fire while the old rows are still in place, so the final
	// reviewed value can be stale. A single recompute here, after all mutations
	// are complete, ensures the flag is accurate. Non-fatal: a missed recompute
	// is self-healing (the recompute_review background job or the next file
	// mutation will correct it).
	w.bookService.RecomputeReviewedForFile(ctx, file.ID)

	return &ScanResult{File: file, Book: book, FileCreated: false}, nil
}

// scanFileCreateNew creates a new file and book record for a file that exists on disk
// but not in the database. It handles:
// 1. Determining if this is a root-level file or directory-based file
// 2. Finding or creating the parent book
// 3. Creating the file record
// 4. Extracting and saving the cover image
// 5. Calling scanFileCore to update metadata
//
// This function is called by scanFileByPath when a file exists on disk but not in DB.
func (w *Worker) scanFileCreateNew(ctx context.Context, opts ScanOptions, cache *ScanCache) (*ScanResult, error) {
	log := logger.FromContext(ctx)

	logWarn := scanWarn(ctx, log, opts.JobLog)

	logInfo := scanInfo(log, opts.JobLog)

	path := opts.FilePath

	// Get file stats
	stats, err := os.Stat(path)
	if err != nil {
		return nil, errors.Wrap(err, "failed to stat file")
	}
	size := stats.Size()
	modTime := stats.ModTime()
	fileType := models.FileTypeForPath(path)

	// An audiobook File is made of Tracks: the group its Book directory's
	// regroup planned for this path, or the path alone.
	var audioTracks []*models.FileTrack
	if models.IsAudiobookFileType(fileType) {
		if plan := audioPlansFrom(ctx).forPath(path); plan != nil {
			audioTracks = plan.trackRows()
		} else {
			audioTracks = []*models.FileTrack{{Filepath: path}}
		}
	}

	// Parse metadata from file
	var metadata *mediafile.ParsedMetadata
	if audioTracks != nil {
		metadata, err = w.parseAudioFile(ctx, fileType, audioTracks)
		if err == nil {
			size = tracksSize(audioTracks)
			if latest := tracksModTime(audioTracks); latest != nil {
				modTime = *latest
			}
		}
	} else {
		metadata, err = w.parseFileMetadata(ctx, path, fileType)
	}
	if errors.Is(err, mediafile.ErrDRMProtected) {
		logDRMSkip(path, logWarn)
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrap(err, "failed to parse file metadata")
	}

	// Get library to determine book path and check for root-level files
	library, err := w.libraryService.RetrieveLibrary(ctx, libraries.RetrieveLibraryOptions{
		ID: &opts.LibraryID,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to retrieve library")
	}

	// Determine if this is a root-level file (directly in library path). An
	// audio file in a disc folder belongs to the folder's parent.
	tempBookPath := filepath.Dir(path)
	if audioTracks != nil {
		tempBookPath = fileutils.AudioBookDir(path, libraryRoots(library))
	}
	isRootLevelFile := false
	var containingLibraryPath string
	for _, libraryPath := range library.LibraryPaths {
		if tempBookPath == libraryPath.Filepath {
			isRootLevelFile = true
			containingLibraryPath = libraryPath.Filepath
			break
		}
	}

	// Populate empty metadata fields from filepath (authors, narrators, series).
	// For root-level files, bookPath isn't computed yet so we pass the file path —
	// extractAuthorsFromFilepath uses the filename when isRootLevelFile=true.
	fpBookPath := tempBookPath
	if isRootLevelFile {
		fpBookPath = path
	}
	if ui := uploadImportFrom(ctx); ui != nil && ui.readFolderAs != "" && !isRootLevelFile && metadata != nil && strings.TrimSpace(metadata.Title) == "" {
		// An Upload numbered the Book's folder only to keep it apart, so the
		// title is read from the name the folder would have had.
		metadata.Title = deriveInitialTitle(filepath.Join(filepath.Dir(tempBookPath), ui.readFolderAs, filepath.Base(path)), false, nil)
		if metadata.FieldDataSources == nil {
			metadata.FieldDataSources = map[string]string{}
		}
		metadata.FieldDataSources["title"] = models.DataSourceFilepath
	}
	applyFilepathFallbacks(metadata, path, fpBookPath, fileType, isRootLevelFile)

	// Determine book path
	bookPath := tempBookPath
	var into *models.Book
	if opts.IntoBookID != 0 {
		into, err = w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &opts.IntoBookID})
		if err != nil {
			return nil, errors.Wrap(err, "failed to retrieve the book to add the file to")
		}
		if into.LibraryID != opts.LibraryID {
			return nil, errors.Errorf("book %d isn't in library %d", into.ID, opts.LibraryID)
		}
		bookPath = into.Filepath
	}
	if isRootLevelFile && into == nil {
		// A file that shares its name without the extension with a main file
		// beside it joins that file's Book, as the files of a Book folder
		// share one: "Story.epub" and "Story.pdf" are one Book in two formats,
		// whatever their metadata says, and the Book's sidecar is named after
		// that shared name. Holding the name's lock while looking keeps two
		// such files scanned at once from making a Book each.
		if cache != nil {
			unlock := cache.LockBookPath(stemLockKey(path), opts.LibraryID)
			defer unlock()
		}
		bookPath, err = w.bookPathOfSameNamedFile(ctx, opts.LibraryID, path)
		if err != nil {
			return nil, err
		}
	}
	if isRootLevelFile && into == nil && bookPath == "" {
		// For root-level files, compute the expected organized folder path so that
		// multiple root-level files with the same title/author will share a book.
		// This ensures "Wind and Truth.epub" and "Wind and Truth.m4b" become one book.
		title := deriveInitialTitle(path, isRootLevelFile, metadata)
		var authorNames []string
		for _, author := range metadata.Authors {
			authorNames = append(authorNames, author.Name)
		}
		organizedFolderName := fileutils.GenerateOrganizedFolderName(fileutils.OrganizedNameOptions{
			AuthorNames: authorNames,
			Title:       title,
			FileType:    fileType,
		})
		bookPath = filepath.Join(containingLibraryPath, organizedFolderName)
	}

	// Acquire per-path lock to prevent concurrent book creation for same path.
	// This is needed when multiple files in the same directory are processed in parallel.
	if cache != nil {
		unlock := cache.LockBookPath(bookPath, opts.LibraryID)
		defer unlock()
	}

	// Check if a book already exists for this path
	existingBook := into
	if existingBook == nil {
		existingBook, err = w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{
			Filepath:  &bookPath,
			LibraryID: &opts.LibraryID,
		})
		if err != nil && !errors.Is(err, errcodes.NotFound("Book")) {
			return nil, errors.Wrap(err, "failed to check for existing book")
		}
	}

	// Create or reuse book
	var book *models.Book
	if existingBook != nil {
		logInfo("using existing book for new file", logger.Data{"book_id": existingBook.ID, "path": path})
		book = existingBook
	} else {
		// Derive initial title from filepath or metadata
		title := deriveInitialTitle(path, isRootLevelFile, metadata)
		titleSource := models.DataSourceFilepath
		if metadata != nil && strings.TrimSpace(metadata.Title) != "" {
			titleSource = metadata.SourceForField("title")
		}

		logInfo("creating new book", logger.Data{"title": title, "path": bookPath})
		book = &models.Book{
			LibraryID:       opts.LibraryID,
			Filepath:        bookPath,
			Title:           title,
			TitleSource:     titleSource,
			SortTitle:       sortname.ForTitle(title),
			SortTitleSource: titleSource,
			AuthorSource:    models.DataSourceFilepath,
		}
		if err := w.bookService.CreateBook(ctx, book); err != nil {
			return nil, errors.Wrap(err, "failed to create book")
		}
		// Authors, series, and narrators from filepath are already populated on metadata
		// by applyFilepathFallbacks above. scanFileCore will create the DB records.
	}

	// Decide whether this new file should be a supplement based on filename
	// pattern + on-disk siblings. Only applies to PDFs in directory-based
	// books — root-level PDFs always stay main here. Root-level supplement
	// linking is handled later in the function via discoverRootLevelSupplements
	// (basename-prefix matching against the main file). An Upload adding
	// files has already chosen which are supplements, and adds those as
	// supplements itself, so a file it adds as a main file stays one.
	classifyAsSupplement := false
	if fileType == models.FileTypePDF && !isRootLevelFile && uploadImportFrom(ctx) == nil &&
		looksLikePDFSupplement(filepath.Base(path), w.config.PDFSupplementFilenames) {
		// Reuse-existing-book optimization: if a book row already lives at
		// this bookPath, another file in this directory was already imported.
		// scanFileCreateNew only runs for files not yet in the DB, so the
		// existing book guarantees a sibling without re-walking the disk.
		if existingBook != nil {
			classifyAsSupplement = true
		} else {
			// On-disk sibling check: look for any non-PDF main-eligible file
			// in the book directory. This is what makes the rule
			// ordering-independent when both files arrive in the same scan.
			var pluginExts map[string]struct{}
			if w.pluginManager != nil {
				pluginExts = w.pluginManager.RegisteredFileExtensions()
			}
			hasSibling, sibErr := hasNonPDFMainSibling(bookPath, pluginExts)
			if sibErr != nil {
				logWarn("failed to check for sibling main file", logger.Data{"error": sibErr.Error(), "dir": bookPath})
			} else if hasSibling {
				classifyAsSupplement = true
			}
		}
	}

	// Handle cover extraction. extractAndSaveCover also adopts a cover file
	// that already sits next to the source file on disk, so we always call
	// it — even when the parser returned no cover data for the source.
	// Skipped for files we're about to create as supplements, matching the
	// supplement-discovery code path further down (supplements don't get
	// scanned-cover extraction).
	var coverImagePath *string
	var coverMimeType *string
	var coverSource *string
	var coverPage *int

	if !classifyAsSupplement {
		coverFilename, extractedMimeType, wasPreExisting, err := w.extractAndSaveCover(ctx, path, metadata, opts.JobLog)
		if err != nil {
			logWarn("failed to extract cover", logger.Data{"error": err.Error()})
		} else if coverFilename != "" {
			coverImagePath = &coverFilename
			if extractedMimeType != "" {
				coverMimeType = &extractedMimeType
			}
			if wasPreExisting {
				existingCoverSource := models.DataSourceExistingCover
				coverSource = &existingCoverSource
			} else {
				cs := metadata.SourceForField("cover")
				coverSource = &cs
			}
		}
		if metadata != nil && metadata.CoverPage != nil {
			coverPage = metadata.CoverPage
		}
	}

	// Create file record
	logInfo("creating file", logger.Data{"path": path, "filesize": size, "is_supplement": classifyAsSupplement})
	fileRole := models.FileRoleMain
	if classifyAsSupplement {
		fileRole = models.FileRoleSupplement
	}
	file := &models.File{
		LibraryID:          opts.LibraryID,
		BookID:             book.ID,
		Filepath:           path,
		FileType:           fileType,
		FileRole:           fileRole,
		FilesizeBytes:      size,
		FileModifiedAt:     &modTime,
		CoverImageFilename: coverImagePath,
		CoverMimeType:      coverMimeType,
		CoverSource:        coverSource,
		CoverPage:          coverPage,
	}

	// Set fields from metadata if provided (parsers only set what's relevant)
	if metadata != nil {
		if metadata.Duration > 0 {
			durationSeconds := metadata.Duration.Seconds()
			file.AudiobookDurationSeconds = &durationSeconds
		}
		if metadata.BitrateBps > 0 {
			file.AudiobookBitrateBps = &metadata.BitrateBps
		}
		if metadata.Codec != "" {
			file.AudiobookCodec = &metadata.Codec
		}
		if metadata.PageCount != nil {
			file.PageCount = metadata.PageCount
		}
		file.WordCount = metadata.WordCount
	}

	if err := w.bookService.CreateFileWithTracks(ctx, file, audioTracks); err != nil {
		return nil, errors.Wrap(err, "failed to create file")
	}
	// Narrators from filepath are already populated on metadata by
	// applyFilepathFallbacks above. scanFileCore will create the DB records.

	// Reload file with relations for scanFileCore
	file, err = w.bookService.RetrieveFileWithRelations(ctx, file.ID)
	if err != nil {
		return nil, errors.Wrap(err, "failed to reload file")
	}

	// Reload book with relations for scanFileCore
	book, err = w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &book.ID})
	if err != nil {
		return nil, errors.Wrap(err, "failed to reload book")
	}

	// The File is new; its Book may already be in the library. The parser's
	// source is taken before enrichment adds plugin sources.
	createState := fileScanState{bookKnown: existingBook != nil}
	if metadata != nil {
		createState.parserSource = metadata.DataSource
	}
	_, createFileRules := createState.rules(opts.ForceRefresh)

	// Run metadata enrichers after parsing. A new File gets every automatic
	// enricher, even in a scan that enriches known Files with one plugin;
	// a File imported again because its Book went missing doesn't.
	if !opts.SkipPlugins {
		var only *pluginIdentity
		if opts.Reimport {
			only = knownFileEnricher(ctx)
		}
		metadata = w.runMetadataEnrichers(ctx, metadata, file, book, opts.LibraryID, opts.JobLog, only, opts.ForceRefresh)
	}

	// Apply enricher cover if it's higher resolution than the current cover
	w.upgradeEnricherCover(ctx, metadata, file, createFileRules, opts.JobLog)

	// Use scanFileCore to handle all metadata updates (authors, series, etc.)
	// This is a batch scan (FilePath mode), so pass isResync=false to skip book organization
	result, err := w.scanFileCore(ctx, file, book, metadata, opts.ForceRefresh, createState, false, opts.JobLog, cache)
	if err != nil {
		return nil, errors.Wrap(err, "failed to update metadata")
	}

	// Mark as file created
	result.FileCreated = true
	result.BookCreated = existingBook == nil

	// Discover and create supplement files
	w.discoverAndCreateSupplements(ctx, book, path, isRootLevelFile, opts.LibraryID, library, opts.JobLog)

	return result, nil
}

// discoverAndCreateSupplements finds and creates supplement files for a book.
// This is called after creating a new book/file to add any supplements in the same directory.
func (w *Worker) discoverAndCreateSupplements(
	ctx context.Context,
	book *models.Book,
	mainFilePath string,
	isRootLevelFile bool,
	libraryID int,
	library *models.Library,
	jobLog *joblogs.JobLogger,
) {
	log := logger.FromContext(ctx)

	logWarn := scanWarn(ctx, log, jobLog)
	logInfo := scanInfo(log, jobLog)

	if !isRootLevelFile {
		// Directory-based book: scan directory for supplements
		bookPath := book.Filepath
		supplements, err := discoverSupplements(bookPath, w.config.SupplementExcludePatterns)
		if err != nil {
			logWarn("failed to discover supplements", logger.Data{"error": err.Error()})
			return
		}
		for _, suppPath := range supplements {
			// Check if supplement already exists
			existingSupp, err := w.bookService.RetrieveFile(ctx, books.RetrieveFileOptions{
				Filepath:  &suppPath,
				LibraryID: &libraryID,
			})
			if err != nil && !errors.Is(err, errcodes.NotFound("File")) {
				logWarn("error checking supplement", logger.Data{"path": suppPath, "error": err.Error()})
				continue
			}
			if existingSupp != nil {
				continue // Already exists
			}

			// Get file info
			suppStat, err := os.Stat(suppPath)
			if err != nil {
				logWarn("can't stat supplement", logger.Data{"path": suppPath, "error": err.Error()})
				continue
			}

			suppFile := &models.File{
				LibraryID:     libraryID,
				BookID:        book.ID,
				Filepath:      suppPath,
				FileType:      models.FileTypeForPath(suppPath),
				FileRole:      models.FileRoleSupplement,
				FilesizeBytes: suppStat.Size(),
			}

			if err := w.bookService.CreateFile(ctx, suppFile); err != nil {
				logWarn("failed to create supplement", logger.Data{"path": suppPath, "error": err.Error()})
				continue
			}
			logInfo("created supplement file", logger.Data{"path": suppPath, "file_id": suppFile.ID})
		}
	} else {
		// Root-level book: find supplements by basename matching
		for _, libraryPath := range library.LibraryPaths {
			if filepath.Dir(mainFilePath) == libraryPath.Filepath {
				supplements, err := discoverRootLevelSupplements(mainFilePath, libraryPath.Filepath, w.config.SupplementExcludePatterns)
				if err != nil {
					logWarn("failed to discover root supplements", logger.Data{"error": err.Error()})
					break
				}
				for _, suppPath := range supplements {
					existingSupp, err := w.bookService.RetrieveFile(ctx, books.RetrieveFileOptions{
						Filepath:  &suppPath,
						LibraryID: &libraryID,
					})
					if err != nil && !errors.Is(err, errcodes.NotFound("File")) {
						continue
					}
					if existingSupp != nil {
						continue
					}

					suppStat, err := os.Stat(suppPath)
					if err != nil {
						continue
					}

					suppFile := &models.File{
						LibraryID:     libraryID,
						BookID:        book.ID,
						Filepath:      suppPath,
						FileType:      models.FileTypeForPath(suppPath),
						FileRole:      models.FileRoleSupplement,
						FilesizeBytes: suppStat.Size(),
					}

					if err := w.bookService.CreateFile(ctx, suppFile); err != nil {
						continue
					}
					logInfo("created root-level supplement", logger.Data{"path": suppPath, "file_id": suppFile.ID})
				}
				break
			}
		}
	}
}

// nameWithoutExtension is path's base name without its last extension, the
// name a Book sidecar beside it takes, so "Story.kepub.epub" is named
// "Story.kepub".
func nameWithoutExtension(path string) string {
	base := filepath.Base(path)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// stemLockKey is the ScanCache lock key for the name path shares with other
// files beside it, without the extension. The trailing NUL keeps it apart
// from any Book path, which can't contain one.
func stemLockKey(path string) string {
	return filepath.Join(filepath.Dir(path), nameWithoutExtension(path)) + "\x00"
}

// bookPathOfSameNamedFile returns the path of the Book of a main File beside
// path, and still on disk, whose name without the extension is path's, or
// "" when there is none.
func (w *Worker) bookPathOfSameNamedFile(ctx context.Context, libraryID int, path string) (string, error) {
	dir, stem := filepath.Dir(path), nameWithoutExtension(path)
	// Paths from "dir/stem." up to "dir/stem/", "/" being the byte after
	// ".". The "+" keeps SQLite off the library_id index, which it would
	// otherwise prefer and read every File of the library through.
	stemPath := filepath.Join(dir, stem)
	var siblings []*models.File
	err := w.db.NewSelect().Model(&siblings).
		Relation("Book").
		Where("+f.library_id = ?", libraryID).
		Where("f.file_role = ?", models.FileRoleMain).
		Where("f.filepath != ?", path).
		Where("f.filepath >= ?", stemPath+".").
		Where("f.filepath < ?", stemPath+"/").
		Order("f.id ASC").
		Scan(ctx)
	if err != nil {
		return "", errors.Wrap(err, "failed to look for a file sharing the new file's name")
	}
	for _, f := range siblings {
		if f.Book == nil || filepath.Dir(f.Filepath) != dir || nameWithoutExtension(f.Filepath) != stem {
			continue
		}
		if _, err := os.Lstat(f.Filepath); err == nil {
			return f.Book.Filepath, nil
		}
	}
	return "", nil
}

// deriveInitialTitle determines the initial title for a new book from the filepath or metadata.
// For CBZ files, series number indicators like "#007" are normalized to "v7"
// and chapter indicators like "Ch.5" are normalized to "c5"; parenthesized
// metadata like "(2020) (Digital) (group)" is removed.
func deriveInitialTitle(path string, isRootLevelFile bool, metadata *mediafile.ParsedMetadata) string {
	fileType := models.FileTypeForPath(path)

	// If metadata has a title, use it
	if metadata != nil {
		if trimmedTitle := strings.TrimSpace(metadata.Title); trimmedTitle != "" {
			// Normalize series number indicators in metadata title
			if normalizedTitle, _, hasNumber := fileutils.NormalizeSeriesNumberInTitle(trimmedTitle, fileType); hasNumber {
				return normalizedTitle
			}
			return trimmedTitle
		}
	}

	// Fall back to filepath-based title
	var filename string
	if isRootLevelFile {
		// Use the file's base name without extension
		filename = strings.TrimSuffix(filepath.Base(path), models.FileExtensionForPath(path))
	} else {
		// Use the directory name; an audio file in a disc folder takes its
		// parent's.
		dir := filepath.Dir(path)
		if models.IsAudiobookFileType(fileType) {
			dir = fileutils.AudioBookDir(path, nil)
		}
		filename = filepath.Base(dir)
	}

	// Strip author/narrator patterns from filename
	title := strings.TrimSpace(filepathNarratorRE.ReplaceAllString(filepathAuthorRE.ReplaceAllString(filename, ""), ""))

	// Strip parenthesized metadata from CBZ filenames (year, quality, group)
	if fileType == models.FileTypeCBZ {
		title = filepathParensRE.ReplaceAllString(title, "")
		title = strings.TrimSpace(title)
		title = multiSpaceRE.ReplaceAllString(title, " ")
	}

	// If title is empty after stripping, fall back to raw filename, without
	// the " (converted)" a converter's copy can be given.
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(path), models.FileExtensionForPath(path))
		if fileType == models.FileTypeCBZ {
			title = convertedSuffixRE.ReplaceAllString(title, "")
		}
	}

	// Normalize series number indicators in filepath-based title
	if normalizedTitle, _, hasNumber := fileutils.NormalizeSeriesNumberInTitle(title, fileType); hasNumber {
		return normalizedTitle
	}

	return title
}

// maxScanErrorLength caps the stored scan error so a plugin stack trace or a
// runaway message cannot bloat the row or the tooltip that renders it.
const maxScanErrorLength = 500

// scanErrorMessage reduces a parse failure to a short, single-line message
// suitable for storing on the file row and showing in the UI: the innermost
// cause (e.g. "zip: not a valid zip file") rather than the wrapped chain,
// first line only, capped in length, with a generic fallback for empty text.
func scanErrorMessage(scanErr error) string {
	msg := strings.TrimSpace(errors.Cause(scanErr).Error())
	if i := strings.IndexByte(msg, '\n'); i >= 0 {
		msg = strings.TrimSpace(msg[:i])
	}
	if msg == "" {
		return "file could not be parsed"
	}
	if len(msg) > maxScanErrorLength {
		msg = msg[:maxScanErrorLength-3] + "..."
	}
	return msg
}

// recordFileScanError persists a parse failure on the file row so the UI can
// show that the file is unreadable without digging through job logs.
//
// It always writes, even when the message matches the stored one, because
// the write bumps updated_at, the page URL's cache key. A second unreadable
// replacement that fails the same way still gets new page URLs. A file that
// stays unreadable is re-parsed on every scan (see fileStatChanged), so its
// updated_at moves on each scan too.
func (w *Worker) recordFileScanError(ctx context.Context, file *models.File, scanErr error, logWarn func(msg string, data logger.Data)) {
	msg := scanErrorMessage(scanErr)
	file.ScanError = &msg
	if err := w.bookService.UpdateFile(ctx, file, books.UpdateFileOptions{Columns: []string{"scan_error"}}); err != nil {
		logWarn("failed to record file scan error", logger.Data{"file_id": file.ID, "error": err.Error()})
	}
}

// clearFileScanError removes a previously recorded parse failure once the
// file has been read successfully again.
func (w *Worker) clearFileScanError(ctx context.Context, file *models.File, logWarn func(msg string, data logger.Data)) {
	if file.ScanError == nil {
		return
	}
	file.ScanError = nil
	if err := w.bookService.UpdateFile(ctx, file, books.UpdateFileOptions{Columns: []string{"scan_error"}}); err != nil {
		logWarn("failed to clear file scan error", logger.Data{"file_id": file.ID, "error": err.Error()})
	}
}

// removeFileSidecar deletes the file sidecar at filePath. ENOENT is silent;
// other errors are logged via logWarn. Used when the cached sidecar is known
// to be stale (file replaced, Reset/Refresh requested) so that fresh scan
// results aren't re-overridden by old sidecar data.
func removeFileSidecar(filePath string, logWarn func(msg string, data logger.Data)) {
	if filePath == "" {
		return
	}
	sidecarPath := sidecar.FileSidecarPath(filePath)
	if sidecarPath == "" {
		return
	}
	if err := os.Remove(sidecarPath); err != nil && !os.IsNotExist(err) {
		logWarn("failed to remove stale file sidecar", logger.Data{"path": sidecarPath, "error": err.Error()})
	}
}

// goneFromDisk reports whether nothing is left at file's path or its
// Tracks'. A File a library scan didn't find can still be on disk, as when
// its library path was removed or no parser reads it any more.
func goneFromDisk(file *models.File) bool {
	for _, path := range append([]string{file.Filepath}, models.TrackPaths(file.Tracks)...) {
		if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
			return false
		}
	}
	return true
}

// removeFileLeftovers deletes the cover and sidecar Shisho kept beside a File
// whose record a scan deleted, as deleting the File in the app does. Left
// behind, the sidecar would hand the File's metadata to the next file with
// its name. Nothing goes while the File is still on disk.
func (w *Worker) removeFileLeftovers(ctx context.Context, file *models.File, logWarn func(msg string, data logger.Data)) {
	if goneFromDisk(file) {
		w.removeFileCoverAndSidecar(ctx, file, logWarn)
	}
}

// removeFileCoverAndSidecar deletes the cover and sidecar Shisho kept beside
// file. The cover stays while another File in its folder names it. ENOENT is
// silent; other errors are logged via logWarn.
func (w *Worker) removeFileCoverAndSidecar(ctx context.Context, file *models.File, logWarn func(msg string, data logger.Data)) {
	// A cover name holding a folder isn't one Shisho gave a File's cover.
	if name := file.CoverImageFilename; name != nil && *name != "" && filepath.Base(*name) == *name {
		named, err := w.bookService.CoverNamedInFolder(ctx, filepath.Dir(file.Filepath), *name, file.ID)
		if err != nil {
			logWarn("failed to check whether another file names a deleted file's cover", logger.Data{"file_id": file.ID, "error": err.Error()})
		}
		if !named {
			coverPath := covers.FileCoverPath(file)
			if err := os.Remove(coverPath); err != nil && !os.IsNotExist(err) {
				logWarn("failed to remove cover of deleted file", logger.Data{"path": coverPath, "error": err.Error()})
			}
		}
	}
	removeFileSidecar(file.Filepath, logWarn)
}

// removeDeletedBookSidecar deletes the sidecar of a Book a scan deleted
// because its main Files, mains, are gone. It stays while any of them is
// still on disk, and while another Book names the same sidecar, as two Books
// at a library path's top level with files of one name do.
func (w *Worker) removeDeletedBookSidecar(ctx context.Context, book *models.Book, mains []*models.File, logWarn func(msg string, data logger.Data)) {
	for _, f := range mains {
		if !goneFromDisk(f) {
			return
		}
	}
	var paths []string
	info, err := os.Stat(book.Filepath)
	switch {
	case err == nil && info.IsDir():
		paths = append(paths, sidecar.BookSidecarPath(book.Filepath))
	case errors.Is(err, fs.ErrNotExist):
		// A Book with no folder named its sidecar after one of its files.
		for _, f := range mains {
			paths = append(paths, sidecar.BookSidecarPath(f.Filepath))
		}
	}
	for _, path := range paths {
		if path == "" {
			continue
		}
		named, err := w.bookService.OtherBookNamesSidecar(ctx, path, book.ID)
		if err != nil {
			logWarn("failed to check whether another book names a deleted book's sidecar", logger.Data{"book_id": book.ID, "error": err.Error()})
		}
		if named {
			continue
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			logWarn("failed to remove sidecar of deleted book", logger.Data{"path": path, "error": err.Error()})
		}
	}
}

// removeBookSidecar deletes the book sidecar for a book. Mirrors the
// anchor-resolution logic in resolveBookSidecarAnchor: prefers book.Filepath
// when it resolves to an existing directory, otherwise falls back to file
// anchors (covers root-level books whose synthetic organized book.Filepath
// never exists on disk). ENOENT is silent; other errors are logged via
// logWarn.
func removeBookSidecar(book *models.Book, logWarn func(msg string, data logger.Data)) {
	tryRemove := func(anchor string) {
		if anchor == "" {
			return
		}
		sidecarPath := sidecar.BookSidecarPath(anchor)
		if sidecarPath == "" {
			return
		}
		if err := os.Remove(sidecarPath); err != nil && !os.IsNotExist(err) {
			logWarn("failed to remove stale book sidecar", logger.Data{"path": sidecarPath, "error": err.Error()})
		}
	}
	if book == nil {
		return
	}
	if book.Filepath != "" {
		if info, err := os.Stat(book.Filepath); err == nil && info.IsDir() {
			tryRemove(book.Filepath)
			return
		}
	}
	// book.Filepath isn't a real directory — fall back to file anchors used
	// by root-level books with synthetic organized paths. Skip the redundant
	// retry on book.Filepath itself; we already established it doesn't anchor
	// a real sidecar location.
	for _, f := range book.Files {
		if f != nil {
			tryRemove(f.Filepath)
		}
	}
}

// applyFilepathFallbacks populates empty metadata fields from the filepath.
// This fills in title, authors, narrators, and series using the same logic
// that scanFileCreateNew uses when creating a book for the first time.
// Fields already present in metadata are not overwritten.
func applyFilepathFallbacks(metadata *mediafile.ParsedMetadata, filePath, bookPath, fileType string, isRootLevelFile bool) {
	if metadata == nil {
		return
	}

	setSource := func(field string) {
		if metadata.FieldDataSources == nil {
			metadata.FieldDataSources = make(map[string]string)
		}
		metadata.FieldDataSources[field] = models.DataSourceFilepath
	}

	// Title fallback
	if strings.TrimSpace(metadata.Title) == "" {
		// Pass nil metadata so deriveInitialTitle uses filepath only (we already confirmed Title is empty)
		derivedTitle := deriveInitialTitle(filePath, isRootLevelFile, nil)
		metadata.Title = derivedTitle
		setSource("title")
	}

	// Authors fallback
	if len(metadata.Authors) == 0 {
		filepathAuthors := extractAuthorsFromFilepath(bookPath, isRootLevelFile)
		for _, name := range filepathAuthors {
			metadata.Authors = append(metadata.Authors, mediafile.ParsedAuthor{Name: name})
		}
		if len(metadata.Authors) > 0 {
			setSource("authors")
		}
	}

	// Narrators fallback
	if len(metadata.Narrators) == 0 {
		filepathNarrators := extractNarratorsFromFilepath(filePath, bookPath, isRootLevelFile)
		metadata.Narrators = append(metadata.Narrators, filepathNarrators...)
		if len(metadata.Narrators) > 0 {
			setSource("narrators")
		}
	}

	// Series fallback from title (e.g., "My Series v3" → series="My Series", number=3)
	if metadata.Series == "" {
		title := metadata.Title
		if seriesName, seriesNumber, seriesNumberEnd, unit, ok := fileutils.ExtractSeriesFromTitle(title, fileType); ok {
			metadata.Series = seriesName
			metadata.SeriesNumber = seriesNumber
			metadata.SeriesNumberEnd = seriesNumberEnd
			if unit != "" && metadata.SeriesNumberUnit == nil {
				u := unit
				metadata.SeriesNumberUnit = &u
			}
			setSource("series")
		}
	}
}

// extractAuthorsFromFilepath extracts author names from a filepath using the [Author Name] pattern.
// For directory-based books, looks in the directory name.
// For root-level files, looks in the filename.
func extractAuthorsFromFilepath(bookPath string, isRootLevelFile bool) []string {
	var source string
	if isRootLevelFile {
		// For root-level files, the bookPath is the file path itself
		source = strings.TrimSuffix(filepath.Base(bookPath), filepath.Ext(bookPath))
	} else {
		// For directory-based books, the bookPath is the directory
		source = filepath.Base(bookPath)
	}

	// Find [Author Name] pattern
	if !filepathAuthorRE.MatchString(source) {
		return nil
	}

	// Use FindAllStringSubmatch to get the capture group (content inside brackets)
	matches := filepathAuthorRE.FindAllStringSubmatch(source, -1)
	if len(matches) == 0 || len(matches[0]) < 2 {
		return nil
	}

	// matches[0][1] is the first capture group (author name without brackets)
	// Split on common separators to handle multiple authors
	return fileutils.SplitNames(matches[0][1])
}

// extractNarratorsFromFilepath extracts narrator names from a filepath using the {Narrator Name} pattern.
// Checks both the directory name and the actual filename, preferring the filename.
func extractNarratorsFromFilepath(filePath, bookPath string, isRootLevelFile bool) []string {
	// First check the actual filename (without extension)
	actualFilename := strings.TrimSuffix(filepath.Base(filePath), filepath.Ext(filePath))
	if filepathNarratorRE.MatchString(actualFilename) {
		matches := filepathNarratorRE.FindAllStringSubmatch(actualFilename, -1)
		if len(matches) > 0 && len(matches[0]) > 1 {
			return fileutils.SplitNames(matches[0][1])
		}
	}

	// Fall back to directory name (only for directory-based books)
	if !isRootLevelFile {
		dirName := filepath.Base(bookPath)
		if filepathNarratorRE.MatchString(dirName) {
			matches := filepathNarratorRE.FindAllStringSubmatch(dirName, -1)
			if len(matches) > 0 && len(matches[0]) > 1 {
				return fileutils.SplitNames(matches[0][1])
			}
		}
	}

	return nil
}

// extractAndSaveCover extracts cover data from metadata and saves it to disk.
// Returns the cover filename, mime type, whether it was pre-existing, and any error.
func (w *Worker) extractAndSaveCover(
	ctx context.Context,
	filePath string,
	metadata *mediafile.ParsedMetadata,
	jobLog *joblogs.JobLogger,
) (filename string, mimeType string, wasPreExisting bool, err error) {
	log := logger.FromContext(ctx)

	logInfo := scanInfo(log, jobLog)

	coverDir := filepath.Dir(filePath)

	// Build cover base name: <filename>.cover
	coverBaseName := filepath.Base(filePath) + ".cover"

	// Check if a cover already exists alongside the file. A user may have
	// dropped a `book.epub.cover.jpg` next to an EPUB that has no embedded
	// cover; in that case we want to adopt the existing file instead of
	// leaving the record without a cover, which would otherwise only get
	// picked up on a later "Refresh all metadata".
	existingCoverPath := fileutils.CoverExistsWithBaseName(coverDir, coverBaseName)
	if existingCoverPath != "" {
		logInfo("cover already exists, using existing", logger.Data{"path": existingCoverPath})
		existingMime := fileutils.MimeTypeFromExtension(filepath.Ext(existingCoverPath))
		return filepath.Base(existingCoverPath), existingMime, true, nil
	}

	// No cover on disk — fall back to whatever the parser extracted from
	// the file itself.
	normalizedData, normalizedMime, coverExt := parsedCover(metadata)
	if normalizedData == nil {
		return "", "", false, nil
	}

	// Save cover
	coverFilename := coverBaseName + coverExt
	coverFilepath := filepath.Join(coverDir, coverFilename)
	logInfo("saving cover", logger.Data{"path": coverFilepath, "mime": normalizedMime})

	if err := fileutils.WriteFileAtomic(coverFilepath, normalizedData, 0644); err != nil {
		return "", "", false, errors.Wrap(err, "failed to write cover file")
	}

	return coverFilename, normalizedMime, false, nil
}

// parsedCover is the cover image a File gets from the cover its parser
// read, normalized, with its mime type and the extension it's saved under,
// or nil when the parser read none.
func parsedCover(metadata *mediafile.ParsedMetadata) (data []byte, mimeType, ext string) {
	if metadata == nil || len(metadata.CoverData) == 0 {
		return nil, "", ""
	}
	data, mimeType, _ = fileutils.NormalizeImage(metadata.CoverData, metadata.CoverMimeType)
	ext = ".png"
	if mimeType == metadata.CoverMimeType {
		ext = metadata.CoverExtension()
	}
	return data, mimeType, ext
}

// upgradeEnricherCover checks if an enricher provided a cover image that is
// higher resolution than the file's current cover. If so, it saves the enricher
// cover to disk and updates the file record.
//
// This is called after runMetadataEnrichers in both scan paths (new file creation
// and rescan). It only applies covers from plugin sources, respects the cover
// field setting (already enforced by filterMetadataFields), and never replaces
// covers for page-based formats (CBZ, PDF).
func (w *Worker) upgradeEnricherCover(
	ctx context.Context,
	metadata *mediafile.ParsedMetadata,
	file *models.File,
	rules scanRules,
	jobLog *joblogs.JobLogger,
) {
	log := logger.FromContext(ctx)

	logInfo := scanInfo(log, jobLog)

	logWarn := scanWarn(ctx, log, jobLog)

	// 1. Skip if no cover data in enriched metadata
	if metadata == nil || len(metadata.CoverData) == 0 {
		return
	}

	// 2. Skip if the cover source is not from a plugin
	coverSource := metadata.SourceForField("cover")
	if !strings.HasPrefix(coverSource, models.DataSourcePluginPrefix) {
		return
	}

	// 3. Skip for page-based file types — they derive covers from page content
	if models.IsPageBasedFileType(file.FileType) {
		return
	}

	// 3b. Keep a cover the user, a sidecar, or (on a rescan) a plugin chose.
	// Only a cover from the file itself is upgraded (ADR 0027).
	existingCoverSource := ""
	if file.CoverSource != nil {
		existingCoverSource = *file.CoverSource
	}
	if rules.keepsStoredCover(existingCoverSource) {
		return
	}

	// 4. The cover lives next to the file, where extractAndSaveCover wrote
	// the embedded one and where organizing looks for covers to move. Not
	// the Book's folder: a new root-level file is still at the library root
	// when this runs, even when its Book's folder already exists.
	coverDir := filepath.Dir(file.Filepath)

	coverBaseName := filepath.Base(file.Filepath) + ".cover"
	existingCoverPath := fileutils.CoverExistsWithBaseName(coverDir, coverBaseName)

	currentResolution := 0
	if existingCoverPath != "" {
		currentResolution = fileutils.ImageFileResolution(existingCoverPath)
	}

	// 5. Resolution gate — enricher cover must be strictly larger
	enricherResolution := fileutils.ImageResolution(metadata.CoverData)
	if enricherResolution == 0 {
		logWarn("enricher cover could not be decoded, skipping", logger.Data{
			"file_id": file.ID,
			"source":  coverSource,
		})
		return
	}
	if enricherResolution <= currentResolution {
		logInfo("enricher cover not larger than current cover, skipping", logger.Data{
			"file_id":             file.ID,
			"enricher_resolution": enricherResolution,
			"current_resolution":  currentResolution,
			"source":              coverSource,
		})
		return
	}

	// 6. Save enricher cover. The full decode in NormalizeImage is the real
	// validation: the header-only resolution gate above accepts a truncated
	// body whose header claims a larger image.
	normalizedData, normalizedMime, err := fileutils.NormalizeImage(metadata.CoverData, metadata.CoverMimeType)
	if err != nil {
		logWarn("enricher cover could not be decoded, skipping", logger.Data{
			"file_id": file.ID,
			"source":  coverSource,
			"error":   err.Error(),
		})
		return
	}
	coverExt := ".png"
	if normalizedMime == metadata.CoverMimeType {
		coverExt = metadata.CoverExtension()
	}

	coverFilename := coverBaseName + coverExt
	coverFilepath := filepath.Join(coverDir, coverFilename)

	// Install the replacement atomically before removing a previous cover at
	// another extension, so a failed write leaves the working cover on disk.
	if err := fileutils.WriteFileAtomic(coverFilepath, normalizedData, 0644); err != nil {
		logWarn("failed to save enricher cover", logger.Data{
			"error": err.Error(),
			"path":  coverFilepath,
		})
		return
	}

	// 7. Update file record
	file.CoverImageFilename = &coverFilename
	file.CoverMimeType = &normalizedMime
	file.CoverSource = &coverSource
	if err := w.bookService.UpdateFile(ctx, file, books.UpdateFileOptions{
		Columns: []string{"cover_image_filename", "cover_mime_type", "cover_source"},
	}); err != nil {
		logWarn("failed to update file cover after enricher upgrade", logger.Data{
			"error":   err.Error(),
			"file_id": file.ID,
		})
		return
	}
	// The row now names the replacement, so previous covers at other
	// extensions can go. Every extension is checked, not just the first one
	// CoverExistsWithBaseName found for the resolution comparison.
	books.RemoveStaleCovers(fileutils.OtherCoverExtensions(coverDir, coverBaseName, coverExt), log)

	logInfo("upgraded cover from enricher (higher resolution)", logger.Data{
		"file_id":             file.ID,
		"enricher_resolution": enricherResolution,
		"current_resolution":  currentResolution,
		"source":              coverSource,
		"path":                coverFilepath,
	})
}

// parseFileMetadata extracts metadata from a file based on its type.
// For built-in types, uses the native parsers.
// For other types, falls back to plugin file parsers if available.
func (w *Worker) parseFileMetadata(ctx context.Context, path, fileType string) (*mediafile.ParsedMetadata, error) {
	return w.parseFileMetadataNamed(ctx, path, filepath.Base(path), fileType)
}

// parseFileMetadataNamed is parseFileMetadata of a file read at path that
// is to be named name, which a CBZ's series number can come from, as when
// an Upload's held file is read for the name it would have in a Library.
func (w *Worker) parseFileMetadataNamed(ctx context.Context, path, name, fileType string) (*mediafile.ParsedMetadata, error) {
	var metadata *mediafile.ParsedMetadata
	var err error

	switch fileType {
	case models.FileTypeEPUB:
		metadata, err = epub.Parse(path)
	case models.FileTypeKePub:
		metadata, err = epub.ParseKePub(path)
	case models.FileTypeCBZ:
		metadata, err = cbz.ParseNamed(path, name)
	case models.FileTypeM4B:
		metadata, err = mp4.Parse(path)
	case models.FileTypeMP3:
		metadata, err = w.parseAudioFile(ctx, fileType, []*models.FileTrack{{Filepath: path}})
	case models.FileTypePDF:
		metadata, err = pdf.Parse(path)
	case models.FileTypeMOBI, models.FileTypeAZW3:
		metadata, err = mobi.Parse(path)
	default:
		// Check for plugin file parser
		if w.pluginManager != nil {
			rt := w.pluginManager.GetParserForType(fileType)
			if rt != nil {
				// MIME type validation if mimeTypes declared
				declaredMIMEs := rt.Manifest().Capabilities.FileParser.MIMETypes
				if len(declaredMIMEs) > 0 {
					mtype, mErr := mimetype.DetectFile(path)
					if mErr != nil {
						return nil, errors.Wrap(mErr, "failed to detect MIME type")
					}
					mimeMatch := false
					for _, allowed := range declaredMIMEs {
						if mtype.Is(allowed) {
							mimeMatch = true
							break
						}
					}
					if !mimeMatch {
						return nil, errors.Errorf("file %s: detected MIME type %s does not match parser mimeTypes %v, skipping", path, mtype.String(), declaredMIMEs)
					}
				}
				metadata, err := w.pluginManager.RunFileParser(ctx, rt, path, fileType)
				if err != nil {
					return nil, &pluginParserError{err: err}
				}
				return metadata, nil
			}
		}
		return nil, errors.Errorf("unsupported file type: %s", fileType)
	}

	if err != nil {
		return nil, errors.Wrap(err, "failed to parse file")
	}

	return metadata, nil
}

// logDRMSkip records in the job log that a DRM-protected file was left out of
// the library, naming the file and the reason.
func logDRMSkip(path string, logWarn func(string, logger.Data)) {
	logWarn("skipped DRM-protected file", logger.Data{
		"path":   path,
		"reason": "the file is DRM-protected; Shisho does not import DRM-protected files, but a plugin input converter can produce a DRM-free copy",
	})
}

// pluginParserError marks a failure inside a plugin's file parser, which is
// a plugin runtime error rather than a file the user must repair.
type pluginParserError struct{ err error }

func (e *pluginParserError) Error() string { return e.err.Error() }

func (e *pluginParserError) Unwrap() error { return e.err }

// Cause lets errors.Cause, and so scanErrorMessage, reach the plugin's error.
func (e *pluginParserError) Cause() error { return e.err }

// isUnparseableFile reports whether a parseFileMetadata error means the file
// itself cannot be parsed: a corrupt or truncated file, content that does not
// match the parser's MIME types, or a type no parser handles. A filesystem
// error (the server cannot read the file), a plugin runtime error, and a
// cancelled scan are server-side and return false.
func isUnparseableFile(err error) bool {
	var pathErr *fs.PathError
	var pluginErr *pluginParserError
	return !errors.As(err, &pathErr) &&
		!errors.As(err, &pluginErr) &&
		!errors.Is(err, context.Canceled) &&
		!errors.Is(err, context.DeadlineExceeded)
}

// runMetadataEnrichers fills parsed metadata from one enricher result. Each
// automatic enricher that handles the File Type is searched with the book
// title as query, and its highest-scoring result is its candidate, dropped
// when its score is below the plugin's confidence threshold. The winner is the
// candidate Identify would list first (mediafile.SortByConfidence): the
// highest score, ties going to the library's plugin order, and an unscored
// candidate only when no scored one passes. Only the winner's fields are used,
// and the file's own metadata fills the rest. With only set, only that plugin
// runs, and only if it runs automatically in the library.
//
// The job log names the winner before the scan's overwrite rules (ADR 0027)
// decide which of its fields are stored, so its message says what those rules
// let it change: with refresh, every field it has; otherwise empty fields and
// values from the file, but not ones a plugin or a person set.
func (w *Worker) runMetadataEnrichers(ctx context.Context, metadata *mediafile.ParsedMetadata, file *models.File, book *models.Book, libraryID int, jobLog *joblogs.JobLogger, only *pluginIdentity, refresh bool) *mediafile.ParsedMetadata {
	// An Upload adds files with only their own metadata (ADR 0040), however
	// the scan that reads them was reached.
	if w.pluginManager == nil || metadata == nil || uploadImportFrom(ctx) != nil {
		return metadata
	}

	runtimes, err := w.pluginManager.GetOrderedRuntimes(ctx, models.PluginHookMetadataEnricher, libraryID)
	if err != nil {
		return metadata
	}
	if only != nil {
		runtimes = slices.DeleteFunc(runtimes, only.excludes)
	}
	if len(runtimes) == 0 {
		return metadata
	}

	log := logger.FromContext(ctx)

	logWarn := scanWarn(ctx, log, jobLog)
	logInfo := scanInfo(log, jobLog)

	// Determine search query: use book title if available, fall back to parsed title
	query := book.Title
	if query == "" && metadata != nil {
		query = metadata.Title
	}

	// Determine author: first author name if available
	var author string
	if len(book.Authors) > 0 {
		for _, a := range book.Authors {
			if a.Person != nil {
				author = a.Person.Name
				break
			}
		}
	}

	// Collect identifiers from the file being enriched
	var identifiers []map[string]interface{}
	if file != nil && len(file.Identifiers) > 0 {
		identifiers = make([]map[string]interface{}, len(file.Identifiers))
		for i, id := range file.Identifiers {
			identifiers[i] = map[string]interface{}{
				"type":  id.Type,
				"value": id.Value,
			}
		}
	}

	// Pre-load confidence thresholds for all enricher runtimes to avoid per-file DB queries
	thresholdCache := make(map[string]*float64) // key: "scope/pluginID"
	for _, rt := range runtimes {
		key := rt.Scope() + "/" + rt.PluginID()
		plugin, err := w.pluginService.GetPlugin(ctx, rt.Scope(), rt.PluginID())
		if err == nil && plugin != nil {
			thresholdCache[key] = plugin.ConfidenceThreshold
		}
	}

	// Each plugin's best result that passes its threshold, in plugin order.
	type candidate struct {
		rt       *plugins.Runtime
		enricher *plugins.MetadataEnricherCap
		metadata mediafile.ParsedMetadata
	}
	var candidates []candidate
	belowThreshold := false

	for _, rt := range runtimes {
		// Check if enricher handles this file type
		enricherCap := rt.Manifest().Capabilities.MetadataEnricher
		if enricherCap == nil {
			continue
		}
		if !enricherCap.HandlesFileType(file.FileType) {
			continue
		}

		// Build flat search context (same shape as interactive identify)
		searchCtx := map[string]interface{}{
			"query": query,
		}
		if author != "" {
			searchCtx["author"] = author
		}
		if len(identifiers) > 0 {
			searchCtx["identifiers"] = identifiers
		}

		// Add file hints (non-modifiable context). An audiobook File gives
		// every Track's path, each readable by the enricher.
		var readablePaths []string
		if file != nil {
			var fileCtx map[string]interface{}
			fileCtx, readablePaths = plugins.EnricherFileContext(file)
			searchCtx["file"] = fileCtx
		}

		searchResp, sErr := w.pluginManager.RunMetadataSearch(ctx, rt, searchCtx, readablePaths...)
		if sErr != nil {
			logWarn("enricher search failed", plugins.LogData(rt.Scope(), rt.PluginID(), logger.Data{
				"error": sErr.Error(),
			}))
			if outcome := enrichOutcomeFrom(ctx); outcome != nil {
				outcome.Failures = append(outcome.Failures, pluginLabel(rt)+" failed: "+sErr.Error())
			}
			continue
		}
		if searchResp == nil || len(searchResp.Results) == 0 {
			continue
		}

		// Take the highest-confidence result, not the first: providers rank
		// their own results, so the exact match can come after weak ones.
		// Ties and unscored results keep the plugin's order.
		mediafile.SortByConfidence(searchResp.Results, func(r mediafile.ParsedMetadata) *float64 { return r.Confidence })
		best := searchResp.Results[0]

		// Check confidence threshold (if result provides a score)
		if best.Confidence != nil {
			key := rt.Scope() + "/" + rt.PluginID()
			threshold := w.getConfidenceThresholdFromCache(thresholdCache[key])
			if *best.Confidence < threshold {
				logInfo("enricher result below confidence threshold, skipping", plugins.LogData(rt.Scope(), rt.PluginID(), logger.Data{
					"confidence": formatConfidence(best.Confidence),
					"threshold":  fmt.Sprintf("%.0f%%", threshold*100),
					"book":       book.Title,
				}))
				belowThreshold = true
				continue
			}
		}
		candidates = append(candidates, candidate{rt: rt, enricher: enricherCap, metadata: best})
	}

	// The file parser's DataSource stands unless a result is applied.
	enrichedMeta := mediafile.ParsedMetadata{DataSource: metadata.DataSource}

	mediafile.SortByConfidence(candidates, func(c candidate) *float64 { return c.metadata.Confidence })
	if len(candidates) == 0 && belowThreshold {
		logWarn("no enricher result passed its confidence threshold; identify the book to choose one", logger.Data{
			"book": book.Title,
			"file": file.Filepath,
		})
	}
	if len(candidates) > 0 {
		winner := candidates[0]
		rt := winner.rt
		msg := "using the best enricher result; it fills empty fields and replaces values from the file, but not ones a plugin or a person set"
		if refresh {
			msg = "using the best enricher result; refreshing lets it replace values a plugin or a person set"
		}
		logInfo(msg, plugins.LogData(rt.Scope(), rt.PluginID(), logger.Data{
			"confidence": formatConfidence(winner.metadata.Confidence),
			"book":       book.Title,
			"file":       file.Filepath,
		}))

		// Get effective field settings for this library + plugin
		declaredFields := winner.enricher.Fields
		enabledFields, fErr := w.pluginService.GetEffectiveFieldSettings(ctx, libraryID, rt.Scope(), rt.PluginID(), declaredFields)
		if fErr != nil {
			logWarn("failed to get field settings", plugins.LogData(rt.Scope(), rt.PluginID(), logger.Data{
				"error": fErr.Error(),
			}))
			// Continue with default (all enabled) if settings lookup fails
			enabledFields = make(map[string]bool, len(declaredFields))
			for _, f := range declaredFields {
				enabledFields[f] = true
			}
		}

		// Filter to only declared and enabled fields, log warnings for undeclared
		filteredMetadata := filterMetadataFields(&winner.metadata, declaredFields, enabledFields, rt.Scope(), rt.PluginID(), logWarn)

		// Download cover from URL if coverData is empty and coverUrl is set
		if filteredMetadata.CoverURL != "" && len(filteredMetadata.CoverData) == 0 {
			var allowedDomains []string
			if rt.Manifest().Capabilities.HTTPAccess != nil {
				allowedDomains = rt.Manifest().Capabilities.HTTPAccess.Domains
			}
			plugins.DownloadCoverFromURL(ctx, filteredMetadata, allowedDomains, log)
		}

		enricherSource := models.PluginDataSource(rt.Scope(), rt.PluginID())
		mergeEnrichedMetadata(&enrichedMeta, filteredMetadata, enricherSource)
		enrichedMeta.DataSource = enricherSource
		if outcome := enrichOutcomeFrom(ctx); outcome != nil {
			outcome.Applied = true
			outcome.PluginScope, outcome.PluginID, outcome.PluginName = rt.Scope(), rt.PluginID(), pluginLabel(rt)
			outcome.Confidence = winner.metadata.Confidence
		}
	}

	// Merge file-parsed metadata as fallback and apply page-based cover
	// protection. See mergeFileParserFallback for the full policy.
	mergeFileParserFallback(&enrichedMeta, metadata, file.FileType)

	// Copy technical fields that enrichers don't provide
	enrichedMeta.Duration = metadata.Duration
	enrichedMeta.BitrateBps = metadata.BitrateBps
	enrichedMeta.Codec = metadata.Codec
	enrichedMeta.PageCount = metadata.PageCount
	enrichedMeta.WordCount = metadata.WordCount
	enrichedMeta.WordCountFailed = metadata.WordCountFailed

	return &enrichedMeta
}

// mergeFileParserFallback merges file-parsed metadata into target as a
// fallback for fields the winning enricher result lacks, then applies
// page-based-format cover protection.
//
// For page-based formats (CBZ, PDF), plugin-provided image data
// (coverData/coverUrl) must never replace page-derived covers, so CoverData
// and CoverMimeType are reset to the file parser's values. Enricher-supplied
// CoverPage IS honored — the merge already handles "enricher wins if set,
// file parser fills in otherwise".
//
// Source-tracking nuance: FieldDataSources["cover"] is shared between
// CoverData and CoverPage. The file-parser CoverData merge can overwrite the
// "cover" source recorded by the enricher for CoverPage, so we capture the
// pre-merge enricher state and restore it when appropriate.
func mergeFileParserFallback(target, fileParsed *mediafile.ParsedMetadata, fileType string) {
	// Capture enricher state before the file-parser merge possibly overwrites
	// FieldDataSources["cover"] via its CoverData merge.
	enricherSetCoverPage := target.CoverPage != nil
	enricherCoverSource := ""
	if target.FieldDataSources != nil {
		enricherCoverSource = target.FieldDataSources["cover"]
	}

	// Merge file-parsed metadata as fallback for fields the winner lacks.
	// This gives enrichers priority over file metadata (priority 2 > priority 3).
	mergeEnrichedMetadata(target, fileParsed, fileParsed.DataSource)

	// For page-based formats, reset image data to the file parser's values and
	// restore the "cover" source to reflect whoever provided the CoverPage we
	// kept.
	if models.IsPageBasedFileType(fileType) {
		target.CoverData = fileParsed.CoverData
		target.CoverMimeType = fileParsed.CoverMimeType
		if enricherSetCoverPage {
			target.FieldDataSources["cover"] = enricherCoverSource
		} else {
			target.FieldDataSources["cover"] = fileParsed.SourceForField("cover")
		}
	}
}

// mergeEnrichedMetadata applies fields from enrichment result to the target
// only if the target field is currently empty/zero. Tracks which source
// provided each field in target.FieldDataSources. A Scan calls it with the
// winning enricher result and then the file's own metadata.
func mergeEnrichedMetadata(target, enrichment *mediafile.ParsedMetadata, source string) {
	if target.FieldDataSources == nil {
		target.FieldDataSources = make(map[string]string)
	}
	if target.Title == "" && enrichment.Title != "" {
		target.Title = enrichment.Title
		target.FieldDataSources["title"] = source
	}
	if target.Subtitle == "" && enrichment.Subtitle != "" {
		target.Subtitle = enrichment.Subtitle
		target.FieldDataSources["subtitle"] = source
	}
	if len(target.Authors) == 0 && len(enrichment.Authors) > 0 {
		target.Authors = enrichment.Authors
		target.FieldDataSources["authors"] = source
	}
	if len(target.Narrators) == 0 && len(enrichment.Narrators) > 0 {
		target.Narrators = enrichment.Narrators
		target.FieldDataSources["narrators"] = source
	}
	if target.Series == "" && enrichment.Series != "" {
		target.Series = enrichment.Series
		target.FieldDataSources["series"] = source
	}
	if target.SeriesNumber == nil {
		// The start, end, and unit are one atomic group. Fill the complete
		// group from one source only, and discard malformed external groups.
		target.SeriesNumberEnd = nil
		target.SeriesNumberUnit = nil
		if seriesnum.ValidGroup(enrichment.SeriesNumber, enrichment.SeriesNumberEnd, enrichment.SeriesNumberUnit) {
			target.SeriesNumber = enrichment.SeriesNumber
			target.SeriesNumberEnd = enrichment.SeriesNumberEnd
			target.SeriesNumberUnit = enrichment.SeriesNumberUnit
			target.FieldDataSources["series"] = source
		}
	}
	if len(target.Genres) == 0 && len(enrichment.Genres) > 0 {
		target.Genres = enrichment.Genres
		target.FieldDataSources["genres"] = source
	}
	if len(target.Tags) == 0 && len(enrichment.Tags) > 0 {
		target.Tags = enrichment.Tags
		target.FieldDataSources["tags"] = source
	}
	if target.Description == "" && enrichment.Description != "" {
		target.Description = htmlutil.StripTags(enrichment.Description)
		target.FieldDataSources["description"] = source
	}
	if target.Publisher == "" && enrichment.Publisher != "" {
		target.Publisher = enrichment.Publisher
		target.FieldDataSources["publisher"] = source
	}
	if target.URL == "" && enrichment.URL != "" {
		target.URL = enrichment.URL
		target.FieldDataSources["url"] = source
	}
	if target.ReleaseDate == nil && enrichment.ReleaseDate != nil {
		target.ReleaseDate = enrichment.ReleaseDate
		target.FieldDataSources["releaseDate"] = source
	}
	if target.Language == nil && enrichment.Language != nil {
		target.Language = enrichment.Language
		target.FieldDataSources["language"] = source
	}
	if target.Abridged == nil && enrichment.Abridged != nil {
		target.Abridged = enrichment.Abridged
		target.FieldDataSources["abridged"] = source
	}
	// Plugins never set a Reading Direction, so this is the file parser's,
	// merged as the fallback with its own source.
	if target.ReadingDirection == nil && enrichment.ReadingDirection != nil {
		target.ReadingDirection = enrichment.ReadingDirection
		target.FieldDataSources["readingDirection"] = source
	}
	if len(target.CoverData) == 0 && len(enrichment.CoverData) > 0 {
		target.CoverData = enrichment.CoverData
		target.CoverMimeType = enrichment.CoverMimeType
		target.FieldDataSources["cover"] = source
	}
	if target.CoverPage == nil && enrichment.CoverPage != nil {
		target.CoverPage = enrichment.CoverPage
		target.FieldDataSources["cover"] = source
	}
	if len(target.Chapters) == 0 && len(enrichment.Chapters) > 0 {
		target.Chapters = enrichment.Chapters
		target.FieldDataSources["chapters"] = source
	}
	// Identifiers are multi-valued by type, so we append new types from the enricher
	// rather than using "first non-empty wins" like other fields. An earlier
	// contributor keeps a type a later one also supplies, so the winner's
	// value of a type beats the file's. Each entry records its own
	// contributor, and the field source stays with the first contributor.
	if len(enrichment.Identifiers) > 0 {
		existingTypes := make(map[string]bool, len(target.Identifiers))
		for _, id := range target.Identifiers {
			existingTypes[id.Type] = true
		}
		for _, id := range enrichment.Identifiers {
			if !existingTypes[id.Type] {
				id.Source = source
				target.Identifiers = append(target.Identifiers, id)
				if _, ok := target.FieldDataSources["identifiers"]; !ok {
					target.FieldDataSources["identifiers"] = source
				}
			}
		}
	}
}

// filterMetadataFields zeros out fields that are undeclared or disabled.
// Undeclared fields (returned but not in manifest) are zeroed with a log warning.
// Disabled fields (declared but user disabled) are zeroed silently.
// Field groupings:
//   - "series" and "seriesNumber" are one setting for the series name and complete
//     number group; a disabled declared member withholds the whole group.
//   - "cover" controls coverData, coverMimeType, and coverPage.
func filterMetadataFields(
	md *mediafile.ParsedMetadata,
	declaredFields []string,
	enabledFields map[string]bool,
	scope, pluginID string,
	logWarn func(string, logger.Data),
) *mediafile.ParsedMetadata {
	if md == nil {
		return nil
	}

	// Build a set of declared fields for fast lookup
	declared := make(map[string]bool, len(declaredFields))
	for _, f := range declaredFields {
		declared[f] = true
	}

	// A field is allowed when its group is declared and every declared
	// member is enabled. Undeclared fields with data are warned about below;
	// disabled fields are dropped silently.
	isFieldAllowed := func(field string) bool {
		return plugins.FieldGroupEnabled(field, declaredFields, enabledFields)
	}

	// Helper to check if a field has data and is undeclared (for warning)
	warnIfUndeclared := func(field string, hasData bool) {
		if hasData && !declared[field] {
			logWarn("enricher returned undeclared field", plugins.LogData(scope, pluginID, logger.Data{
				"field": field,
			}))
		}
	}

	// Create a copy to avoid mutating the original
	result := *md

	// Handle "series" grouping. The series name plus seriesNumber,
	// seriesNumberEnd, and seriesNumberUnit are one logical field group.
	seriesAllowed := isFieldAllowed("series")
	seriesDeclared := declared["series"] || declared["seriesNumber"]
	if !seriesDeclared {
		if result.Series != "" {
			logWarn("enricher returned undeclared field", plugins.LogData(scope, pluginID, logger.Data{
				"field": "series",
			}))
		}
		if result.SeriesNumber != nil {
			logWarn("enricher returned undeclared field", plugins.LogData(scope, pluginID, logger.Data{
				"field": "seriesNumber",
			}))
		}
		if result.SeriesNumberEnd != nil {
			logWarn("enricher returned undeclared field", plugins.LogData(scope, pluginID, logger.Data{
				"field": "seriesNumberEnd",
			}))
		}
		if result.SeriesNumberUnit != nil {
			logWarn("enricher returned undeclared field", plugins.LogData(scope, pluginID, logger.Data{
				"field": "seriesNumberUnit",
			}))
		}
	}
	if !seriesAllowed {
		result.Series = ""
		result.SeriesNumber = nil
		result.SeriesNumberEnd = nil
		result.SeriesNumberUnit = nil
	}

	// Handle "cover" grouping
	if !isFieldAllowed("cover") {
		warnIfUndeclared("cover", len(result.CoverData) > 0 || result.CoverMimeType != "" || result.CoverPage != nil || result.CoverURL != "")
		result.CoverData = nil
		result.CoverMimeType = ""
		result.CoverPage = nil
		result.CoverURL = ""
	}

	// Handle individual fields
	if !isFieldAllowed("title") {
		warnIfUndeclared("title", result.Title != "")
		result.Title = ""
	}
	if !isFieldAllowed("subtitle") {
		warnIfUndeclared("subtitle", result.Subtitle != "")
		result.Subtitle = ""
	}
	if !isFieldAllowed("authors") {
		warnIfUndeclared("authors", len(result.Authors) > 0)
		result.Authors = nil
	}
	if !isFieldAllowed("narrators") {
		warnIfUndeclared("narrators", len(result.Narrators) > 0)
		result.Narrators = nil
	}
	if !isFieldAllowed("genres") {
		warnIfUndeclared("genres", len(result.Genres) > 0)
		result.Genres = nil
	}
	if !isFieldAllowed("tags") {
		warnIfUndeclared("tags", len(result.Tags) > 0)
		result.Tags = nil
	}
	if !isFieldAllowed("description") {
		warnIfUndeclared("description", result.Description != "")
		result.Description = ""
	}
	if !isFieldAllowed("publisher") {
		warnIfUndeclared("publisher", result.Publisher != "")
		result.Publisher = ""
	}
	if !isFieldAllowed("url") {
		warnIfUndeclared("url", result.URL != "")
		result.URL = ""
	}
	if !isFieldAllowed("releaseDate") {
		warnIfUndeclared("releaseDate", result.ReleaseDate != nil)
		result.ReleaseDate = nil
	}
	if !isFieldAllowed("identifiers") {
		warnIfUndeclared("identifiers", len(result.Identifiers) > 0)
		result.Identifiers = nil
	}
	if !isFieldAllowed("language") {
		warnIfUndeclared("language", result.Language != nil)
		result.Language = nil
	}
	if !isFieldAllowed("abridged") {
		warnIfUndeclared("abridged", result.Abridged != nil)
		result.Abridged = nil
	}

	return &result
}

// convertSidecarChapters converts sidecar ChapterMetadata to mediafile ParsedChapter.
//
// Chapters with a negative StartPage are dropped along with their subtree by
// dropNegativeStartPageChapters, the same filter the scan applies to parsed
// metadata. Older Scans stored PDF outline items with no destination page as
// start_page -1 and wrote them to sidecars, and sidecar chapters outrank
// embedded metadata, so they would otherwise come back.
func convertSidecarChapters(chapters []sidecar.ChapterMetadata) []mediafile.ParsedChapter {
	kept, _ := dropNegativeStartPageChapters(sidecarChaptersToParsed(chapters))
	return kept
}

// sidecarChaptersToParsed converts a sidecar chapter tree field by field,
// without filtering.
func sidecarChaptersToParsed(chapters []sidecar.ChapterMetadata) []mediafile.ParsedChapter {
	var result []mediafile.ParsedChapter
	for _, ch := range chapters {
		result = append(result, mediafile.ParsedChapter{
			Title:            ch.Title,
			StartPage:        ch.StartPage,
			StartTimestampMs: ch.StartTimestampMs,
			Href:             ch.Href,
			Children:         sidecarChaptersToParsed(ch.Children),
		})
	}
	return result
}

// dropNegativeStartPageChapters returns a copy of the chapter tree without
// any chapter whose StartPage is negative. A dropped chapter takes its whole
// subtree with it, matching the PDF download. The count covers every removed
// chapter, descendants included. The input is not modified.
//
// A negative page is never valid: the UI shows it as "Page 0", downloads skip
// it, and the chapter editor rejects every save on the file until it is
// removed. The scan applies this to chapters from every source (built-in
// parsers, plugin file parsers, and sidecars) before storing them.
func dropNegativeStartPageChapters(chapters []mediafile.ParsedChapter) ([]mediafile.ParsedChapter, int) {
	var kept []mediafile.ParsedChapter
	dropped := 0
	for _, ch := range chapters {
		if ch.StartPage != nil && *ch.StartPage < 0 {
			dropped += 1 + countChapters(ch.Children)
			continue
		}
		children, childDropped := dropNegativeStartPageChapters(ch.Children)
		dropped += childDropped
		ch.Children = children
		kept = append(kept, ch)
	}
	return kept, dropped
}

// countChapters counts every chapter in a tree, descendants included.
func countChapters(chapters []mediafile.ParsedChapter) int {
	n := len(chapters)
	for _, ch := range chapters {
		n += countChapters(ch.Children)
	}
	return n
}

// Scan implements the books.Scanner interface.
// It converts books.ScanOptions to worker.ScanOptions, calls the internal scanInternal method,
// and converts the result back to books.ScanResult.
func (w *Worker) Scan(ctx context.Context, opts books.ScanOptions) (*books.ScanResult, error) {
	// Convert books.ScanOptions to internal ScanOptions
	internalOpts := ScanOptions{
		FileID:       opts.FileID,
		BookID:       opts.BookID,
		ForceRefresh: opts.ForceRefresh,
		SkipPlugins:  opts.SkipPlugins,
		Reset:        opts.Reset,
	}

	// Call internal unified Scan method (no cache for single-file rescans)
	result, err := w.scanInternal(ctx, internalOpts, nil)
	if err != nil {
		return nil, err
	}

	// Convert internal ScanResult to books.ScanResult
	return &books.ScanResult{
		File:        result.File,
		Book:        result.Book,
		FileDeleted: result.FileDeleted,
		BookDeleted: result.BookDeleted,
	}, nil
}

// recoverMissingCover checks if the file's cover image is missing from disk
// and recovers what it can without parsing the file: a cover file the
// database doesn't name yet, or the page the user picked. This also handles
// the case where a file never had a cover extracted (e.g., a promoted
// supplement). It reports whether the cover is still missing and must come
// from the parser, which saveParsedCover does with the parse the scan makes
// anyway.
func (w *Worker) recoverMissingCover(ctx context.Context, file *models.File, jobLog *joblogs.JobLogger) (needsParse bool, err error) {
	log := logger.FromContext(ctx).Data(logger.Data{"file_id": file.ID, "filepath": file.Filepath})

	logInfo := scanInfo(log, jobLog)

	// Determine cover directory. For both root-level and directory-backed
	// books, the cover lives in the same directory as the file, so
	// filepath.Dir(file.Filepath) is always correct — no stat needed.
	coverDir := filepath.Dir(file.Filepath)

	// Check if cover file exists on disk
	filename := filepath.Base(file.Filepath)
	coverBaseName := filename + ".cover"
	existingCoverPath := fileutils.CoverExistsWithBaseName(coverDir, coverBaseName)

	if existingCoverPath != "" {
		// Cover exists on disk - check if database needs updating
		if file.CoverImageFilename == nil || *file.CoverImageFilename == "" {
			// Database doesn't have the cover info, update it
			coverFilename := filepath.Base(existingCoverPath)
			coverMimeType := fileutils.MimeTypeFromExtension(filepath.Ext(existingCoverPath))
			coverSource := models.DataSourceExistingCover
			file.CoverImageFilename = &coverFilename
			file.CoverMimeType = &coverMimeType
			file.CoverSource = &coverSource
			if err := w.bookService.UpdateFile(ctx, file, books.UpdateFileOptions{
				Columns: []string{"cover_image_filename", "cover_mime_type", "cover_source"},
			}); err != nil {
				return false, errors.WithStack(err)
			}
			logInfo("updated database with existing cover", logger.Data{"cover_path": existingCoverPath})
		}
		return false, nil
	}

	logWarn := scanWarn(ctx, log, jobLog)

	// Cover doesn't exist on disk - check if we need to extract one
	// This handles both: 1) missing cover that was previously extracted, and
	// 2) file that never had a cover (e.g., promoted supplement)
	if file.CoverMimeType != nil {
		logInfo("cover file missing, re-extracting", nil)
	} else {
		logInfo("no cover exists, extracting", nil)
	}

	// Page-based formats (CBZ, PDF) may have a user-selected cover page in
	// file.CoverPage (set via the page picker UI). Re-extract from that
	// specific page so recovery preserves the user's choice instead of
	// silently resetting to page 0. If the page extraction fails we bail
	// out rather than falling through to the generic parser — otherwise
	// we'd write a page-0 cover to disk while file.CoverPage still points
	// at the user's selection, leaving the two out of sync.
	if models.IsPageBasedFileType(file.FileType) && file.CoverPage != nil {
		pageNum := *file.CoverPage
		var coverFilename, coverMimeType string
		var staleCovers []string
		var err error
		switch file.FileType {
		case models.FileTypeCBZ:
			coverFilename, coverMimeType, staleCovers, err = extractCBZPageCover(file.Filepath, coverDir, coverBaseName, pageNum)
		case models.FileTypePDF:
			coverFilename, coverMimeType, staleCovers, err = extractPDFPageCover(file.Filepath, coverDir, coverBaseName, pageNum)
		}
		if err != nil {
			logWarn("failed to extract cover from selected page", logger.Data{"page": pageNum, "error": err.Error()})
			return false, nil
		}
		if coverFilename == "" {
			return false, nil
		}
		logInfo("recovered cover from selected page", logger.Data{"page": pageNum})
		file.CoverImageFilename = &coverFilename
		file.CoverMimeType = &coverMimeType
		// Leave CoverSource alone — the user's selection still stands.
		if err := w.bookService.UpdateFile(ctx, file, books.UpdateFileOptions{
			Columns: []string{"cover_image_filename", "cover_mime_type"},
		}); err != nil {
			return false, errors.WithStack(err)
		}
		books.RemoveStaleCovers(staleCovers, log)
		return false, nil
	}

	return true, nil
}

// saveParsedCover saves the cover in metadata, what the file's parser
// returned, as the file's missing cover. When metadata is nil, the file is
// parsed here.
func (w *Worker) saveParsedCover(ctx context.Context, file *models.File, metadata *mediafile.ParsedMetadata, jobLog *joblogs.JobLogger) error {
	log := logger.FromContext(ctx).Data(logger.Data{"file_id": file.ID, "filepath": file.Filepath})
	logInfo := scanInfo(log, jobLog)
	coverDir := filepath.Dir(file.Filepath)
	coverBaseName := filepath.Base(file.Filepath) + ".cover"

	// Parse through parseFileMetadata so plugin-registered file parsers are
	// also consulted. Unsupported file types return an error we treat as
	// "nothing to recover".
	if metadata == nil {
		var parseErr error
		metadata, parseErr = w.parseFileMetadata(ctx, file.Filepath, file.FileType)
		if parseErr != nil {
			logInfo("cannot parse file for cover recovery", logger.Data{"error": parseErr.Error()})
			return nil
		}
	}

	if metadata == nil || len(metadata.CoverData) == 0 {
		logInfo("no cover data in media file", nil)
		return nil
	}

	// Normalize the cover image
	normalizedData, normalizedMime, _ := fileutils.NormalizeImage(metadata.CoverData, metadata.CoverMimeType)
	coverExt := ".png"
	if normalizedMime == metadata.CoverMimeType {
		coverExt = metadata.CoverExtension()
	}

	// Save the cover
	coverFilepath := filepath.Join(coverDir, coverBaseName+coverExt)
	if err := fileutils.WriteFileAtomic(coverFilepath, normalizedData, 0644); err != nil {
		return errors.WithStack(err)
	}

	logInfo("extracted cover", logger.Data{"cover_path": coverFilepath})

	// Update file's cover info in database
	coverFilename := filepath.Base(coverFilepath)
	coverSource := metadata.SourceForField("cover")
	file.CoverImageFilename = &coverFilename
	file.CoverMimeType = &normalizedMime
	file.CoverSource = &coverSource
	if err := w.bookService.UpdateFile(ctx, file, books.UpdateFileOptions{
		Columns: []string{"cover_image_filename", "cover_mime_type", "cover_source"},
	}); err != nil {
		return errors.WithStack(err)
	}

	return nil
}

// applyPageCover renders `page` from the page-based file, writes it as the
// cover image next to the file, and persists the cover_page /
// cover_image_filename / cover_mime_type / cover_source update to the DB.
// Returns (extractErr, updateErr). Callers typically treat extract errors as
// non-fatal warnings and surface update errors.
func (w *Worker) applyPageCover(ctx context.Context, file *models.File, page int, source string) (extractErr, updateErr error) {
	coverDir := filepath.Dir(file.Filepath)
	coverBaseName := filepath.Base(file.Filepath) + ".cover"

	var coverFilename, coverMimeType string
	var staleCovers []string
	switch file.FileType {
	case models.FileTypePDF:
		coverFilename, coverMimeType, staleCovers, extractErr = extractPDFPageCover(file.Filepath, coverDir, coverBaseName, page)
	case models.FileTypeCBZ:
		coverFilename, coverMimeType, staleCovers, extractErr = extractCBZPageCover(file.Filepath, coverDir, coverBaseName, page)
	default:
		extractErr = errors.Errorf("unsupported page-based file type for cover extraction: %s", file.FileType)
	}
	if extractErr != nil {
		return extractErr, nil
	}

	file.CoverPage = &page
	file.CoverImageFilename = &coverFilename
	file.CoverMimeType = &coverMimeType
	file.CoverSource = &source

	updateErr = w.bookService.UpdateFile(ctx, file, books.UpdateFileOptions{
		Columns: []string{"cover_page", "cover_image_filename", "cover_mime_type", "cover_source"},
	})
	if updateErr != nil {
		return nil, updateErr
	}
	// The row now names the replacement, so the previous covers can go.
	books.RemoveStaleCovers(staleCovers, logger.FromContext(ctx))
	return nil, nil
}

// extractCBZPageCover extracts a specific page from a CBZ file and saves it as the cover.
// Returns the cover filename (relative to coverDir), mime type, the previous
// covers at other extensions (for the caller to remove after its database
// write), and any error. pageNum is 0-indexed.
func extractCBZPageCover(cbzPath string, coverDir string, coverBaseName string, pageNum int) (string, string, []string, error) {
	f, err := os.Open(cbzPath)
	if err != nil {
		return "", "", nil, errors.WithStack(err)
	}
	defer f.Close()

	stats, err := f.Stat()
	if err != nil {
		return "", "", nil, errors.WithStack(err)
	}

	zipReader, err := zip.NewReader(f, stats.Size())
	if err != nil {
		return "", "", nil, errors.WithStack(err)
	}

	imageFiles := cbz.PageImages(zipReader)

	if pageNum < 0 || pageNum >= len(imageFiles) {
		return "", "", nil, errors.Errorf("page %d out of range (0-%d)", pageNum, len(imageFiles)-1)
	}

	targetFile := imageFiles[pageNum]

	// Determine extension and mime type
	ext := strings.ToLower(filepath.Ext(targetFile.Name))
	mimeType := ""
	switch ext {
	case ".jpg", ".jpeg":
		mimeType = "image/jpeg"
	case ".png":
		mimeType = "image/png"
	case ".gif":
		mimeType = "image/gif"
	case ".webp":
		mimeType = "image/webp"
	}

	// Extract the page
	coverFilePath := filepath.Join(coverDir, coverBaseName+ext)

	r, err := targetFile.Open()
	if err != nil {
		return "", "", nil, errors.WithStack(err)
	}
	defer r.Close()

	// Read the image data
	data, err := io.ReadAll(r)
	if err != nil {
		return "", "", nil, errors.WithStack(err)
	}

	// Normalize the image
	normalizedData, normalizedMime, _ := fileutils.NormalizeImage(data, mimeType)
	if normalizedMime != mimeType {
		// Extension changed due to normalization
		ext = ".png"
		if normalizedMime == "image/jpeg" {
			ext = ".jpg"
		}
		coverFilePath = filepath.Join(coverDir, coverBaseName+ext)
		mimeType = normalizedMime
	}

	// Install the replacement atomically. Previous covers at other
	// extensions are reported, not removed, so the caller can delete them
	// after its database write succeeds.
	if err := fileutils.WriteFileAtomic(coverFilePath, normalizedData, 0644); err != nil {
		return "", "", nil, errors.WithStack(err)
	}

	return coverBaseName + ext, mimeType, fileutils.OtherCoverExtensions(coverDir, coverBaseName, ext), nil
}

// extractPDFPageCover renders a specific page from a PDF file via pdfium and
// saves it as the cover image. Returns the cover filename (relative to
// coverDir), mime type, the previous covers at other extensions (for the
// caller to remove after its database write), and any error. pageNum is
// 0-indexed.
func extractPDFPageCover(pdfPath string, coverDir string, coverBaseName string, pageNum int) (string, string, []string, error) {
	data, mimeType, err := pdf.RenderPageJPEG(pdfPath, pageNum, 150, 85)
	if err != nil {
		return "", "", nil, errors.Wrap(err, "failed to render pdf page")
	}

	// Install the replacement atomically. Previous covers at other
	// extensions are reported, not removed, so the caller can delete them
	// after its database write succeeds.
	coverFilename := coverBaseName + ".jpg"
	coverFilePath := filepath.Join(coverDir, coverFilename)
	if err := fileutils.WriteFileAtomic(coverFilePath, data, 0644); err != nil {
		return "", "", nil, errors.WithStack(err)
	}

	return coverFilename, mimeType, fileutils.OtherCoverExtensions(coverDir, coverBaseName, ".jpg"), nil
}

// resetBookState wipes book-level scanned metadata and all associated
// authors, series, genres, and tags. Identity fields (ID, filepath,
// library_id) are preserved. Title and SortTitle values
// are preserved (NOT NULL) but their source fields are reset to
// DataSourceFilepath so scanFileCore can set the correct source from
// the re-scanned metadata.
func (w *Worker) resetBookState(ctx context.Context, book *models.Book) error {
	// --- Book-level columns ---
	book.Subtitle = nil
	book.SubtitleSource = nil
	book.Description = nil
	book.DescriptionSource = nil
	book.SeriesSource = nil
	book.GenreSource = nil
	book.TagSource = nil

	// Reset NOT NULL source fields to filepath (lowest priority) so that
	// scanFileCore can correct them. Without this, a stale high-priority
	// source (e.g., "plugin:foo") would prevent future scans from updating.
	book.TitleSource = models.DataSourceFilepath
	book.SortTitleSource = models.DataSourceFilepath
	book.AuthorSource = models.DataSourceFilepath

	bookColumns := []string{
		"subtitle", "subtitle_source",
		"description", "description_source",
		"series_source", "genre_source", "tag_source",
		"title_source", "sort_title_source", "author_source",
	}
	if err := w.bookService.UpdateBook(ctx, book, books.UpdateBookOptions{Columns: bookColumns}); err != nil {
		return errors.Wrap(err, "failed to clear book metadata")
	}

	// --- Book-level relations ---
	if err := w.bookService.DeleteAuthors(ctx, book.ID); err != nil {
		return errors.Wrap(err, "failed to delete book authors")
	}
	if err := w.bookService.DeleteBookSeries(ctx, book.ID); err != nil {
		return errors.Wrap(err, "failed to delete book series")
	}
	if err := w.bookService.DeleteBookGenres(ctx, book.ID); err != nil {
		return errors.Wrap(err, "failed to delete book genres")
	}
	if err := w.bookService.DeleteBookTags(ctx, book.ID); err != nil {
		return errors.Wrap(err, "failed to delete book tags")
	}

	return nil
}

// resetBookFileState wipes all scanned metadata from a book and its file,
// preparing them for a fresh scan. It preserves identity fields (IDs, filepath,
// file_type, file_role, library_id, book_id, filesize, duration,
// bitrate, codec, page_count).
//
// When skipBookWipe is true, only file-level state is reset. This is used by
// scanBook which handles the book-level wipe once for all files rather than
// per-file.
func (w *Worker) resetBookFileState(ctx context.Context, book *models.Book, file *models.File, skipBookWipe bool) error {
	log := logger.FromContext(ctx)
	logWarn := scanWarn(ctx, log, nil)
	if !skipBookWipe {
		if err := w.resetBookState(ctx, book); err != nil {
			return errors.Wrap(err, "failed to reset book state")
		}
		removeBookSidecar(book, logWarn)
	}

	// --- File-level columns ---
	file.Name = nil
	file.NameSource = nil
	file.URL = nil
	file.URLSource = nil
	file.ReleaseDate = nil
	file.ReleaseDateSource = nil
	file.PublisherID = nil
	file.PublisherSource = nil
	file.Language = nil
	file.LanguageSource = nil
	file.Abridged = nil
	file.AbridgedSource = nil
	file.ReadingDirection = nil
	file.ReadingDirectionSource = nil
	file.ChapterSource = nil
	file.NarratorSource = nil
	file.IdentifierSource = nil

	fileColumns := []string{
		"name", "name_source",
		"url", "url_source",
		"release_date", "release_date_source",
		"publisher_id", "publisher_source",
		"language", "language_source",
		"abridged", "abridged_source",
		"reading_direction", "reading_direction_source",
		"chapter_source",
		"narrator_source", "identifier_source",
	}

	// Delete cover from disk before clearing cover columns
	if file.CoverImageFilename != nil && *file.CoverImageFilename != "" {
		coverPath := covers.FileCoverPath(file)
		_ = os.Remove(coverPath)
	}

	file.CoverImageFilename = nil
	file.CoverMimeType = nil
	file.CoverSource = nil
	file.CoverPage = nil
	fileColumns = append(fileColumns,
		"cover_image_filename", "cover_mime_type", "cover_source", "cover_page",
	)

	if err := w.bookService.UpdateFile(ctx, file, books.UpdateFileOptions{Columns: fileColumns}); err != nil {
		return errors.Wrap(err, "failed to clear file metadata")
	}

	// --- File-level relations ---
	if _, err := w.bookService.DeleteNarratorsForFile(ctx, file.ID); err != nil {
		return errors.Wrap(err, "failed to delete file narrators")
	}
	if _, err := w.bookService.DeleteIdentifiersForFile(ctx, file.ID); err != nil {
		return errors.Wrap(err, "failed to delete file identifiers")
	}
	if err := w.chapterService.DeleteChaptersForFile(ctx, file.ID); err != nil {
		return errors.Wrap(err, "failed to delete file chapters")
	}

	// Remove the file sidecar so previously-written values (chapters,
	// narrators, identifiers, etc.) don't get re-applied as higher-priority
	// "sidecar" data on the next scan. The sidecar is rewritten at the end of
	// the scan with the freshly-derived state.
	removeFileSidecar(file.Filepath, logWarn)

	return nil
}

// formatConfidence renders a search result's score for the job log.
func formatConfidence(confidence *float64) string {
	if confidence == nil {
		return "unscored"
	}
	return fmt.Sprintf("%.0f%%", *confidence*100)
}

// getConfidenceThresholdFromCache returns the effective confidence threshold
// using a pre-loaded plugin threshold value, falling back to global config or default.
func (w *Worker) getConfidenceThresholdFromCache(pluginThreshold *float64) float64 {
	serverDefault := 0.85
	if w.config != nil {
		serverDefault = w.config.EnrichmentConfidenceThreshold
	}
	return plugins.EffectiveConfidenceThreshold(pluginThreshold, serverDefault)
}

// bookRelationsSnapshot captures the entity IDs already attached to a book
// before a scan/apply mutates them, so indexBookRelations can skip churn for
// entities whose attachment to this book did not change. Series are not
// tracked: the book and its series are reindexed through ReindexAffected.
type bookRelationsSnapshot struct {
	authorPersonIDs   map[int]struct{}
	narratorPersonIDs map[int]struct{}
	genreIDs          map[int]struct{}
	tagIDs            map[int]struct{}
}

// snapshotBookRelations captures which persons (as authors and
// narrators), genres, and tags are attached to book + file BEFORE any
// pending mutation. Pass the result to indexBookRelations after the
// mutation completes so it can compute the symmetric difference and skip
// re-indexing entities whose attachment didn't change.
//
// Caller must pass models loaded with Authors.Person, BookGenres.Genre,
// BookTags.Tag, and (for file) Narrators.Person, which is the shape
// returned by books.Service.RetrieveBook.
func snapshotBookRelations(book *models.Book, file *models.File) bookRelationsSnapshot {
	snap := bookRelationsSnapshot{
		authorPersonIDs:   map[int]struct{}{},
		narratorPersonIDs: map[int]struct{}{},
		genreIDs:          map[int]struct{}{},
		tagIDs:            map[int]struct{}{},
	}
	if book == nil {
		return snap
	}
	for _, a := range book.Authors {
		if a.Person != nil {
			snap.authorPersonIDs[a.Person.ID] = struct{}{}
		}
	}
	for _, bg := range book.BookGenres {
		if bg.Genre != nil {
			snap.genreIDs[bg.Genre.ID] = struct{}{}
		}
	}
	for _, bt := range book.BookTags {
		if bt.Tag != nil {
			snap.tagIDs[bt.Tag.ID] = struct{}{}
		}
	}
	if file != nil {
		for _, n := range file.Narrators {
			if n.Person != nil {
				snap.narratorPersonIDs[n.Person.ID] = struct{}{}
			}
		}
	}
	return snap
}

// indexBookRelations writes the FTS rows of the people, genres, and tags
// newly attached to book during the surrounding scan/apply, given the
// pre-mutation snapshot, and of each file's publisher. It is required by any
// flow that may create or re-attach those entities outside of a full
// ProcessScanJob (which rebuilds all FTS tables at the end). Without it, a
// row exists in the primary table but the corresponding *_fts table has no
// entry, so the entity is invisible to the FTS-backed list/search endpoints
// that drive the dropdowns in the UI. Those tables have no aggregate
// columns, so unchanged or detached entities skip the DELETE+INSERT churn.
//
// The book and its series are not handled here. Callers reindex them through
// search.Service.ReindexAffected, whose expansion covers series the book
// joined, left, or stayed in.
//
// Caller must pass book loaded with Authors.Person, BookGenres.Genre,
// BookTags.Tag, Files.Narrators.Person, and Files.Publisher, which is the
// shape returned by books.Service.RetrieveBook. nil maps in oldRels are safe:
// Go map reads on a nil map return the zero value, so an empty
// bookRelationsSnapshot{} is treated as "nothing was previously attached"
// and every loaded relation looks newly-attached.
func (w *Worker) indexBookRelations(ctx context.Context, book *models.Book, oldRels bookRelationsSnapshot, logWarn func(msg string, data logger.Data)) {
	if w.searchService == nil || book == nil {
		return
	}

	// Persons (authors + narrators): re-index only newly-attached.
	// seenPersons spans both relations because a person may appear in both
	// on a single book and only needs one IndexPerson call.
	seenPersons := map[int]bool{}
	for _, a := range book.Authors {
		if a.Person == nil || seenPersons[a.Person.ID] {
			continue
		}
		seenPersons[a.Person.ID] = true
		if _, wasAuthor := oldRels.authorPersonIDs[a.Person.ID]; wasAuthor {
			continue
		}
		if err := w.searchService.IndexPerson(ctx, a.Person); err != nil {
			logWarn("failed to update search index for author", logger.Data{"person_id": a.Person.ID, "error": err.Error()})
		}
	}
	for _, f := range book.Files {
		for _, n := range f.Narrators {
			if n.Person == nil || seenPersons[n.Person.ID] {
				continue
			}
			seenPersons[n.Person.ID] = true
			if _, wasNarrator := oldRels.narratorPersonIDs[n.Person.ID]; wasNarrator {
				continue
			}
			if err := w.searchService.IndexPerson(ctx, n.Person); err != nil {
				logWarn("failed to update search index for narrator", logger.Data{"person_id": n.Person.ID, "error": err.Error()})
			}
		}
	}

	// Genres / tags: re-index only newly-attached.
	seenGenres := map[int]bool{}
	for _, bg := range book.BookGenres {
		if bg.Genre == nil || seenGenres[bg.Genre.ID] {
			continue
		}
		seenGenres[bg.Genre.ID] = true
		if _, alreadyAttached := oldRels.genreIDs[bg.Genre.ID]; alreadyAttached {
			continue
		}
		if err := w.searchService.IndexGenre(ctx, bg.Genre); err != nil {
			logWarn("failed to update search index for genre", logger.Data{"genre_id": bg.Genre.ID, "error": err.Error()})
		}
	}
	seenTags := map[int]bool{}
	for _, bt := range book.BookTags {
		if bt.Tag == nil || seenTags[bt.Tag.ID] {
			continue
		}
		seenTags[bt.Tag.ID] = true
		if _, alreadyAttached := oldRels.tagIDs[bt.Tag.ID]; alreadyAttached {
			continue
		}
		if err := w.searchService.IndexTag(ctx, bt.Tag); err != nil {
			logWarn("failed to update search index for tag", logger.Data{"tag_id": bt.Tag.ID, "error": err.Error()})
		}
	}

	// Publishers: file-level, re-index each file's publisher.
	seenPublishers := map[int]bool{}
	for _, f := range book.Files {
		if f.Publisher != nil && !seenPublishers[f.Publisher.ID] {
			seenPublishers[f.Publisher.ID] = true
			if err := w.searchService.IndexPublisher(ctx, f.Publisher); err != nil {
				logWarn("failed to update search index for publisher", logger.Data{"publisher_id": f.Publisher.ID, "error": err.Error()})
			}
		}
	}
}

// canonicalAttachedSeriesName returns the current name of an attached Series
// when name is that Series' name or one of its Aliases (case-insensitive), and
// name unchanged otherwise. A user who renames a Series and keeps the old name
// as an Alias must not see every scan move the book to a duplicate Series.
func (w *Worker) canonicalAttachedSeriesName(ctx context.Context, name string, book *models.Book) string {
	if len(book.BookSeries) == 0 {
		return name
	}
	for _, bs := range book.BookSeries {
		if bs.Series != nil && strings.EqualFold(bs.Series.Name, name) {
			return bs.Series.Name
		}
	}
	seriesID, err := aliases.FindResourceIDByAlias(ctx, w.db, aliases.SeriesConfig, name, book.LibraryID)
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			logger.FromContext(ctx).Warn("failed to look up series alias", logger.Data{"name": name, "error": err.Error()})
		}
		return name
	}
	for _, bs := range book.BookSeries {
		if bs.Series != nil && bs.Series.ID == seriesID {
			return bs.Series.Name
		}
	}
	return name
}

// bookHasMainCBZ mirrors the organizer's folder-naming rule: CBZ naming applies
// whenever any main file is a CBZ, including the file being scanned when the
// book's files are not loaded.
func bookHasMainCBZ(book *models.Book, file *models.File) bool {
	if file != nil && file.FileRole == models.FileRoleMain && file.FileType == models.FileTypeCBZ {
		return true
	}
	for _, f := range book.Files {
		if f.FileRole == models.FileRoleMain && f.FileType == models.FileTypeCBZ {
			return true
		}
	}
	return false
}

// fileOrganizeOptions is how organizing names a File of book: its title
// and, for an audiobook, its narrators. Author names are left out, since
// the File is inside its Book's folder, which already has them (e.g.
// "[Author] Book Title/").
func (w *Worker) fileOrganizeOptions(ctx context.Context, file *models.File, book *models.Book) fileutils.OrganizedNameOptions {
	narratorNames := make([]string, 0)
	if models.IsAudiobookFileType(file.FileType) {
		for _, n := range file.Narrators {
			if n.Person != nil {
				narratorNames = append(narratorNames, n.Person.Name)
			}
		}
	}
	return fileutils.OrganizedNameOptions{
		NarratorNames: narratorNames,
		Title:         file.ResolveTitle(book.Title),
		FileType:      file.FileType,
		Claimed:       w.bookService.FilepathClaimedByOtherFile(ctx, file.LibraryID, file.ID),
	}
}
