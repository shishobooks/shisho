package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/internal/audiblesample"
	"github.com/shishobooks/shisho/internal/devtool"
)

// qaPort is where a worktree's first QA server looks for a port. It takes
// the first free one from there, and the worktree remembers which it got and
// asks for that one first next time, so a phone keeps the same address
// whichever worktree starts first.
const qaPort = 3789

// runServe starts the harness's seeded server and keeps it running until
// interrupted, printing what to sign in with and where it wrote a made-up
// Audible export, its newer version, and a StoryGraph export of some of the
// same books (audiblesample) to try History Import with. Its files go when it stops.
// `mise start:qa` builds the web app first, so the server serves it too.
//
// With -empty, the server starts before Setup, with no account, Library, or
// books, and with the Library watcher on, as a new install is. It listens
// only on this machine, since whoever runs Setup first becomes its admin. With
// -plugin-index, the official plugin repository is read from that URL, so a
// plugin can be installed from a test index the way an admin installs one.
// Either way, its plugin folder holds two local metadata plugins with fixed
// results for the seeded Books (qaplugins.go).
// With -version, the server reports that version, as a release would, so QA
// can see what an older Shisho is offered.
//
// It also writes a folder of files to try uploading (uploadsamples.go), and
// with -body-limit, a second address refuses request bodies over that many
// MB, as a proxy in front of Shisho does, so uploads have to send smaller
// pieces through it.
func runServe(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("serve", flag.ExitOnError)
	empty := flags.Bool("empty", false, "start before Setup, on this machine only: no account, Library, or books, and the Library watcher on")
	pluginIndex := flags.String("plugin-index", "", "an https:// URL to read the official plugin index from")
	reportedVersion := flags.String("version", "", "the version the server reports, such as 0.14.0, to see what an older Shisho is offered (plugins needing a newer one aren't)")
	bodyLimit := flags.Int("body-limit", 0, "also serve on an address that refuses request bodies over this many MB, as a proxy does (nginx's default is 1)")
	_ = flags.Parse(args)
	if *reportedVersion != "" && !releaseVersionPattern.MatchString(*reportedVersion) {
		return errors.Errorf("-version %q: give a release version such as 0.14.0", *reportedVersion)
	}

	env, err := devtool.ResolveEnvironment(ctx)
	if err != nil {
		return errors.Wrap(err, "resolve the worktree")
	}
	remembered := filepath.Join(env.CurrentRoot, "tmp", "qa-port")
	preferred := qaPort
	if saved, err := os.ReadFile(remembered); err == nil {
		if port, err := strconv.Atoi(strings.TrimSpace(string(saved))); err == nil && port > 0 {
			preferred = port
		}
	}
	lease, err := (&devtool.FilePortAllocator{LockRoot: env.PortLockRoot()}).Acquire(preferred)
	if err != nil {
		return errors.Wrap(err, "reserve a port")
	}
	defer func() { _ = lease.Close() }()
	if err := os.MkdirAll(filepath.Dir(remembered), 0o755); err == nil {
		_ = os.WriteFile(remembered, []byte(strconv.Itoa(lease.Port())), 0o600)
	}

	sweepLeftoverRunDirs()
	run, err := makeRunDir(os.TempDir(), qaServerRunPrefix, false)
	if err != nil {
		return err
	}
	defer run.Close()
	dir := run.Path

	library := filepath.Join(dir, "library")
	seededLibrary := ""
	if !*empty {
		seededLibrary = library
		if err := writeFixtures(ctx, env.CurrentRoot, library, true); err != nil {
			return errors.Wrap(err, "make fixtures")
		}
	}
	// Every interface, so a phone on the same network can sign in too. Its
	// session cookie is apart from `mise start`'s, which shares localhost.
	// An empty server waits for anyone to run Setup and become its admin,
	// so it listens only on this machine.
	serverEnv := []string{"SHISHO_COOKIE_NAMESPACE=" + qaCookieNamespace(env)}
	host := "0.0.0.0"
	if *empty {
		serverEnv = append(serverEnv, "LIBRARY_MONITOR_ENABLED=true")
		host = "127.0.0.1"
	}
	binary := ""
	if *reportedVersion != "" {
		binary = filepath.Join(dir, "shisho")
		// A release build is stamped this way, so plugin compatibility is
		// judged against the version instead of a development build's "dev",
		// which every plugin supports.
		if err := buildServer(ctx, env.CurrentRoot, binary,
			"-ldflags", "-X github.com/shishobooks/shisho/pkg/version.Version="+*reportedVersion); err != nil {
			return err
		}
	}
	if err := writeQAPlugins(filepath.Join(dir, "plugins")); err != nil {
		return errors.Wrap(err, "write the QA metadata plugins")
	}
	if err := writeQAConverter(env.CurrentRoot, filepath.Join(dir, "plugins")); err != nil {
		return errors.Wrap(err, "write the QA converter")
	}
	srv, err := startServer(ctx, env.CurrentRoot, dir, binary, host, lease.Port(), serverEnv...)
	if err != nil {
		return err
	}
	defer srv.Stop()
	samples := filepath.Join(dir, "upload-samples")
	if err := writeUploadSamples(ctx, samples, seededLibrary, bigUploadSampleSize); err != nil {
		return errors.Wrap(err, "write the upload samples")
	}
	printUploads := func() {
		fmt.Printf("Uploads:  %s (files to drop on Add books)\n", samples)
	}
	if *bodyLimit > 0 {
		limited, err := startBodyLimitProxy(ctx, host, srv.URL, int64(*bodyLimit)<<20)
		if err != nil {
			return err
		}
		defer limited.Close()
		printUploads = func() {
			fmt.Printf("Uploads:  %s (files to drop on Add books)\n"+
				"Limited:  %s refuses request bodies over %d MB, as a proxy does\n", samples, limited.URL, *bodyLimit)
		}
	}
	if *pluginIndex != "" {
		if err := useOfficialPluginIndex(ctx, filepath.Join(dir, "data.sqlite"), *pluginIndex); err != nil {
			return err
		}
	}
	if *empty {
		fmt.Printf("Server:   http://localhost:%s (open it to run Setup; only this machine can reach it)\n", srv.port)
		printPluginIndex(*pluginIndex)
		printVersion(*reportedVersion)
		printQAPlugins()
		printUploads()
		fmt.Printf("Log:      %s\nCtrl-C stops it and deletes its data, but not the folders you add as Libraries.\n",
			filepath.Join(dir, "server.log"))
		<-ctx.Done()
		return nil
	}
	// The admin listens on the whole network, so its password is new each
	// run rather than one anyone can read in the repository.
	password, err := randomPassword()
	if err != nil {
		return err
	}
	if err := srv.seed(ctx, library, password, true); err != nil {
		return err
	}
	// The flows' control endpoint, on this Mac only, so QA can restart the
	// server accepting other app protocols on the same data, as a server
	// that hasn't upgraded and then does.
	control, err := startControl(ctx, srv)
	if err != nil {
		return err
	}
	defer control.Close()
	// Made-up Audible exports whose titles are the seeded audiobooks, and a
	// StoryGraph export of some of them, to upload on the Import page.
	audible, newerAudible, storyGraph, err := audiblesample.Write(filepath.Join(dir, "audible"))
	if err != nil {
		return err
	}
	fmt.Printf("Server:   http://localhost:%s\n", srv.port)
	if lan := devtool.LANAddress(); lan != "" {
		fmt.Printf("LAN:      http://%s:%s (a phone on this network)\n", lan, srv.port)
	}
	printPluginIndex(*pluginIndex)
	printVersion(*reportedVersion)
	printQAPlugins()
	printUploads()
	fmt.Printf("Username: %s\nPassword: %s\nReader:   %s / %s (a second account, a viewer)\nLog:      %s\n",
		harnessUsername, password, readerUsername, readerPassword, filepath.Join(dir, "server.log"))
	fmt.Printf("Audible:  %s (a made-up export for History Import)\n          %s (the same, with later listening)\n"+
		"          %s (StoryGraph, some of the same books with no dates)\n",
		audible, newerAudible, storyGraph)
	fmt.Printf("Protocol: curl -X POST '%s/app-protocols?range=1-1' accepts only app protocol 1, as a server that hasn't upgraded;\n"+
		"          curl -X POST %s/online puts its own range back. Both keep its data.\n", control.URL, control.URL)
	fmt.Println("Ctrl-C stops it and deletes its data.")
	<-ctx.Done()
	return nil
}

// releaseVersionPattern matches the versions -version takes: a release's,
// with or without its "v".
var releaseVersionPattern = regexp.MustCompile(`^v?\d+\.\d+\.\d+$`)

func printVersion(version string) {
	if version != "" {
		fmt.Printf("Version:  reports %s, so plugins needing a newer Shisho aren't offered\n", version)
	}
}

func printPluginIndex(url string) {
	if url != "" {
		fmt.Printf("Plugins:  official index read from %s\n", url)
	}
}

// useOfficialPluginIndex points the server's official plugin repository at
// url. The server reads the index each time it's needed, so the change
// takes effect without a restart.
func useOfficialPluginIndex(ctx context.Context, dbPath, url string) error {
	if !strings.HasPrefix(url, "https://") {
		return errors.Errorf("-plugin-index %q: the server reads only https:// indexes", url)
	}
	db, err := openServerDB(dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	res, err := db.ExecContext(ctx, `UPDATE plugin_repositories SET url = ? WHERE is_official = 1`, url)
	if err != nil {
		return errors.Wrap(err, "point the official plugin repository at the test index")
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return errors.Errorf("expected one official plugin repository, found %d", n)
	}
	return nil
}

func randomPassword() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", errors.WithStack(err)
	}
	return hex.EncodeToString(b), nil
}

// qaCookieNamespace names the QA server's session cookie: the worktree's
// own namespace, marked as QA's.
func qaCookieNamespace(env devtool.Environment) string {
	if namespace := env.CookieNamespace(); namespace != "" {
		return namespace + "_qa"
	}
	return "qa"
}
