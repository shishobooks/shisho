package uploads

import (
	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/covers"
)

// RegisterRoutes registers the Upload routes on a group the server has
// configured with authentication and Uploads Write. Every route acts only
// on the signed-in user's own Upload, so another user's is not found, for
// admins too. Demo Mode doesn't register them.
// thumbnails resizes the covers of held files a request asks a size of.
func RegisterRoutes(g *echo.Group, service *Service, thumbnails *covers.ThumbnailCache) {
	h := &handler{service: service, thumbnails: thumbnails}

	g.GET("/options", h.options)
	g.GET("/current", h.current)
	g.POST("", h.create)
	g.DELETE("/current", h.discard)
	g.POST("/current/finish", h.finish)
	g.POST("/current/add", h.add)
	g.POST("/current/destination", h.setDestination)
	g.POST("/current/metadata", h.setMetadata)
	g.POST("/current/books/:bookId/metadata", h.setBookMetadata)
	g.POST("/current/files/:fileId/metadata", h.setFileMetadata)
	g.POST("/current/review", h.startReview)
	g.POST("/current/arrange", h.endReview)
	g.GET("/current/matches", h.matches)
	g.POST("/current/matches/skip", h.skipMatches)
	g.PUT("/current/matches/:fileId", h.saveMatch)
	g.POST("/current/matches/:fileId/search", h.searchMatch)
	g.PATCH("/current/books/:bookId", h.setBookDestination)
	g.POST("/current/books/:bookId/remove", h.removeBook)
	g.POST("/current/books/:bookId/answer", h.answer)
	g.POST("/current/books/:bookId/details-file", h.setDetailsFile)
	g.POST("/current/books/:bookId/move", h.moveBook)
	g.GET("/current/books/:bookId/preview", h.preview)
	g.POST("/current/files/:fileId/remove", h.removeFile)
	g.POST("/current/files/:fileId/restore", h.restoreFile)
	g.POST("/current/files/:fileId/copy", h.answerCopy)
	g.POST("/current/files/:fileId/move", h.moveFile)
	g.POST("/current/files/:fileId/role", h.setRole)
	g.POST("/current/files/:fileId/transfer", h.startTransfer)
	g.GET("/current/files/:fileId/cover", h.fileCover)
	g.GET("/current/files/:fileId/pages/:page", h.filePage)
	g.POST("/current/audiobooks/:audiobookId/split", h.splitAudiobook)
	g.POST("/current/audiobooks/:audiobookId/combine", h.combineAudiobooks)
	g.POST("/current/audiobooks/:audiobookId/order", h.orderAudiobook)
	g.POST("/current/audiobooks/:audiobookId/answer", h.answerAudiobook)
	g.POST("/current/audiobooks/:audiobookId/remove", h.removeAudiobook)
	g.HEAD("/transfers/:storageId", h.transfer)
	g.PATCH("/transfers/:storageId", h.transfer)
}
