package plugins

import (
	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// EnrichDeps holds optional dependencies for metadata persistence (apply/enrich).
// If nil, metadata persistence operations are unavailable.
type EnrichDeps struct {
	BookStore       bookStore
	RelStore        relationStore
	IdentStore      identifierStore
	PersonFinder    personFinder
	GenreFinder     genreFinder
	TagFinder       tagFinder
	PublisherFinder publisherFinder
	SearchIndexer   searchIndexer
	PageExtractor   pageExtractor
	NameResolver    nameResolver
	// DefaultConfidenceThreshold is the server's
	// enrichment_confidence_threshold, for plugins without their own.
	DefaultConfidenceThreshold float64
}

func newEnrichDeps(ed *EnrichDeps) *enrichDeps {
	if ed == nil {
		return nil
	}
	return &enrichDeps{
		bookStore:       ed.BookStore,
		relStore:        ed.RelStore,
		identStore:      ed.IdentStore,
		personFinder:    ed.PersonFinder,
		genreFinder:     ed.GenreFinder,
		tagFinder:       ed.TagFinder,
		publisherFinder: ed.PublisherFinder,
		searchIndexer:   ed.SearchIndexer,
		pageExtractor:   ed.PageExtractor,
		nameResolver:    ed.NameResolver,

		defaultConfidenceThreshold: ed.DefaultConfidenceThreshold,
	}
}

// RegisterRoutes registers the plugin management mutations. The server
// mounts them on a group that requires config:write. The reads the plugins
// page makes live in RegisterReadRoutes.
func RegisterRoutes(g *echo.Group, service *Service, manager *Manager, installer *Installer, db *bun.DB, ed *EnrichDeps) {
	h := &handler{service: service, manager: manager, installer: installer, db: db}
	h.enrich = newEnrichDeps(ed)

	g.POST("/installed", h.install)
	g.POST("/scan", h.scan)
	g.DELETE("/installed/:scope/:id", h.uninstall)
	g.PATCH("/installed/:scope/:id", h.update)
	g.PUT("/installed/:scope/:id/fields", h.setFieldSettings)
	g.POST("/installed/:scope/:id/reload", h.reload)
	g.POST("/installed/:scope/:id/update", h.updateVersion)
	g.PUT("/order/:hookType", h.setOrder)

	g.POST("/repositories", h.addRepository)
	g.DELETE("/repositories/:scope", h.removeRepository)
	g.POST("/repositories/:scope/sync", h.syncRepository)
}

// RegisterReadRoutes registers the plugin management reads the plugins page
// makes: the installed and available lists, repositories, and an installed
// plugin's config (secrets masked), field settings, manifest, image, and the
// count of originals its "Delete originals after converting" setting would
// delete. The
// server mounts them on a group that requires config:read, the permission
// the page itself needs; the mutations in RegisterRoutes stay on
// config:write.
func RegisterReadRoutes(g *echo.Group, service *Service, manager *Manager, installer *Installer) {
	h := &handler{service: service, manager: manager, installer: installer}

	g.GET("/installed", h.listInstalled)
	g.GET("/installed/:scope/:id/config", h.getConfig)
	g.GET("/installed/:scope/:id/fields", h.getFieldSettings)
	g.GET("/installed/:scope/:id/image", h.getImage)
	g.GET("/installed/:scope/:id/manifest", h.getManifest)
	g.GET("/installed/:scope/:id/skipped-files", h.listPluginSkippedFiles)
	g.GET("/installed/:scope/:id/deletable-originals", h.countDeletableOriginals)

	g.GET("/repositories", h.listRepositories)

	g.GET("/available", h.listAvailable)
	g.GET("/available/:scope/:id", h.retrieveAvailable)
}

// RegisterLookupRoutes registers identifier types, which book and file pages
// render for every role. The server mounts them on a group that requires
// books:read.
func RegisterLookupRoutes(g *echo.Group, service *Service) {
	h := &handler{service: service}

	g.GET("/identifier-types", h.listIdentifierTypes)
}

// RegisterOrderLookupRoutes registers the read-only hook order, which the
// identify dialog reads with books:read and a plugin's page and the Order
// settings read with config:read. The server mounts it on a group that
// allows either; changing the order stays on config:write.
func RegisterOrderLookupRoutes(g *echo.Group, service *Service) {
	h := &handler{service: service}

	g.GET("/order/:hookType", h.getOrder)
}

// RegisterIdentifyRoutes registers plugin search/apply routes that require books:write permission.
// These are separate from the admin plugin management routes which require config:write.
// An apply keeps what it finds or creates on db from orphan cleanup until
// it's linked.
func RegisterIdentifyRoutes(g *echo.Group, service *Service, manager *Manager, db *bun.DB, ed *EnrichDeps) {
	h := &handler{service: service, manager: manager, db: db}
	h.enrich = newEnrichDeps(ed)

	g.POST("/search", h.searchMetadata)
	g.POST("/apply", h.applyMetadata)
}

// RegisterSkippedFileRoutes registers the routes for the files a library's
// input converters skip on a libraries group that only authenticates, since
// they need different permissions: the library page lists them to everyone
// who can see its books, and trying one again needs libraries:write. They
// stay registered in Demo Mode, which loads no plugins, so the list is empty
// and the middleware refuses the retry.
func RegisterSkippedFileRoutes(g *echo.Group, service *Service, manager *Manager, authMiddleware *auth.Middleware) {
	h := &handler{service: service, manager: manager}

	g.GET("/:id/skipped-files", h.listLibrarySkippedFiles, authMiddleware.RequirePermission(models.ResourceBooks, models.OperationRead), authMiddleware.RequireLibraryAccess("id"))
	g.POST("/:id/skipped-files/:skippedFileId/retry", h.retrySkippedFile, authMiddleware.RequirePermission(models.ResourceLibraries, models.OperationWrite), authMiddleware.RequireLibraryAccess("id"))
}

// RegisterLibraryRoutes registers per-library plugin order routes on a libraries group.
func RegisterLibraryRoutes(g *echo.Group, service *Service, manager *Manager, authMiddleware *auth.Middleware) {
	h := &handler{service: service, manager: manager}

	g.GET("/:id/plugins/order/:hookType", h.getLibraryOrder, authMiddleware.RequireLibraryAccess("id"))
	g.PUT("/:id/plugins/order/:hookType", h.setLibraryOrder, authMiddleware.RequirePermission(models.ResourceLibraries, models.OperationWrite), authMiddleware.RequireLibraryAccess("id"))
	g.DELETE("/:id/plugins/order/:hookType", h.resetLibraryOrder, authMiddleware.RequirePermission(models.ResourceLibraries, models.OperationWrite), authMiddleware.RequireLibraryAccess("id"))
	g.DELETE("/:id/plugins/order", h.resetAllLibraryOrders, authMiddleware.RequirePermission(models.ResourceLibraries, models.OperationWrite), authMiddleware.RequireLibraryAccess("id"))

	g.GET("/:id/plugins/:scope/:pluginId/fields", h.getLibraryFieldSettings, authMiddleware.RequireLibraryAccess("id"))
	g.PUT("/:id/plugins/:scope/:pluginId/fields", h.setLibraryFieldSettings, authMiddleware.RequirePermission(models.ResourceLibraries, models.OperationWrite), authMiddleware.RequireLibraryAccess("id"))
	g.DELETE("/:id/plugins/:scope/:pluginId/fields", h.resetLibraryFieldSettings, authMiddleware.RequirePermission(models.ResourceLibraries, models.OperationWrite), authMiddleware.RequireLibraryAccess("id"))
}
