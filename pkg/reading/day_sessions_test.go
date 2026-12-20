package reading

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A Reading Session from Audible's export knows only its day (ADR 0039):
// every figure places it on that day, whatever the user's time zone.

// daySession records a Session of minutes of listening to file on day that
// knows only its day, with its placeholder times laid out as an import
// lays them out.
func (f *statsFixture) daySession(file *models.File, rt *models.ReadThrough, day string, minutes int, from, to float64) {
	f.t.Helper()
	midnight, err := time.Parse(time.DateOnly, day)
	require.NoError(f.t, err)
	session := &models.ReadingSession{
		CreatedAt: midnight, UserID: f.user.ID, Source: models.ReadingSourceAudible,
		StartedAt: midnight, EndedAt: midnight, Measured: true, Kind: models.ReadingKindListening,
		Duration: minutes * 60, StartPercentage: from, EndPercentage: to, Day: &day, FileID: &file.ID,
	}
	if rt != nil {
		session.ReadThroughID = &rt.ID
	}
	_, err = f.db.NewInsert().Model(session).Exec(f.ctx)
	require.NoError(f.t, err)
	require.NoError(f.t, LayOutDays(f.ctx, f.db, f.user.ID, []string{day}))
}

func TestDayOnly_SessionsStayOnTheirDayInEveryZone(t *testing.T) {
	t.Parallel()
	for _, zone := range []string{"", "Pacific/Auckland", "Pacific/Honolulu"} {
		t.Run(zone, func(t *testing.T) {
			t.Parallel()
			f := newStatsFixture(t)
			if zone != "" {
				f.setTimeZone(zone)
			}
			book := createBook(t, f.db, "Dune")
			audio := f.addFile(book, models.FileTypeM4B)
			rt := f.finished(book, "2026-12-20", "2026-12-31")
			// New Year's Eve, which in Auckland and Honolulu is a day away
			// from the placeholder times in UTC.
			f.daySession(audio, rt, "2026-12-31", 90, 0.5, 1)
			f.daySession(audio, rt, "2026-12-20", 30, 0, 0.5)

			stats := f.stats("?year=2026")
			assert.Equal(t, 120*60, stats.Totals.ListeningSeconds)
			assert.Equal(t, 120*60, month(stats, 12).ListeningSeconds)
			assert.Zero(t, f.stats("?year=2027").Totals.ListeningSeconds)
			assert.Equal(t, []int{2026}, f.stats("").Years)
			require.Len(t, stats.Places, 1)
			assert.Equal(t, models.ReadingSourceAudible, stats.Places[0].Source)
			assert.Equal(t, 120*60, stats.Places[0].ListeningSeconds)

			heatmap := heatmapFor(t, f.api, "?year=2026")
			assert.Equal(t, []ReadingStatsDay{
				{Day: "2026-12-20", ListeningSeconds: 30 * 60},
				{Day: "2026-12-31", ListeningSeconds: 90 * 60},
			}, heatmap.Days)
			require.NotNil(t, heatmap.FirstDay)
			assert.Equal(t, "2026-12-20", *heatmap.FirstDay)

			calendar := f.calendar(2026, 12)
			assert.Equal(t, []string{"2026-12-20", "2026-12-31"}, calendarDays(calendar))
			assert.Contains(t, calendarDay(calendar, "2026-12-31"), ReadingStatsCalendarDayBook{Key: bookKey(book), Seconds: 90 * 60, Finished: true})

			day := f.day("2026-12-31")
			require.Len(t, day.Sessions, 1)
			s := day.Sessions[0]
			assert.True(t, s.DayOnly)
			assert.Equal(t, 90*60, s.Seconds)
			assert.Equal(t, models.ReadingSourceAudible, s.Source)
			assert.Equal(t, "2026-12-31", s.StartedAt.Format(time.DateOnly), "the placeholder falls on the day")
			assert.Equal(t, "12:00", s.StartedAt.Format("15:04"))
			assert.Equal(t, "13:30", s.EndedAt.Format("15:04"))
			assert.Empty(t, f.day("2027-01-01").Sessions)
			assert.Empty(t, f.day("2026-12-30").Sessions)

			sessions := f.readThroughSessions(rt).Items
			require.Len(t, sessions, 2)
			for _, s := range sessions {
				assert.True(t, s.DayOnly)
				assert.Contains(t, []string{"2026-12-20", "2026-12-31"}, s.StartedAt.Format(time.DateOnly))
			}
		})
	}
}

func TestDayOnly_ADayWithMoreThanTwelveHoursStartsBeforeNoon(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	book := createBook(t, f.db, "Dune")
	audio := f.addFile(book, models.FileTypeM4B)
	f.daySession(audio, nil, "2026-06-01", 10*60, 0, 0.5)
	f.daySession(audio, nil, "2026-06-01", 4*60, 0.5, 1)

	day := f.day("2026-06-01")
	require.Len(t, day.Sessions, 2)
	assert.Equal(t, "2026-06-01 09:59:59", day.Sessions[0].StartedAt.Format(time.DateTime))
	assert.Equal(t, "2026-06-01 19:59:59", day.Sessions[1].StartedAt.Format(time.DateTime))
	assert.Equal(t, "2026-06-01 23:59:59", day.Sessions[1].EndedAt.Format(time.DateTime))
	assert.Equal(t, 14*3600, f.stats("?year=2026").Totals.ListeningSeconds, "the time isn't cut to fit the day")
}

func TestDayOnly_ASessionWithNoReadThroughIsPlacedByItsDay(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	// The placeholder noon in UTC is 1 AM the next day in Auckland.
	f.setTimeZone("Pacific/Auckland")
	book := createBook(t, f.db, "Dune")
	audio := f.addFile(book, models.FileTypeM4B)
	f.daySession(audio, nil, "2026-03-10", 30, 0, 0.1)
	f.daySession(audio, nil, "2026-03-11", 30, 0.1, 0.2)

	svc := NewService(f.db)
	require.NoError(t, svc.SetDeviceStatus(f.ctx, DeviceStatus{
		UserID: f.user.ID, FileID: audio.ID, Status: models.ReadingStatusCurrentlyReading, Day: "2026-03-11",
	}))

	var placed []string
	err := f.db.NewSelect().Model((*models.ReadingSession)(nil)).Column("session_day").
		Where("user_id = ? AND read_through_id IS NOT NULL", f.user.ID).Scan(f.ctx, &placed)
	require.NoError(t, err)
	assert.Equal(t, []string{"2026-03-11"}, placed, "the day before the Read-through began stays off it")
}

func TestDayOnly_AStatusFromADeviceBeginsOnTheSessionsDay(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	f.setTimeZone("Pacific/Auckland")
	book := createBook(t, f.db, "Dune")
	audio := f.addFile(book, models.FileTypeM4B)
	f.daySession(audio, nil, "2026-03-10", 30, 0, 0.1)

	require.NoError(t, NewService(f.db).RecordHistoryStatus(f.ctx, DeviceStatus{
		UserID: f.user.ID, FileID: audio.ID, Status: models.ReadingStatusRead, Day: "2026-03-20",
	}))
	rt := &models.ReadThrough{}
	require.NoError(t, f.db.NewSelect().Model(rt).Where("user_id = ?", f.user.ID).Scan(f.ctx))
	require.NotNil(t, rt.BeginDay)
	assert.Equal(t, "2026-03-10", *rt.BeginDay, "not the day its placeholder time falls on there")
}

// bookReading is userID's reading record of book, as the book page reads it.
func (f *statsFixture) bookReading(book *models.Book) BookReadingResponse {
	f.t.Helper()
	rec := f.api.do(http.MethodGet, fmt.Sprintf("/books/%d", book.ID), nil)
	require.Equal(f.t, http.StatusOK, rec.Code, rec.Body.String())
	var resp BookReadingResponse
	require.NoError(f.t, json.Unmarshal(rec.Body.Bytes(), &resp))
	return resp
}

// A Book listened to on Audible and still underway was last read on the
// last day of that listening, which knows no time of day (ADR 0039).
func TestDayOnly_LastReadIsTheLastDayListened(t *testing.T) {
	t.Parallel()
	for _, zone := range []string{"", "Pacific/Auckland", "Pacific/Honolulu"} {
		t.Run(zone, func(t *testing.T) {
			t.Parallel()
			f := newStatsFixture(t)
			loc := time.UTC
			if zone != "" {
				f.setTimeZone(zone)
				var err error
				loc, err = time.LoadLocation(zone)
				require.NoError(t, err)
			}
			book := createBook(t, f.db, "Dune")
			audio := f.addFile(book, models.FileTypeM4B)
			rt := seedReadThrough(t, f.db, f.user, book, "2026-12-01", "", models.ReadThroughOutcomeUnderway)
			f.daySession(audio, rt, "2026-12-01", 30, 0, 0.1)
			f.daySession(audio, rt, "2026-12-10", 45, 0.1, 0.3)

			reading := f.bookReading(book)
			require.NotNil(t, reading.LastReadDay)
			assert.Equal(t, "2026-12-10", *reading.LastReadDay)
			require.NotNil(t, reading.LastReadAt)
			assert.Equal(t, "2026-12-10", reading.LastReadAt.In(loc).Format(time.DateOnly), "the placeholder falls on the day")

			listed := []*models.Book{{ID: book.ID}}
			require.NoError(t, AttachReading(f.ctx, f.db, f.user.ID, listed))
			require.NotNil(t, listed[0].LastReadDay)
			assert.Equal(t, "2026-12-10", *listed[0].LastReadDay)
			require.NotNil(t, listed[0].LastReadAt)
			assert.Equal(t, "2026-12-10", listed[0].LastReadAt.In(loc).Format(time.DateOnly))
		})
	}
}

// Reading in Shisho after the imported listening is the last read, with its
// real time, and imported listening after it takes over again.
func TestDayOnly_LastReadIsWhicheverCameLater(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	f.setTimeZone("Pacific/Auckland")
	book := createBook(t, f.db, "Dune")
	audio := f.addFile(book, models.FileTypeM4B)
	rt := seedReadThrough(t, f.db, f.user, book, "2026-12-01", "", models.ReadThroughOutcomeUnderway)
	f.daySession(audio, rt, "2026-12-10", 45, 0.1, 0.3)

	// Ten in the morning on the 11th in Auckland.
	at := time.Date(2026, 12, 10, 21, 0, 0, 0, time.UTC)
	seconds := 600.0
	_, err := NewService(f.db).UpdatePosition(f.ctx, PositionUpdate{
		UserID: f.user.ID, FileID: audio.ID, Source: models.ReadingSourceWebReader,
		Locator: models.ReadingLocator{Seconds: &seconds}, Percentage: 0.35, OccurredAt: &at,
	})
	require.NoError(t, err)

	reading := f.bookReading(book)
	assert.Nil(t, reading.LastReadDay, "the web player's time is known")
	require.NotNil(t, reading.LastReadAt)
	assert.True(t, at.Equal(*reading.LastReadAt), "got %s", reading.LastReadAt)

	f.daySession(audio, rt, "2026-12-12", 20, 0.35, 0.4)
	reading = f.bookReading(book)
	require.NotNil(t, reading.LastReadDay)
	assert.Equal(t, "2026-12-12", *reading.LastReadDay)
}

// Listening on a finished Read-through, or on no Read-through, isn't the
// Read-through underway's, so a reread that hasn't begun has no last read.
func TestDayOnly_LastReadOnlyCountsTheReadThroughUnderway(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	book := createBook(t, f.db, "Dune")
	audio := f.addFile(book, models.FileTypeM4B)
	finished := f.finished(book, "2026-11-01", "2026-11-20")
	f.daySession(audio, finished, "2026-11-20", 45, 0.9, 1)
	f.daySession(audio, nil, "2026-11-25", 20, 0.5, 0.6)
	seedReadThrough(t, f.db, f.user, book, "2026-12-01", "", models.ReadThroughOutcomeUnderway)

	reading := f.bookReading(book)
	assert.Nil(t, reading.LastReadAt)
	assert.Nil(t, reading.LastReadDay)
}

// Ending a Read-through by hand dates it by the last day it was listened
// to on Audible, not by today, in any time zone.
func TestDayOnly_EndingByHandDatesItByTheLastDayListened(t *testing.T) {
	t.Parallel()
	for _, zone := range []string{"", "Pacific/Auckland", "Pacific/Honolulu"} {
		t.Run(zone, func(t *testing.T) {
			t.Parallel()
			f := newStatsFixture(t)
			if zone != "" {
				f.setTimeZone(zone)
			}
			book := createBook(t, f.db, "Dune")
			audio := f.addFile(book, models.FileTypeM4B)
			rt := seedReadThrough(t, f.db, f.user, book, "2026-12-01", "", models.ReadThroughOutcomeUnderway)
			f.daySession(audio, rt, "2026-12-10", 45, 0.1, 0.9)

			require.NoError(t, NewService(f.db).End(f.ctx, f.user.ID, book.ID, models.ReadThroughOutcomeFinished, "2026-12-20"))

			var ended models.ReadThrough
			require.NoError(t, f.db.NewSelect().Model(&ended).Where("id = ?", rt.ID).Scan(f.ctx))
			require.NotNil(t, ended.EndDay)
			assert.Equal(t, "2026-12-10", *ended.EndDay)
		})
	}
}

// An Unlinked Read-through from an Audible import keeps its sessions with
// no File, and ending it by hand dates it by their last day too.
func TestDayOnly_EndingAnUnlinkedReadThroughDatesItByTheLastDayListened(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	f.setTimeZone("Pacific/Auckland")
	title := "Dune"
	rt := &models.ReadThrough{
		CreatedAt: time.Now(), UpdatedAt: time.Now(), UserID: f.user.ID, BookTitle: &title,
		BeginDay: optDay("2026-12-01"), Outcome: models.ReadThroughOutcomeUnderway,
	}
	_, err := f.db.NewInsert().Model(rt).Exec(f.ctx)
	require.NoError(t, err)
	day := "2026-12-10"
	midnight, err := time.Parse(time.DateOnly, day)
	require.NoError(t, err)
	session := &models.ReadingSession{
		CreatedAt: midnight, UserID: f.user.ID, Source: models.ReadingSourceAudible,
		StartedAt: midnight, EndedAt: midnight, Measured: true, Kind: models.ReadingKindListening,
		Duration: 45 * 60, StartPercentage: 0.1, EndPercentage: 0.9, Day: &day, ReadThroughID: &rt.ID,
	}
	_, err = f.db.NewInsert().Model(session).Exec(f.ctx)
	require.NoError(t, err)
	require.NoError(t, LayOutDays(f.ctx, f.db, f.user.ID, []string{day}))

	require.NoError(t, NewService(f.db).EndReadThrough(f.ctx, rt, models.ReadThroughOutcomeAbandoned, "2026-12-20"))

	var ended models.ReadThrough
	require.NoError(t, f.db.NewSelect().Model(&ended).Where("id = ?", rt.ID).Scan(f.ctx))
	require.NotNil(t, ended.EndDay)
	assert.Equal(t, "2026-12-10", *ended.EndDay)
}

// A placeholder can stand for a time of day that the user's zone skipped,
// as Dhaka's clocks jumped from 23:00 to midnight on 2009-06-19. The
// Session's day is still the day, for Last read and for ending by hand.
func TestDayOnly_LastReadKeepsTheDayAClockChangeSkippedPartOf(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	f.setTimeZone("Asia/Dhaka")
	book := createBook(t, f.db, "Dune")
	audio := f.addFile(book, models.FileTypeM4B)
	rt := seedReadThrough(t, f.db, f.user, book, "2009-06-01", "", models.ReadThroughOutcomeUnderway)
	// Eleven and a half hours from noon end at 23:30, which Dhaka skipped.
	f.daySession(audio, rt, "2009-06-19", 690, 0.1, 0.9)

	reading := f.bookReading(book)
	require.NotNil(t, reading.LastReadDay)
	assert.Equal(t, "2009-06-19", *reading.LastReadDay)

	require.NoError(t, NewService(f.db).End(f.ctx, f.user.ID, book.ID, models.ReadThroughOutcomeFinished, "2009-06-30"))
	var ended models.ReadThrough
	require.NoError(t, f.db.NewSelect().Model(&ended).Where("id = ?", rt.ID).Scan(f.ctx))
	require.NotNil(t, ended.EndDay)
	assert.Equal(t, "2009-06-19", *ended.EndDay)
}

// Reading in Shisho just after midnight on the next day is later than any
// listening that knows only its day before it, even where the placeholder,
// placed in a zone that skipped its time of day, lands after it.
func TestDayOnly_ReadingOnTheNextDayIsLaterThanASkippedTime(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	f.setTimeZone("Asia/Dhaka")
	book := createBook(t, f.db, "Dune")
	audio := f.addFile(book, models.FileTypeM4B)
	rt := seedReadThrough(t, f.db, f.user, book, "2009-06-01", "", models.ReadThroughOutcomeUnderway)
	// Ends at 23:30 on the 19th, which Dhaka skipped, so placed it reads as
	// 00:30 on the 20th.
	f.daySession(audio, rt, "2009-06-19", 690, 0.1, 0.9)
	// 00:15 on the 20th in Dhaka, which was 7 hours ahead of UTC then.
	at := time.Date(2009, 6, 19, 17, 15, 0, 0, time.UTC)
	seconds := 600.0
	_, err := NewService(f.db).UpdatePosition(f.ctx, PositionUpdate{
		UserID: f.user.ID, FileID: audio.ID, Source: models.ReadingSourceWebReader,
		Locator: models.ReadingLocator{Seconds: &seconds}, Percentage: 0.95, OccurredAt: &at,
	})
	require.NoError(t, err)

	reading := f.bookReading(book)
	assert.Nil(t, reading.LastReadDay, "the update on the 20th is later")
	require.NotNil(t, reading.LastReadAt)
	assert.True(t, at.Equal(*reading.LastReadAt), "got %s", reading.LastReadAt)

	require.NoError(t, NewService(f.db).End(f.ctx, f.user.ID, book.ID, models.ReadThroughOutcomeFinished, "2009-06-30"))
	var ended models.ReadThrough
	require.NoError(t, f.db.NewSelect().Model(&ended).Where("id = ?", rt.ID).Scan(f.ctx))
	require.NotNil(t, ended.EndDay)
	assert.Equal(t, "2009-06-20", *ended.EndDay)
}
