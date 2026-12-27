package uploads

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Taking back a join removes the disc folder it made, and nothing that took
// its name since: a file, a link, or a folder with anything in it.
func TestRemoveEmptyFolder(t *testing.T) {
	t.Parallel()
	root := t.TempDir()

	empty := filepath.Join(root, "Disc 1")
	require.NoError(t, os.Mkdir(empty, 0o755))
	require.NoError(t, removeEmptyFolder(empty))
	assert.NoDirExists(t, empty)

	full := filepath.Join(root, "Disc 2")
	require.NoError(t, os.Mkdir(full, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(full, ".DS_Store"), []byte("x"), 0o600))
	require.NoError(t, removeEmptyFolder(full))
	assert.DirExists(t, full)

	file := filepath.Join(root, "Disc 3")
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))
	require.NoError(t, removeEmptyFolder(file))
	assert.FileExists(t, file)

	link := filepath.Join(root, "Disc 4")
	require.NoError(t, os.Symlink(t.TempDir(), link))
	require.NoError(t, removeEmptyFolder(link))
	_, err := os.Lstat(link)
	require.NoError(t, err)

	require.NoError(t, removeEmptyFolder(filepath.Join(root, "Disc 5")))
}
