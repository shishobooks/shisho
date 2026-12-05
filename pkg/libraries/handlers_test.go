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

// newListTestContext wires up an Echo context for the list handler with the
// libraries service backed by a real DB.
func newListTestContext(t *testing.T, db *bun.DB) (*handler, echo.Context, *httptest.ResponseRecorder) {
	t.Helper()

	e := echo.New()
	b, err := binder.New()
	require.NoError(t, err)
	e.Binder = b
	e.HTTPErrorHandler = errcodes.NewHandler().Handle

	req := httptest.NewRequest(http.MethodGet, "/libraries", nil)
	rr := httptest.NewRecorder()
	c := e.NewContext(req, rr)
	setAllAccessUser(c)

	h := &handler{libraryService: NewService(db)}
	return h, c, rr
}

func TestListLibrariesHandler_ResponseUsesItemsKey(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	ctx := context.Background()

	_ = seedLibraryWithContent(ctx, t, db, "Alpha")

	h, c, rr := newListTestContext(t, db)
	require.NoError(t, h.list(c))
	assert.Equal(t, http.StatusOK, rr.Code)

	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &raw))

	_, hasItems := raw["items"]
	_, hasTotal := raw["total"]
	_, hasLibraries := raw["libraries"]
	assert.True(t, hasItems, "list response must use 'items' key")
	assert.True(t, hasTotal, "list response must have 'total' key")
	assert.False(t, hasLibraries, "list response must NOT use 'libraries' key")
	assert.Len(t, raw, 2, "list response must have exactly 'items' and 'total' keys")
}

// newDeleteTestServer wires up the libraries DELETE route against a real DB
// and a stubbed auth middleware that injects the provided user into the
// request context. Returns the Echo instance plus a record of the route
// callbacks that fired.
func newDeleteTestServer(t *testing.T, db *bun.DB, user *models.User) (*echo.Echo, *deleteCallbacks) {
	t.Helper()

	e := echo.New()
	b, err := binder.New()
	require.NoError(t, err)
	e.Binder = b
	e.HTTPErrorHandler = errcodes.NewHandler().Handle

	// Inject user context middleware that mirrors the real auth middleware.
	stubAuth := func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if user != nil {
				auth.SetUser(c, user)
			}
			return next(c)
		}
	}

	cfg := config.NewForTest()
	authService := auth.NewService(db, cfg.JWTSecret, cfg.SessionDuration())
	authMiddleware := auth.NewMiddleware(authService)

	callbacks := &deleteCallbacks{}
	g := e.Group("/libraries")
	g.Use(stubAuth)
	RegisterRoutes(g, db, authMiddleware, RegisterRoutesOptions{
		OnLibraryChanged: func() { callbacks.changed++ },
		OnLibraryDeleted: func(id int) { callbacks.deleted = append(callbacks.deleted, id) },
	})
	return e, callbacks
}

// deleteCallbacks records the library route callbacks a test server fired.
type deleteCallbacks struct {
	changed int
	deleted []int
}

func seedUser(ctx context.Context, t *testing.T, db *bun.DB, roleName string, allLibraryAccess bool) *models.User {
	t.Helper()

	role := &models.Role{}
	err := db.NewSelect().Model(role).Where("name = ?", roleName).Scan(ctx)
	require.NoError(t, err)

	u := &models.User{
		Username:     roleName + "-user",
		PasswordHash: "unused",
		RoleID:       role.ID,
		IsActive:     true,
		Role:         role,
	}
	_, err = db.NewInsert().Model(u).Returning("*").Exec(ctx)
	require.NoError(t, err)

	// Load permissions so user.HasPermission works inside middleware.
	err = db.NewSelect().Model(u).Relation("Role").Relation("Role.Permissions").Where("u.id = ?", u.ID).Scan(ctx)
	require.NoError(t, err)

	if allLibraryAccess {
		// nil LibraryID means access to all libraries.
		access := &models.UserLibraryAccess{UserID: u.ID, LibraryID: nil}
		_, err = db.NewInsert().Model(access).Returning("*").Exec(ctx)
		require.NoError(t, err)
		u.LibraryAccess = []*models.UserLibraryAccess{access}
	}

	return u
}

func TestDeleteLibraryHandler_HappyPath(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	ctx := context.Background()

	admin := seedUser(ctx, t, db, models.RoleAdmin, true)
	e, callbacks := newDeleteTestServer(t, db, admin)

	seeded := seedLibraryWithContent(ctx, t, db, "Doomed")

	req := httptest.NewRequest(http.MethodDelete, "/libraries/"+strconv.Itoa(seeded.LibraryID), nil)
	rr := httptest.NewRecorder()
	e.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusNoContent, rr.Code)

	count, err := db.NewSelect().Model((*models.Library)(nil)).Where("id = ?", seeded.LibraryID).Count(ctx)
	require.NoError(t, err)
	assert.Zero(t, count, "library should be gone")

	assert.Equal(t, 1, callbacks.changed, "onLibraryChanged should fire once on success")
	assert.Equal(t, []int{seeded.LibraryID}, callbacks.deleted, "onLibraryDeleted should fire once with the library's id")
}

func TestDeleteLibraryHandler_NotFound(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	ctx := context.Background()

	admin := seedUser(ctx, t, db, models.RoleAdmin, true)
	e, callbacks := newDeleteTestServer(t, db, admin)

	req := httptest.NewRequest(http.MethodDelete, "/libraries/99999", nil)
	rr := httptest.NewRecorder()
	e.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusNotFound, rr.Code)
	assert.Empty(t, callbacks.deleted, "onLibraryDeleted must not fire on 404")
}

func TestDeleteLibraryHandler_RequiresWritePermission(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	ctx := context.Background()

	viewer := seedUser(ctx, t, db, models.RoleViewer, true)
	e, callbacks := newDeleteTestServer(t, db, viewer)

	seeded := seedLibraryWithContent(ctx, t, db, "Protected")

	req := httptest.NewRequest(http.MethodDelete, "/libraries/"+strconv.Itoa(seeded.LibraryID), nil)
	rr := httptest.NewRecorder()
	e.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusForbidden, rr.Code)

	count, err := db.NewSelect().Model((*models.Library)(nil)).Where("id = ?", seeded.LibraryID).Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(1), count, "library must survive")

	assert.Zero(t, callbacks.changed, "onLibraryChanged must not fire on 403")
	assert.Empty(t, callbacks.deleted, "onLibraryDeleted must not fire on 403")
}

func TestDeleteLibraryHandler_RequiresLibraryAccess(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	ctx := context.Background()

	editor := seedUser(ctx, t, db, models.RoleEditor, false) // no library access
	e, _ := newDeleteTestServer(t, db, editor)

	seeded := seedLibraryWithContent(ctx, t, db, "NotYours")

	req := httptest.NewRequest(http.MethodDelete, "/libraries/"+strconv.Itoa(seeded.LibraryID), nil)
	rr := httptest.NewRecorder()
	e.ServeHTTP(rr, req)

	assert.Equal(t, http.StatusForbidden, rr.Code)
}

// setAllAccessUser stands in for the Authenticate middleware in handler tests
// that call a handler directly: a user with access to every library. The user
// is not in the database and has no Role, so a test that checks permissions
// or writes rows referencing the user must load a real one instead.
func setAllAccessUser(c echo.Context) {
	auth.SetUser(c, &models.User{ID: 1, LibraryAccess: []*models.UserLibraryAccess{{}}})
}

// The library list reached with no user in context rejects the request with
// 401. Before, it left the library filter nil, which lists every library.
// The route is registered without the Authenticate middleware.
func TestList_NoUserInContext_Returns401(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	_ = seedLibraryWithContent(context.Background(), t, db, "Alpha")

	e := echo.New()
	e.HTTPErrorHandler = errcodes.NewHandler().Handle
	e.GET("/libraries", (&handler{libraryService: NewService(db)}).list)
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/libraries", nil))
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}
