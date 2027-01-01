package uploads

import (
	"context"
	"slices"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// The user's answers to what Shisho asks, and their corrections to what it
// proposes. Each is saved as a change to the Upload (see change), and never
// undone by what Shisho works out as more files arrive.

// uploadFile is a file of upload.
func uploadFile(ctx context.Context, db bun.IDB, upload *models.Upload, fileID int) (*models.UploadFile, error) {
	file := &models.UploadFile{}
	err := db.NewSelect().Model(file).Where("uf.id = ?", fileID).Where("uf.upload_id = ?", upload.ID).Scan(ctx)
	if isNoRows(err) {
		return nil, ErrFileNotFound
	}
	return file, errors.WithStack(err)
}

// Answer says whether a Book is the Book in a library Shisho found it to
// be: "existing" adds its files to that Book, or to another the user
// chose, and "new" makes a new Book.
func (s *Service) Answer(ctx context.Context, user *models.User, bookID int, payload AnswerPayload) (UploadResponse, error) {
	resp, err := s.change(ctx, user, payload.ChangePayload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		book, err := reviewBook(ctx, tx, upload, bookID)
		if err != nil {
			return err
		}
		if book.MatchBookID == nil {
			// Asked about a Book deleted since, which cleared the question.
			// Its files go to a new Book, which an answer to add them to
			// it says when the Book is added.
			stillThere, err := tx.NewSelect().Model((*models.Book)(nil)).Where("id = ?", payload.MatchBookID).Exists(ctx)
			if err != nil {
				return errors.WithStack(err)
			}
			if stillThere {
				return ErrNoQuestion
			}
			book.Answer, book.TargetBookID, book.UpdatedAt = &payload.Answer, nil, s.now()
			_, err = tx.NewUpdate().Model(book).Column("answer", "target_book_id", "updated_at").WherePK().Exec(ctx)
			return errors.WithStack(err)
		}
		if *book.MatchBookID != payload.MatchBookID {
			return ErrStale
		}
		r, err := s.loadReview(ctx, tx, upload)
		if err != nil {
			return err
		}
		before := pdfSupplementsBefore(r)
		book.Answer, book.UpdatedAt = &payload.Answer, s.now()
		book.TargetBookID = nil
		if payload.Answer == models.UploadBookAnswerExisting {
			// The Book asked about, or another the user chose instead.
			chosen := *book.MatchBookID
			if payload.BookID != nil {
				chosen = *payload.BookID
			}
			found, err := libraryBooks(ctx, tx, []int{chosen})
			if err != nil {
				return err
			}
			match, ok := found[chosen]
			if !ok || !user.HasLibraryAccess(match.LibraryID) {
				return ErrLibraryBookNotFound
			}
			book.TargetBookID = &match.ID
		}
		// An answer is the user's own: a Book that couldn't be added for
		// a question that's now answered says nothing more.
		book.Error = nil
		if _, err := tx.NewUpdate().Model(book).Column("answer", "target_book_id", "error", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		// Joining a library's Book, its PDFs named like supplements are
		// supplements, as a scan of that Book's folder would make them, and
		// a new Book after all that has nothing else takes them back.
		if err := s.demotePDFSupplements(ctx, tx, upload, before, map[int]bool{}); err != nil {
			return err
		}
		return s.promoteLonePDFSupplements(ctx, tx, upload, book.ID)
	})
	return s.afterChange(ctx, user, resp, err, []int{bookID})
}

// AnswerCopy says whether an exact copy is added: "leave_out" or "add".
// Adding one that was left out brings its Book back to the review.
func (s *Service) AnswerCopy(ctx context.Context, user *models.User, fileID int, payload CopyAnswerPayload) (UploadResponse, error) {
	return s.change(ctx, user, payload.ChangePayload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		file, err := uploadFile(ctx, tx, upload, fileID)
		if err != nil {
			return err
		}
		if file.CopyOfFileID == nil && file.CopyOfUploadFileID == nil {
			return ErrNoQuestion
		}
		// The question stays while the file converts again, so it can be
		// answered then too.
		if (file.Status != models.UploadFileStatusReady && file.Status != models.UploadFileStatusConverting) || file.UploadBookID == nil {
			return ErrNotInReview
		}
		book, err := reviewBook(ctx, tx, upload, *file.UploadBookID)
		if errors.Is(err, ErrNotInReview) && payload.Answer == models.UploadCopyAnswerAdd && leftOut(file) {
			return s.addLeftOutCopy(ctx, tx, upload, user, file)
		}
		if err != nil {
			return err
		}
		// An audiobook that's a copy is answered for every Track, from any
		// of them. A Track chosen twice in the Upload is answered alone.
		answering := []*models.UploadFile{file}
		if isAudio(file) && file.UploadAudiobookID != nil && file.CopyOfUploadFileID == nil {
			r, err := s.loadReview(ctx, tx, upload)
			if err != nil {
				return err
			}
			files := r.audiobookFiles(*file.UploadAudiobookID)
			if r.audiobookCopyOf(files) == 0 {
				return ErrNoQuestion
			}
			answering = slices.DeleteFunc(files, func(f *models.UploadFile) bool { return f.CopyOfUploadFileID != nil })
		}
		for _, f := range answering {
			f.CopyAnswer, f.UpdatedAt = &payload.Answer, s.now()
			if _, err := tx.NewUpdate().Model(f).Column("copy_answer", "updated_at").WherePK().Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
		}
		if book.Error != nil {
			book.Error = nil
			if _, err := tx.NewUpdate().Model(book).Column("error").WherePK().Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
		}
		return s.rematch(ctx, tx, upload, user, map[int]bool{book.ID: true})
	})
}

// addLeftOutCopy adds anyway a copy left out of a Book that was then added
// without it: it goes to the library's Book that Book became, with the rest
// of its audiobook's Tracks left out there.
func (s *Service) addLeftOutCopy(ctx context.Context, tx bun.Tx, upload *models.Upload, user *models.User, file *models.UploadFile) error {
	r, err := s.loadReview(ctx, tx, upload)
	if err != nil {
		return err
	}
	from := r.book(*file.UploadBookID)
	if from == nil || from.Status != models.UploadBookStatusAdded {
		return ErrNotInReview
	}
	if from.BookID == nil || r.unreachable[*from.BookID] {
		// The Book it became was deleted since, or is in a library the
		// user can no longer reach.
		return ErrLibraryBookNotFound
	}
	to, err := s.bookGoingTo(ctx, tx, upload, r, *from.BookID, from)
	if err != nil {
		return err
	}
	moving := []*models.UploadFile{file}
	// Files that leave the audiobook for one of their own: a Track chosen
	// twice, added anyway out of an audiobook whose files stay, or the ones
	// chosen twice that stay behind when the audiobook goes, which keeps its
	// order.
	var detached []*models.UploadFile
	if isAudio(file) && file.UploadAudiobookID != nil {
		files := r.audiobookFiles(*file.UploadAudiobookID)
		if file.CopyOfUploadFileID == nil {
			moving = nil
			for _, f := range files {
				if leftOut(f) && f.CopyOfUploadFileID == nil && *f.UploadBookID == from.ID {
					moving = append(moving, f)
				} else {
					detached = append(detached, f)
				}
			}
		} else if len(files) > 1 {
			detached = moving
		}
	}
	for _, f := range detached {
		f.UploadAudiobookID, f.UpdatedAt = nil, s.now()
		if _, err := tx.NewUpdate().Model(f).Column("upload_audiobook_id", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	for _, f := range moving {
		f.UploadBookID, f.CopyAnswer, f.UpdatedAt = &to.ID, ptr(models.UploadCopyAnswerAdd), s.now()
		if _, err := tx.NewUpdate().Model(f).Column("upload_book_id", "copy_answer", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	return s.regroup(ctx, tx, upload, user)
}

// Move moves a file to another Book: one of the Upload's, including one
// already added, one in a library the user can access, or a new Book of
// its own. A file Shisho can't open, listed as one that can't be added,
// goes as a supplement. A Book left with no files is taken out.
func (s *Service) Move(ctx context.Context, user *models.User, fileID int, payload MovePayload) (UploadResponse, error) {
	targets := 0
	for _, set := range []bool{payload.UploadBookID != nil, payload.BookID != nil, payload.Separate} {
		if set {
			targets++
		}
	}
	if targets != 1 {
		return UploadResponse{}, ErrCantMove
	}
	if err := s.checkLibraryBook(ctx, user, payload.BookID); err != nil {
		return UploadResponse{}, err
	}
	var changed []int
	resp, err := s.change(ctx, user, payload.ChangePayload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		file, err := uploadFile(ctx, tx, upload, fileID)
		if err != nil {
			return err
		}
		r, err := s.loadReview(ctx, tx, upload)
		if err != nil {
			return err
		}
		attaching := file.Status == models.UploadFileStatusProblem && file.Problem != nil && *file.Problem == models.UploadFileProblemUnsupported
		var from *models.UploadBook
		switch {
		case attaching:
			if payload.Separate {
				return ErrCantBeMain
			}
		case file.Status == models.UploadFileStatusReady && file.UploadBookID != nil:
			from, err = reviewBook(ctx, tx, upload, *file.UploadBookID)
			if err != nil {
				return err
			}
		default:
			return ErrNotInReview
		}

		var to *models.UploadBook
		if payload.Separate {
			if !r.canBeMain(file) {
				return ErrCantBeMain
			}
			now := s.now()
			title := fileTitle(file)
			if isAudio(file) && file.UploadAudiobookID != nil {
				title = audiobookTitle(r.audiobookFiles(*file.UploadAudiobookID), r.folderArriving(file.Folder))
			}
			to = &models.UploadBook{
				CreatedAt:     now,
				UpdatedAt:     now,
				UploadID:      upload.ID,
				Title:         title,
				Authors:       file.Authors,
				Status:        models.UploadBookStatusReview,
				LibraryID:     from.LibraryID,
				LibraryPathID: from.LibraryPathID,
				// The File's choice, which it made its own Book's.
				Metadata: effectiveChoice(from, file),
			}
			if to.Authors == nil {
				to.Authors = models.StringList{}
			}
			if from.TargetBookID != nil {
				to.LibraryID, to.LibraryPathID = upload.LibraryID, upload.LibraryPathID
			}
			if _, err := tx.NewInsert().Model(to).Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
		} else if to, err = s.moveTarget(ctx, tx, upload, r, payload.UploadBookID, payload.BookID); err != nil {
			return err
		}
		if from != nil && from.ID == to.ID {
			return errUnchanged
		}

		// An audiobook's Track moves with the rest of its Tracks.
		moving := []*models.UploadFile{file}
		if isAudio(file) && file.UploadAudiobookID != nil && from != nil {
			if a := r.audiobook(*file.UploadAudiobookID); a != nil {
				moving = nil
				for _, f := range r.inPlayOrder(a) {
					if *f.UploadBookID == from.ID {
						moving = append(moving, f)
					}
				}
			}
		}
		changed = append(changed, to.ID)
		// The file itself is ready once it's in a Book; the rest of an
		// audiobook's Tracks keep their status, as one still converting.
		return s.moveFiles(ctx, tx, upload, user, r, from, to, moving, payload.Separate, file.ID)
	})
	return s.afterChange(ctx, user, resp, err, changed)
}

// MoveBook moves every file of a Book in the review to another Book: one
// of the Upload's, including one already added, or one in a library the
// user can access. It merges the two, so the Book left with no files is
// taken out.
func (s *Service) MoveBook(ctx context.Context, user *models.User, bookID int, payload MoveBookPayload) (UploadResponse, error) {
	if (payload.UploadBookID == nil) == (payload.BookID == nil) {
		return UploadResponse{}, ErrCantMoveBook
	}
	if err := s.checkLibraryBook(ctx, user, payload.BookID); err != nil {
		return UploadResponse{}, err
	}
	var changed []int
	resp, err := s.change(ctx, user, payload.ChangePayload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		from, err := reviewBook(ctx, tx, upload, bookID)
		if err != nil {
			return err
		}
		r, err := s.loadReview(ctx, tx, upload)
		if err != nil {
			return err
		}
		to, err := s.moveTarget(ctx, tx, upload, r, payload.UploadBookID, payload.BookID)
		if err != nil {
			return err
		}
		if from.ID == to.ID {
			return errUnchanged
		}
		// Every file it has, an audiobook's Tracks in play order.
		var moving []*models.UploadFile
		seen := map[int]bool{}
		for _, f := range r.byBook[from.ID] {
			if seen[f.ID] || (f.Status != models.UploadFileStatusReady && f.Status != models.UploadFileStatusConverting) {
				continue
			}
			if isAudio(f) && f.UploadAudiobookID != nil {
				if a := r.audiobook(*f.UploadAudiobookID); a != nil {
					for _, track := range r.inPlayOrder(a) {
						if !seen[track.ID] && *track.UploadBookID == from.ID &&
							(track.Status == models.UploadFileStatusReady || track.Status == models.UploadFileStatusConverting) {
							seen[track.ID] = true
							moving = append(moving, track)
						}
					}
					continue
				}
			}
			seen[f.ID] = true
			moving = append(moving, f)
		}
		changed = append(changed, to.ID)
		return s.moveFiles(ctx, tx, upload, user, r, from, to, moving, false, 0)
	})
	return s.afterChange(ctx, user, resp, err, changed)
}

// checkLibraryBook reports a library Book a move names that the user can't
// reach as not found.
func (s *Service) checkLibraryBook(ctx context.Context, user *models.User, bookID *int) error {
	if bookID == nil {
		return nil
	}
	found, err := libraryBooks(ctx, s.db, []int{*bookID})
	if err != nil {
		return err
	}
	if b, ok := found[*bookID]; !ok || !user.HasLibraryAccess(b.LibraryID) {
		return ErrLibraryBookNotFound
	}
	return nil
}

// moveTarget is the Book of the review a move goes to: one of the
// Upload's, the one going to the library Book an added one became, or the
// one going to a library Book.
func (s *Service) moveTarget(ctx context.Context, tx bun.Tx, upload *models.Upload, r *review, uploadBookID, bookID *int) (*models.UploadBook, error) {
	if bookID != nil {
		return s.bookGoingTo(ctx, tx, upload, r, *bookID, nil)
	}
	to := r.book(*uploadBookID)
	if to == nil {
		return nil, ErrBookNotFound
	}
	switch to.Status {
	case models.UploadBookStatusReview:
		return to, nil
	case models.UploadBookStatusAdded:
		if to.BookID == nil || r.unreachable[*to.BookID] {
			// The Book it became was deleted since, or is in a library the
			// user can no longer reach.
			return nil, ErrLibraryBookNotFound
		}
		// Added already: the files go to the Book it became.
		return s.bookGoingTo(ctx, tx, upload, r, *to.BookID, to)
	}
	return nil, ErrNotInReview
}

// moveFiles puts files in to, from the Book from when they had one. Each
// audiobook among them is pinned, so its Tracks stay where the user put
// them, and what was answered about joining a library's File was about
// its Book. A file Shisho can't open goes as a supplement, and one made a
// separate Book as a main file. The file named ready becomes ready. A Book
// left with no files is taken out.
func (s *Service) moveFiles(ctx context.Context, tx bun.Tx, upload *models.Upload, user *models.User, r *review, from, to *models.UploadBook, moving []*models.UploadFile, separate bool, ready int) error {
	if from != nil {
		pinned := map[int]bool{}
		for _, f := range moving {
			if !isAudio(f) || f.UploadAudiobookID == nil || pinned[*f.UploadAudiobookID] {
				continue
			}
			pinned[*f.UploadAudiobookID] = true
			a := r.audiobook(*f.UploadAudiobookID)
			if a == nil {
				continue
			}
			var tracks []*models.UploadFile
			for _, m := range moving {
				if m.UploadAudiobookID != nil && *m.UploadAudiobookID == a.ID {
					tracks = append(tracks, m)
				}
			}
			if err := s.pin(ctx, tx, a, tracks, a.OrderConfirmed); err != nil {
				return err
			}
		}
	}
	// Files moved into a Book keep its details, as it's the Book they were
	// moved to: the file the review lists first goes on setting them, as
	// though the user had chosen it, once the moved files would otherwise
	// take its place (keepLead). One chosen that has since left the Book
	// is no choice.
	var lead *models.UploadFile
	if !separate && to.Status == models.UploadBookStatusReview && r.chosenDetails(to) == nil {
		if files := r.detailsFiles(to); len(files) > 0 {
			lead = slices.MinFunc(files, r.metadataOrder(to))
		}
	}
	// A PDF named like a supplement moved into a Book with a main file
	// that isn't a PDF is one of its supplements, as it would be had it
	// been grouped there. One that's a main file of a Book that already
	// has such a file is one only because the user made it one, which
	// holds wherever it goes.
	madeMain := from != nil && r.hasNonPDFMain(from)
	joinsBook := !separate && r.hasNonPDFMain(to)
	for _, f := range moving {
		if !separate && !f.Supplement && !leftOut(f) && r.canBeMain(f) && mainType(f) != models.FileTypePDF {
			joinsBook = true
		}
	}
	for _, f := range moving {
		f.UploadBookID, f.UpdatedAt = &to.ID, s.now()
		if f.ID == ready {
			f.Status, f.Problem = models.UploadFileStatusReady, nil
		}
		switch {
		case !r.canBeMain(f):
			f.Supplement = true
		case separate:
			f.Supplement = false
		case joinsBook && !madeMain && mainType(f) == models.FileTypePDF &&
			fileutils.LooksLikePDFSupplement(f.Name, s.cfg.PDFSupplementFilenames):
			f.Supplement = true
		}
		if _, err := tx.NewUpdate().Model(f).Column("upload_book_id", "status", "problem", "supplement", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	if lead != nil {
		if err := s.keepLead(ctx, tx, upload, to, lead); err != nil {
			return err
		}
	}
	touched := map[int]bool{to.ID: true}
	if from != nil {
		touched[from.ID] = true
		if err := s.removeIfEmpty(ctx, tx, from.ID); err != nil {
			return err
		}
	}
	return s.rematch(ctx, tx, upload, user, touched)
}

// keepLead chooses lead to go on setting Book to's details when the files
// just moved into it would set them instead. Otherwise it's left to
// Shisho, so a file that arrives later can still set them as it would
// have.
func (s *Service) keepLead(ctx context.Context, tx bun.Tx, upload *models.Upload, to *models.UploadBook, lead *models.UploadFile) error {
	r, err := s.loadReview(ctx, tx, upload)
	if err != nil {
		return err
	}
	b := r.book(to.ID)
	if b == nil {
		return nil
	}
	if files := r.detailsFiles(b); len(files) == 0 || slices.MinFunc(files, r.metadataOrder(b)).ID == lead.ID {
		return nil
	}
	to.DetailsFileID, to.UpdatedAt = &lead.ID, s.now()
	_, err = tx.NewUpdate().Model(to).Column("details_file_id", "updated_at").WherePK().Exec(ctx)
	return errors.WithStack(err)
}

// SetRole makes a file of a Book in the review a supplement, or a main
// file, when Shisho can open it.
func (s *Service) SetRole(ctx context.Context, user *models.User, fileID int, payload RolePayload) (UploadResponse, error) {
	return s.change(ctx, user, payload.ChangePayload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		file, err := uploadFile(ctx, tx, upload, fileID)
		if err != nil {
			return err
		}
		if file.Status != models.UploadFileStatusReady || file.UploadBookID == nil {
			return ErrNotInReview
		}
		if _, err := reviewBook(ctx, tx, upload, *file.UploadBookID); err != nil {
			return err
		}
		r, err := s.loadReview(ctx, tx, upload)
		if err != nil {
			return err
		}
		if !payload.Supplement && !r.canBeMain(file) {
			return ErrCantBeMain
		}
		file.Supplement, file.UpdatedAt = payload.Supplement, s.now()
		if _, err := tx.NewUpdate().Model(file).Column("supplement", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		// An audio file made a main file is a Track of an audiobook.
		return s.assignAudiobooks(ctx, tx, upload)
	})
}
