package historyimport

import (
	"context"
	"math"
	"slices"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
)

// rowListening is what an Audible row's listening comes to against what
// the user has now: which of its stretches are new, the Read-through each
// pass already is, and how each pass ended.
type rowListening struct {
	keys []string
	// isNew is whether the user has no Session of each stretch yet.
	isNew []bool
	// identified are, by pass, the Read-through an earlier import of the
	// pass's listening made, 0 for none.
	identified []int
	// outcomes are each pass's outcome: the export's, or for one that
	// stopped partway, the one decided for it, empty until the user
	// answers. asks says whether the user is asked, and fromShisho whether
	// the outcome is a Read-through's of Shisho's instead.
	outcomes   []string
	asks       []bool
	fromShisho []bool
	// offset is where a numbered part begins in the whole book, from the
	// lengths of the parts before it going to the same Book.
	offset int
}

// needsOutcome reports whether a pass is still waiting on the user's
// answer.
func (l *rowListening) needsOutcome() bool {
	return l != nil && slices.Contains(l.outcomes, "")
}

// listenings works out each Audible row's listening against what the user
// has, by row id.
func (s *Service) listenings(ctx context.Context, userID int, rows []*models.HistoryImportRow) (map[int]*rowListening, error) {
	out := map[int]*rowListening{}
	var keys []string
	for _, row := range rows {
		listening := row.Data.Listening
		if listening == nil {
			continue
		}
		l := &rowListening{keys: make([]string, len(row.Stretches)), isNew: make([]bool, len(row.Stretches))}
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
		passes := row.Data.Passes
		l.identified = make([]int, len(passes))
		l.outcomes = make([]string, len(passes))
		l.asks = make([]bool, len(passes))
		l.fromShisho = make([]bool, len(passes))
		newIn := make([]bool, len(passes))
		identifiedOutcome := make([]string, len(passes))
		for i, st := range row.Stretches {
			k, ok := known[l.keys[i]]
			// Listening an earlier import put on another Book is new to
			// the one the row goes to now.
			if ok && row.Target != nil && !k.On(rowBook(row)) {
				ok = false
			}
			l.isNew[i] = !ok
			if st.Pass < 0 || st.Pass >= len(passes) {
				continue
			}
			if !ok {
				newIn[st.Pass] = true
				continue
			}
			// A stretch an earlier import held on another pass's
			// Read-through, as listening after a finish that has since
			// become a reread, doesn't make this pass that one.
			if k.ReadThroughID != nil && l.identified[st.Pass] == 0 && !slices.Contains(l.identified, *k.ReadThroughID) {
				l.identified[st.Pass] = *k.ReadThroughID
				identifiedOutcome[st.Pass] = k.Outcome
			}
		}
		choices := passChoices(row)
		for p, pass := range passes {
			if pass.Outcome != "" {
				l.outcomes[p] = pass.Outcome
				continue
			}
			// A pass that stopped partway: a Read-through an earlier import
			// made of it keeps its outcome until there's new listening, and
			// one it finished since stays finished.
			if l.identified[p] != 0 && (identifiedOutcome[p] == models.ReadThroughOutcomeFinished || !newIn[p]) {
				l.outcomes[p] = identifiedOutcome[p]
				l.fromShisho[p] = true
				continue
			}
			// The Book's ended Read-through over the same days says how it
			// went.
			if l.identified[p] == 0 && row.Target != nil && *row.Target == models.HistoryImportTargetBook && row.TargetBookID != nil &&
				pass.BeginDay != nil && pass.EndDay != nil {
				outcome, err := s.reading.EndedOutcomeOverlapping(ctx, userID, *row.TargetBookID, *pass.BeginDay, *pass.EndDay)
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
			if p < len(choices) {
				l.outcomes[p] = choices[p].Outcome
			}
		}
	}
	partOffsets(rows, out)
	return out, nil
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
func importPasses(row *models.HistoryImportRow, l *rowListening) []models.HistoryImportPass {
	if l == nil {
		return row.Data.Passes
	}
	var out []models.HistoryImportPass
	for p, pass := range row.Data.Passes {
		if l.outcomes[p] == "" {
			break
		}
		pass.Outcome = l.outcomes[p]
		if pass.Outcome == models.ReadThroughOutcomeUnderway {
			pass.EndDay = nil
		}
		out = append(out, pass)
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
		Stretches:     row.Stretches,
	}
}

// listeningResponse is what the review shows of row's listening.
func listeningResponse(row *models.HistoryImportRow, l *rowListening) *HistoryImportRowListening {
	if l == nil {
		return nil
	}
	out := &HistoryImportRowListening{Passes: make([]HistoryImportListeningPass, len(row.Data.Passes))}
	for p := range out.Passes {
		finish := models.HistoryImportFinishNone
		if fs := row.Data.Listening.Finishes; p < len(fs) {
			finish = fs[p]
		}
		out.Passes[p] = HistoryImportListeningPass{
			Finish:     finish,
			Outcome:    l.outcomes[p],
			Asks:       l.asks[p],
			FromShisho: l.fromShisho[p],
		}
	}
	for i, st := range row.Stretches {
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

// rowBook is the Book row goes to, nil when it goes to none.
func rowBook(row *models.HistoryImportRow) *int {
	if row.Target != nil && *row.Target == models.HistoryImportTargetBook {
		return row.TargetBookID
	}
	return nil
}
