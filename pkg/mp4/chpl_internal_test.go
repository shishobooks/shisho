package mp4

import (
	"bytes"
	"os"
	"testing"
	"time"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ffmpegChpl generates an M4B with chapters, as ffmpeg writes one, and
// returns its chpl box.
func ffmpegChpl(t *testing.T, chapters []testgen.M4BChapter) []byte {
	t.Helper()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-chpl-*")
	data, err := os.ReadFile(testgen.GenerateM4B(t, dir, "src.m4b", testgen.M4BOptions{
		Duration: 10.0,
		Chapters: chapters,
	}))
	require.NoError(t, err)
	at := bytes.Index(data, []byte("chpl"))
	require.Positive(t, at, "ffmpeg wrote no chpl")
	size := int(data[at-4])<<24 | int(data[at-3])<<16 | int(data[at-2])<<8 | int(data[at-1])
	return data[at-4 : at-4+size]
}

// The chpl Shisho writes is laid out as ffmpeg writes it, so ffmpeg and the
// players built on it read its chapters.
func TestBuildChpl_MatchesFFmpeg(t *testing.T) {
	t.Parallel()
	want := ffmpegChpl(t, []testgen.M4BChapter{
		{Title: "Alpha", Start: 0},
		{Title: "Bravo", Start: 3.5},
	})
	got := buildChpl([]Chapter{
		{Title: "Alpha", Start: 0},
		{Title: "Bravo", Start: 3500 * time.Millisecond},
	})
	assert.Equal(t, want, got)
}

// A chpl as ffmpeg writes it, and as Shisho now does, reads back.
func TestReadNeroChapters_ReadsFFmpegsLayout(t *testing.T) {
	t.Parallel()
	chpl := ffmpegChpl(t, []testgen.M4BChapter{
		{Title: "Alpha", Start: 0},
		{Title: "Bravo", Start: 3.5},
	})
	moov := buildBox("moov", buildBox("udta", chpl))
	chapters, err := readNeroChapters(bytes.NewReader(moov))
	require.NoError(t, err)
	require.Len(t, chapters, 2)
	assert.Equal(t, "Bravo", chapters[1].Title)
	assert.Equal(t, 3500*time.Millisecond, chapters[1].Start)
}

// The layout Shisho used to write still reads.
func TestReadNeroChapters_ReadsShishosOldLayout(t *testing.T) {
	t.Parallel()
	content := []byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1}
	content = append(content, 0, 0, 0, 0, 0, 0, 0, 0, 5)
	content = append(content, "Alpha"...)
	moov := buildBox("moov", buildBox("udta", buildBox("chpl", content)))
	chapters, err := readNeroChapters(bytes.NewReader(moov))
	require.NoError(t, err)
	require.Len(t, chapters, 1)
	assert.Equal(t, "Alpha", chapters[0].Title)
}
