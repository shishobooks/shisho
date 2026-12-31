package uploads

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/plugins"
	"github.com/uptrace/bun"
)

// The user goes through the Identify matches of an Upload's Books before
// they're added (ADR 0040). Going to the review step searches the
// metadata plugins once for each File to identify, and what's found and
// what the user chooses is kept, so going back and forth or reloading the
// page searches nothing again. Nothing is applied until the Books are
// added. A choice no longer applies once what it rested on changes: the
// Book's Library searches again, and a File that comes to set its Book's
// fields, or no longer does, starts its review over.

// ErrNotReady is going through the matches, or adding, before every file
// has arrived and been checked and every question is answered.
var ErrNotReady = errors.New("files are still arriving or questions are unanswered")

// ErrMatchNotFound is a File the Upload has no match for.
var ErrMatchNotFound = errors.New("no such match in the upload")

// searchesAtOnce is how many of an Upload's matches are searched for at
// once, so a long Upload doesn't send every plugin a burst of them.
const searchesAtOnce = 3

// matchUnit is a File of a Book to add that the user goes through Identify
// for, made of one file, or of an audiobook's Tracks in play order.
type matchUnit struct {
	files    []*models.UploadFile
	book     *models.UploadBook
	library  int
	setsBook bool
	joins    bool
	// target is the Book in a library it joins, nil for a new Book.
	target *int
}

// first is the upload file the File is made of first, which stands for it.
func (u matchUnit) first() *models.UploadFile { return u.files[0] }

// reviewReady reports whether every file has arrived and been checked,
// nothing is being converted, sorted, or added, every question is
// answered, and some Book can be added: what going through the matches
// and adding wait for.
func (r *review) reviewReady() bool {
	if r.questionsLeft() > 0 {
		return false
	}
	for _, f := range r.files {
		switch f.Status {
		case models.UploadFileStatusWaiting, models.UploadFileStatusChecking, models.UploadFileStatusConverting:
			return false
		case models.UploadFileStatusReady:
			if f.UploadBookID == nil {
				return false
			}
		}
	}
	ready := false
	for _, b := range r.books {
		switch b.Status {
		case models.UploadBookStatusQueued, models.UploadBookStatusAdding:
			return false
		case models.UploadBookStatusReview:
			// A Book that can't be added waits for the user without holding
			// up the others.
			if r.addable(b) {
				ready = true
			}
		}
	}
	return ready
}

// matchUnits are the Files the user goes through Identify for: those of
// the Books that can be added chosen for Identify, in a Library with a
// plugin to search. Within a Book they're in detailsOrder, and the first
// sets the Book's fields when it's a new Book. Tracks that join a File
// already in a library have no match: that File's metadata is set.
func (r *review) matchUnits(identifies map[int]bool) []matchUnit {
	if !canIdentify(r.user) {
		return nil
	}
	var units []matchUnit
	for _, b := range r.books {
		if !r.addable(b) || !identifies[r.libraryOf(b)] {
			continue
		}
		var own []matchUnit
		for _, f := range r.included(b.ID) {
			if f.Supplement || f.Status != models.UploadFileStatusReady || isAudio(f) || effectiveChoice(b, f) != models.UploadMetadataIdentify {
				continue
			}
			own = append(own, matchUnit{files: []*models.UploadFile{f}})
		}
		for _, a := range r.audiobooksOf(b.ID) {
			if r.joinsAsTracks(a) {
				continue
			}
			tracks := r.tracks(a)
			if len(tracks) == 0 || effectiveChoice(b, tracks[0]) != models.UploadMetadataIdentify {
				continue
			}
			own = append(own, matchUnit{files: tracks})
		}
		order := r.detailsOrder(b)
		slices.SortStableFunc(own, func(x, y matchUnit) int { return order(x.first(), y.first()) })
		for i := range own {
			own[i].book = b
			own[i].library = r.libraryOf(b)
			own[i].target = r.target(b)
			own[i].joins = own[i].target != nil
			own[i].setsBook = i == 0 && !own[i].joins
		}
		units = append(units, own...)
	}
	return units
}

// identifyingLibraries reports which of the Libraries an Upload's Books go
// to have a metadata plugin Identify would search.
func (s *Service) identifyingLibraries(ctx context.Context, r *review) (map[int]bool, error) {
	out := map[int]bool{}
	for _, b := range r.books {
		id := r.libraryOf(b)
		if _, seen := out[id]; seen || id == 0 {
			continue
		}
		identifies, err := s.importer.IdentifiesInLibrary(ctx, id)
		if err != nil {
			return nil, err
		}
		out[id] = identifies
	}
	return out, nil
}

// uploadMatches are an Upload's matches by the upload file they're for.
func uploadMatches(ctx context.Context, db bun.IDB, uploadID int) (map[int]*models.UploadMatch, error) {
	var rows []*models.UploadMatch
	if err := db.NewSelect().Model(&rows).Where("uma.upload_id = ?", uploadID).Scan(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	out := make(map[int]*models.UploadMatch, len(rows))
	for _, row := range rows {
		out[row.UploadFileID] = row
	}
	return out, nil
}

// firstSearch is what a File's match is first searched for with, as
// Identify on the added Book would search: the File's name, else the
// Book's title, with the Book's first author and the File's identifiers,
// as adding would read them. It also returns the File as adding would make
// it, nil when the preview fails and the search falls back to what the
// Upload read of the file.
func (s *Service) firstSearch(ctx context.Context, uploadID, fileID int) (MatchSearch, *models.File, error) {
	upload := &models.Upload{ID: uploadID}
	if err := s.db.NewSelect().Model(upload).WherePK().Scan(ctx); err != nil {
		return MatchSearch{}, nil, errors.WithStack(err)
	}
	f := &models.UploadFile{ID: fileID}
	if err := s.db.NewSelect().Model(f).WherePK().Scan(ctx); err != nil {
		return MatchSearch{}, nil, errors.WithStack(err)
	}
	if f.UploadBookID == nil {
		return MatchSearch{}, nil, ErrFileNotFound
	}
	book, err := reviewBook(ctx, s.db, upload, *f.UploadBookID)
	if err != nil {
		return MatchSearch{}, nil, err
	}
	preview, file, err := s.previewFile(ctx, upload, book.ID, fileID)
	if err != nil {
		if ctx.Err() != nil {
			return MatchSearch{}, nil, err
		}
		logger.FromContext(ctx).Err(err).Warn("failed to preview an uploaded file to search for", logger.Data{"upload_file_id": fileID})
		return uploadedSearch(f, book), nil, nil
	}
	search := MatchSearch{Query: preview.Title}
	if file.Name != nil && strings.TrimSpace(*file.Name) != "" {
		search.Query = strings.TrimSpace(*file.Name)
	}
	if len(preview.Authors) > 0 && preview.Authors[0].Person != nil {
		search.Author = preview.Authors[0].Person.Name
	}
	for _, id := range file.Identifiers {
		search.Identifiers = append(search.Identifiers, mediafile.ParsedIdentifier{Type: id.Type, Value: id.Value})
	}
	return search, file, nil
}

// fillFirstSearch keeps on row what its first search is for, and gives
// file the page count adding would read.
func (s *Service) fillFirstSearch(ctx context.Context, uploadID int, row *models.UploadMatch, file *models.File) error {
	first, made, err := s.firstSearch(ctx, uploadID, row.UploadFileID)
	if err != nil {
		return err
	}
	identifiers, err := json.Marshal(nonNil(first.Identifiers))
	if err != nil {
		return errors.WithStack(err)
	}
	row.Query, row.Author, row.Identifiers = first.Query, nilIfEmpty(first.Author), identifiers
	if made != nil {
		file.PageCount = made.PageCount
	}
	return nil
}

// previewFile is the Book adding a Book of upload would make, and its File
// made of the upload file fileID.
func (s *Service) previewFile(ctx context.Context, upload *models.Upload, bookID, fileID int) (*models.Book, *models.File, error) {
	user, err := s.uploadUser(ctx, upload)
	if err != nil {
		return nil, nil, err
	}
	if user == nil {
		return nil, nil, ErrNoUpload
	}
	req, err := s.previewRequest(ctx, user, upload, bookID)
	if err != nil {
		return nil, nil, err
	}
	book, err := s.importer.PreviewUpload(ctx, req)
	if err != nil {
		return nil, nil, err
	}
	for _, file := range book.Files {
		if file.ID == -fileID {
			return book, file, nil
		}
	}
	return nil, nil, errors.Errorf("upload file %d isn't in its Book's preview", fileID)
}

// uploadedSearch is what a File's match is searched for with when its
// Book can't be previewed: what the Upload read of the file and its Book.
func uploadedSearch(f *models.UploadFile, book *models.UploadBook) MatchSearch {
	search := MatchSearch{}
	if f.Title != nil {
		search.Query = strings.TrimSpace(*f.Title)
	}
	if search.Query == "" {
		search.Query = book.Title
	}
	if len(book.Authors) > 0 {
		search.Author = book.Authors[0]
	}
	for _, id := range f.Identifiers {
		if typ, value, ok := strings.Cut(id, ":"); ok {
			search.Identifiers = append(search.Identifiers, mediafile.ParsedIdentifier{Type: typ, Value: value})
		}
	}
	return search
}

// syncMatches brings an Upload's matches in line with the Files the user
// goes through Identify for, while they're on the review step: a new one
// is searched for, one whose Library changed is searched for again, one
// that came to set its Book's fields or no longer does starts its review
// over, and one no longer to identify goes. Callers hold the Upload's lock.
func (s *Service) syncMatches(ctx context.Context, upload *models.Upload) error {
	if !upload.Reviewing {
		return nil
	}
	r, err := s.loadReview(ctx, s.db, upload)
	if err != nil {
		return err
	}
	identifies, err := s.identifyingLibraries(ctx, r)
	if err != nil {
		return err
	}
	units := r.matchUnits(identifies)
	existing, err := uploadMatches(ctx, s.db, upload.ID)
	if err != nil {
		return err
	}
	searching := false
	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		now := s.now()
		keep := map[int]bool{}
		for _, u := range units {
			f := u.first()
			keep[f.ID] = true
			row := existing[f.ID]
			switch {
			case row == nil || row.LibraryID != u.library:
				// Searched for with what's worked out when it's searched,
				// which an empty query stands for until then.
				if row == nil {
					row = &models.UploadMatch{CreatedAt: now, UploadID: upload.ID, UploadFileID: f.ID}
				}
				row.UpdatedAt, row.LibraryID, row.SetsBook, row.Joins, row.TargetBookID = now, u.library, u.setsBook, u.joins, u.target
				row.Query, row.Author, row.Identifiers = "", nil, json.RawMessage("[]")
				row.Status, row.Results, row.Error = models.UploadMatchStatusSearching, nil, nil
				row.Picked, row.Draft, row.Reviewed, row.Skipped, row.Payload = nil, nil, false, false, nil
				if row.ID == 0 {
					_, err = tx.NewInsert().Model(row).Exec(ctx)
				} else {
					_, err = tx.NewUpdate().Model(row).WherePK().Exec(ctx)
				}
				if err != nil {
					return errors.WithStack(err)
				}
				searching = true
			case row.SetsBook != u.setsBook || row.Joins != u.joins || !equalIDs(row.TargetBookID, u.target):
				// Searched for in the same Library, so what was found
				// holds, but what the user chose was for another role or
				// another Book to join.
				row.UpdatedAt, row.SetsBook, row.Joins, row.TargetBookID = now, u.setsBook, u.joins, u.target
				row.Picked, row.Draft, row.Reviewed, row.Payload = nil, nil, false, nil
				if _, err := tx.NewUpdate().Model(row).
					Column("updated_at", "sets_book", "joins", "target_book_id", "picked", "draft", "reviewed", "payload").
					WherePK().Exec(ctx); err != nil {
					return errors.WithStack(err)
				}
			case row.Status == models.UploadMatchStatusSearching:
				searching = true
			}
		}
		var gone []int
		for fileID, row := range existing {
			if !keep[fileID] {
				gone = append(gone, row.ID)
			}
		}
		if len(gone) == 0 {
			return nil
		}
		_, err := tx.NewDelete().Model((*models.UploadMatch)(nil)).Where("id IN (?)", bun.List(gone)).Exec(ctx)
		return errors.WithStack(err)
	})
	if err != nil {
		return err
	}
	if searching {
		s.startSearching(upload.ID)
	}
	return nil
}

func nonNil[T any](v []T) []T {
	if v == nil {
		return []T{}
	}
	return v
}

func nilIfEmpty(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

// StartReview goes to the review step, where the user goes through the
// matches, once every file has arrived and been checked and every question
// is answered. Each File to identify is searched for then.
func (s *Service) StartReview(ctx context.Context, user *models.User, payload ChangePayload) (UploadResponse, error) {
	return s.change(ctx, user, payload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		r, err := s.loadReview(ctx, tx, upload)
		if err != nil {
			return err
		}
		if !r.reviewReady() {
			return ErrNotReady
		}
		if upload.Reviewing {
			return errUnchanged
		}
		upload.Reviewing = true
		_, err = tx.NewUpdate().Model(upload).Column("reviewing").WherePK().Exec(ctx)
		return errors.WithStack(err)
	})
}

// EndReview goes back to arranging the Upload. What was found and chosen
// is kept for when the user returns.
func (s *Service) EndReview(ctx context.Context, user *models.User, payload ChangePayload) (UploadResponse, error) {
	return s.change(ctx, user, payload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		if !upload.Reviewing {
			return errUnchanged
		}
		upload.Reviewing = false
		_, err := tx.NewUpdate().Model(upload).Column("reviewing").WherePK().Exec(ctx)
		return errors.WithStack(err)
	})
}

// Matches are an Upload's matches, in the order of its Books and their
// Files.
func (s *Service) Matches(ctx context.Context, user *models.User) ([]UploadMatchResponse, error) {
	if err := identifyDenied(user); err != nil {
		return nil, err
	}
	s.ensureRecovered(ctx)
	upload, err := s.openUpload(ctx, s.db, user.ID)
	if err != nil {
		return nil, err
	}
	if upload.Reviewing {
		if err := s.ensureMatches(ctx, upload); err != nil {
			return nil, err
		}
	}
	return s.buildMatches(ctx, upload)
}

// ensureMatches makes a review's matches when it has none, as when what
// entered the review failed or ended before making them.
func (s *Service) ensureMatches(ctx context.Context, upload *models.Upload) error {
	unlock := s.lock(upload.ID)
	defer unlock()
	exists, err := s.db.NewSelect().Model((*models.UploadMatch)(nil)).Where("upload_id = ?", upload.ID).Exists(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	if exists {
		return nil
	}
	// Read again under the lock, which a change may have held.
	current := &models.Upload{ID: upload.ID}
	if err := s.db.NewSelect().Model(current).WherePK().Scan(ctx); err != nil {
		return errors.WithStack(err)
	}
	return s.syncMatches(context.WithoutCancel(ctx), current)
}

func (s *Service) buildMatches(ctx context.Context, upload *models.Upload) ([]UploadMatchResponse, error) {
	files, err := s.uploadFiles(ctx, s.db, upload.ID)
	if err != nil {
		return nil, err
	}
	byID := make(map[int]*models.UploadFile, len(files))
	for _, f := range files {
		byID[f.ID] = f
	}
	var rows []*models.UploadMatch
	if err := s.db.NewSelect().Model(&rows).Where("uma.upload_id = ?", upload.ID).Scan(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	resp := []UploadMatchResponse{}
	for _, row := range rows {
		f := byID[row.UploadFileID]
		if f == nil || f.UploadBookID == nil {
			continue
		}
		m, err := matchResponse(row, *f.UploadBookID)
		if err != nil {
			return nil, err
		}
		resp = append(resp, m)
	}
	// In the order of the Books, and within each, in detailsOrder: the one
	// that sets the Book's details, the user's choice or not, first.
	aspects, err := coverAspects(ctx, s.db)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(resp, func(a, b UploadMatchResponse) int {
		if a.UploadBookID != b.UploadBookID {
			return a.UploadBookID - b.UploadBookID
		}
		return byDetails(a.UploadMatch, b.UploadMatch, byID, aspects[a.LibraryID])
	})
	return resp, nil
}

// byDetails orders two matches of a Book in detailsOrder, by the files
// they're for: the one that sets the Book's details first, which is the
// one the user chose when they chose one.
func byDetails(a, b models.UploadMatch, files map[int]*models.UploadFile, coverAspectRatio string) int {
	if a.SetsBook != b.SetsBook {
		if a.SetsBook {
			return -1
		}
		return 1
	}
	fa, fb := files[a.UploadFileID], files[b.UploadFileID]
	if fa == nil || fb == nil {
		return 0
	}
	return detailsOrder(coverAspectRatio, nil)(fa, fb)
}

func matchResponse(row *models.UploadMatch, bookID int) (UploadMatchResponse, error) {
	m := UploadMatchResponse{
		UploadMatch:   *row,
		UploadBookID:  bookID,
		PreviewFileID: -row.UploadFileID,
		Search:        MatchSearch{Query: row.Query},
		Draft:         row.Draft,
	}
	if row.Author != nil {
		m.Search.Author = *row.Author
	}
	if len(row.Identifiers) > 0 {
		if err := json.Unmarshal(row.Identifiers, &m.Search.Identifiers); err != nil {
			return m, errors.WithStack(err)
		}
	}
	if len(row.Results) > 0 {
		m.Results = &plugins.PluginSearchResponse{}
		if err := json.Unmarshal(row.Results, m.Results); err != nil {
			return m, errors.WithStack(err)
		}
	}
	if len(row.Picked) > 0 {
		m.Picked = &plugins.EnrichSearchResult{}
		if err := json.Unmarshal(row.Picked, m.Picked); err != nil {
			return m, errors.WithStack(err)
		}
	}
	if len(m.Draft) == 0 {
		m.Draft = json.RawMessage("null")
	}
	return m, nil
}

// withMatch runs fn on the open Upload's match for an upload file, under
// the Upload's lock.
func (s *Service) withMatch(ctx context.Context, user *models.User, uploadID, fileID int, fn func(ctx context.Context, upload *models.Upload, row *models.UploadMatch) error) (*models.Upload, *models.UploadMatch, error) {
	if err := identifyDenied(user); err != nil {
		return nil, nil, err
	}
	s.ensureRecovered(ctx)
	upload, err := s.openUpload(ctx, s.db, user.ID)
	if err != nil {
		return nil, nil, err
	}
	if upload.ID != uploadID {
		return nil, nil, ErrStale
	}
	unlock := s.lock(upload.ID)
	defer unlock()
	// Read again under the lock, which a change may have held: SaveMatch
	// acts on whether every match is skipped and counts a revision.
	upload, err = s.openUpload(ctx, s.db, user.ID)
	if err != nil {
		return nil, nil, err
	}
	if upload.ID != uploadID {
		return nil, nil, ErrStale
	}
	row := &models.UploadMatch{}
	err = s.db.NewSelect().Model(row).
		Where("uma.upload_id = ?", upload.ID).
		Where("uma.upload_file_id = ?", fileID).
		Scan(ctx)
	if isNoRows(err) {
		return nil, nil, ErrMatchNotFound
	}
	if err != nil {
		return nil, nil, errors.WithStack(err)
	}
	// Once its Book is being added, a match changes nothing, or changes it
	// partway through.
	if !upload.Reviewing {
		return nil, nil, ErrNotInReview
	}
	if err := fn(ctx, upload, row); err != nil {
		return nil, nil, err
	}
	return upload, row, nil
}

// matchOf answers with a File's match as it now is.
func (s *Service) matchOf(ctx context.Context, upload *models.Upload, row *models.UploadMatch) (UploadMatchResponse, error) {
	f := &models.UploadFile{ID: row.UploadFileID}
	if err := s.db.NewSelect().Model(f).WherePK().Scan(ctx); err != nil {
		return UploadMatchResponse{}, errors.WithStack(err)
	}
	bookID := 0
	if f.UploadBookID != nil {
		bookID = *f.UploadBookID
	}
	s.publish(upload)
	return matchResponse(row, bookID)
}

// SaveMatch keeps what the user chose for a File's match: the result they
// picked, their review as they left it, whether they took it, and whether
// they skipped it.
func (s *Service) SaveMatch(ctx context.Context, user *models.User, fileID int, payload SaveMatchPayload) (UploadMatchResponse, error) {
	unskipped := false
	upload, row, err := s.withMatch(ctx, user, payload.UploadID, fileID, func(ctx context.Context, current *models.Upload, row *models.UploadMatch) error {
		row.Picked = nil
		if len(payload.Picked) > 0 && string(payload.Picked) != "null" {
			var picked plugins.EnrichSearchResult
			if err := json.Unmarshal(payload.Picked, &picked); err != nil {
				return errcodes.ValidationError("The picked result isn't one a search gives.")
			}
			row.Picked = payload.Picked
		}
		row.Draft = nil
		if len(payload.Draft) > 0 && string(payload.Draft) != "null" {
			row.Draft = payload.Draft
		}
		columns := []string{"picked", "draft", "reviewed", "skipped", "updated_at"}
		if payload.Search != nil {
			var results plugins.PluginSearchResponse
			if err := json.Unmarshal(payload.Results, &results); err != nil {
				return errcodes.ValidationError("The results aren't ones a search gives.")
			}
			identifiers, err := json.Marshal(nonNil(payload.Search.Identifiers))
			if err != nil {
				return errors.WithStack(err)
			}
			row.Query, row.Author, row.Identifiers = payload.Search.Query, nilIfEmpty(payload.Search.Author), identifiers
			row.Status, row.Results, row.Error = models.UploadMatchStatusFound, payload.Results, nil
			columns = append(columns, "query", "author", "identifiers", "status", "results", "error")
		}
		row.Reviewed, row.Skipped, row.UpdatedAt = payload.Reviewed, payload.Skipped, s.now()
		if !current.MatchesSkipped || payload.Skipped {
			_, err := s.db.NewUpdate().Model(row).Column(columns...).WherePK().Exec(ctx)
			return errors.WithStack(err)
		}
		// Taking one match while every match is skipped takes only that one:
		// the others are skipped on their own instead.
		unskipped = true
		return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if _, err := tx.NewUpdate().Model(row).Column(columns...).WherePK().Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
			_, err := tx.NewUpdate().Model((*models.UploadMatch)(nil)).
				Set("skipped = ?", true).
				Set("updated_at = ?", row.UpdatedAt).
				Where("upload_id = ?", current.ID).
				Where("upload_file_id != ?", row.UploadFileID).
				Exec(ctx)
			if err != nil {
				return errors.WithStack(err)
			}
			current.MatchesSkipped = false
			if _, err := tx.NewUpdate().Model(current).Column("matches_skipped").WherePK().Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
			return s.touch(ctx, tx, current, true)
		})
	})
	if err != nil {
		return UploadMatchResponse{}, err
	}
	if unskipped {
		s.publish(upload)
	}
	return s.matchOf(ctx, upload, row)
}

// SkipMatches skips every match of an Upload, so each File keeps its own
// metadata, or with skipped false, takes them again, each as the user left
// it.
func (s *Service) SkipMatches(ctx context.Context, user *models.User, payload SkipMatchesPayload) (UploadResponse, error) {
	if err := identifyDenied(user); err != nil {
		return UploadResponse{}, err
	}
	return s.change(ctx, user, payload.ChangePayload, func(ctx context.Context, tx bun.Tx, upload *models.Upload) error {
		// Adding reads it for each Book, so it can't change partway.
		if !upload.Reviewing {
			return ErrNotInReview
		}
		if upload.MatchesSkipped == payload.Skipped {
			return errUnchanged
		}
		upload.MatchesSkipped = payload.Skipped
		_, err := tx.NewUpdate().Model(upload).Column("matches_skipped").WherePK().Exec(ctx)
		return errors.WithStack(err)
	})
}

// SearchMatch searches again for a File's match, as the user asked, and
// answers with what it found. The match keeps what it had until the user
// applies one of the results (SaveMatch).
func (s *Service) SearchMatch(ctx context.Context, user *models.User, fileID int, payload SearchMatchPayload) (*plugins.PluginSearchResponse, error) {
	var (
		library int
		file    *models.File
	)
	_, _, err := s.withMatch(ctx, user, payload.UploadID, fileID, func(ctx context.Context, upload *models.Upload, row *models.UploadMatch) error {
		library = row.LibraryID
		var err error
		file, err = s.searchedFile(ctx, upload, row.UploadFileID)
		return err
	})
	if err != nil {
		return nil, err
	}
	// Searched without the lock, which a slow plugin would hold up.
	results, err := s.importer.SearchUpload(ctx, library, plugins.IdentifySearch{
		Query:       payload.Query,
		Author:      payload.Author,
		Identifiers: payload.Identifiers,
	}, file)
	if err != nil {
		return nil, err
	}
	return results, nil
}

// startSearching searches for an Upload's matches waiting to be searched
// for, in the background, unless that's running already. Callers hold the
// Upload's lock, which the runner takes to stop.
func (s *Service) startSearching(uploadID int) {
	if _, running := s.searching.LoadOrStore(uploadID, true); running {
		return
	}
	s.background(func(ctx context.Context) { s.runSearches(ctx, uploadID) })
}

// runSearches searches for an Upload's matches a few at a time until none
// is waiting.
func (s *Service) runSearches(ctx context.Context, uploadID int) {
	log := logger.FromContext(ctx)
	inFlight := map[int]bool{}
	// A search whose results couldn't be kept leaves its match searching,
	// which looking again would only search for again.
	writeFailed := false
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, searchesAtOnce)
	for {
		slots <- struct{}{}
		unlock := s.lock(uploadID)
		mu.Lock()
		var row models.UploadMatch
		q := s.db.NewSelect().Model(&row).
			Where("uma.upload_id = ?", uploadID).
			Where("uma.status = ?", models.UploadMatchStatusSearching).
			Order("uma.id").
			Limit(1)
		if len(inFlight) > 0 {
			ids := make([]int, 0, len(inFlight))
			for id := range inFlight {
				ids = append(ids, id)
			}
			q = q.Where("uma.id NOT IN (?)", bun.List(ids))
		}
		err := q.Scan(ctx)
		var file *models.File
		if err == nil {
			upload := &models.Upload{ID: uploadID}
			if err = s.db.NewSelect().Model(upload).WherePK().Scan(ctx); err == nil {
				file, err = s.searchedFile(ctx, upload, row.UploadFileID)
			}
		}
		if err != nil {
			mu.Unlock()
			unlock()
			<-slots
			if !isNoRows(err) && ctx.Err() == nil {
				log.Err(err).Error("failed to find the next upload match to search for")
			}
			// Waits for the searches running. A change the user made
			// meanwhile may have left more to do, which found this runner
			// still running, so it looks again before it stops.
			wg.Wait()
			unlock = s.lock(uploadID)
			mu.Lock()
			failed := writeFailed
			mu.Unlock()
			if isNoRows(err) && ctx.Err() == nil && !failed {
				more, existsErr := s.db.NewSelect().Model((*models.UploadMatch)(nil)).
					Where("upload_id = ?", uploadID).
					Where("status = ?", models.UploadMatchStatusSearching).
					Exists(ctx)
				if existsErr == nil && more {
					unlock()
					continue
				}
			}
			s.searching.Delete(uploadID)
			unlock()
			return
		}
		inFlight[row.ID] = true
		mu.Unlock()
		unlock()

		wg.Add(1)
		go func(row models.UploadMatch, file *models.File) {
			defer wg.Done()
			defer func() { <-slots }()
			searchedFor := row.Query
			columns := []string{"status", "results", "error", "updated_at"}
			var results *plugins.PluginSearchResponse
			var searchErr error
			if searchedFor == "" {
				searchErr = s.fillFirstSearch(ctx, uploadID, &row, file)
				columns = append(columns, "query", "author", "identifiers")
			}
			if searchErr == nil {
				search := plugins.IdentifySearch{Query: row.Query}
				if row.Author != nil {
					search.Author = *row.Author
				}
				_ = json.Unmarshal(row.Identifiers, &search.Identifiers)
				results, searchErr = s.importer.SearchUpload(ctx, row.LibraryID, search, file)
			}
			if ctx.Err() != nil {
				// Shisho is stopping. The next start searches again.
				return
			}
			if searchErr != nil {
				log.Err(searchErr).Warn("failed to search for an uploaded file's match", logger.Data{"upload_file_id": row.UploadFileID})
			}
			if s.afterSearch != nil {
				s.afterSearch()
			}
			unlock := s.lock(uploadID)
			kept := false
			if err := setResults(&row, results, searchErr); err == nil {
				row.UpdatedAt = s.now()
				// Only what this search was for: the user may have searched
				// again, or moved its Book to another Library, meanwhile.
				_, err = s.db.NewUpdate().Model(&row).
					Column(columns...).
					WherePK().
					Where("status = ?", models.UploadMatchStatusSearching).
					Where("library_id = ?", row.LibraryID).
					Where("query = ?", searchedFor).
					Exec(ctx)
				if err != nil && ctx.Err() == nil {
					log.Err(err).Error("failed to keep an uploaded file's match")
				}
				kept = err == nil
			}
			mu.Lock()
			if !kept {
				writeFailed = true
			}
			delete(inFlight, row.ID)
			mu.Unlock()
			unlock()
			s.publishID(ctx, uploadID)
		}(row, file)
	}
}

// setResults keeps on row what a search found, or why it failed.
func setResults(row *models.UploadMatch, results *plugins.PluginSearchResponse, searchErr error) error {
	if searchErr != nil {
		row.Status, row.Results = models.UploadMatchStatusFailed, nil
		row.Error = ptr("The search failed. Try again.")
		return nil
	}
	encoded, err := json.Marshal(results)
	if err != nil {
		return errors.WithStack(err)
	}
	row.Status, row.Results, row.Error = models.UploadMatchStatusFound, encoded, nil
	return nil
}

// searchedFile is the File a match is searched for with, as the plugins
// see it: the held file, or an audiobook's held Tracks in play order,
// with the hints a File in a library gives.
func (s *Service) searchedFile(ctx context.Context, upload *models.Upload, fileID int) (*models.File, error) {
	r, err := s.loadReview(ctx, s.db, upload)
	if err != nil {
		return nil, err
	}
	var f *models.UploadFile
	for _, candidate := range r.files {
		if candidate.ID == fileID {
			f = candidate
		}
	}
	if f == nil {
		return nil, ErrFileNotFound
	}
	held := func(f *models.UploadFile) string {
		if f.ConvertedStorageID != nil {
			return s.convertedPath(*f.ConvertedStorageID)
		}
		return s.heldPath(f)
	}
	file := &models.File{ID: -f.ID, FileType: mainType(f), FileRole: models.FileRoleMain, Filepath: held(f), FilesizeBytes: f.Size}
	if f.ConvertedSize != nil {
		file.FilesizeBytes = *f.ConvertedSize
	}
	if f.DurationSeconds != nil {
		file.AudiobookDurationSeconds = f.DurationSeconds
	}
	if f.UploadAudiobookID != nil {
		if a := r.audiobook(*f.UploadAudiobookID); a != nil {
			var total float64
			for i, t := range r.tracks(a) {
				file.Tracks = append(file.Tracks, &models.FileTrack{Filepath: held(t), SortOrder: i + 1})
				if t.DurationSeconds != nil {
					total += *t.DurationSeconds
				}
			}
			if total > 0 {
				file.AudiobookDurationSeconds = &total
			}
		}
	}
	return file, nil
}

// takeMatches keeps the matches the user takes, to be applied as their
// Books are added. One not taken is applied to nothing, so its File keeps
// its own metadata.
func (s *Service) takeMatches(ctx context.Context, tx bun.Tx, upload *models.Upload, taken []TakenMatch) error {
	if _, err := tx.NewUpdate().Model((*models.UploadMatch)(nil)).
		Set("payload = NULL").
		Where("upload_id = ?", upload.ID).
		Exec(ctx); err != nil {
		return errors.WithStack(err)
	}
	if len(taken) == 0 {
		return nil
	}
	rows, err := uploadMatches(ctx, tx, upload.ID)
	if err != nil {
		return err
	}
	for _, m := range taken {
		row := rows[m.FileID]
		if row == nil {
			return ErrMatchNotFound
		}
		if row.Skipped || upload.MatchesSkipped {
			continue
		}
		if err := s.importer.ValidateUploadMatch(applyPayload(m, 0, 0)); err != nil {
			return err
		}
		encoded, err := json.Marshal(m)
		if err != nil {
			return errors.WithStack(err)
		}
		row.Payload, row.UpdatedAt = encoded, s.now()
		if _, err := tx.NewUpdate().Model(row).Column("payload", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
	}
	return nil
}

// applyPayload is a taken match as Identify's apply takes it, for a File
// of a Book.
func applyPayload(m TakenMatch, bookID, fileID int) *plugins.PluginApplyPayload {
	p := &plugins.PluginApplyPayload{
		BookID:      bookID,
		Fields:      m.Fields,
		FileName:    m.FileName,
		Sources:     m.Sources,
		PluginScope: m.PluginScope,
		PluginID:    m.PluginID,
	}
	if fileID != 0 {
		p.FileID = &fileID
	}
	return p
}

// matchOutcome is what came of a File's match once its Book was added.
type matchOutcome struct {
	state       string
	pluginScope *string
	pluginID    *string
	pluginName  *string
	confidence  *float64
	err         *string
}

// applyMatches applies the matches the user took for the Files of a Book
// just added, the one that sets the Book's fields first, and returns what
// came of each File's match by the library File's id. One that fails to
// apply leaves the File as it came, and the Book stays added. allSkipped
// is whether the user skipped every match.
func (s *Service) applyMatches(ctx context.Context, user *models.User, files []*models.UploadFile, bookID int, coverAspectRatio string, allSkipped bool) (map[int]matchOutcome, error) {
	ids := make([]int, 0, len(files))
	byID := map[int]*models.UploadFile{}
	for _, f := range files {
		ids = append(ids, f.ID)
		byID[f.ID] = f
	}
	var rows []*models.UploadMatch
	if err := s.db.NewSelect().Model(&rows).Where("uma.upload_file_id IN (?)", bun.List(ids)).Scan(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	slices.SortStableFunc(rows, func(a, b *models.UploadMatch) int {
		return byDetails(*a, *b, byID, coverAspectRatio)
	})
	out := map[int]matchOutcome{}
	for _, row := range rows {
		f := byID[row.UploadFileID]
		if f == nil || f.FileID == nil {
			continue
		}
		o := matchOutcome{state: models.UploadMetadataStateSkipped}
		var results plugins.PluginSearchResponse
		if len(row.Results) > 0 {
			if err := json.Unmarshal(row.Results, &results); err != nil {
				return nil, errors.WithStack(err)
			}
		}
		skipped := row.Skipped || allSkipped
		switch {
		case skipped:
		case row.Status == models.UploadMatchStatusFailed:
			o.state, o.err = models.UploadMetadataStateFailed, row.Error
		case row.Status == models.UploadMatchStatusFound && len(results.Results) == 0 && len(results.Errors) > 0:
			// Found nothing because a plugin failed, said as Automatic says
			// it.
			failure := results.Errors[0].PluginName + " failed: " + results.Errors[0].Message
			o.state, o.err = models.UploadMetadataStateFailed, &failure
		case row.Status == models.UploadMatchStatusFound && len(results.Results) == 0:
			o.state = models.UploadMetadataStateNoMatch
		}
		if len(row.Payload) > 0 && !skipped && canIdentify(user) {
			var taken TakenMatch
			if err := json.Unmarshal(row.Payload, &taken); err != nil {
				return nil, errors.WithStack(err)
			}
			o.state = models.UploadMetadataStateAccepted
			o.pluginScope, o.pluginID = &taken.PluginScope, &taken.PluginID
			for _, r := range results.Results {
				if r.PluginScope == taken.PluginScope && r.PluginID == taken.PluginID {
					name := r.PluginName
					o.pluginName, o.confidence = &name, r.Confidence
					break
				}
			}
			warnings, err := s.importer.ApplyUploadMatch(ctx, *applyPayload(taken, bookID, *f.FileID))
			switch {
			case err != nil:
				if ctx.Err() != nil {
					return nil, errors.WithStack(ctx.Err())
				}
				logger.FromContext(ctx).Err(err).Error("failed to apply an uploaded file's match", logger.Data{"file_id": *f.FileID})
				o.state, o.err = models.UploadMetadataStateFailed, ptr("Shisho couldn't apply this file's match. The server log says why.")
			case len(warnings) > 0:
				o.err = &warnings[0]
			}
		}
		out[*f.FileID] = o
	}
	return out, nil
}
