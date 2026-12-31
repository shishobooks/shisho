//go:build koreaderharness && pocket

package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/fingerprint"
	"github.com/shishobooks/shisho/pkg/koreaderplugin"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/shishobooks/shisho/pkg/reflowable"
	"github.com/stretchr/testify/require"
)

func TestPocketCardLog(t *testing.T) {
	t.Parallel()
	const sample = `time OPEN book=12345678 group=1 page=0 spine=3 offset=5
2026-12-27T17:00:08.725Z KEYS presses=7 visits=1 exit=1 at=8725
time VISIT id=0 start_ms=1200 seconds=6 group=1 page=0 spine=3 offset=5
time RESUME spine=3 offset=5 page24=0 page20=0
time LOC page=1 group=1 local=0 spine=3 offset=5 chars=1 crc=00000000
time REFLOW pages=1 checked=1
time CARD result=1 remaining=1234
`
	log, err := readCardLog(strings.NewReader(sample), false)
	require.NoError(t, err)
	require.Len(t, log.visits, 1)
	require.Equal(t, time.Date(2026, 12, 27, 17, 0, 0, 0, time.UTC), log.epoch)
	bridge := strings.Replace(sample, "time CARD result=1 remaining=1234", "time BRIDGE ready", 1)
	_, err = readCardLog(strings.NewReader(bridge), true)
	require.NoError(t, err)
	_, err = readCardLog(strings.NewReader(bridge), false)
	require.Error(t, err)
	require.Equal(t, 6, log.visits[0].seconds)
	images := strings.Replace(sample, "seconds=6 group=1 page=0 spine=3 offset=5\n", "seconds=6 group=1 page=0 spine=3 offset=5 element=2\n", 1)
	images = strings.Replace(images, "page20=0", "page20=0 element=2", 1)
	imageLog, err := readCardLog(strings.NewReader(images), false)
	require.NoError(t, err)
	require.Equal(t, 2, imageLog.resume.element)
	require.Equal(t, 2, imageLog.visits[0].element)
	_, err = readCardLog(strings.NewReader(strings.Replace(images, "element=2", "element=65536", 1)), false)
	require.Error(t, err)
	var turns strings.Builder
	for step := 1; step <= 100; step++ {
		clean := 0
		if step%10 == 0 {
			clean = 1
		}
		fmt.Fprintf(&turns, "time STRESS step=%d clean=%d boundary=0 prepare_us=123 total_us=765432 free=6000000 largest=5000000\n", step, clean)
	}
	stress := strings.Replace(sample, "time RESUME", turns.String()+"time RESUME", 1)
	_, err = readCardLog(strings.NewReader(stress), false)
	require.NoError(t, err)
	for _, broken := range []string{
		strings.Replace(stress, "step=54", "step=53", 1),
		strings.Replace(stress, "step=10 clean=1", "step=10 clean=0", 1),
		strings.Replace(stress, "total_us=765432", "total_us=120", 1),
		strings.Replace(stress, "STRESS step=100", "lost step=100", 1),
	} {
		_, err = readCardLog(strings.NewReader(broken), false)
		require.Error(t, err)
	}
	const result = "time CARD result=1 remaining=1234\n"
	const ack = "time BRIDGE status=complete pending=0\n"
	const apply = "time BRIDGE applied spine=3 offset=5 group=1 page24=0 page20=0 pos=5 range=0-10\n"
	_, err = readCardLog(strings.NewReader(bridge+ack+apply+result), false)
	require.NoError(t, err)
	for _, bad := range []string{
		bridge + result, bridge + ack + result, bridge + apply + result,
		bridge + strings.Replace(ack, "pending=0", "pending=1", 1) + apply + result,
		strings.Replace(sample, "visits=1", "visits=2", 1),
		strings.Replace(sample, "start_ms=1200", "start_ms=7000", 1),
		strings.Replace(sample, "KEYS", "MISSING", 1),
	} {
		_, err := readCardLog(strings.NewReader(bad), false)
		require.Error(t, err)
	}
	for _, bad := range []string{sample + sample, strings.Replace(sample, "seconds=6", "seconds=91", 1), strings.Replace(sample, "result=1", "result=0", 1), strings.Replace(sample, "LOC page=1", "LOC page=2", 1)} {
		_, err := readCardLog(strings.NewReader(bad), false)
		require.Error(t, err)
	}
}

func TestPocketCardReplay(t *testing.T) {
	t.Parallel()
	epub, serial := os.Getenv("SHISHO_A4_EPUB"), os.Getenv("SHISHO_A4_LOG")
	if epub == "" && serial == "" {
		t.Skip("requires a private card copy and a completed A4 replay")
	}
	file, err := os.Open(serial)
	require.NoError(t, err)
	defer file.Close()
	log, err := readCardLog(file, os.Getenv("SHISHO_A4_LIVE") == "1")
	require.NoError(t, err)
	if len(log.turns) > 0 {
		slices.Sort(log.turns)
		t.Logf("A4 isolated turns excluding full refreshes n=%d p50=%d us p95=%d us max=%d us", len(log.turns), log.turns[44], log.turns[85], log.turns[89])
	}
	checkCardHandoff(t, epub, log)
}

type cardAnchor struct {
	spine, offset, element int
}
type cardLocation struct {
	cardAnchor
	group, local, chars int
	crc                 uint32
}
type cardVisit struct {
	cardAnchor
	group, local, start, seconds int
}
type cardLog struct {
	turns    []int
	epoch    time.Time
	applied  *cardAnchor
	finished bool
	book     uint32
	visits   []cardVisit
	pages    []cardLocation
	resume   cardAnchor
}

var errCardLog = errors.New("invalid or incomplete A4 replay")

func readCardLog(r io.Reader, live bool) (cardLog, error) {
	var log cardLog
	var open, resume, done, ready, complete bool
	var checked, visits, at, turns int
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		stamp, line, _ := strings.Cut(scanner.Text(), " ")
		kind, _, _ := strings.Cut(line, " ")
		switch kind {
		case "KEYS":
			if !open || at != 0 {
				return log, errCardLog
			}
			var presses, exit int
			_, err := fmt.Sscanf(line, "KEYS presses=%d visits=%d exit=%d at=%d", &presses, &visits, &exit, &at)
			if err != nil || presses != 7 || visits < 1 || visits > 64 || exit != 1 || at <= 0 || at > 180000 {
				return log, errCardLog
			}
			if captured, err := time.Parse(time.RFC3339Nano, stamp); err == nil {
				log.epoch = captured.UTC().Add(-time.Duration(at) * time.Millisecond)
			}
		case "OPEN":
			if _, err := fmt.Sscanf(line, "OPEN book=%x", &log.book); err != nil || open {
				return log, errCardLog
			}
			open = true
		case "VISIT":
			var v cardVisit
			var id int
			_, err := fmt.Sscanf(line, "VISIT id=%d start_ms=%d seconds=%d group=%d page=%d spine=%d offset=%d", &id, &v.start, &v.seconds, &v.group, &v.local, &v.spine, &v.offset)
			if err != nil || !v.parseElement(line) || at == 0 || resume || id >= visits || id != len(log.visits) || v.seconds < 3 || v.seconds > 90 || v.start < 0 || v.start > at-v.seconds*1000 || id > 0 && log.visits[id-1].start+log.visits[id-1].seconds*1000 > v.start {
				return log, errCardLog
			}
			log.visits = append(log.visits, v)
		case "STRESS":
			var step, clean, boundary, prepare, total, free, largest int
			_, err := fmt.Sscanf(line, "STRESS step=%d clean=%d boundary=%d prepare_us=%d total_us=%d free=%d largest=%d", &step, &clean, &boundary, &prepare, &total, &free, &largest)
			if err != nil || resume || at == 0 || step != turns+1 || step > 100 || clean < 0 || clean > 1 || (clean == 1) != (step%10 == 0) || boundary < 0 || boundary > 1 || prepare < 0 || total <= prepare || largest <= 0 || free < largest {
				return log, errCardLog
			}
			if clean == 0 {
				log.turns = append(log.turns, total)
			}
			turns++
		case "RESUME":
			if turns != 0 && turns != 100 {
				return log, errCardLog
			}
			if _, err := fmt.Sscanf(line, "RESUME spine=%d offset=%d", &log.resume.spine, &log.resume.offset); err != nil || !log.resume.parseElement(line) || resume || visits == 0 || len(log.visits) != visits {
				return log, errCardLog
			}
			resume = true
		case "LOC", "IMAGE":
			var n int
			p := cardLocation{cardAnchor: cardAnchor{-1, -1, 0}}
			_, err := fmt.Sscanf(line, "IMAGE page=%d group=%d local=%d spine=%d offset=%d element=%d", &n, &p.group, &p.local, &p.spine, &p.offset, &p.element)
			if kind == "IMAGE" {
				if p.spine < 0 || p.offset < 0 || p.element < 1 || p.element > 65535 {
					return log, errCardLog
				}
				checked++
			}
			if kind == "LOC" {
				_, err = fmt.Sscanf(line, "LOC page=%d group=%d local=%d spine=%d offset=%d chars=%d crc=%x", &n, &p.group, &p.local, &p.spine, &p.offset, &p.chars, &p.crc)
				if p.chars < 1 || p.chars > 24 || p.spine < 0 || p.offset < 0 {
					return log, errCardLog
				}
				checked++
			}
			if err != nil || !resume || done || n != len(log.pages)+1 {
				return log, errCardLog
			}
			log.pages = append(log.pages, p)
		case "REFLOW":
			var pages, matched int
			if _, err := fmt.Sscanf(line, "REFLOW pages=%d checked=%d", &pages, &matched); err != nil || done || pages != len(log.pages) || matched != checked || checked == 0 {
				return log, errCardLog
			}
			done = true
		case "BRIDGE":
			switch {
			case done && !ready && !complete && line == "BRIDGE ready":
				if live {
					if log.epoch.IsZero() {
						return log, errCardLog
					}
					return log, nil
				}
				ready = true
			case ready && !log.finished && line == "BRIDGE status=complete pending=0":
				log.finished = true
			case log.finished && log.applied == nil && strings.HasPrefix(line, "BRIDGE applied "):
				var target cardAnchor
				if _, err := fmt.Sscanf(line, "BRIDGE applied spine=%d offset=%d", &target.spine, &target.offset); err != nil {
					return log, errCardLog
				}
				log.applied = &target
			default:
				return log, errCardLog
			}
		case "CARD":
			if strings.HasPrefix(line, "CARD result=") {
				if live || complete || !done || ready && log.applied == nil || !strings.HasPrefix(line, "CARD result=1 ") {
					return log, errCardLog
				}
				complete = true
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return log, err
	}
	if !complete {
		return log, errCardLog
	}
	return log, nil
}

// Decode original body text independently. The A4 emits checksums of short
// visible runs so that matching locators cannot hide a whitespace-count bug.
func cardMembers(t *testing.T, file string) [][]byte {
	t.Helper()
	z, err := zip.OpenReader(file)
	require.NoError(t, err)
	defer z.Close()
	read := func(name string) []byte {
		r, err := z.Open(name)
		require.NoError(t, err)
		data, err := io.ReadAll(io.LimitReader(r, 128*1024+1))
		require.NoError(t, err)
		require.NoError(t, r.Close())
		require.LessOrEqual(t, len(data), 128*1024)
		return data
	}
	var c struct {
		Root struct {
			Name string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	require.NoError(t, xml.Unmarshal(read("META-INF/container.xml"), &c))
	var pkg struct {
		Manifest []struct {
			ID   string `xml:"id,attr"`
			Href string `xml:"href,attr"`
		} `xml:"manifest>item"`
		Items []struct {
			Ref string `xml:"idref,attr"`
		} `xml:"spine>itemref"`
	}
	require.NoError(t, xml.Unmarshal(read(c.Root.Name), &pkg))
	names := make(map[string]string)
	for _, m := range pkg.Manifest {
		name, err := url.PathUnescape(m.Href)
		require.NoError(t, err)
		names[m.ID] = path.Join(path.Dir(c.Root.Name), name)
	}
	var members [][]byte
	for _, item := range pkg.Items {
		members = append(members, read(names[item.Ref]))
	}
	return members
}

func cardSpine(t *testing.T, file string) [][]rune {
	t.Helper()
	var chapters [][]rune
	for _, data := range cardMembers(t, file) {
		dec := xml.NewDecoder(bytes.NewReader(data))
		body := false
		var text []rune
		for {
			tok, err := dec.Token()
			if errors.Is(err, io.EOF) {
				break
			}
			require.NoError(t, err)
			switch el := tok.(type) {
			case xml.StartElement:
				if el.Name.Local == "body" {
					body = true
				}
			case xml.EndElement:
				if el.Name.Local == "body" {
					body = false
				}
			case xml.CharData:
				if body {
					text = append(text, []rune(string(el))...)
				}
			}
		}
		chapters = append(chapters, text)
	}
	return chapters
}

func (p *cardAnchor) parseElement(line string) bool {
	_, v, found := strings.Cut(line, " element=")
	if !found {
		return true
	}
	n, err := strconv.ParseUint(v, 10, 16)
	p.element = int(n)
	return err == nil
}

func (p cardAnchor) place() reflowable.Place {
	return reflowable.Place{Spine: p.spine, Offset: p.offset, Element: p.element, Exact: true}
}

func pocketPoster(t *testing.T, s *scenario, link *pocketLink) func(string, any, any) error {
	t.Helper()
	client := http.Client{Transport: link, Timeout: 10 * time.Second}
	return func(route string, payload, result any) error {
		t.Helper()
		body, err := json.Marshal(payload)
		require.NoError(t, err)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, s.url+"/koreader/plugin/"+route, bytes.NewReader(body))
		require.NoError(t, err)
		req.SetBasicAuth(s.user.Username, s.device.Credential)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(koreaderplugin.HeaderPluginProtocol, strconv.Itoa(koreaderplugin.Protocol))
		req.Header.Set(koreaderplugin.HeaderPluginVersion, "pocket-probe")
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode)
		return json.NewDecoder(resp.Body).Decode(result)
	}
}

func checkCardHandoff(t *testing.T, epub string, log cardLog) {
	t.Helper()
	data, err := os.ReadFile(epub)
	require.NoError(t, err)
	require.Equal(t, log.book, crc32.ChecksumIEEE(data))
	text := cardSpine(t, epub)
	book, err := reflowable.Open(t.Context(), epub, models.FileTypeEPUB, models.FileTypeEPUB)
	require.NoError(t, err)
	numbers := make(map[cardAnchor]int)
	for i, p := range log.pages {
		require.Less(t, p.spine, len(text))
		require.LessOrEqual(t, p.offset+p.chars, len(text[p.spine]))
		var sample bytes.Buffer
		require.NoError(t, binary.Write(&sample, binary.LittleEndian, utf16.Encode(text[p.spine][p.offset:p.offset+p.chars])))
		require.Equal(t, p.crc, crc32.ChecksumIEEE(sample.Bytes()), "wrong source text at page %d", i+1)
		position := p.place()
		cfi, err := book.FromCFI(book.CFI(position))
		require.NoError(t, err)
		xp, err := book.FromXPointer(book.XPointer(position))
		require.NoError(t, err)
		for _, translated := range []reflowable.Place{cfi, xp} {
			require.True(t, translated.Exact)
			require.Equal(t, p.element, translated.Element, "page %d", i+1)
			got := cardAnchor{translated.Spine, translated.Offset, translated.Element}
			require.Equal(t, p.cardAnchor, got, "page %d", i+1)
		}
		numbers[p.cardAnchor] = i + 1
	}
	t.Logf("Verified source text, CFI and XPointer for %d positions across %d pages", len(numbers), len(log.pages))
	require.Equal(t, log.visits[len(log.visits)-1].cardAnchor, log.resume)
	require.Len(t, log.visits, 4)
	require.Equal(t, log.visits[0].cardAnchor, log.visits[2].cardAnchor)
	require.Equal(t, log.visits[1].cardAnchor, log.visits[3].cardAnchor)
	require.Equal(t, numbers[log.visits[0].cardAnchor]+1, numbers[log.resume])
	s := newScenarioAt(t, "127.0.0.1:0")
	dir := filepath.Join(s.library, "Card")
	require.NoError(t, os.Mkdir(dir, 0700))
	file := filepath.Join(dir, "Card.epub")
	require.NoError(t, os.WriteFile(file, data, 0600))
	require.NoError(t, s.worker.ProcessScanJob(s.ctx, nil, s.jobLog))
	var f models.File
	require.NoError(t, s.db.NewSelect().Model(&f).Where("f.filepath = ?", file).Scan(s.ctx))
	doc, err := fingerprint.ComputeKOReaderPartialMD5(file)
	require.NoError(t, err)
	require.NoError(t, s.fingerprints.RecordDocumentHash(s.ctx, f.ID, models.FileTypeEPUB, doc))
	// The USB monitor timestamps the end of the replay on the same boot.
	// Older offline logs with no timezone can only use a synthetic epoch.
	epoch := log.epoch
	if epoch.IsZero() {
		require.Empty(t, os.Getenv("SHISHO_A4_LIVE"), "live tests require an RFC3339 serial timestamp")
		epoch = time.Now().Add(-2 * time.Hour).Truncate(time.Second)
	}
	_, err = s.db.NewUpdate().Model((*devices.Device)(nil)).Set("created_at = ?", epoch).Where("id = ?", s.device.ID).Exec(s.ctx)
	require.NoError(t, err)
	link := &pocketLink{offline: true}
	post := pocketPoster(t, s, link)
	batch := koreaderplugin.UploadPayload{Clock: time.Now().Unix()}
	total := 0
	for _, v := range log.visits {
		page, ok := numbers[v.cardAnchor]
		require.True(t, ok)
		require.Equal(t, v.group, log.pages[page-1].group)
		require.Equal(t, v.local, log.pages[page-1].local)
		batch.Pages = append(batch.Pages, koreaderplugin.PageRowPayload{Document: doc, Page: page, TotalPages: len(log.pages), StartTime: epoch.Add(time.Duration(v.start) * time.Millisecond).Unix(), Duration: v.seconds})
		total += v.seconds
	}
	last := batch.Pages[len(batch.Pages)-1]
	pct := float64(last.Page-1) / float64(last.TotalPages)
	event := koreaderplugin.EventPayload{ID: "a4-position", Document: doc, At: last.StartTime + int64(last.Duration), Type: koreaderplugin.PluginEventPosition, Progress: book.XPointer(log.resume.place()), Percentage: &pct}
	batch.Events = []koreaderplugin.EventPayload{event}
	var ack koreaderplugin.UploadResponse
	require.ErrorIs(t, post("upload", batch, &ack), syscall.ENETUNREACH)
	require.Empty(t, s.pluginSessions())
	link.offline = false
	link.loseNextReply = true
	require.ErrorIs(t, post("upload", batch, &ack), io.ErrUnexpectedEOF)
	require.NoError(t, post("upload", batch, &ack))
	require.Equal(t, []string{event.ID}, ack.Events)
	require.Equal(t, len(log.visits), ack.Pages)
	sessions := s.pluginSessions()
	require.Len(t, sessions, 1)
	require.Equal(t, total, sessions[0].Duration)
	require.Equal(t, batch.Pages[0].StartTime, sessions[0].StartedAt.Unix())
	pull := func() koreaderplugin.PulledPosition {
		var response koreaderplugin.PullResponse
		require.NoError(t, post("pull", koreaderplugin.PullPayload{Clock: time.Now().Unix(), Documents: []string{doc}}, &response))
		require.Len(t, response.Positions, 1)
		return response.Positions[0]
	}
	own := pull()
	require.Equal(t, event.Progress, own.Progress)
	require.Equal(t, event.At, own.Timestamp)
	require.Less(t, last.Page+1, len(log.pages))
	phone := log.pages[last.Page+1]
	// Pick a place inside the page to detect snapping to its first word.
	phone.offset += 7
	cfi := book.CFI(phone.place())
	_, err = s.reading.UpdatePosition(s.ctx, reading.PositionUpdate{UserID: s.user.ID, FileID: f.ID, Source: models.ReadingSourceShishoApp, Locator: models.ReadingLocator{CFI: &cfi}, Percentage: float64(last.Page+1) / float64(last.TotalPages)})
	require.NoError(t, err)
	require.NoError(t, post("upload", batch, &ack))
	remote := pull()
	require.False(t, remote.Own)
	translated, err := book.FromXPointer(remote.Progress)
	require.NoError(t, err)
	got := cardAnchor{translated.Spine, translated.Offset, translated.Element}
	require.Equal(t, phone.cardAnchor, got)
	require.Len(t, s.pluginSessions(), 1)
	if log.applied != nil {
		require.Equal(t, got, *log.applied)
	}
	// Finish after the position handoff, then deliver the old offline
	// batch again. A duplicate must never reopen the finished book.
	require.NoError(t, s.reading.End(s.ctx, s.user.ID, f.BookID, models.ReadThroughOutcomeFinished, time.Now().UTC().Format(time.DateOnly)))
	require.NoError(t, post("upload", batch, &ack))
	var finished koreaderplugin.PullResponse
	require.NoError(t, post("pull", koreaderplugin.PullPayload{Clock: time.Now().Unix(), Statuses: []string{doc}}, &finished))
	require.Contains(t, finished.States, koreaderplugin.PulledState{Document: doc, Status: koreaderplugin.KOReaderStatusFinished})
	require.Equal(t, models.ReadThroughOutcomeFinished, s.outcome(&f))
	require.Len(t, s.pluginSessions(), 1)
	if log.applied != nil {
		require.True(t, log.finished)
	}
	// Encode the server's actual acknowledgment, finished state and source
	// offset. A fixed-size response keeps a partial USB message harmless.
	var complete uint32
	for _, state := range finished.States {
		if state.Document == doc && state.Status == koreaderplugin.KOReaderStatusFinished {
			complete = 1
		}
	}
	buf := binary.LittleEndian.AppendUint32(nil, log.book)
	for _, v := range []int{translated.Spine, translated.Offset, ack.Pages} {
		if v < 0 || v > 128*1024 {
			t.Fatal("USB reply field outside trial limits")
		}
		buf = binary.LittleEndian.AppendUint32(buf, uint32(v))
	}
	buf = binary.LittleEndian.AppendUint32(buf, complete)
	buf = binary.LittleEndian.AppendUint32(buf, crc32.ChecksumIEEE(buf))
	t.Logf("A4_RETURN %x group=%d page=%d", buf, phone.group, phone.local)
	t.Logf("Replayed %d visits, %d seconds, latest phone position %d:%d", len(batch.Pages), total, translated.Spine, translated.Offset)
}
