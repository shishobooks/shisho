package annotations

import (
	"context"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A source's delete and create made at the same moment settle the same way
// whichever arrives first: the delete wins. A create made after a delete
// makes a new Annotation, found by the source's id, with the fields the
// source kept given back only to it.
func TestSourceDeletesAndCreatesSettleTheSameEitherWay(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFixture(t)
	file := f.addFile(models.FileTypePDF, "/test/manual.pdf", ptr(10))
	user := f.user("reader")
	svc := NewService(f.db)
	moment := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	target := &File{ID: file.ID, LibraryID: file.LibraryID, BookID: file.BookID, FileType: file.FileType, Filepath: file.Filepath, PageCount: file.PageCount}
	bookmark := func(made time.Time) Create {
		return Create{Kind: models.AnnotationKindBookmark, Page: ptr(3), MadeAt: made, Fields: ptr(`{"k":1}`)}
	}

	// Create, then a delete from the same moment.
	first := Source{Name: "kobo", ID: "first"}
	made, created, err := svc.Create(ctx, user.ID, target, first, bookmark(moment))
	require.NoError(t, err)
	require.True(t, created)
	fields, err := svc.SourceFields(ctx, user.ID, made.ID, first)
	require.NoError(t, err)
	assert.Equal(t, ptr(`{"k":1}`), fields)
	other, err := svc.SourceFields(ctx, user.ID, made.ID, Source{Name: "koreader"})
	require.NoError(t, err)
	assert.Nil(t, other, "another source isn't given them")
	require.NoError(t, svc.DeleteBySource(ctx, user.ID, file.ID, first, moment))
	found, err := svc.FindBySource(ctx, user.ID, file.ID, first)
	require.NoError(t, err)
	assert.Nil(t, found, "the delete wins")

	// A delete, then a create from the same moment.
	second := Source{Name: "kobo", ID: "second"}
	require.NoError(t, svc.DeleteBySource(ctx, user.ID, file.ID, second, moment))
	made, created, err = svc.Create(ctx, user.ID, target, second, bookmark(moment))
	require.NoError(t, err)
	assert.False(t, created)
	assert.Nil(t, made, "the delete wins")

	// A create made after the delete stands.
	made, created, err = svc.Create(ctx, user.ID, target, second, bookmark(moment.Add(time.Minute)))
	require.NoError(t, err)
	require.True(t, created)
	found, err = svc.FindBySource(ctx, user.ID, file.ID, second)
	require.NoError(t, err)
	require.NotNil(t, found)
	assert.Equal(t, made.ID, found.ID)
}
