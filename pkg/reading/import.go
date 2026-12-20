package reading

import (
	"context"
	"database/sql"
	"math"
	"slices"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/bookmatch"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// A History Import brings Read-throughs and Ratings from another service's
// export (ADR 0034). Each row of it goes to a Book, or stays unlinked with
// the user's Unlinked Read-throughs of the same identity, and its passes
// pair with the Read-throughs already there by the pairing rule, so
// importing the same history again adds only what isn't there. The History
// Import module parses, matches, and keeps the user's decisions; planning
// and applying a row is here, so the reading rules stay in one place.

// ErrImportNeedsReferenceChoice refuses applying a row that lands a pass
// underway on a Reference Book with no Reference choice made.
var ErrImportNeedsReferenceChoice = errors.New("a row needs a reference choice")

// ErrImportTargetGone refuses applying an item whose chosen Unlinked
// Read-through has been linked or deleted since it was planned.
var ErrImportTargetGone = errors.New("an item's unlinked read-through is gone")

// ImportItem is one row of a History Import as the reading service plans
// and applies it.
type ImportItem struct {
	Title       string
	Authors     []string
	Identifiers []models.ReadThroughIdentifier
	// Format is the row's format (a models.HistoryImportFormat), or empty.
	Format      string
	Passes      []models.HistoryImportPass
	RatingUnits *int
	// BookID is the Book the row goes to. Without one, the row stays
	// unlinked, with the identity of ReadThroughID, an Unlinked
	// Read-through the user chose, or, when that's nil, its own.
	BookID        *int
	ReadThroughID *int
	// Choices are the user's choices for each of Passes, by its place: whose
	// days a pass whose days conflict keeps, the Read-through Shisho has
	// (KeepDaysBook, the default) or the imported pass (KeepDaysReadThrough),
	// and what a pass does with a pass the Book has of the same outcome
	// whose days don't overlap (a models.HistoryImportDuplicate), separate
	// by default.
	Choices []models.HistoryImportRowPassChoice
	// Remember is an Unlinked Read-through the user pointed the row at by
	// hand, whose Read-throughs then know the row's identity, so a later
	// import of it joins them again, whatever its title. The Read-throughs
	// a row lands on with a Book always know it, so a later import follows
	// them wherever Change Book moves them.
	Remember bool
	// Reference is the choice for a pass underway landing on a Reference
	// Book: finish, abandon, or remove_reference.
	Reference string
	// ToReadPlace is the row's place on the export's To Read, from 1, which
	// orders the Books applying adds to the end of the user's To Read; 0
	// for a row that isn't on it.
	ToReadPlace int
	// Listening is an Audible title's stretches of listening, which become
	// Reading Sessions, nil for other services.
	Listening *ImportListening
	// Identified are, by each pass's place in Passes, the Read-through the
	// pass shares a stretch of listening with, 0 for none: an earlier import
	// of the same listening made it, so the pass is that Read-through,
	// whatever its outcome or days say.
	Identified []int
	// FreshEnd are, by each pass's place in Passes, the last day of the
	// pass's listening the user has no Reading Session of yet, empty for
	// none: only new listening moves the end day of the Read-through it
	// shares listening with, to cover it.
	FreshEnd []string
	// Borrowed are, by each pass's place in Passes, whether the pass is
	// another item's, which this one brings only to combine with it, as
	// Audible titles that combine each bring every pass of the whole: the
	// review names the item only for its own.
	Borrowed []bool
}

// freshEnd is the last day of the listening of the item's pass at place
// the user has no Reading Session of yet, empty for none.
func (item ImportItem) freshEnd(place int) string {
	if place >= 0 && place < len(item.FreshEnd) {
		return item.FreshEnd[place]
	}
	return ""
}

// borrowed reports whether the item's pass at place is another item's.
func (item ImportItem) borrowed(place int) bool {
	return place >= 0 && place < len(item.Borrowed) && item.Borrowed[place]
}

// identified is the Read-through pass, by its place in Passes, shares
// listening with, 0 for none.
func (item ImportItem) identified(pass int) int {
	if pass < len(item.Identified) {
		return item.Identified[pass]
	}
	return 0
}

// keepsImported is whether pass, by its place in Passes, keeps its own days
// where they conflict with a Read-through's.
func (item ImportItem) keepsImported(pass int) bool {
	return pass < len(item.Choices) && item.Choices[pass].KeepDays == KeepDaysReadThrough
}

// keepsSeparate reports whether the user keeps the item's pass at place
// apart from the one it pairs with.
func (item ImportItem) keepsSeparate(place int) bool {
	return place < len(item.Choices) && item.Choices[place].Duplicate == models.HistoryImportDuplicateSeparate
}

// sameAs reports whether the item's pass in c, a possible duplicate, is the
// same pass as c's Read-through, and whether it then keeps its own days: as
// the user chose (a models.HistoryImportDuplicate), or by default only when
// one of the two has no days (c.Undated), whose days are the other's.
func (item ImportItem) sameAs(c ImportCombine) (same, keepImported bool) {
	choice := ""
	if c.Pass < len(item.Choices) {
		choice = item.Choices[c.Pass].Duplicate
	}
	switch choice {
	case models.HistoryImportDuplicateSameBookDays:
		return true, false
	case models.HistoryImportDuplicateSameImportedDays:
		return true, true
	case models.HistoryImportDuplicateSeparate:
		return false, false
	}
	return c.Undated, false
}

// ImportCombine is an imported pass that combines with a Read-through the
// user has.
type ImportCombine struct {
	// ReadThrough is the Read-through it combines with, and Existing its
	// pass when planned, before this item or a later one changes it.
	ReadThrough *models.ReadThrough
	Existing    Pass
	Imported    Pass
	// Pass is the imported pass's place in the item's Passes.
	Pass int
	// FromItem is the earlier item whose pass the Read-through is, when
	// planning several items for one Book, -1 for one the user has.
	FromItem int
	// Conflict is true when a day both know differs.
	Conflict bool
	// ShishoDays and ImportedDays are the combined pass's days keeping the
	// Read-through's or the imported pass's, each with any missing filled
	// in from the other.
	ShishoDays   PassDays
	ImportedDays PassDays
	// Outcome is the outcome a Read-through the pass shares listening with
	// takes from it, such as a finish of one underway, empty for none.
	Outcome string
	// Undated is a possible duplicate where one of the two passes has no
	// days, which pair unless the user keeps them separate (the note on ADR
	// 0034).
	Undated bool
}

// changes reports whether combining with keep changes the Read-through's
// days or outcome.
func (c ImportCombine) changes(keepImported bool) bool {
	days := c.days(keepImported)
	return !sameDay(days.BeginDay, c.ReadThrough.BeginDay) || !sameDay(days.EndDay, c.ReadThrough.EndDay) ||
		c.Outcome != "" && c.Outcome != c.ReadThrough.Outcome
}

func (c ImportCombine) days(keepImported bool) PassDays {
	if keepImported {
		return c.ImportedDays
	}
	return c.ShishoDays
}

func sameDay(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// ImportPlan is what applying a row would do.
type ImportPlan struct {
	// Creates are the passes that become Read-throughs of their own, and
	// CreatesAt each one's place in the item's Passes.
	Creates   []Pass
	CreatesAt []int
	// Combines are the passes that combine with one the user has by the
	// pairing rule.
	Combines []ImportCombine
	// Duplicates are passes the pairing rule keeps separate from one of
	// the Book's with the same outcome, which the user may say are the
	// same pass. They're also in Creates while the row keeps them
	// separate.
	Duplicates []ImportCombine
	// Links are the user's Unlinked Read-throughs of the row's identity
	// that linking it to a Book links too.
	Links []*models.ReadThrough
	// Joins are the Unlinked Read-throughs of the identity an unlinked row
	// joins.
	Joins []*models.ReadThrough
	// RatingApplies is whether the row's Rating goes to the Book, or to its
	// Unlinked Read-throughs: they have none.
	RatingApplies bool
	// LinksRating is whether linking Links gives the Book the Rating of one
	// of them: the user hasn't rated the Book.
	LinksRating bool
	// Status and StatusAfter are the Book's Reading Status now and once the
	// row is applied, nil for none and for a row staying unlinked.
	// StatusAfter takes the row's Reference choice as made.
	Status      *string
	StatusAfter *string
	// NeedsReferenceChoice is a pass underway landing on a Reference Book.
	NeedsReferenceChoice bool
	// Ended is the Book's Read-through that ended after a pass underway
	// the row brings began, or the latest to end when the pass has no
	// begin day: the services disagree about whether it's underway. Nil
	// for none.
	Ended *ImportEnded
	// ToRead is what applying a row on the export's To Read does with To
	// Read (a models.HistoryImportToRead), nil for a row that isn't on it.
	ToRead *string
	// ToReadPosition is the place on the user's To Read, from 1, that the
	// Book is at once applied: where it lands when the row adds it, or the
	// place it keeps when it's on To Read already. 0 for neither.
	ToReadPosition int
	// statusUnqueued is StatusAfter had the row not joined To Read.
	statusUnqueued *string
}

// ImportEnded is a Read-through of the Book that ended, with its days as
// the Book has them by the row's turn, which a pass underway clashes with.
type ImportEnded struct {
	ReadThrough *models.ReadThrough
	Pass        Pass
	// FromItem is the earlier item whose pass the Read-through is, -1 for
	// one the user has.
	FromItem int
}

// ImportCounts are what applying a History Import did.
type ImportCounts struct {
	Created         int
	UnlinkedCreated int
	Updated         int
	Linked          int
	Ratings         int
	ToReadAdded     int
	Sessions        int
}

// planSharedToRead corrects the To Read plans of items whose Book other
// items go to as well, as Apply adds to To Read once every item is in. A
// Book another item brings Read-throughs to isn't queued, and one underway
// leaves To Read even when it's queued already. An unlinked item's new
// Read-throughs count for the Book of the next item of its identity, which
// links them, and not for another's after it. A Book an earlier item on
// the export's To Read queues is on it by its turn.
func (run *importRun) planSharedToRead(plans []ImportPlan) {
	type brought struct{ any, underway bool }
	join := func(a, b brought) brought { return brought{a.any || b.any, a.underway || b.underway} }
	brings := func(plan ImportPlan) brought {
		passes := slices.Clone(plan.Creates)
		for _, rt := range plan.Links {
			passes = append(passes, PassOf(rt))
		}
		return brought{len(passes) > 0, slices.ContainsFunc(passes, func(p Pass) bool {
			return p.Outcome == models.ReadThroughOutcomeUnderway
		})}
	}
	byBook := map[int]brought{}
	byGroup := map[int]brought{}
	firstPlace := map[int]int{}
	for i, item := range run.items {
		if item.BookID == nil {
			g := run.targetGroup(i)
			byGroup[g] = join(byGroup[g], brings(plans[i]))
			continue
		}
		id := *item.BookID
		g := run.itemGroup(i)
		byBook[id] = join(byBook[id], join(brings(plans[i]), byGroup[g]))
		delete(byGroup, g)
		if plans[i].ToRead != nil && *plans[i].ToRead == models.HistoryImportToReadAdd {
			if first, ok := firstPlace[id]; !ok || item.ToReadPlace < first {
				firstPlace[id] = item.ToReadPlace
			}
		}
	}
	for i, item := range run.items {
		plan := &plans[i]
		if item.BookID == nil || plan.ToRead == nil {
			continue
		}
		b := byBook[*item.BookID]
		reason := *plan.ToRead
		switch {
		case reason != models.HistoryImportToReadAdd && reason != models.HistoryImportToReadQueued:
			continue
		case b.underway:
			reason = models.HistoryImportToReadUnderway
		case reason == models.HistoryImportToReadQueued:
			continue
		case b.any:
			reason = models.HistoryImportToReadRead
		case firstPlace[*item.BookID] < item.ToReadPlace:
			reason = models.HistoryImportToReadQueued
		default:
			continue
		}
		plan.ToRead = &reason
		plan.StatusAfter = plan.statusUnqueued
	}
}

// ApplyImport applies items for user, in order, in one transaction, and
// then runs finish in it with what it did, so the caller can record the
// import with the rest. The caller checks the user can reach each item's
// Book. Each item goes through the pairing rule against what the user has
// by then, earlier items included, so applying the same items again
// creates nothing.
func (svc *Service) ApplyImport(ctx context.Context, userID int, items []ImportItem, today string, finish func(ctx context.Context, tx bun.Tx, counts ImportCounts) error) (ImportCounts, error) {
	var counts ImportCounts
	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		counts = ImportCounts{}
		run, err := newImportRun(ctx, tx, userID, items, today, svc.now())
		if err != nil {
			return err
		}
		for _, item := range items {
			if item.ReadThroughID != nil && !slices.ContainsFunc(run.unlinked, func(rt *models.ReadThrough) bool { return rt.ID == *item.ReadThroughID }) {
				return ErrImportTargetGone
			}
		}
		for i := range items {
			if err := run.apply(ctx, tx, i, &counts); err != nil {
				return err
			}
		}
		if err := LayOutDays(ctx, tx, userID, run.days); err != nil {
			return err
		}
		if err := run.applyToRead(ctx, tx, &counts); err != nil {
			return err
		}
		return finish(ctx, tx, counts)
	})
	return counts, err
}

// importRun is what planning or applying items needs to know of the
// user's Unlinked Read-throughs: which identity each is, by
// groupReadThroughs, along with the items' own.
type importRun struct {
	userID int
	items  []ImportItem
	today  string
	now    time.Time
	// unlinked are the user's Unlinked Read-throughs when the run began,
	// and groups their identities, then the items'.
	unlinked []*models.ReadThrough
	groups   []int
	// created are the Unlinked Read-throughs applying made, by identity.
	created map[int][]int
	// days are the days applying added Reading Sessions that know only
	// their day on, which LayOutDays lays out once every item is in.
	days []string
	// claimed are the user's Read-throughs, from before the run, that an
	// item combined with, and made the ones it made.
	claimed, made map[int]bool
}

func newImportRun(ctx context.Context, db bun.IDB, userID int, items []ImportItem, today string, now time.Time) (*importRun, error) {
	run := &importRun{userID: userID, items: items, today: today, now: now, created: map[int][]int{}, claimed: map[int]bool{}, made: map[int]bool{}}
	err := db.NewSelect().Model(&run.unlinked).Where("rt.user_id = ? AND rt.book_id IS NULL", userID).OrderExpr("rt.id").Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	keys := make([]bookmatch.Key, len(items))
	for i, item := range items {
		identity := identityOf(item.Title, item.Authors, item.Identifiers)
		// Audible's listening history alone names no authors, so its titles
		// match Unlinked Read-throughs by title alone (ADR 0039).
		identity.TitleOnly = item.Listening != nil
		keys[i] = bookmatch.Prepare(identity)
	}
	run.groups = groupReadThroughs(run.unlinked, keys)
	return run, nil
}

// itemGroup is the identity of item i.
func (run *importRun) itemGroup(i int) int {
	return run.groups[len(run.unlinked)+i]
}

// targetGroup is the identity unlinked item i joins: its chosen Unlinked
// Read-through's, or its own when it chose none or that one has since been
// linked or deleted.
func (run *importRun) targetGroup(i int) int {
	if id := run.items[i].ReadThroughID; id != nil {
		for j, rt := range run.unlinked {
			if rt.ID == *id {
				return run.groups[j]
			}
		}
	}
	return run.itemGroup(i)
}

// members are the user's Unlinked Read-throughs of identity group now,
// earliest first: those there when the run began that still are, and
// those it made.
func (run *importRun) members(ctx context.Context, db bun.IDB, group int) ([]*models.ReadThrough, error) {
	ids := slices.Clone(run.created[group])
	for j, rt := range run.unlinked {
		if run.groups[j] == group {
			ids = append(ids, rt.ID)
		}
	}
	var rts []*models.ReadThrough
	if len(ids) == 0 {
		return rts, nil
	}
	err := db.NewSelect().
		Model(&rts).
		Where("rt.user_id = ? AND rt.book_id IS NULL AND rt.id IN (?)", run.userID, bun.List(ids)).
		OrderExpr("COALESCE(rt.begin_day, rt.end_day) IS NULL, COALESCE(rt.begin_day, rt.end_day), rt.id").
		Scan(ctx)
	return rts, errors.WithStack(err)
}

// bookReadThroughs are the user's Read-throughs of bookID, oldest
// recorded first.
func (run *importRun) bookReadThroughs(ctx context.Context, db bun.IDB, bookID int) ([]*models.ReadThrough, error) {
	var rts []*models.ReadThrough
	err := db.NewSelect().Model(&rts).Where("rt.user_id = ? AND rt.book_id = ?", run.userID, bookID).OrderExpr("rt.id").Scan(ctx)
	return rts, errors.WithStack(err)
}

// userBook is the user's record of bookID, zero when there's none.
func (run *importRun) userBook(ctx context.Context, db bun.IDB, bookID int) (*models.UserBook, error) {
	ub := &models.UserBook{}
	err := db.NewSelect().Model(ub).Where("ub.user_id = ? AND ub.book_id = ?", run.userID, bookID).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return &models.UserBook{}, nil
	}
	return ub, errors.WithStack(err)
}

// incomingPasses are item's passes as they'd land on a Book, after its
// Reference choice when the Book is Reference.
func incomingPasses(item ImportItem, reference bool, today string) []Pass {
	passes := make([]Pass, len(item.Passes))
	for i, p := range item.Passes {
		passes[i] = Pass{Outcome: p.Outcome, BeginDay: p.BeginDay, EndDay: p.EndDay}
		if reference {
			passes[i] = referencePass(passes[i], item.Reference, today)
		}
	}
	return passes
}

// referencePass is p, landing on a Reference Book, after choice: a pass
// underway the user chose to end ends on today, or on its begin day when
// that's later.
func referencePass(p Pass, choice, today string) Pass {
	if p.Outcome != models.ReadThroughOutcomeUnderway {
		return p
	}
	switch choice {
	case ReferenceChoiceFinish, ReferenceChoiceAbandon:
		end := today
		// Days are YYYY-MM-DD, so they compare as strings.
		if p.BeginDay != nil && *p.BeginDay > end {
			end = *p.BeginDay
		}
		p.Outcome = models.ReadThroughOutcomeFinished
		if choice == ReferenceChoiceAbandon {
			p.Outcome = models.ReadThroughOutcomeAbandoned
		}
		p.EndDay = &end
	}
	return p
}

// planBook is what applying item to its Book would do: earlier, the
// user's Unlinked Read-throughs of its identity, link to the Book first by
// the pairing rule, keeping the Book's days, as linking a KOReader copy
// does, and then its passes pair with what the Book has.
func planBook(existing, earlier []*models.ReadThrough, item ImportItem, ub *models.UserBook, today string, claimed map[int]bool) ImportPlan {
	plan := ImportPlan{Links: earlier}
	before := make([]statusPass, len(existing))
	for j, rt := range existing {
		before[j] = statusPass{pass: PassOf(rt), paused: rt.Paused, order: rt.ID}
	}
	plan.Status = readingStatus(before, ub.ToReadPosition != nil, ub.Reference)
	reference := ub.Reference
	for _, p := range item.Passes {
		if p.Outcome == models.ReadThroughOutcomeUnderway {
			plan.NeedsReferenceChoice = reference
		}
	}
	for _, rt := range earlier {
		if rt.Outcome == models.ReadThroughOutcomeUnderway {
			plan.NeedsReferenceChoice = reference
		}
	}
	// Apply acts on the choice only while the row needs it, so a choice
	// left from before changes nothing.
	if plan.NeedsReferenceChoice && item.Reference == ReferenceChoiceRemoveReference {
		reference = false
	}

	// The Book's passes once earlier ones are linked: each earlier one
	// combines with a pass of the Book's it pairs with, or lands as its
	// own. A combined pass stands for the Book's Read-through, and takes
	// the passes the earlier one remembered, as combineInto does.
	type bookPass struct {
		rt         *models.ReadThrough
		pass       Pass
		remembered []models.ReadThroughPass
		// landed are the earlier Read-throughs combined into it, whose
		// listening is its once linked.
		landed []int
	}
	passes := make([]bookPass, 0, len(existing)+len(earlier))
	for _, rt := range existing {
		passes = append(passes, bookPass{rt: rt, pass: PassOf(rt)})
	}
	landed := map[int]bool{}
	for _, rt := range earlier {
		pass := PassOf(rt)
		if reference {
			pass = referencePass(pass, item.Reference, today)
		}
		var open []Pass
		var at []int
		for j, p := range passes {
			if !landed[j] {
				open = append(open, p.pass)
				at = append(at, j)
			}
		}
		pairing := PairPasses(open, []Pass{pass})[0]
		if pairing.Existing >= 0 {
			j := at[pairing.Existing]
			days := CombinedDays(passes[j].pass, pass)
			passes[j].pass.BeginDay, passes[j].pass.EndDay = days.BeginDay, days.EndDay
			passes[j].remembered = withMerged(passes[j].remembered, rt.MergedPasses)
			passes[j].landed = append(passes[j].landed, rt.ID)
			landed[j] = true
			continue
		}
		passes = append(passes, bookPass{rt: rt, pass: pass})
		landed[len(passes)-1] = true
	}
	// Once linked, Apply reads the Book's Read-throughs in the order they
	// were recorded, which decides which pass a duplicate is taken to be.
	slices.SortStableFunc(passes, func(a, b bookPass) int { return a.rt.ID - b.rt.ID })

	current := make([]Pass, len(passes))
	merged := make([][]models.ReadThroughPass, len(passes))
	for j, p := range passes {
		current[j] = p.pass
		merged[j] = withMerged(p.rt.MergedPasses, p.remembered)
	}
	incoming := incomingPasses(item, reference, today)
	ids := make([][]int, len(passes))
	for j, p := range passes {
		ids[j] = append([]int{p.rt.ID}, p.landed...)
	}
	pairings, known, byListening := pairImport(current, merged, ids, incoming, item)
	paired := make([]bool, len(passes))
	var unpaired []int
	for k, pairing := range pairings {
		if pairing.Existing < 0 {
			unpaired = append(unpaired, k)
			continue
		}
		paired[pairing.Existing] = true
		p := passes[pairing.Existing]
		if byListening[k] {
			reopen := true
			for j, other := range passes {
				if j != pairing.Existing && other.pass.Outcome == models.ReadThroughOutcomeUnderway {
					reopen = false
				}
			}
			plan.Combines = append(plan.Combines, listeningCombine(p.rt, p.pass, incoming[k], k, reopen, item.freshEnd(k)))
			continue
		}
		plan.Combines = append(plan.Combines, combineOf(p.rt, p.pass, incoming[k], k, pairing.Match == PassesConflict, known[k]))
	}

	// An ended pass with no days that nothing paired with pairs with one of
	// the same outcome that has them, unless the user keeps them separate.
	undated, same := pairUndated(current, paired, incoming, unpaired, item.keepsSeparate)
	for _, j := range undated {
		paired[j] = true
	}
	for _, k := range unpaired {
		if j, ok := same[k]; ok {
			paired[j] = true
			p := passes[j]
			plan.Combines = append(plan.Combines, combineOf(p.rt, p.pass, incoming[k], k, false, false))
		}
	}

	// A pass the rule keeps separate, next to one of the Book's of the same
	// outcome that nothing paired with, may be the same pass, as a Mark as
	// read on the day Shisho was set up is of a finish years before. One an
	// earlier item of the import combined with (claimed) is that item's.
	var spare []Pass
	var spareAt []int
	for j, p := range passes {
		if !paired[j] && !claimed[p.rt.ID] && p.pass.Outcome != models.ReadThroughOutcomeUnderway {
			spare = append(spare, p.pass)
			spareAt = append(spareAt, j)
		}
	}
	taken := map[int]bool{}
	for _, k := range unpaired {
		var duplicate *ImportCombine
		if j, ok := undated[k]; ok {
			p := passes[j]
			c := combineOf(p.rt, p.pass, incoming[k], k, false, false)
			c.Undated = true
			duplicate = &c
		}
		_, combined := same[k]
		if combined && duplicate == nil {
			continue
		}
		for s, pass := range spare {
			if duplicate != nil || taken[s] || pass.Outcome != incoming[k].Outcome {
				continue
			}
			taken[s] = true
			p := passes[spareAt[s]]
			c := combineOf(p.rt, p.pass, incoming[k], k, true, false)
			duplicate = &c
		}
		if duplicate != nil {
			plan.Duplicates = append(plan.Duplicates, *duplicate)
		}
		isSame := combined
		if duplicate != nil && !isSame {
			isSame, _ = item.sameAs(*duplicate)
		}
		if !isSame {
			plan.Creates = append(plan.Creates, incoming[k])
			plan.CreatesAt = append(plan.CreatesAt, k)
		}
	}

	// Only a pass underway that comes in as a Read-through of its own
	// clashes: one paired with a Read-through the Book has adds nothing.
	var ended *statusPass
	for _, in := range plan.Creates {
		if in.Outcome != models.ReadThroughOutcomeUnderway {
			continue
		}
		for j, p := range passes {
			if p.pass.Outcome == models.ReadThroughOutcomeUnderway || p.pass.EndDay == nil && in.BeginDay != nil {
				continue
			}
			if in.BeginDay == nil || *p.pass.EndDay > *in.BeginDay {
				// The latest to end is the one to name.
				candidate := &statusPass{pass: p.pass, order: p.rt.ID}
				if ended == nil || laterEnd(candidate, ended) {
					ended = candidate
					plan.Ended = &ImportEnded{ReadThrough: passes[j].rt, Pass: p.pass, FromItem: -1}
				}
			}
		}
	}

	hasRating := ub.Rating != nil
	for _, rt := range earlier {
		plan.LinksRating = plan.LinksRating || ub.Rating == nil && rt.Rating != nil
		hasRating = hasRating || rt.Rating != nil
	}
	plan.RatingApplies = item.RatingUnits != nil && !hasRating

	// The Book's passes once applied: its own and the linked ones with the
	// days the combines give them, then the new ones, recorded last.
	after := make([]statusPass, 0, len(passes)+len(plan.Creates))
	for _, p := range passes {
		after = append(after, statusPass{pass: p.pass, paused: p.rt.Paused, order: p.rt.ID})
	}
	settle := func(c ImportCombine, keepImported bool) {
		for j := range after {
			if after[j].order == c.ReadThrough.ID && c.changes(keepImported) {
				days := c.days(keepImported)
				after[j].pass.BeginDay, after[j].pass.EndDay = days.BeginDay, days.EndDay
				if c.Outcome != "" {
					after[j].pass.Outcome = c.Outcome
					after[j].paused = false
				}
			}
		}
	}
	for _, c := range plan.Combines {
		settle(c, c.Conflict && item.keepsImported(c.Pass))
	}
	for _, c := range plan.Duplicates {
		if same, keepImported := item.sameAs(c); same {
			settle(c, keepImported)
		}
	}
	for k, pass := range plan.Creates {
		after = append(after, statusPass{pass: pass, paused: importPaused(item), order: math.MaxInt - len(plan.Creates) + k})
	}
	toRead := ub.ToReadPosition != nil
	plan.statusUnqueued = readingStatus(after, toRead, reference)
	if item.ToReadPlace > 0 {
		var all []Pass
		for _, p := range after {
			all = append(all, p.pass)
		}
		plan.ToRead = ptrTo(toReadPlan(all, toRead, reference))
		toRead = toRead || *plan.ToRead == models.HistoryImportToReadAdd
	}
	plan.StatusAfter = readingStatus(after, toRead, reference)
	return plan
}

// toReadPlan is what a row on the export's To Read does with To Read for a
// Book that, once the row is applied, has passes, is on To Read already or
// not, and is Reference or not. A Book read before, or being read, isn't
// queued for a reread the user never asked for, and a Reference Book stays
// Reference.
func toReadPlan(passes []Pass, queued, reference bool) string {
	switch {
	case queued:
		return models.HistoryImportToReadQueued
	case slices.ContainsFunc(passes, func(p Pass) bool { return p.Outcome == models.ReadThroughOutcomeUnderway }):
		return models.HistoryImportToReadUnderway
	case len(passes) > 0:
		return models.HistoryImportToReadRead
	case reference:
		return models.HistoryImportToReadReference
	}
	return models.HistoryImportToReadAdd
}

func ptrTo[T any](v T) *T { return &v }

// statusPass is a pass as the Reading Status reads it, order saying which
// was recorded last.
type statusPass struct {
	pass   Pass
	paused bool
	order  int
}

// readingStatus is the Reading Status a Book with passes has, as
// StatusExpr derives it, nil for none.
func readingStatus(passes []statusPass, toRead, reference bool) *string {
	status := func(s string) *string { return &s }
	for _, p := range passes {
		if p.pass.Outcome == models.ReadThroughOutcomeUnderway && !p.paused {
			return status(models.ReadingStatusCurrentlyReading)
		}
	}
	for _, p := range passes {
		if p.pass.Outcome == models.ReadThroughOutcomeUnderway {
			return status(models.ReadingStatusPaused)
		}
	}
	switch {
	case toRead:
		return status(models.ReadingStatusToRead)
	case reference:
		return status(models.ReadingStatusReference)
	}
	var latest *statusPass
	for i := range passes {
		p := &passes[i]
		if latest == nil || laterEnd(p, latest) {
			latest = p
		}
	}
	switch {
	case latest == nil:
		return nil
	case latest.pass.Outcome == models.ReadThroughOutcomeFinished:
		return status(models.ReadingStatusRead)
	default:
		return status(models.ReadingStatusDidNotFinish)
	}
}

// laterEnd reports whether a ended after b: the later end day, a dated
// one before an undated one, and on a tie the one recorded last.
func laterEnd(a, b *statusPass) bool {
	switch {
	case (a.pass.EndDay == nil) != (b.pass.EndDay == nil):
		return a.pass.EndDay != nil
	case a.pass.EndDay != nil && *a.pass.EndDay != *b.pass.EndDay:
		// Days are YYYY-MM-DD, so they compare as strings.
		return *a.pass.EndDay > *b.pass.EndDay
	default:
		return a.order > b.order
	}
}

// pairImport pairs incoming, an item's passes, with existing, the
// Read-throughs ids whose passes they are, with any combined into them (merged[j] are existing[j]'s
// MergedPasses): first each pass with the Read-through it shares listening
// with (byListening), and then the rest as pairKnown does, those with days
// before those without, leaving ended ones without days the user hasn't
// paired before to pairUndated. A Read-through that once took in a pass with no
// days remembers it, and pairing a dated pass with it first keeps an
// undated one from taking it, so the order of imports doesn't change the
// result (the note on ADR 0034).
func pairImport(existing []Pass, merged [][]models.ReadThroughPass, ids [][]int, incoming []Pass, item ImportItem) ([]Pairing, []bool, []bool) {
	pairings := make([]Pairing, len(incoming))
	known := make([]bool, len(incoming))
	byListening := make([]bool, len(incoming))
	taken := make([]bool, len(existing))
	for k := range incoming {
		pairings[k] = Pairing{Existing: -1}
		id := item.identified(k)
		if id == 0 {
			continue
		}
		for j := range existing {
			if !taken[j] && slices.Contains(ids[j], id) {
				pairings[k] = Pairing{Existing: j, Match: PassesSame}
				byListening[k], taken[j] = true, true
				break
			}
		}
	}
	// Passes with days pair first, then ones with no days still going.
	// Ended ones with no days pair only as the user said once here, and
	// pairUndated pairs the rest.
	rounds := []func(p Pass) bool{
		func(p Pass) bool { _, _, dated := span(p); return dated },
		func(p Pass) bool { _, _, dated := span(p); return !dated && !ended(p) },
		func(p Pass) bool { _, _, dated := span(p); return !dated && ended(p) },
	}
	for r, in := range rounds {
		var restExisting, restIncoming []Pass
		var restMerged [][]models.ReadThroughPass
		var existingAt, incomingAt []int
		for j, p := range existing {
			if !taken[j] {
				restExisting = append(restExisting, p)
				restMerged = append(restMerged, merged[j])
				existingAt = append(existingAt, j)
			}
		}
		for k, p := range incoming {
			if !byListening[k] && pairings[k].Existing < 0 && in(p) {
				restIncoming = append(restIncoming, p)
				incomingAt = append(incomingAt, k)
			}
		}
		pair := pairKnown
		if r == len(rounds)-1 {
			pair = pairRemembered
		}
		rest, restKnown := pair(restExisting, restMerged, restIncoming)
		for i, pairing := range rest {
			if pairing.Existing >= 0 {
				pairing.Existing = existingAt[pairing.Existing]
				taken[pairing.Existing] = true
			}
			pairings[incomingAt[i]] = pairing
			known[incomingAt[i]] = restKnown[i]
		}
	}
	return pairings, known, byListening
}

// listeningCombine is incoming, the item's pass at place, combining with
// rt, whose pass is now pass, as the Read-through it shares listening with:
// it's that Read-through whatever their outcomes or days say. A finish
// finishes one that wasn't, and the user's answer about a pass that stopped
// partway ends or reopens it; one finished stays so, and one ended stays
// so unless reopen, as a Book can have only one Read-through underway. Its
// days stay, with any missing filled in, and an outcome it takes brings the
// end day, and new listening that ended later (on freshEnd) moves the end
// of one ended there to cover it. Listening it has already leaves an end
// day the user moved.
func listeningCombine(rt *models.ReadThrough, pass, incoming Pass, place int, reopen bool, freshEnd string) ImportCombine {
	outcome := pass.Outcome
	if incoming.Outcome != pass.Outcome && pass.Outcome != models.ReadThroughOutcomeFinished &&
		(incoming.Outcome != models.ReadThroughOutcomeUnderway || reopen) {
		outcome = incoming.Outcome
	}
	days := PassDays{BeginDay: pass.BeginDay, EndDay: pass.EndDay}
	if days.BeginDay == nil {
		days.BeginDay = incoming.BeginDay
	}
	switch {
	case outcome == models.ReadThroughOutcomeUnderway:
		days.EndDay = nil
	case outcome != pass.Outcome:
		days.EndDay = incoming.EndDay
	case days.EndDay == nil:
		days.EndDay = incoming.EndDay
	case incoming.EndDay != nil && freshEnd > *days.EndDay:
		days.EndDay = &freshEnd
	}
	// A beginning the user moved past the end the export now gives yields
	// to the export's, as days never run backward.
	if days.BeginDay != nil && days.EndDay != nil && *days.EndDay < *days.BeginDay {
		days.BeginDay = incoming.BeginDay
		if days.BeginDay == nil || *days.EndDay < *days.BeginDay {
			days.BeginDay = days.EndDay
		}
	}
	c := ImportCombine{
		ReadThrough:  rt,
		Existing:     pass,
		Imported:     incoming,
		Pass:         place,
		FromItem:     -1,
		ShishoDays:   days,
		ImportedDays: days,
	}
	if outcome != pass.Outcome {
		c.Outcome = outcome
	}
	return c
}

// combineOf is incoming, the item's pass at place, combining with rt,
// whose pass is now pass. One the user said once is rt's (known) keeps
// rt's days, whatever they choose.
func combineOf(rt *models.ReadThrough, pass, incoming Pass, place int, conflict, known bool) ImportCombine {
	c := ImportCombine{
		ReadThrough:  rt,
		Existing:     pass,
		Imported:     incoming,
		Pass:         place,
		FromItem:     -1,
		Conflict:     conflict,
		ShishoDays:   CombinedDays(pass, incoming),
		ImportedDays: CombinedDays(incoming, pass),
	}
	if known {
		days := PassDays{BeginDay: pass.BeginDay, EndDay: pass.EndDay}
		c.ShishoDays, c.ImportedDays = days, days
	}
	return c
}

// planUnlinked is what applying item, staying unlinked, would do: its
// passes pair with group, the Unlinked Read-throughs of the identity it
// joins.
func planUnlinked(group []*models.ReadThrough, item ImportItem) ImportPlan {
	plan := ImportPlan{Joins: group}
	current := make([]Pass, len(group))
	merged := make([][]models.ReadThroughPass, len(group))
	hasRating := false
	for j, rt := range group {
		current[j] = PassOf(rt)
		merged[j] = rt.MergedPasses
		hasRating = hasRating || rt.Rating != nil
	}
	incoming := incomingPasses(item, false, "")
	ids := make([][]int, len(group))
	for j, rt := range group {
		ids[j] = []int{rt.ID}
	}
	pairings, known, byListening := pairImport(current, merged, ids, incoming, item)
	paired := make([]bool, len(group))
	var unpaired []int
	for k, pairing := range pairings {
		if pairing.Existing < 0 {
			unpaired = append(unpaired, k)
			continue
		}
		paired[pairing.Existing] = true
		if byListening[k] {
			plan.Combines = append(plan.Combines, listeningCombine(group[pairing.Existing], current[pairing.Existing], incoming[k], k, true, item.freshEnd(k)))
			continue
		}
		plan.Combines = append(plan.Combines, combineOf(group[pairing.Existing], current[pairing.Existing], incoming[k], k, pairing.Match == PassesConflict, known[k]))
	}
	// An ended pass with no days pairs with one that has them, as on a Book.
	undated, same := pairUndated(current, paired, incoming, unpaired, item.keepsSeparate)
	for _, k := range unpaired {
		if j, ok := same[k]; ok {
			plan.Combines = append(plan.Combines, combineOf(group[j], current[j], incoming[k], k, false, false))
		}
	}
	for _, k := range unpaired {
		_, combined := same[k]
		if j, ok := undated[k]; ok {
			c := combineOf(group[j], current[j], incoming[k], k, false, false)
			c.Undated = true
			plan.Duplicates = append(plan.Duplicates, c)
			if same, _ := item.sameAs(c); same {
				continue
			}
		}
		if combined {
			continue
		}
		plan.Creates = append(plan.Creates, incoming[k])
		plan.CreatesAt = append(plan.CreatesAt, k)
	}
	plan.RatingApplies = item.RatingUnits != nil && !hasRating && (len(group) > 0 || len(plan.Creates) > 0)
	if item.ToReadPlace > 0 {
		plan.ToRead = ptrTo(models.HistoryImportToReadUnlinked)
	}
	return plan
}

// apply applies item i in tx, adding what it did to counts.
func (run *importRun) apply(ctx context.Context, tx bun.Tx, i int, counts *ImportCounts) error {
	item := run.items[i]
	if item.BookID == nil {
		return run.applyUnlinked(ctx, tx, i, counts)
	}
	bookID := *item.BookID
	existing, err := run.bookReadThroughs(ctx, tx, bookID)
	if err != nil {
		return err
	}
	earlier, err := run.members(ctx, tx, run.itemGroup(i))
	if err != nil {
		return err
	}
	ub, err := run.userBook(ctx, tx, bookID)
	if err != nil {
		return err
	}
	plan := planBook(existing, earlier, item, ub, run.today, run.claimed)
	if plan.NeedsReferenceChoice {
		switch item.Reference {
		case ReferenceChoiceFinish, ReferenceChoiceAbandon:
		case ReferenceChoiceRemoveReference:
			if err := chooseStatus(ctx, tx, run.userID, bookID, false, run.now); err != nil {
				return err
			}
		default:
			return ErrImportNeedsReferenceChoice
		}
	}

	// Earlier Unlinked Read-throughs of the row link first, as linking a
	// KOReader copy links its own (LinkCopy).
	var landed []int
	// Linking may combine an earlier Read-through into one of the Book's,
	// whose listening the item's passes then share.
	linkedAs := map[int]int{}
	for _, rt := range earlier {
		choices := LinkChoices{Today: run.today, KeepDays: KeepDaysBook, passed: landed, importing: true}
		linkPlan, err := planLink(ctx, tx, rt, bookID, choices)
		if err != nil {
			return err
		}
		if linkPlan.NeedsReferenceChoice {
			choices.Reference = item.Reference
		}
		linked, err := linkReadThrough(ctx, tx, run.userID, rt.ID, bookID, choices, run.now)
		if err != nil {
			return err
		}
		landed = append(landed, linked.ID)
		linkedAs[rt.ID] = linked.ID
		counts.Linked++
	}

	if len(earlier) > 0 {
		item.Identified = slices.Clone(item.Identified)
		for k, id := range item.Identified {
			if to, ok := linkedAs[id]; ok {
				item.Identified[k] = to
			}
		}
		if existing, err = run.bookReadThroughs(ctx, tx, bookID); err != nil {
			return err
		}
		if ub, err = run.userBook(ctx, tx, bookID); err != nil {
			return err
		}
		plan = planBook(existing, nil, item, ub, run.today, run.claimed)
	}
	known := []models.ReadThroughIdentity{importIdentity(item)}
	passRT := map[int]int{}
	for _, c := range plan.Combines {
		if err := run.combine(ctx, tx, c, c.Conflict && item.keepsImported(c.Pass), known, counts); err != nil {
			return err
		}
		passRT[c.Pass] = c.ReadThrough.ID
	}
	for _, c := range plan.Duplicates {
		if same, keepImported := item.sameAs(c); same {
			if err := run.combine(ctx, tx, c, keepImported, known, counts); err != nil {
				return err
			}
			passRT[c.Pass] = c.ReadThrough.ID
		}
	}
	for k, pass := range plan.Creates {
		id, err := run.createOnBook(ctx, tx, bookID, pass, item, counts)
		if err != nil {
			return err
		}
		run.made[id] = true
		passRT[plan.CreatesAt[k]] = id
	}
	if plan.RatingApplies {
		if err := setRating(ctx, tx, run.userID, bookID, item.RatingUnits, run.now); err != nil {
			return err
		}
		counts.Ratings++
	}
	return run.listen(ctx, tx, item, passRT, counts)
}

// listen records item's listening as Reading Sessions, on the
// Read-throughs of its passes (passRT), and keeps the days it touched for
// LayOutDays once every item is in.
func (run *importRun) listen(ctx context.Context, tx bun.Tx, item ImportItem, passRT map[int]int, counts *ImportCounts) error {
	days, err := run.addSessions(ctx, tx, item, passRT, counts)
	run.days = append(run.days, days...)
	return err
}

// applyToRead puts the Books of the items on the export's To Read at the
// end of the user's To Read, in the export's order, once every item's
// Read-throughs are in. It decides each Book against what it has by then,
// not the plans, so another item's Read-throughs on the same Book count.
func (run *importRun) applyToRead(ctx context.Context, tx bun.Tx, counts *ImportCounts) error {
	var queued []ImportItem
	for _, item := range run.items {
		if item.ToReadPlace > 0 && item.BookID != nil {
			queued = append(queued, item)
		}
	}
	slices.SortStableFunc(queued, func(a, b ImportItem) int { return a.ToReadPlace - b.ToReadPlace })
	ids := make([]int, len(queued))
	for i, item := range queued {
		ids[i] = *item.BookID
	}
	passes := map[int][]Pass{}
	userBooks := map[int]*models.UserBook{}
	for batch := range slices.Chunk(ids, 500) {
		var rts []*models.ReadThrough
		err := tx.NewSelect().Model(&rts).Where("rt.user_id = ? AND rt.book_id IN (?)", run.userID, bun.List(batch)).Scan(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		for _, rt := range rts {
			passes[*rt.BookID] = append(passes[*rt.BookID], PassOf(rt))
		}
		var ubs []*models.UserBook
		err = tx.NewSelect().Model(&ubs).Where("ub.user_id = ? AND ub.book_id IN (?)", run.userID, bun.List(batch)).Scan(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		for _, ub := range ubs {
			userBooks[ub.BookID] = ub
		}
	}
	var bookIDs []int
	for _, id := range ids {
		ub := userBooks[id]
		if ub == nil {
			ub = &models.UserBook{}
		}
		if toReadPlan(passes[id], ub.ToReadPosition != nil, ub.Reference) == models.HistoryImportToReadAdd {
			bookIDs = append(bookIDs, id)
		}
	}
	added, err := appendToRead(ctx, tx, run.userID, bookIDs, run.now)
	counts.ToReadAdded = added
	return err
}

// combine gives c's Read-through the combined days, keeping the imported
// pass's with keepImported. When those aren't the imported pass's, the
// Read-through remembers the pass, so a later import of it pairs with it
// again, and it remembers known, the identities the row was matched to it
// by hand as.
func (run *importRun) combine(ctx context.Context, tx bun.Tx, c ImportCombine, keepImported bool, known []models.ReadThroughIdentity, counts *ImportCounts) error {
	days := c.days(keepImported)
	rt := c.ReadThrough
	if !run.made[rt.ID] {
		run.claimed[rt.ID] = true
	}
	before := PassOf(rt)
	var columns []string
	reopened := false
	if c.changes(keepImported) {
		rt.BeginDay, rt.EndDay = days.BeginDay, days.EndDay
		columns = append(columns, "begin_day", "end_day")
		if c.Outcome != "" && c.Outcome != rt.Outcome {
			rt.Outcome = c.Outcome
			rt.Paused = false
			rt.StateChangedAt = &run.now
			columns = append(columns, "outcome", "paused", "state_changed_at")
			if reopened = rt.Outcome == models.ReadThroughOutcomeUnderway && rt.BookID != nil; reopened {
				// Reopening takes the Book off To Read, as starting it does.
				ub, err := run.userBook(ctx, tx, *rt.BookID)
				if err != nil {
					return err
				}
				rt.LeftToReadPosition = ub.ToReadPosition
				columns = append(columns, "left_to_read_position")
			}
		}
		counts.Updated++
	}
	// Both passes are this one now, whichever days it kept, so importing
	// either again pairs with it.
	after := PassOf(rt)
	merged, addedImported := mergePass(rt.MergedPasses, c.Imported, after)
	merged, addedBefore := mergePass(merged, before, after)
	if addedImported || addedBefore {
		rt.MergedPasses = merged
		columns = append(columns, "merged_passes")
	}
	if identities, added := withKnown(rt.KnownAs, known...); added {
		rt.KnownAs = identities
		columns = append(columns, "known_as")
	}
	// The pass is the import's as well as a KOReader copy's, so deleting
	// the copy's reading history leaves it.
	if rt.KOReaderDocument != nil && !rt.OutlivesCopy {
		rt.OutlivesCopy = true
		columns = append(columns, "outlives_copy")
	}
	if len(columns) == 0 {
		return nil
	}
	rt.UpdatedAt = run.now
	if _, err := tx.NewUpdate().Model(rt).Column(append(columns, "updated_at")...).WherePK().Exec(ctx); err != nil {
		return errors.WithStack(err)
	}
	if !reopened {
		return nil
	}
	if err := leaveToRead(ctx, tx, run.userID, *rt.BookID, run.now); err != nil {
		return err
	}
	return chooseStatus(ctx, tx, run.userID, *rt.BookID, false, run.now)
}

// createOnBook records pass as a Read-through of bookID. A pass underway
// takes the Book off To Read, as starting one does, and leaves the Reading
// Positions where they are.
func (run *importRun) createOnBook(ctx context.Context, tx bun.Tx, bookID int, pass Pass, item ImportItem, counts *ImportCounts) (int, error) {
	rt := &models.ReadThrough{
		CreatedAt: run.now,
		UpdatedAt: run.now,
		UserID:    run.userID,
		BookID:    &bookID,
		BeginDay:  pass.BeginDay,
		EndDay:    pass.EndDay,
		Outcome:   pass.Outcome,
		KnownAs:   []models.ReadThroughIdentity{importIdentity(item)},
	}
	underway := pass.Outcome == models.ReadThroughOutcomeUnderway
	if underway {
		ub, err := run.userBook(ctx, tx, bookID)
		if err != nil {
			return 0, err
		}
		rt.LeftToReadPosition = ub.ToReadPosition
		rt.Paused = importPaused(item)
		rt.BeganAt = &run.now
		rt.StateChangedAt = &run.now
	}
	if _, err := tx.NewInsert().Model(rt).Exec(ctx); err != nil {
		return 0, errors.WithStack(err)
	}
	counts.Created++
	if !underway {
		return rt.ID, nil
	}
	if err := leaveToRead(ctx, tx, run.userID, bookID, run.now); err != nil {
		return 0, err
	}
	return rt.ID, chooseStatus(ctx, tx, run.userID, bookID, false, run.now)
}

// importPaused is whether item's pass underway is paused.
func importPaused(item ImportItem) bool {
	for _, p := range item.Passes {
		if p.Outcome == models.ReadThroughOutcomeUnderway {
			return p.Paused
		}
	}
	return false
}

// applyUnlinked applies unlinked item i: its passes pair with the Unlinked
// Read-throughs of the identity it joins, which take its identifiers, so a
// later import of the row finds them, and its Rating when none has one.
func (run *importRun) applyUnlinked(ctx context.Context, tx bun.Tx, i int, counts *ImportCounts) error {
	item := run.items[i]
	groupID := run.targetGroup(i)
	group, err := run.members(ctx, tx, groupID)
	if err != nil {
		return err
	}
	plan := planUnlinked(group, item)
	passRT := map[int]int{}
	for _, c := range plan.Combines {
		if err := run.combine(ctx, tx, c, c.Conflict && item.keepsImported(c.Pass), nil, counts); err != nil {
			return err
		}
		passRT[c.Pass] = c.ReadThrough.ID
	}
	for _, c := range plan.Duplicates {
		if same, keepImported := item.sameAs(c); same {
			if err := run.combine(ctx, tx, c, keepImported, nil, counts); err != nil {
				return err
			}
			passRT[c.Pass] = c.ReadThrough.ID
		}
	}

	title, authors, identifiers := item.Title, item.Authors, item.Identifiers
	if len(group) > 0 {
		first := group[0]
		if first.BookTitle != nil {
			title = *first.BookTitle
		}
		authors = first.BookAuthors
		identifiers = unionIdentifiers(first.BookIdentifiers, item.Identifiers)
	}
	// The row's identity is kept beside the group's own when the user
	// pointed the row at it by hand, or when the group is a KOReader copy's,
	// whose copy KOReader describes again (DescribeCopy).
	identity := importIdentity(item)
	for _, rt := range group {
		merged := unionIdentifiers(rt.BookIdentifiers, item.Identifiers)
		changed := len(merged) != len(rt.BookIdentifiers)
		if plan.RatingApplies {
			rt.Rating = item.RatingUnits
			changed = true
		}
		if item.Remember || rt.KOReaderDocument != nil {
			var added bool
			rt.KnownAs, added = withKnown(rt.KnownAs, identity)
			changed = changed || added
		}
		if !changed {
			continue
		}
		rt.BookIdentifiers = merged
		rt.UpdatedAt = run.now
		if _, err := tx.NewUpdate().Model(rt).Column("book_identifiers", "rating", "known_as", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	if plan.RatingApplies {
		counts.Ratings++
	}

	for k, pass := range plan.Creates {
		rt := &models.ReadThrough{
			CreatedAt:       run.now,
			UpdatedAt:       run.now,
			UserID:          run.userID,
			BookTitle:       &title,
			BookAuthors:     nonNil(authors),
			BookIdentifiers: nonNil(identifiers),
			BeginDay:        pass.BeginDay,
			EndDay:          pass.EndDay,
			Outcome:         pass.Outcome,
		}
		if item.Remember && len(group) > 0 {
			rt.KnownAs = []models.ReadThroughIdentity{identity}
		}
		if len(group) > 0 && group[0].Rating != nil && !plan.RatingApplies {
			rt.Rating = group[0].Rating
		} else if plan.RatingApplies {
			rt.Rating = item.RatingUnits
		}
		if pass.Outcome == models.ReadThroughOutcomeUnderway {
			rt.Paused = importPaused(item)
			rt.BeganAt = &run.now
			rt.StateChangedAt = &run.now
		}
		if _, err := tx.NewInsert().Model(rt).Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		run.made[rt.ID] = true
		run.created[groupID] = append(run.created[groupID], rt.ID)
		counts.Created++
		counts.UnlinkedCreated++
		passRT[plan.CreatesAt[k]] = rt.ID
	}
	return run.listen(ctx, tx, item, passRT, counts)
}

// unionIdentifiers is have with those of more it lacks added.
func unionIdentifiers(have, more []models.ReadThroughIdentifier) []models.ReadThroughIdentifier {
	out := slices.Clone(have)
	for _, id := range more {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func nonNil[T any](list []T) []T {
	if list == nil {
		return []T{}
	}
	return list
}

// DescribeBooks describes each of bookIDs that user can reach as Reading
// History shows a suggested Book, by id.
func (svc *Service) DescribeBooks(ctx context.Context, user *models.User, bookIDs []int) (map[int]*ReadThroughSuggestion, error) {
	described := map[int]*ReadThroughSuggestion{}
	if len(bookIDs) == 0 {
		return described, nil
	}
	books, err := svc.loadBooks(ctx, bookIDs)
	if err != nil {
		return nil, err
	}
	authors, err := authorNames(ctx, svc.db, bookIDs)
	if err != nil {
		return nil, err
	}
	var rated []models.UserBook
	err = svc.db.NewSelect().Model(&rated).Column("book_id", "rating").
		Where("user_id = ? AND book_id IN (?) AND rating IS NOT NULL", user.ID, bun.List(bookIDs)).
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	ratings := make(map[int]*int, len(rated))
	for _, ub := range rated {
		ratings[ub.BookID] = ub.Rating
	}
	for id, book := range books {
		link := bookLink(user, book)
		if link == nil {
			continue
		}
		s := &ReadThroughSuggestion{Book: *link, Title: book.Title, Subtitle: subtitleOf(book.Subtitle), SortTitle: book.SortTitle, Rating: ratings[id], Authors: nonNil(authors[id])}
		if book.Library != nil {
			s.LibraryName = book.Library.Name
		}
		described[id] = s
	}
	return described, nil
}

// UnlinkedIdentity is one identity among a user's Unlinked Read-throughs:
// the Read-throughs of one book, by groupReadThroughs, named by the earliest.
type UnlinkedIdentity struct {
	ReadThroughIDs []int
	Title          string
	Authors        []string
}

// UnlinkedIdentities are userID's Unlinked Read-throughs, by identity, in
// the order their earliest was recorded.
func (svc *Service) UnlinkedIdentities(ctx context.Context, userID int) ([]UnlinkedIdentity, error) {
	rts, err := svc.unlinkedReadThroughs(ctx, userID)
	if err != nil {
		return nil, err
	}
	groups := groupReadThroughs(rts, nil)
	at := map[int]int{}
	var identities []UnlinkedIdentity
	for i, rt := range rts {
		j, ok := at[groups[i]]
		if !ok {
			title := ""
			if rt.BookTitle != nil {
				title = *rt.BookTitle
			}
			j = len(identities)
			at[groups[i]] = j
			identities = append(identities, UnlinkedIdentity{Title: title, Authors: nonNil(rt.BookAuthors)})
		}
		identities[j].ReadThroughIDs = append(identities[j].ReadThroughIDs, rt.ID)
	}
	return identities, nil
}
