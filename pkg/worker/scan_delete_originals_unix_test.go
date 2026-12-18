//go:build unix

package worker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeleteOriginals_AFailedDeletionIsAWarningAndTriedAgain(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root deletes from a read-only folder")
	}
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	source, output := e.convertedComic("Saga")
	require.NoError(t, e.runScan())
	e.turnOnDeleteOriginals("qa-comic")

	folder := filepath.Dir(source)
	require.NoError(t, os.Chmod(folder, 0o555))
	t.Cleanup(func() { _ = os.Chmod(folder, 0o755) })
	logs := e.runScanWithJob()

	assert.Len(t, logsWith(logs, models.LogLevelWarn, "qa-comic", "couldn't delete converted original", source), 1)
	assertExists(t, source)
	assertExists(t, output)
	assert.Equal(t, models.FileRoleSupplement, e.fileAt(source).FileRole, "the original keeps its supplement entry")

	require.NoError(t, os.Chmod(folder, 0o755))
	require.NoError(t, e.runScan())
	assertNotExists(t, source)
	e.assertConvertedComic(output)
}

// A folder replaced by a link to somewhere outside the library never sends a
// deletion there.
func TestDeleteOriginals_NeverDeletesThroughALinkOutOfTheLibrary(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installQAPlugin("qa-comic")
	source, _ := e.convertedComic("Saga")
	require.NoError(t, e.runScan())

	outside := filepath.Join(t.TempDir(), "Saga")
	require.NoError(t, os.Rename(filepath.Dir(source), outside))
	require.NoError(t, os.Symlink(outside, filepath.Dir(source)))
	e.turnOnDeleteOriginals("qa-comic")

	require.NoError(t, e.runScan())

	assertExists(t, filepath.Join(outside, "Comic.cbr"))
}
