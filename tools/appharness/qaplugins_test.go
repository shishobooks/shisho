package main

import (
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shishobooks/shisho/pkg/plugins"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The QA metadata plugins load as local plugins, find a seeded Book by the
// title in its File's path, and give the fixed result for it.
func TestQAPluginsLoadAndReturnTheirFixedResults(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, writeQAPlugins(dir))
	service := plugins.NewService(testdb.New(t))
	manager := plugins.NewManager(service, dir, "")

	search := func(id, query, path string) *plugins.SearchResponse {
		t.Helper()
		rt, err := plugins.LoadPlugin(filepath.Join(dir, "local", id), "local", id)
		require.NoError(t, err)
		require.NotNil(t, rt.Manifest().Capabilities.MetadataEnricher)
		require.NoError(t, plugins.InjectHostAPIs(rt, service))
		resp, err := manager.RunMetadataSearch(t.Context(), rt, map[string]any{
			"query": query,
			"file":  map[string]any{"filePath": path},
		})
		require.NoError(t, err)
		return resp
	}

	// Found by the path, whatever the Book's title is now.
	resp := search("qa-alpha", "Renamed", "/library/The Harness Novel/book.epub")
	require.Len(t, resp.Results, 1)
	result := resp.Results[0]
	require.NotNil(t, result.Confidence)
	assert.InDelta(t, 0.95, *result.Confidence, 0.001)
	assert.Equal(t, "QA Alpha's description of The Harness Novel.", result.Description)
	assert.Equal(t, "QA Alpha Press", result.Publisher)
	require.Len(t, result.Identifiers, 1)
	assert.Equal(t, "qa_alpha", result.Identifiers[0].Type)

	// The path wins over a title the Book was given since.
	resp = search("qa-alpha", "Harness Comic", "/library/Orchard Ledger/novel.epub")
	require.Len(t, resp.Results, 1)
	require.NotNil(t, resp.Results[0].Confidence)
	assert.InDelta(t, 0.97, *resp.Results[0].Confidence, 0.001)

	// A Book the plugin has no result for isn't matched by its new title.
	assert.Empty(t, search("qa-beta", "Harness Comic", "/library/Quiet Lighthouse/audiobook.m4b").Results)

	// Only Alpha knows Quiet Lighthouse.
	assert.Empty(t, search("qa-beta", "Quiet Lighthouse", "/library/Quiet Lighthouse/audiobook.m4b").Results)
	assert.Empty(t, search("qa-alpha", "Unknown", "/library/Unknown/book.epub").Results)
}

// Every Book the QA plugins have a result for is one the QA server seeds or
// a sample file to upload.
func TestQAPluginsKnowOnlySeededBooks(t *testing.T) {
	t.Parallel()
	seeded := map[string]bool{}
	for _, f := range append(append([]Fixture{}, fixtures...), qaFixtures...) {
		seeded[f.Title] = true
	}
	for _, title := range uploadSampleTitles {
		seeded[title] = true
	}
	for _, p := range qaPlugins() {
		for title := range p.results {
			assert.True(t, seeded[title], "%s has a result for %q, which the QA server doesn't seed or offer to upload", p.name, title)
		}
	}
}

// Every sample title names a file or folder in the sample folder, so the
// list can't drift from what's written.
func TestUploadSampleTitlesAreWritten(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, writeUploadSamples(t.Context(), dir, "", 1024))
	var names []string
	require.NoError(t, filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			names = append(names, path)
		}
		return err
	}))
	all := strings.Join(names, "\n")
	for _, title := range uploadSampleTitles {
		assert.Contains(t, all, title)
	}
}
