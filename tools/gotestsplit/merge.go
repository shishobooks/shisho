package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

var errMergeFlagsInvalid = errors.New("merge requires -junit-dir and -fresh-dir")

// cmdMerge folds a run's fresh JUnit files into the timing cache. Each shard
// that wrote any fresh file has every one of its cached files replaced, not
// overlaid: a shard writes one file per step, and the number of steps
// changes with the plan. A run that split a package wrote junit-I-2.xml and
// up, which a later run keeping it whole never rewrites, and ReadHistory
// lets later files win, so the stale steps would outvote the fresh times
// for good. A shard that wrote nothing, as when it failed before any test
// ran, keeps its cached files.
func cmdMerge(_ context.Context, argv []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("merge", flag.ContinueOnError)
	fs.SetOutput(stderr)
	junitDir := fs.String("junit-dir", "", "the timing cache to merge into (required)")
	freshDir := fs.String("fresh-dir", "", "directory of this run's JUnit XML, from every shard (required)")
	if err := fs.Parse(argv); err != nil {
		return err
	}
	if *junitDir == "" || *freshDir == "" {
		return errMergeFlagsInvalid
	}

	fresh, err := junitFilesByShard(*freshDir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*junitDir, 0o755); err != nil {
		return err
	}
	cached, err := junitFilesByShard(*junitDir)
	if err != nil {
		return err
	}
	for shard := range fresh {
		for _, name := range cached[shard] {
			if err := os.Remove(filepath.Join(*junitDir, name)); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "replaced %s (shard %d reported fresh times)\n", name, shard)
		}
	}
	for _, names := range fresh {
		for _, name := range names {
			data, err := os.ReadFile(filepath.Join(*freshDir, name))
			if err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(*junitDir, name), data, 0o600); err != nil {
				return err
			}
		}
	}
	return nil
}

// junitFilesByShard returns the names of dir's junit-<shard>-<step>.xml
// files by shard index. A missing dir has none.
func junitFilesByShard(dir string) (map[int][]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	byShard := map[int][]string{}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		shard, ok := junitShard(e.Name())
		if !ok {
			continue
		}
		byShard[shard] = append(byShard[shard], e.Name())
	}
	return byShard, nil
}
