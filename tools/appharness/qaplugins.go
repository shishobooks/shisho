package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pkg/errors"
)

// qaPlugin is a metadata plugin the QA server puts in its local plugins
// folder, so Scan for Local Plugins finds it. Its results are fixed, by
// seeded Book, and it makes no network calls, so the Scan and Identify
// rules can be checked by hand without depending on what a real service
// returns that day. It logs each search, so a job log shows which plugin
// ran on which File.
type qaPlugin struct {
	id   string
	name string
	// identifierType is the identifier type it registers and returns.
	identifierType string
	// results are what it finds for each seeded Book, by title.
	results map[string]qaResult
}

// qaResult is one search result, in the shape a plugin returns.
type qaResult struct {
	Subtitle    string         `json:"subtitle,omitempty"`
	Description string         `json:"description,omitempty"`
	Publisher   string         `json:"publisher,omitempty"`
	Genres      []string       `json:"genres,omitempty"`
	Tags        []string       `json:"tags,omitempty"`
	Identifiers []qaIdentifier `json:"identifiers,omitempty"`
	Confidence  float64        `json:"confidence"`
}

type qaIdentifier struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

// qaFull is a result with every field the QA plugins declare, each value
// naming the plugin, so it's plain where a value came from.
func qaFull(p qaPlugin, title string, confidence float64) qaResult {
	return qaResult{
		Subtitle:    p.name + " edition",
		Description: fmt.Sprintf("%s's description of %s.", p.name, title),
		Publisher:   p.name + " Press",
		Genres:      []string{p.name + " genre"},
		Tags:        []string{p.name},
		Identifiers: []qaIdentifier{{Type: p.identifierType, Value: strings.ToUpper(strings.ReplaceAll(p.name+" "+title, " ", "-"))}},
		Confidence:  confidence,
	}
}

// qaPlugins are the two QA metadata plugins. Below the server's default
// threshold of 85%, a result isn't applied by a Scan. Across the seeded
// Books, their results cover:
//
//   - each scoring higher than the other: The Harness Novel (Alpha) and
//     Harness Picture Book (Beta)
//   - a tie: Harness Comic
//   - both below the threshold: Harness Manual
//   - only one finding anything: Quiet Lighthouse (Alpha)
//   - a result with blanks the file fills in: Alpha's for Orchard Ledger,
//     which has no description or publisher, while the file and Beta have
//     both
//   - a result without an identifier the File has: Beta's for Paper
//     Compass, which lacks the File's ISBN
//
// For the sample files to upload (uploadSampleTitles), they cover the same
// cases, so uploads can be filled in both ways: The Salt Road (Alpha high,
// Beta low), Lanterns at Low Tide (both below the threshold), The Quiet
// Orchard, whose EPUB and PDF are one Book, and The Tide Atlas (Beta
// higher), Glass Harbor, an EPUB and an audiobook of one title, and A Field
// Guide to Fog and Low Fog (Beta only).
//
// Other Books get no result from either.
func qaPlugins() []qaPlugin {
	alpha := qaPlugin{id: "qa-alpha", name: "QA Alpha", identifierType: "qa_alpha"}
	beta := qaPlugin{id: "qa-beta", name: "QA Beta", identifierType: "qa_beta"}
	alpha.results = map[string]qaResult{
		"The Harness Novel":    qaFull(alpha, "The Harness Novel", 0.95),
		"Harness Picture Book": qaFull(alpha, "Harness Picture Book", 0.88),
		"Harness Comic":        qaFull(alpha, "Harness Comic", 0.90),
		"Harness Manual":       qaFull(alpha, "Harness Manual", 0.60),
		"Quiet Lighthouse":     qaFull(alpha, "Quiet Lighthouse", 0.92),
		"Orchard Ledger": {
			Subtitle:   alpha.name + " edition",
			Tags:       []string{alpha.name},
			Confidence: 0.97,
		},
		"Paper Compass": qaFull(alpha, "Paper Compass", 0.86),

		"The Salt Road":        qaFull(alpha, "The Salt Road", 0.95),
		"Lanterns at Low Tide": qaFull(alpha, "Lanterns at Low Tide", 0.62),
		"The Quiet Orchard":    qaFull(alpha, "The Quiet Orchard", 0.88),
		"The Tide Atlas":       qaFull(alpha, "The Tide Atlas", 0.80),
		"Starling Vol. 1":      qaFull(alpha, "Starling Vol. 1", 0.91),
		"Glass Harbor":         qaFull(alpha, "Glass Harbor", 0.93),
	}
	beta.results = map[string]qaResult{
		"The Harness Novel":    qaFull(beta, "The Harness Novel", 0.88),
		"Harness Picture Book": qaFull(beta, "Harness Picture Book", 0.96),
		"Harness Comic":        qaFull(beta, "Harness Comic", 0.90),
		"Harness Manual":       qaFull(beta, "Harness Manual", 0.55),
		"Orchard Ledger":       qaFull(beta, "Orchard Ledger", 0.90),
		"Paper Compass":        qaFull(beta, "Paper Compass", 0.95),

		"The Salt Road":        qaFull(beta, "The Salt Road", 0.70),
		"Lanterns at Low Tide": qaFull(beta, "Lanterns at Low Tide", 0.58),
		"A Field Guide to Fog": qaFull(beta, "A Field Guide to Fog", 0.91),
		"The Quiet Orchard":    qaFull(beta, "The Quiet Orchard", 0.93),
		"The Tide Atlas":       qaFull(beta, "The Tide Atlas", 0.86),
		"Starling Vol. 2":      qaFull(beta, "Starling Vol. 2", 0.76),
		"Low Fog":              qaFull(beta, "Low Fog", 0.89),
	}
	return []qaPlugin{alpha, beta}
}

// qaPluginMainJS finds a seeded Book by its title in the File's path, then
// in the search query (SEEDED is every seeded title, RESULTS this plugin's), since a plugin or a person may have changed the
// Book's title, and returns its fixed result. Each search is logged with the
// File's path, so the job log shows which File each plugin ran on.
const qaPluginMainJS = `var SEEDED = %s;
var RESULTS = %s;

function seededTitle(text) {
  for (var i = 0; i < SEEDED.length; i++) {
    if (text.indexOf(SEEDED[i]) !== -1) return SEEDED[i];
  }
  return null;
}

var plugin = (function () {
  return {
    metadataEnricher: {
      search: function (ctx) {
        var path = (ctx.file && ctx.file.filePath) || "";
        var title = seededTitle(path) || seededTitle(ctx.query || "");
        var searched = "searched for " + ctx.query + " (" + path + ")";
        if (title === null || !RESULTS.hasOwnProperty(title)) {
          shisho.log.info(searched + ": found nothing");
          return { results: [] };
        }
        var result = RESULTS[title];
        shisho.log.info(searched + ": found " + title + " at " + Math.round(result.confidence * 100) + "%%");
        return { results: [result] };
      },
    },
  };
})();
`

// writeQAPlugins writes the QA metadata plugins into pluginDir's local
// scope.
func writeQAPlugins(pluginDir string) error {
	// Every seeded and sample title, so a Book a plugin has no result for is
	// still recognized by its path rather than matched by a title it was
	// given.
	var titles []string
	for _, f := range slices.Concat(fixtures, annexFixtures, qaFixtures) {
		titles = append(titles, f.Title)
	}
	titles = append(titles, uploadSampleTitles...)
	seeded, err := json.Marshal(titles)
	if err != nil {
		return errors.WithStack(err)
	}
	for _, p := range qaPlugins() {
		dir := filepath.Join(pluginDir, "local", p.id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return errors.WithStack(err)
		}
		manifest, err := json.MarshalIndent(map[string]any{
			"manifestVersion": 1,
			"id":              p.id,
			"name":            p.name,
			"version":         "1.0.0",
			"description":     "A test metadata plugin with fixed results for the seeded books, for QA. It makes no network calls.",
			"capabilities": map[string]any{
				"metadataEnricher": map[string]any{
					"description": "Returns fixed results for the seeded books",
					"fields":      []string{"subtitle", "description", "publisher", "genres", "tags", "identifiers"},
				},
				"identifierTypes": []map[string]string{{"id": p.identifierType, "name": p.name}},
			},
		}, "", "  ")
		if err != nil {
			return errors.WithStack(err)
		}
		results, err := json.MarshalIndent(p.results, "", "  ")
		if err != nil {
			return errors.WithStack(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "manifest.json"), manifest, 0o600); err != nil {
			return errors.WithStack(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "main.js"), []byte(fmt.Sprintf(qaPluginMainJS, seeded, results)), 0o600); err != nil {
			return errors.WithStack(err)
		}
	}
	return nil
}

// qaConverterID is the input converter the QA server puts in its local
// plugins folder: the qa-wrap test converter, which wraps a .qaw text file
// into an EPUB named after it. Its output replaces its source, so its
// Delete originals setting can be turned on and off by hand.
const qaConverterID = "qa-wrap"

// writeQAConverter writes the QA converter into pluginDir's local scope,
// from the worker's test plugin in the repository at root.
func writeQAConverter(root, pluginDir string) error {
	mainJS, err := os.ReadFile(filepath.Join(root, "pkg", "worker", "testdata", "plugins", qaConverterID, "main.js"))
	if err != nil {
		return errors.WithStack(err)
	}
	manifest, err := json.MarshalIndent(map[string]any{
		"manifestVersion": 1,
		"id":              qaConverterID,
		"name":            "QA Wrap",
		"version":         "1.0.0",
		"description":     "A test converter for QA: it wraps a .qaw text file into an EPUB named after it.",
		"capabilities": map[string]any{
			"inputConverter": map[string]any{
				"description":    "Wraps .qaw text files into EPUBs",
				"sourceTypes":    []string{"qaw"},
				"targetTypes":    []string{"epub"},
				"replacesSource": true,
			},
		},
	}, "", "  ")
	if err != nil {
		return errors.WithStack(err)
	}
	dir := filepath.Join(pluginDir, "local", qaConverterID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return errors.WithStack(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), manifest, 0o600); err != nil {
		return errors.WithStack(err)
	}
	return errors.WithStack(os.WriteFile(filepath.Join(dir, "main.js"), mainJS, 0o600))
}

// printQAPlugins says where the QA metadata plugins and the QA converter
// are and how to turn them on.
func printQAPlugins() {
	var names []string
	for _, p := range qaPlugins() {
		names = append(names, p.name)
	}
	fmt.Printf("Metadata: %s, local metadata plugins with fixed results that log each search.\n"+
		"          Turn them on in Administration > Plugins: Scan for Local Plugins, then open each and turn on Enabled.\n"+
		"Convert:  QA Wrap, a local converter that wraps .qaw files into EPUBs, turned on the same way.\n"+
		"          Its \"Delete originals after converting\" setting decides whether the .qaw is kept as a supplement.\n",
		strings.Join(names, " and "))
}
