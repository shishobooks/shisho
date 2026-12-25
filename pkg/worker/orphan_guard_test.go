package worker

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/orphanguard"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// An import finds or creates what a Book links to before linking it, so a
// cleanup that runs in between, as a Scan's does while an Upload adds Books,
// must leave those alone until the import ends.
func TestOrphanCleanup_LeavesWhatAnImportResolved(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	tc.createLibrary([]string{testgen.TempLibraryDir(t)})
	w := tc.worker
	library := &models.Library{}
	require.NoError(t, tc.db.NewSelect().Model(library).Limit(1).Scan(tc.ctx))

	ctx, end := orphanguard.Begin(tc.ctx, tc.db)
	person, err := w.personService.FindOrCreatePerson(ctx, "New Author", library.ID)
	require.NoError(t, err)
	genre, err := w.genreService.FindOrCreateGenre(ctx, "New Genre", library.ID)
	require.NoError(t, err)
	tag, err := w.tagService.FindOrCreateTag(ctx, "New Tag", library.ID)
	require.NoError(t, err)
	publisher, err := w.publisherService.FindOrCreatePublisher(ctx, "New Press", library.ID)
	require.NoError(t, err)
	series, err := w.seriesService.FindOrCreateSeries(ctx, "New Saga", library.ID, models.DataSourceManual)
	require.NoError(t, err)
	// Plugins make series through the books service's copy.
	pluginSeries, err := w.bookService.FindOrCreateSeries(ctx, "Plugin Saga", library.ID, models.DataSourcePlugin)
	require.NoError(t, err)

	rows := []struct {
		table string
		id    int
	}{{"persons", person.ID}, {"genres", genre.ID}, {"tags", tag.ID}, {"publishers", publisher.ID}, {"series", series.ID}, {"series", pluginSeries.ID}}
	count := func(table string, id int) int {
		t.Helper()
		n, err := tc.db.NewSelect().Table(table).Where("id = ?", id).Count(tc.ctx)
		require.NoError(t, err)
		return int(n)
	}

	w.cleanupOrphanedEntities(tc.ctx, w.log)
	for _, r := range rows {
		assert.Equal(t, 1, count(r.table, r.id), "%s kept while the import runs", r.table)
	}

	end()
	w.cleanupOrphanedEntities(tc.ctx, w.log)
	for _, r := range rows {
		assert.Equal(t, 0, count(r.table, r.id), "%s deleted once the import ended unlinked", r.table)
	}
}

// cleanupAfterPersonInsert runs orphan cleanup once, right after the first
// person is made, as a Scan or delete elsewhere might.
type cleanupAfterPersonInsert struct {
	once    sync.Once
	cleanup func()
}

func (h *cleanupAfterPersonInsert) BeforeQuery(ctx context.Context, _ *bun.QueryEvent) context.Context {
	return ctx
}

func (h *cleanupAfterPersonInsert) AfterQuery(_ context.Context, event *bun.QueryEvent) {
	if event.Err == nil && strings.HasPrefix(strings.TrimSpace(event.Query), `INSERT INTO "persons"`) {
		h.once.Do(h.cleanup)
	}
}

// A Scan is an import: a cleanup between making an author and linking it
// leaves the Book its author.
func TestScan_KeepsAnAuthorACleanupRanAfterItWasMade(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	libDir := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libDir})
	bookDir := testgen.CreateSubDir(t, libDir, "Dune")
	testgen.GenerateEPUB(t, bookDir, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})
	testdb.AddQueryHook(t, tc.db, &cleanupAfterPersonInsert{cleanup: func() {
		tc.worker.cleanupOrphanedEntities(tc.ctx, tc.worker.log)
	}})

	require.NoError(t, tc.runScan())
	books := tc.listBooks()
	require.Len(t, books, 1)
	var authors []*models.Author
	require.NoError(t, tc.db.NewSelect().Model(&authors).Relation("Person").Where("book_id = ?", books[0].ID).Scan(tc.ctx))
	require.Len(t, authors, 1)
	assert.Equal(t, "Frank Herbert", authors[0].Person.Name)
}

// A Scan's cache holds what earlier files found, which a cleanup between
// files may have deleted, as when the Book that linked it is deleted
// meanwhile. A later file gets each again, so it links one that exists.
func TestScanCache_FindsAgainWhatACleanupMayHaveDeleted(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	tc.createLibrary([]string{testgen.TempLibraryDir(t)})
	w := tc.worker
	library := &models.Library{}
	require.NoError(t, tc.db.NewSelect().Model(library).Limit(1).Scan(tc.ctx))
	cache := NewScanCache()
	resolve := func(ctx context.Context) map[string]int {
		t.Helper()
		person, err := cache.GetOrCreatePerson(ctx, "New Author", library.ID, w.personService)
		require.NoError(t, err)
		genre, err := cache.GetOrCreateGenre(ctx, "New Genre", library.ID, w.genreService)
		require.NoError(t, err)
		tag, err := cache.GetOrCreateTag(ctx, "New Tag", library.ID, w.tagService)
		require.NoError(t, err)
		publisher, err := cache.GetOrCreatePublisher(ctx, "New Press", library.ID, w.publisherService)
		require.NoError(t, err)
		series, err := cache.GetOrCreateSeries(ctx, "New Saga", library.ID, models.DataSourceManual, w.seriesService)
		require.NoError(t, err)
		return map[string]int{"persons": person.ID, "genres": genre.ID, "tags": tag.ID, "publishers": publisher.ID, "series": series.ID}
	}

	// The first file's import ends without linking them.
	ctx, end := orphanguard.Begin(tc.ctx, tc.db)
	resolve(ctx)
	end()
	w.cleanupOrphanedEntities(tc.ctx, w.log)

	ctx, end = orphanguard.Begin(tc.ctx, tc.db)
	defer end()
	for table, id := range resolve(ctx) {
		n, err := tc.db.NewSelect().Table(table).Where("id = ?", id).Count(tc.ctx)
		require.NoError(t, err)
		assert.EqualValues(t, 1, n, "%s found again", table)
	}
	// Found again, each still counts once.
	assert.Equal(t, 1, cache.PersonCount())
	assert.Equal(t, 1, cache.SeriesCount())
}
