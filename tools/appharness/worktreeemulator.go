package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/pkg/errors"
)

// worktreeEmulatorPrefix names each worktree's own emulator, which `mise
// android:run` runs the app on for QA, followed by worktreeHash. It mustn't
// start with emulatorPrefix, whose AVDs the base's upkeep deletes.
const worktreeEmulatorPrefix = "shisho-worktree-"

// worktreeEmulatorNameRE matches the harness's own worktree emulators, and
// no AVD someone else named with the same prefix.
var worktreeEmulatorNameRE = regexp.MustCompile(`^` + worktreeEmulatorPrefix + `[0-9a-f]{12}$`)

// idleEmulatorShutdown is how long another worktree's emulator stays running
// after its last `mise android:run` before the upkeep shuts it down. It's
// longer than a simulator's, since QA goes on between runs; shutting it down
// loses only what's on its screen, as it keeps its disk.
const idleEmulatorShutdown = 2 * time.Hour

// worktreeEmulatorConfig is what a worktree's emulator sets over the base's
// config.ini: it boots cold from the disk it kept, whatever starts it, so
// nothing saves its memory beside it, gigabytes each time. The base's saved
// state can't be loaded in a copy, which names the base's own files.
var worktreeEmulatorConfig = []string{
	"fastboot.forceColdBoot=yes",
	"fastboot.forceFastBoot=no",
}

// cloneLeftovers are what the base's runs leave in its folder that a copy
// mustn't start with: its saved state, gigabytes that no copy can load, and
// the files of an emulator running on it, as do its *.lock files.
var cloneLeftovers = []string{"snapshots", "tmpAdbCmds", "bootcompleted.ini", "emu-launch-params.txt", "read-snapshot.txt", "snapshot.trace", "emulator-user.ini"}

// worktreeEmulatorState is what the harness keeps of a worktree's emulator,
// beside its lock, under the user's cache folder.
type worktreeEmulatorState struct {
	// Base is the base emulator it was copied from; a new base replaces it
	// the next time it isn't running.
	Base string `json:"base"`
	// Root is the worktree's folder; once it's gone, so is the emulator.
	Root string `json:"root"`
}

// worktreeEmulatorFiles are the state, lock, and log files of a worktree's
// emulator, and its AVD's name.
type worktreeEmulatorFiles struct {
	state, lock, log, name string
}

func worktreeEmulatorPaths(dir, root string) worktreeEmulatorFiles {
	return worktreeEmulatorFilesFor(dir, worktreeHash(root))
}

func worktreeEmulatorFilesFor(dir, hash string) worktreeEmulatorFiles {
	id := filepath.Join(dir, "worktree-"+hash)
	return worktreeEmulatorFiles{state: id + ".json", lock: id + ".lock", log: id + ".log", name: worktreeEmulatorPrefix + hash}
}

// avdControl copies, starts, checks, and stops emulators, so tests can
// stand in for the SDK.
type avdControl struct {
	running func(name string) bool
	stop    func(name string) error
	clone   func(ctx context.Context, base, name string) error
	// start starts the stopped AVD name, writing to log, and wait waits for
	// one already running; each returns its serial once it has booted.
	start func(ctx context.Context, name, log string) (string, error)
	wait  func(ctx context.Context, name string) (string, error)
}

// sdkControl is the avdControl of the SDK's own tools, for AVDs in avds and
// the harness's state in dir.
func sdkControl(dir, avds string) avdControl {
	serial := func(e *emulator, err error) (string, error) {
		if err != nil {
			return "", err
		}
		return e.serial, nil
	}
	return avdControl{
		running: avdRunning,
		stop:    stopAVD,
		clone: func(ctx context.Context, base, name string) error {
			return cloneEmulatorBase(ctx, dir, avds, base, name)
		},
		start: func(ctx context.Context, name, log string) (string, error) {
			return serial(startDetachedEmulator(ctx, name, log, "-no-window", "-no-audio", "-gpu", emulatorGPU, "-no-snapshot"))
		},
		wait: func(ctx context.Context, name string) (string, error) {
			return serial(waitForAVD(ctx, name, nil))
		},
	}
}

// worktreeEmulator returns the serial of the worktree's own emulator, booted,
// copying the base for it the first time and after the base changes, and
// starting it when it isn't running. It keeps running after the harness
// exits, for QA, until the upkeep shuts it down or `mise cleanup` deletes it.
func worktreeEmulator(ctx context.Context, root string) (string, error) {
	dir, err := emulatorStateDir()
	if err != nil {
		return "", err
	}
	avds, err := avdHome()
	if err != nil {
		return "", err
	}
	paths := worktreeEmulatorPaths(dir, root)
	unlock, err := waitForLock(ctx, paths.lock)
	if err != nil {
		return "", err
	}
	defer unlock()
	control := sdkControl(dir, avds)
	pruneWorktreeEmulators(dir, avds, root, control)

	base, err := baseEmulator(ctx)
	if err != nil {
		return "", err
	}
	return readyWorktreeEmulator(ctx, avds, paths, root, base, control)
}

// readyWorktreeEmulator returns the serial of the emulator paths names,
// booted, copying base for it when needsClone says to. A running one that
// never boots is stopped and started again on its own disk, keeping what QA
// left on it. One that fails to start is replaced with a fresh copy once, so
// a broken one doesn't fail every later run; that loses what QA kept on it,
// which a broken one can't give back anyway. Nothing is replaced for any
// other failure, or once ctx is canceled.
func readyWorktreeEmulator(ctx context.Context, avds string, paths worktreeEmulatorFiles, root, base string, control avdControl) (string, error) {
	state := readStateFile[worktreeEmulatorState](paths.state)
	clone := func() error {
		fmt.Fprintln(logOut(ctx), "appharness: making this worktree's emulator from the harness's base")
		if err := control.clone(ctx, base, paths.name); err != nil {
			return err
		}
		state = worktreeEmulatorState{Base: base, Root: root}
		return writeStateFile(paths.state, state)
	}
	running := control.running(paths.name)
	if needsClone(state, base, running, avdMade(avds, paths.name)) {
		if err := clone(); err != nil {
			return "", err
		}
	}
	if state.Root == "" {
		// Running with no state file, so started by hand after one was
		// lost; the next start replaces it, its base unknown.
		state.Root = root
	}
	// Written each time, as its last use, for the upkeep.
	if err := writeStateFile(paths.state, state); err != nil {
		return "", err
	}
	if running {
		serial, err := control.wait(ctx, paths.name)
		if err == nil || ctx.Err() != nil {
			return serial, err
		}
		fmt.Fprintf(logOut(ctx), "appharness: this worktree's emulator is running but didn't boot (%v); starting it again\n", err)
		if err := control.stop(paths.name); err != nil {
			return "", err
		}
	}
	fmt.Fprintln(logOut(ctx), "appharness: starting this worktree's emulator, which stays running for QA")
	serial, err := control.start(ctx, paths.name, paths.log)
	if err == nil || ctx.Err() != nil {
		return serial, err
	}
	fmt.Fprintf(logOut(ctx), "appharness: this worktree's emulator failed to start (%v); replacing it with a fresh copy of the base\n", err)
	if err := clone(); err != nil {
		return "", err
	}
	return control.start(ctx, paths.name, paths.log)
}

// needsClone says whether a worktree's emulator needs a fresh copy of base:
// the first time, once its files are gone, and after the base changes. Never
// while it runs, since QA may be using it.
func needsClone(state worktreeEmulatorState, base string, running, made bool) bool {
	return !running && (state.Base != base || !made)
}

// harnessAVD says whether name is one of the harness's own AVDs, which
// aren't for running the app on by hand.
func harnessAVD(name string) bool {
	return strings.HasPrefix(name, emulatorPrefix) || strings.HasPrefix(name, worktreeEmulatorPrefix)
}

// namedEmulator returns the serial of the AVD name, booted, starting it with
// a window when it isn't running, for `mise android:run --emulator`.
func namedEmulator(ctx context.Context, name string) (string, error) {
	if harnessAVD(name) {
		return "", errors.Errorf("%s is the harness's own emulator; leave out --emulator to use this worktree's", name)
	}
	var e *emulator
	var err error
	if avdRunning(name) {
		e, err = waitForAVD(ctx, name, nil)
	} else {
		dir, dirErr := emulatorStateDir()
		if dirErr != nil {
			return "", dirErr
		}
		fmt.Fprintf(logOut(ctx), "appharness: starting the emulator %s\n", name)
		e, err = startDetachedEmulator(ctx, name, filepath.Join(dir, "avd-"+name+".log"))
	}
	if err != nil {
		return "", err
	}
	return e.serial, nil
}

// cloneEmulatorBase copies base for name, with the base's lock, so the base
// isn't being made or deleted meanwhile.
func cloneEmulatorBase(ctx context.Context, dir, avds, base, name string) error {
	unlock, err := waitForLock(ctx, filepath.Join(dir, "base.lock"))
	if err != nil {
		return err
	}
	defer unlock()
	return cloneAVD(avds, base, name)
}

// cloneAVD makes the AVD name a copy of base, replacing any name there was.
// It's made beside it first and swapped in once whole, with the old one put
// back if the swap fails, so a copy that fails leaves the old one. The copy
// shares the base's blocks where the filesystem allows, so it takes space
// only as the emulator writes to it.
func cloneAVD(avds, base, name string) error {
	to := filepath.Join(avds, name+".avd")
	staging, old := to+".new", to+".old"
	if err := os.RemoveAll(staging); err != nil {
		return errors.WithStack(err)
	}
	err := copyAVD(filepath.Join(avds, base+".avd"), staging)
	if err == nil {
		err = configureClone(staging, base, name)
	}
	if err == nil {
		// The .ini names only the AVD's own folder, the same for every copy.
		var ini []byte
		if ini, err = os.ReadFile(filepath.Join(avds, base+".ini")); err == nil { //nolint:gosec // The base's own.
			err = writeFileWhole(filepath.Join(avds, name+".ini"), []byte(strings.ReplaceAll(string(ini), base, name)))
		}
		err = errors.WithStack(err)
	}
	if err == nil {
		err = swapIn(staging, to, old)
	}
	if err != nil {
		_ = os.RemoveAll(staging)
		return err
	}
	_ = os.RemoveAll(old)
	return nil
}

// swapIn moves staging to to, moving any to there was to old first, and back
// if the move fails.
func swapIn(staging, to, old string) error {
	if err := os.RemoveAll(old); err != nil {
		return errors.WithStack(err)
	}
	if err := os.Rename(to, old); err != nil && !os.IsNotExist(err) {
		return errors.WithStack(err)
	}
	if err := os.Rename(staging, to); err != nil {
		_ = os.Rename(old, to)
		return errors.WithStack(err)
	}
	return nil
}

// writeFileWhole writes path whole, so a reader never finds it half written.
func writeFileWhole(path string, data []byte) error {
	pending := path + ".new"
	if err := os.WriteFile(pending, data, 0o600); err != nil {
		return errors.WithStack(err)
	}
	return errors.WithStack(os.Rename(pending, path))
}

// copyAVD copies the AVD folder from to the new folder to, but for
// cloneLeftovers, as clones of its files where the filesystem can: an AVD's
// disk is gigabytes.
func copyAVD(from, to string) error {
	entries, err := os.ReadDir(from)
	if err != nil {
		return errors.Wrap(err, "copy the base emulator")
	}
	if err := os.Mkdir(to, 0o755); err != nil {
		return errors.WithStack(err)
	}
	for _, entry := range entries {
		if slices.Contains(cloneLeftovers, entry.Name()) || strings.HasSuffix(entry.Name(), ".lock") {
			continue
		}
		args := []string{"-R", "--reflink=auto"}
		if runtime.GOOS == "darwin" {
			args = []string{"-c", "-R"}
		}
		args = append(args, filepath.Join(from, entry.Name()), filepath.Join(to, entry.Name()))
		if out, err := exec.Command("cp", args...).CombinedOutput(); err != nil { //nolint:noctx,gosec // A local copy of the harness's own AVD.
			return errors.Wrapf(err, "copy the base emulator: %s", strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// configureClone sets the copy of base in folder to name, and to boot cold.
func configureClone(folder, base, name string) error {
	config := filepath.Join(folder, "config.ini")
	data, err := os.ReadFile(config) //nolint:gosec // The AVD just copied.
	if err != nil {
		return errors.WithStack(err)
	}
	return errors.WithStack(os.WriteFile(config, []byte(withConfig(strings.ReplaceAll(string(data), base, name), worktreeEmulatorConfig)), 0o600))
}

// avdMade says whether the AVD name has both its .ini and its folder.
func avdMade(avds, name string) bool {
	_, iniErr := os.Stat(filepath.Join(avds, name+".ini"))
	_, configErr := os.Stat(filepath.Join(avds, name+".avd", "config.ini"))
	return iniErr == nil && configErr == nil
}

// startDetachedEmulator starts the AVD name with args, in a process group of
// its own that outlives the harness, writing to log, and waits until it has
// booted. One that doesn't boot is ended, so the next run doesn't wait on it
// again.
func startDetachedEmulator(ctx context.Context, name, log string, args ...string) (*emulator, error) {
	tool, err := sdkTool("emulator/emulator")
	if err != nil {
		return nil, err
	}
	out, err := os.Create(log) //nolint:gosec // The harness's own state folder.
	if err != nil {
		return nil, errors.WithStack(err)
	}
	defer func() { _ = out.Close() }()
	cmd := exec.Command(tool, append([]string{"-avd", name, "-no-boot-anim", "-no-metrics"}, args...)...) //nolint:noctx,gosec // The SDK's own tool, meant to outlive the harness.
	if cmd.Env, err = sdkEnv(); err != nil {
		return nil, err
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		return nil, errors.Wrap(err, "start the emulator")
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	e, err := waitForAVD(ctx, name, exited)
	if err != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		select {
		case <-exited:
		case <-time.After(10 * time.Second):
		}
		return nil, errors.Wrapf(err, "the emulator's log is %s", log)
	}
	return e, nil
}

// waitForAVD waits until the running AVD name shows up in adb and has
// booted. exited, when not nil, closes if its emulator stops.
func waitForAVD(ctx context.Context, name string, exited chan struct{}) (*emulator, error) {
	ctx, cancel := context.WithTimeout(ctx, emulatorReadyTimeout)
	defer cancel()
	for {
		if serial := avdSerial(ctx, name); serial != "" {
			e := &emulator{serial: serial, exited: exited}
			return e, e.waitBooted(ctx)
		}
		select {
		case <-ctx.Done():
			return nil, errors.Wrapf(ctx.Err(), "wait for the emulator %s to start", name)
		case <-exited:
			return nil, errors.Errorf("the emulator %s stopped", name)
		case <-time.After(time.Second):
		}
	}
}

// avdSerial is the adb serial of the running AVD name, or "". It asks each
// emulator's console its name, briefly, so one that doesn't answer doesn't
// hold up the rest.
func avdSerial(ctx context.Context, name string) string {
	adb, err := sdkTool("platform-tools/adb")
	if err != nil {
		return ""
	}
	listCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	out, err := exec.CommandContext(listCtx, adb, "devices").Output() //nolint:gosec // The SDK's own tool.
	cancel()
	if err != nil {
		return ""
	}
	for _, serial := range emulatorSerials(string(out)) {
		probe, cancel := context.WithTimeout(ctx, 5*time.Second)
		avd, err := (&emulator{serial: serial}).adb(probe, "emu", "avd", "name")
		cancel()
		if err != nil {
			continue
		}
		if first, _, _ := strings.Cut(avd, "\n"); strings.TrimSpace(first) == name {
			return serial
		}
	}
	return ""
}

// emulatorSerials are the emulators in the output of `adb devices`, booted
// or not.
func emulatorSerials(devices string) []string {
	var serials []string
	for line := range strings.Lines(devices) {
		if fields := strings.Fields(line); len(fields) == 2 && strings.HasPrefix(fields[0], "emulator-") {
			serials = append(serials, fields[0])
		}
	}
	return serials
}

// emulatorPIDs are the processes whose executable is an emulator's, from
// the output of `ps -o pid=,comm=`, where comm is the executable's path on
// macOS and its name, cut to 15 characters, on Linux.
func emulatorPIDs(comms string) map[int]bool {
	pids := map[int]bool{}
	for line := range strings.Lines(comms) {
		pidField, exe, ok := strings.Cut(strings.TrimSpace(line), " ")
		pid, err := strconv.Atoi(pidField)
		if !ok || err != nil {
			continue
		}
		if name := filepath.Base(strings.TrimSpace(exe)); name == "emulator" || strings.HasPrefix(name, "qemu-system-") {
			pids[pid] = true
		}
	}
	return pids
}

// avdProcesses are the processes in running of the AVD name, given as
// `-avd NAME` or `@NAME`, of those whose executable emulators says is an
// emulator's, so a command that only mentions one never matches.
func avdProcesses(running []process, emulators map[int]bool, name string) []process {
	var found []process
	for _, p := range running {
		args := " " + p.Command + " "
		if emulators[p.PID] && (strings.Contains(args, " -avd "+name+" ") || strings.Contains(args, " @"+name+" ")) {
			found = append(found, p)
		}
	}
	return found
}

// runningAVD lists the emulator processes of the AVD name.
func runningAVD(name string) ([]process, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	comms, err := exec.CommandContext(ctx, "ps", "-axo", "pid=,comm=").Output()
	if err != nil {
		return nil, errors.Wrap(err, "list processes")
	}
	running, err := listProcesses()
	if err != nil {
		return nil, err
	}
	return avdProcesses(running, emulatorPIDs(string(comms)), name), nil
}

// avdRunning says whether the AVD name runs, and that it does when it can't
// tell, so nothing deletes one that might.
func avdRunning(name string) bool {
	found, err := runningAVD(name)
	return err != nil || len(found) > 0
}

// stopAVD shuts the running AVD name down, asking first so it removes the
// files it ran on, then ending what's left, and fails if it still runs.
func stopAVD(name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if serial := avdSerial(ctx, name); serial != "" {
		_, _ = (&emulator{serial: serial}).adb(ctx, "emu", "kill")
	}
	if avdStopped(name, 30*time.Second) {
		return nil
	}
	if found, err := runningAVD(name); err == nil {
		for _, p := range found {
			killProcess(p.PID)
		}
	}
	if avdStopped(name, 10*time.Second) {
		return nil
	}
	return errors.Errorf("the emulator %s didn't stop", name)
}

// avdStopped waits up to wait for the AVD name to stop running, and says
// whether it did.
func avdStopped(name string, wait time.Duration) bool {
	for deadline := time.Now().Add(wait); time.Now().Before(deadline); time.Sleep(time.Second) {
		if !avdRunning(name) {
			return true
		}
	}
	return !avdRunning(name)
}

// pruneWorktreeEmulators deletes the emulators of worktrees that are gone,
// and shuts down those unused for idleEmulatorShutdown, skipping any whose
// lock a start holds and the worktree at except, which is about to use its
// own. One whose state file doesn't name its worktree stays, since it might
// be anyone's.
func pruneWorktreeEmulators(dir, avds, except string, control avdControl) {
	own := ""
	if except != "" {
		own = worktreeEmulatorPaths(dir, except).name
	}
	states, _ := filepath.Glob(filepath.Join(dir, "worktree-*.json"))
	for _, statePath := range states {
		hash := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(statePath), "worktree-"), ".json")
		paths := worktreeEmulatorFilesFor(dir, hash)
		if paths.name == own {
			continue
		}
		lock, err := lockFile(paths.lock)
		if err != nil {
			continue
		}
		// A replacement copy a killed start left, which a start would
		// remove before making another.
		_ = os.RemoveAll(filepath.Join(avds, paths.name+".avd.new"))
		info, err := os.Stat(paths.state)
		state := readStateFile[worktreeEmulatorState](paths.state)
		switch {
		case err != nil || state.Root == "":
		case worktreeGone(state.Root):
			_ = discardEmulator(avds, paths, control)
		case time.Since(info.ModTime()) >= idleEmulatorShutdown && control.running(paths.name):
			_ = control.stop(paths.name)
		}
		unlockFile(lock)
	}
	removeOrphanEmulators(dir, avds, control)
}

// removeOrphanEmulators deletes the worktree emulators no state file names,
// such as one whose start was killed while it copied the base, or the folder
// a stopping emulator wrote to after it was deleted. Each is checked under
// its worktree's lock, which a start holds from copying the base until its
// state file names the copy, and which a start in progress holds too.
func removeOrphanEmulators(dir, avds string, control avdControl) {
	names := map[string]bool{}
	files, _ := filepath.Glob(filepath.Join(avds, worktreeEmulatorPrefix+"*"))
	for _, file := range files {
		name := filepath.Base(file)
		for _, suffix := range []string{".new", ".old", ".ini", ".avd"} {
			name = strings.TrimSuffix(name, suffix)
		}
		if worktreeEmulatorNameRE.MatchString(name) {
			names[name] = true
		}
	}
	for name := range names {
		paths := worktreeEmulatorFilesFor(dir, strings.TrimPrefix(name, worktreeEmulatorPrefix))
		lock, err := lockFile(paths.lock)
		if err != nil {
			continue
		}
		if _, err := os.Stat(paths.state); os.IsNotExist(err) {
			_ = discardEmulator(avds, paths, control)
		}
		unlockFile(lock)
	}
}

// discardEmulator stops and deletes a worktree's emulator and its files, but
// for its lock, which whoever holds it unlocks. Its state goes last, so one
// that fails to go is tried again.
func discardEmulator(avds string, paths worktreeEmulatorFiles, control avdControl) error {
	if control.running(paths.name) {
		if err := control.stop(paths.name); err != nil {
			return err
		}
	}
	if err := removeAVD(avds, paths.name); err != nil {
		return err
	}
	if err := os.Remove(paths.log); err != nil && !os.IsNotExist(err) {
		return errors.WithStack(err)
	}
	if err := os.Remove(paths.state); err != nil && !os.IsNotExist(err) {
		return errors.WithStack(err)
	}
	return nil
}

// discardWorktreeEmulator deletes the worktree's emulator, stopping it first,
// unless a start holds it (errBusy), for `mise cleanup`.
func discardWorktreeEmulator(root string) error {
	dir, err := emulatorStateDir()
	if err != nil {
		return err
	}
	avds, err := avdHome()
	if err != nil {
		return err
	}
	return discardWorktreeEmulatorIn(dir, avds, root, sdkControl(dir, avds))
}

func discardWorktreeEmulatorIn(dir, avds, root string, control avdControl) error {
	paths := worktreeEmulatorPaths(dir, root)
	// A worktree that never ran the app has nothing to discard.
	if _, err := os.Stat(paths.state); os.IsNotExist(err) && !avdMade(avds, paths.name) {
		return nil
	}
	lock, err := lockFile(paths.lock)
	if err != nil {
		return err
	}
	defer unlockFile(lock)
	return discardEmulator(avds, paths, control)
}

// pruneWorktreeEmulatorsExcept runs the upkeep for every worktree's
// emulator, but root's when root isn't "".
func pruneWorktreeEmulatorsExcept(root string) {
	dir, err := emulatorStateDir()
	if err != nil {
		return
	}
	avds, err := avdHome()
	if err != nil {
		return
	}
	pruneWorktreeEmulators(dir, avds, root, sdkControl(dir, avds))
}
