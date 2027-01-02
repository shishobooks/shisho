package reading

import (
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A measured KOReader Session's time is placed on days by the page visits
// it's made of, not by its span, when Shisho still has them.

// timedVisit is one page visit a KOReader Device timed: when it began, as
// "2006-01-02 15:04" or "2006-01-02 15:04:05" in the test's zone, and how
// many seconds it lasted.
type timedVisit struct {
	at      string
	seconds int
}

// visitsDevice is the KOReader Device the tests' page visits come from.
const visitsDevice = "kobo-1"

// koreaderDevice adds the user's KOReader Device, visitsDevice.
func (f *statsFixture) koreaderDevice() {
	f.t.Helper()
	_, err := f.db.ExecContext(f.ctx, `INSERT INTO devices (id, user_id, name, device_type, credential, created_at, updated_at)
		VALUES (?, ?, 'Bedside Kobo', 'koreader', 'cred-1', '2026-01-01', '2026-01-01')`, visitsDevice, f.user.ID)
	require.NoError(f.t, err)
}

// pageVisits uploads visits of file from visitsDevice as KOReader's
// statistics would, each on the page after the one before, from page.
func (f *statsFixture) pageVisits(file *models.File, zone string, page int, visits ...timedVisit) {
	f.t.Helper()
	rows := make([]PageRow, 0, len(visits))
	for i, v := range visits {
		loc, err := time.LoadLocation(zone)
		require.NoError(f.t, err)
		started, err := time.ParseInLocation("2006-01-02 15:04:05", v.at, loc)
		if err != nil {
			started = at(f.t, zone, v.at)
		}
		rows = append(rows, PageRow{
			Document: "doc-hash", Page: page + i, TotalPages: 100,
			StartTime: started.Unix(), StartedAt: started, Duration: v.seconds,
		})
	}
	require.NoError(f.t, NewService(f.db).RecordPageRows(f.ctx, f.user.ID, visitsDevice, &file.ID, rows, false))
}

func heatmapDay(resp ReadingStatsHeatmapResponse, day string) int {
	for _, d := range resp.Days {
		if d.Day == day {
			return d.ReadingSeconds + d.ListeningSeconds
		}
	}
	return 0
}

func (f *statsFixture) onlySessionID() int {
	f.t.Helper()
	var ids []int
	err := f.db.NewSelect().TableExpr("reading_sessions").Column("id").Where("user_id = ?", f.user.ID).Scan(f.ctx, &ids)
	require.NoError(f.t, err)
	require.Len(f.t, ids, 1, "the visits are one Session")
	return ids[0]
}

// The issue's example: a six-minute gap keeps the visits in one Session
// that spans ten minutes, five on each side of midnight, but one minute was
// read before it and three after. Later visits arrive in a second upload.
func TestPageVisits_TimeCountsOnTheDayEachVisitWasRead(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	const zone = "America/Chicago"
	f.setTimeZone(zone)
	f.koreaderDevice()
	dune := createBook(t, f.db, "Dune")
	file := f.addFile(dune, models.FileTypeEPUB)
	f.pageVisits(file, zone, 2,
		timedVisit{"2026-04-30 23:55", 60},
		timedVisit{"2026-05-01 00:02", 60},
	)
	f.pageVisits(file, zone, 4,
		timedVisit{"2026-05-01 00:03", 60},
		timedVisit{"2026-05-01 00:04", 60},
	)
	id := f.onlySessionID()

	stats := f.stats("?year=2026")
	assert.Equal(t, 60, month(stats, 4).ReadingSeconds)
	assert.Equal(t, 180, month(stats, 5).ReadingSeconds)
	assert.Equal(t, 240, stats.Totals.ReadingSeconds, "the Session's whole time, counted once")

	heatmap := heatmapFor(t, f.api, "?year=2026")
	assert.Equal(t, 60, heatmapDay(heatmap, "2026-04-30"))
	assert.Equal(t, 180, heatmapDay(heatmap, "2026-05-01"))

	assert.Equal(t, []ReadingStatsCalendarDayBook{{Key: bookKey(dune), Seconds: 60}}, calendarDay(f.calendar(2026, 4), "2026-04-30"))
	assert.Equal(t, []ReadingStatsCalendarDayBook{{Key: bookKey(dune), Seconds: 180}}, calendarDay(f.calendar(2026, 5), "2026-05-01"))

	for day, seconds := range map[string]int{"2026-04-30": 60, "2026-05-01": 180} {
		sessions := f.day(day).Sessions
		require.Len(t, sessions, 1, day)
		assert.Equal(t, id, sessions[0].ID)
		assert.Equal(t, seconds, sessions[0].Seconds, day)
		assert.True(t, sessions[0].StartedAt.Equal(at(t, zone, "2026-04-30 23:55")))
		assert.True(t, sessions[0].EndedAt.Equal(at(t, zone, "2026-05-01 00:05")))
	}
}

// Words read in a year take the year's share of a Session crossing New
// Year by its visits too.
func TestPageVisits_AYearBoundaryCountsEachVisitInItsYear(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	const zone = "Asia/Tokyo"
	f.setTimeZone(zone)
	f.koreaderDevice()
	dune := createBook(t, f.db, "Dune")
	file := f.addFile(dune, models.FileTypeEPUB)
	_, err := f.db.NewUpdate().Model(file).Set("word_count = ?", 100000).WherePK().Exec(f.ctx)
	require.NoError(t, err)
	f.pageVisits(file, zone, 2,
		timedVisit{"2026-12-31 23:55", 60},
		timedVisit{"2027-01-01 00:02", 60},
		timedVisit{"2027-01-01 00:03", 60},
		timedVisit{"2027-01-01 00:04", 60},
	)

	before, after := f.stats("?year=2026"), f.stats("?year=2027")
	assert.Equal(t, 60, before.Totals.ReadingSeconds)
	assert.Equal(t, 180, after.Totals.ReadingSeconds)
	assert.Equal(t, 240, f.stats("").Totals.ReadingSeconds)
	// Pages 2 to 5 of 100 are 3% of 100,000 words.
	assert.Equal(t, 750, before.Totals.WordsRead)
	assert.Equal(t, 2250, after.Totals.WordsRead)
}

// One visit that crosses midnight is split at midnight.
func TestPageVisits_AVisitAcrossMidnightSplitsAtMidnight(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	const zone = "America/Chicago"
	f.setTimeZone(zone)
	f.koreaderDevice()
	dune := createBook(t, f.db, "Dune")
	file := f.addFile(dune, models.FileTypeEPUB)
	f.pageVisits(file, zone, 2,
		timedVisit{"2026-04-30 23:50", 60},
		timedVisit{"2026-04-30 23:59", 120},
		timedVisit{"2026-05-01 00:08", 60},
	)

	heatmap := heatmapFor(t, f.api, "?year=2026")
	assert.Equal(t, 120, heatmapDay(heatmap, "2026-04-30"))
	assert.Equal(t, 120, heatmapDay(heatmap, "2026-05-01"))
}

// Reading the whole time from 23:30 to 00:30 puts half on each day, as
// splitting the span does.
func TestPageVisits_ContinuousReadingAcrossMidnightSplitsEvenly(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	const zone = "America/Chicago"
	f.setTimeZone(zone)
	f.koreaderDevice()
	dune := createBook(t, f.db, "Dune")
	file := f.addFile(dune, models.FileTypeEPUB)
	start := at(t, zone, "2026-04-30 23:30")
	var visits []timedVisit
	for i := range 60 {
		visits = append(visits, timedVisit{start.Add(time.Duration(i) * time.Minute).In(start.Location()).Format("2006-01-02 15:04"), 60})
	}
	f.pageVisits(file, zone, 2, visits...)

	stats := f.stats("?year=2026")
	assert.Equal(t, 1800, month(stats, 4).ReadingSeconds)
	assert.Equal(t, 1800, month(stats, 5).ReadingSeconds)
}

// Santiago's clocks skip from 24:00 on 2027-09-04 to 01:00, so September 5
// begins at 01:00. A visit a minute after that jump is six minutes after
// one at 23:55.
func TestPageVisits_ADayThatSkipsMidnightBeginsWhenTheClocksJump(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	const zone = "America/Santiago"
	f.setTimeZone(zone)
	f.koreaderDevice()
	dune := createBook(t, f.db, "Dune")
	file := f.addFile(dune, models.FileTypeEPUB)
	f.pageVisits(file, zone, 2,
		timedVisit{"2027-09-04 23:55", 60},
		timedVisit{"2027-09-05 01:02", 60},
		timedVisit{"2027-09-05 01:03", 60},
		timedVisit{"2027-09-05 01:04", 60},
	)
	f.onlySessionID()

	heatmap := heatmapFor(t, f.api, "?year=2027")
	assert.Equal(t, 60, heatmapDay(heatmap, "2027-09-04"))
	assert.Equal(t, 180, heatmapDay(heatmap, "2027-09-05"))
}

// Deleting the Device deletes its visits, so the Session's time is split by
// its span again, as for a source that sends only that.
func TestPageVisits_WithoutItsVisitsASessionSplitsByItsSpan(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	const zone = "America/Chicago"
	f.setTimeZone(zone)
	f.koreaderDevice()
	dune := createBook(t, f.db, "Dune")
	file := f.addFile(dune, models.FileTypeEPUB)
	f.pageVisits(file, zone, 2,
		timedVisit{"2026-04-30 23:55", 60},
		timedVisit{"2026-05-01 00:02", 60},
		timedVisit{"2026-05-01 00:03", 60},
		timedVisit{"2026-05-01 00:04", 60},
	)
	_, err := f.db.ExecContext(f.ctx, `DELETE FROM devices WHERE id = 'kobo-1'`)
	require.NoError(t, err)

	stats := f.stats("?year=2026")
	assert.Equal(t, 120, month(stats, 4).ReadingSeconds)
	assert.Equal(t, 120, month(stats, 5).ReadingSeconds)
}

// Time split by a Session's span lands in whole seconds, so the months,
// the year, the heatmap, and where it was read all count the same 61
// seconds. Without its visits this Session's span puts 30.5 seconds on each
// side of midnight.
func TestPageVisits_TotalsAddUpToTheSecond(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	const zone = "America/Chicago"
	f.setTimeZone(zone)
	f.koreaderDevice()
	dune := createBook(t, f.db, "Dune")
	file := f.addFile(dune, models.FileTypeEPUB)
	f.pageVisits(file, zone, 2,
		timedVisit{"2026-04-30 23:59:00", 30},
		timedVisit{"2026-05-01 00:00:29", 31},
	)
	stats := f.stats("?year=2026")
	assert.Equal(t, 30, month(stats, 4).ReadingSeconds, "by its visits")
	assert.Equal(t, 31, month(stats, 5).ReadingSeconds)

	_, err := f.db.ExecContext(f.ctx, `DELETE FROM devices WHERE id = ?`, visitsDevice)
	require.NoError(t, err)
	stats = f.stats("?year=2026")
	assert.Equal(t, 61, month(stats, 4).ReadingSeconds+month(stats, 5).ReadingSeconds)
	assert.Equal(t, 61, stats.Totals.ReadingSeconds)
	require.Len(t, stats.Places, 1)
	assert.Equal(t, 61, stats.Places[0].ReadingSeconds)
	heatmap := heatmapFor(t, f.api, "?year=2026")
	assert.Equal(t, 61, heatmapDay(heatmap, "2026-04-30")+heatmapDay(heatmap, "2026-05-01"))
}

// Rows held for a document Shisho didn't recognize are grouped once it's
// linked to a File, and their Session's time lands by its visits too. The
// only visit after midnight was timed at nothing, so that day has none.
func TestPageVisits_HeldRowsCountByTheirVisitsOnceLinked(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	const zone = "America/Chicago"
	f.setTimeZone(zone)
	f.koreaderDevice()
	dune := createBook(t, f.db, "Dune")
	file := f.addFile(dune, models.FileTypeEPUB)
	var rows []PageRow
	for i, v := range []timedVisit{{"2026-04-30 23:55", 60}, {"2026-04-30 23:59", 60}, {"2026-05-01 00:02", 0}} {
		started := at(t, zone, v.at)
		rows = append(rows, PageRow{Document: "doc-hash", Page: 2 + i, TotalPages: 100,
			StartTime: started.Unix(), StartedAt: started, Duration: v.seconds})
	}
	svc := NewService(f.db)
	require.NoError(t, svc.RecordPageRows(f.ctx, f.user.ID, visitsDevice, nil, rows, false))
	require.NoError(t, svc.GroupHeldRows(f.ctx, f.user.ID, visitsDevice, "doc-hash", file.ID, false))
	f.onlySessionID()

	heatmap := heatmapFor(t, f.api, "?year=2026")
	assert.Equal(t, 120, heatmapDay(heatmap, "2026-04-30"))
	assert.Equal(t, 0, heatmapDay(heatmap, "2026-05-01"))
	assert.Len(t, f.day("2026-04-30").Sessions, 1)
	assert.Empty(t, f.day("2026-05-01").Sessions)
}

// A CrossInk sitting is a measured Session made of the sessions the reader
// sent for it, which place its time on days as page visits do.
func TestSessionPieces_TimeCountsOnTheDayEachPieceWasRead(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	const zone = "America/Chicago"
	f.setTimeZone(zone)
	_, err := f.db.ExecContext(f.ctx, `INSERT INTO devices (id, user_id, name, device_type, credential, created_at, updated_at)
		VALUES ('x4', ?, 'X4', 'crossink', 'cred-1', '2026-01-01', '2026-01-01')`, f.user.ID)
	require.NoError(t, err)
	dune := createBook(t, f.db, "Dune")
	file := f.addFile(dune, models.FileTypeEPUB)

	// Five minutes of the span on each side of midnight, but one minute
	// read before it and three after.
	pieces := []*models.CrossInkSession{
		{SessionID: "1", StartedAt: at(t, zone, "2026-04-30 23:55"), EndedAt: at(t, zone, "2026-04-30 23:56"), Seconds: 60},
		{SessionID: "2", StartedAt: at(t, zone, "2026-05-01 00:02"), EndedAt: at(t, zone, "2026-05-01 00:05"), Seconds: 180},
	}
	svc := NewService(f.db)
	for _, piece := range pieces {
		piece.DeviceID, piece.Document, piece.CreatedAt = "x4", "doc-hash", piece.EndedAt
		kept, err := svc.RecordSessionPiece(f.ctx, f.user.ID, file.ID, piece)
		require.NoError(t, err)
		require.True(t, kept)
	}
	var sittings int
	require.NoError(t, f.db.NewSelect().TableExpr("reading_sessions").ColumnExpr("COUNT(*)").Scan(f.ctx, &sittings))
	require.Equal(t, 1, sittings)

	stats := f.stats("?year=2026")
	assert.Equal(t, 60, month(stats, 4).ReadingSeconds)
	assert.Equal(t, 180, month(stats, 5).ReadingSeconds)
	heatmap := heatmapFor(t, f.api, "?year=2026")
	assert.Equal(t, 60, heatmapDay(heatmap, "2026-04-30"))
	assert.Equal(t, 180, heatmapDay(heatmap, "2026-05-01"))
}

// A sitting across midnight, sent before the place that starts the Book,
// goes on the Read-through it starts, as it would sent after it: the
// sitting ended on the day the Read-through began.
func TestSessionPieces_SittingAcrossMidnightGoesOnTheReadThroughAPlaceStarts(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	const zone = "America/Chicago"
	f.setTimeZone(zone)
	_, err := f.db.ExecContext(f.ctx, `INSERT INTO devices (id, user_id, name, device_type, credential, created_at, updated_at)
		VALUES ('x4', ?, 'X4', 'crossink', 'cred-1', '2026-01-01', '2026-01-01')`, f.user.ID)
	require.NoError(t, err)
	dune := createBook(t, f.db, "Dune")
	file := f.addFile(dune, models.FileTypeEPUB)
	svc := NewService(f.db)
	for _, piece := range []*models.CrossInkSession{
		{SessionID: "1", StartedAt: at(t, zone, "2026-04-30 23:55"), EndedAt: at(t, zone, "2026-04-30 23:56"), Seconds: 60},
		{SessionID: "2", StartedAt: at(t, zone, "2026-05-01 00:02"), EndedAt: at(t, zone, "2026-05-01 00:05"), Seconds: 180},
	} {
		piece.DeviceID, piece.Document, piece.CreatedAt = "x4", "doc-hash", piece.EndedAt
		_, err := svc.RecordSessionPiece(f.ctx, f.user.ID, file.ID, piece)
		require.NoError(t, err)
	}

	device, place, occurred := "x4", "/body/DocFragment[3]/body/p[1]/text().0", at(t, zone, "2026-05-01 09:00")
	_, err = svc.UpdatePosition(f.ctx, PositionUpdate{
		UserID: f.user.ID, FileID: file.ID, Source: models.ReadingSourceCrossInk, DeviceID: &device,
		Locator: models.ReadingLocator{XPointer: &place}, Percentage: 0.3, OccurredAt: &occurred,
	})
	require.NoError(t, err)

	var sessions []*models.ReadingSession
	require.NoError(t, f.db.NewSelect().Model(&sessions).Scan(f.ctx))
	require.Len(t, sessions, 1)
	var rtID int
	require.NoError(t, f.db.NewSelect().TableExpr("read_throughs").Column("id").Scan(f.ctx, &rtID))
	require.NotNil(t, sessions[0].ReadThroughID)
	assert.Equal(t, rtID, *sessions[0].ReadThroughID)
}
