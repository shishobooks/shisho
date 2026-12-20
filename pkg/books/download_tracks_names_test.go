package books

import (
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
)

// A zip of a File's Tracks names each by its path within its Book folder,
// after that folder when it isn't the first Track's, and never by where the
// library is on the server, even for Tracks in two library folders.
func TestZipTracks_NamesWithinBookFolders(t *testing.T) {
	t.Parallel()
	tracks := func(paths ...string) []*models.FileTrack {
		out := make([]*models.FileTrack, len(paths))
		for i, p := range paths {
			out[i] = &models.FileTrack{Filepath: p, SortOrder: i}
		}
		return out
	}
	names := func(zipped []zipTrack) []string {
		out := make([]string, len(zipped))
		for i, z := range zipped {
			out[i] = z.name
		}
		return out
	}

	assert.Equal(t, []string{"01.mp3", "02.mp3"},
		names(zipTracks(tracks("/books/Saga/01.mp3", "/books/Saga/02.mp3"))))
	assert.Equal(t, []string{"CD1/01.mp3", "CD2/01.mp3"},
		names(zipTracks(tracks("/books/Saga/CD1/01.mp3", "/books/Saga/CD2/01.mp3"))))
	assert.Equal(t, []string{"Saga Part 1.m4b", "Saga Part 2/Saga Part 2.m4b"},
		names(zipTracks(tracks("/srv/media/books/Saga Part 1/Saga Part 1.m4b", "/mnt/other/audio/Saga Part 2/Saga Part 2.m4b"))))
	// Folders of one name in two library folders still give every Track
	// its own entry.
	assert.Equal(t, []string{"01.mp3", "Saga/01.mp3", "Saga/01 (2).mp3"},
		names(zipTracks(tracks("/a/Saga Part 1/01.mp3", "/b/Saga/01.mp3", "/c/Saga/01.mp3"))))
}
