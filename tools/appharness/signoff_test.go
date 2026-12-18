package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestSignoffPassesAreKeptPerCommit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	assert.False(t, hasSignoffPass(dir, "aaa", "rel1"))

	require.NoError(t, recordSignoffPass(dir, "aaa", "rel1", time.Now()))
	assert.True(t, hasSignoffPass(dir, "aaa", "rel1"))
	assert.False(t, hasSignoffPass(dir, "bbb", "rel1"))
}

// A pass vouches for the flows against the release they ran against, so
// one from before a newer release shipped doesn't count.
func TestSignoffPassesAreKeptPerRelease(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, recordSignoffPass(dir, "aaa", "rel1", time.Now()))
	assert.False(t, hasSignoffPass(dir, "aaa", "rel2"))
}

func TestRecordingASignoffPassPrunesOldOnes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, recordSignoffPass(dir, "old", "rel", time.Now()))
	old := time.Now().Add(-signoffPassesKept - time.Hour)
	require.NoError(t, os.Chtimes(filepath.Join(dir, "old"), old, old))

	require.NoError(t, recordSignoffPass(dir, "new", "rel", time.Now()))
	assert.False(t, hasSignoffPass(dir, "old", "rel"))
	assert.True(t, hasSignoffPass(dir, "new", "rel"))
}

func TestSignoffsShareOneLockAcrossCheckouts(t *testing.T) {
	t.Parallel()
	passes := filepath.Join(t.TempDir(), "cache", "signoffs")
	checkout := func() (string, string) {
		t.Helper()
		root := t.TempDir()
		_, err := git(t.Context(), root, "init", "-q", ".")
		require.NoError(t, err)
		_, err = git(t.Context(), root, "-c", "user.email=test@example.com", "-c", "user.name=test", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", root)
		require.NoError(t, err)
		sha, err := cleanHead(t.Context(), root)
		require.NoError(t, err)
		return root, sha
	}
	// Bound the wait if a failing check ever leaks the lock.
	deadline, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	a, first := checkout()
	b, second := checkout()
	unlock, err := lockSignoff(deadline, passes, a, first)
	require.NoError(t, err)
	// The waiter can be cancelled, and cannot start while the first holds the lock.
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err = lockSignoff(ctx, passes, b, second)
	unlock()
	require.ErrorIs(t, err, context.DeadlineExceeded)

	// Reject a checkout whose HEAD moved before its turn, and let the next one through.
	_, err = lockSignoff(deadline, passes, b, first)
	require.ErrorContains(t, err, "HEAD moved")
	untracked := filepath.Join(b, "dirty")
	require.NoError(t, os.WriteFile(untracked, nil, 0o600))
	_, err = lockSignoff(deadline, passes, b, second)
	require.ErrorContains(t, err, "must hold nothing else")
	require.NoError(t, os.Remove(untracked))
	unlock, err = lockSignoff(deadline, passes, b, second)
	require.NoError(t, err)
	unlock()
}

// A signoff interrupted during mise ios:test must stop the test runner
// under mise before another worktree starts its build.
func TestCancellingSignoffStopsTheBuildsChild(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- runCommand(ctx, root, "sh", "-c", "sleep 10 & echo $! > child; wait")
	}()
	var pid int
	require.Eventually(t, func() bool {
		data, _ := os.ReadFile(filepath.Join(root, "child"))
		pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		return pid > 0
	}, 5*time.Second, 10*time.Millisecond)
	cancel()
	require.Error(t, <-done)
	require.Eventually(t, func() bool {
		return syscall.Kill(pid, 0) == syscall.ESRCH
	}, time.Second, 10*time.Millisecond)
}

// mise can return on cancellation while the test runner in another
// process group is still stopping xcodebuild and holds its simulator.
func TestCancelledSignoffWaitsForTestSimulatorCleanup(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "tests.lock")
	release, err := waitForLock(t.Context(), path)
	require.NoError(t, err)
	_, err = lockForShutdown(t.Context(), path, "tests")
	require.ErrorIs(t, err, errBusy)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	time.AfterFunc(50*time.Millisecond, release)
	unlock, err := lockForShutdown(ctx, path, "tests")
	require.NoError(t, err)
	unlock()
}

func TestASignoffSaysWhenMasterHasMovedOn(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	gitIn := func(args ...string) {
		t.Helper()
		_, err := git(t.Context(), repo, args...)
		require.NoError(t, err)
	}
	gitIn("init", "-q", "-b", "master", ".")
	gitIn("config", "user.email", "test@example.com")
	gitIn("config", "user.name", "test")
	gitIn("config", "commit.gpgsign", "false")
	gitIn("commit", "-q", "--allow-empty", "-m", "base")
	gitIn("checkout", "-q", "-b", "feature")
	gitIn("commit", "-q", "--allow-empty", "-m", "feature")

	behind, err := behindBase(t.Context(), repo, "master")
	require.NoError(t, err)
	assert.False(t, behind)

	gitIn("checkout", "-q", "master")
	gitIn("commit", "-q", "--allow-empty", "-m", "master moved")
	gitIn("checkout", "-q", "feature")
	behind, err = behindBase(t.Context(), repo, "master")
	require.NoError(t, err)
	assert.True(t, behind)

	// A checkout without the base, as one with no remote, isn't behind it.
	behind, err = behindBase(t.Context(), repo, "origin/master")
	require.NoError(t, err)
	assert.False(t, behind)
}

func TestCIOKIsRerunOnlyWhenItAloneFailed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		jobs []ciJob
		want bool
	}{
		{
			name: "only CI OK failed",
			jobs: []ciJob{
				{Name: "Go Lint", Conclusion: "success"},
				{Name: "iOS flows", Conclusion: "skipped"},
				{Name: ciOKJob, Conclusion: "failure"},
			},
			want: true,
		},
		{
			name: "another job failed too",
			jobs: []ciJob{
				{Name: "Go Test (1/2)", Conclusion: "failure"},
				{Name: ciOKJob, Conclusion: "failure"},
			},
		},
		{
			name: "another job was cancelled",
			jobs: []ciJob{
				{Name: "iOS", Conclusion: "cancelled"},
				{Name: ciOKJob, Conclusion: "failure"},
			},
		},
		{
			name: "CI OK passed",
			jobs: []ciJob{{Name: ciOKJob, Conclusion: "success"}},
		},
		{
			name: "no CI OK",
			jobs: []ciJob{{Name: "Go Lint", Conclusion: "failure"}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, onlyCIOKFailed(tc.jobs))
		})
	}
}

func TestOnlyThePullRequestsNewestCIRunIsRerun(t *testing.T) {
	t.Parallel()
	forPull := func(r ciRun, number int) ciRun {
		r.PullRequests = append(r.PullRequests, struct {
			Number int `json:"number"`
		}{number})
		return r
	}
	failed := forPull(ciRun{ID: 10, Name: ciWorkflow, Event: "pull_request", Status: "completed", Conclusion: "failure"}, 1)
	for _, tc := range []struct {
		name string
		runs []ciRun
		want int64
	}{
		{name: "the newest failed", runs: []ciRun{failed}, want: 10},
		{
			name: "a newer run is still going",
			runs: []ciRun{failed, forPull(ciRun{ID: 11, Name: ciWorkflow, Event: "pull_request", Status: "in_progress"}, 1)},
		},
		{
			name: "a newer run passed",
			runs: []ciRun{failed, forPull(ciRun{ID: 11, Name: ciWorkflow, Event: "pull_request", Status: "completed", Conclusion: "success"}, 1)},
		},
		{
			// Pull request 2 moved on from this commit, so its run here is
			// old, and rerunning it would cancel its newer one.
			name: "a newer failed run for a pull request that moved on",
			runs: []ciRun{failed, forPull(ciRun{ID: 11, Name: ciWorkflow, Event: "pull_request", Status: "completed", Conclusion: "failure"}, 2)},
			want: 10,
		},
		{
			name: "other workflows and events don't count",
			runs: []ciRun{
				failed,
				forPull(ciRun{ID: 12, Name: "Docs", Event: "pull_request", Status: "completed", Conclusion: "success"}, 1),
				{ID: 13, Name: ciWorkflow, Event: "push", Status: "completed", Conclusion: "success"},
			},
			want: 10,
		},
		{name: "no runs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			run, ok := latestFailedCIRun(tc.runs, map[int]bool{1: true})
			assert.Equal(t, tc.want != 0, ok)
			if ok {
				assert.Equal(t, tc.want, run.ID)
			}
		})
	}
}

// The iOS checks run on GitHub's runners exactly when CI OK doesn't wait for
// a signoff, so every pull request gets one or the other.
func TestCIRunsTheIOSChecksOrWaitsForTheSignoffNeverNeither(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../.github/workflows/ci.yml")
	require.NoError(t, err)
	var workflow struct {
		Jobs map[string]struct {
			If      string            `yaml:"if"`
			Outputs map[string]string `yaml:"outputs"`
			Steps   []struct {
				Name string `yaml:"name"`
				If   string `yaml:"if"`
				Run  string `yaml:"run"`
			} `yaml:"steps"`
		} `yaml:"jobs"`
	}
	require.NoError(t, yaml.Unmarshal(data, &workflow))
	assert.Equal(t, "${{ github.event_name == 'pull_request' && github.event.pull_request.head.repo.full_name == github.repository && github.event.pull_request.user.login != 'dependabot[bot]' && !contains(github.event.pull_request.labels.*.name, 'ios-on-github') }}", workflow.Jobs["app-changes"].Outputs["signoff"])
	const changed = "needs.app-changes.outputs.changed == 'true'"
	assert.Equal(t, changed+" && needs.app-changes.outputs.signoff != 'true'", workflow.Jobs["app-ios"].If)
	var wait string
	for _, step := range workflow.Jobs["ci-ok"].Steps {
		if step.Name == "Wait for the iOS signoff" {
			wait = step.If
			// A superseded CI OK must free the concurrency group for the next
			// push without passing the old commit or sleeping for a signoff.
			cmd := exec.CommandContext(t.Context(), "bash", "-ec", `
gh() { case "$2" in */pulls/1) echo newer ;; esac; }
sleep() { exit 42; }
GITHUB_REPOSITORY=owner/repo PR=1 SHA=old
`+step.Run)
			output, err := cmd.CombinedOutput()
			require.Error(t, err)
			require.NotNil(t, cmd.ProcessState)
			assert.Equal(t, 1, cmd.ProcessState.ExitCode(), "%s", output)
			assert.Contains(t, string(output), "superseded")
		}
	}
	assert.Equal(t, changed+" && needs.app-changes.outputs.signoff == 'true'", wait)
}

// CI checks for the status the signoff posts, under the name the harness
// posts it as, in the workflow that has the job it reruns.
func TestCIChecksTheStatusTheSignoffPosts(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../.github/workflows/ci.yml")
	require.NoError(t, err)
	workflow := string(data)
	assert.True(t, strings.HasPrefix(workflow, "name: "+ciWorkflow+"\n"), "the workflow is named %q", ciWorkflow)
	assert.Equal(t, "iOS signoff", signoffContext)
	for _, want := range []string{"name: " + ciOKJob + "\n", `select(.context == "` + signoffContext + `")`} {
		assert.Contains(t, workflow, want)
	}
}

func TestSignoffDescriptionFitsGitHubsLimit(t *testing.T) {
	t.Parallel()
	assert.LessOrEqual(t, len(signoffDescription), 140, "GitHub refuses a commit status whose description is longer")
}
