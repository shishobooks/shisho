package delivery

import (
	"testing"

	"github.com/shishobooks/shisho/pkg/ffmpeg"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
)

// withTracks gives the book's first File n Tracks.
func withTracks(book *models.Book, n int) *models.Book {
	for range n {
		book.Files[0].Tracks = append(book.Files[0].Tracks, &models.FileTrack{FileID: book.Files[0].ID})
	}
	return book
}

// No Device can open a zip of an audiobook's Tracks, so a File that would go
// as one is passed over, and the next rule gets its chance.
func TestResolve_PassesOverAFileThatWouldGoAsAZipOfTracks(t *testing.T) {
	t.Parallel()
	rules := []Rule{
		{SourceFileType: models.FileTypeMP3, DeliveredFileType: models.FileTypeMP3},
		{SourceFileType: models.FileTypeM4B, DeliveredFileType: models.FileTypeM4B},
	}

	both := withTracks(buildBook([]testFile{{fileType: models.FileTypeMP3}, {fileType: models.FileTypeM4B}}), 3)
	result := Resolve(rules, both)
	assert.Equal(t, []delivered{{1, models.FileTypeM4B}}, deliveredOf(t, result.Audiobook))
	assert.False(t, result.OnlyTrackZips)

	only := withTracks(buildBook([]testFile{{fileType: models.FileTypeMP3}}), 3)
	result = Resolve(rules, only)
	assert.Empty(t, result.All())
	assert.True(t, result.OnlyTrackZips, "nothing goes because the only match would go as a zip")

	single := withTracks(buildBook([]testFile{{fileType: models.FileTypeMP3}}), 1)
	result = Resolve(rules, single)
	assert.Equal(t, []delivered{{0, models.FileTypeMP3}}, deliveredOf(t, result.Audiobook))

	none := buildBook([]testFile{{fileType: models.FileTypeEPUB}})
	result = Resolve(rules, none)
	assert.False(t, result.OnlyTrackZips, "no rule matched at all")
}

// An M4B of several Tracks is joined into one M4B, unless ffmpeg is missing,
// when it would go as a zip of its Tracks. Not parallel: ffmpeg.Override is
// process-wide.
func TestResolve_AnM4BOfTracksGoesOnlyWhileItCanBeJoined(t *testing.T) {
	rules := []Rule{{SourceFileType: models.FileTypeM4B, DeliveredFileType: models.FileTypeM4B}}
	book := withTracks(buildBook([]testFile{{fileType: models.FileTypeM4B}}), 2)

	restore := ffmpeg.Override("shisho-no-such-ffmpeg")
	result := Resolve(rules, book)
	restore()
	assert.Empty(t, result.All())
	assert.True(t, result.OnlyTrackZips)

	if !ffmpeg.Available() {
		t.Skip("ffmpeg not available")
	}
	assert.Equal(t, []delivered{{0, models.FileTypeM4B}}, deliveredOf(t, Resolve(rules, book).Audiobook))
}
