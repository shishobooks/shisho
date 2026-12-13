package koreaderplugin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// A dismissed copy's reading shows on Reading History as Unlinked
// Read-throughs, tied to the copy (ADR 0034).

// unlinked is the user's Unlinked Read-throughs, oldest first.
func (f *syncFixture) unlinked() []*models.ReadThrough {
	f.t.Helper()
	var rts []*models.ReadThrough
	require.NoError(f.t, f.db.NewSelect().Model(&rts).Where("rt.user_id = ? AND rt.book_id IS NULL", f.user.ID).
		OrderExpr("rt.id").Scan(f.ctx))
	return rts
}

// sessionsOn is the Reading Sessions on rt, earliest first.
func (f *syncFixture) sessionsOn(rt *models.ReadThrough) []*models.ReadingSession {
	f.t.Helper()
	var sessions []*models.ReadingSession
	require.NoError(f.t, f.db.NewSelect().Model(&sessions).Where("rs.read_through_id = ?", rt.ID).
		OrderExpr("rs.started_at").Scan(f.ctx))
	return sessions
}

func TestDismiss_TurnsTheCopysReadingIntoUnlinkedReadThroughs(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.heldOldCopy()
	assert.Empty(t, f.unlinked(), "a copy that's only unrecognized stays held out of sight")

	require.NoError(t, f.dismissAs(f.user, f.device))

	rts := f.unlinked()
	require.Len(t, rts, 1)
	rt := rts[0]
	assert.Equal(t, models.ReadThroughOutcomeFinished, rt.Outcome)
	require.NotNil(t, rt.BeginDay)
	assert.Equal(t, day(f.day1), *rt.BeginDay)
	require.NotNil(t, rt.EndDay)
	assert.Equal(t, day(f.day1), *rt.EndDay)
	require.NotNil(t, rt.BookTitle)
	assert.Equal(t, "The Left Hand of Darkness", *rt.BookTitle)
	assert.Equal(t, []string{"Ursula K. Le Guin"}, rt.BookAuthors)
	assert.Equal(t, []models.ReadThroughIdentifier{{Type: models.IdentifierTypeISBN13, Value: "9780441478125"}}, rt.BookIdentifiers)
	assert.Equal(t, ptr(16), rt.Rating, "its Rating goes with it")
	sessions := f.sessionsOn(rt)
	require.Len(t, sessions, 1)
	assert.Nil(t, sessions[0].FileID)
	assert.Equal(t, 30*60, sessions[0].Duration)

	assert.Zero(t, f.heldRows(), "the rows are its sessions now")
	assert.Equal(t, 1, f.heldEvents(), "only the place is held, for a link")
	books := f.listUnrecognized()
	require.Len(t, books, 1)
	assert.NotNil(t, books[0].DismissedAt)
	assert.Equal(t, 1, books[0].UnlinkedReadThroughs, "the Device's page says where they are")
	assert.Equal(t, 1, books[0].ReadingSessions)

	// Reading History and Reading Stats count it.
	history, total, err := f.reading.ListHistory(f.ctx, f.user.ID, reading.HistoryOptions{Unlinked: true, Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, 1, total)
	assert.Equal(t, rt.ID, history[0].ID)
	stats, err := f.reading.Stats(f.ctx, f.user, nil)
	require.NoError(t, err)
	assert.Equal(t, 1, stats.Totals.Finished)
	assert.Equal(t, 1, stats.Totals.UnlinkedFinished)
	assert.Equal(t, 30*60, stats.Totals.ReadingSeconds)
}

func TestDismiss_HistoryKeepsHistorysRules(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	start := f.day1.AddDate(-1, 0, 0)
	f.backfill(UploadPayload{
		Pages: append(pages(oldCopy, 1, 10, start), pages(oldCopy, 11, 99, start.AddDate(0, 0, 5))...),
		Events: []EventPayload{
			historyStatus("old-finished", oldCopy, KOReaderStatusFinished, day(start.AddDate(0, 0, 10))),
			historyRating("old-rated", oldCopy, 5, day(start.AddDate(0, 0, 10))),
		},
		Unrecognized: []UnrecognizedPayload{unrecognizedAbout()},
	})

	require.NoError(t, f.dismissAs(f.user, f.device))

	rts := f.unlinked()
	require.Len(t, rts, 1, "history's pages start nothing; its status makes the one Read-through")
	assert.Equal(t, models.ReadThroughOutcomeFinished, rts[0].Outcome)
	require.NotNil(t, rts[0].BeginDay)
	assert.Equal(t, day(start), *rts[0].BeginDay, "history begins on its first session's day")
	require.NotNil(t, rts[0].EndDay)
	assert.Equal(t, day(start.AddDate(0, 0, 10)), *rts[0].EndDay)
	assert.Equal(t, ptr(20), rts[0].Rating)
	assert.Len(t, f.sessionsOn(rts[0]), 2)
	assert.Zero(t, f.heldEvents())
}

func TestDismissed_LaterReadingLandsOnItsUnlinkedReadThroughs(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.upload(UploadPayload{Pages: pages(oldCopy, 1, 30, f.day1), Unrecognized: []UnrecognizedPayload{unrecognizedAbout()}})
	require.NoError(t, f.dismissAs(f.user, f.device))
	rts := f.unlinked()
	require.Len(t, rts, 1)
	assert.Equal(t, models.ReadThroughOutcomeUnderway, rts[0].Outcome, "real progress starts one")

	later := f.day1.AddDate(0, 0, 1)
	f.upload(UploadPayload{
		Pages: pages(oldCopy, 31, 100, later),
		Events: []EventPayload{
			{ID: "later-status", Type: PluginEventStatus, Document: oldCopy, At: later.Add(2 * time.Hour).Unix(), Status: KOReaderStatusFinished},
			{ID: "later-rating", Type: PluginEventRating, Document: oldCopy, At: later.Add(2 * time.Hour).Unix(), Rating: 3},
		},
		Unrecognized: []UnrecognizedPayload{unrecognizedAbout()},
	})

	rts = f.unlinked()
	require.Len(t, rts, 1, "it lands on the same one")
	assert.Equal(t, models.ReadThroughOutcomeFinished, rts[0].Outcome)
	require.NotNil(t, rts[0].EndDay)
	assert.Equal(t, day(later), *rts[0].EndDay)
	assert.Equal(t, ptr(12), rts[0].Rating)
	assert.Len(t, f.sessionsOn(rts[0]), 2)
	assert.Zero(t, f.heldRows())
	assert.Zero(t, f.heldEvents())

	// A finish it already has changes nothing.
	f.upload(UploadPayload{Events: []EventPayload{
		{ID: "again-status", Type: PluginEventStatus, Document: oldCopy, At: later.Add(3 * time.Hour).Unix(), Status: KOReaderStatusFinished},
	}})
	assert.Len(t, f.unlinked(), 1)
}

func TestDismissed_DetailsSentLaterReachItsUnlinkedReadThroughs(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.upload(UploadPayload{Pages: pages(oldCopy, 1, 30, f.day1)})
	require.NoError(t, f.dismissAs(f.user, f.device))
	rts := f.unlinked()
	require.Len(t, rts, 1)
	require.NotNil(t, rts[0].BookTitle)
	assert.Equal(t, "Untitled (0ddc0b7a)", *rts[0].BookTitle, "named as the Device's page names it")

	f.upload(UploadPayload{Unrecognized: []UnrecognizedPayload{unrecognizedAbout()}})

	rts = f.unlinked()
	require.Len(t, rts, 1)
	require.NotNil(t, rts[0].BookTitle)
	assert.Equal(t, "The Left Hand of Darkness", *rts[0].BookTitle)
	assert.Equal(t, []string{"Ursula K. Le Guin"}, rts[0].BookAuthors)
}

func TestDismissAll_TurnsEachCopysReadingIntoUnlinkedReadThroughs(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.heldOldCopy()
	another := unrecognizedAbout()
	another.Document = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	another.Title = "The Dispossessed"
	f.upload(UploadPayload{Pages: pages(another.Document, 1, 3, f.day1.Add(time.Hour)), Unrecognized: []UnrecognizedPayload{another}})

	require.NoError(t, f.dismissAllAs(f.user, f.device, oldCopy, another.Document))

	rts := f.unlinked()
	require.Len(t, rts, 2)
	titles := []string{*rts[0].BookTitle, *rts[1].BookTitle}
	assert.ElementsMatch(t, []string{"The Left Hand of Darkness", "The Dispossessed"}, titles)
}

func TestRestore_LeavesItsUnlinkedReadThroughs(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.heldOldCopy()
	require.NoError(t, f.dismissAs(f.user, f.device))

	require.NoError(t, f.restoreAs(f.user, f.device))

	rts := f.unlinked()
	require.Len(t, rts, 1)
	assert.Len(t, f.sessionsOn(rts[0]), 1)
	// A copy that's only unrecognized again holds what comes next.
	f.upload(UploadPayload{Pages: pages(oldCopy, 31, 40, f.day1.AddDate(0, 0, 1)), Unrecognized: []UnrecognizedPayload{unrecognizedAbout()}})
	assert.Equal(t, 10, f.heldRows())
	assert.Len(t, f.sessionsOn(rts[0]), 1)
}

func TestLink_ADismissedCopysUnlinkedReadThroughsMoveToTheBook(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.heldOldCopy()
	require.NoError(t, f.dismissAs(f.user, f.device))
	file := f.addBook(f.lib, "The Left Hand of Darkness", "Ursula K. Le Guin", models.FileTypeEPUB)

	require.NoError(t, f.linkAs(f.user, f.device, file.ID))

	assert.Empty(t, f.unlinked())
	rts := f.readThroughs(file)
	require.Len(t, rts, 1)
	assert.Equal(t, models.ReadThroughOutcomeFinished, rts[0].Outcome)
	assert.Nil(t, rts[0].BookTitle)
	sessions := f.sessionsOn(rts[0])
	require.Len(t, sessions, 1)
	require.NotNil(t, sessions[0].FileID)
	assert.Equal(t, file.ID, *sessions[0].FileID)
	assert.Equal(t, ptr(16), f.ratingUnits(file))
	stored, err := f.reading.RetrievePosition(f.ctx, f.user.ID, file.ID)
	require.NoError(t, err)
	require.NotNil(t, stored, "the place held for it is applied")
	assert.InDelta(t, 0.3, stored.Percentage, 1e-9)
	assert.Zero(t, f.heldEvents())
	assert.Equal(t, DocumentRecognized, f.lookupAs(f.device, oldCopy)[oldCopy])

	// It syncs from then on, rows next to its session extending it.
	f.upload(UploadPayload{Pages: pages(oldCopy, 31, 35, f.day1.Add(32*time.Minute))})
	assert.Len(t, f.sessionsOf(file), 1)
	assert.Empty(t, f.unlinked())
}

func TestLink_ADismissedCopysPassPairsWithTheBooksOwn(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.upload(UploadPayload{Pages: pages(oldCopy, 1, 30, f.day1), Unrecognized: []UnrecognizedPayload{unrecognizedAbout()}})
	require.NoError(t, f.dismissAs(f.user, f.device))
	f.upload(UploadPayload{Events: []EventPayload{
		{ID: "status", Type: PluginEventStatus, Document: oldCopy, At: f.day1.AddDate(0, 0, 1).Unix(), Status: KOReaderStatusFinished},
	}})
	file := f.addBook(f.lib, "The Left Hand of Darkness", "Ursula K. Le Guin", models.FileTypeEPUB)
	// The Book was marked read on the same day, with no begin day.
	end := day(f.day1.AddDate(0, 0, 1))
	_, err := f.db.NewInsert().Model(&models.ReadThrough{
		CreatedAt: time.Now(), UpdatedAt: time.Now(), UserID: f.user.ID, BookID: &file.BookID,
		EndDay: &end, Outcome: models.ReadThroughOutcomeFinished,
	}).Exec(f.ctx)
	require.NoError(t, err)

	require.NoError(t, f.linkAs(f.user, f.device, file.ID))

	rts := f.readThroughs(file)
	require.Len(t, rts, 1, "the same pass combines")
	require.NotNil(t, rts[0].BeginDay)
	assert.Equal(t, day(f.day1), *rts[0].BeginDay, "its begin day is filled in")
	assert.Equal(t, end, *rts[0].EndDay)
	assert.Len(t, f.sessionsOn(rts[0]), 1)
	assert.Empty(t, f.unlinked())
}

func TestLink_AnUnderwayPassOnAReferenceBookKeepsOnlyItsSessions(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.upload(UploadPayload{Pages: pages(oldCopy, 1, 30, f.day1), Unrecognized: []UnrecognizedPayload{unrecognizedAbout()}})
	require.NoError(t, f.dismissAs(f.user, f.device))
	file := f.addBook(f.lib, "The Left Hand of Darkness", "Ursula K. Le Guin", models.FileTypeEPUB)
	require.NoError(t, f.reading.MarkReference(f.ctx, f.user.ID, file.BookID, nil))

	require.NoError(t, f.linkAs(f.user, f.device, file.ID))

	assert.Empty(t, f.unlinked())
	assert.Empty(t, f.readThroughs(file), "a Reference Book has nothing underway")
	assert.Len(t, f.sessionsOf(file), 1)
	assert.Equal(t, models.ReadingStatusReference, f.status(file))
}

func TestChangeBook_LinkingOneOfItsReadThroughsLeavesTheCopy(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.heldOldCopy()
	require.NoError(t, f.dismissAs(f.user, f.device))
	file := f.addBook(f.lib, "The Left Hand of Darkness", "Ursula K. Le Guin", models.FileTypeEPUB)
	rt := f.unlinked()[0]

	_, err := f.reading.LinkReadThrough(f.ctx, rt, file.BookID, reading.LinkChoices{Today: day(time.Now())})
	require.NoError(t, err)

	books := f.listUnrecognized()
	require.Len(t, books, 1)
	assert.Nil(t, books[0].LinkedAt, "sync needs a File, which only linking the copy gives")
	assert.NotNil(t, books[0].DismissedAt)
	assert.Zero(t, books[0].UnlinkedReadThroughs, "its Read-through is the Book's now")
	assert.Zero(t, books[0].ReadingSessions, "its sessions moved with it")
	assert.Equal(t, DocumentHeld, f.lookupAs(f.device, oldCopy)[oldCopy])
	require.Len(t, f.readThroughs(file), 1)

	// Linking the copy afterward leaves the Read-through where the user put
	// it, and adds no second one.
	require.NoError(t, f.linkAs(f.user, f.device, file.ID))
	rts := f.readThroughs(file)
	require.Len(t, rts, 1)
	assert.Len(t, f.sessionsOn(rts[0]), 1)
	assert.Empty(t, f.unlinked())
}

func TestClaimed_LeavesADismissedCopysUnlinkedReadThroughs(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.heldOldCopy()
	require.NoError(t, f.dismissAs(f.user, f.device))

	f.upload(UploadPayload{Claimed: []string{oldCopy}})

	assert.Zero(t, f.heldEvents(), "only what's held is dropped")
	assert.Empty(t, f.listUnrecognized())
	rts := f.unlinked()
	require.Len(t, rts, 1)
	assert.Len(t, f.sessionsOn(rts[0]), 1)
}

func TestDeleteReading_DeletesADismissedCopysUnlinkedReadThroughs(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.heldOldCopy()
	require.NoError(t, f.dismissAs(f.user, f.device))
	require.Len(t, f.unlinked(), 1)

	require.NoError(t, f.deleteReadingAs(f.user, f.device))

	assert.Empty(t, f.unlinked())
	assert.Empty(t, f.sessions(f.user))
	assert.Zero(t, f.heldEvents())

	// Sent again after a restore, it's held, and dismissing again keeps it.
	require.NoError(t, f.restoreAs(f.user, f.device))
	f.backfill(UploadPayload{
		Pages:        pages(oldCopy, 1, 30, f.day1),
		Events:       []EventPayload{historyStatus("again", oldCopy, KOReaderStatusFinished, day(f.day1))},
		Unrecognized: []UnrecognizedPayload{unrecognizedAbout()},
	})
	assert.Empty(t, f.unlinked())
	require.NoError(t, f.dismissAs(f.user, f.device))
	rts := f.unlinked()
	require.Len(t, rts, 1)
	assert.Len(t, f.sessionsOn(rts[0]), 1)
}

func TestDismiss_AnotherUsersCopyIsTheirOwn(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.heldOldCopy()
	other := f.addUser("other", true)
	f.grantAll(other)
	device := f.addDevice(other, devices.DeviceTypeKOReader)
	f.backdate(device, time.Now().AddDate(0, -1, 0))
	rec := f.uploadAs(device, UploadPayload{Pages: pages(oldCopy, 1, 30, f.day1), Unrecognized: []UnrecognizedPayload{unrecognizedAbout()}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	require.NoError(t, f.dismissAs(f.user, f.device))

	theirs, err := f.db.NewSelect().Model((*models.ReadThrough)(nil)).Where("user_id = ?", other.ID).Count(f.ctx)
	require.NoError(t, err)
	assert.Zero(t, theirs)
	assert.Len(t, f.unlinked(), 1)
}

// dismissedBeforeKeeping marks oldCopy dismissed on device the way a copy
// dismissed before its reading became Unlinked Read-throughs is, its data
// still held.
func (f *syncFixture) dismissedBeforeKeeping(device *devices.Device) {
	f.t.Helper()
	_, err := f.db.NewUpdate().Model((*models.KOReaderUnrecognizedBook)(nil)).
		Set("dismissed_at = ?", time.Now()).
		Where("device_id = ? AND document = ?", device.ID, oldCopy).
		Exec(f.ctx)
	require.NoError(f.t, err)
}

func TestDismissed_ANewTitleReachesTheAppsFeed(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.upload(UploadPayload{Pages: pages(oldCopy, 1, 30, f.day1)})
	require.NoError(t, f.dismissAs(f.user, f.device))
	rt := f.unlinked()[0]
	seq := func() int64 {
		var seq int64
		require.NoError(t, f.db.NewSelect().Table("change_log_entries").Column("seq").
			Where("kind = 'read_through' AND record_id = ?", rt.ID).Scan(f.ctx, &seq))
		return seq
	}
	before := seq()

	f.upload(UploadPayload{Unrecognized: []UnrecognizedPayload{unrecognizedAbout()}})
	described := seq()
	assert.Greater(t, described, before, "the Shisho app learns its name")

	f.upload(UploadPayload{Unrecognized: []UnrecognizedPayload{unrecognizedAbout()}})
	assert.Equal(t, described, seq(), "the same details again change nothing")
}

func TestDismissAll_ABatchWithNothingLeftToDismissDoesntStopTheRest(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.heldOldCopy()
	now := time.Now()
	documents := make([]string, 0, 501)
	records := make([]*models.KOReaderUnrecognizedBook, 0, 500)
	for i := range 500 {
		document := fmt.Sprintf("%032x", i+1)
		documents = append(documents, document)
		records = append(records, &models.KOReaderUnrecognizedBook{
			DeviceID: f.device.ID, Document: document, UserID: f.user.ID, CreatedAt: now, UpdatedAt: now,
			Authors: []string{}, Identifiers: []string{}, DismissedAt: &now,
		})
	}
	_, err := f.db.NewInsert().Model(&records).Exec(f.ctx)
	require.NoError(t, err)

	require.NoError(t, f.dismissAllAs(f.user, f.device, append(documents, oldCopy)...))

	assert.Len(t, f.unlinked(), 1)
}

func TestUpload_KeepsWhatACopyDismissedBeforeStillHolds(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.heldOldCopy()
	f.dismissedBeforeKeeping(f.device)
	require.Empty(t, f.unlinked())

	// Reading anything else brings it along.
	f.upload(UploadPayload{Pages: pages("eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", 1, 3, f.day1.Add(2*time.Hour))})

	rts := f.unlinked()
	require.Len(t, rts, 1)
	assert.Equal(t, models.ReadThroughOutcomeFinished, rts[0].Outcome)
	assert.Equal(t, ptr(16), rts[0].Rating)
	assert.Len(t, f.sessionsOn(rts[0]), 1)
	assert.Zero(t, f.heldRows())
	assert.Equal(t, 1, f.heldEvents(), "only the place is held, for a link")
}

func TestClaimed_KeepsWhatADismissedCopyStillHeld(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.heldOldCopy()
	f.dismissedBeforeKeeping(f.device)

	f.upload(UploadPayload{Claimed: []string{oldCopy}})

	rts := f.unlinked()
	require.Len(t, rts, 1, "it was the user's, dismissed, before the other server claimed it")
	assert.Len(t, f.sessionsOn(rts[0]), 1)
	assert.Zero(t, f.heldEvents())
	assert.Empty(t, f.listUnrecognized())
}

func TestDismissed_ARatingClearedBeforeAnyReadThroughReachesTheBook(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	at := f.day1.Add(time.Hour)
	f.upload(UploadPayload{
		Events: []EventPayload{
			{ID: "rated", Type: PluginEventRating, Document: oldCopy, At: at.Unix(), Rating: 4},
			{ID: "cleared", Type: PluginEventRating, Document: oldCopy, At: at.Add(time.Minute).Unix(), Rating: 0, PreviousRating: 4},
		},
		Unrecognized: []UnrecognizedPayload{unrecognizedAbout()},
	})
	require.NoError(t, f.dismissAs(f.user, f.device))
	require.Empty(t, f.unlinked())
	assert.Equal(t, 2, f.heldEvents(), "both wait for a Read-through, or a link")

	file := f.addBook(f.lib, "The Left Hand of Darkness", "Ursula K. Le Guin", models.FileTypeEPUB)
	require.NoError(t, f.linkAs(f.user, f.device, file.ID))

	assert.Nil(t, f.ratingUnits(file), "the clear came last")
}

func TestDismissed_ShishosLaterStatusWins(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.upload(UploadPayload{Pages: pages(oldCopy, 1, 30, f.day1), Unrecognized: []UnrecognizedPayload{unrecognizedAbout()}})
	require.NoError(t, f.dismissAs(f.user, f.device))
	rt := f.unlinked()[0]
	// The user finished it on Reading History today.
	now := time.Now()
	today := day(now)
	rt.Outcome, rt.EndDay, rt.StateChangedAt = models.ReadThroughOutcomeFinished, &today, &now
	_, err := f.db.NewUpdate().Model(rt).Column("outcome", "end_day", "state_changed_at").WherePK().Exec(f.ctx)
	require.NoError(t, err)

	// The device, which still had it reading, puts it on hold.
	f.upload(UploadPayload{Events: []EventPayload{
		{ID: "on-hold", Type: PluginEventStatus, Document: oldCopy, At: now.Add(-time.Minute).Unix(),
			Status: KOReaderStatusOnHold, PreviousStatus: KOReaderStatusReading},
	}})

	rts := f.unlinked()
	require.Len(t, rts, 1, "the device's change loses")
	assert.Equal(t, models.ReadThroughOutcomeFinished, rts[0].Outcome)
}

func TestLink_EachOfADismissedCopysPassesPairsWithOneOfTheBooks(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.heldOldCopy()
	require.NoError(t, f.dismissAs(f.user, f.device))
	now := time.Now()
	// A second pass through the copy, two days on.
	begin, end := day(f.day1.AddDate(0, 0, 1)), day(f.day1.AddDate(0, 0, 2))
	document := oldCopy
	_, err := f.db.NewInsert().Model(&models.ReadThrough{
		CreatedAt: now, UpdatedAt: now, UserID: f.user.ID, KOReaderDocument: &document,
		BookTitle: ptr("The Left Hand of Darkness"), BookAuthors: []string{}, BookIdentifiers: []models.ReadThroughIdentifier{},
		BeginDay: &begin, EndDay: &end, Outcome: models.ReadThroughOutcomeFinished,
	}).Exec(f.ctx)
	require.NoError(t, err)
	file := f.addBook(f.lib, "The Left Hand of Darkness", "Ursula K. Le Guin", models.FileTypeEPUB)
	// The Book has one pass, overlapping both.
	first := day(f.day1)
	_, err = f.db.NewInsert().Model(&models.ReadThrough{
		CreatedAt: now, UpdatedAt: now, UserID: f.user.ID, BookID: &file.BookID,
		BeginDay: &first, EndDay: &end, Outcome: models.ReadThroughOutcomeFinished,
	}).Exec(f.ctx)
	require.NoError(t, err)

	require.NoError(t, f.linkAs(f.user, f.device, file.ID))

	assert.Len(t, f.readThroughs(file), 2, "the Book's pass takes the first, and the second stays its own")
	assert.Empty(t, f.unlinked())
}

func TestDeleteReading_LeavesAnotherDevicesReadingOfTheCopy(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.heldOldCopy()
	other := f.addDevice(f.user, devices.DeviceTypeKOReader)
	f.backdate(other, time.Now().AddDate(0, -1, 0))
	rec := f.uploadAs(other, UploadPayload{Pages: pages(oldCopy, 31, 40, f.day1.Add(3*time.Hour)), Unrecognized: []UnrecognizedPayload{unrecognizedAbout()}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(t, f.dismissAs(f.user, f.device))
	require.NoError(t, f.dismissAs(f.user, other))
	rts := f.unlinked()
	require.Len(t, rts, 1)
	require.Len(t, f.sessionsOn(rts[0]), 2)

	require.NoError(t, f.deleteReadingAs(f.user, f.device))

	rts = f.unlinked()
	require.Len(t, rts, 1, "the other Device's reading keeps it")
	sessions := f.sessionsOn(rts[0])
	require.Len(t, sessions, 1)
	assert.Equal(t, &other.ID, sessions[0].SourceDeviceID)
}

func TestChangeBook_LaterReadingInTheCopyLeavesTheBooksSessions(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.heldOldCopy()
	require.NoError(t, f.dismissAs(f.user, f.device))
	file := f.addBook(f.lib, "The Left Hand of Darkness", "Ursula K. Le Guin", models.FileTypeEPUB)
	rt := f.unlinked()[0]
	linked, err := f.reading.LinkReadThrough(f.ctx, rt, file.BookID, reading.LinkChoices{Today: day(time.Now())})
	require.NoError(t, err)

	// More reading in the copy, right after the session now on the Book.
	f.upload(UploadPayload{Pages: pages(oldCopy, 31, 35, f.day1.Add(32*time.Minute)), Unrecognized: []UnrecognizedPayload{unrecognizedAbout()}})

	sessions := f.sessionsOn(linked)
	require.Len(t, sessions, 1)
	assert.Equal(t, 30*60, sessions[0].Duration, "the copy's reading no longer extends it")
	assert.Len(t, f.sessions(f.user), 2)
}

func TestDismiss_KeepsAStatusTheCopysOwnReadingDidntChange(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.upload(UploadPayload{
		Pages: pages(oldCopy, 1, 30, f.day1),
		Events: []EventPayload{
			{ID: "on-hold", Type: PluginEventStatus, Document: oldCopy, At: f.day1.Add(40 * time.Minute).Unix(),
				Status: KOReaderStatusOnHold, PreviousStatus: KOReaderStatusFinished},
		},
		Unrecognized: []UnrecognizedPayload{unrecognizedAbout()},
	})

	require.NoError(t, f.dismissAs(f.user, f.device))

	rts := f.unlinked()
	require.Len(t, rts, 1)
	assert.Equal(t, models.ReadThroughOutcomeUnderway, rts[0].Outcome)
	assert.True(t, rts[0].Paused, "the pass its pages started is no change of Shisho's")
	assert.Zero(t, f.heldEvents())
}

func TestDeleteReading_LeavesAStatusAnotherDeviceSent(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	at := f.day1.Add(time.Hour)
	f.upload(UploadPayload{
		Events:       []EventPayload{{ID: "place", Type: PluginEventPosition, Document: oldCopy, At: at.Unix(), Progress: xpointerA, Percentage: ptr(0.3)}},
		Unrecognized: []UnrecognizedPayload{unrecognizedAbout()},
	})
	other := f.addDevice(f.user, devices.DeviceTypeKOReader)
	f.backdate(other, time.Now().AddDate(0, -1, 0))
	rec := f.uploadAs(other, UploadPayload{
		Events:       []EventPayload{{ID: "finished", Type: PluginEventStatus, Document: oldCopy, At: at.Unix(), Status: KOReaderStatusFinished}},
		Unrecognized: []UnrecognizedPayload{unrecognizedAbout()},
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(t, f.dismissAs(f.user, f.device))
	require.NoError(t, f.dismissAs(f.user, other))
	require.Len(t, f.unlinked(), 1)

	require.NoError(t, f.deleteReadingAs(f.user, f.device))

	assert.Len(t, f.unlinked(), 1, "the other Device's finish stays")
}

func TestDismiss_ItsUnlinkedReadThroughsGetBooksSuggested(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.heldOldCopy()
	// Only the ISBN KOReader knows of the copy ties it to this Book.
	f.addBook(f.lib, "An Ambassador on Gethen", "Someone Else", models.FileTypeEPUB, "9780441478125")
	// As a request loads the user, with the libraries they reach.
	user := *f.user
	user.LibraryAccess = []*models.UserLibraryAccess{{UserID: user.ID, LibraryID: &f.lib.ID}}
	count, err := f.reading.SuggestionCount(f.ctx, &user)
	require.NoError(t, err)
	require.Zero(t, count)

	require.NoError(t, f.dismissAs(f.user, f.device))

	count, err = f.reading.SuggestionCount(f.ctx, &user)
	require.NoError(t, err)
	assert.Equal(t, 1, count)
}

// dismissedAs dismisses oldCopy on device and returns what the page is
// told dismissing made.
func (f *syncFixture) dismissedAs(user *models.User, device *devices.Device) DismissResponse {
	f.t.Helper()
	rec, err := f.web(f.h.dismissUnrecognized, http.MethodPost, "/", user, "", "id", device.ID, "document", oldCopy)
	require.NoError(f.t, err)
	require.Equal(f.t, http.StatusOK, rec.Code, rec.Body.String())
	var response DismissResponse
	require.NoError(f.t, json.Unmarshal(rec.Body.Bytes(), &response))
	return response
}

func TestDismiss_SaysWhatItsReadingBecame(t *testing.T) {
	t.Parallel()

	t.Run("Read-throughs", func(t *testing.T) {
		t.Parallel()
		f := newSyncFixture(t)
		f.heldOldCopy()
		assert.Equal(t, DismissResponse{UnlinkedReadThroughs: 1, ReadingSessions: 1}, f.dismissedAs(f.user, f.device))
	})

	t.Run("history's pages with no status start no Read-through", func(t *testing.T) {
		t.Parallel()
		f := newSyncFixture(t)
		f.backfill(UploadPayload{Pages: pages(oldCopy, 1, 30, f.day1), Unrecognized: []UnrecognizedPayload{unrecognizedAbout()}})
		assert.Equal(t, DismissResponse{UnlinkedReadThroughs: 0, ReadingSessions: 1}, f.dismissedAs(f.user, f.device))
		books := f.listUnrecognized()
		require.Len(t, books, 1)
		assert.Zero(t, books[0].UnlinkedReadThroughs)
		assert.Equal(t, 1, books[0].ReadingSessions, "the Device's page says where they count")
	})

	t.Run("a Rating alone waits for a Read-through", func(t *testing.T) {
		t.Parallel()
		f := newSyncFixture(t)
		f.upload(UploadPayload{
			Events:       []EventPayload{{ID: "rated", Type: PluginEventRating, Document: oldCopy, At: f.day1.Unix(), Rating: 4}},
			Unrecognized: []UnrecognizedPayload{unrecognizedAbout()},
		})
		assert.Equal(t, DismissResponse{}, f.dismissedAs(f.user, f.device))
	})
}

func TestDismissAll_SaysWhatTheirReadingBecame(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.heldOldCopy()
	another := unrecognizedAbout()
	another.Document = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
	f.backfill(UploadPayload{Pages: pages(another.Document, 1, 30, f.day1.Add(2*time.Hour)), Unrecognized: []UnrecognizedPayload{another}})
	body, err := json.Marshal(DismissAllPayload{Documents: []string{oldCopy, another.Document}})
	require.NoError(t, err)

	rec, err := f.web(f.h.dismissAllUnrecognized, http.MethodPost, "/", f.user, string(body), "id", f.device.ID)

	require.NoError(t, err)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var response DismissResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
	assert.Equal(t, DismissResponse{UnlinkedReadThroughs: 1, ReadingSessions: 2}, response)
}

func TestDismissed_SessionsWithNoReadThroughAreNamedOnTheCalendar(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.backfill(UploadPayload{Pages: append(pages(oldCopy, 1, 10, f.day1), pages(oldCopy, 11, 20, f.day1.Add(5*time.Hour))...),
		Unrecognized: []UnrecognizedPayload{unrecognizedAbout()}})
	require.NoError(t, f.dismissAs(f.user, f.device))
	require.Empty(t, f.unlinked())

	require.Len(t, f.sessions(f.user), 2)

	calendar, err := f.reading.StatsCalendar(f.ctx, f.user, f.day1.Year(), int(f.day1.Month()))
	require.NoError(t, err)
	require.Len(t, calendar.Books, 1, "both sessions are the copy's")
	assert.Equal(t, "The Left Hand of Darkness", calendar.Books[0].Title)
	assert.True(t, calendar.Books[0].Unlinked)

	onDay, err := f.reading.StatsDay(f.ctx, f.user, day(f.day1))
	require.NoError(t, err)
	require.Len(t, onDay.Sessions, 2)
	for _, session := range onDay.Sessions {
		assert.Equal(t, calendar.Books[0].Key, session.Book.Key)
	}
}

func TestDismissed_ACopysReadThroughAndItsSessionsWithNoneAreOneBookOnTheCalendar(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	// History with no status makes no Read-through; reading on the next
	// day starts one, which history from before it isn't on.
	f.backfill(UploadPayload{Pages: pages(oldCopy, 1, 10, f.day1), Unrecognized: []UnrecognizedPayload{unrecognizedAbout()}})
	require.NoError(t, f.dismissAs(f.user, f.device))
	require.Empty(t, f.unlinked())
	later := f.day1.AddDate(0, 0, 1)
	f.upload(UploadPayload{Pages: pages(oldCopy, 11, 20, later)})
	unlinked := f.unlinked()
	require.Len(t, unlinked, 1)

	keys := map[string]string{}
	for _, at := range []time.Time{f.day1, later} {
		calendar, err := f.reading.StatsCalendar(f.ctx, f.user, at.Year(), int(at.Month()))
		require.NoError(t, err)
		for _, book := range calendar.Books {
			keys[book.Key] = book.Title
		}
	}
	// Under the Read-through's own key, which the app matches a finish it
	// deleted offline by.
	assert.Equal(t, map[string]string{"read-through-" + strconv.Itoa(unlinked[0].ID): "The Left Hand of Darkness"}, keys,
		"one book, as a Book's Read-throughs and Sessions are")
}

func TestDismissed_SessionsOfACopyWithNoTitleAreNamedByItsHash(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	about := unrecognizedAbout()
	about.Title = ""
	f.backfill(UploadPayload{Pages: pages(oldCopy, 1, 10, f.day1), Unrecognized: []UnrecognizedPayload{about}})
	require.NoError(t, f.dismissAs(f.user, f.device))

	calendar, err := f.reading.StatsCalendar(f.ctx, f.user, f.day1.Year(), int(f.day1.Month()))
	require.NoError(t, err)
	require.Len(t, calendar.Books, 1)
	assert.Equal(t, "Untitled ("+oldCopy[:8]+")", calendar.Books[0].Title)
}

// importedUnlinked records an Unlinked Read-through as a History Import
// leaves one for the copy's book when it isn't in Shisho: finished on
// endDay, with no begin day, as Goodreads has it.
func (f *syncFixture) importedUnlinked(endDay string, rating *int) *models.ReadThrough {
	f.t.Helper()
	now := time.Now()
	title := "The Left Hand of Darkness"
	rt := &models.ReadThrough{
		CreatedAt: now, UpdatedAt: now, UserID: f.user.ID,
		BookTitle: &title, BookAuthors: []string{"Ursula K. Le Guin"}, BookIdentifiers: []models.ReadThroughIdentifier{},
		EndDay: &endDay, Outcome: models.ReadThroughOutcomeFinished, Rating: rating,
	}
	_, err := f.db.NewInsert().Model(rt).Exec(f.ctx)
	require.NoError(f.t, err)
	return rt
}

func TestDismiss_PairsWithTheSamePassAnImportBroughtIn(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	imported := f.importedUnlinked(day(f.day1), ptr(18))
	earlier := f.importedUnlinked("2015-04-02", nil)
	f.heldOldCopy()

	require.NoError(t, f.dismissAs(f.user, f.device))

	rts := f.unlinked()
	require.Len(t, rts, 2, "the copy's pass is the one the import brought in")
	rt := rts[0]
	assert.Equal(t, imported.ID, rt.ID)
	require.NotNil(t, rt.BeginDay)
	assert.Equal(t, day(f.day1), *rt.BeginDay, "the copy fills in the day it began")
	assert.Equal(t, day(f.day1), *rt.EndDay)
	assert.Equal(t, ptr(18), rt.Rating, "the import's Rating stays")
	assert.Len(t, f.sessionsOn(rt), 1)
	require.NotNil(t, rt.KOReaderDocument)
	assert.Equal(t, oldCopy, *rt.KOReaderDocument, "what the copy sends later lands on it")
	assert.Equal(t, earlier.ID, rts[1].ID, "a pass the copy doesn't have stays the import's")
	assert.Nil(t, rts[1].KOReaderDocument)
	books := f.listUnrecognized()
	require.Len(t, books, 1)
	assert.Equal(t, 1, books[0].UnlinkedReadThroughs)
}

func TestDeleteReading_KeepsThePassAnImportBroughtInBeforeTheCopyWasDismissed(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	imported := f.importedUnlinked(day(f.day1), ptr(18))
	f.heldOldCopy()
	require.NoError(t, f.dismissAs(f.user, f.device))
	require.Len(t, f.unlinked(), 1)

	require.NoError(t, f.deleteReadingAs(f.user, f.device))

	rts := f.unlinked()
	require.Len(t, rts, 1, "the import's pass stays")
	assert.Equal(t, imported.ID, rts[0].ID)
	assert.Nil(t, rts[0].KOReaderDocument, "it's no longer the copy's")
	assert.Equal(t, ptr(18), rts[0].Rating)
	require.NotNil(t, rts[0].EndDay)
	assert.Equal(t, day(f.day1), *rts[0].EndDay)
	assert.Empty(t, f.sessions(f.user), "the copy's reading goes")
}

func TestDeleteReading_KeepsThePassAnImportBroughtInAfterTheCopyWasDismissed(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.heldOldCopy()
	require.NoError(t, f.dismissAs(f.user, f.device))
	end := day(f.day1)
	_, err := f.reading.ApplyImport(f.ctx, f.user.ID, []reading.ImportItem{{
		Title:       "The Left Hand of Darkness",
		Authors:     []string{"Ursula K. Le Guin"},
		Passes:      []models.HistoryImportPass{{Outcome: models.ReadThroughOutcomeFinished, EndDay: &end}},
		RatingUnits: ptr(18),
	}}, day(f.day1), noImportRecord)
	require.NoError(t, err)
	require.Len(t, f.unlinked(), 1, "the import's pass is the copy's")

	require.NoError(t, f.deleteReadingAs(f.user, f.device))

	rts := f.unlinked()
	require.Len(t, rts, 1, "the import's pass stays")
	assert.Nil(t, rts[0].KOReaderDocument, "it's no longer the copy's")
	assert.Empty(t, f.sessions(f.user), "the copy's reading goes")
}

func TestDeleteReading_StillDeletesTheCopysOwnPassBesideAnImportsGroup(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.heldOldCopy()
	require.NoError(t, f.dismissAs(f.user, f.device))
	end := "2015-04-02"
	_, err := f.reading.ApplyImport(f.ctx, f.user.ID, []reading.ImportItem{{
		Title:   "The Left Hand of Darkness",
		Authors: []string{"Ursula K. Le Guin"},
		Passes:  []models.HistoryImportPass{{Outcome: models.ReadThroughOutcomeFinished, EndDay: &end}},
	}}, day(f.day1), noImportRecord)
	require.NoError(t, err)
	require.Len(t, f.unlinked(), 2)

	require.NoError(t, f.deleteReadingAs(f.user, f.device))

	rts := f.unlinked()
	require.Len(t, rts, 1, "only the import's own pass stays")
	require.NotNil(t, rts[0].EndDay)
	assert.Equal(t, end, *rts[0].EndDay)
}

// noImportRecord is ApplyImport's finish for a test with no History Import
// to record.
func noImportRecord(context.Context, bun.Tx, reading.ImportCounts) error { return nil }

func TestDismissed_ASyncLaterDoesntPairTheImportsPassesWithEachOther(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	end := day(f.day1)
	begin := day(f.day1.AddDate(0, 0, -2))
	// Two finishes the same day: a reread the import keeps as two.
	_, err := f.reading.ApplyImport(f.ctx, f.user.ID, []reading.ImportItem{{
		Title:   "The Left Hand of Darkness",
		Authors: []string{"Ursula K. Le Guin"},
		Passes: []models.HistoryImportPass{
			{Outcome: models.ReadThroughOutcomeFinished, BeginDay: &begin, EndDay: &end},
			{Outcome: models.ReadThroughOutcomeFinished, BeginDay: &end, EndDay: &end},
		},
	}}, end, noImportRecord)
	require.NoError(t, err)
	require.Len(t, f.unlinked(), 2)
	f.heldOldCopy()
	require.NoError(t, f.dismissAs(f.user, f.device))
	require.Len(t, f.unlinked(), 2)

	f.upload(UploadPayload{Unrecognized: []UnrecognizedPayload{unrecognizedAbout()}})

	assert.Len(t, f.unlinked(), 2, "the paired one isn't paired again")
}

func TestDeleteReading_UntiesAnImportsPassThatHasReadingFromElsewhere(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	rt := f.importedUnlinked(day(f.day1), ptr(18))
	_, err := f.db.NewInsert().Model(&models.ReadingSession{
		CreatedAt: time.Now(), UserID: f.user.ID, ReadThroughID: &rt.ID,
		StartedAt: f.day1, EndedAt: f.day1.Add(time.Minute),
		Source: models.ReadingSourceWebReader, Kind: models.ReadingKindReading, Duration: 60,
	}).Exec(f.ctx)
	require.NoError(t, err)
	f.heldOldCopy()
	require.NoError(t, f.dismissAs(f.user, f.device))
	require.Len(t, f.sessionsOn(rt), 2)

	require.NoError(t, f.deleteReadingAs(f.user, f.device))

	rts := f.unlinked()
	require.Len(t, rts, 1)
	assert.Nil(t, rts[0].KOReaderDocument, "linking the copy later leaves it")
	assert.Len(t, f.sessionsOn(rt), 1)
}
