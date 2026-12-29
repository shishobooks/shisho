package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"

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
	confirm func(ctx context.Context, question string) bool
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
	newestBuild := *number == ""
	var commit string
	if newestBuild {
		internal, err := releases(ctx, rel.c, "internal")
		if err != nil {
			return err
		}
		// Only a published build has reached testers' phones.
		if _, *number = newest(internal, published); *number == "" {
			return errors.New("the internal track has no published build; upload one with Google Play's workflow")
		}
		if commit, err = rel.build(ctx, *number); err != nil {
			return err
		}
		if err := rel.unchangedSince(ctx, *number, commit, "since"); err != nil {
			return err
		}
	} else {
		if commit, err = rel.uploadedBuild(ctx, *number); err != nil {
			return err
		}
		if err := r.OnMaster(ctx, commit); err != nil {
			return errors.Wrapf(err, "build %s", *number)
		}
	}
	if built, err := r.VersionAt(ctx, commit); err != nil {
		return err
	} else if built != version {
		return errors.Errorf("build %s is version %s, not %s; send a build made since the version moved on", *number, built, version)
	}
	if err := rel.checkProduction(ctx, version, *number); err != nil {
		return err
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
	if !rel.confirm(ctx, fmt.Sprintf("Send %s (build %s) to Google Play's production track for review, with anything Play Console has ready for review?", version, *number)) {
		return errors.New("stopped; nothing was sent to Google Play")
	}
	// The notes go in the repository first, so a failed push never leaves
	// Play with notes it doesn't have.
	if err := r.CommitNotes(ctx, version, notes); err != nil {
		return err
	}
	// The push may have brought in a merge made while the maintainer edited
	// the notes.
	if newestBuild {
		if err := rel.unchangedSince(ctx, *number, commit, "while you edited the notes, after"); err != nil {
			return err
		}
	}
	unsent, err := rel.sendToProduction(ctx, version, *number, notes)
	if err != nil {
		return err
	}
	if unsent {
		fmt.Printf("Put %s on production. After a rejection Play takes changes only by hand, so send it for review from Play Console's Publishing overview; once it's published, run `mise android:publish`.\n", version)
		return nil
	}
	fmt.Printf("Sent %s to review. Play publishes it once it's approved; then run `mise android:publish`.\n", version)
	return nil
}

// unchangedSince fails when master's app changed since the newest build's
// commit, so a newer build is on its way.
func (rel releaser) unchangedSince(ctx context.Context, number, commit, when string) error {
	if changed, err := rel.changed(ctx, commit); err != nil {
		return err
	} else if changed {
		return errors.Errorf("the app changed %s build %s; wait for Google Play's workflow to upload a newer one, or send it anyway with `mise android:release -- -build %s`", when, number, number)
	}
	return nil
}

// checkProduction fails when sending the build would replace a release Play
// is reviewing or has published for this version, or the build is on
// production already. A rejected release, or one never sent, is replaced.
func (rel releaser) checkProduction(ctx context.Context, version, number string) error {
	list, err := releases(ctx, rel.c, production)
	if err != nil {
		return err
	}
	for _, s := range list {
		switch {
		case s.Name == version && s.State == published:
			return errors.Errorf("%s is already published on production; run `mise android:publish` to move on from it", version)
		case s.State == inReview || s.State == approved:
			return errors.Errorf("production's release %s (build %s) is %s; wait for it, or take it out of review in Play Console", s.Name, strings.Join(s.codes(), ", "), s.state())
		case slices.Contains(s.codes(), number) && s.State != rejected:
			return errors.Errorf("build %s is already on production, as release %s (%s)", number, s.Name, s.state())
		}
	}
	return nil
}

// sendToProduction makes the build the production track's release, rolled
// out to everyone once Play approves it, in an edit of its own, after
// checking production again, as Play may have moved on while the maintainer
// edited the notes. It's unsent when Play wanted it sent for review by hand.
func (rel releaser) sendToProduction(ctx context.Context, version, number, notes string) (unsent bool, err error) {
	// The token lasts an hour, which editing the notes may have used up.
	if err := rel.c.signIn(ctx); err != nil {
		return false, err
	}
	if err := rel.checkProduction(ctx, version, number); err != nil {
		return false, err
	}
	e, err := openEdit(ctx, rel.c)
	if err != nil {
		return false, err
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
		return false, err
	}
	err = e.commit(ctx)
	// A failed commit leaves the edit open. Play names the parameter it
	// wants in the message, which has no reason of its own.
	var refused *statusError
	if errors.As(err, &refused) && strings.Contains(refused.message, "changesNotSentForReview") {
		return true, e.commitUnsent(ctx)
	}
	return false, err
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
	list, err := releases(ctx, rel.c, production)
	if err != nil {
		return err
	}
	number, err := publishedBuild(list, version)
	if err != nil {
		return err
	}
	commit, err := rel.build(ctx, number)
	if err != nil {
		return err
	}
	if built, err := r.VersionAt(ctx, commit); err != nil {
		return err
	} else if built != version {
		return errors.Errorf("production's release %s is build %s, which is version %s", version, number, built)
	}
	tag := r.Tag(version)
	if err := r.CheckTag(ctx, tag, commit); err != nil {
		return err
	}
	if !rel.confirm(ctx, fmt.Sprintf("Play published %s (build %s). Tag %.9s as %s, and move on to %s?", version, number, commit, tag, *next)) {
		return errors.New("stopped; nothing changed")
	}
	if err := r.MoveOn(ctx, version, commit, *next); err != nil {
		return err
	}
	fmt.Printf("Published %s. master is on %s.\n", version, *next)
	return nil
}

// publishedBuild is the version code of production's published release of
// version. Play doesn't keep release names unique, so more than one fails.
func publishedBuild(list []summary, version string) (string, error) {
	var found, others []summary
	for _, s := range list {
		switch {
		case s.Name != version:
		case s.State == published:
			found = append(found, s)
		default:
			others = append(others, s)
		}
	}
	switch {
	case len(found) == 0 && len(others) > 0:
		return "", errors.Errorf("production's release %s is %s, not published yet", version, others[0].state())
	case len(found) == 0:
		return "", errors.Errorf("production has no release %s; send it with `mise android:release` first", version)
	case len(found) > 1:
		return "", errors.Errorf("production has %d published releases named %s; tag the right build by hand", len(found), version)
	case len(found[0].codes()) != 1:
		return "", errors.Errorf("production's release %s has version codes %v, not one", version, found[0].codes())
	}
	return found[0].codes()[0], nil
}

// submittedSource looks up the version last sent to production with the
// service account key, or is nil when GOOGLE_PLAY_KEY_PATH isn't set, which
// leaves `changes` the last release's tag.
func submittedSource(build apprelease.BuildLookup) func(context.Context) (string, string, string, error) {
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
		return submitted(ctx, c, build)
	}
}

// submitted is the newest release sent to production's review, its build's
// number, and its commit, or "" for each before the first.
func submitted(ctx context.Context, c *client, build apprelease.BuildLookup) (version, number, commit string, err error) {
	list, err := releases(ctx, c, production)
	if err != nil {
		return "", "", "", hint(err)
	}
	found, number := newest(list, inReview, approved, published)
	if number == "" {
		return "", "", "", nil
	}
	commit, err = build(ctx, number)
	return found.Name, number, commit, err
}

// releaseHint says what to do about the errors sending a release runs into,
// which a rerun of `mise android:release` picks up from.
func releaseHint(err error) error {
	if err == nil {
		return nil
	}
	switch message := err.Error(); {
	case strings.Contains(message, "CHANGES_ALREADY_IN_REVIEW"):
		return errors.Wrap(err, "Play is reviewing earlier changes, such as a closed test's release; run `mise android:release` again once the review is over")
	}
	return hint(err)
}
