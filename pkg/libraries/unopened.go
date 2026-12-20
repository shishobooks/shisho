package libraries

import (
	"context"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// The library page tells users who can install plugins how many of a
// Library's files Shisho can't open, when an official plugin opens them.
// A Scan stores the counts by extension, and the web app matches each
// extension against the official plugin index, so nothing here names a
// plugin.

// ReplaceUnopenedFiles stores counts as the files Shisho can't open in a
// Library, replacing what its last Scan stored.
func (svc *Service) ReplaceUnopenedFiles(ctx context.Context, libraryID int, counts []UnopenedFileCount) error {
	return errors.WithStack(svc.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewDelete().
			Model((*models.LibraryUnopenedFile)(nil)).
			Where("library_id = ?", libraryID).
			Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		rows := make([]*models.LibraryUnopenedFile, 0, len(counts))
		for _, count := range counts {
			if count.FileCount > 0 {
				rows = append(rows, &models.LibraryUnopenedFile{
					LibraryID: libraryID,
					Extension: count.Extension,
					MIMEType:  count.MIMEType,
					FileCount: count.FileCount,
				})
			}
		}
		if len(rows) == 0 {
			return nil
		}
		_, err := tx.NewInsert().Model(&rows).Exec(ctx)
		return errors.WithStack(err)
	}))
}

// ListUnopenedFiles returns a Library's counts of files Shisho can't open,
// by extension, leaving out the extensions userID dismissed there.
func (svc *Service) ListUnopenedFiles(ctx context.Context, libraryID, userID int) ([]UnopenedFileCount, error) {
	var rows []*models.LibraryUnopenedFile
	err := svc.db.NewSelect().
		Model(&rows).
		Where("luf.library_id = ?", libraryID).
		Where("NOT EXISTS (SELECT 1 FROM unopened_file_dismissals ufd WHERE ufd.user_id = ? AND ufd.library_id = luf.library_id AND ufd.extension = luf.extension)", userID).
		Order("luf.extension", "luf.mime_type").
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	counts := make([]UnopenedFileCount, 0, len(rows))
	for _, row := range rows {
		counts = append(counts, UnopenedFileCount{Extension: row.Extension, MIMEType: row.MIMEType, FileCount: row.FileCount})
	}
	return counts, nil
}

// DismissUnopenedFiles hides the notice for extension in a Library from
// userID. Dismissing it again changes nothing. Returns errcodes.NotFound if
// the library does not exist. The insert reads the library itself, so a
// library deleted at the same moment is not found rather than failing its
// foreign key.
func (svc *Service) DismissUnopenedFiles(ctx context.Context, userID, libraryID int, extension string) error {
	result, err := svc.db.NewRaw(
		"INSERT INTO unopened_file_dismissals (user_id, library_id, extension) "+
			"SELECT ?, id, ? FROM libraries WHERE id = ? "+
			"ON CONFLICT DO NOTHING",
		userID, extension, libraryID,
	).Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	if inserted, err := result.RowsAffected(); err != nil || inserted > 0 {
		return errors.WithStack(err)
	}
	// Nothing was inserted: dismissed already, or no such library.
	exists, err := svc.db.NewSelect().Model((*models.Library)(nil)).Where("id = ?", libraryID).Exists(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	if !exists {
		return errcodes.NotFound("Library")
	}
	return nil
}
