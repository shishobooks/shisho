package devices

import (
	"net/http"
	"strings"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/events"
)

// deviceContextKey is the echo context key DeviceAuth stores the Device under.
const deviceContextKey = "device"

// connectionDeniedMessages holds the 403 message for a Device whose type
// does not use a connection, worded for the connection's own clients.
var connectionDeniedMessages = map[string]string{
	ConnectionKoboSync: "Only a Kobo Device can use Kobo sync.",
}

// Middleware authenticates the device routes (Kobo and eReader) that carry a
// Device credential in the URL.
type Middleware struct {
	service     *Service
	connections *Connections
}

// NewMiddleware creates Device middleware backed by service, which announces
// each Device's first connection on broker.
func NewMiddleware(service *Service, broker *events.Broker) *Middleware {
	return &Middleware{service: service, connections: NewConnections(service, broker)}
}

// DeviceAuth validates the credential in c.Param("credential"), checks that
// its Device's type uses connection, and loads its owner with AuthenticateOwner,
// which rejects a missing or deactivated owner (401) and one without
// books:read (403). It records the request through Connections without
// waiting for the write, stores the Device for RequireDevice, and stores the
// owner with auth.SetUser, so handlers read it with auth.RequireUser and
// auth.RequireLibraryAccessFor like every other route.
func (m *Middleware) DeviceAuth(connection string) echo.MiddlewareFunc {
	deniedMessage, ok := connectionDeniedMessages[connection]
	if !ok {
		deniedMessage = "This Device cannot connect this way."
	}

	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			credential := c.Param("credential")
			if credential == "" {
				return errcodes.Unauthorized("Device credential required")
			}

			device, err := m.service.GetByCredential(c.Request().Context(), credential)
			if err != nil {
				return errors.WithStack(err)
			}
			if device == nil {
				return errcodes.Unauthorized("Invalid device credential")
			}

			if !device.HasConnection(connection) {
				return errcodes.Forbidden(deniedMessage)
			}

			user, err := m.service.AuthenticateOwner(c.Request().Context(), device)
			if err != nil {
				return errors.WithStack(err)
			}

			m.connections.RecordAccess(device)

			SetDevice(c, device)
			auth.SetUser(c, user)

			return next(c)
		}
	}
}

// OPDSAuth signs an OPDS request in with Basic Auth. A username with the
// credential of one of that user's Devices that uses OPDS signs in as the Device,
// so feeds and downloads follow its Delivery Rules and scope. Anything else
// goes to passwordAuth, so the account password still signs in without a
// Device. A Device is looked up before the password is checked, so signing
// in with a credential costs no bcrypt comparison, and only for a password
// shaped like a credential, so a password sign-in answered from
// passwordAuth's cache costs no query. A Device whose owner is deactivated
// gets the Basic challenge, as a wrong password does; an owner without
// books:read gets the 403 password sign-in gets from RequirePermission.
// Like DeviceAuth, a Device sign-in does not wait on a forced password
// reset, which only the account password is subject to.
func (m *Middleware) OPDSAuth(passwordAuth echo.MiddlewareFunc) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		withPassword := passwordAuth(next)
		return func(c echo.Context) error {
			username, credential, ok := auth.BasicCredentials(c.Request())
			if !ok || !isCredentialShaped(credential) {
				return withPassword(c)
			}
			device, err := m.service.GetByOwnerCredential(c.Request().Context(), username, credential)
			if err != nil {
				return errors.WithStack(err)
			}
			if device == nil || !device.HasConnection(ConnectionOPDS) {
				return withPassword(c)
			}

			user, err := m.service.AuthenticateOwner(c.Request().Context(), device)
			var codeErr *errcodes.Error
			if errors.As(err, &codeErr) && codeErr.HTTPCode == http.StatusUnauthorized {
				return auth.RespondBasicAuthRequired(c)
			}
			if err != nil {
				return errors.WithStack(err)
			}

			m.connections.RecordOPDSAccess(device)

			SetDevice(c, device)
			auth.SetUser(c, user)

			return next(c)
		}
	}
}

// BasicAuth signs a request in with Basic Auth: a username with the
// credential of one of that user's Devices whose type uses connection, as
// the KOReader plugin sends them. Any other username and password is a 401,
// a Device whose type doesn't use connection a 403, and the owner is checked
// with AuthenticateOwner. Like DeviceAuth, it records the request and stores
// the Device and its owner.
func (m *Middleware) BasicAuth(connection string) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			ctx := c.Request().Context()
			username, credential, ok := auth.BasicCredentials(c.Request())
			if !ok {
				return errcodes.Unauthorized("Sign in with your username and the Device's password.")
			}
			device, err := m.service.GetByOwnerCredential(ctx, username, credential)
			if err != nil {
				return errors.WithStack(err)
			}
			if device == nil {
				return errcodes.Unauthorized("Wrong username or Device password.")
			}
			if !device.HasConnection(connection) {
				return errcodes.Forbidden("This Device cannot connect this way.")
			}
			user, err := m.service.AuthenticateOwner(ctx, device)
			if err != nil {
				return errors.WithStack(err)
			}

			m.connections.RecordAccess(device)

			SetDevice(c, device)
			auth.SetUser(c, user)
			return next(c)
		}
	}
}

// BearerAuth signs a request in with the credential in its Authorization
// header ("Bearer <credential>"), as the Shisho app sends it. A missing or
// unknown credential is a 401, which the app reads as signed out; a Device
// whose type doesn't use connection is a 403; and the owner is checked with
// AuthenticateOwner, so a deactivated owner is a 401 too. Like DeviceAuth,
// it records the request and stores the Device and its owner.
func (m *Middleware) BearerAuth(connection string) echo.MiddlewareFunc {
	deniedMessage, ok := connectionDeniedMessages[connection]
	if !ok {
		deniedMessage = "This Device cannot connect this way."
	}
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			ctx := c.Request().Context()
			scheme, credential, ok := strings.Cut(c.Request().Header.Get(echo.HeaderAuthorization), " ")
			if !ok || !strings.EqualFold(scheme, "Bearer") || credential == "" {
				return errcodes.Unauthorized("Sign in to continue.")
			}
			device, err := m.service.GetByCredential(ctx, credential)
			if err != nil {
				return errors.WithStack(err)
			}
			if device == nil {
				return errcodes.Unauthorized("This Device was signed out. Sign in again.")
			}
			if !device.HasConnection(connection) {
				return errcodes.Forbidden(deniedMessage)
			}
			user, err := m.service.AuthenticateOwner(ctx, device)
			if err != nil {
				return errors.WithStack(err)
			}

			m.connections.RecordAccess(device)

			SetDevice(c, device)
			auth.SetUser(c, user)
			return next(c)
		}
	}
}

// legacyCredentialPrefix starts the API keys that Devices migrated from API
// keys keep as their credentials until they're regenerated.
const legacyCredentialPrefix = "ak_"

// isCredentialShaped reports whether s could be a Device credential: the
// right length, in the credential alphabet, or a migrated API key.
func isCredentialShaped(s string) bool {
	if strings.HasPrefix(s, legacyCredentialPrefix) {
		return true
	}
	if len(s) != credentialLength {
		return false
	}
	for _, r := range s {
		if !strings.ContainsRune(credentialAlphabet, r) {
			return false
		}
	}
	return true
}

// SetDevice stores device for RequireDevice. Only DeviceAuth, OPDSAuth, BasicAuth, BearerAuth,
// KOReader's sync auth, middleware that updates the Device, and tests standing
// in for them call it.
func SetDevice(c echo.Context, device *Device) {
	c.Set(deviceContextKey, device)
}

// SignedInDevice returns the Device a request signed in as, or nil for one
// signed in without a Device, as OPDS allows with the account password.
// Routes that always need a Device use RequireDevice.
func SignedInDevice(c echo.Context) *Device {
	device, _ := c.Get(deviceContextKey).(*Device)
	return device
}

// RequireDevice returns the Device DeviceAuth stored, or a 401 when there is
// none, so a route registered without DeviceAuth fails closed.
func RequireDevice(c echo.Context) (*Device, error) {
	device, ok := c.Get(deviceContextKey).(*Device)
	if !ok || device == nil {
		return nil, errcodes.Unauthorized("Device not found")
	}
	return device, nil
}
