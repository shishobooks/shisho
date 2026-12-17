package mp3

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/seriesnum"
)

// Tag is an ID3v2 tag to write. Encode writes ID3v2.3, which more players
// read than v2.4 (car stereos and older MP3 players among them), with the
// frames Parse reads back. An empty field writes no frame.
type Tag struct {
	// Title is the file's own title (TIT2), and Album the book's (TALB).
	Title    string
	Album    string
	Subtitle string // TIT3
	// Artists are the authors, written as both artist and album artist
	// (TPE1, TPE2). Composers are the narrators (TCOM).
	Artists         []string
	Composers       []string
	Genres          []string // TCON
	Tags            []string // TXXX TAGS
	Description     string   // COMM
	Publisher       string   // TPUB
	URL             string   // WOAF, the official webpage of the audio file
	Language        string   // TLAN
	ReleaseDate     *time.Time
	Series          string // TXXX SERIES
	SeriesNumber    *float64
	SeriesNumberEnd *float64
	ASIN            string // TXXX ASIN
	ISBN            string // TXXX ISBN
	// Track is the file's place among TrackTotal files (TRCK), 0 for none.
	Track      int
	TrackTotal int
	// Cover is the front cover (APIC) and CoverMimeType its media type.
	Cover         []byte
	CoverMimeType string
	// Chapters become CHAP frames under a top-level CTOC.
	Chapters []Chapter
}

// Chapter is a chapter of an MP3, as times from its start.
type Chapter struct {
	Title string
	Start time.Duration
	End   time.Duration
}

// valueSeparator joins several values in one text frame. ID3v2.3 has no
// separator of its own; Parse splits on ";".
const valueSeparator = "; "

// maxTOCEntries is how many entries a CTOC frame can list: the ID3v2 chapter
// format counts them in one byte.
const maxTOCEntries = 255

// Encode returns the tag's bytes, ready to put in front of the audio.
func (t *Tag) Encode() []byte {
	var frames bytes.Buffer
	text := func(id string, values ...string) {
		var kept []string
		for _, v := range values {
			if v = strings.TrimSpace(v); v != "" {
				kept = append(kept, v)
			}
		}
		if len(kept) > 0 {
			writeFrame(&frames, id, textFrameBody(strings.Join(kept, valueSeparator)))
		}
	}
	userText := func(description, value string) {
		if value = strings.TrimSpace(value); value != "" {
			writeFrame(&frames, "TXXX", describedTextBody(nil, description, value))
		}
	}

	text("TIT2", t.Title)
	text("TALB", t.Album)
	text("TIT3", t.Subtitle)
	text("TPE1", t.Artists...)
	text("TPE2", t.Artists...)
	text("TCOM", t.Composers...)
	text("TCON", t.Genres...)
	text("TPUB", t.Publisher)
	if url := strings.TrimSpace(t.URL); url != "" {
		writeFrame(&frames, "WOAF", []byte(escapeURL(url)))
	}
	text("TLAN", t.Language)
	if t.ReleaseDate != nil {
		text("TYER", fmt.Sprintf("%04d", t.ReleaseDate.Year()))
		text("TDAT", fmt.Sprintf("%02d%02d", t.ReleaseDate.Day(), t.ReleaseDate.Month()))
	}
	if t.Track > 0 {
		position := strconv.Itoa(t.Track)
		if t.TrackTotal > 0 {
			position += "/" + strconv.Itoa(t.TrackTotal)
		}
		text("TRCK", position)
	}
	if t.Series != "" {
		userText("SERIES", t.Series)
		if t.SeriesNumber != nil {
			userText("SERIES-PART", seriesnum.FormatRange(*t.SeriesNumber, t.SeriesNumberEnd))
		}
	}
	userText("TAGS", strings.Join(t.Tags, valueSeparator))
	userText("ASIN", t.ASIN)
	userText("ISBN", t.ISBN)
	if description := strings.TrimSpace(t.Description); description != "" {
		writeFrame(&frames, "COMM", describedTextBody([]byte("eng"), "", description))
	}
	if len(t.Cover) > 0 {
		writeFrame(&frames, "APIC", apicBody(t.Cover, t.CoverMimeType))
	}
	writeChapters(&frames, t.Chapters)

	var out bytes.Buffer
	out.WriteString("ID3")
	out.Write([]byte{3, 0, 0})
	size := make([]byte, 4)
	putSyncsafe(size, frames.Len())
	out.Write(size)
	out.Write(frames.Bytes())
	return out.Bytes()
}

// writeChapters writes a CHAP frame per chapter and a top-level CTOC that
// leads to them in order. The format counts a table's entries in one byte,
// so more than 255 chapters go in tables of their own, listed by tables
// above them until one table holds them all.
func writeChapters(frames *bytes.Buffer, chapters []Chapter) {
	if len(chapters) == 0 {
		return
	}
	ids := make([]string, len(chapters))
	for i, ch := range chapters {
		ids[i] = "chp" + strconv.Itoa(i)
		var body bytes.Buffer
		body.WriteString(ids[i])
		body.WriteByte(0)
		writeUint32(&body, milliseconds(ch.Start))
		writeUint32(&body, milliseconds(max(ch.End, ch.Start)))
		// The byte offsets are unused.
		writeUint32(&body, 0xFFFFFFFF)
		writeUint32(&body, 0xFFFFFFFF)
		writeFrame(&body, "TIT2", textFrameBody(ch.Title))
		writeFrame(frames, "CHAP", body.Bytes())
	}

	tables := 0
	for len(ids) > maxTOCEntries {
		var parents []string
		for children := range slices.Chunk(ids, maxTOCEntries) {
			id := "toc" + strconv.Itoa(tables)
			tables++
			writeFrame(frames, "CTOC", ctocBody(id, ctocFlagOrdered, children))
			parents = append(parents, id)
		}
		ids = parents
	}
	writeFrame(frames, "CTOC", ctocBody("toc", ctocFlagTopLevel|ctocFlagOrdered, ids))
}

// ctocFlagOrdered marks a table of contents whose entries are in order.
const ctocFlagOrdered = 0x01

func ctocBody(id string, flags byte, children []string) []byte {
	var body bytes.Buffer
	body.WriteString(id)
	body.WriteByte(0)
	body.WriteByte(flags)
	body.WriteByte(byte(len(children)))
	for _, child := range children {
		body.WriteString(child)
		body.WriteByte(0)
	}
	return body.Bytes()
}

func milliseconds(d time.Duration) uint32 {
	ms := d.Milliseconds()
	switch {
	case ms < 0:
		return 0
	case ms > 0xFFFFFFFE:
		return 0xFFFFFFFE
	}
	return uint32(ms)
}

func writeUint32(b *bytes.Buffer, n uint32) {
	var buf [4]byte
	binary.BigEndian.PutUint32(buf[:], n)
	b.Write(buf[:])
}

// writeFrame writes an ID3v2.3 frame: its ID, its size, no flags, and body.
func writeFrame(b *bytes.Buffer, id string, body []byte) {
	b.WriteString(id)
	writeUint32(b, uint32(len(body))) //nolint:gosec // a tag's frames are far below 4 GiB
	b.Write([]byte{0, 0})
	b.Write(body)
}

// isLatin1 reports whether every rune of s is in ISO-8859-1.
func isLatin1(s string) bool {
	for _, r := range s {
		if r > 0xFF {
			return false
		}
	}
	return true
}

// encodingFor picks Latin-1 when every string fits it, and UTF-16 with a
// byte order mark otherwise, the encodings ID3v2.3 has.
func encodingFor(values ...string) byte {
	for _, v := range values {
		if !isLatin1(v) {
			return encodingUTF16
		}
	}
	return encodingLatin1
}

// encodeString encodes s in enc, with a terminator when terminated is set.
func encodeString(enc byte, s string, terminated bool) []byte {
	var b []byte
	if enc == encodingUTF16 {
		b = []byte{0xFF, 0xFE}
		for _, unit := range utf16.Encode([]rune(s)) {
			b = binary.LittleEndian.AppendUint16(b, unit)
		}
		if terminated {
			b = append(b, 0, 0)
		}
		return b
	}
	for _, r := range s {
		b = append(b, byte(r))
	}
	if terminated {
		b = append(b, 0)
	}
	return b
}

// escapeURL percent-encodes what can't stand in a URL as it is, as a link
// frame has no encoding of its own. What is already encoded stays so.
func escapeURL(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c <= ' ' || c >= 0x7F {
			fmt.Fprintf(&b, "%%%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// textFrameBody is a text frame's body: its encoding and value.
func textFrameBody(value string) []byte {
	enc := encodingFor(value)
	return append([]byte{enc}, encodeString(enc, value, false)...)
}

// describedTextBody is the body of a TXXX frame, or of a COMM frame when
// language is set: its encoding, language, description and value.
func describedTextBody(language []byte, description, value string) []byte {
	enc := encodingFor(description, value)
	body := append([]byte{enc}, language...)
	body = append(body, encodeString(enc, description, true)...)
	return append(body, encodeString(enc, value, false)...)
}

func apicBody(data []byte, mimeType string) []byte {
	if mimeType == "" {
		mimeType, _ = imageMime(data, "")
	}
	body := []byte{encodingLatin1}
	body = append(body, mimeType...)
	body = append(body, 0, pictureTypeFrontCover, 0)
	return append(body, data...)
}

// putSyncsafe writes n as a four-byte syncsafe integer.
func putSyncsafe(b []byte, n int) {
	for i := 3; i >= 0; i-- {
		b[i] = byte(n & 0x7F)
		n >>= 7
	}
}

// Layout is where an MP3's audio frames sit, between its ID3v2 tag and any
// ID3v1 or APE tag at its end, with the metadata its tags hold.
type Layout struct {
	AudioStart int64
	AudioEnd   int64
	// Metadata is what the tags say. It has no audio properties, which
	// ReadLayout doesn't read.
	Metadata *mediafile.ParsedMetadata
}

// ReadLayout reads an MP3's tags and finds its first audio frame, which it
// returns ErrNoAudio without. It reads only the tags and the first frames,
// never the rest of the audio.
func ReadLayout(ctx context.Context, r io.ReaderAt, size int64) (*Layout, error) {
	if err := ctx.Err(); err != nil {
		return nil, errors.WithStack(err)
	}
	v2, tagEnd, err := readID3v2(r, size)
	if err != nil {
		return nil, err
	}
	audioEnd := size
	var v1 *id3v1Tag
	if size-tagEnd >= id3v1Size {
		tail := make([]byte, id3v1Size)
		if _, err := r.ReadAt(tail, size-id3v1Size); err != nil {
			return nil, errors.WithStack(err)
		}
		if tag, ok := parseID3v1(tail); ok {
			v1 = tag
			audioEnd -= id3v1Size
		}
	}
	audioEnd, err = skipAPETag(r, tagEnd, audioEnd)
	if err != nil {
		return nil, err
	}
	_, first, err := findFirstFrame(r, tagEnd, audioEnd)
	if err != nil {
		return nil, err
	}
	meta := mapTags(v2, v1)
	meta.DataSource = models.DataSourceMP3Metadata
	return &Layout{AudioStart: first, AudioEnd: audioEnd, Metadata: meta}, nil
}
