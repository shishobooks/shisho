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
// Session made of timed parts that crossed a midnight puts each part's time
// on its own day, and splits one that crossed it there. Its parts are the
// KOReader plugin's page visits, or the sessions CrossInk sent for one
// sitting (RecordSessionPiece). Any other is split in proportion to its span on
// each day (splitByDay), or, knowing only its day, lands whole on it.
type daySplit struct {
	loc *time.Location
	// visits are the timed parts of the Sessions that need them, by id.
	visits map[int][]visit
}

// visit is one timed part of a measured Session: a page visit, or a session
// CrossInk sent for a sitting.
type visit struct {
	StartedAt, EndedAt time.Time
	Seconds            int
}

// loadDaySplit loads, in a few queries, the page visits of those of
// sessions that may touch rng and crossed a midnight in loc.
func loadDaySplit[S spanned](ctx context.Context, db bun.IDB, loc *time.Location, rng dayRange, sessions []S) (daySplit, error) {
	split := daySplit{loc: loc, visits: map[int][]visit{}}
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
			split.visits[*r.ReadingSessionID] = append(split.visits[*r.ReadingSessionID], visit{
				StartedAt: r.StartedAt, EndedAt: r.EndedAt(), Seconds: r.Duration,
			})
		}
		var pieces []*models.CrossInkSession
		err = db.NewSelect().
			Model(&pieces).
			Column("cis.reading_session_id", "cis.started_at", "cis.ended_at", "cis.seconds").
			Where("cis.reading_session_id IN (?)", bun.List(batch)).
			OrderExpr("cis.started_at, cis.session_id").
			Scan(ctx)
		if err != nil {
			return daySplit{}, errors.WithStack(err)
		}
		for _, p := range pieces {
			split.visits[*p.ReadingSessionID] = append(split.visits[*p.ReadingSessionID], visit{
				StartedAt: p.StartedAt, EndedAt: p.EndedAt, Seconds: p.Seconds,
			})
		}
	}
	return split, nil
}

// parts is the time of s on each day it touched, in order.
func (d daySplit) parts(s sessionSpan) []daySeconds {
	if visits := d.visits[s.id]; visitsCover(s, visits) {
		var out []daySeconds
		for _, v := range visits {
			for _, part := range splitByDay(v.StartedAt, v.EndedAt, v.Seconds, d.loc) {
				if part.Seconds == 0 {
					// A visit KOReader timed at nothing reads nothing that
					// day.
					continue
				}
				out = addDaySeconds(out, part)
			}
		}
		return out
	}
	return sessionParts(s.start, s.end, s.duration, s.day, d.loc)
}

// visitsCover reports whether visits are all of s's time: their seconds
// are its duration, and they lie within its span, as measureSession and
// joinSitting set both from them. Ones that aren't, such as some of a
// Session whose Device was deleted with its visits, say nothing of where its
// time fell.
func visitsCover(s sessionSpan, visits []visit) bool {
	if len(visits) == 0 {
		return false
	}
	total := 0
	for _, v := range visits {
		if v.StartedAt.Before(s.start) || v.EndedAt.After(s.end) {
			return false
		}
		total += v.Seconds
	}
	return total == s.duration
}
