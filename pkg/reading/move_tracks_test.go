package reading

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// Reordering a File's Tracks from A (100s), B (200s), C (100s) to C, A, B
// moves each time with the Track it falls in, and each Reading Session with
// the Track it started in, keeping its length.
func TestMoveAudioTracks_TimesFollowTheirTrack(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	file := f.addFile(f.book, "01.mp3")
	now := time.Now().UTC()
	// The last is at C's start, cut to whole milliseconds as a chapter's is.
	f.exec(`INSERT INTO annotations (user_id, file_id, seconds, kind, source) VALUES (?, ?, 10, 'bookmark', 'web'), (?, ?, 150, 'bookmark', 'web'), (?, ?, 350, 'bookmark', 'web'), (?, ?, 299.9996, 'bookmark', 'web')`,
		f.user.ID, file.ID, f.user.ID, file.ID, f.user.ID, file.ID, f.user.ID, file.ID)
	f.exec(`INSERT INTO reading_positions (user_id, file_id, seconds, percentage, source, occurred_at) VALUES (?, ?, 150, 0.375, 'web', ?)`, f.user.ID, file.ID, now)
	f.exec(`INSERT INTO reading_position_updates (user_id, file_id, seconds, percentage, source, occurred_at) VALUES (?, ?, 50, 0.125, 'web', ?)`, f.user.ID, file.ID, now)
	f.exec(`INSERT INTO reading_position_updates (user_id, file_id, percentage, source, occurred_at) VALUES (?, ?, 0.875, 'web', ?)`, f.user.ID, file.ID, now)
	// 80s to 150s starts in A and runs into B; 320s to 340s is in C; 280s
	// to 320s starts in B, which moves to the end, and runs into C.
	f.exec(`INSERT INTO reading_sessions (user_id, file_id, source, started_at, ended_at, start_percentage, end_percentage, measured, kind, duration)
		VALUES (?, ?, 'web', ?, ?, 0.2, 0.375, 1, 'listening', 70), (?, ?, 'web', ?, ?, 0.8, 0.85, 1, 'listening', 20), (?, ?, 'web', ?, ?, 0.7, 0.8, 1, 'listening', 40)`,
		f.user.ID, file.ID, now, now, f.user.ID, file.ID, now, now, f.user.ID, file.ID, now, now)
	// A listener who finished the File.
	f.exec(`INSERT INTO reading_position_updates (user_id, file_id, seconds, percentage, source, occurred_at) VALUES (?, ?, 400, 1, 'web', ?)`, f.user.ID, file.ID, now)

	require.NoError(t, MoveAudioTracks(f.ctx, f.db, file.ID, 400, 400, []AudioTrackMove{
		{FromSeconds: 0, ToSeconds: 100},
		{FromSeconds: 100, ToSeconds: 200},
		{FromSeconds: 300, ToSeconds: 0},
	}))

	var bookmarks []float64
	require.NoError(t, f.db.NewSelect().Table("annotations").Column("seconds").Where("file_id = ?", file.ID).Order("id").Scan(f.ctx, &bookmarks))
	assert.InDeltaSlice(t, []float64{110, 250, 50, 0}, bookmarks, 1e-9)

	seconds, percentage := f.storedAudioPosition(file.ID)
	require.NotNil(t, seconds)
	assert.InDelta(t, 250, *seconds, 1e-9)
	assert.InDelta(t, 0.625, percentage, 1e-9)

	var logged []struct {
		Seconds    *float64 `bun:"seconds"`
		Percentage float64  `bun:"percentage"`
	}
	require.NoError(t, f.db.NewSelect().Table("reading_position_updates").Column("seconds", "percentage").Order("id").Scan(f.ctx, &logged))
	require.Len(t, logged, 3)
	require.NotNil(t, logged[0].Seconds)
	assert.InDelta(t, 150, *logged[0].Seconds, 1e-9)
	assert.InDelta(t, 0.375, logged[0].Percentage, 1e-9)
	assert.Nil(t, logged[1].Seconds, "a percentage alone stays one")
	assert.InDelta(t, 0.125, logged[1].Percentage, 1e-9)
	require.NotNil(t, logged[2].Seconds)
	assert.InDelta(t, 400, *logged[2].Seconds, 1e-9, "the end stays the end")
	assert.InDelta(t, 1, logged[2].Percentage, 1e-9)

	var sessions []struct {
		Start float64 `bun:"start_percentage"`
		End   float64 `bun:"end_percentage"`
	}
	require.NoError(t, f.db.NewSelect().Table("reading_sessions").Column("start_percentage", "end_percentage").Order("id").Scan(f.ctx, &sessions))
	require.Len(t, sessions, 3)
	assert.InDelta(t, 0.45, sessions[0].Start, 1e-9)
	assert.InDelta(t, 0.625, sessions[0].End, 1e-9)
	assert.InDelta(t, 0.05, sessions[1].Start, 1e-9)
	assert.InDelta(t, 0.1, sessions[1].End, 1e-9)
	// 380s to 420s would run past the end, so it ends there, as long.
	assert.InDelta(t, 0.9, sessions[2].Start, 1e-9)
	assert.InDelta(t, 1, sessions[2].End, 1e-9)
}

// A Track of 100s going in between A and B makes the File longer: the
// Tracks after it move later, and percentages describe the new length.
func TestMoveAudioTracks_ANewTrackAmongThem(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	file := f.addFile(f.book, "01.mp3")
	now := time.Now().UTC()
	f.exec(`INSERT INTO annotations (user_id, file_id, seconds, kind, source) VALUES (?, ?, 50, 'bookmark', 'web'), (?, ?, 150, 'bookmark', 'web')`, f.user.ID, file.ID, f.user.ID, file.ID)
	f.exec(`INSERT INTO reading_positions (user_id, file_id, percentage, source, occurred_at) VALUES (?, ?, 0.875, 'web', ?)`, f.user.ID, file.ID, now)

	require.NoError(t, MoveAudioTracks(f.ctx, f.db, file.ID, 400, 500, []AudioTrackMove{
		{FromSeconds: 0, ToSeconds: 0},
		{FromSeconds: 100, ToSeconds: 200},
		{FromSeconds: 300, ToSeconds: 400},
	}))

	var bookmarks []float64
	require.NoError(t, f.db.NewSelect().Table("annotations").Column("seconds").Order("id").Scan(f.ctx, &bookmarks))
	assert.InDeltaSlice(t, []float64{50, 250}, bookmarks, 1e-9)
	seconds, percentage := f.storedAudioPosition(file.ID)
	assert.Nil(t, seconds)
	assert.InDelta(t, 0.9, percentage, 1e-9)
}

// Reordering A (100s), B (300s) to B, A: a listener the player saved as
// finished a moment short of the scanned length stays finished, and a
// Session that went back, as after seeking back, keeps going back.
func TestMoveAudioTracks_FinishedAndBackwardListening(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	file := f.addFile(f.book, "01.mp3")
	now := time.Now().UTC()
	f.exec(`INSERT INTO reading_position_updates (user_id, file_id, seconds, percentage, source, occurred_at) VALUES (?, ?, 399.98, 1, 'web', ?)`, f.user.ID, file.ID, now)
	// From 150s in B back to 130s.
	f.exec(`INSERT INTO reading_sessions (user_id, file_id, source, started_at, ended_at, start_percentage, end_percentage, measured, kind, duration)
		VALUES (?, ?, 'web', ?, ?, 0.375, 0.325, 1, 'listening', 20)`, f.user.ID, file.ID, now, now)

	require.NoError(t, MoveAudioTracks(f.ctx, f.db, file.ID, 400, 400, []AudioTrackMove{
		{FromSeconds: 0, ToSeconds: 300},
		{FromSeconds: 100, ToSeconds: 0},
	}))

	var logged struct {
		Seconds    *float64 `bun:"seconds"`
		Percentage float64  `bun:"percentage"`
	}
	require.NoError(t, f.db.NewSelect().Table("reading_position_updates").Column("seconds", "percentage").Scan(f.ctx, &logged))
	require.NotNil(t, logged.Seconds)
	assert.InDelta(t, 400, *logged.Seconds, 1e-9, "a finished listener stays at the end")
	assert.InDelta(t, 1, logged.Percentage, 1e-9)

	var session struct {
		Start float64 `bun:"start_percentage"`
		End   float64 `bun:"end_percentage"`
	}
	require.NoError(t, f.db.NewSelect().Table("reading_sessions").Column("start_percentage", "end_percentage").Scan(f.ctx, &session))
	assert.InDelta(t, 0.125, session.Start, 1e-9)
	assert.InDelta(t, 0.075, session.End, 1e-9)
}

// updateRecorder keeps the UPDATE statements a test's queries run.
type updateRecorder struct {
	mu      sync.Mutex
	updates []string
}

func (r *updateRecorder) BeforeQuery(ctx context.Context, _ *bun.QueryEvent) context.Context {
	return ctx
}

func (r *updateRecorder) AfterQuery(_ context.Context, event *bun.QueryEvent) {
	if strings.HasPrefix(strings.TrimSpace(event.Query), "UPDATE") {
		r.mu.Lock()
		r.updates = append(r.updates, event.Query)
		r.mu.Unlock()
	}
}

// Swapping A and B (100s each) ahead of C (200s) leaves what's in C, and
// the end, as they were, so their rows aren't written and the change feed
// has nothing new to send for them.
func TestMoveAudioTracks_WritesOnlyWhatMoves(t *testing.T) {
	t.Parallel()
	f := newPositionsFixture(t)
	file := f.addFile(f.book, "01.mp3")
	now := time.Now().UTC()
	f.exec(`INSERT INTO annotations (user_id, file_id, seconds, kind, source) VALUES (?, ?, 10, 'bookmark', 'web'), (?, ?, 250, 'bookmark', 'web')`, f.user.ID, file.ID, f.user.ID, file.ID)
	f.exec(`INSERT INTO reading_positions (user_id, file_id, seconds, percentage, source, occurred_at) VALUES (?, ?, 400, 1, 'web', ?)`, f.user.ID, file.ID, now)
	f.exec(`INSERT INTO reading_position_updates (user_id, file_id, seconds, percentage, source, occurred_at) VALUES (?, ?, 300, 0.75, 'web', ?)`, f.user.ID, file.ID, now)
	f.exec(`INSERT INTO reading_sessions (user_id, file_id, source, started_at, ended_at, start_percentage, end_percentage, measured, kind, duration)
		VALUES (?, ?, 'web', ?, ?, 0.6, 0.7, 1, 'listening', 40)`, f.user.ID, file.ID, now, now)
	recorder := &updateRecorder{}
	testdb.AddQueryHook(t, f.db, recorder)

	require.NoError(t, MoveAudioTracks(f.ctx, f.db, file.ID, 400, 400, []AudioTrackMove{
		{FromSeconds: 0, ToSeconds: 100},
		{FromSeconds: 100, ToSeconds: 0},
		{FromSeconds: 200, ToSeconds: 200},
	}))

	require.Len(t, recorder.updates, 1, "only the Bookmark in A moves: %v", recorder.updates)
	assert.Contains(t, recorder.updates[0], "UPDATE annotations")
}
