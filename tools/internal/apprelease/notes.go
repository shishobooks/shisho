package apprelease

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/pkg/errors"
)

// Servers are the minimum server at the last release and at this build. The
// notes name the server only when it changed, and have to when it went up:
// one that's been out a while needs no reminder every release.
type Servers struct {
	Was, Now string
	Raised   bool
}

// NewServers compares the minimum server at the last release and now.
func NewServers(was, now string) (Servers, error) {
	raised, err := IsLater(now, was)
	return Servers{Was: was, Now: now, Raised: raised}, err
}

// Servers are the minimum server at from and at to. A commit from before
// the app had one, as a preview's range can start or end at, counts as no
// change.
func (r Repo) Servers(ctx context.Context, from, to string) (Servers, error) {
	if has, err := r.hasInstallFile(ctx, to); err != nil || !has {
		return Servers{}, err
	}
	now, err := r.MinimumServer(ctx, to)
	if err != nil {
		return Servers{}, err
	}
	if has, err := r.hasInstallFile(ctx, from); err != nil {
		return Servers{}, err
	} else if !has {
		return Servers{Was: now, Now: now}, nil
	}
	was, err := r.MinimumServer(ctx, from)
	if err != nil {
		return Servers{}, err
	}
	return NewServers(was, now)
}

func (r Repo) hasInstallFile(ctx context.Context, commit string) (bool, error) {
	listed, err := r.Git(ctx, "ls-tree", "--name-only", commit, "--", r.InstallFile)
	return listed != "", err
}

// NotesFile is version's notes, relative to the checkout.
func (r Repo) NotesFile(version string) string {
	return filepath.Join(r.NotesDir, version+".txt")
}

// NotesPath is version's notes in the checkout.
func (r Repo) NotesPath(version string) string { return r.Path(r.NotesFile(version)) }

// DraftPath is where the notes for a build wait until a release commits
// them. Each build has its own, as each covers the commits up to it.
func (r Repo) DraftPath(version, number string) string {
	return r.Path(filepath.Join(r.DraftDir, "whats-new-"+version+"-build-"+number+".txt"))
}

// CheckNotes fails on notes the store or the reader would reject, and on
// ones that don't say this release needs a newer server, when it does.
func (p Platform) CheckNotes(notes string, s Servers) error {
	switch {
	case strings.TrimSpace(notes) == "":
		return errors.Errorf("%s can't be empty", p.Notes)
	case len([]rune(notes)) > p.MaxNotes:
		return errors.Errorf("%s can't be over %d characters", p.Notes, p.MaxNotes)
	case s.Raised && !strings.Contains(notes, "Shisho "+s.Now+" or newer"):
		return errors.Errorf("this release raises the minimum server version, so %s must say it needs Shisho %s or newer", p.Notes, s.Now)
	case strings.ContainsRune(notes, 0x2014):
		return errors.Errorf("%s can't have an em dash", p.Notes)
	}
	return nil
}

// Drafter writes the notes from prompt and the app's commits.
type Drafter func(ctx context.Context, prompt, changes string) (string, error)

// Notes returns the notes for version after the maintainer edits them,
// starting from the first of:
//
//   - the draft an earlier run left for the same build;
//   - the notes an earlier run committed for the version;
//   - Claude's draft of what changed after last, up to the build's commit;
//   - an empty file, before the first release, which has no last to go by.
//
// The draft stays in DraftDir until the release commits it, so a run that
// stops leaves the checkout clean.
func (r Repo) Notes(ctx context.Context, version, number, last, build string, server Servers, drafter Drafter) (string, error) {
	path := r.DraftPath(version, number)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		text, err := os.ReadFile(r.NotesPath(version))
		switch {
		case os.IsNotExist(err) && last == "":
			text = nil
		case os.IsNotExist(err):
			drafted, err := r.Draft(ctx, last, build, server, drafter)
			if err != nil {
				return "", err
			}
			text = []byte(drafted + "\n")
		case err != nil:
			return "", errors.WithStack(err)
		}
		if err := WriteFile(path, text); err != nil {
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
		return "", errors.Wrapf(err, "edit %s", r.Platform.Notes)
	}
	data, err := os.ReadFile(path) //nolint:gosec // The file just edited.
	if err != nil {
		return "", errors.WithStack(err)
	}
	notes := strings.TrimSpace(string(data))
	return notes, r.CheckNotes(notes, server)
}

// NotesPrompt asks Claude for the notes from the app's commits, which go on
// its stdin, naming the server the app needs only when it changed.
func (p Platform) NotesPrompt(server Servers) string {
	prompt := fmt.Sprintf(`Write %s for reading and listening to the books on your own Shisho server. It's read by people who are interested in knowing what changed since the last version so that they can confirm if a bug they've encountered is fixed or so they can see what new features to look forward to and try out. The app's commits since its last release are below.

Cover only what someone using the app will notice: what they can do now, what works better, and what was fixed. Describe each from their side, in plain words, naming screens and controls as the app shows them, with its capitalized terms such as Book, List, To Read and Read-through. Leave out tests, tooling, refactors, internal names, and server or web changes the app doesn't show. Fold commits about the same feature into one line, and leave out changes nobody would notice, but keep fixes someone may have run into, however small.

%s

%s shows plain text: no Markdown, bold, or emoji. No marketing, no em dashes, and no mention of commits, pull requests, or issue numbers. Never use "read" or "reading" as a noun for a record; say Read-through or reading history. Keep the whole text under %d characters, %s's limit. Print only the text.`,
		p.App, p.Layout, p.Store, p.MaxNotes, p.Store)
	switch {
	case server.Raised:
		prompt += fmt.Sprintf("\n\nThis release needs Shisho %s or newer on the server, up from Shisho %s. End with a line on its own saying so, such as \"Needs Shisho %s or newer on your server.\"", server.Now, server.Was, server.Now)
	case server.Now != server.Was:
		prompt += fmt.Sprintf("\n\nThis release works with Shisho %s or newer on the server, down from Shisho %s. End with a line on its own saying so, such as \"Works with Shisho %s or newer on your server.\"", server.Now, server.Was, server.Now)
	}
	return prompt
}

// Draft is the notes for the app's commits after last up to build, as
// drafter writes them from NotesPrompt: `release` and `changes` share it.
func (r Repo) Draft(ctx context.Context, last, build string, server Servers, drafter Drafter) (string, error) {
	changes, err := r.Changes(ctx, last, build)
	if err != nil {
		return "", err
	}
	return drafter(ctx, r.NotesPrompt(server), changes)
}

// DraftWithClaude is the Drafter the commands use: Claude Code, with no
// tools, as it only turns the commits into text.
func DraftWithClaude(ctx context.Context, prompt, changes string) (string, error) {
	cmd := exec.CommandContext(ctx, "claude", "-p", prompt, "--tools", "", "--strict-mcp-config", "--no-session-persistence")
	cmd.Stdin = strings.NewReader(changes)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", errors.Wrap(err, "draft the notes with claude")
	}
	return strings.TrimSpace(string(out)), nil
}
