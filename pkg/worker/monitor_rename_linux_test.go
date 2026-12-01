package worker

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/stretchr/testify/require"
)

// Organize renames book folders. This drives the event ordering unwatchDir
// describes, where the new path is re-added before fsnotify reads the old
// folder's MOVE_SELF.
func TestMonitor_RenamedDirectoryStaysWatched(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		libraryPath bool
	}{
		{name: "book folder"},
		// A library path nested in another library renames the same way.
		{name: "nested library path", libraryPath: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			testRenamedDirectoryStaysWatched(t, tc.libraryPath)
		})
	}
}

func testRenamedDirectoryStaysWatched(t *testing.T, libraryPath bool) {
	root := t.TempDir()
	oldDir := filepath.Join(root, "Title [B000000000]")
	newDir := filepath.Join(root, "[Author] Title")
	require.NoError(t, os.MkdirAll(filepath.Join(oldDir, "extras"), 0755))

	m := newTestMonitor(t)
	m.delay = time.Hour // the queued events must never reach processPendingEvents
	m.pathToLibrary[root] = 1
	if libraryPath {
		m.pathToLibrary[oldDir] = 2
	}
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

	require.NoError(t, os.Rename(oldDir, newDir))

	// fsnotify delivers the parent's Rename for the old path first.
	select {
	case ev := <-watcher.Events:
		require.Equal(t, oldDir, ev.Name)
		require.True(t, ev.Has(fsnotify.Rename), ev.Op.String())
		m.handleEvent(watcher, ev)
	case <-time.After(2 * time.Second):
		t.Fatal("no Rename event for the old directory")
	}

	// fsnotify is now blocked sending the Create for the new path and has not
	// processed the MOVE_SELF yet. Handle that Create first, as the monitor's
	// event loop can when it wins the race.
	m.handleEvent(watcher, fsnotify.Event{Name: newDir, Op: fsnotify.Create})

	// Let fsnotify process the rest of the rename. It has once the old path is
	// no longer watched, whether or not the monitor removed it first.
	waitUntilUnwatched(t, watcher, oldDir)

	for _, path := range []string{
		filepath.Join(newDir, "book.epub"),
		filepath.Join(newDir, "extras", "supplement.pdf"),
	} {
		require.NoError(t, os.WriteFile(path, []byte("test"), 0644))
		requireEventFor(t, watcher, path)
	}
}

func requireEventFor(t *testing.T, watcher *fsnotify.Watcher, path string) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-watcher.Events:
			if ev.Name == path {
				return
			}
		case <-deadline:
			t.Fatalf("no event for %s; watched: %v", path, watcher.WatchList())
		}
	}
}

func waitUntilUnwatched(t *testing.T, watcher *fsnotify.Watcher, path string) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for slices.Contains(watcher.WatchList(), path) {
		select {
		case <-watcher.Events:
		case <-time.After(10 * time.Millisecond):
		case <-deadline:
			t.Fatalf("%s is still watched", path)
		}
	}
}
