package mediafile

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// ErrDRMProtected is returned by a parser for a file whose content is
// encrypted. Such a file is never imported; a plugin input converter can
// still produce a DRM-free copy beside it.
var ErrDRMProtected = errors.New("file is DRM-protected")

// ParsedAuthor represents an author with optional role information.
// Role is used for CBZ ComicInfo.xml creator types (writer, penciller, etc.).
// For EPUB/M4B files, Role will be empty (generic author).
type ParsedAuthor struct {
	Name string `json:"name"`
	Role string `json:"role"` // empty for generic author, or one of: writer, penciller, inker, colorist, letterer, cover_artist, editor, translator
}

// ParsedIdentifier represents an identifier parsed from file metadata.
type ParsedIdentifier struct {
	Type  string `json:"type"`  // One of the IdentifierType constants (isbn_10, isbn_13, asin, uuid, goodreads, google, other)
	Value string `json:"value"` // The identifier value
	// Source is the data source that contributed this entry when the Scan
	// merges identifiers from several origins. Empty means the collection's
	// field source applies. Never on the wire.
	Source string `json:"-"`
}

// ParsedChapter represents a chapter parsed from file metadata.
// Position fields are mutually exclusive based on file type.
type ParsedChapter struct {
	Title            string          `json:"title"`
	StartPage        *int            `json:"start_page,omitempty"`         // CBZ: 0-indexed page number
	StartTimestampMs *int64          `json:"start_timestamp_ms,omitempty"` // M4B and MP3: milliseconds from start
	Href             *string         `json:"href,omitempty"`               // EPUB: content document href
	Children         []ParsedChapter `json:"children,omitempty"`           // EPUB nesting only; CBZ, M4B and MP3 always empty
}

type ParsedMetadata struct {
	Title           string         `json:"title"`
	Subtitle        string         `json:"subtitle"` // from M4B freeform SUBTITLE atom
	Authors         []ParsedAuthor `json:"authors"`
	Narrators       []string       `json:"narrators"`
	Series          string         `json:"series"`
	SeriesNumber    *float64       `json:"series_number,omitempty"`
	SeriesNumberEnd *float64       `json:"series_number_end,omitempty"`
	// SeriesNumberUnit indicates whether SeriesNumber refers to a volume or a
	// chapter. CBZ-only — null for other formats. Valid values: "volume", "chapter".
	SeriesNumberUnit *string    `json:"series_number_unit,omitempty" tstype:"SeriesNumberUnit"`
	Genres           []string   `json:"genres"` // Genre names from file metadata
	Tags             []string   `json:"tags"`   // Tag names from file metadata
	Description      string     `json:"description"`
	Publisher        string     `json:"publisher"`
	URL              string     `json:"url"`
	ReleaseDate      *time.Time `json:"release_date,omitempty"`
	CoverMimeType    string     `json:"cover_mime_type"`
	CoverURL         string     `json:"cover_url"`
	CoverData        []byte     `json:"-"`
	CoverPage        *int       `json:"cover_page,omitempty"` // 0-indexed page number for CBZ cover, nil for other file types
	// DataSource should be a value of books.DataSource
	DataSource string `json:"-"`
	// FieldDataSources maps individual field names to the data source that provided them.
	// A Scan fills them from the winning enricher result and then the file's own
	// metadata, so each field records which of the two set it.
	// Keys are field names: "title", "subtitle", "authors", "narrators", "series",
	// "genres", "tags", "description", "publisher", "url", "releaseDate",
	// "cover", "identifiers", "language", "abridged".
	FieldDataSources map[string]string `json:"-"`
	PluginScope      string            `json:"-"`
	PluginID         string            `json:"-"`
	// Duration is the length of the audiobook (M4B and MP3 files)
	Duration time.Duration `json:"duration"`
	// BitrateBps is the audio bitrate in bits per second (M4B and MP3 files)
	BitrateBps int `json:"bitrate_bps"`
	// Codec is the audio codec with profile (M4B and MP3 files), e.g. "AAC-LC", "xHE-AAC", "MP3"
	Codec string `json:"-"`
	// SampleRateHz and Channels describe an audio file's audio, 0 when
	// unknown. Only built-in audio parsers set them.
	SampleRateHz int `json:"-"`
	Channels     int `json:"-"`
	// TrackTitle is an audio file's own title tag (MP3 TIT2, M4B ©nam),
	// which names its default chapter when the file is one Track of
	// several. For an MP3, Title is the album (TALB) instead.
	TrackTitle string `json:"-"`
	// Album is an audio file's album tag (MP3 TALB, M4B ©alb), which names
	// a File of several M4B Tracks, whose own titles name parts.
	Album string `json:"-"`
	// DiscNumber and TrackNumber are an audio file's disc and track
	// numbers from its tags (MP3 TPOS and TRCK, M4B disk and trkn), nil
	// when it has none. They order a File's Tracks.
	DiscNumber  *int `json:"-"`
	TrackNumber *int `json:"-"`
	// Language is a BCP 47 language tag (e.g., "en", "en-US", "zh-Hans")
	Language *string `json:"language,omitempty"`
	// Abridged indicates whether this is an abridged edition
	Abridged *bool `json:"abridged,omitempty"`
	// ReadingDirection is the order a Page-based File's pages run in
	// (models.ReadingDirectionLTR or models.ReadingDirectionRTL), nil when the
	// file doesn't say. Only file parsers set it: it isn't part of the plugin
	// contract.
	ReadingDirection *string `json:"-"`
	// PageCount is the number of pages (CBZ and PDF files)
	PageCount *int `json:"page_count,omitempty"`
	// WordCount is the number of words in a reflowable ebook's text (EPUB,
	// KePub, MOBI, and AZW3 files), nil when it couldn't be counted, and
	// WordCountFailed whether that was the content's fault, so trying again
	// won't help, rather than a read that failed for now. Only built-in
	// parsers set them: they aren't part of the plugin contract.
	WordCount       *int `json:"-"`
	WordCountFailed bool `json:"-"`
	// Identifiers contains file identifiers (ISBN, ASIN, etc.) parsed from metadata
	Identifiers []ParsedIdentifier `json:"identifiers"`
	// Chapters contains chapter information parsed from file metadata
	Chapters []ParsedChapter `json:"chapters"`
	// Confidence is an optional score (0-1) indicating how confident the plugin
	// is that this result matches the search query. Identify lists results
	// highest first, and a Scan applies the one result it would list first
	// among those that meet their plugin's confidence threshold.
	Confidence *float64 `json:"confidence,omitempty"`
}

// SortByConfidence orders search results by confidence, highest first. The
// sort is stable, so equal scores keep the order the results came in, which
// is the plugin order and then each plugin's own, and unscored results go
// after every scored one. Identify lists results in this order, and a Scan
// applies the first one that meets its plugin's threshold, so both rank with
// this one rule.
func SortByConfidence[T any](results []T, confidence func(T) *float64) {
	slices.SortStableFunc(results, func(a, b T) int {
		return compareConfidence(confidence(b), confidence(a))
	})
}

// compareConfidence orders search result confidence scores ascending,
// treating a missing score as lower than any present one.
func compareConfidence(a, b *float64) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return -1
	case b == nil:
		return 1
	case *a < *b:
		return -1
	case *a > *b:
		return 1
	}
	return 0
}

func (m *ParsedMetadata) String() string {
	authorNames := make([]string, len(m.Authors))
	for i, a := range m.Authors {
		if a.Role != "" {
			authorNames[i] = fmt.Sprintf("%s (%s)", a.Name, a.Role)
		} else {
			authorNames[i] = a.Name
		}
	}
	return fmt.Sprintf("Title:           %s\nAuthor(s):       %v\nNarrator(s):     %v\nHas Cover Data:  %v\nCover Mime Type: %s\nData Source:     %s", m.Title, strings.Join(authorNames, ", "), m.Narrators, len(m.CoverData) > 0, m.CoverMimeType, m.DataSource)
}

// SourceForField returns the data source for a specific field.
// If a per-field source is set, it returns that; otherwise falls back to DataSource.
func (m *ParsedMetadata) SourceForField(field string) string {
	if m.FieldDataSources != nil {
		if src, ok := m.FieldDataSources[field]; ok {
			return src
		}
	}
	return m.DataSource
}

func (m *ParsedMetadata) CoverExtension() string {
	ext := ""
	switch m.CoverMimeType {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	}
	return ext
}
