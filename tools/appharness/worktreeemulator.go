package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/pkg/errors"
)

// worktreeEmulatorPrefix names each worktree's own emulator, which `mise
// android:run` runs the app on for QA. It mustn't start with emulatorPrefix,
// whose AVDs the base's upkeep deletes.
const worktreeEmulatorPrefix = "shisho-worktree-"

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
// mustn't start with: its saved state, and the files of an emulator running
// on it.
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

func readEmulatorState(path string) worktreeEmulatorState {
	var state worktreeEmulatorState
	if data, err := os.ReadFile(path); err == nil { //nolint:gosec // The harness's own state folder.
		_ = json.Unmarshal(data, &state)
	}
	return state
}

// writeEmulatorState writes an emulator's state file whole, so a reader never
// finds it half written.
func writeEmulatorState(path string, state worktreeEmulatorState) error {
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
	pruneWorktreeEmulators(dir, avds, root, sdkAVDControl)

	base, err := baseEmulator(ctx)
	if err != nil {
		return "", err
	}
	state := readEmulatorState(paths.state)
	running := avdRunning(paths.name)
	if !running && (state.Base != base || !avdMade(avds, paths.name)) {
		fmt.Fprintln(logOut(ctx), "appharness: making this worktree's emulator from the harness's base")
		if err := cloneEmulatorBase(ctx, dir, avds, base, paths.name); err != nil {
			return "", err
		}
		state = worktreeEmulatorState{Base: base, Root: root}
	}
	if state.Root == "" {
		// Running with no state file, so started by hand after one was
		// lost; the next start replaces it, its base unknown.
		state.Root = root
	}
	if err := writeEmulatorState(paths.state, state); err != nil {
		return "", err
	}

	var e *emulator
	if running {
		e, err = waitForAVD(ctx, paths.name, nil)
	} else {
		fmt.Fprintln(logOut(ctx), "appharness: starting this worktree's emulator, which stays running for QA")
		e, err = startDetachedEmulator(ctx, paths.name, paths.log, "-no-window", "-no-audio", "-gpu", emulatorGPU, "-no-snapshot")
	}
	if err != nil {
		return "", err
	}
	return e.serial, nil
}

// namedEmulator returns the serial of the AVD name, booted, starting it with
// a window when it isn't running, for `mise android:run --emulator`. The
// harness's own AVDs aren't for running the app on by hand.
func namedEmulator(ctx context.Context, name string) (string, error) {
	if strings.HasPrefix(name, emulatorPrefix) || strings.HasPrefix(name, worktreeEmulatorPrefix) {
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
// The copy shares the base's blocks where the filesystem allows, so it takes
// space only as the emulator writes to it.
func cloneAVD(avds, base, name string) error {
	removeAVD(avds, name)
	from, to := filepath.Join(avds, base+".avd"), filepath.Join(avds, name+".avd")
	err := copyAVD(from, to)
	if err == nil {
		err = finishClone(avds, base, name)
	}
	if err != nil {
		removeAVD(avds, name)
	}
	return err
}

// copyAVD copies the folder from to to, as clones of its files where the
// filesystem can: an AVD's disk is gigabytes.
func copyAVD(from, to string) error {
	args := []string{"-R", "--reflink=auto", from, to}
	if runtime.GOOS == "darwin" {
		args = []string{"-c", "-R", from, to}
	}
	if out, err := exec.Command("cp", args...).CombinedOutput(); err != nil { //nolint:noctx,gosec // A local copy of the harness's own AVD.
		return errors.Wrapf(err, "copy the base emulator: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func finishClone(avds, base, name string) error {
	folder := filepath.Join(avds, name+".avd")
	locks, _ := filepath.Glob(filepath.Join(folder, "*.lock"))
	for _, left := range append(locks, cloneLeftovers...) {
		if err := os.RemoveAll(filepath.Join(folder, filepath.Base(left))); err != nil {
			return errors.WithStack(err)
		}
	}
	config := filepath.Join(folder, "config.ini")
	data, err := os.ReadFile(config) //nolint:gosec // The AVD just copied.
	if err != nil {
		return errors.WithStack(err)
	}
	if err := os.WriteFile(config, []byte(withConfig(strings.ReplaceAll(string(data), base, name), worktreeEmulatorConfig)), 0o600); err != nil {
		return errors.WithStack(err)
	}
	ini, err := os.ReadFile(filepath.Join(avds, base+".ini")) //nolint:gosec // The base's own.
	if err != nil {
		return errors.WithStack(err)
	}
	return errors.WithStack(os.WriteFile(filepath.Join(avds, name+".ini"), []byte(strings.ReplaceAll(string(ini), base, name)), 0o600))
}

func avdMade(avds, name string) bool {
	_, iniErr := os.Stat(filepath.Join(avds, name+".ini"))
	_, configErr := os.Stat(filepath.Join(avds, name+".avd", "config.ini"))
	return iniErr == nil && configErr == nil
}

// startDetachedEmulator starts the AVD name with args, in a process group of
// its own that outlives the harness, writing to log, and waits until it has
// booted.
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

// avdSerial is the adb serial of the running AVD name, or "".
func avdSerial(ctx context.Context, name string) string {
	adb, err := sdkTool("platform-tools/adb")
	if err != nil {
		return ""
	}
	out, err := exec.CommandContext(ctx, adb, "devices").Output() //nolint:gosec // The SDK's own tool.
	if err != nil {
		return ""
	}
	for _, serial := range emulatorSerials(string(out)) {
		avd, err := (&emulator{serial: serial}).adb(ctx, "emu", "avd", "name")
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

var avdFlagRE = regexp.MustCompile(`(?:^|/)(?:qemu-system-\S+|emulator) (?:.* )?-avd (\S+)(?: |$)`)

// avdProcesses are the emulator processes in running of the AVD name.
func avdProcesses(running []process, name string) []process {
	var found []process
	for _, p := range running {
		if match := avdFlagRE.FindStringSubmatch(p.Command); match != nil && match[1] == name {
			found = append(found, p)
		}
	}
	return found
}

func avdRunning(name string) bool {
	running, err := listProcesses()
	return err == nil && len(avdProcesses(running, name)) > 0
}

// stopAVD shuts the running AVD name down, asking first so it removes the
// files it ran on, then ending what's left.
func stopAVD(name string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if serial := avdSerial(ctx, name); serial != "" {
		_, _ = (&emulator{serial: serial}).adb(ctx, "emu", "kill")
	}
	for range 30 {
		if !avdRunning(name) {
			return
		}
		time.Sleep(time.Second)
	}
	if running, err := listProcesses(); err == nil {
		for _, p := range avdProcesses(running, name) {
			killProcess(p.PID)
		}
	}
}

// avdControl checks and stops the worktrees' emulators, so tests can stand
// in for the SDK.
type avdControl struct {
	running func(name string) bool
	stop    func(name string)
}

var sdkAVDControl = avdControl{running: avdRunning, stop: stopAVD}

// pruneWorktreeEmulators deletes the emulators of worktrees that are gone,
// and those no state file names, such as one whose state was lost while it
// was copied, and shuts down those unused for idleEmulatorShutdown. It skips
// any whose lock a start holds, and the worktree at except, which is about to
// use its own.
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
		info, err := os.Stat(paths.state)
		state := readEmulatorState(paths.state)
		switch {
		case err != nil:
		case worktreeGone(state.Root):
			discardEmulator(avds, paths, control)
		case time.Since(info.ModTime()) >= idleEmulatorShutdown && control.running(paths.name):
			control.stop(paths.name)
		}
		unlockFile(lock)
	}
	// By its .ini or its folder: a stopping emulator can write to its folder
	// after both went.
	names := map[string]bool{}
	files, _ := filepath.Glob(filepath.Join(avds, worktreeEmulatorPrefix+"*"))
	for _, file := range files {
		names[strings.TrimSuffix(strings.TrimSuffix(filepath.Base(file), ".ini"), ".avd")] = true
	}
	for name := range names {
		paths := worktreeEmulatorFilesFor(dir, strings.TrimPrefix(name, worktreeEmulatorPrefix))
		if paths.name == own {
			continue
		}
		lock, err := lockFile(paths.lock)
		if err != nil {
			continue
		}
		// Checked under the lock, which a start holds from copying the base
		// until its state file names the copy.
		if _, err := os.Stat(paths.state); os.IsNotExist(err) {
			discardEmulator(avds, paths, control)
		}
		unlockFile(lock)
	}
}

// discardEmulator stops and deletes a worktree's emulator and its files, but
// for its lock, which whoever holds it unlocks.
func discardEmulator(avds string, paths worktreeEmulatorFiles, control avdControl) {
	if control.running(paths.name) {
		control.stop(paths.name)
	}
	removeAVD(avds, paths.name)
	_ = os.Remove(paths.state)
	_ = os.Remove(paths.log)
}

// discardWorktreeEmulator deletes the worktree's emulator, stopping it first,
// unless a start holds it (errSimulatorBusy).
func discardWorktreeEmulator(root string) error {
	dir, err := emulatorStateDir()
	if err != nil {
		return err
	}
	avds, err := avdHome()
	if err != nil {
		return err
	}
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
	discardEmulator(avds, paths, sdkAVDControl)
	return nil
}

// pruneOtherWorktreeEmulators runs the upkeep for every worktree's emulator
// but root's.
func pruneOtherWorktreeEmulators(root string) {
	dir, err := emulatorStateDir()
	if err != nil {
		return
	}
	avds, err := avdHome()
	if err != nil {
		return
	}
	pruneWorktreeEmulators(dir, avds, root, sdkAVDControl)
}
