package books

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// failingRegrouper is a scanner whose Split, Combine, and Reorder fail
// with err. It records whether a Reorder reached it.
type failingRegrouper struct {
	mockScanner
	err       error
	reordered bool
}

func (r *failingRegrouper) SplitAudioFile(context.Context, int) ([]int, error) {
	return nil, r.err
}

func (r *failingRegrouper) CombineAudioFiles(context.Context, int, []int) error {
	return r.err
}

func (r *failingRegrouper) ReorderAudioTracks(context.Context, int, []int, []int) error {
	r.reordered = true
	return r.err
}

func postReorderTracks(t *testing.T, e *echo.Echo, user *models.User, fileID int, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/books/files/"+strconv.Itoa(fileID)+"/reorder-tracks", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	return executeRequestWithUser(t, e, req, user)
}

// A refusal is a 422 and a conflict a 409, while any other failure, or no
// regrouper at all, is a server fault.
func TestRegroup_ErrorStatuses(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		scanner Scanner
		status  int
	}{
		{"refusal", &failingRegrouper{err: errors.WithStack(ErrCombineMixedTypes)}, http.StatusUnprocessableEntity},
		{"split refusal", &failingRegrouper{err: errors.WithStack(ErrSplitNeedsTracks)}, http.StatusUnprocessableEntity},
		{"reorder refusal", &failingRegrouper{err: errors.WithStack(ErrReorderNeedsTracks)}, http.StatusUnprocessableEntity},
		{"stale", &failingRegrouper{err: errors.WithStack(ErrStaleAudioRegroup)}, http.StatusConflict},
		{"fault", &failingRegrouper{err: errors.New("disk on fire")}, http.StatusInternalServerError},
		{"no regrouper", &mockScanner{}, http.StatusInternalServerError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := testdb.New(t)
			library, book := setupTestLibraryAndBook(t, db)
			first := setupTestFile(t, db, book, models.FileTypeM4B, createTestM4BFile(t, 10))
			second := setupTestFile(t, db, book, models.FileTypeM4B, createTestM4BFile(t, 10))
			user := loadUserWithRole(t, db, setupTestUser(t, db, library.ID, true))
			e := setupTestServerWithScanner(t, db, tc.scanner)

			req := httptest.NewRequest(http.MethodPost, "/books/files/"+strconv.Itoa(first.ID)+"/split", nil)
			rr := executeRequestWithUser(t, e, req, user)
			assert.Equal(t, tc.status, rr.Code, "split: %s", rr.Body.String())

			body := `{"file_ids":[` + strconv.Itoa(first.ID) + `,` + strconv.Itoa(second.ID) + `]}`
			req = httptest.NewRequest(http.MethodPost, "/books/"+strconv.Itoa(book.ID)+"/combine-files", strings.NewReader(body))
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			rr = executeRequestWithUser(t, e, req, user)
			assert.Equal(t, tc.status, rr.Code, "combine: %s", rr.Body.String())

			rr = postReorderTracks(t, e, user, first.ID, `{"listed_track_ids":[1,2],"track_ids":[2,1]}`)
			assert.Equal(t, tc.status, rr.Code, "reorder: %s", rr.Body.String())
		})
	}
}

// A File of another Book is a request value the server rejects.
func TestCombineFiles_FileOfAnotherBook(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	library, book := setupTestLibraryAndBook(t, db)
	first := setupTestFile(t, db, book, models.FileTypeM4B, createTestM4BFile(t, 10))
	user := loadUserWithRole(t, db, setupTestUser(t, db, library.ID, true))
	regrouper := &failingRegrouper{}
	e := setupTestServerWithScanner(t, db, regrouper)

	body := `{"file_ids":[` + strconv.Itoa(first.ID) + `,999999]}`
	req := httptest.NewRequest(http.MethodPost, "/books/"+strconv.Itoa(book.ID)+"/combine-files", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rr := executeRequestWithUser(t, e, req, user)
	require.Equal(t, http.StatusUnprocessableEntity, rr.Code, rr.Body.String())
	assert.Contains(t, rr.Body.String(), "validation_error")
}

// Reordering Tracks needs Books Write: a Viewer is refused before anything
// is reordered.
func TestReorderTracks_NeedsBooksWrite(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	library, book := setupTestLibraryAndBook(t, db)
	file := setupTestFile(t, db, book, models.FileTypeM4B, createTestM4BFile(t, 10))
	viewer := impactUser(t, db, "viewer", models.RoleViewer, library.ID, true)
	regrouper := &failingRegrouper{}
	e := setupTestServerWithScanner(t, db, regrouper)

	rr := postReorderTracks(t, e, viewer, file.ID, `{"listed_track_ids":[1,2],"track_ids":[2,1]}`)
	assert.Equal(t, http.StatusForbidden, rr.Code, rr.Body.String())
	assert.False(t, regrouper.reordered)
}

// An order that gives a Track two places, or isn't of the Tracks listed,
// is a request value the server rejects, and a stale list is a conflict.
func TestReorderTracks_Requests(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	library, book := setupTestLibraryAndBook(t, db)
	file := setupTestFile(t, db, book, models.FileTypeM4B, createTestM4BFile(t, 10))
	user := loadUserWithRole(t, db, setupTestUser(t, db, library.ID, true))

	regrouper := &failingRegrouper{}
	e := setupTestServerWithScanner(t, db, regrouper)
	for _, body := range []string{
		`{"listed_track_ids":[1,2,3],"track_ids":[2,2,1]}`,
		`{"listed_track_ids":[1,2,3],"track_ids":[2,1]}`,
		`{"listed_track_ids":[1,2],"track_ids":[2,3]}`,
	} {
		rr := postReorderTracks(t, e, user, file.ID, body)
		require.Equal(t, http.StatusUnprocessableEntity, rr.Code, "%s: %s", body, rr.Body.String())
		assert.Contains(t, rr.Body.String(), "validation_error")
	}
	assert.False(t, regrouper.reordered)

	stale := &failingRegrouper{err: errors.WithStack(ErrStaleAudioRegroup)}
	rr := postReorderTracks(t, setupTestServerWithScanner(t, db, stale), user, file.ID, `{"listed_track_ids":[1,2],"track_ids":[2,1]}`)
	require.Equal(t, http.StatusConflict, rr.Code, rr.Body.String())
	assert.Contains(t, rr.Body.String(), "Tracks changed")
}
