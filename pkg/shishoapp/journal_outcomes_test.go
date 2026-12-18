package shishoapp

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// resets names each result's reset_positions, as "id:true", "id:false", or
// "id:-" when the answer doesn't say.
func resets(resp JournalResponse) []string {
	out := make([]string, len(resp.Results))
	for i, r := range resp.Results {
		switch {
		case r.ResetPositions == nil:
			out[i] = r.ID + ":-"
		case *r.ResetPositions:
			out[i] = r.ID + ":true"
		default:
			out[i] = r.ID + ":false"
		}
	}
	return out
}

// sendResets sends events in one batch and returns whether each reset the
// Book's places.
func (f *readingFixture) sendResets(events ...any) []string {
	f.t.Helper()
	return resets(f.journal(f.credential, time.Now().UTC(), events...))
}

// underwayElsewhere starts a Read-through of bookID as another device does.
func (f *readingFixture) underwayElsewhere(bookID int) int {
	f.t.Helper()
	f.exec(`INSERT INTO read_throughs (user_id, book_id, begin_day, outcome, began_at, state_changed_at, created_at, updated_at)
		VALUES (?, ?, '2026-03-01', 'underway', ?, ?, ?, ?)`, f.userID, bookID, f.ago(2*time.Hour), f.ago(2*time.Hour), f.now, f.now)
	var id int
	require.NoError(f.t, f.db.QueryRowContext(f.ctx, `SELECT id FROM read_throughs WHERE user_id = ? AND book_id = ? AND outcome = 'underway'`,
		f.userID, bookID).Scan(&id))
	return id
}

// The answer to a Start or an Add to To Read says whether the server took
// the Book's places back to the start, which it doesn't for a Book another
// device started first, and a resent event answered as a duplicate says the
// same.
func TestJournal_AnswersSayWhetherPlacesWereReset(t *testing.T) {
	t.Parallel()
	f := newReadingFixture(t)
	f.underwayElsewhere(2)

	assert.Equal(t, []string{"start:true", "late:false", "add:true", "addUnderway:false", "rate:false"}, f.sendResets(
		event("start", JournalEventReadThroughStart, f.ago(time.Hour), book(1)),
		event("late", JournalEventReadThroughStart, f.ago(time.Hour), book(2)),
		event("add", JournalEventToReadAdd, f.ago(time.Hour), book(3)),
		event("addUnderway", JournalEventToReadAdd, f.ago(time.Hour), book(2)),
		event("rate", JournalEventRatingSet, f.ago(time.Hour), map[string]any{"book_id": 1, "rating": 8}),
	))
	resp := f.journal(f.credential, time.Now().UTC(),
		event("start", JournalEventReadThroughStart, f.ago(time.Hour), book(1)),
		event("late", JournalEventReadThroughStart, f.ago(time.Hour), book(2)),
	)
	assert.Equal(t, []string{"start:duplicate", "late:duplicate"}, results(resp))
	assert.Equal(t, []string{"start:true", "late:false"}, resets(resp), "a duplicate says what the first answer did")

	// An event taken in before the server kept outcomes can't say.
	f.exec(`INSERT INTO app_journal_events (user_id, installation_id, event_id, event_type, created_at)
		SELECT user_id, installation_id, 'old', 'read_through_start', created_at FROM app_journal_events WHERE event_id = 'start'`)
	assert.Equal(t, []string{"old:-"}, f.sendResets(event("old", JournalEventReadThroughStart, f.ago(time.Hour), book(1))))
}

// A delete can name the event that made the Read-through: the server
// deletes what that event made, and nothing when it made none, as a Start
// for a Book another device had started already.
func TestJournal_ADeleteNamesTheEventThatMadeTheReadThrough(t *testing.T) {
	t.Parallel()
	f := newReadingFixture(t)
	f.exec(`INSERT INTO files (id, library_id, book_id, filepath, file_type, filesize_bytes, audiobook_duration_seconds)
		VALUES (5, 1, 3, '/ivanhoe.m4b', 'm4b', 1, 6000)`)
	other := f.underwayElsewhere(2)
	listened := position(5, 600, 0.1)
	listened["listened_seconds"] = 300

	assert.Equal(t, []string{"start:accepted", "late:accepted", "read:accepted", "listen:accepted"}, f.send(
		event("start", JournalEventReadThroughStart, f.ago(time.Hour), book(1)),
		event("late", JournalEventReadThroughStart, f.ago(time.Hour), book(2)),
		event("read", JournalEventReadThroughFinish, f.ago(50*time.Minute), book(1)),
		event("listen", JournalEventReadingPosition, f.ago(40*time.Minute), listened),
	))
	require.Equal(t, []string{"finished"}, f.readThroughs(1))
	require.Equal(t, []string{"underway"}, f.readThroughs(3), "listening started one")

	byEvent := func(id string) map[string]any { return map[string]any{"made_by": id, "day": "2026-03-01"} }
	assert.Equal(t, []string{"delStart:accepted", "delLate:accepted", "delListen:accepted", "delUnknown:accepted"}, f.send(
		event("delStart", JournalEventReadThroughDelete, f.ago(30*time.Minute), byEvent("start")),
		event("delLate", JournalEventReadThroughDelete, f.ago(30*time.Minute), byEvent("late")),
		event("delListen", JournalEventReadThroughDelete, f.ago(30*time.Minute), byEvent("listen")),
		event("delUnknown", JournalEventReadThroughDelete, f.ago(30*time.Minute), byEvent("never-sent")),
	))
	assert.Empty(t, f.readThroughs(1), "the Start made it, and the Finish ended the same one")
	assert.Equal(t, 1, f.count(`SELECT COUNT(*) FROM read_throughs WHERE id = ?`, other), "the late Start made none, so another device's stays")
	assert.Empty(t, f.readThroughs(3))

	// One taken in before the server kept outcomes counts as having made
	// none.
	f.send(event("again", JournalEventReadThroughStart, f.ago(20*time.Minute), book(1)))
	f.exec(`UPDATE app_journal_events SET made_read_through_id = NULL, reset_positions = NULL WHERE event_id = 'again'`)
	assert.Equal(t, []string{"delOld:accepted"}, f.send(event("delOld", JournalEventReadThroughDelete, f.ago(10*time.Minute), byEvent("again"))))
	assert.Equal(t, []string{"underway"}, f.readThroughs(1))

	// Exactly one of the three names.
	assert.Equal(t, []string{"both:refused", "none:refused"}, f.send(
		event("both", JournalEventReadThroughDelete, f.ago(time.Minute), map[string]any{"made_by": "start", "book_id": 1}),
		event("none", JournalEventReadThroughDelete, f.ago(time.Minute), map[string]any{"day": "2026-03-01"}),
	))
}

// A finish with nothing underway makes a Read-through of its own, which a
// delete naming it deletes, and a Mark as Did Not Finish ending another
// device's makes none.
func TestJournal_AFinishWithNothingUnderwayMakesOne(t *testing.T) {
	t.Parallel()
	f := newReadingFixture(t)
	f.underwayElsewhere(2)
	f.send(
		event("read", JournalEventReadThroughFinish, f.ago(time.Hour), book(1)),
		event("dnf", JournalEventReadThroughAbandon, f.ago(time.Hour), book(2)),
	)
	require.Equal(t, []string{"finished"}, f.readThroughs(1))
	require.Equal(t, []string{"abandoned"}, f.readThroughs(2))
	f.send(
		event("delRead", JournalEventReadThroughDelete, f.ago(30*time.Minute), map[string]any{"made_by": "read"}),
		event("delDNF", JournalEventReadThroughDelete, f.ago(30*time.Minute), map[string]any{"made_by": "dnf"}),
	)
	assert.Empty(t, f.readThroughs(1))
	assert.Equal(t, []string{"abandoned"}, f.readThroughs(2))
}

// Reading Stats and its Calendar say the feed's cursor they reflect, and
// the feed says each entry's place in it, so the app can tell which
// finishes a copy counts.
func TestStats_SayTheFeedCursorTheyReflect(t *testing.T) {
	t.Parallel()
	f := newReadingFixture(t)
	f.send(event("read", JournalEventReadThroughFinish, f.ago(time.Hour), book(2)))
	page := f.changes(f.credential, 0, 500)
	require.NotEmpty(t, page.Entries)
	for _, e := range page.Entries {
		assert.Positive(t, e.Seq)
	}
	last := page.Entries[len(page.Entries)-1].Seq

	for _, path := range []string{"/mobile/stats", "/mobile/stats/calendar?year=2026&month=3", "/mobile/stats/day?day=2026-03-01"} {
		rec := f.do(call{path: path, credential: f.credential})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var resp struct {
			FeedCursor *int64 `json:"feed_cursor"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.NotNil(t, resp.FeedCursor, path)
		assert.GreaterOrEqual(t, *resp.FeedCursor, last, path)
	}
}

// The server lists that it keeps what each event made to protocol 1, and
// protocol 2 has it in its baseline.
func TestContract_ListsJournalOutcomes(t *testing.T) {
	t.Parallel()
	contract, err := NewContract("")
	require.NoError(t, err)
	assert.Contains(t, contract.Capabilities(1), CapabilityJournalOutcomes)
}

// Deleting the Read-through underway takes the Book's places back to the
// start, and the answer says so; deleting a finished one doesn't.
func TestJournal_ADeleteOfTheOneUnderwaySaysItResetPlaces(t *testing.T) {
	t.Parallel()
	f := newReadingFixture(t)
	f.send(
		event("start", JournalEventReadThroughStart, f.ago(time.Hour), book(1)),
		event("read", JournalEventReadThroughFinish, f.ago(time.Hour), book(2)),
	)
	byEvent := func(id string) map[string]any { return map[string]any{"made_by": id, "day": "2026-03-01"} }
	assert.Equal(t, []string{"delStart:true", "delRead:false"}, f.sendResets(
		event("delStart", JournalEventReadThroughDelete, f.ago(30*time.Minute), byEvent("start")),
		event("delRead", JournalEventReadThroughDelete, f.ago(30*time.Minute), byEvent("read")),
	))
	assert.Equal(t, []string{"delStart:true"}, f.sendResets(
		event("delStart", JournalEventReadThroughDelete, f.ago(30*time.Minute), byEvent("start")),
	), "a duplicate says what the first answer did")
}

// The cursor Reading Stats name is the user's own place in the feed, so a
// library scan or another user writing meanwhile doesn't keep it from being
// named.
func TestStats_FeedCursorIsTheUsersOwn(t *testing.T) {
	t.Parallel()
	f := newReadingFixture(t)
	f.send(event("read", JournalEventReadThroughFinish, f.ago(time.Hour), book(2)))
	f.exec(`INSERT INTO change_log_entries (kind, record_id, library_id, deleted, changed_at) VALUES ('book', 999, 1, FALSE, ?)`, f.now)
	var scanned int64
	require.NoError(t, f.db.QueryRowContext(f.ctx, `SELECT MAX(seq) FROM change_log_entries`).Scan(&scanned))
	var own int64
	require.NoError(t, f.db.QueryRowContext(f.ctx, `SELECT MAX(seq) FROM change_log_entries WHERE user_id = ?`, f.userID).Scan(&own))

	rec := f.do(call{path: "/mobile/stats", credential: f.credential})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var resp struct {
		FeedCursor *int64 `json:"feed_cursor"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.NotNil(t, resp.FeedCursor)
	assert.Equal(t, own, *resp.FeedCursor)
	assert.Less(t, *resp.FeedCursor, scanned)
}

// A Read-through's document says where in the feed its end last changed,
// which a Book deleted later moves its entry past but leaves alone, so the
// app can tell a copy of Reading Stats counted the finish.
func TestFeed_AReadThroughSaysWhereItsEndChanged(t *testing.T) {
	t.Parallel()
	f := newReadingFixture(t)
	f.send(event("read", JournalEventReadThroughFinish, f.ago(time.Hour), book(2)))
	rec := f.do(call{path: "/mobile/stats", credential: f.credential})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var stats struct {
		FeedCursor *int64 `json:"feed_cursor"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &stats))
	require.NotNil(t, stats.FeedCursor)

	// The Book is deleted, which unlinks its Read-throughs.
	f.exec(`UPDATE read_throughs SET book_id = NULL, book_title = 'Gone' WHERE user_id = ? AND book_id = 2`, f.userID)

	var found *FeedEntry
	page := f.changes(f.credential, 0, 500)
	for i, e := range page.Entries {
		if e.ReadThrough != nil {
			found = &page.Entries[i]
		}
	}
	require.NotNil(t, found)
	assert.Nil(t, found.ReadThrough.BookID)
	assert.Greater(t, found.Seq, *stats.FeedCursor, "unlinking moved the entry")
	require.NotNil(t, found.ReadThrough.EndSeq)
	assert.LessOrEqual(t, *found.ReadThrough.EndSeq, *stats.FeedCursor)

	// Changing the end moves it on.
	f.exec(`UPDATE read_throughs SET end_day = '2026-03-02' WHERE id = ?`, found.ID)
	page = f.changes(f.credential, found.Seq, 500)
	require.Len(t, page.Entries, 1)
	require.NotNil(t, page.Entries[0].ReadThrough.EndSeq)
	assert.Equal(t, page.Entries[0].Seq, *page.Entries[0].ReadThrough.EndSeq)

	// So does changing only its outcome.
	f.exec(`UPDATE read_throughs SET outcome = 'abandoned' WHERE id = ?`, found.ID)
	page = f.changes(f.credential, page.Entries[0].Seq, 500)
	require.Len(t, page.Entries, 1)
	require.NotNil(t, page.Entries[0].ReadThrough.EndSeq)
	assert.Equal(t, page.Entries[0].Seq, *page.Entries[0].ReadThrough.EndSeq)
}
