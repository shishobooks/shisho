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

// junitChunkXML is junitXML for a package run as a chunk, with `-run`, as
// run marks it.
func junitChunkXML(pkg string, cases map[string]float64) string {
	return strings.Replace(junitXML(pkg, cases), "\t<testsuite name="+fmt.Sprintf("%q", pkg)+">\n",
		"\t<testsuite name="+fmt.Sprintf("%q", pkg)+">\n\t\t<properties><property name=\""+chunkProperty+"\" value=\"true\"></property></properties>\n", 1)
}

// Tests run in a chunk share the runner with less than they do in the
// whole package, so they time faster. Taken as they are, they'd shrink a
// package the planner split back under the cap, and it would run whole and
// slow again the next time, back and forth. So a chunk's time lowers a
// test's by at most chunkDecay a run, and raises it as much as it likes.
func TestCmdMerge_ChunkTimesLowerTheHistoryOnlySlowly(t *testing.T) {
	t.Parallel()
	cache, fresh := t.TempDir(), t.TempDir()
	writeFiles(t, cache, map[string]string{
		historyFile: junitXML("pkg/migrations", map[string]float64{"TestSlower": 40, "TestFaster": 5}),
	})
	writeFiles(t, fresh, map[string]string{
		"junit-0-2.xml": junitChunkXML("pkg/migrations", map[string]float64{"TestSlower": 12, "TestFaster": 9, "TestNew": 3}),
	})

	merge(t, cache, fresh)

	want := History{"pkg/migrations": {"TestSlower": 36, "TestFaster": 9, "TestNew": 3}}
	if got := readHistory(t, cache); !reflect.DeepEqual(got, want) {
		t.Fatalf("history after merge:\n got=%v\nwant=%v", got, want)
	}
}

// One slow run doesn't stick to a package that stays split: run after run
// of faster chunks bring its time down to them.
func TestCmdMerge_ChunkTimesWearDownAnOldSlowTime(t *testing.T) {
	t.Parallel()
	cache, fresh := t.TempDir(), t.TempDir()
	writeFiles(t, cache, map[string]string{
		historyFile: junitXML("pkg/worker", map[string]float64{"TestA": 100}),
	})
	writeFiles(t, fresh, map[string]string{
		"junit-0-2.xml": junitChunkXML("pkg/worker", map[string]float64{"TestA": 10}),
	})

	for range 30 {
		merge(t, cache, fresh)
	}

	if got := readHistory(t, cache)["pkg/worker"]["TestA"]; got != 10 {
		t.Fatalf("TestA after 30 runs = %v, want the chunks' 10", got)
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
