package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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
//
// It leaves the main checkout's, and returns errBusy while a run holds one
// of the worktree's simulators, whose locks are in dir. A build itself
// takes no lock, so cleanup is for a worktree nothing is building in.
func removeWorktreeBuild(ctx context.Context, dir, root string) error {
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
// whose git folder is apart from the repository's own. It asks git about
// root alone: GIT_DIR and the like, as a hook sets, could otherwise describe
// another checkout, and root must be its checkout's top.
func linkedWorktree(ctx context.Context, root string) (bool, error) {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-dir", "--git-common-dir")
	cmd.Dir = root
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "GIT_") })
	out, err := cmd.Output()
	if err != nil {
		return false, errors.Wrap(err, "git rev-parse")
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != 3 {
		return false, errors.Errorf("git rev-parse printed %q", out)
	}
	top, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false, errors.WithStack(err)
	}
	if lines[0] != top {
		return false, errors.Errorf("%s isn't the top of its checkout, %s", root, lines[0])
	}
	return lines[1] != lines[2], nil
}
