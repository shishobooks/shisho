package books

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/aliases"
	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/books/review"
	"github.com/shishobooks/shisho/pkg/covers"
	"github.com/shishobooks/shisho/pkg/database"
	"github.com/shishobooks/shisho/pkg/delivery"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/identifiers"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/orphanguard"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/shishobooks/shisho/pkg/search"
	"github.com/shishobooks/shisho/pkg/sidecar"
	"github.com/shishobooks/shisho/pkg/sortname"
	"github.com/shishobooks/shisho/pkg/sortspec"
	"github.com/shishobooks/shisho/pkg/sqliteconn"
	"github.com/uptrace/bun"
)

type RetrieveBookOptions struct {
	ID        *int
	Filepath  *string
	LibraryID *int
}

type ListBooksOptions struct {
	Limit          *int
	Offset         *int
	LibraryID      *int
	LibraryIDs     []int // Filter by multiple library IDs (for access control)
	SeriesID       *int
	PersonID       *int            // Filter to books authored by this person (joins through authors)
	FileTypes      []string        // Filter by file types (e.g., ["epub", "cbz"])
	MainFileRules  []delivery.Rule // Filter by main files these rules deliver (delivery.BooksWithMainFiles), ignoring supplements. Nil means no filter; an empty list matches no book.
	GenreIDs       []int           // Filter by genre IDs
	TagIDs         []int           // Filter by tag IDs
	Language       *string         // Filter by language tag (matches exact tag and subtag variants, e.g. "en" matches "en-US")
	IDs            []int           // Filter by specific book IDs
	ListID         *int            // Filter to books on this list
	Search         *string         // Search query for title/author
	ReviewedFilter string          // "" (default = all), "needs_review", "reviewed"
	ToReadUserID   *int            // Filter to this user's To Read, ordered by its queue whatever the Sort

	// CurrentlyReadingUserID filters to this user's Books with a
	// Read-through underway, the ones being read before the paused ones,
	// whatever the Sort.
	CurrentlyReadingUserID *int

	// ReaderID is the user whose reading data Reading and the rating,
	// date_finished, and last_read sorts read. Without it, those are ignored.
	ReaderID *int
	Reading  reading.Filter

	// MainFileMatches keeps the books that meet at least one of the matches.
	// Nil means no filter; an empty list matches no book.
	MainFileMatches []MainFileMatch

	// Sort overrides the default ordering. When nil and SeriesID is set,
	// single-numbered books precede ranges, then endpoints and sort title order. When nil
	// and SeriesID is not set, the service falls back to
	// sortspec.BuiltinDefault (date_added DESC) so all surfaces (REST,
	// OPDS, eReader, gallery) share the same "newest first" default.
	Sort []sortspec.SortLevel

	includeTotal  bool
	orderByRecent bool // Order by updated_at DESC instead of created_at ASC
}

// MainFileMatch matches a book with a main File Rule delivers and no main
// File any rule in Unless delivers. Supplements never count.
type MainFileMatch struct {
	Rule   delivery.Rule
	Unless []delivery.Rule
}

type UpdateBookOptions struct {
	Columns       []string
	UpdateAuthors bool
	Authors       []mediafile.ParsedAuthor // Authors with roles for updating (requires UpdateAuthors to be true)
	OrganizeFiles bool                     // Whether to rename files when metadata changes
}

type RetrieveFileOptions struct {
	ID        *int
	Filepath  *string
	LibraryID *int
}

type ListFilesOptions struct {
	Limit          *int
	Offset         *int
	BookID         *int
	LibraryID      *int
	FilepathPrefix *string // Matches files whose filepath equals this value or is a descendant (prefix + "/")

	includeTotal bool
}

type UpdateFileOptions struct {
	Columns []string
}

type Service struct {
	db                 *bun.DB
	appSettingsService *appsettings.Service

	// beforeClearStaleMark runs between writing a Book's sidecars and
	// clearing its stale mark. Tests set it to mark the Book again there.
	beforeClearStaleMark func()
}

// NewService creates a book service. appSettings must be non-nil: mutation
// methods recompute files.reviewed after each successful write from the
// review criteria it holds.
func NewService(db *bun.DB, appSettings *appsettings.Service) *Service {
	return &Service{db: db, appSettingsService: appSettings}
}

// DB returns the underlying database connection. Used by review override APIs.
func (svc *Service) DB() *bun.DB {
	return svc.db
}

// AppSettings returns the app settings service the books service was built
// with.
func (svc *Service) AppSettings() *appsettings.Service {
	return svc.appSettingsService
}

// RecomputeReviewedForFile loads the active criteria and refreshes
// files.reviewed for the given file. Errors are logged but do not propagate
// to the caller — review state is non-critical metadata.
func (svc *Service) RecomputeReviewedForFile(ctx context.Context, fileID int) {
	criteria, err := review.Load(ctx, svc.appSettingsService)
	if err != nil {
		log := logger.FromContext(ctx)
		log.Warn("review: load criteria failed", logger.Data{"err": err.Error()})
		return
	}
	if err := review.RecomputeForFile(ctx, svc.db, fileID, criteria); err != nil {
		log := logger.FromContext(ctx)
		log.Warn("review: recompute for file failed", logger.Data{"err": err.Error(), "file_id": fileID})
	}
}

// RecomputeReviewedForBook refreshes files.reviewed for every file of the book.
// Errors are logged but do not propagate to the caller.
func (svc *Service) RecomputeReviewedForBook(ctx context.Context, bookID int) {
	svc.RecomputeReviewedForBooks(ctx, []int{bookID})
}

// RecomputeReviewedForBooks refreshes files.reviewed for every file of each
// book, loading the review criteria once. Use it when one change affects many
// books, such as deleting a shared resource. Errors are logged, and a failed
// batch does not stop the rest. It detaches from cancellation because the
// change it follows has already committed, so a client that disconnects must
// not leave the remaining books with stale review state.
func (svc *Service) RecomputeReviewedForBooks(ctx context.Context, bookIDs []int) {
	if len(bookIDs) == 0 {
		return
	}
	ctx = context.WithoutCancel(ctx)
	log := logger.FromContext(ctx)
	criteria, err := review.Load(ctx, svc.appSettingsService)
	if err != nil {
		log.Warn("review: load criteria failed", logger.Data{"err": err.Error()})
		return
	}
	if err := review.RecomputeForBooks(ctx, svc.db, bookIDs, criteria); err != nil {
		log.Warn("review: recompute for books failed", logger.Data{"err": err.Error(), "book_count": len(bookIDs)})
	}
}

func (svc *Service) CreateBook(ctx context.Context, book *models.Book) error {
	now := time.Now()
	if book.CreatedAt.IsZero() {
		book.CreatedAt = now
	}
	book.UpdatedAt = book.CreatedAt

	// Generate sort title if not provided
	if book.SortTitle == "" {
		book.SortTitle = sortname.ForTitle(book.Title)
		book.SortTitleSource = models.DataSourceFilepath // Auto-generated
	}
	// Ensure source is set if not already
	if book.SortTitleSource == "" {
		book.SortTitleSource = models.DataSourceFilepath
	}

	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		// Insert book.
		_, err := tx.
			NewInsert().
			Model(book).
			Returning("*").
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		// Note: Authors are created separately via CreateAuthor after person creation

		// Insert files.
		for _, file := range book.Files {
			file.BookID = book.ID
			file.CreatedAt = book.CreatedAt
			file.UpdatedAt = book.UpdatedAt
		}
		if len(book.Files) > 0 {
			_, err := tx.
				NewInsert().
				Model(&book.Files).
				Returning("*").
				Exec(ctx)
			if err != nil {
				return errors.WithStack(err)
			}
		}

		// Note: Narrators are created separately via CreateNarrator after person creation

		return nil
	})
	if err != nil {
		return errors.WithStack(err)
	}

	return nil
}

// LoadBookSeries is the relation query for a book's series memberships: in
// sort order, each with its series' highest number, or range end, which
// download names pad to (models.BookSeries.SeriesHighestNumber). Every query
// whose books may be downloaded loads BookSeries with it.
func LoadBookSeries(sq *bun.SelectQuery) *bun.SelectQuery {
	return sq.
		ColumnExpr("bs.*").
		ColumnExpr("(SELECT MAX(COALESCE(o.series_number_end, o.series_number)) FROM book_series AS o WHERE o.series_id = bs.series_id) AS series_highest_number").
		Order("bs.sort_order ASC")
}

// orderBookGenresByName sorts a book's genres alphabetically. book_genres has
// no sort_order, so without this the order is whatever SQLite returns.
func orderBookGenresByName(sq *bun.SelectQuery) *bun.SelectQuery {
	return sq.Join("JOIN genres AS bg_genre ON bg_genre.id = bg.genre_id").
		OrderExpr("bg_genre.name COLLATE NOCASE ASC")
}

// orderBookTagsByName sorts a book's tags alphabetically. book_tags has no
// sort_order, so without this the order is whatever SQLite returns.
func orderBookTagsByName(sq *bun.SelectQuery) *bun.SelectQuery {
	return sq.Join("JOIN tags AS bt_tag ON bt_tag.id = bt.tag_id").
		OrderExpr("bt_tag.name COLLATE NOCASE ASC")
}

func (svc *Service) RetrieveBook(ctx context.Context, opts RetrieveBookOptions) (*models.Book, error) {
	book := &models.Book{}

	q := svc.db.
		NewSelect().
		Model(book).
		Relation("Library").
		Relation("Authors", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("a.sort_order ASC")
		}).
		Relation("Authors.Person").
		Relation("BookSeries", LoadBookSeries).
		Relation("BookSeries.Series").
		Relation("BookGenres", orderBookGenresByName).
		Relation("BookGenres.Genre").
		Relation("BookTags", orderBookTagsByName).
		Relation("BookTags.Tag").
		Relation("Files", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("f.file_type ASC", "f.id ASC")
		}).
		Relation("Files.Narrators", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("n.sort_order ASC")
		}).
		Relation("Files.Narrators.Person").
		Relation("Files.Tracks", orderTracks).
		Relation("Files.Publisher").
		Relation("Files.Identifiers").
		Relation("Files.Chapters", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("ch.sort_order ASC")
		}).
		Relation("Files.Chapters.Children", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("ch.sort_order ASC")
		})

	if opts.ID != nil {
		q = q.Where("b.id = ?", *opts.ID)
	}
	if opts.Filepath != nil {
		q = q.Where("b.filepath = ?", *opts.Filepath)
	}
	if opts.LibraryID != nil {
		q = q.Where("b.library_id = ?", *opts.LibraryID)
	}

	err := q.Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errcodes.NotFound("Book")
		}
		return nil, errors.WithStack(err)
	}

	models.ResolveBookFileDisplayNames(book)
	return book, nil
}

// RetrieveBookByFilePath finds a book that contains a file with the specified filepath.
func (svc *Service) RetrieveBookByFilePath(ctx context.Context, filepath string, libraryID int) (*models.Book, error) {
	book := &models.Book{}

	q := svc.db.
		NewSelect().
		Model(book).
		Relation("Library").
		Relation("Authors", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("a.sort_order ASC")
		}).
		Relation("Authors.Person").
		Relation("BookSeries", LoadBookSeries).
		Relation("BookSeries.Series").
		Relation("BookGenres", orderBookGenresByName).
		Relation("BookGenres.Genre").
		Relation("BookTags", orderBookTagsByName).
		Relation("BookTags.Tag").
		Relation("Files", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("f.filepath ASC")
		}).
		Relation("Files.Narrators", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("n.sort_order ASC")
		}).
		Relation("Files.Narrators.Person").
		Relation("Files.Tracks", orderTracks).
		Relation("Files.Publisher").
		Relation("Files.Identifiers").
		Relation("Files.Chapters", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("ch.sort_order ASC")
		}).
		Relation("Files.Chapters.Children", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("ch.sort_order ASC")
		}).
		Join("INNER JOIN files fil ON fil.book_id = b.id").
		Where("fil.filepath = ? AND b.library_id = ?", filepath, libraryID)

	err := q.Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errcodes.NotFound("Book")
		}
		return nil, errors.WithStack(err)
	}

	models.ResolveBookFileDisplayNames(book)
	return book, nil
}

func (svc *Service) ListBooks(ctx context.Context, opts ListBooksOptions) ([]*models.Book, error) {
	b, _, err := svc.listBooksWithTotal(ctx, opts)
	return b, errors.WithStack(err)
}

func (svc *Service) ListBooksWithTotal(ctx context.Context, opts ListBooksOptions) ([]*models.Book, int, error) {
	opts.includeTotal = true
	return svc.listBooksWithTotal(ctx, opts)
}

func (svc *Service) listBooksWithTotal(ctx context.Context, opts ListBooksOptions) ([]*models.Book, int, error) {
	books := []*models.Book{}
	var total int64
	var err error

	q := svc.db.
		NewSelect().
		Model(&books).
		Relation("Library").
		Relation("Authors", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("a.sort_order ASC")
		}).
		Relation("Authors.Person").
		Relation("BookSeries", LoadBookSeries).
		Relation("BookSeries.Series").
		Relation("BookGenres", orderBookGenresByName).
		Relation("BookGenres.Genre").
		Relation("BookTags", orderBookTagsByName).
		Relation("BookTags.Tag").
		Relation("Files", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("f.file_type ASC", "f.id ASC")
		}).
		Relation("Files.Narrators", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("n.sort_order ASC")
		}).
		Relation("Files.Narrators.Person").
		Relation("Files.Tracks", orderTracks).
		Relation("Files.Publisher").
		Relation("Files.Identifiers")

	// Apply series filter first (affects ordering)
	if opts.SeriesID != nil {
		q = q.Join("INNER JOIN book_series bs_filter ON bs_filter.book_id = b.id").
			Where("bs_filter.series_id = ?", *opts.SeriesID)
	}

	// Apply ordering.
	// Precedence: orderByRecent (internal flag) > To Read's queue >
	// Currently Reading's order > explicit Sort >
	// series-number (when SeriesID is set) > sortspec.BuiltinDefault.
	switch {
	case opts.orderByRecent:
		q = q.Order("b.updated_at DESC")

	case opts.ToReadUserID != nil:
		q = q.OrderExpr("(SELECT ub_q.to_read_position FROM user_books ub_q WHERE ub_q.user_id = ? AND ub_q.book_id = b.id) ASC", *opts.ToReadUserID).
			Order("b.id ASC")

	case opts.CurrentlyReadingUserID != nil:
		q = q.OrderExpr(reading.UnderwayOrderExpr(*opts.CurrentlyReadingUserID, "b.id")).
			Order("b.id ASC")

	case len(opts.Sort) > 0:
		for _, clause := range sortspec.OrderClauses(opts.Sort, opts.ReaderID) {
			q = q.OrderExpr(clause.Expression)
		}
		// Stable tiebreaker: ensures deterministic pagination when the
		// user-specified sort levels have ties. Without this, SQLite's
		// order for tied rows is not guaranteed, which can cause books
		// to shift between pages.
		q = q.Order("b.id ASC")

	case opts.SeriesID != nil:
		// Keep omnibus ranges after single-numbered books, then order each
		// group by its start, endpoint, and title.
		q = q.OrderExpr("(bs_filter.series_number_end IS NOT NULL) ASC").
			Order("bs_filter.series_number ASC").
			OrderExpr("COALESCE(bs_filter.series_number_end, bs_filter.series_number) ASC").
			OrderExpr("b.sort_title COLLATE " + sqliteconn.UintCollation + " ASC")

	default:
		// No explicit caller Sort, not a series listing, not the internal
		// recent-flag path — fall back to the builtin default ("date_added
		// DESC"). Applying it here means the /books REST handler, OPDS
		// feeds, and the eReader browser all show the same "newest first"
		// ordering when neither the URL nor a stored preference overrides
		// it. Keep a stable id tiebreaker for the same pagination reason
		// as the explicit-sort branch.
		for _, clause := range sortspec.OrderClauses(sortspec.BuiltinDefault(), nil) {
			q = q.OrderExpr(clause.Expression)
		}
		q = q.Order("b.id ASC")
	}

	if opts.Limit != nil {
		q = q.Limit(int64(*opts.Limit))
	}
	if opts.Offset != nil {
		q = q.Offset(int64(*opts.Offset))
	}
	q = applyBookFilters(q, opts)

	if opts.includeTotal {
		total, err = q.ScanAndCount(ctx)
	} else {
		err = q.Scan(ctx)
	}
	if err != nil {
		return nil, 0, errors.WithStack(err)
	}

	models.ResolveBookFileDisplayNames(books...)
	return books, int(total), nil
}

// applyBookFilters adds every filter in opts except SeriesID, which
// listBooksWithTotal joins for its ordering, to a query over books aliased b.
func applyBookFilters(q *bun.SelectQuery, opts ListBooksOptions) *bun.SelectQuery {
	if opts.LibraryID != nil {
		q = q.Where("b.library_id = ?", *opts.LibraryID)
	}
	if len(opts.LibraryIDs) > 0 {
		q = q.Where("b.library_id IN (?)", bun.List(opts.LibraryIDs))
	}

	// Filter by specific book IDs
	if len(opts.IDs) > 0 {
		q = q.Where("b.id IN (?)", bun.List(opts.IDs))
	}
	if opts.ListID != nil {
		q = q.Where("b.id IN (SELECT lb.book_id FROM list_books lb WHERE lb.list_id = ?)", *opts.ListID)
	}
	if opts.ToReadUserID != nil {
		q = q.Where("b.id IN (SELECT ub_f.book_id FROM user_books ub_f WHERE ub_f.user_id = ? AND ub_f.to_read_position IS NOT NULL)", *opts.ToReadUserID)
	}
	if opts.CurrentlyReadingUserID != nil {
		q = q.Where(reading.UnderwayFilterExpr(*opts.CurrentlyReadingUserID, "b.id"))
	}
	if opts.ReaderID != nil {
		q = opts.Reading.Apply(q, *opts.ReaderID, "b.id")
	}

	// Filter by author (person). Subquery rather than JOIN so it composes
	// cleanly with the user-specified Sort — joining `authors` into the
	// outer query would require disambiguating ORDER BY references and
	// risks duplicate rows when a person appears multiple times on the
	// same book. The `authors` UNIQUE index is on
	// (book_id, person_id, role), so a single person CAN legitimately
	// appear on one book under multiple roles (e.g., writer + inker on
	// a comic). The `SELECT DISTINCT book_id` — not the UNIQUE index —
	// is what guarantees each book appears at most once in the result.
	if opts.PersonID != nil {
		q = q.Where("b.id IN (SELECT DISTINCT book_id FROM authors WHERE person_id = ?)", *opts.PersonID)
	}

	// Filter by file types
	if len(opts.FileTypes) > 0 {
		q = q.Where("b.id IN (SELECT DISTINCT book_id FROM files WHERE file_type IN (?))", bun.List(opts.FileTypes))
	}
	if opts.MainFileRules != nil {
		q = q.Where("b.id IN (?)", delivery.BooksWithMainFiles(q.DB(), opts.MainFileRules))
	}
	if opts.MainFileMatches != nil {
		q = applyMainFileMatches(q, opts.MainFileMatches)
	}

	// Filter by genre IDs
	if len(opts.GenreIDs) > 0 {
		q = q.Where("b.id IN (SELECT DISTINCT book_id FROM book_genres WHERE genre_id IN (?))", bun.List(opts.GenreIDs))
	}

	// Filter by tag IDs
	if len(opts.TagIDs) > 0 {
		q = q.Where("b.id IN (SELECT DISTINCT book_id FROM book_tags WHERE tag_id IN (?))", bun.List(opts.TagIDs))
	}

	// Filter by language (exact match + subtag variants, e.g., "en" matches "en-US", "en-GB")
	if opts.Language != nil && *opts.Language != "" {
		q = q.Where("b.id IN (SELECT DISTINCT book_id FROM files WHERE language = ? OR language LIKE ?)", *opts.Language, *opts.Language+"-%")
	}

	// Filter by reviewed state
	switch opts.ReviewedFilter {
	case "needs_review":
		q = q.Where(`EXISTS (
            SELECT 1 FROM files f_rev
            WHERE f_rev.book_id = b.id
              AND f_rev.file_role = 'main'
              AND (f_rev.reviewed = FALSE OR f_rev.reviewed IS NULL)
        )`)
	case "reviewed":
		q = q.Where(`NOT EXISTS (
            SELECT 1 FROM files f_rev
            WHERE f_rev.book_id = b.id
              AND f_rev.file_role = 'main'
              AND (f_rev.reviewed = FALSE OR f_rev.reviewed IS NULL)
        )`).Where(`EXISTS (
            SELECT 1 FROM files f_rev2
            WHERE f_rev2.book_id = b.id AND f_rev2.file_role = 'main'
        )`)
	}

	// Search using FTS5
	if opts.Search != nil && *opts.Search != "" {
		ftsQuery := buildFTSPrefixQuery(*opts.Search)
		if ftsQuery != "" {
			q = q.Where("b.id IN (SELECT book_id FROM books_fts WHERE books_fts MATCH ?)", ftsQuery)
		}
	}

	return q
}

// applyMainFileMatches keeps the books that meet at least one of matches.
func applyMainFileMatches(q *bun.SelectQuery, matches []MainFileMatch) *bun.SelectQuery {
	if len(matches) == 0 {
		return q.Where("1 = 0")
	}
	return q.WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
		for _, m := range matches {
			q = q.WhereGroup(" OR ", func(q *bun.SelectQuery) *bun.SelectQuery {
				q = q.Where("b.id IN (?)", delivery.BooksWithMainFiles(q.DB(), []delivery.Rule{m.Rule}))
				if len(m.Unless) > 0 {
					q = q.Where("b.id NOT IN (?)", delivery.BooksWithMainFiles(q.DB(), m.Unless))
				}
				return q
			})
		}
		return q
	})
}

// matchingBooks returns a query over the books opts matches, aliased b,
// with every filter applied and nothing selected.
func (svc *Service) matchingBooks(opts ListBooksOptions) *bun.SelectQuery {
	q := svc.db.NewSelect().TableExpr("books AS b")
	if opts.SeriesID != nil {
		q = q.Where("b.id IN (SELECT book_id FROM book_series WHERE series_id = ?)", *opts.SeriesID)
	}
	return applyBookFilters(q, opts)
}

// HasBooks reports whether any book matches opts' filters, without loading
// or counting them. Limit, Offset, and Sort are ignored.
func (svc *Service) HasBooks(ctx context.Context, opts ListBooksOptions) (bool, error) {
	exists, err := svc.matchingBooks(opts).ColumnExpr("1").Exists(ctx)
	return exists, errors.WithStack(err)
}

// LibraryIDsWithBooks returns the ids of the libraries with a book matching
// opts' filters, in one query.
func (svc *Service) LibraryIDsWithBooks(ctx context.Context, opts ListBooksOptions) ([]int, error) {
	ids := []int{}
	err := svc.matchingBooks(opts).ColumnExpr("DISTINCT b.library_id").Scan(ctx, &ids)
	return ids, errors.WithStack(err)
}

func (svc *Service) UpdateBook(ctx context.Context, book *models.Book, opts UpdateBookOptions) error {
	// Check if there's any actual database work to do
	hasDBWork := len(opts.Columns) > 0 || opts.UpdateAuthors

	if !hasDBWork && !opts.OrganizeFiles {
		return nil
	}

	// Only run transaction if there's database work to do
	if hasDBWork {
		err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
			if opts.UpdateAuthors {
				// Delete all previous authors associations.
				// Note: The actual Person records are not deleted - they may be referenced by other books.
				// AuthorNames in opts should be used by the caller to create new Author entries
				// after calling personService.FindOrCreatePerson.
				_, err := tx.
					NewDelete().
					Model((*models.Author)(nil)).
					Where("book_id = ?", book.ID).
					Exec(ctx)
				if err != nil {
					return errors.WithStack(err)
				}
			}

			// Update updated_at.
			now := time.Now()
			book.UpdatedAt = now
			columns := append(opts.Columns, "updated_at")

			_, err := tx.
				NewUpdate().
				Model(book).
				Column(columns...).
				WherePK().
				Exec(ctx)
			if err != nil {
				if errors.Is(err, sql.ErrNoRows) {
					return errcodes.NotFound("Book")
				}
				return errors.WithStack(err)
			}

			return nil
		})
		if err != nil {
			return errors.WithStack(err)
		}
	}

	// Handle file organization if requested
	if opts.OrganizeFiles {
		err := svc.organizeBookFiles(ctx, book)
		if err != nil {
			// Log error but don't fail the update
			log := logger.FromContext(ctx)
			log.Error("failed to organize book files after update", logger.Data{
				"book_id": book.ID,
				"error":   err.Error(),
			})
		}
	}

	// Recompute reviewed state for all files in the book after any successful mutation.
	if hasDBWork {
		svc.RecomputeReviewedForBook(ctx, book.ID)
	}

	return nil
}

func (svc *Service) CreateFile(ctx context.Context, file *models.File) error {
	return svc.CreateFileWithTracks(ctx, file, nil)
}

// CreateFileWithTracks creates a File and its Tracks, in play order, in one
// transaction, so an audiobook File never exists without them.
func (svc *Service) CreateFileWithTracks(ctx context.Context, file *models.File, tracks []*models.FileTrack) error {
	now := time.Now()
	if file.CreatedAt.IsZero() {
		file.CreatedAt = now
	}
	file.UpdatedAt = file.CreatedAt

	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewInsert().Model(file).Returning("*").Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		if len(tracks) == 0 {
			return nil
		}
		for i, t := range tracks {
			t.ID = 0
			t.FileID = file.ID
			t.LibraryID = file.LibraryID
			t.SortOrder = i + 1
			t.CreatedAt = now
			t.UpdatedAt = now
		}
		_, err := tx.NewInsert().Model(&tracks).Exec(ctx)
		return errors.WithStack(err)
	})
	if err != nil {
		file.ID = 0
		return errors.WithStack(err)
	}

	// Note: FileNarrators are created separately via CreateFileNarrator after person creation

	svc.RecomputeReviewedForFile(ctx, file.ID)

	return nil
}

// DeleteFileIdentifiers deletes all identifiers for a file.
func (svc *Service) DeleteFileIdentifiers(ctx context.Context, fileID int) error {
	_, err := svc.db.NewDelete().Model((*models.FileIdentifier)(nil)).Where("file_id = ?", fileID).Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	svc.RecomputeReviewedForFile(ctx, fileID)
	return nil
}

// escapeLikePattern escapes the SQLite LIKE wildcards (%, _) and the escape
// character (\) so a raw filesystem path can be used as a literal prefix in a
// LIKE clause via `ESCAPE '\'`.
func escapeLikePattern(s string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return replacer.Replace(s)
}

// orderTracks loads an audiobook File's Tracks in play order.
func orderTracks(sq *bun.SelectQuery) *bun.SelectQuery {
	return sq.Order("ft.sort_order ASC")
}

func (svc *Service) RetrieveFile(ctx context.Context, opts RetrieveFileOptions) (*models.File, error) {
	file := &models.File{}

	q := svc.db.
		NewSelect().
		Model(file).
		Relation("Book").
		Relation("Identifiers").
		Relation("Narrators", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("n.sort_order ASC")
		}).
		Relation("Narrators.Person").
		Relation("Tracks", orderTracks)

	if opts.ID != nil {
		q = q.Where("f.id = ?", *opts.ID)
	}
	if opts.Filepath != nil {
		q = q.Where("f.filepath = ?", *opts.Filepath)
	}
	if opts.LibraryID != nil {
		q = q.Where("f.library_id = ?", *opts.LibraryID)
	}

	err := q.Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errcodes.NotFound("File")
		}
		return nil, errors.WithStack(err)
	}

	return file, nil
}

// RetrieveFileWithRelations retrieves a file with all relations needed for
// sidecar writing and fingerprint generation (Narrators, Identifiers, Publisher).
// Use this instead of RetrieveFile when you need to call WriteFileSidecarFromModel
// or ComputeFingerprint.
func (svc *Service) RetrieveFileWithRelations(ctx context.Context, fileID int) (*models.File, error) {
	file := &models.File{}

	err := svc.db.
		NewSelect().
		Model(file).
		Relation("Book").
		Relation("Narrators", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("n.sort_order ASC")
		}).
		Relation("Narrators.Person").
		Relation("Identifiers").
		Relation("Publisher").
		Relation("Tracks", orderTracks).
		Relation("Chapters", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("ch.sort_order ASC")
		}).
		Relation("Chapters.Children", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("ch.sort_order ASC")
		}).
		Where("f.id = ?", fileID).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errcodes.NotFound("File")
		}
		return nil, errors.WithStack(err)
	}

	return file, nil
}

func (svc *Service) ListFiles(ctx context.Context, opts ListFilesOptions) ([]*models.File, error) {
	b, _, err := svc.listFilesWithTotal(ctx, opts)
	return b, errors.WithStack(err)
}

func (svc *Service) ListFilesWithTotal(ctx context.Context, opts ListFilesOptions) ([]*models.File, int, error) {
	opts.includeTotal = true
	return svc.listFilesWithTotal(ctx, opts)
}

func (svc *Service) listFilesWithTotal(ctx context.Context, opts ListFilesOptions) ([]*models.File, int, error) {
	files := []*models.File{}
	var total int64
	var err error

	q := svc.db.
		NewSelect().
		Model(&files).
		Relation("Narrators", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("n.sort_order ASC")
		}).
		Relation("Narrators.Person").
		Relation("Tracks", orderTracks).
		Order("f.created_at ASC")

	if opts.Limit != nil {
		q = q.Limit(int64(*opts.Limit))
	}
	if opts.Offset != nil {
		q = q.Offset(int64(*opts.Offset))
	}
	if opts.BookID != nil {
		q = q.Where("f.book_id = ?", *opts.BookID)
	}
	if opts.LibraryID != nil {
		q = q.Where("f.library_id = ?", *opts.LibraryID)
	}
	if opts.FilepathPrefix != nil {
		// Match the directory itself (should not happen for files) or any descendant.
		// Escape LIKE wildcards so paths containing % or _ don't over-match. The
		// path separator is escaped too — on Windows it's `\`, which is our
		// ESCAPE char, so an unescaped separator would turn the trailing % into
		// a literal and silently match nothing.
		escaped := escapeLikePattern(*opts.FilepathPrefix) + escapeLikePattern(string(os.PathSeparator)) + "%"
		q = q.Where("f.filepath = ? OR f.filepath LIKE ? ESCAPE '\\'", *opts.FilepathPrefix, escaped)
	}

	if opts.includeTotal {
		total, err = q.ScanAndCount(ctx)
	} else {
		err = q.Scan(ctx)
	}
	if err != nil {
		return nil, 0, errors.WithStack(err)
	}

	return files, int(total), nil
}

func (svc *Service) UpdateFile(ctx context.Context, file *models.File, opts UpdateFileOptions) error {
	if len(opts.Columns) == 0 {
		return nil
	}

	// Update updated_at.
	now := time.Now()
	file.UpdatedAt = now
	columns := append(opts.Columns, "updated_at")

	_, err := svc.db.
		NewUpdate().
		Model(file).
		Column(columns...).
		WherePK().
		Exec(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errcodes.NotFound("File")
		}
		return errors.WithStack(err)
	}

	svc.RecomputeReviewedForFile(ctx, file.ID)

	return nil
}

// organizedFolderFileType is the File Type a book's folder is named for: CBZ
// whenever the book has a main CBZ, so a hybrid book's range and padding
// don't hang on which file was added first, and otherwise its first file's.
func organizedFolderFileType(files []*models.File) string {
	for _, file := range files {
		if file.FileRole == models.FileRoleMain && file.FileType == models.FileTypeCBZ {
			return models.FileTypeCBZ
		}
	}
	if len(files) == 0 {
		return ""
	}
	return files[0].FileType
}

// organizedFileTitle is the title file of book is organized by. A book with
// a main CBZ pads its title's number in every file's name, as the CBZ's own
// name and folder have it (fileutils.PadTitleNumber), so a supplement or an
// EPUB beside the CBZ is named and filed with it.
func organizedFileTitle(book *models.Book, file *models.File, folderFileType string) string {
	title := file.ResolveTitle(book.Title)
	if folderFileType == models.FileTypeCBZ {
		return fileutils.PadTitleNumber(title)
	}
	return title
}

// GetFirstBookInSeriesByID returns the first book in a series, preferring
// whole-numbered entries (1, 2, …) over fractional ones (0.5, 1.5, …) so
// that prequels don't become the series cover when a main entry exists.
func (svc *Service) GetFirstBookInSeriesByID(ctx context.Context, seriesID int) (*models.Book, error) {
	var book models.Book

	err := svc.db.
		NewSelect().
		Model(&book).
		Relation("Files").
		Join("INNER JOIN book_series bs ON bs.book_id = b.id").
		Where("bs.series_id = ?", seriesID).
		OrderExpr("(bs.series_number_end IS NOT NULL) ASC, CASE WHEN bs.series_number = CAST(bs.series_number AS INTEGER) THEN 0 ELSE 1 END ASC, bs.series_number ASC, COALESCE(bs.series_number_end, bs.series_number) ASC, b.title COLLATE " + sqliteconn.UintCollation + " ASC").
		Limit(1).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errcodes.NotFound("Series")
		}
		return nil, errors.WithStack(err)
	}

	models.ResolveBookFileDisplayNames(&book)
	return &book, nil
}

// GetFirstBooksFilesForSeries returns the files of each series' first book,
// keyed by series ID. Uses two queries regardless of input size: one window-
// function query to find the first book per series, then one query to load
// files for those books. The first-book ordering matches GetFirstBookInSeriesByID:
// singles before ranges, then whole numbers, start, endpoint, and title.
func (svc *Service) GetFirstBooksFilesForSeries(ctx context.Context, seriesIDs []int) (map[int][]*models.File, error) {
	if len(seriesIDs) == 0 {
		return nil, nil
	}

	type row struct {
		SeriesID int `bun:"series_id"`
		BookID   int `bun:"book_id"`
	}
	var rows []row
	err := svc.db.NewRaw(`
		SELECT series_id, book_id FROM (
			SELECT
				bs.series_id,
				bs.book_id,
				ROW_NUMBER() OVER (
					PARTITION BY bs.series_id
					ORDER BY
						(bs.series_number_end IS NOT NULL) ASC,
						CASE WHEN bs.series_number = CAST(bs.series_number AS INTEGER) THEN 0 ELSE 1 END ASC,
						bs.series_number ASC,
						COALESCE(bs.series_number_end, bs.series_number) ASC,
						b.title COLLATE `+sqliteconn.UintCollation+` ASC
				) AS rn
			FROM book_series bs
			INNER JOIN books b ON b.id = bs.book_id
			WHERE bs.series_id IN (?)
		) WHERE rn = 1
	`, bun.List(seriesIDs)).Scan(ctx, &rows)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	if len(rows) == 0 {
		return nil, nil
	}

	bookIDs := make([]int, len(rows))
	bookToSeries := make(map[int][]int, len(rows))
	for i, r := range rows {
		bookIDs[i] = r.BookID
		bookToSeries[r.BookID] = append(bookToSeries[r.BookID], r.SeriesID)
	}

	var files []*models.File
	err = svc.db.NewSelect().
		Model(&files).
		Where("f.book_id IN (?)", bun.List(bookIDs)).
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	result := make(map[int][]*models.File, len(rows))
	for _, f := range files {
		for _, sid := range bookToSeries[f.BookID] {
			result[sid] = append(result[sid], f)
		}
	}
	return result, nil
}

// OrganizeBookFiles is the public entry point for triggering file organization.
// It checks the library's OrganizeFileStructure setting internally and returns
// early if disabled.
func (svc *Service) OrganizeBookFiles(ctx context.Context, book *models.Book) error {
	return svc.organizeBookFiles(ctx, book)
}

// organizeBookFiles renames files and folders based on updated book metadata.
func (svc *Service) organizeBookFiles(ctx context.Context, book *models.Book) error {
	log := logger.FromContext(ctx)
	now := time.Now()

	// Get the library with paths to check if organize_file_structure is enabled
	// and to determine if files are at root level
	var library models.Library
	err := svc.db.NewSelect().
		Model(&library).
		Relation("LibraryPaths", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("filepath ASC")
		}).
		Where("l.id = ?", book.LibraryID).
		Scan(ctx)
	if err != nil {
		return errors.WithStack(err)
	}

	// Only proceed if organize_file_structure is enabled
	if !library.OrganizeFileStructure {
		return nil
	}

	// Get all files for this book
	files, err := svc.ListFiles(ctx, ListFilesOptions{
		BookID: &book.ID,
	})
	if err != nil {
		return errors.WithStack(err)
	}

	if len(files) == 0 {
		return nil
	}

	// Get author names from Authors
	authorNames := make([]string, 0, len(book.Authors))
	for _, a := range book.Authors {
		if a.Person != nil {
			authorNames = append(authorNames, a.Person.Name)
		}
	}

	// Get series number and unit from first BookSeries entry (if any)
	var seriesNumber *float64
	var seriesNumberEnd *float64
	var seriesNumberUnit *string
	if len(book.BookSeries) > 0 {
		seriesNumber = book.BookSeries[0].SeriesNumber
		seriesNumberEnd = book.BookSeries[0].SeriesNumberEnd
		seriesNumberUnit = book.BookSeries[0].SeriesNumberUnit
	}

	folderFileType := organizedFolderFileType(files)

	// Create organized name options from current book metadata
	organizeOpts := fileutils.OrganizedNameOptions{
		AuthorNames:      authorNames,
		Title:            book.Title,
		SeriesNumber:     seriesNumber,
		SeriesNumberEnd:  seriesNumberEnd,
		SeriesNumberUnit: seriesNumberUnit,
		FileType:         folderFileType,
	}

	// Each move below records its new path right away through
	// RecordOrganizedFilepath, which moves the file back if the write fails.
	// Destinations another files row claims count as taken.

	// Check if this is a directory-based book or root-level files
	// A library root is never a book's folder, so a book keyed by one is
	// organized as root-level files rather than renaming the root.
	// An audio file in a disc folder belongs to the folder's parent.
	roots := libraryRootPaths(&library)
	firstDir := filepath.Dir(files[0].Filepath)
	if models.IsAudiobookFileType(files[0].FileType) {
		firstDir = fileutils.AudioBookDir(files[0].Filepath, roots)
	}
	isDirectoryBased := firstDir == book.Filepath && !isLibraryRoot(book.Filepath, library.LibraryPaths)

	// Check if this is a root-level book (files directly in a library path, not yet organized into folders)
	isRootLevelBook := isFileAtLibraryRoot(files[0].Filepath, library.LibraryPaths)

	if isDirectoryBased {
		// For directory-based books, rename the folder and update all file paths
		organizeOpts.Claimed = svc.folderClaimedByOtherBook(ctx, book.LibraryID, book.ID)
		newFolderPath, err := fileutils.RenameOrganizedFolder(book.Filepath, organizeOpts)
		if err != nil {
			return errors.WithStack(err)
		}

		if newFolderPath != book.Filepath {
			oldFolderPath := book.Filepath
			log.Info("renamed book folder", logger.Data{
				"old_path": oldFolderPath,
				"new_path": newFolderPath,
			})

			// Record the new paths of the book, its files, and any Book nested
			// in the folder together. If that fails, rename the folder back so
			// disk and database agree.
			nestedBookIDs, err := svc.recordRenamedBookFolder(ctx, book, files, newFolderPath, now)
			if err != nil {
				data := logger.Data{
					"book_id":  book.ID,
					"old_path": oldFolderPath,
					"new_path": newFolderPath,
					"error":    err.Error(),
				}
				if undoErr := os.Rename(newFolderPath, oldFolderPath); undoErr != nil {
					data["undo_error"] = undoErr.Error()
					log.Error("failed to record renamed book folder in database and to rename it back; the folder is at new_path but the database has old_path", data)
				} else {
					log.Error("failed to record renamed book folder in database, renamed it back", data)
				}
				return err
			}
			// Callers reindex the organized Book but cannot know which Books
			// are nested in its folder, so reindex those here. The search
			// service holds only the db, so building it inline is deliberate.
			search.NewService(svc.db).ReindexAffected(ctx, &search.Affected{BookIDs: nestedBookIDs})

			// Delete old sidecar file (it has the old folder name in its filename)
			// The old sidecar is now at: newFolderPath/oldFolderName.metadata.json
			oldSidecarPath := filepath.Join(newFolderPath, filepath.Base(oldFolderPath)+".metadata.json")
			if err := os.Remove(oldSidecarPath); err != nil && !os.IsNotExist(err) {
				log.Warn("failed to remove old sidecar", logger.Data{
					"path":  oldSidecarPath,
					"error": err.Error(),
				})
			}

			// Write a fresh book sidecar at the renamed folder so the
			// organized book is never left sidecar-less — the old-named
			// sidecar was just deleted above.
			if err := sidecar.WriteBookSidecarFromModel(book); err != nil {
				log.Warn("failed to write book sidecar after folder rename", logger.Data{
					"book_id": book.ID,
					"path":    book.Filepath,
					"error":   err.Error(),
				})
			}
		}

		// Rename files inside the folder (whether or not folder was renamed).
		// recordRenamedBookFolder already moved file.Filepath into the new
		// folder.
		for _, file := range files {
			// Set file type, title, and narrator names for proper naming
			organizeOpts.FileType = file.FileType
			organizeOpts.Title = organizedFileTitle(book, file, folderFileType)
			organizeOpts.NarratorNames = nil
			for _, n := range file.Narrators {
				if n.Person != nil {
					organizeOpts.NarratorNames = append(organizeOpts.NarratorNames, n.Person.Name)
				}
			}
			// A File of several Tracks takes numbered Track names straight
			// in the Book folder, wherever its Tracks are now.
			if file.IsMultiTrack() {
				if err := svc.OrganizeTrackFile(ctx, file, book.Filepath, organizeOpts, false); err != nil {
					log.Error("failed to organize audiobook Tracks", logger.Data{"file_id": file.ID, "error": err.Error()})
				}
				continue
			}
			organizeOpts.Claimed = svc.FilepathClaimedByOtherFile(ctx, file.LibraryID, file.ID)

			// If this file sits at a library root (e.g. user dropped a second
			// file for an already-organized book), promote it into the book
			// folder rather than renaming it in place. RenameOrganizedFile
			// only operates within the file's own directory, so without this
			// branch the file (and its sidecar/cover) would be left at the
			// library root. Pass book.Filepath explicitly so the destination
			// matches the rest of the book's files even when the per-file
			// opts (file.Name override, CBZ + series number, etc.) would
			// otherwise generate a different folder name.
			if isFileAtLibraryRoot(file.Filepath, library.LibraryPaths) {
				result, organizeErr := fileutils.MoveFileIntoOrganizedFolder(file.Filepath, book.Filepath, organizeOpts)
				if organizeErr != nil {
					log.Error("failed to promote root-level file into book folder", logger.Data{
						"file_id": file.ID,
						"path":    file.Filepath,
						"error":   organizeErr.Error(),
					})
					continue
				}
				if result.Moved {
					log.Info("promoted root-level file into book folder", logger.Data{
						"file_id":  file.ID,
						"old_path": result.OriginalPath,
						"new_path": result.NewPath,
					})
					// A failure is logged and the move undone inside.
					_ = svc.RecordOrganizedFilepath(ctx, file, result.OriginalPath, result.NewPath, true)
				}
				continue
			}

			// The folder owns the book sidecar, which was handled above.
			// Renaming a file must not move a leftover basename sidecar over
			// it, or a narrator clear can restore old book metadata.
			currentPath := file.Filepath
			newPath, err := fileutils.RenameOrganizedFileOnly(currentPath, organizeOpts)
			if err != nil {
				log.Error("failed to rename file in folder", logger.Data{
					"file_id": file.ID,
					"path":    currentPath,
					"error":   err.Error(),
				})
				continue
			}

			if newPath != currentPath {
				log.Info("renamed file", logger.Data{
					"file_id":  file.ID,
					"old_path": currentPath,
					"new_path": newPath,
				})
				// A failure is logged and the rename undone inside.
				_ = svc.RecordOrganizedFilepath(ctx, file, currentPath, newPath, false)
			}
		}
	} else if isRootLevelBook {
		// For root-level files that need folder creation, organize each file into a new folder
		log.Info("organizing root-level files into folder", logger.Data{"file_count": len(files)})

		var newBookPath string
		for _, file := range files {
			// Set file type for proper volume formatting
			organizeOpts.FileType = file.FileType

			// Prefer file.Name for the per-file title (consistent with the
			// isDirectoryBased and else branches below). Without this, a
			// user-edited file name on a root-level file would be dropped
			// when organize moves the file into its folder.
			organizeOpts.Title = organizedFileTitle(book, file, folderFileType)

			// Populate narrator names from file's narrators for M4B files
			organizeOpts.NarratorNames = nil
			for _, n := range file.Narrators {
				if n.Person != nil {
					organizeOpts.NarratorNames = append(organizeOpts.NarratorNames, n.Person.Name)
				}
			}
			// A File of several Tracks moves into the folder its first
			// Track's File would, with numbered Track names.
			if file.IsMultiTrack() {
				folder := filepath.Join(filepath.Dir(file.Filepath), fileutils.GenerateOrganizedFolderName(organizeOpts))
				if err := svc.OrganizeTrackFile(ctx, file, folder, organizeOpts, true); err != nil {
					log.Error("failed to organize root-level audiobook Tracks", logger.Data{"file_id": file.ID, "error": err.Error()})
					continue
				}
				if newBookPath == "" && filepath.Dir(file.Filepath) == folder {
					newBookPath = folder
				}
				continue
			}
			organizeOpts.Claimed = svc.FilepathClaimedByOtherFile(ctx, file.LibraryID, file.ID)

			// The folder is named for the book's folder type, so a
			// supplement lands in its main CBZ's folder.
			folderOpts := organizeOpts
			folderOpts.FileType = folderFileType
			folder := filepath.Join(filepath.Dir(file.Filepath), fileutils.GenerateOrganizedFolderName(folderOpts))
			result, err := fileutils.MoveFileIntoOrganizedFolder(file.Filepath, folder, organizeOpts)
			if err != nil {
				log.Error("failed to organize root-level file", logger.Data{
					"file_id": file.ID,
					"path":    file.Filepath,
					"error":   err.Error(),
				})
				continue
			}

			if result.Moved {
				log.Info("organized file into folder", logger.Data{
					"file_id":  file.ID,
					"old_path": result.OriginalPath,
					"new_path": result.NewPath,
				})

				// A failure is logged and the move undone inside, and the
				// book keeps its path.
				if err := svc.RecordOrganizedFilepath(ctx, file, result.OriginalPath, result.NewPath, true); err != nil {
					continue
				}

				// Track the new folder path (should be same for all files)
				if newBookPath == "" {
					newBookPath = filepath.Dir(result.NewPath)
				}
			}
		}

		// Update book filepath to the new folder
		if newBookPath != "" && newBookPath != book.Filepath {
			oldBookPath := book.Filepath
			book.Filepath = newBookPath
			book.UpdatedAt = now

			_, err = svc.db.NewUpdate().
				Model(book).
				Column("filepath", "updated_at").
				WherePK().
				Exec(ctx)
			if err != nil {
				return errors.WithStack(err)
			}

			// Clean up the synthetic pre-organize folder that scan_unified.go
			// created just to hold an early book sidecar. If an enricher
			// changed book.Title between that sidecar write and now, the
			// folder is orphaned (contains only the stale sidecar) because
			// the loop above computed the new folder from the current title
			// and moved the media file + associated covers there.
			// Then write a fresh sidecar at the new folder so the organized
			// book is never left sidecar-less (same pattern as the
			// isDirectoryBased branch above).
			if !isLibraryRoot(oldBookPath, library.LibraryPaths) {
				svc.cleanUpStaleRootLevelBookFolder(ctx, oldBookPath)
			}
			if err := sidecar.WriteBookSidecarFromModel(book); err != nil {
				log.Warn("failed to write book sidecar after organize", logger.Data{
					"book_id": book.ID,
					"path":    book.Filepath,
					"error":   err.Error(),
				})
			}
		}
	} else {
		// For files already in a subfolder, just rename them in place.
		log.Info("renaming files in place", logger.Data{"file_count": len(files)})

		for _, file := range files {
			// Set file type for proper volume formatting
			organizeOpts.FileType = file.FileType

			organizeOpts.Title = organizedFileTitle(book, file, folderFileType)

			// Populate narrator names from file's narrators for M4B files
			organizeOpts.NarratorNames = nil
			for _, n := range file.Narrators {
				if n.Person != nil {
					organizeOpts.NarratorNames = append(organizeOpts.NarratorNames, n.Person.Name)
				}
			}
			// A File of several Tracks takes numbered Track names in its
			// Book's directory, out of any disc folder.
			if file.IsMultiTrack() {
				oldPath := file.Filepath
				if err := svc.OrganizeTrackFile(ctx, file, fileutils.AudioBookDir(file.Filepath, roots), organizeOpts, true); err != nil {
					log.Error("failed to organize audiobook Tracks", logger.Data{"file_id": file.ID, "error": err.Error()})
				} else if book.Filepath == oldPath {
					// A Book keyed by the File followed it.
					book.Filepath = file.Filepath
				}
				continue
			}
			organizeOpts.Claimed = svc.FilepathClaimedByOtherFile(ctx, file.LibraryID, file.ID)

			currentPath := file.Filepath
			newPath, err := fileutils.RenameOrganizedFile(currentPath, organizeOpts)
			if err != nil {
				log.Error("failed to rename file", logger.Data{
					"file_id": file.ID,
					"path":    currentPath,
					"error":   err.Error(),
				})
				continue
			}

			if newPath != currentPath {
				log.Info("renamed file", logger.Data{
					"file_id":  file.ID,
					"old_path": currentPath,
					"new_path": newPath,
				})
				// A failure is logged and the rename undone inside. A Book
				// keyed by the file follows it in the database, so keep the
				// in-memory copy in step for callers that write its sidecar.
				if svc.RecordOrganizedFilepath(ctx, file, currentPath, newPath, true) == nil && book.Filepath == currentPath {
					book.Filepath = newPath
				}
			}
		}
	}

	return nil
}

// recordRenamedBookFolder records, in one transaction, that a directory-based
// Book's folder was renamed to newFolderPath. Every books and files row at the
// old folder or inside it gets the new prefix: the Book and its files, and any
// other Book nested in the folder, in any library, since those moved on disk
// with it. On success it updates book and files in memory too, and returns the
// ids of the other Books it rewrote, possibly repeated, whose search rows
// still hold the old paths.
func (svc *Service) recordRenamedBookFolder(ctx context.Context, book *models.Book, files []*models.File, newFolderPath string, now time.Time) ([]int, error) {
	oldFolderPath := book.Filepath
	var bookIDs, fileBookIDs []int
	err := svc.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := underFolder(tx.NewUpdate().Model((*models.Book)(nil)), oldFolderPath).
			Set("filepath = ? || substr(filepath, length(?) + 1), updated_at = ?", newFolderPath, oldFolderPath, now).
			Returning("id").
			Exec(ctx, &bookIDs); err != nil {
			return errors.WithStack(err)
		}
		if !slices.Contains(bookIDs, book.ID) {
			return errors.Errorf("book %d is not recorded at %s", book.ID, oldFolderPath)
		}
		// A file in the folder can belong to a Book stored elsewhere, so the
		// Books to reindex include the owners of the files rewritten here.
		if _, err := underFolder(tx.NewUpdate().Model((*models.File)(nil)), oldFolderPath).
			Set("filepath = ? || substr(filepath, length(?) + 1), updated_at = ?", newFolderPath, oldFolderPath, now).
			Returning("book_id").
			Exec(ctx, &fileBookIDs); err != nil {
			return errors.WithStack(err)
		}
		if _, err := underFolder(tx.NewUpdate().Model((*models.FileTrack)(nil)), oldFolderPath).
			Set("filepath = ? || substr(filepath, length(?) + 1), updated_at = ?", newFolderPath, oldFolderPath, now).
			Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		return moveConversionFolder(ctx, tx, oldFolderPath, newFolderPath)
	})
	if err != nil {
		return nil, errors.WithStack(err)
	}

	book.Filepath = newFolderPath
	book.UpdatedAt = now
	oldPrefix := oldFolderPath + string(os.PathSeparator)
	for _, file := range files {
		if strings.HasPrefix(file.Filepath, oldPrefix) {
			file.Filepath = newFolderPath + strings.TrimPrefix(file.Filepath, oldFolderPath)
			file.UpdatedAt = now
		}
		for _, t := range file.Tracks {
			if strings.HasPrefix(t.Filepath, oldPrefix) {
				t.Filepath = newFolderPath + strings.TrimPrefix(t.Filepath, oldFolderPath)
			}
		}
	}

	return slices.DeleteFunc(slices.Concat(bookIDs, fileBookIDs), func(id int) bool { return id == book.ID }), nil
}

// underFolder limits q to rows whose filepath is folder or inside it. It
// compares bytes instead of using LIKE, which folds ASCII case and would need
// its wildcards escaped: every path that starts with folder and a separator
// sorts at or after that prefix and before folder followed by the byte after
// the separator. A range can also use the filepath index.
func underFolder(q *bun.UpdateQuery, folder string) *bun.UpdateQuery {
	return q.Where("filepath = ? OR (filepath >= ? AND filepath < ?)",
		folder,
		folder+string(os.PathSeparator),
		folder+string(os.PathSeparator+1))
}

// isFileAtLibraryRoot reports whether the file's parent directory is one of
// the library's configured root paths — i.e. the file was dropped at the
// library root rather than living inside an organized book folder.
func isFileAtLibraryRoot(filePath string, libraryPaths []*models.LibraryPath) bool {
	return isLibraryRoot(filepath.Dir(filePath), libraryPaths)
}

// cleanUpStaleRootLevelBookFolder removes the synthetic book folder that
// scan_unified.go may have created to hold an early book sidecar. It's only
// safe to call after root-level file organization has relocated the media
// files (and any cover sidecars) to the new folder — at that point the old
// folder should contain nothing but the stale book metadata.json.
//
// Missing directory or non-empty directory (e.g. user dropped extra files
// in there) are both logged and tolerated: we only clean up what we know we
// put there.
func (svc *Service) cleanUpStaleRootLevelBookFolder(ctx context.Context, oldBookPath string) {
	log := logger.FromContext(ctx)

	if oldBookPath == "" {
		return
	}

	info, err := os.Stat(oldBookPath)
	if err != nil || !info.IsDir() {
		return
	}

	staleSidecarPath := sidecar.BookSidecarPath(oldBookPath)
	if staleSidecarPath != "" {
		if err := os.Remove(staleSidecarPath); err != nil && !os.IsNotExist(err) {
			log.Warn("failed to remove stale book sidecar", logger.Data{
				"path":  staleSidecarPath,
				"error": err.Error(),
			})
		}
	}

	if err := os.Remove(oldBookPath); err != nil && !os.IsNotExist(err) {
		log.Warn("failed to remove stale book folder", logger.Data{
			"path":  oldBookPath,
			"error": err.Error(),
		})
	}
}

// CreateAuthor creates a book-author association.
func (svc *Service) CreateAuthor(ctx context.Context, author *models.Author) error {
	_, err := svc.db.
		NewInsert().
		Model(author).
		Returning("*").
		Exec(ctx)
	return errors.WithStack(err)
}

// CreateNarrator creates a file-narrator association.
func (svc *Service) CreateNarrator(ctx context.Context, narrator *models.Narrator) error {
	_, err := svc.db.
		NewInsert().
		Model(narrator).
		Returning("*").
		Exec(ctx)
	return errors.WithStack(err)
}

// DeleteAuthors deletes all author associations for a book.
func (svc *Service) DeleteAuthors(ctx context.Context, bookID int) error {
	_, err := svc.db.
		NewDelete().
		Model((*models.Author)(nil)).
		Where("book_id = ?", bookID).
		Exec(ctx)
	return errors.WithStack(err)
}

// DeleteAuthorsByID deletes the given author associations of bookID. Rows of
// another book are left alone.
func (svc *Service) DeleteAuthorsByID(ctx context.Context, bookID int, ids []int) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := svc.db.
		NewDelete().
		Model((*models.Author)(nil)).
		Where("book_id = ?", bookID).
		Where("id IN (?)", bun.List(ids)).
		Exec(ctx)
	return errors.WithStack(err)
}

// CreateBookSeries creates a book-series association.
func (svc *Service) CreateBookSeries(ctx context.Context, bookSeries *models.BookSeries) error {
	_, err := svc.db.
		NewInsert().
		Model(bookSeries).
		Returning("*").
		Exec(ctx)
	return errors.WithStack(err)
}

// DeleteBookSeries deletes all series associations for a book.
func (svc *Service) DeleteBookSeries(ctx context.Context, bookID int) error {
	_, err := svc.db.
		NewDelete().
		Model((*models.BookSeries)(nil)).
		Where("book_id = ?", bookID).
		Exec(ctx)
	return errors.WithStack(err)
}

// GetBookSeriesForBook returns all series associations for a book.
func (svc *Service) GetBookSeriesForBook(ctx context.Context, bookID int) ([]*models.BookSeries, error) {
	var bookSeries []*models.BookSeries
	err := svc.db.
		NewSelect().
		Model(&bookSeries).
		Relation("Series").
		Where("bs.book_id = ?", bookID).
		Order("bs.sort_order ASC").
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return bookSeries, nil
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

// FindOrCreateSeries finds an existing series or creates a new one (case-insensitive match).
// This is duplicated from series service to avoid import cycles.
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

	// Try to find existing series (case-insensitive)
	series := &models.Series{}
	err := svc.db.
		NewSelect().
		Model(series).
		Where("s.name = ? COLLATE NOCASE AND s.library_id = ?", name, libraryID).
		Scan(ctx)
	if err == nil {
		return series, svc.raiseSeriesNameSource(ctx, series, nameSource)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, errors.WithStack(err)
	}

	// Resolve Aliases so a variant spelling attaches the canonical Series
	// instead of creating a duplicate. Identify relies on this to treat an
	// aliased name as the same membership.
	if resourceID, aliasErr := aliases.FindResourceIDByAlias(ctx, svc.db, aliases.SeriesConfig, name, libraryID); aliasErr == nil {
		series = &models.Series{}
		if err := svc.db.NewSelect().Model(series).Where("s.id = ?", resourceID).Scan(ctx); err != nil {
			return nil, errors.WithStack(err)
		}
		return series, svc.raiseSeriesNameSource(ctx, series, nameSource)
	}

	// Create new series
	now := time.Now()
	series = &models.Series{
		LibraryID:      libraryID,
		Name:           name,
		NameSource:     nameSource,
		SortName:       sortname.ForTitle(name),
		SortNameSource: models.DataSourceFilepath,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	_, err = svc.db.
		NewInsert().
		Model(series).
		Returning("*").
		Exec(ctx)
	// Another request may have created the same series between the lookup and
	// the insert; fetch that row instead.
	return database.RetrieveOnUniqueViolation(series, errors.WithStack(err), func() (*models.Series, error) {
		existing := &models.Series{}
		if err := svc.db.NewSelect().Model(existing).Where("s.name = ? COLLATE NOCASE AND s.library_id = ?", name, libraryID).Scan(ctx); err != nil {
			return nil, errors.WithStack(err)
		}
		return existing, nil
	})
}

// raiseSeriesNameSource lowers name_source's priority number to nameSource
// when the caller's source outranks the stored one. It never touches the
// Book's membership provenance (books.series_source).
func (svc *Service) raiseSeriesNameSource(ctx context.Context, series *models.Series, nameSource string) error {
	if models.GetDataSourcePriority(nameSource) >= models.GetDataSourcePriority(series.NameSource) {
		return nil
	}
	series.NameSource = nameSource
	series.UpdatedAt = time.Now()
	_, err := svc.db.NewUpdate().Model(series).Column("name_source", "updated_at").WherePK().Exec(ctx)
	return errors.WithStack(err)
}

// CleanupOrphanedSeries deletes series with no books and returns the IDs of
// deleted series. Callers must pass the returned IDs to
// searchService.DeleteFromSeriesIndex to keep series_fts in sync, which
// CleanupOrphanedEntities does. It lives here rather than in pkg/series
// because pkg/series imports pkg/books.
func (svc *Service) CleanupOrphanedSeries(ctx context.Context) ([]int, error) {
	deletedIDs := []int{}
	// What an import has found or created and not linked yet is left
	// alone (orphanguard).
	err := orphanguard.Exclude(svc.db, orphanguard.Series, func(pinned []int) error {
		q := svc.db.NewDelete().
			Model((*models.Series)(nil)).
			Where("id NOT IN (SELECT DISTINCT series_id FROM book_series)")
		if len(pinned) > 0 {
			q = q.Where("id NOT IN (?)", bun.List(pinned))
		}
		return q.Returning("id").Scan(ctx, &deletedIDs)
	})
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return deletedIDs, nil
}

// CreateBookGenre creates a book-genre association.
func (svc *Service) CreateBookGenre(ctx context.Context, bookGenre *models.BookGenre) error {
	_, err := svc.db.
		NewInsert().
		Model(bookGenre).
		Returning("*").
		Exec(ctx)
	return errors.WithStack(err)
}

// DeleteBookGenres deletes all genre associations for a book.
func (svc *Service) DeleteBookGenres(ctx context.Context, bookID int) error {
	_, err := svc.db.
		NewDelete().
		Model((*models.BookGenre)(nil)).
		Where("book_id = ?", bookID).
		Exec(ctx)
	return errors.WithStack(err)
}

// CreateBookTag creates a book-tag association.
func (svc *Service) CreateBookTag(ctx context.Context, bookTag *models.BookTag) error {
	_, err := svc.db.
		NewInsert().
		Model(bookTag).
		Returning("*").
		Exec(ctx)
	return errors.WithStack(err)
}

// DeleteBookTags deletes all tag associations for a book.
func (svc *Service) DeleteBookTags(ctx context.Context, bookID int) error {
	_, err := svc.db.
		NewDelete().
		Model((*models.BookTag)(nil)).
		Where("book_id = ?", bookID).
		Exec(ctx)
	return errors.WithStack(err)
}

// BulkCreateAuthors creates multiple book-author associations in a single query.
// Returns nil if the slice is empty.
func (svc *Service) BulkCreateAuthors(ctx context.Context, authors []*models.Author) error {
	if len(authors) == 0 {
		return nil
	}
	_, err := svc.db.NewInsert().Model(&authors).Exec(ctx)
	return errors.WithStack(err)
}

// BulkCreateNarrators creates multiple file-narrator associations in a single query.
// Returns nil if the slice is empty.
func (svc *Service) BulkCreateNarrators(ctx context.Context, narrators []*models.Narrator) error {
	if len(narrators) == 0 {
		return nil
	}
	_, err := svc.db.NewInsert().Model(&narrators).Exec(ctx)
	return errors.WithStack(err)
}

// BulkCreateBookGenres creates multiple book-genre associations in a single query.
// Returns nil if the slice is empty.
func (svc *Service) BulkCreateBookGenres(ctx context.Context, bookGenres []*models.BookGenre) error {
	if len(bookGenres) == 0 {
		return nil
	}
	_, err := svc.db.NewInsert().Model(&bookGenres).Exec(ctx)
	return errors.WithStack(err)
}

// BulkCreateBookTags creates multiple book-tag associations in a single query.
// Returns nil if the slice is empty.
func (svc *Service) BulkCreateBookTags(ctx context.Context, bookTags []*models.BookTag) error {
	if len(bookTags) == 0 {
		return nil
	}
	_, err := svc.db.NewInsert().Model(&bookTags).Exec(ctx)
	return errors.WithStack(err)
}

// BulkCreateBookSeries creates multiple book-series associations in a single query.
// Returns nil if the slice is empty.
func (svc *Service) BulkCreateBookSeries(ctx context.Context, bookSeries []*models.BookSeries) error {
	if len(bookSeries) == 0 {
		return nil
	}
	_, err := svc.db.NewInsert().Model(&bookSeries).Exec(ctx)
	return errors.WithStack(err)
}

// NormalizeFileIdentifiers are copies of fileIdentifiers as they're
// stored: types trimmed, values canonicalized with
// identifiers.NormalizeValue, and one per File and type, the last, in the
// place of the first. dropped, when set, is told of each one left out.
func NormalizeFileIdentifiers(fileIdentifiers []*models.FileIdentifier, dropped func(dropped, kept *models.FileIdentifier)) []*models.FileIdentifier {
	type key struct {
		FileID int
		Type   string
	}
	indexByKey := make(map[key]int, len(fileIdentifiers))
	deduped := make([]*models.FileIdentifier, 0, len(fileIdentifiers))
	for _, fi := range fileIdentifiers {
		clone := *fi
		clone.Type = strings.TrimSpace(fi.Type)
		clone.Value = identifiers.NormalizeValue(clone.Type, fi.Value)
		k := key{FileID: clone.FileID, Type: clone.Type}
		if existingIdx, ok := indexByKey[k]; ok {
			if dropped != nil {
				dropped(deduped[existingIdx], &clone)
			}
			deduped[existingIdx] = &clone
			continue
		}
		indexByKey[k] = len(deduped)
		deduped = append(deduped, &clone)
	}
	return deduped
}

// BulkCreateFileIdentifiers creates multiple file identifier records in a
// single query. Identifier values are canonicalized via
// identifiers.NormalizeValue before insert. Defensively dedupes by type
// (last-wins) so a misbehaving caller never trips the UNIQUE(file_id, type)
// constraint; each dropped duplicate is logged at warn level so upstream
// bugs are visible. Returns nil if the slice is empty after dedupe.
func (svc *Service) BulkCreateFileIdentifiers(ctx context.Context, fileIdentifiers []*models.FileIdentifier) error {
	if len(fileIdentifiers) == 0 {
		return nil
	}
	log := logger.FromContext(ctx)
	now := time.Now()
	deduped := NormalizeFileIdentifiers(fileIdentifiers, func(dropped, kept *models.FileIdentifier) {
		log.Warn("dropping duplicate file identifier of same type", logger.Data{
			"file_id":        kept.FileID,
			"type":           kept.Type,
			"dropped_value":  dropped.Value,
			"dropped_source": dropped.Source,
			"kept_value":     kept.Value,
			"kept_source":    kept.Source,
		})
	})
	for _, fi := range deduped {
		// Bun inserts a zero time.Time rather than omitting it, so the
		// column DEFAULT never applies.
		if fi.CreatedAt.IsZero() {
			fi.CreatedAt = now
		}
		if fi.UpdatedAt.IsZero() {
			fi.UpdatedAt = now
		}
	}
	if len(deduped) == 0 {
		return nil
	}
	_, err := svc.db.NewInsert().Model(&deduped).Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	// Recompute review state for every file whose identifiers changed.
	seenFiles := make(map[int]struct{}, len(deduped))
	for _, fi := range deduped {
		if _, ok := seenFiles[fi.FileID]; ok {
			continue
		}
		seenFiles[fi.FileID] = struct{}{}
		svc.RecomputeReviewedForFile(ctx, fi.FileID)
	}
	return nil
}

// DeleteNarratorsForFile deletes all narrators for a file.
func (svc *Service) DeleteNarratorsForFile(ctx context.Context, fileID int) (int, error) {
	result, err := svc.db.NewDelete().
		Model((*models.Narrator)(nil)).
		Where("file_id = ?", fileID).
		Exec(ctx)
	if err != nil {
		return 0, errors.WithStack(err)
	}
	n, _ := result.RowsAffected()
	return int(n), nil
}

// DeleteChaptersForFile deletes all chapters for a file. It repeats
// chapters.Service.DeleteChaptersForFile because pkg/chapters imports this
// package, so this one cannot import it.
func (svc *Service) DeleteChaptersForFile(ctx context.Context, fileID int) error {
	_, err := svc.db.NewDelete().
		Model((*models.Chapter)(nil)).
		Where("file_id = ?", fileID).
		Exec(ctx)
	return errors.WithStack(err)
}

// DeleteIdentifiersForFile deletes all identifiers for a file.
func (svc *Service) DeleteIdentifiersForFile(ctx context.Context, fileID int) (int, error) {
	result, err := svc.db.NewDelete().
		Model((*models.FileIdentifier)(nil)).
		Where("file_id = ?", fileID).
		Exec(ctx)
	if err != nil {
		return 0, errors.WithStack(err)
	}
	n, _ := result.RowsAffected()
	return int(n), nil
}

// DeleteFile deletes a file and its associated records (narrators, identifiers, chapters cascade via FK).
func (svc *Service) DeleteFile(ctx context.Context, fileID int) error {
	_, err := svc.db.NewDelete().
		Model((*models.File)(nil)).
		Where("id = ?", fileID).
		Exec(ctx)
	return errors.WithStack(err)
}

// DeleteFilesByIDs batch-deletes files and their associated records (cascade via FK).
// Returns nil if fileIDs is empty.
func (svc *Service) DeleteFilesByIDs(ctx context.Context, fileIDs []int) error {
	if len(fileIDs) == 0 {
		return nil
	}
	// Narrators, identifiers, chapters cascade via FK.
	_, err := svc.db.NewDelete().
		Model((*models.File)(nil)).
		Where("id IN (?)", bun.List(fileIDs)).
		Exec(ctx)
	return errors.WithStack(err)
}

// PromoteSupplementToMain promotes a supplement file to a main file.
// Used during scan cleanup when the last main file is deleted but a promotable supplement exists.
// A scan read only the supplement's name, so its stored mtime is cleared and
// the next scan reads the File in full instead of skipping it as unchanged.
func (svc *Service) PromoteSupplementToMain(ctx context.Context, fileID int) error {
	_, err := svc.db.NewUpdate().
		Model((*models.File)(nil)).
		Set("file_role = ?", models.FileRoleMain).
		Set("file_modified_at = NULL").
		Where("id = ?", fileID).
		Exec(ctx)
	return errors.WithStack(err)
}

// ListFilesForLibrary returns all main files for a library. The full scan
// uses ListAllFilesForLibrary instead, since its orphan cleanup also removes
// supplements whose files are gone.
func (svc *Service) ListFilesForLibrary(ctx context.Context, libraryID int) ([]*models.File, error) {
	var files []*models.File
	err := svc.db.NewSelect().
		Model(&files).
		Where("library_id = ?", libraryID).
		Where("file_role = ?", models.FileRoleMain).
		Scan(ctx)
	return files, errors.WithStack(err)
}

// ListAllFilesForLibrary returns all files (main and supplement) for a library.
// Used to preload the scan cache so the path-based scan walk can detect
// supplement files that share scannable extensions (e.g. .pdf) with main files
// and skip them instead of trying to re-create them as main files.
func (svc *Service) ListAllFilesForLibrary(ctx context.Context, libraryID int) ([]*models.File, error) {
	var files []*models.File
	err := svc.db.NewSelect().
		Model(&files).
		Relation("Tracks", orderTracks).
		Where("f.library_id = ?", libraryID).
		Scan(ctx)
	return files, errors.WithStack(err)
}

// DeleteBook deletes a book and all its associated records.
// All child records (files, authors, book_series, book_genres, book_tags) cascade via FK.
// File children (narrators, identifiers, chapters) cascade from files via FK.
// It keeps users' Read-throughs of the Book, as DeleteBooksByIDs does
// (ADR 0015).
func (svc *Service) DeleteBook(ctx context.Context, bookID int) error {
	return svc.DeleteBooksByIDs(ctx, []int{bookID})
}

// DeleteBooksByIDs deletes multiple books and all their associated records.
// All child records cascade via FK, except users' Read-throughs, which
// outlive their Book as Unlinked Read-throughs, with a copy of its title,
// authors, and identifiers (ADRs 0015 and 0034).
func (svc *Service) DeleteBooksByIDs(ctx context.Context, bookIDs []int) error {
	if len(bookIDs) == 0 {
		return nil
	}
	return errors.WithStack(svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		if err := reading.UnlinkBooks(ctx, tx, bookIDs); err != nil {
			return err
		}
		_, err := tx.NewDelete().
			Model((*models.Book)(nil)).
			Where("id IN (?)", bun.List(bookIDs)).
			Exec(ctx)
		return errors.WithStack(err)
	}))
}

// DeleteOrphanedBookChildren removes all child rows (files, authors, book_series,
// book_genres, book_tags, list_books) that reference a book_id whose book row no
// longer exists. File-scoped children (narrators, identifiers, chapters, fingerprints)
// cascade from file deletion via FK. This handles the case where a book row was
// previously deleted without FK enforcement, leaving orphaned children behind.
func (svc *Service) DeleteOrphanedBookChildren(ctx context.Context, bookID int) error {
	// Delete files first — their FK children (narrators, identifiers, chapters,
	// fingerprints) cascade automatically.
	_, err := svc.db.NewDelete().
		Model((*models.File)(nil)).
		Where("book_id = ?", bookID).
		Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}

	// Delete book-scoped join rows that may remain from before FK enforcement.
	// With FK enforcement ON, deleting these rows with a non-existent book_id is
	// safe — they are orphans by definition.
	if _, err = svc.db.NewDelete().Model((*models.Author)(nil)).Where("book_id = ?", bookID).Exec(ctx); err != nil {
		return errors.WithStack(err)
	}
	if _, err = svc.db.NewDelete().Model((*models.BookSeries)(nil)).Where("book_id = ?", bookID).Exec(ctx); err != nil {
		return errors.WithStack(err)
	}
	if _, err = svc.db.NewDelete().Model((*models.BookGenre)(nil)).Where("book_id = ?", bookID).Exec(ctx); err != nil {
		return errors.WithStack(err)
	}
	if _, err = svc.db.NewDelete().Model((*models.BookTag)(nil)).Where("book_id = ?", bookID).Exec(ctx); err != nil {
		return errors.WithStack(err)
	}
	if _, err = svc.db.NewDelete().Model((*models.ListBook)(nil)).Where("book_id = ?", bookID).Exec(ctx); err != nil {
		return errors.WithStack(err)
	}

	return nil
}

// DeleteBookAndFilesResult contains the results of deleting a book and its files.
type DeleteBookAndFilesResult struct {
	FilesDeleted int
}

// DeleteBookAndFiles deletes a book and all its files from both disk and database.
// If library.OrganizeFileStructure is true and the book owns its directory, the
// entire directory is deleted.
// Otherwise, each file is deleted individually with its cover and sidecar.
// Either way, the folders the book leaves empty go too (removeEmptiedFolders).
func (svc *Service) DeleteBookAndFiles(ctx context.Context, bookID int, library *models.Library) (*DeleteBookAndFilesResult, error) {
	result := &DeleteBookAndFilesResult{}

	// Load book with files
	var book models.Book
	err := svc.db.NewSelect().
		Model(&book).
		Relation("Files").
		Where("b.id = ?", bookID).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errcodes.NotFound("Book")
		}
		return nil, errors.WithStack(err)
	}

	result.FilesDeleted = len(book.Files)

	// Delete files from disk first (before DB transaction)
	ownsDir, err := svc.bookOwnsDirectory(ctx, &book)
	if err != nil {
		return nil, err
	}
	if library.OrganizeFileStructure && ownsDir {
		// Organized structure: delete entire book directory
		if err := os.RemoveAll(book.Filepath); err != nil && !os.IsNotExist(err) {
			return nil, errors.Wrap(err, "failed to delete book directory")
		}
		// An audiobook File moved here from another Book may keep Tracks
		// in that Book's folder.
		for _, file := range book.Files {
			if !models.IsAudiobookFileType(file.FileType) {
				continue
			}
			if err := svc.deleteFileFromDisk(ctx, file); err != nil {
				return nil, errors.Wrap(err, "failed to delete file from disk")
			}
		}
	} else {
		// Resolve the book sidecar while its files still exist, then delete
		// each file individually with its cover and sidecar, and the book
		// sidecar last (best effort). Left behind, a book sidecar would hand
		// this book's metadata to the next file with that name.
		bookSidecar := sidecar.BookSidecarPathForBook(&book)
		for _, file := range book.Files {
			if err := svc.deleteFileFromDisk(ctx, file); err != nil {
				return nil, errors.Wrap(err, "failed to delete file from disk")
			}
		}
		if bookSidecar != "" {
			_ = os.Remove(bookSidecar)
		}
	}

	// Delete book from database (cascades to files and associations)
	if err := svc.DeleteBook(ctx, bookID); err != nil {
		return nil, err
	}

	libraryPaths, err := svc.listAllLibraryPaths(ctx)
	if err != nil {
		return nil, err
	}
	dirs := []string{book.Filepath}
	for _, file := range book.Files {
		dirs = append(dirs, filepath.Dir(file.Filepath))
	}
	removeEmptiedFolders(dirs, libraryPaths)

	return result, nil
}

// removeEmptiedFolders removes, best effort, the folders that deleting a
// Book's files left empty: each of dirs, then each parent up to the library
// path it is under, as a scan does once a Book's files are gone from disk. A
// folder holding only fileutils.DirectoryCleanupPatterns files counts as
// empty, no library's root is ever removed, and nothing outside every
// library path is. A dir already gone, like a Book
// folder removed whole or a deleted file a Book was keyed by, starts the
// climb at its nearest folder still on disk.
func removeEmptiedFolders(dirs []string, libraryPaths []*models.LibraryPath) {
	var starts []string
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		if dir = filepath.Clean(dir); !slices.Contains(starts, dir) {
			starts = append(starts, dir)
		}
	}
	// Deepest first, so a folder has lost its emptied subfolders by its turn.
	sep := string(filepath.Separator)
	slices.SortFunc(starts, func(a, b string) int {
		return strings.Count(b, sep) - strings.Count(a, sep)
	})

	patterns := fileutils.DirectoryCleanupPatterns()
	for _, dir := range starts {
		// The innermost library path containing dir, of any library, so a
		// climb never removes a library path nested in another.
		root := ""
		for _, lp := range libraryPaths {
			lpPath := filepath.Clean(lp.Filepath)
			if fileutils.IsWithin(dir, lpPath) && len(lpPath) > len(root) {
				root = lpPath
			}
		}
		if root == "" {
			// Not in a library: none of Shisho's to clean up.
			continue
		}
		for dir != root {
			if _, err := os.Stat(dir); !os.IsNotExist(err) {
				break
			}
			dir = filepath.Dir(dir)
		}
		_ = fileutils.CleanupEmptyParentDirectories(dir, root, patterns...)
	}
}

// deleteFileFromDisk deletes a file and its associated cover and sidecar from
// disk. An audiobook File's every Track goes, its Tracks loaded when file
// lacks them, and so do the disc folders they leave empty; its Book's own
// folder is the caller's to clean up.
func (svc *Service) deleteFileFromDisk(ctx context.Context, file *models.File) error {
	tracks := file.Tracks
	if tracks == nil && models.IsAudiobookFileType(file.FileType) {
		if err := svc.db.NewSelect().Model(&tracks).Where("ft.file_id = ?", file.ID).Scan(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	paths := []string{file.Filepath}
	for _, t := range tracks {
		if t.Filepath != file.Filepath {
			paths = append(paths, t.Filepath)
		}
	}
	for _, path := range paths {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return errors.Wrap(err, "failed to delete main file")
		}
	}

	// Delete cover image if exists (best effort). The cover lives alongside
	// the file for both root-level and directory-backed books, so
	// filepath.Dir(file.Filepath) is always the cover dir regardless of
	// whether the main file exists on disk.
	if file.CoverImageFilename != nil && *file.CoverImageFilename != "" {
		coverPath := covers.FileCoverPath(file)
		_ = os.Remove(coverPath)
	}

	// Delete sidecar file if exists (best effort)
	sidecarPath := file.Filepath + ".metadata.json"
	_ = os.Remove(sidecarPath)

	// Disc folders the Tracks leave empty go too (best effort), never any
	// library's root that happens to be named like one.
	if models.IsAudiobookFileType(file.FileType) {
		var roots []string
		if err := svc.db.NewSelect().Model((*models.LibraryPath)(nil)).Column("lp.filepath").
			Scan(ctx, &roots); err != nil {
			return errors.WithStack(err)
		}
		for _, path := range paths {
			dir := filepath.Dir(path)
			if !models.IsDiscFolder(filepath.Base(dir), filepath.Base(filepath.Dir(dir))) || slices.ContainsFunc(roots, func(root string) bool {
				return filepath.Clean(root) == filepath.Clean(dir)
			}) {
				continue
			}
			_, _ = fileutils.CleanupEmptyDirectory(dir, fileutils.DirectoryCleanupPatterns()...)
		}
	}

	return nil
}

// DeleteBooksAndFilesResult contains the results of bulk book deletion.
type DeleteBooksAndFilesResult struct {
	BooksDeleted int
	FilesDeleted int
}

// DistinctFileLanguages returns distinct non-null language values for files in a library.
func (svc *Service) DistinctFileLanguages(ctx context.Context, libraryID int) ([]string, error) {
	var languages []string
	err := svc.db.NewSelect().
		TableExpr("files AS f").
		ColumnExpr("DISTINCT f.language").
		Where("f.library_id = ?", libraryID).
		Where("f.language IS NOT NULL").
		Where("f.language != ''").
		OrderExpr("f.language ASC").
		Scan(ctx, &languages)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return languages, nil
}

// DeleteBooksAndFiles deletes multiple books and all their files from disk and database.
func (svc *Service) DeleteBooksAndFiles(ctx context.Context, bookIDs []int, library *models.Library) (*DeleteBooksAndFilesResult, error) {
	result := &DeleteBooksAndFilesResult{}

	for _, bookID := range bookIDs {
		bookResult, err := svc.DeleteBookAndFiles(ctx, bookID, library)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to delete book %d", bookID)
		}
		result.BooksDeleted++
		result.FilesDeleted += bookResult.FilesDeleted
	}

	return result, nil
}

// DeleteFileAndCleanupResult contains the results of deleting a file.
type DeleteFileAndCleanupResult struct {
	BookDeleted    bool
	BookID         int
	PromotedFileID *int // ID of supplement file that was promoted to main, if any
}

// DeleteFileAndCleanup deletes a file from disk and database.
// If this was the last main file in the book, it checks if any supplement files can be
// promoted to main (based on supportedTypes). If a promotable supplement exists, the oldest
// one is promoted. If no promotable supplements exist, the book and remaining files are deleted.
// When the book is deleted, the folders it leaves empty go too
// (removeEmptiedFolders).
func (svc *Service) DeleteFileAndCleanup(ctx context.Context, fileID int, supportedTypes map[string]struct{}) (*DeleteFileAndCleanupResult, error) {
	result := &DeleteFileAndCleanupResult{}

	// Load file with book
	var file models.File
	err := svc.db.NewSelect().
		Model(&file).
		Relation("Book").
		Where("f.id = ?", fileID).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errcodes.NotFound("File")
		}
		return nil, errors.WithStack(err)
	}

	result.BookID = file.BookID

	// Delete file from disk
	if err := svc.deleteFileFromDisk(ctx, &file); err != nil {
		return nil, err
	}

	// The File's record is deleted only when its Book stays. When the Book
	// goes too, deleting it takes its Files, so users' Read-throughs of it
	// keep the File's identifiers (ADR 0034).
	deleteRecord := func() error {
		if err := svc.DeleteFile(ctx, fileID); err != nil {
			return err
		}
		// A book keyed by the deleted file takes a remaining file as its key.
		return rekeyBooksAwayFromFiles(ctx, svc.db, []*models.File{&file})
	}

	// Check if book has any other main files
	countOtherMains := func() (int, error) {
		n, err := svc.db.NewSelect().
			Model((*models.File)(nil)).
			Where("book_id = ?", file.BookID).
			Where("id != ?", fileID).
			Where("file_role = ?", models.FileRoleMain).
			Count(ctx)
		return int(n), errors.WithStack(err)
	}
	mainCount, err := countOtherMains()
	if err != nil {
		return nil, err
	}

	if mainCount > 0 {
		if err := deleteRecord(); err != nil {
			return nil, err
		}
		// Another delete may have counted this file and taken the others
		// meanwhile, which makes this one the last after all.
		if mainCount, err = countOtherMains(); err != nil {
			return nil, err
		}
		if mainCount > 0 {
			// Other main files exist, nothing more to do
			return result, nil
		}
	}

	// No main files remain - check if we can promote a supplement
	var supplements []models.File
	err = svc.db.NewSelect().
		Model(&supplements).
		Where("book_id = ?", file.BookID).
		Where("id != ?", fileID).
		Where("file_role = ?", models.FileRoleSupplement).
		Order("created_at ASC"). // Oldest first
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	if len(supplements) > 0 {
		// Find the first supplement with a supported file type
		var toPromote *models.File
		for i := range supplements {
			if _, supported := supportedTypes[supplements[i].FileType]; supported {
				toPromote = &supplements[i]
				break
			}
		}

		if toPromote != nil {
			if err := deleteRecord(); err != nil {
				return nil, err
			}
			// Promote this supplement to main. Clearing its stored mtime
			// makes the scan that follows read it in full.
			_, err = svc.db.NewUpdate().
				Model(toPromote).
				Set("file_role = ?", models.FileRoleMain).
				Set("file_modified_at = NULL").
				WherePK().
				Exec(ctx)
			if err != nil {
				return nil, errors.WithStack(err)
			}
			result.PromotedFileID = &toPromote.ID
			return result, nil
		}

		// No promotable supplements - delete all remaining files from disk;
		// deleting the book deletes their records.
		for i := range supplements {
			if err := svc.deleteFileFromDisk(ctx, &supplements[i]); err != nil {
				return nil, err
			}
		}
	}

	// Delete the book, and with it its files' records
	if err := svc.DeleteBook(ctx, file.BookID); err != nil {
		return nil, err
	}
	result.BookDeleted = true

	// Remove the folders the Book leaves empty, never a library root.
	libraryPaths, err := svc.listAllLibraryPaths(ctx)
	if err != nil {
		return nil, err
	}
	dirs := []string{filepath.Dir(file.Filepath)}
	if file.Book != nil {
		dirs = append(dirs, file.Book.Filepath)
	}
	for i := range supplements {
		dirs = append(dirs, filepath.Dir(supplements[i].Filepath))
	}
	removeEmptiedFolders(dirs, libraryPaths)

	return result, nil
}

// UpdateManualFileCover writes file's cover columns (name, MIME type, and
// source) only while the file isn't a supplement, in one statement, and
// reports whether it did. Becoming a supplement deletes the cover, so a
// downgrade that commits between a caller's check and this write must not
// be undone by it.
func (svc *Service) UpdateManualFileCover(ctx context.Context, file *models.File) (bool, error) {
	file.UpdatedAt = time.Now()
	res, err := svc.db.
		NewUpdate().
		Model(file).
		Column("cover_image_filename", "cover_mime_type", "cover_source", "updated_at").
		WherePK().
		Where("f.file_role != ?", models.FileRoleSupplement).
		Exec(ctx)
	if err != nil {
		return false, errors.WithStack(err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return false, errors.WithStack(err)
	}
	if rows == 0 {
		return false, nil
	}
	svc.RecomputeReviewedForFile(ctx, file.ID)
	return true, nil
}
