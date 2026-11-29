package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/pkg/errors"
)

// After each run of the flows, the harness reads its server's log for what
// the app sent that the server didn't know, and fails the run when there's
// any, even with every flow passing: the app shrugs off a server that turns
// it away, so a feature that skipped its capability can fail quietly
// against an older server.

// unknownRequest is something the app sent that the server didn't know, and
// when the server logged it.
type unknownRequest struct {
	At   time.Time
	What string
}

var (
	ansiRE     = regexp.MustCompile("\x1b\\[[0-9;]*m")
	logFieldRE = regexp.MustCompile(`(\w+)=(\S*)`)
)

// unknownRequests lists, once each, what the app sent that the server's log
// in path shows it didn't know. A route the server doesn't have falls to a
// not-found pattern ("/*", or a group's "/mobile/*"); a method a route
// doesn't take is 405; and a field or parameter it doesn't take is 422 with
// the code unknown_parameter. A server from before the access log named the
// code (v0.10.0) can't tell that from a value it refuses, so from one of
// those any 422 counts. A journal event of
// a type the server doesn't know is answered 200, and only its warning
// says so. It reads the console format the server logs in by default, and
// JSON.
func unknownRequests(path string) ([]unknownRequest, error) {
	file, err := os.Open(path) //nolint:gosec // The run's own server log.
	if err != nil {
		return nil, errors.WithStack(err)
	}
	defer file.Close()
	var unknown []unknownRequest
	seen := map[string]bool{}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		entry, ok := parseLogLine(scanner.Text())
		if !ok || !strings.HasPrefix(entry.fields["client_version"], "app/") {
			continue
		}
		f := entry.fields
		var what string
		switch {
		case entry.message == "request handled":
			status := f["status_code"]
			unknownField := status == "422" && (f["error_code"] == "" || f["error_code"] == "unknown_parameter")
			if (status == "404" && strings.HasSuffix(f["route"], "/*")) || status == "405" || unknownField {
				what = fmt.Sprintf("%s %s (%s)", f["method"], f["path"], status)
			}
		case strings.Contains(entry.message, "journal events not taken in"):
			if n := f["not_understood"]; n != "" && n != "0" {
				what = fmt.Sprintf("%s %s: %s events of a type the server doesn't know", f["method"], f["path"], n)
			}
		}
		if what != "" && !seen[what] {
			seen[what] = true
			unknown = append(unknown, unknownRequest{At: entry.at, What: what})
		}
	}
	return unknown, errors.WithStack(scanner.Err())
}

type logEntry struct {
	at      time.Time
	message string
	fields  map[string]string
}

// parseLogLine reads a line of the server's log: "TIME LEVEL message
// key=value..." in the console format, or a JSON object.
func parseLogLine(line string) (logEntry, bool) {
	line = ansiRE.ReplaceAllString(line, "")
	entry := logEntry{fields: map[string]string{}}
	if strings.HasPrefix(line, "{") {
		var values map[string]any
		if err := json.Unmarshal([]byte(line), &values); err != nil {
			return entry, false
		}
		for key, value := range values {
			entry.fields[key] = fmt.Sprint(value)
		}
		if data, ok := values["data"].(map[string]any); ok {
			addLogData(entry.fields, data)
		}
		entry.message = entry.fields["message"]
		entry.at, _ = time.Parse(time.RFC3339, entry.fields["timestamp"])
		return entry, true
	}
	parts := strings.SplitN(line, " ", 3)
	if len(parts) < 3 {
		return entry, false
	}
	var err error
	if entry.at, err = time.Parse(time.RFC3339, parts[0]); err != nil {
		return entry, false
	}
	rest := parts[2]
	if loc := logFieldRE.FindStringIndex(rest); loc != nil {
		entry.message = strings.TrimSpace(rest[:loc[0]])
		rest = rest[loc[0]:]
	} else {
		entry.message = strings.TrimSpace(rest)
		rest = ""
	}
	// A message's own data comes as JSON, which can hold spaces.
	if i := strings.Index(rest, "data={"); i >= 0 {
		var data map[string]any
		decoder := json.NewDecoder(strings.NewReader(rest[i+len("data="):]))
		if decoder.Decode(&data) == nil {
			addLogData(entry.fields, data)
			rest = rest[:i] + rest[i+len("data=")+int(decoder.InputOffset()):]
		}
	}
	for _, m := range logFieldRE.FindAllStringSubmatch(rest, -1) {
		if _, seen := entry.fields[m[1]]; !seen {
			entry.fields[m[1]] = m[2]
		}
	}
	return entry, true
}

// addLogData adds a message's data, which the logger nests under "data", to
// fields, where it doesn't clash with a field of the line's own.
func addLogData(fields map[string]string, data map[string]any) {
	for key, value := range data {
		if _, taken := fields[key]; !taken {
			fields[key] = fmt.Sprint(value)
		}
	}
}

// flowResultRE matches the line Maestro prints as each flow ends, such as
// "[Passed] Browse Books offline (1m 4s)", "(1m)", or "(450ms)".
var flowResultRE = regexp.MustCompile(`\[(?:Passed|Failed)\] (.+?) \([0-9hms ]+\)`)

// flowClock passes Maestro's output on to out, noting when each flow
// ended, so what the server logged can be put down to the flow running
// then.
type flowClock struct {
	out io.Writer
	now func() time.Time

	mu      sync.Mutex
	pending []byte
	ends    []flowEnd
}

type flowEnd struct {
	name string
	at   time.Time
}

func newFlowClock(out io.Writer) *flowClock {
	return &flowClock{out: out, now: time.Now}
}

func (c *flowClock) Write(p []byte) (int, error) {
	c.mu.Lock()
	c.pending = append(c.pending, p...)
	for {
		end := bytes.IndexByte(c.pending, '\n')
		if end < 0 {
			break
		}
		line := ansiRE.ReplaceAllString(string(c.pending[:end]), "")
		if m := flowResultRE.FindStringSubmatch(line); m != nil {
			c.ends = append(c.ends, flowEnd{name: m[1], at: c.now()})
		}
		c.pending = c.pending[end+1:]
	}
	c.mu.Unlock()
	return c.out.Write(p) //nolint:wrapcheck // Passed through as written.
}

// flowAt names the flow running at t: the first to end at or after it, as
// the log's times are to the second. It's "" after the last flow, or for a
// zero t.
func (c *flowClock) flowAt(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, end := range c.ends {
		if !end.at.Before(t) {
			return end.name
		}
	}
	return ""
}

// describeUnknown lists unknown, each with the flow running when the server
// logged it, when there was one.
func describeUnknown(unknown []unknownRequest, clock *flowClock) string {
	lines := make([]string, len(unknown))
	for i, request := range unknown {
		lines[i] = request.What
		if flow := clock.flowAt(request.At); flow != "" {
			lines[i] += ", in " + flow
		}
	}
	return strings.Join(lines, "\n  ")
}
