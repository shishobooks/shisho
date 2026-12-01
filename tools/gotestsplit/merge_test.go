package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jstemmer/go-junit-report/v2/gtr"
)

// junitXML returns a JUnit file with one suite, pkg, holding cases, each a
// name and its time; a negative time writes a test go test never reported a
// result for, as when the run timed out while it ran.
func junitXML(pkg string, cases map[string]float64) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n<testsuites>\n")
	fmt.Fprintf(&b, "\t<testsuite name=%q>\n", pkg)
	for name, seconds := range cases {
		if seconds < 0 {
			fmt.Fprintf(&b, "\t\t<testcase name=%q time=\"0.000\"><error message=\"No test result found\"></error></testcase>\n", name)
			continue
		}
		fmt.Fprintf(&b, "\t\t<testcase name=%q time=\"%.3f\"></testcase>\n", name, seconds)
	}
	b.WriteString("\t</testsuite>\n</testsuites>\n")
	return b.String()
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func merge(t *testing.T, cache, fresh string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if err := cmdMerge(context.Background(), []string{"-junit-dir=" + cache, "-fresh-dir=" + fresh}, &stdout, &stderr); err != nil {
		t.Fatalf("cmdMerge: %v\n%s", err, stderr.String())
	}
}

func readTimings(t *testing.T, dir string) Timings {
	t.Helper()
	timings, err := ReadTimings(dir)
	if err != nil {
		t.Fatal(err)
	}
	return timings
}

func readHistory(t *testing.T, dir string) History {
	t.Helper()
	h, err := ReadHistory(dir)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// A run that split a package wrote step files a later run, keeping it
// whole, never writes. Left in the cache they'd outvote the fresh times,
// since later files win in ReadHistory, and freeze the plan.
func TestCmdMerge_FreshTimesWinOverStaleStepFiles(t *testing.T) {
	t.Parallel()
	cache, fresh := t.TempDir(), t.TempDir()
	writeFiles(t, cache, map[string]string{
		"junit-1-1.xml": junitXML("pkg/migrations", map[string]float64{"TestA": 300}),
		"junit-1-2.xml": junitXML("pkg/migrations", map[string]float64{"TestA": 20, "TestB": 20}),
	})
	writeFiles(t, fresh, map[string]string{
		"junit-1-1.xml": junitXML("pkg/migrations", map[string]float64{"TestA": 400, "TestB": 350}),
	})

	merge(t, cache, fresh)

	want := History{"pkg/migrations": {"TestA": 400, "TestB": 350}}
	if got := readHistory(t, cache); !reflect.DeepEqual(got, want) {
		t.Fatalf("history after merge:\n got=%v\nwant=%v", got, want)
	}
}

// A package can move to another shard, and a shard can fail to report.
// The fresh time still wins, whichever shard's file the stale one is in.
func TestCmdMerge_FreshTimesWinAcrossShards(t *testing.T) {
	t.Parallel()
	cache, fresh := t.TempDir(), t.TempDir()
	writeFiles(t, cache, map[string]string{
		"junit-1-2.xml": junitXML("pkg/big", map[string]float64{"TestBig": 50}),
	})
	writeFiles(t, fresh, map[string]string{
		"junit-0-1.xml": junitXML("pkg/big", map[string]float64{"TestBig": 800}),
	})

	merge(t, cache, fresh)

	if got := readHistory(t, cache)["pkg/big"]["TestBig"]; got != 800 {
		t.Fatalf("TestBig after merge = %v, want the fresh 800", got)
	}
}

// A shard that hit go test's timeout reports the test it was in with no
// result and a zero time, and leaves out the tests it never started. Both
// keep what the cache knew, or a timeout would shrink the package's
// estimate and keep it whole to time out again.
func TestCmdMerge_KeepsCachedTimesForTestsWithoutAResult(t *testing.T) {
	t.Parallel()
	cache, fresh := t.TempDir(), t.TempDir()
	writeFiles(t, cache, map[string]string{
		"junit-1-1.xml": junitXML("pkg/slow", map[string]float64{"TestDone": 10, "TestInterrupted": 90, "TestNeverStarted": 80}),
	})
	writeFiles(t, fresh, map[string]string{
		"junit-1-1.xml": junitXML("pkg/slow", map[string]float64{"TestDone": 12, "TestInterrupted": -1}),
	})

	merge(t, cache, fresh)

	want := History{"pkg/slow": {"TestDone": 12, "TestInterrupted": 90, "TestNeverStarted": 80}}
	if got := readHistory(t, cache); !reflect.DeepEqual(got, want) {
		t.Fatalf("history after merge:\n got=%v\nwant=%v", got, want)
	}
}

// The merged cache is one file, so no file's name decides which time wins.
func TestCmdMerge_LeavesOneHistoryFile(t *testing.T) {
	t.Parallel()
	cache, fresh := t.TempDir(), t.TempDir()
	writeFiles(t, cache, map[string]string{
		"junit-0-1.xml": junitXML("pkg/a", map[string]float64{"TestA": 1}),
		"junit-1-2.xml": junitXML("pkg/b", map[string]float64{"TestB": 2}),
	})
	writeFiles(t, fresh, map[string]string{
		"junit-0-1.xml": junitXML("pkg/a", map[string]float64{"TestA": 3}),
	})

	merge(t, cache, fresh)

	entries, err := os.ReadDir(cache)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !reflect.DeepEqual(names, []string{historyFile}) {
		t.Fatalf("cache files after merge = %v, want only %s", names, historyFile)
	}
	want := History{"pkg/a": {"TestA": 3}, "pkg/b": {"TestB": 2}}
	if got := readHistory(t, cache); !reflect.DeepEqual(got, want) {
		t.Fatalf("history after merge:\n got=%v\nwant=%v", got, want)
	}
}

// The first run on a branch, or after the cache expired, restores nothing.
func TestCmdMerge_MakesAMissingCacheDir(t *testing.T) {
	t.Parallel()
	cache, fresh := filepath.Join(t.TempDir(), "cache"), t.TempDir()
	writeFiles(t, fresh, map[string]string{
		"junit-0-1.xml": junitXML("pkg/a", map[string]float64{"TestA": 1}),
	})

	merge(t, cache, fresh)

	if got, want := readHistory(t, cache), (History{"pkg/a": {"TestA": 1}}); !reflect.DeepEqual(got, want) {
		t.Fatalf("history after merge:\n got=%v\nwant=%v", got, want)
	}
}

func TestCmdMerge_RequiresBothDirs(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"-junit-dir=a"}, {"-fresh-dir=b"}, {}} {
		var stdout, stderr bytes.Buffer
		if err := cmdMerge(context.Background(), args, &stdout, &stderr); err == nil {
			t.Errorf("cmdMerge(%v): want an error", args)
		}
	}
}

// A merge that can't write the history leaves the cache as it was.
func TestCmdMerge_KeepsTheCacheWhenItCantWriteTheHistory(t *testing.T) {
	t.Parallel()
	cache, fresh := t.TempDir(), t.TempDir()
	writeFiles(t, cache, map[string]string{
		"junit-0-1.xml": junitXML("pkg/a", map[string]float64{"TestA": 1}),
	})
	// Nothing can be written where a folder is.
	if err := os.Mkdir(filepath.Join(cache, historyFile), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, fresh, map[string]string{
		"junit-0-1.xml": junitXML("pkg/a", map[string]float64{"TestA": 3}),
	})

	var stdout, stderr bytes.Buffer
	if err := cmdMerge(context.Background(), []string{"-junit-dir=" + cache, "-fresh-dir=" + fresh}, &stdout, &stderr); err == nil {
		t.Fatal("cmdMerge: want an error")
	}
	if _, err := os.Stat(filepath.Join(cache, "junit-0-1.xml")); err != nil {
		t.Fatalf("the cached times are gone: %v", err)
	}
}

// writeChunk writes a JUnit file to dir as run does for a package it ran in
// a chunk, with -run: each case a test and its seconds.
func writeChunk(t *testing.T, dir, name, pkg string, cases map[string]float64) {
	t.Helper()
	var tests []gtr.Test
	for test, seconds := range cases {
		tests = append(tests, gtr.Test{Name: test, Result: gtr.Pass, Duration: time.Duration(seconds * float64(time.Second))})
	}
	report := gtr.Report{Packages: []gtr.Package{{Name: pkg, Tests: tests}}}
	if err := writeJUnit(filepath.Join(dir, name), report, true); err != nil {
		t.Fatal(err)
	}
}

// A chunk runs on its own and times far faster than its package does
// whole, so its times are kept apart from the whole-run times, not over
// them.
func TestCmdMerge_KeepsChunkTimesApartFromWholeTimes(t *testing.T) {
	t.Parallel()
	cache, fresh := t.TempDir(), t.TempDir()
	writeFiles(t, cache, map[string]string{
		historyFile: junitXML("pkg/migrations", map[string]float64{"TestA": 40}),
	})
	writeChunk(t, fresh, "junit-0-2.xml", "pkg/migrations", map[string]float64{"TestA": 12})

	merge(t, cache, fresh)

	want := Timings{
		Whole: History{"pkg/migrations": {"TestA": 40}},
		Chunk: History{"pkg/migrations": {"TestA": 12}},
	}
	if got := readTimings(t, cache); !reflect.DeepEqual(got, want) {
		t.Fatalf("timings after merge:\n got=%+v\nwant=%+v", got, want)
	}
	// And they last another merge, from a run with none of the package.
	merge(t, cache, t.TempDir())
	if got := readTimings(t, cache); !reflect.DeepEqual(got, want) {
		t.Fatalf("timings after a second merge:\n got=%+v\nwant=%+v", got, want)
	}
}

// Run after run, a package whose whole run is over the cap stays in chunks,
// however much faster its chunks are, rather than going back to a whole run
// every other time (780 s whole, 260 s in chunks, against the 720 s cap).
func TestCmdMerge_APackageOverTheCapStaysInChunks(t *testing.T) {
	t.Parallel()
	pkgs := []Package{
		{Path: "pkg/x", Tests: []string{"T1", "T2", "T3"}},
		{Path: "pkg/big", Tests: []string{"TB"}},
	}
	planned := func(cache string) bool {
		for _, shard := range Pack(readTimings(t, cache), pkgs, 2) {
			for _, it := range shard {
				if it.Pkg == "pkg/x" {
					return it.Tests != nil
				}
			}
		}
		return false
	}
	cache := t.TempDir()
	whole := t.TempDir()
	writeFiles(t, whole, map[string]string{
		"junit-0-1.xml": junitXML("pkg/x", map[string]float64{"T1": 260, "T2": 260, "T3": 260}),
		"junit-1-1.xml": junitXML("pkg/big", map[string]float64{"TB": 5000}),
	})
	merge(t, cache, whole)
	if !planned(cache) {
		t.Fatal("pkg/x runs whole after a 780 s whole run")
	}
	for run := range 4 {
		chunks := t.TempDir()
		writeChunk(t, chunks, "junit-0-2.xml", "pkg/x", map[string]float64{"T1": 87, "T2": 87, "T3": 86})
		writeFiles(t, chunks, map[string]string{"junit-1-1.xml": junitXML("pkg/big", map[string]float64{"TB": 5000})})
		merge(t, cache, chunks)
		if !planned(cache) {
			t.Fatalf("pkg/x runs whole after %d runs in chunks", run+1)
		}
	}
}

// A package run whole is timed as the planner plans it, so its times
// replace the history either way, as a test that got faster should.
func TestCmdMerge_WholePackageTimesReplaceTheHistory(t *testing.T) {
	t.Parallel()
	cache, fresh := t.TempDir(), t.TempDir()
	writeFiles(t, cache, map[string]string{
		historyFile: junitXML("pkg/books", map[string]float64{"TestA": 40}),
	})
	writeFiles(t, fresh, map[string]string{
		"junit-0-1.xml": junitXML("pkg/books", map[string]float64{"TestA": 12}),
	})

	merge(t, cache, fresh)

	if got := readHistory(t, cache)["pkg/books"]["TestA"]; got != 12 {
		t.Fatalf("TestA after merge = %v, want the fresh 12", got)
	}
}
