package uploads

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/cbzpages"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/pdfpages"
)

// A preview is the Book adding one of an Upload's Books would make, worked
// out before it's added, as when Identify runs on it (ADR 0040). It's read
// as adding reads it: the same files in the same order, at the paths adding
// would place them, named and parsed as the import names and parses them.
// Nothing is written, so what adding works out by doing, as an organizing
// Library's renames, isn't in it.

// PreviewRequest is what adding a Book would import, for the Importer to
// read as the import would.
type PreviewRequest struct {
	LibraryID int
	// TargetBookID is the library's Book the files join, 0 for a new Book.
	TargetBookID int
	// Files are the Book's Files to be, in the order they're imported.
	Files []PreviewFile
	// ReadFolderAs is the name the Book's folder would have had when it's
	// numbered, which a title is read from, as ImportOptions.ReadFolderAs.
	ReadFolderAs string
}

// PreviewFile is one File adding a Book would make, or the Tracks it would
// add to a library's File.
type PreviewFile struct {
	// ID is the File's id in the preview: the negative of the id of the
	// Upload's file it's made of, or of an audiobook's first Track.
	ID         int
	Supplement bool
	// Tracks are the files it's made of: one, or an audiobook's Tracks in
	// the order they play.
	Tracks []PreviewTrack
	// JoinFileID is the library's File the Tracks are added to, 0 when
	// they make a File of their own.
	JoinFileID int
}

// PreviewTrack is one file held for an Upload and where adding its Book
// would place it.
type PreviewTrack struct {
	// ID is the negative of the Upload file's id.
	ID int
	// Held is the file to read: the one held, or what it was converted to.
	Held string
	// Path is where adding the Book would place it.
	Path string
	// UpdatedAt is when the held file last changed, as when it was
	// converted again, which keys the preview File's cover and pages.
	UpdatedAt time.Time
}

// pendingFile reports whether a file is still arriving, being checked, or
// converting, which a preview waits for.
func pendingFile(f *models.UploadFile) bool {
	switch f.Status {
	case models.UploadFileStatusWaiting, models.UploadFileStatusChecking, models.UploadFileStatusConverting:
		return true
	}
	return false
}

// Preview is the Book adding a Book in the review would make, as GET
// /books/:id would return it once added: a new Book with id 0, or the
// library's Book it joins with the files added and what adding them would
// change. Each File not yet in a library has the negative of the id of the
// Upload's file it's made of, or of an audiobook's first Track, which the
// Upload's cover and page routes take.
func (s *Service) Preview(ctx context.Context, user *models.User, bookID int) (*models.Book, error) {
	// Only Identify shows it, and it holds a Book the Upload joins.
	if err := identifyDenied(user); err != nil {
		return nil, err
	}
	upload, err := s.openUpload(ctx, s.db, user.ID)
	if err != nil {
		return nil, err
	}
	req, err := s.previewRequest(ctx, user, upload, bookID)
	if err != nil {
		return nil, err
	}
	book, err := s.importer.PreviewUpload(ctx, req)
	if err != nil {
		return nil, err
	}
	return book, nil
}

// previewRequest works out what adding a Book of upload would import, as
// addBook does, without placing anything.
func (s *Service) previewRequest(ctx context.Context, user *models.User, upload *models.Upload, bookID int) (PreviewRequest, error) {
	book, err := reviewBook(ctx, s.db, upload, bookID)
	if err != nil {
		return PreviewRequest{}, err
	}
	r, err := s.loadReview(ctx, s.db, upload)
	if err != nil {
		return PreviewRequest{}, err
	}
	// A file arriving in the folder at the top of one of the Book's may
	// join it once it's checked, as audiobookArriving says of Tracks.
	tops := r.arrivingTops()
	for _, f := range r.byBook[book.ID] {
		if top, _, _ := strings.Cut(f.Folder, "/"); pendingFile(f) || tops[top] {
			return PreviewRequest{}, ErrFilesPending
		}
	}
	var files []*models.UploadFile
	for _, f := range r.included(book.ID) {
		if f.Status == models.UploadFileStatusReady {
			files = append(files, f)
		}
	}
	if len(files) == 0 {
		return PreviewRequest{}, &addError{reason: "This book has no files left to add."}
	}
	mainFirst(files)

	// As adding finds it: a library's Book that's gone, or in a library
	// the user lost, makes a new Book named after the files.
	adding := *book
	var target *models.Book
	if t := r.target(book); t != nil {
		found, err := libraryBooks(ctx, s.db, []int{*t})
		if err != nil {
			return PreviewRequest{}, err
		}
		target = found[*t]
		if target != nil && target.Library == nil {
			target = nil
		}
	}
	if target == nil && (book.TargetBookID != nil || (book.Answer != nil && *book.Answer == models.UploadBookAnswerExisting)) {
		adding.TargetBookID, adding.MatchBookID, adding.Answer = nil, nil, nil
		nameAfterFiles(&adding, files)
	}
	plans, err := s.audioPlans(ctx, upload, &adding, files)
	if err != nil {
		return PreviewRequest{}, err
	}

	req := PreviewRequest{}
	var folder, aspect string
	if target != nil {
		aspect = target.Library.CoverAspectRatio
		req.LibraryID, req.TargetBookID = target.LibraryID, target.ID
		if folder, _, err = targetFolder(target); err != nil {
			return PreviewRequest{}, err
		}
		req.ReadFolderAs = numberedAs(folder, target)
	} else {
		lib, libPath, err := s.newBookDestination(ctx, user, &adding)
		if err != nil {
			return PreviewRequest{}, err
		}
		req.LibraryID, aspect = lib.ID, lib.CoverAspectRatio
		// The folder adding would make: the first free name.
		folder, req.ReadFolderAs, err = s.freeFolder(ctx, libPath.Filepath, &adding, files, func(dir string) (bool, error) {
			_, err := os.Lstat(dir)
			if os.IsNotExist(err) {
				return true, nil
			}
			return false, errors.WithStack(err)
		})
		if err != nil {
			return PreviewRequest{}, err
		}
	}

	keep, err := s.keptOriginals(ctx, files)
	if err != nil {
		return PreviewRequest{}, err
	}
	taken := map[string]bool{}
	track := func(f *models.UploadFile) (PreviewTrack, error) {
		final, _, err := s.placedPaths(ctx, f, folder, target != nil, keep[f.ID], taken)
		if err != nil {
			return PreviewTrack{}, err
		}
		return PreviewTrack{ID: -f.ID, Held: s.placements(f)[0].held, Path: final, UpdatedAt: f.UpdatedAt}, nil
	}
	ebooks, audio, supplements, audioFirst := importOrder(files, plans, metadataOrder(user, &adding, detailsOrder(aspect, detailsChoice(adding.DetailsFileID, plans))))
	// Each file's path is taken in the order adding places them, so names
	// are numbered past the same files'.
	addEbooks := func() error {
		for _, f := range ebooks {
			t, err := track(f)
			if err != nil {
				return err
			}
			req.Files = append(req.Files, PreviewFile{ID: t.ID, Tracks: []PreviewTrack{t}})
		}
		return nil
	}
	if !audioFirst {
		if err := addEbooks(); err != nil {
			return PreviewRequest{}, err
		}
	}
	for _, p := range audio {
		pf := PreviewFile{ID: -p.tracks[0].ID}
		for _, f := range p.tracks {
			t, err := track(f)
			if err != nil {
				return PreviewRequest{}, err
			}
			pf.Tracks = append(pf.Tracks, t)
		}
		req.Files = append(req.Files, pf)
	}
	if audioFirst {
		if err := addEbooks(); err != nil {
			return PreviewRequest{}, err
		}
	}
	for _, f := range supplements {
		t, err := track(f)
		if err != nil {
			return PreviewRequest{}, err
		}
		req.Files = append(req.Files, PreviewFile{ID: t.ID, Supplement: true, Tracks: []PreviewTrack{t}})
	}
	// Tracks joining a library's File go beside its own once the Book is
	// organized, which only their reading needs here.
	for _, p := range plans {
		if p.join == nil {
			continue
		}
		pf := PreviewFile{ID: -p.tracks[0].ID, JoinFileID: p.join.ID}
		for _, f := range p.tracks {
			pf.Tracks = append(pf.Tracks, PreviewTrack{
				ID:        -f.ID,
				Held:      s.placements(f)[0].held,
				Path:      filepath.Join(filepath.Dir(p.join.Filepath), placedName(f)),
				UpdatedAt: f.UpdatedAt,
			})
		}
		req.Files = append(req.Files, pf)
	}
	return req, nil
}

// FileCover is the cover adding a file of a Book in the review would give
// the File it's made of, with its mime type, nil when it would have none.
func (s *Service) FileCover(ctx context.Context, user *models.User, fileID int) ([]byte, string, error) {
	upload, err := s.openUpload(ctx, s.db, user.ID)
	if err != nil {
		return nil, "", err
	}
	f, err := uploadFile(ctx, s.db, upload, fileID)
	if err != nil {
		return nil, "", err
	}
	if pendingFile(f) {
		return nil, "", ErrFilesPending
	}
	if f.Status != models.UploadFileStatusReady || f.UploadBookID == nil {
		return nil, "", ErrFileNotFound
	}
	req, err := s.previewRequest(ctx, user, upload, *f.UploadBookID)
	if err != nil {
		return nil, "", err
	}
	for _, pf := range req.Files {
		for _, t := range pf.Tracks {
			if t.ID != -fileID {
				continue
			}
			// A supplement gets no cover, and Tracks joining a library's
			// File keep its own.
			if pf.Supplement || pf.JoinFileID != 0 {
				return nil, "", nil
			}
			return s.importer.UploadCover(ctx, req, pf.ID)
		}
	}
	// Left out of what adding the Book adds, as a copy left out.
	return nil, "", ErrFileNotFound
}

// FilePage is page page, 0-based, of a CBZ or PDF held for the user's
// Upload, with its mime type: whole, or for a PDF within size pixels when
// size isn't 0.
func (s *Service) FilePage(ctx context.Context, user *models.User, fileID, page, size int) ([]byte, string, error) {
	upload, err := s.openUpload(ctx, s.db, user.ID)
	if err != nil {
		return nil, "", err
	}
	f, err := uploadFile(ctx, s.db, upload, fileID)
	if err != nil {
		return nil, "", err
	}
	if pendingFile(f) {
		return nil, "", ErrFilesPending
	}
	if f.Status != models.UploadFileStatusReady {
		return nil, "", ErrFileNotFound
	}
	fileType := f.FileType
	if f.ConvertedStorageID != nil {
		fileType = f.ConvertedFileType
	}
	held := s.placements(f)[0].held
	// Gone, as when the Upload was discarded meanwhile, is not found, as
	// opposed to a file that can't be read.
	if _, err := os.Stat(held); err != nil {
		return nil, "", errors.WithStack(err)
	}
	switch {
	case fileType != nil && *fileType == models.FileTypeCBZ:
		return cbzpages.ReadPage(held, page)
	case fileType != nil && *fileType == models.FileTypePDF:
		data, err := pdfpages.RenderPage(held, page, s.cfg.PDFRenderDPI, s.cfg.PDFRenderQuality, size)
		return data, "image/jpeg", err
	}
	return nil, "", ErrNoPages
}
