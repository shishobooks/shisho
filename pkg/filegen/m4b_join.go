package filegen

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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
// copied; otherwise it is transcoded to AAC, two transcodes at most at once
// across the server. ffmpeg writes the joined audio to a pipe in fragments, which
// go out as they come, and the index that makes them an ordinary M4B follows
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
	tracks := slices.Clone(file.Tracks)
	models.SortTracks(tracks)
	if len(tracks) == 0 {
		return nil, NewGenerationError(models.FileTypeM4B, nil, "the file has no Tracks")
	}
	stamps := make([]os.FileInfo, len(tracks))
	for i, track := range tracks {
		info, err := checkTrack(ctx, track, i == 0, src)
		if err != nil {
			return nil, NewGenerationError(models.FileTypeM4B, err, fmt.Sprintf("failed to read Track %d: %s", i+1, err))
		}
		stamps[i] = info
	}
	if !ffmpeg.Available() {
		return nil, NewGenerationError(models.FileTypeM4B, errors.WithStack(ffmpeg.ErrUnavailable), "ffmpeg is needed to join the Tracks")
	}

	// The Tracks' own tags each describe a part, so the metadata is
	// Shisho's alone.
	duration := tracksDuration(tracks)
	m4b := &M4BGenerator{}
	meta := m4b.buildMetadata(book, file, &mp4.Metadata{Duration: duration})
	if err := m4b.loadCover(file, meta); err != nil {
		return nil, NewGenerationError(models.FileTypeM4B, err, "failed to load cover image")
	}
	return &m4bJoinPrepared{tracks: tracks, stamps: stamps, duration: duration, meta: meta}, nil
}

// checkTrack checks that track is a whole MP4, reading it through src for
// the first Track, and returns what is on disk there.
func checkTrack(ctx context.Context, track *models.FileTrack, first bool, src Source) (os.FileInfo, error) {
	if strings.ContainsAny(track.Filepath, "\r\n") {
		return nil, errors.New("its path holds a line break")
	}
	info, err := os.Stat(track.Filepath)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if !first {
		f, err := OpenSource(track.Filepath)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		src = f
	}
	return info, mp4.CheckComplete(ctx, src, src.Size())
}

type m4bJoinPrepared struct {
	tracks []*models.FileTrack
	// stamps are the Tracks on disk at preparation.
	stamps []os.FileInfo
	// duration is the Tracks' length together.
	duration time.Duration
	meta     *mp4.Metadata
}

func (p *m4bJoinPrepared) Size() (int64, bool) {
	return 0, false
}

// Write joins the Tracks into w. A join that came out short, or whose Tracks
// changed meanwhile, fails before the index is written, so what was sent
// never opens as a whole audiobook.
func (p *m4bJoinPrepared) Write(ctx context.Context, w io.Writer) error {
	ctx, cancel := context.WithTimeout(ctx, joinTimeout)
	defer cancel()

	var audio *mp4.FragmentedAudio
	join := concatTranscode
	if sharedAudioFormat(p.tracks) {
		join = concatCopy
	}
	err := join(ctx, p.tracks, w, func(w io.Writer, r io.Reader) (err error) {
		audio, err = mp4.CopyFragments(ctx, w, r)
		return err
	})
	if err != nil {
		return NewGenerationError(models.FileTypeM4B, err, "failed to join the Tracks: "+err.Error())
	}
	if err := p.checkDuration(audio.AudioDuration()); err != nil {
		return err
	}
	for i, track := range p.tracks {
		info, err := os.Stat(track.Filepath)
		if err != nil || info.Size() != p.stamps[i].Size() || !info.ModTime().Equal(p.stamps[i].ModTime()) {
			return NewGenerationError(models.FileTypeM4B, err, fmt.Sprintf("Track %d changed on disk while it was being sent", i+1))
		}
	}
	if err := audio.WriteIndex(w, p.meta); err != nil {
		return NewGenerationError(models.FileTypeM4B, err, "failed to write file")
	}
	return nil
}

// checkDuration fails a join whose audio came out shorter than its Tracks,
// as when ffmpeg skips part of a damaged Track but still exits cleanly
// (-xerror can't catch it: it also fails on the out-of-order timestamps
// every copy join of AAC parts warns about). Each Track may lose a little to
// its encoder's priming.
func (p *m4bJoinPrepared) checkDuration(got time.Duration) error {
	slack := time.Second + time.Duration(len(p.tracks))*250*time.Millisecond
	if got >= p.duration-slack {
		return nil
	}
	return NewGenerationError(models.FileTypeM4B, nil, fmt.Sprintf("the joined audio is shorter than its Tracks: %s of %s",
		got.Round(time.Second), p.duration.Round(time.Second)))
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

// copyFunc moves ffmpeg's output from r to w.
type copyFunc func(w io.Writer, r io.Reader) error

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
// audio as it is, and has move send the output to out.
func concatCopy(ctx context.Context, tracks []*models.FileTrack, out io.Writer, move copyFunc) error {
	var list strings.Builder
	for _, t := range tracks {
		path, err := filepath.Abs(t.Filepath)
		if err != nil {
			return errors.WithStack(err)
		}
		// The list quotes a path in single quotes, ending the quote around
		// each single quote in it. Without the file: scheme, ffmpeg resolves
		// even an absolute path against the pipe the list comes from.
		list.WriteString("file 'file:" + strings.ReplaceAll(path, "'", `'\''`) + "'\n")
	}
	args := []string{"-f", "concat", "-safe", "0", "-protocol_whitelist", "file,pipe", "-i", "pipe:0", "-map", "0:a:0", "-c", "copy"}
	return ffmpeg.Pipe(ctx, strings.NewReader(list.String()), func(r io.Reader) error { return move(out, r) }, append(args, fragmentArgs...)...)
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
// among them (stereo at most) and their average bitrate within the bounds.
// It waits for one of the server's transcode slots first, and has move send
// the output to out.
func concatTranscode(ctx context.Context, tracks []*models.FileTrack, out io.Writer, move copyFunc) error {
	sampleRate, channels, bitrate := transcodeTarget(tracks)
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
	args = append(args,
		"-filter_complex", filter.String(),
		"-map", "[out]",
		"-c:a", "aac", "-b:a", strconv.Itoa(bitrate),
	)

	return ffmpeg.Transcode(ctx, out, move, append(args, fragmentArgs...)...)
}

// transcodeTarget picks a transcode's sample rate, channels and bitrate.
func transcodeTarget(tracks []*models.FileTrack) (sampleRate, channels, bitrate int) {
	var bitrateSum, bitrateCount int
	for _, t := range tracks {
		if t.SampleRateHz != nil {
			sampleRate = max(sampleRate, *t.SampleRateHz)
		}
		if t.Channels != nil {
			channels = max(channels, *t.Channels)
		}
		if t.BitrateBps != nil && *t.BitrateBps > 0 {
			bitrateSum += *t.BitrateBps
			bitrateCount++
		}
	}
	if sampleRate == 0 {
		sampleRate = 44100
	}
	channels = min(max(channels, 1), 2)
	bitrate = defaultTranscodeBitrate
	if bitrateCount > 0 {
		bitrate = min(max(bitrateSum/bitrateCount, minTranscodeBitrate), maxTranscodeBitrate)
	}
	return sampleRate, channels, bitrate
}

// joinTimeout bounds how long a join may run, waiting for the transcode
// slot included, so a wedged ffmpeg can't hold the slot forever.
const joinTimeout = 6 * time.Hour
