//go:build koreaderharness && pocket

package main

import (
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/fingerprint"
	"github.com/shishobooks/shisho/pkg/koreaderplugin"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/require"
)

func TestPocketBatchRecovery(t *testing.T) {
	t.Parallel()
	s := newScenarioAt(t, "127.0.0.1:0")
	file := s.file(models.FileTypeEPUB)
	doc, err := fingerprint.ComputeKOReaderPartialMD5(file.Filepath)
	require.NoError(t, err)
	require.NoError(t, s.fingerprints.RecordDocumentHash(s.ctx, file.ID, models.FileTypeEPUB, doc))
	start := time.Now().Add(-2 * time.Hour).Unix()
	_, err = s.db.NewUpdate().Model((*devices.Device)(nil)).Set("created_at = ?", time.Unix(start-60, 0)).Where("id = ?", s.device.ID).Exec(s.ctx)
	require.NoError(t, err)
	dir := t.TempDir()
	link := &pocketLink{offline: true}
	post := pocketPoster(t, s, link)
	var starts []int64
	var sizes []int
	upload := func(f pocketFrame) bool {
		if !f.Pending {
			return true
		}
		require.NotEmpty(t, f.Rows)
		require.LessOrEqual(t, len(f.Rows), 32)
		sizes = append(sizes, len(f.Rows))
		starts = append(starts, f.Rows[0].StartTime-start)
		for i := range f.Rows {
			f.Rows[i].Document = doc
		}
		link.loseNextReply = len(starts) == 3
		batch := koreaderplugin.UploadPayload{Clock: time.Now().Unix(), Pages: f.Rows}
		if !f.More {
			// This fixture finishes at the end of its last timed page.
			require.True(t, f.Finished)
			batch.Events = []koreaderplugin.EventPayload{{
				ID: "trip-finish", Type: koreaderplugin.PluginEventStatus,
				Document: doc, At: f.LastStart + int64(f.LastDuration),
				Status: koreaderplugin.KOReaderStatusFinished,
			}}
		}
		var ack koreaderplugin.UploadResponse
		err := post("upload", batch, &ack)
		if link.offline {
			require.ErrorIs(t, err, syscall.ENETUNREACH)
			return false
		}
		if len(starts) == 3 {
			require.ErrorIs(t, err, io.ErrUnexpectedEOF)
			return false
		}
		require.NoError(t, err)
		require.Equal(t, len(f.Rows), ack.Pages)
		if !f.More {
			require.Equal(t, []string{"trip-finish"}, ack.Events)
		}
		return true
	}

	d := startPocket(t, file.Filepath, dir, start, upload)
	for i := range 70 {
		d.step("wait 8")
		d.step([]string{"next", "prev"}[i%2])
	}
	require.True(t, d.step("finish").Finished)
	require.Equal(t, 900, d.step("sleep").Retry)
	require.Empty(t, s.pluginSessions())
	link.offline = false
	require.True(t, d.step("wait 900").Pending)
	d.close()
	require.Equal(t, []int{32, 32, 32}, sizes)
	require.Len(t, s.pluginSessions(), 1)
	require.Equal(t, 64*8, s.pluginSessions()[0].Duration)

	d = startPocket(t, file.Filepath, dir, start+2000, upload)
	require.False(t, d.step("state").Pending)
	require.Zero(t, d.step("sleep").Retry)
	d.step("wait 86400")
	d.close()
	require.Equal(t, []int{32, 32, 32, 32, 6}, sizes)
	require.Equal(t, []int64{0, 0, 256, 256, 512}, starts)
	sessions := s.pluginSessions()
	require.Len(t, sessions, 1)
	require.Equal(t, start, sessions[0].StartedAt.Unix())
	require.Equal(t, 70*8, sessions[0].Duration)
	require.Equal(t, models.ReadThroughOutcomeFinished, s.outcome(file))
}

func TestPocketClosedBatchRecovery(t *testing.T) {
	t.Parallel()
	for _, torn := range []bool{false, true} {
		name := "saved"
		if torn {
			name = "interrupted"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			const start = 1780200000
			book := "../../tmp/pocket/fixture.epub"
			other := "../../tmp/pocket/sample.epub"
			reader := startPocket(t, book, dir, start, func(f pocketFrame) bool { return !f.Pending })
			for i := range 64 {
				reader.step("wait 5")
				reader.step([]string{"next", "prev"}[i%2])
			}
			finished := reader.step("finish")
			require.True(t, finished.Finished)
			reader.close()

			var starts []int64
			closed := func(f pocketFrame) bool {
				if !f.Pending {
					return true
				}
				require.True(t, f.Finished)
				require.Len(t, f.Rows, 32)
				starts = append(starts, f.Rows[0].StartTime-start)
				require.Equal(t, starts[len(starts)-1] == 0, f.More)
				return len(starts) != 2
			}
			reader = startPocket(t, other, dir, start+600, closed, "--sync-library")
			require.Equal(t, 1, reader.step("sleep").Waiting)
			reader.close()
			require.Equal(t, []int64{0, 160}, starts)
			if torn {
				path := filepath.Join(dir, finished.Key+".log")
				data, err := os.ReadFile(path)
				require.NoError(t, err)
				require.Regexp(t, `\n\+ \d+ \.$`, string(data))
				require.NoError(t, os.Truncate(path, int64(len(data)-1)))
			}
			reader = startPocket(t, other, dir, start+1200, closed, "--sync-library")
			last := reader.step("sleep")
			require.Zero(t, last.Waiting)
			require.Zero(t, last.Retry)
			reader.close()
			want := []int64{0, 160, 160}
			if torn {
				want = []int64{0, 160, 0, 160}
			}
			require.Equal(t, want, starts)
		})
	}
}
