package tocpage

import (
	"strconv"
	"strings"
)

// Labels are a PDF's page labels, the names its reader shows for its pages,
// as "iv" for front matter and "12" for the page printed 12. When a book
// has them, they map a Printed page to its page in the File exactly,
// front matter and inserts included, with no Page offset to guess.
type Labels struct {
	labels []string
}

// NewLabels takes each page's label, in the File's order. Labels that only
// count the pages from 1, as some tools write for every PDF, name the
// pages and not what's printed on them, so they're treated as none.
func NewLabels(labels []string) Labels {
	counting := true
	for i, label := range labels {
		if strings.TrimSpace(label) != strconv.Itoa(i+1) {
			counting = false
			break
		}
	}
	if counting {
		return Labels{}
	}
	return Labels{labels: labels}
}

// Pages returns the 0-indexed page each row's Printed page is labeled on,
// or -1 when no label names it. A Printed page matches a label as printed,
// as "003", or else as its number, as "21" for one read as "2l". Rows are
// placed in order, each on the first page so labeled at or after the page
// of the row before it, so a label used again later, as numbering that
// restarts in each part, goes to the copy that follows.
func (l Labels) Pages(rows []Row) []int {
	pages := make([]int, len(rows))
	from := 0
	for i, row := range rows {
		pages[i] = -1
		if len(l.labels) == 0 || row.Noise || row.PrintedPage == "" {
			continue
		}
		page := l.find(strings.TrimSpace(row.PrintedPage), from)
		if page < 0 && row.Number != nil {
			page = l.find(strconv.Itoa(*row.Number), from)
		}
		if page >= 0 {
			pages[i] = page
			from = page
		}
	}
	return pages
}

func (l Labels) find(printed string, from int) int {
	for page := from; page < len(l.labels); page++ {
		if strings.EqualFold(strings.TrimSpace(l.labels[page]), printed) {
			return page
		}
	}
	return -1
}

// Place returns the page each row starts on by its label, or -1, and the
// Page offset of the first numbered row the labels place, with whether
// there was one. Labels that would start the first numbered row on or
// before the last table of contents page (0-indexed) can't be what the
// book prints, so they place nothing.
func (l Labels) Place(rows []Row, lastTOCPage int, pages PageMap) ([]int, int, bool) {
	placed := l.Pages(rows)
	for i, row := range rows {
		if row.Number == nil || placed[i] < 0 {
			continue
		}
		if placed[i] <= lastTOCPage {
			return Labels{}.Pages(rows), 0, false
		}
		return placed, pages.Position(placed[i]) - *row.Number, true
	}
	return placed, 0, false
}
