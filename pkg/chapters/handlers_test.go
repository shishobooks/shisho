package chapters

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/binder"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/books/review"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

func newTestEcho(t *testing.T) *echo.Echo {
	t.Helper()
	e := echo.New()
	b, err := binder.New()
	require.NoError(t, err)
	e.Binder = b
	return e
}

// seedChapterFile inserts a library, a book, and a main file of fileType
// with the given chapter source, and returns the library and file.
func seedChapterFile(t *testing.T, db *bun.DB, fileType string, chapterSource *string) (*models.Library, *models.File) {
	t.Helper()
	ctx := context.Background()
	library := &models.Library{
		Name:             "Test Library",
		CoverAspectRatio: "book",
	}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)
	book := &models.Book{
		LibraryID:       library.ID,
		Title:           "Test Book",
		Filepath:        t.TempDir(),
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Test Book",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
	}
	_, err = db.NewInsert().Model(book).Exec(ctx)
	require.NoError(t, err)
	file := &models.File{
		LibraryID:     library.ID,
		BookID:        book.ID,
		FileType:      fileType,
		FileRole:      models.FileRoleMain,
		Filepath:      filepath.Join(book.Filepath, "test."+fileType), // the handler writes a sidecar beside it
		FilesizeBytes: 1,
		ChapterSource: chapterSource,
	}
	_, err = db.NewInsert().Model(file).Exec(ctx)
	require.NoError(t, err)
	return library, file
}

// putChapters sends a replace request for file's chapters as a user with
// access to library, and returns the response and the handler's error.
func putChapters(t *testing.T, h *handler, library *models.Library, file *models.File, payload ReplaceChaptersPayload) (*httptest.ResponseRecorder, error) {
	t.Helper()
	body, err := json.Marshal(payload)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPut, "/", bytes.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := newTestEcho(t).NewContext(req, rec)
	c.SetParamNames("id")
	c.SetParamValues(strconv.Itoa(file.ID))
	auth.SetUser(c, &models.User{
		Username:      "testuser",
		PasswordHash:  "hash",
		RoleID:        1,
		IsActive:      true,
		LibraryAccess: []*models.UserLibraryAccess{{LibraryID: &library.ID}},
	})
	err = h.replace(c)
	return rec, err
}

// TestReplaceChapters_TriggersReviewRecompute verifies that a successful PUT
// chapters request calls RecomputeReviewedForFile so that files.reviewed is
// refreshed when "chapters" is in the active audio_fields criteria.
func TestReplaceChapters_TriggersReviewRecompute(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	db := testdb.New(t)

	// An M4B file, since chapters only apply to audio_fields
	library, file := seedChapterFile(t, db, models.FileTypeM4B, nil)

	// Configure criteria: only "chapters" required so adding one chapter makes the file complete
	appSettingsSvc := appsettings.NewService(db)
	err := review.Save(ctx, appSettingsSvc, review.Criteria{
		BookFields:  []string{},
		AudioFields: []string{review.FieldChapters},
	})
	require.NoError(t, err)

	// Build handler with appSettings wired so recompute is active
	h := &handler{
		chapterService: NewService(db),
		bookService:    books.NewService(db, appSettingsSvc),
	}

	dur := int64(0)
	rec, err := putChapters(t, h, library, file, ReplaceChaptersPayload{
		Chapters: []ChapterInput{{Title: "Chapter 1", StartTimestampMs: &dur}},
	})
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, rec.Code)

	// Verify reviewed was recomputed to true (chapters criterion is now satisfied)
	var after models.File
	require.NoError(t, db.NewSelect().Model(&after).Where("f.id = ?", file.ID).Scan(ctx))
	require.NotNil(t, after.Reviewed, "reviewed should not be nil after recompute")
	assert.True(t, *after.Reviewed, "file should be reviewed=true after chapters added with chapters-only criteria")
}

// TestReplaceChapters_MarksChaptersManual verifies that saved chapters
// record a manual source, as every other edited field does, so a later scan
// in scan mode does not put the file's own chapters back over them.
func TestReplaceChapters_MarksChaptersManual(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	db := testdb.New(t)
	fileSource := models.DataSourceMOBIMetadata
	library, file := seedChapterFile(t, db, models.FileTypeAZW3, &fileSource)

	h := &handler{chapterService: NewService(db), bookService: books.NewService(db, appsettings.NewService(db))}
	rec, err := putChapters(t, h, library, file, ReplaceChaptersPayload{Chapters: []ChapterInput{{Title: "Renamed"}}})
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, rec.Code)

	var after models.File
	require.NoError(t, db.NewSelect().Model(&after).Where("f.id = ?", file.ID).Scan(ctx))
	require.NotNil(t, after.ChapterSource)
	assert.Equal(t, models.DataSourceManual, *after.ChapterSource)
}

// TestValidateChapters verifies that a chapter must start within the file:
// start_page in [0, page_count) and start_timestamp_ms within the duration,
// for top-level and child chapters. A negative start_page is rejected even
// when the file's page count is unknown. The message names the chapter and
// shows positions as the chapter editor does, so the reader can find it.
func TestValidateChapters(t *testing.T) {
	t.Parallel()

	intPtr := func(v int) *int { return &v }
	int64Ptr := func(v int64) *int64 { return &v }
	float64Ptr := func(v float64) *float64 { return &v }
	pdf := &models.File{FileType: models.FileTypePDF, PageCount: intPtr(10)}
	unknownPageCount := &models.File{FileType: models.FileTypePDF}
	m4b := &models.File{FileType: models.FileTypeM4B, AudiobookDurationSeconds: float64Ptr(3725.5)}

	tests := []struct {
		name     string
		file     *models.File
		chapters []ChapterInput
		wantErr  string
	}{
		{
			name:     "first page is valid",
			file:     pdf,
			chapters: []ChapterInput{{Title: "One", StartPage: intPtr(0)}},
		},
		{
			name:     "last page is valid",
			file:     pdf,
			chapters: []ChapterInput{{Title: "One", StartPage: intPtr(9)}},
		},
		{
			name:     "negative top-level start_page is rejected",
			file:     pdf,
			chapters: []ChapterInput{{Title: "One", StartPage: intPtr(-1)}},
			wantErr:  `"One" starts before the first page.`,
		},
		{
			name: "negative child start_page is rejected",
			file: pdf,
			chapters: []ChapterInput{{
				Title:     "Part",
				StartPage: intPtr(0),
				Children:  []ChapterInput{{Title: "Child", StartPage: intPtr(-1)}},
			}},
			wantErr: `"Child" starts before the first page.`,
		},
		{
			name:     "negative start_page is rejected without a page count",
			file:     unknownPageCount,
			chapters: []ChapterInput{{Title: "One", StartPage: intPtr(-1)}},
			wantErr:  `"One" starts before the first page.`,
		},
		{
			name:     "start_page at page_count is rejected",
			file:     pdf,
			chapters: []ChapterInput{{Title: "One", StartPage: intPtr(10)}},
			wantErr:  `"One" starts on page 11, but the file ends on page 10.`,
		},
		{
			name:     "the largest start_page still gets a positive page number",
			file:     pdf,
			chapters: []ChapterInput{{Title: "One", StartPage: intPtr(math.MaxInt)}},
			wantErr:  `"One" starts on page 9223372036854775808, but the file ends on page 10.`,
		},
		{
			name:     "a chapter at the end of the audio is valid",
			file:     m4b,
			chapters: []ChapterInput{{Title: "Credits", StartTimestampMs: int64Ptr(3725500)}},
		},
		{
			name: "a chapter past the end of the audio is rejected",
			file: m4b,
			chapters: []ChapterInput{
				{Title: "Opening", StartTimestampMs: int64Ptr(0)},
				{Title: "Chapter 7", StartTimestampMs: int64Ptr(14484442)},
			},
			wantErr: `"Chapter 7" starts at 04:01:24.442, but the file ends at 01:02:05.500.`,
		},
		{
			name:     "a chapter with no title is described as such",
			file:     m4b,
			chapters: []ChapterInput{{Title: "  ", StartTimestampMs: int64Ptr(3725501)}},
			wantErr:  `A chapter with no title starts at 01:02:05.501, but the file ends at 01:02:05.500.`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := validateChapters(tt.file, tt.chapters)
			if tt.wantErr == "" {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			var codeErr *errcodes.Error
			require.ErrorAs(t, err, &codeErr)
			assert.Equal(t, http.StatusUnprocessableEntity, codeErr.HTTPCode)
			assert.Equal(t, tt.wantErr, codeErr.Message)
		})
	}
}

// A handler reached with no user in context rejects the request with 401
// instead of skipping the library access check. The route is registered
// without the Authenticate middleware.
func TestList_NoUserInContext_Returns401(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := testdb.New(t)

	library := &models.Library{Name: "Library", CoverAspectRatio: "book"}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)
	book := &models.Book{
		LibraryID:       library.ID,
		Title:           "Audiobook",
		Filepath:        t.TempDir(),
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Audiobook",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
	}
	_, err = db.NewInsert().Model(book).Exec(ctx)
	require.NoError(t, err)
	file := &models.File{
		LibraryID:     library.ID,
		BookID:        book.ID,
		FileType:      models.FileTypeM4B,
		FileRole:      models.FileRoleMain,
		Filepath:      "/tmp/audiobook.m4b",
		FilesizeBytes: 1,
	}
	_, err = db.NewInsert().Model(file).Exec(ctx)
	require.NoError(t, err)

	h := &handler{chapterService: NewService(db), bookService: books.NewService(db, appsettings.NewService(db))}
	e := newTestEcho(t)
	e.HTTPErrorHandler = errcodes.NewHandler().Handle
	e.GET("/books/files/:id/chapters", h.list)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/books/files/%d/chapters", file.ID), nil))
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}
