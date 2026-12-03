package worker

import (
	"os"
	"testing"
	"time"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/covers"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/sidecar"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// adobeDRM makes a generated EPUB declare Adobe DRM.
var adobeDRM = map[string]string{"META-INF/rights.xml": "<rights/>"}

// storeHandler is a security handler a store's DRM names in a PDF.
const storeHandler = "EBX_HANDLER"

func TestProcessScanJob_DRMProtectedEPUBAndPDFAreSkipped(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	epubPath := testgen.GenerateEPUB(t, testgen.CreateSubDir(t, libraryPath, "Locked EPUB"), "book.epub", testgen.EPUBOptions{
		Title: "Locked EPUB", ExtraEntries: adobeDRM,
	})
	pdfPath := testgen.GeneratePDF(t, testgen.CreateSubDir(t, libraryPath, "Locked PDF"), "book.pdf", testgen.PDFOptions{
		SecurityHandler: storeHandler,
	})

	logs := tc.runScanWithJob()

	assert.Empty(t, tc.listBooks())
	assert.Empty(t, tc.listFiles())
	for _, path := range []string{epubPath, pdfPath} {
		warnings := warningsFor(logs, path)
		require.Len(t, warnings, 1, path)
		assert.Equal(t, "skipped DRM-protected file", warnings[0].Message)
	}
}

func TestProcessScanJob_EPUBReplacedByDRMCopyIsRemoved(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Covered")
	path := testgen.GenerateEPUB(t, dir, "book.epub", testgen.EPUBOptions{Title: "Covered", HasCover: true})
	require.NoError(t, tc.runScan())
	files := tc.listFiles()
	require.Len(t, files, 1, "precondition: the DRM-free EPUB was imported")
	coverPath := covers.FileCoverPath(files[0])
	require.FileExists(t, coverPath)
	sidecarPath := sidecar.FileSidecarPath(path)
	require.FileExists(t, sidecarPath)

	testgen.GenerateEPUB(t, dir, "book.epub", testgen.EPUBOptions{Title: "Covered", HasCover: true, ExtraEntries: adobeDRM})
	later := time.Now().Add(time.Hour)
	require.NoError(t, os.Chtimes(path, later, later))

	logs := tc.runScanWithJob()

	assert.Empty(t, tc.listFiles())
	assert.Empty(t, tc.listBooks())
	assert.NoFileExists(t, coverPath)
	assert.NoFileExists(t, sidecarPath)
	assert.FileExists(t, path, "the DRM-protected file itself is left alone")
	warnings := warningsFor(logs, path)
	require.NotEmpty(t, warnings)
	assert.Equal(t, "skipped DRM-protected file", warnings[0].Message)
}

// upgradedLibrary is a library scanned before EPUBs and PDFs were checked
// for DRM: a DRM-protected EPUB and PDF were imported, and every EPUB and
// PDF main File awaits the check, as the migration leaves them.
type upgradedLibrary struct {
	lockedEPUB, lockedPDF, open string
	openDir                     string
	lockedCover, lockedSidecar  string
}

func setUpUpgradedLibrary(tc *testContext) upgradedLibrary {
	t := tc.t
	t.Helper()
	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	lockedDir := testgen.CreateSubDir(t, libraryPath, "Locked EPUB")
	lockedPDFDir := testgen.CreateSubDir(t, libraryPath, "Locked PDF")
	openDir := testgen.CreateSubDir(t, libraryPath, "Open")
	lib := upgradedLibrary{
		openDir:    openDir,
		lockedEPUB: testgen.GenerateEPUB(t, lockedDir, "book.epub", testgen.EPUBOptions{Title: "Locked EPUB", HasCover: true}),
		lockedPDF:  testgen.GeneratePDF(t, lockedPDFDir, "book.pdf", testgen.PDFOptions{}),
		open:       testgen.GenerateEPUB(t, openDir, "book.epub", testgen.EPUBOptions{Title: "Open"}),
	}
	require.NoError(t, tc.runScan())
	require.Len(t, tc.listBooks(), 3)
	lib.lockedCover = covers.FileCoverPath(tc.fileByPath(lib.lockedEPUB))
	require.FileExists(t, lib.lockedCover)
	lib.lockedSidecar = sidecar.FileSidecarPath(lib.lockedEPUB)
	require.FileExists(t, lib.lockedSidecar)

	// Earlier versions imported these as they are.
	testgen.GenerateEPUB(t, lockedDir, "book.epub", testgen.EPUBOptions{Title: "Locked EPUB", HasCover: true, ExtraEntries: adobeDRM})
	testgen.GeneratePDF(t, lockedPDFDir, "book.pdf", testgen.PDFOptions{SecurityHandler: storeHandler})
	tc.markUnchanged(lib.lockedEPUB)
	tc.markUnchanged(lib.lockedPDF)

	_, err := tc.db.NewUpdate().Table("files").Set("drm_check_pending = TRUE").
		Where("file_role = ?", models.FileRoleMain).
		Where("file_type IN (?, ?)", models.FileTypeEPUB, models.FileTypePDF).
		Exec(tc.ctx)
	require.NoError(t, err)
	return lib
}

// markUnchanged records path's size and modification time as its File's,
// so a scan finds it unchanged on disk.
func (tc *testContext) markUnchanged(path string) {
	tc.t.Helper()
	stat, err := os.Stat(path)
	require.NoError(tc.t, err)
	_, err = tc.db.NewUpdate().Table("files").
		Set("filesize_bytes = ?", stat.Size()).
		Set("file_modified_at = ?", stat.ModTime()).
		Where("filepath = ?", path).
		Exec(tc.ctx)
	require.NoError(tc.t, err)
}

func TestProcessScanJob_DRMFilesImportedBeforeTheCheckAreRemoved(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	lib := setUpUpgradedLibrary(tc)

	open := tc.fileByPath(lib.open)
	require.NoError(t, tc.fingerprintService.Insert(tc.ctx, open.ID, models.FingerprintAlgorithmSHA256, "hash"))
	// A title the scan would put back from the file if it read it again.
	_, err := tc.db.NewUpdate().Table("books").Set("title = 'Edited'").Where("id = ?", open.BookID).Exec(tc.ctx)
	require.NoError(t, err)
	open = tc.fileByPath(lib.open)

	logs := tc.runScanWithJob()

	for _, path := range []string{lib.lockedEPUB, lib.lockedPDF} {
		warnings := warningsFor(logs, path)
		require.NotEmpty(t, warnings, path)
		assert.Equal(t, "skipped DRM-protected file", warnings[0].Message)
		assert.FileExists(t, path, "the DRM-protected file itself is left alone")
	}
	books := tc.listBooks()
	require.Len(t, books, 1, "the DRM-protected Files' Books are gone")
	assert.Equal(t, "Edited", books[0].Title, "the DRM-free File is not read again")
	assert.NoFileExists(t, lib.lockedCover)
	assert.NoFileExists(t, lib.lockedSidecar)

	files := tc.listFiles()
	require.Len(t, files, 1)
	after := files[0]
	assert.Equal(t, open.UpdatedAt, after.UpdatedAt, "the DRM-free File is not written")
	assert.False(t, after.DRMCheckPending, "the DRM-free File is checked once")
	count, err := tc.fingerprintService.CountForFile(tc.ctx, after.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, count, "the DRM-free File keeps its fingerprint")
	assert.Empty(t, warningsFor(logs, lib.open))
}

// Once checked, an unchanged File is skipped as before: made DRM-protected
// without a change the scan can see, it stays.
func TestProcessScanJob_ScanAfterTheDRMCheckSkipsUnchangedFiles(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	lib := setUpUpgradedLibrary(tc)
	tc.runScanWithJob()
	require.Len(t, tc.listBooks(), 1)

	testgen.GenerateEPUB(t, lib.openDir, "book.epub", testgen.EPUBOptions{Title: "Open", ExtraEntries: adobeDRM})
	tc.markUnchanged(lib.open)

	logs := tc.runScanWithJob()

	assert.Len(t, tc.listBooks(), 1)
	assert.Empty(t, warningsFor(logs, lib.open))
}

// A rescan of one path outside a full scan, as the monitor runs, checks a
// File that awaits the check too.
func TestScanFileByPath_UnchangedDRMFileAwaitingTheCheckIsRemoved(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	lib := setUpUpgradedLibrary(tc)
	lockedPDF := tc.fileByPath(lib.lockedPDF)

	result, err := tc.worker.scanInternal(tc.ctx, ScanOptions{FilePath: lib.lockedPDF, LibraryID: lockedPDF.LibraryID}, nil)
	require.NoError(t, err)
	assert.True(t, result.FileDeleted)
	assert.True(t, result.BookDeleted)
	assert.Len(t, tc.listFiles(), 2)
}
