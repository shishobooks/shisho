package filegen

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/ffmpeg"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp4"
)

// M4BJoinGenerator delivers an M4B File of several Tracks as one M4B joined
// from them by ffmpeg, with Shisho's metadata and chapters (ADR 0036). When
// every Track shares its codec, sample rate and channels the audio is
// copied; otherwise it is transcoded to AAC, in parts encoded at once
// (encodeInParts). ffmpeg writes the joined audio to a pipe in fragments,
// which go out as they come, and the index that makes them an ordinary M4B follows
// (mp4.CopyFragments), so the join streams; its size isn't known up front.
type M4BJoinGenerator struct{}

// SupportedType returns the file type this generator handles.
func (g *M4BJoinGenerator) SupportedType() string {
	return models.FileTypeM4B
}

// Generate joins the File's Tracks into one M4B at destPath. srcPath is the
// first Track's.
func (g *M4BJoinGenerator) Generate(ctx context.Context, srcPath, destPath string, book *models.Book, file *models.File) error {
	return generateFile(ctx, g, models.FileTypeM4B, srcPath, destPath, book, file)
}

// Prepare checks that every Track is a whole MP4 and builds the metadata,
// reading the first Track from src and opening the others one at a time, so
// a Track that is missing or cut short fails before anything is sent. It
// fails with a GenerationError wrapping ffmpeg.ErrUnavailable when ffmpeg
// isn't installed.
func (g *M4BJoinGenerator) Prepare(ctx context.Context, src Source, book *models.Book, file *models.File) (Prepared, error) {
	tracks, err := sortedTracks(models.FileTypeM4B, file)
	if err != nil {
		return nil, err
	}
	stamps, err := readTracks(models.FileTypeM4B, tracks, src, func(_ int, track *models.FileTrack, src Source) error {
		// A copy join lists the Tracks' paths one per line for ffmpeg.
		if strings.ContainsAny(track.Filepath, "\r\n") {
			return errors.New("its path holds a line break")
		}
		return mp4.CheckComplete(ctx, src, src.Size())
	})
	if err != nil {
		return nil, err
	}
	if err := needFFmpeg(models.FileTypeM4B, "ffmpeg is needed to join the Tracks"); err != nil {
		return nil, err
	}

	// The Tracks' own tags each describe a part, so the metadata is
	// Shisho's alone.
	duration := tracksDuration(tracks)
	m4b := &M4BGenerator{}
	meta := m4b.buildMetadata(book, file, &mp4.Metadata{Duration: duration})
	if err := m4b.loadCover(file, meta); err != nil {
		return nil, NewGenerationError(models.FileTypeM4B, err, "failed to load cover image")
	}
	join := concatTranscode
	if sharedAudioFormat(tracks) {
		join = concatCopy
	}
	return &m4bJoinPrepared{tracks: tracks, stamps: stamps, duration: duration, meta: meta, join: join}, nil
}

// readTracks has read check each Track in turn, through src for the first,
// which is the File's Original File, and opening each of the others, so a
// Track that is missing or cut short fails before anything is sent. It
// returns what is on disk at each, failing as a GenerationError for
// fileType.
func readTracks(fileType string, tracks []*models.FileTrack, src Source, read func(i int, track *models.FileTrack, src Source) error) ([]os.FileInfo, error) {
	stamps := make([]os.FileInfo, len(tracks))
	for i, track := range tracks {
		info, err := readTrack(i, track, src, read)
		if err != nil {
			return nil, NewGenerationError(fileType, err, fmt.Sprintf("failed to read Track %d: %s", i+1, err))
		}
		stamps[i] = info
	}
	return stamps, nil
}

func readTrack(i int, track *models.FileTrack, src Source, read func(i int, track *models.FileTrack, src Source) error) (os.FileInfo, error) {
	info, err := os.Stat(track.Filepath)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if i > 0 {
		f, err := OpenSource(track.Filepath)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		src = f
	}
	return info, read(i, track, src)
}

type m4bJoinPrepared struct {
	tracks []*models.FileTrack
	// stamps are the Tracks on disk at preparation.
	stamps []os.FileInfo
	// duration is the Tracks' length together.
	duration time.Duration
	meta     *mp4.Metadata
	// join runs ffmpeg over the Tracks: a copy or a transcode.
	join joinFunc
}

// joinFunc has ffmpeg join tracks into one fragmented MP4, copied to out as
// it comes (mp4.CopyFragments), and returns the audio copied, whose index
// follows it.
type joinFunc func(ctx context.Context, tracks []*models.FileTrack, out io.Writer) (*mp4.FragmentedAudio, error)

func (p *m4bJoinPrepared) Size() (int64, bool) {
	return 0, false
}

// Write joins the Tracks into w. A join that came out short, or whose Tracks
// changed meanwhile, fails before the index is written, so what was sent
// never opens as a whole audiobook.
func (p *m4bJoinPrepared) Write(ctx context.Context, w io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, joinTimeout)
	defer cancel()

	audio, err := p.join(ctx, p.tracks, w)
	if err != nil {
		return NewGenerationError(models.FileTypeM4B, err, "failed to join the Tracks: "+err.Error())
	}
	if err := p.checkDuration(audio.AudioDuration()); err != nil {
		return err
	}
	if err := tracksUnchanged(models.FileTypeM4B, p.tracks, p.stamps); err != nil {
		return err
	}
	if err := audio.WriteIndex(w, p.meta); err != nil {
		return NewGenerationError(models.FileTypeM4B, err, "failed to write file")
	}
	return nil
}

// tracksUnchanged fails, as a GenerationError for fileType, when a Track on
// disk differs from stamps, what was there when it was prepared.
func tracksUnchanged(fileType string, tracks []*models.FileTrack, stamps []os.FileInfo) error {
	for i, track := range tracks {
		info, err := os.Stat(track.Filepath)
		if err != nil || info.Size() != stamps[i].Size() || !info.ModTime().Equal(stamps[i].ModTime()) {
			return NewGenerationError(fileType, err, fmt.Sprintf("Track %d changed on disk while it was being sent", i+1))
		}
	}
	return nil
}

// checkDuration fails a join whose audio came out shorter than its Tracks,
// as when ffmpeg skips part of a damaged Track but still exits cleanly
// (-xerror can't catch it: it also fails on the out-of-order timestamps
// every copy join of AAC parts warns about). Each Track may lose a little to
// its encoder's priming.
func (p *m4bJoinPrepared) checkDuration(got time.Duration) error {
	return checkAudioDuration(models.FileTypeM4B, len(p.tracks), got, p.duration)
}

// checkAudioDuration fails, as a GenerationError for fileType, audio that
// came out shorter than the trackCount Tracks it came from, which last want
// together.
func checkAudioDuration(fileType string, trackCount int, got, want time.Duration) error {
	slack := time.Second + time.Duration(trackCount)*250*time.Millisecond
	if got >= want-slack {
		return nil
	}
	return NewGenerationError(fileType, nil, fmt.Sprintf("the converted audio is shorter than its Tracks: %s of %s",
		got.Round(time.Second), want.Round(time.Second)))
}

// tracksDuration is the Tracks' length together.
func tracksDuration(tracks []*models.FileTrack) time.Duration {
	var total float64
	for _, t := range tracks {
		total += t.DurationSeconds
	}
	return time.Duration(total * float64(time.Second))
}

// audioFormat is what a copy join needs every Track to share.
type audioFormat struct {
	codec      string
	sampleRate int
	channels   int
}

// sharedAudioFormat reports whether every Track has the same codec,
// sample rate and channels, which a copy join needs. A Track whose format
// isn't known counts as different.
func sharedAudioFormat(tracks []*models.FileTrack) bool {
	var shared audioFormat
	for i, t := range tracks {
		if t.Codec == nil || t.SampleRateHz == nil || t.Channels == nil {
			return false
		}
		format := audioFormat{codec: strings.ToLower(*t.Codec), sampleRate: *t.SampleRateHz, channels: *t.Channels}
		if i == 0 {
			shared = format
		} else if format != shared {
			return false
		}
	}
	return true
}

// fragmentArgs make ffmpeg write its output, the audio alone, to a pipe as
// it goes: an MP4 in fragments of 10 seconds. The chapters, tags and cover
// come from Shisho. delay_moov has the codec's setup written after the first
// audio, which some codecs' come from.
var fragmentArgs = []string{
	"-map_chapters", "-1",
	"-movflags", "+delay_moov+default_base_moof", "-frag_duration", "10000000",
	"-f", "mp4", "pipe:1",
}

// concatCopy joins the Tracks with ffmpeg's concat demuxer, copying the
// audio as it is.
func concatCopy(ctx context.Context, tracks []*models.FileTrack, out io.Writer) (*mp4.FragmentedAudio, error) {
	var list strings.Builder
	for _, t := range tracks {
		path, err := filepath.Abs(t.Filepath)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		// The list quotes a path in single quotes, ending the quote around
		// each single quote in it. Without the file: scheme, ffmpeg resolves
		// even an absolute path against the pipe the list comes from.
		list.WriteString("file 'file:" + strings.ReplaceAll(path, "'", `'\''`) + "'\n")
	}
	args := []string{"-f", "concat", "-safe", "0", "-protocol_whitelist", "file,pipe", "-i", "pipe:0", "-map", "0:a:0", "-c", "copy"}
	var audio *mp4.FragmentedAudio
	err := ffmpeg.Pipe(ctx, strings.NewReader(list.String()), func(r io.Reader) (err error) {
		audio, err = mp4.CopyFragments(ctx, out, r)
		return err
	}, append(args, fragmentArgs...)...)
	return audio, err
}

// AAC bitrate bounds for a transcode: the output matches the source's
// bitrate within them (ADR 0036).
const (
	minTranscodeBitrate     = 32000
	maxTranscodeBitrate     = 128000
	defaultTranscodeBitrate = 64000
)

// concatTranscode joins Tracks whose formats differ by decoding each and
// encoding the whole to AAC, at the highest sample rate and channel count
// among them (stereo at most) and their average bitrate within the bounds,
// in parts of about partSeconds at once (encodeInParts).
func concatTranscode(ctx context.Context, tracks []*models.FileTrack, out io.Writer) (*mp4.FragmentedAudio, error) {
	sampleRate, _, _ := transcodeTarget(tracks)
	// A part carries the audio at its edges, so it is no shorter than
	// they are.
	return encodeInParts(ctx, tracks, out, max(partSeconds*sampleRate/aacFrameSamples, partEdgeFrames))
}

// decodeTracksArgs are the ffmpeg arguments that decode tracks, in order, into
// one stream of audio at sampleRate with channels (one or two), for an
// encoder to follow.
func decodeTracksArgs(tracks []*models.FileTrack, sampleRate, channels int) []string {
	layout := "mono"
	if channels > 1 {
		layout = "stereo"
	}
	var args []string
	var filter strings.Builder
	for i, t := range tracks {
		args = append(args, "-i", t.Filepath)
		fmt.Fprintf(&filter, "[%d:a:0]aresample=%d,aformat=sample_rates=%d:channel_layouts=%s[a%d];", i, sampleRate, sampleRate, layout, i)
	}
	for i := range tracks {
		fmt.Fprintf(&filter, "[a%d]", i)
	}
	fmt.Fprintf(&filter, "concat=n=%d:v=0:a=1[out]", len(tracks))
	return append(args,
		"-filter_complex", filter.String(),
		"-map", "[out]",
		"-map_metadata", "-1",
	)
}

// transcodeTarget picks a transcode's sample rate, channels and bitrate.
func transcodeTarget(tracks []*models.FileTrack) (sampleRate, channels, bitrate int) {
	for _, t := range tracks {
		if t.SampleRateHz != nil {
			sampleRate = max(sampleRate, *t.SampleRateHz)
		}
		if t.Channels != nil {
			channels = max(channels, *t.Channels)
		}
	}
	if sampleRate == 0 {
		sampleRate = 44100
	}
	sampleRate = aacSampleRate(sampleRate)
	channels = min(max(channels, 1), 2)
	bitrate = defaultTranscodeBitrate
	if average := averageBitrate(tracks); average > 0 {
		bitrate = min(max(average, minTranscodeBitrate), maxTranscodeBitrate)
	}
	return sampleRate, channels, bitrate
}

// aacSampleRates are the sample rates AAC takes, in order.
var aacSampleRates = []int{7350, 8000, 11025, 12000, 16000, 22050, 24000, 32000, 44100, 48000, 64000, 88200, 96000}

// aacSampleRate is the lowest sample rate AAC takes at or above rate, or
// the highest it takes. ffmpeg would otherwise pick one itself, out of step
// with the parts encodeInParts cuts at rate.
func aacSampleRate(rate int) int {
	for _, r := range aacSampleRates {
		if r >= rate {
			return r
		}
	}
	return aacSampleRates[len(aacSampleRates)-1]
}

// joinTimeout bounds how long a join may run, waiting for its turn and the
// transcode slots included, so a wedged ffmpeg can't hold a slot forever.
const joinTimeout = 6 * time.Hour
