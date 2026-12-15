package mp4_test

import (
	"testing"
	"time"

	"github.com/robinjoseph08/golib/pointerutil"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/mp4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestParse_DataType18Genre tests that parsing works for M4B files that have
// genre metadata stored with data type 18 (a format that dhowden/tag doesn't handle).
// This test should FAIL with the current dhowden/tag implementation and PASS once
// we implement the new go-mp4 based parser.
func TestParse_DataType18Genre(t *testing.T) {
	t.Parallel()
	dir := testgen.TempDir(t, "mp4-type18-*")

	// Generate a synthetic M4B with data type 18 genre
	path := testgen.GenerateM4BWithType18Genre(t, dir, "test.m4b", testgen.M4BType18Options{
		Title: "Test Audiobook",
		Genre: "Fantasy",
	})

	// This should NOT error - the current dhowden/tag parser fails here with:
	// "invalid content type: 18"
	metadata, err := mp4.Parse(path)
	require.NoError(t, err, "Parse should not error on data type 18 genre")

	// Verify the title was parsed correctly
	assert.Equal(t, "Test Audiobook", metadata.Title)
}

// TestParse_BasicMetadata tests basic metadata extraction using ffmpeg-generated M4B.
// This test should pass with both the old and new implementations.
func TestParse_BasicMetadata(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-basic-*")

	path := testgen.GenerateM4B(t, dir, "test.m4b", testgen.M4BOptions{
		Title:    "My Test Book",
		Artist:   "Author Name",
		Album:    "Test Series #3",
		Composer: "Narrator Name",
		Genre:    "Science Fiction",
		Duration: 1.0,
	})

	metadata, err := mp4.Parse(path)
	require.NoError(t, err)

	assert.Equal(t, "My Test Book", metadata.Title)
	require.Len(t, metadata.Authors, 1)
	assert.Equal(t, "Author Name", metadata.Authors[0].Name)
	assert.Contains(t, metadata.Narrators, "Narrator Name")
}

// TestParse_WithCover tests that cover images are extracted correctly.
func TestParse_WithCover(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-cover-*")

	path := testgen.GenerateM4B(t, dir, "test.m4b", testgen.M4BOptions{
		Title:    "Book With Cover",
		Artist:   "Cover Author",
		HasCover: true,
		Duration: 1.0,
	})

	metadata, err := mp4.Parse(path)
	require.NoError(t, err)

	assert.Equal(t, "Book With Cover", metadata.Title)
	assert.NotEmpty(t, metadata.CoverData, "Cover data should be present")
	assert.NotEmpty(t, metadata.CoverMimeType, "Cover mime type should be set")
}

// TestParse_SeriesExtraction tests series name and number parsing via the writer's new atom layout.
func TestParse_SeriesExtraction(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-series-*")

	path := testgen.GenerateM4B(t, dir, "test.m4b", testgen.M4BOptions{
		Title:    "Book Title",
		Artist:   "Author",
		Duration: 1.0,
	})

	// Round-trip through the writer so we exercise the real atom layout.
	meta, err := mp4.ParseFull(path)
	require.NoError(t, err)
	num := 7.0
	meta.Series = "Dungeon Crawler Carl"
	meta.SeriesNumber = &num
	// Mirror what the generator does: ©alb = book title.
	meta.Album = meta.Title
	require.NoError(t, mp4.Write(path, meta, mp4.WriteOptions{}))

	metadata, err := mp4.Parse(path)
	require.NoError(t, err)

	assert.Equal(t, "Dungeon Crawler Carl", metadata.Series)
	require.NotNil(t, metadata.SeriesNumber)
	assert.InDelta(t, 7.0, *metadata.SeriesNumber, 0.001)
}

func TestParse_SeriesRangeReachesParsedMetadata(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-series-range-*")

	path := testgen.GenerateM4B(t, dir, "test.m4b", testgen.M4BOptions{
		Title:    "Collected Stories",
		Duration: 1.0,
	})
	meta, err := mp4.ParseFull(path)
	require.NoError(t, err)
	meta.Series = "Saga"
	meta.SeriesNumber = pointerutil.Float64(1)
	meta.SeriesNumberEnd = pointerutil.Float64(3)
	require.NoError(t, mp4.Write(path, meta, mp4.WriteOptions{}))

	parsed, err := mp4.Parse(path)
	require.NoError(t, err)
	require.NotNil(t, parsed.SeriesNumber)
	require.NotNil(t, parsed.SeriesNumberEnd)
	assert.InDelta(t, 1, *parsed.SeriesNumber, 0.001)
	assert.InDelta(t, 3, *parsed.SeriesNumberEnd, 0.001)
	assert.Nil(t, parsed.SeriesNumberUnit)
}

// TestParse_GroupingExtraction verifies the ©grp atom is extracted.
// We exercise it by round-tripping through the writer: write a Metadata
// struct with Series + SeriesNumber, then re-parse and expect the series
// to come through via grouping.
func TestParse_GroupingExtraction(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-grouping-*")

	path := testgen.GenerateM4B(t, dir, "test.m4b", testgen.M4BOptions{
		Title:    "Book Title",
		Duration: 1.0,
	})

	// Write a file with series set; the new writer emits ©grp.
	meta, err := mp4.ParseFull(path)
	require.NoError(t, err)
	// Simulate what the generator does: set album = title before writing.
	meta.Album = meta.Title
	num := 7.0
	meta.Series = "Dungeon Crawler Carl"
	meta.SeriesNumber = &num

	err = mp4.Write(path, meta, mp4.WriteOptions{})
	require.NoError(t, err)

	reparsed, err := mp4.ParseFull(path)
	require.NoError(t, err)
	assert.Equal(t, "Dungeon Crawler Carl", reparsed.Series)
	require.NotNil(t, reparsed.SeriesNumber)
	assert.InDelta(t, 7.0, *reparsed.SeriesNumber, 0.001)
	// Album must be the title, not the series-formatted string.
	assert.Equal(t, "Book Title", reparsed.Album)
}

// TestParseFull_Duration tests that duration is extracted correctly.
func TestParseFull_Duration(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-duration-*")

	path := testgen.GenerateM4B(t, dir, "test.m4b", testgen.M4BOptions{
		Title:    "Duration Test",
		Duration: 2.5, // 2.5 seconds
	})

	metadata, err := mp4.ParseFull(path)
	require.NoError(t, err)

	// Duration should be approximately 2.5 seconds (allow for encoding variations)
	assert.InDelta(t, 2.5, metadata.Duration.Seconds(), 0.5)
	assert.Positive(t, metadata.Bitrate)
}

// TestWrite_Roundtrip tests that writing metadata and re-reading produces the same values.
func TestWrite_Roundtrip(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-write-*")

	// Generate initial M4B
	path := testgen.GenerateM4B(t, dir, "test.m4b", testgen.M4BOptions{
		Title:    "Original Title",
		Artist:   "Original Author",
		Duration: 1.0,
	})

	// Parse to get the full metadata
	original, err := mp4.ParseFull(path)
	require.NoError(t, err)
	assert.Equal(t, "Original Title", original.Title)

	// Modify and write
	original.Title = "Modified Title"
	original.Authors = []mediafile.ParsedAuthor{{Name: "New Author"}}

	err = mp4.Write(path, original, mp4.WriteOptions{CreateBackup: true})
	require.NoError(t, err)

	// Verify backup was created
	assert.FileExists(t, path+".bak")

	// Re-read and verify
	modified, err := mp4.ParseFull(path)
	require.NoError(t, err)
	assert.Equal(t, "Modified Title", modified.Title)
	require.Len(t, modified.Authors, 1)
	assert.Equal(t, "New Author", modified.Authors[0].Name)
}

// TestWrite_Subtitle tests subtitle roundtrip through freeform atom.
func TestWrite_Subtitle(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-subtitle-*")

	// Generate initial M4B
	path := testgen.GenerateM4B(t, dir, "test.m4b", testgen.M4BOptions{
		Title:    "Main Title",
		Duration: 1.0,
	})

	// Parse and add subtitle
	meta, err := mp4.ParseFull(path)
	require.NoError(t, err)
	meta.Subtitle = "A Compelling Subtitle"

	err = mp4.Write(path, meta, mp4.WriteOptions{})
	require.NoError(t, err)

	// Re-read and verify subtitle was written
	modified, err := mp4.ParseFull(path)
	require.NoError(t, err)
	assert.Equal(t, "A Compelling Subtitle", modified.Subtitle)
}

// TestWrite_NarratorAtoms tests that narrators are written to both ©nrt and ©cmp.
func TestWrite_NarratorAtoms(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-narrator-*")

	// Generate initial M4B without narrators
	path := testgen.GenerateM4B(t, dir, "test.m4b", testgen.M4BOptions{
		Title:    "Narrator Test",
		Duration: 1.0,
	})

	// Parse and set narrators
	meta, err := mp4.ParseFull(path)
	require.NoError(t, err)
	meta.Narrators = []string{"John Smith", "Jane Doe"}

	err = mp4.Write(path, meta, mp4.WriteOptions{})
	require.NoError(t, err)

	// Re-read and verify narrators
	modified, err := mp4.ParseFull(path)
	require.NoError(t, err)
	require.Len(t, modified.Narrators, 2)
	assert.Equal(t, "John Smith", modified.Narrators[0])
	assert.Equal(t, "Jane Doe", modified.Narrators[1])
}

// TestWrite_SeriesAtoms tests that series is written to ©grp and to the
// Audible-style SERIES / SERIES-PART freeform atoms, and that ©alb is the
// book title (not the series).
func TestWrite_SeriesAtoms(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)

	tests := []struct {
		name            string
		series          string
		seriesNumber    *float64
		seriesNumberEnd *float64
		expectedPart    string
	}{
		{"integer number", "Test Series", pointerutil.Float64(1), nil, "1"},
		{"decimal number", "Test Series", pointerutil.Float64(1.5), nil, "1.5"},
		{"range", "Test Series", pointerutil.Float64(1), pointerutil.Float64(3), "1-3"},
		{"no number", "Test Series", nil, nil, ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := testgen.TempDir(t, "mp4-series-atoms-*")

			path := testgen.GenerateM4B(t, dir, "test.m4b", testgen.M4BOptions{
				Title:    "Book Title",
				Duration: 1.0,
			})

			meta, err := mp4.ParseFull(path)
			require.NoError(t, err)
			// Simulate what the generator does: set album = title before writing.
			meta.Album = meta.Title
			meta.Series = tc.series
			meta.SeriesNumber = tc.seriesNumber
			meta.SeriesNumberEnd = tc.seriesNumberEnd

			err = mp4.Write(path, meta, mp4.WriteOptions{})
			require.NoError(t, err)

			modified, err := mp4.ParseFull(path)
			require.NoError(t, err)

			// Album must be the book title, never the series.
			assert.Equal(t, "Book Title", modified.Album)

			// Series round-trips via freeform SERIES + SERIES-PART.
			assert.Equal(t, tc.series, modified.Series)
			if tc.seriesNumber != nil {
				require.NotNil(t, modified.SeriesNumber)
				assert.InDelta(t, *tc.seriesNumber, *modified.SeriesNumber, 0.001)
			} else {
				assert.Nil(t, modified.SeriesNumber)
			}
			if tc.seriesNumberEnd != nil {
				require.NotNil(t, modified.SeriesNumberEnd)
				assert.InDelta(t, *tc.seriesNumberEnd, *modified.SeriesNumberEnd, 0.001)
			} else {
				assert.Nil(t, modified.SeriesNumberEnd)
			}

			// Raw freeform map should contain the Audible-style atoms.
			require.NotNil(t, modified.Freeform)
			assert.Equal(t, tc.series, modified.Freeform["com.apple.iTunes:SERIES"])
			if tc.expectedPart == "" {
				_, hasPart := modified.Freeform["com.apple.iTunes:SERIES-PART"]
				assert.False(t, hasPart, "SERIES-PART should be absent when no number")
			} else {
				assert.Equal(t, tc.expectedPart, modified.Freeform["com.apple.iTunes:SERIES-PART"])
			}
		})
	}
}

// TestWrite_AlbumIsTitleWhenNoSeries verifies that ©alb equals the title
// even when the book has no series.
func TestWrite_AlbumIsTitleWhenNoSeries(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-album-title-*")

	path := testgen.GenerateM4B(t, dir, "test.m4b", testgen.M4BOptions{
		Title:    "Yesteryear",
		Duration: 1.0,
	})

	meta, err := mp4.ParseFull(path)
	require.NoError(t, err)
	// No series set.
	meta.Series = ""
	meta.SeriesNumber = nil
	// Simulate what the generator does: force album to title.
	meta.Album = meta.Title

	err = mp4.Write(path, meta, mp4.WriteOptions{})
	require.NoError(t, err)

	modified, err := mp4.ParseFull(path)
	require.NoError(t, err)
	assert.Equal(t, "Yesteryear", modified.Album)
	assert.Empty(t, modified.Series)
	_, hasSeries := modified.Freeform["com.apple.iTunes:SERIES"]
	assert.False(t, hasSeries)
}

// TestWrite_ForcesAudiobookStik verifies that stik is emitted when set to 2,
// even if the source had no stik atom. This is the writer-level guarantee;
// the generator layer (pkg/filegen/m4b.go) is what forces MediaType=2.
func TestWrite_ForcesAudiobookStik(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-stik-*")

	path := testgen.GenerateM4B(t, dir, "test.m4b", testgen.M4BOptions{
		Title:    "Stik Test",
		Duration: 1.0,
	})

	// Baseline: ffmpeg-generated file has no stik (MediaType == 0).
	baseline, err := mp4.ParseFull(path)
	require.NoError(t, err)
	require.Equal(t, 0, baseline.MediaType)

	baseline.MediaType = 2
	err = mp4.Write(path, baseline, mp4.WriteOptions{})
	require.NoError(t, err)

	modified, err := mp4.ParseFull(path)
	require.NoError(t, err)
	assert.Equal(t, 2, modified.MediaType)
}

// TestWriteToFile_AtomicWrite tests that WriteToFile creates a new file atomically.
func TestWriteToFile_AtomicWrite(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-writeto-*")

	// Generate source M4B
	srcPath := testgen.GenerateM4B(t, dir, "source.m4b", testgen.M4BOptions{
		Title:    "Source Title",
		Duration: 1.0,
	})

	destPath := dir + "/dest.m4b"

	// Parse source and modify
	meta, err := mp4.ParseFull(srcPath)
	require.NoError(t, err)
	meta.Title = "Destination Title"

	// Write to new file
	err = mp4.WriteToFile(srcPath, destPath, meta)
	require.NoError(t, err)

	// Verify destination file exists
	assert.FileExists(t, destPath)

	// Verify no temp file remains
	assert.NoFileExists(t, destPath+".tmp")

	// Verify source is unchanged
	source, err := mp4.ParseFull(srcPath)
	require.NoError(t, err)
	assert.Equal(t, "Source Title", source.Title)

	// Verify destination has modified metadata
	dest, err := mp4.ParseFull(destPath)
	require.NoError(t, err)
	assert.Equal(t, "Destination Title", dest.Title)
}

// TestWrite_PreservesMetadata tests that unmodified fields are preserved.
func TestWrite_PreservesMetadata(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-preserve-*")

	// Generate M4B with various metadata
	path := testgen.GenerateM4B(t, dir, "test.m4b", testgen.M4BOptions{
		Title:    "Original Title",
		Artist:   "Original Author",
		Composer: "Original Narrator",
		Genre:    "Fantasy",
		Duration: 1.0,
	})

	// Parse and only modify title
	meta, err := mp4.ParseFull(path)
	require.NoError(t, err)
	meta.Title = "Modified Title"

	err = mp4.Write(path, meta, mp4.WriteOptions{})
	require.NoError(t, err)

	// Re-read and verify other fields are preserved
	modified, err := mp4.ParseFull(path)
	require.NoError(t, err)
	assert.Equal(t, "Modified Title", modified.Title)
	require.Len(t, modified.Authors, 1)
	assert.Equal(t, "Original Author", modified.Authors[0].Name)
	assert.Contains(t, modified.Narrators, "Original Narrator")
	assert.Equal(t, "Fantasy", modified.Genre)
}

// TestWrite_PreservesUnknownAtoms tests that unknown/unrecognized atoms are preserved.
// This ensures tags like album_artist, copyright, date, etc. that we don't explicitly
// handle are still preserved when writing files.
func TestWrite_PreservesUnknownAtoms(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-unknown-atoms-*")

	const (
		expectedCopyright   = "©2024 Test Publisher"
		expectedAlbumArtist = "Test Album Artist"
	)

	// Generate M4B with metadata that includes atoms we treat as "unknown"
	// (album_artist is stored as aART, copyright as cprt - both are unknown atoms)
	path := testgen.GenerateM4B(t, dir, "test.m4b", testgen.M4BOptions{
		Title:       "Test Book",
		Artist:      "Test Author",
		Duration:    1.0,
		Copyright:   expectedCopyright,
		AlbumArtist: expectedAlbumArtist,
	})

	// Parse the file
	original, err := mp4.ParseFull(path)
	require.NoError(t, err)
	assert.Equal(t, "Test Book", original.Title)

	// Verify we captured unknown atoms
	assert.NotEmpty(t, original.UnknownAtoms, "Should have captured unknown atoms (aART, cprt)")

	// Find the specific unknown atoms we expect and verify their data
	var foundAlbumArtist, foundCopyright []byte
	for _, atom := range original.UnknownAtoms {
		atomType := string(atom.Type[:])
		if atomType == "aART" {
			foundAlbumArtist = atom.Data
		}
		if atomType == "cprt" {
			foundCopyright = atom.Data
		}
	}
	assert.NotNil(t, foundAlbumArtist, "Should have captured aART (album_artist) atom")
	assert.NotNil(t, foundCopyright, "Should have captured cprt (copyright) atom")

	// Modify the title and write back
	original.Title = "Modified Title"
	destPath := dir + "/modified.m4b"
	err = mp4.WriteToFile(path, destPath, original)
	require.NoError(t, err)

	// Re-read the modified file
	modified, err := mp4.ParseFull(destPath)
	require.NoError(t, err)

	// Verify title was modified
	assert.Equal(t, "Modified Title", modified.Title)

	// Verify unknown atoms were preserved with same data
	assert.Len(t, modified.UnknownAtoms, len(original.UnknownAtoms),
		"Unknown atoms count should be preserved")

	// Verify specific atoms are still present with the same raw data
	var modifiedAlbumArtist, modifiedCopyright []byte
	for _, atom := range modified.UnknownAtoms {
		atomType := string(atom.Type[:])
		if atomType == "aART" {
			modifiedAlbumArtist = atom.Data
		}
		if atomType == "cprt" {
			modifiedCopyright = atom.Data
		}
	}
	assert.NotNil(t, modifiedAlbumArtist, "aART atom should be preserved after write")
	assert.NotNil(t, modifiedCopyright, "cprt atom should be preserved after write")

	// Verify the raw atom data is identical (byte-for-byte preservation)
	assert.Equal(t, foundAlbumArtist, modifiedAlbumArtist,
		"aART atom data should be byte-for-byte identical")
	assert.Equal(t, foundCopyright, modifiedCopyright,
		"cprt atom data should be byte-for-byte identical")

	// Also verify using ffprobe that the actual tag values are correct
	tags := testgen.GetM4BTags(t, destPath)
	assert.Equal(t, expectedAlbumArtist, tags["album_artist"],
		"album_artist value should be preserved")
	assert.Equal(t, expectedCopyright, tags["copyright"],
		"copyright value should be preserved")
}

// TestWrite_PreservesCommentAndYear tests that comment and year fields are preserved.
func TestWrite_PreservesCommentAndYear(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-comment-year-*")

	// Generate M4B with comment and date
	path := testgen.GenerateM4B(t, dir, "test.m4b", testgen.M4BOptions{
		Title:    "Test Book",
		Duration: 1.0,
		Comment:  "This is a test comment with detailed description.",
		Date:     "2024",
	})

	// Parse the file
	original, err := mp4.ParseFull(path)
	require.NoError(t, err)
	assert.Equal(t, "This is a test comment with detailed description.", original.Comment)
	assert.Equal(t, "2024", original.Year)

	// Modify title and write to new file
	original.Title = "Modified Title"
	destPath := dir + "/modified.m4b"
	err = mp4.WriteToFile(path, destPath, original)
	require.NoError(t, err)

	// Re-read and verify comment and year are preserved
	modified, err := mp4.ParseFull(destPath)
	require.NoError(t, err)
	assert.Equal(t, "Modified Title", modified.Title)
	assert.Equal(t, "This is a test comment with detailed description.", modified.Comment)
	assert.Equal(t, "2024", modified.Year)
}

// Publisher, release date and URL are written where the parser, and other
// players for the first two, look for them.
func TestWrite_PublishingDetails(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	released := time.Date(2018, time.June, 2, 0, 0, 0, 0, time.UTC)
	newYear := time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name, year string
		released   *time.Time
		wantYear   string
	}{
		{"a date", "", &released, "2018-06-02"},
		{"a date over the source's", "2024", &released, "2018-06-02"},
		{"the source's own year for the same date", "2024", &newYear, "2024"},
		{"no date keeps the year", "circa 1900", nil, "circa 1900"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := testgen.GenerateM4B(t, t.TempDir(), "test.m4b", testgen.M4BOptions{Title: "Test Book", Duration: 1})
			meta, err := mp4.ParseFull(path)
			require.NoError(t, err)
			meta.Publisher = "Big Press"
			meta.URL = "https://example.com/the-book"
			meta.Freeform = map[string]string{
				"com.shisho:url":             "https://example.com/stale",
				"com.apple.iTunes:PUBLISHER": "Stale Press",
			}
			meta.Year = tt.year
			meta.ReleaseDate = tt.released
			require.NoError(t, mp4.Write(path, meta, mp4.WriteOptions{}))

			got, err := mp4.ParseFull(path)
			require.NoError(t, err)
			assert.Equal(t, "Big Press", got.Publisher)
			assert.Equal(t, "Big Press", got.Freeform["com.apple.iTunes:PUBLISHER"], "where FFmpeg finds it")
			assert.Equal(t, "https://example.com/the-book", got.URL)
			assert.Equal(t, tt.wantYear, got.Year)
			if tt.released != nil {
				require.NotNil(t, got.ReleaseDate)
				assert.True(t, tt.released.Equal(*got.ReleaseDate))
			}
		})
	}
}

// TestParseFull_Codec tests that codec is extracted correctly for AAC files.
func TestParseFull_Codec(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-codec-*")

	path := testgen.GenerateM4B(t, dir, "test.m4b", testgen.M4BOptions{
		Title:    "Codec Test",
		Duration: 1.0,
	})

	metadata, err := mp4.ParseFull(path)
	require.NoError(t, err)

	// ffmpeg generates AAC-LC by default
	assert.Equal(t, "AAC-LC", metadata.Codec)
	assert.Positive(t, metadata.Bitrate)
}

// TestParse_Codec tests that codec is included in ParsedMetadata.
func TestParse_Codec(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-parse-codec-*")

	path := testgen.GenerateM4B(t, dir, "test.m4b", testgen.M4BOptions{
		Title:    "Parse Codec Test",
		Duration: 1.0,
	})

	metadata, err := mp4.Parse(path)
	require.NoError(t, err)

	// ffmpeg generates AAC-LC by default
	assert.Equal(t, "AAC-LC", metadata.Codec)
	assert.Positive(t, metadata.BitrateBps)
}

// TestParse_EAC3Codec tests EAC3 (Dolby Digital Plus) codec detection.
func TestParse_EAC3Codec(t *testing.T) {
	t.Parallel()
	dir := testgen.TempDir(t, "mp4-eac3-*")

	path := testgen.GenerateM4BWithEAC3(t, dir, "test.m4b", testgen.M4BEAC3Options{
		Title:   "EAC3 Codec Test",
		Bitrate: 640000, // 640 kbps
	})

	metadata, err := mp4.Parse(path)
	require.NoError(t, err)

	assert.Equal(t, "EAC3", metadata.Codec)
	assert.Equal(t, 640000, metadata.BitrateBps)
	assert.Equal(t, 48000, metadata.SampleRateHz)
	assert.Equal(t, 6, metadata.Channels)
}

// TestParseFull_EAC3Codec tests EAC3 codec detection with ParseFull.
func TestParseFull_EAC3Codec(t *testing.T) {
	t.Parallel()
	dir := testgen.TempDir(t, "mp4-eac3-full-*")

	path := testgen.GenerateM4BWithEAC3(t, dir, "test.m4b", testgen.M4BEAC3Options{
		Title:   "EAC3 Full Parse Test",
		Bitrate: 448000, // 448 kbps
	})

	metadata, err := mp4.ParseFull(path)
	require.NoError(t, err)

	assert.Equal(t, "EAC3 Full Parse Test", metadata.Title)
	assert.Equal(t, "EAC3", metadata.Codec)
	assert.Equal(t, 448000, metadata.Bitrate)
}

// TestParse_EAC3BitrateVariants tests various EAC3 bitrate values.
func TestParse_EAC3BitrateVariants(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		bitrate uint32
	}{
		{"128 kbps", 128000},
		{"256 kbps", 256000},
		{"384 kbps", 384000},
		{"448 kbps", 448000},
		{"640 kbps", 640000},
		{"768 kbps", 768000},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := testgen.TempDir(t, "mp4-eac3-bitrate-*")

			path := testgen.GenerateM4BWithEAC3(t, dir, "test.m4b", testgen.M4BEAC3Options{
				Bitrate: tc.bitrate,
			})

			metadata, err := mp4.Parse(path)
			require.NoError(t, err)

			assert.Equal(t, "EAC3", metadata.Codec)
			assert.Equal(t, int(tc.bitrate), metadata.BitrateBps)
		})
	}
}

func TestParse_TrackDiscAlbumAndAudioFormat(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-positions-*")

	path := testgen.GenerateM4B(t, dir, "test.m4b", testgen.M4BOptions{
		Title:      "Part Three",
		Album:      "The Whole Book",
		Track:      "3/12",
		Disc:       "2/4",
		SampleRate: 22050,
		Channels:   2,
		Duration:   1.0,
	})

	metadata, err := mp4.Parse(path)
	require.NoError(t, err)

	assert.Equal(t, "Part Three", metadata.Title)
	assert.Equal(t, "Part Three", metadata.TrackTitle)
	assert.Equal(t, "The Whole Book", metadata.Album)
	require.NotNil(t, metadata.TrackNumber)
	assert.Equal(t, 3, *metadata.TrackNumber)
	require.NotNil(t, metadata.DiscNumber)
	assert.Equal(t, 2, *metadata.DiscNumber)
	assert.Equal(t, 22050, metadata.SampleRateHz)
	assert.Equal(t, 2, metadata.Channels)
}

func TestParse_NoTrackOrDisc(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-no-positions-*")

	path := testgen.GenerateM4B(t, dir, "test.m4b", testgen.M4BOptions{
		Title:    "Untracked",
		Duration: 1.0,
	})

	metadata, err := mp4.Parse(path)
	require.NoError(t, err)

	assert.Nil(t, metadata.TrackNumber)
	assert.Nil(t, metadata.DiscNumber)
	assert.Empty(t, metadata.Album)
	assert.Equal(t, 44100, metadata.SampleRateHz)
	assert.Equal(t, 1, metadata.Channels)
}

func TestParse_ALACAudioFormat(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-alac-format-*")

	path := testgen.GenerateM4B(t, dir, "test.m4b", testgen.M4BOptions{
		Title:      "Lossless",
		ALAC:       true,
		SampleRate: 48000,
		Channels:   2,
		Duration:   1.0,
	})

	metadata, err := mp4.Parse(path)
	require.NoError(t, err)

	assert.Equal(t, "ALAC", metadata.Codec)
	assert.Equal(t, 48000, metadata.SampleRateHz)
	assert.Equal(t, 2, metadata.Channels)
}

// TestWriteToFile_KeepsTrackAndDiscAtoms checks that a rewrite copies trkn
// and disk byte for byte: the writer doesn't model them.
func TestWriteToFile_KeepsTrackAndDiscAtoms(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := testgen.TempDir(t, "mp4-positions-rewrite-*")

	path := testgen.GenerateM4B(t, dir, "test.m4b", testgen.M4BOptions{
		Title:     "Original",
		Track:     "5/9",
		Disc:      "1/3",
		Duration:  1.0,
		Faststart: true,
	})

	original, err := mp4.ParseFull(path)
	require.NoError(t, err)
	before := positionAtoms(original)
	require.Len(t, before, 2, "trkn and disk should be kept as raw atoms")

	original.Title = "Rewritten"
	destPath := dir + "/rewritten.m4b"
	require.NoError(t, mp4.WriteToFile(path, destPath, original))

	rewritten, err := mp4.ParseFull(destPath)
	require.NoError(t, err)
	assert.Equal(t, "Rewritten", rewritten.Title)
	assert.Equal(t, before, positionAtoms(rewritten))
	require.NotNil(t, rewritten.TrackNumber)
	assert.Equal(t, 5, *rewritten.TrackNumber)
	require.NotNil(t, rewritten.DiscNumber)
	assert.Equal(t, 1, *rewritten.DiscNumber)

	tags := testgen.GetM4BTags(t, destPath)
	assert.Equal(t, "5/9", tags["track"])
	assert.Equal(t, "1/3", tags["disc"])
}

// positionAtoms returns the raw trkn and disk atoms by type.
func positionAtoms(meta *mp4.Metadata) map[string][]byte {
	atoms := map[string][]byte{}
	for _, atom := range meta.UnknownAtoms {
		if typ := string(atom.Type[:]); typ == "trkn" || typ == "disk" {
			atoms[typ] = atom.Data
		}
	}
	return atoms
}
