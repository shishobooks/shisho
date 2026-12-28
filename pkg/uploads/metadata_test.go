package uploads_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/uploads"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// enricherResult is what a test enricher finds for a query.
type enricherResult struct {
	Title       string  `json:"title,omitempty"`
	Description string  `json:"description,omitempty"`
	Publisher   string  `json:"publisher,omitempty"`
	Confidence  float64 `json:"confidence"`
}

// enricherMainJS finds RESULTS by the search's query, or fails when FAIL
// is set. Each search writes a line to calls.log in its data directory:
// the query and the File's type.
const enricherMainJS = `var RESULTS = %s;
var FAIL = %t;
var plugin = (function () {
  return {
    metadataEnricher: {
      search: function (ctx) {
        var logPath = shisho.dataDir + "/calls.log";
        var previous = shisho.fs.exists(logPath) ? shisho.fs.readTextFile(logPath) : "";
        var type = (ctx.file && ctx.file.fileType) || "";
        shisho.fs.writeTextFile(logPath, previous + ctx.query + "|" + type + "\n");
        if (FAIL) throw new Error("the service is down");
        var result = RESULTS[ctx.query];
        return { results: result ? [result] : [] };
      },
    },
  };
})();
`

// installEnricher installs a test metadata enricher, id, that runs for
// every new file and finds results by query.
func (f *fixture) installEnricher(id string, results map[string]enricherResult, fail bool) {
	f.t.Helper()
	encoded, err := json.Marshal(results)
	require.NoError(f.t, err)
	manifest := fmt.Sprintf(`{
  "manifestVersion": 1,
  "id": %q,
  "name": "Plugin %s",
  "version": "1.0.0",
  "capabilities": {"metadataEnricher": {"fields": ["title", "description", "publisher"]}}
}`, id, id)
	dir := filepath.Join(f.pluginDir, "local", id)
	require.NoError(f.t, os.MkdirAll(dir, 0o755))
	require.NoError(f.t, os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o644))
	require.NoError(f.t, os.WriteFile(filepath.Join(dir, "main.js"), fmt.Appendf(nil, enricherMainJS, encoded, fail), 0o644))
	require.NoError(f.t, f.plugins.InstallPlugin(f.ctx, &models.Plugin{
		Scope: "local", ID: id, Name: "Plugin " + id, Version: "1.0.0", Status: models.PluginStatusActive, InstalledAt: time.Now(),
	}))
	require.NoError(f.t, f.plugins.AppendToOrder(f.ctx, models.PluginHookMetadataEnricher, "local", id))
	require.NoError(f.t, f.pm.LoadPlugin(f.ctx, "local", id))
}

// searches are the searches the test enricher alpha ran, as "query|type".
func (f *fixture) searches() []string {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dataDir, "local", "alpha", "calls.log"))
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(f.t, err)
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

// setAllAutomatic chooses Automatic for every Book.
func (f *fixture) setAllAutomatic(resp uploads.UploadResponse) uploads.UploadResponse {
	f.t.Helper()
	return f.change("/metadata", uploads.SetMetadataPayload{ChangePayload: at(resp), Metadata: models.UploadMetadataAutomatic})
}

func (f *fixture) options() uploads.UploadOptionsResponse {
	f.t.Helper()
	rec := f.do(f.user, http.MethodGet, "/api/uploads/options", nil)
	require.Equal(f.t, http.StatusOK, rec.Code, rec.Body.String())
	return decode[uploads.UploadOptionsResponse](f.t, rec)
}

// settle says what the user did with a File waiting to be identified.
func (f *fixture) settle(resp uploads.UploadResponse, fileID int, outcome string) int {
	f.t.Helper()
	rec := f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/matches/%d", fileID), uploads.SettlePayload{UploadID: resp.ID, Outcome: outcome})
	f.service().Wait()
	return rec.Code
}

// metadataOf is the Upload's listed File of the library File fileID.
func metadataOf(t *testing.T, resp uploads.UploadResponse, fileID int) uploads.UploadMetadataResponse {
	t.Helper()
	for _, m := range resp.Matches {
		if m.FileID == fileID {
			return m
		}
	}
	t.Fatalf("file %d isn't listed", fileID)
	return uploads.UploadMetadataResponse{}
}

// libraryFile is the File the Upload's file named name became.
func libraryFile(t *testing.T, resp uploads.UploadResponse, name string) int {
	t.Helper()
	fr := file(t, resp, name)
	require.NotNil(t, fr.FileID, "%s wasn't added", name)
	return *fr.FileID
}

func TestUpload_AutomaticAppliesTheResultAScanWouldPick(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", map[string]enricherResult{
		"Dune":        {Description: "Alpha's Dune", Publisher: "Alpha Press", Confidence: 0.95},
		"Neuromancer": {Description: "A weak match", Publisher: "Weak Press", Confidence: 0.4},
	}, false)
	f.installEnricher("beta", map[string]enricherResult{
		"Dune": {Description: "Beta's Dune", Publisher: "Beta Press", Confidence: 0.9},
	}, false)
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})},
		{path: testgen.GenerateEPUB(t, src, "Hyperion.epub", testgen.EPUBOptions{Title: "Hyperion", Authors: []string{"Dan Simmons"}, Description: "Its own"})},
	}
	resp := f.create(sources...)
	assert.Equal(t, models.UploadMetadataIdentify, resp.Metadata, "Identify the first time")
	require.Empty(t, resp.Books)
	require.True(t, resp.Pending)
	assert.True(t, f.options().Destinations[0].Identifies)
	resp = f.sendAll(resp, sources...)
	resp = f.setAllAutomatic(resp)
	for _, b := range resp.Books {
		assert.Equal(t, models.UploadMetadataAutomatic, b.Metadata)
	}
	resp = f.add()

	dune := metadataOf(t, resp, libraryFile(t, resp, "Dune.epub"))
	assert.Equal(t, models.UploadMetadataAutomatic, dune.Mode)
	assert.Equal(t, models.UploadMetadataStateFilled, dune.State)
	require.NotNil(t, dune.PluginName)
	assert.Equal(t, "Plugin alpha", *dune.PluginName)
	require.NotNil(t, dune.Confidence)
	assert.InDelta(t, 0.95, *dune.Confidence, 0.001)
	assert.True(t, dune.SetsBook)
	for _, name := range []string{"Neuromancer.epub", "Hyperion.epub"} {
		m := metadataOf(t, resp, libraryFile(t, resp, name))
		assert.Equal(t, models.UploadMetadataStateNoMatch, m.State, name)
		assert.Nil(t, m.PluginName, name)
	}
	assert.False(t, resp.Pending)
	assert.True(t, resp.Complete)

	duneBook := f.libraryBook(dune.BookID)
	require.NotNil(t, duneBook.Description)
	assert.Equal(t, "Alpha's Dune", *duneBook.Description)
	weak := f.libraryBook(metadataOf(t, resp, libraryFile(t, resp, "Neuromancer.epub")).BookID)
	assert.Nil(t, weak.Description, "a result below the threshold isn't used")

	// The same file placed in another library and scanned comes out the
	// same.
	other := f.addLibrary("Other", true)
	otherDir := other.LibraryPaths[0].Filepath
	require.NoError(t, os.MkdirAll(filepath.Join(otherDir, "Dune"), 0o755))
	testgen.GenerateEPUB(t, filepath.Join(otherDir, "Dune"), "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})
	f.scan()
	var scanned *models.Book
	for _, b := range f.libraryBooks() {
		if b.LibraryID == other.ID {
			scanned = f.libraryBook(b.ID)
		}
	}
	require.NotNil(t, scanned)
	duneBook = f.libraryBook(dune.BookID)
	assert.Equal(t, scanned.Title, duneBook.Title)
	assert.Equal(t, scanned.Description, duneBook.Description)
	assert.Equal(t, scanned.DescriptionSource, duneBook.DescriptionSource)
	require.Len(t, scanned.Files, 1)
	require.Len(t, duneBook.Files, 1)
	require.NotNil(t, scanned.Files[0].Publisher)
	require.NotNil(t, duneBook.Files[0].Publisher)
	assert.Equal(t, scanned.Files[0].Publisher.Name, duneBook.Files[0].Publisher.Name)
}

func TestUpload_IdentifyKeepsTheUploadOpenUntilEachFileIsSettled(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", map[string]enricherResult{"Dune": {Description: "Alpha's Dune", Confidence: 0.95}}, false)
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	for _, b := range resp.Books {
		assert.Equal(t, models.UploadMetadataIdentify, b.Metadata)
	}
	resp = f.add()
	dune := libraryFile(t, resp, "Dune.epub")
	neuromancer := libraryFile(t, resp, "Neuromancer.epub")
	for _, id := range []int{dune, neuromancer} {
		m := metadataOf(t, resp, id)
		assert.Equal(t, models.UploadMetadataStateIdentify, m.State)
		assert.True(t, m.SetsBook)
	}
	// Nothing is searched for them: the page does that.
	assert.Empty(t, f.searches())
	assert.True(t, resp.Pending)
	assert.False(t, resp.Complete)
	rec := f.do(f.user, http.MethodPost, "/api/uploads/current/finish", at(resp))
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())

	assert.Equal(t, http.StatusOK, f.settle(resp, dune, "accepted"))
	resp = f.current()
	assert.Equal(t, models.UploadMetadataStateAccepted, metadataOf(t, resp, dune).State)
	assert.True(t, resp.Pending)
	// Settled once only.
	assert.Equal(t, http.StatusUnprocessableEntity, f.settle(resp, dune, "skipped"))

	assert.Equal(t, http.StatusOK, f.settle(resp, neuromancer, "edited"))
	resp = f.current()
	assert.Equal(t, models.UploadMetadataStateEdited, metadataOf(t, resp, neuromancer).State)
	assert.False(t, resp.Pending)
	assert.True(t, resp.Complete, "the Add was the last change, and nothing is left")
	rec = f.do(f.user, http.MethodPost, "/api/uploads/current/finish", at(resp))
	assert.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
}

func TestUpload_AutomaticFilesWaitForTheOthersOfTheirBook(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", map[string]enricherResult{
		"Dune Messiah": {Description: "Alpha's Dune Messiah", Confidence: 0.95},
	}, false)
	src := t.TempDir()
	tracks := audiobook(t, src, "", 2)
	sources := append([]source{{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}}, tracks...)
	resp := f.sendAll(f.create(sources...), sources...)
	require.Len(t, resp.Books, 1)
	// The audiobook automatic, the ebook to identify.
	resp = f.setAllAutomatic(resp)
	resp = f.change(fmt.Sprintf("/files/%d/metadata", file(t, resp, "Dune.epub").ID),
		uploads.SetFileMetadataPayload{ChangePayload: at(resp), Metadata: ptrTo(models.UploadMetadataIdentify)})
	assert.Equal(t, models.UploadMetadataIdentify, *file(t, resp, "Dune.epub").Metadata)
	assert.Nil(t, file(t, resp, "01 Dune.mp3").Metadata, "the same as its Book's follows the Book")
	resp = f.add()

	ebook := metadataOf(t, resp, libraryFile(t, resp, "Dune.epub"))
	audio := metadataOf(t, resp, libraryFile(t, resp, "01 Dune.mp3"))
	assert.Equal(t, libraryFile(t, resp, "01 Dune.mp3"), libraryFile(t, resp, "02 Dune.mp3"), "one File of two Tracks")
	assert.Len(t, resp.Matches, 2)
	assert.Equal(t, models.UploadMetadataStateIdentify, ebook.State)
	assert.True(t, ebook.SetsBook)
	assert.Equal(t, models.UploadMetadataStateWaiting, audio.State)
	assert.False(t, audio.SetsBook)
	assert.Less(t, ebook.Position, audio.Position)
	assert.Empty(t, f.searches(), "the audiobook waits for the ebook")

	// The user corrects the title by hand, and the audiobook then searches
	// with it.
	rec := f.do(f.user, http.MethodPost, fmt.Sprintf("/api/books/%d", ebook.BookID), map[string]any{"title": "Dune Messiah"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Equal(t, http.StatusOK, f.settle(resp, ebook.FileID, "edited"))
	resp = f.current()
	assert.Equal(t, []string{"Dune Messiah|mp3"}, f.searches())
	audio = metadataOf(t, resp, audio.FileID)
	assert.Equal(t, models.UploadMetadataStateFilled, audio.State)
	assert.False(t, resp.Pending)
}

func TestUpload_AutomaticFillsInEbooksBeforeAudiobooks(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", map[string]enricherResult{}, false)
	src := t.TempDir()
	tracks := audiobook(t, src, "", 2)
	// The audiobook listed first.
	sources := append(tracks, source{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})})
	resp := f.sendAll(f.create(sources...), sources...)
	f.setAllAutomatic(resp)
	resp = f.add()
	assert.Equal(t, []string{"Dune|epub", "Dune|mp3"}, f.searches())
	for _, m := range resp.Matches {
		assert.Equal(t, models.UploadMetadataStateNoMatch, m.State)
	}
}

func TestUpload_SkipAllEndsTheListAndLetsAutomaticFilesRun(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", map[string]enricherResult{"Dune": {Description: "Alpha's Dune", Confidence: 0.95}}, false)
	src := t.TempDir()
	tracks := audiobook(t, src, "", 1)
	sources := append([]source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})},
	}, tracks...)
	resp := f.sendAll(f.create(sources...), sources...)
	f.change(fmt.Sprintf("/files/%d/metadata", file(t, resp, "01 Dune.mp3").ID),
		uploads.SetFileMetadataPayload{ChangePayload: at(resp), Metadata: ptrTo(models.UploadMetadataAutomatic)})
	resp = f.add()
	require.Len(t, resp.Matches, 3)
	assert.Equal(t, models.UploadMetadataStateWaiting, metadataOf(t, resp, libraryFile(t, resp, "01 Dune.mp3")).State)

	// Only the files the user was shown are skipped, so one listed since
	// waits for them.
	rec := f.do(f.user, http.MethodPost, "/api/uploads/current/matches/skip", uploads.SkipAllPayload{UploadID: resp.ID, FileIDs: []int{libraryFile(t, resp, "Dune.epub")}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	resp = f.current()
	assert.Equal(t, models.UploadMetadataStateSkipped, metadataOf(t, resp, libraryFile(t, resp, "Dune.epub")).State)
	assert.Equal(t, models.UploadMetadataStateIdentify, metadataOf(t, resp, libraryFile(t, resp, "Neuromancer.epub")).State)

	rec = f.do(f.user, http.MethodPost, "/api/uploads/current/matches/skip", uploads.SkipAllPayload{UploadID: resp.ID, FileIDs: []int{libraryFile(t, resp, "Neuromancer.epub")}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	f.service().Wait()
	resp = f.current()
	assert.Equal(t, models.UploadMetadataStateSkipped, metadataOf(t, resp, libraryFile(t, resp, "Dune.epub")).State)
	assert.Equal(t, models.UploadMetadataStateSkipped, metadataOf(t, resp, libraryFile(t, resp, "Neuromancer.epub")).State)
	assert.Equal(t, models.UploadMetadataStateFilled, metadataOf(t, resp, libraryFile(t, resp, "01 Dune.mp3")).State)
	assert.Nil(t, f.libraryBook(metadataOf(t, resp, libraryFile(t, resp, "Neuromancer.epub")).BookID).Description, "a skipped File keeps its metadata")
	assert.False(t, resp.Pending)
}

func TestUpload_DiscardingLetsWaitingFilesRun(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", map[string]enricherResult{"Dune": {Description: "Alpha's Dune", Confidence: 0.95}}, false)
	src := t.TempDir()
	tracks := audiobook(t, src, "", 1)
	sources := append([]source{{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}}, tracks...)
	resp := f.sendAll(f.create(sources...), sources...)
	f.change(fmt.Sprintf("/files/%d/metadata", file(t, resp, "01 Dune.mp3").ID),
		uploads.SetFileMetadataPayload{ChangePayload: at(resp), Metadata: ptrTo(models.UploadMetadataAutomatic)})
	resp = f.add()
	audioID := libraryFile(t, resp, "01 Dune.mp3")

	rec := f.do(f.user, http.MethodDelete, "/api/uploads/current", at(resp))
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	f.service().Wait()
	var rows []*models.UploadMetadata
	require.NoError(t, f.db.NewSelect().Model(&rows).Order("um.position").Scan(f.ctx))
	require.Len(t, rows, 2)
	assert.Equal(t, models.UploadMetadataStateSkipped, rows[0].State)
	assert.Equal(t, audioID, rows[1].FileID)
	assert.Equal(t, models.UploadMetadataStateFilled, rows[1].State)
	assert.Equal(t, []string{"Dune|mp3"}, f.searches())
}

func TestUpload_AutomaticShowsAFailedPlugin(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("down", nil, true)
	src := t.TempDir()
	sources := []source{{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}}
	resp := f.sendAll(f.create(sources...), sources...)
	f.setAllAutomatic(resp)
	resp = f.add()
	m := metadataOf(t, resp, libraryFile(t, resp, "Dune.epub"))
	assert.Equal(t, models.UploadMetadataStateFailed, m.State)
	require.NotNil(t, m.Error)
	assert.Contains(t, *m.Error, "Plugin down failed")
	assert.Contains(t, *m.Error, "the service is down")
}

func TestUpload_UsersWhoCantEditBooksGetAutomatic(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", map[string]enricherResult{"Dune": {Description: "Alpha's Dune", Confidence: 0.95}}, false)
	_, err := f.db.ExecContext(f.ctx, `INSERT INTO roles (name, description, is_system) VALUES ('uploader', '', FALSE)`)
	require.NoError(t, err)
	_, err = f.db.ExecContext(f.ctx, `INSERT INTO permissions (role_id, resource, operation)
		SELECT id, 'uploads', 'write' FROM roles WHERE name = 'uploader'
		UNION ALL SELECT id, 'books', 'read' FROM roles WHERE name = 'uploader'`)
	require.NoError(t, err)
	f.user = f.insertUser("uploader", "uploader", nil)

	src := t.TempDir()
	sources := []source{{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}}
	resp := f.sendAll(f.create(sources...), sources...)
	rec := f.do(f.user, http.MethodPost, "/api/uploads/current/metadata", uploads.SetMetadataPayload{ChangePayload: at(resp), Metadata: models.UploadMetadataIdentify})
	assert.Equal(t, http.StatusForbidden, rec.Code, rec.Body.String())
	resp = f.add()
	m := metadataOf(t, resp, libraryFile(t, resp, "Dune.epub"))
	assert.Equal(t, models.UploadMetadataAutomatic, m.Mode)
	assert.Equal(t, models.UploadMetadataStateFilled, m.State)
	assert.False(t, resp.Pending)
}

func TestUpload_LibraryWithoutMetadataPluginsListsNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	assert.False(t, f.options().Destinations[0].Identifies)
	src := t.TempDir()
	sources := []source{{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}}
	f.sendAll(f.create(sources...), sources...)
	resp := f.add()
	assert.Empty(t, resp.Matches)
	assert.False(t, resp.Pending)
	assert.True(t, resp.Complete)
}

func TestUpload_ChoicesStartOnTheLastOne(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", nil, false)
	src := t.TempDir()
	dune := source{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}
	neuromancer := source{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})}
	resp := f.sendAll(f.create(dune, neuromancer), dune, neuromancer)
	resp = f.change(fmt.Sprintf("/files/%d/metadata", file(t, resp, "Dune.epub").ID),
		uploads.SetFileMetadataPayload{ChangePayload: at(resp), Metadata: ptrTo(models.UploadMetadataAutomatic)})
	assert.Equal(t, models.UploadMetadataAutomatic, *file(t, resp, "Dune.epub").Metadata)
	// A Book's choice is for every file of it.
	resp = f.change(fmt.Sprintf("/books/%d/metadata", book(t, resp, "Dune").ID),
		uploads.SetMetadataPayload{ChangePayload: at(resp), Metadata: models.UploadMetadataIdentify})
	assert.Nil(t, file(t, resp, "Dune.epub").Metadata)
	resp = f.change(fmt.Sprintf("/books/%d/metadata", book(t, resp, "Neuromancer").ID),
		uploads.SetMetadataPayload{ChangePayload: at(resp), Metadata: models.UploadMetadataAutomatic})
	assert.Equal(t, models.UploadMetadataIdentify, book(t, resp, "Dune").Metadata)
	assert.Equal(t, models.UploadMetadataAutomatic, book(t, resp, "Neuromancer").Metadata)
	assert.Equal(t, models.UploadMetadataAutomatic, resp.Metadata, "the last choice")
	rec := f.do(f.user, http.MethodDelete, "/api/uploads/current", at(resp))
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())

	// An Upload that added nothing leaves no record, so the next starts on
	// Identify again; one that added something is remembered.
	resp = f.sendAll(f.create(dune), dune)
	assert.Equal(t, models.UploadMetadataIdentify, resp.Metadata)
	resp = f.setAllAutomatic(resp)
	f.add()
	f.service().Wait()
	require.Equal(t, http.StatusNoContent, f.do(f.user, http.MethodPost, "/api/uploads/current/finish", at(f.current())).Code)
	resp = f.sendAll(f.create(neuromancer), neuromancer)
	assert.Equal(t, models.UploadMetadataAutomatic, resp.Metadata)
	assert.Equal(t, models.UploadMetadataAutomatic, book(t, resp, "Neuromancer").Metadata)
}

// Automatic follows a Scan's rules for a File added to a Book already
// there: what a person set on the Book stays, and the File is filled in.
func TestUpload_AutomaticForABookAlreadyThereKeepsAPersonsEdits(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	existing := f.seed(filepath.Join(f.libDir, "Dune"), "Dune", func(dir string) { dune(t, dir) })
	f.installEnricher("alpha", map[string]enricherResult{"Dune": {Title: "Dune (Alpha)", Description: "Alpha's Dune", Publisher: "Alpha Press", Confidence: 0.95}}, false)
	_, err := f.db.ExecContext(f.ctx, `UPDATE books SET description = 'Mine', description_source = ? WHERE id = ?`, models.DataSourceManual, existing.ID)
	require.NoError(t, err)

	src := t.TempDir()
	sources := []source{{path: testgen.GenerateEPUB(t, src, "Dune (Ace).epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, Description: "Another edition"})}}
	resp := f.sendAll(f.create(sources...), sources...)
	b := book(t, resp, "Dune")
	resp = f.answer(resp, b.ID, models.UploadBookAnswerExisting)
	f.setAllAutomatic(resp)
	resp = f.add()
	m := metadataOf(t, resp, libraryFile(t, resp, "Dune (Ace).epub"))
	assert.False(t, m.SetsBook)
	assert.Equal(t, models.UploadMetadataStateFilled, m.State)
	got := f.libraryBook(existing.ID)
	require.NotNil(t, got.Description)
	assert.Equal(t, "Mine", *got.Description, "a value a person set stays")
	var added *models.File
	for _, file := range got.Files {
		if file.ID == m.FileID {
			added = file
		}
	}
	require.NotNil(t, added)
	require.NotNil(t, added.Publisher)
	assert.Equal(t, "Alpha Press", added.Publisher.Name, "the File is filled in")
}

func TestUpload_RestartWhileFillingInFillsItInAgain(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", map[string]enricherResult{"Dune": {Description: "Alpha's Dune", Confidence: 0.95}}, false)
	src := t.TempDir()
	sources := []source{{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}}
	f.sendAll(f.create(sources...), sources...)
	resp := f.add()
	fileID := libraryFile(t, resp, "Dune.epub")
	// As if Shisho stopped while filling it in automatically.
	_, err := f.db.ExecContext(f.ctx, `UPDATE upload_metadata SET mode = 'automatic', state = 'filling'`)
	require.NoError(t, err)
	f.service().Close()
	f.start()
	f.service().Recover(f.ctx)
	f.service().Wait()
	resp = f.current()
	assert.Equal(t, models.UploadMetadataStateFilled, metadataOf(t, resp, fileID).State)
}

func ptrTo[T any](v T) *T { return &v }

// A File moved to a Book the Upload has already added waits for that Book's
// Identify Files like any other, though it joins through another of the
// Upload's Books.
func TestUpload_AutomaticWaitsForIdentifyInTheBookItJoinsLater(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", map[string]enricherResult{"Dune": {Publisher: "Alpha Press", Confidence: 0.95}}, false)
	src := t.TempDir()
	dunePath := testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})
	laterPath := testgen.GenerateEPUB(t, src, "Arrakis.epub", testgen.EPUBOptions{Title: "Arrakis", Authors: []string{"Frank Herbert"}})
	resp := f.create(source{path: dunePath}, source{path: laterPath})
	f.sendAll(resp, source{path: dunePath})
	resp = f.add()
	added := book(t, resp, "Dune")
	require.Equal(t, models.UploadBookStatusAdded, added.Status)
	duneFile := libraryFile(t, resp, "Dune.epub")
	require.Equal(t, models.UploadMetadataStateIdentify, metadataOf(t, resp, duneFile).State)

	resp = f.sendAll(resp, source{path: laterPath})
	later := file(t, resp, "Arrakis.epub")
	resp = f.move(resp, later.ID, uploads.MovePayload{UploadBookID: &added.ID})
	automatic := models.UploadMetadataAutomatic
	f.change(fmt.Sprintf("/files/%d/metadata", later.ID), uploads.SetFileMetadataPayload{ChangePayload: at(resp), Metadata: &automatic})
	resp = f.add()
	laterFile := libraryFile(t, resp, "Arrakis.epub")
	assert.Equal(t, models.UploadMetadataStateWaiting, metadataOf(t, resp, laterFile).State, "waits for Dune.epub")

	require.Equal(t, http.StatusOK, f.settle(resp, duneFile, models.UploadMetadataStateSkipped))
	assert.Equal(t, models.UploadMetadataStateFilled, metadataOf(t, f.current(), laterFile).State)
}

// An ebook goes before an audiobook of its Book, though it joined the Book
// through a later Upload Book.
func TestUpload_AutomaticFillsAnEbookBeforeAnAudiobookOfItsBook(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", map[string]enricherResult{"Dune": {Confidence: 0.95}}, false)
	src := t.TempDir()
	dunePath := testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})
	// In a folder of its own, so the audiobook needn't wait for it.
	later := source{path: testgen.GenerateEPUB(t, t.TempDir(), "Arrakis.epub", testgen.EPUBOptions{Title: "Arrakis", Authors: []string{"Frank Herbert"}}), folder: "Later"}
	tracks := audiobook(t, src, "", 2)
	first := append([]source{{path: dunePath}}, tracks...)
	resp := f.create(append(first, later)...)
	resp = f.sendAll(resp, first...)
	// The audiobook automatic, the ebook to identify.
	resp = f.setAllAutomatic(resp)
	f.change(fmt.Sprintf("/files/%d/metadata", file(t, resp, "Dune.epub").ID),
		uploads.SetFileMetadataPayload{ChangePayload: at(resp), Metadata: ptrTo(models.UploadMetadataIdentify)})
	resp = f.add()
	added := book(t, resp, "Dune")
	duneFile := libraryFile(t, resp, "Dune.epub")
	audioFile := libraryFile(t, resp, "01 Dune.mp3")

	resp = f.sendAll(resp, later)
	f.move(resp, file(t, resp, "Arrakis.epub").ID, uploads.MovePayload{UploadBookID: &added.ID})
	resp = f.add()
	laterFile := libraryFile(t, resp, "Arrakis.epub")
	require.Equal(t, models.UploadMetadataStateWaiting, metadataOf(t, resp, audioFile).State)
	require.Equal(t, models.UploadMetadataStateWaiting, metadataOf(t, resp, laterFile).State)

	// As once the ebook to identify is settled, before the runner looks.
	_, err := f.db.ExecContext(f.ctx, `UPDATE upload_metadata SET state = ? WHERE file_id = ?`, models.UploadMetadataStateSkipped, duneFile)
	require.NoError(t, err)
	next, err := f.service().NextToFill(f.ctx, resp.ID)
	require.NoError(t, err)
	require.NotNil(t, next)
	assert.Equal(t, laterFile, next.FileID)
}

// A role that can edit Books but not read them is told it can't read them.
func TestUpload_IdentifySaysWhichPermissionIsMissing(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	_, err := f.db.ExecContext(f.ctx, `INSERT INTO roles (name, description, is_system) VALUES ('writer', '', FALSE)`)
	require.NoError(t, err)
	_, err = f.db.ExecContext(f.ctx, `INSERT INTO permissions (role_id, resource, operation)
		SELECT id, 'uploads', 'write' FROM roles WHERE name = 'writer'
		UNION ALL SELECT id, 'books', 'write' FROM roles WHERE name = 'writer'`)
	require.NoError(t, err)
	f.user = f.insertUser("writer", "writer", nil)

	src := t.TempDir()
	sources := []source{{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}}
	resp := f.sendAll(f.create(sources...), sources...)
	rec := f.do(f.user, http.MethodPost, "/api/uploads/current/metadata", uploads.SetMetadataPayload{ChangePayload: at(resp), Metadata: models.UploadMetadataIdentify})
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "permission to read books")
}

// A file that joins a Book the Upload added gets its metadata as that Book
// was to, not as the Upload's last choice.
func TestUpload_AFileJoiningAnAddedBookKeepsItsMetadataChoice(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", nil, false)
	src := t.TempDir()
	dune := source{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}
	neuromancer := source{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})}
	ace := source{path: testgen.GenerateEPUB(t, src, "Dune (Ace).epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, Description: "Another edition"})}
	resp := f.sendAll(f.create(dune, neuromancer, ace), dune, neuromancer)
	resp = f.change(fmt.Sprintf("/books/%d/metadata", book(t, resp, "Dune").ID),
		uploads.SetMetadataPayload{ChangePayload: at(resp), Metadata: models.UploadMetadataIdentify})
	resp = f.change(fmt.Sprintf("/books/%d/metadata", book(t, resp, "Neuromancer").ID),
		uploads.SetMetadataPayload{ChangePayload: at(resp), Metadata: models.UploadMetadataAutomatic})
	require.Equal(t, models.UploadMetadataAutomatic, resp.Metadata)
	f.add()

	resp = f.sendAll(f.current(), ace)
	fr := file(t, resp, "Dune (Ace).epub")
	require.NotNil(t, fr.UploadBookID)
	joining := bookByID(t, resp, *fr.UploadBookID)
	require.NotNil(t, joining.TargetBookID)
	assert.Equal(t, models.UploadMetadataIdentify, joining.Metadata)
}
