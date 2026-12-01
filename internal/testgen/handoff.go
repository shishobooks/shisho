package testgen

import (
	"archive/zip"
	"embed"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"testing"
)

// fixtures holds the EPUBs written to catch where readers disagree about a
// position.
//
// handoff has whitespace in the source, inline markup, comments and CDATA
// splitting text, entities, a non-linear spine item, a long chapter, and
// full-page images that start a page.
//
// prefixed writes elements with a namespace prefix, as some tools do: every
// element of its package document, an XHTML paragraph, and svg plates that
// start a page, one beside an unprefixed svg.
//
//go:embed testdata/handoff testdata/prefixed
var fixtures embed.FS

// GenerateHandoffEPUB writes the handoff EPUB to dir as filename and returns
// its path. Tests of positions moving between readers use it; their expected
// XPointers and CFIs were taken from KOReader and foliate reading it, so a
// change to it means taking them again (see pkg/reflowable's tests).
func GenerateHandoffEPUB(t *testing.T, dir, filename string) string {
	t.Helper()
	return generateFixtureEPUB(t, "handoff", dir, filename)
}

// GeneratePrefixedEPUB writes the prefixed EPUB to dir as filename and
// returns its path. Like the handoff EPUB, its expected XPointers and CFIs
// were taken from KOReader and foliate reading it.
func GeneratePrefixedEPUB(t *testing.T, dir, filename string) string {
	t.Helper()
	return generateFixtureEPUB(t, "prefixed", dir, filename)
}

// generateFixtureEPUB writes the fixture EPUB under testdata/name to dir as
// filename and returns its path.
func generateFixtureEPUB(t *testing.T, name, dir, filename string) string {
	t.Helper()
	dest := filepath.Join(dir, filename)
	out, err := os.Create(dest)
	if err != nil {
		t.Fatalf("failed to create EPUB file: %v", err)
	}
	defer out.Close()
	zw := zip.NewWriter(out)
	root := "testdata/" + name
	add := func(name string, method uint16) {
		data, err := fixtures.ReadFile(path.Join(root, name))
		if err != nil {
			t.Fatalf("failed to read %s: %v", name, err)
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			t.Fatalf("failed to add %s: %v", name, err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatalf("failed to write %s: %v", name, err)
		}
	}
	// The mimetype entry comes first and uncompressed, as EPUB requires.
	add("mimetype", zip.Store)
	err = fs.WalkDir(fixtures, root, func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if rel := name[len(root)+1:]; rel != "mimetype" {
			add(rel, zip.Deflate)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("failed to walk the %s EPUB: %v", name, err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("failed to finish the %s EPUB: %v", name, err)
	}
	return dest
}
