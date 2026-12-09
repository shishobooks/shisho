package reading

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// UnlinkBooks copies the title, author names, and File identifiers of each
// of bookIDs onto every user's Read-throughs of it, for a delete about to
// remove those Books. The delete clears the Read-throughs' Book, which makes
// them Unlinked Read-throughs, and the copy is how their users still
// recognise them and find the Book to link them to again (ADRs 0015 and
// 0034). Book deletes call it first, in the same transaction, and a library
// delete calls UnlinkLibraryBooks. A merge needs neither: MergeBooks moves
// the Read-throughs to the Book kept.
func UnlinkBooks(ctx context.Context, db bun.IDB, bookIDs []int) error {
	if len(bookIDs) == 0 {
		return nil
	}
	var withReadThroughs []int
	err := db.NewSelect().
		TableExpr("books AS b").
		Column("b.id").
		Where("b.id IN (?)", bun.List(bookIDs)).
		Where("EXISTS (SELECT 1 FROM read_throughs AS rt WHERE rt.book_id = b.id)").
		Scan(ctx, &withReadThroughs)
	if err != nil {
		return errors.WithStack(err)
	}
	if len(withReadThroughs) == 0 {
		return nil
	}
	copies, err := bookCopies(ctx, db, withReadThroughs)
	if err != nil {
		return err
	}
	for _, id := range withReadThroughs {
		q, err := setBookCopy(db.NewUpdate().Model((*models.ReadThrough)(nil)), copies[id])
		if err != nil {
			return err
		}
		if _, err := q.Where("book_id = ?", id).Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	// A user who can no longer reach a Book keeps its title and authors,
	// which Reading History already shows them, but not its Files'
	// identifiers, as unlinking one by hand does.
	_, err = db.NewUpdate().
		Model((*models.ReadThrough)(nil)).
		Set("book_identifiers = '[]'").
		Where("book_id IN (?)", bun.List(withReadThroughs)).
		Where("NOT EXISTS (SELECT 1 FROM user_library_access AS ula JOIN books AS b ON b.id = rt.book_id WHERE ula.user_id = rt.user_id AND (ula.library_id IS NULL OR ula.library_id = b.library_id))").
		Exec(ctx)
	return errors.WithStack(err)
}

// UnlinkLibraryBooks is UnlinkBooks for every Book in libraryID, for a
// library delete about to cascade to them.
func UnlinkLibraryBooks(ctx context.Context, db bun.IDB, libraryID int) error {
	var bookIDs []int
	err := db.NewSelect().
		Model((*models.ReadThrough)(nil)).
		ColumnExpr("DISTINCT rt.book_id").
		Where("rt.book_id IN (SELECT id FROM books WHERE library_id = ?)", libraryID).
		Scan(ctx, &bookIDs)
	if err != nil {
		return errors.WithStack(err)
	}
	return UnlinkBooks(ctx, db, bookIDs)
}

// bookCopy is what an Unlinked Read-through keeps of the Book it was
// unlinked from.
type bookCopy struct {
	Title       string
	Authors     []string
	Identifiers []models.ReadThroughIdentifier
}

// setBookCopy sets the copy columns of q, an update of read_throughs, to c.
func setBookCopy(q *bun.UpdateQuery, c bookCopy) (*bun.UpdateQuery, error) {
	authors, err := jsonList(c.Authors)
	if err != nil {
		return nil, err
	}
	identifiers, err := jsonList(c.Identifiers)
	if err != nil {
		return nil, err
	}
	return q.
		Set("book_title = ?", c.Title).
		Set("book_authors = ?", authors).
		Set("book_identifiers = ?", identifiers), nil
}

// bookCopies is the copy an Unlinked Read-through keeps of each of bookIDs
// that exists, by id: its title and subtitle, its author names in order, and the
// distinct identifiers of its Files, in the order they were added.
func bookCopies(ctx context.Context, db bun.IDB, bookIDs []int) (map[int]bookCopy, error) {
	copies := make(map[int]bookCopy, len(bookIDs))
	if len(bookIDs) == 0 {
		return copies, nil
	}
	var books []struct {
		ID       int     `bun:"id"`
		Title    string  `bun:"title"`
		Subtitle *string `bun:"subtitle"`
	}
	err := db.NewSelect().
		TableExpr("books AS b").
		Column("b.id", "b.title", "b.subtitle").
		Where("b.id IN (?)", bun.List(bookIDs)).
		Scan(ctx, &books)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	authors, err := authorNames(ctx, db, bookIDs)
	if err != nil {
		return nil, err
	}
	var identifiers []struct {
		BookID int    `bun:"book_id"`
		Type   string `bun:"type"`
		Value  string `bun:"value"`
	}
	err = db.NewSelect().
		TableExpr("file_identifiers AS fi").
		ColumnExpr("f.book_id, fi.type, fi.value").
		Join("JOIN files AS f ON f.id = fi.file_id").
		Where("f.book_id IN (?)", bun.List(bookIDs)).
		OrderExpr("f.book_id, fi.id").
		Scan(ctx, &identifiers)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	byBook := map[int][]models.ReadThroughIdentifier{}
	seen := map[int]map[models.ReadThroughIdentifier]bool{}
	for _, row := range identifiers {
		id := models.ReadThroughIdentifier{Type: row.Type, Value: row.Value}
		if seen[row.BookID] == nil {
			seen[row.BookID] = map[models.ReadThroughIdentifier]bool{}
		}
		if seen[row.BookID][id] {
			continue
		}
		seen[row.BookID][id] = true
		byBook[row.BookID] = append(byBook[row.BookID], id)
	}
	for _, b := range books {
		// The subtitle is kept after a colon, as other services write it,
		// since it often says which volume of a series the Book was.
		copies[b.ID] = bookCopy{Title: fullTitle(b.Title, b.Subtitle), Authors: authors[b.ID], Identifiers: byBook[b.ID]}
	}
	return copies, nil
}

// jsonList is list as the JSON array a json column stores, empty rather than
// null when it has nothing, so a copy that found none still reads as a copy.
func jsonList[T any](list []T) (string, error) {
	if list == nil {
		list = []T{}
	}
	encoded, err := json.Marshal(list)
	return string(encoded), errors.WithStack(err)
}

// authorNames returns the names of each of bookIDs' authors, by Book id, in
// the Book's order. A person credited in several roles, as on a comic, is
// named once.
func authorNames(ctx context.Context, db bun.IDB, bookIDs []int) (map[int][]string, error) {
	names := make(map[int][]string, len(bookIDs))
	if len(bookIDs) == 0 {
		return names, nil
	}
	var rows []struct {
		BookID   int    `bun:"book_id"`
		PersonID int    `bun:"person_id"`
		Name     string `bun:"name"`
	}
	err := db.NewSelect().
		TableExpr("authors AS a").
		ColumnExpr("a.book_id, a.person_id, p.name").
		Join("JOIN persons AS p ON p.id = a.person_id").
		Where("a.book_id IN (?)", bun.List(bookIDs)).
		OrderExpr("a.book_id, a.sort_order, a.id").
		Scan(ctx, &rows)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	seen := make(map[[2]int]bool, len(rows))
	for _, row := range rows {
		key := [2]int{row.BookID, row.PersonID}
		if seen[key] {
			continue
		}
		seen[key] = true
		names[row.BookID] = append(names[row.BookID], row.Name)
	}
	return names, nil
}

// UnlinkReadThrough makes rt an Unlinked Read-through, keeping a copy of its
// Book's current title, authors, and, with withIdentifiers, File
// identifiers, as deleting the Book does. The caller leaves the identifiers
// out for a Book the user can't reach, whose title and authors Reading
// History already shows but whose Files it doesn't. Nothing else about the
// Book changes. It refuses with ErrAlreadyUnlinked a Read-through with no
// Book.
func (svc *Service) UnlinkReadThrough(ctx context.Context, rt *models.ReadThrough, withIdentifiers bool) error {
	if rt.BookID == nil {
		return ErrAlreadyUnlinked
	}
	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		copies, err := bookCopies(ctx, tx, []int{*rt.BookID})
		if err != nil {
			return err
		}
		now := svc.now()
		bookCopy := copies[*rt.BookID]
		if !withIdentifiers {
			bookCopy.Identifiers = nil
		}
		q, err := setBookCopy(tx.NewUpdate().Model(rt), bookCopy)
		if err != nil {
			return err
		}
		res, err := q.Set("book_id = NULL").Set("updated_at = ?", now).WherePK().Where("book_id = ?", *rt.BookID).Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		// Another request may have unlinked or moved it since it was loaded.
		if n, err := res.RowsAffected(); err != nil {
			return errors.WithStack(err)
		} else if n == 0 {
			return ErrAlreadyUnlinked
		}
		fresh, err := retrieveReadThrough(ctx, tx, rt.UserID, rt.ID)
		if err != nil {
			return err
		}
		*rt = *fresh
		return nil
	})
}
