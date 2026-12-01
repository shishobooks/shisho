package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

var errMergeFlagsInvalid = errors.New("merge requires -junit-dir and -fresh-dir")

// historyFile is the one file merge leaves in the timing cache.
const historyFile = "history.xml"

// chunkDecay is the most a chunk's time lowers a test's in one run, as a
// share of the time it had: 0.9 lowers it by at most a tenth.
const chunkDecay = 0.9

// cmdMerge folds a run's fresh JUnit files into the timing cache, test by
// test: each test the run timed takes its fresh time, except that a time
// from a chunk of a package lowers it only slowly (chunkDecay), and every
// other test keeps the time the cache had, as one the run never reached
// does. The cache
// becomes one file. Kept as the shards' own files, a file's name would decide
// which time wins, since ReadHistory lets later files win: a run that split a
// package writes step files a later run keeping it whole never rewrites, and
// a shard that fails to report keeps files for packages that have since moved
// shards, and either outvotes the fresh times.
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

	merged, err := ReadHistory(*junitDir)
	if err != nil {
		return err
	}
	fresh, err := ReadHistory(*freshDir)
	if err != nil {
		return err
	}
	chunked, err := chunkedIn(*freshDir)
	if err != nil {
		return err
	}
	var updated int
	for pkg, tests := range fresh {
		if merged[pkg] == nil {
			merged[pkg] = map[string]float64{}
		}
		for test, seconds := range tests {
			// A chunk shares the runner with less than the whole package
			// does, so its tests time faster. Taken as they are, they'd
			// bring a package the planner split back under the cap, to run
			// whole and slow again the next time, back and forth. Lowered a
			// little a run, a split package runs whole only once in a while,
			// which times it again as a whole, and an old slow time that no
			// whole run replaces still wears away.
			if cached, ok := merged[pkg][test]; ok && chunked[pkg] && seconds < cached {
				seconds = math.Max(seconds, math.Round(cached*chunkDecay*1000)/1000)
			}
			merged[pkg][test] = seconds
			updated++
		}
	}

	if err := os.MkdirAll(*junitDir, 0o755); err != nil {
		return err
	}
	// The history is in place before the files it replaces go, so a merge
	// that fails leaves the cache as it was.
	if err := writeHistory(filepath.Join(*junitDir, historyFile), merged); err != nil {
		return err
	}
	entries, err := os.ReadDir(*junitDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".xml") || e.Name() == historyFile {
			continue
		}
		if err := os.Remove(filepath.Join(*junitDir, e.Name())); err != nil {
			return err
		}
	}
	fmt.Fprintf(stdout, "merged %d fresh test times into %s\n", updated, historyFile)
	return nil
}

// writeHistory writes h to path as JUnit XML that ReadHistory reads back,
// in a stable order.
func writeHistory(path string, h History) error {
	suites := junitTestSuites{}
	pkgs := make([]string, 0, len(h))
	for pkg := range h {
		pkgs = append(pkgs, pkg)
	}
	sort.Strings(pkgs)
	for _, pkg := range pkgs {
		suite := junitTestSuite{Name: pkg}
		tests := make([]string, 0, len(h[pkg]))
		for test := range h[pkg] {
			tests = append(tests, test)
		}
		sort.Strings(tests)
		for _, test := range tests {
			suite.TestCases = append(suite.TestCases, junitTestCase{Name: test, Time: h[pkg][test]})
		}
		suites.TestSuites = append(suites.TestSuites, suite)
	}
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "\t")
	if err := enc.Encode(suites); err != nil {
		return err
	}
	// Written beside it and renamed over it, so the old history stays whole
	// until the new one is. The temporary name isn't .xml, which ReadHistory
	// would read.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// chunkedIn returns the packages any JUnit file in dir marks as run in a
// chunk.
func chunkedIn(dir string) (map[string]bool, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	chunked := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".xml") {
			continue
		}
		pkgs, err := chunkedPackages(filepath.Join(dir, e.Name()))
		if err != nil {
			// ReadHistory skips a file it can't read too.
			continue
		}
		for pkg := range pkgs {
			chunked[pkg] = true
		}
	}
	return chunked, nil
}
