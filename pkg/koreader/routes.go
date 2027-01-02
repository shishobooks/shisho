// Package koreader serves KOReader's progress sync protocol, so KOReader
// keeps its place through Shisho as a custom sync server. KOReader names a
// document by a hash of its bytes (ADR 0014).
package koreader

import (
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/events"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/uptrace/bun"
)

// RegisterRoutes registers the protocol under the prefix users enter as
// KOReader's custom sync server.
// Each Device's first connection is announced on broker.
func RegisterRoutes(e *echo.Echo, db *bun.DB, bookService *books.Service, broker *events.Broker) {
	deviceService := devices.NewService(db)
	readingService := reading.NewService(db)
	docs := NewDocuments(db, bookService)
	h := &handler{
		deviceService:  deviceService,
		connections:    devices.NewConnections(deviceService, broker),
		readingService: readingService,
		docs:           docs,
		pulls:          &pullStore{db: db, readingService: readingService},
		crossInk:       &crossInkStore{db: db, reading: readingService, docs: docs},
	}

	g := e.Group("/koreader")
	g.POST("/users/create", h.register)

	authed := g.Group("", h.authenticate)
	authed.GET("/users/auth", h.authorize)
	authed.PUT("/syncs/progress", h.updateProgress)
	authed.GET("/syncs/progress/:document", h.retrieveProgress)

	// CrossInk's reading stats (crossink.go).
	limit := middleware.BodyLimit(crossInkBodyLimit)
	authed.GET("/api/v1/stats/summary", h.crossInkSummary, requireCrossInk)
	authed.PUT("/api/v1/stats/sessions", h.crossInkSessions, requireCrossInk, limit)
	authed.PUT("/api/v1/stats/counters/books", h.crossInkBookCounters, requireCrossInk, limit)
	authed.PUT("/api/v1/stats/counters/global", h.crossInkGlobalCounters, requireCrossInk, limit)
	authed.PUT("/api/v1/documents", h.crossInkDocuments, requireCrossInk, limit)
}
