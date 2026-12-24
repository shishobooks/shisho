package tags

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/aliases"
	"github.com/shishobooks/shisho/pkg/database"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/merge"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/orphanguard"
	"github.com/shishobooks/shisho/pkg/sortspec"
	"github.com/uptrace/bun"
)

type RetrieveTagOptions struct {
	ID        *int
	Name      *string
	LibraryID *int
}

type ListTagsOptions struct {
	Limit      *int
	Offset     *int
	LibraryID  *int
	LibraryIDs []int // Filter by multiple library IDs (for access control)
	Search     *string
	Sort       []sortspec.SortLevel // Defaults to name ascending
	// Namespace limits the list to tags in that namespace and sorts them by
	// name without the prefix.
	Namespace *string
	// ExcludeNamespaces drops tags in any of these namespaces, leaving the
	// plain tags when it holds the library's whole list.
	ExcludeNamespaces []string

	includeTotal bool
}

// tagSortFields are the sort fields the tag list accepts.
var tagSortFields = sortspec.ResourceFields{
	sortspec.FieldName:      "t.name",
	sortspec.FieldBookCount: "(SELECT COUNT(*) FROM book_tags bt WHERE bt.tag_id = t.id)",
	sortspec.FieldDateAdded: "t.created_at",
}

var defaultTagsSort = []sortspec.SortLevel{{Field: sortspec.FieldName, Direction: sortspec.DirAsc}}

type UpdateTagOptions struct {
	Columns []string
}

type Service struct {
	db *bun.DB
}

func NewService(db *bun.DB) *Service {
	return &Service{db}
}

func (svc *Service) CreateTag(ctx context.Context, tag *models.Tag) error {
	now := time.Now()
	if tag.CreatedAt.IsZero() {
		tag.CreatedAt = now
	}
	tag.UpdatedAt = tag.CreatedAt

	_, err := svc.db.
		NewInsert().
		Model(tag).
		Returning("*").
		Exec(ctx)
	return errors.WithStack(err)
}

func (svc *Service) RetrieveTag(ctx context.Context, opts RetrieveTagOptions) (*models.Tag, error) {
	tag := &models.Tag{}

	q := svc.db.
		NewSelect().
		Model(tag)

	if opts.ID != nil {
		q = q.Where("t.id = ?", *opts.ID)
	}
	if opts.Name != nil && opts.LibraryID != nil {
		// Case-insensitive match
		q = q.Where("t.name = ? COLLATE NOCASE AND t.library_id = ?", *opts.Name, *opts.LibraryID)
	}

	err := q.Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errcodes.NotFound("Tag")
		}
		return nil, errors.WithStack(err)
	}

	return tag, nil
}

// FindOrCreateTag finds an existing tag or creates a new one (case-insensitive match).
func (svc *Service) FindOrCreateTag(ctx context.Context, name string, libraryID int) (*models.Tag, error) {
	// Pinned inside an import, so orphan cleanup doesn't delete it before
	// the import links it.
	return orphanguard.Resolve(ctx, orphanguard.Tag, func() (*models.Tag, error) {
		return svc.findOrCreateTag(ctx, name, libraryID)
	}, func(v *models.Tag) int { return v.ID })
}

func (svc *Service) findOrCreateTag(ctx context.Context, name string, libraryID int) (*models.Tag, error) {
	// Normalize the name by trimming whitespace
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("tag name cannot be empty")
	}

	tag, err := svc.RetrieveTag(ctx, RetrieveTagOptions{
		Name:      &name,
		LibraryID: &libraryID,
	})
	if err == nil {
		return tag, nil
	}
	if !errors.Is(err, errcodes.NotFound("Tag")) {
		return nil, err
	}

	// Check aliases
	if resourceID, aliasErr := aliases.FindResourceIDByAlias(ctx, svc.db, aliases.TagConfig, name, libraryID); aliasErr == nil {
		return svc.RetrieveTag(ctx, RetrieveTagOptions{ID: &resourceID})
	}

	// Create new tag
	tag = &models.Tag{
		LibraryID: libraryID,
		Name:      name,
	}
	// Another request may have created the same tag between the lookup
	// and the insert; fetch that row instead.
	err = svc.CreateTag(ctx, tag)
	return database.RetrieveOnUniqueViolation(tag, err, func() (*models.Tag, error) {
		return svc.RetrieveTag(ctx, RetrieveTagOptions{
			Name:      &name,
			LibraryID: &libraryID,
		})
	})
}

func (svc *Service) ListTags(ctx context.Context, opts ListTagsOptions) ([]*models.Tag, error) {
	t, _, err := svc.listTagsWithTotal(ctx, opts)
	return t, errors.WithStack(err)
}

func (svc *Service) ListTagsWithTotal(ctx context.Context, opts ListTagsOptions) ([]*models.Tag, int, error) {
	opts.includeTotal = true
	return svc.listTagsWithTotal(ctx, opts)
}

func (svc *Service) listTagsWithTotal(ctx context.Context, opts ListTagsOptions) ([]*models.Tag, int, error) {
	var tags []*models.Tag
	var total int64
	var err error

	q := svc.applyListFilters(svc.db.NewSelect().Model(&tags), opts)

	sortFields := tagSortFields
	if opts.Namespace != nil {
		sortFields = namespaceSortFields(*opts.Namespace)
	}
	sortLevels := opts.Sort
	if len(sortLevels) == 0 {
		sortLevels = defaultTagsSort
	}
	for _, clause := range sortFields.OrderClauses(sortLevels, "t.id") {
		q = q.OrderExpr(clause.Expression)
	}
	if opts.Limit != nil {
		q = q.Limit(int64(*opts.Limit))
	}
	if opts.Offset != nil {
		q = q.Offset(int64(*opts.Offset))
	}

	if opts.includeTotal {
		total, err = q.ScanAndCount(ctx)
	} else {
		err = q.Scan(ctx)
	}
	if err != nil {
		return nil, 0, errors.WithStack(err)
	}

	return tags, int(total), nil
}

// applyListFilters adds the library, search, and namespace filters the list
// and the namespace counts share.
func (svc *Service) applyListFilters(q *bun.SelectQuery, opts ListTagsOptions) *bun.SelectQuery {
	if opts.LibraryID != nil {
		q = q.Where("t.library_id = ?", *opts.LibraryID)
	}
	if len(opts.LibraryIDs) > 0 {
		q = q.Where("t.library_id IN (?)", bun.List(opts.LibraryIDs))
	}
	// Search using FTS5
	if opts.Search != nil && *opts.Search != "" {
		ftsQuery := buildFTSPrefixQuery(*opts.Search)
		if ftsQuery != "" {
			q = q.Where("t.id IN (SELECT tag_id FROM tags_fts WHERE tags_fts MATCH ?)", ftsQuery)
		}
	}
	if opts.Namespace != nil {
		cond, args := namespaceMatch(*opts.Namespace)
		q = q.Where(cond, args...)
	}
	for _, ns := range opts.ExcludeNamespaces {
		cond, args := namespaceMatch(ns)
		q = q.Where("NOT "+cond, args...)
	}
	return q
}

// CountByNamespace counts the tags in each of namespaces, in order, and the
// plain tags in none of them, under the list's library and search filters.
// Namespace and ExcludeNamespaces in opts are ignored.
func (svc *Service) CountByNamespace(ctx context.Context, opts ListTagsOptions, namespaces []string) (plain int, counts []int, err error) {
	opts.Namespace = nil
	opts.ExcludeNamespaces = nil

	// One pass over the filtered tags: a SUM per namespace beside the total.
	// A name can match at most one namespace, since each is followed by its
	// colon and the library's list holds no duplicates.
	q := svc.applyListFilters(svc.db.NewSelect().Model((*models.Tag)(nil)), opts).
		ColumnExpr("COUNT(*)")
	for _, ns := range namespaces {
		cond, args := namespaceMatch(ns)
		q = q.ColumnExpr("COALESCE(SUM(CASE WHEN "+cond+" THEN 1 ELSE 0 END), 0)", args...)
	}

	rows, err := q.Rows(ctx)
	if err != nil {
		return 0, nil, errors.WithStack(err)
	}
	defer rows.Close()

	values := make([]int, len(namespaces)+1)
	dest := make([]any, len(values))
	for i := range values {
		dest[i] = &values[i]
	}
	if rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return 0, nil, errors.WithStack(err)
		}
	}
	if err := rows.Err(); err != nil {
		return 0, nil, errors.WithStack(err)
	}

	plain = values[0]
	for _, c := range values[1:] {
		plain -= c
	}
	return plain, values[1:], nil
}

// LibraryTagNamespaces returns a library's tag namespaces, or
// errcodes.NotFound when the library does not exist.
func (svc *Service) LibraryTagNamespaces(ctx context.Context, libraryID int) ([]string, error) {
	var namespaces models.StringList
	err := svc.db.NewSelect().
		Model((*models.Library)(nil)).
		Column("tag_namespaces").
		Where("l.id = ?", libraryID).
		Scan(ctx, &namespaces)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errcodes.NotFound("Library")
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return namespaces, nil
}

func (svc *Service) UpdateTag(ctx context.Context, tag *models.Tag, opts UpdateTagOptions) error {
	if len(opts.Columns) == 0 {
		return nil
	}

	now := time.Now()
	tag.UpdatedAt = now
	columns := append(opts.Columns, "updated_at")

	_, err := svc.db.
		NewUpdate().
		Model(tag).
		Column(columns...).
		WherePK().
		Exec(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errcodes.NotFound("Tag")
		}
		return errors.WithStack(err)
	}
	return nil
}

// DeleteTag deletes a tag and all book associations. Every book that carried
// the tag gets tag_source = manual first, whatever the prior source was and
// even when other tags remain, the same state the Edit form leaves after
// removing it. The delete is a deliberate user action, so an ordinary Scan
// must not bring the tag back from a sidecar or the file, while Refresh all
// metadata and Reset to file metadata still may (ADR 0006). Only this
// service path is supported.
//
// Returns the IDs of the books that carried the tag, so the caller can
// recompute their review state after the transaction commits.
func (svc *Service) DeleteTag(ctx context.Context, tagID int) ([]int, error) {
	var affectedBookIDs []int
	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		err := tx.NewSelect().
			Model((*models.BookTag)(nil)).
			ColumnExpr("DISTINCT bt.book_id").
			Where("bt.tag_id = ?", tagID).
			Scan(ctx, &affectedBookIDs)
		if err != nil {
			return errors.WithStack(err)
		}

		// Stamp the owners before the join rows that identify them are gone.
		_, err = tx.NewUpdate().
			Model((*models.Book)(nil)).
			Set("tag_source = ?", models.DataSourceManual).
			Where("b.id IN (?)", tx.NewSelect().
				Model((*models.BookTag)(nil)).
				Column("bt.book_id").
				Where("bt.tag_id = ?", tagID)).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		// Delete book_tags associations (cascade should handle this, but be explicit)
		_, err = tx.NewDelete().
			Model((*models.BookTag)(nil)).
			Where("tag_id = ?", tagID).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		// Delete the tag
		_, err = tx.NewDelete().
			Model((*models.Tag)(nil)).
			Where("id = ?", tagID).
			Exec(ctx)
		return errors.WithStack(err)
	})
	if err != nil {
		return nil, err
	}
	return affectedBookIDs, nil
}

// GetBookCount returns the count of books with this tag.
func (svc *Service) GetBookCount(ctx context.Context, tagID int) (int, error) {
	count, err := svc.db.NewSelect().
		Model((*models.BookTag)(nil)).
		Where("tag_id = ?", tagID).
		Count(ctx)
	return int(count), errors.WithStack(err)
}

// MergeTags merges sourceTag into targetTag (moves all associations, deletes source).
// A Tag cannot be merged into itself.
func (svc *Service) MergeTags(ctx context.Context, targetID, sourceID int) error {
	if targetID == sourceID {
		return merge.SelfMergeError("tag")
	}
	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		// Get all book_ids from source that aren't already in target
		// to avoid unique constraint violations
		_, err := tx.NewRaw(`
			UPDATE book_tags
			SET tag_id = ?
			WHERE tag_id = ?
			AND book_id NOT IN (SELECT book_id FROM book_tags WHERE tag_id = ?)
		`, targetID, sourceID, targetID).Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		// Delete remaining source associations (duplicates)
		_, err = tx.NewDelete().
			Model((*models.BookTag)(nil)).
			Where("tag_id = ?", sourceID).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		if err := aliases.TransferAliasesOnMerge(ctx, tx, aliases.TagConfig, sourceID, targetID); err != nil {
			return err
		}

		// Delete the source tag
		_, err = tx.NewDelete().
			Model((*models.Tag)(nil)).
			Where("id = ?", sourceID).
			Exec(ctx)
		return errors.WithStack(err)
	})
}

// CleanupOrphanedTags deletes tags with no book associations and returns the
// IDs of deleted tags. Callers must pass the returned IDs to
// searchService.DeleteFromTagIndex to keep tags_fts in sync — tags_fts is a
// virtual FTS5 table not tied to tags via foreign keys, so it is not cleaned
// up automatically.
func (svc *Service) CleanupOrphanedTags(ctx context.Context) ([]int, error) {
	deletedIDs := []int{}
	// What an import has found or created and not linked yet is left
	// alone (orphanguard).
	err := orphanguard.Exclude(svc.db, orphanguard.Tag, func(pinned []int) error {
		q := svc.db.NewDelete().
			Model((*models.Tag)(nil)).
			Where("id NOT IN (SELECT DISTINCT tag_id FROM book_tags)")
		if len(pinned) > 0 {
			q = q.Where("id NOT IN (?)", bun.List(pinned))
		}
		return q.Returning("id").Scan(ctx, &deletedIDs)
	})
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return deletedIDs, nil
}

// buildFTSPrefixQuery builds an FTS5 query for prefix/typeahead search.
func buildFTSPrefixQuery(input string) string {
	const maxQueryLength = 100

	input = strings.TrimSpace(input)
	if len(input) > maxQueryLength {
		input = input[:maxQueryLength]
	}
	if input == "" {
		return ""
	}

	input = strings.ReplaceAll(input, `"`, `""`)
	return `"` + input + `"*`
}
