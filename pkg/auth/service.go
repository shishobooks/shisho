package auth

import (
	"context"
	"database/sql"
	"net/http"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/httputil"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
	"golang.org/x/crypto/bcrypt"
)

const (
	// BcryptCost is the cost factor for bcrypt hashing.
	BcryptCost = 12
)

// bcryptCost is BcryptCost, or bcrypt's minimum in test binaries, where cost
// 12 takes seconds per hash under -race. Checking a password reads the cost
// from its hash, so the lower cost changes nothing else.
func bcryptCost() int {
	if testing.Testing() {
		return bcrypt.MinCost
	}
	return BcryptCost
}

// JWTClaims represents the claims in a JWT token.
type JWTClaims struct {
	UserID   int    `json:"user_id"`
	Username string `json:"username"`
	jwt.RegisteredClaims
}

// Service handles authentication operations.
type Service struct {
	db              *bun.DB
	jwtSecret       []byte
	sessionDuration time.Duration
	cookieName      string
}

// ServiceOption configures optional Service behavior.
type ServiceOption func(*Service)

// WithCookieNamespace makes the session cookie name SessionCookieName(namespace).
func WithCookieNamespace(namespace string) ServiceOption {
	return func(s *Service) {
		s.cookieName = SessionCookieName(namespace)
	}
}

// NewService creates a new auth service.
func NewService(db *bun.DB, jwtSecret string, sessionDuration time.Duration, opts ...ServiceOption) *Service {
	s := &Service{
		db:              db,
		jwtSecret:       []byte(jwtSecret),
		sessionDuration: sessionDuration,
		cookieName:      CookieName,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// CountUsers returns the total number of users.
func (s *Service) CountUsers(ctx context.Context) (int, error) {
	count, err := s.db.NewSelect().Model((*models.User)(nil)).Count(ctx)
	if err != nil {
		return 0, errors.WithStack(err)
	}
	return int(count), nil
}

// Authenticate validates credentials and returns the user if valid.
func (s *Service) Authenticate(ctx context.Context, username, password string) (*models.User, error) {
	user, err := LoadUser(ctx, s.db, LoadUserOptions{Username: &username})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errInvalidCredentials()
	}
	if err != nil {
		return nil, err
	}

	err = bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password))
	if err != nil {
		return nil, errInvalidCredentials()
	}

	return user, nil
}

// GenerateToken creates a new JWT token for the user.
func (s *Service) GenerateToken(user *models.User) (string, error) {
	now := time.Now()
	claims := JWTClaims{
		UserID:   user.ID,
		Username: user.Username,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(now.Add(s.sessionDuration)),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signedToken, err := token.SignedString(s.jwtSecret)
	if err != nil {
		return "", errors.WithStack(err)
	}

	return signedToken, nil
}

// ValidateToken validates a JWT token and returns the claims.
func (s *Service) ValidateToken(tokenString string) (*JWTClaims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &JWTClaims{}, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return s.jwtSecret, nil
	})
	if err != nil {
		return nil, errors.WithStack(err)
	}

	claims, ok := token.Claims.(*JWTClaims)
	if !ok || !token.Valid {
		return nil, errors.New("invalid token")
	}

	return claims, nil
}

// GetUserByID retrieves an active user by ID with relations for a session.
// A missing or deactivated user is errcodes.UserInactive; any other failure
// is returned as is, so callers report it as a server fault.
func (s *Service) GetUserByID(ctx context.Context, id int) (*models.User, error) {
	user, err := LoadUser(ctx, s.db, LoadUserOptions{ID: &id})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errcodes.UserInactive()
	}
	if err != nil {
		return nil, err
	}
	return user, nil
}

// errInvalidCredentials is the 401 for an unknown username or a wrong
// password. Both read the same so a login cannot probe for usernames.
func errInvalidCredentials() error {
	return errcodes.Unauthorized("Invalid username or password")
}

// errSetupCompleted is the 403 for a setup request after the first user
// exists. The setup handler checks it before binding and CreateFirstAdmin
// checks it again, so both report the same message.
func errSetupCompleted() error {
	return errcodes.Forbidden("Setup has already been completed")
}

// CreateFirstAdmin creates the first admin user during setup.
func (s *Service) CreateFirstAdmin(ctx context.Context, username string, email *string, password string) (*models.User, error) {
	// Check if any users exist
	count, err := s.CountUsers(ctx)
	if err != nil {
		return nil, err
	}
	if count > 0 {
		return nil, errSetupCompleted()
	}

	// Get admin role
	role := &models.Role{}
	err = s.db.NewSelect().
		Model(role).
		Where("name = ?", models.RoleAdmin).
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	// Hash password
	hashedPassword, err := HashPassword(password)
	if err != nil {
		return nil, err
	}

	// Create user
	now := time.Now()
	user := &models.User{
		CreatedAt:          now,
		UpdatedAt:          now,
		Username:           username,
		Email:              email,
		PasswordHash:       hashedPassword,
		RoleID:             role.ID,
		IsActive:           true,
		MustChangePassword: false,
		// The first admin gets Getting Started, but it doesn't open on its
		// own over their first look at the server.
		GettingStartedEnabled: true,
	}

	_, err = s.db.NewInsert().Model(user).Exec(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	// Grant access to all libraries
	access := &models.UserLibraryAccess{
		UserID:    user.ID,
		LibraryID: nil, // null = all libraries
	}
	_, err = s.db.NewInsert().Model(access).Exec(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	// Reload user with relations
	return s.GetUserByID(ctx, user.ID)
}

// ReplaceTemporaryPassword sets the password of a user whose password an
// admin set as temporary, and clears the reset. user is as Authenticate
// gave it, with the temporary password as proof: nothing changes when the
// reset was done since, an admin has set another password since, or the
// user was deactivated since, so of two sign-ins racing to replace it only
// the first does.
func (s *Service) ReplaceTemporaryPassword(ctx context.Context, user *models.User, newPassword string) error {
	hashedPassword, err := HashPassword(newPassword)
	if err != nil {
		return err
	}
	result, err := s.db.NewUpdate().
		Model((*models.User)(nil)).
		Set("password_hash = ?", hashedPassword).
		Set("must_change_password = ?", false).
		Set("updated_at = ?", time.Now()).
		Where("id = ?", user.ID).
		Where("password_hash = ?", user.PasswordHash).
		Where("must_change_password").
		Where("is_active").
		Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return errors.WithStack(err)
	}
	if changed != 1 {
		return errcodes.InvalidState("Your account was changed while you were signing in. Try signing in again.")
	}
	return nil
}

// maxPasswordBytes is as much of a password as bcrypt uses; it refuses a
// longer one.
const maxPasswordBytes = 72

// HashPassword hashes a password using bcrypt. A password longer than bcrypt
// takes is refused as the user's to fix: the validators count characters,
// and an accented letter or an emoji takes several bytes.
func HashPassword(password string) (string, error) {
	if len(password) > maxPasswordBytes {
		return "", errcodes.ValidationError("Password must be at most 72 bytes. Accented letters and emoji take more than one byte each.")
	}
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost())
	if err != nil {
		return "", errors.WithStack(err)
	}
	return string(hashedPassword), nil
}

// CheckPassword compares a password with a hash.
func CheckPassword(password, hash string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}

// StartSession signs user in on this browser: it issues a session token and
// sets it as the HTTP-only session cookie.
func (s *Service) StartSession(c echo.Context, user *models.User) error {
	token, err := s.GenerateToken(user)
	if err != nil {
		return errors.WithStack(err)
	}
	c.SetCookie(&http.Cookie{
		Name:     s.cookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(s.sessionDuration.Seconds()),
		HttpOnly: true,
		Secure:   httputil.PublicScheme(c.Request()) == "https",
		SameSite: http.SameSiteLaxMode,
	})
	return nil
}
