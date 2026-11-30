package testgen

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/shishobooks/shisho/pkg/pdf"
)

// PDFOptions configures the generated PDF file.
type PDFOptions struct {
	PageCount int // defaults to 3
	// WidePages are 0-indexed pages twice as wide as the rest, as a
	// scanned two-page spread is.
	WidePages []int
	// UserPassword, when set, encrypts the PDF with AES-256 so it needs
	// this password to open.
	UserPassword string
}

// GeneratePDF writes a minimal valid PDF with the given page count to the
// specified directory. The resulting file is parseable by pdfcpu and
// renderable by go-pdfium, so it can be used in scanner and cover-page tests.
func GeneratePDF(t TB, dir, filename string, opts PDFOptions) string {
	t.Helper()
	pageCount := opts.PageCount
	if pageCount <= 0 {
		pageCount = 3
	}

	path := filepath.Join(dir, filename)
	if err := writeMinimalPDF(path, pageCount, opts.WidePages); err != nil {
		t.Fatalf("failed to generate pdf %s: %v", path, err)
	}
	if opts.UserPassword != "" {
		pdf.EnsurePdfcpuInit()
		plain := path + ".plain"
		if err := os.Rename(path, plain); err != nil {
			t.Fatalf("failed to move pdf %s: %v", path, err)
		}
		conf := model.NewAESConfiguration(opts.UserPassword, "owner", 256)
		if err := api.EncryptFile(t.Context(), plain, path, conf); err != nil {
			t.Fatalf("failed to encrypt pdf %s: %v", path, err)
		}
		if err := os.Remove(plain); err != nil {
			t.Fatalf("failed to remove %s: %v", plain, err)
		}
	}
	return path
}

// writeMinimalPDF constructs a minimal PDF (header, catalog, pages, xref,
// trailer) with the given number of empty pages. Mirrors the fixture helper
// used in pkg/pdf tests.
func writeMinimalPDF(outPath string, pageCount int, widePages []int) error {
	wide := map[int]bool{}
	for _, p := range widePages {
		wide[p] = true
	}
	var b strings.Builder
	var offsets []int
	objNum := 1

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
		mediaBox := ""
		if wide[i] {
			mediaBox = " /MediaBox [0 0 1224 792]"
		}
		b.WriteString(fmt.Sprintf("%d 0 obj\n<< /Type /Page /Parent %d 0 R%s >>\nendobj\n",
			objNum, pagesObj, mediaBox))
		objNum++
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
	b.WriteString(fmt.Sprintf("<< /Size %d /Root %d 0 R >>\n", objNum, catalogObj))
	b.WriteString("startxref\n")
	b.WriteString(fmt.Sprintf("%d\n", xrefOffset))
	b.WriteString("%%EOF\n")

	return os.WriteFile(outPath, []byte(b.String()), 0600)
}
