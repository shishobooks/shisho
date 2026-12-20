package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A Track loaded as a relation runs no row hooks, so its path within its
// Book folder comes from its path when it is written out. A Track in a disc
// folder keeps the disc folder, so CD1's "01" and CD2's "01" tell apart.
func TestFileTrack_JSONHasRelativePath(t *testing.T) {
	t.Parallel()
	file := File{Tracks: []*FileTrack{
		{ID: 1, Filepath: "/lib/Book/CD1/01 Start.mp3", SortOrder: 1},
		{ID: 2, Filepath: "/lib/Book/02 End.mp3", SortOrder: 2},
		// A titled disc folder in a folder not named for it is its Book's.
		{ID: 3, Filepath: "/lib/Anthony Horowitz/Skeleton Key (Disc 1)/01.mp3", SortOrder: 3},
		{ID: 4, Filepath: "/lib/Skeleton Key (Disc 1)/01.mp3", SortOrder: 4},
	}}
	out, err := json.Marshal(file.Tracks)
	require.NoError(t, err)
	var decoded []map[string]any
	require.NoError(t, json.Unmarshal(out, &decoded))
	require.Len(t, decoded, 4)
	assert.Equal(t, "CD1/01 Start.mp3", decoded[0]["relative_path"])
	assert.Equal(t, "02 End.mp3", decoded[1]["relative_path"])
	assert.Equal(t, "01.mp3", decoded[2]["relative_path"])
	assert.Equal(t, "01.mp3", decoded[3]["relative_path"])
	assert.NotContains(t, decoded[0], "filepath")
	assert.NotContains(t, decoded[0], "filename")
}

// A File combined from Books of other folders names the folder of each Track
// outside its first Track's Book folder, so the Tracks list shows where they
// are. Disc folders count as their parent's.
func TestFile_JSONNamesTheFolderOfATrackFromAnotherBook(t *testing.T) {
	t.Parallel()
	file := File{Tracks: []*FileTrack{
		{ID: 2, Filepath: "/lib/Saga Part 2/CD1/Saga Part 2.m4b", SortOrder: 2},
		{ID: 1, Filepath: "/lib/Saga Part 1/CD1/Saga Part 1.m4b", SortOrder: 1},
		{ID: 3, Filepath: "/lib/Saga Part 1/Extra.m4b", SortOrder: 3},
		{ID: 4, Filepath: "/lib/Loose.m4b", SortOrder: 4},
		{ID: 5, Filepath: "", SortOrder: 5},
	}}
	out, err := json.Marshal(file)
	require.NoError(t, err)
	var decoded struct {
		Tracks []map[string]any `json:"tracks"`
	}
	require.NoError(t, json.Unmarshal(out, &decoded))
	paths := map[float64]any{}
	for _, tr := range decoded.Tracks {
		paths[tr["id"].(float64)] = tr["relative_path"]
	}
	assert.Equal(t, "CD1/Saga Part 1.m4b", paths[1])
	assert.Equal(t, "Saga Part 2/CD1/Saga Part 2.m4b", paths[2])
	assert.Equal(t, "Extra.m4b", paths[3])
	assert.Equal(t, "lib/Loose.m4b", paths[4])
	assert.Empty(t, paths[5], "a blanked path stays blank")
	assert.Equal(t, []string{"CD1/Saga Part 1.m4b", "Saga Part 2/CD1/Saga Part 2.m4b"},
		TrackPathsInBook([]*FileTrack{file.Tracks[1], file.Tracks[0]}))
}
