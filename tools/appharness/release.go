package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/pkg/errors"
)

// A run with `-server release` runs the checkout's flows, and so its app,
// against a server built from the newest Shisho release instead of the
// checkout's: an App Store copy of the app meets servers their owners
// haven't upgraded, so anything it needs from a newer server is behind a
// capability, and hidden where one isn't listed (ADR 0020). It takes the
// release check, a few flows (capabilities.go), unless told to take every
// flow; the signoff runs it after every flow against the checkout's
// server.

// firstAppRelease is the first release with the app's Device surface: no
// older server can sign the app in.
const firstAppRelease = "v0.10.0"

// releaseServersKept is how long a release's server, built once, stays
// cached once nothing uses it.
const releaseServersKept = 30 * 24 * time.Hour

// release is a Shisho release: its tag, and the commit it points at.
type release struct {
	Tag, SHA string
}

func (r release) String() string {
	return fmt.Sprintf("%s (%s)", r.Tag, short(r.SHA))
}

// releaseTagRE matches a release's tag, never a pre-release's.
var releaseTagRE = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)

// appRelease resolves the published release from git's "SHA ref" lines.
// Only local runs can fall back to the newest tag. A release workflow
// validates its own tag before publishing it.
func appRelease(listing, published string, requirePublished bool) (release, error) {
	if requirePublished && published == "" {
		return release{}, errors.New("GitHub didn't identify the latest published release")
	}
	commits := map[string]string{}
	for line := range strings.Lines(listing) {
		sha, ref, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if !ok {
			sha, ref, ok = strings.Cut(strings.TrimSpace(line), " ")
		}
		tag, isTag := strings.CutPrefix(ref, "refs/tags/")
		if !ok || !isTag {
			continue
		}
		if peeled, ok := strings.CutSuffix(tag, "^{}"); ok {
			commits[peeled] = sha
		} else if _, seen := commits[tag]; !seen {
			commits[tag] = sha
		}
	}
	if published != "" {
		sha, ok := commits[published]
		switch {
		case !ok:
			return release{}, errors.Errorf("the latest release, %s, has no tag on origin", published)
		case !releaseTagRE.MatchString(published) || versionLess(published[1:], firstAppRelease[1:]):
			return release{}, errors.Errorf("the latest release, %s, is from before %s, the first with the app's Device surface", published, firstAppRelease)
		}
		return release{Tag: published, SHA: sha}, nil
	}
	var newest release
	for tag, sha := range commits {
		if !releaseTagRE.MatchString(tag) || versionLess(tag[1:], firstAppRelease[1:]) {
			continue
		}
		if newest.Tag == "" || versionLess(newest.Tag[1:], tag[1:]) {
			newest = release{Tag: tag, SHA: sha}
		}
	}
	if newest.Tag == "" {
		return release{}, errors.Errorf("no release tag from %s on, the first with the app's Device surface; fetch the tags (git fetch --tags)", firstAppRelease)
	}
	return newest, nil
}

// findAppRelease returns the release GitHub marks the latest, the newest
// one published, which a release's own run, still validating its tag, never
// is. Its commit comes from origin's tags, so a release that just shipped
// is the target before this checkout fetches its tag. When GitHub can't
// answer, local runs take the newest tag from origin or this checkout.
func findAppRelease(ctx context.Context, root string) (release, error) {
	// Bounded, so a network that's gone, or a prompt for a key's passphrase,
	// falls back rather than hanging the run.
	asking, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	listing, err := git(asking, root, "ls-remote", "--tags", "origin", "refs/tags/v*")
	if err != nil {
		fmt.Fprintln(logOut(ctx), "appharness: couldn't list origin's tags, so using this checkout's:", err)
		if listing, err = git(ctx, root, "show-ref", "--tags", "-d"); err != nil {
			return release{}, err
		}
	}
	latest, err := gh(asking, "api", "repos/{owner}/{repo}/releases/latest", "--jq", ".tag_name")
	if err != nil {
		fmt.Fprintln(logOut(ctx), "appharness: couldn't ask GitHub for the latest release:", err)
		latest = nil
	}
	return appRelease(listing, strings.TrimSpace(string(latest)), os.Getenv("GITHUB_ACTIONS") == "true")
}

// releaseServer returns the path to the server built from rel, building it
// the first time: the release's tree, from git, into a cache folder of its
// own, since nothing in it changes.
func releaseServer(ctx context.Context, root string, rel release) (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", errors.WithStack(err)
	}
	dir := filepath.Join(cache, "shisho-appharness", "servers")
	binary := filepath.Join(dir, rel.SHA)
	defer pruneReleaseServers(dir, rel.SHA, time.Now())
	if _, err := os.Stat(binary); err == nil {
		now := time.Now()
		_ = os.Chtimes(binary, now, now)
		return binary, nil
	}
	if err := fetchCommit(ctx, root, rel); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", errors.WithStack(err)
	}
	src, err := os.MkdirTemp(dir, rel.Tag+"-")
	if err != nil {
		return "", errors.WithStack(err)
	}
	defer os.RemoveAll(src)
	fmt.Fprintf(logOut(ctx), "appharness: building the server from %s\n", rel)
	if err := extractTree(ctx, root, rel.SHA, src); err != nil {
		return "", err
	}
	built := filepath.Join(src, "shisho")
	build := exec.CommandContext(ctx, "go", "build", "-buildvcs=false", "-o", built, "./cmd/api")
	build.Dir = src
	// The release builds on its own, outside any workspace this checkout is in.
	build.Env = append(os.Environ(), "GOWORK=off")
	build.Stdout, build.Stderr = logOut(ctx), logOut(ctx)
	if err := build.Run(); err != nil {
		return "", errors.Wrapf(err, "build the server from %s", rel)
	}
	// Renamed into place whole, so a run going at once never starts half a
	// binary.
	if err := os.Rename(built, binary); err != nil {
		return "", errors.WithStack(err)
	}
	return binary, nil
}

// fetchCommit fetches rel's commit when the checkout doesn't have it. A
// shallow clone, as CI's checkouts are, fetches only that commit.
func fetchCommit(ctx context.Context, root string, rel release) error {
	if _, err := git(ctx, root, "cat-file", "-e", rel.SHA+"^{commit}"); err == nil {
		return nil
	}
	args := []string{"fetch", "--quiet", "--no-tags", "origin", "refs/tags/" + rel.Tag}
	if shallow, err := git(ctx, root, "rev-parse", "--is-shallow-repository"); err == nil && strings.TrimSpace(shallow) == "true" {
		args = append(args, "--depth=1")
	}
	if _, err := git(ctx, root, args...); err != nil {
		return errors.Wrapf(err, "fetch %s", rel.Tag)
	}
	return nil
}

// extractTree writes the files of commit's tree into dir.
func extractTree(ctx context.Context, root, commit, dir string) error {
	archive := exec.CommandContext(ctx, "git", "archive", "--format=tar", commit)
	archive.Dir = root
	extract := exec.CommandContext(ctx, "tar", "-xf", "-", "-C", dir)
	pipe, err := archive.StdoutPipe()
	if err != nil {
		return errors.WithStack(err)
	}
	extract.Stdin = pipe
	var archiveErr, extractErr strings.Builder
	archive.Stderr, extract.Stderr = &archiveErr, &extractErr
	if err := extract.Start(); err != nil {
		return errors.WithStack(err)
	}
	if err := archive.Run(); err != nil {
		_ = extract.Wait()
		return errors.Wrapf(err, "git archive %s: %s", short(commit), strings.TrimSpace(archiveErr.String()))
	}
	if err := extract.Wait(); err != nil {
		return errors.Wrapf(err, "extract %s: %s", short(commit), strings.TrimSpace(extractErr.String()))
	}
	return nil
}

// pruneReleaseServers removes the cached servers other than keep that no
// run has used for releaseServersKept.
func pruneReleaseServers(dir, keep string, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		info, err := entry.Info()
		if err == nil && entry.Name() != keep && now.Sub(info.ModTime()) > releaseServersKept {
			_ = os.RemoveAll(filepath.Join(dir, entry.Name()))
		}
	}
}

// serverSources lists, relative to root, the folders the server is built
// from (cmd/api and the packages it imports from this module) and go.mod and
// go.sum, asking Go rather than keeping a list that could miss a new
// package.
func serverSources(ctx context.Context, root string) ([]string, error) {
	cmd := exec.CommandContext(ctx, "go", "list", "-deps", "-f", "{{if not .Standard}}{{.Dir}}{{end}}", "./cmd/api")
	cmd.Dir = root
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, errors.Wrapf(err, "go list: %s", strings.TrimSpace(stderr.String()))
	}
	base, err := filepath.Abs(root)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	if resolved, err := filepath.EvalSymlinks(base); err == nil {
		base = resolved
	}
	sources := []string{"go.mod", "go.sum"}
	for dir := range strings.Lines(string(out)) {
		dir = strings.TrimSpace(dir)
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			dir = resolved
		}
		// Packages from the module cache are pinned by go.sum.
		if rel, err := filepath.Rel(base, dir); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
			sources = append(sources, filepath.ToSlash(rel))
		}
	}
	return sources, nil
}

// notBuiltIn are files in the server's folders that aren't built into it.
var notBuiltIn = []string{":(exclude,glob)**/*_test.go", ":(exclude,glob)**/testdata/**", ":(exclude,glob)**/*.md"}

// changedSince reports whether any of sources, other than tests and notes,
// differs between commit and HEAD.
func changedSince(ctx context.Context, root, commit string, sources []string) (bool, error) {
	args := append(append([]string{"diff", "--quiet", commit, "HEAD", "--"}, sources...), notBuiltIn...)
	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // A release's commit and the server's own folders.
	cmd.Dir = root
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return true, nil
	}
	return false, errors.Wrap(err, "git diff")
}

// sameServerAsRelease reports whether HEAD's server is built from the same
// code as rel's.
func sameServerAsRelease(ctx context.Context, root string, rel release) (bool, error) {
	// A Go workspace can build this checkout's server from code outside it,
	// which the comparison can't see, so it never counts as the same.
	if work, err := goEnv(ctx, root, "GOWORK"); err != nil || (work != "" && work != "off") {
		return false, err
	}
	if err := fetchCommit(ctx, root, rel); err != nil {
		return false, err
	}
	sources, err := serverSources(ctx, root)
	if err != nil {
		return false, err
	}
	changed, err := changedSince(ctx, root, rel.SHA, sources)
	if err != nil {
		return false, err
	}
	return !changed, nil
}

// goEnv returns a Go environment setting as root's builds see it.
func goEnv(ctx context.Context, root, name string) (string, error) {
	cmd := exec.CommandContext(ctx, "go", "env", name)
	cmd.Dir = root
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), errors.Wrapf(err, "go env %s", name)
}
