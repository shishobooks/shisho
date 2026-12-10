package reflowable

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const beforeImages = `<html xmlns="http://www.w3.org/1999/xhtml"><body><p>Before.</p></body></html>`

// A place named by an element is at the first thing drawn from there on: an
// image when that comes before any text, as when a page starts with an
// image's container, or with an empty element and then an image.
func TestAnElementLeadingWithAnImageIsAtTheImage(t *testing.T) {
	t.Parallel()
	book := bookOf(t, beforeImages, `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Plates</title></head><body>
<div class="ornament"> </div>
<div class="plate">
  <img src="plate.png" alt="A plate"/>
</div>
<p>After the plate.</p>
</body></html>`)

	for _, xp := range []string{
		"/body/DocFragment[2]/body/div[2]/img.0",
		"/body/DocFragment[2]/body/div[2]",
		"/body/DocFragment[2]/body/div[1].0",
	} {
		place, err := book.FromXPointer(xp)
		require.NoError(t, err, xp)
		assert.True(t, place.Exact, xp)
		assert.Equal(t, 1, place.Element, xp)
		assert.Equal(t, "/body/DocFragment[2]/body/div[2]/img.0", book.XPointer(place), xp)
		assert.Equal(t, "epubcfi(/6/4!/4/4/2)", book.CFI(place), xp)
	}
	for _, cfi := range []string{"epubcfi(/6/4!/4/4/2)", "epubcfi(/6/4!/4/4)", "epubcfi(/6/4!/4/2)"} {
		place, err := book.FromCFI(cfi)
		require.NoError(t, err, cfi)
		assert.Equal(t, 1, place.Element, cfi)
		assert.Equal(t, "/body/DocFragment[2]/body/div[2]/img.0", book.XPointer(place), cfi)
	}
}

// Not every place an image sits at is at the image: the text right after
// it, and an element that leads with text, stay in the text.
func TestTextAfterAnImageStaysInTheText(t *testing.T) {
	t.Parallel()
	book := bookOf(t, beforeImages, `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Plates</title></head><body>
<div class="plate"><img src="plate.png" alt="A plate"/></div>
<p>After the plate.</p>
<p>Inline <img src="dot.png" alt="dot"/> image.</p>
</body></html>`)

	for _, xp := range []string{"/body/DocFragment[2]/body/p[1]/text().0", "/body/DocFragment[2]/body/p[1]", "/body/DocFragment[2]/body/p[2]"} {
		place, err := book.FromXPointer(xp)
		require.NoError(t, err, xp)
		assert.Zero(t, place.Element, xp)
		cfi := book.CFI(place)
		assert.Regexp(t, `/1:\d+\)$`, cfi, "%s is in text", xp)
	}
	place, err := book.FromCFI("epubcfi(/6/4!/4/4)")
	require.NoError(t, err)
	assert.Zero(t, place.Element, "a paragraph after an image")
	assert.Equal(t, "/body/DocFragment[2]/body/p[1]/text().0", book.XPointer(place))
}

// Two images at the same place in the text, with nothing between them, are
// told apart by which of them it is.
func TestImagesSideBySideAreToldApart(t *testing.T) {
	t.Parallel()
	book := bookOf(t, beforeImages, `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Plates</title></head><body>
<div><img src="a.png" alt="a"/><img id="b" src="b.png" alt="b"/></div>
<p>Text.</p>
</body></html>`)

	second, err := book.FromXPointer("/body/DocFragment[2]/body/div/img[2].0")
	require.NoError(t, err)
	assert.Equal(t, 2, second.Element)
	assert.Equal(t, "epubcfi(/6/4!/4/2/4[b])", book.CFI(second))
	fromCFI, err := book.FromCFI("epubcfi(/6/4!/4/2/4[b])")
	require.NoError(t, err)
	assert.Equal(t, second, fromCFI)
	assert.Equal(t, "/body/DocFragment[2]/body/div/img[2].0", book.XPointer(fromCFI))

	first, err := book.FromCFI("epubcfi(/6/4!/4/2/2)")
	require.NoError(t, err)
	assert.Equal(t, 1, first.Element)
	assert.Equal(t, "/body/DocFragment[2]/body/div/img[1].0", book.XPointer(first))
}

// The estimate can't name an image, so it places one at the text after it.
// A Kobo span can: a KePub wraps each image in a span of its own, which the
// place's offset alone would pass over for the text after it. That holds
// whether the place came from the image or from a container leading with it,
// with whitespace before the image.
func TestKoboSpansAndEstimatesAtAnImage(t *testing.T) {
	t.Parallel()
	books := handoffCopies(t)
	plain, kobo := books["epub"]["EPUB as itself"], books["kepub"]["EPUB as a KePub"]
	for _, xp := range []string{"/body/DocFragment[5]/body/div[1]/img.0", "/body/DocFragment[5]/body/div[1]"} {
		image, err := plain.FromXPointer(xp)
		require.NoError(t, err)
		require.Equal(t, 1, image.Element)
		assert.Zero(t, image.Estimate().Element)

		span, err := kobo.KoboSpan(image)
		require.NoError(t, err)
		fromSpan, err := kobo.FromKoboSpan(span)
		require.NoError(t, err)
		assert.Equal(t, image.Offset, fromSpan.Offset, xp)
		assert.Zero(t, fromSpan.Element, "a Kobo span reads as it always has")
		inKobo, err := kobo.FromXPointer("/body/DocFragment[5]/body/div/div/div[1]/span/img.0")
		require.NoError(t, err)
		it, offset := kobo.resolve(inKobo)
		wrapper := element(it, offset, inKobo).parent
		assert.Equal(t, wrapper.id(), span.ID, "%s is the image's own span", xp)
	}

	text, err := plain.FromXPointer("/body/DocFragment[5]/body/p[5]/text().0")
	require.NoError(t, err)
	span, err := kobo.KoboSpan(text)
	require.NoError(t, err)
	inText, err := kobo.FromKoboSpan(span)
	require.NoError(t, err)
	assert.Equal(t, text.Offset, inText.Offset, "the text after an image keeps its own span")
}

// A document with no body has nothing drawn, so a CFI naming an element in
// it is at that element, as before.
func TestAnElementInADocumentWithNoBody(t *testing.T) {
	t.Parallel()
	book := bookOf(t, beforeImages, `<html xmlns="http://www.w3.org/1999/xhtml"><head><title id="title">Empty</title></head></html>`)
	for _, cfi := range []string{"epubcfi(/6/4!/2/2[title])", "epubcfi(/6/4!/2)"} {
		place, err := book.FromCFI(cfi)
		require.NoError(t, err, cfi)
		assert.Equal(t, 1, place.Spine, cfi)
		assert.Zero(t, place.Element, cfi)
	}
}

// An image drawn inside another replaced element, as an svg draws its image
// or an object its fallback, is the outer element. A rule named directly is
// drawn with no text, as KOReader names it at the top of a page. A spacer of
// no-break spaces before an image isn't what a page starts with.
func TestOtherElementsDrawnWithoutText(t *testing.T) {
	t.Parallel()
	book := bookOf(t, beforeImages, `<html xmlns="http://www.w3.org/1999/xhtml" xmlns:xlink="http://www.w3.org/1999/xlink"><head><title>Plates</title></head><body>
<div class="svg"><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 20"><image width="10" height="20" xlink:href="a.png"/></svg></div>
<p>After the svg.</p>
<div class="object"><object data="a.svg"><img src="a.png" alt="fallback"/></object></div>
<p>After the object.</p>
<div class="rule"><hr/></div>
<p>After the rule.</p>
<div class="spaced"><p>&#160;</p><img src="b.png" alt="b"/></div>
<p>After the spaced image.</p>
</body></html>`)

	for _, c := range []struct{ in, cfi, xpointer string }{
		{"epubcfi(/6/4!/4/2/2/2)", "epubcfi(/6/4!/4/2/2)", "/body/DocFragment[2]/body/div[1]/svg.0"},
		{"epubcfi(/6/4!/4/2)", "epubcfi(/6/4!/4/2/2)", "/body/DocFragment[2]/body/div[1]/svg.0"},
		{"epubcfi(/6/4!/4/6/2/2)", "epubcfi(/6/4!/4/6/2)", "/body/DocFragment[2]/body/div[2]/object.0"},
		{"epubcfi(/6/4!/4/10/2)", "epubcfi(/6/4!/4/10/2)", "/body/DocFragment[2]/body/div[3]/hr.0"},
		{"epubcfi(/6/4!/4/14)", "epubcfi(/6/4!/4/14/4)", "/body/DocFragment[2]/body/div[4]/img.0"},
	} {
		place, err := book.FromCFI(c.in)
		require.NoError(t, err, c.in)
		assert.Equal(t, 1, place.Element, c.in)
		assert.Equal(t, c.cfi, book.CFI(place), c.in)
		assert.Equal(t, c.xpointer, book.XPointer(place), c.in)
		back, err := book.FromXPointer(c.xpointer)
		require.NoError(t, err, c.xpointer)
		assert.Equal(t, place, back, c.xpointer)
	}
}

// The elements foliate's paginator draws with no text of their own, which
// it shows when a place is at one, are all ones a place can be at.
func TestReplacedElementsCoverFoliates(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile(filepath.Join("..", "..", "app", "libraries", "foliate", "paginator.js"))
	require.NoError(t, err)
	match := regexp.MustCompile(`const REPLACED = '([^']*)'`).FindSubmatch(source)
	require.NotNil(t, match, "paginator.js has no REPLACED")
	for _, name := range strings.Split(string(match[1]), ",") {
		assert.True(t, replacedElements[strings.TrimSpace(name)], "%s isn't in replacedElements", name)
	}
	script, err := os.ReadFile(filepath.Join("testdata", "foliate-cfis.mjs"))
	require.NoError(t, err)
	match = regexp.MustCompile(`const REPLACED = "([^"]*)"`).FindSubmatch(script)
	require.NotNil(t, match, "foliate-cfis.mjs has no REPLACED")
	var names []string
	for _, name := range strings.Split(string(match[1]), ",") {
		names = append(names, strings.TrimSpace(name))
	}
	for name := range replacedElements {
		assert.Contains(t, names, name, "foliate-cfis.mjs doesn't list %s", name)
	}
}

// The web reader saves the range a screen shows, and foliate starts it at the
// outermost element wholly on screen. On the page with each of the fixture's
// plates, in Chromium and WebKit at one 600 by 800 page per screen, that's
// the plate's container, so the place is at the plate. A spread that starts
// with text stays in the text. These are the relocate event's CFIs from a page that
// imports app/libraries/foliate/view.js, opens the fixture in a 600 by 800
// foliate-view, paginated, with max-column-count 1 (2 at 1200 wide for the
// spread), goes to chapter three's start, and turns pages with view.next().
func TestWebReaderRangesStartingAtAPlate(t *testing.T) {
	t.Parallel()
	books := handoffCopies(t)
	for _, c := range []struct{ form, book, cfi, xpointer string }{
		{"epub", "EPUB as itself", "epubcfi(/6/10!/4/12,,/2)", "/body/DocFragment[5]/body/div[1]/img.0"},
		{"epub", "EPUB as itself", "epubcfi(/6/10!/4/24,,/2[plate-two])", "/body/DocFragment[5]/body/p[10]/img.0"},
		{"epub", "EPUB as itself", "epubcfi(/6/10!/4/36,,/2/2)", "/body/DocFragment[5]/body/div[2]/svg.0"},
		{"epub", "EPUB as itself", "epubcfi(/6/10!/4,/14,/24/2[plate-two])", "/body/DocFragment[5]/body/p[5]/text().0"},
		{"kepub", "KePub as itself", "epubcfi(/6/10!/4/2[book-columns]/2[book-inner]/12,,/2[kobo.6.1]/2)", "/body/DocFragment[5]/body/div/div/div[1]/span/img.0"},
		{"kepub", "KePub as itself", "epubcfi(/6/10!/4/2[book-columns]/2[book-inner]/24,,/2[kobo.12.1]/2[plate-two])", "/body/DocFragment[5]/body/div/div/p[10]/span/img.0"},
		{"kepub", "KePub as itself", "epubcfi(/6/10!/4/2[book-columns]/2[book-inner]/36,,/2/2)", "/body/DocFragment[5]/body/div/div/div[2]/svg.0"},
	} {
		book := books[c.form][c.book]
		place, err := book.FromCFI(c.cfi)
		require.NoError(t, err, c.cfi)
		assert.Equal(t, c.xpointer, book.XPointer(place), c.cfi)
	}
}

// An element names what foliate shows for it: contentStart passes over a
// rule, and over text that is only whitespace of any kind, even in a pre, to
// the first image or text in it. A rule counts only when a locator names it.
// A locator inside an svg is the svg, not whatever is drawn after it.
func TestAContainerIsAtWhatFoliateShowsFirst(t *testing.T) {
	t.Parallel()
	book := bookOf(t, beforeImages, `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>Plates</title></head><body>
<div id="ruled">
<hr/><img id="art" src="a.png" alt="art"/></div>
<p>After the ruled plate.</p>
<div id="em"><p>&#x2003;</p><img src="b.png" alt="b"/></div>
<p>After the em plate.</p>
<div id="pre"><pre>  </pre><img src="c.png" alt="c"/></div>
<p>After the pre plate.</p>
<div id="drawn"><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 20"><image width="10" height="20"/><rect id="crop" width="1" height="1"/></svg></div>
<p>After the svg.</p>
<div><img id="next" src="d.png" alt="d"/></div>
</body></html>`)

	for _, c := range []struct{ cfi, xpointer string }{
		{"epubcfi(/6/4!/4/2[ruled])", "/body/DocFragment[2]/body/div[1]/img.0"},
		{"epubcfi(/6/4!/4/2[ruled]/2)", "/body/DocFragment[2]/body/div[1]/hr.0"},
		{"epubcfi(/6/4!/4/6[em])", "/body/DocFragment[2]/body/div[2]/img.0"},
		{"epubcfi(/6/4!/4/10[pre])", "/body/DocFragment[2]/body/div[3]/img.0"},
		{"epubcfi(/6/4!/4/14[drawn]/2/4[crop])", "/body/DocFragment[2]/body/div[4]/svg.0"},
	} {
		place, err := book.FromCFI(c.cfi)
		require.NoError(t, err, c.cfi)
		assert.Positive(t, place.Element, c.cfi)
		assert.Equal(t, c.xpointer, book.XPointer(place), c.cfi)
		back, err := book.FromXPointer(c.xpointer)
		require.NoError(t, err, c.xpointer)
		assert.Equal(t, place, back, c.xpointer)
	}
}
