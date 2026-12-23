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

// Turning Bluetooth on right after a wake, with a plugin that turns the
// radio it shares with Wi-Fi off again once Bluetooth is up, takes Wi-Fi
// away from the check. It reconnects once and still offers the newer place.
func TestPluginWakeReconnectsWhenBluetoothTakesWifi(t *testing.T) {
	s := handoffScenario(t)

	woken := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, WifiTakenBy: "bluetooth", Wait: 45})
	assert.Equal(t, 2, woken.Plugin.Reconnects, "shown: %v", woken.Shown)
	assert.Contains(t, woken.Prompted, "Shisho web reader", "shown: %v", woken.Shown)
	assert.NotContains(t, woken.Shown, unreached)
	assert.NotContains(t, woken.Shown, koreaderConnecting)
	assert.False(t, woken.Plugin.WifiLeftOn)
}

// KOReader's own Restore Wi-Fi connection on resume loses Wi-Fi the same
// way, and is started again too, leaving Wi-Fi on as it would have.
func TestPluginWakeRestartsKOReadersReconnectWhenBluetoothTakesWifi(t *testing.T) {
	s := handoffScenario(t)

	woken := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, KOReaderRestore: true, WifiTakenBy: "bluetooth", Wait: 45})
	assert.Equal(t, 1, woken.Plugin.Reconnects, "shown: %v", woken.Shown)
	assert.Contains(t, woken.Prompted, "Shisho web reader", "shown: %v", woken.Shown)
	assert.True(t, woken.Plugin.WifiLeftOn)
}

// Wi-Fi taken away twice gives up and says so, but it isn't out of range, so
// the next wake turns Wi-Fi on as usual rather than waiting a while.
func TestPluginWakeAfterBluetoothTookWifiTriesAgain(t *testing.T) {
	s, _ := readingScenario(t)
	taken := s.run(Args{Command: "plugin-wake", ReconnectKnown: true, File: "comic.cbz", WifiSync: severalDevices, WifiTakenBy: "bluetooth_again", Wait: 60})
	assert.Equal(t, 2, taken.Plugin.Reconnects, "it reconnects once, not for ever")
	assert.Equal(t, 1, strings.Count(shownText(taken), unreached), "shown: %v", taken.Shown)
	assert.False(t, taken.Plugin.WifiLeftOn)

	again := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices})
	assert.Equal(t, 1, again.Plugin.Reconnects, "shown: %v", again.Shown)
}

// Someone turning Wi-Fi off in KOReader's menu meanwhile is left alone.
func TestPluginWakeLeavesWifiThePersonTurnedOffAlone(t *testing.T) {
	s, _ := readingScenario(t)
	woken := s.run(Args{Command: "plugin-wake", ReconnectKnown: true, File: "comic.cbz", WifiSync: severalDevices, WifiTakenBy: "person", Wait: 45})
	assert.Equal(t, 1, woken.Plugin.Reconnects, "shown: %v", woken.Shown)
	assert.False(t, woken.Plugin.WifiLeftOn)
}

// Behind the sleep screen, once the background reconnect is known to work on
// a device, the sleep sync waits for it rather than have KOReader scan for
// networks, which can freeze the device for minutes. Nothing is shown.
func TestPluginSleepSyncDoesntScanWhereTheReconnectWorks(t *testing.T) {
	s, stats := sleepScenario(t)
	home := s.run(Args{Command: "plugin-wake", FromBrowser: true, WifiSync: severalDevices, WindowEnds: true})
	require.Equal(t, 1, home.Plugin.Reconnects, "shown: %v", home.Shown)

	slept := s.run(Args{Command: "plugin-sleep", WifiSync: severalDevices, Stats: stats})
	assert.Equal(t, 1, slept.Plugin.Reconnects, "shown: %v", slept.Shown)
	assertNothingAboutWifi(t, slept)
	assert.False(t, slept.Plugin.SyncedOffline)
	assert.Equal(t, 1, slept.Plugin.Syncs)
	assert.False(t, slept.Plugin.WifiLeftOn)
	assert.Empty(t, slept.Plugin.LeftOnScreen)
	assert.Len(t, s.pluginSessions(), 1)

	// Out of range, it gives up without scanning, and the next sleep soon
	// after doesn't try.
	away := s.run(Args{Command: "plugin-sleep", WifiSync: severalDevices, ReconnectFails: true})
	assert.Equal(t, 1, away.Plugin.Reconnects, "shown: %v", away.Shown)
	assertNothingAboutWifi(t, away)
	assert.False(t, away.Plugin.WifiLeftOn)
	assert.Empty(t, away.Plugin.LeftOnScreen)
	again := s.run(Args{Command: "plugin-sleep", WifiSync: severalDevices, ReconnectFails: true})
	assert.Equal(t, 0, again.Plugin.Reconnects, "shown: %v", again.Shown)
}

// Out of range, waking the device and putting it straight back to sleep
// doesn't scan for networks behind the sleep screen while the wake's
// reconnect is still being torn down, and leaves Wi-Fi off.
func TestPluginSleepRightAfterAWakeOutOfRangeDoesntScan(t *testing.T) {
	s, _ := readingScenario(t)
	slept := s.run(Args{Command: "plugin-wake", ReconnectKnown: true, File: "comic.cbz", WifiSync: severalDevices, ReconnectFails: true, SleepAfter: 3})
	assert.Equal(t, 2, slept.Plugin.Reconnects, "the wake's and the sleep sync's, shown: %v", slept.Shown)
	assertNothingAboutWifi(t, slept)
	assert.False(t, slept.Plugin.WifiLeftOn)
	assert.False(t, slept.Plugin.WifiScriptRunning, "nothing is left to turn Wi-Fi off later")
	assert.False(t, slept.Plugin.WifiScriptsOverlapped, "the wake's reconnect is stopped first")
	assert.Empty(t, slept.Plugin.LeftOnScreen)
}

// Wi-Fi taken away behind the sleep screen isn't out of range either, so the
// next wake still turns Wi-Fi on.
func TestPluginWakeAfterBluetoothTookWifiFromASleepSync(t *testing.T) {
	s, _ := readingScenario(t)
	slept := s.run(Args{Command: "plugin-sleep", ReconnectKnown: true, WifiSync: severalDevices, WifiTakenBy: "bluetooth"})
	assert.Equal(t, 1, slept.Plugin.Reconnects, "shown: %v", slept.Shown)
	assert.Equal(t, 0, slept.Plugin.Syncs, "Wi-Fi went before it connected")
	assertNothingAboutWifi(t, slept)
	assert.False(t, slept.Plugin.WifiLeftOn)

	woken := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices})
	assert.Equal(t, 1, woken.Plugin.Reconnects, "shown: %v", woken.Shown)
}

// Out of range, a book opened after a wake in the file browser waits for the
// reconnect the wake began, whether that's still trying or has given up and
// turned Wi-Fi off. That isn't something else taking Wi-Fi away.
func TestPluginWakeInBrowserOutOfRangeThenOpenDoesntReconnect(t *testing.T) {
	for _, openAfter := range []int{6, 21} {
		s, _ := readingScenario(t)
		opened := s.run(Args{
			Command: "plugin-wake", ReconnectKnown: true, File: "comic.cbz", FromBrowser: true, WifiSync: severalDevices,
			ReconnectFails: true, OpenAfter: openAfter, Wait: 75,
		})
		assert.Equal(t, 1, opened.Plugin.Reconnects, "opened after %d, shown: %v", openAfter, opened.Shown)
		assert.False(t, opened.Plugin.WifiLeftOn)

		again := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices})
		assert.Equal(t, 0, again.Plugin.Reconnects, "opened after %d, out of range isn't tried again at once", openAfter)
	}
}

// Nor is it when KOReader's own Restore Wi-Fi connection on resume gives up
// under a book opened a while after the wake.
func TestPluginOpenWhileKOReadersReconnectGivesUpDoesntReconnect(t *testing.T) {
	s, _ := readingScenario(t)
	opened := s.run(Args{
		Command: "plugin-wake", ReconnectKnown: true, File: "comic.cbz", FromBrowser: true, WifiSync: severalDevices,
		KOReaderRestore: true, ReconnectFails: true, OpenAfter: 6, Wait: 75,
	})
	assert.Equal(t, 0, opened.Plugin.Reconnects, "shown: %v", opened.Shown)
	assert.False(t, opened.Plugin.WifiLeftOn)
}

// A book opened after Bluetooth took Wi-Fi from a wake in the file browser,
// but before the plugin reconnected, knows Wi-Fi was taken, and reconnects
// without waiting to find out again.
func TestPluginWakeInBrowserBluetoothTakesWifiThenOpen(t *testing.T) {
	s := handoffScenario(t)

	opened := s.run(Args{
		Command: "plugin-wake", File: "comic.cbz", FromBrowser: true, WifiSync: severalDevices,
		WifiTakenBy: "bluetooth", OpenAfter: 7, Wait: 11,
	})
	assert.Equal(t, 2, opened.Plugin.Reconnects, "shown: %v", opened.Shown)
	assert.Contains(t, opened.Plugin.Prompted, "Shisho web reader", "shown: %v", opened.Shown)
	assert.NotContains(t, opened.Shown, unreached)
}

// On a network saved only in KOReader, the background reconnect a device is
// known for elsewhere fails behind the sleep screen. Sync now there connects
// KOReader's way, and from then on so does the sleep sync.
func TestPluginSyncNowOnANetworkOnlyInKOReaderFixesTheSleepSync(t *testing.T) {
	s, stats := sleepScenario(t)
	first := s.run(Args{Command: "plugin-sleep", ReconnectKnown: true, WifiSync: severalDevices, ReconnectFails: true, Stats: stats})
	assert.Equal(t, 0, first.Plugin.Syncs)
	assert.False(t, first.Plugin.WifiLeftOn)

	tapped := s.run(Args{Command: "plugin-tap", Tap: "Sync now", ReconnectFails: true, TurnOn: true})
	assert.Contains(t, tapped.Shown, "Synced with Shisho.", "shown: %v", tapped.Shown)

	slept := s.run(Args{Command: "plugin-sleep", WifiSync: severalDevices, ReconnectFails: true})
	assert.Equal(t, 1, slept.Plugin.Syncs, "shown: %v", slept.Shown)
	assert.False(t, slept.Plugin.SyncedOffline)
	assert.False(t, slept.Plugin.WifiLeftOn)
	assert.Empty(t, slept.Plugin.LeftOnScreen)
}

// Wi-Fi taken away again after the reconnect started over isn't chased a
// second time by a book opened meanwhile, and still isn't out of range.
func TestPluginWakeInBrowserReconnectsOnceAcrossOpeningABook(t *testing.T) {
	s, _ := readingScenario(t)
	opened := s.run(Args{
		Command: "plugin-wake", ReconnectKnown: true, File: "comic.cbz", FromBrowser: true, WifiSync: severalDevices,
		WifiTakenBy: "bluetooth_again", OpenAfter: 13, Wait: 75,
	})
	assert.Equal(t, 2, opened.Plugin.Reconnects, "shown: %v", opened.Shown)

	again := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices})
	assert.Equal(t, 1, again.Plugin.Reconnects, "shown: %v", again.Shown)
}

// Between Bluetooth taking Wi-Fi and the plugin reconnecting, what the person
// does with Wi-Fi stands: off stays off, and on is used and left on.
func TestPluginWakeLeavesWifiThePersonChangesBeforeReconnecting(t *testing.T) {
	s := handoffScenario(t)

	off := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, WifiTakenBy: "bluetooth_person_off", Wait: 45})
	assert.Equal(t, 1, off.Plugin.Reconnects, "shown: %v", off.Shown)
	assert.False(t, off.Plugin.WifiLeftOn)

	on := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, WifiTakenBy: "bluetooth_person_on", Wait: 45})
	assert.Equal(t, 1, on.Plugin.Reconnects, "shown: %v", on.Shown)
	assert.Contains(t, on.Prompted, "Shisho web reader", "shown: %v", on.Shown)
	assert.True(t, on.Plugin.WifiLeftOn)
	assert.True(t, on.Plugin.WifiWasOn)
}

// A Bluetooth plugin that already had the radio on when the plugin began
// doesn't make the Wi-Fi the plugin then turned on someone else's.
func TestPluginWakeTurnsWifiOffAfterBluetoothHadTheRadioOn(t *testing.T) {
	s := handoffScenario(t)
	woken := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, RadioOn: true, WifiTakenBy: "bluetooth", Wait: 45})
	assert.Equal(t, 2, woken.Plugin.Reconnects, "shown: %v", woken.Shown)
	assert.Contains(t, woken.Prompted, "Shisho web reader", "shown: %v", woken.Shown)
	assert.False(t, woken.Plugin.WifiLeftOn)
}

// KOReader notes Wi-Fi as on when it connects. Losing it again right after
// puts the note back, so KOReader doesn't turn Wi-Fi on at every wake.
func TestPluginWakePutsTheWifiNoteBackWhenBluetoothTakesWifiAgain(t *testing.T) {
	s, _ := readingScenario(t)
	taken := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, WifiTakenBy: "bluetooth_connected", Wait: 45})
	assert.Equal(t, 2, taken.Plugin.Reconnects, "shown: %v", taken.Shown)
	assert.False(t, taken.Plugin.WifiLeftOn)
	assert.False(t, taken.Plugin.WifiWasOn)
}

// Two scripts turning a Kobo's radio on or off at once can crash its driver,
// so a reconnect waits for one still at it. Behind the sleep screen it gives
// up rather than hold up the device, and tries at the next wake as usual.
func TestPluginReconnectWaitsForTheRadioScript(t *testing.T) {
	s, _ := readingScenario(t)

	tapped := s.run(Args{Command: "plugin-tap", Tap: "Sync now", RadioSwitching: 4})
	assert.Equal(t, 1, tapped.Plugin.Reconnects)
	assert.False(t, tapped.Plugin.WifiScriptsOverlapped)
	assert.Contains(t, tapped.Shown, "Synced with Shisho.", "shown: %v", tapped.Shown)

	slept := s.run(Args{Command: "plugin-sleep", ReconnectKnown: true, WifiSync: severalDevices, RadioSwitching: 1000})
	assert.Equal(t, 0, slept.Plugin.Reconnects)
	assertNothingAboutWifi(t, slept)

	stuck := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, RadioSwitching: 1000, Wait: 45})
	assert.Equal(t, 0, stuck.Plugin.Reconnects, "shown: %v", stuck.Shown)

	woken := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices})
	assert.Equal(t, 1, woken.Plugin.Reconnects, "shown: %v", woken.Shown)
}

// The same goes for a reconnect that Bluetooth cut off once it had an address,
// or that finished and was cut off before KOReader looked.
func TestPluginWakeReconnectsWhenBluetoothTakesWifiAsItConnects(t *testing.T) {
	s := handoffScenario(t)

	unseen := s.run(Args{Command: "plugin-wake", File: "comic.cbz", WifiSync: severalDevices, WifiTakenBy: "bluetooth_unseen", Wait: 45})
	assert.Equal(t, 2, unseen.Plugin.Reconnects, "shown: %v", unseen.Shown)
	assert.Contains(t, unseen.Prompted, "Shisho web reader", "shown: %v", unseen.Shown)

	opened := s.run(Args{
		Command: "plugin-wake", File: "comic.cbz", FromBrowser: true, WifiSync: severalDevices,
		WifiTakenBy: "bluetooth_address", OpenAfter: 2, Wait: 45,
	})
	assert.Equal(t, 2, opened.Plugin.Reconnects, "shown: %v", opened.Shown)
	assert.Contains(t, opened.Plugin.Prompted, "Shisho web reader", "shown: %v", opened.Shown)
	assert.NotContains(t, opened.Shown, unreached)
}

// Bluetooth had the radio on when the file browser's reconnect began, so
// Wi-Fi wasn't held for a book opened soon after. Once Bluetooth turns it off
// it is, and a book opened before or after the reconnect started again uses it.
func TestPluginWakeInBrowserHoldsWifiAfterBluetoothHadTheRadioOn(t *testing.T) {
	for _, openAfter := range []int{7, 12} {
		s, _ := readingScenario(t)
		opened := s.run(Args{
			Command: "plugin-wake", File: "comic.cbz", FromBrowser: true, WifiSync: severalDevices, RadioOn: true,
			WifiTakenBy: "bluetooth", OpenAfter: openAfter, WindowEnds: true,
		})
		assert.Equal(t, 2, opened.Plugin.Reconnects, "opened after %d, shown: %v", openAfter, opened.Shown)
		assert.False(t, opened.Plugin.WifiLeftOn, "opened after %d", openAfter)
	}
}

// Wi-Fi the person turned on before the plugin reconnected isn't held for a
// book, so it stays on after that.
func TestPluginWakeInBrowserLeavesOnWifiThePersonTurnedOnMeanwhile(t *testing.T) {
	s, _ := readingScenario(t)
	woken := s.run(Args{Command: "plugin-wake", FromBrowser: true, WifiSync: severalDevices, WifiTakenBy: "bluetooth_person_on", WindowEnds: true})
	assert.Equal(t, 1, woken.Plugin.Reconnects, "shown: %v", woken.Shown)
	assert.True(t, woken.Plugin.WifiLeftOn)
	assert.True(t, woken.Plugin.WifiWasOn)
}
