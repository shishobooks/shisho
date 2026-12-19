package historyimport

import (
	"fmt"
	"slices"
	"strings"

	"github.com/shishobooks/shisho/pkg/bookmatch"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/shishobooks/shisho/pkg/sortname"
	"github.com/shishobooks/shisho/pkg/sqliteconn"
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

// sectionOrder is how sure each group's match is, the least sure first.
var sectionOrder = []string{
	models.HistoryImportGroupNeedsChoice,
	models.HistoryImportGroupSuggested,
	models.HistoryImportGroupConfident,
	models.HistoryImportGroupUnlinked,
}

// buildCards puts the view's rows on cards: the rows going to one Book,
// skipped ones included, share one, as do the rows staying unlinked as one
// identity. A row staying unlinked that a later row links to a Book is on
// that Book's card, as applying links it there. A row staying unlinked that
// has no outcome, being skipped, joins the card of a row with the same
// identity. A row with nowhere to go has one of its own. A card is in the
// section of its least sure row.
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

	// Rows going to one place share a card: one Book, skipped rows kept on
	// it included, or one outcome.
	byPlace := map[string]int{}
	at := func(place string, i int) {
		if first, ok := byPlace[place]; ok {
			join(first, i)
		} else {
			byPlace[place] = i
		}
	}
	var unlinked []int
	for i, row := range v.rows {
		if row.Target != nil && *row.Target != models.HistoryImportTargetUnlinked && row.TargetBookID != nil {
			at(fmt.Sprintf("book %d", *row.TargetBookID), i)
		}
		if v.outcomeOf[i] >= 0 {
			at(fmt.Sprintf("outcome %d", v.outcomeOf[i]), i)
		}
		// Skipping clears the target, so a skipped row with no Book may
		// have been staying unlinked.
		if row.TargetBookID == nil && (row.Group == models.HistoryImportGroupUnlinked ||
			row.Target != nil && (*row.Target == models.HistoryImportTargetUnlinked || *row.Target == models.HistoryImportTargetSkip)) {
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
		// A title left out is listed apart, on no card.
		if v.leftOut(i) {
			v.cardOf[i] = -1
			continue
		}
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

	// Cards are in title order, numbers read by value as the library sorts
	// titles (sqliteconn.CompareUint), so a long section can be scanned for a
	// book. Their order changes nothing that applying does: rows of one Book
	// share a card.
	titles := make([]string, len(v.cards))
	for k, c := range v.cards {
		titles[k] = v.cardSortKey(c)
	}
	order := make([]int, len(v.cards))
	for k := range order {
		order[k] = k
	}
	slices.SortStableFunc(order, func(a, b int) int { return sqliteconn.CompareUint(titles[a], titles[b]) })
	sorted := make([]card, len(v.cards))
	for to, from := range order {
		sorted[to] = v.cards[from]
		for _, i := range sorted[to].rows {
			v.cardOf[i] = to
		}
	}
	v.cards = sorted
}

// cardSortKey is what a card is listed by: its Book's sort title, then
// subtitle, so volumes of a series keep their order, or its first row's
// title, sorted as the library sorts one, where it has no Book.
func (v *view) cardSortKey(c card) string {
	for _, i := range c.rows {
		if id := v.rows[i].TargetBookID; id != nil && v.books[*id] != nil {
			book := v.books[*id]
			key := book.SortTitle
			if key == "" {
				key = sortname.ForTitle(book.Title)
			}
			if book.Subtitle != nil {
				key += "\x00" + *book.Subtitle
			}
			return strings.ToLower(key)
		}
	}
	return strings.ToLower(sortname.ForTitle(v.rows[c.rows[0]].Data.Title))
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
	out := HistoryImportCard{ID: v.rows[c.rows[0]].ID, Section: c.section, RowIDs: make([]int, len(c.rows)), BookID: v.cardBook(c)}
	for k, i := range c.rows {
		out.RowIDs[k] = v.rows[i].ID
	}
	if out.BookID != nil && v.books[*out.BookID] != nil {
		out.Rating = v.books[*out.BookID].Rating
	}
	if c.outcome >= 0 {
		out.Outcome = v.outcomeResponse(v.outcomes[c.outcome])
	}
	out.Parts = v.partsOf(c)
	return out
}

// partsOf is whether the Audible titles going to card c's Book combine,
// nil unless several do.
func (v *view) partsOf(c card) *HistoryImportCardParts {
	for _, i := range c.rows {
		if parts := partsResponse(v.listenings[v.rows[i].ID]); parts != nil {
			return parts
		}
	}
	return nil
}

// cardParts is partsOf the card whose ID is id, nil for none.
func (v *view) cardParts(id int) *HistoryImportCardParts {
	for _, c := range v.cards {
		if v.rows[c.rows[0]].ID == id {
			return v.partsOf(c)
		}
	}
	return nil
}

// cardBook is the Book card c's rows go to, nil when none does: its first
// row's set to go to or be skipped from one.
func (v *view) cardBook(c card) *int {
	for _, i := range c.rows {
		row := v.rows[i]
		if row.Target != nil && *row.Target != models.HistoryImportTargetUnlinked && row.TargetBookID != nil {
			return row.TargetBookID
		}
	}
	return nil
}

func (v *view) outcomeResponse(o reading.ImportOutcome) *HistoryImportOutcome {
	out := &HistoryImportOutcome{
		Created:      []HistoryImportOutcomePass{},
		Combined:     []HistoryImportOutcomeCombined{},
		Linked:       []models.HistoryImportPass{},
		Apart:        []models.HistoryImportPass{},
		Joins:        o.Joins,
		RatingBefore: o.RatingBefore,
		RatingAfter:  o.RatingAfter,
		RatingRowID:  v.itemRowID(o.RatingItem),
		StatusBefore: o.StatusBefore,
		StatusAfter:  o.StatusAfter,
	}
	for _, p := range o.Created {
		pass := passOf(p.Pass)
		pass.Paused = p.Paused
		out.Created = append(out.Created, HistoryImportOutcomePass{Pass: pass, RowIDs: v.itemRowIDs(p.Items)})
	}
	for _, c := range o.Combined {
		// Combining leaves whether the pass is paused as it was.
		before, after := passOf(c.Before), passOf(c.After)
		before.Paused, after.Paused = c.Paused, c.Paused
		out.Combined = append(out.Combined, HistoryImportOutcomeCombined{
			Before:   before,
			After:    after,
			RowIDs:   v.itemRowIDs(c.Items),
			Kind:     c.Kind,
			Conflict: c.Conflict,
		})
	}
	for _, p := range o.Linked {
		out.Linked = append(out.Linked, passOf(p))
	}
	for _, p := range o.Apart {
		out.Apart = append(out.Apart, passOf(p))
	}
	return out
}
