// Package bookmatch decides when two records are of the same book, and finds
// the Books in a set of libraries a record is of (ADR 0034). Reading
// History's suggestions for Unlinked Read-throughs use it, and so does History
// Import's matching, so both agree on what "the same book" means.
//
// Two records are the same book when they share an identifier (a Goodreads
// ID, an ISBN in either its ISBN-10 or ISBN-13 form, or an ASIN), or failing
// that, when their titles match and they have an author in common. Find
// takes a Book's title to be its own or any of its main Files', so a Book
// whose title was edited by hand still matches by its Files' titles.
//
// Titles are compared after normalizing: invisible characters, accents on
// Latin letters, case, punctuation, edition tags in brackets, and leading
// articles go. What's left is compared in three parts: the main title, a
// subtitle after a colon, and a series suffix in parentheses (or a bracketed
// volume marker, such as "[Volume 2]"). The main titles must be equal. A
// subtitle or suffix only one of the two has is ignored, but two different
// ones don't match, nor do two with different numbers in them, whichever
// part they're in. So "The Way of Kings (The Stormlight Archive,
// #1)" matches "The Way of Kings" with the subtitle "Book One of the
// Stormlight Archive", while "One Piece (Vol. 2)" doesn't match "One Piece
// (Vol. 3)", nor "Mistborn: The Final Empire" "Mistborn: The Well of
// Ascension". A Book's subtitle counts as its title's part after a colon.
//
// A record that can't know its authors, such as Audible's listening history
// without its library file, says so (TitleOnly), and matches by title alone.
// Finding Books that way is never as sure as sharing an identifier.
//
// Authors are compared as unordered sets of name words, so "Liu Cixin"
// matches "Cixin Liu" and "Herbert, Frank" matches "Frank Herbert". A name of
// two or more words also matches one that adds words to it, such as a middle
// initial.
package bookmatch

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/shishobooks/shisho/pkg/identifiers"
	"github.com/shishobooks/shisho/pkg/models"
	"golang.org/x/text/unicode/norm"
)

// Identifier is one identifier a record carries, by its type, as a File
// identifier is.
type Identifier struct {
	Type  string
	Value string
}

// Identity is what a record says about which book it's of.
type Identity struct {
	Title string
	// Subtitle is a Book's subtitle, which it keeps apart from its title.
	// Records with only one title leave it empty.
	Subtitle    string
	Authors     []string
	Identifiers []Identifier
	// TitleOnly is a record with no authors to compare, which matches by
	// its title alone.
	TitleOnly bool
}

// Key is an Identity prepared for comparing, which Prepare makes.
type Key struct {
	identifiers []string
	title       title
	authors     [][]string
	titleOnly   bool
}

// Prepare makes the Key of identity.
func Prepare(identity Identity) Key {
	key := Key{title: parseTitle(identity.Title, identity.Subtitle), titleOnly: identity.TitleOnly && len(identity.Authors) == 0}
	for _, id := range identity.Identifiers {
		if k, ok := identifierKey(id.Type, id.Value); ok && !slices.Contains(key.identifiers, k) {
			key.identifiers = append(key.identifiers, k)
		}
	}
	for _, name := range identity.Authors {
		if words := authorWords(name); len(words) > 0 {
			key.authors = append(key.authors, words)
		}
	}
	return key
}

// Same reports whether k and other are of the same book.
func (k Key) Same(other Key) bool {
	return k.SharesIdentifier(other) || k.sameTitleAndAuthor(other)
}

// SharesIdentifier reports whether k and other carry an identifier in
// common, the surer of the two ways Same matches.
func (k Key) SharesIdentifier(other Key) bool {
	for _, id := range k.identifiers {
		if slices.Contains(other.identifiers, id) {
			return true
		}
	}
	return false
}

func (k Key) sameTitleAndAuthor(other Key) bool {
	return k.byTitle() && other.byTitle() && k.title.matches(other.title) &&
		(other.titleOnly || k.authorsAgree(other.authors))
}

// byTitle reports whether k can match by title: it has one, and an author
// or no authors to compare.
func (k Key) byTitle() bool {
	return k.title.main != "" && (len(k.authors) > 0 || k.titleOnly)
}

// authorsAgree reports whether k's authors and authors have one in common,
// or k has none to compare.
func (k Key) authorsAgree(authors [][]string) bool {
	return k.titleOnly || sharesAuthor(k.authors, authors)
}

// matchableTypes are the File identifier types that say which book a File
// is of.
var matchableTypes = []string{
	models.IdentifierTypeGoodreads,
	models.IdentifierTypeISBN10,
	models.IdentifierTypeISBN13,
	models.IdentifierTypeASIN,
}

// identifierKey is how an identifier compares, and whether it's one that
// says which book a record is of. An ISBN-10 compares as its ISBN-13, so
// either form matches the other.
func identifierKey(kind, value string) (string, bool) {
	if !slices.Contains(matchableTypes, kind) {
		return "", false
	}
	value = identifiers.NormalizeValue(kind, value)
	if value == "" {
		return "", false
	}
	switch kind {
	case models.IdentifierTypeISBN10, models.IdentifierTypeISBN13:
		if isbn13, ok := identifiers.ISBN10To13(value); ok {
			value = isbn13
		}
		return "isbn:" + value, true
	}
	return kind + ":" + value, true
}

// lookupValues are the stored values a File identifier with key could have.
func lookupValues(key string) []string {
	kind, value, _ := strings.Cut(key, ":")
	if kind != "isbn" {
		return []string{value}
	}
	if isbn10, ok := identifiers.ISBN13To10(value); ok {
		return []string{value, isbn10}
	}
	return []string{value}
}

// title is a normalized title in its parts: the main title, the subtitle
// after a colon, and the series suffix, each empty when it has none, and
// the numbers in the subtitle and suffix, which say which volume it is.
type title struct {
	main     string
	subtitle string
	suffix   string
	numbers  string
}

// matches reports whether t and other are the same title: the same main
// title, and no two different subtitles, suffixes, or volume numbers.
func (t title) matches(other title) bool {
	return t.main != "" && t.main == other.main && t.compatible(other)
}

// compatible reports whether t and other, with the same main title, could
// be the same: neither has a subtitle, suffix, or volume numbers that
// differ from the other's. The numbers compare across parts, so "One Piece
// (Vol. 2)" isn't "One Piece" with the subtitle "Vol. 3".
func (t title) compatible(other title) bool {
	return agree(t.subtitle, other.subtitle) && agree(t.suffix, other.suffix) && agree(t.numbers, other.numbers)
}

// exactly reports whether t and other have every part the same.
func (t title) exactly(other title) bool {
	return t == other
}

func agree(a, b string) bool {
	return a == "" || b == "" || a == b
}

var (
	bracketed    = regexp.MustCompile(`\[([^\]]*)\]`)
	seriesSuffix = regexp.MustCompile(`\(([^()]*)\)\s*$`)
	// volumeMarker is a bracketed tag that says which volume a book is,
	// such as "[Volume 2]", "[#2]", or "[2]", as opposed to an edition tag
	// such as "[10th Anniversary Edition]". It runs on folded text.
	volumeMarker = regexp.MustCompile(`^\s*#?\s*\d+\s*$|#\s*\d|\b(vol|volume|book|bk|part|pt|tome|no|issue)\b\.?\s*\d`)
)

// parseTitle splits a title into its parts. A record with one title has
// its subtitle after the first colon outside brackets; a Book keeps its
// subtitle apart, and may have a colon in its title too. Each part loses
// its trailing series suffixes in parentheses and its bracketed tags, which
// make up the suffix when they say which volume it is.
func parseTitle(raw, subtitle string) title {
	head, sub := splitSubtitle(fold(raw))
	head, suffixes := takeTags(head, nil)
	sub, suffixes = takeTags(sub, suffixes)
	extra, suffixes := takeTags(fold(subtitle), suffixes)
	t := title{
		main:     titleWords(head),
		subtitle: strings.TrimSpace(titleWords(sub) + " " + titleWords(extra)),
		suffix:   titleWords(strings.Join(suffixes, " ")),
	}
	var numbers []string
	for _, word := range strings.Fields(t.subtitle + " " + t.suffix) {
		if strings.Trim(word, "0123456789") == "" {
			if n := strings.TrimLeft(word, "0"); n != "" {
				word = n
			} else {
				word = "0"
			}
			numbers = append(numbers, word)
		}
	}
	slices.Sort(numbers)
	t.numbers = strings.Join(slices.Compact(numbers), " ")
	return t
}

// splitSubtitle cuts s at its first colon outside parentheses and
// brackets, so "The Way of Kings (Stormlight Archive: Book 1)" keeps its
// suffix whole.
func splitSubtitle(s string) (string, string) {
	depth := 0
	for i, r := range s {
		switch r {
		case '(', '[':
			depth++
		case ')', ']':
			depth = max(depth-1, 0)
		case ':':
			if depth == 0 {
				return s[:i], s[i+1:]
			}
		}
	}
	return s, ""
}

// takeTags takes from s its bracketed tags and trailing parenthesized
// series suffixes, adding to suffixes those that say which book it is: every
// series suffix, and the bracketed tags that are volume markers.
func takeTags(s string, suffixes []string) (string, []string) {
	s = bracketed.ReplaceAllStringFunc(s, func(tag string) string {
		if inner := tag[1 : len(tag)-1]; volumeMarker.MatchString(inner) {
			suffixes = append(suffixes, inner)
		}
		return " "
	})
	var trailing []string
	for {
		s = strings.TrimSpace(s)
		m := seriesSuffix.FindStringSubmatchIndex(s)
		if m == nil {
			break
		}
		trailing = append([]string{s[m[2]:m[3]]}, trailing...)
		s = s[:m[0]]
	}
	return s, append(suffixes, trailing...)
}

// titleWords is part of a title as words, less a leading article.
func titleWords(s string) string {
	fields := strings.Fields(words(s))
	if len(fields) > 1 {
		switch fields[0] {
		case "the", "a", "an":
			fields = fields[1:]
		}
	}
	return strings.Join(fields, " ")
}

// sharesAuthor reports whether a and b have an author in common.
func sharesAuthor(a, b [][]string) bool {
	for _, x := range a {
		for _, y := range b {
			if sameAuthor(x, y) {
				return true
			}
		}
	}
	return false
}

// sameAuthor compares two authors' sorted name words: the same words, or
// the words of a name of two or more and some more.
func sameAuthor(a, b []string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(a) < 2 && len(a) != len(b) {
		return false
	}
	for _, word := range a {
		if _, found := slices.BinarySearch(b, word); !found {
			return false
		}
	}
	return true
}

// authorWords is an author's name as its distinct words, sorted.
func authorWords(name string) []string {
	fields := strings.Fields(words(fold(name)))
	slices.Sort(fields)
	return slices.Compact(fields)
}

// fold lowercases s and drops the accents of Latin letters and the
// characters that don't show, such as zero-width spaces and soft hyphens.
// Marks on other scripts, such as Japanese dakuten, change the letter, so
// they stay.
func fold(s string) string {
	var b strings.Builder
	latin := false
	for _, r := range norm.NFKD.String(s) {
		if unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Other_Default_Ignorable_Code_Point, r) {
			continue
		}
		if unicode.Is(unicode.Mn, r) {
			if !latin {
				b.WriteRune(r)
			}
			continue
		}
		latin = unicode.Is(unicode.Latin, r)
		b.WriteRune(unicode.ToLower(r))
	}
	return norm.NFC.String(b.String())
}

// words is s, already folded, with apostrophes dropped and other
// punctuation as spaces, its words single spaced. Combining marks left by
// fold stay with their letters.
func words(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\'' || r == '’' || r == 'ʼ':
		case unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.M, r):
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
