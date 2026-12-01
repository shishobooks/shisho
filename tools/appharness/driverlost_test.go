package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

var driverLostSelected = []string{"/flows/a_driver_death.yaml", "/flows/b_after.yaml", "/flows/c_real_failure.yaml", "/flows/d_passes.yaml"}

// report builds a Maestro JUnit report: each case a flow file and its
// failure, "" for a pass, or driverLostException for a flow the driver was
// lost during.
func report(cases ...[2]string) string {
	var b strings.Builder
	b.WriteString("<testsuites><testsuite>\n")
	for _, c := range cases {
		name := strings.TrimSuffix(filepath.Base(c[0]), ".yaml")
		if c[1] == "" {
			fmt.Fprintf(&b, "<testcase name=%q file=%q status=\"SUCCESS\"/>\n", name, c[0])
			continue
		}
		message := c[1]
		if message == driverLostException {
			message += ": Device became unreachable during deviceInfo"
		}
		fmt.Fprintf(&b, "<testcase name=%q file=%q status=\"ERROR\"><failure>%s</failure></testcase>\n", name, c[0], message)
	}
	b.WriteString("</testsuite></testsuites>\n")
	return b.String()
}

// maestroCall is one run the fake runner was asked for.
type maestroCall struct {
	debugDir, report string
	flows            []string
}

// fakeMaestro answers each run in turn by writing its report, when it has
// one, and failing when the report has a failure, as Maestro does. A
// screenshot timeout in the first run's driver log is the sign the
// simulator lost the driver.
type fakeMaestro struct {
	reports           []string
	screenshotTimeout bool
	calls             []maestroCall
}

func (f *fakeMaestro) run(debugDir, reportPath string, flows []string) error {
	i := len(f.calls)
	f.calls = append(f.calls, maestroCall{debugDir, reportPath, flows})
	if i == 0 && f.screenshotTimeout {
		logDir := filepath.Join(debugDir, ".maestro", "tests", "2026-11-28_215247")
		if err := os.MkdirAll(logDir, 0o755); err != nil {
			return err
		}
		log := "<unknown>:0: error: -[maestro_driver_iosUITests.maestro_driver_iosUITests testHttpServer] : " + screenshotTimeoutMessage + ".\n"
		if err := os.WriteFile(filepath.Join(logDir, "xctest_runner_2026-11-28_215300.log"), []byte(log), 0o600); err != nil {
			return err
		}
	}
	if i >= len(f.reports) || f.reports[i] == "" {
		return errors.New("exit status 1")
	}
	if err := os.WriteFile(reportPath, []byte(f.reports[i]), 0o600); err != nil {
		return err
	}
	if strings.Contains(f.reports[i], "<failure>") {
		return errors.New("exit status 1")
	}
	return nil
}

func runWithFake(t *testing.T, dir string, selected []string, f *fakeMaestro) (string, error) {
	t.Helper()
	return runFlowsAgainIfDriverLost(io.Discard, dir, selected, []string{"/flows"}, "", f.run)
}

func TestReadFlowReport_TellsALostDriverFromAFlowsOwnFailure(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "report.xml")
	require.NoError(t, os.WriteFile(path, []byte(driverLostReport), 0o600))

	flows, err := readFlowReport(path)
	require.NoError(t, err)

	var lost, own, passed []string
	for _, f := range flows {
		switch {
		case !f.failed:
			passed = append(passed, f.name)
		case f.driverLost():
			lost = append(lost, f.name)
		default:
			own = append(own, f.name)
		}
	}
	assert.Equal(t, []string{"Driver dies here", "Runs after the death"}, lost)
	assert.Equal(t, []string{"Fails on its own"}, own)
	assert.Equal(t, []string{"Passes"}, passed)
}

// A failure that only mentions the exception further down, such as a
// script's message quoting it, is the flow's own.
func TestReadFlowReport_OnlyCountsTheExceptionAsTheFailureItself(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "report.xml")
	require.NoError(t, os.WriteFile(path, []byte(`<testsuites><testsuite>
    <testcase name="Quotes it" file="/flows/quotes.yaml" status="ERROR">
      <failure>Assertion is false: the app said maestro.DeviceUnreachableException</failure>
    </testcase>
    <testcase name="Errors" file="/flows/errors.yaml" status="ERROR"><error>Script threw</error></testcase>
  </testsuite></testsuites>`), 0o600))

	flows, err := readFlowReport(path)
	require.NoError(t, err)
	require.Len(t, flows, 2)
	for _, f := range flows {
		assert.True(t, f.failed, f.name)
		assert.False(t, f.driverLost(), f.name)
	}
}

// The simulator took the driver down (XCTest timed out a screenshot, which
// never waits on the app), so every flow it took down runs again, each in a
// folder and report of its own. The flow that failed on its own still fails
// the run.
func TestRunFlowsAgain_RunsAgainEveryFlowTheSimulatorTookDown(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	f := &fakeMaestro{
		reports:           []string{driverLostReport, report([2]string{"/flows/a_driver_death.yaml", ""}, [2]string{"/flows/b_after.yaml", ""})},
		screenshotTimeout: true,
	}
	note, err := runWithFake(t, dir, driverLostSelected, f)

	require.Len(t, f.calls, 2)
	assert.Equal(t, []string{"/flows/a_driver_death.yaml", "/flows/b_after.yaml"}, f.calls[1].flows)
	assert.NotEqual(t, f.calls[0].debugDir, f.calls[1].debugDir, "the rerun keeps the first run's Maestro output")
	assert.NotEqual(t, f.calls[0].report, f.calls[1].report, "the rerun keeps the first run's report")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Fails on its own")
	assert.Contains(t, note, "Driver dies here")
	written, readErr := os.ReadFile(filepath.Join(dir, driverLostNote))
	require.NoError(t, readErr)
	assert.Equal(t, note+"\n", string(written))
}

func TestRunFlowsAgain_PassesWhenTheFlowsTheSimulatorTookDownPass(t *testing.T) {
	t.Parallel()
	selected := []string{"/flows/lost.yaml", "/flows/after.yaml", "/flows/ok.yaml"}
	f := &fakeMaestro{
		reports: []string{
			report([2]string{"/flows/ok.yaml", ""}, [2]string{"/flows/lost.yaml", driverLostException}, [2]string{"/flows/after.yaml", driverLostException}),
			report([2]string{"/flows/lost.yaml", ""}, [2]string{"/flows/after.yaml", ""}),
		},
		screenshotTimeout: true,
	}
	note, err := runWithFake(t, t.TempDir(), selected, f)

	require.NoError(t, err)
	assert.NotEmpty(t, note)
}

// Without a sign the simulator was at fault, the driver may have died
// waiting on a hung app, so the flow it died in stays failed. The flows
// after it only inherited the dead driver, so they run again.
func TestRunFlowsAgain_KeepsTheFlowTheDriverDiedInWithoutASignOfTheSimulator(t *testing.T) {
	t.Parallel()
	selected := []string{"/flows/lost.yaml", "/flows/after.yaml"}
	f := &fakeMaestro{reports: []string{
		report([2]string{"/flows/lost.yaml", driverLostException}, [2]string{"/flows/after.yaml", driverLostException}),
		report([2]string{"/flows/after.yaml", ""}),
	}}
	_, err := runWithFake(t, t.TempDir(), selected, f)

	require.Len(t, f.calls, 2)
	assert.Equal(t, []string{"/flows/after.yaml"}, f.calls[1].flows)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "lost")
}

func TestRunFlowsAgain_FailsWhenAFlowFailsAgain(t *testing.T) {
	t.Parallel()
	f := &fakeMaestro{
		reports: []string{
			report([2]string{"/flows/lost.yaml", driverLostException}),
			report([2]string{"/flows/lost.yaml", "Assertion is false"}),
		},
		screenshotTimeout: true,
	}
	_, err := runWithFake(t, t.TempDir(), []string{"/flows/lost.yaml"}, f)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "again")
}

func TestRunFlowsAgain_RunsNothingAgainWhenEveryFlowFailedOnItsOwn(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	f := &fakeMaestro{reports: []string{report([2]string{"/flows/own.yaml", "Assertion is false"})}}
	note, err := runWithFake(t, dir, []string{"/flows/own.yaml"}, f)

	require.Error(t, err)
	assert.Len(t, f.calls, 1)
	assert.Empty(t, note)
	assert.NoFileExists(t, filepath.Join(dir, driverLostNote))
}

// Maestro can fail before it writes a report, as when its driver never
// starts. A report left in the folder by an earlier run with -out mustn't
// be read as this run's.
func TestRunFlowsAgain_NeverReadsAReportFromAnEarlierRun(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	stale := report([2]string{"/flows/lost.yaml", driverLostException})
	require.NoError(t, os.WriteFile(filepath.Join(dir, "maestro-report.xml"), []byte(stale), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, driverLostNote), []byte("old\n"), 0o600))
	f := &fakeMaestro{reports: []string{""}, screenshotTimeout: true}

	_, err := runWithFake(t, dir, []string{"/flows/lost.yaml"}, f)

	require.Error(t, err)
	assert.Len(t, f.calls, 1, "ran flows again from an earlier run's report")
	assert.NoFileExists(t, filepath.Join(dir, driverLostNote))
}

// A report that doesn't account for every flow the run took can't show the
// rest passed, so the run's failure stands.
func TestRunFlowsAgain_RunsNothingAgainFromAReportMissingAFlow(t *testing.T) {
	t.Parallel()
	f := &fakeMaestro{
		reports:           []string{report([2]string{"/flows/lost.yaml", driverLostException}), report([2]string{"/flows/lost.yaml", ""})},
		screenshotTimeout: true,
	}
	_, err := runWithFake(t, t.TempDir(), []string{"/flows/lost.yaml", "/flows/missing.yaml"}, f)

	require.Error(t, err)
	assert.Len(t, f.calls, 1)
}

// A folder kept with -out holds an earlier run's Maestro output. A
// screenshot timeout from then is no sign about this run's driver.
func TestRunFlowsAgain_IgnoresAnEarlierRunsScreenshotTimeout(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	logDir := filepath.Join(dir, "maestro", ".maestro", "tests", "2026-11-27_010101")
	require.NoError(t, os.MkdirAll(logDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(logDir, "xctest_runner_2026-11-27_010101.log"), []byte(screenshotTimeoutMessage+"\n"), 0o600))
	f := &fakeMaestro{reports: []string{
		report([2]string{"/flows/lost.yaml", driverLostException}),
		report([2]string{"/flows/lost.yaml", ""}),
	}}

	_, err := runWithFake(t, dir, []string{"/flows/lost.yaml"}, f)

	require.Error(t, err)
	assert.Len(t, f.calls, 1, "ran the flow the driver died in again on an earlier run's sign")
}

const warmUp = "/flows/subflows/warm_up_keyboard.yaml"

func runWithWarmUp(t *testing.T, selected []string, f *fakeMaestro) (string, error) {
	t.Helper()
	return runFlowsAgainIfDriverLost(io.Discard, t.TempDir(), selected, append([]string{warmUp}, selected...), warmUp, f.run)
}

// The warm-up only readies the simulator, so its own failure isn't the
// run's.
func TestRunFlowsAgain_PassesWhenOnlyTheWarmUpFailed(t *testing.T) {
	t.Parallel()
	f := &fakeMaestro{reports: []string{
		report([2]string{warmUp, "Assertion is false"}, [2]string{"/flows/a.yaml", ""}),
	}}
	_, err := runWithWarmUp(t, []string{"/flows/a.yaml"}, f)

	require.NoError(t, err)
	assert.Len(t, f.calls, 1)
}

// The warm-up is where a fresh simulator stalls, so it's where Maestro
// most often loses its driver. No flow was in it then, so every flow after
// it only inherited the dead driver and runs again, and the warm-up doesn't.
func TestRunFlowsAgain_RunsAgainEveryFlowAfterADriverLostInTheWarmUp(t *testing.T) {
	t.Parallel()
	f := &fakeMaestro{reports: []string{
		report([2]string{warmUp, driverLostException}, [2]string{"/flows/a.yaml", driverLostException}, [2]string{"/flows/b.yaml", driverLostException}),
		report([2]string{"/flows/a.yaml", ""}, [2]string{"/flows/b.yaml", ""}),
	}}
	_, err := runWithWarmUp(t, []string{"/flows/a.yaml", "/flows/b.yaml"}, f)

	require.NoError(t, err)
	require.Len(t, f.calls, 2)
	assert.Equal(t, []string{"/flows/a.yaml", "/flows/b.yaml"}, f.calls[1].flows)
}

// Past the warm-up, the flow the driver died in is held to the usual rule.
func TestRunFlowsAgain_KeepsTheFlowTheDriverDiedInAfterTheWarmUp(t *testing.T) {
	t.Parallel()
	f := &fakeMaestro{reports: []string{
		report([2]string{warmUp, ""}, [2]string{"/flows/a.yaml", driverLostException}, [2]string{"/flows/b.yaml", driverLostException}),
		report([2]string{"/flows/b.yaml", ""}),
	}}
	_, err := runWithWarmUp(t, []string{"/flows/a.yaml", "/flows/b.yaml"}, f)

	require.Error(t, err)
	require.Len(t, f.calls, 2)
	assert.Equal(t, []string{"/flows/b.yaml"}, f.calls[1].flows)
}

// Maestro failing with every flow passed, the warm-up too, is still a
// failure: something went wrong that the report doesn't show.
func TestRunFlowsAgain_KeepsAFailureTheReportDoesntExplain(t *testing.T) {
	t.Parallel()
	f := &fakeMaestro{reports: []string{
		report([2]string{warmUp, ""}, [2]string{"/flows/a.yaml", "Assertion is false"}),
	}}
	_, err := runWithWarmUp(t, []string{"/flows/a.yaml"}, f)
	require.Error(t, err)
}

// Maestro writes its report before it exits, so a run stopped by a signal,
// as when the job is cancelled or times out, can leave a report that reads
// as recoverable. A stopped run stays failed.
func TestRunFlowsAgain_NeverRecoversARunStoppedByASignal(t *testing.T) {
	t.Parallel()
	killed := exec.CommandContext(context.Background(), "sh", "-c", "kill -TERM $$").Run()
	require.Error(t, killed)
	dir := t.TempDir()
	reportXML := report([2]string{warmUp, "Assertion is false"}, [2]string{"/flows/a.yaml", ""})
	run := func(_, reportPath string, _ []string) error {
		if err := os.WriteFile(reportPath, []byte(reportXML), 0o600); err != nil {
			return err
		}
		return killed
	}
	_, err := runFlowsAgainIfDriverLost(io.Discard, dir, []string{"/flows/a.yaml"}, []string{warmUp, "/flows/a.yaml"}, warmUp, run)

	require.Error(t, err)
}
