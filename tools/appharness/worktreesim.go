package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/pkg/errors"
)

// worktreeSimulatorPrefix names every worktree's simulator. It mustn't start
// with baseSimulatorPrefix or oldBaseSimulatorPrefix, whose simulators
// baseSimulator deletes.
const worktreeSimulatorPrefix = "Shisho Worktree"

// worktreePurposes are the simulators each worktree has: one for the unit
// tests and one for the flows, so the two can run at once, and one more for
// each other shard of `ios -parallel` (flowsPurpose).
var worktreePurposes = func() []string {
	purposes := []string{"tests"}
	for shard := 1; shard <= maxParallelShards; shard++ {
		purposes = append(purposes, flowsPurpose(shard))
	}
	return purposes
}()

// idleSimulatorShutdown is how long another worktree's simulator stays
// booted unused before a run shuts it down.
const idleSimulatorShutdown = time.Hour

// readyTimeout is how long cloning, booting, and resetting a worktree's
// simulator may take before it's replaced. A cold boot takes about half a
// minute.
const readyTimeout = 5 * time.Minute

// errBusy says a run holds the lock of a simulator or emulator.
var errBusy = errors.New("in use")

// runSimulator is the booted simulator a run uses, its UDID in UDID. Release
// it when the run ends.
type runSimulator struct {
	UDID string
	// cloned says the simulator was cloned from the base for this run, so
	// it has never run a flow.
	cloned  bool
	release func()
}

func (s *runSimulator) Release() { s.release() }

// disposableRunner says whether this runs on one of GitHub's own runners,
// which is thrown away after the job: there's nothing to keep for later runs,
// and nothing to clean up. A self-hosted runner, like a worktree, keeps its
// checkout's simulators warm between runs.
func disposableRunner() bool {
	return os.Getenv("GITHUB_ACTIONS") == "true" && os.Getenv("RUNNER_ENVIRONMENT") != "self-hosted"
}

// freshRun says whether SHISHO_HARNESS_FRESH asks for a run that reuses
// nothing: a disposable simulator, and fixtures made for the run.
func freshRun() bool {
	return os.Getenv("SHISHO_HARNESS_FRESH") != ""
}

// simulatorForRun returns a booted simulator for purpose (one of
// worktreePurposes) in the worktree at root, without the app bundleID or
// anything it kept, so the run starts from a known state.
//
// It's the worktree's own, kept booted between runs, since a clone of the
// base spends half a minute booting, and runs in other worktrees never share
// it. A run holds its simulator's lock for as long as it uses it; a second
// run in the same worktree meanwhile gets a disposable clone. GitHub's own
// runners (disposableRunner) get a disposable clone too, and so does
// SHISHO_HARNESS_FRESH, which also discards the worktree's own.
func simulatorForRun(ctx context.Context, root, purpose, bundleID string) (*runSimulator, error) {
	switch {
	case disposableRunner():
	case freshRun():
		if err := discardWorktreeSimulator(root, purpose); err != nil && !errors.Is(err, errBusy) {
			return nil, err
		}
	default:
		sim, err := worktreeSimulator(ctx, root, purpose, bundleID)
		if !errors.Is(err, errBusy) {
			return sim, err
		}
		fmt.Fprintln(logOut(ctx), "appharness: another run in this worktree is using its simulator; using a disposable one")
	}
	clone, err := cloneSimulator(ctx)
	if err != nil {
		return nil, err
	}
	return &runSimulator{UDID: clone.UDID, cloned: true, release: clone.Remove}, nil
}

// worktreeSimulatorState is what the harness keeps of a worktree's
// simulator, beside its lock, under the user's cache folder.
type worktreeSimulatorState struct {
	UDID string `json:"udid"`
	// Base is the base simulator it was cloned from; a new base replaces it.
	Base string `json:"base"`
	// Root is the worktree's folder; once it's gone, so is the simulator.
	Root string `json:"root"`
}

// worktreeSimulatorFiles are the state and lock files of a worktree's
// simulator, and the simulator's name.
type worktreeSimulatorFiles struct {
	state, lock, name string
}

func simulatorStateDir() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", errors.WithStack(err)
	}
	dir := filepath.Join(cache, "shisho-appharness", "simulators")
	return dir, errors.WithStack(os.MkdirAll(dir, 0o755))
}

// worktreeHash names the worktree at root in its simulators' names and
// files.
func worktreeHash(root string) string {
	sum := sha256.Sum256([]byte(root))
	return hex.EncodeToString(sum[:])[:12]
}

func worktreeSimulatorPaths(dir, root, purpose string) worktreeSimulatorFiles {
	hash := worktreeHash(root)
	id := purpose + "-" + hash
	return worktreeSimulatorFiles{
		state: filepath.Join(dir, id+".json"),
		lock:  filepath.Join(dir, id+".lock"),
		name:  fmt.Sprintf("%s %s %s", worktreeSimulatorPrefix, purpose, hash),
	}
}

func readSimulatorState(path string) worktreeSimulatorState {
	return readStateFile[worktreeSimulatorState](path)
}

// readStateFile reads a state file the harness wrote with writeStateFile, or
// returns the zero state when there's none or it can't be read.
func readStateFile[T any](path string) T {
	var state T
	if data, err := os.ReadFile(path); err == nil { //nolint:gosec // The harness's own state folder.
		_ = json.Unmarshal(data, &state)
	}
	return state
}

// worktreeSimulatorBases returns the bases the worktrees' simulators in dir
// were cloned from, as their state files say. A state file it can't read
// might name any base, so it fails rather than leave one out.
func worktreeSimulatorBases(dir string) (map[string]bool, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, errors.WithStack(err)
	}
	bases := map[string]bool{}
	for _, path := range paths {
		data, err := os.ReadFile(path) //nolint:gosec // The harness's own state folder.
		if os.IsNotExist(err) {
			continue // Its worktree was cleaned up meanwhile.
		}
		if err != nil {
			return nil, errors.WithStack(err)
		}
		var state worktreeSimulatorState
		if err := json.Unmarshal(data, &state); err != nil {
			return nil, errors.Wrapf(err, "read %s", path)
		}
		if state.Base != "" {
			bases[state.Base] = true
		}
	}
	return bases, nil
}

func writeSimulatorState(path string, state worktreeSimulatorState) error {
	return writeStateFile(path, state)
}

// writeStateFile writes a state file whole, so a reader never finds it half
// written.
func writeStateFile(path string, state any) error {
	data, err := json.Marshal(state)
	if err != nil {
		return errors.WithStack(err)
	}
	pending := path + ".new"
	if err := os.WriteFile(pending, data, 0o600); err != nil {
		return errors.WithStack(err)
	}
	return errors.WithStack(os.Rename(pending, path))
}

// lockFile takes path's exclusive lock without waiting. The lock ends with
// the process if unlockFile never runs. The file itself stays, so every run
// locks the same one.
func lockFile(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // The harness's own state folder.
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errBusy
		}
		return nil, errors.Wrapf(err, "lock %s", path)
	}
	return f, nil
}

// waitForLock takes path's exclusive lock, waiting for whoever holds it, and
// returns how to let it go.
func waitForLock(ctx context.Context, path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // The harness's own state folder.
	if err != nil {
		return nil, errors.WithStack(err)
	}
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { unlockFile(f) }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			_ = f.Close()
			return nil, errors.Wrapf(err, "lock %s", path)
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, errors.WithStack(ctx.Err())
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func unlockFile(f *os.File) {
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	_ = f.Close()
}

// worktreeSimulator returns the worktree's simulator for purpose, booted and
// reset, cloning the base for it the first time and after the base changes.
// One that fails to boot or reset is replaced once, so a wedged simulator
// doesn't fail every later run.
func worktreeSimulator(ctx context.Context, root, purpose, bundleID string) (*runSimulator, error) {
	dir, err := simulatorStateDir()
	if err != nil {
		return nil, err
	}
	paths := worktreeSimulatorPaths(dir, root, purpose)
	lock, err := lockFile(paths.lock)
	if err != nil {
		return nil, err
	}
	held := false
	defer func() {
		if !held {
			unlockFile(lock)
		}
	}()
	pruneWorktreeSimulators(ctx, dir, root)

	base, err := baseSimulator(ctx)
	if err != nil {
		return nil, err
	}
	// Each attempt has its own deadline, so a simctl command that hangs
	// leaves time for the replacement.
	attempt := func(replace bool) (string, bool, error) {
		attemptCtx, cancel := context.WithTimeout(ctx, readyTimeout)
		defer cancel()
		return readyWorktreeSimulator(attemptCtx, paths, root, base, bundleID, replace)
	}
	udid, cloned, err := attempt(false)
	if err != nil && ctx.Err() == nil {
		fmt.Fprintf(logOut(ctx), "appharness: this worktree's simulator failed (%v); replacing it\n", err)
		udid, cloned, err = attempt(true)
	}
	if err != nil {
		return nil, err
	}
	held = true
	return &runSimulator{UDID: udid, cloned: cloned, release: func() { unlockFile(lock) }}, nil
}

// readyWorktreeSimulator boots and resets the simulator paths names, first
// cloning base for it when there's none yet, it's from another base, or
// replace says to, and says whether it cloned it.
func readyWorktreeSimulator(ctx context.Context, paths worktreeSimulatorFiles, root, base, bundleID string, replace bool) (string, bool, error) {
	state := readSimulatorState(paths.state)
	devices, err := listDevices(ctx)
	if err != nil {
		return "", false, err
	}
	device, exists := devices[state.UDID]
	cloned := false
	if replace || !exists || !device.IsAvailable || state.Base != base {
		if exists {
			removeSimulator(state.UDID)
		}
		clonedBase, udid, err := cloneBase(ctx, paths.name)
		if err != nil {
			return "", false, err
		}
		state = worktreeSimulatorState{UDID: udid, Base: clonedBase, Root: root}
		if err := writeSimulatorState(paths.state, state); err != nil {
			removeSimulator(udid)
			return "", false, err
		}
		device = simctlDevice{UDID: udid, State: "Shutdown"}
		cloned = true
	}
	// Its last use, for pruneWorktreeSimulators.
	now := time.Now()
	_ = os.Chtimes(paths.state, now, now)
	if device.State != "Booted" {
		fmt.Fprintln(logOut(ctx), "appharness: booting this worktree's simulator")
		if _, err := simctl(ctx, "boot", state.UDID); err != nil {
			return "", false, err
		}
	}
	if err := waitForQuietBoot(ctx, state.UDID); err != nil {
		return "", false, err
	}
	return state.UDID, cloned, resetSimulator(ctx, state.UDID, bundleID)
}

// resetSimulator removes the app and its data, and empties the Keychain,
// which keeps the app's sign-ins after it's removed.
func resetSimulator(ctx context.Context, udid, bundleID string) error {
	if _, err := simctl(ctx, "uninstall", udid, bundleID); err != nil {
		return err
	}
	_, err := simctl(ctx, "keychain", udid, "reset")
	return err
}

// shutdownWorktreeSimulator shuts down the worktree's simulator for purpose
// once idle. The next run boots it again.
func shutdownWorktreeSimulator(ctx context.Context, root, purpose string) {
	dir, err := simulatorStateDir()
	if err != nil {
		return
	}
	paths := worktreeSimulatorPaths(dir, root, purpose)
	// Without a state file there's no simulator, and taking the lock would
	// leave an empty lock file behind.
	if _, err := os.Stat(paths.state); err != nil {
		return
	}
	unlock, err := lockForShutdown(ctx, paths.lock, purpose)
	if err != nil {
		return
	}
	defer unlock()
	if state := readSimulatorState(paths.state); state.UDID != "" {
		shutdownSimulator(ctx, state.UDID)
	}
}

func lockForShutdown(ctx context.Context, path, purpose string) (func(), error) {
	// On cancellation mise can exit before its simulator task finishes
	// stopping xcodebuild. Give the task time to release the tests lock
	// before the next signoff starts. Leave unrelated busy devices alone.
	if purpose == "tests" && ctx.Err() != nil {
		stopping, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		return waitForLock(stopping, path)
	}
	lock, err := lockFile(path)
	if err != nil {
		return nil, err
	}
	return func() { unlockFile(lock) }, nil
}

// Give even a cancelled run time to free its simulator without a stalled
// shutdown holding the signoff lock indefinitely.
func shutdownSimulator(ctx context.Context, udid string) {
	stopping, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	_, _ = simctl(stopping, "shutdown", udid)
}

// discardWorktreeSimulator deletes the worktree's simulator for purpose,
// unless a run holds it (errBusy).
func discardWorktreeSimulator(root, purpose string) error {
	dir, err := simulatorStateDir()
	if err != nil {
		return err
	}
	paths := worktreeSimulatorPaths(dir, root, purpose)
	// A worktree that never ran the checks has nothing to discard.
	if _, err := os.Stat(paths.state); os.IsNotExist(err) {
		return nil
	}
	lock, err := lockFile(paths.lock)
	if err != nil {
		return err
	}
	defer unlockFile(lock)
	if state := readSimulatorState(paths.state); state.UDID != "" {
		removeSimulator(state.UDID)
	}
	if err := os.Remove(paths.state); err != nil && !os.IsNotExist(err) {
		return errors.WithStack(err)
	}
	return nil
}

// runCleanup deletes the simulators, emulator, and iOS build of the
// worktree at root (worktreebuild.go), the simulators and emulators of
// worktrees that are gone, the simulators, emulators, and temp folders of
// runs that were killed (screenshots.go, worktreeemulator.go, emulator.go,
// rundir.go), and the folders CoreSimulator leaves for deleted and stopped
// simulators (simleftovers.go), for when a worktree is put away (`mise
// cleanup`).
// It leaves the fixture cache, which worktrees share.
func runCleanup(ctx context.Context, root string) error {
	for _, purpose := range worktreePurposes {
		err := discardWorktreeSimulator(root, purpose)
		if errors.Is(err, errBusy) {
			fmt.Fprintf(os.Stderr, "appharness: a run is using this worktree's %s simulator; left it\n", purpose)
			continue
		}
		if err != nil {
			return err
		}
	}
	err := discardWorktreeEmulator(root)
	if errors.Is(err, errBusy) {
		fmt.Fprintln(os.Stderr, "appharness: this worktree's emulator is starting; left it")
	} else if err != nil {
		return err
	}
	dir, err := simulatorStateDir()
	if err != nil {
		return err
	}
	pruneWorktreeSimulators(ctx, dir, "")
	pruneWorktreeEmulatorsExcept("")
	sweepLeftoverEmulators()
	removeAbandonedScreenshotSimulators(ctx)
	removeDeletedSimulatorLeftovers(ctx)
	removeDeadSimulatorLaunchdDirs(ctx)
	sweepLeftoverRunDirs()
	// Last, so a checkout git can't read still gets everything above.
	err = removeWorktreeBuild(ctx, dir, root)
	if errors.Is(err, errBusy) {
		fmt.Fprintf(os.Stderr, "appharness: a run is using this worktree's iOS build; left %s\n", iosBuildDir)
		return nil
	}
	return err
}

// pruneWorktreeSimulators deletes the simulators of worktrees that are gone,
// and shuts down those unused for idleSimulatorShutdown, skipping any a run
// holds. It leaves the flows simulators of the worktree at except alone: a
// parallel run's shards take them at the same moment, and one pruning
// another's would push it onto a disposable clone.
func pruneWorktreeSimulators(ctx context.Context, dir, except string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		statePath := filepath.Join(dir, entry.Name())
		id, ok := strings.CutSuffix(entry.Name(), ".json")
		if !ok || !prunable(statePath) || (strings.HasPrefix(id, "flows") && except != "" && readSimulatorState(statePath).Root == except) {
			continue
		}
		lock, err := lockFile(filepath.Join(dir, id+".lock"))
		if err != nil {
			continue
		}
		// Checked again under the lock: a run may have used it meanwhile.
		if prunable(statePath) {
			state := readSimulatorState(statePath)
			if worktreeGone(state.Root) {
				removeSimulator(state.UDID)
				_ = os.Remove(statePath)
			} else {
				_, _ = simctl(ctx, "shutdown", state.UDID)
			}
		}
		unlockFile(lock)
	}
	removeOrphanSimulators(ctx, dir, except)
}

// removeOrphanSimulators deletes worktree simulators no state file names,
// such as one whose deletion failed after its state file went. Each is
// checked under its worktree's lock, which a run holds from cloning a
// simulator until its state file names it.
func removeOrphanSimulators(ctx context.Context, dir, except string) {
	devices, err := listDevices(ctx)
	if err != nil {
		return
	}
	for udid, device := range devices {
		purposeAndHash, ok := strings.CutPrefix(device.Name, worktreeSimulatorPrefix+" ")
		if !ok {
			continue
		}
		id := strings.ReplaceAll(purposeAndHash, " ", "-")
		if except != "" && strings.HasPrefix(id, "flows") && strings.HasSuffix(id, "-"+worktreeHash(except)) {
			continue
		}
		lock, err := lockFile(filepath.Join(dir, id+".lock"))
		if err != nil {
			continue
		}
		if readSimulatorState(filepath.Join(dir, id+".json")).UDID != udid {
			removeSimulator(udid)
		}
		unlockFile(lock)
	}
}

// prunable says whether the simulator statePath describes belongs to a
// worktree that's gone, or has gone unused for idleSimulatorShutdown.
func prunable(statePath string) bool {
	info, err := os.Stat(statePath)
	if err != nil {
		return false
	}
	state := readSimulatorState(statePath)
	return state.UDID != "" && (worktreeGone(state.Root) || time.Since(info.ModTime()) >= idleSimulatorShutdown)
}

func worktreeGone(root string) bool {
	_, err := os.Stat(root)
	return os.IsNotExist(err)
}

// listDevices returns every simulator by UDID.
func listDevices(ctx context.Context) (map[string]simctlDevice, error) {
	return listDevicesIn(ctx, "")
}

// listDevicesIn returns every simulator by UDID, in the device set at the
// path set, or in the default set when set is "".
func listDevicesIn(ctx context.Context, set string) (map[string]simctlDevice, error) {
	args := []string{"list", "devices", "-j"}
	if set != "" {
		args = append([]string{"--set", set}, args...)
	}
	out, err := simctl(ctx, args...)
	if err != nil {
		return nil, err
	}
	var listing struct {
		Devices map[string][]simctlDevice `json:"devices"`
	}
	if err := json.Unmarshal([]byte(out), &listing); err != nil {
		return nil, errors.WithStack(err)
	}
	byUDID := map[string]simctlDevice{}
	for _, devices := range listing.Devices {
		for _, d := range devices {
			byUDID[d.UDID] = d
		}
	}
	return byUDID, nil
}

// removeSimulator shuts a simulator down and deletes it, even after the run
// was interrupted.
func removeSimulator(udid string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	_, _ = simctl(ctx, "shutdown", udid)
	deleteSimulator(ctx, udid)
}
