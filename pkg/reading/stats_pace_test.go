package reading

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// lengthFile adds a File of fileType with its length: words, pages, or
// seconds of audio.
func (f *statsFixture) lengthFile(book *models.Book, fileType string, length int) *models.File {
	f.t.Helper()
	file := f.addFile(book, fileType)
	column := "word_count"
	switch {
	case models.IsPageBasedFileType(fileType):
		column = "page_count"
	case models.IsAudiobookFileType(fileType):
		column = "audiobook_duration_seconds"
	}
	_, err := f.db.NewUpdate().Table("files").Set(column+" = ?", length).Where("id = ?", file.ID).Exec(f.ctx)
	require.NoError(f.t, err)
	return file
}

// timed is a measured Session of minutes in file, from one place to another.
func timed(file *models.File, at time.Time, minutes int, from, to float64) sessionSpec {
	return sessionSpec{file: file, start: at, end: at.Add(time.Duration(minutes) * time.Minute), measured: true, from: from, to: to}
}

// normalMonth adds the reading of one month in epub, a 100,000-word book,
// on the day given: 30, 45, 20, and 60 minutes at 250, 240, 280, and 220
// words a minute.
func (f *statsFixture) normalMonth(epub *models.File, day time.Time) {
	f.t.Helper()
	f.session(timed(epub, day, 30, 0.000, 0.075))
	f.session(timed(epub, day.Add(2*time.Hour), 45, 0.075, 0.183))
	f.session(timed(epub, day.Add(4*time.Hour), 20, 0.183, 0.239))
	f.session(timed(epub, day.Add(6*time.Hour), 60, 0.239, 0.371))
}

// history adds timed Sessions in 2024 covering each fraction of file in
// minutes, from the start again once the next would pass the end, so the
// user has enough Sessions for what's normal to be judged.
func (f *statsFixture) history(file *models.File, minutes int, fractions ...float64) {
	f.t.Helper()
	at := 0.0
	for i, fraction := range fractions {
		if at+fraction > 1 {
			at = 0 // read again from the start
		}
		f.session(timed(file, time.Date(2024, 1, 1+i, 9, 0, 0, 0, time.UTC), minutes, at, at+fraction))
		at += fraction
	}
}

func TestStats_PaceLeavesOutASkipAndCreditsItsTimeAtTheReadersAverage(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	book := createBook(t, f.db, "Dune")
	epub := f.lengthFile(book, models.FileTypeEPUB, 100_000)
	day := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	f.normalMonth(epub, day)
	// Two minutes jumping 40% on through the contents: 20,000 words a
	// minute.
	f.session(timed(epub, day.Add(8*time.Hour), 2, 0.371, 0.771))

	// The reader's paces have quartiles of 220 and 250, so anything over
	// 250 plus three times that spread, 367 words a minute, is a skip.
	// Pace is the average of the rest, 37,100 words in 155 minutes, and
	// Words read credits the skip's two minutes at that average.
	resp := f.stats("?year=2026")
	require.NotNil(t, resp.Pace.WordsPerMinute)
	assert.InDelta(t, 37_100.0/155, *resp.Pace.WordsPerMinute, 0.01)
	assert.InDelta(t, 37_100+2*37_100.0/155, resp.Totals.WordsRead, 1)
}

func TestStats_PaceLeavesOutTimeWithABookLeftOpen(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	book := createBook(t, f.db, "Dune")
	epub := f.lengthFile(book, models.FileTypeEPUB, 100_000)
	day := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	f.normalMonth(epub, day)
	f.session(timed(epub, day.Add(8*time.Hour), 2, 0.371, 0.771))
	// Twenty minutes open on a page while away: 10 words a minute, under
	// the quartile of 220 less three times the spread, 150.
	f.session(timed(epub, day.Add(10*time.Hour), 20, 0.771, 0.773))

	resp := f.stats("?year=2026")
	require.NotNil(t, resp.Pace.WordsPerMinute)
	assert.InDelta(t, 37_100.0/155, *resp.Pace.WordsPerMinute, 0.01, "the idle time doesn't slow it")
	assert.InDelta(t, 37_100+2*37_100.0/155+200, resp.Totals.WordsRead, 1, "the words it covered still count")
}

func TestStats_PaceBlendsDifferentKindsOfReading(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	book := createBook(t, f.db, "Dune")
	thriller := f.lengthFile(book, models.FileTypeEPUB, 360_000)
	history := f.lengthFile(book, models.FileTypeEPUB, 216_000)
	day := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	// Ten hours at 300 words a minute and ten at 180.
	for i := range 5 {
		at := day.AddDate(0, 0, i)
		f.session(timed(thriller, at, 120, float64(i)*0.1, float64(i+1)*0.1))
		f.session(timed(history, at.Add(3*time.Hour), 120, float64(i)*0.1, float64(i+1)*0.1))
	}

	resp := f.stats("?year=2026")
	assert.Equal(t, 288_000, resp.Totals.WordsRead, "neither is a skip")
	require.NotNil(t, resp.Pace.WordsPerMinute)
	assert.InDelta(t, 240, *resp.Pace.WordsPerMinute, 0.01, "the two blended, not one picked")
}

func TestStats_PaceLearnsTheLimitFromAllTime(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	book := createBook(t, f.db, "Dune")
	epub := f.lengthFile(book, models.FileTypeEPUB, 100_000)
	f.normalMonth(epub, time.Date(2025, 3, 2, 9, 0, 0, 0, time.UTC))
	// 2026 alone has too few Sessions to judge a skip by.
	day := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	f.session(timed(epub, day, 30, 0.000, 0.075))
	f.session(timed(epub, day.Add(2*time.Hour), 2, 0.075, 0.475))

	// What's normal comes from all six timed Sessions: the skip is over
	// 367 words a minute, and the other five average 44,600 words in 185
	// minutes.
	resp := f.stats("?year=2026")
	assert.InDelta(t, 7500+2*44_600.0/185, resp.Totals.WordsRead, 1)
	require.NotNil(t, resp.Pace.WordsPerMinute)
	assert.InDelta(t, 250, *resp.Pace.WordsPerMinute, 0.01, "the year's own reading, without the skip")
}

func TestStats_PaceCountsEverythingWithTooFewSessionsToJudge(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	book := createBook(t, f.db, "Dune")
	epub := f.lengthFile(book, models.FileTypeEPUB, 100_000)
	day := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	f.session(timed(epub, day, 30, 0.000, 0.075))
	f.session(timed(epub, day.Add(2*time.Hour), 2, 0.075, 0.475))

	resp := f.stats("?year=2026")
	assert.Equal(t, 47_500, resp.Totals.WordsRead)
	assert.Nil(t, resp.Pace.WordsPerMinute, "a skip can't be told apart yet, so there's no pace to trust")
}

func TestStats_PaceCountsOnlyTimedSessions(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	book := createBook(t, f.db, "Dune")
	epub := f.lengthFile(book, models.FileTypeEPUB, 100_000)
	// Sessions at 100, 133, and 166 words a minute before.
	f.history(epub, 30, 0.03, 0.04, 0.05)
	day := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	f.session(timed(epub, day, 30, 0.10, 0.15))
	// A Kobo counts the minutes it spent: 3,000 words in half an hour.
	kobo := timed(epub, day.Add(2*time.Hour), 30, 0.15, 0.18)
	kobo.measured, kobo.source = false, models.ReadingSourceKobo
	f.session(kobo)
	// KOReader without the plugin guesses its time from when it synced, so
	// its 2,000 words count as read but not toward pace.
	guess := timed(epub, day.Add(6*time.Hour), 300, 0.18, 0.20)
	guess.measured, guess.source = false, models.ReadingSourceKOReader
	f.session(guess)
	// Going back counts nothing.
	f.session(timed(epub, day.Add(13*time.Hour), 20, 0.50, 0.30))

	resp := f.stats("?year=2026")
	assert.Equal(t, 10_000, resp.Totals.WordsRead)
	require.NotNil(t, resp.Pace.WordsPerMinute)
	assert.InDelta(t, 8000.0/60, *resp.Pace.WordsPerMinute, 0.01)
}

func TestStats_PacePerKind(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	book := createBook(t, f.db, "Dune")
	cbz := f.lengthFile(book, models.FileTypeCBZ, 200)
	pdf := f.lengthFile(book, models.FileTypePDF, 400)
	m4b := f.lengthFile(book, models.FileTypeM4B, 36_000)
	f.history(cbz, 60, 0.5, 0.5, 0.5, 0.5)
	f.history(pdf, 60, 0.05, 0.05, 0.05, 0.05)
	f.history(m4b, 60, 0.15, 0.15, 0.15, 0.15)
	day := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	// In an hour each: 100 comic pages, 20 PDF pages, and 1.5 hours of
	// audio. Comics and PDFs read at such different paces that each is
	// judged against its own.
	koreader := func(spec sessionSpec) sessionSpec {
		spec.source = models.ReadingSourceKOReader
		return spec
	}
	f.session(koreader(timed(cbz, day, 60, 0, 0.5)))
	f.session(koreader(timed(pdf, day, 60, 0.2, 0.25)))
	f.session(timed(m4b, day, 60, 0.20, 0.35))

	resp := f.stats("?year=2026")
	assert.Nil(t, resp.Pace.WordsPerMinute)
	require.NotNil(t, resp.Pace.ComicPagesPerHour)
	assert.InDelta(t, 100, *resp.Pace.ComicPagesPerHour, 0.01)
	require.NotNil(t, resp.Pace.PDFPagesPerHour)
	assert.InDelta(t, 20, *resp.Pace.PDFPagesPerHour, 0.01)
	require.NotNil(t, resp.Pace.ListeningSpeed)
	assert.InDelta(t, 1.5, *resp.Pace.ListeningSpeed, 0.001)
	assert.Zero(t, resp.Totals.WordsRead)
	assert.Equal(t, ReadingPace{}, f.stats("?year=2025").Pace, "nothing read in the year")
}

// Shisho's own page readers, on the web and in the app, save a page-based
// File's place as its 0-based page over the last page; KOReader saves its
// 1-based page over the page count. Either way, a session from the first
// page of an 11-page comic to its last turned ten pages.
func TestStats_PaceCountsPagesAsEachReaderSavesThem(t *testing.T) {
	t.Parallel()

	for source, firstPage := range map[string]float64{
		models.ReadingSourceWebReader: 0,
		models.ReadingSourceShishoApp: 0,
		models.ReadingSourceKOReader:  1.0 / 11,
	} {
		t.Run(source, func(t *testing.T) {
			t.Parallel()
			f := newStatsFixture(t)
			book := createBook(t, f.db, "Dune")
			cbz := f.lengthFile(book, models.FileTypeCBZ, 11)
			for i := range 5 {
				spec := timed(cbz, time.Date(2026, 3, 2+i, 9, 0, 0, 0, time.UTC), 60, firstPage, 1)
				spec.source = source
				f.session(spec)
			}

			resp := f.stats("?year=2026")
			require.NotNil(t, resp.Pace.ComicPagesPerHour)
			assert.InDelta(t, 10, *resp.Pace.ComicPagesPerHour, 0.01)
		})
	}
}

func TestStats_PaceCountsUntimedSessionsInFull(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	book := createBook(t, f.db, "Dune")
	epub := f.lengthFile(book, models.FileTypeEPUB, 100_000)
	day := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	f.normalMonth(epub, day)
	f.session(timed(epub, day.Add(9*time.Hour), 30, 0.371, 0.446))
	// KOReader without the plugin times a session from a pull Shisho
	// stamps to a push the device stamps, so a device clock running behind
	// can make real reading look like a skip; its words count as covered.
	guess := timed(epub, day.Add(12*time.Hour), 1, 0.446, 0.471)
	guess.measured, guess.source = false, models.ReadingSourceKOReader
	f.session(guess)

	resp := f.stats("?year=2026")
	assert.InDelta(t, 44_600+2_500, resp.Totals.WordsRead, 1)
}

// Anything that counts toward pace shows one, however short.
func TestStats_PaceCountsShortSessions(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	book := createBook(t, f.db, "Dune")
	epub := f.lengthFile(book, models.FileTypeEPUB, 100_000)
	f.history(epub, 60, 0.06, 0.06, 0.06, 0.06, 0.06)
	day := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	f.session(timed(epub, day, 5, 0.40, 0.405))

	resp := f.stats("?year=2026")
	require.NotNil(t, resp.Pace.WordsPerMinute)
	assert.InDelta(t, 100, *resp.Pace.WordsPerMinute, 0.01)
	assert.Equal(t, 500, resp.Totals.WordsRead)
}

func TestStats_PaceLeavesOutFilesOfUnknownLength(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	book := createBook(t, f.db, "Dune")
	epub := f.addFile(book, models.FileTypeEPUB)
	day := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	f.session(timed(epub, day, 60, 0.10, 0.50))
	f.session(sessionSpec{start: day.Add(2 * time.Hour), end: day.Add(3 * time.Hour), measured: true, from: 0.1, to: 0.5})

	resp := f.stats("?year=2026")
	assert.Equal(t, ReadingPace{}, resp.Pace, "a File not yet counted, and a Session whose File is gone")
	assert.Zero(t, resp.Totals.WordsRead)
}

func TestStats_PaceCountsTheShareOfASessionInTheRange(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	book := createBook(t, f.db, "Dune")
	epub := f.lengthFile(book, models.FileTypeEPUB, 100_000)
	f.history(epub, 60, 0.06, 0.06, 0.06, 0.06)
	// Half an hour on either side of New Year, 6,000 words.
	f.session(timed(epub, time.Date(2025, 12, 31, 23, 30, 0, 0, time.UTC), 60, 0.10, 0.16))

	resp := f.stats("?year=2026")
	assert.Equal(t, 3000, resp.Totals.WordsRead, "half the Session fell in 2026")
	require.NotNil(t, resp.Pace.WordsPerMinute)
	assert.InDelta(t, 100, *resp.Pace.WordsPerMinute, 0.01)
}

func TestFenceNorm(t *testing.T) {
	t.Parallel()
	cube := func(x float64) float64 { return x * x * x }
	minute := func(wpm, minutes float64) pacePoint {
		seconds := minutes * 60
		covered := wpm * minutes
		return pacePoint{logPace: math.Log(covered / seconds), seconds: seconds, covered: covered}
	}

	t.Run("the worked example", func(t *testing.T) {
		t.Parallel()
		norm := fenceNorm([]pacePoint{minute(250, 30), minute(240, 45), minute(280, 20), minute(220, 60), minute(20_000, 2)})
		// Quartiles 220 and 250, widened by three times their distance.
		assert.InDelta(t, 220/cube(250.0/220), norm.lower*60, 0.01)
		assert.InDelta(t, 250*cube(250.0/220), norm.upper*60, 0.01)
		assert.InDelta(t, 37_100.0/155, norm.average*60, 0.01, "the skip left out")
	})

	t.Run("quartiles weigh each Session by its time", func(t *testing.T) {
		t.Parallel()
		points := []pacePoint{minute(200, 120), minute(200, 120)}
		for range 10 {
			points = append(points, minute(400, 1))
		}
		norm := fenceNorm(points)
		// By count the quartiles would both be 400; by time both are 200,
		// so the spread takes its floor of 10%.
		assert.InDelta(t, 200*cube(1.1), norm.upper*60, 0.01)
	})

	t.Run("too few Sessions say nothing", func(t *testing.T) {
		t.Parallel()
		assert.False(t, fenceNorm([]pacePoint{minute(250, 30), minute(240, 45)}).known())
	})
}

// Listening imported from Audible knows only its day (ADR 0039), so pace
// counts it on that day: New Year's Eve stays in its year in Auckland,
// where its placeholder time is already New Year's Day.
func TestStats_PaceCountsListeningThatKnowsOnlyItsDayOnItsDay(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	f.setTimeZone("Pacific/Auckland")
	book := createBook(t, f.db, "Dune")
	m4b := f.lengthFile(book, models.FileTypeM4B, 36_000)
	f.history(m4b, 60, 0.15, 0.15, 0.15, 0.15)
	// An hour covering 1.5 hours of audio.
	f.daySession(m4b, nil, "2026-12-31", 60, 0.20, 0.35)

	resp := f.stats("?year=2026")
	require.NotNil(t, resp.Pace.ListeningSpeed)
	assert.InDelta(t, 1.5, *resp.Pace.ListeningSpeed, 0.001)
	assert.Nil(t, f.stats("?year=2027").Pace.ListeningSpeed, "not on the placeholder's day")
}

// on puts spec on rt.
func on(rt *models.ReadThrough, spec sessionSpec) sessionSpec {
	spec.readThrough = rt
	return spec
}

// sessionPaces are the paces of rt's Sessions, in the order they started.
func (f *statsFixture) sessionPaces(rt *models.ReadThrough) []*ReadingPace {
	f.t.Helper()
	rec := f.api.do(http.MethodGet, fmt.Sprintf("/read-throughs/%d/sessions", rt.ID), nil)
	require.Equal(f.t, http.StatusOK, rec.Code, rec.Body.String())
	var resp ReadThroughSessionsResponse
	require.NoError(f.t, json.Unmarshal(rec.Body.Bytes(), &resp))
	paces := make([]*ReadingPace, 0, len(resp.Items))
	for _, item := range resp.Items {
		paces = append(paces, item.Pace)
	}
	return paces
}

// The one rule for pace: a Session shows one exactly when it counts toward
// its Read-through's and Reading Stats', and those are what the Sessions
// that count add up to.
func TestPace_SessionsShowWhatCounts(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	book := createBook(t, f.db, "Dune")
	epub := f.lengthFile(book, models.FileTypeEPUB, 100_000)
	rt := f.finished(book, "2026-03-02", "2026-03-02")
	day := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	f.session(on(rt, timed(epub, day, 30, 0.000, 0.075)))
	f.session(on(rt, timed(epub, day.Add(2*time.Hour), 45, 0.075, 0.183)))
	f.session(on(rt, timed(epub, day.Add(4*time.Hour), 20, 0.183, 0.239)))
	f.session(on(rt, timed(epub, day.Add(6*time.Hour), 60, 0.239, 0.371)))
	f.session(on(rt, timed(epub, day.Add(8*time.Hour), 2, 0.371, 0.376)))
	// A skip, a book left open, KOReader's guess at its time, and going back.
	f.session(on(rt, timed(epub, day.Add(9*time.Hour), 2, 0.376, 0.776)))
	f.session(on(rt, timed(epub, day.Add(10*time.Hour), 20, 0.776, 0.778)))
	guess := on(rt, timed(epub, day.Add(11*time.Hour), 30, 0.778, 0.800))
	guess.measured, guess.source = false, models.ReadingSourceKOReader
	f.session(guess)
	f.session(on(rt, timed(epub, day.Add(12*time.Hour), 20, 0.800, 0.700)))

	paces := f.sessionPaces(rt)
	require.Len(t, paces, 9)
	for i, want := range []float64{250, 240, 280, 220, 250} {
		require.NotNil(t, paces[i], "session %d", i)
		require.NotNil(t, paces[i].WordsPerMinute)
		assert.InDelta(t, want, *paces[i].WordsPerMinute, 0.01)
		assert.Nil(t, paces[i].ListeningSpeed)
	}
	for i, why := range map[int]string{5: "a skip", 6: "left open", 7: "a guess", 8: "going back"} {
		assert.Nil(t, paces[i], why)
	}

	average := 37_600.0 / 157
	stats := f.stats("?year=2026")
	require.NotNil(t, stats.Pace.WordsPerMinute)
	assert.InDelta(t, average, *stats.Pace.WordsPerMinute, 0.01, "Reading Stats")

	pace, ok := f.bookReading(book).Paces[rt.ID]
	require.True(t, ok)
	require.NotNil(t, pace.WordsPerMinute)
	assert.InDelta(t, average, *pace.WordsPerMinute, 0.01, "the book page")

	for _, path := range []string{"/history", "/stats/finished"} {
		rec := f.api.do(http.MethodGet, path, nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var resp struct {
			Items []ReadThroughEntry `json:"items"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		require.Len(t, resp.Items, 1, path)
		require.NotNil(t, resp.Items[0].Pace, path)
		require.NotNil(t, resp.Items[0].Pace.WordsPerMinute, path)
		assert.InDelta(t, average, *resp.Items[0].Pace.WordsPerMinute, 0.01, path)
	}

	sessions := f.day("2026-03-02").Sessions
	require.Len(t, sessions, 9)
	require.NotNil(t, sessions[0].Pace, "the calendar's day")
	assert.InDelta(t, 250, *sessions[0].Pace.WordsPerMinute, 0.01)
	assert.Nil(t, sessions[5].Pace)
}

func TestPace_UnknownUntilFiveTimedSessions(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	book := createBook(t, f.db, "Dune")
	m4b := f.lengthFile(book, models.FileTypeM4B, 36_000)
	rt := f.finished(book, "2026-03-02", "2026-03-06")
	day := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	add := func(i int) {
		f.session(on(rt, timed(m4b, day.AddDate(0, 0, i), 60, float64(i)*0.15, float64(i+1)*0.15)))
	}
	for i := range 4 {
		add(i)
	}
	assert.Equal(t, []*ReadingPace{nil, nil, nil, nil}, f.sessionPaces(rt))
	assert.Empty(t, f.bookReading(book).Paces)

	add(4)
	paces := f.sessionPaces(rt)
	require.Len(t, paces, 5)
	for _, pace := range paces {
		require.NotNil(t, pace, "the earlier ones get theirs too")
		require.NotNil(t, pace.ListeningSpeed)
		assert.InDelta(t, 1.5, *pace.ListeningSpeed, 0.001)
	}
	assert.Len(t, f.bookReading(book).Paces, 1)
}

// A Book both read and listened to has a pace for each.
func TestPace_ReadThroughOfTwoKinds(t *testing.T) {
	t.Parallel()
	f := newStatsFixture(t)
	book := createBook(t, f.db, "Dune")
	epub := f.lengthFile(book, models.FileTypeEPUB, 100_000)
	m4b := f.lengthFile(book, models.FileTypeM4B, 36_000)
	rt := f.finished(book, "2026-03-02", "2026-03-06")
	day := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	for i := range 5 {
		at := day.AddDate(0, 0, i)
		f.session(on(rt, timed(epub, at, 60, float64(i)*0.15, float64(i+1)*0.15)))
		f.session(on(rt, timed(m4b, at.Add(3*time.Hour), 60, float64(i)*0.15, float64(i+1)*0.15)))
	}

	pace := f.bookReading(book).Paces[rt.ID]
	require.NotNil(t, pace.WordsPerMinute)
	assert.InDelta(t, 250, *pace.WordsPerMinute, 0.01)
	require.NotNil(t, pace.ListeningSpeed)
	assert.InDelta(t, 1.5, *pace.ListeningSpeed, 0.001)
	assert.Nil(t, pace.ComicPagesPerHour)
}
