package main

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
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
// CoreSimulator leaves for it.
func deleteSimulator(ctx context.Context, udid string) error {
	if _, err := simctl(ctx, "delete", udid); err != nil {
		return err
	}
	removeLeftoversOf(simulatorLeftoverDirs(), udid)
	return nil
}

// removeLeftoversOf removes the folders in dirs of the simulator udid,
// which callers have deleted.
func removeLeftoversOf(dirs []simulatorLeftoverDir, udid string) {
	if !simulatorUDIDRE.MatchString(udid) {
		return
	}
	for _, d := range dirs {
		_ = os.RemoveAll(filepath.Join(d.dir, d.prefix+udid))
	}
}

// otherDeviceSets returns the device sets besides the default one whose
// simulators get the same folders: Xcode Previews', and the clones Xcode
// makes for parallel testing. `simctl list devices` alone doesn't show them.
func otherDeviceSets() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	developer := filepath.Join(home, "Library", "Developer")
	return []string{
		filepath.Join(developer, "Xcode", "UserData", "Previews", "Simulator Devices"),
		filepath.Join(developer, "XCTestDevices"),
	}
}

// listEveryDevice returns the simulators of the default device set and of
// each of sets that exists, by UDID, failing when any listing fails.
func listEveryDevice(sets []string, list func(set string) (map[string]simctlDevice, error)) (map[string]simctlDevice, error) {
	all, err := list("")
	if err != nil {
		return nil, err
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
