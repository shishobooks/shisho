package reading

import (
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// unlinked records an Unlinked Read-through of Dune by Frank Herbert,
// finished on the days given ("" leaves a day unset), as a dismissed
// KOReader copy's when document is set, and as one a History Import
// brought otherwise.
func (f *statsFixture) unlinked(document, begin, end string) *models.ReadThrough {
	f.t.Helper()
	title := "Dune"
	rt := &models.ReadThrough{
		CreatedAt: time.Now(), UpdatedAt: time.Now(), UserID: f.user.ID,
		BookTitle: &title, BookAuthors: []string{"Frank Herbert"},
		BeginDay: optDay(begin), EndDay: optDay(end), Outcome: models.ReadThroughOutcomeFinished,
	}
	if document != "" {
		rt.KOReaderDocument = &document
	}
	_, err := f.db.NewInsert().Model(rt).Exec(f.ctx)
	require.NoError(f.t, err)
	return rt
}

// unlinkedReadThroughs are the user's Unlinked Read-throughs.
func (f *statsFixture) unlinkedReadThroughs() []*models.ReadThrough {
	f.t.Helper()
	var rts []*models.ReadThrough
	err := f.db.NewSelect().Model(&rts).Where("rt.user_id = ? AND rt.book_id IS NULL", f.user.ID).OrderExpr("rt.id").Scan(f.ctx)
	require.NoError(f.t, err)
	return rts
}

// pairCopy pairs the dismissed KOReader copy document, of Dune by Frank
// Herbert, with the user's other Read-throughs.
func (f *statsFixture) pairCopy(document string) {
	f.t.Helper()
	title := "Dune"
	require.NoError(f.t, NewService(f.db).PairCopy(f.ctx, DismissedCopy{
		UserID: f.user.ID, Document: document, Title: &title, Authors: []string{"Frank Herbert"},
	}))
}

// A dismissed KOReader copy pairs with the user's other Read-throughs of the
// same book by the pairing rule (ADR 0034), not History Import's undated
// rule: a dated pass of the copy's is the same as one with the same days,
// and stays apart from one with no days, which only a History Import pairs.
func TestPairCopy_PairsByTheRuleNotTheUndatedOne(t *testing.T) {
	t.Parallel()

	t.Run("the same days", func(t *testing.T) {
		t.Parallel()
		f := newStatsFixture(t)
		imported := f.unlinked("", "2026-03-01", "2026-03-10")
		f.unlinked("abc", "2026-03-01", "2026-03-10")

		f.pairCopy("abc")

		rts := f.unlinkedReadThroughs()
		require.Len(t, rts, 1, "combined")
		assert.Equal(t, imported.ID, rts[0].ID)
	})

	t.Run("no days", func(t *testing.T) {
		t.Parallel()
		f := newStatsFixture(t)
		imported := f.unlinked("", "", "")
		copied := f.unlinked("abc", "2026-03-01", "2026-03-10")

		f.pairCopy("abc")

		rts := f.unlinkedReadThroughs()
		require.Len(t, rts, 2, "kept apart")
		assert.Equal(t, imported.ID, rts[0].ID)
		assert.Nil(t, rts[0].BeginDay, "it gains no days")
		assert.Nil(t, rts[0].EndDay)
		assert.Equal(t, copied.ID, rts[1].ID)
	})
}
