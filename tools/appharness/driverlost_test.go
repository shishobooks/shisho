package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The report Maestro 2.12 wrote when its driver was killed mid-flow, cut
// short: the flow it was in and every flow after fail with the exception,
// and a flow that failed on its own keeps its own message.
const driverLostReport = `<?xml version='1.0' encoding='UTF-8'?>
<testsuites>
  <testsuite name="Test Suite" tests="4" failures="3" time="39.257">
    <testcase id="Fails on its own" name="Fails on its own" classname="Fails on its own" file="/flows/c_real_failure.yaml" time="20.42" status="ERROR">
      <failure>Assertion is false: "something that is never there" is visible</failure>
    </testcase>
    <testcase id="Passes" name="Passes" classname="Passes" file="/flows/d_passes.yaml" time="5.1" status="SUCCESS"/>
    <testcase id="Driver dies here" name="Driver dies here" classname="Driver dies here" file="/flows/a_driver_death.yaml" time="15.627" status="ERROR">
      <failure>maestro.DeviceUnreachableException: Device became unreachable during viewHierarchy
	at maestro.drivers.IOSDriver.runDeviceCall(IOSDriver.kt:658)
Caused by: ios.IOSDeviceErrors$Unreachable: Device became unreachable while processing viewHierarchy
</failure>
    </testcase>
    <testcase id="Runs after the death" name="Runs after the death" classname="Runs after the death" file="/flows/b_after.yaml" time="3.194" status="ERROR">
      <failure>maestro.DeviceUnreachableException: Device became unreachable during viewHierarchy
	at maestro.drivers.IOSDriver.runDeviceCall(IOSDriver.kt:658)
</failure>
    </testcase>
  </testsuite>
</testsuites>
`

func writeReport(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "maestro-report.xml")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestReadFlowFailures_TellsALostDriverFromAFlowsOwnFailure(t *testing.T) {
	t.Parallel()
	failures, err := readFlowFailures(writeReport(t, driverLostReport))
	require.NoError(t, err)

	lost, own := splitDriverLost(failures)
	assert.Equal(t, []string{"/flows/a_driver_death.yaml", "/flows/b_after.yaml"}, lost)
	assert.Equal(t, []string{"Fails on its own"}, own)
}

// A failure that only mentions the exception further down, such as a
// script's message quoting it, is the flow's own.
func TestReadFlowFailures_OnlyCountsTheExceptionAsTheFailureItself(t *testing.T) {
	t.Parallel()
	failures, err := readFlowFailures(writeReport(t, `<testsuites><testsuite>
    <testcase name="Quotes it" file="/flows/quotes.yaml" status="ERROR">
      <failure>Assertion is false: the app said maestro.DeviceUnreachableException</failure>
    </testcase>
    <testcase name="Errors" file="/flows/errors.yaml" status="ERROR">
      <error>Script threw</error>
    </testcase>
  </testsuite></testsuites>`))
	require.NoError(t, err)

	lost, own := splitDriverLost(failures)
	assert.Empty(t, lost)
	assert.Equal(t, []string{"Quotes it", "Errors"}, own)
}

// Without a report, as when Maestro couldn't start its driver at all, the
// run can't tell why flows failed, so nothing runs again.
func TestReadFlowFailures_FailsWithoutAReport(t *testing.T) {
	t.Parallel()
	_, err := readFlowFailures(filepath.Join(t.TempDir(), "missing.xml"))
	require.Error(t, err)
}

func TestRunAgainIfDriverLost_RunsOnlyTheFlowsItLostTheDriverDuring(t *testing.T) {
	t.Parallel()
	report := writeReport(t, driverLostReport)
	var ranAgain []string
	err := runAgainIfDriverLost(io.Discard, "", errors.New("exit status 1"), report, func(flows []string) error {
		ranAgain = flows
		return nil
	})

	assert.Equal(t, []string{"/flows/a_driver_death.yaml", "/flows/b_after.yaml"}, ranAgain)
	// Passing again doesn't excuse the flow that failed on its own.
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Fails on its own")
}

func TestRunAgainIfDriverLost_PassesWhenTheLostFlowsPassAgain(t *testing.T) {
	t.Parallel()
	report := writeReport(t, `<testsuites><testsuite>
    <testcase name="Lost" file="/flows/lost.yaml" status="ERROR">
      <failure>maestro.DeviceUnreachableException: Device became unreachable during deviceInfo</failure>
    </testcase>
  </testsuite></testsuites>`)
	var out bytes.Buffer
	note := filepath.Join(t.TempDir(), driverLostNote)
	err := runAgainIfDriverLost(&out, note, errors.New("exit status 1"), report, func([]string) error { return nil })

	require.NoError(t, err)
	assert.Contains(t, out.String(), "Lost")
	// CI turns the note into a warning on the run, so a pass that took a
	// rerun still shows.
	written, err := os.ReadFile(note)
	require.NoError(t, err)
	assert.Contains(t, string(written), "Lost")
}

func TestRunAgainIfDriverLost_LeavesNoNoteWhenNothingRunsAgain(t *testing.T) {
	t.Parallel()
	report := writeReport(t, `<testsuites><testsuite>
    <testcase name="Own" file="/flows/own.yaml" status="ERROR"><failure>Assertion is false</failure></testcase>
  </testsuite></testsuites>`)
	note := filepath.Join(t.TempDir(), driverLostNote)
	_ = runAgainIfDriverLost(io.Discard, note, errors.New("exit status 1"), report, func([]string) error { return nil })

	assert.NoFileExists(t, note)
}

func TestRunAgainIfDriverLost_FailsWhenALostFlowFailsAgain(t *testing.T) {
	t.Parallel()
	report := writeReport(t, driverLostReport)
	err := runAgainIfDriverLost(io.Discard, "", errors.New("exit status 1"), report, func([]string) error {
		return errors.New("exit status 1")
	})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "again")
}

func TestRunAgainIfDriverLost_RunsNothingAgainWhenEveryFlowFailedOnItsOwn(t *testing.T) {
	t.Parallel()
	report := writeReport(t, `<testsuites><testsuite>
    <testcase name="Own" file="/flows/own.yaml" status="ERROR"><failure>Assertion is false</failure></testcase>
  </testsuite></testsuites>`)
	runErr := errors.New("exit status 1")
	err := runAgainIfDriverLost(io.Discard, "", runErr, report, func([]string) error {
		t.Fatal("ran flows again that failed on their own")
		return nil
	})

	assert.Same(t, runErr, err)
}

func TestRunAgainIfDriverLost_RunsNothingAgainWithoutAReport(t *testing.T) {
	t.Parallel()
	runErr := errors.New("exit status 1")
	err := runAgainIfDriverLost(io.Discard, "", runErr, filepath.Join(t.TempDir(), "missing.xml"), func([]string) error {
		t.Fatal("ran flows again without knowing why they failed")
		return nil
	})

	assert.Same(t, runErr, err)
}
