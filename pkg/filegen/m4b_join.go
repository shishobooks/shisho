package filegen

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/ffmpeg"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp4"
)

// M4BJoinGenerator delivers an M4B File of several Tracks as one M4B joined
// from them by ffmpeg, with Shisho's metadata and chapters (ADR 0036). When
// every Track shares its codec, sample rate and channels the audio is
// copied; otherwise it is transcoded to AAC, one transcode at a time across
// the server. ffmpeg's MP4 output can't stream, so the join is built in full
// before it is sent: it isn't a StreamGenerator, and the download cache
// builds it into its staging directory.
type M4BJoinGenerator struct{}

// SupportedType returns the file type this generator handles.
func (g *M4BJoinGenerator) SupportedType() string {
	return models.FileTypeM4B
}

// Generate joins the File's Tracks into one M4B at destPath. srcPath, the
// first Track's, is not read: the Tracks are. It fails with a
// GenerationError wrapping ffmpeg.ErrUnavailable when ffmpeg isn't
// installed.
func (g *M4BJoinGenerator) Generate(ctx context.Context, _, destPath string, book *models.Book, file *models.File) error {
	tracks := slices.Clone(file.Tracks)
	models.SortTracks(tracks)
	if len(tracks) == 0 {
		return NewGenerationError(models.FileTypeM4B, nil, "the file has no Tracks")
	}
	stamps := make([]os.FileInfo, len(tracks))
	for i, track := range tracks {
		info, err := os.Stat(track.Filepath)
		if err != nil {
			return NewGenerationError(models.FileTypeM4B, errors.WithStack(err), fmt.Sprintf("failed to read Track %d", i+1))
		}
		stamps[i] = info
	}
	if !ffmpeg.Available() {
		return NewGenerationError(models.FileTypeM4B, errors.WithStack(ffmpeg.ErrUnavailable), "ffmpeg is needed to join the Tracks")
	}

	work, err := fileutils.MkdirTemp(filepath.Dir(destPath), "."+filepath.Base(destPath)+".join-*", 0o700)
	if err != nil {
		return NewGenerationError(models.FileTypeM4B, err, "failed to create a directory for the join")
	}
	defer os.RemoveAll(work)
	joined := filepath.Join(work, "joined.m4b")

	expected := tracksDuration(tracks)
	chapters, err := writeChapterMetadata(work, file.Chapters, expected)
	if err != nil {
		return NewGenerationError(models.FileTypeM4B, err, "failed to write the chapters for the join")
	}

	joinCtx, cancel := context.WithTimeout(ctx, joinTimeout)
	defer cancel()
	if sharedAudioFormat(tracks) {
		err = concatCopy(joinCtx, work, tracks, chapters, joined)
	} else {
		err = concatTranscode(joinCtx, tracks, chapters, joined)
	}
	if err != nil {
		return NewGenerationError(models.FileTypeM4B, err, "failed to join the Tracks")
	}
	if err := checkJoinedDuration(ctx, joined, expected, len(tracks)); err != nil {
		return NewGenerationError(models.FileTypeM4B, err, "the joined file is shorter than its Tracks")
	}
	for i, track := range tracks {
		info, err := os.Stat(track.Filepath)
		if err != nil || info.Size() != stamps[i].Size() || !info.ModTime().Equal(stamps[i].ModTime()) {
			return NewGenerationError(models.FileTypeM4B, err, "a Track changed on disk while the Tracks were joined")
		}
	}

	// The joined file is the source of an ordinary M4B; the File's
	// chapters are already in File-wide times.
	return (&M4BGenerator{}).Generate(ctx, joined, destPath, book, file)
}

// tracksDuration is the Tracks' length together.
func tracksDuration(tracks []*models.FileTrack) time.Duration {
	var total float64
	for _, t := range tracks {
		total += t.DurationSeconds
	}
	return time.Duration(total * float64(time.Second))
}

// checkJoinedDuration fails a join whose audio came out shorter than its
// Tracks, as when ffmpeg skips part of a damaged Track but still exits
// cleanly (-xerror can't catch it: it also fails on the out-of-order
// timestamps every copy join of AAC parts warns about). It measures the
// audio's samples, not the movie's duration, which the chapter track and a
// gap in the timestamps lengthen. Each Track may lose a little to its
// encoder's priming.
func checkJoinedDuration(ctx context.Context, joined string, expected time.Duration, tracks int) error {
	if err := ctx.Err(); err != nil {
		return errors.WithStack(err)
	}
	got, err := mp4.AudioSampleDuration(joined)
	if err != nil {
		return err
	}
	slack := time.Second + time.Duration(tracks)*250*time.Millisecond
	if got < expected-slack {
		return errors.Errorf("joined %s of %s", got.Round(time.Second), expected.Round(time.Second))
	}
	return nil
}

// writeChapterMetadata writes the File's chapters as an ffmetadata file in
// work and returns its path, or "" when the File has none. ffmpeg needs
// them while it joins to write the MP4 chapter track players read, which
// the M4B rewrite afterwards only updates (pkg/mp4).
func writeChapterMetadata(work string, chapters []*models.Chapter, duration time.Duration) (string, error) {
	converted := convertModelChaptersToMP4(chapters, duration)
	if len(converted) == 0 {
		return "", nil
	}
	var b strings.Builder
	b.WriteString(";FFMETADATA1\n")
	for _, ch := range converted {
		end := max(ch.End, ch.Start)
		fmt.Fprintf(&b, "[CHAPTER]\nTIMEBASE=1/1000\nSTART=%d\nEND=%d\ntitle=%s\n",
			ch.Start.Milliseconds(), end.Milliseconds(), ffmetadataEscape(ch.Title))
	}
	path := filepath.Join(work, "chapters.txt")
	return path, errors.WithStack(os.WriteFile(path, []byte(b.String()), 0o600))
}

// ffmetadataEscape escapes the characters an ffmetadata value can't hold
// as they are.
func ffmetadataEscape(value string) string {
	var b strings.Builder
	for _, r := range value {
		switch r {
		case '=', ';', '#', '\\', '\n':
			b.WriteRune('\\')
		case '\r':
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// chapterArgs maps the chapters at ffmetadata input index input, or drops
// every input's chapters when there are none.
func chapterArgs(chapters string, input int) (inputs, mapping []string) {
	if chapters == "" {
		return nil, []string{"-map_chapters", "-1"}
	}
	return []string{"-f", "ffmetadata", "-i", chapters}, []string{"-map_chapters", strconv.Itoa(input)}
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

// concatCopy joins the Tracks with ffmpeg's concat demuxer, copying the
// audio as it is. Only the audio is kept: the chapters and cover come from
// Shisho.
func concatCopy(ctx context.Context, work string, tracks []*models.FileTrack, chapters, out string) error {
	var list strings.Builder
	for _, t := range tracks {
		if strings.ContainsAny(t.Filepath, "\r\n") {
			return errors.Errorf("a Track's path holds a line break: %q", t.Filepath)
		}
		// The list resolves a relative path against its own directory.
		path, err := filepath.Abs(t.Filepath)
		if err != nil {
			return errors.WithStack(err)
		}
		// The concat list quotes a path in single quotes, ending the quote
		// around each single quote in it.
		list.WriteString("file '" + strings.ReplaceAll(path, "'", `'\''`) + "'\n")
	}
	listPath := filepath.Join(work, "tracks.txt")
	if err := os.WriteFile(listPath, []byte(list.String()), 0o600); err != nil {
		return errors.WithStack(err)
	}
	chapterInputs, chapterMapping := chapterArgs(chapters, 1)
	args := append([]string{"-f", "concat", "-safe", "0", "-i", listPath}, chapterInputs...)
	args = append(args, "-map", "0:a", "-c", "copy")
	args = append(args, chapterMapping...)
	return ffmpeg.Run(ctx, append(args, "-f", "mp4", out)...)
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
// It waits for the server's transcode slot first.
func concatTranscode(ctx context.Context, tracks []*models.FileTrack, chapters, out string) error {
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
	chapterInputs, chapterMapping := chapterArgs(chapters, len(tracks))
	args = append(args, chapterInputs...)
	args = append(args,
		"-filter_complex", filter.String(),
		"-map", "[out]",
		"-c:a", "aac", "-b:a", strconv.Itoa(bitrate),
	)
	args = append(args, chapterMapping...)
	args = append(args, "-f", "mp4", out)

	release, err := ffmpeg.AcquireTranscode(ctx)
	if err != nil {
		return err
	}
	defer release()
	return ffmpeg.Run(ctx, args...)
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
