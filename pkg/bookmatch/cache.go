package bookmatch

import "sync"

// bookTitles holds the parsed titles of the Books Find has read, so the
// title scan that runs on each Reading History load parses only titles it
// hasn't seen. It's keyed by the text itself, so an edited title is parsed
// anew and nothing has to be invalidated.
var bookTitles = newTitleCache(200_000)

// titleCache maps a title and subtitle to its parsed title. When it reaches
// limit it starts again, so titles of deleted or renamed Books don't pile
// up.
type titleCache struct {
	mu     sync.Mutex
	limit  int
	titles map[[2]string]title
}

func newTitleCache(limit int) *titleCache {
	return &titleCache{limit: limit, titles: map[[2]string]title{}}
}

func (c *titleCache) get(raw, subtitle string) title {
	key := [2]string{raw, subtitle}
	c.mu.Lock()
	t, ok := c.titles[key]
	c.mu.Unlock()
	if ok {
		return t
	}
	t = parseTitle(raw, subtitle)
	c.mu.Lock()
	if len(c.titles) >= c.limit {
		c.titles = map[[2]string]title{}
	}
	c.titles[key] = t
	c.mu.Unlock()
	return t
}
