package fileutils

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeTrack(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func readTrack(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

func TestGenerateOrganizedTrackFileName(t *testing.T) {
	t.Parallel()
	opts := OrganizedNameOptions{Title: "The Title", NarratorNames: []string{"Nan Narrator"}, FileType: models.FileTypeMP3}

	assert.Equal(t, "The Title {Nan Narrator} - 01.mp3", GenerateOrganizedTrackFileName(opts, "/x/CD1/a.mp3", 1, 9))
	assert.Equal(t, "The Title {Nan Narrator} - 09.mp3", GenerateOrganizedTrackFileName(opts, "/x/a.mp3", 9, 9))
	assert.Equal(t, "The Title {Nan Narrator} - 007.mp3", GenerateOrganizedTrackFileName(opts, "/x/a.mp3", 7, 120), "padded to the Track count")
	assert.Equal(t, "The Title {Nan Narrator} - 02.m4a", GenerateOrganizedTrackFileName(opts, "/x/Part 2.m4a", 2, 2), "an M4A Track keeps its own extension")

	opts.NarratorNames = nil
	assert.Equal(t, "The Title - 03.mp3", GenerateOrganizedTrackFileName(opts, "/x/a.mp3", 3, 4))
}

// Tracks in disc folders land directly in the Book folder in play order,
// and a name another file holds gets a numbered suffix.
func TestPlanOrganizedTrackPaths(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "CD1", "01.mp3"), filepath.Join(dir, "CD2", "01.mp3")}
	opts := OrganizedNameOptions{Title: "Book", FileType: models.FileTypeMP3}
	// Someone else's file sits where the second Track would go.
	writeTrack(t, filepath.Join(dir, "Book - 02.mp3"), "other")

	got := PlanOrganizedTrackPaths(paths, dir, opts)

	assert.Equal(t, []string{filepath.Join(dir, "Book - 01.mp3"), filepath.Join(dir, "Book - 02 (1).mp3")}, got)
}

// A Track already at another Track's organized name doesn't push that Track
// to a numbered suffix: the File's own Tracks never block each other.
func TestPlanOrganizedTrackPaths_OwnTracksDontBlock(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	paths := []string{filepath.Join(dir, "Book - 02.mp3"), filepath.Join(dir, "Book - 01.mp3")}
	for _, p := range paths {
		writeTrack(t, p, filepath.Base(p))
	}
	claimed := func(path string) bool { return path == filepath.Join(dir, "Book - 01.mp3") }
	opts := OrganizedNameOptions{Title: "Book", FileType: models.FileTypeMP3}

	assert.Equal(t, []string{filepath.Join(dir, "Book - 01.mp3"), filepath.Join(dir, "Book - 02.mp3")}, PlanOrganizedTrackPaths(paths, dir, opts))

	opts.Claimed = claimed
	assert.Equal(t, []string{filepath.Join(dir, "Book - 01 (1).mp3"), filepath.Join(dir, "Book - 02.mp3")}, PlanOrganizedTrackPaths(paths, dir, opts),
		"a path another record claims is still taken")
}

// Tracks that swap names go through temporary names, so neither overwrites
// the other, and the first Track's cover and file Sidecar follow it.
func TestMoveTracks_SwapsAndCarriesFirstTracksFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, b := filepath.Join(dir, "Book - 02.mp3"), filepath.Join(dir, "Book - 01.mp3")
	writeTrack(t, a, "first")
	writeTrack(t, b, "second")
	writeTrack(t, a+".cover.jpg", "cover")
	writeTrack(t, a+".metadata.json", "{}")

	undo, err := MoveTracks([]string{a, b}, []string{b, a}, false)
	require.NoError(t, err)

	assert.Equal(t, "first", readTrack(t, b))
	assert.Equal(t, "second", readTrack(t, a))
	assert.Equal(t, "cover", readTrack(t, b+".cover.jpg"))
	assert.Equal(t, "{}", readTrack(t, b+".metadata.json"))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 4, "no temporary file is left behind")

	require.NoError(t, undo())
	assert.Equal(t, "first", readTrack(t, a))
	assert.Equal(t, "second", readTrack(t, b))
	assert.Equal(t, "cover", readTrack(t, a+".cover.jpg"))
	assert.Equal(t, "{}", readTrack(t, a+".metadata.json"))
}

// A move that fails part way puts back every Track it already moved, so a
// File never ends up split across two folders.
func TestMoveTracks_FailureUndoesEveryMove(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	from := []string{filepath.Join(dir, "CD1", "01.mp3"), filepath.Join(dir, "CD2", "01.mp3")}
	writeTrack(t, from[0], "one")
	writeTrack(t, from[0]+".cover.png", "cover")
	target := filepath.Join(dir, "Book")
	to := []string{filepath.Join(target, "Book - 01.mp3"), filepath.Join(target, "Book - 02.mp3")}
	// The second Track is gone, so its move fails.

	_, err := MoveTracks(from, to, false)
	require.Error(t, err)

	assert.Equal(t, "one", readTrack(t, from[0]))
	assert.Equal(t, "cover", readTrack(t, from[0]+".cover.png"))
	_, statErr := os.Stat(to[0])
	assert.True(t, os.IsNotExist(statErr))
	_, statErr = os.Stat(target)
	assert.True(t, os.IsNotExist(statErr), "the folder the move made is removed again")
}

// A destination something else took since the plan fails the move instead
// of being replaced, and every Track goes back.
func TestMoveTracks_NeverReplacesAFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.mp3"), filepath.Join(dir, "b.mp3")
	writeTrack(t, a, "A")
	writeTrack(t, b, "B")
	dest := filepath.Join(dir, "Book")
	taken := filepath.Join(dest, "T - 02.mp3")
	writeTrack(t, taken, "someone else's")

	_, err := MoveTracks([]string{a, b}, []string{filepath.Join(dest, "T - 01.mp3"), taken}, false)
	require.Error(t, err)

	assert.Equal(t, "A", readTrack(t, a))
	assert.Equal(t, "B", readTrack(t, b))
	assert.Equal(t, "someone else's", readTrack(t, taken))
	assert.NoFileExists(t, filepath.Join(dest, "T - 01.mp3"))
}

// When the first Track's Sidecar can't follow it, the cover that already
// did goes back with the Tracks, and a folder the move made goes only once
// it is empty.
func TestMoveTracks_PartlyMovedCoverGoesBack(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.mp3"), filepath.Join(dir, "b.mp3")
	writeTrack(t, a, "A")
	writeTrack(t, b, "B")
	writeTrack(t, a+".cover.jpg", "cover")
	writeTrack(t, a+".metadata.json", "{}")
	dest := filepath.Join(dir, "New", "Book")
	first := filepath.Join(dest, "T - 01.mp3")
	// A folder in the Sidecar's way.
	writeTrack(t, filepath.Join(first+".metadata.json", "keep.txt"), "x")

	_, err := MoveTracks([]string{a, b}, []string{first, filepath.Join(dest, "T - 02.mp3")}, false)
	require.Error(t, err)

	assert.Equal(t, "A", readTrack(t, a))
	assert.Equal(t, "B", readTrack(t, b))
	assert.Equal(t, "cover", readTrack(t, a+".cover.jpg"))
	assert.Equal(t, "{}", readTrack(t, a+".metadata.json"))
	assert.NoFileExists(t, first+".cover.jpg")
	assert.Equal(t, "x", readTrack(t, filepath.Join(first+".metadata.json", "keep.txt")), "what didn't come from the move stays")
}

func TestMoveTracks_UndoPutsBackWhatItCan(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.mp3"), filepath.Join(dir, "b.mp3")
	writeTrack(t, a, "A")
	writeTrack(t, b, "B")
	dest := filepath.Join(dir, "New", "Book")
	first, second := filepath.Join(dest, "T - 01.mp3"), filepath.Join(dest, "T - 02.mp3")

	undo, err := MoveTracks([]string{a, b}, []string{first, second}, false)
	require.NoError(t, err)
	// Something takes the second Track's old name, and a file arrives in
	// the folder the move made.
	writeTrack(t, b, "newcomer")
	writeTrack(t, filepath.Join(dir, "New", "later.txt"), "later")

	require.Error(t, undo())

	assert.Equal(t, "A", readTrack(t, a), "a Track that can go back does, past one that can't")
	assert.Equal(t, "newcomer", readTrack(t, b))
	assert.Equal(t, "B", readTrack(t, second), "the Track that couldn't go back stays where it is")
	assert.Equal(t, "later", readTrack(t, filepath.Join(dir, "New", "later.txt")), "a folder that still holds files stays")
}
