package sortspec

import (
	"fmt"
	"strings"

	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/shishobooks/shisho/pkg/sqliteconn"
)

// OrderClause is one unit of ordering for a Bun query, ready to pass
// to q.OrderExpr(clause.Expression).
//
// Each user-visible sort level produces ONE OrderClause, except the
// series level which expands to four (name, range discriminator, start,
// and endpoint).
//
// Expressions are built from the whitelisted field branches in
// OrderClauses and never embed user input, so no parameter args are
// needed — callers pass Expression directly to OrderExpr.
type OrderClause struct {
	Expression string
}

// OrderClauses maps a parsed sort spec to the SQL ORDER BY clauses
// that implement it on the `books` table (aliased `b` in models.Book's bun tag).
// The Shisho app sorts its copy with the same expressions
// (mobile/ios/Shisho/Core/LibrarySort.swift, and LibrarySort.kt in
// mobile/android/core); change them together.
//
// Every clause includes a NULLS-LAST indicator (`<expr> IS NULL`) so
// books missing the sort key always sit at the end regardless of
// direction. SQLite has no native NULLS LAST.
//
// The reading_status, rating, date_finished, and last_read levels sort on readerID's
// reading data, and are skipped when readerID is nil.
func OrderClauses(levels []SortLevel, readerID *int) []OrderClause {
	if len(levels) == 0 {
		return nil
	}

	out := make([]OrderClause, 0, len(levels)+3) // +3 for the series expansion
	for _, l := range levels {
		switch l.Field {
		case FieldTitle:
			// The uint collation reads numbers by value: v2 before v10.
			out = append(out, nullsLast("b.sort_title COLLATE "+sqliteconn.UintCollation, l.Direction))

		case FieldAuthor:
			// Primary author = authors row for this book with lowest
			// sort_order, tie-broken by authors.id ASC. Books with zero
			// authors sort last via NULLS LAST.
			expr := `(SELECT p.sort_name
                      FROM authors a
                      JOIN persons p ON p.id = a.person_id
                      WHERE a.book_id = b.id
                      ORDER BY a.sort_order ASC, a.id ASC
                      LIMIT 1)`
			out = append(out, nullsLast(expr, l.Direction))

		case FieldSeries:
			// Pick one primary membership by sort order, then sort by its
			// series name and position. Omnibus ranges follow singles in the
			// same series and use the endpoint as a final numeric tie-breaker.
			nameExpr := `(SELECT s.sort_name
                          FROM book_series bs
                          JOIN series s ON s.id = bs.series_id
                          WHERE bs.book_id = b.id
                          ORDER BY bs.sort_order ASC, bs.id ASC
                          LIMIT 1)`
			rangeExpr := primarySeriesValue(`(bs.series_number_end IS NOT NULL)`)
			startExpr := primarySeriesValue("bs.series_number")
			endExpr := primarySeriesValue("COALESCE(bs.series_number_end, bs.series_number)")
			out = append(out,
				nullsLast(nameExpr, l.Direction),
				nullsLast(rangeExpr, DirAsc),
				nullsLast(startExpr, DirAsc),
				nullsLast(endExpr, DirAsc),
			)

		case FieldDateAdded:
			out = append(out, nullsLast("b.created_at", l.Direction))

		case FieldDateReleased:
			out = append(out, nullsLast(newestFileCoalesce("release_date"), l.Direction))

		case FieldPageCount:
			out = append(out, nullsLast(newestFileCoalesce("page_count"), l.Direction))

		case FieldWordCount:
			out = append(out, nullsLast(newestFileCoalesce("word_count"), l.Direction))

		case FieldDuration:
			out = append(out, nullsLast(newestFileCoalesce("audiobook_duration_seconds"), l.Direction))

		case FieldReadingStatus:
			// The rank is never NULL, so it needs no NULLS-LAST term, which
			// would derive the status twice per row.
			if readerID != nil {
				out = append(out, OrderClause{
					Expression: fmt.Sprintf("%s %s", reading.StatusRankExpr(*readerID, "b.id"), strings.ToUpper(string(l.Direction))),
				})
			}

		case FieldRating:
			if readerID != nil {
				out = append(out, nullsLast(reading.RatingUnitsExpr(*readerID, "b.id"), l.Direction))
			}

		case FieldDateFinished:
			if readerID != nil {
				out = append(out, nullsLast(reading.LastFinishedDayExpr(*readerID, "b.id"), l.Direction))
			}

		case FieldLastRead:
			if readerID != nil {
				out = append(out, nullsLast(reading.LastReadExpr(*readerID, "b.id"), l.Direction))
			}
		}
	}
	return out
}

func primarySeriesValue(valueExpr string) string {
	return fmt.Sprintf(`(SELECT %s
                         FROM book_series bs
                         WHERE bs.book_id = b.id
                         ORDER BY bs.sort_order ASC, bs.id ASC
                         LIMIT 1)`, valueExpr)
}

// nullsLast wraps a column/expression with both the NULLS-LAST
// indicator and the chosen direction, producing a single ORDER BY
// fragment like "<expr> IS NULL, <expr> ASC".
//
// The expression is embedded verbatim — callers must ensure it is
// safe (it always is in this package because expressions come from
// whitelisted field branches above).
func nullsLast(expr string, dir Direction) OrderClause {
	return OrderClause{
		Expression: fmt.Sprintf("%s IS NULL, %s %s", expr, expr, strings.ToUpper(string(dir))),
	}
}

// newestFileCoalesce returns an SQL snippet that reads `field` from
// the book's newest file (by f.id DESC), falling back to any file on
// the book with a non-NULL value for that field (also newest first).
// Newer editions are more likely to have the metadata the user cares about.
//
//	COALESCE(
//	  (SELECT f.<field> FROM files f WHERE f.book_id = b.id ORDER BY f.id DESC LIMIT 1),
//	  (SELECT f.<field> FROM files f WHERE f.book_id = b.id AND f.<field> IS NOT NULL ORDER BY f.id DESC LIMIT 1)
//	)
func newestFileCoalesce(field string) string {
	return fmt.Sprintf(
		`COALESCE(
            (SELECT f.%[1]s FROM files f WHERE f.book_id = b.id ORDER BY f.id DESC LIMIT 1),
            (SELECT f.%[1]s FROM files f WHERE f.book_id = b.id AND f.%[1]s IS NOT NULL ORDER BY f.id DESC LIMIT 1)
        )`, field)
}

// BookReleaseDate is a book's release date as the release-date sort reads it,
// for queries that select from books as `b`. Other book lists that order by
// release use it so they agree with the gallery sort.
var BookReleaseDate = newestFileCoalesce("release_date")
