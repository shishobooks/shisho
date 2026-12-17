package books

import (
	"context"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/sortspec"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

func seedLibrary(t *testing.T, db *bun.DB, name string) *models.Library {
	t.Helper()
	l := &models.Library{
		Name:             name,
		CoverAspectRatio: "book",
	}
	_, err := db.NewInsert().Model(l).Exec(context.Background())
	require.NoError(t, err)
	return l
}

func seedBook(t *testing.T, db *bun.DB, lib *models.Library, title, sortTitle string, createdAt time.Time) *models.Book {
	t.Helper()
	b := &models.Book{
		LibraryID:       lib.ID,
		Title:           title,
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       sortTitle,
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        "/test/" + title + ".epub",
		CreatedAt:       createdAt,
	}
	_, err := db.NewInsert().Model(b).Exec(context.Background())
	require.NoError(t, err)
	return b
}

// TestListBooks_SortByTitleAsc confirms an explicit Sort overrides the
// service's builtin default (date_added:desc) and orders by title.
func TestListBooks_SortByTitleAsc(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db, appsettings.NewService(db))
	lib := seedLibrary(t, db, "Books")

	now := time.Now()
	// Titles intentionally in non-alphabetic insertion order.
	cheese := seedBook(t, db, lib, "Cheese", "Cheese", now.Add(-2*time.Hour))
	apple := seedBook(t, db, lib, "Apple", "Apple", now.Add(-time.Hour))
	banana := seedBook(t, db, lib, "Banana", "Banana", now)

	got, _, err := svc.ListBooksWithTotal(context.Background(), ListBooksOptions{
		LibraryID: &lib.ID,
		Sort:      []sortspec.SortLevel{{Field: sortspec.FieldTitle, Direction: sortspec.DirAsc}},
	})
	require.NoError(t, err)
	require.Len(t, got, 3)
	assert.Equal(t, apple.ID, got[0].ID)
	assert.Equal(t, banana.ID, got[1].ID)
	assert.Equal(t, cheese.ID, got[2].ID)
}

func TestListBooks_SortByPrimarySeriesPlacesOmnibusesAfterSingles(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db, appsettings.NewService(db))
	lib := seedLibrary(t, db, "Books")
	ctx := context.Background()
	now := time.Now()

	seriesRecord := &models.Series{
		LibraryID:      lib.ID,
		Name:           "Saga",
		NameSource:     models.DataSourceManual,
		SortName:       "Saga",
		SortNameSource: models.DataSourceManual,
	}
	_, err := db.NewInsert().Model(seriesRecord).Exec(ctx)
	require.NoError(t, err)

	single := seedBook(t, db, lib, "Single Two", "Single Two", now)
	omnibus := seedBook(t, db, lib, "Omnibus One to Three", "Omnibus One to Three", now)
	_, err = db.NewInsert().Model(&models.BookSeries{
		BookID: single.ID, SeriesID: seriesRecord.ID, SeriesNumber: float64Pointer(2), SortOrder: 1,
	}).Exec(ctx)
	require.NoError(t, err)
	_, err = db.NewInsert().Model(&models.BookSeries{
		BookID: omnibus.ID, SeriesID: seriesRecord.ID, SeriesNumber: float64Pointer(1),
		SeriesNumberEnd: float64Pointer(3), SortOrder: 1,
	}).Exec(ctx)
	require.NoError(t, err)

	got, _, err := svc.ListBooksWithTotal(ctx, ListBooksOptions{
		LibraryID: &lib.ID,
		Sort:      []sortspec.SortLevel{{Field: sortspec.FieldSeries, Direction: sortspec.DirAsc}},
	})
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, single.ID, got[0].ID)
	assert.Equal(t, omnibus.ID, got[1].ID)
}

// TestListBooks_SortByDateAddedDesc confirms the primary use case for the
// frontend's builtin default.
func TestListBooks_SortByDateAddedDesc(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db, appsettings.NewService(db))
	lib := seedLibrary(t, db, "Books")

	now := time.Now()
	oldest := seedBook(t, db, lib, "Oldest", "Oldest", now.Add(-3*time.Hour))
	middle := seedBook(t, db, lib, "Middle", "Middle", now.Add(-time.Hour))
	newest := seedBook(t, db, lib, "Newest", "Newest", now)

	got, _, err := svc.ListBooksWithTotal(context.Background(), ListBooksOptions{
		LibraryID: &lib.ID,
		Sort:      []sortspec.SortLevel{{Field: sortspec.FieldDateAdded, Direction: sortspec.DirDesc}},
	})
	require.NoError(t, err)
	require.Len(t, got, 3)
	assert.Equal(t, newest.ID, got[0].ID)
	assert.Equal(t, middle.ID, got[1].ID)
	assert.Equal(t, oldest.ID, got[2].ID)
}

// TestListBooks_SortByTiesFallsBackToID confirms a stable tiebreaker
// when the user-specified sort levels all have ties. Without a final
// `b.id ASC`, SQLite's order for tied rows is unspecified and can
// break pagination.
func TestListBooks_SortByTiesFallsBackToID(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db, appsettings.NewService(db))
	lib := seedLibrary(t, db, "Books")

	// Seed 3 books with identical created_at — every user-specified
	// level (date_added) is tied across them.
	now := time.Now().UTC().Truncate(time.Microsecond)
	b1 := seedBook(t, db, lib, "B1", "B1", now)
	b2 := seedBook(t, db, lib, "B2", "B2", now)
	b3 := seedBook(t, db, lib, "B3", "B3", now)

	got, _, err := svc.ListBooksWithTotal(context.Background(), ListBooksOptions{
		LibraryID: &lib.ID,
		Sort: []sortspec.SortLevel{
			{Field: sortspec.FieldDateAdded, Direction: sortspec.DirDesc},
		},
	})
	require.NoError(t, err)
	require.Len(t, got, 3)

	// With the tiebreaker, insertion order (lowest id first) is the
	// deterministic fallback.
	assert.Equal(t, b1.ID, got[0].ID)
	assert.Equal(t, b2.ID, got[1].ID)
	assert.Equal(t, b3.ID, got[2].ID)
}

// TestListBooks_NilSortUsesBuiltinDefault confirms callers that pass no
// explicit sort (e.g., the /books REST handler when no ?sort= is set)
// inherit sortspec.BuiltinDefault — currently "date_added DESC".
//
// Pushing the builtin default into the service keeps all surfaces (the
// React gallery, OPDS, eReader browser, and third-party REST consumers)
// aligned on the same "newest first" fallback unless the caller or the
// user has asked for something else.
func TestListBooks_NilSortUsesBuiltinDefault(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db, appsettings.NewService(db))
	lib := seedLibrary(t, db, "Books")

	// "Cheese" is newer than "Apple" — sort_title ASC would surface
	// Apple first, date_added DESC surfaces Cheese first. Picking
	// non-alphabetic-vs-chronological titles makes the assertion
	// unambiguous.
	now := time.Now()
	cheese := seedBook(t, db, lib, "Cheese", "Cheese", now)
	apple := seedBook(t, db, lib, "Apple", "Apple", now.Add(-time.Hour))

	got, _, err := svc.ListBooksWithTotal(context.Background(), ListBooksOptions{
		LibraryID: &lib.ID,
		Sort:      nil,
	})
	require.NoError(t, err)
	require.Len(t, got, 2)
	// Builtin default is date_added DESC → newer (Cheese) before older (Apple).
	assert.Equal(t, cheese.ID, got[0].ID)
	assert.Equal(t, apple.ID, got[1].ID)
}

// A title sort reads the numbers in sort titles by value, so v2 comes before
// v10, and a sort title stored padded, as "Saga v001", sorts with unpadded
// ones.
func TestListBooks_SortByTitleReadsNumbersByValue(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db, appsettings.NewService(db))
	lib := seedLibrary(t, db, "Books")
	now := time.Now()
	v10 := seedBook(t, db, lib, "Saga v10", "Saga v10", now)
	v2 := seedBook(t, db, lib, "Saga v2", "Saga v2", now)
	v1 := seedBook(t, db, lib, "Saga v001", "Saga v001", now)

	ids := func(books []*models.Book) []int {
		out := make([]int, len(books))
		for i, b := range books {
			out[i] = b.ID
		}
		return out
	}
	got, _, err := svc.ListBooksWithTotal(context.Background(), ListBooksOptions{
		LibraryID: &lib.ID,
		Sort:      []sortspec.SortLevel{{Field: sortspec.FieldTitle, Direction: sortspec.DirAsc}},
	})
	require.NoError(t, err)
	assert.Equal(t, []int{v1.ID, v2.ID, v10.ID}, ids(got))

	got, _, err = svc.ListBooksWithTotal(context.Background(), ListBooksOptions{
		LibraryID: &lib.ID,
		Sort:      []sortspec.SortLevel{{Field: sortspec.FieldTitle, Direction: sortspec.DirDesc}},
	})
	require.NoError(t, err)
	assert.Equal(t, []int{v10.ID, v2.ID, v1.ID}, ids(got))

	// A series' page breaks ties in position by title the same way.
	series := &models.Series{LibraryID: lib.ID, Name: "Saga", NameSource: models.DataSourceManual, SortName: "Saga", SortNameSource: models.DataSourceManual}
	_, err = db.NewInsert().Model(series).Exec(context.Background())
	require.NoError(t, err)
	for _, b := range []*models.Book{v10, v2, v1} {
		_, err = db.NewInsert().Model(&models.BookSeries{BookID: b.ID, SeriesID: series.ID, SortOrder: 1}).Exec(context.Background())
		require.NoError(t, err)
	}
	got, _, err = svc.ListBooksWithTotal(context.Background(), ListBooksOptions{LibraryID: &lib.ID, SeriesID: &series.ID})
	require.NoError(t, err)
	assert.Equal(t, []int{v1.ID, v2.ID, v10.ID}, ids(got))
}
