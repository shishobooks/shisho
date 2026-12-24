package shishoapp

import (
	"context"
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/reading"
)

// Reading Stats' Calendar: the same heatmap, month, and day the web's
// Calendar tab shows, with each Book named by its id for the app to find in
// its own catalog.

// feedTries is how many times atFeedCursor counts before giving up on
// naming the cursor.
const feedTries = 3

// atFeedCursor runs count, which reads userID's Reading Stats or Calendar,
// and returns the feed cursor what it read reflects: the latest entry of the
// user's own records, when it was the same before count and after, so every
// change to them the feed sends at or before it was there for count to read,
// and none after it was. Nil when they kept changing; count's last run
// stands.
func (h *handler) atFeedCursor(ctx context.Context, userID int, count func() error) (*int64, error) {
	for range feedTries {
		before, err := h.feed.LastOwn(ctx, userID)
		if err != nil {
			return nil, err
		}
		if err := count(); err != nil {
			return nil, err
		}
		after, err := h.feed.LastOwn(ctx, userID)
		if err != nil {
			return nil, err
		}
		if before == after {
			return &after, nil
		}
	}
	return nil, nil
}

// statsHeatmap sends the user's reading for a year, or the last 12 months,
// a day at a time.
func (h *handler) statsHeatmap(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	var q StatsHeatmapQuery
	if err := c.Bind(&q); err != nil {
		return errors.WithStack(err)
	}
	resp, err := h.reading.StatsHeatmap(c.Request().Context(), user, q.Year)
	if err != nil {
		return err
	}
	out := StatsHeatmapResponse{Today: resp.Today, From: resp.From, To: resp.To, FirstDay: resp.FirstDay,
		Days: make([]StatsDay, 0, len(resp.Days))}
	for _, d := range resp.Days {
		out.Days = append(out.Days, StatsDay{Day: d.Day, ReadingSeconds: d.ReadingSeconds, ListeningSeconds: d.ListeningSeconds})
	}
	return errors.WithStack(c.JSON(http.StatusOK, out))
}

// statsCalendar sends one month of the user's Reading Stats calendar.
func (h *handler) statsCalendar(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	var q StatsCalendarQuery
	if err := c.Bind(&q); err != nil {
		return errors.WithStack(err)
	}
	ctx := c.Request().Context()
	var resp *reading.ReadingStatsCalendarResponse
	cursor, err := h.atFeedCursor(ctx, user.ID, func() (err error) {
		resp, err = h.reading.StatsCalendar(ctx, user, q.Year, q.Month)
		return err
	})
	if err != nil {
		return err
	}
	out := StatsCalendarResponse{Year: resp.Year, Month: resp.Month, Books: bookRefs(resp.Books),
		Days: make([]StatsCalendarDay, 0, len(resp.Days)), FeedCursor: cursor}
	for _, d := range resp.Days {
		day := StatsCalendarDay{Day: d.Day, Books: make([]StatsCalendarDayBook, 0, len(d.Books))}
		for _, b := range d.Books {
			day.Books = append(day.Books, StatsCalendarDayBook{Key: b.Key, Seconds: b.Seconds, Finished: b.Finished})
		}
		out.Days = append(out.Days, day)
	}
	return errors.WithStack(c.JSON(http.StatusOK, out))
}

// statsDay sends one day of the user's Reading Sessions and the
// Read-throughs finished on it.
func (h *handler) statsDay(c echo.Context) error {
	user, err := auth.RequireUser(c)
	if err != nil {
		return err
	}
	var q StatsDayQuery
	if err := c.Bind(&q); err != nil {
		return errors.WithStack(err)
	}
	ctx := c.Request().Context()
	var resp *reading.ReadingStatsDayResponse
	cursor, err := h.atFeedCursor(ctx, user.ID, func() (err error) {
		resp, err = h.reading.StatsDay(ctx, user, q.Day)
		return err
	})
	if err != nil {
		return err
	}
	out := StatsDayResponse{Day: resp.Day, TimeZone: resp.TimeZone, Finished: bookRefs(resp.Finished),
		Sessions: make([]StatsDaySession, 0, len(resp.Sessions)), FeedCursor: cursor}
	for _, s := range resp.Sessions {
		out.Sessions = append(out.Sessions, StatsDaySession{
			ID: s.ID, Book: bookRef(s.Book), StartedAt: s.StartedAt, EndedAt: s.EndedAt, DayOnly: s.DayOnly, Seconds: s.Seconds,
			StartPercentage: s.StartPercentage, EndPercentage: s.EndPercentage, Kind: s.Kind, Source: s.Source,
			Measured: s.Measured, DeviceID: s.DeviceID, DeviceName: s.DeviceName, Pace: optionalPace(s.Pace),
		})
	}
	return errors.WithStack(c.JSON(http.StatusOK, out))
}

func bookRef(in reading.ReadingStatsBookRef) StatsBookRef {
	out := StatsBookRef{Key: in.Key, Title: in.Title, Removed: in.Unlinked}
	if in.Book != nil {
		out.BookID = &in.Book.ID
	}
	return out
}

func bookRefs(in []reading.ReadingStatsBookRef) []StatsBookRef {
	out := make([]StatsBookRef, 0, len(in))
	for _, ref := range in {
		out = append(out, bookRef(ref))
	}
	return out
}
