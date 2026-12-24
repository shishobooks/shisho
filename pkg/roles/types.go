package roles

import "github.com/shishobooks/shisho/pkg/models"

// ListRolesResponse is the list-endpoint envelope.
type ListRolesResponse struct {
	Items []*models.Role `json:"items" tstype:"Role[]"`
	Total int            `json:"total"`
}

// PermissionInput represents a permission to grant to a role.
type PermissionInput struct {
	Resource  string `json:"resource" validate:"required"`
	Operation string `json:"operation" validate:"required"`
}

// MaxRoleDescriptionLength is the most characters a role's description
// holds. The payloads' validate tags repeat it.
const MaxRoleDescriptionLength = 200

// CreateRolePayload represents the request body for creating a role.
type CreateRolePayload struct {
	Name string `json:"name" validate:"required,min=1,max=50"`
	// Description is optional; empty stores none.
	Description string            `json:"description,omitempty" mod:"trim" validate:"max=200"`
	Permissions []PermissionInput `json:"permissions"`
}

// UpdateRolePayload represents the request body for updating a role.
type UpdateRolePayload struct {
	Name *string `json:"name" validate:"omitempty,min=1,max=50"`
	// Description is left alone when omitted, and cleared when empty. Built-in
	// roles accept it even though they refuse a new name.
	Description *string `json:"description,omitempty" mod:"trim" validate:"omitempty,max=200"`
	// Permissions replaces every permission the role has when sent, so an
	// empty list takes them all away. Omitted, they're left alone.
	Permissions []PermissionInput `json:"permissions,omitempty"`
}

// ListRolesQuery represents the query parameters for listing roles.
type ListRolesQuery struct {
	Limit  int `query:"limit" json:"limit,omitempty" default:"50" validate:"min=1,max=100"`
	Offset int `query:"offset" json:"offset,omitempty" default:"0" validate:"min=0"`
}
