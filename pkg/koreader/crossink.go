package koreader

import (
	"context"
	"database/sql"
	"net/http"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/uptrace/bun"
)

// CrossInk 2.1.0 extends the sync server with reading stats, under the
// same sign-in, at /api/v1 below the sync server's URL. Authenticate checks
// for them with GET stats/summary, and a reader with Reading Stats on then
// sends its measured sessions and each book's counters. Every other reader
// gets a 404 from these routes, which CrossInk and CrossPoint take for a
// server that syncs positions only.
const (
	// crossInkBodyLimit bounds a stats request. CrossInk builds each one in
	// a 1,536-byte buffer.
	crossInkBodyLimit = "16K"
	// crossInkMaxSession is the longest span CrossInk gives one session.
	crossInkMaxSession = 7 * 24 * time.Hour
	// crossInkMaxClockAhead is how far after it arrived a session can end
	// and still be taken in, moved back to end on arrival, as from a reader
	// whose clock runs fast. One further ahead is a clock set wrong.
	crossInkMaxClockAhead = 24 * time.Hour
)

// crossInkEpoch is the earliest time CrossInk dates anything.
var crossInkEpoch = time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC)

// requireCrossInk answers 404 for a Device that isn't a CrossInk, so its
// reader takes the server for one without reading stats.
func requireCrossInk(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		device, err := devices.RequireDevice(c)
		if err != nil {
			return err
		}
		if device.DeviceType != devices.DeviceTypeCrossInk {
			return errors.WithStack(c.NoContent(http.StatusNotFound))
		}
		// A later CrossInk may add fields, which mustn't refuse its uploads.
		c.Set("disallow_unknown_fields", false) //nolint:forbidigo // A binder option, not auth state.
		return next(c)
	}
}

// crossInkSummary answers the reader's check for reading stats with the
// Device's Reading Sessions in Shisho.
func (h *handler) crossInkSummary(c echo.Context) error {
	ctx := c.Request().Context()
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	device, err := devices.RequireDevice(c)
	if err != nil {
		return err
	}
	response, err := h.crossInk.summary(ctx, user.ID, device.ID)
	if err != nil {
		return err
	}
	return errors.WithStack(c.JSON(http.StatusOK, response))
}

// crossInkSessions takes in measured sessions. Each is acknowledged once
// it's stored, or once Shisho has decided not to keep it: one for a book
// the Device doesn't reach, one dated by a clock far ahead, a repeat, or a
// checkpoint naming another book than the session it extends. CrossInk
// keeps a session until it's acknowledged and sends nothing after it
// meanwhile, so refusing one would hold back all the rest.
func (h *handler) crossInkSessions(c echo.Context) error {
	ctx := c.Request().Context()
	now := time.Now()
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	device, err := devices.RequireDevice(c)
	if err != nil {
		return err
	}
	var payload CrossInkSessionsPayload
	if err := c.Bind(&payload); err != nil {
		return errors.WithStack(err)
	}
	accepted := make([]string, 0, len(payload.Items))
	ignored := 0
	for _, item := range payload.Items {
		kept, err := h.crossInk.recordSession(ctx, user, device, item, now)
		if err != nil {
			return err
		}
		if !kept {
			ignored++
		}
		accepted = append(accepted, item.SessionID)
	}
	if ignored > 0 {
		logger.FromContext(ctx).Info("crossink sessions not recorded", logger.Data{"device_id": device.ID, "sessions": ignored})
	}
	return errors.WithStack(c.JSON(http.StatusOK, CrossInkSessionsResponse{Until: now.Unix(), AcceptedSessionIDs: accepted}))
}

// crossInkBookCounters takes in each book's counters, for a finish the
// reader recorded (crossInkStore.observeBook), and acknowledges them all
// once stored.
func (h *handler) crossInkBookCounters(c echo.Context) error {
	ctx := c.Request().Context()
	now := time.Now()
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	device, err := devices.RequireDevice(c)
	if err != nil {
		return err
	}
	var payload CrossInkBookCountersPayload
	if err := c.Bind(&payload); err != nil {
		return errors.WithStack(err)
	}
	for _, item := range payload.Items {
		if err := h.crossInk.observeBook(ctx, user, device, item, now); err != nil {
			return err
		}
	}
	return errors.WithStack(c.JSON(http.StatusOK, CrossInkCountersResponse{
		Until: now.Unix(), CounterIDs: 1, Accepted: len(payload.Items),
	}))
}

// crossInkGlobalCounters acknowledges the reader's all-time and daily
// totals, which CrossInk sends before its sessions and needs acknowledged
// to go on. Shisho keeps none of them: they add up the same time as the
// sessions, and a day's total can't say which book it was.
func (h *handler) crossInkGlobalCounters(c echo.Context) error {
	var payload CrossInkGlobalCountersPayload
	if err := c.Bind(&payload); err != nil {
		return errors.WithStack(err)
	}
	return errors.WithStack(c.JSON(http.StatusOK, CrossInkCountersResponse{
		Until: time.Now().Unix(), CounterIDs: 1, AcceptedDaily: len(payload.Daily),
	}))
}

// crossInkDocuments acknowledges the details CrossInk sends of a book it
// finished. CrossInk counts a refusal as a failed sync, and Shisho needs
// none of them: it knows its books by their document.
func (h *handler) crossInkDocuments(c echo.Context) error {
	var payload CrossInkDocumentsPayload
	if err := c.Bind(&payload); err != nil {
		return errors.WithStack(err)
	}
	return errors.WithStack(c.JSON(http.StatusOK, CrossInkDocumentsResponse{Until: time.Now().Unix(), Accepted: len(payload.Items)}))
}

// crossInkBookCounter is the latest counters a Device sent for a book that
// weren't stale. Completed is whether the reader had the book marked
// finished, as far as a finish can be told from it (observeBook), and
// FinishSeenDay the day of the last finish Shisho saw it make, applied or
// not, under any CounterID, and UnfinishedAt when Shisho took in the
// reader's Mark as Unfinished of it. Version counts the writes of the row
// (saveObservation).
type crossInkBookCounter struct {
	bun.BaseModel `bun:"table:crossink_book_counters,alias:cibc"`

	DeviceID      string     `bun:"device_id,pk"`
	Document      string     `bun:"document,pk"`
	CounterID     string     `bun:"counter_id,notnull"`
	Sessions      int        `bun:"sessions,notnull"`
	Seconds       int        `bun:"seconds,notnull"`
	Pages         int        `bun:"pages,notnull"`
	Completed     bool       `bun:"completed,notnull"`
	FinishSeenDay *string    `bun:"finish_seen_day"`
	UnfinishedAt  *time.Time `bun:"unfinished_at"`
	ObservedAt    time.Time  `bun:"observed_at,notnull"`
	Version       int        `bun:"version,notnull"`
}

// crossInkStore records what CrossInk's stats sync sends.
type crossInkStore struct {
	db      *bun.DB
	reading *reading.Service
	docs    *Documents
}

// summary is deviceID's Reading Sessions of userID's, measured and
// estimated, each as a count and seconds.
func (s *crossInkStore) summary(ctx context.Context, userID int, deviceID string) (CrossInkSummaryResponse, error) {
	var totals []struct {
		Measured bool `bun:"measured"`
		Count    int  `bun:"count"`
		Seconds  int  `bun:"seconds"`
	}
	err := s.db.NewSelect().
		Model((*models.ReadingSession)(nil)).
		ColumnExpr("rs.measured AS measured, COUNT(*) AS count, COALESCE(SUM(rs.duration), 0) AS seconds").
		Where("rs.user_id = ? AND rs.source_device_id = ?", userID, deviceID).
		Group("rs.measured").
		Scan(ctx, &totals)
	response := CrossInkSummaryResponse{}
	for _, total := range totals {
		if total.Measured {
			response.MeasuredSessions, response.MeasuredSeconds = total.Count, total.Seconds
		} else {
			response.EstimatedSessions, response.EstimatedSeconds = total.Count, total.Seconds
		}
	}
	return response, errors.WithStack(err)
}

// recordSession takes in one measured session from device, arriving at now,
// dated when the reader says it ran, as part of its sitting
// (reading.Service.RecordSessionPiece), and reports whether it kept it. It's
// kept only in a File the Device reaches, and only when the reader could
// have sent it.
func (s *crossInkStore) recordSession(ctx context.Context, user *models.User, device *devices.Device, item CrossInkSessionPayload, now time.Time) (bool, error) {
	started, ended, ok := crossInkSessionTimes(item, now)
	if !ok {
		return false, nil
	}
	file, err := s.docs.Resolve(ctx, user, device, item.Document)
	if err != nil || file == nil {
		return false, err
	}
	startPercentage, endPercentage, err := s.sessionPercentages(ctx, user.ID, file.FileID, item)
	if err != nil {
		return false, err
	}
	return s.reading.RecordSessionPiece(ctx, user.ID, file.FileID, &models.CrossInkSession{
		DeviceID:        device.ID,
		SessionID:       item.SessionID,
		Document:        item.Document,
		StartedAt:       started,
		EndedAt:         ended,
		Seconds:         item.Seconds,
		StartPercentage: startPercentage,
		EndPercentage:   endPercentage,
		CreatedAt:       now,
	})
}

// crossInkSessionTimes is when item ran, or false when its times can't be
// right, or it counts more seconds than it spans, which CrossInk never
// sends. CrossInk dates a session in UTC from its own clock. A session
// ending after it arrived is moved back to end on arrival, as the most its
// reader's clock can have run fast by, unless it's ahead by more than
// crossInkMaxClockAhead. One from before the Device existed is kept:
// CrossInk journals every session while it tracks reading stats, until a
// server acknowledges it, so its first sync with Shisho sends the reading
// it did before.
func crossInkSessionTimes(item CrossInkSessionPayload, now time.Time) (time.Time, time.Time, bool) {
	started, ended := time.Unix(item.StartedAt, 0).UTC(), time.Unix(item.EndedAt, 0).UTC()
	if item.Seconds <= 0 || started.Before(crossInkEpoch) || ended.Before(started) || ended.Sub(started) > crossInkMaxSession ||
		int64(item.Seconds) > item.EndedAt-item.StartedAt {
		return time.Time{}, time.Time{}, false
	}
	if ahead := ended.Sub(now); ahead > 0 {
		if ahead > crossInkMaxClockAhead {
			return time.Time{}, time.Time{}, false
		}
		started, ended = started.Add(-ahead), ended.Add(-ahead)
	}
	return started, ended, true
}

// sessionPercentages is how far through the book item started and ended.
// CrossInk leaves out one it doesn't know, which takes the other, or with
// neither known the File's Reading Position, where the reader's sync left
// it. One outside the book is taken as unknown.
func (s *crossInkStore) sessionPercentages(ctx context.Context, userID, fileID int, item CrossInkSessionPayload) (float64, float64, error) {
	known := func(permille *int) *int {
		if permille == nil || *permille < 0 || *permille > 1000 {
			return nil
		}
		return permille
	}
	start, end := known(item.StartProgressPermille), known(item.EndProgressPermille)
	switch {
	case start != nil && end != nil:
		return float64(*start) / 1000, float64(*end) / 1000, nil
	case start != nil:
		return float64(*start) / 1000, float64(*start) / 1000, nil
	case end != nil:
		return float64(*end) / 1000, float64(*end) / 1000, nil
	}
	position, err := s.reading.RetrievePosition(ctx, userID, fileID)
	if err != nil || position == nil {
		return 0, 0, err
	}
	return position.Percentage, position.Percentage, nil
}

// observeBook takes in one book's counters from device, arriving at now.
// Counters only grow until a reset gives them a new CounterID, so a
// snapshot with less than the last one under the same id is stale and
// changes nothing. Otherwise it's kept, and when the last one had the book
// not finished and this one has it finished on a day, the reader's Mark as
// Finished, it finishes the Read-through underway on that day
// (reading.Service.FinishUnderway), without moving the Reading Position.
//
// Nothing else finishes a book: a first snapshot, or the first after a
// reset, can't say when the book was marked finished, and a snapshot with
// no date waits for the one with it, which CrossInk sends straight after.
// A finish Shisho has seen before, on the same day, applied or not and
// under any CounterID, isn't applied unless the reader took it back since,
// so an old snapshot replayed after a reread began leaves the reread
// underway. A snapshot going back to not finished, still dated by the
// finish it takes back, the reader's Mark as Unfinished, makes a Book Read
// in Shisho a reread from the day it arrives (reading.Service.Unfinish), as
// choosing Reading in KOReader does. One not finished with no date, or
// another, is from before the finish, which stands. A book the Device
// doesn't reach stores nothing.
//
// A request that stored the book's counters while this one decided makes it
// decide again from them.
func (s *crossInkStore) observeBook(ctx context.Context, user *models.User, device *devices.Device, item CrossInkBookCounterPayload, now time.Time) error {
	file, err := s.docs.Resolve(ctx, user, device, item.Document)
	if err != nil || file == nil {
		return err
	}
	for range 3 {
		err = s.decideBook(ctx, user, file.FileID, device, item, now)
		if !errors.Is(err, errStaleCounters) {
			return err
		}
	}
	return err
}

// decideBook is observeBook from the book's counters as stored now, or
// errStaleCounters when another request stored them before it did.
func (s *crossInkStore) decideBook(ctx context.Context, user *models.User, fileID int, device *devices.Device, item CrossInkBookCounterPayload, now time.Time) error {
	prior := &crossInkBookCounter{}
	err := s.db.NewSelect().Model(prior).Where("cibc.device_id = ? AND cibc.document = ?", device.ID, item.Document).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		prior = nil
	} else if err != nil {
		return errors.WithStack(err)
	}
	same := prior != nil && prior.CounterID == item.CounterID
	if same && (item.Seconds < prior.Seconds || item.Sessions < prior.Sessions || item.Pages < prior.Pages) {
		return nil
	}
	loc, err := s.reading.Location(ctx, user.ID)
	if err != nil {
		return err
	}
	day := crossInkDay(item.FinishedDate, now.In(loc))

	observed := &crossInkBookCounter{
		DeviceID: device.ID, Document: item.Document, CounterID: item.CounterID,
		Sessions: item.Sessions, Seconds: item.Seconds, Pages: item.Pages,
		Completed: item.Completed, ObservedAt: now,
	}
	if prior != nil {
		observed.FinishSeenDay = prior.FinishSeenDay
		observed.UnfinishedAt = prior.UnfinishedAt
		observed.Version = prior.Version + 1
	}
	// CrossInk keeps the date of a finish it takes back, so a snapshot not
	// finished but dated by the last finish seen is Mark as Unfinished, and
	// one with no date or another is from before that finish, which stands.
	unmarked := !item.Completed && day != nil && prior != nil && prior.FinishSeenDay != nil && *prior.FinishSeenDay == *day
	switch {
	case same && item.Completed && day == nil:
		// Finished with no date yet says nothing of when, so the last
		// snapshot stands until the dated one comes.
		observed.Completed = prior.Completed
	case same && !item.Completed && prior.Completed && !unmarked:
		observed.Completed = true
	}
	// A finish the reader took back and made again is new, even on the
	// same day.
	finish := same && item.Completed && day != nil && !prior.Completed &&
		(prior.FinishSeenDay == nil || *prior.FinishSeenDay != *day || prior.UnfinishedAt != nil)
	if item.Completed && day != nil {
		observed.FinishSeenDay = day
		observed.UnfinishedAt = nil
	}
	unfinish := same && prior.Completed && unmarked
	if unfinish {
		observed.UnfinishedAt = &now
	}
	save := func(ctx context.Context, db bun.IDB) error {
		saved, err := s.saveObservation(ctx, db, observed)
		if err == nil && !saved {
			return errStaleCounters
		}
		return err
	}
	claim := func(ctx context.Context, tx bun.Tx) error { return save(ctx, tx) }
	switch {
	case finish:
		finish := reading.DeviceFinish{UserID: user.ID, FileID: fileID, Day: *day, Claim: claim}
		if prior.UnfinishedAt != nil {
			// Made again after Shisho took in its Mark as Unfinished, so
			// what ended before then is no finish since.
			finish.After = *prior.UnfinishedAt
		}
		err = s.reading.FinishUnderway(ctx, finish)
	case unfinish:
		today := now.In(loc).Format(time.DateOnly)
		err = s.reading.Unfinish(ctx, reading.DeviceUnfinish{UserID: user.ID, FileID: fileID, Day: today, Claim: claim})
	default:
		return save(ctx, s.db)
	}
	if errors.Is(err, reading.ErrFileNotFound) {
		return nil
	}
	return err
}

// errStaleCounters is counters another request stored while one was being
// decided from the ones before them.
var errStaleCounters = errors.New("crossink counters went stale")

// saveObservation stores observed in place of the book's counters it was
// decided from, the ones whose Version is one less, or none for Version 0,
// and reports whether it did: not when another request stored them first.
func (s *crossInkStore) saveObservation(ctx context.Context, db bun.IDB, observed *crossInkBookCounter) (bool, error) {
	result, err := db.NewInsert().Model(observed).
		On("CONFLICT (device_id, document) DO UPDATE").
		Set("counter_id = EXCLUDED.counter_id").
		Set("sessions = EXCLUDED.sessions").
		Set("seconds = EXCLUDED.seconds").
		Set("pages = EXCLUDED.pages").
		Set("completed = EXCLUDED.completed").
		Set("finish_seen_day = EXCLUDED.finish_seen_day").
		Set("unfinished_at = EXCLUDED.unfinished_at").
		Set("observed_at = EXCLUDED.observed_at").
		Set("version = EXCLUDED.version").
		Where("version = EXCLUDED.version - 1").
		Exec(ctx)
	if err != nil {
		return false, errors.WithStack(err)
	}
	rows, err := result.RowsAffected()
	return rows > 0, errors.WithStack(err)
}

// crossInkDay is the calendar day CrossInk's date names, midnight UTC of
// it in Unix seconds, or nil for no date: 0, or one that can't be right,
// before 2000 or after the user's tomorrow, the furthest ahead another time
// zone's day can be. It's the reader's own day, so no time zone applies.
func crossInkDay(date int64, today time.Time) *string {
	if date <= 0 {
		return nil
	}
	at := time.Unix(date, 0).UTC()
	latest := time.Date(today.Year(), today.Month(), today.Day()+1, 0, 0, 0, 0, time.UTC)
	if at.Before(crossInkEpoch) || at.After(latest) {
		return nil
	}
	day := at.Format(time.DateOnly)
	return &day
}

// crossInkMeasured reports whether deviceID measures its reading of
// document, the copy of fileID, between syncs, so a sitting from start to
// end needs no estimate: its stats sync sent the document's counters at or
// after since, as CrossInk does for a book on each sync with its Reading
// Stats on, or it already sent a measured session in the File overlapping
// the sitting.
func crossInkMeasured(ctx context.Context, db bun.IDB, deviceID, document string, fileID int, since, start, end time.Time) (bool, error) {
	counted, err := db.NewSelect().Model((*crossInkBookCounter)(nil)).
		Where("cibc.device_id = ? AND cibc.document = ? AND cibc.observed_at >= ?", deviceID, document, since).
		Exists(ctx)
	if err != nil || counted {
		return counted, errors.WithStack(err)
	}
	overlapped, err := db.NewSelect().Model((*models.ReadingSession)(nil)).
		Where("rs.source_device_id = ? AND rs.file_id = ? AND rs.measured", deviceID, fileID).
		Where("rs.started_at < ? AND rs.ended_at > ?", end, start).
		Exists(ctx)
	return overlapped, errors.WithStack(err)
}
