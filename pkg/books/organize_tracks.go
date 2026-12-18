package books

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// pathClaimedByOtherFileOrTrack returns a fileutils Claimed check for
// organizing the Tracks of fileID: a path is claimed when another File's row
// or another File's Track holds it, since Track paths are unique in a
// library like File paths.
func (svc *Service) pathClaimedByOtherFileOrTrack(ctx context.Context, libraryID, fileID int) func(string) bool {
	fileClaimed := svc.FilepathClaimedByOtherFile(ctx, libraryID, fileID)
	return func(path string) bool {
		if fileClaimed(path) {
			return true
		}
		claimed, err := svc.db.NewSelect().
			Model((*models.FileTrack)(nil)).
			Where("ft.library_id = ?", libraryID).
			Where("ft.filepath = ?", path).
			Where("ft.file_id != ?", fileID).
			Exists(ctx)
		if err != nil {
			logger.FromContext(ctx).Warn("failed to check whether a path is a Track's", logger.Data{"path": path, "error": err.Error()})
			return false
		}
		return claimed
	}
}

// OrganizeTrackFile puts the Tracks of an audiobook File of several Tracks
// directly in dir, named `Title {Narrator} - NN.ext` in play order (ADR
// 0035), and records their paths. opts gives the File's title, narrators,
// and File Type; its Claimed is set here. That flattens disc folders, and
// those the move leaves empty are removed. The File's cover and per-file
// Sidecar follow its first Track, and so does the Sidecar of a Book keyed
// by the File when includeBookSidecar is set.
//
// Disk and database agree whatever fails: a Track that can't move puts the
// others back, and a failed write puts every Track back. A File of one
// Track or none is left alone; the single-file organize paths name it.
func (svc *Service) OrganizeTrackFile(ctx context.Context, file *models.File, dir string, opts fileutils.OrganizedNameOptions, includeBookSidecar bool) error {
	// The stored Tracks, not file's copy, which a scan may have loaded
	// before a regroup changed them.
	var tracks []*models.FileTrack
	if err := svc.db.NewSelect().Model(&tracks).Where("ft.file_id = ?", file.ID).Order("ft.sort_order ASC").Scan(ctx); err != nil {
		return errors.WithStack(err)
	}
	file.Tracks = tracks
	if len(tracks) < 2 {
		return nil
	}
	from := models.TrackPaths(tracks)
	opts.Claimed = svc.pathClaimedByOtherFileOrTrack(ctx, file.LibraryID, file.ID)
	to := fileutils.PlanOrganizedTrackPaths(from, dir, opts)
	if slices.Equal(from, to) {
		return nil
	}

	undo, err := fileutils.MoveTracks(from, to, includeBookSidecar)
	if err != nil {
		return errors.Wrapf(err, "move the Tracks of file %d", file.ID)
	}
	if err := svc.recordOrganizedTrackPaths(ctx, file, tracks, to); err != nil {
		data := logger.Data{"file_id": file.ID, "error": err.Error()}
		if undoErr := undo(); undoErr != nil {
			data["undo_error"] = undoErr.Error()
			logger.FromContext(ctx).Error("failed to record organized Track paths and to move the Tracks back; the Tracks are at their new paths but the database has the old ones", data)
		} else {
			logger.FromContext(ctx).Error("failed to record organized Track paths, moved the Tracks back", data)
		}
		return err
	}
	logger.FromContext(ctx).Info("organized audiobook Tracks", logger.Data{"file_id": file.ID, "dir": dir, "tracks": len(to)})

	removeEmptiedDiscFolders(from, dir)
	return nil
}

// removeEmptiedDiscFolders removes the disc folders Tracks moved out of,
// when nothing but Shisho's own files and junk is left in them.
func removeEmptiedDiscFolders(from []string, dir string) {
	seen := map[string]bool{}
	for _, p := range from {
		d := filepath.Dir(p)
		if d == dir || seen[d] {
			continue
		}
		seen[d] = true
		if models.IsDiscFolder(filepath.Base(d), filepath.Base(filepath.Dir(d))) {
			_, _ = fileutils.CleanupEmptyDirectory(d, fileutils.DirectoryCleanupPatterns()...)
		}
	}
}

// recordOrganizedTrackPaths records, in one transaction, that a File's
// Tracks (in play order) moved to paths: each Track row, the File's path
// and cover filename, which follow its first Track, the path of a Book keyed
// by the File, and the converter records of every moved Track. Track rows
// keep their ids, which the stream URL of an open player names. On success
// file's Tracks, path, and cover filename are updated in memory too.
func (svc *Service) recordOrganizedTrackPaths(ctx context.Context, file *models.File, tracks []*models.FileTrack, paths []string) error {
	now := time.Now()
	oldFirst := tracks[0].Filepath
	var newCover *string
	if file.CoverImageFilename != nil && *file.CoverImageFilename != "" && oldFirst != paths[0] {
		cover := fileutils.ComputeNewCoverFilename(*file.CoverImageFilename, paths[0])
		newCover = &cover
	}
	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		// Take the write lock before updateTrackPathsTx reads, as
		// ApplyAudioRegroup does.
		if _, err := tx.NewUpdate().Model((*models.File)(nil)).
			Set("chapter_source = chapter_source").
			Where("id = ?", file.ID).
			Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		if err := updateTrackPathsTx(ctx, tx, tracks, paths, now); err != nil {
			return err
		}
		// The File's updated_at moves even when only later Tracks did, so a
		// Split or Combine planned from the old paths is refused as stale.
		q := tx.NewUpdate().Model((*models.File)(nil)).
			Set("filepath = ?, updated_at = ?", paths[0], now).
			Where("id = ?", file.ID)
		if newCover != nil {
			q = q.Set("cover_image_filename = ?", *newCover)
		}
		if _, err := q.Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		if oldFirst == paths[0] {
			return nil
		}
		_, err := tx.NewUpdate().Model((*models.Book)(nil)).
			Set("filepath = ?, updated_at = ?", paths[0], now).
			Where("id = ? AND filepath = ?", file.BookID, oldFirst).
			Exec(ctx)
		return errors.WithStack(err)
	})
	if err != nil {
		return errors.WithStack(err)
	}
	for i, t := range tracks {
		t.Filepath = paths[i]
	}
	file.Filepath = paths[0]
	file.UpdatedAt = now
	if newCover != nil {
		file.CoverImageFilename = newCover
	}
	return nil
}

// updateTrackPathsTx records that Tracks (in play order) moved to paths,
// with the converter records of each, keeping each row's id. Moved rows and
// records step aside first, so Tracks that trade paths never meet. Tracks
// that are no longer their File's, as after a Split or Combine since they
// were read, are refused as stale, and the caller puts the files back. The
// rows' in-memory paths are left for the caller to update.
func updateTrackPathsTx(ctx context.Context, tx bun.Tx, tracks []*models.FileTrack, paths []string, now time.Time) error {
	if err := checkTracksCurrentTx(ctx, tx, tracks); err != nil {
		return err
	}
	aside := func(t *models.FileTrack) string { return "\x00organizing:" + strconv.Itoa(t.ID) }
	for i, t := range tracks {
		if t.Filepath == paths[i] {
			continue
		}
		if _, err := tx.NewUpdate().Model((*models.FileTrack)(nil)).
			Set("filepath = ?", aside(t)).
			Where("id = ?", t.ID).
			Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		if err := moveConversionPaths(ctx, tx, t.Filepath, aside(t)); err != nil {
			return err
		}
	}
	for i, t := range tracks {
		if t.Filepath == paths[i] {
			continue
		}
		if _, err := tx.NewUpdate().Model((*models.FileTrack)(nil)).
			Set("filepath = ?, updated_at = ?", paths[i], now).
			Where("id = ?", t.ID).
			Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		if err := moveConversionPaths(ctx, tx, aside(t), paths[i]); err != nil {
			return err
		}
	}
	return nil
}

// checkTracksCurrentTx refuses Tracks that are no longer, in that order
// and at those paths, all of their File's.
func checkTracksCurrentTx(ctx context.Context, tx bun.Tx, tracks []*models.FileTrack) error {
	if len(tracks) == 0 {
		return nil
	}
	var current []*models.FileTrack
	if err := tx.NewSelect().Model(&current).
		Column("id", "filepath").
		Where("file_id = ?", tracks[0].FileID).
		Order("sort_order ASC").
		Scan(ctx); err != nil {
		return errors.WithStack(err)
	}
	if len(current) != len(tracks) {
		return ErrStaleAudioRegroup
	}
	for i, t := range tracks {
		if current[i].ID != t.ID || current[i].Filepath != t.Filepath {
			return ErrStaleAudioRegroup
		}
	}
	return nil
}
