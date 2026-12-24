package worker

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/fingerprint"
	"github.com/shishobooks/shisho/pkg/joblogs"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/sidecar"
)

// orphanEntry holds a candidate-orphan file ID with its stored sha256 hash.
type orphanEntry struct {
	fileID int
	hash   string
}

// reconcileMoves detects files that were moved/renamed while the server was
// offline by matching candidate-orphan DB rows against unknown-new on-disk
// paths using file size as a cheap first filter followed by sha256 comparison.
//
// The function mutates three data structures in-place:
//   - orphan DB rows whose paths are matched get their filepath updated to the
//     new on-disk path
//   - matched file IDs are stored in the cache via SetMovedOrphanIDs so that
//     orphan cleanup skips them
//   - matched new paths are registered in the cache via AddKnownFile so the
//     subsequent parallel processing loop treats them as already-known and
//     doesn't create a duplicate file row
//
// Preconditions:
//   - existingFiles contains all main-file rows loaded before the walk
//   - filesToScan contains all paths discovered by the walk (includes both
//     already-known paths and unknown-new paths)
//   - cache.knownFiles is already populated from LoadKnownFiles
//
// It returns ctx's error, having stopped part way, once ctx is done.
func (w *Worker) reconcileMoves(
	ctx context.Context,
	existingFiles []*models.File,
	filesToScan []string,
	cache *ScanCache,
	jobLog *joblogs.JobLogger,
) error {
	// Reconciliation requires the fingerprint service. If it's not wired up
	// (e.g. in certain test contexts), skip silently.
	if w.fingerprintService == nil {
		return nil
	}

	// Build a set of scanned paths for quick membership testing.
	scannedSet := make(map[string]struct{}, len(filesToScan))
	for _, p := range filesToScan {
		scannedSet[p] = struct{}{}
	}

	// Identify candidate orphans (DB files whose paths were not found on disk).
	// Only main files are considered. A moved supplement is deleted by orphan
	// cleanup at its old path and rediscovered at its new one.
	type sizeKey = int64
	// orphanIndex maps filesize_bytes → list of orphanEntry for orphans that
	// have a stored sha256 fingerprint. Orphans without a fingerprint are
	// excluded from reconciliation (we can't match them safely).
	orphanIndex := make(map[sizeKey][]orphanEntry)

	for _, file := range existingFiles {
		if err := ctx.Err(); err != nil {
			return errors.WithStack(err)
		}
		if file.FileRole != models.FileRoleMain {
			continue
		}
		if len(file.Tracks) > 1 {
			// A File of several Tracks is matched by the regroup of its
			// Book directory, Track by Track, not by one file's hash.
			continue
		}
		if _, seen := scannedSet[file.Filepath]; seen {
			continue // file still exists at its known path — not an orphan
		}
		if file.FilesizeBytes == 0 {
			continue // empty file; every empty file shares a size and sha256, so a match would be ambiguous
		}

		// Look up stored sha256 fingerprint for this orphan.
		fps, err := w.fingerprintService.ListForFile(ctx, file.ID, models.FingerprintAlgorithmSHA256)
		if err != nil {
			// Non-fatal: log and skip — this orphan will follow the normal deletion path.
			jobLog.Warn("reconcile: failed to list fingerprints for orphan", logger.Data{
				"file_id": file.ID,
				"error":   err.Error(),
			})
			continue
		}
		if len(fps) == 0 {
			// No fingerprint — can't reconcile this orphan.
			continue
		}

		// UNIQUE(file_id, algorithm) guarantees at most one row per
		// (file_id, sha256), so fps[0] is the only match. If a future
		// caller ever passes a different algorithm via this service, it
		// will still be a single row for that algorithm.
		orphanIndex[file.FilesizeBytes] = append(orphanIndex[file.FilesizeBytes], orphanEntry{
			fileID: file.ID,
			hash:   fps[0].Value,
		})
	}

	if len(orphanIndex) == 0 {
		// No fingerprinted orphans — nothing to reconcile.
		return nil
	}

	// Build a reverse map: fileID → *models.File for quick mutation.
	fileByID := make(map[int]*models.File, len(existingFiles))
	for _, f := range existingFiles {
		fileByID[f.ID] = f
	}

	// Walk unknown-new paths: paths on disk that are NOT in the known-files cache.
	movedOrphanIDs := make(map[int]struct{})
	movedBookIDs := make(map[int]struct{})

	for _, newPath := range filesToScan {
		if err := ctx.Err(); err != nil {
			return errors.WithStack(err)
		}
		if cache.GetKnownFile(newPath) != nil {
			continue // already known — not an unknown-new file
		}
		if w.beforeReconcilePath != nil {
			w.beforeReconcilePath(newPath)
		}

		// Size-based pruning: stat the file to get its size.
		info, err := os.Stat(newPath)
		if err != nil {
			continue // can't stat — skip
		}
		newSize := info.Size()

		candidates, ok := orphanIndex[newSize]
		if !ok {
			continue // no orphan with matching size
		}

		// Compute sha256 for the new file (only done when sizes match).
		newHash, err := fingerprint.ComputeSHA256(ctx, newPath)
		if ctxErr := ctx.Err(); ctxErr != nil {
			return errors.WithStack(ctxErr)
		}
		if err != nil {
			jobLog.Warn("reconcile: failed to compute sha256 for candidate new file", logger.Data{
				"path":  newPath,
				"error": err.Error(),
			})
			continue
		}

		// Find the first orphan whose hash matches.
		matchIdx := -1
		for i, candidate := range candidates {
			if candidate.hash == newHash {
				matchIdx = i
				break
			}
		}
		if matchIdx < 0 {
			continue // hash mismatch — different content
		}

		matchedEntry := candidates[matchIdx]
		orphanFile := fileByID[matchedEntry.fileID]
		if orphanFile == nil {
			continue // shouldn't happen, but be defensive
		}

		// Match found: record the orphan at the new path, with its Track.
		oldPath := orphanFile.Filepath
		if err := w.bookService.RecordFileMove(ctx, orphanFile, newPath); err != nil {
			jobLog.Warn("reconcile: failed to update filepath for moved orphan", logger.Data{
				"file_id":  orphanFile.ID,
				"old_path": oldPath,
				"new_path": newPath,
				"error":    err.Error(),
			})
			continue
		}

		// Bring the book row along with the file so cover serving,
		// supplement detection, and organize all resolve against the
		// new directory. No-op for multi-file books where this single
		// file's move doesn't reflect the whole book's new location.
		if err := w.syncBookFilepathAfterMove(ctx, orphanFile, oldPath, newPath, cache); err != nil {
			jobLog.Warn("reconcile: failed to sync book filepath after move", logger.Data{
				"file_id":  orphanFile.ID,
				"old_path": oldPath,
				"new_path": newPath,
				"error":    err.Error(),
			})
		}

		jobLog.Info("reconcile: detected file move", logger.Data{
			"file_id":  orphanFile.ID,
			"old_path": oldPath,
			"new_path": newPath,
		})

		// Record as moved orphan so cleanup skips it, and record the book
		// so the scan's post-processing can re-organize it into the
		// structured layout (if organize_file_structure is enabled).
		movedOrphanIDs[orphanFile.ID] = struct{}{}
		if orphanFile.BookID != 0 {
			movedBookIDs[orphanFile.BookID] = struct{}{}
		}

		// Register new path in the cache so the parallel processing loop sees
		// the file as already-known and doesn't create a duplicate row.
		cache.AddKnownFile(orphanFile)

		// Remove the matched entry from orphanIndex so it can't match again
		// if another file on disk has the same size+hash (duplicate content).
		orphanIndex[newSize] = slices.Delete(candidates, matchIdx, matchIdx+1)
	}

	if len(movedOrphanIDs) > 0 {
		cache.SetMovedOrphanIDs(movedOrphanIDs)
		cache.SetMovedBookIDs(movedBookIDs)
		jobLog.Info("reconcile: move reconciliation complete", logger.Data{
			"moved_files": len(movedOrphanIDs),
			"moved_books": len(movedBookIDs),
		})
	}

	return nil
}

// syncBookFilepathAfterMove updates a book's Filepath to match a moved file's
// new location so that cover serving, supplement detection, and file
// organization keep resolving correctly after a rename.
//
// Books come in two flavors:
//   - Directory-based: Book.Filepath is the directory that contains the book's
//     files. We update Book.Filepath when all of the book's (main) files share
//     a single common directory after the move.
//   - Root-level: Book.Filepath is the file path itself (a single-file book
//     sitting directly in a library path). We detect this by the old
//     Book.Filepath matching the pre-move file path and update accordingly.
//
// The "all files share a common directory" rule is what lets this recover
// from books whose Filepath was already out of sync (for instance, a previous
// broken rename before this sync logic existed): if the single file moves to
// a new directory and that directory is the common home for all the book's
// files, the book follows — regardless of where its stale Filepath pointed.
//
// Multi-file books whose files are spread across multiple directories are
// left alone; later moves of their other files can reconcile the book
// independently.
func (w *Worker) syncBookFilepathAfterMove(ctx context.Context, file *models.File, oldFilePath, newFilePath string, cache *ScanCache) (retErr error) {
	if file.BookID == 0 {
		return nil
	}
	book, err := w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &file.BookID})
	if err != nil {
		return errors.Wrap(err, "retrieve book for filepath sync")
	}

	// Normalize inputs so symlinks / trailing separators / stray "./" don't
	// confuse the equality checks below.
	oldFilePathClean := filepath.Clean(oldFilePath)
	newFilePathClean := filepath.Clean(newFilePath)
	bookFilepathClean := filepath.Clean(book.Filepath)

	// The Book's sidecar follows the Book to wherever it resolves once the
	// move is recorded.
	anchored := bookSidecarAnchoredAt(book, file.ID, oldFilePathClean)
	defer func() {
		if retErr == nil {
			w.moveBookSidecarAfterMove(ctx, book, bookFilepathClean, oldFilePathClean, anchored)
		}
	}()

	// Root-level single-file book: Book.Filepath points at the file itself.
	// Bring it along to the new file path.
	if bookFilepathClean == oldFilePathClean {
		book.Filepath = newFilePathClean
		if err := w.bookService.UpdateBook(ctx, book, books.UpdateBookOptions{
			Columns: []string{"filepath"},
		}); err != nil {
			return errors.Wrap(err, "update book filepath (root-level)")
		}
		return nil
	}

	// Directory-based book: look at where ALL the book's main files live
	// (using the freshly-updated location of the moved file) and, if they
	// share a single directory, set Book.Filepath to that directory.
	mainFiles, err := w.bookService.ListFiles(ctx, books.ListFilesOptions{
		BookID: &file.BookID,
	})
	if err != nil {
		return errors.Wrap(err, "list files for filepath sync")
	}
	commonDir := ""
	for _, f := range mainFiles {
		if f.FileRole != models.FileRoleMain {
			continue
		}
		// Use the in-memory new path for the file we just moved since
		// the ListFiles result might reflect a slightly stale snapshot
		// depending on transaction visibility.
		fPath := f.Filepath
		if f.ID == file.ID {
			fPath = newFilePathClean
		}
		// An audio file in a disc folder lives in the folder's parent.
		dir := filepath.Clean(filepath.Dir(fPath))
		if models.IsAudiobookFileType(f.FileType) {
			dir = filepath.Clean(fileutils.AudioBookDir(fPath, nil))
		}
		if commonDir == "" {
			commonDir = dir
			continue
		}
		if dir != commonDir {
			// Files are spread across multiple directories — leave
			// Book.Filepath alone and let other moves reconcile it.
			return nil
		}
	}
	if commonDir == "" || commonDir == bookFilepathClean {
		return nil
	}

	// Refuse to set Book.Filepath to a library root — that would indicate
	// a root-level single-file book, and the equality check above already
	// handles that case. Falling here means the files happen to sit at a
	// library root directly but the book isn't a root-level book (e.g.
	// multiple files directly in the library root, which would be a weird
	// state anyway). Setting Book.Filepath to the library root would break
	// cover/sidecar resolution, so we decline and leave things alone.
	rootPaths, err := w.resolveLibraryRootPaths(ctx, file.LibraryID, cache)
	if err != nil {
		return errors.Wrap(err, "resolve library root paths for filepath sync")
	}
	for _, rp := range rootPaths {
		if filepath.Clean(rp) == commonDir {
			return nil
		}
	}

	book.Filepath = commonDir
	if err := w.bookService.UpdateBook(ctx, book, books.UpdateBookOptions{
		Columns: []string{"filepath"},
	}); err != nil {
		return errors.Wrap(err, "update book filepath")
	}
	return nil
}

// resolveLibraryRootPaths returns the list of root filepaths for a library,
// preferring a pre-populated cache to avoid per-call DB lookups during scans
// with many moved files. The monitor path passes nil cache and always hits
// the DB, which is fine because monitor batches are small.
func (w *Worker) resolveLibraryRootPaths(ctx context.Context, libraryID int, cache *ScanCache) ([]string, error) {
	if cache != nil {
		if cached := cache.LibraryRootPaths(); cached != nil {
			return cached, nil
		}
	}
	library, err := w.libraryService.RetrieveLibrary(ctx, libraries.RetrieveLibraryOptions{
		ID: &libraryID,
	})
	if err != nil {
		return nil, err
	}
	roots := make([]string, 0, len(library.LibraryPaths))
	for _, lp := range library.LibraryPaths {
		roots = append(roots, lp.Filepath)
	}
	if cache != nil {
		cache.SetLibraryRootPaths(roots)
	}
	return roots, nil
}

// bookSidecarAnchoredAt reports whether book, as it was before a scan found
// the file with fileID moved from oldPath, kept its sidecar beside that file,
// named after it without the extension. A Book with a folder on disk names
// it after the folder instead. Otherwise, as sidecar.BookSidecarPathForBook
// resolves it, a Book keyed by a file anchors it there, and any other at its
// first main file. sidecar.BookSidecarPathForBook itself can't answer once
// the move is on disk: a renamed folder no longer exists to be found.
func bookSidecarAnchoredAt(book *models.Book, fileID int, oldPath string) bool {
	if info, err := os.Stat(book.Filepath); err == nil && info.IsDir() {
		return false
	}
	if filepath.Clean(book.Filepath) == oldPath {
		return true
	}
	for _, f := range book.Files {
		if f.FileRole == models.FileRoleMain {
			return f.ID == fileID
		}
	}
	return false
}

// moveBookSidecarAfterMove moves book's sidecar to where it resolves now
// that a scan recorded one of its files at a new path and the Book may have
// followed it, from oldBookPath. Left under its old name, it would go unread,
// or be handed to the next file or folder given that name. It is looked for
// in turn:
//   - When anchored, the Book had no folder of its own and kept it beside the
//     moved file, named after it without the extension.
//   - A Book with a folder names it after the folder: in the old folder when
//     it is still there, or else under the old folder's name in the Book's
//     new folder, as after a folder rename.
//
// Nothing moves while a file is still at the old path, one another Book
// names too stays for that Book, and nothing replaces what is at the new
// name already. Failures are logged.
func (w *Worker) moveBookSidecarAfterMove(ctx context.Context, book *models.Book, oldBookPath, oldFilePath string, anchored bool) {
	// A file still at the old path means the Book was found at a copy, so
	// the original keeps what is beside it.
	if _, err := os.Lstat(oldFilePath); !errors.Is(err, fs.ErrNotExist) {
		return
	}
	var srcs []string
	if anchored {
		srcs = append(srcs, sidecar.BookSidecarPath(oldFilePath))
	}
	if oldBookPath != "" && oldBookPath != "." {
		folderSidecar := filepath.Base(oldBookPath) + sidecar.SidecarSuffix
		info, err := os.Stat(oldBookPath)
		switch {
		case err == nil && info.IsDir():
			srcs = append(srcs, filepath.Join(oldBookPath, folderSidecar))
		case errors.Is(err, fs.ErrNotExist):
			srcs = append(srcs, filepath.Join(book.Filepath, folderSidecar))
		}
	}
	w.moveBookSidecarFrom(ctx, book, srcs)
}

// moveBookSidecarFrom moves the first of srcs that is there, and that no
// other Book names, to where book's sidecar resolves now. Nothing replaces
// what is at the new name already. Failures are logged.
func (w *Worker) moveBookSidecarFrom(ctx context.Context, book *models.Book, srcs []string) {
	dst := sidecar.BookSidecarPathForBook(book)
	if dst == "" {
		return
	}
	log := logger.FromContext(ctx)
	for _, src := range srcs {
		if src == dst {
			return
		}
		if _, err := os.Lstat(src); err != nil {
			continue
		}
		named, err := w.bookService.OtherBookNamesSidecar(ctx, src, book.ID)
		if err != nil {
			log.Warn("failed to check whether another book names a moved book's sidecar", logger.Data{"path": src, "error": err.Error()})
		}
		if named {
			continue
		}
		if _, err := os.Lstat(dst); !errors.Is(err, fs.ErrNotExist) {
			return
		}
		if err := fileutils.MoveNoReplace(src, dst); err != nil {
			log.Warn("failed to move book sidecar with its moved book", logger.Data{"from": src, "to": dst, "error": err.Error()})
		}
		return
	}
}
