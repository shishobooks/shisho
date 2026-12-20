package worker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/sidecar"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A Scan of a library with Organize file structure on renames a multi-Track
// File's Tracks `Title {Narrator} - NN` in play order, padded to the Track
// count, straight into the Book folder. The disc folders they came from are
// flattened and removed once empty, and the cover and per-file Sidecar take
// the first Track's new name.
func TestScanTracks_OrganizeFlattensDiscFolders(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibraryWithOptions([]string{libraryPath}, true)
	bookDir := testgen.CreateSubDir(t, libraryPath, "Disc Book")
	cd1 := testgen.CreateSubDir(t, bookDir, "CD1")
	cd2 := testgen.CreateSubDir(t, bookDir, "CD2")
	common := testgen.MP3Options{Album: "Disc Book", Artist: "Ann Author", Composer: "Nia Narrator", Duration: 1}
	for _, tr := range []struct {
		dir, name, disc, track string
	}{
		{cd1, "01.mp3", "1/2", "1/2"},
		{cd1, "02.mp3", "1/2", "2/2"},
		{cd2, "01.mp3", "2/2", "1/1"},
	} {
		opts := common
		opts.Disc = tr.disc
		opts.Track = tr.track
		opts.HasCover = tr.dir == cd1 && tr.name == "01.mp3"
		testgen.GenerateMP3(t, tr.dir, tr.name, opts)
	}

	require.NoError(t, tc.runScan())

	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	file := files[0]
	folder := filepath.Join(libraryPath, "[Ann Author] Disc Book")
	want := []string{
		filepath.Join(folder, "Disc Book {Nia Narrator} - 01.mp3"),
		filepath.Join(folder, "Disc Book {Nia Narrator} - 02.mp3"),
		filepath.Join(folder, "Disc Book {Nia Narrator} - 03.mp3"),
	}
	assert.Equal(t, want, models.TrackPaths(file.Tracks))
	assert.Equal(t, want[0], file.Filepath)
	for _, p := range want {
		assert.FileExists(t, p)
	}

	// Nothing is left in a disc folder, or in the folder the Book came from.
	entries, err := os.ReadDir(folder)
	require.NoError(t, err)
	for _, e := range entries {
		assert.False(t, e.IsDir(), "the Book folder holds no folders, found %s", e.Name())
	}
	assert.NoDirExists(t, filepath.Join(folder, "CD1"))
	assert.NoDirExists(t, filepath.Join(folder, "CD2"))
	assert.NoDirExists(t, cd1)
	assert.NoDirExists(t, cd2)
	assert.NoDirExists(t, bookDir)

	require.NotNil(t, file.CoverImageFilename)
	assert.Equal(t, filepath.Base(want[0])+".cover.png", *file.CoverImageFilename)
	assert.FileExists(t, filepath.Join(folder, *file.CoverImageFilename))
	assert.FileExists(t, sidecar.FileSidecarPath(want[0]))
}

// With Organize file structure off, a multi-Track File's extracted cover and
// per-file Sidecar are named after its first Track, and the next Scan renames
// them when another Track becomes first: one added that sorts first, the
// first one removed, or the first one renamed.
func TestScanTracks_CoverAndSidecarFollowTheFirstTrack(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Plain Book")
	gen := func(name, track string, cover bool) {
		testgen.GenerateMP3(t, dir, name, testgen.MP3Options{Album: "Plain Book", Disc: "1", Track: track, Duration: 1, HasCover: cover})
	}
	// Only this Track holds a cover, so the cover a later Scan names after
	// another Track is this one's, moved, not one read from that Track.
	gen("02.mp3", "2", true)
	gen("03.mp3", "3", false)

	// assertNamedAfter checks the File's first Track is first, and that its
	// cover and Sidecar are named after it and nothing is left under another
	// Track's name.
	assertNamedAfter := func(t *testing.T, first string, others ...string) {
		t.Helper()
		files := tc.mainAudioFiles()
		require.Len(t, files, 1)
		file := files[0]
		require.NotEmpty(t, file.Tracks)
		assert.Equal(t, first, filepath.Base(file.Tracks[0].Filepath))
		assert.Equal(t, filepath.Join(dir, first), file.Filepath)
		require.NotNil(t, file.CoverImageFilename)
		assert.Equal(t, first+".cover.png", *file.CoverImageFilename)
		assert.FileExists(t, filepath.Join(dir, first+".cover.png"))
		assert.FileExists(t, sidecar.FileSidecarPath(filepath.Join(dir, first)))
		for _, other := range others {
			assert.NoFileExists(t, filepath.Join(dir, other+".cover.png"))
			assert.NoFileExists(t, sidecar.FileSidecarPath(filepath.Join(dir, other)))
		}
	}

	require.NoError(t, tc.runScan())
	assertNamedAfter(t, "02.mp3", "03.mp3")

	// A Track that sorts first is added.
	gen("01.mp3", "1", false)
	require.NoError(t, tc.runScan())
	assertNamedAfter(t, "01.mp3", "02.mp3", "03.mp3")

	// The first Track is removed.
	require.NoError(t, os.Remove(filepath.Join(dir, "01.mp3")))
	require.NoError(t, tc.runScan())
	assertNamedAfter(t, "02.mp3", "01.mp3", "03.mp3")

	// The first Track is renamed.
	require.NoError(t, os.Rename(filepath.Join(dir, "02.mp3"), filepath.Join(dir, "02 Opening.mp3")))
	require.NoError(t, tc.runScan())
	assertNamedAfter(t, "02 Opening.mp3", "02.mp3", "03.mp3")
}
