package worker

import (
	"context"
	"testing"

	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/aliases"
	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/chapters"
	"github.com/shishobooks/shisho/pkg/config"
	"github.com/shishobooks/shisho/pkg/fingerprints"
	"github.com/shishobooks/shisho/pkg/genres"
	"github.com/shishobooks/shisho/pkg/joblogs"
	"github.com/shishobooks/shisho/pkg/jobs"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/people"
	"github.com/shishobooks/shisho/pkg/publishers"
	"github.com/shishobooks/shisho/pkg/search"
	"github.com/shishobooks/shisho/pkg/series"
	"github.com/shishobooks/shisho/pkg/tags"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/uptrace/bun"
)

// testContext holds all the dependencies needed for testing the worker.
type testContext struct {
	t                  *testing.T
	ctx                context.Context
	db                 *bun.DB
	worker             *Worker
	bookService        *books.Service
	chapterService     *chapters.Service
	libraryService     *libraries.Service
	jobService         *jobs.Service
	jobLogService      *joblogs.Service
	personService      *people.Service
	seriesService      *series.Service
	fingerprintService *fingerprints.Service
	searchService      *search.Service // may be nil if not initialized
}

// newTestContext creates a new test context with an in-memory SQLite database
// and all necessary services initialized.
func newTestContext(t *testing.T) *testContext {
	t.Helper()
	return newTestContextOn(t, testdb.NewShared(t))
}

// newTestContextWithOneConnection is newTestContext on a database of one
// connection, as the server runs, so a query waits while a transaction
// holds it.
func newTestContextWithOneConnection(t *testing.T) *testContext {
	t.Helper()
	return newTestContextOn(t, testdb.New(t))
}

// newTestContextOn creates a test context on db.
func newTestContextOn(t *testing.T, db *bun.DB) *testContext {
	t.Helper()

	// Create services
	appSettingsService := appsettings.NewService(db)
	bookService := books.NewService(db, appSettingsService)
	chapterService := chapters.NewService(db)
	libraryService := libraries.NewService(db)
	jobService := jobs.NewService(db)
	jobLogService := joblogs.NewService(db)
	personService := people.NewService(db)
	seriesService := series.NewService(db)
	genreService := genres.NewService(db)
	tagService := tags.NewService(db)
	searchService := search.NewService(db)
	publisherService := publishers.NewService(db)
	fingerprintService := fingerprints.NewService(db)

	// Create worker
	cfg := &config.Config{
		WorkerProcesses:           1,
		SupplementExcludePatterns: []string{".*", ".DS_Store", "Thumbs.db", "desktop.ini"},
		PDFSupplementFilenames: []string{
			"supplement", "supplemental", "bonus", "bonus material", "bonus content",
			"companion", "notes", "liner notes", "errata", "booklet", "digital booklet",
			"appendix", "map", "maps", "insert", "guide", "reference",
			"cheat sheet", "cheatsheet", "cribsheet", "pamphlet", "extras",
		},
	}
	w := &Worker{
		config:             cfg,
		log:                logger.New(),
		db:                 db,
		aliasService:       aliases.NewService(db),
		bookService:        bookService,
		chapterService:     chapterService,
		libraryService:     libraryService,
		jobService:         jobService,
		jobLogService:      jobLogService,
		personService:      personService,
		seriesService:      seriesService,
		genreService:       genreService,
		tagService:         tagService,
		searchService:      searchService,
		publisherService:   publisherService,
		fingerprintService: fingerprintService,
		appSettingsService: appSettingsService,
	}

	// Create context with logger
	ctx := logger.New().WithContext(context.Background())

	tc := &testContext{
		t:                  t,
		ctx:                ctx,
		db:                 db,
		worker:             w,
		bookService:        bookService,
		chapterService:     chapterService,
		libraryService:     libraryService,
		jobService:         jobService,
		jobLogService:      jobLogService,
		personService:      personService,
		seriesService:      seriesService,
		searchService:      searchService,
		fingerprintService: fingerprintService,
	}

	return tc
}

// initWorkerRuntime initializes the channels and cancellable context that
// Worker.Start/Shutdown need. Tests that build a Worker directly (via struct
// literal in newTestContext, not via New()) must call this before Start()
// otherwise processJobs and the schedulers will panic on nil channels or nil
// ctx. Kept separate from newTestContext because most tests call service
// methods directly and never exercise Start/Shutdown.
func (tc *testContext) initWorkerRuntime() {
	tc.t.Helper()
	tc.worker.shutdown = make(chan struct{})
	tc.worker.doneFetching = make(chan struct{})
	tc.worker.doneProcessing = make(chan struct{}, tc.worker.config.WorkerProcesses)
	tc.worker.doneScheduling = make(chan struct{})
	tc.worker.doneUpdateCheck = make(chan struct{})
	tc.worker.queue = make(chan *models.Job, tc.worker.config.WorkerProcesses)
	tc.worker.ctx, tc.worker.cancel = context.WithCancel(context.Background())
}

// createLibrary creates a test library with the given paths.
func (tc *testContext) createLibrary(paths []string) {
	tc.t.Helper()

	libraryPaths := make([]*models.LibraryPath, len(paths))
	for i, p := range paths {
		libraryPaths[i] = &models.LibraryPath{
			Filepath: p,
		}
	}

	library := &models.Library{
		Name:             "Test Library",
		CoverAspectRatio: "book",
		LibraryPaths:     libraryPaths,
	}

	err := tc.libraryService.CreateLibrary(tc.ctx, library)
	if err != nil {
		tc.t.Fatalf("failed to create library: %v", err)
	}
}

// createLibraryWithOptions creates a test library with custom options.
func (tc *testContext) createLibraryWithOptions(paths []string, organizeFileStructure bool) {
	tc.t.Helper()

	libraryPaths := make([]*models.LibraryPath, len(paths))
	for i, p := range paths {
		libraryPaths[i] = &models.LibraryPath{
			Filepath: p,
		}
	}

	library := &models.Library{
		Name:                  "Test Library",
		OrganizeFileStructure: organizeFileStructure,
		CoverAspectRatio:      "book",
		LibraryPaths:          libraryPaths,
	}

	err := tc.libraryService.CreateLibrary(tc.ctx, library)
	if err != nil {
		tc.t.Fatalf("failed to create library: %v", err)
	}
}

// listBooks returns all books in the database.
func (tc *testContext) listBooks() []*models.Book {
	tc.t.Helper()

	allBooks, err := tc.bookService.ListBooks(tc.ctx, books.ListBooksOptions{})
	if err != nil {
		tc.t.Fatalf("failed to list books: %v", err)
	}
	return allBooks
}

// listFiles returns all files in the database.
func (tc *testContext) listFiles() []*models.File {
	tc.t.Helper()

	files, err := tc.bookService.ListFiles(tc.ctx, books.ListFilesOptions{})
	if err != nil {
		tc.t.Fatalf("failed to list files: %v", err)
	}
	return files
}

// runScan executes the scan job for all libraries.
func (tc *testContext) runScan() error {
	log := logger.FromContext(tc.ctx)
	jobLog := tc.jobLogService.NewJobLogger(tc.ctx, 0, log)
	return tc.worker.ProcessScanJob(tc.ctx, nil, jobLog)
}

// runScanJob runs ProcessScanJob for job, as the worker does once it has
// claimed it.
func (tc *testContext) runScanJob(job *models.Job) error {
	log := logger.FromContext(tc.ctx)
	jobLog := tc.jobLogService.NewJobLogger(tc.ctx, job.ID, log)
	return tc.worker.ProcessScanJob(tc.ctx, job, jobLog)
}

// listLibraryIDs returns the ids of every library, oldest first.
func (tc *testContext) listLibraryIDs() []int {
	tc.t.Helper()
	var ids []int
	err := tc.db.NewSelect().Model((*models.Library)(nil)).Column("id").Order("id").Scan(tc.ctx, &ids)
	if err != nil {
		tc.t.Fatalf("failed to list libraries: %v", err)
	}
	return ids
}

// listSeries returns all series in the database.
func (tc *testContext) listSeries() []*models.Series {
	tc.t.Helper()

	allSeries, err := tc.seriesService.ListSeries(tc.ctx, series.ListSeriesOptions{})
	if err != nil {
		tc.t.Fatalf("failed to list series: %v", err)
	}
	return allSeries
}

// listChapters returns all chapters for a file.
func (tc *testContext) listChapters(fileID int) []*models.Chapter {
	tc.t.Helper()

	chapterList, err := tc.chapterService.ListChapters(tc.ctx, fileID)
	if err != nil {
		tc.t.Fatalf("failed to list chapters: %v", err)
	}
	return chapterList
}

// newTestContextWithSearchService creates a test context with a real search service
// for testing search index functionality.
func newTestContextWithSearchService(t *testing.T) *testContext {
	t.Helper()

	db := testdb.NewShared(t)

	// Create services
	appSettingsService := appsettings.NewService(db)
	bookService := books.NewService(db, appSettingsService)
	chapterService := chapters.NewService(db)
	libraryService := libraries.NewService(db)
	jobService := jobs.NewService(db)
	jobLogService := joblogs.NewService(db)
	personService := people.NewService(db)
	seriesService := series.NewService(db)
	genreService := genres.NewService(db)
	tagService := tags.NewService(db)
	searchService := search.NewService(db)
	publisherService := publishers.NewService(db)
	fingerprintService := fingerprints.NewService(db)

	// Create worker with search service
	cfg := &config.Config{
		WorkerProcesses:           1,
		SupplementExcludePatterns: []string{".*", ".DS_Store", "Thumbs.db", "desktop.ini"},
		PDFSupplementFilenames: []string{
			"supplement", "supplemental", "bonus", "bonus material", "bonus content",
			"companion", "notes", "liner notes", "errata", "booklet", "digital booklet",
			"appendix", "map", "maps", "insert", "guide", "reference",
			"cheat sheet", "cheatsheet", "cribsheet", "pamphlet", "extras",
		},
	}
	w := &Worker{
		config:             cfg,
		log:                logger.New(),
		db:                 db,
		aliasService:       aliases.NewService(db),
		bookService:        bookService,
		chapterService:     chapterService,
		libraryService:     libraryService,
		jobService:         jobService,
		jobLogService:      jobLogService,
		personService:      personService,
		seriesService:      seriesService,
		genreService:       genreService,
		tagService:         tagService,
		searchService:      searchService,
		publisherService:   publisherService,
		fingerprintService: fingerprintService,
		appSettingsService: appSettingsService,
	}

	// Create context with logger
	ctx := logger.New().WithContext(context.Background())

	tc := &testContext{
		t:                  t,
		ctx:                ctx,
		db:                 db,
		worker:             w,
		bookService:        bookService,
		chapterService:     chapterService,
		libraryService:     libraryService,
		jobService:         jobService,
		jobLogService:      jobLogService,
		personService:      personService,
		seriesService:      seriesService,
		searchService:      searchService,
		fingerprintService: fingerprintService,
	}

	return tc
}
