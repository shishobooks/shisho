//go:build koreaderharness && pocket

package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/fingerprint"
	"github.com/shishobooks/shisho/pkg/koreaderplugin"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/shishobooks/shisho/pkg/reflowable"
	"github.com/stretchr/testify/require"
)

func TestPocketTripRecord(t *testing.T) {
	t.Parallel()
	row := make([]byte, 512)
	put := func(i, n int) { binary.LittleEndian.PutUint32(row[4*i:], uint32(n)) }
	for i, n := range []int{0x31524853, 17, 19, 23, 5, 0, 4, 11, 2} {
		put(i, n)
	}
	for i := range 4 {
		put(9+4*i, 1780000000+i*5)
		put(10+4*i, 3)
		put(11+4*i, 10+i%2)
		put(12+4*i, 2)
	}
	seal := func() { binary.LittleEndian.PutUint32(row[508:], crc32.ChecksumIEEE(row[:508])) }
	seal()
	record, ok := decodeTrip(row, 17, 19)
	require.True(t, ok)
	require.Equal(t, 11, record.resume.spine)
	require.Equal(t, int64(1780000015), record.times[3])
	put(0, 0x32524853)
	put(105, 2)
	put(106, 1)
	put(107, 2<<16)
	seal()
	images, ok := decodeTrip(row, 17, 19)
	require.True(t, ok)
	require.Equal(t, 2, images.resume.place().Element)
	require.Equal(t, 1, images.anchors[0].place().Element)
	put(105, 1)
	seal()
	_, ok = decodeTrip(row, 17, 19)
	require.False(t, ok)
	put(0, 0x31524853)
	put(105, 0)
	put(106, 0)
	put(107, 0)
	seal()
	for i := range row {
		_, ok = decodeTrip(row[:i], 17, 19)
		require.False(t, ok)
	}
	_, ok = decodeTrip(row, 18, 19)
	require.False(t, ok)
	_, ok = decodeTrip(row, 17, 20)
	require.False(t, ok)
	for _, i := range []int{0, 1, 2, 4, 5, 6, 7, 8, 9, 10, 14} {
		offset := i * 4
		row[offset] ^= 255
		_, ok = decodeTrip(row, 17, 19)
		require.False(t, ok)
		if i != 9 {
			seal()
			_, ok = decodeTrip(row, 17, 19)
			require.False(t, ok, "field %d", i)
		}
		row[offset] ^= 255
		seal()
	}
}

type tripRecord struct {
	resume    cardAnchor
	times     [4]int64
	anchors   [4]cardAnchor
	durations [4]int
	digest    uint32
}

func decodeTrip(b []byte, run, book uint32) (tripRecord, bool) {
	var r tripRecord
	if len(b) != 512 {
		return r, false
	}
	u := func(i int) uint32 { return binary.LittleEndian.Uint32(b[4*i:]) }
	r.digest = u(127)
	if (u(0) != 0x31524853 && u(0) != 0x32524853) || u(1) != run || u(2) != book || u(4) != 5 || u(5) != 0 || u(6) != 4 || r.digest != crc32.ChecksumIEEE(b[:508]) {
		return r, false
	}
	if u(0) == 0x31524853 && !bytes.Equal(b[420:472], make([]byte, 52)) {
		return r, false
	}
	r.resume = cardAnchor{int(u(7)), int(u(8)), int(u(105) & 0xffff)}
	for i := range r.times {
		r.times[i] = int64(u(9 + i*4))
		r.durations[i] = int(u(10 + i*4))
		r.anchors[i] = cardAnchor{int(u(11 + i*4)), int(u(12 + i*4)), int(binary.LittleEndian.Uint16(b[424+i*2:]))}
		if r.times[i] < 1600000000 || r.durations[i] < 3 || r.durations[i] > 90 || i > 0 && r.times[i] < r.times[i-1]+int64(r.durations[i-1]) {
			return r, false
		}
	}
	return r, r.resume == r.anchors[3]
}

type tripRequest struct {
	raw   []byte
	reply chan string
}

// Only a binary test record can reach the TLS listener. The temporary
// library and Shisho login remain on loopback.
func TestPocketTrip(t *testing.T) {
	t.Parallel()
	root := os.Getenv("SHISHO_TRIP")
	if root == "" {
		t.Skip("needs a controlled A4 trial")
	}
	read := func(name string) []byte {
		data, err := os.ReadFile(filepath.Join(root, name))
		require.NoError(t, err)
		return data
	}
	logData, err := os.ReadFile(os.Getenv("SHISHO_A4_LOG"))
	require.NoError(t, err)
	serial, err := readCardLog(bytes.NewReader(logData), false)
	require.NoError(t, err)
	require.Len(t, serial.visits, 4)
	numbers := map[cardAnchor]int{}
	for i, p := range serial.pages {
		numbers[p.cardAnchor] = i + 1
	}
	epub := os.Getenv("SHISHO_A4_EPUB")
	data, err := os.ReadFile(epub)
	require.NoError(t, err)
	require.Equal(t, serial.book, crc32.ChecksumIEEE(data))
	s := newScenarioAt(t, "127.0.0.1:0")
	path := filepath.Join(s.library, "Trip", "Trip.epub")
	require.NoError(t, os.Mkdir(filepath.Dir(path), 0700))
	require.NoError(t, os.WriteFile(path, data, 0600))
	require.NoError(t, s.worker.ProcessScanJob(s.ctx, nil, s.jobLog))
	var file models.File
	require.NoError(t, s.db.NewSelect().Model(&file).Where("f.filepath = ?", path).Scan(s.ctx))
	doc, err := fingerprint.ComputeKOReaderPartialMD5(path)
	require.NoError(t, err)
	require.NoError(t, s.fingerprints.RecordDocumentHash(s.ctx, file.ID, models.FileTypeEPUB, doc))
	book, err := reflowable.Open(s.ctx, path, models.FileTypeEPUB, models.FileTypeEPUB)
	require.NoError(t, err)
	since := time.Now().Add(-time.Hour)
	replay := os.Getenv("SHISHO_TRIP_IP") == ""
	var capture []byte
	if replay {
		capture = read("record.bin")
		require.Len(t, capture, 512)
		since = time.Unix(int64(binary.LittleEndian.Uint32(capture[36:])), 0).Add(-time.Hour)
	}
	s.signInPlugin(since)
	s.device, err = s.devices.Create(s.ctx, s.user.ID, "A4 QA", devices.DeviceTypeKOReader)
	require.NoError(t, err)
	_, err = s.db.NewUpdate().Model((*devices.Device)(nil)).Set("created_at = ?", since).Where("id = ?", s.device.ID).Exec(s.ctx)
	require.NoError(t, err)
	post := pocketPoster(t, s, &pocketLink{})
	var run uint32
	requests := make(chan tripRequest, 2)
	if replay {
		run = binary.LittleEndian.Uint32(capture[4:])
		require.NotZero(t, run)
		for range 2 {
			requests <- tripRequest{raw: capture, reply: make(chan string, 1)}
		}
	} else {
		run64, err := strconv.ParseUint(strings.TrimSpace(string(read("private/run"))), 16, 32)
		require.NoError(t, err)
		run = uint32(run64)
		require.NotZero(t, run)
		token := strings.TrimSpace(string(read("private/token")))
		require.Len(t, token, 48)
		address, err := netip.ParseAddr(os.Getenv("SHISHO_TRIP_IP"))
		require.NoError(t, err)
		require.True(t, address.Is4() && address.IsPrivate())
		handler := http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			if q.Method != "POST" || q.URL.Path != "/trip" || q.ContentLength != 512 || q.Header.Get("Authorization") != "Bearer "+token {
				http.NotFound(w, q)
				return
			}
			raw, err := io.ReadAll(io.LimitReader(q.Body, 513))
			if err != nil || len(raw) != 512 {
				w.WriteHeader(400)
				return
			}
			event := tripRequest{raw, make(chan string, 1)}
			select {
			case requests <- event:
			case <-q.Context().Done():
				return
			case <-time.After(5 * time.Second):
				w.WriteHeader(503)
				return
			}
			select {
			case reply := <-event.reply:
				if reply == "" {
					w.WriteHeader(503)
					return
				}
				w.Header().Set("Content-Length", strconv.Itoa(len(reply)))
				_, _ = io.WriteString(w, reply)
			case <-q.Context().Done():
			case <-time.After(5 * time.Second):
				w.WriteHeader(503)
			}
		})
		listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp4", net.JoinHostPort(address.String(), "0"))
		require.NoError(t, err)
		srv := http.Server{Handler: handler, ReadTimeout: 8 * time.Second, WriteTimeout: 9 * time.Second, IdleTimeout: 10 * time.Second, MaxHeaderBytes: 2048}
		defer srv.Close()
		go func() {
			_ = srv.ServeTLS(listener, filepath.Join(root, "server.pem"), filepath.Join(root, "private/key.pem"))
		}()
		t.Logf("TRIP listening %d", listener.Addr().(*net.TCPAddr).Port)
	}
	var previous koreaderplugin.UploadPayload
	var first []byte
	var xp string
	for i := 0; i < 2; i++ {
		var msg tripRequest
		select {
		case msg = <-requests:
		case <-time.After(6 * time.Minute):
			t.Fatal("no A4 record received")
		}
		if i == 0 {
			first = msg.raw
		} else {
			require.Equal(t, first, msg.raw)
		}
		r, valid := decodeTrip(msg.raw, run, serial.book)
		require.True(t, valid)
		require.Equal(t, serial.resume, r.resume)
		require.Contains(t, numbers, r.resume)
		xp = book.XPointer(r.resume.place())
		pct := float64(numbers[r.resume]-1) / float64(len(serial.pages))
		event := koreaderplugin.EventPayload{ID: fmt.Sprintf("trip-%08x", run), Type: koreaderplugin.PluginEventPosition,
			At: r.times[3] + int64(r.durations[3]), Progress: xp, Percentage: &pct, Document: doc}
		batch := koreaderplugin.UploadPayload{Clock: time.Now().Unix(), Events: []koreaderplugin.EventPayload{event}}
		total := 0
		for k, at := range r.times {
			require.Equal(t, serial.visits[k].cardAnchor, r.anchors[k])
			require.Contains(t, numbers, r.anchors[k])
			require.Greater(t, at, since.Unix())
			require.LessOrEqual(t, at, time.Now().Unix())
			batch.Pages = append(batch.Pages, koreaderplugin.PageRowPayload{Document: doc, Page: numbers[r.anchors[k]], TotalPages: len(serial.pages), StartTime: at, Duration: r.durations[k]})
			total += r.durations[k]
		}
		previous = batch
		var ack koreaderplugin.UploadResponse
		require.NoError(t, post("upload", batch, &ack))
		require.Equal(t, 4, ack.Pages)
		require.Equal(t, []string{event.ID}, ack.Events)
		sessions := s.pluginSessions()
		require.Len(t, sessions, 1)
		require.Equal(t, r.times[0], sessions[0].StartedAt.Unix())
		require.Equal(t, total, sessions[0].Duration)
		t.Logf("TRIP accepted pass=%d seconds=%d visits=4 sessions=1 spine=%d offset=%d", i+1, total, r.resume.spine, r.resume.offset)
		if i == 0 {
			msg.reply <- ""
		} else {
			msg.reply <- fmt.Sprintf("%08x-%08x", run, r.digest)
		}
	}
	if !replay {
		require.NoError(t, os.WriteFile(filepath.Join(root, "record.bin"), first, 0600))
	}
	opened := s.run(Args{Command: "plugin-open", File: path, Online: true, View: "scroll", Confirm: true})
	t.Logf("TRIP KOReader expected=%s actual=%s", xp, opened.Progress)
	// The test passage starts on a chapter heading, which has no p ancestor.
	require.Equal(t, xp, opened.Progress)
	// Reuse the exact wireless upload after another client moves ahead.
	next := numbers[serial.resume] + 1
	require.Less(t, next, len(serial.pages))
	phone := serial.pages[next].cardAnchor
	phone.offset += 7
	cfi := book.CFI(phone.place())
	_, err = s.reading.UpdatePosition(s.ctx, reading.PositionUpdate{
		UserID: s.user.ID, FileID: file.ID, Source: models.ReadingSourceShishoApp,
		Locator: models.ReadingLocator{CFI: &cfi}, Percentage: float64(next) / float64(len(serial.pages)),
	})
	require.NoError(t, err)
	var duplicate koreaderplugin.UploadResponse
	require.NoError(t, post("upload", previous, &duplicate))
	var pull koreaderplugin.PullResponse
	require.NoError(t, post("pull", koreaderplugin.PullPayload{Clock: time.Now().Unix(), Documents: []string{doc}}, &pull))
	require.Len(t, pull.Positions, 1)
	anchor, err := book.FromXPointer(pull.Positions[0].Progress)
	require.NoError(t, err)
	got := cardAnchor{anchor.Spine, anchor.Offset, anchor.Element}
	require.Equal(t, phone, got)
	require.True(t, anchor.Exact)
	require.False(t, pull.Positions[0].Own)
	require.Len(t, s.pluginSessions(), 1)
	t.Logf("TRIP newer phone position preserved at %d:%d", anchor.Spine, anchor.Offset)
	finish := koreaderplugin.EventPayload{ID: fmt.Sprintf("finish-%08x", run), Document: doc, At: time.Now().Unix(), Type: koreaderplugin.PluginEventStatus, Status: koreaderplugin.KOReaderStatusFinished}
	var reply koreaderplugin.UploadResponse
	require.NoError(t, post("upload", koreaderplugin.UploadPayload{Clock: time.Now().Unix(), Events: []koreaderplugin.EventPayload{finish}}, &reply))
	require.Equal(t, []string{finish.ID}, reply.Events)
	require.NoError(t, post("upload", previous, &duplicate))
	require.Equal(t, models.ReadThroughOutcomeFinished, s.outcome(&file))
	require.Len(t, s.pluginSessions(), 1)
	synced := s.run(Args{Command: "plugin-sync", Online: true, SyncNow: true})
	require.Equal(t, "complete", synced.Plugin.Sidecars["Trip.epub"].Status)
}
