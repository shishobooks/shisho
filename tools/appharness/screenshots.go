package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/demo"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/sqlitedialect"
)

// screenshotsFlow takes the App Store screenshots. It sits outside the flows
// folder because it isn't a test: no run but this one takes it.
const screenshotsFlow = "mobile/harness/screenshots/capture.yaml"

// screenshotsDir gets a folder of screenshots per appearance and device.
const screenshotsDir = "tmp/app-store/raw"

// corpusMedia is where the Demo Corpus's prepared database has its library.
const corpusMedia = "/media"

// The Demo Corpus's user with a reading history.
const corpusUsername = "demo"

// screenshotDevice is a device whose screenshots App Store Connect takes.
// Its size has to be one of the sizes it accepts:
// https://developer.apple.com/help/app-store-connect/reference/app-information/screenshot-specifications
type screenshotDevice struct {
	// folder is the device's folder under screenshotsDir and an appearance,
	// which mobile/store/ios/frame.mjs reads.
	folder, deviceType string
}

var screenshotDevices = []screenshotDevice{
	{folder: "iphone", deviceType: "iPhone 17 Pro Max"},
	{folder: "ipad", deviceType: "iPad Pro 13-inch (M5)"},
}

// screenshotAppearances are the system's, which the app follows.
var screenshotAppearances = []string{"dark", "light"}

// runScreenshots takes the App Store screenshots: on a simulator of each
// device, made for the run and deleted after it, against a server on a copy
// of the Demo Corpus. mobile/store/ios/frame.mjs frames them.
func runScreenshots(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("screenshots", flag.ExitOnError)
	app := flags.String("app", defaultAppPath, "the app built for the simulator")
	corpus := flags.String("corpus", os.Getenv("DEMO_CORPUS_DIR"), "a clone of shishobooks/demo-corpus")
	only := flags.String("device", "", "take only this device's: iphone or ipad")
	onlyIn := flags.String("appearance", "", "take them only in this appearance: dark or light")
	keep := flags.Bool("keep", false, "keep the run's folder (server log, database, Maestro output) for debugging")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(*corpus, "config", "shisho.db")); *corpus == "" || err != nil {
		return errors.New("set DEMO_CORPUS_DIR, or pass -corpus, to a clone of https://github.com/shishobooks/demo-corpus")
	}
	root, err := os.Getwd()
	if err != nil {
		return errors.WithStack(err)
	}
	appPath, err := filepath.Abs(*app)
	if err != nil {
		return errors.WithStack(err)
	}
	appID, err := appBundleID(ctx, appPath)
	if err != nil {
		return err
	}
	removeAbandonedScreenshotSimulators(ctx)
	matched := false
	for _, device := range screenshotDevices {
		if *only != "" && *only != device.folder {
			continue
		}
		for _, appearance := range screenshotAppearances {
			if *onlyIn != "" && *onlyIn != appearance {
				continue
			}
			matched = true
			out := filepath.Join(root, screenshotsDir, appearance, device.folder)
			if err := takeScreenshots(ctx, root, *corpus, appPath, appID, out, appearance, device, *keep); err != nil {
				return errors.Wrapf(err, "%s in %s", device.deviceType, appearance)
			}
		}
	}
	if !matched {
		return errors.Errorf("-device %q -appearance %q: want iphone or ipad, and dark or light", *only, *onlyIn)
	}
	fmt.Println("Screenshots in", screenshotsDir)
	return nil
}

// takeScreenshots takes one device's in one appearance, against a server of its own, so what
// the flow reads and downloads in one run doesn't show in the next.
func takeScreenshots(ctx context.Context, root, corpus, appPath, appID, out, appearance string, device screenshotDevice, keep bool) error {
	run, err := makeRunDir(os.TempDir(), flowsRunPrefix, keep)
	if err != nil {
		return err
	}
	defer run.Close()
	if keep {
		fmt.Fprintln(os.Stderr, "appharness: keeping", run.Path)
	}
	srv, password, err := startCorpusServer(ctx, root, corpus, run.Path)
	if err != nil {
		return err
	}
	defer srv.Stop()

	udid, err := makeScreenshotSimulator(ctx, device.deviceType, appearance)
	if err != nil {
		return err
	}
	defer removeSimulator(udid)
	if _, err := simctl(ctx, "install", udid, appPath); err != nil {
		return err
	}
	results := filepath.Join(run.Path, "results")
	maestro := maestroRun{device: udid, stdout: os.Stdout, stderr: os.Stderr, args: []string{
		"-e", "APP_ID=" + appID,
		"-e", "SERVER=" + srv.URL,
		"-e", "USERNAME=" + corpusUsername,
		"-e", "PASSWORD=" + password,
		"--test-output-dir", results,
	}}
	if err := maestro.run(ctx, filepath.Join(run.Path, "maestro"), filepath.Join(run.Path, "report.xml"),
		[]string{filepath.Join(root, screenshotsFlow)}); err != nil {
		return err
	}
	// Maestro keeps what takeScreenshot takes under a folder for the run and
	// one for the flow.
	taken, err := filepath.Glob(filepath.Join(results, "*", "*", "takeScreenshot"))
	if err != nil || len(taken) != 1 {
		return errors.Errorf("want one folder of screenshots in %s, found %d", results, len(taken))
	}
	// Only a whole set replaces the last one.
	if err := os.RemoveAll(out); err != nil {
		return errors.WithStack(err)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return errors.WithStack(err)
	}
	return errors.WithStack(os.CopyFS(out, os.DirFS(taken[0])))
}

// startCorpusServer starts a server outside Demo Mode, which the app refuses
// to sign in to, on a copy of the Demo Corpus in dir, with its reading history dated
// up to yesterday. It returns the reader's password.
func startCorpusServer(ctx context.Context, root, corpus, dir string) (*server, string, error) {
	library := filepath.Join(dir, "library")
	if err := os.CopyFS(library, os.DirFS(filepath.Join(corpus, "library"))); err != nil {
		return nil, "", errors.Wrap(err, "copy the corpus's library")
	}
	data, err := os.ReadFile(filepath.Join(corpus, "config", "shisho.db"))
	if err != nil {
		return nil, "", errors.WithStack(err)
	}
	dbPath := filepath.Join(dir, "data.sqlite")
	if err := os.WriteFile(dbPath, data, 0o600); err != nil {
		return nil, "", errors.WithStack(err)
	}
	// Starting it migrates the copy, which the dates are shifted after.
	srv, err := startServer(ctx, root, dir, "", "127.0.0.1", 0)
	if err != nil {
		return nil, "", err
	}
	srv.Stop()
	password, err := randomPassword()
	if err != nil {
		return nil, "", err
	}
	if err := prepareCorpus(ctx, dbPath, library, password); err != nil {
		return nil, "", err
	}
	if err := srv.Start(ctx); err != nil {
		return nil, "", err
	}
	if err := seedReader(ctx, srv, dbPath, password); err != nil {
		srv.Stop()
		return nil, "", err
	}
	return srv, password, nil
}

// toReadTitles are put on the reader's To Read, in this order, so Home has a
// shelf of them: the corpus's reader has none.
var toReadTitles = []string{
	"Frankenstein", "Planet Comics #5", "Alice’s Adventures in Wonderland", "The Importance of Being Earnest",
	"The Velveteen Rabbit", "Made with Creative Commons", "Planet Comics #1",
}

// readerPlace is how far the reader is in a File.
type readerPlace struct {
	title, fileType string
	position        map[string]any
}

// underway are begun today, oldest place first, so Home's shelf of them fills
// an iPad's width. None is one the corpus's reader has underway or paused.
var underway = []readerPlace{
	{"The Unity Tree", "cbz", map[string]any{"page": 2, "percentage": 0.4}},
	{"A Christmas Carol", "m4b", map[string]any{"seconds": 4290, "percentage": 0.45}},
}

// seedReader gives the corpus's reader what its history lacks, through the
// API as the web would: Books on To Read, Books underway with a place in
// each, and no leftover place in The Wonderful Wizard of Oz's
// EPUB, read earlier in the year, next to its audiobook's.
func seedReader(ctx context.Context, srv *server, dbPath, password string) error {
	db, err := openServerDB(dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	id := func(query string, args ...any) (int, error) {
		var id int
		err := db.QueryRowContext(ctx, query, args...).Scan(&id)
		return id, errors.Wrapf(err, "find %v in the corpus", args)
	}
	const fileID = `SELECT f.id FROM files f JOIN books b ON b.id = f.book_id WHERE b.title = ? AND f.file_type = ?`

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 30 * time.Second}
	if err := srv.post(ctx, client, "/api/auth/login", map[string]string{"username": corpusUsername, "password": password}); err != nil {
		return err
	}
	for _, title := range toReadTitles {
		bookID, err := id(`SELECT id FROM books WHERE title = ?`, title)
		if err != nil {
			return err
		}
		if err := srv.post(ctx, client, fmt.Sprintf("/api/reading/books/%d/to-read", bookID), struct{}{}); err != nil {
			return err
		}
	}
	for _, place := range underway {
		bookID, err := id(`SELECT id FROM books WHERE title = ?`, place.title)
		if err != nil {
			return err
		}
		if err := srv.post(ctx, client, fmt.Sprintf("/api/reading/books/%d/start", bookID), map[string]string{"today": time.Now().Format(time.DateOnly)}); err != nil {
			return err
		}
		file, err := id(fileID, place.title, place.fileType)
		if err != nil {
			return err
		}
		if err := srv.post(ctx, client, fmt.Sprintf("/api/reading/files/%d/position", file), place.position); err != nil {
			return err
		}
	}
	ebook, err := id(fileID, "The Wonderful Wizard of Oz", "epub")
	if err != nil {
		return err
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodDelete, fmt.Sprintf("%s/api/reading/files/%d/position", srv.URL, ebook), nil)
	resp, err := client.Do(req)
	if err != nil {
		return errors.WithStack(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return errors.Errorf("clear the EPUB's place: %s", resp.Status)
	}
	return nil
}

func prepareCorpus(ctx context.Context, dbPath, library, password string) error {
	if err := cheapenPasswords(ctx, dbPath, map[string]string{corpusUsername: password}); err != nil {
		return err
	}
	db, err := openServerDB(dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := moveCorpusMedia(ctx, db, library); err != nil {
		return err
	}
	_, err = demo.ShiftDates(ctx, bun.NewDB(db, sqlitedialect.New()), time.Now())
	return err
}

// moveCorpusMedia points a corpus database's paths at library instead of
// corpusMedia, in every table but the search indexes, whose paths only
// matter to searches.
func moveCorpusMedia(ctx context.Context, db *sql.DB, library string) error {
	rows, err := db.QueryContext(ctx, `
		SELECT m.name, p.name FROM sqlite_master AS m, pragma_table_info(m.name) AS p
		WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite\_%' ESCAPE '\'
			AND m.name NOT LIKE '%\_fts%' ESCAPE '\' AND upper(p.type) IN ('TEXT', 'VARCHAR')`)
	if err != nil {
		return errors.WithStack(err)
	}
	defer rows.Close()
	var columns [][2]string
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			return errors.WithStack(err)
		}
		columns = append(columns, [2]string{table, column})
	}
	if err := rows.Err(); err != nil {
		return errors.WithStack(err)
	}
	for _, c := range columns {
		//nolint:gosec // Names from the database's own schema.
		query := fmt.Sprintf(`UPDATE "%[1]s" SET "%[2]s" = ? || substr("%[2]s", ?) WHERE "%[2]s" = ? OR "%[2]s" LIKE ?`, c[0], c[1])
		if _, err := db.ExecContext(ctx, query, library, len(corpusMedia)+1, corpusMedia, corpusMedia+"/%"); err != nil {
			return errors.Wrapf(err, "move the paths in %s.%s", c[0], c[1])
		}
	}
	return nil
}

// screenshotSimulatorPrefix starts the names of the simulators screenshot
// runs make, which go on with the run's process ID.
const screenshotSimulatorPrefix = "Shisho Screenshots "

func screenshotSimulatorName(pid int) string {
	return fmt.Sprintf("%s%d %d", screenshotSimulatorPrefix, pid, time.Now().UnixNano())
}

// abandonedScreenshotSimulator says whether a simulator is one a screenshot
// run made and was killed before it could delete it. A run deletes its own
// as it ends, Ctrl-C included.
func abandonedScreenshotSimulator(name string, alive func(pid int) bool) bool {
	rest, ok := strings.CutPrefix(name, screenshotSimulatorPrefix)
	if !ok {
		return false
	}
	fields := strings.Split(rest, " ")
	if len(fields) != 2 {
		return false
	}
	pid, err := strconv.Atoi(fields[0])
	if err != nil {
		return false
	}
	if _, err := strconv.ParseInt(fields[1], 10, 64); err != nil {
		return false
	}
	return !alive(pid)
}

func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// removeAbandonedScreenshotSimulators deletes the simulators of screenshot
// runs that were killed: each is a whole iPhone or iPad on disk.
func removeAbandonedScreenshotSimulators(ctx context.Context) {
	devices, err := listDevices(ctx)
	if err != nil {
		return
	}
	for udid, device := range devices {
		if abandonedScreenshotSimulator(device.Name, processAlive) {
			removeSimulator(udid)
		}
	}
}

// makeScreenshotSimulator makes and boots a simulator for the run, with the
// status bar App Store screenshots use.
func makeScreenshotSimulator(ctx context.Context, name, appearance string) (string, error) {
	listing, err := simctl(ctx, "list", "runtimes", "-j")
	if err != nil {
		return "", err
	}
	deviceType, runtime, err := newestRuntime([]byte(listing), regexp.MustCompile("^"+regexp.QuoteMeta(name)+"$"))
	if err != nil {
		return "", err
	}
	udid, err := simctl(ctx, "create", screenshotSimulatorName(os.Getpid()), deviceType.Identifier, runtime.Identifier)
	if err != nil {
		return "", err
	}
	if err := bootForScreenshots(ctx, udid, appearance); err != nil {
		removeSimulator(udid)
		return "", err
	}
	return udid, nil
}

func bootForScreenshots(ctx context.Context, udid, appearance string) error {
	// Full Screen Apps, in Settings: with Windowed Apps, the iPad's default,
	// the status bar shows the debug build's name and the corner a resize
	// handle. Read at the next boot.
	fullScreenApps := func() error {
		for _, key := range []string{"SBChamoisWindowingEnabled", "SBMedusaMultitaskingEnabled"} {
			if _, err := simctl(ctx, "spawn", udid, "defaults", "write", "com.apple.springboard", key, "-bool", "false"); err != nil {
				return err
			}
		}
		return nil
	}
	if err := setUp(ctx, udid, fullScreenApps); err != nil {
		return err
	}
	if _, err := simctl(ctx, "boot", udid); err != nil {
		return err
	}
	if err := waitForQuietBoot(ctx, udid); err != nil {
		return err
	}
	if _, err := simctl(ctx, "ui", udid, "appearance", appearance); err != nil {
		return err
	}
	_, err := simctl(ctx, strings.Fields("status_bar "+udid+" override --time 9:41 --dataNetwork wifi --wifiMode active --wifiBars 3 --cellularMode active --cellularBars 4 --batteryState discharging --batteryLevel 100")...)
	return err
}
