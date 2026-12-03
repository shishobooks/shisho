package epub

import (
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// utf16LE encodes s as UTF-16 with a little-endian byte order mark, as
// some EPUB tools write XML.
func utf16LE(s string) string {
	b := []byte{0xff, 0xfe}
	for _, u := range utf16.Encode([]rune(s)) {
		b = append(b, byte(u), byte(u>>8))
	}
	return string(b)
}

// encryptionXML is an encryption.xml that encrypts the first chapter with
// algorithm.
func encryptionXML(algorithm string) string {
	return `<?xml version="1.0"?>
<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#">
  <enc:EncryptedData>
    <enc:EncryptionMethod Algorithm="` + algorithm + `"/>
    <enc:CipherData><enc:CipherReference URI="OEBPS/chapter1.xhtml"/></enc:CipherData>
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
		{"content encrypted with AES, declared in UTF-16", map[string]string{"META-INF/encryption.xml": utf16LE(
			strings.Replace(encryptionXML("http://www.w3.org/2001/04/xmlenc#aes128-cbc"), `<?xml version="1.0"?>`, `<?xml version="1.0" encoding="UTF-16"?>`, 1),
		)}, true},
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
