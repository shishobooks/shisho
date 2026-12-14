package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pkg/errors"
)

// changeSources are what `changes` looks up outside the checkout.
type changeSources struct {
	// build is the commit a TestFlight build came from.
	build func(ctx context.Context, number string) (string, error)
	// submitted is the newest version sent to App Review, its build's
	// number and commit, or "" for each before the first. It's nil without
	// the API key.
	submitted func(ctx context.Context) (version, number, commit string, err error)
	// draft is What's New from notesPrompt and the commits, as `release`
	// drafts it.
	draft func(ctx context.Context, prompt, changes string) (string, error)
}

// submittedSource looks up the version last sent to App Review with the API
// key, or is nil when neither of its variables is set, which leaves
// `changes` the last release's tag. Half a key fails, as a broken one does.
func submittedSource() func(context.Context) (string, string, string, error) {
	if os.Getenv("APP_STORE_CONNECT_KEY_ID") == "" && os.Getenv("APP_STORE_CONNECT_ISSUER_ID") == "" {
		return nil
	}
	return func(ctx context.Context) (string, string, string, error) {
		c, err := newClient()
		if err != nil {
			return "", "", "", err
		}
		s, err := openStore(ctx, c)
		if err != nil {
			return "", "", "", err
		}
		version, number, err := s.submittedBuild(ctx)
		if number == "" || err != nil {
			return "", "", "", err
		}
		commit, err := buildCommit(ctx, number)
		return version, number, commit, err
	}
}

// previewChanges prints the app's commits in a range and the What's New
// `release` would draft for them. The range is by default from the build of
// the version last sent to App Review, which isn't tagged until it's
// published, or else the last release's tag, to origin's master.
func previewChanges(ctx context.Context, r repo, args []string, sources changeSources, out io.Writer) error {
	flags := flag.NewFlagSet("changes", flag.ExitOnError)
	since := flags.String("since", "", "start after this TestFlight build number, or git commit, tag or branch; without it, the build of the version last sent to App Review, or with no API key, the last release")
	until := flags.String("until", "", "stop at this TestFlight build number, or git commit, tag or branch; without it, origin's master")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if err := noArguments(flags); err != nil {
		return err
	}
	if _, err := r.git(ctx, "fetch", "--quiet", "--tags", "origin", "master"); err != nil {
		fmt.Fprintf(out, "Couldn't fetch origin, so this is as of the last fetch: %v\n\n", err)
	}
	to := *until
	if to == "" {
		to = "origin/master"
	}
	end, endName, err := r.resolve(ctx, to, sources.build)
	if err != nil {
		return err
	}
	from, start, err := r.rangeStart(ctx, *since, end, sources)
	if err != nil {
		return err
	}

	list, err := r.appLog(ctx, "--format=%h %s", start, end)
	if err != nil {
		return err
	}
	if list == "" {
		fmt.Fprintf(out, "No app changes after %s (%.9s) up to %s (%.9s).\n", from, start, endName, end)
		return nil
	}
	count := strings.Count(list, "\n") + 1
	plural := "s"
	if count == 1 {
		plural = ""
	}
	fmt.Fprintf(out, "%d commit%s to the app after %s (%.9s) up to %s (%.9s):\n\n%s\n", count, plural, from, start, endName, end, list)

	server, err := r.servers(ctx, start, end)
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "\nDrafting What's New with Claude...")
	notes, err := r.draft(ctx, start, end, server, sources.draft)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "\nWhat's New (%d characters):\n\n%s\n", len([]rune(notes)), notes)
	return nil
}

// rangeStart is the commit `changes` starts after, and its name: since's,
// or else the submitted version's build when it's in end's history, or else
// the last release in it.
func (r repo) rangeStart(ctx context.Context, since, end string, sources changeSources) (name, commit string, err error) {
	if since != "" {
		if commit, name, err = r.resolve(ctx, since, sources.build); err != nil {
			return "", "", err
		}
		if before, err := r.gitTest(ctx, "merge-base", "--is-ancestor", commit, end); err != nil {
			return "", "", err
		} else if !before {
			return "", "", errors.Errorf("%s isn't before the end of the range, in its history", name)
		}
		return name, commit, nil
	}
	if sources.submitted != nil {
		version, number, commit, err := sources.submitted(ctx)
		if err != nil {
			return "", "", err
		}
		if number != "" {
			// An -until before the build goes by the tags instead.
			if before, err := r.gitTest(ctx, "merge-base", "--is-ancestor", commit, end); err != nil {
				return "", "", err
			} else if before {
				return version + ", build " + number, commit, nil
			}
		}
	}
	tag, err := r.lastRelease(ctx, end)
	if err != nil {
		return "", "", err
	} else if tag == "" {
		return "", "", errors.New("the app has no release yet; pass -since to say where to start")
	}
	commit, _, err = r.resolve(ctx, tag, sources.build)
	return tag, commit, err
}
