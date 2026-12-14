package plugins

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newMultiTrackTestFile builds a main MP3 File of three Tracks on disk, each
// holding its own name as its content. The Tracks are deliberately out of
// play order in the slice.
func newMultiTrackTestFile(t *testing.T, dir string) *models.File {
	t.Helper()
	track := func(order int, name string, seconds float64) *models.FileTrack {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte(name), 0o644))
		return &models.FileTrack{SortOrder: order, Filepath: path, DurationSeconds: seconds}
	}
	tracks := []*models.FileTrack{
		track(3, "03 Three.mp3", 30),
		track(1, "01 One.mp3", 10),
		track(2, "02 Two.mp3", 20),
	}
	total := 60.0
	return &models.File{
		ID:                       1,
		BookID:                   1,
		LibraryID:                1,
		Filepath:                 filepath.Join(dir, "01 One.mp3"),
		FileType:                 models.FileTypeMP3,
		FileRole:                 models.FileRoleMain,
		AudiobookDurationSeconds: &total,
		FilesizeBytes:            30,
		Tracks:                   tracks,
	}
}

func TestEnricherFileContext(t *testing.T) {
	t.Parallel()

	t.Run("a multi-Track File lists every Track in play order", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		file := newMultiTrackTestFile(t, dir)

		fileCtx, readable := EnricherFileContext(file)

		want := []string{
			filepath.Join(dir, "01 One.mp3"),
			filepath.Join(dir, "02 Two.mp3"),
			filepath.Join(dir, "03 Three.mp3"),
		}
		assert.Equal(t, models.FileTypeMP3, fileCtx["fileType"])
		assert.Equal(t, want[0], fileCtx["filePath"])
		assert.Equal(t, want, fileCtx["trackPaths"])
		assert.InDelta(t, 60.0, fileCtx["duration"], 0.001)
		assert.Equal(t, int64(30), fileCtx["filesizeBytes"])
		assert.Equal(t, want, readable)
		assert.Equal(t, 3, file.Tracks[0].SortOrder, "the File's own Track slice is left as it was")
	})

	t.Run("the plugin's trackPaths are its own copy of the readable paths", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		file := newMultiTrackTestFile(t, dir)

		fileCtx, readable := EnricherFileContext(file)
		given, ok := fileCtx["trackPaths"].([]string)
		require.True(t, ok)
		given[0] = "/etc/passwd"

		assert.Equal(t, filepath.Join(dir, "01 One.mp3"), readable[0])
	})

	t.Run("an audiobook File without loaded Tracks is a File of one Track", func(t *testing.T) {
		t.Parallel()
		file := &models.File{Filepath: "/library/Book/Book.m4b", FileType: models.FileTypeM4B}

		fileCtx, readable := EnricherFileContext(file)

		assert.Equal(t, []string{"/library/Book/Book.m4b"}, fileCtx["trackPaths"])
		assert.Equal(t, []string{"/library/Book/Book.m4b"}, readable)
	})

	t.Run("a non-audio File has no trackPaths", func(t *testing.T) {
		t.Parallel()
		pages := 12
		file := &models.File{Filepath: "/library/Book/Book.cbz", FileType: models.FileTypeCBZ, PageCount: &pages}

		fileCtx, readable := EnricherFileContext(file)

		assert.NotContains(t, fileCtx, "trackPaths")
		assert.NotContains(t, fileCtx, "duration")
		assert.Equal(t, 12, fileCtx["pageCount"])
		assert.Equal(t, []string{"/library/Book/Book.cbz"}, readable)
	})
}

// The interactive search hands an enricher a multi-Track File's first Track
// as filePath, every Track as trackPaths, the File's total duration, and
// read access to each Track, not just the first.
func TestSearchMetadata_MultiTrackFileContext(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	service := NewService(db)

	pluginDir := t.TempDir()
	destDir := filepath.Join(pluginDir, "test", "track-enricher")
	require.NoError(t, os.MkdirAll(destDir, 0o755))
	manifest := `{
  "manifestVersion": 1,
  "id": "track-enricher",
  "name": "Track Enricher",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "description": "Reports its file context",
      "fileTypes": ["mp3"],
      "fields": ["title", "description"]
    }
  }
}`
	mainJS := `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(context) {
        var reads = [];
        var paths = context.file.trackPaths;
        for (var i = 0; i < paths.length; i++) {
          try {
            reads.push(shisho.fs.readTextFile(paths[i]));
          } catch (e) {
            reads.push("denied:" + String(e));
          }
        }
        return { results: [{ title: "Found", description: JSON.stringify({ file: context.file, reads: reads }) }] };
      }
    }
  };
})();`
	require.NoError(t, os.WriteFile(filepath.Join(destDir, "manifest.json"), []byte(manifest), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(destDir, "main.js"), []byte(mainJS), 0o644))
	require.NoError(t, service.InstallPlugin(t.Context(), &models.Plugin{
		Scope: "test", ID: "track-enricher", Name: "Track Enricher",
		Version: "1.0.0", Status: models.PluginStatusActive, InstalledAt: time.Now(),
	}))
	mgr := NewManager(service, pluginDir, "")
	require.NoError(t, mgr.LoadPlugin(t.Context(), "test", "track-enricher"))

	book := newApplyTestBook(t, "Some Title")
	file := newMultiTrackTestFile(t, book.Filepath)
	book.Files = []*models.File{file}
	h := &handler{
		service: service,
		manager: mgr,
		enrich: &enrichDeps{
			bookStore:    &stubBookStoreForApply{stubBookStoreForPersist: stubBookStoreForPersist{book: book}},
			nameResolver: &stubNameResolver{},
		},
	}

	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"query":"some title","book_id":1}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	auth.SetUser(c, &models.User{ID: 1, LibraryAccess: []*models.UserLibraryAccess{{LibraryID: nil}}})

	require.NoError(t, h.searchMetadata(c))
	require.Equal(t, http.StatusOK, rec.Code)

	var resp PluginSearchResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.Empty(t, resp.Errors)
	require.Len(t, resp.Results, 1)

	var seen struct {
		File struct {
			FilePath   string   `json:"filePath"`
			TrackPaths []string `json:"trackPaths"`
			Duration   float64  `json:"duration"`
		} `json:"file"`
		Reads []string `json:"reads"`
	}
	require.NoError(t, json.Unmarshal([]byte(resp.Results[0].Description), &seen))

	dir := book.Filepath
	assert.Equal(t, filepath.Join(dir, "01 One.mp3"), seen.File.FilePath)
	assert.Equal(t, []string{
		filepath.Join(dir, "01 One.mp3"),
		filepath.Join(dir, "02 Two.mp3"),
		filepath.Join(dir, "03 Three.mp3"),
	}, seen.File.TrackPaths)
	assert.InDelta(t, 60.0, seen.File.Duration, 0.001)
	assert.Equal(t, []string{"01 One.mp3", "02 Two.mp3", "03 Three.mp3"}, seen.Reads, "every Track is readable")
}

// RunMetadataSearch grants read access to every path it is given and to
// nothing else, and an empty path grants nothing.
func TestRunMetadataSearch_ReadsEveryGivenPath(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	service := NewService(db)
	pluginDir := t.TempDir()
	destDir := filepath.Join(pluginDir, "test", "path-enricher")
	require.NoError(t, os.MkdirAll(destDir, 0o755))
	manifest := `{
  "manifestVersion": 1,
  "id": "path-enricher",
  "name": "Path Enricher",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {"description": "Reads a path", "fileTypes": ["mp3"], "fields": ["title"]}
  }
}`
	mainJS := `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(context) {
        try {
          return { results: [{ title: "ok:" + shisho.fs.readTextFile(context.query) }] };
        } catch (e) {
          return { results: [{ title: "denied:" + String(e) }] };
        }
      }
    }
  };
})();`
	require.NoError(t, os.WriteFile(filepath.Join(destDir, "manifest.json"), []byte(manifest), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(destDir, "main.js"), []byte(mainJS), 0o644))
	require.NoError(t, service.InstallPlugin(t.Context(), &models.Plugin{
		Scope: "test", ID: "path-enricher", Name: "Path Enricher",
		Version: "1.0.0", Status: models.PluginStatusActive, InstalledAt: time.Now(),
	}))
	mgr := NewManager(service, pluginDir, "")
	require.NoError(t, mgr.LoadPlugin(t.Context(), "test", "path-enricher"))
	rt := mgr.GetRuntime("test", "path-enricher")
	require.NotNil(t, rt)

	dir := t.TempDir()
	write := func(name string) string {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte(name), 0o644))
		return path
	}
	first, second, other := write("01.mp3"), write("02.mp3"), write("cover.jpg")

	read := func(path string, readable ...string) string {
		resp, err := mgr.RunMetadataSearch(t.Context(), rt, map[string]interface{}{"query": path}, readable...)
		require.NoError(t, err)
		require.Len(t, resp.Results, 1)
		return resp.Results[0].Title
	}

	assert.Equal(t, "ok:02.mp3", read(second, first, second))
	assert.Contains(t, read(other, first, second), "access denied")
	// An empty path must not widen the sandbox to the working directory.
	cwd, err := os.Getwd()
	require.NoError(t, err)
	assert.Contains(t, read(filepath.Join(cwd, "enricher_tracks_test.go"), ""), "access denied")
}
