package filegen

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A generated CBZ keeps the dates of the pages and files it copies from the
// source, and dates the ComicInfo.xml it writes when it writes it. An entry
// without a date reads as 1 January 1980, the earliest a zip can hold.
func TestCBZGenerator_KeepsEntryDates(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "source.cbz")
	pageDate := time.Date(2021, 3, 4, 5, 6, 8, 0, time.UTC)
	notesDate := time.Date(2022, 7, 8, 9, 10, 12, 0, time.UTC)

	f, err := os.Create(srcPath)
	require.NoError(t, err)
	zw := zip.NewWriter(f)
	for _, entry := range []struct {
		name     string
		data     []byte
		modified time.Time
	}{
		{"001.jpg", createTestImage(10, 10, "jpeg"), pageDate},
		{"002.png", createTestImage(10, 10, "png"), pageDate},
		{"notes.txt", []byte("notes"), notesDate},
	} {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: entry.name, Method: zip.Store, Modified: entry.modified})
		require.NoError(t, err)
		_, err = w.Write(entry.data)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	require.NoError(t, f.Close())

	before := time.Now().Add(-2 * time.Second)
	destPath := filepath.Join(dir, "dest.cbz")
	require.NoError(t, (&CBZGenerator{}).Generate(context.Background(), srcPath, destPath,
		&models.Book{Title: "Dated"}, &models.File{FileType: models.FileTypeCBZ}))

	r, err := zip.OpenReader(destPath)
	require.NoError(t, err)
	defer r.Close()
	dates := map[string]time.Time{}
	for _, entry := range r.File {
		dates[entry.Name] = entry.Modified
	}
	require.Len(t, dates, 4, "entries: %v", dates)
	assert.True(t, pageDate.Equal(dates["001.jpg"]), "001.jpg dated %s", dates["001.jpg"])
	// A PNG page becomes a JPEG and keeps its date.
	assert.True(t, pageDate.Equal(dates["002.jpg"]), "002.jpg dated %s", dates["002.jpg"])
	assert.True(t, notesDate.Equal(dates["notes.txt"]), "notes.txt dated %s", dates["notes.txt"])
	assert.True(t, dates["ComicInfo.xml"].After(before), "ComicInfo.xml dated %s", dates["ComicInfo.xml"])
}
