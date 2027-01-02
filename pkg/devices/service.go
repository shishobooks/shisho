package devices

import (
	"context"
	"crypto/md5" //nolint:gosec // KOReader's protocol sends the password's MD5.
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"time"

	"github.com/google/uuid"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/delivery"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// ErrNotFound is returned when a Device does not exist or is not the
// caller's.
var ErrNotFound = errors.New("device not found")

// ErrManagedByApp is returned for a change to what a Shisho app Device's
// installation owns: its type, its credential, which only the app holds,
// and the scope and Delivery Rules it doesn't have (ADR 0022).
var ErrManagedByApp = errors.New("the Shisho app manages this")

type Service struct {
	db *bun.DB
}

func NewService(db *bun.DB) *Service {
	return &Service{db: db}
}

// newCredential returns a credential no Device holds yet, the length a
// Device of deviceType uses.
func (s *Service) newCredential(ctx context.Context, tx bun.IDB, deviceType string) (string, error) {
	length := credentialLength
	if deviceType == DeviceTypeShishoApp {
		length = appCredentialLength
	}
	for range 10 {
		credential, err := generateCredentialOfLength(length)
		if err != nil {
			return "", err
		}
		exists, err := tx.NewSelect().Model((*Device)(nil)).Where("credential = ?", credential).Exists(ctx)
		if err != nil {
			return "", errors.WithStack(err)
		}
		if !exists {
			return credential, nil
		}
	}
	return "", errors.New("could not generate a unique device credential")
}

// Create adds a Device for userID with every connection its type can use.
func (s *Service) Create(ctx context.Context, userID int, name, deviceType string) (*Device, error) {
	now := time.Now()
	device := &Device{
		ID:         uuid.New().String(),
		UserID:     userID,
		Name:       name,
		DeviceType: deviceType,
		ScopeType:  ScopeAll,
		// Devices of a type with a preset, such as a Kobo, work as soon
		// as they're added; the others follow the owner's default.
		DeliveryRulesMode: startingRulesMode(deviceType),
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	if err := s.insert(ctx, device); err != nil {
		return nil, err
	}
	return device, nil
}

// insert gives device a new credential and saves it.
func (s *Service) insert(ctx context.Context, device *Device) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		credential, err := s.newCredential(ctx, tx, device.DeviceType)
		if err != nil {
			return err
		}
		device.Credential = credential
		_, err = tx.NewInsert().Model(device).Exec(ctx)
		return errors.WithStack(err)
	})
}

// AppDeviceOptions describes the Shisho app installation signing in.
type AppDeviceOptions struct {
	// Name is the hardware's name, which the owner can change later.
	Name string
	// InstallationID is the installation's own id, kept across signing out
	// and back in.
	InstallationID string
	// EarlierCredentials are credentials the installation kept from before
	// that no account on it holds any more.
	EarlierCredentials []string
	AppVersion         string
	// AppPlatform is AppPlatformIOS or AppPlatformAndroid, or empty when
	// the app doesn't say.
	AppPlatform string
	// AppProtocol is the app protocol it signs in with, or 0 for none.
	AppProtocol int
}

// SignInApp returns the Shisho app Device of userID's installation signing
// in, with a new credential, keeping the name its owner may have given it so
// its Reading Sessions stay together. It takes back the Device an earlier
// credential names, signed in or not, or else the installation's newest
// signed-out one. A Device still signed in is otherwise left alone: another
// account on the installation may hold it, as after "Sign In Separately".
// With neither, or when the Device changed before it was taken, it makes a
// new one.
func (s *Service) SignInApp(ctx context.Context, userID int, opts AppDeviceOptions) (*Device, error) {
	device, err := s.appDeviceToTakeBack(ctx, userID, opts)
	if err != nil {
		return nil, err
	}
	if device == nil {
		return s.createAppDevice(ctx, userID, opts)
	}
	credential, err := s.newCredential(ctx, s.db, DeviceTypeShishoApp)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	update := s.db.NewUpdate().Model((*Device)(nil)).
		Set("credential = ?", credential).
		Set("signed_out_at = NULL").
		Set("updated_at = ?", now).
		Set("app_version = ?", opts.AppVersion)
	if opts.AppPlatform != "" {
		update = update.Set("app_platform = ?", opts.AppPlatform)
		device.AppPlatform = &opts.AppPlatform
	}
	if opts.AppProtocol > 0 {
		update = update.Set("app_protocol = ?", opts.AppProtocol)
		device.AppProtocol = &opts.AppProtocol
	}
	// Only while it still has the credential it was read with: a sign-in,
	// sign-out, or delete since then leaves it to that, and this sign-in
	// gets a new Device.
	result, err := update.Where("id = ? AND credential = ?", device.ID, device.Credential).Exec(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if taken, err := result.RowsAffected(); err != nil {
		return nil, errors.WithStack(err)
	} else if taken == 0 {
		return s.createAppDevice(ctx, userID, opts)
	}
	device.Credential = credential
	device.SignedOutAt = nil
	device.UpdatedAt = now
	device.AppVersion = &opts.AppVersion
	return device, nil
}

// appDeviceToTakeBack finds the Device SignInApp takes back, or nil.
func (s *Service) appDeviceToTakeBack(ctx context.Context, userID int, opts AppDeviceOptions) (*Device, error) {
	find := func(where string, args ...any) (*Device, error) {
		device := new(Device)
		err := s.selectDevices(device).
			Where("d.user_id = ? AND d.device_type = ? AND d.installation_id = ?", userID, DeviceTypeShishoApp, opts.InstallationID).
			Where(where, args...).
			OrderExpr("d.created_at DESC, d.id DESC").
			Limit(1).
			Scan(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, errors.WithStack(err)
		}
		return device, nil
	}
	if len(opts.EarlierCredentials) > 0 {
		device, err := find("d.credential IN (?)", bun.List(opts.EarlierCredentials))
		if device != nil || err != nil {
			return device, err
		}
	}
	return find("d.signed_out_at IS NOT NULL")
}

// SignOutApp signs a Shisho app Device out, if it still has the credential
// it was authenticated with. One that recorded Reading Sessions is kept,
// with a credential nobody holds, so they keep naming it and the
// installation's next sign-in takes it back. One that recorded none, such
// as one a sign-in made that the app then abandoned, has nothing to keep
// together and is deleted.
func (s *Service) SignOutApp(ctx context.Context, device *Device) error {
	// In one statement, so a session the journal records meanwhile keeps
	// its Device.
	sessions := s.db.NewSelect().Model((*models.ReadingSession)(nil)).
		ColumnExpr("1").
		Where("source_device_id = ?", device.ID)
	deleted, err := s.db.NewDelete().Model((*Device)(nil)).
		Where("id = ? AND credential = ?", device.ID, device.Credential).
		Where("NOT EXISTS (?)", sessions).
		Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	if gone, err := deleted.RowsAffected(); err != nil {
		return errors.WithStack(err)
	} else if gone > 0 {
		return nil
	}
	credential, err := s.newCredential(ctx, s.db, DeviceTypeShishoApp)
	if err != nil {
		return err
	}
	now := time.Now()
	_, err = s.db.NewUpdate().Model((*Device)(nil)).
		Set("credential = ?", credential).
		Set("signed_out_at = ?", now).
		Set("updated_at = ?", now).
		Where("id = ? AND credential = ?", device.ID, device.Credential).
		Exec(ctx)
	return errors.WithStack(err)
}

// createAppDevice adds a Shisho app Device for an installation signing in
// for the first time.
func (s *Service) createAppDevice(ctx context.Context, userID int, opts AppDeviceOptions) (*Device, error) {
	now := time.Now()
	device := &Device{
		ID:                uuid.New().String(),
		UserID:            userID,
		Name:              opts.Name,
		DeviceType:        DeviceTypeShishoApp,
		ScopeType:         ScopeAll,
		DeliveryRulesMode: startingRulesMode(DeviceTypeShishoApp),
		InstallationID:    &opts.InstallationID,
		AppVersion:        &opts.AppVersion,
		AppPlatform:       nilIfEmpty(opts.AppPlatform),
		AppProtocol:       nilIfZero(opts.AppProtocol),
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := s.insert(ctx, device); err != nil {
		return nil, err
	}
	return device, nil
}

// RecordApp stores the app version, platform, and protocol a Shisho app
// Device reports, each only when it differs from the one stored, in one
// write. An empty version or platform, or a protocol of 0, changes nothing.
func (s *Service) RecordApp(ctx context.Context, device *Device, version, platform string, protocol int) error {
	newVersion := version != "" && (device.AppVersion == nil || *device.AppVersion != version)
	newPlatform := platform != "" && (device.AppPlatform == nil || *device.AppPlatform != platform)
	newProtocol := protocol > 0 && (device.AppProtocol == nil || *device.AppProtocol != protocol)
	if !newVersion && !newPlatform && !newProtocol {
		return nil
	}
	update := s.db.NewUpdate().Model((*Device)(nil)).Where("id = ?", device.ID)
	if newVersion {
		update = update.Set("app_version = ?", version)
	}
	if newPlatform {
		update = update.Set("app_platform = ?", platform)
	}
	if newProtocol {
		update = update.Set("app_protocol = ?", protocol)
	}
	if _, err := update.Exec(ctx); err != nil {
		return errors.WithStack(err)
	}
	if newVersion {
		device.AppVersion = &version
	}
	if newPlatform {
		device.AppPlatform = &platform
	}
	if newProtocol {
		device.AppProtocol = &protocol
	}
	return nil
}

func nilIfEmpty(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func nilIfZero(value int) *int {
	if value == 0 {
		return nil
	}
	return &value
}

func (s *Service) selectDevices(model any) *bun.SelectQuery {
	return s.db.NewSelect().Model(model).Relation("ScopeLibrary").Relation("ScopeList")
}

// List returns userID's Devices, oldest first.
func (s *Service) List(ctx context.Context, userID int) ([]*Device, error) {
	devices := []*Device{}
	err := s.selectDevices(&devices).
		Where("d.user_id = ?", userID).
		Order("d.created_at ASC", "d.id ASC").
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return devices, nil
}

// ListAll returns every user's Devices with their owners, ordered by owner
// and then oldest first.
func (s *Service) ListAll(ctx context.Context) ([]*Device, error) {
	devices := []*Device{}
	err := s.selectDevices(&devices).
		Relation("Owner").
		Order("owner.username ASC", "d.created_at ASC", "d.id ASC").
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return devices, nil
}

// Retrieve returns userID's Device id, or ErrNotFound.
func (s *Service) Retrieve(ctx context.Context, userID int, id string) (*Device, error) {
	device := new(Device)
	err := s.selectDevices(device).
		Where("d.id = ?", id).
		Where("d.user_id = ?", userID).
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return device, nil
}

// GetByCredential returns the Device whose credential is exactly
// credential, or nil. The column compares bytes, so a credential typed in
// another case, with a hyphen, or with a lookalike letter matches nothing.
func (s *Service) GetByCredential(ctx context.Context, credential string) (*Device, error) {
	if credential == "" {
		return nil, nil
	}
	device := new(Device)
	err := s.selectDevices(device).
		Where("d.credential = ?", credential).
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return device, nil
}

// ownerID selects the id of the user signing in as username, matched as
// password sign-in matches it.
func (s *Service) ownerID(username string) *bun.SelectQuery {
	return auth.MatchUsername(s.db.NewSelect().Model((*models.User)(nil)).Column("u.id"), username)
}

// GetByOwnerCredential returns the Device of the user named username (in
// any case, as password sign-in matches it) whose credential is exactly
// credential, or nil. It compares against each of that user's Devices in
// constant time, so a guess reveals nothing about how close it came, and
// costs one query, not a bcrypt comparison.
func (s *Service) GetByOwnerCredential(ctx context.Context, username, credential string) (*Device, error) {
	if username == "" || credential == "" {
		return nil, nil
	}
	devices := []*Device{}
	err := s.selectDevices(&devices).
		Where("d.user_id = (?)", s.ownerID(username)).
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	var match *Device
	for _, device := range devices {
		if subtle.ConstantTimeCompare([]byte(device.Credential), []byte(credential)) == 1 {
			match = device
		}
	}
	return match, nil
}

// GetByOwnerCredentialMD5 returns the Device of the user named username (in
// any case) that uses connection and whose credential has the MD5 key, or nil.
// KOReader's progress sync sends only the MD5 of its password. It compares
// against every matching Device in constant time, so a guess reveals nothing
// about how close it came.
func (s *Service) GetByOwnerCredentialMD5(ctx context.Context, username, key, connection string) (*Device, error) {
	if username == "" || key == "" {
		return nil, nil
	}
	devices := []*Device{}
	err := s.selectDevices(&devices).
		Where("d.user_id = (?)", s.ownerID(username)).
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	var match *Device
	for _, device := range devices {
		sum := md5.Sum([]byte(device.Credential)) //nolint:gosec // KOReader's protocol sends the password's MD5.
		if subtle.ConstantTimeCompare([]byte(hex.EncodeToString(sum[:])), []byte(key)) == 1 && device.HasConnection(connection) {
			match = device
		}
	}
	return match, nil
}

// UpdateDeviceOptions holds the changes Update applies. A nil field is left
// unchanged. Callers check that a scope's library or list is one the owner
// can see. A new DeviceType puts the Device back on the rules that type
// starts with, since its own list may name File Types the new type can't
// receive, unless Rules says what to follow instead, and drops its pending
// KOReader pulls. A switch between CrossPoint and CrossInk, which open the
// same files and sync the same way, keeps both.
type UpdateDeviceOptions struct {
	Name       *string
	DeviceType *string
	Scope      *Scope
	Rules      *RulesChange
}

// RulesChange makes a Device follow its owner's default, follow its type's
// preset, or use Rules as its own list (Mode is a RulesMode constant).
type RulesChange struct {
	Mode  string
	Rules []delivery.Rule
}

// Update applies opts to userID's Device id, in one transaction, and returns
// it. It returns a *delivery.RulesError, before saving anything, for rules
// the Device's resulting type can't follow.
func (s *Service) Update(ctx context.Context, userID int, id string, opts UpdateDeviceOptions) (*Device, error) {
	device, err := s.Retrieve(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	if device.DeviceType == DeviceTypeShishoApp && (opts.DeviceType != nil || opts.Scope != nil || opts.Rules != nil) {
		return nil, ErrManagedByApp
	}
	if opts.DeviceType != nil && *opts.DeviceType == DeviceTypeShishoApp {
		return nil, ErrManagedByApp
	}
	resultingType := device.DeviceType
	if opts.DeviceType != nil {
		resultingType = *opts.DeviceType
	}
	if opts.Rules != nil {
		if err := CheckRules(resultingType, opts.Rules.Mode, opts.Rules.Rules); err != nil {
			return nil, err
		}
	}

	columns := []string{"updated_at"}
	if opts.Name != nil {
		device.Name = *opts.Name
		columns = append(columns, "name")
	}
	typeChanged := opts.DeviceType != nil && *opts.DeviceType != device.DeviceType
	// A reader moved between CrossPoint and CrossInk, a fork of it, opens
	// the same files and syncs the same way, so it keeps its rules and
	// pulls.
	firmwareSwitch := typeChanged && InCrossPointFamily(device.DeviceType) && InCrossPointFamily(*opts.DeviceType)
	if typeChanged {
		device.DeviceType = *opts.DeviceType
		columns = append(columns, "device_type")
	}
	if opts.Scope != nil {
		device.ScopeType = opts.Scope.Type
		device.ScopeLibraryID = opts.Scope.LibraryID
		device.ScopeListID = opts.Scope.ListID
		// A scope chosen here wins over the one in a migrated Kobo's old
		// sync URL.
		device.URLScopePending = false
		columns = append(columns, "scope_type", "scope_library_id", "scope_list_id", "url_scope_pending")
	}
	device.UpdatedAt = time.Now()

	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if _, err := tx.NewUpdate().Model(device).Column(columns...).WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		// A KOReader pull starts a sitting its next push ends. Under another
		// type, or back from one, that push ends nothing the pull began. The
		// sessions pulls already made stay.
		if typeChanged && !firmwareSwitch {
			if _, err := tx.NewDelete().Model((*models.KOReaderPull)(nil)).Where("device_id = ?", device.ID).Exec(ctx); err != nil {
				return errors.WithStack(err)
			}
		}
		switch {
		case opts.Rules != nil:
			return saveRules(ctx, tx, device, opts.Rules.Mode, opts.Rules.Rules)
		case typeChanged && !firmwareSwitch:
			return saveRules(ctx, tx, device, startingRulesMode(device.DeviceType), nil)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.Retrieve(ctx, userID, id)
}

// RegenerateCredential gives userID's Device id a new credential, so URLs
// holding the old one stop working. Its short URLs are deleted, since they
// would otherwise redirect to the new credential.
func (s *Service) RegenerateCredential(ctx context.Context, userID int, id string) (*Device, error) {
	device, err := s.Retrieve(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	if device.DeviceType == DeviceTypeShishoApp {
		return nil, ErrManagedByApp
	}
	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		credential, err := s.newCredential(ctx, tx, device.DeviceType)
		if err != nil {
			return err
		}
		device.Credential = credential
		device.URLScopePending = false
		device.UpdatedAt = time.Now()
		if _, err := tx.NewUpdate().Model(device).Column("credential", "url_scope_pending", "updated_at").WherePK().Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		_, err = tx.NewDelete().Model((*DeviceShortURL)(nil)).Where("device_id = ?", device.ID).Exec(ctx)
		return errors.WithStack(err)
	})
	if err != nil {
		return nil, err
	}
	return device, nil
}

// Delete removes userID's Device id, with its short URLs and Kobo sync state.
func (s *Service) Delete(ctx context.Context, userID int, id string) error {
	return s.delete(ctx, s.db.NewDelete().Model((*Device)(nil)).Where("id = ?", id).Where("user_id = ?", userID))
}

// Revoke removes any user's Device id. Admins use it to cut off a lost
// Device.
func (s *Service) Revoke(ctx context.Context, id string) error {
	return s.delete(ctx, s.db.NewDelete().Model((*Device)(nil)).Where("id = ?", id))
}

func (s *Service) delete(ctx context.Context, q *bun.DeleteQuery) error {
	result, err := q.Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return errors.WithStack(err)
	}
	if rowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// ApplyURLScope sets a migrated Kobo's scope from the scope segment of its
// old sync URL, the first time it connects after upgrading, and returns
// the Device as stored afterwards. Later requests, and Devices that never
// had a scope in their URL, keep the Device's own scope.
func (s *Service) ApplyURLScope(ctx context.Context, device *Device, scope Scope) (*Device, error) {
	if !device.URLScopePending {
		return device, nil
	}
	// A URL naming a library or list that no longer exists synced
	// nothing, so the Device keeps the scope type with no id, which still
	// syncs nothing.
	if scope.LibraryID != nil {
		exists, err := s.libraryExists(ctx, *scope.LibraryID)
		if err != nil {
			return nil, err
		}
		if !exists {
			scope.LibraryID = nil
		}
	}
	if scope.ListID != nil {
		exists, err := s.db.NewSelect().Model((*models.List)(nil)).Where("id = ?", *scope.ListID).Exists(ctx)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		if !exists {
			scope.ListID = nil
		}
	}
	// Only set it while still pending, so a scope saved in the meantime,
	// or by a concurrent request, is never overwritten.
	_, err := s.db.NewUpdate().
		Model((*Device)(nil)).
		Set("scope_type = ?", scope.Type).
		Set("scope_library_id = ?", scope.LibraryID).
		Set("scope_list_id = ?", scope.ListID).
		Set("url_scope_pending = ?", false).
		Where("id = ?", device.ID).
		Where("url_scope_pending").
		Exec(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return s.Retrieve(ctx, device.UserID, device.ID)
}

const (
	shortCodeLength = 6
	shortCodeChars  = "abcdefghijklmnopqrstuvwxyz0123456789"
	shortURLTTL     = 30 * time.Minute
)

// generateShortCode creates a random short code.
func generateShortCode() (string, error) {
	bytes := make([]byte, shortCodeLength)
	if _, err := rand.Read(bytes); err != nil {
		return "", errors.WithStack(err)
	}
	for i := range bytes {
		bytes[i] = shortCodeChars[int(bytes[i])%len(shortCodeChars)]
	}
	return string(bytes), nil
}

// GenerateShortURL creates a short URL for userID's Device id that expires
// after shortURLTTL.
func (s *Service) GenerateShortURL(ctx context.Context, userID int, id string) (*DeviceShortURL, error) {
	if _, err := s.Retrieve(ctx, userID, id); err != nil {
		return nil, err
	}

	var shortCode string
	for range 10 {
		code, err := generateShortCode()
		if err != nil {
			return nil, err
		}
		exists, err := s.db.NewSelect().
			Model((*DeviceShortURL)(nil)).
			Where("short_code = ?", code).
			Exists(ctx)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		if !exists {
			shortCode = code
			break
		}
	}
	if shortCode == "" {
		return nil, errors.New("could not generate a unique short code")
	}

	// A Device keeps one setup URL at a time, so an earlier one stops
	// working once a new one is made.
	if _, err := s.db.NewDelete().Model((*DeviceShortURL)(nil)).Where("device_id = ?", id).Exec(ctx); err != nil {
		return nil, errors.WithStack(err)
	}

	now := time.Now()
	shortURL := &DeviceShortURL{
		ID:        uuid.New().String(),
		DeviceID:  id,
		ShortCode: shortCode,
		ExpiresAt: now.Add(shortURLTTL),
		CreatedAt: now,
	}
	if _, err := s.db.NewInsert().Model(shortURL).Exec(ctx); err != nil {
		return nil, errors.WithStack(err)
	}
	return shortURL, nil
}

// ResolveShortCode returns the Device an unexpired short code belongs to,
// or nil.
func (s *Service) ResolveShortCode(ctx context.Context, shortCode string) (*Device, error) {
	var shortURL DeviceShortURL
	err := s.db.NewSelect().
		Model(&shortURL).
		Where("short_code = ?", shortCode).
		Where("expires_at > ?", time.Now()).
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	device := new(Device)
	err = s.selectDevices(device).Where("d.id = ?", shortURL.DeviceID).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return device, nil
}

// AuthenticateOwner loads the user who owns device, with Role,
// Role.Permissions and LibraryAccess, and checks that the owner may still use
// it. A missing or deactivated owner returns 401, and an owner whose role
// lacks books:read returns 403. Middleware.DeviceAuth calls this so a Device
// never outlives its owner's access, and stores the returned user with
// auth.SetUser for handlers to reuse. The eReader short URL calls it too.
func (s *Service) AuthenticateOwner(ctx context.Context, device *Device) (*models.User, error) {
	user, err := auth.LoadUser(ctx, s.db, auth.LoadUserOptions{ID: &device.UserID})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errcodes.UserInactive()
	}
	if err != nil {
		return nil, err
	}
	if !user.HasPermission(models.ResourceBooks, models.OperationRead) {
		return nil, errcodes.PermissionDenied(models.ResourceBooks, models.OperationRead)
	}
	return user, nil
}

// TouchLastAccessed updates the last_accessed_at timestamp for device,
// and reports whether this was its first authenticated request. Of several
// first requests arriving at once, only one reports first.
func (s *Service) TouchLastAccessed(ctx context.Context, device *Device) (bool, error) {
	return s.touchFirst(ctx, device.ID, "last_accessed_at", device.LastAccessedAt != nil, nil)
}

// touchFirst sets column to now for Device id, along with what set adds,
// and reports whether column was unset before. seen says the caller's copy
// of the Device already has column set, so it can't be the first and costs
// one plain update. Otherwise the update that finds column unset is the one
// that reports first, however many run at once.
func (s *Service) touchFirst(ctx context.Context, id, column string, seen bool, set func(*bun.UpdateQuery) *bun.UpdateQuery) (bool, error) {
	update := func() *bun.UpdateQuery {
		q := s.db.NewUpdate().Model((*Device)(nil)).
			Set("? = ?", bun.Ident(column), time.Now()).
			Where("id = ?", id)
		if set != nil {
			q = set(q)
		}
		return q
	}
	if !seen {
		result, err := update().Where("? IS NULL", bun.Ident(column)).Exec(ctx)
		if err != nil {
			return false, errors.WithStack(err)
		}
		rows, err := result.RowsAffected()
		if err != nil {
			return false, errors.WithStack(err)
		}
		if rows > 0 {
			return true, nil
		}
	}
	_, err := update().Exec(ctx)
	return false, errors.WithStack(err)
}

// koboSyncPoint mirrors the kobo.SyncPoint model for deletion purposes.
// We define it here to avoid a circular dependency between devices and kobo packages.
type koboSyncPoint struct {
	bun.BaseModel `bun:"table:kobo_sync_points"`
	ID            string `bun:"id,pk"`
	DeviceID      string `bun:"device_id"`
}

// ClearKoboSyncHistory deletes all Kobo sync points for userID's Device id,
// forcing a fresh sync.
func (s *Service) ClearKoboSyncHistory(ctx context.Context, userID int, id string) error {
	if _, err := s.Retrieve(ctx, userID, id); err != nil {
		return err
	}
	_, err := s.db.NewDelete().
		Model((*koboSyncPoint)(nil)).
		Where("device_id = ?", id).
		Exec(ctx)
	return errors.WithStack(err)
}

// libraryExists reports whether library id exists.
func (s *Service) libraryExists(ctx context.Context, id int) (bool, error) {
	exists, err := s.db.NewSelect().Model((*models.Library)(nil)).Where("id = ?", id).Exists(ctx)
	return exists, errors.WithStack(err)
}

// RecordSyncConnection notes that device reached Shisho through KOReader's
// progress sync now, which is also a use of the Device, and reports whether
// it was the sync server's first connection.
func (s *Service) RecordSyncConnection(ctx context.Context, device *Device) (bool, error) {
	return s.touchConnection(ctx, device, "sync_last_connected_at", device.SyncLastConnectedAt != nil)
}

// RecordOPDSConnection notes that device reached Shisho over OPDS now,
// which is also a use of the Device, and reports whether it was its first
// OPDS connection.
func (s *Service) RecordOPDSConnection(ctx context.Context, device *Device) (bool, error) {
	return s.touchConnection(ctx, device, "opds_last_connected_at", device.OPDSLastConnectedAt != nil)
}

// touchConnection sets column, when one of device's connections last
// reached Shisho, to now, along with its last use, as touchFirst does.
func (s *Service) touchConnection(ctx context.Context, device *Device, column string, seen bool) (bool, error) {
	return s.touchFirst(ctx, device.ID, column, seen, func(q *bun.UpdateQuery) *bun.UpdateQuery {
		return q.Set("last_accessed_at = ?", time.Now())
	})
}

// RecordPluginConnection notes that device reached Shisho through the
// KOReader plugin now, reporting pluginVersion, and reports whether it was
// the plugin's first connection.
func (s *Service) RecordPluginConnection(ctx context.Context, device *Device, pluginVersion string) (bool, error) {
	return s.touchFirst(ctx, device.ID, "plugin_last_connected_at", device.PluginLastConnectedAt != nil, func(q *bun.UpdateQuery) *bun.UpdateQuery {
		return q.Set("plugin_version = ?", pluginVersion)
	})
}

// RecordPluginSync notes that Device id uploaded its reading through the
// KOReader plugin at at.
func (s *Service) RecordPluginSync(ctx context.Context, id string, at time.Time) error {
	_, err := s.db.NewUpdate().
		Model((*Device)(nil)).
		Set("plugin_last_synced_at = ?", at).
		Where("id = ?", id).
		Exec(ctx)
	return errors.WithStack(err)
}

// UnlinkedBooks returns, for each of deviceIDs that has any, how many copies
// the KOReader plugin reported that no server recognizes are still waiting
// to be linked on the Device's page (ADR 0017): not dismissed, with their
// reading history not deleted, and not linked, or linked to a File since
// deleted, which is one to link again.
func (s *Service) UnlinkedBooks(ctx context.Context, deviceIDs []string) (map[string]int, error) {
	counts := map[string]int{}
	if len(deviceIDs) == 0 {
		return counts, nil
	}
	var rows []struct {
		DeviceID string `bun:"device_id"`
		Count    int    `bun:"count"`
	}
	err := s.db.NewSelect().
		Model((*models.KOReaderUnrecognizedBook)(nil)).
		Column("kub.device_id").
		ColumnExpr("COUNT(*) AS count").
		Where("kub.device_id IN (?)", bun.List(deviceIDs)).
		Where("(kub.linked_at IS NULL OR kub.linked_file_id IS NULL)").
		Where("kub.dismissed_at IS NULL AND kub.reading_deleted_at IS NULL").
		Group("kub.device_id").
		Scan(ctx, &rows)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	for _, row := range rows {
		counts[row.DeviceID] = row.Count
	}
	return counts, nil
}
