package reading

import (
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
