package filegen

import (
	"archive/zip"
	"context"
	"encoding/binary"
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

// An entry dated only in MS-DOS form holds a wall-clock time in a zone the
// zip doesn't record. A generated CBZ keeps that date as it is, without an
// extended timestamp, which would claim the time is UTC and show it shifted
// by the reader's time zone.
func TestCBZGenerator_KeepsMSDOSOnlyDates(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "source.cbz")
	// 2021-03-04 12:00:00 in MS-DOS form, as an archiver that writes no
	// extended timestamp stores it.
	const dosDate, dosTime = uint16((2021-1980)<<9 | 3<<5 | 4), uint16(12 << 11)

	f, err := os.Create(srcPath)
	require.NoError(t, err)
	zw := zip.NewWriter(f)
	for _, entry := range []struct {
		name string
		data []byte
	}{
		{"001.jpg", createTestImage(10, 10, "jpeg")},
		{"notes.txt", []byte("notes")},
	} {
		header := &zip.FileHeader{Name: entry.name, Method: zip.Store}
		header.ModifiedDate, header.ModifiedTime = dosDate, dosTime //nolint:staticcheck // the test writes a date with no extended timestamp
		w, err := zw.CreateHeader(header)
		require.NoError(t, err)
		_, err = w.Write(entry.data)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	require.NoError(t, f.Close())

	destPath := filepath.Join(dir, "dest.cbz")
	require.NoError(t, (&CBZGenerator{}).Generate(context.Background(), srcPath, destPath,
		&models.Book{Title: "Dated"}, &models.File{FileType: models.FileTypeCBZ}))

	r, err := zip.OpenReader(destPath)
	require.NoError(t, err)
	defer r.Close()
	want := time.Date(2021, 3, 4, 12, 0, 0, 0, time.UTC)
	for _, entry := range r.File {
		if entry.Name == "ComicInfo.xml" {
			continue
		}
		assert.True(t, want.Equal(entry.Modified), "%s dated %s", entry.Name, entry.Modified)
		// archive/zip reads a date with no extended timestamp as UTC.
		assert.Equal(t, time.UTC, entry.Modified.Location(), "%s has an extended timestamp", entry.Name)
	}
}

// An entry with no date reads as 30 November 1979 and gets none, but one
// whose extended timestamp is before 1980 keeps it.
func TestCBZGenerator_KeepsDatesBefore1980(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "source.cbz")
	old := time.Date(1975, 6, 1, 12, 0, 0, 0, time.UTC)

	f, err := os.Create(srcPath)
	require.NoError(t, err)
	zw := zip.NewWriter(f)
	for _, header := range []*zip.FileHeader{
		{Name: "001.jpg", Method: zip.Store, Modified: old},
		{Name: "notes.txt", Method: zip.Store},
	} {
		w, err := zw.CreateHeader(header)
		require.NoError(t, err)
		data := []byte("notes")
		if header.Name == "001.jpg" {
			data = createTestImage(10, 10, "jpeg")
		}
		_, err = w.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	require.NoError(t, f.Close())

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
	assert.True(t, old.Equal(dates["001.jpg"]), "001.jpg dated %s", dates["001.jpg"])
	assert.Equal(t, 1979, dates["notes.txt"].Year(), "notes.txt dated %s", dates["notes.txt"])
}

// An entry dated before 1970, which a zip's extended timestamp can't hold,
// gets no date rather than one wrapped into the future.
func TestCBZGenerator_DropsDatesBefore1970(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "source.cbz")
	// An NTFS timestamp for 1 June 1960: 100 ns ticks since 1601.
	const secondsFrom1601To1970 = 11_644_473_600
	ticks := uint64(time.Date(1960, 6, 1, 0, 0, 0, 0, time.UTC).Unix()+secondsFrom1601To1970) * 10_000_000
	ntfs := binary.LittleEndian.AppendUint16(nil, 0x000a)
	ntfs = binary.LittleEndian.AppendUint16(ntfs, 32)
	ntfs = append(ntfs, 0, 0, 0, 0)
	ntfs = binary.LittleEndian.AppendUint16(ntfs, 1)
	ntfs = binary.LittleEndian.AppendUint16(ntfs, 24)
	for range 3 {
		ntfs = binary.LittleEndian.AppendUint64(ntfs, ticks)
	}

	f, err := os.Create(srcPath)
	require.NoError(t, err)
	zw := zip.NewWriter(f)
	w, err := zw.CreateHeader(&zip.FileHeader{Name: "001.jpg", Method: zip.Store, Extra: ntfs})
	require.NoError(t, err)
	_, err = w.Write(createTestImage(10, 10, "jpeg"))
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	require.NoError(t, f.Close())

	src, err := zip.OpenReader(srcPath)
	require.NoError(t, err)
	require.Equal(t, 1960, src.File[0].Modified.Year())
	require.NoError(t, src.Close())

	destPath := filepath.Join(dir, "dest.cbz")
	require.NoError(t, (&CBZGenerator{}).Generate(context.Background(), srcPath, destPath,
		&models.Book{Title: "Dated"}, &models.File{FileType: models.FileTypeCBZ}))

	r, err := zip.OpenReader(destPath)
	require.NoError(t, err)
	defer r.Close()
	for _, entry := range r.File {
		if entry.Name == "001.jpg" {
			assert.True(t, entry.Modified.Before(time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)), "001.jpg dated %s", entry.Modified)
		}
	}
}
