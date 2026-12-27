package worker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/aliases"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/binder"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/cbzpages"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/genres"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/pdfpages"
	"github.com/shishobooks/shisho/pkg/people"
	"github.com/shishobooks/shisho/pkg/plugins"
	"github.com/shishobooks/shisho/pkg/publishers"
	"github.com/shishobooks/shisho/pkg/tags"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const identifyTestParserManifest = `{
  "manifestVersion": 1,
  "id": "idtest-parser",
  "name": "IDTest Parser",
  "version": "1.0.0",
  "capabilities": {"fileParser": {"description": "Parses idtest files", "types": ["idtest"]}}
}`

// The parser stands in for embedded file metadata.
const identifyTestParserJS = `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        return {
          title: "Embedded Title",
          subtitle: "Embedded Subtitle",
          description: "Embedded description",
          publisher: "Embedded Publisher",
          url: "https://example.com/embedded",
          releaseDate: "2020-01-02",
          language: "en",
          abridged: true
        };
      }
    }
  };
})();`

const identifyTestEnricherManifest = `{
  "manifestVersion": 1,
  "id": "auto-enricher",
  "name": "Auto Enricher",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "description": "Proposes a description, publisher, genres, and identifiers",
      "fileTypes": ["idtest"],
      "fields": ["description", "publisher", "genres", "identifiers"]
    }
  }
}`

// The enricher runs on every ordinary Scan with plugin priority, which is
// what used to overwrite values edited during Identify.
const identifyTestEnricherJS = `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(ctx) {
        return { results: [{
          description: "Plugin description",
          publisher: "Plugin Publisher",
          genres: ["Plugin Genre"],
          identifiers: [{ type: "isbn_13", value: "9780316769488" }, { type: "asin", value: "B01ABC1234" }]
        }] };
      }
    }
  };
})();`

// newIdentifyServer serves the real POST /plugins/search and
// /plugins/apply routes against the test database, with the same store wiring
// pkg/server uses.
func newIdentifyServer(t *testing.T, tc *testContext, opts ...func(*plugins.EnrichDeps)) *echo.Echo {
	t.Helper()

	e := echo.New()
	b, err := binder.New()
	require.NoError(t, err)
	e.Binder = b
	e.HTTPErrorHandler = errcodes.NewHandler().Handle

	store := books.NewPluginMetadataStore(tc.bookService)
	g := e.Group("/plugins", func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			auth.SetUser(c, &models.User{ID: 1, LibraryAccess: []*models.UserLibraryAccess{{LibraryID: nil}}})
			return next(c)
		}
	})
	deps := &plugins.EnrichDeps{
		BookStore:       store,
		RelStore:        store,
		IdentStore:      store,
		PersonFinder:    people.NewService(tc.db),
		GenreFinder:     genres.NewService(tc.db),
		TagFinder:       tags.NewService(tc.db),
		PublisherFinder: publishers.NewService(tc.db),
		SearchIndexer:   tc.worker.searchService,
		// The production extractor, so page-based cover applies exercise the
		// real on-disk install rather than a stub.
		PageExtractor: books.NewPluginPageExtractor(cbzpages.NewCache(t.TempDir()), pdfpages.NewCache(t.TempDir(), 150, 85)),
		NameResolver:  aliases.NewService(tc.db),
		// The server default from the worker's config, as pkg/server passes
		// it, so Identify and scans read one setting.
		DefaultConfidenceThreshold: tc.worker.config.EnrichmentConfidenceThreshold,
	}
	for _, opt := range opts {
		opt(deps)
	}
	plugins.RegisterIdentifyRoutes(g, tc.worker.pluginService, tc.worker.pluginManager, tc.db, deps)
	return e
}

func postIdentifyApply(t *testing.T, e *echo.Echo, payload plugins.PluginApplyPayload) {
	t.Helper()
	postIdentifyApplyResponse(t, e, payload)
}

// postIdentifyApplyResponse is postIdentifyApply for tests that assert on the
// response body, such as the warnings a skipped cover produces.
func postIdentifyApplyResponse(t *testing.T, e *echo.Echo, payload plugins.PluginApplyPayload) plugins.PluginApplyResponse {
	t.Helper()
	body, err := json.Marshal(payload)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/plugins/apply", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var resp plugins.PluginApplyResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	return resp
}

func postIdentifySearch(t *testing.T, e *echo.Echo, payload plugins.PluginSearchPayload) plugins.PluginSearchResponse {
	t.Helper()
	body, err := json.Marshal(payload)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/plugins/search", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var resp plugins.PluginSearchResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	return resp
}

// identifyScanFixture is a scanned one-file library whose embedded metadata
// comes from the idtest parser and whose auto-enricher proposes a description
// and publisher on every ordinary Scan.
type identifyScanFixture struct {
	tc *testContext
}

func newIdentifyScanFixture(t *testing.T) *identifyScanFixture {
	t.Helper()

	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)
	installTestPlugin(t, tc, pluginDir, "idtest-parser", identifyTestParserManifest, identifyTestParserJS)
	installTestPlugin(t, tc, pluginDir, "auto-enricher", identifyTestEnricherManifest, identifyTestEnricherJS)
	require.NoError(t, tc.worker.pluginService.AppendToOrder(context.Background(), models.PluginHookMetadataEnricher, "test", "auto-enricher"))
	require.NoError(t, tc.worker.pluginManager.LoadAll(context.Background()))

	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})
	bookDir := filepath.Join(libraryPath, "Embedded Title")
	require.NoError(t, os.MkdirAll(bookDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(bookDir, "book.idtest"), []byte("content"), 0644))

	require.NoError(t, tc.runScan())
	return &identifyScanFixture{tc: tc}
}

func (f *identifyScanFixture) retrieve(t *testing.T) (*models.Book, *models.File) {
	t.Helper()
	allBooks := f.tc.listBooks()
	require.Len(t, allBooks, 1)
	book, err := f.tc.bookService.RetrieveBook(f.tc.ctx, books.RetrieveBookOptions{ID: &allBooks[0].ID})
	require.NoError(t, err)
	require.Len(t, book.Files, 1)
	return book, book.Files[0]
}

// ordinaryScan rescans the file the way a plain Resync does: no refresh, no
// reset, auto-enrichers on.
func (f *identifyScanFixture) ordinaryScan(t *testing.T, fileID int) {
	t.Helper()
	_, err := f.tc.worker.scanInternal(f.tc.ctx, ScanOptions{FileID: fileID}, nil)
	require.NoError(t, err)
}

// TestIdentifyApply_ThenOrdinaryScan verifies Identify attribution by its
// user-visible consequence: what the next ordinary Scan does to the values.
func TestIdentifyApply_ThenOrdinaryScan(t *testing.T) {
	t.Parallel()

	f := newIdentifyScanFixture(t)
	tc := f.tc

	book, file := f.retrieve(t)
	require.Equal(t, "Plugin description", *book.Description, "precondition: the auto-enricher wins the first Scan")
	require.Equal(t, "Plugin Publisher", file.Publisher.Name)
	require.Equal(t, "Embedded Subtitle", *book.Subtitle)

	postIdentifyApply(t, newIdentifyServer(t, tc), plugins.PluginApplyPayload{
		BookID: book.ID,
		FileID: &file.ID,
		Fields: map[string]any{
			// Edited away from the proposal.
			"description": "My edited description",
			"publisher":   "My Publisher",
			// Explicit Clears.
			"subtitle":     "",
			"url":          "",
			"release_date": "",
			"language":     "",
		},
		Sources: map[string]string{
			"description": plugins.SourceIntentUser,
			"publisher":   plugins.SourceIntentUser,
		},
		PluginScope: "test",
		PluginID:    "auto-enricher",
	})

	book, file = f.retrieve(t)
	require.Equal(t, "My edited description", *book.Description)
	require.Equal(t, models.DataSourceManual, *book.DescriptionSource)
	require.Equal(t, "My Publisher", file.Publisher.Name)
	require.Equal(t, models.DataSourceManual, *file.PublisherSource)
	// An Explicit Clear leaves a protected empty slot, as the Edit form does.
	require.Nil(t, book.Subtitle)
	require.Equal(t, models.DataSourceManual, *book.SubtitleSource)
	require.Nil(t, file.URL)
	require.Equal(t, models.DataSourceManual, *file.URLSource)
	require.Nil(t, file.ReleaseDate)
	require.Equal(t, models.DataSourceManual, *file.ReleaseDateSource)
	require.Nil(t, file.Language)
	require.Equal(t, models.DataSourceManual, *file.LanguageSource)

	f.ordinaryScan(t, file.ID)

	book, file = f.retrieve(t)
	assert.Equal(t, "My edited description", *book.Description, "a manual Identify edit must survive auto-enrichment")
	assert.Equal(t, models.DataSourceManual, *book.DescriptionSource)
	assert.Equal(t, "My Publisher", file.Publisher.Name, "a manual Identify edit must survive auto-enrichment")
	assert.Equal(t, models.DataSourceManual, *file.PublisherSource)

	assert.Nil(t, book.Subtitle, "a cleared subtitle must stay empty")
	assert.Nil(t, file.URL, "a cleared URL must stay empty")
	assert.Nil(t, file.ReleaseDate, "a cleared release date must stay empty")
	assert.Nil(t, file.Language, "a cleared language must stay empty")
}

// TestIdentifyApply_ClearedEnricherFields_ThenOrdinaryScan covers the cleared
// fields the first test spends on manual edits, plus Abridged. Clearing a
// value a bad match set must hold, or the next Scan's automatic search could
// put it back.
func TestIdentifyApply_ClearedEnricherFields_ThenOrdinaryScan(t *testing.T) {
	t.Parallel()

	f := newIdentifyScanFixture(t)

	book, file := f.retrieve(t)
	require.NotNil(t, file.Abridged, "precondition: the first Scan reads embedded abridged")
	require.True(t, *file.Abridged)

	postIdentifyApply(t, newIdentifyServer(t, f.tc), plugins.PluginApplyPayload{
		BookID: book.ID,
		FileID: &file.ID,
		Fields: map[string]any{
			"description": "",
			"publisher":   "",
			"abridged":    nil,
		},
		PluginScope: "test",
		PluginID:    "auto-enricher",
	})

	book, file = f.retrieve(t)
	require.Nil(t, book.Description)
	require.Equal(t, models.DataSourceManual, *book.DescriptionSource)
	require.Nil(t, file.PublisherID)
	require.Equal(t, models.DataSourceManual, *file.PublisherSource)
	require.Nil(t, file.Abridged)
	require.Equal(t, models.DataSourceManual, *file.AbridgedSource)

	f.ordinaryScan(t, file.ID)

	book, file = f.retrieve(t)
	assert.Nil(t, book.Description, "a cleared description must not be refilled by the plugin")
	assert.Nil(t, file.Publisher, "a cleared publisher must not be refilled by the plugin")
	assert.Nil(t, file.Abridged, "a cleared abridged flag must stay empty")
}

// TestIdentifyApply_ClearedCollections_ThenOrdinaryScan covers clearing a
// relationship collection the plugin would fill again.
func TestIdentifyApply_ClearedCollections_ThenOrdinaryScan(t *testing.T) {
	t.Parallel()

	f := newIdentifyScanFixture(t)
	book, file := f.retrieve(t)

	require.Len(t, book.BookGenres, 1, "precondition: the auto-enricher sets a genre")

	postIdentifyApply(t, newIdentifyServer(t, f.tc), plugins.PluginApplyPayload{
		BookID:      book.ID,
		FileID:      &file.ID,
		Fields:      map[string]any{"genres": []any{}},
		PluginScope: "test",
		PluginID:    "auto-enricher",
	})
	book, _ = f.retrieve(t)
	require.Empty(t, book.BookGenres)
	require.Equal(t, models.DataSourceManual, *book.GenreSource)

	f.ordinaryScan(t, file.ID)

	book, _ = f.retrieve(t)
	assert.Empty(t, book.BookGenres, "cleared genres must stay empty")
}

// TestIdentifyApply_ClearedField_RefreshFillsIt shows the protected empty slot
// an Explicit Clear leaves is not permanent: Refresh all metadata fills it.
func TestIdentifyApply_ClearedField_RefreshFillsIt(t *testing.T) {
	t.Parallel()

	f := newIdentifyScanFixture(t)
	book, file := f.retrieve(t)
	postIdentifyApply(t, newIdentifyServer(t, f.tc), plugins.PluginApplyPayload{
		BookID:      book.ID,
		FileID:      &file.ID,
		Fields:      map[string]any{"description": ""},
		PluginScope: "test",
		PluginID:    "auto-enricher",
	})
	f.ordinaryScan(t, file.ID)
	book, _ = f.retrieve(t)
	require.Nil(t, book.Description)

	_, err := f.tc.worker.scanInternal(f.tc.ctx, ScanOptions{FileID: file.ID, ForceRefresh: true}, nil)
	require.NoError(t, err)

	book, _ = f.retrieve(t)
	require.NotNil(t, book.Description)
	assert.Equal(t, "Plugin description", *book.Description)
}

// TestIdentifySearch_ShowsAliasesAsTheirEntity covers a second Identify after
// the publisher and genre a plugin proposes were renamed, keeping the plugin's
// names as Aliases. The results must name the entities the book already has,
// or the review form shows an unchanged field as a change.
func TestIdentifySearch_ShowsAliasesAsTheirEntity(t *testing.T) {
	t.Parallel()

	f := newIdentifyScanFixture(t)
	tc := f.tc
	book, file := f.retrieve(t)
	require.Equal(t, "Plugin Publisher", file.Publisher.Name, "precondition: the auto-enricher set the publisher")
	require.Len(t, book.BookGenres, 1)
	require.Equal(t, "Plugin Genre", book.BookGenres[0].Genre.Name, "precondition: the auto-enricher set the genre")

	aliasSvc := aliases.NewService(tc.db)
	publisher := file.Publisher
	publisher.Name = "Real Publisher"
	_, err := tc.db.NewUpdate().Model(publisher).Column("name").WherePK().Exec(tc.ctx)
	require.NoError(t, err)
	require.NoError(t, aliasSvc.AddAlias(tc.ctx, aliases.PublisherConfig, publisher.ID, "Plugin Publisher", book.LibraryID))
	genre := book.BookGenres[0].Genre
	genre.Name = "Real Genre"
	_, err = tc.db.NewUpdate().Model(genre).Column("name").WherePK().Exec(tc.ctx)
	require.NoError(t, err)
	require.NoError(t, aliasSvc.AddAlias(tc.ctx, aliases.GenreConfig, genre.ID, "Plugin Genre", book.LibraryID))

	resp := postIdentifySearch(t, newIdentifyServer(t, tc), plugins.PluginSearchPayload{
		Query:  "Embedded Title",
		BookID: book.ID,
		FileID: &file.ID,
	})

	require.Len(t, resp.Results, 1)
	assert.Equal(t, "Real Publisher", resp.Results[0].Publisher)
	assert.Equal(t, []string{"Real Genre"}, resp.Results[0].Genres)
}

// identifyApplyRelationshipsFixture is a scanned book with an Identify server
// and a stored author and narrator, where each Person has an Alias.
type identifyApplyRelationshipsFixture struct {
	*identifyScanFixture
	server *echo.Echo
	bookID int
	fileID int
}

func newIdentifyApplyRelationshipsFixture(t *testing.T) *identifyApplyRelationshipsFixture {
	t.Helper()

	f := &identifyApplyRelationshipsFixture{identifyScanFixture: newIdentifyScanFixture(t)}
	tc := f.tc
	book, file := f.retrieve(t)
	f.bookID, f.fileID = book.ID, file.ID
	f.server = newIdentifyServer(t, tc)

	// Narrators apply only to audiobooks.
	file.FileType = models.FileTypeM4B
	_, err := tc.db.NewUpdate().Model(file).Column("file_type").WherePK().Exec(tc.ctx)
	require.NoError(t, err)

	f.apply(t, map[string]any{
		"authors":   []any{map[string]any{"name": "Jane Doe", "role": "writer"}},
		"narrators": []any{"Nora Reed"},
	})
	book, file = f.retrieve(t)
	require.Len(t, book.Authors, 1, "precondition: the author is stored")
	require.Len(t, file.Narrators, 1, "precondition: the narrator is stored")

	aliasSvc := aliases.NewService(tc.db)
	require.NoError(t, aliasSvc.AddAlias(tc.ctx, aliases.PersonConfig, book.Authors[0].PersonID, "J. Doe", book.LibraryID))
	require.NoError(t, aliasSvc.AddAlias(tc.ctx, aliases.PersonConfig, file.Narrators[0].PersonID, "N. Reed", book.LibraryID))
	return f
}

func (f *identifyApplyRelationshipsFixture) apply(t *testing.T, fields map[string]any) {
	t.Helper()
	f.applyWithSources(t, fields, nil)
}

// applyWithSources applies fields with the given SourceIntents. A field with
// no intent counts as a user edit, which stores the manual source.
func (f *identifyApplyRelationshipsFixture) applyWithSources(t *testing.T, fields map[string]any, sources map[string]string) {
	t.Helper()
	postIdentifyApply(t, f.server, plugins.PluginApplyPayload{
		BookID:      f.bookID,
		FileID:      &f.fileID,
		Fields:      fields,
		Sources:     sources,
		PluginScope: "test",
		PluginID:    "auto-enricher",
	})
}

// fromPlugin marks every given field as accepted from the plugin, so a change
// would store the plugin's source rather than manual.
func fromPlugin(keys ...string) map[string]string {
	sources := make(map[string]string, len(keys))
	for _, key := range keys {
		sources[key] = plugins.SourceIntentPlugin
	}
	return sources
}

// Names that resolve to one Person, by a different case or an Alias, are one
// entry, as the book edit form stores them.
func TestIdentifyApply_NamesForOnePersonAreStoredOnce(t *testing.T) {
	t.Parallel()

	f := newIdentifyApplyRelationshipsFixture(t)
	// One collection per apply, so each apply exercises one of them.
	f.apply(t, map[string]any{
		"narrators": []any{"Nora Reed", "NORA REED", "N. Reed", "Ida Vale"},
	})
	f.apply(t, map[string]any{
		"authors": []any{
			map[string]any{"name": "Max Fern", "role": "writer"},
			map[string]any{"name": "Jane Doe", "role": "writer"},
			map[string]any{"name": "JANE DOE", "role": "writer"},
			map[string]any{"name": "J. Doe", "role": " writer "},
			map[string]any{"name": "Jane Doe", "role": "editor"},
			map[string]any{"name": "Max Fern"},
			map[string]any{"name": "max fern"},
		},
	})

	book, file := f.retrieve(t)
	assert.Equal(t, []credit{
		{"Max Fern", "writer", 1},
		{"Jane Doe", "writer", 2},
		{"Jane Doe", "editor", 3},
		{"Max Fern", "", 4},
	}, authorCredits(book), "each Person and role once, numbered without gaps")

	narrators := make([]credit, 0, len(file.Narrators))
	for _, n := range file.Narrators {
		narrators = append(narrators, credit{n.Person.Name, "", n.SortOrder})
	}
	assert.Equal(t, []credit{{"Nora Reed", "", 1}, {"Ida Vale", "", 2}}, narrators)
}

type credit struct {
	name, role string
	sortOrder  int
}

func authorCredits(book *models.Book) []credit {
	credits := make([]credit, 0, len(book.Authors))
	for _, a := range book.Authors {
		role := ""
		if a.Role != nil {
			role = *a.Role
		}
		credits = append(credits, credit{a.Person.Name, role, a.SortOrder})
	}
	return credits
}

// Repeating a Person the book already lists is not a change, so the stored
// rows and their sources stay as they are, even when the proposal is
// accepted from the plugin.
func TestIdentifyApply_RepeatedStoredPersonIsUnchanged(t *testing.T) {
	t.Parallel()

	f := newIdentifyApplyRelationshipsFixture(t)
	before, beforeFile := f.retrieve(t)
	require.Equal(t, models.DataSourceManual, before.AuthorSource, "precondition: the fixture's apply stored a manual source")
	require.NotNil(t, beforeFile.NarratorSource)
	require.Equal(t, models.DataSourceManual, *beforeFile.NarratorSource, "precondition: the fixture's apply stored a manual source")

	f.applyWithSources(t, map[string]any{
		"authors": []any{
			map[string]any{"name": "Jane Doe", "role": "writer"},
			map[string]any{"name": "J. Doe", "role": "writer"},
		},
		"narrators": []any{"Nora Reed", "nora reed"},
	}, fromPlugin("authors", "narrators"))

	book, file := f.retrieve(t)
	require.Len(t, book.Authors, 1)
	assert.Equal(t, before.Authors[0].ID, book.Authors[0].ID, "the author row is kept")
	assert.Equal(t, models.DataSourceManual, book.AuthorSource, "an unchanged collection keeps its source")
	require.Len(t, file.Narrators, 1)
	assert.Equal(t, beforeFile.Narrators[0].ID, file.Narrators[0].ID, "the narrator row is kept")
	require.NotNil(t, file.NarratorSource)
	assert.Equal(t, models.DataSourceManual, *file.NarratorSource, "an unchanged collection keeps its source")
}

// A book can already hold a Person twice without a role, since the unique
// index treats NULL roles as distinct. Applying the same credits removes the
// repeated row and keeps the first one where it is, without rewriting the
// rest, and is still no change to the collection, so its source stays.
func TestIdentifyApply_StoredRepeatsAreMergedWithoutChangingSource(t *testing.T) {
	t.Parallel()

	f := newIdentifyApplyRelationshipsFixture(t)
	before, _ := f.retrieve(t)
	person := before.Authors[0].Person

	for _, proposal := range [][]any{
		{map[string]any{"name": "Jane Doe"}, map[string]any{"name": "JANE DOE"}},
		{map[string]any{"name": "Jane Doe"}},
	} {
		_, err := f.tc.db.NewDelete().Model((*models.Author)(nil)).Where("book_id = ?", f.bookID).Exec(f.tc.ctx)
		require.NoError(t, err)
		rows := make([]*models.Author, 2)
		for i := range rows {
			rows[i] = &models.Author{BookID: f.bookID, PersonID: person.ID, SortOrder: i + 1}
			_, err := f.tc.db.NewInsert().Model(rows[i]).Exec(f.tc.ctx)
			require.NoError(t, err)
		}

		f.applyWithSources(t, map[string]any{"authors": proposal}, fromPlugin("authors"))

		book, _ := f.retrieve(t)
		assert.Equal(t, []credit{{"Jane Doe", "", 1}}, authorCredits(book), "the repeated rows are stored once")
		assert.Equal(t, rows[0].ID, book.Authors[0].ID, "the first row is kept, not recreated")
		assert.Equal(t, models.DataSourceManual, book.AuthorSource, "the same credits keep their source")
	}
}

// cleanupAfterGenre runs the orphan genre cleanup right after each genre is
// found or created, as a Scan or a delete finishing meanwhile would.
type cleanupAfterGenre struct{ svc *genres.Service }

func (c cleanupAfterGenre) FindOrCreateGenre(ctx context.Context, name string, libraryID int) (*models.Genre, error) {
	genre, err := c.svc.FindOrCreateGenre(ctx, name, libraryID)
	if err != nil {
		return nil, err
	}
	if _, err := c.svc.CleanupOrphanedGenres(ctx); err != nil {
		return nil, err
	}
	return genre, nil
}

// A genre an apply creates survives a cleanup that runs before the apply
// links it to the Book.
func TestIdentifyApply_KeepsWhatItCreatesFromACleanupMeanwhile(t *testing.T) {
	t.Parallel()

	f := newIdentifyScanFixture(t)
	book, file := f.retrieve(t)
	e := newIdentifyServer(t, f.tc, func(deps *plugins.EnrichDeps) {
		deps.GenreFinder = cleanupAfterGenre{genres.NewService(f.tc.db)}
	})
	postIdentifyApply(t, e, plugins.PluginApplyPayload{
		BookID:      book.ID,
		FileID:      &file.ID,
		Fields:      map[string]any{"genres": []any{"Brand New Genre"}},
		PluginScope: "test",
		PluginID:    "auto-enricher",
	})

	book, _ = f.retrieve(t)
	require.Len(t, book.BookGenres, 1)
	require.NotNil(t, book.BookGenres[0].Genre)
	assert.Equal(t, "Brand New Genre", book.BookGenres[0].Genre.Name)
}
