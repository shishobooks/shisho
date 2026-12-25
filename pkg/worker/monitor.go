package worker

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/config"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/fingerprint"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/search"
)

// pendingEvent represents a filesystem event accumulated during the debounce window.
type pendingEvent struct {
	Op        fsnotify.Op
	LibraryID int
	// IsDirectory marks Remove/Rename events whose path is not a scannable file —
	// typically a book folder that was removed or renamed. processPendingEvents
	// dispatches these to processDirectoryEvent, which cascades cleanup to every
	// DB file whose filepath sits under the directory.
	IsDirectory bool
}

// classifiedEvent pairs a pending event with its path so processPendingEvents
// can sort events into "create" and "remove" buckets while preserving both
// pieces of information for each bucket's processing loop.
type classifiedEvent struct {
	path  string
	event pendingEvent
}

// Monitor watches library paths for filesystem changes and triggers targeted rescans
// using a debounce pattern inspired by Jellyfin's FileRefresher.
type Monitor struct {
	worker *Worker
	log    logger.Logger
	delay  time.Duration

	// Debounce state
	mu      sync.Mutex
	timer   *time.Timer
	pending map[string]pendingEvent

	// Prevents concurrent processPendingEvents invocations. time.AfterFunc runs
	// in its own goroutine, so a second batch could fire while the first is still
	// scanning files. TryLock lets the second invocation bail out harmlessly.
	processing sync.Mutex

	// Self-write ignore list: paths written by the scanner that should not trigger rescans.
	ignoreMu sync.RWMutex
	ignored  map[string]time.Time

	// Library path → library ID mapping for resolving which library a file belongs to.
	// Only accessed from the run() goroutine (setupWatches, handleEvent, findLibraryID,
	// enqueueExistingFiles). Must NOT be accessed from processPendingEvents or
	// processEvent, which run in time.AfterFunc goroutines.
	pathToLibrary map[string]int

	// Directories this monitor added watches for, so a renamed or removed
	// one can drop its watches and its subdirectories' (unwatchDir). fsnotify
	// drops a deleted directory's watch on its own, so an entry can be stale;
	// removing a stale watch is a no-op. Only accessed from the run()
	// goroutine, like pathToLibrary.
	watchedDirs map[string]struct{}

	shutdown chan struct{}
	done     chan struct{}
	refresh  chan struct{} // signals run() to reload library watches
}

// newMonitor creates a new filesystem monitor for the given worker.
func newMonitor(w *Worker) *Monitor {
	// Delays below config.MinLibraryMonitorDelaySeconds are raised to it so
	// events never fire instantly. Server Settings shows the same value.
	delaySec := w.config.EffectiveLibraryMonitorDelaySeconds()
	if delaySec != w.config.LibraryMonitorDelaySeconds {
		w.log.Warn("library_monitor_delay_seconds too low, clamping to minimum", logger.Data{
			"configured": w.config.LibraryMonitorDelaySeconds,
			"minimum":    config.MinLibraryMonitorDelaySeconds,
		})
	}
	return &Monitor{
		worker:        w,
		log:           w.log.Root(logger.Data{"component": "monitor"}),
		delay:         time.Duration(delaySec) * time.Second,
		pending:       make(map[string]pendingEvent),
		ignored:       make(map[string]time.Time),
		pathToLibrary: make(map[string]int),
		watchedDirs:   make(map[string]struct{}),
		shutdown:      make(chan struct{}),
		done:          make(chan struct{}),
		refresh:       make(chan struct{}, 1),
	}
}

// start begins watching library paths for filesystem changes.
func (m *Monitor) start() {
	go m.run()
}

// stop signals the monitor to shut down and waits for it to finish.
func (m *Monitor) stop() {
	close(m.shutdown)
	<-m.done
}

// RefreshWatches signals the monitor to reload library paths and update watches.
// Call this after libraries are created, updated, or deleted.
func (m *Monitor) RefreshWatches() {
	select {
	case m.refresh <- struct{}{}:
	default:
		// Refresh already pending, skip.
	}
}

// IgnorePath temporarily suppresses filesystem events for the given path.
// Used by the scanner to prevent its own writes (covers, sidecars, file moves)
// from triggering redundant rescans. The path is ignored for 2× the debounce delay.
func (m *Monitor) IgnorePath(path string) {
	m.ignoreMu.Lock()
	defer m.ignoreMu.Unlock()
	m.ignored[path] = time.Now().Add(m.delay * 2)
}

func (m *Monitor) isIgnored(path string) bool {
	m.ignoreMu.RLock()
	defer m.ignoreMu.RUnlock()
	expiry, ok := m.ignored[path]
	if !ok {
		return false
	}
	return time.Now().Before(expiry)
}

func (m *Monitor) cleanupIgnored() {
	m.ignoreMu.Lock()
	defer m.ignoreMu.Unlock()
	now := time.Now()
	for path, expiry := range m.ignored {
		if now.After(expiry) {
			delete(m.ignored, path)
		}
	}
}

func (m *Monitor) run() {
	defer close(m.done)

	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		m.log.Err(err).Error("failed to create filesystem watcher")
		return
	}
	defer watcher.Close()

	watchCount, err := m.setupWatches(watcher)
	if err != nil {
		m.log.Err(err).Error("failed to set up filesystem watches")
		return
	}
	m.log.Info("library monitor started", logger.Data{
		"directories_watched": watchCount,
		"delay_seconds":       int(m.delay.Seconds()),
	})

	cleanupTicker := time.NewTicker(5 * time.Minute)
	defer cleanupTicker.Stop()

	for {
		select {
		case <-m.shutdown:
			m.mu.Lock()
			if m.timer != nil {
				m.timer.Stop()
			}
			m.mu.Unlock()
			return

		case <-m.refresh:
			n, refreshErr := m.setupWatches(watcher)
			if refreshErr != nil {
				m.log.Err(refreshErr).Warn("failed to refresh filesystem watches")
			} else {
				m.log.Info("library watches refreshed", logger.Data{"directories_watched": n})
			}

		case event, ok := <-watcher.Events:
			if !ok {
				return
			}
			m.handleEvent(watcher, event)

		case err, ok := <-watcher.Errors:
			if !ok {
				return
			}
			m.log.Err(err).Warn("filesystem watcher error")

		case <-cleanupTicker.C:
			m.cleanupIgnored()
		}
	}
}

// setupWatches loads all library paths from the database and adds recursive watches.
// Returns the total number of directories being watched.
func (m *Monitor) setupWatches(watcher *fsnotify.Watcher) (int, error) {
	ctx := context.Background()
	libs, err := m.worker.libraryService.ListLibraries(ctx, libraries.ListLibrariesOptions{})
	if err != nil {
		return 0, err
	}

	// Clear stale mappings so paths from removed/deleted libraries
	// are ignored by findLibraryID even if OS-level watches linger.
	m.pathToLibrary = make(map[string]int)

	watchCount := 0
	for _, lib := range libs {
		for _, lp := range lib.LibraryPaths {
			m.pathToLibrary[lp.Filepath] = lib.ID
			n, watchErr := m.watchLibraryPath(watcher, lp.Filepath)
			if watchErr != nil {
				m.log.Warn("failed to watch library path", logger.Data{
					"path":  lp.Filepath,
					"error": watchErr.Error(),
				})
				continue
			}
			watchCount += n
		}
	}

	return watchCount, nil
}

// dirWatcher is the part of *fsnotify.Watcher that watchRecursive uses.
type dirWatcher interface {
	Add(name string) error
	Remove(name string) error
}

// watchLibraryPath adds watches on a library path and all its
// subdirectories, following the library path when it is a symlink to a
// directory, as the full scan does.
func (m *Monitor) watchLibraryPath(watcher dirWatcher, root string) (int, error) {
	return m.watchDirs(watcher, root, fileutils.WalkDirFollowingRoot)
}

// watchRecursive adds watches on root and all its subdirectories. A root that
// is a symlink is not followed: the full scan only follows a library path, so
// watching through a link inside a library would import files it never sees.
// Returns the number of directories added.
func (m *Monitor) watchRecursive(watcher dirWatcher, root string) (int, error) {
	return m.watchDirs(watcher, root, filepath.WalkDir)
}

func (m *Monitor) watchDirs(watcher dirWatcher, root string, walk func(string, fs.WalkDirFunc) error) (int, error) {
	count := 0
	err := walk(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // skip inaccessible directories
		}
		if !d.IsDir() {
			return nil
		}
		if m.addDirWatch(watcher, path) {
			count++
		}
		return nil
	})
	return count, err
}

// addDirWatch adds a watch on dir and reports whether it is now watched.
//
// On kqueue (macOS/BSD), Add registers the directory and then lists it to watch
// each file, failing with a not-exist error naming a file that vanished between
// the listing and its lstat, such as an old sidecar deleted while organize
// renames a folder. The directory stays registered, but files listed after the
// vanished one are not marked seen. A second Add on a registered directory
// returns nil without listing it again, so the retry removes the watch first to
// force a fresh listing. Remove also forgets that the parent's listing saw dir,
// so the parent's next change sends one Create for dir and handleEvent
// re-queues its files; those rescans are idempotent. inotify never lists files,
// so the vanished-file case does not arise on Linux.
func (m *Monitor) addDirWatch(watcher dirWatcher, dir string) bool {
	err := watcher.Add(dir)
	if err != nil && errors.Is(err, fs.ErrNotExist) {
		if _, statErr := os.Stat(dir); errors.Is(statErr, fs.ErrNotExist) {
			m.log.Debug("directory removed before it could be watched", logger.Data{"path": dir})
			return false
		}
		// Remove fails when Add never registered the directory, which is fine.
		_ = watcher.Remove(dir)
		err = watcher.Add(dir)
	}
	if err != nil {
		m.log.Warn("failed to watch directory", logger.Data{
			"path":  dir,
			"error": err.Error(),
		})
		return false
	}
	m.watchedDirs[dir] = struct{}{}
	return true
}

// unwatchDir drops the watches on a renamed or removed directory and on every
// watched directory under it. The Create for a renamed directory's new path
// re-adds them.
//
// On inotify, a watch follows the directory's inode, and fsnotify only drops
// it when it reads the directory's MOVE_SELF, which comes after the parent's
// Create for the new path. If handleEvent re-adds the new path first, inotify
// returns the same watch descriptor, fsnotify keeps it under the old path, and
// the MOVE_SELF then removes it: the renamed folder is silently unwatched.
// handleEvent sees the old path's Rename before that Create, so removing the
// watches here makes the re-add a fresh watch. Subdirectory watches keep
// their old paths on both inotify and kqueue, so they go too. kqueue drops
// the renamed directory's own watch before sending the event, which is why
// this goes by watchedDirs rather than by whether Remove succeeds.
//
// A library path whose parent is not watched keeps its watches: nothing would
// send the Create that re-adds them, as when a library's own folder is renamed
// and renamed back.
func (m *Monitor) unwatchDir(watcher dirWatcher, dir string) {
	if _, ok := m.watchedDirs[dir]; !ok {
		return
	}
	if _, isLibraryPath := m.pathToLibrary[dir]; isLibraryPath {
		if _, parentWatched := m.watchedDirs[filepath.Dir(dir)]; !parentWatched {
			return
		}
	}
	prefix := dir + string(filepath.Separator)
	for watched := range m.watchedDirs {
		if watched == dir || strings.HasPrefix(watched, prefix) {
			_ = watcher.Remove(watched)
			delete(m.watchedDirs, watched)
		}
	}
}

// watchCreatedDir adds watches on a directory that appeared and everything
// under it. watchRecursive does not follow symlinks, but a library path can be
// one, so library paths under dir that are symlinks are re-added the way
// setupWatches adds them. Returns the number of directories added.
func (m *Monitor) watchCreatedDir(watcher dirWatcher, dir string) (int, error) {
	count, err := m.watchRecursive(watcher, dir)
	if err != nil {
		return count, err
	}
	prefix := dir + string(filepath.Separator)
	for libraryPath := range m.pathToLibrary {
		if libraryPath != dir && !strings.HasPrefix(libraryPath, prefix) {
			continue
		}
		if info, statErr := os.Lstat(libraryPath); statErr != nil || info.Mode()&os.ModeSymlink == 0 {
			continue
		}
		n, watchErr := m.watchLibraryPath(watcher, libraryPath)
		if watchErr != nil {
			m.log.Warn("failed to watch library path", logger.Data{
				"path":  libraryPath,
				"error": watchErr.Error(),
			})
			continue
		}
		count += n
	}
	return count, nil
}

// findLibraryID returns the library ID for a file path by checking which
// library path is a prefix of the given path. Returns 0 if no match.
func (m *Monitor) findLibraryID(path string) int {
	for lp, libID := range m.pathToLibrary {
		if fileutils.IsWithin(path, lp) {
			return libID
		}
	}
	return 0
}

// isScannable returns true if the file extension is one that the scanner handles.
func (m *Monitor) isScannable(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == "" {
		return false
	}

	// Built-in extensions
	if _, ok := extensionsToScan[ext]; ok {
		return true
	}

	// Plugin-registered extensions
	if m.worker.pluginManager != nil {
		extNoDot := strings.TrimPrefix(ext, ".")
		pluginExts := m.worker.pluginManager.RegisteredFileExtensions()
		if _, ok := pluginExts[extNoDot]; ok {
			return true
		}
		converterExts := m.worker.pluginManager.RegisteredConverterExtensions()
		if _, ok := converterExts[extNoDot]; ok {
			return true
		}
	}

	return false
}

// enqueueExistingFiles walks a directory tree and enqueues any scannable files
// that already exist. This handles the race condition where files are created
// inside a new directory before the watch is added (common with bulk copies on macOS/kqueue).
func (m *Monitor) enqueueExistingFiles(root string) {
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if !m.isScannable(path) {
			return nil
		}
		if isShishoSpecialFile(filepath.Base(path)) {
			return nil
		}
		if m.isIgnored(path) || m.worker.claimedByUpload(path) {
			return nil
		}
		libID := m.findLibraryID(path)
		if libID == 0 {
			return nil
		}

		m.mu.Lock()
		if _, ok := m.pending[path]; !ok {
			m.pending[path] = pendingEvent{
				Op:        fsnotify.Create,
				LibraryID: libID,
			}
			m.log.Debug("filesystem event queued (existing file)", logger.Data{
				"path":       path,
				"library_id": libID,
			})
		}
		m.mu.Unlock()

		return nil
	})

	// Reset the debounce timer if we enqueued anything.
	m.mu.Lock()
	if len(m.pending) > 0 {
		if m.timer != nil {
			m.timer.Stop()
		}
		m.timer = time.AfterFunc(m.delay, m.processPendingEvents)
	}
	m.mu.Unlock()
}

// handleEvent processes a single fsnotify event, filtering irrelevant events
// and feeding relevant ones into the debounce mechanism.
func (m *Monitor) handleEvent(watcher *fsnotify.Watcher, event fsnotify.Event) {
	path := event.Name

	// Before any filtering: a directory can be named like a book file, and
	// watches are dropped whether or not the event is ignored for scanning.
	if watcher != nil && (event.Has(fsnotify.Remove) || event.Has(fsnotify.Rename)) {
		m.unwatchDir(watcher, path)
	}

	if m.isIgnored(path) {
		return
	}

	// Handle new directory creation: add recursive watches so we catch
	// events for files created inside new subdirectories.
	// Also scan for existing files — on macOS (kqueue), files may be created
	// before the watch is added during bulk copies, so we won't get events for them.
	if event.Has(fsnotify.Create) {
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			n, watchErr := m.watchCreatedDir(watcher, path)
			if watchErr != nil {
				m.log.Warn("failed to watch new directory", logger.Data{
					"path":  path,
					"error": watchErr.Error(),
				})
			} else if n > 0 {
				m.log.Debug("added watches for new directory", logger.Data{
					"path":  path,
					"count": n,
				})
			}
			m.enqueueExistingFiles(path)
			return // directories themselves are not scannable files
		}
	}

	// An Upload adding a Book there imports its files itself. A folder it
	// creates is still watched above, for what arrives once it's done.
	if m.worker.claimedByUpload(path) {
		return
	}

	// Directory-level Remove/Rename: fsnotify emits the event against the
	// directory path (not the files inside), so the path is not scannable.
	// Queue a synthetic directory event so processDirectoryEvent can cascade
	// cleanup to every DB file whose filepath sits under this directory.
	// Skip shisho-owned files (covers, sidecars) so cover/sidecar removals
	// don't trigger pointless prefix queries — they're already suppressed
	// for creates/writes by isShishoSpecialFile below.
	if (event.Has(fsnotify.Remove) || event.Has(fsnotify.Rename)) && !m.isScannable(path) {
		if isShishoSpecialFile(filepath.Base(path)) {
			return
		}
		libID := m.findLibraryID(path)
		if libID == 0 {
			return
		}

		m.mu.Lock()
		defer m.mu.Unlock()

		existing, ok := m.pending[path]
		if ok {
			existing.Op |= event.Op
			existing.IsDirectory = true
			m.pending[path] = existing
		} else {
			m.pending[path] = pendingEvent{
				Op:          event.Op,
				LibraryID:   libID,
				IsDirectory: true,
			}
		}

		m.log.Debug("filesystem directory event queued", logger.Data{
			"path": path,
			"op":   event.Op.String(),
		})

		if m.timer != nil {
			m.timer.Stop()
		}
		m.timer = time.AfterFunc(m.delay, m.processPendingEvents)
		return
	}

	// Only care about files with scannable extensions.
	// For Remove/Rename the file no longer exists so we can't stat it,
	// but we can still check the extension from the path.
	if !m.isScannable(path) {
		return
	}

	// Skip shisho special files (covers, sidecars)
	if isShishoSpecialFile(filepath.Base(path)) {
		return
	}

	libID := m.findLibraryID(path)
	if libID == 0 {
		return
	}

	// Accumulate event and start/reset the debounce timer.
	m.mu.Lock()
	defer m.mu.Unlock()

	existing, ok := m.pending[path]
	if ok {
		// Merge operations so we don't lose information about what happened.
		// Clear IsDirectory — this event is for a scannable file at this path,
		// so any prior same-path directory event is superseded (latest wins).
		existing.Op |= event.Op
		existing.IsDirectory = false
		m.pending[path] = existing
	} else {
		m.pending[path] = pendingEvent{
			Op:        event.Op,
			LibraryID: libID,
		}
	}

	m.log.Debug("filesystem event queued", logger.Data{
		"path": path,
		"op":   event.Op.String(),
	})

	if m.timer != nil {
		m.timer.Stop()
	}
	m.timer = time.AfterFunc(m.delay, m.processPendingEvents)
}

// processPendingEvents is called when the debounce timer fires.
// It drains the pending events map and processes each one.
func (m *Monitor) processPendingEvents() {
	// Prevent concurrent processing — time.AfterFunc runs in its own goroutine,
	// so a second batch could fire while the first is still scanning. If that
	// happens, the new events stay in m.pending for the next cycle.
	if !m.processing.TryLock() {
		// The running batch doesn't drain events that arrived after it
		// started, so wait for another turn.
		m.rearm()
		return
	}
	defer m.processing.Unlock()

	// Drain pending events under the lock.
	m.mu.Lock()
	events := m.pending
	m.pending = make(map[string]pendingEvent)
	m.mu.Unlock()

	if len(events) == 0 {
		return
	}

	// One regroup per Book directory serves every event of the batch.
	ctx := withAudioPlans(context.Background())

	// Skip processing if a scan job is already running — it will pick up all changes.
	hasActive, err := m.worker.jobService.HasActiveJob(ctx, models.JobTypeScan, nil)
	if err != nil {
		m.log.Err(err).Warn("failed to check for active scan job, re-queuing events")
		m.requeue(events)
		return
	}
	if hasActive {
		m.log.Debug("scan job active, re-queuing events for later")
		m.requeue(events)
		return
	}

	m.log.Info("processing filesystem events", logger.Data{"count": len(events)})

	// Classify events into create and remove buckets for move detection.
	// Only pure Remove/Rename events go into the remove bucket; everything
	// else (Create, Write, and mixed Create+Remove) is treated as a create
	// so it flows through the tryDetectMove path when REMOVE events are
	// also present in the same batch.
	var createEvents, removeEvents []classifiedEvent
	for path, event := range events {
		hasCreate := event.Op.Has(fsnotify.Create) || event.Op.Has(fsnotify.Write)
		hasRemove := event.Op.Has(fsnotify.Remove) || event.Op.Has(fsnotify.Rename)
		ce := classifiedEvent{path: path, event: event}
		if hasRemove && !hasCreate {
			removeEvents = append(removeEvents, ce)
		} else {
			createEvents = append(createEvents, ce)
		}
	}

	// needsSyncHash is true when there are remove events in the batch,
	// meaning a file move is plausible and inline sha256 should be used for
	// new create events to detect the move before the REMOVE is processed.
	needsSyncHash := len(removeEvents) > 0

	hadDeletes := false
	booksToOrganize := make(map[int]struct{})
	affectedBookIDs := make(map[int]struct{})
	// librariesWithNewFiles tracks which libraries received genuinely new
	// (non-move) files so we can queue hash generation jobs afterward.
	librariesWithNewFiles := make(map[int]struct{})
	// movedFileIDs holds the IDs of file rows that were repurposed as move
	// targets; the corresponding REMOVE events for their old paths must be
	// skipped so we don't delete the row we just updated.
	movedFileIDs := make(map[int]struct{})
	// newlyCreatedBookIDs tracks books whose underlying file was scanned
	// via FilePath mode (FileCreated=true) during this batch. Those events
	// run scanFileCore with isResync=false, which intentionally skips
	// per-book FTS indexing — the post-batch loop must catch them up. For
	// books that were updated via FileID mode (resync), scanFileCore
	// already performed conditional per-relation indexing, so the
	// post-batch loop skips them to avoid undoing that conditional
	// optimization with a full re-index.
	newlyCreatedBookIDs := make(map[int]struct{})
	// movedBookIDs tracks books whose file was repurposed by move detection.
	// The move rewrote files.filepath (and books.filepath when the directory
	// changed) outside any scan, so nothing has reindexed them yet.
	movedBookIDs := make(map[int]struct{})

	applyResult := func(result *ScanResult) {
		if result == nil {
			return
		}
		if result.FileDeleted || result.BookDeleted {
			hadDeletes = true
		}
		if result.FileCreated && result.Book != nil {
			booksToOrganize[result.Book.ID] = struct{}{}
			newlyCreatedBookIDs[result.Book.ID] = struct{}{}
		}
		// Track all affected books for targeted search indexing.
		if result.Book != nil {
			affectedBookIDs[result.Book.ID] = struct{}{}
		}
	}

	// convertCandidates holds, per library, the files that appeared or
	// changed in this batch, for the input converters.
	convertCandidates := make(map[int][]string)

	// ── Step 1: process CREATE events first ──────────────────────────────────
	// Processing creates before removes ensures the original file row still
	// exists in the DB when tryDetectMove performs its fingerprint lookup.
	for _, ce := range createEvents {
		path, event := ce.path, ce.event

		if event.IsDirectory {
			// Directory creates are handled as-is via the existing path.
			for _, result := range m.processDirectoryEvent(ctx, path, event) {
				applyResult(result)
			}
			continue
		}
		convertCandidates[event.LibraryID] = append(convertCandidates[event.LibraryID], path)

		if needsSyncHash && m.worker.fingerprintService != nil {
			// Try to detect a move before falling through to the normal create path.
			movedFile, err := m.tryDetectMove(ctx, path, event.LibraryID)
			if err != nil {
				m.log.Err(err).Warn("move detection failed, treating as new file", logger.Data{"path": path})
			}
			if movedFile != nil {
				// Move detected — record the file ID so the REMOVE processing
				// for the old path skips it, and track for search indexing.
				movedFileIDs[movedFile.ID] = struct{}{}
				affectedBookIDs[movedFile.BookID] = struct{}{}
				movedBookIDs[movedFile.BookID] = struct{}{}
				// If the library has organize_file_structure enabled, the
				// book should be re-organized back into the structured layout
				// even though the user renamed the folder. organizeBooks
				// re-checks the library setting and no-ops otherwise, so this
				// is safe for libraries that don't organize.
				booksToOrganize[movedFile.BookID] = struct{}{}
				m.log.Info("monitor: detected file move via sha256", logger.Data{
					"file_id":  movedFile.ID,
					"new_path": path,
				})
				continue
			}
		}

		// No move detected (or needsSyncHash is false) — normal create path.
		result := m.processEvent(ctx, path, event)
		applyResult(result)
		if result != nil && result.FileCreated {
			librariesWithNewFiles[event.LibraryID] = struct{}{}
		}
	}

	// ── Step 1b: run input converters on the new files ──────────────────────
	// As a full scan does: remembered conversions are skipped, outputs are
	// chained, and every file produced is scanned as a new file without the
	// content check, which the full scan doesn't apply to them either. The
	// outputs are ignored before they're moved in, so they don't come back
	// as events.
	log := conversionLog{
		info: func(msg string, data logger.Data) { m.log.Info(msg, data) },
		warn: func(msg string, data logger.Data) { m.log.Warn(msg, data) },
	}
	for libraryID, paths := range convertCandidates {
		produced := m.worker.runInputConverters(ctx, libraryID, paths, log, m.IgnorePath)
		for _, path := range produced {
			result, err := m.worker.scanInternal(ctx, ScanOptions{FilePath: path, LibraryID: libraryID}, nil)
			if err != nil {
				m.log.Err(err).Warn("failed to scan converted file", logger.Data{"path": path})
				continue
			}
			applyResult(result)
			if result != nil && result.FileCreated {
				librariesWithNewFiles[libraryID] = struct{}{}
			}
		}
		// The batch's originals whose copies are now imported, by the rule a
		// Scan uses. A file made in a chain is an original of the next step.
		library, err := m.worker.libraryService.RetrieveLibrary(ctx, libraries.RetrieveLibraryOptions{ID: &libraryID})
		if err != nil {
			m.log.Err(err).Warn("failed to load library to delete converted originals", logger.Data{"library_id": libraryID})
			continue
		}
		// A copy made in an earlier batch, of an original an event that
		// changes nothing compared (a chmod) brought back, takes the name
		// the original frees in Step 3, and is reindexed after that.
		for bookID := range m.worker.deleteConvertedOriginals(ctx, library, slices.Concat(paths, produced), log, m.IgnorePath) {
			booksToOrganize[bookID] = struct{}{}
			movedBookIDs[bookID] = struct{}{}
		}
	}

	// ── Step 2: process REMOVE events second ────────────────────────────────
	// File-level REMOVEs: tryDetectMove has already updated any moved file's
	// Filepath to its new path, so a RetrieveFile by the old path will return
	// NotFound and processEvent will no-op naturally — no explicit skip needed.
	//
	// Directory-level REMOVEs: we still have to filter explicitly, because
	// processDirectoryEventSkipping lists files under the old directory
	// prefix, and a moved file's stored path now starts with the NEW prefix
	// (so it wouldn't be listed anyway). The skip set is defensive against
	// any file rows whose paths might still include the old directory as a
	// prefix due to partial-move edge cases.
	for _, re := range removeEvents {
		path, event := re.path, re.event

		if event.IsDirectory {
			for _, result := range m.processDirectoryEventSkipping(ctx, path, event, movedFileIDs) {
				applyResult(result)
			}
			continue
		}

		applyResult(m.processEvent(ctx, path, event))
	}

	// ── Step 3: post-batch housekeeping ─────────────────────────────────────

	// Organize new books — scanInternal with FilePath mode defers organization,
	// so we must run it here (same as ProcessScanJob's post-scan organization).
	if len(booksToOrganize) > 0 {
		m.organizeBooks(ctx, booksToOrganize)
	}

	// Cleanup orphaned entities after deletes.
	if hadDeletes {
		m.runOrphanCleanup(ctx)
	}

	// Queue hash generation jobs for libraries that received genuinely new
	// (non-move) files so their fingerprints are computed in the background.
	for libID := range librariesWithNewFiles {
		if err := EnsureHashGenerationJob(ctx, m.worker.jobService, libID); err != nil {
			m.log.Err(err).Warn("failed to ensure hash generation job", logger.Data{"library_id": libID})
		}
	}

	// Update search indexes for affected books. There are four cases:
	//   1. Book was deleted (RetrieveBook returns NotFound): scanFileByID
	//      already reindexed it and the Series that held it on the way out;
	//      ReindexAffected below drops any row left behind.
	//   2. Book is newly created (FilePath-mode event, FileCreated=true):
	//      scanFileCore was called with isResync=false so per-book indexing
	//      was deferred. Index the book and all its relations now. Empty
	//      snapshot is correct because the book had no relations before
	//      this batch, so every loaded relation is "newly attached".
	//   3. Book was updated via a FileID-mode event (resync):
	//      scanFileCore already ran with isResync=true and reindexed the
	//      book, its series, and its newly attached relations. Skip.
	//   4. Book had a file move detected (tryDetectMove): files.filepath
	//      changed, books.filepath too when the directory changed, and
	//      organizeBooks above may have moved the files again. Or its
	//      copy's original was deleted, and organizeBooks renamed the copy.
	//      books_fts copies both paths, so reindex the book after the
	//      organize.
	if m.worker.searchService != nil {
		logWarn := func(msg string, data logger.Data) {
			m.log.Warn(msg, data)
		}
		var affected search.Affected
		for bookID := range movedBookIDs {
			affected.BookIDs = append(affected.BookIDs, bookID)
		}
		for bookID := range affectedBookIDs {
			book, err := m.worker.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &bookID})
			if err != nil {
				// Case 1: book was deleted during the batch.
				affected.BookIDs = append(affected.BookIDs, bookID)
				continue
			}
			if _, newlyCreated := newlyCreatedBookIDs[bookID]; !newlyCreated {
				// Cases 3 + 4: scanFileCore's per-event indexing already
				// ran, and moved books are reindexed below.
				continue
			}
			// Case 2: catch up indexing for a newly-created book. The
			// book and its series are reindexed below. Empty snapshot
			// means every loaded relation looks newly-attached, so its
			// people, genres, tags, and publishers get their own rows.
			affected.BookIDs = append(affected.BookIDs, bookID)
			m.worker.indexBookRelations(ctx, book, bookRelationsSnapshot{}, logWarn)
		}
		m.worker.searchService.ReindexAffected(ctx, &affected)
	}
}

// tryDetectMove computes sha256 for a newly-appeared path and checks whether
// any existing file in the library has that fingerprint. If so, and the
// matched file's stored path is gone from disk, repurpose the matched file's
// filepath to the new path and return the updated file. Returns nil if no
// move was detected.
func (m *Monitor) tryDetectMove(ctx context.Context, path string, libraryID int) (*models.File, error) {
	// Stat the file — if it's missing, we can't compute a hash.
	stat, err := os.Stat(path)
	if err != nil {
		return nil, nil //nolint:nilerr // missing file is not an error
	}
	// Every empty file shares a sha256, so a match would be ambiguous and
	// could repoint an unrelated Book's empty file.
	if stat.Size() == 0 {
		return nil, nil
	}

	// Compute sha256 of the new file.
	hash, err := fingerprint.ComputeSHA256(ctx, path)
	if err != nil {
		return nil, errors.Wrap(err, "compute sha256 for move detection")
	}

	// Query the fingerprint service for files in this library with the same hash.
	matches, err := m.worker.fingerprintService.FindFilesByHash(ctx, libraryID, models.FingerprintAlgorithmSHA256, hash)
	if err != nil {
		return nil, errors.Wrap(err, "find files by hash for move detection")
	}
	if len(matches) == 0 {
		return nil, nil
	}

	// Filter matches by file type (extension). This blocks the pathological
	// case where a file of one format (say, a .pdf) has the same sha256 as
	// a file of another format (say, a .epub) — repurposing the wrong-type
	// row would leave the DB with a row whose FileType no longer matches
	// its Filepath's extension.
	//
	// NOTE: this filter is FileType-only, not FileRole. At monitor-time we
	// don't know whether the incoming file will be treated as a main or a
	// supplement (that's decided by scanFileCreateNew based on directory
	// contents), so we can't filter on role. A same-type same-content cross-
	// role collision (e.g. an identical .pdf that exists as a main in one
	// book and a supplement in another) falls through to the os.Stat check
	// below: whichever row's stored path is gone from disk is treated as
	// displaced, and the tiebreak picks among displaced candidates by
	// FileModifiedAt.
	newFileType := models.FileTypeForPath(path)

	// Walk matches, collecting every same-type candidate whose stored path
	// is no longer on disk. Multiple displaced candidates can happen if the
	// library has byte-identical files (e.g. the user dropped two copies of
	// the same book). Pick one as the move target — specifically, the
	// candidate with the latest FileModifiedAt (the file's on-disk mtime at
	// its last scan, not monitor activity) — and schedule the rest for
	// deletion so we don't leave orphaned rows pointing at dead paths.
	var displaced []*models.File
	for _, candidate := range matches {
		if candidate.FileType != newFileType {
			continue // cross-type collision — not a valid move target
		}
		if _, err := os.Stat(candidate.Filepath); err == nil {
			continue // original path still present — treat as copy
		}
		if models.IsAudiobookFileType(candidate.FileType) {
			// A File of several Tracks follows its Tracks through the
			// regroup of its Book directory, not one file's hash.
			if n, err := m.worker.bookService.CountFileTracks(ctx, candidate.ID); err != nil || n > 1 {
				continue
			}
		}
		displaced = append(displaced, candidate)
	}

	if len(displaced) == 0 {
		return nil, nil
	}

	best := displaced[0]
	for _, candidate := range displaced[1:] {
		if candidate.FileModifiedAt != nil && (best.FileModifiedAt == nil || candidate.FileModifiedAt.After(*best.FileModifiedAt)) {
			best = candidate
		}
	}

	// Repurpose the matched file row to point at the new path.
	oldPath := best.Filepath
	if err := m.worker.bookService.RecordFileMove(ctx, best, path); err != nil {
		if errors.Is(err, books.ErrTrackPathTaken) {
			// The path is another File's Track, not a move destination.
			return nil, nil
		}
		return nil, errors.Wrap(err, "update filepath for moved file")
	}

	// NOTE: FilesizeBytes and FileModifiedAt on `best` are now stale on the
	// in-memory struct (the new file may have different metadata). A
	// subsequent rescan triggered by the follow-up file event will call
	// scanFileByID and refresh those columns from disk. We do not update
	// them here because the monitor's move-detection path is best-effort
	// and the scan path is authoritative for file metadata.

	// Delete any other displaced candidates with the same content — they're
	// ghosts pointing at dead paths and would confuse future move detection.
	for _, ghost := range displaced {
		if ghost.ID == best.ID {
			continue
		}
		if _, err := m.worker.scanInternal(ctx, ScanOptions{FileID: ghost.ID}, nil); err != nil {
			m.log.Err(err).Warn("monitor: failed to delete ghost move candidate", logger.Data{
				"file_id": ghost.ID,
				"path":    ghost.Filepath,
			})
		}
	}

	// Book.Filepath stores the book's directory, and cover serving,
	// supplement detection, and file organization all resolve paths
	// against it. If the move changed the directory, bring the book
	// along to the new directory so those systems don't break.
	if err := m.worker.syncBookFilepathAfterMove(ctx, best, oldPath, path, nil); err != nil {
		m.log.Err(err).Warn("monitor: failed to sync book filepath after move", logger.Data{
			"file_id":  best.ID,
			"old_path": oldPath,
			"new_path": path,
		})
	}

	// A scan error recorded against the old path says nothing about the
	// content now at the new path. Rescan so the flag reflects reality; the
	// path scan would otherwise skip the file until its size or mtime moved.
	if best.ScanError != nil {
		if _, err := m.worker.scanInternal(ctx, ScanOptions{FileID: best.ID}, nil); err != nil {
			m.log.Err(err).Warn("monitor: failed to rescan moved file flagged unreadable", logger.Data{
				"file_id": best.ID,
				"path":    path,
			})
		}
	}

	m.log.Info("monitor: file move detected", logger.Data{
		"file_id":  best.ID,
		"old_path": oldPath,
		"new_path": path,
	})

	return best, nil
}

// processDirectoryEventSkipping is like processDirectoryEvent but skips any
// file IDs that were repurposed as move targets earlier in this batch.
func (m *Monitor) processDirectoryEventSkipping(ctx context.Context, path string, event pendingEvent, skipIDs map[int]struct{}) []*ScanResult {
	if len(skipIDs) == 0 {
		return m.processDirectoryEvent(ctx, path, event)
	}

	log := m.log.Root(logger.Data{"path": path, "op": event.Op.String()})

	files, err := m.worker.bookService.ListFiles(ctx, books.ListFilesOptions{
		LibraryID:      &event.LibraryID,
		FilepathPrefix: &path,
	})
	if err != nil {
		log.Err(err).Warn("failed to list files under removed directory")
		return nil
	}
	// Audiobook Files with a Track under the directory, such as a removed
	// disc folder, rescan too, whatever their first Track's path.
	audioFiles, err := m.worker.bookService.ListAudioFilesUnder(ctx, event.LibraryID, path)
	if err != nil {
		log.Err(err).Warn("failed to list audiobook files under removed directory")
	}
	for _, f := range audioFiles {
		if !slices.ContainsFunc(files, func(known *models.File) bool { return known.ID == f.ID }) {
			files = append(files, f)
		}
	}
	if len(files) == 0 {
		return nil
	}

	log.Info("directory event, cleaning up files (with skip set)", logger.Data{"count": len(files)})

	results := make([]*ScanResult, 0, len(files))
	for _, file := range files {
		if _, skip := skipIDs[file.ID]; skip {
			continue
		}
		result, err := m.worker.scanInternal(ctx, ScanOptions{FileID: file.ID}, nil)
		if err != nil {
			log.Err(err).Warn("failed to cleanup file under removed directory", logger.Data{
				"file_id":       file.ID,
				"file_filepath": file.Filepath,
			})
			continue
		}
		results = append(results, result)
	}
	return results
}

// requeue puts events back into m.pending (merging with any new arrivals)
// and restarts the debounce timer.
// rearm starts the debounce timer again, replacing a pending one, unless
// the monitor is shutting down.
func (m *Monitor) rearm() {
	m.mu.Lock()
	defer m.mu.Unlock()
	select {
	case <-m.shutdown:
		return
	default:
	}
	if m.timer != nil {
		m.timer.Stop()
	}
	m.timer = time.AfterFunc(m.delay, m.processPendingEvents)
}

func (m *Monitor) requeue(events map[string]pendingEvent) {
	m.mu.Lock()
	for path, ev := range events {
		if _, ok := m.pending[path]; !ok {
			m.pending[path] = ev
		}
	}
	m.timer = time.AfterFunc(m.delay, m.processPendingEvents)
	m.mu.Unlock()
}

// processDirectoryEvent handles a Remove/Rename event that landed on a
// directory path. It lists every DB file whose filepath sits at or under that
// directory in the given library and delegates cleanup to the existing
// per-file missing-on-disk path via scanInternal(FileID). This covers both
// "directory removed" and "directory renamed away" — in the rename case the
// corresponding Create event on the new path is handled independently and may
// create a fresh book row.
func (m *Monitor) processDirectoryEvent(ctx context.Context, path string, event pendingEvent) []*ScanResult {
	log := m.log.Root(logger.Data{"path": path, "op": event.Op.String()})

	files, err := m.worker.bookService.ListFiles(ctx, books.ListFilesOptions{
		LibraryID:      &event.LibraryID,
		FilepathPrefix: &path,
	})
	if err != nil {
		log.Err(err).Warn("failed to list files under removed directory")
		return nil
	}
	if len(files) == 0 {
		return nil
	}

	log.Info("directory event, cleaning up files", logger.Data{"count": len(files)})

	results := make([]*ScanResult, 0, len(files))
	for _, file := range files {
		result, err := m.worker.scanInternal(ctx, ScanOptions{FileID: file.ID}, nil)
		if err != nil {
			log.Err(err).Warn("failed to cleanup file under removed directory", logger.Data{
				"file_id":       file.ID,
				"file_filepath": file.Filepath,
			})
			continue
		}
		results = append(results, result)
	}
	return results
}

// processEvent handles a single accumulated event for a file path.
func (m *Monitor) processEvent(ctx context.Context, path string, event pendingEvent) *ScanResult {
	log := m.log.Root(logger.Data{"path": path, "op": event.Op.String()})

	// The event came before an Upload claimed the folder. The Upload
	// imports what it places there.
	if m.worker.claimedByUpload(path) {
		return nil
	}

	// Remove/Rename without a subsequent Create means the file was deleted.
	isDelete := (event.Op.Has(fsnotify.Remove) || event.Op.Has(fsnotify.Rename)) && !event.Op.Has(fsnotify.Create)

	if isDelete {
		log.Info("file removed, cleaning up")
		fileID := 0
		file, err := m.worker.bookService.RetrieveFile(ctx, books.RetrieveFileOptions{
			Filepath:  &path,
			LibraryID: &event.LibraryID,
		})
		if err == nil {
			fileID = file.ID
		} else if isAudioPath(path) {
			// A Track other than its File's first: the File's scan regroups
			// what is left.
			fileID, err = m.worker.bookService.RetrieveFileIDByTrackPath(ctx, event.LibraryID, path)
		}
		if err != nil {
			// File not in DB (never scanned or already cleaned up).
			return nil
		}
		result, err := m.worker.scanInternal(ctx, ScanOptions{FileID: fileID}, nil)
		if err != nil {
			log.Err(err).Warn("failed to cleanup removed file")
		}
		return result
	}

	// File was created or modified — verify it still exists on disk.
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil
	}

	file, err := m.worker.bookService.RetrieveFile(ctx, books.RetrieveFileOptions{
		Filepath:  &path,
		LibraryID: &event.LibraryID,
	})
	if err == nil {
		// For Write events on files already in the DB, use FileID + ForceRefresh
		// so metadata is re-read regardless of data source priority.
		if event.Op.Has(fsnotify.Write) {
			log.Info("file modified, rescanning with force refresh")
			result, err := m.worker.scanInternal(ctx, ScanOptions{
				FileID:       file.ID,
				ForceRefresh: true,
			}, nil)
			if err != nil {
				log.Err(err).Warn("failed to rescan modified file")
			}
			return result
		}
		// A Create on a tracked path means the file was replaced (temp file +
		// rename). The content check below is only for new imports; known
		// files skip it, as they do in the scan walker, so the path scan can
		// detect the change and flag the file if it is now unreadable.
		log.Info("tracked file replaced, rescanning")
	} else {
		// A new file only input converters read can't be imported; it's
		// left to the converters.
		if _, ok := m.worker.converterOnlyExtensions()[fileExtension(path)]; ok {
			return nil
		}
		// New file (Create or Write for a file not yet in DB). Apply the same
		// content check as the library scan walker so both entry points agree
		// on what gets imported.
		mimeType, expected, err := checkExpectedMimeType(path)
		if err != nil {
			log.Err(err).Warn("can't detect the mime type of a file with a valid extension")
			return nil
		}
		if !expected {
			// The input converters, which see every new file after this, may
			// take it.
			if !m.worker.mislabeledTaker(ctx, event.LibraryID, conversionLog{
				info: func(msg string, data logger.Data) { log.Info(msg, data) },
				warn: func(msg string, data logger.Data) { log.Warn(msg, data) },
			})(path, mimeType) {
				log.Warn("mime type is not expected for extension", logger.Data{"mimetype": mimeType})
			}
			return nil
		}
		log.Info("new file detected, scanning")
	}
	result, err := m.worker.scanInternal(ctx, ScanOptions{
		FilePath:  path,
		LibraryID: event.LibraryID,
	}, nil)
	if err != nil {
		log.Err(err).Warn("failed to scan new file")
	}
	return result
}

// organizeBooks runs file organization for newly created books, moving files into
// organized directory structures when the library has OrganizeFileStructure enabled.
// It uses IgnorePath to suppress fsnotify events generated by the file moves.
func (m *Monitor) organizeBooks(ctx context.Context, bookIDs map[int]struct{}) {
	for bookID := range bookIDs {
		book, err := m.worker.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &bookID})
		if err != nil {
			m.log.Warn("failed to retrieve book for organization", logger.Data{
				"book_id": bookID,
				"error":   err.Error(),
			})
			continue
		}

		library, err := m.worker.libraryService.RetrieveLibrary(ctx, libraries.RetrieveLibraryOptions{
			ID: &book.LibraryID,
		})
		if err != nil || !library.OrganizeFileStructure {
			continue
		}

		// Ignore old file paths — organization will generate Rename events for these.
		for _, f := range book.Files {
			m.IgnorePath(f.Filepath)
		}

		if err := m.worker.bookService.UpdateBook(ctx, book, books.UpdateBookOptions{OrganizeFiles: true}); err != nil {
			m.log.Warn("failed to organize book", logger.Data{
				"book_id": bookID,
				"error":   err.Error(),
			})
			continue
		}

		// Re-read book to get new file paths and ignore those too —
		// organization generates Create events for the new locations.
		book, err = m.worker.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &bookID})
		if err != nil {
			continue
		}
		for _, f := range book.Files {
			m.IgnorePath(f.Filepath)
		}
	}
}

// runOrphanCleanup removes entities that are no longer referenced by any books.
func (m *Monitor) runOrphanCleanup(ctx context.Context) {
	m.worker.cleanupOrphanedEntities(ctx, m.log)
}
