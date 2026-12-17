package plugins

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setupHooksTestManager creates a Manager with a single plugin loaded from testdata.
func setupHooksTestManager(t *testing.T, testdata, pluginID string) (*Manager, *Runtime) {
	t.Helper()

	db := testdb.New(t)
	service := NewService(db)
	pluginDir := t.TempDir()

	// Copy testdata files to plugin directory
	destDir := filepath.Join(pluginDir, "test", pluginID)
	err := os.MkdirAll(destDir, 0755)
	require.NoError(t, err)

	srcDir := filepath.Join("testdata", testdata)
	copyTestdataFile(t, srcDir, destDir, "manifest.json")
	copyTestdataFile(t, srcDir, destDir, "main.js")

	// Create the manager and install/load the plugin
	manager := NewManager(service, pluginDir, "")
	ctx := context.Background()

	plugin := &models.Plugin{
		Scope:       "test",
		ID:          pluginID,
		Name:        pluginID + " Plugin",
		Version:     "1.0.0",
		Status:      models.PluginStatusActive,
		InstalledAt: time.Now(),
	}
	err = service.InstallPlugin(ctx, plugin)
	require.NoError(t, err)

	err = manager.LoadPlugin(ctx, "test", pluginID)
	require.NoError(t, err)

	rt := manager.GetRuntime("test", pluginID)
	require.NotNil(t, rt)

	return manager, rt
}

func TestRunInputConverter_Success(t *testing.T) {
	t.Parallel()
	mgr, rt := setupHooksTestManager(t, "hooks-converter", "hooks-converter")
	ctx := context.Background()

	// Create a source file
	sourceDir := t.TempDir()
	sourcePath := filepath.Join(sourceDir, "input.pdf")
	err := os.WriteFile(sourcePath, []byte("pdf content"), 0644)
	require.NoError(t, err)

	// Create a target directory
	targetDir := t.TempDir()

	result, err := mgr.RunInputConverter(ctx, rt, sourcePath, targetDir)
	require.NoError(t, err)
	require.NotNil(t, result)
	assert.True(t, result.Success)
	assert.Equal(t, targetDir+"/output.epub", result.TargetPath)

	// Verify the converted file was created
	content, err := os.ReadFile(result.TargetPath)
	require.NoError(t, err)
	assert.Equal(t, "converted:pdf content", string(content))
}

func TestRunInputConverter_Failure(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	service := NewService(db)
	pluginDir := t.TempDir()

	// Create a converter plugin that returns success: false
	destDir := filepath.Join(pluginDir, "test", "fail-converter")
	err := os.MkdirAll(destDir, 0755)
	require.NoError(t, err)

	manifest := `{
  "manifestVersion": 1,
  "id": "fail-converter",
  "name": "Fail Converter",
  "version": "1.0.0",
  "capabilities": {
    "inputConverter": {
      "description": "Converter that fails",
      "sourceTypes": ["pdf"],
      "targetType": "epub"
    }
  }
}`
	mainJS := `var plugin = (function() {
  return {
    inputConverter: {
      convert: function(context) {
        return { success: false, targetPath: "" };
      }
    }
  };
})();`

	err = os.WriteFile(filepath.Join(destDir, "manifest.json"), []byte(manifest), 0644)
	require.NoError(t, err)
	err = os.WriteFile(filepath.Join(destDir, "main.js"), []byte(mainJS), 0644)
	require.NoError(t, err)

	manager := NewManager(service, pluginDir, "")
	ctx := context.Background()

	plugin := &models.Plugin{
		Scope:       "test",
		ID:          "fail-converter",
		Name:        "Fail Converter",
		Version:     "1.0.0",
		Status:      models.PluginStatusActive,
		InstalledAt: time.Now(),
	}
	err = service.InstallPlugin(ctx, plugin)
	require.NoError(t, err)

	err = manager.LoadPlugin(ctx, "test", "fail-converter")
	require.NoError(t, err)

	rt := manager.GetRuntime("test", "fail-converter")
	require.NotNil(t, rt)

	result, err := manager.RunInputConverter(ctx, rt, "/nonexistent/source.pdf", t.TempDir())
	require.NoError(t, err)
	require.NotNil(t, result)
	assert.False(t, result.Success)
	assert.Empty(t, result.TargetPath)
}

func TestRunFileParser_AllFields(t *testing.T) {
	t.Parallel()
	mgr, rt := setupHooksTestManager(t, "hooks-parser", "hooks-parser")
	ctx := context.Background()

	md, err := mgr.RunFileParser(ctx, rt, "/some/file.pdf", "pdf")
	require.NoError(t, err)
	require.NotNil(t, md)

	// String fields
	assert.Equal(t, "Test Book", md.Title)
	assert.Equal(t, "A Subtitle", md.Subtitle)
	assert.Equal(t, "Test Series", md.Series)
	assert.Equal(t, "A test book description", md.Description)
	assert.Equal(t, "Test Publisher", md.Publisher)
	assert.Equal(t, "https://example.com/book", md.URL)
	assert.Equal(t, "image/jpeg", md.CoverMimeType)

	// Authors
	require.Len(t, md.Authors, 2)
	assert.Equal(t, mediafile.ParsedAuthor{Name: "Author One", Role: "writer"}, md.Authors[0])
	assert.Equal(t, mediafile.ParsedAuthor{Name: "Author Two", Role: ""}, md.Authors[1])

	// Narrators
	assert.Equal(t, []string{"Narrator One", "Narrator Two"}, md.Narrators)

	// SeriesNumber
	require.NotNil(t, md.SeriesNumber)
	assert.InDelta(t, 2.5, *md.SeriesNumber, 0.001)

	// Genres and Tags
	assert.Equal(t, []string{"Fiction", "Fantasy"}, md.Genres)
	assert.Equal(t, []string{"epic", "adventure"}, md.Tags)

	// ReleaseDate
	require.NotNil(t, md.ReleaseDate)
	assert.Equal(t, 2023, md.ReleaseDate.Year())
	assert.Equal(t, time.June, md.ReleaseDate.Month())
	assert.Equal(t, 15, md.ReleaseDate.Day())

	// CoverData
	require.Len(t, md.CoverData, 4)
	assert.Equal(t, byte(0xFF), md.CoverData[0])
	assert.Equal(t, byte(0xD8), md.CoverData[1])

	// CoverPage
	require.NotNil(t, md.CoverPage)
	assert.Equal(t, 0, *md.CoverPage)

	// Duration (3661.5 seconds = 1h1m1.5s)
	assert.Equal(t, time.Duration(3661500000000), md.Duration)

	// BitrateBps
	assert.Equal(t, 128000, md.BitrateBps)

	// PageCount
	require.NotNil(t, md.PageCount)
	assert.Equal(t, 42, *md.PageCount)

	// Identifiers
	require.Len(t, md.Identifiers, 2)
	assert.Equal(t, mediafile.ParsedIdentifier{Type: "isbn_13", Value: "9781234567890"}, md.Identifiers[0])
	assert.Equal(t, mediafile.ParsedIdentifier{Type: "asin", Value: "B01ABCDEFG"}, md.Identifiers[1])

	// Chapters
	require.Len(t, md.Chapters, 2)
	assert.Equal(t, "Chapter 1", md.Chapters[0].Title)
	require.NotNil(t, md.Chapters[0].StartPage)
	assert.Equal(t, 0, *md.Chapters[0].StartPage)
	require.Len(t, md.Chapters[0].Children, 1)
	assert.Equal(t, "Section 1.1", md.Chapters[0].Children[0].Title)
	require.NotNil(t, md.Chapters[0].Children[0].StartPage)
	assert.Equal(t, 2, *md.Chapters[0].Children[0].StartPage)
	assert.Equal(t, "Chapter 2", md.Chapters[1].Title)
	require.NotNil(t, md.Chapters[1].StartPage)
	assert.Equal(t, 10, *md.Chapters[1].StartPage)

	// Language and Abridged
	require.NotNil(t, md.Language)
	assert.Equal(t, "en-US", *md.Language)
	require.NotNil(t, md.Abridged)
	assert.True(t, *md.Abridged)
}

func TestRunFileParser_MinimalFields(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	service := NewService(db)
	pluginDir := t.TempDir()

	// Create a parser that returns only title
	destDir := filepath.Join(pluginDir, "test", "minimal-parser")
	err := os.MkdirAll(destDir, 0755)
	require.NoError(t, err)

	manifest := `{
  "manifestVersion": 1,
  "id": "minimal-parser",
  "name": "Minimal Parser",
  "version": "1.0.0",
  "capabilities": {
    "fileParser": {
      "description": "Minimal parser",
      "types": ["txt"]
    }
  }
}`
	mainJS := `var plugin = (function() {
  return {
    fileParser: {
      parse: function(context) {
        return { title: "Minimal Title" };
      }
    }
  };
})();`

	err = os.WriteFile(filepath.Join(destDir, "manifest.json"), []byte(manifest), 0644)
	require.NoError(t, err)
	err = os.WriteFile(filepath.Join(destDir, "main.js"), []byte(mainJS), 0644)
	require.NoError(t, err)

	manager := NewManager(service, pluginDir, "")
	ctx := context.Background()

	plugin := &models.Plugin{
		Scope:       "test",
		ID:          "minimal-parser",
		Name:        "Minimal Parser",
		Version:     "1.0.0",
		Status:      models.PluginStatusActive,
		InstalledAt: time.Now(),
	}
	err = service.InstallPlugin(ctx, plugin)
	require.NoError(t, err)

	err = manager.LoadPlugin(ctx, "test", "minimal-parser")
	require.NoError(t, err)

	rt := manager.GetRuntime("test", "minimal-parser")
	require.NotNil(t, rt)

	md, err := manager.RunFileParser(ctx, rt, "/some/file.txt", "txt")
	require.NoError(t, err)
	require.NotNil(t, md)

	assert.Equal(t, "Minimal Title", md.Title)
	assert.Empty(t, md.Subtitle)
	assert.Nil(t, md.Authors)
	assert.Nil(t, md.Narrators)
	assert.Empty(t, md.Series)
	assert.Nil(t, md.SeriesNumber)
	assert.Nil(t, md.Genres)
	assert.Nil(t, md.Tags)
	assert.Empty(t, md.Description)
	assert.Empty(t, md.Publisher)
	assert.Nil(t, md.ReleaseDate)
	assert.Nil(t, md.CoverData)
	assert.Nil(t, md.CoverPage)
	assert.Nil(t, md.PageCount)
	assert.Nil(t, md.Identifiers)
	assert.Nil(t, md.Chapters)
}

func TestRunMetadataSearch_ReturnsResults(t *testing.T) {
	t.Parallel()
	mgr, rt := setupHooksTestManager(t, "hooks-enricher", "hooks-enricher")
	ctx := context.Background()

	searchCtx := map[string]interface{}{
		"query": "My Book",
		"book": map[string]interface{}{
			"title":   "My Book",
			"authors": []string{"Author A"},
		},
		"file": map[string]interface{}{
			"fileType": "epub",
			"filePath": "/library/book.epub",
		},
	}

	resp, err := mgr.RunMetadataSearch(ctx, rt, searchCtx, "")
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)

	result := resp.Results[0]
	assert.Equal(t, "Search: My Book", result.Title)
	require.Len(t, result.Authors, 1)
	assert.Equal(t, "Search Author", result.Authors[0].Name)
	assert.Equal(t, "writer", result.Authors[0].Role)
	assert.Equal(t, "Search Publisher", result.Publisher)
	require.Len(t, result.Identifiers, 1)
	assert.Equal(t, "goodreads", result.Identifiers[0].Type)
}

func TestRunInputConverter_NoHook(t *testing.T) {
	t.Parallel()
	// Use the parser plugin which has no converter hook
	mgr, rt := setupHooksTestManager(t, "hooks-parser", "hooks-parser")
	ctx := context.Background()

	_, err := mgr.RunInputConverter(ctx, rt, "/source.pdf", "/target")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not have an inputConverter hook")
}

func TestRunFileParser_NoHook(t *testing.T) {
	t.Parallel()
	// Use the converter plugin which has no parser hook
	mgr, rt := setupHooksTestManager(t, "hooks-converter", "hooks-converter")
	ctx := context.Background()

	_, err := mgr.RunFileParser(ctx, rt, "/file.pdf", "pdf")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not have a fileParser hook")
}

func TestRunMetadataSearch_NoHook(t *testing.T) {
	t.Parallel()
	// Use the converter plugin which has no enricher hook
	mgr, rt := setupHooksTestManager(t, "hooks-converter", "hooks-converter")
	ctx := context.Background()

	_, err := mgr.RunMetadataSearch(ctx, rt, map[string]interface{}{}, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not have a metadataEnricher hook")
}

func TestRunMetadataSearch_NewFields(t *testing.T) {
	t.Parallel()
	mgr, rt := setupHooksTestManager(t, "hooks-enricher", "hooks-enricher")
	ctx := context.Background()

	searchCtx := map[string]interface{}{
		"query": "My Book",
		"book": map[string]interface{}{
			"title":   "My Book",
			"authors": []string{"Author A"},
		},
		"file": map[string]interface{}{
			"fileType": "epub",
			"filePath": "/library/book.epub",
		},
	}

	resp, err := mgr.RunMetadataSearch(ctx, rt, searchCtx, "")
	require.NoError(t, err)
	require.NotNil(t, resp)
	require.Len(t, resp.Results, 1)

	result := resp.Results[0]

	// Existing fields still work
	assert.Equal(t, "Search: My Book", result.Title)
	require.Len(t, result.Authors, 1)
	assert.Equal(t, "Search Author", result.Authors[0].Name)
	assert.Equal(t, "writer", result.Authors[0].Role)
	assert.Equal(t, "Search Publisher", result.Publisher)

	// Scalar fields
	assert.Equal(t, "A Search Subtitle", result.Subtitle)
	assert.Equal(t, "Search Series", result.Series)
	require.NotNil(t, result.SeriesNumber)
	assert.InDelta(t, 2.5, *result.SeriesNumber, 0.001)
	assert.Equal(t, "https://example.com/book", result.URL)
	assert.Equal(t, "https://example.com/cover.jpg", result.CoverURL)

	// Array fields
	assert.Equal(t, []string{"Fiction", "Fantasy"}, result.Genres)
	assert.Equal(t, []string{"epic", "adventure"}, result.Tags)
	assert.Equal(t, []string{"Narrator One", "Narrator Two"}, result.Narrators)
}

func TestRunMetadataSearch_NoNewFields(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	service := NewService(db)
	pluginDir := t.TempDir()

	destDir := filepath.Join(pluginDir, "test", "minimal-enricher")
	err := os.MkdirAll(destDir, 0755)
	require.NoError(t, err)

	manifest := `{
  "manifestVersion": 1,
  "id": "minimal-enricher",
  "name": "Minimal Enricher",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "description": "Minimal",
      "fileTypes": ["epub"],
      "fields": ["title"]
    }
  }
}`
	mainJS := `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(context) {
        return { results: [{ title: "Just Title" }] };
      },
      enrich: function(context) {
        return { modified: false };
      }
    }
  };
})();`

	err = os.WriteFile(filepath.Join(destDir, "manifest.json"), []byte(manifest), 0644)
	require.NoError(t, err)
	err = os.WriteFile(filepath.Join(destDir, "main.js"), []byte(mainJS), 0644)
	require.NoError(t, err)

	manager := NewManager(service, pluginDir, "")
	ctx := context.Background()

	plugin := &models.Plugin{
		Scope:       "test",
		ID:          "minimal-enricher",
		Name:        "Minimal Enricher",
		Version:     "1.0.0",
		Status:      models.PluginStatusActive,
		InstalledAt: time.Now(),
	}
	err = service.InstallPlugin(ctx, plugin)
	require.NoError(t, err)

	err = manager.LoadPlugin(ctx, "test", "minimal-enricher")
	require.NoError(t, err)

	rt := manager.GetRuntime("test", "minimal-enricher")
	require.NotNil(t, rt)

	searchCtx := map[string]interface{}{
		"query":  "Test",
		"author": "Test Author",
	}

	resp, err := manager.RunMetadataSearch(ctx, rt, searchCtx, "")
	require.NoError(t, err)
	require.Len(t, resp.Results, 1)

	result := resp.Results[0]
	assert.Equal(t, "Just Title", result.Title)
	assert.Empty(t, result.Subtitle)
	assert.Empty(t, result.Series)
	assert.Nil(t, result.SeriesNumber)
	assert.Nil(t, result.Genres)
	assert.Nil(t, result.Tags)
	assert.Nil(t, result.Narrators)
}

// TestRunMetadataSearch_TargetFilePathScopedAccess verifies that passing a
// targetFilePath to RunMetadataSearch grants the enricher READ-ONLY access
// to exactly that file — without needing to declare the broader fileAccess
// capability — and that omitting it leaves the enricher without access.
// Write access to the target path must be denied even when read is granted.
func TestRunMetadataSearch_TargetFilePathScopedAccess(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	service := NewService(db)
	pluginDir := t.TempDir()

	destDir := filepath.Join(pluginDir, "test", "scoped-enricher")
	require.NoError(t, os.MkdirAll(destDir, 0755))

	// Enricher dispatches on context.query: "read" reads the target,
	// "write" tries to overwrite the target. Each branch returns a result
	// prefixed with "ok:" or "denied:" plus the specific error message so
	// the test can distinguish a permission denial from an unrelated
	// runtime error.
	manifest := `{
  "manifestVersion": 1,
  "id": "scoped-enricher",
  "name": "Scoped Enricher",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "description": "Reads the enrichment target",
      "fileTypes": ["epub"],
      "fields": ["title"]
    }
  }
}`
	mainJS := `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(context) {
        try {
          if (context.query === "write") {
            shisho.fs.writeTextFile(context.file.filePath, "tampered");
            return { results: [{ title: "ok:wrote" }] };
          }
          var content = shisho.fs.readTextFile(context.file.filePath);
          return { results: [{ title: "ok:" + content }] };
        } catch (e) {
          return { results: [{ title: "denied:" + String(e) }] };
        }
      }
    }
  };
})();`

	require.NoError(t, os.WriteFile(filepath.Join(destDir, "manifest.json"), []byte(manifest), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(destDir, "main.js"), []byte(mainJS), 0644))

	manager := NewManager(service, pluginDir, "")
	ctx := context.Background()
	plugin := &models.Plugin{
		Scope: "test", ID: "scoped-enricher", Name: "Scoped Enricher",
		Version: "1.0.0", Status: models.PluginStatusActive, InstalledAt: time.Now(),
	}
	require.NoError(t, service.InstallPlugin(ctx, plugin))
	require.NoError(t, manager.LoadPlugin(ctx, "test", "scoped-enricher"))

	rt := manager.GetRuntime("test", "scoped-enricher")
	require.NotNil(t, rt)

	// Create a target file outside the plugin dir.
	libraryDir := t.TempDir()
	targetPath := filepath.Join(libraryDir, "book.epub")
	require.NoError(t, os.WriteFile(targetPath, []byte("book-bytes"), 0644))

	readCtx := map[string]interface{}{
		"query": "read",
		"file":  map[string]interface{}{"fileType": "epub", "filePath": targetPath},
	}

	// With targetFilePath set, the enricher can read the file.
	resp, err := manager.RunMetadataSearch(ctx, rt, readCtx, targetPath)
	require.NoError(t, err)
	require.Len(t, resp.Results, 1)
	assert.Equal(t, "ok:book-bytes", resp.Results[0].Title)

	// But writes to the same path are denied — scope is read-only.
	writeCtx := map[string]interface{}{
		"query": "write",
		"file":  map[string]interface{}{"fileType": "epub", "filePath": targetPath},
	}
	resp, err = manager.RunMetadataSearch(ctx, rt, writeCtx, targetPath)
	require.NoError(t, err)
	require.Len(t, resp.Results, 1)
	assert.Contains(t, resp.Results[0].Title, "denied:", "enricher must not have write access to the target file")
	assert.Contains(t, resp.Results[0].Title, "access denied", "expected permission-denial error, not unrelated failure")
	// Confirm the target file was not actually modified.
	actual, err := os.ReadFile(targetPath)
	require.NoError(t, err)
	assert.Equal(t, "book-bytes", string(actual), "target file must be unchanged")

	// A sibling in the same directory must NOT be readable — scope is the
	// target file only, not its parent directory.
	siblingPath := filepath.Join(libraryDir, "sibling.opf")
	require.NoError(t, os.WriteFile(siblingPath, []byte("sidecar"), 0644))
	siblingCtx := map[string]interface{}{
		"query": "read",
		"file":  map[string]interface{}{"fileType": "epub", "filePath": siblingPath},
	}
	resp, err = manager.RunMetadataSearch(ctx, rt, siblingCtx, targetPath)
	require.NoError(t, err)
	require.Len(t, resp.Results, 1)
	assert.Contains(t, resp.Results[0].Title, "denied:", "sibling file must not be readable when scope is the target file")
	assert.Contains(t, resp.Results[0].Title, "access denied", "expected permission-denial error, not unrelated failure")

	// Without targetFilePath, the enricher gets no access to external paths.
	resp, err = manager.RunMetadataSearch(ctx, rt, readCtx, "")
	require.NoError(t, err)
	require.Len(t, resp.Results, 1)
	assert.Contains(t, resp.Results[0].Title, "denied:", "expected read to be denied without targetFilePath")
	assert.Contains(t, resp.Results[0].Title, "access denied", "expected permission-denial error, not unrelated failure")
}

func TestSearchMetadataCarriesAllFields(t *testing.T) {
	t.Parallel()

	db := testdb.New(t)
	service := NewService(db)
	pluginDir := t.TempDir()

	// Create a plugin where search() returns all metadata directly
	destDir := filepath.Join(pluginDir, "test", "full-search-enricher")
	err := os.MkdirAll(destDir, 0755)
	require.NoError(t, err)

	manifest := `{
  "manifestVersion": 1,
  "id": "full-search-enricher",
  "name": "Full Search Enricher",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "description": "Search carries all metadata",
      "fileTypes": ["epub"],
      "fields": ["title", "description", "genres", "cover"]
    }
  }
}`
	mainJS := `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(context) {
        return {
          results: [{
            title: "Full Title",
            description: "Full description",
            genres: ["SciFi"],
            coverUrl: "https://example.com/cover.jpg",
            authors: [{ name: "Full Author", role: "writer" }],
            url: "https://example.com/book"
          }]
        };
      }
    }
  };
})();`

	err = os.WriteFile(filepath.Join(destDir, "manifest.json"), []byte(manifest), 0644)
	require.NoError(t, err)
	err = os.WriteFile(filepath.Join(destDir, "main.js"), []byte(mainJS), 0644)
	require.NoError(t, err)

	manager := NewManager(service, pluginDir, "")
	ctx := context.Background()

	plugin := &models.Plugin{
		Scope:       "test",
		ID:          "full-search-enricher",
		Name:        "Full Search Enricher",
		Version:     "1.0.0",
		Status:      models.PluginStatusActive,
		InstalledAt: time.Now(),
	}
	err = service.InstallPlugin(ctx, plugin)
	require.NoError(t, err)

	err = manager.LoadPlugin(ctx, "test", "full-search-enricher")
	require.NoError(t, err)

	rt := manager.GetRuntime("test", "full-search-enricher")
	require.NotNil(t, rt)

	searchCtx := map[string]interface{}{
		"query":  "Test",
		"author": "Test Author",
	}

	searchResp, err := manager.RunMetadataSearch(ctx, rt, searchCtx, "")
	require.NoError(t, err)
	require.Len(t, searchResp.Results, 1)

	md := searchResp.Results[0]
	assert.Equal(t, "Full Title", md.Title)
	assert.Equal(t, "Full description", md.Description)
	assert.Equal(t, []string{"SciFi"}, md.Genres)
	assert.Equal(t, "https://example.com/cover.jpg", md.CoverURL)
	require.Len(t, md.Authors, 1)
	assert.Equal(t, "Full Author", md.Authors[0].Name)
	assert.Equal(t, "writer", md.Authors[0].Role)
	assert.Equal(t, "https://example.com/book", md.URL)
}

// installCancelTestPlugin writes a fileParser plugin whose parse() runs the
// given JS body. It installs and loads the plugin and returns its runtime.
func installCancelTestPlugin(t *testing.T, pluginID, parseBody string) (*Manager, *Runtime) {
	t.Helper()

	db := testdb.New(t)
	service := NewService(db)
	pluginDir := t.TempDir()

	destDir := filepath.Join(pluginDir, "test", pluginID)
	require.NoError(t, os.MkdirAll(destDir, 0755))

	manifest := `{
  "manifestVersion": 1,
  "id": "` + pluginID + `",
  "name": "Cancel Test",
  "version": "1.0.0",
  "capabilities": {
    "fileParser": {
      "description": "Cancel test parser",
      "types": ["bin"]
    }
  }
}`
	mainJS := `var plugin = (function() {
  return {
    fileParser: {
      parse: function(context) { ` + parseBody + ` }
    }
  };
})();`

	require.NoError(t, os.WriteFile(filepath.Join(destDir, "manifest.json"), []byte(manifest), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(destDir, "main.js"), []byte(mainJS), 0644))

	manager := NewManager(service, pluginDir, "")
	plugin := &models.Plugin{
		Scope:       "test",
		ID:          pluginID,
		Name:        "Cancel Test",
		Version:     "1.0.0",
		Status:      models.PluginStatusActive,
		InstalledAt: time.Now(),
	}
	require.NoError(t, service.InstallPlugin(context.Background(), plugin))
	require.NoError(t, manager.LoadPlugin(context.Background(), "test", pluginID))

	rt := manager.GetRuntime("test", pluginID)
	require.NotNil(t, rt)
	return manager, rt
}

// installCancelTestEnricher installs an enricher plugin whose search() hook
// runs the given JS body, so cancellation/interrupt behaviour can be tested
// against a real Goja runtime.
func installCancelTestEnricher(t *testing.T, pluginID, searchBody string) (*Manager, *Runtime) {
	t.Helper()

	db := testdb.New(t)
	service := NewService(db)
	pluginDir := t.TempDir()

	destDir := filepath.Join(pluginDir, "test", pluginID)
	require.NoError(t, os.MkdirAll(destDir, 0755))

	manifest := `{
  "manifestVersion": 1,
  "id": "` + pluginID + `",
  "name": "Cancel Enricher",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "description": "Cancel test enricher",
      "fileTypes": ["epub"],
      "fields": ["title"]
    }
  }
}`
	mainJS := `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(context) { ` + searchBody + ` }
    }
  };
})();`

	require.NoError(t, os.WriteFile(filepath.Join(destDir, "manifest.json"), []byte(manifest), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(destDir, "main.js"), []byte(mainJS), 0644))

	manager := NewManager(service, pluginDir, "")
	plugin := &models.Plugin{
		Scope:       "test",
		ID:          pluginID,
		Name:        "Cancel Enricher",
		Version:     "1.0.0",
		Status:      models.PluginStatusActive,
		InstalledAt: time.Now(),
	}
	require.NoError(t, service.InstallPlugin(context.Background(), plugin))
	require.NoError(t, manager.LoadPlugin(context.Background(), "test", pluginID))

	rt := manager.GetRuntime("test", pluginID)
	require.NotNil(t, rt)
	return manager, rt
}

// TestRunMetadataSearch_ParentCancelUnwrapsToContextCanceled proves that when
// the *parent* request context is cancelled mid-search, the error returned by
// RunMetadataSearch unwraps to context.Canceled. The search aggregation loop
// (aggregateEnricherSearches) relies on errors.Is(err, context.Canceled) to
// distinguish a client-cancelled search (drop it, no log noise) from a genuine
// per-plugin timeout (context.DeadlineExceeded, still reported).
func TestRunMetadataSearch_ParentCancelUnwrapsToContextCanceled(t *testing.T) {
	t.Parallel()

	mgr, rt := installCancelTestEnricher(t, "sleep-enricher", "shisho.sleep(3000); return { results: [{ title: \"done\" }] };")

	ctx, cancel := context.WithCancel(context.Background())
	// Cancel while the search runs, most likely during its sleep. The error
	// must unwrap to context.Canceled wherever the cancel lands, so the
	// timing only picks the path, never the outcome.
	go func() {
		time.Sleep(150 * time.Millisecond)
		cancel()
	}()

	searchCtx := map[string]interface{}{"query": "anything"}
	err := runWithDeadline(t, func() error {
		_, e := mgr.RunMetadataSearch(ctx, rt, searchCtx, "")
		return e
	})

	require.Error(t, err)
	assert.True(t, errors.Is(err, context.Canceled),
		"parent cancellation must unwrap to context.Canceled, got %T: %v", err, err)
	assert.False(t, errors.Is(err, context.DeadlineExceeded),
		"a parent cancel is not a deadline timeout")
}

// runWithDeadline runs fn and enforces that it returns within a fixed budget;
// otherwise it fails the test instead of deadlocking the whole suite.
func runWithDeadline(t *testing.T, fn func() error) error {
	t.Helper()
	const budget = 5 * time.Second
	ch := make(chan error, 1)
	go func() { ch <- fn() }()
	select {
	case err := <-ch:
		return err
	case <-time.After(budget):
		t.Fatalf("hook did not return within %v — cancellation is not wired", budget)
		return nil
	}
}

// TestRunFileParser_InterruptsInfiniteLoop proves the hook runner's ctx
// deadline actually fires: a plugin running `while(true){}` is killed by
// vm.Interrupt() when the ctx expires, the error unwraps to
// *goja.InterruptedError, and Runtime.mu is released so a follow-up
// invocation isn't blocked.
func TestRunFileParser_InterruptsInfiniteLoop(t *testing.T) {
	t.Parallel()

	mgr, rt := installCancelTestPlugin(t, "loop-parser", "while (true) {}")

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	// runWithDeadline fails the test if the hook outlives the deadline by
	// seconds, so no bound on elapsed time is needed here.
	err := runWithDeadline(t, func() error {
		_, e := mgr.RunFileParser(ctx, rt, "/some/file.bin", "bin")
		return e
	})

	require.Error(t, err)

	var ie *goja.InterruptedError
	assert.True(t, errors.As(err, &ie), "expected *goja.InterruptedError in chain, got %T: %v", err, err)

	// A second invocation on the same runtime must not be blocked by a stale
	// interrupt flag or an un-released mu from the first run.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel2()
	err2 := runWithDeadline(t, func() error {
		_, e := mgr.RunFileParser(ctx2, rt, "/some/file.bin", "bin")
		return e
	})
	require.Error(t, err2, "second invocation should also time out via interrupt")
}

// TestRunFileParser_InterruptsLongSleep proves that hook ctx cancellation
// also unblocks native-side waits: shisho.sleep() must respect the hook
// context and return promptly when the deadline fires, not sit in time.Sleep
// for the full requested duration.
func TestRunFileParser_InterruptsLongSleep(t *testing.T) {
	t.Parallel()

	// The sleep is far longer than runWithDeadline's budget, so a sleep that
	// ignores the hook ctx fails there, while one that honors it returns
	// soon after the 150ms deadline with seconds of margin under load.
	mgr, rt := installCancelTestPlugin(t, "sleep-parser", "shisho.sleep(60000); return { title: \"done\" };")

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	err := runWithDeadline(t, func() error {
		_, e := mgr.RunFileParser(ctx, rt, "/some/file.bin", "bin")
		return e
	})

	require.Error(t, err, "sleep should be interrupted by ctx, not complete normally")

	// After sleep unblocks on ctx.Done, the very next JS statement hits the
	// watcher's vm.Interrupt() and throws *goja.InterruptedError — same error
	// type as the while(true){} path, giving callers one shape to match on.
	var ie *goja.InterruptedError
	assert.True(t, errors.As(err, &ie), "expected *goja.InterruptedError in chain, got %T: %v", err, err)
}

// loadInlineConverter installs and loads an input converter from pdf to
// epub whose main.js is mainJS.
func loadInlineConverter(t *testing.T, id, mainJS string) (*Manager, *Runtime) {
	t.Helper()
	db := testdb.New(t)
	service := NewService(db)
	pluginDir := t.TempDir()
	destDir := filepath.Join(pluginDir, "test", id)
	require.NoError(t, os.MkdirAll(destDir, 0755))
	manifest := `{"manifestVersion": 1, "id": "` + id + `", "name": "Converter", "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["pdf"], "targetType": "epub"}}}`
	require.NoError(t, os.WriteFile(filepath.Join(destDir, "manifest.json"), []byte(manifest), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(destDir, "main.js"), []byte(mainJS), 0644))

	manager := NewManager(service, pluginDir, "")
	ctx := context.Background()
	require.NoError(t, service.InstallPlugin(ctx, &models.Plugin{
		Scope: "test", ID: id, Name: "Converter", Version: "1.0.0",
		Status: models.PluginStatusActive, InstalledAt: time.Now(),
	}))
	require.NoError(t, manager.LoadPlugin(ctx, "test", id))
	rt := manager.GetRuntime("test", id)
	require.NotNil(t, rt)
	return manager, rt
}

// The converter's context says when the call will be stopped, in the same
// milliseconds as Date.now().
func TestRunInputConverter_ContextHasDeadline(t *testing.T) {
	t.Parallel()
	mgr, rt := loadInlineConverter(t, "deadline", `var seen;
var plugin = {inputConverter: {convert: function(context) {
  seen = context.deadline;
  return {success: false};
}}};`)

	before := time.Now()
	_, err := mgr.RunInputConverter(context.Background(), rt, "/nonexistent/source.pdf", t.TempDir())
	require.NoError(t, err)

	deadline := time.UnixMilli(rt.vm.Get("seen").ToInteger())
	assert.WithinDuration(t, before.Add(InputConverterTimeout), deadline, 5*time.Second)
}

// A converter's decline can say why, for the user to see.
func TestRunInputConverter_DeclineCarriesReason(t *testing.T) {
	t.Parallel()
	mgr, rt := loadInlineConverter(t, "reason", `var plugin = {inputConverter: {convert: function() {
  return {success: false, reason: "  This book needs a key the settings don't have.  "};
}}};`)

	result, err := mgr.RunInputConverter(context.Background(), rt, "/nonexistent/source.pdf", t.TempDir())
	require.NoError(t, err)
	assert.False(t, result.Success)
	assert.Equal(t, "This book needs a key the settings don't have.", result.Reason)
}

// A converter that runs past its time limit fails with ErrConverterTimedOut,
// but one stopped because the caller gave up doesn't.
func TestRunInputConverter_TimeoutIsItsOwnError(t *testing.T) {
	t.Parallel()
	mgr, rt := loadInlineConverter(t, "slow", `var plugin = {inputConverter: {convert: function() {
  while (true) {}
}}};`)
	mgr.inputConverterTimeout = 50 * time.Millisecond

	_, err := mgr.RunInputConverter(context.Background(), rt, "/nonexistent/source.pdf", t.TempDir())
	require.ErrorIs(t, err, ErrConverterTimedOut)

	mgr.inputConverterTimeout = time.Minute
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err = mgr.RunInputConverter(ctx, rt, "/nonexistent/source.pdf", t.TempDir())
	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrConverterTimedOut)
}

// A converter's time starts when it gets the runtime, not while it waits
// behind another hook on the same plugin.
func TestRunInputConverter_WaitingForTheRuntimeDoesNotCount(t *testing.T) {
	t.Parallel()
	mgr, rt := loadInlineConverter(t, "queued", `var seen;
var plugin = {inputConverter: {convert: function(context) {
  seen = context.deadline;
  return {success: false};
}}};`)
	targetDir := t.TempDir()

	// Compares the deadline with when the runtime was freed, rather than
	// running out a short limit.
	var freed time.Time
	rt.mu.Lock()
	rt.onLockWait = func() {
		go func() {
			// Long enough to show in the deadline's milliseconds.
			time.Sleep(50 * time.Millisecond)
			freed = time.Now()
			rt.mu.Unlock()
		}()
	}

	_, err := mgr.RunInputConverter(context.Background(), rt, "/nonexistent/source.pdf", targetDir)
	require.NoError(t, err)
	require.False(t, freed.IsZero(), "the converter never waited for the runtime")
	deadline := rt.vm.Get("seen").ToInteger()
	assert.GreaterOrEqual(t, deadline, freed.Add(InputConverterTimeout).UnixMilli())
}

// Reading the converter's result runs its getters, under the same limit and
// without crashing the server when one throws.
func TestRunInputConverter_ResultGettersAreCovered(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		getter  string
		timeout bool
	}{
		"throws": {getter: `throw new Error("no reason")`},
		"stalls": {getter: `while (true) {}`, timeout: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			mgr, rt := loadInlineConverter(t, "getter-"+name, `var plugin = {inputConverter: {convert: function() {
  return Object.defineProperty({success: false}, "reason", {get: function() { `+tc.getter+` }});
}}};`)
			// Only the stalling getter needs a short limit; the one that
			// throws must not race it on a busy machine.
			if tc.timeout {
				mgr.inputConverterTimeout = 200 * time.Millisecond
			}

			_, err := mgr.RunInputConverter(context.Background(), rt, "/nonexistent/source.pdf", t.TempDir())
			require.Error(t, err)
			if tc.timeout {
				require.ErrorIs(t, err, ErrConverterTimedOut)
			} else {
				assert.Contains(t, err.Error(), "no reason")
			}
		})
	}
}

// A long reason is cut to maxConvertReasonLength characters.
func TestRunInputConverter_LongReasonIsTruncated(t *testing.T) {
	t.Parallel()
	mgr, rt := loadInlineConverter(t, "wordy", `var plugin = {inputConverter: {convert: function() {
  return {success: false, reason: "  " + new Array(2001).join("é") + "  "};
}}};`)

	result, err := mgr.RunInputConverter(context.Background(), rt, "/nonexistent/source.pdf", t.TempDir())
	require.NoError(t, err)
	reason := []rune(result.Reason)
	assert.Len(t, reason, maxConvertReasonLength)
	assert.Equal(t, '…', reason[len(reason)-1])
	assert.Equal(t, 'é', reason[0])
}

// A converter whose caller gave up while it waited for the runtime doesn't
// run.
func TestRunInputConverter_CanceledWhileWaitingDoesNotRun(t *testing.T) {
	t.Parallel()
	mgr, rt := loadInlineConverter(t, "abandoned", `var ran = false;
var plugin = {inputConverter: {convert: function() {
  ran = true;
  return {success: false};
}}};`)
	targetDir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())

	rt.mu.Lock()
	go func() {
		cancel()
		time.Sleep(100 * time.Millisecond)
		rt.mu.Unlock()
	}()

	_, err := mgr.RunInputConverter(ctx, rt, "/nonexistent/source.pdf", targetDir)
	require.ErrorIs(t, err, context.Canceled)
	require.NotErrorIs(t, err, ErrConverterTimedOut)
	rt.mu.Lock()
	defer rt.mu.Unlock()
	assert.False(t, rt.vm.Get("ran").ToBoolean())
}

// Describing a thrown value runs its toString, which is plugin code, so it
// happens within the converter's time and while it holds the runtime.
func TestRunInputConverter_ThrownValueIsDescribedWithinTheLimit(t *testing.T) {
	t.Parallel()
	mgr, rt := loadInlineConverter(t, "thrower", `var plugin = {inputConverter: {convert: function() {
  throw {toString: function() { while (true) {} }};
}}};`)
	mgr.inputConverterTimeout = 200 * time.Millisecond

	_, err := mgr.RunInputConverter(context.Background(), rt, "/nonexistent/source.pdf", t.TempDir())
	require.ErrorIs(t, err, ErrConverterTimedOut)
}
