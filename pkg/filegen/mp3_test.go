package filegen_test

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/robinjoseph08/golib/pointerutil"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/filegen"
	"github.com/shishobooks/shisho/pkg/filegen/filegentest"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeSourceMP3 writes an MP3 of frames silent frames to dir/name, tagged
// with tag when it isn't nil, and returns its path and its audio's bytes.
func writeSourceMP3(t *testing.T, dir, name string, tag *mp3.Tag, frames int) (string, []byte) {
	t.Helper()
	audio := testgen.SilentMP3(frames)
	var data []byte
	if tag != nil {
		data = append(data, tag.Encode()...)
	}
	data = append(data, audio...)
	path := filepath.Join(dir, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, data, 0o600))
	return path, audio
}

// audioAfterTag returns what follows an MP3's ID3v2 tag.
func audioAfterTag(t *testing.T, data []byte) []byte {
	t.Helper()
	layout, err := mp3.ReadLayout(context.Background(), bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	return data[layout.AudioStart:layout.AudioEnd]
}

func parseMP3Bytes(t *testing.T, data []byte) *mediafile.ParsedMetadata {
	t.Helper()
	meta, err := mp3.ParseContext(context.Background(), writeOutput(t, "out.mp3", data))
	require.NoError(t, err)
	return meta
}

func mp3Book() *models.Book {
	return &models.Book{
		Title:       "New Title",
		Subtitle:    pointerutil.String("New Subtitle"),
		Description: pointerutil.String("New description."),
		Authors: []*models.Author{
			{SortOrder: 2, Person: &models.Person{Name: "Second Author"}},
			{SortOrder: 1, Person: &models.Person{Name: "First Author"}},
		},
		BookSeries: []*models.BookSeries{{SeriesNumber: pointerutil.Float64(3), Series: &models.Series{Name: "The Saga"}}},
		BookGenres: []*models.BookGenre{{Genre: &models.Genre{Name: "Fantasy"}}},
		BookTags:   []*models.BookTag{{Tag: &models.Tag{Name: "Dragons"}}},
	}
}

func TestMP3Generator_Conformance(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// Large enough that finding the first frame reads well under half.
	srcPath, audio := writeSourceMP3(t, dir, "source.mp3", &mp3.Tag{
		Title:   "Original Title",
		Album:   "Original Album",
		Artists: []string{"Original Author"},
		Genres:  []string{"Source Genre"},
	}, 8000)
	cover := coverPNG(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "source.mp3.cover.png"), cover, 0o600))

	start, second := int64(0), int64(60000)
	duration := 200.0
	released := time.Date(2018, time.June, 2, 0, 0, 0, 0, time.UTC)
	file := &models.File{
		FileType:                 models.FileTypeMP3,
		FileRole:                 models.FileRoleMain,
		Filepath:                 srcPath,
		AudiobookDurationSeconds: &duration,
		CoverImageFilename:       pointerutil.String("source.mp3.cover.png"),
		CoverMimeType:            pointerutil.String("image/png"),
		ReleaseDate:              &released,
		Publisher:                &models.Publisher{Name: "New Press"},
		URL:                      pointerutil.String("https://example.com/new"),
		Narrators:                []*models.Narrator{{Person: &models.Person{Name: "New Narrator"}}},
		Identifiers:              []*models.FileIdentifier{{Type: "asin", Value: "B00NEW1234"}},
		Chapters: []*models.Chapter{
			{Title: "Edited Two", SortOrder: 1, StartTimestampMs: &second},
			{Title: "Edited One", SortOrder: 0, StartTimestampMs: &start},
		},
		Tracks: []*models.FileTrack{{SortOrder: 1, Filepath: srcPath, DurationSeconds: duration}},
	}

	gen, err := filegen.GetGenerator(models.FileTypeMP3)
	require.NoError(t, err)
	sg, ok := gen.(filegen.StreamGenerator)
	require.True(t, ok, "the MP3 generator streams")

	filegentest.Run(t, filegentest.Case{
		Generator: sg,
		Source:    srcPath,
		Book:      mp3Book(),
		File:      file,
		Broken:    brokenSource(t),
		Check: func(t *testing.T, output []byte) {
			assert.Equal(t, audio, audioAfterTag(t, output), "the audio frames are copied untouched")
			meta := parseMP3Bytes(t, output)
			assert.Equal(t, "New Title", meta.Title)
			assert.Equal(t, "New Title", meta.TrackTitle)
			assert.Equal(t, []mediafile.ParsedAuthor{{Name: "First Author"}, {Name: "Second Author"}}, meta.Authors)
			assert.Equal(t, []string{"New Narrator"}, meta.Narrators)
			assert.Equal(t, "The Saga", meta.Series)
			assert.Equal(t, pointerutil.Float64(3), meta.SeriesNumber)
			assert.Equal(t, []string{"Fantasy"}, meta.Genres)
			assert.Equal(t, []string{"Dragons"}, meta.Tags)
			assert.Equal(t, "New description.", meta.Description)
			assert.Equal(t, "New Press", meta.Publisher)
			assert.Equal(t, "https://example.com/new", meta.URL)
			require.NotNil(t, meta.ReleaseDate)
			assert.Equal(t, "2018-06-02", meta.ReleaseDate.Format(time.DateOnly))
			assert.Equal(t, []mediafile.ParsedIdentifier{{Type: "asin", Value: "B00NEW1234"}}, meta.Identifiers)
			assert.Equal(t, cover, meta.CoverData)
			require.Len(t, meta.Chapters, 2)
			assert.Equal(t, "Edited One", meta.Chapters[0].Title)
			assert.Equal(t, int64(0), *meta.Chapters[0].StartTimestampMs)
			assert.Equal(t, "Edited Two", meta.Chapters[1].Title)
			assert.Equal(t, int64(60000), *meta.Chapters[1].StartTimestampMs)
		},
	})
}

// What Shisho doesn't have, the source's tag still gives: its chapters,
// cover and genres stay.
func TestMP3Generator_KeepsTheSourcesOwnWhereShishoHasNone(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cover := coverPNG(t)
	srcPath, _ := writeSourceMP3(t, dir, "source.mp3", &mp3.Tag{
		Title:         "Original Title",
		Genres:        []string{"Source Genre"},
		Cover:         cover,
		CoverMimeType: "image/png",
		Chapters:      []mp3.Chapter{{Title: "Source Chapter", End: time.Second}},
	}, 100)
	file := &models.File{FileType: models.FileTypeMP3, FileRole: models.FileRoleMain, Filepath: srcPath}

	output := generateToBytes(t, models.FileTypeMP3, srcPath, &models.Book{Title: "New Title"}, file)
	meta := parseMP3Bytes(t, output)
	assert.Equal(t, "New Title", meta.Title)
	assert.Equal(t, []string{"Source Genre"}, meta.Genres)
	assert.Equal(t, cover, meta.CoverData)
	require.Len(t, meta.Chapters, 1)
	assert.Equal(t, "Source Chapter", meta.Chapters[0].Title)
}

// Chapters the user deleted stay out of a download, though the source still
// holds its own.
func TestMP3Generator_ClearedChaptersStayCleared(t *testing.T) {
	t.Parallel()
	srcPath, _ := writeSourceMP3(t, t.TempDir(), "source.mp3", &mp3.Tag{
		Chapters: []mp3.Chapter{{Title: "Source Chapter", End: time.Second}},
	}, 100)
	file := &models.File{
		FileType: models.FileTypeMP3, FileRole: models.FileRoleMain, Filepath: srcPath,
		ChapterSource: pointerutil.String(models.DataSourceManual),
	}

	meta := parseMP3Bytes(t, generateToBytes(t, models.FileTypeMP3, srcPath, &models.Book{Title: "New Title"}, file))
	assert.Empty(t, meta.Chapters)
}

// People, publishing details and identifiers come from Shisho alone, so ones
// the user removed don't come back from the source's tag.
func TestMP3Generator_PeopleAndPublishingComeOnlyFromShisho(t *testing.T) {
	t.Parallel()
	released := time.Date(2018, time.June, 2, 0, 0, 0, 0, time.UTC)
	srcPath, _ := writeSourceMP3(t, t.TempDir(), "source.mp3", &mp3.Tag{
		Title: "Original", Artists: []string{"Old Author"}, Composers: []string{"Old Narrator"},
		Publisher: "Old Press", ReleaseDate: &released, URL: "https://example.com/old", ASIN: "B00OLD1234", ISBN: "9780141036144",
	}, 100)
	file := &models.File{FileType: models.FileTypeMP3, FileRole: models.FileRoleMain, Filepath: srcPath}

	meta := parseMP3Bytes(t, generateToBytes(t, models.FileTypeMP3, srcPath, &models.Book{Title: "New Title"}, file))
	assert.Empty(t, meta.Authors)
	assert.Empty(t, meta.Narrators)
	assert.Empty(t, meta.Publisher)
	assert.Empty(t, meta.URL)
	assert.Nil(t, meta.ReleaseDate)
	assert.Empty(t, meta.Identifiers)
}

// generateToBytes runs fileType's own generator for file, whose source is
// srcPath, and returns its output.
func generateToBytes(t *testing.T, fileType, srcPath string, book *models.Book, file *models.File) []byte {
	t.Helper()
	gen, err := filegen.GeneratorForFile(file, fileType)
	require.NoError(t, err)
	destPath := filepath.Join(t.TempDir(), "out")
	require.NoError(t, gen.Generate(context.Background(), srcPath, destPath, book, file))
	output, err := os.ReadFile(destPath)
	require.NoError(t, err)
	return output
}

// trackFile is a main MP3 File of the given Tracks, each about seconds long,
// with its path its first Track's.
func trackFile(paths []string, seconds []float64) *models.File {
	file := &models.File{FileType: models.FileTypeMP3, FileRole: models.FileRoleMain, Filepath: paths[0]}
	var total float64
	for i, path := range paths {
		file.Tracks = append(file.Tracks, &models.FileTrack{SortOrder: i + 1, Filepath: path, DurationSeconds: seconds[i]})
		total += seconds[i]
	}
	file.AudiobookDurationSeconds = &total
	return file
}

type zipMP3 struct {
	name string
	data []byte
}

func readZipMP3s(t *testing.T, output []byte) []zipMP3 {
	t.Helper()
	r, err := zip.NewReader(bytes.NewReader(output), int64(len(output)))
	require.NoError(t, err)
	var out []zipMP3
	for _, f := range r.File {
		assert.Equal(t, zip.Store, f.Method, "%s is stored, not compressed", f.Name)
		rc, err := f.Open()
		require.NoError(t, err)
		data, err := io.ReadAll(rc)
		require.NoError(t, rc.Close())
		require.NoError(t, err)
		out = append(out, zipMP3{name: f.Name, data: data})
	}
	return out
}

func TestMP3TracksGenerator_Conformance(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// The first Track is large enough that finding its first frame reads
	// well under half of it.
	first, firstAudio := writeSourceMP3(t, dir, "CD1/01.mp3", &mp3.Tag{Title: "Old One", Album: "Old Album"}, 8000)
	second, secondAudio := writeSourceMP3(t, dir, "CD2/01.mp3", &mp3.Tag{Title: "Old Two", Album: "Old Album"}, 200)
	third, thirdAudio := writeSourceMP3(t, dir, "CD2/02.mp3", nil, 200)
	cover := coverPNG(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "CD1", "01.mp3.cover.png"), cover, 0o600))

	file := trackFile([]string{first, second, third}, []float64{100, 50, 50})
	file.CoverImageFilename = pointerutil.String("01.mp3.cover.png")
	file.CoverMimeType = pointerutil.String("image/png")
	file.Narrators = []*models.Narrator{{Person: &models.Person{Name: "New Narrator"}}}
	file.Tracks[1].Title = pointerutil.String("Track Two Tag")
	// File-wide chapter times: one at the start, one inside the first
	// Track, one at the second Track's start. The third Track starts in the
	// middle of "Part Two".
	at := func(ms int64) *int64 { return &ms }
	file.Chapters = []*models.Chapter{
		{Title: "Opening", SortOrder: 0, StartTimestampMs: at(0)},
		{Title: "Inside One", SortOrder: 1, StartTimestampMs: at(40000)},
		{Title: "Part Two", SortOrder: 2, StartTimestampMs: at(100000)},
	}

	gen, err := filegen.GeneratorForFile(file, models.FileTypeMP3)
	require.NoError(t, err)
	sg, ok := gen.(filegen.StreamGenerator)
	require.True(t, ok, "the Tracks zip streams")

	filegentest.Run(t, filegentest.Case{
		Generator: sg,
		Source:    first,
		Book:      mp3Book(),
		File:      file,
		Broken:    brokenSource(t),
		Check: func(t *testing.T, output []byte) {
			entries := readZipMP3s(t, output)
			require.Len(t, entries, 3)
			assert.Equal(t, []string{"01 - New Title.mp3", "02 - New Title.mp3", "03 - New Title.mp3"},
				[]string{entries[0].name, entries[1].name, entries[2].name})
			for i, audio := range [][]byte{firstAudio, secondAudio, thirdAudio} {
				assert.Equal(t, audio, audioAfterTag(t, entries[i].data), "Track %d's audio is copied untouched", i+1)
				meta := parseMP3Bytes(t, entries[i].data)
				assert.Equal(t, "New Title", meta.Title, "Track %d's album", i+1)
				assert.Equal(t, []mediafile.ParsedAuthor{{Name: "First Author"}, {Name: "Second Author"}}, meta.Authors)
				assert.Equal(t, []string{"New Narrator"}, meta.Narrators)
				assert.Equal(t, cover, meta.CoverData)
				assert.Equal(t, pointerutil.Int(i+1), meta.TrackNumber)
			}

			one := parseMP3Bytes(t, entries[0].data)
			assert.Equal(t, "Opening", one.TrackTitle, "a Track is named for the chapter it starts in")
			assert.Equal(t, []string{"Opening", "Inside One"}, chapterTitles(one))
			assert.Equal(t, []int64{0, 40000}, chapterStarts(one))

			two := parseMP3Bytes(t, entries[1].data)
			assert.Equal(t, "Part Two", two.TrackTitle)
			assert.Equal(t, []string{"Part Two"}, chapterTitles(two))
			assert.Equal(t, []int64{0}, chapterStarts(two), "chapter times are the Track's own")

			three := parseMP3Bytes(t, entries[2].data)
			assert.Equal(t, "Part Two", three.TrackTitle, "a Track starting mid-chapter is in that chapter")
			assert.Equal(t, []string{"Part Two"}, chapterTitles(three))
			assert.Equal(t, []int64{0}, chapterStarts(three))
		},
	})
}

// Without chapters, a Track is named by its own title, and else the File's.
func TestMP3TracksGenerator_TrackTitlesWithoutChapters(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var paths []string
	for i := range 12 {
		path, _ := writeSourceMP3(t, dir, fmt.Sprintf("%02d.mp3", i+1), nil, 20)
		paths = append(paths, path)
	}
	seconds := make([]float64, 12)
	file := trackFile(paths, seconds)
	file.Tracks[0].Title = pointerutil.String("Prologue")

	output := generateToBytes(t, models.FileTypeMP3, paths[0], &models.Book{Title: "A/B: Title"}, file)
	entries := readZipMP3s(t, output)
	require.Len(t, entries, 12)
	assert.Equal(t, "01 - AB Title.mp3", entries[0].name, "the name is safe on any filesystem")
	assert.Equal(t, "12 - AB Title.mp3", entries[11].name)
	assert.Equal(t, "Prologue", parseMP3Bytes(t, entries[0].data).TrackTitle)
	assert.Equal(t, "A/B: Title", parseMP3Bytes(t, entries[1].data).TrackTitle)
	assert.Equal(t, pointerutil.Int(12), parseMP3Bytes(t, entries[11].data).TrackNumber)
}

// A Track replaced on disk after preparation fails the write rather than
// mixing it into the zip.
func TestMP3TracksGenerator_TrackChangedWhileWriting(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	first, _ := writeSourceMP3(t, dir, "01.mp3", nil, 50)
	second, _ := writeSourceMP3(t, dir, "02.mp3", nil, 50)
	file := trackFile([]string{first, second}, []float64{1, 1})

	gen, err := filegen.GeneratorForFile(file, models.FileTypeMP3)
	require.NoError(t, err)
	src, err := filegen.OpenSource(first)
	require.NoError(t, err)
	defer src.Close()
	prepared, err := gen.(filegen.StreamGenerator).Prepare(context.Background(), src, &models.Book{Title: "T"}, file)
	require.NoError(t, err)

	_, _ = writeSourceMP3(t, dir, "02.mp3", nil, 60)
	err = prepared.Write(context.Background(), io.Discard)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "changed")
}

// A Track that isn't an MP3 fails preparation, before anything is sent.
func TestMP3TracksGenerator_BrokenLaterTrackFailsPreparation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	first, _ := writeSourceMP3(t, dir, "01.mp3", nil, 50)
	second := writeOutput(t, "02.mp3", bytes.Repeat([]byte("not audio "), 100))
	file := trackFile([]string{first, second}, []float64{1, 1})

	gen, err := filegen.GeneratorForFile(file, models.FileTypeMP3)
	require.NoError(t, err)
	src, err := filegen.OpenSource(first)
	require.NoError(t, err)
	defer src.Close()
	_, err = gen.(filegen.StreamGenerator).Prepare(context.Background(), src, &models.Book{Title: "T"}, file)
	var genErr *filegen.GenerationError
	require.ErrorAs(t, err, &genErr)
	assert.Equal(t, models.FileTypeMP3, genErr.FileType)
}

func chapterTitles(meta *mediafile.ParsedMetadata) []string {
	var titles []string
	for _, ch := range meta.Chapters {
		titles = append(titles, ch.Title)
	}
	return titles
}

func chapterStarts(meta *mediafile.ParsedMetadata) []int64 {
	var starts []int64
	for _, ch := range meta.Chapters {
		starts = append(starts, *ch.StartTimestampMs)
	}
	return starts
}
