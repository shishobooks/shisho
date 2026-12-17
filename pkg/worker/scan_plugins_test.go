package worker

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/plugins"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestContextWithPlugins creates a test context with a plugin manager attached.
func newTestContextWithPlugins(t *testing.T, pluginDir string) *testContext {
	t.Helper()

	tc := newTestContext(t)

	pluginService := plugins.NewService(tc.db)
	pm := plugins.NewManager(pluginService, pluginDir, "")

	tc.worker.pluginService = pluginService
	tc.worker.pluginManager = pm
	return tc
}

// installTestPlugin creates a plugin on disk and registers it in the database.
// Uses "test" scope for all test plugins.
func installTestPlugin(t *testing.T, tc *testContext, pluginDir, id, manifestJSON, mainJS string) {
	t.Helper()

	const scope = "test"
	destDir := filepath.Join(pluginDir, scope, id)
	err := os.MkdirAll(destDir, 0755)
	require.NoError(t, err)

	err = os.WriteFile(filepath.Join(destDir, "manifest.json"), []byte(manifestJSON), 0644)
	require.NoError(t, err)
	err = os.WriteFile(filepath.Join(destDir, "main.js"), []byte(mainJS), 0644)
	require.NoError(t, err)

	plugin := &models.Plugin{
		Scope:       scope,
		ID:          id,
		Name:        id,
		Version:     "1.0.0",
		Status:      models.PluginStatusActive,
		InstalledAt: time.Now(),
	}
	err = plugins.NewService(tc.db).InstallPlugin(context.Background(), plugin)
	require.NoError(t, err)
}

// TestScanWithPluginFileParser verifies that files with plugin-registered extensions
// are discovered during scan and parsed by the plugin file parser.
func TestScanWithPluginFileParser(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	manifest := `{
  "manifestVersion": 1,
  "id": "docx-parser",
  "name": "DOCX Parser",
  "version": "1.0.0",
  "capabilities": {
    "fileParser": {
      "description": "Parses DOCX files",
      "types": ["docx"]
    }
  }
}`

	// Plugin that returns metadata from a "DOCX" file
	mainJS := `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        return {
          title: "DOCX Book Title",
          authors: [{name: "DOCX Author", role: ""}],
          description: "A DOCX book parsed by plugin"
        };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "docx-parser", manifest, mainJS)

	// Load the plugin
	err := tc.worker.pluginManager.LoadAll(context.Background())
	require.NoError(t, err)

	// Create library with a .docx file
	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})

	bookDir := filepath.Join(libraryPath, "Test Book")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

	// Create a fake DOCX file (just content; no MIME validation since mimeTypes not declared)
	docxPath := filepath.Join(bookDir, "test.docx")
	err = os.WriteFile(docxPath, []byte("fake docx content"), 0644)
	require.NoError(t, err)

	// Run scan
	err = tc.runScan()
	require.NoError(t, err)

	// Verify the book was created with plugin-parsed metadata
	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)

	book := allBooks[0]
	assert.Equal(t, "DOCX Book Title", book.Title)
	require.NotNil(t, book.Description)
	assert.Equal(t, "A DOCX book parsed by plugin", *book.Description)
	require.Len(t, book.Authors, 1)
	assert.Equal(t, "DOCX Author", book.Authors[0].Person.Name)

	// Verify DataSource includes plugin identity
	assert.Equal(t, "plugin:test/docx-parser", book.TitleSource)

	// Verify file type
	files := tc.listFiles()
	require.Len(t, files, 1)
	assert.Equal(t, "docx", files[0].FileType)
}

// TestScanWithPluginFileParser_MIMEValidation verifies that MIME type validation
// is enforced when the plugin declares mimeTypes.
func TestScanWithPluginFileParser_MIMEValidation(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	manifest := `{
  "manifestVersion": 1,
  "id": "pdf-strict",
  "name": "PDF Parser Strict",
  "version": "1.0.0",
  "capabilities": {
    "fileParser": {
      "description": "Parses PDF files with MIME validation",
      "types": ["pdf"],
      "mimeTypes": ["application/pdf"]
    }
  }
}`

	mainJS := `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        return { title: "Should Not Parse" };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "pdf-strict", manifest, mainJS)

	err := tc.worker.pluginManager.LoadAll(context.Background())
	require.NoError(t, err)

	// Create library with a file that has .pdf extension but is actually plain text
	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})

	bookDir := filepath.Join(libraryPath, "Fake PDF")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

	// This file has .pdf extension but its content is plain text (MIME: text/plain)
	fakePdfPath := filepath.Join(bookDir, "fake.pdf")
	err = os.WriteFile(fakePdfPath, []byte("this is just plain text, not a real PDF"), 0644)
	require.NoError(t, err)

	// Run scan - should not crash, but file should not be parsed
	err = tc.runScan()
	require.NoError(t, err)

	// File should not be parsed because MIME type doesn't match
	allBooks := tc.listBooks()
	assert.Empty(t, allBooks, "file with wrong MIME type should not be parsed")
}

// TestScanWithPluginFileParser_MIMEValidation_ValidFile verifies that files
// with correct MIME types pass validation and get parsed.
func TestScanWithPluginFileParser_MIMEValidation_ValidFile(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	manifest := `{
  "manifestVersion": 1,
  "id": "zip-parser",
  "name": "ZIP Parser",
  "version": "1.0.0",
  "capabilities": {
    "fileParser": {
      "description": "Parses ZIP files",
      "types": ["zip"],
      "mimeTypes": ["application/zip"]
    }
  }
}`

	mainJS := `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        return { title: "Zip Archive Book" };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "zip-parser", manifest, mainJS)

	err := tc.worker.pluginManager.LoadAll(context.Background())
	require.NoError(t, err)

	// Create a real zip file
	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})

	bookDir := filepath.Join(libraryPath, "Zip Book")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

	// Create a valid ZIP file (minimum valid zip: empty archive)
	// PK\x05\x06 is the end-of-central-directory signature for an empty ZIP
	zipContent := []byte{
		0x50, 0x4B, 0x05, 0x06, // End of central dir signature
		0x00, 0x00, // Number of this disk
		0x00, 0x00, // Disk where central directory starts
		0x00, 0x00, // Number of central directory records on this disk
		0x00, 0x00, // Total number of central directory records
		0x00, 0x00, 0x00, 0x00, // Size of central directory
		0x00, 0x00, 0x00, 0x00, // Offset of start of central directory
		0x00, 0x00, // Comment length
	}
	zipPath := filepath.Join(bookDir, "archive.zip")
	err = os.WriteFile(zipPath, zipContent, 0644)
	require.NoError(t, err)

	// Run scan
	err = tc.runScan()
	require.NoError(t, err)

	// File should be parsed because MIME type matches
	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	assert.Equal(t, "Zip Archive Book", allBooks[0].Title)
}

func TestScanWithPluginFileParser_MIMEValidation_Alias(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	manifest := `{
  "manifestVersion": 1,
  "id": "matroska-parser",
  "name": "Matroska Parser",
  "version": "1.0.0",
  "capabilities": {
    "fileParser": {
      "description": "Parses Matroska files using a legacy MIME alias",
      "types": ["mkvtest"],
      "mimeTypes": ["video/x-matroska"]
    }
  }
}`

	mainJS := `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        return { title: "Matroska Book" };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "matroska-parser", manifest, mainJS)

	err := tc.worker.pluginManager.LoadAll(context.Background())
	require.NoError(t, err)

	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})

	bookDir := filepath.Join(libraryPath, "Matroska Book")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

	matroskaContent := []byte{
		0x1A, 0x45, 0xDF, 0xA3,
		0x42, 0x82, 0x88,
		'm', 'a', 't', 'r', 'o', 's', 'k', 'a',
	}
	matroskaPath := filepath.Join(bookDir, "book.mkvtest")
	err = os.WriteFile(matroskaPath, matroskaContent, 0644)
	require.NoError(t, err)

	err = tc.runScan()
	require.NoError(t, err)

	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	assert.Equal(t, "Matroska Book", allBooks[0].Title)
}

// TestScanWithPluginInputConverter verifies that input converters run during scan
// and the converted files get parsed.
func TestScanWithPluginInputConverter(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	// Install a converter plugin that converts .testconv files to .epub
	converterManifest := `{
  "manifestVersion": 1,
  "id": "testconv-converter",
  "name": "TestConv Converter",
  "version": "1.0.0",
  "capabilities": {
    "inputConverter": {
      "description": "Converts testconv to epub",
      "sourceTypes": ["testconv"],
      "targetType": "epub"
    }
  }
}`

	// The converter creates a minimal EPUB-like file (extension .epub)
	// Since we're testing the converter flow, we need the output to be parseable
	// by the built-in EPUB parser, or tracked as a file.
	// For simplicity, we create a file that will fail EPUB parsing but still get indexed.
	converterMainJS := `var plugin = (function() {
  return {
    inputConverter: {
      convert: function(ctx) {
        var content = shisho.fs.readTextFile(ctx.sourcePath);
        var targetPath = ctx.targetDir + "/converted.epub";
        shisho.fs.writeTextFile(targetPath, content);
        return { success: true, targetPath: targetPath };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "testconv-converter", converterManifest, converterMainJS)

	// Set up plugin ordering so the converter is found
	pluginService := plugins.NewService(tc.db)
	err := pluginService.AppendToOrder(context.Background(), models.PluginHookInputConverter, "test", "testconv-converter")
	require.NoError(t, err)

	err = tc.worker.pluginManager.LoadAll(context.Background())
	require.NoError(t, err)

	// Verify the converter extension is registered
	convExts := tc.worker.pluginManager.RegisteredConverterExtensions()
	assert.Contains(t, convExts, "testconv")

	// Create library with a .testconv file
	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})

	bookDir := filepath.Join(libraryPath, "Converted Book")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

	testconvPath := filepath.Join(bookDir, "myfile.testconv")
	err = os.WriteFile(testconvPath, []byte("test conversion content"), 0644)
	require.NoError(t, err)

	// Run scan
	err = tc.runScan()
	require.NoError(t, err)

	// The converter should have created a converted.epub file
	convertedPath := filepath.Join(bookDir, "converted.epub")
	_, statErr := os.Stat(convertedPath)
	assert.NoError(t, statErr, "converted file should exist in library directory")
}

// TestScanWithPluginInputConverter_MIMEValidation verifies that input converters
// respect MIME type validation during scan.
func TestScanWithPluginInputConverter_MIMEValidation(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	manifest := `{
  "manifestVersion": 1,
  "id": "strict-converter",
  "name": "Strict Converter",
  "version": "1.0.0",
  "capabilities": {
    "inputConverter": {
      "description": "Only converts real ZIP files with .testzip extension",
      "sourceTypes": ["testzip"],
      "mimeTypes": ["application/zip"],
      "targetType": "epub"
    }
  }
}`

	mainJS := `var plugin = (function() {
  return {
    inputConverter: {
      convert: function(ctx) {
        var targetPath = ctx.targetDir + "/converted.epub";
        shisho.fs.writeTextFile(targetPath, "converted");
        return { success: true, targetPath: targetPath };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "strict-converter", manifest, mainJS)

	pluginService := plugins.NewService(tc.db)
	err := pluginService.AppendToOrder(context.Background(), models.PluginHookInputConverter, "test", "strict-converter")
	require.NoError(t, err)

	err = tc.worker.pluginManager.LoadAll(context.Background())
	require.NoError(t, err)

	// Create library with a .testzip file that is actually plain text
	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})

	bookDir := filepath.Join(libraryPath, "Fake Zip")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

	fakePath := filepath.Join(bookDir, "fake.testzip")
	err = os.WriteFile(fakePath, []byte("not a zip file"), 0644)
	require.NoError(t, err)

	// Run scan - converter should NOT run because MIME doesn't match
	err = tc.runScan()
	require.NoError(t, err)

	// No converted file should exist
	convertedPath := filepath.Join(bookDir, "converted.epub")
	_, statErr := os.Stat(convertedPath)
	assert.True(t, os.IsNotExist(statErr), "converter should not produce output when MIME type doesn't match")
}

func TestScanWithPluginInputConverter_MIMEValidation_Alias(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	manifest := `{
  "manifestVersion": 1,
  "id": "matroska-converter",
  "name": "Matroska Converter",
  "version": "1.0.0",
  "capabilities": {
    "inputConverter": {
      "description": "Converts Matroska files using a legacy MIME alias",
      "sourceTypes": ["mkvconv"],
      "mimeTypes": ["video/x-matroska"],
      "targetType": "epub"
    }
  }
}`

	mainJS := `var plugin = (function() {
  return {
    inputConverter: {
      convert: function(ctx) {
        var targetPath = ctx.targetDir + "/converted.epub";
        shisho.fs.writeTextFile(targetPath, "converted");
        return { success: true, targetPath: targetPath };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "matroska-converter", manifest, mainJS)

	pluginService := plugins.NewService(tc.db)
	err := pluginService.AppendToOrder(context.Background(), models.PluginHookInputConverter, "test", "matroska-converter")
	require.NoError(t, err)

	err = tc.worker.pluginManager.LoadAll(context.Background())
	require.NoError(t, err)

	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})

	bookDir := filepath.Join(libraryPath, "Matroska Conversion")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

	matroskaContent := []byte{
		0x1A, 0x45, 0xDF, 0xA3,
		0x42, 0x82, 0x88,
		'm', 'a', 't', 'r', 'o', 's', 'k', 'a',
	}
	matroskaPath := filepath.Join(bookDir, "book.mkvconv")
	err = os.WriteFile(matroskaPath, matroskaContent, 0644)
	require.NoError(t, err)

	err = tc.runScan()
	require.NoError(t, err)

	convertedPath := filepath.Join(bookDir, "converted.epub")
	_, statErr := os.Stat(convertedPath)
	assert.NoError(t, statErr, "converter should accept a declared MIME alias")
}

// TestScanWithPluginMetadataEnricher verifies that enrichers are called during scan
// and their results are merged into file metadata.
func TestScanWithPluginMetadataEnricher(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	// Install a file parser plugin for .enrichtest files
	parserManifest := `{
  "manifestVersion": 1,
  "id": "enrichtest-parser",
  "name": "EnrichTest Parser",
  "version": "1.0.0",
  "capabilities": {
    "fileParser": {
      "description": "Parses enrichtest files",
      "types": ["enrichtest"]
    }
  }
}`
	parserMainJS := `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        return {
          title: "Enrichable Book",
          authors: [{name: "Original Author", role: ""}]
        };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "enrichtest-parser", parserManifest, parserMainJS)

	// Install an enricher plugin that adds genres and description
	enricherManifest := `{
  "manifestVersion": 1,
  "id": "test-enricher",
  "name": "Test Enricher",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "description": "Enriches enrichtest files with extra metadata",
      "fileTypes": ["enrichtest"],
      "fields": ["description", "genres"]
    }
  }
}`
	enricherMainJS := `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(ctx) {
        return { results: [{
          title: ctx.query,
          description: "Enriched description for: " + ctx.query,
          genres: ["Fantasy", "Adventure"]
        }] };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "test-enricher", enricherManifest, enricherMainJS)

	// Set up ordering for enricher
	pluginService := plugins.NewService(tc.db)
	err := pluginService.AppendToOrder(context.Background(), models.PluginHookMetadataEnricher, "test", "test-enricher")
	require.NoError(t, err)

	err = tc.worker.pluginManager.LoadAll(context.Background())
	require.NoError(t, err)

	// Create library with a .enrichtest file
	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})

	bookDir := filepath.Join(libraryPath, "Enriched Book")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

	testPath := filepath.Join(bookDir, "test.enrichtest")
	err = os.WriteFile(testPath, []byte("enrichtest content"), 0644)
	require.NoError(t, err)

	// Run scan
	err = tc.runScan()
	require.NoError(t, err)

	// Verify book has both parser and enricher metadata
	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)

	book := allBooks[0]
	assert.Equal(t, "Enrichable Book", book.Title)
	require.NotNil(t, book.Description)
	assert.Equal(t, "Enriched description for: Enrichable Book", *book.Description)
	require.Len(t, book.Authors, 1)
	assert.Equal(t, "Original Author", book.Authors[0].Person.Name)
	// Genres should come from enricher
	require.Len(t, book.BookGenres, 2)

	// DataSource for enriched fields should include enricher plugin identity
	require.NotNil(t, book.DescriptionSource)
	assert.Equal(t, "plugin:test/test-enricher", *book.DescriptionSource)
}

// TestScanWithPlugins_ShishoLogReachesTheJobLog verifies that what a file
// parser and an enricher log with shisho.log during a scan lands in the
// scan's job log, tagged with the plugin.
func TestScanWithPlugins_ShishoLogReachesTheJobLog(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	installTestPlugin(t, tc, pluginDir, "logtest-parser", `{
  "manifestVersion": 1,
  "id": "logtest-parser",
  "name": "LogTest Parser",
  "version": "1.0.0",
  "capabilities": {"fileParser": {"types": ["logtest"]}}
}`, `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        shisho.log.warn("parsing " + ctx.filePath);
        return { title: "Logged Book" };
      }
    }
  };
})();`)
	installTestPlugin(t, tc, pluginDir, "logtest-enricher", `{
  "manifestVersion": 1,
  "id": "logtest-enricher",
  "name": "LogTest Enricher",
  "version": "1.0.0",
  "capabilities": {"metadataEnricher": {"fileTypes": ["logtest"], "fields": ["description"]}}
}`, `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(ctx) {
        shisho.log.info("searching for " + ctx.query);
        return { results: [] };
      }
    }
  };
})();`)
	require.NoError(t, plugins.NewService(tc.db).AppendToOrder(context.Background(), models.PluginHookMetadataEnricher, "test", "logtest-enricher"))
	require.NoError(t, tc.worker.pluginManager.LoadAll(context.Background()))

	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})
	bookPath := filepath.Join(libraryPath, "Logged Book", "book.logtest")
	require.NoError(t, os.MkdirAll(filepath.Dir(bookPath), 0755))
	require.NoError(t, os.WriteFile(bookPath, []byte("content"), 0644))

	logs := tc.runScanWithJob()
	assert.Len(t, logsWith(logs, models.LogLevelWarn, "logtest-parser", "parsing "+bookPath), 1)
	assert.Len(t, logsWith(logs, models.LogLevelInfo, "logtest-enricher", "searching for Logged Book"), 1)
}

// TestScanWithPluginMetadataEnricher_FileTypeFiltering verifies that enrichers
// only run for their declared file types.
func TestScanWithPluginMetadataEnricher_FileTypeFiltering(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	// Parser for .fmtx files
	parserManifest := `{
  "manifestVersion": 1,
  "id": "fmtx-parser",
  "name": "FmtX Parser",
  "version": "1.0.0",
  "capabilities": {
    "fileParser": {
      "description": "Parses fmtx files",
      "types": ["fmtx"]
    }
  }
}`
	parserMainJS := `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        return { title: "FmtX File" };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "fmtx-parser", parserManifest, parserMainJS)

	// Enricher that only handles "epub" files (not fmtx)
	enricherManifest := `{
  "manifestVersion": 1,
  "id": "epub-only-enricher",
  "name": "EPUB Only Enricher",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "description": "Only enriches epub files",
      "fileTypes": ["epub"],
      "fields": ["description"]
    }
  }
}`
	enricherMainJS := `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(ctx) {
        return { results: [{
          title: ctx.query,
          description: "SHOULD NOT APPEAR"
        }] };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "epub-only-enricher", enricherManifest, enricherMainJS)

	pluginService := plugins.NewService(tc.db)
	err := pluginService.AppendToOrder(context.Background(), models.PluginHookMetadataEnricher, "test", "epub-only-enricher")
	require.NoError(t, err)

	err = tc.worker.pluginManager.LoadAll(context.Background())
	require.NoError(t, err)

	// Create library with a .fmtx file
	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})

	bookDir := filepath.Join(libraryPath, "FmtX Book")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

	testPath := filepath.Join(bookDir, "test.fmtx")
	err = os.WriteFile(testPath, []byte("fmtx content"), 0644)
	require.NoError(t, err)

	// Run scan
	err = tc.runScan()
	require.NoError(t, err)

	// Enricher should NOT have run (file type mismatch)
	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	assert.Equal(t, "FmtX File", allBooks[0].Title)
	assert.Nil(t, allBooks[0].Description, "enricher should not have run for non-epub file type")
}

// TestScanWithPluginMetadataEnricher_Ordering verifies that enrichers respect
// user-defined ordering (first enricher's values win).
func TestScanWithPluginMetadataEnricher_Ordering(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	// Parser for .ordtest files
	parserManifest := `{
  "manifestVersion": 1,
  "id": "ordtest-parser",
  "name": "OrdTest Parser",
  "version": "1.0.0",
  "capabilities": {
    "fileParser": {
      "description": "Parses ordtest files",
      "types": ["ordtest"]
    }
  }
}`
	parserMainJS := `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        return { title: "Order Test Book" };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "ordtest-parser", parserManifest, parserMainJS)

	// First enricher (higher priority) - provides description
	enricher1Manifest := `{
  "manifestVersion": 1,
  "id": "enricher-first",
  "name": "First Enricher",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "description": "First enricher",
      "fileTypes": ["ordtest"],
      "fields": ["description"]
    }
  }
}`
	enricher1MainJS := `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(ctx) {
        return { results: [{
          title: ctx.query,
          description: "From First Enricher"
        }] };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "enricher-first", enricher1Manifest, enricher1MainJS)

	// Second enricher (lower priority) - also provides description
	enricher2Manifest := `{
  "manifestVersion": 1,
  "id": "enricher-second",
  "name": "Second Enricher",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "description": "Second enricher",
      "fileTypes": ["ordtest"],
      "fields": ["description"]
    }
  }
}`
	enricher2MainJS := `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(ctx) {
        return { results: [{
          title: ctx.query,
          description: "From Second Enricher"
        }] };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "enricher-second", enricher2Manifest, enricher2MainJS)

	// Set ordering: first enricher has priority
	pluginService := plugins.NewService(tc.db)
	err := pluginService.AppendToOrder(context.Background(), models.PluginHookMetadataEnricher, "test", "enricher-first")
	require.NoError(t, err)
	err = pluginService.AppendToOrder(context.Background(), models.PluginHookMetadataEnricher, "test", "enricher-second")
	require.NoError(t, err)

	err = tc.worker.pluginManager.LoadAll(context.Background())
	require.NoError(t, err)

	// Create library with .ordtest file
	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})

	bookDir := filepath.Join(libraryPath, "Order Book")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

	testPath := filepath.Join(bookDir, "test.ordtest")
	err = os.WriteFile(testPath, []byte("ordtest content"), 0644)
	require.NoError(t, err)

	// Run scan
	err = tc.runScan()
	require.NoError(t, err)

	// First enricher's description should win
	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	require.NotNil(t, allBooks[0].Description)
	assert.Equal(t, "From First Enricher", *allBooks[0].Description,
		"first enricher's value should win per 'first non-empty wins' rule")

	// DataSource should identify the first enricher that contributed
	require.NotNil(t, allBooks[0].DescriptionSource)
	assert.Equal(t, "plugin:test/enricher-first", *allBooks[0].DescriptionSource)
}

// TestScanWithPluginMetadataEnricher_CascadingFieldSources verifies that when
// multiple enrichers provide different fields, each field's source accurately
// reflects which enricher contributed it (per-field first-wins with correct sources).
func TestScanWithPluginMetadataEnricher_CascadingFieldSources(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	// Parser for .casctest files - provides only a title
	parserManifest := `{
  "manifestVersion": 1,
  "id": "casctest-parser",
  "name": "CascTest Parser",
  "version": "1.0.0",
  "capabilities": {
    "fileParser": {
      "description": "Parses casctest files",
      "types": ["casctest"]
    }
  }
}`
	parserMainJS := `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        return { title: "Cascade Test Book" };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "casctest-parser", parserManifest, parserMainJS)

	// First enricher: provides description and title (title should win since parser doesn't set it on book)
	enricher1Manifest := `{
  "manifestVersion": 1,
  "id": "enricher-alpha",
  "name": "Alpha Enricher",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "description": "Provides description",
      "fileTypes": ["casctest"],
      "fields": ["description", "publisher"]
    }
  }
}`
	enricher1MainJS := `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(ctx) {
        return { results: [{
          title: ctx.query,
          description: "Description from Alpha",
          publisher: "Publisher from Alpha"
        }] };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "enricher-alpha", enricher1Manifest, enricher1MainJS)

	// Second enricher: provides genres and also tries to set description (should be ignored)
	enricher2Manifest := `{
  "manifestVersion": 1,
  "id": "enricher-beta",
  "name": "Beta Enricher",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "description": "Provides genres",
      "fileTypes": ["casctest"],
      "fields": ["description", "genres", "tags"]
    }
  }
}`
	enricher2MainJS := `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(ctx) {
        return { results: [{
          title: ctx.query,
          description: "Description from Beta (should be ignored)",
          genres: ["Action", "Fantasy"],
          tags: ["tag-from-beta"]
        }] };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "enricher-beta", enricher2Manifest, enricher2MainJS)

	// Set ordering: alpha first, beta second
	pluginService := plugins.NewService(tc.db)
	err := pluginService.AppendToOrder(context.Background(), models.PluginHookMetadataEnricher, "test", "enricher-alpha")
	require.NoError(t, err)
	err = pluginService.AppendToOrder(context.Background(), models.PluginHookMetadataEnricher, "test", "enricher-beta")
	require.NoError(t, err)

	err = tc.worker.pluginManager.LoadAll(context.Background())
	require.NoError(t, err)

	// Create library with .casctest file
	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})

	bookDir := filepath.Join(libraryPath, "Cascade Book")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

	testPath := filepath.Join(bookDir, "test.casctest")
	err = os.WriteFile(testPath, []byte("casctest content"), 0644)
	require.NoError(t, err)

	// Run scan
	err = tc.runScan()
	require.NoError(t, err)

	// Verify field values
	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	book := allBooks[0]

	// Description should come from alpha (first enricher)
	require.NotNil(t, book.Description)
	assert.Equal(t, "Description from Alpha", *book.Description)

	// Genres should come from beta (alpha didn't provide genres)
	require.Len(t, book.BookGenres, 2)

	// Verify per-field sources
	alphaSource := "plugin:test/enricher-alpha"
	betaSource := "plugin:test/enricher-beta"

	// Description source should be alpha
	require.NotNil(t, book.DescriptionSource)
	assert.Equal(t, alphaSource, *book.DescriptionSource,
		"DescriptionSource should reflect alpha enricher which provided it")

	// Genre source should be beta
	require.NotNil(t, book.GenreSource)
	assert.Equal(t, betaSource, *book.GenreSource,
		"GenreSource should reflect beta enricher which provided genres")

	// Tag source should be beta
	require.NotNil(t, book.TagSource)
	assert.Equal(t, betaSource, *book.TagSource,
		"TagSource should reflect beta enricher which provided tags")

	// Publisher source should be alpha
	file := book.Files[0]
	require.NotNil(t, file.PublisherSource)
	assert.Equal(t, alphaSource, *file.PublisherSource,
		"PublisherSource should reflect alpha enricher which provided it")
}

// TestScanWithPluginFileParser_AllSourcesSet verifies that when a plugin file parser
// returns all possible metadata fields, every corresponding source field is set correctly.
func TestScanWithPluginFileParser_AllSourcesSet(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	manifest := `{
  "manifestVersion": 1,
  "id": "full-parser",
  "name": "Full Parser",
  "version": "1.0.0",
  "capabilities": {
    "fileParser": {
      "description": "Returns all metadata fields",
      "types": ["fulltest"]
    }
  }
}`

	// Plugin that returns every possible metadata field
	mainJS := `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        return {
          title: "Full Title",
          subtitle: "Full Subtitle",
          authors: [{name: "Parser Author", role: ""}],
          narrators: ["Parser Narrator"],
          series: "Parser Series",
          seriesNumber: 3,
          genres: ["SciFi", "Thriller"],
          tags: ["tag-one", "tag-two"],
          description: "Parser description text",
          publisher: "Parser Publisher",
          url: "https://example.com/parser-book",
          releaseDate: "2024-06-15T00:00:00Z",
          identifiers: [{type: "isbn_13", value: "9781234567890"}],
          chapters: [{title: "Chapter 1", startPage: 0}, {title: "Chapter 2", startPage: 5}],
          pageCount: 42,
          duration: 3600,
          bitrateBps: 128000
        };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "full-parser", manifest, mainJS)

	err := tc.worker.pluginManager.LoadAll(context.Background())
	require.NoError(t, err)

	// Create library with a .fulltest file
	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})

	bookDir := filepath.Join(libraryPath, "Full Source Test")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

	testPath := filepath.Join(bookDir, "test.fulltest")
	err = os.WriteFile(testPath, []byte("fulltest content"), 0644)
	require.NoError(t, err)

	// Run scan
	err = tc.runScan()
	require.NoError(t, err)

	expectedSource := "plugin:test/full-parser"

	// Verify book-level sources
	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	book := allBooks[0]

	assert.Equal(t, "Full Title", book.Title)
	assert.Equal(t, expectedSource, book.TitleSource, "TitleSource should be set to plugin source")

	assert.NotEmpty(t, book.SortTitle)
	assert.Equal(t, expectedSource, book.SortTitleSource, "SortTitleSource should be set to plugin source")

	require.NotNil(t, book.Subtitle)
	assert.Equal(t, "Full Subtitle", *book.Subtitle)
	require.NotNil(t, book.SubtitleSource)
	assert.Equal(t, expectedSource, *book.SubtitleSource, "SubtitleSource should be set to plugin source")

	require.NotNil(t, book.Description)
	assert.Equal(t, "Parser description text", *book.Description)
	require.NotNil(t, book.DescriptionSource)
	assert.Equal(t, expectedSource, *book.DescriptionSource, "DescriptionSource should be set to plugin source")

	require.Len(t, book.Authors, 1)
	assert.Equal(t, "Parser Author", book.Authors[0].Person.Name)
	assert.Equal(t, expectedSource, book.AuthorSource, "AuthorSource should be set to plugin source")

	require.Len(t, book.BookGenres, 2)
	require.NotNil(t, book.GenreSource)
	assert.Equal(t, expectedSource, *book.GenreSource, "GenreSource should be set to plugin source")

	require.Len(t, book.BookTags, 2)
	require.NotNil(t, book.TagSource)
	assert.Equal(t, expectedSource, *book.TagSource, "TagSource should be set to plugin source")

	// Verify file-level sources (need RetrieveFileWithRelations for full data)
	files := tc.listFiles()
	require.Len(t, files, 1)
	file, err := tc.bookService.RetrieveFileWithRelations(tc.ctx, files[0].ID)
	require.NoError(t, err)

	require.NotNil(t, file.Name)
	assert.Equal(t, "Full Title", *file.Name) // file name derived from title for non-CBZ
	require.NotNil(t, file.NameSource)
	assert.Equal(t, expectedSource, *file.NameSource, "NameSource should be set to plugin source")

	require.NotNil(t, file.URL)
	assert.Equal(t, "https://example.com/parser-book", *file.URL)
	require.NotNil(t, file.URLSource)
	assert.Equal(t, expectedSource, *file.URLSource, "URLSource should be set to plugin source")

	require.NotNil(t, file.ReleaseDate)
	assert.Equal(t, 2024, file.ReleaseDate.Year())
	assert.Equal(t, time.June, file.ReleaseDate.Month())
	assert.Equal(t, 15, file.ReleaseDate.Day())
	require.NotNil(t, file.ReleaseDateSource)
	assert.Equal(t, expectedSource, *file.ReleaseDateSource, "ReleaseDateSource should be set to plugin source")

	require.NotNil(t, file.Publisher)
	assert.Equal(t, "Parser Publisher", file.Publisher.Name)
	require.NotNil(t, file.PublisherSource)
	assert.Equal(t, expectedSource, *file.PublisherSource, "PublisherSource should be set to plugin source")

	require.Len(t, file.Narrators, 1)
	assert.Equal(t, "Parser Narrator", file.Narrators[0].Person.Name)
	require.NotNil(t, file.NarratorSource)
	assert.Equal(t, expectedSource, *file.NarratorSource, "NarratorSource should be set to plugin source")

	require.Len(t, file.Identifiers, 1)
	assert.Equal(t, "isbn_13", file.Identifiers[0].Type)
	assert.Equal(t, "9781234567890", file.Identifiers[0].Value)
	require.NotNil(t, file.IdentifierSource)
	assert.Equal(t, expectedSource, *file.IdentifierSource, "IdentifierSource should be set to plugin source")

	// Chapters
	chapterList := tc.listChapters(file.ID)
	require.Len(t, chapterList, 2)
	assert.Equal(t, "Chapter 1", chapterList[0].Title)
	assert.Equal(t, "Chapter 2", chapterList[1].Title)
	require.NotNil(t, file.ChapterSource)
	assert.Equal(t, expectedSource, *file.ChapterSource, "ChapterSource should be set to plugin source")

	// PageCount is set for plugin file types (not restricted to CBZ anymore)
	require.NotNil(t, file.PageCount)
	assert.Equal(t, 42, *file.PageCount, "PageCount should be set for plugin file types")

	// Duration and bitrate are set for plugin file types (not restricted to M4B anymore)
	require.NotNil(t, file.AudiobookDurationSeconds)
	assert.InDelta(t, 3600.0, *file.AudiobookDurationSeconds, 0.01, "Duration should be set for plugin file types")
	require.NotNil(t, file.AudiobookBitrateBps)
	assert.Equal(t, 128000, *file.AudiobookBitrateBps, "BitrateBps should be set for plugin file types")

	// CoverSource is nil because plugin didn't return cover data bytes
	assert.Nil(t, file.CoverSource, "CoverSource should be nil when no cover data provided")
}

// TestScanWithPluginFileParser_DropsNegativeStartPageChapters verifies that
// chapters a plugin returns with a negative startPage are dropped on scan,
// together with their children, while valid siblings are stored. A negative
// page renders as "Page 0", is skipped by downloads, and makes the chapter
// editor reject every save on the file.
func TestScanWithPluginFileParser_DropsNegativeStartPageChapters(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	manifest := `{
  "manifestVersion": 1,
  "id": "negative-chapters",
  "name": "Negative Chapters",
  "version": "1.0.0",
  "capabilities": {
    "fileParser": {
      "description": "Returns chapters with negative start pages",
      "types": ["negchap"]
    }
  }
}`

	mainJS := `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        return {
          title: "Negative Chapters",
          chapters: [
            {title: "Cover", startPage: 0},
            {title: "Dangling", startPage: -1},
            {title: "Dangling Parent", startPage: -5, children: [
              {title: "Orphaned Child", startPage: 2}
            ]},
            {title: "Part", startPage: 1, children: [
              {title: "Dangling Child", startPage: -1},
              {title: "Chapter 1", startPage: 3}
            ]}
          ]
        };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "negative-chapters", manifest, mainJS)

	err := tc.worker.pluginManager.LoadAll(context.Background())
	require.NoError(t, err)

	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})

	bookDir := filepath.Join(libraryPath, "Negative Chapters")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

	err = os.WriteFile(filepath.Join(bookDir, "test.negchap"), []byte("negchap content"), 0644)
	require.NoError(t, err)

	err = tc.runScan()
	require.NoError(t, err)

	files := tc.listFiles()
	require.Len(t, files, 1)

	chapterList := tc.listChapters(files[0].ID)
	require.Len(t, chapterList, 2, "only the non-negative top-level chapters should be stored")

	assert.Equal(t, "Cover", chapterList[0].Title)
	require.NotNil(t, chapterList[0].StartPage)
	assert.Equal(t, 0, *chapterList[0].StartPage)
	assert.Empty(t, chapterList[0].Children)

	assert.Equal(t, "Part", chapterList[1].Title)
	require.NotNil(t, chapterList[1].StartPage)
	assert.Equal(t, 1, *chapterList[1].StartPage)
	require.Len(t, chapterList[1].Children, 1, "the negative child should be dropped")
	assert.Equal(t, "Chapter 1", chapterList[1].Children[0].Title)
	require.NotNil(t, chapterList[1].Children[0].StartPage)
	assert.Equal(t, 3, *chapterList[1].Children[0].StartPage)

	file, err := tc.bookService.RetrieveFileWithRelations(tc.ctx, files[0].ID)
	require.NoError(t, err)
	require.NotNil(t, file.ChapterSource)
	assert.Equal(t, "plugin:test/negative-chapters", *file.ChapterSource)
}

// TestScanWithPluginMetadataEnricher_AllSourcesSet verifies that when a metadata
// enricher provides all possible fields, every corresponding source field is set
// to the enricher's plugin identity.
func TestScanWithPluginMetadataEnricher_AllSourcesSet(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	// Minimal parser - only provides a title (so enricher can fill in the rest)
	parserManifest := `{
  "manifestVersion": 1,
  "id": "minimal-parser",
  "name": "Minimal Parser",
  "version": "1.0.0",
  "capabilities": {
    "fileParser": {
      "description": "Returns minimal metadata",
      "types": ["enrichall"]
    }
  }
}`
	parserMainJS := `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        return { title: "Minimal Title" };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "minimal-parser", parserManifest, parserMainJS)

	// Enricher that fills in all remaining fields
	enricherManifest := `{
  "manifestVersion": 1,
  "id": "full-enricher",
  "name": "Full Enricher",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "description": "Enriches with all metadata fields",
      "fileTypes": ["enrichall"],
      "fields": ["subtitle", "authors", "narrators", "series", "seriesNumber", "genres", "tags", "description", "publisher", "url", "releaseDate", "identifiers"]
    }
  }
}`
	enricherMainJS := `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(ctx) {
        return { results: [{
          title: ctx.query,
          subtitle: "Enriched Subtitle",
          authors: [{name: "Enriched Author", role: ""}],
          narrators: ["Enriched Narrator"],
          series: "Enriched Series",
          seriesNumber: 5,
          genres: ["Horror", "Mystery"],
          tags: ["enriched-tag"],
          description: "Enriched description",
          publisher: "Enriched Publisher",
          url: "https://example.com/enriched",
          releaseDate: "2025-01-10T00:00:00Z",
          identifiers: [{type: "asin", value: "B01ENRICHED"}]
        }] };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "full-enricher", enricherManifest, enricherMainJS)

	pluginService := plugins.NewService(tc.db)
	err := pluginService.AppendToOrder(context.Background(), models.PluginHookMetadataEnricher, "test", "full-enricher")
	require.NoError(t, err)

	err = tc.worker.pluginManager.LoadAll(context.Background())
	require.NoError(t, err)

	// Create library with a .enrichall file
	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})

	bookDir := filepath.Join(libraryPath, "Enrich All Test")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

	testPath := filepath.Join(bookDir, "test.enrichall")
	err = os.WriteFile(testPath, []byte("enrichall content"), 0644)
	require.NoError(t, err)

	// Run scan
	err = tc.runScan()
	require.NoError(t, err)

	enricherSource := "plugin:test/full-enricher"

	// Verify book-level sources
	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	book := allBooks[0]

	// Title came from the parser, but enricher doesn't override it
	assert.Equal(t, "Minimal Title", book.Title)

	// Subtitle should come from enricher
	require.NotNil(t, book.Subtitle)
	assert.Equal(t, "Enriched Subtitle", *book.Subtitle)
	require.NotNil(t, book.SubtitleSource)
	assert.Equal(t, enricherSource, *book.SubtitleSource, "SubtitleSource should be enricher plugin source")

	// Description from enricher
	require.NotNil(t, book.Description)
	assert.Equal(t, "Enriched description", *book.Description)
	require.NotNil(t, book.DescriptionSource)
	assert.Equal(t, enricherSource, *book.DescriptionSource, "DescriptionSource should be enricher plugin source")

	// Authors from enricher (parser didn't provide authors)
	require.Len(t, book.Authors, 1)
	assert.Equal(t, "Enriched Author", book.Authors[0].Person.Name)
	assert.Equal(t, enricherSource, book.AuthorSource, "AuthorSource should be enricher plugin source")

	// Genres from enricher
	require.Len(t, book.BookGenres, 2)
	require.NotNil(t, book.GenreSource)
	assert.Equal(t, enricherSource, *book.GenreSource, "GenreSource should be enricher plugin source")

	// Tags from enricher
	require.Len(t, book.BookTags, 1)
	require.NotNil(t, book.TagSource)
	assert.Equal(t, enricherSource, *book.TagSource, "TagSource should be enricher plugin source")

	// File-level sources
	files := tc.listFiles()
	require.Len(t, files, 1)
	file, err := tc.bookService.RetrieveFileWithRelations(tc.ctx, files[0].ID)
	require.NoError(t, err)

	// URL from enricher
	require.NotNil(t, file.URL)
	assert.Equal(t, "https://example.com/enriched", *file.URL)
	require.NotNil(t, file.URLSource)
	assert.Equal(t, enricherSource, *file.URLSource, "URLSource should be enricher plugin source")

	// ReleaseDate from enricher
	require.NotNil(t, file.ReleaseDate)
	assert.Equal(t, 2025, file.ReleaseDate.Year())
	assert.Equal(t, time.January, file.ReleaseDate.Month())
	require.NotNil(t, file.ReleaseDateSource)
	assert.Equal(t, enricherSource, *file.ReleaseDateSource, "ReleaseDateSource should be enricher plugin source")

	// Publisher from enricher
	require.NotNil(t, file.Publisher)
	assert.Equal(t, "Enriched Publisher", file.Publisher.Name)
	require.NotNil(t, file.PublisherSource)
	assert.Equal(t, enricherSource, *file.PublisherSource, "PublisherSource should be enricher plugin source")

	// Narrators from enricher
	require.Len(t, file.Narrators, 1)
	assert.Equal(t, "Enriched Narrator", file.Narrators[0].Person.Name)
	require.NotNil(t, file.NarratorSource)
	assert.Equal(t, enricherSource, *file.NarratorSource, "NarratorSource should be enricher plugin source")

	// Identifiers from enricher
	require.Len(t, file.Identifiers, 1)
	assert.Equal(t, "asin", file.Identifiers[0].Type)
	assert.Equal(t, "B01ENRICHED", file.Identifiers[0].Value)
	require.NotNil(t, file.IdentifierSource)
	assert.Equal(t, enricherSource, *file.IdentifierSource, "IdentifierSource should be enricher plugin source")
}

// TestScanWithPluginFileParser_BuiltInExtensions verifies that a plugin file
// parser is not used for an extension Shisho parses itself.
func TestScanWithPluginFileParser_BuiltInExtensions(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	// Plugin that tries to claim epub extension
	manifest := `{
  "manifestVersion": 1,
  "id": "epub-override",
  "name": "EPUB Override",
  "version": "1.0.0",
  "capabilities": {
    "fileParser": {
      "description": "Tries to override epub",
      "types": ["epub"]
    }
  }
}`
	mainJS := `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        return { title: "Plugin EPUB Override - Should Not Happen" };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "epub-override", manifest, mainJS)

	err := tc.worker.pluginManager.LoadAll(context.Background())
	require.NoError(t, err)

	// epub should NOT be in registered extensions (it's reserved)
	exts := tc.worker.pluginManager.RegisteredFileExtensions()
	assert.NotContains(t, exts, "epub")

	// GetParserForType should return nil for reserved types
	rt := tc.worker.pluginManager.GetParserForType("epub")
	assert.Nil(t, rt, "plugin should not be able to claim reserved extension 'epub'")
}

// Every extension of the built-in MOBI and AZW3 types is reserved, so a
// plugin parser installed for them before they were built in is superseded.
func TestScanWithPluginFileParser_MOBIExtensionsReserved(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	manifest := `{
  "manifestVersion": 1,
  "id": "mobi-parser",
  "name": "MOBI Parser",
  "version": "1.0.0",
  "capabilities": {
    "fileParser": {
      "description": "Parses Kindle files",
      "types": ["mobi", "azw", "prc", "azw3"]
    }
  }
}`
	mainJS := `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        return { title: "Plugin Title - Should Not Happen" };
      }
    }
  };
})();`
	installTestPlugin(t, tc, pluginDir, "mobi-parser", manifest, mainJS)
	require.NoError(t, tc.worker.pluginManager.LoadAll(context.Background()))

	exts := tc.worker.pluginManager.RegisteredFileExtensions()
	for _, ext := range []string{"mobi", "azw", "prc", "azw3"} {
		assert.NotContains(t, exts, ext)
		assert.Nil(t, tc.worker.pluginManager.GetParserForType(ext), ext)
	}

	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Kindle Book")
	testgen.GenerateMOBI(t, dir, "book.azw", testgen.MOBIOptions{Title: "Built-in Title"})
	require.NoError(t, tc.runScan())

	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	assert.Equal(t, "Built-in Title", allBooks[0].Title)
}

// TestScanWithPluginMetadataEnricher_IdentifiersMergedWithParser verifies that
// enricher identifiers are appended to (not replaced by) parser identifiers.
// This ensures that when a file parser returns e.g. an ISBN and an enricher
// returns a custom identifier type, both are preserved.
func TestScanWithPluginMetadataEnricher_IdentifiersMergedWithParser(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	// Parser that returns identifiers (simulating CBZ with GTIN)
	parserManifest := `{
  "manifestVersion": 1,
  "id": "id-parser",
  "name": "ID Parser",
  "version": "1.0.0",
  "capabilities": {
    "fileParser": {
      "description": "Parses idtest files",
      "types": ["idtest"]
    }
  }
}`
	parserMainJS := `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        return {
          title: "Test Book",
          identifiers: [
            { type: "isbn_13", value: "9781234567890" }
          ]
        };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "id-parser", parserManifest, parserMainJS)

	// Enricher that returns a different identifier type
	enricherManifest := `{
  "manifestVersion": 1,
  "id": "id-enricher",
  "name": "ID Enricher",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "description": "Enriches with custom identifiers",
      "fileTypes": ["idtest"],
      "fields": ["identifiers"]
    }
  }
}`
	enricherMainJS := `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(ctx) {
        return { results: [{
          title: ctx.query,
          identifiers: [
            { type: "mangaupdates_series", value: "12345" }
          ]
        }] };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "id-enricher", enricherManifest, enricherMainJS)

	// Set up ordering
	pluginService := plugins.NewService(tc.db)
	err := pluginService.AppendToOrder(context.Background(), models.PluginHookMetadataEnricher, "test", "id-enricher")
	require.NoError(t, err)

	err = tc.worker.pluginManager.LoadAll(context.Background())
	require.NoError(t, err)

	// Create library with test file
	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})

	bookDir := filepath.Join(libraryPath, "Test Book")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

	testPath := filepath.Join(bookDir, "test.idtest")
	err = os.WriteFile(testPath, []byte("content"), 0644)
	require.NoError(t, err)

	// Run scan
	err = tc.runScan()
	require.NoError(t, err)

	// Both identifier types should be present
	files := tc.listFiles()
	require.Len(t, files, 1)
	file, err := tc.bookService.RetrieveFileWithRelations(tc.ctx, files[0].ID)
	require.NoError(t, err)

	require.Len(t, file.Identifiers, 2, "both parser and enricher identifiers should be present")

	// Check both identifiers exist (order may vary)
	types := map[string]string{}
	for _, id := range file.Identifiers {
		types[id.Type] = id.Value
	}
	assert.Equal(t, "9781234567890", types["isbn_13"], "parser ISBN should be present")
	assert.Equal(t, "12345", types["mangaupdates_series"], "enricher mangaupdates_series should be present")
}

// TestFilterMetadataFields_UndeclaredFieldsZeroed verifies that fields returned by
// a plugin but not declared in its manifest are zeroed out with a warning logged.
func TestFilterMetadataFields_UndeclaredFieldsZeroed(t *testing.T) {
	t.Parallel()

	// Create metadata with multiple fields set
	md := &mediafile.ParsedMetadata{
		Title:       "Test Title",
		Description: "Test Description",
		Publisher:   "Test Publisher",
		Authors:     []mediafile.ParsedAuthor{{Name: "Test Author"}},
	}

	// Declare only title and authors - description and publisher are undeclared
	declaredFields := []string{"title", "authors"}
	enabledFields := map[string]bool{
		"title":   true,
		"authors": true,
	}

	log := logger.New()
	filtered := filterMetadataFields(md, declaredFields, enabledFields, "test", "test-plugin", func(msg string, data logger.Data) { log.Warn(msg, data) })

	// Declared and enabled fields should remain
	assert.Equal(t, "Test Title", filtered.Title)
	assert.Len(t, filtered.Authors, 1)
	assert.Equal(t, "Test Author", filtered.Authors[0].Name)

	// Undeclared fields should be zeroed
	assert.Empty(t, filtered.Description, "undeclared field 'description' should be zeroed")
	assert.Empty(t, filtered.Publisher, "undeclared field 'publisher' should be zeroed")
}

// TestFilterMetadataFields_DisabledFieldsZeroed verifies that fields declared in
// manifest but disabled by user are silently zeroed out.
func TestFilterMetadataFields_DisabledFieldsZeroed(t *testing.T) {
	t.Parallel()

	md := &mediafile.ParsedMetadata{
		Title:       "Test Title",
		Description: "Test Description",
		Genres:      []string{"Fantasy", "Adventure"},
	}

	// All fields declared, but description is disabled
	declaredFields := []string{"title", "description", "genres"}
	enabledFields := map[string]bool{
		"title":       true,
		"description": false, // User disabled this field
		"genres":      true,
	}

	log := logger.New()
	filtered := filterMetadataFields(md, declaredFields, enabledFields, "test", "test-plugin", func(msg string, data logger.Data) { log.Warn(msg, data) })

	// Enabled fields should remain
	assert.Equal(t, "Test Title", filtered.Title)
	assert.Len(t, filtered.Genres, 2)

	// Disabled field should be zeroed (silently)
	assert.Empty(t, filtered.Description, "disabled field 'description' should be zeroed")
}

// TestFilterMetadataFields_SeriesGrouping verifies that the "series" field declaration
// controls the series name and complete number group.
func TestFilterMetadataFields_SeriesGrouping(t *testing.T) {
	t.Parallel()

	seriesNum := float64(5)
	seriesNumEnd := float64(8)
	unit := models.SeriesNumberUnitVolume
	md := &mediafile.ParsedMetadata{
		Title:            "Test Title",
		Series:           "Epic Series",
		SeriesNumber:     &seriesNum,
		SeriesNumberEnd:  &seriesNumEnd,
		SeriesNumberUnit: &unit,
	}

	// Declare title and series (which controls both series and seriesNumber)
	declaredFields := []string{"title", "series"}
	enabledFields := map[string]bool{
		"title":  true,
		"series": false, // Disabled - should zero both series and seriesNumber
	}

	log := logger.New()
	filtered := filterMetadataFields(md, declaredFields, enabledFields, "test", "test-plugin", func(msg string, data logger.Data) { log.Warn(msg, data) })

	assert.Equal(t, "Test Title", filtered.Title)
	assert.Empty(t, filtered.Series, "series name should be zeroed when 'series' is disabled")
	assert.Nil(t, filtered.SeriesNumber, "seriesNumber should be zeroed when 'series' is disabled")
	assert.Nil(t, filtered.SeriesNumberEnd, "seriesNumberEnd should be zeroed when 'series' is disabled")
	assert.Nil(t, filtered.SeriesNumberUnit, "seriesNumberUnit should be zeroed when 'series' is disabled")
}

func TestFilterMetadataFields_UndeclaredSeriesRangeUsesWarningPath(t *testing.T) {
	t.Parallel()

	seriesNum := float64(1)
	seriesNumEnd := float64(3)
	unit := models.SeriesNumberUnitVolume
	md := &mediafile.ParsedMetadata{
		Series:           "Epic Series",
		SeriesNumber:     &seriesNum,
		SeriesNumberEnd:  &seriesNumEnd,
		SeriesNumberUnit: &unit,
	}
	warnedFields := make([]string, 0, 4)

	filtered := filterMetadataFields(md, nil, nil, "test", "test-plugin", func(_ string, data logger.Data) {
		field, ok := data["field"].(string)
		if ok {
			warnedFields = append(warnedFields, field)
		}
	})

	assert.ElementsMatch(t, []string{"series", "seriesNumber", "seriesNumberEnd", "seriesNumberUnit"}, warnedFields)
	assert.Empty(t, filtered.Series)
	assert.Nil(t, filtered.SeriesNumber)
	assert.Nil(t, filtered.SeriesNumberEnd)
	assert.Nil(t, filtered.SeriesNumberUnit)
}

// TestFilterMetadataFields_SeriesNumberAliasForSeries verifies that "seriesNumber"
// declaration also controls both series fields (it's an alias for "series").
func TestFilterMetadataFields_SeriesNumberAliasForSeries(t *testing.T) {
	t.Parallel()

	seriesNum := float64(3)
	seriesNumEnd := float64(5)
	unit := models.SeriesNumberUnitChapter
	md := &mediafile.ParsedMetadata{
		Title:            "Test Title",
		Series:           "Epic Series",
		SeriesNumber:     &seriesNum,
		SeriesNumberEnd:  &seriesNumEnd,
		SeriesNumberUnit: &unit,
	}

	// Declare only seriesNumber (alias for series) - should control both
	declaredFields := []string{"title", "seriesNumber"}
	enabledFields := map[string]bool{
		"title":        true,
		"seriesNumber": true, // This should enable both series and seriesNumber
	}

	log := logger.New()
	filtered := filterMetadataFields(md, declaredFields, enabledFields, "test", "test-plugin", func(msg string, data logger.Data) { log.Warn(msg, data) })

	assert.Equal(t, "Test Title", filtered.Title)
	assert.Equal(t, "Epic Series", filtered.Series)
	require.NotNil(t, filtered.SeriesNumber)
	require.NotNil(t, filtered.SeriesNumberEnd)
	require.NotNil(t, filtered.SeriesNumberUnit)
	assert.InDelta(t, float64(3), *filtered.SeriesNumber, 0.01)
	assert.InDelta(t, float64(5), *filtered.SeriesNumberEnd, 0.01)
	assert.Equal(t, models.SeriesNumberUnitChapter, *filtered.SeriesNumberUnit)
}

// TestFilterMetadataFields_SeriesMembersDisagree verifies that when an
// enricher declares both series members and a saved setting turns one off,
// the whole series group is withheld.
func TestFilterMetadataFields_SeriesMembersDisagree(t *testing.T) {
	t.Parallel()

	seriesNum := float64(2)
	md := &mediafile.ParsedMetadata{
		Title:        "Test Title",
		Series:       "Epic Series",
		SeriesNumber: &seriesNum,
	}

	declaredFields := []string{"title", "series", "seriesNumber"}
	enabledFields := map[string]bool{
		"title":        true,
		"series":       true,
		"seriesNumber": false,
	}

	log := logger.New()
	filtered := filterMetadataFields(md, declaredFields, enabledFields, "test", "test-plugin", func(msg string, data logger.Data) { log.Warn(msg, data) })

	assert.Equal(t, "Test Title", filtered.Title)
	assert.Empty(t, filtered.Series)
	assert.Nil(t, filtered.SeriesNumber)
}

// TestFilterMetadataFields_CoverGrouping verifies that the "cover" field declaration
// controls coverData, coverMimeType, coverPage, and coverUrl.
func TestFilterMetadataFields_CoverGrouping(t *testing.T) {
	t.Parallel()

	coverPage := 0
	md := &mediafile.ParsedMetadata{
		Title:         "Test Title",
		CoverData:     []byte("fake cover data"),
		CoverMimeType: "image/jpeg",
		CoverPage:     &coverPage,
		CoverURL:      "https://example.com/cover.jpg",
	}

	// Cover field is declared but disabled
	declaredFields := []string{"title", "cover"}
	enabledFields := map[string]bool{
		"title": true,
		"cover": false, // Disabled - should zero all cover-related fields
	}

	log := logger.New()
	filtered := filterMetadataFields(md, declaredFields, enabledFields, "test", "test-plugin", func(msg string, data logger.Data) { log.Warn(msg, data) })

	assert.Equal(t, "Test Title", filtered.Title)
	assert.Empty(t, filtered.CoverData, "coverData should be zeroed when 'cover' is disabled")
	assert.Empty(t, filtered.CoverMimeType, "coverMimeType should be zeroed when 'cover' is disabled")
	assert.Nil(t, filtered.CoverPage, "coverPage should be zeroed when 'cover' is disabled")
	assert.Empty(t, filtered.CoverURL, "coverURL should be zeroed when 'cover' is disabled")
}

// TestFilterMetadataFields_AllFieldsEnabled verifies that when all fields are
// declared and enabled, nothing is filtered.
func TestFilterMetadataFields_AllFieldsEnabled(t *testing.T) {
	t.Parallel()

	releaseDate := time.Now()
	seriesNum := float64(1)
	coverPage := 0
	language := "en-US"
	abridged := true
	md := &mediafile.ParsedMetadata{
		Title:         "Test Title",
		Subtitle:      "Test Subtitle",
		Authors:       []mediafile.ParsedAuthor{{Name: "Author"}},
		Narrators:     []string{"Narrator"},
		Series:        "Series",
		SeriesNumber:  &seriesNum,
		Genres:        []string{"Genre"},
		Tags:          []string{"Tag"},
		Description:   "Description",
		Publisher:     "Publisher",
		URL:           "http://example.com",
		ReleaseDate:   &releaseDate,
		Language:      &language,
		Abridged:      &abridged,
		CoverData:     []byte("cover"),
		CoverMimeType: "image/png",
		CoverPage:     &coverPage,
		Identifiers:   []mediafile.ParsedIdentifier{{Type: "isbn_13", Value: "123"}},
	}

	declaredFields := []string{
		"title", "subtitle", "authors", "narrators",
		"series", "genres", "tags", "description",
		"publisher", "url", "releaseDate",
		"cover", "identifiers", "language", "abridged",
	}
	enabledFields := make(map[string]bool)
	for _, f := range declaredFields {
		enabledFields[f] = true
	}

	log := logger.New()
	filtered := filterMetadataFields(md, declaredFields, enabledFields, "test", "test-plugin", func(msg string, data logger.Data) { log.Warn(msg, data) })

	// All fields should remain intact
	assert.Equal(t, "Test Title", filtered.Title)
	assert.Equal(t, "Test Subtitle", filtered.Subtitle)
	assert.Len(t, filtered.Authors, 1)
	assert.Len(t, filtered.Narrators, 1)
	assert.Equal(t, "Series", filtered.Series)
	assert.NotNil(t, filtered.SeriesNumber)
	assert.Len(t, filtered.Genres, 1)
	assert.Len(t, filtered.Tags, 1)
	assert.Equal(t, "Description", filtered.Description)
	assert.Equal(t, "Publisher", filtered.Publisher)
	assert.Equal(t, "http://example.com", filtered.URL)
	assert.NotNil(t, filtered.ReleaseDate)
	require.NotNil(t, filtered.Language)
	assert.Equal(t, "en-US", *filtered.Language)
	require.NotNil(t, filtered.Abridged)
	assert.True(t, *filtered.Abridged)
	assert.NotEmpty(t, filtered.CoverData)
	assert.Equal(t, "image/png", filtered.CoverMimeType)
	assert.NotNil(t, filtered.CoverPage)
	assert.Len(t, filtered.Identifiers, 1)
}

// TestFilterMetadataFields_LanguageAbridgedFiltering verifies that language and
// abridged are zeroed out when undeclared or disabled by the user.
func TestFilterMetadataFields_LanguageAbridgedFiltering(t *testing.T) {
	t.Parallel()

	language := "en-US"
	abridged := true
	md := &mediafile.ParsedMetadata{
		Title:    "Test",
		Language: &language,
		Abridged: &abridged,
	}

	log := logger.New()
	logFn := func(msg string, data logger.Data) { log.Warn(msg, data) }

	// Case 1: Undeclared — both should be zeroed
	filtered := filterMetadataFields(md, []string{"title"}, map[string]bool{"title": true}, "test", "test", logFn)
	assert.Equal(t, "Test", filtered.Title)
	assert.Nil(t, filtered.Language)
	assert.Nil(t, filtered.Abridged)

	// Case 2: Declared but disabled — both should be zeroed
	filtered = filterMetadataFields(md, []string{"title", "language", "abridged"}, map[string]bool{
		"title":    true,
		"language": false,
		"abridged": false,
	}, "test", "test", logFn)
	assert.Equal(t, "Test", filtered.Title)
	assert.Nil(t, filtered.Language)
	assert.Nil(t, filtered.Abridged)

	// Case 3: Declared and enabled — both should be preserved
	filtered = filterMetadataFields(md, []string{"title", "language", "abridged"}, map[string]bool{
		"title":    true,
		"language": true,
		"abridged": true,
	}, "test", "test", logFn)
	assert.Equal(t, "Test", filtered.Title)
	require.NotNil(t, filtered.Language)
	assert.Equal(t, "en-US", *filtered.Language)
	require.NotNil(t, filtered.Abridged)
	assert.True(t, *filtered.Abridged)
}

// TestFilterMetadataFields_NilMetadata verifies nil input returns nil.
func TestFilterMetadataFields_NilMetadata(t *testing.T) {
	t.Parallel()

	log := logger.New()
	result := filterMetadataFields(nil, []string{"title"}, map[string]bool{"title": true}, "test", "test", func(msg string, data logger.Data) { log.Warn(msg, data) })
	assert.Nil(t, result)
}

// TestFilterMetadataFields_EmptyDeclaredFields verifies that when no fields are
// declared, all metadata fields are zeroed.
func TestFilterMetadataFields_EmptyDeclaredFields(t *testing.T) {
	t.Parallel()

	md := &mediafile.ParsedMetadata{
		Title:       "Test Title",
		Description: "Test Description",
	}

	log := logger.New()
	filtered := filterMetadataFields(md, []string{}, map[string]bool{}, "test", "test-plugin", func(msg string, data logger.Data) { log.Warn(msg, data) })

	// All fields should be zeroed when nothing is declared
	assert.Empty(t, filtered.Title)
	assert.Empty(t, filtered.Description)
}

// TestScanWithPluginMetadataEnricher_FieldFiltering verifies that enricher field
// filtering is applied during scan based on user configuration.
func TestScanWithPluginMetadataEnricher_FieldFiltering(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	// Parser for .filtertest files - provides only title
	parserManifest := `{
  "manifestVersion": 1,
  "id": "filtertest-parser",
  "name": "FilterTest Parser",
  "version": "1.0.0",
  "capabilities": {
    "fileParser": {
      "description": "Parses filtertest files",
      "types": ["filtertest"]
    }
  }
}`
	parserMainJS := `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        return { title: "Filter Test Book" };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "filtertest-parser", parserManifest, parserMainJS)

	// Enricher that provides description and genres, both declared in manifest
	enricherManifest := `{
  "manifestVersion": 1,
  "id": "filter-enricher",
  "name": "Filter Enricher",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "description": "Enriches with description and genres",
      "fileTypes": ["filtertest"],
      "fields": ["description", "genres"]
    }
  }
}`
	enricherMainJS := `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(ctx) {
        return { results: [{
          title: ctx.query,
          description: "This is an enriched description",
          genres: ["Fantasy", "Adventure"]
        }] };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "filter-enricher", enricherManifest, enricherMainJS)

	// Disable the "genres" field for this enricher
	pluginService := plugins.NewService(tc.db)
	err := pluginService.SetFieldSetting(context.Background(), "test", "filter-enricher", "genres", false)
	require.NoError(t, err)

	err = pluginService.AppendToOrder(context.Background(), models.PluginHookMetadataEnricher, "test", "filter-enricher")
	require.NoError(t, err)

	err = tc.worker.pluginManager.LoadAll(context.Background())
	require.NoError(t, err)

	// Create library with test file
	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})

	bookDir := filepath.Join(libraryPath, "Filter Book")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

	testPath := filepath.Join(bookDir, "test.filtertest")
	err = os.WriteFile(testPath, []byte("filtertest content"), 0644)
	require.NoError(t, err)

	// Run scan
	err = tc.runScan()
	require.NoError(t, err)

	// Verify results
	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)

	book := allBooks[0]
	assert.Equal(t, "Filter Test Book", book.Title)

	// Description should be present (declared and enabled by default)
	require.NotNil(t, book.Description)
	assert.Equal(t, "This is an enriched description", *book.Description)

	// Genres should NOT be present (declared but disabled by user)
	assert.Empty(t, book.BookGenres, "genres should be filtered out because field is disabled")
}

// TestScanWithPluginMetadataEnricher_UndeclaredFieldFiltered verifies that fields
// returned by an enricher but not declared in its manifest are filtered with a warning.
func TestScanWithPluginMetadataEnricher_UndeclaredFieldFiltered(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	// Parser for .undecltest files
	parserManifest := `{
  "manifestVersion": 1,
  "id": "undecltest-parser",
  "name": "UndeclTest Parser",
  "version": "1.0.0",
  "capabilities": {
    "fileParser": {
      "description": "Parses undecltest files",
      "types": ["undecltest"]
    }
  }
}`
	parserMainJS := `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        return { title: "Undeclared Field Test" };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "undecltest-parser", parserManifest, parserMainJS)

	// Enricher that declares only "description" but also returns "genres" (undeclared)
	enricherManifest := `{
  "manifestVersion": 1,
  "id": "undecl-enricher",
  "name": "Undeclared Enricher",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "description": "Returns more fields than declared",
      "fileTypes": ["undecltest"],
      "fields": ["description"]
    }
  }
}`
	// Note: This enricher returns genres which is NOT in the declared fields
	enricherMainJS := `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(ctx) {
        return { results: [{
          title: ctx.query,
          description: "Valid description",
          genres: ["Sneaky Genre"]
        }] };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "undecl-enricher", enricherManifest, enricherMainJS)

	pluginService := plugins.NewService(tc.db)
	err := pluginService.AppendToOrder(context.Background(), models.PluginHookMetadataEnricher, "test", "undecl-enricher")
	require.NoError(t, err)

	err = tc.worker.pluginManager.LoadAll(context.Background())
	require.NoError(t, err)

	// Create library with test file
	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})

	bookDir := filepath.Join(libraryPath, "Undecl Book")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

	testPath := filepath.Join(bookDir, "test.undecltest")
	err = os.WriteFile(testPath, []byte("undecltest content"), 0644)
	require.NoError(t, err)

	// Run scan
	err = tc.runScan()
	require.NoError(t, err)

	// Verify results
	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)

	book := allBooks[0]
	assert.Equal(t, "Undeclared Field Test", book.Title)

	// Description should be present (declared)
	require.NotNil(t, book.Description)
	assert.Equal(t, "Valid description", *book.Description)

	// Genres should NOT be present (not declared in manifest)
	assert.Empty(t, book.BookGenres, "undeclared field 'genres' should be filtered out")
}

// TestScanWithPluginMetadataEnricher_PerLibraryFieldOverride verifies that per-library
// field settings override global settings.
func TestScanWithPluginMetadataEnricher_PerLibraryFieldOverride(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	// Parser for .liboverride files
	parserManifest := `{
  "manifestVersion": 1,
  "id": "liboverride-parser",
  "name": "LibOverride Parser",
  "version": "1.0.0",
  "capabilities": {
    "fileParser": {
      "description": "Parses liboverride files",
      "types": ["liboverride"]
    }
  }
}`
	parserMainJS := `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        return { title: "Library Override Test" };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "liboverride-parser", parserManifest, parserMainJS)

	// Enricher that provides description
	enricherManifest := `{
  "manifestVersion": 1,
  "id": "liboverride-enricher",
  "name": "LibOverride Enricher",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "description": "Enriches with description",
      "fileTypes": ["liboverride"],
      "fields": ["description"]
    }
  }
}`
	enricherMainJS := `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(ctx) {
        return { results: [{
          title: ctx.query,
          description: "Enriched description"
        }] };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "liboverride-enricher", enricherManifest, enricherMainJS)

	pluginService := plugins.NewService(tc.db)

	// Globally enable description (default)
	// No row needed - enabled is default

	// Set up ordering
	err := pluginService.AppendToOrder(context.Background(), models.PluginHookMetadataEnricher, "test", "liboverride-enricher")
	require.NoError(t, err)

	err = tc.worker.pluginManager.LoadAll(context.Background())
	require.NoError(t, err)

	// Create library
	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})

	// Get library ID
	libs, err := tc.libraryService.ListLibraries(tc.ctx, libraries.ListLibrariesOptions{})
	require.NoError(t, err)
	require.Len(t, libs, 1)
	libraryID := libs[0].ID

	// Set per-library override to DISABLE description for this library
	err = pluginService.SetLibraryFieldSetting(tc.ctx, libraryID, "test", "liboverride-enricher", "description", false)
	require.NoError(t, err)

	// Create test file
	bookDir := filepath.Join(libraryPath, "Override Book")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

	testPath := filepath.Join(bookDir, "test.liboverride")
	err = os.WriteFile(testPath, []byte("liboverride content"), 0644)
	require.NoError(t, err)

	// Run scan
	err = tc.runScan()
	require.NoError(t, err)

	// Verify results
	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)

	book := allBooks[0]
	assert.Equal(t, "Library Override Test", book.Title)

	// Description should NOT be present due to per-library override
	assert.Nil(t, book.Description, "description should be filtered due to per-library override")
}

// TestScanWithEnricher_CoverPageForCBZ verifies that when a metadata enricher
// returns coverPage for a CBZ file during an automated scan, Shisho writes the
// selected page back to file.CoverPage, re-extracts that page as the on-disk
// cover image, and records the enricher as the cover source.
func TestScanWithEnricher_CoverPageForCBZ(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	enricherManifest := `{
  "manifestVersion": 1,
  "id": "cover-page-enricher",
  "name": "Cover Page Enricher",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "description": "Picks page 2 as the cover",
      "fileTypes": ["cbz"],
      "fields": ["cover"]
    }
  }
}`
	enricherMainJS := `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(ctx) {
        return { results: [{ title: ctx.query, coverPage: 2 }] };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "cover-page-enricher", enricherManifest, enricherMainJS)

	pluginService := plugins.NewService(tc.db)
	err := pluginService.AppendToOrder(context.Background(), models.PluginHookMetadataEnricher, "test", "cover-page-enricher")
	require.NoError(t, err)

	err = tc.worker.pluginManager.LoadAll(context.Background())
	require.NoError(t, err)

	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})

	bookDir := filepath.Join(libraryPath, "Page Picker Comic")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

	cbzPath := filepath.Join(bookDir, "comic.cbz")
	writeCBZWithColoredPages(t, cbzPath, []color.RGBA{
		{R: 255, G: 0, B: 0, A: 255},   // page 0: red (file parser default)
		{R: 0, G: 255, B: 0, A: 255},   // page 1: green
		{R: 30, G: 40, B: 250, A: 255}, // page 2: blue (enricher's choice)
	})

	require.NoError(t, tc.runScan())

	files := tc.listFiles()
	require.Len(t, files, 1)
	file := files[0]

	// The enricher's coverPage must land in the DB.
	require.NotNil(t, file.CoverPage, "file.CoverPage should be set from enricher")
	assert.Equal(t, 2, *file.CoverPage)

	// The cover source must reflect the enricher.
	require.NotNil(t, file.CoverSource)
	assert.Equal(t, "plugin:test/cover-page-enricher", *file.CoverSource)

	// The on-disk cover image must be page 2 (blue), not page 0 (red).
	require.NotNil(t, file.CoverImageFilename)
	coverPath := filepath.Join(bookDir, *file.CoverImageFilename)
	coverBytes, err := os.ReadFile(coverPath)
	require.NoError(t, err)
	img, _, err := image.Decode(bytes.NewReader(coverBytes))
	require.NoError(t, err)
	bounds := img.Bounds()
	r, g, b, _ := img.At((bounds.Min.X+bounds.Max.X)/2, (bounds.Min.Y+bounds.Max.Y)/2).RGBA()
	assert.Less(t, int(r>>8), 80, "red channel should be low (page 2 is blue)")
	assert.Less(t, int(g>>8), 80, "green channel should be low (page 2 is blue)")
	assert.Greater(t, int(b>>8), 150, "blue channel should be high (page 2 is blue)")
}

// TestScanWithEnricher_CoverPageOutOfBounds verifies that an enricher
// returning an out-of-range coverPage is skipped with a warning during
// auto-scan: file.CoverPage stays on the file parser's default (page 0),
// and the on-disk cover is page 0 (red), not page 99.
func TestScanWithEnricher_CoverPageOutOfBounds(t *testing.T) {
	t.Parallel()
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	enricherManifest := `{
  "manifestVersion": 1,
  "id": "oob-enricher",
  "name": "Out-Of-Bounds Cover Page Enricher",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "description": "Returns an out-of-range page",
      "fileTypes": ["cbz"],
      "fields": ["cover"]
    }
  }
}`
	enricherMainJS := `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(ctx) {
        return { results: [{ title: ctx.query, coverPage: 99 }] };
      }
    }
  };
})();`

	installTestPlugin(t, tc, pluginDir, "oob-enricher", enricherManifest, enricherMainJS)

	pluginService := plugins.NewService(tc.db)
	err := pluginService.AppendToOrder(context.Background(), models.PluginHookMetadataEnricher, "test", "oob-enricher")
	require.NoError(t, err)

	err = tc.worker.pluginManager.LoadAll(context.Background())
	require.NoError(t, err)

	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})

	bookDir := filepath.Join(libraryPath, "Out Of Bounds Comic")
	err = os.MkdirAll(bookDir, 0755)
	require.NoError(t, err)

	cbzPath := filepath.Join(bookDir, "comic.cbz")
	writeCBZWithColoredPages(t, cbzPath, []color.RGBA{
		{R: 255, G: 0, B: 0, A: 255},   // page 0: red
		{R: 0, G: 255, B: 0, A: 255},   // page 1: green
		{R: 30, G: 40, B: 250, A: 255}, // page 2: blue
	})

	require.NoError(t, tc.runScan())

	files := tc.listFiles()
	require.Len(t, files, 1)
	file := files[0]

	// Enricher's out-of-range page is rejected; file parser's default (page 0) stands.
	require.NotNil(t, file.CoverPage)
	assert.Equal(t, 0, *file.CoverPage, "out-of-range coverPage should be skipped")

	// Cover source must NOT be the enricher.
	require.NotNil(t, file.CoverSource)
	assert.NotEqual(t, "plugin:test/oob-enricher", *file.CoverSource)

	// On-disk cover must be page 0 (red), not page 99.
	require.NotNil(t, file.CoverImageFilename)
	coverPath := filepath.Join(bookDir, *file.CoverImageFilename)
	coverBytes, err := os.ReadFile(coverPath)
	require.NoError(t, err)
	img, _, err := image.Decode(bytes.NewReader(coverBytes))
	require.NoError(t, err)
	bounds := img.Bounds()
	r, g, b, _ := img.At((bounds.Min.X+bounds.Max.X)/2, (bounds.Min.Y+bounds.Max.Y)/2).RGBA()
	assert.Greater(t, int(r>>8), 200, "red channel should be high (page 0 is red)")
	assert.Less(t, int(g>>8), 80, "green channel should be low (page 0 is red)")
	assert.Less(t, int(b>>8), 80, "blue channel should be low (page 0 is red)")
}

// TestScanFileByID_PluginFileParserRunsOncePerResync verifies that resyncing
// a file without a cover runs its parser once. Looking for a cover to recover
// must reuse the parse the resync does anyway, not parse the file again.
func TestScanFileByID_PluginFileParserRunsOncePerResync(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	pluginDir := t.TempDir()
	dataDir := t.TempDir()
	pluginService := plugins.NewService(tc.db)
	tc.worker.pluginService = pluginService
	tc.worker.pluginManager = plugins.NewManager(pluginService, pluginDir, dataDir)

	manifest := `{
  "manifestVersion": 1,
  "id": "counting-parser",
  "name": "Counting Parser",
  "version": "1.0.0",
  "capabilities": {
    "fileParser": {"types": ["docx"]}
  }
}`
	mainJS := `var plugin = (function() {
  return {
    fileParser: {
      parse: function(ctx) {
        var logPath = shisho.dataDir + "/calls.log";
        var previous = shisho.fs.exists(logPath) ? shisho.fs.readTextFile(logPath) : "";
        shisho.fs.writeTextFile(logPath, previous + ctx.filePath + "\n");
        return { title: "Counted" };
      }
    }
  };
})();`
	installTestPlugin(t, tc, pluginDir, "counting-parser", manifest, mainJS)
	require.NoError(t, tc.worker.pluginManager.LoadAll(context.Background()))

	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})
	bookDir := filepath.Join(libraryPath, "Test Book")
	require.NoError(t, os.MkdirAll(bookDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(bookDir, "test.docx"), []byte("fake docx content"), 0644))

	require.NoError(t, tc.runScan())
	files := tc.listFiles()
	require.Len(t, files, 1)

	callsPath := filepath.Join(dataDir, "test", "counting-parser", "calls.log")
	countCalls := func() int {
		data, err := os.ReadFile(callsPath)
		require.NoError(t, err)
		return bytes.Count(data, []byte("\n"))
	}
	before := countCalls()

	_, err := tc.worker.scanInternal(tc.ctx, ScanOptions{FileID: files[0].ID}, nil)
	require.NoError(t, err)

	assert.Equal(t, 1, countCalls()-before, "a resync should parse the file once")
}
