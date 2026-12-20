package main

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"
)

// simulatorLeftoverDir is a folder where CoreSimulator makes a folder for
// each simulator, named prefix followed by its UDID, and leaves it when the
// simulator is deleted. The harness makes and deletes simulators all the
// time, so these pile up by the hundreds without a sweep.
type simulatorLeftoverDir struct {
	dir    string
	prefix string
}

var simulatorUDIDRE = regexp.MustCompile(`^[0-9A-F]{8}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{12}$`)

// simulatorLeftoverDirs returns the folders deleted simulators leave
// folders in: the simulator's temp folder, holding its launchd log, and its
// logs folder.
func simulatorLeftoverDirs() []simulatorLeftoverDir {
	dirs := []simulatorLeftoverDir{{dir: "/private/var/tmp", prefix: "com.apple.CoreSimulator.SimDevice."}}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, simulatorLeftoverDir{dir: filepath.Join(home, "Library", "Logs", "CoreSimulator")})
	}
	return dirs
}

// deleteSimulator deletes a simulator and, once it's gone, the folders
// CoreSimulator leaves for it. It's for a simulator that isn't booted;
// removeSimulator shuts one down first.
func deleteSimulator(ctx context.Context, udid string) {
	if _, err := simctl(ctx, "delete", udid); err == nil {
		removeLeftoversOf(simulatorLeftoverDirs(), udid)
	}
}

// removeLeftoversOf removes the folders in dirs of the simulator udid,
// which callers have deleted.
func removeLeftoversOf(dirs []simulatorLeftoverDir, udid string) {
	if !simulatorUDIDRE.MatchString(udid) {
		return
	}
	for _, d := range dirs {
		path := filepath.Join(d.dir, d.prefix+udid)
		if info, err := os.Lstat(path); err == nil && info.IsDir() {
			_ = os.RemoveAll(path)
		}
	}
}

// otherDeviceSets returns the device sets besides the default one whose
// simulators get the same folders: Xcode Previews', the clones Xcode makes
// for parallel testing, and Playgrounds'. `simctl list devices` alone
// doesn't show them.
func otherDeviceSets() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	developer := filepath.Join(home, "Library", "Developer")
	return []string{
		filepath.Join(developer, "Xcode", "UserData", "Previews", "Simulator Devices"),
		filepath.Join(developer, "XCTestDevices"),
		filepath.Join(developer, "XCPGDevices"),
	}
}

// listEveryDevice returns the simulators of the default device set and of
// each of sets that exists, by UDID, failing when any listing fails. A
// listing that decodes but isn't whole also fails, since it would make
// every folder look orphaned: a default set with no simulators (the harness
// always keeps a base there, so simctl is broken) or a UDID that isn't one.
func listEveryDevice(sets []string, list func(set string) (map[string]simctlDevice, error)) (map[string]simctlDevice, error) {
	all, err := list("")
	if err != nil {
		return nil, err
	}
	// Checked before the other sets join it, which can't vouch for it.
	if len(all) == 0 {
		return nil, errors.New("simctl listed no simulators")
	}
	for _, set := range sets {
		// simctl fails on a set that was never made, which has no simulators.
		if _, err := os.Stat(set); os.IsNotExist(err) {
			continue
		}
		devices, err := list(set)
		if err != nil {
			return nil, err
		}
		maps.Copy(all, devices)
	}
	for udid := range all {
		if !simulatorUDIDRE.MatchString(udid) {
			return nil, errors.Errorf("simctl listed a simulator with UDID %q", udid)
		}
	}
	return all, nil
}

// removeDeletedSimulatorLeftovers removes the folders left by simulators
// that no longer exist, saying how many it removed (`mise cleanup`).
func removeDeletedSimulatorLeftovers(ctx context.Context) {
	removed := sweepSimulatorLeftovers(simulatorLeftoverDirs(), func() (map[string]simctlDevice, error) {
		return listEveryDevice(otherDeviceSets(), func(set string) (map[string]simctlDevice, error) {
			listing, cancel := context.WithTimeout(ctx, time.Minute)
			defer cancel()
			return listDevicesIn(listing, set)
		})
	})
	if removed > 0 {
		fmt.Fprintf(os.Stderr, "appharness: removed %d folders left by deleted simulators\n", removed)
	}
}

// sweepSimulatorLeftovers removes the folders in dirs whose simulator isn't
// among the devices list returns, in any set, runtime, or state, and returns
// how many it removed. When list fails it removes nothing, since no
// simulator is then known to be gone.
//
// The folders are read before the devices are listed: a simulator made in
// between isn't among the folders read, and one made before is listed, so a
// simulator that exists never loses its folders.
func sweepSimulatorLeftovers(dirs []simulatorLeftoverDir, list func() (map[string]simctlDevice, error)) int {
	type leftover struct{ path, udid string }
	var found []leftover
	for _, d := range dirs {
		entries, err := os.ReadDir(d.dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			udid, ok := strings.CutPrefix(entry.Name(), d.prefix)
			if ok && entry.IsDir() && simulatorUDIDRE.MatchString(udid) {
				found = append(found, leftover{filepath.Join(d.dir, entry.Name()), udid})
			}
		}
	}
	if len(found) == 0 {
		return 0
	}
	devices, err := list()
	if err != nil {
		return 0
	}
	removed := 0
	for _, l := range found {
		if _, exists := devices[l.udid]; exists {
			continue
		}
		if os.RemoveAll(l.path) == nil {
			removed++
		}
	}
	return removed
}

// simulatorLaunchdDirPrefix starts the name of the folders a booted
// simulator's launchd_sim makes in /private/var/tmp, one per socket in
// simulatorLaunchdSockets, under a random suffix. Nothing removes them when
// the simulator shuts down, and every boot makes new ones.
const simulatorLaunchdDirPrefix = "com.apple.launchd."

var simulatorLaunchdSockets = map[string]bool{
	"com.apple.testmanagerd.unix-domain.socket":    true,
	"com.apple.testmanagerd.remote-automation.uds": true,
	"com.apple.webinspectord_sim.socket":           true,
}

// launchdDirGrace is how long a new folder is left alone, so a simulator
// that's still booting has its sockets open before it's judged.
const launchdDirGrace = 10 * time.Minute

// removeDeadSimulatorLaunchdDirs removes the socket folders of simulators
// that are no longer running, saying how many it removed (`mise cleanup`).
func removeDeadSimulatorLaunchdDirs(ctx context.Context) {
	held := func() (map[string]bool, error) {
		listing, cancel := context.WithTimeout(ctx, time.Minute)
		defer cancel()
		return heldSimulatorSockets(listing)
	}
	if removed := sweepSimulatorLaunchdDirs("/private/var/tmp", time.Now(), held); removed > 0 {
		fmt.Fprintf(os.Stderr, "appharness: removed %d socket folders left by simulators that stopped\n", removed)
	}
}

// sweepSimulatorLaunchdDirs removes the folders in tmp that hold only a
// simulator's launchd sockets, none of which a running simulator holds, and
// returns how many it removed. Their names carry no UDID, so whether one is
// in use is told by its sockets. When held fails it removes nothing.
//
// The folders are read before the held sockets are listed: a simulator
// that boots in between makes folders that weren't read, and one that
// booted before holds its sockets when they're listed.
func sweepSimulatorLaunchdDirs(tmp string, now time.Time, held func() (map[string]bool, error)) int {
	entries, err := os.ReadDir(tmp)
	if err != nil {
		return 0
	}
	sockets := map[string][]string{}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), simulatorLaunchdDirPrefix) || !entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil || now.Sub(info.ModTime()) < launchdDirGrace {
			continue
		}
		dir := filepath.Join(tmp, entry.Name())
		contents, err := os.ReadDir(dir)
		if err != nil || len(contents) == 0 {
			continue
		}
		var paths []string
		for _, c := range contents {
			if !simulatorLaunchdSockets[c.Name()] || c.Type()&fs.ModeSocket == 0 {
				paths = nil
				break
			}
			paths = append(paths, filepath.Join(dir, c.Name()))
		}
		if paths != nil {
			sockets[dir] = paths
		}
	}
	if len(sockets) == 0 {
		return 0
	}
	inUse, err := held()
	if err != nil {
		return 0
	}
	removed := 0
	for dir, paths := range sockets {
		if slices.ContainsFunc(paths, func(p string) bool { return inUse[p] }) {
			continue
		}
		// Only the sockets judged, then the folder only if that empties it.
		for _, p := range paths {
			_ = os.Remove(p)
		}
		if os.Remove(dir) == nil {
			removed++
		}
	}
	return removed
}

// heldSimulatorSockets returns the paths of the Unix sockets this user's
// running simulators (their launchd_sim processes) hold open.
func heldSimulatorSockets(ctx context.Context) (map[string]bool, error) {
	out, err := exec.CommandContext(ctx, "pgrep", "-x", "-U", strconv.Itoa(os.Getuid()), "launchd_sim").Output() //nolint:gosec // This user's id.
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return map[string]bool{}, nil // No simulator is running.
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	pids := strings.Fields(string(out))
	// lsof exits 1 when it finds nothing for one of the processes, which
	// can be one that exited since, and also on errors partway, so its exit
	// status says little: parseHeldSockets checks it covered every one.
	out, _ = exec.CommandContext(ctx, "lsof", "-a", "-U", "-p", strings.Join(pids, ","), "-F", "pn").Output() //nolint:gosec // pgrep's pids.
	return parseHeldSockets(string(out), pids)
}

// parseHeldSockets reads the socket paths from `lsof -F pn` output for
// pids. Every running simulator holds at least one of
// simulatorLaunchdSockets, so it fails when one of pids holds none: lsof
// stopped early, or the process exited and its sockets can't be told apart.
func parseHeldSockets(out string, pids []string) (map[string]bool, error) {
	held := map[string]bool{}
	covered := map[string]bool{}
	pid := ""
	for line := range strings.Lines(out) {
		line = strings.TrimRight(line, "\n")
		if p, ok := strings.CutPrefix(line, "p"); ok {
			pid = p
			continue
		}
		path, ok := strings.CutPrefix(line, "n")
		if !ok || !strings.HasPrefix(path, "/") {
			continue
		}
		// lsof can name /private/var by its /var link.
		if rest, ok := strings.CutPrefix(path, "/var/"); ok {
			path = "/private/var/" + rest
		}
		held[path] = true
		if simulatorLaunchdSockets[filepath.Base(path)] {
			covered[pid] = true
		}
	}
	for _, p := range pids {
		if !covered[p] {
			return nil, errors.Errorf("lsof listed none of simulator process %s's sockets", p)
		}
	}
	return held, nil
}
