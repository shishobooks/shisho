package plugins

import (
	"encoding/json"
	"strings"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
)

// SupportedManifestVersions lists manifest versions this Shisho release supports.
var SupportedManifestVersions = []int{1}

type Manifest struct {
	ManifestVersion  int          `json:"manifestVersion"`
	ID               string       `json:"id"`
	Name             string       `json:"name"`
	Version          string       `json:"version"`
	Overview         string       `json:"overview"`
	Description      string       `json:"description"`
	Homepage         string       `json:"homepage"`
	License          string       `json:"license"`
	MinShishoVersion string       `json:"minShishoVersion"`
	Capabilities     Capabilities `json:"capabilities"`
	ConfigSchema     ConfigSchema `json:"configSchema"`
}

type Capabilities struct {
	InputConverter   *InputConverterCap   `json:"inputConverter"`
	FileParser       *FileParserCap       `json:"fileParser"`
	MetadataEnricher *MetadataEnricherCap `json:"metadataEnricher"`
	IdentifierTypes  []IdentifierTypeCap  `json:"identifierTypes"`
	HTTPAccess       *HTTPAccessCap       `json:"httpAccess"`
	FileAccess       *FileAccessCap       `json:"fileAccess"`
	FFmpegAccess     *FFmpegAccessCap     `json:"ffmpegAccess"`
	ShellAccess      *ShellAccessCap      `json:"shellAccess"`
}

// InputConverterCap declares an input converter. A manifest names the File
// Types it produces with exactly one of TargetType and TargetTypes;
// ParseManifest rejects both or neither. Read them through Targets.
type InputConverterCap struct {
	Description string   `json:"description"`
	SourceTypes []string `json:"sourceTypes"`
	MIMETypes   []string `json:"mimeTypes"`
	TargetType  string   `json:"targetType"`
	TargetTypes []string `json:"targetTypes,omitempty"`
	// ReplacesSource promises that the output holds everything the source
	// does, so an admin may have Shisho delete the source once the output
	// is imported. It deletes nothing by itself (ADR 0038).
	ReplacesSource bool `json:"replacesSource,omitempty"`
}

// Targets returns the extensions the converter may produce: TargetTypes, or
// TargetType as a one-item list.
func (c *InputConverterCap) Targets() []string {
	if len(c.TargetTypes) > 0 {
		return c.TargetTypes
	}
	if c.TargetType == "" {
		return nil
	}
	return []string{c.TargetType}
}

type FileParserCap struct {
	Description string   `json:"description"`
	Types       []string `json:"types"`
	MIMETypes   []string `json:"mimeTypes"`
}

// ValidMetadataFields lists all valid field names for enricher declarations.
// These map to fields in mediafile.ParsedMetadata.
var ValidMetadataFields = []string{
	"title", "subtitle", "authors", "narrators",
	"series", "seriesNumber", "genres", "tags",
	"description", "publisher", "url",
	"releaseDate", "cover", "identifiers",
	"language", "abridged",
}

// IsValidMetadataField returns true if the field name is a valid enricher field.
func IsValidMetadataField(field string) bool {
	for _, f := range ValidMetadataFields {
		if f == field {
			return true
		}
	}
	return false
}

type MetadataEnricherCap struct {
	Description string   `json:"description"`
	FileTypes   []string `json:"fileTypes"`
	Fields      []string `json:"fields"`
}

// UnmarshalJSON decodes the capability, keeping an explicit "fileTypes":
// null apart from an omitted key, which encoding/json decodes the same way.
// null becomes an empty list, so it matches no File Type and reaches the
// app as one; only an omitted key means every File Type.
func (c *MetadataEnricherCap) UnmarshalJSON(data []byte) error {
	type plain MetadataEnricherCap
	if err := json.Unmarshal(data, (*plain)(c)); err != nil {
		return err
	}
	if c.FileTypes != nil {
		return nil
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(data, &keys); err != nil {
		return err
	}
	for key := range keys {
		// encoding/json matches keys case-insensitively, so this does too.
		if strings.EqualFold(key, "fileTypes") {
			c.FileTypes = []string{}
			break
		}
	}
	return nil
}

// HandlesFileType reports whether the enricher runs on a File of fileType.
// An enricher whose manifest leaves fileTypes out (nil) runs on every File
// Type, as the manifest reference documents; an explicit empty list or null
// matches none, as it always has. Declaring "epub" covers KePub Files too: a
// KePub is an EPUB, and was typed as one before KePub was a File Type, so
// existing plugins keep running on them.
func (c *MetadataEnricherCap) HandlesFileType(fileType string) bool {
	if c.FileTypes == nil {
		return true
	}
	for _, ft := range c.FileTypes {
		if ft == fileType || (ft == models.FileTypeEPUB && fileType == models.FileTypeKePub) {
			return true
		}
	}
	return false
}

type IdentifierTypeCap struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	URLTemplate string `json:"urlTemplate"`
	Pattern     string `json:"pattern"`
}

type HTTPAccessCap struct {
	Description string   `json:"description"`
	Domains     []string `json:"domains"`
}

// HTTPDomains are the domains the plugin's manifest lets it reach, none
// without httpAccess.
func (m *Manifest) HTTPDomains() []string {
	if m.Capabilities.HTTPAccess == nil {
		return nil
	}
	return m.Capabilities.HTTPAccess.Domains
}

type FileAccessCap struct {
	Level       string `json:"level"` // "read" or "readwrite"
	Description string `json:"description"`
}

type FFmpegAccessCap struct {
	Description string `json:"description"`
}

type ShellAccessCap struct {
	Description string   `json:"description"`
	Commands    []string `json:"commands"`
}

type ConfigSchema map[string]ConfigField

// ConfigField describes one entry of a plugin's configSchema as parsed from
// the manifest. Keys stay camelCase on the wire (manifest passthrough
// exemption, ADR 0004).
//
//tygo:emit export type ConfigFieldType = "string" | "boolean" | "number" | "select" | "textarea";
type ConfigField struct {
	Type        string         `json:"type" tstype:"ConfigFieldType"`
	Label       string         `json:"label"`
	Description string         `json:"description"`
	Required    bool           `json:"required"`
	Secret      bool           `json:"secret"`
	Default     interface{}    `json:"default"`
	Min         *float64       `json:"min"`
	Max         *float64       `json:"max"`
	Options     []SelectOption `json:"options"`
}

type SelectOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// ParseManifest parses and validates a manifest.json byte slice.
func ParseManifest(data []byte) (*Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, errors.Wrap(err, "failed to parse manifest JSON")
	}

	if m.ManifestVersion == 0 {
		return nil, errors.New("manifest: manifestVersion is required")
	}

	supported := false
	for _, v := range SupportedManifestVersions {
		if m.ManifestVersion == v {
			supported = true
			break
		}
	}
	if !supported {
		return nil, errors.Errorf("manifest: unsupported manifestVersion %d (supported: %v)", m.ManifestVersion, SupportedManifestVersions)
	}

	if m.ID == "" {
		return nil, errors.New("manifest: id is required")
	}

	// The plugin is installed in a directory named after its id.
	if !validPathSegment(m.ID) {
		return nil, errors.Errorf("manifest: id %q must be at most %d bytes and must not start with a dot or contain a slash, a backslash, or a control character", m.ID, maxPathSegmentLen)
	}

	if m.Name == "" {
		return nil, errors.New("manifest: name is required")
	}

	if m.Version == "" {
		return nil, errors.New("manifest: version is required")
	}

	if c := m.Capabilities.InputConverter; c != nil {
		if err := validateConverterTargets(data, c); err != nil {
			return nil, err
		}
	}

	// Each identifier type needs a unique id. A repeated one would otherwise
	// fail the identifier type insert, a database error that hides the
	// plugin's own mistake.
	seenIdentifierTypes := make(map[string]struct{}, len(m.Capabilities.IdentifierTypes))
	for _, it := range m.Capabilities.IdentifierTypes {
		if it.ID == "" {
			return nil, errors.New("manifest: every identifierTypes entry needs an id")
		}
		if _, dup := seenIdentifierTypes[it.ID]; dup {
			return nil, errors.Errorf("manifest: identifierTypes lists id %q more than once", it.ID)
		}
		seenIdentifierTypes[it.ID] = struct{}{}
	}

	return &m, nil
}

// NormalizeExtension lowercases an extension a manifest declares and drops a
// leading dot, so ".EPUB" and "epub" name the same files.
func NormalizeExtension(ext string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ext), "."))
}

// validateConverterTargets checks that an input converter declares exactly
// one of targetType and targetTypes, by key, and that every type it names is
// an extension.
func validateConverterTargets(data []byte, c *InputConverterCap) error {
	var raw struct {
		Capabilities struct {
			InputConverter map[string]json.RawMessage `json:"inputConverter"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return errors.Wrap(err, "failed to parse manifest JSON")
	}
	_, hasOne := raw.Capabilities.InputConverter["targetType"]
	_, hasMany := raw.Capabilities.InputConverter["targetTypes"]
	switch {
	case hasOne && hasMany:
		return errors.New("manifest: inputConverter declares both targetType and targetTypes; declare only one")
	case !hasOne && !hasMany:
		return errors.New("manifest: inputConverter needs a targetType or a targetTypes")
	case hasMany && len(c.TargetTypes) == 0:
		return errors.New("manifest: inputConverter targetTypes must list at least one type")
	}
	if hasOne && NormalizeExtension(c.TargetType) == "" {
		return errors.Errorf("manifest: inputConverter targetType %q is not an extension", c.TargetType)
	}
	for _, t := range c.TargetTypes {
		if NormalizeExtension(t) == "" {
			return errors.Errorf("manifest: inputConverter targetTypes entry %q is not an extension", t)
		}
	}
	return nil
}
