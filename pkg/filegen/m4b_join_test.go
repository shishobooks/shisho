package filegen_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/robinjoseph08/golib/pointerutil"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/filegen"
	"github.com/shishobooks/shisho/pkg/filegen/filegentest"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// m4bTrackFile makes an M4B File of one Track per sample rate, each
// seconds long, and returns it with its Tracks' rows filled in as a Scan
// stores them.
func m4bTrackFile(t *testing.T, dir string, seconds float64, sampleRates ...int) *models.File {
	t.Helper()
	file := &models.File{FileType: models.FileTypeM4B, FileRole: models.FileRoleMain}
	var total float64
	for i, rate := range sampleRates {
		path := testgen.GenerateM4B(t, dir, "Part "+string(rune('1'+i))+".m4b", testgen.M4BOptions{
			Title:      "Old Part Title",
			Duration:   seconds,
			SampleRate: rate,
			Channels:   1,
		})
		meta, err := mp4.ParseFull(path)
		require.NoError(t, err)
		codec, channels := "aac", 1
		file.Tracks = append(file.Tracks, &models.FileTrack{
			SortOrder: i + 1, Filepath: path, DurationSeconds: meta.Duration.Seconds(),
			Codec: &codec, SampleRateHz: pointerutil.Int(rate), Channels: &channels, BitrateBps: pointerutil.Int(64000),
		})
		total += meta.Duration.Seconds()
	}
	file.Filepath = file.Tracks[0].Filepath
	file.AudiobookDurationSeconds = &total
	return file
}

func joinBook() *models.Book {
	return &models.Book{
		Title:   "Joined Title",
		Authors: []*models.Author{{Person: &models.Person{Name: "Joined Author"}}},
	}
}

func TestM4BJoinGenerator(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)

	for name, rates := range map[string][]int{
		"copies Tracks that share their audio format":   {44100, 44100},
		"transcodes Tracks with different sample rates": {44100, 22050},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			// Long enough for several fragments.
			file := m4bTrackFile(t, dir, 25, rates...)
			cover := coverPNG(t)
			require.NoError(t, os.WriteFile(filepath.Join(dir, "Part 1.m4b.cover.png"), cover, 0o600))
			file.CoverImageFilename = pointerutil.String("Part 1.m4b.cover.png")
			file.CoverMimeType = pointerutil.String("image/png")
			file.Narrators = []*models.Narrator{{Person: &models.Person{Name: "Joined Narrator"}}}
			released := time.Date(2018, time.June, 2, 0, 0, 0, 0, time.UTC)
			file.Publisher = &models.Publisher{Name: "Joined Press"}
			file.ReleaseDate = &released
			file.URL = pointerutil.String("https://example.com/joined")
			second := int64(file.Tracks[0].DurationSeconds * 1000)
			zero := int64(0)
			file.Chapters = []*models.Chapter{
				{Title: "Part One", SortOrder: 0, StartTimestampMs: &zero},
				{Title: "Part Two", SortOrder: 1, StartTimestampMs: &second},
			}

			filegentest.Run(t, filegentest.Case{
				Generator: joinGenerator(t, file),
				Source:    file.Filepath,
				Book:      joinBook(),
				File:      file,
				Broken:    brokenSource(t),
				Check: func(t *testing.T, output []byte) {
					out := writeOutput(t, "out.m4b", output)
					meta, err := mp4.ParseFull(out)
					require.NoError(t, err)
					assert.Equal(t, "Joined Title", meta.Title)
					assert.Equal(t, []mediafile.ParsedAuthor{{Name: "Joined Author"}}, meta.Authors)
					assert.Equal(t, []string{"Joined Narrator"}, meta.Narrators)
					assert.Equal(t, "Joined Press", meta.Publisher)
					require.NotNil(t, meta.ReleaseDate)
					assert.Equal(t, "2018-06-02", meta.ReleaseDate.Format(time.DateOnly))
					assert.Equal(t, "https://example.com/joined", meta.URL)
					assert.Equal(t, cover, meta.CoverData)
					assert.InDelta(t, *file.AudiobookDurationSeconds, meta.Duration.Seconds(), 0.3, "the Tracks play one after the other")
					require.Len(t, meta.Chapters, 2)
					assert.Equal(t, "Part One", meta.Chapters[0].Title)
					assert.Equal(t, "Part Two", meta.Chapters[1].Title)
					assert.Equal(t, time.Duration(second)*time.Millisecond, meta.Chapters[1].Start)
					assert.Equal(t, []probedChapter{{"Part One", 0}, {"Part Two", second}}, probeChapters(t, out),
						"players read the chapter track, not only Nero chapters")
					assertDecodesCleanly(t, out)
					assert.Equal(t, rates[0], probeSampleRate(t, out), "the highest sample rate is kept")
				},
			})
		})
	}
}

// joinGenerator returns the generator that joins file's Tracks, which
// streams.
func joinGenerator(t *testing.T, file *models.File) filegen.StreamGenerator {
	t.Helper()
	gen, err := filegen.GeneratorForFile(file, models.FileTypeM4B)
	require.NoError(t, err)
	sg, ok := gen.(filegen.StreamGenerator)
	require.True(t, ok, "a joined M4B streams")
	return sg
}

// A join has only Shisho's metadata: a Track's own tags describe a part,
// and what the user cleared doesn't come back from them.
func TestM4BJoinGenerator_TakesNothingFromTheTracksTags(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	for name, rates := range map[string][]int{"copied": {44100, 44100}, "transcoded": {44100, 22050}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			file := m4bTrackFile(t, t.TempDir(), 1, rates...)
			out := writeOutput(t, "out.m4b", generateToBytes(t, models.FileTypeM4B, file.Filepath, &models.Book{Title: "T"}, file))
			meta, err := mp4.ParseFull(out)
			require.NoError(t, err)
			assert.Equal(t, "T", meta.Title)
			assert.Empty(t, meta.Authors)
			assert.Empty(t, meta.Genres)
			assert.Empty(t, meta.Chapters)
			assert.Empty(t, probeChapters(t, out))
		})
	}
}

// The audio goes out while ffmpeg still runs, rather than once it is done:
// a join stopped at its first byte has sent almost nothing.
func TestM4BJoinGenerator_SendsAudioAsItComes(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	for name, rates := range map[string][]int{"copied": {44100, 44100}, "transcoded": {44100, 22050}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			file := m4bTrackFile(t, t.TempDir(), 25, rates...)
			src, err := filegen.OpenSource(file.Filepath)
			require.NoError(t, err)
			defer src.Close()
			prepared, err := joinGenerator(t, file).Prepare(context.Background(), src, joinBook(), file)
			require.NoError(t, err)

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			w := &cancelingWriter{cancel: cancel}
			require.ErrorIs(t, prepared.Write(ctx, w), context.Canceled)
			assert.Positive(t, w.n)
			assert.Less(t, w.n, int64(100<<10))
		})
	}
}

// cancelingWriter counts what it is given, and cancels at the first byte.
type cancelingWriter struct {
	cancel context.CancelFunc
	n      int64
}

func (w *cancelingWriter) Write(p []byte) (int, error) {
	w.cancel()
	w.n += int64(len(p))
	return len(p), nil
}

// A copied join keeps the language its Tracks' audio is marked with.
func TestM4BJoinGenerator_KeepsTheAudiosLanguage(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := t.TempDir()
	file := m4bTrackFile(t, dir, 1, 44100, 44100)
	for i, track := range file.Tracks {
		marked := filepath.Join(dir, "marked"+strconv.Itoa(i)+".m4b")
		out, err := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-i", track.Filepath, "-c", "copy",
			"-metadata:s:a:0", "language=fre", "-f", "mp4", marked).CombinedOutput()
		require.NoError(t, err, string(out))
		track.Filepath = marked
	}
	file.Filepath = file.Tracks[0].Filepath

	path := writeOutput(t, "out.m4b", generateToBytes(t, models.FileTypeM4B, file.Filepath, joinBook(), file))
	out, err := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-select_streams", "a:0",
		"-show_entries", "stream_tags=language", "-of", "csv=p=0", path).Output()
	require.NoError(t, err)
	assert.Equal(t, "fre", strings.TrimSpace(string(out)))
}

// A Track missing from disk fails the join as a generation error.
func TestM4BJoinGenerator_MissingTrackFails(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := t.TempDir()
	file := m4bTrackFile(t, dir, 1, 44100, 44100)
	require.NoError(t, os.Remove(file.Tracks[1].Filepath))

	gen, err := filegen.GeneratorForFile(file, models.FileTypeM4B)
	require.NoError(t, err)
	err = gen.Generate(context.Background(), file.Filepath, filepath.Join(t.TempDir(), "out.m4b"), joinBook(), file)
	var genErr *filegen.GenerationError
	require.ErrorAs(t, err, &genErr)
	assert.ErrorIs(t, err, os.ErrNotExist)
}

// A Track cut short on disk fails preparation, before anything is sent,
// whichever Track it is.
func TestM4BJoinGenerator_TruncatedTrackFails(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	for name, truncated := range map[string]int{"the last Track": 1, "an earlier Track": 0} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			file := m4bTrackFile(t, dir, 3, 44100, 44100)
			path := file.Tracks[truncated].Filepath
			testgen.GenerateM4B(t, dir, filepath.Base(path), testgen.M4BOptions{Duration: 3, SampleRate: 44100, Channels: 1, Faststart: true})
			info, err := os.Stat(path)
			require.NoError(t, err)
			require.NoError(t, os.Truncate(path, info.Size()/4))

			src, err := filegen.OpenSource(file.Filepath)
			require.NoError(t, err)
			defer src.Close()
			_, err = joinGenerator(t, file).Prepare(context.Background(), src, joinBook(), file)
			var genErr *filegen.GenerationError
			require.ErrorAs(t, err, &genErr)
		})
	}
}

// Audio shorter than the Scan found, as when ffmpeg skips part of a damaged
// Track and still exits cleanly, fails the join before its index is written,
// so what was sent never looks like a whole audiobook.
func TestM4BJoinGenerator_ShortAudioFailsBeforeTheIndex(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	file := m4bTrackFile(t, t.TempDir(), 3, 44100, 44100)
	file.Tracks[1].DurationSeconds = 30
	zero, second := int64(0), int64(3000)
	file.Chapters = []*models.Chapter{
		{Title: "One", SortOrder: 0, StartTimestampMs: &zero},
		{Title: "Two", SortOrder: 1, StartTimestampMs: &second},
	}

	src, err := filegen.OpenSource(file.Filepath)
	require.NoError(t, err)
	defer src.Close()
	prepared, err := joinGenerator(t, file).Prepare(context.Background(), src, joinBook(), file)
	require.NoError(t, err)
	var out bytes.Buffer
	err = prepared.Write(context.Background(), &out)
	var genErr *filegen.GenerationError
	require.ErrorAs(t, err, &genErr)
	assert.Contains(t, err.Error(), "shorter")
	assert.NotContains(t, out.String(), "moov")
}

// A Track replaced on disk while the join runs fails it.
func TestM4BJoinGenerator_TrackChangedWhileWriting(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	file := m4bTrackFile(t, t.TempDir(), 3, 44100, 44100)
	src, err := filegen.OpenSource(file.Filepath)
	require.NoError(t, err)
	defer src.Close()
	prepared, err := joinGenerator(t, file).Prepare(context.Background(), src, joinBook(), file)
	require.NoError(t, err)

	later := time.Now().Add(time.Hour)
	require.NoError(t, os.Chtimes(file.Tracks[1].Filepath, later, later))
	err = prepared.Write(context.Background(), io.Discard)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "changed")
}

// probedChapter is a chapter as ffprobe reads it: title and start in ms.
type probedChapter struct {
	Title   string
	StartMs int64
}

func probeChapters(t *testing.T, path string) []probedChapter {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-show_chapters", "-of", "json", path).Output()
	require.NoError(t, err)
	var probe struct {
		Chapters []struct {
			StartTime string            `json:"start_time"`
			Tags      map[string]string `json:"tags"`
		} `json:"chapters"`
	}
	require.NoError(t, json.Unmarshal(out, &probe))
	chapters := []probedChapter{}
	for _, ch := range probe.Chapters {
		start, err := strconv.ParseFloat(ch.StartTime, 64)
		require.NoError(t, err)
		chapters = append(chapters, probedChapter{ch.Tags["title"], int64(math.Round(start * 1000))})
	}
	return chapters
}

func probeSampleRate(t *testing.T, path string) int {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-select_streams", "a:0",
		"-show_entries", "stream=sample_rate", "-of", "json", path).Output()
	require.NoError(t, err)
	var probe struct {
		Streams []struct {
			SampleRate string `json:"sample_rate"`
		} `json:"streams"`
	}
	require.NoError(t, json.Unmarshal(out, &probe))
	require.Len(t, probe.Streams, 1)
	rate, err := strconv.Atoi(probe.Streams[0].SampleRate)
	require.NoError(t, err)
	return rate
}

// A File of several Tracks converts to the other audio File Type, which
// reads every Track, and to nothing else.
func TestGeneratorForFile_MultiTrackFileConverts(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	file := &models.File{FileType: models.FileTypeM4B, Filepath: "/a.m4b", Tracks: []*models.FileTrack{
		{SortOrder: 1, Filepath: "/a.m4b"}, {SortOrder: 2, Filepath: "/b.m4b"},
	}}
	gen, err := filegen.GeneratorForFile(file, models.FileTypeMP3)
	require.NoError(t, err)
	assert.Equal(t, models.FileTypeMP3, gen.SupportedType())
	_, err = filegen.GeneratorForFile(file, models.FileTypeEPUB)
	require.ErrorIs(t, err, filegen.ErrNoConversion)
	file.FileType = models.FileTypeMP3
	gen, err = filegen.GeneratorForFile(file, models.FileTypeM4B)
	require.NoError(t, err)
	assert.Equal(t, models.FileTypeM4B, gen.SupportedType())
}
