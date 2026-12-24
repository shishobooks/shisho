package jobs

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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
	return createJobAs(t, db, nil, body)
}

// createJobAs posts body to the create handler as an admin who can reach the
// given libraries, or every library when libraryIDs is nil.
func createJobAs(t *testing.T, db *bun.DB, libraryIDs []int, body string) (*httptest.ResponseRecorder, error) {
	t.Helper()
	ctx := context.Background()

	user := &models.User{Username: "jobadmin", PasswordHash: "hash", RoleID: 1, IsActive: true}
	_, err := db.NewInsert().Model(user).Exec(ctx)
	require.NoError(t, err)
	if libraryIDs == nil {
		_, err = db.NewInsert().Model(&models.UserLibraryAccess{UserID: user.ID}).Exec(ctx)
		require.NoError(t, err)
	}
	for _, id := range libraryIDs {
		_, err = db.NewInsert().Model(&models.UserLibraryAccess{UserID: user.ID, LibraryID: &id}).Exec(ctx)
		require.NoError(t, err)
	}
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

// A user who can't reach a library can't queue its jobs, whether or not it
// exists, so the answer doesn't say which libraries exist.
func TestCreate_RejectsJobForLibraryWithoutAccess(t *testing.T) {
	t.Parallel()

	for _, body := range []string{
		`{"type":"scan","library_id":%d,"data":{}}`,
		`{"type":"export","library_id":%d,"data":{}}`,
		`{"type":"recompute_review","library_id":%d,"data":{"clear_overrides":false}}`,
	} {
		t.Run(body, func(t *testing.T) {
			t.Parallel()
			db := testdb.New(t)
			mine := insertTestLibrary(t, db, "Mine")
			theirs := insertTestLibrary(t, db, "Theirs")

			for _, libraryID := range []int{theirs.ID, 9999} {
				_, err := createJobAs(t, db, []int{mine.ID}, fmt.Sprintf(body, libraryID))

				var codeErr *errcodes.Error
				require.ErrorAs(t, err, &codeErr, "want an errcodes error, got %T: %v", err, err)
				assert.Equal(t, http.StatusForbidden, codeErr.HTTPCode)
				assert.Equal(t, errcodes.LibraryAccessDenied().Error(), codeErr.Error())

				_, err = db.NewDelete().Model((*models.User)(nil)).Where("username = ?", "jobadmin").Exec(context.Background())
				require.NoError(t, err)
			}

			count, err := db.NewSelect().Model((*models.Job)(nil)).Where("library_id IS NOT NULL").Count(context.Background())
			require.NoError(t, err)
			assert.Zero(t, count)
		})
	}
}

func TestCreate_ScanOfAccessibleLibraryForRestrictedUser(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	mine := insertTestLibrary(t, db, "Mine")
	insertTestLibrary(t, db, "Theirs")

	rec, err := createJobAs(t, db, []int{mine.ID}, fmt.Sprintf(`{"type":"scan","library_id":%d,"data":{}}`, mine.ID))
	require.NoError(t, err)
	assert.Equal(t, http.StatusOK, rec.Code)
}

// A job that acts on every library needs access to every library: a scan
// with no library_id scans them all, and recompute_review recomputes every
// book whatever library_id it's given.
func TestCreate_RejectsJobForEveryLibraryWithoutAccessToAll(t *testing.T) {
	t.Parallel()

	for _, body := range []string{
		`{"type":"scan","data":{}}`,
		`{"type":"scan","data":{"scan_for_new_metadata":true}}`,
		`{"type":"export","data":{}}`,
		`{"type":"recompute_review","data":{"clear_overrides":true}}`,
		`{"type":"recompute_review","library_id":%[1]d,"data":{"clear_overrides":true}}`,
	} {
		t.Run(body, func(t *testing.T) {
			t.Parallel()
			db := testdb.New(t)
			mine := insertTestLibrary(t, db, "Mine")
			insertTestLibrary(t, db, "Theirs")

			if strings.Contains(body, "%") {
				body = fmt.Sprintf(body, mine.ID)
			}
			_, err := createJobAs(t, db, []int{mine.ID}, body)

			var codeErr *errcodes.Error
			require.ErrorAs(t, err, &codeErr, "want an errcodes error, got %T: %v", err, err)
			assert.Equal(t, http.StatusForbidden, codeErr.HTTPCode)
			assert.Equal(t, "You need access to every library to start this job.", codeErr.Message)

			// Migrations queue jobs of their own; count only the request's.
			count, err := db.NewSelect().Model((*models.Job)(nil)).Where("created_by_user_id IS NOT NULL").Count(context.Background())
			require.NoError(t, err)
			assert.Zero(t, count)
		})
	}
}

func TestCreate_JobForEveryLibraryWithAccessToAll(t *testing.T) {
	t.Parallel()

	for _, body := range []string{
		`{"type":"scan","data":{}}`,
		`{"type":"recompute_review","data":{"clear_overrides":true}}`,
	} {
		t.Run(body, func(t *testing.T) {
			t.Parallel()
			db := testdb.New(t)
			insertTestLibrary(t, db, "Books")

			rec, err := createJob(t, db, body)
			require.NoError(t, err)
			assert.Equal(t, http.StatusOK, rec.Code)
		})
	}
}

// queryRecorder keeps the statements a database runs, in order.
type queryRecorder struct {
	mu      sync.Mutex
	queries []string
}

func (r *queryRecorder) BeforeQuery(ctx context.Context, _ *bun.QueryEvent) context.Context {
	return ctx
}

func (r *queryRecorder) AfterQuery(_ context.Context, event *bun.QueryEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.queries = append(r.queries, event.Query)
}

// The library check and the insert share a transaction, so a library deleted
// between them can't turn the 404 into a failed insert.
func TestCreate_ChecksTheLibraryAndInsertsInOneTransaction(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	lib := insertTestLibrary(t, db, "Books")
	recorder := &queryRecorder{}
	testdb.AddQueryHook(t, db, recorder)

	_, err := createJob(t, db, fmt.Sprintf(`{"type":"scan","library_id":%d,"data":{}}`, lib.ID))
	require.NoError(t, err)

	index := func(match func(q string) bool) int {
		for i, q := range recorder.queries {
			if match(q) {
				return i
			}
		}
		return -1
	}
	check := index(func(q string) bool { return strings.Contains(q, `FROM "libraries"`) })
	insert := index(func(q string) bool { return strings.HasPrefix(q, `INSERT INTO "jobs"`) })
	require.NotEqual(t, -1, check, "the library is checked: %v", recorder.queries)
	require.NotEqual(t, -1, insert, "the job is inserted: %v", recorder.queries)
	require.Less(t, check, insert)

	begin := -1
	for i := check - 1; i >= 0; i-- {
		if recorder.queries[i] == "BEGIN" {
			begin = i
			break
		}
	}
	require.NotEqual(t, -1, begin, "the check runs in a transaction: %v", recorder.queries)
	for _, q := range recorder.queries[begin+1 : insert] {
		assert.NotEqual(t, "COMMIT", q, "the insert is in the check's transaction: %v", recorder.queries)
		assert.NotEqual(t, "ROLLBACK", q, "the insert is in the check's transaction: %v", recorder.queries)
	}
}

// A scan for new metadata can name one plugin to enrich with. Naming one
// without Scan for new metadata, or naming only its scope or its id, is a
// validation error.
func TestCreate_ScanNamingAPlugin(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		data string
		ok   bool
	}{
		{`{"scan_for_new_metadata":true,"plugin_scope":"shisho","plugin_id":"goodreads"}`, true},
		{`{"plugin_scope":"shisho","plugin_id":"goodreads"}`, false},
		{`{"scan_for_new_metadata":false,"plugin_scope":"shisho","plugin_id":"goodreads"}`, false},
		{`{"scan_for_new_metadata":true,"plugin_id":"goodreads"}`, false},
		{`{"scan_for_new_metadata":true,"plugin_scope":"shisho"}`, false},
		{`{"scan_for_new_metadata":true,"plugin_scope":"  ","plugin_id":"goodreads"}`, false},
		{`{"scan_for_new_metadata":true,"plugin_id":" "}`, false},
		{`{"scan_for_new_metadata":true,"plugin_scope":" ","plugin_id":" "}`, false},
		{`{"scan_for_new_metadata":true,"plugin_id":""}`, false},
		{`{"scan_for_new_metadata":true,"plugin_scope":"","plugin_id":""}`, false},
		{`{"scan_for_new_metadata":"yes"}`, false},
	} {
		t.Run(tc.data, func(t *testing.T) {
			t.Parallel()
			db := testdb.New(t)

			rec, err := createJob(t, db, `{"type":"scan","data":`+tc.data+`}`)

			if tc.ok {
				require.NoError(t, err)
				assert.Equal(t, http.StatusOK, rec.Code)
				var job models.Job
				require.NoError(t, db.NewSelect().Model(&job).Where("created_by_user_id IS NOT NULL").Scan(context.Background()))
				require.NoError(t, job.UnmarshalData())
				assert.Equal(t, &models.JobScanData{ScanForNewMetadata: true, PluginScope: "shisho", PluginID: "goodreads"}, job.DataParsed)
				return
			}
			var codeErr *errcodes.Error
			require.ErrorAs(t, err, &codeErr, "want an errcodes error, got %T: %v", err, err)
			assert.Equal(t, http.StatusUnprocessableEntity, codeErr.HTTPCode)
			assert.Equal(t, "validation_error", codeErr.Code)
			count, err := db.NewSelect().Model((*models.Job)(nil)).Where("created_by_user_id IS NOT NULL").Count(context.Background())
			require.NoError(t, err)
			assert.Zero(t, count)
		})
	}
}
