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
	}}
	out, err := json.Marshal(file.Tracks)
	require.NoError(t, err)
	var decoded []map[string]any
	require.NoError(t, json.Unmarshal(out, &decoded))
	require.Len(t, decoded, 2)
	assert.Equal(t, "CD1/01 Start.mp3", decoded[0]["relative_path"])
	assert.Equal(t, "02 End.mp3", decoded[1]["relative_path"])
	assert.NotContains(t, decoded[0], "filepath")
	assert.NotContains(t, decoded[0], "filename")
}
