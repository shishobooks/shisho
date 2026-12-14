package books

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A regroup planned from Files that changed before it was stored, as when
// another scan regrouped them first, stores nothing.
func TestApplyAudioRegroup_RefusesStalePlan(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	_, book := setupTestLibraryAndBook(t, db)
	svc := NewService(db, appsettings.NewService(db))
	target := setupTrackFile(t, db, book, models.FileTypeMP3, testTrack{"01.mp3", "one"})
	source := setupTrackFile(t, db, book, models.FileTypeMP3, testTrack{"02.mp3", "two"})
	stored := 1.0
	_, err := db.NewUpdate().Model((*models.File)(nil)).Set("audiobook_duration_seconds = ?", stored).Where("id IN (?, ?)", target.ID, source.ID).Exec(ctx)
	require.NoError(t, err)

	list := func(duration float64, sourceID int) AudioTrackList {
		return AudioTrackList{
			FileID: target.ID, BookID: book.ID, DurationSeconds: &duration,
			Tracks: []*models.FileTrack{
				{Filepath: target.Filepath, DurationSeconds: 1},
				{Filepath: source.Filepath, DurationSeconds: 1},
			},
			Merges: []AudioMerge{{FileID: sourceID, BookID: book.ID, ShiftSeconds: 1, DurationSeconds: 1}},
		}
	}

	// Planned when the target was another length.
	_, err = svc.ApplyAudioRegroup(ctx, AudioRegroup{LibraryID: book.LibraryID, Lists: []AudioTrackList{list(5, source.ID)}})
	require.ErrorIs(t, err, ErrStaleAudioRegroup)
	// Merging a File that is gone.
	_, err = svc.ApplyAudioRegroup(ctx, AudioRegroup{LibraryID: book.LibraryID, Lists: []AudioTrackList{list(stored, source.ID+100)}})
	require.ErrorIs(t, err, ErrStaleAudioRegroup)
	assert.Equal(t, []string{source.Filepath}, trackPathsOf(t, db, source.ID))

	_, err = svc.ApplyAudioRegroup(ctx, AudioRegroup{LibraryID: book.LibraryID, Lists: []AudioTrackList{list(stored, source.ID)}})
	require.NoError(t, err)
	assert.Equal(t, []string{target.Filepath, source.Filepath}, trackPathsOf(t, db, target.ID))
	exists, err := db.NewSelect().Model((*models.File)(nil)).Where("id = ?", source.ID).Exists(ctx)
	require.NoError(t, err)
	assert.False(t, exists, "the merged File is deleted with the merge")
}

// A merge whose source File was edited after the regroup read it, or moved
// to another Book, is stale.
func TestApplyAudioRegroup_RefusesChangedMergeSource(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	_, book := setupTestLibraryAndBook(t, db)
	svc := NewService(db, appsettings.NewService(db))
	target := setupTrackFile(t, db, book, models.FileTypeMP3, testTrack{"01.mp3", "one"})
	source := setupTrackFile(t, db, book, models.FileTypeMP3, testTrack{"02.mp3", "two"})
	// The regroup read the source at one time; it was edited after.
	readAt := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	_, err := db.NewUpdate().Model((*models.File)(nil)).Set("updated_at = ?", readAt.Add(time.Second)).Where("id = ?", source.ID).Exec(ctx)
	require.NoError(t, err)

	_, err = svc.ApplyAudioRegroup(ctx, AudioRegroup{LibraryID: book.LibraryID, Lists: []AudioTrackList{{
		FileID: target.ID, BookID: book.ID,
		Tracks: []*models.FileTrack{{Filepath: target.Filepath, DurationSeconds: 1}, {Filepath: source.Filepath, DurationSeconds: 1}},
		Merges: []AudioMerge{{FileID: source.ID, BookID: book.ID, ShiftSeconds: 1, DurationSeconds: 1, UpdatedAt: readAt}},
	}}})
	require.ErrorIs(t, err, ErrStaleAudioRegroup)
	assert.Equal(t, []string{source.Filepath}, trackPathsOf(t, db, source.ID))
}

// A File found moved is refused a path another File's Track holds, and
// keeps its own.
func TestRecordFileMove_RefusesAnotherFilesTrack(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	_, book := setupTestLibraryAndBook(t, db)
	svc := NewService(db, appsettings.NewService(db))
	multi := setupTrackFile(t, db, book, models.FileTypeMP3, testTrack{"01.mp3", "one"}, testTrack{"02.mp3", "two"})
	single := setupTrackFile(t, db, book, models.FileTypeMP3, testTrack{"gone.mp3", "two"})
	secondTrack := trackPathsOf(t, db, multi.ID)[1]

	err := svc.RecordFileMove(ctx, single, secondTrack)
	require.ErrorIs(t, err, ErrTrackPathTaken)

	var stored models.File
	require.NoError(t, db.NewSelect().Model(&stored).Where("id = ?", single.ID).Scan(ctx))
	assert.Equal(t, filepath.Join(book.Filepath, "gone.mp3"), stored.Filepath)
	assert.Equal(t, []string{stored.Filepath}, trackPathsOf(t, db, single.ID))
}
