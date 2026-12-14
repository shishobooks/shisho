package mp3

import (
	"bytes"
	"encoding/binary"
	"sort"
	"strings"
)

// pictureTypeFrontCover is the APIC picture type of a front cover.
const pictureTypeFrontCover = 3

// cover returns the tag's cover image: the first front cover (APIC picture
// type 3), else the first picture. Only JPEG and PNG images count.
func (t *id3v2Tag) cover() ([]byte, string) {
	if t == nil {
		return nil, ""
	}
	var fallback []byte
	var fallbackMime string
	for _, f := range t.frames {
		var (
			data    []byte
			mime    string
			picType byte
			ok      bool
		)
		switch f.id {
		case "APIC":
			data, mime, picType, ok = parseAPIC(f.data)
		case "PIC":
			data, mime, picType, ok = parsePIC(f.data)
		default:
			continue
		}
		if !ok {
			continue
		}
		if picType == pictureTypeFrontCover {
			return data, mime
		}
		if fallback == nil {
			fallback, fallbackMime = data, mime
		}
	}
	return fallback, fallbackMime
}

// parseAPIC parses an ID3v2.3/v2.4 attached picture: encoding, a Latin-1
// MIME type, the picture type, a description, then the image.
func parseAPIC(b []byte) ([]byte, string, byte, bool) {
	if len(b) < 2 {
		return nil, "", 0, false
	}
	enc := b[0]
	mimeBytes, rest := splitTerminated(encodingLatin1, b[1:])
	declared := strings.ToLower(strings.TrimSpace(string(mimeBytes)))
	if declared == "-->" || len(rest) < 1 {
		// "-->" means the frame holds a URL, not an image.
		return nil, "", 0, false
	}
	picType := rest[0]
	_, data := splitTerminated(enc, rest[1:])
	mime, ok := imageMime(data, declared)
	return data, mime, picType, ok
}

// parsePIC parses an ID3v2.2 picture: encoding, a three-letter image
// format, the picture type, a description, then the image.
func parsePIC(b []byte) ([]byte, string, byte, bool) {
	if len(b) < 5 {
		return nil, "", 0, false
	}
	enc := b[0]
	format := strings.ToUpper(string(b[1:4]))
	if format == "-->" {
		return nil, "", 0, false
	}
	picType := b[4]
	_, data := splitTerminated(enc, b[5:])
	declared := ""
	switch format {
	case "JPG":
		declared = "image/jpeg"
	case "PNG":
		declared = "image/png"
	}
	mime, ok := imageMime(data, declared)
	return data, mime, picType, ok
}

// imageMime names a picture's type from its bytes, falling back to the
// declared MIME type when the bytes match neither JPEG nor PNG.
func imageMime(data []byte, declared string) (string, bool) {
	switch {
	case len(data) == 0:
		return "", false
	case bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}):
		return "image/jpeg", true
	case bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G'}):
		return "image/png", true
	}
	switch declared {
	case "image/jpeg", "image/jpg":
		return "image/jpeg", true
	case "image/png":
		return "image/png", true
	}
	return "", false
}

// chapter is a CHAP frame.
type chapter struct {
	id      string
	title   string
	startMs int64
}

// tocEntry is a CTOC frame.
type tocEntry struct {
	id       string
	topLevel bool
	children []string
}

// CTOC flags.
const ctocFlagTopLevel = 0x02

// chapters returns the tag's chapters: in the order of the top-level table
// of contents when there is one (chapters it leaves out follow, by start
// time), otherwise by start time.
func (t *id3v2Tag) chapters() []chapter {
	if t == nil || t.major < 3 {
		return nil
	}
	byID := map[string]chapter{}
	var all []chapter
	var tocs []tocEntry
	for _, f := range t.frames {
		switch f.id {
		case "CHAP":
			if ch, ok := parseCHAP(t.major, f.data, t.budget); ok {
				if _, dup := byID[ch.id]; dup {
					continue
				}
				byID[ch.id] = ch
				all = append(all, ch)
			}
		case "CTOC":
			if toc, ok := parseCTOC(f.data); ok {
				tocs = append(tocs, toc)
			}
		}
	}
	if len(all) == 0 {
		return nil
	}

	var ordered []chapter
	if root, ok := rootTOC(tocs); ok {
		tocByID := make(map[string]tocEntry, len(tocs))
		for _, toc := range tocs {
			tocByID[toc.id] = toc
		}
		seen := map[string]bool{}
		// A depth-first walk, each table entered once, the first time it's
		// reached: repeated or cyclic references can't multiply the walk,
		// which reads each child entry at most once. It keeps its own
		// stack, since a hostile tag can nest tables deeper than recursion
		// should go.
		walkedTOC := map[string]bool{root.id: true}
		type frame struct {
			children []string
			next     int
		}
		stack := []frame{{children: root.children}}
		for len(stack) > 0 {
			top := &stack[len(stack)-1]
			if top.next == len(top.children) {
				stack = stack[:len(stack)-1]
				continue
			}
			child := top.children[top.next]
			top.next++
			if ch, ok := byID[child]; ok && !seen[child] {
				seen[child] = true
				ordered = append(ordered, ch)
			} else if sub, ok := tocByID[child]; ok && !walkedTOC[child] {
				walkedTOC[child] = true
				stack = append(stack, frame{children: sub.children})
			}
		}
		var rest []chapter
		for _, ch := range all {
			if !seen[ch.id] {
				rest = append(rest, ch)
			}
		}
		sortByStart(rest)
		ordered = append(ordered, rest...)
	} else {
		ordered = all
		sortByStart(ordered)
	}
	return ordered
}

// rootTOC picks the top-level table of contents, or the first one when
// none is marked top-level.
func rootTOC(tocs []tocEntry) (tocEntry, bool) {
	for _, toc := range tocs {
		if toc.topLevel {
			return toc, true
		}
	}
	if len(tocs) > 0 {
		return tocs[0], true
	}
	return tocEntry{}, false
}

func sortByStart(chapters []chapter) {
	sort.SliceStable(chapters, func(i, j int) bool {
		return chapters[i].startMs < chapters[j].startMs
	})
}

// parseCHAP parses a chapter frame: a Latin-1 element ID, start and end
// times in milliseconds, start and end byte offsets, then sub-frames (the
// title is a TIT2 sub-frame).
func parseCHAP(major byte, b []byte, budget *inflateBudget) (chapter, bool) {
	idBytes, rest := splitTerminated(encodingLatin1, b)
	if len(rest) < 16 {
		return chapter{}, false
	}
	ch := chapter{
		id:      string(idBytes),
		startMs: int64(binary.BigEndian.Uint32(rest[0:4])),
	}
	sub := &id3v2Tag{major: major, frames: parseFrames(major, rest[16:], false, budget), budget: budget}
	ch.title = sub.firstText("TIT2")
	return ch, true
}

// parseCTOC parses a table of contents frame: a Latin-1 element ID, flags,
// an entry count, then that many Latin-1 child element IDs.
func parseCTOC(b []byte) (tocEntry, bool) {
	idBytes, rest := splitTerminated(encodingLatin1, b)
	if len(rest) < 2 {
		return tocEntry{}, false
	}
	toc := tocEntry{id: string(idBytes), topLevel: rest[0]&ctocFlagTopLevel != 0}
	count := int(rest[1])
	rest = rest[2:]
	for i := 0; i < count && len(rest) > 0; i++ {
		var child []byte
		child, rest = splitTerminated(encodingLatin1, rest)
		toc.children = append(toc.children, string(child))
	}
	return toc, true
}
