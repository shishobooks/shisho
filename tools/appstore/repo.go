package main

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

const (
	tagPrefix   = "ios-v"
	xcconfig    = "mobile/ios/Config/Shisho.xcconfig"
	listingDir  = "mobile/store/ios/listing"
	notesDir    = "mobile/store/ios/whats-new"
	installFile = "mobile/ios/Shisho/Core/Installation.swift"
	// App Store Connect's limit on What's New.
	maxNotes = 4000
)

var (
	marketingVersion     = regexp.MustCompile(`(?m)^MARKETING_VERSION = (\d+\.\d+\.\d+)$`)
	minimumServerVersion = regexp.MustCompile(`minimumServerVersion = "(\d+\.\d+\.\d+)"`)
)

// repo is the checkout a release is made from.
type repo struct{ root string }

func (r repo) path(name string) string { return filepath.Join(r.root, name) }

func (r repo) git(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // This tool's own arguments.
	cmd.Dir = r.root
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return "", errors.Wrapf(err, "git %s: %s", strings.Join(args, " "), strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

// ready fails unless this is a clean master that matches origin's.
func (r repo) ready(ctx context.Context) error {
	if branch, err := r.git(ctx, "branch", "--show-current"); err != nil {
		return err
	} else if branch != "master" {
		return errors.Errorf("release from master, not %s", branch)
	}
	if status, err := r.git(ctx, "status", "--porcelain"); err != nil {
		return err
	} else if status != "" {
		return errors.New("commit or remove your changes first:\n" + status)
	}
	if _, err := r.git(ctx, "fetch", "--quiet", "--tags", "origin", "master"); err != nil {
		return err
	}
	head, err := r.git(ctx, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	if remote, err := r.git(ctx, "rev-parse", "origin/master"); err != nil {
		return err
	} else if head != remote {
		return errors.New("master differs from origin's; pull or push first")
	}
	return nil
}

func (r repo) find(file string, pattern *regexp.Regexp) (string, error) {
	data, err := os.ReadFile(r.path(file))
	if err != nil {
		return "", errors.WithStack(err)
	}
	match := pattern.FindSubmatch(data)
	if match == nil {
		return "", errors.Errorf("no %s in %s", pattern, file)
	}
	return string(match[1]), nil
}

func (r repo) version() (string, error) { return r.find(xcconfig, marketingVersion) }

// minimumServer is the oldest server the app at commit works with, read from
// git rather than the checkout, which may have moved on since.
func (r repo) minimumServer(ctx context.Context, commit string) (string, error) {
	data, err := r.git(ctx, "show", commit+":"+installFile)
	if err != nil {
		return "", err
	}
	match := minimumServerVersion.FindStringSubmatch(data)
	if match == nil {
		return "", errors.Errorf("no %s in %s at %.9s", minimumServerVersion, installFile, commit)
	}
	return match[1], nil
}

func (r repo) setVersion(version string) error {
	data, err := os.ReadFile(r.path(xcconfig))
	if err != nil {
		return errors.WithStack(err)
	}
	data = marketingVersion.ReplaceAll(data, []byte("MARKETING_VERSION = "+version))
	return errors.WithStack(os.WriteFile(r.path(xcconfig), data, 0o644)) //nolint:gosec // A committed file.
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

// nextMinor is the version after this one: 0.1.0's is 0.2.0.
func nextMinor(version string) (string, error) {
	parts, err := parseVersion(version)
	return fmt.Sprintf("%d.%d.0", parts[0], parts[1]+1), err
}

// isLater says whether version a comes after b.
func isLater(a, b string) (bool, error) {
	first, err := parseVersion(a)
	if err != nil {
		return false, err
	}
	second, err := parseVersion(b)
	return slices.Compare(first[:], second[:]) > 0, err
}

// checkTag fails when tag exists on another commit. ready has fetched
// origin's.
func (r repo) checkTag(ctx context.Context, tag, commit string) error {
	if existing, err := r.git(ctx, "tag", "--list", tag); err != nil || existing == "" {
		return err
	}
	if tagged, err := r.git(ctx, "rev-parse", "refs/tags/"+tag+"^{commit}"); err != nil {
		return err
	} else if tagged != commit {
		return errors.Errorf("%s is on %.9s, not the build's %.9s", tag, tagged, commit)
	}
	return nil
}

// pushTag tags the commit, unless a run that stopped already did, and pushes
// the tag.
func (r repo) pushTag(ctx context.Context, tag, commit string) error {
	if err := r.checkTag(ctx, tag, commit); err != nil {
		return err
	}
	if existing, err := r.git(ctx, "tag", "--list", tag); err != nil {
		return err
	} else if existing == "" {
		if _, err := r.git(ctx, "tag", "-a", tag, "-m", "Release "+tag, commit); err != nil {
			return err
		}
	}
	_, err := r.git(ctx, "push", "origin", "refs/tags/"+tag)
	return err
}

// lastRelease is the newest app release's tag in ref's history, or ""
// before the first.
func (r repo) lastRelease(ctx context.Context, ref string) (string, error) {
	tags, err := r.git(ctx, "tag", "--list", tagPrefix+"*", "--sort=-v:refname", "--merged", ref)
	if err != nil {
		return "", err
	}
	first, _, _ := strings.Cut(tags, "\n")
	return first, nil
}

// appPaths are the ones `scripts/upload-changes.sh ios` builds the app for,
// less its tests: the commits What's New covers.
var appPaths = []string{"mobile/ios", ":!mobile/ios/ShishoTests", ":!mobile/ios/ShishoAPI/Tests", "app/libraries/foliate", "app/assets/fonts"}

// changes are the app's commits after a tag up to the build's commit,
// subjects and bodies.
func (r repo) changes(ctx context.Context, since, build string) (string, error) {
	return r.appLog(ctx, "--format=%s%n%n%b%n---", since, build)
}

// appLog is the app's commits after since up to until, newest first, in
// format, less release commits, such as the one moving the version on, which
// change nothing What's New would mention. Only the subject marks one, as for
// the server's changelog: git's --grep would also match a line in a body that
// quotes a release commit, and drop a real change. Neither call shows
// signatures, which log.showSignature would print among the hashes.
func (r repo) appLog(ctx context.Context, format, since, until string) (string, error) {
	list, err := r.git(ctx, append([]string{"log", "--no-show-signature", "--format=%H %s", since + ".." + until, "--"}, appPaths...)...)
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
	return r.git(ctx, append([]string{"log", "--no-show-signature", "--no-walk=unsorted", format}, commits...)...)
}

// isBuildNumber says whether ref is a TestFlight build's number rather than
// a git ref. A short hash can be all digits too, but has at least 7.
func isBuildNumber(ref string) bool {
	_, err := strconv.ParseUint(ref, 10, 64)
	return err == nil && len(ref) < 7
}

// resolve is the commit ref names, and what to call it: a build number is a
// TestFlight build, whose commit build looks up, and anything else, or a
// number that's no build, is a git commit, tag or branch.
func (r repo) resolve(ctx context.Context, ref string, build func(context.Context, string) (string, error)) (commit, name string, err error) {
	var buildErr error
	if isBuildNumber(ref) {
		if commit, buildErr = build(ctx, ref); buildErr == nil {
			return commit, "build " + ref, nil
		}
	}
	commit, err = r.git(ctx, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
	switch {
	case err == nil:
		return commit, ref, nil
	case buildErr != nil:
		return "", "", buildErr
	}
	return "", "", errors.Errorf("%s is neither a TestFlight build number nor a commit, tag or branch this clone has", ref)
}

// servers are the minimum server at the last release and at this build.
// What's New names the server only when it changed, and has to when it went
// up: one that's been out a while needs no reminder every release.
type servers struct {
	was, now string
	raised   bool
}

func newServers(was, now string) (servers, error) {
	raised, err := isLater(now, was)
	return servers{was: was, now: now, raised: raised}, err
}

// servers are the minimum server at from and at to. A commit from before
// the app had one, as a preview's range can start or end at, counts as no
// change.
func (r repo) servers(ctx context.Context, from, to string) (servers, error) {
	if has, err := r.hasInstallFile(ctx, to); err != nil || !has {
		return servers{}, err
	}
	now, err := r.minimumServer(ctx, to)
	if err != nil {
		return servers{}, err
	}
	if has, err := r.hasInstallFile(ctx, from); err != nil {
		return servers{}, err
	} else if !has {
		return servers{was: now, now: now}, nil
	}
	was, err := r.minimumServer(ctx, from)
	if err != nil {
		return servers{}, err
	}
	return newServers(was, now)
}

func (r repo) hasInstallFile(ctx context.Context, commit string) (bool, error) {
	listed, err := r.git(ctx, "ls-tree", "--name-only", commit, "--", installFile)
	return listed != "", err
}

// onMaster fails unless commit is in master's history as last fetched from
// origin, which ready fetches. A -check run doesn't fetch.
func (r repo) onMaster(ctx context.Context, commit string) error {
	if found, err := r.gitTest(ctx, "rev-parse", "--verify", "--quiet", commit+"^{commit}"); err != nil {
		return err
	} else if !found {
		return errors.Errorf("%.9s isn't in this clone; fetch origin's master", commit)
	}
	if on, err := r.gitTest(ctx, "merge-base", "--is-ancestor", commit, "origin/master"); err != nil {
		return err
	} else if !on {
		return errors.Errorf("%.9s isn't on master", commit)
	}
	return nil
}

// gitTest runs a git command that answers with its exit status: 0 for yes,
// 1 for no, and anything else for a failure, which keeps git's message.
func (r repo) gitTest(ctx context.Context, args ...string) (bool, error) {
	_, err := r.git(ctx, args...)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return false, nil
	}
	return err == nil, err
}

// appChangedSince says whether the app differs between a commit and HEAD, as
// TestFlight decides it.
func (r repo) appChangedSince(ctx context.Context, commit string) (bool, error) {
	cmd := exec.CommandContext(ctx, r.path("scripts/upload-changes.sh"), "ios", commit) //nolint:gosec // This repository's script.
	cmd.Dir = r.root
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return false, errors.WithStack(err)
	}
	return strings.TrimSpace(string(out)) != "false", nil
}

func (r repo) notesPath(version string) string {
	return r.path(filepath.Join(notesDir, version+".txt"))
}

// checkNotes fails on notes App Store Connect or the reader would reject,
// and on ones that don't say this release needs a newer server, when it does.
func checkNotes(notes string, s servers) error {
	switch {
	case strings.TrimSpace(notes) == "":
		return errors.New("What's New is empty")
	case len([]rune(notes)) > maxNotes:
		return errors.Errorf("What's New is over %d characters", maxNotes)
	case s.raised && !strings.Contains(notes, "Shisho "+s.now+" or newer"):
		return errors.Errorf("this release raises the minimum server version, so What's New has to say it needs Shisho %s or newer", s.now)
	case strings.ContainsRune(notes, 0x2014):
		return errors.New("What's New has an em dash")
	}
	return nil
}

// listing is the store's text, one file per field.
type listing struct {
	subtitle, description, keywords, promotionalText, supportURL, privacyURL string
	// marketingURL is the listing's Developer Website link: the description
	// is plain text, so it's the one place shishobooks.com can be tapped.
	marketingURL string
}

func (r repo) listing() (listing, error) {
	var l listing
	for _, f := range []struct {
		name  string
		limit int
		into  *string
	}{
		{"subtitle", 30, &l.subtitle},
		{"description", 4000, &l.description},
		{"keywords", 100, &l.keywords},
		{"promotional_text", 170, &l.promotionalText},
		{"support_url", 255, &l.supportURL},
		{"privacy_url", 255, &l.privacyURL},
		{"marketing_url", 255, &l.marketingURL},
	} {
		file := filepath.Join(listingDir, f.name+".txt")
		data, err := os.ReadFile(r.path(file))
		if err != nil {
			return l, errors.WithStack(err)
		}
		text := strings.TrimSpace(string(data))
		if n := len([]rune(text)); n == 0 || n > f.limit {
			return l, errors.Errorf("%s has %d characters; App Store Connect takes 1 to %d", file, n, f.limit)
		}
		*f.into = text
	}
	return l, nil
}
