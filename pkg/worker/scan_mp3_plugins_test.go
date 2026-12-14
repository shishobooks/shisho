package worker

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/plugins"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Shisho parses .mp3 itself (ADR 0019), so a plugin file parser that
// declares mp3 is not used for it, and the scan's job log names that plugin
// and the extension once.
func TestProcessScanJob_PluginParserDeclaringMP3IsSkippedAndLogged(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	manifest := `{
  "manifestVersion": 1,
  "id": "mp3-parser",
  "name": "MP3 Parser",
  "version": "1.0.0",
  "capabilities": {
    "fileParser": {
      "description": "Parses mp3 files",
      "types": ["mp3", "zzaudio"]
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
	installTestPlugin(t, tc, pluginDir, "mp3-parser", manifest, mainJS)
	require.NoError(t, tc.worker.pluginManager.LoadAll(context.Background()))

	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Some Book")
	testgen.GenerateMP3(t, dir, "Some Book.mp3", testgen.MP3Options{Title: "Some Book", Album: "Some Book", Artist: "Some Author"})

	logs := tc.runScanWithJob()

	books := tc.listBooks()
	require.Len(t, books, 1)
	assert.Equal(t, "Some Book", books[0].Title)
	files := tc.listFiles()
	require.Len(t, files, 1)
	assert.Equal(t, models.FileTypeMP3, files[0].FileType)

	var named []*models.JobLog
	for _, l := range logs {
		if l.Plugin != nil && *l.Plugin == "mp3-parser" {
			named = append(named, l)
		}
	}
	require.Len(t, named, 1)
	assert.Equal(t, models.LogLevelWarn, named[0].Level)
	require.NotNil(t, named[0].Data)
	assert.Contains(t, *named[0].Data, `"extensions":["mp3"]`)
	assert.NotContains(t, *named[0].Data, "zzaudio", "only built-in extensions are named")
}

// A Scan's enricher sees a multi-Track File's first Track as filePath, every
// Track in play order as trackPaths, the whole File's duration, and may read
// each Track, not just the first.
func TestScanEnricher_SeesEveryTrackOfMultiTrackFile(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	pluginDir := t.TempDir()
	tc := newTestContextWithPlugins(t, pluginDir)

	manifest := `{
  "manifestVersion": 1,
  "id": "track-enricher",
  "name": "Track Enricher",
  "version": "1.0.0",
  "capabilities": {
    "metadataEnricher": {
      "description": "Reports its file context",
      "fileTypes": ["mp3"],
      "fields": ["description"]
    }
  }
}`
	mainJS := `var plugin = (function() {
  return {
    metadataEnricher: {
      search: function(context) {
        var sizes = [];
        var paths = context.file.trackPaths || [];
        for (var i = 0; i < paths.length; i++) {
          try {
            sizes.push(shisho.fs.readFile(paths[i]).byteLength);
          } catch (e) {
            sizes.push(-1);
          }
        }
        var seen = { filePath: context.file.filePath, trackPaths: paths, duration: context.file.duration, sizes: sizes };
        return { results: [{ description: JSON.stringify(seen), confidence: 1.0 }] };
      }
    }
  };
})();`
	installTestPlugin(t, tc, pluginDir, "track-enricher", manifest, mainJS)
	pluginService := plugins.NewService(tc.db)
	require.NoError(t, pluginService.AppendToOrder(context.Background(), models.PluginHookMetadataEnricher, "test", "track-enricher"))
	require.NoError(t, tc.worker.pluginManager.LoadAll(context.Background()))

	libraryPath := t.TempDir()
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Some Book")
	var paths []string
	for i, name := range []string{"01 One.mp3", "02 Two.mp3", "03 Three.mp3"} {
		paths = append(paths, testgen.GenerateMP3(t, dir, name, testgen.MP3Options{
			Title:    name,
			Album:    "Some Book",
			Artist:   "Some Author",
			Track:    []string{"1/3", "2/3", "3/3"}[i],
			Duration: 2,
		}))
	}

	require.NoError(t, tc.runScan())

	books := tc.listBooks()
	require.Len(t, books, 1)
	require.NotNil(t, books[0].Description)
	var seen struct {
		FilePath   string    `json:"filePath"`
		TrackPaths []string  `json:"trackPaths"`
		Duration   float64   `json:"duration"`
		Sizes      []float64 `json:"sizes"`
	}
	require.NoError(t, json.Unmarshal([]byte(*books[0].Description), &seen), *books[0].Description)

	assert.Equal(t, paths[0], seen.FilePath)
	assert.Equal(t, paths, seen.TrackPaths)
	assert.InDelta(t, 6.0, seen.Duration, 0.5, "duration is the whole File's")
	require.Len(t, seen.Sizes, 3)
	for i, size := range seen.Sizes {
		assert.Positive(t, size, "Track %s must be readable", filepath.Base(paths[i]))
	}
}
