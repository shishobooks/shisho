package reading

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (f *positionsFixture) storedAudioPosition(fileID int) (seconds *float64, percentage float64) {
	f.t.Helper()
	require.NoError(f.t, f.db.QueryRowContext(f.ctx,
		`SELECT seconds, percentage FROM reading_positions WHERE user_id = ? AND file_id = ?`, f.user.ID, fileID).
		Scan(&seconds, &percentage))
	return seconds, percentage
}

func (f *positionsFixture) exec(query string, args ...any) {
	f.t.Helper()
	_, err := f.db.ExecContext(f.ctx, query, args...)
	require.NoError(f.t, err)
}

// A position the target File stored only as a percentage describes its old
// duration, so it is rescaled to the File it grew into.
func TestMergeAudioFiles_RescalesTargetPercentageOnlyPosition(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	target := f.addFile(f.book, "part1.m4b")
	source := f.addFile(f.book, "part2.m4b")
	f.exec(`INSERT INTO reading_positions (user_id, file_id, percentage, source, occurred_at) VALUES (?, ?, 0.5, 'web', ?)`, f.user.ID, target.ID, time.Now().UTC())

	require.NoError(t, MergeAudioFiles(f.ctx, f.db, target.ID, 100, 400, []AudioFileMerge{{FileID: source.ID, ShiftSeconds: 100, DurationSeconds: 300}}))

	seconds, percentage := f.storedAudioPosition(target.ID)
	assert.Nil(t, seconds)
	assert.InDelta(t, 0.125, percentage, 1e-9)
}

// With no duration known, records still move to the target and times still
// shift; percentages stay as they were, with nothing to convert them by.
func TestMergeAudioFiles_UnknownDurationsStillMoveRecords(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	target := f.addFile(f.book, "part1.mp3")
	source := f.addFile(f.book, "part2.mp3")
	f.exec(`INSERT INTO annotations (user_id, file_id, seconds, kind, source) VALUES (?, ?, 3, 'bookmark', 'web')`, f.user.ID, source.ID)
	f.exec(`INSERT INTO reading_positions (user_id, file_id, seconds, percentage, source, occurred_at) VALUES (?, ?, 3, 0.3, 'web', ?)`, f.user.ID, source.ID, time.Now().UTC())

	require.NoError(t, MergeAudioFiles(f.ctx, f.db, target.ID, 0, 0, []AudioFileMerge{{FileID: source.ID, ShiftSeconds: 10, DurationSeconds: 0}}))

	var bookmarkSeconds float64
	require.NoError(t, f.db.QueryRowContext(f.ctx, `SELECT seconds FROM annotations WHERE file_id = ?`, target.ID).Scan(&bookmarkSeconds))
	assert.InDelta(t, 13, bookmarkSeconds, 1e-9)
	seconds, percentage := f.storedAudioPosition(target.ID)
	require.NotNil(t, seconds)
	assert.InDelta(t, 13, *seconds, 1e-9)
	assert.InDelta(t, 0.3, percentage, 1e-9)
}

// A Track added to a File, or taken from it, changes its duration with no
// File merged in, and its percentages follow: a place 30 minutes into what
// is now two hours is a quarter of the way, not half.
func TestMergeAudioFiles_RescalesWhenOnlyTheDurationChanged(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	file := f.addFile(f.book, "01.mp3")
	f.exec(`INSERT INTO reading_positions (user_id, file_id, seconds, percentage, source, occurred_at) VALUES (?, ?, 1800, 0.5, 'web', ?)`, f.user.ID, file.ID, time.Now().UTC())

	require.NoError(t, MergeAudioFiles(f.ctx, f.db, file.ID, 3600, 7200, nil))

	seconds, percentage := f.storedAudioPosition(file.ID)
	require.NotNil(t, seconds)
	assert.InDelta(t, 1800, *seconds, 1e-9)
	assert.InDelta(t, 0.25, percentage, 1e-9)
}
