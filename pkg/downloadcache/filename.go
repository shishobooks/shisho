package downloadcache

import (
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/shishobooks/shisho/pkg/filegen"
	"github.com/shishobooks/shisho/pkg/filenames"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/seriesnum"
)

// volumePattern matches volume indicators in titles (e.g., "v1", "V2",
// "vol. 3", "v1.5"), with a range's end ("v1-3").
var volumePattern = regexp.MustCompile(`(?i)\bv(?:ol\.?)?\s*\d+(?:\.\d+)?(?:-\d+(?:\.\d+)?)?`)

// chapterPattern matches the chapter number a normalized CBZ title ends
// with ("c5", "c5.5", "c5-7"). Only at the end, and only lowercase, so a
// word such as "C3PO" isn't one.
var chapterPattern = regexp.MustCompile(`\bc\d+(?:\.\d+)?(?:-\d+(?:\.\d+)?)?$`)

// numberPattern matches each number within a volume or chapter match, with
// its fraction.
var numberPattern = regexp.MustCompile(`\d+(?:\.\d+)?`)

// padVolumeNumber pads the volume and chapter numbers in a title to width
// digits, whatever they were written with, so "Manga v1" becomes "Manga v01"
// with a width of 2, and an old "Manga v010" becomes "Manga v10". A width of
// 0, for a book in no series, leaves the title as it is.
func padVolumeNumber(title string, width int) string {
	if width == 0 {
		return title
	}
	pad := func(match string) string {
		return numberPattern.ReplaceAllStringFunc(match, func(number string) string {
			whole, fraction, hasFraction := strings.Cut(number, ".")
			if whole = strings.TrimLeft(whole, "0"); whole == "" {
				whole = "0"
			}
			whole = padDigits(whole, width)
			if hasFraction {
				return whole + "." + fraction
			}
			return whole
		})
	}
	title = volumePattern.ReplaceAllStringFunc(title, pad)
	return chapterPattern.ReplaceAllStringFunc(title, pad)
}

// padSeriesNumber formats a series number with its whole part padded to at
// least width digits (seriesNumberWidth): 2 becomes "02" and 1.5 "01.5" with
// a width of 2.
func padSeriesNumber(n float64, width int) string {
	if n == 0 {
		// Negative zero formats as "-0".
		n = 0
	}
	formatted := seriesnum.FormatRange(n, nil)
	if n < 0 {
		return formatted
	}
	whole, fraction, _ := strings.Cut(formatted, ".")
	whole = padDigits(whole, width)
	if fraction != "" {
		return whole + "." + fraction
	}
	return whole
}

// padDigits left-pads digits with zeros to width.
func padDigits(digits string, width int) string {
	if len(digits) >= width {
		return digits
	}
	return strings.Repeat("0", width-len(digits)) + digits
}

// seriesNumberWidth is how many digits a book's series numbers are padded to
// in its download name: as many as the whole part of the highest number in
// membership's series has, counting the book's own numbers too. A series' files then sort in order by
// name, and a trilogy's are named 1 to 3 rather than 001 to 003. A file
// downloaded before the series reached 10 or 100 keeps its shorter name,
// which file managers that sort numbers by value still order correctly.
func seriesNumberWidth(membership *models.BookSeries) int {
	width := 1
	for _, n := range []*float64{membership.SeriesHighestNumber, membership.SeriesNumber, membership.SeriesNumberEnd} {
		if n != nil && *n >= 1 {
			width = max(width, len(strconv.FormatFloat(math.Floor(*n), 'f', 0, 64)))
		}
	}
	return width
}

// DownloadFilenames returns the name a file delivered as deliveredType
// downloads under. Every delivered File Type has the same shape:
//
//	Author - Series 2 - Title.ext
//	Author - Series 2 - Title (Narrator).m4b
//
// The series number, and a volume number in the title, are padded to the
// series' width (seriesNumberWidth). A part that is empty after sanitizing
// is left out, and a name too long for a filesystem is shortened. The
// series part is left out when the title carries its own volume marker,
// unless the book is an omnibus, whose range the title cannot show. Every part goes through
// filenames.Clean, and a KePub's through filenames.CleanASCII. A
// title that sanitizes to nothing, such as a Japanese title in a KePub,
// becomes "File <file ID>", so the name is never empty and two files of one
// book never share it.
//
// It also returns the same name in ASCII alone, for the clients that ignore
// a UTF-8 one. That name is built from the same parts with the KePub
// character rules, so it matches a KePub's name and falls back to
// "File <file ID>" the same way.
//
// The name is only the Content-Disposition name: the download cache keys its
// files on the file ID, delivered File Type, and fingerprint, so changing the
// name regenerates nothing.
func DownloadFilenames(book *models.Book, file *models.File, deliveredType string) (name, ascii string) {
	ascii = buildDownloadFilename(book, file, deliveredType, filenames.CleanASCII)
	if deliveredType == models.FileTypeKePub {
		return ascii, ascii
	}
	return buildDownloadFilename(book, file, deliveredType, filenames.Clean), ascii
}

// OriginalFilenames returns the name an Original File downloads under, and
// the same name in ASCII alone, the way DownloadFilenames does, with ext
// (including its dot) as the extension. A main File's name has the same
// parts as its Generated File's. A supplement's is its book's name with the
// supplement's own name after it, its Name or else its filename, so a
// book's files sort together:
//
//	Author - Series 2 - Title - Supplement.pdf
//
// A supplement name that sanitizes to nothing becomes "File <file ID>".
func OriginalFilenames(book *models.Book, file *models.File, ext string) (name, ascii string) {
	parts := filenameParts{titleSource: file.ResolveTitle(book.Title), narrators: true}
	if file.FileRole == models.FileRoleSupplement {
		parts = filenameParts{titleSource: book.Title, supplement: supplementName(book, file)}
	}
	ascii = buildFilename(book, file, parts, ext, filenames.CleanASCII)
	if file.FileType == models.FileTypeKePub {
		// A KePub's name is Kobo-safe, as a Generated one's is.
		return ascii, ascii
	}
	return buildFilename(book, file, parts, ext, filenames.Clean), ascii
}

// supplementName returns a supplement's own part of its download name: the
// name the user set, or else its filename without the extension, as
// File.ResolveDisplayName labels it. A filename that starts with the book's
// title, as a supplement beside the book's file at a library's root does,
// loses it, since the name already starts with the title.
func supplementName(book *models.Book, file *models.File) string {
	if file.HasName() && file.NameSource != nil && *file.NameSource == models.DataSourceManual {
		return *file.Name
	}
	base := filepath.Base(file.Filepath)
	stem := strings.TrimSuffix(base, models.FileExtensionForPath(base))
	if n := titlePrefixLength(stem, strings.TrimSpace(book.Title)); n > 0 && n < len(stem) && strings.ContainsRune(" -_.", rune(stem[n])) {
		if rest := strings.TrimLeft(stem[n:], " -_."); rest != "" {
			return rest
		}
	}
	return stem
}

// titleRunPattern splits a title into runs of digits and runs of the rest.
var titleRunPattern = regexp.MustCompile(`\d+|\D+`)

// titlePrefixLength is the length of the start of stem that is title, case
// aside and each whole number with any leading zeros, as a CBZ's filename
// keeps the padding its normalized title drops ("Saga v001" for "Saga v1"),
// or 0 when stem doesn't start with title. A fraction's digits match only as
// written, since "1.05" isn't "1.5".
func titlePrefixLength(stem, title string) int {
	if title == "" {
		return 0
	}
	var pattern strings.Builder
	pattern.WriteString("(?i)^")
	prev := ""
	for _, run := range titleRunPattern.FindAllString(title, -1) {
		fraction := strings.HasSuffix(prev, ".")
		prev = run
		if !isDigit(run[0]) || fraction {
			pattern.WriteString(regexp.QuoteMeta(run))
		} else if digits := strings.TrimLeft(run, "0"); digits != "" {
			pattern.WriteString("0*" + digits)
		} else {
			pattern.WriteString("0+")
		}
	}
	loc := regexp.MustCompile(pattern.String()).FindStringIndex(stem)
	if loc == nil {
		return 0
	}
	// A number the title ends with matches only a whole number: "Saga v1"
	// isn't the start of "Saga v12" or "Saga v1.5".
	if n := loc[1]; isDigit(title[len(title)-1]) && n < len(stem) {
		if isDigit(stem[n]) || (stem[n] == '.' && n+1 < len(stem) && isDigit(stem[n+1])) {
			return 0
		}
	}
	return loc[1]
}

func isDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

// filenameParts is what a download name is built from beyond the book's
// author and series.
type filenameParts struct {
	// titleSource is the title before sanitizing.
	titleSource string
	// supplement is a supplement's own name, or "" for a main File.
	supplement string
	// narrators adds the File's first narrator.
	narrators bool
}

// buildDownloadFilename builds a Generated File's download name with clean
// applied to each part.
func buildDownloadFilename(book *models.Book, file *models.File, deliveredType string, clean func(string) string) string {
	parts := filenameParts{titleSource: file.ResolveTitle(book.Title), narrators: true}
	return buildFilename(book, file, parts, "."+DeliveredExtension(file, deliveredType), clean)
}

// DeliveredExtension is the extension, without its dot, of file delivered as
// deliveredType: a zip for an MP3 File of several Tracks, which is
// delivered as a zip of them, and the delivered File Type's otherwise.
func DeliveredExtension(file *models.File, deliveredType string) string {
	if filegen.GeneratesTrackZip(file, deliveredType) {
		return "zip"
	}
	return models.DeliveredFileTypeExtension(deliveredType)
}

// buildFilename builds a download name from parts with clean applied to
// each, and ext, including its dot, as the extension.
func buildFilename(book *models.Book, file *models.File, parts filenameParts, ext string, clean func(string) string) string {
	titleSource := parts.titleSource
	seriesName, membership := getFirstSeries(book)
	width := 0
	if membership != nil {
		width = seriesNumberWidth(membership)
	}

	// Pad volume numbers for sorting, then sanitize.
	title := clean(padVolumeNumber(titleSource, width))
	supplement := ""
	if parts.supplement != "" || file.FileRole == models.FileRoleSupplement {
		supplement = clean(parts.supplement)
		if supplement == "" {
			supplement = fmt.Sprintf("File %d", file.ID)
		}
	} else if title == "" {
		title = fmt.Sprintf("File %d", file.ID)
	}

	author := clean(getFirstAuthorName(book))
	narrator := ""
	if parts.narrators {
		narrator = clean(getFirstNarratorName(file))
	}

	// A title volume marker suppresses a redundant single position, but an
	// omnibus still needs its complete range represented in the filename.
	seriesName = clean(seriesName)
	titleHasVolume := volumePattern.MatchString(titleSource)
	if seriesName == "" || (titleHasVolume && membership.SeriesNumberEnd == nil) {
		seriesName = ""
	} else if membership.SeriesNumber != nil {
		seriesName += " " + padSeriesNumber(*membership.SeriesNumber, width)
		if membership.SeriesNumberEnd != nil {
			seriesName += "-" + padSeriesNumber(*membership.SeriesNumberEnd, width)
		}
	}

	ext = clean(ext)
	stem := func() string {
		var parts []string
		for _, part := range []string{author, seriesName, title, supplement} {
			if part != "" {
				parts = append(parts, part)
			}
		}
		name := strings.Join(parts, " - ")
		if narrator != "" {
			name += " (" + narrator + ")"
		}
		return name
	}
	// Shorten a name too long for a filesystem: the title and a
	// supplement's name down to short stubs first, then the series, author,
	// and narrator, and then the title and supplement name the rest of the
	// way.
	budget := maxFilenameBytes - len(ext)
	for _, cut := range []struct {
		part *string
		keep int
	}{{&title, minTitleBytes}, {&supplement, minTitleBytes}, {&seriesName, 0}, {&author, 0}, {&narrator, 0}, {&title, 1}, {&supplement, 1}} {
		if over := len(stem()) - budget; over > 0 {
			*cut.part = truncateBytes(*cut.part, max(len(*cut.part)-over, cut.keep))
		}
	}

	name := strings.TrimLeft(stem(), ". ")
	if name == "" {
		name = fmt.Sprintf("File %d", file.ID)
	}
	if windowsReservedNames[strings.ToUpper(name)] {
		name = "_" + name
	}
	return name + ext
}

const (
	// maxFilenameBytes keeps a download name under the 255-byte limit of
	// common filesystems, with room for a client's " (1)" suffix.
	maxFilenameBytes = 240
	// minTitleBytes is how much of the title shortening keeps before it
	// cuts the other parts.
	minTitleBytes = 48
)

// truncateBytes shortens s to at most n bytes at a character boundary, and
// trims the spaces and punctuation a cut leaves at its end.
func truncateBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return strings.TrimRight(s[:n], " -,.")
}

// windowsReservedNames are the names Windows reserves for devices. A file
// named one of them, with any extension, cannot be saved there.
var windowsReservedNames = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// getFirstAuthorName returns the name of the first author by sort order.
// Returns empty string if no authors.
func getFirstAuthorName(book *models.Book) string {
	if len(book.Authors) == 0 {
		return ""
	}

	// Sort authors by SortOrder
	authors := make([]*models.Author, len(book.Authors))
	copy(authors, book.Authors)
	sort.Slice(authors, func(i, j int) bool {
		return authors[i].SortOrder < authors[j].SortOrder
	})

	first := authors[0]
	if first.Person != nil {
		return first.Person.Name
	}
	return ""
}

// getFirstNarratorName returns the name of the first narrator by sort order.
// Returns empty string if no narrators.
func getFirstNarratorName(file *models.File) string {
	if len(file.Narrators) == 0 {
		return ""
	}

	// Sort narrators by SortOrder
	narrators := make([]*models.Narrator, len(file.Narrators))
	copy(narrators, file.Narrators)
	sort.Slice(narrators, func(i, j int) bool {
		return narrators[i].SortOrder < narrators[j].SortOrder
	})

	first := narrators[0]
	if first.Person != nil {
		return first.Person.Name
	}
	return ""
}

// getFirstSeries returns the name and membership of the first series by sort
// order. Returns an empty name and nil membership if there is no series.
func getFirstSeries(book *models.Book) (string, *models.BookSeries) {
	if len(book.BookSeries) == 0 {
		return "", nil
	}

	// Sort series by SortOrder
	series := make([]*models.BookSeries, len(book.BookSeries))
	copy(series, book.BookSeries)
	sort.Slice(series, func(i, j int) bool {
		return series[i].SortOrder < series[j].SortOrder
	})

	first := series[0]
	if first.Series != nil {
		return first.Series.Name, first
	}
	return "", nil
}
