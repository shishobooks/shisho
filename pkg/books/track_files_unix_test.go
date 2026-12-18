//go:build unix

package books

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A Track that can't move puts back the Tracks already moved, and the File
// stays in its Book: it never ends up split across two folders.
func TestMoveFilesToBook_Organized_TrackThatCantMoveRollsBackEveryTrack(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root ignores folder permissions")
	}
	f := newOrganizedTrackFixture(t)
	file := setupTrackFile(t, f.db, f.source, models.FileTypeMP3,
		testTrack{"CD 1/01.mp3", "one"},
		testTrack{"CD 2/01.mp3", "two"},
	)
	before := trackPathsOf(t, f.db, file.ID)
	// Nothing can leave CD 2, so the second Track's move fails after the
	// first Track moved.
	locked := filepath.Join(f.source.Filepath, "CD 2")
	require.NoError(t, os.Chmod(locked, 0o555))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	_, err := f.svc.MoveFilesToBook(context.Background(), MoveFilesOptions{
		FileIDs: []int{file.ID}, TargetBookID: &f.target.ID, LibraryID: f.library.ID,
	})
	require.Error(t, err)

	for _, path := range before {
		assert.FileExists(t, path)
	}
	assert.Equal(t, before, trackPathsOf(t, f.db, file.ID))
	stored := storedFile(t, f.db, file.ID)
	assert.Equal(t, f.source.ID, stored.BookID)
	assert.Equal(t, before[0], stored.Filepath)
	entries, err := os.ReadDir(f.target.Filepath)
	require.NoError(t, err)
	assert.Empty(t, entries, "nothing is left in the target folder")
}
