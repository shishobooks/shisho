package koreaderplugin

import (
	"context"
	"strings"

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
// finished by the next sync or dismissal. A Rating that arrives before
// there's a Read-through to hold it stays held.
func (h *handler) keepDismissed(ctx context.Context, user *models.User, device *devices.Device, document string) error {
	book, err := h.unrecognizedBook(ctx, device.ID, document)
	if err != nil || book == nil || book.UserID != user.ID ||
		book.DismissedAt == nil || book.ReadingDeletedAt != nil || book.LinkedAt != nil {
		return err
	}
	c := dismissedCopy(book)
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
			kept, err := h.keepHeldEvent(ctx, c, event)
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
// Read-throughs, as applyChangeTo and applyHistoryTo apply one to a Book.
// It returns false for a Rating with no Read-through to hold it yet.
func (h *handler) keepHeldEvent(ctx context.Context, c reading.DismissedCopy, held *models.KOReaderHeldEvent) (bool, error) {
	if held.ChangedDay == nil {
		return true, nil
	}
	status, rating, err := h.reading.CopyStatus(ctx, c.UserID, c.Document)
	if err != nil {
		return false, err
	}
	if held.Type == PluginEventRating {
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
	return true, h.reading.SetCopyStatus(ctx, c, readingStatus(*held.Status), *held.ChangedDay)
}

// dismissedCopy is book as its Unlinked Read-throughs carry it. One
// KOReader knows no title for goes by the start of its hash, as the
// Device's page names it, until KOReader describes it.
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
