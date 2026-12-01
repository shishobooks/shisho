package books

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"image"
	"image/jpeg"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/binder"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/safehttp"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// coverURLFixture is a library, a book, and one file of the given type, with
// an existing JPEG cover next to it when the type takes uploaded covers.
type coverURLFixture struct {
	db   *bun.DB
	file *models.File
	dir  string
}

func newCoverURLFixture(t *testing.T, fileType string) *coverURLFixture {
	t.Helper()
	ctx := context.Background()
	db := testdb.New(t)

	library := &models.Library{Name: "Test Library", CoverAspectRatio: "book"}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)

	dir := t.TempDir()
	book := &models.Book{
		LibraryID:       library.ID,
		Title:           "Test Book",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Test Book",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        dir,
	}
	_, err = db.NewInsert().Model(book).Exec(ctx)
	require.NoError(t, err)

	filePath := filepath.Join(dir, "test."+fileType)
	require.NoError(t, os.WriteFile(filePath, []byte("content"), 0o644))
	file := &models.File{
		LibraryID:     library.ID,
		BookID:        book.ID,
		FileType:      fileType,
		FileRole:      models.FileRoleMain,
		Filepath:      filePath,
		FilesizeBytes: 7,
	}
	if models.IsPageBasedFileType(fileType) {
		page := 0
		file.CoverPage = &page
	} else {
		coverName := "test." + fileType + ".cover.jpg"
		mime := "image/jpeg"
		source := models.DataSourceEPUBMetadata
		f, err := os.Create(filepath.Join(dir, coverName))
		require.NoError(t, err)
		require.NoError(t, jpeg.Encode(f, image.NewRGBA(image.Rect(0, 0, 4, 6)), nil))
		require.NoError(t, f.Close())
		file.CoverImageFilename = &coverName
		file.CoverMimeType = &mime
		file.CoverSource = &source
	}
	_, err = db.NewInsert().Model(file).Exec(ctx)
	require.NoError(t, err)

	return &coverURLFixture{db: db, file: file, dir: dir}
}

// post sends the payload to the cover-url route as user, through the real
// binder and error handler, with client doing the download.
func (f *coverURLFixture) post(t *testing.T, client *http.Client, user *models.User, body string) *httptest.ResponseRecorder {
	t.Helper()
	e := echo.New()
	b, err := binder.New()
	require.NoError(t, err)
	e.Binder = b
	e.HTTPErrorHandler = errcodes.NewHandler().Handle

	h := &handler{
		bookService:    NewService(f.db, appsettings.NewService(f.db)),
		coverURLClient: client,
	}
	e.POST("/books/files/:id/cover-url", h.uploadFileCoverFromURL, func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			auth.SetUser(c, user)
			return next(c)
		}
	})

	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/books/files/%d/cover-url", f.file.ID), strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func allAccessUser() *models.User {
	return &models.User{ID: 1, LibraryAccess: []*models.UserLibraryAccess{{}}}
}

func urlPayload(u string) string {
	b, _ := json.Marshal(UpdateFileCoverFromURLPayload{URL: u})
	return string(b)
}

// pngHeaderClaiming is a PNG signature and IHDR chunk declaring a w by h
// image, with no pixel data: what a decompression bomb looks like to
// image.DecodeConfig.
func pngHeaderClaiming(w, h uint32) []byte {
	var buf bytes.Buffer
	buf.WriteString("\x89PNG\r\n\x1a\n")
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8] = 8 // bit depth
	ihdr[9] = 6 // RGBA
	chunk := append([]byte("IHDR"), ihdr...)
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(ihdr)))
	buf.Write(chunk)
	_ = binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return buf.Bytes()
}

// imageServer serves body with contentType and status, counting requests.
func imageServer(t *testing.T, status int, contentType string, body []byte) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

// The server's Content-Type is not trusted: a CDN that labels a PNG
// application/octet-stream still gives a PNG cover, named for what the
// bytes are, and the previous JPEG cover is removed once the row names the
// new one.
func TestUploadFileCoverFromURL_InstallsSniffedImage(t *testing.T) {
	t.Parallel()
	f := newCoverURLFixture(t, models.FileTypeEPUB)
	srv, hits := imageServer(t, http.StatusOK, "application/octet-stream", makeTestPNGBytes(t, 20, 30))

	rec := f.post(t, &http.Client{Timeout: 5 * time.Second}, allAccessUser(), urlPayload(srv.URL+"/cover"))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, int32(1), hits.Load())

	var got models.File
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	require.NotNil(t, got.CoverImageFilename)
	assert.Equal(t, "test.epub.cover.png", *got.CoverImageFilename)
	require.NotNil(t, got.CoverMimeType)
	assert.Equal(t, "image/png", *got.CoverMimeType)
	require.NotNil(t, got.CoverSource)
	assert.Equal(t, models.DataSourceManual, *got.CoverSource)

	assert.FileExists(t, filepath.Join(f.dir, "test.epub.cover.png"))
	assert.NoFileExists(t, filepath.Join(f.dir, "test.epub.cover.jpg"))
}

// The real client refuses loopback, so a URL naming the server's own
// network gets a 422 and no request is sent. The previous cover stays.
func TestUploadFileCoverFromURL_RefusesPrivateAddress(t *testing.T) {
	t.Parallel()
	f := newCoverURLFixture(t, models.FileTypeEPUB)
	srv, hits := imageServer(t, http.StatusOK, "image/png", makeTestPNGBytes(t, 20, 30))
	port := srv.Listener.Addr().(*net.TCPAddr).Port

	for _, u := range []string{srv.URL, fmt.Sprintf("http://localhost:%d/cover", port)} {
		rec := f.post(t, safehttp.NewClient(5*time.Second), allAccessUser(), urlPayload(u))
		assertErrorResponse(t, rec, http.StatusUnprocessableEntity, "validation_error",
			"This URL points to a private or local network address. Shisho only downloads covers from public addresses.")
	}
	assert.Equal(t, int32(0), hits.Load())
	assert.FileExists(t, filepath.Join(f.dir, "test.epub.cover.jpg"))
}

// Nothing is downloaded before the request is known to be allowed: a file
// whose cover is a page, or one in a library the user can't access, is
// refused without a request to the URL.
func TestUploadFileCoverFromURL_ChecksBeforeDownloading(t *testing.T) {
	t.Parallel()

	t.Run("page-based file", func(t *testing.T) {
		t.Parallel()
		for _, fileType := range []string{models.FileTypeCBZ, models.FileTypePDF} {
			f := newCoverURLFixture(t, fileType)
			srv, hits := imageServer(t, http.StatusOK, "image/png", makeTestPNGBytes(t, 20, 30))
			rec := f.post(t, &http.Client{}, allAccessUser(), urlPayload(srv.URL))
			assertErrorResponse(t, rec, http.StatusUnprocessableEntity, "invalid_state", "Cover upload is not supported for this file type.")
			assert.Equal(t, int32(0), hits.Load(), fileType)
		}
	})

	t.Run("no library access", func(t *testing.T) {
		t.Parallel()
		f := newCoverURLFixture(t, models.FileTypeEPUB)
		srv, hits := imageServer(t, http.StatusOK, "image/png", makeTestPNGBytes(t, 20, 30))
		otherLibrary := 999999
		user := &models.User{ID: 1, LibraryAccess: []*models.UserLibraryAccess{{LibraryID: &otherLibrary}}}
		rec := f.post(t, &http.Client{}, user, urlPayload(srv.URL))
		require.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
		assert.Equal(t, int32(0), hits.Load())
	})
}

// A supplement has no cover: becoming one deletes it. The URL route refuses
// one before downloading.
func TestUploadFileCoverFromURL_RefusesSupplements(t *testing.T) {
	t.Parallel()
	f := newCoverURLFixture(t, models.FileTypeEPUB)
	_, err := f.db.NewUpdate().Model(f.file).Set("file_role = ?", models.FileRoleSupplement).WherePK().Exec(context.Background())
	require.NoError(t, err)
	srv, hits := imageServer(t, http.StatusOK, "image/png", makeTestPNGBytes(t, 20, 30))

	rec := f.post(t, &http.Client{}, allAccessUser(), urlPayload(srv.URL))
	assertErrorResponse(t, rec, http.StatusUnprocessableEntity, "invalid_state", "Supplements don't have covers.")
	assert.Equal(t, int32(0), hits.Load())
}

// The download can take a while, and the file can change meanwhile: one
// that became a supplement as it downloaded is refused before anything is
// written, rather than given back the cover its downgrade deleted.
func TestUploadFileCoverFromURL_RechecksFileAfterDownloading(t *testing.T) {
	t.Parallel()
	f := newCoverURLFixture(t, models.FileTypeEPUB)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err := f.db.NewUpdate().Model((*models.File)(nil)).
			Set("file_role = ?", models.FileRoleSupplement).
			Set("cover_image_filename = NULL, cover_mime_type = NULL, cover_source = NULL").
			Where("id = ?", f.file.ID).Exec(context.Background())
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(makeTestPNGBytes(t, 20, 30))
	}))
	t.Cleanup(srv.Close)

	rec := f.post(t, &http.Client{Timeout: 5 * time.Second}, allAccessUser(), urlPayload(srv.URL))
	assertErrorResponse(t, rec, http.StatusUnprocessableEntity, "invalid_state", "Supplements don't have covers.")
	assert.NoFileExists(t, filepath.Join(f.dir, "test.epub.cover.png"))
	stored, err := NewService(f.db, appsettings.NewService(f.db)).RetrieveFile(context.Background(), RetrieveFileOptions{ID: &f.file.ID})
	require.NoError(t, err)
	assert.Nil(t, stored.CoverImageFilename)
}

func TestUploadFileCoverFromURL_RejectsBadURLs(t *testing.T) {
	t.Parallel()
	f := newCoverURLFixture(t, models.FileTypeEPUB)
	for _, u := range []string{"", "not a url", "file:///etc/passwd", "ftp://example.com/a.jpg", "javascript:alert(1)", "https://" + strings.Repeat("a", 2050) + ".com/"} {
		rec := f.post(t, &http.Client{}, allAccessUser(), urlPayload(u))
		assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "%q: %s", u, rec.Body.String())
	}
}

func TestUploadFileCoverFromURL_RejectsBadResponses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		status      int
		contentType string
		body        func(t *testing.T) []byte
		wantStatus  int
		wantCode    string
		wantMessage string
	}{
		{
			name: "upstream error status", status: http.StatusNotFound, contentType: "text/html",
			body:       func(*testing.T) []byte { return []byte("<html>not found</html>") },
			wantStatus: http.StatusBadGateway, wantCode: "upstream_error", wantMessage: "The server at this URL answered with status 404.",
		},
		{
			name: "html page", status: http.StatusOK, contentType: "text/html",
			body:       func(*testing.T) []byte { return []byte("<html><body>an image page</body></html>") },
			wantStatus: http.StatusUnprocessableEntity, wantCode: "validation_error", wantMessage: "This URL does not point to a JPEG, PNG, or WebP image.",
		},
		{
			name: "svg labeled as an image", status: http.StatusOK, contentType: "image/svg+xml",
			body:       func(*testing.T) []byte { return []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`) },
			wantStatus: http.StatusUnprocessableEntity, wantCode: "validation_error", wantMessage: "This URL does not point to a JPEG, PNG, or WebP image.",
		},
		{
			name: "larger than the size limit", status: http.StatusOK, contentType: "image/png",
			body: func(t *testing.T) []byte {
				return append(makeTestPNGBytes(t, 2, 2), make([]byte, maxCoverURLBytes)...)
			},
			wantStatus: http.StatusUnprocessableEntity, wantCode: "validation_error", wantMessage: "The image at this URL is larger than 10 MB.",
		},
		{
			name: "decompression bomb", status: http.StatusOK, contentType: "image/png",
			body:       func(*testing.T) []byte { return pngHeaderClaiming(60000, 60000) },
			wantStatus: http.StatusUnprocessableEntity, wantCode: "validation_error", wantMessage: "The image is too large. Covers can be at most 25 megapixels.",
		},
		{
			name: "just over the pixel limit", status: http.StatusOK, contentType: "image/png",
			body:       func(*testing.T) []byte { return pngHeaderClaiming(5001, 5000) },
			wantStatus: http.StatusUnprocessableEntity, wantCode: "validation_error", wantMessage: "The image is too large. Covers can be at most 25 megapixels.",
		},
		{
			name: "truncated image", status: http.StatusOK, contentType: "image/png",
			body: func(t *testing.T) []byte {
				b := makeTestPNGBytes(t, 200, 300)
				return b[:len(b)/2]
			},
			wantStatus: http.StatusUnprocessableEntity, wantCode: "validation_error", wantMessage: "The image could not be decoded.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newCoverURLFixture(t, models.FileTypeEPUB)
			srv, _ := imageServer(t, tt.status, tt.contentType, tt.body(t))
			rec := f.post(t, &http.Client{Timeout: 5 * time.Second}, allAccessUser(), urlPayload(srv.URL))
			assertErrorResponse(t, rec, tt.wantStatus, tt.wantCode, tt.wantMessage)
			assert.FileExists(t, filepath.Join(f.dir, "test.epub.cover.jpg"))
		})
	}
}

// A server that can't be reached is the upstream's failure, not the
// request's.
func TestUploadFileCoverFromURL_UnreachableServerIs502(t *testing.T) {
	t.Parallel()
	f := newCoverURLFixture(t, models.FileTypeEPUB)
	srv := httptest.NewServer(http.NotFoundHandler())
	u := srv.URL
	srv.Close()

	rec := f.post(t, &http.Client{Timeout: 5 * time.Second}, allAccessUser(), urlPayload(u))
	assertErrorResponse(t, rec, http.StatusBadGateway, "upstream_error", "Could not download an image from this URL.")
}

// A failure writing the cover after a good download is a server fault.
func TestUploadFileCoverFromURL_WriteFailureIs500(t *testing.T) {
	t.Parallel()
	f := newCoverURLFixture(t, models.FileTypeEPUB)
	obstruction := filepath.Join(f.dir, "test.epub.cover.png")
	require.NoError(t, os.MkdirAll(filepath.Join(obstruction, "child"), 0o755))
	srv, _ := imageServer(t, http.StatusOK, "image/png", makeTestPNGBytes(t, 20, 30))

	rec := f.post(t, &http.Client{Timeout: 5 * time.Second}, allAccessUser(), urlPayload(srv.URL))
	assert.Equal(t, http.StatusInternalServerError, rec.Code, rec.Body.String())
	assert.FileExists(t, filepath.Join(f.dir, "test.epub.cover.jpg"))
}

// The download names the image's own site as the referrer, as a page on
// that site showing the image would, which gets past hotlink protection.
func TestUploadFileCoverFromURL_SendsSameOriginReferer(t *testing.T) {
	t.Parallel()
	f := newCoverURLFixture(t, models.FileTypeEPUB)
	var referer atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		referer.Store(r.Header.Get("Referer"))
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(makeTestPNGBytes(t, 20, 30))
	}))
	t.Cleanup(srv.Close)

	rec := f.post(t, &http.Client{Timeout: 5 * time.Second}, allAccessUser(), urlPayload(srv.URL+"/covers/a.png?token=secret"))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, srv.URL+"/", referer.Load())
}

// A failed download is logged by a fixed category, never by the error's
// text: a *url.Error names the full URL, and a redirect whose Location
// can't be parsed puts that Location, signed query and all, in the inner
// error.
func TestDownloadFailure_NamesNoURL(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "http://[bad host/img.png?token=SECRET")
		w.WriteHeader(http.StatusFound)
	}))
	t.Cleanup(srv.Close)

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL+"/a?sig=SIGNATURE", nil)
	require.NoError(t, err)
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if resp != nil {
		resp.Body.Close()
	}
	require.Error(t, err)
	require.Contains(t, err.Error(), "SECRET", "the raw error does carry the token")

	got := downloadFailure(err)
	assert.NotContains(t, got, "SECRET")
	assert.NotContains(t, got, "SIGNATURE")
	assert.NotEmpty(t, got)
}

// The cover columns are written only while the file is still a main file,
// in the same statement, so a downgrade that lands between a check and the
// write can't leave a supplement with a cover.
func TestUpdateManualFileCover_SkipsSupplements(t *testing.T) {
	t.Parallel()
	f := newCoverURLFixture(t, models.FileTypeEPUB)
	svc := NewService(f.db, appsettings.NewService(f.db))
	_, err := f.db.NewUpdate().Model(f.file).Set("file_role = ?", models.FileRoleSupplement).WherePK().Exec(context.Background())
	require.NoError(t, err)

	name, mime := "test.epub.cover.png", "image/png"
	f.file.CoverImageFilename, f.file.CoverMimeType = &name, &mime
	updated, err := svc.UpdateManualFileCover(context.Background(), f.file)
	require.NoError(t, err)
	assert.False(t, updated)

	stored, err := svc.RetrieveFile(context.Background(), RetrieveFileOptions{ID: &f.file.ID})
	require.NoError(t, err)
	require.NotNil(t, stored.CoverImageFilename)
	assert.Equal(t, "test.epub.cover.jpg", *stored.CoverImageFilename)
}
