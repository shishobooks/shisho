package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/pkg/errors"
)

// CI OK waits for this status on a same-repository PR unless it uses
// hosted iOS. Only accounts with write access can post it.
const (
	signoffContext = "iOS signoff"
	ciWorkflow     = "CI"
	ciOKJob        = "CI OK"
)

// signoffPassesKept is how long a recorded pass is kept, so the signoff can
// be posted after the commit is pushed without running the checks again.
const signoffPassesKept = 30 * 24 * time.Hour

// signoffDescription is the signoff status's text, which GitHub caps at
// 140 characters.
const signoffDescription = "iOS unit tests and flows passed on a maintainer's Mac, and the release check unless the server is the newest release's (mise ios:signoff)"

// runSignoff runs the unit tests and every flow on HEAD, which must have
// nothing uncommitted, records the pass, and posts the signoff once the
// commit is on GitHub. Every flow runs against the commit's own server, and
// then the release check against the newest release's (release.go), which
// is the check that the app still works with a server its owner hasn't
// upgraded.
// A commit that already passed here only posts. Posting also reruns a
// `CI OK` that failed only for want of the signoff.
func runSignoff(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("signoff", flag.ExitOnError)
	retryFailed := flags.Bool("retry-failed", false, "retry the failed flows of this commit and release, then finish the signoff")
	keep := flags.Bool("keep", false, "keep each shard's folder (server log, database, Maestro output) for debugging")
	parallel := flags.Int("parallel", 2, fmt.Sprintf("how many shards of the flows run at once (1 to %d); use 1 on a busy Mac", maxParallelShards))
	if err := flags.Parse(args); err != nil {
		return err
	}
	if _, err := parallelShards(*parallel, ""); err != nil {
		return err
	}
	root, err := os.Getwd()
	if err != nil {
		return errors.WithStack(err)
	}
	sha, err := cleanHead(ctx, root)
	if err != nil {
		return err
	}
	passes, err := signoffPassDir()
	if err != nil {
		return err
	}
	// Reposting a pass needs no simulator and shouldn't queue behind a build.
	if _, err := os.Stat(filepath.Join(passes, sha)); err == nil {
		rel, err := findAppRelease(ctx, root)
		if err != nil {
			return err
		}
		if hasSignoffPass(passes, sha, rel.SHA) {
			fmt.Fprintf(os.Stderr, "appharness: the checks already passed on %s here, against %s\n", short(sha), rel)
			return postSignoff(ctx, root, sha)
		}
	}
	if err := checkSignoff(ctx, root, passes, sha, *parallel, *keep, *retryFailed); err != nil {
		return err
	}
	return postSignoff(ctx, root, sha)
}

// Keep the lock beside the passes. Pruning old passes must never unlink
// the file while another worktree holds its lock.
func lockSignoff(ctx context.Context, passes, root, sha string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(passes), 0o755); err != nil {
		return nil, errors.WithStack(err)
	}
	started := time.Now()
	fmt.Fprintln(os.Stderr, "appharness: waiting for the local iOS signoff lock")
	unlock, err := waitForLock(ctx, passes+".lock")
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(os.Stderr, "appharness: acquired the signoff lock after %s\n", time.Since(started).Round(time.Second))
	head, err := cleanHead(ctx, root)
	if err != nil {
		unlock()
		return nil, err
	}
	if head != sha {
		unlock()
		return nil, errors.Errorf("HEAD moved from %s to %s while waiting for signoff", short(sha), short(head))
	}
	return unlock, nil
}

func checkSignoff(ctx context.Context, root, passes, sha string, parallel int, keep, retryFailed bool) error {
	unlock, err := lockSignoff(ctx, passes, root, sha)
	if err != nil {
		return err
	}
	defer unlock()
	started := time.Now()
	pruneSignoffDiagnostics(os.TempDir(), started)
	// The signoff tests the commit, not its merge with master, which GitHub's
	// runners do, so say when master has moved on.
	if behind, err := behindBase(ctx, root, "origin/master"); err == nil && behind {
		fmt.Fprintln(os.Stderr, "appharness: origin/master has commits this branch doesn't, and the signoff tests this commit, not its merge with them; merge master first if they touch the app")
	}
	// Another signoff may have passed, or a new release shipped, while we waited.
	rel, err := findAppRelease(ctx, root)
	if err != nil {
		return err
	}
	if hasSignoffPass(passes, sha, rel.SHA) {
		fmt.Fprintf(os.Stderr, "appharness: the checks already passed on %s here, against %s\n", short(sha), rel)
		return nil
	}
	// A commit whose server is built from the same code as the
	// release's would run the release check against the same server
	// the first run of the flows had, whose run already fails on
	// anything the server doesn't know.
	targets := []string{checkoutTarget}
	same, err := sameServerAsRelease(ctx, root, rel)
	if err != nil {
		fmt.Fprintln(os.Stderr, "appharness: couldn't compare the server with the release's, so running the release check:", err)
	}
	if same {
		fmt.Fprintf(os.Stderr, "appharness: nothing the server is built from changed since %s, so the release check would repeat the flows against the same server; skipping it\n", rel)
	} else {
		targets = append(targets, releaseTarget)
		// Built before the checks, so a release that can't be built
		// fails now rather than after the first run of the flows.
		if _, err := releaseServer(ctx, root, rel); err != nil {
			return err
		}
	}
	var retry signoffRetry
	buildTask := "ios:test"
	if retryFailed {
		retry, err = loadRetry(passes, sha, rel)
		if err != nil {
			return err
		}
		// The unit tests passed, but another branch may have replaced
		// the app in the worktree's build folder since the failure.
		buildTask = "ios:build"
		fmt.Fprintf(os.Stderr, "appharness: retrying %s failures on %s against %s: %s\n", retry.Target, short(sha), rel, strings.Join(retry.Failed, ", "))
	}
	plan, err := retry.plan(targets)
	if err != nil {
		return err
	}
	// Consume any earlier failure before starting. A cancelled or
	// unexplained run must not leave an old retry available.
	if err := os.Remove(retryPath(passes, sha)); err != nil && !os.IsNotExist(err) {
		return errors.WithStack(err)
	}
	fmt.Fprintf(os.Stderr, "appharness: signoff preparation took %s\n", time.Since(started).Round(time.Second))
	unitStart := time.Now()
	err = runCommand(ctx, root, "mise", "run", buildTask)
	// Free the unit test simulator before booting the flow shards, even
	// on a failed or cancelled test run.
	if buildTask == "ios:test" {
		shutdownWorktreeSimulator(ctx, root, "tests")
	}
	if err != nil {
		return errors.Wrap(err, buildTask)
	}
	fmt.Fprintf(os.Stderr, "appharness: %s took %s\n", buildTask, time.Since(unitStart).Round(time.Second))
	// runParallel shuts down all but the first simulator. Keep it warm
	// through the release check, then free it before the next signoff.
	defer shutdownWorktreeSimulator(ctx, root, flowsPurpose(1))
	for _, target := range plan {
		flowStart := time.Now()
		if err := runIOSWith(ctx, iosOptions{
			app: defaultAppPath, flows: defaultFlowsDir, keep: keep, parallel: parallel, server: target.server, release: rel,
			signoff: true, retry: target.retry,
		}); err != nil {
			recordSignoffFailure(ctx, root, passes, sha, rel, target.server, err)
			return errors.Wrapf(err, "the flows against the server built from the %s", target.server)
		}
		fmt.Fprintf(os.Stderr, "appharness: %s flows (-parallel %d) took %s\n", target.server, parallel, time.Since(flowStart).Round(time.Second))
	}
	// The run tested the checkout, so it only vouches for the commit if
	// nothing changed while it built and ran.
	after, err := cleanHead(ctx, root)
	if err != nil {
		return errors.Wrap(err, "the checkout changed during the run")
	}
	if after != sha {
		return errors.Errorf("HEAD moved from %s to %s during the run", short(sha), short(after))
	}
	if err := recordSignoffPass(passes, sha, rel.SHA, time.Now()); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "appharness: iOS checks passed in %s\n", time.Since(started).Round(time.Second))
	return nil
}

func postSignoff(ctx context.Context, root, sha string) error {
	pushed, err := commitOnGitHub(ctx, root, sha)
	if err != nil {
		return err
	}
	if !pushed {
		fmt.Fprintf(os.Stderr, "appharness: the checks passed on %s, which isn't on GitHub yet; push it, then run `mise ios:signoff` again to post the signoff without running them again\n", short(sha))
		return nil
	}
	if _, err := gh(ctx, "api", "--method", "POST", "repos/{owner}/{repo}/statuses/"+sha,
		"-f", "state=success",
		"-f", "context="+signoffContext,
		"-f", "description="+signoffDescription,
	); err != nil {
		return errors.Wrap(err, "post the signoff")
	}
	fmt.Fprintf(os.Stderr, "appharness: posted the signoff on %s\n", short(sha))
	if err := rerunCIOK(ctx, sha); err != nil {
		// The signoff is posted; rerunning the check by hand still works.
		fmt.Fprintf(os.Stderr, "appharness: couldn't rerun %s: %v\n", ciOKJob, err)
	}
	return nil
}

// cleanHead returns HEAD's commit, or an error when the checkout has changes
// or untracked files: the build picks up untracked files too, so a run with
// either wouldn't be testing the commit the signoff names.
func cleanHead(ctx context.Context, root string) (string, error) {
	status, err := git(ctx, root, "status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(status) != "" {
		return "", errors.Errorf("the signoff vouches for a commit, so the checkout must hold nothing else. Commit these, or set them aside with a named `git stash push -u -m`; never delete files you didn't make:\n%s", status)
	}
	sha, err := git(ctx, root, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(sha), nil
}

func git(ctx context.Context, root string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = root
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", errors.Wrapf(err, "git %s: %s", strings.Join(args, " "), strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

// gh runs the GitHub CLI, whose `{owner}/{repo}` placeholders name the
// repository the checkout's remote points at.
func gh(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "gh", args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, errors.Wrapf(err, "gh %s: %s", strings.Join(args, " "), strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// runCommand runs a command in root with its output on this one's.
func runCommand(ctx context.Context, root, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = root
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	// A cancelled signoff must stop the build under mise before giving
	// the next worktree the lock.
	stopWithProcessGroup(cmd)
	err := cmd.Run()
	killProcessGroup(ctx, cmd)
	return errors.Wrapf(err, "%s %s", name, strings.Join(args, " "))
}

// behindBase reports whether base has commits HEAD doesn't. A checkout
// without base isn't behind it.
func behindBase(ctx context.Context, root, base string) (bool, error) {
	if _, err := git(ctx, root, "rev-parse", "--verify", "--quiet", base+"^{commit}"); err != nil {
		return false, nil //nolint:nilerr // No base to be behind.
	}
	cmd := exec.CommandContext(ctx, "git", "merge-base", "--is-ancestor", base, "HEAD")
	cmd.Dir = root
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return true, nil
	}
	return false, errors.Wrap(err, "git merge-base")
}

// commitOnGitHub reports whether the commit is on a branch pushed to the
// checkout's remote, as a status needs it on GitHub.
func commitOnGitHub(ctx context.Context, root, sha string) (bool, error) {
	branches, err := git(ctx, root, "branch", "--remotes", "--contains", sha)
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(branches) != "", nil
}

type ciRun struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Event        string `json:"event"`
	Status       string `json:"status"`
	Conclusion   string `json:"conclusion"`
	PullRequests []struct {
		Number int `json:"number"`
	} `json:"pull_requests"`
}

type ciJob struct {
	Name       string `json:"name"`
	Conclusion string `json:"conclusion"`
}

// latestFailedCIRun returns the newest CI run among runs for one of pulls
// (the open pull requests this commit still heads), when it has finished
// and failed. A run for a pull request that has moved on to another commit
// is never rerun: it would join that pull request's concurrency group and
// cancel its newer run. One still going finds the signoff itself.
func latestFailedCIRun(runs []ciRun, pulls map[int]bool) (ciRun, bool) {
	var latest ciRun
	for _, r := range runs {
		if r.Name != ciWorkflow || r.Event != "pull_request" || r.ID <= latest.ID {
			continue
		}
		for _, pull := range r.PullRequests {
			if pulls[pull.Number] {
				latest = r
				break
			}
		}
	}
	return latest, latest.ID != 0 && latest.Status == "completed" && latest.Conclusion == "failure"
}

// onlyCIOKFailed reports whether a finished run failed only because `CI OK`
// found no signoff, so rerunning that one job passes it now.
func onlyCIOKFailed(jobs []ciJob) bool {
	failed := false
	for _, job := range jobs {
		switch {
		case job.Name == ciOKJob && job.Conclusion == "failure":
			failed = true
		case job.Name == ciOKJob:
			return false
		case job.Conclusion != "success" && job.Conclusion != "skipped":
			return false
		}
	}
	return failed
}

// rerunCIOK reruns `CI OK` when sha heads an open pull request whose newest
// CI run, on that commit, failed only there: it gave up waiting before the
// signoff came.
func rerunCIOK(ctx context.Context, sha string) error {
	out, err := gh(ctx, "api", "repos/{owner}/{repo}/commits/"+sha+"/pulls")
	if err != nil {
		return err
	}
	var pulls []struct {
		Number int    `json:"number"`
		State  string `json:"state"`
		Head   struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}
	if err := json.Unmarshal(out, &pulls); err != nil {
		return errors.WithStack(err)
	}
	heads := map[int]bool{}
	for _, pull := range pulls {
		if pull.State == "open" && pull.Head.SHA == sha {
			heads[pull.Number] = true
		}
	}
	if len(heads) == 0 {
		return nil
	}
	out, err = gh(ctx, "api", "repos/{owner}/{repo}/actions/runs?event=pull_request&head_sha="+sha+"&per_page=100")
	if err != nil {
		return err
	}
	var runs struct {
		WorkflowRuns []ciRun `json:"workflow_runs"`
	}
	if err := json.Unmarshal(out, &runs); err != nil {
		return errors.WithStack(err)
	}
	latest, failed := latestFailedCIRun(runs.WorkflowRuns, heads)
	if !failed {
		return nil
	}
	out, err = gh(ctx, "api", fmt.Sprintf("repos/{owner}/{repo}/actions/runs/%d/jobs?filter=latest&per_page=100", latest.ID))
	if err != nil {
		return err
	}
	var jobs struct {
		Jobs []ciJob `json:"jobs"`
	}
	if err := json.Unmarshal(out, &jobs); err != nil {
		return errors.WithStack(err)
	}
	if !onlyCIOKFailed(jobs.Jobs) {
		return nil
	}
	if _, err := gh(ctx, "api", "--method", "POST", fmt.Sprintf("repos/{owner}/{repo}/actions/runs/%d/rerun-failed-jobs", latest.ID)); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "appharness: reran %s in CI run %d\n", ciOKJob, latest.ID)
	return nil
}

// signoffPassDir is the folder of recorded passes, one file per commit,
// holding the commit of the release the flows ran against.
func signoffPassDir() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", errors.WithStack(err)
	}
	return filepath.Join(cache, "shisho-appharness", "signoffs"), nil
}

func hasSignoffPass(dir, sha, releaseSHA string) bool {
	against, err := os.ReadFile(filepath.Join(dir, sha)) //nolint:gosec // The harness's own cache.
	return err == nil && string(against) == releaseSHA
}

// recordSignoffPass records that the checks passed on sha, with the flows
// against the release at releaseSHA, and forgets passes older than
// signoffPassesKept.
func recordSignoffPass(dir, sha, releaseSHA string, now time.Time) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return errors.WithStack(err)
	}
	if entries, err := os.ReadDir(dir); err == nil {
		for _, entry := range entries {
			info, err := entry.Info()
			if err == nil && now.Sub(info.ModTime()) > signoffPassesKept {
				_ = os.Remove(filepath.Join(dir, entry.Name()))
			}
		}
	}
	return errors.WithStack(os.WriteFile(filepath.Join(dir, sha), []byte(releaseSHA), 0o600))
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}
