package bookmatch

import (
	"context"
	"slices"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// lookupBatch is how many values one query looks up, well under SQLite's
// limit on a statement's variables.
const lookupBatch = 500

// Match is the Books a record is of: those whose Files share an identifier
// with it when there are any, and only failing that, those with its title
// and an author in common.
type Match struct {
	// BookIDs are the Books in id order, those with exactly the record's
	// title before those whose title only matches, when ByIdentifier is
	// false.
	BookIDs []int
	// ByIdentifier is true when they share an identifier with the record.
	ByIdentifier bool
}

// Find returns the Match of each of keys among the Books in libraryIDs, nil
// for every library. It reads the Books when asked, so it's always current
// and keeps nothing between calls.
func Find(ctx context.Context, db bun.IDB, libraryIDs []int, keys []Key) ([]Match, error) {
	found := make([]Match, len(keys))
	for i := range found {
		found[i].BookIDs = []int{}
	}
	if len(keys) == 0 || (libraryIDs != nil && len(libraryIDs) == 0) {
		return found, nil
	}
	byIdentifier, err := booksByIdentifier(ctx, db, libraryIDs, keys)
	if err != nil {
		return nil, err
	}
	var needTitle []int
	for i, key := range keys {
		ids := map[int]bool{}
		for _, id := range key.identifiers {
			for _, bookID := range byIdentifier[id] {
				ids[bookID] = true
			}
		}
		if len(ids) > 0 {
			found[i] = Match{BookIDs: sortedKeys(ids), ByIdentifier: true}
		} else if key.byTitle() {
			needTitle = append(needTitle, i)
		}
	}
	if len(needTitle) == 0 {
		return found, nil
	}
	titleKeys := make([]Key, len(needTitle))
	for j, i := range needTitle {
		titleKeys[j] = keys[i]
	}
	byTitle, err := booksByTitleAndAuthor(ctx, db, libraryIDs, titleKeys)
	if err != nil {
		return nil, err
	}
	for j, i := range needTitle {
		found[i].BookIDs = byTitle[j]
	}
	return found, nil
}

func sortedKeys(set map[int]bool) []int {
	out := make([]int, 0, len(set))
	for id := range set {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// booksByIdentifier returns the Books in libraryIDs with a File carrying
// each identifier keys have, by identifier key.
func booksByIdentifier(ctx context.Context, db bun.IDB, libraryIDs []int, keys []Key) (map[string][]int, error) {
	seen := map[string]bool{}
	var values []string
	for _, key := range keys {
		for _, id := range key.identifiers {
			for _, v := range lookupValues(id) {
				if !seen[v] {
					seen[v] = true
					values = append(values, v)
				}
			}
		}
	}
	books := map[string][]int{}
	for batch := range slices.Chunk(values, lookupBatch) {
		var rows []struct {
			BookID int    `bun:"book_id"`
			Type   string `bun:"type"`
			Value  string `bun:"value"`
		}
		q := db.NewSelect().
			TableExpr("file_identifiers AS fi").
			ColumnExpr("DISTINCT b.id AS book_id, fi.type, fi.value").
			Join("JOIN files AS f ON f.id = fi.file_id").
			Join("JOIN books AS b ON b.id = f.book_id").
			Where("fi.type IN (?)", bun.List(matchableTypes)).
			Where("fi.value IN (?)", bun.List(batch))
		if libraryIDs != nil {
			q = q.Where("b.library_id IN (?)", bun.List(libraryIDs))
		}
		if err := q.Scan(ctx, &rows); err != nil {
			return nil, errors.WithStack(err)
		}
		for _, row := range rows {
			if key, ok := identifierKey(row.Type, row.Value); ok && !slices.Contains(books[key], row.BookID) {
				books[key] = append(books[key], row.BookID)
			}
		}
	}
	return books, nil
}

// booksByTitleAndAuthor returns, for each of keys, the Books in libraryIDs
// with its title and an author in common: those with exactly its title
// first, then the rest, each in id order. A Book's titles are its own and
// its main Files' (File.Name), so a Book whose title was edited by hand
// still matches by the title its Files' metadata gave.
func booksByTitleAndAuthor(ctx context.Context, db bun.IDB, libraryIDs []int, keys []Key) ([][]int, error) {
	var books []struct {
		ID       int     `bun:"id"`
		Title    string  `bun:"title"`
		Subtitle *string `bun:"subtitle"`
	}
	q := db.NewSelect().TableExpr("books AS b").Column("b.id", "b.title", "b.subtitle")
	if libraryIDs != nil {
		q = q.Where("b.library_id IN (?)", bun.List(libraryIDs))
	}
	if err := q.Scan(ctx, &books); err != nil {
		return nil, errors.WithStack(err)
	}
	// Only the names that differ from their Book's title say anything more.
	var files []struct {
		BookID   int     `bun:"book_id"`
		Name     string  `bun:"name"`
		Subtitle *string `bun:"subtitle"`
	}
	fq := db.NewSelect().TableExpr("files AS f").ColumnExpr("DISTINCT f.book_id, f.name, b.subtitle").
		Join("JOIN books AS b ON b.id = f.book_id").
		Where("f.file_role = ?", models.FileRoleMain).
		Where("TRIM(f.name) != ''").
		Where("f.name != b.title")
	if libraryIDs != nil {
		fq = fq.Where("f.library_id IN (?)", bun.List(libraryIDs))
	}
	if err := fq.Scan(ctx, &files); err != nil {
		return nil, errors.WithStack(err)
	}

	// titles are each Book's distinct titles, and byMain the Books with a
	// title of each main title, once each.
	titles := map[int][]title{}
	byMain := map[string][]int{}
	add := func(id int, t title) {
		if t.main == "" || slices.Contains(titles[id], t) {
			return
		}
		if !slices.ContainsFunc(titles[id], func(other title) bool { return other.main == t.main }) {
			byMain[t.main] = append(byMain[t.main], id)
		}
		titles[id] = append(titles[id], t)
	}
	for _, b := range books {
		subtitle := ""
		if b.Subtitle != nil {
			subtitle = *b.Subtitle
		}
		add(b.ID, bookTitles.get(b.Title, subtitle))
	}
	for _, f := range files {
		// A File keeps no subtitle of its own, so a name without one has
		// its Book's: "One Piece" of a Book with the subtitle "Vol. 2"
		// isn't volume 3.
		t := bookTitles.get(f.Name, "")
		if t.subtitle == "" && f.Subtitle != nil && *f.Subtitle != "" {
			t = bookTitles.get(f.Name, *f.Subtitle)
		}
		add(f.BookID, t)
	}

	candidates := make([][]int, len(keys))
	wanted := map[int]bool{}
	for i, key := range keys {
		for _, id := range byMain[key.title.main] {
			if slices.ContainsFunc(titles[id], key.title.matches) {
				candidates[i] = append(candidates[i], id)
				wanted[id] = true
			}
		}
	}
	authors, err := bookAuthors(ctx, db, sortedKeys(wanted))
	if err != nil {
		return nil, err
	}
	found := make([][]int, len(keys))
	for i, key := range keys {
		var exact, partial []int
		for _, id := range candidates[i] {
			if !key.authorsAgree(authors[id]) {
				continue
			}
			if slices.ContainsFunc(titles[id], key.title.exactly) {
				exact = append(exact, id)
			} else {
				partial = append(partial, id)
			}
		}
		slices.Sort(exact)
		slices.Sort(partial)
		found[i] = append(append([]int{}, exact...), partial...)
	}
	return found, nil
}

// bookAuthors returns the name words of each of bookIDs' authors, by Book
// id.
func bookAuthors(ctx context.Context, db bun.IDB, bookIDs []int) (map[int][][]string, error) {
	authors := map[int][][]string{}
	for batch := range slices.Chunk(bookIDs, lookupBatch) {
		var rows []struct {
			BookID int    `bun:"book_id"`
			Name   string `bun:"name"`
		}
		err := db.NewSelect().
			TableExpr("authors AS a").
			ColumnExpr("DISTINCT a.book_id, p.name").
			Join("JOIN persons AS p ON p.id = a.person_id").
			Where("a.book_id IN (?)", bun.List(batch)).
			Scan(ctx, &rows)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		for _, row := range rows {
			if words := authorWords(row.Name); len(words) > 0 {
				authors[row.BookID] = append(authors[row.BookID], words)
			}
		}
	}
	return authors, nil
}

// Group numbers keys so that keys of the same book share a number, the
// same whatever order keys come in. Sharing an identifier joins two keys'
// groups whatever their titles say. A title and author match joins groups
// only when the groups it would bring together have no two subtitles,
// suffixes, or volume numbers that disagree; when they do, only groups
// whose titles say exactly the same join. So a bare "Mistborn" could be
// either of "Mistborn: The Final Empire" and "Mistborn: The Well of
// Ascension", and joins neither.
//
// A key matching by title alone (TitleOnly) has no authors to tell two
// books of one title apart, so it joins a group with authors only when
// every one it matches is already in the same group, and never brings two
// together.
func Group(keys []Key) []int {
	groups := newUnion(len(keys))
	byIdentifier := map[string]int{}
	for i, key := range keys {
		for _, id := range key.identifiers {
			if j, ok := byIdentifier[id]; ok {
				groups.join(j, i)
			} else {
				byIdentifier[id] = i
			}
		}
	}

	// profiles are what each identifier group's titles say: the distinct
	// subtitles, suffixes, and volume numbers its keys have.
	profiles := map[int]*profile{}
	for i, key := range keys {
		r := groups.root(i)
		if profiles[r] == nil {
			profiles[r] = &profile{}
		}
		profiles[r].add(key.title)
	}

	var edges [][2]int
	// loose are, by title-only key, the keys with authors it matches.
	loose := map[int][]int{}
	byMain := map[string][]int{}
	for i, key := range keys {
		if !key.byTitle() {
			continue
		}
		for _, j := range byMain[key.title.main] {
			if !key.sameTitleAndAuthor(keys[j]) {
				continue
			}
			switch {
			case key.titleOnly && !keys[j].titleOnly:
				loose[i] = append(loose[i], j)
			case keys[j].titleOnly && !key.titleOnly:
				loose[j] = append(loose[j], i)
			default:
				edges = append(edges, [2]int{groups.root(i), groups.root(j)})
			}
		}
		byMain[key.title.main] = append(byMain[key.title.main], i)
	}
	// clusters are the identifier groups title matches would bring
	// together, and merged what each cluster's titles say.
	clusters := newUnion(len(keys))
	for _, e := range edges {
		clusters.join(e[0], e[1])
	}
	merged := map[int]*profile{}
	for r, p := range profiles {
		c := clusters.root(r)
		if merged[c] == nil {
			merged[c] = &profile{}
		}
		merged[c].merge(p)
	}
	for _, e := range edges {
		if merged[clusters.root(e[0])].consistent() || profiles[e[0]].equal(profiles[e[1]]) {
			groups.join(e[0], e[1])
		}
	}
	joinLoose(keys, groups, loose)

	out := make([]int, len(keys))
	for i := range keys {
		out[i] = groups.root(i)
	}
	return out
}

// joinLoose joins each group of title-only keys to the one group with
// authors its keys match, when they match exactly one, and that group is
// the only one with authors among them.
func joinLoose(keys []Key, groups union, loose map[int][]int) {
	authored := map[int]bool{}
	for i, key := range keys {
		if !key.titleOnly {
			authored[groups.root(i)] = true
		}
	}
	matched := map[int][]int{}
	for i, js := range loose {
		r := groups.root(i)
		for _, j := range js {
			if rj := groups.root(j); !slices.Contains(matched[r], rj) {
				matched[r] = append(matched[r], rj)
			}
		}
	}
	for r, roots := range matched {
		if len(roots) != 1 || authored[r] && roots[0] != r {
			continue
		}
		groups.join(roots[0], r)
	}
}

// union is a union-find over n items.
type union []int

func newUnion(n int) union {
	u := make(union, n)
	for i := range u {
		u[i] = i
	}
	return u
}

func (u union) root(i int) int {
	for u[i] != i {
		u[i] = u[u[i]]
		i = u[i]
	}
	return i
}

func (u union) join(a, b int) {
	if ra, rb := u.root(a), u.root(b); ra != rb {
		u[rb] = ra
	}
}

// profile is the distinct subtitles, suffixes, and volume numbers some
// titles have, leaving out the parts they lack.
type profile struct {
	subtitles, suffixes, numbers []string
}

func (p *profile) add(t title) {
	p.subtitles = addPart(p.subtitles, t.subtitle)
	p.suffixes = addPart(p.suffixes, t.suffix)
	p.numbers = addPart(p.numbers, t.numbers)
}

func (p *profile) merge(other *profile) {
	for _, s := range other.subtitles {
		p.subtitles = addPart(p.subtitles, s)
	}
	for _, s := range other.suffixes {
		p.suffixes = addPart(p.suffixes, s)
	}
	for _, s := range other.numbers {
		p.numbers = addPart(p.numbers, s)
	}
}

// consistent reports whether the titles could all be one book's: no part
// has two different values.
func (p *profile) consistent() bool {
	return len(p.subtitles) <= 1 && len(p.suffixes) <= 1 && len(p.numbers) <= 1
}

func (p *profile) equal(other *profile) bool {
	return slices.Equal(p.subtitles, other.subtitles) && slices.Equal(p.suffixes, other.suffixes) && slices.Equal(p.numbers, other.numbers)
}

// addPart adds part to the sorted set parts, unless it's empty.
func addPart(parts []string, part string) []string {
	if part == "" {
		return parts
	}
	i, found := slices.BinarySearch(parts, part)
	if found {
		return parts
	}
	return slices.Insert(parts, i, part)
}
