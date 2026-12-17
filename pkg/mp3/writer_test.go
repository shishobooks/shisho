package mp3_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/robinjoseph08/golib/pointerutil"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/mp3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeTagged writes tag's bytes and then audio to a file and returns its
// path.
func writeTagged(t *testing.T, tag []byte, audio []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "out.mp3")
	require.NoError(t, os.WriteFile(path, append(append([]byte{}, tag...), audio...), 0o600))
	return path
}

func TestTagEncode_RoundTrips(t *testing.T) {
	t.Parallel()
	cover := []byte("\x89PNG\r\n\x1a\nnot really a png")
	released := time.Date(2019, time.March, 7, 0, 0, 0, 0, time.UTC)
	tag := &mp3.Tag{
		Title:           "Chapter One",
		Album:           "The Book",
		Subtitle:        "A Subtitle",
		Artists:         []string{"Jane Author", "Joe Author"},
		Composers:       []string{"Nora Narrator"},
		Genres:          []string{"Fantasy", "Adventure"},
		Tags:            []string{"Dragons", "Audible Plus"},
		Description:     "A fine story.",
		Publisher:       "Big Press",
		URL:             "https://example.com/the-book?edition=2",
		Language:        "en",
		ReleaseDate:     &released,
		Series:          "The Saga",
		SeriesNumber:    pointerutil.Float64(2),
		SeriesNumberEnd: pointerutil.Float64(3),
		ASIN:            "B00TEST123",
		ISBN:            "9780141036144",
		Track:           3,
		TrackTotal:      12,
		Cover:           cover,
		CoverMimeType:   "image/png",
		Chapters: []mp3.Chapter{
			{Title: "Opening", Start: 0, End: 1500 * time.Millisecond},
			{Title: "Middle", Start: 1500 * time.Millisecond, End: 3 * time.Second},
		},
	}
	path := writeTagged(t, tag.Encode(), testgen.SilentMP3(80))

	meta, err := mp3.ParseContext(context.Background(), path)
	require.NoError(t, err)
	assert.Equal(t, "Chapter One", meta.TrackTitle)
	assert.Equal(t, "The Book", meta.Title)
	assert.Equal(t, []mediafile.ParsedAuthor{{Name: "Jane Author"}, {Name: "Joe Author"}}, meta.Authors)
	assert.Equal(t, []string{"Nora Narrator"}, meta.Narrators)
	assert.Equal(t, []string{"Fantasy", "Adventure"}, meta.Genres)
	assert.Equal(t, []string{"Dragons", "Audible Plus"}, meta.Tags)
	assert.Equal(t, "A fine story.", meta.Description)
	assert.Equal(t, "Big Press", meta.Publisher)
	assert.Equal(t, "https://example.com/the-book?edition=2", meta.URL)
	require.NotNil(t, meta.Language)
	assert.Equal(t, "en", *meta.Language)
	require.NotNil(t, meta.ReleaseDate)
	assert.Equal(t, "2019-03-07", meta.ReleaseDate.Format(time.DateOnly))
	assert.Equal(t, "The Saga", meta.Series)
	assert.Equal(t, pointerutil.Float64(2), meta.SeriesNumber)
	assert.Equal(t, pointerutil.Float64(3), meta.SeriesNumberEnd)
	assert.ElementsMatch(t, []mediafile.ParsedIdentifier{
		{Type: "asin", Value: "B00TEST123"},
		{Type: "isbn_13", Value: "9780141036144"},
	}, meta.Identifiers)
	assert.Equal(t, pointerutil.Int(3), meta.TrackNumber)
	assert.Equal(t, cover, meta.CoverData)
	assert.Equal(t, "image/png", meta.CoverMimeType)
	require.Len(t, meta.Chapters, 2)
	assert.Equal(t, "Opening", meta.Chapters[0].Title)
	assert.Equal(t, int64(0), *meta.Chapters[0].StartTimestampMs)
	assert.Equal(t, "Middle", meta.Chapters[1].Title)
	assert.Equal(t, int64(1500), *meta.Chapters[1].StartTimestampMs)
}

func TestTagEncode_NonLatinText(t *testing.T) {
	t.Parallel()
	tag := &mp3.Tag{
		Title:     "第一章",
		Album:     "Der Bücherwurm – Ein Märchen",
		Artists:   []string{"村上春樹"},
		Composers: []string{"Zoë Narrator"},
		Chapters:  []mp3.Chapter{{Title: "Пролог", End: time.Second}},
	}
	path := writeTagged(t, tag.Encode(), testgen.SilentMP3(40))

	meta, err := mp3.ParseContext(context.Background(), path)
	require.NoError(t, err)
	assert.Equal(t, "第一章", meta.TrackTitle)
	assert.Equal(t, "Der Bücherwurm – Ein Märchen", meta.Title)
	assert.Equal(t, []mediafile.ParsedAuthor{{Name: "村上春樹"}}, meta.Authors)
	assert.Equal(t, []string{"Zoë Narrator"}, meta.Narrators)
	require.Len(t, meta.Chapters, 1)
	assert.Equal(t, "Пролог", meta.Chapters[0].Title)
}

// A table of contents lists at most 255 entries, so a longer book's
// chapters go in tables under the top-level one, in order.
func TestTagEncode_MoreThan255Chapters(t *testing.T) {
	t.Parallel()
	tag := &mp3.Tag{Title: "Long"}
	for i := range 600 {
		tag.Chapters = append(tag.Chapters, mp3.Chapter{
			Title: fmt.Sprintf("Chapter %d", i+1),
			Start: time.Duration(i) * time.Second,
			End:   time.Duration(i+1) * time.Second,
		})
	}
	path := writeTagged(t, tag.Encode(), testgen.SilentMP3(40))

	meta, err := mp3.ParseContext(context.Background(), path)
	require.NoError(t, err)
	require.Len(t, meta.Chapters, 600)
	for i, ch := range meta.Chapters {
		assert.Equal(t, fmt.Sprintf("Chapter %d", i+1), ch.Title)
		assert.Equal(t, int64(i)*1000, *ch.StartTimestampMs)
	}
}

// However many chapters there are, every table of contents says how many
// entries it has, and the top-level one leads to every chapter in order.
func TestTagEncode_TablesOfContentsReachEveryChapter(t *testing.T) {
	t.Parallel()
	for _, count := range []int{1, 255, 256, 255*255 + 1} {
		t.Run(strconv.Itoa(count), func(t *testing.T) {
			t.Parallel()
			tag := &mp3.Tag{Chapters: make([]mp3.Chapter, count)}
			tables, top := tocTables(t, tag.Encode())
			require.Len(t, top, 1, "one table is top-level")

			var reached []string
			var walk func(id string)
			walk = func(id string) {
				children, isTable := tables[id]
				if !isTable {
					reached = append(reached, id)
					return
				}
				for _, child := range children {
					walk(child)
				}
			}
			walk(top[0])
			require.Len(t, reached, count)
			for i, id := range reached {
				if want := "chp" + strconv.Itoa(i); id != want {
					t.Fatalf("chapter %d is %s", i, id)
				}
			}
		})
	}
}

// tocTables reads a tag's CTOC frames: each table's entries by its ID, and
// the IDs of the top-level ones.
func tocTables(t *testing.T, tag []byte) (tables map[string][]string, top []string) {
	t.Helper()
	tables = map[string][]string{}
	for rest := tag[10:]; len(rest) >= 10; {
		size := int(binary.BigEndian.Uint32(rest[4:8]))
		id, body := string(rest[:4]), rest[10:10+size]
		rest = rest[10+size:]
		if id != "CTOC" {
			continue
		}
		name, body, ok := bytes.Cut(body, []byte{0})
		require.True(t, ok)
		flags, count := body[0], int(body[1])
		var children []string
		for body = body[2:]; len(body) > 0; {
			var child []byte
			child, body, ok = bytes.Cut(body, []byte{0})
			require.True(t, ok)
			children = append(children, string(child))
		}
		require.Equal(t, len(children), count, "table %s's entry count", name) //nolint:testifylint // Len would print every entry
		tables[string(name)] = children
		if flags&0x02 != 0 {
			top = append(top, string(name))
		}
	}
	return tables, top
}

// ID3's link frames hold Latin-1 alone, and a link ASCII, so anything else is
// percent-encoded as a browser sends it.
func TestTagEncode_EscapesTheURL(t *testing.T) {
	t.Parallel()
	path := writeTagged(t, (&mp3.Tag{URL: "https://example.com/Märchen/本 1%20"}).Encode(), testgen.SilentMP3(40))

	meta, err := mp3.ParseContext(context.Background(), path)
	require.NoError(t, err)
	assert.Equal(t, "https://example.com/M%C3%A4rchen/%E6%9C%AC%201%20", meta.URL)
}

func TestTagEncode_EmptyFieldsWriteNoFrames(t *testing.T) {
	t.Parallel()
	path := writeTagged(t, (&mp3.Tag{Title: "Only a Title"}).Encode(), testgen.SilentMP3(40))

	meta, err := mp3.ParseContext(context.Background(), path)
	require.NoError(t, err)
	assert.Equal(t, "Only a Title", meta.TrackTitle)
	assert.Empty(t, meta.Title)
	assert.Empty(t, meta.URL)
	assert.Empty(t, meta.Authors)
	assert.Empty(t, meta.Chapters)
	assert.Nil(t, meta.CoverData)
	assert.Nil(t, meta.TrackNumber)
}

func TestReadLayout_FindsTheAudioBetweenTags(t *testing.T) {
	t.Parallel()
	audio := testgen.SilentMP3(40)
	oldTag := (&mp3.Tag{Title: "Old"}).Encode()
	id3v1 := make([]byte, 128)
	copy(id3v1, "TAGOld v1 title")
	data := append(append(append([]byte{}, oldTag...), audio...), id3v1...)

	layout, err := mp3.ReadLayout(context.Background(), bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	assert.Equal(t, int64(len(oldTag)), layout.AudioStart)
	assert.Equal(t, int64(len(oldTag)+len(audio)), layout.AudioEnd)
	assert.Equal(t, "Old", layout.Metadata.TrackTitle)
}

func TestReadLayout_RefusesWhatIsNotMP3(t *testing.T) {
	t.Parallel()
	data := bytes.Repeat([]byte("not an mp3 "), 100)
	_, err := mp3.ReadLayout(context.Background(), bytes.NewReader(data), int64(len(data)))
	require.ErrorIs(t, err, mp3.ErrNoAudio)
}
