package main

import (
	"context"
	"encoding/json"
	"flag"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pkg/errors"
)

// defaultAPKFolder is where `mise android:build` puts the debug app.
const defaultAPKFolder = "mobile/android/app/build/outputs/apk/debug"

// waitingOnAndroid names the flows the Android app can't run yet, by what
// they wait for: every other flow for both platforms runs on Android
// unchanged. A change that builds what one waits for takes it off.
var waitingOnAndroid = map[string]string{
	"download_and_play_tracks_offline.yaml": "multi-Track listening on Android (#1105)",
	"listen_to_the_end_tracks.yaml":         "multi-Track listening on Android (#1105)",
}

// flowsWaitingOn names the flows platform's app can't run yet.
func flowsWaitingOn(platform string) map[string]string {
	if platform == "android" {
		return waitingOnAndroid
	}
	return nil
}

// runAndroid runs the flows against the Android app on an emulator of the
// run's own (emulator.go).
func runAndroid(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("android", flag.ExitOnError)
	run := flowRun{stdout: os.Stdout, stderr: os.Stderr, serverName: "this checkout", waiting: flowsWaitingOn("android"), platform: "android", device: androidDevice}
	apks := flags.String("apks", defaultAPKFolder, "the folder the app was built into")
	flows := flags.String("flows", defaultFlowsDir, "folder of Maestro flows to run")
	flags.BoolVar(&run.keep, "keep", false, "keep the run's folder (server log, database, Maestro output) for debugging")
	flags.StringVar(&run.out, "out", "", "make the run's folder here, and keep it")
	flags.StringVar(&run.shard, "shard", "", "run only this shard of the flows, as i/n (CI's parallel jobs)")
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
	// The run uses an emulator of its own, so the worktree's idle one goes
	// too.
	pruneWorktreeEmulatorsExcept("")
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
	if err := installWhenReady(ctx, installRetryWait, func() (string, error) {
		return emulator.adb(ctx, "install", "-r", r.appPath)
	}); err != nil {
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
	if err := seedAndroidFiles(ctx, r.root, emulator); err != nil {
		emulator.Stop()
		return nil, err
	}
	app := androidApp{emulator: emulator, id: r.appID}
	return &flowDevice{id: emulator.serial, kind: "emulator", release: emulator.Stop, app: app}, nil
}

// installTries is how many times installWhenReady tries, and
// installRetryWait how long it waits between them.
const (
	installTries     = 10
	installRetryWait = 3 * time.Second
)

// installWhenReady runs install, again while the device's own services fail
// it: one that has just booted takes commands a moment before everything an
// install needs has started, and the install then crashes inside Android
// ("Exception occurred while executing"). An app Android refuses fails at
// once.
func installWhenReady(ctx context.Context, wait time.Duration, install func() (string, error)) error {
	for try := 1; ; try++ {
		out, err := install()
		if err == nil || try == installTries || !strings.Contains(out, "Exception occurred while executing") {
			return err
		}
		select {
		case <-ctx.Done():
			return errors.WithStack(ctx.Err())
		case <-time.After(wait):
		}
	}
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
