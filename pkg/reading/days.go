package reading

import (
	"math"
	"slices"
	"time"
)

// daySeconds is the part of a Reading Session's time that fell on one day,
// a calendar day (YYYY-MM-DD) in the user's time zone. Seconds is whole, so
// a Session's parts add up to its time however they're grouped.
type daySeconds struct {
	Day     string
	Seconds float64
}

// splitByDay divides duration seconds of a Session that ran from start to
// end across the days of loc it touched, in proportion to how much of the
// span fell on each, in whole seconds that add up to duration, each day
// once, in the order the span reached them. A day ends when its date does
// (nextDay), so a day that daylight saving makes 23 or 25 hours long gets
// its true share. A Session with no span, or no time, lands whole on the
// day it started.
func splitByDay(start, end time.Time, duration int, loc *time.Location) []daySeconds {
	start, end = start.In(loc), end.In(loc)
	total := float64(duration)
	if !end.After(start) || duration == 0 {
		return []daySeconds{{Day: start.Format(time.DateOnly), Seconds: total}}
	}
	span := end.Sub(start).Seconds()
	var out []daySeconds
	// Each stretch gets the rounded share up to its end less what the ones
	// before it got, so no rounding is lost or counted twice.
	given := 0.0
	for cur := start; cur.Before(end); {
		next := nextDay(cur)
		if next.After(end) {
			next = end
		}
		upTo := math.Round(total * next.Sub(start).Seconds() / span)
		out = addDaySeconds(out, daySeconds{Day: cur.Format(time.DateOnly), Seconds: upTo - given})
		given = upTo
		cur = next
	}
	return out
}

// addDaySeconds adds part to the day's entry in parts, or as a new one.
func addDaySeconds(parts []daySeconds, part daySeconds) []daySeconds {
	if i := slices.IndexFunc(parts, func(p daySeconds) bool { return p.Day == part.Day }); i >= 0 {
		parts[i].Seconds += part.Seconds
		return parts
	}
	return append(parts, part)
}

// nextDay is the first instant after t whose date in t's zone isn't t's:
// usually the next local midnight. Where clocks skip midnight, or a whole
// date, it's when they jump; where midnight comes twice, the first time;
// where they go back across midnight, the moment the day before returns.
// time.Date can't give those, as it normalizes a skipped midnight
// backwards and picks the later of two. Between two changes of the zone's
// offset local time runs evenly, so the date changes either at midnight in
// that offset or at the change.
func nextDay(t time.Time) time.Time {
	loc := t.Location()
	y, m, d := t.Date()
	for cur := t; ; {
		_, offset := cur.Zone()
		midnight := time.Date(y, m, d+1, 0, 0, 0, 0, time.FixedZone("", offset))
		_, until := cur.ZoneBounds()
		if until.IsZero() || midnight.Before(until) {
			return midnight.In(loc)
		}
		if yy, mm, dd := until.Date(); yy != y || mm != m || dd != d {
			return until
		}
		cur = until
	}
}

// dayRange is a span of calendar days, both ends included, or every day
// when it is unbounded (all time).
type dayRange struct {
	From, To string
}

// yearRange is the days of year, or every day when year is nil.
func yearRange(year *int) dayRange {
	if year == nil {
		return dayRange{}
	}
	from := time.Date(*year, time.January, 1, 0, 0, 0, 0, time.UTC)
	return dayRange{
		From: from.Format(time.DateOnly),
		To:   from.AddDate(1, 0, -1).Format(time.DateOnly),
	}
}

func (r dayRange) all() bool { return r.From == "" }

// contains reports whether day falls in r. An unset day is in only the
// unbounded range.
func (r dayRange) contains(day *string) bool {
	if r.all() {
		return true
	}
	return day != nil && *day >= r.From && *day <= r.To
}

// mayTouch reports whether a span from start to end may touch r in some
// time zone, as instants bounds it: one that can't needn't be split by day.
func (r dayRange) mayTouch(start, end time.Time) bool {
	from, to := r.instants()
	return from == nil || !end.Before(*from) && start.Before(*to)
}

// instants are the UTC instants that bound loading the Sessions that may
// touch r in any time zone: a day's margin on each side, since no zone is a
// day from UTC. Callers trim to r after grouping by day. Both are nil for
// the unbounded range.
func (r dayRange) instants() (*time.Time, *time.Time) {
	if r.all() {
		return nil, nil
	}
	from, _ := time.Parse(time.DateOnly, r.From)
	to, _ := time.Parse(time.DateOnly, r.To)
	from = from.AddDate(0, 0, -1)
	to = to.AddDate(0, 0, 2)
	return &from, &to
}
