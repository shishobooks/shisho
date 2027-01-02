package main

import (
	"bytes"
	"context"
	"crypto/md5" //nolint:gosec // The sync protocol's.
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/fingerprint"
)

// crossInkReader is the made-up hardware id the replay sends as the
// reader's own, in place of a real reader's address.
const crossInkReader = "crossink-02005e0000a4"

// crossInkScenarios are the replays, each the requests CrossInk 2.1.0's
// stats sync sends in that order (ReadingSyncUpload.cpp): the summary check
// Authenticate makes, the all-time counters, each session in its own
// request, then the book's counters, as Sync Reading Stats and Sync Book do.
var crossInkScenarios = map[string]string{
	"samples":    "two sessions, 60 and 37 seconds, 11 minutes apart, whose book counters count one session",
	"four":       "four sessions totaling 124 seconds, a minute apart, which make one Reading Session, whose book counters show 148",
	"finish":     "the book's counters not finished, then Mark as Finished dated -day, under counters of its own",
	"old-finish": "the same two snapshots again, as an old replay after a reread began",
	"unfinish":   "after finish, Mark as Unfinished: the same counters not finished, still dated -day",
	"summary":    "only the summary check, to see the Device's session totals",
}

// runCrossInk replays a CrossInk scenario against a Shisho sync server, as
// the reader's stats sync would send it, printing each request's status and
// reply and, last, the Device's session totals from the summary.
func runCrossInk(args []string) error {
	flags := flag.NewFlagSet("crossink", flag.ExitOnError)
	server := flags.String("server", "", "the Sync Server URL on the CrossInk Device's page, such as http://localhost:3789/koreader")
	user := flags.String("user", "", "your Shisho username")
	password := flags.String("password", "", "the CrossInk Device's password")
	book := flags.String("book", "", "an EPUB downloaded from Shisho, whose bytes name the book, as Binary matching does")
	document := flags.String("document", "", "the book's document hash, instead of -book")
	clock := flags.String("clock", "", "the reader's clock when the first session began, such as 2027-01-01T23:59:30-06:00 (default so the last ends a minute ago)")
	day := flags.String("day", "", "the day Mark as Finished dates a finish, YYYY-MM-DD (default the -clock day)")
	dropAck := flags.Bool("drop-ack", false, "lose each acknowledgment once, as a reader that restarts before reading it, and send the request again")
	reverse := flags.Bool("reverse", false, "send the sessions last first")
	times := flags.Int("times", 1, "replay the scenario this many times")
	flags.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: mise crossink:replay -- -server URL -user NAME -password PASSWORD (-book PATH | -document HASH) [flags] SCENARIO")
		fmt.Fprintln(os.Stderr, "\nScenarios:")
		names := make([]string, 0, len(crossInkScenarios))
		for name := range crossInkScenarios {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			fmt.Fprintf(os.Stderr, "  %-10s %s\n", name, crossInkScenarios[name])
		}
		fmt.Fprintln(os.Stderr, "\nThe finish scenarios change a Read-through only once the book has one: sync a")
		fmt.Fprintln(os.Stderr, "position for it first, then check the book's status in Shisho after each.")
		fmt.Fprintln(os.Stderr, "\nFlags:")
		flags.PrintDefaults()
	}
	_ = flags.Parse(args)
	if flags.NArg() != 1 || crossInkScenarios[flags.Arg(0)] == "" || *server == "" || *user == "" || *password == "" {
		flags.Usage()
		os.Exit(2)
	}
	scenario := flags.Arg(0)

	doc := *document
	if *book != "" {
		hash, err := fingerprint.ComputeKOReaderPartialMD5(*book)
		if err != nil {
			return errors.Wrap(err, "hash the book")
		}
		doc = hash
	}
	if doc == "" && scenario != "summary" {
		return errors.New("-book or -document names the book")
	}
	gaps := map[string]time.Duration{"samples": 11 * time.Minute, "four": time.Minute}
	lengths := map[string][]int{"samples": {60, 37}, "four": {41, 30, 28, 25}}
	totals := map[string]int{"samples": 97, "four": 148}
	span := time.Minute
	for i, seconds := range lengths[scenario] {
		span += time.Duration(seconds) * time.Second
		if i > 0 {
			span += gaps[scenario]
		}
	}
	start := time.Now().Add(-span).Truncate(time.Second)
	if *clock != "" {
		parsed, err := time.Parse(time.RFC3339, *clock)
		if err != nil {
			return errors.Wrap(err, "-clock")
		}
		start = parsed
	}
	finishDay := start.Format(time.DateOnly)
	if *day != "" {
		if _, err := time.Parse(time.DateOnly, *day); err != nil {
			return errors.Wrap(err, "-day")
		}
		finishDay = *day
	}

	r := &crossInkReplay{
		server: strings.TrimRight(*server, "/"), user: *user, key: md5Hex(*password),
		document: doc, dropAck: *dropAck, client: &http.Client{Timeout: 15 * time.Second},
	}
	before, err := r.summary()
	if err != nil {
		return err
	}
	for range max(1, *times) {
		var err error
		switch scenario {
		case "samples", "four":
			err = r.sessionsThenCounters(start, lengths[scenario], gaps[scenario], totals[scenario], *reverse)
		case "finish", "old-finish":
			err = r.finish(finishDay)
		case "unfinish":
			err = r.unfinish(finishDay)
		}
		if err != nil {
			return err
		}
	}
	after, err := r.summary()
	if err != nil {
		return err
	}
	fmt.Printf("Totals for this Device: %d measured sessions, %d seconds; %d estimated, %d seconds\n",
		after.MeasuredSessions, after.MeasuredSeconds, after.EstimatedSessions, after.EstimatedSeconds)
	added := after.MeasuredSeconds - before.MeasuredSeconds
	fmt.Printf("This replay added %d measured sessions, %d seconds\n", after.MeasuredSessions-before.MeasuredSessions, added)
	if total := totals[scenario]; total > 0 && added == 0 {
		fmt.Println("Nothing new was recorded. That's expected when this -clock was replayed before. Otherwise, check that the book is in a library the Device reaches.")
	}
	return nil
}

// crossInkSummary is the summary check's reply.
type crossInkSummary struct {
	MeasuredSessions  int `json:"measured_sessions"`
	MeasuredSeconds   int `json:"measured_seconds"`
	EstimatedSessions int `json:"estimated_sessions"`
	EstimatedSeconds  int `json:"estimated_seconds"`
}

// summary makes the summary check, as Authenticate does, and reads the
// Device's totals from its reply.
func (r *crossInkReplay) summary() (crossInkSummary, error) {
	var summary crossInkSummary
	reply, err := r.send("GET", "/api/v1/stats/summary", nil)
	if err != nil {
		return summary, err
	}
	return summary, errors.Wrap(json.Unmarshal(reply, &summary), "read the summary")
}

type crossInkReplay struct {
	server, user, key, document string
	dropAck                     bool
	client                      *http.Client
}

// sessionsThenCounters sends the all-time counters, a session of each of
// seconds, from start and gap apart, and the book's counters, which count
// one session of total seconds. A session's id comes from the book and its
// start, so a replay of the same one sends the same id, as the reader's
// retry does.
func (r *crossInkReplay) sessionsThenCounters(start time.Time, seconds []int, gap time.Duration, total int, reverse bool) error {
	if err := r.global(start, total); err != nil {
		return err
	}
	_, offset := start.Zone()
	var items []map[string]any
	at := start
	for i, s := range seconds {
		items = append(items, map[string]any{
			"session_id": md5Hex(fmt.Sprintf("%s %d %d", r.document, start.Unix(), i)),
			"document":   r.document, "started_at": at.Unix(), "ended_at": at.Unix() + int64(s), "seconds": s,
			"utc_offset_minutes": offset / 60, "start_progress_permille": 260 + i, "end_progress_permille": 261 + i,
		})
		at = at.Add(time.Duration(s)*time.Second + gap)
	}
	if reverse {
		slices.Reverse(items)
	}
	for _, item := range items {
		// The firmware's format, one session to a request.
		if _, err := r.send("PUT", "/api/v1/stats/sessions", map[string]any{"device_id": crossInkReader, "items": []any{item}}); err != nil {
			return err
		}
	}
	return r.books(map[string]any{"sessions": 1, "seconds": total, "pages": len(seconds), "completed": false, "finished_date": 0})
}

// finish sends the book's counters unfinished, then finished on day with
// the same counters, as Mark as Finished changes only the flag and date.
// They're counters of their own, as after a reset, so the session
// scenarios' counters for the book can't make them stale.
func (r *crossInkReplay) finish(day string) error {
	at, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return errors.WithStack(err)
	}
	counters := finishCounters(r.document)
	for _, finished := range []map[string]any{{"completed": false, "finished_date": 0}, {"completed": true, "finished_date": at.Unix()}} {
		item := map[string]any{}
		for k, v := range counters {
			item[k] = v
		}
		for k, v := range finished {
			item[k] = v
		}
		if err := r.books(item); err != nil {
			return err
		}
	}
	return nil
}

// unfinish sends the finish scenario's counters not finished, still dated
// day, as Mark as Unfinished leaves them.
func (r *crossInkReplay) unfinish(day string) error {
	at, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return errors.WithStack(err)
	}
	item := finishCounters(r.document)
	item["completed"], item["finished_date"] = false, at.Unix()
	return r.books(item)
}

// finishCounters are the finish scenarios' counters for document, under
// their own counter id.
func finishCounters(document string) map[string]any {
	return map[string]any{"sessions": 1, "seconds": 148, "pages": 3, "counter_id": md5Hex("finish " + document)}
}

// global sends the all-time counters with one day's time, as CrossInk's
// StatsUploadPayload::global does, which it needs acknowledged before it
// sends sessions.
func (r *crossInkReplay) global(start time.Time, seconds int) error {
	history := make([]byte, 92)
	_, err := r.send("PUT", "/api/v1/stats/counters/global", map[string]any{
		"device_id": crossInkReader, "device": "CrossInk", "v": 5, "sessions": 1, "seconds": seconds, "pages": 3,
		"completed": 0, "counter_id": md5Hex("global " + r.document), "tod": []int{0, 0, 0, seconds},
		"dow": []int{0, 0, 0, 0, 0, seconds, 0}, "anchor_day": 9862, "streak": 1,
		"history_b64": base64.StdEncoding.EncodeToString(history),
		"daily":       []any{map[string]any{"date": start.Format(time.DateOnly), "seconds": seconds, "counter_id": md5Hex("daily " + r.document)}},
	})
	return err
}

// books sends the book's counters with fields over the fixed ones, under one
// counter id for the book, as StatsUploadPayload::BookBatch formats them.
func (r *crossInkReplay) books(fields map[string]any) error {
	item := map[string]any{
		"document": r.document, "v": 5, "avg_fwd": 37, "pace_n": 3, "eta": 5402, "start_manual": false,
		"finish_manual": false, "start_date": 0, "counter_id": md5Hex("book " + r.document),
		"tod": []int{0, 0, 0, 0}, "dow": []int{0, 0, 0, 0, 0, 0, 0},
	}
	for k, v := range fields {
		item[k] = v
	}
	_, err := r.send("PUT", "/api/v1/stats/counters/books", map[string]any{"device_id": crossInkReader, "items": []any{item}})
	return err
}

// send makes one request as CrossInk's StatsUploadClient does and prints
// its reply. With dropAck, a PUT's first reply is thrown away unread and the
// request sent again.
func (r *crossInkReplay) send(method, path string, body any) ([]byte, error) {
	attempts := 1
	if r.dropAck && method == "PUT" {
		attempts = 2
	}
	var reply []byte
	for attempt := 1; attempt <= attempts; attempt++ {
		var payload io.Reader
		if body != nil {
			raw, err := json.Marshal(body)
			if err != nil {
				return nil, errors.WithStack(err)
			}
			payload = bytes.NewReader(raw)
		}
		req, err := http.NewRequestWithContext(context.Background(), method, r.server+path, payload)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		req.Header.Set("Accept", "application/json")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("x-auth-user", r.user)
		req.Header.Set("x-auth-key", r.key)
		res, err := r.client.Do(req)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		reply, err = io.ReadAll(io.LimitReader(res.Body, 4096))
		_ = res.Body.Close()
		if err != nil {
			return nil, errors.WithStack(err)
		}
		if attempt < attempts {
			fmt.Printf("%s %s: acknowledgment lost, sending again\n", method, path)
			continue
		}
		fmt.Printf("%s %s: %d %s\n", method, path, res.StatusCode, strings.TrimSpace(string(reply)))
		if res.StatusCode != http.StatusOK {
			return nil, errors.Errorf("%s %s answered %d", method, path, res.StatusCode)
		}
	}
	return reply, nil
}

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s)) //nolint:gosec // The sync protocol's.
	return hex.EncodeToString(sum[:])
}
