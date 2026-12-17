package books

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A book's series memberships carry their series' highest number, range
// ends included, which its download name pads to.
func TestBookLoaders_LoadTheSeriesHighestNumber(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db, appsettings.NewService(db))
	lib := seedLibrary(t, db, "Books")
	ctx := context.Background()
	now := time.Now()

	saga := &models.Series{LibraryID: lib.ID, Name: "Saga", NameSource: models.DataSourceManual, SortName: "Saga", SortNameSource: models.DataSourceManual}
	_, err := db.NewInsert().Model(saga).Exec(ctx)
	require.NoError(t, err)
	other := &models.Series{LibraryID: lib.ID, Name: "Other", NameSource: models.DataSourceManual, SortName: "Other", SortNameSource: models.DataSourceManual}
	_, err = db.NewInsert().Model(other).Exec(ctx)
	require.NoError(t, err)

	first := seedBook(t, db, lib, "First", "First", now)
	omnibus := seedBook(t, db, lib, "Omnibus", "Omnibus", now)
	elsewhere := seedBook(t, db, lib, "Elsewhere", "Elsewhere", now)
	for _, bs := range []*models.BookSeries{
		{BookID: first.ID, SeriesID: saga.ID, SeriesNumber: float64Pointer(1), SortOrder: 1},
		{BookID: omnibus.ID, SeriesID: saga.ID, SeriesNumber: float64Pointer(10), SeriesNumberEnd: float64Pointer(12), SortOrder: 1},
		{BookID: elsewhere.ID, SeriesID: other.ID, SeriesNumber: float64Pointer(400), SortOrder: 1},
	} {
		_, err = db.NewInsert().Model(bs).Exec(ctx)
		require.NoError(t, err)
	}

	book, err := svc.RetrieveBook(ctx, RetrieveBookOptions{ID: &first.ID})
	require.NoError(t, err)
	require.Len(t, book.BookSeries, 1)
	require.NotNil(t, book.BookSeries[0].Series, "the series still loads")
	assert.Equal(t, "Saga", book.BookSeries[0].Series.Name)
	require.NotNil(t, book.BookSeries[0].SeriesHighestNumber)
	assert.InDelta(t, 12, *book.BookSeries[0].SeriesHighestNumber, 0)

	listed, _, err := svc.ListBooksWithTotal(ctx, ListBooksOptions{LibraryID: &lib.ID})
	require.NoError(t, err)
	require.Len(t, listed, 3)
	for _, b := range listed {
		require.Len(t, b.BookSeries, 1)
		require.NotNil(t, b.BookSeries[0].SeriesHighestNumber, b.Title)
		want := 12.0
		if b.ID == elsewhere.ID {
			want = 400
		}
		assert.InDelta(t, want, *b.BookSeries[0].SeriesHighestNumber, 0, b.Title)
	}
}

// The series' highest number comes from an index, not a walk of the
// series for every membership loaded: loading every volume of a series of
// thousands would otherwise walk it thousands of times.
func TestLoadBookSeries_ReadsTheHighestNumberFromAnIndex(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	ctx := context.Background()
	query := LoadBookSeries(db.NewSelect().Model((*models.BookSeries)(nil)).Where("bs.book_id = 1")).String()
	rows, err := db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+query)
	require.NoError(t, err)
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, notUsed int
		var detail string
		require.NoError(t, rows.Scan(&id, &parent, &notUsed, &detail))
		plan = append(plan, detail)
	}
	require.NoError(t, rows.Err())
	assert.Contains(t, strings.Join(plan, "\n"), "USING COVERING INDEX ix_book_series_series_id_highest_number")
}
