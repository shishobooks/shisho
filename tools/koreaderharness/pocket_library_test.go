//go:build koreaderharness && pocket

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/fingerprint"
	"github.com/shishobooks/shisho/pkg/koreaderplugin"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reflowable"
	"github.com/stretchr/testify/require"
)

func TestPocketLibrary(t *testing.T) {
	t.Parallel()
	s := newScenario(t)
	other := filepath.Join(s.library, "Journey")
	require.NoError(t, os.Mkdir(other, 0700))
	writeLongEPUB(t, filepath.Join(other, "Journey.epub"), "Journey")
	require.NoError(t, s.worker.ProcessScanJob(s.ctx, nil, s.jobLog))
	dir := t.TempDir()
	start := time.Now().Add(-time.Hour).Unix()
	_, err := s.db.NewUpdate().Model((*devices.Device)(nil)).Set("created_at = ?", time.Unix(start-60, 0)).Where("id = ?", s.device.ID).Exec(s.ctx)
	require.NoError(t, err)
	var books []models.Book
	require.NoError(t, s.db.NewSelect().Model(&books).Scan(s.ctx))
	require.Len(t, books, 3)
	type downloaded struct {
		document, path string
		book           *reflowable.Book
		chapters       int
	}
	docs := map[string]downloaded{}
	titles := []string{"Long Book", "Journey"}
	var keys []string
	for i, title := range titles {
		target, err := findAcquisition(s.ctx, s.url, s.user.Username, s.device.Credential, title)
		require.NoError(t, err)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
		require.NoError(t, err)
		req.SetBasicAuth(s.user.Username, s.device.Credential)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, resp.StatusCode)
		path := filepath.Join(dir, title+".epub")
		f, err := os.Create(path)
		require.NoError(t, err)
		_, err = io.Copy(f, resp.Body)
		require.NoError(t, err)
		require.NoError(t, resp.Body.Close())
		require.NoError(t, f.Close())
		doc, err := fingerprint.ComputeKOReaderPartialMD5(path)
		require.NoError(t, err)
		cmd := exec.CommandContext(t.Context(), "../../tmp/pocket/reader", "--headless", "--file", path, "--state", dir, "--start", strconv.FormatInt(start+int64(i)*300, 10))
		cmd.Stdin = strings.NewReader(fmt.Sprintf("wait %d\nnext\nsleep\n", 17+14*i))
		out, err := cmd.CombinedOutput()
		require.NoError(t, err)
		var first pocketFrame
		require.NoError(t, json.NewDecoder(bytes.NewReader(out)).Decode(&first))
		require.NotEmpty(t, first.Key)
		book, err := reflowable.Open(s.ctx, path, models.FileTypeEPUB, models.FileTypeEPUB)
		require.NoError(t, err)
		docs[first.Key] = downloaded{doc, path, book, first.Chapters}
		keys = append(keys, first.Key)
	}
	require.Len(t, docs, 2)
	link := &pocketLink{offline: true}
	client := &http.Client{Transport: link, Timeout: 5 * time.Second}
	attempts := map[string]int{}
	upload := func(f pocketFrame) bool {
		t.Helper()
		if !f.Pending {
			return true
		}
		require.Contains(t, docs, f.Key)
		require.Len(t, f.Rows, 1)
		edition := docs[f.Key]
		doc := edition.document
		f.Rows[0].Document = doc
		attempts[f.Key]++
		if f.Key == keys[0] && !link.offline && attempts[f.Key] == 2 {
			link.loseNextReply = true
		}
		raw, offsets := longChapter(t, edition.path, f.Chapter-1)
		require.Positive(t, f.Anchor)
		place := reflowable.Place{Spine: f.Chapter - 1, Offset: offsets[f.Anchor], Exact: true}
		pct := (float64(place.Spine) + float64(place.Offset)/float64(len(raw))) / float64(edition.chapters)
		position := koreaderplugin.EventPayload{Document: doc, Type: koreaderplugin.PluginEventPosition, ID: fmt.Sprintf("book-%s-%d", f.Key, f.LastStart), At: f.LastStart + int64(f.LastDuration), Percentage: &pct, Progress: edition.book.XPointer(place)}
		payload, err := json.Marshal(koreaderplugin.UploadPayload{Clock: time.Now().Unix(), Pages: f.Rows, Events: []koreaderplugin.EventPayload{position}})
		require.NoError(t, err)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.url+"/koreader/plugin/upload", bytes.NewReader(payload))
		require.NoError(t, err)
		req.SetBasicAuth(s.user.Username, s.device.Credential)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(koreaderplugin.HeaderPluginProtocol, strconv.Itoa(koreaderplugin.Protocol))
		req.Header.Set(koreaderplugin.HeaderPluginVersion, "pocket-probe")
		resp, err := client.Do(req)
		if err != nil {
			if !link.offline {
				require.ErrorIs(t, err, io.ErrUnexpectedEOF)
			}
			return false
		}
		defer resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode)
		var ack koreaderplugin.UploadResponse
		require.NoError(t, json.NewDecoder(resp.Body).Decode(&ack))
		return ack.Pages == 1 && len(ack.Events) == 1 && ack.Events[0] == position.ID
	}
	open := func(at int64) *pocketDriver {
		t.Helper()
		return startPocket(t, filepath.Join(dir, "Journey.epub"), dir, at, upload, "--sync-library")
	}
	d := open(start + 600)
	require.Equal(t, 900, d.step("sleep").Retry)
	require.Empty(t, s.pluginSessions())
	link.offline = false
	partial := d.step("wait 900")
	require.False(t, partial.Pending)
	require.Equal(t, 1, partial.Waiting)
	require.Equal(t, 1800, partial.Retry)
	require.Len(t, s.pluginSessions(), 2)
	d.close()
	link.offline = true
	d = open(start + 1600)
	require.Equal(t, 900, d.step("sleep").Retry)
	link.offline = false
	done := d.step("wait 900")
	require.Zero(t, done.Waiting)
	require.Zero(t, done.Retry)
	d.step("wait 86400")
	d.close()
	require.Equal(t, 4, attempts[keys[0]])
	require.Equal(t, 3, attempts[keys[1]])
	sessions := s.pluginSessions()
	require.Len(t, sessions, 2)
	require.NotEqual(t, sessions[0].FileID, sessions[1].FileID)
	for i, session := range sessions {
		require.True(t, session.Measured)
		require.Equal(t, 17+14*i, session.Duration)
		require.Equal(t, start+int64(i)*300, session.StartedAt.Unix())
	}
}
