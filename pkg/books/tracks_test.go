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

// A File's SHA-256 is its first Track's, which a move found by content
// relies on. A regroup that gives it another first Track clears the hash, so
// the next hash job makes it again; one that keeps the first Track keeps it.
// A Track whose folder moved keeps its row, so the stream URL an open player
// holds, which names the row, still plays.
func TestApplyAudioRegroup_MovedTracksKeepTheirRows(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	_, book := setupTestLibraryAndBook(t, db)
	svc := NewService(db, appsettings.NewService(db))
	file := setupTrackFile(t, db, book, models.FileTypeMP3, testTrack{"01.mp3", "one"}, testTrack{"02.mp3", "two"})
	var rows []*models.FileTrack
	require.NoError(t, db.NewSelect().Model(&rows).Where("file_id = ?", file.ID).Order("sort_order ASC").Scan(ctx))

	list := AudioTrackList{FileID: file.ID, BookID: book.ID}
	var stored models.File
	require.NoError(t, db.NewSelect().Model(&stored).Where("id = ?", file.ID).Scan(ctx))
	list.DurationSeconds = stored.AudiobookDurationSeconds
	var want []int
	for _, row := range rows {
		moved := *row
		moved.Filepath = filepath.Join(filepath.Dir(row.Filepath), "Moved", filepath.Base(row.Filepath))
		list.Tracks = append(list.Tracks, &moved)
		want = append(want, row.ID)
	}
	_, err := svc.ApplyAudioRegroup(ctx, AudioRegroup{LibraryID: book.LibraryID, Lists: []AudioTrackList{list}})
	require.NoError(t, err)

	var after []*models.FileTrack
	require.NoError(t, db.NewSelect().Model(&after).Where("file_id = ?", file.ID).Order("sort_order ASC").Scan(ctx))
	var got []int
	for _, row := range after {
		got = append(got, row.ID)
		assert.Contains(t, row.Filepath, "Moved")
	}
	assert.Equal(t, want, got)
}

func TestApplyAudioRegroup_ClearsTheHashWithTheFirstTrack(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	_, book := setupTestLibraryAndBook(t, db)
	svc := NewService(db, appsettings.NewService(db))
	file := setupTrackFile(t, db, book, models.FileTypeMP3, testTrack{"01.mp3", "one"}, testTrack{"02.mp3", "two"}, testTrack{"03.mp3", "three"})
	var rows []*models.FileTrack
	require.NoError(t, db.NewSelect().Model(&rows).Where("file_id = ?", file.ID).Order("sort_order ASC").Scan(ctx))
	hashes := func() int64 {
		t.Helper()
		n, err := db.NewSelect().Model((*models.FileFingerprint)(nil)).Where("file_id = ?", file.ID).Count(ctx)
		require.NoError(t, err)
		return n
	}
	_, err := db.NewInsert().Model(&models.FileFingerprint{FileID: file.ID, Algorithm: models.FingerprintAlgorithmSHA256, Value: "first", CreatedAt: time.Now()}).Exec(ctx)
	require.NoError(t, err)
	// regroup stores the Tracks as a Scan's regroup gives them: a stored
	// Track keeps its row id, even at a new path after its folder moved.
	regroup := func(tracks ...*models.FileTrack) {
		t.Helper()
		var stored models.File
		require.NoError(t, db.NewSelect().Model(&stored).Where("id = ?", file.ID).Scan(ctx))
		list := AudioTrackList{FileID: file.ID, BookID: book.ID, DurationSeconds: stored.AudiobookDurationSeconds}
		for _, tr := range tracks {
			copied := *tr
			copied.DurationSeconds = 1
			list.Tracks = append(list.Tracks, &copied)
		}
		_, err := svc.ApplyAudioRegroup(ctx, AudioRegroup{LibraryID: book.LibraryID, Lists: []AudioTrackList{list}})
		require.NoError(t, err)
	}
	moved := func(tr *models.FileTrack) *models.FileTrack {
		copied := *tr
		copied.Filepath = filepath.Join(filepath.Dir(tr.Filepath), "Moved", filepath.Base(tr.Filepath))
		return &copied
	}

	regroup(rows[0], rows[1])
	assert.Equal(t, int64(1), hashes(), "the first Track stayed")

	regroup(moved(rows[0]), moved(rows[1]))
	assert.Equal(t, int64(1), hashes(), "the first Track moved with its folder")

	regroup(moved(rows[1]))
	assert.Zero(t, hashes(), "the first Track left")
}

// A path two libraries share, as when two libraries read the same folder,
// is a Track of each library's own File.
func TestRetrieveFileIDByTrackPath_InTheGivenLibrary(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := NewService(db, appsettings.NewService(db))
	_, bookA := setupTestLibraryAndBook(t, db)
	_, bookB := setupTestLibraryAndBook(t, db)
	bookB.Filepath = bookA.Filepath
	_, err := db.NewUpdate().Model(bookB).Column("filepath").WherePK().Exec(context.Background())
	require.NoError(t, err)

	tracks := []testTrack{{"01.mp3", silentAudio}, {"02.mp3", silentAudio}}
	fileA := setupTrackFile(t, db, bookA, models.FileTypeMP3, tracks...)
	fileB := setupTrackFile(t, db, bookB, models.FileTypeMP3, tracks...)
	path := filepath.Join(bookA.Filepath, "02.mp3")

	for _, f := range []*models.File{fileA, fileB} {
		id, err := svc.RetrieveFileIDByTrackPath(context.Background(), f.LibraryID, path)
		require.NoError(t, err)
		assert.Equal(t, f.ID, id)
	}
}
