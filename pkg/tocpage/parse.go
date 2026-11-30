package tocpage

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Row is one chapter row parsed from table of contents pages.
type Row struct {
	// Title is the title as read, with leader dots and the page removed.
	Title string
	// TitleCase is Title in title case when it was printed in capitals, or
	// empty.
	TitleCase string
	// PrintedPage is the Printed page as read, look-alike characters
	// included, or empty when the row has none.
	PrintedPage string
	// Number is the Printed page's number, or nil when it has none or is a
	// Roman numeral.
	Number *int
	// Roman is set when the Printed page is a Roman numeral.
	Roman bool
	// NoPage is set when the row has no Printed page, as a part heading.
	NoPage bool
	// Corrected is set when look-alike characters in the Printed page were
	// read as digits, as "2l" for 21.
	Corrected bool
	// GoesBackward is set when the Printed page is lower than the one
	// before it, which is usually a misread.
	GoesBackward bool
	// Unreadable is set when the Printed page is something text recognition
	// couldn't read as a number, kept as read in PrintedPage.
	Unreadable bool
	// Noise is set when the title is text recognition reading artwork as
	// text: symbols and scraps, with no word of three letters.
	Noise bool
	// Lines are the lines the row was read from.
	Lines []LineRef
	// Skipped are lines read for the row but left out of it, as the label
	// "Chapter 1" above its title.
	Skipped []LineRef
}

// LineRef is one line given to Order: the index of its page among the pages
// given to Parse, and its index among that page's lines.
type LineRef struct {
	Page, Line int
}

// unreadable marks, in an ordered line, a scrap that stood where a page
// number should be. It can't appear in text read from a page.
const unreadable = "\x01"

var (
	// Leader characters between a title and its page. Dots count only in
	// runs, spaced or not, so "1. The Storm" and "p. 4" keep theirs.
	leaderChars = regexp.MustCompile(`[·•…‧∙⋅_]+`)
	leaderDots  = regexp.MustCompile(`(?:\.\s*){2,}`)

	digitsRE    = regexp.MustCompile(`^[0-9]{1,5}$`)
	lookAlikeRE = regexp.MustCompile(`^[0-9lIOoS]{1,5}$`)
	// lookAlikeDigits reads letters as the digits they look like. Which
	// letters a token may have is up to lookAlikeRE and ledLookAlikeRE.
	lookAlikeDigits = strings.NewReplacer("l", "1", "I", "1", "O", "0", "o", "0", "S", "5", "s", "5")
	// After leader dots, a page can be all look-alike letters.
	ledLookAlikeRE = regexp.MustCompile(`^[0-9lIOoSs]{1,4}$`)
	romanRE        = regexp.MustCompile(`^(?i:m{0,4}(?:cm|cd|d?c{0,3})(?:xc|xl|l?x{0,3})(?:ix|iv|v?i{0,3}))$`)
	prefixRE       = regexp.MustCompile(`^(?i:p|pg|page)\.?$`)
	attachedRE     = regexp.MustCompile(`^(?i:p|pg|page)\.?(\S+)$`)

	partHeadingRE = regexp.MustCompile(`^(?i:part|book|volume|vol\.?|act|section)\s+(?i:\d+|[ivxlcdm]+|one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve|thirteen|fourteen|fifteen|sixteen|seventeen|eighteen|nineteen|twenty|first|second|third|fourth|fifth|sixth|seventh|eighth|ninth|tenth)\b`)
	contentsRE    = regexp.MustCompile(`^(?i:(?:table\s+of\s+)?contents)$`)
)

// numberingWords name what a number after them counts, as in "Chapter 1",
// so that number is part of the title rather than its Printed page.
var numberingWords = map[string]bool{
	"chapter": true, "chap": true, "ch": true, "part": true, "pt": true, "book": true,
	"volume": true, "vol": true, "act": true, "section": true, "sec": true, "episode": true,
	"ep": true, "issue": true, "no": true, "number": true,
}

// printedPage is a Printed page read from the end of a line.
type printedPage struct {
	text       string
	number     *int
	roman      bool
	corrected  bool
	unreadable bool
}

type parsedLine struct {
	title string
	page  *printedPage
	// whole is the line as a title, for when its last token turns out not
	// to be its page.
	whole string
	// leading and rest are the page a line with no page at its end starts
	// with, and the title after it.
	leading *printedPage
	rest    string
	// text and refs are the line as ordered and the lines it was read from.
	text string
	refs []LineRef
	// explicit is set when leader dots or a page prefix mark the page.
	explicit bool
	// label is set on a line that only numbers a chapter, as "Chapter 1",
	// which the title below it leaves out.
	label bool
}

// Parse turns the ordered lines of consecutive table of contents pages into
// rows. The pages are parsed as one run, so a title wrapping from one page onto
// the next is one row.
func Parse(pages [][]Ordered) []Row {
	var lines []parsedLine
	for p, page := range pages {
		for _, ordered := range page {
			line, ok := splitLine(ordered.Text)
			if !ok {
				continue
			}
			line.text = ordered.Text
			for _, i := range ordered.Lines {
				line.refs = append(line.refs, LineRef{Page: p, Line: i})
			}
			lines = append(lines, line)
		}
	}

	numberLabels(lines)
	rows := parseTrailing(lines)
	if pagesLead(lines) {
		rows = parseLeading(lines)
	}

	var previous *int
	for i := range rows {
		rows[i].Noise = isNoise(rows[i])
		if rows[i].Number == nil || rows[i].Noise {
			continue
		}
		if previous != nil && *rows[i].Number < *previous {
			rows[i].GoesBackward = true
		}
		previous = rows[i].Number
	}
	return rows
}

// numberLabels finds the words a page numbers its chapters with, beyond
// numberingWords: a word alone with a number, on lines whose numbers count
// up by one, each above a title, as "ADVENTURE 1", "ADVENTURE 2". Page numbers never do, so
// those numbers are part of the titles, and the lines lose their pages.
func numberLabels(lines []parsedLine) {
	byWord := map[string][]int{}
	for i, line := range lines {
		if line.page == nil || line.page.number == nil || line.explicit || strings.Contains(line.title, " ") {
			continue
		}
		word := strings.ToLower(line.title)
		byWord[word] = append(byWord[word], i)
	}
	for _, indexes := range byWord {
		if len(indexes) < 2 {
			continue
		}
		counts := true
		for j := 1; j < len(indexes); j++ {
			counts = counts && *lines[indexes[j]].page.number == *lines[indexes[j-1]].page.number+1
		}
		// Each label numbers the title on the line below it, so one-word
		// chapters on consecutive pages ("Interlude 9", "Interlude 10")
		// aren't labels. The last line read can be a label whose title is
		// on the next page.
		for _, i := range indexes {
			counts = counts && (i+1 == len(lines) || (lines[i+1].title != "" &&
				!strings.EqualFold(lines[i+1].title, lines[i].title)))
		}
		if !counts {
			continue
		}
		for _, i := range indexes {
			lines[i].title, lines[i].page, lines[i].label = lines[i].whole, nil, true
		}
	}
}

var (
	threeLetters = regexp.MustCompile(`\pL{3}`)
	noiseSymbols = regexp.MustCompile(`[\\|{}\[\]~^<>=]`)
)

// isNoise reports whether a row is artwork read as text: a title with no
// letter or digit, or with no word of three letters that has symbols no
// title uses or is a scrap of a letter or two with no page. Short titles with pages, as a
// novel's Roman numerals or "It", and a chapter's number such as "#2", are
// chapters.
func isNoise(row Row) bool {
	title := strings.TrimSpace(row.Title)
	if !hasLetterOrDigit(title) {
		return true
	}
	if threeLetters.MatchString(title) || romanRE.MatchString(title) {
		return false
	}
	if title == "" || noiseSymbols.MatchString(title) {
		return true
	}
	letters := 0
	for _, r := range title {
		switch {
		case unicode.IsDigit(r):
			return false
		case unicode.IsLetter(r):
			letters++
		}
	}
	return row.NoPage && letters <= 2
}

// pagesLead reports whether the pages print each page number before its
// title, as "2 Rippling Waves": more lines start with a page than end with
// one.
func pagesLead(lines []parsedLine) bool {
	leading, trailing := 0, 0
	for i, line := range lines {
		switch {
		case line.page != nil && line.title != "":
			trailing++
		case line.page != nil && i > 0 && lines[i-1].page == nil && !leadsNext(lines, i):
			// A page alone below a title is that title's, even when the
			// title starts with a number, as "1. The Storm".
			trailing++
		case hasLeadingPage(line.text):
			leading++
		}
	}
	return leading > trailing
}

// leadsNext reports whether the page alone on line i leads the title on the
// next line, which has no page of its own, as "8" above "Ashes".
func leadsNext(lines []parsedLine, i int) bool {
	if i+1 >= len(lines) {
		return false
	}
	next := lines[i+1]
	return next.page == nil && next.leading == nil && next.title != ""
}

// parseLeading parses lines that print the page before the title. A line
// starting with a page starts a row, and the lines after it, up to the next
// one, continue its title. Lines before the first row, such as the book's
// title, are left out, except a part heading.
func parseLeading(lines []parsedLine) []Row {
	rows := []Row{}
	var page *printedPage
	var title []string
	var refs []LineRef
	started := false
	flush := func() {
		if started {
			rows = append(rows, withLines(newRow(strings.Join(title, " "), page), refs))
		}
	}
	for _, line := range lines {
		if rest, p, ok := leadingPage(line.text); ok {
			flush()
			page, title, refs, started = p, nil, line.refs, true
			if rest != "" {
				title = append(title, rest)
			}
			continue
		}
		switch {
		case line.page != nil && line.title != "":
			// A row printed the other way round stands on its own.
			flush()
			started = false
			rows = append(rows, withLines(newRow(line.title, line.page), line.refs))
		case started:
			title = append(title, line.title)
			refs = append(refs, line.refs...)
		case partHeadingRE.MatchString(line.title):
			rows = append(rows, withLines(newRow(line.title, nil), line.refs))
		}
	}
	flush()
	return rows
}

// withLines sets the lines a row was read from.
func withLines(row Row, refs []LineRef) Row {
	row.Lines = refs
	return row
}

// hasLeadingPage reports whether a line starts with a page and goes on to a
// title.
func hasLeadingPage(text string) bool {
	rest, _, ok := leadingPage(text)
	return ok && rest != ""
}

// leadingPage reads the page at the start of a line and returns the rest as
// the title. Only digits, look-alike digits, lowercase Roman numerals, and a
// mark of an unreadable page count, with an optional page prefix, since a
// title can start with a word like "I".
func leadingPage(text string) (string, *printedPage, bool) {
	text = leaderChars.ReplaceAllString(text, " ")
	text = leaderDots.ReplaceAllString(text, " ")
	tokens := strings.Fields(text)
	if len(tokens) > 1 && prefixRE.MatchString(tokens[0]) {
		tokens = tokens[1:]
	}
	if len(tokens) == 0 {
		return "", nil, false
	}
	first := strings.TrimRight(tokens[0], ".,;:")
	var page *printedPage
	switch {
	case strings.HasPrefix(first, unreadable):
		page = misreadPage(strings.TrimPrefix(first, unreadable), true)
	case first == strings.ToLower(first) || strings.ContainsAny(first, "0123456789"):
		page = pageToken(first, "")
	}
	if page == nil {
		return "", nil, false
	}
	return trimTitle(strings.Join(tokens[1:], " ")), page, true
}

// parseTrailing parses lines that print the page after the title.
func parseTrailing(lines []parsedLine) []Row {
	rows := []Row{}
	var pending []string
	// pendingRefs are the pending lines' lines, one slice per line.
	var pendingRefs [][]LineRef
	// pendingLabels marks the pending lines that only number a chapter.
	var pendingLabels []bool
	// title joins the pending lines and last, leaving out labels unless
	// there's nothing else.
	title := func(last string) string {
		var parts []string
		for i, p := range pending {
			if !pendingLabels[i] {
				parts = append(parts, p)
			}
		}
		if joined := strings.TrimSpace(strings.Join(append(parts, last), " ")); joined != "" {
			return joined
		}
		return strings.TrimSpace(strings.Join(append(pending, last), " "))
	}
	// finish gives a row the pending lines and refs, its labels skipped
	// when its title left them out.
	finish := func(row Row, refs []LineRef) {
		stripped := false
		for i, p := range pending {
			stripped = stripped || (pendingLabels[i] && !strings.Contains(row.Title, p))
		}
		var lines []LineRef
		for i, lineRefs := range pendingRefs {
			if stripped && pendingLabels[i] {
				row.Skipped = append(row.Skipped, lineRefs...)
			} else {
				lines = append(lines, lineRefs...)
			}
		}
		rows = append(rows, withLines(row, append(lines, refs...)))
		pending, pendingRefs, pendingLabels = nil, nil, nil
	}
	// add makes a row of the pending lines and this one.
	add := func(row Row, line parsedLine) { finish(row, line.refs) }
	for i, line := range lines {
		switch {
		case line.page != nil && line.page.roman && !line.explicit && line.title != "" && nextIsPageOnly(lines, i):
			// A number on the next line is the page, so a Roman numeral
			// ending this one is part of the title, as in "WHO AM I".
			pending = append(pending, line.whole)
			pendingRefs = append(pendingRefs, line.refs)
			pendingLabels = append(pendingLabels, false)
		case line.page != nil && line.title == "":
			// A number alone is the page of the line above it, and a stray
			// one, such as the table of contents page's own number, is left out.
			if len(pending) > 0 {
				add(newRow(title(""), line.page), line)
			}
		case line.page != nil:
			add(newRow(title(line.title), line.page), line)
		case partHeadingRE.MatchString(line.title) && !nextIsPageOnly(lines, i):
			add(newRow(title(line.title), nil), line)
		case line.leading != nil && !nextIsPageOnly(lines, i) && !nextHasPage(lines, i):
			// A page printed before its title, as on the right of two
			// columns whose numbers run down the middle. Before a line that
			// ends with its page, it's a chapter number starting a title
			// that wraps onto that line.
			add(newRow(title(line.rest), line.leading), line)
		default:
			pending = append(pending, line.title)
			pendingRefs = append(pendingRefs, line.refs)
			pendingLabels = append(pendingLabels, line.label)
		}
	}
	if len(pending) > 0 {
		finish(newRow(title(""), nil), nil)
	}
	return rows
}

// StartingOffset is the smallest Page offset that puts the first numbered
// row after the last table of contents page (0-indexed), as if a page with
// no numbered rows listed a chapter on Printed page 1. Noise rows don't
// count. A Printed page plus
// the offset is a position in pages, which start at 1 as page numbers are
// shown and count a spread as two.
func StartingOffset(rows []Row, lastTOCPage int, pages PageMap) int {
	first := 1
	for _, row := range rows {
		if row.Number != nil && !row.Noise {
			first = *row.Number
			break
		}
	}
	return pages.Position(lastTOCPage+1) - first
}

func nextHasPage(lines []parsedLine, i int) bool {
	return i+1 < len(lines) && lines[i+1].page != nil && lines[i+1].title != ""
}

func nextIsPageOnly(lines []parsedLine, i int) bool {
	return i+1 < len(lines) && lines[i+1].page != nil && lines[i+1].title == ""
}

func newRow(title string, page *printedPage) Row {
	row := Row{Title: title, TitleCase: titleCase(title)}
	if page == nil {
		row.NoPage = true
		return row
	}
	row.PrintedPage = page.text
	row.Number = page.number
	row.Roman = page.roman
	row.Corrected = page.corrected
	row.Unreadable = page.unreadable
	return row
}

// hasPage reports whether a line is a title with its Printed page.
func hasPage(text string) bool {
	line, ok := splitLine(text)
	return ok && line.page != nil && line.title != ""
}

// isPageOnly reports whether a line is nothing but a Printed page, as each
// line of a column of page numbers is.
func isPageOnly(text string) bool {
	line, ok := splitLine(text)
	return ok && line.page != nil && line.title == ""
}

// splitLine splits a line into its title and its Printed page, the last
// token, with leader dots and a page prefix removed. ok is false for a line
// with nothing to parse, such as the table of contents page's heading.
func splitLine(text string) (parsedLine, bool) {
	original := text
	// Leaders become a token of their own for now: one before the last
	// token says the last token is the page, whatever the title ends with.
	text = leaderChars.ReplaceAllString(text, " "+leader+" ")
	text = leaderDots.ReplaceAllString(text, " "+leader+" ")
	tokens := markLeaderNoise(strings.Fields(text))
	words := withoutLeaders(tokens)
	if len(words) == 0 || contentsRE.MatchString(strings.Join(words, " ")) || !hasLetterOrDigit(original) && !strings.Contains(original, unreadable) {
		// An ornament, such as a star above the first row, isn't a title.
		return parsedLine{}, false
	}
	whole := parsedLine{title: trimTitle(strings.Join(words, " "))}
	if rest, page, ok := leadingPage(original); ok && rest != "" {
		whole.leading, whole.rest = page, rest
	}
	if tokens[len(tokens)-1] == leader {
		return whole, true
	}

	last := strings.TrimRight(tokens[len(tokens)-1], ".,;:")
	rest := tokens[:len(tokens)-1]
	prefixed := false
	if m := attachedRE.FindStringSubmatch(last); m != nil && pageToken(m[1], "") != nil {
		last, prefixed = m[1], true
	} else if n := len(rest); n > 0 && prefixRE.MatchString(rest[n-1]) {
		rest, prefixed = rest[:n-1], true
	}
	led := (len(rest) > 0 && rest[len(rest)-1] == leader) || strings.HasPrefix(last, unreadable)
	rest = withoutLeaders(rest)

	title := trimTitle(strings.Join(rest, " "))
	if !prefixed && !led && len(rest) > 0 {
		word := strings.ToLower(strings.TrimRight(rest[len(rest)-1], ".:"))
		if numberingWords[word] {
			whole.label = len(rest) == 1 && pageToken(last, "") != nil
			return whole, true
		}
	}
	titleBefore := title
	if led || prefixed {
		titleBefore = ""
	}
	page := pageToken(last, titleBefore)
	if page == nil && led {
		page = misreadPage(last, false)
	}
	if page == nil {
		return whole, true
	}
	return parsedLine{title: title, page: page, whole: whole.title, explicit: led || prefixed}, true
}

// misreadPage reads a token that stands where a page should be but isn't
// one as is: letters that look like digits, "s" for 5 among them, as "oos"
// for 005, or else a misread number such as "09%", which is unreadable. A
// token from a column of page numbers is unreadable whatever it is.
func misreadPage(token string, inNumberColumn bool) *printedPage {
	if ledLookAlikeRE.MatchString(token) {
		n, err := strconv.Atoi(lookAlikeDigits.Replace(token))
		if err == nil {
			return &printedPage{text: token, number: &n, corrected: true}
		}
	}
	if inNumberColumn || strings.ContainsAny(token, "0123456789") {
		return &printedPage{text: token, unreadable: true}
	}
	return nil
}

// leader stands in for leader dots while a line is split into tokens. It
// can't appear in text read from a page.
const leader = "\x00"

var (
	leaderPunctuation = regexp.MustCompile(`^[.\-_~·•…,:;'"\x60|*=]{2,}$`)
	notLetters        = regexp.MustCompile(`[^\pL]+`)
)

// markLeaderNoise turns what text recognition makes of leader dots into
// leaders: runs of punctuation, and lowercase "words" such as
// "ccocveiiviiiiiiiceeeene", which repeat a letter three times, or which
// sit in a line otherwise printed in capitals. The first token is always a
// word.
func markLeaderNoise(tokens []string) []string {
	marked := append([]string(nil), tokens...)
	isNoise := func(token string, capitals bool) bool {
		if leaderPunctuation.MatchString(token) {
			return true
		}
		letters := notLetters.ReplaceAllString(token, "")
		if len([]rune(letters)) < 4 || strings.ToLower(letters) != letters {
			return false
		}
		return capitals || hasTripledLetter(letters) || isDotLetters(letters)
	}
	for i := 1; i < len(marked); i++ {
		if isNoise(marked[i], false) {
			marked[i] = leader
		}
	}
	// Whether the rest of the line, its last token aside, is in capitals.
	capitals := true
	for i := 0; i < len(marked)-1; i++ {
		if marked[i] != leader && hasLower(marked[i]) {
			capitals = capitals && isNoise(marked[i], true) && i > 0
		}
	}
	if capitals {
		for i := 1; i < len(marked); i++ {
			if isNoise(marked[i], true) {
				marked[i] = leader
			}
		}
	}
	return marked
}

// isDotLetters reports whether a lowercase "word" is small leader dots read
// as letters, as "cesses": five or more of c, e, s, n, a, and o, half of
// them s.
func isDotLetters(letters string) bool {
	if len(letters) < 5 || strings.Trim(letters, "cesnao") != "" {
		return false
	}
	return strings.Count(letters, "s")*2 >= len(letters)
}

func hasTripledLetter(letters string) bool {
	runes := []rune(letters)
	for i := 2; i < len(runes); i++ {
		if runes[i-2] == runes[i-1] && runes[i-1] == runes[i] {
			return true
		}
	}
	return false
}

func withoutLeaders(tokens []string) []string {
	kept := make([]string, 0, len(tokens))
	for _, t := range tokens {
		if t != leader {
			kept = append(kept, t)
		}
	}
	return kept
}

// pageToken reads token as a Printed page, or returns nil. A Roman numeral
// in capitals after a title with lowercase letters is part of the title, as
// in "Malcolm X".
func pageToken(token, title string) *printedPage {
	switch {
	case token == "":
		return nil
	case strings.HasPrefix(token, unreadable):
		// It stood where a page number should be, as one after leader dots
		// does.
		return misreadPage(strings.TrimPrefix(token, unreadable), true)
	case digitsRE.MatchString(token):
		n, err := strconv.Atoi(token)
		if err != nil {
			return nil
		}
		return &printedPage{text: token, number: &n}
	case lookAlikeRE.MatchString(token) && strings.ContainsAny(token, "0123456789"):
		n, err := strconv.Atoi(lookAlikeDigits.Replace(token))
		if err != nil {
			return nil
		}
		return &printedPage{text: token, number: &n, corrected: true}
	case romanRE.MatchString(token):
		if token == strings.ToUpper(token) && hasLower(title) {
			return nil
		}
		return &printedPage{text: token, roman: true}
	}
	return nil
}

func trimTitle(title string) string {
	return strings.TrimSpace(strings.TrimRight(title, " -\u2013\u2014,:"))
}

func hasLetterOrDigit(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0
}

func hasLower(s string) bool {
	for _, r := range s {
		if unicode.IsLower(r) {
			return true
		}
	}
	return false
}

// smallWords stay lowercase in title case, except as the first word.
var smallWords = map[string]bool{
	"a": true, "an": true, "the": true, "and": true, "but": true, "or": true, "nor": true,
	"for": true, "so": true, "yet": true, "as": true, "at": true, "by": true, "in": true,
	"of": true, "off": true, "on": true, "per": true, "to": true, "up": true, "via": true, "vs": true,
}

// titleCase returns title in title case when it has Latin letters and no
// lowercase ones, or "". Short words after the first stay lowercase, and
// Roman numerals stay in capitals. A word after a colon or dash starts a
// subtitle, so it is capitalized like the first.
func titleCase(title string) string {
	if hasLower(title) || !hasLatin(title) {
		return ""
	}
	words := strings.Fields(title)
	first := true
	for i, word := range words {
		letters := strings.TrimFunc(word, func(r rune) bool { return !unicode.IsLetter(r) })
		lower := strings.ToLower(word)
		switch {
		case letters != "" && romanRE.MatchString(letters):
			// Roman numerals keep their capitals.
		case !first && smallWords[strings.ToLower(letters)]:
			words[i] = lower
		default:
			words[i] = capitalizeParts(lower)
		}
		first = (first && letters == "") || strings.HasSuffix(word, ":") || word == "-" || word == "\u2013" || word == "\u2014"
	}
	return strings.Join(words, " ")
}

// capitalizeParts capitalizes the first letter of a word and of each part
// after a hyphen, as in "Self-Made".
func capitalizeParts(word string) string {
	runes := []rune(word)
	capitalize := true
	for i, r := range runes {
		if capitalize && unicode.IsLetter(r) {
			runes[i] = unicode.ToUpper(r)
			capitalize = false
		}
		if r == '-' {
			capitalize = true
		}
	}
	return string(runes)
}

func hasLatin(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Latin, r) {
			return true
		}
	}
	return false
}
