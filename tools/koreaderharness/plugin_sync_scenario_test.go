//go:build koreaderharness

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/koreaderplugin"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/shishobooks/shisho/pkg/reflowable"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// signInPlugin installs the plugin signed in to the scenario's server before
// any reading was recorded, and dates the Device from since: the server
// refuses reading from before its Device existed.
func (s *scenario) signInPlugin(since time.Time) {
	s.t.Helper()
	s.signInPluginWith(since, "")
}

// signInPluginWith is signInPlugin with extra fields, as Lua, on the server's
// entry in the plugin's state.
func (s *scenario) signInPluginWith(since time.Time, extra string) {
	s.t.Helper()
	bundle, err := koreaderplugin.DefaultBundle()
	require.NoError(s.t, err)
	s.installPlugin(bundle.Zip())
	state := filepath.Join(s.h.Dir, "home", ".config", "koreader", "settings", "shisho.lua")
	require.NoError(s.t, os.MkdirAll(filepath.Dir(state), 0o755))
	content := fmt.Sprintf(`return { servers = { { url = %q, username = %q, credential = %q, device_id = %q, device_name = %q,
		stats_cursor = { rowid = 0 }, %s } } }`,
		s.containerServer(), s.user.Username, s.device.Credential, s.device.ID, s.device.Name, extra)
	require.NoError(s.t, os.WriteFile(state, []byte(content), 0o644))
	_, err = s.db.NewUpdate().Model((*devices.Device)(nil)).Set("created_at = ?", since).Where("id = ?", s.device.ID).Exec(s.ctx)
	require.NoError(s.t, err)
}

// documentHash is a hash the server maps to file.
func (s *scenario) documentHash(file *models.File) string {
	s.t.Helper()
	var hash string
	err := s.db.NewSelect().Model((*models.DocumentHash)(nil)).Column("kdh.hash").
		Where("kdh.file_id = ?", file.ID).Limit(1).Scan(s.ctx, &hash)
	require.NoError(s.t, err)
	return hash
}

func (s *scenario) pluginSessions() []*models.ReadingSession {
	s.t.Helper()
	var sessions []*models.ReadingSession
	err := s.db.NewSelect().Model(&sessions).
		Where("rs.user_id = ? AND rs.source = ?", s.user.ID, models.ReadingSourceKOReader).
		OrderExpr("rs.started_at").Scan(s.ctx)
	require.NoError(s.t, err)
	return sessions
}

// Reading offline across two days reaches Shisho in one sync, as measured
// sessions on the days they happened, timed by actual reading.
func TestPluginSyncsReadingTimeAfterOfflineDays(t *testing.T) {
	s := newScenario(t)
	epub := s.file(models.FileTypeEPUB)
	document := s.documentHash(epub)
	dayOne := time.Now().UTC().Truncate(24 * time.Hour).Add(-48*time.Hour + 10*time.Hour)
	dayTwo := dayOne.Add(24 * time.Hour)
	s.signInPlugin(dayOne.Add(-24 * time.Hour))

	row := func(page int, at time.Time, seconds int) StatRow {
		return StatRow{Document: document, Page: page, TotalPages: 100, StartTime: at.Unix(), Duration: seconds}
	}
	stats := []StatRow{
		// Day one: a sitting, a break of half an hour, and another.
		row(1, dayOne, 60), row(2, dayOne.Add(time.Minute), 60),
		row(3, dayOne.Add(32*time.Minute), 60), row(4, dayOne.Add(33*time.Minute), 120),
		// Day two.
		row(5, dayTwo, 90), row(6, dayTwo.Add(90*time.Second), 90),
	}

	offline := s.run(Args{Command: "plugin-sync", Stats: stats})
	assert.Empty(t, s.pluginSessions(), "nothing goes without Wi-Fi")
	require.Len(t, offline.Plugin.Servers, 1)

	// Wi-Fi coming on syncs, with nothing tapped.
	synced := s.run(Args{Command: "plugin-sync", Online: true})
	sessions := s.pluginSessions()
	require.Len(t, sessions, 3, "shown: %v", synced.Shown)
	for i, want := range []struct {
		start    time.Time
		duration int
	}{{dayOne, 120}, {dayOne.Add(32 * time.Minute), 180}, {dayTwo, 180}} {
		assert.True(t, sessions[i].Measured, "session %d is measured", i)
		assert.Equal(t, want.start.Unix(), sessions[i].StartedAt.Unix(), "session %d starts when its first page did", i)
		assert.Equal(t, want.duration, sessions[i].Duration, "session %d is timed by its pages", i)
		require.NotNil(t, sessions[i].SourceDeviceID)
		assert.Equal(t, s.device.ID, *sessions[i].SourceDeviceID)
	}

	readThrough := &models.ReadThrough{}
	err := s.db.NewSelect().Model(readThrough).Where("rt.user_id = ? AND rt.book_id = ?", s.user.ID, epub.BookID).Scan(s.ctx)
	require.NoError(t, err)
	require.NotNil(t, readThrough.BeginDay)
	assert.Equal(t, dayOne.Format(time.DateOnly), *readThrough.BeginDay, "the Read-through began on the first day")

	server := synced.Plugin.Servers[0]
	require.NotNil(t, server.StatsCursor)
	assert.Equal(t, int64(len(stats)), server.StatsCursor.RowID, "the cursor is past every row")
	assert.NotZero(t, server.LastSynced)

	// Syncing again sends nothing new and changes nothing.
	s.run(Args{Command: "plugin-sync", Online: true, SyncNow: true})
	assert.Len(t, s.pluginSessions(), 3)
}

// Resetting a book's statistics in KOReader deletes its rows, so the rows
// KOReader records next can take the numbers of rows already sent. Reading
// after the reset still reaches Shisho, and the reading sent before it stays.
func TestPluginKeepsSyncingAfterABooksStatisticsAreReset(t *testing.T) {
	s := newScenario(t)
	epub := s.file(models.FileTypeEPUB)
	document := s.documentHash(epub)
	before := time.Now().UTC().Truncate(time.Hour).Add(-6 * time.Hour)
	after := before.Add(2 * time.Hour)
	s.signInPlugin(before.Add(-24 * time.Hour))

	row := func(page int, at time.Time) StatRow {
		return StatRow{Document: document, Page: page, TotalPages: 100, StartTime: at.Unix(), Duration: 60}
	}
	s.run(Args{Command: "plugin-sync", Stats: []StatRow{
		row(1, before), row(2, before.Add(time.Minute)), row(3, before.Add(2*time.Minute)),
	}})
	s.run(Args{Command: "plugin-sync", Online: true})
	require.Len(t, s.pluginSessions(), 1)

	synced := s.run(Args{Command: "plugin-sync", Online: true, SyncNow: true, ResetDocuments: []string{document}, Stats: []StatRow{
		row(4, after), row(5, after.Add(time.Minute)),
	}})
	sessions := s.pluginSessions()
	require.Len(t, sessions, 2, "the reading after the reset arrives; shown: %v", synced.Shown)
	assert.Equal(t, before.Unix(), sessions[0].StartedAt.Unix(), "the reading sent before the reset stays")
	assert.Equal(t, 180, sessions[0].Duration)
	assert.Equal(t, after.Unix(), sessions[1].StartedAt.Unix())
	assert.Equal(t, 120, sessions[1].Duration)
}

// When going to sleep, at most hourly, turns Wi-Fi on to sync and off again,
// since a Kobo can't sleep with Wi-Fi on, and waits an hour after a sync
// before doing it again. Sync on sleep that was on, the setting it replaced,
// reads as this choice.
func TestPluginSyncsOnSleepAtMostHourly(t *testing.T) {
	for _, mode := range []string{"", "sleep"} {
		t.Run("mode "+mode, func(t *testing.T) { syncsOnSleepAtMostHourly(t, mode) })
	}
}

func syncsOnSleepAtMostHourly(t *testing.T, mode string) {
	s := newScenario(t)
	epub := s.file(models.FileTypeEPUB)
	document := s.documentHash(epub)
	start := time.Now().UTC().Add(-3 * time.Hour)
	s.signInPlugin(start.Add(-24 * time.Hour))
	row := func(page int, at time.Time) StatRow {
		return StatRow{Document: document, Page: page, TotalPages: 100, StartTime: at.Unix(), Duration: 60}
	}

	slept := s.run(Args{Command: "plugin-sleep", WifiSync: mode, Stats: []StatRow{row(2, start), row(3, start.Add(time.Minute))}})
	assert.True(t, slept.Plugin.WifiTurnedOn)
	assert.False(t, slept.Plugin.WifiLeftOn, "Wi-Fi is off again before the device sleeps")
	require.Len(t, s.pluginSessions(), 1)

	// Sleeping again within the hour leaves Wi-Fi off and sends nothing.
	again := s.run(Args{Command: "plugin-sleep", WifiSync: mode, Stats: []StatRow{row(4, start.Add(2*time.Hour))}})
	assert.False(t, again.Plugin.WifiTurnedOn)
	assert.False(t, again.Plugin.WifiLeftOn)
	assert.Len(t, s.pluginSessions(), 1)

	// Nor does waking turn it on.
	woken := s.run(Args{Command: "plugin-wake", FromBrowser: true, WifiSync: mode})
	assert.False(t, woken.Plugin.WifiTurnedOn)
	assert.Equal(t, 0, woken.Plugin.Syncs)
}

// Daily sync wakes a sleeping device at its time, syncs with Wi-Fi it turns
// off again, and sets the next day's alarm.
func TestPluginDailySyncWakesTheDevice(t *testing.T) {
	s := newScenario(t)
	epub := s.file(models.FileTypeEPUB)
	document := s.documentHash(epub)
	start := time.Now().UTC().Add(-3 * time.Hour)
	s.signInPlugin(start.Add(-24 * time.Hour))
	stats := []StatRow{
		{Document: document, Page: 2, TotalPages: 100, StartTime: start.Unix(), Duration: 60},
		{Document: document, Page: 3, TotalPages: 100, StartTime: start.Add(time.Minute).Unix(), Duration: 60},
	}

	at := time.Now().Add(12 * time.Hour).Truncate(time.Minute)
	asleep := s.run(Args{Command: "plugin-daily", Stats: stats, DailyAt: at})
	require.Len(t, asleep.Plugin.AlarmsArmed, 1, "going to sleep sets the alarm")
	// A second can tick between the plugin's clock reading and KOReader's.
	assert.InDelta(t, at.Unix(), asleep.Plugin.AlarmsArmed[0], 1, "the alarm is for the daily time")
	assert.Empty(t, s.pluginSessions(), "nothing until the alarm")

	woken := s.run(Args{Command: "plugin-daily", Fire: true, DailyAt: at})
	assert.True(t, woken.Plugin.WifiTurnedOn)
	assert.False(t, woken.Plugin.WifiLeftOn, "Wi-Fi is off again before the device goes back to sleep")
	require.Len(t, s.pluginSessions(), 1)
	require.Len(t, woken.Plugin.AlarmsAfter, 1, "the next day's alarm is set")
	assert.InDelta(t, 24*60*60, woken.Plugin.AlarmsAfter[0]-woken.Plugin.AlarmsArmed[0], 1)
}

// readingScenario signs in to a scenario with a comic on the device, and
// returns a way to ask where the server has this Device in it.
func readingScenario(t *testing.T) (*scenario, func() *int) {
	s := newScenario(t)
	s.downloadOPDS("Comic", "comic.cbz")
	cbz := s.file(models.FileTypeCBZ)
	s.signInPlugin(time.Now().Add(-time.Hour))
	return s, func() *int {
		position, err := s.reading.RetrievePosition(s.ctx, s.user.ID, cbz.ID)
		require.NoError(t, err)
		if position == nil || position.SourceDeviceID == nil || *position.SourceDeviceID != s.device.ID {
			return nil
		}
		return position.Page
	}
}

// With Wi-Fi left on, the plugin syncs every 20 pages, never turning Wi-Fi on
// for it. The comic has 30 pages, so the runs together stay short of its end.
func TestPluginSyncsEveryTwentyPagesWhileOnline(t *testing.T) {
	s, sent := readingScenario(t)

	offline := s.run(Args{Command: "plugin-read", File: "comic.cbz", Turns: 3})
	assert.Nil(t, sent(), "nothing goes with Wi-Fi off")
	assert.Equal(t, 1, offline.Plugin.Journal, "the place waits")

	s.run(Args{Command: "plugin-read", File: "comic.cbz", Online: true, Turns: 2})
	assert.Nil(t, sent(), "a couple of pages isn't enough")

	// The first turn after opening isn't a page change in the harness, so 21
	// turns are 20 pages.
	read := s.run(Args{Command: "plugin-read", File: "comic.cbz", Online: true, Turns: 21})
	assert.NotNil(t, sent(), "shown: %v", read.Shown)
	assert.Empty(t, read.Prompted, "no question in the middle of reading")
}

// With Wi-Fi left on, closing a book syncs.
func TestPluginSyncsOnClosingABookWhileOnline(t *testing.T) {
	s, sent := readingScenario(t)
	s.run(Args{Command: "plugin-read", File: "comic.cbz", Online: true, Turns: 3})
	require.Nil(t, sent())

	s.run(Args{Command: "plugin-read", File: "comic.cbz", Online: true, Turns: 3, Close: true})
	assert.NotNil(t, sent())
}

// With Wi-Fi left on, going to sleep syncs, even with sync on sleep off.
func TestPluginSyncsOnSleepWhileOnline(t *testing.T) {
	s, sent := readingScenario(t)
	s.run(Args{Command: "plugin-read", File: "comic.cbz", Online: true, Turns: 3, Sleep: true})
	assert.NotNil(t, sent())
}

// KOReader's statistics hold the open book's pages in memory, writing them
// every 50 page turns, or as the book closes or the device sleeps, which can
// come after the plugin's own sleep handler. Going to sleep mid-book sends
// the pages just read anyway.
func TestPluginSendsPagesStatisticsStillHold(t *testing.T) {
	s, _ := readingScenario(t)

	s.run(Args{Command: "plugin-read", File: "comic.cbz", Online: true, Turns: 3, Pause: 1, Sleep: true})

	sessions := s.pluginSessions()
	require.Len(t, sessions, 1)
	assert.Positive(t, sessions[0].Duration)
}

// A daily sync that can't connect, behind the sleep screen, leaves no message
// there for the morning, and Wi-Fi off.
func TestPluginDailySyncLeavesNothingOnTheSleepScreen(t *testing.T) {
	s := newScenario(t)
	s.signInPlugin(time.Now().Add(-24 * time.Hour))

	woken := s.run(Args{Command: "plugin-daily", Fire: true, WifiFails: true})
	require.Len(t, woken.Plugin.AlarmsArmed, 1)
	assert.Empty(t, woken.Plugin.LeftOnScreen)
	assert.False(t, woken.Plugin.WifiLeftOn)
	require.Len(t, woken.Plugin.AlarmsAfter, 1, "tomorrow's alarm is still set")
}

// A server turned off in the plugin gets nothing and is never contacted, so
// one that's out of reach costs nothing; turned on again, it gets the
// reading from where it left off.
func TestPluginLeavesADisabledServerAlone(t *testing.T) {
	s := newScenario(t)
	epub := s.file(models.FileTypeEPUB)
	document := s.documentHash(epub)
	start := time.Now().UTC().Add(-3 * time.Hour)
	s.signInPlugin(start.Add(-24 * time.Hour))
	stats := []StatRow{
		{Document: document, Page: 2, TotalPages: 100, StartTime: start.Unix(), Duration: 60},
		{Document: document, Page: 3, TotalPages: 100, StartTime: start.Add(time.Minute).Unix(), Duration: 60},
	}

	// Turned off with Enabled under it in the menu.
	menu := s.run(Args{Command: "plugin-menu", ToggleEnabled: true})
	assert.Contains(t, menu.Plugin.Menu, s.containerLabel()+" (Disabled)")
	assert.Contains(t, menu.Plugin.Menu, s.containerLabel()+" (Disabled) > Enabled")

	off := s.run(Args{Command: "plugin-sync", Online: true, SyncNow: true, Stats: stats})
	assert.Empty(t, s.pluginSessions())
	require.Len(t, off.Plugin.Servers, 1)
	assert.Equal(t, int64(0), off.Plugin.Servers[0].StatsCursor.RowID)
	assert.Zero(t, off.Plugin.Journal, "nothing waits for it")
	device, err := s.devices.Retrieve(s.ctx, s.user.ID, s.device.ID)
	require.NoError(t, err)
	assert.Nil(t, device.PluginLastConnectedAt, "not even checked in with")
	assert.Contains(t, strings.Join(off.Shown, " "), "No Shisho server is enabled")

	// Turned on again, it gets what it missed from statistics.
	on := s.run(Args{Command: "plugin-menu", ToggleEnabled: true})
	assert.Contains(t, on.Plugin.Menu, s.containerLabel())
	s.run(Args{Command: "plugin-sync", Online: true, SyncNow: true})
	require.Len(t, s.pluginSessions(), 1)
	assert.Equal(t, 120, s.pluginSessions()[0].Duration)
}

// A sync refused for a regenerated credential keeps everything queued, and
// signing in again delivers it with nothing lost.
func TestPluginKeepsReadingQueuedUntilSignedInAgain(t *testing.T) {
	s := newScenario(t)
	epub := s.file(models.FileTypeEPUB)
	document := s.documentHash(epub)
	since := time.Now().Add(-3 * time.Hour).Truncate(time.Second)
	s.signInPlugin(since)
	read := since.Add(time.Hour)
	stats := []StatRow{
		{Document: document, Page: 1, TotalPages: 100, StartTime: read.Unix(), Duration: 60},
		{Document: document, Page: 2, TotalPages: 100, StartTime: read.Add(time.Minute).Unix(), Duration: 60},
	}
	regenerated, err := s.devices.RegenerateCredential(s.ctx, s.user.ID, s.device.ID)
	require.NoError(t, err)

	refused := s.run(Args{Command: "plugin-sync", Stats: stats, Online: true})
	require.Len(t, refused.Plugin.Servers, 1)
	assert.True(t, refused.Plugin.Servers[0].NeedsLogin)
	require.NotNil(t, refused.Plugin.Servers[0].StatsCursor)
	assert.Zero(t, refused.Plugin.Servers[0].StatsCursor.RowID, "nothing is counted as sent")
	assert.Empty(t, s.pluginSessions())

	nowShown := s.run(Args{Command: "plugin-sync", Online: true, SyncNow: true})
	assert.Contains(t, strings.Join(nowShown.Plugin.Problems, " "), "needs a new sign-in")

	signedIn := s.run(Args{Command: "plugin-signin", Server: s.url, Username: "reader", Password: regenerated.Credential, Online: true})
	require.True(t, signedIn.Plugin.SignedIn, signedIn.Plugin.Message)

	delivered := s.run(Args{Command: "plugin-sync", Online: true, SyncNow: true})
	assert.Empty(t, delivered.Plugin.Problems)
	sessions := s.pluginSessions()
	require.Len(t, sessions, 1, "shown: %v", delivered.Shown)
	assert.Equal(t, 120, sessions[0].Duration)
	assert.False(t, delivered.Plugin.Servers[0].NeedsLogin)
	assert.Equal(t, int64(2), delivered.Plugin.Servers[0].StatsCursor.RowID)

	// With statistics off, Sync now says reading time won't sync.
	off := s.run(Args{Command: "plugin-sync", Online: true, SyncNow: true, StatisticsOff: true})
	assert.Contains(t, strings.Join(off.Shown, " "), "reading time won't sync")
	menu := s.run(Args{Command: "plugin-menu"})
	require.NotEmpty(t, menu.Plugin.Menu)
	// Short enough for one line of the menu; tapping it says the rest.
	assert.Equal(t, "Reading time won't sync: statistics off", menu.Plugin.Menu[0])
}

// The plugin sends this Device's place, and opening a book online offers a
// newer place from the web reader, naming it.
func TestPluginPushesAndPullsPositions(t *testing.T) {
	s := newScenario(t)
	s.downloadOPDS("Comic", "comic.cbz")
	cbz := s.file(models.FileTypeCBZ)
	s.signInPlugin(time.Now().Add(-time.Hour))

	pushed := s.run(Args{Command: "plugin-open", File: "comic.cbz", Page: 20, Online: true, SyncNow: true})
	assert.Equal(t, 0, pushed.Plugin.Journal, "the server took the place: %v", pushed.Shown)
	position, err := s.reading.RetrievePosition(s.ctx, s.user.ID, cbz.ID)
	require.NoError(t, err)
	require.NotNil(t, position)
	require.NotNil(t, position.Page)
	assert.Equal(t, 19, *position.Page, "a stored page counts from 0")
	require.NotNil(t, position.SourceDeviceID)
	assert.Equal(t, s.device.ID, *position.SourceDeviceID)

	// Its own place isn't offered back.
	reopened := s.run(Args{Command: "plugin-open", File: "comic.cbz", Online: true})
	assert.Empty(t, reopened.Prompted)

	time.Sleep(1100 * time.Millisecond)
	webPage := 24
	_, err = s.reading.UpdatePosition(s.ctx, reading.PositionUpdate{
		UserID: s.user.ID, FileID: cbz.ID, Source: models.ReadingSourceWebReader,
		Locator: models.ReadingLocator{Page: &webPage}, Percentage: 25.0 / 30,
	})
	require.NoError(t, err)

	offline := s.run(Args{Command: "plugin-open", File: "comic.cbz"})
	assert.Empty(t, offline.Prompted, "opening offline doesn't wait for Wi-Fi")

	prompted := s.run(Args{Command: "plugin-open", File: "comic.cbz", Online: true})
	assert.Contains(t, prompted.Prompted, "Shisho web reader", "shown: %v", prompted.Shown)
	assert.Equal(t, "20", prompted.Progress, "the jump waits for an answer")
	confirmed := s.run(Args{Command: "plugin-open", File: "comic.cbz", Online: true, Confirm: true})
	assert.Equal(t, "25", confirmed.Progress)
}

// Another reader's place on the page KOReader shows is where the reader is,
// so opening the book doesn't offer it, however differently that reader
// measures how far through the book it is: the Shisho app saves its page
// from its own top, which can fall part way down KOReader's page.
func TestPluginLeavesAPlaceOnThePageShowing(t *testing.T) {
	s := newScenario(t)
	s.downloadOPDS("Long Book", "long.epub")
	epub := s.file(models.FileTypeEPUB)
	book, err := reflowable.Open(s.ctx, epub.Filepath, models.FileTypeEPUB, models.FileTypeEPUB)
	require.NoError(t, err)
	s.signInPlugin(time.Now().Add(-time.Hour))

	at := s.run(Args{Command: "plugin-open", File: "long.epub", Page: 20})
	top, err := book.FromXPointer(at.Progress)
	require.NoError(t, err)
	appAt := func(chars int, percentage float64) {
		t.Helper()
		// Newer than KOReader's place, by the second its times count in.
		time.Sleep(1100 * time.Millisecond)
		place := top
		place.Offset += chars
		cfi := book.CFI(place)
		_, err := s.reading.UpdatePosition(s.ctx, reading.PositionUpdate{
			UserID: s.user.ID, FileID: epub.ID, Source: models.ReadingSourceShishoApp,
			Locator: models.ReadingLocator{CFI: &cfi}, Percentage: percentage,
		})
		require.NoError(t, err)
	}

	// A line down the page, and two points further through the book by the
	// app's measure.
	appAt(40, 0.5)
	opened := s.run(Args{Command: "plugin-open", File: "long.epub", Online: true})
	assert.Empty(t, opened.Prompted)
	assert.Equal(t, at.Progress, opened.Progress)

	// Pages on, it's offered.
	appAt(5000, 0.52)
	later := s.run(Args{Command: "plugin-open", File: "long.epub", Online: true})
	assert.Contains(t, later.Prompted, "Go to 52%", "shown: %v", later.Shown)
}

// containerLabel is how the plugin's menu names the scenario's server: its
// URL without the scheme.
func (s *scenario) containerLabel() string {
	label := s.containerServer()
	if i := strings.Index(label, "://"); i >= 0 {
		label = label[i+3:]
	}
	return label
}
