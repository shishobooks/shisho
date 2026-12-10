package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/pkg/errors"
)

// iosBuildDir is where the iOS app's command-line builds go, inside the
// checkout (mobile/AGENTS.md says why).
const iosBuildDir = "mobile/ios/build"

// removeWorktreeBuild deletes the iOS build of the worktree at root, for
// `mise cleanup`. The build resolves Swift packages as git clones, and a
// tool that removes worktrees may refuse one holding a nested repository,
// keeping its gigabytes forever. Everything in it is made again by the next
// build.
func removeWorktreeBuild(ctx context.Context, root string) error {
	dir, err := simulatorStateDir()
	if err != nil {
		return err
	}
	return removeWorktreeBuildIn(ctx, dir, root)
}

// removeWorktreeBuildIn removes root's iOS build when root is a linked
// worktree, never the main checkout's, and not while a run holds one of the
// worktree's simulators, whose locks are in dir (errBusy).
func removeWorktreeBuildIn(ctx context.Context, dir, root string) error {
	linked, err := linkedWorktree(ctx, root)
	if err != nil || !linked {
		return err
	}
	for _, purpose := range worktreePurposes {
		path := worktreeSimulatorPaths(dir, root, purpose).lock
		// No lock file means no run ever took this simulator.
		if _, err := os.Stat(path); os.IsNotExist(err) {
			continue
		}
		lock, err := lockFile(path)
		if err != nil {
			return err
		}
		defer unlockFile(lock)
	}
	return errors.WithStack(os.RemoveAll(filepath.Join(root, iosBuildDir)))
}

// linkedWorktree says whether root is a worktree added to another checkout,
// whose git folder is apart from the repository's own.
func linkedWorktree(ctx context.Context, root string) (bool, error) {
	out, err := git(ctx, root, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir")
	if err != nil {
		return false, err
	}
	dirs := strings.Split(strings.TrimSpace(out), "\n")
	if len(dirs) != 2 {
		return false, errors.Errorf("git rev-parse printed %q", out)
	}
	return dirs[0] != dirs[1], nil
}
