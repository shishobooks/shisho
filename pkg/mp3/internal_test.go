package mp3

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// frameV23 builds an ID3v2.3 frame.
func frameV23(id string, data []byte) []byte {
	b := make([]byte, 10, 10+len(data))
	copy(b, id)
	binary.BigEndian.PutUint32(b[4:8], uint32(len(data)))
	return append(b, data...)
}

// frameV24 builds an ID3v2.4 frame with the given format flags.
func frameV24(id string, format byte, data []byte) []byte {
	b := make([]byte, 10, 10+len(data))
	copy(b, id)
	putSyncsafeTest(b[4:8], len(data))
	b[9] = format
	return append(b, data...)
}

func putSyncsafeTest(b []byte, n int) {
	b[0] = byte(n >> 21 & 0x7F)
	b[1] = byte(n >> 14 & 0x7F)
	b[2] = byte(n >> 7 & 0x7F)
	b[3] = byte(n & 0x7F)
}

// tagBytes wraps frames in an ID3v2 header of version major.
func tagBytes(major, flags byte, body []byte) []byte {
	h := []byte{'I', 'D', '3', major, 0, flags, 0, 0, 0, 0}
	putSyncsafeTest(h[6:10], len(body))
	return append(h, body...)
}

func parseTag(t *testing.T, b []byte) *id3v2Tag {
	t.Helper()
	tag, end, err := readID3v2(bytes.NewReader(b), int64(len(b)))
	require.NoError(t, err)
	require.NotNil(t, tag)
	assert.Equal(t, int64(len(b)), end)
	return tag
}

func utf16LE(s string, bom bool) []byte {
	var b []byte
	if bom {
		b = append(b, 0xFF, 0xFE)
	}
	for _, r := range s {
		b = append(b, byte(r), byte(r>>8))
	}
	return b
}

func TestDecodeTextValues(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		enc  byte
		data []byte
		want []string
	}{
		{name: "Latin-1", enc: encodingLatin1, data: []byte{'C', 'a', 'f', 0xE9}, want: []string{"Café"}},
		{name: "Latin-1 trailing NUL", enc: encodingLatin1, data: []byte("Title\x00"), want: []string{"Title"}},
		{name: "UTF-8 multiple values", enc: encodingUTF8, data: []byte("Ann\x00Bob\x00"), want: []string{"Ann", "Bob"}},
		{name: "UTF-8 with BOM", enc: encodingUTF8, data: []byte("\xEF\xBB\xBFÜber"), want: []string{"Über"}},
		{name: "UTF-16 little endian BOM", enc: encodingUTF16, data: utf16LE("Hé", true), want: []string{"Hé"}},
		{name: "UTF-16 big endian BOM", enc: encodingUTF16, data: []byte{0xFE, 0xFF, 0, 'H', 0, 'i'}, want: []string{"Hi"}},
		{
			name: "UTF-16 second value reuses the first's byte order",
			enc:  encodingUTF16,
			data: []byte{0xFE, 0xFF, 0, 'A', 0, 0, 0, 'B'},
			want: []string{"A", "B"},
		},
		{name: "UTF-16BE", enc: encodingUTF16BE, data: []byte{0, 'O', 0, 'k', 0, 0}, want: []string{"Ok"}},
		{name: "empty values dropped", enc: encodingLatin1, data: []byte("\x00 \x00x"), want: []string{"x"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, decodeTextValues(tt.enc, tt.data))
		})
	}
}

func TestReadID3v2_V23(t *testing.T) {
	t.Parallel()
	var body []byte
	body = append(body, frameV23("TALB", []byte("\x00Album"))...)
	body = append(body, frameV23("TPE1", append([]byte{encodingUTF16}, utf16LE("Zoë", true)...))...)
	body = append(body, make([]byte, 16)...) // padding
	tag := parseTag(t, tagBytes(3, 0, body))

	assert.Equal(t, "Album", tag.firstText("TALB"))
	assert.Equal(t, "Zoë", tag.firstText("TPE1"))
	assert.Empty(t, tag.firstText("TIT2"))
}

func TestReadID3v2_V23WholeTagUnsynchronised(t *testing.T) {
	t.Parallel()
	// The frame holds Latin-1 "ÿà" (FF E0), which unsynchronisation writes
	// as FF 00 E0. In v2.3 the frame size counts the bytes after undoing it.
	frame := frameV23("TIT2", []byte{encodingLatin1, 0xFF, 0xE0})
	unsynced := append(append([]byte{}, frame[:11]...), 0xFF, 0x00, 0xE0)
	tag := parseTag(t, tagBytes(3, tagFlagUnsync, unsynced))

	assert.Equal(t, "ÿà", tag.firstText("TIT2"))
}

func TestReadID3v2_V23ExtendedHeader(t *testing.T) {
	t.Parallel()
	ext := []byte{0, 0, 0, 6, 0, 0, 0, 0, 0, 0}
	body := append(ext, frameV23("TALB", []byte("\x00Album"))...)
	tag := parseTag(t, tagBytes(3, tagFlagExtended, body))

	assert.Equal(t, "Album", tag.firstText("TALB"))
}

func TestReadID3v2_V23CompressedFrame(t *testing.T) {
	t.Parallel()
	text := []byte("\x00Compressed Album")
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	_, err := zw.Write(text)
	require.NoError(t, err)
	require.NoError(t, zw.Close())

	data := make([]byte, 4, 4+z.Len())
	binary.BigEndian.PutUint32(data, uint32(len(text)))
	data = append(data, z.Bytes()...)
	frame := frameV23("TALB", data)
	frame[9] = v23FlagCompressed
	tag := parseTag(t, tagBytes(3, 0, frame))

	assert.Equal(t, "Compressed Album", tag.firstText("TALB"))
}

func TestReadID3v2_V24FrameFlags(t *testing.T) {
	t.Parallel()
	// TIT2 with a data length indicator and unsynchronised content.
	content := []byte{encodingLatin1, 'a', 0xFF, 'b'}
	unsynced := []byte{encodingLatin1, 'a', 0xFF, 0x00, 'b'}
	dli := make([]byte, 4)
	putSyncsafeTest(dli, len(content))
	tit2 := frameV24("TIT2", v24FlagUnsync|v24FlagDataLength, append(dli, unsynced...))

	// TPE1 with a grouping identity byte and two UTF-8 values.
	tpe1 := frameV24("TPE1", v24FlagGrouping, append([]byte{0x01, encodingUTF8}, []byte("Ann\x00Bob")...))

	// An encrypted frame is skipped.
	enc := frameV24("TALB", v24FlagEncrypted, []byte{0x80, encodingLatin1, 'X'})

	body := append(append(tit2, tpe1...), enc...)
	tag := parseTag(t, tagBytes(4, 0, body))

	assert.Equal(t, "aÿb", tag.firstText("TIT2"))
	assert.Equal(t, []string{"Ann", "Bob"}, tag.text("TPE1"))
	assert.Empty(t, tag.firstText("TALB"))
}

func TestReadID3v2_V24NonSyncsafeFrameSize(t *testing.T) {
	t.Parallel()
	// Old iTunes wrote plain sizes in v2.4 tags. A 200-byte frame's size
	// bytes, 00 00 00 C8, aren't valid synchsafe (0xC8 has its high bit set).
	long := append([]byte{encodingLatin1}, bytes.Repeat([]byte("a"), 199)...)
	frame := make([]byte, 10, 210)
	copy(frame, "TIT2")
	binary.BigEndian.PutUint32(frame[4:8], 200)
	frame = append(frame, long...)
	// 00 00 01 00 is valid either way, 256 plain and 128 synchsafe; only
	// the plain reading lands on the next frame.
	mid := append([]byte{encodingLatin1}, bytes.Repeat([]byte("b"), 255)...)
	frame2 := make([]byte, 10, 266)
	copy(frame2, "TALB")
	binary.BigEndian.PutUint32(frame2[4:8], 256)
	frame2 = append(frame2, mid...)
	body := append(append(frame, frame2...), frameV24("TPE1", 0, []byte("\x00Who"))...)
	tag := parseTag(t, tagBytes(4, 0, body))

	assert.Len(t, tag.firstText("TIT2"), 199)
	assert.Len(t, tag.firstText("TALB"), 255)
	assert.Equal(t, "Who", tag.firstText("TPE1"))
}

func TestReadID3v2_V22(t *testing.T) {
	t.Parallel()
	frame := func(id string, data []byte) []byte {
		n := len(data)
		return append([]byte{id[0], id[1], id[2], byte(n >> 16), byte(n >> 8), byte(n)}, data...)
	}
	png := []byte{0x89, 'P', 'N', 'G', 1, 2, 3}
	var body []byte
	body = append(body, frame("TT2", []byte("\x00Track"))...)
	body = append(body, frame("TAL", []byte("\x00Album"))...)
	body = append(body, frame("TRK", []byte("\x007/9"))...)
	body = append(body, frame("PIC", append([]byte{encodingLatin1, 'P', 'N', 'G', 3, 0}, png...))...)
	tag := parseTag(t, tagBytes(2, 0, body))

	meta := mapTags(tag, nil)
	assert.Equal(t, "Track", meta.TrackTitle)
	assert.Equal(t, "Album", meta.Title)
	require.NotNil(t, meta.TrackNumber)
	assert.Equal(t, 7, *meta.TrackNumber)
	assert.Equal(t, png, meta.CoverData)
	assert.Equal(t, "image/png", meta.CoverMimeType)
}

func TestCover_PrefersFrontCoverAndSniffsType(t *testing.T) {
	t.Parallel()
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 1}
	png := []byte{0x89, 'P', 'N', 'G', 2}
	apic := func(mime string, picType byte, img []byte) []byte {
		data := append([]byte{encodingLatin1}, mime...)
		data = append(data, 0, picType)
		data = append(data, "desc\x00"...)
		return frameV23("APIC", append(data, img...))
	}
	var body []byte
	body = append(body, apic("-->", 3, []byte("http://example.com/a.jpg"))...) // a link, ignored
	body = append(body, apic("image/png", 0, png)...)
	body = append(body, apic("", 3, jpeg)...) // no MIME: sniffed
	tag := parseTag(t, tagBytes(3, 0, body))

	data, mime := tag.cover()
	assert.Equal(t, jpeg, data)
	assert.Equal(t, "image/jpeg", mime)
}

func TestComment_SkipsDescribedComments(t *testing.T) {
	t.Parallel()
	comm := func(desc, text string) []byte {
		data := append([]byte{encodingLatin1}, "eng"...)
		data = append(data, desc...)
		data = append(data, 0)
		return frameV23("COMM", append(data, text...))
	}
	body := append(comm("iTunNORM", " 0000 0000"), comm("", "The real comment\x00")...)
	tag := parseTag(t, tagBytes(3, 0, body))

	assert.Equal(t, "The real comment", tag.comment())
}

func TestChapters_FollowTableOfContents(t *testing.T) {
	t.Parallel()
	chap := func(id string, startMs uint32, title string) []byte {
		data := append([]byte(id), 0)
		times := make([]byte, 16)
		binary.BigEndian.PutUint32(times[0:4], startMs)
		data = append(data, times...)
		if title != "" {
			data = append(data, frameV23("TIT2", append([]byte{encodingLatin1}, title...))...)
		}
		return frameV23("CHAP", data)
	}
	ctoc := func(id string, flags byte, children ...string) []byte {
		data := append([]byte(id), 0, flags, byte(len(children)))
		for _, c := range children {
			data = append(data, c...)
			data = append(data, 0)
		}
		return frameV23("CTOC", data)
	}
	var body []byte
	body = append(body, chap("c1", 0, "First")...)
	body = append(body, chap("c2", 5000, "")...)
	body = append(body, chap("c3", 2000, "Third")...)
	body = append(body, chap("orphan", 1000, "Orphan")...)
	body = append(body, ctoc("sub", 0, "c3")...)
	body = append(body, ctoc("toc", ctocFlagTopLevel|0x01, "c2", "sub", "c1")...)
	tag := parseTag(t, tagBytes(3, 0, body))

	got := tag.chapters()
	require.Len(t, got, 4)
	assert.Equal(t, []string{"c2", "c3", "c1", "orphan"}, []string{got[0].id, got[1].id, got[2].id, got[3].id})
	assert.Empty(t, got[0].title)
	assert.Equal(t, "Third", got[1].title)
	assert.Equal(t, int64(5000), got[0].startMs)
}

func TestChapters_WithoutTableOfContentsSortByStart(t *testing.T) {
	t.Parallel()
	chap := func(id string, startMs uint32) []byte {
		data := append([]byte(id), 0)
		times := make([]byte, 16)
		binary.BigEndian.PutUint32(times[0:4], startMs)
		return frameV23("CHAP", append(data, times...))
	}
	body := append(chap("b", 3000), chap("a", 1000)...)
	tag := parseTag(t, tagBytes(3, 0, body))

	got := tag.chapters()
	require.Len(t, got, 2)
	assert.Equal(t, "a", got[0].id)
	assert.Equal(t, "b", got[1].id)
}

func TestResolveGenre(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		want []string
	}{
		{"Fantasy", []string{"Fantasy"}},
		{"(101)", []string{"Speech"}},
		{"101", []string{"Speech"}},
		{"(12)Audio Drama", []string{"Audio Drama"}},
		{"(101)(183)", []string{"Speech", "Audiobook"}},
		{"(RX)", []string{"Remix"}},
		{"CR", []string{"Cover"}},
		{"((Parenthesised)", []string{"(Parenthesised)"}},
		{"999", nil},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, resolveGenre(tt.in), tt.in)
	}
}

func TestMapTags_UserTextFields(t *testing.T) {
	t.Parallel()
	txxx := func(desc, value string) []byte {
		return frameV23("TXXX", append([]byte{encodingLatin1}, desc+"\x00"+value...))
	}
	var body []byte
	body = append(body, txxx("audible_asin", "B00TEST123")...)
	body = append(body, txxx("ISBN", "978-0-306-40615-7")...)
	body = append(body, txxx("Description", "<p>From TXXX</p>")...)
	body = append(body, frameV23("MVNM", []byte("\x00Movement Saga"))...)
	body = append(body, frameV23("MVIN", []byte("\x004/9"))...)
	body = append(body, frameV23("TDRC", []byte("\x002021-03"))...)
	body = append(body, frameV23("TCON", []byte("\x00(101);Mystery"))...)
	tag := parseTag(t, tagBytes(3, 0, body))

	meta := mapTags(tag, nil)
	require.Len(t, meta.Identifiers, 2)
	assert.Equal(t, "asin", meta.Identifiers[0].Type)
	assert.Equal(t, "B00TEST123", meta.Identifiers[0].Value)
	assert.Equal(t, "isbn_13", meta.Identifiers[1].Type)
	assert.Equal(t, "9780306406157", meta.Identifiers[1].Value)
	assert.Equal(t, "From TXXX", meta.Description)
	assert.Equal(t, "Movement Saga", meta.Series)
	require.NotNil(t, meta.SeriesNumber)
	assert.InDelta(t, 4.0, *meta.SeriesNumber, 0)
	require.NotNil(t, meta.ReleaseDate)
	assert.Equal(t, time.Date(2021, 3, 1, 0, 0, 0, 0, time.UTC), *meta.ReleaseDate)
	assert.Equal(t, []string{"Speech", "Mystery"}, meta.Genres)
}

func TestMapTags_ID3v1FillsOnlyMissingFields(t *testing.T) {
	t.Parallel()
	tag := parseTag(t, tagBytes(3, 0, frameV23("TALB", []byte("\x00V2 Album"))))
	v1 := &id3v1Tag{album: "V1 Album", title: "V1 Title", artist: "V1 Artist"}

	meta := mapTags(tag, v1)
	assert.Equal(t, "V2 Album", meta.Title)
	assert.Equal(t, "V1 Title", meta.TrackTitle)
	require.Len(t, meta.Authors, 1)
	assert.Equal(t, "V1 Artist", meta.Authors[0].Name)
}

func TestParsePosition(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		in   string
		want int
	}{{"3", 3}, {"3/12", 3}, {" 07 / 10 ", 7}, {"0", 0}} {
		got := parsePosition(tt.in)
		require.NotNil(t, got, tt.in)
		assert.Equal(t, tt.want, *got, tt.in)
	}
	for _, in := range []string{"", "/2", "three", "-1"} {
		assert.Nil(t, parsePosition(in), in)
	}
}

func TestParseID3v1(t *testing.T) {
	t.Parallel()
	b := make([]byte, 128)
	copy(b, "TAG")
	copy(b[3:], "Title")
	copy(b[33:], "Artist   ")
	copy(b[63:], "Album")
	copy(b[93:], "2001")
	copy(b[97:], "Comment")
	b[126] = 5
	b[127] = 255

	tag, ok := parseID3v1(b)
	require.True(t, ok)
	assert.Equal(t, "Title", tag.title)
	assert.Equal(t, "Artist", tag.artist)
	assert.Equal(t, "Album", tag.album)
	assert.Equal(t, "2001", tag.year)
	assert.Equal(t, "Comment", tag.comment)
	require.NotNil(t, tag.track)
	assert.Equal(t, 5, *tag.track)
	assert.Empty(t, tag.genre)
}

func TestParseMPEGHeader(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		header   []byte
		version  int
		layer    int
		rate     int
		channels int
		bitrate  int
		frameLen int
		samples  int
	}{
		{"MPEG-1 Layer III 128k stereo", []byte{0xFF, 0xFB, 0x90, 0x00}, mpeg1, 3, 44100, 2, 128000, 417, 1152},
		{"MPEG-1 Layer III padded mono", []byte{0xFF, 0xFB, 0x92, 0xC0}, mpeg1, 3, 44100, 1, 128000, 418, 1152},
		{"MPEG-2 Layer III 64k", []byte{0xFF, 0xF3, 0x80, 0xC0}, mpeg2, 3, 22050, 1, 64000, 208, 576},
		{"MPEG-2.5 Layer III 8k", []byte{0xFF, 0xE3, 0x18, 0xC0}, mpeg25, 3, 8000, 1, 8000, 72, 576},
		{"MPEG-1 Layer II", []byte{0xFF, 0xFD, 0x90, 0x00}, mpeg1, 2, 44100, 2, 160000, 522, 1152},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h, ok := parseMPEGHeader(tt.header)
			require.True(t, ok)
			assert.Equal(t, tt.version, h.version)
			assert.Equal(t, tt.layer, h.layer)
			assert.Equal(t, tt.rate, h.sampleRate)
			assert.Equal(t, tt.channels, h.channels)
			assert.Equal(t, tt.bitrate, h.bitrate)
			assert.Equal(t, tt.frameLen, h.frameLen)
			assert.Equal(t, tt.samples, h.samplesPerFrame)
		})
	}

	for _, bad := range [][]byte{
		{0xFF, 0xFB, 0xF0, 0x00}, // bad bitrate index
		{0xFF, 0xFB, 0x00, 0x00}, // free format
		{0xFF, 0xFB, 0x9C, 0x00}, // reserved sample rate
		{0xFF, 0xEB, 0x90, 0x00}, // reserved version
		{0xFF, 0xF9, 0x90, 0x00}, // reserved layer
		{0xFE, 0xFB, 0x90, 0x00}, // no sync
	} {
		_, ok := parseMPEGHeader(bad)
		assert.False(t, ok, "% x", bad)
	}
}

// cbrStream builds n MPEG-1 Layer III 128 kbps mono frames at 44.1 kHz.
func cbrStream(n int) []byte {
	frame := make([]byte, 417)
	copy(frame, []byte{0xFF, 0xFB, 0x90, 0xC0})
	return bytes.Repeat(frame, n)
}

func TestReadAudio_FrameWalkSkipsJunkAndTrailingTags(t *testing.T) {
	t.Parallel()
	var file []byte
	file = append(file, tagBytes(3, 0, frameV23("TALB", []byte("\x00A")))...)
	file = append(file, 0xFF, 0x00, 0xFF, 0xFB, 0x12) // junk, including a false sync
	file = append(file, cbrStream(100)...)

	ape := make([]byte, 32)
	copy(ape, "APETAGEX")
	binary.LittleEndian.PutUint32(ape[12:16], 32+10)
	file = append(file, make([]byte, 10)...)
	file = append(file, ape...)

	v1 := make([]byte, 128)
	copy(v1, "TAG")
	file = append(file, v1...)

	meta, err := parseReader(context.Background(), bytes.NewReader(file), int64(len(file)))
	require.NoError(t, err)
	assert.Equal(t, "A", meta.Title)
	// 100 frames of 1152 samples at 44.1 kHz.
	assert.Equal(t, time.Duration(100*1152)*time.Second/44100, meta.Duration)
	assert.Equal(t, 1, meta.Channels)
	assert.Equal(t, 44100, meta.SampleRateHz)
	assert.InDelta(t, 128000, meta.BitrateBps, 500)
}

func TestReadAudio_NoFrames(t *testing.T) {
	t.Parallel()
	file := tagBytes(3, 0, frameV23("TALB", []byte("\x00Only a tag")))
	_, err := parseReader(context.Background(), bytes.NewReader(file), int64(len(file)))
	require.ErrorIs(t, err, ErrNoAudio)
}

// xingStream builds an MPEG-1 Layer III 128 kbps mono stream at 44.1 kHz
// whose first frame is a Xing header declaring frames and bytes, followed
// by one audio frame.
func xingStream(frames, byteCount uint32) []byte {
	stream := cbrStream(2)
	xing := stream[4+17:]
	copy(xing, "Xing")
	binary.BigEndian.PutUint32(xing[4:8], xingFlagFrames|xingFlagBytes)
	binary.BigEndian.PutUint32(xing[8:12], frames)
	binary.BigEndian.PutUint32(xing[12:16], byteCount)
	return stream
}

func TestReadAudio_LongFilesDoNotOverflow(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		frames   uint32
		bytes    uint32
		duration time.Duration
		bitrate  int
	}{
		{
			// 10M frames of 1152 samples is about 72.6 hours, past where
			// samples times a second overflows int64.
			name:     "duration past 58 hours",
			frames:   10_000_000,
			bytes:    4_170_000_000,
			duration: 261224489795918,
			bitrate:  127_706,
		},
		{
			// 2 GB of audio, past where bytes times 8 seconds overflows.
			name:     "bitrate past 1.15 GB",
			frames:   1_000_000,
			bytes:    2_000_000_000,
			duration: 26122448979591,
			bitrate:  612_500,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			stream := xingStream(tt.frames, tt.bytes)
			info, err := readAudio(context.Background(), bytes.NewReader(stream), 0, int64(len(stream)))
			require.NoError(t, err)
			assert.Equal(t, tt.duration, info.duration)
			assert.Equal(t, tt.bitrate, info.bitrate)
		})
	}
}

func TestChapters_CyclicTablesOfContents(t *testing.T) {
	t.Parallel()
	chap := func(id string, startMs uint32) []byte {
		data := append([]byte(id), 0)
		times := make([]byte, 16)
		binary.BigEndian.PutUint32(times[0:4], startMs)
		return frameV23("CHAP", append(data, times...))
	}
	// 40 tables of contents that each list every table, themselves
	// included, then a chapter. Walking every reference instead of every
	// table once takes 40^40 steps.
	const n = 40
	ids := make([]string, n)
	for i := range ids {
		ids[i] = string(rune('A'+i/26)) + string(rune('a'+i%26))
	}
	var body []byte
	body = append(body, chap("c1", 0)...)
	body = append(body, chap("c2", 1000)...)
	for i, id := range ids {
		var flags byte
		if i == 0 {
			flags = ctocFlagTopLevel
		}
		data := append([]byte(id), 0, flags, byte(n+1))
		for _, child := range ids {
			data = append(data, child...)
			data = append(data, 0)
		}
		data = append(data, fmt.Sprintf("c%d", 2-i%2)...)
		data = append(data, 0)
		body = append(body, frameV23("CTOC", data)...)
	}
	tag := parseTag(t, tagBytes(3, 0, body))

	done := make(chan []chapter, 1)
	go func() { done <- tag.chapters() }()
	select {
	case got := <-done:
		require.Len(t, got, 2)
		// The top-level table's first new child leads through every other
		// table to the last, which ends in c1, before the walk unwinds to
		// the next-to-last table's c2.
		assert.Equal(t, []string{"c1", "c2"}, []string{got[0].id, got[1].id})
	case <-time.After(10 * time.Second):
		t.Fatal("chapters did not finish walking cyclic tables of contents")
	}
}

// compressedFrameV23 builds a zlib-compressed ID3v2.3 frame that declares
// declared as its inflated size.
func compressedFrameV23(t *testing.T, id string, content []byte, declared uint32) []byte {
	t.Helper()
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	_, err := zw.Write(content)
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	data := make([]byte, 4, 4+z.Len())
	binary.BigEndian.PutUint32(data, declared)
	frame := frameV23(id, append(data, z.Bytes()...))
	frame[9] = v23FlagCompressed
	return frame
}

func TestReadID3v2_CompressedFramesDoNotTrustDeclaredSize(t *testing.T) {
	t.Parallel()
	// Each frame inflates to a few bytes but claims 60 MiB.
	var body []byte
	for range 8 {
		body = append(body, compressedFrameV23(t, "TALB", []byte("\x00Album"), 60<<20)...)
	}
	tag := parseTag(t, tagBytes(3, 0, body))

	require.Len(t, tag.frames, 8)
	held := 0
	for _, f := range tag.frames {
		held += cap(f.data)
	}
	assert.Less(t, held, 1<<20)
	assert.Equal(t, "Album", tag.firstText("TALB"))
}

func TestReadID3v2_CompressedFramesShareABudget(t *testing.T) {
	t.Parallel()
	// Each frame inflates 4 MiB of zeros from a few kilobytes. A small tag
	// gets 16 MiB of inflated frames in all; the rest are skipped.
	content := append([]byte{encodingLatin1, 'Z'}, make([]byte, 4<<20)...)
	var body []byte
	for range 8 {
		body = append(body, compressedFrameV23(t, "COMM", content, uint32(len(content)))...)
	}
	body = append(body, frameV23("TALB", []byte("\x00After"))...)
	tag := parseTag(t, tagBytes(3, 0, body))

	inflated := 0
	for _, f := range tag.frames {
		inflated += len(f.data)
	}
	assert.LessOrEqual(t, inflated, 16<<20)
	assert.Positive(t, inflated)
	// Frames past the budget are skipped, not the end of the tag.
	assert.Equal(t, "After", tag.firstText("TALB"))
}
