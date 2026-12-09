package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWorktreeEmulatorName(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	one, other := worktreeEmulatorPaths(dir, "/code/one"), worktreeEmulatorPaths(dir, "/code/other")
	// An AVD's name allows letters, digits, dots, dashes, and underscores.
	assert.Regexp(t, `^shisho-worktree-[0-9a-f]{12}$`, one.name)
	assert.NotEqual(t, one.name, other.name)
	// The base's own upkeep and the sweep of killed runs' emulators go by
	// this prefix, and must never take a worktree's.
	assert.False(t, strings.HasPrefix(one.name, emulatorPrefix))
	assert.False(t, emulatorCommandRE.MatchString("/sdk/emulator/qemu/darwin-aarch64/qemu-system-aarch64-headless -avd "+one.name+" -port 5602 -no-window"))
}

// A worktree's emulator starts as the base's disk, with none of what the
// base's runs left, and boots cold from its own disk every time.
func TestCloneAVD(t *testing.T) {
	t.Parallel()
	avds := t.TempDir()
	base, name := "shisho-harness-1a2b3c4d", "shisho-worktree-0123456789ab"
	baseDir := filepath.Join(avds, base+".avd")
	for path, content := range map[string]string{
		"config.ini":                  "AvdId=" + base + "\nfastboot.forceColdBoot = no\nfastboot.forceFastBoot = yes\nhw.keyboard=no\n",
		"userdata-qemu.img.qcow2":     "the disk",
		"multiinstance.lock":          "",
		"hardware-qemu.ini.lock":      "",
		"bootcompleted.ini":           "",
		"emu-launch-params.txt":       "-avd " + base,
		"read-snapshot.txt":           "harness",
		"snapshots/harness/ram.bin":   "memory",
		"tmpAdbCmds/command":          "",
		"modem_simulator/iccprofile":  "kept",
		"data/misc/emulator/settings": "kept",
	} {
		path = filepath.Join(baseDir, filepath.FromSlash(path))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	require.NoError(t, os.WriteFile(filepath.Join(avds, base+".ini"),
		[]byte("avd.ini.encoding=UTF-8\npath="+baseDir+"\npath.rel=avd/"+base+".avd\ntarget=android-36\n"), 0o600))
	// One left from an earlier clone is replaced whole.
	require.NoError(t, os.MkdirAll(filepath.Join(avds, name+".avd", "snapshots", "default_boot"), 0o755))

	require.NoError(t, cloneAVD(avds, base, name))

	cloneDir := filepath.Join(avds, name+".avd")
	assert.NoDirExists(t, cloneDir+".new")
	disk, err := os.ReadFile(filepath.Join(cloneDir, "userdata-qemu.img.qcow2"))
	require.NoError(t, err)
	assert.Equal(t, "the disk", string(disk))
	assert.FileExists(t, filepath.Join(cloneDir, "modem_simulator", "iccprofile"))
	assert.FileExists(t, filepath.Join(cloneDir, "data", "misc", "emulator", "settings"))
	for _, left := range []string{"multiinstance.lock", "hardware-qemu.ini.lock", "bootcompleted.ini", "emu-launch-params.txt", "read-snapshot.txt", "snapshots", "tmpAdbCmds"} {
		assert.NoFileExists(t, filepath.Join(cloneDir, left))
		assert.NoDirExists(t, filepath.Join(cloneDir, left))
	}
	config, err := os.ReadFile(filepath.Join(cloneDir, "config.ini"))
	require.NoError(t, err)
	assert.Contains(t, string(config), "fastboot.forceColdBoot=yes")
	assert.Contains(t, string(config), "fastboot.forceFastBoot=no")
	assert.Contains(t, string(config), "hw.keyboard=no")
	assert.NotContains(t, string(config), "forceColdBoot = no")
	assert.NotContains(t, string(config), base)

	ini, err := os.ReadFile(filepath.Join(avds, name+".ini"))
	require.NoError(t, err)
	assert.Equal(t, "avd.ini.encoding=UTF-8\npath="+cloneDir+"\npath.rel=avd/"+name+".avd\ntarget=android-36\n", string(ini))

	// The base is as it was.
	assert.FileExists(t, filepath.Join(baseDir, "snapshots", "harness", "ram.bin"))
	assert.FileExists(t, filepath.Join(baseDir, "multiinstance.lock"))
	baseConfig, err := os.ReadFile(filepath.Join(baseDir, "config.ini"))
	require.NoError(t, err)
	assert.Contains(t, string(baseConfig), "AvdId="+base)
}

// An emulator is found by its AVD's whole name, and only in a process whose
// executable is an emulator's, never a command that only mentions one.
func TestAVDProcesses(t *testing.T) {
	t.Parallel()
	emulators := emulatorPIDs(strings.Join([]string{
		"    1 /sdk/emulator/qemu/darwin-aarch64/qemu-system-aarch64-headless",
		"    2 /sdk/emulator/emulator",
		"    3 /sdk/emulator/qemu/darwin-aarch64/qemu-system-aarch64",
		"    4 /sdk/emulator/qemu/darwin-aarch64/qemu-system-aarch64",
		"    5 /usr/bin/vim",
		"    6 /sdk/emulator/emulator",
		"    7 /Volumes/SDK - Android/emulator/emulator",
		"    8 emulator",
		"    9 /bin/sh",
		"   10 /bin/bash",
		// Linux cuts a command's name to 15 characters.
		"   11 qemu-system-x86",
		"",
	}, "\n"))
	running := []process{
		{PID: 1, Command: "/sdk/emulator/qemu/darwin-aarch64/qemu-system-aarch64-headless -avd shisho-worktree-0123456789ab -no-window -gpu swiftshader_indirect"},
		{PID: 2, Command: "/sdk/emulator/emulator -avd shisho-worktree-0123456789ab"},
		{PID: 3, Command: "/sdk/emulator/qemu/darwin-aarch64/qemu-system-aarch64 -avd shisho-worktree-0123456789abcd -no-window"},
		{PID: 4, Command: "/sdk/emulator/qemu/darwin-aarch64/qemu-system-aarch64 -avd shisho-proto"},
		{PID: 5, Command: "vim -avd shisho-worktree-0123456789ab"},
		{PID: 6, Command: "/sdk/emulator/emulator -avd=shisho-worktree-0123456789ab -no-window"},
		{PID: 7, Command: "/Volumes/SDK - Android/emulator/emulator @shisho-worktree-0123456789ab -no-window"},
		{PID: 8, Command: "emulator -no-window -avd shisho-worktree-0123456789ab"},
		{PID: 9, Command: "/bin/sh -c /sdk/emulator/emulator -avd shisho-worktree-0123456789ab"},
		{PID: 10, Command: "/bin/bash /home/dev/bin/android-review /sdk/emulator/emulator @shisho-worktree-0123456789ab"},
		{PID: 11, Command: "/opt/sdk/emulator/qemu/linux-x86_64/qemu-system-x86_64 -avd shisho-worktree-0123456789ab"},
	}
	var pids []int
	for _, p := range avdProcesses(running, emulators, "shisho-worktree-0123456789ab") {
		pids = append(pids, p.PID)
	}
	assert.Equal(t, []int{1, 2, 7, 8, 11}, pids)
}

func TestEmulatorSerials(t *testing.T) {
	t.Parallel()
	out := "List of devices attached\nemulator-5554\tdevice\nemulator-5602\toffline\n192.168.2.175:38251\tdevice\nR5CW10B7TFP\tdevice\n\n"
	assert.Equal(t, []string{"emulator-5554", "emulator-5602"}, emulatorSerials(out))
}

// The upkeep deletes the emulators of worktrees that are gone, and those no
// state file names, and shuts down those left unused, but never touches the
// worktree that runs it or one a run holds.
func TestPruneWorktreeEmulators(t *testing.T) {
	t.Parallel()
	dir, avds, worktrees := t.TempDir(), t.TempDir(), t.TempDir()
	running := map[string]bool{}
	var stopped []string
	control := avdControl{
		running: func(name string) bool { return running[name] },
		stop: func(name string) error {
			stopped = append(stopped, name)
			running[name] = false
			return nil
		},
	}
	idle := time.Now().Add(-idleEmulatorShutdown - time.Minute)
	worktree := func(label string, exists, isRunning bool, lastUsed time.Time) worktreeEmulatorFiles {
		root := filepath.Join(worktrees, label)
		if exists {
			require.NoError(t, os.MkdirAll(root, 0o755))
		}
		paths := worktreeEmulatorPaths(dir, root)
		require.NoError(t, os.MkdirAll(filepath.Join(avds, paths.name+".avd"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(avds, paths.name+".ini"), nil, 0o600))
		require.NoError(t, writeStateFile(paths.state, worktreeEmulatorState{Base: "shisho-harness-1a2b3c4d", Root: root}))
		require.NoError(t, os.WriteFile(paths.log, nil, 0o600))
		require.NoError(t, os.Chtimes(paths.state, lastUsed, lastUsed))
		running[paths.name] = isRunning
		return paths
	}
	gone := worktree("gone", false, true, time.Now())
	goneHeld := worktree("gone-held", false, false, time.Now())
	idleRunning := worktree("idle-running", true, true, idle)
	idleStopped := worktree("idle-stopped", true, false, idle)
	recent := worktree("recent", true, true, time.Now())
	own := worktree("own", true, true, idle)
	orphan := worktreeEmulatorPaths(dir, filepath.Join(worktrees, "orphan"))
	require.NoError(t, os.MkdirAll(filepath.Join(avds, orphan.name+".avd"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(avds, orphan.name+".ini"), nil, 0o600))
	running[orphan.name] = true
	// What a stopping emulator writes after its AVD was deleted.
	folderOnly := worktreeEmulatorPaths(dir, filepath.Join(worktrees, "folder-only"))
	require.NoError(t, os.MkdirAll(filepath.Join(avds, folderOnly.name+".avd", "snapshots"), 0o755))
	// A copy a killed start left half made.
	staged := worktreeEmulatorPaths(dir, filepath.Join(worktrees, "staged"))
	require.NoError(t, os.MkdirAll(filepath.Join(avds, staged.name+".avd.new"), 0o755))
	// A replacement copy a killed start left beside a worktree's emulator.
	require.NoError(t, os.MkdirAll(filepath.Join(avds, idleStopped.name+".avd.new"), 0o755))
	// A state file that doesn't say whose it is might be anyone's.
	rootless := worktreeEmulatorPaths(dir, filepath.Join(worktrees, "rootless"))
	require.NoError(t, os.MkdirAll(filepath.Join(avds, rootless.name+".avd"), 0o755))
	require.NoError(t, os.WriteFile(rootless.state, []byte("{}"), 0o600))
	running[rootless.name] = true
	// Not one of the harness's own.
	other := filepath.Join(avds, worktreeEmulatorPrefix+"mine.avd")
	require.NoError(t, os.MkdirAll(other, 0o755))

	held, err := lockFile(goneHeld.lock)
	require.NoError(t, err)
	defer unlockFile(held)

	pruneWorktreeEmulators(dir, avds, filepath.Join(worktrees, "own"), control)

	assert.ElementsMatch(t, []string{gone.name, idleRunning.name, orphan.name}, stopped)
	for _, removed := range []worktreeEmulatorFiles{gone, orphan, folderOnly, staged} {
		assert.NoDirExists(t, filepath.Join(avds, removed.name+".avd"))
		assert.NoDirExists(t, filepath.Join(avds, removed.name+".avd.new"))
		assert.NoFileExists(t, filepath.Join(avds, removed.name+".ini"))
		assert.NoFileExists(t, removed.state)
		assert.NoFileExists(t, removed.log)
	}
	for _, kept := range []worktreeEmulatorFiles{goneHeld, idleRunning, idleStopped, recent, own, rootless} {
		assert.DirExists(t, filepath.Join(avds, kept.name+".avd"))
		assert.FileExists(t, kept.state)
	}
	assert.DirExists(t, other)
	assert.NoDirExists(t, filepath.Join(avds, idleStopped.name+".avd.new"))
	assert.True(t, running[recent.name])
	assert.True(t, running[own.name])
	assert.True(t, running[rootless.name])

	// A harness run in the worktree, which doesn't use its emulator, shuts
	// its own idle one down too.
	pruneWorktreeEmulators(dir, avds, "", control)
	assert.Contains(t, stopped, own.name)
	assert.DirExists(t, filepath.Join(avds, own.name+".avd"))
}

// A copy that fails leaves the emulator there was, so a full disk doesn't
// cost the QA it holds.
func TestCloneAVDKeepsTheOldOneWhenTheCopyFails(t *testing.T) {
	t.Parallel()
	avds := t.TempDir()
	name := "shisho-worktree-0123456789ab"
	disk := filepath.Join(avds, name+".avd", "userdata-qemu.img.qcow2")
	require.NoError(t, os.MkdirAll(filepath.Dir(disk), 0o755))
	require.NoError(t, os.WriteFile(disk, []byte("signed in"), 0o600))

	require.Error(t, cloneAVD(avds, "shisho-harness-missing", name))
	assert.FileExists(t, disk)
	assert.NoDirExists(t, filepath.Join(avds, name+".avd.new"))
}

func TestNeedsClone(t *testing.T) {
	t.Parallel()
	base := "shisho-harness-new"
	current := worktreeEmulatorState{Base: base, Root: "/code/one"}
	older := worktreeEmulatorState{Base: "shisho-harness-old", Root: "/code/one"}
	assert.True(t, needsClone(worktreeEmulatorState{}, base, false, false), "the first time")
	assert.False(t, needsClone(current, base, false, true), "made from this base")
	assert.True(t, needsClone(current, base, false, false), "its files are gone")
	assert.True(t, needsClone(older, base, false, true), "made from a base since replaced")
	// Never under a running emulator, which QA may be using.
	assert.False(t, needsClone(older, base, true, true))
	assert.False(t, needsClone(worktreeEmulatorState{}, base, true, false))
}

func TestHarnessAVD(t *testing.T) {
	t.Parallel()
	assert.True(t, harnessAVD("shisho-harness-1a2b3c4d"))
	assert.True(t, harnessAVD("shisho-worktree-0123456789ab"))
	assert.False(t, harnessAVD("Pixel_9"))
	assert.False(t, harnessAVD("shisho-proto"))
}

// fakeEmulators stands in for the SDK in readyWorktreeEmulator's tests.
type fakeEmulators struct {
	running              bool
	failStarts, failWait int
	failClone, cancel    bool
	clones, starts       int
	stops                int
	cancelRun            context.CancelFunc
}

func (f *fakeEmulators) control() avdControl {
	return avdControl{
		running: func(string) bool { return f.running },
		stop: func(string) error {
			f.stops++
			f.running = false
			return nil
		},
		clone: func(context.Context, string, string) error {
			if f.failClone {
				return errors.New("copy the base emulator: no space left on device")
			}
			f.clones++
			return nil
		},
		start: func(context.Context, string, string) (string, error) {
			f.starts++
			if f.starts <= f.failStarts {
				if f.cancel {
					f.cancelRun()
				}
				return "", errors.New("the emulator stopped")
			}
			f.running = true
			return "emulator-5554", nil
		},
		wait: func(context.Context, string) (string, error) {
			if f.failWait > 0 {
				f.failWait--
				return "", errors.New("wait for the emulator to boot")
			}
			return "emulator-5554", nil
		},
	}
}

func TestReadyWorktreeEmulator(t *testing.T) {
	t.Parallel()
	ready := func(t *testing.T, f *fakeEmulators, state *worktreeEmulatorState, made bool) (worktreeEmulatorFiles, string, error) {
		t.Helper()
		dir, avds := t.TempDir(), t.TempDir()
		paths := worktreeEmulatorPaths(dir, "/code/one")
		if made {
			require.NoError(t, os.MkdirAll(filepath.Join(avds, paths.name+".avd"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(avds, paths.name+".avd", "config.ini"), nil, 0o600))
			require.NoError(t, os.WriteFile(filepath.Join(avds, paths.name+".ini"), nil, 0o600))
		}
		if state != nil {
			require.NoError(t, writeStateFile(paths.state, *state))
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		f.cancelRun = cancel
		serial, err := readyWorktreeEmulator(ctx, avds, paths, "/code/one", "shisho-harness-new", f.control())
		return paths, serial, err
	}

	t.Run("the first time it copies the base and starts it", func(t *testing.T) {
		t.Parallel()
		f := &fakeEmulators{}
		paths, serial, err := ready(t, f, nil, false)
		require.NoError(t, err)
		assert.Equal(t, "emulator-5554", serial)
		assert.Equal(t, 1, f.clones)
		assert.Equal(t, 1, f.starts)
		assert.Equal(t, worktreeEmulatorState{Base: "shisho-harness-new", Root: "/code/one"}, readStateFile[worktreeEmulatorState](paths.state))
	})

	t.Run("a running one is kept, even from a replaced base", func(t *testing.T) {
		t.Parallel()
		f := &fakeEmulators{running: true}
		paths, serial, err := ready(t, f, &worktreeEmulatorState{Base: "shisho-harness-old", Root: "/code/one"}, true)
		require.NoError(t, err)
		assert.Equal(t, "emulator-5554", serial)
		assert.Zero(t, f.clones)
		assert.Zero(t, f.starts)
		assert.Equal(t, "shisho-harness-old", readStateFile[worktreeEmulatorState](paths.state).Base)
	})

	t.Run("one that fails to start is replaced once", func(t *testing.T) {
		t.Parallel()
		f := &fakeEmulators{failStarts: 1}
		_, serial, err := ready(t, f, &worktreeEmulatorState{Base: "shisho-harness-new", Root: "/code/one"}, true)
		require.NoError(t, err)
		assert.Equal(t, "emulator-5554", serial)
		assert.Equal(t, 1, f.clones)
		assert.Equal(t, 2, f.starts)
	})

	t.Run("a running one that never boots starts again on its own disk", func(t *testing.T) {
		t.Parallel()
		f := &fakeEmulators{running: true, failWait: 1}
		_, serial, err := ready(t, f, &worktreeEmulatorState{Base: "shisho-harness-new", Root: "/code/one"}, true)
		require.NoError(t, err)
		assert.Equal(t, "emulator-5554", serial)
		assert.Equal(t, 1, f.stops)
		assert.Zero(t, f.clones)
		assert.Equal(t, 1, f.starts)
	})

	t.Run("and is replaced when it then fails to start", func(t *testing.T) {
		t.Parallel()
		f := &fakeEmulators{running: true, failWait: 1, failStarts: 1}
		_, serial, err := ready(t, f, &worktreeEmulatorState{Base: "shisho-harness-new", Root: "/code/one"}, true)
		require.NoError(t, err)
		assert.Equal(t, "emulator-5554", serial)
		assert.Equal(t, 1, f.stops)
		assert.Equal(t, 1, f.clones)
		assert.Equal(t, 2, f.starts)
	})

	t.Run("a copy that fails isn't retried", func(t *testing.T) {
		t.Parallel()
		f := &fakeEmulators{failClone: true}
		_, _, err := ready(t, f, nil, false)
		require.ErrorContains(t, err, "no space left")
		assert.Zero(t, f.starts)
	})

	t.Run("a canceled start isn't replaced", func(t *testing.T) {
		t.Parallel()
		f := &fakeEmulators{failStarts: 1, cancel: true}
		_, _, err := ready(t, f, &worktreeEmulatorState{Base: "shisho-harness-new", Root: "/code/one"}, true)
		require.Error(t, err)
		assert.Zero(t, f.clones)
		assert.Equal(t, 1, f.starts)
	})

	t.Run("it gives up after the replacement fails too", func(t *testing.T) {
		t.Parallel()
		f := &fakeEmulators{failStarts: 2}
		_, _, err := ready(t, f, nil, false)
		require.ErrorContains(t, err, "the emulator stopped")
		assert.Equal(t, 2, f.starts)
	})
}

func TestDiscardWorktreeEmulator(t *testing.T) {
	t.Parallel()
	dir, avds := t.TempDir(), t.TempDir()
	running := true
	stops := 0
	control := avdControl{
		running: func(string) bool { return running },
		stop: func(string) error {
			stops++
			running = false
			return nil
		},
	}
	require.NoError(t, discardWorktreeEmulatorIn(dir, avds, "/code/never-ran", control), "nothing to discard")
	assert.Zero(t, stops)

	paths := worktreeEmulatorPaths(dir, "/code/one")
	require.NoError(t, os.MkdirAll(filepath.Join(avds, paths.name+".avd"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(avds, paths.name+".avd", "config.ini"), nil, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(avds, paths.name+".ini"), nil, 0o600))
	require.NoError(t, writeStateFile(paths.state, worktreeEmulatorState{Base: "shisho-harness-new", Root: "/code/one"}))
	require.NoError(t, os.WriteFile(paths.log, nil, 0o600))

	held, err := lockFile(paths.lock)
	require.NoError(t, err)
	require.ErrorIs(t, discardWorktreeEmulatorIn(dir, avds, "/code/one", control), errBusy)
	assert.Zero(t, stops)
	unlockFile(held)

	require.NoError(t, discardWorktreeEmulatorIn(dir, avds, "/code/one", control))
	assert.Equal(t, 1, stops)
	assert.NoDirExists(t, filepath.Join(avds, paths.name+".avd"))
	assert.NoFileExists(t, filepath.Join(avds, paths.name+".ini"))
	assert.NoFileExists(t, paths.state)
	assert.NoFileExists(t, paths.log)
}
