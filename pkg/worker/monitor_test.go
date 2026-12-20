package worker

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/cbz"
	"github.com/shishobooks/shisho/pkg/config"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestMonitor(t *testing.T) *Monitor {
	t.Helper()
	w := &Worker{
		config: &config.Config{
			LibraryMonitorDelaySeconds: config.MinLibraryMonitorDelaySeconds,
		},
		log: logger.New(),
	}
	m := newMonitor(w)
	m.pathToLibrary["/library/books"] = 1
	m.pathToLibrary["/library/audiobooks"] = 2
	return m
}

func TestMonitor_DelayClampsToMinimum(t *testing.T) {
	t.Parallel()

	w := &Worker{
		config: &config.Config{LibraryMonitorDelaySeconds: 0},
		log:    logger.New(),
	}
	m := newMonitor(w)
	assert.Equal(t, time.Duration(config.MinLibraryMonitorDelaySeconds)*time.Second, m.delay)

	w2 := &Worker{
		config: &config.Config{LibraryMonitorDelaySeconds: 120},
		log:    logger.New(),
	}
	m2 := newMonitor(w2)
	assert.Equal(t, 120*time.Second, m2.delay)
}

func TestMonitor_FindLibraryID(t *testing.T) {
	t.Parallel()
	m := newTestMonitor(t)

	tests := []struct {
		name     string
		path     string
		expected int
	}{
		{"file in books library", "/library/books/author/book.epub", 1},
		{"file in audiobooks library", "/library/audiobooks/author/book.m4b", 2},
		{"file not in any library", "/other/path/book.epub", 0},
		{"exact library path", "/library/books", 1},
		{"partial prefix that doesn't match", "/library/bookstore/item.epub", 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.expected, m.findLibraryID(tt.path))
		})
	}
}

func TestMonitor_IsScannable(t *testing.T) {
	t.Parallel()
	m := newTestMonitor(t)

	tests := []struct {
		name     string
		path     string
		expected bool
	}{
		{"epub file", "/lib/book.epub", true},
		{"m4b file", "/lib/book.m4b", true},
		{"m4a file", "/lib/book.m4a", true},
		{"cbz file", "/lib/comic.cbz", true},
		{"mobi file", "/lib/book.mobi", true},
		{"azw file", "/lib/book.azw", true},
		{"prc file", "/lib/book.prc", true},
		{"azw3 file", "/lib/book.azw3", true},
		{"jpg file", "/lib/cover.jpg", false},
		{"json file", "/lib/meta.json", false},
		{"no extension", "/lib/README", false},
		{"uppercase epub", "/lib/book.EPUB", true},
		{"txt file", "/lib/notes.txt", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.expected, m.isScannable(tt.path))
		})
	}
}

func TestMonitor_IgnorePath(t *testing.T) {
	t.Parallel()
	m := newTestMonitor(t)

	path := "/library/books/cover.jpg"

	// Initially not ignored.
	assert.False(t, m.isIgnored(path))

	// After adding, should be ignored.
	m.IgnorePath(path)
	assert.True(t, m.isIgnored(path))

	// Different path should not be ignored.
	assert.False(t, m.isIgnored("/library/books/other.jpg"))
}

func TestMonitor_IgnorePath_Expiry(t *testing.T) {
	t.Parallel()
	m := newTestMonitor(t)

	path := "/library/books/cover.jpg"

	// Manually insert an already-expired entry.
	m.ignoreMu.Lock()
	m.ignored[path] = time.Now().Add(-time.Second)
	m.ignoreMu.Unlock()

	// Expired entries should not be considered ignored.
	assert.False(t, m.isIgnored(path))
}

func TestMonitor_CleanupIgnored(t *testing.T) {
	t.Parallel()
	m := newTestMonitor(t)

	// Add some entries.
	m.ignoreMu.Lock()
	m.ignored["/a"] = time.Now().Add(-time.Hour) // already expired
	m.ignored["/b"] = time.Now().Add(time.Hour)  // still valid
	m.ignoreMu.Unlock()

	m.cleanupIgnored()

	m.ignoreMu.RLock()
	defer m.ignoreMu.RUnlock()
	assert.NotContains(t, m.ignored, "/a")
	assert.Contains(t, m.ignored, "/b")
}

func TestMonitor_HandleEvent_SkipsShishoSpecialFiles(t *testing.T) {
	t.Parallel()
	m := newTestMonitor(t)

	// Cover files should be skipped.
	m.handleEvent(nil, fsnotify.Event{
		Name: "/library/books/book.epub.cover.jpg",
		Op:   fsnotify.Create,
	})
	assert.Empty(t, m.pending)

	// Metadata files should be skipped.
	m.handleEvent(nil, fsnotify.Event{
		Name: "/library/books/book.epub.metadata.json",
		Op:   fsnotify.Create,
	})
	assert.Empty(t, m.pending)
}

func TestMonitor_HandleEvent_SkipsNonScannableFiles(t *testing.T) {
	t.Parallel()
	m := newTestMonitor(t)

	m.handleEvent(nil, fsnotify.Event{
		Name: "/library/books/readme.txt",
		Op:   fsnotify.Create,
	})
	assert.Empty(t, m.pending)
}

func TestMonitor_HandleEvent_SkipsIgnoredPaths(t *testing.T) {
	t.Parallel()
	m := newTestMonitor(t)

	path := "/library/books/book.epub"
	m.IgnorePath(path)

	m.handleEvent(nil, fsnotify.Event{
		Name: path,
		Op:   fsnotify.Create,
	})
	assert.Empty(t, m.pending)
}

func TestMonitor_HandleEvent_AccumulatesOps(t *testing.T) {
	t.Parallel()
	m := newTestMonitor(t)
	// Stop the debounce timer so it doesn't fire during the test.
	defer func() {
		m.mu.Lock()
		if m.timer != nil {
			m.timer.Stop()
		}
		m.mu.Unlock()
	}()

	path := "/library/books/book.epub"

	// Simulate Create event.
	m.handleEvent(nil, fsnotify.Event{Name: path, Op: fsnotify.Create})
	m.mu.Lock()
	assert.Equal(t, fsnotify.Create, m.pending[path].Op)
	m.mu.Unlock()

	// Simulate Write event for same path — ops should be merged.
	m.handleEvent(nil, fsnotify.Event{Name: path, Op: fsnotify.Write})
	m.mu.Lock()
	assert.Equal(t, fsnotify.Create|fsnotify.Write, m.pending[path].Op)
	assert.Equal(t, 1, m.pending[path].LibraryID)
	m.mu.Unlock()
}

func TestMonitor_HandleEvent_SkipsPathsOutsideLibrary(t *testing.T) {
	t.Parallel()
	m := newTestMonitor(t)

	m.handleEvent(nil, fsnotify.Event{
		Name: "/other/path/book.epub",
		Op:   fsnotify.Create,
	})
	assert.Empty(t, m.pending)
}

func TestMonitor_WatchRecursive(t *testing.T) {
	t.Parallel()

	// Create a temp directory structure.
	root := t.TempDir()
	sub1 := filepath.Join(root, "sub1")
	sub2 := filepath.Join(root, "sub1", "sub2")
	require.NoError(t, os.MkdirAll(sub2, 0755))

	m := newTestMonitor(t)
	watcher, err := fsnotify.NewWatcher()
	require.NoError(t, err)
	defer watcher.Close()

	count, err := m.watchRecursive(watcher, root)
	require.NoError(t, err)
	assert.Equal(t, 3, count) // root, sub1, sub2

	// Verify the watcher list includes all three directories.
	watchList := watcher.WatchList()
	assert.Contains(t, watchList, root)
	assert.Contains(t, watchList, sub1)
	assert.Contains(t, watchList, sub2)
}

// A library path that is a symlink to a directory gets its subdirectories
// watched, under clean paths.
func TestMonitor_WatchRecursive_SymlinkedRoot(t *testing.T) {
	t.Parallel()

	target := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(target, "sub"), 0755))
	root := filepath.Join(t.TempDir(), "books")
	require.NoError(t, os.Symlink(target, root))

	m := newTestMonitor(t)
	watcher, err := fsnotify.NewWatcher()
	require.NoError(t, err)
	defer watcher.Close()

	count, err := m.watchLibraryPath(watcher, root)
	require.NoError(t, err)
	assert.Equal(t, 2, count)
	assert.ElementsMatch(t, []string{root, filepath.Join(root, "sub")}, watcher.WatchList())
}

// A symlink to a folder created inside a library is not followed, matching
// the full scan, which only follows a library path itself.
func TestMonitor_WatchRecursive_DoesNotFollowNestedSymlink(t *testing.T) {
	t.Parallel()

	target := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(target, "sub"), 0755))
	link := filepath.Join(t.TempDir(), "comics")
	require.NoError(t, os.Symlink(target, link))

	m := newTestMonitor(t)
	watcher, err := fsnotify.NewWatcher()
	require.NoError(t, err)
	defer watcher.Close()

	count, err := m.watchRecursive(watcher, link)
	require.NoError(t, err)
	assert.Zero(t, count)
	assert.Empty(t, watcher.WatchList())
}

func TestMonitor_FindLibraryID_RootLibraryPath(t *testing.T) {
	t.Parallel()
	m := newTestMonitor(t)
	m.pathToLibrary = map[string]int{"/": 7}

	assert.Equal(t, 7, m.findLibraryID("/books/book.epub"))
}

func TestMonitor_EnqueueExistingFiles(t *testing.T) {
	t.Parallel()

	// Create a directory with files already in it (simulating the race condition
	// where files exist before the watch is added).
	root := t.TempDir()
	sub := filepath.Join(root, "author")
	require.NoError(t, os.MkdirAll(sub, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sub, "book.epub"), []byte("test"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(sub, "cover.jpg"), []byte("test"), 0644))        // not scannable
	require.NoError(t, os.WriteFile(filepath.Join(sub, "book.epub.cover.jpg"), []byte("t"), 0644)) // shisho special

	m := newTestMonitor(t)
	m.pathToLibrary[root] = 1

	m.enqueueExistingFiles(root)

	// Stop the debounce timer so it doesn't fire after the test.
	m.mu.Lock()
	if m.timer != nil {
		m.timer.Stop()
	}

	// Only the epub should be enqueued.
	assert.Len(t, m.pending, 1)
	ep, ok := m.pending[filepath.Join(sub, "book.epub")]
	assert.True(t, ok)
	assert.Equal(t, fsnotify.Create, ep.Op)
	assert.Equal(t, 1, ep.LibraryID)
	m.mu.Unlock()
}

func TestMonitor_HandleEvent_NewDirEnqueuesExistingFiles(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	sub := filepath.Join(root, "new-author")
	require.NoError(t, os.MkdirAll(sub, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(sub, "book.epub"), []byte("test"), 0644))

	m := newTestMonitor(t)
	m.pathToLibrary[root] = 1

	watcher, err := fsnotify.NewWatcher()
	require.NoError(t, err)
	defer watcher.Close()
	_, err = m.watchRecursive(watcher, root)
	require.NoError(t, err)

	// Stop the debounce timer so it doesn't fire during the test.
	defer func() {
		m.mu.Lock()
		if m.timer != nil {
			m.timer.Stop()
		}
		m.mu.Unlock()
	}()

	// Simulate a Create event for the new directory.
	m.handleEvent(watcher, fsnotify.Event{Name: sub, Op: fsnotify.Create})

	m.mu.Lock()
	defer m.mu.Unlock()

	// The epub inside the new directory should have been enqueued.
	assert.Len(t, m.pending, 1)
	_, ok := m.pending[filepath.Join(sub, "book.epub")]
	assert.True(t, ok)
}

func TestMonitor_ProcessEvent_CreateSkipsNonexistentFile(t *testing.T) {
	t.Parallel()

	tc := newTestContext(t)
	libDir := t.TempDir()
	tc.createLibrary([]string{libDir})

	tc.worker.config.LibraryMonitorDelaySeconds = config.MinLibraryMonitorDelaySeconds
	m := newMonitor(tc.worker)
	m.pathToLibrary[libDir] = 1

	// Try to process a create event for a file that doesn't exist on disk.
	// processEvent should return nil (skip) since the file isn't there.
	result := m.processEvent(tc.ctx, filepath.Join(libDir, "nonexistent.epub"), pendingEvent{
		Op:        fsnotify.Create,
		LibraryID: 1,
	})
	assert.Nil(t, result)
}

func TestMonitor_ProcessEvent_DeleteSkipsUnknownFile(t *testing.T) {
	t.Parallel()

	tc := newTestContext(t)
	libDir := t.TempDir()
	tc.createLibrary([]string{libDir})

	tc.worker.config.LibraryMonitorDelaySeconds = config.MinLibraryMonitorDelaySeconds
	m := newMonitor(tc.worker)
	m.pathToLibrary[libDir] = 1

	// Try to process a delete event for a file that was never in the DB.
	result := m.processEvent(tc.ctx, filepath.Join(libDir, "never-existed.epub"), pendingEvent{
		Op:        fsnotify.Remove,
		LibraryID: 1,
	})
	assert.Nil(t, result)
}

func TestMonitor_ProcessEvent_CreateScansNewFile(t *testing.T) {
	t.Parallel()

	tc := newTestContext(t)
	libDir := t.TempDir()
	tc.createLibrary([]string{libDir})

	// Create a real EPUB file.
	bookDir := testgen.CreateSubDir(t, libDir, "Test Book")
	epubPath := testgen.GenerateEPUB(t, bookDir, "book.epub", testgen.EPUBOptions{
		Title:   "Monitor Test Book",
		Authors: []string{"Test Author"},
	})

	tc.worker.config.LibraryMonitorDelaySeconds = config.MinLibraryMonitorDelaySeconds
	m := newMonitor(tc.worker)
	m.pathToLibrary[libDir] = 1

	// Process a Create event — should scan the file and create a book.
	result := m.processEvent(tc.ctx, epubPath, pendingEvent{
		Op:        fsnotify.Create,
		LibraryID: 1,
	})
	require.NotNil(t, result)
	assert.True(t, result.FileCreated)
	assert.NotNil(t, result.Book)
	assert.Equal(t, "Monitor Test Book", result.Book.Title)

	// Verify the file exists in the database.
	files := tc.listFiles()
	assert.Len(t, files, 1)
	assert.Equal(t, epubPath, files[0].Filepath)
}

func TestMonitor_ProcessEvent_WriteRescansExistingFile(t *testing.T) {
	t.Parallel()

	tc := newTestContext(t)
	libDir := t.TempDir()
	tc.createLibrary([]string{libDir})

	// Create and scan a file first.
	bookDir := testgen.CreateSubDir(t, libDir, "Test Book")
	epubPath := testgen.GenerateEPUB(t, bookDir, "book.epub", testgen.EPUBOptions{
		Title:   "Original Title",
		Authors: []string{"Test Author"},
	})

	tc.worker.config.LibraryMonitorDelaySeconds = config.MinLibraryMonitorDelaySeconds
	m := newMonitor(tc.worker)
	m.pathToLibrary[libDir] = 1

	// Initial scan via Create.
	result := m.processEvent(tc.ctx, epubPath, pendingEvent{
		Op:        fsnotify.Create,
		LibraryID: 1,
	})
	require.NotNil(t, result)

	// Verify the file is in DB.
	file, err := tc.bookService.RetrieveFile(tc.ctx, books.RetrieveFileOptions{
		Filepath: &epubPath,
	})
	require.NoError(t, err)
	require.NotNil(t, file)

	// Now process a Write event — should rescan with ForceRefresh.
	result = m.processEvent(tc.ctx, epubPath, pendingEvent{
		Op:        fsnotify.Write,
		LibraryID: 1,
	})
	require.NotNil(t, result)
	assert.NotNil(t, result.Book)
}

func TestMonitor_ProcessEvent_DeleteRemovesFile(t *testing.T) {
	t.Parallel()

	tc := newTestContext(t)
	libDir := t.TempDir()
	tc.createLibrary([]string{libDir})

	// Create and scan a file.
	bookDir := testgen.CreateSubDir(t, libDir, "Test Book")
	epubPath := testgen.GenerateEPUB(t, bookDir, "book.epub", testgen.EPUBOptions{
		Title:   "Delete Me",
		Authors: []string{"Test Author"},
	})

	tc.worker.config.LibraryMonitorDelaySeconds = config.MinLibraryMonitorDelaySeconds
	m := newMonitor(tc.worker)
	m.pathToLibrary[libDir] = 1

	// Initial scan.
	result := m.processEvent(tc.ctx, epubPath, pendingEvent{
		Op:        fsnotify.Create,
		LibraryID: 1,
	})
	require.NotNil(t, result)
	assert.Len(t, tc.listFiles(), 1)

	// Remove the file from disk, then process a Remove event.
	require.NoError(t, os.Remove(epubPath))
	result = m.processEvent(tc.ctx, epubPath, pendingEvent{
		Op:        fsnotify.Remove,
		LibraryID: 1,
	})
	require.NotNil(t, result)
	assert.True(t, result.FileDeleted)

	// File and book should be cleaned up.
	assert.Empty(t, tc.listFiles())
	assert.Empty(t, tc.listBooks())
}

func TestMonitor_SkipsWhenScanJobActive(t *testing.T) {
	t.Parallel()

	tc := newTestContext(t)
	libDir := t.TempDir()
	tc.createLibrary([]string{libDir})

	// Create an active scan job.
	job := &models.Job{
		Type:       models.JobTypeScan,
		Status:     models.JobStatusInProgress,
		DataParsed: &models.JobScanData{},
	}
	err := tc.jobService.CreateJob(tc.ctx, job)
	require.NoError(t, err)

	tc.worker.config.LibraryMonitorDelaySeconds = config.MinLibraryMonitorDelaySeconds
	m := newMonitor(tc.worker)
	m.pathToLibrary[libDir] = 1

	// Add a pending event.
	m.pending[filepath.Join(libDir, "book.epub")] = pendingEvent{
		Op:        fsnotify.Create,
		LibraryID: 1,
	}

	// processPendingEvents should re-queue because a scan job is active.
	m.processPendingEvents()

	// Events should be re-queued (not dropped) and a timer should be set.
	m.mu.Lock()
	assert.Len(t, m.pending, 1)
	_, ok := m.pending[filepath.Join(libDir, "book.epub")]
	assert.True(t, ok, "event should be re-queued")
	assert.NotNil(t, m.timer, "timer should be restarted for re-queued events")
	m.timer.Stop()
	m.mu.Unlock()
}

func TestMonitor_HandleEvent_QueuesDirectoryRemoveAsDirectoryEvent(t *testing.T) {
	t.Parallel()
	m := newTestMonitor(t)
	defer func() {
		m.mu.Lock()
		if m.timer != nil {
			m.timer.Stop()
		}
		m.mu.Unlock()
	}()

	dirPath := "/library/books/author-title"
	m.handleEvent(nil, fsnotify.Event{Name: dirPath, Op: fsnotify.Remove})

	m.mu.Lock()
	defer m.mu.Unlock()
	ev, ok := m.pending[dirPath]
	require.True(t, ok, "directory remove event should be queued")
	assert.True(t, ev.IsDirectory)
	assert.Equal(t, fsnotify.Remove, ev.Op)
	assert.Equal(t, 1, ev.LibraryID)
}

func TestMonitor_HandleEvent_QueuesDirectoryRenameAsDirectoryEvent(t *testing.T) {
	t.Parallel()
	m := newTestMonitor(t)
	defer func() {
		m.mu.Lock()
		if m.timer != nil {
			m.timer.Stop()
		}
		m.mu.Unlock()
	}()

	dirPath := "/library/books/old-name"
	m.handleEvent(nil, fsnotify.Event{Name: dirPath, Op: fsnotify.Rename})

	m.mu.Lock()
	defer m.mu.Unlock()
	ev, ok := m.pending[dirPath]
	require.True(t, ok, "directory rename event should be queued")
	assert.True(t, ev.IsDirectory)
	assert.Equal(t, fsnotify.Rename, ev.Op)
}

func TestMonitor_HandleEvent_IgnoresDirectoryRemoveOutsideLibrary(t *testing.T) {
	t.Parallel()
	m := newTestMonitor(t)

	m.handleEvent(nil, fsnotify.Event{Name: "/other/path/folder", Op: fsnotify.Remove})
	assert.Empty(t, m.pending)
}

func TestMonitor_HandleEvent_SkipsShishoSpecialFileRemove(t *testing.T) {
	t.Parallel()
	m := newTestMonitor(t)

	// Shisho-owned files must NOT fall through to the directory-event branch
	// on Remove/Rename — they're not directories, and issuing a DB prefix
	// query for every cover/sidecar removal is wasted work.
	m.handleEvent(nil, fsnotify.Event{
		Name: "/library/books/book.epub.cover.jpg",
		Op:   fsnotify.Remove,
	})
	m.handleEvent(nil, fsnotify.Event{
		Name: "/library/books/book.epub.metadata.json",
		Op:   fsnotify.Rename,
	})
	assert.Empty(t, m.pending)
}

func TestMonitor_ProcessEvent_DirectoryRemoveDeletesBookAndFile(t *testing.T) {
	t.Parallel()

	tc := newTestContext(t)
	libDir := t.TempDir()
	tc.createLibrary([]string{libDir})

	// Create and scan a book in its own directory.
	bookDir := testgen.CreateSubDir(t, libDir, "Author - Title")
	epubPath := testgen.GenerateEPUB(t, bookDir, "book.epub", testgen.EPUBOptions{
		Title:   "Dir Delete Me",
		Authors: []string{"Test Author"},
	})

	tc.worker.config.LibraryMonitorDelaySeconds = config.MinLibraryMonitorDelaySeconds
	m := newMonitor(tc.worker)
	m.pathToLibrary[libDir] = 1

	// Seed the DB.
	result := m.processEvent(tc.ctx, epubPath, pendingEvent{Op: fsnotify.Create, LibraryID: 1})
	require.NotNil(t, result)
	require.Len(t, tc.listFiles(), 1)
	require.Len(t, tc.listBooks(), 1)

	// Remove the whole directory from disk, then fire a directory remove event.
	require.NoError(t, os.RemoveAll(bookDir))

	results := m.processDirectoryEvent(tc.ctx, bookDir, pendingEvent{
		Op:          fsnotify.Remove,
		LibraryID:   1,
		IsDirectory: true,
	})
	require.Len(t, results, 1)
	assert.True(t, results[0].FileDeleted)

	assert.Empty(t, tc.listFiles())
	assert.Empty(t, tc.listBooks())
}

func TestMonitor_ProcessEvent_DirectoryRemoveCascadesToNestedBooks(t *testing.T) {
	t.Parallel()

	tc := newTestContext(t)
	libDir := t.TempDir()
	tc.createLibrary([]string{libDir})

	// Two books in sibling subdirs under a common parent.
	parentDir := testgen.CreateSubDir(t, libDir, "Author")
	bookDirA := testgen.CreateSubDir(t, parentDir, "Title A")
	bookDirB := testgen.CreateSubDir(t, parentDir, "Title B")
	epubA := testgen.GenerateEPUB(t, bookDirA, "a.epub", testgen.EPUBOptions{
		Title: "A", Authors: []string{"Author"},
	})
	epubB := testgen.GenerateEPUB(t, bookDirB, "b.epub", testgen.EPUBOptions{
		Title: "B", Authors: []string{"Author"},
	})

	tc.worker.config.LibraryMonitorDelaySeconds = config.MinLibraryMonitorDelaySeconds
	m := newMonitor(tc.worker)
	m.pathToLibrary[libDir] = 1

	require.NotNil(t, m.processEvent(tc.ctx, epubA, pendingEvent{Op: fsnotify.Create, LibraryID: 1}))
	require.NotNil(t, m.processEvent(tc.ctx, epubB, pendingEvent{Op: fsnotify.Create, LibraryID: 1}))
	require.Len(t, tc.listFiles(), 2)
	require.Len(t, tc.listBooks(), 2)

	// Remove the entire parent subtree from disk.
	require.NoError(t, os.RemoveAll(parentDir))

	results := m.processDirectoryEvent(tc.ctx, parentDir, pendingEvent{
		Op:          fsnotify.Remove,
		LibraryID:   1,
		IsDirectory: true,
	})
	assert.Len(t, results, 2)

	assert.Empty(t, tc.listFiles())
	assert.Empty(t, tc.listBooks())
}

func TestMonitor_ProcessEvent_DirectoryRemoveDoesNotMatchSiblingPrefix(t *testing.T) {
	t.Parallel()

	tc := newTestContext(t)
	libDir := t.TempDir()
	tc.createLibrary([]string{libDir})

	// Two sibling directories whose names share a prefix: "Author" and "Author Two".
	// Removing "Author" must not cascade into "Author Two".
	keepDir := testgen.CreateSubDir(t, libDir, "Author Two")
	goDir := testgen.CreateSubDir(t, libDir, "Author")
	keepEpub := testgen.GenerateEPUB(t, keepDir, "keep.epub", testgen.EPUBOptions{
		Title: "Keep", Authors: []string{"Keep"},
	})
	goEpub := testgen.GenerateEPUB(t, goDir, "go.epub", testgen.EPUBOptions{
		Title: "Go", Authors: []string{"Go"},
	})

	tc.worker.config.LibraryMonitorDelaySeconds = config.MinLibraryMonitorDelaySeconds
	m := newMonitor(tc.worker)
	m.pathToLibrary[libDir] = 1

	require.NotNil(t, m.processEvent(tc.ctx, keepEpub, pendingEvent{Op: fsnotify.Create, LibraryID: 1}))
	require.NotNil(t, m.processEvent(tc.ctx, goEpub, pendingEvent{Op: fsnotify.Create, LibraryID: 1}))
	require.Len(t, tc.listBooks(), 2)

	// Only remove the "Author" subtree from disk; "Author Two" stays intact.
	require.NoError(t, os.RemoveAll(goDir))

	results := m.processDirectoryEvent(tc.ctx, goDir, pendingEvent{
		Op:          fsnotify.Remove,
		LibraryID:   1,
		IsDirectory: true,
	})
	assert.Len(t, results, 1, "only files under the removed directory should be touched")

	remaining := tc.listFiles()
	require.Len(t, remaining, 1)
	assert.Equal(t, keepEpub, remaining[0].Filepath)
	assert.Len(t, tc.listBooks(), 1)
}

func TestMonitor_ProcessEvent_DirectoryRenameCleansOldRows(t *testing.T) {
	t.Parallel()

	tc := newTestContext(t)
	libDir := t.TempDir()
	tc.createLibrary([]string{libDir})

	// Seed a book in its folder.
	oldDir := testgen.CreateSubDir(t, libDir, "Old Name")
	epubPath := testgen.GenerateEPUB(t, oldDir, "book.epub", testgen.EPUBOptions{
		Title: "Renamed", Authors: []string{"Author"},
	})

	tc.worker.config.LibraryMonitorDelaySeconds = config.MinLibraryMonitorDelaySeconds
	m := newMonitor(tc.worker)
	m.pathToLibrary[libDir] = 1

	require.NotNil(t, m.processEvent(tc.ctx, epubPath, pendingEvent{Op: fsnotify.Create, LibraryID: 1}))
	require.Len(t, tc.listBooks(), 1)

	// Simulate the directory being renamed away on disk (move it to a new name).
	newDir := filepath.Join(libDir, "New Name")
	require.NoError(t, os.Rename(oldDir, newDir))

	// Fire the Rename event for the old directory path. The file no longer
	// exists at the old path, so scanInternal should delete the old rows.
	results := m.processDirectoryEvent(tc.ctx, oldDir, pendingEvent{
		Op:          fsnotify.Rename,
		LibraryID:   1,
		IsDirectory: true,
	})
	require.Len(t, results, 1)
	assert.True(t, results[0].FileDeleted)

	// The stale book row is gone. (The new book row is created by the
	// separate Create event on the new path, which is tested elsewhere.)
	assert.Empty(t, tc.listBooks())
	assert.Empty(t, tc.listFiles())
}

func TestMonitor_ProcessEvent_DirectoryRemoveWithMultipleFilesKeepsBookUntilLast(t *testing.T) {
	t.Parallel()

	tc := newTestContext(t)
	libDir := t.TempDir()
	tc.createLibrary([]string{libDir})

	// Two files inside the same book folder.
	bookDir := testgen.CreateSubDir(t, libDir, "Multi")
	epub1 := testgen.GenerateEPUB(t, bookDir, "one.epub", testgen.EPUBOptions{
		Title: "Multi", Authors: []string{"Multi"},
	})
	epub2 := testgen.GenerateEPUB(t, bookDir, "two.epub", testgen.EPUBOptions{
		Title: "Multi", Authors: []string{"Multi"},
	})

	tc.worker.config.LibraryMonitorDelaySeconds = config.MinLibraryMonitorDelaySeconds
	m := newMonitor(tc.worker)
	m.pathToLibrary[libDir] = 1

	require.NotNil(t, m.processEvent(tc.ctx, epub1, pendingEvent{Op: fsnotify.Create, LibraryID: 1}))
	require.NotNil(t, m.processEvent(tc.ctx, epub2, pendingEvent{Op: fsnotify.Create, LibraryID: 1}))
	require.Len(t, tc.listFiles(), 2)

	require.NoError(t, os.RemoveAll(bookDir))

	results := m.processDirectoryEvent(tc.ctx, bookDir, pendingEvent{
		Op:          fsnotify.Remove,
		LibraryID:   1,
		IsDirectory: true,
	})
	assert.Len(t, results, 2)

	assert.Empty(t, tc.listFiles())
	assert.Empty(t, tc.listBooks())
}

func TestMonitor_ProcessEvent_SkipsNewFileWithUnexpectedMime(t *testing.T) {
	t.Parallel()

	tc := newTestContext(t)
	libDir := t.TempDir()
	tc.createLibrary([]string{libDir})

	// An EPUB named .cbz parses as a CBZ, since any zip does, but detects
	// as application/epub+zip, which the library scan walker rejects for
	// .cbz. The monitor must apply the same rule so a file cannot be
	// rejected by one entry point and imported by the other.
	bookDir := testgen.CreateSubDir(t, libDir, "Not Quite A CBZ")
	src := testgen.GenerateEPUB(t, t.TempDir(), "book.epub", testgen.EPUBOptions{Title: "Misnamed"})
	cbzPath := filepath.Join(bookDir, "book.cbz")
	require.NoError(t, os.Rename(src, cbzPath))
	_, parseErr := cbz.Parse(cbzPath)
	require.NoError(t, parseErr, "test needs a file that parses but fails the mime check")
	_, expected, err := checkExpectedMimeType(cbzPath)
	require.NoError(t, err)
	require.False(t, expected, "test needs a file that fails the mime check")

	tc.worker.config.LibraryMonitorDelaySeconds = config.MinLibraryMonitorDelaySeconds
	m := newMonitor(tc.worker)
	m.pathToLibrary[libDir] = 1

	result := m.processEvent(tc.ctx, cbzPath, pendingEvent{
		Op:        fsnotify.Create,
		LibraryID: 1,
	})
	assert.Nil(t, result)
	assert.Empty(t, tc.listFiles(), "file with unexpected mime type must not be imported")
}

// The monitor imports an EPUB whose mimetype entry is not first and stored,
// as the library scan does.
func TestMonitor_ProcessEvent_ImportsNonConformingEPUB(t *testing.T) {
	t.Parallel()

	tc := newTestContext(t)
	libDir := t.TempDir()
	tc.createLibrary([]string{libDir})

	bookDir := testgen.CreateSubDir(t, libDir, "Loose EPUB")
	epubPath := writeNonConformingEPUB(t, bookDir, "book.epub", mimetypeDeflatedLast)

	tc.worker.config.LibraryMonitorDelaySeconds = config.MinLibraryMonitorDelaySeconds
	m := newMonitor(tc.worker)
	m.pathToLibrary[libDir] = 1

	m.processEvent(tc.ctx, epubPath, pendingEvent{
		Op:        fsnotify.Create,
		LibraryID: 1,
	})
	files := tc.listFiles()
	require.Len(t, files, 1)
	assert.Equal(t, models.FileTypeEPUB, files[0].FileType)
}

func TestMonitor_ProcessEvent_KnownFileReplacedWithBadContent_RecordsScanError(t *testing.T) {
	t.Parallel()

	tc := newTestContext(t)
	libDir := t.TempDir()
	tc.createLibrary([]string{libDir})

	bookDir := testgen.CreateSubDir(t, libDir, "Replaced Book")
	epubPath := testgen.GenerateEPUB(t, bookDir, "book.epub", testgen.EPUBOptions{
		Title:   "Replaced Later",
		Authors: []string{"Test Author"},
	})

	tc.worker.config.LibraryMonitorDelaySeconds = config.MinLibraryMonitorDelaySeconds
	m := newMonitor(tc.worker)
	m.pathToLibrary[libDir] = 1

	result := m.processEvent(tc.ctx, epubPath, pendingEvent{Op: fsnotify.Create, LibraryID: 1})
	require.NotNil(t, result)
	require.True(t, result.FileCreated)

	// Replace the tracked file via atomic rename with content that is not an
	// EPUB at all. Tools that write temp-then-rename produce a Create event
	// rather than a Write. The file is already in the library, so the mime
	// check must not apply (the scan walker skips it for known files too);
	// the file must be rescanned and flagged unreadable.
	tmp := filepath.Join(bookDir, "book.epub.tmp")
	require.NoError(t, os.WriteFile(tmp, []byte("definitely not a zip archive\n"), 0o644))
	require.NoError(t, os.Rename(tmp, epubPath))

	_ = m.processEvent(tc.ctx, epubPath, pendingEvent{Op: fsnotify.Create, LibraryID: 1})

	files := tc.listFiles()
	require.Len(t, files, 1)
	require.NotNil(t, files[0].ScanError, "known file replaced with unreadable content should be flagged")
}

func TestMonitor_UnwatchDir(t *testing.T) {
	t.Parallel()

	setup := func(t *testing.T) (m *Monitor, w *fakeDirWatcher, root, sub1, extras, sub2 string) {
		t.Helper()
		root, sub1, sub2 = makeWatchTree(t)
		extras = filepath.Join(sub1, "extras")
		require.NoError(t, os.MkdirAll(extras, 0755))
		m = newTestMonitor(t)
		m.pathToLibrary[root] = 1
		w = newFakeDirWatcher()
		_, err := m.watchLibraryPath(w, root)
		require.NoError(t, err)
		return m, w, root, sub1, extras, sub2
	}
	watched := func(w *fakeDirWatcher, paths ...string) []bool {
		out := make([]bool, len(paths))
		for i, p := range paths {
			out[i] = w.registered[p]
		}
		return out
	}

	t.Run("drops a renamed directory and its subdirectories", func(t *testing.T) {
		t.Parallel()
		m, w, root, sub1, extras, sub2 := setup(t)
		m.unwatchDir(w, sub1)
		assert.Equal(t, []bool{true, false, false, true}, watched(w, root, sub1, extras, sub2))
		assert.NotContains(t, m.watchedDirs, extras)
	})

	t.Run("drops subdirectories when fsnotify already dropped the directory", func(t *testing.T) {
		t.Parallel()
		m, w, _, sub1, extras, _ := setup(t)
		require.NoError(t, w.Remove(sub1)) // kqueue removes it before sending the event
		m.unwatchDir(w, sub1)
		assert.False(t, w.registered[extras])
	})

	t.Run("keeps a library path whose parent is not watched", func(t *testing.T) {
		t.Parallel()
		m, w, root, sub1, extras, sub2 := setup(t)
		m.unwatchDir(w, root)
		assert.Equal(t, []bool{true, true, true, true}, watched(w, root, sub1, extras, sub2))
	})

	t.Run("drops a library path nested in a watched directory", func(t *testing.T) {
		t.Parallel()
		m, w, root, sub1, extras, sub2 := setup(t)
		m.pathToLibrary[sub1] = 2
		m.unwatchDir(w, sub1)
		assert.Equal(t, []bool{true, false, false, true}, watched(w, root, sub1, extras, sub2))
	})

	t.Run("ignores paths it never watched", func(t *testing.T) {
		t.Parallel()
		m, w, root, sub1, extras, sub2 := setup(t)
		m.unwatchDir(w, filepath.Join(sub1, "book.epub"))
		assert.Equal(t, []bool{true, true, true, true}, watched(w, root, sub1, extras, sub2))
	})
}

// A directory can be named like a book file, as an unpacked EPUB is.
func TestMonitor_HandleEvent_UnwatchesDirectoryNamedLikeABook(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	dir := filepath.Join(root, "Title.epub")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "extras"), 0755))

	m := newTestMonitor(t)
	m.delay = time.Hour
	m.pathToLibrary[root] = 1
	defer func() {
		m.mu.Lock()
		if m.timer != nil {
			m.timer.Stop()
		}
		m.mu.Unlock()
	}()

	watcher, err := fsnotify.NewWatcher()
	require.NoError(t, err)
	defer watcher.Close()
	_, err = m.watchLibraryPath(watcher, root)
	require.NoError(t, err)

	m.handleEvent(watcher, fsnotify.Event{Name: dir, Op: fsnotify.Rename})

	assert.Equal(t, []string{root}, watcher.WatchList())
}

// A library path can be a symlink inside another library. When a directory
// above it reappears, the link is followed again as setupWatches follows it.
func TestMonitor_WatchCreatedDir_FollowsLibraryPathSymlinks(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	target := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(target, "extras"), 0755))
	group := filepath.Join(root, "group")
	require.NoError(t, os.MkdirAll(group, 0755))
	link := filepath.Join(group, "link")
	require.NoError(t, os.Symlink(target, link))

	m := newTestMonitor(t)
	m.pathToLibrary[root] = 1
	m.pathToLibrary[link] = 2
	w := newFakeDirWatcher()

	_, err := m.watchCreatedDir(w, group)
	require.NoError(t, err)

	assert.True(t, w.registered[group])
	assert.True(t, w.registered[link])
	assert.True(t, w.registered[filepath.Join(link, "extras")])
}

// A file two libraries read, as when both hold the same folder, is removed
// from the library whose watch saw it go, not the other.
func TestMonitor_ProcessEvent_DeleteRemovesFileOfItsLibrary(t *testing.T) {
	t.Parallel()

	tc := newTestContext(t)
	libDir := t.TempDir()
	tc.createLibrary([]string{libDir})
	other := &models.Library{Name: "Other", CoverAspectRatio: "book", LibraryPaths: []*models.LibraryPath{{Filepath: libDir}}}
	require.NoError(t, tc.libraryService.CreateLibrary(tc.ctx, other))

	bookDir := testgen.CreateSubDir(t, libDir, "Test Book")
	epubPath := testgen.GenerateEPUB(t, bookDir, "book.epub", testgen.EPUBOptions{Title: "Shared", Authors: []string{"Test Author"}})
	tc.worker.config.LibraryMonitorDelaySeconds = config.MinLibraryMonitorDelaySeconds
	m := newMonitor(tc.worker)
	for _, id := range []int{1, other.ID} {
		require.NotNil(t, m.processEvent(tc.ctx, epubPath, pendingEvent{Op: fsnotify.Create, LibraryID: id}))
	}
	require.Len(t, tc.listFiles(), 2)

	require.NoError(t, os.Remove(epubPath))
	result := m.processEvent(tc.ctx, epubPath, pendingEvent{Op: fsnotify.Remove, LibraryID: other.ID})
	require.NotNil(t, result)
	files := tc.listFiles()
	require.Len(t, files, 1)
	assert.Equal(t, 1, files[0].LibraryID, "the other library's File is kept")
}
