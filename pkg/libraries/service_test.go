package libraries

import (
	"context"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// seedLibraryWithContent creates a library with one book, one file, one series,
// one person, one genre, one tag, one publisher, and corresponding FTS entries. Returns the
// library ID and the seeded entity IDs for assertions.
type seededIDs struct {
	LibraryID   int
	BookID      int
	FileID      int
	SeriesID    int
	PersonID    int
	GenreID     int
	TagID       int
	PublisherID int
}

func seedLibraryWithContent(ctx context.Context, t *testing.T, db *bun.DB, name string) seededIDs {
	t.Helper()

	library := &models.Library{
		Name:             name,
		CoverAspectRatio: "book",
	}
	_, err := db.NewInsert().Model(library).Returning("*").Exec(ctx)
	require.NoError(t, err)

	book := &models.Book{
		LibraryID:       library.ID,
		Title:           "Seeded Book",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Seeded Book",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        "/tmp/seeded",
	}
	_, err = db.NewInsert().Model(book).Returning("*").Exec(ctx)
	require.NoError(t, err)

	file := &models.File{
		LibraryID:     library.ID,
		BookID:        book.ID,
		Filepath:      "/tmp/seeded/book.epub",
		FileType:      "epub",
		FilesizeBytes: 1,
	}
	_, err = db.NewInsert().Model(file).Returning("*").Exec(ctx)
	require.NoError(t, err)

	series := &models.Series{
		LibraryID:      library.ID,
		Name:           "Seeded Series",
		NameSource:     models.DataSourceFilepath,
		SortName:       "Seeded Series",
		SortNameSource: models.DataSourceFilepath,
	}
	_, err = db.NewInsert().Model(series).Returning("*").Exec(ctx)
	require.NoError(t, err)

	person := &models.Person{
		LibraryID: library.ID,
		Name:      "Seeded Person",
		SortName:  "Person, Seeded",
	}
	_, err = db.NewInsert().Model(person).Returning("*").Exec(ctx)
	require.NoError(t, err)

	genre := &models.Genre{
		LibraryID: library.ID,
		Name:      "Seeded Genre",
	}
	_, err = db.NewInsert().Model(genre).Returning("*").Exec(ctx)
	require.NoError(t, err)

	tag := &models.Tag{
		LibraryID: library.ID,
		Name:      "Seeded Tag",
	}
	_, err = db.NewInsert().Model(tag).Returning("*").Exec(ctx)
	require.NoError(t, err)

	publisher := &models.Publisher{
		LibraryID: library.ID,
		Name:      "Seeded Publisher",
	}
	_, err = db.NewInsert().Model(publisher).Returning("*").Exec(ctx)
	require.NoError(t, err)

	// Seed minimal FTS rows directly (Index* methods have relation loading
	// requirements that are overkill for this test's needs).
	_, err = db.ExecContext(ctx,
		`INSERT INTO books_fts (rowid, book_id, library_id, title, filepath, subtitle, authors, filenames, narrators, series_names)
		 VALUES (?, ?, ?, ?, ?, '', '', '', '', '')`,
		book.ID, book.ID, library.ID, book.Title, book.Filepath)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx,
		`INSERT INTO series_fts (rowid, series_id, library_id, name, description, book_titles, book_authors)
		 VALUES (?, ?, ?, ?, '', '', '')`,
		series.ID, series.ID, library.ID, series.Name)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx,
		`INSERT INTO persons_fts (rowid, person_id, library_id, name, sort_name) VALUES (?, ?, ?, ?, ?)`,
		person.ID, person.ID, library.ID, person.Name, person.SortName)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx,
		`INSERT INTO genres_fts (rowid, genre_id, library_id, name) VALUES (?, ?, ?, ?)`,
		genre.ID, genre.ID, library.ID, genre.Name)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx,
		`INSERT INTO tags_fts (rowid, tag_id, library_id, name) VALUES (?, ?, ?, ?)`,
		tag.ID, tag.ID, library.ID, tag.Name)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx,
		`INSERT INTO publishers_fts (rowid, publisher_id, library_id, name) VALUES (?, ?, ?, ?)`,
		publisher.ID, publisher.ID, library.ID, publisher.Name)
	require.NoError(t, err)

	return seededIDs{
		LibraryID:   library.ID,
		BookID:      book.ID,
		FileID:      file.ID,
		SeriesID:    series.ID,
		PersonID:    person.ID,
		GenreID:     genre.ID,
		TagID:       tag.ID,
		PublisherID: publisher.ID,
	}
}

func TestDeleteLibrary_RemovesRowAndCascades(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	seeded := seedLibraryWithContent(ctx, t, db, "Test Library")

	err := svc.DeleteLibrary(ctx, seeded.LibraryID)
	require.NoError(t, err)

	// Library row removed.
	libCount, err := db.NewSelect().Model((*models.Library)(nil)).Where("id = ?", seeded.LibraryID).Count(ctx)
	require.NoError(t, err)
	assert.Zero(t, libCount, "library row should be gone")

	// CASCADE removed children.
	for name, count := range map[string]func() (int64, error){
		"books": func() (int64, error) {
			return db.NewSelect().Model((*models.Book)(nil)).Where("library_id = ?", seeded.LibraryID).Count(ctx)
		},
		"files": func() (int64, error) {
			return db.NewSelect().Model((*models.File)(nil)).Where("library_id = ?", seeded.LibraryID).Count(ctx)
		},
		"series": func() (int64, error) {
			return db.NewSelect().Model((*models.Series)(nil)).Where("library_id = ?", seeded.LibraryID).Count(ctx)
		},
		"persons": func() (int64, error) {
			return db.NewSelect().Model((*models.Person)(nil)).Where("library_id = ?", seeded.LibraryID).Count(ctx)
		},
		"genres": func() (int64, error) {
			return db.NewSelect().Model((*models.Genre)(nil)).Where("library_id = ?", seeded.LibraryID).Count(ctx)
		},
		"tags": func() (int64, error) {
			return db.NewSelect().Model((*models.Tag)(nil)).Where("library_id = ?", seeded.LibraryID).Count(ctx)
		},
	} {
		n, err := count()
		require.NoError(t, err, name)
		assert.Zero(t, n, "%s rows should be cascaded", name)
	}
}

// files.library_id cascades on its own, so deleting a library removes a file
// that sits in it even when the file's Book lives in another library.
func TestDeleteLibrary_CascadesFilesThroughLibraryID(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	doomed := seedLibraryWithContent(ctx, t, db, "Doomed")
	kept := seedLibraryWithContent(ctx, t, db, "Kept")
	var strayID int
	require.NoError(t, db.NewRaw(
		`INSERT INTO files (library_id, book_id, filepath, file_type) VALUES (?, ?, '/doomed/stray.epub', 'epub') RETURNING id`,
		doomed.LibraryID, kept.BookID,
	).Scan(ctx, &strayID))

	require.NoError(t, svc.DeleteLibrary(ctx, doomed.LibraryID))

	var remaining []int
	require.NoError(t, db.NewRaw("SELECT id FROM files WHERE book_id = ? ORDER BY id", kept.BookID).Scan(ctx, &remaining))
	assert.Equal(t, []int{kept.FileID}, remaining, "the stray file goes with its library; the Kept file stays")
}

func TestDeleteLibrary_PurgesFTS(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	seeded := seedLibraryWithContent(ctx, t, db, "FTS Library")

	err := svc.DeleteLibrary(ctx, seeded.LibraryID)
	require.NoError(t, err)

	for _, table := range []string{"books_fts", "series_fts", "persons_fts", "genres_fts", "tags_fts", "publishers_fts"} {
		var count int
		err := db.NewSelect().TableExpr(table).ColumnExpr("COUNT(*)").Where("library_id = ?", seeded.LibraryID).Scan(ctx, &count)
		require.NoError(t, err, table)
		assert.Zero(t, count, "%s rows for deleted library should be purged", table)
	}
}

func TestDeleteLibrary_CancelsActiveJobs(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	// Target library.
	lib := &models.Library{Name: "Target", CoverAspectRatio: "book"}
	_, err := db.NewInsert().Model(lib).Returning("*").Exec(ctx)
	require.NoError(t, err)

	// Second library whose jobs should not be touched.
	other := &models.Library{Name: "Other", CoverAspectRatio: "book"}
	_, err = db.NewInsert().Model(other).Returning("*").Exec(ctx)
	require.NoError(t, err)

	insertJob := func(status string, libraryID *int) int {
		j := &models.Job{
			Type:      models.JobTypeScan,
			Status:    status,
			LibraryID: libraryID,
			Data:      "{}",
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
		_, err := db.NewInsert().Model(j).Returning("*").Exec(ctx)
		require.NoError(t, err)
		return j.ID
	}

	pendingID := insertJob(models.JobStatusPending, &lib.ID)
	runningID := insertJob(models.JobStatusInProgress, &lib.ID)
	completedID := insertJob(models.JobStatusCompleted, &lib.ID)
	otherLibraryJobID := insertJob(models.JobStatusPending, &other.ID)
	globalJobID := insertJob(models.JobStatusPending, nil)

	err = svc.DeleteLibrary(ctx, lib.ID)
	require.NoError(t, err)

	loadStatus := func(id int) string {
		var j models.Job
		err := db.NewSelect().Model(&j).Where("id = ?", id).Scan(ctx)
		require.NoError(t, err)
		return j.Status
	}

	assert.Equal(t, models.JobStatusFailed, loadStatus(pendingID), "pending job for deleted library should be failed")
	assert.Equal(t, models.JobStatusFailed, loadStatus(runningID), "running job for deleted library should be failed")
	assert.Equal(t, models.JobStatusCompleted, loadStatus(completedID), "completed job must not change")
	assert.Equal(t, models.JobStatusPending, loadStatus(otherLibraryJobID), "other library's job must not change")
	assert.Equal(t, models.JobStatusPending, loadStatus(globalJobID), "global job (no library_id) must not change")
}

func TestDeleteLibrary_NotFound(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	err := svc.DeleteLibrary(ctx, 99999)
	require.Error(t, err)

	var codeErr *errcodes.Error
	require.ErrorAs(t, err, &codeErr, "error must wrap errcodes.Error, got %T: %v", err, err)
	assert.Equal(t, "not_found", codeErr.Code)
}

func TestDeleteLibrary_Atomicity(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	seeded := seedLibraryWithContent(ctx, t, db, "Atomic")

	// Cancel the context before calling DeleteLibrary so the transaction
	// rolls back partway through. This exercises the single-transaction
	// guarantee: if any step fails, nothing commits.
	cancelledCtx, cancel := context.WithCancel(ctx)
	cancel()

	err := svc.DeleteLibrary(cancelledCtx, seeded.LibraryID)
	require.Error(t, err, "cancelled context should fail the delete")

	// Library row must still exist.
	libCount, err := db.NewSelect().Model((*models.Library)(nil)).Where("id = ?", seeded.LibraryID).Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(1), libCount, "library row should survive a failed transaction")

	// Books must still exist (CASCADE didn't run).
	bookCount, err := db.NewSelect().Model((*models.Book)(nil)).Where("library_id = ?", seeded.LibraryID).Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(1), bookCount, "book row should survive a failed transaction")

	// FTS entries must still exist.
	var ftsCount int
	err = db.NewSelect().TableExpr("books_fts").ColumnExpr("COUNT(*)").Where("library_id = ?", seeded.LibraryID).Scan(ctx, &ftsCount)
	require.NoError(t, err)
	assert.Equal(t, 1, ftsCount, "FTS entry should survive a failed transaction")
}

// Bun writes a zero time.Time instead of omitting the column, so the
// library_paths DEFAULT CURRENT_TIMESTAMP never applies. Both the create and
// update paths must set every path's timestamps themselves.
func TestCreateLibrary_SetsLibraryPathTimestamps(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	library := &models.Library{
		Name:             "Test Library",
		CoverAspectRatio: "book",
		LibraryPaths:     []*models.LibraryPath{{Filepath: "/tmp/create-path"}},
	}
	require.NoError(t, svc.CreateLibrary(ctx, library))

	var paths []*models.LibraryPath
	require.NoError(t, db.NewSelect().Model(&paths).Where("library_id = ?", library.ID).Scan(ctx))
	require.Len(t, paths, 1)
	assert.WithinDuration(t, time.Now(), paths[0].CreatedAt, time.Minute)
	assert.WithinDuration(t, time.Now(), paths[0].UpdatedAt, time.Minute)
}

func TestUpdateLibrary_SetsLibraryPathTimestamps(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	library := &models.Library{
		Name:             "Test Library",
		CoverAspectRatio: "book",
		LibraryPaths:     []*models.LibraryPath{{Filepath: "/tmp/original-path"}},
	}
	require.NoError(t, svc.CreateLibrary(ctx, library))

	library.LibraryPaths = []*models.LibraryPath{{Filepath: "/tmp/replacement-path"}}
	require.NoError(t, svc.UpdateLibrary(ctx, library, UpdateLibraryOptions{UpdateLibraryPaths: true}))

	var paths []*models.LibraryPath
	require.NoError(t, db.NewSelect().Model(&paths).Where("library_id = ?", library.ID).Scan(ctx))
	require.Len(t, paths, 1)
	assert.Equal(t, "/tmp/replacement-path", paths[0].Filepath)
	assert.WithinDuration(t, time.Now(), paths[0].CreatedAt, time.Minute)
	assert.WithinDuration(t, time.Now(), paths[0].UpdatedAt, time.Minute)
}

// Library paths are stored cleaned, so every comparison against a file's
// directory matches, and entering a path twice stores it once.
func TestCreateLibrary_CleansLibraryPaths(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	library := &models.Library{
		Name:             "Test Library",
		CoverAspectRatio: "book",
		LibraryPaths: []*models.LibraryPath{
			{Filepath: "/tmp/books/"},
			{Filepath: "/tmp/books"},
			{Filepath: "/tmp/audio//sub/../"},
		},
	}
	require.NoError(t, svc.CreateLibrary(ctx, library))

	assert.Equal(t, []string{"/tmp/audio", "/tmp/books"}, storedLibraryPaths(t, db, library.ID))
}

func TestUpdateLibrary_CleansLibraryPaths(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	library := &models.Library{
		Name:             "Test Library",
		CoverAspectRatio: "book",
		LibraryPaths:     []*models.LibraryPath{{Filepath: "/tmp/original"}},
	}
	require.NoError(t, svc.CreateLibrary(ctx, library))

	library.LibraryPaths = []*models.LibraryPath{{Filepath: "/tmp/replacement/"}, {Filepath: "/tmp/replacement"}}
	require.NoError(t, svc.UpdateLibrary(ctx, library, UpdateLibraryOptions{UpdateLibraryPaths: true}))

	assert.Equal(t, []string{"/tmp/replacement"}, storedLibraryPaths(t, db, library.ID))
}

// A path kept through an update keeps its row, so what points at it, like
// an Upload's destination, still does.
func TestUpdateLibrary_KeepsPathsThatStay(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	library := &models.Library{
		Name:             "Test Library",
		CoverAspectRatio: "book",
		LibraryPaths:     []*models.LibraryPath{{Filepath: "/tmp/kept"}, {Filepath: "/tmp/dropped"}},
	}
	require.NoError(t, svc.CreateLibrary(ctx, library))
	var before []*models.LibraryPath
	require.NoError(t, db.NewSelect().Model(&before).Where("library_id = ? AND filepath = ?", library.ID, "/tmp/kept").Scan(ctx))
	require.Len(t, before, 1)

	library.LibraryPaths = []*models.LibraryPath{{Filepath: "/tmp/kept/"}, {Filepath: "/tmp/added"}}
	require.NoError(t, svc.UpdateLibrary(ctx, library, UpdateLibraryOptions{UpdateLibraryPaths: true}))

	var after []*models.LibraryPath
	require.NoError(t, db.NewSelect().Model(&after).Where("library_id = ?", library.ID).Order("filepath").Scan(ctx))
	require.Len(t, after, 2)
	assert.Equal(t, "/tmp/added", after[0].Filepath)
	assert.Equal(t, "/tmp/kept", after[1].Filepath)
	assert.Equal(t, before[0].ID, after[1].ID)
	assert.Equal(t, before[0].CreatedAt.Unix(), after[1].CreatedAt.Unix())
	ids := []int{}
	for _, path := range library.LibraryPaths {
		ids = append(ids, path.ID)
	}
	assert.ElementsMatch(t, []int{after[0].ID, after[1].ID}, ids, "the library holds the stored rows")
}

// A non-nil empty LibraryIDs means the caller reaches no library, so the
// list is empty. Only a nil filter lists every library.
func TestListLibraries_EmptyLibraryIDsListsNothing(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	for _, name := range []string{"Alpha", "Beta"} {
		require.NoError(t, svc.CreateLibrary(t.Context(), &models.Library{
			Name:             name,
			CoverAspectRatio: models.CoverAspectRatioBook,
			LibraryPaths:     []*models.LibraryPath{{Filepath: t.TempDir()}},
		}))
	}

	none, total, err := svc.ListLibrariesWithTotal(t.Context(), ListLibrariesOptions{LibraryIDs: []int{}})
	require.NoError(t, err)
	assert.Empty(t, none)
	assert.Equal(t, 0, total)

	none, err = svc.ListLibraries(t.Context(), ListLibrariesOptions{LibraryIDs: []int{}})
	require.NoError(t, err)
	assert.Empty(t, none)

	all, err := svc.ListLibraries(t.Context(), ListLibrariesOptions{})
	require.NoError(t, err)
	assert.Len(t, all, 2)
}

// WithoutPaths skips the library paths relation for callers that never
// return paths.
func TestListLibraries_WithoutPathsSkipsPaths(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db)
	require.NoError(t, svc.CreateLibrary(t.Context(), &models.Library{
		Name:             "Alpha",
		CoverAspectRatio: models.CoverAspectRatioBook,
		LibraryPaths:     []*models.LibraryPath{{Filepath: t.TempDir()}},
	}))

	libs, err := svc.ListLibraries(t.Context(), ListLibrariesOptions{WithoutPaths: true})
	require.NoError(t, err)
	require.Len(t, libs, 1)
	assert.Nil(t, libs[0].LibraryPaths)

	libs, err = svc.ListLibraries(t.Context(), ListLibrariesOptions{})
	require.NoError(t, err)
	require.Len(t, libs, 1)
	assert.Len(t, libs[0].LibraryPaths, 1)
}
