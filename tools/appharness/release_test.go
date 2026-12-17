package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAppRelease_TakesTheHighestStableTagFromTheFirstWithTheApp(t *testing.T) {
	t.Parallel()
	// As `git ls-remote --tags` prints them: an annotated tag's own object,
	// then the commit it points at.
	listing := "aaa\trefs/tags/v0.9.0\n" +
		"aab\trefs/tags/v0.9.0^{}\n" +
		"bbb\trefs/tags/v0.10.0\n" +
		"bbc\trefs/tags/v0.10.0^{}\n" +
		"ccc\trefs/tags/v0.10.2\n" +
		"ccd\trefs/tags/v0.10.2^{}\n" +
		"ddd\trefs/tags/v0.11.0-rc.1\n" +
		"dde\trefs/tags/v0.11.0-rc.1^{}\n" +
		"eee\trefs/tags/v0.2.0\n" +
		"fff\trefs/tags/v0.10.1\n"
	rel, err := appRelease(listing, "", false)
	require.NoError(t, err)
	assert.Equal(t, release{Tag: "v0.10.2", SHA: "ccd"}, rel, "the commit, not the tag object, and never a pre-release")
}

func TestAppRelease_ComparesVersionsAsNumbers(t *testing.T) {
	t.Parallel()
	rel, err := appRelease("aaa\trefs/tags/v0.10.0\nbbb\trefs/tags/v0.9.9\nccc\trefs/tags/v1.0.0\n", "", false)
	require.NoError(t, err)
	assert.Equal(t, release{Tag: "v1.0.0", SHA: "ccc"}, rel, "a lightweight tag names its commit itself")
}

func TestAppRelease_TakesThePublishedReleaseOverANewerTag(t *testing.T) {
	t.Parallel()
	listing := "aaa\trefs/tags/v0.10.0\nbbb\trefs/tags/v0.11.0\nbbc\trefs/tags/v0.11.0^{}\n"
	rel, err := appRelease(listing, "v0.10.0", true)
	require.NoError(t, err)
	assert.Equal(t, release{Tag: "v0.10.0", SHA: "aaa"}, rel, "v0.11.0 is tagged but not published yet")

	rel, err = appRelease(listing, "v0.11.0", false)
	require.NoError(t, err)
	assert.Equal(t, release{Tag: "v0.11.0", SHA: "bbc"}, rel)

	rel, err = appRelease(listing, "", false)
	require.NoError(t, err)
	assert.Equal(t, "v0.11.0", rel.Tag, "without GitHub's answer, the newest tag")

	_, err = appRelease(listing, "", true)
	require.Error(t, err, "CI must not test the unpublished candidate against itself if the release lookup fails")

	_, err = appRelease(listing, "v0.12.0", false)
	require.Error(t, err, "a published release whose tag isn't listed")
	_, err = appRelease("aaa\trefs/tags/v0.9.0\n", "v0.9.0", false)
	require.Error(t, err, "a release from before the app")
}

func TestAppRelease_FailsWithoutAReleaseThatHasTheApp(t *testing.T) {
	t.Parallel()
	_, err := appRelease("aaa\trefs/tags/v0.9.0\n", "", false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), firstAppRelease)
}

func TestOffersEnv_SaysForEachOfTheAppsCapabilitiesWhetherTheServerListsIt(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"OFFERS_PAGE_LISTS=true", "OFFERS_EDIT_METADATA=false"},
		offersEnv([]string{"page_lists", "edit_metadata"}, []string{"page_lists", "something_else"}))
}

func TestReleaseServerCache_KeepsTheOneInUseAndDropsOldOthers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, name := range []string{"current", "recent", "old"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), nil, 0o600))
	}
	old := time.Now().Add(-releaseServersKept - time.Hour)
	for _, name := range []string{"current", "old"} {
		require.NoError(t, os.Chtimes(filepath.Join(dir, name), old, old))
	}
	pruneReleaseServers(dir, "current", time.Now())
	for name, kept := range map[string]bool{"current": true, "recent": true, "old": false} {
		_, err := os.Stat(filepath.Join(dir, name))
		assert.Equal(t, kept, err == nil, name)
	}
}

// A shallow clone, as CI's checkouts are, has only its own commit, so the
// release's is fetched before its tree is written out.
func TestReleaseTree_FetchesTheReleaseIntoAShallowClone(t *testing.T) {
	t.Parallel()
	upstream := t.TempDir()
	gitIn := func(dir string, args ...string) string {
		t.Helper()
		out, err := git(t.Context(), dir, args...)
		require.NoError(t, err)
		return strings.TrimSpace(out)
	}
	gitIn(upstream, "init", "-q", "-b", "master", ".")
	gitIn(upstream, "config", "user.email", "test@example.com")
	gitIn(upstream, "config", "user.name", "test")
	gitIn(upstream, "config", "commit.gpgsign", "false")
	gitIn(upstream, "config", "tag.gpgsign", "false")
	require.NoError(t, os.WriteFile(filepath.Join(upstream, "server.txt"), []byte("released"), 0o600))
	gitIn(upstream, "add", ".")
	gitIn(upstream, "commit", "-q", "-m", "release")
	gitIn(upstream, "tag", "-a", "v0.10.0", "-m", "v0.10.0")
	rel := release{Tag: "v0.10.0", SHA: gitIn(upstream, "rev-parse", "HEAD")}
	require.NoError(t, os.WriteFile(filepath.Join(upstream, "server.txt"), []byte("since"), 0o600))
	gitIn(upstream, "commit", "-q", "-am", "since")

	clone := filepath.Join(t.TempDir(), "clone")
	gitIn(upstream, "clone", "-q", "--depth=1", "--no-tags", "file://"+upstream, clone)
	_, err := git(t.Context(), clone, "cat-file", "-e", rel.SHA+"^{commit}")
	require.Error(t, err, "the clone starts without the release")

	require.NoError(t, fetchCommit(t.Context(), clone, rel))
	tree := t.TempDir()
	require.NoError(t, extractTree(t.Context(), clone, rel.SHA, tree))
	data, err := os.ReadFile(filepath.Join(tree, "server.txt")) //nolint:gosec // The test's own folder.
	require.NoError(t, err)
	assert.Equal(t, "released", string(data))
	assert.Equal(t, "true", gitIn(clone, "rev-parse", "--is-shallow-repository"), "the clone stays shallow")
}

// The server is built from cmd/api and what it imports here, and from
// go.mod and go.sum, and from nothing the app or the docs hold.
func TestServerSources_AreWhatTheServerIsBuiltFrom(t *testing.T) {
	t.Parallel()
	sources, err := serverSources(t.Context(), "../..")
	require.NoError(t, err)
	assert.Contains(t, sources, "cmd/api")
	assert.Contains(t, sources, "pkg/shishoapp")
	assert.Contains(t, sources, "go.mod")
	assert.Contains(t, sources, "go.sum")
	for _, source := range sources {
		assert.False(t, strings.HasPrefix(source, "mobile") || strings.HasPrefix(source, "tools") || strings.HasPrefix(source, "website"), source)
	}
}

// A change to the server since the release makes the release check worth
// running; one only to the app or the docs leaves the same server.
func TestChangedSince_LooksOnlyAtTheGivenSources(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	gitIn := func(args ...string) string {
		t.Helper()
		out, err := git(t.Context(), repo, args...)
		require.NoError(t, err)
		return strings.TrimSpace(out)
	}
	write := func(path, text string) {
		t.Helper()
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(repo, path)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(repo, path), []byte(text), 0o600))
		gitIn("add", path)
		gitIn("commit", "-q", "-m", path)
	}
	gitIn("init", "-q", "-b", "master", ".")
	gitIn("config", "user.email", "test@example.com")
	gitIn("config", "user.name", "test")
	gitIn("config", "commit.gpgsign", "false")
	write("pkg/server/server.go", "v1")
	released := gitIn("rev-parse", "HEAD")
	sources := []string{"pkg/server", "go.mod"}

	write("mobile/app.swift", "new screen")
	changed, err := changedSince(t.Context(), repo, released, sources)
	require.NoError(t, err)
	assert.False(t, changed)

	// Tests and notes beside the server's code aren't built into it.
	write("pkg/server/server_test.go", "a test")
	write("pkg/server/testdata/fixture.json", "{}")
	write("pkg/server/AGENTS.md", "notes")
	changed, err = changedSince(t.Context(), repo, released, sources)
	require.NoError(t, err)
	assert.False(t, changed)

	write("pkg/server/server.go", "v2")
	changed, err = changedSince(t.Context(), repo, released, sources)
	require.NoError(t, err)
	assert.True(t, changed)
}
