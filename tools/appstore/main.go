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
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/pkg/errors"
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
		sources := changeSources{build: uploadedBuildCommit, submitted: submittedSource(), draft: draftNotes}
		return previewChanges(ctx, repo{root}, args[1:], sources, os.Stdout)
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
		return release(ctx, s, repo{root}, args[1:])
	case "publish":
		return publish(ctx, s, repo{root}, args[1:])
	case "uploadable":
		return uploadable(ctx, s, repo{root})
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
	if err := noArguments(flags); err != nil {
		return err
	}
	if !*check {
		if err := r.ready(ctx); err != nil {
			return err
		}
	}
	version, err := r.version()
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
	commit, err := buildCommit(ctx, build.attr("version"))
	if err != nil {
		return err
	}
	// A build picked by number may be older than master's app; the newest
	// has to be master's, or a newer one is on its way.
	if *number != "" {
		if err := r.onMaster(ctx, commit); err != nil {
			return errors.Wrapf(err, "build %s", build.attr("version"))
		}
	} else if changed, err := r.appChangedSince(ctx, commit); err != nil {
		return err
	} else if changed {
		return errors.Errorf("the app changed since build %s; wait for TestFlight's workflow to upload a newer one, or submit it anyway with `mise ios:release -- -build %s`%s",
			build.attr("version"), build.attr("version"), takeOut(resuming))
	}
	last, err := r.lastRelease(ctx, "HEAD")
	if err != nil {
		return err
	}
	// Read before -check stops, so a moved minimumServerVersion shows there.
	var server servers
	if last != "" {
		if server, err = r.servers(ctx, last, commit); err != nil {
			return err
		}
	}
	fmt.Printf("Version %s, build %s (%.9s), last release %s\n", version, build.attr("version"), commit, orNone(last))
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
		if !confirm(ctx, fmt.Sprintf("Submit %s (build %s) to App Review?", version, build.attr("version"))) {
			return errors.New("stopped; nothing was sent to App Store Connect")
		}
		return sendForReview(ctx, s, existing.ID, version)
	}
	notes := ""
	if last != "" {
		if notes, err = r.notes(ctx, version, build.attr("version"), last, commit, server); err != nil {
			return err
		}
		fmt.Printf("\nWhat's New:\n\n%s\n\n", notes)
	}
	if !confirm(ctx, fmt.Sprintf("Submit %s (build %s) to App Review?", version, build.attr("version"))) {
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
		if err := writeFile(r.notesPath(version), []byte(notes+"\n")); err != nil {
			return err
		}
		if err := r.commitAndPush(ctx, "[Release] "+tagPrefix+version, filepath.Join(notesDir, version+".txt")); err != nil {
			return err
		}
		// The push may have brought in a merge made while the maintainer
		// edited the notes, which matters only when submitting the newest.
		if *number == "" {
			if changed, err := r.appChangedSince(ctx, commit); err != nil {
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
	version, err := r.version()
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
	if err := noArguments(flags); err != nil {
		return err
	}
	if err := r.ready(ctx); err != nil {
		return err
	}
	version, err := r.version()
	if err != nil {
		return err
	}
	if *next == "" {
		if *next, err = nextMinor(version); err != nil {
			return err
		}
	}
	if later, err := isLater(*next, version); err != nil || !later {
		return errors.Errorf("-next %q: want a version after %s, such as 1.2.0", *next, version)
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
	commit, err := buildCommit(ctx, build.attr("version"))
	if err != nil {
		return err
	}
	tag := tagPrefix + version
	if err := r.checkTag(ctx, tag, commit); err != nil {
		return err
	}
	if !confirm(ctx, fmt.Sprintf("Release %s (build %s) to the App Store, tag %.9s as %s, and move on to %s?", version, build.attr("version"), commit, tag, *next)) {
		return errors.New("stopped; nothing changed")
	}
	if !released {
		if _, err := s.create(ctx, resource{Type: "appStoreVersionReleaseRequests",
			Relationships: map[string]relationship{"appStoreVersion": to("appStoreVersions", found.ID)}}); err != nil {
			return err
		}
	}
	if err := r.pushTag(ctx, tag, commit); err != nil {
		return err
	}
	if err := r.setVersion(*next); err != nil {
		return err
	}
	if err := r.commitAndPush(ctx, "[Release] Move on from "+tag+" to "+*next, xcconfig); err != nil {
		return err
	}
	fmt.Printf("Released %s. master is on %s.\n", version, *next)
	return nil
}

// notes returns What's New for version after the maintainer edits it: what an
// earlier run committed, or drafted for the same build, or else Claude's
// draft of what changed after last, up to the build's commit. The draft stays
// in tmp until the release commits it, so a run that stops leaves the
// checkout clean.
func (r repo) notes(ctx context.Context, version, number, last, build string, server servers) (string, error) {
	path := r.draftPath(version, number)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		text, err := os.ReadFile(r.notesPath(version))
		if os.IsNotExist(err) {
			drafted, err := r.draft(ctx, last, build, server, draftNotes)
			if err != nil {
				return "", err
			}
			text = []byte(drafted + "\n")
		} else if err != nil {
			return "", errors.WithStack(err)
		}
		if err := writeFile(path, text); err != nil {
			return "", err
		}
	}
	editor := os.Getenv("EDITOR")
	if editor == "" {
		editor = "vi"
	}
	cmd := exec.CommandContext(ctx, "sh", "-c", editor+` "$1"`, "sh", path) //nolint:gosec // The maintainer's own editor.
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return "", errors.Wrap(err, "edit What's New")
	}
	data, err := os.ReadFile(path) //nolint:gosec // The file just edited.
	if err != nil {
		return "", errors.WithStack(err)
	}
	notes := strings.TrimSpace(string(data))
	return notes, checkNotes(notes, server)
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return errors.WithStack(err)
	}
	return errors.WithStack(os.WriteFile(path, data, 0o644)) //nolint:gosec // A committed file, or its draft.
}

// notesPrompt asks Claude for What's New from the app's commits, which go
// on its stdin, naming the server the app needs only when it changed.
func notesPrompt(server servers) string {
	prompt := fmt.Sprintf(`Write the App Store "What's New" text for a release of the Shisho app, an iPhone and iPad app for reading and listening to the books on your own Shisho server. It's read by people who are interested in knowing what changed since the last version so that they can confirm if a bug they've encountered is fixed or so they can see what new features to look forward to and try out. The app's commits since its last release are below.

Cover only what someone using the app will notice: what they can do now, what works better, and what was fixed. Describe each from their side, in plain words, naming screens and controls as the app shows them, with its capitalized terms such as Book, List, To Read and Read-through. Leave out tests, tooling, refactors, internal names, and server or web changes the app doesn't show. Fold commits about the same feature into one line, and leave out changes nobody would notice, but keep fixes someone may have run into, however small.

Group the lines by the area of the app they're about, under a short heading naming it the way someone using the app thinks of it, such as "Audiobooks", "Downloads" or "Reading Stats", never by kind of change such as "New" or "Fixed". Pick areas that fit this release's changes, and split one that runs long. A line that doesn't clearly belong to an area, or would be its area's only line, goes in a last group headed "Other" instead. Put the area that matters most first, with Other always last, and the line that matters most first in each group, new things before fixes. Write each heading alone on its line, each item as one short sentence on a line starting with "- ", and a blank line between groups. When there would be only one group, as in a release with a few lines, leave out the headings and write the lines alone.

App Store Connect shows plain text: no Markdown, bold, or emoji. No marketing, no em dashes, and no mention of commits, pull requests, or issue numbers. Never use "read" or "reading" as a noun for a record; say Read-through or reading history. Keep the whole text under %d characters, App Store Connect's limit. Print only the text.`, maxNotes)
	switch {
	case server.raised:
		prompt += fmt.Sprintf("\n\nThis release needs Shisho %s or newer on the server, up from Shisho %s. End with a line on its own saying so, such as \"Needs Shisho %s or newer on your server.\"", server.now, server.was, server.now)
	case server.now != server.was:
		prompt += fmt.Sprintf("\n\nThis release works with Shisho %s or newer on the server, down from Shisho %s. End with a line on its own saying so, such as \"Works with Shisho %s or newer on your server.\"", server.now, server.was, server.now)
	}
	return prompt
}

// draft is What's New for the app's commits after last up to build, as
// drafter writes it from notesPrompt: `release` and `changes` share it.
func (r repo) draft(ctx context.Context, last, build string, server servers,
	drafter func(ctx context.Context, prompt, changes string) (string, error),
) (string, error) {
	changes, err := r.changes(ctx, last, build)
	if err != nil {
		return "", err
	}
	return drafter(ctx, notesPrompt(server), changes)
}

func draftNotes(ctx context.Context, prompt, changes string) (string, error) {
	// No tools: it only turns the commits into text.
	cmd := exec.CommandContext(ctx, "claude", "-p", prompt, "--tools", "", "--strict-mcp-config", "--no-session-persistence")
	cmd.Stdin = strings.NewReader(changes)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", errors.Wrap(err, "draft What's New with claude")
	}
	return strings.TrimSpace(string(out)), nil
}

// commitAndPush commits only file, when it changed, and pushes master.
func (r repo) commitAndPush(ctx context.Context, subject, file string) error {
	if _, err := r.git(ctx, "add", "--", file); err != nil {
		return err
	}
	if staged, err := r.git(ctx, "diff", "--cached", "--name-only"); err != nil {
		return err
	} else if staged != "" {
		if _, err := r.git(ctx, "commit", "-q", "-m", subject, "--", file); err != nil {
			return err
		}
	}
	if _, err := r.git(ctx, "push", "origin", "master"); err == nil {
		return nil
	}
	// A merge while the maintainer confirmed leaves master behind origin's.
	// The commit touches only the release's own file, so it goes on top.
	if _, err := r.git(ctx, "pull", "--rebase", "--quiet", "origin", "master"); err != nil {
		_, _ = r.git(ctx, "rebase", "--abort")
		return err
	}
	_, err := r.git(ctx, "push", "origin", "master")
	return err
}

// buildCommit is the commit a build came from: its number is the run number
// of TestFlight's workflow. App Store Connect has the build, so the run
// uploaded it.
func buildCommit(ctx context.Context, number string) (string, error) {
	run, err := findRun(ctx, number)
	return run.HeadSHA, err
}

// uploadedBuildCommit is buildCommit for a number App Store Connect hasn't
// vouched for. A run that found no app change has a number too, but made no
// build. Only a run's first attempt uploads: the workflow refuses reruns.
func uploadedBuildCommit(ctx context.Context, number string) (string, error) {
	run, err := findRun(ctx, number)
	if err != nil {
		return "", err
	}
	//nolint:gosec // The run's id is what gh printed.
	view, err := exec.CommandContext(ctx, "gh", "run", "view", run.DatabaseID.String(), "--attempt", "1", "--json", "jobs").Output()
	if err != nil {
		return "", errors.Wrapf(err, "read TestFlight run %s", number)
	}
	if ran, err := uploaded(view); err != nil {
		return "", err
	} else if !ran {
		return "", errors.Errorf("TestFlight run %s uploaded nothing, so there's no build %s", number, number)
	}
	return run.HeadSHA, nil
}

func findRun(ctx context.Context, number string) (workflowRun, error) {
	out, err := exec.CommandContext(ctx, "gh", "run", "list", "--workflow", "testflight.yml", "--branch", "master",
		"--limit", "1000", "--json", "number,databaseId,headSha").Output()
	if err != nil {
		return workflowRun{}, errors.Wrap(err, "list TestFlight's runs")
	}
	return runOf(out, number)
}

type workflowRun struct {
	Number     json.Number `json:"number"`
	DatabaseID json.Number `json:"databaseId"`
	HeadSHA    string      `json:"headSha"`
}

func runOf(listing []byte, number string) (workflowRun, error) {
	var runs []workflowRun
	if err := json.NewDecoder(bytes.NewReader(listing)).Decode(&runs); err != nil {
		return workflowRun{}, errors.WithStack(err)
	}
	for _, run := range runs {
		if run.Number.String() == number {
			return run, nil
		}
	}
	return workflowRun{}, errors.Errorf("no TestFlight run %s, so its build's commit is unknown", number)
}

// uploaded says whether a TestFlight run's upload step succeeded, from `gh
// run view --json jobs`; a step after it can fail its job.
func uploaded(view []byte) (bool, error) {
	type step struct {
		Name       string `json:"name"`
		Conclusion string `json:"conclusion"`
	}
	var run struct {
		Jobs []struct {
			step
			Steps []step `json:"steps"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(view, &run); err != nil {
		return false, errors.WithStack(err)
	}
	for _, job := range run.Jobs {
		if job.Name != "Upload to TestFlight" {
			continue
		}
		for _, s := range job.Steps {
			if s.Name == "Sign and upload" {
				return s.Conclusion == "success", nil
			}
		}
	}
	return false, nil
}

// draftPath is where What's New for a build waits until a release commits
// it. Each build has its own, as each covers the commits up to it.
func (r repo) draftPath(version, number string) string {
	return r.path(filepath.Join("tmp", "app-store", "whats-new-"+version+"-build-"+number+".txt"))
}

// noArguments fails on what flag parsing stopped at, such as a second --
// from `mise ios:release -- -build 82 -- -screenshots DIR`, which would
// otherwise drop the flags after it.
func noArguments(flags *flag.FlagSet) error {
	if flags.NArg() > 0 {
		return errors.Errorf("unexpected %q; pass every flag after a single --, as in `mise ios:release -- -build 82 -screenshots DIR`",
			strings.Join(flags.Args(), " "))
	}
	return nil
}

func confirm(ctx context.Context, question string) bool {
	return confirmFrom(ctx, os.Stdin, question)
}

// confirmFrom asks a yes or no question, taking Ctrl-C, which main turns
// into ctx's end, as no.
func confirmFrom(ctx context.Context, in io.Reader, question string) bool {
	fmt.Print(question, " [y/N] ")
	answer := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(in).ReadString('\n')
		answer <- line
	}()
	select {
	case line := <-answer:
		return ctx.Err() == nil && strings.EqualFold(strings.TrimSpace(line), "y")
	case <-ctx.Done():
		fmt.Println()
		return false
	}
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}
