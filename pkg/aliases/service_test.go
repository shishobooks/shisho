package aliases

import (
	"context"
	"database/sql"
	"testing"

	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

func createTestLibrary(t *testing.T, db *bun.DB) *models.Library {
	t.Helper()
	lib := &models.Library{
		Name:             "Test Library",
		CoverAspectRatio: "book",
	}
	_, err := db.NewInsert().Model(lib).Exec(context.Background())
	require.NoError(t, err)
	return lib
}

func createTestGenre(t *testing.T, db *bun.DB, name string, libraryID int) *models.Genre {
	t.Helper()
	g := &models.Genre{
		LibraryID: libraryID,
		Name:      name,
	}
	_, err := db.NewInsert().Model(g).Exec(context.Background())
	require.NoError(t, err)
	return g
}

func TestAddAlias(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	lib := createTestLibrary(t, db)
	genre := createTestGenre(t, db, "Science Fiction", lib.ID)

	err := svc.AddAlias(ctx, GenreConfig, genre.ID, "Sci-Fi", lib.ID)
	require.NoError(t, err)

	aliases, err := svc.ListAliases(ctx, GenreConfig, genre.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"Sci-Fi"}, aliases)
}

func TestAddAlias_RejectsEmpty(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	lib := createTestLibrary(t, db)
	genre := createTestGenre(t, db, "Science Fiction", lib.ID)

	err := svc.AddAlias(ctx, GenreConfig, genre.ID, "  ", lib.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "empty")
}

func TestAddAlias_RejectsDuplicatePrimaryName(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	lib := createTestLibrary(t, db)
	genre := createTestGenre(t, db, "Science Fiction", lib.ID)

	err := svc.AddAlias(ctx, GenreConfig, genre.ID, "science fiction", lib.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "resource's own name")
}

func TestAddAlias_RejectsConflictWithOtherPrimaryName(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	lib := createTestLibrary(t, db)
	genre := createTestGenre(t, db, "Science Fiction", lib.ID)
	createTestGenre(t, db, "Fantasy", lib.ID)

	err := svc.AddAlias(ctx, GenreConfig, genre.ID, "fantasy", lib.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "existing name")
}

func TestAddAlias_RejectsConflictWithExistingAlias(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	lib := createTestLibrary(t, db)
	genre1 := createTestGenre(t, db, "Science Fiction", lib.ID)
	genre2 := createTestGenre(t, db, "Fantasy", lib.ID)

	err := svc.AddAlias(ctx, GenreConfig, genre1.ID, "SF", lib.ID)
	require.NoError(t, err)

	// Try adding same alias (case-insensitive) to another genre
	err = svc.AddAlias(ctx, GenreConfig, genre2.ID, "sf", lib.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "existing alias")
}

func TestRemoveAlias(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	lib := createTestLibrary(t, db)
	genre := createTestGenre(t, db, "Science Fiction", lib.ID)

	err := svc.AddAlias(ctx, GenreConfig, genre.ID, "Sci-Fi", lib.ID)
	require.NoError(t, err)

	err = svc.RemoveAlias(ctx, GenreConfig, genre.ID, "Sci-Fi")
	require.NoError(t, err)

	aliases, err := svc.ListAliases(ctx, GenreConfig, genre.ID)
	require.NoError(t, err)
	assert.Empty(t, aliases)
}

func TestRemoveAlias_CaseInsensitive(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	lib := createTestLibrary(t, db)
	genre := createTestGenre(t, db, "Science Fiction", lib.ID)

	require.NoError(t, svc.AddAlias(ctx, GenreConfig, genre.ID, "Sci-Fi", lib.ID))
	require.NoError(t, svc.AddAlias(ctx, GenreConfig, genre.ID, "SF", lib.ID))

	require.NoError(t, svc.RemoveAlias(ctx, GenreConfig, genre.ID, "sci-FI"))

	aliases, err := svc.ListAliases(ctx, GenreConfig, genre.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"SF"}, aliases)
}

func TestListAliases_Empty(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	lib := createTestLibrary(t, db)
	genre := createTestGenre(t, db, "Science Fiction", lib.ID)

	aliases, err := svc.ListAliases(ctx, GenreConfig, genre.ID)
	require.NoError(t, err)
	assert.NotNil(t, aliases)
	assert.Empty(t, aliases)
}

func TestSyncAliases(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	lib := createTestLibrary(t, db)
	genre := createTestGenre(t, db, "Science Fiction", lib.ID)

	// Add initial aliases
	err := svc.AddAlias(ctx, GenreConfig, genre.ID, "Sci-Fi", lib.ID)
	require.NoError(t, err)
	err = svc.AddAlias(ctx, GenreConfig, genre.ID, "SF", lib.ID)
	require.NoError(t, err)

	// Sync: keep SF, remove Sci-Fi, add SciFi
	err = svc.SyncAliases(ctx, GenreConfig, genre.ID, lib.ID, []string{"SF", "SciFi"})
	require.NoError(t, err)

	aliases, err := svc.ListAliases(ctx, GenreConfig, genre.ID)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"SF", "SciFi"}, aliases)
}

func TestSyncAliases_RejectsConflict(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	lib := createTestLibrary(t, db)
	genre := createTestGenre(t, db, "Science Fiction", lib.ID)
	createTestGenre(t, db, "Fantasy", lib.ID)

	err := svc.SyncAliases(ctx, GenreConfig, genre.ID, lib.ID, []string{"fantasy"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "existing name")
}

func TestAddAlias_CascadeDeletesOnParentRemoval(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	lib := createTestLibrary(t, db)
	genre := createTestGenre(t, db, "Science Fiction", lib.ID)

	err := svc.AddAlias(ctx, GenreConfig, genre.ID, "Sci-Fi", lib.ID)
	require.NoError(t, err)

	// Delete the genre - aliases should cascade
	_, err = db.NewDelete().Model((*models.Genre)(nil)).Where("id = ?", genre.ID).Exec(ctx)
	require.NoError(t, err)

	aliases, err := svc.ListAliases(ctx, GenreConfig, genre.ID)
	require.NoError(t, err)
	assert.Empty(t, aliases)
}

func TestAddAlias_DifferentLibrariesAllowed(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	lib1 := createTestLibrary(t, db)
	lib2 := &models.Library{
		Name:             "Second Library",
		CoverAspectRatio: "book",
	}
	_, err := db.NewInsert().Model(lib2).Exec(ctx)
	require.NoError(t, err)

	genre1 := createTestGenre(t, db, "Science Fiction", lib1.ID)
	genre2 := createTestGenre(t, db, "Science Fiction", lib2.ID)

	err = svc.AddAlias(ctx, GenreConfig, genre1.ID, "Sci-Fi", lib1.ID)
	require.NoError(t, err)

	// Same alias name in different library should succeed
	err = svc.AddAlias(ctx, GenreConfig, genre2.ID, "Sci-Fi", lib2.ID)
	require.NoError(t, err)
}

func TestTransferAliasesOnMerge_SourceNameBecomesAlias(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()

	lib := createTestLibrary(t, db)
	target := createTestGenre(t, db, "Science Fiction", lib.ID)
	source := createTestGenre(t, db, "Sci-Fi", lib.ID)

	err := TransferAliasesOnMerge(ctx, db, GenreConfig, source.ID, target.ID)
	require.NoError(t, err)

	svc := NewService(db)
	aliases, err := svc.ListAliases(ctx, GenreConfig, target.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"Sci-Fi"}, aliases)
}

func TestTransferAliasesOnMerge_TransfersSourceAliases(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	lib := createTestLibrary(t, db)
	target := createTestGenre(t, db, "Science Fiction", lib.ID)
	source := createTestGenre(t, db, "Sci-Fi", lib.ID)

	// Add aliases to source
	require.NoError(t, svc.AddAlias(ctx, GenreConfig, source.ID, "SF", lib.ID))
	require.NoError(t, svc.AddAlias(ctx, GenreConfig, source.ID, "SciFi", lib.ID))

	err := TransferAliasesOnMerge(ctx, db, GenreConfig, source.ID, target.ID)
	require.NoError(t, err)

	aliases, err := svc.ListAliases(ctx, GenreConfig, target.ID)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"Sci-Fi", "SF", "SciFi"}, aliases)
}

func TestTransferAliasesOnMerge_PreservesExistingTargetAliases(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	lib := createTestLibrary(t, db)
	target := createTestGenre(t, db, "Science Fiction", lib.ID)
	source := createTestGenre(t, db, "Sci-Fi", lib.ID)

	require.NoError(t, svc.AddAlias(ctx, GenreConfig, target.ID, "SF", lib.ID))

	err := TransferAliasesOnMerge(ctx, db, GenreConfig, source.ID, target.ID)
	require.NoError(t, err)

	aliases, err := svc.ListAliases(ctx, GenreConfig, target.ID)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"SF", "Sci-Fi"}, aliases)
}

func TestTransferAliasesOnMerge_CascadeCleansUpRemainingSourceAliases(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	lib := createTestLibrary(t, db)
	target := createTestGenre(t, db, "Science Fiction", lib.ID)
	source := createTestGenre(t, db, "Sci-Fi", lib.ID)

	require.NoError(t, svc.AddAlias(ctx, GenreConfig, source.ID, "SF", lib.ID))

	err := TransferAliasesOnMerge(ctx, db, GenreConfig, source.ID, target.ID)
	require.NoError(t, err)

	// Simulate what merge does: delete the source. Any remaining source
	// aliases (none here since all were transferred) are cascade-deleted.
	_, err = db.NewDelete().Model((*models.Genre)(nil)).Where("id = ?", source.ID).Exec(ctx)
	require.NoError(t, err)

	aliases, err := svc.ListAliases(ctx, GenreConfig, target.ID)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"Sci-Fi", "SF"}, aliases)
}

func TestTransferAliasesOnMerge_NoAliases(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()

	lib := createTestLibrary(t, db)
	target := createTestGenre(t, db, "Science Fiction", lib.ID)
	source := createTestGenre(t, db, "Sci-Fi", lib.ID)

	err := TransferAliasesOnMerge(ctx, db, GenreConfig, source.ID, target.ID)
	require.NoError(t, err)

	// Source name should still become an alias even when neither side had aliases
	svc := NewService(db)
	aliases, err := svc.ListAliases(ctx, GenreConfig, target.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"Sci-Fi"}, aliases)
}

func TestSyncAliases_DuplicatesInDesiredList(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	lib := createTestLibrary(t, db)
	genre := createTestGenre(t, db, "Science Fiction", lib.ID)

	// Sync with duplicates in the desired list — should not error
	err := svc.SyncAliases(ctx, GenreConfig, genre.ID, lib.ID, []string{"Sci-Fi", "Sci-Fi"})
	require.NoError(t, err)

	aliases, err := svc.ListAliases(ctx, GenreConfig, genre.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"Sci-Fi"}, aliases)
}

func TestSyncAliases_DuplicatesInDesiredListCaseInsensitive(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	lib := createTestLibrary(t, db)
	genre := createTestGenre(t, db, "Science Fiction", lib.ID)

	// Sync with case-insensitive duplicates — should not error
	err := svc.SyncAliases(ctx, GenreConfig, genre.ID, lib.ID, []string{"Sci-Fi", "sci-fi"})
	require.NoError(t, err)

	aliases, err := svc.ListAliases(ctx, GenreConfig, genre.ID)
	require.NoError(t, err)
	// Should have exactly one alias (the first occurrence wins)
	assert.Len(t, aliases, 1)
}

func TestAddAlias_ReturnsValidationError(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	lib := createTestLibrary(t, db)
	genre := createTestGenre(t, db, "Science Fiction", lib.ID)
	createTestGenre(t, db, "Fantasy", lib.ID)

	err := svc.AddAlias(ctx, GenreConfig, genre.ID, "Fantasy", lib.ID)
	require.Error(t, err)

	var validationErr *errcodes.Error
	require.ErrorAs(t, err, &validationErr)
	assert.Equal(t, 422, validationErr.HTTPCode)
}

// A source whose name is already a third resource's alias keeps that alias
// where it is instead of tripping the alias table's unique index.
func TestTransferAliasesOnMerge_SourceNameIsAnotherResourcesAlias_Skipped(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()

	lib := createTestLibrary(t, db)
	target := createTestGenre(t, db, "Fantasy", lib.ID)
	source := createTestGenre(t, db, "Sci-Fi", lib.ID)
	other := createTestGenre(t, db, "Science Fiction", lib.ID)
	svc := NewService(db)
	_, err := db.NewRaw("INSERT INTO genre_aliases (created_at, genre_id, name, library_id) VALUES (CURRENT_TIMESTAMP, ?, ?, ?)", other.ID, "SCI-FI", lib.ID).Exec(ctx)
	require.NoError(t, err)

	require.NoError(t, TransferAliasesOnMerge(ctx, db, GenreConfig, source.ID, target.ID))

	targetAliases, err := svc.ListAliases(ctx, GenreConfig, target.ID)
	require.NoError(t, err)
	assert.Empty(t, targetAliases)
	otherAliases, err := svc.ListAliases(ctx, GenreConfig, other.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"SCI-FI"}, otherAliases)
}

// The source's name is added as an alias under the target's Library, which
// owns the alias from then on.
func TestTransferAliasesOnMerge_InsertsUnderTargetLibrary(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()

	targetLib := createTestLibrary(t, db)
	sourceLib := createTestLibrary(t, db)
	target := createTestGenre(t, db, "Fantasy", targetLib.ID)
	source := createTestGenre(t, db, "High Fantasy", sourceLib.ID)

	require.NoError(t, TransferAliasesOnMerge(ctx, db, GenreConfig, source.ID, target.ID))

	var libraryID int
	require.NoError(t, db.NewSelect().TableExpr("genre_aliases").Column("library_id").Where("genre_id = ?", target.ID).Scan(ctx, &libraryID))
	assert.Equal(t, targetLib.ID, libraryID)
}

func TestFindCanonical(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db)

	lib := createTestLibrary(t, db)
	otherLib := createTestLibrary(t, db)
	genre := createTestGenre(t, db, "Science Fiction", lib.ID)
	require.NoError(t, svc.AddAlias(ctx, GenreConfig, genre.ID, "Sci-Fi", lib.ID))

	for _, tc := range []struct {
		name      string
		libraryID int
		found     bool
	}{
		{"Science Fiction", lib.ID, true},
		{"science FICTION", lib.ID, true},
		{"Sci-Fi", lib.ID, true},
		{"SCI-FI", lib.ID, true},
		{"Fantasy", lib.ID, false},
		{"Sci-Fi", otherLib.ID, false},
		{"Science Fiction", otherLib.ID, false},
	} {
		id, name, err := svc.FindCanonical(ctx, GenreConfig, tc.name, tc.libraryID)
		if !tc.found {
			require.ErrorIs(t, err, sql.ErrNoRows, tc.name)
			continue
		}
		require.NoError(t, err, tc.name)
		assert.Equal(t, genre.ID, id, tc.name)
		assert.Equal(t, "Science Fiction", name, tc.name)
	}
}
