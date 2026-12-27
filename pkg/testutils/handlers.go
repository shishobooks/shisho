package testutils

import (
	"encoding/base64"
	"net/http"
	"os"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/plugins"
	"github.com/shishobooks/shisho/pkg/search"
	"github.com/uptrace/bun"
)

type handler struct {
	db        *bun.DB
	manager   *plugins.Manager
	installer *plugins.Installer
	fileRoot  string
}

// createUserRequest is the request body for creating a test user.
type createUserRequest struct {
	Username string  `json:"username" validate:"required"`
	Password string  `json:"password" validate:"required"`
	Email    *string `json:"email"`
}

// createUserResponse is the response body for creating a test user.
type createUserResponse struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
}

// createUser creates a test user with admin role.
// POST /test/users.
func (h *handler) createUser(c echo.Context) error {
	ctx := c.Request().Context()

	var req createUserRequest
	if err := c.Bind(&req); err != nil {
		return errors.WithStack(err)
	}

	if req.Username == "" || req.Password == "" {
		return errcodes.ValidationError("Username and password are required.")
	}

	// Get admin role
	role := &models.Role{}
	err := h.db.NewSelect().
		Model(role).
		Where("name = ?", models.RoleAdmin).
		Scan(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to get admin role")
	}

	// Hash password
	hashedPassword, err := auth.HashPassword(req.Password)
	if err != nil {
		return errors.Wrap(err, "failed to hash password")
	}

	// Create user
	now := time.Now()
	user := &models.User{
		CreatedAt:    now,
		UpdatedAt:    now,
		Username:     req.Username,
		Email:        req.Email,
		PasswordHash: hashedPassword,
		RoleID:       role.ID,
		IsActive:     true,
	}

	_, err = h.db.NewInsert().Model(user).Exec(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to create user")
	}

	// Grant access to all libraries
	access := &models.UserLibraryAccess{
		UserID:    user.ID,
		LibraryID: nil, // null = all libraries
	}
	_, err = h.db.NewInsert().Model(access).Exec(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to grant library access")
	}

	return c.JSON(http.StatusCreated, createUserResponse{
		ID:       user.ID,
		Username: user.Username,
	})
}

// deleteAllUsersResponse is the response body for deleting all users.
type deleteAllUsersResponse struct {
	Deleted int `json:"deleted"`
}

// deleteAllUsers deletes all users from the database.
// DELETE /test/users.
func (h *handler) deleteAllUsers(c echo.Context) error {
	ctx := c.Request().Context()

	// Delete library access first (foreign key constraint)
	_, err := h.db.NewDelete().
		Model((*models.UserLibraryAccess)(nil)).
		Where("1=1").
		Exec(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to delete library access")
	}

	// Delete all users
	result, err := h.db.NewDelete().
		Model((*models.User)(nil)).
		Where("1=1").
		Exec(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to delete users")
	}

	deleted, _ := result.RowsAffected()

	return c.JSON(http.StatusOK, deleteAllUsersResponse{
		Deleted: int(deleted),
	})
}

// createLibraryRequest is the request body for creating a test library.
type createLibraryRequest struct {
	Name string `json:"name" validate:"required"`
}

// createLibraryResponse is the response body for creating a test library.
type createLibraryResponse struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// createLibrary creates a test library.
// POST /test/libraries.
func (h *handler) createLibrary(c echo.Context) error {
	ctx := c.Request().Context()

	var req createLibraryRequest
	if err := c.Bind(&req); err != nil {
		return errors.WithStack(err)
	}

	if req.Name == "" {
		return errcodes.ValidationError("Name is required.")
	}

	now := time.Now()
	library := &models.Library{
		Name:             req.Name,
		CreatedAt:        now,
		UpdatedAt:        now,
		CoverAspectRatio: "book",
	}

	_, err := h.db.NewInsert().Model(library).Exec(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to create library")
	}

	return c.JSON(http.StatusCreated, createLibraryResponse{
		ID:   library.ID,
		Name: library.Name,
	})
}

// createBookRequest is the request body for creating a test book.
type createBookRequest struct {
	LibraryID int    `json:"libraryId" validate:"required"`
	Title     string `json:"title" validate:"required"`
	Filepath  string `json:"filepath"`
	FileType  string `json:"fileType"` // a models.FileType*, default "epub"
	AuthorID  *int   `json:"authorId"` // Optional author
	SeriesID  *int   `json:"seriesId"` // Optional series
	FileSize  *int64 `json:"fileSize"` // Optional file size in bytes
	PageCount *int   `json:"pageCount"`
	// Optional file name (the file-level title shown in the file row).
	Name *string `json:"name"`
	// Optional M4B audiobook stats. These drive the widest per-file stat
	// payload in the book detail file row (duration, bitrate, codec).
	AudiobookDurationSeconds *float64 `json:"audiobookDurationSeconds"`
	AudiobookBitrateBps      *int     `json:"audiobookBitrateBps"`
	AudiobookCodec           *string  `json:"audiobookCodec"`
	// WithFileOnDisk writes a minimal valid file to a temporary directory and
	// points the file at it, so downloads and the reader get a real file.
	// Only for the "epub", "mobi", and "cbz" file types; filepath is ignored.
	WithFileOnDisk bool `json:"withFileOnDisk"`
	// The size of each page of a CBZ written to disk, 600 by 900 by default.
	// Its page count is pageCount, 3 by default.
	PageWidth  int `json:"pageWidth"`
	PageHeight int `json:"pageHeight"`
	// Base64 PNGs that replace pages of a CBZ written to disk, by 0-indexed
	// page, such as a table of contents page the test rendered as printed text.
	CBZPageImages map[int]string `json:"cbzPageImages"`
	// Filler paragraphs in an EPUB written to disk, for tests that turn pages.
	EPUBParagraphs int `json:"epubParagraphs"`
	// Gives an EPUB written to disk a table of contents with one entry per
	// chapter, for tests of the chapter menu and marks.
	EPUBTOC bool `json:"epubToc"`
	// Writes an EPUB to disk as one file of many short sections, each a
	// table-of-contents entry whose header keeps itself with the text after
	// it, as Standard Ebooks' do, so some headers move to the next page, and
	// a second file opening with a page-tall picture (writeSectionsEPUB).
	EPUBSections bool `json:"epubSections"`
	// Writes an EPUB to disk as fixed-layout, with its pages running right to
	// left if fixedLayoutRTL is set.
	FixedLayout    bool `json:"fixedLayout"`
	FixedLayoutRTL bool `json:"fixedLayoutRTL"`
	// The pages in a fixed-layout EPUB, 8 by default.
	FixedLayoutPages int `json:"fixedLayoutPages"`
}

// createBookResponse is the response body for creating a test book.
type createBookResponse struct {
	ID     int `json:"id"`
	FileID int `json:"fileId"`
}

// createBook creates a test book with a file.
// POST /test/books.
func (h *handler) createBook(c echo.Context) error {
	ctx := c.Request().Context()

	var req createBookRequest
	if err := c.Bind(&req); err != nil {
		return errors.WithStack(err)
	}

	if req.LibraryID == 0 || req.Title == "" {
		return errcodes.ValidationError("libraryId and title are required.")
	}

	now := time.Now()

	// Default filepath and file type
	filepath := req.Filepath
	if filepath == "" {
		filepath = "/test/books/" + req.Title
	}
	fileType := req.FileType
	if fileType == "" {
		fileType = models.FileTypeEPUB
	}
	if req.WithFileOnDisk {
		pages := pageSpec{count: 3, width: 600, height: 900}
		if req.PageCount != nil {
			pages.count = *req.PageCount
		}
		if req.PageWidth > 0 {
			pages.width = req.PageWidth
		}
		if req.PageHeight > 0 {
			pages.height = req.PageHeight
		}
		if len(req.CBZPageImages) > 0 {
			pages.images = make(map[int][]byte, len(req.CBZPageImages))
			for page, encoded := range req.CBZPageImages {
				data, err := base64.StdEncoding.DecodeString(encoded)
				if err != nil {
					return errcodes.ValidationError("cbzPageImages must be base64.")
				}
				pages.images[page] = data
			}
		}
		base, err := writeFileOnDisk(h.fileRoot, fileType, req.Title, pages, epubSpec{
			paragraphs:  req.EPUBParagraphs,
			toc:         req.EPUBTOC,
			sections:    req.EPUBSections,
			fixedLayout: req.FixedLayout,
			rtl:         req.FixedLayoutRTL,
			fixedPages:  req.FixedLayoutPages,
		})
		if err != nil {
			return err
		}
		filepath = base
		if fileType == models.FileTypeCBZ {
			req.PageCount = &pages.count
		}
	}

	// Create book
	book := &models.Book{
		LibraryID:       req.LibraryID,
		Title:           req.Title,
		SortTitle:       req.Title,
		Filepath:        filepath,
		TitleSource:     "test",
		SortTitleSource: "test",
		AuthorSource:    "test",
		CreatedAt:       now,
		UpdatedAt:       now,
	}

	_, err := h.db.NewInsert().Model(book).Exec(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to create book")
	}

	// Create file
	fileSize := int64(1024) // Default 1KB
	if req.FileSize != nil {
		fileSize = *req.FileSize
	}

	file := &models.File{
		LibraryID:                req.LibraryID,
		BookID:                   book.ID,
		Filepath:                 filepath + "." + fileType,
		FileType:                 fileType,
		FileRole:                 models.FileRoleMain,
		FilesizeBytes:            fileSize,
		PageCount:                req.PageCount,
		Name:                     req.Name,
		AudiobookDurationSeconds: req.AudiobookDurationSeconds,
		AudiobookBitrateBps:      req.AudiobookBitrateBps,
		AudiobookCodec:           req.AudiobookCodec,
		CreatedAt:                now,
		UpdatedAt:                now,
	}

	_, err = h.db.NewInsert().Model(file).Exec(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to create file")
	}

	// Link author if provided
	if req.AuthorID != nil {
		author := &models.Author{
			BookID:    book.ID,
			PersonID:  *req.AuthorID,
			SortOrder: 1, // Must be non-zero due to bun nullzero tag
		}
		_, err = h.db.NewInsert().Model(author).Exec(ctx)
		if err != nil {
			return errors.Wrap(err, "failed to link author")
		}
	}

	// Link series if provided
	if req.SeriesID != nil {
		bookSeries := &models.BookSeries{
			BookID:    book.ID,
			SeriesID:  *req.SeriesID,
			SortOrder: 1, // Must be non-zero due to bun nullzero tag
		}
		_, err = h.db.NewInsert().Model(bookSeries).Exec(ctx)
		if err != nil {
			return errors.Wrap(err, "failed to link series")
		}
	}

	// Index the book, and the series it joined, through the production
	// indexer so search sees the same authors, files, and series names it
	// would after an edit or a scan.
	search.NewService(h.db).ReindexAffected(ctx, &search.Affected{BookIDs: []int{book.ID}})

	return c.JSON(http.StatusCreated, createBookResponse{
		ID:     book.ID,
		FileID: file.ID,
	})
}

// createPersonRequest is the request body for creating a test person (author).
type createPersonRequest struct {
	LibraryID int    `json:"libraryId" validate:"required"`
	Name      string `json:"name" validate:"required"`
}

// createPersonResponse is the response body for creating a test person.
type createPersonResponse struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// createPerson creates a test person (can be used as author).
// POST /test/persons.
func (h *handler) createPerson(c echo.Context) error {
	ctx := c.Request().Context()

	var req createPersonRequest
	if err := c.Bind(&req); err != nil {
		return errors.WithStack(err)
	}

	if req.LibraryID == 0 || req.Name == "" {
		return errcodes.ValidationError("libraryId and name are required.")
	}

	now := time.Now()
	person := &models.Person{
		LibraryID:      req.LibraryID,
		Name:           req.Name,
		SortName:       req.Name,
		SortNameSource: "test",
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	_, err := h.db.NewInsert().Model(person).Exec(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to create person")
	}

	return c.JSON(http.StatusCreated, createPersonResponse{
		ID:   person.ID,
		Name: person.Name,
	})
}

// createSeriesRequest is the request body for creating a test series.
type createSeriesRequest struct {
	LibraryID int    `json:"libraryId" validate:"required"`
	Name      string `json:"name" validate:"required"`
}

// createSeriesResponse is the response body for creating a test series.
type createSeriesResponse struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// createSeries creates a test series.
// POST /test/series.
func (h *handler) createSeries(c echo.Context) error {
	ctx := c.Request().Context()

	var req createSeriesRequest
	if err := c.Bind(&req); err != nil {
		return errors.WithStack(err)
	}

	if req.LibraryID == 0 || req.Name == "" {
		return errcodes.ValidationError("libraryId and name are required.")
	}

	now := time.Now()
	series := &models.Series{
		LibraryID:      req.LibraryID,
		Name:           req.Name,
		SortName:       req.Name,
		NameSource:     "test",
		SortNameSource: "test",
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	_, err := h.db.NewInsert().Model(series).Exec(ctx)
	if err != nil {
		return errors.Wrap(err, "failed to create series")
	}

	// Index the series so search-driven UI (merge combobox, global search)
	// can find it, matching what the series update handler and scanner do.
	if err := search.NewService(h.db).IndexSeries(ctx, series); err != nil {
		return errors.Wrap(err, "failed to index series")
	}

	return c.JSON(http.StatusCreated, createSeriesResponse{
		ID:   series.ID,
		Name: series.Name,
	})
}

// createDeviceRequest is the request body for creating a test Device.
type createDeviceRequest struct {
	UserID     int    `json:"userId" validate:"required"`
	Name       string `json:"name" validate:"required"`
	DeviceType string `json:"deviceType"` // defaults to "browser"
}

// createDeviceResponse is the response body for creating a test Device.
type createDeviceResponse struct {
	ID          string   `json:"id"`
	Credential  string   `json:"credential"`
	Connections []string `json:"connections"`
}

// createDevice creates a test Device.
// POST /test/devices.
func (h *handler) createDevice(c echo.Context) error {
	ctx := c.Request().Context()

	var req createDeviceRequest
	if err := c.Bind(&req); err != nil {
		return errors.WithStack(err)
	}

	if req.UserID == 0 || req.Name == "" {
		return errcodes.ValidationError("userId and name are required.")
	}
	deviceType := req.DeviceType
	if deviceType == "" {
		deviceType = devices.DeviceTypeBrowser
	}

	device, err := devices.NewService(h.db).Create(ctx, req.UserID, req.Name, deviceType)
	if err != nil {
		return errors.Wrap(err, "failed to create device")
	}

	return c.JSON(http.StatusCreated, createDeviceResponse{
		ID:          device.ID,
		Credential:  device.Credential,
		Connections: device.ConnectionNames(),
	})
}

// deleteAllEReaderDataResponse is the response for deleting eReader test data.
type deleteAllEReaderDataResponse struct {
	Libraries int `json:"libraries"`
	Books     int `json:"books"`
	Files     int `json:"files"`
	Devices   int `json:"devices"`
}

// deleteAllEReaderData deletes all eReader-related test data.
// DELETE /test/ereader.
func (h *handler) deleteAllEReaderData(c echo.Context) error {
	ctx := c.Request().Context()

	var resp deleteAllEReaderDataResponse

	// Temporarily disable FK enforcement for bulk cleanup.
	// Several tables have non-cascading FKs that make ordered
	// deletion fragile. Safe in tests (workers=1).
	_, _ = h.db.Exec("PRAGMA foreign_keys = OFF")
	defer h.db.Exec("PRAGMA foreign_keys = ON") //nolint:errcheck

	// Drop jobs still waiting, such as the scan of every library that
	// creating one through the API queues: run after this wipe, it would scan
	// the next test's libraries, which have no paths, and delete their Books
	// as orphaned. A running job is the worker's.
	_, _ = h.db.NewDelete().
		Model((*models.Job)(nil)).
		Where("status = ?", models.JobStatusPending).
		Exec(ctx)

	// Remove files written by POST /test/books with withFileOnDisk.
	if h.fileRoot != "" {
		_ = os.RemoveAll(h.fileRoot)
	}

	// Delete Device short URLs
	_, _ = h.db.NewDelete().
		Model((*devices.DeviceShortURL)(nil)).
		Where("1=1").
		Exec(ctx)

	// Delete what KOReader Devices sent and linked, which the Devices and
	// Files would otherwise take with them by cascade.
	for _, model := range []any{
		(*models.KOReaderHeldEvent)(nil), (*models.KOReaderUnrecognizedBook)(nil),
		(*models.KOReaderPageRow)(nil), (*models.KOReaderPluginEvent)(nil), (*models.KOReaderDocumentLink)(nil), (*models.DocumentHash)(nil),
	} {
		_, _ = h.db.NewDelete().Model(model).Where("1=1").Exec(ctx)
	}

	// Delete Devices
	result, _ := h.db.NewDelete().
		Model((*devices.Device)(nil)).
		Where("1=1").
		Exec(ctx)
	if n, _ := result.RowsAffected(); n > 0 {
		resp.Devices = int(n)
	}

	// Delete authors
	_, _ = h.db.NewDelete().
		Model((*models.Author)(nil)).
		Where("1=1").
		Exec(ctx)

	// Delete narrators
	_, _ = h.db.NewDelete().
		Model((*models.Narrator)(nil)).
		Where("1=1").
		Exec(ctx)

	// Delete book series
	_, _ = h.db.NewDelete().
		Model((*models.BookSeries)(nil)).
		Where("1=1").
		Exec(ctx)

	// Delete book genres
	_, _ = h.db.NewDelete().
		Model((*models.BookGenre)(nil)).
		Where("1=1").
		Exec(ctx)

	// Delete book tags
	_, _ = h.db.NewDelete().
		Model((*models.BookTag)(nil)).
		Where("1=1").
		Exec(ctx)

	// Delete file identifiers
	_, _ = h.db.NewDelete().
		Model((*models.FileIdentifier)(nil)).
		Where("1=1").
		Exec(ctx)

	// Delete files
	result, _ = h.db.NewDelete().
		Model((*models.File)(nil)).
		Where("1=1").
		Exec(ctx)
	if n, _ := result.RowsAffected(); n > 0 {
		resp.Files = int(n)
	}

	// Delete books
	result, _ = h.db.NewDelete().
		Model((*models.Book)(nil)).
		Where("1=1").
		Exec(ctx)
	if n, _ := result.RowsAffected(); n > 0 {
		resp.Books = int(n)
	}

	// Delete series
	_, _ = h.db.NewDelete().
		Model((*models.Series)(nil)).
		Where("1=1").
		Exec(ctx)

	// Delete persons
	_, _ = h.db.NewDelete().
		Model((*models.Person)(nil)).
		Where("1=1").
		Exec(ctx)

	// Delete library paths
	_, _ = h.db.NewDelete().
		Model((*models.LibraryPath)(nil)).
		Where("1=1").
		Exec(ctx)

	// Delete libraries
	result, _ = h.db.NewDelete().
		Model((*models.Library)(nil)).
		Where("1=1").
		Exec(ctx)
	if n, _ := result.RowsAffected(); n > 0 {
		resp.Libraries = int(n)
	}

	return c.JSON(http.StatusOK, resp)
}
