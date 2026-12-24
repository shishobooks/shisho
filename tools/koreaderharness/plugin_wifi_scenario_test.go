//go:build koreaderharness

package main

import (
	"strings"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/koreaderplugin"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// How the KOReader plugin turns Wi-Fi on (ADR 0029). The device is a Kobo
// with KOReader's Action when Wi-Fi is off left at its default, ask, unless a
// scenario says otherwise.

// koreaderAsks is the question KOReader asks before turning Wi-Fi on, and
// koreaderConnecting its message while it turns Wi-Fi on the usual way.
const (
	koreaderAsks       = "Do you want to turn on Wi-Fi?"
	koreaderConnecting = "Connecting to Wi-Fi…"
)

// sleepScenario signs in with reading waiting to sync.
func sleepScenario(t *testing.T) (*scenario, []StatRow) {
	s := newScenario(t)
	epub := s.file(models.FileTypeEPUB)
	document := s.documentHash(epub)
	start := time.Now().UTC().Add(-3 * time.Hour)
	s.signInPlugin(start.Add(-24 * time.Hour))
	return s, []StatRow{
		{Document: document, Page: 2, TotalPages: 100, StartTime: start.Unix(), Duration: 60},
		{Document: document, Page: 3, TotalPages: 100, StartTime: start.Add(time.Minute).Unix(), Duration: 60},
	}
}

func shownText(result *Result) string { return strings.Join(result.Shown, " | ") }

// assertNothingAboutWifi checks that nothing about Wi-Fi was shown.
func assertNothingAboutWifi(t *testing.T, result *Result) {
	t.Helper()
	for _, text := range result.Shown {
		assert.NotContains(t, text, "Wi-Fi", "shown: %v", result.Shown)
		assert.NotContains(t, text, "network", "shown: %v", result.Shown)
	}
	assert.Empty(t, result.Plugin.Prompted)
}

// Going to sleep behind the sleep screen turns Wi-Fi on without Turn on,
// waits for it, syncs, turns it off again, and leaves nothing on the sleep
// screen. KOReader's announcement of the connection, a moment later, doesn't
// sync again.
func TestPluginSyncsOnSleepWithoutTurnOn(t *testing.T) {
	s, stats := sleepScenario(t)

	slept := s.run(Args{Command: "plugin-sleep", Stats: stats})
	assert.True(t, slept.Plugin.WifiTurnedOn, "shown: %v", slept.Shown)
	assert.False(t, slept.Plugin.WifiLeftOn, "Wi-Fi is off again before the device sleeps")
	assert.Empty(t, slept.Plugin.LeftOnScreen)
	assert.Empty(t, slept.Plugin.Prompted, "nothing asks on the sleep screen")
	assert.Equal(t, 1, slept.Plugin.Syncs)
	assert.Len(t, s.pluginSessions(), 1)
}

// With the device still awake, a sync going to sleep reconnects in the background:
// nothing is shown, and Wi-Fi is off again after.
func TestPluginSyncsOnSleepWhileAwakeInTheBackground(t *testing.T) {
	s, stats := sleepScenario(t)

	slept := s.run(Args{Command: "plugin-sleep", Awake: true, Stats: stats})
	assert.Equal(t, 1, slept.Plugin.Reconnects, "shown: %v", slept.Shown)
	assert.True(t, slept.Plugin.WifiTurnedOn)
	assert.False(t, slept.Plugin.WifiLeftOn)
	assertNothingAboutWifi(t, slept)
	assert.False(t, slept.Plugin.SyncedOffline, "the sync waits until Wi-Fi reaches the internet")
	assert.Equal(t, 1, slept.Plugin.Syncs, "KOReader's announcement of the connection doesn't sync again")
	assert.False(t, slept.Plugin.CheckedForUpdate, "nor check for an update no one is there to answer")
	assert.Len(t, s.pluginSessions(), 1)
}

// Daily sync wakes the device and syncs without Turn on, behind the sleep
// screen or with the device awake.
func TestPluginDailySyncWithoutTurnOn(t *testing.T) {
	s, stats := sleepScenario(t)

	woken := s.run(Args{Command: "plugin-daily", Fire: true, Stats: stats})
	assert.True(t, woken.Plugin.WifiTurnedOn, "shown: %v", woken.Shown)
	assert.False(t, woken.Plugin.WifiLeftOn)
	assert.Empty(t, woken.Plugin.LeftOnScreen, "nothing is left on the sleep screen")
	require.Len(t, s.pluginSessions(), 1)
	require.Len(t, woken.Plugin.AlarmsArmed, 1, "the alarm is set without Turn on")

	s, stats = sleepScenario(t)
	awake := s.run(Args{Command: "plugin-daily", Fire: true, Awake: true, Stats: stats})
	assert.Equal(t, 1, awake.Plugin.Reconnects, "shown: %v", awake.Shown)
	assert.False(t, awake.Plugin.WifiLeftOn)
	assertNothingAboutWifi(t, awake)
	assert.Len(t, s.pluginSessions(), 1)
}

// A sync while away whose background reconnect can't connect, as with a
// network saved only in KOReader, falls back to turning Wi-Fi on the usual
// way, with KOReader's Connecting message.
func TestPluginSyncWhileAwayFallsBackWhenTheReconnectFails(t *testing.T) {
	s, stats := sleepScenario(t)

	woken := s.run(Args{Command: "plugin-daily", Fire: true, Awake: true, ReconnectFails: true, Stats: stats})
	assert.Equal(t, 1, woken.Plugin.Reconnects)
	assert.Contains(t, woken.Shown, koreaderConnecting)
	assert.True(t, woken.Plugin.WifiTurnedOn)
	assert.False(t, woken.Plugin.WifiLeftOn)
	assert.Len(t, s.pluginSessions(), 1)
}

// KOReader's note that Wi-Fi was on, which turns Wi-Fi on again at wake, is
// put back after a sync while away, whether the connection worked or not.
func TestPluginPutsBackKOReadersNoteThatWifiWasOn(t *testing.T) {
	s, stats := sleepScenario(t)

	slept := s.run(Args{Command: "plugin-sleep", Stats: stats})
	assert.False(t, slept.Plugin.WifiWasOn, "a sync doesn't make Wi-Fi come on at the next wake")

	s, stats = sleepScenario(t)
	slept = s.run(Args{Command: "plugin-sleep", WifiWasOn: true, Stats: stats})
	require.True(t, slept.Plugin.WifiTurnedOn)
	assert.True(t, slept.Plugin.WifiWasOn)

	s, _ = sleepScenario(t)
	failed := s.run(Args{Command: "plugin-daily", Fire: true, WifiWasOn: true, WifiFails: true})
	assert.False(t, failed.Plugin.WifiLeftOn)
	assert.True(t, failed.Plugin.WifiWasOn, "a failed connection doesn't clear it")
	assert.Empty(t, failed.Plugin.LeftOnScreen)

	s, _ = sleepScenario(t)
	awake := s.run(Args{Command: "plugin-daily", Fire: true, Awake: true, WifiWasOn: true, WifiFails: true})
	assert.False(t, awake.Plugin.WifiLeftOn)
	assert.True(t, awake.Plugin.WifiWasOn, "shown: %v", awake.Shown)
}

// Where KOReader has no background reconnect, a sync while away still needs
// Turn on, and where turning Wi-Fi on needs the person, as on Android, it
// never turns Wi-Fi on.
func TestPluginSyncWhileAwayElsewhereKeepsTurnOn(t *testing.T) {
	s, stats := sleepScenario(t)

	asks := s.run(Args{Command: "plugin-sleep", NoWifiRestore: true, Stats: stats})
	assert.False(t, asks.Plugin.WifiTurnedOn)
	assert.Empty(t, asks.Plugin.Prompted)
	assert.Empty(t, s.pluginSessions())
	daily := s.run(Args{Command: "plugin-daily", NoWifiRestore: true})
	assert.Empty(t, daily.Plugin.AlarmsArmed, "waking couldn't sync, so no alarm wakes the device")

	android := s.run(Args{Command: "plugin-sleep", NoWifiRestore: true, NotSeamless: true, TurnOn: true, Stats: stats})
	assert.False(t, android.Plugin.WifiTurnedOn)
	assert.Empty(t, s.pluginSessions())

	turnOn := s.run(Args{Command: "plugin-sleep", NoWifiRestore: true, TurnOn: true, Stats: stats})
	assert.True(t, turnOn.Plugin.WifiTurnedOn, "shown: %v", turnOn.Shown)
	assert.False(t, turnOn.Plugin.WifiLeftOn)
	assert.Len(t, s.pluginSessions(), 1)
}

// Wi-Fi that was on before a sync is never turned off by the plugin.
func TestPluginLeavesWifiThatWasOnAlone(t *testing.T) {
	s, stats := sleepScenario(t)

	slept := s.run(Args{Command: "plugin-sleep", Online: true, Awake: true, Stats: stats})
	assert.True(t, slept.Plugin.WifiLeftOn)
	assert.Equal(t, 0, slept.Plugin.Reconnects)

	tapped := s.run(Args{Command: "plugin-tap", Tap: "Sync now", Online: true})
	assert.True(t, tapped.Plugin.WifiLeftOn)
	assert.Equal(t, 0, tapped.Plugin.Reconnects)
	assert.Contains(t, tapped.Shown, "Synced with Shisho.")
	assert.Len(t, s.pluginSessions(), 1)
}

// Sync now connects in the background with the plugin's own short message,
// without asking first, whatever Turn on says, and leaves Wi-Fi on.
func TestPluginSyncNowConnectsWithoutAsking(t *testing.T) {
	for _, turnOn := range []bool{false, true} {
		s, stats := sleepScenario(t)

		tapped := s.run(Args{Command: "plugin-tap", Tap: "Sync now", TurnOn: turnOn, Stats: stats})
		assert.Empty(t, tapped.Plugin.Prompted, "turn on: %v", turnOn)
		assert.Equal(t, 1, tapped.Plugin.Reconnects)
		assert.NotContains(t, tapped.Shown, koreaderConnecting)
		assert.Contains(t, tapped.Shown, "Turning Wi-Fi on…")
		assert.Contains(t, tapped.Shown, "Synced with Shisho.", "shown: %v", tapped.Shown)
		assert.False(t, tapped.Plugin.SyncedOffline, "the sync waits until Wi-Fi reaches the internet")
		assert.Equal(t, 1, tapped.Plugin.Syncs, "KOReader's announcement of the connection doesn't sync as well")
		assert.True(t, tapped.Plugin.WifiLeftOn)
		assert.True(t, tapped.Plugin.WifiWasOn,
			"Wi-Fi left on is noted as on, so Restore Wi-Fi connection on resume brings it back after sleep")
		assert.Len(t, s.pluginSessions(), 1)
	}
}

// Check for plugin update and both sign-ins connect without asking too.
func TestPluginTappedActionsConnectWithoutAsking(t *testing.T) {
	s := newScenario(t)
	s.signInPlugin(time.Now().Add(-time.Hour))
	checked := s.run(Args{Command: "plugin-tap", Tap: "Check for plugin update"})
	assert.Equal(t, 1, checked.Plugin.Reconnects)
	assert.NotContains(t, shownText(checked), koreaderAsks)
	assert.Contains(t, checked.Shown, "The Shisho KOReader plugin is up to date.", "shown: %v", checked.Shown)

	s = newScenario(t)
	s.installUnpairedPlugin()
	short, err := s.devices.GenerateShortURL(s.ctx, s.user.ID, s.device.ID)
	require.NoError(t, err)
	code := s.run(Args{Command: "plugin-tap", Tap: "Sign in", Server: s.url, Code: strings.ToUpper(short.ShortCode)})
	assert.Equal(t, 1, code.Plugin.Reconnects)
	assert.NotContains(t, shownText(code), koreaderAsks)
	assert.True(t, code.Plugin.SignedIn, "shown: %v", code.Shown)

	s = newScenario(t)
	s.installUnpairedPlugin()
	password := s.run(Args{Command: "plugin-tap", Tap: "Sign in with password", Server: s.url,
		Username: "reader", Password: s.device.Credential})
	assert.Equal(t, 1, password.Plugin.Reconnects)
	assert.NotContains(t, shownText(password), koreaderAsks)
	assert.True(t, password.Plugin.SignedIn, "shown: %v", password.Shown)
}

// When the background reconnect can't connect, or the device has none,
// something tapped goes KOReader's usual way, which asks unless Turn on is
// set.
func TestPluginTappedActionsFallBackToKOReadersUsualWay(t *testing.T) {
	s, stats := sleepScenario(t)

	asks := s.run(Args{Command: "plugin-tap", Tap: "Sync now", ReconnectFails: true, Stats: stats})
	assert.Equal(t, 1, asks.Plugin.Reconnects)
	assert.Equal(t, koreaderAsks, asks.Plugin.Prompted)
	assert.Empty(t, s.pluginSessions())

	turnOn := s.run(Args{Command: "plugin-tap", Tap: "Sync now", ReconnectFails: true, TurnOn: true})
	assert.Contains(t, turnOn.Shown, koreaderConnecting)
	assert.Contains(t, turnOn.Shown, "Synced with Shisho.", "shown: %v", turnOn.Shown)
	assert.Len(t, s.pluginSessions(), 1)

	other := s.run(Args{Command: "plugin-tap", Tap: "Sync now", NoWifiRestore: true})
	assert.Equal(t, 0, other.Plugin.Reconnects)
	assert.Equal(t, koreaderAsks, other.Plugin.Prompted, "shown: %v", other.Shown)
}

// With a network manager function the plugin uses missing, it falls back to
// KOReader's documented calls rather than erroring.
func TestPluginFallsBackWhenANetworkManagerFunctionIsMissing(t *testing.T) {
	s, _ := sleepScenario(t)
	tapped := s.run(Args{Command: "plugin-tap", Tap: "Sync now", Missing: []string{"restoreWifiAsync"}})
	assert.Equal(t, koreaderAsks, tapped.Plugin.Prompted)

	// Each sleep sync counts as tried, and waits an hour after, so each
	// gets a scenario of its own.
	s, _ = sleepScenario(t)
	awake := s.run(Args{Command: "plugin-sleep", Awake: true, Missing: []string{"restoreWifiAsync"}})
	assert.False(t, awake.Plugin.WifiTurnedOn, "without Turn on, today's sync on sleep stays offline")
	s, stats := sleepScenario(t)
	awake = s.run(Args{Command: "plugin-sleep", Awake: true, TurnOn: true, Missing: []string{"restoreWifiAsync"}, Stats: stats})
	assert.True(t, awake.Plugin.WifiTurnedOn, "with Turn on, it goes KOReader's usual way")
	assert.False(t, awake.Plugin.WifiLeftOn)
	assert.Len(t, s.pluginSessions(), 1)

	s, _ = sleepScenario(t)
	asleep := s.run(Args{Command: "plugin-sleep", Missing: []string{"goOnlineToRun"}})
	assert.False(t, asleep.Plugin.WifiTurnedOn)
	assert.Empty(t, asleep.Plugin.LeftOnScreen)
}

// While KOReader's own reconnect at wake is under way, Sync now waits for it
// rather than starting another, and leaves Wi-Fi on.
func TestPluginWaitsForKOReadersOwnReconnect(t *testing.T) {
	s, stats := sleepScenario(t)

	tapped := s.run(Args{Command: "plugin-tap", Tap: "Sync now", KOReaderReconnecting: true, Stats: stats})
	assert.Equal(t, 0, tapped.Plugin.Reconnects, "shown: %v", tapped.Shown)
	assert.Contains(t, tapped.Shown, "Synced with Shisho.")
	assert.True(t, tapped.Plugin.WifiLeftOn)
	assert.Len(t, s.pluginSessions(), 1)
}

// Shisho: Sync now is one of KOReader's gesture actions, in the file browser
// and in the reader, and does what the menu's Sync now does.
func TestPluginSyncNowIsAGestureAction(t *testing.T) {
	s, stats := sleepScenario(t)

	browser := s.run(Args{Command: "plugin-tap", Gesture: true, Stats: stats})
	assert.Equal(t, "Shisho: Sync now", browser.Plugin.GestureTitle)
	assert.Equal(t, 1, browser.Plugin.Reconnects)
	assert.Contains(t, browser.Shown, "Synced with Shisho.", "shown: %v", browser.Shown)
	assert.Len(t, s.pluginSessions(), 1)

	s, _ = readingScenario(t)
	reader := s.run(Args{Command: "plugin-open", File: "comic.cbz", Gesture: true})
	assert.Equal(t, "Shisho: Sync now", reader.Plugin.GestureTitle)
	assert.Contains(t, reader.Shown, "Synced with Shisho.", "shown: %v", reader.Shown)
}

// installUnpairedPlugin installs the plugin as a release zip, signed in to
// nothing.
func (s *scenario) installUnpairedPlugin() {
	s.t.Helper()
	bundle, err := koreaderplugin.DefaultBundle()
	require.NoError(s.t, err)
	s.installPlugin(bundle.Zip())
}

// Wi-Fi that was on but connected to nothing is never turned off by the
// plugin, even when its background reconnect gives up.
func TestPluginLeavesWifiThatWasOnButUnconnectedAlone(t *testing.T) {
	s, stats := sleepScenario(t)
	tapped := s.run(Args{Command: "plugin-tap", Tap: "Sync now", RadioOn: true, ReconnectFails: true, TurnOn: true, Stats: stats})
	assert.Equal(t, 0, tapped.Plugin.TurnOffs, "shown: %v", tapped.Shown)
	assert.Contains(t, tapped.Shown, "Synced with Shisho.")

	// A sync while away gives up there rather than try KOReader's turn-on,
	// which turns Wi-Fi off when it fails. (KOReader's reconnect, giving up,
	// turns Wi-Fi off by itself, which TurnOffs doesn't count.)
	s, stats = sleepScenario(t)
	slept := s.run(Args{Command: "plugin-sleep", Awake: true, RadioOn: true, ReconnectFails: true, Stats: stats})
	assert.Equal(t, 0, slept.Plugin.TurnOffs, "shown: %v", slept.Shown)
	assert.NotContains(t, slept.Shown, koreaderConnecting)
}

// A second tap while Wi-Fi comes up joins the first, rather than connecting
// or asking again.
func TestPluginTappingTwiceConnectsOnce(t *testing.T) {
	s, stats := sleepScenario(t)
	tapped := s.run(Args{Command: "plugin-tap", Tap: "Sync now", Twice: true, Stats: stats})
	assert.Equal(t, 1, tapped.Plugin.Reconnects)
	assert.Equal(t, 1, tapped.Plugin.Syncs, "a second Sync now waiting runs once")
	assert.Empty(t, tapped.Plugin.Prompted)
	assert.Contains(t, tapped.Shown, "Synced with Shisho.")
	assert.Len(t, s.pluginSessions(), 1)

	asks := s.run(Args{Command: "plugin-tap", Tap: "Sync now", Twice: true, ReconnectFails: true})
	assert.Equal(t, 1, asks.Plugin.Reconnects)
	assert.Equal(t, 1, strings.Count(shownText(asks), koreaderAsks), "shown: %v", asks.Shown)
}

// The device going to sleep while the background reconnect is under way
// drops it: nothing falls back to asking or turning Wi-Fi on later, behind
// the sleep screen or after waking.
func TestPluginDropsAReconnectAsTheDeviceSleeps(t *testing.T) {
	s, _ := sleepScenario(t)
	slept := s.run(Args{Command: "plugin-tap", Tap: "Sync now", ReconnectFails: true, Sleep: true})
	assert.Empty(t, slept.Plugin.Prompted, "shown: %v", slept.Shown)
	assert.NotContains(t, slept.Shown, koreaderConnecting)
	assert.False(t, slept.Plugin.WifiLeftOn)
}

// Send reading history connects without asking, as Sync now does.
func TestPluginSendsHistoryLaterWithoutAskingToTurnWifiOn(t *testing.T) {
	s := newScenario(t)
	y := s.recordPastYear()
	s.signInFresh("skip")

	sent := s.run(Args{Command: "plugin-tap", Tap: "Send reading history", Confirm: true})
	assert.Equal(t, 1, sent.Plugin.Reconnects)
	assert.NotContains(t, shownText(sent), koreaderAsks)
	assert.Len(t, s.pluginSessions(), len(y.sittings), "shown: %v", sent.Shown)
}

// A network the background reconnect joins that never reaches the internet
// doesn't hold Sync now for ever: it syncs after a while anyway, once. (The
// harness's clock doesn't move between steps and its server stays
// reachable, so this shows the wait ends, not how long it takes or the
// message a real failure shows.)
func TestPluginSyncNowStopsWaitingForTheInternet(t *testing.T) {
	s, stats := sleepScenario(t)
	tapped := s.run(Args{Command: "plugin-tap", Tap: "Sync now", NoInternet: true, Stats: stats})
	assert.Equal(t, 1, tapped.Plugin.Syncs, "shown: %v", tapped.Shown)
	assert.True(t, tapped.Plugin.SyncedOffline)
}
