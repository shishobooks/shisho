package shishoapp

import (
	"archive/zip"
	"context"
	"database/sql"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/bookmarks"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/changefeed"
	"github.com/shishobooks/shisho/pkg/covers"
	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/downloadcache"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/httputil"
	"github.com/shishobooks/shisho/pkg/lists"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/uptrace/bun"
)

const (
	// defaultFeedLimit is the page size when the app names none.
	defaultFeedLimit = 500
	// feedBudget is how long a page may take, building its documents and
	// then reading its Files (CBZs' pages, positions' CFIs), before it ends
	// early, well inside the app's 30-second request timeout. Opening every
	// CBZ of a large comics Library on a slow disk can take longer, and a
	// page that always timed out would never move the sync on.
	feedBudget = 10 * time.Second
	// feedChunk is how many entries are built between checks of the budget.
	feedChunk = 25
)

// Options configures the Device surface.
type Options struct {
	Contract *Contract
	// ServerVersion is the Shisho release, told only to an app that signed
	// in, as the KOReader plugin is told it.
	ServerVersion string
	DemoMode      bool
	// InstanceID is the server's instance id (pkg/serverinstance).
	InstanceID string
	// Thumbnails is the server's one cover thumbnail cache.
	Thumbnails *covers.ThumbnailCache
	// Books loads a Book with everything its Generated File is built from,
	// and Downloads is the server's one download cache, which builds it.
	Books     *books.Service
	Downloads *downloadcache.Cache
	// Pages serves a CBZ's or PDF's pages, as the web's page route does.
	Pages books.PageImages
}

type handler struct {
	db        *bun.DB
	books     *books.Service
	downloads *downloadcache.Cache
	auth      *auth.Service
	devices   *devices.Service
	feed      *changefeed.Service
	reading   *reading.Service
	bookmarks *bookmarks.Service
	lists     *lists.Service
	contract  *Contract
	opts      Options
	// feedBudget and feedChunk replace the package's defaults in tests; a
	// negative budget ends every page after its first chunk.
	feedBudget time.Duration
	feedChunk  int
	// openCBZ opens a CBZ's archive; tests replace it to watch what
	// happens while one is read.
	openCBZ func(path string) (*zip.ReadCloser, error)
}

func (h *handler) info(c echo.Context) ServerInfo {
	return h.contract.info(requestProtocol(c), h.opts.DemoMode, covers.ThumbnailRenderKey, h.opts.InstanceID)
}

// requireInstance refuses a sync for an account made on another instance
// of the server (HeaderInstance), and tells every sync this one's. An app
// that names no instance, as one from before instance ids, is let through.
func (h *handler) requireInstance(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		c.Response().Header().Set(HeaderInstance, h.opts.InstanceID)
		if named := c.Request().Header.Get(HeaderInstance); named != "" && named != h.opts.InstanceID {
			return errcodes.ServerReplaced()
		}
		return next(c)
	}
}

// requireProtocol refuses an app whose protocol the server doesn't accept.
// It runs after signing in, so only an account's owner learns the server's
// version.
func (h *handler) requireProtocol(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if protocol := requestProtocol(c); !h.contract.accepts(protocol) {
			return h.contract.refuseProtocol(c, protocol, h.opts.ServerVersion)
		}
		return next(c)
	}
}

// recordApp stores the app version, platform, and protocol a signed-in
// request reports on its Device, so the Device list shows what's in use and
// the book page what the Device sees (ADR 0037).
func (h *handler) recordApp(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		device, err := devices.RequireDevice(c)
		if err != nil {
			return err
		}
		version := strings.TrimSpace(c.Request().Header.Get(HeaderAppVersion))
		if runes := []rune(version); len(runes) > 64 {
			version = string(runes[:64])
		}
		if err := h.devices.RecordApp(c.Request().Context(), device, version, requestPlatform(c), requestProtocol(c)); err != nil {
			return err
		}
		return next(c)
	}
}

// requestPlatform is the platform a request's app names, or empty when it
// names none the server knows.
func requestPlatform(c echo.Context) string {
	switch platform := strings.ToLower(strings.TrimSpace(c.Request().Header.Get(HeaderAppPlatform))); platform {
	case devices.AppPlatformIOS, devices.AppPlatformAndroid:
		return platform
	default:
		return ""
	}
}

// server answers what the server accepts and offers. It needs no sign-in
// and accepts any protocol, so an app can learn it's too old or too new.
func (h *handler) server(c echo.Context) error {
	return errors.WithStack(c.JSON(http.StatusOK, h.info(c)))
}

// signIn checks a username and password and gives the installation a
// Shisho app Device's credential (devices.Service.SignInApp says which). A Demo Mode server refuses it before it runs, as
// it refuses every write. The protocol is checked after the password, so
// only the account's owner learns the server's version.
func (h *handler) signIn(c echo.Context) error {
	ctx := c.Request().Context()
	var payload SignInPayload
	if err := c.Bind(&payload); err != nil {
		return errors.WithStack(err)
	}
	user, err := h.auth.Authenticate(ctx, payload.Username, payload.Password)
	// The new password signed in, so it's the password already.
	signedInWithNew := false
	var refused *errcodes.Error
	if payload.NewPassword != nil && errors.As(err, &refused) && refused.HTTPCode == http.StatusUnauthorized {
		// An earlier try can replace the temporary password with no answer
		// reaching the app, as when the response is lost, so the app's
		// retry signs in with the new password it sent, which is the
		// password now.
		replaced, replacedErr := h.auth.Authenticate(ctx, payload.Username, *payload.NewPassword)
		switch {
		case replacedErr == nil && !replaced.MustChangePassword:
			user, err, signedInWithNew = replaced, nil, true
		case replacedErr != nil && !errors.As(replacedErr, &refused):
			return replacedErr
		}
	}
	if err != nil {
		return err
	}
	protocol := requestProtocol(c)
	if !h.contract.accepts(protocol) {
		return h.contract.refuseProtocol(c, protocol, h.opts.ServerVersion)
	}
	// Before any password reset, since the app is no use to a user who
	// can't read Books either way.
	if !user.HasPermission(models.ResourceBooks, models.OperationRead) {
		return errcodes.PermissionDenied(models.ResourceBooks, models.OperationRead)
	}
	// A temporary password signs in only once it's replaced, and a Device
	// made now would outlive the reset. The app replaces it here, with the
	// temporary password as proof, as the web does after signing in.
	switch {
	case payload.NewPassword != nil && !user.MustChangePassword:
		// A new password that's the password already has nothing left to
		// replace, as on a retry like the one above.
		if !signedInWithNew && !auth.CheckPassword(*payload.NewPassword, user.PasswordHash) {
			return errcodes.InvalidState("Your password doesn't need to be changed. Sign in without a new one.")
		}
	case payload.NewPassword != nil:
		if err := h.auth.ReplaceTemporaryPassword(ctx, user, *payload.NewPassword); err != nil {
			return err
		}
	case user.MustChangePassword:
		return errcodes.PasswordResetRequired()
	}
	var earlier []string
	if payload.EarlierCredentials != nil {
		earlier = *payload.EarlierCredentials
	}
	device, err := h.devices.SignInApp(ctx, user.ID, devices.AppDeviceOptions{
		Name:               payload.DeviceName,
		InstallationID:     payload.InstallationID,
		EarlierCredentials: earlier,
		AppVersion:         payload.AppVersion,
		AppPlatform:        requestPlatform(c),
		AppProtocol:        protocol,
	})
	if err != nil {
		return err
	}
	h.nameDeviceOnSessions(ctx, user.ID, payload.InstallationID, device.ID)
	return errors.WithStack(c.JSON(http.StatusOK, SignInResponse{
		Credential:    device.Credential,
		DeviceID:      device.ID,
		DeviceName:    device.Name,
		User:          AppUser{ID: user.ID, Username: user.Username},
		ServerVersion: h.opts.ServerVersion,
		Server:        h.info(c),
	}))
}

// signOut ends the signed-in Device's credential; devices.Service.SignOutApp
// says what becomes of the Device. It accepts any protocol, so an app too
// old for the server can still sign out.
func (h *handler) signOut(c echo.Context) error {
	device, err := devices.RequireDevice(c)
	if err != nil {
		return err
	}
	if err := h.devices.SignOutApp(c.Request().Context(), device); err != nil {
		return err
	}
	return errors.WithStack(c.NoContent(http.StatusNoContent))
}

// changes answers the catalog's changes after a cursor, as the signed-in
// user may see them (ADR 0023).
func (h *handler) changes(c echo.Context) error {
	ctx := c.Request().Context()
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	var query FeedQuery
	if err := c.Bind(&query); err != nil {
		return errors.WithStack(err)
	}
	limit := query.Limit
	if limit == 0 {
		limit = defaultFeedLimit
	}
	if err := h.feed.ExpireIfDue(ctx); err != nil {
		return err
	}

	var resp FeedResponse
	reads := newFileReads(h.cbzOpener(), query.WithoutPages)
	err = h.feed.Read(ctx, func(ctx context.Context, tx bun.Tx) error {
		access, err := h.feed.Access(ctx, tx, user)
		if err != nil {
			return err
		}
		var page *changefeed.Page
		behind := []int{}
		if query.LibraryID > 0 || query.ListID > 0 {
			scope := changefeed.Scope{LibraryID: query.LibraryID, ListID: query.ListID}
			page, err = h.feed.ScopedPage(ctx, tx, access, scope, query.Cursor, limit)
		} else {
			page, err = h.feed.Page(ctx, tx, user, query.Cursor, query.ExpiredThrough, limit)
			if err == nil {
				behind, err = h.feed.Behind(ctx, tx, access.LibraryIDs, query.Cursor)
			}
		}
		if errors.Is(err, changefeed.ErrOutOfReach) {
			if query.LibraryID > 0 {
				return errcodes.NotFound("Library")
			}
			return errcodes.NotFound("List")
		}
		if err != nil {
			return err
		}
		entries, built, err := h.buildWithin(ctx, tx, user, page.Entries, reads, requestProtocol(c))
		if err != nil {
			return err
		}
		if built < len(page.Entries) {
			page.Cursor = page.Entries[built-1].Seq
			page.HasMore = true
		}
		resp = FeedResponse{
			Entries: entries, Cursor: page.Cursor, HasMore: page.HasMore,
			StartOver: page.StartOver, ExpiredThrough: page.ExpiredThrough,
			Access: FeedAccess{LibraryIDs: access.LibraryIDs, ListIDs: access.ListIDs, BehindLibraryIDs: behind},
		}
		if resp.DefaultLibraryID, err = defaultLibrary(ctx, tx, user.ID, access.LibraryIDs); err != nil {
			return err
		}
		if query.LibraryID == 0 && query.ListID == 0 {
			// Counted from where the page ended, which a slow page moves
			// back. The last page has nothing after it to count.
			remaining := 0
			if page.HasMore {
				if remaining, err = h.feed.Remaining(ctx, tx, user, page.Cursor); err != nil {
					return err
				}
			}
			resp.Remaining = &remaining
		}
		return nil
	})
	if err != nil {
		return err
	}
	// Files are read now the database is free for other requests. Reading
	// that outlasts the page's budget ends the page at the last entry it
	// finished.
	// The budget starts now, so time spent waiting for the connection
	// doesn't shrink the page.
	budget, _ := h.pageBudget()
	whole, err := reads.fill(ctx, resp.Entries, time.Now().Add(budget))
	if err != nil {
		return err
	}
	if dropped := len(resp.Entries) - whole; dropped > 0 {
		resp.Cursor = resp.Entries[whole-1].Seq
		resp.Entries = resp.Entries[:whole]
		resp.HasMore = true
		if resp.Remaining != nil {
			remaining := *resp.Remaining + dropped
			resp.Remaining = &remaining
		}
	}
	return errors.WithStack(c.JSON(http.StatusOK, resp))
}

// cover serves a Book's cover, resized when the app asks for a size. A
// URL keyed with the Book's cover version is cached as immutable. A Book
// outside the user's Libraries is a 404, never a 403, so its id reveals
// nothing.
func (h *handler) cover(c echo.Context) error {
	ctx := c.Request().Context()
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	id, err := httputil.ParamID(c, "id", "Cover")
	if err != nil {
		return err
	}
	book := new(models.Book)
	err = h.db.NewSelect().Model(book).Relation("Library").Relation("Files").Where("b.id = ?", id).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return errcodes.NotFound("Cover")
	}
	if err != nil {
		return errors.WithStack(err)
	}
	if !user.HasLibraryAccess(book.LibraryID) {
		return errcodes.NotFound("Cover")
	}
	aspect := ""
	if book.Library != nil {
		aspect = book.Library.CoverAspectRatio
	}
	cacheControl := covers.CacheControlNoCache
	if c.QueryParam("v") != "" {
		cacheControl = covers.CacheControlImmutable
	}
	return covers.ServeBookCover(c, book.Files, aspect, cacheControl, "Cover", h.opts.Thumbnails)
}

// defaultLibrary is the Library the user opens on, when it's one of
// libraries, the ones they can access.
func defaultLibrary(ctx context.Context, tx bun.IDB, userID int, libraries []int) (*int, error) {
	var id sql.NullInt64
	err := tx.NewSelect().Table("user_settings").Column("default_library_id").Where("user_id = ?", userID).Scan(ctx, &id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, errors.WithStack(err)
	}
	if !id.Valid || !slices.Contains(libraries, int(id.Int64)) {
		return nil, nil
	}
	libraryID := int(id.Int64)
	return &libraryID, nil
}

// cbzOpener opens CBZ archives: zip.OpenReader, or what a test replaced it
// with.
func (h *handler) cbzOpener() func(path string) (*zip.ReadCloser, error) {
	if h.openCBZ != nil {
		return h.openCBZ
	}
	return zip.OpenReader
}

// pageBudget is how long a feed page may take to build, and how many
// entries are built between checks of it.
func (h *handler) pageBudget() (time.Duration, int) {
	budget, chunk := feedBudget, feedChunk
	if h.feedBudget != 0 {
		budget = h.feedBudget
	}
	if h.feedChunk > 0 {
		chunk = h.feedChunk
	}
	return budget, chunk
}

// buildWithin builds the documents of entries, for an app speaking
// protocol, a chunk at a time, stopping after the chunk that runs past the
// budget. It returns how many entries it built, always at least the first
// chunk, so every page moves the cursor.
func (h *handler) buildWithin(ctx context.Context, tx bun.IDB, user *models.User, entries []*changefeed.Entry, reads *fileReads, protocol int) ([]FeedEntry, int, error) {
	budget, chunk := h.pageBudget()
	start := time.Now()
	out := make([]FeedEntry, 0, len(entries))
	for i := 0; i < len(entries); i += chunk {
		if i > 0 && time.Since(start) > budget {
			return out, i, nil
		}
		part, err := buildEntries(ctx, tx, user, entries[i:min(i+chunk, len(entries))], reads, protocol)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, part...)
	}
	return out, len(entries), nil
}
