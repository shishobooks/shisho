package server

import (
	"context"
	"math"
	"net"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/echo/v4/health"
	"github.com/robinjoseph08/golib/echo/v4/middleware/recovery"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/aliases"
	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/audnexus"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/binder"
	"github.com/shishobooks/shisho/pkg/bookmarks"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/cache"
	"github.com/shishobooks/shisho/pkg/cbzpages"
	"github.com/shishobooks/shisho/pkg/chapters"
	"github.com/shishobooks/shisho/pkg/config"
	"github.com/shishobooks/shisho/pkg/covers"
	"github.com/shishobooks/shisho/pkg/delivery"
	"github.com/shishobooks/shisho/pkg/demo"
	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/downloadcache"
	"github.com/shishobooks/shisho/pkg/ereader"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/events"
	"github.com/shishobooks/shisho/pkg/filesystem"
	"github.com/shishobooks/shisho/pkg/frontend"
	"github.com/shishobooks/shisho/pkg/genres"
	"github.com/shishobooks/shisho/pkg/gettingstarted"
	"github.com/shishobooks/shisho/pkg/historyimport"
	"github.com/shishobooks/shisho/pkg/invitelinks"
	"github.com/shishobooks/shisho/pkg/joblogs"
	"github.com/shishobooks/shisho/pkg/jobs"
	"github.com/shishobooks/shisho/pkg/kobo"
	"github.com/shishobooks/shisho/pkg/koreader"
	"github.com/shishobooks/shisho/pkg/koreaderplugin"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/lists"
	"github.com/shishobooks/shisho/pkg/logs"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/opds"
	"github.com/shishobooks/shisho/pkg/pdfpages"
	"github.com/shishobooks/shisho/pkg/people"
	"github.com/shishobooks/shisho/pkg/plugins"
	"github.com/shishobooks/shisho/pkg/publishers"
	"github.com/shishobooks/shisho/pkg/reach"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/shishobooks/shisho/pkg/roles"
	"github.com/shishobooks/shisho/pkg/search"
	"github.com/shishobooks/shisho/pkg/series"
	"github.com/shishobooks/shisho/pkg/serverinstance"
	"github.com/shishobooks/shisho/pkg/serverstats"
	"github.com/shishobooks/shisho/pkg/settings"
	"github.com/shishobooks/shisho/pkg/sharelinks"
	"github.com/shishobooks/shisho/pkg/shishoapp"
	"github.com/shishobooks/shisho/pkg/spreads"
	"github.com/shishobooks/shisho/pkg/tags"
	"github.com/shishobooks/shisho/pkg/testutils"
	"github.com/shishobooks/shisho/pkg/updatecheck"
	"github.com/shishobooks/shisho/pkg/uploads"
	"github.com/shishobooks/shisho/pkg/users"
	"github.com/shishobooks/shisho/pkg/version"
	"github.com/shishobooks/shisho/pkg/worker"
	"github.com/uptrace/bun"
)

func New(cfg *config.Config, db *bun.DB, w *worker.Worker, pluginService *plugins.Service, pm *plugins.Manager, broker *events.Broker, dlCache *downloadcache.Cache, cbzCache *cbzpages.Cache, pdfCache *pdfpages.Cache, logBuffer *logs.RingBuffer) (*http.Server, error) {
	e := echo.New()

	b, err := binder.New()
	if err != nil {
		return nil, errors.WithStack(err)
	}
	e.Binder = b

	// Forwarded-header sanitization runs before routing. The rest run after
	// it, because demo enforcement and request logging read the matched route
	// pattern (c.Path()).
	e.Pre(forwardedHeadersMiddleware)
	e.Use(requestLoggerMiddleware)
	e.Use(recovery.Middleware())
	e.Use(securityHeadersMiddleware)
	e.Use(buildHeaderMiddleware(frontend.EmbeddedBuildID()))
	e.Use(compressionMiddleware())
	// Every /mobile and /api response lists the Shisho app capabilities for the
	// protocol it names, Demo Mode refusals included (ADR 0020).
	appContract, err := shishoapp.NewContract(cfg.DevAppProtocols)
	if err != nil {
		return nil, err
	}
	e.Use(appContract.CapabilitiesHeader)
	if cfg.DemoMode {
		e.Use(demoModeMiddleware)
		// The Public Demo's database is prepared once and baked into the
		// image, so its dates are moved for its reading to end yesterday
		// before serving, and again each day after.
		shifter := demo.NewDateShifter(db, time.Now)
		// Startup always logs the days moved, 0 included, so a deploy's log
		// shows the shift ran; the middleware logs only moves and failures.
		if days, err := shifter.Refresh(context.Background()); err != nil {
			logDemoDateShift(0, err)
		} else {
			logger.New().Info("shifted demo dates", logger.Data{"days": days})
		}
		e.Use(demoDateShiftMiddleware(shifter))
	}

	health.RegisterRoutes(e)
	// golib registers GET only, and an unmatched HEAD falls through to the
	// frontend. Uptime monitors often probe with HEAD, so answer it the same.
	e.HEAD("/health", func(c echo.Context) error {
		return errors.WithStack(c.JSONBlob(http.StatusOK, []byte(`{"healthy":true}`)))
	})
	api := e.Group("/api")

	// Register test-only routes when in test mode
	// These endpoints allow E2E tests to set up and tear down test data
	if cfg.IsTestMode() && !cfg.DemoMode {
		// Allow plain HTTP loopback download URLs so E2E tests can install
		// the fixture plugin from /test/plugins/fixture.zip. Safe because
		// it is only set in test mode (SHISHO_TEST_MODE=true).
		plugins.AllowLoopbackHTTPDownloads = true
		// Each E2E browser runs its own server with its own cache dir, so its
		// seeded files never collide with another browser's.
		testutils.RegisterRoutes(api, db, pm, plugins.NewInstaller(cfg.PluginDir), filepath.Join(cfg.CacheDir, "e2e-files"))
	}

	// Services and caches that more than one route family uses are built once
	// and injected. The books service carries app settings so every mutation
	// through it recomputes Reviewed.
	// Tests may pass nil caches and a nil plugin service. Build them here, as
	// the books routes did before the caches were injected, so page, cache,
	// and plugin routes still work.
	if pluginService == nil {
		pluginService = plugins.NewService(db)
	}
	if cbzCache == nil {
		cbzCache = cbzpages.NewCache(cfg.CacheDir)
	}
	if pdfCache == nil {
		pdfCache = pdfpages.NewCache(cfg.CacheDir, cfg.PDFRenderDPI, cfg.PDFRenderQuality)
	}
	if dlCache == nil {
		dlCache = downloadcache.NewCache(filepath.Join(cfg.CacheDir, "downloads"), math.MaxInt64)
	}
	appSettingsSvc := appsettings.NewService(db)
	cacheSettings, err := cache.LoadSettings(context.Background(), appSettingsSvc)
	if err != nil {
		return nil, errors.Wrap(err, "load cache settings")
	}
	// The thumbnail cache takes its limit when built below. The other caches
	// were built before the settings could be read. Enforcing a limit is best
	// effort, as it is after every write, so a cache that cannot be cleaned
	// does not stop the server.
	startupLimits := cache.Limiters{Downloads: dlCache, CBZPages: cbzCache, PDFPages: pdfCache}
	if err := startupLimits.Apply(cacheSettings); err != nil {
		logger.New().Warn("failed to apply cache limits", logger.Data{"error": err.Error()})
	}
	instanceID, err := serverinstance.Load(context.Background(), appSettingsSvc)
	if err != nil {
		return nil, err
	}
	svcs := sharedServices{
		appSettings: appSettingsSvc,
		plugins:     pluginService,
		shareLinks:  sharelinks.NewService(db),
		dlCache:     dlCache,
		cbzCache:    cbzCache,
		pdfCache:    pdfCache,
		coverCache:  covers.NewThumbnailCache(cfg.CacheDir, cacheSettings.CoverThumbnails.Bytes()),
		spreads:     spreads.NewFinder(),
	}
	svcs.books = books.NewService(db, svcs.appSettings)

	// Register auth routes. The auth middleware wraps the same service.
	authService := auth.NewService(db, cfg.JWTSecret, cfg.SessionDuration(), auth.WithCookieNamespace(cfg.CookieNamespace))
	auth.RegisterRoutes(api, authService, cfg.DemoMode, pdfpages.RenderKey(cfg.PDFRenderDPI, cfg.PDFRenderQuality))
	authMiddleware := auth.NewMiddleware(authService)

	// Register user and role management routes
	users.RegisterRoutes(api, db, authMiddleware)
	// The user directory lists every active username. In Demo Mode that
	// would show every visitor the admin's name, so it is not registered
	// there, and the path falls through to GET /users/:id (Users Read).
	if !cfg.DemoMode {
		userDirectoryGroup := api.Group("/users/directory")
		userDirectoryGroup.Use(authMiddleware.Authenticate)
		users.RegisterDirectoryRoutes(userDirectoryGroup, db)
	}
	roles.RegisterRoutes(api, db, authMiddleware)
	// Invite Links: Users Write manages them, and the public lookup and
	// accept need no account. Demo Mode refuses all of them, its two reads
	// by name in deniedReads.
	invitelinks.RegisterRoutes(api, db, authService, authMiddleware)

	// Each user's Getting Started list, and an admin's Show Getting Started.
	gettingstarted.RegisterRoutes(api, db, authMiddleware, cfg.DemoMode)

	// Device management routes
	devices.RegisterRoutes(api, db, authMiddleware)

	// The KOReader plugin: its download from a Device's page, and its own
	// API. Both are registered in Demo Mode too, where every route is a POST
	// the middleware refuses, so a plugin signed in to the demo hears why.
	pluginBundle, err := koreaderplugin.DefaultBundle()
	if err != nil {
		return nil, errors.Wrap(err, "build the KOReader plugin")
	}
	koreaderplugin.RegisterUserRoutes(api, db, pluginBundle, svcs.books, authMiddleware)
	koreaderplugin.RegisterRoutes(e, db, pluginBundle, svcs.books, broker)
	delivery.RegisterRoutes(api, db, authMiddleware)

	// The Shisho app's Device surface. It's registered in Demo Mode too,
	// where the middleware refuses signing in like every other write, so
	// the app can say it doesn't connect to the demo.
	shishoapp.RegisterRoutes(e, db, authService, broker, shishoapp.Options{
		Contract:      appContract,
		ServerVersion: version.Version,
		DemoMode:      cfg.DemoMode,
		InstanceID:    instanceID,
		Thumbnails:    svcs.coverCache,
		Books:         svcs.books,
		Downloads:     svcs.dlCache,
		Pages: books.PageImages{
			Pages: svcs.cbzCache, PDFPages: svcs.pdfCache, Thumbnails: svcs.coverCache, ThumbnailsOnly: true,
		},
	})

	// Register protected API routes
	// These routes require authentication and appropriate permissions
	registerProtectedRoutes(api, db, cfg, authMiddleware, w, pm, broker, svcs)

	// What each Device gets: a book page's Devices tab and a
	// Device's delivery preview
	reach.RegisterRoutes(api, db, svcs.books, authMiddleware)

	if !cfg.DemoMode {
		// Register OPDS routes with Basic Auth
		opds.RegisterRoutes(e, db, authMiddleware, svcs.dlCache, svcs.books, broker)

		// Register eReader routes (Device credential auth for stock browser support)
		ereader.RegisterRoutes(e, db, svcs.dlCache, svcs.books, broker)

		// Register Kobo sync routes (Device credential auth for Kobo sync)
		kobo.RegisterRoutes(e, db, svcs.dlCache, svcs.books, broker)

		// Register KOReader's progress sync (Device credential auth)
		koreader.RegisterRoutes(e, db, svcs.books, broker)

		// Register the anonymous Share Link recipient routes
		sharelinks.RegisterPublicRoutes(api, svcs.shareLinks, svcs.books, svcs.dlCache, svcs.coverCache)
	}

	// Config routes (require authentication)
	config.RegisterRoutes(api, cfg, authMiddleware)

	// Filesystem routes (require authentication)
	filesystem.RegisterRoutes(api, authMiddleware, pm)

	// Settings routes (require authentication)
	settings.RegisterRoutes(api, db, authMiddleware, svcs.appSettings)
	sharelinks.RegisterRoutes(api, authMiddleware, svcs.appSettings)

	// SSE event stream
	events.RegisterRoutes(api, broker, authMiddleware)

	// Log viewer endpoint (admin only)
	logs.RegisterRoutes(api, logBuffer, authMiddleware)

	// Audnexus chapter lookup (books:write required)
	audnexusService := audnexus.NewService(audnexus.ServiceConfig{
		UserAgent: "Shisho/" + version.Version,
	})
	audnexus.RegisterRoutes(api, audnexusService, authMiddleware)

	// Newer-release check for the sidebar (config:read required).
	updatecheck.RegisterRoutes(api, updatecheck.NewService(updateCheckConfig(cfg)), authMiddleware)

	// Cache management routes (admin only; requires config:read to list, config:write to clear)
	cacheHandler := cache.NewHandler(svcs.dlCache, svcs.cbzCache, svcs.pdfCache, svcs.coverCache)
	cache.RegisterRoutes(api, cacheHandler, authMiddleware)
	cache.RegisterSettingsRoutes(api, authMiddleware, svcs.appSettings, cache.Limiters{
		CoverThumbnails: svcs.coverCache,
		Downloads:       svcs.dlCache,
		CBZPages:        svcs.cbzCache,
		PDFPages:        svcs.pdfCache,
	})

	// Server Stats (admin only; requires config:read). Its cache sizes are
	// the Cache page's.
	serverstats.RegisterRoutes(api, db, cfg, cacheHandler, authMiddleware)

	// Echo's Group.Use adds authenticated not-found handlers. Unknown paths
	// must return JSON 404 without running a route family's authentication.
	for _, route := range e.Routes() {
		if route.Method == echo.RouteNotFound {
			e.RouteNotFound(route.Path, notFoundHandler)
		}
	}

	spa := echo.WrapHandler(frontend.Handler())
	e.RouteNotFound("/*", func(c echo.Context) error {
		path := c.Request().URL.Path
		for _, prefix := range []string{"/api", "/mobile", "/opds", "/kobo", "/koreader", "/ereader", "/e"} {
			if path == prefix || strings.HasPrefix(path, prefix+"/") {
				return notFoundHandler(c)
			}
		}
		if c.Request().Method != http.MethodGet && c.Request().Method != http.MethodHead {
			return notFoundHandler(c)
		}
		return spa(c)
	})
	e.HTTPErrorHandler = errcodes.NewHandler().Handle

	srv := &http.Server{
		Addr:    net.JoinHostPort(cfg.ServerHost, strconv.Itoa(cfg.ServerPort)),
		Handler: e,
		// Long enough for a phone, or a loaded CI simulator, that connects and then
		// takes a few seconds to send its request. At 3 seconds the server dropped
		// the connection first, and iOS doesn't retry a POST, so sign-in failed.
		ReadHeaderTimeout: 10 * time.Second,
	}

	return srv, nil
}

// updateCheckConfig configures the newer-release check. The Public Demo never
// contacts GitHub.
func updateCheckConfig(cfg *config.Config) updatecheck.ServiceConfig {
	return updatecheck.ServiceConfig{
		Enabled:        cfg.UpdateCheckEnabled && !cfg.DemoMode,
		CurrentVersion: version.Version,
		UserAgent:      "Shisho/" + version.Version,
	}
}

// sharedServices holds the services and caches that pkg/server builds once
// and injects into every route family that needs them. The app settings,
// plugin, and Share Link services hold only the database handle but are
// shared so each has one construction site. Other database-only services
// (search, aliases, libraries, jobs, settings, Devices, and the entity
// services) are cheap and stateless, so route packages may still build those
// locally.
type sharedServices struct {
	// books carries app settings, so the chapter replace handler, the genre,
	// tag, people, series, and publisher delete handlers, and every books
	// mutation recompute Reviewed. Without app settings the recompute
	// silently does nothing.
	books       *books.Service
	appSettings *appsettings.Service
	plugins     *plugins.Service
	shareLinks  *sharelinks.Service
	dlCache     *downloadcache.Cache
	cbzCache    *cbzpages.Cache
	pdfCache    *pdfpages.Cache
	coverCache  *covers.ThumbnailCache
	spreads     *spreads.Finder
}

// registerProtectedRoutes registers all protected API routes with proper authentication and authorization.
func registerProtectedRoutes(e *echo.Group, db *bun.DB, cfg *config.Config, authMiddleware *auth.Middleware, w *worker.Worker, pm *plugins.Manager, broker *events.Broker, svcs sharedServices) {
	bookService := svcs.books

	// Books routes
	booksGroup := e.Group("/books")
	booksGroup.Use(authMiddleware.Authenticate)
	booksGroup.Use(authMiddleware.RequirePermission(models.ResourceBooks, models.OperationRead))
	books.RegisterRoutes(booksGroup, db, cfg, authMiddleware, w, pm, svcs.dlCache, bookService, svcs.cbzCache, svcs.pdfCache, svcs.coverCache)
	chapters.RegisterRoutes(booksGroup, db, authMiddleware, bookService, svcs.spreads)

	// Share Link management under /books/:id/share-links. A role may hold
	// only shares operations, so this group authenticates without Books
	// Read; each route checks its shares permission and the handlers check
	// the book's library access.
	shareLinksGroup := e.Group("/books")
	shareLinksGroup.Use(authMiddleware.Authenticate)
	sharelinks.RegisterBookRoutes(shareLinksGroup, authMiddleware, svcs.shareLinks, svcs.appSettings)

	// The caller's accessible libraries, for reader pages. Authentication
	// only: every role that can sign in can see which libraries it reaches.
	userLibrariesGroup := e.Group("/user/libraries")
	userLibrariesGroup.Use(authMiddleware.Authenticate)
	libraries.RegisterUserRoutes(userLibrariesGroup, db)

	// GET /libraries also opens to users:write, which lists libraries to
	// assign access when creating or editing a user.
	libraryListGroup := e.Group("/libraries")
	libraryListGroup.Use(authMiddleware.Authenticate)
	libraryListGroup.Use(authMiddleware.RequireAnyPermission(
		auth.Permission{Resource: models.ResourceLibraries, Operation: models.OperationRead},
		auth.Permission{Resource: models.ResourceUsers, Operation: models.OperationWrite},
	))
	libraries.RegisterListRoutes(libraryListGroup, db)

	// Libraries routes
	librariesGroup := e.Group("/libraries")
	librariesGroup.Use(authMiddleware.Authenticate)
	librariesGroup.Use(authMiddleware.RequirePermission(models.ResourceLibraries, models.OperationRead))
	libraries.RegisterRoutes(librariesGroup, db, authMiddleware, libraries.RegisterRoutesOptions{
		OnLibraryChanged: w.RefreshMonitorWatches,
		OnLibraryDeleted: w.StopLibraryJobs,
		UploadDir:        cfg.UploadDirectory(),
	})
	if !cfg.DemoMode {
		plugins.RegisterLibraryRoutes(librariesGroup, svcs.plugins, pm, authMiddleware)
	}

	// Per-library book data (languages) is Books Read plus library access,
	// not Libraries Read, so it gets its own group.
	libraryBooksGroup := e.Group("/libraries")
	libraryBooksGroup.Use(authMiddleware.Authenticate)
	libraryBooksGroup.Use(authMiddleware.RequirePermission(models.ResourceBooks, models.OperationRead))
	books.RegisterLibraryRoutes(libraryBooksGroup, db, authMiddleware, bookService)

	// Skipped files are listed with Books Read and tried again with
	// Libraries Write, so each route checks its own permission.
	librarySkippedFilesGroup := e.Group("/libraries")
	librarySkippedFilesGroup.Use(authMiddleware.Authenticate)
	plugins.RegisterSkippedFileRoutes(librarySkippedFilesGroup, svcs.plugins, pm, authMiddleware)

	// The counts of files Shisho can't open are for users who can install
	// plugins (Config Write) and access the library, so each route checks
	// both. Demo Mode installs no plugins, so it leaves them out.
	if !cfg.DemoMode {
		libraryUnopenedFilesGroup := e.Group("/libraries")
		libraryUnopenedFilesGroup.Use(authMiddleware.Authenticate)
		libraries.RegisterUnopenedFileRoutes(libraryUnopenedFilesGroup, db, authMiddleware)
	}

	// Uploads are each user's own, so every route needs only Uploads Write
	// and acts on the caller's Upload. Demo Mode adds no books, so it
	// leaves them out.
	if !cfg.DemoMode {
		uploadsGroup := e.Group("/uploads")
		uploadsGroup.Use(authMiddleware.Authenticate)
		uploadsGroup.Use(authMiddleware.RequirePermission(models.ResourceUploads, models.OperationWrite))
		uploads.RegisterRoutes(uploadsGroup, w.Uploads())
	}

	// Jobs routes
	jobsGroup := e.Group("/jobs")
	// Jobs permissions are per route: bulk download creators need only Books Read.
	jobsGroup.Use(authMiddleware.Authenticate)
	jobs.RegisterRoutes(jobsGroup, db, authMiddleware, broker, svcs.dlCache)
	joblogs.RegisterRoutes(jobsGroup, db, authMiddleware)

	// People routes
	peopleGroup := e.Group("/people")
	peopleGroup.Use(authMiddleware.Authenticate)
	peopleGroup.Use(authMiddleware.RequirePermission(models.ResourcePeople, models.OperationRead))
	fileOrganizer := NewFileOrganizer(db, bookService)
	people.RegisterRoutes(peopleGroup, db, authMiddleware, bookService, fileOrganizer, bookService)

	// Series routes
	seriesGroup := e.Group("/series")
	seriesGroup.Use(authMiddleware.Authenticate)
	seriesGroup.Use(authMiddleware.RequirePermission(models.ResourceSeries, models.OperationRead))
	series.RegisterRoutes(seriesGroup, db, authMiddleware, bookService, svcs.coverCache)

	// Lists routes
	listsGroup := e.Group("/lists")
	listsGroup.Use(authMiddleware.Authenticate)
	lists.RegisterRoutes(listsGroup, db, authMiddleware)

	// Reading routes. Each user's reading data is their own, so the group
	// needs only Books Read; the handlers scope every query to the caller.
	readingGroup := e.Group("/reading")
	readingGroup.Use(authMiddleware.Authenticate)
	readingGroup.Use(authMiddleware.RequirePermission(models.ResourceBooks, models.OperationRead))
	reading.RegisterRoutes(readingGroup, db)
	historyimport.RegisterRoutes(readingGroup, db)
	bookmarks.RegisterRoutes(readingGroup, db)

	// Genres routes
	genresGroup := e.Group("/genres")
	genresGroup.Use(authMiddleware.Authenticate)
	genresGroup.Use(authMiddleware.RequirePermission(models.ResourceBooks, models.OperationRead))
	genres.RegisterRoutes(genresGroup, db, authMiddleware, bookService, bookService)

	// Tags routes
	tagsGroup := e.Group("/tags")
	tagsGroup.Use(authMiddleware.Authenticate)
	tagsGroup.Use(authMiddleware.RequirePermission(models.ResourceBooks, models.OperationRead))
	tags.RegisterRoutes(tagsGroup, db, authMiddleware, bookService, bookService)

	// Publishers routes
	publishersGroup := e.Group("/publishers")
	publishersGroup.Use(authMiddleware.Authenticate)
	publishersGroup.Use(authMiddleware.RequirePermission(models.ResourceBooks, models.OperationRead))
	publishers.RegisterRoutes(publishersGroup, db, authMiddleware, bookService, bookService)

	// Search routes (requires read access to books since search returns book
	// data). The handler adds the series and people sections only for roles
	// holding series:read and people:read.
	searchGroup := e.Group("/search")
	searchGroup.Use(authMiddleware.Authenticate)
	searchGroup.Use(authMiddleware.RequirePermission(models.ResourceBooks, models.OperationRead))
	search.RegisterRoutes(searchGroup, db)

	if cfg.DemoMode {
		return
	}

	// Plugin identify routes (editors can search/apply metadata)
	pluginService := svcs.plugins
	bookAdapter := books.NewPluginMetadataStore(bookService)
	pageExtractor := books.NewPluginPageExtractor(svcs.cbzCache, svcs.pdfCache)
	enrichDeps := &plugins.EnrichDeps{
		BookStore:       bookAdapter,
		RelStore:        bookAdapter,
		IdentStore:      bookAdapter,
		PersonFinder:    people.NewService(db),
		GenreFinder:     genres.NewService(db),
		TagFinder:       tags.NewService(db),
		PublisherFinder: publishers.NewService(db),
		SearchIndexer:   search.NewService(db),
		PageExtractor:   pageExtractor,
		NameResolver:    aliases.NewService(db),

		DefaultConfidenceThreshold: cfg.EnrichmentConfidenceThreshold,
	}
	pluginIdentifyGroup := e.Group("/plugins")
	pluginIdentifyGroup.Use(authMiddleware.Authenticate)
	pluginIdentifyGroup.Use(authMiddleware.RequirePermission(models.ResourceBooks, models.OperationWrite))
	plugins.RegisterIdentifyRoutes(pluginIdentifyGroup, pluginService, pm, db, enrichDeps)

	// Identifier types: book and file pages read them for every role, so they
	// need only books:read. Keep them out of the config:write management group
	// below.
	pluginLookupGroup := e.Group("/plugins")
	pluginLookupGroup.Use(authMiddleware.Authenticate)
	pluginLookupGroup.Use(authMiddleware.RequirePermission(models.ResourceBooks, models.OperationRead))
	plugins.RegisterLookupRoutes(pluginLookupGroup, pluginService)

	// Hook order: the identify dialog reads it with books:read, and a
	// plugin's page and the Order settings with config:read.
	pluginOrderLookupGroup := e.Group("/plugins")
	pluginOrderLookupGroup.Use(authMiddleware.Authenticate)
	pluginOrderLookupGroup.Use(authMiddleware.RequireAnyPermission(
		auth.Permission{Resource: models.ResourceBooks, Operation: models.OperationRead},
		auth.Permission{Resource: models.ResourceConfig, Operation: models.OperationRead},
	))
	plugins.RegisterOrderLookupRoutes(pluginOrderLookupGroup, pluginService)

	// Plugin management reads: the plugins page requires config:read, so
	// its reads do too.
	pluginInstaller := plugins.NewInstaller(cfg.PluginDir)
	pluginReadGroup := e.Group("/plugins")
	pluginReadGroup.Use(authMiddleware.Authenticate)
	pluginReadGroup.Use(authMiddleware.RequirePermission(models.ResourceConfig, models.OperationRead))
	plugins.RegisterReadRoutes(pluginReadGroup, pluginService, pm, pluginInstaller)

	// Plugins management mutations (admin only)
	pluginsGroup := e.Group("/plugins")
	pluginsGroup.Use(authMiddleware.Authenticate)
	pluginsGroup.Use(authMiddleware.RequirePermission(models.ResourceConfig, models.OperationWrite))
	plugins.RegisterRoutes(pluginsGroup, pluginService, pm, pluginInstaller, db, enrichDeps)
}

func notFoundHandler(_ echo.Context) error {
	return errcodes.NotFound("Page")
}
