package filegen

import (
	"bufio"
	"context"
	"io"
	"math"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/ffmpeg"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp3"
	"github.com/shishobooks/shisho/pkg/mp4"
)

// The audio Conversions run ffmpeg (ADR 0036). Each reads every Track of
// its File, in play order, not only the Original File it is handed, which
// is the first Track. Both transcode, and send nothing until they have a
// transcode slot: M4B to MP3 holds one while it runs, and MP3 to M4B is
// encoded in parts that each hold one (encodeInParts).

// sortedTracks returns file's Tracks in play order, failing as a
// GenerationError for fileType when it has none.
func sortedTracks(fileType string, file *models.File) ([]*models.FileTrack, error) {
	tracks := slices.Clone(file.Tracks)
	models.SortTracks(tracks)
	if len(tracks) == 0 {
		return nil, NewGenerationError(fileType, nil, "the file has no Tracks")
	}
	return tracks, nil
}

// needFFmpeg fails, as a GenerationError for fileType wrapping
// ffmpeg.ErrUnavailable with message, when ffmpeg isn't installed. A
// Conversion that needs it isn't offered then, but it can go missing
// between the offer and the download.
func needFFmpeg(fileType, message string) error {
	if ffmpeg.Available() {
		return nil
	}
	return NewGenerationError(fileType, errors.WithStack(ffmpeg.ErrUnavailable), message)
}

// convertMessage is needFFmpeg's message for a Conversion.
const convertMessage = "ffmpeg is needed to convert the audio"

// mp3ToM4B transcodes an MP3 File's Tracks to AAC in one M4B with Shisho's
// metadata and chapters. AVFoundation, which most iOS audiobook apps play
// through, won't play MP3 audio in an MP4, so the audio is never copied.
// The output keeps the Tracks' channels and sample rate and follows their
// bitrate within fixed bounds (transcodeTarget). It streams as a join does
// (M4BJoinGenerator), so its size isn't known up front.
type mp3ToM4B struct{}

// prepare checks every Track is an MP3 with audio, reading the first from
// src and opening the others one at a time, and builds the metadata.
func (mp3ToM4B) prepare(ctx context.Context, in stepInput) (Prepared, error) {
	tracks, err := sortedTracks(models.FileTypeM4B, in.file)
	if err != nil {
		return nil, err
	}
	stamps, err := readTracks(models.FileTypeM4B, tracks, in.src, func(_ int, _ *models.FileTrack, src Source) error {
		_, err := mp3.ReadLayout(ctx, src, src.Size())
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := needFFmpeg(models.FileTypeM4B, convertMessage); err != nil {
		return nil, err
	}

	duration := tracksDuration(tracks)
	m4b := &M4BGenerator{}
	meta := m4b.buildMetadata(in.book, in.file, &mp4.Metadata{Duration: duration})
	if err := m4b.loadCover(in.file, meta); err != nil {
		return nil, NewGenerationError(models.FileTypeM4B, err, "failed to load cover image")
	}
	return &m4bJoinPrepared{tracks: tracks, stamps: stamps, duration: duration, meta: meta, join: concatTranscode}, nil
}

// withAudioFormat returns track with the sample rate and channels its MP4
// says when its row has neither, as for an M4B stored before Shisho kept
// them, so a stereo book isn't converted to mono. src is the Track.
func withAudioFormat(ctx context.Context, track *models.FileTrack, src Source) (*models.FileTrack, error) {
	if track.SampleRateHz != nil && track.Channels != nil {
		return track, nil
	}
	meta, err := mp4.ParseFullReaderContext(ctx, src, src.Size())
	if err != nil {
		return nil, err
	}
	filled := *track
	if filled.SampleRateHz == nil && meta.SampleRate > 0 {
		filled.SampleRateHz = &meta.SampleRate
	}
	if filled.Channels == nil && meta.Channels > 0 {
		filled.Channels = &meta.Channels
	}
	return &filled, nil
}

// m4bToMP3 transcodes an M4B File's Tracks to one MP3 with LAME, at the
// standard bitrate nearest theirs (mp3Bitrate), with Shisho's metadata and
// chapters in its tag, as a download of an MP3 File of one Track has
// (MP3Generator). It is never a zip of one MP3 per chapter: a player that
// reads ID3 chapters shows them, one that doesn't still plays the whole
// book in order, and a Device can be sent it.
//
// ffmpeg encodes constant-bitrate frames, which follow the tag as they
// come, so the MP3 streams while it's built. It has no Xing header, which a
// stream can't go back to fill in, so players work out its length from its
// size, which constant bitrate makes exact.
type m4bToMP3 struct{}

// prepare checks every Track is a whole MP4 and builds the tag.
func (m4bToMP3) prepare(ctx context.Context, in stepInput) (Prepared, error) {
	tracks, err := sortedTracks(models.FileTypeMP3, in.file)
	if err != nil {
		return nil, err
	}
	stamps, err := readTracks(models.FileTypeMP3, tracks, in.src, func(i int, track *models.FileTrack, src Source) error {
		if err := mp4.CheckComplete(ctx, src, src.Size()); err != nil {
			return err
		}
		tracks[i], err = withAudioFormat(ctx, track, src)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := needFFmpeg(models.FileTypeMP3, convertMessage); err != nil {
		return nil, err
	}
	// The Tracks' own tags each describe a part, so the metadata is
	// Shisho's alone, as a join's is.
	tag, err := mp3BookTag(in.book, in.file, nil)
	if err != nil {
		return nil, err
	}
	tag.Title = tag.Album
	duration := tracksDuration(tracks)
	if chapters := sortedChapters(in.file.Chapters); len(chapters) > 0 {
		tag.Chapters = trackChapters(chapters, 0, math.Inf(1), duration.Seconds())
	}
	sampleRate, channels, _ := transcodeTarget(tracks)
	sampleRate = mp3SampleRate(sampleRate)
	return &m4bToMP3Prepared{
		tracks:     tracks,
		stamps:     stamps,
		duration:   duration,
		tag:        tag.Encode(),
		sampleRate: sampleRate,
		channels:   channels,
		bitrate:    mp3Bitrate(averageBitrate(tracks), sampleRate),
	}, nil
}

type m4bToMP3Prepared struct {
	tracks []*models.FileTrack
	// stamps are the Tracks on disk at preparation.
	stamps   []os.FileInfo
	duration time.Duration
	// tag is the ID3v2 tag the MP3 starts with.
	tag        []byte
	sampleRate int
	channels   int
	bitrate    int
}

func (p *m4bToMP3Prepared) Size() (int64, bool) {
	return 0, false
}

// Write transcodes the Tracks and writes the MP3 to w as the frames come.
// Audio that came out short, or Tracks that changed meanwhile, fail it
// once the audio is sent, so the download ends in an error rather than
// looking whole.
func (p *m4bToMP3Prepared) Write(ctx context.Context, w io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, joinTimeout)
	defer cancel()

	args := append(decodeTracksArgs(p.tracks, p.sampleRate, p.channels),
		"-map_chapters", "-1",
		"-c:a", "libmp3lame", "-b:a", strconv.Itoa(p.bitrate),
		"-write_xing", "0", "-id3v2_version", "0",
		"-f", "mp3", "pipe:1",
	)
	var elapsed time.Duration
	err := ffmpeg.Transcode(ctx, w, func(out io.Writer, r io.Reader) (err error) {
		elapsed, err = p.copyFrames(ctx, out, r)
		return err
	}, args...)
	if err != nil {
		var genErr *GenerationError
		if errors.As(err, &genErr) {
			return err
		}
		return NewGenerationError(models.FileTypeMP3, err, "failed to convert the audio: "+err.Error())
	}
	if err := checkAudioDuration(models.FileTypeMP3, len(p.tracks), elapsed, p.duration); err != nil {
		return err
	}
	return tracksUnchanged(models.FileTypeMP3, p.tracks, p.stamps)
}

// copyFrames writes the tag to out, then the encoder's frames from r, and
// returns the length of the audio they hold, counted in samples.
func (p *m4bToMP3Prepared) copyFrames(ctx context.Context, out io.Writer, r io.Reader) (time.Duration, error) {
	// A frame is a few hundred bytes, too few to write on its own.
	buf := bufio.NewWriterSize(out, 64<<10)
	if _, err := buf.Write(p.tag); err != nil {
		return 0, errors.WithStack(err)
	}
	frames := mp3.NewFrameReader(r)
	var samples int64
	for {
		if err := ctx.Err(); err != nil {
			return 0, errors.WithStack(err)
		}
		frame, count, rate, err := frames.Next()
		if errors.Is(err, io.EOF) {
			return samplesDuration(samples, p.sampleRate), errors.WithStack(buf.Flush())
		}
		if err != nil {
			return 0, err
		}
		if rate != p.sampleRate {
			return 0, errors.Errorf("the encoder wrote %d Hz audio, not %d Hz", rate, p.sampleRate)
		}
		if _, err := buf.Write(frame); err != nil {
			return 0, errors.WithStack(err)
		}
		samples += int64(count)
	}
}

// samplesDuration is how long samples last at rate, without overflowing
// for a book of days.
func samplesDuration(samples int64, rate int) time.Duration {
	r := int64(rate)
	return time.Duration(samples/r)*time.Second + time.Duration(samples%r)*time.Second/time.Duration(r)
}

// lameSampleRates are the sample rates an MP3 can have.
var lameSampleRates = []int{8000, 11025, 12000, 16000, 22050, 24000, 32000, 44100, 48000}

// mp3SampleRate is the sample rate an MP3 can have nearest rate.
func mp3SampleRate(rate int) int {
	return nearest(lameSampleRates, rate)
}

// MP3 bitrates by MPEG version, which the sample rate decides.
var (
	mpeg1Bitrates  = []int{32000, 40000, 48000, 56000, 64000, 80000, 96000, 112000, 128000, 160000, 192000, 224000, 256000, 320000}
	mpeg2Bitrates  = []int{8000, 16000, 24000, 32000, 40000, 48000, 56000, 64000, 80000, 96000, 112000, 128000, 144000, 160000}
	mpeg25Bitrates = []int{8000, 16000, 24000, 32000, 40000, 48000, 56000, 64000}
)

// maxMP3Bitrate bounds an MP3's bitrate, as maxTranscodeBitrate does
// AAC's: an MP3 needs about this much to sound as AAC does at that, and a
// lossless source, which no MP3 matches, gets no more.
const maxMP3Bitrate = 192000

// mp3Bitrate is the standard bitrate, for an MP3 at sampleRate, nearest
// bitrate within maxMP3Bitrate, or 64 kbps when it isn't known.
func mp3Bitrate(bitrate, sampleRate int) int {
	if bitrate <= 0 {
		bitrate = defaultTranscodeBitrate
	}
	bitrate = min(bitrate, maxMP3Bitrate)
	switch {
	case sampleRate >= 32000:
		return nearest(mpeg1Bitrates, bitrate)
	case sampleRate >= 16000:
		return nearest(mpeg2Bitrates, bitrate)
	default:
		return nearest(mpeg25Bitrates, bitrate)
	}
}

// averageBitrate is the Tracks' average bitrate, each counting for its
// length, or alike when any of their lengths isn't known; 0 when no
// bitrate is.
func averageBitrate(tracks []*models.FileTrack) int {
	var bits, seconds, sum float64
	var count int
	weighted := true
	for _, t := range tracks {
		b := trackBitrate(t)
		if b <= 0 {
			continue
		}
		sum += float64(b)
		count++
		bits += float64(b) * t.DurationSeconds
		seconds += t.DurationSeconds
		weighted = weighted && t.DurationSeconds > 0
	}
	switch {
	case count == 0:
		return 0
	case weighted:
		return int(bits / seconds)
	default:
		return int(sum / float64(count))
	}
}

// trackBitrate is a Track's bitrate in bits per second: what its file says,
// or else its size over its length, since some encoders leave the bitrate
// out. It is 0 when neither is known.
func trackBitrate(t *models.FileTrack) int {
	if t.BitrateBps != nil && *t.BitrateBps > 0 {
		return *t.BitrateBps
	}
	if t.FilesizeBytes > 0 && t.DurationSeconds > 0 {
		return int(float64(t.FilesizeBytes) * 8 / t.DurationSeconds)
	}
	return 0
}

// nearest returns the value in sorted values nearest v, the lower on a tie.
func nearest(values []int, v int) int {
	best := values[0]
	for _, candidate := range values[1:] {
		if abs(candidate-v) < abs(best-v) {
			best = candidate
		}
	}
	return best
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
