package worker

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/stretchr/testify/require"
)

// Renaming a watched directory makes inotify queue the parent's MOVED_FROM
// and MOVED_TO before the directory's own MOVE_SELF, which fsnotify handles by
// removing the watch under the old path. If the monitor re-adds the new path
// before fsnotify reaches the MOVE_SELF, inotify returns the same watch
// descriptor, fsnotify keeps it under the old path, and the MOVE_SELF then
// removes it, leaving the renamed folder unwatched. A subfolder's watch keeps
// its old path the same way, so its events arrive under a path that no longer
// exists. Organize renames book folders, so this test drives that ordering on
// purpose.
func TestMonitor_RenamedDirectoryStaysWatched(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	oldDir := filepath.Join(root, "Title [B000000000]")
	newDir := filepath.Join(root, "[Author] Title")
	require.NoError(t, os.MkdirAll(filepath.Join(oldDir, "extras"), 0755))

	m := newTestMonitor(t)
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

	// Let fsnotify process the rest of the rename.
	drainUntilQuiet(watcher, 300*time.Millisecond)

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

func drainUntilQuiet(watcher *fsnotify.Watcher, quiet time.Duration) {
	for {
		select {
		case <-watcher.Events:
		case <-time.After(quiet):
			return
		}
	}
}
