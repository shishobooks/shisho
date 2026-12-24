package worker

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"

	"github.com/gabriel-vasile/mimetype"
	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/joblogs"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/plugins"
	"github.com/shishobooks/shisho/pkg/seriesnum"
)

// extensionsToScan maps each built-in extension to the mime types the detector
// may report for a genuine file of that format. An .m4a is the same format as
// an .m4b (ADR 0018), and both containers vary by the tool that wrote them:
// the "M4A " brand detects as audio/x-m4a, the "M4B " brand as audio/mp4, and
// generic "isom"/"mp42" brands as video/mp4. All three are real audiobooks
// and must be accepted. An MP3, with or without an ID3 tag, detects as
// audio/mpeg. An EPUB detects as application/epub+zip
// only when a stored mimetype entry comes first. Hand-zipped EPUBs and some
// older tools put it elsewhere or leave it out and detect as application/zip,
// so the parser, which needs an OPF, decides. MOBI6, KF8, and combo files all
// detect as application/x-mobipocket-ebook, DRM-protected ones included; the
// parser declines those. A .kepub.epub is seen by its last extension, .epub;
// a bare .kepub is how a Calibre library stores a KePub.
var extensionsToScan = map[string]map[string]struct{}{
	".epub":  {"application/epub+zip": {}, "application/zip": {}},
	".kepub": {"application/epub+zip": {}, "application/zip": {}},
	".m4b":   mp4MimeTypes,
	".m4a":   mp4MimeTypes,
	".mp3":   {"audio/mpeg": {}},
	".cbz":   {"application/zip": {}},
	".pdf":   {"application/pdf": {}},
	".mobi":  {mobiMimeType: {}},
	".azw":   {mobiMimeType: {}},
	".prc":   {mobiMimeType: {}},
	".azw3":  {mobiMimeType: {}},
}

const mobiMimeType = "application/x-mobipocket-ebook"

var mp4MimeTypes = map[string]struct{}{"audio/x-m4a": {}, "audio/mp4": {}, "video/mp4": {}}

// checkExpectedMimeType detects the mime type of a file with a built-in
// extension and reports whether it is one the format's parser can handle.
// Files can carry any extension, so this guards against e.g. a text file named
// .epub reaching the zip reader. Extensions that are not built-in are accepted
// as-is (plugin parsers do their own validation). The detected mime type is
// returned for logging.
//
// Both the library scan walker and the filesystem monitor must use this so a
// file cannot be rejected by one entry point and imported by the other.
func checkExpectedMimeType(path string) (string, bool, error) {
	expectedMimeTypes, ok := extensionsToScan[strings.ToLower(filepath.Ext(path))]
	if !ok {
		return "", true, nil
	}
	// Reading a pipe or device could wait forever.
	info, err := os.Stat(path)
	if err != nil {
		return "", false, errors.WithStack(err)
	}
	if !info.Mode().IsRegular() {
		return "", false, errors.Errorf("%s is not a regular file", path)
	}
	mtype, err := mimetype.DetectFile(path)
	if err != nil {
		return "", false, errors.WithStack(err)
	}
	_, ok = expectedMimeTypes[mtype.String()]
	return mtype.String(), ok, nil
}

var (
	// Non-greedy regex to match only the first [Author] pattern, not from first [ to last ].
	filepathAuthorRE   = regexp.MustCompile(`\[(.*?)]`)
	filepathNarratorRE = regexp.MustCompile(`\{(.*?)}`)
	// Matches parenthesized metadata sections like (2020), (Digital), (group).
	filepathParensRE = regexp.MustCompile(`\([^)]*\)`)
	// Regex to collapse multiple whitespace to single space.
	multiSpaceRE = regexp.MustCompile(`\s+`)
)

// scanResult holds the result of a single file scan for the worker pool.
type scanResult struct {
	BookID      int
	BookCreated bool
	Path        string
	Err         error
}

// generateCBZFileName creates a clean file name for CBZ files.
// Priority: 1) Title from ComicInfo (explicit metadata), 2) Series + Number (inferred), 3) Parse from filename.
func generateCBZFileName(metadata *mediafile.ParsedMetadata, filename string) string {
	// Strategy 1: Use Title if it doesn't look like a filename
	// (i.e., doesn't contain brackets which suggest it's just the raw filename).
	// Title is explicit metadata and should be preferred over inferred values.
	if trimmedTitle := strings.TrimSpace(metadata.Title); trimmedTitle != "" {
		if !filepathAuthorRE.MatchString(trimmedTitle) {
			return trimmedTitle
		}
	}

	// Strategy 2: Use Series + Number if available (inferred name)
	if metadata.Series != "" {
		if metadata.SeriesNumber != nil {
			prefix := "v"
			if metadata.SeriesNumberUnit != nil && *metadata.SeriesNumberUnit == models.SeriesNumberUnitChapter {
				prefix = "c"
			}
			return metadata.Series + " " + prefix + seriesnum.FormatRange(*metadata.SeriesNumber, metadata.SeriesNumberEnd)
		}
		return metadata.Series
	}

	// Strategy 3: Parse from filename - strip author brackets and extension
	return cleanCBZFilename(filename)
}

// cleanCBZFilename removes author brackets, parenthesized metadata, and extension from a CBZ filename,
// then normalizes series number indicators (e.g., "v02" -> "v2", "Ch.5" -> "c5").
// Example: "[Author Name] Comic Title v01 (2020) (Digital).cbz" -> "Comic Title v1".
func cleanCBZFilename(filename string) string {
	// Remove extension
	name := strings.TrimSuffix(filename, filepath.Ext(filename))

	// Remove all bracketed sections (author/creator info)
	name = filepathAuthorRE.ReplaceAllString(name, "")

	// Remove all parenthesized sections (year, quality, group)
	name = filepathParensRE.ReplaceAllString(name, "")

	// Clean up extra whitespace
	name = strings.TrimSpace(name)
	name = multiSpaceRE.ReplaceAllString(name, " ")

	// Normalize series number indicators (v02 -> v2, Ch.5 -> c5)
	if normalized, _, hasNumber := fileutils.NormalizeSeriesNumberInTitle(name, models.FileTypeCBZ); hasNumber {
		return normalized
	}

	return name
}

// isMainFileExtension returns true if the extension is a main file type.
func isMainFileExtension(ext string) bool {
	ext = strings.ToLower(ext)
	_, ok := extensionsToScan[ext]
	return ok
}

// isShishoSpecialFile returns true if the filename is a shisho-specific file.
func isShishoSpecialFile(filename string) bool {
	lower := strings.ToLower(filename)
	for _, pattern := range fileutils.ShishoSpecialFilePatterns {
		if matched, _ := filepath.Match(pattern, lower); matched {
			return true
		}
	}
	return false
}

// looksLikePDFSupplement returns true if filename has a .pdf extension and its
// basename (without extension, trimmed, lowercased) is an exact case-insensitive
// match for any entry in names. Returns false when names is empty/nil.
func looksLikePDFSupplement(filename string, names []string) bool {
	if len(names) == 0 {
		return false
	}
	filename = filepath.Base(filename)
	rawExt := filepath.Ext(filename)
	if strings.ToLower(rawExt) != ".pdf" {
		return false
	}
	basename := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(filename, rawExt)))
	if basename == "" {
		return false
	}
	for _, name := range names {
		if strings.ToLower(strings.TrimSpace(name)) == basename {
			return true
		}
	}
	return false
}

// hasNonPDFMainSibling returns true if dir (recursive) contains at least one
// file with a non-PDF main-eligible extension. Main-eligible means a built-in
// file type or any extension in pluginExts (which comes from
// pluginManager.RegisteredFileExtensions() — keys are extensions without the
// leading dot, lowercase). pluginExts may be nil. Hidden subdirectories
// (e.g. .git, .calibre, .stversions) are skipped so a stray ebook inside an
// app-state directory doesn't accidentally qualify as a sibling.
func hasNonPDFMainSibling(dir string, pluginExts map[string]struct{}) (bool, error) {
	found := false
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			// Skip hidden directories so stray files inside app-state dirs
			// (.git, .calibre, .stversions, etc.) don't qualify as siblings.
			// The walk root itself may have a leading dot in odd setups, so
			// only skip when we're not at the root.
			if path != dir && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		fileType := models.FileTypeForPath(path)
		if fileType == models.FileTypePDF {
			return nil
		}
		if models.IsBuiltInFileType(fileType) {
			found = true
			return filepath.SkipAll
		}
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
		if pluginExts != nil {
			if _, ok := pluginExts[ext]; ok {
				found = true
				return filepath.SkipAll
			}
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return found, nil
}

// partitionSupplementPDFsLast returns paths reordered so that PDFs whose
// basename matches the supplement name list appear after every other path.
// Order within each partition is preserved (stable). The input slice is not
// mutated. When names is empty/nil, the input is returned unchanged.
func partitionSupplementPDFsLast(paths []string, names []string) []string {
	if len(names) == 0 {
		return paths
	}
	out := make([]string, 0, len(paths))
	var deferred []string
	for _, p := range paths {
		if looksLikePDFSupplement(filepath.Base(p), names) {
			deferred = append(deferred, p)
			continue
		}
		out = append(out, p)
	}
	return append(out, deferred...)
}

// matchesExcludePattern checks if filename matches any exclude pattern.
func matchesExcludePattern(filename string, patterns []string) bool {
	for _, pattern := range patterns {
		// Simple prefix match for patterns starting with "."
		if strings.HasPrefix(pattern, ".") && strings.HasPrefix(filename, pattern) {
			return true
		}
		// Exact match
		if filename == pattern {
			return true
		}
		// Glob match for more complex patterns
		if matched, _ := filepath.Match(pattern, filename); matched {
			return true
		}
	}
	return false
}

// discoverSupplements finds supplement files for a book directory.
func discoverSupplements(bookDir string, excludePatterns []string) ([]string, error) {
	var supplements []string

	err := filepath.WalkDir(bookDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}

		filename := filepath.Base(path)
		ext := filepath.Ext(path)

		// Skip main file types
		if isMainFileExtension(ext) {
			return nil
		}

		// Skip shisho special files
		if isShishoSpecialFile(filename) {
			return nil
		}

		// Skip files matching exclude patterns
		if matchesExcludePattern(filename, excludePatterns) {
			return nil
		}

		supplements = append(supplements, path)
		return nil
	})

	return supplements, err
}

// discoverRootLevelSupplements finds supplements for root-level books by basename matching.
func discoverRootLevelSupplements(mainFilePath string, libraryPath string, excludePatterns []string) ([]string, error) {
	var supplements []string

	// Get basename without extension
	mainFilename := filepath.Base(mainFilePath)
	mainBasename := strings.TrimSuffix(mainFilename, models.FileExtensionForPath(mainFilename))

	// List files in the same directory
	entries, err := os.ReadDir(libraryPath)
	if err != nil {
		return nil, err
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		filename := entry.Name()
		ext := filepath.Ext(filename)
		basename := strings.TrimSuffix(filename, ext)

		// Skip if it's the main file itself
		if filename == mainFilename {
			continue
		}

		// Skip main file types
		if isMainFileExtension(ext) {
			continue
		}

		// Skip shisho special files
		if isShishoSpecialFile(filename) {
			continue
		}

		// Skip excluded patterns
		if matchesExcludePattern(filename, excludePatterns) {
			continue
		}

		// Match if basename is same or starts with main basename
		// "MyBook.pdf" matches "MyBook.m4b"
		// "MyBook - Guide.txt" matches "MyBook.m4b"
		if basename == mainBasename || strings.HasPrefix(basename, mainBasename) {
			supplements = append(supplements, filepath.Join(libraryPath, filename))
		}
	}

	return supplements, nil
}

func (w *Worker) ProcessScanJob(ctx context.Context, job *models.Job, jobLog *joblogs.JobLogger) error {
	jobLog.Info("processing scan job", nil)
	// What plugins log with shisho.log during the scan's hooks goes to its
	// job log too.
	ctx = plugins.WithHookLog(ctx, jobLog)

	// A full scan creates entities in FilePath mode without indexing them
	// and relies on the rebuild at the end. A scan that fails part way still
	// rebuilds on the way out, so what it committed is searchable. A scan
	// cancelled by shutdown does not: the rebuild would race the shutdown
	// deadline. Start rebuilds instead, through
	// rebuildSearchAfterIncompleteScan, when the last scan did not complete.
	ctx = withSearchRebuildPending(ctx)
	rebuilt := false
	defer func() {
		if !rebuilt && ctx.Err() == nil {
			w.rebuildSearchIndexes(ctx, jobLog)
		}
	}()

	allLibraries, err := w.libraryService.ListLibraries(ctx, libraries.ListLibrariesOptions{})
	if err != nil {
		return errors.WithStack(err)
	}

	// The library-wide Scan for new metadata rescans every main File, not
	// only the ones that changed on disk.
	scanForNewMetadata := false
	jobID := 0
	var enrichWith *pluginIdentity
	if job != nil {
		jobID = job.ID
		if data, ok := job.DataParsed.(*models.JobScanData); ok && data != nil {
			scanForNewMetadata = data.ScanForNewMetadata
			if data.EnrichesWithOnePlugin() {
				enrichWith = &pluginIdentity{scope: data.PluginScope, id: data.PluginID}
			}
		}
	}
	if scanForNewMetadata {
		jobLog.Info("scanning every file for new metadata", nil)
	}
	if enrichWith != nil {
		// Enrich books after an install: the plugin runs on every File
		// already in the library, even though it's last in the order, and
		// the plugins that already had their turn don't run again.
		// Decided once, so a plugin turned on while the job runs doesn't
		// start partway through it.
		name, loaded := w.loadedEnricherName(enrichWith)
		data := plugins.LogData(enrichWith.scope, enrichWith.id)
		if loaded {
			data["plugin_name"] = name
		}
		jobLog.Info("enriching books: only this plugin runs on the books you already have; new files get every plugin", data)
		if !loaded {
			enrichWith.none = true
			jobLog.Warn("the plugin isn't installed and enabled, so no plugin runs on the books you already have", data)
		}
		ctx = withKnownFileEnricher(ctx, *enrichWith)
	}

	// Filter to specific library if set
	if job != nil && job.LibraryID != nil {
		filtered := make([]*models.Library, 0, 1)
		for _, lib := range allLibraries {
			if lib.ID == *job.LibraryID {
				filtered = append(filtered, lib)
				break
			}
		}
		allLibraries = filtered
	}

	jobLog.Info("processing libraries", logger.Data{"count": len(allLibraries)})
	w.logSkippedFileParsers(jobLog)

	// A library with a path that can't be read is skipped whole: scanning
	// only its other paths would let orphan cleanup treat every file under
	// the unreadable one as deleted. The other libraries are still scanned,
	// and the job fails at the end naming what it skipped.
	var skipped []string
	skip := func(library *models.Library, libraryPath string, err error) {
		jobLog.Error("skipping library: a library path can't be read", err, logger.Data{"library_id": library.ID, "library_path": libraryPath})
		skipped = append(skipped, fmt.Sprintf("library %d (%s): %s", library.ID, libraryPath, err.Error()))
	}

	run := libraryScanRun{jobID: jobID, scanForNewMetadata: scanForNewMetadata, jobLog: jobLog, skip: skip}
	for _, library := range allLibraries {
		// Honor cancellation between libraries: if the worker is shutting
		// down mid-scan, don't start a fresh per-library walk.
		if err := ctx.Err(); err != nil {
			return err
		}
		deleted, err := w.scanLibraryUnlessDeleted(ctx, library, run)
		if err != nil {
			return err
		}
		if deleted {
			jobLog.Info("stopped scanning library: it was deleted", logger.Data{"library_id": library.ID})
			// A shutdown that came after the delete still reads as one, so
			// a scan of every library isn't left completed without its
			// cleanup and rebuild.
			if err := ctx.Err(); err != nil {
				return err
			}
			if job != nil && job.LibraryID != nil {
				// Nothing is left to scan, and the delete removed what
				// this scan wrote, so nothing needs cleaning up or indexing.
				rebuilt = true
				return nil
			}
		}
	}

	// Cleanup orphaned entities (series, people, genres, tags, publishers)
	w.cleanupOrphanedEntities(ctx, logger.FromContext(ctx))

	// Rebuild FTS indexes after scan completes
	rebuilt = true
	w.rebuildSearchIndexes(ctx, jobLog)
	// A shutdown that stopped the rebuild leaves the scan unfinished, so the
	// job isn't marked completed and the next start rebuilds instead.
	if err := ctx.Err(); err != nil {
		return err
	}

	if len(skipped) > 0 {
		return errors.Errorf("skipped %d of %d libraries: %s", len(skipped), len(allLibraries), strings.Join(skipped, "; "))
	}

	jobLog.Info("finished scan job", nil)
	return nil
}

// libraryScanRun is what scanLibrary needs from the scan job it runs in.
type libraryScanRun struct {
	jobID              int
	scanForNewMetadata bool
	jobLog             *joblogs.JobLogger
	// skip records a library skipped whole because a path can't be read.
	skip func(library *models.Library, libraryPath string, err error)
}

// scanLibraryUnlessDeleted scans library, and reports true, with no error,
// when the library was deleted before the scan reached it or while it was
// scanned. Deleting it stops the scan (see StopLibraryJobs).
func (w *Worker) scanLibraryUnlessDeleted(ctx context.Context, library *models.Library, run libraryScanRun) (bool, error) {
	libraryCtx, release, exists, err := w.startLibraryJob(ctx, library.ID)
	if err != nil {
		return false, err
	}
	if !exists {
		return true, nil
	}
	defer release()
	err = w.scanLibrary(libraryCtx, library, run)
	if libraryDeleted(libraryCtx) {
		return true, nil
	}
	return false, err
}

// scanLibrary scans one library for a scan job. It returns an error only
// when ctx is canceled; a library path that can't be read skips the library
// through run.skip.
func (w *Worker) scanLibrary(ctx context.Context, library *models.Library, run libraryScanRun) error {
	jobLog := run.jobLog
	jobLog.Info("processing library", logger.Data{"library_id": library.ID})
	filesToScan := make([]string, 0)
	progress := newScanProgressReporter(w.broker, run.jobID, library.ID, run.scanForNewMetadata)
	addFile := func(path string) {
		filesToScan = append(filesToScan, path)
		progress.fileFound()
	}

	// Pre-load all known files (main + supplement) for fast lookup during
	// discovery and scan. The cache must include supplements so the scan
	// walk can detect a supplement sharing a scannable extension (e.g. a
	// .pdf companion next to a .epub) and skip it instead of trying to
	// recreate it as a main file and hitting UNIQUE(filepath, library_id).
	cache := NewScanCache()
	cache.SetAliasLister(NewAliasServiceAdapter(w.aliasService))
	allFiles, err := w.bookService.ListAllFilesForLibrary(ctx, library.ID)
	if err != nil {
		jobLog.Warn("failed to pre-load files", logger.Data{"error": err.Error()})
	} else {
		cache.LoadKnownFiles(allFiles)
		jobLog.Info("pre-loaded known files", logger.Data{"count": len(allFiles)})
	}
	if trackPaths, err := w.bookService.ListTrackPaths(ctx, library.ID); err != nil {
		jobLog.Warn("failed to pre-load Track paths", logger.Data{"error": err.Error()})
	} else {
		cache.LoadKnownTrackPaths(trackPaths)
	}
	// Move reconciliation and main-file orphan cleanup only consider main
	// files. Orphan cleanup loads supplements itself (see
	// cleanupOrphanedFiles).
	var existingFiles []*models.File
	for _, f := range allFiles {
		if f.FileRole == models.FileRoleMain {
			existingFiles = append(existingFiles, f)
		}
	}

	// Files whose contents don't match their built-in extension, which only
	// the input converters are offered.
	var mislabeled []string
	// Files Shisho can't open, by extension, stored once every folder is
	// walked so the library page can recommend a plugin that opens them. A
	// file whose contents aren't its built-in type is counted with the type
	// they are, so only a converter that reads it is recommended.
	type unopenedKey struct{ extension, mimeType string }
	unopened := map[unopenedKey]int{}
	takesMislabeled := w.mislabeledTaker(ctx, library.ID, jobConversionLog(jobLog))
	// claimedPaths are files in folders Uploads are adding Books to.
	var claimedPaths []string

	// Go through all the library paths to find all the .cbz files.
	for _, libraryPath := range library.LibraryPaths {
		jobLog.Info("processing library path", logger.Data{"library_path_id": libraryPath.ID, "library_path": libraryPath.Filepath})
		err := fileutils.WalkDirFollowingRoot(libraryPath.Filepath, func(path string, info fs.DirEntry, err error) error {
			// Stop walking the tree if the worker is shutting down. Returning
			// the cancellation error aborts the outer WalkDir call so we bail
			// out of the library rather than enumerating thousands more paths.
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			if err != nil {
				return errors.WithStack(err)
			}
			if info.IsDir() {
				// We don't do anything explicitly to directories.
				return nil
			}
			// A file an Upload is adding is the Upload's to import. It's
			// there, so orphan cleanup must not take its File for missing.
			if w.claimedByUpload(path) {
				claimedPaths = append(claimedPaths, path)
				return nil
			}
			ext := strings.ToLower(filepath.Ext(path))
			if _, ok := extensionsToScan[ext]; !ok {
				// Check plugin-registered extensions (file parsers and converter source types)
				if w.pluginManager != nil {
					extNoDot := strings.TrimPrefix(ext, ".")
					pluginExts := w.pluginManager.RegisteredFileExtensions()
					converterExts := w.pluginManager.RegisteredConverterExtensions()
					if _, isParser := pluginExts[extNoDot]; isParser {
						addFile(path)
						return nil
					}
					if _, isConverter := converterExts[extNoDot]; isConverter {
						addFile(path)
						return nil
					}
				}
				// Not a built-in or plugin-registered extension, so Shisho
				// can't open it.
				if ext, counted := fileutils.UnopenedExtension(path); counted {
					unopened[unopenedKey{extension: ext}]++
				}
				return nil
			}
			// Skip MIME detection for files and Tracks we already know about:
			// they were validated when first imported, so re-checking is
			// redundant I/O, and a known Track that can't be read for a
			// moment must not leave its File.
			if cache.IsKnownPath(path) {
				addFile(path)
				return nil
			}

			mimeType, expected, err := checkExpectedMimeType(path)
			if err != nil {
				// We can't detect the mime type, so we just skip it.
				jobLog.Warn("can't detect the mime type of a file with a valid extension", logger.Data{"path": path, "err": err.Error()})
				return nil
			}
			if !expected {
				if takesMislabeled(path, mimeType) {
					mislabeled = append(mislabeled, path)
					return nil
				}
				jobLog.Warn("mime type is not expected for extension", logger.Data{"path": path, "mimetype": mimeType})
				if ext, counted := fileutils.UnopenedExtension(path); counted {
					unopened[unopenedKey{extension: ext, mimeType: mimeType}]++
				}
				return nil
			}

			// This is a file that we care about, so store it in the slice. We do this so that we can know the total
			// number of files that we need to scan before we start doing any real work so that we can accurately
			// update the progress of the job.
			addFile(path)

			return nil
		})
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err != nil {
			run.skip(library, libraryPath.Filepath, err)
			progress.finish()
			return nil
		}
	}
	unopenedCounts := make([]libraries.UnopenedFileCount, 0, len(unopened))
	for key, count := range unopened {
		unopenedCounts = append(unopenedCounts, libraries.UnopenedFileCount{Extension: key.extension, MIMEType: key.mimeType, FileCount: count})
	}
	if err := w.libraryService.ReplaceUnopenedFiles(ctx, library.ID, unopenedCounts); err != nil {
		jobLog.Warn("failed to store the files Shisho can't open", logger.Data{"error": err.Error()})
	}

	// Defer supplement-named PDFs so non-supplement files in the same
	// directory get processed first by the parallel worker pool. This
	// makes the supplement classification ordering-independent in the
	// common case where a sibling main file exists, even though the
	// on-disk sibling check in scanFileCreateNew is the actual
	// correctness mechanism.
	filesToScan = partitionSupplementPDFsLast(filesToScan, w.config.PDFSupplementFilenames)

	// Run input converters on discovered files
	if w.pluginManager != nil {
		convertedFiles := w.runInputConverters(ctx, library.ID, slices.Concat(filesToScan, mislabeled), jobConversionLog(jobLog), w.ignoreMonitorPath)
		filesToScan = append(filesToScan, convertedFiles...)
		progress.setFilesFound(len(filesToScan))
	}

	// --- Move reconciliation ---
	// Detect files that were moved/renamed while the server was offline by
	// matching candidate-orphan DB rows (known path missing from disk) against
	// unknown-new on-disk paths (disk path missing from the cache) using
	// size+sha256 comparison. Must run BEFORE the parallel worker pool so that
	// the cache is up to date. Moved orphans are registered at their new paths
	// and won't be double-processed.
	//
	// Prime the library root paths on the cache so syncBookFilepathAfterMove
	// (invoked per reconciled move) can enforce its "no library-root Book.Filepath"
	// guard without a per-call DB lookup.
	if len(library.LibraryPaths) > 0 {
		roots := make([]string, 0, len(library.LibraryPaths))
		for _, lp := range library.LibraryPaths {
			roots = append(roots, lp.Filepath)
		}
		cache.SetLibraryRootPaths(roots)
	}
	if err := w.reconcileMoves(ctx, existingFiles, filesToScan, cache, jobLog); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		jobLog.Warn("move reconciliation encountered an error", logger.Data{"error": err.Error()})
		// Non-fatal: proceed with the scan; moved files fall through to orphan cleanup.
	}

	// Group each Book directory's audio files into Files of Tracks (ADR
	// 0035) before Files are scanned, so each File is scanned once, through
	// its first Track. Its other Tracks are left out of the dispatch.
	ctx = withAudioPlans(ctx)
	regroupLog := logger.FromContext(ctx)
	notFilePaths := w.regroupAudioBookDirs(ctx, library, filesToScan, cache,
		scanInfo(regroupLog, jobLog), scanWarn(ctx, regroupLog, jobLog))
	if err := ctx.Err(); err != nil {
		return err
	}
	dispatch := make([]string, 0, len(filesToScan))
	for _, path := range filesToScan {
		if _, skip := notFilePaths[path]; !skip {
			dispatch = append(dispatch, path)
		}
	}

	// Track books that need organization after scan completes.
	// Organization is deferred to avoid breaking file paths during scan.
	booksToOrganize := make(map[int]struct{})

	// Parallel file processing with worker pool
	workerCount := scanWorkerCount()
	jobLog.Info("starting parallel scan", logger.Data{
		"worker_count":  workerCount,
		"files_to_scan": len(dispatch),
	})
	// Tracks other than a File's first count as scanned with it.
	for range len(filesToScan) - len(dispatch) {
		progress.fileScanned(false)
	}

	fileChan := make(chan string, len(dispatch))
	resultChan := make(chan scanResult, len(dispatch))
	converterOnly := w.converterOnlyExtensions()

	// Start workers. Each worker checks ctx.Err() at the top of its
	// loop so that once the worker is shutting down, queued paths
	// still in fileChan are drained without running scanInternal.
	var wg sync.WaitGroup
	for i := 0; i < workerCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for path := range fileChan {
				if ctx.Err() != nil {
					continue
				}
				if w.beforeScanFile != nil {
					w.beforeScanFile(path)
				}
				// A file only converters read was handled above; scanning
				// a new one could only fail.
				if _, ok := converterOnly[fileExtension(path)]; ok && cache.GetKnownFile(path) == nil {
					resultChan <- scanResult{Path: path}
					continue
				}
				result, err := w.scanInternal(ctx, ScanOptions{
					FilePath:      path,
					LibraryID:     library.ID,
					ScanUnchanged: run.scanForNewMetadata,
					JobLog:        jobLog,
				}, cache)

				sr := scanResult{Path: path}
				if err != nil {
					sr.Err = err
				} else if result != nil && result.Book != nil && !result.BookDeleted {
					sr.BookID = result.Book.ID
					sr.BookCreated = result.BookCreated
				}
				resultChan <- sr
			}
		}()
	}

	// Dispatch files; bail early on shutdown so queued workers can drain.
dispatchLoop:
	for _, path := range dispatch {
		select {
		case <-ctx.Done():
			break dispatchLoop
		case fileChan <- path:
		}
	}
	close(fileChan)

	// Collect results in background
	go func() {
		wg.Wait()
		close(resultChan)
	}()

	// Process results
	for result := range resultChan {
		progress.fileScanned(result.BookCreated)
		if result.Err != nil {
			// A file in progress when the library is deleted fails with
			// it, which isn't a problem with the file (see scanWarn).
			if !libraryDeleted(ctx) {
				jobLog.Warn("failed to scan file", logger.Data{"path": result.Path, "error": result.Err.Error()})
			}
			continue
		}
		if result.BookID != 0 {
			booksToOrganize[result.BookID] = struct{}{}
		}
	}
	progress.flush()

	jobLog.Info("parallel scan complete", logger.Data{
		"persons_cached":    cache.PersonCount(),
		"genres_cached":     cache.GenreCount(),
		"tags_cached":       cache.TagCount(),
		"series_cached":     cache.SeriesCount(),
		"publishers_cached": cache.PublisherCount(),
	})

	// If we were cancelled mid-scan, return now rather than running orphan
	// cleanup/organize/hash-gen queuing on a partial result set.
	if err := ctx.Err(); err != nil {
		return err
	}

	// Books whose files were reconciled as moves should also be organized
	// so organize_file_structure can rename their folders back into the
	// structured layout. Only merge these when the library actually has
	// organize enabled, since otherwise it's wasted work: the organize
	// step below is gated on the same setting.
	if library.OrganizeFileStructure {
		for bookID := range cache.MovedBookIDs() {
			booksToOrganize[bookID] = struct{}{}
		}
	}

	// Now that the converters' outputs are imported, delete the originals
	// the admin has Shisho delete, before orphan cleanup, which would
	// otherwise take their supplement entries for missing files. Their
	// copies are organized below, into the names the originals free.
	copyBooks := w.deleteConvertedOriginals(ctx, library, nil, jobConversionLog(jobLog), w.ignoreMonitorPath)
	maps.Copy(booksToOrganize, copyBooks)
	if err := ctx.Err(); err != nil {
		return err
	}

	// Cleanup orphaned files (in DB but not on disk) using batch operations.
	// Uses the pre-loaded files from before the scan to avoid a second DB query.
	// The cache is passed so that files already reconciled as moves are skipped.
	scannedPaths := make(map[string]struct{}, len(filesToScan)+len(claimedPaths))
	for _, path := range slices.Concat(filesToScan, claimedPaths) {
		scannedPaths[path] = struct{}{}
	}
	if existingFiles != nil {
		w.cleanupOrphanedFiles(ctx, existingFiles, scannedPaths, library, jobLog, cache)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	w.cleanupConversionRecords(ctx, library, scannedPaths, jobConversionLog(jobLog))

	// Organize files after all scanning is complete
	if library.OrganizeFileStructure && len(booksToOrganize) > 0 {
		jobLog.Info("organizing books after scan", logger.Data{"count": len(booksToOrganize)})
		for bookID := range booksToOrganize {
			if err := ctx.Err(); err != nil {
				return err
			}
			book, err := w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &bookID})
			if err != nil {
				jobLog.Warn("failed to retrieve book for organization", logger.Data{
					"book_id": bookID,
					"error":   err.Error(),
				})
				continue
			}

			err = w.bookService.UpdateBook(ctx, book, books.UpdateBookOptions{OrganizeFiles: true})
			if err != nil {
				jobLog.Warn("failed to organize book", logger.Data{
					"book_id": bookID,
					"error":   err.Error(),
				})
			}
		}
	}

	progress.finish()

	// Queue async sha256 hash generation for files that still lack a fingerprint.
	// Handles both initial backfill and newly-discovered files from this scan.
	if err := EnsureHashGenerationJob(ctx, w.jobService, library.ID); err != nil {
		jobLog.Warn("failed to ensure hash generation job", logger.Data{"error": err.Error()})
	}

	return nil
}

// scanWorkerCount is how many files a scan processes at once.
func scanWorkerCount() int {
	return max(runtime.NumCPU(), 4)
}

// pluginIdentity names a plugin, which may no longer be installed.
type pluginIdentity struct {
	scope, id string
	// none is set when the plugin wasn't installed and enabled as the scan
	// started, so no plugin runs where only it would.
	none bool
}

// excludes reports whether rt is left out of a scan limited to p.
func (p *pluginIdentity) excludes(rt *plugins.Runtime) bool {
	return p.none || rt.Scope() != p.scope || rt.PluginID() != p.id
}

// knownFileEnricherKey marks a scan that enriches the Files already in the
// library with one plugin.
type knownFileEnricherKey struct{}

// withKnownFileEnricher marks ctx as a scan whose Files already in the
// library are searched with plugin alone (Enrich books after an install).
// Files it imports for the first time still get every automatic enricher.
func withKnownFileEnricher(ctx context.Context, plugin pluginIdentity) context.Context {
	return context.WithValue(ctx, knownFileEnricherKey{}, plugin)
}

// knownFileEnricher returns the one plugin to search a File already in the
// library with, or nil for every automatic enricher.
func knownFileEnricher(ctx context.Context) *pluginIdentity {
	plugin, ok := ctx.Value(knownFileEnricherKey{}).(pluginIdentity)
	if !ok {
		return nil
	}
	return &plugin
}

// loadedEnricherName returns the name of plugin, and whether it is loaded,
// which it is only while installed and enabled, and is a metadata enricher.
func (w *Worker) loadedEnricherName(plugin *pluginIdentity) (string, bool) {
	if w.pluginManager == nil {
		return "", false
	}
	rt := w.pluginManager.GetRuntime(plugin.scope, plugin.id)
	if rt == nil || rt.Manifest().Capabilities.MetadataEnricher == nil {
		return "", false
	}
	return rt.Manifest().Name, true
}

// searchRebuildPendingKey marks a context as belonging to a full scan.
type searchRebuildPendingKey struct{}

// withSearchRebuildPending marks ctx as belonging to a full scan, whose
// closing RebuildAllIndexes (or the failure-path or startup rebuild) rewrites
// every FTS row. A changed file that the scan hands to scanFileByID then skips
// the per-file reindex a single-file resync does.
func withSearchRebuildPending(ctx context.Context) context.Context {
	return context.WithValue(ctx, searchRebuildPendingKey{}, true)
}

// searchRebuildPending reports whether ctx belongs to a full scan (see
// withSearchRebuildPending).
func searchRebuildPending(ctx context.Context) bool {
	pending, _ := ctx.Value(searchRebuildPendingKey{}).(bool)
	return pending
}

// rebuildSearchIndexes rebuilds every FTS table from the database, logging
// the outcome to the job log.
func (w *Worker) rebuildSearchIndexes(ctx context.Context, jobLog *joblogs.JobLogger) {
	if w.searchService == nil {
		return
	}
	jobLog.Info("rebuilding search indexes", nil)
	if err := w.searchService.RebuildAllIndexes(ctx); err != nil {
		jobLog.Error("failed to rebuild search indexes", err, nil)
		return
	}
	jobLog.Info("search indexes rebuilt successfully", nil)
}

// logSkippedFileParsers names, once per scan, each plugin whose file parser
// declares an extension Shisho parses itself and so is not used for it, so a
// plugin losing a type to a new built-in extension (ADR 0019) is visible.
func (w *Worker) logSkippedFileParsers(jobLog *joblogs.JobLogger) {
	if w.pluginManager == nil {
		return
	}
	for _, p := range w.pluginManager.SkippedFileParsers() {
		jobLog.Warn("plugin file parser not used for extensions Shisho parses itself", plugins.LogData(p.Scope, p.PluginID, logger.Data{
			"extensions": p.Extensions,
		}))
	}
}

// jobConversionLog sends the conversion step's log lines to a scan's job log.
func jobConversionLog(jobLog *joblogs.JobLogger) conversionLog {
	return conversionLog{info: jobLog.Info, warn: jobLog.Warn}
}

// ignoreMonitorPath stops the library monitor, when it runs, from taking a
// file the worker is about to write for a new one.
func (w *Worker) ignoreMonitorPath(path string) {
	if w.monitor != nil {
		w.monitor.IgnorePath(path)
	}
}
