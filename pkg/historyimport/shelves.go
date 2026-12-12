package historyimport

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/lists"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// toReadPlaces are the rows of rows on the export's To Read, by id, with
// their place on it from 1: the service's order (Goodreads' shelf
// positions, StoryGraph's date added), and the file's for rows it gives no
// place.
func toReadPlaces(rows []*models.HistoryImportRow) map[int]int {
	var queued []*models.HistoryImportRow
	for _, row := range rows {
		if row.Data.Status == models.ReadingStatusToRead {
			queued = append(queued, row)
		}
	}
	sort.SliceStable(queued, func(a, b int) bool {
		x, y := queued[a].Data.ToReadOrder, queued[b].Data.ToReadOrder
		if (x == nil) != (y == nil) {
			return x != nil
		}
		if x != nil && *x != *y {
			return *x < *y
		}
		return queued[a].Position < queued[b].Position
	})
	places := make(map[int]int, len(queued))
	for i, row := range queued {
		places[row.ID] = i + 1
	}
	return places
}

// shelf is one of an export's shelves as applying would bring it in.
type shelf struct {
	// key is the shelf's name lowercased, as shelves and Lists are told
	// apart ignoring case; name is how the export first writes it.
	key, name string
	included  bool
	rows      int
	// list is the user's List of the shelf's name, nil when applying
	// creates one, and adds the Books applying adds to it, in the export's
	// order: those its rows go to that aren't on it.
	list *models.List
	adds []int
}

// shelfKey is the name of the List a shelf makes, lowercased: shelves and
// Lists are told apart by it, ignoring case.
func shelfKey(name string) string {
	return strings.ToLower(listName(name))
}

// maxListName is the longest name a List can be given, as the List form
// allows.
const maxListName = 200

// listName is the name of the List a shelf creates: its own, cut to the
// longest a List's name can be.
func listName(shelf string) string {
	shelf = strings.TrimSpace(shelf)
	if runes := []rune(shelf); len(runes) > maxListName {
		return strings.TrimSpace(string(runes[:maxListName]))
	}
	return shelf
}

// shelves are the export's shelves in the order they first appear, worked
// out against userID's Lists in db. A row adds its Book to a shelf only
// when it goes to a Book the user can reach and isn't skipped; a row
// staying unlinked has no Book to add.
func (s *Service) shelves(ctx context.Context, db bun.IDB, userID int, v *view) ([]shelf, error) {
	var out []shelf
	at := map[string]int{}
	books := map[string][]int{}
	seen := map[string]map[int]bool{}
	for i, row := range v.rows {
		onRow := map[string]bool{}
		for _, name := range row.Data.Shelves {
			key := shelfKey(name)
			if onRow[key] {
				continue
			}
			onRow[key] = true
			j, ok := at[key]
			if !ok {
				j = len(out)
				at[key] = j
				out = append(out, shelf{key: key, name: name, included: !slices.Contains(v.imp.ExcludedShelves, key)})
				seen[key] = map[int]bool{}
			}
			out[j].rows++
			linked := v.plans[i] != nil && row.Target != nil && *row.Target == models.HistoryImportTargetBook && row.TargetBookID != nil
			if linked && !seen[key][*row.TargetBookID] {
				seen[key][*row.TargetBookID] = true
				books[key] = append(books[key], *row.TargetBookID)
			}
		}
	}
	if len(out) == 0 {
		return out, nil
	}

	var owned []*models.List
	if err := db.NewSelect().Model(&owned).Where("l.user_id = ?", userID).OrderExpr("l.id").Scan(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	var listIDs []int
	for i := range out {
		for _, list := range owned {
			if shelfKey(list.Name) == out[i].key {
				out[i].list = list
				listIDs = append(listIDs, list.ID)
				break
			}
		}
	}
	onList := map[int]map[int]bool{}
	if len(listIDs) > 0 {
		var entries []*models.ListBook
		err := db.NewSelect().Model(&entries).ColumnExpr("lb.list_id, lb.book_id").
			Where("lb.list_id IN (?)", bun.List(listIDs)).Scan(ctx)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		for _, entry := range entries {
			if onList[entry.ListID] == nil {
				onList[entry.ListID] = map[int]bool{}
			}
			onList[entry.ListID][entry.BookID] = true
		}
	}
	for i := range out {
		out[i].adds = []int{}
		for _, id := range books[out[i].key] {
			if out[i].list == nil || !onList[out[i].list.ID][id] {
				out[i].adds = append(out[i].adds, id)
			}
		}
	}
	return out, nil
}

// applyShelves adds the Books of each ticked shelf to userID's List of its
// name in tx, creating an unordered List for a shelf with Books to add and
// no List, and returns how many Lists it created and Books it added. A
// shelf ticked or unticked since v was read rolls everything back.
func (s *Service) applyShelves(ctx context.Context, tx bun.Tx, userID int, v *view) (created, added int, err error) {
	current := &models.HistoryImport{}
	if err := tx.NewSelect().Model(current).Column("excluded_shelves").Where("hi.id = ?", v.imp.ID).Scan(ctx); err != nil {
		return 0, 0, errors.WithStack(err)
	}
	if !slices.Equal(current.ExcludedShelves, v.imp.ExcludedShelves) {
		return 0, 0, ErrRowsChanged
	}
	shelves, err := s.shelves(ctx, tx, userID, v)
	if err != nil {
		return 0, 0, err
	}
	now := time.Now()
	for _, sh := range shelves {
		if !sh.included || len(sh.adds) == 0 {
			continue
		}
		list := sh.list
		if list == nil {
			list, err = lists.CreateListIn(ctx, tx, lists.CreateListOptions{UserID: userID, Name: listName(sh.name)}, now)
			if err != nil {
				return 0, 0, err
			}
			created++
		}
		n, err := lists.AddBooksIn(ctx, tx, list.ID, sh.adds, userID, now)
		if err != nil {
			return 0, 0, err
		}
		added += n
	}
	return created, added, nil
}

// UpdateShelf ticks or unticks one of the shelves of user's draft, by name
// ignoring case. It refuses a shelf the export doesn't have with
// ErrShelfNotFound, and a change that raced another with ErrShelfChanged.
func (s *Service) UpdateShelf(ctx context.Context, user *models.User, payload UpdateHistoryImportShelfPayload) error {
	imp, rows, err := s.draft(ctx, s.db, user.ID)
	if err != nil {
		return err
	}
	if imp.ID != payload.ID {
		return ErrDraftChanged
	}
	key := shelfKey(payload.Name)
	found := slices.ContainsFunc(rows, func(row *models.HistoryImportRow) bool {
		return slices.ContainsFunc(row.Data.Shelves, func(name string) bool { return shelfKey(name) == key })
	})
	if !found {
		return ErrShelfNotFound
	}
	excluded := slices.DeleteFunc(slices.Clone(imp.ExcludedShelves), func(k string) bool { return k == key })
	if !payload.Included {
		excluded = append(excluded, key)
	}
	slices.Sort(excluded)
	if slices.Equal(excluded, imp.ExcludedShelves) {
		return nil
	}
	// Another tab may tick another shelf meanwhile, so the write holds only
	// while the shelves are as they were read.
	was, err := json.Marshal(imp.ExcludedShelves)
	if err != nil {
		return errors.WithStack(err)
	}
	imp.ExcludedShelves = excluded
	imp.UpdatedAt = time.Now()
	res, err := s.db.NewUpdate().Model(imp).Column("excluded_shelves", "updated_at").WherePK().
		Where("status = ?", models.HistoryImportStatusDraft).
		Where("excluded_shelves = ?", string(was)).
		Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return errors.WithStack(err)
	} else if n == 0 {
		return ErrShelfChanged
	}
	return nil
}
