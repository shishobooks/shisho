// Command playstore uploads the Shisho app to Google Play.
//
//	go run ./tools/playstore upload [-bundle PATH] [-tracks internal]
//
// `upload` sends the release bundle from `mise android:bundle` to Play and
// rolls it out to each track named, in one edit, so a failure leaves Play
// as it was. It signs in with the service account key GOOGLE_PLAY_KEY_PATH
// names. docs/agents/releases.md has the process; use `mise android:upload`.
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/pkg/errors"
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
	if len(args) == 0 || args[0] != "upload" {
		return errors.New("usage: playstore upload [flags]")
	}
	flags := flag.NewFlagSet("upload", flag.ExitOnError)
	bundle := flags.String("bundle", "mobile/android/app/build/outputs/bundle/release/app-release.aab", "the bundle to upload")
	// The internal test reaches the maintainer's own phones within minutes
	// and needs no review, as TestFlight's internal group does. The closed
	// test reviews each release, so builds reach it when the maintainer
	// promotes one in Play Console, not on every upload, which would keep
	// its review from ever finishing.
	named := flags.String("tracks", "internal", "the tracks to roll the bundle out to, comma-separated")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	tracks, err := parseTracks(*named)
	if err != nil {
		return err
	}
	keyPath := os.Getenv("GOOGLE_PLAY_KEY_PATH")
	if keyPath == "" {
		return errors.New("set GOOGLE_PLAY_KEY_PATH to the path of the service account's JSON key")
	}
	c, err := newClient(keyPath)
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

// release is one release on a track.
type release struct {
	VersionCodes []string `json:"versionCodes"`
	Status       string   `json:"status"`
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

	app := "/androidpublisher/v3/applications/" + packageName
	var edit struct {
		ID string `json:"id"`
	}
	if err := c.call(ctx, http.MethodPost, app+"/edits", struct{}{}, &edit); err != nil {
		return 0, err
	}
	editPath := app + "/edits/" + edit.ID
	defer func() {
		// An edit left open blocks nothing, but it's deleted so the console
		// shows no half-made changes, even when the upload was interrupted.
		if err != nil {
			_ = c.call(context.WithoutCancel(ctx), http.MethodDelete, editPath, nil, nil)
		}
	}()

	var uploaded struct {
		VersionCode int64 `json:"versionCode"`
	}
	if err := c.postFile(ctx, "/upload"+editPath+"/bundles?uploadType=media", bundle, &uploaded); err != nil {
		return 0, err
	}
	if uploaded.VersionCode == 0 {
		return 0, errors.New("Play didn't say which version code it took the bundle as")
	}
	for _, name := range tracks {
		body := track{Track: name, Releases: []release{{VersionCodes: []string{strconv.FormatInt(uploaded.VersionCode, 10)}, Status: "completed"}}}
		if err := c.call(ctx, http.MethodPut, editPath+"/tracks/"+name, body, nil); err != nil {
			return 0, err
		}
	}
	// Play's default cancels a review in progress and sends everything
	// again, which would restart the closed test's review on every upload.
	if err := c.call(ctx, http.MethodPost, editPath+":commit?changesInReviewBehavior=ERROR_IF_IN_REVIEW", nil, nil); err != nil {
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
	case strings.Contains(message, "Package not found"):
		return errors.Wrap(err, "Play learns the app's package name from its first bundle, which is uploaded by hand in Play Console (docs/agents/releases.md)")
	}
	return err
}
