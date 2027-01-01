package uploads

import (
	"context"
	"slices"
	"strings"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// The user's corrections to the audiobooks an Upload proposes, and their
// answers to what Shisho asks about them. An audiobook the user split,
// combined, or ordered is pinned: files arriving later never join it, and
// its Tracks keep the order the user gave.

// reviewAudiobook is an audiobook of a Book in the review.
func reviewAudiobook(r *review, id int) (*models.UploadAudiobook, *models.UploadBook, error) {
	a := r.audiobook(id)
	if a == nil {
		return nil, nil, ErrAudiobookNotFound
	}
	b := r.audiobookBook(a)
	if b == nil {
		return nil, nil, ErrAudiobookNotFound
	}
	if b.Status != models.UploadBookStatusReview {
		return nil, nil, ErrNotInReview
	}
	return a, b, nil
}

// inPlayOrder are an audiobook's files as they play, with the copies left
// out after them.
func (r *review) inPlayOrder(a *models.UploadAudiobook) []*models.UploadFile {
	files := r.tracks(a)
	for _, f := range r.audiobookFiles(a.ID) {
		if leftOut(f) {
			files = append(files, f)
		}
	}
	return files
}

// pin saves an audiobook as the user set it: its files in the order given,
// and nothing it was asked or answered, which was about its Tracks before.
func (s *Service) pin(ctx context.Context, db bun.IDB, a *models.UploadAudiobook, files []*models.UploadFile, confirmed bool) error {
	a.Pinned, a.OrderConfirmed, a.UpdatedAt = true, confirmed, s.now()
	a.Answer, a.JoinFileID, a.TrackOrder = nil, nil, models.StringList{}
	if _, err := db.NewUpdate().Model(a).Column("pinned", "order_confirmed", "answer", "join_file_id", "track_order", "updated_at").WherePK().Exec(ctx); err != nil {
		return errors.WithStack(err)
	}
	for i, f := range files {
		position := i
		f.UploadAudiobookID, f.TrackPosition, f.UpdatedAt = &a.ID, &position, s.now()
		if _, err := db.NewUpdate().Model(f).Column("upload_audiobook_id", "track_position", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	return nil
}

// SplitAudiobook makes each Track of an audiobook a File of its own.
func (s *Service) SplitAudiobook(ctx context.Context, user *models.User, audiobookID int, payload ChangePayload) (UploadResponse, error) {
	return s.change(ctx, user, payload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		r, err := s.loadReview(ctx, tx, upload)
		if err != nil {
			return err
		}
		a, b, err := reviewAudiobook(r, audiobookID)
		if err != nil {
			return err
		}
		if r.audiobookArriving(a) {
			return ErrStillArriving
		}
		files := r.inPlayOrder(a)
		// Chosen to set the Book's details, it's chosen by the Track that
		// plays first, which goes on setting them as a File of its own.
		if chosen := r.chosenDetails(b); chosen != nil && *chosen != *b.DetailsFileID && files[0].ID == *chosen {
			b.DetailsFileID, b.UpdatedAt = chosen, s.now()
			if _, err := tx.NewUpdate().Model(b).Column("details_file_id", "updated_at").WherePK().Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
		}
		// The Files it makes keep the order its Tracks played in, which
		// Positions give once each is a File: its files swap Positions
		// among themselves, and the Upload's others keep theirs.
		positions := make([]int, len(files))
		for i, f := range files {
			positions[i] = f.Position
		}
		slices.Sort(positions)
		// Positions are unique in an Upload, so those that move wait on
		// ones no file has first.
		var moving []int
		for i, f := range files {
			if f.Position != positions[i] {
				moving = append(moving, i)
			}
		}
		for _, final := range []bool{false, true} {
			for _, i := range moving {
				f := files[i]
				f.Position, f.UpdatedAt = -(i + 1), s.now()
				if final {
					f.Position = positions[i]
				}
				if _, err := tx.NewUpdate().Model(f).Column("position", "updated_at").WherePK().Exec(ctx); err != nil {
					return errors.WithStack(err)
				}
			}
		}
		for i, f := range files {
			into := a
			if i > 0 {
				now := s.now()
				into = &models.UploadAudiobook{CreatedAt: now, UpdatedAt: now, UploadID: upload.ID, TrackOrder: models.StringList{}}
				if _, err := tx.NewInsert().Model(into).Exec(ctx); err != nil {
					return errors.WithStack(err)
				}
			}
			if err := s.pin(ctx, tx, into, []*models.UploadFile{f}, false); err != nil {
				return err
			}
		}
		return nil
	})
}

// CombineAudiobooks makes other audiobooks of the same Book and File Type
// Tracks of one, after its own.
func (s *Service) CombineAudiobooks(ctx context.Context, user *models.User, audiobookID int, payload CombineAudiobooksPayload) (UploadResponse, error) {
	return s.change(ctx, user, payload.ChangePayload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		r, err := s.loadReview(ctx, tx, upload)
		if err != nil {
			return err
		}
		a, b, err := reviewAudiobook(r, audiobookID)
		if err != nil {
			return err
		}
		if r.audiobookArriving(a) {
			return ErrStillArriving
		}
		files := r.inPlayOrder(a)
		fileType := mainType(files[0])
		var others []*models.UploadAudiobook
		for _, id := range payload.AudiobookIDs {
			other, ob, err := reviewAudiobook(r, id)
			if err != nil {
				return err
			}
			if other.ID == a.ID || slices.Contains(others, other) {
				continue
			}
			if r.audiobookArriving(other) {
				return ErrStillArriving
			}
			theirs := r.inPlayOrder(other)
			if ob.ID != b.ID || mainType(theirs[0]) != fileType {
				return ErrCantCombine
			}
			others = append(others, other)
			files = append(files, theirs...)
		}
		if len(others) == 0 {
			return nil
		}
		// In the order a Scan gives one File of them all, the copies left
		// out after.
		var kept, out []*models.UploadFile
		for _, f := range files {
			if leftOut(f) {
				out = append(out, f)
			} else {
				kept = append(kept, f)
			}
		}
		files = append(orderedTracks(&models.UploadAudiobook{}, kept), out...)
		if err := s.pin(ctx, tx, a, files, false); err != nil {
			return err
		}
		for _, other := range others {
			if _, err := tx.NewDelete().Model(other).WherePK().Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	})
}

// OrderAudiobook puts an audiobook's Tracks in the order the user gives,
// which also confirms an order Shisho asked them to check.
func (s *Service) OrderAudiobook(ctx context.Context, user *models.User, audiobookID int, payload TrackOrderPayload) (UploadResponse, error) {
	return s.change(ctx, user, payload.ChangePayload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		r, err := s.loadReview(ctx, tx, upload)
		if err != nil {
			return err
		}
		a, _, err := reviewAudiobook(r, audiobookID)
		if err != nil {
			return err
		}
		if r.audiobookArriving(a) {
			return ErrStillArriving
		}
		tracks := r.tracks(a)
		if len(payload.FileIDs) != len(tracks) {
			return ErrStale
		}
		byID := map[int]*models.UploadFile{}
		for _, f := range tracks {
			byID[f.ID] = f
		}
		var files []*models.UploadFile
		for _, id := range payload.FileIDs {
			f, ok := byID[id]
			if !ok {
				return ErrStale
			}
			delete(byID, id)
			files = append(files, f)
		}
		for _, f := range r.audiobookFiles(a.ID) {
			if leftOut(f) {
				files = append(files, f)
			}
		}
		// What it was asked about joining a library's File stays: that
		// File's Tracks aren't ordered here.
		// File's Tracks aren't ordered here, but the Upload's take the
		// places among them in the new order.
		answer, joinFileID, trackOrder := a.Answer, a.JoinFileID, slices.Clone(a.TrackOrder)
		next := 0
		for i, key := range trackOrder {
			if strings.HasPrefix(key, fileKeyPrefix) && next < len(payload.FileIDs) {
				trackOrder[i] = fileKey(payload.FileIDs[next])
				next++
			}
		}
		if err := s.pin(ctx, tx, a, files, true); err != nil {
			return err
		}
		a.Answer, a.JoinFileID, a.TrackOrder = answer, joinFileID, trackOrder
		_, err = tx.NewUpdate().Model(a).Column("answer", "join_file_id", "track_order").WherePK().Exec(ctx)
		return errors.WithStack(err)
	})
}

// AnswerAudiobook answers whether an audiobook's Tracks join the audiobook
// File of the same File Type and narrators that its Book's library Book
// has ("tracks", placed among that File's in the order given), go beside
// it as another recording ("separate"), or make a new Book ("new"). Either
// of the first two says the Book is that library Book.
func (s *Service) AnswerAudiobook(ctx context.Context, user *models.User, audiobookID int, payload AudiobookAnswerPayload) (UploadResponse, error) {
	var bookID int
	resp, err := s.change(ctx, user, payload.ChangePayload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		r, err := s.loadReview(ctx, tx, upload)
		if err != nil {
			return err
		}
		a, b, err := reviewAudiobook(r, audiobookID)
		if err != nil {
			return err
		}
		bookID = b.ID
		lf := r.joinFile(a)
		if lf == nil {
			return ErrNoQuestion
		}
		if lf.ID != payload.JoinFileID {
			return ErrStale
		}
		b.Error, b.UpdatedAt = nil, s.now()
		if payload.Answer == UploadAudiobookAnswerNew {
			answer := models.UploadBookAnswerNew
			b.Answer, b.TargetBookID = &answer, nil
			a.Answer, a.JoinFileID, a.TrackOrder = nil, nil, models.StringList{}
		} else {
			if r.target(b) == nil {
				found, err := libraryBooks(ctx, tx, []int{lf.BookID})
				if err != nil {
					return err
				}
				match, ok := found[lf.BookID]
				if !ok || !user.HasLibraryAccess(match.LibraryID) {
					return ErrLibraryBookNotFound
				}
				answer := models.UploadBookAnswerExisting
				b.Answer, b.TargetBookID = &answer, &match.ID
			}
			answer := payload.Answer
			a.Answer, a.JoinFileID, a.TrackOrder = &answer, &lf.ID, models.StringList{}
			if answer == models.UploadAudiobookAnswerTracks {
				if r.joiningTracks(lf.ID, a.ID) {
					return ErrTracksTaken
				}
				order := r.joinOrder(a, lf)
				if len(payload.Order) > 0 {
					order = make([]string, len(payload.Order))
					for i, slot := range payload.Order {
						key, ok := slotKey(slot)
						if !ok {
							return ErrStale
						}
						order[i] = key
					}
				}
				if !r.validJoinOrder(a, lf, order) {
					return ErrStale
				}
				a.TrackOrder = order
			}
		}
		if _, err := tx.NewUpdate().Model(b).Column("answer", "target_book_id", "error", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		a.UpdatedAt = s.now()
		_, err = tx.NewUpdate().Model(a).Column("answer", "join_file_id", "track_order", "updated_at").WherePK().Exec(ctx)
		return errors.WithStack(err)
	})
	return s.afterChange(ctx, user, resp, err, []int{bookID})
}

// RemoveAudiobook takes every file of an audiobook out of the Upload, as
// RemoveFile takes out one.
func (s *Service) RemoveAudiobook(ctx context.Context, user *models.User, audiobookID int, payload ChangePayload) (UploadResponse, error) {
	return s.change(ctx, user, payload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		r, err := s.loadReview(ctx, tx, upload)
		if err != nil {
			return err
		}
		a, b, err := reviewAudiobook(r, audiobookID)
		if err != nil {
			return err
		}
		var ids []int
		for _, f := range r.audiobookFiles(a.ID) {
			if f.Status == models.UploadFileStatusReady || f.Status == models.UploadFileStatusConverting {
				ids = append(ids, f.ID)
			}
		}
		if len(ids) > 0 {
			_, err = tx.NewUpdate().Model((*models.UploadFile)(nil)).
				Set("status = ?", models.UploadFileStatusRemoved).
				Set("updated_at = ?", s.now()).
				Where("id IN (?)", bun.List(ids)).
				Exec(ctx)
			if err != nil {
				return errors.WithStack(err)
			}
		}
		if err := s.removeIfEmpty(ctx, tx, b.ID); err != nil {
			return err
		}
		return s.regroup(ctx, tx, upload, user)
	})
}

// removeIfEmpty takes a Book out of the Upload when none of its files are
// left in it.
func (s *Service) removeIfEmpty(ctx context.Context, db bun.IDB, bookID int) error {
	left, err := db.NewSelect().Model((*models.UploadFile)(nil)).
		Where("upload_book_id = ?", bookID).
		Where("status IN (?)", bun.List([]string{models.UploadFileStatusReady, models.UploadFileStatusConverting})).
		Count(ctx)
	if err != nil || left > 0 {
		return errors.WithStack(err)
	}
	_, err = db.NewUpdate().Model((*models.UploadBook)(nil)).
		Set("status = ?", models.UploadBookStatusRemoved).
		Set("updated_at = ?", s.now()).
		Where("id = ?", bookID).
		Exec(ctx)
	return errors.WithStack(err)
}
