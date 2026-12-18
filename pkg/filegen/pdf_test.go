package filegen

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/pdf"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeTestPDF writes a minimal valid single-page PDF to outPath with the given
// info dict entries. infoEntries maps info dict key names (e.g., "Title", "Author")
// to string values. Pass nil or empty map for no info dict entries.
func writeTestPDF(t *testing.T, outPath string, infoEntries map[string]string) {
	t.Helper()
	writeTestPDFWithPages(t, outPath, 1, infoEntries)
}

// writeTestPDFWithPages writes a minimal valid PDF with pageCount pages to outPath
// with the given info dict entries.
func writeTestPDFWithPages(t *testing.T, outPath string, pageCount int, infoEntries map[string]string) {
	t.Helper()
	writeTestPDFWithContent(t, outPath, pageCount, infoEntries, 0)
}

// writeTestPDFWithContent writes a PDF like writeTestPDFWithPages whose
// pages each have a content stream of contentBytes bytes, so the file is
// mostly page content, as real PDFs are.
func writeTestPDFWithContent(t *testing.T, outPath string, pageCount int, infoEntries map[string]string, contentBytes int) {
	t.Helper()
	require.Positive(t, pageCount, "pageCount must be > 0")

	var b strings.Builder
	var offsets []int
	objNum := 1

	b.WriteString("%PDF-1.4\n")

	// Obj 1: Catalog
	catalogObj := objNum
	objNum++
	// Obj 2: Pages
	pagesObj := objNum
	objNum++
	// Obj 3..: Pages
	pageObjNums := make([]int, pageCount)
	for i := 0; i < pageCount; i++ {
		pageObjNums[i] = objNum
		objNum++
	}

	// Write Catalog
	offsets = append(offsets, b.Len())
	b.WriteString(fmt.Sprintf("%d 0 obj\n<< /Type /Catalog /Pages %d 0 R >>\nendobj\n", catalogObj, pagesObj))

	// Write Pages
	offsets = append(offsets, b.Len())
	kidsParts := make([]string, pageCount)
	for i := 0; i < pageCount; i++ {
		kidsParts[i] = fmt.Sprintf("%d 0 R", pageObjNums[i])
	}
	b.WriteString(fmt.Sprintf("%d 0 obj\n<< /Type /Pages /Kids [%s] /Count %d /MediaBox [0 0 612 792] >>\nendobj\n",
		pagesObj, strings.Join(kidsParts, " "), pageCount))

	// Write each Page
	for i := 0; i < pageCount; i++ {
		offsets = append(offsets, b.Len())
		contents := ""
		if contentBytes > 0 {
			contents = fmt.Sprintf(" /Contents %d 0 R", objNum+i)
		}
		b.WriteString(fmt.Sprintf("%d 0 obj\n<< /Type /Page /Parent %d 0 R%s >>\nendobj\n",
			pageObjNums[i], pagesObj, contents))
	}

	// Each page's content stream: a comment, which draws nothing.
	if contentBytes > 0 {
		content := "%" + strings.Repeat("x", contentBytes-1)
		for i := 0; i < pageCount; i++ {
			offsets = append(offsets, b.Len())
			b.WriteString(fmt.Sprintf("%d 0 obj\n<< /Length %d >>\nstream\n%s\nendstream\nendobj\n",
				objNum, len(content), content))
			objNum++
		}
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
			// Keys in a PDF name object can't contain whitespace, delimiters,
			// or PDF-special characters. Tests pass simple ASCII keys, so
			// rather than implementing full name-escaping we fail loudly if
			// someone introduces a problematic key.
			if strings.ContainsAny(k, " \t\n\r()<>[]{}/\\%#") {
				require.FailNowf(t, "invalid info dict key", "key %q contains PDF-special characters", k)
			}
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

	err := os.WriteFile(outPath, []byte(b.String()), 0644)
	require.NoError(t, err, "writeTestPDFWithPages: failed to write %s", outPath)
}

func TestPDFGenerator_SupportedType(t *testing.T) {
	t.Parallel()
	gen := &PDFGenerator{}
	assert.Equal(t, models.FileTypePDF, gen.SupportedType())
}

func TestPDFGenerator_Generate(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "source.pdf")
	writeTestPDF(t, srcPath, map[string]string{
		"Title":  "Original Title",
		"Author": "Original Author",
	})

	destPath := filepath.Join(tmpDir, "dest.pdf")

	book := &models.Book{
		Title: "Updated Title",
		Authors: []*models.Author{
			{SortOrder: 0, Person: &models.Person{Name: "New Author"}},
		},
	}
	file := &models.File{FileType: models.FileTypePDF}

	gen := &PDFGenerator{}
	err := gen.Generate(context.Background(), srcPath, destPath, book, file)
	require.NoError(t, err)

	// Destination file must exist.
	_, err = os.Stat(destPath)
	require.NoError(t, err)

	// Re-parse the destination to verify the title was updated.
	meta, err := pdf.Parse(destPath)
	require.NoError(t, err)
	assert.Equal(t, "Updated Title", meta.Title)
	require.Len(t, meta.Authors, 1)
	assert.Equal(t, "New Author", meta.Authors[0].Name)
}

func TestPDFGenerator_Generate_PrefersFileName(t *testing.T) {
	t.Parallel()

	t.Run("uses file.Name when set", func(t *testing.T) {
		t.Parallel()

		tmpDir := t.TempDir()
		srcPath := filepath.Join(tmpDir, "source.pdf")
		writeTestPDF(t, srcPath, map[string]string{"Title": "Original Title"})

		destPath := filepath.Join(tmpDir, "dest.pdf")

		customName := "Custom Name"
		book := &models.Book{Title: "Book Title"}
		file := &models.File{
			FileType: models.FileTypePDF,
			Name:     &customName,
		}

		gen := &PDFGenerator{}
		err := gen.Generate(context.Background(), srcPath, destPath, book, file)
		require.NoError(t, err)

		meta, err := pdf.Parse(destPath)
		require.NoError(t, err)
		assert.Equal(t, "Custom Name", meta.Title)
	})

	t.Run("falls back to book.Title when file.Name is empty string", func(t *testing.T) {
		t.Parallel()

		tmpDir := t.TempDir()
		srcPath := filepath.Join(tmpDir, "source.pdf")
		writeTestPDF(t, srcPath, map[string]string{"Title": "Original Title"})

		destPath := filepath.Join(tmpDir, "dest.pdf")

		emptyName := ""
		book := &models.Book{Title: "Book Title"}
		file := &models.File{
			FileType: models.FileTypePDF,
			Name:     &emptyName,
		}

		gen := &PDFGenerator{}
		err := gen.Generate(context.Background(), srcPath, destPath, book, file)
		require.NoError(t, err)

		meta, err := pdf.Parse(destPath)
		require.NoError(t, err)
		assert.Equal(t, "Book Title", meta.Title)
	})
}

func TestPDFGenerator_Generate_MultipleAuthors(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "source.pdf")
	writeTestPDF(t, srcPath, map[string]string{
		"Title":  "Test Book",
		"Author": "Old Author",
	})

	destPath := filepath.Join(tmpDir, "dest.pdf")

	book := &models.Book{
		Title: "Test Book",
		Authors: []*models.Author{
			{SortOrder: 1, Person: &models.Person{Name: "Second Author"}},
			{SortOrder: 0, Person: &models.Person{Name: "First Author"}},
		},
	}
	file := &models.File{FileType: models.FileTypePDF}

	gen := &PDFGenerator{}
	err := gen.Generate(context.Background(), srcPath, destPath, book, file)
	require.NoError(t, err)

	meta, err := pdf.Parse(destPath)
	require.NoError(t, err)
	// Authors should be joined in sort order.
	assert.Equal(t, "First Author, Second Author", meta.Authors[0].Name+", "+meta.Authors[1].Name)
}

func TestPDFGenerator_Generate_Description(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "source.pdf")
	writeTestPDF(t, srcPath, map[string]string{
		"Title": "My Book",
	})

	destPath := filepath.Join(tmpDir, "dest.pdf")

	desc := "A fascinating description."
	book := &models.Book{
		Title:       "My Book",
		Description: &desc,
	}
	file := &models.File{FileType: models.FileTypePDF}

	gen := &PDFGenerator{}
	err := gen.Generate(context.Background(), srcPath, destPath, book, file)
	require.NoError(t, err)

	meta, err := pdf.Parse(destPath)
	require.NoError(t, err)
	assert.Equal(t, "A fascinating description.", meta.Description)
}

func TestPDFGenerator_Generate_Tags(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "source.pdf")
	writeTestPDF(t, srcPath, map[string]string{
		"Title": "My Book",
	})

	destPath := filepath.Join(tmpDir, "dest.pdf")

	book := &models.Book{
		Title: "My Book",
		BookTags: []*models.BookTag{
			{Tag: &models.Tag{Name: "fiction"}},
			{Tag: &models.Tag{Name: "sci-fi"}},
		},
	}
	file := &models.File{FileType: models.FileTypePDF}

	gen := &PDFGenerator{}
	err := gen.Generate(context.Background(), srcPath, destPath, book, file)
	require.NoError(t, err)

	meta, err := pdf.Parse(destPath)
	require.NoError(t, err)
	require.Len(t, meta.Tags, 2)
	assert.Equal(t, "fiction", meta.Tags[0])
	assert.Equal(t, "sci-fi", meta.Tags[1])
}

func TestPDFGenerator_Generate_TagsReplaceSourceKeywords(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "source.pdf")
	writeTestPDF(t, srcPath, map[string]string{
		"Title":    "My Book",
		"Keywords": "stale, outdated",
	})

	destPath := filepath.Join(tmpDir, "dest.pdf")

	book := &models.Book{
		Title: "My Book",
		BookTags: []*models.BookTag{
			{Tag: &models.Tag{Name: "fiction"}},
			{Tag: &models.Tag{Name: "sci-fi"}},
		},
	}
	file := &models.File{FileType: models.FileTypePDF}

	gen := &PDFGenerator{}
	err := gen.Generate(context.Background(), srcPath, destPath, book, file)
	require.NoError(t, err)

	meta, err := pdf.Parse(destPath)
	require.NoError(t, err)
	assert.Equal(t, []string{"fiction", "sci-fi"}, meta.Tags)
}

func TestPDFGenerator_Generate_ReleaseDate(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "source.pdf")
	writeTestPDF(t, srcPath, map[string]string{
		"Title": "My Book",
	})

	destPath := filepath.Join(tmpDir, "dest.pdf")

	releaseDate := time.Date(2023, 6, 15, 0, 0, 0, 0, time.UTC)
	book := &models.Book{
		Title: "My Book",
	}
	file := &models.File{
		FileType:    models.FileTypePDF,
		ReleaseDate: &releaseDate,
	}

	gen := &PDFGenerator{}
	err := gen.Generate(context.Background(), srcPath, destPath, book, file)
	require.NoError(t, err)

	// CreationDate is when the file was made, so the release date is
	// deliberately not written. Generation must still succeed.
	_, err = os.Stat(destPath)
	require.NoError(t, err)
	assert.NotContains(t, gen.buildProperties(book, file), "CreationDate")
}

// A cleared release date takes the CreationDate a scan reads it from, and a
// cleared language the Info copy of it, which only one Shisho wrote holds.
func TestPDFGenerator_ClearedReleaseDateAndLanguage(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "source.pdf")
	writeTestPDF(t, srcPath, map[string]string{
		"Title":        "My Book",
		"CreationDate": "D:20010203000000Z",
		"Language":     "fr",
	})
	read := func(t *testing.T, file *models.File) *model.XRefTable {
		t.Helper()
		destPath := filepath.Join(t.TempDir(), "dest.pdf")
		file.FileType = models.FileTypePDF
		require.NoError(t, (&PDFGenerator{}).Generate(context.Background(), srcPath, destPath, &models.Book{Title: "My Book"}, file))
		f, err := os.Open(destPath)
		require.NoError(t, err)
		defer f.Close()
		conf := model.NewDefaultConfiguration()
		conf.ValidationMode = model.ValidationRelaxed
		pdfCtx, err := api.ReadAndValidate(context.Background(), f, conf)
		require.NoError(t, err)
		return pdfCtx.XRefTable
	}

	kept := read(t, &models.File{})
	assert.NotEmpty(t, kept.CreationDate, "one Shisho never read stays")
	info, err := kept.DereferenceDict(*kept.Info)
	require.NoError(t, err)
	assert.Contains(t, info, "Language")

	manual := models.DataSourceManual
	cleared := read(t, &models.File{ReleaseDateSource: &manual, LanguageSource: &manual})
	assert.Empty(t, cleared.CreationDate)
	info, err = cleared.DereferenceDict(*cleared.Info)
	require.NoError(t, err)
	assert.NotContains(t, info, "Language")
}

func TestPDFGenerator_Generate_SourceUnmodified(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "source.pdf")
	writeTestPDF(t, srcPath, map[string]string{
		"Title":  "Original Title",
		"Author": "Original Author",
	})

	// Record source file content before generation.
	srcContentBefore, err := os.ReadFile(srcPath)
	require.NoError(t, err)

	destPath := filepath.Join(tmpDir, "dest.pdf")

	book := &models.Book{
		Title: "New Title",
	}
	file := &models.File{FileType: models.FileTypePDF}

	gen := &PDFGenerator{}
	err = gen.Generate(context.Background(), srcPath, destPath, book, file)
	require.NoError(t, err)

	// Source must not be modified.
	srcContentAfter, err := os.ReadFile(srcPath)
	require.NoError(t, err)
	assert.Equal(t, srcContentBefore, srcContentAfter, "source file must not be modified")
}

func TestPDFGenerator_PreservesCreator(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "source.pdf")
	writeTestPDF(t, srcPath, map[string]string{
		"Title":   "Original Title",
		"Creator": "My PDF Creator App",
	})

	destPath := filepath.Join(tmpDir, "dest.pdf")

	book := &models.Book{
		Title: "New Title",
	}
	file := &models.File{FileType: models.FileTypePDF}

	gen := &PDFGenerator{}
	err := gen.Generate(context.Background(), srcPath, destPath, book, file)
	require.NoError(t, err)

	// Read the destination info dict directly via pdfcpu to check Creator is preserved.
	f, err := os.Open(destPath)
	require.NoError(t, err)
	defer f.Close()

	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	pdfCtx, err := api.ReadAndValidate(context.Background(), f, conf)
	require.NoError(t, err)

	xrt := pdfCtx.XRefTable
	assert.Equal(t, "My PDF Creator App", xrt.Creator, "Creator must be preserved from original")

	// Title must be updated.
	assert.Equal(t, "New Title", xrt.Title)
}

func TestPDFGenerator_Generate_Chapters(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "source.pdf")
	writeTestPDFWithPages(t, srcPath, 5, map[string]string{"Title": "Test Book"})

	destPath := filepath.Join(tmpDir, "dest.pdf")

	startPage0 := 0
	startPage2 := 2
	startPage4 := 4
	book := &models.Book{Title: "Test Book"}
	file := &models.File{
		FileType: models.FileTypePDF,
		Chapters: []*models.Chapter{
			{Title: "Introduction", SortOrder: 0, StartPage: &startPage0},
			{Title: "Main Content", SortOrder: 1, StartPage: &startPage2},
			{Title: "Conclusion", SortOrder: 2, StartPage: &startPage4},
		},
	}

	gen := &PDFGenerator{}
	err := gen.Generate(context.Background(), srcPath, destPath, book, file)
	require.NoError(t, err)

	// Extract outline from dest and verify the bookmarks match file.Chapters.
	entries, err := pdf.ExtractOutline(destPath)
	require.NoError(t, err)
	require.Len(t, entries, 3)
	assert.Equal(t, "Introduction", entries[0].Title)
	assert.Equal(t, 0, entries[0].StartPage)
	assert.Equal(t, "Main Content", entries[1].Title)
	assert.Equal(t, 2, entries[1].StartPage)
	assert.Equal(t, "Conclusion", entries[2].Title)
	assert.Equal(t, 4, entries[2].StartPage)
}

func TestPDFGenerator_Generate_Chapters_OutOfOrder(t *testing.T) {
	t.Parallel()

	// The converter sorts by StartPage, so bookmarks round-trip in page
	// order whatever order SortOrder gives them.
	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "source.pdf")
	writeTestPDFWithPages(t, srcPath, 10, nil)

	destPath := filepath.Join(tmpDir, "dest.pdf")

	startPage5 := 5
	startPage0 := 0
	startPage2 := 2
	book := &models.Book{Title: "Test"}
	file := &models.File{
		FileType: models.FileTypePDF,
		Chapters: []*models.Chapter{
			// Provided in SortOrder that disagrees with page order.
			{Title: "at page 5", SortOrder: 0, StartPage: &startPage5},
			{Title: "at page 0", SortOrder: 1, StartPage: &startPage0},
			{Title: "at page 2", SortOrder: 2, StartPage: &startPage2},
		},
	}

	err := (&PDFGenerator{}).Generate(context.Background(), srcPath, destPath, book, file)
	require.NoError(t, err, "Generate must not fail when SortOrder disagrees with StartPage")

	entries, err := pdf.ExtractOutline(destPath)
	require.NoError(t, err)
	require.Len(t, entries, 3)
	assert.Equal(t, "at page 0", entries[0].Title)
	assert.Equal(t, 0, entries[0].StartPage)
	assert.Equal(t, "at page 2", entries[1].Title)
	assert.Equal(t, 2, entries[1].StartPage)
	assert.Equal(t, "at page 5", entries[2].Title)
	assert.Equal(t, 5, entries[2].StartPage)
}

func TestPDFGenerator_Generate_Chapters_EmptyAndDuplicateTitles(t *testing.T) {
	t.Parallel()

	// Empty-title and duplicate-title bookmarks round-trip without errors,
	// and all three appear in the output.
	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "source.pdf")
	writeTestPDFWithPages(t, srcPath, 5, nil)

	destPath := filepath.Join(tmpDir, "dest.pdf")

	startPage0 := 0
	startPage1 := 1
	startPage3 := 3
	book := &models.Book{Title: "Test"}
	file := &models.File{
		FileType: models.FileTypePDF,
		Chapters: []*models.Chapter{
			{Title: "", SortOrder: 0, StartPage: &startPage0},
			{Title: "Chapter", SortOrder: 1, StartPage: &startPage1},
			{Title: "Chapter", SortOrder: 2, StartPage: &startPage3},
		},
	}

	err := (&PDFGenerator{}).Generate(context.Background(), srcPath, destPath, book, file)
	require.NoError(t, err)

	entries, err := pdf.ExtractOutline(destPath)
	require.NoError(t, err)
	require.Len(t, entries, 3, "all three bookmarks must be written")
	// The three target pages appear in order.
	assert.Equal(t, 0, entries[0].StartPage)
	assert.Equal(t, 1, entries[1].StartPage)
	assert.Equal(t, 3, entries[2].StartPage)
}

func TestPDFGenerator_Generate_Chapters_Nested(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "source.pdf")
	writeTestPDFWithPages(t, srcPath, 6, nil)

	destPath := filepath.Join(tmpDir, "dest.pdf")

	startPage0 := 0
	startPage1 := 1
	startPage3 := 3
	startPage4 := 4
	book := &models.Book{Title: "Test"}
	file := &models.File{
		FileType: models.FileTypePDF,
		Chapters: []*models.Chapter{
			{
				Title:     "Part 1",
				SortOrder: 0,
				StartPage: &startPage0,
				Children: []*models.Chapter{
					{Title: "Part 1.1", SortOrder: 0, StartPage: &startPage1},
				},
			},
			{
				Title:     "Part 2",
				SortOrder: 1,
				StartPage: &startPage3,
				Children: []*models.Chapter{
					{Title: "Part 2.1", SortOrder: 0, StartPage: &startPage4},
				},
			},
		},
	}

	err := (&PDFGenerator{}).Generate(context.Background(), srcPath, destPath, book, file)
	require.NoError(t, err)

	// ExtractOutline flattens nested bookmarks — we expect all four to show up.
	entries, err := pdf.ExtractOutline(destPath)
	require.NoError(t, err)
	require.Len(t, entries, 4)
	assert.Equal(t, "Part 1", entries[0].Title)
	assert.Equal(t, 0, entries[0].StartPage)
	assert.Equal(t, "Part 1.1", entries[1].Title)
	assert.Equal(t, 1, entries[1].StartPage)
	assert.Equal(t, "Part 2", entries[2].Title)
	assert.Equal(t, 3, entries[2].StartPage)
	assert.Equal(t, "Part 2.1", entries[3].Title)
	assert.Equal(t, 4, entries[3].StartPage)
}

func TestPDFGenerator_Generate_Chapters_FiltersInvalid(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "source.pdf")
	writeTestPDFWithPages(t, srcPath, 3, nil)

	destPath := filepath.Join(tmpDir, "dest.pdf")

	startPage0 := 0
	startPageOOB := 99 // beyond PageCount
	pageCount := 3
	book := &models.Book{Title: "Test"}
	file := &models.File{
		FileType:  models.FileTypePDF,
		PageCount: &pageCount,
		Chapters: []*models.Chapter{
			{Title: "Valid", SortOrder: 0, StartPage: &startPage0},
			{Title: "Missing Page", SortOrder: 1, StartPage: nil},
			{Title: "Out of Range", SortOrder: 2, StartPage: &startPageOOB},
		},
	}

	err := (&PDFGenerator{}).Generate(context.Background(), srcPath, destPath, book, file)
	require.NoError(t, err)

	entries, err := pdf.ExtractOutline(destPath)
	require.NoError(t, err)
	require.Len(t, entries, 1, "only the valid chapter should be written")
	assert.Equal(t, "Valid", entries[0].Title)
}

func TestPDFGenerator_Generate_NoChapters_LeavesSourceBookmarks(t *testing.T) {
	t.Parallel()

	// An empty Chapters slice should skip the bookmark write entirely (no-op)
	// rather than clearing bookmarks. This covers the case where a caller
	// passes a file model without chapter relations loaded.
	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "source.pdf")
	writeTestPDFWithPages(t, srcPath, 2, nil)

	destPath := filepath.Join(tmpDir, "dest.pdf")

	book := &models.Book{Title: "Test"}
	file := &models.File{FileType: models.FileTypePDF, Chapters: nil}

	err := (&PDFGenerator{}).Generate(context.Background(), srcPath, destPath, book, file)
	require.NoError(t, err)

	// Source PDF had no bookmarks, dest should also have none.
	entries, err := pdf.ExtractOutline(destPath)
	require.NoError(t, err)
	assert.Empty(t, entries)
}

func TestPDFGenerator_Generate_Chapters_SourceUnmodified(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "source.pdf")
	writeTestPDFWithPages(t, srcPath, 3, nil)

	srcBefore, err := os.ReadFile(srcPath)
	require.NoError(t, err)

	destPath := filepath.Join(tmpDir, "dest.pdf")

	startPage0 := 0
	book := &models.Book{Title: "Test"}
	file := &models.File{
		FileType: models.FileTypePDF,
		Chapters: []*models.Chapter{
			{Title: "Chapter 1", SortOrder: 0, StartPage: &startPage0},
		},
	}

	err = (&PDFGenerator{}).Generate(context.Background(), srcPath, destPath, book, file)
	require.NoError(t, err)

	srcAfter, err := os.ReadFile(srcPath)
	require.NoError(t, err)
	assert.Equal(t, srcBefore, srcAfter, "source file must not be modified when writing chapters")
}

func TestConvertModelChaptersToPDFBookmarks(t *testing.T) {
	t.Parallel()

	startPage0 := 0
	startPage2 := 2
	startPage5 := 5
	startPageNeg := -1

	t.Run("empty input returns nil", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, convertModelChaptersToPDFBookmarks(nil, 10, noParentPage))
		assert.Nil(t, convertModelChaptersToPDFBookmarks([]*models.Chapter{}, 10, noParentPage))
	})

	t.Run("converts 0-indexed to 1-indexed pages", func(t *testing.T) {
		t.Parallel()
		result := convertModelChaptersToPDFBookmarks([]*models.Chapter{
			{Title: "A", SortOrder: 0, StartPage: &startPage0},
			{Title: "B", SortOrder: 1, StartPage: &startPage2},
		}, 10, noParentPage)
		require.Len(t, result, 2)
		assert.Equal(t, "A", result[0].Title)
		assert.Equal(t, 1, result[0].PageFrom)
		assert.Equal(t, "B", result[1].Title)
		assert.Equal(t, 3, result[1].PageFrom)
	})

	t.Run("drops chapters with nil StartPage", func(t *testing.T) {
		t.Parallel()
		result := convertModelChaptersToPDFBookmarks([]*models.Chapter{
			{Title: "A", SortOrder: 0, StartPage: &startPage0},
			{Title: "B", SortOrder: 1, StartPage: nil},
		}, 10, noParentPage)
		require.Len(t, result, 1)
		assert.Equal(t, "A", result[0].Title)
	})

	t.Run("drops chapters with negative StartPage", func(t *testing.T) {
		t.Parallel()
		result := convertModelChaptersToPDFBookmarks([]*models.Chapter{
			{Title: "Bad", SortOrder: 0, StartPage: &startPageNeg},
			{Title: "Good", SortOrder: 1, StartPage: &startPage0},
		}, 10, noParentPage)
		require.Len(t, result, 1)
		assert.Equal(t, "Good", result[0].Title)
	})

	t.Run("drops chapters beyond pageCount", func(t *testing.T) {
		t.Parallel()
		result := convertModelChaptersToPDFBookmarks([]*models.Chapter{
			{Title: "In range", SortOrder: 0, StartPage: &startPage2},
			{Title: "Out of range", SortOrder: 1, StartPage: &startPage5},
		}, 3, noParentPage)
		require.Len(t, result, 1)
		assert.Equal(t, "In range", result[0].Title)
	})

	t.Run("boundary StartPage == pageCount is dropped", func(t *testing.T) {
		t.Parallel()
		startPage3 := 3
		result := convertModelChaptersToPDFBookmarks([]*models.Chapter{
			{Title: "Just in", SortOrder: 0, StartPage: &startPage2},
			{Title: "Boundary", SortOrder: 1, StartPage: &startPage3}, // pageCount is 3 → page index 3 is out
		}, 3, noParentPage)
		require.Len(t, result, 1)
		assert.Equal(t, "Just in", result[0].Title)
	})

	t.Run("no pages drops every chapter", func(t *testing.T) {
		t.Parallel()
		result := convertModelChaptersToPDFBookmarks([]*models.Chapter{
			{Title: "A", SortOrder: 0, StartPage: &startPage0},
		}, 0, noParentPage)
		assert.Empty(t, result)
	})

	t.Run("preserves nested chapters", func(t *testing.T) {
		t.Parallel()
		result := convertModelChaptersToPDFBookmarks([]*models.Chapter{
			{
				Title:     "Parent",
				SortOrder: 0,
				StartPage: &startPage0,
				Children: []*models.Chapter{
					{Title: "Child", SortOrder: 0, StartPage: &startPage2},
				},
			},
		}, 10, noParentPage)
		require.Len(t, result, 1)
		assert.Equal(t, "Parent", result[0].Title)
		require.Len(t, result[0].Kids, 1)
		assert.Equal(t, "Child", result[0].Kids[0].Title)
		assert.Equal(t, 3, result[0].Kids[0].PageFrom)
	})

	t.Run("sorts siblings by StartPage even when SortOrder disagrees", func(t *testing.T) {
		t.Parallel()
		// SortOrder says First, Second, Third but pages are 5, 0, 2, and
		// the outline reads in page order.
		result := convertModelChaptersToPDFBookmarks([]*models.Chapter{
			{Title: "page 5", SortOrder: 0, StartPage: &startPage5},
			{Title: "page 0", SortOrder: 1, StartPage: &startPage0},
			{Title: "page 2", SortOrder: 2, StartPage: &startPage2},
		}, 10, noParentPage)
		require.Len(t, result, 3)
		assert.Equal(t, "page 0", result[0].Title)
		assert.Equal(t, 1, result[0].PageFrom)
		assert.Equal(t, "page 2", result[1].Title)
		assert.Equal(t, 3, result[1].PageFrom)
		assert.Equal(t, "page 5", result[2].Title)
		assert.Equal(t, 6, result[2].PageFrom)
	})

	t.Run("breaks StartPage ties by SortOrder", func(t *testing.T) {
		t.Parallel()
		result := convertModelChaptersToPDFBookmarks([]*models.Chapter{
			{Title: "B", SortOrder: 1, StartPage: &startPage2},
			{Title: "A", SortOrder: 0, StartPage: &startPage2},
		}, 10, noParentPage)
		require.Len(t, result, 2)
		assert.Equal(t, "A", result[0].Title)
		assert.Equal(t, "B", result[1].Title)
	})

	t.Run("drops children whose StartPage is before their parent", func(t *testing.T) {
		t.Parallel()
		// A nested bookmark whose PageFrom is less than the parent's would
		// break page order, so such children are dropped.
		result := convertModelChaptersToPDFBookmarks([]*models.Chapter{
			{
				Title:     "Parent",
				SortOrder: 0,
				StartPage: &startPage2,
				Children: []*models.Chapter{
					{Title: "Bad child (before parent)", SortOrder: 0, StartPage: &startPage0},
					{Title: "Good child", SortOrder: 1, StartPage: &startPage5},
				},
			},
		}, 10, noParentPage)
		require.Len(t, result, 1)
		require.Len(t, result[0].Kids, 1)
		assert.Equal(t, "Good child", result[0].Kids[0].Title)
	})

	t.Run("dropping a parent with invalid StartPage drops its entire subtree", func(t *testing.T) {
		t.Parallel()
		// When a parent's StartPage is nil we drop the parent — and we do NOT
		// re-parent its grandchildren to the root. This pins the documented
		// subtree-drop behavior and prevents accidental reparenting in a
		// future refactor.
		result := convertModelChaptersToPDFBookmarks([]*models.Chapter{
			{Title: "Good sibling", SortOrder: 0, StartPage: &startPage0},
			{
				Title:     "Invalid parent (nil page)",
				SortOrder: 1,
				StartPage: nil,
				Children: []*models.Chapter{
					{Title: "Orphaned child", SortOrder: 0, StartPage: &startPage2},
					{
						Title:     "Orphaned child with grandchild",
						SortOrder: 1,
						StartPage: &startPage2,
						Children: []*models.Chapter{
							{Title: "Orphaned grandchild", SortOrder: 0, StartPage: &startPage5},
						},
					},
				},
			},
			{Title: "Another good sibling", SortOrder: 2, StartPage: &startPage5},
		}, 10, noParentPage)

		require.Len(t, result, 2, "only the two valid top-level siblings should survive")
		assert.Equal(t, "Good sibling", result[0].Title)
		assert.Equal(t, "Another good sibling", result[1].Title)
		// Neither orphan from the dropped subtree should appear anywhere in
		// the output, at any depth.
		for _, bm := range result {
			assert.NotContains(t, bm.Title, "Orphaned")
			for _, kid := range bm.Kids {
				assert.NotContains(t, kid.Title, "Orphaned")
			}
		}
	})
}

func TestPDFGenerator_Generate_CancelledContext(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, "source.pdf")
	writeTestPDF(t, srcPath, nil)

	destPath := filepath.Join(tmpDir, "dest.pdf")

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // cancel immediately

	book := &models.Book{Title: "Test"}
	file := &models.File{FileType: models.FileTypePDF}

	gen := &PDFGenerator{}
	err := gen.Generate(ctx, srcPath, destPath, book, file)
	require.Error(t, err)

	var genErr *GenerationError
	require.ErrorAs(t, err, &genErr)
	assert.Equal(t, models.FileTypePDF, genErr.FileType)
}

// A download carries the File's Reading Direction in the catalog's viewer
// preferences, where a scan of the download reads it back.
func TestPDFGenerator_Generate_ReadingDirection(t *testing.T) {
	t.Parallel()

	rtl := models.ReadingDirectionRTL
	ltr := models.ReadingDirectionLTR
	generate := func(t *testing.T, src string, direction *string) string {
		t.Helper()
		dest := filepath.Join(t.TempDir(), "dest.pdf")
		file := &models.File{FileType: models.FileTypePDF, ReadingDirection: direction}
		require.NoError(t, (&PDFGenerator{}).Generate(context.Background(), src, dest, &models.Book{Title: "Manga"}, file))
		return dest
	}
	parsed := func(t *testing.T, path string) *string {
		t.Helper()
		meta, err := pdf.Parse(path)
		require.NoError(t, err)
		return meta.ReadingDirection
	}
	src := filepath.Join(t.TempDir(), "source.pdf")
	writeTestPDF(t, src, nil)

	t.Run("right to left is written", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, &rtl, parsed(t, generate(t, src, &rtl)))
	})
	t.Run("left to right replaces right to left", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, &ltr, parsed(t, generate(t, generate(t, src, &rtl), &ltr)))
	})
	t.Run("left to right adds nothing to a PDF that says nothing", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, parsed(t, generate(t, src, &ltr)))
	})
	t.Run("other preferences are kept, even in their own object", func(t *testing.T) {
		t.Parallel()
		indirect := filepath.Join(t.TempDir(), "indirect.pdf")
		writeCatalogTestPDF(t, indirect, "/ViewerPreferences 4 0 R", "<< /Direction /R2L /HideToolbar true >>")
		dest := generate(t, indirect, &ltr)
		assert.Equal(t, &ltr, parsed(t, dest))
		data, err := os.ReadFile(dest)
		require.NoError(t, err)
		assert.Contains(t, string(data), "/HideToolbar true")
	})
	t.Run("a string Direction is replaced too", func(t *testing.T) {
		t.Parallel()
		str := filepath.Join(t.TempDir(), "string.pdf")
		writeCatalogTestPDF(t, str, "/ViewerPreferences << /Direction (R2L) >>")
		assert.Equal(t, &ltr, parsed(t, generate(t, str, &ltr)))
	})
	t.Run("preferences it can't read are left alone", func(t *testing.T) {
		t.Parallel()
		odd := filepath.Join(t.TempDir(), "odd.pdf")
		writeCatalogTestPDF(t, odd, "/ViewerPreferences 9 0 R")
		data, err := os.ReadFile(generate(t, odd, &rtl))
		require.NoError(t, err)
		assert.NotContains(t, string(data), "/R2L")
	})
	t.Run("no direction keeps the PDF's own", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, &rtl, parsed(t, generate(t, generate(t, src, &rtl), nil)))
	})
}

// writeCatalogTestPDF writes a one-page PDF whose catalog has catalogExtra
// added, with extra objects numbered from 4.
func writeCatalogTestPDF(t *testing.T, path, catalogExtra string, extra ...string) {
	t.Helper()
	objects := append([]string{
		"<< /Type /Catalog /Pages 2 0 R " + catalogExtra + " >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 /MediaBox [0 0 612 792] >>",
		"<< /Type /Page /Parent 2 0 R >>",
	}, extra...)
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
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	require.NoError(t, os.WriteFile(path, []byte(b.String()), 0o644))
}

// The page mode can sit in an object of its own.
func TestPDFGenerator_ClearedChaptersDropIndirectOutlinePageMode(t *testing.T) {
	t.Parallel()

	srcPath := filepath.Join(t.TempDir(), "source.pdf")
	writeCatalogTestPDF(t, srcPath, "/Outlines 4 0 R /PageMode 5 0 R", "<< /Type /Outlines /Count 0 >>", "/UseOutlines")
	manual := models.DataSourceManual
	destPath := filepath.Join(t.TempDir(), "dest.pdf")
	require.NoError(t, (&PDFGenerator{}).Generate(context.Background(), srcPath, destPath, &models.Book{Title: "Test Book"}, &models.File{
		FileType:      models.FileTypePDF,
		ChapterSource: &manual,
	}))

	f, err := os.Open(destPath)
	require.NoError(t, err)
	defer f.Close()
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	pdfCtx, err := api.ReadAndValidate(context.Background(), f, conf)
	require.NoError(t, err)
	catalog, err := pdfCtx.Catalog()
	require.NoError(t, err)
	assert.NotContains(t, catalog, "Outlines")
	assert.NotContains(t, catalog, "PageMode")
}

// A PDF whose chapters were all deleted has no outline, so it no longer
// opens on the outline panel.
func TestPDFGenerator_ClearedChaptersDropOutlinePageMode(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	plainPath := filepath.Join(tmpDir, "plain.pdf")
	writeTestPDFWithPages(t, plainPath, 2, map[string]string{"Title": "Test Book"})
	start := 0
	outlinedPath := filepath.Join(tmpDir, "outlined.pdf")
	require.NoError(t, (&PDFGenerator{}).Generate(context.Background(), plainPath, outlinedPath, &models.Book{Title: "Test Book"}, &models.File{
		FileType: models.FileTypePDF,
		Chapters: []*models.Chapter{{Title: "One", StartPage: &start}},
	}))
	srcPath := filepath.Join(tmpDir, "source.pdf")
	require.NoError(t, api.SetPageModeFile(context.Background(), outlinedPath, srcPath, model.PageModeUseOutlines, nil))

	manual := models.DataSourceManual
	destPath := filepath.Join(tmpDir, "dest.pdf")
	require.NoError(t, (&PDFGenerator{}).Generate(context.Background(), srcPath, destPath, &models.Book{Title: "Test Book"}, &models.File{
		FileType:      models.FileTypePDF,
		ChapterSource: &manual,
	}))

	f, err := os.Open(destPath)
	require.NoError(t, err)
	defer f.Close()
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	pdfCtx, err := api.ReadAndValidate(context.Background(), f, conf)
	require.NoError(t, err)
	catalog, err := pdfCtx.Catalog()
	require.NoError(t, err)
	assert.NotContains(t, catalog, "Outlines")
	assert.NotContains(t, catalog, "PageMode")
}
