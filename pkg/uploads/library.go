package uploads

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/bookmatch"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// What an Upload knows of the Books already in libraries: the one a
// proposed Book is (a match, which Shisho asks about), the File a file is
// an exact copy of, and where a file added to a Book goes.

// libraryBooks are the Books in a library with ids, with what an Upload
// needs of them, by id.
func libraryBooks(ctx context.Context, db bun.IDB, ids []int) (map[int]*models.Book, error) {
	out := map[int]*models.Book{}
	if len(ids) == 0 {
		return out, nil
	}
	var books []*models.Book
	err := db.NewSelect().Model(&books).
		Relation("Library.LibraryPaths").
		Relation("Authors", func(q *bun.SelectQuery) *bun.SelectQuery { return q.Order("a.sort_order") }).
		Relation("Authors.Person").
		Relation("Files", func(q *bun.SelectQuery) *bun.SelectQuery { return q.Order("f.id") }).
		Where("b.id IN (?)", bun.List(ids)).
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	for _, b := range books {
		out[b.ID] = b
	}
	return out, nil
}

func authorNames(b *models.Book) []string {
	names := []string{}
	for _, a := range b.Authors {
		if a.Person != nil {
			names = append(names, a.Person.Name)
		}
	}
	return names
}

func mainFileTypes(b *models.Book) []string {
	types := []string{}
	for _, f := range b.Files {
		if f.FileRole != models.FileRoleSupplement {
			types = append(types, f.FileType)
		}
	}
	return types
}

// bookKey is what a proposed Book says about which book it's of: its title
// and authors, and its files' identifiers.
func bookKey(book *models.UploadBook, files []*models.UploadFile) bookmatch.Key {
	identity := bookmatch.Identity{Title: book.Title, Authors: book.Authors, TitleOnly: len(book.Authors) == 0}
	for _, f := range files {
		for _, id := range f.Identifiers {
			if kind, value, ok := strings.Cut(id, ":"); ok {
				identity.Identifiers = append(identity.Identifiers, bookmatch.Identifier{Type: kind, Value: value})
			}
		}
	}
	return bookmatch.Prepare(identity)
}

// findMatch is the Book in the libraries the user can access that book is
// of, by identifier or else by title and author, preferring one in the
// Library it's going to. A file that's an exact copy of a library's File
// makes that File's Book the match when nothing else does. Books in
// exclude are never one. It's 0 when there's none.
func findMatch(ctx context.Context, db bun.IDB, user *models.User, book *models.UploadBook, files []*models.UploadFile, exclude []int) (int, error) {
	found, err := bookmatch.Find(ctx, db, user.GetAccessibleLibraryIDs(), []bookmatch.Key{bookKey(book, files)})
	if err != nil {
		return 0, err
	}
	ids := slices.DeleteFunc(slices.Clone(found[0].BookIDs), func(id int) bool { return slices.Contains(exclude, id) })
	if len(ids) == 0 {
		var copied []int
		for _, f := range files {
			if f.CopyOfFileID != nil {
				copied = append(copied, *f.CopyOfFileID)
			}
		}
		if len(copied) == 0 {
			return 0, nil
		}
		err := db.NewSelect().Model((*models.File)(nil)).Column("book_id").
			Where("id IN (?)", bun.List(copied)).Order("id").Scan(ctx, &ids)
		if err != nil {
			return 0, errors.WithStack(err)
		}
		ids = slices.DeleteFunc(ids, func(id int) bool { return slices.Contains(exclude, id) })
		if len(ids) == 0 {
			return 0, nil
		}
	}
	// The Book a file is an exact copy of a File of, when several match.
	var copied []int
	for _, f := range files {
		if f.CopyOfFileID != nil {
			copied = append(copied, *f.CopyOfFileID)
		}
	}
	if len(copied) > 0 && len(ids) > 1 {
		var holders []int
		err := db.NewSelect().Model((*models.File)(nil)).Column("book_id").
			Where("id IN (?)", bun.List(copied)).Where("book_id IN (?)", bun.List(ids)).Scan(ctx, &holders)
		if err != nil {
			return 0, errors.WithStack(err)
		}
		if kept := slices.DeleteFunc(slices.Clone(ids), func(id int) bool { return !slices.Contains(holders, id) }); len(kept) > 0 {
			ids = kept
		}
	}
	if book.LibraryID != nil {
		var here []int
		err := db.NewSelect().Model((*models.Book)(nil)).Column("id").
			Where("id IN (?)", bun.List(ids)).
			Where("library_id = ?", *book.LibraryID).
			Order("id").
			Scan(ctx, &here)
		if err != nil {
			return 0, errors.WithStack(err)
		}
		if len(here) > 0 {
			// Ids keep Find's order, best first.
			for _, id := range ids {
				if slices.Contains(here, id) {
					return id, nil
				}
			}
		}
	}
	return ids[0], nil
}

// unreachableCopies returns the library Files that files are exact copies
// of in libraries user can no longer access, all of them when user is nil.
func unreachableCopies(ctx context.Context, db bun.IDB, user *models.User, files []*models.UploadFile) (map[int]bool, error) {
	lost := map[int]bool{}
	var copied []int
	for _, f := range files {
		if f.CopyOfFileID != nil {
			copied = append(copied, *f.CopyOfFileID)
		}
	}
	if len(copied) == 0 {
		return lost, nil
	}
	var rows []struct {
		ID        int `bun:"id"`
		LibraryID int `bun:"library_id"`
	}
	if err := db.NewSelect().Model((*models.File)(nil)).Column("id", "library_id").
		Where("id IN (?)", bun.List(copied)).Scan(ctx, &rows); err != nil {
		return nil, errors.WithStack(err)
	}
	for _, row := range rows {
		if user == nil || !user.HasLibraryAccess(row.LibraryID) {
			lost[row.ID] = true
		}
	}
	return lost, nil
}

// findCopy is every File in the libraries the user can access, other than
// those in exclude, that the held file at path is an exact copy of, or of
// one of whose Tracks, in id order.
// Files of the same size are hashed then, since stored hashes cover only
// part of some files.
func findCopy(ctx context.Context, db bun.IDB, user *models.User, size int64, sum string, exclude []int) ([]int, error) {
	q := db.NewSelect().Model((*models.File)(nil)).Column("id", "filepath").
		Where("filesize_bytes = ?", size).
		Where("NOT EXISTS (SELECT 1 FROM file_tracks WHERE file_tracks.file_id = f.id)").
		Order("id")
	if len(exclude) > 0 {
		q = q.Where("id NOT IN (?)", bun.List(exclude))
	}
	if ids := user.GetAccessibleLibraryIDs(); ids != nil {
		if len(ids) == 0 {
			return nil, nil
		}
		q = q.Where("library_id IN (?)", bun.List(ids))
	}
	var candidates []struct {
		ID       int    `bun:"id"`
		Filepath string `bun:"filepath"`
	}
	if err := q.Scan(ctx, &candidates); err != nil {
		return nil, errors.WithStack(err)
	}
	// An audiobook File's Tracks are compared one by one, each naming its
	// File.
	tq := db.NewSelect().Model((*models.FileTrack)(nil)).ColumnExpr("ft.file_id AS id, ft.filepath").
		Where("ft.filesize_bytes = ?", size).
		Order("ft.file_id", "ft.sort_order")
	if len(exclude) > 0 {
		tq = tq.Where("ft.file_id NOT IN (?)", bun.List(exclude))
	}
	if ids := user.GetAccessibleLibraryIDs(); ids != nil {
		tq = tq.Where("ft.library_id IN (?)", bun.List(ids))
	}
	var tracks []struct {
		ID       int    `bun:"id"`
		Filepath string `bun:"filepath"`
	}
	if err := tq.Scan(ctx, &tracks); err != nil {
		return nil, errors.WithStack(err)
	}
	candidates = append(candidates, tracks...)
	var found []int
	for _, c := range candidates {
		if ctx.Err() != nil {
			return nil, errors.WithStack(ctx.Err())
		}
		if slices.Contains(found, c.ID) {
			continue
		}
		got, err := hashFile(c.Filepath)
		if err != nil {
			// Gone or unreadable: not a copy anyone can see.
			logger.FromContext(ctx).Warn("failed to read a library file to compare an upload with", logger.Data{"path": c.Filepath, "error": err.Error()})
			continue
		}
		if got == sum {
			found = append(found, c.ID)
		}
	}
	slices.Sort(found)
	return found, nil
}

// bookPlace is where files added to an existing Book go: its own folder,
// or beside its files when it has none, and the Library path that holds it.
type bookPlace struct {
	dir      string
	ownDir   bool
	pathID   int
	rootPath string
}

// placeOf is where files added to book go.
func placeOf(book *models.Book) (bookPlace, error) {
	var mainPath string
	inOwnDir := false
	for _, f := range book.Files {
		if mainPath == "" && f.FileRole != models.FileRoleSupplement {
			mainPath = f.Filepath
		}
		if fileutils.PathInside(f.Filepath, book.Filepath) && f.Filepath != book.Filepath {
			inOwnDir = true
		}
	}
	if mainPath == "" && len(book.Files) > 0 {
		mainPath = book.Files[0].Filepath
	}
	place := bookPlace{dir: book.Filepath, ownDir: true}
	if !inOwnDir {
		if mainPath == "" {
			return bookPlace{}, errors.Errorf("book %d has no files", book.ID)
		}
		place = bookPlace{dir: filepath.Dir(mainPath)}
	}
	if info, err := os.Stat(place.dir); err != nil || !info.IsDir() {
		return bookPlace{}, &addError{reason: "Shisho can't find this book's folder."}
	}
	if book.Library != nil {
		for _, p := range book.Library.LibraryPaths {
			if fileutils.PathInside(place.dir, p.Filepath) && (place.rootPath == "" || len(p.Filepath) > len(place.rootPath)) {
				place.pathID, place.rootPath = p.ID, p.Filepath
			}
		}
	}
	return place, nil
}

// libraryPathOf is the Library path holding book, else its Library's
// first.
func libraryPathOf(book *models.Book) *int {
	if place, err := placeOf(book); err == nil && place.pathID != 0 {
		return &place.pathID
	}
	if book.Library != nil && len(book.Library.LibraryPaths) > 0 {
		return &book.Library.LibraryPaths[0].ID
	}
	return nil
}
