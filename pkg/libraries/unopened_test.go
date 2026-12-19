package libraries

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/binder"
	"github.com/shishobooks/shisho/pkg/config"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

func TestReplaceUnopenedFiles_ReplacesTheLibrarysCounts(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)
	library := seedLibraryWithContent(ctx, t, db, "Comics").LibraryID
	other := seedLibraryWithContent(ctx, t, db, "Other").LibraryID

	require.NoError(t, svc.ReplaceUnopenedFiles(ctx, library, []UnopenedFileCount{{Extension: "cbr", FileCount: 12}, {Extension: "txt", FileCount: 1}}))
	require.NoError(t, svc.ReplaceUnopenedFiles(ctx, other, []UnopenedFileCount{{Extension: "cb7", FileCount: 2}}))
	// The next Scan found fewer, and no text files.
	require.NoError(t, svc.ReplaceUnopenedFiles(ctx, library, []UnopenedFileCount{{Extension: "cbr", FileCount: 3}}))

	counts, err := svc.ListUnopenedFiles(ctx, library, 0)
	require.NoError(t, err)
	assert.Equal(t, []UnopenedFileCount{{Extension: "cbr", FileCount: 3}}, counts)
	counts, err = svc.ListUnopenedFiles(ctx, other, 0)
	require.NoError(t, err)
	assert.Equal(t, []UnopenedFileCount{{Extension: "cb7", FileCount: 2}}, counts)

	require.NoError(t, svc.ReplaceUnopenedFiles(ctx, library, nil))
	counts, err = svc.ListUnopenedFiles(ctx, library, 0)
	require.NoError(t, err)
	assert.Empty(t, counts)
}

// newUnopenedTestServer serves the unopened-file routes as the server
// mounts them, with user standing in for the Authenticate middleware.
func newUnopenedTestServer(t *testing.T, db *bun.DB, user *models.User) *echo.Echo {
	t.Helper()
	e := echo.New()
	b, err := binder.New()
	require.NoError(t, err)
	e.Binder = b
	e.HTTPErrorHandler = errcodes.NewHandler().Handle

	cfg := config.NewForTest()
	authMiddleware := auth.NewMiddleware(auth.NewService(db, cfg.JWTSecret, cfg.SessionDuration()))
	g := e.Group("/libraries")
	g.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			auth.SetUser(c, user)
			return next(c)
		}
	})
	RegisterUnopenedFileRoutes(g, db, authMiddleware)
	return e
}

func listUnopened(t *testing.T, e *echo.Echo, libraryID int) (int, []UnopenedFileCount) {
	t.Helper()
	rr := httptest.NewRecorder()
	e.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/libraries/"+strconv.Itoa(libraryID)+"/unopened-files", nil))
	var counts []UnopenedFileCount
	if rr.Code == http.StatusOK {
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &counts), rr.Body.String())
	}
	return rr.Code, counts
}

func dismissUnopened(t *testing.T, e *echo.Echo, libraryID int, extension string) int {
	t.Helper()
	rr := httptest.NewRecorder()
	e.ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/libraries/"+strconv.Itoa(libraryID)+"/unopened-files/"+extension+"/dismiss", nil))
	return rr.Code
}

func TestUnopenedFiles_DismissingHidesAnExtensionForThatUserAndLibrary(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)
	library := seedLibraryWithContent(ctx, t, db, "Comics").LibraryID
	other := seedLibraryWithContent(ctx, t, db, "Other").LibraryID
	require.NoError(t, svc.ReplaceUnopenedFiles(ctx, library, []UnopenedFileCount{{Extension: "cbr", FileCount: 12}, {Extension: "cb7", FileCount: 2}}))
	require.NoError(t, svc.ReplaceUnopenedFiles(ctx, other, []UnopenedFileCount{{Extension: "cbr", FileCount: 4}}))

	admin := seedUser(ctx, t, db, models.RoleAdmin, true)
	second := seedSecondAdmin(ctx, t, db)
	asAdmin := newUnopenedTestServer(t, db, admin)
	asSecond := newUnopenedTestServer(t, db, second)

	status, counts := listUnopened(t, asAdmin, library)
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, []UnopenedFileCount{{Extension: "cb7", FileCount: 2}, {Extension: "cbr", FileCount: 12}}, counts)

	assert.Equal(t, http.StatusNoContent, dismissUnopened(t, asAdmin, library, "cbr"))
	// Dismissing twice is the same as once.
	assert.Equal(t, http.StatusNoContent, dismissUnopened(t, asAdmin, library, "CBR"))

	_, counts = listUnopened(t, asAdmin, library)
	assert.Equal(t, []UnopenedFileCount{{Extension: "cb7", FileCount: 2}}, counts, "another extension still shows")
	_, counts = listUnopened(t, asAdmin, other)
	assert.Equal(t, []UnopenedFileCount{{Extension: "cbr", FileCount: 4}}, counts, "another library still shows")
	_, counts = listUnopened(t, asSecond, library)
	assert.Equal(t, []UnopenedFileCount{{Extension: "cb7", FileCount: 2}, {Extension: "cbr", FileCount: 12}}, counts, "another user still sees it")
}

func TestUnopenedFiles_RequireConfigWrite(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	library := seedLibraryWithContent(ctx, t, db, "Comics").LibraryID
	require.NoError(t, NewService(db).ReplaceUnopenedFiles(ctx, library, []UnopenedFileCount{{Extension: "cbr", FileCount: 12}}))

	// An editor can manage libraries but can't install plugins.
	editor := seedUser(ctx, t, db, models.RoleEditor, true)
	e := newUnopenedTestServer(t, db, editor)

	status, _ := listUnopened(t, e, library)
	assert.Equal(t, http.StatusForbidden, status)
	assert.Equal(t, http.StatusForbidden, dismissUnopened(t, e, library, "cbr"))
}

func TestUnopenedFiles_RequireLibraryAccess(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	library := seedLibraryWithContent(ctx, t, db, "Comics").LibraryID
	require.NoError(t, NewService(db).ReplaceUnopenedFiles(ctx, library, []UnopenedFileCount{{Extension: "cbr", FileCount: 12}}))

	admin := seedUser(ctx, t, db, models.RoleAdmin, false)
	e := newUnopenedTestServer(t, db, admin)

	status, _ := listUnopened(t, e, library)
	assert.Equal(t, http.StatusForbidden, status)
	assert.Equal(t, http.StatusForbidden, dismissUnopened(t, e, library, "cbr"))
}

func TestUnopenedFiles_DismissRejectsAnExtensionThatCantBeCounted(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	library := seedLibraryWithContent(ctx, t, db, "Comics").LibraryID
	admin := seedUser(ctx, t, db, models.RoleAdmin, true)
	e := newUnopenedTestServer(t, db, admin)

	assert.Equal(t, http.StatusUnprocessableEntity, dismissUnopened(t, e, library, "c-b-r"))
}

func TestUnopenedFiles_DismissOnALibraryThatDoesntExistIsNotFound(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	admin := seedUser(ctx, t, db, models.RoleAdmin, true)
	e := newUnopenedTestServer(t, db, admin)

	assert.Equal(t, http.StatusNotFound, dismissUnopened(t, e, 999999, "cbr"))
}

func TestUnopenedFiles_DismissFailsWhenTheDatabaseDoes(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	library := seedLibraryWithContent(ctx, t, db, "Comics").LibraryID
	admin := seedUser(ctx, t, db, models.RoleAdmin, true)
	e := newUnopenedTestServer(t, db, admin)
	_, err := db.ExecContext(ctx, "DROP TABLE unopened_file_dismissals")
	require.NoError(t, err)

	assert.Equal(t, http.StatusInternalServerError, dismissUnopened(t, e, library, "cbr"))
}

// seedSecondAdmin adds another admin with access to every library, beside
// the one seedUser makes.
func seedSecondAdmin(ctx context.Context, t *testing.T, db *bun.DB) *models.User {
	t.Helper()
	first := &models.User{}
	require.NoError(t, db.NewSelect().Model(first).Where("username = ?", models.RoleAdmin+"-user").Scan(ctx))
	u := &models.User{Username: "second-admin", PasswordHash: "unused", RoleID: first.RoleID, IsActive: true}
	_, err := db.NewInsert().Model(u).Returning("*").Exec(ctx)
	require.NoError(t, err)
	require.NoError(t, db.NewSelect().Model(u).Relation("Role").Relation("Role.Permissions").Where("u.id = ?", u.ID).Scan(ctx))
	u.LibraryAccess = []*models.UserLibraryAccess{{UserID: u.ID}}
	return u
}
