package filegen_test

import (
	"testing"
	"time"

	"github.com/robinjoseph08/golib/pointerutil"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Shisho's publisher, release date and URL replace the source's, and ones
// the user removed don't come back.
func TestM4BGenerator_PublishingDetails(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	srcPath := testgen.GenerateM4B(t, t.TempDir(), "source.m4b", testgen.M4BOptions{Duration: 1})
	src, err := mp4.ParseFull(srcPath)
	require.NoError(t, err)
	src.Publisher = "Old Press"
	src.Year = "2001-02-03"
	src.URL = "https://example.com/old"
	require.NoError(t, mp4.Write(srcPath, src, mp4.WriteOptions{}))
	src, err = mp4.ParseFull(srcPath)
	require.NoError(t, err)
	require.Equal(t, "Old Press", src.Publisher)
	require.Equal(t, "https://example.com/old", src.URL)
	require.NotNil(t, src.ReleaseDate)

	download := func(t *testing.T, file *models.File) *mp4.Metadata {
		t.Helper()
		file.FileType, file.FileRole, file.Filepath = models.FileTypeM4B, models.FileRoleMain, srcPath
		meta, err := mp4.ParseFull(writeOutput(t, "out.m4b", generateToBytes(t, models.FileTypeM4B, srcPath, &models.Book{Title: "T"}, file)))
		require.NoError(t, err)
		return meta
	}

	t.Run("set", func(t *testing.T) {
		t.Parallel()
		released := time.Date(2018, time.June, 2, 0, 0, 0, 0, time.UTC)
		meta := download(t, &models.File{
			Publisher:   &models.Publisher{Name: "New Press"},
			ReleaseDate: &released,
			URL:         pointerutil.String("https://example.com/new"),
		})
		assert.Equal(t, "New Press", meta.Publisher)
		assert.Equal(t, "2018-06-02", meta.Year)
		require.NotNil(t, meta.ReleaseDate)
		assert.True(t, released.Equal(*meta.ReleaseDate))
		assert.Equal(t, "https://example.com/new", meta.URL)
	})
	t.Run("cleared", func(t *testing.T) {
		t.Parallel()
		meta := download(t, &models.File{PublisherSource: pointerutil.String(models.DataSourceManual)})
		assert.Empty(t, meta.Publisher)
		assert.Empty(t, meta.Year)
		assert.Nil(t, meta.ReleaseDate)
		assert.Empty(t, meta.URL)
	})
	t.Run("a publisher Shisho hasn't read", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "Old Press", download(t, &models.File{}).Publisher)
	})
	t.Run("a year that isn't a date", func(t *testing.T) {
		t.Parallel()
		path := testgen.GenerateM4B(t, t.TempDir(), "source.m4b", testgen.M4BOptions{Duration: 1, Date: "circa 1900"})
		file := &models.File{FileType: models.FileTypeM4B, FileRole: models.FileRoleMain, Filepath: path}
		meta, err := mp4.ParseFull(writeOutput(t, "out.m4b", generateToBytes(t, models.FileTypeM4B, path, &models.Book{Title: "T"}, file)))
		require.NoError(t, err)
		assert.Equal(t, "circa 1900", meta.Year, "Shisho never read it, so the user can't have removed it")
	})
}
