//go:build koreaderharness

package main

import (
	"strings"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Switching devices often: with the plugin set to turn Wi-Fi on when going
// to sleep and waking, it keeps the place current at every sleep and wake.
// The device is a Kobo with KOReader's Action when Wi-Fi is off left at its
// default and Wi-Fi off, unless a scenario says otherwise.

const (
	severalDevices = "sleep_and_wake"
	unreached      = "Couldn't reach Shisho to check for a newer place."
)

// handoffScenario has the plugin send this Device's place on page 20 of the
// comic, and then the web reader save a newer one on page 25, as reading on
// another device would.
func handoffScenario(t *testing.T) *scenario {
	s, _ := readingScenario(t)
	pushed := s.run(Args{Command: "plugin-open", File: "comic.cbz", Page: 20, Online: true, SyncNow: true})
	require.Equal(t, 0, pushed.Plugin.Journal, "shown: %v", pushed.Shown)
	// Places are timed to the second, so the newer one is a second on.
	time.Sleep(1100 * time.Millisecond)
	webReaderPlace(t, s)
	return s
}

// webReaderPlace has the web reader save a place on page 25 of the comic, a
// second before whatever comes next.
func webReaderPlace(t *testing.T, s *scenario) {
	t.Helper()
	cbz := s.file(models.FileTypeCBZ)
	page := 24
	_, err := s.reading.UpdatePosition(s.ctx, reading.PositionUpdate{
		UserID: s.user.ID, FileID: cbz.ID, Source: models.ReadingSourceWebReader,
		Locator: models.ReadingLocator{Page: &page}, Percentage: 25.0 / 30,
	})
	require.NoError(t, err)
	time.Sleep(1100 * time.Millisecond)
}

// Waking with the book open turns Wi-Fi on in the background, offers the
// newer place, and turns Wi-Fi off again. Going there by accepting Ask saves
// the old place, so KOReader's Back returns to it.
func TestPluginWakeWithABookOpenOffersANewerPlace(t *testing.T) {
	s := handoffScenario(t)

	woken := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, Confirm: true, Back: true})
	assert.Equal(t, 1, woken.Plugin.Reconnects, "shown: %v", woken.Shown)
	assert.True(t, woken.Plugin.WifiTurnedOn)
	assert.False(t, woken.Plugin.WifiLeftOn, "Wi-Fi the plugin turned on goes off again")
	assert.Contains(t, woken.Prompted, "Shisho web reader")
	assertNothingAboutWifi(t, woken)
	assert.Equal(t, "25", woken.WentTo, "Go went to the newer place")
	assert.Equal(t, "20", woken.Progress, "Back returned to the old place")
}

// Under Go there, waking goes to the newer place without asking, and Back
// still returns.
func TestPluginWakeGoesThereAndBackReturns(t *testing.T) {
	s := handoffScenario(t)

	woken := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, Newer: "jump", Back: true})
	assert.Empty(t, woken.Prompted)
	assert.Contains(t, shownText(woken), "Went to 83% from Shisho web reader.")
	assert.Equal(t, "25", woken.WentTo)
	assert.Equal(t, "20", woken.Progress)
	assert.False(t, woken.Plugin.WifiLeftOn)
}

// Pages turned before the wake's check comes back don't hide the other
// device's place: it's still offered, but asked about even under Go there,
// so nothing jumps under the reader.
func TestPluginPageTurnsBeforeTheCheckAskRatherThanJump(t *testing.T) {
	for _, newer := range []string{"prompt", "jump"} {
		t.Run(newer, func(t *testing.T) {
			s := handoffScenario(t)

			woken := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, Newer: newer, Turns: 2})
			assert.Equal(t, 1, woken.Plugin.Reconnects, "the wake checked")
			assert.Contains(t, woken.Prompted, "Shisho web reader", "shown: %v", woken.Shown)
			assert.NotContains(t, shownText(woken), "Went to")
			assert.NotEqual(t, "25", woken.Progress, "the reader stays on their page until they answer")
			assert.NotEqual(t, "20", woken.Progress, "the pages were turned")
		})
	}
}

// Opening a book checks for a newer place too, turning Wi-Fi on for it and
// off again, without holding up the book.
func TestPluginOpeningABookChecksForANewerPlace(t *testing.T) {
	s := handoffScenario(t)

	opened := s.run(Args{Command: "plugin-open", File: "comic.cbz", WifiSync: severalDevices, Wait: 30})
	assert.Equal(t, 1, opened.Plugin.Reconnects, "shown: %v", opened.Shown)
	assert.Contains(t, opened.Prompted, "Shisho web reader")
	assert.False(t, opened.Plugin.WifiLeftOn)

	// The middle choice opens a book offline as it always did.
	hourly := s.run(Args{Command: "plugin-open", File: "comic.cbz", WifiSync: "sleep", Wait: 30})
	assert.Equal(t, 0, hourly.Plugin.Reconnects)
	assert.Empty(t, hourly.Prompted)
}

// Pages turned before the book-open check comes back don't hide the other
// device's place either, and a jump becomes a question.
func TestPluginPageTurnsBeforeTheBookOpenCheckAskRatherThanJump(t *testing.T) {
	s := handoffScenario(t)

	opened := s.run(Args{Command: "plugin-open", File: "comic.cbz", WifiSync: severalDevices, Newer: "jump", Wait: 30, Turns: 2})
	assert.Equal(t, 1, opened.Plugin.Reconnects, "the book checked")
	assert.Contains(t, opened.Prompted, "Shisho web reader", "shown: %v", opened.Shown)
	assert.NotEqual(t, "25", opened.Progress)
}

// A wake checks again unless the open book was checked moments before, its
// place pulled and a sync run, so reading elsewhere for a minute after
// putting it down is still caught.
func TestPluginWakeChecksAgainOnceTheLastCheckIsHalfAMinuteOld(t *testing.T) {
	s := handoffScenario(t)

	soon := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, PulledAgo: 10, SyncedAgo: 10})
	assert.Equal(t, 0, soon.Plugin.Reconnects, "shown: %v", soon.Shown)
	assert.Empty(t, soon.Prompted)

	later := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, PulledAgo: 40, SyncedAgo: 40})
	assert.Equal(t, 1, later.Plugin.Reconnects)
	assert.Contains(t, later.Prompted, "Shisho web reader", "shown: %v", later.Shown)
}

// The sync going to sleep checks no place, so waking right after it, as
// after putting the device down by mistake, still offers the newer place.
func TestPluginWakeRightAfterTheSleepSyncOffersANewerPlace(t *testing.T) {
	s := handoffScenario(t)

	woken := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, SleptFirst: true})
	assert.Equal(t, 2, woken.Plugin.Syncs, "the sleep sync, then the wake's: shown: %v", woken.Shown)
	assert.Equal(t, 1, woken.Plugin.Reconnects)
	assert.Contains(t, woken.Prompted, "Shisho web reader")
	assert.False(t, woken.Plugin.WifiLeftOn)
}

// A book opened on Wi-Fi pulls its place, and the sleep sync after it syncs,
// so a wake right after both doesn't turn Wi-Fi on to check again.
func TestPluginWakeRightAfterAPullAndASleepSyncDoesntCheckAgain(t *testing.T) {
	s, _ := readingScenario(t)

	woken := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, Online: true, SleptFirst: true})
	assert.Equal(t, 1, woken.Plugin.Syncs, "only the sleep sync: shown: %v", woken.Shown)
	assert.Equal(t, 0, woken.Plugin.Reconnects)
}

// KOReader's own connection at a wake checks the open book, however recently
// the hourly sync going to sleep turned Wi-Fi on behind the sleep screen,
// which checks no place.
func TestPluginKOReadersConnectionChecksAfterASleepSync(t *testing.T) {
	s, _ := readingScenario(t)
	webReaderPlace(t, s)

	woken := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: "sleep", KOReaderRestore: true, SleptFirst: true})
	assert.Equal(t, 2, woken.Plugin.Syncs, "the hourly sleep sync, then the connection's: shown: %v", woken.Shown)
	assert.Equal(t, 0, woken.Plugin.Reconnects, "KOReader connects")
	assert.Contains(t, woken.Prompted, "Shisho web reader")
}

// KOReader's own connection skips a check only as recent as a wake does, so
// the settings that don't check at a wake still catch half a minute's
// reading elsewhere. A place pulled as the book opened, with no sync, doesn't
// stand for the sync the connection brings.
func TestPluginKOReadersConnectionChecksOnceTheLastCheckIsHalfAMinuteOld(t *testing.T) {
	s := handoffScenario(t)

	soon := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: "sleep", KOReaderRestore: true, PulledAgo: 10, SyncedAgo: 10})
	assert.Equal(t, 0, soon.Plugin.Syncs, "shown: %v", soon.Shown)
	assert.Empty(t, soon.Prompted)

	later := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: "sleep", KOReaderRestore: true, PulledAgo: 40, SyncedAgo: 40})
	assert.Equal(t, 1, later.Plugin.Syncs)
	assert.Contains(t, later.Prompted, "Shisho web reader", "shown: %v", later.Shown)

	pulled := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: "never", KOReaderRestore: true, PulledAgo: 10, SyncedAgo: 3600})
	assert.Equal(t, 1, pulled.Plugin.Syncs, "shown: %v", pulled.Shown)
}

// A wake in the file browser has no place to check, so the sync that ended
// moments before, as going to sleep, stands for its sync.
func TestPluginWakeInTheFileBrowserSkipsASyncThatJustRan(t *testing.T) {
	s, stats := sleepScenario(t)

	woken := s.run(Args{Command: "plugin-wake", FromBrowser: true, WifiSync: severalDevices, SyncedAgo: 10, Stats: stats})
	assert.Equal(t, 0, woken.Plugin.Syncs, "shown: %v", woken.Shown)
	assert.False(t, woken.Plugin.WifiTurnedOn)
}

// Out of range, on a device whose background reconnect has connected
// before, a wake gives up once that reconnect can't connect, without
// KOReader's own turn-on freezing the screen, says so once, and doesn't turn
// Wi-Fi on again at the next wake soon after.
func TestPluginWakeOutOfRangeGivesUpQuietly(t *testing.T) {
	s, _ := readingScenario(t)
	home := s.run(Args{Command: "plugin-wake", FromBrowser: true, WifiSync: severalDevices, WindowEnds: true})
	require.Equal(t, 1, home.Plugin.Reconnects, "shown: %v", home.Shown)

	woken := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, ReconnectFails: true, Wait: 45})
	assert.Equal(t, 1, woken.Plugin.Reconnects)
	assert.NotContains(t, woken.Shown, koreaderConnecting)
	assert.Equal(t, 1, strings.Count(shownText(woken), unreached), "shown: %v", woken.Shown)
	assert.False(t, woken.Plugin.WifiLeftOn)

	again := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, ReconnectFails: true, Wait: 45})
	assert.Equal(t, 0, again.Plugin.Reconnects, "shown: %v", again.Shown)
	assert.NotContains(t, again.Shown, unreached)
}

// On a device whose background reconnect has never connected, as when the
// only network was saved in KOReader, a wake falls back to KOReader's own
// turn-on, which reaches it.
func TestPluginWakeFallsBackWhereTheReconnectNeverConnected(t *testing.T) {
	s := handoffScenario(t)

	woken := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, ReconnectFails: true, Wait: 45})
	assert.Equal(t, 1, woken.Plugin.Reconnects)
	assert.Contains(t, woken.Shown, koreaderConnecting)
	assert.Contains(t, woken.Prompted, "Shisho web reader", "shown: %v", woken.Shown)
	assert.False(t, woken.Plugin.WifiLeftOn)

	// Connecting that way doesn't make the background reconnect count as
	// reaching the network, so the next wake falls back too.
	again := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, ReconnectFails: true, Wait: 45})
	assert.Contains(t, again.Shown, koreaderConnecting, "shown: %v", again.Shown)
}

// Once the background reconnect has connected, and a later wake's
// connection came only through KOReader's own turn-on, as on a network saved
// only in KOReader somewhere else, the wake after falls back again.
func TestPluginWakeFallsBackAgainOnANetworkOnlyKOReaderKnows(t *testing.T) {
	s, _ := readingScenario(t)
	home := s.run(Args{Command: "plugin-wake", FromBrowser: true, WifiSync: severalDevices, WindowEnds: true})
	require.Equal(t, 1, home.Plugin.Reconnects, "shown: %v", home.Shown)

	away := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, ReconnectFails: true, Wait: 45})
	assert.NotContains(t, away.Shown, koreaderConnecting, "out of range, as far as the plugin knows")

	s.run(Args{Command: "plugin-tap", Tap: "Sync now", ReconnectFails: true, TurnOn: true})
	elsewhere := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, ReconnectFails: true, Wait: 45})
	assert.Contains(t, elsewhere.Shown, koreaderConnecting, "shown: %v", elsewhere.Shown)
}

// With the sleep screen kept up after a wake, the check waits until it's
// gone, so its question isn't hidden behind it.
func TestPluginWakeWaitsForTheSleepScreen(t *testing.T) {
	s := handoffScenario(t)

	woken := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, SleepScreenFor: 10})
	assert.Contains(t, woken.Prompted, "Shisho web reader", "shown: %v", woken.Shown)
	assert.False(t, woken.Plugin.ShownUnderSleepScreen)
}

// Waking into the file browser holds the Wi-Fi it turns on, so a book opened
// soon after checks over the same connection, and Wi-Fi goes off once the
// window is up.
func TestPluginWakeInTheFileBrowserHoldsWifiForABookOpenedSoonAfter(t *testing.T) {
	s := handoffScenario(t)

	woken := s.run(Args{Command: "plugin-wake", FromBrowser: true, File: "comic.cbz", WifiSync: severalDevices, WindowEnds: true})
	assert.True(t, woken.Plugin.WifiOnAfterWake, "shown: %v", woken.Shown)
	assert.True(t, woken.Plugin.WifiOnAfterOpen, "the book checked over the held connection")
	assert.Equal(t, 1, woken.Plugin.Reconnects, "one connection for both")
	assert.Equal(t, 2, woken.Plugin.Syncs, "the wake's sync and the book's")
	assert.Contains(t, woken.Plugin.Prompted, "Shisho web reader")
	assert.True(t, woken.Plugin.WifiOnBeforeWindowEnd, "on until the 2 minutes are up")
	assert.False(t, woken.Plugin.WifiLeftOn, "off once the window is up")
	assert.False(t, woken.Plugin.WifiWasOn, "and not brought back at the next wake")
}

// A book opened while the wake's connection is still coming up waits for
// that connection rather than starting another.
func TestPluginBookOpenedWhileTheWakeConnectsUsesItsConnection(t *testing.T) {
	s := handoffScenario(t)

	woken := s.run(Args{Command: "plugin-wake", FromBrowser: true, File: "comic.cbz", WifiSync: severalDevices,
		OpenAfter: 1, WindowEnds: true})
	assert.Equal(t, 1, woken.Plugin.Reconnects, "shown: %v", woken.Shown)
	assert.Contains(t, woken.Plugin.Prompted, "Shisho web reader")
	assert.True(t, woken.Plugin.WifiOnAfterOpen)
	assert.False(t, woken.Plugin.WifiLeftOn)
}

// Wi-Fi something else is using when the window ends, such as a download,
// stays on.
func TestPluginLeavesHeldWifiInUseOn(t *testing.T) {
	s, stats := sleepScenario(t)

	woken := s.run(Args{Command: "plugin-wake", FromBrowser: true, WifiSync: severalDevices, Stats: stats,
		NetworkBusy: true, WindowEnds: true})
	assert.True(t, woken.Plugin.WifiOnAfterWake, "shown: %v", woken.Shown)
	assert.True(t, woken.Plugin.WifiLeftOn)
}

// Waking into the file browser and opening nothing turns Wi-Fi off once the
// window is up.
func TestPluginWakeInTheFileBrowserTurnsWifiOffAfterTheWindow(t *testing.T) {
	s, stats := sleepScenario(t)

	woken := s.run(Args{Command: "plugin-wake", FromBrowser: true, WifiSync: severalDevices, Stats: stats, WindowEnds: true})
	assert.True(t, woken.Plugin.WifiOnAfterWake, "shown: %v", woken.Shown)
	assert.Equal(t, 1, woken.Plugin.Syncs)
	assert.Len(t, s.pluginSessions(), 1)
	assert.False(t, woken.Plugin.WifiLeftOn)
	assert.False(t, woken.Plugin.WifiWasOn)
	assertNothingAboutWifi(t, woken)
}

// Every sleep syncs in the last choice, however recent the last sync, while
// the middle choice keeps its hourly limit (TestPluginSyncsOnSleepAtMostHourly).
func TestPluginSyncsOnEverySleepForSeveralDevices(t *testing.T) {
	s, stats := sleepScenario(t)

	first := s.run(Args{Command: "plugin-sleep", WifiSync: severalDevices, Stats: stats[:1]})
	assert.True(t, first.Plugin.WifiTurnedOn, "shown: %v", first.Shown)
	assert.False(t, first.Plugin.WifiLeftOn)
	assert.Empty(t, first.Plugin.LeftOnScreen)
	require.Len(t, s.pluginSessions(), 1)

	again := s.run(Args{Command: "plugin-sleep", WifiSync: severalDevices, Stats: stats[1:]})
	assert.True(t, again.Plugin.WifiTurnedOn, "no hourly limit")
	assert.False(t, again.Plugin.WifiLeftOn)
	assert.Equal(t, 1, again.Plugin.Syncs)
	total := 0
	for _, session := range s.pluginSessions() {
		total += session.Duration
	}
	assert.Equal(t, 120, total, "the second minute reached the server too")
}

// Waking on Wi-Fi that's already connected syncs in every choice, Never
// included, at no cost. With Wi-Fi off, Never doesn't turn it on.
func TestPluginWakeSyncsOnWifiAlreadyConnected(t *testing.T) {
	s, stats := sleepScenario(t)

	online := s.run(Args{Command: "plugin-wake", FromBrowser: true, Online: true, Stats: stats})
	assert.Equal(t, 1, online.Plugin.Syncs, "shown: %v", online.Shown)
	assert.Equal(t, 0, online.Plugin.Reconnects)
	assert.True(t, online.Plugin.WifiLeftOn)
	assert.Len(t, s.pluginSessions(), 1)

	offline := s.run(Args{Command: "plugin-wake", FromBrowser: true})
	assert.Equal(t, 0, offline.Plugin.Syncs)
	assert.False(t, offline.Plugin.WifiTurnedOn)
}

// With KOReader's Restore Wi-Fi connection on resume on, waking waits for
// KOReader's connection rather than starting one, syncs once over it, and
// leaves Wi-Fi on.
func TestPluginWakeWaitsForKOReadersRestoreOnResume(t *testing.T) {
	s, stats := sleepScenario(t)

	woken := s.run(Args{Command: "plugin-wake", FromBrowser: true, KOReaderRestore: true, WifiSync: severalDevices, Stats: stats})
	assert.Equal(t, 0, woken.Plugin.Reconnects, "shown: %v", woken.Shown)
	assert.Equal(t, 1, woken.Plugin.Syncs, "KOReader's announcement of its connection doesn't sync again")
	assert.True(t, woken.Plugin.WifiLeftOn)
	assert.Len(t, s.pluginSessions(), 1)
}

// A wake that can't reach any server says so once. A sleep sync that can't
// stays silent, leaving nothing on the sleep screen.
func TestPluginWakeSaysWhenItCouldntCheck(t *testing.T) {
	s, _ := readingScenario(t)
	s.down()

	woken := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices})
	assert.Equal(t, 1, strings.Count(shownText(woken), unreached), "shown: %v", woken.Shown)
	assert.Empty(t, woken.Prompted)
	assert.False(t, woken.Plugin.WifiLeftOn)

	slept := s.run(Args{Command: "plugin-sleep", WifiSync: severalDevices})
	assert.True(t, slept.Plugin.WifiTurnedOn)
	assert.Empty(t, slept.Plugin.LeftOnScreen, "shown: %v", slept.Shown)
	assert.NotContains(t, slept.Shown, unreached)
	assert.False(t, slept.Plugin.WifiLeftOn)
}
