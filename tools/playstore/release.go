package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/pkg/errors"

	"github.com/shishobooks/shisho/tools/internal/apprelease"
)

// production is the track everyone gets the app from.
const production = "production"

// releaser releases the app, with what it looks up outside the checkout
// swappable for tests.
type releaser struct {
	c    *client
	repo apprelease.Repo
	// build is the commit of a build Play has, and uploadedBuild of a
	// number Play may not have.
	build, uploadedBuild apprelease.BuildLookup
	// changed says whether the app changed since a commit, as Google Play's
	// workflow decides it.
	changed func(ctx context.Context, commit string) (bool, error)
	draft   apprelease.Drafter
}

// release sends the version in development to the production track for
// review: the newest build on the internal track, which master's app must
// not have changed since, or the one -build names.
func (rel releaser) release(ctx context.Context, args []string) error {
	r := rel.repo
	flags := flag.NewFlagSet("release", flag.ExitOnError)
	number := flags.String("build", "", "send this version code, such as one tested before newer ones; without it, the internal track's, which master's app must not have changed since")
	check := flags.Bool("check", false, "check that the version could be sent, and change nothing")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if err := r.NoArguments(flags); err != nil {
		return err
	}
	if !*check {
		if err := r.Ready(ctx); err != nil {
			return err
		}
	}
	version, err := r.Version()
	if err != nil {
		return err
	}
	if err := rel.c.signIn(ctx); err != nil {
		return err
	}
	tracks, err := readTracks(ctx, rel.c, "internal", production)
	if err != nil {
		return err
	}
	var commit string
	if *number != "" {
		if commit, err = rel.uploadedBuild(ctx, *number); err != nil {
			return err
		}
		if err := r.OnMaster(ctx, commit); err != nil {
			return errors.Wrapf(err, "build %s", *number)
		}
	} else {
		if _, *number = tracks["internal"].newest(); *number == "" {
			return errors.New("the internal track has no build; upload one with Google Play's workflow")
		}
		if commit, err = rel.build(ctx, *number); err != nil {
			return err
		}
		if changed, err := rel.changed(ctx, commit); err != nil {
			return err
		} else if changed {
			return errors.Errorf("the app changed since build %s; wait for Google Play's workflow to upload a newer one, or send it anyway with `mise android:release -- -build %s`", *number, *number)
		}
	}
	if built, err := r.VersionAt(ctx, commit); err != nil {
		return err
	} else if built != version {
		return errors.Errorf("build %s is version %s, not %s; send a build made since the version moved on", *number, built, version)
	}
	if existing, code := tracks[production].newest(); code == *number {
		return errors.Errorf("build %s is already on production, as release %q (%s)", *number, existing.Name, existing.Status)
	}
	last, err := r.LastRelease(ctx, "HEAD")
	if err != nil {
		return err
	}
	// Read before -check stops, so a moved minimum server shows there.
	var server apprelease.Servers
	if last != "" {
		if server, err = r.Servers(ctx, last, commit); err != nil {
			return err
		}
	}
	fmt.Printf("Version %s, build %s (%.9s), last release %s\n", version, *number, commit, apprelease.OrNone(last))
	if *check {
		return nil
	}

	notes, err := r.Notes(ctx, version, *number, last, commit, server, rel.draft)
	if err != nil {
		return err
	}
	fmt.Printf("\nRelease notes:\n\n%s\n\n", notes)
	if !apprelease.Confirm(ctx, fmt.Sprintf("Send %s (build %s) to Google Play's production track for review?", version, *number)) {
		return errors.New("stopped; nothing was sent to Google Play")
	}
	// The notes go in the repository first, so a failed push never leaves
	// Play with notes it doesn't have.
	if err := apprelease.WriteFile(r.NotesPath(version), []byte(notes+"\n")); err != nil {
		return err
	}
	if err := r.CommitAndPush(ctx, "[Release] "+r.Tag(version), r.NotesFile(version)); err != nil {
		return err
	}
	if err := rel.sendToProduction(ctx, version, *number, notes); err != nil {
		return err
	}
	fmt.Printf("Sent %s to review. Play publishes it once it's approved; then run `mise android:publish`.\n", version)
	return nil
}

// sendToProduction makes the build the production track's release, rolled
// out to everyone once Play approves it, in an edit of its own.
func (rel releaser) sendToProduction(ctx context.Context, version, number, notes string) (err error) {
	// The token lasts an hour, which editing the notes may have used up.
	if err := rel.c.signIn(ctx); err != nil {
		return err
	}
	e, err := openEdit(ctx, rel.c)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			e.discard(ctx)
		}
	}()
	if err := e.put(ctx, track{Track: production, Releases: []release{{
		Name: version, VersionCodes: []string{number}, Status: "completed",
		ReleaseNotes: []localizedText{{Language: "en-US", Text: notes}},
	}}}); err != nil {
		return err
	}
	return e.commit(ctx)
}

// publish tags the commit the production release's build came from, once
// Play has published it, and moves the version on.
func (rel releaser) publish(ctx context.Context, args []string) error {
	r := rel.repo
	flags := flag.NewFlagSet("publish", flag.ExitOnError)
	next := flags.String("next", "", "the version to move on to; the next minor version by default")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if err := r.NoArguments(flags); err != nil {
		return err
	}
	if err := r.Ready(ctx); err != nil {
		return err
	}
	version, err := r.Version()
	if err != nil {
		return err
	}
	if *next, err = apprelease.NextVersion(version, *next); err != nil {
		return err
	}
	if err := rel.c.signIn(ctx); err != nil {
		return err
	}
	tracks, err := readTracks(ctx, rel.c, production)
	if err != nil {
		return err
	}
	found, number, err := tracks[production].named(version)
	if err != nil {
		return errors.Wrap(err, "send it with `mise android:release` first")
	}
	commit, err := rel.build(ctx, number)
	if err != nil {
		return err
	}
	tag := r.Tag(version)
	if err := r.CheckTag(ctx, tag, commit); err != nil {
		return err
	}
	// Play's API doesn't say whether a release is still in review, only
	// Play Console does.
	fmt.Printf("Production's release %s is build %s (%s).\n", version, number, found.Status)
	if !apprelease.Confirm(ctx, fmt.Sprintf("Has Play Console published it? Tag %.9s as %s, and move on to %s?", commit, tag, *next)) {
		return errors.New("stopped; nothing changed")
	}
	if err := r.PushTag(ctx, tag, commit); err != nil {
		return err
	}
	if err := r.SetVersion(*next); err != nil {
		return err
	}
	if err := r.CommitAndPush(ctx, "[Release] Move on from "+tag+" to "+*next, r.VersionFile); err != nil {
		return err
	}
	fmt.Printf("Published %s. master is on %s.\n", version, *next)
	return nil
}

// submittedSource looks up the version last sent to production with the
// service account key, or is nil when GOOGLE_PLAY_KEY_PATH isn't set, which
// leaves `changes` the last release's tag.
func submittedSource() func(context.Context) (string, string, string, error) {
	if os.Getenv("GOOGLE_PLAY_KEY_PATH") == "" {
		return nil
	}
	return func(ctx context.Context) (string, string, string, error) {
		c, err := playClient()
		if err != nil {
			return "", "", "", err
		}
		if err := c.signIn(ctx); err != nil {
			return "", "", "", hint(err)
		}
		return submitted(ctx, c, apprelease.Android.BuildCommit)
	}
}

// submitted is production's newest release, its build's number and commit,
// or "" for each before the first.
func submitted(ctx context.Context, c *client, build apprelease.BuildLookup) (version, number, commit string, err error) {
	tracks, err := readTracks(ctx, c, production)
	if err != nil {
		return "", "", "", hint(err)
	}
	newest, number := tracks[production].newest()
	if number == "" {
		return "", "", "", nil
	}
	commit, err = build(ctx, number)
	return newest.Name, number, commit, err
}
