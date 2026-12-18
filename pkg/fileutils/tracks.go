package fileutils

import (
	stderrors "errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"

	"github.com/pkg/errors"
)

// GenerateOrganizedTrackFileName names Track index (from 1) of a File of
// count Tracks when Organize file structure is on: the File's organized name
// with the Track number, zero-padded to the Track count and at least two
// digits, as in `Title {Narrator} - 01.mp3` (ADR 0035). The name carries the
// play order, so Tracks sort right in any file browser.
func GenerateOrganizedTrackFileName(opts OrganizedNameOptions, originalFilepath string, index, count int) string {
	name := GenerateOrganizedFileName(opts, originalFilepath)
	ext := filepath.Ext(name)
	width := max(2, len(strconv.Itoa(count)))
	return fmt.Sprintf("%s - %0*d%s", name[:len(name)-len(ext)], width, index, ext)
}

// PlanOrganizedTrackPaths returns where each Track of a File goes when it is
// organized into dir, in play order. A destination another file holds on
// disk, or that opts.Claimed reports held, gets a numbered suffix. The
// File's own Tracks never count as holding a destination, since they all
// move; MoveTracks takes care of Tracks that trade names.
func PlanOrganizedTrackPaths(paths []string, dir string, opts OrganizedNameOptions) []string {
	own := make(map[string]bool, len(paths))
	for _, p := range paths {
		own[p] = true
	}
	planned := map[string]bool{}
	taken := func(path string) bool {
		if planned[path] {
			return true
		}
		if opts.Claimed != nil && opts.Claimed(path) {
			return true
		}
		if own[path] {
			return false
		}
		_, err := os.Stat(path)
		return !os.IsNotExist(err)
	}
	out := make([]string, len(paths))
	for i, p := range paths {
		target := filepath.Join(dir, GenerateOrganizedTrackFileName(opts, p, i+1, len(paths)))
		if taken(target) {
			ext := filepath.Ext(target)
			base := target[:len(target)-len(ext)]
			for n := 1; n < 1000; n++ {
				candidate := fmt.Sprintf("%s (%d)%s", base, n, ext)
				if !taken(candidate) {
					target = candidate
					break
				}
			}
		}
		planned[target] = true
		out[i] = target
	}
	return out
}

// MoveTracks moves each Track of one File from from[i] to to[i], creating
// the folders it needs. A Track whose path another Track is moving to goes
// through a temporary name first, so Tracks can trade names. The first
// Track's covers and file Sidecar, which are named after it, move with it,
// and so does its Book Sidecar when includeBookSidecar is set, as for a Book
// keyed by the File at a library root. A destination another file holds is
// never replaced: the move fails instead.
//
// A move that fails part way puts back everything it moved and returns the
// error, so a File never ends up split across two folders. On success it
// returns undo, which puts everything back: the caller runs it when
// recording the new paths fails.
func MoveTracks(from, to []string, includeBookSidecar bool) (undo func() error, err error) {
	if len(from) != len(to) {
		return nil, errors.Errorf("%d Tracks but %d destinations", len(from), len(to))
	}
	var steps []trackStep
	for i := range from {
		if from[i] != to[i] {
			steps = append(steps, trackStep{src: from[i], dst: to[i]})
		}
	}
	if len(from) > 0 && from[0] != to[0] {
		steps = append(steps, associatedSteps(from[0], to[0], includeBookSidecar)...)
	}

	done, created, err := moveTrackSteps(steps, false)
	undo = func() error {
		back := make([]trackStep, len(done))
		for i, s := range done {
			back[len(done)-1-i] = trackStep{src: s.dst, dst: s.src}
		}
		// Every move is tried, so one file that can't go back doesn't strand
		// the rest.
		_, _, err := moveTrackSteps(back, true)
		// Folders the move made are removed only once empty, so nothing
		// that failed to go back, or arrived since, is lost.
		for i := len(created) - 1; i >= 0; i-- {
			removeEmptyFolders(created[i])
		}
		return err
	}
	if err != nil {
		if undoErr := undo(); undoErr != nil {
			return nil, errors.Wrapf(err, "and putting the moved Tracks back failed (%v)", undoErr)
		}
		return nil, err
	}
	return undo, nil
}

// associatedSteps are the moves of the covers and file Sidecar named after a
// first Track at from, and of its Book Sidecar when includeBookSidecar is
// set, to follow it to to.
func associatedSteps(from, to string, includeBookSidecar bool) []trackStep {
	var steps []trackStep
	add := func(src, dst string) {
		if _, err := os.Stat(src); err == nil {
			steps = append(steps, trackStep{src: src, dst: dst})
		}
	}
	for _, ext := range CoverImageExtensions {
		add(from+".cover"+ext, to+".cover"+ext)
	}
	add(from+".metadata.json", to+".metadata.json")
	if includeBookSidecar {
		add(filepath.Join(filepath.Dir(from), getBaseNameWithoutExt(from)+".metadata.json"),
			filepath.Join(filepath.Dir(to), getBaseNameWithoutExt(to)+".metadata.json"))
	}
	return steps
}

// removeEmptyFolders removes dir and the folders inside it, deepest first,
// keeping every one that still holds a file.
func removeEmptyFolders(dir string) {
	var dirs []string
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			dirs = append(dirs, path)
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i])
	}
}

// moveTrackSteps makes each move, the ones whose source another move needs
// through a temporary name first. A destination something already holds
// fails the move rather than being replaced. It stops at the first failure,
// or with keepGoing makes every other move it can and returns every failure.
// It returns the moves it made, each from its source to where the file is
// now, and the topmost folders it created.
func moveTrackSteps(steps []trackStep, keepGoing bool) (done []trackStep, created []string, err error) {
	var errs []error
	failed := make([]bool, len(steps))
	fail := func(i int, err error) bool {
		errs = append(errs, err)
		failed[i] = true
		return !keepGoing
	}
	targets := map[string]bool{}
	for _, s := range steps {
		targets[s.dst] = true
	}
	current := make([]string, len(steps))
	for i, s := range steps {
		current[i] = s.src
		if !targets[s.src] {
			continue
		}
		ext := filepath.Ext(s.src)
		temp := generateUniqueFilepath(fmt.Sprintf("%s.organizing-%d%s", s.src[:len(s.src)-len(ext)], os.Getpid(), ext), "", nil)
		if err := MoveNoReplace(s.src, temp); err != nil {
			if fail(i, err) {
				return done, created, stderrors.Join(errs...)
			}
			continue
		}
		current[i] = temp
		done = append(done, trackStep{src: s.src, dst: temp})
	}
	for i, s := range steps {
		if failed[i] {
			continue
		}
		dir := filepath.Dir(s.dst)
		if root := FirstMissingDir(dir); root != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				if fail(i, errors.WithStack(err)) {
					return done, created, stderrors.Join(errs...)
				}
				continue
			}
			created = append(created, root)
		}
		if err := MoveNoReplace(current[i], s.dst); err != nil {
			if fail(i, err) {
				return done, created, stderrors.Join(errs...)
			}
			continue
		}
		if current[i] == s.src {
			done = append(done, s)
			continue
		}
		for j := range done {
			if done[j].src == s.src {
				done[j].dst = s.dst
			}
		}
	}
	return done, created, stderrors.Join(errs...)
}

// MoveNoReplace moves src to dst and fails, leaving both alone, when dst
// already exists. Checking first and then renaming would replace a file that
// appeared between the two, so the move links dst to src, which the system
// refuses for a taken name, then removes src. Where links don't work, as
// across filesystems or on some network shares, it copies into a file it
// creates only when the name is free.
func MoveNoReplace(src, dst string) error {
	linkErr := os.Link(src, dst)
	if linkErr == nil {
		if err := os.Remove(src); err != nil {
			_ = os.Remove(dst)
			return errors.WithStack(err)
		}
		return nil
	}
	if errors.Is(linkErr, fs.ErrExist) {
		return errors.Errorf("%s already exists", dst)
	}
	if err := copyFileTo(src, dst, os.O_EXCL); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return errors.Errorf("%s already exists", dst)
		}
		return err
	}
	if err := os.Remove(src); err != nil {
		_ = os.Remove(dst)
		return errors.WithStack(err)
	}
	return nil
}

// trackStep is one move MoveTracks made, which undo reverses.
type trackStep struct{ src, dst string }

// FirstMissingDir returns the topmost missing folder on the way to dir, or
// "" when dir exists: the one MkdirAll would create first.
func FirstMissingDir(dir string) string {
	if _, err := os.Stat(dir); err == nil {
		return ""
	}
	cur := dir
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return cur
		}
		if _, err := os.Stat(parent); err == nil {
			return cur
		}
		cur = parent
	}
}
