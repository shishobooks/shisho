package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"
)

// koreaderVersion is the KOReader release the harness runs. Its sync plugin
// changes between releases, and driver.lua calls plugin internals, so upgrading
// is a deliberate change: update the checksums, read the plugin's diff, and
// rerun `mise test:koreader`.
const koreaderVersion = "v2026.07.1"

// koreaderChecksums holds the release's SHA-256 for each Linux architecture.
var koreaderChecksums = map[string]string{
	"arm64":  "68b399a99a88bf3f036f5e8b67d043215a28e11d375cf0823900aef7b1523a0b",
	"x86_64": "299aadb28147a25e9432ced1214ea444a4184393b5ae97cf42402c8a61b1a1b0",
}

// containerImage is a plain Linux with no extra packages: the release bundles
// what it needs.
const containerImage = "debian:bookworm-slim"

// runTimeout bounds one KOReader run, so a hang fails with its output. It
// allows for pulling the image the first time.
const runTimeout = 5 * time.Minute

// resultMarker starts the driver's JSON line, among KOReader's own output.
const resultMarker = "@@RESULT@@"

//go:embed driver.lua
var driverScript []byte

//go:embed luatest.lua
var luatestScript []byte

// Harness runs commands against one KOReader home: its settings, its sign-in,
// its books, and the sidecars holding each book's position.
type Harness struct {
	// Dir holds the home. Everything under it lasts between commands.
	Dir string
	// ReleaseDir holds downloaded KOReader releases.
	ReleaseDir string
}

// Result is what a command printed, plus the raw JSON it came from.
type Result struct {
	OK         bool     `json:"ok"`
	Error      string   `json:"error,omitempty"`
	Hash       string   `json:"hash,omitempty"`
	Progress   string   `json:"progress,omitempty"`
	Percentage float64  `json:"percentage"`
	Page       int      `json:"page,omitempty"`
	PageCount  int      `json:"page_count,omitempty"`
	PageBased  bool     `json:"page_based"`
	Shown      []string `json:"-"`
	LoggedIn   bool     `json:"logged_in"`
	Prompted   string   `json:"prompted,omitempty"`
	// WentTo is where plugin-wake was before its Back returned.
	WentTo  string `json:"went_to,omitempty"`
	Queued  int    `json:"queued"`
	Drained int    `json:"drained"`
	Path    string `json:"path,omitempty"`
	// Plugin is what the KOReader plugin holds after a plugin command, and
	// OPDS is KOReader's OPDS catalog list.
	Plugin *PluginReport `json:"plugin,omitempty"`
	OPDS   []OPDSServer  `json:"opds,omitempty"`
	Raw    json.RawMessage
}

// PluginReport is the KOReader plugin's state as its files hold it.
type PluginReport struct {
	Servers        []PluginServer `json:"servers"`
	InstalledFrom  string         `json:"installed_from"`
	Version        string         `json:"version"`
	Hash           string         `json:"hash"`
	SignInURL      *string        `json:"sign_in_url"`
	SignedIn       bool           `json:"signed_in"`
	Outcome        string         `json:"outcome"`
	Message        string         `json:"message"`
	Installed      bool           `json:"installed"`
	Restart        bool           `json:"restart"`
	PromptedUpdate string         `json:"prompted_update"`
	// Prompted is the question left asking after a command in the file
	// browser.
	Prompted string `json:"prompted"`
	// Asked is the question plugin-signin answered about sending history.
	Asked string `json:"asked"`
	// Journal is how many positions wait for a server to acknowledge them,
	// and Problems what Sync now reported.
	Journal int `json:"journal"`
	// WifiTurnedOn and WifiLeftOn say, after a plugin command, whether
	// anything turned Wi-Fi on and whether Wi-Fi was still on afterwards.
	// Reconnects is how often KOReader's background reconnect was started,
	// and WifiWasOn is KOReader's note of whether Wi-Fi was on, which it
	// uses to turn Wi-Fi back on at wake.
	WifiTurnedOn bool `json:"wifi_turned_on"`
	WifiLeftOn   bool `json:"wifi_left_on"`
	Reconnects   int  `json:"reconnects"`
	WifiWasOn    bool `json:"wifi_was_on"`
	// TurnOffs is how often Wi-Fi was turned off, by anything.
	TurnOffs int `json:"turn_offs"`
	// CheckedForUpdate says whether the command checked for a plugin update.
	CheckedForUpdate bool `json:"checked_for_update"`
	// Syncs is how many syncs ran during the command itself, after any at
	// launch.
	Syncs int `json:"syncs"`
	// SyncedOffline says whether a sync started before Wi-Fi reached the
	// internet.
	SyncedOffline bool `json:"synced_offline"`
	// WifiScriptRunning says whether a background reconnect was still running
	// at the end, and WifiScriptsOverlapped whether one started while an
	// earlier one was, or while a script was turning the radio on or off.
	WifiScriptRunning     bool `json:"wifi_script_running"`
	WifiScriptsOverlapped bool `json:"wifi_scripts_overlapped"`
	// WifiOnAfterWake and WifiOnAfterOpen say whether Wi-Fi was on once
	// plugin-wake woke in the file browser, and once it then opened a book.
	WifiOnAfterWake bool `json:"wifi_on_after_wake"`
	WifiOnAfterOpen bool `json:"wifi_on_after_open"`
	// WifiOnBeforeWindowEnd says whether Wi-Fi was still on just before the
	// 2 minutes plugin-wake held it for ran out.
	WifiOnBeforeWindowEnd bool `json:"wifi_on_before_window_end"`
	// ShownUnderSleepScreen says a question was shown while the sleep
	// screen was still up, hidden behind it.
	ShownUnderSleepScreen bool `json:"shown_under_sleep_screen"`
	// GestureTitle is the title KOReader's gesture actions list Shisho's
	// Sync now under.
	GestureTitle string `json:"gesture_title"`
	// AlarmsArmed and AlarmsAfter are the wake-up alarms set, in Unix
	// seconds, after plugin-daily put the device to sleep, and after the
	// first went off.
	AlarmsArmed []int64 `json:"alarms_armed"`
	AlarmsAfter []int64 `json:"alarms_after"`
	// LeftOnScreen is the text of a message plugin-sleep or plugin-daily left
	// on top of the sleep screen, if any.
	LeftOnScreen string   `json:"left_on_screen"`
	Problems     []string `json:"problems"`
	// Redrawn is how often a plugin command told the file browser to redraw,
	// as it must to show statuses the plugin wrote.
	Redrawn int `json:"redrawn"`
	// Sidecars is the status and Rating each book in the books directory
	// that has a sidecar holds, by file name.
	Sidecars map[string]SidecarSummary `json:"sidecars"`
	// Tools is what KOReader's Tools tab lists, in order, after plugin-menu,
	// and Menu what the Shisho menu does, with a submenu's items as
	// "Parent > Item".
	Tools []string `json:"tools"`
	Menu  []string `json:"menu"`
	// Opened is what plugin-menu shows after tapping Open: that submenu's
	// items, in order.
	Opened []string `json:"opened"`
	// WithoutHelp lists the menu items that show nothing when held.
	WithoutHelp []string `json:"without_help"`
	Offer       *struct {
		Server  string `json:"server"`
		Version string `json:"version"`
		Hash    string `json:"hash"`
	} `json:"offer"`
}

// PluginServer is one server the plugin signed in to.
type PluginServer struct {
	URL            string `json:"url"`
	Username       string `json:"username"`
	Credential     string `json:"credential"`
	DeviceID       string `json:"device_id"`
	DeviceName     string `json:"device_name"`
	NeedsLogin     bool   `json:"needs_login"`
	UpdateRequired bool   `json:"update_required"`
	// StatsCursor is the rowid of the last statistics row the server
	// acknowledged, and
	// LastSynced when it last took everything in, in Unix seconds.
	StatsCursor *struct {
		RowID int64 `json:"rowid"`
	} `json:"stats_cursor"`
	LastSynced int64 `json:"last_synced"`
	// History is the history the plugin sends the server, through the last
	// statistics row recorded by sign-in, and AskingHistory marks a sign-in
	// still asking whether to send it.
	History *struct {
		Through int64 `json:"through"`
	} `json:"history"`
	AskingHistory bool `json:"asking_history"`
	// Info is what the server last answered about itself, such as the
	// plugin build it serves.
	Info *struct {
		PluginVersion string `json:"plugin_version"`
		PluginHash    string `json:"plugin_hash"`
	} `json:"info"`
}

// SidecarSummary is a book's status and Rating as its sidecar holds them,
// and the day its status last changed.
type SidecarSummary struct {
	Status   string `json:"status"`
	Rating   int    `json:"rating"`
	Modified string `json:"modified"`
}

// StatRow is one row of KOReader's page_stat_data, by its book's document
// hash.
type StatRow struct {
	Document   string `json:"document"`
	Page       int    `json:"page"`
	TotalPages int    `json:"total_pages"`
	StartTime  int64  `json:"start_time"`
	Duration   int    `json:"duration"`
}

// OPDSServer is one catalog in KOReader's OPDS catalog list.
type OPDSServer struct {
	Title    string `json:"title"`
	URL      string `json:"url"`
	Username string `json:"username"`
	Password string `json:"password"`
}

// booksDir is where books the harness can open live on the host.
func (h *Harness) booksDir() string { return filepath.Join(h.Dir, "books") }

// Args are a driver command's arguments. File, Output, and Screenshot are
// host paths.
type Args struct {
	Command    string
	File       string
	Server     string
	Username   string
	Password   string
	URL        string
	Output     string
	Page       int
	Percent    *float64
	XPointer   string
	Mode       string
	View       string
	Confirm    bool
	Screenshot string
	// Online is whether KOReader has Wi-Fi in a plugin command, Code a
	// pairing code to sign in with, and From a server to install the plugin
	// from.
	Online bool
	Code   string
	From   string
	// Stats seeds KOReader's statistics before a plugin-sync, after
	// ResetDocuments resets each book's statistics as KOReader's Reset
	// statistics for the current book does. StatisticsOff turns statistics
	// off, and SyncNow taps Sync now.
	Stats          []StatRow
	ResetDocuments []string
	StatisticsOff  bool
	SyncNow        bool
	// Turns is how many pages plugin-read turns, and Close and Sleep close the
	// book or put the device to sleep afterwards. Before that, MarkFinished
	// marks the book finished as the end-of-book prompt does, and Stars rates
	// it as Book status does. Pause is how many seconds the reader stays on
	// each page before turning it; KOReader's statistics count a page read
	// once it stays at least that long, so give one for reading time.
	Turns        int
	Pause        int
	Close        bool
	Sleep        bool
	MarkFinished bool
	Stars        int
	// Fire sets off the wake-up alarm plugin-daily set.
	Fire bool
	// DailyAt is the time of day plugin-daily sets daily sync to, to the
	// minute. Unset, it's half a day from now, so daily sync's timer never
	// comes due while a scenario runs, whatever the hour.
	DailyAt time.Time
	// WifiFails makes connecting fail, as with a router that's off.
	// ReconnectFails makes only KOReader's background reconnect fail, as on a
	// Kobo whose only saved network was added in KOReader, which the Kobo's
	// own reconnect doesn't know.
	WifiFails      bool
	ReconnectFails bool
	// WifiTakenBy turns Wi-Fi off while KOReader's background reconnect is
	// still connecting: "person", from KOReader's Wi-Fi menu, or "bluetooth",
	// as a Bluetooth plugin that powers the shared radio by itself does,
	// without telling KOReader. That also happens to the next reconnect with
	// "bluetooth_again", or with "bluetooth_connected" once that one has an
	// address but isn't online yet. "bluetooth_address" does so to the first
	// one, and "bluetooth_unseen" just as that one is done, before KOReader
	// sees it connected. With "bluetooth_person_off" and
	// "bluetooth_person_on", the person turns Wi-Fi off or on 3 seconds later.
	WifiTakenBy string
	// ReconnectKnown starts with the background reconnect known to work on
	// the device, as after a run where it connected.
	ReconnectKnown bool
	// RadioSwitching has a script of an earlier connection still turning the
	// radio on or off for that many of the plugin's looks.
	RadioSwitching int
	// SleepAfter puts plugin-wake's device back to sleep that many
	// seconds after the wake, and what's then left on the sleep screen is
	// reported.
	SleepAfter int
	// NoWifiRestore makes the device one without KOReader's background
	// reconnect, which only Kobo, Kindle, and Cervantes have, and NotSeamless
	// one that can't turn Wi-Fi on without the person, as Android opens its
	// system settings. Missing removes those functions from KOReader's
	// network manager, as a future KOReader might.
	NoWifiRestore bool
	NotSeamless   bool
	Missing       []string
	// KOReaderReconnecting starts KOReader's own reconnect at wake, as its
	// Restore Wi-Fi connection on resume does, just before plugin-tap taps.
	KOReaderReconnecting bool
	// WifiWasOn sets KOReader's note that Wi-Fi was on before the command,
	// and RadioOn starts with Wi-Fi on but connected to nothing. NoInternet
	// leaves the background reconnect's network without a way to the
	// internet.
	WifiWasOn  bool
	RadioOn    bool
	NoInternet bool
	// Awake runs plugin-sleep and plugin-daily with the device still awake,
	// not behind the sleep screen.
	Awake bool
	// WifiSync sets when the plugin turns Wi-Fi on to sync, in plugin-sleep,
	// plugin-wake, and plugin-open: "never", "sleep", or "sleep_and_wake".
	// Unset, plugin-sleep turns on Sync on sleep, the setting it replaced.
	// Newer sets what a newer place from another reader does: "prompt",
	// "jump", or "ignore".
	WifiSync string
	Newer    string
	// Wait is how many seconds KOReader runs after plugin-wake wakes, and
	// after plugin-open opens a book.
	Wait int
	// FromBrowser has plugin-wake wake in the file browser, then open File,
	// if given, OpenAfter seconds on (Wait unless given), before the 2
	// minutes Wi-Fi is held for are up, and WindowEnds lets them run out.
	// NetworkBusy has something else use Wi-Fi meanwhile, as a download
	// does. SleepScreenFor keeps the sleep screen up that many seconds after
	// plugin-wake wakes, as KOReader's Postpone screen update after wake-up
	// does. SyncedAgo has plugin-wake's last sync end that many seconds
	// before the wake, and PulledAgo its open book's place last pulled that
	// many seconds before; a check for a newer place does both. SleptFirst
	// has plugin-wake put the device to sleep right before it wakes, after
	// those, so the sleep sync runs just before the wake.
	// Back uses KOReader's Back after
	// plugin-wake. KOReaderRestore turns on KOReader's Restore Wi-Fi
	// connection on resume for plugin-wake, with Wi-Fi noted as on.
	FromBrowser     bool
	SleepScreenFor  int
	SyncedAgo       int
	PulledAgo       int
	SleptFirst      bool
	OpenAfter       int
	NetworkBusy     bool
	WindowEnds      bool
	Back            bool
	KOReaderRestore bool
	// OldOPDS makes KOReader's OPDS plugin work as it did from v2025.04 until
	// v2026.07 (checked against v2026.03's source): it reads its catalog list
	// when the file manager opens, and saves that copy when the run ends, as
	// it does after a catalog is added by hand.
	OldOPDS bool
	// Tap is what plugin-tap taps: an item in the Shisho menu or a server's
	// submenu, such as "Sync now" or "Add to OPDS catalog"; "Sign in", with
	// Code; or "Sign in with password", with Username and Password. Gesture
	// runs Sync now as KOReader's gesture action, in plugin-tap and
	// plugin-open. Twice taps it again at once, before Wi-Fi is up. Confirm
	// answers a question the tap asks.
	Tap     string
	Gesture bool
	Twice   bool
	// RemoveFirst removes every server from the plugin after plugin-tap
	// builds the menu and before it taps, as a menu left open outlives a
	// server.
	RemoveFirst bool
	// ToggleEnabled taps Enabled under the first server in plugin-menu.
	ToggleEnabled bool
	// SendHistory taps Send reading history under the first server in
	// plugin-menu, and confirms.
	SendHistory bool
	// SendHistoryAgain taps Send reading history again under the first
	// server in plugin-menu, and confirms.
	SendHistoryAgain bool
	// Open taps, in plugin-menu, the Shisho menu's top-level item with that
	// text, such as a server's label or Settings, so a screenshot shows its
	// submenu, as a person sees it.
	Open string
	// HomeDir and DownloadDir set KOReader's home folder and the folder its
	// OPDS catalogs download to, inside the books directory, before KOReader
	// starts.
	HomeDir     string
	DownloadDir string
	// TurnOn sets KOReader's Settings > Network > Action when Wi-Fi is off to
	// Turn on. Unset, KOReader asks, its default.
	TurnOn bool
	// History answers plugin-signin's question whether to send reading
	// history: "send" or "skip". Unanswered, it stays asking.
	History string
	// Summaries seeds books' sidecar statuses and stars before a
	// plugin-sync, by file name in the books directory, as KOReader records
	// them when a book is opened and marked.
	Summaries map[string]SidecarSummary
}

// Run runs one command in a fresh container, as KOReader's unit tests start
// it, and returns what it printed.
func (h *Harness) Run(ctx context.Context, a Args) (*Result, error) {
	release, err := h.ensureRelease(ctx)
	if err != nil {
		return nil, err
	}
	home := filepath.Join(h.Dir, "home")
	screenshots := filepath.Join(h.Dir, "screenshots")
	for _, dir := range []string{home, h.booksDir(), screenshots} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, errors.WithStack(err)
		}
	}
	driver := filepath.Join(h.Dir, "driver.lua")
	if err := os.WriteFile(driver, driverScript, 0o600); err != nil {
		return nil, errors.WithStack(err)
	}

	payload := map[string]any{"command": a.Command}
	if a.File != "" {
		inContainer, err := h.bookInContainer(a.File)
		if err != nil {
			return nil, err
		}
		payload["file"] = inContainer
	}
	if a.Output != "" {
		payload["output"] = "/books/" + filepath.Base(a.Output)
	}
	if a.Server != "" {
		payload["server"] = containerURL(a.Server)
	}
	if a.URL != "" {
		payload["url"] = containerURL(a.URL)
	}
	if a.Username != "" {
		payload["username"] = a.Username
		payload["password"] = a.Password
	}
	if a.Page != 0 {
		payload["page"] = a.Page
	}
	if a.Percent != nil {
		payload["percent"] = *a.Percent
	}
	if a.XPointer != "" {
		payload["xpointer"] = a.XPointer
	}
	if a.Mode != "" {
		payload["mode"] = a.Mode
	}
	if a.View != "" {
		payload["view"] = a.View
	}
	if a.Confirm {
		payload["confirm"] = true
	}
	if a.Online {
		payload["online"] = true
	}
	if a.Code != "" {
		payload["code"] = a.Code
	}
	if a.From != "" {
		payload["from"] = containerURL(a.From)
	}
	if len(a.Stats) > 0 {
		payload["stats"] = a.Stats
	}
	if len(a.ResetDocuments) > 0 {
		payload["reset_documents"] = a.ResetDocuments
	}
	if a.StatisticsOff {
		payload["statistics_off"] = true
	}
	if a.TurnOn {
		payload["turn_on"] = true
	}
	if a.ReconnectFails {
		payload["reconnect_fails"] = true
	}
	if a.SleepAfter > 0 {
		payload["sleep_after"] = a.SleepAfter
	}
	if a.ReconnectKnown {
		payload["reconnect_known"] = true
	}
	if a.RadioSwitching > 0 {
		payload["radio_switching"] = a.RadioSwitching
	}
	if a.WifiTakenBy != "" {
		payload["wifi_taken_by"] = a.WifiTakenBy
	}
	if a.NoWifiRestore {
		payload["no_wifi_restore"] = true
	}
	if a.NotSeamless {
		payload["not_seamless"] = true
	}
	if len(a.Missing) > 0 {
		payload["missing"] = a.Missing
	}
	if a.KOReaderReconnecting {
		payload["koreader_reconnecting"] = true
	}
	if a.WifiWasOn {
		payload["wifi_was_on"] = true
	}
	if a.Awake {
		payload["awake"] = true
	}
	if a.WifiSync != "" {
		payload["wifi_sync"] = a.WifiSync
	}
	if a.Newer != "" {
		payload["newer"] = a.Newer
	}
	if a.Wait > 0 {
		payload["wait"] = a.Wait
	}
	if a.FromBrowser {
		payload["from_browser"] = true
	}
	if a.SyncedAgo > 0 {
		payload["synced_ago"] = a.SyncedAgo
	}
	if a.PulledAgo > 0 {
		payload["pulled_ago"] = a.PulledAgo
	}
	if a.SleptFirst {
		payload["slept_first"] = true
	}
	if a.SleepScreenFor > 0 {
		payload["sleep_screen_for"] = a.SleepScreenFor
	}
	if a.OpenAfter > 0 {
		payload["open_after"] = a.OpenAfter
	}
	if a.NetworkBusy {
		payload["network_busy"] = true
	}
	if a.WindowEnds {
		payload["window_ends"] = true
	}
	if a.Back {
		payload["back"] = true
	}
	if a.KOReaderRestore {
		payload["koreader_restore"] = true
	}
	if a.OldOPDS {
		payload["old_opds"] = true
	}
	if a.Tap != "" {
		payload["tap"] = a.Tap
	}
	if a.RemoveFirst {
		payload["remove_first"] = true
	}
	if a.Gesture {
		payload["gesture"] = true
	}
	if a.Twice {
		payload["twice"] = true
	}
	if a.RadioOn {
		payload["radio_on"] = true
	}
	if a.NoInternet {
		payload["no_internet"] = true
	}
	if a.Turns > 0 {
		payload["turns"] = a.Turns
	}
	if a.Pause > 0 {
		payload["pause"] = a.Pause
	}
	if a.Close {
		payload["close"] = true
	}
	if a.HomeDir != "" {
		payload["home_dir"] = a.HomeDir
	}
	if a.DownloadDir != "" {
		payload["download_dir"] = a.DownloadDir
	}
	if a.MarkFinished {
		payload["mark_finished"] = true
	}
	if a.Stars > 0 {
		payload["stars"] = a.Stars
	}
	if a.Sleep {
		payload["sleep"] = true
	}
	if a.WifiFails {
		payload["wifi_fails"] = true
	}
	if a.ToggleEnabled {
		payload["toggle_enabled"] = true
	}
	if a.SendHistory {
		payload["send_history"] = true
	}
	if a.SendHistoryAgain {
		payload["send_history_again"] = true
	}
	if a.Open != "" {
		payload["open"] = a.Open
	}
	if a.Fire {
		payload["fire"] = true
	}
	if a.Command == "plugin-daily" {
		at := a.DailyAt
		if at.IsZero() {
			at = time.Now().Add(12 * time.Hour)
		}
		// The container's KOReader runs on UTC.
		at = at.UTC()
		payload["daily_hour"] = at.Hour()
		payload["daily_min"] = at.Minute()
	}
	if a.SyncNow {
		payload["sync_now"] = true
	}
	if a.History != "" {
		payload["history"] = a.History
	}
	if len(a.Summaries) > 0 {
		payload["summaries"] = a.Summaries
	}
	shot := ""
	if a.Screenshot != "" {
		shot = "harness-shot.png"
		payload["screenshot"] = "/screenshots/" + shot
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	output, runErr := h.docker(ctx, release, driver, string(encoded),
		"-v", home+":/home/ko",
		"-v", h.booksDir()+":/books",
		"-v", screenshots+":/screenshots",
	)
	result, parseErr := parseResult(output)
	if parseErr != nil {
		tail := string(output)
		if len(tail) > 2000 {
			tail = tail[len(tail)-2000:]
		}
		return nil, errors.Errorf("koreader printed no result (%v, %v):\n%s", runErr, parseErr, tail)
	}
	if shot != "" && result.OK {
		if err := copyFile(filepath.Join(screenshots, shot), a.Screenshot); err != nil {
			return nil, err
		}
	}
	return result, nil
}

// docker runs script with KOReader's luajit in a fresh container, as
// KOReader's unit tests start it, with mounts beyond KOReader's own, and
// returns everything it printed.
func (h *Harness) docker(ctx context.Context, release, script, argument string, mounts ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	dockerArgs := []string{
		"run", "--rm",
		// Files written to the mounts stay the caller's to delete.
		"--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"-e", "KO_MULTIUSER=1",
		"-e", "HOME=/home/ko",
		"-e", "LC_ALL=C.UTF-8",
		"--add-host", "host.docker.internal:host-gateway",
		"-v", release + ":/opt/koreader:ro",
		"-v", script + ":/script.lua:ro",
	}
	dockerArgs = append(dockerArgs, mounts...)
	dockerArgs = append(dockerArgs, "-w", "/opt/koreader", containerImage, "./luajit", "/script.lua")
	if argument != "" {
		dockerArgs = append(dockerArgs, argument)
	}
	//nolint:gosec // A developer's own tool: its arguments come from its own flags.
	cmd := exec.CommandContext(ctx, "docker", dockerArgs...)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	err := cmd.Run()
	return output.Bytes(), err
}

// LuaTestResult is what the plugin's Lua unit tests reported.
type LuaTestResult struct {
	OK     bool `json:"ok"`
	Passed int  `json:"passed"`
	Failed []struct {
		Name  string `json:"name"`
		Error string `json:"error"`
	} `json:"-"`
	Raw json.RawMessage `json:"-"`
}

// RunLuaTests runs the KOReader plugin's Lua unit tests: every spec file in
// pluginRoot's spec directory, against the plugin in its shisho.koplugin
// directory, with KOReader's own luajit and modules.
func (h *Harness) RunLuaTests(ctx context.Context, pluginRoot string) (*LuaTestResult, error) {
	release, err := h.ensureRelease(ctx)
	if err != nil {
		return nil, err
	}
	root, err := filepath.Abs(pluginRoot)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	home, err := os.MkdirTemp("", "koreader-luatest-")
	if err != nil {
		return nil, errors.WithStack(err)
	}
	defer os.RemoveAll(home)
	script := filepath.Join(home, "luatest.lua")
	if err := os.WriteFile(script, luatestScript, 0o600); err != nil {
		return nil, errors.WithStack(err)
	}
	homeDir := filepath.Join(home, "home")
	if err := os.Mkdir(homeDir, 0o755); err != nil {
		return nil, errors.WithStack(err)
	}
	output, runErr := h.docker(ctx, release, script, "",
		"-v", homeDir+":/home/ko",
		"-v", filepath.Join(root, "shisho.koplugin")+":/plugin/shisho.koplugin:ro",
		"-v", filepath.Join(root, "spec")+":/spec:ro",
	)
	idx := bytes.LastIndex(output, []byte(resultMarker))
	if idx < 0 {
		return nil, errors.Errorf("the Lua tests printed no result (%v):\n%s", runErr, output)
	}
	line := output[idx+len(resultMarker):]
	if nl := bytes.IndexByte(line, '\n'); nl >= 0 {
		line = line[:nl]
	}
	result := &LuaTestResult{Raw: line}
	if err := json.Unmarshal(line, result); err != nil {
		return nil, errors.WithStack(err)
	}
	// An empty Lua table encodes as an object, so "failed" may be {}.
	var raw struct {
		Failed json.RawMessage `json:"failed"`
	}
	if err := json.Unmarshal(line, &raw); err == nil && len(raw.Failed) > 0 && raw.Failed[0] == '[' {
		if err := json.Unmarshal(raw.Failed, &result.Failed); err != nil {
			return nil, errors.WithStack(err)
		}
	}
	return result, nil
}

// emptyTablesToArrays makes each of keys an empty array where Lua encoded
// an empty list as an empty object.
func emptyTablesToArrays(fields map[string]json.RawMessage, keys ...string) {
	for _, key := range keys {
		if value, ok := fields[key]; ok && strings.TrimSpace(string(value)) == "{}" {
			fields[key] = json.RawMessage("[]")
		}
	}
}

// pluginsDir is where KOReader looks for plugins in the harness's home.
func (h *Harness) pluginsDir() string {
	return filepath.Join(h.Dir, "home", ".config", "koreader", "plugins")
}

// InstallPlugin unzips a KOReader plugin zip into KOReader's plugins
// folder, replacing any plugin there, as a person does over USB.
func (h *Harness) InstallPlugin(data []byte) error {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return errors.WithStack(err)
	}
	plugins := h.pluginsDir()
	if err := os.MkdirAll(plugins, 0o755); err != nil {
		return errors.WithStack(err)
	}
	for _, f := range reader.File {
		if !strings.HasPrefix(f.Name, "shisho.koplugin/") || strings.Contains(f.Name, "..") {
			return errors.Errorf("unexpected file in the plugin zip: %s", f.Name)
		}
	}
	if err := os.RemoveAll(filepath.Join(plugins, "shisho.koplugin")); err != nil {
		return errors.WithStack(err)
	}
	for _, f := range reader.File {
		if f.FileInfo().IsDir() {
			continue
		}
		dest := filepath.Join(plugins, filepath.FromSlash(f.Name))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return errors.WithStack(err)
		}
		if err := extract(f, dest); err != nil {
			return err
		}
	}
	return nil
}

func extract(f *zip.File, dest string) (err error) {
	in, err := f.Open()
	if err != nil {
		return errors.WithStack(err)
	}
	defer in.Close()
	out, err := os.Create(dest)
	if err != nil {
		return errors.WithStack(err)
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = errors.WithStack(cerr)
		}
	}()
	//nolint:gosec // The plugin zip is Shisho's own, a few kilobytes.
	_, err = io.Copy(out, in)
	return errors.WithStack(err)
}

// parseResult finds the driver's JSON among KOReader's own output. An empty
// Lua table encodes as an object, so a "shown" with nothing in it needs care.
func parseResult(output []byte) (*Result, error) {
	idx := bytes.LastIndex(output, []byte(resultMarker))
	if idx < 0 {
		return nil, errors.New("no result line")
	}
	line := output[idx+len(resultMarker):]
	if nl := bytes.IndexByte(line, '\n'); nl >= 0 {
		line = line[:nl]
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(line, &raw); err != nil {
		return nil, errors.WithStack(err)
	}
	emptyTablesToArrays(raw, "opds")
	if plugin, ok := raw["plugin"]; ok {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(plugin, &fields); err == nil {
			emptyTablesToArrays(fields, "servers", "tools", "menu")
			if raw["plugin"], err = json.Marshal(fields); err != nil {
				return nil, errors.WithStack(err)
			}
		}
	}
	line, err := json.Marshal(raw)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	result := &Result{}
	if err := json.Unmarshal(line, result); err != nil {
		return nil, errors.WithStack(err)
	}
	shown := []string{}
	if err := json.Unmarshal(raw["shown"], &shown); err != nil || shown == nil {
		shown = []string{}
	}
	result.Shown = shown
	encodedShown, err := json.Marshal(shown)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	raw["shown"] = encodedShown
	result.Raw, err = json.MarshalIndent(raw, "", "  ")
	return result, errors.WithStack(err)
}

// bookInContainer returns where the container sees path. A file from
// elsewhere, such as a library, is copied to the books directory byte for byte,
// since a copy hashes the same as the file.
func (h *Harness) bookInContainer(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", errors.WithStack(err)
	}
	if _, err := os.Stat(abs); err != nil {
		// A name in the books directory, like a download's.
		abs = filepath.Join(h.booksDir(), filepath.Base(path))
		if _, statErr := os.Stat(abs); statErr != nil {
			return "", errors.Wrapf(statErr, "no such book: %s", path)
		}
	}
	books, err := filepath.Abs(h.booksDir())
	if err != nil {
		return "", errors.WithStack(err)
	}
	if filepath.Dir(abs) != books {
		if err := os.MkdirAll(books, 0o755); err != nil {
			return "", errors.WithStack(err)
		}
		if err := copyFile(abs, filepath.Join(books, filepath.Base(abs))); err != nil {
			return "", err
		}
	}
	return "/books/" + filepath.Base(abs), nil
}

func copyFile(from, to string) (err error) {
	in, err := os.Open(from)
	if err != nil {
		return errors.WithStack(err)
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return errors.WithStack(err)
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = errors.WithStack(cerr)
		}
	}()
	_, err = io.Copy(out, in)
	return errors.WithStack(err)
}

// containerURL points a URL on this machine at it from inside the container.
func containerURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "0.0.0.0", "::1":
		if port := u.Port(); port != "" {
			u.Host = "host.docker.internal:" + port
		} else {
			u.Host = "host.docker.internal"
		}
	}
	return u.String()
}

// ensureRelease returns the unpacked KOReader for the Docker server's
// architecture, downloading and verifying it the first time.
func (h *Harness) ensureRelease(ctx context.Context) (string, error) {
	arch, err := dockerArchitecture(ctx)
	if err != nil {
		return "", err
	}
	checksum, ok := koreaderChecksums[arch]
	if !ok {
		return "", errors.Errorf("no KOReader release for architecture %s", arch)
	}
	root, err := filepath.Abs(filepath.Join(h.ReleaseDir, koreaderVersion+"-"+arch))
	if err != nil {
		return "", errors.WithStack(err)
	}
	unpacked := filepath.Join(root, "lib", "koreader")
	if _, err := os.Stat(filepath.Join(unpacked, "luajit")); err == nil {
		return unpacked, nil
	}

	if err := os.MkdirAll(filepath.Dir(root), 0o755); err != nil {
		return "", errors.WithStack(err)
	}
	// Unpacked beside its final path, so an interrupted run leaves nothing
	// that looks complete.
	staging, err := os.MkdirTemp(filepath.Dir(root), "unpack-")
	if err != nil {
		return "", errors.WithStack(err)
	}
	defer os.RemoveAll(staging)
	name := fmt.Sprintf("koreader-linux-%s-%s.tar.xz", arch, koreaderVersion)
	archive := filepath.Join(staging, name)
	fmt.Fprintf(os.Stderr, "downloading %s\n", name)
	source := fmt.Sprintf("https://github.com/koreader/koreader/releases/download/%s/%s", koreaderVersion, name)
	if err := download(ctx, source, archive, checksum); err != nil {
		return "", err
	}
	unpack := filepath.Join(staging, "release")
	if err := os.Mkdir(unpack, 0o755); err != nil {
		return "", errors.WithStack(err)
	}
	untar := exec.CommandContext(ctx, "tar", "-xJf", archive, "-C", unpack)
	if out, err := untar.CombinedOutput(); err != nil {
		return "", errors.Wrapf(err, "unpack KOReader: %s", out)
	}
	if err := os.Rename(unpack, root); err != nil {
		return "", errors.WithStack(err)
	}
	return unpacked, nil
}

func dockerArchitecture(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "docker", "version", "--format", "{{.Server.Arch}}").Output()
	if err != nil {
		return "", errors.Wrap(err, "the KOReader harness needs a running Docker")
	}
	switch arch := strings.TrimSpace(string(out)); arch {
	case "amd64":
		return "x86_64", nil
	default:
		return arch, nil
	}
}

func download(ctx context.Context, source, destination, checksum string) (err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return errors.WithStack(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return errors.WithStack(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.Errorf("download %s: %s", source, resp.Status)
	}
	out, err := os.Create(destination)
	if err != nil {
		return errors.WithStack(err)
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = errors.WithStack(cerr)
		}
	}()
	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, hasher), resp.Body); err != nil {
		return errors.WithStack(err)
	}
	if got := hex.EncodeToString(hasher.Sum(nil)); got != checksum {
		return errors.Errorf("download %s: checksum %s, want %s", source, got, checksum)
	}
	return nil
}

// percentArg parses a flag's percentage.
func percentArg(raw string) (*float64, error) {
	if raw == "" {
		return nil, nil
	}
	v, err := strconv.ParseFloat(strings.TrimSuffix(raw, "%"), 64)
	if err != nil {
		return nil, errors.Errorf("invalid percentage %q", raw)
	}
	return &v, nil
}
