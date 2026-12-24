package books

import (
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/uptrace/bun"
)

// Refusals of a Split, a Combine, or a Reorder of Tracks (ADR 0035), each a
// File whose current state can't be regrouped that way.
var (
	ErrSplitNeedsTracks     = errors.New("only a main audiobook File of several Tracks can be split")
	ErrReorderNeedsTracks   = errors.New("only the Tracks of a main audiobook File of several Tracks can be reordered")
	ErrReorderUnknownLength = errors.New("only Tracks whose lengths can be read can be reordered")
	ErrCombineNotAudiobook  = errors.New("only main audiobook Files can be combined")
	ErrCombineOtherBook     = errors.New("only Files of one Book can be combined")
	ErrCombineMixedTypes    = errors.New("only Files of one File Type can be combined")
	ErrCombineUnknownLength = errors.New("only the last of the Files combined may be of a length that can't be read")
)

// AudioSplit is a user's Split of an audiobook File into one File per
// Track (ADR 0035).
type AudioSplit struct {
	// File is the File as the split read it, with its Tracks in play order
	// and its narrators. A File changed since is a stale plan.
	File *models.File
	// Names are the name each Track's File takes, in play order. One left
	// "" has none until its scan gives it its embedded title.
	Names []string
	// Chapters are each Track's share of the File's chapters, shifted to
	// where the Track starts, when ChapterSource is set: the File's
	// chapters were edited, so no Scan would give them back.
	Chapters      [][]mediafile.ParsedChapter
	ChapterSource string
	// ReplaceChapters writes a File's chapters inside the transaction.
	// pkg/chapters provides it; it can't be imported here.
	ReplaceChapters func(ctx context.Context, tx bun.Tx, fileID int, chapters []mediafile.ParsedChapter, source string) error
}

// SplitAudioFile stores a Split in one transaction: the File keeps its
// first Track, each other Track becomes a new File of the same Book with
// the File's metadata and narrators, and every one of them is pinned split,
// so no later Scan groups it with anything. The reading record moves by
// time to the File of the Track it falls in. It returns the ids of the
// Files in play order, the original first.
//
// Every File is left to be read again: the next scan of each gives it the
// cover, duration and default chapters of its own Track. Like
// ApplyAudioRegroup, it does no disk IO.
func (svc *Service) SplitAudioFile(ctx context.Context, split AudioSplit) ([]int, error) {
	file := split.File
	if !isMainAudiobook(file) || len(file.Tracks) < 2 {
		return nil, ErrSplitNeedsTracks
	}
	now := time.Now()
	var ids []int
	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		ids = []int{file.ID}
		// Take the write lock before reading, as ApplyAudioRegroup does.
		if _, err := tx.NewUpdate().Model((*models.File)(nil)).
			Set("chapter_source = chapter_source").
			Where("id = ?", file.ID).
			Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		if err := checkSplitCurrent(ctx, tx, file); err != nil {
			return err
		}

		parts := make([]reading.AudioFilePart, len(file.Tracks))
		var start float64
		for i, t := range file.Tracks {
			parts[i] = reading.AudioFilePart{FileID: file.ID, StartSeconds: start, DurationSeconds: t.DurationSeconds}
			start += t.DurationSeconds
			if i == 0 {
				continue
			}
			name, source := split.name(i)
			id, err := insertSplitFile(ctx, tx, file, t, name, source, now)
			if err != nil {
				return err
			}
			parts[i].FileID = id
			ids = append(ids, id)
			if _, err := tx.NewUpdate().Model((*models.FileTrack)(nil)).
				Set("file_id = ?", id).
				Set("sort_order = 1").
				Set("updated_at = ?", now).
				Where("id = ?", t.ID).
				Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
		}

		first := file.Tracks[0]
		name, source := split.name(0)
		if _, err := tx.NewUpdate().Model((*models.File)(nil)).
			Set("filesize_bytes = ?", first.FilesizeBytes).
			Set("audiobook_duration_seconds = ?", first.DurationSeconds).
			Set("grouping = ?", models.FileGroupingSplit).
			Set("name = ?", name).
			Set("name_source = ?", source).
			Set("file_modified_at = NULL").
			Set("updated_at = ?", now).
			Where("id = ?", file.ID).
			Exec(ctx); err != nil {
			return errors.WithStack(err)
		}

		if err := reading.SplitAudioFile(ctx, tx, file.ID, parts); err != nil {
			return err
		}

		edited := split.ChapterSource != "" && split.ReplaceChapters != nil
		for i, id := range ids {
			var chapters []mediafile.ParsedChapter
			if edited && i < len(split.Chapters) {
				chapters = split.Chapters[i]
			}
			if len(chapters) > 0 {
				if err := split.ReplaceChapters(ctx, tx, id, chapters, split.ChapterSource); err != nil {
					return err
				}
				continue
			}
			// The other Files are new and have no chapters. The first keeps
			// none of the whole File's: it gets its own from its scan, and a
			// Sidecar written from what is stored before then can't bring
			// the old ones back.
			if i == 0 {
				if err := clearChaptersTx(ctx, tx, id); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return ids, nil
}

// name returns the name of Track i's File and its source: manual, since the
// user's Split chose it and the Tracks' shared embedded title must not
// replace it at the next scan. Both are nil when the scan names it.
func (s AudioSplit) name(i int) (name, source *string) {
	if i >= len(s.Names) || s.Names[i] == "" {
		return nil, nil
	}
	manual := models.DataSourceManual
	return &s.Names[i], &manual
}

// checkSplitCurrent refuses a Split planned from a File that has since
// changed: edited, rescanned, or regrouped.
func checkSplitCurrent(ctx context.Context, tx bun.Tx, file *models.File) error {
	var current models.File
	if err := tx.NewSelect().Model(&current).
		Column("f.id", "f.book_id", "f.file_role", "f.updated_at").
		Where("f.id = ?", file.ID).
		Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrStaleAudioRegroup
		}
		return errors.WithStack(err)
	}
	if current.BookID != file.BookID || current.FileRole != models.FileRoleMain || !current.UpdatedAt.Equal(file.UpdatedAt) {
		return ErrStaleAudioRegroup
	}
	var trackIDs []int
	if err := tx.NewSelect().Model((*models.FileTrack)(nil)).
		Column("id").
		Where("file_id = ?", file.ID).
		Order("sort_order ASC").
		Scan(ctx, &trackIDs); err != nil {
		return errors.WithStack(err)
	}
	read := make([]int, len(file.Tracks))
	for i, t := range file.Tracks {
		read[i] = t.ID
	}
	if !slices.Equal(trackIDs, read) {
		return ErrStaleAudioRegroup
	}
	return nil
}

// insertSplitFile makes the File a split gives one of a File's Tracks: the
// File's metadata and narrators under its own name, with no cover until its
// scan reads one.
func insertSplitFile(ctx context.Context, tx bun.Tx, file *models.File, track *models.FileTrack, name, nameSource *string, now time.Time) (int, error) {
	part := *file
	part.Name = name
	part.NameSource = nameSource
	part.ID = 0
	part.CreatedAt = now
	part.UpdatedAt = now
	part.Book = nil
	part.Publisher = nil
	part.Narrators = nil
	part.Identifiers = nil
	part.Chapters = nil
	part.Tracks = nil
	part.Filepath = track.Filepath
	part.FilesizeBytes = track.FilesizeBytes
	part.FileModifiedAt = nil
	part.ScanError = nil
	part.CoverImageFilename = nil
	part.CoverMimeType = nil
	part.CoverSource = nil
	part.CoverPage = nil
	part.IsPreferredCover = false
	duration := track.DurationSeconds
	part.AudiobookDurationSeconds = &duration
	part.ChapterSource = nil
	part.Grouping = models.FileGroupingSplit
	if _, err := tx.NewInsert().Model(&part).Exec(ctx); err != nil {
		return 0, errors.WithStack(err)
	}
	if len(file.Narrators) > 0 {
		narrators := make([]*models.Narrator, len(file.Narrators))
		for i, n := range file.Narrators {
			narrators[i] = &models.Narrator{FileID: part.ID, PersonID: n.PersonID, SortOrder: n.SortOrder}
		}
		if _, err := tx.NewInsert().Model(&narrators).Exec(ctx); err != nil {
			return 0, errors.WithStack(err)
		}
	}
	return part.ID, nil
}

// clearChaptersTx deletes a File's chapters and their source, so its next
// scan gives it default ones.
func clearChaptersTx(ctx context.Context, tx bun.Tx, fileID int) error {
	if _, err := tx.NewDelete().Model((*models.Chapter)(nil)).
		Where("file_id = ?", fileID).
		Exec(ctx); err != nil {
		return errors.WithStack(err)
	}
	_, err := tx.NewUpdate().Model((*models.File)(nil)).
		Set("chapter_source = NULL").
		Where("id = ?", fileID).
		Exec(ctx)
	return errors.WithStack(err)
}

// isMainAudiobook reports whether a File is a main audiobook File, the kind
// made of Tracks.
func isMainAudiobook(file *models.File) bool {
	return file.FileRole == models.FileRoleMain && models.IsAudiobookFileType(file.FileType)
}
