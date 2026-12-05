package plugins

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseManifest_Valid(t *testing.T) {
	t.Parallel()
	manifest := map[string]interface{}{
		"manifestVersion":  1,
		"id":               "enricher-goodreads",
		"name":             "Goodreads Enricher",
		"version":          "1.0.0",
		"description":      "Enriches book metadata from Goodreads",
		"homepage":         "https://github.com/shishobooks/plugin-goodreads",
		"license":          "MIT",
		"minShishoVersion": "0.5.0",
		"capabilities": map[string]interface{}{
			"metadataEnricher": map[string]interface{}{
				"description": "Fetches ratings and reviews from Goodreads",
				"fileTypes":   []string{"epub", "pdf"},
			},
			"httpAccess": map[string]interface{}{
				"description": "Access Goodreads API",
				"domains":     []string{"api.goodreads.com", "goodreads.com"},
			},
		},
		"configSchema": map[string]interface{}{
			"apiKey": map[string]interface{}{
				"type":        "string",
				"label":       "API Key",
				"description": "Your Goodreads API key",
				"required":    true,
				"secret":      true,
			},
		},
	}

	data, err := json.Marshal(manifest)
	require.NoError(t, err)

	m, err := ParseManifest(data)
	require.NoError(t, err)

	assert.Equal(t, 1, m.ManifestVersion)
	assert.Equal(t, "enricher-goodreads", m.ID)
	assert.Equal(t, "Goodreads Enricher", m.Name)
	assert.Equal(t, "1.0.0", m.Version)
	assert.Equal(t, "Enriches book metadata from Goodreads", m.Description)
	assert.Equal(t, "https://github.com/shishobooks/plugin-goodreads", m.Homepage)
	assert.Equal(t, "MIT", m.License)
	assert.Equal(t, "0.5.0", m.MinShishoVersion)

	require.NotNil(t, m.Capabilities.MetadataEnricher)
	assert.Equal(t, "Fetches ratings and reviews from Goodreads", m.Capabilities.MetadataEnricher.Description)
	assert.Equal(t, []string{"epub", "pdf"}, m.Capabilities.MetadataEnricher.FileTypes)

	require.NotNil(t, m.Capabilities.HTTPAccess)
	assert.Equal(t, "Access Goodreads API", m.Capabilities.HTTPAccess.Description)
	assert.Equal(t, []string{"api.goodreads.com", "goodreads.com"}, m.Capabilities.HTTPAccess.Domains)

	require.NotNil(t, m.ConfigSchema)
	apiKey, ok := m.ConfigSchema["apiKey"]
	require.True(t, ok)
	assert.Equal(t, "string", apiKey.Type)
	assert.Equal(t, "API Key", apiKey.Label)
	assert.Equal(t, "Your Goodreads API key", apiKey.Description)
	assert.True(t, apiKey.Required)
	assert.True(t, apiKey.Secret)
}

func TestParseManifest_MissingRequiredFields(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		manifest    map[string]interface{}
		expectedErr string
	}{
		{
			name: "missing manifestVersion",
			manifest: map[string]interface{}{
				"id":      "test-plugin",
				"name":    "Test Plugin",
				"version": "1.0.0",
			},
			expectedErr: "manifestVersion is required",
		},
		{
			name: "missing id",
			manifest: map[string]interface{}{
				"manifestVersion": 1,
				"name":            "Test Plugin",
				"version":         "1.0.0",
			},
			expectedErr: "id is required",
		},
		{
			name: "missing name",
			manifest: map[string]interface{}{
				"manifestVersion": 1,
				"id":              "test-plugin",
				"version":         "1.0.0",
			},
			expectedErr: "name is required",
		},
		{
			name: "missing version",
			manifest: map[string]interface{}{
				"manifestVersion": 1,
				"id":              "test-plugin",
				"name":            "Test Plugin",
			},
			expectedErr: "version is required",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			data, err := json.Marshal(tt.manifest)
			require.NoError(t, err)

			_, err = ParseManifest(data)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.expectedErr)
		})
	}
}

func TestParseManifest_UnsupportedManifestVersion(t *testing.T) {
	t.Parallel()
	manifest := map[string]interface{}{
		"manifestVersion": 99,
		"id":              "test-plugin",
		"name":            "Test Plugin",
		"version":         "1.0.0",
	}

	data, err := json.Marshal(manifest)
	require.NoError(t, err)

	_, err = ParseManifest(data)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unsupported manifestVersion 99")
}

func TestParseManifest_InputConverter(t *testing.T) {
	t.Parallel()
	manifest := map[string]interface{}{
		"manifestVersion": 1,
		"id":              "converter-cbz-to-epub",
		"name":            "CBZ to EPUB Converter",
		"version":         "1.0.0",
		"capabilities": map[string]interface{}{
			"inputConverter": map[string]interface{}{
				"description": "Converts CBZ files to EPUB",
				"sourceTypes": []string{"cbz", "cbr"},
				"mimeTypes":   []string{"application/x-cbz", "application/x-cbr"},
				"targetType":  "epub",
			},
		},
	}

	data, err := json.Marshal(manifest)
	require.NoError(t, err)

	m, err := ParseManifest(data)
	require.NoError(t, err)

	require.NotNil(t, m.Capabilities.InputConverter)
	assert.Equal(t, "Converts CBZ files to EPUB", m.Capabilities.InputConverter.Description)
	assert.Equal(t, []string{"cbz", "cbr"}, m.Capabilities.InputConverter.SourceTypes)
	assert.Equal(t, []string{"application/x-cbz", "application/x-cbr"}, m.Capabilities.InputConverter.MIMETypes)
	assert.Equal(t, "epub", m.Capabilities.InputConverter.TargetType)
}

func TestParseManifest_FileParser(t *testing.T) {
	t.Parallel()
	manifest := map[string]interface{}{
		"manifestVersion": 1,
		"id":              "parser-mobi",
		"name":            "MOBI Parser",
		"version":         "1.0.0",
		"capabilities": map[string]interface{}{
			"fileParser": map[string]interface{}{
				"description": "Parses MOBI and AZW3 files",
				"types":       []string{"mobi", "azw3"},
				"mimeTypes":   []string{"application/x-mobipocket-ebook", "application/x-mobi8-ebook"},
			},
		},
	}

	data, err := json.Marshal(manifest)
	require.NoError(t, err)

	m, err := ParseManifest(data)
	require.NoError(t, err)

	require.NotNil(t, m.Capabilities.FileParser)
	assert.Equal(t, "Parses MOBI and AZW3 files", m.Capabilities.FileParser.Description)
	assert.Equal(t, []string{"mobi", "azw3"}, m.Capabilities.FileParser.Types)
	assert.Equal(t, []string{"application/x-mobipocket-ebook", "application/x-mobi8-ebook"}, m.Capabilities.FileParser.MIMETypes)
}

func TestParseManifest_IdentifierTypes(t *testing.T) {
	t.Parallel()
	manifest := map[string]interface{}{
		"manifestVersion": 1,
		"id":              "identifier-goodreads",
		"name":            "Goodreads Identifiers",
		"version":         "1.0.0",
		"capabilities": map[string]interface{}{
			"identifierTypes": []map[string]interface{}{
				{
					"id":          "goodreads",
					"name":        "Goodreads ID",
					"urlTemplate": "https://www.goodreads.com/book/show/{value}",
					"pattern":     "^[0-9]+$",
				},
				{
					"id":          "librarything",
					"name":        "LibraryThing ID",
					"urlTemplate": "https://www.librarything.com/work/{value}",
					"pattern":     "^[0-9]+$",
				},
			},
		},
	}

	data, err := json.Marshal(manifest)
	require.NoError(t, err)

	m, err := ParseManifest(data)
	require.NoError(t, err)

	require.Len(t, m.Capabilities.IdentifierTypes, 2)

	assert.Equal(t, "goodreads", m.Capabilities.IdentifierTypes[0].ID)
	assert.Equal(t, "Goodreads ID", m.Capabilities.IdentifierTypes[0].Name)
	assert.Equal(t, "https://www.goodreads.com/book/show/{value}", m.Capabilities.IdentifierTypes[0].URLTemplate)
	assert.Equal(t, "^[0-9]+$", m.Capabilities.IdentifierTypes[0].Pattern)

	assert.Equal(t, "librarything", m.Capabilities.IdentifierTypes[1].ID)
	assert.Equal(t, "LibraryThing ID", m.Capabilities.IdentifierTypes[1].Name)
	assert.Equal(t, "https://www.librarything.com/work/{value}", m.Capabilities.IdentifierTypes[1].URLTemplate)
	assert.Equal(t, "^[0-9]+$", m.Capabilities.IdentifierTypes[1].Pattern)
}

func TestParseManifest_FileParserReservedExtensions(t *testing.T) {
	t.Parallel()
	manifest := map[string]interface{}{
		"manifestVersion": 1,
		"id":              "parser-custom-epub",
		"name":            "Custom EPUB Parser",
		"version":         "1.0.0",
		"capabilities": map[string]interface{}{
			"fileParser": map[string]interface{}{
				"description": "Custom parser for EPUB files",
				"types":       []string{"epub"},
				"mimeTypes":   []string{"application/epub+zip"},
			},
		},
	}

	data, err := json.Marshal(manifest)
	require.NoError(t, err)

	// Parsing should succeed even with reserved extensions like "epub".
	// Reserved extension checking happens at load time, not parse time.
	m, err := ParseManifest(data)
	require.NoError(t, err)

	require.NotNil(t, m.Capabilities.FileParser)
	assert.Equal(t, []string{"epub"}, m.Capabilities.FileParser.Types)
	assert.Equal(t, []string{"application/epub+zip"}, m.Capabilities.FileParser.MIMETypes)
}

func TestIsValidMetadataField(t *testing.T) {
	t.Parallel()

	// All expected fields are valid
	expected := []string{
		"title", "subtitle", "authors", "narrators",
		"series", "seriesNumber", "genres", "tags",
		"description", "publisher", "url",
		"releaseDate", "cover", "identifiers",
		"language", "abridged",
	}
	for _, field := range expected {
		assert.True(t, IsValidMetadataField(field), "expected %q to be valid", field)
	}

	// Unknown fields are rejected
	assert.False(t, IsValidMetadataField("unknown"))
	assert.False(t, IsValidMetadataField(""))
	assert.False(t, IsValidMetadataField("Language")) // case-sensitive
}

// A KePub is an EPUB, and was typed as one before KePub was a File Type, so
// an enricher declaring "epub" keeps running on KePub Files.
func TestMetadataEnricherCap_HandlesFileType(t *testing.T) {
	t.Parallel()

	epubOnly := &MetadataEnricherCap{FileTypes: []string{"epub"}}
	assert.True(t, epubOnly.HandlesFileType("epub"))
	assert.True(t, epubOnly.HandlesFileType("kepub"))
	assert.False(t, epubOnly.HandlesFileType("cbz"))

	kepubOnly := &MetadataEnricherCap{FileTypes: []string{"kepub"}}
	assert.True(t, kepubOnly.HandlesFileType("kepub"))
	assert.False(t, kepubOnly.HandlesFileType("epub"))
}

// An enricher that leaves fileTypes out of its manifest runs on every File
// Type, as the manifest reference documents. One that lists none, with
// "fileTypes": [], runs on none, as it always has.
func TestMetadataEnricherCap_OmittedFileTypesHandlesEveryFileType(t *testing.T) {
	t.Parallel()

	fileTypes := []string{"epub", "kepub", "cbz", "m4b", "pdf", "mobi", "lcx"}

	var omitted MetadataEnricherCap
	require.NoError(t, json.Unmarshal([]byte(`{"fields":["title"]}`), &omitted))
	for _, fileType := range fileTypes {
		assert.True(t, omitted.HandlesFileType(fileType), "file type %s", fileType)
	}

	var empty MetadataEnricherCap
	require.NoError(t, json.Unmarshal([]byte(`{"fields":["title"],"fileTypes":[]}`), &empty))
	for _, fileType := range fileTypes {
		assert.False(t, empty.HandlesFileType(fileType), "file type %s", fileType)
	}
}

func TestMetadataEnricherCap_NullFileTypesHandlesNoFileType(t *testing.T) {
	t.Parallel()

	// An explicit null is not an omitted key: like an empty list, it matches
	// no file type, in the manifest and in a repository index, and the
	// capability reaches the app as an empty list so it says "none".
	for _, key := range []string{"fileTypes", "FileTypes"} {
		manifest := []byte(`{
			"manifestVersion": 1, "id": "enricher", "name": "Enricher", "version": "1.0.0",
			"capabilities": {"metadataEnricher": {"fields": ["title"], "` + key + `": null}}
		}`)
		m, err := ParseManifest(manifest)
		require.NoError(t, err, key)
		enricher := m.Capabilities.MetadataEnricher
		require.NotNil(t, enricher, key)
		for _, fileType := range []string{"epub", "kepub", "cbz", "m4b", "pdf"} {
			assert.False(t, enricher.HandlesFileType(fileType), "%s: file type %s", key, fileType)
		}

		out, err := json.Marshal(enricher)
		require.NoError(t, err)
		assert.JSONEq(t, `{"description":"","fileTypes":[],"fields":["title"]}`, string(out), key)

		var index PluginVersion
		require.NoError(t, json.Unmarshal([]byte(`{"capabilities":{"metadataEnricher":{"`+key+`":null}}}`), &index), key)
		require.NotNil(t, index.Capabilities)
		assert.False(t, index.Capabilities.MetadataEnricher.HandlesFileType("epub"), key)
	}
}

func converterManifest(t *testing.T, converter map[string]interface{}) []byte {
	t.Helper()
	data, err := json.Marshal(map[string]interface{}{
		"manifestVersion": 1,
		"id":              "converter",
		"name":            "Converter",
		"version":         "1.0.0",
		"capabilities":    map[string]interface{}{"inputConverter": converter},
	})
	require.NoError(t, err)
	return data
}

func TestParseManifest_InputConverterTargetTypeAlone(t *testing.T) {
	t.Parallel()
	m, err := ParseManifest(converterManifest(t, map[string]interface{}{
		"sourceTypes": []string{"mobi"},
		"targetType":  "epub",
	}))
	require.NoError(t, err)
	assert.Equal(t, []string{"epub"}, m.Capabilities.InputConverter.Targets())
}

func TestParseManifest_InputConverterTargetTypesAlone(t *testing.T) {
	t.Parallel()
	m, err := ParseManifest(converterManifest(t, map[string]interface{}{
		"sourceTypes": []string{"epub", "pdf"},
		"targetTypes": []string{"epub", "pdf"},
	}))
	require.NoError(t, err)
	assert.Equal(t, []string{"epub", "pdf"}, m.Capabilities.InputConverter.TargetTypes)
	assert.Equal(t, []string{"epub", "pdf"}, m.Capabilities.InputConverter.Targets())
}

func TestParseManifest_InputConverterTargetTypeAndTargetTypes(t *testing.T) {
	t.Parallel()
	for name, targetTypes := range map[string][]string{
		"listed": {"epub"},
		"empty":  {},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := ParseManifest(converterManifest(t, map[string]interface{}{
				"sourceTypes": []string{"mobi"},
				"targetType":  "epub",
				"targetTypes": targetTypes,
			}))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "both targetType and targetTypes")
		})
	}
}

func TestParseManifest_InputConverterNoTargetType(t *testing.T) {
	t.Parallel()
	for name, converter := range map[string]map[string]interface{}{
		"neither":           {"sourceTypes": []string{"mobi"}},
		"empty targetTypes": {"sourceTypes": []string{"mobi"}, "targetTypes": []string{}},
		"empty entry":       {"sourceTypes": []string{"mobi"}, "targetTypes": []string{"epub", ""}},
		"dot":               {"sourceTypes": []string{"mobi"}, "targetType": "."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := ParseManifest(converterManifest(t, converter))
			require.Error(t, err)
			assert.Contains(t, err.Error(), "targetType")
		})
	}
}

// "*" in httpAccess.domains loads alone and beside named entries.
func TestParseManifest_HTTPAccessAnyHost(t *testing.T) {
	t.Parallel()
	for _, domains := range [][]string{{"*"}, {"*", "forge.example.lan", "*.example.com"}} {
		data, err := json.Marshal(map[string]interface{}{
			"manifestVersion": 1,
			"id":              "any-host",
			"name":            "Any Host",
			"version":         "1.0.0",
			"capabilities": map[string]interface{}{
				"httpAccess": map[string]interface{}{"domains": domains},
			},
		})
		require.NoError(t, err)
		m, err := ParseManifest(data)
		require.NoError(t, err, "domains %v", domains)
		assert.Equal(t, domains, m.Capabilities.HTTPAccess.Domains)
	}
}
