package reading

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// Linking returns these for a link the user hasn't chosen enough for, and
// for one that changes nothing, which the handlers render as 422
// invalid_state.
var (
	ErrNeedsReferenceChoice = errors.New("choose what to do about reference")
	ErrNeedsKeepDays        = errors.New("choose whose days to keep")
	ErrNoSessionsToKeep     = errors.New("the read-through has no reading sessions")
	ErrAlreadyOnBook        = errors.New("the read-through is already on that book")
	ErrAlreadyUnlinked      = errors.New("the read-through is already unlinked")
	// ErrReferenceChoiceStale is a Reference choice for a link that no
	// longer needs one, such as a Book whose Reference was cleared after
	// the user was asked.
	ErrReferenceChoiceStale = errors.New("the book no longer needs a reference choice")
)

// LinkChoices are what the user chose for linking a Read-through: Today,
// their local date, which dates a pass a Reference choice ends, and the
// Reference choice and whose days to keep, each empty when not chosen.
type LinkChoices struct {
	Today     string
	Reference string
	KeepDays  string
	// passed are the Book's Read-throughs a link of several passes at once
	// already paired, for the rest to leave (LinkCopy).
	passed []int
	// byHand is a link the user chose: the Read-through the Book has for
	// it then knows the identity an Unlinked Read-through's copy had, so a
	// later import of it goes to the Book.
	byHand bool
	// importing is a link a History Import makes of a row's earlier
	// Unlinked Read-throughs, whose passes the row's own choices then
	// settle, so the link keeps no pass as merged.
	importing bool
}

// LinkPlan is what linking a Read-through to a Book would do.
type LinkPlan struct {
	// NeedsReferenceChoice is a pass underway linked to a Book marked
	// Reference, and CanKeepSessionsOnly whether it has Reading Sessions.
	NeedsReferenceChoice bool
	CanKeepSessionsOnly  bool
	// Pass is the linked Read-through as it would land on the Book, after
	// the Reference choice.
	Pass Pass
	// CombinesWith is the Book's Read-through it combines with, nil for a
	// pass of its own, and Match how. BookDays and ReadThroughDays are the
	// combined pass's days keeping each side's.
	CombinesWith    *models.ReadThrough
	Match           PassMatch
	BookDays        PassDays
	ReadThroughDays PassDays
}

// PlanLink works out what linking rt to bookID with choices would do,
// without doing it. The caller checks the user can reach the Book.
func (svc *Service) PlanLink(ctx context.Context, rt *models.ReadThrough, bookID int, choices LinkChoices) (*LinkPlan, error) {
	return planLink(ctx, svc.db, rt, bookID, choices)
}

func planLink(ctx context.Context, db bun.IDB, rt *models.ReadThrough, bookID int, choices LinkChoices) (*LinkPlan, error) {
	if rt.BookID != nil && *rt.BookID == bookID {
		return nil, ErrAlreadyOnBook
	}
	plan := &LinkPlan{Pass: PassOf(rt)}
	if rt.Outcome == models.ReadThroughOutcomeUnderway {
		reference, err := isReference(ctx, db, rt.UserID, bookID)
		if err != nil {
			return nil, err
		}
		if reference {
			plan.NeedsReferenceChoice = true
			sessions, err := db.NewSelect().Model((*models.ReadingSession)(nil)).Where("read_through_id = ?", rt.ID).Count(ctx)
			if err != nil {
				return nil, errors.WithStack(err)
			}
			plan.CanKeepSessionsOnly = sessions > 0
		}
	}
	if plan.NeedsReferenceChoice {
		switch choices.Reference {
		case "", ReferenceChoiceSessionsOnly:
			// Nothing lands on the Book to combine.
			return plan, nil
		case ReferenceChoiceFinish, ReferenceChoiceAbandon:
			endDay, err := manualEndDay(ctx, db, rt, choices.Today)
			if err != nil {
				return nil, err
			}
			plan.Pass.Outcome = models.ReadThroughOutcomeFinished
			if choices.Reference == ReferenceChoiceAbandon {
				plan.Pass.Outcome = models.ReadThroughOutcomeAbandoned
			}
			plan.Pass.EndDay = &endDay
		}
	}

	var existing []*models.ReadThrough
	err := db.NewSelect().
		Model(&existing).
		Where("rt.user_id = ? AND rt.book_id = ? AND rt.id != ?", rt.UserID, bookID, rt.ID).
		Apply(func(q *bun.SelectQuery) *bun.SelectQuery {
			if len(choices.passed) == 0 {
				return q
			}
			return q.Where("rt.id NOT IN (?)", bun.List(choices.passed))
		}).
		OrderExpr("rt.id").
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	passes := make([]Pass, len(existing))
	for i, e := range existing {
		passes[i] = PassOf(e)
	}
	pairing := PairPasses(passes, []Pass{plan.Pass})[0]
	if pairing.Existing < 0 {
		return plan, nil
	}
	kept := existing[pairing.Existing]
	plan.CombinesWith = kept
	plan.Match = pairing.Match
	plan.BookDays = CombinedDays(PassOf(kept), plan.Pass)
	plan.ReadThroughDays = CombinedDays(plan.Pass, PassOf(kept))
	return plan, nil
}

// LinkReadThrough links rt, one of its user's Read-throughs, to bookID,
// which may be another Book, by the pairing rule (ADR 0034), and returns
// the Read-through the Book has for it: the Book's own when the two
// combine, keeping both one's Reading Sessions, or rt itself. It refuses
// with ErrNeedsReferenceChoice or ErrNeedsKeepDays, linking nothing, when
// the link needs a choice the user didn't make.
//
// Linking changes nothing else about the Book, except that a pass underway
// takes it off To Read, as starting one does, and that rt's Rating goes to
// a Book with none. The Reading Positions stay where they are, and so does
// Reference, unless the user chose to remove it. The caller checks the user
// can reach the Book.
func (svc *Service) LinkReadThrough(ctx context.Context, rt *models.ReadThrough, bookID int, choices LinkChoices) (*models.ReadThrough, error) {
	var linked *models.ReadThrough
	choices.byHand = true
	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		var err error
		linked, err = linkReadThrough(ctx, tx, rt.UserID, rt.ID, bookID, choices, svc.now())
		return err
	})
	return linked, err
}

// linkReadThrough is LinkReadThrough inside the caller's transaction, for
// userID's Read-through rtID, loaded afresh so a change since the caller
// loaded it counts.
func linkReadThrough(ctx context.Context, tx bun.Tx, userID, rtID, bookID int, choices LinkChoices, now time.Time) (*models.ReadThrough, error) {
	rt, err := retrieveReadThrough(ctx, tx, userID, rtID)
	if err != nil {
		return nil, err
	}
	plan, err := planLink(ctx, tx, rt, bookID, choices)
	if err != nil {
		return nil, err
	}
	if choices.Reference != "" && !plan.NeedsReferenceChoice {
		return nil, ErrReferenceChoiceStale
	}
	if plan.NeedsReferenceChoice {
		switch choices.Reference {
		case "":
			return nil, ErrNeedsReferenceChoice
		case ReferenceChoiceSessionsOnly:
			if !plan.CanKeepSessionsOnly {
				return nil, ErrNoSessionsToKeep
			}
			if err := giveRating(ctx, tx, rt, bookID, now); err != nil {
				return nil, err
			}
			if err := untieSessions(ctx, tx, rt.ID); err != nil {
				return nil, err
			}
			return rt, dissolveReadThrough(ctx, tx, rt.ID)
		case ReferenceChoiceRemoveReference:
			if err := chooseStatus(ctx, tx, userID, bookID, false, now); err != nil {
				return nil, err
			}
		}
	}
	if plan.Match == PassesConflict && choices.KeepDays == "" {
		return nil, ErrNeedsKeepDays
	}
	if err := giveRating(ctx, tx, rt, bookID, now); err != nil {
		return nil, err
	}
	if err := untieSessions(ctx, tx, rt.ID); err != nil {
		return nil, err
	}
	// A finish the reader made on another Book's File can't be undone from
	// there once the pass is on this Book.
	_, err = tx.NewUpdate().
		Model((*models.ReadingPositionUpdate)(nil)).
		Set("auto_finished = FALSE").
		Where("auto_finished AND read_through_id = ?", rt.ID).
		Exec(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	identity, hasIdentity := copyIdentity(rt)
	remember := choices.byHand && rt.BookID == nil && hasIdentity
	linked := rt
	if kept := plan.CombinesWith; kept != nil {
		days := plan.BookDays
		if choices.KeepDays == KeepDaysReadThrough {
			days = plan.ReadThroughDays
		}
		if err := combineInto(ctx, tx, kept, rt, days, !choices.importing, now); err != nil {
			return nil, err
		}
		linked = kept
	} else if err := moveToBook(ctx, tx, rt, bookID, plan.Pass, now); err != nil {
		return nil, err
	}
	if remember {
		if err := rememberIdentities(ctx, tx, linked, identity); err != nil {
			return nil, err
		}
	}
	if linked.Outcome != models.ReadThroughOutcomeUnderway {
		return linked, nil
	}
	// A pass underway is a status choice, as starting one is.
	if err := leaveToRead(ctx, tx, userID, bookID, now); err != nil {
		return nil, err
	}
	return linked, chooseStatus(ctx, tx, userID, bookID, false, now)
}

// untieSessions unties rtID's Reading Sessions from the KOReader copy they
// were read in, as the Read-through goes to a Book: they're no longer the
// copy's to extend, since only linking the copy to a File syncs it.
func untieSessions(ctx context.Context, tx bun.Tx, rtID int) error {
	_, err := tx.NewUpdate().
		Model((*models.ReadingSession)(nil)).
		Set("koreader_document = NULL").
		Where("read_through_id = ? AND koreader_document IS NOT NULL", rtID).
		Exec(ctx)
	return errors.WithStack(err)
}

// moveToBook puts rt on bookID as pass, a Read-through of its own there.
func moveToBook(ctx context.Context, tx bun.Tx, rt *models.ReadThrough, bookID int, pass Pass, now time.Time) error {
	ended := pass.Outcome != rt.Outcome
	rt.BookID = &bookID
	rt.BookTitle, rt.BookAuthors, rt.BookIdentifiers, rt.Rating = nil, nil, nil, nil
	// On a Book, it's no longer a KOReader copy's to land reading on: only
	// linking the copy to a File syncs it.
	rt.KOReaderDocument = nil
	rt.Outcome = pass.Outcome
	rt.EndDay = pass.EndDay
	rt.UpdatedAt = now
	columns := []string{"book_id", "book_title", "book_authors", "book_identifiers", "rating", "koreader_document", "outcome", "end_day", "updated_at"}
	if ended {
		rt.Paused = false
		rt.StateChangedAt = &now
		columns = append(columns, "paused", "state_changed_at")
	}
	if rt.Outcome == models.ReadThroughOutcomeUnderway {
		// Deleting it puts the Book back where it was on To Read, as deleting
		// one started there does, and nowhere for a Book that wasn't queued:
		// a place on the Book it came from doesn't come with it.
		var place *int
		err := tx.NewSelect().
			Model((*models.UserBook)(nil)).
			Column("ub.to_read_position").
			Where("ub.user_id = ? AND ub.book_id = ?", rt.UserID, bookID).
			Scan(ctx, &place)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return errors.WithStack(err)
		}
		rt.LeftToReadPosition = place
		columns = append(columns, "left_to_read_position")
	}
	_, err := tx.NewUpdate().Model(rt).Column(columns...).WherePK().Exec(ctx)
	return errors.WithStack(err)
}

// combineInto combines other into kept, a Read-through of the Book with
// the same pass: kept takes days and other's Reading Sessions and position
// history, and what other remembered, along with other's own pass when
// days aren't the same as it, and other is deleted.
func combineInto(ctx context.Context, tx bun.Tx, kept, other *models.ReadThrough, days PassDays, remember bool, now time.Time) error {
	for _, model := range []any{(*models.ReadingSession)(nil), (*models.ReadingPositionUpdate)(nil)} {
		_, err := tx.NewUpdate().
			Model(model).
			Set("read_through_id = ?", kept.ID).
			Where("read_through_id = ?", other.ID).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
	}
	if _, err := tx.NewDelete().Model(other).WherePK().Exec(ctx); err != nil {
		return errors.WithStack(err)
	}
	before := PassOf(kept)
	kept.BeginDay = days.BeginDay
	kept.EndDay = days.EndDay
	kept.UpdatedAt = now
	kept.KnownAs, _ = withKnown(kept.KnownAs, other.KnownAs...)
	kept.MergedPasses = withMerged(kept.MergedPasses, other.MergedPasses)
	if remember {
		// Both passes are this one now, whichever days it kept.
		after := PassOf(kept)
		kept.MergedPasses, _ = mergePass(kept.MergedPasses, PassOf(other), after)
		kept.MergedPasses, _ = mergePass(kept.MergedPasses, before, after)
	}
	_, err := tx.NewUpdate().Model(kept).Column("begin_day", "end_day", "updated_at", "known_as", "merged_passes").WherePK().Exec(ctx)
	return errors.WithStack(err)
}

// giveRating gives rt's Rating, if it has one, to bookID when the user
// hasn't rated the Book.
func giveRating(ctx context.Context, tx bun.Tx, rt *models.ReadThrough, bookID int, now time.Time) error {
	if rt.Rating == nil {
		return nil
	}
	var rating *int
	err := tx.NewSelect().
		Model((*models.UserBook)(nil)).
		Column("ub.rating").
		Where("ub.user_id = ? AND ub.book_id = ?", rt.UserID, bookID).
		Scan(ctx, &rating)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return errors.WithStack(err)
	}
	if rating != nil {
		return nil
	}
	return setRating(ctx, tx, rt.UserID, bookID, rt.Rating, now)
}
