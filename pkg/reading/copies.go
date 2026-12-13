package reading

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/bookmatch"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// A KOReader copy no server recognizes holds its reading out of sight until
// the user links it to a File (ADR 0017). Once the user dismisses it, its
// Reading Sessions, statuses, and Rating become Unlinked Read-throughs
// instead, tied to the copy by its document hash, so Books read on a Kobo
// before they were in Shisho count right away (ADR 0034). What arrives for
// the copy later lands on them, by the rules a Book's reading follows, and
// linking the copy to a File links them to its Book by the pairing rule.
// Linking one of them by hand unties it, since only a File syncs.

// DismissedCopy is a KOReader copy the user dismissed: the user's, its
// document hash, and what KOReader knows of it, which its Unlinked
// Read-throughs carry.
type DismissedCopy struct {
	UserID      int
	Document    string
	Title       *string
	Authors     []string
	Identifiers []models.ReadThroughIdentifier
}

// CopyTitle is what a KOReader copy goes by: title, what KOReader knows it
// as, or, when it knows none, the start of document, its hash, as the
// Device's page names it (copyName in KOReaderUnrecognizedBooks.tsx).
func CopyTitle(document string, title *string) string {
	if title != nil && strings.TrimSpace(*title) != "" {
		return strings.TrimSpace(*title)
	}
	return "Untitled (" + document[:min(8, len(document))] + ")"
}

// copyReadThroughs narrows q, over read_throughs as rt, to c's Read-throughs.
func copyReadThroughs(q *bun.SelectQuery, userID int, document string) *bun.SelectQuery {
	return q.Where("rt.user_id = ? AND rt.koreader_document = ?", userID, document)
}

// copySessions narrows q, over reading_sessions as rs, to the user's
// Reading Sessions of document, which have no File.
func copySessions(q *bun.SelectQuery, userID int, document string) *bun.SelectQuery {
	return q.Where("rs.user_id = ? AND rs.koreader_document = ?", userID, document)
}

// GroupCopyRows groups the page rows deviceID sent for c, held ungrouped,
// into measured Reading Sessions with no File, as RecordPageRows groups a
// File's: either the ones from history, or the rest, so the caller can
// apply history's statuses between the two. A session is placed on c's
// Read-through underway when it started, and one that's real progress, in
// a copy with no Read-throughs, starts one, except in history.
func (svc *Service) GroupCopyRows(ctx context.Context, c DismissedCopy, deviceID string, history bool) error {
	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		var rows []*models.KOReaderPageRow
		err := tx.NewSelect().
			Model(&rows).
			Where("kpr.user_id = ? AND kpr.device_id = ? AND kpr.document = ?", c.UserID, deviceID, c.Document).
			Where("kpr.file_id IS NULL AND NOT kpr.grouped AND kpr.history = ?", history).
			Scan(ctx)
		if err != nil || len(rows) == 0 {
			return errors.WithStack(err)
		}
		return groupRows(ctx, tx, c.UserID, deviceID, rowScope{copy: &c}, rows, history, svc.now())
	})
}

// newCopySession records the session cluster begins in c, placed by
// start, and, when startsRead, starts an Unlinked Read-through for it when
// it's real progress in a copy never read.
func newCopySession(ctx context.Context, tx bun.Tx, c DismissedCopy, deviceID string, cluster []*models.KOReaderPageRow, start time.Time, startsRead bool, now time.Time) (*models.ReadingSession, error) {
	rt, err := copyReadThroughAt(ctx, tx, c, start)
	if err != nil {
		return nil, err
	}
	if rt == nil && startsRead && pastFirstPage(cluster) {
		read, err := copyReadThroughs(tx.NewSelect().Model((*models.ReadThrough)(nil)), c.UserID, c.Document).Exists(ctx)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		if !read {
			day, err := userDay(ctx, tx, c.UserID, start)
			if err != nil {
				return nil, err
			}
			rt, err = insertCopyReadThrough(ctx, tx, c, &models.ReadThrough{
				BeginDay: &day, Outcome: models.ReadThroughOutcomeUnderway, BeganAt: &now, StateChangedAt: &now,
			}, now)
			if err != nil {
				return nil, err
			}
		}
	}
	session := &models.ReadingSession{
		CreatedAt:        now,
		UserID:           c.UserID,
		ReadThroughID:    readThroughID(rt),
		Source:           models.ReadingSourceKOReader,
		StartedAt:        start,
		EndedAt:          start,
		Measured:         true,
		Kind:             models.ReadingKindReading,
		SourceDeviceID:   &deviceID,
		KOReaderDocument: &c.Document,
	}
	if _, err := tx.NewInsert().Model(session).Exec(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	return session, nil
}

// copyReadThroughAt is c's Read-through underway at instant, by
// readThroughAt's rule, or nil for none.
func copyReadThroughAt(ctx context.Context, db bun.IDB, c DismissedCopy, instant time.Time) (*models.ReadThrough, error) {
	day, err := userDay(ctx, db, c.UserID, instant)
	if err != nil {
		return nil, err
	}
	rt := &models.ReadThrough{}
	err = copyReadThroughs(db.NewSelect().Model(rt), c.UserID, c.Document).
		Where("NOT rt.history_only").
		Where("rt.begin_day IS NULL OR rt.begin_day <= ?", day).
		Where("rt.outcome = ? OR rt.end_day >= ?", models.ReadThroughOutcomeUnderway, day).
		OrderExpr("rt.id DESC").
		Limit(1).
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return rt, errors.WithStack(err)
}

// copyUnderway is c's Read-through underway, or nil for none.
func copyUnderway(ctx context.Context, db bun.IDB, c DismissedCopy) (*models.ReadThrough, error) {
	rt := &models.ReadThrough{}
	err := copyReadThroughs(db.NewSelect().Model(rt), c.UserID, c.Document).
		Where("rt.outcome = ?", models.ReadThroughOutcomeUnderway).
		OrderExpr("rt.id DESC").
		Limit(1).
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return rt, errors.WithStack(err)
}

// insertCopyReadThrough records rt, its days and outcome set, as one of c's
// Unlinked Read-throughs, carrying what KOReader knows of the copy and the
// Rating its others hold.
func insertCopyReadThrough(ctx context.Context, tx bun.Tx, c DismissedCopy, rt *models.ReadThrough, now time.Time) (*models.ReadThrough, error) {
	var rating *int
	err := copyReadThroughs(tx.NewSelect().Model((*models.ReadThrough)(nil)), c.UserID, c.Document).
		Column("rt.rating").
		Where("rt.rating IS NOT NULL").
		OrderExpr("rt.id DESC").
		Limit(1).
		Scan(ctx, &rating)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, errors.WithStack(err)
	}
	rt.CreatedAt = now
	rt.UpdatedAt = now
	rt.UserID = c.UserID
	rt.KOReaderDocument = &c.Document
	rt.BookTitle = c.Title
	rt.BookAuthors = copyAuthors(c)
	rt.BookIdentifiers = copyIdentifiers(c)
	rt.Rating = rating
	if _, err := tx.NewInsert().Model(rt).Exec(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	return rt, nil
}

func copyAuthors(c DismissedCopy) []string {
	if c.Authors == nil {
		return []string{}
	}
	return c.Authors
}

func copyIdentifiers(c DismissedCopy) []models.ReadThroughIdentifier {
	if c.Identifiers == nil {
		return []models.ReadThroughIdentifier{}
	}
	return c.Identifiers
}

// placeCopySessions places each of c's Reading Sessions on no Read-through
// by its time, on its Read-through underway then.
func placeCopySessions(ctx context.Context, tx bun.Tx, c DismissedCopy) error {
	var sessions []*models.ReadingSession
	err := copySessions(tx.NewSelect().Model(&sessions), c.UserID, c.Document).
		Where("rs.read_through_id IS NULL").
		Scan(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	for _, session := range sessions {
		rt, err := copyReadThroughAt(ctx, tx, c, session.StartedAt)
		if err != nil {
			return err
		}
		if rt == nil {
			continue
		}
		session.ReadThroughID = &rt.ID
		if _, err := tx.NewUpdate().Model(session).Column("read_through_id").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	return nil
}

// CopyState is what a dismissed copy's Unlinked Read-throughs say of it,
// as a StatusSummary says of a Book: the Reading Status they give it, the
// Rating they hold, in quarter stars, and when the status last changed.
type CopyState struct {
	Status      string
	RatingUnits *int
	ChangedAt   *time.Time
}

// CopyStatus is the state the user's Read-throughs of document give the
// copy, as a Book's give a Book its status (StatusExpr), or nil when it has
// none.
func (svc *Service) CopyStatus(ctx context.Context, userID int, document string) (*CopyState, error) {
	var rts []*models.ReadThrough
	err := copyReadThroughs(svc.db.NewSelect().Model(&rts), userID, document).
		OrderExpr("rt.outcome = ? DESC", models.ReadThroughOutcomeUnderway).
		OrderExpr("rt.end_day IS NULL, rt.end_day DESC, rt.id DESC").
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if len(rts) == 0 {
		return nil, nil
	}
	var rating *int
	for _, rt := range rts {
		if rt.Rating != nil {
			rating = rt.Rating
			break
		}
	}
	var status string
	switch latest := rts[0]; {
	case latest.Outcome == models.ReadThroughOutcomeUnderway && latest.Paused:
		status = models.ReadingStatusPaused
	case latest.Outcome == models.ReadThroughOutcomeUnderway:
		status = models.ReadingStatusCurrentlyReading
	case latest.Outcome == models.ReadThroughOutcomeAbandoned:
		status = models.ReadingStatusDidNotFinish
	default:
		status = models.ReadingStatusRead
	}
	return &CopyState{Status: status, RatingUnits: rating, ChangedAt: rts[0].StateChangedAt}, nil
}

// SetCopyStatus applies a status the device set on purpose to c's
// Read-throughs, dated day, as SetDeviceStatus does to a Book's: Read
// finishes the one underway or records a finished one, and Paused and
// Currently Reading pause or resume the one underway, starting one when
// there's none. Reading Sessions on no Read-through are then placed again.
// The caller decides whether the status is new.
func (svc *Service) SetCopyStatus(ctx context.Context, c DismissedCopy, status, day string) error {
	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		now := svc.now()
		underway, err := copyUnderway(ctx, tx, c)
		if err != nil {
			return err
		}
		switch status {
		case models.ReadingStatusRead:
			if underway == nil {
				_, err := insertCopyReadThrough(ctx, tx, c, &models.ReadThrough{
					EndDay: &day, Outcome: models.ReadThroughOutcomeFinished, StateChangedAt: &now,
				}, now)
				if err != nil {
					return err
				}
				break
			}
			endDay := day
			// Days are YYYY-MM-DD, so they compare as strings.
			if underway.BeginDay != nil && endDay < *underway.BeginDay {
				endDay = *underway.BeginDay
			}
			underway.Outcome = models.ReadThroughOutcomeFinished
			underway.Paused = false
			underway.EndDay = &endDay
			underway.UpdatedAt = now
			underway.StateChangedAt = &now
			_, err := tx.NewUpdate().Model(underway).Column("outcome", "paused", "end_day", "updated_at", "state_changed_at").WherePK().Exec(ctx)
			if err != nil {
				return errors.WithStack(err)
			}
		case models.ReadingStatusPaused, models.ReadingStatusCurrentlyReading:
			paused := status == models.ReadingStatusPaused
			if underway == nil {
				underway, err = insertCopyReadThrough(ctx, tx, c, &models.ReadThrough{
					BeginDay: &day, Outcome: models.ReadThroughOutcomeUnderway, BeganAt: &now, StateChangedAt: &now,
				}, now)
				if err != nil {
					return err
				}
			}
			if underway.Paused != paused {
				underway.Paused = paused
				underway.UpdatedAt = now
				underway.StateChangedAt = &now
				if _, err := tx.NewUpdate().Model(underway).Column("paused", "updated_at", "state_changed_at").WherePK().Exec(ctx); err != nil {
					return errors.WithStack(err)
				}
			}
		default:
			return errors.Errorf("unknown device status %q", status)
		}
		return placeCopySessions(ctx, tx, c)
	})
}

// RecordCopyHistoryStatus makes the Read-through a status from a device's
// history stands for when c has none, as RecordHistoryStatus does for a
// Book: beginning on the day of c's first Reading Session, or on day when
// that's earlier or there's none, and, for Read, ending on day.
func (svc *Service) RecordCopyHistoryStatus(ctx context.Context, c DismissedCopy, status, day string) error {
	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		now := svc.now()
		read, err := copyReadThroughs(tx.NewSelect().Model((*models.ReadThrough)(nil)), c.UserID, c.Document).Exists(ctx)
		if err != nil || read {
			return errors.WithStack(err)
		}
		begin := day
		session := &models.ReadingSession{}
		err = copySessions(tx.NewSelect().Model(session).Column("rs.started_at"), c.UserID, c.Document).
			OrderExpr("rs.started_at ASC").
			Limit(1).
			Scan(ctx)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return errors.WithStack(err)
		}
		if err == nil {
			first, err := userDay(ctx, tx, c.UserID, session.StartedAt)
			if err != nil {
				return err
			}
			// Days are YYYY-MM-DD, so they compare as strings.
			if first < begin {
				begin = first
			}
		}
		rt := &models.ReadThrough{BeginDay: &begin}
		switch status {
		case models.ReadingStatusRead:
			rt.EndDay = &day
			rt.Outcome = models.ReadThroughOutcomeFinished
		case models.ReadingStatusPaused, models.ReadingStatusCurrentlyReading:
			rt.Outcome = models.ReadThroughOutcomeUnderway
			rt.Paused = status == models.ReadingStatusPaused
			rt.BeganAt = &now
			rt.StateChangedAt = &now
		default:
			return errors.Errorf("unknown history status %q", status)
		}
		if _, err := insertCopyReadThrough(ctx, tx, c, rt, now); err != nil {
			return err
		}
		return placeCopySessions(ctx, tx, c)
	})
}

// PairCopy pairs c's Unlinked Read-throughs with the user's others of the
// same book that no copy holds, such as those a History Import brought in,
// by the pairing rule (ADR 0034), as an import pairs its rows with c's. A
// pass of c's that's the same as one of theirs combines into it: that one
// keeps its days, filling in any it lacks, its Rating, and what it's known
// as, takes the copy's Reading Sessions, and becomes the copy's, so what
// KOReader sends for the copy later lands on it.
func (svc *Service) PairCopy(ctx context.Context, c DismissedCopy) error {
	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		order := "COALESCE(rt.begin_day, rt.end_day) IS NULL, COALESCE(rt.begin_day, rt.end_day), rt.id"
		// One that already holds another pass (OutlivesCopy) was paired
		// before, and pairing it again would combine two of the user's own.
		var mine []*models.ReadThrough
		if err := copyReadThroughs(tx.NewSelect().Model(&mine), c.UserID, c.Document).Where("NOT rt.outlives_copy").OrderExpr(order).Scan(ctx); err != nil {
			return errors.WithStack(err)
		}
		if len(mine) == 0 {
			return nil
		}
		var others []*models.ReadThrough
		err := tx.NewSelect().
			Model(&others).
			Where("rt.user_id = ? AND rt.book_id IS NULL AND rt.koreader_document IS NULL", c.UserID).
			OrderExpr(order).
			Scan(ctx)
		if err != nil || len(others) == 0 {
			return errors.WithStack(err)
		}
		title := ""
		if c.Title != nil {
			title = *c.Title
		}
		groups := groupReadThroughs(others, []bookmatch.Key{bookmatch.Prepare(identityOf(title, c.Authors, c.Identifiers))})
		var members []*models.ReadThrough
		var existing []Pass
		var merged [][]models.ReadThroughPass
		for j, rt := range others {
			if groups[j] == groups[len(others)] {
				members = append(members, rt)
				existing = append(existing, PassOf(rt))
				merged = append(merged, rt.MergedPasses)
			}
		}
		if len(members) == 0 {
			return nil
		}
		incoming := make([]Pass, len(mine))
		for k, rt := range mine {
			incoming[k] = PassOf(rt)
		}
		pairings, _ := pairKnown(existing, merged, incoming)
		now := svc.now()
		for k, pairing := range pairings {
			if pairing.Existing < 0 {
				continue
			}
			kept, other := members[pairing.Existing], mine[k]
			// KOReader describes the copy on the Read-throughs it holds
			// (DescribeCopy), so kept keeps what it was of as well.
			if identity, ok := copyIdentity(kept); ok {
				kept.KnownAs, _ = withKnown(kept.KnownAs, identity)
			}
			if err := combineInto(ctx, tx, kept, other, CombinedDays(PassOf(kept), PassOf(other)), true, now); err != nil {
				return err
			}
			// kept was the user's before the copy's, so deleting the copy's
			// reading history leaves it.
			kept.KOReaderDocument = &c.Document
			kept.OutlivesCopy = true
			if kept.Rating == nil {
				kept.Rating = other.Rating
			}
			columns := []string{"koreader_document", "outlives_copy", "rating", "known_as"}
			if kept.Outcome == models.ReadThroughOutcomeUnderway {
				// The device says where the pass is now.
				kept.Paused, kept.StateChangedAt = other.Paused, other.StateChangedAt
				columns = append(columns, "paused", "state_changed_at")
			}
			if _, err := tx.NewUpdate().Model(kept).Column(columns...).WherePK().Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	})
}

// RateCopy sets the Rating, in quarter stars, that c's Unlinked
// Read-throughs hold, nil for none, or, with fill, sets it only when they
// hold none. It returns false when c has no Read-through to hold it.
func (svc *Service) RateCopy(ctx context.Context, c DismissedCopy, units *int, fill bool) (bool, error) {
	var held bool
	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		var rts []*models.ReadThrough
		err := copyReadThroughs(tx.NewSelect().Model(&rts), c.UserID, c.Document).Scan(ctx)
		if err != nil || len(rts) == 0 {
			return errors.WithStack(err)
		}
		held = true
		if fill {
			for _, rt := range rts {
				if rt.Rating != nil {
					return nil
				}
			}
		}
		_, err = tx.NewUpdate().
			Model((*models.ReadThrough)(nil)).
			Set("rating = ?", units).
			Set("updated_at = ?", svc.now()).
			Where("user_id = ? AND koreader_document = ?", c.UserID, c.Document).
			Exec(ctx)
		return errors.WithStack(err)
	})
	return held, err
}

// DescribeCopy puts what KOReader now knows of c on its Unlinked
// Read-throughs, as KOReader sends it after their reading, or again.
func (svc *Service) DescribeCopy(ctx context.Context, c DismissedCopy) error {
	authors, err := jsonList(c.Authors)
	if err != nil {
		return err
	}
	identifiers, err := jsonList(c.Identifiers)
	if err != nil {
		return err
	}
	_, err = svc.db.NewUpdate().
		Model((*models.ReadThrough)(nil)).
		Set("book_title = ?", c.Title).
		Set("book_authors = ?", authors).
		Set("book_identifiers = ?", identifiers).
		Where("user_id = ? AND koreader_document = ?", c.UserID, c.Document).
		Where("book_title IS NOT ? OR book_authors IS NOT ? OR book_identifiers IS NOT ?", c.Title, authors, identifiers).
		Exec(ctx)
	return errors.WithStack(err)
}

// LinkCopy links the user's Unlinked Read-throughs of document, a KOReader
// copy now linked to fileID, to the File's Book by the pairing rule (ADR
// 0034), earliest first, keeping the Book's days where they conflict, and
// makes the copy's Reading Sessions and page rows the File's, so its later
// rows extend them. A pass underway can't land on a Reference Book (ADR
// 0028), so there it keeps only its Reading Sessions, as marking the Book
// Reference would have. It's one transaction, so the copy's passes pair
// with the Book's as a whole even when a link that failed is tried again.
func (svc *Service) LinkCopy(ctx context.Context, userID int, document string, fileID int) error {
	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		file := &models.File{}
		err := tx.NewSelect().Model(file).Column("f.id", "f.book_id", "f.file_type").Where("f.id = ?", fileID).Scan(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrFileNotFound
		}
		if err != nil {
			return errors.WithStack(err)
		}
		// The rows move first, as the sessions are how they're found.
		_, err = tx.NewUpdate().
			Model((*models.KOReaderPageRow)(nil)).
			Set("file_id = ?", file.ID).
			Where("user_id = ? AND document = ? AND file_id IS NULL", userID, document).
			Where("reading_session_id IN (SELECT rs.id FROM reading_sessions AS rs WHERE rs.user_id = ? AND rs.koreader_document = ?)", userID, document).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		_, err = tx.NewUpdate().
			Model((*models.ReadingSession)(nil)).
			Set("file_id = ?", file.ID).
			Set("kind = ?", models.ReadingKindForFileType(file.FileType)).
			Set("koreader_document = NULL").
			Where("user_id = ? AND koreader_document = ?", userID, document).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		var rts []*models.ReadThrough
		err = copyReadThroughs(tx.NewSelect().Model(&rts), userID, document).
			OrderExpr("COALESCE(rt.begin_day, rt.end_day) IS NULL, COALESCE(rt.begin_day, rt.end_day), rt.id").
			Scan(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		// The copy's passes pair with the Book's one to one, as they would
		// all at once (PairPasses): a Book's pass one of them landed on, or
		// became, isn't another's to combine with.
		var landed []int
		for _, rt := range rts {
			now := svc.now()
			plan, err := planLink(ctx, tx, rt, file.BookID, LinkChoices{passed: landed})
			if err != nil {
				return err
			}
			choices := LinkChoices{KeepDays: KeepDaysBook, passed: landed}
			if plan.NeedsReferenceChoice {
				if !plan.CanKeepSessionsOnly {
					if err := giveRating(ctx, tx, rt, file.BookID, now); err != nil {
						return err
					}
					if err := dissolveReadThrough(ctx, tx, rt.ID); err != nil {
						return err
					}
					continue
				}
				choices.Reference = ReferenceChoiceSessionsOnly
			}
			linked, err := linkReadThrough(ctx, tx, userID, rt.ID, file.BookID, choices, now)
			if err != nil {
				return err
			}
			if !plan.NeedsReferenceChoice {
				landed = append(landed, linked.ID)
			}
		}
		reference, err := isReference(ctx, tx, userID, file.BookID)
		if err != nil || reference {
			return err
		}
		return placeBookSessions(ctx, tx, userID, file.BookID)
	})
}

// DeleteCopyReading deletes deviceID's Reading Sessions and page rows of
// the user's copy document, as deleting a dismissed copy's reading history
// does, and then the copy's Unlinked Read-throughs left with no sessions,
// except one that also holds a pass from somewhere else (OutlivesCopy),
// which is untied from the copy instead.
// When shared, another Device still keeps the copy's reading, so only the
// ones deviceID's sessions were on go, and a status that Device sent with
// no reading stays. The rows go too, so KOReader sending the history again
// after a restore brings it back.
func (svc *Service) DeleteCopyReading(ctx context.Context, userID int, deviceID, document string, shared bool) error {
	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		var held []int
		err := tx.NewSelect().
			Model((*models.ReadingSession)(nil)).
			Column("rs.read_through_id").
			Where("rs.user_id = ? AND rs.koreader_document = ? AND rs.source_device_id = ?", userID, document, deviceID).
			Where("rs.read_through_id IS NOT NULL").
			Scan(ctx, &held)
		if err != nil {
			return errors.WithStack(err)
		}
		_, err = tx.NewDelete().
			Model((*models.KOReaderPageRow)(nil)).
			Where("device_id = ? AND document = ? AND file_id IS NULL", deviceID, document).
			Where("reading_session_id IS NULL OR reading_session_id IN (SELECT id FROM reading_sessions WHERE user_id = ? AND koreader_document = ?)", userID, document).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		_, err = tx.NewDelete().
			Model((*models.ReadingSession)(nil)).
			Where("user_id = ? AND koreader_document = ? AND source_device_id = ?", userID, document, deviceID).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		if shared && len(held) == 0 {
			return nil
		}
		// One that also holds a pass from somewhere else, such as a History
		// Import, stays, no longer the copy's.
		untie := tx.NewUpdate().
			Model((*models.ReadThrough)(nil)).
			Set("koreader_document = NULL").
			Set("outlives_copy = false").
			Set("updated_at = ?", svc.now()).
			Where("user_id = ? AND koreader_document = ? AND outlives_copy", userID, document).
			Where("NOT EXISTS (SELECT 1 FROM reading_sessions AS rs WHERE rs.read_through_id = rt.id AND rs.koreader_document = ?)", document)
		if shared {
			untie = untie.Where("id IN (?)", bun.List(held))
		}
		if _, err := untie.Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		q := tx.NewDelete().
			Model((*models.ReadThrough)(nil)).
			Where("user_id = ? AND koreader_document = ?", userID, document).
			Where("NOT EXISTS (SELECT 1 FROM reading_sessions AS rs WHERE rs.read_through_id = rt.id)")
		if shared {
			q = q.Where("id IN (?)", bun.List(held))
		}
		_, err = q.Exec(ctx)
		return errors.WithStack(err)
	})
}
