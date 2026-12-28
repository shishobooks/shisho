package worker

import (
	"context"
	"io/fs"
	"math/rand"
	"sync"
	"time"

	"github.com/shishobooks/shisho/pkg/aliases"
	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/cbzpages"
	"github.com/shishobooks/shisho/pkg/chapters"
	"github.com/shishobooks/shisho/pkg/downloadcache"
	"github.com/shishobooks/shisho/pkg/events"
	"github.com/shishobooks/shisho/pkg/fingerprints"
	"github.com/shishobooks/shisho/pkg/genres"
	"github.com/shishobooks/shisho/pkg/joblogs"
	"github.com/shishobooks/shisho/pkg/jobs"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/pdfpages"
	"github.com/shishobooks/shisho/pkg/people"
	"github.com/shishobooks/shisho/pkg/plugins"
	"github.com/shishobooks/shisho/pkg/publishers"
	"github.com/shishobooks/shisho/pkg/search"
	"github.com/shishobooks/shisho/pkg/series"
	"github.com/shishobooks/shisho/pkg/tags"
	"github.com/shishobooks/shisho/pkg/uploads"

	"github.com/google/uuid"
	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/robinjoseph08/golib/pointerutil"
	"github.com/shishobooks/shisho/pkg/config"
	"github.com/uptrace/bun"
)

var (
	processID         = randStringBytes(8)
	errJobPanicked    = errors.New("job panicked")
	errUnknownJobType = errors.New("unknown job type")
)

type Worker struct {
	config *config.Config
	log    logger.Logger
	db     *bun.DB

	processFuncs map[string]func(ctx context.Context, job *models.Job, jobLog *joblogs.JobLogger) error

	aliasService       *aliases.Service
	bookService        *books.Service
	chapterService     *chapters.Service
	genreService       *genres.Service
	jobService         *jobs.Service
	jobLogService      *joblogs.Service
	libraryService     *libraries.Service
	personService      *people.Service
	publisherService   *publishers.Service
	searchService      *search.Service
	seriesService      *series.Service
	tagService         *tags.Service
	fingerprintService *fingerprints.Service

	appSettingsService *appsettings.Service

	pluginService *plugins.Service
	pluginManager *plugins.Manager

	broker        *events.Broker
	downloadCache *downloadcache.Cache
	// cbzPageCache and pdfPageCache are the page image caches the server's
	// page endpoint reads through. The scan drops a file's cached pages when
	// its content changes, so both must be the instances the server holds.
	cbzPageCache *cbzpages.Cache
	pdfPageCache *pdfpages.Cache

	monitor *Monitor

	// uploads runs Uploads, which read and add their files through the
	// worker. uploadClaims are the folders Uploads are adding Books to,
	// which Scans and the monitor leave alone (see ClaimUploadFolder).
	uploads      *uploads.Service
	uploadClaims uploadClaims

	// conversionMu runs one input conversion pass at a time (see
	// runInputConverters), so a scan and the monitor never convert the same
	// source together.
	conversionMu sync.Mutex

	// statFile is the stat a full scan uses to check whether a supplement is
	// gone from disk. It is nil in production, which means os.Stat; tests set
	// it to simulate stat failures.
	statFile func(name string) (fs.FileInfo, error)

	// libraryJobs tracks the scans and hash generation working through each
	// library, so deleting a library stops them (see StopLibraryJobs).
	libraryJobs libraryJobs

	// beforeScanFile, when set, is called as a scan starts on each file. It
	// is nil in production; tests set it to act at a known point mid-scan.
	beforeScanFile func(path string)
	// beforeHashFile, when set, is called as hash generation starts on each
	// file, like beforeScanFile.
	beforeHashFile func(fileID int)
	// beforeReconcilePath, when set, is called as move reconciliation
	// starts on each path the scan found that it doesn't know, like
	// beforeScanFile.
	beforeReconcilePath func(path string)
	// beforeParseAudioTrack, when set, is called as each audio file's
	// metadata is parsed, from any goroutine.
	beforeParseAudioTrack func(path string)
	// parsedCoverBudget, when set, replaces defaultParsedCoverBudget.
	parsedCoverBudget int

	queue           chan *models.Job
	shutdown        chan struct{}
	doneFetching    chan struct{}
	doneProcessing  chan struct{}
	doneScheduling  chan struct{}
	doneCleanup     chan struct{}
	doneUpdateCheck chan struct{}

	// ctx is the worker-wide context cancelled by Shutdown. It is the parent
	// for every job handler's context (hash generation, scans, bulk downloads)
	// AND for the DB calls inside fetchJobs/scheduleScanJobs/cleanupOldJobs/
	// checkPluginUpdates. Without this, a hash-gen job iterating a large
	// library would keep processJobs busy past air's 1s kill_delay (and the
	// next `mise start` reload would race the outgoing process for port
	// 3689), and a slow scheduler DB query would block the scheduler goroutine
	// from observing shutdown until the query returned.
	ctx    context.Context
	cancel context.CancelFunc

	// identify searches and applies an Upload's matches as Identify does.
	identify *plugins.Identify
}

// IdentifyDeps are what Identify needs to apply a match, for the identify
// routes and for the Books an Upload adds.
func IdentifyDeps(cfg *config.Config, db *bun.DB, bookService *books.Service, cbzCache *cbzpages.Cache, pdfCache *pdfpages.Cache) *plugins.EnrichDeps {
	bookAdapter := books.NewPluginMetadataStore(bookService)
	return &plugins.EnrichDeps{
		BookStore:       bookAdapter,
		RelStore:        bookAdapter,
		IdentStore:      bookAdapter,
		PersonFinder:    people.NewService(db),
		GenreFinder:     genres.NewService(db),
		TagFinder:       tags.NewService(db),
		PublisherFinder: publishers.NewService(db),
		SearchIndexer:   search.NewService(db),
		PageExtractor:   books.NewPluginPageExtractor(cbzCache, pdfCache),
		NameResolver:    aliases.NewService(db),

		DefaultConfidenceThreshold: cfg.EnrichmentConfidenceThreshold,
	}
}

// New builds the worker. pluginService is the one cmd/api/main.go shares with
// the plugin Manager and the server; tests may pass nil, and New then builds
// its own. cbzCache and pdfCache must be the page caches the server holds,
// because the scan drops a changed file's cached pages from them.
func New(cfg *config.Config, db *bun.DB, pluginService *plugins.Service, pm *plugins.Manager, broker *events.Broker, dlCache *downloadcache.Cache, cbzCache *cbzpages.Cache, pdfCache *pdfpages.Cache) *Worker {
	aliasService := aliases.NewService(db)
	appSettingsService := appsettings.NewService(db)
	bookService := books.NewService(db, appSettingsService)
	chapterService := chapters.NewService(db)
	genreService := genres.NewService(db)
	jobService := jobs.NewService(db)
	jobLogService := joblogs.NewService(db)
	libraryService := libraries.NewService(db)
	personService := people.NewService(db)
	publisherService := publishers.NewService(db)
	searchService := search.NewService(db)
	seriesService := series.NewService(db)
	tagService := tags.NewService(db)
	if pluginService == nil {
		pluginService = plugins.NewService(db)
	}
	fingerprintService := fingerprints.NewService(db)

	ctx, cancel := context.WithCancel(context.Background())

	w := &Worker{
		config: cfg,
		log:    logger.New(),
		db:     db,

		ctx:    ctx,
		cancel: cancel,

		aliasService:       aliasService,
		appSettingsService: appSettingsService,
		bookService:        bookService,
		chapterService:     chapterService,
		genreService:       genreService,
		jobService:         jobService,
		jobLogService:      jobLogService,
		libraryService:     libraryService,
		personService:      personService,
		publisherService:   publisherService,
		searchService:      searchService,
		seriesService:      seriesService,
		tagService:         tagService,
		fingerprintService: fingerprintService,
		pluginService:      pluginService,
		pluginManager:      pm,
		broker:             broker,
		downloadCache:      dlCache,
		cbzPageCache:       cbzCache,
		pdfPageCache:       pdfCache,

		queue:           make(chan *models.Job, cfg.WorkerProcesses),
		shutdown:        make(chan struct{}),
		doneFetching:    make(chan struct{}),
		doneProcessing:  make(chan struct{}, cfg.WorkerProcesses),
		doneScheduling:  make(chan struct{}),
		doneCleanup:     make(chan struct{}),
		doneUpdateCheck: make(chan struct{}),
	}

	w.processFuncs = map[string]func(ctx context.Context, job *models.Job, jobLog *joblogs.JobLogger) error{
		models.JobTypeScan:            w.ProcessScanJob,
		models.JobTypeBulkDownload:    w.ProcessBulkDownloadJob,
		models.JobTypeHashGeneration:  w.ProcessHashGenerationJob,
		models.JobTypeRecomputeReview: w.ProcessRecomputeReviewJob,
		models.JobTypeSidecarRewrite:  w.ProcessSidecarRewriteJob,
	}

	if dlCache != nil {
		dlCache.ShouldSkipCleanup = func() bool {
			// Use w.ctx so the query bails out during shutdown instead of
			// holding up the cleanup goroutine on a DB that may be closing.
			hasActive, err := w.jobService.HasActiveJob(w.ctx, models.JobTypeBulkDownload, nil)
			if err != nil {
				// During shutdown the query returns context.Canceled — we
				// can't confirm whether a bulk download is active, so err on
				// the side of skipping cleanup rather than racing against
				// Shutdown and potentially deleting an in-use cache file.
				// Any other error (real DB failure) falls through to false
				// so cleanup can still make progress under normal operation.
				return errors.Is(err, context.Canceled)
			}
			return hasActive
		}
	}

	if pm != nil {
		w.identify = plugins.NewIdentify(pluginService, pm, db, IdentifyDeps(cfg, db, bookService, cbzCache, pdfCache))
	}
	w.uploads = uploads.NewService(db, cfg, broker, w)

	return w
}

// Uploads is the service that runs Uploads, which the routes share.
// It's nil on a nil Worker, as route tests that need no worker pass.
func (w *Worker) Uploads() *uploads.Service {
	if w == nil {
		return nil
	}
	return w.uploads
}

func (w *Worker) Start() {
	// Before Scans and the monitor start, so neither imports a file a Book
	// was being added with when Shisho stopped.
	w.startUploads()
	go w.fetchJobs()
	for i := 0; i < w.config.WorkerProcesses; i++ {
		go w.processJobs()
	}
	if w.config.SyncIntervalMinutes > 0 {
		go w.scheduleScanJobs()
	} else {
		// No scheduling needed, mark as done immediately
		go func() {
			w.doneScheduling <- struct{}{}
		}()
	}
	if w.config.JobRetentionDays > 0 {
		go w.cleanupOldJobs()
	}
	go w.checkPluginUpdates()
	if w.config.LibraryMonitorEnabled {
		w.monitor = newMonitor(w)
		w.monitor.start()
	} else {
		w.log.Info("library monitor disabled")
	}
}

func (w *Worker) fetchJobs() {
	// Before picking up jobs, so the rebuild does not interleave with a scan
	// that fetchJobs is about to resume.
	w.rebuildSearchAfterIncompleteScan(w.ctx)
	w.ensureSidecarRewrite(w.ctx)

	duration := 5 * time.Second
	timer := time.NewTimer(duration)

	for {
		select {
		case <-w.shutdown:
			// We're shutting down, so stop adding more jobs to the queue.
			w.doneFetching <- struct{}{}
			return
		case <-timer.C:
			j, err := w.jobService.ListJobs(w.ctx, jobs.ListJobsOptions{
				Limit:              pointerutil.Int(1),
				Statuses:           []string{models.JobStatusPending, models.JobStatusInProgress},
				ProcessIDToExclude: &processID,
			})
			if err != nil {
				// Silently drop ctx.Canceled errors during shutdown; the
				// enclosing select will observe w.shutdown on the next loop.
				if !errors.Is(err, context.Canceled) {
					w.log.Err(err).Error("list jobs error")
				}
				timer.Reset(duration)
				continue
			}
			for _, job := range j {
				w.queue <- job
			}
			timer.Reset(duration)
		}
	}
}

func (w *Worker) processJobs() {
	for {
		select {
		case <-w.shutdown:
			w.doneProcessing <- struct{}{}
			return
		case job := <-w.queue:
			w.runJob(job)
		}
	}
}

// runJob claims job for this process and runs it.
func (w *Worker) runJob(job *models.Job) {
	// Prep the context to be passed down to the process function.
	id, err := uuid.NewRandom()
	if err != nil {
		w.log.Err(err).Error("new uuid error")
		return
	}
	log := w.log.ID(id.String()).Root(logger.Data{"job_id": job.ID, "type": job.Type, "process_id": processID})
	// Derive from w.ctx (not context.Background) so Shutdown can
	// cancel in-flight jobs. Hash generation, scan, and bulk download
	// all check ctx.Done() at loop boundaries and return ctx.Err()
	// when cancelled.
	ctx := log.WithContext(w.ctx)

	// Create job logger for DB persistence
	jobLog := w.jobLogService.NewJobLogger(ctx, job.ID, log)

	// Mark the job in progress and claimed by this process, unless its row
	// changed since fetchJobs read it: another worker claimed it, or it was
	// finished or failed (deleting its library fails its jobs).
	claimed, err := w.jobService.ClaimJob(ctx, job, processID)
	if err != nil {
		log.Err(err).Error("update job error")
		return
	}
	if !claimed {
		log.Info("skipping job changed since it was read")
		return
	}
	w.publishJobEvent("job.status_changed", job)

	// Process with panic recovery
	func() {
		defer func() {
			if r := recover(); r != nil {
				jobLog.Fatal("job panicked", errors.Wrapf(errJobPanicked, "%v", r), logger.Data{"panic": r})
				w.finishJob(job, models.JobStatusFailed, log)
			}
		}()

		// Find and invoke the appropriate process function.
		fn, ok := w.processFuncs[job.Type]
		if !ok {
			jobLog.Error("can't find process function for type", errors.Wrapf(errUnknownJobType, "%s", job.Type), nil)
			w.finishJob(job, models.JobStatusFailed, log)
			return
		}

		err = fn(ctx, job, jobLog)
		if err != nil {
			// A context.Canceled from shutdown isn't a real failure:
			// suppress the ERROR log (and its doomed DB persist, since
			// the job ctx is already cancelled) to match how the
			// schedulers above handle the same case. We still fall
			// through to mark the row failed.
			//
			// Cancelled-at-shutdown jobs intentionally stay at
			// failed rather than being reset to pending:
			//   - scan is re-queued by scheduleScanJobs on the next
			//     SyncIntervalMinutes tick
			//   - hash_generation is re-queued by the tail-hook at
			//     the end of every scan
			//   - bulk_download is NOT re-queued automatically; a
			//     partial zip is cheaper to abandon than to re-render
			//     unprompted on restart, so the user re-initiates it
			if !errors.Is(err, context.Canceled) {
				jobLog.Error("job failed", err, nil)
			}
			w.finishJob(job, models.JobStatusFailed, log)
			return
		}

		// Update job to be completed so that it's not picked up anymore.
		w.finishJob(job, models.JobStatusCompleted, log)
	}()
}

func (w *Worker) scheduleScanJobs() {
	duration := time.Duration(w.config.SyncIntervalMinutes) * time.Minute
	timer := time.NewTimer(duration)

	for {
		select {
		case <-w.shutdown:
			timer.Stop()
			w.doneScheduling <- struct{}{}
			return
		case <-timer.C:
			log := w.log.Root(logger.Data{"scheduler": "scan"})

			// Check if there are any non-deleted libraries
			libs, err := w.libraryService.ListLibraries(w.ctx, libraries.ListLibrariesOptions{
				Limit: pointerutil.Int(1),
			})
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					log.Err(err).Error("failed to list libraries for scheduled scan")
				}
				timer.Reset(duration)
				continue
			}
			if len(libs) == 0 {
				log.Debug("no libraries configured, skipping scheduled scan")
				timer.Reset(duration)
				continue
			}

			// Check if a scan job is already active
			hasActive, err := w.jobService.HasActiveJob(w.ctx, models.JobTypeScan, nil)
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					log.Err(err).Error("failed to check for active scan job")
				}
				timer.Reset(duration)
				continue
			}
			if hasActive {
				log.Debug("scan job already running or pending, skipping scheduled scan")
				timer.Reset(duration)
				continue
			}

			// Create a new scan job
			scanJob := &models.Job{
				Type:       models.JobTypeScan,
				Status:     models.JobStatusPending,
				DataParsed: &models.JobScanData{},
			}
			if err := w.jobService.CreateJob(w.ctx, scanJob); err != nil {
				if !errors.Is(err, context.Canceled) {
					log.Err(err).Error("failed to create scheduled scan job")
				}
				timer.Reset(duration)
				continue
			}
			w.publishJobEvent("job.created", scanJob)

			log.Info("created scheduled scan job")
			timer.Reset(duration)
		}
	}
}

func (w *Worker) cleanupOldJobs() {
	// Run cleanup hourly
	duration := 1 * time.Hour
	timer := time.NewTimer(duration)

	for {
		select {
		case <-w.shutdown:
			timer.Stop()
			w.doneCleanup <- struct{}{}
			return
		case <-timer.C:
			log := w.log.Root(logger.Data{"cleanup": "jobs"})

			count, err := w.jobService.CleanupOldJobs(w.ctx, w.config.JobRetentionDays)
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					log.Err(err).Error("failed to cleanup old jobs")
				}
			} else if count > 0 {
				log.Info("cleaned up old jobs", logger.Data{"count": count})
			}
			timer.Reset(duration)
		}
	}
}

func (w *Worker) checkPluginUpdates() {
	if w.pluginManager == nil {
		w.doneUpdateCheck <- struct{}{}
		return
	}

	// Fire immediately on startup so a server restart refreshes stale
	// update_available_version values, then run every 24 hours.
	duration := 24 * time.Hour
	timer := time.NewTimer(0)

	for {
		select {
		case <-w.shutdown:
			timer.Stop()
			w.doneUpdateCheck <- struct{}{}
			return
		case <-timer.C:
			log := w.log.Root(logger.Data{"scheduler": "plugin-update-check"})

			if err := w.pluginManager.CheckForUpdates(w.ctx); err != nil {
				if !errors.Is(err, context.Canceled) {
					log.Err(err).Error("failed to check for plugin updates")
				}
			} else {
				log.Debug("completed plugin update check")
			}
			timer.Reset(duration)
		}
	}
}

// cleanupOrphanedEntities removes series, people, genres, tags, and publishers
// that are no longer referenced by any books or files, through the helper the
// book and file delete handlers share.
func (w *Worker) cleanupOrphanedEntities(ctx context.Context, log logger.Logger) {
	books.CleanupOrphanedEntities(ctx, log, books.OrphanCleanupServices{
		Books:      w.bookService,
		People:     w.personService,
		Genres:     w.genreService,
		Tags:       w.tagService,
		Publishers: w.publisherService,
		Search:     w.searchService,
	})
}

// RefreshMonitorWatches signals the filesystem monitor to reload library paths.
// Safe to call even if the monitor is disabled (no-op).
func (w *Worker) RefreshMonitorWatches() {
	if w.monitor != nil {
		w.monitor.RefreshWatches()
	}
}

// rebuildSearchAfterIncompleteScan rebuilds every FTS table when the most
// recent scan that started did not complete. A full scan indexes nothing until
// its closing RebuildAllIndexes, and a scan cancelled by shutdown skips that
// rebuild (see ProcessScanJob), so the Books, Series, and People it had
// already created are missing from search until the next scan finishes. Every
// completed scan rebuilds all tables, so only the latest scan matters.
func (w *Worker) rebuildSearchAfterIncompleteScan(ctx context.Context) {
	if w.searchService == nil {
		return
	}
	scanType := models.JobTypeScan
	latest, err := w.jobService.ListJobs(ctx, jobs.ListJobsOptions{
		Limit:    pointerutil.Int(1),
		Type:     &scanType,
		Statuses: []string{models.JobStatusInProgress, models.JobStatusCompleted, models.JobStatusFailed},
	})
	if err != nil {
		w.log.Err(err).Warn("failed to check the last scan before rebuilding search indexes")
		return
	}
	if len(latest) == 0 || latest[0].Status == models.JobStatusCompleted {
		return
	}
	w.log.Info("last scan did not complete, rebuilding search indexes", logger.Data{"job_id": latest[0].ID})
	if err := w.searchService.RebuildAllIndexes(ctx); err != nil {
		w.log.Err(err).Warn("failed to rebuild search indexes after an incomplete scan")
	}
}

func (w *Worker) Shutdown() {
	if w.monitor != nil {
		w.monitor.stop()
	}

	// Cancel w.ctx BEFORE closing w.shutdown. This unblocks two things at
	// once: in-flight job handlers currently running inside fn(ctx, ...),
	// and DB queries in any of the scheduler goroutines that happened to
	// be mid-call when shutdown arrived. Without this, processJobs would
	// wait for the current job to finish naturally, and the schedulers
	// wouldn't observe w.shutdown until their driver-level timeouts fired.
	if w.cancel != nil {
		w.cancel()
	}
	if w.uploads != nil {
		w.uploads.Close()
	}

	close(w.shutdown)

	<-w.doneFetching
	<-w.doneScheduling
	for i := 0; i < w.config.WorkerProcesses; i++ {
		<-w.doneProcessing
	}
	if w.config.JobRetentionDays > 0 {
		<-w.doneCleanup
	}
	<-w.doneUpdateCheck
}

func (w *Worker) publishJobEvent(eventType string, job *models.Job) {
	if w.broker == nil {
		return
	}
	w.broker.Publish(events.NewJobEvent(eventType, job.ID, job.Status, job.Type, job.LibraryID))
}

// jobStatusWriteTimeout bounds the final status-update DB call when a job
// finishes. It's short because the update is a single-row write — if it's
// slower than this, something is wrong with the DB and blocking Shutdown on
// it would only compound the problem.
const jobStatusWriteTimeout = time.Second

// finishJob sets the status of the job this process claimed, completed or
// failed, and broadcasts the status_changed event. It leaves a job failed
// while it ran, as deleting its library does, as it is. It uses a
// background-derived context so it can still persist during shutdown. The
// in-progress job ctx is cancelled the moment Shutdown starts, which would
// otherwise make this final write fail silently and leave the row stuck at
// in_progress. The 1s deadline keeps us from stalling Shutdown if the DB
// itself hangs.
func (w *Worker) finishJob(job *models.Job, status string, log logger.Logger) {
	statusCtx, cancel := context.WithTimeout(context.Background(), jobStatusWriteTimeout)
	defer cancel()
	finished, err := w.jobService.FinishJob(statusCtx, job, processID, status)
	if err != nil {
		log.Err(err).Error("job status update error")
		return
	}
	if !finished {
		log.Info("leaving job status changed while it ran", logger.Data{"status": status})
		return
	}
	w.publishJobEvent("job.status_changed", job)
}

const letterBytes = "abcdef0123456789"

func randStringBytes(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = letterBytes[rand.Intn(len(letterBytes))]
	}
	return string(b)
}
