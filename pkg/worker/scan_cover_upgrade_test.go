package worker

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func makeJPEG(width, height int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{R: 255, G: 0, B: 0, A: 255})
		}
	}
	var buf bytes.Buffer
	jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80})
	return buf.Bytes()
}

// TestEnricherCoverResolutionGate tests the resolution comparison logic
// that decides whether an enricher cover should replace the current cover.
func TestEnricherCoverResolutionGate(t *testing.T) {
	t.Parallel()

	t.Run("enricher cover larger than current is accepted", func(t *testing.T) {
		t.Parallel()
		current := makeJPEG(200, 300)   // 60,000 pixels
		enricher := makeJPEG(800, 1200) // 960,000 pixels

		currentRes := fileutils.ImageResolution(current)
		enricherRes := fileutils.ImageResolution(enricher)

		assert.Greater(t, enricherRes, currentRes)
	})

	t.Run("enricher cover same size as current is rejected", func(t *testing.T) {
		t.Parallel()
		current := makeJPEG(800, 1200)
		enricher := makeJPEG(800, 1200)

		currentRes := fileutils.ImageResolution(current)
		enricherRes := fileutils.ImageResolution(enricher)

		// enricherResolution <= currentResolution → skip
		assert.LessOrEqual(t, enricherRes, currentRes)
	})

	t.Run("enricher cover smaller than current is rejected", func(t *testing.T) {
		t.Parallel()
		current := makeJPEG(800, 1200)
		enricher := makeJPEG(200, 300)

		currentRes := fileutils.ImageResolution(current)
		enricherRes := fileutils.ImageResolution(enricher)

		assert.LessOrEqual(t, enricherRes, currentRes)
	})

	t.Run("no current cover — enricher always accepted", func(t *testing.T) {
		t.Parallel()
		enricher := makeJPEG(400, 600)

		currentRes := 0 // no cover on disk
		enricherRes := fileutils.ImageResolution(enricher)

		assert.Greater(t, enricherRes, currentRes)
	})

	t.Run("undecodable enricher cover is rejected", func(t *testing.T) {
		t.Parallel()
		enricherRes := fileutils.ImageResolution([]byte("not an image"))
		assert.Equal(t, 0, enricherRes)
	})
}

// TestEnricherCoverPageBasedGuard tests that page-based file types block enricher covers.
func TestEnricherCoverPageBasedGuard(t *testing.T) {
	t.Parallel()

	t.Run("CBZ blocks enricher covers", func(t *testing.T) {
		t.Parallel()
		assert.True(t, models.IsPageBasedFileType(models.FileTypeCBZ))
	})

	t.Run("PDF blocks enricher covers", func(t *testing.T) {
		t.Parallel()
		assert.True(t, models.IsPageBasedFileType(models.FileTypePDF))
	})

	t.Run("EPUB allows enricher covers", func(t *testing.T) {
		t.Parallel()
		assert.False(t, models.IsPageBasedFileType(models.FileTypeEPUB))
	})

	t.Run("M4B allows enricher covers", func(t *testing.T) {
		t.Parallel()
		assert.False(t, models.IsPageBasedFileType(models.FileTypeM4B))
	})
}

// TestEnricherCoverPluginSourceCheck tests that only plugin-sourced covers trigger upgrades.
func TestEnricherCoverPluginSourceCheck(t *testing.T) {
	t.Parallel()

	t.Run("plugin source is detected", func(t *testing.T) {
		t.Parallel()
		md := &mediafile.ParsedMetadata{
			CoverData:     makeJPEG(800, 1200),
			CoverMimeType: "image/jpeg",
			FieldDataSources: map[string]string{
				"cover": models.PluginDataSource("test", "enricher"),
			},
		}
		source := md.SourceForField("cover")
		assert.Greater(t, len(source), len(models.DataSourcePluginPrefix))
		assert.Equal(t, "plugin:", source[:7])
	})

	t.Run("file metadata source is not a plugin", func(t *testing.T) {
		t.Parallel()
		md := &mediafile.ParsedMetadata{
			CoverData:     makeJPEG(800, 1200),
			CoverMimeType: "image/jpeg",
			DataSource:    models.DataSourceEPUBMetadata,
		}
		source := md.SourceForField("cover")
		assert.NotEqual(t, "plugin:", source[:7])
	})
}

// A root-level new file that joins a Book whose organized folder already
// exists still lives at the library root until the organize step moves it,
// along with the covers named after it. The enricher cover must be written
// next to the file, where extractAndSaveCover put the embedded cover, so it
// is compared against that cover and travels with the file when organized.
func TestUpgradeEnricherCover_RootLevelFile_ExistingBookFolder(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)

	libraryDir := t.TempDir()
	filePath := filepath.Join(libraryDir, "Author - Title.epub")
	require.NoError(t, os.WriteFile(filePath, []byte("fake epub"), 0644))
	rootCoverPath := filepath.Join(libraryDir, "Author - Title.epub.cover.jpg")
	require.NoError(t, os.WriteFile(rootCoverPath, makeJPEG(200, 300), 0644))

	// The Book's organized folder already exists, as it does when another
	// File of the Book was organized first.
	bookDir := filepath.Join(libraryDir, "[Author] Title")
	require.NoError(t, os.MkdirAll(bookDir, 0755))

	file := &models.File{Filepath: filePath, FileType: models.FileTypeEPUB}
	metadata := &mediafile.ParsedMetadata{
		CoverData:     makeJPEG(800, 1200),
		CoverMimeType: "image/jpeg",
		FieldDataSources: map[string]string{
			"cover": models.PluginDataSource("test", "enricher"),
		},
	}

	tc.worker.upgradeEnricherCover(tc.ctx, metadata, file, scanRules{}, nil)

	upgraded, err := os.ReadFile(rootCoverPath)
	require.NoError(t, err)
	assert.Equal(t, 800*1200, fileutils.ImageResolution(upgraded), "the cover next to the file should be the enricher cover")
	assert.NoFileExists(t, filepath.Join(bookDir, "Author - Title.epub.cover.jpg"), "no cover should be written into the folder under the file's pre-organize name")

	// Organizing then carries the upgraded cover with the file and leaves
	// nothing behind.
	result, err := fileutils.MoveFileIntoOrganizedFolder(filePath, bookDir, fileutils.OrganizedNameOptions{Title: "Title", FileType: models.FileTypeEPUB})
	require.NoError(t, err)
	entries, err := os.ReadDir(bookDir)
	require.NoError(t, err)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	assert.ElementsMatch(t, []string{filepath.Base(result.NewPath), filepath.Base(result.NewPath) + ".cover.jpg"}, names)
}

// The resolution gate compares against the cover next to the file, so a
// smaller enricher cover does not replace a larger embedded one when the
// Book's folder already exists.
func TestUpgradeEnricherCover_RootLevelFile_ExistingBookFolder_SmallerCoverSkipped(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)

	libraryDir := t.TempDir()
	filePath := filepath.Join(libraryDir, "Author - Title.epub")
	require.NoError(t, os.WriteFile(filePath, []byte("fake epub"), 0644))
	rootCoverPath := filepath.Join(libraryDir, "Author - Title.epub.cover.jpg")
	require.NoError(t, os.WriteFile(rootCoverPath, makeJPEG(800, 1200), 0644))
	bookDir := filepath.Join(libraryDir, "[Author] Title")
	require.NoError(t, os.MkdirAll(bookDir, 0755))

	file := &models.File{Filepath: filePath, FileType: models.FileTypeEPUB}
	metadata := &mediafile.ParsedMetadata{
		CoverData:     makeJPEG(200, 300),
		CoverMimeType: "image/jpeg",
		FieldDataSources: map[string]string{
			"cover": models.PluginDataSource("test", "enricher"),
		},
	}

	tc.worker.upgradeEnricherCover(tc.ctx, metadata, file, scanRules{}, nil)

	kept, err := os.ReadFile(rootCoverPath)
	require.NoError(t, err)
	assert.Equal(t, 800*1200, fileutils.ImageResolution(kept))
	assert.NoFileExists(t, filepath.Join(bookDir, "Author - Title.epub.cover.jpg"))
	assert.Nil(t, file.CoverSource)
}
