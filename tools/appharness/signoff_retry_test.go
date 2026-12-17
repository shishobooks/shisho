package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSignoffRetryRequiresAnExplainedFailure(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	selected := []string{"/flows/a.yaml", "/flows/b.yaml"}
	pass := [2]string{selected[0], ""}
	fail := [2]string{selected[1], "account.button is not visible"}
	maestroErr := errors.New("exit status 1")
	path := filepath.Join(dir, "maestro-report.xml")
	for _, xml := range []string{
		"broken", report(fail), report(pass, pass, fail), report(pass, fail, [2]string{"/other.yaml", ""}),
		report(pass, [2]string{selected[1], ""}),
		`<testsuites><testsuite><testcase file="/flows/a.yaml"><skipped/></testcase><testcase file="/flows/b.yaml" status="ERROR"><failure>failed</failure></testcase></testsuite></testsuites>`,
	} {
		require.NoError(t, os.WriteFile(path, []byte(xml), 0o600))
		assert.Same(t, maestroErr, signoffFailure(maestroErr, dir, selected, ""), xml)
	}

	warm := "/flows/subflows/warm_up_keyboard.yaml"
	require.NoError(t, os.WriteFile(path, []byte(report([2]string{warm, "failed"}, pass, fail)), 0o600))
	err := signoffFailure(maestroErr, dir, selected, warm)
	var failed *failedFlows
	require.ErrorAs(t, err, &failed)
	require.ErrorIs(t, err, maestroErr)
	assert.Equal(t, []string{"b.yaml"}, failed.files)
}

func TestSignoffRetryRequiresEveryFailedShardToBeAccountedFor(t *testing.T) {
	t.Parallel()
	bad := errors.New("unknown server request")
	a := &failedFlows{err: errors.New("a"), files: []string{"a.yaml"}}
	b := &failedFlows{err: errors.New("b"), files: []string{"b.yaml"}}
	var failed *failedFlows
	require.ErrorAs(t, shardErrors([]string{"1/3", "2/3", "3/3"}, []error{a, nil, b}), &failed)
	assert.ElementsMatch(t, []string{"a.yaml", "b.yaml"}, failed.files)
	err := shardErrors([]string{"1/2", "2/2"}, []error{a, bad})
	require.ErrorContains(t, err, "unknown server request")
	require.NotErrorAs(t, err, &failed)
}

func TestSignoffRetryOnlySplitsEligibleFailures(t *testing.T) {
	t.Parallel()
	var got []string
	for _, shard := range []string{"1/3", "2/3", "3/3"} {
		paths, _, err := selectFlows(flowsDir, flowSelection{platform: "ios", shard: shard, retry: []string{"read_and_reopen.yaml"}})
		require.NoError(t, err)
		got = append(got, paths...)
	}
	assert.Equal(t, []string{filepath.Join(flowsDir, "read_and_reopen.yaml")}, got)
	for _, names := range [][]string{{"media_controls.yaml"}, {"../other.yaml"}, {"read_and_reopen.yaml", "read_and_reopen.yaml"}} {
		_, _, err := selectFlows(flowsDir, flowSelection{platform: "ios", retry: names})
		require.Error(t, err)
	}
}

func TestSignoffRetryIsSeparateFromAPassAndBoundToBothRevisions(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	rel := release{Tag: "v1", SHA: "rel"}
	want := signoffRetry{Commit: "abc", Release: rel, Target: releaseTarget, Failed: []string{"read_and_reopen.yaml"}}
	require.NoError(t, want.save(dir))
	assert.False(t, hasSignoffPass(dir, "abc", "rel"))
	got, err := loadRetry(dir, "abc", rel)
	require.NoError(t, err)
	assert.Equal(t, want, got)
	_, err = loadRetry(dir, "def", rel)
	require.Error(t, err)
	_, err = loadRetry(dir, "abc", release{Tag: "v1", SHA: "new"})
	require.Error(t, err)
	_, err = loadRetry(dir, "abc", release{Tag: "v2", SHA: "rel"})
	require.Error(t, err)
	want.Failed = nil
	require.NoError(t, want.save(dir))
	_, err = loadRetry(dir, "abc", rel)
	require.Error(t, err)
}

func TestRetryRunsLaterTargetsInFull(t *testing.T) {
	t.Parallel()
	targets := []string{checkoutTarget, releaseTarget}
	checkout := signoffRetry{Target: checkoutTarget, Failed: []string{"failed.yaml"}}
	release := signoffRetry{Target: releaseTarget, Failed: []string{"failed.yaml"}}
	plan, err := checkout.plan(targets)
	require.NoError(t, err)
	assert.Equal(t, []signoffTarget{{checkoutTarget, checkout.Failed}, {releaseTarget, nil}}, plan)
	plan, err = release.plan(targets)
	require.NoError(t, err)
	assert.Equal(t, []signoffTarget{{releaseTarget, release.Failed}}, plan)
	_, err = release.plan(targets[:1])
	require.Error(t, err)
	plan, err = (signoffRetry{}).plan(targets)
	require.NoError(t, err)
	assert.Equal(t, []signoffTarget{{checkoutTarget, nil}, {releaseTarget, nil}}, plan)
}

func TestFailedSignoffKeepsEvidenceWithoutKeepingTheLibrary(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "maestro"), 0o700))
	for _, file := range []string{"server.log", "maestro-report.xml", "maestro/screen.png", "data.sqlite"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, file), []byte("test"), 0o600))
	}
	dest, err := keepSignoffDiagnostics(dir)
	require.NoError(t, err)
	t.Cleanup(func() { os.RemoveAll(dest) })
	assert.FileExists(t, filepath.Join(dest, "server.log"))
	assert.FileExists(t, filepath.Join(dest, "maestro-report.xml"))
	assert.FileExists(t, filepath.Join(dest, "maestro/screen.png"))
	assert.NoFileExists(t, filepath.Join(dest, "data.sqlite"))
}

func TestSignoffPrunesOnlyExpiredDiagnostics(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	run := filepath.Join(tmp, "run")
	require.NoError(t, os.Mkdir(run, 0o700))
	old, err := keepSignoffDiagnostics(run)
	require.NoError(t, err)
	recent, err := keepSignoffDiagnostics(run)
	require.NoError(t, err)
	other := filepath.Join(tmp, "shisho-signoff-failure-kept")
	require.NoError(t, os.Mkdir(other, 0o700))
	now := time.Now()
	expired := now.Add(-8 * 24 * time.Hour)
	for _, path := range []string{old, other} {
		require.NoError(t, os.Chtimes(path, expired, expired))
	}
	pruneSignoffDiagnostics(tmp, now)
	assert.NoDirExists(t, old)
	assert.DirExists(t, recent)
	assert.DirExists(t, other)
}

func TestOnlyACleanFailedRunCanBeRetried(t *testing.T) {
	t.Parallel()
	root, dir := t.TempDir(), t.TempDir()
	ctx := t.Context()
	_, err := git(ctx, root, "init", "-q", "-b", "master", ".")
	require.NoError(t, err)
	_, err = git(ctx, root, "-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "test")
	require.NoError(t, err)
	sha, err := cleanHead(ctx, root)
	require.NoError(t, err)
	rel := release{Tag: "v1", SHA: "rel"}
	failed := &failedFlows{err: errors.New("assertion"), files: []string{"read_and_reopen.yaml"}}
	recordSignoffFailure(ctx, root, dir, "previous", rel, releaseTarget, failed)
	assert.NoFileExists(t, retryPath(dir, "previous"))
	recordSignoffFailure(ctx, root, dir, sha, rel, releaseTarget, errors.New("server log error"))
	assert.NoFileExists(t, retryPath(dir, sha))
	change := filepath.Join(root, "change.go")
	require.NoError(t, os.WriteFile(change, []byte("package main"), 0o600))
	recordSignoffFailure(ctx, root, dir, sha, rel, releaseTarget, failed)
	assert.NoFileExists(t, retryPath(dir, sha))
	require.NoError(t, os.Remove(change))
	recordSignoffFailure(ctx, root, dir, sha, rel, releaseTarget, failed)
	retry, err := loadRetry(dir, sha, rel)
	require.NoError(t, err)
	assert.Equal(t, failed.files, retry.Failed)
	assert.Equal(t, releaseTarget, retry.Target)
}
