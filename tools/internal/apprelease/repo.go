package apprelease

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pkg/errors"
)

// Repo is the checkout a release of one platform's app is made from.
type Repo struct {
	Root string
	Platform
}

// Path is name in the checkout.
func (r Repo) Path(name string) string { return filepath.Join(r.Root, name) }

// Git runs git in the checkout and returns its output, trimmed.
func (r Repo) Git(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // This tool's own arguments.
	cmd.Dir = r.Root
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return "", errors.Wrapf(err, "git %s: %s", strings.Join(args, " "), strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

// GitTest runs a git command that answers with its exit status: 0 for yes,
// 1 for no, and anything else for a failure, which keeps git's message.
func (r Repo) GitTest(ctx context.Context, args ...string) (bool, error) {
	_, err := r.Git(ctx, args...)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return err == nil, err
}

// Ready fails unless this is a clean master that matches origin's.
func (r Repo) Ready(ctx context.Context) error {
	if branch, err := r.Git(ctx, "branch", "--show-current"); err != nil {
		return err
	} else if branch != "master" {
		return errors.Errorf("release from master, not %s", branch)
	}
	if status, err := r.Git(ctx, "status", "--porcelain"); err != nil {
		return err
	} else if status != "" {
		return errors.New("commit or remove your changes first:\n" + status)
	}
	if _, err := r.Git(ctx, "fetch", "--quiet", "--tags", "origin", "master"); err != nil {
		return err
	}
	head, err := r.Git(ctx, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if remote, err := r.Git(ctx, "rev-parse", "origin/master"); err != nil {
		return err
	} else if head != remote {
		return errors.New("master differs from origin's; pull or push first")
	}
	return nil
}

// Version is the version in development, as the checkout has it.
func (r Repo) Version() (string, error) {
	data, err := os.ReadFile(r.Path(r.VersionFile))
	if err != nil {
		return "", errors.WithStack(err)
	}
	return firstGroup(data, r.Platform.Version, r.VersionFile)
}

// VersionAt is the version in development at commit, which the build made
// from it carries.
func (r Repo) VersionAt(ctx context.Context, commit string) (string, error) {
	data, err := r.Git(ctx, "show", commit+":"+r.VersionFile)
	if err != nil {
		return "", err
	}
	version, err := firstGroup([]byte(data), r.Platform.Version, r.VersionFile)
	return version, errors.Wrapf(err, "at %.9s", commit)
}

// SetVersion moves the version in development on.
func (r Repo) SetVersion(version string) error {
	data, err := os.ReadFile(r.Path(r.VersionFile))
	if err != nil {
		return errors.WithStack(err)
	}
	match := r.Platform.Version.FindSubmatchIndex(data)
	if match == nil {
		return errors.Errorf("no %s in %s", r.Platform.Version, r.VersionFile)
	}
	data = slices.Concat(data[:match[2]], []byte(version), data[match[3]:])
	return errors.WithStack(os.WriteFile(r.Path(r.VersionFile), data, 0o644)) //nolint:gosec // A committed file.
}

func firstGroup(data []byte, pattern *regexp.Regexp, file string) (string, error) {
	match := pattern.FindSubmatch(data)
	if match == nil {
		return "", errors.Errorf("no %s in %s", pattern, file)
	}
	return string(match[1]), nil
}

// MinimumServer is the oldest server the app at commit works with, read from
// git rather than the checkout, which may have moved on since.
func (r Repo) MinimumServer(ctx context.Context, commit string) (string, error) {
	data, err := r.Git(ctx, "show", commit+":"+r.InstallFile)
	if err != nil {
		return "", err
	}
	server, err := firstGroup([]byte(data), r.Platform.MinimumServer, r.InstallFile)
	return server, errors.Wrapf(err, "at %.9s", commit)
}

var versionNumber = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)$`)

func parseVersion(version string) (parts [3]int, err error) {
	match := versionNumber.FindStringSubmatch(version)
	if match == nil {
		return parts, errors.Errorf("%q isn't a version", version)
	}
	for i := range parts {
		if parts[i], err = strconv.Atoi(match[i+1]); err != nil {
			return parts, errors.WithStack(err)
		}
	}
	return parts, nil
}

// NextMinor is the version after this one: 0.1.0's is 0.2.0.
func NextMinor(version string) (string, error) {
	parts, err := parseVersion(version)
	return fmt.Sprintf("%d.%d.0", parts[0], parts[1]+1), err
}

// IsLater says whether version a comes after b.
func IsLater(a, b string) (bool, error) {
	first, err := parseVersion(a)
	if err != nil {
		return false, err
	}
	second, err := parseVersion(b)
	return slices.Compare(first[:], second[:]) > 0, err
}

// NextVersion is the version publishing moves on to: next, or the next
// minor version when it's empty, which has to come after version.
func NextVersion(version, next string) (string, error) {
	if next == "" {
		return NextMinor(version)
	}
	if later, err := IsLater(next, version); err != nil || !later {
		return "", errors.Errorf("-next %q: want a version after %s, such as 1.2.0", next, version)
	}
	return next, nil
}

// Tag is version's release tag, such as ios-v0.1.0.
func (r Repo) Tag(version string) string { return r.TagPrefix + version }

// CheckTag fails when tag exists on another commit. Ready has fetched
// origin's.
func (r Repo) CheckTag(ctx context.Context, tag, commit string) error {
	if existing, err := r.Git(ctx, "tag", "--list", tag); err != nil || existing == "" {
		return err
	}
	if tagged, err := r.Git(ctx, "rev-parse", "refs/tags/"+tag+"^{commit}"); err != nil {
		return err
	} else if tagged != commit {
		return errors.Errorf("%s is on %.9s, not the build's %.9s", tag, tagged, commit)
	}
	return nil
}

// PushTag tags the commit, unless a run that stopped already did, and pushes
// the tag.
func (r Repo) PushTag(ctx context.Context, tag, commit string) error {
	if err := r.CheckTag(ctx, tag, commit); err != nil {
		return err
	}
	if existing, err := r.Git(ctx, "tag", "--list", tag); err != nil {
		return err
	} else if existing == "" {
		if _, err := r.Git(ctx, "tag", "-a", tag, "-m", "Release "+tag, commit); err != nil {
			return err
		}
	}
	_, err := r.Git(ctx, "push", "origin", "refs/tags/"+tag)
	return err
}

// LastRelease is the newest app release's tag in ref's history, or ""
// before the first.
func (r Repo) LastRelease(ctx context.Context, ref string) (string, error) {
	tags, err := r.Git(ctx, "tag", "--list", r.TagPrefix+"*", "--sort=-v:refname", "--merged", ref)
	if err != nil {
		return "", err
	}
	first, _, _ := strings.Cut(tags, "\n")
	return first, nil
}

// Changes are the app's commits after a tag up to the build's commit,
// subjects and bodies.
func (r Repo) Changes(ctx context.Context, since, build string) (string, error) {
	return r.AppLog(ctx, "--format=%s%n%n%b%n---", since, build)
}

// AppLog is the app's commits after since up to until, newest first, in
// format, less release commits, such as the one moving the version on, which
// change nothing the notes would mention. Only the subject marks one, as for
// the server's changelog: git's --grep would also match a line in a body that
// quotes a release commit, and drop a real change. Neither call shows
// signatures, which log.showSignature would print among the hashes.
func (r Repo) AppLog(ctx context.Context, format, since, until string) (string, error) {
	list, err := r.Git(ctx, append([]string{"log", "--no-show-signature", "--format=%H %s", since + ".." + until, "--"}, r.AppPaths...)...)
	if err != nil || list == "" {
		return "", err
	}
	var commits []string
	for line := range strings.Lines(list) {
		hash, subject, _ := strings.Cut(strings.TrimSpace(line), " ")
		if !strings.HasPrefix(subject, "[Release]") {
			commits = append(commits, hash)
		}
	}
	if len(commits) == 0 {
		return "", nil
	}
	return r.Git(ctx, append([]string{"log", "--no-show-signature", "--no-walk=unsorted", format}, commits...)...)
}

// IsBuildNumber says whether ref is a store build's number rather than a
// git ref. A short hash can be all digits too, but has at least 7.
func IsBuildNumber(ref string) bool {
	_, err := strconv.ParseUint(ref, 10, 64)
	return err == nil && len(ref) < 7
}

// BuildLookup is the commit a store build came from, by its number.
type BuildLookup func(ctx context.Context, number string) (string, error)

// Resolve is the commit ref names, and what to call it: a build number is a
// store build, whose commit build looks up, and anything else, or a number
// that's no build, is a git commit, tag, or branch.
func (r Repo) Resolve(ctx context.Context, ref string, build BuildLookup) (commit, name string, err error) {
	var buildErr error
	if IsBuildNumber(ref) {
		if commit, buildErr = build(ctx, ref); buildErr == nil {
			return commit, "build " + ref, nil
		}
	}
	commit, err = r.Git(ctx, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	switch {
	case err == nil:
		return commit, ref, nil
	case buildErr != nil:
		return "", "", buildErr
	}
	return "", "", errors.Errorf("%s is neither a %s build number nor a commit, tag, or branch this clone has", ref, r.Builds)
}

// OnMaster fails unless commit is in master's history as last fetched from
// origin, which Ready fetches.
func (r Repo) OnMaster(ctx context.Context, commit string) error {
	if found, err := r.GitTest(ctx, "rev-parse", "--verify", "--quiet", commit+"^{commit}"); err != nil {
		return err
	} else if !found {
		return errors.Errorf("%.9s isn't in this clone; fetch origin's master", commit)
	}
	if on, err := r.GitTest(ctx, "merge-base", "--is-ancestor", commit, "origin/master"); err != nil {
		return err
	} else if !on {
		return errors.Errorf("%.9s isn't on master", commit)
	}
	return nil
}

// AppChangedSince says whether the app differs between a commit and HEAD, as
// the store's upload workflow decides it.
func (r Repo) AppChangedSince(ctx context.Context, commit string) (bool, error) {
	cmd := exec.CommandContext(ctx, r.Path("scripts/upload-changes.sh"), r.Name, commit) //nolint:gosec // This repository's script.
	cmd.Dir = r.Root
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return false, errors.WithStack(err)
	}
	return strings.TrimSpace(string(out)) != "false", nil
}

// CommitAndPush commits only file, when it changed, and pushes master.
func (r Repo) CommitAndPush(ctx context.Context, subject, file string) error {
	if _, err := r.Git(ctx, "add", "--", file); err != nil {
		return err
	}
	if staged, err := r.Git(ctx, "diff", "--cached", "--name-only"); err != nil {
		return err
	} else if staged != "" {
		if _, err := r.Git(ctx, "commit", "-q", "-m", subject, "--", file); err != nil {
			return err
		}
	}
	if _, err := r.Git(ctx, "push", "origin", "master"); err == nil {
		return nil
	}
	// A merge while the maintainer confirmed leaves master behind origin's.
	// The commit touches only the release's own file, so it goes on top.
	if _, err := r.Git(ctx, "pull", "--rebase", "--quiet", "origin", "master"); err != nil {
		_, _ = r.Git(ctx, "rebase", "--abort")
		return err
	}
	_, err := r.Git(ctx, "push", "origin", "master")
	return err
}

// CommitNotes commits and pushes version's notes as its release's commit,
// which AppLog leaves out of later notes.
func (r Repo) CommitNotes(ctx context.Context, version, notes string) error {
	if err := WriteFile(r.NotesPath(version), []byte(notes+"\n")); err != nil {
		return err
	}
	return r.CommitAndPush(ctx, "[Release] "+r.Tag(version), r.NotesFile(version))
}

// MoveOn tags commit, the build's, as version's release, pushes the tag, and
// moves the version in development on to next.
func (r Repo) MoveOn(ctx context.Context, version, commit, next string) error {
	tag := r.Tag(version)
	if err := r.PushTag(ctx, tag, commit); err != nil {
		return err
	}
	if err := r.SetVersion(next); err != nil {
		return err
	}
	return r.CommitAndPush(ctx, "[Release] Move on from "+tag+" to "+next, r.VersionFile)
}

// WriteFile writes data to path, making its folder.
func WriteFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return errors.WithStack(err)
	}
	return errors.WithStack(os.WriteFile(path, data, 0o644)) //nolint:gosec // A committed file, or its draft.
}
