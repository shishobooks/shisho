package historyimport

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"fmt"
	"hash/crc32"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Audible's export is a zip whose listening history logs each stretch of
// listening with its day, positions and time taken, and whose library file
// names each title's authors (ADR 0039). Every export here is made up.

// minute is a minute in the export's milliseconds.
const minute = 60_000

// audibleHeader is the listening history's header row.
var audibleHeader = strings.Split("ASIN,App Version,Asin Owned,Audio Type,Book Length Milliseconds,Bookmark,Delivery Type,End Date,End Position Milliseconds,Event Duration Milliseconds,Listening Mode,Local Timezone,Narration Speed,Product Name,Start Date,Start Position Milliseconds,Store", ",")

// audibleLibraryHeader is the library file's header row.
var audibleLibraryHeader = strings.Split("ASIN,Title,Subtitle,Authors,Narrators,Is Finished,Product Name,Length in Minutes", ",")

// audiobook is a title in a made-up export, minutes long.
type audiobook struct {
	asin, product string
	minutes       int64
}

// stretch is a row of the listening history, in milliseconds.
func (b audiobook) stretch(day string, fromMS, toMS, tookMS int64) map[string]string {
	itoa := func(n int64) string { return strconv.FormatInt(n, 10) }
	return map[string]string{
		"ASIN": b.asin, "App Version": "3.93.2", "Asin Owned": "Yes", "Audio Type": "FullTitle",
		"Book Length Milliseconds": itoa(b.minutes * minute), "Bookmark": "0", "Delivery Type": "Download",
		"End Date": day, "End Position Milliseconds": itoa(toMS), "Event Duration Milliseconds": itoa(tookMS),
		"Listening Mode": "Offline", "Local Timezone": "America/Chicago", "Narration Speed": "1.00",
		"Product Name": b.product, "Start Date": day, "Start Position Milliseconds": itoa(fromMS), "Store": "Audible",
	}
}

// listen is listening on day from one minute of the title to another.
func (b audiobook) listen(day string, from, to int64) map[string]string {
	return b.stretch(day, from*minute, to*minute, (to-from)*minute)
}

// reset is listening on day from a minute to the end, as Audible's older
// apps logged it: ending at position 0.
func (b audiobook) reset(day string, from int64) map[string]string {
	return b.stretch(day, from*minute, 0, (b.minutes-from)*minute)
}

// shelf is the title's row of the library file.
func (b audiobook) shelf(title, authors string, finished bool) map[string]string {
	isFinished := "No"
	if finished {
		isFinished = "Yes"
	}
	return map[string]string{
		"ASIN": b.asin, "Title": title, "Subtitle": "Not Available", "Authors": authors, "Narrators": "Sam Reed",
		"Is Finished": isFinished, "Product Name": b.product, "Length in Minutes": strconv.FormatInt(b.minutes, 10),
	}
}

func audibleCSV(t *testing.T, rows ...map[string]string) string {
	t.Helper()
	return utf8BOM + exportCSV(t, audibleHeader, rows...)
}

func audibleLibraryCSV(t *testing.T, rows ...map[string]string) string {
	t.Helper()
	return utf8BOM + exportCSV(t, audibleLibraryHeader, rows...)
}

// audibleDir is the folder of Audible's zip holding the two files Shisho
// reads.
const audibleDir = "Your Audible Library & Listening/"

// zipOf writes files, by path, as a zip.
func zipOf(t *testing.T, files map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, content := range files {
		f, err := w.Create(name)
		require.NoError(t, err)
		_, err = f.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	return buf.String()
}

// audibleZip is an Audible zip of history and library, among files
// Shisho doesn't read.
func audibleZip(t *testing.T, history, library string) string {
	t.Helper()
	return zipOf(t, map[string]string{
		audibleDir + "Listening History.csv":        history,
		audibleDir + "Library.csv":                  library,
		"Your Audible Billing/Purchase History.csv": "Order ID,Total\nD01,12.99\n",
		"README.csv": "File name,Description\n",
	})
}

// addFile adds a main File to book, seconds long when not zero.
func (l *library) addFile(book *models.Book, fileType string, seconds float64, identifiers ...string) *models.File {
	l.t.Helper()
	ctx := context.Background()
	file := &models.File{
		LibraryID: l.id, BookID: book.ID, FileType: fileType, FileRole: models.FileRoleMain,
		Filepath: fmt.Sprintf("/books/%d-%d.%s", book.ID, time.Now().UnixNano(), fileType), FilesizeBytes: 1,
	}
	if seconds > 0 {
		file.AudiobookDurationSeconds = &seconds
	}
	_, err := l.db.NewInsert().Model(file).Exec(ctx)
	require.NoError(l.t, err)
	for i := 0; i+1 < len(identifiers); i += 2 {
		_, err := l.db.NewInsert().Model(&models.FileIdentifier{
			FileID: file.ID, Type: identifiers[i], Value: identifiers[i+1], Source: models.DataSourceFilepath,
		}).Exec(ctx)
		require.NoError(l.t, err)
	}
	return file
}

// sessions are the user's Reading Sessions, by day then id.
func (a *importAPI) sessions() []*models.ReadingSession {
	a.t.Helper()
	var out []*models.ReadingSession
	err := a.db.NewSelect().Model(&out).Where("user_id = ?", a.user.ID).OrderExpr("session_day, id").Scan(context.Background())
	require.NoError(a.t, err)
	return out
}

func (a *importAPI) readThroughSessions(id int) reading.ReadThroughSessionsResponse {
	a.t.Helper()
	rec := a.do(http.MethodGet, fmt.Sprintf("/read-throughs/%d/sessions", id), nil)
	require.Equal(a.t, http.StatusOK, rec.Code, rec.Body.String())
	return decode[reading.ReadThroughSessionsResponse](a.t, rec)
}

func (a *importAPI) setTimeZone(zone string) {
	a.t.Helper()
	now := time.Now()
	_, err := a.db.NewInsert().Model(&models.UserSettings{
		UserID: a.user.ID, CreatedAt: now, UpdatedAt: now,
		ViewerFitMode: models.FitModeHeight, ReflowableTheme: models.ReflowableThemeLight,
		ReflowableFlow: models.ReflowableFlowPaginated, GallerySize: models.GallerySizeMedium,
		ViewerPreloadCount: 3, ReflowableFontSize: 100, TimeZone: &zone,
	}).On("CONFLICT (user_id) DO UPDATE").Set("time_zone = EXCLUDED.time_zone").Exec(context.Background())
	require.NoError(a.t, err)
}

// listeningPasses are a draft row's passes, with how each was decided
// finished, as "outcome begin..end finish".
func listeningPasses(row HistoryImportRowResponse) []string {
	out := []string{}
	if row.Listening == nil {
		return []string{"no listening"}
	}
	for i, p := range row.Data.Passes {
		begin, end := "?", "?"
		if p.BeginDay != nil {
			begin = *p.BeginDay
		}
		if p.EndDay != nil {
			end = *p.EndDay
		}
		outcome := row.Listening.Passes[i].Outcome
		if outcome == "" {
			outcome = "asks"
		}
		out = append(out, fmt.Sprintf("%s %s..%s %s", outcome, begin, end, row.Listening.Passes[i].Finish))
	}
	return out
}

var orchard = audiobook{asin: "B0TESTORCH", product: "The Glass Orchard (Unabridged)", minutes: 600}

func TestAudible_TheZipAndItsListeningHistoryAloneBothImport(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	lib := newLibrary(t, db)
	lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B)
	history := audibleCSV(t, orchard.listen("2026-03-01", 0, 300), orchard.listen("2026-03-04", 300, 600))
	library := audibleLibraryCSV(t, orchard.shelf("The Glass Orchard", "Mara Quill", true))

	zipped := newImportAPI(t, db, newUser(t, db, "zipped"))
	row := zipped.mustUpload(audibleZip(t, history, library)).Rows[0]
	assert.Equal(t, "The Glass Orchard", row.Data.Title)
	assert.Equal(t, []string{"Mara Quill"}, row.Data.Authors)
	assert.Equal(t, models.HistoryImportGroupSuggested, row.Group, "found by title and author, as other services' are")
	require.NotNil(t, row.Book)
	assert.Equal(t, []string{"finished 2026-03-01..2026-03-04 end"}, listeningPasses(row))

	alone := newImportAPI(t, db, newUser(t, db, "alone"))
	row = alone.mustUpload(history).Rows[0]
	assert.Equal(t, "The Glass Orchard", row.Data.Title, "the product name without its tag")
	assert.Empty(t, row.Data.Authors)
	assert.Equal(t, models.HistoryImportGroupSuggested, row.Group, "a title alone is never sure")
	require.NotNil(t, row.Book)
	assert.Equal(t, []string{"finished 2026-03-01..2026-03-04 end"}, listeningPasses(row))
}

func TestAudible_RefusesAZipWithNoListeningHistory(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))

	for name, content := range map[string]string{
		"other files": zipOf(t, map[string]string{"Your Audible Billing/Purchase History.csv": "Order ID,Total\nD01,12.99\n"}),
		"a library":   zipOf(t, map[string]string{audibleDir + "Library.csv": audibleLibraryCSV(t, orchard.shelf("The Glass Orchard", "Mara Quill", true))}),
		"a renamed CSV": zipOf(t, map[string]string{
			audibleDir + "Listening History.csv": "Name,Amount\nRent,1200\n",
		}),
	} {
		rec := api.upload(content)
		assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, name)
		assert.Contains(t, rec.Body.String(), "no Audible listening history", name)
	}
	rec := api.upload("PK\x03\x04 not really a zip")
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), "isn't a Goodreads, StoryGraph, or Audible export")
	rec = api.do(http.MethodGet, "/imports/draft?today="+today, nil)
	assert.Equal(t, http.StatusNoContent, rec.Code, "a refused file leaves no draft")
}

func TestAudible_RefusesAListeningHistoryThatUnpacksTooLarge(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	// The entry claims more than Shisho unpacks, which it refuses without
	// unpacking any of it.
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	content := []byte(audibleCSV(t))
	f, err := w.CreateRaw(&zip.FileHeader{
		Name: audibleDir + "Listening History.csv", Method: zip.Store,
		CRC32: crc32.ChecksumIEEE(content), CompressedSize64: uint64(len(content)), UncompressedSize64: maxEntryBytes + 1,
	})
	require.NoError(t, err)
	_, err = f.Write(content)
	require.NoError(t, err)
	require.NoError(t, w.Close())

	rec := api.upload(buf.String())
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), "too large")
}

func TestAudible_RefusesAListeningHistoryWithTooManyStretches(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	var b strings.Builder
	b.WriteString(utf8BOM + strings.Join(audibleHeader, ",") + "\n")
	for i := range maxStretches + 1 {
		fmt.Fprintf(&b, "%s,3.93.2,Yes,FullTitle,36000000,0,Download,2026-03-01,%d,1000,Offline,UTC,1.00,Many,2026-03-01,%d,Audible\n", orchard.asin, i+1000, i)
	}

	rec := api.upload(b.String())
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "stretches of listening, more than Shisho imports at once")
}

func TestAudible_LeavesOutSamplesRepeatsAndBriefListening(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	sample := orchard.stretch("2026-02-20", 0, 5*minute, 5*minute)
	sample["Audio Type"], sample["Book Length Milliseconds"] = "CatalogSample", strconv.Itoa(5*minute)
	part1 := orchard.listen("2026-03-01", 0, 300)
	part1["Product Name"] = "The Glass Orchard (Unabridged) Part 1"
	part2 := orchard.listen("2026-03-01", 0, 300)
	part2["Product Name"] = "The Glass Orchard (Unabridged) Part 2"
	tap := orchard.stretch("2026-03-02", 300*minute, 300*minute+5000, 5000)
	brief := audiobook{asin: "B0TESTBRIE", product: "A Short Walk", minutes: 300}
	preview := audiobook{asin: "B0TESTPREV", product: "Only a Preview", minutes: 300}
	previewRow := preview.listen("2026-03-01", 0, 30)
	previewRow["Audio Type"] = "Preview"

	draft := api.mustUpload(audibleCSV(t,
		sample, part1, part2, tap, orchard.listen("2026-03-04", 300, 600),
		brief.listen("2026-03-01", 0, 4), previewRow,
	))
	require.Len(t, draft.Rows, 2, "a title only sampled is left out")
	assert.True(t, rowsByTitle(draft)["A Short Walk"].LeftOut, "and one under five minutes waits to be brought in")
	row := rowsByTitle(draft)["The Glass Orchard"]
	assert.Equal(t, "The Glass Orchard", row.Data.Title)
	assert.Equal(t, []string{"finished 2026-03-01..2026-03-04 end"}, listeningPasses(row), "the sample's length isn't the title's")
	assert.Equal(t, 2, row.Listening.Sessions, "a part's repeated row and a tap on play are left out")
	assert.Equal(t, 600*60, row.Listening.Seconds)
	assert.Equal(t, "2026-03-01", row.Listening.FirstDay)
	assert.Equal(t, "2026-03-04", row.Listening.LastDay)
}

func TestAudible_FinishesBothWaysTheAppsLoggedThem(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	credits := audiobook{asin: "B0TESTCRED", product: "Stopped in the Credits", minutes: 600}
	old := audiobook{asin: "B0TESTOLDA", product: "An Older App", minutes: 600}
	fast := audiobook{asin: "B0TESTFAST", product: "At One and a Half", minutes: 600}
	fastReset := fast.stretch("2026-03-03", 300*minute, 0, 200*minute)
	fastReset["Narration Speed"] = "1.50"
	short := audiobook{asin: "B0TESTSHRT", product: "Stopped and Reset", minutes: 600}

	rows := rowsByTitle(api.mustUpload(audibleCSV(t,
		credits.listen("2026-03-01", 0, 300), credits.listen("2026-03-02", 300, 571),
		old.listen("2026-03-01", 0, 300), old.reset("2026-03-02", 300),
		fast.listen("2026-03-01", 0, 300), fastReset,
		// Back to the start after a few minutes isn't the end.
		short.listen("2026-03-01", 0, 300), short.stretch("2026-03-02", 300*minute, 0, 10*minute),
	)))
	assert.Equal(t, []string{"finished 2026-03-01..2026-03-02 end"}, listeningPasses(rows["Stopped in the Credits"]), "95% through is a finish")
	assert.Equal(t, []string{"finished 2026-03-01..2026-03-02 reset"}, listeningPasses(rows["An Older App"]))
	assert.Equal(t, []string{"finished 2026-03-01..2026-03-03 reset"}, listeningPasses(rows["At One and a Half"]), "the time taken is at its speed")
	assert.Equal(t, []string{"asks 2026-03-01..2026-03-02 none"}, listeningPasses(rows["Stopped and Reset"]))
}

func TestAudible_TheLibraryFinishesATitleOnlyWhenTheListeningCant(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	other := audiobook{asin: "B0TESTOTHR", product: "Heard Elsewhere", minutes: 600}
	history := audibleCSV(t,
		orchard.listen("2026-03-01", 0, 300),
		other.listen("2026-03-01", 0, 300),
	)
	library := audibleLibraryCSV(t,
		orchard.shelf("The Glass Orchard", "Mara Quill", true),
		other.shelf("Heard Elsewhere", "Ida Brook", false),
	)

	rows := rowsByTitle(api.mustUpload(audibleZip(t, history, library)))
	assert.Equal(t, []string{"finished 2026-03-01..2026-03-01 library"}, listeningPasses(rows["The Glass Orchard"]))
	assert.Equal(t, []string{"asks 2026-03-01..2026-03-01 none"}, listeningPasses(rows["Heard Elsewhere"]))
}

func TestAudible_PassesFollowFinishes(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	restart := audiobook{asin: "B0TESTREST", product: "Started Over", minutes: 600}
	reread := audiobook{asin: "B0TESTREAD", product: "Heard Twice", minutes: 600}
	rewind := audiobook{asin: "B0TESTREWD", product: "The Ending Again", minutes: 600}
	extra := audiobook{asin: "B0TESTXTRA", product: "A Favorite Chapter", minutes: 600}
	credits := audiobook{asin: "B0TESTCRDT", product: "Credits the Next Day", minutes: 600}

	rows := rowsByTitle(api.mustUpload(audibleCSV(t,
		restart.listen("2026-01-01", 0, 200), restart.listen("2026-01-10", 0, 300), restart.listen("2026-01-12", 300, 600),
		reread.listen("2026-01-01", 0, 600), reread.listen("2026-05-01", 0, 300), reread.listen("2026-05-03", 300, 600),
		rewind.listen("2026-01-01", 0, 600), rewind.listen("2026-01-05", 540, 600),
		extra.listen("2026-01-01", 0, 600), extra.listen("2026-02-01", 100, 160),
		credits.listen("2026-01-01", 0, 580), credits.listen("2026-01-02", 580, 600),
	)))
	assert.Equal(t, []string{"finished 2026-01-01..2026-01-12 end"}, listeningPasses(rows["Started Over"]), "starting over without finishing is one pass")
	assert.Equal(t, []string{"finished 2026-01-01..2026-01-01 end", "finished 2026-05-01..2026-05-03 end"}, listeningPasses(rows["Heard Twice"]))
	assert.Equal(t, []string{"finished 2026-01-01..2026-01-01 end"}, listeningPasses(rows["The Ending Again"]), "a rewind near the end isn't a reread")
	assert.Equal(t, 1, rows["The Ending Again"].Listening.Extra.Sessions)
	assert.Equal(t, []string{"finished 2026-01-01..2026-01-01 end"}, listeningPasses(rows["A Favorite Chapter"]))
	assert.Equal(t, HistoryImportListeningTime{Seconds: 3600, Sessions: 1}, rows["A Favorite Chapter"].Listening.Extra)
	assert.Equal(t, []string{"finished 2026-01-01..2026-01-02 end"}, listeningPasses(rows["Credits the Next Day"]), "the credits carry on the pass")
	assert.Zero(t, rows["Credits the Next Day"].Listening.Extra.Sessions)
	assert.Equal(t, 2, rows["Heard Twice"].Data.ReadCount)
}

func TestAudible_AStoppedTitleWaitsForTheReadersAnswer(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B)
	content := audibleZip(t,
		audibleCSV(t, orchard.listen("2026-03-01", 0, 100), orchard.listen("2026-03-02", 100, 200)),
		audibleLibraryCSV(t, orchard.shelf("The Glass Orchard", "Mara Quill", false)),
	)

	row := api.mustUpload(content).Rows[0]
	require.True(t, row.Listening.Passes[0].Asks)
	assert.False(t, row.Ready, "nothing to apply until the reader answers")
	rec := api.updateRow(row.ID, UpdateHistoryImportRowPayload{Confirmed: new(true)})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())

	resp := api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Outcome: strp(models.ReadThroughOutcomeAbandoned)})
	row = resp.Rows[0]
	assert.True(t, row.Confirmed, "answering confirms it")
	assert.Equal(t, models.ReadThroughOutcomeAbandoned, row.Listening.Passes[0].Outcome)
	row = api.draft().Rows[0]
	assert.Equal(t, models.ReadThroughOutcomeAbandoned, row.Listening.Passes[0].Outcome, "the answer is kept with the draft")

	api.mustApply()
	assert.Equal(t, []string{"abandoned 2026-03-01..2026-03-02"}, passes(api.book(book.ID).ReadThroughs))
}

func TestAudible_AStoppedTitleCanStillBeUnderway(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B)

	row := api.mustUpload(audibleCSV(t, orchard.listen("2026-03-01", 0, 100))).Rows[0]
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &book.ID})
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Outcome: strp(models.ReadThroughOutcomeUnderway)})
	api.mustApply()
	assert.Equal(t, []string{"underway 2026-03-01..?"}, passes(api.book(book.ID).ReadThroughs))
}

func TestAudible_AStoppedTitleIsntAskedAboutWhenShishoEndedItThen(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B)
	api.transition(book.ID, "finish")
	api.patchReadThrough(api.book(book.ID).ReadThroughs[0].ID, strp("2026-02-25"), strp("2026-03-05"))
	content := audibleZip(t,
		audibleCSV(t, orchard.listen("2026-03-01", 0, 100), orchard.listen("2026-03-02", 100, 200)),
		audibleLibraryCSV(t, orchard.shelf("The Glass Orchard", "Mara Quill", false)),
	)

	row := api.mustUpload(content).Rows[0]
	require.False(t, row.Listening.Passes[0].Asks)
	assert.True(t, row.Listening.Passes[0].FromShisho)
	assert.Equal(t, models.ReadThroughOutcomeFinished, row.Listening.Passes[0].Outcome)
	api.confirmAll()
	api.mustApply()
	assert.Equal(t, []string{"finished 2026-02-25..2026-03-05"}, passes(api.book(book.ID).ReadThroughs), "joined, with Shisho's days")
	rt := api.book(book.ID).ReadThroughs[0]
	assert.Len(t, api.readThroughSessions(rt.ID).Items, 2)
}

func TestAudible_SessionsKnowOnlyTheirDay(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	api.setTimeZone("Pacific/Auckland")
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	marathon := audiobook{asin: "B0TESTMARA", product: "A Very Long Day", minutes: 1200}
	content := audibleZip(t,
		audibleCSV(t,
			orchard.listen("2026-03-01", 0, 60), orchard.listen("2026-03-01", 60, 90), orchard.listen("2026-03-04", 90, 600),
			marathon.stretch("2026-03-05", 0, 1200*minute, 900*minute),
		),
		audibleLibraryCSV(t, orchard.shelf("The Glass Orchard", "Mara Quill", true)),
	)

	applied := api.importAll(content)
	assert.Equal(t, 4, applied.SessionsCreated)
	rt := api.book(book.ID).ReadThroughs[0]
	resp := api.readThroughSessions(rt.ID)
	require.Len(t, resp.Items, 3)
	assert.Equal(t, "Pacific/Auckland", resp.TimeZone)
	byStart := map[string]reading.ReadThroughSession{}
	for _, s := range resp.Items {
		assert.True(t, s.DayOnly)
		assert.Equal(t, models.ReadingSourceAudible, s.Source)
		assert.Equal(t, models.ReadingKindListening, s.Kind)
		_, offset := s.StartedAt.Zone()
		assert.Equal(t, 13*3600, offset, "in the user's zone")
		byStart[s.StartedAt.Format("2006-01-02 15:04")] = s
	}
	first, second := byStart["2026-03-01 12:00"], byStart["2026-03-01 13:00"]
	assert.Equal(t, 3600, first.Seconds, "the day's sessions follow one another from noon")
	assert.Equal(t, "2026-03-01 13:00", first.EndedAt.Format("2006-01-02 15:04"))
	assert.Equal(t, 1800, second.Seconds)
	assert.InDelta(t, 0.10, second.StartPercentage, 0.001)
	assert.InDelta(t, 0.15, second.EndPercentage, 0.001)
	assert.Equal(t, 510*60, byStart["2026-03-04 12:00"].Seconds)

	var long *models.ReadingSession
	for _, s := range api.sessions() {
		if *s.Day == "2026-03-05" {
			long = s
		}
	}
	require.NotNil(t, long)
	assert.Equal(t, "2026-03-05 08:59:59", long.StartedAt.UTC().Format(time.DateTime), "a day too full for the afternoon starts earlier")
	assert.Equal(t, "2026-03-05 23:59:59", long.EndedAt.UTC().Format(time.DateTime))

	api.setTimeZone("Pacific/Honolulu")
	for _, s := range api.readThroughSessions(rt.ID).Items {
		_, offset := s.StartedAt.Zone()
		assert.Equal(t, -10*3600, offset)
		assert.Contains(t, []string{"2026-03-01", "2026-03-04"}, s.StartedAt.Format(time.DateOnly), "the day stays put")
	}
}

func TestAudible_SessionsGoToTheBooksAudiobookFile(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	lib := newLibrary(t, db)
	content := audibleCSV(t, orchard.listen("2026-03-01", 0, 600))
	fileOf := func(api *importAPI) *int {
		sessions := api.sessions()
		require.Len(t, sessions, 1)
		return sessions[0].FileID
	}

	byASIN := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB)
	lib.addFile(byASIN, models.FileTypeM4B, 600*60)
	asinFile := lib.addFile(byASIN, models.FileTypeM4B, 300*60, models.IdentifierTypeASIN, orchard.asin)
	api := newImportAPI(t, db, newUser(t, db, "asin"))
	api.mustUpload(content)
	rowID := api.draft().Rows[0].ID
	api.mustUpdateRow(rowID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &byASIN.ID, Confirmed: new(true)})
	api.mustApply()
	assert.Equal(t, &asinFile.ID, fileOf(api), "the File with the title's ASIN")

	byLength := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B)
	lib.addFile(byLength, models.FileTypeM4B, 300*60)
	closest := lib.addFile(byLength, models.FileTypeMP3, 590*60)
	api = newImportAPI(t, db, newUser(t, db, "length"))
	rowID = api.mustUpload(content).Rows[0].ID
	api.mustUpdateRow(rowID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &byLength.ID, Confirmed: new(true)})
	api.mustApply()
	assert.Equal(t, &closest.ID, fileOf(api), "the File closest in length")

	ebook := lib.add("Only in Print", []string{"Mara Quill"}, models.FileTypeEPUB)
	api = newImportAPI(t, db, newUser(t, db, "print"))
	rowID = api.mustUpload(content).Rows[0].ID
	api.mustUpdateRow(rowID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &ebook.ID, Confirmed: new(true)})
	api.mustApply()
	assert.Nil(t, fileOf(api), "a Book with no audiobook File keeps them on its Read-through")
	rt := api.book(ebook.ID).ReadThroughs[0]
	assert.Len(t, api.readThroughSessions(rt.ID).Items, 1)

	api = newImportAPI(t, db, newUser(t, db, "unlinked"))
	unknown := audiobook{asin: "B0TESTUNKN", product: "Nowhere in the Library", minutes: 600}
	api.importAll(audibleCSV(t, unknown.listen("2026-03-01", 0, 600)))
	unlinked := api.unlinkedReadThroughs()
	require.Len(t, unlinked, 1)
	sessions := api.sessions()
	require.Len(t, sessions, 1)
	assert.Nil(t, sessions[0].FileID)
	assert.Equal(t, &unlinked[0].ID, sessions[0].ReadThroughID)
}

func TestAudible_ListeningAfterAFinishIsTimeWithNoReadThrough(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)

	api.importAll(audibleCSV(t, orchard.listen("2026-03-01", 0, 600), orchard.listen("2026-04-01", 100, 160)))
	assert.Equal(t, []string{"finished 2026-03-01..2026-03-01"}, passes(api.book(book.ID).ReadThroughs))
	sessions := api.sessions()
	require.Len(t, sessions, 2)
	assert.NotNil(t, sessions[0].ReadThroughID)
	assert.Nil(t, sessions[1].ReadThroughID, "the later listening is on the File alone")
	assert.NotNil(t, sessions[1].FileID)

	assert.Equal(t, 1, api.book(book.ID).OtherSessionCount, "the Book's page lists it apart")
	rec := api.do(http.MethodGet, fmt.Sprintf("/books/%d/other-sessions", book.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	others := decode[reading.ReadThroughSessionsResponse](t, rec)
	require.Len(t, others.Items, 1)
	assert.Equal(t, sessions[1].ID, others.Items[0].ID)
	assert.True(t, others.Items[0].DayOnly)
}

func TestAudible_ImportingAgainAddsOnlyNewListening(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	first := audibleCSV(t, orchard.listen("2026-03-01", 0, 100), orchard.listen("2026-03-02", 100, 200))

	row := api.mustUpload(first).Rows[0]
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Outcome: strp(models.ReadThroughOutcomeUnderway)})
	api.mustApply()

	row = api.mustUpload(first).Rows[0]
	assert.False(t, row.Listening.Passes[0].Asks, "the answer isn't asked for again")
	assert.Equal(t, models.ReadThroughOutcomeUnderway, row.Listening.Passes[0].Outcome)
	assert.Zero(t, row.Listening.NewSessions)
	api.confirmAll()
	applied := api.mustApply()
	assert.Zero(t, applied.SessionsCreated)
	assert.Zero(t, applied.ReadThroughsCreated)
	assert.Len(t, api.sessions(), 2)

	newer := audibleCSV(t, orchard.listen("2026-03-01", 0, 100), orchard.listen("2026-03-02", 100, 200), orchard.listen("2026-03-09", 200, 600))
	row = api.mustUpload(newer).Rows[0]
	assert.Equal(t, 1, row.Listening.NewSessions)
	api.confirmAll()
	applied = api.mustApply()
	assert.Equal(t, 1, applied.SessionsCreated)
	assert.Zero(t, applied.ReadThroughsCreated, "the underway Read-through is finished, not joined by another")
	rts := api.book(book.ID).ReadThroughs
	assert.Equal(t, []string{"finished 2026-03-01..2026-03-09"}, passes(rts))
	assert.Len(t, api.readThroughSessions(rts[0].ID).Items, 3)
}

func TestAudible_DeletedSessionsAndReadThroughsComeBack(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	content := audibleCSV(t, orchard.listen("2026-03-01", 0, 300), orchard.listen("2026-03-02", 300, 600))
	api.importAll(content)
	rt := api.book(book.ID).ReadThroughs[0]

	session := api.readThroughSessions(rt.ID).Items[0]
	rec := api.do(http.MethodDelete, fmt.Sprintf("/sessions/%d", session.ID), nil)
	require.Less(t, rec.Code, 300, rec.Body.String())
	applied := api.importAll(content)
	assert.Equal(t, 1, applied.SessionsCreated)
	assert.Zero(t, applied.ReadThroughsCreated)
	assert.Len(t, api.readThroughSessions(rt.ID).Items, 2)

	rec = api.do(http.MethodDelete, fmt.Sprintf("/read-throughs/%d", rt.ID), nil)
	require.Less(t, rec.Code, 300, rec.Body.String())
	require.Empty(t, api.book(book.ID).ReadThroughs)
	applied = api.importAll(content)
	assert.Equal(t, 2, applied.SessionsCreated)
	assert.Equal(t, 1, applied.ReadThroughsCreated)
	assert.Equal(t, []string{"finished 2026-03-01..2026-03-02"}, passes(api.book(book.ID).ReadThroughs))
}

func TestAudible_SessionsJoinAShishoReadThroughKeepingItsDays(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	api.transition(book.ID, "finish")
	api.patchReadThrough(api.book(book.ID).ReadThroughs[0].ID, strp("2026-03-01"), strp("2026-03-12"))

	row := api.mustUpload(audibleCSV(t, orchard.listen("2026-03-02", 0, 300), orchard.listen("2026-03-10", 300, 600))).Rows[0]
	require.Len(t, row.Plan.Combines, 1)
	assert.True(t, row.Plan.Combines[0].Conflict)
	api.confirmAll()
	applied := api.mustApply()
	assert.Zero(t, applied.ReadThroughsCreated)
	assert.Equal(t, 2, applied.SessionsCreated)
	rts := api.book(book.ID).ReadThroughs
	assert.Equal(t, []string{"finished 2026-03-01..2026-03-12"}, passes(rts), "Shisho's days stay")
	assert.Len(t, api.readThroughSessions(rts[0].ID).Items, 2)
}

func TestAudible_TheImportRecordCountsSessions(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	unknown := audiobook{asin: "B0TESTUNKN", product: "Nowhere in the Library", minutes: 600}

	applied := api.importAll(audibleCSV(t, unknown.listen("2026-03-01", 0, 300), unknown.listen("2026-03-02", 300, 600)))
	assert.Equal(t, models.HistoryImportServiceAudible, applied.Service)
	assert.Equal(t, 2, applied.SessionsCreated)
	rec := api.do(http.MethodGet, "/imports", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"sessions_created":2`)
}

func TestAudible_AStretchLoggedTwiceOrWithABadLengthCountsOnce(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	logged := orchard.listen("2026-03-01", 0, 300)
	again := orchard.listen("2026-03-01", 0, 300)
	again["App Version"], again["Listening Mode"] = "3.94.0", "Streaming"
	bad := orchard.stretch("2026-03-02", 300*minute, 600*minute, 9_000_000_000_000)

	row := api.mustUpload(audibleCSV(t, logged, again, bad)).Rows[0]
	assert.Equal(t, 2, row.Listening.Sessions, "the same day, positions and time taken is one stretch")
	assert.Equal(t, 300*60+24*3600, row.Listening.Seconds, "a stretch takes a day at most")
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetUnlinked), Confirmed: new(true)})
	applied := api.mustApply()
	assert.Equal(t, 2, applied.SessionsCreated)
}

func TestAudible_ATitleSubtitleJoinsItsTitle(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	shelf := orchard.shelf("The Glass Orchard", "Mara Quill", true)
	shelf["Subtitle"] = "A Novel"

	row := api.mustUpload(audibleZip(t, audibleCSV(t, orchard.listen("2026-03-01", 0, 600)), audibleLibraryCSV(t, shelf))).Rows[0]
	assert.Equal(t, "The Glass Orchard: A Novel", row.Data.Title)
}

func TestAudible_ListeningAfterAFinishStartsOverOnlyFromTheFirstHalf(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	back := audiobook{asin: "B0TESTBACK", product: "Back to the Start", minutes: 600}
	ahead := audiobook{asin: "B0TESTAHED", product: "Ahead to the End", minutes: 600}

	rows := rowsByTitle(api.mustUpload(audibleCSV(t,
		// A revisit of the end, then a reread from the start.
		back.listen("2026-01-01", 0, 600), back.listen("2026-02-01", 540, 560),
		back.listen("2026-03-01", 0, 300), back.listen("2026-03-05", 300, 600),
		// A dip into the first chapter, then a revisit of the end that
		// finishes again.
		ahead.listen("2026-01-01", 0, 600), ahead.listen("2026-02-01", 10, 40), ahead.listen("2026-03-01", 500, 600),
	)))
	assert.Equal(t, []string{"finished 2026-01-01..2026-01-01 end", "finished 2026-03-01..2026-03-05 end"}, listeningPasses(rows["Back to the Start"]))
	assert.Equal(t, 1, rows["Back to the Start"].Listening.Extra.Sessions)
	assert.Equal(t, []string{"finished 2026-01-01..2026-01-01 end"}, listeningPasses(rows["Ahead to the End"]), "listening from the first half that later skips to the end isn't a reread")
	assert.Equal(t, 2, rows["Ahead to the End"].Listening.Extra.Sessions)
}

func TestAudible_AStretchResetBeforeTheEndEndsWhereItsTimeTookIt(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	reset := audiobook{asin: "B0TESTRSET", product: "Stopped and Reset", minutes: 600}

	row := api.mustUpload(audibleCSV(t, reset.listen("2026-03-01", 0, 300), reset.stretch("2026-03-02", 300*minute, 0, 30*minute))).Rows[0]
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetUnlinked)})
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Outcome: strp(models.ReadThroughOutcomeAbandoned)})
	api.mustApply()
	sessions := api.sessions()
	require.Len(t, sessions, 2)
	assert.InDelta(t, 0.5, sessions[1].StartPercentage, 0.001)
	assert.InDelta(t, 330.0/600, sessions[1].EndPercentage, 0.001, "not back at the start")
}

func TestAudible_ARereadInANewerExportTakesItsEarlierListening(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	older := []map[string]string{orchard.listen("2026-01-01", 0, 600), orchard.listen("2026-05-01", 0, 300)}

	api.importAll(audibleCSV(t, older...))
	assert.Equal(t, []string{"finished 2026-01-01..2026-01-01"}, passes(api.book(book.ID).ReadThroughs))
	api.importAll(audibleCSV(t, append(older, orchard.listen("2026-05-03", 300, 600))...))
	rts := api.book(book.ID).ReadThroughs
	require.Equal(t, []string{"finished 2026-01-01..2026-01-01", "finished 2026-05-01..2026-05-03"}, passes(rts))
	for _, rt := range rts {
		assert.Len(t, api.readThroughSessions(rt.ID).Items, map[string]int{"2026-01-01": 1, "2026-05-01": 2}[*rt.BeginDay])
	}
	for _, s := range api.sessions() {
		assert.NotNil(t, s.ReadThroughID, "nothing is left off the reread")
	}
}

func TestAudible_AStoppedTitleStillListeningLeavesShishosUnderwayReadThrough(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	first := []map[string]string{orchard.listen("2026-03-01", 0, 100)}

	row := api.mustUpload(audibleCSV(t, first...)).Rows[0]
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Outcome: strp(models.ReadThroughOutcomeAbandoned)})
	api.mustApply()
	api.transition(book.ID, "start")

	row = api.mustUpload(audibleCSV(t, append(first, orchard.listen("2026-03-03", 100, 200))...)).Rows[0]
	require.True(t, row.Listening.Passes[0].Asks, "new listening asks again")
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Outcome: strp(models.ReadThroughOutcomeUnderway)})
	api.mustApply()
	assert.Equal(t, []string{"abandoned 2026-03-01..2026-03-01", "underway " + today + "..?"}, passes(api.book(book.ID).ReadThroughs),
		"a Book has one Read-through underway, so the earlier one stays ended, with its days")
}

func TestAudible_ATitleMovedToAnotherBookTakesItsListening(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	wrong := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	right := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB)
	rightAudio := lib.addFile(right, models.FileTypeM4B, 600*60)
	content := audibleCSV(t, orchard.listen("2026-03-01", 0, 300), orchard.listen("2026-03-02", 300, 600), orchard.listen("2026-04-01", 100, 160))
	api.importAll(content)
	require.Len(t, api.book(wrong.ID).ReadThroughs, 1)

	row := api.mustUpload(content).Rows[0]
	resp := api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &right.ID, Confirmed: new(true)})
	assert.Equal(t, 3, resp.Rows[0].Listening.NewSessions, "what's on the other Book is new to this one")
	applied := api.mustApply()
	assert.Equal(t, 3, applied.SessionsCreated)
	rts := api.book(right.ID).ReadThroughs
	require.Equal(t, []string{"finished 2026-03-01..2026-03-02"}, passes(rts))
	assert.Len(t, api.readThroughSessions(rts[0].ID).Items, 2)
	sessions := api.sessions()
	require.Len(t, sessions, 3)
	for _, s := range sessions {
		assert.Equal(t, &rightAudio.ID, s.FileID)
	}
	assert.Empty(t, api.readThroughSessions(api.book(wrong.ID).ReadThroughs[0].ID).Items)
}

func TestAudible_AReturningSessionTakesItsPlaceInTheDay(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	content := audibleCSV(t, orchard.listen("2026-03-01", 0, 60), orchard.listen("2026-03-01", 60, 90), orchard.listen("2026-03-04", 90, 600))
	api.importAll(content)
	rt := api.book(book.ID).ReadThroughs[0]
	first := api.readThroughSessions(rt.ID).Items[0]
	require.InDelta(t, 0, first.StartPercentage, 0.001)

	rec := api.do(http.MethodDelete, fmt.Sprintf("/sessions/%d", first.ID), nil)
	require.Less(t, rec.Code, 300, rec.Body.String())
	api.importAll(content)
	starts := map[string]float64{}
	for _, s := range api.readThroughSessions(rt.ID).Items {
		starts[s.StartedAt.UTC().Format("2006-01-02 15:04")] = s.StartPercentage
	}
	assert.InDelta(t, 0, starts["2026-03-01 12:00"], 0.001, "the day's sessions follow one another by position")
	assert.InDelta(t, 0.1, starts["2026-03-01 13:00"], 0.001)
}

func TestAudible_AFinishFoundOnceLinkedFinishesTheBooksReadThrough(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	first := []map[string]string{orchard.listen("2026-03-01", 0, 100)}
	row := api.mustUpload(audibleCSV(t, first...)).Rows[0]
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetUnlinked)})
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Outcome: strp(models.ReadThroughOutcomeUnderway)})
	api.mustApply()
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	api.transition(book.ID, "start")

	row = api.mustUpload(audibleCSV(t, append(first, orchard.listen("2026-03-09", 100, 600))...)).Rows[0]
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &book.ID, Confirmed: new(true)})
	// mustApply checks the review said what applying did.
	api.mustApply()
	rts := api.book(book.ID).ReadThroughs
	require.Len(t, rts, 1, "linking joins the unlinked one to the Book's, which the finish then ends")
	assert.Equal(t, models.ReadThroughOutcomeFinished, rts[0].Outcome)
	assert.Empty(t, api.unlinkedReadThroughs())
}

func TestAudible_ASampleNeverHidesTheTitlesListening(t *testing.T) {
	t.Parallel()
	sample := orchard.stretch("2026-03-01", 0, 5*minute, 5*minute)
	sample["Audio Type"], sample["Book Length Milliseconds"] = "CatalogSample", strconv.Itoa(5*minute)
	opening := orchard.listen("2026-03-01", 0, 5)
	rest := orchard.listen("2026-03-02", 5, 600)
	for name, rows := range map[string][]map[string]string{
		"sample first": {sample, opening, rest},
		"sample last":  {opening, sample, rest},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			db := testdb.New(t)
			api := newImportAPI(t, db, newUser(t, db, "reader"))
			row := api.mustUpload(audibleCSV(t, rows...)).Rows[0]
			assert.Equal(t, 2, row.Listening.Sessions)
			assert.Equal(t, []string{"finished 2026-03-01..2026-03-02 end"}, listeningPasses(row))
		})
	}
}

func TestAudible_AStretchCountsOnceHoweverItsEndWasLogged(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	reset := audiobook{asin: "B0TESTRSET", product: "Stopped and Reset", minutes: 600}
	backward := reset.listen("2026-03-03", 130, 600)
	backward["End Date"] = "2026-03-02"

	row := api.mustUpload(audibleCSV(t,
		reset.listen("2026-03-01", 0, 100),
		// The same stretch, once logged as ending at position 0.
		reset.stretch("2026-03-02", 100*minute, 0, 30*minute), reset.listen("2026-03-02", 100, 130),
		backward,
	)).Rows[0]
	assert.Equal(t, 3, row.Listening.Sessions)
	assert.Equal(t, []string{"finished 2026-03-01..2026-03-03 end"}, listeningPasses(row), "a stretch never ends before its day")
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetUnlinked), Confirmed: new(true)})
	assert.Equal(t, 3, api.mustApply().SessionsCreated)
}

func TestAudible_ARereadThroughAStretchLoggedAtZeroStaysAReread(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	row := api.mustUpload(audibleCSV(t,
		orchard.listen("2026-01-01", 0, 600),
		orchard.listen("2026-02-01", 0, 280),
		orchard.stretch("2026-02-02", 280*minute, 0, 40*minute),
		orchard.listen("2026-02-03", 320, 600),
	)).Rows[0]
	assert.Equal(t, []string{"finished 2026-01-01..2026-01-01 end", "finished 2026-02-01..2026-02-03 end"}, listeningPasses(row))
	assert.Zero(t, row.Listening.Extra.Sessions)
}

func TestAudible_ATitleMovedToAnotherUnlinkedReadThroughTakesItsListening(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lantern := audiobook{asin: "B0TESTLANT", product: "The Lantern Road", minutes: 600}
	api.importAll(audibleCSV(t, orchard.listen("2026-03-01", 0, 600)))
	api.importAll(audibleCSV(t, lantern.listen("2026-03-01", 0, 600)))
	byTitle := map[string]int{}
	for _, rt := range api.unlinkedReadThroughs() {
		byTitle[*rt.BookTitle] = rt.ID
	}
	require.Len(t, byTitle, 2)

	row := api.mustUpload(audibleCSV(t, orchard.listen("2026-03-01", 0, 600))).Rows[0]
	lanternRT := byTitle["The Lantern Road"]
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetUnlinked), ReadThroughID: &lanternRT, Confirmed: new(true)})
	api.mustApply()
	for _, s := range api.sessions() {
		assert.NotEqual(t, byTitle["The Glass Orchard"], *s.ReadThroughID, "nothing stays on the Read-through the title left")
	}
}

func TestAudible_ListeningImportedUnlinkedGoesToTheAudiobookOnceShishoHasIt(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	content := audibleCSV(t, orchard.listen("2026-03-01", 0, 300), orchard.listen("2026-03-02", 300, 600))
	api.importAll(content)
	for _, s := range api.sessions() {
		require.Nil(t, s.FileID)
	}

	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeEPUB)
	audio := lib.addFile(book, models.FileTypeM4B, 600*60, models.IdentifierTypeASIN, orchard.asin)
	row := api.mustUpload(content).Rows[0]
	api.mustUpdateRow(row.ID, UpdateHistoryImportRowPayload{Target: strp(models.HistoryImportTargetBook), BookID: &book.ID, Confirmed: new(true)})
	applied := api.mustApply()
	assert.Zero(t, applied.SessionsCreated)
	sessions := api.sessions()
	require.Len(t, sessions, 2)
	for _, s := range sessions {
		assert.Equal(t, &audio.ID, s.FileID)
	}
	assert.InDelta(t, 0.5, sessions[1].StartPercentage, 0.001)
	assert.Empty(t, api.unlinkedReadThroughs())
}

func TestAudible_TheReviewListsARowsSessions(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)

	// A start that went nowhere, the listening weeks later that finished
	// it, and listening again after.
	row := api.mustUpload(audibleCSV(t,
		orchard.listen("2026-02-01", 0, 1),
		orchard.listen("2026-03-01", 0, 300),
		orchard.listen("2026-03-04", 300, 600),
		orchard.listen("2026-04-01", 60, 120),
	)).Rows[0]

	rec := api.do(http.MethodGet, fmt.Sprintf("/imports/draft/rows/%d/sessions", row.ID), nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	got := decode[[]HistoryImportRowSession](t, rec)
	require.Len(t, got, 4)
	assert.Equal(t, HistoryImportRowSession{Day: "2026-02-01", Seconds: 60, StartPercentage: 0, EndPercentage: 1.0 / 600, Pass: 0}, got[0])
	assert.Equal(t, HistoryImportRowSession{Day: "2026-03-01", Seconds: 300 * 60, StartPercentage: 0, EndPercentage: 0.5, Pass: 0}, got[1])
	assert.Equal(t, HistoryImportRowSession{Day: "2026-03-04", Seconds: 300 * 60, StartPercentage: 0.5, EndPercentage: 1, Pass: 0}, got[2])
	assert.Equal(t, HistoryImportRowSession{Day: "2026-04-01", Seconds: 60 * 60, StartPercentage: 0.1, EndPercentage: 0.2, Pass: -1}, got[3], "listening after the finish is no pass's")

	rec = api.do(http.MethodGet, "/imports/draft/rows/999999/sessions", nil)
	assert.Equal(t, http.StatusNotFound, rec.Code, "a row of no draft of the user's")

	// Another user with a draft of their own can't read this one's rows.
	other := newImportAPI(t, db, newUser(t, db, "other"))
	other.mustUpload(audibleCSV(t, orchard.listen("2026-05-01", 0, 60)))
	rec = other.do(http.MethodGet, fmt.Sprintf("/imports/draft/rows/%d/sessions", row.ID), nil)
	assert.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
}

func TestAudible_StoppingJustShortOfTheEndAsksHowItEnded(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	long := audiobook{asin: "B0TESTLONG", product: "Nearly There", minutes: 1000}

	row := api.mustUpload(audibleCSV(t, long.listen("2026-03-01", 0, 500), long.listen("2026-03-02", 500, 949))).Rows[0]
	assert.Equal(t, []string{"asks 2026-03-01..2026-03-02 none"}, listeningPasses(row), "94.9% through isn't a finish")
	assert.True(t, row.Listening.Passes[0].Asks)
}

func TestAudible_TheLibraryCantUnfinishABookTheListeningFinished(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B)
	// Opening a finished book again clears its library flag.
	content := audibleZip(t,
		audibleCSV(t, orchard.listen("2026-03-01", 0, 300), orchard.listen("2026-03-04", 300, 600), orchard.listen("2026-04-01", 100, 110)),
		audibleLibraryCSV(t, orchard.shelf("The Glass Orchard", "Mara Quill", false)),
	)

	row := api.mustUpload(content).Rows[0]
	assert.Equal(t, []string{"finished 2026-03-01..2026-03-04 end"}, listeningPasses(row))
	api.toBook(book)
	api.mustApply()
	assert.Equal(t, []string{"finished 2026-03-01..2026-03-04"}, passes(api.book(book.ID).ReadThroughs))
}

func TestAudible_RefusesAListeningHistoryThatUnpacksLargerThanItsHeaderSays(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	// The entry claims a little over a megabyte, the history and blank lines,
	// and really unpacks to more than Shisho reads, which compresses to
	// little enough to upload.
	history := audibleCSV(t, orchard.listen("2026-03-01", 0, 600))
	content := []byte(history + strings.Repeat("\n", maxEntryBytes+1))
	var deflated bytes.Buffer
	fw, err := flate.NewWriter(&deflated, flate.BestSpeed)
	require.NoError(t, err)
	_, err = fw.Write(content)
	require.NoError(t, err)
	require.NoError(t, fw.Close())
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	f, err := w.CreateRaw(&zip.FileHeader{
		Name: audibleDir + "Listening History.csv", Method: zip.Deflate,
		CRC32: crc32.ChecksumIEEE(content), CompressedSize64: uint64(deflated.Len()), UncompressedSize64: uint64(len(history)) + 1<<20,
	})
	require.NoError(t, err)
	_, err = f.Write(deflated.Bytes())
	require.NoError(t, err)
	require.NoError(t, w.Close())

	rec := api.upload(buf.String())
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	rec = api.do(http.MethodGet, "/imports/draft?today="+today, nil)
	assert.Equal(t, http.StatusNoContent, rec.Code, "a refused file leaves no draft")
}

func TestAudible_SessionsJoinAShishoReadThroughWithTheSameDaysWithoutAsking(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	api := newImportAPI(t, db, newUser(t, db, "reader"))
	lib := newLibrary(t, db)
	book := lib.add("The Glass Orchard", []string{"Mara Quill"}, models.FileTypeM4B, models.IdentifierTypeASIN, orchard.asin)
	api.transition(book.ID, "finish")
	api.patchReadThrough(api.book(book.ID).ReadThroughs[0].ID, strp("2026-03-02"), strp("2026-03-10"))

	row := api.mustUpload(audibleCSV(t, orchard.listen("2026-03-02", 0, 300), orchard.listen("2026-03-10", 300, 600))).Rows[0]
	require.Len(t, row.Plan.Combines, 1)
	assert.False(t, row.Plan.Combines[0].Conflict, "the days agree, so there's nothing to choose")
	api.confirmAll()
	applied := api.mustApply()
	assert.Zero(t, applied.ReadThroughsCreated)
	assert.Equal(t, 2, applied.SessionsCreated)
	rts := api.book(book.ID).ReadThroughs
	assert.Equal(t, []string{"finished 2026-03-02..2026-03-10"}, passes(rts))
	assert.Len(t, api.readThroughSessions(rts[0].ID).Items, 2)
}
