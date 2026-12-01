package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func dirContents(t *testing.T, dir string) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		got[e.Name()] = string(data)
	}
	return got
}

// A run that split a package left step files a later run, keeping it whole,
// doesn't write. Overlaid, the stale steps would outlive the fresh times,
// since later files win in ReadHistory, and freeze the plan.
func TestCmdMerge_ReplacesEveryFileOfAShardThatReported(t *testing.T) {
	t.Parallel()
	cache, fresh := t.TempDir(), t.TempDir()
	writeFiles(t, cache, map[string]string{
		"junit-0-1.xml": "old 0-1",
		"junit-1-1.xml": "old 1-1",
		"junit-1-2.xml": "old 1-2",
		"junit-1-3.xml": "old 1-3",
	})
	writeFiles(t, fresh, map[string]string{
		"junit-0-1.xml": "new 0-1",
		"junit-1-1.xml": "new 1-1",
	})

	var stdout, stderr bytes.Buffer
	if err := cmdMerge(context.Background(), []string{"-junit-dir=" + cache, "-fresh-dir=" + fresh}, &stdout, &stderr); err != nil {
		t.Fatalf("cmdMerge: %v\n%s", err, stderr.String())
	}

	want := map[string]string{
		"junit-0-1.xml": "new 0-1",
		"junit-1-1.xml": "new 1-1",
	}
	if got := dirContents(t, cache); !mapsEqual(got, want) {
		t.Fatalf("cache after merge:\n got=%v\nwant=%v", got, want)
	}
}

// A shard that failed before writing any JUnit keeps its old history, which
// is still the best estimate for its tests.
func TestCmdMerge_KeepsTheFilesOfAShardThatDidntReport(t *testing.T) {
	t.Parallel()
	cache, fresh := t.TempDir(), t.TempDir()
	writeFiles(t, cache, map[string]string{
		"junit-0-1.xml": "old 0-1",
		"junit-0-2.xml": "old 0-2",
		"junit-1-1.xml": "old 1-1",
		"notes.txt":     "not junit",
	})
	writeFiles(t, fresh, map[string]string{
		"junit-1-1.xml": "new 1-1",
		"junit-1-2.xml": "new 1-2",
	})

	var stdout, stderr bytes.Buffer
	if err := cmdMerge(context.Background(), []string{"-junit-dir=" + cache, "-fresh-dir=" + fresh}, &stdout, &stderr); err != nil {
		t.Fatalf("cmdMerge: %v\n%s", err, stderr.String())
	}

	want := map[string]string{
		"junit-0-1.xml": "old 0-1",
		"junit-0-2.xml": "old 0-2",
		"junit-1-1.xml": "new 1-1",
		"junit-1-2.xml": "new 1-2",
		"notes.txt":     "not junit",
	}
	if got := dirContents(t, cache); !mapsEqual(got, want) {
		t.Fatalf("cache after merge:\n got=%v\nwant=%v", got, want)
	}
}

// The first run on a branch, or after the cache expired, restores nothing.
func TestCmdMerge_MakesAMissingCacheDir(t *testing.T) {
	t.Parallel()
	cache, fresh := filepath.Join(t.TempDir(), "cache"), t.TempDir()
	writeFiles(t, fresh, map[string]string{"junit-0-1.xml": "new 0-1"})

	var stdout, stderr bytes.Buffer
	if err := cmdMerge(context.Background(), []string{"-junit-dir=" + cache, "-fresh-dir=" + fresh}, &stdout, &stderr); err != nil {
		t.Fatalf("cmdMerge: %v\n%s", err, stderr.String())
	}
	if got, want := dirContents(t, cache), map[string]string{"junit-0-1.xml": "new 0-1"}; !mapsEqual(got, want) {
		t.Fatalf("cache after merge:\n got=%v\nwant=%v", got, want)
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

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	keys := make([]string, 0, len(a))
	for k := range a {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if v, ok := b[k]; !ok || v != a[k] {
			return false
		}
	}
	return true
}
