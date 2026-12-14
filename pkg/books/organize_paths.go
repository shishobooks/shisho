package books

import (
	"context"
	"os"
	"time"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/sidecar"
	"github.com/uptrace/bun"
)

// Organizing moves a file on disk and then records its new path, so a failed
// write would leave the database pointing at a path with nothing there. The
// next scan would treat the file as missing and delete its Book, then find the
// moved file and import it again with its metadata gone. Two guards keep disk
// and database in step: a destination another files row claims counts as
// taken (fileutils.OrganizedNameOptions.Claimed), and RecordOrganizedFilepath
// moves the file back when the write fails anyway.

// FilepathClaimedByOtherFile returns a fileutils Claimed check for organizing
// the file fileID: a path is claimed when another files row in the library
// holds it. A row left behind by a deleted Book can hold a path with nothing
// on disk, and files (filepath, library_id) is unique, so moving a file there
// would make recording its new path fail.
func (svc *Service) FilepathClaimedByOtherFile(ctx context.Context, libraryID, fileID int) func(string) bool {
	return func(path string) bool {
		claimed, err := svc.db.NewSelect().
			Model((*models.File)(nil)).
			Where("library_id = ?", libraryID).
			Where("filepath = ?", path).
			Where("id != ?", fileID).
			Exists(ctx)
		if err != nil {
			// Fall back to the disk check. A move onto a claimed path then
			// fails to record and is undone.
			logger.FromContext(ctx).Warn("failed to check whether a path is claimed", logger.Data{"path": path, "error": err.Error()})
			return false
		}
		return claimed
	}
}

// folderClaimedByOtherBook returns a fileutils Claimed check for renaming the
// folder of bookID: a folder is claimed when a files row of another Book in
// the library sits inside it. LIKE cannot use the filepath index and ignores
// ASCII case, so the check scans the library's files and can count a folder
// that differs only in case as claimed. Both are acceptable for a check that
// runs only when a folder rename's target is free on disk, and whose worst
// outcome is a numbered suffix.
func (svc *Service) folderClaimedByOtherBook(ctx context.Context, libraryID, bookID int) func(string) bool {
	return func(path string) bool {
		descendants := escapeLikePattern(path) + escapeLikePattern(string(os.PathSeparator)) + "%"
		claimed, err := svc.db.NewSelect().
			Model((*models.File)(nil)).
			Where("library_id = ?", libraryID).
			Where("book_id != ?", bookID).
			Where("filepath = ? OR filepath LIKE ? ESCAPE '\\'", path, descendants).
			Exists(ctx)
		if err != nil {
			logger.FromContext(ctx).Warn("failed to check whether a folder is claimed", logger.Data{"path": path, "error": err.Error()})
			return false
		}
		return claimed
	}
}

// RecordOrganizedFilepath records that organizing moved file from oldPath to
// newPath on disk, along with its cover filename, which follows the file's
// name, and the path of its Book when the Book is keyed by the file, whose
// book sidecar then moves too. If the write fails, the file and the covers
// and sidecars that moved with it go back to oldPath so disk and database
// agree, and the write error is returned. includeBookSidecar must match the move: see
// fileutils.UndoOrganizedMove. On success file's in-memory path, cover
// filename, and updated_at are updated too.
func (svc *Service) RecordOrganizedFilepath(ctx context.Context, file *models.File, oldPath, newPath string, includeBookSidecar bool) error {
	now := time.Now()
	var newCover *string
	if file.CoverImageFilename != nil {
		cover := fileutils.ComputeNewCoverFilename(*file.CoverImageFilename, newPath)
		newCover = &cover
	}

	var bookFollowed bool
	err := svc.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		q := tx.NewUpdate().
			Model((*models.File)(nil)).
			Set("filepath = ?, updated_at = ?", newPath, now).
			Where("id = ?", file.ID)
		if newCover != nil {
			q = q.Set("cover_image_filename = ?", *newCover)
		}
		if _, err := q.Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		// An audiobook File's Track at the old path follows it.
		if _, err := tx.NewUpdate().
			Model((*models.FileTrack)(nil)).
			Set("filepath = ?, updated_at = ?", newPath, now).
			Where("file_id = ? AND filepath = ?", file.ID, oldPath).
			Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		// A Book keyed by its file follows the file.
		res, err := tx.NewUpdate().
			Model((*models.Book)(nil)).
			Set("filepath = ?, updated_at = ?", newPath, now).
			Where("id = ? AND filepath = ?", file.BookID, oldPath).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return errors.WithStack(err)
		}
		bookFollowed = n > 0
		return moveConversionPaths(ctx, tx, oldPath, newPath)
	})
	if err != nil {
		log := logger.FromContext(ctx)
		data := logger.Data{
			"file_id":  file.ID,
			"old_path": oldPath,
			"new_path": newPath,
			"error":    err.Error(),
		}
		if undoErr := fileutils.UndoOrganizedMove(oldPath, newPath, includeBookSidecar); undoErr != nil {
			data["undo_error"] = undoErr.Error()
			log.Error("failed to update file path in database and to move the file back; the file is at new_path but the database has old_path", data)
		} else {
			log.Error("failed to update file path in database, moved the file back", data)
		}
		return err
	}

	// A move that left book sidecars alone still carries the sidecar of a
	// Book keyed by the file, which sits beside the file under its basename.
	if bookFollowed && !includeBookSidecar {
		oldSidecar, newSidecar := sidecar.BookSidecarPath(oldPath), sidecar.BookSidecarPath(newPath)
		if _, err := os.Stat(newSidecar); os.IsNotExist(err) {
			if err := os.Rename(oldSidecar, newSidecar); err != nil && !os.IsNotExist(err) {
				logger.FromContext(ctx).Warn("failed to move book sidecar with its file", logger.Data{
					"old_path": oldSidecar,
					"new_path": newSidecar,
					"error":    err.Error(),
				})
			}
		}
	}

	file.Filepath = newPath
	file.CoverImageFilename = newCover
	file.UpdatedAt = now
	for _, t := range file.Tracks {
		if t.Filepath == oldPath {
			t.Filepath = newPath
		}
	}
	return nil
}

// moveConversionPaths points the input converter conversion records at a file
// Shisho moved, as source or output, so a converter doesn't take the moved
// file for a new one. A record of the same plugin left at newPath by a file
// that is gone gives way to the one that moved there.
func moveConversionPaths(ctx context.Context, tx bun.Tx, oldPath, newPath string) error {
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM plugin_conversions
		WHERE source_path = ? AND EXISTS (
			SELECT 1 FROM plugin_conversions moved
			WHERE moved.scope = plugin_conversions.scope
				AND moved.plugin_id = plugin_conversions.plugin_id
				AND moved.source_path = ?)`, newPath, oldPath); err != nil {
		return errors.WithStack(err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE plugin_conversions SET source_path = ? WHERE source_path = ?`, newPath, oldPath); err != nil {
		return errors.WithStack(err)
	}
	_, err := tx.ExecContext(ctx, `UPDATE plugin_conversions SET output_path = ? WHERE output_path = ?`, newPath, oldPath)
	return errors.WithStack(err)
}

// moveConversionFolder is moveConversionPaths for every path inside a folder
// Shisho renamed. The ranges match the paths inside a folder, as
// underFolder's does.
func moveConversionFolder(ctx context.Context, tx bun.Tx, oldFolder, newFolder string) error {
	oldLo, oldHi := oldFolder+string(os.PathSeparator), oldFolder+string(os.PathSeparator+1)
	newLo, newHi := newFolder+string(os.PathSeparator), newFolder+string(os.PathSeparator+1)
	if _, err := tx.ExecContext(ctx, `
		DELETE FROM plugin_conversions
		WHERE source_path >= ? AND source_path < ? AND EXISTS (
			SELECT 1 FROM plugin_conversions moved
			WHERE moved.scope = plugin_conversions.scope
				AND moved.plugin_id = plugin_conversions.plugin_id
				AND moved.source_path = ? || substr(plugin_conversions.source_path, length(?) + 1))`,
		newLo, newHi, oldFolder, newFolder); err != nil {
		return errors.WithStack(err)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE plugin_conversions SET source_path = ? || substr(source_path, length(?) + 1) WHERE source_path >= ? AND source_path < ?`,
		newFolder, oldFolder, oldLo, oldHi); err != nil {
		return errors.WithStack(err)
	}
	_, err := tx.ExecContext(ctx,
		`UPDATE plugin_conversions SET output_path = ? || substr(output_path, length(?) + 1) WHERE output_path >= ? AND output_path < ?`,
		newFolder, oldFolder, oldLo, oldHi)
	return errors.WithStack(err)
}
