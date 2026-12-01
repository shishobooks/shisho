package reflowable

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/kepub"
	"github.com/stretchr/testify/require"
)

// fixtures are what write each fixture EPUB, by the fixture's name.
var fixtures = map[string]func(t *testing.T, dir, filename string) string{
	"handoff":  testgen.GenerateHandoffEPUB,
	"prefixed": testgen.GeneratePrefixedEPUB,
}

// buildFixture writes the fixture EPUB called name and converts it to a
// KePub as Shisho delivers one, returning both paths.
func buildFixture(t *testing.T, name string) (epubPath, kepubPath string) {
	t.Helper()
	dir := t.TempDir()
	epubPath = fixtures[name](t, dir, name+".epub")
	kepubPath = filepath.Join(dir, name+".kepub.epub")
	require.NoError(t, kepub.NewConverter().ConvertEPUB(context.Background(), epubPath, kepubPath))
	return epubPath, kepubPath
}

// TestWriteFixture writes each fixture's EPUB and KePub to
// $REFLOWABLE_FIXTURE_DIR, for taking the positions the tests expect from the
// readers themselves. For the handoff fixture:
//
//	REFLOWABLE_FIXTURE_DIR=$PWD/tmp/fixture go test ./pkg/reflowable -run TestWriteFixture
//	mise koreader xpointers --file tmp/fixture/handoff.epub
//	mise koreader xpointers --file tmp/fixture/handoff.kepub.epub
//	mise koreader pages --file tmp/fixture/handoff.epub
//	mise koreader pages --file tmp/fixture/handoff.kepub.epub
//	node pkg/reflowable/testdata/foliate-cfis.mjs tmp/fixture > pkg/reflowable/testdata/handoff-cfis.json
//
// testdata/handoff-xpointers.json holds the two xpointers outputs side by
// side, word by word (both books have the same words), with every word but
// those of the long chapter two (DocFragment[4]), where it keeps every
// seventh from the 6th. testdata/handoff-pages.json holds the two pages
// outputs, every page's top as KOReader syncs it.
//
// The prefixed fixture's files are taken the same way from prefixed.epub and
// prefixed.kepub.epub, keeping every word, with the fixture's name after the
// directory for foliate-cfis.mjs.
func TestWriteFixture(t *testing.T) {
	t.Parallel()
	dir := os.Getenv("REFLOWABLE_FIXTURE_DIR")
	if dir == "" {
		t.Skip("REFLOWABLE_FIXTURE_DIR is not set")
	}
	require.NoError(t, os.MkdirAll(dir, 0o755))
	for name := range fixtures {
		epubPath, kepubPath := buildFixture(t, name)
		for _, path := range []string{epubPath, kepubPath} {
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(filepath.Join(dir, filepath.Base(path)), data, 0o644))
		}
	}
}
