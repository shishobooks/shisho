package uploads

import (
	"context"
	"fmt"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// review is what an Upload's Books and files make of each other: which
// files each Book adds, what Shisho asks about them, and which Books can be
// added. The page, Add books, and finishing all read it, so they agree.
type review struct {
	upload *models.Upload
	books  []*models.UploadBook
	files  []*models.UploadFile
	byBook map[int][]*models.UploadFile
	// matchLibrary is the Library of each Book in a library that a Book of
	// the Upload is or goes to.
	matchLibrary map[int]int
	// unreachable holds those Books in libraries the Upload's user can no
	// longer access, which Shisho doesn't ask about.
	unreachable map[int]bool
	// lostCopies holds the library Files that files are copies of in
	// libraries the user can no longer access, which Shisho doesn't ask
	// about either.
	lostCopies map[int]bool
	// user is the Upload's, nil when it's gone.
	user         *models.User
	libraryNames map[int]string
	// coverAspects are each Library's cover setting, which orders a
	// Book's files (detailsOrder).
	coverAspects map[int]string
	supported    func(fileType string) bool
	// audiobooks are the audiobook Files the Upload proposes, and
	// libraryAudio the audiobook Files of the Books in libraries its Books
	// are or join, by Book.
	audiobooks   []*models.UploadAudiobook
	libraryAudio map[int][]*models.File
	// metadata are the Files the Upload added, listed for Identify or to
	// be filled in automatically.
	metadata []*models.UploadMetadata
}

func (s *Service) loadReview(ctx context.Context, db bun.IDB, upload *models.Upload) (*review, error) {
	books, err := s.uploadBooks(ctx, db, upload.ID)
	if err != nil {
		return nil, err
	}
	files, err := s.uploadFiles(ctx, db, upload.ID)
	if err != nil {
		return nil, err
	}
	r := &review{
		upload:       upload,
		books:        books,
		files:        files,
		byBook:       map[int][]*models.UploadFile{},
		matchLibrary: map[int]int{},
		unreachable:  map[int]bool{},
		libraryNames: map[int]string{},
		coverAspects: map[int]string{},
		supported:    s.importer.UploadFileTypeSupported,
	}
	for _, f := range files {
		if f.UploadBookID != nil {
			r.byBook[*f.UploadBookID] = append(r.byBook[*f.UploadBookID], f)
		}
	}
	var matches []int
	for _, b := range books {
		for _, id := range []*int{b.MatchBookID, b.TargetBookID, b.BookID} {
			if id != nil {
				matches = append(matches, *id)
			}
		}
	}
	// Through db, which may be the transaction holding the one connection.
	user, err := auth.LoadUser(ctx, db, auth.LoadUserOptions{ID: &upload.UserID})
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	r.user = user
	if len(matches) > 0 {
		var rows []struct {
			ID        int `bun:"id"`
			LibraryID int `bun:"library_id"`
		}
		if err := db.NewSelect().Model((*models.Book)(nil)).Column("id", "library_id").
			Where("id IN (?)", bun.List(matches)).Scan(ctx, &rows); err != nil {
			return nil, errors.WithStack(err)
		}
		for _, row := range rows {
			r.matchLibrary[row.ID] = row.LibraryID
			if user == nil || !user.HasLibraryAccess(row.LibraryID) {
				r.unreachable[row.ID] = true
			}
		}
	}
	if r.lostCopies, err = unreachableCopies(ctx, db, user, files); err != nil {
		return nil, err
	}
	if err := db.NewSelect().Model(&r.audiobooks).Where("ua.upload_id = ?", upload.ID).Order("ua.id").Scan(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	if r.libraryAudio, err = libraryAudioFiles(ctx, db, matches); err != nil {
		return nil, err
	}
	if r.metadata, err = s.uploadMetadata(ctx, db, upload.ID); err != nil {
		return nil, err
	}
	var libs []*models.Library
	if err := db.NewSelect().Model(&libs).Column("id", "name", "cover_aspect_ratio").Scan(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	for _, l := range libs {
		r.libraryNames[l.ID] = l.Name
		r.coverAspects[l.ID] = l.CoverAspectRatio
	}
	return r, nil
}

func (r *review) book(id int) *models.UploadBook {
	for _, b := range r.books {
		if b.ID == id {
			return b
		}
	}
	return nil
}

// targetLost reports whether the Book in a library a Book was to join is
// in one the user can no longer access, or was deleted, which clears it,
// either of which makes it a new Book.
func (r *review) targetLost(b *models.UploadBook) bool {
	if b.TargetBookID == nil {
		return b.Answer != nil && *b.Answer == models.UploadBookAnswerExisting
	}
	return r.unreachable[*b.TargetBookID]
}

// target is the Book in a library a Book's files join, nil for a new Book.
func (r *review) target(b *models.UploadBook) *int {
	if r.targetLost(b) {
		return nil
	}
	return b.TargetBookID
}

// libraryOf is the Library a Book's files go to: its target's, else the
// one chosen for it, 0 when neither is known.
func (r *review) libraryOf(b *models.UploadBook) int {
	if target := r.target(b); target != nil {
		return r.matchLibrary[*target]
	}
	if b.LibraryID != nil {
		return *b.LibraryID
	}
	return 0
}

// inBook reports whether f is one of its Book's files: arrived and not
// taken out.
func inBook(f *models.UploadFile) bool {
	switch f.Status {
	case models.UploadFileStatusReady, models.UploadFileStatusConverting, models.UploadFileStatusAdded:
		return true
	}
	return false
}

func leftOut(f *models.UploadFile) bool {
	// A copy of a library File since deleted isn't one anymore.
	return f.CopyAnswer != nil && *f.CopyAnswer == models.UploadCopyAnswerLeaveOut &&
		(f.CopyOfFileID != nil || f.CopyOfUploadFileID != nil)
}

// included are the files a Book adds: its files, without copies left out.
func (r *review) included(bookID int) []*models.UploadFile {
	var out []*models.UploadFile
	for _, f := range r.byBook[bookID] {
		if inBook(f) && !leftOut(f) {
			out = append(out, f)
		}
	}
	return out
}

// canBeMain reports whether f can be a Book's main file: Shisho opens its
// type, or a converter makes it one Shisho opens.
func (r *review) canBeMain(f *models.UploadFile) bool {
	return f.Convertible || (f.FileType != nil && r.supported(*f.FileType))
}

// bookLeftOut reports whether every file of a Book in the review is left out
// as a copy, so there's nothing of it to add.
func (r *review) bookLeftOut(b *models.UploadBook) bool {
	if b.Status != models.UploadBookStatusReview {
		return false
	}
	has := false
	for _, f := range r.byBook[b.ID] {
		if f.Status == models.UploadFileStatusReady || f.Status == models.UploadFileStatusConverting {
			has = true
			if !leftOut(f) {
				return false
			}
		}
	}
	return has
}

// askingCopy reports whether f is an exact copy of a library's File the
// user hasn't said whether to add.
func (r *review) askingCopy(f *models.UploadFile) bool {
	// An audiobook is asked about once, and only when every Track is a
	// copy.
	return r.copyOpen(f) && r.copyAsker(f) != nil
}

// copyOpen reports whether the question a copy asks, for itself or its
// audiobook, is unanswered.
func (r *review) copyOpen(f *models.UploadFile) bool {
	// Still asked while it converts again for another Library.
	if f.CopyOfFileID == nil || r.lostCopies[*f.CopyOfFileID] || f.CopyAnswer != nil || (f.Status != models.UploadFileStatusReady && f.Status != models.UploadFileStatusConverting) || f.UploadBookID == nil {
		return false
	}
	b := r.book(*f.UploadBookID)
	return b != nil && b.Status == models.UploadBookStatusReview
}

// waitingOnCopy reports whether f waits on a question about a copy: its
// own, or its audiobook's, which is asked of one Track for all of them.
func (r *review) waitingOnCopy(f *models.UploadFile) bool {
	if r.askingCopy(f) {
		return true
	}
	return f.UploadAudiobookID != nil && isAudio(f) && r.askingAudiobookCopy(*f.UploadAudiobookID)
}

// answered reports whether the user has said where a Book's files go: to
// the Book in a library they chose, which still exists, or a new one.
func answered(b *models.UploadBook) bool {
	if b.Answer == nil {
		return false
	}
	return *b.Answer == models.UploadBookAnswerNew || b.TargetBookID != nil
}

// question is what Shisho asks about a Book, answered or not, and whether
// it's still asking. It asks only once the Book has a file that isn't
// itself waiting on a question about a copy.
//
// A Book with an audiobook that could join the library Book's audiobook
// File is asked about that instead, which says whether it's that Book too.
func (r *review) question(b *models.UploadBook) (*string, bool) {
	if b.Status != models.UploadBookStatusReview || b.MatchBookID == nil || r.unreachable[*b.MatchBookID] || r.bookLeftOut(b) || r.joinsAudio(b) {
		return nil, false
	}
	// Nothing is asked about a Book while files of its audiobook arrive,
	// since one could make it a copy, or one to join the library's.
	for _, a := range r.audiobooksOf(b.ID) {
		if r.audiobookArriving(a) {
			return nil, false
		}
	}
	if b.Answer == nil {
		ready := false
		for _, f := range r.included(b.ID) {
			if !r.waitingOnCopy(f) {
				ready = true
				break
			}
		}
		if !ready {
			return nil, false
		}
	}
	kind := QuestionOtherLibrary
	if lib, ok := r.matchLibrary[*b.MatchBookID]; ok && b.LibraryID != nil && lib == *b.LibraryID {
		kind = QuestionInLibrary
	}
	// An answer of a Book the user then lost access to is asked again.
	return &kind, !answered(b) || r.targetLost(b)
}

// converting reports whether a file of a Book is being converted.
func (r *review) converting(b *models.UploadBook) bool {
	for _, f := range r.included(b.ID) {
		if f.Status == models.UploadFileStatusConverting {
			return true
		}
	}
	return false
}

// blocked says why a Book in the review can't be added as it is, nil when
// it can: a new Book going to a Library the user can't access, a file its
// Library can't convert, or a new Book with only supplements.
func (r *review) blocked(b *models.UploadBook) *string {
	if b.Status != models.UploadBookStatusReview {
		return nil
	}
	if r.target(b) == nil && b.LibraryID != nil && (r.user == nil || !r.user.HasLibraryAccess(*b.LibraryID)) {
		// As when it was to join a Book there the user then lost.
		name := "this library"
		if n := r.libraryNames[*b.LibraryID]; n != "" {
			name = n
		}
		reason := fmt.Sprintf("You can no longer add books to %s. Choose another library.", name)
		return &reason
	}
	files := r.included(b.ID)
	main := false
	for _, f := range files {
		// A supplement is added as it is, converted or not.
		if f.Status == models.UploadFileStatusReady && f.Convertible && f.ConvertedStorageID == nil && !f.Supplement {
			name := "This library"
			if n := r.libraryNames[r.libraryOf(b)]; n != "" {
				name = n
			}
			reason := fmt.Sprintf("%s can't convert .%s files. Choose a library that can.", name, *f.FileType)
			if models.IsBuiltInFileType(*f.FileType) {
				// Shisho opens the type, so it's convertible only for not
				// being what its name says.
				reason = fmt.Sprintf("%s can't convert %s, which isn't really a .%s file. Choose a library that can.", name, f.Name, *f.FileType)
			}
			return &reason
		}
		if !f.Supplement {
			main = true
		}
	}
	if len(files) > 0 && !main && r.target(b) == nil {
		reason := "A new book needs a main file. Make one of these its main file, or move them to another book."
		return &reason
	}
	return nil
}

// questionsLeft counts the questions to answer before Books are added.
func (r *review) questionsLeft() int {
	n := 0
	for _, b := range r.books {
		if _, asking := r.question(b); asking {
			n++
		}
	}
	for _, f := range r.files {
		if r.askingCopy(f) {
			n++
		}
	}
	for _, a := range r.audiobooks {
		if r.askingJoin(a) {
			n++
		}
		if r.askingOrder(a) {
			n++
		}
	}
	return n
}

// addable reports whether Add books adds a Book now: it's in the review,
// has somewhere to go and a file that has arrived, nothing about it is
// being converted, and nothing stops it.
func (r *review) addable(b *models.UploadBook) bool {
	if b.Status != models.UploadBookStatusReview || (b.LibraryPathID == nil && r.target(b) == nil) || r.bookLeftOut(b) || r.converting(b) || r.blocked(b) != nil {
		return false
	}
	if _, asking := r.question(b); asking {
		return false
	}
	for _, a := range r.audiobooksOf(b.ID) {
		// One still arriving can't take Tracks once its Book is added.
		if r.askingJoin(a) || r.askingOrder(a) || r.audiobookArriving(a) {
			return false
		}
	}
	for _, f := range r.included(b.ID) {
		if f.Status == models.UploadFileStatusReady {
			return true
		}
	}
	return false
}

// complete reports whether an Add, the user's last change, has left the
// Upload nothing to do. Taking out what's left never completes it, so what
// was taken out can be put back until the user finishes it.
func (r *review) complete() bool {
	return r.upload.AddedLast && !r.pending() && !r.copiesToAdd()
}

// copiesToAdd reports whether a copy left out can still be added.
func (r *review) copiesToAdd() bool {
	for _, f := range r.files {
		if f.Status != models.UploadFileStatusReady || !leftOut(f) || f.UploadBookID == nil {
			continue
		}
		if b := r.book(*f.UploadBookID); b != nil && r.takesCopies(b) {
			return true
		}
	}
	return false
}

// takesCopies reports whether a copy left out of b can still be added: to
// b while it's in review, or once it's added, to the library's Book it
// became, while the user can reach that Book.
func (r *review) takesCopies(b *models.UploadBook) bool {
	return b.Status == models.UploadBookStatusReview || (b.Status == models.UploadBookStatusAdded && b.BookID != nil && !r.unreachable[*b.BookID])
}

// pending reports whether the Upload has a file to arrive, be checked, or
// be sorted into a Book, a Book to add, or a File whose metadata is
// waiting to be identified or filled in.
func (r *review) pending() bool {
	for _, m := range r.metadata {
		if !models.UploadMetadataSettled(m.State) {
			return true
		}
	}
	for _, f := range r.files {
		switch f.Status {
		case models.UploadFileStatusWaiting, models.UploadFileStatusChecking, models.UploadFileStatusConverting:
			return true
		case models.UploadFileStatusReady:
			if f.UploadBookID == nil {
				return true
			}
		}
	}
	for _, b := range r.books {
		switch b.Status {
		case models.UploadBookStatusQueued, models.UploadBookStatusAdding:
			return true
		case models.UploadBookStatusReview:
			if !r.bookLeftOut(b) && len(r.included(b.ID)) > 0 {
				return true
			}
		}
	}
	return false
}
