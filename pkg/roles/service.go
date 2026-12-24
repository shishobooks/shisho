package roles

import (
	"context"
	"database/sql"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// ValidResources contains all valid resource names.
var ValidResources = []string{
	models.ResourceLibraries,
	models.ResourceBooks,
	models.ResourcePeople,
	models.ResourceSeries,
	models.ResourceUsers,
	models.ResourceJobs,
	models.ResourceConfig,
	models.ResourceShares,
	models.ResourceUploads,
}

// writeOnlyResources are resources with nothing to read, which take only
// write.
var writeOnlyResources = map[string]bool{
	models.ResourceUploads: true,
}

// ValidOperations contains all valid operation names.
var ValidOperations = []string{
	models.OperationRead,
	models.OperationWrite,
}

// Service handles role operations.
type Service struct {
	db *bun.DB
}

// NewService creates a new roles service.
func NewService(db *bun.DB) *Service {
	return &Service{db: db}
}

// validatePermission checks if a permission is valid.
func validatePermission(resource, operation string) error {
	validResource := false
	for _, r := range ValidResources {
		if r == resource {
			validResource = true
			break
		}
	}
	if !validResource {
		return errcodes.ValidationError("Invalid resource: " + resource)
	}

	validOperation := false
	for _, o := range ValidOperations {
		if o == operation {
			validOperation = true
			break
		}
	}
	if !validOperation {
		return errcodes.ValidationError("Invalid operation: " + operation)
	}
	if writeOnlyResources[resource] && operation != models.OperationWrite {
		return errcodes.ValidationError("Invalid operation for " + resource + ": " + operation)
	}

	return nil
}

// errRoleNameTaken is the 422 for a create or rename to a name another role
// already has.
func errRoleNameTaken() error {
	return errcodes.ValidationError("Role name already exists")
}

// descriptionOrNone stores an empty description as none.
func descriptionOrNone(description string) *string {
	if description == "" {
		return nil
	}
	return &description
}

// CreateOptions holds the new role.
type CreateOptions struct {
	Name string
	// Description is optional; empty stores none.
	Description string
	Permissions []PermissionInput
}

// Create creates a new role.
func (s *Service) Create(ctx context.Context, opts CreateOptions) (*models.Role, error) {
	// Check if name already exists
	exists, err := s.db.NewSelect().
		Model((*models.Role)(nil)).
		Where("name = ? COLLATE NOCASE", opts.Name).
		Exists(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if exists {
		return nil, errRoleNameTaken()
	}

	// Validate permissions
	for _, p := range opts.Permissions {
		if err := validatePermission(p.Resource, p.Operation); err != nil {
			return nil, err
		}
	}

	// Create role
	now := time.Now()
	role := &models.Role{
		CreatedAt:   now,
		UpdatedAt:   now,
		Name:        opts.Name,
		Description: descriptionOrNone(opts.Description),
		IsSystem:    false,
	}

	_, err = s.db.NewInsert().Model(role).Exec(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	// Create permissions
	for _, p := range opts.Permissions {
		perm := &models.Permission{
			RoleID:    role.ID,
			Resource:  p.Resource,
			Operation: p.Operation,
		}
		_, err = s.db.NewInsert().Model(perm).Exec(ctx)
		if err != nil {
			return nil, errors.WithStack(err)
		}
	}

	// Reload with relations
	return s.Retrieve(ctx, role.ID)
}

// Retrieve gets a role by ID.
func (s *Service) Retrieve(ctx context.Context, id int) (*models.Role, error) {
	role := &models.Role{}
	err := s.db.NewSelect().
		Model(role).
		Relation("Permissions").
		Where("r.id = ?", id).
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errcodes.NotFound("Role")
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return role, nil
}

// ListOptions contains options for listing roles.
type ListOptions struct {
	Limit  int
	Offset int
}

// List returns a paginated list of roles.
func (s *Service) List(ctx context.Context, opts ListOptions) ([]*models.Role, int, error) {
	roles := []*models.Role{}

	query := s.db.NewSelect().
		Model(&roles).
		Relation("Permissions").
		Order("r.id ASC")

	if opts.Limit > 0 {
		query = query.Limit(int64(opts.Limit))
	}
	if opts.Offset > 0 {
		query = query.Offset(int64(opts.Offset))
	}

	total, err := query.ScanAndCount(ctx)
	if err != nil {
		return nil, 0, errors.WithStack(err)
	}

	return roles, int(total), nil
}

// UpdateOptions holds what Update changes. A nil field is left alone.
type UpdateOptions struct {
	Name *string
	// Description clears the description when empty.
	Description *string
	// Permissions replaces every permission the role has.
	Permissions *[]PermissionInput
}

// Update updates a role's name, description, and permissions.
func (s *Service) Update(ctx context.Context, id int, opts UpdateOptions) (*models.Role, error) {
	role, err := s.Retrieve(ctx, id)
	if err != nil {
		return nil, err
	}

	if role.IsSystem && opts.Name != nil {
		return nil, errcodes.Forbidden("Cannot rename system roles")
	}

	var columns []string
	if opts.Name != nil && *opts.Name != role.Name {
		// Check if new name already exists
		exists, err := s.db.NewSelect().
			Model((*models.Role)(nil)).
			Where("name = ? COLLATE NOCASE", *opts.Name).
			Where("id != ?", id).
			Exists(ctx)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		if exists {
			return nil, errRoleNameTaken()
		}

		role.Name = *opts.Name
		columns = append(columns, "name")
	}

	if opts.Description != nil {
		role.Description = descriptionOrNone(*opts.Description)
		columns = append(columns, "description")
	}

	if opts.Permissions != nil {
		for _, p := range *opts.Permissions {
			if err := validatePermission(p.Resource, p.Operation); err != nil {
				return nil, err
			}
		}
	}

	if len(columns) == 0 && opts.Permissions == nil {
		return role, nil
	}

	// Replace permissions and write the role in one transaction so a failed
	// write cannot leave new permissions under the old name (or vice versa).
	// A permissions change is a change to the role, so it bumps updated_at
	// even when the name is unchanged.
	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if opts.Permissions != nil {
			_, err := tx.NewDelete().
				Model((*models.Permission)(nil)).
				Where("role_id = ?", id).
				Exec(ctx)
			if err != nil {
				return errors.WithStack(err)
			}

			for _, p := range *opts.Permissions {
				perm := &models.Permission{
					RoleID:    id,
					Resource:  p.Resource,
					Operation: p.Operation,
				}
				if _, err := tx.NewInsert().Model(perm).Exec(ctx); err != nil {
					return errors.WithStack(err)
				}
			}
		}

		role.UpdatedAt = time.Now()
		_, err := tx.NewUpdate().
			Model(role).
			Column(append(columns, "updated_at")...).
			WherePK().
			Exec(ctx)
		return errors.WithStack(err)
	})
	if err != nil {
		return nil, err
	}

	return s.Retrieve(ctx, id)
}

// Delete deletes a non-system role.
func (s *Service) Delete(ctx context.Context, id int) error {
	role, err := s.Retrieve(ctx, id)
	if err != nil {
		return err
	}

	if role.IsSystem {
		return errcodes.Forbidden("Cannot delete system roles")
	}

	// Check if any users have this role
	count, err := s.db.NewSelect().
		Model((*models.User)(nil)).
		Where("role_id = ?", id).
		Count(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	if count > 0 {
		return errcodes.InvalidState("Cannot delete role that is assigned to users")
	}

	// Delete role (permissions are deleted via CASCADE)
	_, err = s.db.NewDelete().
		Model((*models.Role)(nil)).
		Where("id = ?", id).
		Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}

	return nil
}
