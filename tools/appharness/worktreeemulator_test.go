package main

import (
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

// An emulator is found by its AVD's whole name, never another's that starts
// the same.
func TestAVDProcesses(t *testing.T) {
	t.Parallel()
	running := []process{
		{PID: 1, Command: "/sdk/emulator/qemu/darwin-aarch64/qemu-system-aarch64-headless -avd shisho-worktree-0123456789ab -no-window -gpu swiftshader_indirect"},
		{PID: 2, Command: "/sdk/emulator/emulator -avd shisho-worktree-0123456789ab"},
		{PID: 3, Command: "/sdk/emulator/qemu/darwin-aarch64/qemu-system-aarch64 -avd shisho-worktree-0123456789abcd -no-window"},
		{PID: 4, Command: "/sdk/emulator/qemu/darwin-aarch64/qemu-system-aarch64 -avd shisho-proto"},
		{PID: 5, Command: "vim -avd shisho-worktree-0123456789ab"},
		{PID: 6, Command: "/sdk/emulator/emulator -avd=shisho-worktree-0123456789ab -no-window"},
	}
	var pids []int
	for _, p := range avdProcesses(running, "shisho-worktree-0123456789ab") {
		pids = append(pids, p.PID)
	}
	assert.Equal(t, []int{1, 2}, pids)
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
		stop: func(name string) {
			stopped = append(stopped, name)
			running[name] = false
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
		require.NoError(t, writeEmulatorState(paths.state, worktreeEmulatorState{Base: "shisho-harness-1a2b3c4d", Root: root}))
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

	held, err := lockFile(goneHeld.lock)
	require.NoError(t, err)
	defer unlockFile(held)

	pruneWorktreeEmulators(dir, avds, filepath.Join(worktrees, "own"), control)

	assert.ElementsMatch(t, []string{gone.name, idleRunning.name, orphan.name}, stopped)
	for _, removed := range []worktreeEmulatorFiles{gone, orphan, folderOnly} {
		assert.NoDirExists(t, filepath.Join(avds, removed.name+".avd"))
		assert.NoFileExists(t, filepath.Join(avds, removed.name+".ini"))
		assert.NoFileExists(t, removed.state)
		assert.NoFileExists(t, removed.log)
	}
	for _, kept := range []worktreeEmulatorFiles{goneHeld, idleRunning, idleStopped, recent, own} {
		assert.DirExists(t, filepath.Join(avds, kept.name+".avd"))
		assert.FileExists(t, kept.state)
	}
	assert.True(t, running[recent.name])
	assert.True(t, running[own.name])
}
