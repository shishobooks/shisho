package bookmatch_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/shishobooks/shisho/pkg/bookmatch"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

type findFixture struct {
	t       *testing.T
	ctx     context.Context
	db      *bun.DB
	library *models.Library
	author  *models.Person
}

func newFindFixture(t *testing.T) *findFixture {
	t.Helper()
	f := &findFixture{t: t, ctx: context.Background(), db: testdb.New(t)}
	f.library = &models.Library{Name: "Library", CoverAspectRatio: "book"}
	_, err := f.db.NewInsert().Model(f.library).Exec(f.ctx)
	require.NoError(t, err)
	f.author = &models.Person{LibraryID: f.library.ID, Name: "Jane Doe", SortName: "Doe, Jane"}
	_, err = f.db.NewInsert().Model(f.author).Exec(f.ctx)
	require.NoError(t, err)
	return f
}

// addBook adds a Book by Jane Doe with a File of each of fileNames, the
// first of them a main File and the rest supplements.
func (f *findFixture) addBook(title, subtitle string, fileNames ...string) int {
	f.t.Helper()
	book := &models.Book{
		LibraryID:       f.library.ID,
		Title:           title,
		TitleSource:     models.DataSourceManual,
		SortTitle:       title,
		SortTitleSource: models.DataSourceManual,
		AuthorSource:    models.DataSourceManual,
		Filepath:        "/library/" + title,
	}
	if subtitle != "" {
		book.Subtitle = &subtitle
	}
	_, err := f.db.NewInsert().Model(book).Exec(f.ctx)
	require.NoError(f.t, err)
	_, err = f.db.NewInsert().Model(&models.Author{BookID: book.ID, PersonID: f.author.ID, SortOrder: 1}).Exec(f.ctx)
	require.NoError(f.t, err)
	for i, name := range fileNames {
		role := models.FileRoleMain
		if i > 0 {
			role = models.FileRoleSupplement
		}
		file := &models.File{
			LibraryID:     f.library.ID,
			BookID:        book.ID,
			FileType:      models.FileTypeEPUB,
			FileRole:      role,
			Filepath:      fmt.Sprintf("%s/%d.epub", book.Filepath, i),
			FilesizeBytes: 1,
			Name:          &name,
		}
		_, err := f.db.NewInsert().Model(file).Exec(f.ctx)
		require.NoError(f.t, err)
	}
	return book.ID
}

func (f *findFixture) find(title string) []int {
	f.t.Helper()
	key := bookmatch.Prepare(bookmatch.Identity{Title: title, Authors: []string{"Jane Doe"}})
	found, err := bookmatch.Find(f.ctx, f.db, nil, []bookmatch.Key{key})
	require.NoError(f.t, err)
	return found[0].BookIDs
}

// A Book whose title was edited by hand still matches by the title its main
// File's metadata gave, and ranks as exact on it.
func TestFind_MatchesByMainFileTitle(t *testing.T) {
	t.Parallel()
	f := newFindFixture(t)

	partial := f.addBook("Ember Lane", "Special Edition", "Ember Lane: Special Edition")
	edited := f.addBook("Ember Lane, Hand Edited", "", "Ember Lane")
	f.addBook("Unrelated", "")

	assert.Equal(t, []int{edited, partial}, f.find("Ember Lane"), "the exact file title ranks before the partial Book title")
}

// A supplement's name is not the Book's title.
func TestFind_IgnoresSupplementTitle(t *testing.T) {
	t.Parallel()
	f := newFindFixture(t)

	f.addBook("Ember Lane, Hand Edited", "", "Ember Lane, Hand Edited", "Ember Lane")

	assert.Empty(t, f.find("Ember Lane"))
}

// A main File's title without a subtitle has its Book's, so it doesn't
// match a record of another volume.
func TestFind_MainFileTitleKeepsBookSubtitle(t *testing.T) {
	t.Parallel()
	f := newFindFixture(t)

	two := f.addBook("One Piece, Hand Edited", "Vol. 2", "One Piece")

	assert.Empty(t, f.find("One Piece (Vol. 3)"))
	assert.Equal(t, []int{two}, f.find("One Piece (Vol. 2)"))
	assert.Equal(t, []int{two}, f.find("One Piece"))
}
