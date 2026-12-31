package uploads_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/robinjoseph08/golib/logger"
	"github.com/segmentio/encoding/json"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/config"
	"github.com/shishobooks/shisho/pkg/joblogs"
	"github.com/shishobooks/shisho/pkg/jobs"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/plugins"
	"github.com/shishobooks/shisho/pkg/server"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/shishobooks/shisho/pkg/uploads"
	"github.com/shishobooks/shisho/pkg/worker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// These tests drive Uploads through the server's real routes, with real
// files sent over tus, a real worker reading and importing them, and the
// files checked on disk.

type fixture struct {
	t       *testing.T
	ctx     context.Context
	db      *bun.DB
	cfg     *config.Config
	w       *worker.Worker
	handler http.Handler
	authSvc *auth.Service
	plugins *plugins.Service
	pm      *plugins.Manager
	// pluginDir and dataDir are the plugin manager's, when it has one.
	pluginDir string
	dataDir   string
	lib       *models.Library
	libDir    string
	user      *models.User
}

type fixtureOptions struct {
	notOrganized bool
	uploadDir    string
	// uploadDirInCache, when set, puts upload_dir at this path in cache_dir.
	uploadDirInCache string
	// plugins gives the worker a plugin manager, for input converters.
	plugins bool
}

func newFixture(t *testing.T, opts fixtureOptions) *fixture {
	t.Helper()
	ctx := logger.New().WithContext(context.Background())
	db := testdb.NewShared(t)
	cfg := config.NewForTest()
	cfg.TestMode = false
	cfg.CacheDir = t.TempDir()
	cfg.UploadDir = opts.uploadDir
	if opts.uploadDirInCache != "" {
		cfg.UploadDir = filepath.Join(cfg.CacheDir, opts.uploadDirInCache)
	}
	f := &fixture{t: t, ctx: ctx, db: db, cfg: cfg, libDir: t.TempDir()}
	if opts.plugins {
		f.pluginDir, f.dataDir = t.TempDir(), t.TempDir()
		f.plugins = plugins.NewService(db)
		f.pm = plugins.NewManager(f.plugins, f.pluginDir, f.dataDir)
	}
	f.lib = &models.Library{
		Name:                  "Books",
		CoverAspectRatio:      "book",
		OrganizeFileStructure: !opts.notOrganized,
		LibraryPaths:          []*models.LibraryPath{{Filepath: f.libDir}},
	}
	require.NoError(t, libraries.NewService(db).CreateLibrary(ctx, f.lib))
	f.user = f.insertUser("librarian", models.RoleLibrarian, nil)
	f.start()
	return f
}

// start builds a server and worker on the fixture's database, as Shisho
// starting does.
func (f *fixture) start() {
	f.t.Helper()
	f.w = worker.New(f.cfg, f.db, f.plugins, f.pm, nil, nil, nil, nil)
	srv, err := server.New(f.cfg, f.db, f.w, f.plugins, f.pm, nil, nil, nil, nil, nil)
	require.NoError(f.t, err)
	f.handler = srv.Handler
	f.authSvc = auth.NewService(f.db, f.cfg.JWTSecret, f.cfg.SessionDuration())
	service := f.w.Uploads()
	f.t.Cleanup(service.Close)
}

func (f *fixture) service() *uploads.Service { return f.w.Uploads() }

func (f *fixture) insertUser(name, role string, libraryID *int) *models.User {
	f.t.Helper()
	var roleID int
	require.NoError(f.t, f.db.NewRaw("SELECT id FROM roles WHERE name = ?", role).Scan(f.ctx, &roleID))
	user := &models.User{Username: name, PasswordHash: "unused", RoleID: roleID, IsActive: true}
	_, err := f.db.NewInsert().Model(user).Exec(f.ctx)
	require.NoError(f.t, err)
	_, err = f.db.NewInsert().Model(&models.UserLibraryAccess{UserID: user.ID, LibraryID: libraryID}).Exec(f.ctx)
	require.NoError(f.t, err)
	return user
}

func (f *fixture) request(user *models.User, method, path string, body []byte, headers map[string]string) *httptest.ResponseRecorder {
	f.t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if body != nil && headers[echo.HeaderContentType] == "" {
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	token, err := f.authSvc.GenerateToken(user)
	require.NoError(f.t, err)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	return rec
}

func (f *fixture) do(user *models.User, method, path string, body any) *httptest.ResponseRecorder {
	f.t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		require.NoError(f.t, err)
	}
	return f.request(user, method, path, raw, nil)
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &v), rec.Body.String())
	return v
}

// source is a file on the user's computer, chosen in folder.
type source struct {
	path   string
	folder string
}

// create starts an Upload of sources as the fixture's user.
func (f *fixture) create(sources ...source) uploads.UploadResponse {
	f.t.Helper()
	payload := uploads.CreateUploadPayload{LibraryID: &f.lib.ID}
	for _, s := range sources {
		info, err := os.Stat(s.path)
		require.NoError(f.t, err)
		payload.Files = append(payload.Files, uploads.CreateUploadFile{Name: filepath.Base(s.path), Folder: s.folder, Size: info.Size()})
	}
	rec := f.do(f.user, http.MethodPost, "/api/uploads", payload)
	require.Equal(f.t, http.StatusCreated, rec.Code, rec.Body.String())
	return decode[uploads.UploadResponse](f.t, rec)
}

func (f *fixture) current() uploads.UploadResponse {
	f.t.Helper()
	rec := f.do(f.user, http.MethodGet, "/api/uploads/current", nil)
	require.Equal(f.t, http.StatusOK, rec.Code, rec.Body.String())
	return decode[uploads.UploadResponse](f.t, rec)
}

// file is the Upload's file named name.
func file(t *testing.T, resp uploads.UploadResponse, name string) uploads.UploadFileResponse {
	t.Helper()
	for _, f := range resp.Files {
		if f.Name == name {
			return f
		}
	}
	t.Fatalf("no file %q in the upload", name)
	return uploads.UploadFileResponse{}
}

// book is the Upload's Book titled title.
func book(t *testing.T, resp uploads.UploadResponse, title string) uploads.UploadBookResponse {
	t.Helper()
	for _, b := range resp.Books {
		if b.Title == title {
			return b
		}
	}
	t.Fatalf("no book %q in the upload", title)
	return uploads.UploadBookResponse{}
}

func (f *fixture) startTransfer(fileID int) *httptest.ResponseRecorder {
	f.t.Helper()
	return f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/files/%d/transfer", fileID), nil)
}

// offset asks the server how much of a file has arrived, as tus does.
func (f *fixture) offset(storageID string) int64 {
	f.t.Helper()
	rec := f.request(f.user, http.MethodHead, uploads.TransferBasePath+storageID, nil, map[string]string{"Tus-Resumable": "1.0.0"})
	require.Equal(f.t, http.StatusOK, rec.Code, rec.Body.String())
	n, err := strconv.ParseInt(rec.Header().Get("Upload-Offset"), 10, 64)
	require.NoError(f.t, err)
	return n
}

// sendPiece sends data at offset, as tus does.
func (f *fixture) sendPiece(storageID string, offset int64, data []byte) *httptest.ResponseRecorder {
	f.t.Helper()
	return f.request(f.user, http.MethodPatch, uploads.TransferBasePath+storageID, data, map[string]string{
		"Tus-Resumable":        "1.0.0",
		"Upload-Offset":        strconv.FormatInt(offset, 10),
		echo.HeaderContentType: "application/offset+octet-stream",
	})
}

// send sends what's left of a file from path in pieces of size piece.
func (f *fixture) send(fileResp uploads.UploadFileResponse, path string, piece int) {
	f.t.Helper()
	rec := f.startTransfer(fileResp.ID)
	require.Equal(f.t, http.StatusNoContent, rec.Code, rec.Body.String())
	data, err := os.ReadFile(path)
	require.NoError(f.t, err)
	for offset := f.offset(fileResp.StorageID); offset < int64(len(data)); {
		end := min(offset+int64(piece), int64(len(data)))
		rec := f.sendPiece(fileResp.StorageID, offset, data[offset:end])
		require.Equal(f.t, http.StatusNoContent, rec.Code, rec.Body.String())
		offset = end
	}
}

// sendAll sends every file waiting to arrive and waits for them to be
// checked.
func (f *fixture) sendAll(resp uploads.UploadResponse, sources ...source) uploads.UploadResponse {
	f.t.Helper()
	for _, s := range sources {
		fr := file(f.t, resp, filepath.Base(s.path))
		// Files of one name are told apart by their folders.
		for _, other := range resp.Files {
			if other.Name == fr.Name && other.Folder == s.folder {
				fr = other
			}
		}
		if fr.Status == models.UploadFileStatusWaiting {
			f.send(fr, s.path, 4096)
		}
	}
	f.service().Wait()
	return f.current()
}

// at is the payload for a change made against resp.
func at(resp uploads.UploadResponse) uploads.ChangePayload {
	return uploads.ChangePayload{UploadID: resp.ID, Revision: resp.Revision}
}

// add adds every Book ready and waits for them.
func (f *fixture) add() uploads.UploadResponse {
	f.t.Helper()
	rec := f.do(f.user, http.MethodPost, "/api/uploads/current/add", at(f.current()))
	require.Equal(f.t, http.StatusOK, rec.Code, rec.Body.String())
	f.service().Wait()
	return f.current()
}

func (f *fixture) libraryBooks() []*models.Book {
	f.t.Helper()
	var books []*models.Book
	require.NoError(f.t, f.db.NewSelect().Model(&books).Relation("Files").Order("b.id").Scan(f.ctx))
	return books
}

// heldFiles are the names in upload_dir.
func (f *fixture) heldFiles() []string {
	f.t.Helper()
	entries, err := os.ReadDir(f.cfg.UploadDirectory())
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(f.t, err)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// treeOf lists every file under dir, relative to it, except sidecars.
func treeOf(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	require.NoError(t, filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Shisho writes a sidecar beside every Book and File it imports.
		if !d.IsDir() && !strings.HasSuffix(path, ".metadata.json") {
			rel, _ := filepath.Rel(dir, path)
			out = append(out, rel)
		}
		return nil
	}))
	return out
}

const drmEncryption = `<?xml version="1.0"?>
<encryption xmlns="urn:oasis:names:tc:opendocument:xmlns:container" xmlns:enc="http://www.w3.org/2001/04/xmlenc#">
  <enc:EncryptedData>
    <enc:EncryptionMethod Algorithm="http://www.w3.org/2001/04/xmlenc#aes128-cbc"/>
    <enc:CipherData><enc:CipherReference URI="OEBPS/chapter1.xhtml"/></enc:CipherData>
  </enc:EncryptedData>
</encryption>`

func writeFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

func TestUpload_AddsEbooksAndComicsGroupedByBook(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	// Something of the operator's in upload_dir, which Shisho never deletes.
	require.NoError(t, os.MkdirAll(f.cfg.UploadDirectory(), 0o755))
	writeFile(t, f.cfg.UploadDirectory(), "keep.txt", "not Shisho's")

	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}}), folder: "Sci-fi/Herbert"},
		// The same title in another format, in another folder: grouped by
		// title and author, not by folder.
		{path: testgen.GeneratePDF(t, src, "Dune.pdf", testgen.PDFOptions{}), folder: "Downloads"},
		{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}}), folder: "Sci-fi/Herbert"},
		{path: testgen.GenerateCBZ(t, src, "Saga v01.cbz", testgen.CBZOptions{Title: "Saga", Writer: "Brian K. Vaughan", HasComicInfo: true})},
		{path: testgen.GenerateEPUB(t, src, "Locked.epub", testgen.EPUBOptions{Title: "Locked", ExtraEntries: map[string]string{"META-INF/encryption.xml": drmEncryption}})},
		{path: writeFile(t, src, "Broken.epub", "this is not a zip")},
		{path: writeFile(t, src, "Old.lit", "a LIT file")},
		{path: writeFile(t, src, ".DS_Store", "hidden")},
		{path: writeFile(t, src, "Dune.epub.metadata.json", "{}")},
	}
	resp := f.create(sources...)
	names := []string{}
	for _, fr := range resp.Files {
		names = append(names, fr.Name)
	}
	assert.NotContains(t, names, ".DS_Store")
	assert.NotContains(t, names, "Dune.epub.metadata.json")
	// Sent, since it could be a supplement or a converter's.
	assert.Equal(t, models.UploadFileStatusWaiting, file(t, resp, "Old.lit").Status)

	resp = f.sendAll(resp, sources[:7]...)
	// Alone, with no Book's folder to join and no converter.
	assert.Equal(t, models.UploadFileProblemUnsupported, *file(t, resp, "Old.lit").Problem)
	assert.Equal(t, models.UploadFileProblemDRM, *file(t, resp, "Locked.epub").Problem)
	assert.Equal(t, models.UploadFileProblemDamaged, *file(t, resp, "Broken.epub").Problem)
	require.Len(t, resp.Books, 3)
	dune := book(t, resp, "Dune")
	assert.Equal(t, []string{"Frank Herbert"}, []string(dune.Authors))
	assert.Equal(t, dune.ID, *file(t, resp, "Dune.pdf").UploadBookID)
	assert.Equal(t, dune.ID, *file(t, resp, "Dune.epub").UploadBookID)
	assert.Equal(t, f.lib.ID, *dune.LibraryID)

	resp = f.add()
	for _, b := range resp.Books {
		assert.Equal(t, models.UploadBookStatusAdded, b.Status, b.Title)
		assert.NotNil(t, b.BookID)
	}
	books := f.libraryBooks()
	require.Len(t, books, 3)
	byTitle := map[string]*models.Book{}
	for _, b := range books {
		byTitle[b.Title] = b
	}
	require.Contains(t, byTitle, "Dune")
	assert.Len(t, byTitle["Dune"].Files, 2)
	tree := treeOf(t, f.libDir)
	assert.Contains(t, tree, filepath.Join("[Frank Herbert] Dune", "Dune.epub"))
	assert.Contains(t, tree, filepath.Join("[Frank Herbert] Dune", "Dune.pdf"))
	assert.Contains(t, tree, filepath.Join("[William Gibson] Neuromancer", "Neuromancer.epub"))
	for _, path := range tree {
		assert.NotContains(t, path, ".shisho-upload")
	}

	// Search finds them as it finds Books a Scan imports.
	var indexed struct {
		Title    string `bun:"title"`
		Filepath string `bun:"filepath"`
	}
	require.NoError(t, f.db.NewRaw("SELECT title, filepath FROM books_fts WHERE book_id = ?", byTitle["Dune"].ID).Scan(f.ctx, &indexed))
	assert.Equal(t, "Dune", indexed.Title)
	assert.Equal(t, byTitle["Dune"].Filepath, indexed.Filepath)
	var authors int
	require.NoError(t, f.db.NewRaw("SELECT count(*) FROM persons_fts WHERE name = ?", "Frank Herbert").Scan(f.ctx, &authors))
	assert.Equal(t, 1, authors)

	rec := f.do(f.user, http.MethodPost, "/api/uploads/current/finish", at(f.current()))
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	rec = f.do(f.user, http.MethodGet, "/api/uploads/current", nil)
	assert.Equal(t, http.StatusNoContent, rec.Code)
	// The record of what was added stays.
	var records []*models.Upload
	require.NoError(t, f.db.NewSelect().Model(&records).Scan(f.ctx))
	require.Len(t, records, 1)
	assert.Equal(t, models.UploadStatusFinished, records[0].Status)
	count, err := f.db.NewSelect().Model((*models.UploadFile)(nil)).Count(f.ctx)
	require.NoError(t, err)
	assert.Equal(t, 4, int(count))
	assert.Equal(t, []string{"keep.txt"}, f.heldFiles())
}

func TestUpload_ContinuesAfterRestartAndInOtherPieceSizes(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	path := testgen.GenerateCBZ(t, src, "Saga v01.cbz", testgen.CBZOptions{Title: "Saga", Writer: "Brian K. Vaughan", HasComicInfo: true, PageCount: 8})
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	resp := f.create(source{path: path})
	fr := file(t, resp, "Saga v01.cbz")
	require.Equal(t, http.StatusNoContent, f.startTransfer(fr.ID).Code)
	half := int64(len(data) / 2)
	require.Equal(t, http.StatusNoContent, f.sendPiece(fr.StorageID, 0, data[:half]).Code)

	// Shisho restarts partway.
	f.service().Close()
	f.start()
	assert.Equal(t, half, *file(t, f.current(), "Saga v01.cbz").ReceivedBytes)
	assert.Equal(t, half, f.offset(fr.StorageID))
	// Starting again keeps what arrived.
	require.Equal(t, http.StatusNoContent, f.startTransfer(fr.ID).Code)
	assert.Equal(t, half, f.offset(fr.StorageID))
	// A piece that doesn't continue from what arrived is refused.
	assert.Equal(t, http.StatusConflict, f.sendPiece(fr.StorageID, 10, data[10:20]).Code)

	f.send(fr, path, 1000)
	f.service().Wait()
	resp = f.current()
	assert.Equal(t, models.UploadFileStatusReady, file(t, resp, "Saga v01.cbz").Status)
	f.add()
	require.Len(t, f.libraryBooks(), 1)
	got := f.libraryBooks()[0].Files[0]
	placed, err := os.ReadFile(got.Filepath)
	require.NoError(t, err)
	assert.Equal(t, data, placed)
}

func TestUpload_KeepsNamesInLibrariesThatDontOrganize(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{notOrganized: true})
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "gibson - neuromancer (retail).epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})},
		// A PDF names no title, so it's titled after its Book's folder.
		{path: testgen.GeneratePDF(t, src, "Neuromancer.pdf", testgen.PDFOptions{})},
	}
	// A folder of the name the Book would get is taken, with someone's file.
	taken := filepath.Join(f.libDir, "[William Gibson] Neuromancer")
	require.NoError(t, os.Mkdir(taken, 0o755))
	writeFile(t, taken, "notes.txt", "mine")

	f.sendAll(f.create(sources...), sources...)
	f.add()
	tree := treeOf(t, f.libDir)
	assert.ElementsMatch(t, []string{
		filepath.Join("[William Gibson] Neuromancer", "notes.txt"),
		filepath.Join("[William Gibson] Neuromancer (2)", "gibson - neuromancer (retail).epub"),
		filepath.Join("[William Gibson] Neuromancer (2)", "Neuromancer.pdf"),
		filepath.Join("[William Gibson] Neuromancer (2)", "Neuromancer.pdf.cover.jpg"),
	}, tree)
	// The folder is numbered only to keep it apart, so it names the PDF as
	// the folder it would have had.
	books := f.libraryBooks()
	require.Len(t, books, 1)
	for _, lf := range books[0].Files {
		require.NotNil(t, lf.Name, lf.Filepath)
		assert.Equal(t, "Neuromancer", *lf.Name, lf.Filepath)
	}

	// So does a file added to the Book later.
	rec := f.do(f.user, http.MethodPost, "/api/uploads/current/finish", at(f.current()))
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	later := source{path: testgen.GeneratePDF(t, t.TempDir(), "Large Print.pdf", testgen.PDFOptions{PageCount: 5})}
	info, err := os.Stat(later.path)
	require.NoError(t, err)
	rec = f.do(f.user, http.MethodPost, "/api/uploads", uploads.CreateUploadPayload{BookID: &books[0].ID, Files: []uploads.CreateUploadFile{{Name: "Large Print.pdf", Size: info.Size()}}})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	f.sendAll(decode[uploads.UploadResponse](t, rec), later)
	f.add()
	files := f.libraryBook(books[0].ID).Files
	require.Len(t, files, 3)
	for _, lf := range files {
		require.NotNil(t, lf.Name, lf.Filepath)
		assert.Equal(t, "Neuromancer", *lf.Name, lf.Filepath)
	}
}

func TestUpload_ScanWhileAddingNeverImportsTwice(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GeneratePDF(t, src, "Dune.pdf", testgen.PDFOptions{})},
	}
	f.sendAll(f.create(sources...), sources...)
	scans := 0
	f.service().SetBeforeImport(func(placed string) {
		require.FileExists(t, placed)
		f.scan()
		// The Scan left the file just placed to the Upload: only the
		// files the Upload imported before it are in the Library.
		var files int
		for _, b := range f.libraryBooks() {
			files += len(b.Files)
		}
		assert.Equal(t, scans, files, "the Scan imported %s", filepath.Base(placed))
		scans++
	})
	f.add()
	assert.Equal(t, 2, scans)
	f.scan()
	books := f.libraryBooks()
	require.Len(t, books, 1)
	assert.Len(t, books[0].Files, 2)
}

// scan runs a full Scan, as a scheduled one does.
func (f *fixture) scan() {
	f.t.Helper()
	job := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusInProgress, DataParsed: &models.JobScanData{}}
	require.NoError(f.t, jobs.NewService(f.db).CreateJob(f.ctx, job))
	jobLog := joblogs.NewService(f.db).NewJobLogger(f.ctx, job.ID, logger.New())
	require.NoError(f.t, f.w.ProcessScanJob(f.ctx, job, jobLog))
}

func TestUpload_StoppingWhileAddingReturnsTheBookToTheReview(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GeneratePDF(t, src, "Dune.pdf", testgen.PDFOptions{})},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	held := slices.DeleteFunc(f.heldFiles(), func(name string) bool {
		// tus's record of a transfer goes once the file is placed.
		return strings.HasSuffix(name, ".info")
	})
	imports := 0
	service := f.service()
	service.SetBeforeImport(func(string) {
		// Shisho stops once the first file is imported.
		if imports++; imports == 2 {
			service.Stop()
		}
	})
	rec := f.do(f.user, http.MethodPost, "/api/uploads/current/add", at(resp))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	service.Wait()
	require.Len(t, f.libraryBooks(), 1, "the first file was imported before Shisho stopped")

	f.start()
	resp = f.current()
	dune := book(t, resp, "Dune")
	assert.Equal(t, models.UploadBookStatusReview, dune.Status)
	require.NotNil(t, dune.Error)
	assert.Contains(t, *dune.Error, "Shisho stopped")
	assert.Empty(t, f.libraryBooks())
	assert.Empty(t, treeOf(t, f.libDir))
	assert.ElementsMatch(t, held, f.heldFiles())

	// Adding it again works.
	resp = f.add()
	assert.Equal(t, models.UploadBookStatusAdded, book(t, resp, "Dune").Status)
	require.Len(t, f.libraryBooks(), 1)
	assert.Len(t, f.libraryBooks()[0].Files, 2)
}

// Where hard links don't work, placing a file copies it from its temporary
// name, so Shisho can stop with the copy cut short.
func TestUpload_StoppingWhilePlacingKeepsTheWholeFile(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
	}
	whole, err := os.ReadFile(sources[0].path)
	require.NoError(t, err)
	resp := f.sendAll(f.create(sources...), sources...)
	service := f.service()
	service.SetBeforeImport(func(placed string) {
		temp := filepath.Join(filepath.Dir(placed), "."+filepath.Base(placed)+".shisho-upload")
		assert.NoError(t, os.Rename(placed, temp))
		assert.NoError(t, os.WriteFile(placed, whole[:len(whole)/2], 0o600))
		service.Stop()
	})
	rec := f.do(f.user, http.MethodPost, "/api/uploads/current/add", at(resp))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	service.Wait()

	f.start()
	resp = f.current()
	assert.Equal(t, models.UploadBookStatusReview, book(t, resp, "Dune").Status)
	assert.Empty(t, treeOf(t, f.libDir))
	resp = f.add()
	assert.Equal(t, models.UploadBookStatusAdded, book(t, resp, "Dune").Status)
	books := f.libraryBooks()
	require.Len(t, books, 1)
	require.Len(t, books[0].Files, 1)
	added, err := os.ReadFile(books[0].Files[0].Filepath)
	require.NoError(t, err)
	assert.Equal(t, whole, added)
}

// Taking back a Book whose first file was imported cleans up its folder,
// which must not take the hidden copy of a later file with it.
func TestUpload_StoppingBeforeALaterFileIsPlacedKeepsIt(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GeneratePDF(t, src, "Dune.pdf", testgen.PDFOptions{})},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	service := f.service()
	placed := 0
	service.SetBeforeImport(func(path string) {
		placed++
		if placed < 2 {
			return
		}
		// Stopped with the second file still under its temporary name.
		temp := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".shisho-upload")
		// Not require: this runs on the goroutine adding the Book.
		if err := os.Rename(path, temp); err != nil {
			t.Error(err)
		}
		service.Stop()
	})
	rec := f.do(f.user, http.MethodPost, "/api/uploads/current/add", at(resp))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	service.Wait()

	f.start()
	resp = f.current()
	assert.Equal(t, models.UploadBookStatusReview, book(t, resp, "Dune").Status)
	assert.Empty(t, treeOf(t, f.libDir))
	resp = f.add()
	assert.Equal(t, models.UploadBookStatusAdded, book(t, resp, "Dune").Status)
	books := f.libraryBooks()
	require.Len(t, books, 1)
	assert.Len(t, books[0].Files, 2)
}

func TestUpload_TakingBackLeavesFilesShishoDidntMake(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	service := f.service()
	var theirs string
	service.SetBeforeImport(func(placed string) {
		// Another program wrote this name while Shisho was copying.
		temp := filepath.Join(filepath.Dir(placed), "."+filepath.Base(placed)+".shisho-upload")
		assert.NoError(t, os.Rename(placed, temp))
		assert.NoError(t, os.WriteFile(placed, []byte("not the upload"), 0o600))
		theirs = placed
		service.Stop()
	})
	rec := f.do(f.user, http.MethodPost, "/api/uploads/current/add", at(resp))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	service.Wait()

	f.start()
	assert.Equal(t, models.UploadBookStatusReview, book(t, f.current(), "Dune").Status)
	kept, err := os.ReadFile(theirs)
	require.NoError(t, err)
	assert.Equal(t, "not the upload", string(kept))
}

func TestUpload_StartingClearsFilesNoUploadHolds(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	held := f.heldFiles()
	require.NotEmpty(t, held)
	// Shisho stopped after ending the Upload and before deleting its files.
	_, err := f.db.NewDelete().Model((*models.Upload)(nil)).Where("id = ?", resp.ID).Exec(f.ctx)
	require.NoError(t, err)
	// Files someone else put in upload_dir are never touched, even with a
	// name like Shisho's, or beside a record that names another file.
	dir := f.cfg.UploadDirectory()
	lookalike := "0123456789abcdef0123456789abcdef.epub"
	other := "fedcba9876543210fedcba9876543210.epub"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, lookalike), []byte("mine"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, other), []byte("mine"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, other+".info"), []byte(`{"ID":"`+lookalike+`"}`), 0o600))
	f.service().Stop()

	f.start()
	f.service().Recover(f.ctx)
	assert.ElementsMatch(t, []string{"notes.txt", lookalike, other, other + ".info"}, f.heldFiles())
}

// A failed read fails the request with a 500 rather than one of the
// answers an Upload's routes give for a missing or outdated Upload.
func TestUpload_StorageFailuresSurface(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	path := testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})
	resp := f.create(source{path: path})
	// Taken out, so putting it back reaches storage.
	rec := f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/files/%d/remove", resp.Files[0].ID), at(resp))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	resp = f.current()
	_, err := f.db.ExecContext(f.ctx, "DROP TABLE upload_matches")
	require.NoError(t, err)
	_, err = f.db.ExecContext(f.ctx, "DROP TABLE upload_books")
	require.NoError(t, err)
	_, err = f.db.ExecContext(f.ctx, "DROP TABLE upload_files")
	require.NoError(t, err)
	_, err = f.db.ExecContext(f.ctx, "DROP TABLE upload_metadata")
	require.NoError(t, err)
	fileID := resp.Files[0].ID
	automatic := models.UploadMetadataAutomatic

	for _, req := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, "/api/uploads/current", nil},
		{http.MethodPost, "/api/uploads/current/add", at(resp)},
		{http.MethodPost, "/api/uploads/current/books/1/remove", at(resp)},
		{http.MethodPost, fmt.Sprintf("/api/uploads/current/files/%d/restore", fileID), at(resp)},
		{http.MethodPost, "/api/uploads/current/books/1/answer", uploads.AnswerPayload{ChangePayload: at(resp), Answer: models.UploadBookAnswerNew, MatchBookID: 1}},
		{http.MethodPost, "/api/uploads/current/books/1/details-file", uploads.DetailsFilePayload{ChangePayload: at(resp), FileID: &fileID}},
		{http.MethodPost, fmt.Sprintf("/api/uploads/current/files/%d/copy", fileID), uploads.CopyAnswerPayload{ChangePayload: at(resp), Answer: models.UploadCopyAnswerAdd}},
		{http.MethodPost, fmt.Sprintf("/api/uploads/current/files/%d/move", fileID), uploads.MovePayload{ChangePayload: at(resp), Separate: true}},
		{http.MethodPost, "/api/uploads/current/books/1/move", uploads.MoveBookPayload{ChangePayload: at(resp), UploadBookID: &fileID}},
		{http.MethodPost, fmt.Sprintf("/api/uploads/current/files/%d/role", fileID), uploads.RolePayload{ChangePayload: at(resp), Supplement: true}},
		{http.MethodPost, "/api/uploads/current/destination", uploads.SetDestinationPayload{ChangePayload: at(resp), LibraryID: f.lib.ID, LibraryPathID: f.lib.LibraryPaths[0].ID}},
		{http.MethodPost, "/api/uploads/current/audiobooks/1/split", at(resp)},
		{http.MethodPost, "/api/uploads/current/audiobooks/1/combine", uploads.CombineAudiobooksPayload{ChangePayload: at(resp), AudiobookIDs: []int{2}}},
		{http.MethodPost, "/api/uploads/current/audiobooks/1/order", uploads.TrackOrderPayload{ChangePayload: at(resp), FileIDs: []int{fileID}}},
		{http.MethodPost, "/api/uploads/current/audiobooks/1/answer", uploads.AudiobookAnswerPayload{ChangePayload: at(resp), Answer: models.UploadAudiobookAnswerSeparate, JoinFileID: 1}},
		{http.MethodPost, "/api/uploads/current/audiobooks/1/remove", at(resp)},
		{http.MethodPost, "/api/uploads/current/metadata", uploads.SetMetadataPayload{ChangePayload: at(resp), Metadata: automatic}},
		{http.MethodPost, "/api/uploads/current/books/1/metadata", uploads.SetMetadataPayload{ChangePayload: at(resp), Metadata: automatic}},
		{http.MethodPost, fmt.Sprintf("/api/uploads/current/files/%d/metadata", fileID), uploads.SetFileMetadataPayload{ChangePayload: at(resp), Metadata: &automatic}},
		{http.MethodPost, "/api/uploads/current/review", at(resp)},
		{http.MethodPost, "/api/uploads/current/arrange", at(resp)},
		{http.MethodGet, "/api/uploads/current/matches", nil},
		{http.MethodPut, "/api/uploads/current/matches/1", uploads.SaveMatchPayload{UploadID: resp.ID}},
		{http.MethodPost, "/api/uploads/current/matches/1/search", uploads.SearchMatchPayload{UploadID: resp.ID, MatchSearch: uploads.MatchSearch{Query: "Dune"}}},
		{http.MethodDelete, "/api/uploads/current", at(resp)},
	} {
		rec := f.do(f.user, req.method, req.path, req.body)
		assert.Equal(t, http.StatusInternalServerError, rec.Code, "%s %s: %s", req.method, req.path, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "internal_server_error", "%s %s", req.method, req.path)
	}

	// Skipping every match is only for the review, and writes only the
	// Upload: it fails on what it reads after.
	_, err = f.db.ExecContext(f.ctx, "UPDATE uploads SET reviewing = TRUE WHERE id = ?", resp.ID)
	require.NoError(t, err)
	rec = f.do(f.user, http.MethodPost, "/api/uploads/current/matches/skip", uploads.SkipMatchesPayload{ChangePayload: at(resp), Skipped: true})
	assert.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "internal_server_error")
}

func TestUpload_ABookThatCantBeAddedStaysWithWhy(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	gone := t.TempDir()
	second := &models.LibraryPath{LibraryID: f.lib.ID, Filepath: gone}
	_, err := f.db.NewInsert().Model(second).Exec(f.ctx)
	require.NoError(t, err)
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	neuromancer := book(t, resp, "Neuromancer")
	rec := f.do(f.user, http.MethodPatch, fmt.Sprintf("/api/uploads/current/books/%d", neuromancer.ID), uploads.SetDestinationPayload{ChangePayload: at(resp), LibraryID: f.lib.ID, LibraryPathID: second.ID})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(t, os.Remove(gone))

	resp = f.add()
	assert.Equal(t, models.UploadBookStatusAdded, book(t, resp, "Dune").Status)
	failed := book(t, resp, "Neuromancer")
	assert.Equal(t, models.UploadBookStatusReview, failed.Status)
	require.NotNil(t, failed.Error)
	assert.Equal(t, "Shisho can't find this folder.", *failed.Error)
	require.Len(t, f.libraryBooks(), 1)

	// Finishing waits for it; discarding drops it and keeps Dune.
	rec = f.do(f.user, http.MethodPost, "/api/uploads/current/finish", at(f.current()))
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	rec = f.do(f.user, http.MethodDelete, "/api/uploads/current", at(f.current()))
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	assert.Len(t, f.libraryBooks(), 1)
	assert.Empty(t, f.heldFiles())
}

func TestUpload_ChangesAgainstAnOutdatedCopyAreRefused(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	dune := book(t, resp, "Dune")
	rec := f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/books/%d/remove", dune.ID), at(resp))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	after := decode[uploads.UploadResponse](t, rec)
	assert.Equal(t, models.UploadBookStatusRemoved, book(t, after, "Dune").Status)
	assert.Equal(t, models.UploadFileStatusRemoved, file(t, after, "Dune.epub").Status)

	neuromancer := book(t, resp, "Neuromancer")
	rec = f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/books/%d/remove", neuromancer.ID), at(resp))
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, models.UploadBookStatusReview, book(t, f.current(), "Neuromancer").Status)

	// A tab still showing an earlier Upload can't end this one.
	earlier := at(f.current())
	earlier.UploadID++
	rec = f.do(f.user, http.MethodDelete, "/api/uploads/current", earlier)
	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Equal(t, resp.ID, f.current().ID)
}

func TestUpload_IsOnlyTheUsersOwn(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	path := testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})
	resp := f.create(source{path: path})
	fr := file(t, resp, "Dune.epub")
	require.Equal(t, http.StatusNoContent, f.startTransfer(fr.ID).Code)

	admin := f.insertUser("admin", models.RoleAdmin, nil)
	assert.Equal(t, http.StatusNoContent, f.do(admin, http.MethodGet, "/api/uploads/current", nil).Code)
	rec := f.request(admin, http.MethodPatch, uploads.TransferBasePath+fr.StorageID, []byte("x"), map[string]string{
		"Tus-Resumable": "1.0.0", "Upload-Offset": "0", echo.HeaderContentType: "application/offset+octet-stream",
	})
	assert.Equal(t, http.StatusNotFound, rec.Code)
	rec = f.do(admin, http.MethodPost, fmt.Sprintf("/api/uploads/current/files/%d/remove", fr.ID), at(resp))
	assert.Equal(t, http.StatusNotFound, rec.Code)

	// Every route needs Uploads Write.
	var routes []*echo.Route
	for _, route := range f.handler.(*echo.Echo).Routes() {
		if strings.HasPrefix(route.Path, "/api/uploads") && route.Method != echo.RouteNotFound {
			routes = append(routes, route)
		}
	}
	require.Len(t, routes, 37)
	for _, role := range []string{models.RoleEditor, models.RoleViewer} {
		user := f.insertUser(role, role, nil)
		for _, route := range routes {
			path := strings.NewReplacer(":bookId", "1", ":fileId", strconv.Itoa(fr.ID), ":audiobookId", "1", ":storageId", fr.StorageID, ":page", "0").Replace(route.Path)
			assert.Equal(t, http.StatusForbidden, f.do(user, route.Method, path, nil).Code, "%s %s %s", role, route.Method, route.Path)
		}
	}

	// A second Upload waits for the first.
	rec = f.do(f.user, http.MethodPost, "/api/uploads", uploads.CreateUploadPayload{Files: []uploads.CreateUploadFile{{Name: "Other.epub", Size: 10}}})
	assert.Equal(t, http.StatusConflict, rec.Code)
}

func TestUpload_DestinationsNeedLibraryAccess(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	other := &models.Library{Name: "Private", CoverAspectRatio: "book", LibraryPaths: []*models.LibraryPath{{Filepath: t.TempDir()}}}
	require.NoError(t, libraries.NewService(f.db).CreateLibrary(f.ctx, other))
	limited := f.insertUser("limited", models.RoleLibrarian, &f.lib.ID)
	f.user = limited

	rec := f.do(limited, http.MethodGet, "/api/uploads/options", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	options := decode[uploads.UploadOptionsResponse](t, rec)
	require.Len(t, options.Destinations, 1)
	assert.Equal(t, f.lib.ID, options.Destinations[0].LibraryID)

	src := t.TempDir()
	path := testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})
	resp := f.sendAll(f.create(source{path: path}), source{path: path})
	rec = f.do(limited, http.MethodPost, "/api/uploads/current/destination", uploads.SetDestinationPayload{ChangePayload: at(resp), LibraryID: other.ID, LibraryPathID: other.LibraryPaths[0].ID})
	assert.Equal(t, http.StatusForbidden, rec.Code)

	// Access lost before adding: the Book stays in the review with why,
	// and Add has nothing to add.
	_, err := f.db.NewDelete().Model((*models.UserLibraryAccess)(nil)).Where("user_id = ?", limited.ID).Exec(f.ctx)
	require.NoError(t, err)
	_, err = f.db.NewInsert().Model(&models.UserLibraryAccess{UserID: limited.ID, LibraryID: &other.ID}).Exec(f.ctx)
	require.NoError(t, err)
	resp = f.current()
	dune := book(t, resp, "Dune")
	assert.False(t, dune.Addable)
	require.NotNil(t, dune.Blocked)
	assert.Equal(t, "You can no longer add books to "+f.lib.Name+". Choose another library.", *dune.Blocked)
	rec = f.do(limited, http.MethodPost, "/api/uploads/current/add", at(resp))
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	assert.Equal(t, models.UploadBookStatusReview, book(t, f.current(), "Dune").Status)
	assert.Empty(t, f.libraryBooks())
}

func TestUpload_RefusesAFileThatWouldFillTheDisk(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	paths := []string{
		testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune"}),
		testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer"}),
	}
	resp := f.create(source{path: paths[0]}, source{path: paths[1]})
	dune, neuromancer := file(t, resp, "Dune.epub"), file(t, resp, "Neuromancer.epub")
	// Room for one file and the reserve, not two.
	f.service().SetFreeSpace(func(string) (int64, error) {
		return uploads.FreeSpaceReserve + dune.Size + neuromancer.Size - 1, nil
	})
	require.Equal(t, http.StatusNoContent, f.startTransfer(dune.ID).Code)
	rec := f.startTransfer(neuromancer.ID)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), "free space")
}

// A file taken out partway through arriving keeps what it still has to send
// counted, since putting it back carries on without asking for room again.
func TestUpload_KeepsRoomForAFileTakenOutPartway(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	paths := []string{
		testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune"}),
		testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer"}),
	}
	resp := f.create(source{path: paths[0]}, source{path: paths[1]})
	dune, neuromancer := file(t, resp, "Dune.epub"), file(t, resp, "Neuromancer.epub")
	f.service().SetFreeSpace(func(string) (int64, error) {
		return uploads.FreeSpaceReserve + dune.Size + neuromancer.Size - 1, nil
	})
	require.Equal(t, http.StatusNoContent, f.startTransfer(dune.ID).Code)
	rec := f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/files/%d/remove", dune.ID), at(f.current()))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	rec = f.startTransfer(neuromancer.ID)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), "free space")
}

func TestUpload_OffWhenTheUploadFolderIsACacheShishoClears(t *testing.T) {
	t.Parallel()
	for dir, off := range map[string]bool{"uploads": false, "elsewhere": true, filepath.Join("downloads", "uploads"): true} {
		f := newFixture(t, fixtureOptions{uploadDirInCache: dir})
		admin := f.insertUser("admin", models.RoleAdmin, nil)
		rec := f.do(admin, http.MethodGet, "/api/uploads/options", nil)
		require.Equal(t, http.StatusOK, rec.Code)
		options := decode[uploads.UploadOptionsResponse](t, rec)
		if !off {
			assert.Nil(t, options.DisabledReason, dir)
			continue
		}
		require.NotNil(t, options.DisabledReason, dir)
		assert.Contains(t, *options.DisabledReason, "cache_dir", dir)
	}
}

func TestUpload_OffWhenTheUploadFolderOverlapsALibrary(t *testing.T) {
	t.Parallel()
	libDir := t.TempDir()
	f := newFixture(t, fixtureOptions{uploadDir: filepath.Join(libDir, "incoming")})
	path := &models.LibraryPath{LibraryID: f.lib.ID, Filepath: libDir}
	_, err := f.db.NewInsert().Model(path).Exec(f.ctx)
	require.NoError(t, err)

	// Only a user who can see the server's settings is told its folders.
	admin := f.insertUser("admin", models.RoleAdmin, nil)
	rec := f.do(admin, http.MethodGet, "/api/uploads/options", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	options := decode[uploads.UploadOptionsResponse](t, rec)
	require.NotNil(t, options.DisabledReason)
	assert.Contains(t, *options.DisabledReason, libDir)
	rec = f.do(f.user, http.MethodGet, "/api/uploads/options", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	options = decode[uploads.UploadOptionsResponse](t, rec)
	require.NotNil(t, options.DisabledReason)
	assert.Equal(t, uploads.DisabledForUsers, *options.DisabledReason)
	rec = f.do(f.user, http.MethodPost, "/api/uploads", uploads.CreateUploadPayload{Files: []uploads.CreateUploadFile{{Name: "Dune.epub", Size: 10}}})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), uploads.DisabledForUsers)
	assert.NotContains(t, rec.Body.String(), libDir)

	// A Library path can't be added over upload_dir either.
	rec = f.do(admin, http.MethodPost, "/api/libraries", map[string]any{
		"name": "Incoming", "cover_aspect_ratio": "book", "library_paths": []string{f.cfg.UploadDirectory()},
	})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "upload folder")
}

func TestUpload_EndsAfterAWeekIdle(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	rec := f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/books/%d/remove", book(t, resp, "Neuromancer").ID), at(resp))
	require.Equal(t, http.StatusOK, rec.Code)
	f.add()
	rec = f.do(f.user, http.MethodPost, "/api/uploads", uploads.CreateUploadPayload{Files: []uploads.CreateUploadFile{{Name: "Hyperion.epub", Size: 10}}})
	assert.Equal(t, http.StatusCreated, rec.Code, "an Upload with nothing left to add is finished by the next")

	service := f.service()
	require.NoError(t, service.Expire(f.ctx))
	assert.Equal(t, http.StatusOK, f.do(f.user, http.MethodGet, "/api/uploads/current", nil).Code, "not idle yet")
	service.SetNow(func() time.Time { return time.Now().Add(uploads.IdleLimit + time.Hour) })
	require.NoError(t, service.Expire(f.ctx))
	assert.Equal(t, http.StatusNoContent, f.do(f.user, http.MethodGet, "/api/uploads/current", nil).Code)
	var records []*models.Upload
	require.NoError(t, f.db.NewSelect().Model(&records).Order("u.id").Scan(f.ctx))
	require.Len(t, records, 1, "the Upload that added nothing leaves no record")
	assert.Equal(t, models.UploadStatusFinished, records[0].Status)
	assert.Len(t, f.libraryBooks(), 1)
	assert.Empty(t, f.heldFiles())
}

func TestUpload_NewFilesJoinTheirBookInTheReview(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GeneratePDF(t, src, "Dune.pdf", testgen.PDFOptions{})},
		{path: testgen.GenerateEPUB(t, src, "Dune Messiah.epub", testgen.EPUBOptions{Title: "Dune Messiah", Authors: []string{"Frank Herbert"}})},
	}
	resp := f.create(sources...)
	// The PDF arrives first, alone, then the rest.
	f.send(file(t, resp, "Dune.pdf"), sources[1].path, 1<<20)
	f.service().Wait()
	first := f.current()
	require.Len(t, first.Books, 1)
	resp = f.sendAll(first, sources[0], sources[2])
	require.Len(t, resp.Books, 2)
	dune := book(t, resp, "Dune")
	assert.Equal(t, first.Books[0].ID, dune.ID)
	assert.Equal(t, dune.ID, *file(t, resp, "Dune.epub").UploadBookID)
	titles := []string{}
	for _, b := range resp.Books {
		titles = append(titles, b.Title)
	}
	slices.Sort(titles)
	assert.Equal(t, []string{"Dune", "Dune Messiah"}, titles)
	// The PDF had no author, so the Book takes the EPUB's.
	assert.Equal(t, []string{"Frank Herbert"}, []string(dune.Authors))
}

// Putting back a file returns it to where it would be had it never been
// taken out: a problem stays one, a file whose Book was added since starts
// a Book of its own, and one taken out before it was checked is checked.
func TestUpload_PutsBackFilesFromEveryState(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	broken := filepath.Join(src, "Broken.epub")
	require.NoError(t, os.WriteFile(broken, []byte("not an epub"), 0o600))
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GeneratePDF(t, src, "Dune.pdf", testgen.PDFOptions{})},
		{path: broken},
		{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})},
	}
	resp := f.create(sources...)
	resp = f.sendAll(resp, sources[0], sources[1], sources[2])
	change := func(path string) uploads.UploadResponse {
		t.Helper()
		rec := f.do(f.user, http.MethodPost, path, at(f.current()))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return decode[uploads.UploadResponse](t, rec)
	}
	restore := func(name string) uploads.UploadResponse {
		t.Helper()
		return change(fmt.Sprintf("/api/uploads/current/files/%d/restore", file(t, f.current(), name).ID))
	}

	require.Equal(t, models.UploadFileStatusProblem, file(t, resp, "Broken.epub").Status)
	change(fmt.Sprintf("/api/uploads/current/files/%d/remove", file(t, resp, "Broken.epub").ID))
	assert.Equal(t, models.UploadFileStatusProblem, file(t, restore("Broken.epub"), "Broken.epub").Status)

	// Dune is added without its PDF, which then comes back. Neuromancer,
	// which hasn't arrived, is out for the Add too.
	change(fmt.Sprintf("/api/uploads/current/files/%d/remove", file(t, resp, "Dune.pdf").ID))
	change(fmt.Sprintf("/api/uploads/current/files/%d/remove", file(t, resp, "Neuromancer.epub").ID))
	dune := book(t, f.add(), "Dune")
	restore("Neuromancer.epub")
	require.Equal(t, models.UploadBookStatusAdded, dune.Status)
	resp = restore("Dune.pdf")
	pdf := file(t, resp, "Dune.pdf")
	assert.Equal(t, models.UploadFileStatusReady, pdf.Status)
	require.NotNil(t, pdf.UploadBookID)
	assert.NotEqual(t, dune.ID, *pdf.UploadBookID)
	for _, b := range resp.Books {
		if b.ID == *pdf.UploadBookID {
			assert.Equal(t, models.UploadBookStatusReview, b.Status)
		}
	}

	// Neuromancer is taken out after it arrived, before it was checked.
	release := f.service().HoldChecks()
	neuromancer := file(t, f.current(), "Neuromancer.epub")
	f.send(neuromancer, sources[3].path, 4096)
	change(fmt.Sprintf("/api/uploads/current/files/%d/remove", neuromancer.ID))
	release()
	f.service().Wait()
	restore("Neuromancer.epub")
	f.service().Wait()
	assert.Equal(t, models.UploadFileStatusReady, file(t, f.current(), "Neuromancer.epub").Status)
	assert.Equal(t, models.UploadBookStatusReview, book(t, f.current(), "Neuromancer").Status)
}

// cancelAfterCommit cancels a request once its change is saved, as a
// browser that reloads then does.
type cancelAfterCommit struct {
	armed  atomic.Bool
	cancel context.CancelFunc
}

func (h *cancelAfterCommit) BeforeQuery(ctx context.Context, _ *bun.QueryEvent) context.Context {
	return ctx
}

func (h *cancelAfterCommit) AfterQuery(_ context.Context, event *bun.QueryEvent) {
	if event.Err == nil && strings.TrimSpace(event.Query) == "COMMIT" && h.armed.CompareAndSwap(true, false) {
		h.cancel()
	}
}

// A file put back after it had all arrived is checked even when the
// request is canceled once the change is saved: the browser has nothing
// left to send that would start the check.
func TestUpload_ChecksAFilePutBackWhenTheRequestStops(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	path := testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})
	resp := f.create(source{path: path})
	dune := file(t, resp, "Dune.epub")
	release := f.service().HoldChecks()
	f.send(dune, path, 4096)
	rec := f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/files/%d/remove", dune.ID), at(f.current()))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	release()
	f.service().Wait()

	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	hook := &cancelAfterCommit{cancel: cancel}
	testdb.AddQueryHook(t, f.db, hook)
	hook.armed.Store(true)
	_, _ = f.service().RestoreFile(ctx, f.user, dune.ID, at(f.current()))
	require.Error(t, ctx.Err(), "precondition: the request stopped")
	f.service().Wait()
	assert.Equal(t, models.UploadFileStatusReady, file(t, f.current(), "Dune.epub").Status)
}

func TestUpload_PutsBackWhatWasTakenOut(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GeneratePDF(t, src, "Dune.pdf", testgen.PDFOptions{})},
		{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})},
	}
	resp := f.create(sources...)
	// Neuromancer is taken out halfway through arriving.
	neuromancer := file(t, resp, "Neuromancer.epub")
	data, err := os.ReadFile(sources[2].path)
	require.NoError(t, err)
	half := int64(len(data) / 2)
	require.Equal(t, http.StatusNoContent, f.startTransfer(neuromancer.ID).Code)
	require.Equal(t, http.StatusNoContent, f.sendPiece(neuromancer.StorageID, 0, data[:half]).Code)
	resp = f.sendAll(resp, sources[0], sources[1])
	change := func(path string) uploads.UploadResponse {
		t.Helper()
		rec := f.do(f.user, http.MethodPost, path, at(f.current()))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return decode[uploads.UploadResponse](t, rec)
	}
	change(fmt.Sprintf("/api/uploads/current/files/%d/remove", neuromancer.ID))
	dune := book(t, resp, "Dune")
	change(fmt.Sprintf("/api/uploads/current/books/%d/remove", dune.ID))
	held := f.heldFiles()

	// Putting back a file of a Book taken out brings the Book back too.
	resp = change(fmt.Sprintf("/api/uploads/current/files/%d/restore", file(t, resp, "Dune.pdf").ID))
	assert.Equal(t, models.UploadFileStatusReady, file(t, resp, "Dune.pdf").Status)
	assert.Equal(t, models.UploadFileStatusRemoved, file(t, resp, "Dune.epub").Status)
	assert.Equal(t, models.UploadBookStatusReview, book(t, resp, "Dune").Status)
	resp = change(fmt.Sprintf("/api/uploads/current/files/%d/restore", file(t, resp, "Dune.epub").ID))
	assert.Equal(t, dune.ID, *file(t, resp, "Dune.epub").UploadBookID)
	// A file put back partway through arriving carries on where it stopped.
	resp = change(fmt.Sprintf("/api/uploads/current/files/%d/restore", neuromancer.ID))
	assert.Equal(t, models.UploadFileStatusWaiting, file(t, resp, "Neuromancer.epub").Status)
	assert.Equal(t, half, f.offset(neuromancer.StorageID))
	// Nothing was deleted while it was out of the Upload.
	assert.ElementsMatch(t, held, f.heldFiles())
	// Only what's out of the Upload can be put back.
	rec := f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/files/%d/restore", neuromancer.ID), at(f.current()))
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())

	f.sendAll(f.current(), sources[2])
	f.add()
	books := f.libraryBooks()
	require.Len(t, books, 2)
	files := 0
	for _, b := range books {
		files += len(b.Files)
	}
	assert.Equal(t, 3, files)

	// Ending the Upload deletes what it held.
	rec = f.do(f.user, http.MethodPost, "/api/uploads/current/finish", at(f.current()))
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	assert.Empty(t, f.heldFiles())
}

// Taking out what's left doesn't finish an Upload, so what was taken out
// can still be put back; only an Add that leaves nothing to do completes it.
func TestUpload_OnlyAnAddCompletesAnUpload(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	dune := source{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}
	neuromancer := source{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})}
	resp := f.sendAll(f.create(dune, neuromancer), dune, neuromancer)
	assert.False(t, resp.Complete)

	// Taking out one Book and adding the other completes it.
	rec := f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/books/%d/remove", book(t, resp, "Neuromancer").ID), at(resp))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	resp = decode[uploads.UploadResponse](t, rec)
	assert.True(t, resp.Pending)
	assert.False(t, resp.Complete)
	resp = f.add()
	assert.False(t, resp.Pending)
	assert.True(t, resp.Complete)
}

func TestUpload_TakingOutTheLastFileLeavesTheUploadOpen(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	dune := source{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}
	resp := f.sendAll(f.create(dune), dune)
	id := file(t, resp, "Dune.epub").ID

	rec := f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/files/%d/remove", id), at(resp))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	resp = decode[uploads.UploadResponse](t, rec)
	assert.False(t, resp.Pending)
	assert.False(t, resp.Complete)
	// Starting another doesn't end it either, so the file isn't lost.
	rec = f.do(f.user, http.MethodPost, "/api/uploads", uploads.CreateUploadPayload{LibraryID: &f.lib.ID, Files: []uploads.CreateUploadFile{{Name: "Other.epub", Size: 10}}})
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())

	// It can still be put back, and finishing is the user's to do.
	rec = f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/files/%d/restore", id), at(resp))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	resp = decode[uploads.UploadResponse](t, rec)
	assert.True(t, resp.Pending)
	rec = f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/files/%d/remove", id), at(resp))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	rec = f.do(f.user, http.MethodPost, "/api/uploads/current/finish", at(f.current()))
	assert.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
}

// A Book added while another is still to arrive doesn't complete the
// Upload, nor does taking out the other afterwards.
func TestUpload_TakingOutTheLastBookAfterAnAddLeavesTheUploadOpen(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	dune := source{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}
	neuromancer := source{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})}
	f.sendAll(f.create(dune, neuromancer), dune)
	resp := f.addArriving("Neuromancer.epub")
	assert.Equal(t, models.UploadBookStatusAdded, book(t, resp, "Dune").Status)
	assert.True(t, resp.Pending)
	assert.False(t, resp.Complete)

	rec := f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/files/%d/remove", file(t, resp, "Neuromancer.epub").ID), at(resp))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	resp = decode[uploads.UploadResponse](t, rec)
	assert.False(t, resp.Pending)
	assert.False(t, resp.Complete)
}
