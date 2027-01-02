package reflowable

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"unicode"

	"github.com/shishobooks/shisho/pkg/filegen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// textPlaces are the places foliate made CFIs for in the fixture, in the
// text (not at an image), by spine item.
func textPlaces(t *testing.T, fixture, form string) map[int][]foliatePlace {
	t.Helper()
	out := map[int][]foliatePlace{}
	for _, p := range loadJSON[foliatePlace](t, fixture+"-cfis.json")[form] {
		if p.Element == 0 {
			out[p.Spine] = append(out[p.Spine], p)
		}
	}
	return out
}

// A passage between two places a reader can select makes a range CFI that
// reads back to the same two places, in every copy Shisho delivers of the
// File, and marks the same text in each.
func TestCFIRangesRoundTripInEveryCopy(t *testing.T) {
	t.Parallel()
	for fixture := range fixtures {
		copies := fixtureCopies(t, fixture)
		for form, books := range copies {
			places := textPlaces(t, fixture, form)
			for name, book := range books {
				t.Run(fixture+" "+name, func(t *testing.T) {
					t.Parallel()
					for spine, list := range places {
						for i := 0; i+1 < len(list); i++ {
							start, err := book.FromCFI(list[i].CFI)
							require.NoError(t, err)
							end, err := book.FromCFI(list[i+1].CFI)
							require.NoError(t, err)
							// A reader selects from a drawn character to just
							// after one.
							marked := rawText(book, spine, start.Offset, end.Offset)
							if len(marked) == 0 || unicode.IsSpace(marked[0]) || unicode.IsSpace(marked[len(marked)-1]) {
								continue
							}
							r := Range{Start: start, End: end}
							cfi := book.CFIRange(r)
							back, err := book.FromCFIRange(cfi)
							require.NoError(t, err, cfi)
							assert.True(t, back.Exact(), cfi)
							assert.Equal(t, spine, back.Start.Spine, cfi)
							assert.Equal(t, start.Offset, back.Start.Offset, cfi)
							assert.Equal(t, end.Offset, back.End.Offset, cfi)

							// Every other copy marks the same text.
							text, _, _ := book.Passage(r, 0)
							for _, others := range copies {
								for otherName, other := range others {
									again, err := other.FromCFIRange(other.CFIRange(r))
									require.NoError(t, err)
									otherText, _, _ := other.Passage(again, 0)
									assert.Equal(t, text, otherText, "%s in %s", cfi, otherName)
								}
							}
						}
					}
				})
			}
		}
	}
}

// A range CFI is written as foliate writes one: the common parent, then
// where it starts and ends under it.
func TestCFIRangeIsWrittenAsFoliateWritesIt(t *testing.T) {
	t.Parallel()
	book := handoffCopies(t)["epub"]["EPUB as itself"]
	start, err := book.FromCFI("epubcfi(/6/4!/4/2/4/1:5)")
	require.NoError(t, err)
	end, err := book.FromCFI("epubcfi(/6/4!/4/2/4/1:15)")
	require.NoError(t, err)
	assert.Equal(t, "epubcfi(/6/4!/4/2/4,/1:5,/1:15)", book.CFIRange(Range{Start: start, End: end}))

	// Across elements, the parent is what both are under.
	earlier, err := book.FromCFI("epubcfi(/6/4!/4/2/2[one]/1:5)")
	require.NoError(t, err)
	assert.Equal(t, "epubcfi(/6/4!/4/2,/2[one]/1:5,/4/1:15)", book.CFIRange(Range{Start: earlier, End: end}))
}

// A point CFI reads as an empty range at the point, and a range whose end
// doesn't resolve, as in another edition, is estimated.
func TestFromCFIRangeReadsPointsAndPartlyResolvedRanges(t *testing.T) {
	t.Parallel()
	book := handoffCopies(t)["epub"]["EPUB as itself"]
	point, err := book.FromCFIRange("epubcfi(/6/4!/4/2/4/1:5)")
	require.NoError(t, err)
	assert.True(t, point.Exact())
	assert.Equal(t, point.Start, point.End)

	partly, err := book.FromCFIRange("epubcfi(/6/4!/4/2,/4/1:5,/90/1:3)")
	require.NoError(t, err)
	assert.True(t, partly.Start.Exact)
	assert.False(t, partly.End.Exact)
	assert.False(t, partly.Exact(), "a range is exact only when both ends are")

	_, err = book.FromCFIRange("epubcfi(/6/90!/4,/4/1:5,/4/1:9)")
	require.ErrorIs(t, err, ErrNotFound)
	_, err = book.FromCFIRange("not a cfi")
	assert.Error(t, err)
}

// passageBook has one sentence twice, and one once.
var passageBook = []string{
	`<html xmlns="http://www.w3.org/1999/xhtml"><head><title>One</title></head><body>
<h1>One</h1>
<p>The sea was calm. The gulls were quiet, and <em>nobody</em> spoke.</p>
<p>The sea was calm.</p>
</body></html>`,
	`<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Two</title></head><body>
<p>A lighthouse stood on the rocks.</p>
</body></html>`,
}

func openDocs(t *testing.T, docs ...string) (*Book, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "book.epub")
	require.NoError(t, os.WriteFile(path, epubBytes(t, docs...), 0o644))
	book, err := Open(context.Background(), path, models.FileTypeEPUB, models.FileTypeEPUB)
	require.NoError(t, err)
	return book, path
}

// find returns the range of the first occurrence of text in spine item i.
func find(t *testing.T, b *Book, i int, text string) Range {
	t.Helper()
	raw := []rune(string(rawText(b, i, 0, 1<<30)))
	needle := []rune(text)
	for at := 0; at+len(needle) <= len(raw); at++ {
		if string(raw[at:at+len(needle)]) == text {
			return Range{Start: b.place(i, at, true), End: b.place(i, at+len(needle), true)}
		}
	}
	t.Fatalf("%q isn't in spine item %d", text, i)
	return Range{}
}

// A passage keeps its text, with whitespace as the reader shows it, and up
// to n characters of the text on each side within its spine item.
func TestPassageKeepsTheTextAndSomeOnEachSide(t *testing.T) {
	t.Parallel()
	book, _ := openDocs(t, passageBook...)
	r := find(t, book, 0, "gulls were quiet, and nobody")
	text, before, after := book.Passage(r, 12)
	assert.Equal(t, "gulls were quiet, and nobody", text)
	assert.Equal(t, "s calm. The ", before)
	assert.Equal(t, " spoke. The ", after, "the paragraph break reads as a space")

	first := find(t, book, 1, "A lighthouse")
	text, before, after = book.Passage(first, 40)
	assert.Equal(t, "A lighthouse", text)
	assert.Empty(t, before, "context stays within its spine item")
	assert.Equal(t, " stood on the rocks.", after)
}

// Blocks a reader shows apart, such as a heading and the paragraph after it,
// read apart in a passage even with nothing between them in the markup, as
// a MOBI's documents have, and the passage is found again by that text.
func TestPassageReadsBlocksApart(t *testing.T) {
	t.Parallel()
	book, _ := openDocs(t, `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>One</title></head><body><h1>Chapter One</h1><p>The sea was <em>calm</em>.</p><p>The gulls<br/>were quiet.</p></body></html>`)
	across := Range{Start: find(t, book, 0, "Chapter").Start, End: find(t, book, 0, "The sea").End}
	text, before, after := book.Passage(across, 12)
	assert.Equal(t, "Chapter One The sea", text)
	assert.Empty(t, before)
	assert.Equal(t, " was calm. T", after, "inline elements run on")

	sea := find(t, book, 0, "The sea")
	text, before, _ = book.Passage(sea, 12)
	assert.Equal(t, "The sea", text, "no space before it")
	assert.Equal(t, "Chapter One ", before)
	found, ok := book.Find(text, before, "")
	require.True(t, ok)
	assert.Equal(t, sea, found)

	gulls := Range{Start: find(t, book, 0, "The gulls").Start, End: find(t, book, 0, "quiet").End}
	text, _, _ = book.Passage(gulls, 0)
	assert.Equal(t, "The gulls were quiet", text, "a line break reads as a space")

	// A passage made where the text had a real space there ends before the
	// block after it, not in it.
	joined, _ := openDocs(t, `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>One</title></head><body><p>Alpha</p><p>Beta</p></body></html>`)
	found, ok = joined.Find("Alpha ", "", "Beta")
	require.True(t, ok)
	assert.Equal(t, find(t, joined, 0, "Alpha").Start, found.Start)
	assert.Equal(t, find(t, joined, 0, "Beta").Start, found.End)
}

// A passage is found again by its text and the text around it only where
// that occurs exactly once: in a copy whose chapters are split differently,
// a sentence said twice is found by its context, and isn't found with too
// little context to tell the two apart, or when it's gone.
func TestFindPlacesAPassageOnlyOnASingleMatch(t *testing.T) {
	t.Parallel()
	book, _ := openDocs(t, passageBook...)
	r := find(t, book, 0, "The sea was calm.")
	text, before, after := book.Passage(r, 24)

	// The same text, its chapters split at another place.
	resplit, _ := openDocs(t,
		`<html xmlns="http://www.w3.org/1999/xhtml"><head><title>One</title></head><body>
<h1>One</h1>
<p>The sea was calm. The gulls were quiet, and <em>nobody</em> spoke.</p>
</body></html>`,
		`<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Two</title></head><body>
<p>The sea was calm.</p>
<p>A lighthouse stood on the rocks.</p>
</body></html>`)
	found, ok := resplit.Find(text, before, after)
	require.True(t, ok, "one match")
	got, _, _ := resplit.Passage(found, 0)
	assert.Equal(t, "The sea was calm.", got)
	assert.Equal(t, 0, found.Start.Spine)
	assert.True(t, found.Exact())

	_, ok = resplit.Find("The sea was calm.", "", "")
	assert.False(t, ok, "two matches")

	_, ok = resplit.Find("The storm broke.", before, after)
	assert.False(t, ok, "no match")
	_, ok = resplit.Find("", "", "")
	assert.False(t, ok, "nothing to find")

	// Across a spine item's end, context stops at the boundary, and the
	// passage is still found where it starts an item.
	second := find(t, resplit, 1, "The sea was calm.")
	text, before, after = resplit.Passage(second, 24)
	assert.Empty(t, before)
	found, ok = resplit.Find(text, before, after)
	require.True(t, ok)
	assert.Equal(t, 1, found.Start.Spine)
}

// A copy's fingerprint is of its exact content: the same for a File and the
// Generated File Shisho delivers of it, and different for a KePub of it,
// for a copy whose chapters are split differently, and for other text.
func TestFingerprintIsTheCopysExactContent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	book, path := openDocs(t, passageBook...)
	gen, err := filegen.GeneratorFor(models.FileTypeEPUB, models.FileTypeEPUB)
	require.NoError(t, err)
	generated := filepath.Join(t.TempDir(), "generated.epub")
	require.NoError(t, gen.Generate(ctx, path, generated, &models.Book{Title: "Rewritten"}, &models.File{FileType: models.FileTypeEPUB}))
	fromGenerated, err := Open(ctx, generated, models.FileTypeEPUB, models.FileTypeEPUB)
	require.NoError(t, err)
	assert.NotEmpty(t, book.Fingerprint())
	assert.Equal(t, book.Fingerprint(), fromGenerated.Fingerprint())

	asKePub, err := Open(ctx, path, models.FileTypeEPUB, models.FileTypeKePub)
	require.NoError(t, err)
	assert.NotEqual(t, book.Fingerprint(), asKePub.Fingerprint())

	resplit, _ := openDocs(t, passageBook[0]+passageBook[1])
	assert.NotEqual(t, book.Fingerprint(), resplit.Fingerprint())
	changed, _ := openDocs(t, passageBook[0], passageBook[0])
	assert.NotEqual(t, book.Fingerprint(), changed.Fingerprint())
}

// How far through the book a place is counts every spine item's text before
// it, as AtPercentage does.
func TestFractionOfIsHowFarThroughTheText(t *testing.T) {
	t.Parallel()
	book, _ := openDocs(t, passageBook...)
	assert.InDelta(t, 0, book.FractionOf(book.place(0, 0, true)), 1e-9)
	assert.InDelta(t, 1, book.FractionOf(book.place(1, book.items[1].length(), true)), 1e-9)
	for _, f := range []float64{0.1, 0.5, 0.9} {
		assert.InDelta(t, f, book.FractionOf(book.AtPercentage(f)), 0.01)
	}
}
