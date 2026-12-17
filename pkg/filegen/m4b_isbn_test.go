package filegen_test

import (
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/identifiers"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Shisho's ISBN replaces the source's, and one the user removed doesn't come
// back. What Shisho never read stays: the ISBN of a File not scanned since
// Shisho began reading it, and text that isn't an ISBN.
func TestM4BGenerator_ISBN(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	isbn10 := &models.FileIdentifier{Type: "isbn_10", Value: "0141036141"}
	isbn13 := &models.FileIdentifier{Type: "isbn_13", Value: "9780141036144"}
	asin := &models.FileIdentifier{Type: "asin", Value: "B00NEW1234"}
	tests := []struct {
		name, source string
		identifiers  []*models.FileIdentifier
		setBy        string
		want         string
	}{
		{"ISBN-13", "", []*models.FileIdentifier{isbn13}, models.DataSourceManual, "9780141036144"},
		{"ISBN-10", "", []*models.FileIdentifier{isbn10}, models.DataSourceManual, "0141036141"},
		{"ISBN-13 over ISBN-10", "", []*models.FileIdentifier{isbn10, isbn13}, models.DataSourceManual, "9780141036144"},
		{"replaces the source's", "9780743273565", []*models.FileIdentifier{isbn13}, models.DataSourceManual, "9780141036144"},
		{"every identifier cleared", "9780743273565", nil, models.DataSourceManual, ""},
		{"only the ISBN cleared", "9780743273565", []*models.FileIdentifier{asin}, models.DataSourceManual, ""},
		{"identifiers replaced by a plugin", "9780743273565", []*models.FileIdentifier{asin}, "plugin:test/enricher", ""},
		{"not read yet, no identifiers", "9780743273565", nil, "", "9780743273565"},
		{"not read yet, with an ASIN", "9780743273565", []*models.FileIdentifier{asin}, models.DataSourceM4BMetadata, "9780743273565"},
		{"source's isn't an ISBN", "see cover", nil, models.DataSourceManual, "see cover"},
		{"replaces what isn't an ISBN", "see cover", []*models.FileIdentifier{isbn13}, models.DataSourceManual, "9780141036144"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			srcPath := testgen.GenerateM4B(t, t.TempDir(), "source.m4b", testgen.M4BOptions{Duration: 1})
			src, err := mp4.ParseFull(srcPath)
			require.NoError(t, err)
			src.Freeform = map[string]string{"com.apple.iTunes:ISBN": tt.source}
			if tt.source != "" {
				src.Identifiers = []mediafile.ParsedIdentifier{{Type: string(identifiers.DetectType(tt.source, "ISBN")), Value: tt.source}}
			}
			require.NoError(t, mp4.Write(srcPath, src, mp4.WriteOptions{}))
			src, err = mp4.ParseFull(srcPath)
			require.NoError(t, err)
			require.Equal(t, tt.source, src.Freeform["com.apple.iTunes:ISBN"])

			file := &models.File{FileType: models.FileTypeM4B, FileRole: models.FileRoleMain, Filepath: srcPath, Identifiers: tt.identifiers}
			if tt.setBy != "" {
				file.IdentifierSource = &tt.setBy
			}
			meta, err := mp4.ParseFull(writeOutput(t, "out.m4b", generateToBytes(t, models.FileTypeM4B, srcPath, &models.Book{Title: "T"}, file)))
			require.NoError(t, err)
			assert.Equal(t, tt.want, meta.Freeform["com.apple.iTunes:ISBN"])
		})
	}
}
