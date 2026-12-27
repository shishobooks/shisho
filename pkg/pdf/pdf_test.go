package pdf

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var testdataDir string

func TestMain(m *testing.M) {
	// Create test fixtures as raw PDF files with full control over the info
	// dict: pdfcpu's write path would overwrite CreationDate, ModDate, and
	// Producer.
	dir, err := os.MkdirTemp("", "pdf-test-*")
	if err != nil {
		panic("failed to create temp dir: " + err.Error())
	}
	testdataDir = dir

	if err := createWithMetadata(dir); err != nil {
		panic("failed to create with-metadata.pdf: " + err.Error())
	}
	if err := createNoMetadata(dir); err != nil {
		panic("failed to create no-metadata.pdf: " + err.Error())
	}
	if err := createMultipleAuthors(dir); err != nil {
		panic("failed to create multiple-authors.pdf: " + err.Error())
	}
	if err := createInvalidPDF(dir); err != nil {
		panic("failed to create invalid.pdf: " + err.Error())
	}
	if err := createWithEmbeddedImage(dir); err != nil {
		panic("failed to create with-image.pdf: " + err.Error())
	}
	if err := createWithLanguage(dir); err != nil {
		panic("failed to create with-language.pdf: " + err.Error())
	}

	code := m.Run()

	os.RemoveAll(dir)
	os.Exit(code)
}

// writeRawPDF writes a minimal PDF with exact control over page count and info dict.
// infoEntries maps PDF info dict keys (Title, Author, Subject, Keywords, CreationDate)
// to their string values. Pass nil for no info dict.
func writeRawPDF(outPath string, pageCount int, infoEntries map[string]string) error {
	// Build the PDF incrementally, tracking object numbers and byte offsets.
	// PDF spec: header, body (objects), xref table, trailer.
	var b strings.Builder

	// Track offsets of each object for the xref table
	var offsets []int
	objNum := 1

	// Write header
	b.WriteString("%PDF-1.4\n")

	// Object 1: Catalog
	catalogObj := objNum
	objNum++
	offsets = append(offsets, b.Len())
	b.WriteString(fmt.Sprintf("%d 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n", catalogObj))

	// Object 2: Pages (root page tree node)
	pagesObj := objNum
	objNum++
	offsets = append(offsets, b.Len())

	// Build Kids array
	firstPageObj := objNum
	kidsParts := make([]string, pageCount)
	for i := 0; i < pageCount; i++ {
		kidsParts[i] = fmt.Sprintf("%d 0 R", firstPageObj+i)
	}
	kidsArr := strings.Join(kidsParts, " ")

	b.WriteString(fmt.Sprintf("%d 0 obj\n<< /Type /Pages /Kids [%s] /Count %d /MediaBox [0 0 612 792] >>\nendobj\n",
		pagesObj, kidsArr, pageCount))

	// Page objects
	for i := 0; i < pageCount; i++ {
		offsets = append(offsets, b.Len())
		b.WriteString(fmt.Sprintf("%d 0 obj\n<< /Type /Page /Parent %d 0 R >>\nendobj\n",
			objNum, pagesObj))
		objNum++
	}

	// Info dict object (optional)
	infoObj := 0
	if len(infoEntries) > 0 {
		infoObj = objNum
		objNum++
		offsets = append(offsets, b.Len())

		var infoStr strings.Builder
		infoStr.WriteString(fmt.Sprintf("%d 0 obj\n<< ", infoObj))
		for k, v := range infoEntries {
			// PDF string literal: wrap in parentheses, escape special chars
			escaped := strings.ReplaceAll(v, "\\", "\\\\")
			escaped = strings.ReplaceAll(escaped, "(", "\\(")
			escaped = strings.ReplaceAll(escaped, ")", "\\)")
			infoStr.WriteString(fmt.Sprintf("/%s (%s) ", k, escaped))
		}
		infoStr.WriteString(">>\nendobj\n")
		b.WriteString(infoStr.String())
	}

	// Xref table
	xrefOffset := b.Len()
	b.WriteString("xref\n")
	b.WriteString(fmt.Sprintf("0 %d\n", objNum))
	b.WriteString("0000000000 65535 f \n")
	for _, off := range offsets {
		b.WriteString(fmt.Sprintf("%010d 00000 n \n", off))
	}

	// Trailer
	b.WriteString("trailer\n")
	b.WriteString(fmt.Sprintf("<< /Size %d /Root %d 0 R", objNum, catalogObj))
	if infoObj > 0 {
		b.WriteString(fmt.Sprintf(" /Info %d 0 R", infoObj))
	}
	b.WriteString(" >>\n")
	b.WriteString("startxref\n")
	b.WriteString(fmt.Sprintf("%d\n", xrefOffset))
	b.WriteString("%%EOF\n")

	return os.WriteFile(outPath, []byte(b.String()), 0644)
}

func createWithMetadata(dir string) error {
	return writeRawPDF(
		filepath.Join(dir, "with-metadata.pdf"),
		3,
		map[string]string{
			"Title":        "Test PDF Title",
			"Author":       "Test Author",
			"Subject":      "A test PDF description",
			"Keywords":     "fiction, sci-fi",
			"CreationDate": "D:20240615103000+00'00'",
		},
	)
}

func createNoMetadata(dir string) error {
	// No info dict at all
	return writeRawPDF(filepath.Join(dir, "no-metadata.pdf"), 2, nil)
}

func createMultipleAuthors(dir string) error {
	return writeRawPDF(
		filepath.Join(dir, "multiple-authors.pdf"),
		1,
		map[string]string{
			"Author": "Alpha & Beta; Gamma, Delta",
		},
	)
}

func createInvalidPDF(dir string) error {
	return os.WriteFile(filepath.Join(dir, "invalid.pdf"), []byte("this is not a valid PDF file"), 0644)
}

func TestParse_WithMetadata(t *testing.T) {
	t.Parallel()

	path := filepath.Join(testdataDir, "with-metadata.pdf")
	meta, err := Parse(path)
	require.NoError(t, err)

	assert.Equal(t, "Test PDF Title", meta.Title)
	require.Len(t, meta.Authors, 1)
	assert.Equal(t, "Test Author", meta.Authors[0].Name)
	assert.Empty(t, meta.Authors[0].Role, "PDF authors should have no role")
	assert.Equal(t, "A test PDF description", meta.Description)
	require.NotNil(t, meta.ReleaseDate)
	assert.Equal(t, 2024, meta.ReleaseDate.Year())
	assert.Equal(t, time.Month(6), meta.ReleaseDate.Month())
	assert.Equal(t, 15, meta.ReleaseDate.Day())
	require.NotNil(t, meta.PageCount)
	assert.Equal(t, 3, *meta.PageCount)
	assert.Equal(t, models.DataSourcePDFMetadata, meta.DataSource)
}

func TestParse_NoMetadata(t *testing.T) {
	t.Parallel()

	path := filepath.Join(testdataDir, "no-metadata.pdf")
	meta, err := Parse(path)
	require.NoError(t, err)

	assert.Empty(t, meta.Title)
	assert.Empty(t, meta.Authors)
	assert.Empty(t, meta.Description)
	assert.Nil(t, meta.ReleaseDate)
	require.NotNil(t, meta.PageCount)
	assert.Equal(t, 2, *meta.PageCount)
	assert.Equal(t, models.DataSourcePDFMetadata, meta.DataSource)
}

func TestParse_MultipleAuthors(t *testing.T) {
	t.Parallel()

	path := filepath.Join(testdataDir, "multiple-authors.pdf")
	meta, err := Parse(path)
	require.NoError(t, err)

	require.Len(t, meta.Authors, 4)
	assert.Equal(t, "Alpha", meta.Authors[0].Name)
	assert.Equal(t, "Beta", meta.Authors[1].Name)
	assert.Equal(t, "Gamma", meta.Authors[2].Name)
	assert.Equal(t, "Delta", meta.Authors[3].Name)
}

func TestParse_Keywords(t *testing.T) {
	t.Parallel()

	path := filepath.Join(testdataDir, "with-metadata.pdf")
	meta, err := Parse(path)
	require.NoError(t, err)

	require.Len(t, meta.Tags, 2)
	assert.Equal(t, "fiction", meta.Tags[0])
	assert.Equal(t, "sci-fi", meta.Tags[1])
}

func TestParse_Language(t *testing.T) {
	t.Parallel()

	path := filepath.Join(testdataDir, "with-language.pdf")
	meta, err := Parse(path)
	require.NoError(t, err)

	require.NotNil(t, meta.Language, "Language should be extracted from PDF catalog Lang entry")
	assert.Equal(t, "en-US", *meta.Language)
}

func TestParse_InvalidPDF(t *testing.T) {
	t.Parallel()

	path := filepath.Join(testdataDir, "invalid.pdf")
	_, err := Parse(path)
	assert.Error(t, err)
}

func TestParse_CoverFromEmbeddedImage(t *testing.T) {
	t.Parallel()

	path := filepath.Join(testdataDir, "with-image.pdf")
	meta, err := Parse(path)
	require.NoError(t, err)

	assert.NotEmpty(t, meta.CoverData, "CoverData should be non-empty for PDF with embedded image")
	assert.Contains(t, []string{"image/jpeg", "image/png"}, meta.CoverMimeType,
		"CoverMimeType should be jpeg or png")
}

func TestParse_CoverFromRenderedPage(t *testing.T) {
	t.Parallel()

	// The no-metadata.pdf is a text-only PDF with no embedded images,
	// so cover extraction should fall through to Tier 2 (WASM rendering).
	path := filepath.Join(testdataDir, "no-metadata.pdf")
	meta, err := Parse(path)
	require.NoError(t, err)

	assert.NotEmpty(t, meta.CoverData, "CoverData should be non-empty from rendered page")
	assert.Equal(t, "image/jpeg", meta.CoverMimeType,
		"Rendered page cover should be JPEG")
}

// createWithLanguage creates a minimal PDF with /Lang (en-US) in the catalog dict.
func createWithLanguage(dir string) error {
	var b strings.Builder
	var offsets []int

	b.WriteString("%PDF-1.4\n")

	// Obj 1: Catalog with Lang entry
	offsets = append(offsets, b.Len())
	b.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R /Lang (en-US) >>\nendobj\n")

	// Obj 2: Pages
	offsets = append(offsets, b.Len())
	b.WriteString("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 /MediaBox [0 0 612 792] >>\nendobj\n")

	// Obj 3: Page
	offsets = append(offsets, b.Len())
	b.WriteString("3 0 obj\n<< /Type /Page /Parent 2 0 R >>\nendobj\n")

	xrefOffset := b.Len()
	b.WriteString("xref\n")
	b.WriteString(fmt.Sprintf("0 %d\n", 4))
	b.WriteString("0000000000 65535 f \n")
	for _, off := range offsets {
		b.WriteString(fmt.Sprintf("%010d 00000 n \n", off))
	}
	b.WriteString("trailer\n")
	b.WriteString("<< /Size 4 /Root 1 0 R >>\n")
	b.WriteString("startxref\n")
	b.WriteString(fmt.Sprintf("%d\n", xrefOffset))
	b.WriteString("%%EOF\n")

	return os.WriteFile(filepath.Join(dir, "with-language.pdf"), []byte(b.String()), 0644)
}

// createWithEmbeddedImage creates a PDF with a JPEG image embedded on page 1.
// This is used to test Tier 1 (pdfcpu embedded image extraction).
func createWithEmbeddedImage(dir string) error {
	// Create a small 4x4 red JPEG image in memory.
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4; x++ {
			img.Set(x, y, color.RGBA{R: 255, G: 0, B: 0, A: 255})
		}
	}
	var jpegBuf bytes.Buffer
	if err := jpeg.Encode(&jpegBuf, img, &jpeg.Options{Quality: 90}); err != nil {
		return err
	}
	jpegData := jpegBuf.Bytes()

	// Build a raw PDF with the JPEG image embedded as an XObject on page 1.
	// PDF structure:
	//   Obj 1: Catalog -> Pages (obj 2)
	//   Obj 2: Pages -> [Page (obj 3)]
	//   Obj 3: Page -> Resources (XObject -> Im0 = obj 4), Contents (obj 5)
	//   Obj 4: Image XObject (DCTDecode JPEG stream)
	//   Obj 5: Content stream (draws the image)
	var buf bytes.Buffer
	offsets := []int{}

	buf.WriteString("%PDF-1.4\n")

	// Obj 1: Catalog
	offsets = append(offsets, buf.Len())
	buf.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")

	// Obj 2: Pages
	offsets = append(offsets, buf.Len())
	buf.WriteString("2 0 obj\n<< /Type /Pages /Kids [3 0 R] /Count 1 /MediaBox [0 0 612 792] >>\nendobj\n")

	// Obj 3: Page with Resources and Contents
	offsets = append(offsets, buf.Len())
	buf.WriteString("3 0 obj\n<< /Type /Page /Parent 2 0 R /Resources << /XObject << /Im0 4 0 R >> >> /Contents 5 0 R >>\nendobj\n")

	// Obj 4: Image XObject (JPEG)
	offsets = append(offsets, buf.Len())
	buf.WriteString(fmt.Sprintf("4 0 obj\n<< /Type /XObject /Subtype /Image /Width 4 /Height 4 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length %d >>\nstream\n", len(jpegData)))
	buf.Write(jpegData)
	buf.WriteString("\nendstream\nendobj\n")

	// Obj 5: Content stream (draw image full-page)
	contentStr := "q 612 0 0 792 0 0 cm /Im0 Do Q"
	offsets = append(offsets, buf.Len())
	buf.WriteString(fmt.Sprintf("5 0 obj\n<< /Length %d >>\nstream\n%s\nendstream\nendobj\n", len(contentStr), contentStr))

	// Xref table
	xrefOffset := buf.Len()
	buf.WriteString("xref\n")
	buf.WriteString(fmt.Sprintf("0 %d\n", 6))
	buf.WriteString("0000000000 65535 f \n")
	for _, off := range offsets {
		buf.WriteString(fmt.Sprintf("%010d 00000 n \n", off))
	}

	// Trailer
	buf.WriteString("trailer\n")
	buf.WriteString("<< /Size 6 /Root 1 0 R >>\n")
	buf.WriteString("startxref\n")
	buf.WriteString(fmt.Sprintf("%d\n", xrefOffset))
	buf.WriteString("%%EOF\n")

	return os.WriteFile(filepath.Join(dir, "with-image.pdf"), buf.Bytes(), 0644)
}

// writeCatalogPDF writes a one-page PDF whose catalog has catalogExtra added,
// with extra objects numbered from 4.
func writeCatalogPDF(t *testing.T, catalogExtra string, extra ...string) string {
	t.Helper()
	objects := append([]string{
		"<< /Type /Catalog /Pages 2 0 R " + catalogExtra + " >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 /MediaBox [0 0 612 792] >>",
		"<< /Type /Page /Parent 2 0 R >>",
	}, extra...)
	return writeObjectsPDF(t, objects, "")
}

// writeObjectsPDF writes a PDF of objects numbered from 1, whose first object
// is the catalog, with trailerExtra added to the trailer.
func writeObjectsPDF(t *testing.T, objects []string, trailerExtra string) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, o := range objects {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R %s >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, trailerExtra, xref)
	path := filepath.Join(t.TempDir(), "book.pdf")
	require.NoError(t, os.WriteFile(path, []byte(b.String()), 0o644))
	return path
}

func TestParse_ReadingDirection(t *testing.T) {
	t.Parallel()

	rtl := models.ReadingDirectionRTL
	ltr := models.ReadingDirectionLTR
	tests := []struct {
		name    string
		catalog string
		extra   []string
		want    *string
	}{
		{name: "R2L runs right to left", catalog: "/ViewerPreferences << /Direction /R2L >>", want: &rtl},
		{name: "L2R runs left to right", catalog: "/ViewerPreferences << /Direction /L2R >>", want: &ltr},
		{name: "preferences held in their own object", catalog: "/ViewerPreferences 4 0 R", extra: []string{"<< /Direction /R2L >>"}, want: &rtl},
		{name: "a Direction written as a string", catalog: "/ViewerPreferences << /Direction (R2L) >>", want: &rtl},
		{name: "preferences with no Direction say nothing", catalog: "/ViewerPreferences << /HideToolbar true >>", want: nil},
		{name: "no preferences say nothing", catalog: "", want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			meta, err := Parse(writeCatalogPDF(t, tt.catalog, tt.extra...))
			require.NoError(t, err)
			assert.Equal(t, tt.want, meta.ReadingDirection)
		})
	}
}

// A title a layout or word processor left behind, the name of the document
// the PDF was exported from, isn't the book's, so the file's name is used.
func TestParse_TitleThatIsASourceDocumentName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		title string
		want  string
	}{
		{title: "TempFilePDF.indd", want: ""},
		{title: "Microsoft Word - Dune.docx", want: ""},
		{title: "chapter1.DOC", want: ""},
		{title: "Layout.qxd", want: ""},
		{title: "Manuscript.pages", want: ""},
		{title: "Dune", want: "Dune"},
		{title: "Mr. Smith Goes to Washington", want: "Mr. Smith Goes to Washington"},
		{title: "Node.js in Action", want: "Node.js in Action"},
		{title: "Vol. 2", want: "Vol. 2"},
		// Endings that are also words or web addresses, and an Office name
		// with no document after it, are kept.
		{title: "A Guide to fast.ai", want: "A Guide to fast.ai"},
		{title: "Building Character.ai", want: "Building Character.ai"},
		{title: "The Skeleton.Key", want: "The Skeleton.Key"},
		{title: "Last.fm", want: "Last.fm"},
		{title: "Microsoft Excel - A Beginner's Guide", want: "Microsoft Excel - A Beginner's Guide"},
	}
	dir := t.TempDir()
	for i, tt := range tests {
		t.Run(tt.title, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(dir, fmt.Sprintf("%d.pdf", i))
			require.NoError(t, writeRawPDF(path, 1, map[string]string{"Title": tt.title}))
			meta, err := Parse(path)
			require.NoError(t, err)
			assert.Equal(t, tt.want, meta.Title)
		})
	}
}

// A PDF that pdfcpu turns down in validation, over a part Parse never reads,
// still parses: here a shading in a page's resources has a malformed /BBox,
// which viewers ignore.
func TestParse_ValidationErrorOutsideWhatParseReads(t *testing.T) {
	t.Parallel()

	path := writeObjectsPDF(t, []string{
		"<< /Type /Catalog /Pages 2 0 R /Lang (en-US) /ViewerPreferences << /Direction /R2L >> >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 /MediaBox [0 0 612 792] >>",
		"<< /Type /Page /Parent 2 0 R /Resources << /Shading << /Sh1 4 0 R >> >> >>",
		"<< /ShadingType 2 /ColorSpace /DeviceGray /Coords [0 0 1 0] /Function << /FunctionType 2 /Domain [0 1] /C0 [0] /C1 [1] /N 1 >> /BBox [8 null -1.057 1 1.083] >>",
		// The title is UTF-16, as many PDFs write it.
		"<< /Title <FEFF00420069006700200042006F006F006B> /Author (Alpha & Beta) /Subject (Afghans) /Keywords (crochet, patterns) /CreationDate (D:20130705133450Z) >>",
	}, "/Info 5 0 R")
	requireFailsValidation(t, path)

	meta, err := Parse(path)
	require.NoError(t, err)

	assert.Equal(t, "Big Book", meta.Title)
	require.Len(t, meta.Authors, 2)
	assert.Equal(t, "Alpha", meta.Authors[0].Name)
	assert.Equal(t, "Beta", meta.Authors[1].Name)
	assert.Equal(t, "Afghans", meta.Description)
	assert.Equal(t, []string{"crochet", "patterns"}, meta.Tags)
	require.NotNil(t, meta.ReleaseDate)
	assert.Equal(t, time.Date(2013, 7, 5, 13, 34, 50, 0, time.UTC), meta.ReleaseDate.UTC())
	require.NotNil(t, meta.PageCount)
	assert.Equal(t, 1, *meta.PageCount)
	require.NotNil(t, meta.Language)
	assert.Equal(t, "en-US", *meta.Language)
	rtl := models.ReadingDirectionRTL
	assert.Equal(t, &rtl, meta.ReadingDirection)
	assert.NotEmpty(t, meta.CoverData, "the cover is rendered from page 1")
}

// A PDF that fails validation gets the number of pages its page tree holds,
// not the /Count it declares, which validation would otherwise have corrected.
// Objects 3 and 5 are pages; object 3's shading fails validation.
func TestParse_ValidationErrorCountsPages(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		catalog string
		pages   string
		want    int
	}{
		{name: "a wrong /Count", pages: "<< /Type /Pages /Kids [3 0 R 5 0 R] /Count 500 >>", want: 2},
		{name: "no /Count", pages: "<< /Type /Pages /Kids [3 0 R 5 0 R] >>", want: 2},
		{name: "a nonpositive /Count", pages: "<< /Type /Pages /Kids [3 0 R 5 0 R] /Count -1 >>", want: 2},
		{name: "a page listed twice", pages: "<< /Type /Pages /Kids [3 0 R 5 0 R 5 0 R] /Count 3 >>", want: 3},
		{name: "a nested branch", pages: "<< /Type /Pages /Kids [3 0 R 6 0 R] /Count 2 >>", want: 2},
		{
			name:    "a page tree written in the catalog",
			catalog: "<< /Type /Catalog /Pages << /Type /Pages /Kids [3 0 R 5 0 R] /Count 2 >> >>",
			pages:   "<< >>",
			want:    2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			catalog := tt.catalog
			if catalog == "" {
				catalog = "<< /Type /Catalog /Pages 2 0 R >>"
			}
			path := writeObjectsPDF(t, []string{
				catalog,
				tt.pages,
				"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Shading << /Sh1 4 0 R >> >> >>",
				"<< /ShadingType 2 /ColorSpace /DeviceGray /Coords [0 0 1 0] /Function << /FunctionType 2 /Domain [0 1] /C0 [0] /C1 [1] /N 1 >> /BBox [8 null -1.057 1 1.083] >>",
				"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>",
				"<< /Type /Pages /Parent 2 0 R /Kids [5 0 R] /Count 1 >>",
			}, "")
			requireFailsValidation(t, path)

			meta, err := Parse(path)
			require.NoError(t, err)
			require.NotNil(t, meta.PageCount)
			assert.Equal(t, tt.want, *meta.PageCount)
		})
	}
}

// A PDF that fails validation and whose page tree can't be walked, or holds
// no pages, is still turned down.
func TestParse_ValidationErrorInPageTree(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		catalog string
		pages   string
	}{
		{name: "a tree that holds itself", pages: "<< /Type /Pages /Kids [2 0 R 3 0 R] /Count 1 /MediaBox [0 0 612 792] >>"},
		{name: "a missing tree", catalog: "<< /Type /Catalog /Pages 9 0 R >>", pages: "<< >>"},
		{name: "a page written into the tree", pages: "<< /Type /Pages /Kids [<< /Type /Page >> 3 0 R] /Count 2 /MediaBox [0 0 612 792] >>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			catalog := tt.catalog
			if catalog == "" {
				catalog = "<< /Type /Catalog /Pages 2 0 R >>"
			}
			path := writeObjectsPDF(t, []string{
				catalog,
				tt.pages,
				"<< /Type /Page /Parent 2 0 R >>",
			}, "")
			requireFailsValidation(t, path)

			_, err := Parse(path)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "failed to count pages")
		})
	}
}

// requireFailsValidation fails the test unless pdfcpu turns path down in
// validation, so a test of the fallback keeps testing it if a later pdfcpu
// accepts the defect.
func requireFailsValidation(t *testing.T, path string) {
	t.Helper()
	EnsurePdfcpuInit()
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	ctx, err := api.ReadContext(context.Background(), f, conf)
	require.NoError(t, err)
	require.Error(t, validateContext(ctx), "pdfcpu accepts the file, so this test no longer covers the fallback")
}
