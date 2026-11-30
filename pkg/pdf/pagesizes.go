package pdf

import (
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/pkg/errors"
)

// PageSize is a page's width and height in points.
type PageSize struct {
	Width, Height float64
}

// PageSizes returns each page's size, read from the PDF without rendering
// it. It waits InteractivePdfiumTimeout for the PDFium instance, as a
// user-facing request does.
func PageSizes(path string) ([]PageSize, error) {
	instance, err := PdfiumInstance(InteractivePdfiumTimeout)
	if err != nil {
		return nil, err
	}
	defer instance.Close()

	doc, err := instance.OpenDocument(&requests.OpenDocument{FilePath: &path})
	if err != nil {
		return nil, errors.WithStack(err)
	}
	defer func() {
		_, _ = instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
	}()

	count, err := instance.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get page count")
	}
	sizes := make([]PageSize, count.PageCount)
	for i := range sizes {
		size, err := instance.FPDF_GetPageSizeByIndex(&requests.FPDF_GetPageSizeByIndex{Document: doc.Document, Index: i})
		if err != nil {
			return nil, errors.Wrapf(err, "failed to get the size of page %d", i)
		}
		sizes[i] = PageSize{Width: size.Width, Height: size.Height}
	}
	return sizes, nil
}
