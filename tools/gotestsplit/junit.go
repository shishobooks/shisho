package main

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// History maps package import path → top-level test name → wallclock seconds.
type History map[string]map[string]float64

// Timings are the tests' times from history, kept by how they were run.
// Whole are from runs of whole packages, beside the shard's others, which
// say whether a package needs splitting. Chunk are from chunks of packages,
// run with -run on their own after the whole packages, which finish far
// faster, so they size and place a split package's chunks but never decide
// whether it's split: taken for whole-run times, a split package would fall
// back under the cap and run whole and slow again the next time.
type Timings struct {
	Whole, Chunk History
}

type junitTestSuites struct {
	XMLName    xml.Name         `xml:"testsuites"`
	TestSuites []junitTestSuite `xml:"testsuite"`
}

type junitTestSuite struct {
	XMLName    xml.Name        `xml:"testsuite"`
	Name       string          `xml:"name,attr"`
	Properties []junitProperty `xml:"properties>property,omitempty"`
	TestCases  []junitTestCase `xml:"testcase"`
}

type junitProperty struct {
	Name  string `xml:"name,attr"`
	Value string `xml:"value,attr"`
}

// chunkProperty marks a package's JUnit as timed in a chunk of it, run with
// -run, rather than the whole package.
const chunkProperty = "gotestsplit.chunk"

// chunked says whether suite was timed in a chunk (chunkProperty).
func (suite junitTestSuite) chunked() bool {
	for _, p := range suite.Properties {
		if p.Name == chunkProperty && p.Value == "true" {
			return true
		}
	}
	return false
}

type junitTestCase struct {
	Name string  `xml:"name,attr"`
	Time float64 `xml:"time,attr"`
	// Error is set for a test go test reported no result for, as the one
	// running when the package timed out; its time is zero, not how long
	// it takes. A test that failed has a failure instead, and a real time.
	Error *struct{} `xml:"error"`
}

// ReadTimings walks dir for *.xml files, parses them as JUnit XML, and
// returns the merged Timings, a suite marked with chunkProperty going to
// Chunk. Subtests (Test/Subtest) are skipped, since only top-level tests can
// be targeted with `go test -run`, and so are tests without a result.
//
// Files are processed in lexical order; later files override earlier values
// for the same (pkg, test). A missing dir returns empty Timings (no error).
func ReadTimings(dir string) (Timings, error) {
	t := Timings{Whole: History{}, Chunk: History{}}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return t, nil
		}
		return Timings{}, err
	}
	var paths []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".xml") {
			continue
		}
		paths = append(paths, filepath.Join(dir, e.Name()))
	}
	sort.Strings(paths)
	for _, p := range paths {
		if err := mergeFile(t, p); err != nil {
			fmt.Fprintf(os.Stderr, "warning: skipping %s: %v\n", filepath.Base(p), err)
			continue
		}
	}
	return t, nil
}

// ReadHistory returns the whole-run times ReadTimings reads from dir.
func ReadHistory(dir string) (History, error) {
	t, err := ReadTimings(dir)
	return t.Whole, err
}

func mergeFile(t Timings, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var ts junitTestSuites
	// Tolerate bare <testsuite> roots by wrapping if needed.
	if err := xml.Unmarshal(data, &ts); err != nil {
		var single junitTestSuite
		if err2 := xml.Unmarshal(data, &single); err2 == nil {
			ts.TestSuites = []junitTestSuite{single}
		} else {
			return err
		}
	}
	for _, suite := range ts.TestSuites {
		if suite.Name == "" {
			continue
		}
		h := t.Whole
		if suite.chunked() {
			h = t.Chunk
		}
		pkg := h[suite.Name]
		if pkg == nil {
			pkg = map[string]float64{}
			h[suite.Name] = pkg
		}
		for _, tc := range suite.TestCases {
			if strings.Contains(tc.Name, "/") {
				continue // subtest, skip
			}
			if tc.Error != nil {
				continue // no result, so no time to learn from
			}
			pkg[tc.Name] = tc.Time
		}
	}
	return nil
}
