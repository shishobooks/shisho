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

// upgradedLibrary is a library scanned before EPUBs were checked for DRM:
// a DRM-protected EPUB was imported, and every EPUB main File awaits the
// check, as the migration leaves them.
type upgradedLibrary struct {
	locked, open               string
	openDir                    string
	lockedCover, lockedSidecar string
}

func setUpUpgradedLibrary(tc *testContext) upgradedLibrary {
	t := tc.t
	t.Helper()
	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	lockedDir := testgen.CreateSubDir(t, libraryPath, "Locked")
	openDir := testgen.CreateSubDir(t, libraryPath, "Open")
	lib := upgradedLibrary{
		openDir: openDir,
		locked:  testgen.GenerateEPUB(t, lockedDir, "book.epub", testgen.EPUBOptions{Title: "Locked", HasCover: true}),
		open:    testgen.GenerateEPUB(t, openDir, "book.epub", testgen.EPUBOptions{Title: "Open"}),
	}
	require.NoError(t, tc.runScan())
	require.Len(t, tc.listBooks(), 2)
	lib.lockedCover = covers.FileCoverPath(tc.fileByPath(lib.locked))
	require.FileExists(t, lib.lockedCover)
	lib.lockedSidecar = sidecar.FileSidecarPath(lib.locked)
	require.FileExists(t, lib.lockedSidecar)

	// Earlier versions imported it as it is.
	testgen.GenerateEPUB(t, lockedDir, "book.epub", testgen.EPUBOptions{Title: "Locked", HasCover: true, ExtraEntries: adobeDRM})
	tc.markUnchanged(lib.locked)

	_, err := tc.db.NewUpdate().Table("files").Set("drm_check_pending = TRUE").
		Where("file_role = ?", models.FileRoleMain).
		Where("file_type = ?", models.FileTypeEPUB).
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

func TestProcessScanJob_DRMProtectedEPUBImportedBeforeTheCheckIsRemoved(t *testing.T) {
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

	warnings := warningsFor(logs, lib.locked)
	require.NotEmpty(t, warnings)
	assert.Equal(t, "skipped DRM-protected file", warnings[0].Message)
	assert.FileExists(t, lib.locked, "the DRM-protected file itself is left alone")
	books := tc.listBooks()
	require.Len(t, books, 1, "the DRM-protected File's Book is gone")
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

// A File the check can't read is named and checked again by the next scan,
// and its Book stays.
func TestProcessScanJob_DRMCheckThatFailsIsTriedAgain(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	lib := setUpUpgradedLibrary(tc)
	require.NoError(t, os.WriteFile(lib.open, []byte("not a zip"), 0o600))
	tc.markUnchanged(lib.open)

	for range 2 {
		logs := tc.runScanWithJob()
		warnings := warningsFor(logs, lib.open)
		require.Len(t, warnings, 1)
		assert.Equal(t, "could not check file for DRM", warnings[0].Message)
		assert.True(t, tc.fileByPath(lib.open).DRMCheckPending)
	}
	assert.Len(t, tc.listBooks(), 1, "only the DRM-protected EPUB's Book is gone")
}

// A rescan of one path outside a full scan, as the monitor runs, checks a
// File that awaits the check too.
func TestScanFileByPath_UnchangedDRMFileAwaitingTheCheckIsRemoved(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	lib := setUpUpgradedLibrary(tc)
	locked := tc.fileByPath(lib.locked)

	result, err := tc.worker.scanInternal(tc.ctx, ScanOptions{FilePath: lib.locked, LibraryID: locked.LibraryID}, nil)
	require.NoError(t, err)
	assert.True(t, result.FileDeleted)
	assert.True(t, result.BookDeleted)
	assert.Len(t, tc.listFiles(), 1)
}

// A parse that finds a File DRM-free checks it, so a File awaiting the
// check that changed on disk isn't checked again.
func TestProcessScanJob_ParsedFileNoLongerAwaitsTheDRMCheck(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	lib := setUpUpgradedLibrary(tc)
	testgen.GenerateEPUB(t, lib.openDir, "book.epub", testgen.EPUBOptions{Title: "Open", HasCover: true})
	later := time.Now().Add(time.Hour)
	require.NoError(t, os.Chtimes(lib.open, later, later))

	tc.runScanWithJob()

	assert.False(t, tc.fileByPath(lib.open).DRMCheckPending)
}

// A PDF with a store's security handler never parsed before, so one in a
// library replaced an imported PDF, and its record kept a scan error and
// the old size and mtime. The first scan parses it again and removes it.
func TestProcessScanJob_PDFReplacedByDRMCopyIsRemoved(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Locked PDF")
	path := testgen.GeneratePDF(t, dir, "book.pdf", testgen.PDFOptions{})
	require.NoError(t, tc.runScan())
	file := tc.fileByPath(path)
	sidecarPath := sidecar.FileSidecarPath(path)
	require.FileExists(t, sidecarPath)

	testgen.GeneratePDF(t, dir, "book.pdf", testgen.PDFOptions{SecurityHandler: storeHandler})
	later := time.Now().Add(time.Hour)
	require.NoError(t, os.Chtimes(path, later, later))
	_, err := tc.db.NewUpdate().Table("files").
		Set("scan_error = 'failed to read PDF: unsupported encryption feature: filter EBX_HANDLER'").
		Where("id = ?", file.ID).Exec(tc.ctx)
	require.NoError(t, err)

	logs := tc.runScanWithJob()

	assert.Empty(t, tc.listFiles())
	assert.Empty(t, tc.listBooks())
	assert.NoFileExists(t, sidecarPath)
	warnings := warningsFor(logs, path)
	require.NotEmpty(t, warnings)
	assert.Equal(t, "skipped DRM-protected file", warnings[0].Message)
}

// markDRMCheckPending leaves path's File awaiting the DRM check, as the
// migration does.
func (tc *testContext) markDRMCheckPending(path string) {
	tc.t.Helper()
	_, err := tc.db.NewUpdate().Table("files").Set("drm_check_pending = TRUE").Where("filepath = ?", path).Exec(tc.ctx)
	require.NoError(tc.t, err)
}

// An earlier version could leave a DRM-protected PDF in a library unparsed,
// as a supplement it later promoted. The first scan removes it.
func TestProcessScanJob_DRMProtectedPDFImportedBeforeTheCheckIsRemoved(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Locked PDF")
	path := testgen.GeneratePDF(t, dir, "book.pdf", testgen.PDFOptions{})
	require.NoError(t, tc.runScan())
	sidecarPath := sidecar.FileSidecarPath(path)
	require.FileExists(t, sidecarPath)
	testgen.GeneratePDF(t, dir, "book.pdf", testgen.PDFOptions{SecurityHandler: storeHandler})
	tc.markUnchanged(path)
	tc.markDRMCheckPending(path)

	logs := tc.runScanWithJob()

	assert.Empty(t, tc.listFiles())
	assert.Empty(t, tc.listBooks())
	assert.NoFileExists(t, sidecarPath)
	warnings := warningsFor(logs, path)
	require.NotEmpty(t, warnings)
	assert.Equal(t, "skipped DRM-protected file", warnings[0].Message)
}

// A PDF the standard handler encrypts to restrict permissions is not
// DRM-protected: the check leaves it as it was.
func TestProcessScanJob_PermissionRestrictedPDFPassesTheDRMCheck(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	path := testgen.GeneratePDF(t, testgen.CreateSubDir(t, libraryPath, "Restricted"), "book.pdf", testgen.PDFOptions{OwnerPassword: "owner"})
	require.NoError(t, tc.runScan())
	before := tc.fileByPath(path)
	require.NoError(t, tc.fingerprintService.Insert(tc.ctx, before.ID, models.FingerprintAlgorithmSHA256, "hash"))
	_, err := tc.db.NewUpdate().Table("books").Set("title = 'Edited'").Where("id = ?", before.BookID).Exec(tc.ctx)
	require.NoError(t, err)
	tc.markDRMCheckPending(path)

	logs := tc.runScanWithJob()

	assert.Empty(t, warningsFor(logs, path))
	books := tc.listBooks()
	require.Len(t, books, 1)
	assert.Equal(t, "Edited", books[0].Title, "the File is not read again")
	after := tc.fileByPath(path)
	assert.Equal(t, before.UpdatedAt, after.UpdatedAt)
	assert.False(t, after.DRMCheckPending)
	count, err := tc.fingerprintService.CountForFile(tc.ctx, after.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, count)
}
