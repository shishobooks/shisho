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

// chunkedPackages returns the packages the JUnit file at path marks as run
// in a chunk.
func chunkedPackages(path string) (map[string]bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var ts junitTestSuites
	if err := xml.Unmarshal(data, &ts); err != nil {
		return nil, err
	}
	chunked := map[string]bool{}
	for _, suite := range ts.TestSuites {
		for _, p := range suite.Properties {
			if p.Name == chunkProperty && p.Value == "true" {
				chunked[suite.Name] = true
			}
		}
	}
	return chunked, nil
}

type junitTestCase struct {
	Name string  `xml:"name,attr"`
	Time float64 `xml:"time,attr"`
	// Error is set for a test go test reported no result for, as the one
	// running when the package timed out; its time is zero, not how long
	// it takes. A test that failed has a failure instead, and a real time.
	Error *struct{} `xml:"error"`
}

// ReadHistory walks dir for *.xml files, parses them as JUnit XML, and returns
// a merged History. Subtests (Test/Subtest) are skipped, since only top-level
// tests can be targeted with `go test -run`, and so are tests without a
// result.
//
// Files are processed in lexical order; later files override earlier values
// for the same (pkg, test). A missing dir returns an empty History (no error).
func ReadHistory(dir string) (History, error) {
	h := History{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return h, nil
		}
		return nil, err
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
		if err := mergeFile(h, p); err != nil {
			fmt.Fprintf(os.Stderr, "warning: skipping %s: %v\n", filepath.Base(p), err)
			continue
		}
	}
	return h, nil
}

func mergeFile(h History, path string) error {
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
