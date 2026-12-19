package historyimport

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/identifiers"
	"github.com/shishobooks/shisho/pkg/models"
)

// Audible's data export is a zip of many files, of which Shisho opens only
// the listening history and the library. The listening history logs every
// stretch of listening, from play to pause, with the day it began, the
// positions it began and ended at, and the time it took (ADR 0039). It never
// says what time of day a stretch happened.

// ErrNoListeningHistory refuses a zip with no Audible listening history in
// it.
var ErrNoListeningHistory = errors.New("the zip has no audible listening history")

// ErrEntryTooLarge refuses a zip whose listening history or library would
// unpack to more than maxEntryBytes, so a small upload can't make the
// server unpack gigabytes.
var ErrEntryTooLarge = errors.New("a file in the zip is too large")

// ErrTooManyStretches refuses a listening history that logs more stretches
// than any listener's, so one upload can't make every look at the review
// check hundreds of thousands of them against what Shisho has.
var ErrTooManyStretches = errors.New("the listening history logs too many stretches")

const (
	// listeningHistoryFile and libraryFile are the only files of the zip
	// Shisho opens, found by name at any depth.
	listeningHistoryFile = "Listening History.csv"
	libraryFile          = "Library.csv"
	// maxEntryBytes is the most either file may unpack to. Five years of
	// one listener's history is under 2 MB.
	maxEntryBytes = 64 << 20
	// maxStretches is the most stretches of listening an export may log.
	// Five years of one listener's history logs about 15,000.
	maxStretches = 100_000
	// maxStretchMS is the most time one stretch can take: a stretch is
	// logged by the day it began, so anything longer is a bad row.
	maxStretchMS = 24 * 60 * 60_000

	// minStretchMS drops taps on play: stretches shorter than this.
	minStretchMS = 10_000
	// maxParts is the most numbered parts a title can say a book is sold
	// in.
	maxParts = 100
	// minTitleMS leaves out titles with less listening than this in all,
	// which the review lists apart for the user to bring in.
	minTitleMS = 5 * 60_000
	// finishShare is how far through a title reaching counts as finishing
	// it, so stopping during the end credits is a finish.
	finishShare = 0.95
	// resetLow and resetHigh bound how the time a stretch took, at its
	// speed, compares with what was left of the title, for a stretch ending
	// at position 0 to be a finish, as Audible's apps logged one until about
	// April 2023.
	resetLow  = 0.8
	resetHigh = 1.35
	// continueMS is how far before a finished pass's furthest point a
	// stretch may begin and still carry on the pass, such as playing the
	// credits the day after.
	continueMS = 60_000
)

// zipMagic begins every zip.
var zipMagic = []byte("PK\x03\x04")

// readUpload reads an upload as an export: a zip from Audible, or a CSV
// export from any service, told apart by their content.
func readUpload(r io.Reader) (*export, error) {
	buffered := bufio.NewReader(r)
	if magic, err := buffered.Peek(len(zipMagic)); err == nil && bytes.Equal(magic, zipMagic) {
		return readAudibleZip(buffered)
	}
	return parseExport(buffered)
}

// readAudibleZip reads Audible's zip, opening only its listening history
// and library.
func readAudibleZip(r io.Reader) (*export, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, ErrNotAnExport
	}
	var history, library *zip.File
	for _, f := range archive.File {
		if f.FileInfo().IsDir() {
			continue
		}
		switch path.Base(f.Name) {
		case listeningHistoryFile:
			if history == nil {
				history = f
			}
		case libraryFile:
			if library == nil {
				library = f
			}
		}
	}
	if history == nil {
		return nil, ErrNoListeningHistory
	}
	historyCSV, err := unpack(history)
	if err != nil {
		return nil, err
	}
	var titles map[string]libraryTitle
	if library != nil {
		libraryCSV, err := unpack(library)
		if err != nil {
			return nil, err
		}
		titles = readLibrary(libraryCSV)
	}
	header, rest, err := readHeader(bytes.NewReader(historyCSV))
	if err != nil || !hasColumns(header.columns, audibleColumns) {
		return nil, ErrNoListeningHistory
	}
	return readAudible(header, rest, titles)
}

// unpack reads f whole, refusing one that unpacks to more than
// maxEntryBytes, whatever its header claims.
func unpack(f *zip.File) ([]byte, error) {
	if f.UncompressedSize64 > maxEntryBytes {
		return nil, ErrEntryTooLarge
	}
	rc, err := f.Open()
	if err != nil {
		return nil, ErrNotAnExport
	}
	defer rc.Close()
	raw, err := io.ReadAll(io.LimitReader(rc, maxEntryBytes+1))
	if err != nil {
		return nil, ErrNotAnExport
	}
	if len(raw) > maxEntryBytes {
		return nil, ErrEntryTooLarge
	}
	return raw, nil
}

// audibleColumns are the listening history's columns Shisho reads, whose
// presence says a CSV is one.
var audibleColumns = []string{
	"ASIN", "Audio Type", "Book Length Milliseconds", "Start Date", "End Date",
	"Start Position Milliseconds", "End Position Milliseconds", "Event Duration Milliseconds",
	"Narration Speed", "Product Name",
}

// libraryTitle is what Audible's library file says of one title.
type libraryTitle struct {
	title    string
	authors  []string
	finished bool
}

// readLibrary reads the library file's titles by ASIN. A library file
// Shisho can't read leaves the titles to the listening history.
func readLibrary(raw []byte) map[string]libraryTitle {
	titles := map[string]libraryTitle{}
	header, rest, err := readHeader(bytes.NewReader(raw))
	if err != nil || !hasColumns(header.columns, []string{"ASIN", "Title", "Authors"}) {
		return titles
	}
	for {
		values, err := rest.Read()
		if err != nil {
			break
		}
		rec := record{columns: header.columns, values: values}
		asin := strings.ToUpper(rec.get("ASIN"))
		title := available(rec.get("Title"))
		if asin == "" || title == "" {
			continue
		}
		// One title, as other services give it, so volumes told apart only
		// by their subtitles stay apart.
		if subtitle := available(rec.get("Subtitle")); subtitle != "" {
			title += ": " + subtitle
		}
		titles[asin] = libraryTitle{
			title:    title,
			authors:  authorList("", splitList(available(rec.get("Authors")))...),
			finished: strings.EqualFold(rec.get("Is Finished"), "yes"),
		}
	}
	return titles
}

// available is s, or empty for the "Not Available" Audible writes for a
// value it doesn't have.
func available(s string) string {
	if strings.EqualFold(s, "Not Available") {
		return ""
	}
	return s
}

// csvHeader is a CSV's header row, as record reads columns by name.
type csvHeader struct {
	columns map[string]int
}

// readHeader reads r's header row, past a byte order mark, and returns the
// reader positioned at the first record.
func readHeader(r io.Reader) (csvHeader, *csv.Reader, error) {
	buffered := bufio.NewReader(r)
	if bom, err := buffered.Peek(len(utf8BOM)); err == nil && string(bom) == utf8BOM {
		if _, err := buffered.Discard(len(utf8BOM)); err != nil {
			return csvHeader{}, nil, errors.WithStack(err)
		}
	}
	reader := csv.NewReader(buffered)
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	header, err := reader.Read()
	if err != nil {
		return csvHeader{}, nil, csvError(err)
	}
	return csvHeader{columns: columnIndex(header)}, reader, nil
}

func columnIndex(header []string) map[string]int {
	columns := make(map[string]int, len(header))
	for i, name := range header {
		name = strings.TrimSpace(name)
		if _, seen := columns[name]; !seen {
			columns[name] = i
		}
	}
	return columns
}

// audibleEvent is one row of the listening history.
type audibleEvent struct {
	asin, product                        string
	day, endDay                          string
	lengthMS, startMS, endMS, durationMS int64
	speed                                float64
}

// readAudible reads a listening history, whose header is read, into one row
// per title, by ASIN, earliest listened first. titles are the library
// file's, nil without one.
func readAudible(header csvHeader, rest *csv.Reader, titles map[string]libraryTitle) (*export, error) {
	seen := map[string]bool{}
	byASIN := map[string][]audibleEvent{}
	products := map[string][]string{}
	seenProduct := map[string]bool{}
	var order []string
	for {
		values, err := rest.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, csvError(err)
		}
		rec := record{columns: header.columns, values: values}
		asin := strings.ToUpper(rec.get("ASIN"))
		// A store sample or preview isn't listening to the title, and its
		// rows carry the sample's length rather than the title's.
		if asin == "" || isSample(rec.get("Audio Type")) {
			continue
		}
		e := audibleEvent{
			asin:       asin,
			product:    rec.get("Product Name"),
			day:        dayOrEmpty(rec.get("Start Date")),
			endDay:     dayOrEmpty(rec.get("End Date")),
			lengthMS:   atoi64(rec.get("Book Length Milliseconds")),
			startMS:    atoi64(rec.get("Start Position Milliseconds")),
			endMS:      atoi64(rec.get("End Position Milliseconds")),
			durationMS: atoi64(rec.get("Event Duration Milliseconds")),
			speed:      atof(rec.get("Narration Speed")),
		}
		if e.day == "" {
			continue
		}
		if e.endDay < e.day {
			e.endDay = e.day
		}
		e.durationMS = min(e.durationMS, maxStretchMS)
		if e.lengthMS > 0 {
			e.startMS = min(e.startMS, e.lengthMS)
			e.endMS = min(e.endMS, e.lengthMS)
		}
		if e.product != "" && !seenProduct[asin+"\x00"+e.product] {
			seenProduct[asin+"\x00"+e.product] = true
			products[asin] = append(products[asin], e.product)
		}
		// A title sold in parts repeats each stretch once for each part's
		// name, the rows the same in every column Shisho reads but that.
		// audibleRow drops other repeats, once it knows the title's length.
		key := fmt.Sprintf("%s\x00%s\x00%d\x00%d\x00%d", asin, e.day, e.startMS, e.endMS, e.durationMS)
		if seen[key] {
			continue
		}
		seen[key] = true
		if len(seen) > maxStretches {
			return nil, ErrTooManyStretches
		}
		if _, ok := byASIN[asin]; !ok {
			order = append(order, asin)
		}
		byASIN[asin] = append(byASIN[asin], e)
	}

	out := &export{service: models.HistoryImportServiceAudible}
	total := 0
	for _, asin := range order {
		row, stretches, ok := audibleRow(asin, byASIN[asin], products[asin], titles)
		if !ok {
			continue
		}
		total += len(row.Passes)
		if total > maxPasses {
			return nil, ErrTooManyPasses
		}
		out.rows = append(out.rows, row)
		out.stretches = append(out.stretches, stretches)
	}
	// Earliest listened first, as the review lists books it can't order by
	// title alike.
	idx := make([]int, len(out.rows))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		return out.stretches[idx[a]][0].Day < out.stretches[idx[b]][0].Day
	})
	rows := make([]models.HistoryImportRowData, len(idx))
	stretches := make([][]models.HistoryImportStretch, len(idx))
	for k, i := range idx {
		rows[k], stretches[k] = out.rows[i], out.stretches[i]
	}
	out.rows, out.stretches = rows, stretches
	return out, nil
}

// isSample reports whether an Audio Type is a store sample or preview,
// which isn't listening to the title.
func isSample(audioType string) bool {
	t := strings.ToLower(audioType)
	return strings.Contains(t, "sample") || strings.Contains(t, "preview")
}

var (
	partSuffix    = regexp.MustCompile(`(?i)\s+Part\s+\d+\s*$`)
	abridgedTag   = regexp.MustCompile(`(?i)\s*\((un)?abridged\)`)
	numberedParts = regexp.MustCompile(`(?i)\((\d+)\s+of\s+(\d+)\)`)
)

// audibleRow works out one title's row: its identity, its passes, and its
// stretches, each assigned to a pass. It's false for a title with nothing
// left once samples and short stretches are dropped. One with under
// minTitleMS of listening in all is left out unless the user brings it in.
func audibleRow(asin string, events []audibleEvent, products []string, titles map[string]libraryTitle) (models.HistoryImportRowData, []models.HistoryImportStretch, bool) {
	var lengthMS int64
	for _, e := range events {
		lengthMS = max(lengthMS, e.lengthMS)
	}
	var kept []audibleEvent
	var totalMS int64
	seen := map[string]bool{}
	for _, e := range events {
		if e.durationMS < minStretchMS {
			continue
		}
		// A stretch logged twice, apart in columns Shisho doesn't read such
		// as the app's version, or in an end position it works out the
		// same, is one: what its Session is known by (reading.StretchKey).
		key := fmt.Sprintf("%s\x00%d\x00%d\x00%d", e.day, e.startMS, stretchEnd(e, lengthMS), e.durationMS)
		if seen[key] {
			continue
		}
		seen[key] = true
		kept = append(kept, e)
		totalMS += e.durationMS
	}
	if len(kept) == 0 {
		return models.HistoryImportRowData{}, nil, false
	}
	// Ordered by day, then by position, as the export gives no times. A
	// finish and a start over on the same day therefore come start first,
	// so the finished pass takes that day's listening and the next begins
	// the day after.
	sort.SliceStable(kept, func(i, j int) bool {
		if kept[i].day != kept[j].day {
			return kept[i].day < kept[j].day
		}
		return kept[i].startMS < kept[j].startMS
	})

	row := models.HistoryImportRowData{
		Identifiers: []models.ReadThroughIdentifier{{Type: models.IdentifierTypeASIN, Value: asin}},
		Format:      models.HistoryImportFormatAudio,
		Authors:     []string{},
		Shelves:     []string{},
		Passes:      []models.HistoryImportPass{},
		Listening: &models.HistoryImportListening{
			ASIN: asin, LengthSeconds: int(lengthMS / 1000), Finishes: []string{}, LeftOut: totalMS < minTitleMS,
		},
	}
	if identifiers.ValidateISBN10(asin) {
		row.Identifiers = append(row.Identifiers, models.ReadThroughIdentifier{Type: models.IdentifierTypeISBN10, Value: asin})
	}
	lib, inLibrary := titles[asin]
	if inLibrary {
		row.Title = lib.title
		row.Authors = lib.authors
	} else {
		row.Title = productTitle(products)
	}
	row.Listening.TitleOnly = len(row.Authors) == 0
	for _, name := range append([]string{row.Title}, products...) {
		if m := numberedParts.FindStringSubmatch(name); m != nil {
			part, partErr := strconv.Atoi(m[1])
			parts, partsErr := strconv.Atoi(m[2])
			// A number no book is sold in says nothing about parts.
			if partErr == nil && partsErr == nil && part >= 1 && part <= parts && parts <= maxParts {
				row.Listening.Part, row.Listening.Parts = part, parts
			}
			break
		}
	}
	if row.Title == "" {
		row.Title = asin
	}

	passes, stretches := audiblePasses(kept, lengthMS, inLibrary && lib.finished)
	for _, p := range passes {
		row.Passes = append(row.Passes, p.pass)
		row.Listening.Finishes = append(row.Listening.Finishes, p.finish)
		if p.pass.Outcome == models.ReadThroughOutcomeFinished {
			row.ReadCount++
		}
	}
	if row.ReadCount > 0 {
		row.Status = models.ReadingStatusRead
	}
	return row, stretches, true
}

// productTitle is a title's name from the listening history: its shortest
// product name, with the part a row repeats it for and its "(Unabridged)"
// tag removed.
func productTitle(products []string) string {
	best := ""
	for _, p := range products {
		p = strings.TrimSpace(abridgedTag.ReplaceAllString(partSuffix.ReplaceAllString(p, ""), ""))
		if p != "" && (best == "" || len(p) < len(best)) {
			best = p
		}
	}
	return best
}

// audiblePass is a pass worked out from a title's stretches, and how its
// finish was decided (a models.HistoryImportFinish).
type audiblePass struct {
	pass   models.HistoryImportPass
	finish string
}

// stretchGroup is stretches that run on from one another: a pass, or
// listening after a finish.
type stretchGroup struct {
	stretches []int
	startMS   int64
	// furthest is the furthest point the group reached, and furthestDay
	// the end day of the stretch that first reached it.
	furthest    int64
	furthestDay string
	finish      string
}

// audiblePasses works out a title's passes from its stretches, in order.
// Only a finish ends a pass, so starting over without finishing stays one.
// Listening after a finish is a reread only if it finishes too and began
// before the halfway point, which keeps a rewind near the end from counting;
// otherwise it's listening with no pass of its own. A title whose listening
// shows no finish is finished when the library file says so
// (libraryFinished), and otherwise asks how it ended.
func audiblePasses(events []audibleEvent, lengthMS int64, libraryFinished bool) ([]audiblePass, []models.HistoryImportStretch) {
	stretches := make([]models.HistoryImportStretch, len(events))
	for i, e := range events {
		stretches[i] = models.HistoryImportStretch{
			Day: e.day, EndDay: e.endDay, StartMS: e.startMS, EndMS: stretchEnd(e, lengthMS), DurationMS: e.durationMS, Pass: -1, Holder: -1,
		}
	}
	var passes []audiblePass
	lastFinished := -1
	var g *stretchGroup
	closeGroup := func() {
		if g == nil {
			return
		}
		first, last := events[g.stretches[0]], events[g.stretches[len(g.stretches)-1]]
		reread := lastFinished < 0 || g.startMS < lengthMS/2
		switch {
		case g.finish != "" && reread:
			passes = append(passes, audiblePass{
				pass:   models.HistoryImportPass{Outcome: models.ReadThroughOutcomeFinished, BeginDay: ptr(first.day), EndDay: ptr(g.furthestDay)},
				finish: g.finish,
			})
			lastFinished = len(passes) - 1
		case lastFinished < 0 && libraryFinished:
			passes = append(passes, audiblePass{
				pass:   models.HistoryImportPass{Outcome: models.ReadThroughOutcomeFinished, BeginDay: ptr(first.day), EndDay: ptr(g.furthestDay)},
				finish: models.HistoryImportFinishLibrary,
			})
			lastFinished = len(passes) - 1
		case lastFinished < 0:
			// The export can't say whether the user gave up or is still
			// listening, so the outcome waits for them.
			passes = append(passes, audiblePass{
				pass:   models.HistoryImportPass{BeginDay: ptr(first.day), EndDay: ptr(last.endDay)},
				finish: models.HistoryImportFinishNone,
			})
		default:
			for _, i := range g.stretches {
				stretches[i].Holder = lastFinished
			}
			g = nil
			return
		}
		for _, i := range g.stretches {
			stretches[i].Pass = len(passes) - 1
			stretches[i].Holder = len(passes) - 1
		}
		g = nil
	}
	for i, e := range events {
		// Where the stretch ended, worked out when the app logged position
		// 0, so progress is followed the same way its Session records it.
		endMS := stretches[i].EndMS
		if g != nil && g.finish != "" {
			if e.startMS >= g.furthest-continueMS {
				g.stretches = append(g.stretches, i)
				if endMS > g.furthest {
					g.furthest, g.furthestDay = endMS, e.endDay
				}
				continue
			}
			closeGroup()
		}
		// After a finish, listening that hasn't finished again ends where it
		// crosses the halfway point by a jump: going back from late in the
		// book to its first half starts over, which may be a reread, and
		// skipping from the first half to late in it is a revisit of the
		// end, which isn't. What came before is listening with no pass.
		if g != nil && g.finish == "" && lastFinished >= 0 {
			half := lengthMS / 2
			back := g.startMS >= half && e.startMS < half
			ahead := g.startMS < half && e.startMS >= half && e.startMS > g.furthest+continueMS
			if back || ahead {
				closeGroup()
			}
		}
		if g == nil {
			g = &stretchGroup{startMS: e.startMS, furthestDay: e.endDay}
		}
		g.stretches = append(g.stretches, i)
		if finish := finishOf(e, lengthMS); finish != "" {
			g.finish = finish
		}
		if endMS > g.furthest {
			g.furthest, g.furthestDay = endMS, e.endDay
		}
	}
	closeGroup()
	return passes, stretches
}

// stretchEnd is where stretch e ended in a title lengthMS long. A stretch
// Audible's older apps logged as ending at position 0 ended at the end when
// it was a finish, and otherwise as far on as the time it took at its speed
// carried it.
func stretchEnd(e audibleEvent, lengthMS int64) int64 {
	if e.endMS != 0 || e.startMS == 0 {
		return e.endMS
	}
	if finishOf(e, lengthMS) == models.HistoryImportFinishReset {
		return lengthMS
	}
	speed := e.speed
	if speed <= 0 {
		speed = 1
	}
	end := e.startMS + int64(float64(e.durationMS)*speed)
	if lengthMS > 0 {
		end = min(end, lengthMS)
	}
	return end
}

// finishOf is how stretch e finishes a title lengthMS long, or empty when
// it doesn't: it reaches finishShare of it, or it began past the start and
// ended at position 0 after taking, at its speed, about what was left.
func finishOf(e audibleEvent, lengthMS int64) string {
	if lengthMS <= 0 {
		return ""
	}
	if float64(e.endMS) >= finishShare*float64(lengthMS) {
		return models.HistoryImportFinishEnd
	}
	left := lengthMS - e.startMS
	if e.endMS == 0 && e.startMS > 0 && left > 0 {
		speed := e.speed
		if speed <= 0 {
			speed = 1
		}
		played := float64(e.durationMS) * speed / float64(left)
		if played >= resetLow && played <= resetHigh {
			return models.HistoryImportFinishReset
		}
	}
	return ""
}

// dayOrEmpty reads a date as a calendar day, or empty for none.
func dayOrEmpty(s string) string {
	if d := day(s); d != nil {
		return *d
	}
	return ""
}

func atoi64(s string) int64 {
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func atof(s string) float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || f < 0 {
		return 0
	}
	return f
}
