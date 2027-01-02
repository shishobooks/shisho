package annotations

import (
	"github.com/labstack/echo/v4"
	"github.com/uptrace/bun"
)

// RegisterRoutes registers the Annotation routes on the reading group, which
// the server has already configured with authentication and Books Read.
// Annotations are the caller's own, so every route acts only on the
// signed-in user's and needs no further permission, and each checks the
// library access of the File or Book it touches. Every write is a POST,
// PATCH, or DELETE, which Demo Mode rejects.
func RegisterRoutes(g *echo.Group, db *bun.DB) {
	h := &handler{annotationService: NewService(db)}

	g.GET("/files/:id/annotations", h.list)
	g.POST("/files/:id/annotations", h.create)
	g.PATCH("/annotations/:id", h.update)
	g.DELETE("/annotations/:id", h.delete)
	g.GET("/books/:id/annotations", h.listForBook)
}
