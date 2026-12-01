package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/jstemmer/go-junit-report/v2/gtr"
)

func TestReadHistory_ParsesAndMergesFiles(t *testing.T) {
	t.Parallel()
	got, err := ReadHistory("testdata")
	if err != nil {
		t.Fatalf("ReadHistory: %v", err)
	}
	// sample-2 overrides sample-1 for TestAlpha (later file wins).
	// Subtests (TestBeta/subcase) are skipped — top-level only.
	want := History{
		"github.com/example/foo": {
			"TestAlpha": 4.0,
			"TestBeta":  1.2,
		},
		"github.com/example/bar": {
			"TestGamma": 0.1,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ReadHistory mismatch:\n got=%v\nwant=%v", got, want)
	}
}

func TestReadHistory_EmptyDir(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	got, err := ReadHistory(dir)
	if err != nil {
		t.Fatalf("ReadHistory: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected empty history, got %v", got)
	}
}

func TestReadHistory_MissingDir(t *testing.T) {
	t.Parallel()
	got, err := ReadHistory("/nonexistent/path/xyz")
	if err != nil {
		t.Fatalf("ReadHistory should not error on missing dir: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected empty history, got %v", got)
	}
}

// go test reports the test it was in when it timed out with no result and
// a zero time. That's not how long the test takes, so it isn't history.
func TestReadHistory_SkipsTestsWithoutAResult(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	content := `<testsuites><testsuite name="pkg/slow">
		<testcase name="TestDone" time="3.000"></testcase>
		<testcase name="TestFailed" time="2.000"><failure message="Failed"></failure></testcase>
		<testcase name="TestInterrupted" time="0.000"><error message="No test result found"></error></testcase>
	</testsuite></testsuites>`
	if err := os.WriteFile(filepath.Join(dir, "junit-0-1.xml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadHistory(dir)
	if err != nil {
		t.Fatalf("ReadHistory: %v", err)
	}
	want := History{"pkg/slow": {"TestDone": 3, "TestFailed": 2}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ReadHistory mismatch:\n got=%v\nwant=%v", got, want)
	}
}

// run marks the JUnit of a package it ran as a chunk, and ReadHistory counts
// those times as a whole run's (chunkScale), with either root element.
func TestReadHistory_CountsChunkTimesAsAWholeRunsWould(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	report := gtr.Report{Packages: []gtr.Package{{Name: "pkg/a", Tests: []gtr.Test{{Name: "TestA", Result: gtr.Pass, Duration: 2 * time.Second}}}}}
	if err := writeJUnit(filepath.Join(dir, "junit-0-1.xml"), report, true); err != nil {
		t.Fatal(err)
	}
	bare := `<testsuite name="pkg/b"><properties><property name="` + chunkProperty + `" value="true"></property></properties><testcase name="TestB" time="4.000"></testcase></testsuite>`
	if err := os.WriteFile(filepath.Join(dir, "junit-0-2.xml"), []byte(bare), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeJUnit(filepath.Join(dir, "junit-1-1.xml"), gtr.Report{Packages: []gtr.Package{{Name: "pkg/c", Tests: []gtr.Test{{Name: "TestC", Result: gtr.Pass, Duration: 3 * time.Second}}}}}, false); err != nil {
		t.Fatal(err)
	}

	got, err := ReadHistory(dir)
	if err != nil {
		t.Fatalf("ReadHistory: %v", err)
	}
	want := History{"pkg/a": {"TestA": 2 * chunkScale}, "pkg/b": {"TestB": 4 * chunkScale}, "pkg/c": {"TestC": 3}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ReadHistory mismatch:\n got=%v\nwant=%v", got, want)
	}
}
