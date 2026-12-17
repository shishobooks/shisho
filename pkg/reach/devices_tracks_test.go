package reach

import (
	"context"
	"fmt"
	"testing"

	"github.com/shishobooks/shisho/pkg/delivery"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mp3Book adds a book whose only File is an MP3 of tracks Tracks.
func (f *fixture) mp3Book(lib *models.Library, title string, tracks int) *models.Book {
	f.t.Helper()
	b := f.book(lib, title, models.FileTypeMP3, "", "")
	file := f.loadBook(b).Files[0]
	var list []*models.FileTrack
	for i := range tracks {
		list = append(list, &models.FileTrack{Filepath: fmt.Sprintf("%s/%02d.mp3", b.Filepath, i+1), FilesizeBytes: 1, DurationSeconds: 1})
	}
	require.NoError(f.t, f.svc.bookService.CreateFileTracks(context.Background(), file, list))
	return b
}

// A Device gets nothing of a book whose only File would go as a zip of its
// Tracks, and its line says why rather than blaming its rules.
func TestBookDevices_TrackZipIsNotDelivered(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	lib := f.library("Audio")
	mp3s := []delivery.Rule{{SourceFileType: models.FileTypeMP3, DeliveredFileType: models.FileTypeMP3}}
	reader := f.device(mp3s, nil)

	lines, err := f.svc.BookDevices(context.Background(), f.user, f.loadBook(f.mp3Book(lib, "Parts", 2)))
	require.NoError(t, err)
	assert.Empty(t, lineFor(t, lines, reader.ID).Deliveries)
	assert.Equal(t, NotDeliveredTrackZip, lineFor(t, lines, reader.ID).NotDeliveredReason)

	lines, err = f.svc.BookDevices(context.Background(), f.user, f.loadBook(f.mp3Book(lib, "Whole", 1)))
	require.NoError(t, err)
	assert.Len(t, lineFor(t, lines, reader.ID).Deliveries, 1)
}

// The preview counts a book whose only File would go as a zip of its
// Tracks as one the Device doesn't receive.
func TestPreview_TrackZipIsNotReceived(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	lib := f.library("Audio")
	f.mp3Book(lib, "Parts", 2)
	f.mp3Book(lib, "Whole", 1)
	mp3s := []delivery.Rule{{SourceFileType: models.FileTypeMP3, DeliveredFileType: models.FileTypeMP3}}
	reader := f.device(mp3s, nil)

	preview, err := f.svc.Preview(context.Background(), f.user, reader, mp3s)
	require.NoError(t, err)
	assert.Equal(t, 1, preview.ReceivedBooks)
	assert.Equal(t, []NotReceivedCount{{SourceFileType: models.FileTypeMP3, Books: 1}}, preview.NotReceived)
}
