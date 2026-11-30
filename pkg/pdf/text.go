package pdf

import (
	"math"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/pkg/errors"
)

// Char is one character of a page's text layer. Its box is where it shows
// on the page as rendered, rotation applied, in fractions of the page's
// width and height from its top left corner. The box is PDFium's loose
// one, the font's full height rather than the glyph's ink, so every
// character of a line spans the same height.
type Char struct {
	Rune                     rune
	Left, Top, Right, Bottom float64
}

// Text is one page's text layer.
type Text struct {
	// Width and Height are the page's size as rendered, in points, so a
	// distance across the page can be compared with one down it.
	Width, Height float64
	// Chars are the page's characters in the order PDFium reads them,
	// whitespace included.
	Chars []Char
}

// PageText returns the text layer of each of the given 0-indexed pages. A
// page with no text layer, as a scanned page, has no characters.
// Characters PDFium can't map to Unicode are left out.
func PageText(path string, pages []int, timeout time.Duration) ([]Text, error) {
	instance, err := PdfiumInstance(timeout)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get pdfium instance")
	}
	defer instance.Close()

	doc, err := instance.OpenDocument(&requests.OpenDocument{FilePath: &path})
	if err != nil {
		return nil, errors.Wrap(err, "failed to open PDF")
	}
	defer func() {
		_, _ = instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
	}()

	count, err := instance.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get page count")
	}

	out := make([]Text, 0, len(pages))
	for _, index := range pages {
		if index < 0 || index >= count.PageCount {
			return nil, errors.Errorf("page %d out of range (0-%d)", index, count.PageCount-1)
		}
		text, err := pageText(instance, doc.Document, index)
		if err != nil {
			return nil, errors.Wrapf(err, "failed to read the text of page %d", index)
		}
		out = append(out, text)
	}
	return out, nil
}

func pageText(instance pdfium.Pdfium, doc references.FPDF_DOCUMENT, index int) (Text, error) {
	page, err := instance.FPDF_LoadPage(&requests.FPDF_LoadPage{Document: doc, Index: index})
	if err != nil {
		return Text{}, errors.WithStack(err)
	}
	defer func() {
		_, _ = instance.FPDF_ClosePage(&requests.FPDF_ClosePage{Page: page.Page})
	}()
	toPage, size, err := displayTransform(instance, page.Page)
	if err != nil {
		return Text{}, err
	}

	text, err := instance.FPDFText_LoadPage(&requests.FPDFText_LoadPage{Page: requests.Page{ByReference: &page.Page}})
	if err != nil {
		return Text{}, errors.WithStack(err)
	}
	defer func() {
		_, _ = instance.FPDFText_ClosePage(&requests.FPDFText_ClosePage{TextPage: text.TextPage})
	}()
	count, err := instance.FPDFText_CountChars(&requests.FPDFText_CountChars{TextPage: text.TextPage})
	if err != nil {
		return Text{}, errors.WithStack(err)
	}

	chars := make([]Char, 0, count.Count)
	for i := 0; i < count.Count; i++ {
		unicode, err := instance.FPDFText_GetUnicode(&requests.FPDFText_GetUnicode{TextPage: text.TextPage, Index: i})
		if err != nil {
			return Text{}, errors.WithStack(err)
		}
		if unicode.Unicode == 0 {
			continue
		}
		box, err := instance.FPDFText_GetLooseCharBox(&requests.FPDFText_GetLooseCharBox{TextPage: text.TextPage, Index: i})
		if err != nil {
			return Text{}, errors.WithStack(err)
		}
		// PDF space puts the origin at the bottom left, so a box's top is
		// its larger y. Rotation can swap any corner, so the box is the
		// span of two opposite corners once both are placed.
		x1, y1 := toPage(float64(box.Rect.Left), float64(box.Rect.Top))
		x2, y2 := toPage(float64(box.Rect.Right), float64(box.Rect.Bottom))
		chars = append(chars, Char{
			Rune:   rune(unicode.Unicode),
			Left:   min(x1, x2),
			Top:    min(y1, y2),
			Right:  max(x1, x2),
			Bottom: max(y1, y2),
		})
	}
	return Text{Width: size.width, Height: size.height, Chars: chars}, nil
}

// displayScale is the size, in device pixels, of the square a page is
// mapped onto to find where its points show. Larger keeps PDFium's whole
// pixels precise to a millionth of the page.
const displayScale = 1_000_000

// displayTransform returns the function that places a point of page space
// on the page as rendered, as fractions of its width and height from its
// top left corner. PDFium's own mapping applies the crop box and the
// page's rotation, as rendering does. It maps three points once and
// derives the affine transform from them, since asking PDFium for every
// character would cost a WASM call each. It also returns the page's size as
// rendered, in points.
func displayTransform(instance pdfium.Pdfium, page references.FPDF_PAGE) (func(x, y float64) (float64, float64), pageSize, error) {
	device := func(x, y float64) (float64, float64, error) {
		resp, err := instance.FPDF_PageToDevice(&requests.FPDF_PageToDevice{
			Page:   requests.Page{ByReference: &page},
			SizeX:  displayScale,
			SizeY:  displayScale,
			Rotate: enums.FPDF_PAGE_ROTATION_NONE,
			PageX:  x,
			PageY:  y,
		})
		if err != nil {
			return 0, 0, errors.WithStack(err)
		}
		return float64(resp.DeviceX) / displayScale, float64(resp.DeviceY) / displayScale, nil
	}
	const step = 1000
	ox, oy, err := device(0, 0)
	if err != nil {
		return nil, pageSize{}, err
	}
	xx, xy, err := device(step, 0)
	if err != nil {
		return nil, pageSize{}, err
	}
	yx, yy, err := device(0, step)
	if err != nil {
		return nil, pageSize{}, err
	}
	// A point of page space moves the rendered page's width or height by a
	// fraction of it: one over the width along whichever axis runs across
	// the rendered page, once rotation is applied.
	across := (math.Abs(xx-ox) + math.Abs(yx-ox)) / step
	down := (math.Abs(xy-oy) + math.Abs(yy-oy)) / step
	var size pageSize
	if across > 0 && down > 0 {
		size = pageSize{width: 1 / across, height: 1 / down}
	}
	return func(x, y float64) (float64, float64) {
		return ox + (xx-ox)*x/step + (yx-ox)*y/step,
			oy + (xy-oy)*x/step + (yy-oy)*y/step
	}, size, nil
}

type pageSize struct{ width, height float64 }

// PageLabels returns each page's label, as the PDF's page labels name it,
// such as "iv" or "12". A PDF without page labels has none.
func PageLabels(path string, timeout time.Duration) ([]string, error) {
	instance, err := PdfiumInstance(timeout)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get pdfium instance")
	}
	defer instance.Close()

	doc, err := instance.OpenDocument(&requests.OpenDocument{FilePath: &path})
	if err != nil {
		return nil, errors.Wrap(err, "failed to open PDF")
	}
	defer func() {
		_, _ = instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
	}()

	count, err := instance.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return nil, errors.Wrap(err, "failed to get page count")
	}
	labels := make([]string, count.PageCount)
	found := false
	for i := range labels {
		// PDFium fails the call for a page with no label.
		resp, err := instance.FPDF_GetPageLabel(&requests.FPDF_GetPageLabel{Document: doc.Document, Page: i})
		if err != nil {
			continue
		}
		labels[i] = resp.Label
		found = found || resp.Label != ""
	}
	if !found {
		return nil, nil
	}
	return labels, nil
}
