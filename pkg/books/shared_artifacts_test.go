package books

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A Book keyed by a file keeps its sidecar beside that file whatever the
// file's role, so a Book keyed by a supplement of the sidecar's name names
// it too.
func TestOtherBookNamesSidecar_ABookKeyedByAFileOfItsName(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	svc := NewService(db, appsettings.NewService(db))
	library, book := setupTestLibraryAndBook(t, db)
	dir := t.TempDir()
	keyed := &models.Book{
		LibraryID:       library.ID,
		Title:           "Story",
		TitleSource:     models.DataSourceFilepath,
		SortTitle:       "Story",
		SortTitleSource: models.DataSourceFilepath,
		AuthorSource:    models.DataSourceFilepath,
		Filepath:        filepath.Join(dir, "Story.pdf"),
	}
	_, err := db.NewInsert().Model(keyed).Exec(ctx)
	require.NoError(t, err)
	sidecarPath := filepath.Join(dir, "Story.metadata.json")

	named, err := svc.OtherBookNamesSidecar(ctx, sidecarPath, book.ID)
	require.NoError(t, err)
	assert.True(t, named)

	named, err = svc.OtherBookNamesSidecar(ctx, sidecarPath, keyed.ID)
	require.NoError(t, err)
	assert.False(t, named)
}
