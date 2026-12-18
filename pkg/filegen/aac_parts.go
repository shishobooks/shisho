package filegen

import (
	"bytes"
	"context"
	"io"
	"strconv"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/ffmpeg"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp4"
	"golang.org/x/sync/errgroup"
)

// ffmpeg's AAC encoder uses one core, so a transcode to AAC is encoded in
// parts at once, each in an ffmpeg of its own that holds a transcode slot.
// One ffmpeg decodes the Tracks to raw audio, which is cut into parts a
// whole number of AAC frames long, and another copies the parts' frames, in
// order, into the fragmented MP4 it writes.
//
// An encoder starts with a frame of priming, and each frame decodes
// overlapped with the one before it. So each part but the first is encoded
// with partEdgeFrames of the audio before it, each but the last with as
// many after it, and the frames those and the priming give are dropped.
// What is left matches one encoder's frames in number and timing, so the
// parts meet without a gap or a click, and only the first frame is priming,
// which the index skips (mp4.FragmentedAudio.SkipPriming).
const (
	// aacFrameSamples is how many samples an AAC frame holds, which is
	// also how many an encoder's priming is.
	aacFrameSamples = 1024
	// partSeconds is about how long a part is. At 16 bits, a minute of
	// stereo at 44.1 kHz is about 10 MB, and a part is held in memory until
	// it is encoded.
	partSeconds = 60
	// partEdgeFrames is how many frames of the audio around a part it is
	// encoded with.
	partEdgeFrames = 4
)

// pipelines holds a turn for each transcode in parts that may be under
// way at once across the server: twice as many as there are transcode
// slots, which those under way share part by part. One under way and
// waiting for a slot holds a part's audio and two ffmpeg, so a download
// behind others waits only for a part unless that many are under way. One
// waiting for its turn holds no audio and runs no ffmpeg, so a queue of
// downloads can't take the server's memory.
var pipelines = make(chan struct{}, 2*ffmpeg.TranscodeSlots())

// acquirePipeline waits for a turn to transcode in parts, or for ctx to
// end, and returns what gives it back.
func acquirePipeline(ctx context.Context) (release func(), err error) {
	select {
	case pipelines <- struct{}{}:
		return func() { <-pipelines }, nil
	case <-ctx.Done():
		return nil, errors.WithStack(ctx.Err())
	}
}

// errJoinStopped is what sending a part's frames fails with once the
// ffmpeg joining them has stopped, which says why itself.
var errJoinStopped = errors.New("the joined audio stopped being written")

// audioPart is raw audio for an encoder, with the frames of its output to
// drop and keep.
type audioPart struct {
	samples []byte
	skip    int
	// keep is how many frames to keep after those skipped, or every one
	// left when it is negative.
	keep int

	// frames are the frames kept, once encoded, or err why they weren't,
	// and done is closed then.
	frames []byte
	err    error
	done   chan struct{}
}

// encodeInParts transcodes the Tracks to AAC in parts of partFrames frames
// at once, copying the fragmented MP4 they make to out as it comes, and
// returns the audio copied, which skips its priming.
func encodeInParts(parent context.Context, tracks []*models.FileTrack, out io.Writer, partFrames int) (*mp4.FragmentedAudio, error) {
	release, err := acquirePipeline(parent)
	if err != nil {
		return nil, err
	}
	// A download whose client stops reading gives up the turn until it
	// reads again, so stalled ones can't keep every other from starting.
	turn := ffmpeg.NewYieldingWriter(parent, out, release, acquirePipeline)
	defer turn.End()
	sampleRate, channels, bitrate := transcodeTarget(tracks)
	sampleRate = aacSampleRate(sampleRate)
	encodeArgs := []string{
		"-f", "s16le", "-ar", strconv.Itoa(sampleRate), "-ac", strconv.Itoa(channels), "-i", "pipe:0",
		"-c:a", "aac", "-b:a", strconv.Itoa(bitrate), "-f", "adts", "pipe:1",
	}
	g, ctx := errgroup.WithContext(parent)
	// Parts wait here, in order, until their frames are sent: only so many
	// at once, so a slow reader doesn't have them pile up.
	parts := make(chan *audioPart, ffmpeg.TranscodeSlots()+1)
	frames, framesW := io.Pipe()

	g.Go(func() error {
		defer close(parts)
		decode := append(decodeTracksArgs(tracks, sampleRate, channels), "-c:a", "pcm_s16le", "-f", "s16le", "pipe:1")
		return ffmpeg.Pipe(ctx, nil, func(r io.Reader) error {
			return cutParts(r, 2*channels, partFrames, func(part *audioPart) error {
				select {
				case parts <- part:
				case <-ctx.Done():
					return errors.WithStack(ctx.Err())
				}
				release, err := ffmpeg.AcquireTranscode(ctx)
				if err != nil {
					return err
				}
				g.Go(func() error {
					defer close(part.done)
					defer release()
					part.err = ffmpeg.Pipe(ctx, bytes.NewReader(part.samples), func(r io.Reader) error {
						encoded, err := io.ReadAll(r)
						if err != nil {
							return errors.WithStack(err)
						}
						part.frames, err = keepFrames(encoded, part.skip, part.keep)
						return err
					}, encodeArgs...)
					part.samples = nil
					return part.err
				})
				return nil
			})
		}, decode...)
	})

	g.Go(func() (err error) {
		defer func() { framesW.CloseWithError(err) }()
		stopped := false
		for part := range parts {
			select {
			case <-part.done:
			case <-ctx.Done():
				return errors.WithStack(ctx.Err())
			}
			if part.err != nil {
				return part.err
			}
			if stopped {
				continue
			}
			if _, err := framesW.Write(part.frames); err != nil {
				if !errors.Is(err, errJoinStopped) {
					return errors.WithStack(err)
				}
				// The join stopped, and says why itself: failing here
				// first would cancel it before it could. The parts still
				// coming are dropped until then.
				stopped = true
			}
		}
		return nil
	})

	var audio *mp4.FragmentedAudio
	g.Go(func() error {
		// A join that never started leaves no one to read frames.
		defer frames.CloseWithError(errJoinStopped)
		args := append([]string{"-f", "aac", "-i", "pipe:0", "-c:a", "copy", "-bsf:a", "aac_adtstoasc"}, fragmentArgs...)
		return ffmpeg.Pipe(ctx, frames, func(r io.Reader) (err error) {
			// ffmpeg reads its input from frames until its own exit, which
			// a part still to come mustn't hold up.
			defer frames.CloseWithError(errJoinStopped)
			audio, err = mp4.CopyFragments(ctx, turn, r)
			return err
		}, args...)
	})

	if err := g.Wait(); err != nil {
		if parent.Err() != nil {
			return nil, errors.WithStack(parent.Err())
		}
		return nil, err
	}
	audio.SkipPriming(aacFrameSamples, uint32(sampleRate)) //nolint:gosec // a sample rate
	return audio, nil
}

// cutParts reads raw audio of sampleBytes a sample from r and hands each
// part of partFrames frames to encode, in order, with the audio around it
// and the frames to keep of its encoding.
func cutParts(r io.Reader, sampleBytes, partFrames int, encode func(*audioPart) error) error {
	frameBytes := aacFrameSamples * sampleBytes
	edge := partEdgeFrames * frameBytes
	// The next part starts with the end of the one before: the audio before
	// it, then the audio it was encoded with after it.
	var carried []byte
	for index := 0; ; index++ {
		lead := 0
		if index > 0 {
			lead = edge
		}
		samples := make([]byte, lead+partFrames*frameBytes+edge)
		n := copy(samples, carried)
		read, err := io.ReadFull(r, samples[n:])
		n += read
		last := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
		if err != nil && !last {
			return errors.WithStack(err)
		}
		if n == 0 {
			return nil
		}
		part := &audioPart{samples: samples[:n], done: make(chan struct{})}
		// A part's first frame is the encoder's priming, and the lead's
		// frames follow it; the first part keeps its priming.
		part.keep = partFrames
		if index == 0 {
			part.keep++
		} else {
			part.skip = partEdgeFrames + 1
		}
		if last {
			part.keep = -1
		}
		if err := encode(part); err != nil {
			return err
		}
		if last {
			return nil
		}
		carried = append(carried[:0], samples[len(samples)-2*edge:]...)
	}
}

// keepFrames returns the raw AAC encoded without its first skip frames,
// and keep frames long, or every frame left when keep is negative. It fails
// when there are fewer, which would throw off the parts after.
func keepFrames(encoded []byte, skip, keep int) ([]byte, error) {
	from, to, kept := 0, 0, 0
	for i, at := 0, 0; at < len(encoded); i++ {
		end, err := adtsFrameEnd(encoded, at)
		if err != nil {
			return nil, err
		}
		switch {
		case i < skip:
			from, to = end, end
		case keep < 0 || kept < keep:
			to = end
			kept++
		}
		at = end
	}
	if keep >= 0 && kept < keep {
		return nil, errors.Errorf("the encoder gave %d frames for a part of %d", kept, keep)
	}
	return encoded[from:to], nil
}

// adtsFrameEnd returns where the ADTS frame at start in b ends.
func adtsFrameEnd(b []byte, start int) (int, error) {
	h := b[start:]
	if len(h) < 7 || h[0] != 0xFF || h[1]&0xF0 != 0xF0 {
		return 0, errors.New("the encoder's output isn't ADTS")
	}
	if h[6]&0x03 != 0 {
		return 0, errors.New("the encoder put several AAC frames in an ADTS frame")
	}
	length := int(h[3]&0x03)<<11 | int(h[4])<<3 | int(h[5])>>5
	if length < 7 || length > len(h) {
		return 0, errors.New("the encoder's output ends partway through a frame")
	}
	return start + length, nil
}
