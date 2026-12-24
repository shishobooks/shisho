package worker

import (
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/orphanguard"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

	rows := []struct {
		table string
		id    int
	}{{"persons", person.ID}, {"genres", genre.ID}, {"tags", tag.ID}, {"publishers", publisher.ID}, {"series", series.ID}}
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
