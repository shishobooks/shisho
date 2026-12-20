package worker

import (
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Track number tags order Tracks without disc numbers, so a Prologue and an
// Epilogue play where their tags put them rather than where their names
// sort.
func TestScanTracks_OrderByTrackNumbersWithoutDiscs(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Tagged")
	for _, tr := range []struct{ name, track string }{
		{"Epilogue.mp3", "3/3"},
		{"Chapter 1.mp3", "2/3"},
		{"Prologue.mp3", "1/3"},
	} {
		testgen.GenerateMP3(t, dir, tr.name, testgen.MP3Options{Album: "Tagged", Track: tr.track, Duration: 1})
	}

	require.NoError(t, tc.runScan())

	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, []string{"Prologue.mp3", "Chapter 1.mp3", "Epilogue.mp3"}, trackNames(files[0]))
}
