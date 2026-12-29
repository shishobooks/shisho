package apprelease

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/pkg/errors"
)

// ChangeSources are what `changes` looks up outside the checkout.
type ChangeSources struct {
	// Build is the commit a store build came from.
	Build BuildLookup
	// Submitted is the newest version sent to the store's review, its
	// build's number, and its commit, or "" for each before the first. It's nil
	// without the store's key.
	Submitted func(ctx context.Context) (version, number, commit string, err error)
	// Draft is the notes from NotesPrompt and the commits, as `release`
	// drafts them.
	Draft Drafter
}

// PreviewChanges prints the app's commits in a range and the notes `release`
// would draft for them. The range is by default from the build of the
// version last sent to review, which isn't tagged until it's published, or
// else the last release's tag, to origin's master.
func (r Repo) PreviewChanges(ctx context.Context, args []string, sources ChangeSources, out io.Writer) error {
	flags := flag.NewFlagSet("changes", flag.ExitOnError)
	since := flags.String("since", "", fmt.Sprintf("start after this %s build number, or git commit, tag, or branch; without it, the build of the version last sent to %s, or with no key, the last release", r.Builds, r.Review))
	until := flags.String("until", "", fmt.Sprintf("stop at this %s build number, or git commit, tag, or branch; without it, origin's master", r.Builds))
	if err := flags.Parse(args); err != nil {
		return err
	}
	if err := r.NoArguments(flags); err != nil {
		return err
	}
	if _, err := r.Git(ctx, "fetch", "--quiet", "--tags", "origin", "master"); err != nil {
		fmt.Fprintf(out, "Couldn't fetch origin, so this is as of the last fetch: %v\n\n", err)
	}
	to := *until
	if to == "" {
		to = "origin/master"
	}
	end, endName, err := r.Resolve(ctx, to, sources.Build)
	if err != nil {
		return err
	}
	from, start, err := r.rangeStart(ctx, *since, end, sources)
	if err != nil {
		return err
	}

	list, err := r.AppLog(ctx, "--format=%h %s", start, end)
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

	server, err := r.Servers(ctx, start, end)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "\nDrafting %s with Claude...\n", r.Platform.Notes)
	notes, err := r.Draft(ctx, start, end, server, sources.Draft)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "\n%s (%d characters):\n\n%s\n", capitalized(r.Platform.Notes), len([]rune(notes)), notes)
	return nil
}

func capitalized(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// rangeStart is the commit `changes` starts after, and its name: since's,
// or else the submitted version's build when it's in end's history, or else
// the last release in it.
func (r Repo) rangeStart(ctx context.Context, since, end string, sources ChangeSources) (name, commit string, err error) {
	if since != "" {
		if commit, name, err = r.Resolve(ctx, since, sources.Build); err != nil {
			return "", "", err
		}
		if before, err := r.GitTest(ctx, "merge-base", "--is-ancestor", commit, end); err != nil {
			return "", "", err
		} else if !before {
			return "", "", errors.Errorf("%s isn't before the end of the range, in its history", name)
		}
		return name, commit, nil
	}
	if sources.Submitted != nil {
		version, number, commit, err := sources.Submitted(ctx)
		if err != nil {
			return "", "", err
		}
		if number != "" {
			// An -until before the build goes by the tags instead.
			if before, err := r.GitTest(ctx, "merge-base", "--is-ancestor", commit, end); err != nil {
				return "", "", err
			} else if before {
				return version + ", build " + number, commit, nil
			}
		}
	}
	tag, err := r.LastRelease(ctx, end)
	if err != nil {
		return "", "", err
	} else if tag == "" {
		return "", "", errors.New("the app has no release yet; pass -since to say where to start")
	}
	commit, _, err = r.Resolve(ctx, tag, sources.Build)
	return tag, commit, err
}
