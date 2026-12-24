package roles

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// backdateRole moves a role's timestamps into the past so tests can tell
// whether a later write bumped updated_at.
func backdateRole(ctx context.Context, t *testing.T, db *bun.DB, roleID int) time.Time {
	t.Helper()

	old := time.Now().Add(-48 * time.Hour)
	_, err := db.NewUpdate().
		Model((*models.Role)(nil)).
		Set("created_at = ?", old).
		Set("updated_at = ?", old).
		Where("id = ?", roleID).
		Exec(ctx)
	require.NoError(t, err)

	return old
}

// Bun writes a zero time.Time instead of omitting the column, so the
// table's DEFAULT CURRENT_TIMESTAMP never applies. Create must set both
// timestamps itself.
func TestServiceCreate_SetsTimestamps(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db)

	role, err := svc.Create(context.Background(), CreateOptions{Name: "Custom", Permissions: []PermissionInput{
		{Resource: models.ResourceBooks, Operation: models.OperationRead},
	}})
	require.NoError(t, err)

	assert.WithinDuration(t, time.Now(), role.CreatedAt, time.Minute)
	assert.WithinDuration(t, time.Now(), role.UpdatedAt, time.Minute)
}

func TestServiceUpdate_Rename_BumpsUpdatedAt(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	role, err := svc.Create(ctx, CreateOptions{Name: "Custom"})
	require.NoError(t, err)
	old := backdateRole(ctx, t, db, role.ID)

	name := "Renamed"
	updated, err := svc.Update(ctx, role.ID, UpdateOptions{Name: &name})
	require.NoError(t, err)

	assert.Equal(t, "Renamed", updated.Name)
	assert.WithinDuration(t, time.Now(), updated.UpdatedAt, time.Minute)
	assert.WithinDuration(t, old, updated.CreatedAt, time.Second)
}

func TestServiceUpdate_PermissionsOnly_BumpsUpdatedAt(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	role, err := svc.Create(ctx, CreateOptions{Name: "Custom"})
	require.NoError(t, err)
	old := backdateRole(ctx, t, db, role.ID)

	perms := []PermissionInput{{Resource: models.ResourceBooks, Operation: models.OperationRead}}
	updated, err := svc.Update(ctx, role.ID, UpdateOptions{Permissions: &perms})
	require.NoError(t, err)

	assert.Len(t, updated.Permissions, 1)
	assert.WithinDuration(t, time.Now(), updated.UpdatedAt, time.Minute)
	assert.WithinDuration(t, old, updated.CreatedAt, time.Second)
}

// Delete refuses a role that users still hold with a validation error. The
// check runs before the DELETE, so callers get this message rather than the
// raw constraint failure from users.role_id's ON DELETE RESTRICT.
func TestServiceDelete_RoleAssignedToUsers(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	role, err := svc.Create(ctx, CreateOptions{Name: "Custom", Permissions: []PermissionInput{
		{Resource: models.ResourceBooks, Operation: models.OperationRead},
	}})
	require.NoError(t, err)
	_, err = db.NewInsert().Model(&models.User{
		Username:     "holder",
		PasswordHash: "hash",
		RoleID:       role.ID,
		IsActive:     true,
	}).Exec(ctx)
	require.NoError(t, err)

	err = svc.Delete(ctx, role.ID)
	var codeErr *errcodes.Error
	require.ErrorAs(t, err, &codeErr)
	assert.Equal(t, http.StatusUnprocessableEntity, codeErr.HTTPCode)
	assert.Equal(t, "invalid_state", codeErr.Code)
	assert.Equal(t, "Cannot delete role that is assigned to users", codeErr.Message)

	stillThere, err := svc.Retrieve(ctx, role.ID)
	require.NoError(t, err)
	assert.Len(t, stillThere.Permissions, 1)

	_, err = db.NewDelete().Model((*models.User)(nil)).Where("role_id = ?", role.ID).Exec(ctx)
	require.NoError(t, err)
	require.NoError(t, svc.Delete(ctx, role.ID))
}

// Retrieve returns 404 only when the role does not exist. Any other failure,
// here a missing permissions table, is a server fault.
func TestServiceRetrieve_OnlyMissingRowIsNotFound(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	_, err := svc.Retrieve(ctx, 999999)
	var codeErr *errcodes.Error
	require.ErrorAs(t, err, &codeErr)
	assert.Equal(t, http.StatusNotFound, codeErr.HTTPCode)

	var roleID int
	require.NoError(t, db.NewRaw("SELECT id FROM roles WHERE name = ?", models.RoleAdmin).Scan(ctx, &roleID))
	_, err = db.ExecContext(ctx, "DROP TABLE permissions")
	require.NoError(t, err)

	_, err = svc.Retrieve(ctx, roleID)
	require.Error(t, err)
	assert.NotErrorAs(t, err, &codeErr, "a database fault must not render as a client error")
}

func TestServiceCreate_StoresDescription(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	described, err := svc.Create(ctx, CreateOptions{Name: "Archivist", Description: "Tidies the shelves."})
	require.NoError(t, err)
	require.NotNil(t, described.Description)
	assert.Equal(t, "Tidies the shelves.", *described.Description)

	bare, err := svc.Create(ctx, CreateOptions{Name: "Bare"})
	require.NoError(t, err)
	assert.Nil(t, bare.Description, "a role without a description stores none")
}

// A built-in role's name is fixed, but its description is the admin's to
// change, and changing only that is still a change to the role.
func TestServiceUpdate_DescriptionOnSystemRole(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	var viewerID int
	require.NoError(t, db.NewRaw("SELECT id FROM roles WHERE name = ?", models.RoleViewer).Scan(ctx, &viewerID))
	old := backdateRole(ctx, t, db, viewerID)

	description := "Only browses."
	updated, err := svc.Update(ctx, viewerID, UpdateOptions{Description: &description})
	require.NoError(t, err)
	require.NotNil(t, updated.Description)
	assert.Equal(t, "Only browses.", *updated.Description)
	assert.Equal(t, models.RoleViewer, updated.Name)
	assert.NotEmpty(t, updated.Permissions, "permissions are left alone")
	assert.WithinDuration(t, time.Now(), updated.UpdatedAt, time.Minute)
	assert.WithinDuration(t, old, updated.CreatedAt, time.Second)

	name := "Reader"
	_, err = svc.Update(ctx, viewerID, UpdateOptions{Name: &name})
	var codeErr *errcodes.Error
	require.ErrorAs(t, err, &codeErr)
	assert.Equal(t, http.StatusForbidden, codeErr.HTTPCode, "its name still can't change")
}

func TestServiceUpdate_EmptyDescriptionClearsIt(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	role, err := svc.Create(ctx, CreateOptions{Name: "Archivist", Description: "Tidies the shelves."})
	require.NoError(t, err)

	empty := ""
	updated, err := svc.Update(ctx, role.ID, UpdateOptions{Description: &empty})
	require.NoError(t, err)
	assert.Nil(t, updated.Description)

	untouched, err := svc.Update(ctx, role.ID, UpdateOptions{})
	require.NoError(t, err)
	assert.Nil(t, untouched.Description)
}

// Uploading has nothing to read, so a role can only be given its write.
func TestServiceCreate_UploadsTakesOnlyWrite(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db)
	ctx := context.Background()

	_, err := svc.Create(ctx, CreateOptions{Name: "Reader", Permissions: []PermissionInput{
		{Resource: models.ResourceUploads, Operation: models.OperationRead},
	}})
	var codeErr *errcodes.Error
	require.ErrorAs(t, err, &codeErr)
	assert.Equal(t, http.StatusUnprocessableEntity, codeErr.HTTPCode)

	role, err := svc.Create(ctx, CreateOptions{Name: "Uploader", Permissions: []PermissionInput{
		{Resource: models.ResourceUploads, Operation: models.OperationWrite},
	}})
	require.NoError(t, err)
	assert.True(t, role.HasPermission(models.ResourceUploads, models.OperationWrite))
}
