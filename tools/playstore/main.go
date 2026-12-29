// Command playstore uploads the Shisho app to Google Play and releases it.
//
//	go run ./tools/playstore upload [-bundle PATH] [-tracks internal]
//	go run ./tools/playstore release [-build VERSION_CODE] [-check]
//	go run ./tools/playstore publish [-next VERSION]
//	go run ./tools/playstore changes [-since BUILD_OR_REF] [-until BUILD_OR_REF]
//
// `upload` sends the release bundle from `mise android:bundle` to Play and
// rolls it out to each track named, in one edit, so a failure leaves Play
// as it was. `release` sends the version in development (versionName) to
// the production track for review, with release notes Claude drafts for
// the maintainer to edit: the newest build on the internal track, or the
// one `-build` names. `-check` stops before changing anything. Play
// publishes it once it's approved. `publish` then tags the commit its build
// came from and moves the version on. `changes` lists the app's commits
// since the version last sent to production, or since a build, with the
// notes Claude would draft for them. Each signs in with the service account
// key GOOGLE_PLAY_KEY_PATH names; `changes` without it starts from the last
// release's tag. docs/agents/releases.md has the process; use the mise tasks
// (`mise android:upload`, `mise android:release`, `mise android:publish`,
// `mise android:changes`).
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/pkg/errors"

	"github.com/shishobooks/shisho/tools/internal/apprelease"
)

// packageName is the app's application id, which Play knows it by.
const packageName = "com.shishobooks.shisho"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "playstore:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: playstore upload [flags] | release [flags] | publish [flags] | changes [flags]")
	}
	root, err := os.Getwd()
	if err != nil {
		return errors.WithStack(err)
	}
	r := apprelease.Repo{Root: root, Platform: apprelease.Android}
	if args[0] == "changes" {
		// Before the key: it needs none, and with -since never uses it.
		sources := apprelease.ChangeSources{Build: r.UploadedBuildCommit, Submitted: submittedSource(), Draft: apprelease.DraftWithClaude}
		return r.PreviewChanges(ctx, args[1:], sources, os.Stdout)
	}
	switch args[0] {
	case "upload":
		return uploadCommand(ctx, args[1:])
	case "release", "publish":
		c, err := playClient()
		if err != nil {
			return err
		}
		rel := releaser{c: c, repo: r, build: r.BuildCommit, uploadedBuild: r.UploadedBuildCommit, changed: r.AppChangedSince, draft: apprelease.DraftWithClaude}
		if args[0] == "release" {
			return hint(rel.release(ctx, args[1:]))
		}
		return hint(rel.publish(ctx, args[1:]))
	}
	return errors.Errorf("unknown command %q", args[0])
}

// playClient is a client with the service account key GOOGLE_PLAY_KEY_PATH
// names.
func playClient() (*client, error) {
	keyPath := os.Getenv("GOOGLE_PLAY_KEY_PATH")
	if keyPath == "" {
		return nil, errors.New("set GOOGLE_PLAY_KEY_PATH to the path of the service account's JSON key")
	}
	return newClient(keyPath)
}

func uploadCommand(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("upload", flag.ExitOnError)
	bundle := flags.String("bundle", "mobile/android/app/build/outputs/bundle/release/app-release.aab", "the bundle to upload")
	// The internal test reaches the maintainer's own phones within minutes
	// and needs no review, as TestFlight's internal group does. The closed
	// test reviews each release, so builds reach it when the maintainer
	// promotes one in Play Console, not on every upload, which would keep
	// its review from ever finishing.
	named := flags.String("tracks", "internal", "the tracks to roll the bundle out to, comma-separated")
	if err := flags.Parse(args); err != nil {
		return err
	}
	tracks, err := parseTracks(*named)
	if err != nil {
		return err
	}
	c, err := playClient()
	if err != nil {
		return err
	}
	code, err := upload(ctx, c, *bundle, tracks)
	if err != nil {
		return err
	}
	fmt.Printf("Uploaded version code %d to %s.\n", code, strings.Join(tracks, ", "))
	return nil
}

// parseTracks reads a comma-separated list of tracks, none of them blank.
func parseTracks(list string) ([]string, error) {
	var tracks []string
	for _, track := range strings.Split(list, ",") {
		track = strings.TrimSpace(track)
		if track == "" {
			return nil, errors.Errorf("%q names a blank track", list)
		}
		tracks = append(tracks, track)
	}
	return tracks, nil
}

// track is a track's releases, which an update replaces.
type track struct {
	Track    string    `json:"track"`
	Releases []release `json:"releases"`
}

// release is one release on a track. Play shows its name, which is the
// version a production release is of, only in Play Console.
type release struct {
	Name         string          `json:"name,omitempty"`
	VersionCodes []string        `json:"versionCodes"`
	Status       string          `json:"status"`
	ReleaseNotes []localizedText `json:"releaseNotes,omitempty"`
}

// localizedText is a release's notes in one language.
type localizedText struct {
	Language string `json:"language"`
	Text     string `json:"text"`
}

// upload sends the bundle to Play in a new edit, puts it on each track as
// the track's only release, and commits the edit, which sends what needs
// review to Play's review. It returns the bundle's version code.
func upload(ctx context.Context, c *client, bundle string, tracks []string) (code int64, err error) {
	defer func() { err = hint(err) }()
	if _, err := os.Stat(bundle); err != nil {
		return 0, errors.WithStack(err)
	}
	if err := c.signIn(ctx); err != nil {
		return 0, err
	}
	e, err := openEdit(ctx, c)
	if err != nil {
		return 0, err
	}
	defer func() {
		if err != nil {
			e.discard(ctx)
		}
	}()

	var uploaded struct {
		VersionCode int64 `json:"versionCode"`
	}
	if err := c.postFile(ctx, "/upload"+e.path+"/bundles?uploadType=media", bundle, &uploaded); err != nil {
		return 0, err
	}
	if uploaded.VersionCode == 0 {
		return 0, errors.New("Play didn't say which version code it took the bundle as")
	}
	for _, name := range tracks {
		body := track{Track: name, Releases: []release{{VersionCodes: []string{strconv.FormatInt(uploaded.VersionCode, 10)}, Status: "completed"}}}
		if err := e.put(ctx, body); err != nil {
			return 0, err
		}
	}
	// Committing an upload never restarts the closed test's review.
	if err := e.commit(ctx); err != nil {
		return 0, err
	}
	return uploaded.VersionCode, nil
}

// hint says what to do about the errors a new app's setup, and everyday
// uploads, run into.
func hint(err error) error {
	if err == nil {
		return nil
	}
	switch message := err.Error(); {
	case strings.Contains(message, "CHANGES_ALREADY_IN_REVIEW"):
		return errors.Wrap(err, "Play is reviewing earlier changes, such as a release promoted to the closed test. This build goes out with the next upload once the review is over")
	case strings.Contains(message, "changesNotSentForReview"):
		return errors.Wrap(err, "Play Console has changes that haven't been sent for review: send or discard them in Play Console's Publishing overview, then start a manual run")
	case strings.Contains(message, "draft app"):
		return errors.Wrap(err, "Play takes no other releases until you roll out the app's first release by hand in Play Console (docs/agents/releases.md)")
	case strings.Contains(message, "does not have permission"):
		return errors.Wrap(err, "the service account is missing a permission in Play Console; docs/agents/releases.md lists the ones it needs")
	case strings.Contains(message, "Package not found"):
		return errors.Wrap(err, "Play learns the app's package name from its first bundle, which is uploaded by hand in Play Console (docs/agents/releases.md)")
	}
	return err
}
