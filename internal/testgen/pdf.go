package testgen

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/shishobooks/shisho/pkg/pdf"
	"github.com/shishobooks/shisho/pkg/pdf/pdftest"
)

// PDFOptions configures the generated PDF file.
type PDFOptions struct {
	PageCount int // defaults to 3
	// UserPassword, when set, encrypts the PDF with AES-256 so it needs
	// this password to open.
	UserPassword string
	// OwnerPassword, when set without UserPassword, encrypts the PDF with
	// AES-256 so it opens without a password but restricts permissions.
	OwnerPassword string
	// SecurityHandler, when set, adds an /Encrypt dictionary naming this
	// security handler, as a store's DRM does (see pdftest.Doc). It can't be
	// combined with a password.
	SecurityHandler string
	// Title and Author, when set, go in the document's /Info dictionary.
	Title  string
	Author string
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
	if opts.SecurityHandler != "" {
		if opts.UserPassword != "" || opts.OwnerPassword != "" {
			t.Fatalf("a PDF can't have both a security handler and a password")
		}
		doc := pdftest.Doc{Pages: make([]pdftest.Page, pageCount), SecurityHandler: opts.SecurityHandler}
		if err := os.WriteFile(path, pdftest.Bytes(doc), 0o600); err != nil {
			t.Fatalf("failed to generate pdf %s: %v", path, err)
		}
		return path
	}
	if err := writeMinimalPDF(path, pageCount, opts.Title, opts.Author); err != nil {
		t.Fatalf("failed to generate pdf %s: %v", path, err)
	}
	if opts.UserPassword != "" || opts.OwnerPassword != "" {
		owner := opts.OwnerPassword
		if owner == "" {
			owner = "owner"
		}
		pdf.EnsurePdfcpuInit()
		plain := path + ".plain"
		if err := os.Rename(path, plain); err != nil {
			t.Fatalf("failed to move pdf %s: %v", path, err)
		}
		conf := model.NewAESConfiguration(opts.UserPassword, owner, 256)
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
// trailer) with the given number of empty pages, and an /Info dictionary
// when given a title or an author. Mirrors the fixture helper used in
// pkg/pdf tests.
func writeMinimalPDF(outPath string, pageCount int, title, author string) error {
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
		b.WriteString(fmt.Sprintf("%d 0 obj\n<< /Type /Page /Parent %d 0 R >>\nendobj\n",
			objNum, pagesObj))
		objNum++
	}

	infoObj := 0
	if title != "" || author != "" {
		infoObj = objNum
		objNum++
		offsets = append(offsets, b.Len())
		var info strings.Builder
		if title != "" {
			info.WriteString(fmt.Sprintf(" /Title (%s)", title))
		}
		if author != "" {
			info.WriteString(fmt.Sprintf(" /Author (%s)", author))
		}
		b.WriteString(fmt.Sprintf("%d 0 obj\n<<%s >>\nendobj\n", infoObj, info.String()))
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
	if infoObj != 0 {
		b.WriteString(fmt.Sprintf("<< /Size %d /Root %d 0 R /Info %d 0 R >>\n", objNum, catalogObj, infoObj))
	} else {
		b.WriteString(fmt.Sprintf("<< /Size %d /Root %d 0 R >>\n", objNum, catalogObj))
	}
	b.WriteString("startxref\n")
	b.WriteString(fmt.Sprintf("%d\n", xrefOffset))
	b.WriteString("%%EOF\n")

	return os.WriteFile(outPath, []byte(b.String()), 0600)
}
