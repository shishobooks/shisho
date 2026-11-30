package tocpage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func number(n int) *int { return &n }

// orderedTexts makes ordered lines of text, with no lines behind them.
func orderedTexts(pages [][]string) [][]Ordered {
	out := make([][]Ordered, len(pages))
	for p, page := range pages {
		out[p] = make([]Ordered, len(page))
		for i, text := range page {
			out[p][i] = Ordered{Text: text}
		}
	}
	return out
}

// Each row says which lines it was read from, across pages too.
func TestParseKeepsWhichLinesEachRowCameFrom(t *testing.T) {
	t.Parallel()
	rows := Parse([][]Ordered{
		{
			{Text: "CONTENTS", Lines: []int{0}},
			{Text: "The Storm 4", Lines: []int{2, 3}},
			{Text: "A Title That", Lines: []int{1}},
		},
		{{Text: "Wraps 12", Lines: []int{0}}},
	})
	require.Len(t, rows, 2)
	assert.Equal(t, []LineRef{{Page: 0, Line: 2}, {Page: 0, Line: 3}}, rows[0].Lines)
	assert.Equal(t, []LineRef{{Page: 0, Line: 1}, {Page: 1, Line: 0}}, rows[1].Lines)
}

// A label left out of a title isn't one of its row's lines, so the page
// doesn't outline it, but the row names it as skipped.
func TestParseKeepsALabelsLine(t *testing.T) {
	t.Parallel()
	rows := Parse([][]Ordered{{
		{Text: "Chapter 1", Lines: []int{0}},
		{Text: "The Storm 4", Lines: []int{1}},
	}})
	require.Len(t, rows, 1)
	assert.Equal(t, "The Storm", rows[0].Title)
	assert.Equal(t, []LineRef{{Page: 0, Line: 1}}, rows[0].Lines)
	assert.Equal(t, []LineRef{{Page: 0, Line: 0}}, rows[0].Skipped)
}

func TestParse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		pages [][]string
		want  []Row
	}{
		{
			name:  "leader dots, spaced dots, middle dots, and underscores",
			pages: [][]string{{"The Storm ........ 4", "Ashes . . . . . 12", "Smoke · · · 20", "Fire ____ 31", "Embers…………42"}},
			want: []Row{
				{Title: "The Storm", PrintedPage: "4", Number: number(4)},
				{Title: "Ashes", PrintedPage: "12", Number: number(12)},
				{Title: "Smoke", PrintedPage: "20", Number: number(20)},
				{Title: "Fire", PrintedPage: "31", Number: number(31)},
				{Title: "Embers", PrintedPage: "42", Number: number(42)},
			},
		},
		{
			name:  "leader dots before a page mark it as the page",
			pages: [][]string{{"A New Day .... 4", "Preface .... IV", "Chapter .... 12", "A New Day 20"}},
			want: []Row{
				{Title: "A New Day", PrintedPage: "4", Number: number(4)},
				{Title: "Preface", PrintedPage: "IV", Roman: true},
				{Title: "Chapter", PrintedPage: "12", Number: number(12)},
				{Title: "A New Day", PrintedPage: "20", Number: number(20)},
			},
		},
		{
			name: "leader dots recognition read as letters",
			pages: [][]string{{
				"THE LONG ROAD --veveeeverresssmsesssssessssessens 4",
				"THE FIRST DAY ccocveiiviiiiiiiceeeene 12",
				"THAT WRAPS ACROSS PAGES -.- eveevee 25",
				"The Quiet Season ~~ 31",
			}},
			want: []Row{
				{Title: "THE LONG ROAD", TitleCase: "The Long Road", PrintedPage: "4", Number: number(4)},
				{Title: "THE FIRST DAY", TitleCase: "The First Day", PrintedPage: "12", Number: number(12)},
				{Title: "THAT WRAPS ACROSS PAGES", TitleCase: "That Wraps Across Pages", PrintedPage: "25", Number: number(25)},
				{Title: "The Quiet Season", PrintedPage: "31", Number: number(31)},
			},
		},
		{
			name:  "ordinary lowercase words before the page are kept",
			pages: [][]string{{"A Story that never ends 4", "Where the river runs 12"}},
			want: []Row{
				{Title: "A Story that never ends", PrintedPage: "4", Number: number(4)},
				{Title: "Where the river runs", PrintedPage: "12", Number: number(12)},
			},
		},
		{
			name:  "pages printed before their titles",
			pages: [][]string{{"BIG BOOK of Crochet", "Contents", "2 Rippling Waves", "4 Rippling Tones of Autumn", "10 Almost Preppy Plaid", "vii Preface"}},
			want: []Row{
				{Title: "Rippling Waves", PrintedPage: "2", Number: number(2)},
				{Title: "Rippling Tones of Autumn", PrintedPage: "4", Number: number(4)},
				{Title: "Almost Preppy Plaid", PrintedPage: "10", Number: number(10)},
				{Title: "Preface", PrintedPage: "vii", Roman: true},
			},
		},
		{
			name:  "pages printed before titles that run over several lines",
			pages: [][]string{{"2 Introduction", "4 PART ONE", "The Basics", "of Couture Sewing", "6 CHAPTER 1", "Inside the World", "of Haute Couture"}},
			want: []Row{
				{Title: "Introduction", PrintedPage: "2", Number: number(2)},
				{Title: "PART ONE The Basics of Couture Sewing", TitleCase: "", PrintedPage: "4", Number: number(4)},
				{Title: "CHAPTER 1 Inside the World of Haute Couture", PrintedPage: "6", Number: number(6)},
			},
		},
		{
			name:  "a page number recognition couldn't read",
			pages: [][]string{{"Chapter 35 Whiteout 7", "Chapter 36 Father and Son " + unreadable + "fF", "Chapter 37 The Eight 47"}},
			want: []Row{
				{Title: "Chapter 35 Whiteout", PrintedPage: "7", Number: number(7)},
				{Title: "Chapter 36 Father and Son", PrintedPage: "fF", Unreadable: true},
				{Title: "Chapter 37 The Eight", PrintedPage: "47", Number: number(47)},
			},
		},
		{
			name:  "pages on either side of the titles",
			pages: [][]string{{"The Storm 4", "Ashes 12", "20 The Rescue", "31 Fire"}},
			want: []Row{
				{Title: "The Storm", PrintedPage: "4", Number: number(4)},
				{Title: "Ashes", PrintedPage: "12", Number: number(12)},
				{Title: "The Rescue", PrintedPage: "20", Number: number(20)},
				{Title: "Fire", PrintedPage: "31", Number: number(31)},
			},
		},
		{
			name:  "a chapter number before a title that wraps onto the line with its page",
			pages: [][]string{{"4 Dart Manipulation 68", "5 Designing with Darts (Tuck-Darts, Pleats, Flares,", "and Gathers) 98", "6 Stylelines 121"}},
			want: []Row{
				{Title: "4 Dart Manipulation", PrintedPage: "68", Number: number(68)},
				{Title: "5 Designing with Darts (Tuck-Darts, Pleats, Flares and Gathers)", PrintedPage: "98", Number: number(98)},
				{Title: "6 Stylelines", PrintedPage: "121", Number: number(121)},
			},
		},
		{
			name:  "page prefixes",
			pages: [][]string{{"The Storm p. 4", "Ashes pg 12", "Smoke page 20", "Fire p.31", "Embers Pg. 42"}},
			want: []Row{
				{Title: "The Storm", PrintedPage: "4", Number: number(4)},
				{Title: "Ashes", PrintedPage: "12", Number: number(12)},
				{Title: "Smoke", PrintedPage: "20", Number: number(20)},
				{Title: "Fire", PrintedPage: "31", Number: number(31)},
				{Title: "Embers", PrintedPage: "42", Number: number(42)},
			},
		},
		{
			name:  "a page on the next line",
			pages: [][]string{{"The Storm", "4", "Ashes", "12"}},
			want: []Row{
				{Title: "The Storm", PrintedPage: "4", Number: number(4)},
				{Title: "Ashes", PrintedPage: "12", Number: number(12)},
			},
		},
		{
			// A label above its title is left out of it.
			name:  "Chapter 1 above its title",
			pages: [][]string{{"Chapter 1", "The Storm 4", "Chapter 2", "Ashes 12"}},
			want: []Row{
				{Title: "The Storm", PrintedPage: "4", Number: number(4)},
				{Title: "Ashes", PrintedPage: "12", Number: number(12)},
			},
		},
		{
			// A word the page repeats with numbers that count up by one,
			// as "ADVENTURE 1", "ADVENTURE 2", numbers the chapters, so
			// its numbers aren't pages.
			name: "a numbering word the page repeats",
			pages: [][]string{{
				"*", "ADVENTURE 1", "Are You Really Getting Married?........ 005",
				"ADVENTURE 2", "Do You Really Need to Announce It?...... 045",
				"ADVENTURE 3", "Do You Really Need to Celebrate It?...... 073",
			}},
			want: []Row{
				{Title: "Are You Really Getting Married?", PrintedPage: "005", Number: number(5)},
				{Title: "Do You Really Need to Announce It?", PrintedPage: "045", Number: number(45)},
				{Title: "Do You Really Need to Celebrate It?", PrintedPage: "073", Number: number(73)},
			},
		},
		{
			// A label with no title of its own stays the title.
			name:  "a label alone",
			pages: [][]string{{"Chapter 1", "4", "Chapter 2", "12"}},
			want: []Row{
				{Title: "Chapter 1", PrintedPage: "4", Number: number(4)},
				{Title: "Chapter 2", PrintedPage: "12", Number: number(12)},
			},
		},
		{
			// Words whose numbers don't count up by one are titles with
			// their pages.
			name:  "a repeated word with page numbers",
			pages: [][]string{{"Spring 3", "Spring 40"}},
			want: []Row{
				{Title: "Spring", PrintedPage: "3", Number: number(3)},
				{Title: "Spring", PrintedPage: "40", Number: number(40)},
			},
		},
		{
			// After leader dots, a misread number is an unreadable page,
			// not the start of the next title.
			name:  "a misread page after leader dots",
			pages: [][]string{{"Backstory...... 09%", "Propose....... 115"}},
			want: []Row{
				{Title: "Backstory", PrintedPage: "09%", Unreadable: true},
				{Title: "Propose", PrintedPage: "115", Number: number(115)},
			},
		},
		{
			// Small leader dots read as words of s, c, and e, and a page
			// after them read as letters.
			name: "leader dots read as letters",
			pages: [][]string{{
				"Can You Introduce Yourself Properly? (Part 1) cesses oos",
				"Can You Share Your Crisis? (Part 1) “esses sssessssssssnnas 061",
				"Can You Share Your Life? (Part 1) cesses sssecsscssssssssenns 135",
			}},
			want: []Row{
				{Title: "Can You Introduce Yourself Properly? (Part 1)", PrintedPage: "oos", Number: number(5), Corrected: true},
				{Title: "Can You Share Your Crisis? (Part 1)", PrintedPage: "061", Number: number(61)},
				{Title: "Can You Share Your Life? (Part 1)", PrintedPage: "135", Number: number(135)},
			},
		},
		{
			// Artwork read as text makes rows of symbols and scraps. They
			// are noise, and a row after one doesn't go backward.
			name:  "artwork read as text",
			pages: [][]string{{"The Storm 4", "pr n \\ Ly 444", "Ashes 12", "(RE | IN 100", "#2 30", "J"}},
			want: []Row{
				{Title: "The Storm", PrintedPage: "4", Number: number(4)},
				{Title: "pr n \\ Ly", PrintedPage: "444", Number: number(444), Noise: true},
				{Title: "Ashes", PrintedPage: "12", Number: number(12)},
				{Title: "(RE | IN", TitleCase: "(Re | in", PrintedPage: "100", Number: number(100), Noise: true},
				{Title: "#2", PrintedPage: "30", Number: number(30)},
				{Title: "J", TitleCase: "J", NoPage: true, Noise: true},
			},
		},
		{
			// Short titles with their pages are chapters, as a novel's
			// Roman numerals and "It" are; only a short scrap with no page
			// is artwork.
			name:  "short titles with pages",
			pages: [][]string{{"I ...... 1", "II ...... 12", "IV ...... 40", "It ...... 70"}},
			want: []Row{
				{Title: "I", TitleCase: "I", PrintedPage: "1", Number: number(1)},
				{Title: "II", TitleCase: "II", PrintedPage: "12", Number: number(12)},
				{Title: "IV", TitleCase: "IV", PrintedPage: "40", Number: number(40)},
				{Title: "It", PrintedPage: "70", Number: number(70)},
			},
		},
		{
			// Chapters with one-word titles on consecutive pages aren't
			// labels: a label numbers the title below it.
			name:  "one-word titles on consecutive pages",
			pages: [][]string{{"Prologue 1", "Interlude 9", "Interlude 10", "Epilogue 30"}},
			want: []Row{
				{Title: "Prologue", PrintedPage: "1", Number: number(1)},
				{Title: "Interlude", PrintedPage: "9", Number: number(9)},
				{Title: "Interlude", PrintedPage: "10", Number: number(10)},
				{Title: "Epilogue", PrintedPage: "30", Number: number(30)},
			},
		},
		{
			// A page on the line below a numbered title is that title's
			// page, not a sign that pages lead.
			name:  "numbered titles with pages below them",
			pages: [][]string{{"1. The Storm", "4", "2. Ashes", "18", "3. Smoke", "47"}},
			want: []Row{
				{Title: "1. The Storm", PrintedPage: "4", Number: number(4)},
				{Title: "2. Ashes", PrintedPage: "18", Number: number(18)},
				{Title: "3. Smoke", PrintedPage: "47", Number: number(47)},
			},
		},
		{
			// Punctuation read with a number is artwork, not a chapter.
			name:  "punctuation with numbers",
			pages: [][]string{{"The Storm 4", "* 1", "+ 2", "Ashes 12"}},
			want: []Row{
				{Title: "The Storm", PrintedPage: "4", Number: number(4)},
				{Title: "*", PrintedPage: "1", Number: number(1), Noise: true},
				{Title: "+", PrintedPage: "2", Number: number(2), Noise: true},
				{Title: "Ashes", PrintedPage: "12", Number: number(12)},
			},
		},
		{
			// Pages printed before titles, some on a line of their own
			// above the title they lead.
			name:  "pages leading titles, some on their own line",
			pages: [][]string{{"4 The Storm", "8", "Ashes", "15 Smoke", "19", "Embers"}},
			want: []Row{
				{Title: "The Storm", PrintedPage: "4", Number: number(4)},
				{Title: "Ashes", PrintedPage: "8", Number: number(8)},
				{Title: "Smoke", PrintedPage: "15", Number: number(15)},
				{Title: "Embers", PrintedPage: "19", Number: number(19)},
			},
		},
		{
			// The last label on a page numbers a title on the next page.
			name:  "a label at the end of the page",
			pages: [][]string{{"ADVENTURE 1", "The Storm .... 4", "ADVENTURE 2"}},
			want: []Row{
				{Title: "The Storm", PrintedPage: "4", Number: number(4)},
				{Title: "ADVENTURE 2", TitleCase: "Adventure 2", NoPage: true},
			},
		},
		{
			// A page number column's scrap that reads as digits once
			// letters are read as their look-alikes is that page.
			name:  "a scrap in a column of page numbers",
			pages: [][]string{{"The Storm \x01oos", "Ashes \x01fF"}},
			want: []Row{
				{Title: "The Storm", PrintedPage: "oos", Number: number(5), Corrected: true},
				{Title: "Ashes", PrintedPage: "fF", Unreadable: true},
			},
		},
		{
			name:  "numbering in titles is kept",
			pages: [][]string{{"1. The Storm 4", "#2 Ashes 12", "Chapter 3: Smoke 20"}},
			want: []Row{
				{Title: "1. The Storm", PrintedPage: "4", Number: number(4)},
				{Title: "#2 Ashes", PrintedPage: "12", Number: number(12)},
				{Title: "Chapter 3: Smoke", PrintedPage: "20", Number: number(20)},
			},
		},
		{
			name:  "part headings",
			pages: [][]string{{"Part One", "The Storm 4", "Part 2: After", "Ashes 12", "Book III", "Smoke 20", "Part Four 30", "Fire 31"}},
			want: []Row{
				{Title: "Part One", NoPage: true},
				{Title: "The Storm", PrintedPage: "4", Number: number(4)},
				{Title: "Part 2: After", NoPage: true},
				{Title: "Ashes", PrintedPage: "12", Number: number(12)},
				{Title: "Book III", NoPage: true},
				{Title: "Smoke", PrintedPage: "20", Number: number(20)},
				{Title: "Part Four", PrintedPage: "30", Number: number(30)},
				{Title: "Fire", PrintedPage: "31", Number: number(31)},
			},
		},
		{
			name:  "Roman numerals",
			pages: [][]string{{"Foreword vii", "Preface", "xii", "The Storm 1", "Malcolm X", "Ashes 12"}},
			want: []Row{
				{Title: "Foreword", PrintedPage: "vii", Roman: true},
				{Title: "Preface", PrintedPage: "xii", Roman: true},
				{Title: "The Storm", PrintedPage: "1", Number: number(1)},
				{Title: "Malcolm X Ashes", PrintedPage: "12", Number: number(12)},
			},
		},
		{
			name:  "a title ending in a Roman numeral with its page on the next line",
			pages: [][]string{{"WHO AM I", "45", "Preface iv"}},
			want: []Row{
				{Title: "WHO AM I", TitleCase: "Who Am I", PrintedPage: "45", Number: number(45)},
				{Title: "Preface", PrintedPage: "iv", Roman: true},
			},
		},
		{
			name:  "leader dots or a prefix before a Roman numeral mark it as the page",
			pages: [][]string{{"Preface .... IV", "5", "Foreword p. IX", "The Storm 1"}},
			want: []Row{
				{Title: "Preface", PrintedPage: "IV", Roman: true},
				{Title: "Foreword", PrintedPage: "IX", Roman: true},
				{Title: "The Storm", PrintedPage: "1", Number: number(1)},
			},
		},
		{
			name:  "look-alike digits",
			pages: [][]string{{"The Storm 4", "Ashes 2l", "Smoke 3O", "Fire 4S", "Embers I02"}},
			want: []Row{
				{Title: "The Storm", PrintedPage: "4", Number: number(4)},
				{Title: "Ashes", PrintedPage: "2l", Number: number(21), Corrected: true},
				{Title: "Smoke", PrintedPage: "3O", Number: number(30), Corrected: true},
				{Title: "Fire", PrintedPage: "4S", Number: number(45), Corrected: true},
				{Title: "Embers", PrintedPage: "I02", Number: number(102), Corrected: true},
			},
		},
		{
			name:  "look-alikes only in the page token",
			pages: [][]string{{"SOS 4", "Lost 12"}},
			want: []Row{
				{Title: "SOS", PrintedPage: "4", Number: number(4), TitleCase: "Sos"},
				{Title: "Lost", PrintedPage: "12", Number: number(12)},
			},
		},
		{
			name:  "going backward",
			pages: [][]string{{"The Storm 4", "Ashes 21", "Smoke 12", "Fire 31"}},
			want: []Row{
				{Title: "The Storm", PrintedPage: "4", Number: number(4)},
				{Title: "Ashes", PrintedPage: "21", Number: number(21)},
				{Title: "Smoke", PrintedPage: "12", Number: number(12), GoesBackward: true},
				{Title: "Fire", PrintedPage: "31", Number: number(31)},
			},
		},
		{
			name:  "title case",
			pages: [][]string{{"THE STORM OF THE CENTURY 4", "CHAPTER IV: A TALE OF TWO CITIES 12", "DON'T LOOK BACK 20", "SELF-MADE MAN 31", "The Storm in a TEACUP 42", "1984 50", "第一章 60"}},
			want: []Row{
				{Title: "THE STORM OF THE CENTURY", TitleCase: "The Storm of the Century", PrintedPage: "4", Number: number(4)},
				{Title: "CHAPTER IV: A TALE OF TWO CITIES", TitleCase: "Chapter IV: A Tale of Two Cities", PrintedPage: "12", Number: number(12)},
				{Title: "DON'T LOOK BACK", TitleCase: "Don't Look Back", PrintedPage: "20", Number: number(20)},
				{Title: "SELF-MADE MAN", TitleCase: "Self-Made Man", PrintedPage: "31", Number: number(31)},
				{Title: "The Storm in a TEACUP", PrintedPage: "42", Number: number(42)},
				{Title: "1984", PrintedPage: "50", Number: number(50)},
				{Title: "第一章", PrintedPage: "60", Number: number(60)},
			},
		},
		{
			name:  "a title wrapping across two pages",
			pages: [][]string{{"The Storm 4", "A Very Long Title That"}, {"Wraps Onto the Next One 12", "Ashes 20"}},
			want: []Row{
				{Title: "The Storm", PrintedPage: "4", Number: number(4)},
				{Title: "A Very Long Title That Wraps Onto the Next One", PrintedPage: "12", Number: number(12)},
				{Title: "Ashes", PrintedPage: "20", Number: number(20)},
			},
		},
		{
			name:  "the contents heading and a stray page number are left out",
			pages: [][]string{{"CONTENTS", "The Storm 4", "Ashes 12", "v"}},
			want: []Row{
				{Title: "The Storm", PrintedPage: "4", Number: number(4)},
				{Title: "Ashes", PrintedPage: "12", Number: number(12)},
			},
		},
		{
			name:  "lines with no page at the end",
			pages: [][]string{{"The Storm 4", "Afterword"}},
			want: []Row{
				{Title: "The Storm", PrintedPage: "4", Number: number(4)},
				{Title: "Afterword", NoPage: true},
			},
		},
		{
			name:  "nothing read",
			pages: [][]string{{}},
			want:  []Row{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, Parse(orderedTexts(tt.pages)))
		})
	}
}

func TestStartingOffset(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		rows        []Row
		lastTOCPage int
		want        int
	}{
		{
			name:        "the first numbered row lands right after the table of contents page",
			rows:        []Row{{Title: "Part One", NoPage: true}, {Title: "Foreword", Roman: true}, {Title: "The Storm", Number: number(1)}, {Title: "Ashes", Number: number(12)}},
			lastTOCPage: 4,
			want:        5,
		},
		{
			name:        "front matter counted in the printed pages",
			rows:        []Row{{Title: "The Storm", Number: number(9)}},
			lastTOCPage: 2,
			want:        -5,
		},
		{
			name:        "a row of artwork read as text isn't the first",
			rows:        []Row{{Title: "NN |", Number: number(1), Noise: true}, {Title: "The Storm", Number: number(5)}},
			lastTOCPage: 2,
			want:        -1,
		},
		{
			name:        "no numbered rows",
			rows:        []Row{},
			lastTOCPage: 2,
			want:        3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, StartingOffset(tt.rows, tt.lastTOCPage, NewPageMap(40, nil)))
		})
	}
}
