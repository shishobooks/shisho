package books

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/cbzpages"
	"github.com/shishobooks/shisho/pkg/config"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/pdfpages"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// createTestCBZWithPages creates a test CBZ file with the specified number of pages.
//
//nolint:unparam // numPages is always 5 in tests but kept for clarity and potential future use
func createTestCBZWithPages(t *testing.T, path string, numPages int) {
	t.Helper()

	f, err := os.Create(path)
	require.NoError(t, err)
	defer f.Close()

	w := zip.NewWriter(f)

	// Create test images
	img := image.NewRGBA(image.Rect(0, 0, 100, 150))
	c := color.RGBA{R: 100, G: 150, B: 200, A: 255}
	for y := 0; y < 150; y++ {
		for x := 0; x < 100; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90})
	imgData := buf.Bytes()

	// Add pages
	for i := 0; i < numPages; i++ {
		pageWriter, err := w.Create(filepath.Join("images", "page_"+strconv.Itoa(i)+".jpg"))
		require.NoError(t, err)
		_, err = pageWriter.Write(imgData)
		require.NoError(t, err)
	}

	require.NoError(t, w.Close())
}

func TestUpdateFileCoverPage(t *testing.T) {
	t.Parallel()
	t.Run("sets cover page and extracts cover image", func(t *testing.T) {
		t.Parallel()
		db := testdb.New(t)
		ctx := context.Background()
		cfg := &config.Config{CacheDir: t.TempDir()}
		e := echo.New()
		bookService := NewService(db, appsettings.NewService(db))
		pageCache := cbzpages.NewCache(cfg.CacheDir)

		h := &handler{
			bookService: bookService,
			pageCache:   pageCache,
		}

		// Create test library
		library := &models.Library{
			Name:             "Test Library",
			CoverAspectRatio: "book",
		}
		_, err := db.NewInsert().Model(library).Exec(ctx)
		require.NoError(t, err)

		// Create book directory
		bookDir := filepath.Join(t.TempDir(), "Test Book")
		err = os.MkdirAll(bookDir, 0755)
		require.NoError(t, err)

		// Create test CBZ file with 5 pages
		cbzPath := filepath.Join(bookDir, "test.cbz")
		createTestCBZWithPages(t, cbzPath, 5)

		// Create book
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

		// Create file
		pageCount := 5
		file := &models.File{
			LibraryID:     library.ID,
			BookID:        book.ID,
			FileType:      models.FileTypeCBZ,
			FileRole:      models.FileRoleMain,
			Filepath:      cbzPath,
			FilesizeBytes: 1000,
			PageCount:     &pageCount,
		}
		_, err = db.NewInsert().Model(file).Exec(ctx)
		require.NoError(t, err)

		// Make request to set cover page to page 2 (0-indexed)
		payload := map[string]int{"page": 2}
		body, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPut, "/", bytes.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		setAllAccessUser(c)
		c.SetParamNames("id")
		c.SetParamValues(strconv.Itoa(file.ID))

		err = h.updateFileCoverPage(c)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, rec.Code)

		// Verify file was updated
		var updatedFile models.File
		err = db.NewSelect().Model(&updatedFile).Where("id = ?", file.ID).Scan(ctx)
		require.NoError(t, err)

		require.NotNil(t, updatedFile.CoverPage)
		assert.Equal(t, 2, *updatedFile.CoverPage)
		assert.NotNil(t, updatedFile.CoverMimeType)
		assert.NotNil(t, updatedFile.CoverSource)
		assert.Equal(t, models.DataSourceManual, *updatedFile.CoverSource)
		assert.NotNil(t, updatedFile.CoverImageFilename)

		// Verify cover file was created
		coverPath := filepath.Join(bookDir, *updatedFile.CoverImageFilename)
		_, err = os.Stat(coverPath)
		assert.NoError(t, err, "Cover file should exist at %s", coverPath)
	})

	t.Run("returns 422 for invalid page number", func(t *testing.T) {
		t.Parallel()
		db := testdb.New(t)
		ctx := context.Background()
		cfg := &config.Config{CacheDir: t.TempDir()}
		e := echo.New()
		bookService := NewService(db, appsettings.NewService(db))
		pageCache := cbzpages.NewCache(cfg.CacheDir)

		h := &handler{
			bookService: bookService,
			pageCache:   pageCache,
		}

		// Create test library
		library := &models.Library{
			Name:             "Test Library",
			CoverAspectRatio: "book",
		}
		_, err := db.NewInsert().Model(library).Exec(ctx)
		require.NoError(t, err)

		// Create book directory
		bookDir := filepath.Join(t.TempDir(), "Test Book")
		err = os.MkdirAll(bookDir, 0755)
		require.NoError(t, err)

		// Create test CBZ file with 5 pages
		cbzPath := filepath.Join(bookDir, "test.cbz")
		createTestCBZWithPages(t, cbzPath, 5)

		// Create book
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

		// Create file
		pageCount := 5
		file := &models.File{
			LibraryID:     library.ID,
			BookID:        book.ID,
			FileType:      models.FileTypeCBZ,
			FileRole:      models.FileRoleMain,
			Filepath:      cbzPath,
			FilesizeBytes: 1000,
			PageCount:     &pageCount,
		}
		_, err = db.NewInsert().Model(file).Exec(ctx)
		require.NoError(t, err)

		// Request page 10 which is out of bounds
		payload := map[string]int{"page": 10}
		body, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPut, "/", bytes.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		setAllAccessUser(c)
		c.SetParamNames("id")
		c.SetParamValues(strconv.Itoa(file.ID))

		err = h.updateFileCoverPage(c)
		require.Error(t, err)
	})

	t.Run("returns 422 for negative page number", func(t *testing.T) {
		t.Parallel()
		db := testdb.New(t)
		ctx := context.Background()
		cfg := &config.Config{CacheDir: t.TempDir()}
		e := echo.New()
		bookService := NewService(db, appsettings.NewService(db))
		pageCache := cbzpages.NewCache(cfg.CacheDir)

		h := &handler{
			bookService: bookService,
			pageCache:   pageCache,
		}

		// Create test library
		library := &models.Library{
			Name:             "Test Library",
			CoverAspectRatio: "book",
		}
		_, err := db.NewInsert().Model(library).Exec(ctx)
		require.NoError(t, err)

		// Create book directory
		bookDir := filepath.Join(t.TempDir(), "Test Book")
		err = os.MkdirAll(bookDir, 0755)
		require.NoError(t, err)

		// Create test CBZ file with 5 pages
		cbzPath := filepath.Join(bookDir, "test.cbz")
		createTestCBZWithPages(t, cbzPath, 5)

		// Create book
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

		// Create file
		pageCount := 5
		file := &models.File{
			LibraryID:     library.ID,
			BookID:        book.ID,
			FileType:      models.FileTypeCBZ,
			FileRole:      models.FileRoleMain,
			Filepath:      cbzPath,
			FilesizeBytes: 1000,
			PageCount:     &pageCount,
		}
		_, err = db.NewInsert().Model(file).Exec(ctx)
		require.NoError(t, err)

		// Request page -1 which is invalid
		payload := map[string]int{"page": -1}
		body, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPut, "/", bytes.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		setAllAccessUser(c)
		c.SetParamNames("id")
		c.SetParamValues(strconv.Itoa(file.ID))

		err = h.updateFileCoverPage(c)
		require.Error(t, err)
	})

	t.Run("accepts PDF file type", func(t *testing.T) {
		t.Parallel()
		db := testdb.New(t)
		ctx := context.Background()
		cfg := &config.Config{CacheDir: t.TempDir()}
		e := echo.New()
		bookService := NewService(db, appsettings.NewService(db))
		pdfPageCache := pdfpages.NewCache(cfg.CacheDir, 150, 85)

		h := &handler{
			bookService:  bookService,
			pdfPageCache: pdfPageCache,
		}

		library := &models.Library{
			Name:             "Test Library",
			CoverAspectRatio: "book",
		}
		_, err := db.NewInsert().Model(library).Exec(ctx)
		require.NoError(t, err)

		bookDir := filepath.Join(t.TempDir(), "Test Book")
		err = os.MkdirAll(bookDir, 0755)
		require.NoError(t, err)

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

		pageCount := 10
		file := &models.File{
			LibraryID:     library.ID,
			BookID:        book.ID,
			FileType:      models.FileTypePDF,
			FileRole:      models.FileRoleMain,
			Filepath:      filepath.Join(bookDir, "test.pdf"),
			FilesizeBytes: 1000,
			PageCount:     &pageCount,
		}
		_, err = db.NewInsert().Model(file).Exec(ctx)
		require.NoError(t, err)

		payload := map[string]int{"page": 0}
		body, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPut, "/", bytes.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		setAllAccessUser(c)
		c.SetParamNames("id")
		c.SetParamValues(strconv.Itoa(file.ID))

		err = h.updateFileCoverPage(c)
		// Handler should pass validation but fail at extraction (PDF file doesn't exist on disk).
		// Key: it should NOT return a validation error about file type, and
		// the extraction failure is a server fault, not an errcodes error.
		require.Error(t, err)
		assert.NotContains(t, err.Error(), "does not support page-based covers")
		assert.NotContains(t, err.Error(), "only available for CBZ files")
		assert.Contains(t, err.Error(), "failed to set cover page 0")
		var codeErr *errcodes.Error
		assert.NotErrorAs(t, err, &codeErr, "extraction failure must be a server fault, got %v", err)
	})

	t.Run("returns 422 for file without pages", func(t *testing.T) {
		t.Parallel()
		db := testdb.New(t)
		ctx := context.Background()
		cfg := &config.Config{CacheDir: t.TempDir()}
		e := echo.New()
		bookService := NewService(db, appsettings.NewService(db))
		pageCache := cbzpages.NewCache(cfg.CacheDir)

		h := &handler{
			bookService: bookService,
			pageCache:   pageCache,
		}

		// Create test library
		library := &models.Library{
			Name:             "Test Library",
			CoverAspectRatio: "book",
		}
		_, err := db.NewInsert().Model(library).Exec(ctx)
		require.NoError(t, err)

		// Create book directory
		bookDir := filepath.Join(t.TempDir(), "Test Book")
		err = os.MkdirAll(bookDir, 0755)
		require.NoError(t, err)

		// Create a fake EPUB file
		epubPath := filepath.Join(bookDir, "test.epub")
		err = os.WriteFile(epubPath, []byte("fake epub content"), 0644)
		require.NoError(t, err)

		// Create book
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

		// Create EPUB file record
		file := &models.File{
			LibraryID:     library.ID,
			BookID:        book.ID,
			FileType:      models.FileTypeEPUB,
			FileRole:      models.FileRoleMain,
			Filepath:      epubPath,
			FilesizeBytes: 17,
		}
		_, err = db.NewInsert().Model(file).Exec(ctx)
		require.NoError(t, err)

		// Try to set cover page for EPUB file
		payload := map[string]int{"page": 0}
		body, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPut, "/", bytes.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		setAllAccessUser(c)
		c.SetParamNames("id")
		c.SetParamValues(strconv.Itoa(file.ID))

		err = h.updateFileCoverPage(c)
		require.Error(t, err)
	})

	t.Run("returns 404 for non-existent file", func(t *testing.T) {
		db := testdb.New(t)
		cfg := &config.Config{CacheDir: t.TempDir()}
		e := echo.New()
		bookService := NewService(db, appsettings.NewService(db))
		pageCache := cbzpages.NewCache(cfg.CacheDir)

		h := &handler{
			bookService: bookService,
			pageCache:   pageCache,
		}

		// Request for non-existent file
		payload := map[string]int{"page": 0}
		body, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPut, "/", bytes.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		setAllAccessUser(c)
		c.SetParamNames("id")
		c.SetParamValues("99999")

		err := h.updateFileCoverPage(c)
		require.Error(t, err)
	})

	t.Run("returns 422 for file with no page count", func(t *testing.T) {
		db := testdb.New(t)
		ctx := context.Background()
		cfg := &config.Config{CacheDir: t.TempDir()}
		e := echo.New()
		bookService := NewService(db, appsettings.NewService(db))
		pageCache := cbzpages.NewCache(cfg.CacheDir)

		h := &handler{
			bookService: bookService,
			pageCache:   pageCache,
		}

		// Create test library
		library := &models.Library{
			Name:             "Test Library",
			CoverAspectRatio: "book",
		}
		_, err := db.NewInsert().Model(library).Exec(ctx)
		require.NoError(t, err)

		// Create book directory
		bookDir := filepath.Join(t.TempDir(), "Test Book")
		err = os.MkdirAll(bookDir, 0755)
		require.NoError(t, err)

		// Create test CBZ file
		cbzPath := filepath.Join(bookDir, "test.cbz")
		createTestCBZWithPages(t, cbzPath, 5)

		// Create book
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

		// Create file WITHOUT page count
		file := &models.File{
			LibraryID:     library.ID,
			BookID:        book.ID,
			FileType:      models.FileTypeCBZ,
			FileRole:      models.FileRoleMain,
			Filepath:      cbzPath,
			FilesizeBytes: 1000,
			PageCount:     nil, // No page count
		}
		_, err = db.NewInsert().Model(file).Exec(ctx)
		require.NoError(t, err)

		// Request should fail since page count is nil
		payload := map[string]int{"page": 0}
		body, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPut, "/", bytes.NewReader(body))
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
		rec := httptest.NewRecorder()
		c := e.NewContext(req, rec)
		setAllAccessUser(c)
		c.SetParamNames("id")
		c.SetParamValues(strconv.Itoa(file.ID))

		err = h.updateFileCoverPage(c)
		require.Error(t, err)
	})
}

// TestUploadFileCover_RejectsFileWithCoverPage verifies that the uploadFileCover
// handler returns a validation error when the target file has CoverPage set,
// since page-based covers (CBZ/PDF) should not be overwritten by uploads.
func TestUploadFileCover_RejectsFileWithCoverPage(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	ctx := context.Background()
	e := echo.New()
	bookService := NewService(db, appsettings.NewService(db))

	h := &handler{
		bookService: bookService,
	}

	// Create test library
	library := &models.Library{
		Name:             "Test Library",
		CoverAspectRatio: "book",
	}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)

	// Create book directory
	bookDir := filepath.Join(t.TempDir(), "Test Book")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

	// Create book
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

	// Create file with CoverPage set (simulates CBZ/PDF)
	coverPage := 0
	file := &models.File{
		LibraryID:     library.ID,
		BookID:        book.ID,
		FileType:      models.FileTypeCBZ,
		FileRole:      models.FileRoleMain,
		Filepath:      filepath.Join(bookDir, "test.cbz"),
		FilesizeBytes: 1000,
		CoverPage:     &coverPage,
	}
	_, err = db.NewInsert().Model(file).Exec(ctx)
	require.NoError(t, err)

	// Build multipart form with a JPEG cover image
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	partHeader := make(textproto.MIMEHeader)
	partHeader.Set("Content-Disposition", `form-data; name="cover"; filename="cover.jpg"`)
	partHeader.Set("Content-Type", "image/jpeg")
	part, err := writer.CreatePart(partHeader)
	require.NoError(t, err)

	// Write a minimal valid JPEG
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	err = jpeg.Encode(part, img, nil)
	require.NoError(t, err)
	writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/", &body)
	req.Header.Set(echo.HeaderContentType, writer.FormDataContentType())
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	setAllAccessUser(c)
	c.SetParamNames("id")
	c.SetParamValues(strconv.Itoa(file.ID))

	err = h.uploadFileCover(c)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Cover upload is not supported")
}

// TestUploadFileCover_RejectsPDFFile verifies that the uploadFileCover handler
// returns a validation error for PDF files, since PDF covers are rendered from
// page content and should not be overwritten.
func TestUploadFileCover_RejectsPDFFile(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	ctx := context.Background()
	e := echo.New()
	bookService := NewService(db, appsettings.NewService(db))

	h := &handler{
		bookService: bookService,
	}

	// Create test library
	library := &models.Library{
		Name:             "Test Library",
		CoverAspectRatio: "book",
	}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)

	bookDir := filepath.Join(t.TempDir(), "Test Book")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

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

	// Create PDF file with CoverPage set (scanner sets cover_page=0 for PDFs)
	pdfCoverPage := 0
	file := &models.File{
		LibraryID:     library.ID,
		BookID:        book.ID,
		FileType:      models.FileTypePDF,
		FileRole:      models.FileRoleMain,
		Filepath:      filepath.Join(bookDir, "test.pdf"),
		FilesizeBytes: 1000,
		CoverPage:     &pdfCoverPage,
	}
	_, err = db.NewInsert().Model(file).Exec(ctx)
	require.NoError(t, err)

	// Build multipart form with a JPEG cover image
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	partHeader := make(textproto.MIMEHeader)
	partHeader.Set("Content-Disposition", `form-data; name="cover"; filename="cover.jpg"`)
	partHeader.Set("Content-Type", "image/jpeg")
	part, err := writer.CreatePart(partHeader)
	require.NoError(t, err)

	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	err = jpeg.Encode(part, img, nil)
	require.NoError(t, err)
	writer.Close()

	req := httptest.NewRequest(http.MethodPost, "/", &body)
	req.Header.Set(echo.HeaderContentType, writer.FormDataContentType())
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	setAllAccessUser(c)
	c.SetParamNames("id")
	c.SetParamValues(strconv.Itoa(file.ID))

	err = h.uploadFileCover(c)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Cover upload is not supported")
}

// newUploadCoverFixture creates an EPUB file row with a valid PNG cover on
// disk and in the database, so an upload test can prove that cover survives
// a rejected or failed replacement.
func newUploadCoverFixture(t *testing.T) (db *bun.DB, e *echo.Echo, user *models.User, file *models.File, prevPath string, prevBytes []byte) {
	t.Helper()
	db = testdb.New(t)
	ctx := context.Background()

	libraryDir := t.TempDir()
	library := &models.Library{Name: "Test Library", CoverAspectRatio: "book"}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)
	book := &models.Book{LibraryID: library.ID, Title: "Book", TitleSource: models.DataSourceFilepath, SortTitle: "Book", SortTitleSource: models.DataSourceFilepath, AuthorSource: models.DataSourceFilepath, Filepath: libraryDir}
	_, err = db.NewInsert().Model(book).Exec(ctx)
	require.NoError(t, err)

	epubPath := filepath.Join(libraryDir, "book.epub")
	require.NoError(t, os.WriteFile(epubPath, []byte("epub content"), 0644))
	file = setupTestFile(t, db, book, models.FileTypeEPUB, epubPath)

	prevPath = filepath.Join(libraryDir, "book.epub.cover.png")
	prevBytes = makeTestPNGBytes(t, 4, 4)
	require.NoError(t, os.WriteFile(prevPath, prevBytes, 0644))
	prevFilename, prevMime, prevSource := "book.epub.cover.png", "image/png", models.DataSourceEPUBMetadata
	file.CoverImageFilename = &prevFilename
	file.CoverMimeType = &prevMime
	file.CoverSource = &prevSource
	_, err = db.NewUpdate().Model(file).Column("cover_image_filename", "cover_mime_type", "cover_source").WherePK().Exec(ctx)
	require.NoError(t, err)

	user = loadUserWithRole(t, db, setupTestUser(t, db, library.ID, true))
	e = setupTestServer(t, db)
	return db, e, user, file, prevPath, prevBytes
}

func makeTestPNGBytes(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{R: 0, G: 0, B: 255, A: 255})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func uploadCoverRequest(t *testing.T, fileID int, contentType, filename string, data []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	partHeader := make(textproto.MIMEHeader)
	partHeader.Set("Content-Disposition", `form-data; name="cover"; filename="`+filename+`"`)
	partHeader.Set("Content-Type", contentType)
	part, err := writer.CreatePart(partHeader)
	require.NoError(t, err)
	_, err = part.Write(data)
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	req := httptest.NewRequest(http.MethodPost, "/books/files/"+strconv.Itoa(fileID)+"/cover", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

func assertUploadCoverUntouched(t *testing.T, db *bun.DB, fileID int, prevPath string, prevBytes []byte) {
	t.Helper()
	got, err := os.ReadFile(prevPath)
	require.NoError(t, err, "the previous cover must still exist")
	assert.Equal(t, prevBytes, got, "the previous cover bytes must be untouched")

	stored, err := NewService(db, appsettings.NewService(db)).RetrieveFile(context.Background(), RetrieveFileOptions{ID: &fileID})
	require.NoError(t, err)
	require.NotNil(t, stored.CoverImageFilename)
	assert.Equal(t, "book.epub.cover.png", *stored.CoverImageFilename)
	assert.Equal(t, "image/png", *stored.CoverMimeType)
	assert.Equal(t, models.DataSourceEPUBMetadata, *stored.CoverSource)
}

// A truncated upload keeps a valid PNG header but no pixel data. It must be
// rejected before the previous cover is touched.
func TestUploadFileCover_RejectsTruncatedImage(t *testing.T) {
	t.Parallel()
	db, e, user, file, prevPath, prevBytes := newUploadCoverFixture(t)

	truncated := makeTestPNGBytes(t, 8, 8)[:33]
	rr := executeRequestWithUser(t, e, uploadCoverRequest(t, file.ID, "image/png", "cover.png", truncated), user)
	require.Equal(t, http.StatusUnprocessableEntity, rr.Code, rr.Body.String())

	assertUploadCoverUntouched(t, db, file.ID, prevPath, prevBytes)
}

// A failed write of the replacement must leave the previous cover readable
// and its metadata unchanged.
func TestUploadFileCover_FailedWriteKeepsPreviousCover(t *testing.T) {
	t.Parallel()
	db, e, user, file, prevPath, prevBytes := newUploadCoverFixture(t)
	// A nonempty directory at the destination can be neither created over
	// nor removed.
	obstruction := filepath.Join(filepath.Dir(prevPath), "book.epub.cover.jpg")
	require.NoError(t, os.Mkdir(obstruction, 0700))
	require.NoError(t, os.WriteFile(filepath.Join(obstruction, "keep"), []byte("x"), 0600))

	jpegData := func() []byte {
		img := image.NewRGBA(image.Rect(0, 0, 8, 8))
		var buf bytes.Buffer
		require.NoError(t, jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}))
		return buf.Bytes()
	}()
	rr := executeRequestWithUser(t, e, uploadCoverRequest(t, file.ID, "image/jpeg", "cover.jpg", jpegData), user)
	require.Equal(t, http.StatusInternalServerError, rr.Code, rr.Body.String())

	assertUploadCoverUntouched(t, db, file.ID, prevPath, prevBytes)
}

// A small file can declare an enormous image, so the header is checked
// against the pixel limit before the image is decoded.
func TestUploadFileCover_RefusesImagesOverThePixelLimit(t *testing.T) {
	t.Parallel()
	for name, data := range map[string][]byte{
		"decompression bomb":        pngHeaderClaiming(60000, 60000),
		"just over the pixel limit": pngHeaderClaiming(5001, 5000),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db, e, user, file, prevPath, prevBytes := newUploadCoverFixture(t)
			rr := executeRequestWithUser(t, e, uploadCoverRequest(t, file.ID, "image/png", "cover.png", data), user)
			assertErrorResponse(t, rr, http.StatusUnprocessableEntity, "validation_error", "The image is too large. Covers can be at most 25 megapixels.")
			assertUploadCoverUntouched(t, db, file.ID, prevPath, prevBytes)
		})
	}
}

// An upload's type comes from its bytes, not the part's label: the web app
// uploads images it fetched from a link, which hosts often label
// application/octet-stream, and a label can't sneak in another format.
func TestUploadFileCover_TypesImageByItsBytes(t *testing.T) {
	t.Parallel()

	t.Run("unlabeled jpeg", func(t *testing.T) {
		t.Parallel()
		_, e, user, file, prevPath, _ := newUploadCoverFixture(t)
		var buf bytes.Buffer
		require.NoError(t, jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil))
		rr := executeRequestWithUser(t, e, uploadCoverRequest(t, file.ID, "application/octet-stream", "cover", buf.Bytes()), user)
		require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
		assert.FileExists(t, filepath.Join(filepath.Dir(prevPath), "book.epub.cover.jpg"))
		assert.NoFileExists(t, prevPath)
	})

	t.Run("gif labeled png", func(t *testing.T) {
		t.Parallel()
		db, e, user, file, prevPath, prevBytes := newUploadCoverFixture(t)
		gif := []byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;")
		rr := executeRequestWithUser(t, e, uploadCoverRequest(t, file.ID, "image/png", "cover.png", gif), user)
		assertErrorResponse(t, rr, http.StatusUnprocessableEntity, "validation_error", "The uploaded file is not a JPEG, PNG, or WebP image.")
		assertUploadCoverUntouched(t, db, file.ID, prevPath, prevBytes)
	})
}

// A supplement has no cover: becoming one deletes it.
func TestUploadFileCover_RefusesSupplements(t *testing.T) {
	t.Parallel()
	db, e, user, file, prevPath, prevBytes := newUploadCoverFixture(t)
	_, err := db.NewUpdate().Model(file).Set("file_role = ?", models.FileRoleSupplement).WherePK().Exec(context.Background())
	require.NoError(t, err)

	rr := executeRequestWithUser(t, e, uploadCoverRequest(t, file.ID, "image/png", "cover.png", makeTestPNGBytes(t, 8, 8)), user)
	assertErrorResponse(t, rr, http.StatusUnprocessableEntity, "invalid_state", "Supplements don't have covers.")
	assertUploadCoverUntouched(t, db, file.ID, prevPath, prevBytes)
}
