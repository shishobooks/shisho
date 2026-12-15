package filegen_test

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/robinjoseph08/golib/pointerutil"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/filegen"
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
			file := m4bTrackFile(t, dir, 3, rates...)
			cover := coverPNG(t)
			require.NoError(t, os.WriteFile(filepath.Join(dir, "Part 1.m4b.cover.png"), cover, 0o600))
			file.CoverImageFilename = pointerutil.String("Part 1.m4b.cover.png")
			file.CoverMimeType = pointerutil.String("image/png")
			file.Narrators = []*models.Narrator{{Person: &models.Person{Name: "Joined Narrator"}}}
			second := int64(file.Tracks[0].DurationSeconds * 1000)
			zero := int64(0)
			file.Chapters = []*models.Chapter{
				{Title: "Part One", SortOrder: 0, StartTimestampMs: &zero},
				{Title: "Part Two", SortOrder: 1, StartTimestampMs: &second},
			}

			gen, err := filegen.GeneratorForFile(file, models.FileTypeM4B)
			require.NoError(t, err)
			_, streams := gen.(filegen.StreamGenerator)
			assert.False(t, streams, "a joined M4B is built in full before it is sent")

			out := filepath.Join(t.TempDir(), "out.m4b")
			require.NoError(t, gen.Generate(context.Background(), file.Filepath, out, joinBook(), file))

			meta, err := mp4.ParseFull(out)
			require.NoError(t, err)
			assert.Equal(t, "Joined Title", meta.Title)
			assert.Equal(t, []mediafile.ParsedAuthor{{Name: "Joined Author"}}, meta.Authors)
			assert.Equal(t, []string{"Joined Narrator"}, meta.Narrators)
			assert.Equal(t, cover, meta.CoverData)
			assert.InDelta(t, 6, meta.Duration.Seconds(), 0.3, "the Tracks play one after the other")
			require.Len(t, meta.Chapters, 2)
			assert.Equal(t, "Part One", meta.Chapters[0].Title)
			assert.Equal(t, "Part Two", meta.Chapters[1].Title)
			assert.Equal(t, time.Duration(second)*time.Millisecond, meta.Chapters[1].Start)
			assert.Equal(t, []probedChapter{{"Part One", 0}, {"Part Two", second}}, probeChapters(t, out),
				"players read the chapter track, not only Nero chapters")
			assertDecodesCleanly(t, out)
			assert.Equal(t, rates[0], probeSampleRate(t, out), "the highest sample rate is kept")
		})
	}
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

// A Track that ends early, so ffmpeg reads less of it than the Scan
// found, fails the join rather than sending a short audiobook, whichever
// Track it is, and though the chapters span the whole length.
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
			zero, second := int64(0), int64(3000)
			file.Chapters = []*models.Chapter{
				{Title: "One", SortOrder: 0, StartTimestampMs: &zero},
				{Title: "Two", SortOrder: 1, StartTimestampMs: &second},
			}

			gen, err := filegen.GeneratorForFile(file, models.FileTypeM4B)
			require.NoError(t, err)
			err = gen.Generate(context.Background(), file.Filepath, filepath.Join(t.TempDir(), "out.m4b"), joinBook(), file)
			var genErr *filegen.GenerationError
			require.ErrorAs(t, err, &genErr)
		})
	}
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

// A File of several Tracks has no Conversion yet: a generator for another
// File Type would read only its first Track.
func TestGeneratorForFile_MultiTrackFileHasNoConversion(t *testing.T) {
	t.Parallel()
	file := &models.File{FileType: models.FileTypeM4B, Filepath: "/a.m4b", Tracks: []*models.FileTrack{
		{SortOrder: 1, Filepath: "/a.m4b"}, {SortOrder: 2, Filepath: "/b.m4b"},
	}}
	_, err := filegen.GeneratorForFile(file, models.FileTypeMP3)
	require.ErrorIs(t, err, filegen.ErrNotImplemented)
	file.FileType = models.FileTypeMP3
	_, err = filegen.GeneratorForFile(file, models.FileTypeM4B)
	require.ErrorIs(t, err, filegen.ErrNotImplemented)
}
