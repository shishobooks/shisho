package books

import (
	"context"
	"database/sql"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/shishobooks/shisho/pkg/sidecar"
	"github.com/uptrace/bun"
)

// ErrStaleAudioRegroup is returned when the Files a regroup was planned
// from changed before it was stored, as when another scan regrouped them
// first. Nothing is stored; the next Scan plans again.
var ErrStaleAudioRegroup = errors.New("audiobook Files changed while their regroup was planned")

// AudioMerge is an audiobook File merged into another, whose reading record
// moves to the File it joins, shifted by where its first Track now starts
// (ADR 0035).
type AudioMerge struct {
	FileID int
	// BookID is the merged File's Book, which merges into the joined File's
	// Book when the merge leaves it no main File.
	BookID int
	// ShiftSeconds is where the merged File's first Track starts in the
	// File it joins.
	ShiftSeconds float64
	// DurationSeconds is the merged File's duration before the merge, which
	// turns its stored percentages back into times.
	DurationSeconds float64
	// UpdatedAt is when the merged File was changed last, as the regroup
	// read it with its chapters. A File changed since is a stale plan.
	UpdatedAt time.Time
}

// AudioTrackList is the Tracks one audiobook File has after a Scan regroups
// its Book's audio files, and the Files merged into it.
type AudioTrackList struct {
	FileID int
	BookID int
	// Tracks are in play order. Their FileID and SortOrder are set here.
	Tracks []*models.FileTrack
	Merges []AudioMerge
	// DurationSeconds is the File's duration before the regroup, which
	// rescales its stored percentages when Files merge into it. A File
	// whose stored duration no longer matches was changed by someone else,
	// and the regroup is refused as stale.
	DurationSeconds *float64
	// ReadDurationSeconds is the File's duration read from its Tracks, which
	// rescales its stored percentages in place of DurationSeconds when no
	// duration was stored.
	ReadDurationSeconds float64
	// UpdatedAt is when the File was changed last, as the regroup read it.
	// A File changed since, by an edit or another scan, is a stale plan.
	UpdatedAt time.Time
	// JoinedChapters replace the File's chapters, with ChapterSource as
	// their source, when ChapterSource is set: the edited chapters of the
	// Files merged into it, each shifted to where it now starts.
	JoinedChapters []mediafile.ParsedChapter
	ChapterSource  string
	// Grouping, when set, pins the File as a user's Combine does, and
	// leaves it to be read again at its next scan.
	Grouping string
	// ClearName drops the File's name, which named one part of what it now
	// holds, so its next scan gives it its embedded title.
	ClearName bool
	// Moves, when set, are where each of the File's own Tracks played and
	// plays now, as when they are reordered or new ones go in among them.
	// The File's reading record moves with them (reading.MoveAudioTracks),
	// in place of rescaling its percentages to the new duration.
	Moves []reading.AudioTrackMove
	// Removed are the File's Tracks taken out of it, as when an Upload's
	// added Tracks are taken back. Their rows go with FreedPaths, and with
	// Moves the File must hold exactly Tracks and these.
	Removed []int
}

// TrackMoves returns where each of before's Tracks plays in after, the
// same File's Tracks in their new order, matched by id. Tracks in after
// with no id, or one before doesn't hold, are new and have no move. Every
// Track of before must be in after.
func TrackMoves(before, after []*models.FileTrack) []reading.AudioTrackMove {
	afterStarts := models.TrackStarts(after)
	starts := make(map[int]float64, len(after))
	for i, t := range after {
		if t.ID != 0 {
			starts[t.ID] = afterStarts[i]
		}
	}
	moves := make([]reading.AudioTrackMove, len(before))
	for i, from := range models.TrackStarts(before) {
		moves[i] = reading.AudioTrackMove{FromSeconds: from, ToSeconds: starts[before[i].ID]}
	}
	return moves
}

// AudioRegroup is what one Book directory's regroup stores.
type AudioRegroup struct {
	LibraryID int
	Lists     []AudioTrackList
	// FreedPaths are Tracks that left their File for one not created yet
	// or vanished from disk; their rows are deleted.
	FreedPaths []string
	// ReplaceChapters writes a File's joined chapters inside the
	// transaction. pkg/chapters provides it; it can't be imported here.
	ReplaceChapters func(ctx context.Context, tx bun.Tx, fileID int, chapters []mediafile.ParsedChapter, source string) error
}

// DeletedBook is a Book a merge left with no main File, merged into the
// Book of the File its File joined.
type DeletedBook struct {
	ID       int
	Filepath string
}

// ApplyAudioRegroup stores a regroup of audiobook Files in one transaction:
// each listed File gets its Tracks, its path becomes its first Track's, and
// its size and duration their sums. Files merged into it give it their
// Bookmarks, Reading Sessions, position log and, per user, the most recent
// Reading Position, each shifted to where the merged File now starts, and
// are deleted. A merged File's Book left with no main File gives its other
// Files and its reading data to the joined File's Book and is deleted too.
//
// It does no disk IO: the caller reads the disk first (one SQLite
// connection serves the whole server), and removes the deleted Files'
// covers and Sidecars and the deleted Books' Sidecars after.
func (svc *Service) ApplyAudioRegroup(ctx context.Context, regroup AudioRegroup) ([]DeletedBook, error) {
	if len(regroup.Lists) == 0 && len(regroup.FreedPaths) == 0 {
		return nil, nil
	}
	now := time.Now()
	var deleted []DeletedBook
	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		deleted = nil
		// Take the write lock before reading, as lockChapters in
		// pkg/chapters does: SQLite refuses a transaction that read first
		// the upgrade once another connection has written. Rewriting a
		// column with its own value changes nothing and logs nothing.
		if len(regroup.Lists) > 0 {
			if _, err := tx.NewUpdate().Model((*models.File)(nil)).
				Set("chapter_source = chapter_source").
				Where("id = ?", regroup.Lists[0].FileID).
				Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
		}
		for _, list := range regroup.Lists {
			if err := checkTrackListCurrent(ctx, tx, list); err != nil {
				return err
			}
		}
		// Free the paths first, so the unique path index allows a Track to
		// move between Files below.
		if len(regroup.FreedPaths) > 0 {
			if _, err := tx.NewDelete().Model((*models.FileTrack)(nil)).
				Where("library_id = ?", regroup.LibraryID).
				Where("filepath IN (?)", bun.List(regroup.FreedPaths)).
				Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
		}
		for _, list := range regroup.Lists {
			gone, err := applyTrackList(ctx, tx, regroup, list, now)
			if err != nil {
				return err
			}
			deleted = append(deleted, gone...)
		}
		return nil
	})
	return deleted, errors.WithStack(err)
}

// checkTrackListCurrent refuses a list planned from Files that have since
// changed: any of them is gone, edited, or rescanned, or a File merging into
// it moved to another Book or stopped being a main File.
func checkTrackListCurrent(ctx context.Context, tx bun.Tx, list AudioTrackList) error {
	var current []*models.File
	ids := []int{list.FileID}
	for _, m := range list.Merges {
		ids = append(ids, m.FileID)
	}
	if err := tx.NewSelect().Model(&current).
		Column("f.id", "f.book_id", "f.file_role", "f.audiobook_duration_seconds", "f.updated_at").
		Where("f.id IN (?)", bun.List(ids)).
		Scan(ctx); err != nil {
		return errors.WithStack(err)
	}
	if len(current) != len(ids) {
		return ErrStaleAudioRegroup
	}
	merges := make(map[int]AudioMerge, len(list.Merges))
	for _, m := range list.Merges {
		merges[m.FileID] = m
	}
	changedSince := func(f *models.File, read time.Time) bool {
		return !read.IsZero() && !f.UpdatedAt.Equal(read)
	}
	if len(list.Moves) > 0 {
		// Times move by the Tracks the order was made from, so the File must
		// still have exactly those.
		var stored []int
		if err := tx.NewSelect().Model((*models.FileTrack)(nil)).Column("id").
			Where("file_id = ?", list.FileID).
			Scan(ctx, &stored); err != nil {
			return errors.WithStack(err)
		}
		listed := slices.Clone(list.Removed)
		for _, t := range list.Tracks {
			if t.ID != 0 {
				listed = append(listed, t.ID)
			}
		}
		slices.Sort(stored)
		slices.Sort(listed)
		if !slices.Equal(stored, listed) {
			return ErrStaleAudioRegroup
		}
	}
	for _, f := range current {
		if f.FileRole != models.FileRoleMain {
			return ErrStaleAudioRegroup
		}
		if f.ID == list.FileID {
			if f.BookID != list.BookID || !sameDuration(f.AudiobookDurationSeconds, list.DurationSeconds) || changedSince(f, list.UpdatedAt) {
				return ErrStaleAudioRegroup
			}
			continue
		}
		if m := merges[f.ID]; f.BookID != m.BookID || changedSince(f, m.UpdatedAt) {
			return ErrStaleAudioRegroup
		}
	}
	return nil
}

// sameSecond reports whether two modification times are the same to the
// second, as a Scan compares them.
func sameSecond(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Truncate(time.Second).Equal(b.Truncate(time.Second))
}

func sameDuration(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return math.Abs(*a-*b) < 1e-6
}

func applyTrackList(ctx context.Context, tx bun.Tx, regroup AudioRegroup, list AudioTrackList, now time.Time) ([]DeletedBook, error) {
	if len(list.Tracks) == 0 {
		return nil, errors.Errorf("file %d: a regroup must leave at least one Track", list.FileID)
	}
	ownerIDs := []int{list.FileID}
	for _, m := range list.Merges {
		ownerIDs = append(ownerIDs, m.FileID)
	}
	paths := models.TrackPaths(list.Tracks)
	keepHash, err := firstTrackStays(ctx, tx, list)
	if err != nil {
		return nil, err
	}

	// A Track whose folder moved keeps its row, and with it the id the
	// stream URL of an open player names.
	for _, t := range list.Tracks {
		if t.ID == 0 {
			continue
		}
		if _, err := tx.NewUpdate().Model((*models.FileTrack)(nil)).
			Set("filepath = ?", t.Filepath).
			Where("id = ?", t.ID).
			Where("file_id IN (?)", bun.List(ownerIDs)).
			Where("filepath != ?", t.Filepath).
			Exec(ctx); err != nil {
			return nil, errors.WithStack(err)
		}
	}

	// Drop the rows the File and the Files merged into it no longer have.
	if _, err := tx.NewDelete().Model((*models.FileTrack)(nil)).
		Where("file_id IN (?)", bun.List(ownerIDs)).
		Where("filepath NOT IN (?)", bun.List(paths)).
		Exec(ctx); err != nil {
		return nil, errors.WithStack(err)
	}

	var existing []*models.FileTrack
	if err := tx.NewSelect().Model(&existing).
		Where("library_id = ?", regroup.LibraryID).
		Where("filepath IN (?)", bun.List(paths)).
		Scan(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	byPath := make(map[string]*models.FileTrack, len(existing))
	for _, t := range existing {
		byPath[t.Filepath] = t
	}

	var size int64
	var duration float64
	for i, t := range list.Tracks {
		t.FileID = list.FileID
		t.LibraryID = regroup.LibraryID
		t.SortOrder = i + 1
		t.UpdatedAt = now
		size += t.FilesizeBytes
		duration += t.DurationSeconds
		if row, ok := byPath[t.Filepath]; ok {
			t.ID = row.ID
			t.CreatedAt = row.CreatedAt
			if _, err := tx.NewUpdate().Model(t).WherePK().
				ExcludeColumn("id", "created_at").
				Exec(ctx); err != nil {
				return nil, errors.WithStack(err)
			}
			continue
		}
		t.ID = 0
		t.CreatedAt = now
		if _, err := tx.NewInsert().Model(t).Exec(ctx); err != nil {
			return nil, errors.WithStack(err)
		}
	}

	merges := make([]reading.AudioFileMerge, len(list.Merges))
	for i, m := range list.Merges {
		merges[i] = reading.AudioFileMerge{FileID: m.FileID, ShiftSeconds: m.ShiftSeconds, DurationSeconds: m.DurationSeconds}
	}
	oldDuration := list.ReadDurationSeconds
	if list.DurationSeconds != nil && *list.DurationSeconds > 0 {
		oldDuration = *list.DurationSeconds
	}
	if len(list.Moves) > 0 {
		if err := reading.MoveAudioTracks(ctx, tx, list.FileID, oldDuration, duration, list.Moves); err != nil {
			return nil, err
		}
		// The File's own record now describes its new duration.
		oldDuration = duration
	}
	if err := reading.MergeAudioFiles(ctx, tx, list.FileID, oldDuration, duration, merges); err != nil {
		return nil, err
	}

	// The File's SHA-256 is its first Track's, so another first Track
	// clears it for the next hash job to make again.
	if !keepHash {
		if _, err := tx.NewDelete().Model((*models.FileFingerprint)(nil)).
			Where("file_id = ?", list.FileID).
			Exec(ctx); err != nil {
			return nil, errors.WithStack(err)
		}
	}

	update := tx.NewUpdate().Model((*models.File)(nil)).
		Set("filepath = ?", list.Tracks[0].Filepath).
		Set("filesize_bytes = ?", size).
		Set("audiobook_duration_seconds = ?", duration).
		Set("updated_at = ?", now).
		Where("id = ?", list.FileID)
	if list.Grouping != "" {
		update = update.Set("grouping = ?", list.Grouping).Set("file_modified_at = NULL")
	}
	if list.ClearName {
		update = update.Set("name = NULL").Set("name_source = NULL")
	}
	if _, err := update.Exec(ctx); err != nil {
		return nil, errors.WithStack(err)
	}

	if list.ChapterSource != "" && regroup.ReplaceChapters != nil {
		if err := regroup.ReplaceChapters(ctx, tx, list.FileID, list.JoinedChapters, list.ChapterSource); err != nil {
			return nil, err
		}
	} else if list.Grouping != "" {
		// A user's Combine with no edited chapters drops the File's own:
		// they cover one part, and its scan reads the whole File's.
		if err := clearChaptersTx(ctx, tx, list.FileID); err != nil {
			return nil, err
		}
	}

	return deleteMergedFiles(ctx, tx, list)
}

// firstTrackStays reports whether list keeps its File's first Track, with
// the content it had. A Track keeps its row id in the list when its folder
// moved, so a move keeps it; a size or modification time that differs from
// the row's is new content. A File with no Track rows yet is its own first
// Track, at the File's path.
func firstTrackStays(ctx context.Context, tx bun.Tx, list AudioTrackList) (bool, error) {
	var first models.FileTrack
	err := tx.NewSelect().Model(&first).Column("id", "filesize_bytes", "file_modified_at").
		Where("file_id = ?", list.FileID).
		Order("sort_order ASC").
		Limit(1).
		Scan(ctx)
	if err == nil {
		next := list.Tracks[0]
		return next.ID == first.ID && next.FilesizeBytes == first.FilesizeBytes &&
			sameSecond(next.FileModifiedAt, first.FileModifiedAt), nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, errors.WithStack(err)
	}
	var path string
	if err := tx.NewSelect().Model((*models.File)(nil)).Column("filepath").
		Where("id = ?", list.FileID).
		Scan(ctx, &path); err != nil {
		return false, errors.WithStack(err)
	}
	return path == list.Tracks[0].Filepath, nil
}

// deleteMergedFiles deletes the Files merged into list.FileID, and merges
// each Book they leave with no main File into list.BookID.
func deleteMergedFiles(ctx context.Context, tx bun.Tx, list AudioTrackList) ([]DeletedBook, error) {
	if len(list.Merges) == 0 {
		return nil, nil
	}
	ids := make([]int, 0, len(list.Merges))
	sourceBooks := []int{}
	for _, m := range list.Merges {
		ids = append(ids, m.FileID)
		if m.BookID != list.BookID && !slices.Contains(sourceBooks, m.BookID) {
			sourceBooks = append(sourceBooks, m.BookID)
		}
	}
	// When a File merged in supplied the Book's details, the combined File
	// does now. Without this, deleting it would hand them to the Book's
	// oldest main File left, which may be another format added between.
	if err := recordMetadataFile(ctx, tx, list.BookID, list.FileID, ids...); err != nil {
		return nil, err
	}
	if _, err := tx.NewDelete().Model((*models.File)(nil)).
		Where("id IN (?)", bun.List(ids)).
		Exec(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	var deleted []DeletedBook
	for _, bookID := range sourceBooks {
		book, err := mergeEmptyBookInto(ctx, tx, bookID, list.BookID)
		if err != nil {
			return nil, err
		}
		if book != nil {
			deleted = append(deleted, *book)
		}
	}
	return deleted, nil
}

// mergeEmptyBookInto merges a Book left with no main File into another: its
// remaining Files (supplements) and its reading data move over, and it is
// deleted. A Book that still has a main File stays, and nil is returned.
func mergeEmptyBookInto(ctx context.Context, tx bun.Tx, sourceBookID, targetBookID int) (*DeletedBook, error) {
	mains, err := tx.NewSelect().Model((*models.File)(nil)).
		Where("f.book_id = ?", sourceBookID).
		Where("f.file_role = ?", models.FileRoleMain).
		Count(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if mains > 0 {
		return nil, nil
	}
	var book models.Book
	if err := tx.NewSelect().Model(&book).Column("b.id", "b.filepath").Where("b.id = ?", sourceBookID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, errors.WithStack(err)
	}
	if _, err := tx.NewUpdate().Model((*models.File)(nil)).
		Set("book_id = ?", targetBookID).
		Set("updated_at = ?", time.Now()).
		Where("book_id = ?", sourceBookID).
		Exec(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	if err := deleteSourceKeepingReading(ctx, tx, sourceBookID, targetBookID); err != nil {
		return nil, err
	}
	return &DeletedBook{ID: book.ID, Filepath: book.Filepath}, nil
}

// MoveAudioFileToBook moves an audiobook File to another Book, as when a
// disc folder that was its own Book joins its parent directory's Book. The
// Book it leaves, when left with no main File, merges into the other: its
// remaining Files and reading data move over and it is deleted, which the
// returned DeletedBook reports. With takesDetails the File supplies the
// other Book's details from then on, as when the File that did merged into
// it.
func (svc *Service) MoveAudioFileToBook(ctx context.Context, fileID, fromBookID, toBookID int, takesDetails bool) (*DeletedBook, error) {
	var deleted *DeletedBook
	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		deleted = nil
		res, err := tx.NewUpdate().Model((*models.File)(nil)).
			Set("book_id = ?", toBookID).
			Set("updated_at = ?", time.Now()).
			Where("id = ?", fileID).
			Where("book_id = ?", fromBookID).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return ErrStaleAudioRegroup
		}
		if takesDetails {
			if err := recordMetadataFile(ctx, tx, toBookID, fileID); err != nil {
				return err
			}
		}
		deleted, err = mergeEmptyBookInto(ctx, tx, fromBookID, toBookID)
		return err
	})
	return deleted, errors.WithStack(err)
}

// ListTrackPaths returns the paths of every Track in a library.
func (svc *Service) ListTrackPaths(ctx context.Context, libraryID int) ([]string, error) {
	var paths []string
	err := svc.db.NewSelect().
		Model((*models.FileTrack)(nil)).
		Column("filepath").
		Where("library_id = ?", libraryID).
		Scan(ctx, &paths)
	return paths, errors.WithStack(err)
}

// ListAudioFilesUnder returns the audiobook Files whose Tracks, or own
// path, lie under dir, the Book directory a Scan regroups, with their
// Tracks and Book. The caller keeps those whose Tracks belong to dir itself.
func (svc *Service) ListAudioFilesUnder(ctx context.Context, libraryID int, dir string) ([]*models.File, error) {
	// A byte range, not substr, which counts characters: under the
	// default BINARY collation paths compare byte by byte.
	prefix := dir + string(filepath.Separator)
	end := dir + string(rune(filepath.Separator+1))
	var files []*models.File
	err := svc.db.NewSelect().
		Model(&files).
		Relation("Tracks", orderTracks).
		Relation("Book").
		Where("f.library_id = ?", libraryID).
		Where("f.file_type IN (?)", bun.List(models.AudiobookFileTypes)).
		WhereGroup(" AND ", func(q *bun.SelectQuery) *bun.SelectQuery {
			return q.
				Where("f.id IN (SELECT ft.file_id FROM file_tracks AS ft WHERE ft.library_id = ? AND ft.filepath >= ? AND ft.filepath < ?)", libraryID, prefix, end).
				WhereOr("f.filepath >= ? AND f.filepath < ?", prefix, end)
		}).
		Scan(ctx)
	return files, errors.WithStack(err)
}

// ListMultiTrackFilesWithTrackSizes returns the main audiobook Files of
// several Tracks, with their Tracks and Book, one of whose Tracks has one of
// sizes: the candidates for a File whose folder moved.
func (svc *Service) ListMultiTrackFilesWithTrackSizes(ctx context.Context, libraryID int, sizes []int64) ([]*models.File, error) {
	if len(sizes) == 0 {
		return nil, nil
	}
	var files []*models.File
	err := svc.db.NewSelect().
		Model(&files).
		Relation("Tracks", orderTracks).
		Relation("Book").
		Where("f.library_id = ?", libraryID).
		Where("f.file_role = ?", models.FileRoleMain).
		Where("f.id IN (SELECT ft.file_id FROM file_tracks AS ft WHERE ft.library_id = ? AND ft.filesize_bytes IN (?))", libraryID, bun.List(sizes)).
		Where("(SELECT COUNT(*) FROM file_tracks AS c WHERE c.file_id = f.id) > 1").
		Scan(ctx)
	return files, errors.WithStack(err)
}

// ListFilesByIDsWithTracks returns the Files of ids that still exist, with
// their Tracks.
func (svc *Service) ListFilesByIDsWithTracks(ctx context.Context, ids []int) ([]*models.File, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var files []*models.File
	err := svc.db.NewSelect().
		Model(&files).
		Relation("Tracks", orderTracks).
		Where("f.id IN (?)", bun.List(ids)).
		Scan(ctx)
	return files, errors.WithStack(err)
}

// CountMainFilesByBook returns how many main Files each of bookIDs has.
func (svc *Service) CountMainFilesByBook(ctx context.Context, bookIDs []int) (map[int]int, error) {
	counts := make(map[int]int, len(bookIDs))
	if len(bookIDs) == 0 {
		return counts, nil
	}
	var rows []struct {
		BookID int `bun:"book_id"`
		Count  int `bun:"count"`
	}
	err := svc.db.NewSelect().
		Model((*models.File)(nil)).
		ColumnExpr("f.book_id AS book_id, COUNT(*) AS count").
		Where("f.book_id IN (?)", bun.List(bookIDs)).
		Where("f.file_role = ?", models.FileRoleMain).
		Group("f.book_id").
		Scan(ctx, &rows)
	for _, r := range rows {
		counts[r.BookID] = r.Count
	}
	return counts, errors.WithStack(err)
}

// ErrTrackPathTaken is returned when a File would move to a path another
// File's Track already holds.
var ErrTrackPathTaken = errors.New("another audiobook File's Track is at that path")

// RecordFileMove records that a File found moved on disk is now at newPath,
// with its Track when it is an audiobook File of one Track, in one
// transaction. A path another File's Track holds is refused with
// ErrTrackPathTaken. The File's cover and sidecar follow it, as
// followMovedFile says, and go back if the record fails.
func (svc *Service) RecordFileMove(ctx context.Context, file *models.File, newPath string) error {
	now := time.Now()
	coverNamedElsewhere := func(dir string) bool {
		named, err := svc.CoverNamedInFolder(ctx, dir, *file.CoverImageFilename, file.ID)
		if err != nil {
			logger.FromContext(ctx).Warn("failed to check whether another file names a moved file's cover", logger.Data{"file_id": file.ID, "error": err.Error()})
		}
		return named
	}
	cover, undo := followMovedFile(ctx, file, newPath, coverNamedElsewhere)
	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewUpdate().Model((*models.File)(nil)).
			Set("filepath = ?", newPath).
			Set("cover_image_filename = ?", cover).
			Set("updated_at = ?", now).
			Where("id = ?", file.ID).
			Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		if !models.IsAudiobookFileType(file.FileType) {
			return nil
		}
		taken, err := tx.NewSelect().Model((*models.FileTrack)(nil)).
			Where("ft.library_id = ?", file.LibraryID).
			Where("ft.filepath = ?", newPath).
			Where("ft.file_id != ?", file.ID).
			Exists(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		if taken {
			return ErrTrackPathTaken
		}
		_, err = tx.NewUpdate().Model((*models.FileTrack)(nil)).
			Set("filepath = ?", newPath).
			Set("updated_at = ?", now).
			Where("file_id = ?", file.ID).
			Where("(SELECT COUNT(*) FROM file_tracks AS t2 WHERE t2.file_id = ?) = 1", file.ID).
			Exec(ctx)
		return errors.WithStack(err)
	})
	if err != nil {
		undo()
		return errors.WithStack(err)
	}
	file.Filepath = newPath
	file.CoverImageFilename = cover
	file.UpdatedAt = now
	for _, t := range file.Tracks {
		t.Filepath = newPath
	}
	svc.RecomputeReviewedForFile(ctx, file.ID)
	return nil
}

// followMovedFile moves the cover and sidecar Shisho keeps beside a File to
// sit beside newPath under the File's new name, once the File itself was
// found moved there. Left under the old name, they would be shared with, or
// handed to, a new file given that name.
//
// Nothing moves while a file is still at the old path, since then the File
// was found at a copy. Each is looked for beside the old path, or, when the
// old folder is gone, as after a folder was renamed, under the old name
// beside newPath, unless a file of the old name there keeps it. Neither
// replaces something already at its new name, which is taken as the File's
// instead, and the cover, when coverNamedElsewhere says another File in its
// folder names it, is copied rather than moved. A File moved to another
// folder whose cover didn't follow it records none: the old name there is
// not its cover.
//
// It returns the cover filename to record and an undo that reverses what it
// did (best effort; failures are logged).
func followMovedFile(ctx context.Context, file *models.File, newPath string, coverNamedElsewhere func(dir string) bool) (*string, func()) {
	log := logger.FromContext(ctx)
	oldPath := file.Filepath
	cover := file.CoverImageFilename
	var undos []func()
	undo := func() {
		for i := len(undos) - 1; i >= 0; i-- {
			undos[i]()
		}
	}
	if _, err := os.Lstat(oldPath); !errors.Is(err, fs.ErrNotExist) {
		return cover, undo
	}
	oldDir, newDir := filepath.Dir(oldPath), filepath.Dir(newPath)
	dirs := []string{oldDir}
	if _, err := os.Stat(oldDir); errors.Is(err, fs.ErrNotExist) && newDir != oldDir {
		namesake := filepath.Join(newDir, filepath.Base(oldPath))
		if _, err := os.Lstat(namesake); namesake == newPath || errors.Is(err, fs.ErrNotExist) {
			dirs = append(dirs, newDir)
		}
	}

	// follow puts what is under oldName at dst, copying it when shared says
	// its folder's other Files need it, and reports whether something is at
	// dst now.
	follow := func(oldName, dst string, shared func(dir string) bool) bool {
		if _, err := os.Lstat(dst); !errors.Is(err, fs.ErrNotExist) {
			return err == nil
		}
		for _, dir := range dirs {
			src := filepath.Join(dir, oldName)
			if _, err := os.Lstat(src); err != nil {
				continue
			}
			if shared != nil && shared(dir) {
				if err := fileutils.CopyNoReplace(src, dst); err != nil {
					log.Warn("failed to copy a moved file's cover for it", logger.Data{"from": src, "to": dst, "error": err.Error()})
					return false
				}
				copied, _ := os.Lstat(dst)
				undos = append(undos, func() {
					// Only the copy goes, not a file written over it since.
					// A file put in its place can reuse its inode number, so
					// its size and time are compared too.
					now, err := os.Lstat(dst)
					if err != nil || copied == nil || !os.SameFile(copied, now) || now.Size() != copied.Size() || !now.ModTime().Equal(copied.ModTime()) {
						return
					}
					if err := os.Remove(dst); err != nil && !errors.Is(err, fs.ErrNotExist) {
						log.Warn("failed to remove a cover copied for a file move that failed to record", logger.Data{"path": dst, "error": err.Error()})
					}
				})
				return true
			}
			if err := fileutils.MoveNoReplace(src, dst); err != nil {
				log.Warn("failed to move a moved file's cover or sidecar with it", logger.Data{"from": src, "to": dst, "error": err.Error()})
				return false
			}
			undos = append(undos, func() {
				if err := fileutils.MoveNoReplace(dst, src); err != nil {
					log.Warn("failed to move a cover or sidecar back after a file move failed to record", logger.Data{"from": dst, "to": src, "error": err.Error()})
				}
			})
			return true
		}
		return false
	}

	// A cover name holding a folder isn't one Shisho gave a File's cover.
	if name := file.CoverImageFilename; name != nil && *name != "" && filepath.Base(*name) == *name {
		newName := fileutils.ComputeNewCoverFilename(*name, newPath)
		if follow(*name, filepath.Join(newDir, newName), coverNamedElsewhere) {
			cover = &newName
		} else if newDir != oldDir {
			cover = nil
		}
	}
	follow(filepath.Base(oldPath)+sidecar.SidecarSuffix, newPath+sidecar.SidecarSuffix, nil)
	return cover, undo
}

// SetSoleTrackFilepath keeps a single-Track File's Track at the File's path
// after the File moved.
func (svc *Service) SetSoleTrackFilepath(ctx context.Context, fileID int, path string) error {
	_, err := svc.db.NewUpdate().Model((*models.FileTrack)(nil)).
		Set("filepath = ?", path).
		Set("updated_at = ?", time.Now()).
		Where("file_id = ?", fileID).
		Where("(SELECT COUNT(*) FROM file_tracks AS t2 WHERE t2.file_id = ?) = 1", fileID).
		Exec(ctx)
	return errors.WithStack(err)
}

// CreateFileTracks stores the Tracks of a File that has none yet, in play
// order.
func (svc *Service) CreateFileTracks(ctx context.Context, file *models.File, tracks []*models.FileTrack) error {
	if len(tracks) == 0 {
		return nil
	}
	now := time.Now()
	for i, t := range tracks {
		t.ID = 0
		t.FileID = file.ID
		t.LibraryID = file.LibraryID
		t.SortOrder = i + 1
		t.CreatedAt = now
		t.UpdatedAt = now
	}
	_, err := svc.db.NewInsert().Model(&tracks).Exec(ctx)
	return errors.WithStack(err)
}

// PromoteAudioSupplementToMain makes an audio supplement a main audiobook
// File of one Track, as an MP3 the scanner made a supplement before MP3 was
// an audiobook File Type becomes. Its stored mtime is cleared, so the next
// scan reads it in full.
func (svc *Service) PromoteAudioSupplementToMain(ctx context.Context, file *models.File) error {
	now := time.Now()
	return errors.WithStack(svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewUpdate().Model((*models.File)(nil)).
			Set("file_role = ?", models.FileRoleMain).
			Set("file_modified_at = NULL").
			Set("updated_at = ?", now).
			Where("id = ?", file.ID).
			Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		if _, err := tx.NewDelete().Model((*models.FileTrack)(nil)).Where("file_id = ?", file.ID).Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		_, err := tx.NewInsert().Model(&models.FileTrack{
			FileID: file.ID, LibraryID: file.LibraryID, Filepath: file.Filepath, SortOrder: 1,
			FilesizeBytes: file.FilesizeBytes, CreatedAt: now, UpdatedAt: now,
		}).Exec(ctx)
		return errors.WithStack(err)
	}))
}

// DeleteFileTracks removes a File's Tracks, as when it stops being a main
// audiobook File.
func (svc *Service) DeleteFileTracks(ctx context.Context, fileID int) error {
	_, err := svc.db.NewDelete().Model((*models.FileTrack)(nil)).Where("file_id = ?", fileID).Exec(ctx)
	return errors.WithStack(err)
}

// UpdateTrackRows stores what a Scan read again from Tracks whose place in
// their File didn't change, such as tags read for the first time. It leaves
// the Files alone, so nothing moves in the change log.
func (svc *Service) UpdateTrackRows(ctx context.Context, tracks []*models.FileTrack) error {
	if len(tracks) == 0 {
		return nil
	}
	now := time.Now()
	return errors.WithStack(svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		for _, t := range tracks {
			if t.ID == 0 {
				continue
			}
			t.UpdatedAt = now
			if _, err := tx.NewUpdate().Model(t).WherePK().
				Column("filesize_bytes", "file_modified_at", "duration_seconds", "codec", "bitrate_bps",
					"sample_rate_hz", "channels", "title", "disc_number", "track_number", "narrators", "updated_at").
				Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
		}
		return nil
	}))
}

// RetrieveFileIDByTrackPath returns the id of the File of a library one of
// whose Tracks is at path.
func (svc *Service) RetrieveFileIDByTrackPath(ctx context.Context, libraryID int, path string) (int, error) {
	var fileID int
	err := svc.db.NewSelect().
		Model((*models.FileTrack)(nil)).
		Column("ft.file_id").
		Where("ft.library_id = ?", libraryID).
		Where("ft.filepath = ?", path).
		Scan(ctx, &fileID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errcodes.NotFound("File")
	}
	return fileID, errors.WithStack(err)
}

// CountFileTracks returns how many Tracks a File has.
func (svc *Service) CountFileTracks(ctx context.Context, fileID int) (int, error) {
	n, err := svc.db.NewSelect().Model((*models.FileTrack)(nil)).Where("ft.file_id = ?", fileID).Count(ctx)
	return int(n), errors.WithStack(err)
}
