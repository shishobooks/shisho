package worker

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/sidecar"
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

// fileNamed returns the File of book whose path ends in name.
func fileNamed(t *testing.T, book *models.Book, name string) *models.File {
	t.Helper()
	for _, file := range book.Files {
		if filepath.Base(file.Filepath) == name {
			return file
		}
	}
	require.Failf(t, "no such file", "book %d has no file %s", book.ID, name)
	return nil
}

// splitIntoOwnBook moves the File at path into a new Book of its own.
func splitIntoOwnBook(t *testing.T, f *metadataFileFixture, path string) {
	t.Helper()
	for _, file := range f.tc.listFiles() {
		if file.Filepath == path {
			f.moveFiles(t, file.BookID, nil, file.ID)
			return
		}
	}
	require.Failf(t, "no such file", "no File at %s", path)
}

// orphanCleanup runs a library scan's orphan cleanup with existing as the
// library's main Files and scanned as the paths the scan found.
func orphanCleanup(t *testing.T, tc *testContext, existing []*models.File, scanned ...string) {
	t.Helper()
	library, err := tc.libraryService.RetrieveLibrary(tc.ctx, libraries.RetrieveLibraryOptions{ID: &existing[0].LibraryID})
	require.NoError(t, err)
	paths := map[string]struct{}{}
	for _, path := range scanned {
		paths[path] = struct{}{}
	}
	jobLog := tc.jobLogService.NewJobLogger(tc.ctx, 0, logger.FromContext(tc.ctx))
	tc.worker.cleanupOrphanedFiles(tc.ctx, existing, paths, library, jobLog)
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
		promoted bool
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
				f.setRole(t, fileNamed(t, f.bookTitled(t, "Pair"), "Kept.epub").ID, models.FileRoleSupplement)
			},
			promoted: true,
		},
		{
			name: "the Book goes",
			arrange: func(t *testing.T, _ *metadataFileFixture, dir string) {
				require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0o644))
			},
			bookGoes: true,
		},
	}
	// A refresh removes the Book's sidecar before it scans, so only the
	// rescan and the library scan show the Book's sidecar going with it.
	for _, setup := range setups {
		for _, mode := range []string{"refresh", "rescan", "library scan"} {
			t.Run(setup.name+"/"+mode, func(t *testing.T) {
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
				switch mode {
				case "refresh":
					f.request(t, http.MethodPost, "/books/"+strconv.Itoa(book.ID)+"/resync", books.ResyncPayload{Mode: books.ResyncModeRefresh})
				case "rescan":
					_, err := f.tc.worker.scanInternal(f.tc.ctx, ScanOptions{FileID: fileNamed(t, book, "Gone.epub").ID}, nil)
					require.NoError(t, err)
				default:
					require.NoError(t, f.tc.runScan())
				}

				names := dirNames(t, dir)
				assert.NotContains(t, names, "Gone.epub.cover.png")
				assert.NotContains(t, names, "Gone.epub.metadata.json")
				if setup.bookGoes {
					assert.Empty(t, f.tc.listBooks())
					assert.Equal(t, []string{"notes.txt"}, names)
					return
				}
				assert.Contains(t, names, "Kept.epub.metadata.json")
				assert.Contains(t, names, "Pair.metadata.json")
				if setup.promoted {
					assert.Equal(t, models.FileRoleMain, fileNamed(t, f.book(t, book.ID), "Kept.epub").FileRole)
				}
			})
		}
	}
}

// A main File a library scan didn't find but that is still on disk, as when
// its library path was removed or no parser reads it any more, loses its
// record but keeps its cover and sidecar, and so does its Book.
func TestCleanupOrphanedFiles_FileStillOnDiskKeepsItsCoverAndSidecar(t *testing.T) {
	t.Parallel()
	for _, whole := range []bool{false, true} {
		name := "one of two Files"
		if whole {
			name = "the whole Book"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newMetadataFileFixture(t, false)
			dir := testgen.CreateSubDir(t, f.libraryPath, "Pair")
			testgen.GenerateEPUB(t, dir, "A.epub", testgen.EPUBOptions{Title: "Pair", Authors: []string{"Pat"}, HasCover: true})
			testgen.GenerateEPUB(t, dir, "B.epub", testgen.EPUBOptions{Title: "Pair", Authors: []string{"Pat"}, HasCover: true})
			require.NoError(t, f.tc.runScan())
			before := dirNames(t, dir)
			require.Contains(t, before, "B.epub.cover.png")
			require.Contains(t, before, "Pair.metadata.json")

			var scanned []string
			if !whole {
				scanned = append(scanned, filepath.Join(dir, "A.epub"))
			}
			orphanCleanup(t, f.tc, f.tc.listFiles(), scanned...)

			if whole {
				assert.Empty(t, f.tc.listBooks())
			} else {
				assert.Len(t, f.tc.listFiles(), 1)
			}
			assert.ElementsMatch(t, before, dirNames(t, dir))
		})
	}
}

// Two Books at a library path's top level whose files share a name, as a
// split or an older Shisho leaves them, share a sidecar, so removing one
// Book's file leaves the sidecar to the other.
func TestScan_MissingRootFileKeepsASidecarAnotherBookShares(t *testing.T) {
	t.Parallel()
	f := newMetadataFileFixture(t, false)
	testgen.GenerateEPUB(t, f.libraryPath, "Story.epub", testgen.EPUBOptions{Title: "Alpha", Authors: []string{"Ann"}, HasCover: true})
	testgen.GeneratePDF(t, f.libraryPath, "Story.pdf", testgen.PDFOptions{})
	require.NoError(t, f.tc.runScan())
	splitIntoOwnBook(t, f, filepath.Join(f.libraryPath, "Story.pdf"))
	require.Len(t, f.tc.listBooks(), 2)
	shared := filepath.Join(f.libraryPath, "Story.metadata.json")
	require.FileExists(t, shared)

	require.NoError(t, os.Remove(filepath.Join(f.libraryPath, "Story.epub")))
	require.NoError(t, f.tc.runScan())

	require.Len(t, f.tc.listBooks(), 1)
	assert.FileExists(t, shared)
	assert.NoFileExists(t, filepath.Join(f.libraryPath, "Story.epub.metadata.json"))
}

// A cover another File still names stays when a File naming the same one
// goes, as after a rename Shisho recognized kept the File's old cover name
// and a new file took the old name.
func TestScan_MissingFileKeepsACoverAnotherFileNames(t *testing.T) {
	t.Parallel()
	f := newMetadataFileFixture(t, false)
	dir := testgen.CreateSubDir(t, f.libraryPath, "Pair")
	testgen.GenerateEPUB(t, dir, "A.epub", testgen.EPUBOptions{Title: "Pair", Authors: []string{"Pat"}, HasCover: true})
	testgen.GenerateEPUB(t, dir, "B.epub", testgen.EPUBOptions{Title: "Pair", Authors: []string{"Pat"}, HasCover: true})
	require.NoError(t, f.tc.runScan())
	gone := fileNamed(t, f.bookTitled(t, "Pair"), "B.epub")
	_, err := f.tc.db.NewUpdate().Model((*models.File)(nil)).Set("cover_image_filename = ?", "A.epub.cover.png").
		Where("id = ?", gone.ID).Exec(f.tc.ctx)
	require.NoError(t, err)

	require.NoError(t, os.Remove(filepath.Join(dir, "B.epub")))
	require.NoError(t, f.tc.runScan())

	assert.FileExists(t, filepath.Join(dir, "A.epub.cover.png"))
	assert.NoFileExists(t, filepath.Join(dir, "B.epub.metadata.json"))
}

// A File whose Book row is already gone, and whose file is gone from disk,
// takes its cover and sidecar when a library scan deletes its record.
func TestCleanupOrphanedFiles_MissingBookRowFileTakesItsCoverAndSidecar(t *testing.T) {
	t.Parallel()
	f := newMetadataFileFixture(t, false)
	dir := testgen.CreateSubDir(t, f.libraryPath, "Ghost")
	testgen.GenerateEPUB(t, dir, "ghost.epub", testgen.EPUBOptions{Title: "Ghost", Authors: []string{"Gus"}, HasCover: true})
	require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0o644))
	require.NoError(t, f.tc.runScan())
	book := f.bookTitled(t, "Ghost")
	existing := []*models.File{fileNamed(t, book, "ghost.epub")}
	_, err := f.tc.db.Exec("PRAGMA foreign_keys = OFF")
	require.NoError(t, err)
	_, err = f.tc.db.NewDelete().Model((*models.Book)(nil)).Where("id = ?", book.ID).Exec(f.tc.ctx)
	require.NoError(t, err)
	_, err = f.tc.db.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)
	require.NoError(t, os.Remove(filepath.Join(dir, "ghost.epub")))

	orphanCleanup(t, f.tc, existing)

	names := dirNames(t, dir)
	assert.NotContains(t, names, "ghost.epub.cover.png")
	assert.NotContains(t, names, "ghost.epub.metadata.json")
}

// A rescan that deletes a Book whose last main File and a supplement are
// both gone from disk takes the supplement's sidecar too.
func TestScan_RescanTakesAMissingSupplementsSidecar(t *testing.T) {
	t.Parallel()
	f := newMetadataFileFixture(t, false)
	dir := testgen.CreateSubDir(t, f.libraryPath, "Pair")
	testgen.GenerateEPUB(t, dir, "Gone.epub", testgen.EPUBOptions{Title: "Pair", Authors: []string{"Pat"}, HasCover: true})
	require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("mine"), 0o644))
	require.NoError(t, f.tc.runScan())
	book := f.bookTitled(t, "Pair")
	require.Equal(t, models.FileRoleSupplement, fileNamed(t, book, "notes.txt").FileRole)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.txt.metadata.json"), []byte(`{"version":1,"name":"notes"}`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "keep.txt.metadata.json"), []byte(`{"version":1,"name":"keep"}`), 0o644))

	require.NoError(t, os.Remove(filepath.Join(dir, "Gone.epub")))
	require.NoError(t, os.Remove(filepath.Join(dir, "notes.txt")))
	_, err := f.tc.worker.scanInternal(f.tc.ctx, ScanOptions{FileID: fileNamed(t, book, "Gone.epub").ID}, nil)
	require.NoError(t, err)

	assert.Empty(t, f.tc.listBooks())
	assert.ElementsMatch(t, []string{"keep.txt", "keep.txt.metadata.json"}, dirNames(t, dir))
}

// A File a scan recognizes at a new path, renamed or moved to another
// folder, takes its cover and sidecar along under its new name, so a new
// file given the old name gets a cover and sidecar of its own.
func TestScan_RecognizedMoveTakesItsCoverAndSidecar(t *testing.T) {
	t.Parallel()
	for _, toFolder := range []string{"", "Elsewhere"} {
		name := "renamed"
		if toFolder != "" {
			name = "moved to another folder"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newMetadataFileFixture(t, false)
			dir := testgen.CreateSubDir(t, f.libraryPath, "Pair")
			testgen.GenerateEPUB(t, dir, "Old.epub", testgen.EPUBOptions{Title: "Pair", Authors: []string{"Pat"}, HasCover: true})
			testgen.GenerateEPUB(t, dir, "Kept.epub", testgen.EPUBOptions{Title: "Pair", Authors: []string{"Pat"}, HasCover: true})
			require.NoError(t, f.tc.runScan())
			moved := fileNamed(t, f.bookTitled(t, "Pair"), "Old.epub")
			require.FileExists(t, filepath.Join(dir, "Old.epub.cover.png"))
			require.FileExists(t, filepath.Join(dir, "Old.epub.metadata.json"))
			fingerprintFiles(t, f, moved)

			newDir := dir
			if toFolder != "" {
				newDir = testgen.CreateSubDir(t, f.libraryPath, toFolder)
			}
			newPath := filepath.Join(newDir, "New.epub")
			require.NoError(t, os.Rename(filepath.Join(dir, "Old.epub"), newPath))
			require.NoError(t, f.tc.runScan())

			file := f.file(t, moved.ID)
			require.Equal(t, newPath, file.Filepath)
			require.NotNil(t, file.CoverImageFilename)
			assert.Equal(t, "New.epub.cover.png", *file.CoverImageFilename)
			assert.FileExists(t, filepath.Join(newDir, "New.epub.cover.png"))
			assert.FileExists(t, filepath.Join(newDir, "New.epub.metadata.json"))
			assert.NoFileExists(t, filepath.Join(dir, "Old.epub.cover.png"))
			assert.NoFileExists(t, filepath.Join(dir, "Old.epub.metadata.json"))
		})
	}
}

// A Book at a library path's top level keeps its sidecar beside its file,
// named after it without the extension. A rename a scan recognizes takes the
// sidecar to the new name, unless another file of the old name shares it.
func TestScan_RecognizedRootRenameTakesTheBookSidecar(t *testing.T) {
	t.Parallel()
	for _, shared := range []bool{false, true} {
		name := "alone"
		if shared {
			name = "shared with another Book"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newMetadataFileFixture(t, false)
			root := f.libraryPath
			testgen.GenerateEPUB(t, root, "Old.epub", testgen.EPUBOptions{Title: "Solo", Authors: []string{"Sam"}, HasCover: true})
			if shared {
				testgen.GeneratePDF(t, root, "Old.pdf", testgen.PDFOptions{})
			}
			require.NoError(t, f.tc.runScan())
			if shared {
				splitIntoOwnBook(t, f, filepath.Join(root, "Old.pdf"))
			}
			var moved *models.File
			for _, file := range f.tc.listFiles() {
				if filepath.Base(file.Filepath) == "Old.epub" {
					moved = file
				}
			}
			require.NotNil(t, moved)
			oldSidecar := filepath.Join(root, "Old.metadata.json")
			require.FileExists(t, oldSidecar)
			fingerprintFiles(t, f, moved)

			require.NoError(t, os.Rename(moved.Filepath, filepath.Join(root, "New.epub")))
			require.NoError(t, f.tc.runScan())

			require.Equal(t, filepath.Join(root, "New.epub"), f.file(t, moved.ID).Filepath)
			if shared {
				assert.FileExists(t, oldSidecar)
				return
			}
			assert.NoFileExists(t, oldSidecar)
			assert.FileExists(t, filepath.Join(root, "New.metadata.json"))
		})
	}
}

// fingerprintFiles records the SHA-256 of each File, as the hash-generation job
// does, so a scan can recognize it at a new path.
func fingerprintFiles(t *testing.T, f *metadataFileFixture, files ...*models.File) {
	t.Helper()
	for _, file := range files {
		hash, err := computeSHA256ForTest(file.Filepath)
		require.NoError(t, err)
		require.NoError(t, f.tc.fingerprintService.Insert(f.tc.ctx, file.ID, models.FingerprintAlgorithmSHA256, hash))
	}
}

// A Book with a folder names its sidecar after the folder. When a scan finds
// the Book's files in another folder and the Book follows them there, the
// sidecar takes the new folder's name, whether the folder was renamed or a
// file left a library path's top level for a folder of its own.
func TestScan_BookFollowingItsFilesTakesItsSidecar(t *testing.T) {
	t.Parallel()

	t.Run("folder renamed", func(t *testing.T) {
		t.Parallel()
		f := newMetadataFileFixture(t, false)
		dir := testgen.CreateSubDir(t, f.libraryPath, "Delta Book")
		testgen.GenerateEPUB(t, dir, "A.epub", testgen.EPUBOptions{Title: "Delta", Authors: []string{"Dee"}, HasCover: true})
		testgen.GenerateEPUB(t, dir, "B.epub", testgen.EPUBOptions{Title: "Delta", Authors: []string{"Dee"}, HasCover: true})
		require.NoError(t, f.tc.runScan())
		book := f.bookTitled(t, "Delta")
		require.FileExists(t, filepath.Join(dir, "Delta Book.metadata.json"))
		fingerprintFiles(t, f, book.Files...)

		renamed := filepath.Join(f.libraryPath, "Delta Renamed")
		require.NoError(t, os.Rename(dir, renamed))
		require.NoError(t, f.tc.runScan())

		require.Equal(t, renamed, f.book(t, book.ID).Filepath)
		assert.FileExists(t, filepath.Join(renamed, "Delta Renamed.metadata.json"))
		assert.NoFileExists(t, filepath.Join(renamed, "Delta Book.metadata.json"))
	})

	t.Run("top-level file moved into a folder", func(t *testing.T) {
		t.Parallel()
		f := newMetadataFileFixture(t, false)
		testgen.GenerateEPUB(t, f.libraryPath, "Solo.epub", testgen.EPUBOptions{Title: "Solo", Authors: []string{"Sam"}, HasCover: true})
		require.NoError(t, f.tc.runScan())
		book := f.bookTitled(t, "Solo")
		require.FileExists(t, filepath.Join(f.libraryPath, "Solo.metadata.json"))
		fingerprintFiles(t, f, book.Files...)

		folder := testgen.CreateSubDir(t, f.libraryPath, "Solo Folder")
		require.NoError(t, os.Rename(filepath.Join(f.libraryPath, "Solo.epub"), filepath.Join(folder, "Solo.epub")))
		require.NoError(t, f.tc.runScan())

		require.Equal(t, folder, f.book(t, book.ID).Filepath)
		assert.FileExists(t, filepath.Join(folder, "Solo Folder.metadata.json"))
		assert.NoFileExists(t, filepath.Join(folder, "Solo.metadata.json"))
		assert.NoFileExists(t, filepath.Join(f.libraryPath, "Solo.metadata.json"))
	})
}

// Files at a library path's top level that share a name without the
// extension are one Book in several formats, as the files of a Book folder
// are, whatever their metadata says, so they share one sidecar. A file added
// later joins the Book and keeps the Book's details.
func TestScan_TopLevelFilesSharingANameAreOneBook(t *testing.T) {
	t.Parallel()

	t.Run("in one scan", func(t *testing.T) {
		t.Parallel()
		f := newMetadataFileFixture(t, false)
		testgen.GenerateEPUB(t, f.libraryPath, "Story.epub", testgen.EPUBOptions{Title: "Alpha", Authors: []string{"Ann"}, HasCover: true})
		testgen.GeneratePDF(t, f.libraryPath, "Story.pdf", testgen.PDFOptions{})
		testgen.GenerateEPUB(t, f.libraryPath, "Other.epub", testgen.EPUBOptions{Title: "Beta", Authors: []string{"Bo"}, HasCover: true})
		require.NoError(t, f.tc.runScan())

		require.Len(t, f.tc.listBooks(), 2)
		assert.Len(t, f.bookTitled(t, "Beta").Files, 1)
		var storyBooks []int
		for _, file := range f.tc.listFiles() {
			if strings.HasPrefix(filepath.Base(file.Filepath), "Story.") {
				storyBooks = append(storyBooks, file.BookID)
			}
		}
		require.Len(t, storyBooks, 2)
		assert.Equal(t, storyBooks[0], storyBooks[1])
	})

	// A KePub's Book sidecar is named "Story.kepub", so it is a name of its
	// own here, as it is for the sidecar.
	t.Run("a KePub or a longer name is a name of its own", func(t *testing.T) {
		t.Parallel()
		f := newMetadataFileFixture(t, false)
		testgen.GenerateEPUB(t, f.libraryPath, "Story.epub", testgen.EPUBOptions{Title: "Alpha", Authors: []string{"Ann"}, HasCover: true})
		testgen.GenerateEPUB(t, f.libraryPath, "Story.kepub.epub", testgen.EPUBOptions{Title: "Alpha KePub", Authors: []string{"Ann"}, HasCover: true})
		testgen.GenerateEPUB(t, f.libraryPath, "Story.v2.epub", testgen.EPUBOptions{Title: "Gamma", Authors: []string{"Gil"}, HasCover: true})
		require.NoError(t, f.tc.runScan())

		bookOf := map[string]int{}
		for _, file := range f.tc.listFiles() {
			bookOf[filepath.Base(file.Filepath)] = file.BookID
		}
		require.Len(t, bookOf, 3)
		assert.NotEqual(t, bookOf["Story.epub"], bookOf["Story.kepub.epub"])
		assert.NotEqual(t, bookOf["Story.epub"], bookOf["Story.v2.epub"])
	})

	t.Run("added later", func(t *testing.T) {
		t.Parallel()
		f := newMetadataFileFixture(t, false)
		testgen.GenerateEPUB(t, f.libraryPath, "Story.epub", testgen.EPUBOptions{Title: "Alpha", Authors: []string{"Ann"}, HasCover: true})
		require.NoError(t, f.tc.runScan())
		book := f.bookTitled(t, "Alpha")

		testgen.GeneratePDF(t, f.libraryPath, "Story.pdf", testgen.PDFOptions{})
		require.NoError(t, f.tc.runScan())

		require.Len(t, f.tc.listBooks(), 1)
		joined := f.book(t, book.ID)
		assert.Len(t, joined.Files, 2)
		assert.Equal(t, "Alpha", joined.Title)
	})
}

// A File split out of a Book folder named after it is keyed by its file, so
// its sidecar is the folder's, and stays when the folder's Book goes.
func TestScan_MissingFolderBookKeepsASidecarASplitFileShares(t *testing.T) {
	t.Parallel()
	f := newMetadataFileFixture(t, false)
	dir := testgen.CreateSubDir(t, f.libraryPath, "T")
	testgen.GenerateEPUB(t, dir, "T.epub", testgen.EPUBOptions{Title: "Tee", Authors: []string{"Tam"}, HasCover: true})
	testgen.GeneratePDF(t, dir, "T.pdf", testgen.PDFOptions{})
	require.NoError(t, f.tc.runScan())
	splitIntoOwnBook(t, f, filepath.Join(dir, "T.pdf"))
	require.Len(t, f.tc.listBooks(), 2)
	shared := filepath.Join(dir, "T.metadata.json")
	require.FileExists(t, shared)

	require.NoError(t, os.Remove(filepath.Join(dir, "T.epub")))
	require.NoError(t, f.tc.runScan())

	require.Len(t, f.tc.listBooks(), 1)
	assert.FileExists(t, shared)
}

// A Book's sidecar named after one of its files follows that file's rename
// even when another of the Book's own files keeps the old name: the sidecar
// is the Book's alone.
func TestScan_RecognizedRenameTakesTheSidecarFromBesideTheBooksOtherFormat(t *testing.T) {
	t.Parallel()
	f := newMetadataFileFixture(t, false)
	root := f.libraryPath
	testgen.GenerateEPUB(t, root, "Story.epub", testgen.EPUBOptions{Title: "Alpha", Authors: []string{"Ann"}, HasCover: true})
	testgen.GeneratePDF(t, root, "Story.pdf", testgen.PDFOptions{})
	require.NoError(t, f.tc.runScan())
	book := f.bookTitled(t, "Alpha")
	require.Len(t, book.Files, 2)
	oldSidecar := filepath.Join(root, "Story.metadata.json")
	require.Equal(t, oldSidecar, sidecar.BookSidecarPathForBook(book))
	var anchor *models.File
	for _, file := range book.Files {
		if file.FileRole == models.FileRoleMain {
			anchor = file
			break
		}
	}
	fingerprintFiles(t, f, anchor)

	newPath := filepath.Join(root, "Novel"+filepath.Ext(anchor.Filepath))
	require.NoError(t, os.Rename(anchor.Filepath, newPath))
	require.NoError(t, f.tc.runScan())

	require.Equal(t, newPath, f.file(t, anchor.ID).Filepath)
	assert.NoFileExists(t, oldSidecar)
	assert.FileExists(t, sidecar.BookSidecarPathForBook(f.book(t, book.ID)))
}

// A top-level file moved into a folder of its own name takes the Book's
// sidecar into the folder: the folder is not another file of that name.
func TestScan_TopLevelFileMovedIntoAFolderOfItsNameTakesItsSidecar(t *testing.T) {
	t.Parallel()
	f := newMetadataFileFixture(t, false)
	testgen.GenerateEPUB(t, f.libraryPath, "Solo.epub", testgen.EPUBOptions{Title: "Solo", Authors: []string{"Sam"}, HasCover: true})
	require.NoError(t, f.tc.runScan())
	book := f.bookTitled(t, "Solo")
	require.FileExists(t, filepath.Join(f.libraryPath, "Solo.metadata.json"))
	fingerprintFiles(t, f, book.Files...)

	folder := testgen.CreateSubDir(t, f.libraryPath, "Solo")
	require.NoError(t, os.Rename(filepath.Join(f.libraryPath, "Solo.epub"), filepath.Join(folder, "Solo.epub")))
	require.NoError(t, f.tc.runScan())

	assert.NoFileExists(t, filepath.Join(f.libraryPath, "Solo.metadata.json"))
	assert.FileExists(t, filepath.Join(folder, "Solo.metadata.json"))
}

// A new file doesn't join the Book of a file of its name that is no longer
// on disk: that Book is about to go, and its details aren't the new file's.
func TestScan_TopLevelFileDoesNotJoinTheBookOfARemovedFileOfItsName(t *testing.T) {
	t.Parallel()
	f := newMetadataFileFixture(t, false)
	testgen.GenerateEPUB(t, f.libraryPath, "Story.epub", testgen.EPUBOptions{Title: "Alpha", Authors: []string{"Ann"}, HasCover: true})
	require.NoError(t, f.tc.runScan())
	old := f.bookTitled(t, "Alpha")

	require.NoError(t, os.Remove(filepath.Join(f.libraryPath, "Story.epub")))
	testgen.GeneratePDF(t, f.libraryPath, "Story.pdf", testgen.PDFOptions{})
	require.NoError(t, f.tc.runScan())

	files := f.tc.listFiles()
	require.Len(t, files, 1)
	assert.NotEqual(t, old.ID, files[0].BookID)
}

// A Book found at a copy of its file, the original still on disk, leaves the
// sidecar of the original's folder where it is.
func TestMoveBookSidecarAfterMove_LeavesTheSidecarOfAFileStillOnDisk(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	root := t.TempDir()
	oldDir, newDir := filepath.Join(root, "A"), filepath.Join(root, "B")
	require.NoError(t, os.MkdirAll(oldDir, 0o755))
	require.NoError(t, os.MkdirAll(newDir, 0o755))
	oldFile := filepath.Join(oldDir, "A.epub")
	require.NoError(t, os.WriteFile(oldFile, []byte("book"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(newDir, "A.epub"), []byte("book"), 0o644))
	oldSidecar := filepath.Join(oldDir, "A.metadata.json")
	require.NoError(t, os.WriteFile(oldSidecar, []byte(`{"version":1}`), 0o644))
	book := &models.Book{ID: 1, Filepath: newDir}

	tc.worker.moveBookSidecarAfterMove(tc.ctx, book, oldDir, oldFile, false)

	assert.FileExists(t, oldSidecar)
	assert.NoFileExists(t, filepath.Join(newDir, "B.metadata.json"))
}
