//go:build koreaderharness && pocketfirmware

package main

import (
	"bufio"
	"crypto/md5" //nolint:gosec // The sync protocol's.
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/lists"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// firmwareDir holds the host builds of the CrossPoint and CrossInk 2.1.0
// sync clients that tools/pocketcompat/client/build.sh makes.
var firmwareDir = filepath.Join("..", "..", "tmp", "pocket", "compat")

// fixturesDir holds the requests the firmware sent, which pkg/koreader's
// tests replay. POCKET_UPDATE_FIXTURES=1 writes them again.
var fixturesDir = filepath.Join("..", "..", "pkg", "koreader", "testdata", "firmware")

// firmware is one reader running CrossPoint's or CrossInk's sync client with
// a Device's credential and a Server Type setting.
type firmware struct {
	s          *scenario
	name       string
	device     *devices.Device
	password   string
	serverType string
	capture    string
	sd         string
}

func (s *scenario) firmware(name string, device *devices.Device) *firmware {
	return &firmware{s: s, name: name, device: device, password: device.Credential, serverType: "crosspoint", sd: s.t.TempDir()}
}

// clientResult is what one run of the client printed.
type clientResult struct {
	Result     string  `json:"result"`
	HTTP       int     `json:"http"`
	Progress   string  `json:"progress"`
	Percentage float64 `json:"percentage"`
	Device     string  `json:"device"`
	DeviceID   string  `json:"device_id"`
	Timestamp  int64   `json:"timestamp"`
	Hash       string  `json:"hash"`
}

func (f *firmware) run(args ...string) clientResult {
	f.s.t.Helper()
	cmd := exec.CommandContext(f.s.ctx, filepath.Join(firmwareDir, f.name), args...)
	cmd.Env = append(os.Environ(),
		"POCKET_URL="+f.s.url+"/koreader",
		"POCKET_USER="+f.s.user.Username,
		"POCKET_PASSWORD="+f.password,
		"POCKET_SERVER_TYPE="+f.serverType,
		"POCKET_CAPTURE="+f.capture,
		"POCKET_SD="+f.sd,
		"POCKET_TITLE="+testgen.MarkedEPUBTitle,
		"POCKET_AUTHORS=Shisho Fixtures",
	)
	out, err := cmd.Output()
	require.NoError(f.s.t, err, "%s %v: %s", f.name, args, out)
	var result clientResult
	require.NoError(f.s.t, json.Unmarshal(out, &result), "%s", out)
	return result
}

func (f *firmware) auth() clientResult { return f.run("auth") }
func (f *firmware) pull(document string) clientResult {
	return f.run("pull", document)
}

func (f *firmware) push(document, progress string, percentage float64) clientResult {
	return f.run("push", document, progress, fmt.Sprint(percentage))
}

// hash puts the file on the reader's SD card, as its OPDS browser saves a
// download, and returns the firmware's Binary document hash of it.
func (f *firmware) hash(path string) string {
	f.s.t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(f.s.t, err)
	require.NoError(f.s.t, os.WriteFile(filepath.Join(f.sd, "book.epub"), data, 0o600))
	hash := f.run("hash", "/book.epub").Hash
	require.NotEmpty(f.s.t, hash, "%s couldn't open %s", f.name, path)
	return hash
}

// addMarkedBook adds the marked EPUB to the library and scans it in.
func (s *scenario) addMarkedBook() *models.File {
	s.t.Helper()
	dir := filepath.Join(s.library, testgen.MarkedEPUBTitle)
	require.NoError(s.t, os.MkdirAll(dir, 0o755))
	testgen.GenerateMarkedEPUB(s.t, dir, testgen.MarkedEPUBTitle+".epub")
	require.NoError(s.t, s.worker.ProcessScanJob(s.ctx, nil, s.jobLog))
	var libraryID int
	require.NoError(s.t, s.db.NewSelect().Model((*models.Library)(nil)).Column("l.id").Limit(1).Scan(s.ctx, &libraryID))
	job := &models.Job{Type: models.JobTypeHashGeneration, DataParsed: &models.JobHashGenerationData{LibraryID: libraryID}}
	require.NoError(s.t, s.worker.ProcessHashGenerationJob(s.ctx, job, s.jobLog))
	file := &models.File{}
	err := s.db.NewSelect().Model(file).Where("f.filepath LIKE ?", "%"+testgen.MarkedEPUBTitle+".epub").Scan(s.ctx)
	require.NoError(s.t, err)
	return file
}

// downloadAs fetches title over OPDS as device, as the firmware's OPDS browser
// does with the same credential, and returns where it saved the copy.
func (s *scenario) downloadAs(device *devices.Device, title string) string {
	s.t.Helper()
	target, err := findAcquisition(s.ctx, s.url, s.user.Username, device.Credential, title)
	require.NoError(s.t, err)
	req, err := http.NewRequestWithContext(s.ctx, http.MethodGet, target, nil)
	require.NoError(s.t, err)
	req.SetBasicAuth(s.user.Username, device.Credential)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(s.t, err)
	defer resp.Body.Close()
	require.Equal(s.t, http.StatusOK, resp.StatusCode)
	path := filepath.Join(s.t.TempDir(), "book.epub")
	out, err := os.Create(path)
	require.NoError(s.t, err)
	_, err = io.Copy(out, resp.Body)
	require.NoError(s.t, err)
	require.NoError(s.t, out.Close())
	return path
}

func (s *scenario) position(file *models.File) *models.ReadingPosition {
	s.t.Helper()
	position, err := s.reading.RetrievePosition(s.ctx, s.user.ID, file.ID)
	require.NoError(s.t, err)
	require.NotNil(s.t, position)
	return position
}

// sessions returns the Reading Sessions the Devices recorded in the File.
func (s *scenario) sessions(file *models.File, devices ...*devices.Device) []*models.ReadingSession {
	s.t.Helper()
	ids := make([]string, len(devices))
	for i, device := range devices {
		ids[i] = device.ID
	}
	var sessions []*models.ReadingSession
	err := s.db.NewSelect().Model(&sessions).
		Where("rs.file_id = ? AND rs.source_device_id IN (?)", file.ID, bun.List(ids)).
		Order("rs.started_at").Scan(s.ctx)
	require.NoError(s.t, err)
	return sessions
}

// backdateSync moves the Device's last sync of document ago into the past,
// so its next one is a sitting later rather than moments after.
func (s *scenario) backdateSync(device *devices.Device, document string, ago time.Duration) {
	s.t.Helper()
	res, err := s.db.NewUpdate().Model((*models.KOReaderPull)(nil)).
		Set("pulled_at = ?", time.Now().Add(-ago)).
		Where("device_id = ? AND document = ?", device.ID, document).Exec(s.ctx)
	require.NoError(s.t, err)
	n, err := res.RowsAffected()
	require.NoError(s.t, err)
	require.Equal(s.t, int64(1), n, "no sync to backdate")
}

// CrossPoint and CrossInk 2.1.0, each with its own Device and the same
// credential for OPDS and sync, download the marked EPUB and hand its place
// to each other and to KOReader, through their own unmodified sync clients.
func TestPocketFirmware(t *testing.T) {
	s := newScenario(t)
	marked := s.addMarkedBook()
	a4, err := s.devices.Create(s.ctx, s.user.ID, "A4", devices.DeviceTypeCrossPoint)
	require.NoError(t, err)
	x4, err := s.devices.Create(s.ctx, s.user.ID, "X4", devices.DeviceTypeCrossPoint)
	require.NoError(t, err)
	crosspoint := s.firmware("CrossPoint", a4)
	crossink := s.firmware("CrossInk", x4)

	// OPDS: the Device's credential and no other; EPUB only, so no comic;
	// and a Device scoped to a List sees only its List.
	_, err = findAcquisition(s.ctx, s.url, s.user.Username, "wrong", testgen.MarkedEPUBTitle)
	require.ErrorContains(t, err, "401")
	_, err = findAcquisition(s.ctx, s.url, s.user.Username, a4.Credential, "Comic")
	require.ErrorContains(t, err, "no book titled", "a Device that opens only EPUB lists no comic")
	_, err = findAcquisition(s.ctx, s.url, s.user.Username, s.device.Credential, "Comic")
	require.NoError(t, err, "KOReader still gets it")
	listService := lists.NewService(s.db)
	list, err := listService.CreateList(s.ctx, lists.CreateListOptions{UserID: s.user.ID, Name: "Pocket"})
	require.NoError(t, err)
	require.NoError(t, listService.AddBooks(s.ctx, lists.AddBooksOptions{ListID: list.ID, BookIDs: []int{marked.BookID}, AddedByUserID: s.user.ID}))
	x4, err = s.devices.Update(s.ctx, s.user.ID, x4.ID, devices.UpdateDeviceOptions{Scope: &devices.Scope{Type: devices.ScopeList, ListID: &list.ID}})
	require.NoError(t, err)
	_, err = findAcquisition(s.ctx, s.url, s.user.Username, x4.Credential, "Long Book")
	require.ErrorContains(t, err, "no book titled", "a Book outside the Device's scope isn't listed")

	// Each downloads the Generated File, which the firmware's own document
	// hash, Binary in its Document Matching setting, finds in Shisho.
	a4Copy := s.downloadAs(a4, testgen.MarkedEPUBTitle)
	x4Copy := s.downloadAs(x4, testgen.MarkedEPUBTitle)
	document := crosspoint.hash(a4Copy)
	require.Equal(t, document, crossink.hash(x4Copy), "both Devices get the same copy")
	s.requireMapped(document, marked, models.FileTypeEPUB)
	require.NotEqual(t, crosspoint.hash(marked.Filepath), document, "the copy is a Generated File, not the Original File")

	// Sign-in takes the Device's credential and refuses any other.
	for _, fw := range []*firmware{crosspoint, crossink} {
		assert.Equal(t, "ok", fw.auth().Result, fw.name)
		wrong := *fw
		wrong.password = "wrong"
		assert.Equal(t, "auth-failed", wrong.auth().Result, fw.name)
	}

	// With no place saved yet, both find none, not a place at the start.
	for _, fw := range []*firmware{crosspoint, crossink} {
		for _, serverType := range []string{"crosspoint", "kosync"} {
			fw.serverType = serverType
			empty := fw.pull(document)
			assert.Equal(t, "no-remote-progress", empty.Result, "%s %s", fw.name, serverType)
			assert.Equal(t, http.StatusNoContent, empty.HTTP, "%s %s", fw.name, serverType)
		}
		fw.serverType = "crosspoint"
	}

	// KOReader lays out the same copy and names places in it, as each
	// firmware does in its own layout.
	kobo := filepath.Base(a4Copy)
	s.login(a4Copy)
	thirty, forty, fifty := 30.0, 40.0, 50.0
	at30 := s.run(Args{Command: "goto", File: kobo, Percent: &thirty})
	at40 := s.run(Args{Command: "goto", File: kobo, Percent: &forty})
	at50 := s.run(Args{Command: "goto", File: kobo, Percent: &fifty})
	require.Equal(t, document, at30.Hash, "KOReader's hash of the copy agrees")

	// The A4 saves a place and the X4, the second Device, gets it under the
	// A4's name, and the other way round.
	require.Equal(t, "ok", crosspoint.push(document, at30.Progress, at30.Percentage).Result)
	got := crossink.pull(document)
	require.Equal(t, "ok", got.Result)
	assert.Equal(t, at30.Progress, got.Progress)
	assert.Equal(t, "A4", got.Device)
	assert.Equal(t, a4.ID, got.DeviceID)
	assert.Positive(t, got.Timestamp)
	require.Equal(t, "ok", crossink.push(document, at40.Progress, at40.Percentage).Result)
	got = crosspoint.pull(document)
	assert.Equal(t, at40.Progress, got.Progress)
	assert.Equal(t, "X4", got.Device)

	// Its own place comes back as it sent it, so it knows the place as its own.
	own := crossink.pull(document)
	assert.Equal(t, "CrossInk", own.Device)
	assert.Equal(t, "crossink-device", own.DeviceID)

	// KOReader picks up the X4's place, and its next place reaches the A4.
	pulled := s.run(Args{Command: "pull", File: kobo, Mode: "interactive"})
	assert.Equal(t, at40.Progress, pulled.Progress, "shown: %v", pulled.Shown)
	s.run(Args{Command: "goto", File: kobo, Percent: &fifty})
	s.run(Args{Command: "push", File: kobo})
	got = crosspoint.pull(document)
	assert.Equal(t, at50.Progress, got.Progress)
	assert.Equal(t, "Harness KOReader", got.Device)

	// Moving back is kept: the latest push wins, whatever its percentage.
	require.Equal(t, "ok", crosspoint.push(document, at30.Progress, at30.Percentage).Result)
	assert.Equal(t, at30.Progress, *s.position(marked).XPointer)

	// A push sent twice changes nothing more than once. Neither sync moved
	// the place on from the A4's last one, so neither estimates any time.
	before := s.outcome(marked)
	require.Equal(t, "ok", crosspoint.push(document, at30.Progress, at30.Percentage).Result)
	assert.Equal(t, before, s.outcome(marked))
	assert.Empty(t, s.sessions(marked, a4, x4))

	// With the server unreachable, the push fails and nothing changes; the
	// next sync sends it.
	s.down()
	assert.Equal(t, "network-error", crosspoint.push(document, at40.Progress, at40.Percentage).Result)
	s.up()
	s.backdateSync(a4, document, 10*time.Minute)
	assert.Equal(t, at30.Progress, *s.position(marked).XPointer)
	require.Equal(t, "ok", crosspoint.push(document, at40.Progress, at40.Percentage).Result)
	assert.Equal(t, at40.Progress, *s.position(marked).XPointer)

	// 99% finishes the book, as for KOReader's own sync.
	ninetyEight, hundred := 98.0, 100.0
	near := s.run(Args{Command: "goto", File: kobo, Percent: &ninetyEight})
	end := s.run(Args{Command: "goto", File: kobo, Percent: &hundred})
	s.backdateSync(a4, document, 10*time.Minute)
	require.Equal(t, "ok", crosspoint.push(document, near.Progress, 0.98).Result)
	assert.Equal(t, models.ReadThroughOutcomeUnderway, s.outcome(marked))
	s.backdateSync(a4, document, 10*time.Minute)
	require.Equal(t, "ok", crosspoint.push(document, end.Progress, 0.99).Result)
	assert.Equal(t, models.ReadThroughOutcomeFinished, s.outcome(marked))

	// Each sync that moved the A4's own place on from its last one, a sitting
	// after it, estimates the time between: 30 to 40, 40 to 98, and 98 to 99.
	// The syncs that followed another reader's place estimate none.
	estimated := s.sessions(marked, a4, x4)
	require.Len(t, estimated, 3)
	for _, session := range estimated {
		assert.False(t, session.Measured)
		assert.Equal(t, models.ReadingSourceCrossPoint, session.Source)
		assert.Equal(t, a4.ID, *session.SourceDeviceID)
	}
	assert.InDelta(t, at30.Percentage, estimated[0].StartPercentage, 0.0001)
	assert.InDelta(t, 0.99, estimated[2].EndPercentage, 0.001)

	// Neither firmware finds the extensions it probes for.
	for _, probe := range []string{
		"/koreader/api/v1/bookmarks/" + document + "?cursor=0&limit=1",
		"/koreader/api/v1/stats/summary",
		"/koreader/api/v1/progress/changes?since=0&limit=1",
	} {
		req, err := http.NewRequestWithContext(s.ctx, http.MethodGet, s.url+probe, nil)
		require.NoError(t, err)
		req.Header.Set("x-auth-user", s.user.Username)
		req.Header.Set("x-auth-key", md5Hex(a4.Credential))
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		require.NoError(t, err)
		assert.Equal(t, http.StatusNotFound, resp.StatusCode, probe)
		assert.NotContains(t, string(body), "sync_version", probe)
	}

	s.checkFixtures(document, crosspoint, crossink)
}

// checkFixtures records a sync from each firmware and Server Type and
// compares what it sent with pkg/koreader's fixtures, credentials and
// document replaced.
func (s *scenario) checkFixtures(document string, crosspoint, crossink *firmware) {
	s.t.Helper()
	type want struct {
		name, serverType, op string
		args                 []string
		fw                   *firmware
	}
	progress := "/body/DocFragment[3]/body/p[7]/text().0"
	for _, w := range []want{
		{"crosspoint-2.1.0-auth", "crosspoint", "auth", nil, crosspoint},
		{"crosspoint-2.1.0-pull", "crosspoint", "pull", []string{document}, crosspoint},
		{"crosspoint-2.1.0-push", "crosspoint", "push", []string{document, progress, "0.42"}, crosspoint},
		{"crosspoint-2.1.0-kosync-push", "kosync", "push", []string{document, progress, "0.42"}, crosspoint},
		{"crossink-2.1.0-pull", "crosspoint", "pull", []string{document}, crossink},
		{"crossink-2.1.0-push", "crosspoint", "push", []string{document, progress, "0.42"}, crossink},
	} {
		path := filepath.Join(s.t.TempDir(), w.name+".jsonl")
		w.fw.serverType = w.serverType
		w.fw.capture = path
		w.fw.run(append([]string{w.op}, w.args...)...)
		w.fw.capture = ""
		sent := readCapture(s.t, path)
		require.Len(s.t, sent, 1, w.name)
		got := sanitizeRequest(s.t, sent[0], s.url, document)
		fixture := filepath.Join(fixturesDir, w.name+".json")
		if os.Getenv("POCKET_UPDATE_FIXTURES") == "1" {
			require.NoError(s.t, os.WriteFile(fixture, got, 0o644))
			continue
		}
		recorded, err := os.ReadFile(fixture)
		require.NoError(s.t, err, "run with POCKET_UPDATE_FIXTURES=1 to record %s", w.name)
		assert.JSONEq(s.t, string(recorded), string(got), "%s no longer matches what the firmware sends", w.name)
	}
}

func readCapture(t *testing.T, path string) []map[string]any {
	t.Helper()
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()
	var out []map[string]any
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		var line map[string]any
		require.NoError(t, json.Unmarshal(scanner.Bytes(), &line))
		out = append(out, line)
	}
	require.NoError(t, scanner.Err())
	return out
}

// sanitizeRequest keeps a captured request as pkg/koreader's tests replay it:
// the path under the server, the headers but the credential, and the body
// with "DOCUMENT" for the document.
func sanitizeRequest(t *testing.T, sent map[string]any, server, document string) []byte {
	t.Helper()
	raw, ok := sent["url"].(string)
	require.True(t, ok)
	parsed, err := url.Parse(strings.TrimPrefix(raw, server))
	require.NoError(t, err)
	path := strings.ReplaceAll(parsed.Path, document, "DOCUMENT")
	if parsed.RawQuery != "" {
		path += "?" + parsed.RawQuery
	}
	headers := map[string]any{}
	for name, value := range sent["headers"].(map[string]any) {
		switch strings.ToLower(name) {
		case "x-auth-user", "x-auth-key", "authorization":
			continue
		}
		headers[name] = value
	}
	out := map[string]any{"method": sent["method"], "path": path, "headers": headers}
	if body, ok := sent["body"].(map[string]any); ok {
		body["document"] = "DOCUMENT"
		out["body"] = body
	}
	encoded, err := json.MarshalIndent(out, "", "  ")
	require.NoError(t, err)
	return append(encoded, '\n')
}

// md5Hex is the sync key for a password, as both firmware send it.
func md5Hex(s string) string {
	sum := md5.Sum([]byte(s)) //nolint:gosec // The sync protocol's.
	return hex.EncodeToString(sum[:])
}
