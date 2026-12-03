package pdf

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/pdf/pdftest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeDoc(t *testing.T, doc pdftest.Doc) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "book.pdf")
	pdftest.Write(t, path, doc)
	return path
}

// writeStandardEncrypted writes a one-page PDF encrypted with the standard
// security handler, with userPassword needed to open it ("" for none).
func writeStandardEncrypted(t *testing.T, userPassword string) string {
	t.Helper()
	EnsurePdfcpuInit()
	plain := pdftest.Bytes(pdftest.Doc{Pages: []pdftest.Page{{{Text: "Hello"}}}})
	var out bytes.Buffer
	conf := model.NewAESConfiguration(userPassword, "owner", 256)
	require.NoError(t, api.Encrypt(t.Context(), bytes.NewReader(plain), &out, conf))
	path := filepath.Join(t.TempDir(), "standard.pdf")
	require.NoError(t, os.WriteFile(path, out.Bytes(), 0o600))
	return path
}

func TestParse_NonStandardSecurityHandlerIsDRM(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name       string
		handler    string
		xrefStream bool
	}{
		{"Adobe handler, xref table", "EBX_HANDLER", false},
		{"FileOpen handler, xref table", "FOPN_fLock", false},
		{"Adobe handler, xref stream", "EBX_HANDLER", true},
		{"public-key handler, xref stream", "Adobe.PubSec", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := writeDoc(t, pdftest.Doc{
				Pages:           []pdftest.Page{{{Text: "Hello"}}},
				SecurityHandler: tt.handler,
				XRefStream:      tt.xrefStream,
			})
			_, err := Parse(path)
			assert.ErrorIs(t, err, mediafile.ErrDRMProtected)
		})
	}
}

// A PDF with no /Encrypt reads as before, whatever form its cross-reference
// section takes.
func TestParse_UnencryptedXRefStream(t *testing.T) {
	t.Parallel()

	path := writeDoc(t, pdftest.Doc{Pages: []pdftest.Page{{{Text: "Hello"}}, {}}, XRefStream: true})
	meta, err := Parse(path)
	require.NoError(t, err)
	require.NotNil(t, meta.PageCount)
	assert.Equal(t, 2, *meta.PageCount)
}

// A PDF that needs a password to open can't be read without one, as before:
// it is not DRM-protected, so it fails as an unreadable PDF.
func TestParse_StandardUserPasswordIsNotDRM(t *testing.T) {
	t.Parallel()

	_, err := Parse(writeStandardEncrypted(t, "secret"))
	require.Error(t, err)
	require.NotErrorIs(t, err, mediafile.ErrDRMProtected)
	assert.Contains(t, err.Error(), "failed to read PDF")
}

// A PDF with only an owner password, which restricts what a reader may do
// with it, opens and reads as before.
func TestParse_StandardOwnerPasswordOnlyIsNotDRM(t *testing.T) {
	t.Parallel()

	meta, err := Parse(writeStandardEncrypted(t, ""))
	require.NoError(t, err)
	require.NotNil(t, meta.PageCount)
	assert.Equal(t, 1, *meta.PageCount)
}
