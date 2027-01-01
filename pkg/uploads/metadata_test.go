package uploads_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/aliases"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/people"
	"github.com/shishobooks/shisho/pkg/plugins"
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
	if results == nil {
		results = map[string]enricherResult{}
	}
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

// review goes to the review step and waits for the searches.
func (f *fixture) review(resp uploads.UploadResponse) uploads.UploadResponse {
	f.t.Helper()
	return f.change("/review", at(resp))
}

// matches are the open Upload's matches.
func (f *fixture) matches() []uploads.UploadMatchResponse {
	f.t.Helper()
	rec := f.do(f.user, http.MethodGet, "/api/uploads/current/matches", nil)
	require.Equal(f.t, http.StatusOK, rec.Code, rec.Body.String())
	return decode[[]uploads.UploadMatchResponse](f.t, rec)
}

// matchFor is the open Upload's match for the upload file named name.
func (f *fixture) matchFor(resp uploads.UploadResponse, name string) uploads.UploadMatchResponse {
	f.t.Helper()
	id := file(f.t, resp, name).ID
	for _, m := range f.matches() {
		if m.UploadFileID == id {
			return m
		}
	}
	f.t.Fatalf("%s has no match", name)
	return uploads.UploadMatchResponse{}
}

// addTaking adds the Upload's Books, taking matches.
func (f *fixture) addTaking(matches ...uploads.TakenMatch) uploads.UploadResponse {
	f.t.Helper()
	rec := f.do(f.user, http.MethodPost, "/api/uploads/current/add", uploads.AddPayload{ChangePayload: at(f.current()), Matches: matches})
	require.Equal(f.t, http.StatusOK, rec.Code, rec.Body.String())
	f.service().Wait()
	return f.current()
}

// alphaMatch is a match the user takes from the test enricher alpha.
func alphaMatch(fileID int, fields map[string]any) uploads.TakenMatch {
	return uploads.TakenMatch{FileID: fileID, Fields: fields, PluginScope: "local", PluginID: "alpha"}
}

// metadataOf is the Upload's listed File of the library File fileID.
func metadataOf(t *testing.T, resp uploads.UploadResponse, fileID int) uploads.UploadMetadataResponse {
	t.Helper()
	for _, m := range resp.Outcomes {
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

func TestUpload_ReviewWaitsForEveryFile(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", nil, false)
	src := t.TempDir()
	dune := source{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}
	neuromancer := source{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})}
	resp := f.sendAll(f.create(dune, neuromancer), dune)
	assert.False(t, resp.ReviewReady)
	assert.False(t, resp.NeedsReview)
	rec := f.do(f.user, http.MethodPost, "/api/uploads/current/review", at(resp))
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	rec = f.do(f.user, http.MethodPost, "/api/uploads/current/add", at(resp))
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	assert.Empty(t, f.searches())

	resp = f.sendAll(f.current(), neuromancer)
	assert.True(t, resp.ReviewReady)
	assert.True(t, resp.NeedsReview)
	assert.False(t, resp.Reviewing)
	resp = f.review(resp)
	assert.True(t, resp.Reviewing)
	resp = f.change("/arrange", at(resp))
	assert.False(t, resp.Reviewing)
}

func TestUpload_ReviewSearchesEachFileOnce(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", map[string]enricherResult{"Dune": {Description: "Alpha's Dune", Confidence: 0.95}}, false)
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	assert.Empty(t, f.searches(), "nothing is searched before the review")
	resp = f.review(resp)
	assert.ElementsMatch(t, []string{"Dune|epub", "Neuromancer|epub"}, f.searches())

	matches := f.matches()
	require.Len(t, matches, 2)
	for i, b := range resp.Books {
		assert.Equal(t, b.ID, matches[i].UploadBookID, "in the Books' order")
	}
	for _, m := range matches {
		assert.Equal(t, models.UploadMatchStatusFound, m.Status)
		assert.True(t, m.SetsBook)
		assert.False(t, m.Joins)
		assert.Equal(t, -m.UploadFileID, m.PreviewFileID)
		require.NotNil(t, m.Results)
		assert.Nil(t, m.Picked, "nothing picked until the user picks")
		assert.JSONEq(t, "null", string(m.Draft))
	}
	dune := f.matchFor(resp, "Dune.epub")
	assert.Equal(t, "Dune", dune.Search.Query)
	assert.Equal(t, "Frank Herbert", dune.Search.Author)
	require.Len(t, dune.Results.Results, 1)
	assert.Equal(t, "Alpha's Dune", dune.Results.Results[0].Description)
	assert.Empty(t, f.matchFor(resp, "Neuromancer.epub").Results.Results)

	// Going back and forth, reloading, and restarting search nothing again.
	resp = f.change("/arrange", at(resp))
	resp = f.review(resp)
	f.service().Close()
	f.start()
	f.service().Recover(f.ctx)
	f.service().Wait()
	assert.Len(t, f.matches(), 2)
	assert.Len(t, f.searches(), 2)
	assert.True(t, f.current().Reviewing)
}

func TestUpload_ReviewSearchesWithWhatAddingWouldRead(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", map[string]enricherResult{}, false)
	person := &models.Person{LibraryID: f.lib.ID, Name: "Frank Herbert", SortName: "Herbert, Frank", SortNameSource: models.DataSourceFilepath}
	require.NoError(t, people.NewService(f.db).CreatePerson(f.ctx, person))
	require.NoError(t, aliases.NewService(f.db).AddAlias(f.ctx, aliases.PersonConfig, person.ID, "F. Herbert", f.lib.ID))

	src := testgen.GenerateEPUB(t, t.TempDir(), "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"F. Herbert"}})
	resp := f.review(f.sendAll(f.create(source{path: src}), source{path: src}))
	// As Identify on the added Book would search: by the name the alias
	// is for.
	assert.Equal(t, "Frank Herbert", f.matchFor(resp, "Dune.epub").Search.Author)
}

func TestUpload_RestartWhileSearchingSearchesAgain(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", map[string]enricherResult{"Dune": {Description: "Alpha's Dune", Confidence: 0.95}}, false)
	src := t.TempDir()
	sources := []source{{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}}
	f.review(f.sendAll(f.create(sources...), sources...))
	// As if Shisho stopped while searching.
	_, err := f.db.ExecContext(f.ctx, `UPDATE upload_matches SET status = ?, results = NULL`, models.UploadMatchStatusSearching)
	require.NoError(t, err)
	f.service().Close()
	f.start()
	f.service().Recover(f.ctx)
	f.service().Wait()
	m := f.matches()[0]
	assert.Equal(t, models.UploadMatchStatusFound, m.Status)
	require.NotNil(t, m.Results)
	assert.Len(t, m.Results.Results, 1)
	assert.Len(t, f.searches(), 2)
}

func TestUpload_AddAppliesTheMatchesTaken(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", map[string]enricherResult{"Dune": {Description: "Alpha's Dune", Publisher: "Alpha Press", Confidence: 0.95}}, false)
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})},
	}
	resp := f.review(f.sendAll(f.create(sources...), sources...))
	dune := f.matchFor(resp, "Dune.epub")

	// What the user chose is kept until they add.
	draft := json.RawMessage(`{"fields":{"description":true}}`)
	rec := f.do(f.user, http.MethodPut, fmt.Sprintf("/api/uploads/current/matches/%d", dune.UploadFileID), uploads.SaveMatchPayload{
		UploadID: resp.ID, Picked: mustJSON(t, dune.Results.Results[0]), Draft: draft, Reviewed: true,
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	dune = f.matchFor(resp, "Dune.epub")
	assert.True(t, dune.Reviewed)
	assert.JSONEq(t, string(draft), string(dune.Draft))
	require.NotNil(t, dune.Picked)
	assert.Empty(t, f.current().Outcomes, "nothing is applied before adding")

	resp = f.addTaking(alphaMatch(dune.UploadFileID, map[string]any{"description": "Alpha's Dune"}))
	assert.False(t, resp.Reviewing)
	assert.True(t, resp.Complete)
	got := metadataOf(t, resp, libraryFile(t, resp, "Dune.epub"))
	assert.Equal(t, models.UploadMetadataStateAccepted, got.State)
	assert.True(t, got.SetsBook)
	require.NotNil(t, got.PluginName)
	assert.Equal(t, "Plugin alpha", *got.PluginName)
	require.NotNil(t, got.Confidence)
	assert.InDelta(t, 0.95, *got.Confidence, 0.001)
	duneBook := f.libraryBook(got.BookID)
	require.NotNil(t, duneBook.Description)
	assert.Equal(t, "Alpha's Dune", *duneBook.Description)
	require.Len(t, duneBook.Files, 1)
	assert.Nil(t, duneBook.Files[0].Publisher, "only the fields taken")

	assert.Equal(t, models.UploadMetadataStateNoMatch, metadataOf(t, resp, libraryFile(t, resp, "Neuromancer.epub")).State)
	assert.Len(t, f.searches(), 2, "adding searches nothing")

	rec = f.do(f.user, http.MethodPost, "/api/uploads/current/finish", at(resp))
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	left, err := f.db.NewSelect().Model((*models.UploadMatch)(nil)).Count(f.ctx)
	require.NoError(t, err)
	assert.Zero(t, left, "an Upload's matches go when it ends")
}

func TestUpload_AddRefusesAMatchForNoFile(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", nil, false)
	src := t.TempDir()
	sources := []source{{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}}
	resp := f.review(f.sendAll(f.create(sources...), sources...))
	rec := f.do(f.user, http.MethodPost, "/api/uploads/current/add", uploads.AddPayload{
		ChangePayload: at(resp),
		Matches:       []uploads.TakenMatch{alphaMatch(file(t, resp, "Dune.epub").ID+100, map[string]any{"description": "x"})},
	})
	assert.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	assert.Equal(t, models.UploadBookStatusReview, book(t, f.current(), "Dune").Status)
}

func TestUpload_SkippedMatchesKeepTheFilesMetadata(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", map[string]enricherResult{"Dune": {Description: "Alpha's Dune", Confidence: 0.95}}, false)
	src := t.TempDir()
	sources := []source{{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}}
	resp := f.review(f.sendAll(f.create(sources...), sources...))
	resp = f.change("/matches/skip", uploads.SkipMatchesPayload{ChangePayload: at(resp), Skipped: true})
	assert.True(t, resp.MatchesSkipped)
	assert.False(t, f.matchFor(resp, "Dune.epub").Skipped, "each match keeps its own choice")

	resp = f.addTaking(alphaMatch(file(t, resp, "Dune.epub").ID, map[string]any{"description": "Alpha's Dune"}))
	got := metadataOf(t, resp, libraryFile(t, resp, "Dune.epub"))
	assert.Equal(t, models.UploadMetadataStateSkipped, got.State)
	assert.Nil(t, f.libraryBook(got.BookID).Description)
}

// A Scan while the Books are being added, and one after, leave a Book
// whose match the user skipped as they left it: a plugin that runs for
// every new file doesn't fill it in.
func TestUpload_ScansDontFillInWhatTheUserSkipped(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", map[string]enricherResult{"Dune": {Description: "Alpha's Dune", Publisher: "Alpha", Confidence: 0.95}}, false)
	src := t.TempDir()
	sources := []source{{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}}
	resp := f.review(f.sendAll(f.create(sources...), sources...))
	f.change("/matches/skip", uploads.SkipMatchesPayload{ChangePayload: at(resp), Skipped: true})
	scans := 0
	f.service().SetBeforeImport(func(string) {
		f.scan()
		scans++
	})

	resp = f.addTaking()
	require.Equal(t, 1, scans)
	// The same book placed on disk is filled in, so the plugin was there
	// to fill in the uploaded one.
	onDisk := filepath.Join(f.libDir, "On disk")
	require.NoError(t, os.MkdirAll(onDisk, 0o755))
	testgen.GenerateEPUB(t, onDisk, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})
	f.scan()
	var filled int
	for _, b := range f.libraryBooks() {
		if b.Description != nil && *b.Description == "Alpha's Dune" {
			filled++
		}
	}
	require.Equal(t, 1, filled, "the Scan filled in the file placed on disk")
	got := metadataOf(t, resp, libraryFile(t, resp, "Dune.epub"))
	assert.Equal(t, models.UploadMetadataStateSkipped, got.State)
	b := f.libraryBook(got.BookID)
	assert.Equal(t, "Dune", b.Title)
	assert.Nil(t, b.Description)
	for _, fl := range b.Files {
		assert.Nil(t, fl.PublisherID, "a Scan filled in the File's publisher")
	}
}

// Skipping every match and taking them again leaves the ones the user
// skipped on their own skipped.
func TestUpload_TakingTheMatchesAgainKeepsTheOnesSkippedAlone(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", nil, false)
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})},
	}
	resp := f.review(f.sendAll(f.create(sources...), sources...))
	dune := f.matchFor(resp, "Dune.epub")
	rec := f.do(f.user, http.MethodPut, fmt.Sprintf("/api/uploads/current/matches/%d", dune.UploadFileID), uploads.SaveMatchPayload{UploadID: resp.ID, Skipped: true})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	resp = f.change("/matches/skip", uploads.SkipMatchesPayload{ChangePayload: at(resp), Skipped: true})
	resp = f.change("/matches/skip", uploads.SkipMatchesPayload{ChangePayload: at(resp), Skipped: false})
	assert.False(t, resp.MatchesSkipped)
	assert.True(t, f.matchFor(resp, "Dune.epub").Skipped)
	assert.False(t, f.matchFor(resp, "Neuromancer.epub").Skipped)
}

// A Book moved to another Library while its search runs is searched for
// there, though the searches still running were all there was to do.
func TestUpload_SearchesAgainForAMatchChangedWhileSearching(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", nil, false)
	other := f.addLibrary("Other", true)
	searched := make(chan struct{})
	release := make(chan struct{})
	var once, released sync.Once
	// Released however the test ends, or the fixture waits on the search.
	unblock := func() { released.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	f.service().SetAfterSearch(func() {
		once.Do(func() {
			close(searched)
			<-release
		})
	})
	src := t.TempDir()
	sources := []source{{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}}
	resp := f.sendAll(f.create(sources...), sources...)
	rec := f.do(f.user, http.MethodPost, "/api/uploads/current/review", at(resp))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	resp = decode[uploads.UploadResponse](t, rec)
	select {
	case <-searched:
	case <-time.After(10 * time.Second):
		t.Fatal("the search never ran")
	}

	// Not f.patch, which waits for the search held up here.
	rec = f.do(f.user, http.MethodPatch, fmt.Sprintf("/api/uploads/current/books/%d", book(t, resp, "Dune").ID), uploads.SetDestinationPayload{ChangePayload: at(resp), LibraryID: other.ID, LibraryPathID: other.LibraryPaths[0].ID})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	unblock()
	f.service().Wait()
	m := f.matchFor(f.current(), "Dune.epub")
	assert.Equal(t, other.ID, m.LibraryID)
	assert.Equal(t, models.UploadMatchStatusFound, m.Status)
}

// A review whose matches were never made, as when the request entering it
// ended between the two, makes them once they're asked for.
func TestUpload_AReviewMissingItsMatchesMakesThem(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", nil, false)
	src := t.TempDir()
	sources := []source{{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}}
	resp := f.sendAll(f.create(sources...), sources...)
	_, err := f.db.ExecContext(f.ctx, "UPDATE uploads SET reviewing = TRUE WHERE id = ?", resp.ID)
	require.NoError(t, err)

	require.Len(t, f.matches(), 1)
	f.service().Wait()
	assert.Equal(t, models.UploadMatchStatusFound, f.matchFor(f.current(), "Dune.epub").Status)
}

// A match the user took that changes nothing still identified the File.
func TestUpload_AMatchThatChangesNothingIdentifies(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", map[string]enricherResult{"Dune": {Description: "Alpha's Dune", Confidence: 0.95}}, false)
	src := t.TempDir()
	sources := []source{{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}}
	resp := f.review(f.sendAll(f.create(sources...), sources...))
	resp = f.addTaking(alphaMatch(file(t, resp, "Dune.epub").ID, map[string]any{}))
	m := metadataOf(t, resp, libraryFile(t, resp, "Dune.epub"))
	assert.Equal(t, models.UploadMetadataStateAccepted, m.State)
	assert.Nil(t, m.Error)
}

// Audiobooks combined with different choices get their metadata as the
// first Track in play order says, in the review and once added alike.
func TestUpload_ACombinedAudiobookGetsItsFirstTracksChoice(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", map[string]enricherResult{"Dune": {Description: "Alpha's Dune", Confidence: 0.95}}, false)
	src := t.TempDir()
	// Read by different narrators, so two audiobooks; the second has the
	// first Track.
	sources := []source{
		mp3(t, src, "Dune", "02.mp3", testgen.MP3Options{Title: "Chapter 2", Album: "Dune", Composer: "Scott Brick", Track: "2"}),
		mp3(t, src, "Dune", "03.mp3", testgen.MP3Options{Title: "Chapter 3", Album: "Dune", Composer: "Scott Brick", Track: "3"}),
		mp3(t, src, "Dune", "01.mp3", testgen.MP3Options{Title: "Chapter 1", Album: "Dune", Composer: "Simon Vance", Track: "1"}),
	}
	resp := f.sendAll(f.create(sources...), sources...)
	require.Len(t, resp.Books, 1)
	require.Len(t, resp.Audiobooks, 2)
	brick, vance := audiobookOf(t, resp, "02.mp3"), audiobookOf(t, resp, "01.mp3")
	automatic := models.UploadMetadataAutomatic
	resp = f.change(fmt.Sprintf("/files/%d/metadata", file(t, resp, "01.mp3").ID), uploads.SetFileMetadataPayload{ChangePayload: at(resp), Metadata: &automatic})
	resp = f.audiobookChange(brick.ID, "combine", uploads.CombineAudiobooksPayload{ChangePayload: at(resp), AudiobookIDs: []int{vance.ID}})
	require.Len(t, resp.Audiobooks, 1)

	// Chapter 1 is Automatic, so there's nothing to go through.
	assert.False(t, resp.NeedsReview)
	resp = f.add()
	m := metadataOf(t, resp, libraryFile(t, resp, "01.mp3"))
	assert.Equal(t, models.UploadMetadataAutomatic, m.Mode)
}

// A match is the review's: once its Book is being added, changing it would
// change nothing, or change it partway through.
func TestUpload_MatchesChangeOnlyInTheReview(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", nil, false)
	src := t.TempDir()
	sources := []source{{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}}
	resp := f.review(f.sendAll(f.create(sources...), sources...))
	dune := f.matchFor(resp, "Dune.epub")
	resp = f.add()

	rec := f.do(f.user, http.MethodPut, fmt.Sprintf("/api/uploads/current/matches/%d", dune.UploadFileID), uploads.SaveMatchPayload{UploadID: resp.ID, Skipped: true})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	rec = f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/matches/%d/search", dune.UploadFileID), uploads.SearchMatchPayload{UploadID: resp.ID, MatchSearch: uploads.MatchSearch{Query: "Dune"}})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	rec = f.do(f.user, http.MethodPost, "/api/uploads/current/matches/skip", uploads.SkipMatchesPayload{ChangePayload: at(resp), Skipped: true})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
}

// Applying a match after skipping every match takes only that one: the
// rest still keep their own metadata.
func TestUpload_ApplyingAMatchAfterSkippingAllTakesOnlyThatOne(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", nil, false)
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})},
	}
	resp := f.review(f.sendAll(f.create(sources...), sources...))
	resp = f.change("/matches/skip", uploads.SkipMatchesPayload{ChangePayload: at(resp), Skipped: true})

	dune := f.matchFor(resp, "Dune.epub")
	rec := f.do(f.user, http.MethodPut, fmt.Sprintf("/api/uploads/current/matches/%d", dune.UploadFileID), uploads.SaveMatchPayload{UploadID: resp.ID, Reviewed: true})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	after := f.current()
	assert.False(t, after.MatchesSkipped)
	assert.Greater(t, after.Revision, resp.Revision, "a change the user made")
	assert.False(t, f.matchFor(after, "Dune.epub").Skipped)
	assert.True(t, f.matchFor(after, "Neuromancer.epub").Skipped)
}

// Searching again only shows what's found: the match changes when the user
// applies one of its results.
func TestUpload_SearchingAgainChangesNothingUntilApplied(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", map[string]enricherResult{"Dune": {Description: "Alpha's Dune", Confidence: 0.95}}, false)
	src := t.TempDir()
	sources := []source{{path: testgen.GenerateEPUB(t, src, "Dune 1.epub", testgen.EPUBOptions{Title: "Dune 1", Authors: []string{"Frank Herbert"}})}}
	resp := f.review(f.sendAll(f.create(sources...), sources...))
	m := f.matchFor(resp, "Dune 1.epub")
	require.Empty(t, m.Results.Results)

	search := uploads.MatchSearch{Query: "Dune"}
	rec := f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/matches/%d/search", m.UploadFileID), uploads.SearchMatchPayload{
		UploadID: resp.ID, MatchSearch: search,
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	found := decode[plugins.PluginSearchResponse](t, rec)
	require.Len(t, found.Results, 1)
	assert.Equal(t, []string{"Dune 1|epub", "Dune|epub"}, f.searches())
	kept := f.matchFor(resp, "Dune 1.epub")
	assert.Equal(t, "Dune 1", kept.Search.Query, "a search alone changes nothing")
	assert.Empty(t, kept.Results.Results)

	// Applying one of its results keeps it, and the search it came from.
	picked, err := json.Marshal(found.Results[0])
	require.NoError(t, err)
	results, err := json.Marshal(found)
	require.NoError(t, err)
	rec = f.do(f.user, http.MethodPut, fmt.Sprintf("/api/uploads/current/matches/%d", m.UploadFileID), uploads.SaveMatchPayload{
		UploadID: resp.ID, Picked: picked, Reviewed: true, Search: &search, Results: results,
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	kept = f.matchFor(resp, "Dune 1.epub")
	assert.Equal(t, "Dune", kept.Search.Query, "kept for a reload")
	assert.Empty(t, kept.Search.Author)
	require.Len(t, kept.Results.Results, 1)
	require.NotNil(t, kept.Picked)
	assert.Equal(t, "Alpha's Dune", kept.Picked.Description)
	assert.Equal(t, models.UploadMatchStatusFound, kept.Status)
}

// A match no longer applies once what it rested on changes.
func TestUpload_MatchesFollowChangesToTheirBooks(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", nil, false)
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GeneratePDF(t, src, "Dune.pdf", testgen.PDFOptions{})},
	}
	resp := f.review(f.sendAll(f.create(sources...), sources...))
	require.Len(t, resp.Books, 1)
	matches := f.matches()
	require.Len(t, matches, 2)
	epub, pdf := f.matchFor(resp, "Dune.epub"), f.matchFor(resp, "Dune.pdf")
	assert.True(t, epub.SetsBook, "the first main file sets the Book's fields")
	assert.False(t, pdf.SetsBook)
	for _, m := range []uploads.UploadMatchResponse{epub, pdf} {
		rec := f.do(f.user, http.MethodPut, fmt.Sprintf("/api/uploads/current/matches/%d", m.UploadFileID), uploads.SaveMatchPayload{UploadID: resp.ID, Reviewed: true})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	}

	// A supplement has no match, and the next main file takes over setting
	// the Book's fields, so its review starts over.
	resp = f.change(fmt.Sprintf("/files/%d/role", file(t, resp, "Dune.epub").ID), uploads.RolePayload{ChangePayload: at(resp), Supplement: true})
	require.Len(t, f.matches(), 1)
	pdf = f.matchFor(resp, "Dune.pdf")
	assert.True(t, pdf.SetsBook)
	assert.False(t, pdf.Reviewed)
	assert.Len(t, f.searches(), 2, "not searched again")

	// Another Library searches again.
	other := f.addLibrary("Other", true)
	resp = f.patch(fmt.Sprintf("/books/%d", book(t, resp, "Dune").ID), uploads.SetDestinationPayload{ChangePayload: at(resp), LibraryID: other.ID, LibraryPathID: other.LibraryPaths[0].ID})
	f.service().Wait()
	pdf = f.matchFor(resp, "Dune.pdf")
	assert.Equal(t, other.ID, pdf.LibraryID)
	assert.Equal(t, models.UploadMatchStatusFound, pdf.Status)
	assert.Len(t, f.searches(), 3)

	// Changes while arranging wait for the review.
	resp = f.change("/arrange", at(resp))
	resp = f.change(fmt.Sprintf("/files/%d/role", file(t, resp, "Dune.epub").ID), uploads.RolePayload{ChangePayload: at(resp), Supplement: false})
	assert.Len(t, f.matches(), 1)
	f.review(resp)
	assert.Len(t, f.matches(), 2)
	assert.Len(t, f.searches(), 4)
}

// A File that joins a Book in a library doesn't set that Book's fields.
func TestUpload_AFileJoiningALibraryBookDoesntSetItsFields(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	existing := f.seed(filepath.Join(f.libDir, "Dune"), "Dune", func(dir string) { dune(t, dir) })
	f.installEnricher("alpha", map[string]enricherResult{"Dune": {Description: "Alpha's Dune", Publisher: "Alpha Press", Confidence: 0.95}}, false)
	src := t.TempDir()
	sources := []source{{path: testgen.GenerateEPUB(t, src, "Dune (Ace).epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, Description: "Another edition"})}}
	resp := f.sendAll(f.create(sources...), sources...)
	resp = f.answer(resp, book(t, resp, "Dune").ID, models.UploadBookAnswerExisting)
	resp = f.review(resp)
	m := f.matchFor(resp, "Dune (Ace).epub")
	assert.True(t, m.Joins)
	assert.False(t, m.SetsBook)

	resp = f.addTaking(alphaMatch(m.UploadFileID, map[string]any{"publisher": "Alpha Press"}))
	got := metadataOf(t, resp, libraryFile(t, resp, "Dune (Ace).epub"))
	assert.Equal(t, models.UploadMetadataStateAccepted, got.State)
	assert.Equal(t, existing.ID, got.BookID)
	for _, file := range f.libraryBook(existing.ID).Files {
		if file.ID == got.FileID {
			require.NotNil(t, file.Publisher)
			assert.Equal(t, "Alpha Press", file.Publisher.Name)
		}
	}
}

// What the user chose for a File joining one library Book isn't kept when
// it joins another, even in the same Library, where its search still holds.
func TestUpload_JoiningAnotherLibraryBookDropsTheChoice(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.seed(filepath.Join(f.libDir, "Dune"), "Dune", func(dir string) { dune(t, dir) })
	other := f.seed(filepath.Join(f.libDir, "Dune Messiah"), "Dune Messiah", func(dir string) {
		testgen.GenerateEPUB(t, dir, "Dune Messiah.epub", testgen.EPUBOptions{Title: "Dune Messiah", Authors: []string{"Frank Herbert"}})
	})
	f.installEnricher("alpha", map[string]enricherResult{"Dune": {Description: "Alpha's Dune", Confidence: 0.95}}, false)
	src := t.TempDir()
	sources := []source{{path: testgen.GenerateEPUB(t, src, "Dune (Ace).epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, Description: "Another edition"})}}
	resp := f.sendAll(f.create(sources...), sources...)
	resp = f.answer(resp, book(t, resp, "Dune").ID, models.UploadBookAnswerExisting)
	resp = f.review(resp)
	m := f.matchFor(resp, "Dune (Ace).epub")
	require.True(t, m.Joins)
	rec := f.do(f.user, http.MethodPut, fmt.Sprintf("/api/uploads/current/matches/%d", m.UploadFileID), uploads.SaveMatchPayload{
		UploadID: resp.ID, Picked: mustJSON(t, m.Results.Results[0]), Draft: json.RawMessage(`{"fields":{"title":true}}`), Reviewed: true,
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	searched := len(f.searches())

	resp = f.change("/arrange", at(f.current()))
	b := book(t, resp, "Dune")
	resp = f.change(fmt.Sprintf("/books/%d/answer", b.ID), uploads.AnswerPayload{
		ChangePayload: at(resp), Answer: models.UploadBookAnswerExisting, MatchBookID: *b.MatchBookID, BookID: &other.ID,
	})
	resp = f.review(resp)
	m = f.matchFor(resp, "Dune (Ace).epub")
	assert.True(t, m.Joins)
	assert.False(t, m.Reviewed)
	assert.Nil(t, m.Picked)
	assert.JSONEq(t, "null", string(m.Draft))
	assert.Len(t, f.searches(), searched, "the same Library's search still holds")
}

// The ebook's match is applied before the audiobook of its Book is filled
// in automatically, which searches with the title it gave.
func TestUpload_AutomaticFilesSearchWithTheMatchesTaken(t *testing.T) {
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
	assert.Nil(t, file(t, resp, "01 Dune.mp3").Metadata, "the same as its Book's follows the Book")
	resp = f.review(resp)
	require.Len(t, f.matches(), 1)
	assert.Equal(t, []string{"Dune|epub"}, f.searches())

	resp = f.addTaking(alphaMatch(file(t, resp, "Dune.epub").ID, map[string]any{"title": "Dune Messiah"}))
	assert.Equal(t, []string{"Dune|epub", "Dune Messiah|mp3"}, f.searches())
	assert.Equal(t, models.UploadMetadataStateAccepted, metadataOf(t, resp, libraryFile(t, resp, "Dune.epub")).State)
	audio := metadataOf(t, resp, libraryFile(t, resp, "01 Dune.mp3"))
	assert.Equal(t, libraryFile(t, resp, "01 Dune.mp3"), libraryFile(t, resp, "02 Dune.mp3"), "one File of two Tracks")
	assert.Equal(t, models.UploadMetadataStateFilled, audio.State)
	assert.False(t, audio.SetsBook)
	assert.False(t, resp.Pending)
}

// An audiobook's match is searched for with its Tracks in play order.
func TestUpload_AnAudiobooksMatchIsForAllItsTracks(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", nil, false)
	src := t.TempDir()
	tracks := audiobook(t, src, "", 2)
	resp := f.review(f.sendAll(f.create(tracks...), tracks...))
	matches := f.matches()
	require.Len(t, matches, 1)
	assert.Equal(t, file(t, resp, "01 Dune.mp3").ID, matches[0].UploadFileID)
	assert.True(t, matches[0].SetsBook)
	assert.Equal(t, []string{"Dune|mp3"}, f.searches())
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
	for _, m := range resp.Outcomes {
		assert.Equal(t, models.UploadMetadataStateNoMatch, m.State)
	}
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

// A plugin that fails while searching for an Identify match is said to
// have failed, not to have found nothing.
func TestUpload_IdentifyShowsAFailedPlugin(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("down", nil, true)
	src := t.TempDir()
	sources := []source{{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}}
	resp := f.review(f.sendAll(f.create(sources...), sources...))
	match := f.matchFor(resp, "Dune.epub")
	require.Len(t, match.Results.Errors, 1, "the review shows why")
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
	assert.False(t, f.current().NeedsReview, "nothing to go through")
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
	resp := f.sendAll(f.create(sources...), sources...)
	assert.True(t, resp.ReviewReady)
	assert.False(t, resp.NeedsReview)
	resp = f.add()
	assert.Empty(t, f.matches())
	assert.Empty(t, resp.Outcomes)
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

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	encoded, err := json.Marshal(v)
	require.NoError(t, err)
	return encoded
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
	// Nor does it see what the review would show, a Book it joins included.
	for _, path := range []string{"/matches", fmt.Sprintf("/books/%d/preview", book(t, resp, "Dune").ID)} {
		rec = f.get(path)
		assert.Equal(t, http.StatusForbidden, rec.Code, path)
	}
}
