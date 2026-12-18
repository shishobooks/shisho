package mp3

import (
	"bufio"
	"io"

	"github.com/pkg/errors"
)

// FrameReader reads a stream that holds MPEG audio frames and nothing else,
// such as an encoder's output, a frame at a time, so a caller can cut it at
// frame boundaries as it arrives.
type FrameReader struct {
	r     *bufio.Reader
	frame []byte
}

// NewFrameReader returns a FrameReader reading r.
func NewFrameReader(r io.Reader) *FrameReader {
	return &FrameReader{r: bufio.NewReaderSize(r, 64<<10), frame: make([]byte, maxFrameLen)}
}

// Next returns the next frame, header included, with how many samples it
// holds and their sample rate. The frame's bytes are valid until the next
// call. It returns io.EOF at a clean end, after the last whole frame; a
// stream that ends inside a frame, or holds anything but frames, is an
// error.
func (f *FrameReader) Next() (frame []byte, samples, sampleRate int, err error) {
	header := f.frame[:4]
	n, err := io.ReadFull(f.r, header)
	if n == 0 && errors.Is(err, io.EOF) {
		return nil, 0, 0, io.EOF
	}
	if err != nil {
		return nil, 0, 0, errors.Wrap(err, "the audio ends inside a frame header")
	}
	h, ok := parseMPEGHeader(header)
	if !ok {
		return nil, 0, 0, errors.New("the audio holds something other than MPEG audio frames")
	}
	frame = f.frame[:h.frameLen]
	if _, err := io.ReadFull(f.r, frame[4:]); err != nil {
		return nil, 0, 0, errors.Wrap(err, "the audio ends inside a frame")
	}
	return frame, h.samplesPerFrame, h.sampleRate, nil
}
