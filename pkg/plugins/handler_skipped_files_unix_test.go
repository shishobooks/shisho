//go:build unix

package plugins

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/require"
)

// A disabled converter's files that can't be read are the server's fault,
// not a plugin that skips nothing: its page fails rather than showing no
// skipped files, and Try again fails rather than saying the file is gone.
func TestListPluginSkippedFiles_UnreadablePluginFilesAreAServerFault(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root reads files whatever their permissions")
	}
	for _, name := range []string{"manifest.json", "main.js"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			env := newSkippedFilesEnv(t)
			h := &handler{service: env.svc, manager: env.mgr}
			record := env.save(env.root+"/skip.pdf", models.PluginConversionDeclined, nil)
			env.mgr.UnloadPlugin("test", "hooks-converter")
			path := filepath.Join(env.mgr.liveDir("test", "hooks-converter"), name)
			require.NoError(t, os.Chmod(path, 0o000))
			t.Cleanup(func() { _ = os.Chmod(path, 0o644) })

			everywhere := &models.User{ID: 1, LibraryAccess: []*models.UserLibraryAccess{{LibraryID: nil}}}
			_, err := env.request(h.listPluginSkippedFiles, everywhere, http.MethodGet, "/", map[string]string{"scope": "test", "id": "hooks-converter"})
			assertServerFault(t, err)
			_, err = env.request(h.retrySkippedFile, nil, http.MethodPost, "/", map[string]string{
				"id": strconv.Itoa(env.library.ID), "skippedFileId": strconv.Itoa(record.ID),
			})
			assertServerFault(t, err)
		})
	}
}
