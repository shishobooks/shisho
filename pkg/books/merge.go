package books

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/shishobooks/shisho/pkg/sidecar"
	"github.com/shishobooks/shisho/pkg/sortname"
	"github.com/uptrace/bun"
)

// MoveFilesOptions contains the parameters for moving files between books.
type MoveFilesOptions struct {
	FileIDs      []int // IDs of files to move
	TargetBookID *int  // Target book ID (nil to create a new book)
	LibraryID    int   // Library ID for validation
}

// MoveFilesResult contains the result of a move files operation.
type MoveFilesResult struct {
	TargetBook        *models.Book // The target book (with relations loaded)
	FilesMoved        int          // Number of files successfully moved
	SourceBookDeleted bool         // True if any source book was deleted
	DeletedBookIDs    []int        // IDs of books that were deleted
	NewBookCreated    bool         // True if a new book was created
}

// fileMove tracks a file move operation for rollback purposes.
type fileMove struct {
	fileID         int
	oldPath        string
	newPath        string
	oldDir         string // Source directory for cleanup
	oldBookID      int
	newBookID      int
	fileMoved      bool   // True if the physical file was moved
	dbUpdated      bool   // True if the database was updated
	createdDirRoot string // Topmost ancestor dir we created via MkdirAll, or "" if none
	// undoTracks puts back the Tracks of a File of several Tracks that
	// moved, which fileMoved and newPath don't cover.
	undoTracks func() error
	// trackFromPaths are where the Tracks were, whose emptied disc folders
	// go.
	trackFromPaths []string
}

// MoveFilesToBook returns these for a request it cannot carry out, which the
// handlers render as a 422. Any other error is a server fault.
var (
	ErrNoFilesToMove     = errors.New("no files specified to move")
	ErrFilesNotInLibrary = errors.New("some files not found or not in the specified library")
	ErrNothingToSplit    = errors.New("these are all of the book's files, so there is nothing to split into a new book")
)

// MoveFilesToBook moves files from their current books to a target book.
// If TargetBookID is nil, a new book is created from the first file.
// This method handles physical file relocation when the library has OrganizeFileStructure enabled.
func (svc *Service) MoveFilesToBook(ctx context.Context, opts MoveFilesOptions) (*MoveFilesResult, error) {
	log := logger.FromContext(ctx)

	if len(opts.FileIDs) == 0 {
		return nil, ErrNoFilesToMove
	}

	result := &MoveFilesResult{
		DeletedBookIDs: []int{},
	}

	// Fetch all files to validate they exist and are in the specified library
	var files []*models.File
	err := svc.db.NewSelect().
		Model(&files).
		Relation("Tracks", orderTracks).
		Relation("Narrators", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("n.sort_order ASC")
		}).
		Relation("Narrators.Person").
		Where("f.id IN (?)", bun.List(opts.FileIDs)).
		Where("f.library_id = ?", opts.LibraryID).
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if len(files) != len(opts.FileIDs) {
		return nil, ErrFilesNotInLibrary
	}

	// Fetch library to check OrganizeFileStructure
	var library models.Library
	err = svc.db.NewSelect().
		Model(&library).
		Relation("LibraryPaths").
		Where("l.id = ?", opts.LibraryID).
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	// A book keyed by a file that is leaving takes another of its files as
	// its key, so the key stays one of its own files and a new book can take
	// the leaving file's path.
	leaving := make([]*models.File, 0, len(files))
	for _, file := range files {
		if opts.TargetBookID == nil || file.BookID != *opts.TargetBookID {
			leaving = append(leaving, file)
		}
	}
	if err := rekeyBooksAwayFromFiles(ctx, svc.db, leaving); err != nil {
		return nil, errors.Wrap(err, "failed to rekey source books")
	}

	// Get or create target book
	var targetBook *models.Book
	// madeFrom is the File a new Book was made from.
	var madeFrom *models.File
	if opts.TargetBookID != nil {
		// Fetch existing target book
		targetBook, err = svc.RetrieveBook(ctx, RetrieveBookOptions{
			ID:        opts.TargetBookID,
			LibraryID: &opts.LibraryID,
		})
		if err != nil {
			return nil, errors.Wrap(err, "failed to retrieve target book")
		}
	} else {
		// Create a new book from the first selected file that can take a key
		// (a file whose own book has no other file to be keyed by cannot),
		// using its name as the title and its source book's metadata.
		movingIDs := make([]int, len(files))
		for i, file := range files {
			movingIDs[i] = file.ID
		}
		err = ErrNothingToSplit
		for _, file := range filesInRequestOrder(files, opts.FileIDs) {
			targetBook, err = svc.createBookFromFile(ctx, file, file.BookID, movingIDs, &library)
			if !errors.Is(err, ErrNothingToSplit) {
				madeFrom = file
				break
			}
		}
		if err != nil {
			return nil, errors.Wrap(err, "failed to create new book")
		}
		result.NewBookCreated = true
		log.Info("created new book for file move", logger.Data{
			"book_id":    targetBook.ID,
			"book_title": targetBook.Title,
		})
	}

	// Track source books to check for cleanup later (ID -> filepath)
	sourceBookPaths := make(map[int]string)
	for _, file := range files {
		if file.BookID != targetBook.ID {
			sourceBookPaths[file.BookID] = "" // Will be populated below
		}
	}

	// Fetch source book filepaths for sidecar cleanup
	if len(sourceBookPaths) > 0 {
		sourceIDs := make([]int, 0, len(sourceBookPaths))
		for id := range sourceBookPaths {
			sourceIDs = append(sourceIDs, id)
		}
		var sourceBooks []*models.Book
		err = svc.db.NewSelect().
			Model(&sourceBooks).
			Where("id IN (?)", bun.List(sourceIDs)).
			Scan(ctx)
		if err != nil {
			log.Warn("failed to fetch source book paths for cleanup", logger.Data{"error": err.Error()})
		} else {
			for _, sb := range sourceBooks {
				sourceBookPaths[sb.ID] = sb.Filepath
			}
		}
	}

	// A File of several Tracks moves into the target's folder with
	// organized Track names. Where they go is decided before the
	// transaction, since checking which paths are claimed reads the
	// database.
	trackPlans := map[int][]string{}
	if library.OrganizeFileStructure {
		// Files moving together never plan the same destination.
		reserved := map[string]bool{}
		for _, file := range files {
			if file.BookID == targetBook.ID || !file.IsMultiTrack() {
				continue
			}
			narrators := make([]string, 0, len(file.Narrators))
			for _, n := range file.Narrators {
				if n.Person != nil {
					narrators = append(narrators, n.Person.Name)
				}
			}
			claimed := svc.pathClaimedByOtherFileOrTrack(ctx, file.LibraryID, file.ID)
			plan := fileutils.PlanOrganizedTrackPaths(models.TrackPaths(file.Tracks), moveTargetDir(targetBook), fileutils.OrganizedNameOptions{
				Title:         file.ResolveTitle(targetBook.Title),
				NarratorNames: narrators,
				FileType:      file.FileType,
				Claimed:       func(path string) bool { return reserved[path] || claimed(path) },
			})
			for _, p := range plan {
				reserved[p] = true
			}
			trackPlans[file.ID] = plan
		}
	}

	// Track file moves for potential rollback
	var moves []fileMove

	// Process each file
	err = svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		now := time.Now()

		for _, file := range files {
			// Skip if already on the target book
			if file.BookID == targetBook.ID {
				continue
			}

			move := fileMove{
				fileID:    file.ID,
				oldPath:   file.Filepath,
				oldBookID: file.BookID,
				newBookID: targetBook.ID,
			}

			var trackFrom []string
			trackTo, movesTracks := trackPlans[file.ID]
			if movesTracks {
				trackFrom = models.TrackPaths(file.Tracks)
				undo, err := fileutils.MoveTracks(trackFrom, trackTo, false)
				if err != nil {
					failures := svc.rollbackFileMoves(ctx, moves)
					baseErr := errors.Wrapf(err, "failed to move the Tracks of file %d", file.ID)
					return wrapErrorWithRollbackFailures(baseErr, failures)
				}
				move.undoTracks = undo
				move.oldDir = fileutils.AudioBookDir(trackFrom[0], libraryRootPaths(&library))
				move.newPath = trackTo[0]
				file.Filepath = trackTo[0]
				if file.CoverImageFilename != nil && *file.CoverImageFilename != "" {
					newCoverPath := fileutils.ComputeNewCoverFilename(*file.CoverImageFilename, trackTo[0])
					file.CoverImageFilename = &newCoverPath
				}
			}

			// Handle physical file move if organize is enabled. A File of
			// several Tracks moved above.
			if library.OrganizeFileStructure && !file.IsMultiTrack() {
				newPath := filepath.Join(moveTargetDir(targetBook), filepath.Base(file.Filepath))
				// Generate unique path if a file already exists at the destination
				newPath = fileutils.GenerateUniqueFilepathIfExists(newPath)

				if newPath != file.Filepath {
					// Ensure the destination directory exists. targetBook.Filepath
					// may be a synthetic organized-folder path that hasn't been
					// created on disk yet (e.g. the target book was root-level and
					// organize hasn't run). moveFile below uses os.Rename and will
					// fail if the parent dir is missing. Track the topmost dir we
					// create so rollback can clean it up if the move fails.
					createdRoot := fileutils.FirstMissingDir(filepath.Dir(newPath))
					if err := os.MkdirAll(filepath.Dir(newPath), 0755); err != nil {
						failures := svc.rollbackFileMoves(ctx, moves)
						baseErr := errors.Wrapf(err, "failed to create destination dir for file %d", file.ID)
						return wrapErrorWithRollbackFailures(baseErr, failures)
					}
					move.createdDirRoot = createdRoot
					// Move file along with associated files (covers, sidecars)
					_, err := fileutils.MoveFileWithAssociatedFiles(file.Filepath, newPath)
					if err != nil {
						// Clean up the dir chain we just created — the move
						// failed, so the tree is empty.
						if move.createdDirRoot != "" {
							_ = os.RemoveAll(move.createdDirRoot)
						}
						// Rollback any previous moves
						failures := svc.rollbackFileMoves(ctx, moves)
						baseErr := errors.Wrapf(err, "failed to move file %d to %s", file.ID, newPath)
						return wrapErrorWithRollbackFailures(baseErr, failures)
					}
					move.newPath = newPath
					move.fileMoved = true
					move.oldDir = filepath.Dir(file.Filepath)
					file.Filepath = newPath

					// Update cover path if it exists
					if file.CoverImageFilename != nil && *file.CoverImageFilename != "" {
						newCoverPath := fileutils.ComputeNewCoverFilename(*file.CoverImageFilename, newPath)
						file.CoverImageFilename = &newCoverPath
					}
				}
			}

			// Update database record
			file.BookID = targetBook.ID
			file.UpdatedAt = now

			columns := []string{"book_id", "updated_at"}
			if move.fileMoved || move.undoTracks != nil {
				columns = append(columns, "filepath")
				// Also update cover path if file has one (it was computed above)
				if file.CoverImageFilename != nil {
					columns = append(columns, "cover_image_filename")
				}
			}

			_, err := tx.NewUpdate().
				Model(file).
				Column(columns...).
				WherePK().
				Exec(ctx)
			if err == nil && move.fileMoved {
				err = moveConversionPaths(ctx, tx, move.oldPath, move.newPath)
			}
			if err == nil && move.undoTracks != nil {
				err = updateTrackPathsTx(ctx, tx, file.Tracks, trackTo, now)
			}
			if err == nil && move.fileMoved {
				// A File of one Track keeps its Track at its path.
				_, err = tx.NewUpdate().
					Model((*models.FileTrack)(nil)).
					Set("filepath = ?, updated_at = ?", move.newPath, now).
					Where("file_id = ? AND filepath = ?", file.ID, move.oldPath).
					Exec(ctx)
				err = errors.WithStack(err)
			}
			if err != nil {
				var allFailures []rollbackFailure
				if move.undoTracks != nil {
					if rbErr := move.undoTracks(); rbErr != nil {
						log.Error("failed to put Tracks back", logger.Data{"file_id": file.ID, "error": rbErr.Error()})
						allFailures = append(allFailures, rollbackFailure{fileID: file.ID, oldPath: trackFrom[0], newPath: trackTo[0], err: rbErr})
					}
				}
				// Rollback physical file move for this file
				if move.fileMoved {
					if rbErr := fileutils.MoveFile(move.newPath, move.oldPath); rbErr != nil {
						log.Error("failed to rollback file move", logger.Data{
							"file_id":  file.ID,
							"old_path": move.oldPath,
							"new_path": move.newPath,
							"error":    rbErr.Error(),
						})
						allFailures = append(allFailures, rollbackFailure{
							fileID:  file.ID,
							oldPath: move.oldPath,
							newPath: move.newPath,
							err:     rbErr,
						})
					} else if move.createdDirRoot != "" {
						// File is back at its original location; the dir chain
						// we created is now empty.
						_ = os.RemoveAll(move.createdDirRoot)
					}
				}
				// Rollback any previous moves
				failures := svc.rollbackFileMoves(ctx, moves)
				allFailures = append(allFailures, failures...)
				baseErr := errors.Wrapf(err, "failed to update file %d", file.ID)
				return wrapErrorWithRollbackFailures(baseErr, allFailures)
			}
			if move.undoTracks != nil {
				for i, t := range file.Tracks {
					t.Filepath = trackTo[i]
				}
				move.trackFromPaths = trackFrom
			}
			move.dbUpdated = true
			moves = append(moves, move)
			result.FilesMoved++

			log.Debug("moved file to book", logger.Data{
				"file_id":      file.ID,
				"from_book_id": move.oldBookID,
				"to_book_id":   targetBook.ID,
				"file_moved":   move.fileMoved,
			})
		}

		// A new Book takes its details from the File it was made from,
		// which names it, though an older File may move in with it. The
		// triggers on files gave the role to the first File to arrive.
		if madeFrom != nil {
			if err := setMetadataFile(ctx, tx, targetBook.ID, madeFrom.ID); err != nil {
				failures := svc.rollbackFileMoves(ctx, moves)
				return wrapErrorWithRollbackFailures(err, failures)
			}
		}

		// Update target book's updated_at timestamp
		_, err := tx.NewUpdate().
			Model(targetBook).
			Set("updated_at = ?", now).
			WherePK().
			Exec(ctx)
		if err != nil {
			failures := svc.rollbackFileMoves(ctx, moves)
			baseErr := errors.Wrap(err, "failed to update target book timestamp")
			return wrapErrorWithRollbackFailures(baseErr, failures)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	// Check and delete empty source books (in a separate transaction for safety)
	// Using a transaction with FOR UPDATE to prevent race conditions
	// Also track which books were deleted so we can remove their sidecars
	deletedBookPaths := make(map[int]string)
	err = svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		// Sources go in id order, so when several carry reading data the
		// target's fallbacks come from the same one every time.
		sourceIDs := make([]int, 0, len(sourceBookPaths))
		for id := range sourceBookPaths {
			sourceIDs = append(sourceIDs, id)
		}
		sort.Ints(sourceIDs)
		for _, sourceBookID := range sourceIDs {
			bookPath := sourceBookPaths[sourceBookID]
			// Lock the book row and count files atomically
			var count int64
			count, err = tx.NewSelect().
				Model((*models.File)(nil)).
				Where("book_id = ?", sourceBookID).
				Count(ctx)
			if err != nil {
				log.Error("failed to count files for source book", logger.Data{
					"book_id": sourceBookID,
					"error":   err.Error(),
				})
				continue
			}

			if count == 0 {
				// The source's reading data moves to the target before
				// the delete cascades it away. A savepoint keeps the move
				// and the delete together: if either fails, the source
				// stays with its reading data and the other sources go on.
				if err = deleteSourceKeepingReading(ctx, tx, sourceBookID, targetBook.ID); err != nil {
					log.Error("failed to delete empty source book", logger.Data{
						"book_id": sourceBookID,
						"error":   err.Error(),
					})
					continue
				}
				result.DeletedBookIDs = append(result.DeletedBookIDs, sourceBookID)
				result.SourceBookDeleted = true
				deletedBookPaths[sourceBookID] = bookPath
				log.Info("deleted empty source book", logger.Data{
					"book_id": sourceBookID,
				})
			}
		}
		return nil
	})
	if err != nil {
		log.Error("failed to cleanup empty source books", logger.Data{"error": err.Error()})
		// Don't fail the whole operation if cleanup fails, just log it
	}

	// Remove book sidecars for deleted books (best effort)
	for bookID, bookPath := range deletedBookPaths {
		if bookPath == "" {
			continue
		}
		sidecarPath := sidecar.BookSidecarPath(bookPath)
		if err := os.Remove(sidecarPath); err != nil && !os.IsNotExist(err) {
			log.Warn("failed to remove book sidecar", logger.Data{
				"book_id":      bookID,
				"sidecar_path": sidecarPath,
				"error":        err.Error(),
			})
		} else if err == nil {
			log.Debug("removed book sidecar", logger.Data{
				"book_id":      bookID,
				"sidecar_path": sidecarPath,
			})
		}
	}

	// Clean up empty source directories (best effort, don't fail operation)
	if library.OrganizeFileStructure {
		for _, move := range moves {
			if len(move.trackFromPaths) > 0 {
				removeEmptiedDiscFolders(move.trackFromPaths, filepath.Dir(move.newPath))
			}
		}
		// Collect unique source directories to clean up
		dirsToClean := make(map[string]bool)
		for _, move := range moves {
			if move.oldDir != "" {
				dirsToClean[move.oldDir] = true
			}
		}

		// Clean up each directory and its empty parents up to the library
		// path it is under (also removing ignored files like .DS_Store). A
		// directory under no library path gets only itself cleaned.
		for dir := range dirsToClean {
			stopAt := ""
			for _, lp := range library.LibraryPaths {
				if fileutils.IsWithin(dir, lp.Filepath) {
					stopAt = lp.Filepath
					break
				}
			}
			var err error
			if stopAt != "" {
				err = fileutils.CleanupEmptyParentDirectories(dir, stopAt, fileutils.JunkFilePatterns()...)
			} else {
				_, err = fileutils.CleanupEmptyDirectory(dir, fileutils.JunkFilePatterns()...)
			}
			if err != nil {
				log.Warn("failed to cleanup empty source directory", logger.Data{
					"directory": dir,
					"error":     err.Error(),
				})
			}
		}
	}

	// Recompute reviewed state for all affected books — files moved between books
	// may change completeness because the new book has different relations.
	for sourceBookID := range sourceBookPaths {
		svc.RecomputeReviewedForBook(ctx, sourceBookID)
	}
	svc.RecomputeReviewedForBook(ctx, targetBook.ID)

	// Reload target book with all relations
	result.TargetBook, err = svc.RetrieveBook(ctx, RetrieveBookOptions{
		ID: &targetBook.ID,
	})
	if err != nil {
		return nil, errors.Wrap(err, "failed to reload target book")
	}

	return result, nil
}

// setMetadataFile records fileID as the File that supplies bookID's details
// (books.metadata_file_id), when it is a main File of the Book. Triggers on
// files keep the record current otherwise; this is for a File that takes
// the role although it didn't arrive first.
func setMetadataFile(ctx context.Context, tx bun.Tx, bookID, fileID int) error {
	_, err := tx.NewUpdate().Model((*models.Book)(nil)).
		Set("metadata_file_id = ?", fileID).
		Where("b.id = ?", bookID).
		Where("EXISTS (SELECT 1 FROM files AS f WHERE f.id = ? AND f.book_id = ? AND f.file_role = ?)", fileID, bookID, models.FileRoleMain).
		Exec(ctx)
	return errors.Wrap(err, "failed to record the File that supplies the book's details")
}

// deleteSourceKeepingReading moves sourceBookID's reading data to
// targetBookID and deletes the source, both or neither.
func deleteSourceKeepingReading(ctx context.Context, tx bun.Tx, sourceBookID, targetBookID int) error {
	if _, err := tx.ExecContext(ctx, "SAVEPOINT delete_source_book"); err != nil {
		return errors.WithStack(err)
	}
	err := reading.MergeBooks(ctx, tx, sourceBookID, targetBookID)
	if err == nil {
		_, err = tx.NewDelete().
			Model((*models.Book)(nil)).
			Where("id = ?", sourceBookID).
			Exec(ctx)
		err = errors.WithStack(err)
	}
	if err != nil {
		if _, rbErr := tx.ExecContext(ctx, "ROLLBACK TO delete_source_book"); rbErr != nil {
			return errors.Wrap(rbErr, err.Error())
		}
		_, relErr := tx.ExecContext(ctx, "RELEASE delete_source_book")
		if relErr != nil {
			return errors.Wrap(relErr, err.Error())
		}
		return err
	}
	_, err = tx.ExecContext(ctx, "RELEASE delete_source_book")
	return errors.WithStack(err)
}

// filesInRequestOrder returns files in the order their ids were requested.
func filesInRequestOrder(files []*models.File, ids []int) []*models.File {
	byID := make(map[int]*models.File, len(files))
	for _, f := range files {
		byID[f.ID] = f
	}
	ordered := make([]*models.File, 0, len(files))
	for _, id := range ids {
		if f, ok := byID[id]; ok {
			ordered = append(ordered, f)
			delete(byID, id)
		}
	}
	return ordered
}

// createBookFromFile creates a new book based on a file.
// The title is derived from the file's metadata name if available, otherwise from the filename on disk.
// All other metadata (authors, series, genres, tags, description, etc.) is copied from the source book.
// When OrganizeFileStructure is enabled:
//   - Creates a new directory using the [Author] Title format in the library path
//
// When OrganizeFileStructure is disabled:
//   - Uses the file's current directory, or the file's own path when that
//     directory is a library root, already belongs to a book, or holds files
//     that are not moving
func (svc *Service) createBookFromFile(ctx context.Context, file *models.File, sourceBookID int, movingIDs []int, library *models.Library) (*models.Book, error) {
	now := time.Now()

	// Fetch source book with all metadata
	var sourceBook models.Book
	err := svc.db.NewSelect().
		Model(&sourceBook).
		Where("id = ?", sourceBookID).
		Scan(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to fetch source book")
	}

	// Fetch authors from source book early - we need them for folder naming
	var sourceAuthors []*models.Author
	err = svc.db.NewSelect().
		Model(&sourceAuthors).
		Relation("Person").
		Where("book_id = ?", sourceBookID).
		Order("sort_order ASC").
		Scan(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to fetch source book authors")
	}

	// Derive title from file's metadata name, falling back to filename on
	// disk. The title keeps the name's source, so a name the user set stays
	// manual and a later scan cannot replace it with the embedded title.
	var title string
	var titleSource string
	if file.HasName() {
		title = *file.Name
		titleSource = models.DataSourceFileMetadata
		if file.NameSource != nil && *file.NameSource != "" {
			titleSource = *file.NameSource
		}
	} else {
		filename := filepath.Base(file.Filepath)
		title = strings.TrimSuffix(filename, models.FileExtensionForPath(filename))
		titleSource = models.DataSourceFilepath
	}

	// The sort title follows the title's source, as when a scan creates a
	// Book, except that it is derived rather than set by hand: a manual title
	// leaves it regenerable, as the edit handler does.
	sortTitleSource := titleSource
	if sortTitleSource == models.DataSourceManual {
		sortTitleSource = models.DataSourceFilepath
	}

	// Determine book directory
	var bookDir string
	if library.OrganizeFileStructure {
		// Generate organized folder name: [Author] Title
		var authorNames []string
		for _, author := range sourceAuthors {
			if author.Person != nil && author.Person.Name != "" {
				authorNames = append(authorNames, author.Person.Name)
			}
		}

		folderName := fileutils.GenerateOrganizedFolderName(fileutils.OrganizedNameOptions{
			AuthorNames: authorNames,
			Title:       title,
			FileType:    file.FileType,
		})

		// Use the first library path as the parent directory
		if len(library.LibraryPaths) == 0 {
			return nil, errors.New("library has no paths configured")
		}
		parentDir := library.LibraryPaths[0].Filepath
		bookDir = filepath.Join(parentDir, folderName)

		// Ensure the directory is unique
		baseBookDir := bookDir
		for i := 1; i <= 100; i++ {
			// Check if this directory is already used by another book
			count, err := svc.db.NewSelect().
				Model((*models.Book)(nil)).
				Where("filepath = ? AND library_id = ?", bookDir, library.ID).
				Count(ctx)
			if err != nil {
				return nil, errors.Wrap(err, "failed to check for existing book")
			}
			if count == 0 {
				break
			}
			bookDir = fmt.Sprintf("%s_%d", baseBookDir, i)
			if i == 100 {
				return nil, errors.New("could not generate a unique directory for the new book after 100 attempts")
			}
		}

		// Create the new directory since files will be moved here
		if err := os.MkdirAll(bookDir, 0755); err != nil {
			return nil, errors.Wrap(err, "failed to create directory for new book")
		}
	} else {
		// The file stays where it is, so the book takes the file's directory
		// when that is free: not a library root, not another book's key, and
		// holding no file that stays behind. Otherwise the book is keyed by
		// the file itself, as a root-level single-file book is.
		bookDir = filepath.Dir(file.Filepath)
		useDir := !isLibraryRoot(bookDir, library.LibraryPaths)
		if useDir {
			taken, err := svc.db.NewSelect().
				Model((*models.Book)(nil)).
				Where("filepath = ? AND library_id = ?", bookDir, library.ID).
				Exists(ctx)
			if err != nil {
				return nil, errors.Wrap(err, "failed to check for existing book")
			}
			useDir = !taken
		}
		if useDir {
			descendants := escapeLikePattern(bookDir) + escapeLikePattern(string(os.PathSeparator)) + "%"
			shared, err := svc.db.NewSelect().
				Model((*models.File)(nil)).
				Where("library_id = ?", library.ID).
				Where("id NOT IN (?)", bun.List(movingIDs)).
				Where("filepath LIKE ? ESCAPE '\\'", descendants).
				Exists(ctx)
			if err != nil {
				return nil, errors.Wrap(err, "failed to check for other files in the directory")
			}
			useDir = !shared
		}
		if !useDir {
			bookDir = file.Filepath
			taken, err := svc.db.NewSelect().
				Model((*models.Book)(nil)).
				Where("filepath = ? AND library_id = ?", bookDir, library.ID).
				Exists(ctx)
			if err != nil {
				return nil, errors.Wrap(err, "failed to check for existing book")
			}
			if taken {
				// Only the file's own book can hold its path, and only when
				// the book has no other file to be keyed by.
				return nil, ErrNothingToSplit
			}
		}
	}

	// Create new book with title and all other metadata from source book
	book := &models.Book{
		LibraryID:         library.ID,
		Filepath:          bookDir,
		Title:             title,
		TitleSource:       titleSource,
		SortTitle:         sortname.ForTitle(title),
		SortTitleSource:   sortTitleSource,
		Subtitle:          sourceBook.Subtitle,
		SubtitleSource:    sourceBook.SubtitleSource,
		Description:       sourceBook.Description,
		DescriptionSource: sourceBook.DescriptionSource,
		AuthorSource:      sourceBook.AuthorSource,
		SeriesSource:      sourceBook.SeriesSource,
		GenreSource:       sourceBook.GenreSource,
		TagSource:         sourceBook.TagSource,
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	_, err = svc.db.NewInsert().
		Model(book).
		Returning("*").
		Exec(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	// Copy authors from source book (already fetched earlier for folder naming)
	if len(sourceAuthors) > 0 {
		newAuthors := make([]*models.Author, len(sourceAuthors))
		for i, author := range sourceAuthors {
			newAuthors[i] = &models.Author{
				BookID:    book.ID,
				PersonID:  author.PersonID,
				SortOrder: author.SortOrder,
				Role:      author.Role,
			}
		}

		_, err = svc.db.NewInsert().
			Model(&newAuthors).
			Exec(ctx)
		if err != nil {
			return nil, errors.Wrap(err, "failed to copy authors to new book")
		}
	}

	// Copy series associations from source book
	var sourceSeries []*models.BookSeries
	err = svc.db.NewSelect().
		Model(&sourceSeries).
		Where("book_id = ?", sourceBookID).
		Order("sort_order ASC").
		Scan(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to fetch source book series")
	}

	if len(sourceSeries) > 0 {
		newSeries := make([]*models.BookSeries, len(sourceSeries))
		for i, bs := range sourceSeries {
			newSeries[i] = &models.BookSeries{
				BookID:           book.ID,
				SeriesID:         bs.SeriesID,
				SeriesNumber:     bs.SeriesNumber,
				SeriesNumberEnd:  bs.SeriesNumberEnd,
				SeriesNumberUnit: bs.SeriesNumberUnit,
				SortOrder:        bs.SortOrder,
			}
		}

		_, err = svc.db.NewInsert().
			Model(&newSeries).
			Exec(ctx)
		if err != nil {
			return nil, errors.Wrap(err, "failed to copy series to new book")
		}
	}

	// Copy genres from source book
	var sourceGenres []*models.BookGenre
	err = svc.db.NewSelect().
		Model(&sourceGenres).
		Where("book_id = ?", sourceBookID).
		Scan(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to fetch source book genres")
	}

	if len(sourceGenres) > 0 {
		newGenres := make([]*models.BookGenre, len(sourceGenres))
		for i, bg := range sourceGenres {
			newGenres[i] = &models.BookGenre{
				BookID:  book.ID,
				GenreID: bg.GenreID,
			}
		}

		_, err = svc.db.NewInsert().
			Model(&newGenres).
			Exec(ctx)
		if err != nil {
			return nil, errors.Wrap(err, "failed to copy genres to new book")
		}
	}

	// Copy tags from source book
	var sourceTags []*models.BookTag
	err = svc.db.NewSelect().
		Model(&sourceTags).
		Where("book_id = ?", sourceBookID).
		Scan(ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to fetch source book tags")
	}

	if len(sourceTags) > 0 {
		newTags := make([]*models.BookTag, len(sourceTags))
		for i, bt := range sourceTags {
			newTags[i] = &models.BookTag{
				BookID: book.ID,
				TagID:  bt.TagID,
			}
		}

		_, err = svc.db.NewInsert().
			Model(&newTags).
			Exec(ctx)
		if err != nil {
			return nil, errors.Wrap(err, "failed to copy tags to new book")
		}
	}

	return book, nil
}

// rollbackFileMoves attempts to undo physical file moves. Returns a list of
// files that could not be rolled back for error reporting.
func (svc *Service) rollbackFileMoves(ctx context.Context, moves []fileMove) []rollbackFailure {
	log := logger.FromContext(ctx)
	var failures []rollbackFailure

	for i := len(moves) - 1; i >= 0; i-- {
		move := moves[i]
		if move.undoTracks != nil {
			if err := move.undoTracks(); err != nil {
				log.Error("failed to put Tracks back during error recovery", logger.Data{"file_id": move.fileID, "error": err.Error()})
				failures = append(failures, rollbackFailure{fileID: move.fileID, oldPath: move.oldPath, newPath: move.newPath, err: err})
			}
			continue
		}
		if move.fileMoved {
			err := fileutils.MoveFile(move.newPath, move.oldPath)
			if err != nil {
				log.Error("failed to rollback file move during error recovery", logger.Data{
					"file_id":  move.fileID,
					"old_path": move.oldPath,
					"new_path": move.newPath,
					"error":    err.Error(),
				})
				failures = append(failures, rollbackFailure{
					fileID:  move.fileID,
					oldPath: move.oldPath,
					newPath: move.newPath,
					err:     err,
				})
				continue
			}
			if move.createdDirRoot != "" {
				// File is back at its original location; the dir chain we
				// created is now empty.
				_ = os.RemoveAll(move.createdDirRoot)
			}
		}
	}
	return failures
}

// rollbackFailure tracks a file that could not be rolled back.
type rollbackFailure struct {
	fileID  int
	oldPath string
	newPath string
	err     error
}

// wrapErrorWithRollbackFailures adds rollback failure details to an error message.
func wrapErrorWithRollbackFailures(err error, failures []rollbackFailure) error {
	if len(failures) == 0 {
		return err
	}
	var sb strings.Builder
	sb.WriteString(err.Error())
	sb.WriteString(". WARNING: Some files could not be restored to their original location and require manual intervention:")
	for _, f := range failures {
		fmt.Fprintf(&sb, " [file %d: %s -> %s (%v)]", f.fileID, f.newPath, f.oldPath, f.err)
	}
	return errors.New(sb.String())
}

// moveTargetDir is the folder Files moving to book go in: its own, or the
// folder of the file a Book keyed by one of its files is keyed by.
func moveTargetDir(book *models.Book) string {
	for _, f := range book.Files {
		if f.Filepath == book.Filepath {
			return filepath.Dir(book.Filepath)
		}
	}
	return book.Filepath
}

// libraryRootPaths returns a library's root paths.
func libraryRootPaths(library *models.Library) []string {
	roots := make([]string, len(library.LibraryPaths))
	for i, lp := range library.LibraryPaths {
		roots[i] = lp.Filepath
	}
	return roots
}
