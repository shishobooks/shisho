package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shishobooks/shisho/tools/internal/apprelease"
)

// androidRepo is a checkout with an origin, on master, whose app is
// version 0.1.0, needing Shisho 0.10.0.
func androidRepo(t *testing.T) (r apprelease.Repo, head string) {
	t.Helper()
	ctx := context.Background()
	origin, root := t.TempDir(), t.TempDir()
	_, err := apprelease.Repo{Root: origin}.Git(ctx, "init", "-q", "--bare", "-b", "master")
	require.NoError(t, err)
	r = apprelease.Repo{Root: root, Platform: apprelease.Android}
	for _, args := range [][]string{
		{"init", "-q", "-b", "master"},
		{"config", "user.name", "Test"},
		{"config", "user.email", "test@example.com"},
		{"config", "commit.gpgsign", "false"},
		{"config", "tag.gpgsign", "false"},
		{"remote", "add", "origin", origin},
	} {
		_, err := r.Git(ctx, args...)
		require.NoError(t, err)
	}
	require.NoError(t, apprelease.WriteFile(r.Path(r.InstallFile), []byte(`const val MINIMUM_SERVER_VERSION = "0.10.0"`+"\n")))
	head = commitVersion(t, r, "0.1.0")
	_, err = r.Git(ctx, "push", "-q", "origin", "master")
	require.NoError(t, err)
	return r, head
}

// commitVersion commits the app at version and returns the commit.
func commitVersion(t *testing.T, r apprelease.Repo, version string) string {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, apprelease.WriteFile(r.Path(r.VersionFile), []byte("android {\n    defaultConfig {\n        versionName = \""+version+"\"\n    }\n}\n")))
	_, err := r.Git(ctx, "add", "--all")
	require.NoError(t, err)
	_, err = r.Git(ctx, "commit", "-q", "--allow-empty", "-m", "Version "+version)
	require.NoError(t, err)
	head, err := r.Git(ctx, "rev-parse", "HEAD")
	require.NoError(t, err)
	return head
}

// tracksPlay answers as play does, with internal's and production's
// releases as given.
func tracksPlay(internal, prod string) func(http.ResponseWriter, request) {
	return func(w http.ResponseWriter, r request) {
		switch {
		case r.method == http.MethodGet && strings.HasSuffix(r.path, "/tracks/internal"):
			_, _ = io.WriteString(w, `{"track":"internal","releases":`+internal+`}`)
		case r.method == http.MethodGet && strings.HasSuffix(r.path, "/tracks/production"):
			_, _ = io.WriteString(w, `{"track":"production","releases":`+prod+`}`)
		case r.method == http.MethodDelete:
		default:
			play(w, r)
		}
	}
}

// testReleaser releases r on Play, whose builds are the commits in builds,
// with the app unchanged since any of them.
func testReleaser(c *client, r apprelease.Repo, builds map[string]string) releaser {
	lookup := func(_ context.Context, number string) (string, error) {
		if commit, ok := builds[number]; ok {
			return commit, nil
		}
		return "", errors.Errorf("no Google Play run %s", number)
	}
	return releaser{
		c: c, repo: r, build: lookup, uploadedBuild: lookup,
		changed: func(context.Context, string) (bool, error) { return false, nil },
		draft: func(context.Context, string, string) (string, error) {
			return "", errors.New("no drafting in tests")
		},
	}
}

func calls(requests []request) []string {
	var got []string
	for _, r := range requests {
		got = append(got, r.method+" "+r.path)
	}
	return got
}

func TestReleaseCheckChangesNothing(t *testing.T) {
	t.Parallel()
	r, head := androidRepo(t)
	c, _, requests := fakePlay(t, tracksPlay(`[{"versionCodes":["81"],"status":"completed"},{"versionCodes":["84"],"status":"completed"}]`, `[]`))
	require.NoError(t, testReleaser(c, r, map[string]string{"84": head}).release(context.Background(), []string{"-check"}))

	app := "/androidpublisher/v3/applications/com.shishobooks.shisho"
	assert.Equal(t, []string{
		"POST /token",
		"POST " + app + "/edits",
		"GET " + app + "/edits/edit1/tracks/internal",
		"GET " + app + "/edits/edit1/tracks/production",
		"DELETE " + app + "/edits/edit1",
	}, calls(requests()), "reads the tracks in an edit it discards")
}

func TestReleaseRefusesWhatItShouldnt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, first := androidRepo(t)
	internal := `[{"versionCodes":["84"],"status":"completed"}]`

	c, _, _ := fakePlay(t, tracksPlay(internal, `[{"name":"0.1.0","versionCodes":["84"],"status":"completed"}]`))
	err := testReleaser(c, r, map[string]string{"84": first}).release(ctx, []string{"-check"})
	require.ErrorContains(t, err, "already on production")

	c, _, _ = fakePlay(t, tracksPlay(internal, `[]`))
	rel := testReleaser(c, r, map[string]string{"84": first})
	rel.changed = func(context.Context, string) (bool, error) { return true, nil }
	err = rel.release(ctx, []string{"-check"})
	require.ErrorContains(t, err, "-build 84", "the newest build has to be master's app")

	c, _, _ = fakePlay(t, tracksPlay(`[]`, `[]`))
	err = testReleaser(c, r, nil).release(ctx, []string{"-check"})
	require.ErrorContains(t, err, "no build")

	commitVersion(t, r, "0.2.0")
	c, _, _ = fakePlay(t, tracksPlay(internal, `[]`))
	err = testReleaser(c, r, map[string]string{"84": first}).release(ctx, []string{"-check"})
	require.ErrorContains(t, err, "build 84 is version 0.1.0, not 0.2.0", "a build carries the version it was made at")
}

func TestReleaseTakesAnOlderBuildOnMaster(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, first := androidRepo(t)
	unpushed := commitVersion(t, r, "0.1.0")
	c, _, _ := fakePlay(t, tracksPlay(`[{"versionCodes":["84"],"status":"completed"}]`, `[]`))
	rel := testReleaser(c, r, map[string]string{"81": first, "83": unpushed})
	rel.changed = func(context.Context, string) (bool, error) { return true, nil }

	require.NoError(t, rel.release(ctx, []string{"-check", "-build", "81"}), "-build doesn't ask that the app is unchanged since")
	require.ErrorContains(t, rel.release(ctx, []string{"-check", "-build", "83"}), "isn't on master")
	require.ErrorContains(t, rel.release(ctx, []string{"-check", "-build", "82"}), "82")
}

func TestReleaseRefusesStrayArguments(t *testing.T) {
	t.Parallel()
	err := releaser{repo: apprelease.Repo{Root: t.TempDir(), Platform: apprelease.Android}}.release(context.Background(), []string{"-build", "82", "--", "-check"})
	require.ErrorContains(t, err, "-check", "a second -- would drop the flags after it")
}

func TestSendToProduction(t *testing.T) {
	t.Parallel()
	c, _, requests := fakePlay(t, play)
	require.NoError(t, testReleaser(c, apprelease.Repo{}, nil).sendToProduction(context.Background(), "0.1.0", "84", "- New."))

	app := "/androidpublisher/v3/applications/com.shishobooks.shisho"
	assert.Equal(t, []string{
		"POST /token",
		"POST " + app + "/edits",
		"PUT " + app + "/edits/edit1/tracks/production",
		"POST " + app + "/edits/edit1:commit",
	}, calls(requests()))
	var body map[string]any
	require.NoError(t, json.Unmarshal(requests()[2].body, &body))
	assert.Equal(t, map[string]any{
		"track": "production",
		"releases": []any{map[string]any{
			"name": "0.1.0", "versionCodes": []any{"84"}, "status": "completed",
			"releaseNotes": []any{map[string]any{"language": "en-US", "text": "- New."}},
		}},
	}, body)
	assert.Equal(t, "changesInReviewBehavior=ERROR_IF_IN_REVIEW", requests()[3].query, "never cancels a review in progress")
}

func TestARefusedReleaseSaysWhichPermission(t *testing.T) {
	t.Parallel()
	c, _, requests := fakePlay(t, failing(func(r request) bool { return r.method == http.MethodPut }, http.StatusForbidden, "The caller does not have permission"))
	err := hint(testReleaser(c, apprelease.Repo{}, nil).sendToProduction(context.Background(), "0.1.0", "84", "- New."))
	require.ErrorContains(t, err, "docs/agents/releases.md")
	last := requests()[len(requests())-1]
	assert.Equal(t, http.MethodDelete, last.method, "the edit is discarded")
}

func TestPublishNeedsTheRelease(t *testing.T) {
	t.Parallel()
	r, head := androidRepo(t)
	c, _, _ := fakePlay(t, tracksPlay(`[]`, `[{"name":"0.0.9","versionCodes":["70"],"status":"completed"}]`))
	err := testReleaser(c, r, map[string]string{"70": head}).publish(context.Background(), nil)
	require.ErrorContains(t, err, "mise android:release")
	require.ErrorContains(t, err, "no release 0.1.0")
}

func TestTracksReleases(t *testing.T) {
	t.Parallel()
	tr := track{Track: production, Releases: []release{
		{Name: "0.1.0", VersionCodes: []string{"84"}, Status: "completed"},
		{Name: "0.2.0", VersionCodes: []string{"120"}, Status: "inProgress"},
		{Name: "both", VersionCodes: []string{"90", "91"}, Status: "halted"},
	}}
	newest, code := tr.newest()
	assert.Equal(t, "120", code, "by number, not text")
	assert.Equal(t, "0.2.0", newest.Name)
	_, code = track{}.newest()
	assert.Empty(t, code)

	_, code, err := tr.named("0.1.0")
	require.NoError(t, err)
	assert.Equal(t, "84", code)
	_, _, err = tr.named("both")
	require.ErrorContains(t, err, "not one")
	_, _, err = tr.named("0.3.0")
	require.Error(t, err)
}

func TestSubmitted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c, _, _ := fakePlay(t, tracksPlay(`[]`, `[{"name":"0.1.0","versionCodes":["84"],"status":"completed"}]`))
	require.NoError(t, c.signIn(ctx))
	builds := func(_ context.Context, number string) (string, error) { return "commit-" + number, nil }
	version, number, commit, err := submitted(ctx, c, builds)
	require.NoError(t, err)
	assert.Equal(t, []string{"0.1.0", "84", "commit-84"}, []string{version, number, commit})

	c, _, _ = fakePlay(t, func(w http.ResponseWriter, r request) {
		if r.method == http.MethodGet {
			http.Error(w, `{"error":{"code":404,"message":"Track not found."}}`, http.StatusNotFound)
			return
		}
		tracksPlay(`[]`, `[]`)(w, r)
	})
	require.NoError(t, c.signIn(ctx))
	_, number, _, err = submitted(ctx, c, builds)
	require.NoError(t, err, "a track that never had a release")
	assert.Empty(t, number)
}

// Not parallel: it sets the environment.
func TestSubmittedSourceNeedsTheKey(t *testing.T) {
	t.Setenv("GOOGLE_PLAY_KEY_PATH", "")
	assert.Nil(t, submittedSource(), "no key, so the last release's tag")
}
