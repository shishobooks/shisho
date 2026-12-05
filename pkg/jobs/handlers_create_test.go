package jobs

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/binder"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// createJob posts body to the create handler as an admin who can reach every
// library.
func createJob(t *testing.T, db *bun.DB, body string) (*httptest.ResponseRecorder, error) {
	t.Helper()
	ctx := context.Background()

	user := &models.User{Username: "jobadmin", PasswordHash: "hash", RoleID: 1, IsActive: true}
	_, err := db.NewInsert().Model(user).Exec(ctx)
	require.NoError(t, err)
	_, err = db.NewInsert().Model(&models.UserLibraryAccess{UserID: user.ID}).Exec(ctx)
	require.NoError(t, err)
	require.NoError(t, db.NewSelect().Model(user).Relation("Role").Relation("Role.Permissions").Relation("LibraryAccess").Where("u.id = ?", user.ID).Scan(ctx))

	e := echo.New()
	b, err := binder.New()
	require.NoError(t, err)
	e.Binder = b

	req := httptest.NewRequest(http.MethodPost, "/jobs", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	auth.SetUser(c, user)

	h := &handler{jobService: NewService(db), db: db}
	return rec, h.create(c)
}

func TestCreate_ScanOfLibrary(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	lib := insertTestLibrary(t, db, "Books")

	rec, err := createJob(t, db, fmt.Sprintf(`{"type":"scan","library_id":%d,"data":{}}`, lib.ID))
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, rec.Code)
}

// A scan of a library that doesn't exist, such as from a stale library page,
// is a 404 rather than a failed insert.
func TestCreate_RejectsJobForMissingLibrary(t *testing.T) {
	t.Parallel()

	for _, body := range []string{
		`{"type":"scan","library_id":9999,"data":{}}`,
		`{"type":"scan","library_id":9999,"data":{"scan_for_new_metadata":true}}`,
		`{"type":"export","library_id":9999,"data":{}}`,
		`{"type":"recompute_review","library_id":9999,"data":{"clear_overrides":false}}`,
	} {
		t.Run(body, func(t *testing.T) {
			t.Parallel()
			db := testdb.New(t)

			_, err := createJob(t, db, body)

			var codeErr *errcodes.Error
			require.ErrorAs(t, err, &codeErr, "want an errcodes error, got %T: %v", err, err)
			assert.Equal(t, http.StatusNotFound, codeErr.HTTPCode)
			assert.Equal(t, "Library not found.", codeErr.Message)
		})
	}
}

// A failed library lookup must surface as a 500, not the 404 for a missing
// library.
func TestCreate_LibraryLookupFailureIsServerError(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	insertTestLibrary(t, db, "Books")

	_, err := db.ExecContext(context.Background(), "ALTER TABLE libraries RENAME TO libraries_gone")
	require.NoError(t, err)

	_, err = createJob(t, db, `{"type":"scan","library_id":1,"data":{}}`)
	require.Error(t, err)
	var codeErr *errcodes.Error
	assert.NotErrorAs(t, err, &codeErr)
}
