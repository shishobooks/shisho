package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/mobi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFixtureCacheMakesFixturesOncePerKey(t *testing.T) {
	t.Parallel()
	cache := t.TempDir()
	made := 0
	makeFixtures := func(dir string) error {
		made++
		return os.WriteFile(filepath.Join(dir, "book.epub"), []byte("book"), 0o600)
	}

	first, err := fillFixtureCache(cache, "key-a", makeFixtures)
	require.NoError(t, err)
	second, err := fillFixtureCache(cache, "key-a", makeFixtures)
	require.NoError(t, err)
	assert.Equal(t, first, second)
	assert.Equal(t, 1, made)
	assert.FileExists(t, filepath.Join(first, "book.epub"))

	// A new key makes them again, beside the first key's, which another
	// worktree may be using.
	third, err := fillFixtureCache(cache, "key-b", makeFixtures)
	require.NoError(t, err)
	assert.Equal(t, 2, made)
	assert.FileExists(t, filepath.Join(third, "book.epub"))
	assert.DirExists(t, first)
}

func TestFixtureCacheDropsSetsLongUnused(t *testing.T) {
	t.Parallel()
	cache := t.TempDir()
	makeFixtures := func(string) error { return nil }
	old, err := fillFixtureCache(cache, "key-old", makeFixtures)
	require.NoError(t, err)
	stale := filepath.Join(cache, ".making-killed")
	require.NoError(t, os.Mkdir(stale, 0o755))
	long := time.Now().Add(-unusedFixturesKept - time.Hour)
	require.NoError(t, os.Chtimes(old, long, long))
	require.NoError(t, os.Chtimes(stale, long, long))

	current, err := fillFixtureCache(cache, "key-new", makeFixtures)
	require.NoError(t, err)
	assert.DirExists(t, current)
	assert.NoDirExists(t, old)
	assert.NoDirExists(t, stale)

	// Using a set keeps it, however old it was.
	require.NoError(t, os.Chtimes(current, long, long))
	_, err = fillFixtureCache(cache, "key-new", makeFixtures)
	require.NoError(t, err)
	_, err = fillFixtureCache(cache, "key-other", makeFixtures)
	require.NoError(t, err)
	assert.DirExists(t, current)
}

// The fixtures are made by internal/testgen and the packages of this module
// it imports, so the cache key has to cover each of them.
func TestFixtureSourcesCoverTheGenerators(t *testing.T) {
	t.Parallel()
	out, err := exec.CommandContext(t.Context(), "go", "list", "-deps", "-f", "{{if .Module}}{{if .Module.Main}}{{.Dir}}{{end}}{{end}}", "../../internal/testgen").Output()
	require.NoError(t, err)
	root, err := filepath.Abs("../..")
	require.NoError(t, err)
	for _, dir := range strings.Fields(string(out)) {
		rel, err := filepath.Rel(root, dir)
		require.NoError(t, err)
		covered := false
		for _, source := range fixtureSources {
			if rel == source || strings.HasPrefix(rel, source+"/") {
				covered = true
			}
		}
		assert.True(t, covered, "fixtureSources leaves out %s, which internal/testgen uses", rel)
	}
}

func TestFixtureCacheKeepsNothingWhenMakingFails(t *testing.T) {
	t.Parallel()
	cache := t.TempDir()
	_, err := fillFixtureCache(cache, "key-a", func(string) error { return assert.AnError })
	require.Error(t, err)
	entries, err := os.ReadDir(cache)
	require.NoError(t, err)
	assert.Empty(t, entries)
}

func TestFixtureKeyFollowsTheDefinitionsAndGenerators(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write := func(path, content string) {
		full := filepath.Join(root, path)
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(content), 0o600))
	}
	for _, source := range fixtureSources {
		if filepath.Ext(source) != "" {
			write(source, source)
		} else {
			write(source+"/source.go", source)
		}
	}
	write("tools/appharness/ios.go", "ios")
	write("internal/testgen/testdata/cover.png", "png")

	key := func() string {
		k, err := fixtureKey(root)
		require.NoError(t, err)
		return k
	}
	base := key()
	assert.Equal(t, base, key())

	write("tools/appharness/ios.go", "ios changed")
	assert.Equal(t, base, key(), "the rest of the harness doesn't change the fixtures")

	write("tools/appharness/fixtures.go", "fixtures changed")
	definitions := key()
	assert.NotEqual(t, base, definitions)

	write("internal/testgen/testdata/cover.png", "png changed")
	assert.NotEqual(t, definitions, key())
}

// The QA server's audiobooks of several Tracks: an MP3 CD rip in two disc
// folders, and an M4B in two parts beside each other.
func TestQAFixturesWriteAudiobooksOfSeveralFiles(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is needed to make the audiobooks")
	}
	dir := t.TempDir()
	ft := fixtureT{ctx: t.Context(), scratch: t.TempDir()}
	one := 1.0
	for _, f := range qaFixtures {
		writeFixture(ft, filepath.Join(dir, f.Title), f, &one)
	}

	for _, path := range []string{
		"Lantern Road/CD1/01 Departure.mp3",
		"Lantern Road/CD1/02 The Crossing.mp3",
		"Lantern Road/CD2/01 Night Market.mp3",
		"Lantern Road/CD2/02 Homecoming.mp3",
		"Ember Coast/CD1/01 Landfall.mp3",
		"Ember Coast/CD3/01 The Last Fire.mp3",
		"Saltmarsh/audiobook.mp3",
		"Tidewater/Tidewater - Part 1.m4b",
		"Tidewater/Tidewater - Part 2.m4b",
	} {
		info, err := os.Stat(filepath.Join(dir, path))
		if assert.NoError(t, err, path) {
			assert.Positive(t, info.Size(), path)
		}
	}
	scratch, err := os.ReadDir(ft.scratch)
	require.NoError(t, err)
	assert.NotEmpty(t, scratch, "the MP3 generator's scratch files go in the fixtures' scratch folder")
}

// The QA server's MOBI, for checking what the web reader offers in one: a
// .mobi the scan reads its title, author, and three chapters from.
// flowRef is a link to a MOBI's flow, numbered in base 32 from 1.
var flowRef = regexp.MustCompile(`kindle:flow:([0-9A-Va-v]+)`)

func TestQAFixturesWriteAMOBINovel(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ft := fixtureT{ctx: t.Context(), scratch: t.TempDir()}
	one := 1.0
	var found bool
	for _, f := range qaFixtures {
		if f.FileType != "mobi" {
			continue
		}
		found = true
		writeFixture(ft, filepath.Join(dir, f.Title), f, &one)
		meta, err := mobi.Parse(filepath.Join(dir, f.Title, "book.mobi"))
		require.NoError(t, err)
		assert.Equal(t, "Harness MOBI Novel", meta.Title)
		if assert.Len(t, meta.Authors, 1) {
			assert.Equal(t, f.Author, meta.Authors[0].Name)
		}
		titles := make([]string, 0, len(meta.Chapters))
		for _, chapter := range meta.Chapters {
			titles = append(titles, chapter.Title)
		}
		assert.Equal(t, novelChapters, titles)

		// The web reader reads it as a book of the three chapters' text.
		file, err := os.Open(filepath.Join(dir, f.Title, "book.mobi"))
		require.NoError(t, err)
		defer file.Close()
		info, err := file.Stat()
		require.NoError(t, err)
		content, err := mobi.ReadContent(t.Context(), file, info.Size())
		require.NoError(t, err)
		assert.Len(t, content.TOC, len(novelChapters))
		var text strings.Builder
		for _, doc := range content.Documents {
			text.Write(doc.Content)
			// A link to a style the book doesn't have stops the web reader
			// opening it.
			for _, ref := range flowRef.FindAllStringSubmatch(string(doc.Content), -1) {
				n, err := strconv.ParseInt(ref[1], 32, 64)
				require.NoError(t, err)
				assert.LessOrEqual(t, int(n), len(content.Styles), "%s links a style it doesn't have", doc.Name)
			}
		}
		assert.Contains(t, text.String(), "Chapter Three, paragraph 14.")
	}
	assert.True(t, found, "qaFixtures has a MOBI")
}
