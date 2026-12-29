package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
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
	// As the repository's own ignores the drafts.
	require.NoError(t, apprelease.WriteFile(r.Path(".gitignore"), []byte("tmp/\n")))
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

// summarized is a release as releases.list has it.
func summarized(name, state string, codes ...int) string {
	var artifacts []string
	for _, code := range codes {
		artifacts = append(artifacts, fmt.Sprintf(`{"versionCode":%d}`, code))
	}
	return fmt.Sprintf(`{"releaseName":%q,"releaseLifecycleState":"RELEASE_LIFECYCLE_STATE_%s","activeArtifacts":[%s]}`,
		name, state, strings.Join(artifacts, ","))
}

// listing answers as play does, with internal's and production's releases
// as given.
func listing(internal, prod []string) func(http.ResponseWriter, request) {
	return func(w http.ResponseWriter, r request) {
		switch {
		case r.method == http.MethodGet && strings.HasSuffix(r.path, "/tracks/internal/releases"):
			_, _ = fmt.Fprintf(w, `{"releases":[%s]}`, strings.Join(internal, ","))
		case r.method == http.MethodGet && strings.HasSuffix(r.path, "/tracks/production/releases"):
			_, _ = fmt.Fprintf(w, `{"releases":[%s]}`, strings.Join(prod, ","))
		case r.method == http.MethodDelete:
		default:
			play(w, r)
		}
	}
}

// internal84 is an internal track whose newest build is 84.
var internal84 = []string{summarized("81", "PUBLISHED", 81), summarized("84", "PUBLISHED", 84)}

// testReleaser releases r on Play, whose builds are the commits in builds,
// with the app unchanged since any of them, answering yes to every question.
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
		confirm: func(context.Context, string) bool { return true },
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
	c, _, requests := fakePlay(t, listing(internal84, nil))
	require.NoError(t, testReleaser(c, r, map[string]string{"84": head}).release(context.Background(), []string{"-check"}))

	assert.Equal(t, []string{
		"POST /token",
		"GET " + app + "/tracks/internal/releases",
		"GET " + app + "/tracks/production/releases",
	}, calls(requests()), "reads without an edit, which would cancel an upload in progress")
}

func TestReleaseRefusesWhatItShouldnt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, first := androidRepo(t)
	builds := map[string]string{"84": first}

	for _, tc := range []struct {
		name, want string
		prod       []string
	}{
		{"the version is out", "run `mise android:publish`", []string{summarized("0.1.0", "PUBLISHED", 81)}},
		{"a review is going", "in review", []string{summarized("0.0.9", "IN_REVIEW", 70)}},
		{"an approved one waits", "approved not published", []string{summarized("0.0.9", "APPROVED_NOT_PUBLISHED", 70)}},
		{"the build is out", "already on production", []string{summarized("0.0.9", "PUBLISHED", 84)}},
	} {
		c, _, _ := fakePlay(t, listing(internal84, tc.prod))
		require.ErrorContains(t, testReleaser(c, r, builds).release(ctx, []string{"-check"}), tc.want, tc.name)
	}

	c, _, _ := fakePlay(t, listing(internal84, []string{summarized("0.1.0", "NOT_APPROVED", 84), summarized("0.0.9", "PUBLISHED", 70)}))
	require.NoError(t, testReleaser(c, r, builds).release(ctx, []string{"-check"}), "a rejected release is sent again")

	c, _, _ = fakePlay(t, listing(append([]string{summarized("85", "DRAFT", 85)}, internal84...), nil))
	require.NoError(t, testReleaser(c, r, builds).release(ctx, []string{"-check"}), "the newest build testers have, not a draft")

	c, _, _ = fakePlay(t, listing(internal84, nil))
	rel := testReleaser(c, r, builds)
	rel.changed = func(context.Context, string) (bool, error) { return true, nil }
	require.ErrorContains(t, rel.release(ctx, []string{"-check"}), "-build 84", "the newest build has to be master's app")

	c, _, _ = fakePlay(t, listing(nil, nil))
	require.ErrorContains(t, testReleaser(c, r, nil).release(ctx, []string{"-check"}), "no published build")

	commitVersion(t, r, "0.2.0")
	c, _, _ = fakePlay(t, listing(internal84, nil))
	require.ErrorContains(t, testReleaser(c, r, builds).release(ctx, []string{"-check"}),
		"build 84 is version 0.1.0, not 0.2.0", "a build carries the version it was made at")
}

func TestReleaseTakesAnOlderBuildOnMaster(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, first := androidRepo(t)
	unpushed := commitVersion(t, r, "0.1.0")
	c, _, _ := fakePlay(t, listing(internal84, nil))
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

// Not parallel: it sets the editor.
func TestTheFirstRelease(t *testing.T) {
	ctx := context.Background()
	r, head := androidRepo(t)
	refused := true
	c, _, requests := fakePlay(t, func(w http.ResponseWriter, req request) {
		if isCommit(req) && refused {
			refused = false
			failing(isCommit, http.StatusBadRequest, "Precondition check failed.", "CHANGES_ALREADY_IN_REVIEW")(w, req)
			return
		}
		listing(internal84, nil)(w, req)
	})
	rel := testReleaser(c, r, map[string]string{"84": head})

	t.Setenv("EDITOR", "true")
	require.ErrorContains(t, rel.release(ctx, nil), "can't be empty", "no release before it to draft from, so the file starts empty")

	t.Setenv("EDITOR", `printf '%s\n' '- New.' >`)
	err := releaseHint(rel.release(ctx, nil))
	require.ErrorContains(t, err, "run `mise android:release` again", "not an upload's advice")
	assert.NotContains(t, err.Error(), "next upload")
	notes, err := r.Git(ctx, "show", "origin/master:"+r.NotesFile("0.1.0"))
	require.NoError(t, err)
	assert.Equal(t, "- New.", notes, "committed before Play's commit")

	// Only what was committed, as from another checkout.
	require.NoError(t, os.RemoveAll(r.Path(r.DraftDir)))
	t.Setenv("EDITOR", "true")
	require.NoError(t, rel.release(ctx, nil), "a run again picks up the committed notes")
	log, err := r.Git(ctx, "log", "--format=%s", "origin/master")
	require.NoError(t, err)
	assert.Equal(t, "[Release] android-v0.1.0\nVersion 0.1.0", log, "one release commit")

	var sent []map[string]any
	for _, req := range requests() {
		if req.method == http.MethodPut {
			var body map[string]any
			require.NoError(t, json.Unmarshal(req.body, &body))
			sent = append(sent, body)
		}
	}
	require.Len(t, sent, 2)
	assert.Equal(t, sent[0], sent[1])
	releases, _ := sent[1]["releases"].([]any)
	require.Len(t, releases, 1)
	sentRelease, _ := releases[0].(map[string]any)
	assert.Equal(t, []any{map[string]any{"language": "en-US", "text": "- New."}}, sentRelease["releaseNotes"])
}

func TestSendToProduction(t *testing.T) {
	t.Parallel()
	c, _, requests := fakePlay(t, listing(nil, nil))
	unsent, err := testReleaser(c, apprelease.Repo{}, nil).sendToProduction(context.Background(), "0.1.0", "84", "- New.")
	require.NoError(t, err)
	assert.False(t, unsent)

	assert.Equal(t, []string{
		"POST /token",
		"GET " + app + "/tracks/production/releases",
		"POST " + app + "/edits",
		"PUT " + app + "/edits/edit1/tracks/production",
		"POST " + app + "/edits/edit1:commit",
	}, calls(requests()), "signs in again and checks production again, as editing the notes takes a while")
	var body map[string]any
	require.NoError(t, json.Unmarshal(requests()[3].body, &body))
	assert.Equal(t, map[string]any{
		"track": "production",
		"releases": []any{map[string]any{
			"name": "0.1.0", "versionCodes": []any{"84"}, "status": "completed",
			"releaseNotes": []any{map[string]any{"language": "en-US", "text": "- New."}},
		}},
	}, body)
	assert.Equal(t, "changesInReviewBehavior=ERROR_IF_IN_REVIEW", requests()[4].query, "never cancels a review in progress")
}

func TestAfterARejectionTheReleaseIsSentByHand(t *testing.T) {
	t.Parallel()
	c, _, requests := fakePlay(t, func(w http.ResponseWriter, r request) {
		if isCommit(r) && !strings.Contains(r.query, "changesNotSentForReview") {
			failing(isCommit, http.StatusBadRequest, "Changes cannot be sent for review automatically. Please set the query parameter changesNotSentForReview to true.")(w, r)
			return
		}
		listing(nil, nil)(w, r)
	})
	unsent, err := testReleaser(c, apprelease.Repo{}, nil).sendToProduction(context.Background(), "0.1.0", "84", "- New.")
	require.NoError(t, err)
	assert.True(t, unsent)
	last := requests()[len(requests())-1]
	assert.Equal(t, "POST "+app+"/edits/edit1:commit", last.method+" "+last.path, "the same edit, not a discarded one")
	assert.Contains(t, last.query, "changesNotSentForReview=true")
}

// Not parallel: it sets the editor.
func TestReleaseChecksAgainBeforeSending(t *testing.T) {
	ctx := context.Background()
	t.Setenv("EDITOR", `printf '%s\n' '- New.' >`)
	for _, tc := range []struct {
		name, want string
		changed    bool
		prod       []string
	}{
		{"a merge the push brought in", "while you edited the notes", true, nil},
		{"a release sent meanwhile", "in review", false, []string{summarized("0.0.9", "IN_REVIEW", 70)}},
	} {
		r, head := androidRepo(t)
		reads := 0
		c, _, requests := fakePlay(t, func(w http.ResponseWriter, req request) {
			prod := []string(nil)
			if strings.HasSuffix(req.path, "/tracks/production/releases") {
				if reads++; reads > 1 {
					prod = tc.prod
				}
			}
			listing(internal84, prod)(w, req)
		})
		rel := testReleaser(c, r, map[string]string{"84": head})
		checks := 0
		rel.changed = func(context.Context, string) (bool, error) {
			checks++
			return tc.changed && checks > 1, nil
		}
		require.ErrorContains(t, rel.release(ctx, nil), tc.want, tc.name)
		for _, req := range requests() {
			assert.NotEqual(t, http.MethodPut, req.method, tc.name)
		}
	}
}

func TestAListAtPlaysLimitIsRefused(t *testing.T) {
	t.Parallel()
	var full []string
	for i := range listLimit {
		full = append(full, summarized("0.0."+strconv.Itoa(i), "NOT_APPROVED", 100+i))
	}
	c, _, _ := fakePlay(t, listing(nil, full))
	require.NoError(t, c.signIn(context.Background()))
	_, err := releases(context.Background(), c, production)
	require.ErrorContains(t, err, "some may be missing", "a published release could be among the ones left out")
}

func TestARefusedReleaseSaysWhichPermission(t *testing.T) {
	t.Parallel()
	c, _, requests := fakePlay(t, failing(func(r request) bool { return r.method == http.MethodPut }, http.StatusForbidden, "The caller does not have permission"))
	_, err := testReleaser(c, apprelease.Repo{}, nil).sendToProduction(context.Background(), "0.1.0", "84", "- New.")
	err = releaseHint(err)
	require.ErrorContains(t, err, "docs/agents/releases.md")
	last := requests()[len(requests())-1]
	assert.Equal(t, http.MethodDelete, last.method, "the edit is discarded")
}

func TestPublishTagsThePublishedBuild(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, head := androidRepo(t)
	c, _, _ := fakePlay(t, listing(nil, []string{summarized("0.1.0", "PUBLISHED", 84)}))
	require.NoError(t, testReleaser(c, r, map[string]string{"84": head}).publish(ctx, nil))

	tagged, err := r.Git(ctx, "ls-remote", "origin", "refs/tags/android-v0.1.0^{}")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(tagged, head))
	log, err := r.Git(ctx, "log", "-1", "--format=%s", "origin/master")
	require.NoError(t, err)
	assert.Equal(t, "[Release] Move on from android-v0.1.0 to 0.2.0", log)
	data, err := os.ReadFile(r.Path(r.VersionFile))
	require.NoError(t, err)
	assert.Contains(t, string(data), `        versionName = "0.2.0"`)
}

func TestPublishNeedsOnePublishedRelease(t *testing.T) {
	t.Parallel()
	r, head := androidRepo(t)
	for _, tc := range []struct {
		name, want string
		prod       []string
	}{
		{"none", "mise android:release", []string{summarized("0.0.9", "PUBLISHED", 70)}},
		{"in review", "in review, not published", []string{summarized("0.1.0", "IN_REVIEW", 84)}},
		{"two", "2 published releases", []string{summarized("0.1.0", "PUBLISHED", 84), summarized("0.1.0", "PUBLISHED", 85)}},
	} {
		c, _, _ := fakePlay(t, listing(nil, tc.prod))
		require.ErrorContains(t, testReleaser(c, r, map[string]string{"84": head}).publish(context.Background(), nil), tc.want, tc.name)
	}
}

func TestNewest(t *testing.T) {
	t.Parallel()
	var list []summary
	require.NoError(t, json.Unmarshal([]byte("["+strings.Join([]string{
		summarized("0.1.0", "PUBLISHED", 84),
		summarized("0.3.0", "NOT_APPROVED", 130),
		summarized("0.2.0", "IN_REVIEW", 120),
	}, ",")+"]"), &list))
	_, code := newest(list)
	assert.Equal(t, "130", code, "by number, not text")
	found, code := newest(list, inReview, published)
	assert.Equal(t, "120", code)
	assert.Equal(t, "0.2.0", found.Name)
	assert.Equal(t, "in review", found.state())
	_, code = newest(nil)
	assert.Empty(t, code)
}

func TestSubmitted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	builds := func(_ context.Context, number string) (string, error) { return "commit-" + number, nil }
	c, _, _ := fakePlay(t, listing(nil, []string{summarized("0.1.0", "PUBLISHED", 84), summarized("0.2.0", "NOT_APPROVED", 90)}))
	require.NoError(t, c.signIn(ctx))
	version, number, commit, err := submitted(ctx, c, builds)
	require.NoError(t, err)
	assert.Equal(t, []string{"0.1.0", "84", "commit-84"}, []string{version, number, commit}, "not the rejected one")

	c, _, _ = fakePlay(t, func(w http.ResponseWriter, _ request) {
		http.Error(w, `{"error":{"code":404,"message":"Track not found."}}`, http.StatusNotFound)
	})
	require.NoError(t, c.signIn(ctx))
	_, number, _, err = submitted(ctx, c, builds)
	require.NoError(t, err, "a track that never had a release")
	assert.Empty(t, number)
}

// Not parallel: it sets the environment.
func TestSubmittedSourceNeedsTheKey(t *testing.T) {
	t.Setenv("GOOGLE_PLAY_KEY_PATH", "")
	assert.Nil(t, submittedSource(nil), "no key, so the last release's tag")
}
