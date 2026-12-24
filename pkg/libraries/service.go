package libraries

import (
	"context"
	"database/sql"
	"path/filepath"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/uptrace/bun"
)

type RetrieveLibraryOptions struct {
	ID *int
}

type ListLibrariesOptions struct {
	Limit      *int
	Offset     *int
	LibraryIDs []int // If non-nil, only return libraries with these IDs; an empty slice returns none
	// WithoutPaths skips loading LibraryPaths for callers that never return
	// them, such as the user-scoped library summaries.
	WithoutPaths bool

	includeTotal bool
}

type UpdateLibraryOptions struct {
	Columns            []string
	UpdateLibraryPaths bool
}

type Service struct {
	db *bun.DB
}

func NewService(db *bun.DB) *Service {
	return &Service{db}
}

// cleanLibraryPaths cleans each path and drops repeats. Code across the app
// compares a file's directory (always clean) against library paths, so a
// stored "/books/" would never match and root-level files would be treated
// as a Book keyed by the library root.
func cleanLibraryPaths(paths []*models.LibraryPath) []*models.LibraryPath {
	seen := make(map[string]bool, len(paths))
	cleaned := make([]*models.LibraryPath, 0, len(paths))
	for _, path := range paths {
		if path.Filepath != "" {
			path.Filepath = filepath.Clean(path.Filepath)
		}
		if seen[path.Filepath] {
			continue
		}
		seen[path.Filepath] = true
		cleaned = append(cleaned, path)
	}
	return cleaned
}

func (svc *Service) CreateLibrary(ctx context.Context, library *models.Library) error {
	now := time.Now()
	if library.CreatedAt.IsZero() {
		library.CreatedAt = now
	}
	library.UpdatedAt = library.CreatedAt

	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		_, err := tx.
			NewInsert().
			Model(library).
			Returning("*").
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		library.LibraryPaths = cleanLibraryPaths(library.LibraryPaths)
		for _, path := range library.LibraryPaths {
			path.LibraryID = library.ID
			path.CreatedAt = library.CreatedAt
			path.UpdatedAt = library.CreatedAt
		}

		if len(library.LibraryPaths) > 0 {
			_, err := tx.
				NewInsert().
				Model(&library.LibraryPaths).
				Returning("*").
				Exec(ctx)
			if err != nil {
				return errors.WithStack(err)
			}
		}

		return nil
	})
	if err != nil {
		return errors.WithStack(err)
	}

	return nil
}

func (svc *Service) RetrieveLibrary(ctx context.Context, opts RetrieveLibraryOptions) (*models.Library, error) {
	library := &models.Library{}

	q := svc.db.
		NewSelect().
		Model(library).
		Column("l.*").
		Relation("LibraryPaths", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("filepath ASC")
		}).
		Group("l.id")

	if opts.ID != nil {
		q = q.Where("l.id = ?", *opts.ID)
	}

	err := q.Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errcodes.NotFound("Library")
		}
		return nil, errors.WithStack(err)
	}

	return library, nil
}

func (svc *Service) ListLibraries(ctx context.Context, opts ListLibrariesOptions) ([]*models.Library, error) {
	l, _, err := svc.listLibrariesWithTotal(ctx, opts)
	return l, errors.WithStack(err)
}

func (svc *Service) ListLibrariesWithTotal(ctx context.Context, opts ListLibrariesOptions) ([]*models.Library, int, error) {
	opts.includeTotal = true
	return svc.listLibrariesWithTotal(ctx, opts)
}

func (svc *Service) listLibrariesWithTotal(ctx context.Context, opts ListLibrariesOptions) ([]*models.Library, int, error) {
	libraries := []*models.Library{}
	var total int64
	var err error

	// A non-nil empty filter is a user with no library access, not "no
	// filter". Callers pass GetAccessibleLibraryIDs, which is nil only for
	// all-library access.
	if opts.LibraryIDs != nil && len(opts.LibraryIDs) == 0 {
		return libraries, 0, nil
	}

	q := svc.db.
		NewSelect().
		Model(&libraries).
		Column("l.*").
		Group("l.id").
		Order("l.name ASC")
	if !opts.WithoutPaths {
		q = q.Relation("LibraryPaths", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("filepath ASC")
		})
	}

	if opts.Limit != nil {
		q = q.Limit(int64(*opts.Limit))
	}
	if opts.Offset != nil {
		q = q.Offset(int64(*opts.Offset))
	}
	if opts.LibraryIDs != nil {
		q = q.Where("l.id IN (?)", bun.List(opts.LibraryIDs))
	}

	if opts.includeTotal {
		total, err = q.ScanAndCount(ctx)
	} else {
		err = q.Scan(ctx)
	}
	if err != nil {
		return nil, 0, errors.WithStack(err)
	}

	return libraries, int(total), nil
}

func (svc *Service) UpdateLibrary(ctx context.Context, library *models.Library, opts UpdateLibraryOptions) error {
	if len(opts.Columns) == 0 && !opts.UpdateLibraryPaths {
		return nil
	}

	// Update updated_at.
	now := time.Now()
	library.UpdatedAt = now
	columns := append(opts.Columns, "updated_at")

	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		_, err := tx.
			NewUpdate().
			Model(library).
			Column(columns...).
			WherePK().
			Exec(ctx)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errcodes.NotFound("Library")
			}
			return errors.WithStack(err)
		}

		if opts.UpdateLibraryPaths {
			return updateLibraryPaths(ctx, tx, library, now)
		}

		return nil
	})
	if err != nil {
		return errors.WithStack(err)
	}

	return nil
}

// updateLibraryPaths stores a library's paths. A path that stays keeps its
// row, so what points at it, like an Upload's destination, still does.
func updateLibraryPaths(ctx context.Context, tx bun.Tx, library *models.Library, now time.Time) error {
	var existing []*models.LibraryPath
	err := tx.NewSelect().Model(&existing).Where("library_id = ?", library.ID).Scan(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	byPath := make(map[string]*models.LibraryPath, len(existing))
	for _, path := range existing {
		byPath[path.Filepath] = path
	}

	paths := cleanLibraryPaths(library.LibraryPaths)
	var added []*models.LibraryPath
	for i, path := range paths {
		if kept, ok := byPath[path.Filepath]; ok {
			paths[i] = kept
			delete(byPath, path.Filepath)
			continue
		}
		path.LibraryID = library.ID
		path.CreatedAt = now
		path.UpdatedAt = now
		added = append(added, path)
	}

	if len(byPath) > 0 {
		var removed []int
		for _, path := range byPath {
			removed = append(removed, path.ID)
		}
		_, err := tx.NewDelete().Model((*models.LibraryPath)(nil)).Where("id IN (?)", bun.List(removed)).Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
	}
	if len(added) > 0 {
		_, err := tx.NewInsert().Model(&added).Returning("*").Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
	}
	library.LibraryPaths = paths
	return nil
}

// DeleteLibrary hard-deletes a library and all of its DB-resident content.
// Files on disk are not touched. The operation runs in a single transaction:
//
//  1. Cancel any pending/in-progress jobs scoped to this library.
//  2. Purge FTS rows (books_fts, series_fts, persons_fts, genres_fts, tags_fts,
//     publishers_fts) for this library. FTS purge must happen before the
//     CASCADE so rows are still resolvable.
//  3. Unlink users' Read-throughs of its Books.
//  4. Delete the library row; SQLite cascades the rest.
//
// Returns errcodes.NotFound if the library does not exist.
func (svc *Service) DeleteLibrary(ctx context.Context, id int) error {
	return errors.WithStack(svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		// Verify the library exists so we can return NotFound rather than
		// silently succeeding on a non-existent ID.
		exists, err := tx.NewSelect().Model((*models.Library)(nil)).Where("id = ?", id).Exists(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		if !exists {
			return errcodes.NotFound("Library")
		}

		// 1. Cancel active jobs. jobs.library_id is ON DELETE SET NULL, so rows
		//    survive the cascade, and a null library_id reads as every
		//    library: a scan left pending would scan them all. Failing them
		//    keeps the worker from picking them up (jobs.Service.ClaimJob
		//    skips one it read before this, and jobs.Service.FinishJob
		//    leaves one already running failed), and the audit trail shows
		//    they were cancelled as part of the delete.
		_, err = tx.NewUpdate().
			Model((*models.Job)(nil)).
			Set("status = ?", models.JobStatusFailed).
			Set("updated_at = ?", time.Now()).
			Where("library_id = ?", id).
			Where("status IN (?)", bun.List([]string{models.JobStatusPending, models.JobStatusInProgress})).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		// 2. Purge FTS rows. Each FTS table carries library_id directly, so
		//    we can delete by that filter without first collecting child IDs.
		for _, table := range []string{"books_fts", "series_fts", "persons_fts", "genres_fts", "tags_fts", "publishers_fts"} {
			_, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE library_id = ?", id)
			if err != nil {
				return errors.WithStack(err)
			}
		}

		// 3. Keep users' Read-throughs of its Books, which outlive them
		//    with a copy of each Book's title and authors (ADR 0015).
		if err := reading.UnlinkLibraryBooks(ctx, tx, id); err != nil {
			return err
		}

		// 4. Delete the library. ON DELETE CASCADE handles children.
		_, err = tx.NewDelete().Model((*models.Library)(nil)).Where("id = ?", id).Exec(ctx)
		return errors.WithStack(err)
	}))
}
