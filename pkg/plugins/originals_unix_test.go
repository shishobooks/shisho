//go:build unix

package plugins

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A Library whose folder is a link into another Library's folder holds the
// same files under other paths. A source that is a main File there, under
// its path through the link, stays.
func TestDeletableOriginals_KeepsAMainFileOfALibraryReachedThroughALink(t *testing.T) {
	t.Parallel()
	e := newOriginalsEnv(t, "conv")
	root := t.TempDir()
	saga := filepath.Join(root, "Saga")
	require.NoError(t, os.Mkdir(saga, 0o755))
	link := filepath.Join(t.TempDir(), "alias")
	require.NoError(t, os.Symlink(saga, link))
	books, aliased := e.addLibrary(root), e.addLibrary(link)

	e.importFile(books, e.convert("conv", filepath.Join(saga, "booklet.lcc"), true))
	assert.Equal(t, 1, deletableOriginalsCount(t, e.lifecycleEnv, "conv"))

	e.importFile(aliased, filepath.Join(link, "booklet.lcc"))
	assert.Zero(t, deletableOriginalsCount(t, e.lifecycleEnv, "conv"))
}
