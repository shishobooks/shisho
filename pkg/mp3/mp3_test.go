package mp3_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParse_MapsTags(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := testgen.GenerateMP3(t, dir, "track.mp3", testgen.MP3Options{
		Title:     "Chapter One",
		Album:     "The Book",
		Artist:    "Jane Author",
		Composer:  "Nora Narrator; Ned Narrator",
		Genre:     "Fantasy",
		Date:      "2020-05-06",
		Publisher: "Big Press",
		Comment:   "A fine story.",
		Language:  "eng",
		Track:     "3/12",
		Disc:      "1/2",
	})

	meta, err := mp3.Parse(path)
	require.NoError(t, err)

	assert.Equal(t, models.DataSourceMP3Metadata, meta.DataSource)
	assert.Equal(t, "The Book", meta.Title)
	assert.Equal(t, "The Book", meta.Album)
	assert.Equal(t, "Chapter One", meta.TrackTitle)
	require.Len(t, meta.Authors, 1)
	assert.Equal(t, "Jane Author", meta.Authors[0].Name)
	assert.Empty(t, meta.Authors[0].Role)
	assert.Equal(t, []string{"Nora Narrator", "Ned Narrator"}, meta.Narrators)
	assert.Equal(t, []string{"Fantasy"}, meta.Genres)
	assert.Equal(t, "Big Press", meta.Publisher)
	assert.Equal(t, "A fine story.", meta.Description)
	require.NotNil(t, meta.ReleaseDate)
	assert.Equal(t, "2020-05-06", meta.ReleaseDate.Format("2006-01-02"))
	require.NotNil(t, meta.Language)
	assert.Equal(t, "en", *meta.Language)
	require.NotNil(t, meta.TrackNumber)
	assert.Equal(t, 3, *meta.TrackNumber)
	require.NotNil(t, meta.DiscNumber)
	assert.Equal(t, 1, *meta.DiscNumber)
	assert.Equal(t, "MP3", meta.Codec)
	assert.Empty(t, meta.Chapters)
	assert.Nil(t, meta.CoverData)
}

func TestParse_ID3v24(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := testgen.GenerateMP3(t, dir, "track.mp3", testgen.MP3Options{
		Title:        "Kapitel Eins",
		Album:        "Die Bücher",
		Artist:       "Jürgen Müller",
		Date:         "2019-11-02",
		Comment:      "Schön.",
		ID3v2Version: 4,
	})

	meta, err := mp3.Parse(path)
	require.NoError(t, err)

	assert.Equal(t, "Die Bücher", meta.Title)
	assert.Equal(t, "Kapitel Eins", meta.TrackTitle)
	require.Len(t, meta.Authors, 1)
	assert.Equal(t, "Jürgen Müller", meta.Authors[0].Name)
	assert.Equal(t, "Schön.", meta.Description)
	require.NotNil(t, meta.ReleaseDate)
	assert.Equal(t, "2019-11-02", meta.ReleaseDate.Format("2006-01-02"))
}

func TestParse_ID3v23NonLatinText(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// ffmpeg writes text Latin-1 can't hold as UTF-16 in ID3v2.3.
	path := testgen.GenerateMP3(t, dir, "track.mp3", testgen.MP3Options{
		Album:  "東京物語",
		Artist: "作者",
	})

	meta, err := mp3.Parse(path)
	require.NoError(t, err)

	assert.Equal(t, "東京物語", meta.Title)
	require.Len(t, meta.Authors, 1)
	assert.Equal(t, "作者", meta.Authors[0].Name)
}

func TestParse_AuthorsFallBackToAlbumArtist(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := testgen.GenerateMP3(t, dir, "track.mp3", testgen.MP3Options{
		Album:       "The Book",
		AlbumArtist: "Album Artist",
	})

	meta, err := mp3.Parse(path)
	require.NoError(t, err)

	require.Len(t, meta.Authors, 1)
	assert.Equal(t, "Album Artist", meta.Authors[0].Name)
}

func TestParse_ArtistWinsOverAlbumArtist(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := testgen.GenerateMP3(t, dir, "track.mp3", testgen.MP3Options{
		Artist:      "Track Artist",
		AlbumArtist: "Album Artist",
	})

	meta, err := mp3.Parse(path)
	require.NoError(t, err)

	require.Len(t, meta.Authors, 1)
	assert.Equal(t, "Track Artist", meta.Authors[0].Name)
}

func TestParse_TitleIsNotTrackTitle(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := testgen.GenerateMP3(t, dir, "track.mp3", testgen.MP3Options{
		Title: "Only A Track Title",
	})

	meta, err := mp3.Parse(path)
	require.NoError(t, err)

	assert.Empty(t, meta.Title, "Title comes from TALB only; the caller decides whether TIT2 names the book")
	assert.Empty(t, meta.Album)
	assert.Equal(t, "Only A Track Title", meta.TrackTitle)
	assert.Nil(t, meta.TrackNumber)
	assert.Nil(t, meta.DiscNumber)
}

func TestParse_Cover(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := testgen.GenerateMP3(t, dir, "track.mp3", testgen.MP3Options{
		Album:    "The Book",
		HasCover: true,
	})

	meta, err := mp3.Parse(path)
	require.NoError(t, err)

	assert.Equal(t, "image/png", meta.CoverMimeType)
	require.NotEmpty(t, meta.CoverData)
	assert.Equal(t, []byte{0x89, 'P', 'N', 'G'}, meta.CoverData[:4])
	assert.Equal(t, "The Book", meta.Title)
}

func TestParse_Chapters(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := testgen.GenerateMP3(t, dir, "track.mp3", testgen.MP3Options{
		Album:    "The Book",
		Duration: 3,
		Chapters: []testgen.M4BChapter{
			{Title: "Opening", Start: 0},
			{Title: "Middle", Start: 1.25},
			{Title: "End", Start: 2.5},
		},
	})

	meta, err := mp3.Parse(path)
	require.NoError(t, err)

	require.Len(t, meta.Chapters, 3)
	wantTitles := []string{"Opening", "Middle", "End"}
	wantStarts := []int64{0, 1250, 2500}
	for i, ch := range meta.Chapters {
		assert.Equal(t, wantTitles[i], ch.Title)
		require.NotNil(t, ch.StartTimestampMs)
		assert.Equal(t, wantStarts[i], *ch.StartTimestampMs)
	}
}

func TestParse_SeriesFromUserText(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := testgen.GenerateMP3(t, dir, "track.mp3", testgen.MP3Options{
		Series:     "The Saga",
		SeriesPart: "2.5",
		Grouping:   "Ignored Grouping #9",
	})

	meta, err := mp3.Parse(path)
	require.NoError(t, err)

	assert.Equal(t, "The Saga", meta.Series)
	require.NotNil(t, meta.SeriesNumber)
	assert.InDelta(t, 2.5, *meta.SeriesNumber, 0)
	assert.Nil(t, meta.SeriesNumberEnd)
}

func TestParse_SeriesFromGrouping(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := testgen.GenerateMP3(t, dir, "track.mp3", testgen.MP3Options{
		Grouping: "Dungeon Crawler Carl #7",
	})

	meta, err := mp3.Parse(path)
	require.NoError(t, err)

	assert.Equal(t, "Dungeon Crawler Carl", meta.Series)
	require.NotNil(t, meta.SeriesNumber)
	assert.InDelta(t, 7.0, *meta.SeriesNumber, 0)
}

func TestParse_AudioProperties(t *testing.T) {
	t.Parallel()

	// Without a Xing header the encoder's delay and padding count toward
	// the duration, a frame or two: the frame walk cases stay at 44.1 kHz,
	// where that is within the tolerance.
	tests := []struct {
		name string
		opts testgen.MP3Options
	}{
		{name: "CBR with Info header", opts: testgen.MP3Options{Duration: 2}},
		{name: "VBR with Xing header", opts: testgen.MP3Options{Duration: 3, VBR: true}},
		{name: "CBR without Xing header", opts: testgen.MP3Options{Duration: 2, NoXing: true}},
		{name: "VBR without Xing header", opts: testgen.MP3Options{Duration: 3, VBR: true, NoXing: true}},
		{name: "MPEG-2 stereo", opts: testgen.MP3Options{Duration: 2.5, SampleRate: 22050, Channels: 2}},
		{name: "MPEG-2.5", opts: testgen.MP3Options{Duration: 1.5, SampleRate: 8000}},
		{name: "48 kHz stereo VBR", opts: testgen.MP3Options{Duration: 2, SampleRate: 48000, Channels: 2, VBR: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := testgen.GenerateMP3(t, dir, "track.mp3", tt.opts)

			meta, err := mp3.Parse(path)
			require.NoError(t, err)

			wantRate := tt.opts.SampleRate
			if wantRate == 0 {
				wantRate = 44100
			}
			wantChannels := tt.opts.Channels
			if wantChannels == 0 {
				wantChannels = 1
			}
			assert.Equal(t, "MP3", meta.Codec)
			assert.Equal(t, wantRate, meta.SampleRateHz)
			assert.Equal(t, wantChannels, meta.Channels)
			want := time.Duration(tt.opts.Duration * float64(time.Second))
			assert.InDelta(t, want.Milliseconds(), meta.Duration.Milliseconds(), 50,
				"duration %s, want %s", meta.Duration, want)
			assert.Positive(t, meta.BitrateBps)
			assert.Less(t, meta.BitrateBps, 200_000)
		})
	}
}

func TestParse_LAMETagTrimsEncoderDelayAndPadding(t *testing.T) {
	t.Parallel()

	for _, vbr := range []bool{false, true} {
		dir := t.TempDir()
		path := testgen.GenerateMP3(t, dir, "track.mp3", testgen.MP3Options{Duration: 2, VBR: vbr})

		meta, err := mp3.Parse(path)
		require.NoError(t, err)

		// The LAME tag's delay and padding make the Xing frame count exact.
		assert.InDelta(t, 2000, meta.Duration.Milliseconds(), 1, "VBR %v: duration %s", vbr, meta.Duration)
	}
}

func TestParse_CBRBitrate(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := testgen.GenerateMP3(t, dir, "track.mp3", testgen.MP3Options{Duration: 3})

	meta, err := mp3.Parse(path)
	require.NoError(t, err)

	// testgen encodes CBR at 32 kbps; the average counts the Info frame.
	assert.InDelta(t, 32_000, meta.BitrateBps, 2_000)
}

func TestParse_ID3v1Only(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := testgen.GenerateMP3(t, dir, "track.mp3", testgen.MP3Options{
		Title:     "Old Track",
		Artist:    "Old Artist",
		Album:     "Old Album",
		Date:      "1999",
		Comment:   "old comment",
		Track:     "4",
		Genre:     "101", // Speech
		ID3v1Only: true,
		NoXing:    true,
		Duration:  2,
	})

	meta, err := mp3.Parse(path)
	require.NoError(t, err)

	assert.Equal(t, "Old Album", meta.Title)
	assert.Equal(t, "Old Album", meta.Album)
	assert.Equal(t, "Old Track", meta.TrackTitle)
	require.Len(t, meta.Authors, 1)
	assert.Equal(t, "Old Artist", meta.Authors[0].Name)
	assert.Equal(t, "old comment", meta.Description)
	assert.Equal(t, []string{"Speech"}, meta.Genres)
	require.NotNil(t, meta.ReleaseDate)
	assert.Equal(t, 1999, meta.ReleaseDate.Year())
	require.NotNil(t, meta.TrackNumber)
	assert.Equal(t, 4, *meta.TrackNumber)
	// The frame walk must stop before the ID3v1 tag.
	assert.InDelta(t, 2000, meta.Duration.Milliseconds(), 50)
}

func TestParse_NotAudio(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "garbage.mp3")
	garbage := make([]byte, 64<<10)
	for i := range garbage {
		garbage[i] = byte(i * 7)
	}
	require.NoError(t, os.WriteFile(path, garbage, 0600))

	_, err := mp3.Parse(path)
	require.ErrorIs(t, err, mp3.ErrNoAudio)
}

func TestParse_EmptyFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.mp3")
	require.NoError(t, os.WriteFile(path, nil, 0600))

	_, err := mp3.Parse(path)
	require.ErrorIs(t, err, mp3.ErrNoAudio)
}

func TestParseContext_Canceled(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := testgen.GenerateMP3(t, dir, "track.mp3", testgen.MP3Options{NoXing: true})

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := mp3.ParseContext(ctx, path)
	require.ErrorIs(t, err, context.Canceled)
}
