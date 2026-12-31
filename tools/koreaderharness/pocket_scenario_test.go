//go:build koreaderharness && pocket

package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/fingerprint"
	"github.com/shishobooks/shisho/pkg/koreaderplugin"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reflowable"
	"github.com/stretchr/testify/require"
)

// TestPocketHandoff uses a test-only Go adapter for the existing plugin wire
// format. The desktop process owns pagination, the clock and the journal.
func TestPocketHandoff(t *testing.T) {
	t.Parallel()
	t.Run("sleep", func(t *testing.T) { pocketHandoff(t, false, false) })
	t.Run("power loss", func(t *testing.T) { pocketHandoff(t, true, false) })
	t.Run("two offline days", func(t *testing.T) { pocketHandoff(t, true, true) })
}

func pocketHandoff(t *testing.T, interrupted, previousDay bool) {
	t.Helper()
	s := newScenario(t)
	since := time.Now().Add(-48 * time.Hour)
	dev, err := s.devices.Create(s.ctx, s.user.ID, "Pocket", devices.DeviceTypeKOReader)
	require.NoError(t, err)
	_, err = s.db.NewUpdate().Model((*devices.Device)(nil)).Set("created_at = ?", since).Where("id = ?", dev.ID).Exec(s.ctx)
	require.NoError(t, err)
	code, err := s.devices.GenerateShortURL(s.ctx, s.user.ID, dev.ID)
	require.NoError(t, err)
	var auth koreaderplugin.SignInResponse
	link := &pocketLink{}
	client := &http.Client{Transport: link, Timeout: 5 * time.Second}
	send := func(route string, payload, answer any) error {
		t.Helper()
		body, err := json.Marshal(payload)
		require.NoError(t, err)
		req, err := http.NewRequestWithContext(s.ctx, http.MethodPost, s.url+"/koreader/plugin/"+route, bytes.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(koreaderplugin.HeaderPluginProtocol, strconv.Itoa(koreaderplugin.Protocol))
		req.Header.Set(koreaderplugin.HeaderPluginVersion, "pocket-probe")
		if auth.Credential != "" {
			req.SetBasicAuth(auth.Username, auth.Credential)
		}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode, route)
		return json.NewDecoder(resp.Body).Decode(answer)
	}
	post := func(route string, payload, answer any) {
		t.Helper()
		require.NoError(t, send(route, payload, answer))
	}
	post("pair", koreaderplugin.PairPayload{Code: code.ShortCode}, &auth)
	require.Equal(t, dev.ID, auth.DeviceID)
	catalog := func() (string, error) {
		return findAcquisitionWithClient(s.ctx, client, s.url, auth.Username, auth.Credential, "Long Book")
	}
	link.offline = true
	_, err = catalog()
	require.ErrorIs(t, err, syscall.ENETUNREACH)
	link.offline = false
	target, err := catalog()
	require.NoError(t, err)
	req, err := http.NewRequestWithContext(s.ctx, http.MethodGet, target, nil)
	require.NoError(t, err)
	req.SetBasicAuth(auth.Username, auth.Credential)
	// Interrupt a real file transfer after its headers and first bytes.
	link.cutDownload = true
	partial, err := client.Do(req)
	require.NoError(t, err)
	n, err := io.Copy(io.Discard, partial.Body)
	require.NoError(t, partial.Body.Close())
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	require.Equal(t, int64(128), n)
	link.cutDownload = false
	resp, err := client.Do(req.Clone(s.ctx))
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	dir := t.TempDir()
	path := filepath.Join(dir, "long.epub")
	f, err := os.Create(path)
	require.NoError(t, err)
	_, err = io.Copy(f, resp.Body)
	require.NoError(t, err)
	require.NoError(t, f.Close())
	document, err := fingerprint.ComputeKOReaderPartialMD5(path)
	require.NoError(t, err)
	require.Equal(t, document, s.downloadOPDS("Long Book", "long.epub").Hash)
	s.signInPlugin(since)
	book, err := reflowable.Open(s.ctx, path, models.FileTypeEPUB, models.FileTypeEPUB)
	require.NoError(t, err)

	drive := func(at int64, commands string) pocketFrame {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "../../tmp/pocket/reader", "--headless", "--file", path, "--state", dir, "--start", strconv.FormatInt(at, 10))
		cmd.Stdin = strings.NewReader(commands + "\n")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
		lines := bytes.Split(bytes.TrimSpace(out), []byte("\n"))
		var p pocketFrame
		require.NoError(t, json.Unmarshal(lines[len(lines)-1], &p))
		return p
	}
	start := since.Add(47 * time.Hour).Unix()
	seconds := 37
	if interrupted {
		seconds = 30
	}
	var batch koreaderplugin.UploadPayload
	var xp string
	var results []error
	var pull koreaderplugin.PullResponse
	sync := func(f pocketFrame) bool {
		if !f.Pending {
			pull = koreaderplugin.PullResponse{}
			err := send("pull", koreaderplugin.PullPayload{Clock: time.Now().Unix(), Documents: []string{document}}, &pull)
			results = append(results, err)
			return err == nil
		}
		// Build every attempt from the journal, including the first request
		// after a cold start. This fixture has one outstanding position.
		require.NotEmpty(t, f.Rows)
		raw, offsets := longChapter(t, path, f.Chapter-1)
		here := reflowable.Place{Spine: f.Chapter - 1, Offset: offsets[f.Anchor], Exact: true}
		text, err := os.ReadFile(filepath.Join(dir, "screen.txt"))
		require.NoError(t, err)
		require.NotEmpty(t, text)
		require.True(t, strings.HasPrefix(raw[here.Offset:], strings.SplitN(string(text), "\n", 2)[0]), "wrong passage at %d", here.Offset)
		xp = book.XPointer(here)
		fraction := float64(here.Offset) / float64(len(raw))
		percentage := (float64(here.Spine) + fraction) / float64(f.Chapters)
		event := koreaderplugin.EventPayload{ID: fmt.Sprintf("train-%d", f.LastStart), Document: document, Type: koreaderplugin.PluginEventPosition, At: f.LastStart + int64(f.LastDuration), Progress: xp, Percentage: &percentage}
		for i := range f.Rows {
			f.Rows[i].Document = document
		}
		batch = koreaderplugin.UploadPayload{Clock: time.Now().Unix(), Events: []koreaderplugin.EventPayload{event}, Pages: f.Rows}
		var reply koreaderplugin.UploadResponse
		err = send("upload", batch, &reply)
		results = append(results, err)
		return err == nil && reply.Pages == len(batch.Pages) && len(reply.Events) == 1 && reply.Events[0] == batch.Events[0].ID
	}
	wantSessions, wantSeconds := 1, seconds
	const day = 24 * 60 * 60
	if previousDay {
		link.offline = true
		first := drive(start-day, "chapter 4\nwait 19\nnext\nwait 23\nprev\ntext\nsleep")
		require.True(t, first.Pending)
		wantSessions++
		wantSeconds += 42
	}
	reader := startPocket(t, path, dir, start, sync)
	require.Len(t, results, 1)
	if previousDay {
		require.ErrorIs(t, results[0], syscall.ENETUNREACH)
	} else {
		require.NoError(t, results[0])
	}
	link.offline = true
	reader.step("chapter 4")
	reader.step("next")
	reader.step("text")
	away := reader.step("wait 37")
	if interrupted {
		// EOF abandons the open visit. Reboot ten minutes later, still offline.
		reader.close()
		reader = startPocket(t, path, dir, start+600, sync)
		require.ErrorIs(t, results[len(results)-1], syscall.ENETUNREACH)
	}
	asleep := reader.step("sleep")
	require.True(t, asleep.Sleeping)
	require.Equal(t, start, asleep.LastStart)
	require.Equal(t, seconds, asleep.LastDuration)
	require.Equal(t, wantSeconds, asleep.Seconds)
	require.True(t, asleep.Pending)
	require.Equal(t, away.Anchor, asleep.Anchor)
	require.Equal(t, away.Chapter, asleep.Chapter)
	require.Equal(t, away.Page, asleep.Page)
	require.Equal(t, 900, asleep.Retry)
	require.ErrorIs(t, results[len(results)-1], syscall.ENETUNREACH)
	require.Empty(t, s.pluginSessions())
	require.Equal(t, http.StatusOK, s.getStatus("/health"), "only the pocket reader is offline")

	// After returning home the radio works but the server is unreachable.
	// No explicit sync command or wake is sent for the rest of the trip.
	atSleep := len(results)
	link.offline = false
	link.timeout = true
	reader.step("wait 899")
	require.Len(t, results, atSleep)
	require.Equal(t, 1800, reader.step("wait 1").Retry)
	require.Len(t, results, atSleep+1)
	require.ErrorIs(t, results[atSleep], context.DeadlineExceeded)
	require.Empty(t, s.pluginSessions())
	link.timeout = false
	if interrupted {
		reader.step("low")
		require.Zero(t, reader.step("wait 7200").Retry)
		require.Len(t, results, atSleep+1)
		require.Equal(t, 1800, reader.step("charged").Retry)
	}
	// The server commits, but the reader never sees its acknowledgment.
	link.loseNextReply = true
	lost := reader.step("wait 1800")
	require.True(t, lost.Pending)
	require.Equal(t, 3600, lost.Retry)
	require.Len(t, results, atSleep+2)
	require.ErrorIs(t, results[atSleep+1], io.ErrUnexpectedEOF)
	require.Len(t, s.pluginSessions(), wantSessions)
	done := reader.step("wait 3600")
	require.True(t, done.Sleeping)
	require.False(t, done.Pending)
	require.Equal(t, 3, done.Attempts)
	require.Zero(t, done.Retry)
	require.Len(t, results, atSleep+3)
	require.NoError(t, results[atSleep+2])
	reader.step("wait 86400")
	require.Len(t, results, atSleep+3)
	var ack koreaderplugin.UploadResponse
	sessions := s.pluginSessions()
	require.Len(t, sessions, wantSessions)
	if previousDay {
		require.Equal(t, 42, sessions[0].Duration)
		require.Equal(t, start-day, sessions[0].StartedAt.Unix())
	}
	require.Equal(t, seconds, sessions[wantSessions-1].Duration)
	require.Equal(t, start, sessions[wantSessions-1].StartedAt.Unix())

	opened := s.run(Args{Command: "plugin-open", File: "long.epub", Online: true, View: "scroll", Confirm: true})
	require.Equal(t, paragraph(t, xp), paragraph(t, opened.Progress), "%v", opened.Shown)
	back := s.run(Args{Command: "plugin-open", File: "long.epub", Online: true, Confirm: true, XPointer: "/body/DocFragment[6]/body/p[12]/text().100", SyncNow: true})
	require.Zero(t, back.Plugin.Journal)
	// KOReader remains online when this reader wakes away from Wi-Fi.
	link.offline = true
	require.False(t, reader.step("wake").Sleeping)
	require.Len(t, results, atSleep+4)
	require.ErrorIs(t, results[atSleep+3], syscall.ENETUNREACH)
	link.offline = false
	reader.step("sync")
	require.Len(t, results, atSleep+5)
	require.NoError(t, results[atSleep+4])
	reader.close()
	require.False(t, drive(done.At, "state").Pending)
	require.Len(t, pull.Positions, 1)
	require.False(t, pull.Positions[0].Own, "KOReader %s %v, pull %+v", back.Progress, back.Shown, pull.Positions)
	p, err := book.FromXPointer(pull.Positions[0].Progress)
	require.NoError(t, err)
	require.True(t, p.Exact)
	require.Equal(t, 5, p.Spine)
	// An old batch arriving after the Kobo has advanced must not displace it.
	post("upload", batch, &ack)
	var after koreaderplugin.PullResponse
	post("pull", koreaderplugin.PullPayload{Clock: time.Now().Unix(), Documents: []string{document}}, &after)
	require.Equal(t, pull.Positions, after.Positions)
	require.Len(t, s.pluginSessions(), wantSessions)
	_, offsets := longChapter(t, path, p.Spine)
	anchor := sort.SearchInts(offsets, p.Offset)
	now := time.Now().Unix()
	resumed := drive(now, fmt.Sprintf("chapter %d\nseek %d\nsize 32\ntext", p.Spine+1, anchor))
	require.Equal(t, anchor, resumed.Anchor)
	require.LessOrEqual(t, resumed.First, anchor)
	require.Greater(t, resumed.End, anchor)
	text, err := os.ReadFile(filepath.Join(dir, "screen.txt"))
	require.NoError(t, err)
	require.Contains(t, strings.Join(strings.Fields(string(text)), " "), "Chapter 5 paragraph 11.")
	finished := drive(now, "finish")
	require.True(t, finished.Finished)
	finish := koreaderplugin.EventPayload{ID: "train-2", Type: koreaderplugin.PluginEventStatus, At: finished.At, Document: document, Status: koreaderplugin.KOReaderStatusFinished}
	post("upload", koreaderplugin.UploadPayload{Clock: now, Events: []koreaderplugin.EventPayload{finish}}, &ack)
	synced := s.run(Args{Command: "plugin-sync", Online: true, SyncNow: true})
	require.Equal(t, "complete", synced.Plugin.Sidecars["long.epub"].Status, "%v", synced.Shown)
}

// longChapter indexes only the harness's ASCII h1 and p elements. Shisho counts
// the trailing space in each paragraph, while FreeInk omits it.
func longChapter(t *testing.T, path string, spine int) (string, []int) {
	t.Helper()
	z, err := zip.OpenReader(path)
	require.NoError(t, err)
	defer z.Close()
	f, err := z.Open(fmt.Sprintf("OEBPS/c%d.xhtml", spine))
	require.NoError(t, err)
	defer f.Close()
	var doc struct {
		Title string   `xml:"body>h1"`
		Paras []string `xml:"body>p"`
	}
	require.NoError(t, xml.NewDecoder(f).Decode(&doc))
	require.Len(t, doc.Paras, 40)
	var raw strings.Builder
	var offsets []int
	for _, block := range append([]string{doc.Title}, doc.Paras...) {
		for i := range strings.TrimRight(block, " ") {
			offsets = append(offsets, raw.Len()+i)
		}
		raw.WriteString(block)
	}
	return raw.String(), offsets
}
