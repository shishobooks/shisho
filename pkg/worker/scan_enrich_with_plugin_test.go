package worker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/joblogs"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/plugins"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// enrichParserMainJS titles each File after its file name and credits it to
// an author from the file, so a plugin's author can be seen replacing it.
const enrichParserMainJS = `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        var name = ctx.filePath.split("/").pop().replace(".newmeta", "");
        return { title: name, authors: [{name: "File Author", role: ""}] };
      }
    }
  };
})();`

// enrichEnricherManifest declares an enricher of newmeta Files with id.
func enrichEnricherManifest(id string) string {
	return `{
  "manifestVersion": 1,
  "id": "` + id + `",
  "name": "Plugin ` + id + `",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "fileTypes": ["newmeta"],
      "fields": ["title", "authors", "description", "publisher"]
    }
  }
}`
}

// enrichAlphaMainJS logs each search and gives a description only.
const enrichAlphaMainJS = `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(ctx) {
        shisho.log.info("searched for " + ctx.query);
        return { results: [{ description: "Alpha description", confidence: 0.9 }] };
      }
    }
  };
})();`

// enrichBetaMainJS logs each search and gives every field it declares.
const enrichBetaMainJS = `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(ctx) {
        shisho.log.info("searched for " + ctx.query);
        return { results: [{
          title: "Beta Title",
          authors: [{name: "Beta Author", role: ""}],
          description: "Beta description",
          publisher: "Beta Press",
          confidence: 0.9
        }] };
      }
    }
  };
})();`

// enrichEnv is a library of newmeta Files imported with the alpha enricher,
// and the beta enricher installed after it, last in the order.
type enrichEnv struct {
	tc          *testContext
	pluginDir   string
	libraryPath string
	libraryID   int
}

func newEnrichEnv(t *testing.T) *enrichEnv {
	t.Helper()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)
	installTestPlugin(t, tc, pluginDir, "newmeta-parser", newMetadataParserManifest, enrichParserMainJS)
	installTestPlugin(t, tc, pluginDir, "enrich-alpha", enrichEnricherManifest("enrich-alpha"), enrichAlphaMainJS)
	require.NoError(t, plugins.NewService(tc.db).AppendToOrder(tc.ctx, models.PluginHookMetadataEnricher, "test", "enrich-alpha"))
	require.NoError(t, tc.worker.pluginManager.LoadAll(tc.ctx))

	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})
	env := &enrichEnv{tc: tc, pluginDir: pluginDir, libraryPath: libraryPath, libraryID: tc.listLibraryIDs()[0]}
	env.addFile(t, "First")
	require.NoError(t, tc.runScan())
	require.Len(t, tc.listBooks(), 1)

	installTestPlugin(t, tc, pluginDir, "enrich-beta", enrichEnricherManifest("enrich-beta"), enrichBetaMainJS)
	require.NoError(t, plugins.NewService(tc.db).AppendToOrder(tc.ctx, models.PluginHookMetadataEnricher, "test", "enrich-beta"))
	require.NoError(t, tc.worker.pluginManager.LoadAll(tc.ctx))
	return env
}

// addFile writes a newmeta File titled name in a folder of its own.
func (e *enrichEnv) addFile(t *testing.T, name string) {
	t.Helper()
	dir := filepath.Join(e.libraryPath, name)
	require.NoError(t, os.MkdirAll(dir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, name+".newmeta"), []byte(name), 0644))
}

// scan runs a scan job of the library with data and returns its log.
func (e *enrichEnv) scan(t *testing.T, data *models.JobScanData) []*models.JobLog {
	t.Helper()
	tc := e.tc
	job := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusInProgress, LibraryID: &e.libraryID, DataParsed: data}
	require.NoError(t, tc.jobService.CreateJob(tc.ctx, job))
	jobLog := tc.jobLogService.NewJobLogger(tc.ctx, job.ID, logger.FromContext(tc.ctx))
	require.NoError(t, tc.worker.ProcessScanJob(tc.ctx, job, jobLog))
	logs, err := tc.jobLogService.ListJobLogs(tc.ctx, joblogs.ListJobLogsOptions{JobID: job.ID})
	require.NoError(t, err)
	return logs
}

// bookTitled returns the Book with title.
func (e *enrichEnv) bookTitled(t *testing.T, title string) *models.Book {
	t.Helper()
	for _, b := range e.tc.listBooks() {
		if b.Title == title {
			return b
		}
	}
	t.Fatalf("no book titled %q", title)
	return nil
}

func enrichWithBeta() *models.JobScanData {
	return &models.JobScanData{ScanForNewMetadata: true, PluginScope: "test", PluginID: "enrich-beta"}
}

// Enriching with the plugin just installed runs only that plugin on the
// Files already in the library, and keeps what the scan rules keep: the
// manual title and the other plugin's description stay, the File's author
// is replaced, and the blank publisher is filled.
func TestScanForNewMetadataWithPlugin_RunsOnlyThatPluginOnKnownFiles(t *testing.T) {
	t.Parallel()
	env := newEnrichEnv(t)
	tc := env.tc

	book := env.bookTitled(t, "First")
	require.NotNil(t, book.Description)
	require.Equal(t, "Alpha description", *book.Description)
	book.Title = "Manual Title"
	book.TitleSource = models.DataSourceManual
	require.NoError(t, tc.bookService.UpdateBook(tc.ctx, book, books.UpdateBookOptions{Columns: []string{"title", "title_source"}}))

	logs := env.scan(t, enrichWithBeta())

	assert.NotEmpty(t, logsWith(logs, models.LogLevelInfo, "enrich-beta", "only this plugin runs on the books you already have", `"plugin_name":"Plugin enrich-beta"`),
		"the job log must say at the start that the scan is limited to the plugin")
	assert.Len(t, logsWith(logs, models.LogLevelInfo, "enrich-beta", "searched for Manual Title"), 1)
	assert.Empty(t, logsWith(logs, "", "enrich-alpha", "searched for"), "the other plugin must not run on a known File")

	enriched := env.bookTitled(t, "Manual Title")
	assert.Equal(t, models.DataSourceManual, enriched.TitleSource)
	require.NotNil(t, enriched.Description)
	assert.Equal(t, "Alpha description", *enriched.Description, "another plugin's value must stay")
	require.Len(t, enriched.Authors, 1)
	assert.Equal(t, "Beta Author", enriched.Authors[0].Person.Name, "a value from the file must be replaced")
	files := tc.listFiles()
	require.Len(t, files, 1)
	file, err := tc.bookService.RetrieveFileWithRelations(tc.ctx, files[0].ID)
	require.NoError(t, err)
	require.NotNil(t, file.Publisher)
	assert.Equal(t, "Beta Press", file.Publisher.Name, "a blank must be filled")
}

// A File the scan finds for the first time is searched with every automatic
// plugin, as any new File is.
func TestScanForNewMetadataWithPlugin_RunsEveryPluginOnNewFiles(t *testing.T) {
	t.Parallel()
	env := newEnrichEnv(t)
	env.addFile(t, "Second")

	logs := env.scan(t, enrichWithBeta())

	assert.Len(t, logsWith(logs, models.LogLevelInfo, "enrich-alpha", "searched for Second"), 1)
	assert.Empty(t, logsWith(logs, models.LogLevelInfo, "enrich-alpha", "searched for First"))
	assert.Len(t, logsWith(logs, models.LogLevelInfo, "enrich-beta", "searched for Second"), 1)
	assert.Len(t, logsWith(logs, models.LogLevelInfo, "enrich-beta", "searched for First"), 1)
}

// A plugin removed before the job runs leaves the known Files alone: the
// scan finishes and warns, and doesn't fall back to the other plugins. It
// stays left out when it's turned back on while the job runs.
func TestScanForNewMetadataWithPlugin_PluginGoneRunsNoPlugin(t *testing.T) {
	t.Parallel()
	env := newEnrichEnv(t)
	env.tc.worker.pluginManager.UnloadPlugin("test", "enrich-beta")
	env.tc.worker.beforeScanFile = func(string) {
		require.NoError(t, env.tc.worker.pluginManager.LoadPlugin(env.tc.ctx, "test", "enrich-beta"))
	}

	logs := env.scan(t, enrichWithBeta())

	assert.NotEmpty(t, logsWith(logs, models.LogLevelWarn, "enrich-beta", "isn't installed and enabled"))
	assert.Empty(t, logsWith(logs, "", "enrich-alpha", "searched for"))
	assert.Empty(t, logsWith(logs, "", "enrich-beta", "searched for"))
	book := env.bookTitled(t, "First")
	require.Len(t, book.Authors, 1)
	assert.Equal(t, "File Author", book.Authors[0].Person.Name)
}

// A library where the plugin runs only when identifying gets nothing from it.
func TestScanForNewMetadataWithPlugin_ManualInLibrarySkipsIt(t *testing.T) {
	t.Parallel()
	env := newEnrichEnv(t)
	require.NoError(t, plugins.NewService(env.tc.db).SetLibraryOrder(env.tc.ctx, env.libraryID, models.PluginHookMetadataEnricher, []models.LibraryPluginHookConfig{
		{Scope: "test", PluginID: "enrich-alpha", Mode: models.PluginModeEnabled},
		{Scope: "test", PluginID: "enrich-beta", Mode: models.PluginModeManualOnly},
	}))

	logs := env.scan(t, enrichWithBeta())

	assert.Empty(t, logsWith(logs, "", "enrich-beta", "searched for"))
	assert.Empty(t, logsWith(logs, "", "enrich-alpha", "searched for"))
}

// Without a plugin named, Scan for new metadata runs every automatic plugin.
func TestScanForNewMetadataWithoutPlugin_RunsEveryPlugin(t *testing.T) {
	t.Parallel()
	env := newEnrichEnv(t)

	logs := env.scan(t, &models.JobScanData{ScanForNewMetadata: true})

	assert.Len(t, logsWith(logs, models.LogLevelInfo, "enrich-alpha", "searched for First"), 1)
	assert.Len(t, logsWith(logs, models.LogLevelInfo, "enrich-beta", "searched for First"), 1)
	assert.Empty(t, logsWith(logs, "", "", "only this plugin runs on"))
}

// A File already in the library whose Book went missing is imported again
// as a new Book, and is still searched with the named plugin alone.
func TestScanForNewMetadataWithPlugin_LimitsAFileImportedAgain(t *testing.T) {
	t.Parallel()
	env := newEnrichEnv(t)
	env.tc.orphanBook(env.bookTitled(t, "First").ID)

	logs := env.scan(t, enrichWithBeta())

	assert.NotEmpty(t, logsWith(logs, "", "", "importing file of a missing book as a new book"))
	assert.Empty(t, logsWith(logs, "", "enrich-alpha", "searched for"))
	assert.Len(t, logsWith(logs, models.LogLevelInfo, "enrich-beta", "searched for First"), 1)
}
