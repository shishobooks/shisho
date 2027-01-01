package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/internal/testgen"
)

// Fixture is a Book the flows look for, by the title the scan gives it.
type Fixture struct {
	Title    string
	Author   string
	FileType string
	// Series is an EPUB's Series, which it's number 1 of.
	Series string
	// Description, Publisher, and ISBN are a plain EPUB's own, so the QA
	// metadata plugins (qaplugins.go) can be seen keeping or replacing them.
	Description string
	Publisher   string
	ISBN        string
	// Novel writes an EPUB with chapters, a footnote, and a picture
	// (writeNovel), for the reader's flows; FixedLayout a fixed-layout one
	// (writePictureBook).
	Novel       bool
	FixedLayout bool
	// Comic is a CBZ's pages (writeComic): numbered pages, printed, manga,
	// or webtoon strips.
	Comic comicKind
	// Duration is an audiobook's length in seconds, and Chapters where its
	// chapters start.
	Duration float64
	Chapters []testgen.M4BChapter
	// ALAC encodes an audiobook as Apple Lossless, which Android plays only
	// through the app's own FFmpeg decoder.
	ALAC bool
	// Parts makes an audiobook of several files, which a scan joins into
	// one File of that many Tracks (ADR 0035), in place of one file.
	Parts []audioPart
}

// audioPart is one file of an audiobook of several, tagged with Author as
// its artist and the harness's narrator.
type audioPart struct {
	// Path is the file's, relative to its Book's folder, such as
	// "CD1/01 Departure.mp3".
	Path string
	// Title is an MP3's title tag, which names the chapter its Track adds.
	Title    string
	Track    string // e.g. "1/2"
	Disc     string // e.g. "1/2"
	Duration float64
	// Chapters are an M4B part's own, from its start.
	Chapters []testgen.M4BChapter
	HasCover bool
}

// fixtures are small and the same each time, made by the harness and
// cached between its runs (writeFixtures), so there's no store of test books
// to keep by hand.
// Quiet Lighthouse is short enough to listen to the end of, and in ALAC, so
// a player that can't decode it fails the flows that do; Harbor Lights is
// long enough to listen to for a while, and small enough that the player
// buffers all of it, so the flows can listen offline.
var fixtures = []Fixture{
	{Title: "The Harness Novel", Author: "Ada Writer", FileType: "epub", Series: "Harness Series", Novel: true},
	// A fixed-layout EPUB, which the readers page as foliate lays it out.
	{Title: "Harness Picture Book", Author: "Ivy Illustrator", FileType: "epub", FixedLayout: true},
	// The page reader's comics: a printed one with a wide page, a manga
	// that runs right to left, and a webtoon that opens scrolled.
	{Title: "Harness Comic", Author: "Pat Penciller", FileType: "cbz", Comic: comicPrinted},
	{Title: "Harness Manga", Author: "Pat Penciller", FileType: "cbz", Comic: comicManga},
	{Title: "Harness Webtoon", Author: "Pat Penciller", FileType: "cbz", Comic: comicWebtoon},
	{Title: "Quiet Lighthouse", Author: "Ann Author", FileType: "m4b", Duration: 9, ALAC: true,
		Chapters: []testgen.M4BChapter{{Title: "Chapter 1", Start: 0}, {Title: "Chapter 2", Start: 3}, {Title: "Chapter 3", Start: 6}}},
	{Title: "Harbor Lights", Author: "Ann Author", FileType: "m4b", Duration: 240,
		Chapters: []testgen.M4BChapter{{Title: "The Harbor", Start: 0}, {Title: "The Lights", Start: 120}}},
	{Title: "Harness Manual", FileType: "pdf"},
	// An MP3 audiobook of three short Tracks, each Track's title naming its
	// chapter: one File of several Tracks (ADR 0035), which only an app
	// speaking protocol 2 opens (ADR 0037). Its author is its own, so the
	// other audiobooks' author page doesn't change, and it's dated behind
	// the rest (dateBehind). A release before MP3s were scanned doesn't find
	// it, and an app speaking protocol 1 sees its Book with no Files.
	{Title: "Winter Tracks", Author: "Wren Walker", FileType: "mp3", Parts: []audioPart{
		{Path: "01 First Snow.mp3", Title: "First Snow", Track: "1/3", Duration: 3, HasCover: true},
		{Path: "02 Frozen Lake.mp3", Title: "Frozen Lake", Track: "2/3", Duration: 3},
		{Path: "03 Thaw.mp3", Title: "Thaw", Track: "3/3", Duration: 3},
	}},
}

// multiTrack is whether f is an audiobook of several files, which a scan
// joins into one File of several Tracks.
func (f Fixture) multiTrack() bool {
	return len(f.Parts) > 0
}

// annexFixtures are the second Library's, Harness Annex, which only the
// harness user can access: switching accounts then shows each its own
// Libraries, and the Library picker has a choice to keep per account. One
// Book, so the first Library's Books still fit on a phone's screen.
var annexFixtures = []Fixture{
	{Title: "Annex Atlas", Author: "Bo Mapmaker", FileType: "epub"},
}

// annexDir is the second Library's folder, beside the first's.
func annexDir(library string) string {
	return library + "-annex"
}

// qaFixtures are Books only the QA server (`mise start:qa`) adds to its
// first Library, to try audiobooks of several Tracks (ADR 0035) in the web
// app and the Shisho app, a MOBI in the web reader, and the QA metadata
// plugins (qaplugins.go). The
// harness's flows never see them: more Books would push the ones the flows
// look for off a phone's first screen.
var qaFixtures = []Fixture{
	// EPUBs with details of their own, which the QA metadata plugins'
	// results leave out: a description and publisher, and an ISBN.
	{Title: "Orchard Ledger", Author: "Ola Orchardist", FileType: "epub",
		Description: "The description from the file.", Publisher: "File House"},
	{Title: "Paper Compass", Author: "Ola Orchardist", FileType: "epub", ISBN: "9780306406157"},
	// An MP3 CD rip in two disc folders: one Book with one File of four
	// Tracks in disc and track order, each Track's title naming its chapter.
	{Title: "Lantern Road", Author: "Ann Author", FileType: "mp3", Parts: []audioPart{
		{Path: "CD1/01 Departure.mp3", Title: "Departure", Disc: "1/2", Track: "1/2", Duration: 10, HasCover: true},
		{Path: "CD1/02 The Crossing.mp3", Title: "The Crossing", Disc: "1/2", Track: "2/2", Duration: 10},
		{Path: "CD2/01 Night Market.mp3", Title: "Night Market", Disc: "2/2", Track: "1/2", Duration: 10},
		{Path: "CD2/02 Homecoming.mp3", Title: "Homecoming", Disc: "2/2", Track: "2/2", Duration: 10},
	}},
	// An MP3 CD rip missing its middle disc, which the upload samples
	// (uploadsamples.go) have, to add as Tracks between the others.
	{Title: "Ember Coast", Author: "Ann Author", FileType: "mp3", Parts: []audioPart{
		{Path: "CD1/01 Landfall.mp3", Title: "Landfall", Disc: "1/3", Track: "1/1", Duration: 10, HasCover: true},
		{Path: "CD3/01 The Last Fire.mp3", Title: "The Last Fire", Disc: "3/3", Track: "1/1", Duration: 10},
	}},
	// A MOBI with the novel's chapters, for what the web reader offers in
	// one that it offers in an EPUB, and what it doesn't.
	{Title: "Harness MOBI Novel", Author: "Ada Writer", FileType: "mobi"},
	// One MP3 with chapters, which downloads retagged with them.
	{Title: "Saltmarsh", Author: "Ann Author", FileType: "mp3", Duration: 12,
		Chapters: []testgen.M4BChapter{{Title: "Reeds", Start: 0}, {Title: "The Heron", Start: 6}}},
	// An M4B in two parts by one narrator: one File of two Tracks.
	{Title: "Tidewater", Author: "Ann Author", FileType: "m4b", Parts: []audioPart{
		{Path: "Tidewater - Part 1.m4b", Track: "1/2", Duration: 12, HasCover: true,
			Chapters: []testgen.M4BChapter{{Title: "Low Tide", Start: 0}, {Title: "The Flats", Start: 6}}},
		{Path: "Tidewater - Part 2.m4b", Track: "2/2", Duration: 12,
			Chapters: []testgen.M4BChapter{{Title: "The Turn", Start: 0}, {Title: "High Water", Start: 6}}},
	}},
}

// qaDir is the folder the QA server's own Books are made in, beside the
// first Library's, which the QA server copies them into.
func qaDir(library string) string {
	return library + "-qa"
}

// fixtureT lets the test file generators run outside a test: a fatal
// failure panics with the message, which makeFixtures turns into an error.
// The generators' own scratch files go under scratch, which makeFixtures
// removes.
type fixtureT struct {
	ctx     context.Context
	scratch string
}

type fixtureFailure struct{ message string }

func (t fixtureT) Helper()                  {}
func (t fixtureT) Context() context.Context { return t.ctx }
func (t fixtureT) Fatalf(format string, args ...any) {
	panic(fixtureFailure{message: fmt.Sprintf(format, args...)})
}
func (t fixtureT) TempDir() string {
	dir, err := os.MkdirTemp(t.scratch, "gen-")
	if err != nil {
		t.Fatalf("make a scratch folder: %v", err)
	}
	return dir
}

// fixtureSources are what the fixtures are made from, relative to the
// repository root: their definitions above, the generators and the packages
// of this module they use (TestFixtureSourcesCoverTheGenerators checks the
// list), and go.mod and go.sum for the rest. A change to any of them makes the fixtures
// again. CI keys its cache of them on fixtureKey too (`appharness fixtures
// -key`).
var fixtureSources = []string{
	"tools/appharness/fixtures.go",
	// The reader's novel and picture book, comics, and PDF.
	"tools/appharness/novel.go",
	"tools/appharness/comics.go",
	"tools/appharness/manual.go",
	"internal/testgen",
	"internal/mobigen",
	"pkg/ffmpeg",
	"pkg/mediafile",
	"pkg/models",
	"pkg/pdf",
	"go.mod",
	"go.sum",
}

// unusedFixturesKept is how long a set of cached fixtures no run has used
// stays, so worktrees on branches whose fixtures differ each keep theirs.
const unusedFixturesKept = 7 * 24 * time.Hour

// fixtureCacheRoot is the folder the cached fixtures are kept in.
func fixtureCacheRoot() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", errors.WithStack(err)
	}
	return filepath.Join(cache, "shisho-appharness", "fixtures"), nil
}

// writeFixtures writes each fixture into its own folder under dir, and the
// annex's under annexDir(dir), copied from the fixtures cached between runs
// for this checkout's fixtureSources (root is the repository's root). Making
// them takes ffmpeg and several seconds; copying them, a moment.
// SHISHO_HARNESS_FRESH makes them anew in dir instead. withQA also writes
// qaFixtures under dir, for the QA server.
func writeFixtures(ctx context.Context, root, dir string, withQA bool) error {
	if freshRun() {
		if err := makeFixtures(ctx, dir); err != nil {
			return err
		}
		if withQA {
			return errors.WithStack(os.CopyFS(dir, os.DirFS(qaDir(dir))))
		}
		return nil
	}
	key, err := fixtureKey(root)
	if err != nil {
		return err
	}
	cacheRoot, err := fixtureCacheRoot()
	if err != nil {
		return err
	}
	copyCached := func() error {
		cached, err := fillFixtureCache(cacheRoot, key, func(made string) error {
			fmt.Fprintln(logOut(ctx), "appharness: making the fixtures, cached in", cacheRoot)
			return makeFixtures(ctx, filepath.Join(made, "library"))
		})
		if err != nil {
			return err
		}
		library := filepath.Join(cached, "library")
		if err := os.CopyFS(dir, os.DirFS(library)); err != nil {
			return errors.WithStack(err)
		}
		if withQA {
			if err := os.CopyFS(dir, os.DirFS(qaDir(library))); err != nil {
				return errors.WithStack(err)
			}
		}
		return errors.WithStack(os.CopyFS(annexDir(dir), os.DirFS(annexDir(library))))
	}
	// Another run may prune a long unused set while this one copies it; then
	// it's made again.
	if err := copyCached(); err != nil {
		_ = os.RemoveAll(dir)
		_ = os.RemoveAll(annexDir(dir))
		return copyCached()
	}
	return nil
}

// fixtureKey hashes the files under root's fixtureSources: their paths and
// contents.
func fixtureKey(root string) (string, error) {
	hash := sha256.New()
	for _, source := range fixtureSources {
		err := filepath.WalkDir(filepath.Join(root, source), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return errors.WithStack(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return errors.WithStack(err)
			}
			fmt.Fprintf(hash, "%s\x00%d\x00", filepath.ToSlash(rel), len(data))
			hash.Write(data)
			return nil
		})
		if err != nil {
			return "", errors.Wrapf(err, "hash the fixtures' sources; run the harness from the repository's root")
		}
	}
	return hex.EncodeToString(hash.Sum(nil))[:16], nil
}

// fillFixtureCache returns the folder under cacheRoot holding key's
// fixtures, calling makeFixtures to fill it when there's none yet. A set,
// once there, never changes. makeFixtures fills a scratch folder that becomes
// key's only once it succeeds, so two runs at once, or one interrupted, never
// leave a partial set. Sets unused for unusedFixturesKept, and scratch
// folders an interrupted run left, are removed.
func fillFixtureCache(cacheRoot, key string, makeFixtures func(dir string) error) (string, error) {
	cached := filepath.Join(cacheRoot, key)
	defer pruneFixtureCache(cacheRoot, key)
	if _, err := os.Stat(cached); err == nil {
		// Its last use, for pruneFixtureCache.
		now := time.Now()
		_ = os.Chtimes(cached, now, now)
		return cached, nil
	}
	if err := os.MkdirAll(cacheRoot, 0o755); err != nil {
		return "", errors.WithStack(err)
	}
	scratch, err := os.MkdirTemp(cacheRoot, ".making-")
	if err != nil {
		return "", errors.WithStack(err)
	}
	defer os.RemoveAll(scratch)
	if err := makeFixtures(scratch); err != nil {
		return "", err
	}
	// Another run may have made them meanwhile; either copy will do.
	if err := os.Rename(scratch, cached); err != nil {
		if _, statErr := os.Stat(cached); statErr != nil {
			return "", errors.WithStack(err)
		}
	}
	return cached, nil
}

// pruneFixtureCache removes the sets other than key's unused for
// unusedFixturesKept, and scratch folders as old, which a run killed while
// making fixtures left.
func pruneFixtureCache(cacheRoot, key string) {
	entries, err := os.ReadDir(cacheRoot)
	if err != nil {
		return
	}
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil || entry.Name() == key || time.Since(info.ModTime()) < unusedFixturesKept {
			continue
		}
		_ = os.RemoveAll(filepath.Join(cacheRoot, entry.Name()))
	}
}

// makeFixtures writes each fixture into its own folder under dir, the
// annex's under annexDir(dir), and the QA server's under qaDir(dir): EPUBs,
// a MOBI, CBZs of numbered pages, M4Bs and MP3s of tones with known chapters
// (ffmpeg), and a PDF with an outline.
func makeFixtures(ctx context.Context, dir string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			failure, ok := r.(fixtureFailure)
			if !ok {
				panic(r)
			}
			err = errors.New(failure.message)
		}
	}()
	if !testgen.FFmpegAvailable() {
		return errors.New("ffmpeg is needed to make the M4B fixture; install it (brew install ffmpeg)")
	}
	scratch, err := os.MkdirTemp("", "appharness-fixtures-")
	if err != nil {
		return errors.WithStack(err)
	}
	defer os.RemoveAll(scratch)
	t := fixtureT{ctx: ctx, scratch: scratch}
	one := 1.0
	all := map[string][]Fixture{dir: fixtures, annexDir(dir): annexFixtures, qaDir(dir): qaFixtures}
	for root, list := range all {
		for _, f := range list {
			writeFixture(t, filepath.Join(root, f.Title), f, &one)
		}
	}
	return nil
}

func writeFixture(t fixtureT, folder string, f Fixture, one *float64) {
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatalf("make %s: %v", folder, err)
	}
	if len(f.Parts) > 0 {
		writeAudioParts(t, folder, f)
		return
	}
	switch f.FileType {
	case "epub":
		if f.Novel || f.FixedLayout {
			write := func(path string) error { return writeNovel(path, f.Title, f.Author, f.Series) }
			if f.FixedLayout {
				write = func(path string) error { return writePictureBook(path, f.Title, f.Author) }
			}
			if err := write(filepath.Join(folder, "book.epub")); err != nil {
				t.Fatalf("write %s: %v", f.Title, err)
			}
			return
		}
		options := testgen.EPUBOptions{
			Title: f.Title, Authors: []string{f.Author}, Series: f.Series, HasCover: true,
			Description: f.Description, Publisher: f.Publisher,
		}
		if f.ISBN != "" {
			options.Identifiers = []testgen.EPUBIdentifier{{Scheme: "ISBN", Value: f.ISBN}}
		}
		if f.Series != "" {
			options.SeriesNumber = one
		}
		testgen.GenerateEPUB(t, folder, "novel.epub", options)
	case "mobi":
		if err := writeMOBINovel(filepath.Join(folder, "book.mobi"), f.Title, f.Author); err != nil {
			t.Fatalf("write %s: %v", f.Title, err)
		}
	case "cbz":
		if err := writeComic(filepath.Join(folder, "comic.cbz"), f.Title, f.Author, f.Comic); err != nil {
			t.Fatalf("write %s: %v", f.Title, err)
		}
	case "m4b":
		testgen.GenerateM4B(t, folder, "audiobook.m4b", testgen.M4BOptions{
			Title: f.Title, Artist: f.Author, Composer: "Ned Narrator", Duration: f.Duration, HasCover: true,
			Chapters: f.Chapters, ALAC: f.ALAC,
		})
	case "mp3":
		testgen.GenerateMP3(t, folder, "audiobook.mp3", testgen.MP3Options{
			Title: f.Title, Album: f.Title, Artist: f.Author, Composer: "Ned Narrator", Duration: f.Duration, HasCover: true,
			Chapters: f.Chapters,
		})
	case "pdf":
		if err := writeManual(filepath.Join(folder, "manual.pdf"), f.Title); err != nil {
			t.Fatalf("write %s: %v", f.Title, err)
		}
	}
}

// writeAudioParts writes an audiobook of several files, each part tagged
// with the Book's title as its album and Author as its artist.
func writeAudioParts(t fixtureT, folder string, f Fixture) {
	for _, part := range f.Parts {
		dir, name := filepath.Split(filepath.Join(folder, part.Path))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("make %s: %v", dir, err)
		}
		switch f.FileType {
		case "mp3":
			testgen.GenerateMP3(t, dir, name, testgen.MP3Options{
				Title: part.Title, Album: f.Title, Artist: f.Author, Composer: "Ned Narrator",
				Track: part.Track, Disc: part.Disc, Duration: part.Duration, HasCover: part.HasCover,
			})
		case "m4b":
			testgen.GenerateM4B(t, dir, name, testgen.M4BOptions{
				Title: f.Title, Album: f.Title, Artist: f.Author, Composer: "Ned Narrator",
				Track: part.Track, Disc: part.Disc, Duration: part.Duration, HasCover: part.HasCover,
				Chapters: part.Chapters,
			})
		default:
			t.Fatalf("%s: no audiobook of several %s files", f.Title, f.FileType)
		}
	}
}
