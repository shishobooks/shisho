// Command appharness runs the Shisho app's end-to-end flows (ADR 0021):
// Maestro drives the app through its accessibility identifiers against a
// Shisho server seeded with small fixtures made for the run.
//
//	go run ./tools/appharness ios [-app Shisho.app] [-flows dir] [-keep] [-server checkout|release] [-shard i/n | -parallel 2]
//	go run ./tools/appharness android [-apks folder] [-flows dir] [-keep] [-shard i/n]
//	go run ./tools/appharness emulator [-image | -worktree | -avd NAME]
//	go run ./tools/appharness signoff [-keep] [-parallel n]
//	go run ./tools/appharness rerun-ci-ok SHA
//	go run ./tools/appharness serve [-empty] [-plugin-index URL]
//	go run ./tools/appharness base
//	go run ./tools/appharness fixtures DIR | -key
//	go run ./tools/appharness screenshots [-corpus DIR] [-device iphone|ipad] [-appearance dark|light] [-keep]
//	go run ./tools/appharness cleanup
//	go run ./tools/appharness simulator [-app Shisho.app] -- COMMAND...
//
// `ios` builds and seeds a throwaway server, installs the app on the
// worktree's simulator for flows, runs every flow, and removes the server's
// files afterwards; `-parallel` splits the flows into shards run at once,
// each with its own simulator and server (parallel.go), and `-server
// release` runs the release check against a server built from the newest
// release instead of this checkout (release.go). `android` runs the flows
// the Android app can run so far on an emulator of its own, started
// read-only from a base image worktrees share (emulator.go), which
// `emulator` makes. `emulator -worktree` starts the worktree's own emulator,
// a copy of the base kept running for QA (worktreeemulator.go), for `mise
// android:run`. `serve` runs the same seeded server until interrupted,
// for QA without touching real data (`mise start:qa`); `-empty` starts it
// before Setup instead, and `-plugin-index` uses another URL as the official
// plugin index, such as a test index on a branch of the plugins repository.
// `simulator` runs a command against the worktree's simulator for tests,
// its UDID in SIMULATOR_UDID. Each worktree's simulators are its own,
// cloned from a base once and kept booted between runs (worktreesim.go),
// and the fixtures are cached between runs (fixtures.go);
// SHISHO_HARNESS_FRESH=1 reuses neither. `signoff` runs the unit tests,
// every flow, and the release check on a committed checkout and posts the
// commit status this repository's pull requests merge on (signoff.go), and
// `rerun-ci-ok` reruns a CI OK that gave up waiting for it, for
// ios-on-github.yml. `fixtures -key` prints the cache's key, and `cleanup`
// deletes the worktree's simulators, emulator, and iOS build (`mise
// cleanup`). `ios`, `android`, `serve`, and `cleanup` remove the temp
// folders of runs that were killed outright (rundir.go), and `android`,
// `emulator`, and `cleanup` end their emulators.
// `screenshots` takes the App Store screenshots against a server on a copy of
// the Demo Corpus (screenshots.go).
// Use the mise tasks (`mise ios:harness`, `mise ios:test`,
// `mise android:harness`), which build what these need first.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var err error
	switch os.Args[1] {
	case "ios":
		err = runIOS(ctx, os.Args[2:])
	case "android":
		err = runAndroid(ctx, os.Args[2:])
	case "emulator":
		// Makes the base emulator ahead of a run, so its first boot can happen
		// while the app builds (`mise android:emulator`). With -image, names
		// the SDK package it's made from, for CI to install.
		// -worktree starts this worktree's own, and -avd NAME the AVD NAME,
		// and print its serial, for `mise android:run`.
		var serial string
		switch {
		case len(os.Args) == 3 && os.Args[2] == "-image":
			fmt.Println(emulatorImage())
		case len(os.Args) == 3 && os.Args[2] == "-worktree":
			var root string
			if root, err = os.Getwd(); err == nil {
				serial, err = worktreeEmulator(ctx, root)
			}
		case len(os.Args) == 4 && os.Args[2] == "-avd":
			serial, err = namedEmulator(ctx, os.Args[3])
		case len(os.Args) == 2:
			_, err = baseEmulator(ctx)
		default:
			usage()
		}
		if serial != "" {
			fmt.Println(serial)
		}
	case "signoff":
		err = runSignoff(ctx, os.Args[2:])
	case "rerun-ci-ok":
		if len(os.Args) != 3 {
			usage()
		}
		err = rerunCIOK(ctx, os.Args[2])
	case "screenshots":
		err = runScreenshots(ctx, os.Args[2:])
	case "serve":
		err = runServe(ctx, os.Args[2:])
	case "base":
		// Makes the base simulator ahead of a run, so its first boot can
		// happen while the app builds (`mise ios:simulator`). On one of GitHub's
		// runners, whose runs use disposable clones, it also boots the run's
		// clone.
		_, err = baseSimulator(ctx)
		if err == nil && disposableRunner() && !freshRun() {
			prepareClone(ctx)
		}
	case "fixtures":
		if len(os.Args) != 3 {
			usage()
		}
		var root string
		if root, err = os.Getwd(); err != nil {
			break
		}
		if os.Args[2] == "-key" {
			// What CI caches the fixtures by, so its cache matches ours.
			var key string
			if key, err = fixtureKey(root); err == nil {
				fmt.Println(key)
			}
		} else {
			err = writeFixtures(ctx, root, os.Args[2], false)
		}
	case "cleanup":
		var root string
		if root, err = os.Getwd(); err == nil {
			err = runCleanup(ctx, root)
		}
	case "simulator":
		err = runOnSimulator(ctx, os.Args[2:])
	default:
		usage()
	}
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "appharness:", err)
		os.Exit(1) //nolint:gocritic // stop already ran.
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: appharness ios [flags] | android [flags] | emulator [-image | -worktree | -avd NAME] | signoff [flags] | screenshots [flags] | rerun-ci-ok SHA | serve [-empty] [-plugin-index URL] | base | fixtures DIR | fixtures -key | cleanup | simulator [-app Shisho.app] -- COMMAND...")
	flag.PrintDefaults()
	os.Exit(2)
}
