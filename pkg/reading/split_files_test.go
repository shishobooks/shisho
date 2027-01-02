package reading

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Splitting a File moves each Bookmark, Reading Session and Reading Position
// to the part it falls in, shifted to that part's start, and leaves the
// first part's records where they are.
func TestSplitAudioFile_MovesTheRecordByTime(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	source := f.addFile(f.book, "01.mp3")
	second := f.addFile(f.book, "02.mp3")
	third := f.addFile(f.book, "03.mp3")
	now := time.Now().UTC()
	f.exec(`INSERT INTO annotations (user_id, file_id, seconds, kind, source) VALUES (?, ?, 10, 'bookmark', 'web'), (?, ?, 150, 'bookmark', 'web'), (?, ?, 350, 'bookmark', 'web')`,
		f.user.ID, source.ID, f.user.ID, source.ID, f.user.ID, source.ID)
	f.exec(`INSERT INTO reading_positions (user_id, file_id, seconds, percentage, source, occurred_at) VALUES (?, ?, 150, 0.375, 'web', ?)`, f.user.ID, source.ID, now)
	f.exec(`INSERT INTO reading_position_updates (user_id, file_id, seconds, percentage, source, occurred_at) VALUES (?, ?, 50, 0.125, 'web', ?), (?, ?, 300, 0.75, 'web', ?)`,
		f.user.ID, source.ID, now, f.user.ID, source.ID, now)
	// A Session from 25% to 37.5% of 400s runs from 100s to 150s, in the
	// second part (100s to 300s).
	f.exec(`INSERT INTO reading_sessions (user_id, file_id, source, started_at, ended_at, start_percentage, end_percentage, measured, kind, duration) VALUES (?, ?, 'web', ?, ?, 0.25, 0.375, 1, 'listening', 50)`,
		f.user.ID, source.ID, now, now)

	require.NoError(t, SplitAudioFile(f.ctx, f.db, source.ID, []AudioFilePart{
		{FileID: source.ID, StartSeconds: 0, DurationSeconds: 100},
		{FileID: second.ID, StartSeconds: 100, DurationSeconds: 200},
		{FileID: third.ID, StartSeconds: 300, DurationSeconds: 100},
	}))

	bookmarks := map[int][]float64{}
	rows, err := f.db.QueryContext(f.ctx, `SELECT file_id, seconds FROM annotations ORDER BY seconds`)
	require.NoError(t, err)
	for rows.Next() {
		var id int
		var s float64
		require.NoError(t, rows.Scan(&id, &s))
		bookmarks[id] = append(bookmarks[id], s)
	}
	require.NoError(t, rows.Close())
	assert.Equal(t, map[int][]float64{source.ID: {10}, second.ID: {50}, third.ID: {50}}, bookmarks)

	seconds, percentage := f.storedAudioPosition(second.ID)
	require.NotNil(t, seconds)
	assert.InDelta(t, 50, *seconds, 1e-9)
	assert.InDelta(t, 0.25, percentage, 1e-9)
	var left int
	require.NoError(t, f.db.QueryRowContext(f.ctx, `SELECT COUNT(*) FROM reading_positions WHERE file_id = ?`, source.ID).Scan(&left))
	assert.Zero(t, left)

	var firstLogFile, lastLogFile int
	var lastLogSeconds, lastLogPercentage float64
	require.NoError(t, f.db.QueryRowContext(f.ctx, `SELECT file_id FROM reading_position_updates WHERE percentage = ?`, 0.5).Scan(&firstLogFile))
	assert.Equal(t, source.ID, firstLogFile, "a logged place in the first part stays, at its own share of it")
	require.NoError(t, f.db.QueryRowContext(f.ctx, `SELECT file_id, seconds, percentage FROM reading_position_updates WHERE file_id != ?`, source.ID).Scan(&lastLogFile, &lastLogSeconds, &lastLogPercentage))
	assert.Equal(t, third.ID, lastLogFile)
	assert.InDelta(t, 0, lastLogSeconds, 1e-9)
	assert.InDelta(t, 0, lastLogPercentage, 1e-9)

	var sessionFile int
	var start, end float64
	require.NoError(t, f.db.QueryRowContext(f.ctx, `SELECT file_id, start_percentage, end_percentage FROM reading_sessions`).Scan(&sessionFile, &start, &end))
	assert.Equal(t, second.ID, sessionFile)
	assert.InDelta(t, 0, start, 1e-9)
	assert.InDelta(t, 0.25, end, 1e-9)
}

// A position stored only as a percentage is placed by it.
func TestSplitAudioFile_PercentageOnlyPosition(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	source := f.addFile(f.book, "01.mp3")
	second := f.addFile(f.book, "02.mp3")
	f.exec(`INSERT INTO reading_positions (user_id, file_id, percentage, source, occurred_at) VALUES (?, ?, 0.75, 'web', ?)`, f.user.ID, source.ID, time.Now().UTC())

	require.NoError(t, SplitAudioFile(f.ctx, f.db, source.ID, []AudioFilePart{
		{FileID: source.ID, StartSeconds: 0, DurationSeconds: 100},
		{FileID: second.ID, StartSeconds: 100, DurationSeconds: 100},
	}))

	seconds, percentage := f.storedAudioPosition(second.ID)
	assert.Nil(t, seconds)
	assert.InDelta(t, 0.5, percentage, 1e-9)
}
