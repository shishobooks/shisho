package filegen_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robinjoseph08/golib/pointerutil"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/ffmpeg"
	"github.com/shishobooks/shisho/pkg/filegen"
	"github.com/shishobooks/shisho/pkg/filegen/filegentest"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp3"
	"github.com/shishobooks/shisho/pkg/mp4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mp3Tracks describes the MP3 Tracks mp3TrackFile makes.
type mp3Tracks struct {
	count      int
	seconds    float64
	sampleRate int
	channels   int
	// bitrate is what the Scan stored for each Track.
	bitrate int
}

// mp3TrackFile makes an MP3 File of spec's Tracks and returns it with its
// Tracks' rows filled in as a Scan stores them.
func mp3TrackFile(t *testing.T, dir string, spec mp3Tracks) *models.File {
	t.Helper()
	file := &models.File{FileType: models.FileTypeMP3, FileRole: models.FileRoleMain}
	var total float64
	for i := range spec.count {
		path := testgen.GenerateMP3(t, dir, "Track "+strconv.Itoa(i+1)+".mp3", testgen.MP3Options{
			Title:      "Old Track Title",
			Album:      "Old Album",
			Duration:   spec.seconds,
			SampleRate: spec.sampleRate,
			Channels:   spec.channels,
		})
		meta, err := mp3.Parse(path)
		require.NoError(t, err)
		codec := "MP3"
		file.Tracks = append(file.Tracks, &models.FileTrack{
			SortOrder: i + 1, Filepath: path, DurationSeconds: meta.Duration.Seconds(),
			Codec: &codec, SampleRateHz: pointerutil.Int(spec.sampleRate), Channels: pointerutil.Int(spec.channels),
			BitrateBps: pointerutil.Int(spec.bitrate),
		})
		total += meta.Duration.Seconds()
	}
	file.Filepath = file.Tracks[0].Filepath
	file.AudiobookDurationSeconds = &total
	return file
}

// fileConversion returns the streaming generator that delivers file
// as deliveredType.
func fileConversion(t *testing.T, file *models.File, deliveredType string) filegen.StreamGenerator {
	t.Helper()
	gen, err := filegen.GeneratorForFile(file, deliveredType)
	require.NoError(t, err)
	sg, ok := gen.(filegen.StreamGenerator)
	require.True(t, ok, "an audio Conversion streams")
	return sg
}

// chaptersAt returns chapters titled by names starting at each of startsMs.
func chaptersAt(names []string, startsMs ...int64) []*models.Chapter {
	chapters := make([]*models.Chapter, len(names))
	for i, name := range names {
		chapters[i] = &models.Chapter{Title: name, SortOrder: i, StartTimestampMs: &startsMs[i]}
	}
	return chapters
}

// probedAudio is what ffprobe says of a file's first audio stream.
type probedAudio struct {
	codec      string
	sampleRate int
	channels   int
	bitrate    int
	seconds    float64
}

func probeAudio(t *testing.T, path string) probedAudio {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-select_streams", "a:0",
		"-show_entries", "stream=codec_name,sample_rate,channels,bit_rate:format=duration,bit_rate", "-of", "json", path).Output()
	require.NoError(t, err)
	var probe struct {
		Streams []struct {
			Codec      string `json:"codec_name"`
			SampleRate string `json:"sample_rate"`
			Channels   int    `json:"channels"`
			BitRate    string `json:"bit_rate"`
		} `json:"streams"`
		Format struct {
			Duration string `json:"duration"`
			BitRate  string `json:"bit_rate"`
		} `json:"format"`
	}
	require.NoError(t, json.Unmarshal(out, &probe))
	require.Len(t, probe.Streams, 1)
	s := probe.Streams[0]
	rate, err := strconv.Atoi(s.SampleRate)
	require.NoError(t, err)
	bitrate := s.BitRate
	if bitrate == "" {
		bitrate = probe.Format.BitRate
	}
	bps, err := strconv.Atoi(bitrate)
	require.NoError(t, err)
	seconds, err := strconv.ParseFloat(probe.Format.Duration, 64)
	require.NoError(t, err)
	return probedAudio{codec: s.Codec, sampleRate: rate, channels: s.Channels, bitrate: bps, seconds: seconds}
}

// An MP3 File of several Tracks becomes one AAC M4B with Shisho's metadata
// and chapters.
func TestMP3ToM4B(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := t.TempDir()
	// The first Track is long, so finding its audio reads well under half
	// of it; the second is made by LAME at another sample rate.
	first, _ := writeSourceMP3(t, dir, "Opening.mp3", &mp3.Tag{Title: "Old Track Title"}, 8000)
	file := mp3TrackFile(t, dir, mp3Tracks{count: 1, seconds: 6, sampleRate: 22050, channels: 1, bitrate: 64000})
	firstMeta, err := mp3.Parse(first)
	require.NoError(t, err)
	file.Tracks[0].SortOrder = 2
	file.Tracks = append([]*models.FileTrack{{SortOrder: 1, Filepath: first, DurationSeconds: firstMeta.Duration.Seconds()}}, file.Tracks...)
	file.Filepath = first
	total := file.Tracks[0].DurationSeconds + file.Tracks[1].DurationSeconds
	file.AudiobookDurationSeconds = &total

	cover := coverPNG(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Opening.mp3.cover.png"), cover, 0o600))
	file.CoverImageFilename = pointerutil.String("Opening.mp3.cover.png")
	file.CoverMimeType = pointerutil.String("image/png")
	file.Narrators = []*models.Narrator{{Person: &models.Person{Name: "Joined Narrator"}}}
	second := int64(file.Tracks[0].DurationSeconds * 1000)
	file.Chapters = chaptersAt([]string{"Opening", "Second Track"}, 0, second)

	filegentest.Run(t, filegentest.Case{
		Generator: fileConversion(t, file, models.FileTypeM4B),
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
			assert.Equal(t, cover, meta.CoverData)
			assert.Equal(t, []probedChapter{{"Opening", 0}, {"Second Track", second}}, probeChapters(t, out))
			assertDecodesCleanly(t, out)

			audio := probeAudio(t, out)
			assert.Equal(t, "aac", audio.codec, "players open AAC in an M4B, not MP3 (ADR 0036)")
			assert.InDelta(t, total, audio.seconds, 0.3, "every Track plays")
		},
	})
}

// A transcode keeps the source's channels and sample rate, and follows its
// bitrate within 32 to 128 kbps.
func TestMP3ToM4B_KeepsTheAudioFormat(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	for name, tt := range map[string]struct {
		sampleRate, channels, bitrate int
		low, high                     int
	}{
		// TestTranscodeTarget covers the bitrate bounds.
		"stereo at 22 kHz":         {22050, 2, 64000, 50000, 80000},
		"mono at 48 kHz":           {48000, 1, 64000, 50000, 80000},
		"a high bitrate is capped": {44100, 1, 320000, 100000, 140000},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			file := mp3TrackFile(t, t.TempDir(), mp3Tracks{count: 1, seconds: 8, sampleRate: tt.sampleRate, channels: tt.channels, bitrate: tt.bitrate})
			out := writeOutput(t, "out.m4b", generateToBytes(t, models.FileTypeM4B, file.Filepath, joinBook(), file))
			audio := probeAudio(t, out)
			assert.Equal(t, tt.sampleRate, audio.sampleRate)
			assert.Equal(t, tt.channels, audio.channels)
			assert.GreaterOrEqual(t, audio.bitrate, tt.low)
			assert.LessOrEqual(t, audio.bitrate, tt.high)
		})
	}
}

// m4bChapterFile makes an M4B File of two Tracks of six seconds each, with
// chapters starting at startsMs.
func m4bChapterFile(t *testing.T, names []string, startsMs ...int64) *models.File {
	t.Helper()
	file := m4bTrackFile(t, t.TempDir(), 6, 44100, 44100)
	file.Chapters = chaptersAt(names, startsMs...)
	return file
}

// An M4B becomes one MP3 of all its Tracks, never a zip: its chapters,
// including one crossing from a Track into the next, go in the MP3's tag
// with Shisho's metadata.
func TestM4BToMP3(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	for name, tt := range map[string]struct {
		chapters []string
		startsMs []int64
	}{
		"chapters":    {[]string{"One", "Two: The Middle", "Three"}, []int64{0, 3000, 8000}},
		"one chapter": {[]string{"Only"}, []int64{0}},
		"no chapters": {},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			file := m4bChapterFile(t, tt.chapters, tt.startsMs...)
			file.Narrators = []*models.Narrator{{Person: &models.Person{Name: "The Narrator"}}}
			filegentest.Run(t, filegentest.Case{
				Generator: fileConversion(t, file, models.FileTypeMP3),
				Source:    file.Filepath,
				Book:      joinBook(),
				File:      file,
				Broken:    brokenSource(t),
				Check: func(t *testing.T, output []byte) {
					path := writeOutput(t, "out.mp3", output)
					meta, err := mp3.Parse(path)
					require.NoError(t, err)
					assert.Equal(t, "Joined Title", meta.Title)
					assert.Equal(t, []mediafile.ParsedAuthor{{Name: "Joined Author"}}, meta.Authors)
					assert.Equal(t, []string{"The Narrator"}, meta.Narrators)
					var titles []string
					var startsMs []int64
					for _, ch := range meta.Chapters {
						titles = append(titles, ch.Title)
						startsMs = append(startsMs, *ch.StartTimestampMs)
					}
					assert.Equal(t, tt.chapters, titles)
					assert.Equal(t, tt.startsMs, startsMs)
					assertDecodesCleanly(t, path)
					audio := probeAudio(t, path)
					assert.Equal(t, "mp3", audio.codec)
					assert.Equal(t, 44100, audio.sampleRate)
					assert.Equal(t, 1, audio.channels)
					assert.InDelta(t, *file.AudiobookDurationSeconds, audio.seconds, 0.2, "both Tracks play")
					assert.InDelta(t, *file.AudiobookDurationSeconds, meta.Duration.Seconds(), 0.2,
						"the duration reads right from the header-less CBR stream")
				},
			})
		})
	}
}

// The MP3s are LAME-encoded at the standard bitrate nearest the source's.
func TestM4BToMP3_NearestStandardBitrate(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	// TestMP3Bitrate covers the rest of the table.
	file := m4bChapterFile(t, nil)
	for _, track := range file.Tracks {
		track.BitrateBps = pointerutil.Int(100000)
	}
	out := writeOutput(t, "out.mp3", generateToBytes(t, models.FileTypeMP3, file.Filepath, joinBook(), file))
	assert.Equal(t, 96000, probeAudio(t, out).bitrate)
}

// An M4B whose Track row has no sample rate or channels, as one stored
// before Shisho kept them, converts in the format its MP4 says, not mono.
func TestM4BToMP3_ReadsAMissingAudioFormat(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	path := testgen.GenerateM4B(t, t.TempDir(), "Book.m4b", testgen.M4BOptions{Duration: 2, SampleRate: 48000, Channels: 2})
	duration := 2.0
	file := &models.File{
		FileType: models.FileTypeM4B, FileRole: models.FileRoleMain, Filepath: path, AudiobookDurationSeconds: &duration,
		Tracks: []*models.FileTrack{{SortOrder: 1, Filepath: path, DurationSeconds: duration}},
	}
	audio := probeAudio(t, writeOutput(t, "out.mp3", generateToBytes(t, models.FileTypeMP3, path, joinBook(), file)))
	assert.Equal(t, 48000, audio.sampleRate)
	assert.Equal(t, 2, audio.channels)
}

// Transcodes wait their turn for the server's transcode slots, sending
// nothing until then. The limiter is process-wide, so this doesn't run in
// parallel.
func TestAudioConversions_WaitForATranscodeSlot(t *testing.T) {
	testgen.SkipIfNoFFmpeg(t)
	for name, tt := range map[string]struct {
		file          func(t *testing.T) *models.File
		deliveredType string
	}{
		"MP3 to M4B": {
			file: func(t *testing.T) *models.File {
				return mp3TrackFile(t, t.TempDir(), mp3Tracks{count: 1, seconds: 2, sampleRate: 44100, channels: 1, bitrate: 64000})
			},
			deliveredType: models.FileTypeM4B,
		},
		"M4B to MP3": {
			file:          func(t *testing.T) *models.File { return m4bChapterFile(t, []string{"A", "B"}, 0, 7000) },
			deliveredType: models.FileTypeMP3,
		},
	} {
		t.Run(name, func(t *testing.T) {
			file := tt.file(t)
			src, err := filegen.OpenSource(file.Filepath)
			require.NoError(t, err)
			defer src.Close()
			prepared, err := fileConversion(t, file, tt.deliveredType).Prepare(context.Background(), src, joinBook(), file)
			require.NoError(t, err)

			// Every slot is taken, as by other downloads' transcodes.
			var releases []func()
			for {
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				release, err := ffmpeg.AcquireTranscode(ctx)
				if err != nil {
					break
				}
				// A failed assertion mustn't keep the slot from the tests after.
				release = sync.OnceFunc(release)
				t.Cleanup(release)
				releases = append(releases, release)
			}
			require.NotEmpty(t, releases)
			w := &countingWriter{}
			done := make(chan error, 1)
			go func() { done <- prepared.Write(context.Background(), w) }()

			require.Eventually(t, func() bool { return ffmpeg.TranscodesWaiting() == 1 }, 30*time.Second, 10*time.Millisecond)
			assert.Zero(t, w.n.Load(), "nothing is sent before a slot frees")
			releases[0]()
			select {
			case err := <-done:
				require.NoError(t, err)
			case <-time.After(30 * time.Second):
				t.Fatal("the transcode never ran once a slot freed")
			}
			assert.Positive(t, w.n.Load())
		})
	}
}

// A Conversion of a File's Tracks reads every Track: a Track missing from
// disk fails it before anything is sent.
func TestAudioConversions_MissingTrackFailsPreparation(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	for name, tt := range map[string]struct {
		file          *models.File
		deliveredType string
	}{
		"MP3 to M4B": {mp3TrackFile(t, t.TempDir(), mp3Tracks{count: 2, seconds: 1, sampleRate: 44100, channels: 1}), models.FileTypeM4B},
		"M4B to MP3": {m4bChapterFile(t, nil), models.FileTypeMP3},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.NoError(t, os.Remove(tt.file.Tracks[1].Filepath))
			src, err := filegen.OpenSource(tt.file.Filepath)
			require.NoError(t, err)
			defer src.Close()
			_, err = fileConversion(t, tt.file, tt.deliveredType).Prepare(context.Background(), src, joinBook(), tt.file)
			var genErr *filegen.GenerationError
			require.ErrorAs(t, err, &genErr)
			assert.Equal(t, tt.deliveredType, genErr.FileType)
			assert.ErrorIs(t, err, os.ErrNotExist)
		})
	}
}

// countingWriter counts what it is given.
type countingWriter struct {
	n atomic.Int64
}

func (w *countingWriter) Write(p []byte) (int, error) {
	w.n.Add(int64(len(p)))
	return len(p), nil
}
