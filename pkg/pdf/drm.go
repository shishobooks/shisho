package pdf

import (
	pdfiumerrors "github.com/klippa-app/go-pdfium/errors"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/mediafile"
)

// CheckDRM returns mediafile.ErrDRMProtected for a PDF whose /Encrypt
// dictionary names a security handler other than /Standard: a store's DRM,
// which only that store's reader can open (ADR 0031). A PDF the standard
// handler encrypts, to need a password or restrict permissions, is not
// DRM-protected.
//
// PDFium tells them apart as it opens the PDF, having read only the
// cross-reference data and the encryption dictionary: it opens a PDF the
// standard handler encrypts, or asks for its password, and turns down any
// other handler with ErrSecurity. pdfcpu reports a handler it lacks with the
// same error as other encryption features it lacks, and misses an /Encrypt
// dictionary held in the trailer itself. A PDF PDFium can't open for another
// reason is left to the parse. Only an error getting PDFium is returned.
func CheckDRM(path string) error {
	instance, err := PdfiumInstance(scanPdfiumTimeout)
	if err != nil {
		return err
	}
	defer instance.Close()
	doc, err := instance.OpenDocument(&requests.OpenDocument{FilePath: &path})
	if errors.Is(err, pdfiumerrors.ErrSecurity) {
		return errors.WithStack(mediafile.ErrDRMProtected)
	}
	if err == nil {
		_, _ = instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
	}
	return nil
}
