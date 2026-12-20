// Package historyimport brings a user's reading history in from a
// Goodreads or StoryGraph export or Audible's zip (ADR 0034, ADR 0039). An
// upload is parsed, each row matched to a Book the user can reach or left
// unlinked, and kept as a draft History Import the user reviews row by row. Applying it writes
// through the reading service, whose pairing rule makes importing the same
// history again add only what isn't there.
package historyimport

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/bookmatch"
	"github.com/shishobooks/shisho/pkg/database"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/uptrace/bun"
)

// The service returns these for requests the draft's state refuses, which
// the handlers render as 403, 404, 409, or 422.
var (
	ErrNoDraft          = errors.New("no draft import")
	ErrDraftExists      = errors.New("a draft import exists")
	ErrDraftChanged     = errors.New("the draft isn't the one reviewed")
	ErrCardChanged      = errors.New("the card's rows aren't the ones reviewed")
	ErrRowChanged       = errors.New("the row changed since it was read")
	ErrRowsChanged      = errors.New("the draft's rows changed while it was applied")
	ErrRowNotFound      = errors.New("import row not found")
	ErrUndecidedRows    = errors.New("rows are undecided")
	ErrRowNotReady      = errors.New("the row needs a choice")
	ErrBookRequired     = errors.New("a book target needs a book")
	ErrPassNotFound     = errors.New("the row has no such pass")
	ErrPassInShisho     = errors.New("the pass is a read-through the user has")
	ErrPassNotLast      = errors.New("only the last pass can be underway")
	ErrUnderwayInShisho = errors.New("a read-through of the book is already underway")
	ErrRowNotAudible    = errors.New("the row has no listening history")
	ErrNotBrief         = errors.New("only a title too brief to count can be left out")
	ErrNoParts          = errors.New("the card has no titles that can combine")
	ErrPartsNoCard      = errors.New("combining parts needs a card")
	ErrBookNotFound     = errors.New("the book doesn't exist")
	ErrBookNoAccess     = errors.New("the book isn't in a library the user can reach")
	ErrNotUnlinked      = errors.New("the read-through isn't one of the user's unlinked read-throughs")
	ErrShelfNotFound    = errors.New("the export has no such shelf")
	ErrShelfChanged     = errors.New("the draft's shelves changed since they were read")
)

// maxUnlinkedResults is how many Unlinked Read-throughs the picker lists.
const maxUnlinkedResults = 50

// Service parses, matches, keeps, and applies History Imports.
type Service struct {
	db      *bun.DB
	reading *reading.Service
}

// NewService returns a Service over db.
func NewService(db *bun.DB) *Service {
	return &Service{db: db, reading: reading.NewService(db)}
}

// Upload parses r, an export, matches its rows to the Books user can
// reach, and keeps it as user's draft. It refuses a file that isn't an
// export with ErrNotAnExport, and a user who has a draft with
// ErrDraftExists. The file itself isn't kept.
func (s *Service) Upload(ctx context.Context, user *models.User, r io.Reader) (*models.HistoryImport, error) {
	exists, err := s.db.NewSelect().Model((*models.HistoryImport)(nil)).
		Where("hi.user_id = ? AND hi.status = ?", user.ID, models.HistoryImportStatusDraft).
		Exists(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if exists {
		return nil, ErrDraftExists
	}
	parsed, err := readUpload(r)
	if err != nil {
		return nil, err
	}
	rows, err := s.match(ctx, user, parsed.rows)
	if err != nil {
		return nil, err
	}
	for i, row := range rows {
		row.Stretches = []models.HistoryImportStretch{}
		if i < len(parsed.stretches) {
			row.Stretches = parsed.stretches[i]
		}
	}
	now := time.Now()
	imp := &models.HistoryImport{
		CreatedAt:       now,
		UpdatedAt:       now,
		UserID:          user.ID,
		Service:         parsed.service,
		Status:          models.HistoryImportStatusDraft,
		ExcludedShelves: []string{},
	}
	err = s.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewInsert().Model(imp).Exec(ctx); err != nil {
			if database.IsUniqueViolation(err) {
				return ErrDraftExists
			}
			return errors.WithStack(err)
		}
		for batch := range slices.Chunk(rows, 200) {
			for _, row := range batch {
				row.HistoryImportID = imp.ID
			}
			if _, err := tx.NewInsert().Model(&batch).Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return imp, nil
}

// match makes a draft row of each of rows: the Books it's of among those
// user can reach, less any user said "Not this Book" to for its identity,
// narrowed by its format, and the target and group that follow. A row the
// user matched to a Book by hand before goes to that Book, whatever its
// title (reading.KnownBooks).
func (s *Service) match(ctx context.Context, user *models.User, rows []models.HistoryImportRowData) ([]*models.HistoryImportRow, error) {
	keys := make([]bookmatch.Key, len(rows))
	for i, row := range rows {
		keys[i] = rowKey(row)
	}
	libraries := user.GetAccessibleLibraryIDs()
	found, err := bookmatch.Find(ctx, s.db, libraries, keys)
	if err != nil {
		return nil, err
	}
	known, err := s.knownBooks(ctx, user, rows, keys)
	if err != nil {
		return nil, err
	}

	var rejections []*models.RejectedSuggestion
	if err := s.db.NewSelect().Model(&rejections).Where("rjs.user_id = ?", user.ID).Scan(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	rejectionKeys := make([]bookmatch.Key, len(rejections))
	for i, r := range rejections {
		rejectionKeys[i] = bookmatch.Prepare(identity(r.Title, r.Authors, r.Identifiers))
	}

	var candidateIDs []int
	for i := range found {
		candidateIDs = append(candidateIDs, found[i].BookIDs...)
		for _, k := range known[i] {
			candidateIDs = append(candidateIDs, k.id)
		}
	}
	kinds, err := s.fileKinds(ctx, candidateIDs)
	if err != nil {
		return nil, err
	}
	// An identifier finds only the Books whose Files carry it, so a row
	// whose identifiers found none of its format looks for one by title
	// and author too: a listen goes to the audiobook even when only the
	// ebook's File has the ISBN.
	var other []int
	var otherKeys []bookmatch.Key
	for i, data := range rows {
		if found[i].ByIdentifier && data.Format != "" && !slices.ContainsFunc(found[i].BookIDs, func(id int) bool { return suits(id, data.Format, kinds) }) {
			other = append(other, i)
			otherKeys = append(otherKeys, rowKey(models.HistoryImportRowData{Title: data.Title, Authors: data.Authors, Listening: data.Listening}))
		}
	}
	if len(other) > 0 {
		byTitle, err := bookmatch.Find(ctx, s.db, libraries, otherKeys)
		if err != nil {
			return nil, err
		}
		var titleIDs []int
		for _, m := range byTitle {
			titleIDs = append(titleIDs, m.BookIDs...)
		}
		more, err := s.fileKinds(ctx, titleIDs)
		if err != nil {
			return nil, err
		}
		for id, kind := range more {
			kinds[id] = kind
		}
		for n, i := range other {
			format := rows[i].Format
			ids := slices.DeleteFunc(slices.Clone(byTitle[n].BookIDs), func(id int) bool { return !suits(id, format, kinds) })
			if len(ids) > 0 {
				found[i] = bookmatch.Match{BookIDs: ids}
				candidateIDs = append(candidateIDs, ids...)
			}
		}
	}
	reference, err := s.referenceBooks(ctx, user.ID, candidateIDs)
	if err != nil {
		return nil, err
	}

	out := make([]*models.HistoryImportRow, len(rows))
	for i, data := range rows {
		ids, confident := slices.Clone(found[i].BookIDs), found[i].ByIdentifier
		mine := remembered(known[i], data.Format, found[i].ByIdentifier, kinds)
		if len(mine) > 0 {
			// One Shisho finds anyway is as sure as finding it is.
			if !sameIDs(mine, narrow(ids, data.Format, kinds)) {
				confident = true
			}
			ids = mine
		}
		for j, r := range rejections {
			if keys[i].Same(rejectionKeys[j]) {
				ids = slices.DeleteFunc(ids, func(id int) bool { return id == r.BookID })
			}
		}
		if len(mine) == 0 {
			ids = narrow(ids, data.Format, kinds)
		}
		row := &models.HistoryImportRow{
			Position:         i + 1,
			Data:             data,
			CandidateBookIDs: ids,
			PassChoices:      defaultChoices(data),
		}
		row.Target, row.TargetBookID = matchedTarget(ids)
		switch len(ids) {
		case 0:
			row.Group = models.HistoryImportGroupUnlinked
		case 1:
			row.Group = models.HistoryImportGroupSuggested
			if confident {
				row.Group = models.HistoryImportGroupConfident
			}
			if reference[ids[0]] && hasUnderway(data) {
				row.Group = models.HistoryImportGroupNeedsChoice
			}
		default:
			row.Group = models.HistoryImportGroupNeedsChoice
		}
		out[i] = row
	}
	return out, nil
}

// knownBook is a Book the user matched a record of the same book as an
// import row to by hand, by way of a Read-through of it.
type knownBook struct {
	id int
	// row is when the record was the row as the export has it now, the
	// same title, authors, identifiers, and format.
	row bool
	// byIdentifier is when the record shares an identifier with the row.
	byIdentifier bool
}

// knownBooks are, for each of rows, whose keys are keys, the Books user
// can reach that they matched a record of the same book to by hand.
func (s *Service) knownBooks(ctx context.Context, user *models.User, rows []models.HistoryImportRowData, keys []bookmatch.Key) ([][]knownBook, error) {
	out := make([][]knownBook, len(keys))
	known, err := s.reading.KnownBooks(ctx, user.ID)
	if err != nil || len(known) == 0 {
		return out, err
	}
	var ids []int
	for _, k := range known {
		ids = append(ids, k.BookID)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	reachable := map[int]bool{}
	for batch := range slices.Chunk(ids, 500) {
		var books []*models.Book
		err := s.db.NewSelect().Model(&books).Column("b.id", "b.library_id").Where("b.id IN (?)", bun.List(batch)).Scan(ctx)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		for _, book := range books {
			reachable[book.ID] = user.HasLibraryAccess(book.LibraryID)
		}
	}
	knownKeys := make([]bookmatch.Key, len(known))
	for j, k := range known {
		knownKeys[j] = bookmatch.Prepare(identity(k.Identity.Title, k.Identity.Authors, k.Identity.Identifiers))
	}
	index := bookmatch.NewIndex(knownKeys)
	for i, key := range keys {
		if err := ctx.Err(); err != nil {
			return nil, errors.WithStack(err)
		}
		for _, j := range index.Same(key) {
			if reachable[known[j].BookID] {
				out[i] = append(out[i], knownBook{
					id:           known[j].BookID,
					row:          sameRecord(rows[i], known[j].Identity),
					byIdentifier: key.SharesIdentifier(knownKeys[j]),
				})
			}
		}
	}
	return out, nil
}

// sameRecord reports whether identity is row's own, as KnownAs keeps it.
func sameRecord(row models.HistoryImportRowData, identity models.ReadThroughIdentity) bool {
	return row.Title == identity.Title && row.Format == identity.Format &&
		slices.Equal(row.Authors, identity.Authors) && sameIdentifiers(row.Identifiers, identity.Identifiers)
}

func sameIdentifiers(a, b []models.ReadThroughIdentifier) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(id models.ReadThroughIdentifier) bool { return !slices.Contains(b, id) })
}

// remembered are the Books a row goes to because the user matched a
// record of it to them before, of known, the Books they matched one of the
// same book to, or none. A record that was the row itself decides, wherever
// the user put it. Otherwise only Books of the row's format count, since a
// listen the user matched to the audiobook says nothing of the ebook, and,
// when the row's identifiers found its Books (byIdentifier), only those
// matched to a record sharing one, since another edition's record of the
// same title is of another book.
func remembered(known []knownBook, format string, byIdentifier bool, kinds map[int]fileKind) []int {
	var row, same []int
	for _, k := range known {
		switch {
		case k.row:
			row = append(row, k.id)
		case format != "" && !suits(k.id, format, kinds):
		case byIdentifier && !k.byIdentifier:
		default:
			same = append(same, k.id)
		}
	}
	if len(row) == 0 {
		row = same
	}
	slices.Sort(row)
	return slices.Compact(row)
}

// fileKind is what a Book has Files of, which a row's format narrows
// candidates by.
type fileKind struct {
	audio, ebook bool
}

func (s *Service) fileKinds(ctx context.Context, bookIDs []int) (map[int]fileKind, error) {
	kinds := map[int]fileKind{}
	for batch := range slices.Chunk(bookIDs, 500) {
		var files []struct {
			BookID   int    `bun:"book_id"`
			FileType string `bun:"file_type"`
		}
		err := s.db.NewSelect().
			TableExpr("files AS f").
			ColumnExpr("DISTINCT f.book_id, f.file_type").
			Where("f.book_id IN (?) AND f.file_role = ?", bun.List(batch), models.FileRoleMain).
			Scan(ctx, &files)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		for _, f := range files {
			k := kinds[f.BookID]
			k.audio = k.audio || models.IsAudiobookFileType(f.FileType)
			k.ebook = k.ebook || models.IsEbookFileType(f.FileType)
			kinds[f.BookID] = k
		}
	}
	return kinds, nil
}

// referenceBooks are those of bookIDs the user marked Reference.
func (s *Service) referenceBooks(ctx context.Context, userID int, bookIDs []int) (map[int]bool, error) {
	reference := map[int]bool{}
	for batch := range slices.Chunk(bookIDs, 500) {
		var ids []int
		err := s.db.NewSelect().Model((*models.UserBook)(nil)).Column("ub.book_id").
			Where("ub.user_id = ? AND ub.reference AND ub.book_id IN (?)", userID, bun.List(batch)).
			Scan(ctx, &ids)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		for _, id := range ids {
			reference[id] = true
		}
	}
	return reference, nil
}

// narrow keeps, of several candidates, those whose Files suit format. When
// none does, or one already, they all stay.
func narrow(ids []int, format string, kinds map[int]fileKind) []int {
	if len(ids) < 2 || format == "" {
		return ids
	}
	suited := slices.DeleteFunc(slices.Clone(ids), func(id int) bool { return !suits(id, format, kinds) })
	if len(suited) == 0 {
		return ids
	}
	return suited
}

// sameIDs reports whether a and b hold the same Books.
func sameIDs(a, b []int) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

// suits reports whether Book id has a File of the format a row was read
// in: an audiobook for a listen, an ebook for an ebook or print read.
func suits(id int, format string, kinds map[int]fileKind) bool {
	if format == models.HistoryImportFormatAudio {
		return kinds[id].audio
	}
	return kinds[id].ebook
}

func hasUnderway(data models.HistoryImportRowData) bool {
	return slices.ContainsFunc(data.Passes, func(p models.HistoryImportPass) bool {
		return p.Outcome == models.ReadThroughOutcomeUnderway
	})
}

// rowKey is data's identity as bookmatch compares it. A title with no
// authors, as an Audible listening history without its library file has,
// matches by title alone.
func rowKey(data models.HistoryImportRowData) bookmatch.Key {
	id := identity(data.Title, data.Authors, data.Identifiers)
	id.TitleOnly = data.Listening != nil && data.Listening.TitleOnly
	return bookmatch.Prepare(id)
}

func identity(title string, authors []string, ids []models.ReadThroughIdentifier) bookmatch.Identity {
	out := bookmatch.Identity{Title: title, Authors: authors}
	for _, id := range ids {
		out.Identifiers = append(out.Identifiers, bookmatch.Identifier{Type: id.Type, Value: id.Value})
	}
	return out
}

func ptr[T any](v T) *T { return &v }

// draft is user's draft and its rows in order.
func (s *Service) draft(ctx context.Context, db bun.IDB, userID int) (*models.HistoryImport, []*models.HistoryImportRow, error) {
	imp := &models.HistoryImport{}
	err := db.NewSelect().Model(imp).Where("hi.user_id = ? AND hi.status = ?", userID, models.HistoryImportStatusDraft).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNoDraft
	}
	if err != nil {
		return nil, nil, errors.WithStack(err)
	}
	var rows []*models.HistoryImportRow
	err = db.NewSelect().Model(&rows).Where("hir.history_import_id = ?", imp.ID).OrderExpr("hir.position").Scan(ctx)
	if err != nil {
		return nil, nil, errors.WithStack(err)
	}
	return imp, rows, nil
}

// view is a draft with what's needed to show and decide its rows: the
// Books user can reach among their candidates and targets, and each row's
// plan, nil for one that's skipped or has no target.
type view struct {
	imp        *models.HistoryImport
	rows       []*models.HistoryImportRow
	books      map[int]*reading.ReadThroughSuggestion
	identities []reading.UnlinkedIdentity
	plans      []*reading.ImportPlan
	// outcomes are what applying the rows does at each place they go, and
	// outcomeOf each row's place in it, -1 for a row going nowhere.
	outcomes  []reading.ImportOutcome
	outcomeOf []int
	// at are the rows of the items planned, by the item's place, which
	// the preview names items by.
	at []int
	// cards are the review's cards, each the rows going to one place, and
	// cardOf each row's place in it.
	cards  []card
	cardOf []int
	// toReadPlaces are the rows on the export's To Read by id, with their
	// place on it.
	toReadPlaces map[int]int
	// choices are the choices each row's plan takes, by the row's id: its
	// own, less any set aside because the pass it was made about pairs
	// with another now. stale are the rows with one set aside, which are
	// to be confirmed again.
	choices map[int][]models.HistoryImportRowPassChoice
	stale   map[int]bool
	// shelves are the export's shelves as applying would bring them in.
	shelves []shelf
	// listenings are each Audible row's listening against what the user
	// has, by the row's id.
	listenings map[int]*rowListening
}

func (s *Service) view(ctx context.Context, user *models.User, today string) (*view, error) {
	imp, rows, err := s.draft(ctx, s.db, user.ID)
	if err != nil {
		return nil, err
	}
	v := &view{imp: imp, rows: rows, plans: make([]*reading.ImportPlan, len(rows)), outcomeOf: make([]int, len(rows)), toReadPlaces: toReadPlaces(rows)}
	if v.listenings, err = s.listenings(ctx, user.ID, rows); err != nil {
		return nil, err
	}
	var bookIDs []int
	for _, row := range rows {
		bookIDs = append(bookIDs, row.CandidateBookIDs...)
		if row.TargetBookID != nil {
			bookIDs = append(bookIDs, *row.TargetBookID)
		}
	}
	slices.Sort(bookIDs)
	if v.books, err = s.reading.DescribeBooks(ctx, user, slices.Compact(bookIDs)); err != nil {
		return nil, err
	}
	if v.identities, err = s.reading.UnlinkedIdentities(ctx, user.ID); err != nil {
		return nil, err
	}
	v.choices = make(map[int][]models.HistoryImportRowPassChoice, len(rows))
	v.stale = map[int]bool{}
	for _, row := range rows {
		v.choices[row.ID] = passChoices(row)
	}
	// Planning again with the choices set aside can pair other passes
	// differently, which can set more aside, so it plans until none are.
	// Each round sets one aside at least, so it ends.
	for {
		var items []reading.ImportItem
		var at []int
		for i, row := range rows {
			if item, ok := v.item(row); ok {
				items = append(items, item)
				at = append(at, i)
			}
		}
		preview, err := s.reading.PlanImport(ctx, user.ID, user.GetAccessibleLibraryIDs(), items, today)
		if err != nil {
			return nil, err
		}
		for i := range v.outcomeOf {
			v.plans[i] = nil
			v.outcomeOf[i] = -1
		}
		for k, i := range at {
			v.plans[i] = &preview.Plans[k]
			v.outcomeOf[i] = preview.OutcomeOf[k]
		}
		v.outcomes = preview.Outcomes
		v.at = at
		if !v.setAsideStale() {
			break
		}
	}
	v.buildCards()
	if v.shelves, err = s.shelves(ctx, s.db, user.ID, v); err != nil {
		return nil, err
	}
	return v, nil
}

// item is row as the reading service applies it, or false when it's
// skipped or has nowhere to go: no target, or a Book the user can no
// longer reach.
func (v *view) item(row *models.HistoryImportRow) (reading.ImportItem, bool) {
	l := v.listenings[row.ID]
	if row.Target == nil || l != nil && l.leftOut {
		return reading.ImportItem{}, false
	}
	item := reading.ImportItem{
		Title:       row.Data.Title,
		Authors:     row.Data.Authors,
		Identifiers: row.Data.Identifiers,
		Format:      row.Data.Format,
		Passes:      importPasses(row, l),
		RatingUnits: row.Data.RatingUnits,
		Choices:     v.choicesOf(row),
		ToReadPlace: v.toReadPlaces[row.ID],
	}
	if l != nil {
		item.Listening = importListening(row, l)
		item.Identified = importIdentified(l, len(item.Passes))
		item.FreshEnd = importFreshEnd(l, len(item.Passes))
		item.Borrowed = importBorrowed(l, len(item.Passes))
	}
	if row.Reference != nil {
		item.Reference = *row.Reference
	}
	switch *row.Target {
	case models.HistoryImportTargetBook:
		if row.TargetBookID == nil || v.books[*row.TargetBookID] == nil {
			return item, false
		}
		item.BookID = row.TargetBookID
	case models.HistoryImportTargetUnlinked:
		// An Unlinked Read-through the row was pointed at that has since
		// been linked or deleted leaves the row to be chosen again, rather
		// than falling back to the row's own identity.
		if row.JoinsUnlinked && (row.TargetReadThroughID == nil || v.unlinked(*row.TargetReadThroughID) == nil) {
			return item, false
		}
		item.ReadThroughID = row.TargetReadThroughID
		item.Remember = row.JoinsUnlinked
	default:
		return item, false
	}
	return item, true
}

// choicesOf are the choices row's plan takes.
func (v *view) choicesOf(row *models.HistoryImportRow) []models.HistoryImportRowPassChoice {
	if choices, ok := v.choices[row.ID]; ok {
		return choices
	}
	return passChoices(row)
}

// pairedWith names the pass c pairs a row's with, as a choice's About
// does: an earlier row's, or a Read-through's the user has.
func (v *view) pairedWith(c reading.ImportCombine) string {
	if c.FromItem >= 0 {
		return fmt.Sprintf("row %d", v.rows[v.at[c.FromItem]].ID)
	}
	return fmt.Sprintf("read-through %d", c.ReadThrough.ID)
}

// pairing is the pairing pass of row i's plan has, if any. A pass the user
// kept apart from a Read-through it may be can still combine with another,
// and the choice is about the one asked about.
func (v *view) pairing(i, pass int) (reading.ImportCombine, bool) {
	plan := v.plans[i]
	if plan == nil {
		return reading.ImportCombine{}, false
	}
	for _, list := range [][]reading.ImportCombine{plan.Duplicates, plan.Combines} {
		for _, c := range list {
			if c.Pass == pass {
				return c, true
			}
		}
	}
	return reading.ImportCombine{}, false
}

// setAsideStale sets aside each choice made about a pass other than the
// one it pairs with now, and reports whether it set any aside.
func (v *view) setAsideStale() bool {
	changed := false
	for i, row := range v.rows {
		choices := v.choices[row.ID]
		for p, choice := range choices {
			c, ok := v.pairing(i, p)
			if !ok || choice.About == "" || choice.About == v.pairedWith(c) {
				continue
			}
			choices[p] = models.HistoryImportRowPassChoice{KeepDays: reading.KeepDaysBook, Outcome: choice.Outcome, PartsOutcome: choice.PartsOutcome}
			v.stale[row.ID] = true
			changed = true
		}
	}
	return changed
}

// ready reports whether row i can be confirmed: it has somewhere to go,
// and any Reference choice it needs is made.
func (v *view) ready(i int) bool {
	plan := v.plans[i]
	return plan != nil && (!plan.NeedsReferenceChoice || v.rows[i].Reference != nil) &&
		!v.listenings[v.rows[i].ID].needsOutcome()
}

// decided reports whether row i is skipped, or confirmed and still ready:
// a confirmed row whose Book has since gone, or that now needs a
// Reference choice, is undecided again until the user looks at it.
func (v *view) decided(i int) bool {
	return skipped(v.rows[i]) || v.leftOut(i) || v.confirmed(i)
}

// leftOut reports whether row i is a title too brief to count that stays
// out of the import.
func (v *view) leftOut(i int) bool {
	l := v.listenings[v.rows[i].ID]
	return l != nil && l.leftOut
}

// bookRows are row and the draft's rows going to the same Book, in the
// draft's order: titles going to one Book combine, so a row is worked out
// among them, with the first of them leading ones without part numbers.
func (v *view) bookRows(row *models.HistoryImportRow) []*models.HistoryImportRow {
	book := rowBook(row)
	var rows []*models.HistoryImportRow
	for _, other := range v.rows {
		if other.ID == row.ID || (book != nil && rowBook(other) != nil && *rowBook(other) == *book) {
			rows = append(rows, other)
		}
	}
	return rows
}

func (v *view) confirmed(i int) bool {
	return v.rows[i].Confirmed && v.ready(i) && !v.stale[v.rows[i].ID]
}

func skipped(row *models.HistoryImportRow) bool {
	return row.Target != nil && *row.Target == models.HistoryImportTargetSkip
}

// Draft is user's draft as the review page shows it, its plans worked out
// against what the user has now.
func (s *Service) Draft(ctx context.Context, user *models.User, today string) (HistoryImportResponse, error) {
	v, err := s.view(ctx, user, today)
	if err != nil {
		return HistoryImportResponse{}, err
	}
	return v.response(), nil
}

func (v *view) response() HistoryImportResponse {
	resp := HistoryImportResponse{HistoryImport: *v.imp, Rows: make([]HistoryImportRowResponse, len(v.rows)), Shelves: []HistoryImportShelf{}}
	for _, sh := range v.shelves {
		out := HistoryImportShelf{Name: sh.name, Included: sh.included, Rows: sh.rows, Books: len(sh.adds)}
		if sh.list != nil {
			out.List = &HistoryImportShelfList{ID: sh.list.ID, Name: sh.list.Name}
		}
		resp.Shelves = append(resp.Shelves, out)
	}
	for i, row := range v.rows {
		if !v.decided(i) {
			resp.Undecided++
		}
		r := HistoryImportRowResponse{
			ID:          row.ID,
			Position:    row.Position,
			Data:        row.Data,
			Group:       row.Group,
			Candidates:  []*reading.ReadThroughSuggestion{},
			Target:      row.Target,
			Confirmed:   v.confirmed(i),
			Ready:       v.ready(i),
			PassChoices: v.choicesOf(row),
			Reference:   row.Reference,
		}
		// A draft read before shelves were imported holds none for a row.
		if r.Data.Shelves == nil {
			r.Data.Shelves = []string{}
		}
		if place, ok := v.toReadPlaces[row.ID]; ok {
			r.ToReadPlace = &place
		}
		for _, id := range row.CandidateBookIDs {
			if book := v.books[id]; book != nil {
				r.Candidates = append(r.Candidates, book)
			}
		}
		// A skipped row keeps the Book it went to, which its card is of.
		if row.Target != nil && *row.Target != models.HistoryImportTargetUnlinked && row.TargetBookID != nil {
			r.Book = v.books[*row.TargetBookID]
		}
		if row.TargetReadThroughID != nil {
			r.Unlinked = v.unlinked(*row.TargetReadThroughID)
		}
		if plan := v.plans[i]; plan != nil {
			r.Plan = v.planResponse(plan)
		}
		r.Listening = listeningResponse(v.listenings[row.ID])
		r.LeftOut = v.leftOut(i)
		resp.Rows[i] = r
	}
	resp.Cards = make([]HistoryImportCard, len(v.cards))
	for k, c := range v.cards {
		resp.Cards[k] = v.cardResponse(c)
	}
	return resp
}

// unlinked describes the identity of the user's Unlinked Read-through id,
// nil when it's no longer unlinked.
func (v *view) unlinked(id int) *HistoryImportUnlinked {
	for _, identity := range v.identities {
		if slices.Contains(identity.ReadThroughIDs, id) {
			return unlinkedResponse(identity)
		}
	}
	return nil
}

func unlinkedResponse(identity reading.UnlinkedIdentity) *HistoryImportUnlinked {
	return &HistoryImportUnlinked{
		ReadThroughID: identity.ReadThroughIDs[0],
		Title:         identity.Title,
		Authors:       identity.Authors,
		Count:         len(identity.ReadThroughIDs),
	}
}

func (v *view) planResponse(plan *reading.ImportPlan) *HistoryImportRowPlan {
	out := &HistoryImportRowPlan{
		Creates:              []models.HistoryImportPass{},
		Combines:             []HistoryImportCombine{},
		Duplicates:           []HistoryImportCombine{},
		Links:                len(plan.Links),
		Joins:                len(plan.Joins),
		RatingApplies:        plan.RatingApplies,
		LinksRating:          plan.LinksRating,
		Status:               plan.Status,
		StatusAfter:          plan.StatusAfter,
		NeedsReferenceChoice: plan.NeedsReferenceChoice,
		ToRead:               plan.ToRead,
	}
	if plan.ToReadPosition > 0 {
		out.ToReadPosition = &plan.ToReadPosition
	}
	if e := plan.Ended; e != nil {
		out.Ended = &HistoryImportEnded{Pass: passOf(e.Pass), RowID: v.itemRowID(e.FromItem)}
	}
	for _, p := range plan.Creates {
		out.Creates = append(out.Creates, passOf(p))
	}
	for _, c := range plan.Combines {
		out.Combines = append(out.Combines, v.combineResponse(c))
	}
	for _, c := range plan.Duplicates {
		out.Duplicates = append(out.Duplicates, v.combineResponse(c))
	}
	return out
}

func passOf(p reading.Pass) models.HistoryImportPass {
	return models.HistoryImportPass{Outcome: p.Outcome, BeginDay: p.BeginDay, EndDay: p.EndDay}
}

func (v *view) combineResponse(c reading.ImportCombine) HistoryImportCombine {
	return HistoryImportCombine{
		Existing:      passOf(c.Existing),
		ExistingRowID: v.itemRowID(c.FromItem),
		Imported:      passOf(c.Imported),
		Pass:          c.Pass,
		Conflict:      c.Conflict,
		Undated:       c.Undated,
		ShishoDays:    c.ShishoDays,
		ImportedDays:  c.ImportedDays,
	}
}

// RowSessions lists the stretches of listening of a row of the user's
// draft, in the order they ran: none for a row that isn't Audible's. It
// reads that row and the others going to its Book alone, as an Audible
// draft's stretches run to many.
func (s *Service) RowSessions(ctx context.Context, userID, rowID int) ([]HistoryImportRowSession, error) {
	imp := &models.HistoryImport{}
	err := s.db.NewSelect().Model(imp).Column("hi.id").
		Where("hi.user_id = ? AND hi.status = ?", userID, models.HistoryImportStatusDraft).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoDraft
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	row := &models.HistoryImportRow{}
	err = s.db.NewSelect().Model(row).Where("hir.id = ? AND hir.history_import_id = ?", rowID, imp.ID).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRowNotFound
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	stretches := row.Stretches
	// Listening after a finish made a pass of its own is on that pass, and
	// listening after one still going is on it, which for titles combined
	// takes the others going to the Book.
	if row.Data.Listening != nil {
		rows := []*models.HistoryImportRow{row}
		if book := rowBook(row); book != nil {
			rows = nil
			err := s.db.NewSelect().Model(&rows).
				Where("hir.history_import_id = ? AND hir.target = ? AND hir.target_book_id = ?", imp.ID, models.HistoryImportTargetBook, *book).
				OrderExpr("hir.position").
				Scan(ctx)
			if err != nil {
				return nil, errors.WithStack(err)
			}
		}
		listenings, err := s.listenings(ctx, userID, rows)
		if err != nil {
			return nil, err
		}
		stretches = listenings[row.ID].stretches
	}
	out := make([]HistoryImportRowSession, 0, len(stretches))
	var lengthMS float64
	if row.Data.Listening != nil {
		lengthMS = float64(row.Data.Listening.LengthSeconds) * 1000
	}
	share := func(ms int64) float64 {
		if lengthMS <= 0 {
			return 0
		}
		return min(1, max(0, float64(ms)/lengthMS))
	}
	for _, st := range stretches {
		out = append(out, HistoryImportRowSession{
			Day: st.Day,
			// Rounded as applying rounds each session's time.
			Seconds:         int(math.Round(float64(st.DurationMS) / 1000)),
			StartPercentage: share(st.StartMS),
			EndPercentage:   share(st.EndMS),
			Pass:            st.Pass,
		})
	}
	return out, nil
}

// UpdateRow changes the decisions of row rowID of user's draft. Choosing
// a target, or a Reference choice, confirms the row when it then needs no
// other choice; confirming one that does is refused with ErrRowNotReady.
func (s *Service) UpdateRow(ctx context.Context, user *models.User, rowID int, payload UpdateHistoryImportRowPayload) error {
	v, err := s.view(ctx, user, payload.Today)
	if err != nil {
		return err
	}
	k := slices.IndexFunc(v.rows, func(r *models.HistoryImportRow) bool { return r.ID == rowID })
	if k < 0 {
		return ErrRowNotFound
	}
	row := v.rows[k]
	read := *row
	// The row keeps the choices its plan takes: one set aside, as its pass
	// pairs with another since, goes with this write.
	row.PassChoices = slices.Clone(v.choicesOf(row))
	confirm := row.Confirmed && !v.stale[row.ID]
	if payload.Target != nil {
		before := *row
		row.Target = payload.Target
		row.TargetBookID, row.TargetReadThroughID, row.Reference = nil, nil, nil
		switch *payload.Target {
		case models.HistoryImportTargetBook:
			if payload.BookID == nil {
				return ErrBookRequired
			}
			if err := s.requireBook(ctx, user, *payload.BookID); err != nil {
				return err
			}
			row.TargetBookID = payload.BookID
		case models.HistoryImportTargetSkip:
			// A row skipped from a Book stays on its card, and undoing the
			// skip puts it back there.
			if before.Target != nil && *before.Target == models.HistoryImportTargetBook {
				row.TargetBookID = before.TargetBookID
			}
		case models.HistoryImportTargetUnlinked:
			if payload.ReadThroughID != nil {
				if err := s.requireUnlinked(ctx, user.ID, *payload.ReadThroughID); err != nil {
					return err
				}
				row.TargetReadThroughID = payload.ReadThroughID
			}
		}
		row.JoinsUnlinked = row.TargetReadThroughID != nil
		// A Reference choice is about the Book, so the same one keeps it.
		if sameTarget(&before, row) {
			row.Reference = before.Reference
		}
		confirm = *payload.Target != models.HistoryImportTargetSkip
		// The choices a plan asked for were about the passes it paired on
		// the old target, so a new one starts from the defaults, as does
		// whether its titles combine.
		if !sameTarget(&before, row) {
			row.PassChoices = resetChoices(row)
			row.CombineParts = nil
		}
	}
	l := v.listenings[row.ID]
	if (payload.ExtraPass != nil || payload.LeftOut != nil || payload.Outcome != nil) && l == nil {
		return ErrRowNotAudible
	}
	if payload.ExtraPass != nil {
		row.ExtraPass = payload.ExtraPass
	}
	if payload.LeftOut != nil {
		if !row.Data.Listening.LeftOut {
			return ErrNotBrief
		}
		row.LeftOut = payload.LeftOut
		// A title brought in is reviewed like any other.
		confirm = false
		row.CombineParts = nil
	}
	// Where the row goes and what the user chose about its listening change
	// its passes, so the rest of the request is about them as they are now.
	if l != nil && (payload.Target != nil || payload.ExtraPass != nil || payload.LeftOut != nil) {
		listenings, err := s.listenings(ctx, user.ID, v.bookRows(row))
		if err != nil {
			return err
		}
		l = listenings[row.ID]
	}
	if payload.KeepDays != nil || payload.Duplicate != nil {
		choices := choicesFor(row, l)
		if payload.Pass != nil && *payload.Pass >= len(choices) {
			return ErrPassNotFound
		}
		for i := range choices {
			if payload.Pass != nil && i != *payload.Pass {
				continue
			}
			if payload.KeepDays != nil {
				choices[i].KeepDays = *payload.KeepDays
			}
			if payload.Duplicate != nil {
				choices[i].Duplicate = *payload.Duplicate
			}
			// The choice is about the pass the user saw this one pair with,
			// on the target the row had.
			choices[i].About = ""
			if c, ok := v.pairing(k, i); ok && sameTarget(&read, row) {
				choices[i].About = v.pairedWith(c)
			}
		}
		row.PassChoices = choices
	}
	if payload.Reference != nil {
		row.Reference = payload.Reference
		if *payload.Reference == "" {
			row.Reference = nil
		}
		confirm = row.Reference != nil || confirm
	}
	answeredParts := false
	if payload.Outcome != nil {
		n := l.choicePasses()
		pass := n - 1
		if payload.Pass != nil {
			pass = *payload.Pass
		}
		if pass < 0 || pass >= n {
			return ErrPassNotFound
		}
		// A Book has one Read-through underway at most, and only a finish
		// ends a pass, so only the last can still be going.
		if *payload.Outcome == models.ReadThroughOutcomeUnderway && pass != n-1 {
			return ErrPassNotLast
		}
		if *payload.Outcome == models.ReadThroughOutcomeUnderway && slices.Contains(l.choiceOutcomes()[:pass], models.ReadThroughOutcomeUnderway) {
			return ErrUnderwayInShisho
		}
		// Reading History changes how a Read-through the user has ended.
		if l.passFromShisho(pass) {
			return ErrPassInShisho
		}
		choices := choicesFor(row, l)
		if l.leads() {
			choices[pass].PartsOutcome = *payload.Outcome
		} else {
			choices[pass].Outcome = *payload.Outcome
		}
		row.PassChoices = choices
		// Answering a question confirms the row when it then needs nothing
		// else, and the lead's answer the titles combined with it. Changing
		// a finish Shisho worked out answers none, so it leaves that to the
		// user.
		if l.asksAt(pass) {
			confirm = true
			answeredParts = l.leads()
		}
	}
	if payload.Confirmed != nil {
		confirm = *payload.Confirmed
	}
	if row.Target != nil && *row.Target == models.HistoryImportTargetSkip {
		confirm = false
	}
	if confirm {
		plan, err := s.planRow(ctx, user, row, payload.Today)
		if err != nil {
			return err
		}
		listenings, err := s.listenings(ctx, user.ID, v.bookRows(row))
		if err != nil {
			return err
		}
		if plan == nil || (plan.NeedsReferenceChoice && row.Reference == nil) || listenings[row.ID].needsOutcome() {
			if payload.Confirmed != nil && *payload.Confirmed {
				return ErrRowNotReady
			}
			confirm = false
		}
	}
	row.Confirmed = confirm
	// A title joining or leaving the titles going to a Book changes what
	// they are, which whether they combine and how combined ones ended were
	// about.
	var regrouped []int
	before, after := partOf(&read, v.listenings[row.ID]), partOf(row, l)
	if !sameID(before, after) {
		if before != nil {
			regrouped = append(regrouped, *before)
		}
		if after != nil {
			regrouped = append(regrouped, *after)
		}
		row.PassChoices = withoutPartsOutcomes(row.PassChoices)
	}
	var parts []int
	if answeredParts && row.Confirmed {
		for _, other := range v.bookRows(row) {
			i := slices.Index(v.rows, other)
			if other.ID != row.ID && !other.Confirmed && v.listenings[other.ID] != nil && !v.leftOut(i) && v.ready(i) {
				parts = append(parts, other.ID)
			}
		}
	}
	if len(regrouped) == 0 && len(parts) == 0 {
		return writeRow(ctx, s.db, row, &read)
	}
	return s.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		if err := writeRow(ctx, tx, row, &read); err != nil {
			return err
		}
		if len(parts) > 0 {
			// Only titles still going to the Book: one moved meanwhile, in
			// another tab, wasn't what the answer was about.
			_, err := tx.NewUpdate().Model((*models.HistoryImportRow)(nil)).
				Set("confirmed = TRUE").
				Where("id IN (?)", bun.List(parts)).
				Where("confirmed = FALSE").
				Where("target = ?", models.HistoryImportTargetBook).
				Where("target_book_id = ?", *rowBook(row)).
				Exec(ctx)
			if err != nil {
				return errors.WithStack(err)
			}
		}
		return regroup(ctx, tx, v.imp.ID, regrouped, row.ID)
	})
}

// writeRow writes row, as long as it's still as read, which UpdateRow
// worked it out from.
func writeRow(ctx context.Context, db bun.IDB, row, read *models.HistoryImportRow) error {
	// Planning the row takes several statements, between which another
	// request can change it, such as a Skip all from another tab. The write
	// holds only while the row is as it was read, so it can't undo that.
	readChoices, err := choicesJSON(read.PassChoices)
	if err != nil {
		return err
	}
	res, err := db.NewUpdate().Model(row).
		Column("target", "target_book_id", "target_read_through_id", "joins_unlinked", "confirmed", "pass_choices", "reference", "extra_pass", "left_out", "combine_parts").
		WherePK().
		Where("target IS ?", read.Target).
		Where("target_book_id IS ?", read.TargetBookID).
		Where("target_read_through_id IS ?", read.TargetReadThroughID).
		Where("joins_unlinked = ?", read.JoinsUnlinked).
		Where("confirmed = ?", read.Confirmed).
		// As JSON, so the text a migration wrote compares by its value.
		Where("json(pass_choices) = json(?)", readChoices).
		Where("reference IS ?", read.Reference).
		Where("extra_pass IS ?", read.ExtraPass).
		Where("left_out IS ?", read.LeftOut).
		// An outcome for combined parts is about the titles as they were
		// grouped when the user answered.
		Where("combine_parts IS ?", read.CombineParts).
		Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return errors.WithStack(err)
	} else if n == 0 {
		return ErrRowChanged
	}
	return nil
}

// partOf is the Book whose titles row's title is one of, as it combines
// with them (l is its listening): nil for a row with no listening, left
// out, or going to no Book.
func partOf(row *models.HistoryImportRow, l *rowListening) *int {
	if l == nil || l.leftOut {
		return nil
	}
	return rowBook(row)
}

// withoutPartsOutcomes are choices with no answer about how combined
// titles ended.
func withoutPartsOutcomes(choices []models.HistoryImportRowPassChoice) []models.HistoryImportRowPassChoice {
	choices = slices.Clone(choices)
	for i := range choices {
		choices[i].PartsOutcome = ""
	}
	return choices
}

// regroup puts the titles of import importID going to books back to
// whether they combine by default, with no answer about how combined ones
// ended: a title joined or left them, and both were about the titles as
// they were. Their cards are no longer what the user confirmed, so their
// rows are to be confirmed again, all but moved, the row the request
// changed, which decides its own (0 for none, as for a bulk change).
func regroup(ctx context.Context, tx bun.Tx, importID int, books []int, moved int) error {
	if len(books) == 0 {
		return nil
	}
	_, err := tx.NewUpdate().Model((*models.HistoryImportRow)(nil)).
		Set("confirmed = FALSE").
		Where("history_import_id = ?", importID).
		Where("target = ?", models.HistoryImportTargetBook).
		Where("target_book_id IN (?)", bun.List(books)).
		Where("id != ?", moved).
		Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	var rows []*models.HistoryImportRow
	err = tx.NewSelect().Model(&rows).
		Where("history_import_id = ?", importID).
		Where("target = ?", models.HistoryImportTargetBook).
		Where("target_book_id IN (?)", bun.List(books)).
		Scan(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	for _, row := range rows {
		choices := withoutPartsOutcomes(row.PassChoices)
		if row.CombineParts == nil && slices.Equal(choices, row.PassChoices) {
			continue
		}
		row.PassChoices, row.CombineParts = choices, nil
		if _, err := tx.NewUpdate().Model(row).Column("pass_choices", "combine_parts").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	return nil
}

// resetChoices are the default choices for row's passes, keeping how the
// user said a pass went, which is about the listening wherever the row
// goes. How combined parts went is about the titles going to the Book, so
// it goes.
func resetChoices(row *models.HistoryImportRow) []models.HistoryImportRowPassChoice {
	choices := passChoices(row)
	for i, c := range choices {
		choices[i] = models.HistoryImportRowPassChoice{KeepDays: reading.KeepDaysBook, Outcome: c.Outcome}
	}
	return choices
}

// defaultChoices are the choices for each pass of data before the user
// makes any: Shisho's days, and Shisho's call on a possible duplicate,
// which is separate unless one of the two has no days.
func defaultChoices(data models.HistoryImportRowData) []models.HistoryImportRowPassChoice {
	choices := make([]models.HistoryImportRowPassChoice, len(data.Passes))
	for i := range choices {
		choices[i] = models.HistoryImportRowPassChoice{KeepDays: reading.KeepDaysBook}
	}
	return choices
}

// passChoices are row's choices for each of its passes, the defaults for
// any it has none for. An Audible row can have choices past its export's
// passes: for listening after a finish made a pass of its own, or for the
// combined passes of the parts it leads.
func passChoices(row *models.HistoryImportRow) []models.HistoryImportRowPassChoice {
	return choicesOf(row, 0)
}

// choicesFor are row's choices, with one for each pass its listening l
// has, nil for a row with none.
func choicesFor(row *models.HistoryImportRow, l *rowListening) []models.HistoryImportRowPassChoice {
	if l == nil {
		return passChoices(row)
	}
	return choicesOf(row, l.choicePasses())
}

// choicesOf are row's choices for at least n passes.
func choicesOf(row *models.HistoryImportRow, n int) []models.HistoryImportRowPassChoice {
	choices := defaultChoices(row.Data)
	for len(choices) < max(n, len(row.PassChoices)) {
		choices = append(choices, models.HistoryImportRowPassChoice{KeepDays: reading.KeepDaysBook})
	}
	for i := range len(row.PassChoices) {
		if c := row.PassChoices[i]; c.KeepDays != "" {
			choices[i].KeepDays = c.KeepDays
		}
		// A draft from before Shisho made the call kept "separate" as the
		// default, about no pass in particular.
		if c := row.PassChoices[i]; c.Duplicate != "" && (c.Duplicate != models.HistoryImportDuplicateSeparate || c.About != "") {
			choices[i].Duplicate = c.Duplicate
		}
		choices[i].About = row.PassChoices[i].About
		choices[i].Outcome = row.PassChoices[i].Outcome
		choices[i].PartsOutcome = row.PassChoices[i].PartsOutcome
	}
	return choices
}

// choicesJSON is choices as the pass_choices column holds them, for
// comparing with it.
func choicesJSON(choices []models.HistoryImportRowPassChoice) (string, error) {
	if choices == nil {
		choices = []models.HistoryImportRowPassChoice{}
	}
	raw, err := json.Marshal(choices)
	return string(raw), errors.WithStack(err)
}

// sameTarget reports whether a and b go to the same place.
func sameTarget(a, b *models.HistoryImportRow) bool {
	return (a.Target == nil) == (b.Target == nil) &&
		(a.Target == nil || *a.Target == *b.Target) &&
		sameID(a.TargetBookID, b.TargetBookID) &&
		sameID(a.TargetReadThroughID, b.TargetReadThroughID)
}

// sameID reports whether x and y are the same id, or both none.
func sameID(x, y *int) bool {
	return (x == nil) == (y == nil) && (x == nil || *x == *y)
}

// planRow is what applying row would do now, nil when it has nowhere to
// go.
func (s *Service) planRow(ctx context.Context, user *models.User, row *models.HistoryImportRow, today string) (*reading.ImportPlan, error) {
	v := &view{books: map[int]*reading.ReadThroughSuggestion{}, toReadPlaces: toReadPlaces([]*models.HistoryImportRow{row})}
	listenings, err := s.listenings(ctx, user.ID, []*models.HistoryImportRow{row})
	if err != nil {
		return nil, err
	}
	v.listenings = listenings
	if row.TargetBookID != nil {
		books, err := s.reading.DescribeBooks(ctx, user, []int{*row.TargetBookID})
		if err != nil {
			return nil, err
		}
		v.books = books
	}
	if row.TargetReadThroughID != nil {
		identities, err := s.reading.UnlinkedIdentities(ctx, user.ID)
		if err != nil {
			return nil, err
		}
		v.identities = identities
	}
	item, ok := v.item(row)
	if !ok {
		return nil, nil
	}
	preview, err := s.reading.PlanImport(ctx, user.ID, user.GetAccessibleLibraryIDs(), []reading.ImportItem{item}, today)
	if err != nil {
		return nil, err
	}
	return &preview.Plans[0], nil
}

// requireBook refuses bookID unless user can reach it.
func (s *Service) requireBook(ctx context.Context, user *models.User, bookID int) error {
	libraryID, err := s.reading.BookLibraryID(ctx, bookID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrBookNotFound
	}
	if err != nil {
		return err
	}
	if !user.HasLibraryAccess(libraryID) {
		return ErrBookNoAccess
	}
	return nil
}

// requireUnlinked refuses id unless it's one of userID's Unlinked
// Read-throughs.
func (s *Service) requireUnlinked(ctx context.Context, userID, id int) error {
	exists, err := s.db.NewSelect().Model((*models.ReadThrough)(nil)).
		Where("rt.id = ? AND rt.user_id = ? AND rt.book_id IS NULL", id, userID).
		Exists(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	if !exists {
		return ErrNotUnlinked
	}
	return nil
}

// UpdateRows changes the decisions of the rows of user's draft on the
// cards in a group, or on one card, or of every row when payload names
// neither: confirm confirms each that's ready, unconfirm undoes each
// confirm, skip skips each, and unskip puts each skipped one back where it
// matched. A change to a card is refused with ErrCardChanged when the card
// has other rows than the user saw. Each write holds only while the row
// still goes where the plan it was decided on said, so a row changed
// meanwhile keeps that change.
func (s *Service) UpdateRows(ctx context.Context, user *models.User, payload UpdateHistoryImportRowsPayload) error {
	v, err := s.view(ctx, user, payload.Today)
	if err != nil {
		return err
	}
	if v.imp.ID != payload.ID {
		return ErrDraftChanged
	}
	if payload.Card != nil && !v.cardIs(*payload.Card, payload.RowIDs, payload.CardBookID) {
		return ErrCardChanged
	}
	if payload.CombineParts != nil && payload.Card == nil {
		return ErrPartsNoCard
	}
	if payload.CombineParts != nil && v.cardParts(*payload.Card) == nil {
		return ErrNoParts
	}
	return s.writeRows(ctx, v, payload)
}

// cardIs reports whether card id has just the rows rowIDs and goes to
// Book bookID, nil for none.
func (v *view) cardIs(id int, rowIDs []int, bookID *int) bool {
	for _, c := range v.cards {
		if v.rows[c.rows[0]].ID != id {
			continue
		}
		have := make([]int, len(c.rows))
		for k, i := range c.rows {
			have[k] = v.rows[i].ID
		}
		want := slices.Clone(rowIDs)
		slices.Sort(have)
		slices.Sort(want)
		book := v.cardBook(c)
		return slices.Equal(have, want) && (book == nil) == (bookID == nil) && (book == nil || *book == *bookID)
	}
	return false
}

// writeRows writes what payload changes of the rows of v, read before.
func (s *Service) writeRows(ctx context.Context, v *view, payload UpdateHistoryImportRowsPayload) error {
	return s.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		// The Books an unskipped row can go back to, checked in tx: one
		// deleted since v was read would fail the write.
		reachable := map[int]bool{}
		if payload.Unskip {
			var ids []int
			for id, book := range v.books {
				if book != nil {
					ids = append(ids, id)
				}
			}
			if len(ids) > 0 {
				var present []int
				err := tx.NewSelect().Model((*models.Book)(nil)).Column("id").Where("id IN (?)", bun.List(ids)).Scan(ctx, &present)
				if err != nil {
					return errors.WithStack(err)
				}
				for _, id := range present {
					reachable[id] = true
				}
			}
		}
		// The Books a title is skipped from or goes back to, whose titles
		// regroup.
		var regrouped []int
		for i, row := range v.rows {
			// A title left out is on no card, and no bulk change takes it in.
			if v.cardOf[i] < 0 {
				continue
			}
			c := v.cards[v.cardOf[i]]
			if payload.Group != nil && c.section != *payload.Group {
				continue
			}
			if payload.Card != nil && v.rows[c.rows[0]].ID != *payload.Card {
				continue
			}
			// Each change is guarded on what it was decided from, so a row
			// changed meanwhile keeps that change.
			guard := func(q *bun.UpdateQuery) *bun.UpdateQuery {
				q = q.Where("id = ?", row.ID).Where("target IS ?", row.Target)
				// Deleting the Book a skipped row kept clears it, which
				// leaves the row as the user decided it.
				if skipped(row) {
					q = q.Where("(target_book_id IS ? OR target_book_id IS NULL)", row.TargetBookID)
				} else {
					q = q.Where("target_book_id IS ?", row.TargetBookID)
				}
				return q.Where("target_read_through_id IS ?", row.TargetReadThroughID).
					Where("reference IS ?", row.Reference)
			}
			if payload.CombineParts != nil {
				q := tx.NewUpdate().Model((*models.HistoryImportRow)(nil)).Set("combine_parts = ?", *payload.CombineParts)
				if _, err := guard(q).Exec(ctx); err != nil {
					return errors.WithStack(err)
				}
				continue
			}
			if payload.Unskip {
				if !skipped(row) {
					continue
				}
				// Only the candidates the user can still reach: one deleted
				// since leaves the row to be chosen again.
				ids := slices.DeleteFunc(slices.Clone(row.CandidateBookIDs), func(id int) bool { return !reachable[id] })
				target, bookID := matchedTarget(ids)
				if len(ids) == 0 && len(row.CandidateBookIDs) > 0 {
					target = nil
				}
				// One skipped from a Book goes back to it.
				if row.TargetBookID != nil && reachable[*row.TargetBookID] {
					target, bookID = ptr(models.HistoryImportTargetBook), row.TargetBookID
				}
				// The choices a plan asked for were about the target the row
				// had before, so the one it goes back to starts from the
				// defaults, as UpdateRow does.
				defaults, err := choicesJSON(resetChoices(row))
				if err != nil {
					return err
				}
				if target != nil && *target == models.HistoryImportTargetBook && v.listenings[row.ID] != nil {
					regrouped = append(regrouped, *bookID)
				}
				q := tx.NewUpdate().Model((*models.HistoryImportRow)(nil)).
					Set("target = ?", target).
					Set("target_book_id = ?", bookID).
					Set("pass_choices = ?", defaults).
					Set("reference = NULL, confirmed = FALSE, combine_parts = NULL")
				if _, err := guard(q).Exec(ctx); err != nil {
					return errors.WithStack(err)
				}
				continue
			}
			if payload.Skip {
				if skipped(row) {
					continue
				}
				defaults, err := choicesJSON(resetChoices(row))
				if err != nil {
					return err
				}
				if book := partOf(row, v.listenings[row.ID]); book != nil {
					regrouped = append(regrouped, *book)
				}
				// A row skipped from a Book stays on its card.
				var keep *int
				if row.Target != nil && *row.Target == models.HistoryImportTargetBook {
					keep = row.TargetBookID
				}
				q := tx.NewUpdate().Model((*models.HistoryImportRow)(nil)).
					Set("target = ?", models.HistoryImportTargetSkip).
					Set("target_book_id = ?", keep).
					Set("target_read_through_id = NULL, joins_unlinked = FALSE").
					Set("pass_choices = ?", defaults).
					Set("reference = NULL, confirmed = FALSE, combine_parts = NULL")
				if _, err := guard(q).Exec(ctx); err != nil {
					return errors.WithStack(err)
				}
				continue
			}
			if payload.Unconfirm && row.Confirmed {
				q := tx.NewUpdate().Model((*models.HistoryImportRow)(nil)).Set("confirmed = FALSE")
				if _, err := guard(q).Exec(ctx); err != nil {
					return errors.WithStack(err)
				}
			}
			// Confirming the rows staying unlinked keeps them unlinked, so it
			// leaves one in that group the user pointed at a Book.
			keeps := payload.Group == nil || *payload.Group != models.HistoryImportGroupUnlinked ||
				row.Target != nil && *row.Target == models.HistoryImportTargetUnlinked
			// Confirming a row with a choice set aside keeps the choices its
			// plan takes, which the user confirms.
			stale := v.stale[row.ID]
			if payload.Confirm && keeps && (!row.Confirmed || stale) && v.ready(i) {
				q := tx.NewUpdate().Model((*models.HistoryImportRow)(nil)).Set("confirmed = TRUE")
				if stale {
					read, err := choicesJSON(row.PassChoices)
					if err != nil {
						return err
					}
					choices, err := choicesJSON(v.choicesOf(row))
					if err != nil {
						return err
					}
					q = q.Set("pass_choices = ?", choices).Where("json(pass_choices) = json(?)", read)
				}
				if _, err := guard(q).Exec(ctx); err != nil {
					return errors.WithStack(err)
				}
			}
		}
		return regroup(ctx, tx, v.imp.ID, regrouped, 0)
	})
}

// matchedTarget is where a row whose export matched the Books ids goes
// until the user says otherwise: unlinked with none, the Book with one, and
// nowhere yet with several.
func matchedTarget(ids []int) (*string, *int) {
	switch len(ids) {
	case 0:
		return ptr(models.HistoryImportTargetUnlinked), nil
	case 1:
		return ptr(models.HistoryImportTargetBook), &ids[0]
	}
	return nil, nil
}

// Apply applies user's draft, once every row is confirmed or skipped, in
// one transaction, and keeps it as an applied History Import with counts
// of what it did. Its rows go.
func (s *Service) Apply(ctx context.Context, user *models.User, payload ApplyHistoryImportPayload) (*models.HistoryImport, error) {
	today := payload.Today
	v, err := s.view(ctx, user, today)
	if err != nil {
		return nil, err
	}
	if v.imp.ID != payload.ID {
		return nil, ErrDraftChanged
	}
	var items []reading.ImportItem
	skippedRows := 0
	for i, row := range v.rows {
		if skipped(row) {
			skippedRows++
			continue
		}
		if v.leftOut(i) {
			continue
		}
		if !v.confirmed(i) {
			return nil, ErrUndecidedRows
		}
		item, _ := v.item(row)
		items = append(items, item)
	}
	imp := v.imp
	_, err = s.reading.ApplyImport(ctx, user.ID, items, today, func(ctx context.Context, tx bun.Tx, counts reading.ImportCounts) error {
		// The rows were read before the transaction began. One changed
		// since, such as skipped from another tab, rolls everything back.
		if err := s.requireUnchanged(ctx, tx, imp.ID, v.rows); err != nil {
			return err
		}
		listsCreated, entriesAdded, err := s.applyShelves(ctx, tx, user.ID, v)
		if err != nil {
			return err
		}
		now := time.Now()
		imp.Status = models.HistoryImportStatusApplied
		imp.AppliedAt = &now
		imp.UpdatedAt = now
		imp.ReadThroughsCreated = counts.Created
		imp.UnlinkedCreated = counts.UnlinkedCreated
		imp.ReadThroughsUpdated = counts.Updated
		imp.ReadThroughsLinked = counts.Linked
		imp.RatingsSet = counts.Ratings
		imp.RowsSkipped = skippedRows
		imp.ToReadAdded = counts.ToReadAdded
		imp.ListsCreated = listsCreated
		imp.ListEntriesAdded = entriesAdded
		imp.SessionsCreated = counts.Sessions
		// An applied import keeps only what it did.
		imp.ExcludedShelves = []string{}
		// Only a draft is applied, so an Apply that raced a Discard or
		// another Apply rolls back everything it did.
		res, err := tx.NewUpdate().Model(imp).
			Column("status", "applied_at", "updated_at", "read_throughs_created", "unlinked_created",
				"read_throughs_updated", "read_throughs_linked", "ratings_set", "rows_skipped",
				"to_read_added", "lists_created", "list_entries_added", "sessions_created", "excluded_shelves").
			WherePK().
			Where("status = ?", models.HistoryImportStatusDraft).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		if n, err := res.RowsAffected(); err != nil {
			return errors.WithStack(err)
		} else if n == 0 {
			return ErrNoDraft
		}
		_, err = tx.NewDelete().Model((*models.HistoryImportRow)(nil)).Where("history_import_id = ?", imp.ID).Exec(ctx)
		return errors.WithStack(err)
	})
	if errors.Is(err, reading.ErrImportNeedsReferenceChoice) {
		return nil, ErrRowNotReady
	}
	if errors.Is(err, reading.ErrImportTargetGone) {
		return nil, ErrRowsChanged
	}
	if err != nil {
		return nil, err
	}
	return imp, nil
}

// requireUnchanged refuses with ErrRowsChanged unless the draft's rows,
// read in tx, hold the decisions of planned.
func (s *Service) requireUnchanged(ctx context.Context, tx bun.Tx, importID int, planned []*models.HistoryImportRow) error {
	var rows []*models.HistoryImportRow
	err := tx.NewSelect().Model(&rows).Where("hir.history_import_id = ?", importID).OrderExpr("hir.position").Scan(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	if len(rows) != len(planned) {
		return ErrRowsChanged
	}
	for i, row := range rows {
		p := planned[i]
		if row.ID != p.ID || !sameTarget(row, p) || row.JoinsUnlinked != p.JoinsUnlinked ||
			row.Confirmed != p.Confirmed || !slices.Equal(passChoices(row), passChoices(p)) ||
			(row.Reference == nil) != (p.Reference == nil) || (row.Reference != nil && *row.Reference != *p.Reference) ||
			!sameChoice(row.ExtraPass, p.ExtraPass) || !sameChoice(row.LeftOut, p.LeftOut) || !sameChoice(row.CombineParts, p.CombineParts) {
			return ErrRowsChanged
		}
	}
	return nil
}

// sameChoice reports whether a and b are the same choice, nil for none.
func sameChoice(a, b *bool) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

// Discard deletes user's draft.
func (s *Service) Discard(ctx context.Context, userID int) error {
	res, err := s.db.NewDelete().Model((*models.HistoryImport)(nil)).
		Where("user_id = ? AND status = ?", userID, models.HistoryImportStatusDraft).
		Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return errors.WithStack(err)
	} else if n == 0 {
		return ErrNoDraft
	}
	return nil
}

// ListApplied is userID's applied History Imports, latest first.
func (s *Service) ListApplied(ctx context.Context, userID int) ([]*models.HistoryImport, error) {
	imports := []*models.HistoryImport{}
	err := s.db.NewSelect().Model(&imports).
		Where("hi.user_id = ? AND hi.status = ?", userID, models.HistoryImportStatusApplied).
		OrderExpr("hi.applied_at DESC, hi.id DESC").
		Scan(ctx)
	return imports, errors.WithStack(err)
}

// SearchUnlinked is userID's Unlinked Read-throughs, by identity, whose
// title or an author contains search, up to maxUnlinkedResults.
func (s *Service) SearchUnlinked(ctx context.Context, userID int, search string) ([]*HistoryImportUnlinked, error) {
	identities, err := s.reading.UnlinkedIdentities(ctx, userID)
	if err != nil {
		return nil, err
	}
	search = strings.ToLower(search)
	out := []*HistoryImportUnlinked{}
	for _, identity := range identities {
		if len(out) == maxUnlinkedResults {
			break
		}
		match := search == "" || strings.Contains(strings.ToLower(identity.Title), search)
		for _, author := range identity.Authors {
			match = match || strings.Contains(strings.ToLower(author), search)
		}
		if match {
			out = append(out, unlinkedResponse(identity))
		}
	}
	return out, nil
}
