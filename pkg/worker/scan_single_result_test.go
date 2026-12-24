package worker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/joblogs"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/plugins"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A Scan fills a File from one plugin's result: the one Identify would list
// first among the automatic plugins, as long as it passes its plugin's
// confidence threshold. These tests run real scans with two enrichers,
// onewin-alpha first in the order and onewin-beta second.

const oneWinParserManifest = `{
  "manifestVersion": 1,
  "id": "onewin-parser",
  "name": "OneWin Parser",
  "version": "1.0.0",
  "capabilities": {"fileParser": {"description": "Parses onewin files", "types": ["onewin"]}}
}`

// oneWinParserJS stands in for a file's own metadata: a title from the file
// name, an author, a description, and an ISBN.
const oneWinParserJS = `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        var name = ctx.filePath.split("/").pop().replace(".onewin", "");
        return {
          title: name,
          authors: [{name: "File Author", role: ""}],
          description: "File description",
          identifiers: [{type: "isbn_13", value: "9780316769488"}]
        };
      }
    }
  };
})();`

func oneWinEnricherManifest(id string) string {
	return `{
  "manifestVersion": 1,
  "id": "` + id + `",
  "name": "Plugin ` + id + `",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "fileTypes": ["onewin"],
      "fields": ["title", "authors", "description", "publisher", "identifiers"]
    }
  }
}`
}

// oneWinEnricherJS logs each search and returns results, a JS array literal,
// or throws when results is empty.
func oneWinEnricherJS(results string) string {
	body := `throw new Error("service down");`
	if results != "" {
		body = `return { results: ` + results + ` };`
	}
	return `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(ctx) {
        shisho.log.info("searched for " + ctx.query);
        ` + body + `
      }
    }
  };
})();`
}

const (
	oneWinAlpha       = "onewin-alpha"
	oneWinBeta        = "onewin-beta"
	oneWinAlphaSource = "plugin:test/onewin-alpha"
	oneWinBetaSource  = "plugin:test/onewin-beta"
)

type oneWinEnv struct {
	tc          *testContext
	libraryPath string
	libraryID   int
}

// newOneWinEnv installs the parser and both enrichers, alpha first in the
// order, and makes an empty library.
func newOneWinEnv(t *testing.T, alphaResults, betaResults string) *oneWinEnv {
	t.Helper()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)
	installTestPlugin(t, tc, pluginDir, "onewin-parser", oneWinParserManifest, oneWinParserJS)
	installTestPlugin(t, tc, pluginDir, oneWinAlpha, oneWinEnricherManifest(oneWinAlpha), oneWinEnricherJS(alphaResults))
	installTestPlugin(t, tc, pluginDir, oneWinBeta, oneWinEnricherManifest(oneWinBeta), oneWinEnricherJS(betaResults))
	svc := plugins.NewService(tc.db)
	require.NoError(t, svc.AppendToOrder(tc.ctx, models.PluginHookMetadataEnricher, "test", oneWinAlpha))
	require.NoError(t, svc.AppendToOrder(tc.ctx, models.PluginHookMetadataEnricher, "test", oneWinBeta))
	require.NoError(t, tc.worker.pluginManager.LoadAll(tc.ctx))

	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})
	return &oneWinEnv{tc: tc, libraryPath: libraryPath, libraryID: tc.listLibraryIDs()[0]}
}

// addBook writes the File Book.onewin, whose own title is "Book".
func (e *oneWinEnv) addBook(t *testing.T) {
	t.Helper()
	dir := filepath.Join(e.libraryPath, "Book")
	require.NoError(t, os.MkdirAll(dir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Book.onewin"), []byte("Book"), 0644))
}

// scan runs a scan job of the library with data and returns its log.
func (e *oneWinEnv) scan(t *testing.T, data *models.JobScanData) []*models.JobLog {
	t.Helper()
	return e.logged(t, data, func(job *models.Job, jobLog *joblogs.JobLogger) error {
		return e.tc.worker.ProcessScanJob(e.tc.ctx, job, jobLog)
	})
}

// refreshFile refreshes one File, as a book's Refresh all metadata does, and
// returns the job log.
func (e *oneWinEnv) refreshFile(t *testing.T, fileID int) []*models.JobLog {
	t.Helper()
	return e.logged(t, &models.JobScanData{}, func(_ *models.Job, jobLog *joblogs.JobLogger) error {
		_, err := e.tc.worker.scanInternal(e.tc.ctx, ScanOptions{FileID: fileID, ForceRefresh: true, JobLog: jobLog}, nil)
		return err
	})
}

// logged runs fn as a scan job and returns what it logged.
func (e *oneWinEnv) logged(t *testing.T, data *models.JobScanData, fn func(*models.Job, *joblogs.JobLogger) error) []*models.JobLog {
	t.Helper()
	tc := e.tc
	job := &models.Job{Type: models.JobTypeScan, Status: models.JobStatusInProgress, LibraryID: &e.libraryID, DataParsed: data}
	require.NoError(t, tc.jobService.CreateJob(tc.ctx, job))
	jobLog := tc.jobLogService.NewJobLogger(tc.ctx, job.ID, logger.FromContext(tc.ctx))
	require.NoError(t, fn(job, jobLog))
	logs, err := tc.jobLogService.ListJobLogs(tc.ctx, joblogs.ListJobLogsOptions{JobID: job.ID})
	require.NoError(t, err)
	return logs
}

// only returns the library's one Book and its one File with relations.
func (e *oneWinEnv) only(t *testing.T) (*models.Book, *models.File) {
	t.Helper()
	bookList := e.tc.listBooks()
	require.Len(t, bookList, 1)
	files := e.tc.listFiles()
	require.Len(t, files, 1)
	file, err := e.tc.bookService.RetrieveFileWithRelations(e.tc.ctx, files[0].ID)
	require.NoError(t, err)
	return bookList[0], file
}

func (e *oneWinEnv) setThreshold(t *testing.T, pluginID string, threshold float64) {
	t.Helper()
	svc := plugins.NewService(e.tc.db)
	plugin, err := svc.RetrievePlugin(e.tc.ctx, "test", pluginID)
	require.NoError(t, err)
	plugin.ConfidenceThreshold = &threshold
	require.NoError(t, svc.UpdatePluginColumns(e.tc.ctx, plugin, "confidence_threshold"))
}

const (
	oneWinAlphaResult = `[{
  title: "Alpha Title",
  description: "Alpha description",
  publisher: "Alpha Press",
  identifiers: [{type: "goodreads", value: "111"}],
  confidence: CONF
}]`
	oneWinBetaResult = `[{
  description: "Beta description",
  identifiers: [{type: "asin", value: "B000BETA00"}],
  confidence: CONF
}]`
)

func withConfidence(result, confidence string) string {
	return strings.ReplaceAll(result, "CONF", confidence)
}

// A plugin lower in the order wins with a higher score, and nothing from the
// other plugin appears. The file fills what the winner lacks, its
// identifiers of other types are kept, and the job log names the winner.
func TestScanSingleResult_HigherScoreWinsWhateverTheOrder(t *testing.T) {
	t.Parallel()
	env := newOneWinEnv(t, withConfidence(oneWinAlphaResult, "0.9"), withConfidence(oneWinBetaResult, "0.95"))
	env.addBook(t)

	logs := env.scan(t, nil)

	book, file := env.only(t)
	require.NotNil(t, book.Description)
	assert.Equal(t, "Beta description", *book.Description)
	require.NotNil(t, book.DescriptionSource)
	assert.Equal(t, oneWinBetaSource, *book.DescriptionSource)
	assert.Equal(t, "Book", book.Title, "the winner has no title, so the file's stays")
	require.Len(t, book.Authors, 1)
	assert.Equal(t, "File Author", book.Authors[0].Person.Name)
	assert.Nil(t, file.Publisher, "the losing plugin's publisher must not be used")
	assert.Equal(t, map[string]string{
		"asin|B000BETA00":       oneWinBetaSource,
		"isbn_13|9780316769488": models.PluginDataSource("test", "onewin-parser"),
	}, identifierSources(file))

	assert.Len(t, logsWith(logs, models.LogLevelInfo, oneWinBeta, "using the best enricher result; it fills empty fields", `"confidence":"95%"`, `"book":"Book"`), 1)
	assert.Empty(t, logsWith(logs, "", oneWinAlpha, "using the best enricher result; it fills empty fields"))
}

// A tie goes to the plugin order.
func TestScanSingleResult_TieGoesToPluginOrder(t *testing.T) {
	t.Parallel()
	env := newOneWinEnv(t, withConfidence(oneWinAlphaResult, "0.9"), withConfidence(oneWinBetaResult, "0.9"))
	env.addBook(t)

	require.NoError(t, env.tc.runScan())

	book, file := env.only(t)
	assert.Equal(t, "Alpha Title", book.Title)
	require.NotNil(t, book.DescriptionSource)
	assert.Equal(t, oneWinAlphaSource, *book.DescriptionSource)
	require.NotNil(t, file.Publisher)
	assert.Equal(t, "Alpha Press", file.Publisher.Name)
	assert.NotContains(t, identifierSources(file), "asin|B000BETA00")
}

// A library's own order decides a tie there.
func TestScanSingleResult_TieGoesToLibraryOrder(t *testing.T) {
	t.Parallel()
	env := newOneWinEnv(t, withConfidence(oneWinAlphaResult, "0.9"), withConfidence(oneWinBetaResult, "0.9"))
	require.NoError(t, plugins.NewService(env.tc.db).SetLibraryOrder(env.tc.ctx, env.libraryID, models.PluginHookMetadataEnricher, []models.LibraryPluginHookConfig{
		{Scope: "test", PluginID: oneWinBeta, Mode: models.PluginModeEnabled},
		{Scope: "test", PluginID: oneWinAlpha, Mode: models.PluginModeEnabled},
	}))
	env.addBook(t)

	require.NoError(t, env.tc.runScan())

	book, file := env.only(t)
	assert.Equal(t, "Book", book.Title)
	require.NotNil(t, book.DescriptionSource)
	assert.Equal(t, oneWinBetaSource, *book.DescriptionSource)
	assert.Nil(t, file.Publisher)
}

// The top score below its plugin's threshold loses to the next that passes.
func TestScanSingleResult_ThresholdDropsTopScore(t *testing.T) {
	t.Parallel()
	env := newOneWinEnv(t, withConfidence(oneWinAlphaResult, "0.9"), withConfidence(oneWinBetaResult, "0.95"))
	env.setThreshold(t, oneWinBeta, 0.99)
	env.addBook(t)

	logs := env.scan(t, nil)

	book, _ := env.only(t)
	assert.Equal(t, "Alpha Title", book.Title)
	require.NotNil(t, book.DescriptionSource)
	assert.Equal(t, oneWinAlphaSource, *book.DescriptionSource)
	assert.Len(t, logsWith(logs, "", oneWinBeta, "below confidence threshold"), 1)
	assert.Len(t, logsWith(logs, models.LogLevelInfo, oneWinAlpha, "using the best enricher result; it fills empty fields", `"confidence":"90%"`), 1)
}

// An unscored result loses to a scored one that passes, even from a plugin
// lower in the order.
func TestScanSingleResult_UnscoredLosesToPassingScore(t *testing.T) {
	t.Parallel()
	env := newOneWinEnv(t, withConfidence(oneWinAlphaResult, "undefined"), withConfidence(oneWinBetaResult, "0.9"))
	env.addBook(t)

	require.NoError(t, env.tc.runScan())

	book, _ := env.only(t)
	require.NotNil(t, book.DescriptionSource)
	assert.Equal(t, oneWinBetaSource, *book.DescriptionSource)
}

// An unscored result wins when no scored one passes.
func TestScanSingleResult_UnscoredWinsWhenNoScorePasses(t *testing.T) {
	t.Parallel()
	env := newOneWinEnv(t, withConfidence(oneWinAlphaResult, "undefined"), withConfidence(oneWinBetaResult, "0.5"))
	env.setThreshold(t, oneWinBeta, 0.85)
	env.addBook(t)

	logs := env.scan(t, nil)

	book, _ := env.only(t)
	assert.Equal(t, "Alpha Title", book.Title)
	assert.Len(t, logsWith(logs, models.LogLevelInfo, oneWinAlpha, "using the best enricher result; it fills empty fields", `"confidence":"unscored"`), 1)
}

// When results came back but none passed, the File keeps its own metadata
// and the job log says so.
func TestScanSingleResult_NonePassed(t *testing.T) {
	t.Parallel()
	env := newOneWinEnv(t, withConfidence(oneWinAlphaResult, "0.5"), withConfidence(oneWinBetaResult, "0.6"))
	env.setThreshold(t, oneWinAlpha, 0.85)
	env.setThreshold(t, oneWinBeta, 0.85)
	env.addBook(t)

	logs := env.scan(t, nil)

	book, file := env.only(t)
	assert.Equal(t, "Book", book.Title)
	require.NotNil(t, book.Description)
	assert.Equal(t, "File description", *book.Description)
	assert.Nil(t, file.Publisher)
	assert.Len(t, logsWith(logs, models.LogLevelWarn, "", "no enricher result passed its confidence threshold", `"book":"Book"`), 1)
	assert.Empty(t, logsWith(logs, "", "", "using the best enricher result; it fills empty fields"))
}

// A plugin that fails is logged, and the others still count.
func TestScanSingleResult_FailingPluginIsSkipped(t *testing.T) {
	t.Parallel()
	env := newOneWinEnv(t, "", withConfidence(oneWinBetaResult, "0.9"))
	env.addBook(t)

	logs := env.scan(t, nil)

	book, _ := env.only(t)
	require.NotNil(t, book.DescriptionSource)
	assert.Equal(t, oneWinBetaSource, *book.DescriptionSource)
	assert.Len(t, logsWith(logs, models.LogLevelWarn, oneWinAlpha, "enricher search failed"), 1)
}

// Values two plugins set through Identify survive Scan for new metadata,
// since a Scan never replaces a plugin's value (ADR 0027). Refresh all
// metadata fills the File from one result again.
func TestScanSingleResult_IdentifyMixSurvivesScanUntilRefresh(t *testing.T) {
	t.Parallel()
	const alpha = `[{title: "Alpha Title", description: "Alpha description", publisher: "Alpha Press", confidence: 0.9}]`
	const beta = `[{title: "Beta Title", description: "Beta description", publisher: "Beta Press", confidence: 0.95}]`
	env := newOneWinEnv(t, alpha, beta)
	env.addBook(t)
	require.NoError(t, env.tc.runScan())
	book, file := env.only(t)
	require.Equal(t, "Beta Title", book.Title)

	// A second round of Identify takes Alpha's description.
	postIdentifyApply(t, newIdentifyServer(t, env.tc), plugins.PluginApplyPayload{
		BookID:      book.ID,
		FileID:      &file.ID,
		Fields:      map[string]any{"description": "Alpha description"},
		Sources:     map[string]string{"description": plugins.SourceIntentPlugin},
		PluginScope: "test",
		PluginID:    oneWinAlpha,
	})

	env.scan(t, &models.JobScanData{ScanForNewMetadata: true})

	book, file = env.only(t)
	require.NotNil(t, book.Description)
	assert.Equal(t, "Alpha description", *book.Description)
	require.NotNil(t, book.DescriptionSource)
	assert.Equal(t, oneWinAlphaSource, *book.DescriptionSource)
	require.NotNil(t, file.Publisher)
	assert.Equal(t, "Beta Press", file.Publisher.Name)

	_, err := env.tc.worker.scanInternal(env.tc.ctx, ScanOptions{FileID: file.ID, ForceRefresh: true}, nil)
	require.NoError(t, err)

	book, file = env.only(t)
	require.NotNil(t, book.Description)
	assert.Equal(t, "Beta description", *book.Description)
	require.NotNil(t, book.DescriptionSource)
	assert.Equal(t, oneWinBetaSource, *book.DescriptionSource)
	assert.Equal(t, "Beta Title", book.Title)
	require.NotNil(t, file.Publisher)
	assert.Equal(t, "Beta Press", file.Publisher.Name)
}

// A scan limited to one plugin uses that plugin's best result if it
// passes, even when another plugin would score higher.
func TestScanSingleResult_LimitedToOnePlugin(t *testing.T) {
	t.Parallel()
	env := newOneWinEnv(t, withConfidence(oneWinAlphaResult, "0.9"), withConfidence(oneWinBetaResult, "0.95"))
	env.addBook(t)
	require.NoError(t, env.tc.runScan())
	book, _ := env.only(t)
	require.Equal(t, "Book", book.Title, "beta won and has no title")

	env.scan(t, &models.JobScanData{ScanForNewMetadata: true, PluginScope: "test", PluginID: oneWinAlpha})

	book, file := env.only(t)
	assert.Equal(t, "Alpha Title", book.Title, "the file's title is replaced by the named plugin's")
	require.NotNil(t, book.DescriptionSource)
	assert.Equal(t, oneWinBetaSource, *book.DescriptionSource, "the other plugin's value stays")
	require.NotNil(t, file.Publisher)
	assert.Equal(t, "Alpha Press", file.Publisher.Name)
}

// A Scan and Identify agree: the result Identify lists first comes from the
// plugin that filled the File, with the values the Scan stored.
func TestScanSingleResult_IdentifyListsTheWinnerFirst(t *testing.T) {
	t.Parallel()
	env := newOneWinEnv(t, withConfidence(oneWinAlphaResult, "0.9"), withConfidence(oneWinBetaResult, "0.95"))
	env.addBook(t)
	require.NoError(t, env.tc.runScan())
	book, file := env.only(t)

	resp := postIdentifySearch(t, newIdentifyServer(t, env.tc), plugins.PluginSearchPayload{
		BookID: book.ID,
		FileID: &file.ID,
		Query:  book.Title,
	})

	require.Len(t, resp.Results, 2)
	top := resp.Results[0]
	assert.Equal(t, oneWinBeta, top.PluginID)
	require.NotNil(t, book.DescriptionSource)
	assert.Equal(t, models.PluginDataSource(top.PluginScope, top.PluginID), *book.DescriptionSource)
	require.NotNil(t, book.Description)
	assert.Equal(t, top.Description, *book.Description)
}

// The job log says what the scan may change with the winner: Scan for new
// metadata keeps what a plugin or a person set, and a refresh replaces it.
func TestScanSingleResult_LogSaysWhatTheScanMayChange(t *testing.T) {
	t.Parallel()
	env := newOneWinEnv(t, withConfidence(oneWinAlphaResult, "0.9"), withConfidence(oneWinBetaResult, "0.95"))
	env.addBook(t)
	require.NoError(t, env.tc.runScan())
	_, file := env.only(t)

	logs := env.scan(t, &models.JobScanData{ScanForNewMetadata: true})
	assert.Len(t, logsWith(logs, models.LogLevelInfo, oneWinBeta, "but not ones a plugin or a person set"), 1)

	logs = env.refreshFile(t, file.ID)
	assert.Len(t, logsWith(logs, models.LogLevelInfo, oneWinBeta, "refreshing lets it replace values a plugin or a person set"), 1)
}

// Identify's search gives each result the confidence threshold scans apply
// to its plugin, so the review can say why a Scan skipped a result listed
// first. A plugin scans don't run in the library has none.
func TestScanSingleResult_IdentifyGivesEachResultItsScanThreshold(t *testing.T) {
	t.Parallel()
	env := newOneWinEnv(t, withConfidence(oneWinAlphaResult, "0.9"), withConfidence(oneWinBetaResult, "0.95"))
	env.setThreshold(t, oneWinBeta, 0.99)
	// Not the built-in 0.85, so the test shows Identify reads the same server
	// setting scans do.
	env.tc.worker.config.EnrichmentConfidenceThreshold = 0.7
	env.addBook(t)
	require.NoError(t, env.tc.runScan())
	book, file := env.only(t)
	server := newIdentifyServer(t, env.tc)
	search := func() map[string]*float64 {
		resp := postIdentifySearch(t, server, plugins.PluginSearchPayload{BookID: book.ID, FileID: &file.ID, Query: book.Title})
		out := map[string]*float64{}
		for _, r := range resp.Results {
			out[r.PluginID] = r.ConfidenceThreshold
		}
		return out
	}

	thresholds := search()
	require.NotNil(t, thresholds[oneWinBeta])
	assert.InDelta(t, 0.99, *thresholds[oneWinBeta], 0.001)
	require.NotNil(t, thresholds[oneWinAlpha])
	assert.InDelta(t, 0.7, *thresholds[oneWinAlpha], 0.001, "the server default applies")

	require.NoError(t, plugins.NewService(env.tc.db).SetLibraryOrder(env.tc.ctx, env.libraryID, models.PluginHookMetadataEnricher, []models.LibraryPluginHookConfig{
		{Scope: "test", PluginID: oneWinAlpha, Mode: models.PluginModeManualOnly},
		{Scope: "test", PluginID: oneWinBeta, Mode: models.PluginModeEnabled},
	}))
	thresholds = search()
	assert.Contains(t, thresholds, oneWinAlpha)
	assert.Nil(t, thresholds[oneWinAlpha], "scans don't run a manual-only plugin")
}
