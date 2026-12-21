package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/pkg/errors"
)

// defaultFlowsDir is the suite every run takes unless told otherwise.
const defaultFlowsDir = "mobile/harness/flows"

// iosOptions are `ios`'s flags.
type iosOptions struct {
	signoff                        bool
	retry                          []string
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
	run := flowRun{signoff: o.signoff, retry: o.retry, root: root, appPath: appPath, appID: appID, flows: flows, out: o.out, keep: o.keep, serverName: "this checkout", platform: "ios", device: iosDevice}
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
		if err := releaseCheckHasFlows(flows, flowSelection{releaseTag: rel.Tag, everyFlow: o.everyFlow, platform: "ios"}); err != nil {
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

// iosDevice takes the worktree's simulator for the run's purpose, with the
// app installed.
func iosDevice(ctx context.Context, r flowRun, _ []string) (*flowDevice, error) {
	sim, err := simulatorForRun(ctx, r.root, r.purpose, r.appID)
	if err != nil {
		// Boot can succeed before a cancelled reset returns an error.
		if r.shutdownAfter {
			shutdownWorktreeSimulator(ctx, r.root, r.purpose)
		}
		return nil, err
	}
	release := sim.Release
	if r.shutdownAfter {
		// Before Release, so no other run takes it mid-shutdown.
		release = func() {
			shutdownSimulator(ctx, sim.UDID)
			sim.Release()
		}
	}
	if _, err := simctl(ctx, "install", sim.UDID, r.appPath); err != nil {
		release()
		return nil, err
	}
	// Only the font import flow needs it, which fails on its own without it.
	if err := seedFiles(ctx, r.root, sim.UDID); err != nil {
		fmt.Fprintln(r.stderr, "appharness: couldn't put the font in Files, so the import flow will fail:", err)
	}
	return &flowDevice{id: sim.UDID, kind: "simulator", cloned: sim.cloned, release: release}, nil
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
