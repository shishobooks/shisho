package downloadcache

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"slices"
	"sort"
	"time"

	"github.com/shishobooks/shisho/pkg/covers"
	"github.com/shishobooks/shisho/pkg/models"
)

// GeneratorVersion is a cache-busting token incorporated into every fingerprint.
// Bump this when a generator's output changes in a way that existing cached
// files no longer reflect — e.g. a bug fix that affects the bytes produced
// for the same input. Without bumping, the cache would keep serving stale
// files that were generated before the fix.
//
// Version history:
//   - 1: initial.
//   - 2: OPF regeneration preserves the Dublin Core namespace
//     (pkg/filegen/epub.go). Pre-v2 cached EPUBs have `<title>` without a
//     namespace, which strict readers (foliate-js, some e-readers) reject.
//   - 3: EPUB downloads write renamed and deleted chapters into the nav
//     document and NCX (pkg/filegen/epub_toc.go).
//   - 4: MOBI and AZW3 downloads write renamed and deleted chapters into
//     the NCX index (pkg/filegen/mobi_toc.go).
//   - 5: Generated files pass epubcheck: KePubs declare kobo.js and mark
//     EPUB 3 documents scripted (pkg/kepub/opf.go), KePubs from CBZ give
//     the NCX the OPF's identifier (pkg/fixedlayout/cbz.go), and EPUB 3 downloads
//     gain a missing nav document and modified date
//     (pkg/filegen/epub_repair.go).
//   - 6: CBZ and KePub-from-CBZ pages keep their gray levels and color
//     (pkg/fixedlayout/cbz.go): no 16-level reduction, and no conversion of
//     mostly gray pages to gray. Pages are resized by area averaging
//     (pkg/fixedlayout/resize.go).
//   - 7: CBZ downloads write chapters as folders of pages
//     (pkg/cbz/chapterlayout.go).
//   - 8: Each File Type a File is delivered as has its own cache entry
//     (pkg/downloadcache/metadata.go), so entries cached under the old
//     names are abandoned.
//   - 9: Fingerprints carry the File's own File Type (SourceFileType), so a
//     File reclassified as KePub misses what was cached while it was an
//     EPUB.
//   - 10: MOBI and AZW3 downloads are marked as personal documents (PDOC),
//     and fixed-layout AZW3s carry the comic EXTH records
//     (pkg/mobi/write.go, pkg/mobi/kf8_write.go).
//   - 11: AZW3 downloads of a right to left EPUB carry the page direction
//     record, a fixed-layout one also the comic writing mode, and an EPUB's
//     own primary-writing-mode carries over (pkg/filegen/kindle_azw3.go,
//     pkg/mobi/kf8_write.go).
//   - 12: KePubs read elements written with a namespace prefix, such as
//     opf: or s:, by their local name (pkg/kepub): a package document of
//     <opf:item>s gets its content documents' spans, its cover's
//     cover-image property, and kobo.js, prefixed elements in content
//     documents get spans as unprefixed ones do, and a self-closed prefixed
//     head is closed by its own name.
//   - 13: M4B downloads write the publisher, release date, URL, and ISBN,
//     a QuickTime chapter track when the source has none, chapters that
//     start after 0 where they start, and ffmpeg's chpl layout (pkg/mp4,
//     pkg/filegen/m4b.go); MP3 downloads write the URL, the people and
//     publishing Shisho holds, and no chapters a user cleared
//     (pkg/filegen/mp3.go); CBZ downloads keep their entries' dates
//     (pkg/filegen/cbz.go).
//   - 14: EPUB downloads pick the main title and subtitle as a scan does,
//     write Shisho's subtitle over the source's own rather than over the
//     second title, drop the imprint and its refinements with a replaced
//     publisher, and keep their NCX naming the unique identifier when
//     Shisho's ISBN replaces it (pkg/filegen/epub.go, epub_toc.go); CBZ
//     downloads drop the imprint with a replaced publisher and keep the
//     ComicInfo elements, page attributes, and namespace declarations the
//     generator has no field for, such as Notes and Bookmark
//     (pkg/filegen/cbz.go); PDF downloads whose outline is gone stop opening
//     on it (pkg/filegen/pdf.go); AZW3 conversions keep a cleared language
//     neutral, and MOBI and AZW3 downloads drop the second ASIN record's
//     copy of an ASIN they drop (pkg/mobi/write.go).
const GeneratorVersion = 14

// Fingerprint represents the metadata that affects file generation.
// Changes to any of these fields should invalidate the cached file.
type Fingerprint struct {
	GeneratorVersion int                     `json:"generator_version"`
	Title            string                  `json:"title"`
	Subtitle         *string                 `json:"subtitle,omitempty"`
	Description      *string                 `json:"description,omitempty"`
	Authors          []FingerprintAuthor     `json:"authors"`
	Narrators        []FingerprintNarrator   `json:"narrators"`
	Series           []FingerprintSeries     `json:"series"`
	Genres           []string                `json:"genres"`
	Tags             []string                `json:"tags"`
	Identifiers      []FingerprintIdentifier `json:"identifiers,omitempty"`
	URL              *string                 `json:"url,omitempty"`
	Publisher        *string                 `json:"publisher,omitempty"`
	ReleaseDate      *time.Time              `json:"release_date,omitempty"`
	Cover            *FingerprintCover       `json:"cover,omitempty"`
	CoverPage        *int                    `json:"cover_page,omitempty"` // For page-based files (CBZ, PDF): page index of cover
	Chapters         []FingerprintChapter    `json:"chapters,omitempty"`
	// Cleared names the fields the user cleared (models.ClearedFieldsOf),
	// setting them apart from fields that were never found, whose download
	// keeps the source's own value. It is left out when nothing is cleared,
	// so those Files keep the fingerprint they had before clears counted.
	Cleared []string `json:"cleared,omitempty"`
	// IdentifiersReplaced does the same for identifiers an M4B holds and
	// Shisho doesn't, once a user, sidecar, or plugin set the File's.
	IdentifiersReplaced bool      `json:"identifiers_replaced,omitempty"`
	Format              string    `json:"format,omitempty"` // Delivered File Type
	SourceFileType      string    `json:"source_file_type"` // The File's own File Type
	Name                *string   `json:"name,omitempty"`   // File name (edition name)
	Language            *string   `json:"language,omitempty"`
	Abridged            *bool     `json:"abridged,omitempty"`
	ReadingDirection    *string   `json:"reading_direction,omitempty"`
	SourceModTime       time.Time `json:"source_mod_time"`
	SourceSize          int64     `json:"source_size"`
	// Tracks is set only for a File of several Tracks, every one of which
	// its Generated File is made from, so a File of one Track keeps the
	// fingerprint it had before Tracks were fingerprinted.
	Tracks []FingerprintTrack `json:"tracks,omitempty"`
}

// FingerprintTrack is one Track of a File, in play order: its path, the
// size and modified time of what is on disk there, and what the Scan read
// from it that a Generated File is made with: its length places chapters,
// its format decides whether a join copies, and its title names a zip entry.
type FingerprintTrack struct {
	Path            string    `json:"path"`
	Size            int64     `json:"size"`
	ModTime         time.Time `json:"mod_time"`
	DurationSeconds float64   `json:"duration_seconds,omitempty"`
	Title           *string   `json:"title,omitempty"`
	Codec           *string   `json:"codec,omitempty"`
	SampleRateHz    *int      `json:"sample_rate_hz,omitempty"`
	Channels        *int      `json:"channels,omitempty"`
	BitrateBps      *int      `json:"bitrate_bps,omitempty"`
}

// FingerprintAuthor represents author information for fingerprinting.
type FingerprintAuthor struct {
	Name      string  `json:"name"`
	Role      *string `json:"role,omitempty"` // CBZ author role (writer, penciller, etc.)
	SortOrder int     `json:"sort_order"`
}

// FingerprintNarrator represents narrator information for fingerprinting.
type FingerprintNarrator struct {
	Name      string `json:"name"`
	SortOrder int    `json:"sort_order"`
}

// FingerprintSeries represents series information for fingerprinting.
type FingerprintSeries struct {
	Name      string   `json:"name"`
	Number    *float64 `json:"number,omitempty"`
	NumberEnd *float64 `json:"number_end,omitempty"`
	SortOrder int      `json:"sort_order"`
}

// FingerprintIdentifier represents identifier information for fingerprinting.
type FingerprintIdentifier struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

// FingerprintChapter represents chapter information for fingerprinting.
type FingerprintChapter struct {
	Title            string               `json:"title"`
	SortOrder        int                  `json:"sort_order"`
	StartPage        *int                 `json:"start_page,omitempty"`
	StartTimestampMs *int64               `json:"start_timestamp_ms,omitempty"`
	Href             *string              `json:"href,omitempty"`
	Children         []FingerprintChapter `json:"children,omitempty"`
}

// FingerprintCover represents cover image information for fingerprinting.
type FingerprintCover struct {
	Path     string    `json:"path"`
	MimeType string    `json:"mime_type"`
	ModTime  time.Time `json:"mod_time"`
}

// chapterNaturalLess returns a less function for sorting chapters by their
// natural position field, matching how pkg/filegen writes chapters on download:
// CBZ/PDF by StartPage, audiobooks (M4B, MP3) by StartTimestampMs, everything
// else by SortOrder. Ties break on SortOrder so the result is stable.
func chapterNaturalLess(chapters []*models.Chapter, fileType string) func(i, j int) bool {
	switch {
	case fileType == models.FileTypeCBZ || fileType == models.FileTypePDF:
		return func(i, j int) bool {
			ai := 0
			if chapters[i].StartPage != nil {
				ai = *chapters[i].StartPage
			}
			aj := 0
			if chapters[j].StartPage != nil {
				aj = *chapters[j].StartPage
			}
			if ai != aj {
				return ai < aj
			}
			return chapters[i].SortOrder < chapters[j].SortOrder
		}
	case models.IsAudiobookFileType(fileType):
		return func(i, j int) bool {
			var ai int64
			if chapters[i].StartTimestampMs != nil {
				ai = *chapters[i].StartTimestampMs
			}
			var aj int64
			if chapters[j].StartTimestampMs != nil {
				aj = *chapters[j].StartTimestampMs
			}
			if ai != aj {
				return ai < aj
			}
			return chapters[i].SortOrder < chapters[j].SortOrder
		}
	default:
		return func(i, j int) bool {
			return chapters[i].SortOrder < chapters[j].SortOrder
		}
	}
}

// convertChaptersToFingerprint recursively converts model chapters to fingerprint
// format, sorting by the natural position field for the given file type so the
// fingerprint reflects the same order the file generator will emit. The
// FingerprintChapter.SortOrder field is re-derived from the sorted index so it
// matches the array position regardless of drift in the DB's sort_order column.
func convertChaptersToFingerprint(chapters []*models.Chapter, fileType string) []FingerprintChapter {
	if len(chapters) == 0 {
		return []FingerprintChapter{}
	}
	sorted := make([]*models.Chapter, len(chapters))
	copy(sorted, chapters)
	sort.SliceStable(sorted, chapterNaturalLess(sorted, fileType))

	result := make([]FingerprintChapter, len(sorted))
	for i, ch := range sorted {
		result[i] = FingerprintChapter{
			Title:            ch.Title,
			SortOrder:        i, // re-derive from sorted position for stability
			StartPage:        ch.StartPage,
			StartTimestampMs: ch.StartTimestampMs,
			Href:             ch.Href,
			Children:         convertChaptersToFingerprint(ch.Children, fileType),
		}
	}
	return result
}

// ComputeFingerprint creates a fingerprint from a book and file. The file
// needs Narrators, Identifiers, and Publisher loaded (RetrieveFile is not
// enough); a relation that is not loaded silently drops out of the
// fingerprint, so a stale cached download can be served.
func ComputeFingerprint(book *models.Book, file *models.File) (*Fingerprint, error) {
	fp := &Fingerprint{
		GeneratorVersion: GeneratorVersion,
		Title:            book.Title,
		Subtitle:         book.Subtitle,
		Description:      book.Description,
		Authors:          make([]FingerprintAuthor, 0),
		Narrators:        make([]FingerprintNarrator, 0),
		Series:           make([]FingerprintSeries, 0),
		Genres:           make([]string, 0),
		Tags:             make([]string, 0),
		Identifiers:      make([]FingerprintIdentifier, 0),
	}

	// Stat the source file so the fingerprint changes when the file is replaced on disk.
	if file != nil && file.Filepath != "" {
		if info, err := os.Stat(file.Filepath); err == nil {
			fp.SourceModTime = info.ModTime()
			fp.SourceSize = info.Size()
		}
	}

	if file.IsMultiTrack() {
		tracks := slices.Clone(file.Tracks)
		models.SortTracks(tracks)
		for _, t := range tracks {
			track := FingerprintTrack{
				Path: t.Filepath, DurationSeconds: t.DurationSeconds, Title: t.Title,
				Codec: t.Codec, SampleRateHz: t.SampleRateHz, Channels: t.Channels, BitrateBps: t.BitrateBps,
			}
			if info, err := os.Stat(t.Filepath); err == nil {
				track.Size = info.Size()
				track.ModTime = info.ModTime()
			}
			fp.Tracks = append(fp.Tracks, track)
		}
	}

	// Add file-level metadata
	if file != nil {
		fp.SourceFileType = file.FileType
		fp.URL = file.URL
		fp.ReleaseDate = file.ReleaseDate
		fp.Name = file.Name
		if file.Publisher != nil {
			fp.Publisher = &file.Publisher.Name
		}
		fp.Language = file.Language
		fp.Abridged = file.Abridged
		fp.ReadingDirection = file.ReadingDirection
	}

	// Add authors sorted by SortOrder for consistent fingerprinting
	if len(book.Authors) > 0 {
		authors := make([]*models.Author, len(book.Authors))
		copy(authors, book.Authors)
		sort.Slice(authors, func(i, j int) bool {
			return authors[i].SortOrder < authors[j].SortOrder
		})
		for _, a := range authors {
			if a.Person != nil {
				fp.Authors = append(fp.Authors, FingerprintAuthor{
					Name:      a.Person.Name,
					Role:      a.Role,
					SortOrder: a.SortOrder,
				})
			}
		}
	}

	// Add narrators sorted by SortOrder for consistent fingerprinting (from file)
	if file != nil && len(file.Narrators) > 0 {
		narrators := make([]*models.Narrator, len(file.Narrators))
		copy(narrators, file.Narrators)
		sort.Slice(narrators, func(i, j int) bool {
			return narrators[i].SortOrder < narrators[j].SortOrder
		})
		for _, n := range narrators {
			if n.Person != nil {
				fp.Narrators = append(fp.Narrators, FingerprintNarrator{
					Name:      n.Person.Name,
					SortOrder: n.SortOrder,
				})
			}
		}
	}

	// Add identifiers sorted by type then value for consistent fingerprinting (from file)
	if file != nil && len(file.Identifiers) > 0 {
		identifiers := make([]*models.FileIdentifier, len(file.Identifiers))
		copy(identifiers, file.Identifiers)
		sort.Slice(identifiers, func(i, j int) bool {
			if identifiers[i].Type != identifiers[j].Type {
				return identifiers[i].Type < identifiers[j].Type
			}
			return identifiers[i].Value < identifiers[j].Value
		})
		for _, id := range identifiers {
			fp.Identifiers = append(fp.Identifiers, FingerprintIdentifier{
				Type:  id.Type,
				Value: id.Value,
			})
		}
	}

	// Add series sorted by SortOrder for consistent fingerprinting
	if len(book.BookSeries) > 0 {
		series := make([]*models.BookSeries, len(book.BookSeries))
		copy(series, book.BookSeries)
		sort.Slice(series, func(i, j int) bool {
			return series[i].SortOrder < series[j].SortOrder
		})
		for _, s := range series {
			if s.Series != nil {
				fp.Series = append(fp.Series, FingerprintSeries{
					Name:      s.Series.Name,
					Number:    s.SeriesNumber,
					NumberEnd: s.SeriesNumberEnd,
					SortOrder: s.SortOrder,
				})
			}
		}
	}

	// Add genres (sorted for consistent fingerprinting)
	if len(book.BookGenres) > 0 {
		for _, bg := range book.BookGenres {
			if bg.Genre != nil {
				fp.Genres = append(fp.Genres, bg.Genre.Name)
			}
		}
		sort.Strings(fp.Genres)
	}

	// Add tags (sorted for consistent fingerprinting)
	if len(book.BookTags) > 0 {
		for _, bt := range book.BookTags {
			if bt.Tag != nil {
				fp.Tags = append(fp.Tags, bt.Tag.Name)
			}
		}
		sort.Strings(fp.Tags)
	}

	// Add cover information if present. CoverImageFilename stores only the
	// filename; resolve it via the file's parent dir (where the cover always
	// lives for both directory-backed and root-level books) so Stat sees the
	// real file for modtime.
	if file.CoverImageFilename != nil && *file.CoverImageFilename != "" {
		coverPath := covers.FileCoverPath(file)
		mimeType := ""
		if file.CoverMimeType != nil {
			mimeType = *file.CoverMimeType
		}

		var modTime time.Time
		if info, err := os.Stat(coverPath); err == nil {
			modTime = info.ModTime()
		}

		fp.Cover = &FingerprintCover{
			Path:     coverPath,
			MimeType: mimeType,
			ModTime:  modTime,
		}
	}

	// Add cover page for page-based files (CBZ, PDF)
	if file.CoverPage != nil {
		fp.CoverPage = file.CoverPage
	}

	// Add chapters, sorted by natural position so the fingerprint matches
	// the order the file generator will emit on download.
	fileType := ""
	if file != nil {
		fileType = file.FileType
	}
	if file != nil && len(file.Chapters) > 0 {
		fp.Chapters = convertChaptersToFingerprint(file.Chapters, fileType)
	} else {
		fp.Chapters = []FingerprintChapter{}
	}
	fp.Cleared = models.ClearedFieldsOf(book, file).Names()
	fp.IdentifiersReplaced = file.IdentifiersReplaced()

	return fp, nil
}

// Hash computes a SHA256 hash of the fingerprint.
func (fp *Fingerprint) Hash() (string, error) {
	data, err := json.Marshal(fp)
	if err != nil {
		return "", err
	}

	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:]), nil
}

// Equal compares two fingerprints for equality.
func (fp *Fingerprint) Equal(other *Fingerprint) bool {
	if fp == nil && other == nil {
		return true
	}
	if fp == nil || other == nil {
		return false
	}

	hash1, err1 := fp.Hash()
	hash2, err2 := other.Hash()

	if err1 != nil || err2 != nil {
		return false
	}

	return hash1 == hash2
}
