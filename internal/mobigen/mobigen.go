// Package mobigen builds MOBI, AZW3, and combo files shaped like Calibre's
// output. It returns errors instead of failing a test so the test-mode seed
// route can use it without linking the testing package into the server;
// tests call it through testgen.BuildMOBI. It lives outside internal/testgen
// because .dockerignore leaves that directory out of the image build.
package mobigen

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"

	"github.com/pkg/errors"
	"golang.org/x/text/encoding/charmap"
)

// MOBI layout constants, matching what Calibre 9 writes.
const (
	mobiHeaderLengthMOBI6 = 232
	mobiHeaderLengthKF8   = 264
	mobiTextRecordSize    = 4096
	mobiNullIndex         = 0xFFFFFFFF
	mobiEncodingUTF8      = 65001
	mobiEncodingCP1252    = 1252
	mobiCompressionNone   = 1
	mobiCompressionPalm   = 2
	mobiCompressionHuff   = 17480
	mobiEncryptionMobi    = 2
	mobiEXTHFlags         = 0x50
	mobiEXTHFlagsCombo    = 0x850
)

// Kind is the layout of a generated MOBI file.
type Kind int

const (
	// KindMOBI6 is a Mobipocket file with only the old MOBI6 book (.mobi).
	KindMOBI6 Kind = iota
	// KindKF8 is a file with only the KF8 book (.azw3).
	KindKF8
	// KindCombo is a .mobi holding a MOBI6 book, a BOUNDARY record, and
	// a KF8 book, as Calibre writes with --mobi-file-type both.
	KindCombo
)

// Compression is the text compression a generated MOBI file declares.
type Compression int

const (
	CompressionPalmDOC Compression = iota // what Calibre writes
	CompressionNone
	CompressionHuffCDIC // what kindlegen writes for large books
)

// Options configures the generated MOBI file. Each string field is one
// EXTH record and is left out when empty.
type Options struct {
	Kind Kind
	// Title is the updated-title record (503). FullName is the title stored
	// in the header and defaults to Title.
	Title    string
	FullName string
	// MOBI6Title replaces Title in the MOBI6 half of a combo file, so a test
	// can tell which half was read.
	MOBI6Title     string
	Authors        []string // one author record (100) each, written as given
	Description    string   // 103, may hold HTML
	Publisher      string   // 101
	Imprint        string   // 102
	PublishingDate string   // 106, e.g. "2021-03-04T06:00:00+00:00"
	Language       string   // 524
	ISBN           string   // 104
	// Source is the source record (112). Calibre writes "calibre:<uuid>";
	// it holds "urn:isbn:..." in some files.
	Source string
	// ASIN is the ASIN record (113). Calibre writes the book's UUID here.
	ASIN string
	// ASINAlt is the second ASIN record (504), which Kindle's own files
	// carry.
	ASINAlt  string
	Subjects []string // one subject record (105) each, written as given
	HasCover bool
	// CoverMimeType is "image/jpeg" (default, what Calibre writes for MOBI6)
	// or "image/png".
	CoverMimeType string
	// Encrypted marks every book in the file as DRM-protected.
	Encrypted   bool
	Compression Compression
	// CP1252 writes the header and EXTH text as Windows-1252 instead of UTF-8.
	CP1252 bool
	// KindleGenTextLength writes a KF8 book's text length as the end of its
	// first flow, as KindleGen does, though its text records hold every
	// flow.
	KindleGenTextLength bool
	// KindleGenNoFDST writes a KF8 book without an FDST record, as
	// KindleGen does for a book of one flow: the header's FDST field holds
	// the first and last text records, as a MOBI6 header's does, and its
	// flow count is 1.
	KindleGenNoFDST bool
	// JunkTextRecord adds a text record that is counted in the header but
	// lies past its text length and does not decompress, as some old
	// Mobipocket files have.
	JunkTextRecord bool
	// TOC is written as the NCX index of every book in the file, nested
	// through parent and child tags as KindleGen writes it.
	TOC []TOCEntry
	// MOBI6TOC replaces TOC in the MOBI6 half of a combo file.
	MOBI6TOC []TOCEntry
	// FlatMOBI6TOC writes the MOBI6 book's index the way Calibre does:
	// every entry at depth 0 in reading order, with no parent or child tags.
	FlatMOBI6TOC bool
	// NCXEntriesPerRecord and NCXLabelsPerCNCX, when positive, split the
	// index over several data and CNCX records, as a large book's is.
	NCXEntriesPerRecord int
	NCXLabelsPerCNCX    int
	// ExtraImageBytes, when positive, adds an image record of that many
	// bytes after the cover and thumbnail, making the file larger without
	// changing what it says about itself.
	ExtraImageBytes int
	// KF8 is the text of the KF8 book, which otherwise holds one short
	// chapter with no skeleton or fragment index.
	KF8 *KF8Content
	// MOBI6 is the text of the MOBI6 book, which otherwise holds one short
	// chapter.
	MOBI6 *MOBI6Content
}

// TOCEntry is one entry of a generated table of contents.
type TOCEntry struct {
	Title string
	// Target is the id of the element a KF8 entry points at, in KF8
	// content, or the place a MOBI6 entry points at, in MOBI6 content;
	// without it the entry's position is a placeholder.
	Target   string
	Children []TOCEntry
}

// Build returns the bytes of a MOBI, AZW3, or combo file shaped like
// Calibre's output: a Palm database whose record 0 holds the PalmDOC header,
// the MOBI header, the EXTH block, and the full name, followed by text
// records, image records, and the FLIS, FCIS, and EOF records. A combo file
// appends a BOUNDARY record and a KF8 book that shares the MOBI6 book's
// images, so its own first-image index points at no image.
func Build(opts Options) ([]byte, error) {
	var images [][]byte
	if opts.HasCover {
		mime := opts.CoverMimeType
		if mime == "" {
			mime = "image/jpeg"
		}
		cover, err := coverImage(mime)
		if err != nil {
			return nil, err
		}
		images = [][]byte{cover, cover} // cover, then thumbnail
	}
	if opts.ExtraImageBytes > 0 {
		extra := bytes.Repeat([]byte{0xA5}, opts.ExtraImageBytes)
		copy(extra, []byte{0xFF, 0xD8, 0xFF}) // a JPEG's magic, so it reads as an image
		images = append(images, extra)
	}

	var mobi6 *mobi6Layout
	if opts.MOBI6 != nil {
		var err error
		if mobi6, err = layoutMOBI6(opts.MOBI6, len(images)+1, opts.CP1252); err != nil {
			return nil, err
		}
		images = append(images, opts.MOBI6.Images...)
	}
	var layout *kf8Layout
	if opts.KF8 != nil {
		var err error
		if layout, err = layoutKF8(opts.KF8, len(images)+1); err != nil {
			return nil, err
		}
		images = append(images, opts.KF8.Images...)
		for _, font := range opts.KF8.Fonts {
			rec, err := fontRecord(font)
			if err != nil {
				return nil, err
			}
			images = append(images, rec)
		}
	}

	var records [][]byte
	var err error
	switch opts.Kind {
	case KindMOBI6:
		records, err = buildMOBIBook(opts, 6, 0, images, -1, nil, mobi6)
	case KindKF8:
		records, err = buildMOBIBook(opts, 8, 0, images, -1, layout, nil)
	case KindCombo:
		mobi6Opts := opts
		if opts.MOBI6Title != "" {
			mobi6Opts.Title = opts.MOBI6Title
			mobi6Opts.FullName = opts.MOBI6Title
		}
		if opts.MOBI6TOC != nil {
			mobi6Opts.TOC = opts.MOBI6TOC
		}
		// The MOBI6 book's record count does not depend on the boundary
		// index it stores, so build it once to learn where the KF8 header
		// lands, then again with that index.
		var probe, kf8 [][]byte
		if probe, err = buildMOBIBook(mobi6Opts, 6, 0, images, 0, nil, mobi6); err != nil {
			return nil, err
		}
		kf8Index := len(probe) + 1
		if records, err = buildMOBIBook(mobi6Opts, 6, 0, images, kf8Index, nil, mobi6); err != nil {
			return nil, err
		}
		if kf8, err = buildMOBIBook(opts, 8, kf8Index, nil, -1, layout, nil); err != nil {
			return nil, err
		}
		records = append(records, []byte("BOUNDARY"))
		records = append(records, kf8...)
	default:
		return nil, errors.Errorf("unknown MOBI kind %d", opts.Kind)
	}
	if err != nil {
		return nil, err
	}
	records = append(records, []byte{0xE9, 0x8E, 0x0D, 0x0A}) // EOF

	return buildPalmDatabase(pdbName(opts), records), nil
}

// coverImage returns a 100x100 solid image in the given format.
func coverImage(mimeType string) ([]byte, error) {
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	blue := color.RGBA{0, 100, 200, 255}
	for y := 0; y < 100; y++ {
		for x := 0; x < 100; x++ {
			img.Set(x, y, blue)
		}
	}

	var buf bytes.Buffer
	var err error
	if mimeType == "image/png" {
		err = png.Encode(&buf, img)
	} else {
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90})
	}
	if err != nil {
		return nil, errors.Wrapf(err, "encode %s cover", mimeType)
	}
	return buf.Bytes(), nil
}

// buildMOBIBook returns the records of one book: header record, text
// records, the HUFF and CDIC records when compressed that way, the images,
// and then FDST (KF8 only), FLIS, and FCIS. base is the absolute index of the
// header record. kf8Index, when not negative, is written as the KF8 boundary
// record (121) of a combo file's MOBI6 header. layout, for a KF8 book, is
// its text and indexes; mobi6, for a MOBI6 book, is its text.
func buildMOBIBook(opts Options, version uint32, base int, images [][]byte, kf8Index int, layout *kf8Layout, mobi6 *mobi6Layout) ([][]byte, error) {
	text := []byte("<html><head></head><body><h1>Chapter One</h1><p>Hello world.</p></body></html>")
	switch {
	case layout != nil:
		text = layout.text
	case mobi6 != nil:
		text = mobi6.text
	}
	raw := splitTextRecords(text, mobiTextRecordSize)
	var textRecords [][]byte
	for _, rec := range raw {
		textRecords = append(textRecords, compressMOBIText(rec, opts.Compression))
	}

	var extraFlags uint32
	if len(opts.TOC) > 0 {
		// Calibre ends each text record with a multibyte entry and then the
		// trailing byte sequence (TBS) that names the index entries the
		// record touches; this TBS is three opaque bytes and its size. The
		// multibyte entry repeats the bytes that finish a character the
		// record ends inside, which readers drop, and then their count.
		extraFlags = 0b11
		for i := range textRecords {
			var overlap []byte
			if i+1 < len(raw) && !opts.CP1252 {
				for _, b := range raw[i+1][:min(3, len(raw[i+1]))] {
					if b&0xC0 != 0x80 {
						break
					}
					overlap = append(overlap, b)
				}
			}
			textRecords[i] = append(textRecords[i], overlap...)
			textRecords[i] = append(textRecords[i], byte(len(overlap)), 0x86, 0x80, 0x07, 0x84)
		}
	}

	if opts.JunkTextRecord {
		// A PalmDOC back-reference before the start of the record.
		junk := []byte{0x80, 0x08}
		if extraFlags != 0 {
			junk = append(junk, 0x00, 0x86, 0x80, 0x07, 0x84)
		}
		textRecords = append(textRecords, junk)
	}

	var after [][]byte
	var huffIndex, huffCount uint32 = 0, 0
	if opts.Compression == CompressionHuffCDIC {
		huffIndex = u32(1 + len(textRecords))
		cdic := cdicRecords()
		huffCount = u32(1 + len(cdic))
		after = append(after, huffRecord())
		after = append(after, cdic...)
	}

	firstNonBook := 1 + len(textRecords) + len(after)
	// Like Calibre, the NCX index follows the text and comes before the
	// images. Its index counts from the book's own header record.
	ncxIndex := uint32(mobiNullIndex)
	if len(opts.TOC) > 0 {
		ncxIndex = u32(1 + len(textRecords) + len(after))
		flat := version != 8 && opts.FlatMOBI6TOC
		var targets map[string][2]uint32
		if layout != nil {
			targets = layout.targets
		}
		var places map[string]uint32
		if mobi6 != nil {
			places = mobi6.places
		}
		ncx, err := ncxRecords(opts.TOC, version == 8, flat, opts.CP1252, opts.NCXEntriesPerRecord, opts.NCXLabelsPerCNCX, targets, places)
		if err != nil {
			return nil, err
		}
		after = append(after, ncx...)
	}
	// Calibre writes the skeleton and fragment indexes after the NCX.
	skeletonIndex, fragmentIndex := uint32(mobiNullIndex), uint32(mobiNullIndex)
	if layout != nil {
		skeletonIndex = u32(1 + len(textRecords) + len(after))
		after = append(after, layout.skeletonIndex()...)
		fragmentIndex = u32(1 + len(textRecords) + len(after))
		after = append(after, layout.fragmentIndex()...)
	}
	firstImage := uint32(mobiNullIndex)
	if len(images) > 0 {
		firstImage = u32(base + 1 + len(textRecords) + len(after))
	} else if version == 8 && base > 0 {
		// The images of a combo file belong to the MOBI6 book. Calibre's
		// KF8 header still names a first image, at an index that holds no
		// image whether read as absolute or as relative to the KF8 header.
		firstImage = uint32(base)
	}
	after = append(after, images...)
	// Trailer indexes count from the book's own header record.
	fdstIndex := uint32(mobiNullIndex)
	if version == 8 && !opts.KindleGenNoFDST {
		fdstIndex = u32(1 + len(textRecords) + len(after))
		if layout != nil {
			after = append(after, layout.fdst())
		} else {
			after = append(after, fdstRecord(len(text)))
		}
	}
	flisIndex := u32(1 + len(textRecords) + len(after))
	after = append(after, flisRecord(), fcisRecord(len(text)))

	header, err := buildMOBIHeaderRecord(opts, mobiHeaderSpec{
		version:      version,
		textLength:   textLength(opts, text, layout),
		textRecords:  u16(len(textRecords)),
		firstNonBook: u32(firstNonBook),
		firstImage:   firstImage,
		hasImages:    len(images) > 0 || (version == 8 && base > 0 && opts.HasCover),
		huffIndex:    huffIndex,
		huffCount:    huffCount,
		fdstIndex:    fdstIndex,
		flisIndex:    flisIndex,
		fcisIndex:    flisIndex + 1,
		ncxIndex:     ncxIndex,
		skeleton:     skeletonIndex,
		fragment:     fragmentIndex,
		fdstCount:    fdstCount(layout),
		extraFlags:   extraFlags,
		kf8Index:     kf8Index,
	})
	if err != nil {
		return nil, err
	}

	records := [][]byte{header}
	records = append(records, textRecords...)
	return append(records, after...), nil
}

type mobiHeaderSpec struct {
	version      uint32
	textLength   uint32
	textRecords  uint16
	firstNonBook uint32
	firstImage   uint32
	hasImages    bool
	huffIndex    uint32
	huffCount    uint32
	fdstIndex    uint32
	flisIndex    uint32
	fcisIndex    uint32
	ncxIndex     uint32
	skeleton     uint32
	fragment     uint32
	fdstCount    uint32
	extraFlags   uint32
	kf8Index     int
}

func buildMOBIHeaderRecord(opts Options, spec mobiHeaderSpec) ([]byte, error) {
	// encode keeps the first failure, which is returned once the record is
	// built, so buildEXTH can call it like a plain conversion.
	var encodeErr error
	encode := func(s string) []byte {
		if !opts.CP1252 {
			return []byte(s)
		}
		b, err := charmap.Windows1252.NewEncoder().Bytes([]byte(s))
		if err != nil && encodeErr == nil {
			encodeErr = errors.Wrapf(err, "encode %q as Windows-1252", s)
		}
		return b
	}

	headerLength := uint32(mobiHeaderLengthMOBI6)
	if spec.version == 8 || spec.kf8Index >= 0 {
		headerLength = mobiHeaderLengthKF8
	}

	exth := buildEXTH(opts, spec, encode)
	fullName := opts.FullName
	if fullName == "" {
		fullName = opts.Title
	}
	fullNameBytes := encode(fullName)

	var compression uint16
	switch opts.Compression {
	case CompressionPalmDOC:
		compression = mobiCompressionPalm
	case CompressionNone:
		compression = mobiCompressionNone
	case CompressionHuffCDIC:
		compression = mobiCompressionHuff
	}
	encoding := uint32(mobiEncodingUTF8)
	if opts.CP1252 {
		encoding = mobiEncodingCP1252
	}

	h := make([]byte, 16+headerLength)
	be := binary.BigEndian
	// PalmDOC header.
	be.PutUint16(h[0:], compression)
	be.PutUint32(h[4:], spec.textLength)
	be.PutUint16(h[8:], spec.textRecords)
	be.PutUint16(h[10:], mobiTextRecordSize)
	if opts.Encrypted {
		be.PutUint16(h[12:], mobiEncryptionMobi)
	}
	// MOBI header.
	copy(h[16:], "MOBI")
	be.PutUint32(h[20:], headerLength)
	be.PutUint32(h[24:], 2) // book
	be.PutUint32(h[28:], encoding)
	be.PutUint32(h[32:], 0x2A2B2C2D) // unique ID
	be.PutUint32(h[36:], spec.version)
	for off := 40; off < 80; off += 4 {
		be.PutUint32(h[off:], mobiNullIndex) // orthographic and inflection indexes
	}
	be.PutUint32(h[80:], spec.firstNonBook)
	be.PutUint32(h[84:], u32(len(h)+len(exth)))
	be.PutUint32(h[88:], u32(len(fullNameBytes)))
	be.PutUint32(h[92:], 9) // locale: English
	be.PutUint32(h[104:], spec.version)
	be.PutUint32(h[108:], spec.firstImage)
	be.PutUint32(h[112:], spec.huffIndex)
	be.PutUint32(h[116:], spec.huffCount)
	exthFlags := uint32(mobiEXTHFlags)
	if spec.kf8Index >= 0 {
		exthFlags = mobiEXTHFlagsCombo
	}
	be.PutUint32(h[128:], exthFlags)
	be.PutUint32(h[164:], mobiNullIndex)
	if opts.Encrypted {
		// Retail files point at a DRM voucher block in record 0.
		be.PutUint32(h[168:], u32(len(h)+len(exth)))
		be.PutUint32(h[172:], 1)
		be.PutUint32(h[176:], 48)
		be.PutUint32(h[180:], 1)
	} else {
		be.PutUint32(h[168:], mobiNullIndex)
	}
	if spec.version == 8 && !opts.KindleGenNoFDST {
		be.PutUint32(h[192:], spec.fdstIndex)
	} else {
		be.PutUint16(h[192:], 1) // first and last content records
		be.PutUint16(h[194:], spec.textRecords)
	}
	be.PutUint32(h[196:], 1)
	be.PutUint32(h[200:], spec.fcisIndex)
	be.PutUint32(h[204:], 1)
	be.PutUint32(h[208:], spec.flisIndex)
	be.PutUint32(h[212:], 1)
	be.PutUint32(h[224:], mobiNullIndex)
	be.PutUint32(h[232:], mobiNullIndex)
	be.PutUint32(h[236:], mobiNullIndex)
	be.PutUint32(h[240:], spec.extraFlags)
	be.PutUint32(h[244:], spec.ncxIndex)
	if headerLength == mobiHeaderLengthKF8 {
		for off := 248; off < 280; off += 4 {
			be.PutUint32(h[off:], mobiNullIndex)
		}
		if spec.version == 8 && !opts.KindleGenNoFDST {
			be.PutUint32(h[196:], spec.fdstCount)
		}
		if spec.version == 8 {
			be.PutUint32(h[248:], spec.fragment)
			be.PutUint32(h[252:], spec.skeleton)
		}
	}

	var rec bytes.Buffer
	rec.Write(h)
	rec.Write(exth)
	rec.Write(fullNameBytes)
	// Calibre pads record 0 with zeros so Kindles can rewrite it in place.
	rec.Write(make([]byte, 2+(4-len(fullNameBytes)%4)%4+1024))
	if encodeErr != nil {
		return nil, encodeErr
	}
	return rec.Bytes(), nil
}

// textLength is the text length the header gives.
func textLength(opts Options, text []byte, layout *kf8Layout) uint32 {
	if opts.KindleGenTextLength && layout != nil {
		return u32(layout.flowEnds[0])
	}
	return u32(len(text))
}

// fdstCount is the number of flows the FDST record lists.
func fdstCount(layout *kf8Layout) uint32 {
	if layout == nil {
		return 1
	}
	return u32(len(layout.flowEnds))
}

// buildEXTH writes the EXTH block in the record order Calibre uses.
func buildEXTH(opts Options, spec mobiHeaderSpec, encode func(string) []byte) []byte {
	type record struct {
		typ  uint32
		data []byte
	}
	var recs []record
	addString := func(typ uint32, value string) {
		if value != "" {
			recs = append(recs, record{typ, encode(value)})
		}
	}
	addUint32 := func(typ uint32, value uint32) {
		b := make([]byte, 4)
		binary.BigEndian.PutUint32(b, value)
		recs = append(recs, record{typ, b})
	}

	addString(503, opts.Title)
	addString(524, opts.Language)
	for _, author := range opts.Authors {
		addString(100, author)
	}
	addString(104, opts.ISBN)
	addString(103, opts.Description)
	addString(101, opts.Publisher)
	addString(102, opts.Imprint)
	for _, subject := range opts.Subjects {
		addString(105, subject)
	}
	addString(113, opts.ASIN)
	addString(504, opts.ASINAlt)
	addString(112, opts.Source)
	addString(501, "EBOK")
	addString(106, opts.PublishingDate)
	addUint32(204, 202) // creator software: Calibre
	if spec.hasImages {
		addUint32(201, 0) // cover offset
		addUint32(203, 0) // no fake cover
		addUint32(202, 1) // thumbnail offset
		addString(129, "kindle:embed:0001")
	}
	if spec.kf8Index >= 0 {
		addUint32(121, u32(spec.kf8Index))
	}
	if opts.Encrypted {
		addString(208, "watermark")
	}

	var body bytes.Buffer
	for _, r := range recs {
		_ = binary.Write(&body, binary.BigEndian, r.typ)
		_ = binary.Write(&body, binary.BigEndian, u32(8+len(r.data)))
		body.Write(r.data)
	}
	pad := (4 - body.Len()%4) % 4

	var out bytes.Buffer
	out.WriteString("EXTH")
	_ = binary.Write(&out, binary.BigEndian, u32(12+body.Len()+pad))
	_ = binary.Write(&out, binary.BigEndian, u32(len(recs)))
	out.Write(body.Bytes())
	out.Write(make([]byte, pad))
	return out.Bytes()
}

// compressMOBIText returns one text record. PalmDOC output uses only the
// literal forms of the format, which any decoder reads.
func compressMOBIText(text []byte, compression Compression) []byte {
	switch compression {
	case CompressionNone:
		return append([]byte(nil), text...)
	case CompressionHuffCDIC:
		return huffEncode(text, true)
	case CompressionPalmDOC:
	}
	var out []byte
	for _, b := range text {
		if b == 0 || (b >= 0x09 && b <= 0x7F) {
			out = append(out, b)
		} else {
			out = append(out, 1, b)
		}
	}
	return out
}

func fdstRecord(textLength int) []byte {
	r := make([]byte, 20)
	copy(r, "FDST")
	binary.BigEndian.PutUint32(r[4:], 12)
	binary.BigEndian.PutUint32(r[8:], 1)
	binary.BigEndian.PutUint32(r[16:], u32(textLength))
	return r
}

func flisRecord() []byte {
	return []byte{
		'F', 'L', 'I', 'S', 0, 0, 0, 8, 0, 65, 0, 0, 0, 0, 0, 0,
		0xFF, 0xFF, 0xFF, 0xFF, 0, 1, 0, 3, 0, 0, 0, 3, 0, 0, 0, 1, 0xFF, 0xFF, 0xFF, 0xFF,
	}
}

func fcisRecord(textLength int) []byte {
	r := []byte{
		'F', 'C', 'I', 'S', 0, 0, 0, 20, 0, 0, 0, 16, 0, 0, 0, 1, 0, 0, 0, 0,
		0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 32, 0, 0, 0, 8, 0, 1, 0, 1, 0, 0, 0, 0,
	}
	binary.BigEndian.PutUint32(r[20:], u32(textLength))
	return r
}

// buildPalmDatabase wraps records in a Palm database with type BOOKMOBI.
func buildPalmDatabase(name string, records [][]byte) []byte {
	const headerSize = 78
	listSize := 8*len(records) + 2 // record list plus two bytes of gap

	var out bytes.Buffer
	nameField := make([]byte, 32)
	copy(nameField[:31], name)
	out.Write(nameField)
	out.Write(make([]byte, 28)) // attributes, version, dates, modification number, app info, sort info
	out.WriteString("BOOKMOBI")
	_ = binary.Write(&out, binary.BigEndian, u32(2*len(records)-1)) // unique ID seed
	_ = binary.Write(&out, binary.BigEndian, uint32(0))             // next record list
	_ = binary.Write(&out, binary.BigEndian, u16(len(records)))

	offset := headerSize + listSize
	for i, rec := range records {
		_ = binary.Write(&out, binary.BigEndian, u32(offset))
		_ = binary.Write(&out, binary.BigEndian, u32(2*i)) // attributes 0, unique ID 2*i
		offset += len(rec)
	}
	out.Write([]byte{0, 0})
	for _, rec := range records {
		out.Write(rec)
	}
	return out.Bytes()
}

// pdbName is the Palm database name Calibre writes: the title with spaces
// replaced by underscores, cut to 31 bytes.
func pdbName(opts Options) string {
	name := opts.FullName
	if name == "" {
		name = opts.Title
	}
	if name == "" {
		name = "Unknown"
	}
	name = strings.ReplaceAll(name, " ", "_")
	if len(name) > 31 {
		name = name[:31]
	}
	return name
}

// u32 and u16 narrow sizes, counts, and indexes, which stay small in a
// generated test file.
func u32(n int) uint32 { return uint32(n) } //nolint:gosec // test files are far below 4 GiB

func u16(n int) uint16 { return uint16(n) } //nolint:gosec // test files have few records
