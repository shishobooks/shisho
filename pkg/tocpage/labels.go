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
// or -1 when no label names it. Rows are placed in order, each on the
// first page so labeled at or after the page of the row before it, so a
// label used again later, as numbering that restarts in each part, goes to
// the copy that follows.
func (l Labels) Pages(rows []Row) []int {
	pages := make([]int, len(rows))
	from := 0
	for i, row := range rows {
		pages[i] = -1
		if len(l.labels) == 0 || row.Noise || row.PrintedPage == "" {
			continue
		}
		printed := strings.TrimSpace(row.PrintedPage)
		if row.Number != nil {
			printed = strconv.Itoa(*row.Number)
		}
		for page := from; page < len(l.labels); page++ {
			if strings.EqualFold(strings.TrimSpace(l.labels[page]), printed) {
				pages[i] = page
				from = page
				break
			}
		}
	}
	return pages
}
