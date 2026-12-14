package models

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A Track loaded as a relation runs no row hooks, so its file name comes
// from its path when it is written out.
func TestFileTrack_JSONHasFilename(t *testing.T) {
	t.Parallel()
	file := File{Tracks: []*FileTrack{{ID: 1, Filepath: "/lib/Book/CD1/01 Start.mp3", SortOrder: 1}}}
	out, err := json.Marshal(file.Tracks)
	require.NoError(t, err)
	var decoded []map[string]any
	require.NoError(t, json.Unmarshal(out, &decoded))
	require.Len(t, decoded, 1)
	assert.Equal(t, "01 Start.mp3", decoded[0]["filename"])
	assert.NotContains(t, decoded[0], "filepath")
}
