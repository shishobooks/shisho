// Package historyimport brings a user's reading history in from a
// Goodreads or StoryGraph export (ADR 0034). An upload is parsed, each
// row matched to a Book the user can reach or left unlinked, and kept as a
// draft History Import the user reviews row by row. Applying it writes
// through the reading service, whose pairing rule makes importing the same
// history again add only what isn't there.
package historyimport

import (
	"context"
	"database/sql"
	"io"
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
	ErrNoDraft       = errors.New("no draft import")
	ErrDraftExists   = errors.New("a draft import exists")
	ErrDraftChanged  = errors.New("the draft isn't the one reviewed")
	ErrRowChanged    = errors.New("the row changed since it was read")
	ErrRowsChanged   = errors.New("the draft's rows changed while it was applied")
	ErrRowNotFound   = errors.New("import row not found")
	ErrUndecidedRows = errors.New("rows are undecided")
	ErrRowNotReady   = errors.New("the row needs a choice")
	ErrBookRequired  = errors.New("a book target needs a book")
	ErrBookNotFound  = errors.New("the book doesn't exist")
	ErrBookNoAccess  = errors.New("the book isn't in a library the user can reach")
	ErrNotUnlinked   = errors.New("the read-through isn't one of the user's unlinked read-throughs")
	ErrShelfNotFound = errors.New("the export has no such shelf")
	ErrShelfChanged  = errors.New("the draft's shelves changed since they were read")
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
	parsed, err := parseExport(r)
	if err != nil {
		return nil, err
	}
	rows, err := s.match(ctx, user, parsed.rows)
	if err != nil {
		return nil, err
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
// narrowed by its format, and the target and group that follow.
func (s *Service) match(ctx context.Context, user *models.User, rows []models.HistoryImportRowData) ([]*models.HistoryImportRow, error) {
	keys := make([]bookmatch.Key, len(rows))
	for i, row := range rows {
		keys[i] = rowKey(row)
	}
	found, err := bookmatch.Find(ctx, s.db, user.GetAccessibleLibraryIDs(), keys)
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
	}
	kinds, err := s.fileKinds(ctx, candidateIDs)
	if err != nil {
		return nil, err
	}
	reference, err := s.referenceBooks(ctx, user.ID, candidateIDs)
	if err != nil {
		return nil, err
	}

	out := make([]*models.HistoryImportRow, len(rows))
	for i, data := range rows {
		ids := slices.Clone(found[i].BookIDs)
		for j, r := range rejections {
			if keys[i].Same(rejectionKeys[j]) {
				ids = slices.DeleteFunc(ids, func(id int) bool { return id == r.BookID })
			}
		}
		ids = narrow(ids, data.Format, kinds)
		row := &models.HistoryImportRow{
			Position:         i + 1,
			Data:             data,
			CandidateBookIDs: ids,
			KeepDays:         reading.KeepDaysBook,
			Duplicate:        models.HistoryImportDuplicateSeparate,
		}
		row.Target, row.TargetBookID = matchedTarget(ids)
		switch len(ids) {
		case 0:
			row.Group = models.HistoryImportGroupUnlinked
		case 1:
			row.Group = models.HistoryImportGroupSuggested
			if found[i].ByIdentifier {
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

// narrow keeps, of several candidates, those whose Files suit format: an
// audiobook for a listen, an ebook for an ebook or print read. When none
// does, or one already, they all stay.
func narrow(ids []int, format string, kinds map[int]fileKind) []int {
	if len(ids) < 2 || format == "" {
		return ids
	}
	suits := slices.DeleteFunc(slices.Clone(ids), func(id int) bool {
		if format == models.HistoryImportFormatAudio {
			return !kinds[id].audio
		}
		return !kinds[id].ebook
	})
	if len(suits) == 0 {
		return ids
	}
	return suits
}

func hasUnderway(data models.HistoryImportRowData) bool {
	return slices.ContainsFunc(data.Passes, func(p models.HistoryImportPass) bool {
		return p.Outcome == models.ReadThroughOutcomeUnderway
	})
}

func rowKey(data models.HistoryImportRowData) bookmatch.Key {
	return bookmatch.Prepare(identity(data.Title, data.Authors, data.Identifiers))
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
	// toReadPlaces are the rows on the export's To Read by id, with their
	// place on it.
	toReadPlaces map[int]int
	// shelves are the export's shelves as applying would bring them in.
	shelves []shelf
}

func (s *Service) view(ctx context.Context, user *models.User, today string) (*view, error) {
	imp, rows, err := s.draft(ctx, s.db, user.ID)
	if err != nil {
		return nil, err
	}
	v := &view{imp: imp, rows: rows, plans: make([]*reading.ImportPlan, len(rows)), toReadPlaces: toReadPlaces(rows)}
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
	var items []reading.ImportItem
	var at []int
	for i, row := range rows {
		if item, ok := v.item(row); ok {
			items = append(items, item)
			at = append(at, i)
		}
	}
	plans, err := s.reading.PlanImport(ctx, user.ID, items, today)
	if err != nil {
		return nil, err
	}
	for k, i := range at {
		v.plans[i] = &plans[k]
	}
	if v.shelves, err = s.shelves(ctx, s.db, user.ID, v); err != nil {
		return nil, err
	}
	return v, nil
}

// item is row as the reading service applies it, or false when it's
// skipped or has nowhere to go: no target, or a Book the user can no
// longer reach.
func (v *view) item(row *models.HistoryImportRow) (reading.ImportItem, bool) {
	if row.Target == nil {
		return reading.ImportItem{}, false
	}
	item := reading.ImportItem{
		Title:       row.Data.Title,
		Authors:     row.Data.Authors,
		Identifiers: row.Data.Identifiers,
		Passes:      row.Data.Passes,
		RatingUnits: row.Data.RatingUnits,
		KeepDays:    row.KeepDays,
		Duplicate:   row.Duplicate,
		ToReadPlace: v.toReadPlaces[row.ID],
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
	default:
		return item, false
	}
	return item, true
}

// ready reports whether row i can be confirmed: it has somewhere to go,
// and any Reference choice it needs is made.
func (v *view) ready(i int) bool {
	plan := v.plans[i]
	return plan != nil && (!plan.NeedsReferenceChoice || v.rows[i].Reference != nil)
}

// decided reports whether row i is skipped, or confirmed and still ready:
// a confirmed row whose Book has since gone, or that now needs a
// Reference choice, is undecided again until the user looks at it.
func (v *view) decided(i int) bool {
	return skipped(v.rows[i]) || v.confirmed(i)
}

func (v *view) confirmed(i int) bool {
	return v.rows[i].Confirmed && v.ready(i)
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
			ID:         row.ID,
			Position:   row.Position,
			Data:       row.Data,
			Group:      row.Group,
			Candidates: []*reading.ReadThroughSuggestion{},
			Target:     row.Target,
			Confirmed:  v.confirmed(i),
			Ready:      v.ready(i),
			KeepDays:   row.KeepDays,
			Duplicate:  row.Duplicate,
			Reference:  row.Reference,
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
		if row.Target != nil && *row.Target == models.HistoryImportTargetBook && row.TargetBookID != nil {
			r.Book = v.books[*row.TargetBookID]
		}
		if row.TargetReadThroughID != nil {
			r.Unlinked = v.unlinked(*row.TargetReadThroughID)
		}
		if plan := v.plans[i]; plan != nil {
			r.Plan = planResponse(plan)
		}
		resp.Rows[i] = r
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

func planResponse(plan *reading.ImportPlan) *HistoryImportRowPlan {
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
		UnderwayAfterEnded:   plan.UnderwayAfterEnded,
		ToRead:               plan.ToRead,
	}
	for _, p := range plan.Creates {
		out.Creates = append(out.Creates, passOf(p))
	}
	for _, c := range plan.Combines {
		out.Combines = append(out.Combines, combineResponse(c))
	}
	for _, c := range plan.Duplicates {
		out.Duplicates = append(out.Duplicates, combineResponse(c))
	}
	return out
}

func passOf(p reading.Pass) models.HistoryImportPass {
	return models.HistoryImportPass{Outcome: p.Outcome, BeginDay: p.BeginDay, EndDay: p.EndDay}
}

func combineResponse(c reading.ImportCombine) HistoryImportCombine {
	return HistoryImportCombine{
		Existing:     passOf(reading.PassOf(c.ReadThrough)),
		Imported:     passOf(c.Imported),
		Conflict:     c.Conflict,
		ShishoDays:   c.ShishoDays,
		ImportedDays: c.ImportedDays,
	}
}

// UpdateRow changes the decisions of row rowID of user's draft. Choosing
// a target, or a Reference choice, confirms the row when it then needs no
// other choice; confirming one that does is refused with ErrRowNotReady.
func (s *Service) UpdateRow(ctx context.Context, user *models.User, rowID int, payload UpdateHistoryImportRowPayload) error {
	_, rows, err := s.draft(ctx, s.db, user.ID)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(rows, func(r *models.HistoryImportRow) bool { return r.ID == rowID })
	if i < 0 {
		return ErrRowNotFound
	}
	row := rows[i]
	read := *row
	confirm := row.Confirmed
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
		case models.HistoryImportTargetUnlinked:
			if payload.ReadThroughID != nil {
				if err := s.requireUnlinked(ctx, user.ID, *payload.ReadThroughID); err != nil {
					return err
				}
				row.TargetReadThroughID = payload.ReadThroughID
			}
		}
		row.JoinsUnlinked = row.TargetReadThroughID != nil
		confirm = *payload.Target != models.HistoryImportTargetSkip
		// The choices a plan asked for were about the passes it paired on
		// the old target, so a new one starts from the defaults.
		if !sameTarget(&before, row) {
			row.KeepDays = reading.KeepDaysBook
			row.Duplicate = models.HistoryImportDuplicateSeparate
		}
	}
	if payload.KeepDays != nil {
		row.KeepDays = *payload.KeepDays
	}
	if payload.Duplicate != nil {
		row.Duplicate = *payload.Duplicate
	}
	if payload.Reference != nil {
		row.Reference = payload.Reference
		if *payload.Reference == "" {
			row.Reference = nil
		}
		confirm = row.Reference != nil || confirm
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
		if plan == nil || (plan.NeedsReferenceChoice && row.Reference == nil) {
			if payload.Confirmed != nil && *payload.Confirmed {
				return ErrRowNotReady
			}
			confirm = false
		}
	}
	row.Confirmed = confirm
	// Planning the row takes several statements, between which another
	// request can change it, such as a Skip all from another tab. The write
	// holds only while the row is as it was read, so it can't undo that.
	res, err := s.db.NewUpdate().Model(row).
		Column("target", "target_book_id", "target_read_through_id", "joins_unlinked", "confirmed", "keep_days", "duplicate", "reference").
		WherePK().
		Where("target IS ?", read.Target).
		Where("target_book_id IS ?", read.TargetBookID).
		Where("target_read_through_id IS ?", read.TargetReadThroughID).
		Where("joins_unlinked = ?", read.JoinsUnlinked).
		Where("confirmed = ?", read.Confirmed).
		Where("keep_days = ?", read.KeepDays).
		Where("duplicate = ?", read.Duplicate).
		Where("reference IS ?", read.Reference).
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

// sameTarget reports whether a and b go to the same place.
func sameTarget(a, b *models.HistoryImportRow) bool {
	eq := func(x, y *int) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
	return (a.Target == nil) == (b.Target == nil) &&
		(a.Target == nil || *a.Target == *b.Target) &&
		eq(a.TargetBookID, b.TargetBookID) &&
		eq(a.TargetReadThroughID, b.TargetReadThroughID)
}

// planRow is what applying row would do now, nil when it has nowhere to
// go.
func (s *Service) planRow(ctx context.Context, user *models.User, row *models.HistoryImportRow, today string) (*reading.ImportPlan, error) {
	v := &view{books: map[int]*reading.ReadThroughSuggestion{}, toReadPlaces: toReadPlaces([]*models.HistoryImportRow{row})}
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
	plans, err := s.reading.PlanImport(ctx, user.ID, []reading.ImportItem{item}, today)
	if err != nil {
		return nil, err
	}
	return &plans[0], nil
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

// UpdateRows changes the decisions of every row of user's draft in group,
// or of every row when group is nil: confirm confirms each that's ready,
// keepDays sets whose days each row with a day conflict keeps, skip skips
// each, and unskip puts each skipped one back where it matched. Each write
// holds only while the row still goes where the plan it was decided on
// said, so a row changed meanwhile keeps that change.
func (s *Service) UpdateRows(ctx context.Context, user *models.User, payload UpdateHistoryImportRowsPayload) error {
	v, err := s.view(ctx, user, payload.Today)
	if err != nil {
		return err
	}
	if v.imp.ID != payload.ID {
		return ErrDraftChanged
	}
	return s.writeRows(ctx, v, payload)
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
		for i, row := range v.rows {
			if payload.Group != nil && row.Group != *payload.Group {
				continue
			}
			// Each change is guarded on what it was decided from, so a row
			// changed meanwhile keeps that change.
			guard := func(q *bun.UpdateQuery) *bun.UpdateQuery {
				return q.Where("id = ?", row.ID).
					Where("target IS ?", row.Target).
					Where("target_book_id IS ?", row.TargetBookID).
					Where("target_read_through_id IS ?", row.TargetReadThroughID).
					Where("reference IS ?", row.Reference)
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
				// The choices a plan asked for were about the target the row
				// had before, so the one it goes back to starts from the
				// defaults, as UpdateRow does.
				q := tx.NewUpdate().Model((*models.HistoryImportRow)(nil)).
					Set("target = ?", target).
					Set("target_book_id = ?", bookID).
					Set("keep_days = ?, duplicate = ?", reading.KeepDaysBook, models.HistoryImportDuplicateSeparate).
					Set("reference = NULL, confirmed = FALSE")
				if _, err := guard(q).Exec(ctx); err != nil {
					return errors.WithStack(err)
				}
				continue
			}
			if payload.Skip {
				if skipped(row) {
					continue
				}
				q := tx.NewUpdate().Model((*models.HistoryImportRow)(nil)).
					Set("target = ?", models.HistoryImportTargetSkip).
					Set("target_book_id = NULL, target_read_through_id = NULL, joins_unlinked = FALSE").
					Set("keep_days = ?, duplicate = ?", reading.KeepDaysBook, models.HistoryImportDuplicateSeparate).
					Set("reference = NULL, confirmed = FALSE")
				if _, err := guard(q).Exec(ctx); err != nil {
					return errors.WithStack(err)
				}
				continue
			}
			if payload.Confirm && !row.Confirmed && v.ready(i) {
				q := tx.NewUpdate().Model((*models.HistoryImportRow)(nil)).Set("confirmed = TRUE")
				if _, err := guard(q).Exec(ctx); err != nil {
					return errors.WithStack(err)
				}
			}
			if payload.KeepDays != nil && row.KeepDays != *payload.KeepDays && v.conflicted(i) {
				q := tx.NewUpdate().Model((*models.HistoryImportRow)(nil)).Set("keep_days = ?", *payload.KeepDays)
				if _, err := guard(q).Exec(ctx); err != nil {
					return errors.WithStack(err)
				}
			}
		}
		return nil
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

// conflicted reports whether row i combines with a Read-through whose days
// differ from its own.
func (v *view) conflicted(i int) bool {
	plan := v.plans[i]
	if plan == nil || skipped(v.rows[i]) {
		return false
	}
	return slices.ContainsFunc(plan.Combines, func(c reading.ImportCombine) bool { return c.Conflict })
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
		// An applied import keeps only what it did.
		imp.ExcludedShelves = []string{}
		// Only a draft is applied, so an Apply that raced a Discard or
		// another Apply rolls back everything it did.
		res, err := tx.NewUpdate().Model(imp).
			Column("status", "applied_at", "updated_at", "read_throughs_created", "unlinked_created",
				"read_throughs_updated", "read_throughs_linked", "ratings_set", "rows_skipped",
				"to_read_added", "lists_created", "list_entries_added", "excluded_shelves").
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
			row.Confirmed != p.Confirmed || row.KeepDays != p.KeepDays || row.Duplicate != p.Duplicate ||
			(row.Reference == nil) != (p.Reference == nil) || (row.Reference != nil && *row.Reference != *p.Reference) {
			return ErrRowsChanged
		}
	}
	return nil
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
