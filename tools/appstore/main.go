// Command appstore releases the Shisho app on the App Store.
//
//	go run ./tools/appstore release [-build NUMBER] [-screenshots DIR] [-check]
//	go run ./tools/appstore publish [-next VERSION]
//	go run ./tools/appstore uploadable
//	go run ./tools/appstore changes [-since BUILD_OR_REF] [-until BUILD_OR_REF]
//
// `release` submits the marketing version for App Review: it drafts What's
// New with Claude, for the maintainer to edit, uploads the listing
// (mobile/store/ios/listing), attaches the newest TestFlight build, or the
// one `-build` names, and submits it. `-check` stops before changing
// anything. `publish` releases the version once Apple approved it, tags the
// commit its build came from, and moves the marketing version on.
// `uploadable` fails once App Store Connect takes no more builds of the
// marketing version, for TestFlight's workflow to check before it builds.
// `changes` lists the app's commits since the version last sent to Apple,
// or since a build, with the What's New Claude would draft for them, to
// judge whether there's enough for another. Without the API key it starts
// from the last release's tag.
// docs/agents/releases.md has the process; use the mise tasks
// (`mise ios:release`, `mise ios:publish`, `mise ios:upload:check`,
// `mise ios:changes`).
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/pkg/errors"

	"github.com/shishobooks/shisho/tools/internal/apprelease"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "appstore:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: appstore release [flags] | publish [flags] | uploadable | changes [flags]")
	}
	root, err := os.Getwd()
	if err != nil {
		return errors.WithStack(err)
	}
	if args[0] == "changes" {
		// Before the key: it needs none, and with -since never uses it.
		sources := apprelease.ChangeSources{Build: apprelease.IOS.UploadedBuildCommit, Submitted: submittedSource(), Draft: apprelease.DraftWithClaude}
		return newRepo(root).PreviewChanges(ctx, args[1:], sources, os.Stdout)
	}
	c, err := newClient()
	if err != nil {
		return err
	}
	s, err := openStore(ctx, c)
	if err != nil {
		return err
	}
	switch args[0] {
	case "release":
		return release(ctx, s, newRepo(root), args[1:])
	case "publish":
		return publish(ctx, s, newRepo(root), args[1:])
	case "uploadable":
		return uploadable(ctx, s, newRepo(root))
	}
	return errors.Errorf("unknown command %q", args[0])
}

func release(ctx context.Context, s *store, r repo, args []string) error {
	flags := flag.NewFlagSet("release", flag.ExitOnError)
	number := flags.String("build", "", "submit this TestFlight build, such as one tested before newer ones; without it, the newest, which master's app must not have changed since")
	screenshots := flags.String("screenshots", "", "upload the framed screenshots in this folder; without it, the version keeps the last one's")
	check := flags.Bool("check", false, "check that the version could be submitted, and change nothing")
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
	text, err := r.listing()
	if err != nil {
		return err
	}
	versions, err := s.versions(ctx)
	if err != nil {
		return err
	}
	existing, err := draft(versions)
	if err != nil {
		return err
	}
	resuming := existing != nil && existing.attr("appVersionState") == staged
	var stagedVersion *resource
	if resuming {
		stagedVersion = existing
	}
	build, err := s.pickBuild(ctx, stagedVersion, version, *number)
	if err != nil {
		return err
	}
	commit, err := apprelease.IOS.BuildCommit(ctx, build.attr("version"))
	if err != nil {
		return err
	}
	// A build picked by number may be older than master's app; the newest
	// has to be master's, or a newer one is on its way.
	if *number != "" {
		if err := r.OnMaster(ctx, commit); err != nil {
			return errors.Wrapf(err, "build %s", build.attr("version"))
		}
	} else if changed, err := r.AppChangedSince(ctx, commit); err != nil {
		return err
	} else if changed {
		return errors.Errorf("the app changed since build %s; wait for TestFlight's workflow to upload a newer one, or submit it anyway with `mise ios:release -- -build %s`%s",
			build.attr("version"), build.attr("version"), takeOut(resuming))
	}
	last, err := r.LastRelease(ctx, "HEAD")
	if err != nil {
		return err
	}
	// Read before -check stops, so a moved minimumServerVersion shows there.
	var server apprelease.Servers
	if last != "" {
		if server, err = r.Servers(ctx, last, commit); err != nil {
			return err
		}
	}
	fmt.Printf("Version %s, build %s (%.9s), last release %s\n", version, build.attr("version"), commit, apprelease.OrNone(last))
	var images map[string][]string
	if *screenshots != "" {
		if resuming {
			return errors.New("the version is in a submission, which takes no screenshots" + takeOut(resuming))
		}
		if images, err = screenshotFiles(*screenshots); err != nil {
			return err
		}
	}
	if *check {
		if existing != nil {
			_, _, err := s.findSubmission(ctx, existing.ID)
			return err
		}
		return nil
	}
	if resuming {
		fmt.Println("It's in a submission that wasn't sent, and goes as it is" + takeOut(resuming))
		if !apprelease.Confirm(ctx, fmt.Sprintf("Submit %s (build %s) to App Review?", version, build.attr("version"))) {
			return errors.New("stopped; nothing was sent to App Store Connect")
		}
		return sendForReview(ctx, s, existing.ID, version)
	}
	notes := ""
	if last != "" {
		if notes, err = r.Notes(ctx, version, build.attr("version"), last, commit, server, apprelease.DraftWithClaude); err != nil {
			return err
		}
		fmt.Printf("\nWhat's New:\n\n%s\n\n", notes)
	}
	if !apprelease.Confirm(ctx, fmt.Sprintf("Submit %s (build %s) to App Review?", version, build.attr("version"))) {
		return errors.New("stopped; nothing was sent to App Store Connect")
	}

	versionID, err := s.prepareVersion(ctx, existing, version)
	if err != nil {
		return err
	}
	localID, err := s.uploadText(ctx, versionID, text, notes)
	if err != nil {
		return err
	}
	if images != nil {
		if err := s.uploadScreenshots(ctx, localID, images); err != nil {
			return err
		}
	}
	if err := s.attachBuild(ctx, versionID, build.ID); err != nil {
		return err
	}
	// The notes go in the repository before the submission, so a failed
	// push never leaves Apple with notes it doesn't have.
	if notes != "" {
		if err := apprelease.WriteFile(r.NotesPath(version), []byte(notes+"\n")); err != nil {
			return err
		}
		if err := r.CommitAndPush(ctx, "[Release] "+r.Tag(version), r.NotesFile(version)); err != nil {
			return err
		}
		// The push may have brought in a merge made while the maintainer
		// edited the notes, which matters only when submitting the newest.
		if *number == "" {
			if changed, err := r.AppChangedSince(ctx, commit); err != nil {
				return err
			} else if changed {
				return errors.Errorf("the app changed while you edited What's New, after build %s; run this again once TestFlight's workflow uploads a newer one, or with `mise ios:release -- -build %s`",
					build.attr("version"), build.attr("version"))
			}
		}
	}
	return sendForReview(ctx, s, versionID, version)
}

// takeOut says how to change a version that's in a submission: Apple takes
// no changes to it there.
func takeOut(staged bool) string {
	if !staged {
		return ""
	}
	return "; to change it, take it out of the submission in App Store Connect"
}

// uploadable fails once Apple has approved the marketing version, which
// App Store Connect then takes no more builds of.
func uploadable(ctx context.Context, s *store, r repo) error {
	version, err := r.Version()
	if err != nil {
		return err
	}
	versions, err := s.versions(ctx)
	if err != nil {
		return err
	}
	return takesBuilds(versions, version)
}

func sendForReview(ctx context.Context, s *store, versionID, version string) error {
	if err := s.submit(ctx, versionID); err != nil {
		return err
	}
	fmt.Printf("Submitted %s. Run `mise ios:publish` once Apple approves it.\n", version)
	return nil
}

func publish(ctx context.Context, s *store, r repo, args []string) error {
	flags := flag.NewFlagSet("publish", flag.ExitOnError)
	next := flags.String("next", "", "the marketing version to move on to; the next minor version by default")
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
	*next, err = apprelease.NextVersion(version, *next)
	if err != nil {
		return err
	}
	versions, err := s.versions(ctx)
	if err != nil {
		return err
	}
	found, released, err := approved(versions, version)
	if err != nil {
		return err
	}
	build, err := s.buildOf(ctx, found)
	if err != nil {
		return err
	}
	commit, err := apprelease.IOS.BuildCommit(ctx, build.attr("version"))
	if err != nil {
		return err
	}
	tag := r.Tag(version)
	if err := r.CheckTag(ctx, tag, commit); err != nil {
		return err
	}
	if !apprelease.Confirm(ctx, fmt.Sprintf("Release %s (build %s) to the App Store, tag %.9s as %s, and move on to %s?", version, build.attr("version"), commit, tag, *next)) {
		return errors.New("stopped; nothing changed")
	}
	if !released {
		if _, err := s.create(ctx, resource{Type: "appStoreVersionReleaseRequests",
			Relationships: map[string]relationship{"appStoreVersion": to("appStoreVersions", found.ID)}}); err != nil {
			return err
		}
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
	fmt.Printf("Released %s. master is on %s.\n", version, *next)
	return nil
}
