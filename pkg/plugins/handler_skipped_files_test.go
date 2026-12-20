package plugins

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/binder"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/version"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// skippedFilesEnv is one loaded input converter ("hooks-converter", named
// "Test Converter") and a library at root, the folder comics in dir.
type skippedFilesEnv struct {
	t       *testing.T
	db      *bun.DB
	svc     *Service
	mgr     *Manager
	rt      *Runtime
	dir     string
	root    string
	library *models.Library
}

func newSkippedFilesEnv(t *testing.T) *skippedFilesEnv {
	t.Helper()
	mgr, rt := setupHooksTestManager(t, "hooks-converter", "hooks-converter")
	dir := t.TempDir()
	env := &skippedFilesEnv{t: t, db: mgr.service.db, svc: mgr.service, mgr: mgr, rt: rt, dir: dir, root: filepath.Join(dir, "comics")}
	// Installing through the API puts the plugin in the hook order.
	require.NoError(t, env.svc.SetOrder(t.Context(), models.PluginHookInputConverter, []models.PluginHookConfig{
		{Scope: "test", PluginID: "hooks-converter", Mode: models.PluginModeEnabled},
	}))
	env.library = env.addLibrary("Comics", env.root)
	return env
}

func (e *skippedFilesEnv) addLibrary(name string, paths ...string) *models.Library {
	e.t.Helper()
	library := insertTestLibrary(e.t, e.db, name)
	for _, p := range paths {
		lp := &models.LibraryPath{LibraryID: library.ID, Filepath: p, CreatedAt: time.Now(), UpdatedAt: time.Now()}
		_, err := e.db.NewInsert().Model(lp).Exec(e.t.Context())
		require.NoError(e.t, err)
		library.LibraryPaths = append(library.LibraryPaths, lp)
	}
	return library
}

// save writes a file at path and stores a record of the converter's current
// attempt on it, changed by edit, and returns the record.
func (e *skippedFilesEnv) save(path, outcome string, edit func(*models.PluginConversion)) *models.PluginConversion {
	e.t.Helper()
	require.NoError(e.t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(e.t, os.WriteFile(path, []byte("source"), 0o600))
	info, err := os.Stat(path)
	require.NoError(e.t, err)
	attempt, err := e.svc.CurrentConversionAttempt(e.t.Context(), e.rt)
	require.NoError(e.t, err)
	record := &models.PluginConversion{
		Scope:            "test",
		PluginID:         "hooks-converter",
		SourcePath:       path,
		SourceSize:       info.Size(),
		SourceModifiedAt: info.ModTime(),
		PluginVersion:    attempt.Version,
		CodeHash:         attempt.CodeHash,
		SettingsHash:     attempt.SettingsHash,
		Outcome:          outcome,
	}
	if edit != nil {
		edit(record)
	}
	require.NoError(e.t, e.svc.SaveConversion(e.t.Context(), record))
	return record
}

func (e *skippedFilesEnv) listed(library *models.Library) []SkippedFile {
	e.t.Helper()
	converters, err := e.mgr.libraryConverters(e.t.Context(), library)
	require.NoError(e.t, err)
	items, err := skippedFiles(e.t.Context(), e.svc, library, converters, "", "")
	require.NoError(e.t, err)
	return items
}

func skippedPaths(items []SkippedFile) []string {
	paths := make([]string, 0, len(items))
	for _, item := range items {
		paths = append(paths, item.Path)
	}
	return paths
}

func TestSkippedFiles_ListsWhatTheCurrentAttemptSkips(t *testing.T) {
	t.Parallel()
	env := newSkippedFilesEnv(t)
	reason := "It needs a key."

	declined := env.save(env.root+"/skip-a.pdf", models.PluginConversionDeclined, func(r *models.PluginConversion) { r.Reason = &reason })
	env.save(env.root+"/nested/skip-no-reason.pdf", models.PluginConversionDeclined, nil)
	env.save(env.root+"/slow.pdf", models.PluginConversionTimedOut, func(r *models.PluginConversion) { r.Timeouts = MaxConversionTimeouts })

	// None of these are skipped by the converter as it is now.
	env.save(env.root+"/converted.pdf", models.PluginConversionConverted, func(r *models.PluginConversion) {
		r.OutputPath = new(env.root + "/converted.epub")
	})
	env.save(env.root+"/duplicate.pdf", models.PluginConversionDuplicate, func(r *models.PluginConversion) { r.DuplicateType = new("epub") })
	env.save(env.root+"/already-fine.pdf", models.PluginConversionNothingToDo, nil)
	env.save(env.root+"/retrying.pdf", models.PluginConversionTimedOut, func(r *models.PluginConversion) { r.Timeouts = MaxConversionTimeouts - 1 })
	env.save(env.root+"/old-settings.pdf", models.PluginConversionDeclined, func(r *models.PluginConversion) { r.SettingsHash = "other" })
	env.save(env.root+"/old-code.pdf", models.PluginConversionDeclined, func(r *models.PluginConversion) { r.CodeHash = "other" })
	env.save(env.root+"/old-version.pdf", models.PluginConversionDeclined, func(r *models.PluginConversion) { r.PluginVersion = "0.9.0" })
	env.save(env.dir+"/comics-extra/elsewhere.pdf", models.PluginConversionDeclined, nil)

	items := env.listed(env.library)
	assert.ElementsMatch(t, []string{"skip-a.pdf", "nested/skip-no-reason.pdf", "slow.pdf"}, skippedPaths(items))

	var item SkippedFile
	for _, i := range items {
		if i.Path == "skip-a.pdf" {
			item = i
		}
	}
	assert.Equal(t, declined.ID, item.ID)
	assert.Equal(t, env.library.ID, item.LibraryID)
	assert.Equal(t, "Comics", item.LibraryName)
	assert.Equal(t, "test", item.Scope)
	assert.Equal(t, "hooks-converter", item.PluginID)
	assert.Equal(t, "Test Converter", item.PluginName)
	assert.Equal(t, models.PluginConversionDeclined, item.Outcome)
	require.NotNil(t, item.Reason)
	assert.Equal(t, reason, *item.Reason)
	assert.False(t, item.AttemptedAt.IsZero())
}

func TestSkippedFiles_HiddenOnceTheSettingsChange(t *testing.T) {
	t.Parallel()
	env := newSkippedFilesEnv(t)
	env.save(env.root+"/skip.pdf", models.PluginConversionDeclined, nil)
	require.Len(t, env.listed(env.library), 1)

	require.NoError(t, env.svc.SetConfig(t.Context(), "test", "hooks-converter", "key", "new"))
	assert.Empty(t, env.listed(env.library), "the next scan offers the file again")
}

func TestSkippedFiles_HiddenWhileTheConverterIsDisabled(t *testing.T) {
	t.Parallel()

	t.Run("for the library", func(t *testing.T) {
		t.Parallel()
		env := newSkippedFilesEnv(t)
		other := env.addLibrary("Other", env.dir+"/other")
		env.save(env.root+"/skip.pdf", models.PluginConversionDeclined, nil)
		env.save(env.dir+"/other/skip.pdf", models.PluginConversionDeclined, nil)

		require.NoError(t, env.svc.SetLibraryOrder(t.Context(), env.library.ID, models.PluginHookInputConverter, []models.LibraryPluginHookConfig{
			{Scope: "test", PluginID: "hooks-converter", Mode: models.PluginModeDisabled},
		}))
		assert.Empty(t, env.listed(env.library))
		assert.Len(t, env.listed(other), 1, "other libraries still list theirs")
	})

	t.Run("everywhere", func(t *testing.T) {
		t.Parallel()
		env := newSkippedFilesEnv(t)
		env.save(env.root+"/skip.pdf", models.PluginConversionDeclined, nil)
		require.NoError(t, env.svc.SetOrder(t.Context(), models.PluginHookInputConverter, []models.PluginHookConfig{
			{Scope: "test", PluginID: "hooks-converter", Mode: models.PluginModeDisabled},
		}))
		assert.Empty(t, env.listed(env.library))
	})
}

// A source replaced since it was skipped is offered again on the next scan,
// so it leaves the lists, and Try again has nothing to forget.
func TestSkippedFiles_HiddenOnceTheSourceChanges(t *testing.T) {
	t.Parallel()
	env := newSkippedFilesEnv(t)
	h := &handler{service: env.svc, manager: env.mgr}
	record := env.save(env.root+"/skip.pdf", models.PluginConversionDeclined, nil)
	require.Len(t, env.listed(env.library), 1)

	require.NoError(t, os.WriteFile(record.SourcePath, []byte("a good copy"), 0o600))
	assert.Empty(t, env.listed(env.library))
	_, err := env.request(h.retrySkippedFile, nil, http.MethodPost, "/", map[string]string{
		"id": strconv.Itoa(env.library.ID), "skippedFileId": strconv.Itoa(record.ID),
	})
	assertErrcode(t, err, http.StatusNotFound, "not_found", "Skipped file not found.")
}

// The plugin's own page still lists what it skips while it's disabled,
// since enabling it again skips the same files, and they can be retried from
// there. A library's list shows only the converters its scans run.
func TestListPluginSkippedFiles_ListedWhileThePluginIsDisabled(t *testing.T) {
	t.Parallel()
	for name, disable := range map[string]func(env *skippedFilesEnv){
		"turned off": func(env *skippedFilesEnv) {
			env.mgr.UnloadPlugin("test", "hooks-converter")
		},
		"everywhere": func(env *skippedFilesEnv) {
			require.NoError(env.t, env.svc.SetOrder(env.t.Context(), models.PluginHookInputConverter, []models.PluginHookConfig{
				{Scope: "test", PluginID: "hooks-converter", Mode: models.PluginModeDisabled},
			}))
		},
		"for the library": func(env *skippedFilesEnv) {
			require.NoError(env.t, env.svc.SetLibraryOrder(env.t.Context(), env.library.ID, models.PluginHookInputConverter, []models.LibraryPluginHookConfig{
				{Scope: "test", PluginID: "hooks-converter", Mode: models.PluginModeDisabled},
			}))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			env := newSkippedFilesEnv(t)
			h := &handler{service: env.svc, manager: env.mgr}
			record := env.save(env.root+"/skip.pdf", models.PluginConversionDeclined, nil)
			env.save(env.root+"/old-code.pdf", models.PluginConversionDeclined, func(r *models.PluginConversion) { r.CodeHash = "other" })
			disable(env)

			assert.Empty(t, env.listed(env.library), "the library's scans don't run it")
			everywhere := &models.User{ID: 1, LibraryAccess: []*models.UserLibraryAccess{{LibraryID: nil}}}
			rec, err := env.request(h.listPluginSkippedFiles, everywhere, http.MethodGet, "/", map[string]string{"scope": "test", "id": "hooks-converter"})
			require.NoError(t, err)
			resp := decodeSkipped(t, rec)
			assert.Equal(t, []string{"skip.pdf"}, skippedPaths(resp.Items))
			require.Len(t, resp.Items, 1)
			assert.Equal(t, "Test Converter", resp.Items[0].PluginName)

			rec, err = env.request(h.retrySkippedFile, nil, http.MethodPost, "/", map[string]string{
				"id": strconv.Itoa(env.library.ID), "skippedFileId": strconv.Itoa(record.ID),
			})
			require.NoError(t, err)
			assert.Equal(t, http.StatusNoContent, rec.Code)
			rec, err = env.request(h.listPluginSkippedFiles, everywhere, http.MethodGet, "/", map[string]string{"scope": "test", "id": "hooks-converter"})
			require.NoError(t, err)
			assert.Empty(t, decodeSkipped(t, rec).Items, "the retried file leaves the list")
		})
	}
}

func TestSkippedFiles_HiddenOnceTheSourceIsGone(t *testing.T) {
	t.Parallel()
	env := newSkippedFilesEnv(t)
	// A scan keeps this record while the earlier output is on disk.
	record := env.save(env.root+"/gone.pdf", models.PluginConversionDeclined, func(r *models.PluginConversion) {
		r.OutputPath = new(env.root + "/gone.epub")
	})
	require.Len(t, env.listed(env.library), 1)

	require.NoError(t, os.Remove(record.SourcePath))
	assert.Empty(t, env.listed(env.library))

	h := &handler{service: env.svc, manager: env.mgr}
	_, err := env.request(h.retrySkippedFile, nil, http.MethodPost, "/", map[string]string{
		"id": strconv.Itoa(env.library.ID), "skippedFileId": strconv.Itoa(record.ID),
	})
	assertErrcode(t, err, http.StatusNotFound, "not_found", "Skipped file not found.")
}

func TestPathInLibrary(t *testing.T) {
	t.Parallel()
	library := func(paths ...string) *models.Library {
		l := &models.Library{}
		for _, p := range paths {
			l.LibraryPaths = append(l.LibraryPaths, &models.LibraryPath{Filepath: p})
		}
		return l
	}
	for name, tc := range map[string]struct {
		library *models.Library
		path    string
		want    string
		ok      bool
	}{
		"in a folder":                {library("/books"), "/books/a/b.pdf", "a/b.pdf", true},
		"a folder with a trailing /": {library("/books/"), "/books/b.pdf", "b.pdf", true},
		"the innermost folder":       {library("/books", "/books/comics"), "/books/comics/b.pdf", "b.pdf", true},
		"the root folder":            {library("/"), "/b.pdf", "b.pdf", true},
		"a sibling folder":           {library("/books"), "/books-extra/b.pdf", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, ok := pathInLibrary(tc.library, tc.path)
			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.want, got)
		})
	}
}

// request runs handle as user with the given path params and query, and
// returns the response.
func (e *skippedFilesEnv) request(handle echo.HandlerFunc, user *models.User, method, target string, params map[string]string) (*httptest.ResponseRecorder, error) {
	e.t.Helper()
	ec := echo.New()
	b, err := binder.New()
	require.NoError(e.t, err)
	ec.Binder = b
	req := httptest.NewRequest(method, target, nil)
	rec := httptest.NewRecorder()
	c := ec.NewContext(req, rec)
	names := make([]string, 0, len(params))
	values := make([]string, 0, len(params))
	for k, v := range params {
		names = append(names, k)
		values = append(values, v)
	}
	c.SetParamNames(names...)
	c.SetParamValues(values...)
	if user != nil {
		auth.SetUser(c, user)
	}
	return rec, handle(c)
}

func decodeSkipped(t *testing.T, rec *httptest.ResponseRecorder) ListSkippedFilesResponse {
	t.Helper()
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var resp ListSkippedFilesResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	return resp
}

func TestListLibrarySkippedFiles_PagesNewestFirst(t *testing.T) {
	t.Parallel()
	env := newSkippedFilesEnv(t)
	h := &handler{service: env.svc, manager: env.mgr}
	for i := range 3 {
		record := env.save(fmt.Sprintf("%s/skip-%d.pdf", env.root, i), models.PluginConversionDeclined, nil)
		_, err := env.db.NewUpdate().Model(record).
			Set("updated_at = ?", time.Date(2026, 1, 1+i, 0, 0, 0, 0, time.UTC)).
			WherePK().Exec(t.Context())
		require.NoError(t, err)
	}
	params := map[string]string{"id": strconv.Itoa(env.library.ID)}

	rec, err := env.request(h.listLibrarySkippedFiles, nil, http.MethodGet, "/?limit=2", params)
	require.NoError(t, err)
	resp := decodeSkipped(t, rec)
	assert.Equal(t, 3, resp.Total)
	assert.Equal(t, []string{"skip-2.pdf", "skip-1.pdf"}, skippedPaths(resp.Items))

	rec, err = env.request(h.listLibrarySkippedFiles, nil, http.MethodGet, "/?limit=2&offset=2", params)
	require.NoError(t, err)
	resp = decodeSkipped(t, rec)
	assert.Equal(t, 3, resp.Total)
	assert.Equal(t, []string{"skip-0.pdf"}, skippedPaths(resp.Items))
}

func TestListLibrarySkippedFiles_EmptyListIsAnArray(t *testing.T) {
	t.Parallel()
	env := newSkippedFilesEnv(t)
	h := &handler{service: env.svc, manager: env.mgr}
	rec, err := env.request(h.listLibrarySkippedFiles, nil, http.MethodGet, "/", map[string]string{"id": strconv.Itoa(env.library.ID)})
	require.NoError(t, err)
	assert.JSONEq(t, `{"items":[],"total":0}`, rec.Body.String())
}

func TestListLibrarySkippedFiles_UnknownLibrary(t *testing.T) {
	t.Parallel()
	env := newSkippedFilesEnv(t)
	h := &handler{service: env.svc, manager: env.mgr}
	_, err := env.request(h.listLibrarySkippedFiles, nil, http.MethodGet, "/", map[string]string{"id": "99999"})
	assertErrcode(t, err, http.StatusNotFound, "not_found", "Library not found.")

	// Any other failure loading the library is the server's.
	_, err = env.db.ExecContext(t.Context(), `UPDATE libraries SET created_at = 'not a time' WHERE id = ?`, env.library.ID)
	require.NoError(t, err)
	_, err = env.request(h.listLibrarySkippedFiles, nil, http.MethodGet, "/", map[string]string{"id": strconv.Itoa(env.library.ID)})
	assertServerFault(t, err)
}

func TestListPluginSkippedFiles_OnlyAccessibleLibraries(t *testing.T) {
	t.Parallel()
	env := newSkippedFilesEnv(t)
	h := &handler{service: env.svc, manager: env.mgr}
	other := env.addLibrary("Other", env.dir+"/other")
	env.save(env.root+"/mine.pdf", models.PluginConversionDeclined, nil)
	env.save(env.dir+"/other/theirs.pdf", models.PluginConversionDeclined, nil)
	params := map[string]string{"scope": "test", "id": "hooks-converter"}

	limited := &models.User{ID: 1, LibraryAccess: []*models.UserLibraryAccess{{LibraryID: &env.library.ID}}}
	rec, err := env.request(h.listPluginSkippedFiles, limited, http.MethodGet, "/", params)
	require.NoError(t, err)
	resp := decodeSkipped(t, rec)
	assert.Equal(t, 1, resp.Total)
	require.Len(t, resp.Items, 1)
	assert.Equal(t, "mine.pdf", resp.Items[0].Path)
	assert.Equal(t, "Comics", resp.Items[0].LibraryName)

	everywhere := &models.User{ID: 2, LibraryAccess: []*models.UserLibraryAccess{{LibraryID: nil}}}
	rec, err = env.request(h.listPluginSkippedFiles, everywhere, http.MethodGet, "/", params)
	require.NoError(t, err)
	resp = decodeSkipped(t, rec)
	assert.Equal(t, 2, resp.Total)
	assert.ElementsMatch(t, []int{env.library.ID, other.ID}, []int{resp.Items[0].LibraryID, resp.Items[1].LibraryID})

	nowhere := &models.User{ID: 3}
	rec, err = env.request(h.listPluginSkippedFiles, nowhere, http.MethodGet, "/", params)
	require.NoError(t, err)
	assert.JSONEq(t, `{"items":[],"total":0}`, rec.Body.String())

	// Another plugin's page lists none of these.
	rec, err = env.request(h.listPluginSkippedFiles, everywhere, http.MethodGet, "/", map[string]string{"scope": "test", "id": "another"})
	require.NoError(t, err)
	assert.JSONEq(t, `{"items":[],"total":0}`, rec.Body.String())
}

func TestRetrySkippedFile(t *testing.T) {
	t.Parallel()
	env := newSkippedFilesEnv(t)
	h := &handler{service: env.svc, manager: env.mgr}
	record := env.save(env.root+"/skip.pdf", models.PluginConversionDeclined, nil)
	params := map[string]string{"id": strconv.Itoa(env.library.ID), "skippedFileId": strconv.Itoa(record.ID)}

	rec, err := env.request(h.retrySkippedFile, nil, http.MethodPost, "/", params)
	require.NoError(t, err)
	assert.Equal(t, http.StatusNoContent, rec.Code)
	assert.Empty(t, env.listed(env.library), "the file leaves the list")

	// The converter's current attempt no longer skips the source, so the
	// next scan offers it again.
	attempt, err := env.svc.CurrentConversionAttempt(t.Context(), env.rt)
	require.NoError(t, err)
	records, err := env.svc.ListConversionsForPaths(t.Context(), []string{record.SourcePath})
	require.NoError(t, err)
	for _, r := range records {
		assert.False(t, attempt.Skips(r))
	}
}

func TestRetrySkippedFile_NotFound(t *testing.T) {
	t.Parallel()
	env := newSkippedFilesEnv(t)
	h := &handler{service: env.svc, manager: env.mgr}
	other := env.addLibrary("Other", env.dir+"/other")
	inOther := env.save(env.dir+"/other/skip.pdf", models.PluginConversionDeclined, nil)
	converted := env.save(env.root+"/converted.pdf", models.PluginConversionConverted, func(r *models.PluginConversion) {
		r.OutputPath = new(env.root + "/converted.epub")
	})
	retrying := env.save(env.root+"/retrying.pdf", models.PluginConversionTimedOut, func(r *models.PluginConversion) {
		r.Timeouts = MaxConversionTimeouts - 1
	})
	oldSettings := env.save(env.root+"/old-settings.pdf", models.PluginConversionDeclined, func(r *models.PluginConversion) {
		r.SettingsHash = "other"
	})

	for name, recordID := range map[string]int{
		"no such record":                    99999,
		"a record in another library":       inOther.ID,
		"a record of a file it didn't skip": converted.ID,
		"a timeout the next scan retries":   retrying.ID,
		"a skip by other settings":          oldSettings.ID,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := env.request(h.retrySkippedFile, nil, http.MethodPost, "/", map[string]string{
				"id": strconv.Itoa(env.library.ID), "skippedFileId": strconv.Itoa(recordID),
			})
			assertErrcode(t, err, http.StatusNotFound, "not_found", "Skipped file not found.")
		})
	}

	// A record that can't be read is the server's fault, not a 404.
	_, err := env.db.ExecContext(t.Context(), `UPDATE plugin_conversions SET created_at = 'not a time' WHERE id = ?`, inOther.ID)
	require.NoError(t, err)
	_, err = env.request(h.retrySkippedFile, nil, http.MethodPost, "/", map[string]string{
		"id": strconv.Itoa(other.ID), "skippedFileId": strconv.Itoa(inOther.ID),
	})
	assertServerFault(t, err)
}

// A scan that makes a newer attempt on the file between the retry's read and
// its write keeps its record.
func TestForgetSkip_OnlyTheSkipItWasGiven(t *testing.T) {
	t.Parallel()
	env := newSkippedFilesEnv(t)
	record := env.save(env.root+"/skip.pdf", models.PluginConversionDeclined, nil)
	attempt, err := env.svc.CurrentConversionAttempt(t.Context(), env.rt)
	require.NoError(t, err)

	stale := attempt
	stale.SettingsHash = "before"
	forgotten, err := env.svc.ForgetSkip(t.Context(), record.ID, stale)
	require.NoError(t, err)
	assert.False(t, forgotten)

	record.Outcome = models.PluginConversionConverted
	record.OutputPath = new(env.root + "/skip.epub")
	require.NoError(t, env.svc.SaveConversion(t.Context(), record))
	forgotten, err = env.svc.ForgetSkip(t.Context(), record.ID, attempt)
	require.NoError(t, err)
	assert.False(t, forgotten, "the file was converted since")

	records, err := env.svc.ListConversionsForPaths(t.Context(), []string{record.SourcePath})
	require.NoError(t, err)
	require.Len(t, records, 1)
	assert.Equal(t, attempt.CodeHash, records[0].CodeHash)
}

// A disabled converter that needs a newer Shisho wouldn't load, so its page
// lists nothing it would skip, even for a record its files on disk match.
// It sets the global version, so it doesn't call t.Parallel().
func TestListPluginSkippedFiles_NoneForAPluginThatNeedsANewerShisho(t *testing.T) {
	origVersion := version.Version
	version.Version = "1.0.0"
	defer func() { version.Version = origVersion }()

	env := newSkippedFilesEnv(t)
	h := &handler{service: env.svc, manager: env.mgr}
	env.mgr.UnloadPlugin("test", "hooks-converter")
	dir := env.mgr.liveDir("test", "hooks-converter")
	manifestPath := filepath.Join(dir, "manifest.json")
	manifestData, err := os.ReadFile(manifestPath)
	require.NoError(t, err)
	var manifest map[string]any
	require.NoError(t, json.Unmarshal(manifestData, &manifest))
	manifest["minShishoVersion"] = "99.0.0"
	manifestData, err = json.Marshal(manifest)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(manifestPath, manifestData, 0o644))
	mainJS, err := os.ReadFile(filepath.Join(dir, "main.js"))
	require.NoError(t, err)
	record := env.save(env.root+"/skip.pdf", models.PluginConversionDeclined, func(r *models.PluginConversion) {
		r.CodeHash = codeHash(manifestData, mainJS)
	})

	everywhere := &models.User{ID: 1, LibraryAccess: []*models.UserLibraryAccess{{LibraryID: nil}}}
	rec, err := env.request(h.listPluginSkippedFiles, everywhere, http.MethodGet, "/", map[string]string{"scope": "test", "id": "hooks-converter"})
	require.NoError(t, err)
	assert.Empty(t, decodeSkipped(t, rec).Items)
	_, err = env.request(h.retrySkippedFile, nil, http.MethodPost, "/", map[string]string{
		"id": strconv.Itoa(env.library.ID), "skippedFileId": strconv.Itoa(record.ID),
	})
	assertErrcode(t, err, http.StatusNotFound, "not_found", "Skipped file not found.")
}
