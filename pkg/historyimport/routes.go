package historyimport

import (
	"github.com/labstack/echo/v4"
	"github.com/uptrace/bun"
)

// RegisterRoutes registers the History Import routes on the reading group,
// which the server has configured with authentication and Books Read. An
// import is the caller's own, so every route acts only on the signed-in
// user's draft and records and needs no further permission; a row's Book is
// checked against the caller's library access. Upload, decisions, apply,
// and discard are writes, which Demo Mode rejects; the draft, a row's
// sessions, the applied records, and the Unlinked Read-through search are
// reads.
func RegisterRoutes(g *echo.Group, db *bun.DB) {
	h := &handler{service: NewService(db)}

	g.GET("/imports", h.list)
	g.POST("/imports", h.upload)
	g.GET("/imports/draft", h.retrieve)
	g.DELETE("/imports/draft", h.discard)
	g.PATCH("/imports/draft/rows/:rowId", h.updateRow)
	g.GET("/imports/draft/rows/:rowId/sessions", h.rowSessions)
	g.POST("/imports/draft/rows/bulk", h.updateRows)
	g.PATCH("/imports/draft/shelves", h.updateShelf)
	g.POST("/imports/draft/apply", h.apply)
	g.GET("/imports/unlinked", h.listUnlinked)
}
