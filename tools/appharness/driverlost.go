package main

import (
	"bytes"
	"encoding/xml"
	stderrors "errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/pkg/errors"
)

// driverLostException starts the failure Maestro reports for a flow it lost
// its driver on the simulator during. Once XCTest times out a request to the
// driver, Maestro never reconnects to the one XCTest starts again: the flow
// it was in, and every flow after it in the run, fail at once with this.
const driverLostException = "maestro.DeviceUnreachableException"

// screenshotTimeoutMessage is how XCTest says, in the driver's log, that it
// timed out taking a screenshot. On GitHub's runners a stalled simulator
// does this and takes the driver down with it. A screenshot never waits on
// the app, so it's the sign the simulator, not the app, lost the driver: a
// hung app would time out a view hierarchy request instead.
const screenshotTimeoutMessage = "Failed to get screenshot: Timed out while requesting screenshot"

// driverLostNote is the file in a run's folder that says which flows ran
// again because Maestro lost its driver, when any did. CI turns it into a
// warning on the run (.github/workflows/ios.yml says why the harness can't).
const driverLostNote = "driver-lost.txt"

// flowOutcome is one flow in a Maestro run, from its JUnit report.
type flowOutcome struct {
	name, file, status string
	skipped            bool
	failed             bool
	message            string
}

// driverLost says whether the flow failed only because Maestro lost its
// driver, rather than on its own.
func (f flowOutcome) driverLost() bool {
	return f.failed && strings.HasPrefix(strings.TrimSpace(f.message), driverLostException)
}

// readFlowReport reads every flow in the JUnit report Maestro wrote at path
// (`--format JUNIT`), in the order they ran.
func readFlowReport(path string) ([]flowOutcome, error) {
	data, err := os.ReadFile(path) //nolint:gosec // The run's own report.
	if err != nil {
		return nil, errors.WithStack(err)
	}
	var report struct {
		Suites []struct {
			Cases []struct {
				Name    string  `xml:"name,attr"`
				File    string  `xml:"file,attr"`
				Status  string  `xml:"status,attr"`
				Skipped *string `xml:"skipped"`
				Failure *string `xml:"failure"`
				Error   *string `xml:"error"`
			} `xml:"testcase"`
		} `xml:"testsuite"`
	}
	if err := xml.Unmarshal(data, &report); err != nil {
		return nil, errors.Wrapf(err, "read %s", path)
	}
	var flows []flowOutcome
	for _, suite := range report.Suites {
		for _, c := range suite.Cases {
			flow := flowOutcome{name: c.Name, file: c.File, status: c.Status, skipped: c.Skipped != nil}
			message := c.Failure
			if message == nil {
				message = c.Error
			}
			if message != nil {
				flow.failed, flow.message = true, *message
			}
			flows = append(flows, flow)
		}
	}
	return flows, nil
}

// maestroRunner runs flows (a folder, or flow files), keeping Maestro's
// debug output in debugDir and its JUnit report at report.
type maestroRunner func(debugDir, report string, flows []string) error

// runFlowsAgainIfDriverLost runs flowArgs, the flows in selected and the
// keyboard warm-up warmUp before them when it isn't "", through run with
// its output in dir. The warm-up only readies the simulator, so its outcome
// is never the run's, and a driver lost during it was lost in no flow: every
// flow after it inherited the dead driver and runs again. When Maestro loses its driver on the
// simulator, the flows that failed only because of it run once more, in a
// Maestro run, folder, and report of their own, and the run passes if they
// and every other flow do. A flow that failed on its own never runs again,
// so a run with one still fails whatever the rerun does. The flow the
// driver died in runs again only when the driver's log shows the simulator
// was at fault (screenshotTimeoutMessage); otherwise the driver may have
// died waiting on a hung app, so that flow stays failed, and only the flows
// after it, which inherited the dead driver, run again. Nothing runs again
// without a report from this run that accounts for every flow in selected.
//
// note says which flows ran again, or is "" when none did; it's printed to
// out and written to driverLostNote in dir, so a lost driver that keeps
// coming back is seen rather than passed over.
func runFlowsAgainIfDriverLost(out io.Writer, dir string, selected, flowArgs []string, warmUp string, run maestroRunner) (note string, err error) {
	debugDir, report := filepath.Join(dir, "maestro"), filepath.Join(dir, "maestro-report.xml")
	againDebugDir, againReport := filepath.Join(dir, "maestro-again"), filepath.Join(dir, "maestro-again-report.xml")
	notePath := filepath.Join(dir, driverLostNote)
	// A folder kept with -out can hold an earlier run's, which would be read
	// as this run's: its report if Maestro failed before writing its own, and
	// its driver logs as a sign about this run's driver.
	for _, path := range []string{debugDir, report, againDebugDir, againReport, notePath} {
		if err := os.RemoveAll(path); err != nil {
			return "", errors.WithStack(err)
		}
	}

	runErr := run(debugDir, report, flowArgs)
	if runErr == nil {
		return "", nil
	}
	// Maestro writes its report before it exits, so one stopped by a signal,
	// as a cancelled or timed-out job is, can leave a report that reads as
	// recoverable.
	if stoppedBySignal(runErr) {
		return "", runErr
	}
	flows, err := readFlowReport(report)
	if err != nil || !accountsFor(flows, selected) {
		return "", runErr
	}
	var lost []flowOutcome
	var own []string
	warmUpFailed, lostInWarmUp := false, false
	for _, flow := range flows {
		switch {
		case warmUp != "" && sameFile(flow.file, warmUp):
			warmUpFailed, lostInWarmUp = flow.failed, flow.driverLost()
		case flow.driverLost():
			lost = append(lost, flow)
		case flow.failed:
			own = append(own, flow.name)
		}
	}
	if len(lost) == 0 {
		if len(own) == 0 && warmUpFailed {
			// Only the warm-up failed.
			return "", nil
		}
		return "", runErr
	}

	var result error
	if len(own) > 0 {
		result = errors.Errorf("failed on their own, so not run again: %s", strings.Join(own, ", "))
	}
	again := lost
	if !lostInWarmUp && !simulatorLostDriver(debugDir) {
		result = stderrors.Join(result, errors.Errorf(
			"%s: Maestro lost its driver during it, with no sign the simulator was at fault, such as a screenshot XCTest timed out, so it may have waited on a hung app and doesn't run again",
			lost[0].name))
		again = lost[1:]
	}
	if len(again) == 0 {
		return "", result
	}

	names, files := make([]string, len(again)), make([]string, len(again))
	for i, flow := range again {
		names[i], files[i] = flow.name, flow.file
	}
	note = fmt.Sprintf("Maestro lost its driver on the simulator, so %d flows that never finished ran again, once: %s", len(again), strings.Join(names, ", "))
	fmt.Fprintln(out, "appharness:", note)
	if err := os.WriteFile(notePath, []byte(note+"\n"), 0o600); err != nil {
		fmt.Fprintln(out, "appharness: couldn't write", notePath+":", err)
	}
	if err := run(againDebugDir, againReport, files); err != nil {
		result = stderrors.Join(result, errors.Wrap(err, "running again the flows Maestro lost its driver during"))
	}
	return note, result
}

// stoppedBySignal says whether err is a process's exit from a signal.
func stoppedBySignal(err error) bool {
	var exit *exec.ExitError
	if !stderrors.As(err, &exit) {
		return false
	}
	status, ok := exit.Sys().(syscall.WaitStatus)
	return ok && status.Signaled()
}

// sameFile says whether paths a and b, absolute or relative to the working
// directory, name the same file.
func sameFile(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	return errA == nil && errB == nil && absA == absB
}

// accountsFor says whether flows, from a report, include every flow file in
// selected.
func accountsFor(flows []flowOutcome, selected []string) bool {
	reported := make(map[string]bool, len(flows))
	for _, flow := range flows {
		if path, err := filepath.Abs(flow.file); err == nil {
			reported[path] = true
		}
	}
	for _, path := range selected {
		if abs, err := filepath.Abs(path); err != nil || !reported[abs] {
			return false
		}
	}
	return true
}

// simulatorLostDriver says whether a driver log Maestro kept under
// debugDir shows XCTest timed out a screenshot.
func simulatorLostDriver(debugDir string) bool {
	found := false
	_ = filepath.WalkDir(debugDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || found || d.IsDir() || !strings.HasPrefix(d.Name(), "xctest_runner_") {
			return nil //nolint:nilerr // A folder it can't read only means no sign there.
		}
		data, err := os.ReadFile(path) //nolint:gosec // Maestro's own log in the run's folder.
		if err == nil && bytes.Contains(data, []byte(screenshotTimeoutMessage)) {
			found = true
		}
		return nil
	})
	return found
}
