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
	file := &models.File{ID: 1, FileType: models.FileTypeCBZ, Filepath: path, UpdatedAt: time.Unix(1, 0)}
	finder := NewFinder()

	got, err := finder.Find(context.Background(), file)
	require.NoError(t, err)
	assert.Equal(t, []int{2, 4}, got)

	// Saving the File's chapters changes its row, not the file on disk, so
	// the answer is kept.
	saved := *file
	saved.UpdatedAt = time.Unix(2, 0)
	got, err = finder.Find(context.Background(), &saved)
	require.NoError(t, err)
	assert.Equal(t, []int{2, 4}, got)

	// A file changed on disk is read again.
	writeCBZ(t, path, 7, 5)
	got, err = finder.Find(context.Background(), file)
	require.NoError(t, err)
	assert.Equal(t, []int{5}, got)
}

// A PDF's wide page is as likely a landscape page with one page number as
// a scanned spread, so a PDF has none.
func TestFinder_PDFHasNone(t *testing.T) {
	t.Parallel()
	file := &models.File{ID: 1, FileType: models.FileTypePDF, Filepath: "/nowhere/book.pdf"}

	got, err := NewFinder().Find(context.Background(), file)
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestFinder_KeepsRecentlyUsedFiles(t *testing.T) {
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
		if i == capacity-1 {
			// The first file is used again, so the second is let go instead.
			_, err := finder.Find(context.Background(), files[0])
			require.NoError(t, err)
		}
	}
	assert.Len(t, finder.entries, capacity)
	assert.Contains(t, finder.entries, files[0].ID, "a file in use is kept")
	assert.NotContains(t, finder.entries, files[1].ID, "the least recently used file is let go")
}

func TestFinder_StopsWhenCanceled(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "book.cbz")
	writeCBZ(t, path, 4, 2)
	file := &models.File{ID: 1, FileType: models.FileTypeCBZ, Filepath: path}
	finder := NewFinder()
	_, err := finder.Find(context.Background(), file)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = finder.Find(ctx, file)
	require.ErrorIs(t, err, context.Canceled)
}
