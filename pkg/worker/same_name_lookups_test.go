package worker

import (
	"context"
	"strings"
	"testing"

	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// queryRecorder keeps the SQL of every query run while it is attached.
type queryRecorder struct{ queries []string }

func (r *queryRecorder) BeforeQuery(ctx context.Context, e *bun.QueryEvent) context.Context {
	r.queries = append(r.queries, e.Query)
	return ctx
}

func (r *queryRecorder) AfterQuery(context.Context, *bun.QueryEvent) {}

// The lookups for files beside a path, run for each new, moved, or removed
// file, search the filepath index rather than read every File of a library:
// without statistics SQLite prefers the library_id index, which reads them
// all.
func TestSameNameLookupsUseTheFilepathIndex(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	rec := &queryRecorder{}
	testdb.AddQueryHook(t, tc.db, rec)

	_, err := tc.worker.bookPathOfSameNamedFile(tc.ctx, 1, "/lib/Story.pdf")
	require.NoError(t, err)
	_, err = tc.bookService.CoverNamedInFolder(tc.ctx, "/lib", "Story.epub.cover.png", 1)
	require.NoError(t, err)
	_, err = tc.bookService.OtherBookNamesSidecar(tc.ctx, "/lib/Story.metadata.json", 1)
	require.NoError(t, err)

	var checked int
	for _, query := range rec.queries {
		var want string
		switch {
		case strings.Contains(query, `FROM "files"`):
			want = "INDEX ux_files_filepath_library_id (filepath>? AND filepath<?)"
		case strings.Contains(query, `FROM "books"`) && strings.Contains(query, "filepath >="):
			want = "INDEX ux_books_filepath_library_id (filepath>? AND filepath<?)"
		default:
			continue
		}
		checked++
		rows, err := tc.db.QueryContext(tc.ctx, "EXPLAIN QUERY PLAN "+query)
		require.NoError(t, err)
		var plan []string
		for rows.Next() {
			var id, parent, notUsed int
			var detail string
			require.NoError(t, rows.Scan(&id, &parent, &notUsed, &detail))
			plan = append(plan, detail)
		}
		require.NoError(t, rows.Err())
		require.NoError(t, rows.Close())
		assert.Contains(t, strings.Join(plan, "\n"), want, query)
	}
	assert.Equal(t, 4, checked)
}
