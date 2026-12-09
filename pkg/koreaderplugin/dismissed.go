package koreaderplugin

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/identifiers"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
)

// A dismissed copy's reading shows on Reading History as Unlinked
// Read-throughs, tied to the copy (ADR 0034). Dismissing it turns what was
// held for it into them, and what arrives for it later lands on them. Its
// positions stay held, since a place needs a File, until the copy is linked
// to one, which links its Unlinked Read-throughs to the File's Book. A copy
// that's only unrecognized stays held out of sight, as it may belong to
// another server's library (ADR 0017).

// keepDismissed turns what device holds for document, when it's a copy the
// user dismissed, into its Unlinked Read-throughs, in the order a link
// applies it (applyHeld): history's page rows, then its statuses and
// Ratings, then the rest of the rows, then the rest of the statuses and
// Ratings. Each event is deleted once kept, so a failure partway is
// finished by the next sync. A Rating that arrives before there's a
// Read-through to hold it stays held. Its statuses are judged against what
// the copy's Read-throughs said before: before the sync that brought them
// (copiesBefore), when before has the copy, or else before its rows here
// are grouped.
func (h *handler) keepDismissed(ctx context.Context, user *models.User, device *devices.Device, document string, before map[string]*reading.CopyState) error {
	defer lockCopy(user.ID, document)()
	book, err := h.unrecognizedBook(ctx, device.ID, document)
	if err != nil || book == nil || book.UserID != user.ID ||
		book.DismissedAt == nil || book.ReadingDeletedAt != nil || book.LinkedAt != nil {
		return err
	}
	c := dismissedCopy(book)
	prior, known := before[document]
	if !known {
		if prior, err = h.reading.CopyStatus(ctx, user.ID, document); err != nil {
			return err
		}
	}
	for _, history := range []bool{true, false} {
		if err := h.reading.GroupCopyRows(ctx, c, device.ID, history); err != nil {
			return err
		}
		var events []*models.KOReaderHeldEvent
		err := h.db.NewSelect().
			Model(&events).
			Where("khe.device_id = ? AND khe.document = ? AND khe.history = ?", device.ID, document, history).
			Where("khe.type IN (?, ?)", PluginEventStatus, PluginEventRating).
			OrderExpr("khe.id").
			Scan(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		for _, event := range events {
			kept, err := h.keepHeldEvent(ctx, c, event, prior)
			if err != nil {
				return err
			}
			if !kept {
				continue
			}
			if _, err := h.db.NewDelete().Model(event).WherePK().Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
		}
	}
	return h.reading.DescribeCopy(ctx, c)
}

// keepHeldEvent applies a held status or Rating to c's Unlinked
// Read-throughs, as applyChangeTo and applyHistoryTo apply one to a Book,
// judging a status change against prior, as applyChangeTo judges one
// against the Book's status before the sync. It returns false
// for a Rating, or a clear of one, with no Read-through to hold it yet,
// which stays held, so it reaches the Book if the copy is linked first.
func (h *handler) keepHeldEvent(ctx context.Context, c reading.DismissedCopy, held *models.KOReaderHeldEvent, prior *reading.CopyState) (bool, error) {
	if held.ChangedDay == nil {
		return true, nil
	}
	current, err := h.reading.CopyStatus(ctx, c.UserID, c.Document)
	if err != nil {
		return false, err
	}
	var status *string
	var rating *int
	if current != nil {
		status, rating = &current.Status, current.RatingUnits
	}
	if held.Type == PluginEventRating {
		if current == nil {
			return false, nil
		}
		if held.History {
			units := quarterStars(held.Rating)
			if units == nil {
				return true, nil
			}
			return h.reading.RateCopy(ctx, c, units, true)
		}
		if held.Rating == wholeStars(rating) {
			return true, nil
		}
		return h.reading.RateCopy(ctx, c, quarterStars(held.Rating), false)
	}
	if held.Status == nil {
		return true, nil
	}
	if held.History {
		return true, h.reading.RecordCopyHistoryStatus(ctx, c, readingStatus(*held.Status), *held.ChangedDay)
	}
	if *held.Status == koreaderStatus(status) {
		return true, nil
	}
	// As applyChangeTo: the device's change loses to one Shisho made the
	// same day or later to a status the device didn't know.
	previous := KOReaderStatusReading
	if held.PreviousStatus != nil && *held.PreviousStatus != "" {
		previous = *held.PreviousStatus
	}
	if prior != nil && prior.ChangedAt != nil {
		loc, err := h.reading.Location(ctx, c.UserID)
		if err != nil {
			return false, err
		}
		if prev := koreaderStatus(&prior.Status); prev != previous && prior.ChangedAt.In(loc).Format(time.DateOnly) >= *held.ChangedDay {
			return true, nil
		}
	}
	return true, h.reading.SetCopyStatus(ctx, c, readingStatus(*held.Status), *held.ChangedDay)
}

// copiesBefore is what the user's dismissed copies' Read-throughs say of
// each copy a status or Rating in events is about, before the sync applies
// any of them, as statesBefore is for Books: a nil entry for a copy with
// none.
func (h *handler) copiesBefore(ctx context.Context, user *models.User, events []EventPayload) (map[string]*reading.CopyState, error) {
	before := map[string]*reading.CopyState{}
	for _, event := range events {
		if event.Type != PluginEventStatus && event.Type != PluginEventRating {
			continue
		}
		if _, seen := before[event.Document]; seen {
			continue
		}
		state, err := h.reading.CopyStatus(ctx, user.ID, event.Document)
		if err != nil {
			return nil, err
		}
		before[event.Document] = state
	}
	return before, nil
}

// copyLocks holds a lock for each of a user's copies, by "user:document",
// across both of the package's handlers.
var copyLocks sync.Map // map[string]*sync.Mutex

// lockCopy locks the user's copy document, returning the unlock, so keeping
// a dismissed copy's data and linking, restoring, or deleting the copy's
// history run one at a time: a link takes what's held to the Book, and an
// upload keeping it meanwhile would make Unlinked Read-throughs of it too.
func lockCopy(userID int, document string) func() {
	mu, _ := copyLocks.LoadOrStore(fmt.Sprintf("%d:%s", userID, document), &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	return mu.(*sync.Mutex).Unlock
}

// pendingDismissed are the documents of the user's copies dismissed on
// device that still hold page rows or a status or Rating to keep.
func (h *handler) pendingDismissed(ctx context.Context, user *models.User, device *devices.Device) ([]string, error) {
	var documents []string
	err := h.db.NewSelect().
		Model((*models.KOReaderUnrecognizedBook)(nil)).
		Column("kub.document").
		Where("kub.device_id = ? AND kub.user_id = ?", device.ID, user.ID).
		Where("kub.dismissed_at IS NOT NULL AND kub.reading_deleted_at IS NULL AND kub.linked_at IS NULL").
		Where(`EXISTS (SELECT 1 FROM koreader_page_rows AS kpr WHERE kpr.device_id = kub.device_id AND kpr.document = kub.document
				AND kpr.file_id IS NULL AND NOT kpr.grouped)
			OR EXISTS (SELECT 1 FROM koreader_held_events AS khe WHERE khe.device_id = kub.device_id AND khe.document = kub.document
				AND khe.type IN (?, ?))`, PluginEventStatus, PluginEventRating).
		OrderExpr("kub.document").
		Scan(ctx, &documents)
	return documents, errors.WithStack(err)
}

// dismissedCopy is book as its Unlinked Read-throughs carry it. One
// KOReader knows no title for goes by the start of its hash, as the
// Device's page names it (copyName in KOReaderUnrecognizedBooks.tsx), until
// KOReader describes it.
func dismissedCopy(book *models.KOReaderUnrecognizedBook) reading.DismissedCopy {
	title := book.Title
	if title == nil {
		untitled := "Untitled (" + book.Document[:min(8, len(book.Document))] + ")"
		title = &untitled
	}
	return reading.DismissedCopy{
		UserID:      book.UserID,
		Document:    book.Document,
		Title:       title,
		Authors:     book.Authors,
		Identifiers: readThroughIdentifiers(book.Identifiers),
	}
}

// readThroughIdentifiers are the identifiers KOReader holds for a copy, as
// an Unlinked Read-through keeps them: each one whose type Shisho can tell,
// in its stored form, once. KOReader keeps a scheme before some, as in
// "isbn:9780316769488".
func readThroughIdentifiers(values []string) []models.ReadThroughIdentifier {
	out := []models.ReadThroughIdentifier{}
	seen := map[string]bool{}
	for _, value := range values {
		kind := identifiers.DetectType(value, "")
		raw := value
		if scheme, rest, ok := strings.Cut(value, ":"); ok && kind == identifiers.TypeUnknown {
			kind, raw = identifiers.DetectType(rest, scheme), rest
		}
		if kind == identifiers.TypeUnknown {
			continue
		}
		normalized := identifiers.NormalizeValue(string(kind), raw)
		key := identifiers.Key(string(kind), normalized)
		if normalized == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, models.ReadThroughIdentifier{Type: string(kind), Value: normalized})
	}
	return out
}
