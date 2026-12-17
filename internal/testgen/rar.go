package testgen

import (
	"embed"
	"os"
	"path/filepath"
)

// rarFixtures holds the RAR archives the archive tests read. Unlike every
// other test file, they are committed: nothing a test can run is able to
// write a compressed, solid, password-protected, or multi-part RAR. See
// testdata/rar/README.md for how each was made.
//
//go:embed testdata/rar/*.rar
var rarFixtures embed.FS

// RAR fixtures, by name. Each comic holds ComicInfo.xml (Title "Fixture
// Comic") and one 16x16 PNG page in each of the folders "Chapter 1" and
// "Chapter 2".
const (
	RAR4Comic            = "rar4.rar"
	RAR5Comic            = "rar5.rar"
	RARSolidComic        = "solid.rar"
	RAREncryptedComic    = "encrypted.rar"
	RAREncryptedHeaders  = "encrypted-headers.rar"
	RARMultiPartFirst    = "multi.part1.rar"
	RARMultiPartSecond   = "multi.part2.rar"
	RARSymlink           = "symlink.rar"
	RARTraversal         = "traversal.rar"
	RARFixturePassword   = "shisho"
	RARFixtureComicTitle = "Fixture Comic"
	RARFixtureFirstPage  = "Chapter 1/001.png"
	RARFixtureSecondPage = "Chapter 2/002.png"
	RARFixtureComicInfo  = "ComicInfo.xml"
	rarFixtureDir        = "testdata/rar/"
)

// WriteRARFixture writes the RAR fixture name to dir as filename and returns
// its path.
func WriteRARFixture(t TB, name, dir, filename string) string {
	t.Helper()
	data, err := rarFixtures.ReadFile(rarFixtureDir + name)
	if err != nil {
		t.Fatalf("read RAR fixture %s: %v", name, err)
	}
	path := filepath.Join(dir, filename)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

// RARFixtureBytes returns the bytes of the RAR fixture name.
func RARFixtureBytes(t TB, name string) []byte {
	t.Helper()
	data, err := rarFixtures.ReadFile(rarFixtureDir + name)
	if err != nil {
		t.Fatalf("read RAR fixture %s: %v", name, err)
	}
	return data
}
