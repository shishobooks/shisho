package historyimport

import (
	"bufio"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
)

// ErrNotAnExport refuses a file that isn't a Goodreads or StoryGraph
// export, by its header row.
var ErrNotAnExport = errors.New("not a goodreads or storygraph export")

// ErrTooManyPasses refuses an export whose rows stand for more
// Read-throughs than any reader's history holds, so an upload of a few
// bytes can't make the server hold millions.
var ErrTooManyPasses = errors.New("the export stands for too many read-throughs")

// ReadCountError refuses an export with a book whose read count is more
// times than anyone reads one book, rather than bringing in fewer.
type ReadCountError struct {
	Title string
	Count int
}

func (e *ReadCountError) Error() string {
	return fmt.Sprintf("%q has a read count of %d", e.Title, e.Count)
}

// export is a parsed export: the service it came from and its rows, one
// per book, in the file's order.
type export struct {
	service string
	rows    []models.HistoryImportRowData
}

// parser turns one service's export into rows. Each reads a record by its
// header's column names.
type parser struct {
	service string
	// required are the columns whose presence says the file is this
	// service's export.
	required []string
	row      func(rec record) models.HistoryImportRowData
	// finish runs over every row once they're read, with each row's
	// record, for what depends on the others, such as to-read order.
	finish func(rows []models.HistoryImportRowData, recs []record)
}

var parsers = []parser{
	{
		service:  models.HistoryImportServiceGoodreads,
		required: []string{"Book Id", "Title", "Author", "Exclusive Shelf", "My Rating", "Date Read"},
		row:      goodreadsRow,
		finish:   goodreadsExclusiveShelves,
	},
	{
		service:  models.HistoryImportServiceStoryGraph,
		required: []string{"Title", "Authors", "ISBN/UID", "Read Status", "Star Rating", "Dates Read"},
		row:      storyGraphRow,
		finish:   storyGraphToReadOrder,
	},
}

// record is one CSV record, read by column name.
type record struct {
	columns map[string]int
	values  []string
}

func (r record) get(name string) string {
	i, ok := r.columns[name]
	if !ok || i >= len(r.values) {
		return ""
	}
	return strings.TrimSpace(r.values[i])
}

// parseExport reads r as a Goodreads or StoryGraph export, telling which by
// its header row, and refuses anything else with ErrNotAnExport.
func parseExport(r io.Reader) (*export, error) {
	// A byte order mark goes before the CSV reader sees it, so a quoted
	// first header still reads as its name.
	buffered := bufio.NewReader(r)
	if bom, err := buffered.Peek(len(utf8BOM)); err == nil && string(bom) == utf8BOM {
		if _, err := buffered.Discard(len(utf8BOM)); err != nil {
			return nil, errors.WithStack(err)
		}
	}
	reader := csv.NewReader(buffered)
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	header, err := reader.Read()
	if err != nil {
		// An empty file, or one that isn't CSV, isn't an export.
		return nil, csvError(err)
	}
	columns := make(map[string]int, len(header))
	for i, name := range header {
		name = strings.TrimSpace(name)
		if _, seen := columns[name]; !seen {
			columns[name] = i
		}
	}
	var p *parser
	for i := range parsers {
		if hasColumns(columns, parsers[i].required) {
			p = &parsers[i]
			break
		}
	}
	if p == nil {
		return nil, ErrNotAnExport
	}
	out := &export{service: p.service}
	var recs []record
	total := 0
	for {
		values, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, csvError(err)
		}
		rec := record{columns: columns, values: values}
		if count := atoi(rec.get("Read Count")); count > maxReadCount {
			return nil, &ReadCountError{Title: rec.get("Title"), Count: count}
		}
		row := p.row(rec)
		if row.Title == "" {
			continue
		}
		total += len(row.Passes)
		if total > maxPasses {
			return nil, ErrTooManyPasses
		}
		out.rows = append(out.rows, row)
		recs = append(recs, rec)
	}
	if p.finish != nil {
		p.finish(out.rows, recs)
	}
	return out, nil
}

const utf8BOM = "\ufeff"

// csvError is what a failure to read the export means: a file that ends
// before its header or isn't CSV isn't an export, and a failure to read the
// upload itself is the server's.
func csvError(err error) error {
	var parseErr *csv.ParseError
	if errors.Is(err, io.EOF) || errors.As(err, &parseErr) {
		return ErrNotAnExport
	}
	return errors.WithStack(err)
}

func hasColumns(columns map[string]int, names []string) bool {
	for _, name := range names {
		if _, ok := columns[name]; !ok {
			return false
		}
	}
	return true
}

// goodreadsRow reads one row of a Goodreads export. Goodreads has no start
// date column, so a finish has only an end day, and a read count above the
// dates it has adds undated finishes.
func goodreadsRow(rec record) models.HistoryImportRowData {
	row := models.HistoryImportRowData{
		Title:       rec.get("Title"),
		Authors:     authorList(rec.get("Author"), splitList(rec.get("Additional Authors"))...),
		Identifiers: []models.ReadThroughIdentifier{},
		Format:      formatOf(rec.get("Binding")),
		ReadCount:   atoi(rec.get("Read Count")),
		RatingUnits: ratingUnits(rec.get("My Rating")),
		Shelves:     []string{},
		Passes:      []models.HistoryImportPass{},
	}
	if id := rec.get("Book Id"); id != "" {
		row.Identifiers = append(row.Identifiers, models.ReadThroughIdentifier{Type: models.IdentifierTypeGoodreads, Value: id})
	}
	for _, column := range []struct{ name, kind string }{{"ISBN", models.IdentifierTypeISBN10}, {"ISBN13", models.IdentifierTypeISBN13}} {
		if value := unwrapISBN(rec.get(column.name)); value != "" {
			row.Identifiers = append(row.Identifiers, models.ReadThroughIdentifier{Type: column.kind, Value: value})
		}
	}

	row.Status = goodreadsStatuses[strings.ToLower(rec.get("Exclusive Shelf"))]
	// Exclusive shelves are left out once every row is read, by
	// goodreadsExclusiveShelves.
	row.Shelves = append(row.Shelves, splitList(rec.get("Bookshelves"))...)
	for _, shelf := range splitList(rec.get("Bookshelves with positions")) {
		if m := shelfPosition.FindStringSubmatch(shelf); m != nil && strings.EqualFold(m[1], "to-read") {
			if n, err := strconv.Atoi(m[2]); err == nil {
				row.ToReadOrder = &n
			}
		}
	}

	ended := day(rec.get("Date Read"))
	switch row.Status {
	case models.ReadingStatusRead:
		dated := 0
		if ended != nil {
			row.Passes = append(row.Passes, models.HistoryImportPass{Outcome: models.ReadThroughOutcomeFinished, EndDay: ended})
			dated = 1
		}
		row.Passes = append(row.Passes, undated(models.ReadThroughOutcomeFinished, max(row.ReadCount-dated, 1-dated))...)
	case models.ReadingStatusCurrentlyReading:
		if ended != nil {
			row.Passes = append(row.Passes, models.HistoryImportPass{Outcome: models.ReadThroughOutcomeFinished, EndDay: ended})
		}
		row.Passes = append(row.Passes, models.HistoryImportPass{Outcome: models.ReadThroughOutcomeUnderway})
	case models.ReadingStatusDidNotFinish:
		row.Passes = append(row.Passes, models.HistoryImportPass{Outcome: models.ReadThroughOutcomeAbandoned, EndDay: ended})
	}
	return row
}

// goodreadsExclusiveShelves leaves out of every row's shelves the
// exclusive ones, which are statuses: the three Goodreads has and any the
// user made, each some row's Exclusive Shelf. A shelf named like a status
// that no row has as its Exclusive Shelf is a custom one and stays.
func goodreadsExclusiveShelves(rows []models.HistoryImportRowData, recs []record) {
	exclusive := map[string]bool{"read": true, "to-read": true, "currently-reading": true}
	for _, rec := range recs {
		exclusive[strings.ToLower(rec.get("Exclusive Shelf"))] = true
	}
	for i := range rows {
		rows[i].Shelves = slices.DeleteFunc(rows[i].Shelves, func(shelf string) bool { return exclusive[strings.ToLower(shelf)] })
	}
}

// goodreadsStatuses are the Goodreads exclusive shelves Shisho has a
// Reading Status for: its three, and the names people give a shelf of
// books they didn't finish.
var goodreadsStatuses = map[string]string{
	"read":              models.ReadingStatusRead,
	"to-read":           models.ReadingStatusToRead,
	"currently-reading": models.ReadingStatusCurrentlyReading,
	"did-not-finish":    models.ReadingStatusDidNotFinish,
	"dnf":               models.ReadingStatusDidNotFinish,
	"abandoned":         models.ReadingStatusDidNotFinish,
}

// shelfPosition is one entry of Goodreads' "Bookshelves with positions",
// such as "to-read (#12)".
var shelfPosition = regexp.MustCompile(`^(.*?)\s*\(#(\d+)\)$`)

// storyGraphRow reads one row of a StoryGraph export. Each range in Dates
// Read is a pass, and a read count above the ranges adds undated passes.
func storyGraphRow(rec record) models.HistoryImportRowData {
	row := models.HistoryImportRowData{
		Title:       rec.get("Title"),
		Authors:     authorList("", splitList(rec.get("Authors"))...),
		Identifiers: []models.ReadThroughIdentifier{},
		Format:      formatOf(rec.get("Format")),
		Status:      storyGraphStatuses[strings.ToLower(rec.get("Read Status"))],
		ReadCount:   atoi(rec.get("Read Count")),
		RatingUnits: ratingUnits(rec.get("Star Rating")),
		Shelves:     append([]string{}, splitList(rec.get("Tags"))...),
		Passes:      []models.HistoryImportPass{},
	}
	if id, ok := storyGraphIdentifier(rec.get("ISBN/UID")); ok {
		row.Identifiers = append(row.Identifiers, id)
	}

	var ranges []models.HistoryImportPass
	for _, part := range strings.Split(rec.get("Dates Read"), ",") {
		if pass, ok := dateRange(part); ok {
			ranges = append(ranges, pass)
		}
	}
	if len(ranges) == 0 {
		if end := day(rec.get("Last Date Read")); end != nil {
			ranges = append(ranges, models.HistoryImportPass{EndDay: end})
		}
	}
	sort.SliceStable(ranges, func(i, j int) bool { return firstDay(ranges[i]) < firstDay(ranges[j]) })

	switch row.Status {
	case models.ReadingStatusRead, models.ReadingStatusDidNotFinish:
		outcome := models.ReadThroughOutcomeFinished
		if row.Status == models.ReadingStatusDidNotFinish {
			outcome = models.ReadThroughOutcomeAbandoned
		}
		for _, r := range ranges {
			r.Outcome = outcome
			row.Passes = append(row.Passes, r)
		}
		extra := 0
		if row.Status == models.ReadingStatusRead {
			extra = row.ReadCount - len(ranges)
		}
		if len(ranges) == 0 {
			extra = max(extra, 1)
		}
		row.Passes = append(row.Passes, undated(outcome, extra)...)
	case models.ReadingStatusCurrentlyReading, models.ReadingStatusPaused:
		// A range with no end is the pass underway; the rest are finishes
		// before it.
		underway := models.HistoryImportPass{Outcome: models.ReadThroughOutcomeUnderway, Paused: row.Status == models.ReadingStatusPaused}
		for _, r := range ranges {
			if r.EndDay == nil && r.BeginDay != nil && underway.BeginDay == nil {
				underway.BeginDay = r.BeginDay
				continue
			}
			r.Outcome = models.ReadThroughOutcomeFinished
			row.Passes = append(row.Passes, r)
		}
		row.Passes = append(row.Passes, underway)
		row.Status = models.ReadingStatusCurrentlyReading
	}
	return row
}

var storyGraphStatuses = map[string]string{
	"read":              models.ReadingStatusRead,
	"to-read":           models.ReadingStatusToRead,
	"currently-reading": models.ReadingStatusCurrentlyReading,
	"did-not-finish":    models.ReadingStatusDidNotFinish,
	"paused":            models.ReadingStatusPaused,
}

// storyGraphToReadOrder orders StoryGraph's to-read rows by when they were
// added, as it keeps no positions.
func storyGraphToReadOrder(rows []models.HistoryImportRowData, recs []record) {
	var queued []int
	for i, row := range rows {
		if row.Status == models.ReadingStatusToRead {
			queued = append(queued, i)
		}
	}
	added := func(i int) string {
		if d := day(recs[i].get("Date Added")); d != nil {
			return *d
		}
		return "9999"
	}
	sort.SliceStable(queued, func(a, b int) bool { return added(queued[a]) < added(queued[b]) })
	for place, i := range queued {
		n := place + 1
		rows[i].ToReadOrder = &n
	}
}

var (
	isbn13 = regexp.MustCompile(`^\d{13}$`)
	isbn10 = regexp.MustCompile(`^\d{9}[\dX]$`)
)

// storyGraphIdentifier reads StoryGraph's ISBN/UID: an ISBN, or, for a
// value starting B0, an Amazon ASIN.
func storyGraphIdentifier(value string) (models.ReadThroughIdentifier, bool) {
	value = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(value), "-", ""))
	switch {
	case strings.HasPrefix(value, "B0") && len(value) == 10:
		return models.ReadThroughIdentifier{Type: models.IdentifierTypeASIN, Value: value}, true
	case isbn13.MatchString(value):
		return models.ReadThroughIdentifier{Type: models.IdentifierTypeISBN13, Value: value}, true
	case isbn10.MatchString(value):
		return models.ReadThroughIdentifier{Type: models.IdentifierTypeISBN10, Value: value}, true
	}
	return models.ReadThroughIdentifier{}, false
}

// storyGraphRange is one of StoryGraph's ranges, either side of which may
// be missing. Its days may be written with dashes too, so the range's own
// dash is told apart by the days around it.
var storyGraphRange = regexp.MustCompile(`^(\d{4}[/-]\d{1,2}[/-]\d{1,2})?\s*-\s*(\d{4}[/-]\d{1,2}[/-]\d{1,2})?$`)

// dateRange reads one of StoryGraph's ranges, "2019/05/01-2019/05/12",
// either side of which may be missing. A lone day is when it ended.
func dateRange(s string) (models.HistoryImportPass, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return models.HistoryImportPass{}, false
	}
	begin, end := "", s
	if m := storyGraphRange.FindStringSubmatch(s); m != nil {
		begin, end = m[1], m[2]
	}
	pass := models.HistoryImportPass{BeginDay: day(begin), EndDay: day(end)}
	if pass.BeginDay == nil && pass.EndDay == nil {
		return pass, false
	}
	// Days are YYYY-MM-DD, so they compare as strings.
	if pass.BeginDay != nil && pass.EndDay != nil && *pass.BeginDay > *pass.EndDay {
		pass.BeginDay, pass.EndDay = pass.EndDay, pass.BeginDay
	}
	return pass, true
}

func firstDay(p models.HistoryImportPass) string {
	if p.BeginDay != nil {
		return *p.BeginDay
	}
	if p.EndDay != nil {
		return *p.EndDay
	}
	return "9999"
}

// day reads a date as the services write it, "2019/05/12" or "2019-05-12",
// as a calendar day, nil for none.
func day(s string) *string {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2006/01/02", time.DateOnly, "2006/1/2"} {
		if t, err := time.Parse(layout, s); err == nil {
			d := t.Format(time.DateOnly)
			return &d
		}
	}
	return nil
}

// maxReadCount is the most times an export may say a book was read, and
// maxPasses the most Read-throughs a whole export may stand for.
const (
	maxReadCount = 100
	maxPasses    = 100_000
)

func undated(outcome string, n int) []models.HistoryImportPass {
	n = min(max(n, 0), maxReadCount)
	passes := make([]models.HistoryImportPass, 0, n)
	for range n {
		passes = append(passes, models.HistoryImportPass{Outcome: outcome})
	}
	return passes
}

// unwrapISBN strips the ="…" Goodreads wraps its ISBNs in, so spreadsheets
// keep their leading zeros.
func unwrapISBN(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "=")
	return strings.TrimSpace(strings.Trim(s, `"`))
}

// ratingUnits reads a rating in stars as quarter stars, nil for none: 0
// means unrated.
func ratingUnits(s string) *int {
	stars, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || stars <= 0 {
		return nil
	}
	units := int(math.Round(stars * 4))
	units = min(max(units, 1), 20)
	return &units
}

// formatOf reads what a binding or format says a book was read as.
func formatOf(s string) string {
	s = strings.ToLower(s)
	switch {
	case s == "":
		return ""
	case strings.Contains(s, "audio"):
		return models.HistoryImportFormatAudio
	case strings.Contains(s, "kindle") || strings.Contains(s, "ebook") || strings.Contains(s, "digital") ||
		strings.Contains(s, "nook") || strings.Contains(s, "kobo"):
		return models.HistoryImportFormatEbook
	case strings.Contains(s, "paperback") || strings.Contains(s, "hardcover") || strings.Contains(s, "print") ||
		strings.Contains(s, "board book") || strings.Contains(s, "library binding") || strings.Contains(s, "comic"):
		return models.HistoryImportFormatPrint
	}
	return ""
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" && !slices.Contains(out, part) {
			out = append(out, part)
		}
	}
	return out
}

// authorList is first and then more, without blanks or repeats.
func authorList(first string, more ...string) []string {
	out := []string{}
	for _, name := range append([]string{first}, more...) {
		if name = strings.Join(strings.Fields(name), " "); name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

func atoi(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 0 {
		return 0
	}
	return n
}
