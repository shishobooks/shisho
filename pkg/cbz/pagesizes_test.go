package cbz

import (
	"archive/zip"
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPageSizes(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "book.cbz")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	// Written out of order: sizes come back in reading order.
	for _, p := range []struct {
		name string
		w, h int
	}{{"page10.png", 40, 30}, {"page2.png", 30, 40}, {"page1.png", 20, 30}, {"notes.txt", 0, 0}} {
		w, err := zw.Create(p.name)
		require.NoError(t, err)
		if p.w == 0 {
			_, err = w.Write([]byte("not a page"))
			require.NoError(t, err)
			continue
		}
		require.NoError(t, png.Encode(w, image.NewGray(image.Rect(0, 0, p.w, p.h))))
	}
	bad, err := zw.Create("page3.png")
	require.NoError(t, err)
	_, err = bad.Write([]byte("not an image"))
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	require.NoError(t, os.WriteFile(path, buf.Bytes(), 0o600))

	sizes, err := PageSizes(context.Background(), path)
	require.NoError(t, err)
	assert.Equal(t, []image.Point{{20, 30}, {30, 40}, {}, {40, 30}}, sizes, "a page that can't be read has no size")
}
