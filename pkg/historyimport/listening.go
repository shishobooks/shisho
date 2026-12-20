package historyimport

import (
	"cmp"
	"context"
	"math"
	"slices"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
)

// rowListening is what an Audible row's listening comes to against what
// the user has now, after the user's corrections: which of its stretches
// are new, its passes, with listening after a finish as one of its own when
// it's made one, the Read-through each pass already is, how each ended, and
// whether it combines with other titles as parts of one book.
type rowListening struct {
	rowID int
	keys  []string
	// isNew is whether the user has no Session of each stretch yet.
	isNew []bool
	// passes and finishes are the row's passes and how Shisho decided each
	// ended, and stretches its stretches, each on its pass. extra is the
	// place in passes of listening after a finish the user made a pass of
	// its own, -1 for none. going is whether the last pass is still going,
	// as the user said, which the listening after its finish is part of.
	passes    []models.HistoryImportPass
	finishes  []string
	stretches []models.HistoryImportStretch
	extra     int
	going     bool
	// identified are, by pass, the Read-through an earlier import of the
	// pass's listening made, 0 for none, with its outcome, newIn whether
	// the pass has listening the user has no Session of, and newEnd the
	// last day of it.
	identified        []int
	identifiedOutcome []string
	newIn             []bool
	newEnd            []string
	// outcomes are each pass's outcome: the export's, the one the user
	// chose instead, or for one that stopped partway, the one decided for
	// it, empty until the user answers. asks says whether the user is
	// asked, and fromShisho whether the outcome is a Read-through's of
	// Shisho's instead.
	outcomes   []string
	asks       []bool
	fromShisho []bool
	// offset is where a numbered part begins in the whole book, from the
	// lengths of the parts before it going to the same Book.
	offset int
	// leftOut is a title too brief to count that stays out of the import.
	leftOut bool
	// parts are the titles going to the row's Book with it, nil when it's
	// the only one.
	parts *partsGroup
}

// partsGroup is the Audible titles going to one Book, which combine as
// parts of one book or stay separate.
type partsGroup struct {
	combined, numbered bool
	// lead is the row whose outcome choices are for the combined passes:
	// the earliest part.
	lead int
	// passes and the rest are the combined passes', as rowListening's are
	// a row's, and empty unless combined.
	passes     []models.HistoryImportPass
	finishes   []string
	identified []int
	freshEnd   []string
	outcomes   []string
	asks       []bool
	fromShisho []bool
}

// combined reports whether the row brings its parts' combined passes.
func (l *rowListening) combined() bool {
	return l != nil && l.parts != nil && l.parts.combined
}

// leads reports whether the row's outcome choices are for combined passes.
func (l *rowListening) leads() bool {
	return l.combined() && l.parts.lead == l.rowID
}

// needsOutcome reports whether a pass is still waiting on the user's
// answer.
func (l *rowListening) needsOutcome() bool {
	switch {
	case l == nil || l.leftOut:
		return false
	case l.combined():
		return l.leads() && slices.Contains(l.parts.outcomes, "")
	}
	return slices.Contains(l.outcomes, "")
}

// choicePasses is how many passes the row's choices are for: its own, or
// its parts' combined.
func (l *rowListening) choicePasses() int {
	if l.combined() {
		return len(l.parts.passes)
	}
	return len(l.passes)
}

// choiceOutcomes are the outcomes of the passes the row's choices are
// for.
func (l *rowListening) choiceOutcomes() []string {
	if l.combined() {
		return l.parts.outcomes
	}
	return l.outcomes
}

// asksAt reports whether the pass at pass, by the place its choices are at,
// asks how it went.
func (l *rowListening) asksAt(pass int) bool {
	if l.combined() {
		return l.parts.asks[pass]
	}
	return l.asks[pass]
}

// passFromShisho reports whether the outcome of pass, by the place its
// choices are at, is a Read-through's of Shisho's.
func (l *rowListening) passFromShisho(pass int) bool {
	if l.combined() {
		return l.parts.fromShisho[pass]
	}
	return l.fromShisho[pass]
}

// listenings works out each Audible row's listening against what the user
// has, by row id. rows are every row of the draft, as titles going to one
// Book combine.
func (s *Service) listenings(ctx context.Context, userID int, rows []*models.HistoryImportRow) (map[int]*rowListening, error) {
	out := map[int]*rowListening{}
	var keys []string
	for _, row := range rows {
		listening := row.Data.Listening
		if listening == nil {
			continue
		}
		l := &rowListening{rowID: row.ID, keys: make([]string, len(row.Stretches)), isNew: make([]bool, len(row.Stretches)), extra: -1}
		for i, st := range row.Stretches {
			l.keys[i] = reading.StretchKey(listening.ASIN, st)
		}
		keys = append(keys, l.keys...)
		out[row.ID] = l
	}
	if len(out) == 0 {
		return out, nil
	}
	known, err := s.reading.KnownStretches(ctx, userID, keys)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		l := out[row.ID]
		if l == nil {
			continue
		}
		// Listening an earlier import put on another Book is new to the one
		// the row goes to now.
		knownAt := func(i int) (reading.KnownStretch, bool) {
			k, ok := known[l.keys[i]]
			if ok && row.Target != nil && !k.On(rowBook(row)) {
				return k, false
			}
			return k, ok
		}
		l.leftOut = leftOut(row, l, known)
		l.passes = slices.Clone(row.Data.Passes)
		l.finishes = make([]string, len(l.passes))
		for p := range l.finishes {
			l.finishes[p] = models.HistoryImportFinishNone
			if fs := row.Data.Listening.Finishes; p < len(fs) {
				l.finishes[p] = fs[p]
			}
		}
		l.stretches = slices.Clone(row.Stretches)
		choices := passChoices(row)
		switch {
		case stillGoing(row, choices, knownAt):
			l.goOn()
		case extraPass(row, knownAt):
			l.addExtraPass(row.Data.Listening.LengthSeconds)
		}

		passes := l.passes
		l.identified = make([]int, len(passes))
		l.identifiedOutcome = make([]string, len(passes))
		l.newIn = make([]bool, len(passes))
		l.newEnd = make([]string, len(passes))
		l.outcomes = make([]string, len(passes))
		l.asks = make([]bool, len(passes))
		l.fromShisho = make([]bool, len(passes))
		for i, st := range l.stretches {
			k, ok := knownAt(i)
			l.isNew[i] = !ok
			if st.Pass < 0 || st.Pass >= len(passes) {
				continue
			}
			if !ok {
				l.newIn[st.Pass] = true
				l.newEnd[st.Pass] = max(l.newEnd[st.Pass], st.EndDay)
				continue
			}
			// A stretch an earlier import held on another pass's
			// Read-through, as listening after a finish that has since
			// become a reread, doesn't make this pass that one.
			if k.ReadThroughID != nil && l.identified[st.Pass] == 0 && !slices.Contains(l.identified, *k.ReadThroughID) {
				l.identified[st.Pass] = *k.ReadThroughID
				l.identifiedOutcome[st.Pass] = k.Outcome
			}
		}
		for p, pass := range passes {
			choice := ""
			if p < len(choices) {
				choice = lastUnderway(choices[p].Outcome, p, len(passes), l.outcomes[:p])
			}
			// A Read-through an earlier import made of the pass keeps its
			// outcome until there's new listening, and one finished since
			// stays finished.
			// One still going that listening after its finish goes on stays
			// going, unless the user says so here, which they can change.
			going := l.going && p == len(passes)-1 && l.identifiedOutcome[p] == models.ReadThroughOutcomeUnderway && choice == ""
			if l.identified[p] != 0 && (l.identifiedOutcome[p] == models.ReadThroughOutcomeFinished || !l.newIn[p] || going) {
				l.outcomes[p] = l.identifiedOutcome[p]
				l.fromShisho[p] = true
				continue
			}
			// A finish Shisho worked out holds unless the user changed it.
			if pass.Outcome != "" {
				l.outcomes[p] = cmp.Or(choice, pass.Outcome)
				continue
			}
			// The Book's ended Read-through over the same days says how a
			// pass that stopped partway went. Listening after a finish the
			// user made a pass of its own falls in the finished pass's days,
			// whose Read-through doesn't say how it went.
			if l.identified[p] == 0 && p != l.extra {
				outcome, err := s.endedOverlapping(ctx, userID, row, pass)
				if err != nil {
					return nil, err
				}
				if outcome != "" {
					l.outcomes[p] = outcome
					l.fromShisho[p] = true
					continue
				}
			}
			l.asks[p] = true
			l.outcomes[p] = choice
		}
	}
	partOffsets(rows, out)
	if err := s.combineParts(ctx, userID, rows, out); err != nil {
		return nil, err
	}
	return out, nil
}

// lastUnderway is choice for the pass at p of n, unless it's underway and
// p isn't the last, or a pass before it, with outcomes before, is
// underway: a Book has one Read-through underway at most, and only a
// finish ends a pass, so one with another after it has ended. A pass can
// gain one after it when listening after a finish becomes a pass of its
// own, or titles combine, and one before it can be a Read-through Shisho
// has underway.
func lastUnderway(choice string, p, n int, before []string) string {
	if choice == models.ReadThroughOutcomeUnderway && (p != n-1 || slices.Contains(before, models.ReadThroughOutcomeUnderway)) {
		return ""
	}
	return choice
}

// endedOverlapping is the outcome of the ended Read-through of the Book
// row goes to over pass's days, empty for none.
func (s *Service) endedOverlapping(ctx context.Context, userID int, row *models.HistoryImportRow, pass models.HistoryImportPass) (string, error) {
	book := rowBook(row)
	if book == nil || pass.BeginDay == nil || pass.EndDay == nil {
		return "", nil
	}
	return s.reading.EndedOutcomeOverlapping(ctx, userID, *book, *pass.BeginDay, *pass.EndDay)
}

// leftOut reports whether row's title stays out of the import: one too
// brief to count does, unless the user brought it in or an earlier import
// did.
func leftOut(row *models.HistoryImportRow, l *rowListening, known map[string]reading.KnownStretch) bool {
	if row.LeftOut != nil {
		return *row.LeftOut
	}
	if !row.Data.Listening.LeftOut {
		return false
	}
	for _, key := range l.keys {
		if _, ok := known[key]; ok {
			return false
		}
	}
	return true
}

// extraPass reports whether row's listening after a finish is a pass of
// its own: as the user chose, or else when an earlier import made it a
// Read-through none of the row's passes is.
func extraPass(row *models.HistoryImportRow, knownAt func(i int) (reading.KnownStretch, bool)) bool {
	if !slices.ContainsFunc(row.Stretches, func(st models.HistoryImportStretch) bool { return st.Pass < 0 }) {
		return false
	}
	if row.ExtraPass != nil {
		return *row.ExtraPass
	}
	passReadThroughs := map[int]bool{}
	for i, st := range row.Stretches {
		if k, ok := knownAt(i); ok && st.Pass >= 0 && k.ReadThroughID != nil {
			passReadThroughs[*k.ReadThroughID] = true
		}
	}
	for i, st := range row.Stretches {
		if k, ok := knownAt(i); ok && st.Pass < 0 && k.ReadThroughID != nil && !passReadThroughs[*k.ReadThroughID] {
			return true
		}
	}
	return false
}

// stillGoing reports whether row's last pass is still going, though
// Shisho worked out it finished, so its listening after the finish goes on
// with it: as the user said (choices), here or in an earlier import whose
// Read-through of it is still going. That Read-through is one the user said
// was going despite the finish only when the pass has no new listening: a
// pass whose new listening finishes it is finished now. Listening the user
// made a pass of its own stays one.
func stillGoing(row *models.HistoryImportRow, choices []models.HistoryImportRowPassChoice, knownAt func(i int) (reading.KnownStretch, bool)) bool {
	last := len(row.Data.Passes) - 1
	if last < 0 || row.ExtraPass != nil && *row.ExtraPass || !hasAfter(row.Stretches, last) {
		return false
	}
	if last < len(choices) && choices[last].Outcome == models.ReadThroughOutcomeUnderway {
		return true
	}
	going := false
	for i, st := range row.Stretches {
		if st.Pass != last {
			continue
		}
		k, ok := knownAt(i)
		if !ok {
			return false
		}
		going = going || k.ReadThroughID != nil && k.Outcome == models.ReadThroughOutcomeUnderway
	}
	return going
}

// hasAfter reports whether stretches have listening after pass's finish
// that isn't a pass of its own.
func hasAfter(stretches []models.HistoryImportStretch, pass int) bool {
	return slices.ContainsFunc(stretches, func(st models.HistoryImportStretch) bool { return st.Pass < 0 && st.Holder == pass })
}

// goOn puts the listening after the last pass's finish on that pass, which
// is still going. Listening after an earlier pass's finish stays after it.
func (l *rowListening) goOn() {
	last := len(l.passes) - 1
	l.going = true
	for i, st := range l.stretches {
		if st.Pass >= 0 || st.Holder != last {
			continue
		}
		l.stretches[i].Pass, l.stretches[i].Holder = last, last
		if end := l.passes[last].EndDay; end == nil || st.EndDay > *end {
			l.passes[last].EndDay = &l.stretches[i].EndDay
		}
	}
}

// addExtraPass makes the listening after a finish a pass of its own, after
// the row's: from its first day to its last, finished when it reached the
// end, and otherwise asking how it went.
func (l *rowListening) addExtraPass(lengthSeconds int) {
	var begin, end string
	var furthest int64
	l.extra = len(l.passes)
	for i, st := range l.stretches {
		if st.Pass >= 0 {
			continue
		}
		if begin == "" || st.Day < begin {
			begin = st.Day
		}
		end = max(end, st.EndDay)
		furthest = max(furthest, st.EndMS)
		l.stretches[i].Pass, l.stretches[i].Holder = l.extra, l.extra
	}
	pass := models.HistoryImportPass{BeginDay: &begin, EndDay: &end}
	finish := models.HistoryImportFinishNone
	if lengthSeconds > 0 && float64(furthest) >= finishShare*float64(lengthSeconds)*1000 {
		pass.Outcome, finish = models.ReadThroughOutcomeFinished, models.HistoryImportFinishEnd
	}
	l.passes = append(l.passes, pass)
	l.finishes = append(l.finishes, finish)
}

// combineParts groups the Audible titles going to each Book and, where
// they combine, works out their combined passes: titles that each say which
// part of a book they are combine unless the user keeps them separate, and
// others stay separate unless the user combines them. Where the draft
// doesn't say, an earlier import does: titles whose listening it put on one
// Read-through combined, and ones it put on several didn't.
func (s *Service) combineParts(ctx context.Context, userID int, rows []*models.HistoryImportRow, out map[int]*rowListening) error {
	byBook := map[int][]*models.HistoryImportRow{}
	var books []int
	for _, row := range rows {
		l, book := out[row.ID], rowBook(row)
		if l == nil || l.leftOut || book == nil {
			continue
		}
		if _, ok := byBook[*book]; !ok {
			books = append(books, *book)
		}
		byBook[*book] = append(byBook[*book], row)
	}
	for _, book := range books {
		members := byBook[book]
		if len(members) < 2 {
			continue
		}
		g := &partsGroup{numbered: allNumbered(members), lead: members[0].ID}
		if g.numbered {
			g.lead = slices.MinFunc(members, func(a, b *models.HistoryImportRow) int {
				return a.Data.Listening.Part - b.Data.Listening.Part
			}).ID
		}
		g.combined = g.numbered
		if i := slices.IndexFunc(members, func(r *models.HistoryImportRow) bool { return r.CombineParts != nil }); i >= 0 {
			g.combined = *members[i].CombineParts
		} else if combined, ok := combinedBefore(members, out); ok {
			g.combined = combined
		}
		for _, row := range members {
			out[row.ID].parts = g
		}
		if !g.combined {
			continue
		}
		g.combine(members, out)
		// The Book's ended Read-through over the same days says how
		// combined listening that isn't finished went, as for one title,
		// and not how listening after a finish went.
		overlapping := map[int]string{}
		for k, pass := range g.passes {
			extra := slices.ContainsFunc(members, func(r *models.HistoryImportRow) bool { return out[r.ID].extra == k })
			if !g.asks[k] || g.identified[k] != 0 || extra {
				continue
			}
			outcome, err := s.endedOverlapping(ctx, userID, members[0], pass)
			if err != nil {
				return err
			}
			if outcome != "" {
				overlapping[k] = outcome
			}
		}
		g.endedOverlapping(overlapping)
		// Listening after the combined finish the user says is still going
		// is part of it, as for one title. The days it adds don't change
		// what the Book's Read-throughs said about the days before.
		if last := len(g.passes) - 1; last >= 0 && g.outcomes[last] == models.ReadThroughOutcomeUnderway {
			folded := false
			for _, row := range members {
				l := out[row.ID]
				if len(l.passes) == last+1 && !l.going && l.extra < 0 && hasAfter(l.stretches, last) {
					l.goOn()
					folded = true
				}
			}
			if folded {
				g.combine(members, out)
				g.endedOverlapping(overlapping)
			}
		}
	}
	return nil
}

// endedOverlapping gives the combined passes at the places in outcomes
// how the Book's ended Read-through over the same days says they went.
func (g *partsGroup) endedOverlapping(outcomes map[int]string) {
	for k, outcome := range outcomes {
		g.passes[k].Outcome, g.outcomes[k] = outcome, outcome
		g.asks[k], g.fromShisho[k] = false, true
	}
}

// allNumbered reports whether rows each say which part of one book they
// are, no two the same part.
func allNumbered(rows []*models.HistoryImportRow) bool {
	parts := rows[0].Data.Listening.Parts
	seen := map[int]bool{}
	for _, row := range rows {
		listening := row.Data.Listening
		if listening.Parts < 2 || listening.Parts != parts || listening.Part < 1 || seen[listening.Part] {
			return false
		}
		seen[listening.Part] = true
	}
	return true
}

// combinedBefore reports whether an earlier import combined rows' titles:
// it put two of them on one Read-through. It's false for one that put two
// on Read-throughs of their own, and ok is false when it saw one at most.
func combinedBefore(rows []*models.HistoryImportRow, out map[int]*rowListening) (combined, ok bool) {
	owner := map[int]int{}
	seen := 0
	for _, row := range rows {
		identified := false
		for _, id := range out[row.ID].identified {
			if id == 0 {
				continue
			}
			identified = true
			if other, ok := owner[id]; ok && other != row.ID {
				return true, true
			}
			owner[id] = row.ID
		}
		if identified {
			seen++
		}
	}
	return false, seen >= 2
}

// combine works out the combined passes of rows: each from the earliest
// begin day of the parts' passes in its place to the latest end day,
// finished only when every part finished one there, and otherwise asking
// the lead row how it went.
func (g *partsGroup) combine(rows []*models.HistoryImportRow, out map[int]*rowListening) {
	n := 0
	var choices []models.HistoryImportRowPassChoice
	for _, row := range rows {
		n = max(n, len(out[row.ID].passes))
		if row.ID == g.lead {
			choices = passChoices(row)
		}
	}
	g.passes = make([]models.HistoryImportPass, n)
	g.finishes = make([]string, n)
	g.identified = make([]int, n)
	g.freshEnd = make([]string, n)
	g.outcomes = make([]string, n)
	g.asks = make([]bool, n)
	g.fromShisho = make([]bool, n)
	for k := range n {
		var pass models.HistoryImportPass
		finished, newIn, going, identifiedOutcome := true, false, false, ""
		have := map[int]bool{}
		for _, row := range rows {
			l := out[row.ID]
			if k >= len(l.passes) {
				finished = false
				continue
			}
			p := l.passes[k]
			if p.BeginDay != nil && (pass.BeginDay == nil || *p.BeginDay < *pass.BeginDay) {
				pass.BeginDay = p.BeginDay
			}
			if p.EndDay != nil && (pass.EndDay == nil || *p.EndDay > *pass.EndDay) {
				pass.EndDay = p.EndDay
			}
			if p.Outcome != models.ReadThroughOutcomeFinished {
				finished = false
			}
			have[row.Data.Listening.Part] = true
			newIn = newIn || l.newIn[k]
			g.freshEnd[k] = max(g.freshEnd[k], l.newEnd[k])
			going = going || l.going && k == n-1
			if g.identified[k] == 0 && l.identified[k] != 0 {
				g.identified[k], identifiedOutcome = l.identified[k], l.identifiedOutcome[k]
			}
		}
		// Numbered parts are finished only when every part the titles count
		// is there.
		if g.numbered {
			for part := 1; part <= rows[0].Data.Listening.Parts; part++ {
				finished = finished && have[part]
			}
		}
		choice := ""
		if k < len(choices) {
			choice = lastUnderway(choices[k].PartsOutcome, k, n, g.outcomes[:k])
		}
		g.finishes[k] = models.HistoryImportFinishNone
		if finished {
			g.finishes[k] = models.HistoryImportFinishEnd
		}
		// As for one title, one still going that listening after its finish
		// goes on stays going, unless the user says so here.
		going = going && identifiedOutcome == models.ReadThroughOutcomeUnderway && choice == ""
		switch {
		case g.identified[k] != 0 && (identifiedOutcome == models.ReadThroughOutcomeFinished || !newIn || going):
			g.outcomes[k], g.fromShisho[k] = identifiedOutcome, true
		case finished:
			g.outcomes[k] = cmp.Or(choice, models.ReadThroughOutcomeFinished)
		default:
			g.outcomes[k], g.asks[k] = choice, true
		}
		pass.Outcome = g.outcomes[k]
		g.passes[k] = pass
	}
}

// partOffsets sets where each numbered part going to a Book begins in the
// whole book: after the lengths of the parts before it going there.
func partOffsets(rows []*models.HistoryImportRow, out map[int]*rowListening) {
	for _, row := range rows {
		l, listening := out[row.ID], row.Data.Listening
		if l == nil || listening.Parts < 2 || row.TargetBookID == nil {
			continue
		}
		for _, other := range rows {
			o := other.Data.Listening
			if o == nil || other.ID == row.ID || other.TargetBookID == nil || *other.TargetBookID != *row.TargetBookID ||
				o.Parts != listening.Parts || o.Part >= listening.Part {
				continue
			}
			l.offset += o.LengthSeconds
		}
	}
}

// importPasses are a row's passes as applying brings them: each with the
// outcome decided for it, and a pass still waiting on the user's answer
// left out. Only the last pass can be waiting, as only a finish ends one.
// Titles that combine as parts each bring the combined passes, which
// applying makes one Read-through of.
func importPasses(row *models.HistoryImportRow, l *rowListening) []models.HistoryImportPass {
	if l == nil {
		return row.Data.Passes
	}
	passes, outcomes := l.passes, l.outcomes
	if l.combined() {
		passes, outcomes = l.parts.passes, l.parts.outcomes
	}
	var out []models.HistoryImportPass
	for p, pass := range passes {
		if outcomes[p] == "" {
			break
		}
		pass.Outcome = outcomes[p]
		if pass.Outcome == models.ReadThroughOutcomeUnderway {
			pass.EndDay = nil
		}
		out = append(out, pass)
	}
	return out
}

// importIdentified are, by pass, the Read-throughs the first n passes
// importPasses brings already are.
func importIdentified(l *rowListening, n int) []int {
	if l.combined() {
		return l.parts.identified[:n]
	}
	return l.identified[:n]
}

// importFreshEnd are, by pass, the last day of the listening of the first
// n passes importPasses brings the user has no Session of, empty for none.
func importFreshEnd(l *rowListening, n int) []string {
	if l.combined() {
		return l.parts.freshEnd[:n]
	}
	return l.newEnd[:n]
}

// importBorrowed are, by pass, whether the first n passes importPasses
// brings are other titles': combined passes the row's own listening has no
// pass at.
func importBorrowed(l *rowListening, n int) []bool {
	out := make([]bool, n)
	if l.combined() {
		for k := range out {
			out[k] = k >= len(l.passes)
		}
	}
	return out
}

// importListening is row's listening as the reading service records it.
func importListening(row *models.HistoryImportRow, l *rowListening) *reading.ImportListening {
	listening := row.Data.Listening
	if listening == nil {
		return nil
	}
	return &reading.ImportListening{
		ASIN:          listening.ASIN,
		LengthSeconds: listening.LengthSeconds,
		Parts:         listening.Parts,
		OffsetSeconds: l.offset,
		Stretches:     l.stretches,
	}
}

// listeningPass is what the review shows of a pass.
func listeningPass(pass models.HistoryImportPass, finish, outcome string, asks, fromShisho bool) HistoryImportListeningPass {
	out := HistoryImportListeningPass{
		BeginDay:   pass.BeginDay,
		EndDay:     pass.EndDay,
		Finish:     finish,
		Outcome:    outcome,
		Asks:       asks,
		FromShisho: fromShisho,
	}
	if outcome == models.ReadThroughOutcomeUnderway {
		out.EndDay = nil
	}
	return out
}

// listeningResponse is what the review shows of a row's listening.
func listeningResponse(l *rowListening) *HistoryImportRowListening {
	if l == nil {
		return nil
	}
	out := &HistoryImportRowListening{Passes: make([]HistoryImportListeningPass, len(l.passes))}
	for p, pass := range l.passes {
		out.Passes[p] = listeningPass(pass, l.finishes[p], l.outcomes[p], l.asks[p], l.fromShisho[p])
		out.Passes[p].Extra = p == l.extra
	}
	for i, st := range l.stretches {
		// Rounded as applying rounds each session's time.
		seconds := int(math.Round(float64(st.DurationMS) / 1000))
		if out.FirstDay == "" || st.Day < out.FirstDay {
			out.FirstDay = st.Day
		}
		if st.EndDay > out.LastDay {
			out.LastDay = st.EndDay
		}
		out.Seconds += seconds
		out.Sessions++
		if l.isNew[i] {
			out.NewSessions++
		}
		if st.Pass >= 0 && st.Pass < len(out.Passes) {
			out.Passes[st.Pass].Seconds += seconds
			out.Passes[st.Pass].Sessions++
			continue
		}
		out.Extra.Seconds += seconds
		out.Extra.Sessions++
	}
	return out
}

// partsResponse is what the review shows of the titles going to a Book
// with l's row, nil when it's the only one.
func partsResponse(l *rowListening) *HistoryImportCardParts {
	if l == nil || l.parts == nil {
		return nil
	}
	g := l.parts
	out := &HistoryImportCardParts{Combined: g.combined, Numbered: g.numbered, RowID: g.lead, Passes: []HistoryImportListeningPass{}}
	for k, pass := range g.passes {
		out.Passes = append(out.Passes, listeningPass(pass, g.finishes[k], g.outcomes[k], g.asks[k], g.fromShisho[k]))
	}
	return out
}

// rowBook is the Book row goes to, nil when it goes to none.
func rowBook(row *models.HistoryImportRow) *int {
	if row.Target != nil && *row.Target == models.HistoryImportTargetBook {
		return row.TargetBookID
	}
	return nil
}
