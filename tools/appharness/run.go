package main

import (
	"cmp"
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pkg/errors"
)

// flowDevice is the simulator or emulator a run's flows drive, with the app
// installed. Release it when the run ends.
type flowDevice struct {
	// id is what Maestro calls it, and kind what the run's messages do.
	id, kind string
	// cloned says the device was made for this run, so it has never run a
	// flow.
	cloned  bool
	release func()
	// app ends the app's process and says whether it runs, or is nil where
	// flows can't ask for that.
	app appProcess
}

// appProcess is the app's process on a device, for flows that check what
// the app does after the system ends it in the background.
type appProcess interface {
	// end ends the process as the system does to free memory: at once,
	// keeping what a force stop takes away, such as its media button.
	end(ctx context.Context) error
	// playing says whether the app's media session plays, which a flow
	// can't see from outside the app.
	playing(ctx context.Context) (bool, error)
}

// flowRun is one Maestro run of the flows in flows (or the shard of them
// named "i/n"), against a server of its own, on the device it takes.
type flowRun struct {
	signoff bool
	retry   []string
	// device takes the device the flows drive, with the server at serverURLs
	// in its reach: on iOS, the worktree's simulator for purpose.
	device                      func(ctx context.Context, r flowRun, serverURLs []string) (*flowDevice, error)
	root, appPath, appID, flows string
	shard, purpose              string
	// serverBinary is the server the flows run against, or "" for one built
	// from root; serverName names what it was built from, in what the run
	// prints. releaseTag is the release's tag, for a server built from one,
	// and everyFlow runs every flow against it, not only the release check.
	serverBinary, serverName, releaseTag string
	everyFlow                            bool
	// waiting names the flows the platform's app can't run yet, and why.
	waiting map[string]string
	// platform is the app's, ios or android, which runs only the flows for
	// both and its own.
	platform string
	// out, when set, is the run's folder, kept; keep keeps a temporary one.
	out            string
	keep           bool
	stdout, stderr io.Writer
	// shutdownAfter shuts the simulator down once the run ends, for one only
	// a parallel run uses, which would otherwise hold its memory for no one.
	shutdownAfter bool
}

func runFlows(ctx context.Context, r flowRun) error {
	ctx = withLog(ctx, r.stderr)
	flowPaths, held, err := selectFlows(r.flows, flowSelection{retry: r.retry, shard: r.shard, releaseTag: r.releaseTag, everyFlow: r.everyFlow, waiting: r.waiting, platform: r.platform})
	if err != nil {
		return err
	}
	for _, path := range held {
		fmt.Fprintf(r.stderr, "appharness: %s checks a server change from a later release than %s, so it doesn't run against it\n", filepath.Base(path), r.releaseTag)
	}
	for _, name := range slices.Sorted(maps.Keys(r.waiting)) {
		fmt.Fprintf(r.stderr, "appharness: %s waits for %s, so it doesn't run\n", name, r.waiting[name])
	}
	// Maestro takes the whole folder when the run does, and the flows one by
	// one otherwise.
	flowArgs := []string{r.flows}
	if r.shard != "" || r.releaseTag != "" {
		fmt.Fprintf(r.stderr, "appharness: %s runs %d flows\n", cmp.Or(r.shard, "the release check"), len(flowPaths))
	}
	all, err := topLevelFlowPaths(r.flows)
	if err != nil {
		return err
	}
	if len(flowPaths) != len(all) {
		flowArgs = flowPaths
	}
	if len(flowPaths) == 0 {
		return nil
	}

	var dir string
	keep := r.keep
	if r.out != "" {
		var err error
		if dir, err = filepath.Abs(r.out); err != nil {
			return errors.WithStack(err)
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return errors.WithStack(err)
		}
		keep = true
	} else {
		run, err := makeRunDir(os.TempDir(), flowsRunPrefix, keep)
		if err != nil {
			return err
		}
		defer run.Close()
		dir = run.Path
	}
	if keep {
		fmt.Fprintln(r.stderr, "appharness: keeping", dir)
	}
	root := r.root

	library := filepath.Join(dir, "library")
	if err := writeFixtures(ctx, root, library, false); err != nil {
		return errors.Wrap(err, "make fixtures")
	}
	srv, err := startServer(ctx, root, dir, r.serverBinary, "127.0.0.1", 0)
	if err != nil {
		return err
	}
	defer srv.Stop()
	if err := srv.seed(ctx, library, harnessPassword, false); err != nil {
		return err
	}
	if err := cheapenPasswords(ctx, filepath.Join(dir, "data.sqlite"), map[string]string{
		harnessUsername: harnessPassword, readerUsername: readerPassword,
	}); err != nil {
		return err
	}

	offers, err := flowOffers(ctx, r, srv, flowPaths)
	if err != nil {
		return err
	}

	control, err := startControl(ctx, srv)
	if err != nil {
		return err
	}
	defer control.Close()

	device, err := r.device(ctx, r, []string{srv.URL, control.hold.URL})
	if err != nil {
		return err
	}
	defer device.release()
	control.setApp(device.app)

	fmt.Fprintf(r.stderr, "appharness: server %s, %s %s\n", srv.URL, device.kind, device.id)
	clock := newFlowClock(r.stdout)
	maestro := maestroRun{
		device: device.id, stdout: clock, stderr: r.stderr,
		args: append([]string{
			"-e", "APP_ID=" + r.appID,
			"-e", "SERVER=" + srv.URL,
			"-e", "USERNAME=" + harnessUsername,
			"-e", "PASSWORD=" + harnessPassword,
			"-e", "READER_USERNAME=" + readerUsername,
			"-e", "READER_PASSWORD=" + readerPassword,
			"-e", "CONTROL=" + control.URL,
			"-e", "HOLD_SERVER=" + control.hold.URL,
		}, offers...),
	}
	flowArgs, warmUp := warmUpKeyboard(r.flows, flowPaths, flowArgs, device.cloned)
	if warmUp != "" {
		fmt.Fprintln(r.stderr, "appharness: the device is new, so it opens a keyboard once before the flows")
	}
	ranAgain, err := runFlowsAgainIfDriverLost(r.stderr, dir, flowPaths, flowArgs, warmUp, func(debugDir, report string, flows []string) error {
		return maestro.run(ctx, debugDir, report, flows)
	})
	// Said again last, where it isn't lost in the flows' output, as when a
	// signoff passes only because flows ran again.
	if ranAgain != "" {
		defer fmt.Fprintln(r.stderr, "appharness:", ranAgain)
	}
	if err != nil {
		if !keep && r.signoff {
			// Read server.log below before moving it out of the run folder.
			defer func() {
				dest, saveErr := keepSignoffDiagnostics(dir)
				if saveErr != nil {
					fmt.Fprintln(r.stderr, "appharness: couldn't keep all the diagnostics:", saveErr)
				}
				if dest != "" {
					fmt.Fprintln(r.stderr, "appharness: signoff failure diagnostics in", dest)
				}
			}()
		} else if !keep {
			fmt.Fprintln(r.stderr, "appharness: a flow failed; run with -keep to keep the server log and Maestro's screenshots")
		}
		err = errors.Wrap(err, "maestro")
	}
	// Even with every flow passing: the app is lenient with a server that
	// turns it away, so a flow can pass while a feature quietly fails.
	unknown, logErr := unknownRequests(filepath.Join(dir, "server.log"))
	if logErr != nil {
		return stderrors.Join(err, errors.Wrap(logErr, "read the server log"))
	}
	if len(unknown) > 0 {
		err = stderrors.Join(err, errors.Errorf(
			"the app sent what the server built from %s doesn't know, so what sends it needs a capability the app checks for first (ADR 0020, mobile/AGENTS.md):\n  %s",
			r.serverName, describeUnknown(unknown, clock)))
	} else if err != nil && r.signoff && ranAgain == "" && ctx.Err() == nil {
		// A driver recovery has two reports. Neither alone accounts for
		// the final result of every flow, so require a full signoff.
		return signoffFailure(err, dir, flowPaths, warmUp)
	}
	return err
}

// flowOffers returns the Maestro arguments setting each OFFERS_ variable
// from what srv lists (capabilities.go), and prints which of the flows at
// paths check that a feature is hidden, so a run against an older server
// says which way it judged them.
func flowOffers(ctx context.Context, r flowRun, srv *server, paths []string) ([]string, error) {
	listed, err := serverCapabilities(ctx, srv.URL)
	if err != nil {
		return nil, errors.Wrap(err, "ask the server what it lists")
	}
	for _, path := range paths {
		header, err := readFlowHeader(path)
		if err != nil {
			return nil, err
		}
		var missing []string
		for _, capability := range header.Capabilities {
			if !slices.Contains(listed, capability) {
				missing = append(missing, capability)
			}
		}
		if len(missing) > 0 {
			fmt.Fprintf(r.stderr, "appharness: %s checks the app hides what needs %s, which the server built from %s doesn't list\n",
				filepath.Base(path), strings.Join(missing, ", "), r.serverName)
		}
	}
	var args []string
	for _, env := range offersEnv(appCapabilities(), listed) {
		args = append(args, "-e", env)
	}
	return args, nil
}

// control is an HTTP endpoint the flows call to change the world around the
// app, such as taking the server offline, since a flow can't reach the
// host's processes itself.
type control struct {
	URL      string
	listener net.Listener
	// hold is another address for the server, where a flow can hold
	// Files' downloads (POST /downloads/hold).
	hold *holdProxy

	mu  sync.Mutex
	app appProcess
}

func startControl(ctx context.Context, srv *server) (*control, error) {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, errors.WithStack(err)
	}
	hold, err := startHoldProxy(ctx, srv.URL)
	if err != nil {
		_ = listener.Close()
		return nil, err
	}
	c := &control{hold: hold}
	var mu sync.Mutex
	var offlineAt, onlineAt time.Time
	// A script that throws fails its flow with no message in Maestro's
	// output, so a failed request says why here.
	refuse := func(w http.ResponseWriter, r *http.Request, status int, err error) {
		fmt.Fprintf(logOut(ctx), "appharness: control %s failed: %v\n", r.URL.Path, err)
		http.Error(w, err.Error(), status)
	}
	fail := func(w http.ResponseWriter, r *http.Request, err error) {
		refuse(w, r, http.StatusInternalServerError, err)
	}
	// The app's process, or false once it has answered that this
	// platform's flows can't reach it.
	appOrRefuse := func(w http.ResponseWriter, r *http.Request) (appProcess, bool) {
		app := c.currentApp()
		if app == nil {
			refuse(w, r, http.StatusNotImplemented, errors.New("this platform's flows can't reach the app's process"))
		}
		return app, app != nil
	}
	mux := http.NewServeMux()
	// A script asking for a route that isn't one, or with the wrong method,
	// gets here rather than the mux's own unlogged 404 or 405.
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		refuse(w, r, http.StatusNotFound, errors.Errorf("no control route %s %s", r.Method, r.URL.Path))
	})
	// The app can't reach a stopped server, as it can't in airplane mode.
	mux.HandleFunc("POST /offline", func(w http.ResponseWriter, _ *http.Request) {
		srv.Stop()
		mu.Lock()
		offlineAt = time.Now()
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	// Files' downloads asked for through the hold proxy's address (HOLD_SERVER)
	// get nothing, not even their headers, until POST /downloads/release,
	// so a Download stays on its way with the server online.
	mux.HandleFunc("POST /downloads/hold", func(w http.ResponseWriter, _ *http.Request) {
		hold.hold()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /downloads/release", func(w http.ResponseWriter, _ *http.Request) {
		hold.letGo()
		w.WriteHeader(http.StatusNoContent)
	})
	// The server comes back on the same address and seeded data, accepting
	// its own range of app protocols. A flow that needs the server calls it
	// first, in case an earlier flow left it offline, on a fresh database,
	// or refusing the app.
	mux.HandleFunc("POST /online", func(w http.ResponseWriter, r *http.Request) {
		// Nor does it hold downloads an earlier flow left held.
		hold.letGo()
		srv.ownAppProtocols()
		if err := srv.seededDatabase(r.Context()); err != nil {
			fail(w, r, err)
			return
		}
		mu.Lock()
		onlineAt = time.Now()
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	// The server restarts accepting only the app protocols in ?range=, such
	// as 3-3 to refuse the app as too old, or 0-0 to refuse it as too new
	// for the server. POST /online puts its own range back.
	mux.HandleFunc("POST /app-protocols", func(w http.ResponseWriter, r *http.Request) {
		protocols := r.URL.Query().Get("range")
		if protocols == "" {
			refuse(w, r, http.StatusBadRequest, errors.New("range must be MIN-MAX, such as 2-2"))
			return
		}
		if err := srv.acceptAppProtocols(r.Context(), protocols); err != nil {
			fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	// A server set up again from scratch at the same address: an empty
	// database, with only the harness account, made again as the first
	// admin. POST /online brings the seeded one back.
	var freshLogStart int64 = -1
	mux.HandleFunc("POST /fresh-server", func(w http.ResponseWriter, r *http.Request) {
		logStart, err := srv.freshDatabase(r.Context())
		if err != nil {
			fail(w, r, err)
			return
		}
		mu.Lock()
		freshLogStart = logStart
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	})
	// How many journal requests reached the fresh server, from its log, to
	// check the app sent it nothing meant for the server it replaced.
	mux.HandleFunc("GET /fresh-server/journal-requests", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		logStart := freshLogStart
		mu.Unlock()
		if logStart < 0 {
			refuse(w, r, http.StatusConflict, errors.New("no fresh server was started"))
			return
		}
		count, err := journalRequests(filepath.Join(srv.dir, "server.log"), logStart)
		if err != nil {
			fail(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(journalRequestCount{Count: count})
	})
	// The second account loses, or gets back, access to the harness's
	// Library, as an admin would change it on the web.
	mux.HandleFunc("POST /reader-access", func(w http.ResponseWriter, r *http.Request) {
		if err := setReaderAccess(r.Context(), filepath.Join(srv.dir, "data.sqlite"), r.URL.Query().Get("access") != "none"); err != nil {
			fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	// The second account's password becomes ?temporary=, which an admin
	// set as temporary, or without it goes back to the one it was seeded
	// with.
	mux.HandleFunc("POST /reader-password", func(w http.ResponseWriter, r *http.Request) {
		password, temporary := r.URL.Query().Get("temporary"), true
		if password == "" {
			password, temporary = readerPassword, false
		}
		if err := setReaderPassword(r.Context(), filepath.Join(srv.dir, "data.sqlite"), password, temporary); err != nil {
			fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	// What the server holds of the harness user's reading or listening to
	// the Book titled ?title=, read from its database, which works offline
	// too.
	mux.HandleFunc("GET /reading", func(w http.ResponseWriter, r *http.Request) {
		state, err := readReading(r.Context(), filepath.Join(srv.dir, "data.sqlite"), r.URL.Query().Get("title"))
		if err != nil {
			fail(w, r, err)
			return
		}
		mu.Lock()
		state.OfflineAt, state.OnlineAt = unixOrZero(offlineAt), unixOrZero(onlineAt)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(state)
	})
	// The harness user's Bookmarks in the Book titled ?title=, to check what
	// the app made offline reached the server.
	mux.HandleFunc("GET /bookmarks", func(w http.ResponseWriter, r *http.Request) {
		bookmarks, err := readBookmarks(r.Context(), filepath.Join(srv.dir, "data.sqlite"), r.URL.Query().Get("title"))
		if err != nil {
			fail(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(bookmarks)
	})
	// Deletes the Bookmarks in the Book titled ?title=, for a flow that
	// checks the ones it makes.
	mux.HandleFunc("POST /bookmarks/clear", func(w http.ResponseWriter, r *http.Request) {
		if err := clearBookmarks(r.Context(), filepath.Join(srv.dir, "data.sqlite"), r.URL.Query().Get("title")); err != nil {
			fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	// The harness user's reading record: the latest outcome and whether
	// there's a place for each Book in ?titles= (comma-separated), To Read,
	// their Lists, and their listening time.
	mux.HandleFunc("GET /record", func(w http.ResponseWriter, r *http.Request) {
		record, err := readRecord(r.Context(), filepath.Join(srv.dir, "data.sqlite"), splitParam(r.URL.Query().Get("titles")))
		if err != nil {
			fail(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(record)
	})
	// Takes the Books in ?titles= back to unread, off To Read, and deletes
	// the harness user's Lists in ?lists=, for a flow that checks what it
	// changes.
	mux.HandleFunc("POST /record/reset", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if err := resetRecord(r.Context(), filepath.Join(srv.dir, "data.sqlite"), splitParam(q.Get("titles")), splitParam(q.Get("lists"))); err != nil {
			fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	// The app's process ends as the system ends a background app, which
	// keeps its media button, unlike a force stop.
	mux.HandleFunc("POST /app/end", func(w http.ResponseWriter, r *http.Request) {
		app, ok := appOrRefuse(w, r)
		if !ok {
			return
		}
		if err := app.end(r.Context()); err != nil {
			fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	// Says whether the app's media session plays, waiting up to ?ms=
	// milliseconds (at most 5 s) for it to, as after a media button.
	mux.HandleFunc("GET /app/playing", func(w http.ResponseWriter, r *http.Request) {
		ms, err := strconv.Atoi(r.URL.Query().Get("ms"))
		if err != nil || ms < 0 || ms > 5000 {
			refuse(w, r, http.StatusBadRequest, errors.New("ms must be 0 to 5000"))
			return
		}
		app, ok := appOrRefuse(w, r)
		if !ok {
			return
		}
		deadline := time.Now().Add(time.Duration(ms) * time.Millisecond)
		for {
			playing, err := app.playing(r.Context())
			if err != nil {
				fail(w, r, err)
				return
			}
			if playing || time.Now().After(deadline) {
				_ = json.NewEncoder(w).Encode(appPlaying{Playing: playing})
				return
			}
			select {
			case <-time.After(200 * time.Millisecond):
			case <-r.Context().Done():
				return
			}
		}
	})
	// Answers after ?ms= milliseconds, at most 5 s: Maestro's scripts have no
	// sleep, so the assert_*.js scripts wait here between polls.
	mux.HandleFunc("GET /wait", func(w http.ResponseWriter, r *http.Request) {
		ms, err := strconv.Atoi(r.URL.Query().Get("ms"))
		if err != nil || ms < 0 || ms > 5000 {
			refuse(w, r, http.StatusBadRequest, errors.New("ms must be 0 to 5000"))
			return
		}
		select {
		case <-time.After(time.Duration(ms) * time.Millisecond):
		case <-r.Context().Done():
		}
		w.WriteHeader(http.StatusNoContent)
	})
	go func() { _ = http.Serve(listener, mux) }()
	c.URL = "http://" + strings.TrimPrefix(listener.Addr().String(), "http://")
	c.listener = listener
	return c, nil
}

// setApp gives the /app routes the app's process, once the device is ready.
func (c *control) setApp(app appProcess) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.app = app
}

func (c *control) currentApp() appProcess {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.app
}

// appPlaying is GET /app/playing's answer.
type appPlaying struct {
	Playing bool `json:"playing"`
}

func (c *control) Close() {
	_ = c.listener.Close()
	c.hold.Close()
}

// maestroRun runs Maestro's tests on device, with args (its variables)
// before the flows.
type maestroRun struct {
	device         string
	args           []string
	stdout, stderr io.Writer
}

// run runs flows (a folder, or flow files), keeping Maestro's debug output
// in debugDir and its JUnit report at report.
func (m maestroRun) run(ctx context.Context, debugDir, report string, flows []string) error {
	args := []string{"--device", m.device, "test",
		"--debug-output", debugDir,
		"--format", "JUNIT", "--output", report,
	}
	args = append(append(args, m.args...), flows...)
	//nolint:gosec // The harness's own flags and paths.
	maestro := exec.CommandContext(ctx, "maestro", args...)
	maestro.Stdout, maestro.Stderr = m.stdout, m.stderr
	stopWithProcessGroup(maestro)
	maestro.Env = append(os.Environ(), "MAESTRO_CLI_NO_ANALYTICS=1")
	// Maestro installs and starts its driver on the device first, which
	// takes minutes on a CI runner, far longer than Maestro's default.
	if os.Getenv("MAESTRO_DRIVER_STARTUP_TIMEOUT") == "" {
		maestro.Env = append(maestro.Env, "MAESTRO_DRIVER_STARTUP_TIMEOUT=600000")
	}
	err := maestro.Run()
	killProcessGroup(ctx, maestro)
	return errors.WithStack(err)
}
