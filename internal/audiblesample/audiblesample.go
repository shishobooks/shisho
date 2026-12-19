// Package audiblesample makes a made-up Audible data export, and a newer
// version of it, for trying History Import by hand on the QA server
// (`mise start:qa`), which writes both when it starts. Its titles are
// audiobooks the QA server seeds, so they find their Books, and between them
// they hold each way Shisho works out a title's Read-throughs from its
// listening (ADR 0039):
//
//   - Quiet Lighthouse: listened to a while, started over from the
//     beginning, then finished as Audible's older apps logged a finish, a
//     stretch ending at position 0. One Read-through.
//   - Saltmarsh: finished by listening to the end, then a middle chapter
//     again months later, which is time with no Read-through.
//   - Harbor Lights: finished, then listened to again from the start to the
//     end. Two Read-throughs.
//   - Lantern Road: stopped partway, and Audible's library doesn't say it's
//     finished, so the review asks how it ended.
//   - Tidewater (1 of 3), (2 of 3) and (3 of 3): a book sold in three
//     numbered parts, each finished, which combine into one Read-through.
//   - The Paper Cartographer: finished, and not in Shisho, so it comes in
//     as an Unlinked Read-through.
//   - Midnight in the Orangery: only ever sampled, so it's left out.
//   - The Harness Novel: under five minutes of listening in all, so it's
//     left out though Shisho has it, until the review brings it in.
//
// The newer export is the same listening and later stretches: Lantern Road
// is listened to the end, and Saltmarsh gets one more stretch of a middle
// chapter.
//
// A StoryGraph export lists some of the same books as read with no dates,
// as one often does, so each pairs with Audible's in either order: Quiet
// Lighthouse, Saltmarsh, and Tidewater once each, and Harbor Lights twice,
// with dates for the second time alone.
package audiblesample

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/pkg/errors"
)

const (
	// FileName and NewerFileName are what Write names the export and its
	// newer version.
	FileName           = "Audible.zip"
	NewerFileName      = "Audible-newer.zip"
	StoryGraphFileName = "StoryGraph.csv"
)

// Book is a Book in Shisho that the sample's titles are meant to find, by
// its title and author.
type Book struct {
	Title, Author string
}

// Books are the audiobooks the sample's titles match, which the QA server
// seeds. Each matches one or more of the sample's titles.
var Books = []Book{
	{Title: "Quiet Lighthouse", Author: "Ann Author"},
	{Title: "Saltmarsh", Author: "Ann Author"},
	{Title: "Harbor Lights", Author: "Ann Author"},
	{Title: "Lantern Road", Author: "Ann Author"},
	{Title: "Tidewater", Author: "Ann Author"},
}

// minute is a minute in the export's milliseconds.
const minute = 60_000

// title is one of the sample's Audible titles.
type title struct {
	asin, name, author string
	// minutes is the title's length.
	minutes int64
	// speed is the narration speed it's listened at.
	speed float64
}

func (t title) product() string { return t.name + " (Unabridged)" }

var (
	lighthouse   = title{asin: "B0SHQA0001", name: "Quiet Lighthouse", author: "Ann Author", minutes: 480, speed: 1.25}
	saltmarsh    = title{asin: "B0SHQA0002", name: "Saltmarsh", author: "Ann Author", minutes: 540, speed: 1}
	harbor       = title{asin: "B0SHQA0003", name: "Harbor Lights", author: "Ann Author", minutes: 420, speed: 1}
	lantern      = title{asin: "B0SHQA0004", name: "Lantern Road", author: "Ann Author", minutes: 600, speed: 1}
	tidewater1   = title{asin: "B0SHQA0005", name: "Tidewater (1 of 3)", author: "Ann Author", minutes: 300, speed: 1.5}
	tidewater2   = title{asin: "B0SHQA0006", name: "Tidewater (2 of 3)", author: "Ann Author", minutes: 310, speed: 1.5}
	tidewater3   = title{asin: "B0SHQA0007", name: "Tidewater (3 of 3)", author: "Ann Author", minutes: 290, speed: 1.5}
	cartographer = title{asin: "B0SHQA0008", name: "The Paper Cartographer", author: "Wren Hollis", minutes: 380, speed: 1}
	orangery     = title{asin: "B0SHQA0009", name: "Midnight in the Orangery", author: "Theo Marsh", minutes: 650, speed: 1}
	novel        = title{asin: "B0SHQA0010", name: "The Harness Novel", author: "Ada Writer", minutes: 400, speed: 1}
)

// stretch is a row of the listening history: listening on day from one
// position to another, in milliseconds, that took tookMS.
type stretch struct {
	t                  title
	day                string
	fromMS, toMS, took int64
	sample             bool
}

// listen is listening on day from one minute of t to another, at t's speed.
func (t title) listen(day string, from, to int64) stretch {
	return stretch{t: t, day: day, fromMS: from * minute, toMS: to * minute, took: int64(float64((to-from)*minute) / t.speed)}
}

// finishOld is listening on day from a minute to the end, logged as
// Audible's apps logged a finish until about April 2023: ending at position
// 0.
func (t title) finishOld(day string, from int64) stretch {
	return stretch{t: t, day: day, fromMS: from * minute, toMS: 0, took: int64(float64((t.minutes-from)*minute) / t.speed)}
}

// sampled is listening on day to minutes of t's store sample.
func (t title) sampled(day string, minutes int64) stretch {
	return stretch{t: t, day: day, toMS: minutes * minute, took: minutes * minute, sample: true}
}

// history is the first export's listening, in no particular order, as
// Audible's file isn't.
func history() []stretch {
	return []stretch{
		// Finished, and not in Shisho.
		cartographer.listen("2026-01-10", 0, 70),
		cartographer.listen("2026-01-12", 70, 160),
		cartographer.listen("2026-01-15", 160, 250),
		cartographer.listen("2026-01-19", 250, 380),

		// Started over on Feb 9, then finished the old way.
		lighthouse.listen("2026-02-03", 0, 45),
		lighthouse.listen("2026-02-05", 45, 90),
		lighthouse.listen("2026-02-09", 0, 40),
		lighthouse.listen("2026-02-09", 40, 95),
		lighthouse.listen("2026-02-12", 95, 180),
		lighthouse.listen("2026-02-15", 180, 260),
		lighthouse.listen("2026-02-18", 260, 330),
		lighthouse.finishOld("2026-02-21", 330),

		// Finished, skipping the end credits, then a chapter again in June.
		saltmarsh.listen("2026-03-02", 0, 50),
		saltmarsh.listen("2026-03-04", 50, 120),
		saltmarsh.listen("2026-03-04", 120, 160),
		saltmarsh.listen("2026-03-08", 160, 260),
		saltmarsh.listen("2026-03-11", 260, 350),
		saltmarsh.listen("2026-03-15", 350, 450),
		saltmarsh.listen("2026-03-17", 450, 528),
		saltmarsh.listen("2026-06-20", 200, 245),

		// Finished in April, and again in September.
		harbor.listen("2026-04-06", 0, 60),
		harbor.listen("2026-04-08", 60, 150),
		harbor.listen("2026-04-11", 150, 240),
		harbor.listen("2026-04-11", 240, 280),
		harbor.listen("2026-04-14", 280, 420),
		harbor.listen("2026-09-01", 0, 90),
		harbor.listen("2026-09-03", 90, 200),
		harbor.listen("2026-09-07", 200, 320),
		harbor.listen("2026-09-09", 320, 418),

		// Under five minutes in all.
		novel.listen("2026-05-10", 0, 3),
		novel.listen("2026-05-11", 3, 4),

		// A book in three parts, each finished.
		tidewater1.listen("2026-07-01", 0, 100),
		tidewater1.listen("2026-07-02", 100, 200),
		tidewater1.listen("2026-07-04", 200, 300),
		tidewater2.listen("2026-07-06", 0, 120),
		tidewater2.listen("2026-07-08", 120, 240),
		tidewater2.listen("2026-07-09", 240, 310),
		tidewater3.listen("2026-07-12", 0, 150),
		tidewater3.listen("2026-07-14", 150, 290),

		// Only the store sample.
		orangery.sampled("2026-08-15", 5),
		orangery.sampled("2026-08-16", 3),

		// Stopped partway.
		lantern.listen("2026-10-05", 0, 55),
		lantern.listen("2026-10-07", 55, 120),
		lantern.listen("2026-10-07", 120, 150),
		lantern.listen("2026-10-12", 150, 230),
		lantern.listen("2026-10-20", 230, 275),
	}
}

// newerHistory is the newer export's listening: the first's and what came
// after.
func newerHistory() []stretch {
	return append(history(),
		lantern.listen("2026-11-29", 275, 380),
		lantern.listen("2026-12-02", 380, 500),
		lantern.listen("2026-12-03", 500, 600),
		saltmarsh.listen("2026-12-01", 300, 330),
	)
}

// library is the library file's titles: those bought, so not the sampled
// one, and whether Audible marked each finished.
func library(newer bool) []map[string]string {
	shelf := func(t title, finished bool) map[string]string {
		isFinished := "No"
		if finished {
			isFinished = "Yes"
		}
		return map[string]string{
			"ASIN": t.asin, "Title": t.name, "Subtitle": "Not Available", "Authors": t.author, "Narrators": "Sam Reed",
			"Is Finished": isFinished, "Product Name": t.product(), "Length in Minutes": strconv.FormatInt(t.minutes, 10),
		}
	}
	return []map[string]string{
		shelf(cartographer, true),
		shelf(lighthouse, true),
		shelf(saltmarsh, true),
		shelf(harbor, true),
		shelf(novel, false),
		shelf(tidewater1, true),
		shelf(tidewater2, true),
		shelf(tidewater3, true),
		shelf(lantern, newer),
	}
}

// historyHeader and libraryHeader are the files' header rows.
var (
	historyHeader = []string{
		"ASIN", "App Version", "Asin Owned", "Audio Type", "Book Length Milliseconds", "Bookmark", "Delivery Type",
		"End Date", "End Position Milliseconds", "Event Duration Milliseconds", "Listening Mode", "Local Timezone",
		"Narration Speed", "Product Name", "Start Date", "Start Position Milliseconds", "Store",
	}
	libraryHeader = []string{
		"ASIN", "Title", "Subtitle", "Authors", "Narrators", "Is Finished", "Product Name", "Length in Minutes",
	}
)

func (s stretch) row() map[string]string {
	itoa := func(n int64) string { return strconv.FormatInt(n, 10) }
	audioType, length, owned := "FullTitle", s.t.minutes*minute, "Yes"
	if s.sample {
		audioType, length, owned = "CatalogSample", 5*minute, "No"
	}
	return map[string]string{
		"ASIN": s.t.asin, "App Version": "3.93.2", "Asin Owned": owned, "Audio Type": audioType,
		"Book Length Milliseconds": itoa(length), "Bookmark": "0", "Delivery Type": "Download",
		"End Date": s.day, "End Position Milliseconds": itoa(s.toMS), "Event Duration Milliseconds": itoa(s.took),
		"Listening Mode": "Offline", "Local Timezone": "America/Chicago",
		"Narration Speed": strconv.FormatFloat(s.t.speed, 'f', 2, 64), "Product Name": s.t.product(),
		"Start Date": s.day, "Start Position Milliseconds": itoa(s.fromMS), "Store": "Audible",
	}
}

// writeCSV writes rows, each by column name, under header, after a byte
// order mark, as Audible writes its files.
func writeCSV(header []string, rows []map[string]string) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("\ufeff")
	w := csv.NewWriter(&buf)
	if err := w.Write(header); err != nil {
		return nil, errors.WithStack(err)
	}
	for _, row := range rows {
		values := make([]string, len(header))
		for i, column := range header {
			values[i] = row[column]
		}
		if err := w.Write(values); err != nil {
			return nil, errors.WithStack(err)
		}
	}
	w.Flush()
	return buf.Bytes(), errors.WithStack(w.Error())
}

// exportedAt is every file's time in the zips, so they're the same bytes
// each time.
var exportedAt = time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)

// export is a zip laid out as Audible's: the listening history and library
// among files Shisho doesn't open.
func export(newer bool) ([]byte, error) {
	stretches := history()
	if newer {
		stretches = newerHistory()
	}
	rows := make([]map[string]string, len(stretches))
	for i, s := range stretches {
		rows[i] = s.row()
	}
	listening, err := writeCSV(historyHeader, rows)
	if err != nil {
		return nil, err
	}
	shelves, err := writeCSV(libraryHeader, library(newer))
	if err != nil {
		return nil, err
	}
	files := []struct {
		name    string
		content []byte
	}{
		{"Your Audible Library & Listening/Listening History.csv", listening},
		{"Your Audible Library & Listening/Library.csv", shelves},
		{"Your Audible Library & Listening/Wish List.csv", []byte("ASIN,Title,Authors,Date Added\nB0SHQA0099,The Winter Atlas,Ida Brook,2026-05-02\n")},
		{"Your Audible Billing/Purchase History.csv", []byte("Order ID,Order Date,Product Name,Total\nD01-0000001,2026-01-09,The Paper Cartographer,12.99\n")},
	}
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, f := range files {
		entry, err := w.CreateHeader(&zip.FileHeader{Name: f.name, Method: zip.Deflate, Modified: exportedAt})
		if err != nil {
			return nil, errors.WithStack(err)
		}
		if _, err := entry.Write(f.content); err != nil {
			return nil, errors.WithStack(err)
		}
	}
	if err := w.Close(); err != nil {
		return nil, errors.WithStack(err)
	}
	return buf.Bytes(), nil
}

// Export is the sample export.
func Export() ([]byte, error) { return export(false) }

// Newer is the sample export's newer version: the same listening and later
// stretches.
func Newer() ([]byte, error) { return export(true) }

// storyGraphHeader is a StoryGraph export's header row.
var storyGraphHeader = []string{
	"Title", "Authors", "Contributors", "ISBN/UID", "Format", "Read Status", "Date Added", "Last Date Read",
	"Dates Read", "Read Count", "Star Rating", "Review", "Tags", "Owned?",
}

// StoryGraph is a StoryGraph export listing some of the sample's books as
// read, mostly with no dates.
func StoryGraph() ([]byte, error) {
	read := func(title, dates string, count int) map[string]string {
		return map[string]string{
			"Title": title, "Authors": "Ann Author", "Format": "audio", "Read Status": "read",
			"Date Added": "2026/01/02", "Dates Read": dates, "Read Count": strconv.Itoa(count),
		}
	}
	return writeCSV(storyGraphHeader, []map[string]string{
		read("Quiet Lighthouse", "", 1),
		read("Saltmarsh", "", 1),
		read("Harbor Lights", "2026/09/01-2026/09/09", 2),
		read("Tidewater", "", 1),
	})
}

// Write writes the export, its newer version, and the StoryGraph export into
// dir, named FileName, NewerFileName, and StoryGraphFileName, and returns
// their paths.
func Write(dir string) (string, string, string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", "", errors.WithStack(err)
	}
	first, newer := filepath.Join(dir, FileName), filepath.Join(dir, NewerFileName)
	storyGraph := filepath.Join(dir, StoryGraphFileName)
	for path, build := range map[string]func() ([]byte, error){first: Export, newer: Newer, storyGraph: StoryGraph} {
		content, err := build()
		if err != nil {
			return "", "", "", err
		}
		if err := os.WriteFile(path, content, 0o600); err != nil {
			return "", "", "", errors.WithStack(err)
		}
	}
	return first, newer, storyGraph, nil
}
