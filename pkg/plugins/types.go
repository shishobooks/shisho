package plugins

import (
	"time"

	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
)

// This file holds every request and response payload for the plugin HTTP API
// (ADR 0004: if it crosses the HTTP API, Go owns it and tygo generates it).
// The manifest-shaped types these payloads reference (Capabilities,
// ConfigSchema, AnnotatedPluginVersion, ...) live in manifest.go and
// repository.go, which are also tygo inputs.
//
// Wire-format note: several responses intentionally use camelCase keys
// (declaredFields, fieldSettings, imageUrl) — manifest and repository-index
// passthrough keeps its source format per the documented exemption in
// ADR 0004. Server-added fields on the same responses use snake_case
// (is_official, confidence_threshold).

// ---------------------------------------------------------------------------
// Responses
// ---------------------------------------------------------------------------

// SkippedFile is a source file in a library that one of the library's input
// converters skips: the converter declined it, or ran out of time on it
// MaxConversionTimeouts times in a row. Scans don't offer it to the plugin
// again until the file, the plugin, or the plugin's settings change, or
// someone tries it again.
type SkippedFile struct {
	// ID is the conversion record's, which "Try again" takes.
	ID          int    `json:"id"`
	LibraryID   int    `json:"library_id"`
	LibraryName string `json:"library_name"`
	// Path is the file's path inside the library's folder.
	Path       string `json:"path"`
	Scope      string `json:"scope"`
	PluginID   string `json:"plugin_id"`
	PluginName string `json:"plugin_name"`
	Outcome    string `json:"outcome" tstype:"'declined' | 'timed_out'"`
	// Reason is the plugin's own reason, or Shisho's. Null when the plugin
	// declined without giving one.
	Reason      *string   `json:"reason" tstype:"string | null"`
	AttemptedAt time.Time `json:"attempted_at"`
}

// ListSkippedFilesResponse is the body of GET /libraries/:id/skipped-files
// and GET /plugins/installed/:scope/:id/skipped-files, newest attempt first.
type ListSkippedFilesResponse struct {
	Items []SkippedFile `json:"items"`
	Total int           `json:"total"`
}

// ConfigSecretMask stands in for a saved, nonempty secret in
// PluginConfigResponse.Values. Clients show it as "a value is saved" and
// never send it back as a value.
const ConfigSecretMask = "***"

// PluginConfigResponse is the body of GET /plugins/installed/:scope/:id/config.
// Schema/declaredFields come from the parsed manifest (camelCase exemption);
// values holds the stored config with secrets masked (ConfigSecretMask).
type PluginConfigResponse struct {
	Schema              ConfigSchema           `json:"schema"`
	Values              map[string]interface{} `json:"values"`
	DeclaredFields      []string               `json:"declaredFields"`
	FieldSettings       map[string]bool        `json:"fieldSettings"`
	ConfidenceThreshold *float64               `json:"confidence_threshold"`
}

// SyncRepositoryResponse is the body of POST /plugins/repositories/:scope/sync.
// It embeds the repository by value (so tygo emits `extends PluginRepository`
// and the fields stay at the top level for backwards-compat with clients
// reading them) and adds an optional update_refresh_error populated when the
// post-sync update refresh failed.
type SyncRepositoryResponse struct {
	models.PluginRepository `tstype:",extends"`
	UpdateRefreshError      *string `json:"update_refresh_error,omitempty"`
	// SkippedVersions lists the versions left out of the repository because
	// installs would refuse their download URL, and why.
	SkippedVersions []RepositorySkippedVersion `json:"skipped_versions,omitempty"`
}

// RepositorySkippedVersion is a version Shisho leaves out of a repository's
// index because installs would refuse its download URL.
type RepositorySkippedVersion struct {
	PluginID string `json:"plugin_id"`
	Version  string `json:"version"`
	Reason   string `json:"reason"`
}

// ScanLocalPluginsResponse is the body of POST /plugins/scan: the local
// plugins it added, and the directories under the local scope it could not
// add, with the reason for each.
type ScanLocalPluginsResponse struct {
	Discovered []PluginResponse    `json:"discovered"`
	Skipped    []ScanSkippedPlugin `json:"skipped"`
}

// PluginResponse is an installed plugin as the plugin routes return it: the
// stored row plus the capabilities its own installed manifest declares, so
// a plugin no repository lists (installed from a URL or a local folder)
// still shows them. Capabilities is null when the manifest is missing or
// does not parse. Built by buildPluginResponse.
type PluginResponse struct {
	models.Plugin `tstype:",extends"`
	Capabilities  *Capabilities `json:"capabilities"`
}

// ScanSkippedPlugin is a local plugin directory the scan could not add.
type ScanSkippedPlugin struct {
	Directory string `json:"directory"`
	Reason    string `json:"reason"`
}

// LibraryPluginOrderResponse is the body of
// GET /libraries/:id/plugins/order/:hookType.
type LibraryPluginOrderResponse struct {
	Customized bool                       `json:"customized"`
	Plugins    []LibraryPluginOrderPlugin `json:"plugins"`
}

// LibraryPluginOrderPlugin is one entry in LibraryPluginOrderResponse,
// resolved to the plugin's display name.
type LibraryPluginOrderPlugin struct {
	Scope string `json:"scope"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	Mode  string `json:"mode" tstype:"PluginMode"`
}

// AvailablePluginResponse is the per-plugin shape returned by
// GET /plugins/available (as a bare array) and GET /plugins/available/:scope/:id.
// imageUrl is repository-index passthrough (camelCase exemption); is_official
// and compatible are server-added.
type AvailablePluginResponse struct {
	Scope       string                   `json:"scope"`
	ID          string                   `json:"id"`
	Name        string                   `json:"name"`
	Overview    string                   `json:"overview"`
	Description string                   `json:"description"`
	Homepage    string                   `json:"homepage"`
	ImageURL    string                   `json:"imageUrl"`
	IsOfficial  bool                     `json:"is_official"`
	Versions    []AnnotatedPluginVersion `json:"versions"`
	Compatible  bool                     `json:"compatible"`
}

// FieldSettingsResponse is the body of GET /plugins/installed/:scope/:id/fields.
type FieldSettingsResponse struct {
	Fields map[string]bool `json:"fields"`
}

// LibraryFieldSettingsResponse is the body of
// GET /libraries/:id/plugins/:scope/:pluginId/fields.
type LibraryFieldSettingsResponse struct {
	Fields     map[string]bool `json:"fields"`
	Customized bool            `json:"customized"`
}

// EnrichSearchResult wraps ParsedMetadata with server-added fields for the
// search HTTP response (sent to the frontend, not used by plugins).
type EnrichSearchResult struct {
	mediafile.ParsedMetadata `tstype:",extends"`
	PluginScope              string   `json:"plugin_scope"`
	PluginID                 string   `json:"plugin_id"`
	PluginName               string   `json:"plugin_name"`
	DisabledFields           []string `json:"disabled_fields,omitempty"`
	// ConfidenceThreshold is the threshold scans apply to this result's
	// plugin in the Book's library, so the review can say a Scan skips a
	// result scored below it. Omitted when scans don't run the plugin there.
	ConfidenceThreshold *float64 `json:"confidence_threshold,omitempty"`
}

// PluginSearchError reports a plugin whose search() hook failed so the
// frontend can surface it to the user instead of silently dropping it.
type PluginSearchError struct {
	PluginScope string `json:"plugin_scope"`
	PluginID    string `json:"plugin_id"`
	PluginName  string `json:"plugin_name"`
	Message     string `json:"message"`
}

// PluginSearchProvider identifies a provider by its scoped ID and display name.
type PluginSearchProvider struct {
	PluginScope string `json:"plugin_scope"`
	PluginID    string `json:"plugin_id"`
	PluginName  string `json:"plugin_name"`
}

// PluginSearchResponse is the HTTP response body for POST /plugins/search.
// TotalPlugins is the number of candidate enricher runtimes considered for
// this search (after library + mode filtering but before file-type skipping),
// which lets the frontend distinguish "every enricher was skipped" from
// "some enrichers ran and returned nothing".
// SearchedPlugins lists providers that completed successfully, including
// those that found no matches. SkippedPlugins lists providers that
// do not support the selected file type.
type PluginSearchResponse struct {
	Results         []EnrichSearchResult   `json:"results"`
	Errors          []PluginSearchError    `json:"errors,omitempty"`
	SearchedPlugins []PluginSearchProvider `json:"searched_plugins,omitempty"`
	SkippedPlugins  []PluginSearchProvider `json:"skipped_plugins,omitempty"`
	TotalPlugins    int                    `json:"total_plugins"`
}

// ---------------------------------------------------------------------------
// Request payloads
//
// omitempty on these tags exists so tygo marks optional fields with `?` in
// the generated TypeScript; payloads are only ever unmarshaled by the
// server, so omitempty has no wire-format effect in production.
// ---------------------------------------------------------------------------

// ListSkippedFilesQuery pages the skipped-file lists.
type ListSkippedFilesQuery struct {
	Limit  int `query:"limit" json:"limit,omitempty" default:"50" validate:"min=1,max=100"`
	Offset int `query:"offset" json:"offset,omitempty" validate:"min=0"`
}

// InstallPluginPayload is the body of POST /plugins/installed. Either both
// download_url and sha256 are provided, or neither (install from repository).
type InstallPluginPayload struct {
	Scope       string `json:"scope" validate:"required"`
	ID          string `json:"id" validate:"required"`
	Name        string `json:"name,omitempty"`
	Version     string `json:"version,omitempty"`
	DownloadURL string `json:"download_url,omitempty"`
	SHA256      string `json:"sha256,omitempty"`
}

// UpdatePluginPayload is the body of PATCH /plugins/installed/:scope/:id.
type UpdatePluginPayload struct {
	Enabled                  *bool             `json:"enabled"`
	AutoUpdate               *bool             `json:"auto_update"`
	Config                   map[string]string `json:"config,omitempty"`
	ConfidenceThreshold      *float64          `json:"confidence_threshold"`
	ClearConfidenceThreshold *bool             `json:"clear_confidence_threshold"`
	// DeleteOriginals turns "Delete originals after converting" on or off.
	// Only an input converter whose manifest says its output can replace
	// the source takes true.
	DeleteOriginals *bool `json:"delete_originals"`
}

// DeletableOriginalsResponse is the body of
// GET /plugins/installed/:scope/:id/deletable-originals: how many originals
// the next Scans would delete if the plugin's "Delete originals after
// converting" setting were on, for the admin to confirm before turning it
// on.
type DeletableOriginalsResponse struct {
	Count int `json:"count"`
}

// PluginSearchPayload is the body of POST /plugins/search.
type PluginSearchPayload struct {
	Query       string                       `json:"query" validate:"required"`
	BookID      int                          `json:"book_id" validate:"required"`
	FileID      *int                         `json:"file_id"`
	Author      string                       `json:"author,omitempty"`
	Identifiers []mediafile.ParsedIdentifier `json:"identifiers,omitempty" tstype:"ParsedIdentifier[]"`
}

// SourceIntent is Identify's per-field attribution intent (ADR 0006). The
// browser holds the Plugin Proposal, so it reports whether the final value
// equals the proposal; the server decides no-op against stored state and maps
// the intent to a canonical DataSource. Intent values never reach a source
// column verbatim. SourceIntents is the payload map, emitted here because a
// tstype tag cannot contain the comma in Record<K, V>.
const (
	//tygo:emit export type SourceIntent = typeof SourceIntentPlugin | typeof SourceIntentUser;
	//tygo:emit export type SourceIntents = Record<string, SourceIntent>;
	SourceIntentPlugin = "plugin"
	SourceIntentUser   = "user"
)

// SourcesKeyFileName is the PluginApplyPayload.Sources key for the file Name,
// which travels as the top-level file_name rather than inside Fields.
const SourcesKeyFileName = "file_name"

// PluginApplyPayload is the body of POST /plugins/apply. Fields carries the
// user-selected metadata as an untyped map (converted server-side by
// convertFieldsToMetadata / extractSeriesEntries).
type PluginApplyPayload struct {
	BookID int            `json:"book_id" validate:"required"`
	FileID *int           `json:"file_id"`
	Fields map[string]any `json:"fields" validate:"required"`
	// FileName is an optional override for file.Name. Omitted leaves the name
	// untouched; an explicitly selected blank string clears it.
	FileName *string `json:"file_name"`
	// Sources is the per-field SourceIntent, keyed by the same keys as Fields
	// plus SourcesKeyFileName. A selected field with no entry is treated as
	// "user". Identifier objects inside Fields["identifiers"] additionally
	// carry an optional per-entry "source" intent with the same values.
	Sources     map[string]string `json:"sources,omitempty" validate:"omitempty,dive,oneof=plugin user" tstype:"SourceIntents"`
	PluginScope string            `json:"plugin_scope" validate:"required"`
	PluginID    string            `json:"plugin_id" validate:"required"`
}

// AddRepositoryPayload is the body of POST /plugins/repositories.
type AddRepositoryPayload struct {
	URL   string `json:"url" validate:"required,url"`
	Scope string `json:"scope" validate:"required"`
}

// OrderEntry is one entry in SetOrderPayload. An empty mode defaults to
// "enabled" server-side.
type OrderEntry struct {
	Scope string `json:"scope" validate:"required"`
	ID    string `json:"id" validate:"required"`
	Mode  string `json:"mode" tstype:"PluginMode"`
}

// SetOrderPayload is the body of PUT /plugins/order/:hookType.
type SetOrderPayload struct {
	Order []OrderEntry `json:"order" validate:"required"`
}

// LibraryOrderEntry is one entry in SetLibraryOrderPayload. An empty mode
// defaults to "enabled" server-side.
type LibraryOrderEntry struct {
	Scope string `json:"scope" validate:"required"`
	ID    string `json:"id" validate:"required"`
	Mode  string `json:"mode" tstype:"PluginMode"`
}

// SetLibraryOrderPayload is the body of PUT /libraries/:id/plugins/order/:hookType.
type SetLibraryOrderPayload struct {
	Plugins []LibraryOrderEntry `json:"plugins" validate:"required"`
}

// SetFieldSettingsPayload is the body of PUT /plugins/installed/:scope/:id/fields
// and PUT /libraries/:id/plugins/:scope/:pluginId/fields.
type SetFieldSettingsPayload struct {
	Fields map[string]bool `json:"fields" validate:"required"`
}

// ---------------------------------------------------------------------------
// Apply-path internals
//
// These are not bound from JSON directly — they are parsed out of
// PluginApplyPayload.Fields' untyped map — so their generated TypeScript
// mirrors are a tygo side effect the frontend never imports.
// ---------------------------------------------------------------------------

// SeriesEntry represents a single series association in the multi-series
// apply payload. Used by the identify form which supports multiple series
// per book, unlike the plugin SDK which models a single series.
type SeriesEntry struct {
	Name             string
	Number           *float64
	NumberEnd        *float64
	SeriesNumberUnit *string
}

// ApplyOverrides carries apply-path-only signals that don't belong on
// mediafile.ParsedMetadata (which is part of the public plugin SDK
// contract). These come exclusively from the identify apply payload —
// plugins do not model them.
type ApplyOverrides struct {
	// SelectedFields records valid fields explicitly included in the Identify
	// apply payload. It preserves the distinction between omitted zero values
	// (leave untouched) and selected zero values (clear).
	SelectedFields map[string]bool
	// FileName is the normalized value to write to file.Name. Nil = no change.
	// A pointer to an empty string explicitly clears the name.
	FileName *string
	// Intents is the validated per-field SourceIntent from the apply payload,
	// keyed like PluginApplyPayload.Sources. persistMetadata maps it to a
	// canonical source only for fields whose value actually changed.
	Intents map[string]string
	// IdentifierIntents is the validated per-entry SourceIntent from the
	// identifier objects in Fields["identifiers"], keyed by trimmed type.
	// Types are unique within a collection (validateIdentifierTypes).
	IdentifierIntents map[string]string
	// SeriesEntries, when non-nil, replaces the book's series associations
	// with the provided list. An empty slice clears all series. Nil means
	// "don't touch series" (the identify form's series checkbox was off).
	SeriesEntries *[]SeriesEntry
}

// PluginApplyResponse is the reloaded book after POST /plugins/apply, plus
// any warnings for selected fields that were accepted but not applied (for
// example a proposed cover that could not be downloaded or decoded). The
// apply itself succeeded, so the status is 200 and the warnings are the only
// signal the client has to surface.
type PluginApplyResponse struct {
	models.Book `tstype:",extends"`
	Warnings    []string `json:"warnings"`
}
