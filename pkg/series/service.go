package series

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/aliases"
	"github.com/shishobooks/shisho/pkg/database"
	"github.com/shishobooks/shisho/pkg/delivery"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/merge"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/orphanguard"
	"github.com/shishobooks/shisho/pkg/sortname"
	"github.com/shishobooks/shisho/pkg/sortspec"
	"github.com/uptrace/bun"
)

type RetrieveSeriesOptions struct {
	ID        *int
	Name      *string
	LibraryID *int
}

type ListSeriesOptions struct {
	Limit      *int
	Offset     *int
	LibraryID  *int
	LibraryIDs []int                // Filter by multiple library IDs (for access control)
	ListID     *int                 // Filter to series with a book on this list
	Search     *string              // FTS5 search query
	Sort       []sortspec.SortLevel // Defaults to name ascending
	// MainFileRules keeps only series with a book that has a main file one
	// of these rules delivers (delivery.BooksWithMainFiles), and counts only
	// those books. Nil means no filter; an empty list matches no series.
	MainFileRules []delivery.Rule

	includeTotal bool
}

// seriesSortFields are the sort fields the series list accepts.
var seriesSortFields = sortspec.ResourceFields{
	sortspec.FieldName:      "s.sort_name",
	sortspec.FieldBookCount: "(SELECT COUNT(*) FROM book_series bs WHERE bs.series_id = s.id)",
	sortspec.FieldDateAdded: "s.created_at",
}

var defaultSeriesSort = []sortspec.SortLevel{{Field: sortspec.FieldName, Direction: sortspec.DirAsc}}

type UpdateSeriesOptions struct {
	Columns []string
}

type Service struct {
	db *bun.DB
}

func NewService(db *bun.DB) *Service {
	return &Service{db}
}

func (svc *Service) CreateSeries(ctx context.Context, series *models.Series) error {
	now := time.Now()
	if series.CreatedAt.IsZero() {
		series.CreatedAt = now
	}
	series.UpdatedAt = series.CreatedAt

	// Generate sort name if not provided
	if series.SortName == "" {
		series.SortName = sortname.ForTitle(series.Name)
		series.SortNameSource = models.DataSourceFilepath // Auto-generated
	}
	// Ensure source is set if not already
	if series.SortNameSource == "" {
		series.SortNameSource = models.DataSourceFilepath
	}

	_, err := svc.db.
		NewInsert().
		Model(series).
		Returning("*").
		Exec(ctx)
	return errors.WithStack(err)
}

func (svc *Service) RetrieveSeries(ctx context.Context, opts RetrieveSeriesOptions) (*models.Series, error) {
	series := &models.Series{}

	q := svc.db.
		NewSelect().
		Model(series).
		Relation("Library")

	if opts.ID != nil {
		q = q.Where("s.id = ?", *opts.ID)
	}
	if opts.Name != nil && opts.LibraryID != nil {
		// Case-insensitive match
		q = q.Where("s.name = ? COLLATE NOCASE AND s.library_id = ?", *opts.Name, *opts.LibraryID)
	}

	err := q.Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errcodes.NotFound("Series")
		}
		return nil, errors.WithStack(err)
	}

	return series, nil
}

// RetrieveSeriesByID retrieves a series by its ID.
func (svc *Service) RetrieveSeriesByID(ctx context.Context, id int) (*models.Series, error) {
	return svc.RetrieveSeries(ctx, RetrieveSeriesOptions{ID: &id})
}

// FindOrCreateSeries finds an existing series or creates a new one (case-insensitive match).
func (svc *Service) FindOrCreateSeries(ctx context.Context, name string, libraryID int, nameSource string) (*models.Series, error) {
	// Pinned inside an import, so orphan cleanup doesn't delete it before
	// the import links it.
	return orphanguard.Resolve(ctx, orphanguard.Series, func() (*models.Series, error) {
		return svc.findOrCreateSeries(ctx, name, libraryID, nameSource)
	}, func(v *models.Series) int { return v.ID })
}

func (svc *Service) findOrCreateSeries(ctx context.Context, name string, libraryID int, nameSource string) (*models.Series, error) {
	// Normalize the name by trimming whitespace
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("series name cannot be empty")
	}

	series, err := svc.RetrieveSeries(ctx, RetrieveSeriesOptions{
		Name:      &name,
		LibraryID: &libraryID,
	})
	if err == nil {
		// Series exists, check if we should update the source
		if models.GetDataSourcePriority(nameSource) < models.GetDataSourcePriority(series.NameSource) {
			series.NameSource = nameSource
			err = svc.UpdateSeries(ctx, series, UpdateSeriesOptions{
				Columns: []string{"name_source"},
			})
			if err != nil {
				return nil, err
			}
		}
		return series, nil
	}
	if !errors.Is(err, errcodes.NotFound("Series")) {
		return nil, err
	}

	// Check aliases
	if resourceID, aliasErr := aliases.FindResourceIDByAlias(ctx, svc.db, aliases.SeriesConfig, name, libraryID); aliasErr == nil {
		s, retrieveErr := svc.RetrieveSeries(ctx, RetrieveSeriesOptions{ID: &resourceID})
		if retrieveErr != nil {
			return nil, retrieveErr
		}
		if models.GetDataSourcePriority(nameSource) < models.GetDataSourcePriority(s.NameSource) {
			s.NameSource = nameSource
			if updateErr := svc.UpdateSeries(ctx, s, UpdateSeriesOptions{Columns: []string{"name_source"}}); updateErr != nil {
				return nil, updateErr
			}
		}
		return s, nil
	}

	// Create new series
	series = &models.Series{
		LibraryID:      libraryID,
		Name:           name,
		NameSource:     nameSource,
		SortName:       sortname.ForTitle(name),
		SortNameSource: models.DataSourceFilepath,
	}
	// Another request may have created the same series between the lookup
	// and the insert; fetch that row instead.
	err = svc.CreateSeries(ctx, series)
	return database.RetrieveOnUniqueViolation(series, err, func() (*models.Series, error) {
		return svc.RetrieveSeries(ctx, RetrieveSeriesOptions{
			Name:      &name,
			LibraryID: &libraryID,
		})
	})
}

func (svc *Service) ListSeries(ctx context.Context, opts ListSeriesOptions) ([]*models.Series, error) {
	s, _, err := svc.listSeriesWithTotal(ctx, opts)
	return s, errors.WithStack(err)
}

func (svc *Service) ListSeriesWithTotal(ctx context.Context, opts ListSeriesOptions) ([]*models.Series, int, error) {
	opts.includeTotal = true
	return svc.listSeriesWithTotal(ctx, opts)
}

func (svc *Service) listSeriesWithTotal(ctx context.Context, opts ListSeriesOptions) ([]*models.Series, int, error) {
	var series []*models.Series
	var total int64
	var err error

	q := svc.db.
		NewSelect().
		Model(&series).
		Relation("Library").
		ColumnExpr("s.*")
	// The list and file type filters apply to the same book, and the count
	// counts only the books they match, so a series shown for a list counts
	// its books on the list with something to deliver.
	if opts.MainFileRules != nil || opts.ListID != nil {
		matching := svc.db.NewSelect().
			TableExpr("book_series AS mbs").
			Column("mbs.book_id").
			Where("mbs.series_id = s.id")
		if opts.MainFileRules != nil {
			matching = matching.Where("mbs.book_id IN (?)", delivery.BooksWithMainFiles(svc.db, opts.MainFileRules))
		}
		if opts.ListID != nil {
			matching = matching.Where("mbs.book_id IN (SELECT book_id FROM list_books WHERE list_id = ?)", *opts.ListID)
		}
		q = q.ColumnExpr("(SELECT COUNT(*) FROM (?)) AS book_count", matching).
			Where("EXISTS (?)", matching)
	} else {
		q = q.ColumnExpr("(SELECT COUNT(*) FROM book_series WHERE book_series.series_id = s.id) AS book_count")
	}

	if opts.LibraryID != nil {
		q = q.Where("s.library_id = ?", *opts.LibraryID)
	}
	if len(opts.LibraryIDs) > 0 {
		q = q.Where("s.library_id IN (?)", bun.List(opts.LibraryIDs))
	}
	// Search using FTS5
	if opts.Search != nil && *opts.Search != "" {
		ftsQuery := buildFTSPrefixQuery(*opts.Search)
		if ftsQuery != "" {
			q = q.Where("s.id IN (SELECT series_id FROM series_fts WHERE series_fts MATCH ?)", ftsQuery)
		}
	}
	sortLevels := opts.Sort
	if len(sortLevels) == 0 {
		sortLevels = defaultSeriesSort
	}
	for _, clause := range seriesSortFields.OrderClauses(sortLevels, "s.id") {
		q = q.OrderExpr(clause.Expression)
	}
	if opts.Limit != nil {
		q = q.Limit(int64(*opts.Limit))
	}
	if opts.Offset != nil {
		q = q.Offset(int64(*opts.Offset))
	}

	if opts.includeTotal {
		total, err = q.ScanAndCount(ctx)
	} else {
		err = q.Scan(ctx)
	}
	if err != nil {
		return nil, 0, errors.WithStack(err)
	}

	return series, int(total), nil
}

func (svc *Service) UpdateSeries(ctx context.Context, series *models.Series, opts UpdateSeriesOptions) error {
	if len(opts.Columns) == 0 {
		return nil
	}

	now := time.Now()
	series.UpdatedAt = now
	columns := append(opts.Columns, "updated_at")

	_, err := svc.db.
		NewUpdate().
		Model(series).
		Column(columns...).
		WherePK().
		Exec(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errcodes.NotFound("Series")
		}
		return errors.WithStack(err)
	}
	return nil
}

// DeleteSeries deletes a series. CASCADE on book_series.series_id removes
// the join rows. Returns the IDs of books that had a join row removed;
// callers should use these to recompute review state. The SELECT and DELETE
// run in a transaction so a concurrent insert into book_series cannot land
// between them — that row would be CASCADE-deleted but its book_id would
// be missing from the returned set.
//
// Every member book gets series_source = manual before the delete, whatever
// the prior source was and even when it stays in other series, the same
// state the Edit form leaves after removing the membership. The delete is a
// deliberate user action, so an ordinary Scan must not bring the series back
// from a sidecar or the file, while Refresh all metadata and Reset to file
// metadata still may (ADR 0006). Only this service path is supported.
func (svc *Service) DeleteSeries(ctx context.Context, seriesID int) ([]int, error) {
	var affectedBookIDs []int
	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		err := tx.NewSelect().
			Model((*models.BookSeries)(nil)).
			ColumnExpr("DISTINCT bs.book_id").
			Where("bs.series_id = ?", seriesID).
			Scan(ctx, &affectedBookIDs)
		if err != nil {
			return errors.WithStack(err)
		}

		_, err = tx.NewUpdate().
			Model((*models.Book)(nil)).
			Set("series_source = ?", models.DataSourceManual).
			Where("b.id IN (?)", tx.NewSelect().
				Model((*models.BookSeries)(nil)).
				Column("bs.book_id").
				Where("bs.series_id = ?", seriesID)).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		_, err = tx.NewDelete().
			Model((*models.Series)(nil)).
			Where("id = ?", seriesID).
			Exec(ctx)
		return errors.WithStack(err)
	})
	if err != nil {
		return nil, err
	}
	return affectedBookIDs, nil
}

// MergeSeries merges sourceSeries into targetSeries (moves all books,
// deletes source).
//
// A Series cannot be merged into itself. Where a Book is in both Series, the
// target's row stays and the source's is dropped, so the merge never violates
// ux_book_series_book_series. When the target's row has no number, it takes
// the source's number, end, and unit together, since a number group always
// comes from one place.
func (svc *Service) MergeSeries(ctx context.Context, targetID, sourceID int) error {
	if targetID == sourceID {
		return merge.SelfMergeError("series")
	}

	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		// For a Book in both Series, fill an unnumbered target row from the
		// source row before the source row goes.
		_, err := tx.NewRaw(`
			UPDATE book_series
			SET series_number = s.series_number,
				series_number_end = s.series_number_end,
				series_number_unit = s.series_number_unit
			FROM book_series AS s
			WHERE book_series.series_id = ?
			AND book_series.series_number IS NULL
			AND s.series_id = ?
			AND s.book_id = book_series.book_id
			AND s.series_number IS NOT NULL
		`, targetID, sourceID).Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		// Drop the source's rows for Books the target already holds.
		_, err = tx.NewDelete().
			Model((*models.BookSeries)(nil)).
			Where("bs.series_id = ?", sourceID).
			Where("EXISTS (SELECT 1 FROM book_series AS t WHERE t.series_id = ? AND t.book_id = bs.book_id)", targetID).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		// Move the remaining book_series rows from the source to the target.
		_, err = tx.NewUpdate().
			Model((*models.BookSeries)(nil)).
			Set("series_id = ?", targetID).
			Where("series_id = ?", sourceID).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		if err := aliases.TransferAliasesOnMerge(ctx, tx, aliases.SeriesConfig, sourceID, targetID); err != nil {
			return err
		}

		// Delete the source series
		_, err = tx.NewDelete().
			Model((*models.Series)(nil)).
			Where("id = ?", sourceID).
			Exec(ctx)
		return errors.WithStack(err)
	})
}

// GetSeriesBookCount returns the number of books in a series.
func (svc *Service) GetSeriesBookCount(ctx context.Context, seriesID int) (int, error) {
	count, err := svc.db.NewSelect().
		Model((*models.BookSeries)(nil)).
		Where("series_id = ?", seriesID).
		Count(ctx)
	return int(count), errors.WithStack(err)
}

// buildFTSPrefixQuery builds an FTS5 query for prefix/typeahead search.
// It sanitizes the input to prevent FTS5 injection and appends a wildcard.
func buildFTSPrefixQuery(input string) string {
	const maxQueryLength = 100

	// Trim and limit length
	input = strings.TrimSpace(input)
	if len(input) > maxQueryLength {
		input = input[:maxQueryLength]
	}
	if input == "" {
		return ""
	}

	// Escape double quotes (used for phrase matching in FTS5)
	input = strings.ReplaceAll(input, `"`, `""`)

	// Wrap in double quotes and add prefix wildcard: "query"*
	return `"` + input + `"*`
}
