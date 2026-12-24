package plugins

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/aliases"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stubNameResolver resolves names from a fixed table per resource, keyed by
// the lowercased name, and records each lookup.
type stubNameResolver struct {
	names   map[string]map[string]string
	failing map[string]bool
	lookups int
}

func (s *stubNameResolver) FindCanonical(_ context.Context, cfg aliases.ResourceConfig, name string, libraryID int) (int, string, error) {
	s.lookups++
	if s.failing[name] {
		return 0, "", errors.New("database is locked")
	}
	if libraryID != 7 {
		return 0, "", sql.ErrNoRows
	}
	canonical, ok := s.names[cfg.ResourceTable][strings.ToLower(name)]
	if !ok {
		return 0, "", sql.ErrNoRows
	}
	return 1, canonical, nil
}

func TestCanonicalizeSearchResultNames(t *testing.T) {
	t.Parallel()
	resolver := &stubNameResolver{
		names: map[string]map[string]string{
			"persons": {
				"james oliver rigney jr.": "Robert Jordan",
				"brandon sanderson":       "Brandon Sanderson",
				"mike kramer":             "Michael Kramer",
			},
			"series":     {"wot": "The Wheel of Time"},
			"genres":     {"sci-fi": "Science Fiction", "science fiction": "Science Fiction"},
			"tags":       {"doorstopper": "Epic"},
			"publishers": {"tor": "Tor Books"},
		},
	}
	results := []EnrichSearchResult{
		{ParsedMetadata: mediafile.ParsedMetadata{
			Authors: []mediafile.ParsedAuthor{
				{Name: "James Oliver Rigney Jr."},
				{Name: "brandon sanderson", Role: "writer"},
				{Name: "Brandon Sanderson", Role: " writer "},
				{Name: "Robert Jordan"},
				{Name: "Someone New"},
			},
			Narrators: []string{"Mike Kramer", "Michael Kramer", "Kate Reading"},
			Series:    "WoT",
			Genres:    []string{"Sci-Fi", "Science Fiction", "Fantasy"},
			Tags:      []string{"Doorstopper", " New Tag ", "New Tag"},
			Publisher: "Tor",
		}},
		{ParsedMetadata: mediafile.ParsedMetadata{Publisher: "TOR", Series: "Unknown Series"}},
	}

	require.NoError(t, canonicalizeSearchResultNames(context.Background(), resolver, 7, results))

	first := results[0]
	assert.Equal(t, []mediafile.ParsedAuthor{
		{Name: "Robert Jordan"},
		{Name: "Brandon Sanderson", Role: "writer"},
		{Name: "Someone New"},
	}, first.Authors, "an Alias becomes its entity's name, and authors that resolve to the same person and role collapse, as apply trims roles")
	assert.Equal(t, []string{"Michael Kramer", "Kate Reading"}, first.Narrators)
	assert.Equal(t, "The Wheel of Time", first.Series)
	assert.Equal(t, []string{"Science Fiction", "Fantasy"}, first.Genres)
	assert.Equal(t, []string{"Epic", "New Tag"}, first.Tags, "a name that matches nothing is trimmed, as apply trims it")
	assert.Equal(t, "Tor Books", first.Publisher)

	second := results[1]
	assert.Equal(t, "Tor Books", second.Publisher)
	assert.Equal(t, "Unknown Series", second.Series)
}

// Names that match nothing and differ only in case are one entity to the
// apply, which matches names case-insensitively, so they collapse too.
// Otherwise the apply would attach the same person twice in one role.
func TestCanonicalizeSearchResultNames_CollapsesUnmatchedCaseVariants(t *testing.T) {
	t.Parallel()
	results := []EnrichSearchResult{{ParsedMetadata: mediafile.ParsedMetadata{
		Authors:   []mediafile.ParsedAuthor{{Name: "Jane Doe", Role: "writer"}, {Name: "JANE DOE", Role: " writer "}, {Name: "jane doe", Role: "editor"}},
		Narrators: []string{"New Narrator", "new narrator"},
		Genres:    []string{"New Genre", "NEW GENRE", "Other"},
		Tags:      []string{"Émile", "émile"},
	}}}

	require.NoError(t, canonicalizeSearchResultNames(context.Background(), &stubNameResolver{}, 7, results))

	md := results[0].ParsedMetadata
	assert.Equal(t, []mediafile.ParsedAuthor{{Name: "Jane Doe", Role: "writer"}, {Name: "jane doe", Role: "editor"}}, md.Authors)
	assert.Equal(t, []string{"New Narrator"}, md.Narrators)
	assert.Equal(t, []string{"New Genre", "Other"}, md.Genres)
	assert.Equal(t, []string{"Émile", "émile"}, md.Tags, "case folding is ASCII only, as SQLite's NOCASE is")
}

func TestCanonicalizeSearchResultNames_LooksUpEachNameOnce(t *testing.T) {
	t.Parallel()
	resolver := &stubNameResolver{names: map[string]map[string]string{"publishers": {"tor": "Tor Books"}}}
	results := []EnrichSearchResult{
		{ParsedMetadata: mediafile.ParsedMetadata{Publisher: "Tor", Genres: []string{"Fantasy"}}},
		{ParsedMetadata: mediafile.ParsedMetadata{Publisher: "Tor", Genres: []string{"Fantasy"}}},
	}

	require.NoError(t, canonicalizeSearchResultNames(context.Background(), resolver, 7, results))

	require.Equal(t, "Tor Books", results[1].Publisher)
	assert.Equal(t, 2, resolver.lookups, "one lookup per resource and name across all results")
}

func TestCanonicalizeSearchResultNames_ScopedToLibrary(t *testing.T) {
	t.Parallel()
	resolver := &stubNameResolver{names: map[string]map[string]string{"publishers": {"tor": "Tor Books"}}}
	results := []EnrichSearchResult{{ParsedMetadata: mediafile.ParsedMetadata{Publisher: "Tor"}}}

	require.NoError(t, canonicalizeSearchResultNames(context.Background(), resolver, 8, results))

	assert.Equal(t, "Tor", results[0].Publisher)
}

// A failed lookup fails the search: showing the plugin's names would bring
// back the changes the apply wouldn't make.
func TestCanonicalizeSearchResultNames_LookupFailureFailsTheSearch(t *testing.T) {
	t.Parallel()
	resolver := &stubNameResolver{failing: map[string]bool{"Kate Reading": true}}
	results := []EnrichSearchResult{{ParsedMetadata: mediafile.ParsedMetadata{Narrators: []string{"Kate Reading"}}}}

	err := canonicalizeSearchResultNames(context.Background(), resolver, 7, results)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "database is locked")
}

// Identifiers come back in the form a Scan or an apply stores them, so the
// review form compares like with like: a File holding exactly what a Scan
// stored from a result shows no identifier change.
func TestCanonicalizeSearchResultIdentifiers(t *testing.T) {
	t.Parallel()
	results := []EnrichSearchResult{
		{ParsedMetadata: mediafile.ParsedMetadata{Identifiers: []mediafile.ParsedIdentifier{
			{Type: " isbn_13 ", Value: "978-0-316-76948-8"},
			{Type: "asin", Value: "b01abc1234"},
			{Type: "uuid", Value: "urn:uuid:2D049387-8F5A-4C3E-9B1A-6F2E1D0C9A7B"},
			{Type: "goodreads", Value: " 12345 "},
		}}},
		{ParsedMetadata: mediafile.ParsedMetadata{}},
	}

	canonicalizeSearchResultIdentifiers(results)

	assert.Equal(t, []mediafile.ParsedIdentifier{
		{Type: "isbn_13", Value: "9780316769488"},
		{Type: "asin", Value: "B01ABC1234"},
		{Type: "uuid", Value: "2d049387-8f5a-4c3e-9b1a-6f2e1d0c9a7b"},
		{Type: "goodreads", Value: "12345"},
	}, results[0].Identifiers)
	assert.Empty(t, results[1].Identifiers)
}
