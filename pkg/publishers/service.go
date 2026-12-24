package publishers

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
	"github.com/shishobooks/shisho/pkg/search"
	"github.com/shishobooks/shisho/pkg/sortspec"
	"github.com/uptrace/bun"
)

type RetrievePublisherOptions struct {
	ID        *int
	Name      *string
	LibraryID *int
}

type ListPublishersOptions struct {
	Limit      *int
	Offset     *int
	LibraryID  *int
	LibraryIDs []int // Filter by multiple library IDs (for access control)
	Search     *string
	ExcludeIDs []int                // Exclude specific publisher IDs from results
	Sort       []sortspec.SortLevel // Defaults to name ascending

	includeTotal bool
}

// publisherSortFields are the sort fields the publisher list accepts.
var publisherSortFields = sortspec.ResourceFields{
	sortspec.FieldName: "pub.name",
	// Matches GetFileCount: the publisher's own files plus its descendants'.
	sortspec.FieldFileCount: search.PublisherFileCountExpr("pub.id"),
	sortspec.FieldDateAdded: "pub.created_at",
}

var defaultPublishersSort = []sortspec.SortLevel{{Field: sortspec.FieldName, Direction: sortspec.DirAsc}}

type UpdatePublisherOptions struct {
	Columns []string
}

type Service struct {
	db *bun.DB
}

func NewService(db *bun.DB) *Service {
	return &Service{db}
}

func (svc *Service) CreatePublisher(ctx context.Context, publisher *models.Publisher) error {
	now := time.Now()
	if publisher.CreatedAt.IsZero() {
		publisher.CreatedAt = now
	}
	publisher.UpdatedAt = publisher.CreatedAt

	_, err := svc.db.
		NewInsert().
		Model(publisher).
		Returning("*").
		Exec(ctx)
	return errors.WithStack(err)
}

func (svc *Service) RetrievePublisher(ctx context.Context, opts RetrievePublisherOptions) (*models.Publisher, error) {
	publisher := &models.Publisher{}

	q := svc.db.
		NewSelect().
		Model(publisher)

	if opts.ID != nil {
		q = q.Where("pub.id = ?", *opts.ID)
	}
	if opts.Name != nil && opts.LibraryID != nil {
		// Case-insensitive match
		q = q.Where("pub.name = ? COLLATE NOCASE AND pub.library_id = ?", *opts.Name, *opts.LibraryID)
	}

	err := q.Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errcodes.NotFound("Publisher")
		}
		return nil, errors.WithStack(err)
	}

	return publisher, nil
}

// FindOrCreatePublisher finds an existing publisher or creates a new one (case-insensitive match).
func (svc *Service) FindOrCreatePublisher(ctx context.Context, name string, libraryID int) (*models.Publisher, error) {
	// Pinned inside an import, so orphan cleanup doesn't delete it before
	// the import links it.
	return orphanguard.Resolve(ctx, orphanguard.Publisher, func() (*models.Publisher, error) {
		return svc.findOrCreatePublisher(ctx, name, libraryID)
	}, func(v *models.Publisher) int { return v.ID })
}

func (svc *Service) findOrCreatePublisher(ctx context.Context, name string, libraryID int) (*models.Publisher, error) {
	// Normalize the name by trimming whitespace
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("publisher name cannot be empty")
	}

	publisher, err := svc.RetrievePublisher(ctx, RetrievePublisherOptions{
		Name:      &name,
		LibraryID: &libraryID,
	})
	if err == nil {
		return publisher, nil
	}
	if !errors.Is(err, errcodes.NotFound("Publisher")) {
		return nil, err
	}

	// Check aliases
	if resourceID, aliasErr := aliases.FindResourceIDByAlias(ctx, svc.db, aliases.PublisherConfig, name, libraryID); aliasErr == nil {
		return svc.RetrievePublisher(ctx, RetrievePublisherOptions{ID: &resourceID})
	}

	// Create new publisher
	publisher = &models.Publisher{
		LibraryID: libraryID,
		Name:      name,
	}
	// Another request may have created the same publisher between the lookup
	// and the insert; fetch that row instead.
	err = svc.CreatePublisher(ctx, publisher)
	return database.RetrieveOnUniqueViolation(publisher, err, func() (*models.Publisher, error) {
		return svc.RetrievePublisher(ctx, RetrievePublisherOptions{
			Name:      &name,
			LibraryID: &libraryID,
		})
	})
}

func (svc *Service) ListPublishers(ctx context.Context, opts ListPublishersOptions) ([]*models.Publisher, error) {
	p, _, err := svc.listPublishersWithTotal(ctx, opts)
	return p, errors.WithStack(err)
}

func (svc *Service) ListPublishersWithTotal(ctx context.Context, opts ListPublishersOptions) ([]*models.Publisher, int, error) {
	opts.includeTotal = true
	return svc.listPublishersWithTotal(ctx, opts)
}

func (svc *Service) listPublishersWithTotal(ctx context.Context, opts ListPublishersOptions) ([]*models.Publisher, int, error) {
	var publishers []*models.Publisher
	var total int64
	var err error

	q := svc.db.
		NewSelect().
		Model(&publishers)

	if opts.LibraryID != nil {
		q = q.Where("pub.library_id = ?", *opts.LibraryID)
	}
	if len(opts.LibraryIDs) > 0 {
		q = q.Where("pub.library_id IN (?)", bun.List(opts.LibraryIDs))
	}
	if opts.Search != nil && *opts.Search != "" {
		ftsQuery := search.BuildPrefixQuery(*opts.Search)
		if ftsQuery != "" {
			q = q.Where("pub.id IN (SELECT publisher_id FROM publishers_fts WHERE publishers_fts MATCH ?)", ftsQuery)
		}
	}
	if len(opts.ExcludeIDs) > 0 {
		q = q.Where("pub.id NOT IN (?)", bun.List(opts.ExcludeIDs))
	}
	sortLevels := opts.Sort
	if len(sortLevels) == 0 {
		sortLevels = defaultPublishersSort
	}
	for _, clause := range publisherSortFields.OrderClauses(sortLevels, "pub.id") {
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

	return publishers, int(total), nil
}

func (svc *Service) UpdatePublisher(ctx context.Context, publisher *models.Publisher, opts UpdatePublisherOptions) error {
	if len(opts.Columns) == 0 {
		return nil
	}

	now := time.Now()
	publisher.UpdatedAt = now
	columns := append(opts.Columns, "updated_at")

	_, err := svc.db.
		NewUpdate().
		Model(publisher).
		Column(columns...).
		WherePK().
		Exec(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errcodes.NotFound("Publisher")
		}
		return errors.WithStack(err)
	}
	return nil
}

// DeletePublisher deletes a publisher and leaves a protected manual empty
// slot on every file that pointed at it directly: publisher_id becomes NULL
// and publisher_source becomes manual, whatever the prior source was. The
// delete is a deliberate user action, so an ordinary Scan must not bring the
// publisher back, while Refresh all metadata and Reset to file metadata still
// may (ADR 0006). Only this service path is supported. The foreign key's
// ON DELETE SET NULL leaves publisher_source untouched.
//
// It returns the IDs of the Books that own an affected file, each once, so
// the caller can recompute their review state after commit.
func (svc *Service) DeletePublisher(ctx context.Context, publisherID int) ([]int, error) {
	var affectedBookIDs []int
	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		err := tx.NewSelect().
			Model((*models.File)(nil)).
			ColumnExpr("DISTINCT f.book_id").
			Where("f.publisher_id = ?", publisherID).
			Scan(ctx, &affectedBookIDs)
		if err != nil {
			return errors.WithStack(err)
		}

		_, err = tx.NewUpdate().
			Model((*models.File)(nil)).
			Set("publisher_id = NULL").
			Set("publisher_source = ?", models.DataSourceManual).
			Where("publisher_id = ?", publisherID).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		// Delete the publisher
		_, err = tx.NewDelete().
			Model((*models.Publisher)(nil)).
			Where("id = ?", publisherID).
			Exec(ctx)
		return errors.WithStack(err)
	})
	if err != nil {
		return nil, err
	}
	return affectedBookIDs, nil
}

// GetFileCount returns the count of files with this publisher and all its descendants.
func (svc *Service) GetFileCount(ctx context.Context, publisherID int) (int, error) {
	count, err := svc.db.NewSelect().
		Model((*models.File)(nil)).
		Where("publisher_id IN ("+descendantIDsSubquery()+")", publisherID).
		Count(ctx)
	return int(count), errors.WithStack(err)
}

// GetFiles returns all files with this publisher and all its descendants.
func (svc *Service) GetFiles(ctx context.Context, publisherID int) ([]*models.File, error) {
	var files []*models.File

	err := svc.db.NewSelect().
		Model(&files).
		Where("f.publisher_id IN ("+descendantIDsSubquery()+")", publisherID).
		Relation("Book").
		Order("f.filepath ASC").
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	return files, nil
}

// GetFilesPaginated returns a paginated list of files with this publisher and all its descendants.
func (svc *Service) GetFilesPaginated(ctx context.Context, publisherID, limit, offset int) ([]*models.File, int, error) {
	var files []*models.File

	total, err := svc.db.NewSelect().
		Model(&files).
		Where("f.publisher_id IN ("+descendantIDsSubquery()+")", publisherID).
		Relation("Book").
		Relation("Book.Authors", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("a.sort_order ASC")
		}).
		Relation("Book.Authors.Person").
		Order("f.filepath ASC").
		Limit(int64(limit)).
		Offset(int64(offset)).
		ScanAndCount(ctx)
	if err != nil {
		return nil, 0, errors.WithStack(err)
	}

	return files, int(total), nil
}

// MergePublishers merges sourcePublisher into targetPublisher (moves all file
// associations, re-parents the source's children to the target, deletes
// source). A Publisher cannot be merged into itself.
//
// When the target sits anywhere below the source, it first takes the source's
// place under the source's parent (or becomes a root when the source has
// none). Otherwise re-parenting the source's children to the target would make
// the target's own ancestor its child while it stayed that ancestor's
// descendant, a cycle.
func (svc *Service) MergePublishers(ctx context.Context, targetID, sourceID int) error {
	if targetID == sourceID {
		return merge.SelfMergeError("publisher")
	}
	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		// Update all files from source to target
		_, err := tx.NewUpdate().
			Model((*models.File)(nil)).
			Set("publisher_id = ?", targetID).
			Where("publisher_id = ?", sourceID).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		// When the target sits below the source, it takes the source's place
		// under the source's parent before the source's children move to it.
		// Otherwise the target's own ancestor would become its child.
		targetBelowSource, err := tx.NewSelect().
			Model((*models.Publisher)(nil)).
			Where("id = ?", targetID).
			Where("id IN ("+descendantIDsSubquery()+")", sourceID).
			Exists(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
		if targetBelowSource {
			var newParentID *int
			err = tx.NewSelect().
				Model((*models.Publisher)(nil)).
				Column("parent_id").
				Where("id = ?", sourceID).
				Scan(ctx, &newParentID)
			if err != nil {
				return errors.WithStack(err)
			}
			// Only a pre-existing cycle puts the source's parent at or below
			// the target; the target then becomes a root instead.
			if newParentID != nil {
				loops, err := tx.NewSelect().
					Model((*models.Publisher)(nil)).
					Where("id = ?", *newParentID).
					Where("id IN ("+descendantIDsSubquery()+")", targetID).
					Exists(ctx)
				if err != nil {
					return errors.WithStack(err)
				}
				if loops {
					newParentID = nil
				}
			}
			_, err = tx.NewUpdate().
				Model((*models.Publisher)(nil)).
				Set("parent_id = ?", newParentID).
				Where("id = ?", targetID).
				Exec(ctx)
			if err != nil {
				return errors.WithStack(err)
			}
		}

		// Re-parent children of source to target (exclude target itself to avoid self-reference)
		_, err = tx.NewUpdate().
			Model((*models.Publisher)(nil)).
			Set("parent_id = ?", targetID).
			Where("parent_id = ? AND id != ?", sourceID, targetID).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		// If source was a child of target, clear that to avoid issues during deletion
		_, err = tx.NewUpdate().
			Model((*models.Publisher)(nil)).
			Set("parent_id = NULL").
			Where("id = ? AND parent_id = ?", sourceID, targetID).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		if err := aliases.TransferAliasesOnMerge(ctx, tx, aliases.PublisherConfig, sourceID, targetID); err != nil {
			return err
		}

		// Delete the source publisher
		_, err = tx.NewDelete().
			Model((*models.Publisher)(nil)).
			Where("id = ?", sourceID).
			Exec(ctx)
		return errors.WithStack(err)
	})
}

// CleanupOrphanedPublishers deletes publishers with no file associations and
// no children, returning the IDs of deleted publishers. Callers must pass the
// returned IDs to searchService.DeleteFromPublisherIndex to keep publishers_fts
// in sync. Publishers that serve as parents in the hierarchy are preserved even
// if they have no direct file associations.
func (svc *Service) CleanupOrphanedPublishers(ctx context.Context) ([]int, error) {
	deletedIDs := []int{}
	// What an import has found or created and not linked yet is left
	// alone (orphanguard).
	err := orphanguard.Exclude(svc.db, orphanguard.Publisher, func(pinned []int) error {
		q := svc.db.NewDelete().
			Model((*models.Publisher)(nil)).
			Where("id NOT IN (SELECT DISTINCT publisher_id FROM files WHERE publisher_id IS NOT NULL)").
			Where("id NOT IN (SELECT DISTINCT parent_id FROM publishers WHERE parent_id IS NOT NULL)")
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

// SetParent and ValidateNoCycle return these for a parent the hierarchy
// cannot accept, which the handlers render as a 422. A publisher that does
// not exist is errcodes.NotFound instead.
var (
	ErrInvalidParent      = errors.New("invalid parent: parent_id must be a positive integer")
	ErrParentOtherLibrary = errors.New("parent publisher must be in the same library")
	ErrParentCycle        = errors.New("cannot set parent: would create a cycle")
)

// SetParent sets or clears the parent of a publisher. If parentID is non-nil,
// it validates that setting the parent would not create a cycle.
func (svc *Service) SetParent(ctx context.Context, publisherID int, parentID *int) error {
	if parentID != nil {
		if *parentID <= 0 {
			return ErrInvalidParent
		}

		// Verify parent is in the same library as the child. Each side names
		// itself when it is missing, so the caller can tell which one it was.
		child, err := svc.RetrievePublisher(ctx, RetrievePublisherOptions{ID: &publisherID})
		if errors.Is(err, errcodes.NotFound("Publisher")) {
			return errcodes.NotFound("Child publisher")
		}
		if err != nil {
			return err
		}
		parent, err := svc.RetrievePublisher(ctx, RetrievePublisherOptions{ID: parentID})
		if errors.Is(err, errcodes.NotFound("Publisher")) {
			return errcodes.NotFound("Parent publisher")
		}
		if err != nil {
			return err
		}
		if child.LibraryID != parent.LibraryID {
			return ErrParentOtherLibrary
		}

		if err := svc.ValidateNoCycle(ctx, publisherID, *parentID); err != nil {
			return err
		}
	}

	publisher := &models.Publisher{ID: publisherID, ParentID: parentID}
	_, err := svc.db.NewUpdate().
		Model(publisher).
		Column("parent_id").
		WherePK().
		Exec(ctx)
	return errors.WithStack(err)
}

// ValidateNoCycle walks the ancestor chain of proposedParentID and rejects the
// operation if publisherID is found (which would create a cycle). It also
// rejects self-references (publisherID == proposedParentID).
func (svc *Service) ValidateNoCycle(ctx context.Context, publisherID, proposedParentID int) error {
	if publisherID == proposedParentID {
		return ErrParentCycle
	}

	// Walk up from proposedParentID to check for cycles
	currentID := proposedParentID
	visited := map[int]bool{publisherID: true}

	for {
		if visited[currentID] {
			return ErrParentCycle
		}
		visited[currentID] = true

		var parentID *int
		err := svc.db.NewSelect().
			Model((*models.Publisher)(nil)).
			Column("parent_id").
			Where("id = ?", currentID).
			Scan(ctx, &parentID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errcodes.NotFound("Parent publisher")
			}
			return errors.WithStack(err)
		}
		if parentID == nil {
			break
		}
		currentID = *parentID
	}

	return nil
}

// GetAncestors returns the ancestor chain for a publisher, ordered from
// immediate parent to root.
func (svc *Service) GetAncestors(ctx context.Context, publisherID int) ([]*models.Publisher, error) {
	// First get the publisher's parent_id
	var parentID *int
	err := svc.db.NewSelect().
		Model((*models.Publisher)(nil)).
		Column("parent_id").
		Where("id = ?", publisherID).
		Scan(ctx, &parentID)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	var ancestors []*models.Publisher
	visited := map[int]bool{publisherID: true}

	currentID := parentID
	for currentID != nil {
		if visited[*currentID] {
			break // Safety: prevent infinite loop on corrupt data
		}
		visited[*currentID] = true

		ancestor := &models.Publisher{}
		err := svc.db.NewSelect().
			Model(ancestor).
			Where("pub.id = ?", *currentID).
			Scan(ctx)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		ancestors = append(ancestors, ancestor)
		currentID = ancestor.ParentID
	}

	return ancestors, nil
}

// GetChildren returns the direct children of a publisher with their file counts.
func (svc *Service) GetChildren(ctx context.Context, publisherID int) ([]*models.Publisher, error) {
	var children []*models.Publisher

	err := svc.db.NewSelect().
		Model(&children).
		Where("pub.parent_id = ?", publisherID).
		ColumnExpr("pub.*").
		ColumnExpr("(SELECT COUNT(*) FROM files WHERE files.publisher_id = pub.id) AS file_count").
		Order("pub.name ASC").
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	return children, nil
}

// GetDescendantFileCount returns the count of files attached to any descendant
// of the given publisher (not including the publisher's own direct files).
func (svc *Service) GetDescendantFileCount(ctx context.Context, publisherID int) (int, error) {
	descendantIDs, err := svc.GetDescendantIDs(ctx, publisherID)
	if err != nil {
		return 0, err
	}
	return svc.GetFileCountForPublisherIDs(ctx, descendantIDs)
}

// GetFileCountForPublisherIDs returns the count of files attached to any of the
// given publisher IDs. Useful when descendant IDs have already been computed.
func (svc *Service) GetFileCountForPublisherIDs(ctx context.Context, publisherIDs []int) (int, error) {
	if len(publisherIDs) == 0 {
		return 0, nil
	}

	count, err := svc.db.NewSelect().
		Model((*models.File)(nil)).
		Where("publisher_id IN (?)", bun.List(publisherIDs)).
		Count(ctx)
	return int(count), errors.WithStack(err)
}

// GetDescendantPublisherCount returns the count of all publishers in the
// subtree rooted at publisherID (not including the publisher itself).
func (svc *Service) GetDescendantPublisherCount(ctx context.Context, publisherID int) (int, error) {
	descendantIDs, err := svc.GetDescendantIDs(ctx, publisherID)
	if err != nil {
		return 0, err
	}
	return len(descendantIDs), nil
}

// GetDescendantIDs returns all descendant IDs of a publisher (children,
// grandchildren, etc.) using a breadth-first traversal.
func (svc *Service) GetDescendantIDs(ctx context.Context, publisherID int) ([]int, error) {
	var descendants []int
	queue := []int{publisherID}
	visited := map[int]bool{publisherID: true}

	for len(queue) > 0 {
		currentID := queue[0]
		queue = queue[1:]

		var childIDs []int
		err := svc.db.NewSelect().
			Model((*models.Publisher)(nil)).
			Column("id").
			Where("parent_id = ?", currentID).
			Scan(ctx, &childIDs)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		for _, childID := range childIDs {
			if visited[childID] {
				continue // Safety: prevent infinite loop on corrupt circular data
			}
			visited[childID] = true
			descendants = append(descendants, childID)
			queue = append(queue, childID)
		}
	}

	return descendants, nil
}

// descendantIDsSubquery returns a raw SQL expression that computes all publisher IDs
// in the subtree rooted at the given publisherID (inclusive of the root itself).
// Uses a recursive CTE to traverse the publisher hierarchy. UNION, not UNION
// ALL, so the walk stops on corrupt circular data instead of looping forever.
func descendantIDsSubquery() string {
	return `SELECT id FROM (
		WITH RECURSIVE publisher_tree(id) AS (
			SELECT ?
			UNION
			SELECT p.id FROM publishers p JOIN publisher_tree pt ON p.parent_id = pt.id
		)
		SELECT id FROM publisher_tree
	)`
}
