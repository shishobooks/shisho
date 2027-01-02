package devices

import (
	"time"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// Device is one reading app on one piece of hardware (ADR 0011). It belongs
// to one user and owns the credential every one of its connections uses.
type Device struct {
	bun.BaseModel `bun:"table:devices,alias:d" json:"-"`

	ID         string `bun:"id,pk" json:"id"`
	UserID     int    `bun:"user_id,notnull" json:"user_id"`
	Name       string `bun:"name,notnull" json:"name"`
	DeviceType string `bun:"device_type,notnull" json:"device_type" tstype:"DeviceType"`
	// Credential is only sent to the Device's owner, through
	// DeviceResponse, so an admin listing can never act as another user.
	Credential     string `bun:"credential,notnull,unique" json:"-"`
	ScopeType      string `bun:"scope_type,notnull" json:"scope_type" tstype:"ScopeType"`
	ScopeLibraryID *int   `bun:"scope_library_id" json:"scope_library_id"`
	ScopeListID    *int   `bun:"scope_list_id" json:"scope_list_id"`
	// URLScopePending marks a Kobo migrated from an API key whose scope
	// still comes from the scope segment of its old sync URL. Its first
	// request sets the Device's scope and clears it, as do saving a scope
	// and regenerating the credential, which retires the old URL.
	URLScopePending bool `bun:"url_scope_pending,notnull" json:"url_scope_pending"`
	// DeliveryRulesMode says which Delivery Rules the Device follows: its
	// owner's default, its type's preset, or its own list (Service.Rules).
	DeliveryRulesMode string     `bun:"delivery_rules_mode,notnull" json:"delivery_rules_mode" tstype:"DeliveryRulesMode"`
	CreatedAt         time.Time  `bun:"created_at,notnull" json:"created_at"`
	UpdatedAt         time.Time  `bun:"updated_at,notnull" json:"updated_at"`
	LastAccessedAt    *time.Time `bun:"last_accessed_at" json:"last_accessed_at"`
	// PluginLastConnectedAt is when a KOReader Device last reached Shisho
	// through the KOReader plugin, and PluginVersion the plugin version it
	// reported then. Both are nil until it first does.
	PluginLastConnectedAt *time.Time `bun:"plugin_last_connected_at" json:"plugin_last_connected_at"`
	PluginVersion         *string    `bun:"plugin_version" json:"plugin_version"`
	// PluginLastSyncedAt is when the Device last uploaded its reading
	// through the KOReader plugin. Once it has, its progress sync pushes are
	// ignored, since the plugin reports the same reading.
	PluginLastSyncedAt *time.Time `bun:"plugin_last_synced_at" json:"plugin_last_synced_at"`
	// SyncLastConnectedAt is when the Device last reached Shisho through
	// KOReader's progress sync, which CrossPoint and CrossInk use too, so a
	// setup can say its sync server signed in. Nil until it first does.
	SyncLastConnectedAt *time.Time `bun:"sync_last_connected_at" json:"sync_last_connected_at"`
	// OPDSLastConnectedAt is when the Device last reached Shisho over OPDS
	// with its credential, so setup can say the OPDS connection took apart
	// from the sync server.
	OPDSLastConnectedAt *time.Time `bun:"opds_last_connected_at" json:"opds_last_connected_at"`
	// InstallationID names the Shisho app installation that signed in as a
	// Shisho app Device. The installation keeps it across signing out and
	// back in, and its next sign-in takes this Device back (SignInApp).
	// AppVersion is the app version it last reported, and
	// AppPlatform the platform, which an app from before it was reported
	// leaves nil. AppProtocol is the app protocol it last spoke, which
	// decides what of the catalog it sees (ADR 0037), nil until it next
	// signs in or syncs. All are nil for other Device types.
	InstallationID *string `bun:"installation_id" json:"-"`
	AppVersion     *string `bun:"app_version" json:"app_version"`
	AppPlatform    *string `bun:"app_platform" json:"app_platform" tstype:"AppPlatform"`
	AppProtocol    *int    `bun:"app_protocol" json:"app_protocol"`
	// SignedOutAt is when a Shisho app Device's installation signed out,
	// nil while it's signed in and for other Device types. Signing out
	// keeps the Device, so its Reading Sessions keep naming it, and leaves
	// it a credential nobody holds.
	SignedOutAt *time.Time `bun:"signed_out_at" json:"signed_out_at"`

	Owner        *models.UserRef `bun:"rel:belongs-to,join:user_id=id" json:"-"`
	ScopeLibrary *models.Library `bun:"rel:belongs-to,join:scope_library_id=id" json:"-"`
	ScopeList    *models.List    `bun:"rel:belongs-to,join:scope_list_id=id" json:"-"`
}

// DeviceShortURL is a short-lived code that redirects to a Device's eReader
// browser URL, so it can be typed on an e-ink keyboard.
type DeviceShortURL struct {
	bun.BaseModel `bun:"table:device_short_urls,alias:dsu" json:"-"`

	ID        string    `bun:"id,pk" json:"id"`
	DeviceID  string    `bun:"device_id,notnull" json:"device_id"`
	ShortCode string    `bun:"short_code,notnull,unique" json:"short_code"`
	ExpiresAt time.Time `bun:"expires_at,notnull" json:"expires_at"`
	CreatedAt time.Time `bun:"created_at,notnull" json:"created_at"`

	Device *Device `bun:"rel:belongs-to,join:device_id=id" json:"-"`
}

// DeviceDeliveryRule is one rule of a Device's own Delivery Rules. Only a
// Device whose DeliveryRulesMode is custom has rows.
type DeviceDeliveryRule struct {
	bun.BaseModel `bun:"table:device_delivery_rules,alias:ddr"`

	DeviceID          string `bun:"device_id,pk"`
	SourceFileType    string `bun:"source_file_type,pk"`
	DeliveredFileType string `bun:"delivered_file_type,notnull"`
	Position          int    `bun:"position,notnull"`
}

const (
	//tygo:emit export type DeviceType = typeof DeviceTypeKobo | typeof DeviceTypeKindle | typeof DeviceTypeKOReader | typeof DeviceTypeCrossPoint | typeof DeviceTypeCrossInk | typeof DeviceTypeOPDS | typeof DeviceTypeBrowser | typeof DeviceTypeShishoApp;
	DeviceTypeKobo     = "kobo"
	DeviceTypeKindle   = "kindle"
	DeviceTypeKOReader = "koreader"
	// DeviceTypeCrossPoint and DeviceTypeCrossInk are CrossPoint and its
	// fork CrossInk, firmware for pocket readers, which download over OPDS
	// and sync their place through KOReader's progress sync. Their client
	// differs from KOReader's in ways the server has to answer for
	// (pkg/koreader), and nothing in a request tells them from KOReader, so
	// the Device's type says which it is. InCrossPointFamily names what the
	// two share; their types stay apart for their own setup steps and the
	// extensions each firmware adds.
	DeviceTypeCrossPoint = "crosspoint"
	DeviceTypeCrossInk   = "crossink"
	DeviceTypeOPDS       = "opds"
	DeviceTypeBrowser    = "browser"
	// DeviceTypeShishoApp is one installation of the Shisho app, made by
	// signing in from the app, never on the web. It has no scope or
	// Delivery Rules: it reaches every Library its owner can (ADR 0022).
	DeviceTypeShishoApp = "shisho_app"
)

// AppProtocolTracks is the first app protocol whose apps can open a File
// of several Tracks, and the first whose apps know MP3 (ADR 0037).
const AppProtocolTracks = 2

// OpensTracks reports whether a Shisho app Device's app, by the protocol
// it last spoke, opens Files of several Tracks and MP3 Files. One that
// hasn't said since the server began keeping it is taken as older.
func (d *Device) OpensTracks() bool {
	return d.AppProtocol != nil && *d.AppProtocol >= AppProtocolTracks
}

const (
	//tygo:emit export type AppPlatform = typeof AppPlatformIOS | typeof AppPlatformAndroid;
	// AppPlatformIOS is the iPhone and iPad app.
	AppPlatformIOS     = "ios"
	AppPlatformAndroid = "android"
)

const (
	//tygo:emit export type Connection = typeof ConnectionKoboSync | typeof ConnectionEReaderBrowser | typeof ConnectionOPDS | typeof ConnectionKOReaderSync | typeof ConnectionKOReaderPlugin | typeof ConnectionShishoApp;
	ConnectionKoboSync       = "kobo_sync"
	ConnectionEReaderBrowser = "ereader_browser"
	ConnectionOPDS           = "opds"
	ConnectionKOReaderSync   = "koreader_sync"
	// ConnectionKOReaderPlugin is the KOReader plugin's own API (ADR 0016).
	ConnectionKOReaderPlugin = "koreader_plugin"
	// ConnectionShishoApp is the Shisho app's Device surface (ADR 0020).
	ConnectionShishoApp = "shisho_app"
)

const (
	//tygo:emit export type DeliveryRulesMode = typeof RulesModeDefault | typeof RulesModePreset | typeof RulesModeCustom;
	// RulesModeDefault follows the owner's default Delivery Rules.
	RulesModeDefault = "default"
	// RulesModePreset follows the Device type's preset.
	RulesModePreset = "preset"
	// RulesModeCustom is the Device's own list, in device_delivery_rules.
	RulesModeCustom = "custom"
)

const (
	//tygo:emit export type ScopeType = typeof ScopeAll | typeof ScopeLibrary | typeof ScopeList;
	ScopeAll     = "all"
	ScopeLibrary = "library"
	ScopeList    = "list"
)

// InCrossPointFamily reports whether deviceType is CrossPoint or CrossInk,
// whose shared sync client Shisho answers the same way.
func InCrossPointFamily(deviceType string) bool {
	return deviceType == DeviceTypeCrossPoint || deviceType == DeviceTypeCrossInk
}
