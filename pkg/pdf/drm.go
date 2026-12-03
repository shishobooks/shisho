package pdf

import (
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu"
	"github.com/pkg/errors"
)

// unsupportedSecurityHandler is how pdfcpu's error starts when a PDF's
// /Encrypt dictionary names a security handler other than /Standard.
var unsupportedSecurityHandler = pdfcpu.ErrUnsupportedEncryptionFeature.Error() + ": filter "

// namesNonStandardSecurityHandler reports whether err is pdfcpu turning
// down a PDF whose /Encrypt dictionary names a security handler other than
// /Standard: a store's DRM, which only that store's reader can open (ADR
// 0031). pdfcpu checks the handler first, having read only the
// cross-reference data and the encryption dictionary, so the encrypted
// content is never read. A PDF the standard handler encrypts, to need a
// password or restrict permissions, fails or reads as before. The tests
// with generated DRM-protected PDFs fail if a pdfcpu upgrade changes the
// error.
func namesNonStandardSecurityHandler(err error) bool {
	return errors.Is(err, pdfcpu.ErrUnsupportedEncryptionFeature) && strings.Contains(err.Error(), unsupportedSecurityHandler)
}
