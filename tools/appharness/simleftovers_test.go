package main

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	goneUDID  = "11111111-2222-4333-8444-555555555555"
	aliveUDID = "AAAAAAAA-BBBB-4CCC-8DDD-EEEEEEEEEEEE"
)

// leftoverDirsIn makes the folders CoreSimulator leaves per simulator under
// a temp folder, as /private/var/tmp and ~/Library/Logs/CoreSimulator hold
// them.
func leftoverDirsIn(t *testing.T) []simulatorLeftoverDir {
	t.Helper()
	root := t.TempDir()
	dirs := []simulatorLeftoverDir{
		{dir: filepath.Join(root, "var-tmp"), prefix: "com.apple.CoreSimulator.SimDevice."},
		{dir: filepath.Join(root, "Logs-CoreSimulator")},
	}
	for _, d := range dirs {
		require.NoError(t, os.MkdirAll(d.dir, 0o755))
	}
	return dirs
}

func makeLeftover(t *testing.T, d simulatorLeftoverDir, udid string) string {
	t.Helper()
	path := filepath.Join(d.dir, d.prefix+udid)
	require.NoError(t, os.MkdirAll(path, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(path, "launchd.log"), []byte("log"), 0o600))
	return path
}

func devicesOf(udids ...string) func() (map[string]simctlDevice, error) {
	return func() (map[string]simctlDevice, error) {
		devices := map[string]simctlDevice{}
		for _, udid := range udids {
			devices[udid] = simctlDevice{UDID: udid, State: "Shutdown"}
		}
		return devices, nil
	}
}

func TestSweepSimulatorLeftoversRemovesOnlyThoseOfDeletedSimulators(t *testing.T) {
	t.Parallel()
	dirs := leftoverDirsIn(t)
	var gone, alive []string
	for _, d := range dirs {
		gone = append(gone, makeLeftover(t, d, goneUDID))
		alive = append(alive, makeLeftover(t, d, aliveUDID))
	}

	removed := sweepSimulatorLeftovers(dirs, devicesOf(aliveUDID))

	assert.Equal(t, 2, removed)
	for _, path := range gone {
		assert.NoDirExists(t, path)
	}
	for _, path := range alive {
		assert.DirExists(t, path)
	}
}

func TestSweepSimulatorLeftoversRemovesNothingWhenListingFails(t *testing.T) {
	t.Parallel()
	dirs := leftoverDirsIn(t)
	path := makeLeftover(t, dirs[0], goneUDID)

	removed := sweepSimulatorLeftovers(dirs, func() (map[string]simctlDevice, error) {
		return nil, errors.New("simctl failed")
	})

	assert.Zero(t, removed)
	assert.DirExists(t, path)
}

func TestSweepSimulatorLeftoversKeepsWhatIsNotASimulatorFolder(t *testing.T) {
	t.Parallel()
	dirs := leftoverDirsIn(t)
	var kept []string
	for _, name := range []string{
		"com.apple.CoreSimulator.SimDevice.not-a-udid",
		"com.apple.launchd.zzWYOavbSG",
		goneUDID, // A UDID without the prefix this folder's simulators have.
	} {
		path := filepath.Join(dirs[0].dir, name)
		require.NoError(t, os.MkdirAll(path, 0o755))
		kept = append(kept, path)
	}
	log := filepath.Join(dirs[1].dir, "CoreSimulator.log")
	require.NoError(t, os.WriteFile(log, []byte("log"), 0o600))
	// A file named like a UDID, which CoreSimulator never leaves.
	file := filepath.Join(dirs[1].dir, goneUDID)
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))

	removed := sweepSimulatorLeftovers(dirs, devicesOf())

	assert.Zero(t, removed)
	for _, path := range kept {
		assert.DirExists(t, path)
	}
	assert.FileExists(t, log)
	assert.FileExists(t, file)
}

// A simulator made after the folders were read can't be swept, since its
// folders weren't among them; one made before is in the listing.
func TestSweepSimulatorLeftoversReadsFoldersBeforeListing(t *testing.T) {
	t.Parallel()
	dirs := leftoverDirsIn(t)
	before := makeLeftover(t, dirs[0], aliveUDID)
	var made string
	list := func() (map[string]simctlDevice, error) {
		made = makeLeftover(t, dirs[0], goneUDID)
		return devicesOf(aliveUDID)()
	}

	removed := sweepSimulatorLeftovers(dirs, list)

	assert.Zero(t, removed)
	assert.DirExists(t, before)
	assert.DirExists(t, made)
}

func TestRemoveLeftoversOfRemovesThatSimulatorsFolders(t *testing.T) {
	t.Parallel()
	dirs := leftoverDirsIn(t)
	var gone, alive []string
	for _, d := range dirs {
		gone = append(gone, makeLeftover(t, d, goneUDID))
		alive = append(alive, makeLeftover(t, d, aliveUDID))
	}

	removeLeftoversOf(dirs, goneUDID)

	for _, path := range gone {
		assert.NoDirExists(t, path)
	}
	for _, path := range alive {
		assert.DirExists(t, path)
	}
}

func TestRemoveLeftoversOfIgnoresWhatIsNotAUDID(t *testing.T) {
	t.Parallel()
	dirs := leftoverDirsIn(t)
	// Where "../keep" lands from the logs folder, whose prefix is empty.
	sibling := filepath.Join(filepath.Dir(dirs[1].dir), "keep")
	require.NoError(t, os.MkdirAll(sibling, 0o755))

	removeLeftoversOf(dirs, "")
	removeLeftoversOf(dirs, "../keep")

	assert.DirExists(t, dirs[1].dir)
	assert.DirExists(t, sibling)
}

func TestListEveryDeviceIncludesTheOtherSetsThatExist(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	previews := filepath.Join(root, "Previews")
	clones := filepath.Join(root, "XCTestDevices")
	missing := filepath.Join(root, "missing")
	require.NoError(t, os.MkdirAll(previews, 0o755))
	require.NoError(t, os.MkdirAll(clones, 0o755))
	bySet := map[string]string{"": aliveUDID, previews: goneUDID, clones: "CCCCCCCC-DDDD-4EEE-8FFF-000000000000"}
	var listed []string
	list := func(set string) (map[string]simctlDevice, error) {
		listed = append(listed, set)
		return devicesOf(bySet[set])()
	}

	devices, err := listEveryDevice([]string{previews, clones, missing}, list)

	require.NoError(t, err)
	assert.Len(t, devices, 3)
	for _, udid := range bySet {
		assert.Contains(t, devices, udid)
	}
	assert.Equal(t, []string{"", previews, clones}, listed)
}

func TestListEveryDeviceFailsWhenAnySetFails(t *testing.T) {
	t.Parallel()
	set := t.TempDir()
	list := func(s string) (map[string]simctlDevice, error) {
		if s == set {
			return nil, errors.New("simctl failed")
		}
		return devicesOf(aliveUDID)()
	}

	_, err := listEveryDevice([]string{set}, list)

	assert.Error(t, err)
}

func TestRemoveLeftoversOfKeepsWhatIsNotAFolder(t *testing.T) {
	t.Parallel()
	dirs := leftoverDirsIn(t)
	file := filepath.Join(dirs[0].dir, dirs[0].prefix+goneUDID)
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o600))
	target := t.TempDir()
	link := filepath.Join(dirs[1].dir, goneUDID)
	require.NoError(t, os.Symlink(target, link))

	removeLeftoversOf(dirs, goneUDID)

	assert.FileExists(t, file)
	_, err := os.Lstat(link)
	assert.NoError(t, err)
}

func TestListEveryDeviceFailsWithNoSimulatorsListed(t *testing.T) {
	t.Parallel()

	_, err := listEveryDevice(nil, func(string) (map[string]simctlDevice, error) {
		return devicesOf()()
	})

	assert.Error(t, err)
}

// An empty default set means simctl is broken, even when another set has
// simulators: the harness always keeps a base there.
func TestListEveryDeviceFailsWhenTheDefaultSetIsEmpty(t *testing.T) {
	t.Parallel()
	previews := t.TempDir()

	_, err := listEveryDevice([]string{previews}, func(set string) (map[string]simctlDevice, error) {
		if set == previews {
			return devicesOf(aliveUDID)()
		}
		return devicesOf()()
	})

	assert.Error(t, err)
}

func TestListEveryDeviceFailsOnAUDIDThatIsNotOne(t *testing.T) {
	t.Parallel()
	for _, udid := range []string{"", "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee", "not-a-udid"} {
		_, err := listEveryDevice(nil, func(string) (map[string]simctlDevice, error) {
			return devicesOf(aliveUDID, udid)()
		})

		assert.Error(t, err, udid)
	}
}

// shortTempDir returns a temp folder short enough to bind Unix sockets in,
// whose paths are limited to 104 bytes on macOS. t.TempDir's are longer.
func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "sl")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// launchdDirIn makes a socket folder of a booted simulator's launchd_sim in
// tmp, holding a Unix socket for each name, and returns their paths.
func launchdDirIn(t *testing.T, tmp, suffix string, age time.Duration, names ...string) (string, []string) {
	t.Helper()
	dir := filepath.Join(tmp, simulatorLaunchdDirPrefix+suffix)
	require.NoError(t, os.MkdirAll(dir, 0o700))
	var paths []string
	for _, name := range names {
		path := filepath.Join(dir, name)
		listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
		require.NoError(t, err)
		listener.SetUnlinkOnClose(false)
		require.NoError(t, listener.Close())
		paths = append(paths, path)
	}
	agedDir(t, dir, age)
	return dir, paths
}

func agedDir(t *testing.T, dir string, age time.Duration) {
	t.Helper()
	when := time.Now().Add(-age)
	require.NoError(t, os.Chtimes(dir, when, when))
}

func heldOf(paths ...string) func() (map[string]bool, error) {
	return func() (map[string]bool, error) {
		held := map[string]bool{}
		for _, p := range paths {
			held[p] = true
		}
		return held, nil
	}
}

func TestSweepSimulatorLaunchdDirsRemovesOnlyThoseNoSimulatorHolds(t *testing.T) {
	t.Parallel()
	tmp := shortTempDir(t)
	dead, _ := launchdDirIn(t, tmp, "dead", time.Hour, "com.apple.testmanagerd.unix-domain.socket")
	live, sockets := launchdDirIn(t, tmp, "live", time.Hour, "com.apple.webinspectord_sim.socket")

	removed := sweepSimulatorLaunchdDirs(tmp, time.Now(), heldOf(sockets...))

	assert.Equal(t, 1, removed)
	assert.NoDirExists(t, dead)
	assert.DirExists(t, live)
}

func TestSweepSimulatorLaunchdDirsKeepsNewFolders(t *testing.T) {
	t.Parallel()
	tmp := shortTempDir(t)
	booting, _ := launchdDirIn(t, tmp, "booting", time.Minute, "com.apple.testmanagerd.remote-automation.uds")

	removed := sweepSimulatorLaunchdDirs(tmp, time.Now(), heldOf())

	assert.Zero(t, removed)
	assert.DirExists(t, booting)
}

func TestSweepSimulatorLaunchdDirsKeepsFoldersThatAreNotASimulators(t *testing.T) {
	t.Parallel()
	tmp := shortTempDir(t)
	host, _ := launchdDirIn(t, tmp, "host", time.Hour, "Listeners")
	mixed, _ := launchdDirIn(t, tmp, "mixed", time.Hour, "com.apple.webinspectord_sim.socket", "other")
	empty, _ := launchdDirIn(t, tmp, "empty", time.Hour)
	// A file named like a simulator's socket that isn't a socket.
	file, _ := launchdDirIn(t, tmp, "file", time.Hour)
	require.NoError(t, os.WriteFile(filepath.Join(file, "com.apple.webinspectord_sim.socket"), []byte("x"), 0o600))
	agedDir(t, file, time.Hour)
	other := filepath.Join(tmp, "com.apple.CoreSimulator.SimDevice."+goneUDID)
	require.NoError(t, os.MkdirAll(other, 0o700))

	removed := sweepSimulatorLaunchdDirs(tmp, time.Now(), heldOf())

	assert.Zero(t, removed)
	for _, dir := range []string{host, mixed, empty, file, other} {
		assert.DirExists(t, dir)
	}
}

func TestSweepSimulatorLaunchdDirsRemovesNothingWhenHeldSocketsFail(t *testing.T) {
	t.Parallel()
	tmp := shortTempDir(t)
	dead, _ := launchdDirIn(t, tmp, "dead", time.Hour, "com.apple.testmanagerd.unix-domain.socket")

	removed := sweepSimulatorLaunchdDirs(tmp, time.Now(), func() (map[string]bool, error) {
		return nil, errors.New("lsof failed")
	})

	assert.Zero(t, removed)
	assert.DirExists(t, dead)
}

func TestParseHeldSocketsReadsThePaths(t *testing.T) {
	t.Parallel()
	out := "p92286\nf5\nn/private/var/tmp/com.apple.launchd.A/com.apple.webinspectord_sim.socket\nf6\nn->0x1234\np99423\nf7\nn/var/tmp/com.apple.launchd.B/com.apple.testmanagerd.unix-domain.socket\n"

	held, err := parseHeldSockets(out, []string{"92286", "99423"})

	require.NoError(t, err)
	assert.Equal(t, map[string]bool{
		"/private/var/tmp/com.apple.launchd.A/com.apple.webinspectord_sim.socket":        true,
		"/private/var/tmp/com.apple.launchd.B/com.apple.testmanagerd.unix-domain.socket": true,
	}, held)
}

// Every running simulator holds its sockets, so one listed without them
// means lsof didn't get to it.
func TestParseHeldSocketsFailsWhenASimulatorHasNone(t *testing.T) {
	t.Parallel()
	both := []string{"92286", "99423"}
	for name, c := range map[string]struct {
		out  string
		pids []string
	}{
		"no paths":    {"p92286\nf6\nn->0x1234\n", both[:1]},
		"other paths": {"p92286\nf6\nn/private/var/tmp/com.apple.CoreSimulator.SimDevice.X/syslogsock\n", both[:1]},
		"one missing": {"p92286\nf5\nn/private/var/tmp/com.apple.launchd.A/com.apple.webinspectord_sim.socket\n", both},
	} {
		_, err := parseHeldSockets(c.out, c.pids)

		assert.Error(t, err, name)
	}
}
