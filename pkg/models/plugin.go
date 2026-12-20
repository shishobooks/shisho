package models

import (
	"os"
	"time"

	"github.com/uptrace/bun"
)

// Plugin hook type constants.
const (
	//tygo:emit export type PluginHookType = typeof PluginHookInputConverter | typeof PluginHookFileParser | typeof PluginHookMetadataEnricher;
	PluginHookInputConverter   = "inputConverter"
	PluginHookFileParser       = "fileParser"
	PluginHookMetadataEnricher = "metadataEnricher"
)

// PluginStatus represents the lifecycle state of a plugin.
type PluginStatus int

const (
	// PluginStatusActive means the plugin is running normally.
	PluginStatusActive PluginStatus = 0
	// PluginStatusDisabled means the user has disabled the plugin.
	PluginStatusDisabled PluginStatus = -1
	// PluginStatusMalfunctioned means the plugin failed to load (LoadError has details).
	PluginStatusMalfunctioned PluginStatus = -2
	// PluginStatusNotSupported means the plugin's minShishoVersion is incompatible.
	PluginStatusNotSupported PluginStatus = -3
)

// Plugin mode constants for hook config entries.
const (
	//tygo:emit export type PluginMode = typeof PluginModeEnabled | typeof PluginModeManualOnly | typeof PluginModeDisabled;
	PluginModeEnabled    = "enabled"
	PluginModeManualOnly = "manual_only"
	PluginModeDisabled   = "disabled"
)

type PluginRepository struct {
	bun.BaseModel `bun:"table:plugin_repositories,alias:pr" tstype:"-"`

	URL           string     `bun:",pk" json:"url"`
	Scope         string     `bun:",notnull,unique" json:"scope"`
	Name          *string    `json:"name"`
	IsOfficial    bool       `bun:",notnull" json:"is_official"`
	Enabled       bool       `bun:",notnull" json:"enabled"`
	LastFetchedAt *time.Time `json:"last_fetched_at"`
	FetchError    *string    `json:"fetch_error"`
}

type Plugin struct {
	bun.BaseModel `bun:"table:plugins,alias:p" tstype:"-"`

	Scope                  string       `bun:",pk" json:"scope"`
	ID                     string       `bun:",pk" json:"id"`
	Name                   string       `bun:",notnull" json:"name"`
	Version                string       `bun:",notnull" json:"version"`
	Description            *string      `json:"description"`
	Homepage               *string      `json:"homepage"`
	Status                 PluginStatus `bun:",notnull,default:0" json:"status"`
	AutoUpdate             bool         `bun:",notnull,default:true" json:"auto_update"`
	RepositoryScope        *string      `json:"repository_scope"`
	RepositoryURL          *string      `json:"repository_url"`
	InstalledAt            time.Time    `bun:",notnull" json:"installed_at"`
	UpdatedAt              *time.Time   `json:"updated_at"`
	LoadError              *string      `json:"load_error"`
	UpdateAvailableVersion *string      `json:"update_available_version"`
	ConfidenceThreshold    *float64     `json:"confidence_threshold"`
	// DeleteOriginals has Shisho delete the sources this input converter
	// converted once their outputs are imported, when its manifest says
	// the output can replace the source (ADR 0038).
	DeleteOriginals bool `bun:",notnull,default:false" json:"delete_originals"`
}

type PluginConfig struct {
	bun.BaseModel `bun:"table:plugin_configs,alias:pc" tstype:"-"`

	Scope    string  `bun:",pk" json:"scope"`
	PluginID string  `bun:",pk" json:"plugin_id"`
	Key      string  `bun:",pk" json:"key"`
	Value    *string `json:"value"`
}

type PluginIdentifierType struct {
	bun.BaseModel `bun:"table:plugin_identifier_types,alias:pit" tstype:"-"`

	ID          string  `bun:",pk" json:"id"`
	Scope       string  `bun:",pk" json:"scope"`
	PluginID    string  `bun:",pk" json:"plugin_id"`
	Name        string  `bun:",notnull" json:"name"`
	URLTemplate *string `json:"url_template"`
	Pattern     *string `json:"pattern"`
}

type PluginHookConfig struct {
	bun.BaseModel `bun:"table:plugin_hook_configs,alias:phc" tstype:"-"`

	HookType string `bun:",pk" json:"hook_type" tstype:"PluginHookType"`
	Scope    string `bun:",pk" json:"scope"`
	PluginID string `bun:",pk" json:"plugin_id"`
	Position int    `bun:",notnull" json:"position"`
	Mode     string `bun:",notnull,default:'enabled'" json:"mode" tstype:"PluginMode"`
}

type LibraryPluginCustomization struct {
	bun.BaseModel `bun:"table:library_plugin_customizations,alias:lpc" tstype:"-"`

	LibraryID int    `bun:",pk" json:"library_id"`
	HookType  string `bun:",pk" json:"hook_type" tstype:"PluginHookType"`
}

type LibraryPluginHookConfig struct {
	bun.BaseModel `bun:"table:library_plugin_hook_configs,alias:lphc" tstype:"-"`

	LibraryID int    `bun:",pk" json:"library_id"`
	HookType  string `bun:",pk" json:"hook_type" tstype:"PluginHookType"`
	Scope     string `bun:",pk" json:"scope"`
	PluginID  string `bun:",pk" json:"plugin_id"`
	Position  int    `bun:",notnull" json:"position"`
	Mode      string `bun:",notnull,default:'enabled'" json:"mode" tstype:"PluginMode"`
}

// PluginFieldSetting stores global field enable/disable settings for a plugin.
// Absence of a row means the field is enabled (default).
type PluginFieldSetting struct {
	bun.BaseModel `bun:"table:plugin_field_settings,alias:pfs" tstype:"-"`

	Scope    string `bun:",pk" json:"scope"`
	PluginID string `bun:",pk" json:"plugin_id"`
	Field    string `bun:",pk" json:"field"`
	Enabled  bool   `bun:",notnull" json:"enabled"`
}

// LibraryPluginFieldSetting stores per-library field overrides.
// Only rows with explicit overrides are stored; absence means use global default.
type LibraryPluginFieldSetting struct {
	bun.BaseModel `bun:"table:library_plugin_field_settings,alias:lpfs" tstype:"-"`

	LibraryID int    `bun:",pk" json:"library_id"`
	Scope     string `bun:",pk" json:"scope"`
	PluginID  string `bun:",pk" json:"plugin_id"`
	Field     string `bun:",pk" json:"field"`
	Enabled   bool   `bun:",notnull" json:"enabled"`
}

// Outcomes of an input converter's attempt on a source file.
const (
	// PluginConversionConverted means the converter produced a file, or its
	// output was already beside the source.
	PluginConversionConverted = "converted"
	// PluginConversionDeclined means the converter returned success false
	// or no output path, without nothingToDo.
	PluginConversionDeclined = "declined"
	// PluginConversionTimedOut means the converter ran out of time, Timeouts
	// times in a row.
	PluginConversionTimedOut = "timed_out"
	// PluginConversionDuplicate means the converter made a type another
	// converter had already made from the source, so its output was dropped.
	// DuplicateType holds the type.
	PluginConversionDuplicate = "duplicate"
	// PluginConversionNothingToDo means the converter said the source needs
	// no converting, such as a .cbz that is already a ZIP. Unlike a decline,
	// the source isn't listed as skipped.
	PluginConversionNothingToDo = "nothing_to_do"
)

// PluginConversion remembers one input converter's attempt on one source
// file, so a scan can skip the source until something that could change the
// result changes. Errors are never recorded, though one ends a run of
// timeouts.
type PluginConversion struct {
	bun.BaseModel `bun:"table:plugin_conversions,alias:pcv" tstype:"-"`

	ID               int       `bun:",pk,autoincrement" json:"id"`
	Scope            string    `bun:",notnull" json:"scope"`
	PluginID         string    `bun:",notnull" json:"plugin_id"`
	SourcePath       string    `bun:",notnull" json:"source_path"`
	SourceSize       int64     `bun:",notnull" json:"source_size"`
	SourceModifiedAt time.Time `bun:",notnull" json:"source_modified_at"`
	PluginVersion    string    `bun:",notnull" json:"plugin_version"`
	SettingsHash     string    `bun:",notnull" json:"settings_hash"`
	// CodeHash is the plugin's Runtime.CodeHash at the attempt.
	CodeHash   string  `bun:",notnull" json:"code_hash"`
	Outcome    string  `bun:",notnull" json:"outcome"`
	OutputPath *string `json:"output_path"`
	// OutputPlaced says whether Shisho moved OutputPath into place itself
	// (true) or found a file of that name already there (false). It is nil
	// on records made before Shisho kept track, which count as unknown.
	OutputPlaced *bool `json:"output_placed"`
	// OutputSize and OutputModifiedAt are the output's when Shisho placed
	// it, so a different file put at OutputPath later isn't taken for it.
	OutputSize       *int64     `json:"output_size"`
	OutputModifiedAt *time.Time `json:"output_modified_at"`
	// Reason is why the converter declined or gave up, for the user: the
	// plugin's own reason, or Shisho's.
	Reason *string `json:"reason"`
	// DuplicateType is the File Type of an output dropped as a duplicate
	// (PluginConversionDuplicate).
	DuplicateType *string `json:"duplicate_type"`
	// Timeouts counts the attempts in a row that ran out of time.
	Timeouts  int       `bun:",notnull" json:"timeouts"`
	CreatedAt time.Time `bun:",nullzero,notnull,default:current_timestamp" json:"created_at"`
	UpdatedAt time.Time `bun:",nullzero,notnull,default:current_timestamp" json:"updated_at"`
}

// SourceUnchanged reports whether the source the record was made from has
// info's size and modification time, so it hasn't changed since.
func (c *PluginConversion) SourceUnchanged(info os.FileInfo) bool {
	// The database keeps times to the microsecond.
	return c.SourceSize == info.Size() &&
		c.SourceModifiedAt.Truncate(time.Microsecond).Equal(info.ModTime().Truncate(time.Microsecond))
}

// MadeOutput reports whether Shisho moved the record's output into place
// itself, rather than finding a file of that name already there. A record
// from before Shisho kept track doesn't count.
func (c *PluginConversion) MadeOutput() bool {
	return c.OutputPath != nil && c.OutputPlaced != nil && *c.OutputPlaced
}

// PlacedOutputAt reports whether path is where this record's output went,
// as Shisho placed it or from before Shisho kept track, rather than a file
// of that name Shisho found there. A nil record placed nothing.
func (c *PluginConversion) PlacedOutputAt(path string) bool {
	return c != nil && c.OutputPath != nil && *c.OutputPath == path && (c.OutputPlaced == nil || *c.OutputPlaced)
}

// SetOutput records info, the output's as Shisho placed it.
func (c *PluginConversion) SetOutput(info os.FileInfo) {
	size, modifiedAt := info.Size(), info.ModTime()
	c.OutputSize, c.OutputModifiedAt = &size, &modifiedAt
}

// OutputUnchanged reports whether info, the file now at OutputPath, has
// the size and modification time the output had when Shisho placed it.
func (c *PluginConversion) OutputUnchanged(info os.FileInfo) bool {
	// The database keeps times to the microsecond.
	return c.OutputSize != nil && c.OutputModifiedAt != nil && *c.OutputSize == info.Size() &&
		c.OutputModifiedAt.Truncate(time.Microsecond).Equal(info.ModTime().Truncate(time.Microsecond))
}

// FoundOutput reports whether the record's output is a file that was
// already there under the output's name, so the converter didn't make it.
func (c *PluginConversion) FoundOutput() bool {
	return c.OutputPath != nil && c.OutputPlaced != nil && !*c.OutputPlaced
}
