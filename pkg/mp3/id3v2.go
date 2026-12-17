package mp3

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
	"strings"

	"github.com/pkg/errors"
)

const id3v2HeaderSize = 10

// minInflateBudget is the least a tag's compressed frames may inflate to
// in all. A larger tag may inflate to twice its own size, which covers
// compressed pictures (incompressible, so about their stored size).
const minInflateBudget = 16 << 20

// inflateBudget is how many bytes a tag's zlib-compressed frames may still
// inflate to, shared by every frame in the tag (CHAP sub-frames included),
// so a run of corrupt or hostile frames can't claim gigabytes between them.
type inflateBudget struct {
	remaining int
}

func newInflateBudget(tagSize int) *inflateBudget {
	return &inflateBudget{remaining: max(minInflateBudget, 2*tagSize)}
}

// id3Frame is one ID3v2 frame with its flags undone (unsynchronisation,
// compression, data length indicators). ID3v2.2 frames carry the v2.3 ID of
// the frame they correspond to.
type id3Frame struct {
	id   string
	data []byte
}

// id3v2Tag is a parsed ID3v2 tag.
type id3v2Tag struct {
	major  byte
	frames []id3Frame
	// budget limits inflating the compressed sub-frames of CHAP frames,
	// which are parsed only when chapters are read.
	budget *inflateBudget
}

// id3v2Header is the fixed 10-byte header at the start of an ID3v2 tag.
type id3v2Header struct {
	major byte
	flags byte
	size  int64 // bytes after the header, excluding any footer
}

// Tag header flags.
const (
	tagFlagUnsync   = 0x80
	tagFlagExtended = 0x40
	tagFlagFooter   = 0x10 // v2.4 only
)

// parseID3v2Header parses a tag header, reporting false when b isn't one.
func parseID3v2Header(b []byte) (id3v2Header, bool) {
	if len(b) < id3v2HeaderSize || string(b[:3]) != "ID3" {
		return id3v2Header{}, false
	}
	major := b[3]
	if major < 2 || major > 4 || b[4] == 0xFF {
		return id3v2Header{}, false
	}
	size, ok := syncsafe(b[6:10])
	if !ok {
		return id3v2Header{}, false
	}
	return id3v2Header{major: major, flags: b[5], size: int64(size)}, true
}

// totalSize is the number of bytes the tag occupies in the file.
func (h id3v2Header) totalSize() int64 {
	n := id3v2HeaderSize + h.size
	if h.major == 4 && h.flags&tagFlagFooter != 0 {
		n += id3v2HeaderSize
	}
	return n
}

// syncsafe decodes a 4-byte synchsafe integer (7 bits per byte).
func syncsafe(b []byte) (int, bool) {
	n := 0
	for _, c := range b[:4] {
		if c&0x80 != 0 {
			return 0, false
		}
		n = n<<7 | int(c)
	}
	return n, true
}

// removeUnsync undoes ID3v2 unsynchronisation: every 0xFF 0x00 becomes 0xFF.
func removeUnsync(b []byte) []byte {
	if !bytes.Contains(b, []byte{0xFF, 0x00}) {
		return b
	}
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		out = append(out, b[i])
		if b[i] == 0xFF && i+1 < len(b) && b[i+1] == 0x00 {
			i++
		}
	}
	return out
}

// readID3v2 reads the ID3v2 tag at the start of r, if there is one. It
// returns the tag (nil when there is none) and the offset just past it,
// where the audio should begin.
func readID3v2(r io.ReaderAt, fileSize int64) (*id3v2Tag, int64, error) {
	head := make([]byte, id3v2HeaderSize)
	if _, err := r.ReadAt(head, 0); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, 0, nil
		}
		return nil, 0, errors.WithStack(err)
	}
	h, ok := parseID3v2Header(head)
	if !ok {
		return nil, 0, nil
	}
	end := h.totalSize()
	size := h.size
	if id3v2HeaderSize+size > fileSize {
		// A truncated file: read what there is.
		size = max(fileSize-id3v2HeaderSize, 0)
		end = fileSize
	}
	body := make([]byte, size)
	if _, err := r.ReadAt(body, id3v2HeaderSize); err != nil && !errors.Is(err, io.EOF) {
		return nil, 0, errors.WithStack(err)
	}
	return parseID3v2Body(h, body), end, nil
}

// parseID3v2Body parses the frames of a tag whose header is h. A malformed
// frame ends the walk; the frames before it are kept.
func parseID3v2Body(h id3v2Header, body []byte) *id3v2Tag {
	tag := &id3v2Tag{major: h.major, budget: newInflateBudget(len(body))}

	// Before v2.4, unsynchronisation applies to the whole tag. In v2.4 it
	// is per frame, and the tag flag only says every frame has it.
	if h.major < 4 && h.flags&tagFlagUnsync != 0 {
		body = removeUnsync(body)
	}

	if h.flags&tagFlagExtended != 0 {
		switch h.major {
		case 2:
			// In v2.2 this bit means the tag is compressed, which no
			// scheme was ever defined for.
			return tag
		case 3:
			if len(body) < 4 {
				return tag
			}
			n := int(binary.BigEndian.Uint32(body)) + 4
			if n > len(body) {
				return tag
			}
			body = body[n:]
		case 4:
			if len(body) < 4 {
				return tag
			}
			n, ok := syncsafe(body)
			if !ok || n < 6 || n > len(body) {
				return tag
			}
			body = body[n:]
		}
	}

	tag.frames = parseFrames(h.major, body, h.major == 4 && h.flags&tagFlagUnsync != 0, tag.budget)
	return tag
}

// parseFrames parses a run of frames in the layout of ID3v2.major, stopping
// at padding or the first malformed frame. CHAP and CTOC sub-frames use it
// too. tagUnsync marks a v2.4 tag whose every frame is unsynchronised, and
// budget is what compressed frames may still inflate to.
func parseFrames(major byte, b []byte, tagUnsync bool, budget *inflateBudget) []id3Frame {
	var frames []id3Frame
	for len(b) > 0 {
		var (
			f    id3Frame
			n    int
			ok   bool
			keep bool
		)
		if major == 2 {
			f, n, ok = parseFrameV22(b)
			keep = ok && f.id != ""
		} else {
			f, n, keep, ok = parseFrameV23V24(major, b, tagUnsync, budget)
		}
		if !ok {
			break
		}
		if keep {
			frames = append(frames, f)
		}
		b = b[n:]
	}
	return frames
}

// v22FrameIDs maps the three-letter IDs of ID3v2.2 to their v2.3 frames,
// for the frames this package reads.
var v22FrameIDs = map[string]string{
	"TT1": "TIT1",
	"TT2": "TIT2",
	"TAL": "TALB",
	"TP1": "TPE1",
	"TP2": "TPE2",
	"TCM": "TCOM",
	"TCO": "TCON",
	"TPB": "TPUB",
	"TYE": "TYER",
	"TDA": "TDAT",
	"TRK": "TRCK",
	"TPA": "TPOS",
	"TLA": "TLAN",
	"TXX": "TXXX",
	"WAF": "WOAF",
	"COM": "COMM",
	"PIC": "PIC",
	"GP1": "GRP1",
	"MVN": "MVNM",
	"MVI": "MVIN",
}

// parseFrameV22 parses one ID3v2.2 frame: a 3-byte ID and a 3-byte size.
// Frames this package doesn't read come back with an empty ID.
func parseFrameV22(b []byte) (id3Frame, int, bool) {
	if len(b) < 6 || !validFrameID(b[:3]) {
		return id3Frame{}, 0, false
	}
	size := int(b[3])<<16 | int(b[4])<<8 | int(b[5])
	if 6+size > len(b) {
		return id3Frame{}, 0, false
	}
	return id3Frame{id: v22FrameIDs[string(b[:3])], data: b[6 : 6+size]}, 6 + size, true
}

// Frame format flags (the second flag byte) in ID3v2.3.
const (
	v23FlagCompressed = 0x80
	v23FlagEncrypted  = 0x40
	v23FlagGrouping   = 0x20
)

// Frame format flags (the second flag byte) in ID3v2.4.
const (
	v24FlagGrouping   = 0x40
	v24FlagCompressed = 0x08
	v24FlagEncrypted  = 0x04
	v24FlagUnsync     = 0x02
	v24FlagDataLength = 0x01
)

// parseFrameV23V24 parses one ID3v2.3 or v2.4 frame. It returns the frame,
// the bytes it occupies, whether to keep it (an encrypted frame, or one
// that fails to inflate within budget, is skipped), and whether the walk
// can go on.
func parseFrameV23V24(major byte, b []byte, tagUnsync bool, budget *inflateBudget) (id3Frame, int, bool, bool) {
	if len(b) < 10 || !validFrameID(b[:4]) {
		return id3Frame{}, 0, false, false
	}
	size, ok := frameSize(major, b)
	if !ok || 10+size > len(b) {
		return id3Frame{}, 0, false, false
	}
	n := 10 + size
	id := string(b[:4])
	format := b[9]
	data := b[10:n]

	if major == 3 {
		if format&v23FlagEncrypted != 0 {
			return id3Frame{}, n, false, true
		}
		if format&v23FlagCompressed != 0 {
			// The declared inflated size isn't trusted: inflate stops at
			// the budget instead.
			if len(data) < 4 {
				return id3Frame{}, n, false, true
			}
			data = data[4:]
		}
		if format&v23FlagGrouping != 0 {
			if len(data) < 1 {
				return id3Frame{}, n, false, true
			}
			data = data[1:]
		}
		if format&v23FlagCompressed != 0 {
			inflated, err := inflate(data, budget)
			if err != nil {
				return id3Frame{}, n, false, true
			}
			data = inflated
		}
		return id3Frame{id: id, data: data}, n, true, true
	}

	if format&v24FlagEncrypted != 0 {
		return id3Frame{}, n, false, true
	}
	if format&v24FlagGrouping != 0 {
		if len(data) < 1 {
			return id3Frame{}, n, false, true
		}
		data = data[1:]
	}
	if format&v24FlagDataLength != 0 {
		if len(data) < 4 {
			return id3Frame{}, n, false, true
		}
		data = data[4:]
	}
	if format&v24FlagUnsync != 0 || tagUnsync {
		data = removeUnsync(data)
	}
	if format&v24FlagCompressed != 0 {
		inflated, err := inflate(data, budget)
		if err != nil {
			return id3Frame{}, n, false, true
		}
		data = inflated
	}
	return id3Frame{id: id, data: data}, n, true, true
}

// frameSize reads a v2.3 or v2.4 frame's size. v2.4 sizes are synchsafe,
// but some taggers (old iTunes among them) wrote plain integers into v2.4
// tags; when the synchsafe reading doesn't land on another frame or the
// padding and the plain one does, the plain one wins.
func frameSize(major byte, b []byte) (int, bool) {
	plain := int(binary.BigEndian.Uint32(b[4:8]))
	if major == 3 {
		return plain, plain >= 0
	}
	safe, ok := syncsafe(b[4:8])
	if !ok {
		return plain, true
	}
	if safe == plain || landsOnFrame(b, 10+safe) || !landsOnFrame(b, 10+plain) {
		return safe, true
	}
	return plain, true
}

// landsOnFrame reports whether offset in b is the end of the tag, padding,
// or the start of another frame.
func landsOnFrame(b []byte, offset int) bool {
	if offset == len(b) {
		return true
	}
	if offset > len(b) {
		return false
	}
	if b[offset] == 0 {
		return true
	}
	return offset+4 <= len(b) && validFrameID(b[offset:offset+4])
}

// validFrameID reports whether id is made of A-Z and 0-9, as frame IDs are.
func validFrameID(id []byte) bool {
	for _, c := range id {
		if (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

// errInflateBudget is returned for a compressed frame that inflates past
// what its tag's budget has left.
var errInflateBudget = errors.New("compressed ID3v2 frames inflate past the tag's budget")

// inflate decompresses a zlib-compressed frame body, spending budget on
// what it inflates to. A frame that would overspend it fails and empties
// the budget, so the tag's later compressed frames fail without inflating
// anything. The buffer grows as data arrives, never by a declared size.
func inflate(data []byte, budget *inflateBudget) ([]byte, error) {
	zr, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, errors.WithStack(err)
	}
	defer zr.Close()
	var buf bytes.Buffer
	n, err := io.Copy(&buf, io.LimitReader(zr, int64(budget.remaining)+1))
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if n > int64(budget.remaining) {
		budget.remaining = 0
		return nil, errors.WithStack(errInflateBudget)
	}
	budget.remaining -= int(n)
	return buf.Bytes(), nil
}

// frame returns the first frame with id.
func (t *id3v2Tag) frame(id string) (id3Frame, bool) {
	if t == nil {
		return id3Frame{}, false
	}
	for _, f := range t.frames {
		if f.id == id {
			return f, true
		}
	}
	return id3Frame{}, false
}

// text returns the values of the first text frame with id.
func (t *id3v2Tag) text(id string) []string {
	f, ok := t.frame(id)
	if !ok || len(f.data) < 1 {
		return nil
	}
	return decodeTextValues(f.data[0], f.data[1:])
}

// firstText returns the first value of the text frame id, or "".
func (t *id3v2Tag) firstText(id string) string {
	if values := t.text(id); len(values) > 0 {
		return values[0]
	}
	return ""
}

// link returns the URL of the link frame id, or "".
func (t *id3v2Tag) link(id string) string {
	f, _ := t.frame(id)
	// Anything after a terminator is to be ignored.
	url, _ := splitTerminated(encodingLatin1, f.data)
	return strings.TrimSpace(decodeLatin1(url))
}

// userText returns the first value of the TXXX frame whose description
// matches one of descs, ignoring case, trying descs in order.
func (t *id3v2Tag) userText(descs ...string) string {
	if t == nil {
		return ""
	}
	for _, want := range descs {
		for _, f := range t.frames {
			if f.id != "TXXX" || len(f.data) < 1 {
				continue
			}
			enc := f.data[0]
			descBytes, rest := splitTerminated(enc, f.data[1:])
			if !strings.EqualFold(strings.TrimSpace(decodeString(enc, descBytes)), want) {
				continue
			}
			if values := decodeTextValues(enc, rest); len(values) > 0 {
				return values[0]
			}
		}
	}
	return ""
}

// comment returns the text of the first COMM frame with an empty
// description, which is the comment a tagger shows as "Comment". Comments
// with a description are usually machine data (iTunNORM and the like).
func (t *id3v2Tag) comment() string {
	if t == nil {
		return ""
	}
	for _, f := range t.frames {
		if f.id != "COMM" || len(f.data) < 5 {
			continue
		}
		enc := f.data[0]
		// Skip the 3-byte language code.
		descBytes, rest := splitTerminated(enc, f.data[4:])
		if strings.TrimSpace(decodeString(enc, descBytes)) != "" {
			continue
		}
		textBytes, _ := splitTerminated(enc, rest)
		if text := strings.TrimSpace(decodeString(enc, textBytes)); text != "" {
			return text
		}
	}
	return ""
}
