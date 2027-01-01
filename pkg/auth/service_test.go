package auth

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"golang.org/x/crypto/bcrypt"
)

// Bun writes a zero time.Time instead of omitting the column, so the
// table's DEFAULT CURRENT_TIMESTAMP never applies. First-run setup must set
// both timestamps itself.
func TestServiceCreateFirstAdmin_SetsTimestamps(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db, "test-jwt-secret", 30*24*time.Hour)

	user, err := svc.CreateFirstAdmin(context.Background(), "admin", nil, "securepassword123")
	require.NoError(t, err)

	assert.WithinDuration(t, time.Now(), user.CreatedAt, time.Minute)
	assert.WithinDuration(t, time.Now(), user.UpdatedAt, time.Minute)
}

// The first admin gets Getting Started, but the panel doesn't open over
// Setup on its own.
func TestServiceCreateFirstAdmin_TurnsOnGettingStartedWithoutOpeningIt(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	svc := NewService(db, "test-jwt-secret", 30*24*time.Hour)

	user, err := svc.CreateFirstAdmin(context.Background(), "admin", nil, "securepassword123")
	require.NoError(t, err)

	assert.True(t, user.GettingStartedEnabled)
	assert.False(t, user.GettingStartedAutoOpen)
}

// bcrypt uses only 72 bytes of a password and refuses a longer one, which
// is the user's to fix, not a server fault. Accented letters take two bytes
// each, so it's far fewer than 72 characters.
func TestHashPassword_RefusesOver72Bytes(t *testing.T) {
	t.Parallel()

	_, err := HashPassword(strings.Repeat("é", 36))
	require.NoError(t, err)
	_, err = HashPassword(strings.Repeat("é", 37))
	requireCode(t, err, "validation_error")
}

// The first admin's password is held to the same limit.
func TestServiceCreateFirstAdmin_RefusesAPasswordOver72Bytes(t *testing.T) {
	t.Parallel()

	svc := NewService(testdb.New(t), "test-jwt-secret", 30*24*time.Hour)
	_, err := svc.CreateFirstAdmin(context.Background(), "admin", nil, strings.Repeat("é", 37))
	requireCode(t, err, "validation_error")
}

// See bcryptCost.
func TestHashPassword_UsesMinimumCostInTests(t *testing.T) {
	t.Parallel()

	hashed, err := HashPassword("securepassword123")
	require.NoError(t, err)

	cost, err := bcrypt.Cost([]byte(hashed))
	require.NoError(t, err)
	assert.Equal(t, bcrypt.MinCost, cost)
	assert.True(t, CheckPassword("securepassword123", hashed))
}

// setUpTemporaryPassword makes the first admin, whose password is
// "temporary-password", one an admin set as temporary.
func setUpTemporaryPassword(t *testing.T) (context.Context, *bun.DB, *Service) {
	t.Helper()
	ctx := context.Background()
	db := testdb.New(t)
	svc := NewService(db, "test-jwt-secret", 30*24*time.Hour)
	_, err := svc.CreateFirstAdmin(ctx, "admin", nil, "temporary-password")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `UPDATE users SET must_change_password = TRUE, updated_at = '2020-01-01'`)
	require.NoError(t, err)
	return ctx, db, svc
}

// requireCode asserts err is the errcodes error with code.
func requireCode(t *testing.T, err error, code string) {
	t.Helper()
	var coded *errcodes.Error
	require.ErrorAs(t, err, &coded)
	assert.Equal(t, code, coded.Code)
}

// Only a reset that's due changes the password, so the second of two
// sign-ins racing to replace a temporary password is refused.
func TestServiceReplaceTemporaryPassword_OnlyWhileAResetIsDue(t *testing.T) {
	t.Parallel()
	ctx, _, svc := setUpTemporaryPassword(t)
	user, err := svc.Authenticate(ctx, "admin", "temporary-password")
	require.NoError(t, err)

	require.NoError(t, svc.ReplaceTemporaryPassword(ctx, user, "first-new-password"))
	requireCode(t, svc.ReplaceTemporaryPassword(ctx, user, "second-new-password"), "invalid_state")

	changed, err := svc.Authenticate(ctx, "admin", "first-new-password")
	require.NoError(t, err)
	assert.False(t, changed.MustChangePassword)
	assert.WithinDuration(t, time.Now(), changed.UpdatedAt, time.Minute)
	_, err = svc.Authenticate(ctx, "admin", "temporary-password")
	assert.Error(t, err)
}

// A temporary password an admin replaced with another while the sign-in
// was underway doesn't count as proof any more.
func TestServiceReplaceTemporaryPassword_NotOverANewerTemporaryOne(t *testing.T) {
	t.Parallel()
	ctx, db, svc := setUpTemporaryPassword(t)
	user, err := svc.Authenticate(ctx, "admin", "temporary-password")
	require.NoError(t, err)
	newer, err := HashPassword("newer-temporary-password")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `UPDATE users SET password_hash = ?`, newer)
	require.NoError(t, err)

	requireCode(t, svc.ReplaceTemporaryPassword(ctx, user, "a-new-password"), "invalid_state")
	_, err = svc.Authenticate(ctx, "admin", "newer-temporary-password")
	require.NoError(t, err)
}

// bcrypt uses only 72 bytes, so a longer password is refused as the
// user's to fix, not failed as the server's. Accented letters take two
// bytes each, so it's far fewer than 72 characters.
func TestServiceReplaceTemporaryPassword_RefusesOver72Bytes(t *testing.T) {
	t.Parallel()
	ctx, _, svc := setUpTemporaryPassword(t)
	user, err := svc.Authenticate(ctx, "admin", "temporary-password")
	require.NoError(t, err)

	requireCode(t, svc.ReplaceTemporaryPassword(ctx, user, strings.Repeat("é", 37)), "validation_error")
	require.NoError(t, svc.ReplaceTemporaryPassword(ctx, user, strings.Repeat("é", 36)))
}

// A failed write is the server's fault, not a reset that was no longer due.
func TestServiceReplaceTemporaryPassword_WriteFailureIsAServerError(t *testing.T) {
	t.Parallel()
	ctx, db, svc := setUpTemporaryPassword(t)
	user, err := svc.Authenticate(ctx, "admin", "temporary-password")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `CREATE TRIGGER fail_reset BEFORE UPDATE ON users BEGIN SELECT RAISE(ABORT, 'boom'); END`)
	require.NoError(t, err)

	err = svc.ReplaceTemporaryPassword(ctx, user, "a-new-password")
	require.Error(t, err)
	var coded *errcodes.Error
	assert.NotErrorAs(t, err, &coded)
	_, err = svc.Authenticate(ctx, "admin", "temporary-password")
	require.NoError(t, err)
}

// A user deactivated while signing in keeps the temporary password, as the
// sign-in it would finish can't go on.
func TestServiceReplaceTemporaryPassword_NotForADeactivatedUser(t *testing.T) {
	t.Parallel()
	ctx, db, svc := setUpTemporaryPassword(t)
	user, err := svc.Authenticate(ctx, "admin", "temporary-password")
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `UPDATE users SET is_active = FALSE`)
	require.NoError(t, err)

	requireCode(t, svc.ReplaceTemporaryPassword(ctx, user, "a-new-password"), "invalid_state")
	var mustChange bool
	require.NoError(t, db.NewRaw(`SELECT must_change_password FROM users`).Scan(ctx, &mustChange))
	assert.True(t, mustChange)
}
