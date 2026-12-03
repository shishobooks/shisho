package main

import (
	"context"
	"encoding/json"
	"flag"
	"net/url"
	"os"
	"path/filepath"

	"github.com/pkg/errors"
)

// defaultAPKFolder is where `mise android:build` puts the debug app.
const defaultAPKFolder = "mobile/android/app/build/outputs/apk/debug"

// waitingOnAndroid names the flows the Android app can't run yet, by what
// they wait for: every other flow for both platforms runs on Android
// unchanged. A change that builds what one waits for takes it off.
var waitingOnAndroid = map[string]string{
	"download_and_play_offline.yaml":  "the ebook reader; download_and_listen_offline.yaml covers the rest",
	"listen_offline.yaml":             "Bookmarks in the player",
	"read_and_reopen.yaml":            "the ebook reader",
	"read_fixed_layout.yaml":          "the ebook reader",
	"reader_footnote.yaml":            "the ebook reader",
	"reader_rapid_turns.yaml":         "the ebook reader",
	"reader_settings.yaml":            "the ebook reader",
	"reading_record_offline.yaml":     "changing the reading record",
	"reading_stats_offline.yaml":      "the Reading Stats page",
	"server_set_up_again.yaml":        "Bookmarks in the player",
	"sign_out_sends_changes.yaml":     "Bookmarks in the player",
	"sleep_timer_end_of_chapter.yaml": "the sleep timer",
}

// runAndroid runs the flows against the Android app on an emulator of the
// run's own (emulator.go).
func runAndroid(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("android", flag.ExitOnError)
	run := flowRun{stdout: os.Stdout, stderr: os.Stderr, serverName: "this checkout", waiting: waitingOnAndroid, platform: "android", device: androidDevice}
	apks := flags.String("apks", defaultAPKFolder, "the folder the app was built into")
	flows := flags.String("flows", defaultFlowsDir, "folder of Maestro flows to run")
	flags.BoolVar(&run.keep, "keep", false, "keep the run's folder (server log, database, Maestro output) for debugging")
	flags.StringVar(&run.out, "out", "", "make the run's folder here, and keep it")
	if err := flags.Parse(args); err != nil {
		return err
	}
	var err error
	if run.root, err = os.Getwd(); err != nil {
		return errors.WithStack(err)
	}
	if run.flows, err = filepath.Abs(*flows); err != nil {
		return errors.WithStack(err)
	}
	if paths, _, err := selectFlows(run.flows, flowSelection{waiting: run.waiting, platform: run.platform}); err != nil {
		return err
	} else if len(paths) == 0 {
		return errors.Errorf("no flows in %s", run.flows)
	}
	if run.appPath, run.appID, err = builtAPK(*apks); err != nil {
		return err
	}
	sweepLeftoverRunDirs()
	return runFlows(ctx, run)
}

// androidDevice starts an emulator for the run, with the app installed, that
// reaches the server at its own localhost.
func androidDevice(ctx context.Context, r flowRun, serverURL string) (*flowDevice, error) {
	base, err := baseEmulator(ctx)
	if err != nil {
		return nil, err
	}
	emulator, err := startRunEmulator(ctx, base)
	if err != nil {
		return nil, err
	}
	if _, err := emulator.adb(ctx, "install", "-r", r.appPath); err != nil {
		emulator.Stop()
		return nil, err
	}
	// Through adb, not the emulator's own network: its Wi-Fi can lose its
	// signal for a minute after the saved state loads.
	server, err := url.Parse(serverURL)
	if err != nil {
		emulator.Stop()
		return nil, errors.WithStack(err)
	}
	port := "tcp:" + server.Port()
	if _, err := emulator.adb(ctx, "reverse", port, port); err != nil {
		emulator.Stop()
		return nil, err
	}
	return &flowDevice{id: emulator.serial, kind: "emulator", release: emulator.Stop}, nil
}

// builtAPK returns the app built into dir, and its application id, from what
// Gradle wrote beside it.
func builtAPK(dir string) (path, appID string, err error) {
	data, err := os.ReadFile(filepath.Join(dir, "output-metadata.json")) //nolint:gosec // The app this run built.
	if os.IsNotExist(err) {
		return "", "", errors.Errorf("no app in %s; build it first with `mise android:build`", dir)
	}
	if err != nil {
		return "", "", errors.WithStack(err)
	}
	var metadata struct {
		ApplicationID string `json:"applicationId"`
		Elements      []struct {
			OutputFile string `json:"outputFile"`
		} `json:"elements"`
	}
	if err := json.Unmarshal(data, &metadata); err != nil {
		return "", "", errors.Wrapf(err, "read what's built in %s", dir)
	}
	if len(metadata.Elements) != 1 || metadata.ApplicationID == "" {
		return "", "", errors.Errorf("%d apps in %s: want one", len(metadata.Elements), dir)
	}
	path, err = filepath.Abs(filepath.Join(dir, metadata.Elements[0].OutputFile))
	return path, metadata.ApplicationID, errors.WithStack(err)
}
