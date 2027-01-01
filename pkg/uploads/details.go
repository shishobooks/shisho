package uploads

import (
	"cmp"
	"context"
	"slices"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// ErrNotDetailsFile is a file chosen to set a Book's details that isn't
// one of its main files, or an audiobook's Track other than its first.
var ErrNotDetailsFile = errors.New("the file can't set the book's details")

// detailsOrder orders a Book's main files by which sets its details, each
// audiobook by its first Track: the one the user chose, then as the Book's
// cover is picked (covers.SelectFile), the kind the Library's cover
// setting puts first, then models.CoverRank, then the order they arrived
// in. The first sets a new Book's details, so its cover and its details
// come from the same File, and the review, the preview, and adding list
// the files in this order.
func detailsOrder(coverAspectRatio string, chosen *int) func(a, b *models.UploadFile) int {
	audioFirst := models.AudiobookCoversFirst(coverAspectRatio)
	rank := func(f *models.UploadFile) (int, int, int) {
		picked := 1
		if chosen != nil && f.ID == *chosen {
			picked = 0
		}
		kind := 0
		if isAudio(f) != audioFirst {
			kind = 1
		}
		return picked, kind, models.CoverRank(mainType(f))
	}
	return func(a, b *models.UploadFile) int {
		ap, ak, ar := rank(a)
		bp, bk, br := rank(b)
		return cmp.Or(cmp.Compare(ap, bp), cmp.Compare(ak, bk), cmp.Compare(ar, br), cmp.Compare(a.Position, b.Position))
	}
}

// detailsFiles are the files that can set a Book's details: its main
// files, each audiobook by its first Track. Tracks that join a library's
// File aren't among them: that File's details are set.
func (r *review) detailsFiles(b *models.UploadBook) []*models.UploadFile {
	var out []*models.UploadFile
	for _, f := range r.included(b.ID) {
		if !f.Supplement && !isAudio(f) {
			out = append(out, f)
		}
	}
	for _, a := range r.audiobooksOf(b.ID) {
		// Tracks that joined a library's File once the Book was added
		// stay out too.
		joined := b.Status == models.UploadBookStatusAdded && a.Answer != nil &&
			*a.Answer == models.UploadAudiobookAnswerTracks && a.JoinFileID != nil
		if tracks := r.tracks(a); len(tracks) > 0 && !r.joinsAsTracks(a) && !joined {
			out = append(out, tracks[0])
		}
	}
	return out
}

// metadataOrder orders a Book's main files as their metadata is filled in
// once it's added: those to identify first, the first of which sets the
// Book's details, then in detailsOrder (order), as queueMetadata takes
// them. The review lists them in this order, and adding imports them in
// it, so the first names the Book.
func metadataOrder(user *models.User, b *models.UploadBook, order func(x, y *models.UploadFile) int) func(x, y *models.UploadFile) int {
	identifies := func(f *models.UploadFile) bool {
		return canIdentify(user) && effectiveChoice(b, f) == models.UploadMetadataIdentify
	}
	return func(x, y *models.UploadFile) int {
		if ix, iy := identifies(x), identifies(y); ix != iy {
			if ix {
				return -1
			}
			return 1
		}
		return order(x, y)
	}
}

// metadataOrder is metadataOrder for one of the review's Books.
func (r *review) metadataOrder(b *models.UploadBook) func(x, y *models.UploadFile) int {
	return metadataOrder(r.user, b, r.detailsOrder(b))
}

// chosenDetails is the file chosen to set a Book's details, by the user
// or by files moved into the Book (moveFiles), nil when none was or it no
// longer can, as once it's a supplement or in another Book. A
// Track chosen stands for its audiobook, so it's the audiobook's first
// Track now, whatever order its Tracks were put in since.
func (r *review) chosenDetails(b *models.UploadBook) *int {
	if b.DetailsFileID == nil {
		return nil
	}
	chosen := *b.DetailsFileID
	for _, a := range r.audiobooksOf(b.ID) {
		if tracks := r.tracks(a); slices.ContainsFunc(tracks, func(f *models.UploadFile) bool { return f.ID == chosen }) {
			chosen = tracks[0].ID
		}
	}
	if slices.ContainsFunc(r.detailsFiles(b), func(f *models.UploadFile) bool { return f.ID == chosen }) {
		return &chosen
	}
	return nil
}

// detailsChoice is chosenDetails as adding a Book finds it: a Track chosen
// is its audiobook's first Track.
func detailsChoice(chosen *int, plans []audioPlan) *int {
	if chosen == nil {
		return nil
	}
	for _, p := range plans {
		if slices.ContainsFunc(p.tracks, func(f *models.UploadFile) bool { return f.ID == *chosen }) {
			return &p.tracks[0].ID
		}
	}
	return chosen
}

// detailsOrder is detailsOrder for one of the review's Books.
func (r *review) detailsOrder(b *models.UploadBook) func(a, c *models.UploadFile) int {
	return detailsOrder(r.coverAspects[r.libraryOf(b)], r.chosenDetails(b))
}

// coverAspects are each Library's cover setting, by its id.
func coverAspects(ctx context.Context, db bun.IDB) (map[int]string, error) {
	var libs []*models.Library
	if err := db.NewSelect().Model(&libs).Column("id", "cover_aspect_ratio").Scan(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	out := make(map[int]string, len(libs))
	for _, l := range libs {
		out[l.ID] = l.CoverAspectRatio
	}
	return out, nil
}

// SetDetailsFile chooses the file whose match sets a Book's details, or
// leaves it to Shisho. Matches whose role changes start over, as a choice
// made for a file's own details doesn't hold for the Book's.
func (s *Service) SetDetailsFile(ctx context.Context, user *models.User, bookID int, payload DetailsFilePayload) (UploadResponse, error) {
	return s.change(ctx, user, payload.ChangePayload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		book, err := reviewBook(ctx, tx, upload, bookID)
		if err != nil {
			return err
		}
		if payload.FileID != nil {
			r, err := s.loadReview(ctx, tx, upload)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(r.detailsFiles(book), func(f *models.UploadFile) bool { return f.ID == *payload.FileID }) {
				return ErrNotDetailsFile
			}
		}
		book.DetailsFileID, book.UpdatedAt = payload.FileID, s.now()
		_, err = tx.NewUpdate().Model(book).Column("details_file_id", "updated_at").WherePK().Exec(ctx)
		return errors.WithStack(err)
	})
}
