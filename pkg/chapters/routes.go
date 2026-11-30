package chapters

import (
	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/spreads"
	"github.com/uptrace/bun"
)

// RegisterRoutes registers chapter routes on the books group. bookService is
// required; pass a books service with app settings attached, or the replace
// handler's review recompute does nothing. spreadFinder is the server's
// shared one, which keeps recent Files' spreads.
func RegisterRoutes(g *echo.Group, db *bun.DB, authMiddleware *auth.Middleware, bookService *books.Service, spreadFinder *spreads.Finder) {
	h := &handler{
		chapterService: NewService(db),
		bookService:    bookService,
		spreads:        spreadFinder,
	}

	g.GET("/files/:id/chapters", h.list)
	g.PUT("/files/:id/chapters", h.replace, authMiddleware.RequirePermission(models.ResourceBooks, models.OperationWrite))
	// Read-only, but it needs the permission saving the rows it returns does.
	g.POST("/files/:id/chapters/from-toc-pages", h.parseTOCPages, authMiddleware.RequirePermission(models.ResourceBooks, models.OperationWrite))
}
