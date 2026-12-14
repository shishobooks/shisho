package historyimport

import (
	"fmt"
	"slices"
	"strings"

	"github.com/shishobooks/shisho/pkg/bookmatch"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/shishobooks/shisho/pkg/sortname"
)

// card is the rows of a draft going to one place, by their place in the
// view's rows.
type card struct {
	rows []int
	// section is the group the review lists the card in.
	section string
	// outcome is the card's place in the view's outcomes, -1 when no row
	// goes anywhere.
	outcome int
}

// sectionOrder is how sure each group's match is, the least sure first,
// as the review lists them.
var sectionOrder = []string{
	models.HistoryImportGroupNeedsChoice,
	models.HistoryImportGroupSuggested,
	models.HistoryImportGroupConfident,
	models.HistoryImportGroupUnlinked,
}

// buildCards puts the view's rows on cards: the rows going to one Book,
// skipped ones included, share one, as do the rows staying unlinked as one
// identity. A row staying unlinked that has no outcome, being skipped, joins
// the card of a row with the same identity. A row with nowhere to go has one
// of its own. A card is in the section of its least sure row.
func (v *view) buildCards() {
	n := len(v.rows)
	parent := make([]int, n)
	for i := range parent {
		parent[i] = i
	}
	root := func(i int) int {
		for parent[i] != i {
			parent[i] = parent[parent[i]]
			i = parent[i]
		}
		return i
	}
	join := func(a, b int) {
		a, b = root(a), root(b)
		parent[max(a, b)] = min(a, b)
	}

	// Rows going to one place share a card.
	byPlace := map[string]int{}
	var unlinked []int
	for i, row := range v.rows {
		place := ""
		switch {
		case row.Target != nil && *row.Target != models.HistoryImportTargetUnlinked && row.TargetBookID != nil:
			place = fmt.Sprintf("book %d", *row.TargetBookID)
		case v.outcomeOf[i] >= 0:
			place = fmt.Sprintf("outcome %d", v.outcomeOf[i])
		}
		if place != "" {
			if first, ok := byPlace[place]; ok {
				join(first, i)
			} else {
				byPlace[place] = i
			}
		}
		if row.TargetBookID == nil && (row.Group == models.HistoryImportGroupUnlinked ||
			row.Target != nil && *row.Target == models.HistoryImportTargetUnlinked) {
			unlinked = append(unlinked, i)
		}
	}

	// A row staying unlinked with no outcome joins a row of its identity,
	// one with an outcome when there is one.
	keys := make([]bookmatch.Key, len(unlinked))
	for k, i := range unlinked {
		data := v.rows[i].Data
		identity := bookmatch.Identity{Title: data.Title, Authors: data.Authors}
		for _, id := range data.Identifiers {
			identity.Identifiers = append(identity.Identifiers, bookmatch.Identifier{Type: id.Type, Value: id.Value})
		}
		keys[k] = bookmatch.Prepare(identity)
	}
	anchor := map[int]int{}
	for k, group := range bookmatch.Group(keys) {
		i := unlinked[k]
		if at, ok := anchor[group]; !ok || v.outcomeOf[at] < 0 && v.outcomeOf[i] >= 0 {
			anchor[group] = i
		}
	}
	for k, group := range bookmatch.Group(keys) {
		if i := unlinked[k]; v.outcomeOf[i] < 0 {
			join(anchor[group], i)
		}
	}

	v.cards = nil
	v.cardOf = make([]int, n)
	cardAt := map[int]int{}
	for i := range v.rows {
		r := root(i)
		k, ok := cardAt[r]
		if !ok {
			k = len(v.cards)
			cardAt[r] = k
			v.cards = append(v.cards, card{outcome: -1})
		}
		v.cards[k].rows = append(v.cards[k].rows, i)
		v.cardOf[i] = k
	}
	for k := range v.cards {
		c := &v.cards[k]
		least := len(sectionOrder) - 1
		for _, i := range c.rows {
			if v.outcomeOf[i] >= 0 {
				c.outcome = v.outcomeOf[i]
			}
			if at := slices.Index(sectionOrder, v.rows[i].Group); at >= 0 && at < least {
				least = at
			}
		}
		c.section = sectionOrder[least]
	}

	// Cards are in title order, as the library sorts titles, so a long
	// section can be scanned for a book. Their order changes nothing that
	// applying does: rows of one Book share a card.
	titles := make([]string, len(v.cards))
	for k, c := range v.cards {
		titles[k] = strings.ToLower(sortname.ForTitle(v.cardTitle(c)))
	}
	order := make([]int, len(v.cards))
	for k := range order {
		order[k] = k
	}
	slices.SortStableFunc(order, func(a, b int) int { return strings.Compare(titles[a], titles[b]) })
	sorted := make([]card, len(v.cards))
	for to, from := range order {
		sorted[to] = v.cards[from]
		for _, i := range sorted[to].rows {
			v.cardOf[i] = to
		}
	}
	v.cards = sorted
}

// cardTitle is the title a card is listed by: its Book's, or its first
// row's where it has none.
func (v *view) cardTitle(c card) string {
	for _, i := range c.rows {
		if id := v.rows[i].TargetBookID; id != nil && v.books[*id] != nil {
			return v.books[*id].Title
		}
	}
	return v.rows[c.rows[0]].Data.Title
}

// itemRowID is the ID of the row of item, the item's place among those
// planned, nil for -1, which is none.
func (v *view) itemRowID(item int) *int {
	if item < 0 {
		return nil
	}
	return &v.rows[v.at[item]].ID
}

func (v *view) itemRowIDs(items []int) []int {
	ids := make([]int, len(items))
	for k, item := range items {
		ids[k] = v.rows[v.at[item]].ID
	}
	return ids
}

func (v *view) cardResponse(c card) HistoryImportCard {
	out := HistoryImportCard{ID: v.rows[c.rows[0]].ID, Section: c.section, RowIDs: make([]int, len(c.rows))}
	for k, i := range c.rows {
		out.RowIDs[k] = v.rows[i].ID
	}
	if c.outcome >= 0 {
		out.Outcome = v.outcomeResponse(v.outcomes[c.outcome])
	}
	return out
}

func (v *view) outcomeResponse(o reading.ImportOutcome) *HistoryImportOutcome {
	out := &HistoryImportOutcome{
		Created:      []HistoryImportOutcomePass{},
		Combined:     []HistoryImportOutcomeCombined{},
		Linked:       []models.HistoryImportPass{},
		Joins:        o.Joins,
		RatingBefore: o.RatingBefore,
		RatingAfter:  o.RatingAfter,
		RatingRowID:  v.itemRowID(o.RatingItem),
		StatusBefore: o.StatusBefore,
		StatusAfter:  o.StatusAfter,
	}
	for _, p := range o.Created {
		out.Created = append(out.Created, HistoryImportOutcomePass{Pass: passOf(p.Pass), RowIDs: v.itemRowIDs(p.Items)})
	}
	for _, c := range o.Combined {
		out.Combined = append(out.Combined, HistoryImportOutcomeCombined{
			Before:   passOf(c.Before),
			After:    passOf(c.After),
			RowIDs:   v.itemRowIDs(c.Items),
			Kind:     c.Kind,
			Conflict: c.Conflict,
		})
	}
	for _, p := range o.Linked {
		out.Linked = append(out.Linked, passOf(p))
	}
	return out
}
