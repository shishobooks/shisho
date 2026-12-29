package apprelease

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func iosRepo(root string) Repo { return Repo{Root: root, Platform: IOS} }

// testRepo is a checkout with an origin, on master, with one commit.
func testRepo(t *testing.T) (r Repo, head string) {
	t.Helper()
	ctx := context.Background()
	origin, root := t.TempDir(), t.TempDir()
	_, err := iosRepo(origin).Git(ctx, "init", "-q", "--bare", "-b", "master")
	require.NoError(t, err)
	r = iosRepo(root)
	for _, args := range [][]string{
		{"init", "-q", "-b", "master"},
		{"config", "user.name", "Test"},
		{"config", "user.email", "test@example.com"},
		{"config", "commit.gpgsign", "false"},
		{"config", "tag.gpgsign", "false"},
		{"remote", "add", "origin", origin},
		{"commit", "-q", "--allow-empty", "-m", "First"},
		{"push", "-q", "origin", "master"},
	} {
		_, err := r.Git(ctx, args...)
		require.NoError(t, err)
	}
	head, err = r.Git(ctx, "rev-parse", "HEAD")
	require.NoError(t, err)
	return r, head
}

func TestPushTag(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, commit := testRepo(t)
	_, err := r.Git(ctx, "commit", "-q", "--allow-empty", "-m", "Second")
	require.NoError(t, err)

	require.NoError(t, r.PushTag(ctx, "ios-v0.1.0", commit))
	require.NoError(t, r.PushTag(ctx, "ios-v0.1.0", commit), "a run again finds it done")
	remote, err := r.Git(ctx, "ls-remote", "origin", "refs/tags/ios-v0.1.0^{}")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(remote, commit), "the build's commit is tagged, not HEAD")

	head, err := r.Git(ctx, "rev-parse", "HEAD")
	require.NoError(t, err)
	require.ErrorContains(t, r.CheckTag(ctx, "ios-v0.1.0", head), "ios-v0.1.0")
	last, err := r.LastRelease(ctx, "HEAD")
	require.NoError(t, err)
	assert.Equal(t, "ios-v0.1.0", last)
}

func TestCommitAndPush(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, _ := testRepo(t)
	require.NoError(t, WriteFile(r.Path("notes.txt"), []byte("- New.\n")))
	require.NoError(t, r.CommitAndPush(ctx, "[Release] ios-v0.1.0", "notes.txt"))
	require.NoError(t, r.Ready(ctx))
	head, err := r.Git(ctx, "rev-parse", "HEAD")
	require.NoError(t, err)
	require.NoError(t, r.CommitAndPush(ctx, "[Release] ios-v0.1.0", "notes.txt"), "a run again makes no second commit")
	again, err := r.Git(ctx, "rev-parse", "HEAD")
	require.NoError(t, err)
	assert.Equal(t, head, again)

	require.NoError(t, WriteFile(r.Path("stray.txt"), nil))
	require.ErrorContains(t, r.Ready(ctx), "stray.txt")
}

func TestCommitAndPushAfterMasterMoved(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, _ := testRepo(t)
	origin, err := r.Git(ctx, "remote", "get-url", "origin")
	require.NoError(t, err)
	other := iosRepo(t.TempDir())
	for _, args := range [][]string{
		{"clone", "-q", origin, "."},
		{"-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false",
			"commit", "-q", "--allow-empty", "-m", "Merged meanwhile"},
		{"push", "-q", "origin", "master"},
	} {
		_, err := other.Git(ctx, args...)
		require.NoError(t, err)
	}

	require.NoError(t, WriteFile(r.Path("notes.txt"), []byte("- New.\n")))
	require.NoError(t, r.CommitAndPush(ctx, "[Release] ios-v0.1.0", "notes.txt"))
	require.NoError(t, r.Ready(ctx), "master matches origin's again")
	log, err := r.Git(ctx, "log", "--format=%s", "origin/master")
	require.NoError(t, err)
	assert.Equal(t, "[Release] ios-v0.1.0\nMerged meanwhile\nFirst", log)
}

func TestOnMaster(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, first := testRepo(t)
	_, err := r.Git(ctx, "commit", "-q", "--allow-empty", "-m", "Not pushed")
	require.NoError(t, err)
	unpushed, err := r.Git(ctx, "rev-parse", "HEAD")
	require.NoError(t, err)

	require.NoError(t, r.OnMaster(ctx, first), "a commit of origin's master")
	require.ErrorContains(t, r.OnMaster(ctx, unpushed), "isn't on master", "master as origin has it, not this checkout's")
	require.ErrorContains(t, r.OnMaster(ctx, strings.Repeat("ab", 20)), "fetch", "a commit this clone doesn't have")

	alone := iosRepo(t.TempDir())
	for _, args := range [][]string{
		{"init", "-q", "-b", "master"},
		{"-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "First"},
	} {
		_, err := alone.Git(ctx, args...)
		require.NoError(t, err)
	}
	head, err := alone.Git(ctx, "rev-parse", "HEAD")
	require.NoError(t, err)
	require.ErrorContains(t, alone.OnMaster(ctx, head), "origin/master", "git's own word on a clone with no origin")
}

func TestDraftsAreTheBuilds(t *testing.T) {
	t.Parallel()
	r := iosRepo(t.TempDir())
	assert.NotEqual(t, r.DraftPath("0.2.0", "82"), r.DraftPath("0.2.0", "85"), "a draft for one build isn't another's")
}

func TestMinimumServerAtTheBuild(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, _ := testRepo(t)
	commit := func(server string) string {
		t.Helper()
		require.NoError(t, WriteFile(r.Path(IOS.InstallFile), []byte(`static let minimumServerVersion = "`+server+`"`)))
		_, err := r.Git(ctx, "add", "--", IOS.InstallFile)
		require.NoError(t, err)
		_, err = r.Git(ctx, "commit", "-q", "-m", "Need "+server)
		require.NoError(t, err)
		head, err := r.Git(ctx, "rev-parse", "HEAD")
		require.NoError(t, err)
		return head
	}
	built := commit("0.10.0")
	commit("0.11.0")
	server, err := r.MinimumServer(ctx, built)
	require.NoError(t, err)
	assert.Equal(t, "0.10.0", server, "what the build needs, not master's newer app")
}

func TestChangesStopAtTheBuild(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, _ := testRepo(t)
	_, err := r.Git(ctx, "tag", "ios-v0.1.0")
	require.NoError(t, err)
	built := appCommit(t, r, "mobile/ios/Shisho/A.swift", "In the build")
	appCommit(t, r, "mobile/ios/Shisho/B.swift", "After the build")

	changes, err := r.Changes(ctx, "ios-v0.1.0", built)
	require.NoError(t, err)
	assert.Contains(t, changes, "In the build")
	assert.NotContains(t, changes, "After the build")
}

func TestChangesLeaveOutReleaseCommits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, _ := testRepo(t)
	_, err := r.Git(ctx, "tag", "ios-v0.1.0")
	require.NoError(t, err)
	appCommit(t, r, "mobile/ios/Config/Shisho.IOS.VersionFile", "[Release] Move on from ios-v0.1.0 to 0.2.0")
	appCommit(t, r, "mobile/ios/Shisho/B.swift", "[Fix] Quote a release\n\n[Release] ios-v0.1.0 shipped this bug.")
	head := appCommit(t, r, "mobile/ios/Shisho/A.swift", "[Feature] A change")

	changes, err := r.Changes(ctx, "ios-v0.1.0", head)
	require.NoError(t, err)
	assert.Contains(t, changes, "A change")
	assert.Contains(t, changes, "Quote a release", "only the subject marks a release commit")
	assert.Contains(t, changes, "shipped this bug", "bodies stay in the changes")
	assert.NotContains(t, changes, "Move on from", "a release commit says nothing What's New should")

	list, err := r.AppLog(ctx, "--format=%s", "ios-v0.1.0", head)
	require.NoError(t, err)
	assert.Equal(t, "[Feature] A change\n[Fix] Quote a release", list, "the preview counts only real changes, newest first")
}

func TestChangesIgnoreShowSignature(t *testing.T) {
	t.Parallel()
	keygen, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Skip("signing a commit needs ssh-keygen")
	}
	ctx := context.Background()
	r, _ := testRepo(t)
	_, err = r.Git(ctx, "tag", "ios-v0.1.0")
	require.NoError(t, err)
	key := filepath.Join(t.TempDir(), "key")
	require.NoError(t, exec.CommandContext(ctx, keygen, "-q", "-t", "ed25519", "-N", "", "-f", key).Run())
	for _, args := range [][]string{
		{"config", "gpg.format", "ssh"},
		// Pinned, so a signing program in someone's own config isn't used.
		{"config", "gpg.ssh.program", keygen},
		{"config", "user.signingkey", key},
		{"config", "commit.gpgsign", "true"},
		// Someone's own git config can show signatures in every log, which
		// prints lines among the commits.
		{"config", "log.showSignature", "true"},
	} {
		_, err := r.Git(ctx, args...)
		require.NoError(t, err)
	}
	head := appCommit(t, r, "mobile/ios/Shisho/A.swift", "[Feature] A signed change")

	list, err := r.AppLog(ctx, "--format=%s", "ios-v0.1.0", head)
	require.NoError(t, err)
	assert.Equal(t, "[Feature] A signed change", list)
	changes, err := r.Changes(ctx, "ios-v0.1.0", head)
	require.NoError(t, err)
	assert.Equal(t, "[Feature] A signed change\n\n\n---", changes)
}

// appCommit commits file in r, named subject, and returns its hash.
func appCommit(t *testing.T, r Repo, file, subject string) string {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, WriteFile(r.Path(file), []byte(subject)))
	_, err := r.Git(ctx, "add", "--", file)
	require.NoError(t, err)
	_, err = r.Git(ctx, "commit", "-q", "-m", subject)
	require.NoError(t, err)
	head, err := r.Git(ctx, "rev-parse", "HEAD")
	require.NoError(t, err)
	return head
}

func TestResolveTakesBuildsAndRefs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, first := testRepo(t)
	_, err := r.Git(ctx, "tag", "ios-v0.1.0")
	require.NoError(t, err)
	builds := func(_ context.Context, number string) (string, error) {
		if number == "84" {
			return first, nil
		}
		return "", errors.Errorf("no TestFlight run %s", number)
	}

	commit, name, err := r.Resolve(ctx, "84", builds)
	require.NoError(t, err)
	assert.Equal(t, first, commit, "a number is a TestFlight build")
	assert.Equal(t, "build 84", name)
	_, _, err = r.Resolve(ctx, "86", builds)
	require.ErrorContains(t, err, "86")
	_, err = r.Git(ctx, "tag", "85")
	require.NoError(t, err)
	commit, name, err = r.Resolve(ctx, "85", builds)
	require.NoError(t, err)
	assert.Equal(t, first, commit, "a number that's no build but git knows, such as a short hash")
	assert.Equal(t, "85", name, "not called a build")

	commit, _, err = r.Resolve(ctx, "ios-v0.1.0", builds)
	require.NoError(t, err)
	assert.Equal(t, first, commit, "a tag is its commit")
	_, _, err = r.Resolve(ctx, "no-such-ref", builds)
	require.ErrorContains(t, err, "no-such-ref")
}

// previewRepo has a release tag and, pushed after it, an app commit that
// build 84 came from, a server one, a test one, and another app one, then
// an app commit, build 99's, that isn't pushed.
func previewRepo(t *testing.T) (r Repo, sources ChangeSources, prompts *[]string) {
	t.Helper()
	ctx := context.Background()
	r, _ = testRepo(t)
	appCommit(t, r, IOS.InstallFile, `static let minimumServerVersion = "0.10.0"`)
	_, err := r.Git(ctx, "tag", "ios-v0.1.0")
	require.NoError(t, err)
	inBuild := appCommit(t, r, "mobile/ios/Shisho/A.swift", "In build 84")
	appCommit(t, r, "pkg/server.go", "Only the server")
	appCommit(t, r, "mobile/ios/ShishoTests/ATests.swift", "Only the tests")
	appCommit(t, r, "mobile/ios/Shisho/B.swift", "After build 84")
	_, err = r.Git(ctx, "push", "-q", "origin", "master")
	require.NoError(t, err)
	unpushed := appCommit(t, r, "mobile/ios/Shisho/C.swift", "Not pushed")
	prompts = &[]string{}
	sources = ChangeSources{
		Build: func(_ context.Context, number string) (string, error) {
			switch number {
			case "84":
				return inBuild, nil
			case "99":
				return unpushed, nil
			}
			return "", errors.Errorf("no TestFlight build %s", number)
		},
		Draft: func(_ context.Context, prompt, changes string) (string, error) {
			*prompts = append(*prompts, prompt)
			return "Drafted from:\n" + changes, nil
		},
	}
	return r, sources, prompts
}

func TestPreviewListsTheAppsChanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, sources, prompts := previewRepo(t)

	var out bytes.Buffer
	require.NoError(t, r.PreviewChanges(ctx, nil, sources, &out))
	listed, drafted, _ := strings.Cut(out.String(), "Drafted from:")
	assert.Contains(t, listed, "ios-v0.1.0", "the last release by default, with no API key")
	assert.Contains(t, listed, "2 commits")
	assert.Contains(t, listed, "In build 84")
	assert.Contains(t, listed, "After build 84")
	assert.NotContains(t, out.String(), "Only the server", "the paths TestFlight builds the app from")
	assert.NotContains(t, out.String(), "Only the tests")
	assert.NotContains(t, out.String(), "Not pushed", "up to origin's master, not this checkout")
	assert.Contains(t, drafted, "In build 84", "What's New is drafted from the same commits")
	assert.Len(t, *prompts, 1)

	out.Reset()
	require.NoError(t, r.PreviewChanges(ctx, []string{"-since", "84"}, sources, &out))
	assert.Contains(t, out.String(), "1 commit")
	assert.NotContains(t, out.String(), "In build 84", "after the build, not including it")
	assert.Contains(t, out.String(), "After build 84")

	out.Reset()
	require.NoError(t, r.PreviewChanges(ctx, []string{"-since", "origin/master"}, sources, &out))
	assert.Contains(t, out.String(), "No app changes")
	assert.Len(t, *prompts, 2, "nothing to draft")

	require.ErrorContains(t, r.PreviewChanges(ctx, []string{"-since", "99"}, sources, &out), "isn't before",
		"a start after the end, or off its history, isn't an empty range")

	require.ErrorContains(t, r.PreviewChanges(ctx, []string{"-since", "84", "--", "-until", "84"}, sources, &out), "-until")
}

func TestPreviewStartsAfterTheSubmittedBuild(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, sources, _ := previewRepo(t)
	inBuild, err := sources.Build(ctx, "84")
	require.NoError(t, err)
	sources.Submitted = func(context.Context) (string, string, string, error) { return "0.2.0", "84", inBuild, nil }

	var out bytes.Buffer
	require.NoError(t, r.PreviewChanges(ctx, nil, sources, &out))
	assert.Contains(t, out.String(), "0.2.0, build 84", "the version sent to Apple, though it isn't tagged until it's published")
	assert.Contains(t, out.String(), "After build 84")
	assert.NotContains(t, out.String(), "In build 84")

	out.Reset()
	require.NoError(t, r.PreviewChanges(ctx, []string{"-until", "ios-v0.1.0"}, sources, &out))
	assert.Contains(t, out.String(), "No app changes after ios-v0.1.0", "the last release before the end, when the submitted build is after it")

	sources.Submitted = func(context.Context) (string, string, string, error) { return "", "", "", nil }
	out.Reset()
	require.NoError(t, r.PreviewChanges(ctx, nil, sources, &out))
	assert.Contains(t, out.String(), "ios-v0.1.0", "the last release, when App Store Connect has none")

	sources.Submitted = func(context.Context) (string, string, string, error) {
		return "", "", "", errors.New("App Store Connect is down")
	}
	require.ErrorContains(t, r.PreviewChanges(ctx, nil, sources, &out), "down", "not the tag, which may hide what's in review")
}

// Not parallel: it sets the environment.
func TestServersBeforeTheApp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, before := testRepo(t)
	appCommit(t, r, IOS.InstallFile, `static let minimumServerVersion = "0.10.0"`)
	head, err := r.Git(ctx, "rev-parse", "HEAD")
	require.NoError(t, err)
	got, err := r.Servers(ctx, before, head)
	require.NoError(t, err)
	assert.Equal(t, Servers{Was: "0.10.0", Now: "0.10.0"}, got, "a range from before the app names no server")
	got, err = r.Servers(ctx, before, before)
	require.NoError(t, err)
	assert.Equal(t, Servers{}, got, "nor does one that ends before it")
}

func TestIsBuildNumber(t *testing.T) {
	t.Parallel()
	assert.True(t, IsBuildNumber("84"))
	assert.False(t, IsBuildNumber("123456789"), "a short hash of only digits, as the list prints them")
	assert.False(t, IsBuildNumber("ios-v0.1.0"))
	assert.False(t, IsBuildNumber(""))
}

func TestUploaded(t *testing.T) {
	t.Parallel()
	view := func(upload, step string) []byte {
		return []byte(`{"jobs":[{"name":"iOS app changes","conclusion":"success","steps":[]},` +
			`{"name":"Upload to TestFlight","conclusion":"` + upload + `","steps":[{"name":"Archive","conclusion":"success"},{"name":"Sign and upload","conclusion":"` + step + `"},{"name":"Summarize","conclusion":"failure"}]}]}`)
	}
	ran, err := IOS.Uploaded(view("failure", "success"))
	require.NoError(t, err)
	assert.True(t, ran, "the upload went through, whatever failed after it")
	ran, err = IOS.Uploaded(view("skipped", "skipped"))
	require.NoError(t, err)
	assert.False(t, ran, "a run that found no app change made no build")
	ran, err = IOS.Uploaded(view("failure", "failure"))
	require.NoError(t, err)
	assert.False(t, ran)
}

func TestPreviewNeedsARelease(t *testing.T) {
	t.Parallel()
	r, _ := testRepo(t)
	err := r.PreviewChanges(context.Background(), nil, ChangeSources{}, io.Discard)
	require.ErrorContains(t, err, "-since", "before the first release, it asks where to start")
}

func TestIsLater(t *testing.T) {
	t.Parallel()
	for next, want := range map[string]bool{"0.2.0": true, "0.1.1": true, "1.0.0": true, "0.10.0": true, "0.1.0": false, "0.0.9": false} {
		got, err := IsLater(next, "0.1.0")
		require.NoError(t, err)
		assert.Equal(t, want, got, next)
	}
	for _, next := range []string{"v0.2.0", "0.2.0-beta", "a.5.b", "0.2"} {
		_, err := IsLater(next, "0.1.0")
		require.Error(t, err, next)
	}
}

func TestVersions(t *testing.T) {
	t.Parallel()
	r := iosRepo(t.TempDir())
	require.NoError(t, WriteFile(r.Path(IOS.VersionFile), []byte("// 1.2.3\nMARKETING_VERSION = 0.1.0\nCURRENT_PROJECT_VERSION = 1\n")))
	got, err := r.Version()
	require.NoError(t, err)
	assert.Equal(t, "0.1.0", got)
	next, err := NextMinor(got)
	require.NoError(t, err)
	assert.Equal(t, "0.2.0", next)
	require.NoError(t, r.SetVersion(next))
	data, err := os.ReadFile(r.Path(IOS.VersionFile))
	require.NoError(t, err)
	assert.Equal(t, "// 1.2.3\nMARKETING_VERSION = 0.2.0\nCURRENT_PROJECT_VERSION = 1\n", string(data))
}

func TestCheckNotes(t *testing.T) {
	t.Parallel()
	same := Servers{Was: "0.10.0", Now: "0.10.0"}
	require.NoError(t, IOS.CheckNotes("- Faster.", same), "no need to name a server that hasn't changed")
	for _, notes := range []string{"", "- Faster " + string(rune(0x2014)) + " and smoother.", strings.Repeat("x", IOS.MaxNotes+1)} {
		require.Error(t, IOS.CheckNotes(notes, same))
	}

	raised := Servers{Was: "0.10.0", Now: "0.12.1", Raised: true}
	require.ErrorContains(t, IOS.CheckNotes("- Faster.", raised), "Shisho 0.12.1", "a release that raises it says so, even in notes edited or kept from a rejected build")
	require.Error(t, IOS.CheckNotes("- Fixed syncing with Shisho 0.12.1 libraries.", raised), "a passing mention isn't the requirement")
	require.Error(t, IOS.CheckNotes("- Faster.\n\nNeeds Shisho 0.12.10 or newer on your server.", raised), "another version that starts the same")
	require.NoError(t, IOS.CheckNotes("- Faster.\n\nNeeds Shisho 0.12.1 or newer on your server.", raised))
	require.NoError(t, IOS.CheckNotes("- Faster.", Servers{Was: "0.12.0", Now: "0.10.0"}), "a lowered one needn't be said")
}

func TestNewServers(t *testing.T) {
	t.Parallel()
	for was, raised := range map[string]bool{"0.10.0": false, "0.9.0": true, "0.12.0": false} {
		got, err := NewServers(was, "0.10.0")
		require.NoError(t, err)
		assert.Equal(t, Servers{Was: was, Now: "0.10.0", Raised: raised}, got, "from %s", was)
	}
}

func TestNotesPromptNamesOnlyAChangedServer(t *testing.T) {
	t.Parallel()
	same := IOS.NotesPrompt(Servers{Was: "0.10.0", Now: "0.10.0"})
	assert.NotContains(t, same, "0.10.0", "an unchanged server goes unsaid")
	assert.Contains(t, same, strconv.Itoa(IOS.MaxNotes), "Claude knows App Store Connect's limit")
	assert.Contains(t, IOS.NotesPrompt(Servers{Was: "0.10.0", Now: "0.12.0", Raised: true}), "Shisho 0.12.0 or newer")
	lowered := IOS.NotesPrompt(Servers{Was: "0.12.0", Now: "0.10.0"})
	assert.Contains(t, lowered, "Shisho 0.10.0")
	assert.NotContains(t, lowered, "up from", "a lowered one isn't a raise")
}

func TestCommitOfRun(t *testing.T) {
	t.Parallel()
	listing := []byte(`[{"databaseId":1028,"headSha":"aaa","number":28},{"databaseId":1027,"headSha":"bbb","number":27}]`)
	run, err := IOS.RunOf(listing, "27")
	require.NoError(t, err)
	assert.Equal(t, "bbb", run.HeadSHA)
	assert.Equal(t, json.Number("1027"), run.DatabaseID)
	_, err = IOS.RunOf(listing, "2")
	require.Error(t, err)
}

func TestConfirmStopsOnInterrupt(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	in, out := io.Pipe()
	defer out.Close()
	cancel()
	assert.False(t, ConfirmFrom(ctx, in, "Submit?"), "Ctrl-C answers no without waiting for Enter")
	assert.True(t, ConfirmFrom(context.Background(), strings.NewReader("y\n"), "Submit?"))
	assert.False(t, ConfirmFrom(context.Background(), strings.NewReader("\n"), "Submit?"))
	assert.False(t, ConfirmFrom(ctx, strings.NewReader("y\n"), "Submit?"), "an answer racing Ctrl-C is no")
}

func TestAndroidVersions(t *testing.T) {
	t.Parallel()
	r := Repo{Root: t.TempDir(), Platform: Android}
	gradle := "android {\n    defaultConfig {\n        versionCode = 1\n        versionName = \"0.1.0\"\n    }\n}\n"
	require.NoError(t, WriteFile(r.Path(Android.VersionFile), []byte(gradle)))
	got, err := r.Version()
	require.NoError(t, err)
	assert.Equal(t, "0.1.0", got)
	require.NoError(t, r.SetVersion("0.2.0"))
	data, err := os.ReadFile(r.Path(Android.VersionFile))
	require.NoError(t, err)
	assert.Equal(t, strings.Replace(gradle, "0.1.0", "0.2.0", 1), string(data), "only the version changes, indented as it was")
}

// The patterns still match the app as committed.
func TestCommittedVersions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, p := range []Platform{IOS, Android} {
		r := Repo{Root: filepath.Join("..", "..", ".."), Platform: p}
		_, err := r.Version()
		require.NoError(t, err, p.Name)
		_, err = r.VersionAt(ctx, "HEAD")
		require.NoError(t, err, p.Name)
		_, err = r.MinimumServer(ctx, "HEAD")
		require.NoError(t, err, p.Name)
	}
}

func TestAndroidNotesFitPlay(t *testing.T) {
	t.Parallel()
	prompt := Android.NotesPrompt(Servers{Was: "0.10.0", Now: "0.10.0"})
	assert.Contains(t, prompt, "under 500 characters, Google Play's limit")
	assert.Contains(t, prompt, "no headings")
	require.Error(t, Android.CheckNotes(strings.Repeat("x", 501), Servers{}))
	require.NoError(t, Android.CheckNotes(strings.Repeat("x", 500), Servers{}))
}

func TestAndroidUploaded(t *testing.T) {
	t.Parallel()
	view := func(job, step string) []byte {
		return []byte(`{"jobs":[{"name":"` + job + `","conclusion":"success","steps":[{"name":"Upload","conclusion":"` + step + `"}]}]}`)
	}
	ran, err := Android.Uploaded(view("Upload to Google Play", "success"))
	require.NoError(t, err)
	assert.True(t, ran)
	ran, err = Android.Uploaded(view("Build for Google Play", "success"))
	require.NoError(t, err)
	assert.False(t, ran, "a dry run's job uploads nothing")
}

func TestAndroidChangesLeaveOutTests(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, _ := testRepo(t)
	r.Platform = Android
	_, err := r.Git(ctx, "tag", "android-v0.1.0")
	require.NoError(t, err)
	appCommit(t, r, "mobile/android/core/src/test/kotlin/com/shishobooks/shisho/core/InstallationTest.kt", "Only the tests")
	head := appCommit(t, r, "mobile/android/core/src/main/kotlin/A.kt", "In the app")
	list, err := r.AppLog(ctx, "--format=%s", "android-v0.1.0", head)
	require.NoError(t, err)
	assert.Equal(t, "In the app", list)
}
