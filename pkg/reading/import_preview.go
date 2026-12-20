package reading

import (
	"context"
	"math"
	"slices"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// ImportPreview is what applying a History Import's items would do: each
// item's plan, and what they do together at each place they go.
type ImportPreview struct {
	Plans []ImportPlan
	// Outcomes are what applying the items does at each place they go: a
	// Book, or the Unlinked Read-throughs of an identity. OutcomeOf[i] is
	// item i's place in Outcomes.
	Outcomes  []ImportOutcome
	OutcomeOf []int
}

// ImportOutcome is what applying every item going to one place does
// there: a Book, or the Unlinked Read-throughs of an identity.
type ImportOutcome struct {
	// BookID is the Book, nil for Unlinked Read-throughs.
	BookID *int
	// Created are the new Read-throughs, with their days once every item
	// is in, each with the items whose passes it holds.
	Created []ImportOutcomePass
	// Combined are the user's Read-throughs that items' passes combine
	// with.
	Combined []ImportOutcomeCombined
	// Linked are the user's Unlinked Read-throughs that link to the Book,
	// as they are now.
	Linked []Pass
	// Apart are the user's ended Read-throughs with no days that no item
	// touches, when items add Read-throughs: what may look like one of them
	// stays a Read-through of its own.
	Apart []Pass
	// Joins is how many Unlinked Read-throughs the identity has already.
	Joins int
	// RatingBefore and RatingAfter are the Rating now and once applied,
	// and RatingItem the item whose Rating it takes, -1 for none.
	RatingBefore *int
	RatingAfter  *int
	RatingItem   int
	// StatusBefore and StatusAfter are the Book's Reading Status now and
	// once every item is in, nil for none and for Unlinked Read-throughs.
	StatusBefore *string
	StatusAfter  *string
}

// ImportOutcomePass is a Read-through applying creates, and the items
// whose passes it holds.
type ImportOutcomePass struct {
	Pass Pass
	// Paused is whether the pass, one underway, is paused.
	Paused bool
	Items  []int
}

// ImportOutcomeCombined is a Read-through the user has that items' passes
// combine with: its days before and after, the items, and what they did
// (a models.HistoryImportCombineKind).
type ImportOutcomeCombined struct {
	Before Pass
	After  Pass
	// BeforePaused and Paused are whether Before and After, ones underway,
	// are paused.
	BeforePaused bool
	Paused       bool
	Items        []int
	Kind         string
	Conflict     bool
}

// PlanImport works out what applying items for user would do, without
// doing it. Each item is planned as Apply applies it, in order, against
// what the user has and what the items before it bring, so two rows of
// one Book plan against each other. The caller checks the user can reach
// each item's Book. today is the user's date, which a Reference choice
// that ends a pass ends it on. libraryIDs are the libraries the user can
// reach, nil for every one, which the places on To Read count as the To
// Read page does.
func (svc *Service) PlanImport(ctx context.Context, userID int, libraryIDs []int, items []ImportItem, today string) (ImportPreview, error) {
	run, err := newImportRun(ctx, svc.db, userID, items, today, svc.now())
	if err != nil {
		return ImportPreview{}, err
	}
	sim := newImportSim(run)
	preview := ImportPreview{Plans: make([]ImportPlan, len(items)), OutcomeOf: make([]int, len(items))}
	for i := range items {
		if preview.Plans[i], err = sim.step(ctx, svc.db, i); err != nil {
			return ImportPreview{}, err
		}
	}
	run.planSharedToRead(preview.Plans)
	if err := run.placeOnToRead(ctx, svc.db, libraryIDs, sim, preview.Plans); err != nil {
		return ImportPreview{}, err
	}
	preview.Outcomes, preview.OutcomeOf = sim.outcomes(preview.Plans)
	return preview, nil
}

// placeOnToRead gives each plan on To Read once applied the place its Book
// is at: one joining lands after every Book on the user's To Read now, in
// the export's order, as applyToRead adds them, and one on it already keeps
// its place, or takes the place of the earlier item that adds it. Only
// Books in libraryIDs (nil for every library) count, as ToReadPlace does,
// and only those the items leave on it: applying takes a Book one starts
// off To Read before any joins.
func (run *importRun) placeOnToRead(ctx context.Context, db bun.IDB, libraryIDs []int, sim *importSim, plans []ImportPlan) error {
	is := func(plan ImportPlan, reason string) bool { return plan.ToRead != nil && *plan.ToRead == reason }
	var adding, kept []int
	for i, plan := range plans {
		switch {
		case run.items[i].BookID == nil:
		case is(plan, models.HistoryImportToReadAdd):
			adding = append(adding, i)
		case is(plan, models.HistoryImportToReadQueued):
			kept = append(kept, i)
		}
	}
	if len(adding) == 0 && len(kept) == 0 {
		return nil
	}
	// The user's To Read in the order the To Read page lists it.
	var queued []int
	q := db.NewSelect().
		Model((*models.UserBook)(nil)).
		Column("book_id").
		Where("user_id = ? AND to_read_position IS NOT NULL", run.userID).
		OrderExpr("to_read_position ASC, book_id ASC")
	if libraryIDs != nil {
		q = q.Where("book_id IN (SELECT id FROM books WHERE library_id IN (?))", bun.List(libraryIDs))
	}
	if err := q.Scan(ctx, &queued); err != nil {
		return errors.WithStack(err)
	}
	queued = slices.DeleteFunc(queued, func(id int) bool {
		b := sim.books[id]
		return b != nil && b.ub.ToReadPosition == nil
	})
	place := make(map[int]int, len(queued)+len(adding))
	for k, id := range queued {
		place[id] = k + 1
	}
	slices.SortStableFunc(adding, func(a, b int) int { return run.items[a].ToReadPlace - run.items[b].ToReadPlace })
	for k, i := range adding {
		plans[i].ToReadPosition = len(queued) + k + 1
		place[*run.items[i].BookID] = plans[i].ToReadPosition
	}
	for _, i := range kept {
		plans[i].ToReadPosition = place[*run.items[i].BookID]
	}
	return nil
}

// importSim is applying a History Import's items in memory: the Books and
// Unlinked Read-throughs they go to, as the items before the current one
// leave them. Apply does the same in the database (importRun.apply), so a
// change to one changes the other.
type importSim struct {
	run   *importRun
	books map[int]*simBook
	// bookOrder are the Books in the order the items first reach them.
	bookOrder []int
	// unlinked are copies of run.unlinked, which the items change, and gone
	// those linked to a Book since.
	unlinked []*models.ReadThrough
	gone     map[int]bool
	// created are the Unlinked Read-throughs items made, by identity.
	created map[int][]*models.ReadThrough
	groups  map[int]*simGroup
	// groupOrder are the identities in the order the items first reach
	// them.
	groupOrder []int
	// origin is the item that made each Read-through the import makes, by
	// its made-up ID, and touched what items did to each Read-through.
	origin  map[int]int
	touched map[int]*simTouch
	// claimed are the user's Read-throughs that items combined with.
	claimed map[int]bool
	nextID  int
	// linkers are the items that link each identity's Unlinked
	// Read-throughs to a Book, in order: what an unlinked item before one
	// of them makes or changes goes to that Book.
	linkers map[int][]int
}

// simBook is a Book as the items so far leave it.
type simBook struct {
	rts          []*models.ReadThrough
	ub           *models.UserBook
	statusBefore *string
	ratingBefore *int
	ratingItem   int
	linked       []Pass
	items        []int
}

// simGroup is an identity of Unlinked Read-throughs as the items so far
// leave it.
type simGroup struct {
	joins        int
	ratingBefore *int
	ratingItem   int
}

// simTouch is what items did to one Read-through.
type simTouch struct {
	// before is the Read-through's pass before the import, nil for one it
	// makes, and paused whether it was paused then.
	before *Pass
	paused bool
	items  []int
	// imported is a combine keeping the import's days that changed them,
	// and conflict one keeping the Read-through's where they differ.
	imported bool
	conflict bool
}

func newImportSim(run *importRun) *importSim {
	sim := &importSim{
		run:     run,
		books:   map[int]*simBook{},
		gone:    map[int]bool{},
		created: map[int][]*models.ReadThrough{},
		groups:  map[int]*simGroup{},
		origin:  map[int]int{},
		touched: map[int]*simTouch{},
		claimed: map[int]bool{},
		linkers: map[int][]int{},
		// Above any ID the database gives, so the import's own sort last,
		// as Apply records them last.
		nextID: math.MaxInt / 2,
	}
	sim.unlinked = make([]*models.ReadThrough, len(run.unlinked))
	for j, rt := range run.unlinked {
		c := *rt
		sim.unlinked[j] = &c
	}
	return sim
}

// book is bookID as the items so far leave it, loaded on first use.
func (sim *importSim) book(ctx context.Context, db bun.IDB, bookID int) (*simBook, error) {
	if b := sim.books[bookID]; b != nil {
		return b, nil
	}
	rts, err := sim.run.bookReadThroughs(ctx, db, bookID)
	if err != nil {
		return nil, err
	}
	ub, err := sim.run.userBook(ctx, db, bookID)
	if err != nil {
		return nil, err
	}
	b := &simBook{rts: rts, ub: ub, ratingBefore: ub.Rating, ratingItem: -1}
	b.statusBefore = readingStatus(statusPasses(rts), ub.ToReadPosition != nil, ub.Reference)
	sim.books[bookID] = b
	sim.bookOrder = append(sim.bookOrder, bookID)
	return b, nil
}

// group is identity g as the items so far leave it.
func (sim *importSim) group(g int) *simGroup {
	if sg := sim.groups[g]; sg != nil {
		return sg
	}
	sg := &simGroup{ratingItem: -1}
	for _, rt := range sim.members(g) {
		sg.joins++
		if sg.ratingBefore == nil {
			sg.ratingBefore = rt.Rating
		}
	}
	sim.groups[g] = sg
	sim.groupOrder = append(sim.groupOrder, g)
	return sg
}

// members are the Unlinked Read-throughs of identity g now, in the order
// importRun.members has them.
func (sim *importSim) members(g int) []*models.ReadThrough {
	var out []*models.ReadThrough
	for j, rt := range sim.unlinked {
		if sim.run.groups[j] == g && !sim.gone[rt.ID] {
			out = append(out, rt)
		}
	}
	for _, rt := range sim.created[g] {
		if !sim.gone[rt.ID] {
			out = append(out, rt)
		}
	}
	first := func(rt *models.ReadThrough) *string {
		if rt.BeginDay != nil {
			return rt.BeginDay
		}
		return rt.EndDay
	}
	slices.SortStableFunc(out, func(a, b *models.ReadThrough) int {
		da, db := first(a), first(b)
		switch {
		case (da == nil) != (db == nil):
			if da == nil {
				return 1
			}
			return -1
		case da != nil && *da != *db:
			if *da < *db {
				return -1
			}
			return 1
		}
		return a.ID - b.ID
	})
	return out
}

// touch is what items did to rt, which item i now does something to with
// its pass at place, -1 for none: the item counts among them unless the
// pass is another item's.
func (sim *importSim) touch(rt *models.ReadThrough, i, place int) *simTouch {
	t := sim.touched[rt.ID]
	if t == nil {
		t = &simTouch{}
		if _, made := sim.origin[rt.ID]; !made {
			before := PassOf(rt)
			t.before, t.paused = &before, rt.Paused
		}
		sim.touched[rt.ID] = t
	}
	if !slices.Contains(t.items, i) && !sim.run.items[i].borrowed(place) {
		t.items = append(t.items, i)
	}
	return t
}

// step plans item i against what the items before it leave, and then
// applies it in memory, as importRun.apply does in the database.
func (sim *importSim) step(ctx context.Context, db bun.IDB, i int) (ImportPlan, error) {
	run := sim.run
	item := run.items[i]
	if item.BookID == nil {
		return sim.stepUnlinked(i), nil
	}
	b, err := sim.book(ctx, db, *item.BookID)
	if err != nil {
		return ImportPlan{}, err
	}
	b.items = append(b.items, i)
	g := run.itemGroup(i)
	sim.linkers[g] = append(sim.linkers[g], i)
	earlier := sim.members(g)
	plan := planBook(b.rts, earlier, item, b.ub, run.today, sim.claimed)
	plan.Status = b.statusBefore
	sim.markOrigins(&plan)

	if plan.NeedsReferenceChoice && item.Reference == ReferenceChoiceRemoveReference {
		b.ub.Reference = false
	}
	var landed []int
	linkedAs := map[int]int{}
	for _, rt := range earlier {
		landed = sim.link(b, *item.BookID, rt, item, landed)
		linkedAs[rt.ID] = landed[len(landed)-1]
	}
	applied := plan
	if len(earlier) > 0 {
		// As apply does: a Read-through the item's listening identified that
		// linking combined into the Book's is that one now.
		item.Identified = slices.Clone(item.Identified)
		for k, id := range item.Identified {
			if to, ok := linkedAs[id]; ok {
				item.Identified[k] = to
			}
		}
		applied = planBook(b.rts, nil, item, b.ub, run.today, sim.claimed)
		// The identity's Read-throughs are on the Book now, and the items
		// before this one with them, so an unlinked item after it starts the
		// identity again.
		delete(sim.groups, g)
		sim.groupOrder = slices.DeleteFunc(sim.groupOrder, func(o int) bool { return o == g })
	}
	known := []models.ReadThroughIdentity{importIdentity(item)}
	for _, c := range applied.Combines {
		sim.combine(c, c.Conflict && item.keepsImported(c.Pass), known, i)
	}
	for _, c := range applied.Duplicates {
		if same, keepImported := item.sameAs(c); same {
			sim.combine(c, keepImported, known, i)
		}
	}
	for k, pass := range applied.Creates {
		rt := sim.make(i, applied.CreatesAt[k], pass)
		rt.BookID = item.BookID
		rt.KnownAs = known
		b.rts = append(b.rts, rt)
		if pass.Outcome == models.ReadThroughOutcomeUnderway {
			rt.Paused = importPaused(item)
			b.ub.ToReadPosition = nil
			b.ub.Reference = false
		}
	}
	if applied.RatingApplies {
		b.ub.Rating = item.RatingUnits
		b.ratingItem = i
	}
	return plan, nil
}

// markOrigins says which earlier item made each Read-through plan pairs
// with or names.
func (sim *importSim) markOrigins(plan *ImportPlan) {
	from := func(rt *models.ReadThrough) int {
		if item, ok := sim.origin[rt.ID]; ok {
			return item
		}
		return -1
	}
	for k := range plan.Combines {
		plan.Combines[k].FromItem = from(plan.Combines[k].ReadThrough)
	}
	for k := range plan.Duplicates {
		plan.Duplicates[k].FromItem = from(plan.Duplicates[k].ReadThrough)
	}
	if plan.Ended != nil {
		plan.Ended.FromItem = from(plan.Ended.ReadThrough)
	}
}

// link links rt, an Unlinked Read-through of item's identity, to b, Book
// bookID, as linkReadThrough does for an import, past the Book's
// Read-throughs landed already paired, and returns landed with the one it
// lands on.
func (sim *importSim) link(b *simBook, bookID int, rt *models.ReadThrough, item ImportItem, landed []int) []int {
	pass := PassOf(rt)
	if pass.Outcome == models.ReadThroughOutcomeUnderway && b.ub.Reference {
		switch item.Reference {
		case ReferenceChoiceFinish, ReferenceChoiceAbandon:
			pass = referencePass(pass, item.Reference, sim.run.today)
		case ReferenceChoiceRemoveReference:
			b.ub.Reference = false
		}
	}
	if b.ub.Rating == nil && rt.Rating != nil {
		b.ub.Rating = rt.Rating
		b.ratingItem = -1
	}
	// One an earlier item made is the import's own pass, which the Book's
	// card lists as one it adds, not as one the user had unlinked.
	if _, made := sim.origin[rt.ID]; !made {
		b.linked = append(b.linked, PassOf(rt))
	}
	sim.gone[rt.ID] = true

	var open []*models.ReadThrough
	for _, e := range b.rts {
		if !slices.Contains(landed, e.ID) {
			open = append(open, e)
		}
	}
	pairing := PairPasses(passesOf(open), []Pass{pass})[0]
	var on *models.ReadThrough
	if pairing.Existing >= 0 {
		// As combineInto does for an import: the Book's keeps its days, and
		// takes what rt remembered.
		on = open[pairing.Existing]
		// A pass the import made combines here, so its items' card shows
		// it as the pass it combines with.
		if t := sim.touched[rt.ID]; t != nil {
			for _, it := range t.items {
				sim.touch(on, it, -1)
			}
		}
		days := CombinedDays(PassOf(on), pass)
		on.BeginDay, on.EndDay = days.BeginDay, days.EndDay
		on.KnownAs, _ = withKnown(on.KnownAs, rt.KnownAs...)
		on.MergedPasses = withMerged(on.MergedPasses, rt.MergedPasses)
	} else {
		moved := *rt
		moved.BookID = &bookID
		moved.BeginDay, moved.EndDay, moved.Outcome = pass.BeginDay, pass.EndDay, pass.Outcome
		if pass.Outcome != rt.Outcome {
			// As moveToBook does: a pass the Reference choice ends isn't
			// paused.
			moved.Paused = false
		}
		on = &moved
		b.rts = append(b.rts, on)
		slices.SortStableFunc(b.rts, func(x, y *models.ReadThrough) int { return x.ID - y.ID })
	}
	if on.Outcome == models.ReadThroughOutcomeUnderway {
		b.ub.ToReadPosition = nil
		b.ub.Reference = false
	}
	return append(landed, on.ID)
}

// combine combines c's pass with its Read-through, keeping the imported
// pass's days with keepImported, as importRun.combine does.
func (sim *importSim) combine(c ImportCombine, keepImported bool, known []models.ReadThroughIdentity, i int) {
	rt := c.ReadThrough
	t := sim.touch(rt, i, c.Pass)
	if _, made := sim.origin[rt.ID]; !made {
		sim.claimed[rt.ID] = true
	}
	before := PassOf(rt)
	if c.changes(keepImported) {
		days := c.days(keepImported)
		rt.BeginDay, rt.EndDay = days.BeginDay, days.EndDay
		if c.Outcome != "" {
			rt.Outcome = c.Outcome
			rt.Paused = false
			// Reopening takes the Book off To Read, as starting it does.
			if b := sim.bookFor(rt); b != nil && rt.Outcome == models.ReadThroughOutcomeUnderway {
				b.ub.ToReadPosition = nil
				b.ub.Reference = false
			}
		}
		t.imported = t.imported || keepImported
	}
	if c.Conflict && !keepImported {
		t.conflict = true
	}
	after := PassOf(rt)
	rt.MergedPasses, _ = mergePass(rt.MergedPasses, c.Imported, after)
	rt.MergedPasses, _ = mergePass(rt.MergedPasses, before, after)
	rt.KnownAs, _ = withKnown(rt.KnownAs, known...)
}

// bookFor is rt's Book as the import leaves it, nil for an Unlinked
// Read-through.
func (sim *importSim) bookFor(rt *models.ReadThrough) *simBook {
	if rt.BookID == nil {
		return nil
	}
	return sim.books[*rt.BookID]
}

// make is a Read-through item i makes of pass, with a made-up ID.
func (sim *importSim) make(i, place int, pass Pass) *models.ReadThrough {
	rt := &models.ReadThrough{
		ID:       sim.nextID,
		UserID:   sim.run.userID,
		BeginDay: pass.BeginDay,
		EndDay:   pass.EndDay,
		Outcome:  pass.Outcome,
	}
	sim.nextID++
	sim.origin[rt.ID] = i
	sim.touch(rt, i, place)
	return rt
}

// stepUnlinked plans unlinked item i against what the items before it
// leave, and then applies it in memory, as importRun.applyUnlinked does.
func (sim *importSim) stepUnlinked(i int) ImportPlan {
	item := sim.run.items[i]
	g := sim.run.targetGroup(i)
	sg := sim.group(g)
	members := sim.members(g)
	plan := planUnlinked(members, item)
	sim.markOrigins(&plan)
	for _, c := range plan.Combines {
		sim.combine(c, c.Conflict && item.keepsImported(c.Pass), nil, i)
	}
	for _, c := range plan.Duplicates {
		if same, keepImported := item.sameAs(c); same {
			sim.combine(c, keepImported, nil, i)
		}
	}
	rating := item.RatingUnits
	if plan.RatingApplies {
		for _, rt := range members {
			rt.Rating = rating
		}
		sg.ratingItem = i
	} else if len(members) > 0 {
		rating = members[0].Rating
	}
	for k, pass := range plan.Creates {
		rt := sim.make(i, plan.CreatesAt[k], pass)
		rt.Rating = rating
		if pass.Outcome == models.ReadThroughOutcomeUnderway {
			rt.Paused = importPaused(item)
		}
		sim.created[g] = append(sim.created[g], rt)
	}
	return plan
}

// outcomes are what the items do at each place they go, once every one is
// in, and each item's place among them. plans are the items' plans, To
// Read settled, which says which Books join To Read.
func (sim *importSim) outcomes(plans []ImportPlan) ([]ImportOutcome, []int) {
	of := make([]int, len(sim.run.items))
	var out []ImportOutcome
	bookAt := map[int]int{}
	for _, id := range sim.bookOrder {
		b := sim.books[id]
		toRead := b.ub.ToReadPosition != nil
		for _, i := range b.items {
			if plans[i].ToRead != nil && *plans[i].ToRead == models.HistoryImportToReadAdd {
				toRead = true
			}
		}
		o := ImportOutcome{
			BookID:       &id,
			Linked:       b.linked,
			RatingBefore: b.ratingBefore,
			RatingAfter:  b.ub.Rating,
			RatingItem:   b.ratingItem,
			StatusBefore: b.statusBefore,
			StatusAfter:  readingStatus(statusPasses(b.rts), toRead, b.ub.Reference),
		}
		sim.describe(&o, b.rts)
		bookAt[id] = len(out)
		out = append(out, o)
	}
	groupAt := map[int]int{}
	for _, g := range sim.groupOrder {
		sg := sim.groups[g]
		members := sim.members(g)
		o := ImportOutcome{Joins: sg.joins, RatingBefore: sg.ratingBefore, RatingItem: sg.ratingItem}
		if len(members) > 0 {
			o.RatingAfter = members[0].Rating
		}
		sim.describe(&o, members)
		groupAt[g] = len(out)
		out = append(out, o)
	}
	for i, item := range sim.run.items {
		switch {
		case item.BookID != nil:
			of[i] = bookAt[*item.BookID]
		case sim.linkerAfter(i) >= 0:
			of[i] = bookAt[*sim.run.items[sim.linkerAfter(i)].BookID]
		default:
			of[i] = groupAt[sim.run.targetGroup(i)]
		}
	}
	return out, of
}

// linkerAfter is the first item after unlinked item i to link its
// identity to a Book, which takes what i did with it, or -1 for none.
func (sim *importSim) linkerAfter(i int) int {
	for _, j := range sim.linkers[sim.run.targetGroup(i)] {
		if j > i {
			return j
		}
	}
	return -1
}

// describe fills in o's Read-throughs from rts, the place's Read-throughs
// once every item is in.
func (sim *importSim) describe(o *ImportOutcome, rts []*models.ReadThrough) {
	for _, rt := range rts {
		t := sim.touched[rt.ID]
		if t == nil {
			continue
		}
		items := slices.Clone(t.items)
		slices.Sort(items)
		if t.before == nil {
			o.Created = append(o.Created, ImportOutcomePass{Pass: PassOf(rt), Paused: rt.Paused, Items: items})
			continue
		}
		after := PassOf(rt)
		kind := models.HistoryImportCombineMatched
		switch {
		case t.before.Outcome != after.Outcome:
			kind = models.HistoryImportCombineUpdated
		case t.imported || replaced(t.before.BeginDay, after.BeginDay) || replaced(t.before.EndDay, after.EndDay):
			kind = models.HistoryImportCombineImported
		case !sameDay(t.before.BeginDay, after.BeginDay) || !sameDay(t.before.EndDay, after.EndDay):
			kind = models.HistoryImportCombineFilled
		case t.conflict:
			kind = models.HistoryImportCombineKept
		}
		o.Combined = append(o.Combined, ImportOutcomeCombined{Before: *t.before, After: after, BeforePaused: t.paused, Paused: rt.Paused, Items: items, Kind: kind, Conflict: t.conflict})
	}
	if len(o.Created) == 0 {
		return
	}
	for _, rt := range rts {
		if pass := PassOf(rt); sim.touched[rt.ID] == nil && ended(pass) && pass.BeginDay == nil && pass.EndDay == nil {
			o.Apart = append(o.Apart, pass)
		}
	}
}

// replaced reports whether a day was known, and is now another.
func replaced(before, after *string) bool {
	return before != nil && !sameDay(before, after)
}

// statusPasses are rts as the Reading Status reads them.
func statusPasses(rts []*models.ReadThrough) []statusPass {
	out := make([]statusPass, len(rts))
	for j, rt := range rts {
		out[j] = statusPass{pass: PassOf(rt), paused: rt.Paused, order: rt.ID}
	}
	return out
}

// passesOf are rts' passes.
func passesOf(rts []*models.ReadThrough) []Pass {
	out := make([]Pass, len(rts))
	for j, rt := range rts {
		out[j] = PassOf(rt)
	}
	return out
}
