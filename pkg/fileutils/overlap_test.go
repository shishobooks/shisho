package fileutils

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPathInside_FollowsLinks(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	cache := filepath.Join(root, "cache")
	require.NoError(t, os.MkdirAll(filepath.Join(cache, "downloads"), 0o755))
	link := filepath.Join(root, "incoming")
	require.NoError(t, os.Symlink(filepath.Join(cache, "downloads"), link))

	assert.True(t, PathInside(link, cache), "a link into the folder")
	assert.True(t, PathInside(filepath.Join(link, "not-yet"), cache), "a folder not made yet, under a link")
	assert.True(t, PathInside(cache, cache))
	assert.False(t, PathInside(root, cache))
	assert.False(t, PathInside(cache+"2", cache))
}
