package spreads

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeCBZ writes a CBZ of pages 30 by 40 pixels, with the given pages
// twice as wide.
func writeCBZ(t *testing.T, path string, count int, wide ...int) {
	t.Helper()
	isWide := map[int]bool{}
	for _, w := range wide {
		isWide[w] = true
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := 0; i < count; i++ {
		w, err := zw.Create(fmt.Sprintf("page%02d.png", i))
		require.NoError(t, err)
		width := 30
		if isWide[i] {
			width = 60
		}
		require.NoError(t, png.Encode(w, image.NewGray(image.Rect(0, 0, width, 40))))
	}
	require.NoError(t, zw.Close())
	require.NoError(t, os.WriteFile(path, buf.Bytes(), 0o600))
}

func TestFinder_CBZ(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "book.cbz")
	writeCBZ(t, path, 6, 2, 4)
	file := &models.File{ID: 1, FileType: models.FileTypeCBZ, Filepath: path, FilesizeBytes: 1, UpdatedAt: time.Unix(1, 0)}
	finder := NewFinder()

	got, err := finder.Find(context.Background(), file)
	require.NoError(t, err)
	assert.Equal(t, []int{2, 4}, got)

	// The answer is kept, so the file isn't read again.
	require.NoError(t, os.Remove(path))
	got, err = finder.Find(context.Background(), file)
	require.NoError(t, err)
	assert.Equal(t, []int{2, 4}, got)

	// A File that changed is read again.
	changed := *file
	changed.UpdatedAt = time.Unix(2, 0)
	_, err = finder.Find(context.Background(), &changed)
	require.Error(t, err)
}

func TestFinder_PDF(t *testing.T) {
	t.Parallel()
	path := testgen.GeneratePDF(t, t.TempDir(), "book.pdf", testgen.PDFOptions{PageCount: 5, WidePages: []int{3}})
	file := &models.File{ID: 1, FileType: models.FileTypePDF, Filepath: path}

	got, err := NewFinder().Find(context.Background(), file)
	require.NoError(t, err)
	assert.Equal(t, []int{3}, got)
}

func TestFinder_KeepsOnlyRecentFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	finder := NewFinder()
	files := make([]*models.File, capacity+1)
	for i := range files {
		path := filepath.Join(dir, fmt.Sprintf("book%d.cbz", i))
		writeCBZ(t, path, 3)
		files[i] = &models.File{ID: i + 1, FileType: models.FileTypeCBZ, Filepath: path}
		_, err := finder.Find(context.Background(), files[i])
		require.NoError(t, err)
	}
	assert.Len(t, finder.entries, capacity)
	assert.NotContains(t, finder.entries, files[0].ID, "the oldest file is let go")
}
