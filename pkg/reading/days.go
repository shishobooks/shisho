package reading

import (
	"math"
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
// span fell on each, in whole seconds that add up to duration. Each day ends
// when its date does (nextDay), so a day that daylight saving makes 23 or 25
// hours long gets its true share. A Session with no span lands whole on the
// day it started.
func splitByDay(start, end time.Time, duration int, loc *time.Location) []daySeconds {
	start, end = start.In(loc), end.In(loc)
	total := float64(duration)
	if !end.After(start) {
		return []daySeconds{{Day: start.Format(time.DateOnly), Seconds: total}}
	}
	span := end.Sub(start).Seconds()
	var out []daySeconds
	// Each day gets the rounded share up to its end less what the days
	// before it got, so no rounding is lost or counted twice.
	given := 0.0
	for cur := start; cur.Before(end); {
		next := nextDay(cur)
		if next.After(end) {
			next = end
		}
		upTo := math.Round(total * next.Sub(start).Seconds() / span)
		out = append(out, daySeconds{Day: cur.Format(time.DateOnly), Seconds: upTo - given})
		given = upTo
		cur = next
	}
	return out
}

// nextDay is when the day after t's begins in t's zone: usually the next
// local midnight. Where clocks skip midnight, or a whole date, it's when
// they jump; where midnight comes twice, the first time. time.Date can't
// give those, as it normalizes a skipped midnight backwards and picks the
// later of two. Where clocks once went back across midnight, into the day
// before, the repeated time counts on the later day.
func nextDay(t time.Time) time.Time {
	loc := t.Location()
	y, m, d := t.Date()
	onDay := func(unix int64) bool {
		yy, mm, dd := time.Unix(unix, 0).In(loc).Date()
		return yy == y && mm == m && dd == d
	}
	now := t.Unix()
	guess := time.Date(y, m, d+1, 0, 0, 0, 0, loc).Unix()
	if guess > now && onDay(guess-1) && !onDay(guess) {
		return time.Unix(guess, 0).In(loc)
	}
	// Search between a second on t's date and one after it. Transitions
	// move clocks by at most a few hours, except a skipped date's.
	const step = 3 * 60 * 60
	lo := now
	if guess-step > lo && onDay(guess-step) {
		lo = guess - step
	}
	hi := guess
	for hi <= now || onDay(hi) {
		hi += step
	}
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		if onDay(mid) {
			lo = mid
		} else {
			hi = mid
		}
	}
	return time.Unix(hi, 0).In(loc)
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
