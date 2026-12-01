package aliases

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/database"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/uptrace/bun"
)

type Service struct {
	db *bun.DB
}

func NewService(db *bun.DB) *Service {
	return &Service{db: db}
}

type ResourceConfig struct {
	AliasTable    string
	ResourceFK    string
	ResourceTable string
}

// FindResourceIDByAlias looks up a resource ID by checking alias names (case-insensitive).
// Returns the resource ID if found, or sql.ErrNoRows if no alias matches.
func FindResourceIDByAlias(ctx context.Context, db bun.IDB, cfg ResourceConfig, name string, libraryID int) (int, error) {
	var resourceID int
	err := db.NewSelect().
		TableExpr(cfg.AliasTable).
		Column(cfg.ResourceFK).
		Where("name = ? COLLATE NOCASE AND library_id = ?", name, libraryID).
		Limit(1).
		Scan(ctx, &resourceID)
	if err != nil {
		return 0, err
	}
	return resourceID, nil
}

// FindCanonical returns the id and stored name of the resource that name
// refers to in the library, matching it the way the find-or-create lookups
// do: the resource's own name first, then its Aliases, both
// case-insensitively. It never creates anything, so callers can show what
// saving name would attach. It returns sql.ErrNoRows when nothing matches.
func (svc *Service) FindCanonical(ctx context.Context, cfg ResourceConfig, name string, libraryID int) (int, string, error) {
	name = strings.TrimSpace(name)
	var id int
	var canonical string
	err := svc.db.NewSelect().
		TableExpr(cfg.ResourceTable).
		Column("id", "name").
		Where("name = ? COLLATE NOCASE AND library_id = ?", name, libraryID).
		Limit(1).
		Scan(ctx, &id, &canonical)
	if err == nil {
		return id, canonical, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, "", errors.WithStack(err)
	}
	err = svc.db.NewSelect().
		TableExpr(cfg.AliasTable+" AS a").
		Join("JOIN "+cfg.ResourceTable+" AS r ON r.id = a."+cfg.ResourceFK).
		ColumnExpr("r.id, r.name").
		Where("a.name = ? COLLATE NOCASE AND a.library_id = ?", name, libraryID).
		Limit(1).
		Scan(ctx, &id, &canonical)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, "", err
		}
		return 0, "", errors.WithStack(err)
	}
	return id, canonical, nil
}

func (svc *Service) ListAliases(ctx context.Context, cfg ResourceConfig, resourceID int) ([]string, error) {
	var names []string
	err := svc.db.NewSelect().
		TableExpr(cfg.AliasTable).
		Column("name").
		Where(cfg.ResourceFK+" = ?", resourceID).
		Order("name ASC").
		Scan(ctx, &names)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if names == nil {
		return []string{}, nil
	}
	return names, nil
}

func (svc *Service) AddAlias(ctx context.Context, cfg ResourceConfig, resourceID int, name string, libraryID int) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errcodes.ValidationError("Alias name cannot be empty")
	}

	var primaryName string
	err := svc.db.NewSelect().
		TableExpr(cfg.ResourceTable).
		Column("name").
		Where("id = ?", resourceID).
		Scan(ctx, &primaryName)
	if err != nil {
		return errors.WithStack(err)
	}
	if strings.EqualFold(name, primaryName) {
		return errcodes.ValidationError("Alias cannot match the resource's own name")
	}

	var conflictCount int64
	conflictCount, err = svc.db.NewSelect().
		TableExpr(cfg.ResourceTable).
		Where("name = ? COLLATE NOCASE AND library_id = ?", name, libraryID).
		Count(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	if conflictCount > 0 {
		return errcodes.ValidationError("Alias conflicts with an existing name")
	}

	var aliasCount int64
	aliasCount, err = svc.db.NewSelect().
		TableExpr(cfg.AliasTable).
		Where("name = ? COLLATE NOCASE AND library_id = ?", name, libraryID).
		Count(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	if aliasCount > 0 {
		return errcodes.ValidationError("Alias conflicts with an existing alias")
	}

	_, err = svc.db.NewRaw(
		"INSERT INTO "+cfg.AliasTable+" (created_at, "+cfg.ResourceFK+", name, library_id) VALUES (?, ?, ?, ?)",
		time.Now(), resourceID, name, libraryID,
	).Exec(ctx)
	if err != nil {
		if database.IsUniqueViolation(err) {
			return errcodes.ValidationError("Alias conflicts with an existing alias")
		}
		return errors.WithStack(err)
	}

	return nil
}

func (svc *Service) RemoveAlias(ctx context.Context, cfg ResourceConfig, resourceID int, name string) error {
	_, err := svc.db.NewDelete().
		TableExpr(cfg.AliasTable).
		Where(cfg.ResourceFK+" = ? AND name = ? COLLATE NOCASE", resourceID, name).
		Exec(ctx)
	return errors.WithStack(err)
}

func (svc *Service) RemoveAllAliases(ctx context.Context, cfg ResourceConfig, resourceID int) error {
	_, err := svc.db.NewDelete().
		TableExpr(cfg.AliasTable).
		Where(cfg.ResourceFK+" = ?", resourceID).
		Exec(ctx)
	return errors.WithStack(err)
}

// TransferAliasesOnMerge reassigns the source resource's aliases to the target
// and adds the source's primary name as a new alias of the target, owned by the
// target's Library. Duplicates (case-insensitive match against the target's
// primary name or existing aliases) are silently left for CASCADE to clean up
// when the source is deleted. When the source's name is already an alias of a
// third resource in the target's Library, that alias stays where it is and the
// target does not get it, since the alias table allows each name once per
// Library. Accepts bun.IDB so it works inside a transaction.
func TransferAliasesOnMerge(ctx context.Context, db bun.IDB, cfg ResourceConfig, sourceID, targetID int) error {
	var targetName string
	var targetLibraryID int
	err := db.NewSelect().
		TableExpr(cfg.ResourceTable).
		Column("name", "library_id").
		Where("id = ?", targetID).
		Scan(ctx, &targetName, &targetLibraryID)
	if err != nil {
		return errors.WithStack(err)
	}

	var targetAliases []string
	err = db.NewSelect().
		TableExpr(cfg.AliasTable).
		Column("name").
		Where(cfg.ResourceFK+" = ?", targetID).
		Scan(ctx, &targetAliases)
	if err != nil {
		return errors.WithStack(err)
	}

	existing := make(map[string]bool, 1+len(targetAliases))
	existing[strings.ToLower(targetName)] = true
	for _, a := range targetAliases {
		existing[strings.ToLower(a)] = true
	}

	var sourceAliases []string
	err = db.NewSelect().
		TableExpr(cfg.AliasTable).
		Column("name").
		Where(cfg.ResourceFK+" = ?", sourceID).
		Scan(ctx, &sourceAliases)
	if err != nil {
		return errors.WithStack(err)
	}

	for _, name := range sourceAliases {
		if existing[strings.ToLower(name)] {
			continue
		}
		existing[strings.ToLower(name)] = true
		_, err = db.NewRaw(
			"UPDATE "+cfg.AliasTable+" SET "+cfg.ResourceFK+" = ? WHERE "+cfg.ResourceFK+" = ? AND name = ? COLLATE NOCASE",
			targetID, sourceID, name,
		).Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}
	}

	var sourceName string
	err = db.NewSelect().
		TableExpr(cfg.ResourceTable).
		Column("name").
		Where("id = ?", sourceID).
		Scan(ctx, &sourceName)
	if err != nil {
		return errors.WithStack(err)
	}

	if existing[strings.ToLower(sourceName)] {
		return nil
	}

	// A third resource may already hold the name as an alias. The source's
	// own aliases were moved above, so any remaining match belongs to
	// another resource.
	taken, err := db.NewSelect().
		TableExpr(cfg.AliasTable).
		Where("name = ? COLLATE NOCASE AND library_id = ?", sourceName, targetLibraryID).
		Where(cfg.ResourceFK+" != ?", sourceID).
		Exists(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	if taken {
		return nil
	}

	_, err = db.NewRaw(
		"INSERT INTO "+cfg.AliasTable+" (created_at, "+cfg.ResourceFK+", name, library_id) VALUES (?, ?, ?, ?)",
		time.Now(), targetID, sourceName, targetLibraryID,
	).Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}

	return nil
}

func (svc *Service) SyncAliases(ctx context.Context, cfg ResourceConfig, resourceID int, libraryID int, desired []string) error {
	current, err := svc.ListAliases(ctx, cfg, resourceID)
	if err != nil {
		return err
	}

	currentSet := make(map[string]bool, len(current))
	for _, a := range current {
		currentSet[strings.ToLower(a)] = true
	}

	desiredSet := make(map[string]bool, len(desired))
	for _, a := range desired {
		desiredSet[strings.ToLower(strings.TrimSpace(a))] = true
	}

	for _, a := range current {
		if !desiredSet[strings.ToLower(a)] {
			if err := svc.RemoveAlias(ctx, cfg, resourceID, a); err != nil {
				return err
			}
		}
	}

	for _, a := range desired {
		trimmed := strings.TrimSpace(a)
		if trimmed == "" {
			continue
		}
		lower := strings.ToLower(trimmed)
		if !currentSet[lower] {
			if err := svc.AddAlias(ctx, cfg, resourceID, trimmed, libraryID); err != nil {
				return err
			}
			currentSet[lower] = true
		}
	}

	return nil
}
