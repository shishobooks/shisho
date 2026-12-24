// Command iosota installs a built iOS app on an iPhone or iPad that's away
// from this Mac, over Tailscale.
//
//	go run ./tools/iosota [-port PORT] path/to/Shisho.app
//
// Xcode and devicectl find a device by Bonjour, which Tailscale doesn't
// carry, so `mise ios:run --device` only reaches one that's nearby. iOS also
// installs an app from a web page, over HTTPS with a certificate it trusts,
// which `tailscale serve` provides. This serves that page, only to the
// tailnet, until interrupted. Use the mise task (`mise ios:ota`), which
// builds the app first.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"flag"
	"fmt"
	"html/template"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/pkg/errors"
)

func main() {
	// Ctrl-\ and a closed terminal (SIGHUP) too, so the page never outlives
	// this.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
	err := run(ctx, os.Args[1:])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "iosota:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("iosota", flag.ExitOnError)
	port := flags.Int("port", 8443, "the HTTPS port to serve the install page on, on this Mac's Tailscale name")
	_ = flags.Parse(args)
	if flags.NArg() != 1 {
		return errors.New("usage: iosota [-port PORT] path/to/App.app")
	}
	if *port < 1 || *port > 65535 {
		return errors.Errorf("%d isn't a port: give one from 1 to 65535", *port)
	}
	appPath := filepath.Clean(flags.Arg(0))
	app, err := readApp(ctx, appPath)
	if err != nil {
		return err
	}

	tailscale, err := findTailscale()
	if err != nil {
		return err
	}
	status, err := readStatus(ctx, tailscale)
	if err != nil {
		return err
	}
	host, err := certHost(status)
	if err != nil {
		return err
	}

	dir, err := os.MkdirTemp("", "shisho-ios-ota-")
	if err != nil {
		return errors.WithStack(err)
	}
	defer os.RemoveAll(dir)
	ipa, err := packageApp(ctx, appPath, dir)
	if err != nil {
		return err
	}

	base := "https://" + net.JoinHostPort(host, strconv.Itoa(*port))
	handler, err := newHandler(app, ipa, base, func() {
		fmt.Printf("A device downloaded %s and is installing it.\n", app.version())
	})
	if err != nil {
		return err
	}
	return serve(ctx, tailscale, handler, base, *port, func() {
		fmt.Printf("\n%s %s is ready. On the iPhone, with Tailscale on, open this in Safari and tap Install:\n\n  %s\n\n"+
			"It's installed once the app's Account screen shows App version %s.\nCtrl-C takes the page down.\n\n",
			app.Name, app.version(), base, app.version())
	})
}

// appInfo is what the install page and manifest say about the app, from its
// Info.plist.
type appInfo struct {
	BundleID string `json:"CFBundleIdentifier"`
	Name     string `json:"CFBundleDisplayName"`
	Version  string `json:"CFBundleShortVersionString"`
	Build    string `json:"CFBundleVersion"`
}

// version is the version and build as the app's Account screen shows them.
func (a appInfo) version() string { return fmt.Sprintf("%s (%s)", a.Version, a.Build) }

func readApp(ctx context.Context, appPath string) (appInfo, error) {
	var app appInfo
	// Key by key, since a plist with dates or data in it has no JSON form.
	for key, value := range map[string]*string{
		"CFBundleIdentifier":         &app.BundleID,
		"CFBundleDisplayName":        &app.Name,
		"CFBundleShortVersionString": &app.Version,
		"CFBundleVersion":            &app.Build,
	} {
		out, err := exec.CommandContext(ctx, "plutil", "-extract", key, "raw", "-o", "-", filepath.Join(appPath, "Info.plist")).CombinedOutput()
		if err != nil {
			return app, errors.Errorf("read %s from %s: %s", key, appPath, bytes.TrimSpace(out))
		}
		if *value = strings.TrimSpace(string(out)); *value == "" {
			return app, errors.Errorf("%s has an empty %s", appPath, key)
		}
	}
	return app, nil
}

// packageApp zips the app as an .ipa in dir: the app inside a Payload
// folder, its symlinks kept, since following them breaks the signature.
func packageApp(ctx context.Context, appPath, dir string) (string, error) {
	payload := filepath.Join(dir, "Payload", filepath.Base(appPath))
	if out, err := exec.CommandContext(ctx, "ditto", appPath, payload).CombinedOutput(); err != nil {
		return "", errors.Errorf("copy the app: %s", bytes.TrimSpace(out))
	}
	zip := exec.CommandContext(ctx, "zip", "-qry", "app.ipa", "Payload")
	zip.Dir = dir
	if out, err := zip.CombinedOutput(); err != nil {
		return "", errors.Errorf("zip the app: %s", bytes.TrimSpace(out))
	}
	return filepath.Join(dir, "app.ipa"), nil
}

// findTailscale finds the command line tool, which the Mac app keeps inside
// itself unless the user installed it to the PATH.
func findTailscale() (string, error) {
	if path, err := exec.LookPath("tailscale"); err == nil {
		return path, nil
	}
	const bundled = "/Applications/Tailscale.app/Contents/MacOS/Tailscale"
	if _, err := os.Stat(bundled); err == nil {
		return bundled, nil
	}
	return "", errors.New("Tailscale isn't installed on this Mac")
}

func readStatus(ctx context.Context, tailscale string) ([]byte, error) {
	status, err := exec.CommandContext(ctx, tailscale, "status", "--json").Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return nil, errors.Errorf("tailscale status: %v: %s", err, bytes.TrimSpace(exit.Stderr))
	}
	return status, errors.Wrap(err, "tailscale status")
}

// certHost is the name this Mac gets a certificate for, from `tailscale
// status --json`.
func certHost(status []byte) (string, error) {
	var parsed struct {
		BackendState string
		CertDomains  []string
	}
	if err := json.Unmarshal(status, &parsed); err != nil {
		return "", errors.Wrap(err, "read tailscale status")
	}
	if parsed.BackendState != "Running" {
		return "", errors.Errorf("Tailscale isn't connected on this Mac (%s)", parsed.BackendState)
	}
	if len(parsed.CertDomains) == 0 {
		return "", errors.New("the tailnet has no HTTPS certificates, which iOS needs to install an app: turn them on under DNS in Tailscale's admin console")
	}
	return parsed.CertDomains[0], nil
}

var pageTemplate = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>Install {{.Name}}</title>
<body style="font: 18px -apple-system, sans-serif; margin: 48px 24px; text-align: center">
<h1>{{.Name}}</h1>
<p>{{.Version}}</p>
<p><a style="display: inline-block; padding: 16px 32px; border-radius: 12px; background: #5b56e0; color: #fff; text-decoration: none" href="{{.Install}}">Install</a></p>
<p>Safari shows no progress. Watch the app's icon on the Home Screen, then check App version on its Account screen.</p>
</body>
</html>
`))

// newHandler serves the install page, the manifest iOS reads, and the app at
// ipa, all under base. downloaded is called each time a device has got the
// whole app.
func newHandler(app appInfo, ipa, base string, downloaded func()) (http.Handler, error) {
	// Named for the build, so a phone never installs an older one it cached.
	ipaPath := "/" + app.Build + ".ipa"
	manifest := renderManifest(app, base+ipaPath)
	var page bytes.Buffer
	if err := pageTemplate.Execute(&page, struct {
		Name, Version string
		Install       template.URL
	}{
		Name:    app.Name,
		Version: app.version(),
		//nolint:gosec // The template drops a scheme it doesn't know, and this one is the point.
		Install: template.URL("itms-services://?action=download-manifest&url=" + url.QueryEscape(base+"/manifest.plist")),
	}); err != nil {
		return nil, errors.WithStack(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(page.Bytes())
	})
	mux.HandleFunc("GET /manifest.plist", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/xml; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(manifest)
	})
	mux.HandleFunc("GET "+ipaPath, func(w http.ResponseWriter, r *http.Request) {
		file, err := os.Open(ipa)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		counted := &countingWriter{ResponseWriter: w}
		http.ServeContent(counted, r, "", info.ModTime(), file)
		if counted.written == info.Size() {
			downloaded()
		}
	})
	return mux, nil
}

// countingWriter counts the body's bytes sent.
type countingWriter struct {
	http.ResponseWriter
	written int64
}

func (w *countingWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	w.written += int64(n)
	return n, err
}

// renderManifest is the property list an itms-services link names, which
// tells iOS what to install and where to get it.
func renderManifest(app appInfo, ipaURL string) []byte {
	escape := func(s string) string {
		var b bytes.Buffer
		_ = xml.EscapeText(&b, []byte(s))
		return b.String()
	}
	return []byte(xml.Header + `<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict><key>items</key><array><dict>
<key>assets</key><array><dict>
<key>kind</key><string>software-package</string>
<key>url</key><string>` + escape(ipaURL) + `</string>
</dict></array>
<key>metadata</key><dict>
<key>bundle-identifier</key><string>` + escape(app.BundleID) + `</string>
<key>bundle-version</key><string>` + escape(app.Build) + `</string>
<key>kind</key><string>software</string>
<key>title</key><string>` + escape(app.Name) + `</string>
</dict>
</dict></array></dict></plist>
`)
}

// serve runs handler on this Mac alone, with `tailscale serve` giving it
// HTTPS on the tailnet, until ctx ends. ready is called once base answers.
// Without --bg, Tailscale forgets the address when the command stops, so
// nothing is left shared, and it refuses a port something else is shared on.
func serve(ctx context.Context, tailscale string, handler http.Handler, base string, port int, ready func()) error {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return errors.WithStack(err)
	}
	// Marks the answers as this run's, since the port may already be shared
	// with something else, whose page would answer too.
	id := listener.Addr().String()
	marked := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(runHeader, id)
		handler.ServeHTTP(w, r)
	})
	server := &http.Server{Handler: marked, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = server.Serve(listener) }()
	defer server.Close()

	// Its messages go to the terminal: it may ask to turn Serve on for the
	// tailnet, with a link, and waits for that.
	//nolint:gosec // The Tailscale tool findTailscale found, and this run's own ports.
	share := exec.CommandContext(ctx, tailscale, "serve", "--https="+strconv.Itoa(port), "http://"+id)
	share.Stdout, share.Stderr = os.Stderr, os.Stderr
	// The Mac app installs the tool as a shell script around the real one,
	// which a signal to the script alone would leave sharing, so it's
	// signaled as a process group.
	share.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	share.Cancel = func() error { return syscall.Kill(-share.Process.Pid, syscall.SIGINT) }
	share.WaitDelay = 2 * time.Second
	if err := share.Start(); err != nil {
		return errors.Wrap(err, "tailscale serve")
	}
	stopped := make(chan error, 1)
	go func() {
		err := share.Wait()
		// Whatever the script started that ignored the interrupt.
		_ = syscall.Kill(-share.Process.Pid, syscall.SIGKILL)
		stopped <- err
	}()

	client := &http.Client{Timeout: 10 * time.Second}
	started := time.Now()
	announced, warned := false, false
	for {
		if !announced {
			err := answers(ctx, client, base, id)
			switch {
			case err == nil:
				announced = true
				ready()
			case !warned && ctx.Err() == nil && time.Since(started) > slowStart:
				warned = true
				fmt.Fprintf(os.Stderr, "Still waiting for %s to answer: %v\n", base, err)
			}
		}
		select {
		case err := <-stopped:
			if ctx.Err() != nil {
				return nil
			}
			return errors.Errorf("tailscale serve stopped (%v): if port %d is already shared, give another with --port", err, port)
		case <-time.After(time.Second):
		}
	}
}

// runHeader names the run that answered a request.
const runHeader = "X-Shisho-Install"

// slowStart is how long the page may take to answer before serve says why it
// doesn't yet. The first run on a Mac waits for its certificate.
const slowStart = 30 * time.Second

// answers is nil once base reaches the run with id, or why it doesn't.
func answers(ctx context.Context, client *http.Client, base, id string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/", nil)
	if err != nil {
		return errors.WithStack(err)
	}
	response, err := client.Do(request)
	if err != nil {
		return errors.WithStack(err)
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, response.Body)
	if response.Header.Get(runHeader) != id {
		return errors.Errorf("something else answers there (%s)", response.Status)
	}
	if response.StatusCode != http.StatusOK {
		return errors.Errorf("the page answers with %s", response.Status)
	}
	return nil
}
