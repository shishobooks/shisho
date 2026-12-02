package main

import (
	"cmp"
	"context"
	"encoding/json"
	stderrors "errors"
	"flag"
	"fmt"
	"io"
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

// defaultFlowsDir is the suite every run takes unless told otherwise.
const defaultFlowsDir = "mobile/harness/flows"

// iosOptions are `ios`'s flags.
type iosOptions struct {
	app, flows, out, shard, server string
	keep, everyFlow                bool
	parallel                       int
	// release is the release a `-server release` run takes, when the caller
	// found it already, as the signoff does.
	release release
}

// The servers a run can take the flows against: one built from this
// checkout, or one built from the newest release (release.go).
const (
	checkoutTarget = "checkout"
	releaseTarget  = "release"
)

func runIOS(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("ios", flag.ExitOnError)
	var o iosOptions
	flags.StringVar(&o.app, "app", defaultAppPath, "the app built for the simulator")
	flags.StringVar(&o.flows, "flows", defaultFlowsDir, "folder of Maestro flows to run")
	flags.BoolVar(&o.keep, "keep", false, "keep the run's folder (server log, database, Maestro output) for debugging")
	flags.StringVar(&o.out, "out", "", "make the run's folder here, and keep it")
	flags.StringVar(&o.shard, "shard", "", "run only this shard of the flows, as i/n (CI's parallel jobs)")
	flags.StringVar(&o.server, "server", checkoutTarget, "the server the flows run against: checkout, built from this checkout, or release, built from the newest release with the app's Device surface, which runs the flows tagged release-check")
	flags.BoolVar(&o.everyFlow, "every-flow", false, "with -server release, run every flow, not only those tagged release-check")
	flags.IntVar(&o.parallel, "parallel", 1, fmt.Sprintf("split the flows into this many shards run at once, each with its own simulator and server (at most %d)", maxParallelShards))
	if err := flags.Parse(args); err != nil {
		return err
	}
	return runIOSWith(ctx, o)
}

func runIOSWith(ctx context.Context, o iosOptions) error {
	shards, err := parallelShards(o.parallel, o.shard)
	if err != nil {
		return err
	}
	root, err := os.Getwd()
	if err != nil {
		return errors.WithStack(err)
	}
	flows, err := filepath.Abs(o.flows)
	if err != nil {
		return errors.WithStack(err)
	}
	// A shard may come up empty, but never the whole suite: Maestro would
	// then run nothing and pass.
	if suite, err := topLevelFlows(flows); err != nil {
		return err
	} else if len(suite) == 0 {
		return errors.Errorf("no flows in %s", flows)
	}
	appPath, err := filepath.Abs(o.app)
	if err != nil {
		return errors.WithStack(err)
	}
	appID, err := appBundleID(ctx, appPath)
	if err != nil {
		return err
	}
	run := flowRun{root: root, appPath: appPath, appID: appID, flows: flows, out: o.out, keep: o.keep, serverName: "this checkout"}
	switch o.server {
	case checkoutTarget, "":
	case releaseTarget:
		// Built once, before the shards, which all start it.
		rel := o.release
		if rel.SHA == "" {
			if rel, err = findAppRelease(ctx, root); err != nil {
				return err
			}
		}
		if err := releaseCheckHasFlows(flows, flowSelection{releaseTag: rel.Tag, everyFlow: o.everyFlow}); err != nil {
			return err
		}
		if run.serverBinary, err = releaseServer(ctx, root, rel); err != nil {
			return err
		}
		run.serverName, run.releaseTag, run.everyFlow = rel.String(), rel.Tag, o.everyFlow
		fmt.Fprintf(os.Stderr, "appharness: running the flows against the server built from %s\n", rel)
	default:
		return errors.Errorf("-server %q: want %s or %s", o.server, checkoutTarget, releaseTarget)
	}
	if o.everyFlow && o.server != releaseTarget {
		return errors.New("-every-flow is for -server release; against this checkout's server every flow runs anyway")
	}
	sweepLeftoverRunDirs()
	if len(shards) == 1 {
		run.shard, run.purpose, run.stdout, run.stderr = shards[0], flowsPurpose(1), os.Stdout, os.Stderr
		return runFlows(ctx, run)
	}
	return runParallel(ctx, run, shards)
}

// flowRun is one Maestro run of the flows in flows (or the shard of them
// named "i/n"), against a server of its own, on the worktree's simulator
// for purpose.
type flowRun struct {
	root, appPath, appID, flows string
	shard, purpose              string
	// serverBinary is the server the flows run against, or "" for one built
	// from root; serverName names what it was built from, in what the run
	// prints. releaseTag is the release's tag, for a server built from one,
	// and everyFlow runs every flow against it, not only the release check.
	serverBinary, serverName, releaseTag string
	everyFlow                            bool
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
	flowPaths, held, err := selectFlows(r.flows, flowSelection{shard: r.shard, releaseTag: r.releaseTag, everyFlow: r.everyFlow})
	if err != nil {
		return err
	}
	for _, path := range held {
		fmt.Fprintf(r.stderr, "appharness: %s checks a server change from a later release than %s, so it doesn't run against it\n", filepath.Base(path), r.releaseTag)
	}
	// Maestro takes the whole folder when the run does, and the flows one by
	// one otherwise.
	flowArgs := []string{r.flows}
	if r.shard != "" || r.releaseTag != "" {
		flowArgs = flowPaths
		fmt.Fprintf(r.stderr, "appharness: %s runs %d flows\n", cmp.Or(r.shard, "the release check"), len(flowPaths))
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
	root, appPath, appID := r.root, r.appPath, r.appID

	library := filepath.Join(dir, "library")
	if err := writeFixtures(ctx, root, library); err != nil {
		return errors.Wrap(err, "make fixtures")
	}
	srv, err := startServer(ctx, root, dir, r.serverBinary, "127.0.0.1", 0)
	if err != nil {
		return err
	}
	defer srv.Stop()
	if err := srv.seed(ctx, library, harnessPassword); err != nil {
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

	sim, err := simulatorForRun(ctx, root, r.purpose, appID)
	if err != nil {
		return err
	}
	defer sim.Release()
	if r.shutdownAfter {
		// Runs before Release, so no other run takes it mid-shutdown.
		defer func() { _, _ = simctl(context.WithoutCancel(ctx), "shutdown", sim.UDID) }()
	}
	if _, err := simctl(ctx, "install", sim.UDID, appPath); err != nil {
		return err
	}
	// Only the font import flow needs it, which fails on its own without it.
	if err := seedFiles(ctx, root, sim.UDID); err != nil {
		fmt.Fprintln(r.stderr, "appharness: couldn't put the font in Files, so the import flow will fail:", err)
	}

	fmt.Fprintf(r.stderr, "appharness: server %s, simulator %s\n", srv.URL, sim.UDID)
	clock := newFlowClock(r.stdout)
	maestro := maestroRun{
		udid: sim.UDID, stdout: clock, stderr: r.stderr,
		args: append([]string{
			"-e", "APP_ID=" + appID,
			"-e", "SERVER=" + srv.URL,
			"-e", "USERNAME=" + harnessUsername,
			"-e", "PASSWORD=" + harnessPassword,
			"-e", "READER_USERNAME=" + readerUsername,
			"-e", "READER_PASSWORD=" + readerPassword,
			"-e", "CONTROL=" + control.URL,
		}, offers...),
	}
	flowArgs, warmUp := warmUpKeyboard(r.flows, flowPaths, flowArgs, sim.cloned)
	if warmUp != "" {
		fmt.Fprintln(r.stderr, "appharness: the simulator is new, so it opens a keyboard once before the flows")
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
		if !keep {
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
}

func startControl(ctx context.Context, srv *server) (*control, error) {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, errors.WithStack(err)
	}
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
	// The server comes back on the same address and seeded data, accepting
	// its own range of app protocols. A flow that needs the server calls it
	// first, in case an earlier flow left it offline, on a fresh database,
	// or refusing the app.
	mux.HandleFunc("POST /online", func(w http.ResponseWriter, r *http.Request) {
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
	// as 2-2 to refuse the app as too old, or 0-0 to refuse it as too new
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
	return &control{URL: "http://" + strings.TrimPrefix(listener.Addr().String(), "http://"), listener: listener}, nil
}

func (c *control) Close() {
	_ = c.listener.Close()
}

// maestroRun runs Maestro's tests on the simulator udid, with args (its
// variables) before the flows.
type maestroRun struct {
	udid           string
	args           []string
	stdout, stderr io.Writer
}

// run runs flows (a folder, or flow files), keeping Maestro's debug output
// in debugDir and its JUnit report at report.
func (m maestroRun) run(ctx context.Context, debugDir, report string, flows []string) error {
	args := []string{"--device", m.udid, "test",
		"--debug-output", debugDir,
		"--format", "JUNIT", "--output", report,
	}
	args = append(append(args, m.args...), flows...)
	//nolint:gosec // The harness's own flags and paths.
	maestro := exec.CommandContext(ctx, "maestro", args...)
	maestro.Stdout, maestro.Stderr = m.stdout, m.stderr
	stopWithProcessGroup(maestro)
	maestro.Env = append(os.Environ(), "MAESTRO_CLI_NO_ANALYTICS=1")
	// Maestro installs and starts its driver on the simulator first, which
	// takes minutes on a CI runner, far longer than Maestro's default.
	if os.Getenv("MAESTRO_DRIVER_STARTUP_TIMEOUT") == "" {
		maestro.Env = append(maestro.Env, "MAESTRO_DRIVER_STARTUP_TIMEOUT=600000")
	}
	err := maestro.Run()
	killProcessGroup(ctx, maestro)
	return errors.WithStack(err)
}

// warmUpFlow opens the keyboard once on a simulator that has never shown
// one (its header says why), from the flows folder.
const warmUpFlow = "subflows/warm_up_keyboard.yaml"

// warmUpKeyboard returns the Maestro arguments that run warmUpFlow before
// flowPaths, the flows in flows, when the simulator was cloned for this
// run, as CI's always are, and the warm-up's path; otherwise flowArgs as
// they are, and "". A simulator a worktree kept has opened the keyboard in
// an earlier run.
func warmUpKeyboard(flows string, flowPaths, flowArgs []string, cloned bool) ([]string, string) {
	if !cloned {
		return flowArgs, ""
	}
	warmUp := filepath.Join(flows, warmUpFlow)
	if _, err := os.Stat(warmUp); err != nil {
		return flowArgs, ""
	}
	return append([]string{warmUp}, flowPaths...), warmUp
}
