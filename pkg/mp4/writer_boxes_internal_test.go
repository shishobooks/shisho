package mp4

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func u32(v uint32) []byte {
	return binary.BigEndian.AppendUint32(nil, v)
}

// handlerTrak is a trak whose hdlr names handler, with a tref/chap to
// chapterID when it is not 0.
func handlerTrak(handler string, chapterID uint32) []byte {
	hdlr := append(make([]byte, 8), []byte(handler)...)
	hdlr = append(hdlr, make([]byte, 13)...)
	content := buildBox("mdia", buildBox("hdlr", hdlr))
	if chapterID != 0 {
		content = append(content, buildBox("tref", buildBox("chap", u32(chapterID)))...)
	}
	return buildBox("trak", content)
}

// The chapter track is the one the audio track's tref/chap names, not
// whichever track's reference comes first.
func TestChapterTrackIDFromTref_ReadsTheAudioTracksReference(t *testing.T) {
	t.Parallel()
	moov := append(handlerTrak("vide", 4), handlerTrak("soun", 3)...)
	boxes, err := childBoxes(moov)
	require.NoError(t, err)
	id, ok := chapterTrackIDFromTref(moov, boxes)
	require.True(t, ok)
	assert.Equal(t, uint32(3), id)
}

// Only chunks past the old moov move when it is resized: in a file with an
// mdat on each side of moov, the first mdat's chunks stay where they are.
func TestShiftChunkOffsets_MovesOnlyChunksAfterTheMoov(t *testing.T) {
	t.Parallel()
	moov := buildBox("moov", buildBox("trak", buildBox("mdia", buildBox("minf", buildBox("stbl",
		append(stcoBox(100, 5000), co64Box(200, 6000)...))))))
	require.NoError(t, shiftChunkOffsetsAfter(moov, 93, 1000))

	stbl := firstBox(t, moov, "moov", "trak", "mdia", "minf", "stbl")
	boxes, err := childBoxes(stbl)
	require.NoError(t, err)
	assert.Equal(t, []uint32{100, 5093}, stcoOffsets(stbl[boxes[0].start:boxes[0].end]))
	assert.Equal(t, []uint64{200, 6093}, co64Offsets(stbl[boxes[1].start:boxes[1].end]))
}

// firstBox returns the content of the box path names, from box down.
func firstBox(t *testing.T, box []byte, path ...string) []byte {
	t.Helper()
	content := box[8:]
	for _, typ := range path[1:] {
		boxes, err := childBoxes(content)
		require.NoError(t, err)
		found := false
		for _, b := range boxes {
			if b.typ == typ {
				content = content[b.start+b.headerSize : b.end]
				found = true
				break
			}
		}
		require.True(t, found, "no %s", typ)
	}
	return content
}

// largeBox is box with a 64-bit size header.
func largeBox(typ string, content []byte) []byte {
	out := append(u32(1), []byte(typ)...)
	out = binary.BigEndian.AppendUint64(out, uint64(16+len(content)))
	return append(out, content...)
}

// A udta or free box with a 64-bit size header is read as the box it is, so
// the tags are rewritten in place rather than added as a second udta.
func TestReplaceIlstInContent_ReadsLargeSizeBoxes(t *testing.T) {
	t.Parallel()
	metadata := &Metadata{Title: "Solo"}
	for name, content := range map[string][]byte{
		"large udta":          largeBox("udta", buildMeta(&Metadata{Title: "Old"})),
		"large free, udta":    append(largeBox("free", nil), buildBox("udta", buildMeta(&Metadata{Title: "Old"}))...),
		"udta, trailing free": append(buildBox("udta", buildMeta(&Metadata{Title: "Old"})), buildBox("free", nil)...),
	} {
		out := replaceIlstInContent(content, metadata)
		assert.Equal(t, 1, bytes.Count(out, []byte("udta")), name)
		assert.Equal(t, 0, bytes.Count(out, []byte("Old")), name)
		assert.Equal(t, 1, bytes.Count(out, []byte("Solo")), name)
	}
}

// With nothing to write, every box comes back as it was, an empty one at
// the end included.
func TestReplaceIlstInContent_KeepsEmptyBoxes(t *testing.T) {
	t.Parallel()
	for name, content := range map[string][]byte{
		"trailing free":    buildBox("free", nil),
		"trailing udta":    append(buildBox("free", []byte{1}), buildBox("udta", nil)...),
		"free inside udta": buildBox("udta", buildBox("free", nil)),
	} {
		assert.Equal(t, content, replaceIlstInContent(content, &Metadata{}), name)
	}
}
