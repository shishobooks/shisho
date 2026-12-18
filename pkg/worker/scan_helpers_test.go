package worker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/sidecar"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestShouldUpdateScalar(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name           string
		newValue       string
		existingValue  string
		newSource      string
		existingSource string
		forceRefresh   bool
		want           bool
	}{
		{
			name:           "higher priority source with value updates",
			newValue:       "New Title",
			existingValue:  "Old Title",
			newSource:      models.DataSourceFileMetadata,
			existingSource: models.DataSourceEPUBMetadata,
			forceRefresh:   false,
			want:           true,
		},
		{
			name:           "higher priority source with empty value does not update",
			newValue:       "",
			existingValue:  "Old Title",
			newSource:      models.DataSourceFileMetadata,
			existingSource: models.DataSourceEPUBMetadata,
			forceRefresh:   false,
			want:           false,
		},
		{
			name:           "higher priority source with same value does not update",
			newValue:       "Same Title",
			existingValue:  "Same Title",
			newSource:      models.DataSourceFileMetadata,
			existingSource: models.DataSourceEPUBMetadata,
			forceRefresh:   false,
			want:           false,
		},
		{
			name:           "same priority with different value updates",
			newValue:       "New Title",
			existingValue:  "Old Title",
			newSource:      models.DataSourceEPUBMetadata,
			existingSource: models.DataSourceEPUBMetadata,
			forceRefresh:   false,
			want:           true,
		},
		{
			name:           "same priority with same value does not update",
			newValue:       "Same Title",
			existingValue:  "Same Title",
			newSource:      models.DataSourceEPUBMetadata,
			existingSource: models.DataSourceEPUBMetadata,
			forceRefresh:   false,
			want:           false,
		},
		{
			name:           "same priority with empty new value does not update",
			newValue:       "",
			existingValue:  "Old Title",
			newSource:      models.DataSourceEPUBMetadata,
			existingSource: models.DataSourceEPUBMetadata,
			forceRefresh:   false,
			want:           false,
		},
		{
			name:           "lower priority source never updates",
			newValue:       "New Title",
			existingValue:  "Old Title",
			newSource:      models.DataSourceFilepath,
			existingSource: models.DataSourceEPUBMetadata,
			forceRefresh:   false,
			want:           false,
		},
		{
			name:           "manual source is never overwritten",
			newValue:       "New Title",
			existingValue:  "Manual Title",
			newSource:      models.DataSourceFileMetadata,
			existingSource: models.DataSourceManual,
			forceRefresh:   false,
			want:           false,
		},
		{
			name:           "plugin-specific source cannot overwrite manual identify edit",
			newValue:       "Plugin Title",
			existingValue:  "Edited Identify Name",
			newSource:      models.PluginDataSource("test", "enricher"),
			existingSource: models.DataSourceManual,
			forceRefresh:   false,
			want:           false,
		},
		{
			name:           "embedded metadata cannot overwrite accepted plugin identify name",
			newValue:       "Embedded Title",
			existingValue:  "Accepted Identify Name",
			newSource:      models.DataSourceEPUBMetadata,
			existingSource: models.PluginDataSource("test", "enricher"),
			forceRefresh:   false,
			want:           false,
		},
		{
			name:           "empty existing source treated as filepath priority",
			newValue:       "New Title",
			existingValue:  "Old Title",
			newSource:      models.DataSourceEPUBMetadata,
			existingSource: "",
			forceRefresh:   false,
			want:           true,
		},
		{
			name:           "forceRefresh updates even with lower priority source",
			newValue:       "New Title",
			existingValue:  "Manual Title",
			newSource:      models.DataSourceFilepath,
			existingSource: models.DataSourceManual,
			forceRefresh:   true,
			want:           true,
		},
		{
			name:           "forceRefresh still skips empty new value",
			newValue:       "",
			existingValue:  "Manual Title",
			newSource:      models.DataSourceFilepath,
			existingSource: models.DataSourceManual,
			forceRefresh:   true,
			want:           false,
		},
		{
			name:           "forceRefresh updates source when value matches but source differs",
			newValue:       "Same Title",
			existingValue:  "Same Title",
			newSource:      models.DataSourceEPUBMetadata,
			existingSource: models.DataSourcePlugin,
			forceRefresh:   true,
			want:           true,
		},
		{
			name:           "forceRefresh skips when both value and source match",
			newValue:       "Same Title",
			existingValue:  "Same Title",
			newSource:      models.DataSourceEPUBMetadata,
			existingSource: models.DataSourceEPUBMetadata,
			forceRefresh:   true,
			want:           false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := shouldUpdateScalar(tt.newValue, tt.existingValue, tt.newSource, tt.existingSource, scanRules{forceRefresh: tt.forceRefresh})
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestShouldUpdateRelationship(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name           string
		newItems       []string
		existingItems  []string
		newSource      string
		existingSource string
		forceRefresh   bool
		want           bool
	}{
		{
			name:           "higher priority source with items updates",
			newItems:       []string{"Author A"},
			existingItems:  []string{"Author B"},
			newSource:      models.DataSourceFileMetadata,
			existingSource: models.DataSourceEPUBMetadata,
			forceRefresh:   false,
			want:           true,
		},
		{
			name:           "higher priority source with empty items does not update",
			newItems:       []string{},
			existingItems:  []string{"Author B"},
			newSource:      models.DataSourceFileMetadata,
			existingSource: models.DataSourceEPUBMetadata,
			forceRefresh:   false,
			want:           false,
		},
		{
			name:           "higher priority source with same items does not update",
			newItems:       []string{"Author A"},
			existingItems:  []string{"Author A"},
			newSource:      models.DataSourceFileMetadata,
			existingSource: models.DataSourceEPUBMetadata,
			forceRefresh:   false,
			want:           false,
		},
		{
			name:           "same priority with different items updates",
			newItems:       []string{"Author A", "Author B"},
			existingItems:  []string{"Author C"},
			newSource:      models.DataSourceEPUBMetadata,
			existingSource: models.DataSourceEPUBMetadata,
			forceRefresh:   false,
			want:           true,
		},
		{
			name:           "same priority with same items does not update",
			newItems:       []string{"Author A", "Author B"},
			existingItems:  []string{"Author A", "Author B"},
			newSource:      models.DataSourceEPUBMetadata,
			existingSource: models.DataSourceEPUBMetadata,
			forceRefresh:   false,
			want:           false,
		},
		{
			name:           "same priority with same items different order updates",
			newItems:       []string{"Author B", "Author A"},
			existingItems:  []string{"Author A", "Author B"},
			newSource:      models.DataSourceEPUBMetadata,
			existingSource: models.DataSourceEPUBMetadata,
			forceRefresh:   false,
			want:           true,
		},
		{
			name:           "same priority with empty new items does not update",
			newItems:       []string{},
			existingItems:  []string{"Author A"},
			newSource:      models.DataSourceEPUBMetadata,
			existingSource: models.DataSourceEPUBMetadata,
			forceRefresh:   false,
			want:           false,
		},
		{
			name:           "lower priority source never updates",
			newItems:       []string{"Author A"},
			existingItems:  []string{"Author B"},
			newSource:      models.DataSourceFilepath,
			existingSource: models.DataSourceEPUBMetadata,
			forceRefresh:   false,
			want:           false,
		},
		{
			name:           "manual source is never overwritten",
			newItems:       []string{"Author A"},
			existingItems:  []string{"Manual Author"},
			newSource:      models.DataSourceFileMetadata,
			existingSource: models.DataSourceManual,
			forceRefresh:   false,
			want:           false,
		},
		{
			name:           "empty existing source treated as filepath priority",
			newItems:       []string{"Author A"},
			existingItems:  []string{"Author B"},
			newSource:      models.DataSourceEPUBMetadata,
			existingSource: "",
			forceRefresh:   false,
			want:           true,
		},
		{
			name:           "nil existing items with new items updates",
			newItems:       []string{"Author A"},
			existingItems:  nil,
			newSource:      models.DataSourceEPUBMetadata,
			existingSource: models.DataSourceFilepath,
			forceRefresh:   false,
			want:           true,
		},
		{
			name:           "forceRefresh updates even with lower priority source",
			newItems:       []string{"New Author"},
			existingItems:  []string{"Manual Author"},
			newSource:      models.DataSourceFilepath,
			existingSource: models.DataSourceManual,
			forceRefresh:   true,
			want:           true,
		},
		{
			name:           "forceRefresh still skips empty new items",
			newItems:       []string{},
			existingItems:  []string{"Manual Author"},
			newSource:      models.DataSourceFilepath,
			existingSource: models.DataSourceManual,
			forceRefresh:   true,
			want:           false,
		},
		{
			name:           "forceRefresh updates source when items match but source differs",
			newItems:       []string{"Same Author"},
			existingItems:  []string{"Same Author"},
			newSource:      models.DataSourceEPUBMetadata,
			existingSource: models.DataSourcePlugin,
			forceRefresh:   true,
			want:           true,
		},
		{
			name:           "forceRefresh skips when both items and source match",
			newItems:       []string{"Same Author"},
			existingItems:  []string{"Same Author"},
			newSource:      models.DataSourceEPUBMetadata,
			existingSource: models.DataSourceEPUBMetadata,
			forceRefresh:   true,
			want:           false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := shouldUpdateRelationship(tt.newItems, tt.existingItems, tt.newSource, tt.existingSource, scanRules{forceRefresh: tt.forceRefresh})
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestGenerateCBZFileName(t *testing.T) {
	t.Parallel()
	floatPtr := func(f float64) *float64 { return &f }

	tests := []struct {
		name     string
		metadata *mediafile.ParsedMetadata
		filename string
		want     string
	}{
		{
			name: "title from metadata is preferred over series+number",
			metadata: &mediafile.ParsedMetadata{
				Title:        "My Awesome Comic",
				Series:       "Some Series",
				SeriesNumber: floatPtr(1),
			},
			filename: "[Author] Some Series v1.cbz",
			want:     "My Awesome Comic",
		},
		{
			name: "series+number used when title is empty",
			metadata: &mediafile.ParsedMetadata{
				Title:        "",
				Series:       "Demon Slayer",
				SeriesNumber: floatPtr(1),
			},
			filename: "[Koyoharu Gotouge] Demon Slayer v1.cbz",
			want:     "Demon Slayer v1",
		},
		{
			name: "series+number used when title looks like filename with brackets",
			metadata: &mediafile.ParsedMetadata{
				Title:        "[Author] Comic Title v1",
				Series:       "Comic Title",
				SeriesNumber: floatPtr(1),
			},
			filename: "[Author] Comic Title v1.cbz",
			want:     "Comic Title v1",
		},
		{
			name: "series range used when title is empty",
			metadata: &mediafile.ParsedMetadata{
				Series:           "Demon Slayer",
				SeriesNumber:     floatPtr(5),
				SeriesNumberEnd:  floatPtr(8),
				SeriesNumberUnit: workerStringPtr(models.SeriesNumberUnitChapter),
			},
			filename: "Demon Slayer.cbz",
			want:     "Demon Slayer c5-8",
		},
		{
			name: "series only when no number",
			metadata: &mediafile.ParsedMetadata{
				Title:        "",
				Series:       "One Piece",
				SeriesNumber: nil,
			},
			filename: "[Oda] One Piece.cbz",
			want:     "One Piece",
		},
		{
			name: "decimal series number preserved",
			metadata: &mediafile.ParsedMetadata{
				Title:        "",
				Series:       "Naruto",
				SeriesNumber: floatPtr(1.5),
			},
			filename: "[Kishimoto] Naruto v1.5.cbz",
			want:     "Naruto v1.5",
		},
		{
			name: "parse from filename when no metadata",
			metadata: &mediafile.ParsedMetadata{
				Title:        "",
				Series:       "",
				SeriesNumber: nil,
			},
			filename: "[Author Name] Comic Title v1.cbz",
			want:     "Comic Title v1",
		},
		{
			name: "parse from filename with multiple bracket sections",
			metadata: &mediafile.ParsedMetadata{
				Title:        "",
				Series:       "",
				SeriesNumber: nil,
			},
			filename: "[Author] [Publisher] Comic Title.cbz",
			want:     "Comic Title",
		},
		{
			name: "whitespace-only title falls through to series",
			metadata: &mediafile.ParsedMetadata{
				Title:        "   ",
				Series:       "My Series",
				SeriesNumber: floatPtr(5),
			},
			filename: "whatever.cbz",
			want:     "My Series v5",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := generateCBZFileName(tt.metadata, tt.filename)
			assert.Equal(t, tt.want, got)
		})
	}
}

func workerStringPtr(value string) *string { return &value }

func TestCleanCBZFilename(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		filename string
		want     string
	}{
		{
			name:     "removes author brackets and extension",
			filename: "[Author Name] Comic Title v1.cbz",
			want:     "Comic Title v1",
		},
		{
			name:     "removes multiple bracket sections",
			filename: "[Author] [Publisher] [Year] Comic Title.cbz",
			want:     "Comic Title",
		},
		{
			name:     "handles no brackets",
			filename: "Comic Title v1.cbz",
			want:     "Comic Title v1",
		},
		{
			name:     "collapses multiple spaces",
			filename: "[Author]   Comic   Title.cbz",
			want:     "Comic Title",
		},
		{
			name:     "removes parenthesized metadata after volume",
			filename: "Comic Title v02 (2020) (Digital) (group).cbz",
			want:     "Comic Title v2",
		},
		{
			name:     "removes parenthesized metadata with brackets",
			filename: "[Author] Comic Title v01 (2023) (Digital).cbz",
			want:     "Comic Title v1",
		},
		{
			name:     "removes parenthesized metadata without volume",
			filename: "Comic Title (2020) (Digital).cbz",
			want:     "Comic Title",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := cleanCBZFilename(tt.filename)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestShouldApplySidecarScalar(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name           string
		newValue       string
		existingValue  string
		existingSource string
		forceRefresh   bool
		want           bool
	}{
		{
			name:           "sidecar overrides lower priority filepath source",
			newValue:       "Sidecar Title",
			existingValue:  "Filepath Title",
			existingSource: models.DataSourceFilepath,
			forceRefresh:   false,
			want:           true,
		},
		{
			name:           "sidecar overrides lower priority file_metadata",
			newValue:       "Sidecar Title",
			existingValue:  "Other Sidecar Title",
			existingSource: models.DataSourceFileMetadata,
			forceRefresh:   false,
			want:           true,
		},
		{
			name:           "sidecar overrides lower priority epub_metadata",
			newValue:       "Sidecar Title",
			existingValue:  "EPUB Title",
			existingSource: models.DataSourceEPUBMetadata,
			forceRefresh:   false,
			want:           true,
		},
		{
			name:           "sidecar does not override higher priority manual",
			newValue:       "Sidecar Title",
			existingValue:  "Manual Title",
			existingSource: models.DataSourceManual,
			forceRefresh:   false,
			want:           false,
		},
		{
			name:           "sidecar skips empty value",
			newValue:       "",
			existingValue:  "Existing Title",
			existingSource: models.DataSourceFilepath,
			forceRefresh:   false,
			want:           false,
		},
		{
			name:           "sidecar skips same value",
			newValue:       "Same Title",
			existingValue:  "Same Title",
			existingSource: models.DataSourceFilepath,
			forceRefresh:   false,
			want:           false,
		},
		{
			name:           "forceRefresh skips sidecar entirely",
			newValue:       "Sidecar Title",
			existingValue:  "Filepath Title",
			existingSource: models.DataSourceFilepath,
			forceRefresh:   true,
			want:           false,
		},
		{
			name:           "forceRefresh skips sidecar even for lower priority source",
			newValue:       "Sidecar Title",
			existingValue:  "EPUB Title",
			existingSource: models.DataSourceEPUBMetadata,
			forceRefresh:   true,
			want:           false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := shouldApplySidecarScalar(tt.newValue, tt.existingValue, tt.existingSource, tt.forceRefresh)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestShouldUpdateParsedSeries_NumberGroupUsesSourcePriority(t *testing.T) {
	t.Parallel()

	existing := []*models.BookSeries{{
		Series:          &models.Series{Name: "Saga"},
		SeriesNumber:    seriesFloatPtr(1),
		SeriesNumberEnd: seriesFloatPtr(3),
	}}
	pluginRange := &mediafile.ParsedMetadata{
		Series: "Saga", SeriesNumber: seriesFloatPtr(2), SeriesNumberEnd: seriesFloatPtr(4),
		DataSource: models.DataSourcePlugin,
	}
	fileSingle := &mediafile.ParsedMetadata{
		Series: "Saga", SeriesNumber: seriesFloatPtr(1), DataSource: models.DataSourceFileMetadata,
	}
	malformed := &mediafile.ParsedMetadata{
		Series: "Saga", SeriesNumber: seriesFloatPtr(4), SeriesNumberEnd: seriesFloatPtr(2),
		DataSource: models.DataSourcePlugin,
	}

	assert.True(t, shouldUpdateParsedSeries(pluginRange, existing, models.DataSourceFileMetadata, scanRules{forceRefresh: false}))
	assert.False(t, shouldUpdateParsedSeries(fileSingle, existing, models.DataSourceManual, scanRules{forceRefresh: false}))
	assert.False(t, shouldUpdateParsedSeries(malformed, existing, models.DataSourceFileMetadata, scanRules{forceRefresh: true}))
}

func TestShouldApplySeriesSidecar_NumberGroupChanges(t *testing.T) {
	t.Parallel()

	unit := models.SeriesNumberUnitVolume
	existing := []*models.BookSeries{{
		Series:           &models.Series{Name: "Saga"},
		SeriesNumber:     seriesFloatPtr(1),
		SeriesNumberUnit: &unit,
	}}
	incoming := []sidecar.SeriesMetadata{{
		Name:      "Saga",
		Number:    seriesFloatPtr(1),
		NumberEnd: seriesFloatPtr(3),
		Unit:      &unit,
	}}

	assert.True(t, shouldApplySeriesSidecar(incoming, existing, models.DataSourceFileMetadata, false))
	assert.False(t, shouldApplySeriesSidecar(incoming, existing, models.DataSourceManual, false))
	assert.False(t, shouldApplySeriesSidecar(incoming, existing, models.DataSourceFileMetadata, true))
}

func TestShouldApplySeriesSidecar_RejectsMalformedNumberGroup(t *testing.T) {
	t.Parallel()

	existing := []*models.BookSeries{{
		Series:          &models.Series{Name: "Saga"},
		SeriesNumber:    seriesFloatPtr(1),
		SeriesNumberEnd: seriesFloatPtr(3),
	}}
	incoming := []sidecar.SeriesMetadata{{
		Name:      "Saga",
		Number:    seriesFloatPtr(4),
		NumberEnd: seriesFloatPtr(2),
	}}

	assert.False(t, shouldApplySeriesSidecar(incoming, existing, models.DataSourceFileMetadata, false))
}

func TestApplySeriesNumberUnit_RequiresMatchingSource(t *testing.T) {
	t.Parallel()

	metadata := &mediafile.ParsedMetadata{
		SeriesNumber: seriesFloatPtr(1),
		DataSource:   models.DataSourcePlugin,
	}

	applySeriesNumberUnit(metadata, models.SeriesNumberUnitVolume, models.DataSourceFilepath)
	assert.Nil(t, metadata.SeriesNumberUnit)

	applySeriesNumberUnit(metadata, models.SeriesNumberUnitVolume, models.DataSourcePlugin)
	require.NotNil(t, metadata.SeriesNumberUnit)
	assert.Equal(t, models.SeriesNumberUnitVolume, *metadata.SeriesNumberUnit)
}

func seriesFloatPtr(value float64) *float64 { return &value }

func TestShouldApplySidecarRelationship(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name           string
		newItems       []string
		existingItems  []string
		existingSource string
		forceRefresh   bool
		want           bool
	}{
		{
			name:           "sidecar overrides lower priority filepath source",
			newItems:       []string{"Sidecar Author"},
			existingItems:  []string{"Filepath Author"},
			existingSource: models.DataSourceFilepath,
			forceRefresh:   false,
			want:           true,
		},
		{
			name:           "sidecar overrides lower priority file_metadata",
			newItems:       []string{"Sidecar Author"},
			existingItems:  []string{"Other Sidecar Author"},
			existingSource: models.DataSourceFileMetadata,
			forceRefresh:   false,
			want:           true,
		},
		{
			name:           "sidecar overrides lower priority epub_metadata",
			newItems:       []string{"Sidecar Author"},
			existingItems:  []string{"EPUB Author"},
			existingSource: models.DataSourceEPUBMetadata,
			forceRefresh:   false,
			want:           true,
		},
		{
			name:           "sidecar does not override higher priority manual",
			newItems:       []string{"Sidecar Author"},
			existingItems:  []string{"Manual Author"},
			existingSource: models.DataSourceManual,
			forceRefresh:   false,
			want:           false,
		},
		{
			name:           "sidecar skips empty items",
			newItems:       []string{},
			existingItems:  []string{"Existing Author"},
			existingSource: models.DataSourceFilepath,
			forceRefresh:   false,
			want:           false,
		},
		{
			name:           "sidecar skips same items",
			newItems:       []string{"Same Author"},
			existingItems:  []string{"Same Author"},
			existingSource: models.DataSourceFilepath,
			forceRefresh:   false,
			want:           false,
		},
		{
			name:           "forceRefresh skips sidecar entirely",
			newItems:       []string{"Sidecar Author"},
			existingItems:  []string{"Filepath Author"},
			existingSource: models.DataSourceFilepath,
			forceRefresh:   true,
			want:           false,
		},
		{
			name:           "forceRefresh skips sidecar even for lower priority source",
			newItems:       []string{"Sidecar Author"},
			existingItems:  []string{"EPUB Author"},
			existingSource: models.DataSourceEPUBMetadata,
			forceRefresh:   true,
			want:           false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := shouldApplySidecarRelationship(tt.newItems, tt.existingItems, tt.existingSource, tt.forceRefresh)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestLooksLikePDFSupplement(t *testing.T) {
	t.Parallel()

	defaultNames := []string{
		"supplement", "supplemental", "bonus", "bonus material", "bonus content",
		"companion", "notes", "liner notes", "errata", "booklet", "digital booklet",
		"appendix", "map", "maps", "insert", "guide", "reference",
		"cheat sheet", "cheatsheet", "cribsheet", "pamphlet", "extras",
	}

	tests := []struct {
		name     string
		filename string
		names    []string
		want     bool
	}{
		{name: "exact match lowercase", filename: "supplement.pdf", names: defaultNames, want: true},
		{name: "exact match uppercase ext", filename: "Supplement.PDF", names: defaultNames, want: true},
		{name: "all caps basename", filename: "BONUS MATERIAL.pdf", names: defaultNames, want: true},
		{name: "trims surrounding whitespace", filename: "  supplement  .pdf", names: defaultNames, want: true},
		{name: "multi-word entry matches", filename: "liner notes.pdf", names: defaultNames, want: true},
		{name: "non-pdf extension does not match", filename: "supplement.txt", names: defaultNames, want: false},
		{name: "substring does not match", filename: "my book - supplement.pdf", names: defaultNames, want: false},
		{name: "unrelated name does not match", filename: "Companion Guide.pdf", names: defaultNames, want: false},
		{name: "empty names list disables matching", filename: "supplement.pdf", names: []string{}, want: false},
		{name: "nil names list disables matching", filename: "supplement.pdf", names: nil, want: false},
		{name: "custom list overrides default", filename: "extra.pdf", names: []string{"extra"}, want: true},
		{name: "no extension does not match", filename: "supplement", names: defaultNames, want: false},
		{name: "trims whitespace in names list entry", filename: "supplement.pdf", names: []string{"  supplement  "}, want: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := looksLikePDFSupplement(tt.filename, tt.names)
			assert.Equal(t, tt.want, got)
		})
	}
}

// TestIdentifierDiff_StableAcrossRescans locks in the fix for a regression
// where each rescan of a book with hyphenated/prefixed/mixed-case identifiers
// would thrash delete+insert because the stored (normalized) value and the
// parser-emitted (raw) value built different diff keys. This test drives the
// exact helpers that pkg/worker/scan_unified.go now calls (fileIdentifierKeys
// and parsedIdentifierKeys) — so reverting the scanner to inline
// "id.Type+':'+id.Value" key building would break it, locking in the
// integration and not just the helper contract.
func TestIdentifierDiff_StableAcrossRescans(t *testing.T) {
	t.Parallel()

	// Simulate what file.Identifiers holds after the first scan: values are
	// already normalized because the books service canonicalizes on write.
	stored := []*models.FileIdentifier{
		{Type: models.IdentifierTypeISBN13, Value: "9780316769488"},
		{Type: models.IdentifierTypeASIN, Value: "B08N5WRWNW"},
		{Type: models.IdentifierTypeUUID, Value: "a1b2c3d4-e5f6-7890-abcd-ef1234567890"},
	}
	// Simulate what the parser returns on the next scan: raw cosmetic forms.
	parsed := []mediafile.ParsedIdentifier{
		{Type: models.IdentifierTypeISBN13, Value: "978-0-316-76948-8"},
		{Type: models.IdentifierTypeASIN, Value: "b08n5wrwnw"},
		{Type: models.IdentifierTypeUUID, Value: "URN:UUID:A1B2C3D4-E5F6-7890-ABCD-EF1234567890"},
	}

	existingKeys := fileIdentifierKeys(stored)
	newKeys := parsedIdentifierKeys(parsed)

	// With a matching source (steady state), the diff must report no change.
	got := shouldUpdateRelationship(newKeys, existingKeys, models.DataSourceEPUBMetadata, models.DataSourceEPUBMetadata, scanRules{forceRefresh: false})
	assert.False(t, got, "rescan must not report identifier change when only cosmetic formatting differs")

	// Sidecar path uses the same key-building helpers.
	got = shouldApplySidecarRelationship(newKeys, existingKeys, models.DataSourceSidecar, false)
	assert.False(t, got, "sidecar rescan must not report identifier change when only cosmetic formatting differs")

	// A genuinely new identifier must still be detected as a change.
	parsedWithAddition := append(parsed, mediafile.ParsedIdentifier{
		Type:  models.IdentifierTypeGoodreads,
		Value: "12345678",
	})
	newKeysWithAddition := parsedIdentifierKeys(parsedWithAddition)
	got = shouldUpdateRelationship(newKeysWithAddition, existingKeys, models.DataSourceEPUBMetadata, models.DataSourceEPUBMetadata, scanRules{forceRefresh: false})
	assert.True(t, got, "rescan must still detect a real addition even when the existing entries have cosmetic variants")
}

func TestHasNonPDFMainSibling(t *testing.T) {
	t.Parallel()

	t.Run("epub sibling", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "supplement.pdf"))
		writeFile(t, filepath.Join(dir, "book.epub"))

		got, err := hasNonPDFMainSibling(dir, nil)
		require.NoError(t, err)
		assert.True(t, got)
	})

	t.Run("cbz sibling", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "supplement.pdf"))
		writeFile(t, filepath.Join(dir, "comic.cbz"))

		got, err := hasNonPDFMainSibling(dir, nil)
		require.NoError(t, err)
		assert.True(t, got)
	})

	t.Run("m4b sibling", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "supplement.pdf"))
		writeFile(t, filepath.Join(dir, "audio.m4b"))

		got, err := hasNonPDFMainSibling(dir, nil)
		require.NoError(t, err)
		assert.True(t, got)
	})

	t.Run("pdf-only directory has no sibling", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "supplement.pdf"))
		writeFile(t, filepath.Join(dir, "another.pdf"))

		got, err := hasNonPDFMainSibling(dir, nil)
		require.NoError(t, err)
		assert.False(t, got)
	})

	t.Run("unrelated extension is not a sibling", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "supplement.pdf"))
		writeFile(t, filepath.Join(dir, "notes.txt"))

		got, err := hasNonPDFMainSibling(dir, nil)
		require.NoError(t, err)
		assert.False(t, got)
	})

	for _, name := range []string{"book.mobi", "book.azw", "book.prc", "book.azw3"} {
		t.Run(name+" sibling", func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "supplement.pdf"))
			writeFile(t, filepath.Join(dir, name))

			got, err := hasNonPDFMainSibling(dir, nil)
			require.NoError(t, err)
			assert.True(t, got)
		})
	}

	t.Run("plugin-registered extension is a sibling", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "supplement.pdf"))
		writeFile(t, filepath.Join(dir, "book.fb2"))

		// Plugin extensions are stored without leading dot, lowercase.
		pluginExts := map[string]struct{}{"fb2": {}}
		got, err := hasNonPDFMainSibling(dir, pluginExts)
		require.NoError(t, err)
		assert.True(t, got)
	})

	t.Run("recursive sibling in subdirectory", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "supplement.pdf"))
		sub := filepath.Join(dir, "extras")
		require.NoError(t, os.MkdirAll(sub, 0o755))
		writeFile(t, filepath.Join(sub, "book.epub"))

		got, err := hasNonPDFMainSibling(dir, nil)
		require.NoError(t, err)
		assert.True(t, got)
	})

	t.Run("empty directory has no sibling", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		got, err := hasNonPDFMainSibling(dir, nil)
		require.NoError(t, err)
		assert.False(t, got)
	})

	t.Run("missing directory returns error", func(t *testing.T) {
		t.Parallel()
		_, err := hasNonPDFMainSibling(filepath.Join(t.TempDir(), "does-not-exist"), nil)
		assert.Error(t, err)
	})

	t.Run("ignores files in hidden subdirectories", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "supplement.pdf"))
		hidden := filepath.Join(dir, ".calibre")
		require.NoError(t, os.MkdirAll(hidden, 0o755))
		writeFile(t, filepath.Join(hidden, "leftover.epub"))

		got, err := hasNonPDFMainSibling(dir, nil)
		require.NoError(t, err)
		assert.False(t, got, "files inside hidden subdirectories must not count as siblings")
	})
}

// writeFile creates an empty file at path, failing the test on error.
func writeFile(t *testing.T, path string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte{}, 0o644))
}

func TestPartitionSupplementPDFsLast(t *testing.T) {
	t.Parallel()

	names := []string{"supplement", "bonus"}

	// Mixed input — supplement-named PDFs interleaved with other files.
	input := []string{
		"/lib/[Author] Book/supplement.pdf",
		"/lib/[Author] Book/book.epub",
		"/lib/Other/bonus.pdf",
		"/lib/Other/audio.m4b",
		"/lib/Other/notes.txt",
	}

	got := partitionSupplementPDFsLast(input, names)

	// Non-supplement files must come first, in their original order.
	expected := []string{
		"/lib/[Author] Book/book.epub",
		"/lib/Other/audio.m4b",
		"/lib/Other/notes.txt",
		"/lib/[Author] Book/supplement.pdf",
		"/lib/Other/bonus.pdf",
	}
	assert.Equal(t, expected, got)
}

func TestPartitionSupplementPDFsLast_StableForNoMatches(t *testing.T) {
	t.Parallel()

	input := []string{"a.epub", "b.epub", "c.cbz"}
	got := partitionSupplementPDFsLast(input, []string{"supplement"})
	assert.Equal(t, input, got)
}

func TestPartitionSupplementPDFsLast_EmptyNames(t *testing.T) {
	t.Parallel()

	input := []string{"supplement.pdf", "book.epub"}
	got := partitionSupplementPDFsLast(input, nil)
	assert.Equal(t, input, got)
}

func TestPartitionSupplementPDFsLast_DoesNotMutateInput(t *testing.T) {
	t.Parallel()

	input := []string{
		"/lib/[Author] Book/supplement.pdf",
		"/lib/[Author] Book/book.epub",
		"/lib/Other/bonus.pdf",
	}
	original := append([]string(nil), input...)

	_ = partitionSupplementPDFsLast(input, []string{"supplement", "bonus"})

	assert.Equal(t, original, input, "input slice must not be mutated by partition")
}

// Sidecars written before PDF outline items with a null destination were
// skipped still hold those items as chapters with start_page -1. Sidecar
// chapters outrank embedded metadata, so the conversion drops them (with
// their subtree, as the PDF download does) instead of reinstating them.
func TestConvertSidecarChapters_DropsNegativeStartPage(t *testing.T) {
	t.Parallel()

	int64Ptr := func(v int64) *int64 { return &v }
	href := "ch1.xhtml"

	got := convertSidecarChapters([]sidecar.ChapterMetadata{
		{Title: "Cover", StartPage: intPtr(0)},
		{Title: "Dangling", StartPage: intPtr(-1)},
		{Title: "Dangling Parent", StartPage: intPtr(-1), Children: []sidecar.ChapterMetadata{
			{Title: "Orphaned Child", StartPage: intPtr(2)},
		}},
		{Title: "Part", StartPage: intPtr(1), Children: []sidecar.ChapterMetadata{
			{Title: "Dangling Child", StartPage: intPtr(-1)},
			{Title: "Chapter 1", StartPage: intPtr(3)},
		}},
		{Title: "Audio", StartTimestampMs: int64Ptr(1000)},
		{Title: "EPUB", Href: &href},
	})

	assert.Equal(t, []mediafile.ParsedChapter{
		{Title: "Cover", StartPage: intPtr(0)},
		{Title: "Part", StartPage: intPtr(1), Children: []mediafile.ParsedChapter{
			{Title: "Chapter 1", StartPage: intPtr(3)},
		}},
		{Title: "Audio", StartTimestampMs: int64Ptr(1000)},
		{Title: "EPUB", Href: &href},
	}, got)
}

// Plugin file parsers can return chapters with a negative startPage.
// The scan drops them, with their subtree, before storing chapters, using the
// same filter as sidecar chapters. The count covers every removed chapter,
// descendants included, and the input tree is left untouched.
func TestDropNegativeStartPageChapters(t *testing.T) {
	t.Parallel()

	int64Ptr := func(v int64) *int64 { return &v }
	href := "ch1.xhtml"

	input := []mediafile.ParsedChapter{
		{Title: "Cover", StartPage: intPtr(0)},
		{Title: "Dangling", StartPage: intPtr(-1)},
		{Title: "Dangling Parent", StartPage: intPtr(-5), Children: []mediafile.ParsedChapter{
			{Title: "Orphaned Child", StartPage: intPtr(2)},
		}},
		{Title: "Part", StartPage: intPtr(1), Children: []mediafile.ParsedChapter{
			{Title: "Dangling Child", StartPage: intPtr(-1)},
			{Title: "Chapter 1", StartPage: intPtr(3)},
		}},
		{Title: "Audio", StartTimestampMs: int64Ptr(1000)},
		{Title: "EPUB", Href: &href},
	}

	got, dropped := dropNegativeStartPageChapters(input)

	assert.Equal(t, []mediafile.ParsedChapter{
		{Title: "Cover", StartPage: intPtr(0)},
		{Title: "Part", StartPage: intPtr(1), Children: []mediafile.ParsedChapter{
			{Title: "Chapter 1", StartPage: intPtr(3)},
		}},
		{Title: "Audio", StartTimestampMs: int64Ptr(1000)},
		{Title: "EPUB", Href: &href},
	}, got)
	assert.Equal(t, 4, dropped, "Dangling, Dangling Parent, Orphaned Child, and Dangling Child")

	require.Len(t, input, 6, "input must not be mutated")
	require.Len(t, input[3].Children, 2, "input children must not be mutated")
}

func TestDropNegativeStartPageChapters_AllDropped(t *testing.T) {
	t.Parallel()

	got, dropped := dropNegativeStartPageChapters([]mediafile.ParsedChapter{
		{Title: "Dangling", StartPage: intPtr(-1)},
	})

	assert.Empty(t, got)
	assert.Equal(t, 1, dropped)
}

func TestScanRules_PluginTie(t *testing.T) {
	t.Parallel()
	identified := "plugin:shisho/goodreads"
	other := "plugin:shisho/openlibrary"
	parser := "plugin:shisho/docx"
	_, known := fileScanState{bookKnown: true, fileKnown: true, parserSource: parser}.rules(false)
	_, created := fileScanState{parserSource: parser}.rules(false)
	_, forced := fileScanState{bookKnown: true, fileKnown: true}.rules(true)

	// A rescan keeps a stored plugin value.
	assert.False(t, shouldUpdateScalar("Wrong", "Right", identified, identified, known))
	assert.False(t, shouldUpdateScalar("Other", "Right", other, identified, known))
	assert.False(t, shouldUpdateRelationship([]string{"Wrong"}, []string{"Right"}, other, identified, known))
	// It still replaces a value from the file or the filepath, and fills a gap.
	assert.True(t, shouldUpdateScalar("Enriched", "Embedded", other, models.DataSourceEPUBMetadata, known))
	assert.True(t, shouldUpdateScalar("Enriched", "", other, "", known))
	// A plugin file parser's values are the file's own: an enricher replaces
	// them, and they never replace an enricher's.
	assert.True(t, shouldUpdateScalar("Enriched", "Parsed", other, parser, known))
	assert.False(t, shouldUpdateScalar("Parsed", "Enriched", parser, other, known))
	assert.True(t, shouldUpdateScalar("New parse", "Old parse", parser, parser, known))
	// Two file values still tie to the newer one.
	assert.True(t, shouldUpdateScalar("New", "Old", models.DataSourceEPUBMetadata, models.DataSourceEPUBMetadata, known))
	// A new record, and a refresh, take the newer plugin value.
	assert.True(t, shouldUpdateScalar("New", "Old", identified, identified, created))
	assert.True(t, shouldUpdateScalar("New", "Old", identified, identified, forced))
}

func TestScanRules_KeepsStoredCover(t *testing.T) {
	t.Parallel()
	_, known := fileScanState{bookKnown: true, fileKnown: true}.rules(false)
	_, created := fileScanState{}.rules(false)
	_, forced := fileScanState{bookKnown: true, fileKnown: true}.rules(true)

	assert.True(t, known.keepsStoredCover(models.DataSourceManual))
	assert.True(t, known.keepsStoredCover("plugin:shisho/goodreads"))
	assert.False(t, known.keepsStoredCover(models.DataSourceEPUBMetadata))
	assert.False(t, known.keepsStoredCover(""))
	assert.True(t, created.keepsStoredCover(models.DataSourceManual))
	assert.False(t, created.keepsStoredCover("plugin:shisho/goodreads"))
	assert.False(t, forced.keepsStoredCover(models.DataSourceManual))
}

// Every file sidecar field a scan can apply has a case in dropSidecarCopies,
// or Shisho's own copy of it outranks plugins again (ADR 0027).
func TestDropSidecarCopies_FileFields(t *testing.T) {
	t.Parallel()
	rtl := models.ReadingDirectionRTL
	file := &models.File{ReadingDirection: &rtl}
	stored := sidecar.FileSidecarFromModel(file)

	dropSidecarCopies(nil, stored, nil, file)

	assert.Nil(t, stored.ReadingDirection, "a reading direction equal to the stored one is Shisho's copy")

	ltr := models.ReadingDirectionLTR
	edited := &sidecar.FileSidecar{ReadingDirection: &ltr}
	dropSidecarCopies(nil, edited, nil, file)
	assert.Equal(t, &ltr, edited.ReadingDirection, "a reading direction that differs is kept")
}

func TestBookMetadataOwnerID(t *testing.T) {
	t.Parallel()
	main := func(id int) *models.File { return &models.File{ID: id, FileRole: models.FileRoleMain} }
	supplement := func(id int) *models.File { return &models.File{ID: id, FileRole: models.FileRoleSupplement} }
	recorded := func(id int) *int { return &id }

	tests := []struct {
		name string
		book *models.Book
		file *models.File
		want int
	}{
		{"the recorded File", &models.Book{MetadataFileID: recorded(5), Files: []*models.File{main(2), main(5)}}, nil, 5},
		{"the recorded File, just scanned", &models.Book{MetadataFileID: recorded(5), Files: []*models.File{main(2)}}, main(5), 5},
		{"none recorded", &models.Book{Files: []*models.File{supplement(1), main(5), main(2)}}, nil, 2},
		{"a new File counts", &models.Book{Files: []*models.File{main(5)}}, main(3), 3},
		{"recorded File now a supplement", &models.Book{MetadataFileID: recorded(2), Files: []*models.File{supplement(2), main(7), main(5)}}, nil, 5},
		{"recorded File gone", &models.Book{MetadataFileID: recorded(2), Files: []*models.File{main(7), main(5)}}, nil, 5},
		{"no main File", &models.Book{Files: []*models.File{supplement(1)}}, nil, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, bookMetadataOwnerID(tt.book, tt.file))
		})
	}
}
