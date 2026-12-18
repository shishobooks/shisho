package worker

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// dirNames lists the names in dir.
func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// A File a scan finds gone from disk takes the cover and sidecar Shisho kept
// beside it, as deleting it in the app does, whether the File's Book keeps
// another main File, promotes a supplement, or goes too. Left behind, the
// sidecar would hand the File's metadata to the next file with its name.
func TestScan_MissingFileTakesItsCoverAndSidecar(t *testing.T) {
	t.Parallel()
	setups := []struct {
		name string
		// arrange adds what shares the folder with Gone.epub.
		arrange func(t *testing.T, f *metadataFileFixture, dir string)
		// bookGoes is set when the scan deletes the Book, so its own
		// sidecar goes too and only the user's file stays.
		bookGoes bool
	}{
		{
			name: "another main File stays",
			arrange: func(t *testing.T, _ *metadataFileFixture, dir string) {
				testgen.GenerateEPUB(t, dir, "Kept.epub", testgen.EPUBOptions{Title: "Pair", Authors: []string{"Pat"}, HasCover: true})
			},
		},
		{
			name: "a supplement is promoted",
			arrange: func(t *testing.T, f *metadataFileFixture, dir string) {
				testgen.GenerateEPUB(t, dir, "Kept.epub", testgen.EPUBOptions{Title: "Pair", Authors: []string{"Pat"}, HasCover: true})
				require.NoError(t, f.tc.runScan())
				book := f.bookTitled(t, "Pair")
				for _, file := range book.Files {
					if filepath.Base(file.Filepath) == "Kept.epub" {
						f.setRole(t, file.ID, "supplement")
					}
				}
			},
		},
		{
			name: "the Book goes",
			arrange: func(t *testing.T, _ *metadataFileFixture, dir string) {
				require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0o644))
			},
			bookGoes: true,
		},
	}
	for _, setup := range setups {
		for _, refresh := range []bool{true, false} {
			name := setup.name + "/library scan"
			if refresh {
				name = setup.name + "/refresh"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				f := newMetadataFileFixture(t, false)
				dir := testgen.CreateSubDir(t, f.libraryPath, "Pair")
				testgen.GenerateEPUB(t, dir, "Gone.epub", testgen.EPUBOptions{Title: "Pair", Authors: []string{"Pat"}, HasCover: true})
				require.NoError(t, f.tc.runScan())
				setup.arrange(t, f, dir)
				require.NoError(t, f.tc.runScan())
				book := f.bookTitled(t, "Pair")
				require.FileExists(t, filepath.Join(dir, "Gone.epub.cover.png"))
				require.FileExists(t, filepath.Join(dir, "Gone.epub.metadata.json"))
				require.FileExists(t, filepath.Join(dir, "Pair.metadata.json"))

				require.NoError(t, os.Remove(filepath.Join(dir, "Gone.epub")))
				if refresh {
					f.request(t, http.MethodPost, "/books/"+strconv.Itoa(book.ID)+"/resync", books.ResyncPayload{Mode: books.ResyncModeRefresh})
				} else {
					require.NoError(t, f.tc.runScan())
				}

				names := dirNames(t, dir)
				assert.NotContains(t, names, "Gone.epub.cover.png")
				assert.NotContains(t, names, "Gone.epub.metadata.json")
				if setup.bookGoes {
					assert.Empty(t, f.tc.listBooks())
					assert.Equal(t, []string{"notes.txt"}, names)
				} else {
					assert.Contains(t, names, "Kept.epub.metadata.json")
					assert.Contains(t, names, "Pair.metadata.json")
				}
			})
		}
	}
}
