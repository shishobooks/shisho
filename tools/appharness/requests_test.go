package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// consoleLine is a line of the server's log in its default console format,
// colors and all.
func consoleLine(at, level, message string, fields ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\x1b[90m%s\x1b[0m \x1b[32m%s\x1b[0m %s", at, level, message)
	for i := 0; i+1 < len(fields); i += 2 {
		fmt.Fprintf(&b, " \x1b[36m%s=\x1b[0m%s", fields[i], fields[i+1])
	}
	return b.String() + "\n"
}

func request(at, client, method, path, route, status string) string {
	return consoleLine(at, "INF", "request handled", "client_version", client, "duration", "0.05", "hostname", "mac",
		"method", method, "path", path, "referer", "", "route", route, "status_code", status,
		"user_agent", "Shisho/1 CFNetwork/3860 Darwin/25.0.0")
}

func TestUnknownRequests_NamesWhatTheAppSentThatTheServerDidntHave(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "server.log")
	const app = "app/1.0 (1)"
	log := request("2026-11-28T08:00:01-06:00", app, "GET", "/mobile/changes", "/mobile/changes", "200") +
		// A route the server doesn't have, once each.
		request("2026-11-28T08:00:02-06:00", app, "GET", "/mobile/files/3/pages", "/*", "404") +
		request("2026-11-28T08:00:03-06:00", app, "GET", "/mobile/files/4/pages", "/*", "404") +
		request("2026-11-28T08:00:04-06:00", app, "GET", "/mobile/files/3/pages", "/*", "404") +
		// A 422 from a server that doesn't name the error, in the JSON format.
		`{"level":"info","timestamp":"2026-11-28T08:00:05-06:00","client_version":"app/1.0 (1)","method":"GET","path":"/mobile/changes","route":"/mobile/changes","status_code":422,"message":"request handled"}` + "\n" +
		// From a server that names the error: a parameter it doesn't take,
		// and a value it refuses, which isn't about what it knows.
		consoleLine("2026-11-28T08:00:05-06:00", "INF", "request handled", "client_version", app, "error_code", "unknown_parameter",
			"method", "POST", "path", "/mobile/journal", "route", "/mobile/journal", "status_code", "422") +
		consoleLine("2026-11-28T08:00:05-06:00", "INF", "request handled", "client_version", app, "error_code", "validation_error",
			"method", "GET", "path", "/mobile/stats/day", "route", "/mobile/stats/day", "status_code", "422") +
		// A method a route doesn't take.
		request("2026-11-28T08:00:06-06:00", app, "DELETE", "/mobile/stats", "/mobile/stats", "405") +
		// A journal event of a type it doesn't know, which it answers 200,
		// with the counts in the warning's data, as the server logs them.
		consoleLine("2026-11-28T08:00:07-06:00", "WRN", "shisho app journal events not taken in", "client_version", app,
			"data", `{"clock_offset_seconds":0,"device_id":1,"not_understood":2,"refused":0}`, "method", "POST",
			"path", "/mobile/journal") +
		`{"level":"warn","timestamp":"2026-11-28T08:00:07-06:00","client_version":"app/1.0 (1)","method":"POST","path":"/mobile/journal","data":{"device_id":1,"not_understood":3,"refused":0},"message":"shisho app journal events not taken in"}` + "\n" +
		// Answers that aren't about what the server knows.
		consoleLine("2026-11-28T08:00:08-06:00", "WRN", "shisho app journal events not taken in", "client_version", app,
			"data", `{"device_id":1,"not_understood":0,"refused":1}`, "method", "POST", "path", "/mobile/journal") +
		// Data with spaces in it, as a path has.
		consoleLine("2026-11-28T08:00:08-06:00", "WRN", "could not count words", "data", `{"filepath":"/library/Harness Picture Book/book.epub"}`, "type", "scan") +
		request("2026-11-28T08:00:09-06:00", app, "GET", "/mobile/books/9/cover", "/mobile/books/:id/cover", "404") +
		request("2026-11-28T08:00:10-06:00", app, "GET", "/mobile/changes", "/mobile/changes", "426") +
		// Not the app.
		request("2026-11-28T08:00:11-06:00", "unknown", "GET", "/api/nothing", "/*", "404") +
		consoleLine("2026-11-28T08:00:12-06:00", "ERR", "server error", "error", "boom")
	require.NoError(t, os.WriteFile(path, []byte(log), 0o600))

	unknown, err := unknownRequests(path)
	require.NoError(t, err)
	at := func(s string) time.Time {
		parsed, err := time.Parse(time.RFC3339, "2026-11-28T08:00:0"+s+"-06:00")
		require.NoError(t, err)
		return parsed
	}
	assert.Equal(t, []unknownRequest{
		{At: at("2"), What: "GET /mobile/files/3/pages (404)"},
		{At: at("3"), What: "GET /mobile/files/4/pages (404)"},
		{At: at("5"), What: "GET /mobile/changes (422)"},
		{At: at("5"), What: "POST /mobile/journal (422)"},
		{At: at("6"), What: "DELETE /mobile/stats (405)"},
		{At: at("7"), What: "POST /mobile/journal: 2 events of a type the server doesn't know"},
		{At: at("7"), What: "POST /mobile/journal: 3 events of a type the server doesn't know"},
	}, unknown)
}

func TestFlowClock_NamesTheFlowARequestCameDuring(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	start := time.Date(2026, 11, 28, 8, 0, 0, 0, time.UTC)
	now := start
	clock := &flowClock{out: &out, now: func() time.Time { return now }}

	now = start.Add(10 * time.Second)
	_, _ = clock.Write([]byte("\x1b[32m[Passed]\x1b[0m Browse Books offline (1m 4s)\n[Fai"))
	now = start.Add(30 * time.Second)
	_, _ = clock.Write([]byte("led] Download, share, then listen (2m 1s) (Assertion is false: \"Downloaded\")\n"))
	now = start.Add(40 * time.Second)
	_, _ = clock.Write([]byte("[Passed] A minute exactly (1m)\n[Passed] Quick (450ms)\n"))
	assert.Contains(t, out.String(), "Browse Books offline", "it passes Maestro's output on")

	assert.Equal(t, "Browse Books offline", clock.flowAt(start.Add(5*time.Second)))
	assert.Equal(t, "Browse Books offline", clock.flowAt(start.Add(10*time.Second)))
	assert.Equal(t, "Download, share, then listen", clock.flowAt(start.Add(11*time.Second)))
	assert.Equal(t, "A minute exactly", clock.flowAt(start.Add(31*time.Second)), "however Maestro writes the time")
	assert.Empty(t, clock.flowAt(start.Add(41*time.Second)), "after the last flow")
	assert.Empty(t, clock.flowAt(time.Time{}), "a line without a time")
}
