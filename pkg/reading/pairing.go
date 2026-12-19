package reading

import (
	"slices"
	"sort"

	"github.com/shishobooks/shisho/pkg/models"
)

// Pass is what the pairing rule reads of a Read-through: its outcome and
// days, each day unknown when nil.
type Pass struct {
	Outcome  string
	BeginDay *string
	EndDay   *string
}

// PassOf is rt as the pairing rule reads it.
func PassOf(rt *models.ReadThrough) Pass {
	return Pass{Outcome: rt.Outcome, BeginDay: rt.BeginDay, EndDay: rt.EndDay}
}

// PassMatch is how two passes pair.
type PassMatch int

const (
	// PassesSeparate are two different passes.
	PassesSeparate PassMatch = iota
	// PassesSame are one pass recorded twice, whose days agree.
	PassesSame
	// PassesConflict are one pass recorded twice, whose days disagree: the
	// user picks whose to keep.
	PassesConflict
)

// ComparePasses is the pairing rule for two passes (ADR 0034). There's no
// tolerance window and no guess about a day being a default.
//
//   - Passes pair only when they have the same outcome.
//   - A pass with no days pairs only with another with none, and they're
//     the same.
//   - Dated passes whose ranges don't overlap are separate. A pass with one
//     day known spans just that day.
//   - Overlapping passes are the same when every day both know is equal,
//     and conflict otherwise.
//
// Two passes underway always pair, as a user has at most one underway per
// Book: they conflict only when both know their begin days and they differ.
func ComparePasses(a, b Pass) PassMatch {
	if a.Outcome != b.Outcome {
		return PassesSeparate
	}
	if a.Outcome == models.ReadThroughOutcomeUnderway {
		if a.BeginDay != nil && b.BeginDay != nil && *a.BeginDay != *b.BeginDay {
			return PassesConflict
		}
		return PassesSame
	}
	aLow, aHigh, aDated := span(a)
	bLow, bHigh, bDated := span(b)
	if !aDated || !bDated {
		if aDated == bDated {
			return PassesSame
		}
		return PassesSeparate
	}
	// Days are YYYY-MM-DD, so they compare as strings.
	if aLow > bHigh || bLow > aHigh {
		return PassesSeparate
	}
	if differ(a.BeginDay, b.BeginDay) || differ(a.EndDay, b.EndDay) {
		return PassesConflict
	}
	return PassesSame
}

// span is the days p covers, from low to high, or false when it has none.
func span(p Pass) (low, high string, dated bool) {
	switch {
	case p.BeginDay != nil && p.EndDay != nil:
		return *p.BeginDay, *p.EndDay, true
	case p.BeginDay != nil:
		return *p.BeginDay, *p.BeginDay, true
	case p.EndDay != nil:
		return *p.EndDay, *p.EndDay, true
	}
	return "", "", false
}

// differ reports whether a and b are both known and not the same day.
func differ(a, b *string) bool {
	return a != nil && b != nil && *a != *b
}

// CombinedDays are the days of kept and other combined into one pass:
// kept's, with any it doesn't know filled in from other, unless that would
// end the pass before it begins.
func CombinedDays(kept, other Pass) PassDays {
	days := PassDays{BeginDay: kept.BeginDay, EndDay: kept.EndDay}
	if days.BeginDay == nil && other.BeginDay != nil && (days.EndDay == nil || *other.BeginDay <= *days.EndDay) {
		days.BeginDay = other.BeginDay
	}
	if days.EndDay == nil && other.EndDay != nil && kept.Outcome != models.ReadThroughOutcomeUnderway &&
		(days.BeginDay == nil || *other.EndDay >= *days.BeginDay) {
		days.EndDay = other.EndDay
	}
	return days
}

// Pairing is the pass of existing an incoming pass pairs with, and how;
// Existing is -1 when it pairs with none.
type Pairing struct {
	Existing int
	Match    PassMatch
}

// PairPasses pairs each of incoming with at most one of existing, such as a
// Book's Read-throughs, and each of existing with at most one of incoming.
// The earliest incoming pass is paired first, and each takes the earliest
// unpaired pass it's the same as, or failing that, the earliest it
// conflicts with. The result is in incoming's order.
func PairPasses(existing, incoming []Pass) []Pairing {
	pairings := make([]Pairing, len(incoming))
	taken := make([]bool, len(existing))
	existingOrder := earliestFirst(existing)
	for _, i := range earliestFirst(incoming) {
		pairings[i] = Pairing{Existing: -1}
		conflict := -1
		for _, j := range existingOrder {
			if taken[j] {
				continue
			}
			switch ComparePasses(incoming[i], existing[j]) {
			case PassesSame:
				pairings[i] = Pairing{Existing: j, Match: PassesSame}
			case PassesConflict:
				if conflict < 0 {
					conflict = j
				}
			case PassesSeparate:
			}
			if pairings[i].Existing >= 0 {
				break
			}
		}
		if pairings[i].Existing < 0 && conflict >= 0 {
			pairings[i] = Pairing{Existing: conflict, Match: PassesConflict}
		}
		if pairings[i].Existing >= 0 {
			taken[pairings[i].Existing] = true
		}
	}
	return pairings
}

// earliestFirst is the indexes of passes from the earliest to begin, by the
// first day each knows, to the latest, with undated ones last, each in
// their order.
func earliestFirst(passes []Pass) []int {
	order := make([]int, len(passes))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(x, y int) bool {
		xLow, _, xDated := span(passes[order[x]])
		yLow, _, yDated := span(passes[order[y]])
		if xDated != yDated {
			return xDated
		}
		return xLow < yLow
	})
	return order
}

// mergedPassOf is p as a Read-through keeps it in MergedPasses.
func mergedPassOf(p Pass) models.ReadThroughPass {
	return models.ReadThroughPass{Outcome: p.Outcome, BeginDay: p.BeginDay, EndDay: p.EndDay}
}

// hasMergedPass reports whether merged holds p, by its outcome and days.
func hasMergedPass(merged []models.ReadThroughPass, p Pass) bool {
	return slices.ContainsFunc(merged, func(m models.ReadThroughPass) bool {
		return m.Outcome == p.Outcome && sameDay(m.BeginDay, p.BeginDay) && sameDay(m.EndDay, p.EndDay)
	})
}

// mergePass is merged with p added, when kept, the pass the Read-through
// keeps, has p's outcome but isn't the same pass as p by the pairing rule:
// a later import of p pairs with it by MergedPasses rather than being
// added again. It reports whether it added p.
func mergePass(merged []models.ReadThroughPass, p, kept Pass) ([]models.ReadThroughPass, bool) {
	if p.Outcome != kept.Outcome || ComparePasses(p, kept) == PassesSame || hasMergedPass(merged, p) {
		return merged, false
	}
	return append(slices.Clone(merged), mergedPassOf(p)), true
}

// pairKnown pairs incoming with existing as PairPasses does, after first
// pairing each incoming pass with one of existing the user said once is
// the same (merged[j] are existing[j]'s MergedPasses). known says which
// pairings that is, which change nothing.
func pairKnown(existing []Pass, merged [][]models.ReadThroughPass, incoming []Pass) ([]Pairing, []bool) {
	pairings := make([]Pairing, len(incoming))
	known := make([]bool, len(incoming))
	taken := make([]bool, len(existing))
	for _, k := range earliestFirst(incoming) {
		pairings[k] = Pairing{Existing: -1}
		for j := range existing {
			// Only while it has the outcome it had then: a pass underway
			// the reader has since finished is a pass of its own.
			if !taken[j] && existing[j].Outcome == incoming[k].Outcome && hasMergedPass(merged[j], incoming[k]) {
				pairings[k] = Pairing{Existing: j, Match: PassesSame}
				known[k], taken[j] = true, true
				break
			}
		}
	}
	var restExisting, restIncoming []Pass
	var existingAt, incomingAt []int
	for j, p := range existing {
		if !taken[j] {
			restExisting = append(restExisting, p)
			existingAt = append(existingAt, j)
		}
	}
	for k, p := range incoming {
		if !known[k] {
			restIncoming = append(restIncoming, p)
			incomingAt = append(incomingAt, k)
		}
	}
	for i, pairing := range PairPasses(restExisting, restIncoming) {
		if pairing.Existing >= 0 {
			pairing.Existing = existingAt[pairing.Existing]
		}
		pairings[incomingAt[i]] = pairing
	}
	return pairings, known
}

// pairUndated pairs, once the pairing rule has paired all it can, each of
// incoming at the places unpaired that ended with no days with the
// earliest of existing that has days, the same outcome, and nothing paired
// with it (paired), and each that has days with the first such of existing
// with none (the note on ADR 0034). The earliest incoming pass pairs first,
// and each pairs with at most one. It returns, for each incoming pass that
// pairs, existing's place.
func pairUndated(existing []Pass, paired []bool, incoming []Pass, unpaired []int) map[int]int {
	out := map[int]int{}
	taken := slices.Clone(paired)
	existingOrder := earliestFirst(existing)
	for _, k := range earliestFirst(incoming) {
		if !slices.Contains(unpaired, k) || !ended(incoming[k]) {
			continue
		}
		_, _, dated := span(incoming[k])
		for _, j := range existingOrder {
			if _, _, hasDays := span(existing[j]); taken[j] || hasDays == dated || existing[j].Outcome != incoming[k].Outcome {
				continue
			}
			out[k] = j
			taken[j] = true
			break
		}
	}
	return out
}

// ended reports whether p is finished or abandoned.
func ended(p Pass) bool {
	return p.Outcome == models.ReadThroughOutcomeFinished || p.Outcome == models.ReadThroughOutcomeAbandoned
}
