package main

import (
	"encoding/xml"
	stderrors "errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pkg/errors"
)

// driverLostException starts the failure Maestro reports for a flow it lost
// its driver on the simulator during. On GitHub's runners the simulator can
// stall long enough that XCTest times out the driver (a screenshot or view
// hierarchy request that never answers), and Maestro never reconnects to the
// one XCTest starts again: the flow it was in, and every flow after it in
// the run, fail at once with this. Those flows didn't fail; they didn't run.
const driverLostException = "maestro.DeviceUnreachableException"

// driverLostNote is the file in a run's folder that says which flows ran
// again because Maestro lost its driver, when any did.
const driverLostNote = "driver-lost.txt"

// flowFailure is one flow that failed in a Maestro run, from its JUnit
// report.
type flowFailure struct {
	name, file, message string
}

// driverLost says whether the flow failed only because Maestro lost its
// driver, rather than on its own.
func (f flowFailure) driverLost() bool {
	return strings.HasPrefix(strings.TrimSpace(f.message), driverLostException)
}

// readFlowFailures reads the flows that failed from the JUnit report Maestro
// wrote at path (`--format JUNIT`).
func readFlowFailures(path string) ([]flowFailure, error) {
	data, err := os.ReadFile(path) //nolint:gosec // The run's own report.
	if err != nil {
		return nil, errors.WithStack(err)
	}
	var report struct {
		Suites []struct {
			Cases []struct {
				Name    string  `xml:"name,attr"`
				File    string  `xml:"file,attr"`
				Failure *string `xml:"failure"`
				Error   *string `xml:"error"`
			} `xml:"testcase"`
		} `xml:"testsuite"`
	}
	if err := xml.Unmarshal(data, &report); err != nil {
		return nil, errors.Wrapf(err, "read %s", path)
	}
	var failures []flowFailure
	for _, suite := range report.Suites {
		for _, c := range suite.Cases {
			message := c.Failure
			if message == nil {
				message = c.Error
			}
			if message == nil {
				continue
			}
			failures = append(failures, flowFailure{name: c.Name, file: c.File, message: *message})
		}
	}
	return failures, nil
}

// splitDriverLost returns the files of the flows that failed because Maestro
// lost its driver, and the names of those that failed on their own.
func splitDriverLost(failures []flowFailure) (lost, own []string) {
	for _, f := range failures {
		if f.driverLost() {
			lost = append(lost, f.file)
		} else {
			own = append(own, f.name)
		}
	}
	return lost, own
}

// runAgainIfDriverLost decides a Maestro run that failed with runErr, from
// the JUnit report it wrote at report. The flows that failed only because
// Maestro lost its driver run once more, through again, in a Maestro run of
// their own; a flow that failed on its own never does, so a run with one
// still fails whatever the rerun does. Without a report the run can't tell
// why its flows failed, so runErr stands and nothing runs again. What runs
// again is said in out, and written to the file notePath, when set, which
// CI turns into a warning on the run (.github/workflows/ios.yml), so a lost
// driver that keeps coming back, as an app hang that XCTest times out would,
// is seen rather than passed over. The harness can't print the warning
// itself: mise puts the task's name in front of each line it prints, and
// GitHub only reads a workflow command at the start of a line.
func runAgainIfDriverLost(out io.Writer, notePath string, runErr error, report string, again func(flows []string) error) error {
	failures, err := readFlowFailures(report)
	if err != nil {
		return runErr
	}
	lost, own := splitDriverLost(failures)
	if len(lost) == 0 {
		return runErr
	}
	var names []string
	for _, f := range failures {
		if f.driverLost() {
			names = append(names, f.name)
		}
	}
	note := fmt.Sprintf("Maestro lost its driver on the simulator, so %d flows that never finished run again, once: %s", len(lost), strings.Join(names, ", "))
	fmt.Fprintln(out, "appharness:", note)
	if notePath != "" {
		if err := os.WriteFile(notePath, []byte(note+"\n"), 0o600); err != nil {
			fmt.Fprintln(out, "appharness: couldn't write", notePath+":", err)
		}
	}
	var result error
	if len(own) > 0 {
		result = errors.Errorf("failed on their own, so not run again: %s", strings.Join(own, ", "))
	}
	if err := again(lost); err != nil {
		result = stderrors.Join(result, errors.Wrap(err, "running again the flows Maestro lost its driver during"))
	}
	return result
}
