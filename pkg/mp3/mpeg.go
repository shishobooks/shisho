package mp3

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"math"
	"math/bits"
	"time"

	"github.com/pkg/errors"
)

// ErrNoAudio is returned for a file with no MPEG audio frames.
var ErrNoAudio = errors.New("no MPEG audio frames found")

// MPEG audio versions.
const (
	mpeg1  = 1
	mpeg2  = 2
	mpeg25 = 25
)

// maxSyncSearch bounds how far past the ID3v2 tag the first audio frame is
// looked for, so a file that isn't audio isn't read end to end.
const maxSyncSearch = 1 << 20

// maxFrameLen is larger than any MPEG audio frame (Layer II/III at 448
// kbps and 32 kHz with padding is 2017 bytes; Layer I is shorter).
const maxFrameLen = 4096

// mpegHeader is a decoded MPEG audio frame header.
type mpegHeader struct {
	version         int
	layer           int
	hasCRC          bool
	bitrate         int // bits per second
	sampleRate      int
	channels        int
	frameLen        int // bytes, header included
	samplesPerFrame int
}

// Bitrates in kbps by [table][index]; index 0 (free format) and 15 (bad)
// are unsupported.
var bitrateTables = [5][16]int{
	{0, 32, 64, 96, 128, 160, 192, 224, 256, 288, 320, 352, 384, 416, 448, 0}, // MPEG-1 Layer I
	{0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384, 0},    // MPEG-1 Layer II
	{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0},     // MPEG-1 Layer III
	{0, 32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256, 0},    // MPEG-2/2.5 Layer I
	{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0},         // MPEG-2/2.5 Layer II and III
}

var sampleRates = map[int][3]int{
	mpeg1:  {44100, 48000, 32000},
	mpeg2:  {22050, 24000, 16000},
	mpeg25: {11025, 12000, 8000},
}

// parseMPEGHeader decodes the 4-byte frame header at the start of b,
// reporting false when it isn't a valid one.
func parseMPEGHeader(b []byte) (mpegHeader, bool) {
	if len(b) < 4 || b[0] != 0xFF || b[1]&0xE0 != 0xE0 {
		return mpegHeader{}, false
	}
	var h mpegHeader
	switch (b[1] >> 3) & 0x03 {
	case 0:
		h.version = mpeg25
	case 2:
		h.version = mpeg2
	case 3:
		h.version = mpeg1
	default:
		return mpegHeader{}, false
	}
	switch (b[1] >> 1) & 0x03 {
	case 1:
		h.layer = 3
	case 2:
		h.layer = 2
	case 3:
		h.layer = 1
	default:
		return mpegHeader{}, false
	}
	h.hasCRC = b[1]&0x01 == 0

	bitrateIndex := b[2] >> 4
	rateIndex := (b[2] >> 2) & 0x03
	padding := int((b[2] >> 1) & 0x01)
	if bitrateIndex == 0 || bitrateIndex == 15 || rateIndex == 3 {
		return mpegHeader{}, false
	}
	var table int
	switch {
	case h.version == mpeg1:
		table = h.layer - 1
	case h.layer == 1:
		table = 3
	default:
		table = 4
	}
	h.bitrate = bitrateTables[table][bitrateIndex] * 1000
	h.sampleRate = sampleRates[h.version][rateIndex]

	h.channels = 2
	if b[3]>>6 == 0x03 {
		h.channels = 1
	}

	switch {
	case h.layer == 1:
		h.samplesPerFrame = 384
		h.frameLen = (12*h.bitrate/h.sampleRate + padding) * 4
	case h.layer == 3 && h.version != mpeg1:
		h.samplesPerFrame = 576
		h.frameLen = 72*h.bitrate/h.sampleRate + padding
	default:
		h.samplesPerFrame = 1152
		h.frameLen = 144*h.bitrate/h.sampleRate + padding
	}
	if h.frameLen < 4 {
		return mpegHeader{}, false
	}
	return h, true
}

// follows reports whether o can be the frame after h in the same stream.
func (h mpegHeader) follows(o mpegHeader) bool {
	return h.version == o.version && h.layer == o.layer && h.sampleRate == o.sampleRate
}

func (h mpegHeader) codec() string {
	switch h.layer {
	case 1:
		return "MP1"
	case 2:
		return "MP2"
	default:
		return "MP3"
	}
}

// sideInfoLen is the size of a Layer III frame's side information, which
// a Xing header follows.
func (h mpegHeader) sideInfoLen() int {
	switch {
	case h.version == mpeg1 && h.channels == 1:
		return 17
	case h.version == mpeg1:
		return 32
	case h.channels == 1:
		return 9
	default:
		return 17
	}
}

// audioInfo is what the audio stream says about itself.
type audioInfo struct {
	codec      string
	sampleRate int
	channels   int
	duration   time.Duration
	bitrate    int
}

// vbrHeader is the frame count (and byte count, when known) from a Xing,
// Info, or VBRI header in the first frame, plus the encoder delay and
// padding a LAME tag records.
type vbrHeader struct {
	frames     int64
	bytes      int64
	trimSample int64 // encoder delay plus padding
	// isInfoFrame is set when the first frame holds the header rather than
	// audio, so a frame walk shouldn't count it.
	isInfoFrame bool
}

// readAudio reads the audio between start and end (the ID3v2 tag before it
// and trailing tags after it excluded).
func readAudio(ctx context.Context, r io.ReaderAt, start, end int64) (audioInfo, error) {
	first, offset, err := findFirstFrame(r, start, end)
	if err != nil {
		return audioInfo{}, err
	}
	info := audioInfo{
		codec:      first.codec(),
		sampleRate: first.sampleRate,
		channels:   first.channels,
	}

	frameBytes := make([]byte, min(int64(first.frameLen), end-offset))
	if _, err := r.ReadAt(frameBytes, offset); err != nil && !errors.Is(err, io.EOF) {
		return audioInfo{}, errors.WithStack(err)
	}
	vbr := parseVBRHeader(first, frameBytes)

	frames := vbr.frames
	if frames == 0 {
		frames, err = countFrames(ctx, r, first, offset, end)
		if err != nil {
			return audioInfo{}, err
		}
		if vbr.isInfoFrame && frames > 0 {
			frames--
		}
	}

	samples := frames * int64(first.samplesPerFrame)
	if vbr.frames > 0 && vbr.trimSample > 0 && vbr.trimSample < samples {
		samples -= vbr.trimSample
	}
	if samples > 0 {
		info.duration = time.Duration(mulDiv(samples, int64(time.Second), int64(first.sampleRate)))
	}

	audioBytes := vbr.bytes
	if audioBytes <= 0 {
		audioBytes = end - offset
	}
	if info.duration > 0 && audioBytes > 0 {
		info.bitrate = int(mulDiv(audioBytes*8, int64(time.Second), int64(info.duration)))
	} else {
		info.bitrate = first.bitrate
	}
	return info, nil
}

// mulDiv returns a*b/c, truncated, without overflowing on the product: a
// long audiobook's sample count or byte count times the nanoseconds in a
// second passes int64's range. It saturates at the largest int64 when the
// quotient doesn't fit, and returns 0 for a negative a or b or a c that
// isn't positive.
func mulDiv(a, b, c int64) int64 {
	if a < 0 || b < 0 || c <= 0 {
		return 0
	}
	hi, lo := bits.Mul64(uint64(a), uint64(b))
	if hi >= uint64(c) {
		return math.MaxInt64
	}
	q, _ := bits.Div64(hi, lo, uint64(c))
	if q > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(q)
}

// findFirstFrame finds the first frame header between start and end whose
// successor lines up, skipping junk and any further ID3v2 tag. A lone frame
// that ends exactly at end counts too.
func findFirstFrame(r io.ReaderAt, start, end int64) (mpegHeader, int64, error) {
	window := min(end-start, int64(maxSyncSearch+maxFrameLen+4))
	if window < 4 {
		return mpegHeader{}, 0, errors.WithStack(ErrNoAudio)
	}
	buf := make([]byte, window)
	n, err := r.ReadAt(buf, start)
	if err != nil && !errors.Is(err, io.EOF) {
		return mpegHeader{}, 0, errors.WithStack(err)
	}
	buf = buf[:n]

	for i := 0; i+4 <= len(buf) && i <= maxSyncSearch; i++ {
		if h, ok := parseID3v2Header(buf[i:]); ok {
			// Some files carry a second ID3v2 tag: skip it whole.
			i += int(h.totalSize()) - 1
			continue
		}
		h, ok := parseMPEGHeader(buf[i:])
		if !ok {
			continue
		}
		offset := start + int64(i)
		next := offset + int64(h.frameLen)
		if next == end {
			return h, offset, nil
		}
		if next+4 > end {
			continue
		}
		var nextHead []byte
		if rel := next - start; rel+4 <= int64(len(buf)) {
			nextHead = buf[rel : rel+4]
		} else {
			nextHead = make([]byte, 4)
			if _, err := r.ReadAt(nextHead, next); err != nil {
				continue
			}
		}
		if o, ok := parseMPEGHeader(nextHead); ok && h.follows(o) {
			return h, offset, nil
		}
	}
	return mpegHeader{}, 0, errors.WithStack(ErrNoAudio)
}

// parseVBRHeader reads a Xing/Info or VBRI header from the first frame.
func parseVBRHeader(h mpegHeader, frame []byte) vbrHeader {
	xingOffsets := []int{4 + h.sideInfoLen()}
	if h.hasCRC {
		xingOffsets = append([]int{6 + h.sideInfoLen()}, xingOffsets...)
	}
	for _, off := range xingOffsets {
		if off+8 > len(frame) {
			continue
		}
		magic := string(frame[off : off+4])
		if magic != "Xing" && magic != "Info" {
			continue
		}
		return parseXing(frame[off:])
	}

	// A VBRI header always sits 32 bytes after the frame header.
	const vbriOffset = 36
	if vbriOffset+18 <= len(frame) && string(frame[vbriOffset:vbriOffset+4]) == "VBRI" {
		b := frame[vbriOffset:]
		return vbrHeader{
			bytes:       int64(binary.BigEndian.Uint32(b[10:14])),
			frames:      int64(binary.BigEndian.Uint32(b[14:18])),
			isInfoFrame: true,
		}
	}
	return vbrHeader{}
}

// Xing header flags.
const (
	xingFlagFrames  = 0x01
	xingFlagBytes   = 0x02
	xingFlagTOC     = 0x04
	xingFlagQuality = 0x08
)

// parseXing parses a Xing or Info header (b starts at its magic) and the
// LAME tag that follows it when an encoder from the LAME family wrote one.
func parseXing(b []byte) vbrHeader {
	v := vbrHeader{isInfoFrame: true}
	flags := binary.BigEndian.Uint32(b[4:8])
	pos := 8
	if flags&xingFlagFrames != 0 {
		if pos+4 > len(b) {
			return v
		}
		v.frames = int64(binary.BigEndian.Uint32(b[pos:]))
		pos += 4
	}
	if flags&xingFlagBytes != 0 {
		if pos+4 > len(b) {
			return v
		}
		v.bytes = int64(binary.BigEndian.Uint32(b[pos:]))
		pos += 4
	}
	if flags&xingFlagTOC != 0 {
		pos += 100
	}
	if flags&xingFlagQuality != 0 {
		pos += 4
	}

	// The LAME tag: a 9-byte encoder version, then fields up to the 12-bit
	// encoder delay and 12-bit padding at byte 21.
	if pos+24 <= len(b) && isLAMEFamily(b[pos:pos+4]) {
		d := b[pos+21:]
		delay := int64(d[0])<<4 | int64(d[1])>>4
		padding := int64(d[1]&0x0F)<<8 | int64(d[2])
		v.trimSample = delay + padding
	}
	return v
}

// isLAMEFamily reports whether an encoder version string is LAME's, or
// FFmpeg's (which writes the LAME tag as "Lavc" or "Lavf").
func isLAMEFamily(b []byte) bool {
	s := string(b)
	return s == "LAME" || s == "Lavc" || s == "Lavf" || s[:3] == "L3."
}

// countFrames walks the frames from offset to end, streaming the file, and
// returns how many there are. After junk it resyncs on a header whose
// successor lines up.
func countFrames(ctx context.Context, r io.ReaderAt, first mpegHeader, offset, end int64) (int64, error) {
	br := bufio.NewReaderSize(io.NewSectionReader(r, offset, end-offset), 64<<10)
	var frames int64
	synced := true
	for {
		if frames%4096 == 0 {
			if err := ctx.Err(); err != nil {
				return 0, errors.WithStack(err)
			}
		}
		head, err := br.Peek(4)
		if len(head) < 4 {
			if err != nil && !errors.Is(err, io.EOF) {
				return 0, errors.WithStack(err)
			}
			return frames, nil
		}
		h, ok := parseMPEGHeader(head)
		if ok && !first.follows(h) {
			ok = false
		}
		if ok && !synced {
			buf, _ := br.Peek(h.frameLen + 4)
			switch {
			case len(buf) == h.frameLen:
				// The last frame.
			case len(buf) < h.frameLen+4:
				ok = false
			default:
				o, nextOK := parseMPEGHeader(buf[h.frameLen:])
				ok = nextOK && h.follows(o)
			}
		}
		if !ok {
			synced = false
			if _, err := br.Discard(1); err != nil {
				return frames, nil
			}
			continue
		}
		synced = true
		discarded, err := br.Discard(h.frameLen)
		if discarded < h.frameLen {
			// A truncated final frame still plays what it holds.
			frames++
			if err != nil && !errors.Is(err, io.EOF) {
				return 0, errors.WithStack(err)
			}
			return frames, nil
		}
		frames++
	}
}
