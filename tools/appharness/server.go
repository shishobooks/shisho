package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/shishoapp"
)

// The account the flows sign in with.
const (
	harnessUsername = "harness"
	harnessPassword = "harness-password"
)

// server is a Shisho server of the run's own, on a free port, with its
// database and caches in the run's folder. A flow can stop it and start it
// again on the same port and data, as a server coming back online.
type server struct {
	URL    string
	port   string
	binary string
	dir    string
	env    []string

	mu  sync.Mutex
	cmd *exec.Cmd
	log *os.File
	// appProtocols, when set, is the range of Shisho app protocols the
	// server accepts in place of its own (acceptAppProtocols).
	appProtocols string
	// swap keeps one change of database at a time (fresh.go).
	swap sync.Mutex
}

// buildServer builds the server from root's checkout into binary. flags go
// to go build, such as -ldflags.
func buildServer(ctx context.Context, root, binary string, flags ...string) error {
	args := append([]string{"build"}, flags...)
	args = append(args, "-o", binary, "./cmd/api")
	//nolint:gosec // the flags are the harness's own, and binary is the run's own folder.
	build := exec.CommandContext(ctx, "go", args...)
	build.Dir = root
	build.Stdout, build.Stderr = logOut(ctx), logOut(ctx)
	return errors.Wrap(build.Run(), "build the server")
}

// startServer starts binary, or a server built from this checkout when
// binary is "", on dir's files, listening on host and port, or a free port
// when port is 0. env adds to the server's environment. The server's output
// goes to dir/server.log.
func startServer(ctx context.Context, root, dir, binary, host string, port int, env ...string) (*server, error) {
	if binary == "" {
		binary = filepath.Join(dir, "shisho")
		if err := buildServer(ctx, root, binary); err != nil {
			return nil, err
		}
	}
	if port == 0 {
		var err error
		if port, err = freePort(ctx); err != nil {
			return nil, err
		}
	}
	s := &server{URL: fmt.Sprintf("http://127.0.0.1:%d", port), port: strconv.Itoa(port), binary: binary, dir: dir}
	s.env = append([]string{
		"DATABASE_FILE_PATH=" + filepath.Join(dir, "data.sqlite"),
		"CACHE_DIR=" + filepath.Join(dir, "cache"),
		"PLUGIN_DIR=" + filepath.Join(dir, "plugins"),
		"PLUGIN_DATA_DIR=" + filepath.Join(dir, "plugin-data"),
		"JWT_SECRET=appharness-secret-not-for-production",
		"SERVER_HOST=" + host,
		"SERVER_PORT=" + strconv.Itoa(port),
		"LIBRARY_MONITOR_ENABLED=false",
		"UPDATE_CHECK_ENABLED=false",
		"SYNC_INTERVAL_MINUTES=0",
		// Every request in the log, whatever the shell sets: the run reads
		// them for what the app sent that the server didn't know
		// (requests.go).
		"LOG_LEVEL=info",
	}, env...)
	if err := s.Start(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// Start runs the server, if it isn't running, and waits until it answers.
// Its output goes to the end of dir/server.log.
func (s *server) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running() {
		return nil
	}
	log, err := os.OpenFile(filepath.Join(s.dir, "server.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return errors.WithStack(err)
	}
	cmd := exec.Command(s.binary) //nolint:noctx,gosec // The server this run built; Stop ends it, with its process group.
	cmd.Dir = s.dir
	cmd.Env = s.processEnv()
	cmd.Stdout, cmd.Stderr = log, log
	// Its own process group, so stopping the run stops it and nothing else.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		_ = log.Close()
		return errors.Wrap(err, "start the server")
	}
	s.cmd, s.log = cmd, log
	if err := s.waitHealthy(ctx); err != nil {
		s.stopLocked()
		return err
	}
	return nil
}

// processEnv is the environment the server runs with: the harness's own
// on top of the caller's, then a range of app protocols a flow set.
func (s *server) processEnv() []string {
	env := append(os.Environ(), s.env...)
	if s.appProtocols != "" {
		env = append(env, "SHISHO_DEV_APP_PROTOCOLS="+s.appProtocols)
	}
	return env
}

// acceptAppProtocols restarts the server accepting only the Shisho app
// protocols in protocols, "MIN-MAX" as SHISHO_DEV_APP_PROTOCOLS takes it, on
// the same address and data.
// A server that was offline comes back.
func (s *server) acceptAppProtocols(ctx context.Context, protocols string) error {
	s.swap.Lock()
	defer s.swap.Unlock()
	s.Stop()
	s.mu.Lock()
	s.appProtocols = protocols
	s.mu.Unlock()
	return s.Start(ctx)
}

// ownAppProtocols puts back the server's own range of app protocols after
// acceptAppProtocols changed it, stopping the server for the caller to
// start again.
func (s *server) ownAppProtocols() {
	s.swap.Lock()
	defer s.swap.Unlock()
	s.mu.Lock()
	changed := s.appProtocols != ""
	s.mu.Unlock()
	if !changed {
		return
	}
	s.Stop()
	s.mu.Lock()
	s.appProtocols = ""
	s.mu.Unlock()
}

func (s *server) running() bool {
	return s.cmd != nil && s.cmd.Process != nil && s.cmd.ProcessState == nil
}

// handedOut are the ports freePort has given this process's servers, so
// the shards of a parallel run, starting together, never get the same one.
var handedOut = struct {
	sync.Mutex
	ports map[int]bool
}{ports: map[int]bool{}}

// Server ports come from below the ports the kernel gives client sockets,
// from 32768 on Linux and 49152 on macOS. While a flow has the server
// offline the app keeps trying to reach it, through adb's reverse tunnel on
// Android, and a client socket given the server's own port connects to
// itself and holds it, so the server couldn't bind it when it came back.
const (
	firstServerPort = 20000
	lastServerPort  = 32767
	portTries       = 200
)

// freePort returns a port nothing listens on, which the caller then binds;
// one it gave out before is never given again.
func freePort(ctx context.Context) (int, error) {
	handedOut.Lock()
	defer handedOut.Unlock()
	tries := 0
	return pickPort(handedOut.ports, func() (int, error) {
		for tries < portTries {
			tries++
			port := firstServerPort + rand.IntN(lastServerPort-firstServerPort+1)
			listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", fmt.Sprintf("127.0.0.1:%d", port))
			if err != nil {
				continue
			}
			listener.Close()
			return port, nil
		}
		return 0, errors.Errorf("no free port from %d to %d", firstServerPort, lastServerPort)
	})
}

// pickPort takes ports from next until one isn't in given, and adds it.
func pickPort(given map[int]bool, next func() (int, error)) (int, error) {
	for {
		port, err := next()
		if err != nil {
			return 0, err
		}
		if !given[port] {
			given[port] = true
			return port, nil
		}
	}
}

func (s *server) waitHealthy(ctx context.Context) error {
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.URL+"/health", nil)
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return errors.Errorf("the server at %s didn't start; see server.log", s.URL)
}

// Stop ends the server, if it's still running.
func (s *server) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
}

func (s *server) stopLocked() {
	if s.running() {
		_ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGTERM)
		done := make(chan struct{})
		go func() { _ = s.cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			_ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGKILL)
			<-done
		}
	}
	if s.log != nil {
		_ = s.log.Close()
	}
}

// post sends body as JSON to the server's path, with client's cookies.
func (s *server) post(ctx context.Context, client *http.Client, path string, body any) error {
	data, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, s.URL+path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return errors.WithStack(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		text, _ := io.ReadAll(resp.Body)
		return errors.Errorf("POST %s: %s: %s", path, resp.Status, text)
	}
	return nil
}

// seed makes the first admin, a Library on the fixtures, and waits for the
// scan to find every fixture, the QA server's own too withQA. A server
// that doesn't speak app protocol 2, as a release from before it, isn't
// waited on for the audiobooks of several Tracks, which it may not scan.
func (s *server) seed(ctx context.Context, library, password string, withQA bool) error {
	speaks, _, err := serverOffers(ctx, s.URL)
	if err != nil {
		return err
	}
	var found []Fixture
	for _, f := range fixtures {
		if !f.multiTrack() || speaks >= shishoapp.ProtocolTracks {
			found = append(found, f)
		}
	}
	want := len(found) + len(annexFixtures)
	if withQA {
		want += len(qaFixtures)
	}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 30 * time.Second}
	post := func(path string, body any) error { return s.post(ctx, client, path, body) }
	if err := post("/api/auth/setup", map[string]string{"username": harnessUsername, "password": password}); err != nil {
		return err
	}
	if err := post("/api/auth/login", map[string]string{"username": harnessUsername, "password": password}); err != nil {
		return err
	}
	if err := post("/api/libraries", map[string]any{
		"name": "Harness Library", "cover_aspect_ratio": "book", "library_paths": []string{library},
		"organize_file_structure": false,
	}); err != nil {
		return err
	}
	if err := post("/api/libraries", map[string]any{
		"name": "Harness Annex", "cover_aspect_ratio": "book", "library_paths": []string{annexDir(library)},
		"organize_file_structure": false,
	}); err != nil {
		return err
	}
	// The viewer role, with access to the harness's first Library only.
	if err := post("/api/users", map[string]any{
		"username": readerUsername, "password": readerPassword, "role_id": 2, "library_ids": []int{1},
	}); err != nil {
		return err
	}

	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.URL+"/api/books?limit=50", nil)
		resp, err := client.Do(req)
		if err != nil {
			return errors.WithStack(err)
		}
		var page struct {
			Total int `json:"total"`
		}
		err = json.NewDecoder(resp.Body).Decode(&page)
		resp.Body.Close()
		if err == nil && page.Total >= want {
			return dateBehind(ctx, filepath.Join(s.dir, "data.sqlite"), found)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return errors.Errorf("the scan didn't find all %d fixtures in time; see server.log", want)
}
