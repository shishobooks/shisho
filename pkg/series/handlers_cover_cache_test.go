package series

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/aliases"
	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/binder"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

func newTestEchoSeries(t *testing.T) *echo.Echo {
	t.Helper()
	e := echo.New()
	b, err := binder.New()
	require.NoError(t, err)
	e.Binder = b
	// Render errors through the production handler so error-path assertions
	// exercise the same status codes and envelope as the real server.
	e.HTTPErrorHandler = errcodes.NewHandler().Handle
	return e
}

// seedSeriesWithCover creates a library, series, book, book_series join row,
// and a file with a real cover image on disk. Returns the series ID.
func seedSeriesWithCover(ctx context.Context, t *testing.T, db *bun.DB) int {
	t.Helper()

	library := &models.Library{
		Name:             "Test Library",
		CoverAspectRatio: "book",
	}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)

	seriesRecord := &models.Series{
		LibraryID:      library.ID,
		Name:           "Test Series",
		NameSource:     string(models.DataSourceFilepath),
		SortName:       "Test Series",
		SortNameSource: string(models.DataSourceFilepath),
	}
	_, err = db.NewInsert().Model(seriesRecord).Exec(ctx)
	require.NoError(t, err)

	bookDir := filepath.Join(t.TempDir(), "Test Book")
	require.NoError(t, os.MkdirAll(bookDir, 0o755))

	book := &models.Book{
		LibraryID:       library.ID,
		Title:           "Test Book",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Test Book",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        bookDir,
	}
	_, err = db.NewInsert().Model(book).Exec(ctx)
	require.NoError(t, err)

	seriesNumber := 1.0
	bookSeries := &models.BookSeries{
		BookID:       book.ID,
		SeriesID:     seriesRecord.ID,
		SeriesNumber: &seriesNumber,
		SortOrder:    1,
	}
	_, err = db.NewInsert().Model(bookSeries).Exec(ctx)
	require.NoError(t, err)

	filePath := filepath.Join(bookDir, "test.epub")
	require.NoError(t, os.WriteFile(filePath, []byte("fake epub"), 0o644))

	coverFilename := "test.epub.cover.jpg"
	coverPath := filepath.Join(bookDir, coverFilename)
	coverFile, err := os.Create(coverPath)
	require.NoError(t, err)
	require.NoError(t, jpeg.Encode(coverFile, image.NewRGBA(image.Rect(0, 0, 10, 10)), nil))
	require.NoError(t, coverFile.Close())

	mimeType := "image/jpeg"
	file := &models.File{
		LibraryID:          library.ID,
		BookID:             book.ID,
		FileType:           models.FileTypeEPUB,
		FileRole:           models.FileRoleMain,
		Filepath:           filePath,
		FilesizeBytes:      1000,
		CoverImageFilename: &coverFilename,
		CoverMimeType:      &mimeType,
	}
	_, err = db.NewInsert().Model(file).Exec(ctx)
	require.NoError(t, err)

	return seriesRecord.ID
}

func TestSeriesList_IncludesCoverCacheKey(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	ctx := context.Background()

	library := &models.Library{
		Name:             "CoverKeyLib",
		CoverAspectRatio: "book",
	}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)

	series1 := &models.Series{
		LibraryID:      library.ID,
		Name:           "Series A",
		NameSource:     string(models.DataSourceFilepath),
		SortName:       "Series A",
		SortNameSource: string(models.DataSourceFilepath),
	}
	_, err = db.NewInsert().Model(series1).Exec(ctx)
	require.NoError(t, err)

	book := &models.Book{
		LibraryID:       library.ID,
		Title:           "Book 1",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Book 1",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        t.TempDir(),
	}
	_, err = db.NewInsert().Model(book).Exec(ctx)
	require.NoError(t, err)

	sn := 1.0
	_, err = db.NewInsert().Model(&models.BookSeries{
		BookID: book.ID, SeriesID: series1.ID, SeriesNumber: &sn, SortOrder: 1,
	}).Exec(ctx)
	require.NoError(t, err)

	coverFilename := "test.cover.jpg"
	mimeType := "image/jpeg"
	file := &models.File{
		LibraryID:          library.ID,
		BookID:             book.ID,
		FileType:           models.FileTypeEPUB,
		FileRole:           models.FileRoleMain,
		Filepath:           filepath.Join(book.Filepath, "test.epub"),
		FilesizeBytes:      1000,
		CoverImageFilename: &coverFilename,
		CoverMimeType:      &mimeType,
	}
	_, err = db.NewInsert().Model(file).Exec(ctx)
	require.NoError(t, err)

	h := &handler{
		seriesService:  NewService(db),
		bookService:    books.NewService(db, appsettings.NewService(db)),
		libraryService: libraries.NewService(db),
		aliasService:   aliases.NewService(db),
	}

	e := newTestEchoSeries(t)
	req := httptest.NewRequest(http.MethodGet, "/series?limit=10&offset=0", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	setAllAccessUser(c)

	require.NoError(t, h.list(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	var resp struct {
		Items []struct {
			ID            int    `json:"id"`
			CoverCacheKey string `json:"cover_cache_key"`
		} `json:"items"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Len(t, resp.Items, 1)

	reloaded := &models.File{}
	require.NoError(t, db.NewSelect().Model(reloaded).Where("f.id = ?", file.ID).Scan(ctx))

	expected := fmt.Sprintf("%d-%d", file.ID, reloaded.UpdatedAt.UnixMilli())
	assert.Equal(t, expected, resp.Items[0].CoverCacheKey)
}

// seriesWithCover seeds a series whose one book has a file with a cover,
// returning the series, the cover cache key the series should report, and a
// handler.
func seriesWithCover(t *testing.T) (*models.Series, string, *handler) {
	t.Helper()
	db := testdb.New(t)
	ctx := context.Background()

	library := &models.Library{
		Name:             "RetrieveCoverLib",
		CoverAspectRatio: "book",
	}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)

	series1 := &models.Series{
		LibraryID:      library.ID,
		Name:           "My Series",
		NameSource:     string(models.DataSourceFilepath),
		SortName:       "My Series",
		SortNameSource: string(models.DataSourceFilepath),
	}
	_, err = db.NewInsert().Model(series1).Exec(ctx)
	require.NoError(t, err)

	book := &models.Book{
		LibraryID:       library.ID,
		Title:           "Book A",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Book A",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        t.TempDir(),
	}
	_, err = db.NewInsert().Model(book).Exec(ctx)
	require.NoError(t, err)

	sn := 1.0
	_, err = db.NewInsert().Model(&models.BookSeries{
		BookID: book.ID, SeriesID: series1.ID, SeriesNumber: &sn, SortOrder: 1,
	}).Exec(ctx)
	require.NoError(t, err)

	coverFilename := "test.cover.jpg"
	mimeType := "image/jpeg"
	file := &models.File{
		LibraryID:          library.ID,
		BookID:             book.ID,
		FileType:           models.FileTypeEPUB,
		FileRole:           models.FileRoleMain,
		Filepath:           filepath.Join(book.Filepath, "test.epub"),
		FilesizeBytes:      1000,
		CoverImageFilename: &coverFilename,
		CoverMimeType:      &mimeType,
	}
	_, err = db.NewInsert().Model(file).Exec(ctx)
	require.NoError(t, err)

	reloaded := &models.File{}
	require.NoError(t, db.NewSelect().Model(reloaded).Where("f.id = ?", file.ID).Scan(ctx))

	h := &handler{
		seriesService:  NewService(db),
		bookService:    books.NewService(db, appsettings.NewService(db)),
		libraryService: libraries.NewService(db),
		aliasService:   aliases.NewService(db),
	}

	return series1, fmt.Sprintf("%d-%d", file.ID, reloaded.UpdatedAt.UnixMilli()), h
}

func TestSeriesRetrieve_IncludesCoverCacheKey(t *testing.T) {
	t.Parallel()
	series1, expected, h := seriesWithCover(t)

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	setAllAccessUser(c)
	c.SetParamNames("id")
	c.SetParamValues(strconv.Itoa(series1.ID))

	require.NoError(t, h.retrieve(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	var resp struct {
		ID            int    `json:"id"`
		CoverCacheKey string `json:"cover_cache_key"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	assert.Equal(t, expected, resp.CoverCacheKey)
}

// The web app keeps an update's response as the series, so it carries the
// cover's key as retrieving it does.
func TestSeriesUpdate_IncludesCoverCacheKey(t *testing.T) {
	t.Parallel()
	series1, expected, h := seriesWithCover(t)

	e := newTestEchoSeries(t)
	req := httptest.NewRequest(http.MethodPatch, "/", strings.NewReader(`{"aliases":["Saga"]}`))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	setAllAccessUser(c)
	c.SetParamNames("id")
	c.SetParamValues(strconv.Itoa(series1.ID))

	require.NoError(t, h.update(c))
	assert.Equal(t, http.StatusOK, rec.Code)

	var resp struct {
		CoverCacheKey string `json:"cover_cache_key"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	assert.Equal(t, expected, resp.CoverCacheKey)
}

func TestSeriesCover_SetsCacheControlImmutable(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	ctx := context.Background()
	e := echo.New()
	h := &handler{
		seriesService:  NewService(db),
		bookService:    books.NewService(db, appsettings.NewService(db)),
		libraryService: libraries.NewService(db),
	}

	seriesID := seedSeriesWithCover(ctx, t, db)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	setAllAccessUser(c)
	c.SetParamNames("id")
	c.SetParamValues(strconv.Itoa(seriesID))

	require.NoError(t, h.seriesCover(c))

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "private, max-age=31536000, immutable", rec.Header().Get("Cache-Control"))
	assert.NotEmpty(t, rec.Header().Get("ETag"))
	// Last-Modified is intentionally NOT emitted: it would re-enable IMS-based
	// revalidation inside http.ServeContent, which can return stale 304s when
	// the series' first book switches to one with an older cover mtime.
	assert.Empty(t, rec.Header().Get("Last-Modified"))
	assert.NotEmpty(t, rec.Body.Bytes())
}

func TestSeriesCover_Returns304WhenIfNoneMatchMatches(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	ctx := context.Background()
	e := echo.New()
	h := &handler{
		seriesService:  NewService(db),
		bookService:    books.NewService(db, appsettings.NewService(db)),
		libraryService: libraries.NewService(db),
	}

	seriesID := seedSeriesWithCover(ctx, t, db)

	// First GET: capture ETag.
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	c1 := e.NewContext(req1, rec1)
	setAllAccessUser(c1)
	c1.SetParamNames("id")
	c1.SetParamValues(strconv.Itoa(seriesID))
	require.NoError(t, h.seriesCover(c1))
	etag := rec1.Header().Get("ETag")
	require.NotEmpty(t, etag)

	// Second GET with If-None-Match.
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set("If-None-Match", etag)
	rec2 := httptest.NewRecorder()
	c2 := e.NewContext(req2, rec2)
	setAllAccessUser(c2)
	c2.SetParamNames("id")
	c2.SetParamValues(strconv.Itoa(seriesID))
	require.NoError(t, h.seriesCover(c2))

	assert.Equal(t, http.StatusNotModified, rec2.Code)
	assert.Empty(t, rec2.Body.Bytes())
	assert.Equal(t, etag, rec2.Header().Get("ETag"))
	assert.Equal(t, "private, max-age=31536000, immutable", rec2.Header().Get("Cache-Control"))
}

func TestSeriesCover_Returns200WhenIfNoneMatchMismatches(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	ctx := context.Background()
	e := echo.New()
	h := &handler{
		seriesService:  NewService(db),
		bookService:    books.NewService(db, appsettings.NewService(db)),
		libraryService: libraries.NewService(db),
	}

	seriesID := seedSeriesWithCover(ctx, t, db)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("If-None-Match", `"stale-etag"`)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	setAllAccessUser(c)
	c.SetParamNames("id")
	c.SetParamValues(strconv.Itoa(seriesID))
	require.NoError(t, h.seriesCover(c))

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.NotEmpty(t, rec.Body.Bytes())
	assert.NotEmpty(t, rec.Header().Get("ETag"))
	assert.NotEqual(t, `"stale-etag"`, rec.Header().Get("ETag"))
}

// Regression: when the series' first book changes to a different book whose
// cover file has an older mtime than the previous first book's cover, a client
// holding the previous cover's ETag must NOT receive 304 — the ETag bakes in
// the selected file's identity, so it bumps even when mtime goes backwards.
func TestSeriesCover_FirstBookChangeInvalidatesEtagEvenWhenNewCoverMtimeIsOlder(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	ctx := context.Background()
	e := echo.New()
	h := &handler{
		seriesService:  NewService(db),
		bookService:    books.NewService(db, appsettings.NewService(db)),
		libraryService: libraries.NewService(db),
	}

	// Seed with book A as the first book.
	seriesID := seedSeriesWithCover(ctx, t, db)

	// Look up the series' library ID so we can add book B in the same library.
	var seriesRecord models.Series
	require.NoError(t, db.NewSelect().Model(&seriesRecord).Where("id = ?", seriesID).Scan(ctx))

	// Add book B (sorts AFTER A), with its cover file's mtime set OLDER than A's.
	bookBDir := filepath.Join(t.TempDir(), "Book B")
	require.NoError(t, os.MkdirAll(bookBDir, 0o755))

	bookB := &models.Book{
		LibraryID:       seriesRecord.LibraryID,
		Title:           "Book B",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Book B",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        bookBDir,
	}
	_, err := db.NewInsert().Model(bookB).Exec(ctx)
	require.NoError(t, err)

	seriesNumberB := 2.0
	_, err = db.NewInsert().Model(&models.BookSeries{
		BookID:       bookB.ID,
		SeriesID:     seriesID,
		SeriesNumber: &seriesNumberB,
		SortOrder:    2,
	}).Exec(ctx)
	require.NoError(t, err)

	bookBFilePath := filepath.Join(bookBDir, "bookB.epub")
	require.NoError(t, os.WriteFile(bookBFilePath, []byte("fake epub"), 0o644))

	bookBCoverFilename := "bookB.epub.cover.jpg"
	bookBCoverPath := filepath.Join(bookBDir, bookBCoverFilename)
	bookBCoverHandle, err := os.Create(bookBCoverPath)
	require.NoError(t, err)
	require.NoError(t, jpeg.Encode(bookBCoverHandle, image.NewRGBA(image.Rect(0, 0, 10, 10)), nil))
	require.NoError(t, bookBCoverHandle.Close())

	mimeType := "image/jpeg"
	bookBFile := &models.File{
		LibraryID:          seriesRecord.LibraryID,
		BookID:             bookB.ID,
		FileType:           models.FileTypeEPUB,
		FileRole:           models.FileRoleMain,
		Filepath:           bookBFilePath,
		FilesizeBytes:      1000,
		CoverImageFilename: &bookBCoverFilename,
		CoverMimeType:      &mimeType,
	}
	_, err = db.NewInsert().Model(bookBFile).Exec(ctx)
	require.NoError(t, err)

	// Give book B's cover an OLDER mtime than book A's cover will have.
	oldTime := time.Now().Add(-48 * time.Hour)
	require.NoError(t, os.Chtimes(bookBCoverPath, oldTime, oldTime))

	// Request the cover: book A is still first, capture its ETag.
	req1 := httptest.NewRequest(http.MethodGet, "/", nil)
	rec1 := httptest.NewRecorder()
	c1 := e.NewContext(req1, rec1)
	setAllAccessUser(c1)
	c1.SetParamNames("id")
	c1.SetParamValues(strconv.Itoa(seriesID))
	require.NoError(t, h.seriesCover(c1))
	require.Equal(t, http.StatusOK, rec1.Code)
	etagA := rec1.Header().Get("ETag")
	require.NotEmpty(t, etagA)

	// Delete book A → book B becomes the first book.
	var bookABookSeries models.BookSeries
	require.NoError(t, db.NewSelect().Model(&bookABookSeries).
		Where("series_id = ? AND book_id != ?", seriesID, bookB.ID).Scan(ctx))
	_, err = db.NewDelete().Model((*models.Book)(nil)).
		Where("id = ?", bookABookSeries.BookID).Exec(ctx)
	require.NoError(t, err)

	// Client revalidates with book A's ETag — must NOT 304; book B's cover is now served.
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set("If-None-Match", etagA)
	rec2 := httptest.NewRecorder()
	c2 := e.NewContext(req2, rec2)
	setAllAccessUser(c2)
	c2.SetParamNames("id")
	c2.SetParamValues(strconv.Itoa(seriesID))
	require.NoError(t, h.seriesCover(c2))

	assert.Equal(t, http.StatusOK, rec2.Code,
		"expected 200 after first-book change (ETag must change with file identity, not just mtime)")
	assert.NotEmpty(t, rec2.Body.Bytes())
	etagB := rec2.Header().Get("ETag")
	assert.NotEmpty(t, etagB)
	assert.NotEqual(t, etagA, etagB, "ETag must change when the selected file changes")
	// Sanity check the ETag format encodes the book B file ID.
	assert.Contains(t, etagB, fmt.Sprintf("%d-", bookBFile.ID))
}

// A series cover that is missing on disk, or a first book with no cover at
// all, returns the errcodes "Series cover not found." 404.
func TestSeriesCover_MissingCover_ReturnsSeriesCoverNotFound(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		clearFilename bool
	}{
		{"cover missing on disk", false},
		{"first book has no cover", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			db := testdb.New(t)
			ctx := context.Background()
			e := newTestEchoSeries(t)
			h := &handler{
				seriesService:  NewService(db),
				bookService:    books.NewService(db, appsettings.NewService(db)),
				libraryService: libraries.NewService(db),
			}

			seriesID := seedSeriesWithCover(ctx, t, db)
			var file models.File
			require.NoError(t, db.NewSelect().Model(&file).Limit(1).Scan(ctx))
			require.NoError(t, os.Remove(filepath.Join(filepath.Dir(file.Filepath), *file.CoverImageFilename)))
			if tt.clearFilename {
				_, err := db.NewUpdate().Model((*models.File)(nil)).
					Set("cover_image_filename = NULL").
					Where("id = ?", file.ID).
					Exec(ctx)
				require.NoError(t, err)
			}

			rec := httptest.NewRecorder()
			c := e.NewContext(httptest.NewRequest(http.MethodGet, "/", nil), rec)
			setAllAccessUser(c)
			c.SetParamNames("id")
			c.SetParamValues(strconv.Itoa(seriesID))
			if err := h.seriesCover(c); err != nil {
				e.HTTPErrorHandler(err, c)
			}

			require.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
			var body struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			assert.Equal(t, "not_found", body.Error.Code)
			assert.Equal(t, "Series cover not found.", body.Error.Message)
		})
	}
}
