package testutils

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/cbz"
	"github.com/shishobooks/shisho/pkg/epub"
	"github.com/shishobooks/shisho/pkg/mobi"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Bun writes a zero time.Time instead of omitting the column, so the users
// DEFAULT CURRENT_TIMESTAMP never applies. The e2e seeding endpoint must set
// both timestamps itself so seeded users look like real ones.
func TestCreateUserSetsTimestamps(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := testdb.New(t)

	e := echo.New()
	RegisterRoutes(e.Group("/api"), db, nil, nil, "")

	body := `{"username": "seeded", "password": "password123"}`
	req := httptest.NewRequest(http.MethodPost, "/api/test/users", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code)

	var resp createUserResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))

	user := &models.User{}
	require.NoError(t, db.NewSelect().Model(user).Where("id = ?", resp.ID).Scan(ctx))
	assert.WithinDuration(t, time.Now(), user.CreatedAt, time.Minute)
	assert.WithinDuration(t, time.Now(), user.UpdatedAt, time.Minute)
}

// Each browser's E2E server gets its own file directory, so one browser's
// wipe cannot delete a file another browser's test is downloading.
func TestCreateBookWithFileOnDiskUsesTheServersOwnDirectory(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ownRoot := filepath.Join(t.TempDir(), "own")
	otherRoot := filepath.Join(t.TempDir(), "other")
	require.NoError(t, os.MkdirAll(otherRoot, 0o755))
	otherFile := filepath.Join(otherRoot, "keep.epub")
	require.NoError(t, os.WriteFile(otherFile, []byte("x"), 0o600))

	e := echo.New()
	RegisterRoutes(e.Group("/api"), db, nil, nil, ownRoot)

	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}
	rec := do(http.MethodPost, "/api/test/libraries", `{"name":"Lib"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var lib createLibraryResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &lib))

	rec = do(http.MethodPost, "/api/test/books", `{"libraryId":`+strconv.Itoa(lib.ID)+`,"title":"A/B","withFileOnDisk":true}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var book createBookResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &book))

	file := &models.File{}
	require.NoError(t, db.NewSelect().Model(file).Where("id = ?", book.FileID).Scan(context.Background()))
	assert.True(t, strings.HasPrefix(file.Filepath, ownRoot+string(filepath.Separator)), file.Filepath)
	assert.Equal(t, "A_B.epub", filepath.Base(file.Filepath), "a slash in the title stays in the file name")
	_, err := os.Stat(file.Filepath)
	require.NoError(t, err)

	rec = do(http.MethodDelete, "/api/test/ereader", "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	_, err = os.Stat(ownRoot)
	assert.True(t, os.IsNotExist(err), "the wipe removes this server's files")
	_, err = os.Stat(otherFile)
	assert.NoError(t, err, "the wipe leaves another server's files alone")
}

// Creating a library through the API queues a scan of every library. One
// still waiting when the next spec wipes and seeds would scan that spec's
// libraries, which have no paths, and delete their Books as orphaned.
func TestDeleteAllEReaderDataDropsPendingJobs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := testdb.New(t)

	e := echo.New()
	RegisterRoutes(e.Group("/api"), db, nil, nil, t.TempDir())

	now := time.Now()
	pending := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusPending, Data: "{}", CreatedAt: now, UpdatedAt: now}
	running := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusInProgress, Data: "{}", CreatedAt: now, UpdatedAt: now}
	_, err := db.NewInsert().Model(pending).Exec(ctx)
	require.NoError(t, err)
	_, err = db.NewInsert().Model(running).Exec(ctx)
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodDelete, "/api/test/ereader", nil)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	pendingLeft, err := db.NewSelect().Model((*models.Job)(nil)).Where("id = ?", pending.ID).Count(ctx)
	require.NoError(t, err)
	assert.Zero(t, pendingLeft, "the pending job is dropped")
	runningLeft, err := db.NewSelect().Model((*models.Job)(nil)).Where("id = ?", running.ID).Count(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, 1, runningLeft, "a running job is left to the worker")
}

// The MOBI reader e2e test needs a real MOBI behind the seeded file.
func TestCreateBookWithFileOnDiskWritesAMOBI(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)

	e := echo.New()
	RegisterRoutes(e.Group("/api"), db, nil, nil, t.TempDir())

	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}
	rec := do(http.MethodPost, "/api/test/libraries", `{"name":"Lib"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var lib createLibraryResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &lib))

	rec = do(http.MethodPost, "/api/test/books", `{"libraryId":`+strconv.Itoa(lib.ID)+`,"title":"Kindle Book","fileType":"mobi","withFileOnDisk":true}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var book createBookResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &book))

	file := &models.File{}
	require.NoError(t, db.NewSelect().Model(file).Where("id = ?", book.FileID).Scan(context.Background()))
	assert.Equal(t, "Kindle Book.mobi", filepath.Base(file.Filepath))
	parsed, err := mobi.Parse(file.Filepath)
	require.NoError(t, err)
	assert.Equal(t, "Kindle Book", parsed.Title)
}

// The reader e2e tests need an EPUB that declares itself fixed-layout, and the
// scanner has to accept it too.
func TestWriteFixedLayoutEPUB(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "fixed.epub")
	require.NoError(t, writeFixedLayoutEPUB(path, "Fixed Book", defaultFixedLayoutPages, true))

	parsed, err := epub.Parse(path)
	require.NoError(t, err)
	assert.Equal(t, "Fixed Book", parsed.Title)

	archive, err := zip.OpenReader(path)
	require.NoError(t, err)
	defer archive.Close()
	opf, err := archive.Open("OEBPS/content.opf")
	require.NoError(t, err)
	defer opf.Close()
	body, err := io.ReadAll(opf)
	require.NoError(t, err)
	assert.Contains(t, string(body), `<meta property="rendition:layout">pre-paginated</meta>`)
	assert.Contains(t, string(body), `page-progression-direction="rtl"`)
}

// The page reader e2e tests need a real CBZ, with pages as tall as a
// webtoon's strips or shaped like printed pages.
func TestCreateBookWithFileOnDiskWritesACBZ(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)

	e := echo.New()
	RegisterRoutes(e.Group("/api"), db, nil, nil, t.TempDir())

	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}
	rec := do(http.MethodPost, "/api/test/libraries", `{"name":"Lib"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var lib createLibraryResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &lib))

	rec = do(http.MethodPost, "/api/test/books", `{"libraryId":`+strconv.Itoa(lib.ID)+`,"title":"Strips","fileType":"cbz","withFileOnDisk":true,"pageCount":3,"pageWidth":200,"pageHeight":1000}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var book createBookResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &book))

	file := &models.File{}
	require.NoError(t, db.NewSelect().Model(file).Where("id = ?", book.FileID).Scan(context.Background()))
	assert.Equal(t, "Strips.cbz", filepath.Base(file.Filepath))
	require.NotNil(t, file.PageCount)
	assert.Equal(t, 3, *file.PageCount)

	archive, err := zip.OpenReader(file.Filepath)
	require.NoError(t, err)
	defer archive.Close()
	pages := cbz.PageImages(&archive.Reader)
	require.Len(t, pages, 3)
	for _, page := range pages {
		r, err := page.Open()
		require.NoError(t, err)
		cfg, _, err := image.DecodeConfig(r)
		r.Close()
		require.NoError(t, err)
		assert.Equal(t, 200, cfg.Width, page.Name)
		assert.Equal(t, 1000, cfg.Height, page.Name)
	}
}

// The Use table of contents page e2e test needs a CBZ whose table of contents page is a real
// image of printed text, which it renders in the browser.
func TestCreateBookWithFileOnDiskUsesGivenCBZPages(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)

	e := echo.New()
	RegisterRoutes(e.Group("/api"), db, nil, nil, t.TempDir())

	var given bytes.Buffer
	require.NoError(t, png.Encode(&given, image.NewGray(image.Rect(0, 0, 30, 40))))

	do := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		return rec
	}
	rec := do(http.MethodPost, "/api/test/libraries", `{"name":"Lib"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var lib createLibraryResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &lib))

	rec = do(http.MethodPost, "/api/test/books", `{"libraryId":`+strconv.Itoa(lib.ID)+`,"title":"Contents","fileType":"cbz","withFileOnDisk":true,"pageCount":3,"pageWidth":200,"pageHeight":1000,"cbzPageImages":{"1":"`+base64.StdEncoding.EncodeToString(given.Bytes())+`"}}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var book createBookResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &book))

	file := &models.File{}
	require.NoError(t, db.NewSelect().Model(file).Where("id = ?", book.FileID).Scan(context.Background()))
	archive, err := zip.OpenReader(file.Filepath)
	require.NoError(t, err)
	defer archive.Close()
	pages := cbz.PageImages(&archive.Reader)
	require.Len(t, pages, 3)
	widths := make([]int, len(pages))
	for i, page := range pages {
		r, err := page.Open()
		require.NoError(t, err)
		cfg, _, err := image.DecodeConfig(r)
		r.Close()
		require.NoError(t, err)
		widths[i] = cfg.Width
	}
	assert.Equal(t, []int{200, 30, 200}, widths)
}

// The first-run e2e journey points Setup at a folder of real books, which
// the scan then imports.
func TestCreateMediaFolderWritesBooks(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	e := echo.New()
	RegisterRoutes(e.Group("/api"), db, nil, nil, t.TempDir())

	req := httptest.NewRequest(http.MethodPost, "/api/test/media-folder",
		strings.NewReader(`{"books":[{"title":"First Book","fileType":"epub"},{"title":"A Comic","fileType":"cbz"}]}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	var resp createMediaFolderResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	entries, err := os.ReadDir(resp.Path)
	require.NoError(t, err)
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	assert.ElementsMatch(t, []string{"First Book.epub", "A Comic.cbz"}, names)
}

// Setup's journey with files Shisho can't open needs CBRs, which only their
// extension marks: nothing opens them without the CBR Converter.
func TestCreateMediaFolderWritesCBRs(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	e := echo.New()
	RegisterRoutes(e.Group("/api"), db, nil, nil, t.TempDir())

	req := httptest.NewRequest(http.MethodPost, "/api/test/media-folder",
		strings.NewReader(`{"books":[{"title":"Saga 01","fileType":"cbr"}]}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	var resp createMediaFolderResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	data, err := os.ReadFile(filepath.Join(resp.Path, "Saga 01.cbr"))
	require.NoError(t, err)
	assert.True(t, bytes.HasPrefix(data, []byte("Rar!\x1a\x07")), "starts as a RAR does")
}
