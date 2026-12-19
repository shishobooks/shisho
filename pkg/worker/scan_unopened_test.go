package worker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A Scan stores how many files of each extension Shisho can't open a
// Library holds, for the library page's plugin notice.

// unopenedFiles returns what the last Scan stored for the test's library.
func (tc *testContext) unopenedFiles() []libraries.UnopenedFileCount {
	tc.t.Helper()
	counts, err := tc.libraryService.ListUnopenedFiles(tc.ctx, 1, 0)
	require.NoError(tc.t, err)
	return counts
}

func TestScan_StoresTheFilesShishoCantOpen(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	library := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{library})
	testgen.GenerateEPUB(t, library, "Emma.epub", testgen.EPUBOptions{Title: "Emma"})
	for _, rel := range []string{
		"Saga/Saga 01.cbr",
		"Saga/Saga 02.CBR",
		"notes.txt",
		// Not counted: hidden files and macOS's "._" files.
		".DS_Store",
		"Saga/._Saga 01.cbr",
	} {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(library, rel)), 0o755))
		writeFile(t, filepath.Join(library, rel))
	}

	require.NoError(t, tc.runScan())

	assert.Equal(t, []libraries.UnopenedFileCount{
		{Extension: "cbr", FileCount: 2},
		{Extension: "txt", FileCount: 1},
	}, tc.unopenedFiles())

	// The next Scan replaces the counts.
	require.NoError(t, os.Remove(filepath.Join(library, "Saga", "Saga 02.CBR")))
	require.NoError(t, os.Remove(filepath.Join(library, "notes.txt")))
	writeFile(t, filepath.Join(library, "Paper Girls.cb7"))

	require.NoError(t, tc.runScan())

	assert.Equal(t, []libraries.UnopenedFileCount{
		{Extension: "cb7", FileCount: 1},
		{Extension: "cbr", FileCount: 1},
	}, tc.unopenedFiles())
}

func TestScan_DoesntCountFilesAPluginOpens(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installChainPlugin("cbr-to-cbz", "cbr", "cbz")
	e.writeFile("Saga 01.cbr", "not really a RAR")
	e.writeFile("notes.txt", "")

	require.NoError(t, e.runScan())

	assert.Equal(t, []libraries.UnopenedFileCount{{Extension: "txt", FileCount: 1}}, e.unopenedFiles())
}

func TestScan_KeepsTheCountsWhenItCantReadALibraryFolder(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	first := testgen.TempLibraryDir(t)
	second := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{first, second})
	writeFile(t, filepath.Join(first, "Saga 01.cbr"))
	writeFile(t, filepath.Join(second, "Saga 02.cbr"))
	require.NoError(t, tc.runScan())
	require.Equal(t, []libraries.UnopenedFileCount{{Extension: "cbr", FileCount: 2}}, tc.unopenedFiles())

	// A folder that's gone, such as an unmounted drive, leaves what the last
	// full Scan counted.
	require.NoError(t, os.RemoveAll(second))
	require.ErrorContains(t, tc.runScan(), "skipped 1 of 1 libraries")

	assert.Equal(t, []libraries.UnopenedFileCount{{Extension: "cbr", FileCount: 2}}, tc.unopenedFiles())
}

// A file whose extension Shisho reads but whose contents are another type,
// such as a RAR named .cbz, is counted with the type its contents are, so
// the library page recommends only a converter that reads that type.
func TestScan_CountsAFileWhoseContentsArentItsType(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.writeRAR(testgen.RAR5Comic, "Saga/Saga 01.cbz")
	e.writeRAR(testgen.RAR5Comic, "Saga 02.cbz")
	e.writeFile("Saga/._Saga 01.cbz", "AppleDouble")

	require.NoError(t, e.runScan())

	assert.Equal(t, []libraries.UnopenedFileCount{
		{Extension: "cbz", MIMEType: "application/vnd.rar", FileCount: 2},
	}, e.unopenedFiles())

	// Once a converter that reads RARs takes them, they aren't counted.
	e.installQAPlugin("qa-comic")
	require.NoError(t, e.runScan())

	assert.Empty(t, e.unopenedFiles())
}

func TestScan_CountsTheFirstPartOfASplitArchiveOnly(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	library := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{library})
	for _, name := range []string{"Saga.part1.cbr", "Saga.part2.cbr", "Saga.part3.cbr"} {
		writeFile(t, filepath.Join(library, name))
	}

	require.NoError(t, tc.runScan())

	assert.Equal(t, []libraries.UnopenedFileCount{{Extension: "cbr", FileCount: 1}}, tc.unopenedFiles())
}
