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
	rel, err := appRelease(listing, "")
	require.NoError(t, err)
	assert.Equal(t, release{Tag: "v0.10.2", SHA: "ccd"}, rel, "the commit, not the tag object, and never a pre-release")
}

func TestAppRelease_ComparesVersionsAsNumbers(t *testing.T) {
	t.Parallel()
	rel, err := appRelease("aaa\trefs/tags/v0.10.0\nbbb\trefs/tags/v0.9.9\nccc\trefs/tags/v1.0.0\n", "")
	require.NoError(t, err)
	assert.Equal(t, release{Tag: "v1.0.0", SHA: "ccc"}, rel, "a lightweight tag names its commit itself")
}

func TestAppRelease_TakesThePublishedReleaseOverANewerTag(t *testing.T) {
	t.Parallel()
	listing := "aaa\trefs/tags/v0.10.0\nbbb\trefs/tags/v0.11.0\nbbc\trefs/tags/v0.11.0^{}\n"
	rel, err := appRelease(listing, "v0.10.0")
	require.NoError(t, err)
	assert.Equal(t, release{Tag: "v0.10.0", SHA: "aaa"}, rel, "v0.11.0 is tagged but not published yet")

	rel, err = appRelease(listing, "v0.11.0")
	require.NoError(t, err)
	assert.Equal(t, release{Tag: "v0.11.0", SHA: "bbc"}, rel)

	rel, err = appRelease(listing, "")
	require.NoError(t, err)
	assert.Equal(t, "v0.11.0", rel.Tag, "without GitHub's answer, the newest tag")

	_, err = appRelease(listing, "v0.12.0")
	require.Error(t, err, "a published release whose tag isn't listed")
	_, err = appRelease("aaa\trefs/tags/v0.9.0\n", "v0.9.0")
	require.Error(t, err, "a release from before the app")
}

func TestAppRelease_FailsWithoutAReleaseThatHasTheApp(t *testing.T) {
	t.Parallel()
	_, err := appRelease("aaa\trefs/tags/v0.9.0\n", "")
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
