package reading

import (
	"context"
	"slices"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// sessionSpan is what placing a Session's time on days needs.
type sessionSpan struct {
	id         int
	start, end time.Time
	duration   int
	day        *string
	measured   bool
}

// spanned is a Session loaded for Reading Stats.
type spanned interface {
	span() sessionSpan
}

// daySplit places Sessions' time on the days of loc it fell on. A measured
// Session made of page visits that crossed a midnight puts each visit's
// time on its own day, and splits one that crossed it there. Any other is
// split in proportion to its span on each day (splitByDay), or, knowing
// only its day, lands whole on it.
type daySplit struct {
	loc *time.Location
	// visits are the page visits of the Sessions that need them, by id,
	// each with only its start and duration.
	visits map[int][]*models.KOReaderPageRow
}

// loadDaySplit loads, in a few queries, the page visits of those of
// sessions that may touch rng and crossed a midnight in loc.
func loadDaySplit[S spanned](ctx context.Context, db bun.IDB, loc *time.Location, rng dayRange, sessions []S) (daySplit, error) {
	split := daySplit{loc: loc, visits: map[int][]*models.KOReaderPageRow{}}
	var ids []int
	for _, s := range sessions {
		span := s.span()
		if span.measured && span.day == nil && span.duration > 0 && rng.mayTouch(span.start, span.end) &&
			nextDay(span.start.In(loc)).Before(span.end) {
			ids = append(ids, span.id)
		}
	}
	for batch := range slices.Chunk(ids, 500) {
		var rows []*models.KOReaderPageRow
		err := db.NewSelect().
			Model(&rows).
			Column("kpr.reading_session_id", "kpr.started_at", "kpr.duration").
			Where("kpr.reading_session_id IN (?)", bun.List(batch)).
			OrderExpr("kpr.started_at, kpr.id").
			Scan(ctx)
		if err != nil {
			return daySplit{}, errors.WithStack(err)
		}
		for _, r := range rows {
			split.visits[*r.ReadingSessionID] = append(split.visits[*r.ReadingSessionID], r)
		}
	}
	return split, nil
}

// parts is the time of s on each day it touched, in order.
func (d daySplit) parts(s sessionSpan) []daySeconds {
	if visits := d.visits[s.id]; visitsCover(s, visits) {
		var out []daySeconds
		for _, v := range visits {
			for _, part := range splitByDay(v.StartedAt, v.EndedAt(), v.Duration, d.loc) {
				// A visit begins on a day no earlier than the one before
				// it, though one that overlaps a long visit can end earlier.
				if part.Seconds == 0 {
					// A visit KOReader timed at nothing reads nothing that
					// day.
					continue
				}
				i := slices.IndexFunc(out, func(p daySeconds) bool { return p.Day == part.Day })
				if i < 0 {
					out = append(out, part)
				} else {
					out[i].Seconds += part.Seconds
				}
			}
		}
		return out
	}
	return sessionParts(s.start, s.end, s.duration, s.day, d.loc)
}

// visitsCover reports whether visits are all of s's time: their seconds
// are its duration, and they lie within its span, as measureSession sets
// both from them. Ones that aren't, such as some of a Session whose Device
// was deleted with its visits, say nothing of where its time fell.
func visitsCover(s sessionSpan, visits []*models.KOReaderPageRow) bool {
	if len(visits) == 0 {
		return false
	}
	total := 0
	for _, v := range visits {
		if v.StartedAt.Before(s.start) || v.EndedAt().After(s.end) {
			return false
		}
		total += v.Duration
	}
	return total == s.duration
}
