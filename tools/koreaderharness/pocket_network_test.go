//go:build koreaderharness && pocket

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"testing"
	"testing/iotest"
	"time"

	"github.com/shishobooks/shisho/pkg/koreaderplugin"
	"github.com/stretchr/testify/require"
)

// Each scenario owns a link. Commands and requests run serially, so switching
// this reader offline never changes the host, KOReader or the server.
type pocketLink struct {
	offline, timeout, loseNextReply, cutDownload bool
}

func (link *pocketLink) RoundTrip(req *http.Request) (*http.Response, error) {
	if link.offline || link.timeout {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		if link.offline {
			return nil, syscall.ENETUNREACH
		}
		return nil, context.DeadlineExceeded
	}
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		return resp, err
	}
	if link.loseNextReply {
		link.loseNextReply = false
		_ = resp.Body.Close()
		return nil, io.ErrUnexpectedEOF
	}
	if link.cutDownload && req.Method == http.MethodGet && req.URL.Path != "/manifest" {
		resp.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(io.LimitReader(resp.Body, 128), iotest.ErrReader(io.ErrUnexpectedEOF)), resp.Body}
	}
	return resp, nil
}

type pocketFrame struct {
	More                                                        bool `json:"more_visits"`
	Key                                                         string
	Waiting                                                     int
	Rows                                                        []koreaderplugin.PageRowPayload `json:"pending_visits"`
	Chapter, Chapters, Page, Pages, First, End, Anchor, Seconds int
	Finished, Pending, Sleeping                                 bool
	LastStart                                                   int64 `json:"last_start"`
	LastDuration                                                int   `json:"last_duration"`
	LastPage                                                    int   `json:"last_page"`
	LastPages                                                   int   `json:"last_pages"`
	Attempts                                                    int
	Retry                                                       int `json:"retry_in"`
	At                                                          int64
	Sync                                                        string
}

// The same process stays alive while the test changes network conditions.
// The driver answers each request before allowing virtual time to continue.
type pocketDriver struct {
	t      *testing.T
	cmd    *exec.Cmd
	input  io.WriteCloser
	output *json.Decoder
	sync   func(pocketFrame) bool
}

func startPocket(t *testing.T, path, dir string, start int64, sync func(pocketFrame) bool, options ...string) *pocketDriver {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	t.Cleanup(cancel)
	args := []string{"--headless", "--sync-driver", "--file", path, "--state", dir, "--start", strconv.FormatInt(start, 10)}
	cmd := exec.CommandContext(ctx, "../../tmp/pocket/reader", append(args, options...)...)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	require.NoError(t, err)
	out, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	d := &pocketDriver{t, cmd, in, json.NewDecoder(out), sync}
	t.Cleanup(d.close)
	for {
		var open pocketFrame
		require.NoError(t, d.output.Decode(&open))
		require.Equal(t, "open", open.Sync)
		if !d.answer(open) || !open.More {
			return d
		}
	}
}

func (d *pocketDriver) close() {
	d.t.Helper()
	if d.cmd.ProcessState == nil {
		_ = d.input.Close()
		err := d.cmd.Wait()
		if !d.t.Failed() {
			require.NoError(d.t, err)
		}
	}
}

func (d *pocketDriver) answer(f pocketFrame) bool {
	d.t.Helper()
	reply := "retry"
	if d.sync(f) {
		reply = "ok"
	}
	d.t.Logf("Pocket %s at %d, %s", f.Sync, f.At, reply)
	_, err := fmt.Fprintln(d.input, reply)
	require.NoError(d.t, err)
	return reply == "ok"
}

func (d *pocketDriver) step(command string) pocketFrame {
	d.t.Helper()
	require.NotEmpty(d.t, command)
	_, err := fmt.Fprintln(d.input, command)
	require.NoError(d.t, err)
	for {
		var f pocketFrame
		require.NoError(d.t, d.output.Decode(&f), command)
		if f.Sync == "" {
			return f
		}
		d.answer(f)
	}
}
