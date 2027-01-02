package koreader

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// The stats requests in these tests are CrossInk 2.1.0's, as its
// StatsUploadPayload and ReadingSyncUpload format them, kept in
// testdata/firmware with a made-up hardware address and ids.

// sendStats replays req from device with each of items in place of the
// fixture's one item, changed by the fields given, and "DOCUMENT" replaced
// with document.
func (f *syncFixture) sendStats(device *devices.Device, req firmwareRequest, document string, items ...map[string]any) *httptest.ResponseRecorder {
	f.t.Helper()
	body := ""
	if len(req.Body) > 0 {
		var fields map[string]any
		require.NoError(f.t, json.Unmarshal([]byte(strings.ReplaceAll(string(req.Body), "DOCUMENT", document)), &fields))
		if len(items) > 0 {
			base := fields["items"].([]any)[0].(map[string]any)
			list := make([]any, 0, len(items))
			for _, changes := range items {
				item := map[string]any{}
				for k, v := range base {
					item[k] = v
				}
				for k, v := range changes {
					item[k] = v
				}
				list = append(list, item)
			}
			fields["items"] = list
		}
		raw, err := json.Marshal(fields)
		require.NoError(f.t, err)
		body = string(raw)
	}
	r := httptest.NewRequest(req.Method, req.Path, strings.NewReader(body))
	for name, value := range req.Headers {
		r.Header.Set(name, value)
	}
	r.Header.Set("x-auth-user", f.user.Username)
	r.Header.Set("x-auth-key", md5Hex(device.Credential))
	rec := httptest.NewRecorder()
	f.e.ServeHTTP(rec, r)
	return rec
}

func (f *syncFixture) addCrossInk(name string) *devices.Device {
	f.t.Helper()
	return f.addDevice(name, devices.DeviceTypeCrossInk)
}

// session is one session item, with id, started at started and lasting
// seconds, with its span the same.
func session(id string, started time.Time, seconds int) map[string]any {
	return map[string]any{
		"session_id": id, "started_at": started.Unix(), "ended_at": started.Unix() + int64(seconds), "seconds": seconds,
	}
}

func sessionID(n int) string { return fmt.Sprintf("%032x", n) }

// sendSessions sends each session in its own request, as CrossInk does,
// and checks each acknowledgment names it.
func (f *syncFixture) sendSessions(device *devices.Device, document string, items ...map[string]any) {
	f.t.Helper()
	req := loadFirmwareRequest(f.t, "crossink-2.1.0-stats-session")
	for _, item := range items {
		rec := f.sendStats(device, req, document, item)
		require.Equal(f.t, http.StatusOK, rec.Code, rec.Body.String())
		var ack CrossInkSessionsResponse
		require.NoError(f.t, json.Unmarshal(rec.Body.Bytes(), &ack))
		assert.Equal(f.t, []string{item["session_id"].(string)}, ack.AcceptedSessionIDs)
		assert.Positive(f.t, ack.Until)
	}
}

// sendCounters sends a book's counters and checks the acknowledgment
// CrossInk requires of them.
func (f *syncFixture) sendCounters(device *devices.Device, document string, changes map[string]any) {
	f.t.Helper()
	rec := f.sendStats(device, loadFirmwareRequest(f.t, "crossink-2.1.0-stats-books"), document, changes)
	require.Equal(f.t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(f.t, fmt.Sprintf(`{"until":%d,"counter_ids":1,"accepted":1}`, untilOf(f.t, rec)), rec.Body.String())
}

func untilOf(t *testing.T, rec *httptest.ResponseRecorder) int64 {
	t.Helper()
	var ack struct {
		Until int64 `json:"until"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &ack))
	require.InDelta(t, time.Now().Unix(), ack.Until, 5)
	return ack.Until
}

func (f *syncFixture) measured(file *models.File) (int, int) {
	f.t.Helper()
	count, seconds := 0, 0
	for _, s := range f.sessions(file) {
		if s.Measured {
			count++
			seconds += s.Duration
		}
	}
	return count, seconds
}

// finishedDate is midnight UTC of day, as CrossInk dates a finish.
func finishedDate(day string) int64 {
	at, err := time.Parse(time.DateOnly, day)
	if err != nil {
		panic(err)
	}
	return at.Unix()
}

func (f *syncFixture) readThroughs(file *models.File) []*models.ReadThrough {
	f.t.Helper()
	var rts []*models.ReadThrough
	err := f.db.NewSelect().Model(&rts).Where("rt.user_id = ? AND rt.book_id = ?", f.user.ID, file.BookID).OrderExpr("rt.id").Scan(f.ctx)
	require.NoError(f.t, err)
	return rts
}

// Authenticate's check finds reading stats on a CrossInk Device only. A
// CrossPoint or KOReader Device gets a 404, which both firmwares read as a
// server that syncs positions only, and a wrong password the protocol's 401.
func TestCrossInk_SummaryHandshake(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	summary := loadFirmwareRequest(t, "crossink-2.1.0-stats-summary")

	rec := f.sendStats(x4, summary, epubHash)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	// CrossInk takes any JSON object, and nothing else, for the stats API.
	assert.True(t, strings.HasPrefix(rec.Body.String(), "{"), rec.Body.String())
	assert.JSONEq(t, `{"measured_sessions":0,"measured_seconds":0,"estimated_sessions":0,"estimated_seconds":0}`, rec.Body.String())

	for _, other := range []*devices.Device{f.addCrossPoint("A4"), f.device} {
		rec := f.sendStats(other, summary, epubHash)
		assert.Equal(t, http.StatusNotFound, rec.Code, other.DeviceType)
		for _, name := range []string{"crossink-2.1.0-stats-session", "crossink-2.1.0-stats-books", "crossink-2.1.0-stats-global"} {
			assert.Equal(t, http.StatusNotFound, f.sendStats(other, loadFirmwareRequest(t, name), epubHash).Code, name)
		}
	}

	x4.Credential = "wrong"
	assert.Equal(t, http.StatusUnauthorized, f.sendStats(x4, summary, epubHash).Code)
}

// The counters CrossInk requires before its sessions are acknowledged as
// it checks them, and kept nowhere.
func TestCrossInk_CountersAndDocumentsAcknowledged(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")

	rec := f.sendStats(x4, loadFirmwareRequest(t, "crossink-2.1.0-stats-global"), epubHash)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, fmt.Sprintf(`{"until":%d,"counter_ids":1,"accepted_daily":1}`, untilOf(t, rec)), rec.Body.String())

	rec = f.sendStats(x4, loadFirmwareRequest(t, "crossink-2.1.0-documents"), epubHash)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, fmt.Sprintf(`{"until":%d,"accepted":1}`, untilOf(t, rec)), rec.Body.String())

	// A request far larger than CrossInk's is refused before it's read.
	big := strings.Repeat("a", 20<<10)
	rec = f.sendStats(x4, loadFirmwareRequest(t, "crossink-2.1.0-documents"), epubHash, map[string]any{"title": big})
	assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
	assert.Less(t, len(rec.Body.String()), 256, "CrossInk reads at most 255 bytes of a reply")
}

// The two samples, a minute and 37 seconds apart by a sleep, make two
// measured sessions, whatever order they come in and however often, even
// though the book's counters count one session. Neither moves the place.
func TestCrossInk_SessionsCountOnceInAnyOrder(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addHandoffEPUB()
	require.Equal(t, http.StatusOK, f.sendFirmware(x4, loadFirmwareRequest(t, "crossink-2.1.0-push"), epubHash, betaXPointer, 0.26).Code)
	start := time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	first := session(sessionID(1), start, 60)
	second := session(sessionID(2), start.Add(20*time.Minute), 37)

	for range 2 {
		f.sendSessions(x4, epubHash, second, first)
	}
	f.sendCounters(x4, epubHash, map[string]any{"sessions": 1, "seconds": 97})

	sessions := f.sessions(file)
	require.Len(t, sessions, 2)
	for _, s := range sessions {
		assert.True(t, s.Measured)
		assert.Equal(t, models.ReadingSourceCrossInk, s.Source)
		assert.Equal(t, x4.ID, *s.SourceDeviceID)
	}
	assert.Equal(t, 60, sessions[1].Duration)
	assert.True(t, start.Equal(sessions[1].StartedAt))
	assert.Equal(t, 37, sessions[0].Duration)
	assert.InDelta(t, 0.260, sessions[0].StartPercentage, 0.0001)

	position, err := f.reading.RetrievePosition(f.ctx, f.user.ID, file.ID)
	require.NoError(t, err)
	assert.InDelta(t, 0.26, position.Percentage, 0.0001)

	rec := f.sendStats(x4, loadFirmwareRequest(t, "crossink-2.1.0-stats-summary"), epubHash)
	assert.JSONEq(t, `{"measured_sessions":2,"measured_seconds":97,"estimated_sessions":0,"estimated_seconds":0}`, rec.Body.String())
}

// The A4's four sessions add up to 124 seconds, which is what counts, not
// the 148 its counters show.
func TestCrossInk_CountersAddNoTime(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addHandoffEPUB()
	start := time.Now().Add(-3 * time.Hour).Truncate(time.Second)
	f.sendCounters(x4, epubHash, map[string]any{"sessions": 1, "seconds": 148})
	f.sendSessions(x4, epubHash,
		session(sessionID(1), start, 41),
		session(sessionID(2), start.Add(15*time.Minute), 30),
		session(sessionID(3), start.Add(30*time.Minute), 28),
		session(sessionID(4), start.Add(45*time.Minute), 25),
	)
	f.sendCounters(x4, epubHash, map[string]any{"sessions": 1, "seconds": 148})

	count, seconds := f.measured(file)
	assert.Equal(t, 4, count)
	assert.Equal(t, 124, seconds)
}

// CrossInk checkpoints a session still running under its id with more
// time. A later checkpoint extends it, an earlier one arriving late changes
// nothing, and one the user deleted stays deleted.
func TestCrossInk_SessionCheckpoints(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addHandoffEPUB()
	start := time.Now().Add(-time.Hour).Truncate(time.Second)

	f.sendSessions(x4, epubHash, session(sessionID(1), start, 300), session(sessionID(1), start, 420), session(sessionID(1), start, 300))
	sessions := f.sessions(file)
	require.Len(t, sessions, 1)
	assert.Equal(t, 420, sessions[0].Duration)
	assert.True(t, start.Add(420*time.Second).Equal(sessions[0].EndedAt))

	_, err := f.reading.DeleteSession(f.ctx, f.user.ID, sessions[0].ID)
	require.NoError(t, err)
	f.sendSessions(x4, epubHash, session(sessionID(1), start, 600))
	assert.Empty(t, f.sessions(file))
}

// A session's id is the reader's own, so another Device sending the same
// one is another session.
func TestCrossInk_SessionIdsAreEachDevices(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4, a4 := f.addCrossInk("X4"), f.addCrossInk("A4")
	file := f.addHandoffEPUB()
	start := time.Now().Add(-time.Hour).Truncate(time.Second)

	f.sendSessions(x4, epubHash, session(sessionID(1), start, 60))
	f.sendSessions(a4, epubHash, session(sessionID(1), start.Add(5*time.Minute), 60))

	sessions := f.sessions(file)
	require.Len(t, sessions, 2)
	assert.Equal(t, x4.ID, *sessions[0].SourceDeviceID)
	assert.Equal(t, a4.ID, *sessions[1].SourceDeviceID)
}

// A session or counters for a book outside the Device's reach, or one
// Shisho doesn't have, are acknowledged, so the reader's queue moves on, and
// store nothing, not even the session's id.
func TestCrossInk_NothingStoredOutsideTheDevicesReach(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addHandoffEPUB()
	other := f.addLibrary("Other")
	_, err := f.db.NewUpdate().Model((*devices.Device)(nil)).
		Set("scope_type = 'library'").Set("scope_library_id = ?", other.ID).
		Where("id = ?", x4.ID).Exec(f.ctx)
	require.NoError(t, err)
	start := time.Now().Add(-time.Hour).Truncate(time.Second)

	for _, document := range []string{epubHash, "00000000000000000000000000000000"} {
		f.sendSessions(x4, document, session(sessionID(1), start, 60))
		f.sendCounters(x4, document, map[string]any{"completed": true, "finished_date": finishedDate(time.Now().Format(time.DateOnly))})
	}

	assert.Empty(t, f.sessions(file))
	for _, table := range []string{"crossink_sessions", "crossink_book_counters"} {
		count, err := f.db.NewSelect().Table(table).Count(f.ctx)
		require.NoError(t, err)
		assert.Zero(t, count, table)
	}
}

// CrossInk dates sessions by its own clock. One ending after it arrived is
// moved back to end then, one from a clock days ahead is left out, and its
// time zone isn't needed. One from before the Device existed is kept: the
// reader journals its reading until a server acknowledges it, so its first
// sync sends the reading done before it.
func TestCrossInk_SessionClock(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addHandoffEPUB()
	now := time.Now().Truncate(time.Second)

	ahead := session(sessionID(1), now.Add(10*time.Minute), 60)
	farAhead := session(sessionID(2), now.Add(48*time.Hour), 60)
	beforeDevice := session(sessionID(3), now.Add(-30*24*time.Hour), 30)
	noZone := session(sessionID(4), now.Add(-2*time.Hour), 45)
	noZone["utc_offset_minutes"] = nil
	f.sendSessions(x4, epubHash, ahead, farAhead, beforeDevice, noZone)

	sessions := f.sessions(file)
	require.Len(t, sessions, 3)
	byDuration := map[int]*models.ReadingSession{}
	for _, s := range sessions {
		byDuration[s.Duration] = s
	}
	require.Contains(t, byDuration, 60)
	assert.WithinDuration(t, now, byDuration[60].EndedAt, 5*time.Second)
	require.Contains(t, byDuration, 30)
	assert.True(t, now.Add(-30*24*time.Hour).Truncate(time.Second).Equal(byDuration[30].StartedAt))
	assert.Contains(t, byDuration, 45)
}

// The time CrossInk measured replaces the time Shisho estimated from its
// syncs, whichever reaches Shisho first: a session overlapping an estimate
// deletes it, and once the reader sends a book's counters, its syncs of
// that book estimate nothing more.
func TestCrossInk_MeasuredTimeReplacesEstimates(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addHandoffEPUB()
	pull := loadFirmwareRequest(t, "crossink-2.1.0-pull")
	push := loadFirmwareRequest(t, "crossink-2.1.0-push")
	sync := func(percentage float64) {
		f.sendFirmware(x4, pull, epubHash, "", 0)
		require.Equal(t, http.StatusOK, f.sendFirmware(x4, push, epubHash, betaXPointer, percentage).Code)
	}

	// With tracking off, the sync estimates the sitting.
	sync(0.2)
	f.backdatePull(x4, epubHash, 20*time.Minute)
	sync(0.25)
	sessions := f.sessions(file)
	require.Len(t, sessions, 1)
	require.False(t, sessions[0].Measured)

	// The session arriving after it takes its place.
	f.sendSessions(x4, epubHash, session(sessionID(1), time.Now().Add(-10*time.Minute).Truncate(time.Second), 240))
	sessions = f.sessions(file)
	require.Len(t, sessions, 1)
	assert.True(t, sessions[0].Measured)

	// With the book's counters since its last sync, the next sync
	// estimates nothing, even where the reader's clock puts its session
	// elsewhere.
	f.sendCounters(x4, epubHash, map[string]any{})
	f.backdatePull(x4, epubHash, 20*time.Minute)
	sync(0.3)
	f.sendSessions(x4, epubHash, session(sessionID(2), time.Now().Add(-5*time.Hour).Truncate(time.Second), 300))
	count, seconds := f.measured(file)
	assert.Equal(t, 2, count)
	assert.Equal(t, 540, seconds)
	assert.Len(t, f.sessions(file), 2)
}

// A session that reached Shisho before the sync that ends its sitting, with
// no counters since, as when a sync's stats run out of time before them,
// keeps the sitting from being estimated too.
func TestCrossInk_MeasuredSessionBeforeThePush(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addHandoffEPUB()
	pull := loadFirmwareRequest(t, "crossink-2.1.0-pull")
	push := loadFirmwareRequest(t, "crossink-2.1.0-push")
	sync := func(percentage float64) {
		f.sendFirmware(x4, pull, epubHash, "", 0)
		require.Equal(t, http.StatusOK, f.sendFirmware(x4, push, epubHash, betaXPointer, percentage).Code)
	}

	sync(0.2)
	f.backdatePull(x4, epubHash, 20*time.Minute)
	f.sendSessions(x4, epubHash, session(sessionID(1), time.Now().Add(-10*time.Minute).Truncate(time.Second), 240))
	sync(0.25)

	sessions := f.sessions(file)
	require.Len(t, sessions, 1)
	assert.True(t, sessions[0].Measured)
}

// A session that arrives before the sync that starts the Read-through, from
// a day the Read-through covers, counts toward it, as it would arriving
// after.
func TestCrossInk_SessionBeforeTheReadThroughStarts(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addHandoffEPUB()
	midnight := time.Now().UTC().Truncate(24 * time.Hour)
	if since := time.Since(midnight); since < time.Minute {
		time.Sleep(time.Minute - since)
	}

	f.sendSessions(x4, epubHash, session(sessionID(1), midnight.Add(time.Second), 30))
	require.Equal(t, http.StatusOK, f.sendFirmware(x4, loadFirmwareRequest(t, "crossink-2.1.0-push"), epubHash, betaXPointer, 0.26).Code)

	rts := f.readThroughs(file)
	require.Len(t, rts, 1)
	sessions := f.sessions(file)
	require.Len(t, sessions, 1)
	require.NotNil(t, sessions[0].ReadThroughID)
	assert.Equal(t, rts[0].ID, *sessions[0].ReadThroughID)
}

// CrossInk starts a new session whenever more than two seconds pass
// between the pages it counts, so one sitting reaches Shisho in pieces.
// Pieces from the Device in the File with no more than reading.SessionGap
// between them are one Reading Session, in whatever order they arrive: it
// spans them all, counts each piece's seconds once, and goes from where the
// first began to where the last ended. A piece that bridges two sessions
// joins them, a retry or an older checkpoint changes nothing, and a later
// checkpoint of a piece adds only its new time.
func TestCrossInk_PiecesOfOneSittingJoin(t *testing.T) {
	t.Parallel()
	start := time.Now().Add(-3 * time.Hour).Truncate(time.Second)
	piece := func(n int, offset time.Duration, seconds, from, to int) map[string]any {
		item := session(sessionID(n), start.Add(offset), seconds)
		item["start_progress_permille"], item["end_progress_permille"] = from, to
		return item
	}
	first := piece(1, 0, 60, 100, 110)
	// 8 minutes after the first ends, and 7 before the third begins.
	bridge := piece(2, 9*time.Minute, 60, 111, 120)
	third := piece(3, 17*time.Minute, 45, 121, 130)
	apart := piece(4, 17*time.Minute+45*time.Second+11*time.Minute, 30, 131, 135)

	for name, order := range map[string][]map[string]any{
		"in order":           {first, bridge, third, apart},
		"bridge last":        {third, apart, first, bridge},
		"retried in reverse": {apart, third, bridge, first, first, bridge},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newSyncFixture(t)
			x4 := f.addCrossInk("X4")
			file := f.addHandoffEPUB()
			f.sendSessions(x4, epubHash, order...)

			sessions := f.sessions(file)
			require.Len(t, sessions, 2)
			slices.SortFunc(sessions, func(a, b *models.ReadingSession) int { return a.StartedAt.Compare(b.StartedAt) })
			joined := sessions[0]
			assert.True(t, start.Equal(joined.StartedAt))
			assert.True(t, start.Add(17*time.Minute+45*time.Second).Equal(joined.EndedAt))
			assert.Equal(t, 165, joined.Duration)
			assert.InDelta(t, 0.100, joined.StartPercentage, 0.0001)
			assert.InDelta(t, 0.130, joined.EndPercentage, 0.0001)
			assert.Equal(t, 30, sessions[1].Duration)

			// The middle piece's later checkpoint adds its new 40 seconds,
			// and its older one arriving late changes nothing.
			f.sendSessions(x4, epubHash, piece(2, 9*time.Minute, 100, 111, 125), bridge)
			count, seconds := f.measured(file)
			assert.Equal(t, 2, count)
			assert.Equal(t, 235, seconds)

			rec := f.sendStats(x4, loadFirmwareRequest(t, "crossink-2.1.0-stats-summary"), epubHash)
			assert.JSONEq(t, `{"measured_sessions":2,"measured_seconds":235,"estimated_sessions":0,"estimated_seconds":0}`, rec.Body.String())
		})
	}
}

// Pieces join only pieces from the same Device in the same File.
func TestCrossInk_PiecesJoinOnlyTheirDeviceAndFile(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4, a4 := f.addCrossInk("X4"), f.addCrossInk("A4")
	file := f.addHandoffEPUB()
	otherHash := strings.Repeat("cd", 16)
	other := f.addFile(f.lib, models.FileTypeEPUB, otherHash)
	start := time.Now().Add(-time.Hour).Truncate(time.Second)

	f.sendSessions(x4, epubHash, session(sessionID(1), start, 60))
	f.sendSessions(a4, epubHash, session(sessionID(2), start.Add(2*time.Minute), 60))
	f.sendSessions(x4, otherHash, session(sessionID(3), start.Add(4*time.Minute), 60))

	assert.Len(t, f.sessions(file), 2)
	assert.Len(t, f.sessions(other), 1)
}

// A piece of a sitting the user deleted is deleted too: the rest of the
// sitting doesn't come back as a new session. Reading more than
// reading.SessionGap later is a new sitting.
func TestCrossInk_PieceOfADeletedSittingStaysDeleted(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addHandoffEPUB()
	start := time.Now().Add(-time.Hour).Truncate(time.Second)

	f.sendSessions(x4, epubHash, session(sessionID(1), start, 60), session(sessionID(2), start.Add(2*time.Minute), 60))
	sessions := f.sessions(file)
	require.Len(t, sessions, 1)
	_, err := f.reading.DeleteSession(f.ctx, f.user.ID, sessions[0].ID)
	require.NoError(t, err)

	f.sendSessions(x4, epubHash,
		session(sessionID(2), start.Add(2*time.Minute), 90),
		session(sessionID(3), start.Add(5*time.Minute), 60),
	)
	assert.Empty(t, f.sessions(file))

	f.sendSessions(x4, epubHash, session(sessionID(4), start.Add(30*time.Minute), 60))
	sessions = f.sessions(file)
	require.Len(t, sessions, 1)
	assert.Equal(t, 60, sessions[0].Duration)
}

// A checkpoint naming another book than the session it extends changes
// neither: the session stays in the File it began in.
func TestCrossInk_CheckpointStaysInItsFile(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addHandoffEPUB()
	otherHash := strings.Repeat("cd", 16)
	other := f.addFile(f.lib, models.FileTypeEPUB, otherHash)
	start := time.Now().Add(-time.Hour).Truncate(time.Second)

	f.sendSessions(x4, epubHash, session(sessionID(1), start, 300))
	f.sendSessions(x4, otherHash, session(sessionID(1), start, 900))

	sessions := f.sessions(file)
	require.Len(t, sessions, 1)
	assert.Equal(t, 300, sessions[0].Duration)
	assert.Empty(t, f.sessions(other))
}

// Mark as Finished on the reader finishes the Read-through underway on the
// day the reader gives, once, and leaves the place where Shisho had it.
func TestCrossInk_MarkAsFinished(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addHandoffEPUB()
	require.Equal(t, http.StatusOK, f.sendFirmware(x4, loadFirmwareRequest(t, "crossink-2.1.0-push"), epubHash, betaXPointer, 0.26).Code)
	require.Equal(t, models.ReadThroughOutcomeUnderway, f.status(file))
	// Begun two days ago and finished yesterday, offline: the finish keeps
	// the reader's day, not the day it synced.
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly)
	began := time.Now().UTC().AddDate(0, 0, -2).Format(time.DateOnly)
	require.NoError(t, f.reading.UpdateReadThroughDays(f.ctx, f.readThroughs(file)[0], &began, nil))

	f.sendCounters(x4, epubHash, map[string]any{})
	finished := map[string]any{"completed": true, "finished_date": finishedDate(yesterday)}
	f.sendCounters(x4, epubHash, finished)
	f.sendCounters(x4, epubHash, finished)

	rts := f.readThroughs(file)
	require.Len(t, rts, 1)
	assert.Equal(t, models.ReadThroughOutcomeFinished, rts[0].Outcome)
	assert.Equal(t, yesterday, *rts[0].EndDay)
	position, err := f.reading.RetrievePosition(f.ctx, f.user.ID, file.ID)
	require.NoError(t, err)
	assert.InDelta(t, 0.26, position.Percentage, 0.0001)

	// The old snapshots replayed after a reread began leave it underway.
	require.NoError(t, f.reading.Start(f.ctx, f.user.ID, file.BookID, time.Now().UTC().Format(time.DateOnly)))
	f.sendCounters(x4, epubHash, map[string]any{})
	f.sendCounters(x4, epubHash, finished)
	rts = f.readThroughs(file)
	require.Len(t, rts, 2)
	assert.Equal(t, models.ReadThroughOutcomeUnderway, rts[1].Outcome)
}

// A finish with no date waits for the dated snapshot CrossInk sends after
// it, and is dated by that.
func TestCrossInk_FinishWaitsForItsDate(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addHandoffEPUB()
	require.Equal(t, http.StatusOK, f.sendFirmware(x4, loadFirmwareRequest(t, "crossink-2.1.0-push"), epubHash, betaXPointer, 0.26).Code)
	today := time.Now().UTC().Format(time.DateOnly)

	f.sendCounters(x4, epubHash, map[string]any{})
	f.sendCounters(x4, epubHash, map[string]any{"completed": true, "finished_date": 0})
	assert.Equal(t, models.ReadThroughOutcomeUnderway, f.status(file))
	f.sendCounters(x4, epubHash, map[string]any{"completed": true, "finished_date": finishedDate(today)})

	rts := f.readThroughs(file)
	require.Len(t, rts, 1)
	assert.Equal(t, models.ReadThroughOutcomeFinished, rts[0].Outcome)
	assert.Equal(t, today, *rts[0].EndDay)
}

// A finish the reader dated the day before the Read-through began, by its
// own time zone's day, ends on the day it began.
func TestCrossInk_FinishAcrossTimeZones(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addHandoffEPUB()
	require.Equal(t, http.StatusOK, f.sendFirmware(x4, loadFirmwareRequest(t, "crossink-2.1.0-push"), epubHash, betaXPointer, 0.26).Code)
	today := time.Now().UTC().Format(time.DateOnly)
	require.NoError(t, f.reading.UpdateReadThroughDays(f.ctx, f.readThroughs(file)[0], &today, nil))

	f.sendCounters(x4, epubHash, map[string]any{})
	f.sendCounters(x4, epubHash, map[string]any{"completed": true, "finished_date": finishedDate(time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly))})

	rts := f.readThroughs(file)
	require.Len(t, rts, 1)
	assert.Equal(t, models.ReadThroughOutcomeFinished, rts[0].Outcome)
	assert.Equal(t, today, *rts[0].EndDay)
}

// Only a book seen unfinished and then finished under the same counters is
// a finish. A first snapshot, one after a reset, a stale one, one undoing
// the finish, and a date that can't be right change nothing.
func TestCrossInk_NoFinishWithoutEvidence(t *testing.T) {
	t.Parallel()
	today := time.Now().UTC().Format(time.DateOnly)
	finished := map[string]any{"completed": true, "finished_date": finishedDate(today)}
	for name, snapshots := range map[string][]map[string]any{
		"first snapshot":      {finished},
		"counter reset":       {{}, {"completed": true, "finished_date": finishedDate(today), "counter_id": strings.Repeat("ab", 16)}},
		"stale snapshot":      {{"seconds": 200}, {"completed": true, "finished_date": finishedDate(today), "seconds": 100}},
		"date in future":      {{}, {"completed": true, "finished_date": finishedDate(time.Now().UTC().AddDate(0, 0, 3).Format(time.DateOnly))}},
		"before the read":     {{}, {"completed": true, "finished_date": finishedDate("2020-01-01")}},
		"manual date only":    {{}, {"finish_manual": true, "finished_date": finishedDate(today)}},
		"seen finished first": {finished, {"completed": false, "finished_date": 0}, finished},
		"seen before a reset": {finished, {"counter_id": strings.Repeat("ab", 16)}, {}, finished},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newSyncFixture(t)
			x4 := f.addCrossInk("X4")
			file := f.addHandoffEPUB()
			require.Equal(t, http.StatusOK, f.sendFirmware(x4, loadFirmwareRequest(t, "crossink-2.1.0-push"), epubHash, betaXPointer, 0.26).Code)
			require.NoError(t, f.reading.UpdateReadThroughDays(f.ctx, f.readThroughs(file)[0], &today, nil))
			for _, snapshot := range snapshots {
				f.sendCounters(x4, epubHash, snapshot)
			}
			assert.Equal(t, models.ReadThroughOutcomeUnderway, f.status(file))
		})
	}
}

// Mark as Unfinished on the reader makes a Book it had finished a reread
// from the day Shisho hears of it, as choosing Reading in KOReader does, and
// leaves the finished Read-through in the history. CrossInk keeps the finish
// date when it's unmarked, which tells the unmark from a snapshot from before
// the finish. Marking it finished again finishes the reread.
func TestCrossInk_MarkAsUnfinished(t *testing.T) {
	t.Parallel()
	today := time.Now().UTC().Format(time.DateOnly)
	finished := map[string]any{"completed": true, "finished_date": finishedDate(today)}
	unfinished := map[string]any{"completed": false, "finished_date": finishedDate(today)}
	setUp := func(t *testing.T) (*syncFixture, *devices.Device, *models.File) {
		f := newSyncFixture(t)
		x4 := f.addCrossInk("X4")
		file := f.addHandoffEPUB()
		require.Equal(t, http.StatusOK, f.sendFirmware(x4, loadFirmwareRequest(t, "crossink-2.1.0-push"), epubHash, betaXPointer, 0.26).Code)
		f.sendCounters(x4, epubHash, map[string]any{})
		f.sendCounters(x4, epubHash, finished)
		require.Equal(t, models.ReadThroughOutcomeFinished, f.readThroughs(file)[0].Outcome)
		return f, x4, file
	}

	t.Run("starts a reread", func(t *testing.T) {
		t.Parallel()
		f, x4, file := setUp(t)
		f.sendCounters(x4, epubHash, unfinished)
		f.sendCounters(x4, epubHash, unfinished)

		rts := f.readThroughs(file)
		require.Len(t, rts, 2)
		assert.Equal(t, models.ReadThroughOutcomeFinished, rts[0].Outcome)
		assert.Equal(t, models.ReadThroughOutcomeUnderway, rts[1].Outcome)
		assert.Equal(t, today, *rts[1].BeginDay)
		position, err := f.reading.RetrievePosition(f.ctx, f.user.ID, file.ID)
		require.NoError(t, err)
		assert.InDelta(t, 0.26, position.Percentage, 0.0001)

		f.sendCounters(x4, epubHash, finished)
		rts = f.readThroughs(file)
		require.Len(t, rts, 2)
		assert.Equal(t, models.ReadThroughOutcomeFinished, rts[1].Outcome)
	})

	// A snapshot from before the finish has no finish date, and one after
	// a reset of the counters can't say what changed.
	for name, changes := range map[string]map[string]any{
		"from before the finish": {"completed": false, "finished_date": 0},
		"after a reset":          {"completed": false, "finished_date": finishedDate(today), "counter_id": strings.Repeat("9", 32)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, x4, file := setUp(t)
			f.sendCounters(x4, epubHash, changes)
			rts := f.readThroughs(file)
			require.Len(t, rts, 1)
			assert.Equal(t, models.ReadThroughOutcomeFinished, rts[0].Outcome)
		})
	}

	// A Book no longer Read in Shisho, such as one reread since, has no
	// finish to take back.
	t.Run("not read in Shisho", func(t *testing.T) {
		t.Parallel()
		f, x4, file := setUp(t)
		require.NoError(t, f.reading.Start(f.ctx, f.user.ID, file.BookID, today))
		f.sendCounters(x4, epubHash, unfinished)
		assert.Len(t, f.readThroughs(file), 2)
	})
}

// Measured sessions and finishes need nothing of the Annotation routes,
// which answer CrossInk with a 404. Its Bookmarks take that for not
// supported, but a clipping upload's turns its Reading Stats off, so setup
// has both left off.
func TestCrossInk_StatsWithoutAnnotations(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addHandoffEPUB()
	for _, path := range []string{"/koreader/api/v1/clippings/" + epubHash, "/koreader/api/v1/bookmarks/" + epubHash} {
		rec := f.serve(http.MethodGet, path, f.user.Username, x4.Credential, "")
		assert.Equal(t, http.StatusNotFound, rec.Code, path)
	}
	f.sendSessions(x4, epubHash, session(sessionID(1), time.Now().Add(-time.Hour).Truncate(time.Second), 60))
	count, _ := f.measured(file)
	assert.Equal(t, 1, count)
}

// A finish Shisho has seen isn't applied again, even to a reread begun the
// same day, when the snapshots before and after it come again, under the
// same counters or after a reset.
func TestCrossInk_ReplayedFinishLeavesSameDayReread(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addHandoffEPUB()
	require.Equal(t, http.StatusOK, f.sendFirmware(x4, loadFirmwareRequest(t, "crossink-2.1.0-push"), epubHash, betaXPointer, 0.26).Code)
	today := time.Now().UTC().Format(time.DateOnly)
	finished := map[string]any{"completed": true, "finished_date": finishedDate(today)}

	f.sendCounters(x4, epubHash, map[string]any{})
	f.sendCounters(x4, epubHash, finished)
	require.NoError(t, f.reading.Start(f.ctx, f.user.ID, file.BookID, today))
	for range 2 {
		f.sendCounters(x4, epubHash, map[string]any{})
		f.sendCounters(x4, epubHash, finished)
	}
	// Nor after a reset, when the old counters come again.
	f.sendCounters(x4, epubHash, map[string]any{"counter_id": strings.Repeat("ab", 16)})
	f.sendCounters(x4, epubHash, map[string]any{})
	f.sendCounters(x4, epubHash, finished)

	rts := f.readThroughs(file)
	require.Len(t, rts, 2)
	assert.Equal(t, models.ReadThroughOutcomeUnderway, rts[1].Outcome)
}

// A finish the reader made offline, reaching Shisho after the user finished
// the book elsewhere and began a reread, leaves the reread underway, also
// when finishing by hand dated the end by the last activity, days before.
func TestCrossInk_FinishAfterAFinishElsewhere(t *testing.T) {
	t.Parallel()
	today := time.Now().UTC().Format(time.DateOnly)
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly)
	began := time.Now().UTC().AddDate(0, 0, -3).Format(time.DateOnly)
	for name, endDay := range map[string]string{"ended today": today, "dated by last activity": began} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newSyncFixture(t)
			x4 := f.addCrossInk("X4")
			file := f.addHandoffEPUB()
			require.Equal(t, http.StatusOK, f.sendFirmware(x4, loadFirmwareRequest(t, "crossink-2.1.0-push"), epubHash, betaXPointer, 0.26).Code)
			require.NoError(t, f.reading.UpdateReadThroughDays(f.ctx, f.readThroughs(file)[0], &began, nil))
			f.sendCounters(x4, epubHash, map[string]any{})

			require.NoError(t, f.reading.End(f.ctx, f.user.ID, file.BookID, models.ReadThroughOutcomeFinished, today))
			_, err := f.db.NewUpdate().Model((*models.ReadThrough)(nil)).Set("end_day = ?", endDay).Where("id = ?", f.readThroughs(file)[0].ID).Exec(f.ctx)
			require.NoError(t, err)
			require.NoError(t, f.reading.Start(f.ctx, f.user.ID, file.BookID, today))
			f.sendCounters(x4, epubHash, map[string]any{"completed": true, "finished_date": finishedDate(yesterday)})

			rts := f.readThroughs(file)
			require.Len(t, rts, 2)
			assert.Equal(t, models.ReadThroughOutcomeUnderway, rts[1].Outcome)
		})
	}
}

// Counters are stored only in place of the ones they were decided from, so
// a request deciding from counters another request has since replaced
// stores nothing, and decides again.
func TestCrossInk_CountersStoredOnlyOverWhatTheyWereDecidedFrom(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	store := &crossInkStore{db: f.db}
	counters := func(seconds, version int) *crossInkBookCounter {
		return &crossInkBookCounter{
			DeviceID: x4.ID, Document: epubHash, CounterID: strings.Repeat("ab", 16),
			Sessions: 1, Seconds: seconds, Pages: 1, ObservedAt: time.Now(), Version: version,
		}
	}
	save := func(c *crossInkBookCounter) bool {
		saved, err := store.saveObservation(f.ctx, f.db, c)
		require.NoError(t, err)
		return saved
	}

	assert.True(t, save(counters(100, 0)))
	assert.False(t, save(counters(150, 0)), "both decided from no counters")
	assert.True(t, save(counters(200, 1)))
	assert.False(t, save(counters(150, 1)), "both decided from the first counters")

	stored := &crossInkBookCounter{}
	require.NoError(t, f.db.NewSelect().Model(stored).Where("cibc.device_id = ?", x4.ID).Scan(f.ctx))
	assert.Equal(t, 200, stored.Seconds)
	assert.Equal(t, 1, stored.Version)
}

// A sitting's pieces are placed on a Read-through as one session would be,
// by the whole sitting, whichever piece arrives first: here by the position
// update the reader sent during its later piece.
func TestCrossInk_SittingPlacedByAllItsPieces(t *testing.T) {
	t.Parallel()
	base := time.Now().UTC().AddDate(0, 0, -3).Truncate(24 * time.Hour).Add(10 * time.Hour)
	early := session(sessionID(1), base, 60)
	late := session(sessionID(2), base.Add(4*time.Minute), 120)
	for name, order := range map[string][]map[string]any{"early first": {early, late}, "late first": {late, early}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newSyncFixture(t)
			x4 := f.addCrossInk("X4")
			file := f.addHandoffEPUB()
			require.Equal(t, http.StatusOK, f.sendFirmware(x4, loadFirmwareRequest(t, "crossink-2.1.0-push"), epubHash, betaXPointer, 0.26).Code)
			rt := f.readThroughs(file)[0]
			began := base.AddDate(0, 0, 1).Format(time.DateOnly)
			require.NoError(t, f.reading.UpdateReadThroughDays(f.ctx, rt, &began, nil))
			_, err := f.db.NewUpdate().Model((*models.ReadingPositionUpdate)(nil)).
				Set("occurred_at = ?", base.Add(6*time.Minute)).
				Where("file_id = ?", file.ID).Exec(f.ctx)
			require.NoError(t, err)

			f.sendSessions(x4, epubHash, order...)
			sessions := f.sessions(file)
			require.Len(t, sessions, 1)
			require.NotNil(t, sessions[0].ReadThroughID)
			assert.Equal(t, rt.ID, *sessions[0].ReadThroughID)
		})
	}
}

// A later checkpoint of a session in a sitting the user deleted still
// reaches as far as the sitting went, so reading just after it stays
// deleted too.
func TestCrossInk_DeletedSittingReachesItsLastCheckpoint(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addHandoffEPUB()
	start := time.Now().Add(-time.Hour).Truncate(time.Second)

	f.sendSessions(x4, epubHash, session(sessionID(1), start, 60))
	sessions := f.sessions(file)
	require.Len(t, sessions, 1)
	_, err := f.reading.DeleteSession(f.ctx, f.user.ID, sessions[0].ID)
	require.NoError(t, err)
	f.sendSessions(x4, epubHash, session(sessionID(1), start, 900), session(sessionID(2), start.Add(17*time.Minute), 60))
	assert.Empty(t, f.sessions(file))
}

// CrossInk never counts more seconds than a session spans, so one that
// does isn't kept, and can't lend its seconds to the sitting it would join.
// An item the reader could never have sent is still acknowledged, so the
// reader's queue moves on.
func TestCrossInk_ImpossibleSessionsAcknowledgedAndLeftOut(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addHandoffEPUB()
	start := time.Now().Add(-time.Hour).Truncate(time.Second)

	tooLong := session(sessionID(1), start, 60)
	tooLong["seconds"] = 600
	noClock := session(sessionID(2), start, 60)
	noClock["started_at"] = 0
	negative := session(sessionID(3), start, 60)
	negative["seconds"] = -1
	pastTheEnd := session(sessionID(4), start.Add(5*time.Minute), 45)
	pastTheEnd["end_progress_permille"] = 1001
	f.sendSessions(x4, epubHash, tooLong, noClock, negative, pastTheEnd)

	sessions := f.sessions(file)
	require.Len(t, sessions, 1)
	assert.Equal(t, 45, sessions[0].Duration)
}

// A snapshot finished with no date yet says nothing of when the reader
// finished, so it doesn't make a finish from before a finish elsewhere look
// newer than it.
func TestCrossInk_UndatedSnapshotDoesNotDateTheFinish(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addHandoffEPUB()
	today := time.Now().UTC().Format(time.DateOnly)
	require.Equal(t, http.StatusOK, f.sendFirmware(x4, loadFirmwareRequest(t, "crossink-2.1.0-push"), epubHash, betaXPointer, 0.26).Code)
	f.sendCounters(x4, epubHash, map[string]any{})

	require.NoError(t, f.reading.End(f.ctx, f.user.ID, file.BookID, models.ReadThroughOutcomeFinished, today))
	require.NoError(t, f.reading.Start(f.ctx, f.user.ID, file.BookID, today))
	f.sendCounters(x4, epubHash, map[string]any{"completed": true, "finished_date": 0})
	f.sendCounters(x4, epubHash, map[string]any{"completed": true, "finished_date": finishedDate(today)})

	rts := f.readThroughs(file)
	require.Len(t, rts, 2)
	assert.Equal(t, models.ReadThroughOutcomeUnderway, rts[1].Outcome)
}

// A snapshot from before the finish, replayed after it, doesn't hide the
// reader's Mark as Unfinished that follows.
func TestCrossInk_UnmarkAfterAReplayedSnapshot(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addHandoffEPUB()
	today := time.Now().UTC().Format(time.DateOnly)
	require.Equal(t, http.StatusOK, f.sendFirmware(x4, loadFirmwareRequest(t, "crossink-2.1.0-push"), epubHash, betaXPointer, 0.26).Code)
	f.sendCounters(x4, epubHash, map[string]any{})
	f.sendCounters(x4, epubHash, map[string]any{"completed": true, "finished_date": finishedDate(today)})

	f.sendCounters(x4, epubHash, map[string]any{})
	f.sendCounters(x4, epubHash, map[string]any{"completed": false, "finished_date": finishedDate(today)})

	rts := f.readThroughs(file)
	require.Len(t, rts, 2)
	assert.Equal(t, models.ReadThroughOutcomeUnderway, rts[1].Outcome)
}

// Mark as Finished after the reader's place reached the end makes that
// finish one the reader chose, so going back no longer undoes it.
func TestCrossInk_MarkAsFinishedKeepsAnAutomaticFinish(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addFile(f.lib, models.FileTypeEPUB, epubHash)
	today := time.Now().UTC().Format(time.DateOnly)
	push := loadFirmwareRequest(t, "crossink-2.1.0-push")
	require.Equal(t, http.StatusOK, f.sendFirmware(x4, push, epubHash, "/body/DocFragment[5]/body/p[30]/text().0", 0.26).Code)
	f.sendCounters(x4, epubHash, map[string]any{})
	require.Equal(t, http.StatusOK, f.sendFirmware(x4, push, epubHash, "/body/DocFragment[5]/body/p[38]/text().0", FinishedAt).Code)
	require.Equal(t, models.ReadThroughOutcomeFinished, f.status(file))

	f.sendCounters(x4, epubHash, map[string]any{"completed": true, "finished_date": finishedDate(today)})
	require.Equal(t, http.StatusOK, f.sendFirmware(x4, push, epubHash, xpointer, 0.3).Code)
	assert.Equal(t, models.ReadThroughOutcomeFinished, f.status(file))
}

// A finish the reader dated days before the place reached the end is older
// than that automatic finish, so going back still undoes it.
func TestCrossInk_StaleFinishLeavesALaterAutomaticFinish(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addFile(f.lib, models.FileTypeEPUB, epubHash)
	push := loadFirmwareRequest(t, "crossink-2.1.0-push")
	require.Equal(t, http.StatusOK, f.sendFirmware(x4, push, epubHash, "/body/DocFragment[5]/body/p[30]/text().0", 0.26).Code)
	f.sendCounters(x4, epubHash, map[string]any{})
	require.Equal(t, http.StatusOK, f.sendFirmware(x4, push, epubHash, "/body/DocFragment[5]/body/p[38]/text().0", FinishedAt).Code)
	require.Equal(t, models.ReadThroughOutcomeFinished, f.status(file))

	stale := time.Now().UTC().AddDate(0, 0, -3).Format(time.DateOnly)
	f.sendCounters(x4, epubHash, map[string]any{"completed": true, "finished_date": finishedDate(stale)})
	require.Equal(t, http.StatusOK, f.sendFirmware(x4, push, epubHash, xpointer, 0.3).Code)
	assert.Equal(t, models.ReadThroughOutcomeUnderway, f.status(file))
}

// A finish the reader made before the user paused the Book in Shisho,
// arriving after, leaves the later choice alone.
func TestCrossInk_FinishOlderThanAPause(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addHandoffEPUB()
	require.Equal(t, http.StatusOK, f.sendFirmware(x4, loadFirmwareRequest(t, "crossink-2.1.0-push"), epubHash, betaXPointer, 0.26).Code)
	began := time.Now().UTC().AddDate(0, 0, -4).Format(time.DateOnly)
	require.NoError(t, f.reading.UpdateReadThroughDays(f.ctx, f.readThroughs(file)[0], &began, nil))
	f.sendCounters(x4, epubHash, map[string]any{})

	require.NoError(t, f.reading.SetPaused(f.ctx, f.user.ID, file.BookID, true))
	finished := time.Now().UTC().AddDate(0, 0, -3).Format(time.DateOnly)
	f.sendCounters(x4, epubHash, map[string]any{"completed": true, "finished_date": finishedDate(finished)})

	rts := f.readThroughs(file)
	require.Len(t, rts, 1)
	assert.Equal(t, models.ReadThroughOutcomeUnderway, rts[0].Outcome)
	assert.True(t, rts[0].Paused)
}

// A finish whose counters another request stored first changes no
// Read-through: its claim fails, and the finish goes with it.
func TestCrossInk_FinishWithALostClaimChangesNothing(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addCrossInk("X4")
	file := f.addHandoffEPUB()
	require.Equal(t, http.StatusOK, f.sendFirmware(x4, loadFirmwareRequest(t, "crossink-2.1.0-push"), epubHash, betaXPointer, 0.26).Code)
	f.sendCounters(x4, epubHash, map[string]any{})

	store := &crossInkStore{db: f.db}
	lost := &crossInkBookCounter{
		DeviceID: x4.ID, Document: epubHash, CounterID: strings.Repeat("ab", 16),
		Sessions: 1, Seconds: 100, Pages: 1, Completed: true, ObservedAt: time.Now(), Version: 0,
	}
	err := f.reading.FinishUnderway(f.ctx, reading.DeviceFinish{
		UserID: f.user.ID, FileID: file.ID, Day: time.Now().UTC().Format(time.DateOnly),
		Claim: func(ctx context.Context, tx bun.Tx) error {
			saved, err := store.saveObservation(ctx, tx, lost)
			if err == nil && !saved {
				return errStaleCounters
			}
			return err
		},
	})
	require.ErrorIs(t, err, errStaleCounters)
	assert.Equal(t, models.ReadThroughOutcomeUnderway, f.status(file))
}
