package koreader

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// firmwareRequest is one request CrossPoint or CrossInk sent the harness
// (tools/koreaderharness), kept in testdata/firmware with its credentials
// and document replaced.
type firmwareRequest struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Headers map[string]string `json:"headers"`
	Body    json.RawMessage   `json:"body,omitempty"`
}

func loadFirmwareRequest(t *testing.T, name string) firmwareRequest {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "firmware", name+".json"))
	require.NoError(t, err)
	var req firmwareRequest
	require.NoError(t, json.Unmarshal(raw, &req))
	return req
}

// sendFirmware replays req from device, for document, at percentage and
// progress when they're set. The fixtures stand in "DOCUMENT" for the
// document and leave the credential out.
func (f *syncFixture) sendFirmware(device *devices.Device, req firmwareRequest, document, progress string, percentage float64) *httptest.ResponseRecorder {
	f.t.Helper()
	body := ""
	if len(req.Body) > 0 {
		var fields map[string]any
		require.NoError(f.t, json.Unmarshal(req.Body, &fields))
		fields["document"] = document
		if progress != "" {
			fields["progress"] = progress
			fields["percentage"] = percentage
		}
		raw, err := json.Marshal(fields)
		require.NoError(f.t, err)
		body = string(raw)
	}
	r := httptest.NewRequest(req.Method, strings.ReplaceAll(req.Path, "DOCUMENT", document), strings.NewReader(body))
	for name, value := range req.Headers {
		r.Header.Set(name, value)
	}
	r.Header.Set("x-auth-user", f.user.Username)
	r.Header.Set("x-auth-key", md5Hex(device.Credential))
	rec := httptest.NewRecorder()
	f.e.ServeHTTP(rec, r)
	return rec
}

func (f *syncFixture) addCrossPoint(name string) *devices.Device {
	f.t.Helper()
	return f.addDevice(name, devices.DeviceTypeCrossPoint)
}

func (f *syncFixture) addDevice(name, deviceType string) *devices.Device {
	f.t.Helper()
	device, err := f.devices.Create(f.ctx, f.user.ID, name, deviceType)
	require.NoError(f.t, err)
	return device
}

// CrossInk, CrossPoint's fork, shares its sync client: no progress is a 204,
// and its time between syncs is estimated, under its own name.
func TestCrossInk_SyncsAsCrossPointDoes(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	x4 := f.addDevice("X4", devices.DeviceTypeCrossInk)
	file := f.addHandoffEPUB()
	pull := loadFirmwareRequest(t, "crossink-2.1.0-pull")
	push := loadFirmwareRequest(t, "crossink-2.1.0-push")

	assert.Equal(t, http.StatusNoContent, f.sendFirmware(x4, pull, epubHash, "", 0).Code)
	require.Equal(t, http.StatusOK, f.sendFirmware(x4, push, epubHash, betaXPointer, 0.3).Code)
	f.backdatePull(x4, epubHash, 20*time.Minute)
	f.sendFirmware(x4, pull, epubHash, "", 0)
	require.Equal(t, http.StatusOK, f.sendFirmware(x4, push, epubHash, betaXPointer, 0.35).Code)

	sessions := f.sessions(file)
	require.Len(t, sessions, 1)
	assert.False(t, sessions[0].Measured)
	assert.Equal(t, models.ReadingSourceCrossInk, sessions[0].Source)
	assert.Equal(t, x4.ID, *sessions[0].SourceDeviceID)
}

// CrossPoint 2.1.0 reads KOReader's "no progress", an empty object, as a
// position: it takes the missing progress for the text "null" and offers to
// jump to the start. It and CrossInk both read 204 as no progress, which
// KOReader reports as a failed sync, so only their Device type gets it.
func TestCrossPoint_NoProgressIsNoContent(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	a4 := f.addCrossPoint("A4")
	f.addFile(f.lib, models.FileTypeEPUB, epubHash)

	for _, name := range []string{"crosspoint-2.1.0-pull", "crossink-2.1.0-pull"} {
		req := loadFirmwareRequest(t, name)
		for _, document := range []string{epubHash, "00000000000000000000000000000000"} {
			rec := f.sendFirmware(a4, req, document, "", 0)
			assert.Equal(t, http.StatusNoContent, rec.Code, "%s %s: %s", name, document, rec.Body.String())
			assert.Empty(t, rec.Body.String(), name)
		}
	}

	// KOReader keeps its own server's answer.
	rec := f.pull(epubHash)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{}`, rec.Body.String())
}

// A position only another copy's form can hold is no progress for the copy
// the reader has, as for KOReader.
func TestCrossPoint_UntranslatablePositionIsNoContent(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	a4 := f.addCrossPoint("A4")
	file := f.addFile(f.lib, models.FileTypeCBZ, cbzHash)
	require.NoError(t, f.hashes.RecordDocumentHash(f.ctx, file.ID, models.FileTypeEPUB, epubHash))
	require.Equal(t, http.StatusOK, f.push(cbzHash, "20", 0.6).Code)

	rec := f.sendFirmware(a4, loadFirmwareRequest(t, "crosspoint-2.1.0-pull"), epubHash, "", 0)
	assert.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
}

// Each firmware's push, as it sent it, saves the place and comes back to the
// same Device under the name and id it sent.
func TestCrossPoint_PushesRoundTrip(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ push, pull, device, deviceID string }{
		{"crosspoint-2.1.0-push", "crosspoint-2.1.0-pull", "CrossPoint", "crosspoint-reader"},
		{"crosspoint-2.1.0-kosync-push", "crosspoint-2.1.0-pull", "CrossPoint", "crosspoint-reader"},
		{"crossink-2.1.0-push", "crossink-2.1.0-pull", "CrossInk", "crossink-device"},
	} {
		t.Run(tc.push, func(t *testing.T) {
			t.Parallel()
			f := newSyncFixture(t)
			a4 := f.addCrossPoint("A4")
			file := f.addFile(f.lib, models.FileTypeEPUB, epubHash)

			rec := f.sendFirmware(a4, loadFirmwareRequest(t, tc.push), epubHash, xpointer, 0.42)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			assert.Contains(t, rec.Body.String(), `"document":"`+epubHash+`"`)
			assert.Equal(t, models.ReadThroughOutcomeUnderway, f.status(file))

			rec = f.sendFirmware(a4, loadFirmwareRequest(t, tc.pull), epubHash, "", 0)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			var pulled map[string]any
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &pulled))
			assert.Equal(t, xpointer, pulled["progress"])
			assert.InDelta(t, 0.42, pulled["percentage"], 1e-6)
			assert.Equal(t, tc.device, pulled["device"])
			assert.Equal(t, tc.deviceID, pulled["device_id"])
			assert.Contains(t, pulled, "timestamp")
		})
	}
}

// Every CrossPoint sends the same device_id, as every CrossInk does, so a
// second reader gets the first's place under its Device's own name and id in
// Shisho, never the shared one it would take for its own.
func TestCrossPoint_SecondDeviceGetsTheFirstsPlace(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	a4 := f.addCrossPoint("A4")
	other := f.addCrossPoint("X4")
	f.addFile(f.lib, models.FileTypeEPUB, epubHash)

	require.Equal(t, http.StatusOK, f.sendFirmware(a4, loadFirmwareRequest(t, "crosspoint-2.1.0-push"), epubHash, xpointer, 0.42).Code)

	rec := f.sendFirmware(other, loadFirmwareRequest(t, "crosspoint-2.1.0-pull"), epubHash, "", 0)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var pulled ProgressResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &pulled))
	assert.Equal(t, xpointer, pulled.Progress)
	assert.Equal(t, "A4", pulled.Device)
	assert.Equal(t, a4.ID, pulled.DeviceID)
}

// KOReader pulls on opening a book and pushes on closing it, so a pull and
// the push after it bracket a sitting. CrossPoint and CrossInk pull moments
// before they push, in one sync, and send nothing in between, so the
// estimate is the time since the reader's previous sync of the book: when
// the place moved on from where that sync left it, no other reader's place
// came between, and it was recent enough to be one sitting.
func TestCrossPoint_SyncsEstimateTheTimeBetween(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	a4 := f.addCrossPoint("A4")
	file := f.addHandoffEPUB()
	pull := loadFirmwareRequest(t, "crosspoint-2.1.0-pull")
	push := loadFirmwareRequest(t, "crosspoint-2.1.0-push")
	sync := func(percentage float64) {
		t.Helper()
		f.sendFirmware(a4, pull, epubHash, "", 0)
		rec := f.sendFirmware(a4, push, epubHash, betaXPointer, percentage)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	}

	sync(0.3)
	assert.Empty(t, f.sessions(file), "the first sync has nothing to start from")

	f.backdatePull(a4, epubHash, 20*time.Minute)
	sync(0.35)
	sessions := f.sessions(file)
	require.Len(t, sessions, 1)
	assert.False(t, sessions[0].Measured)
	assert.Equal(t, models.ReadingSourceCrossPoint, sessions[0].Source)
	assert.Equal(t, a4.ID, *sessions[0].SourceDeviceID)
	assert.InDelta(t, (20 * time.Minute).Seconds(), sessions[0].EndedAt.Sub(sessions[0].StartedAt).Seconds(), 5)
	assert.InDelta(t, 0.3, sessions[0].StartPercentage, 1e-9)
	assert.InDelta(t, 0.35, sessions[0].EndPercentage, 1e-9)

	f.backdatePull(a4, epubHash, 10*time.Minute)
	sync(0.35)
	assert.Len(t, f.sessions(file), 1, "the same place again is no reading")

	f.backdatePull(a4, epubHash, 2*time.Hour)
	sync(0.4)
	assert.Len(t, f.sessions(file), 1, "a gap that long is the reader put away")

	f.backdatePull(a4, epubHash, 20*time.Minute)
	sync(0.2)
	assert.Len(t, f.sessions(file), 1, "going back is no reading")

	f.backdatePull(a4, epubHash, 20*time.Minute)
	require.Equal(t, http.StatusOK, f.push(epubHash, betaXPointer, 0.5).Code)
	sync(0.55)
	assert.Len(t, f.sessions(file), 1, "the time since another reader's place isn't this one's")

	sync(0.6)
	assert.Len(t, f.sessions(file), 1, "syncs moments apart are no sitting")

	position, err := f.reading.RetrievePosition(f.ctx, f.user.ID, file.ID)
	require.NoError(t, err)
	assert.InDelta(t, 0.6, position.Percentage, 1e-9)
}

// backdateLastPull moves the Device's latest pull of document since its last
// push back by ago, as if it opened the book again then.
func (f *syncFixture) backdateLastPull(device *devices.Device, document string, ago time.Duration) {
	f.t.Helper()
	res, err := f.db.NewUpdate().Model((*models.KOReaderPull)(nil)).
		Set("last_pull_at = ?", time.Now().Add(-ago)).
		Where("device_id = ? AND document = ? AND last_pull_at IS NOT NULL", device.ID, document).Exec(f.ctx)
	require.NoError(f.t, err)
	n, err := res.RowsAffected()
	require.NoError(f.t, err)
	require.Equal(f.t, int64(1), n, "no pull to backdate")
}

// A sync that finds the place unchanged uploads nothing, as opening a book
// and syncing does, so the sitting the next push ends starts from that pull,
// not the last push: the time between held no reading.
func TestCrossPoint_ASittingStartsWhenTheBookWasOpenedAgain(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	a4 := f.addCrossPoint("A4")
	file := f.addFile(f.lib, models.FileTypeEPUB, epubHash)
	pull := loadFirmwareRequest(t, "crosspoint-2.1.0-pull")
	push := loadFirmwareRequest(t, "crosspoint-2.1.0-push")
	sync := func(percentage float64) {
		t.Helper()
		f.sendFirmware(a4, pull, epubHash, "", 0)
		rec := f.sendFirmware(a4, push, epubHash, "/body/DocFragment[3]/body/p[9]/text().0", percentage)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	}

	sync(0.3)
	for _, lastPush := range []time.Duration{80 * time.Minute, 50 * time.Minute} {
		f.backdatePull(a4, epubHash, lastPush)
		f.sendFirmware(a4, pull, epubHash, "", 0)
		f.backdateLastPull(a4, epubHash, 20*time.Minute)
		before := len(f.sessions(file))
		sync(0.3 + float64(before+1)/100)
		sessions := f.sessions(file)
		require.Len(t, sessions, before+1, "a push %s after the last", lastPush)
		assert.WithinDuration(t, time.Now().Add(-20*time.Minute), sessions[before].StartedAt, time.Minute, "from the reopening, %s after the last push", lastPush)
	}
}

// CrossInk's Sync Books pulls every book, pushing only those that moved, so a
// book it only pulled doesn't take another book's time.
func TestCrossInk_SyncBooksKeepsTheSittingOfTheBookThatMoved(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	a4 := f.addDevice("A4", devices.DeviceTypeCrossInk)
	const otherHash = "0f1e2d3c4b5a69788796a5b4c3d2e1f0"
	read := f.addFile(f.lib, models.FileTypeEPUB, epubHash)
	f.addFile(f.lib, models.FileTypeEPUB, otherHash)
	pull := loadFirmwareRequest(t, "crossink-2.1.0-pull")
	push := loadFirmwareRequest(t, "crossink-2.1.0-push")
	for _, document := range []string{otherHash, epubHash} {
		require.Equal(t, http.StatusOK, f.sendFirmware(a4, push, document, "/body/DocFragment[3]/body/p[9]/text().0", 0.1).Code)
	}
	f.backdatePull(a4, otherHash, 2*time.Hour)
	f.backdatePull(a4, epubHash, 20*time.Minute)

	f.sendFirmware(a4, pull, otherHash, "", 0)
	f.sendFirmware(a4, pull, epubHash, "", 0)
	require.Equal(t, http.StatusOK, f.sendFirmware(a4, push, epubHash, "/body/DocFragment[4]/body/p[2]/text().0", 0.2).Code)
	sessions := f.sessions(read)
	require.Len(t, sessions, 1)
	assert.WithinDuration(t, time.Now().Add(-20*time.Minute), sessions[0].StartedAt, time.Minute)
}

// A Device reads one book at a time, so a book's sitting starts no earlier
// than the Device's last sync of another book: the minutes since then went to
// that one, whether or not they made a Reading Session of their own.
func TestCrossPoint_EstimatesDontOverlapAcrossBooks(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	a4 := f.addCrossPoint("A4")
	const otherHash = "0f1e2d3c4b5a69788796a5b4c3d2e1f0"
	first := f.addFile(f.lib, models.FileTypeEPUB, epubHash)
	second := f.addFile(f.lib, models.FileTypeEPUB, otherHash)
	push := loadFirmwareRequest(t, "crosspoint-2.1.0-push")
	sync := func(document string, percentage float64) {
		t.Helper()
		rec := f.sendFirmware(a4, push, document, "/body/DocFragment[3]/body/p[9]/text().0", percentage)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	}

	sync(epubHash, 0.1)
	sync(otherHash, 0.1)
	f.backdatePull(a4, epubHash, 50*time.Minute)
	f.backdatePull(a4, otherHash, 40*time.Minute)
	sync(epubHash, 0.2)
	sessions := f.sessions(first)
	require.Len(t, sessions, 1)
	assert.WithinDuration(t, time.Now().Add(-40*time.Minute), sessions[0].StartedAt, time.Minute, "from the other book's sync, not this one's")

	sync(otherHash, 0.2)
	assert.Empty(t, f.sessions(second), "the first book's sync just now took the time")
}

// A push retried alongside the one it repeats finds the last push already
// moved on, so only one of them records the sitting.
func TestCrossPoint_ARetriedPushCountsOnce(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	a4 := f.addCrossPoint("A4")
	file := f.addFile(f.lib, models.FileTypeEPUB, epubHash)
	push := loadFirmwareRequest(t, "crosspoint-2.1.0-push")
	require.Equal(t, http.StatusOK, f.sendFirmware(a4, push, epubHash, "/body/DocFragment[3]/body/p[9]/text().0", 0.1).Code)
	f.backdatePull(a4, epubHash, 20*time.Minute)
	store := &pullStore{db: f.db, readingService: f.reading}
	previous, err := store.find(f.ctx, a4.ID, epubHash)
	require.NoError(t, err)

	moved, err := store.advance(f.ctx, previous, file.ID, 0.2, time.Now())
	require.NoError(t, err)
	require.True(t, moved)
	moved, err = store.advance(f.ctx, previous, file.ID, 0.2, time.Now())
	require.NoError(t, err)
	assert.False(t, moved, "the other request already moved it on")

	require.NoError(t, store.betweenSyncs(f.ctx, f.user.ID, a4.ID, models.ReadingSourceCrossPoint, epubHash, file.ID, time.Now(), 0.2, true))
	assert.Empty(t, f.sessions(file))
}

// The standard sync sends no time and no finish, so 99% is the end, as for
// KOReader, and going back within the window reopens the book.
func TestCrossPoint_NinetyNinePercentFinishes(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	a4 := f.addCrossPoint("A4")
	file := f.addFile(f.lib, models.FileTypeEPUB, epubHash)
	push := loadFirmwareRequest(t, "crosspoint-2.1.0-push")

	require.Equal(t, http.StatusOK, f.sendFirmware(a4, push, epubHash, "/body/DocFragment[5]/body/p[30]/text().0", 0.9899).Code)
	assert.Equal(t, models.ReadThroughOutcomeUnderway, f.status(file))
	require.Equal(t, http.StatusOK, f.sendFirmware(a4, push, epubHash, "/body/DocFragment[5]/body/p[38]/text().0", FinishedAt).Code)
	assert.Equal(t, models.ReadThroughOutcomeFinished, f.status(file))
	require.Equal(t, http.StatusOK, f.sendFirmware(a4, push, epubHash, xpointer, 0.3).Code)
	assert.Equal(t, models.ReadThroughOutcomeUnderway, f.status(file))
}

// A push is dated when it arrives, since neither firmware sends when it was
// read. An older place that arrives after a newer one from another reader
// wins, moving back or forward alike.
func TestCrossPoint_LatestArrivalWins(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	a4 := f.addCrossPoint("A4")
	file := f.addFile(f.lib, models.FileTypeEPUB, epubHash)
	push := loadFirmwareRequest(t, "crosspoint-2.1.0-push")

	require.Equal(t, http.StatusOK, f.push(epubHash, xpointer, 0.43).Code)
	before := time.Now()
	require.Equal(t, http.StatusOK, f.sendFirmware(a4, push, epubHash, "/body/DocFragment[3]/body/p[9]/text().0", 0.45).Code)
	position, err := f.reading.RetrievePosition(f.ctx, f.user.ID, file.ID)
	require.NoError(t, err)
	assert.InDelta(t, 0.45, position.Percentage, 1e-9)
	assert.False(t, position.OccurredAt.Before(before.Truncate(time.Second)), "dated on arrival, not earlier")

	require.Equal(t, http.StatusOK, f.sendFirmware(a4, push, epubHash, "/body/DocFragment[2]/body/p[1]/text().0", 0.2).Code)
	position, err = f.reading.RetrievePosition(f.ctx, f.user.ID, file.ID)
	require.NoError(t, err)
	assert.InDelta(t, 0.2, position.Percentage, 1e-9, "a deliberate move back is kept")
}

// Both firmware probe for their extensions under the sync server's address
// before using them. Shisho offers none of them yet, so each probe finds
// nothing and the firmware keeps to the standard sync.
func TestCrossPoint_ExtensionsAreNotOffered(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	a4 := f.addCrossPoint("A4")
	f.addFile(f.lib, models.FileTypeEPUB, epubHash)

	for _, probe := range []struct{ method, path string }{
		// CrossPoint's Bookmark and session sync asks for sync_version 2.
		{http.MethodGet, "/koreader/api/v1/bookmarks/" + epubHash + "?cursor=0&limit=1"},
		// CrossInk's reading stats, batched positions, and position feed.
		{http.MethodGet, "/koreader/api/v1/stats/summary"},
		{http.MethodPut, "/koreader/api/v1/stats/sessions"},
		{http.MethodPut, "/koreader/api/v1/progress/batch"},
		{http.MethodGet, "/koreader/api/v1/progress/changes?since=0&limit=1"},
		{http.MethodGet, "/koreader/api/v1/clippings/" + epubHash + "?cursor=0&limit=1"},
	} {
		req := firmwareRequest{Method: probe.method, Path: probe.path, Headers: map[string]string{"Accept": "application/vnd.koreader.v1+json"}}
		if probe.method == http.MethodPut {
			req.Body = json.RawMessage(`{}`)
		}
		rec := f.sendFirmware(a4, req, epubHash, "", 0)
		assert.Equal(t, http.StatusNotFound, rec.Code, "%s %s: %s", probe.method, probe.path, rec.Body.String())
		assert.NotContains(t, rec.Body.String(), "sync_version", probe.path)
	}
}

// The same credential signs in to OPDS and sync, and a wrong one is refused
// with the protocol's 401, which both firmware report as a rejected login.
func TestCrossPoint_Auth(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	a4 := f.addCrossPoint("A4")

	auth := loadFirmwareRequest(t, "crosspoint-2.1.0-auth")
	rec := f.sendFirmware(a4, auth, "", "", 0)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"authorized":"OK"}`, rec.Body.String())
	assert.Eventually(t, func() bool {
		device, err := f.devices.Retrieve(f.ctx, f.user.ID, a4.ID)
		return err == nil && device.SyncLastConnectedAt != nil
	}, 5*time.Second, 10*time.Millisecond, "Authenticate records the sync server's connection")

	rec = f.serve(http.MethodGet, "/koreader/users/auth", f.user.Username, a4.Credential+"x", "")
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Contains(t, rec.Body.String(), `"message"`)
}

// A KOReader Device that synced through the plugin ignores progress sync, so
// as not to count its reading twice. Changed to CrossPoint, it has no plugin,
// so its pushes are saved.
func TestCrossPoint_FormerPluginDeviceSaves(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	file := f.addFile(f.lib, models.FileTypeEPUB, epubHash)
	synced := time.Now().Add(-time.Hour)
	f.device.PluginLastSyncedAt = &synced
	_, err := f.db.NewUpdate().Model(f.device).Column("plugin_last_synced_at").WherePK().Exec(f.ctx)
	require.NoError(t, err)
	crosspoint := devices.DeviceTypeCrossPoint
	device, err := f.devices.Update(f.ctx, f.user.ID, f.device.ID, devices.UpdateDeviceOptions{DeviceType: &crosspoint})
	require.NoError(t, err)

	rec := f.sendFirmware(device, loadFirmwareRequest(t, "crosspoint-2.1.0-push"), epubHash, xpointer, 0.42)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	position, err := f.reading.RetrievePosition(f.ctx, f.user.ID, file.ID)
	require.NoError(t, err)
	assert.InDelta(t, 0.42, position.Percentage, 1e-9)
}

// A KOReader pull starts a sitting that the next push ends. A pull made
// before the Device became a CrossPoint and back isn't the start of anything
// pushed after, so that push records no Reading Session.
func TestCrossPoint_TypeChangeEndsPendingSittings(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	file := f.addHandoffEPUB()
	require.Equal(t, http.StatusOK, f.push(epubHash, betaXPointer, 0.3).Code)
	f.agePushes()
	require.Equal(t, http.StatusOK, f.pull(epubHash).Code)
	f.backdatePull(f.device, epubHash, time.Hour)

	for _, deviceType := range []string{devices.DeviceTypeCrossPoint, devices.DeviceTypeKOReader} {
		_, err := f.devices.Update(f.ctx, f.user.ID, f.device.ID, devices.UpdateDeviceOptions{DeviceType: &deviceType})
		require.NoError(t, err)
	}
	require.Equal(t, http.StatusOK, f.push(epubHash, betaXPointer, 0.4).Code)

	assert.Empty(t, f.sessions(file))
}
