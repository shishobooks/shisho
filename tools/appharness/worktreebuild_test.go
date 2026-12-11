package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// checkoutWithWorktree makes a repository and a worktree linked to it, each
// with an iOS build holding a Swift package's clone, as a build leaves.
func checkoutWithWorktree(t *testing.T) (main, linked string) {
	t.Helper()
	base := t.TempDir()
	main, linked = filepath.Join(base, "main"), filepath.Join(base, "linked")
	require.NoError(t, os.MkdirAll(main, 0o755))
	gitIn := func(dir string, args ...string) {
		t.Helper()
		_, err := git(t.Context(), dir, args...)
		require.NoError(t, err)
	}
	gitIn(main, "init", "-q", "-b", "master", ".")
	gitIn(main, "config", "user.email", "test@example.com")
	gitIn(main, "config", "user.name", "test")
	gitIn(main, "config", "commit.gpgsign", "false")
	gitIn(main, "commit", "-q", "--allow-empty", "-m", "start")
	gitIn(main, "worktree", "add", "-q", linked)
	for _, root := range []string{main, linked} {
		require.NoError(t, os.MkdirAll(filepath.Join(root, iosBuildDir, "DerivedData/SourcePackages/checkouts/GRDB.swift/.git"), 0o755))
	}
	return main, linked
}

func TestCleanupRemovesALinkedWorktreesIOSBuild(t *testing.T) {
	t.Parallel()
	main, linked := checkoutWithWorktree(t)
	require.NoError(t, removeWorktreeBuild(t.Context(), t.TempDir(), linked))
	assert.NoDirExists(t, filepath.Join(linked, iosBuildDir))
	assert.FileExists(t, filepath.Join(linked, ".git"), "the worktree itself stays")
	assert.DirExists(t, filepath.Join(main, iosBuildDir), "another checkout's build stays")
}

// The main checkout isn't put away, so its build stays for its next run.
func TestCleanupKeepsTheMainCheckoutsIOSBuild(t *testing.T) {
	t.Parallel()
	main, _ := checkoutWithWorktree(t)
	require.NoError(t, removeWorktreeBuild(t.Context(), t.TempDir(), main))
	assert.DirExists(t, filepath.Join(main, iosBuildDir))
}

// A run on one of the worktree's simulators is using the app it built.
func TestCleanupKeepsTheIOSBuildARunIsUsing(t *testing.T) {
	t.Parallel()
	_, linked := checkoutWithWorktree(t)
	dir := t.TempDir()
	held, err := lockFile(worktreeSimulatorPaths(dir, linked, worktreePurposes[len(worktreePurposes)-1]).lock)
	require.NoError(t, err)
	err = removeWorktreeBuild(t.Context(), dir, linked)
	unlockFile(held)
	require.ErrorIs(t, err, errBusy)
	assert.DirExists(t, filepath.Join(linked, iosBuildDir))

	require.NoError(t, removeWorktreeBuild(t.Context(), dir, linked))
	assert.NoDirExists(t, filepath.Join(linked, iosBuildDir))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	for _, entry := range entries {
		assert.False(t, strings.HasSuffix(entry.Name(), ".json"), "no simulator state is made: %s", entry.Name())
	}
}

// A hook runs with GIT_DIR set, which could describe another checkout than
// the one cleanup is deleting from.
func TestCleanupAsksGitAboutTheCheckoutItself(t *testing.T) {
	main, linked := checkoutWithWorktree(t)
	linkedGitDir, err := git(t.Context(), linked, "rev-parse", "--absolute-git-dir")
	require.NoError(t, err)
	t.Setenv("GIT_DIR", strings.TrimSpace(linkedGitDir))
	require.NoError(t, removeWorktreeBuild(t.Context(), t.TempDir(), main))
	assert.DirExists(t, filepath.Join(main, iosBuildDir))
}

// Cleanup deletes relative to root, so root must be the checkout's top.
func TestCleanupRefusesAFolderInsideACheckout(t *testing.T) {
	t.Parallel()
	_, linked := checkoutWithWorktree(t)
	inside := filepath.Join(linked, "mobile")
	require.Error(t, removeWorktreeBuild(t.Context(), t.TempDir(), inside))
	assert.DirExists(t, filepath.Join(linked, iosBuildDir))
}
