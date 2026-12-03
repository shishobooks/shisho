package epub

import (
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// encryptionXML is an encryption.xml that encrypts one file with algorithm.
func encryptionXML(algorithm string) string {
	return `<?xml version="1.0"?>
<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#">
  <enc:EncryptedData>
    <enc:EncryptionMethod Algorithm="` + algorithm + `"/>
    <enc:CipherData><enc:CipherReference URI="OEBPS/font.otf"/></enc:CipherData>
  </enc:EncryptedData>
</encryption>`
}

func TestParse_DeclaredDRM(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		entries   map[string]string
		protected bool
	}{
		{"Adobe rights.xml", map[string]string{"META-INF/rights.xml": "<rights/>"}, true},
		{"content encrypted with AES", map[string]string{"META-INF/encryption.xml": encryptionXML("http://www.w3.org/2001/04/xmlenc#aes128-cbc")}, true},
		{"IDPF font obfuscation only", map[string]string{"META-INF/encryption.xml": encryptionXML("http://www.idpf.org/2008/embedding")}, false},
		{"Adobe font obfuscation only", map[string]string{"META-INF/encryption.xml": encryptionXML("http://ns.adobe.com/pdf/enc#RC")}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := testgen.GenerateEPUB(t, t.TempDir(), "book.epub", testgen.EPUBOptions{
				Title: "Book", Authors: []string{"Jane Doe"}, ExtraEntries: tt.entries,
			})
			metadata, err := Parse(path)
			if tt.protected {
				require.ErrorIs(t, err, mediafile.ErrDRMProtected)
				assert.Nil(t, metadata)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "Book", metadata.Title)
			require.NotNil(t, metadata.WordCount, "an EPUB with only obfuscated fonts is counted")
		})
	}
}
