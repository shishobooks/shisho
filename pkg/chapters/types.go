package chapters

// ChapterInput represents a chapter in API requests.
type ChapterInput struct {
	Title            string         `json:"title"`
	StartPage        *int           `json:"start_page"`
	StartTimestampMs *int64         `json:"start_timestamp_ms"`
	Href             *string        `json:"href"`
	Children         []ChapterInput `json:"children"`
}

// ReplaceChaptersPayload is the request body for replacing chapters.
type ReplaceChaptersPayload struct {
	Chapters []ChapterInput `json:"chapters"`
}

// TOCPageBox is where a line sits on its page, as fractions of the
// page's width and height measured from its top left corner.
type TOCPageBox struct {
	Left   float64 `json:"left" validate:"min=0,max=1"`
	Top    float64 `json:"top" validate:"min=0,max=1"`
	Right  float64 `json:"right" validate:"min=0,max=1"`
	Bottom float64 `json:"bottom" validate:"min=0,max=1"`
}

// TOCPageLine is one line a client's text recognition read from a
// table of contents page.
type TOCPageLine struct {
	Text string      `json:"text" validate:"max=500"`
	Box  *TOCPageBox `json:"box" validate:"required" tstype:"TOCPageBox,required"`
}

// TOCPageInput is one table of contents page: its 0-indexed page in the File
// and, when the client has read it, its lines. Lines left out means the
// page hasn't been read, so the server reads a PDF's page from its text
// layer; an empty list means recognition found nothing. AlternateLines are
// the lines of a second reading, made another way after the first came
// back unclear; the server keeps whichever parses better. Area is the part
// of the page to read from its text layer, as the client crops a page it
// recognizes itself.
type TOCPageInput struct {
	Page           *int          `json:"page" validate:"required,min=0" tstype:"number,required"`
	Lines          []TOCPageLine `json:"lines,omitempty" validate:"omitempty,max=1000,dive"`
	AlternateLines []TOCPageLine `json:"alternate_lines,omitempty" validate:"omitempty,max=1000,dive"`
	Area           *TOCPageBox   `json:"area,omitempty"`
}

// ParseTOCPagesPayload is the request body for turning a File's table of
// contents pages into chapter rows. It carries every table of contents page
// read so far, consecutive and in the File's order, since the server keeps
// nothing between requests (ADR 0030).
type ParseTOCPagesPayload struct {
	Pages []TOCPageInput `json:"pages" validate:"required,min=1,max=20,dive"`
}

// TOCPageSource is where a table of contents page's lines came from.
type TOCPageSource string

const (
	// TOCPageSourceTextLayer is lines the server read from a PDF page's
	// text layer.
	TOCPageSourceTextLayer TOCPageSource = "text_layer"
	// TOCPageSourceClient is lines the client's text recognition read.
	TOCPageSourceClient TOCPageSource = "client"
	// TOCPageSourceNeedsRecognition is a page sent without lines that
	// the client has to read and send again.
	TOCPageSourceNeedsRecognition TOCPageSource = "needs_recognition"
)

// TOCPageRowFlag marks a row that needs a look before it's applied.
type TOCPageRowFlag string

const (
	// TOCPageRowFlagNoPage is a row with no Printed page, as a part
	// heading.
	TOCPageRowFlagNoPage TOCPageRowFlag = "no_page"
	// TOCPageRowFlagRomanNumeral is a row whose Printed page is a Roman
	// numeral, which the Page offset doesn't place.
	TOCPageRowFlagRomanNumeral TOCPageRowFlag = "roman_numeral"
	// TOCPageRowFlagGoesBackward is a row whose Printed page is lower
	// than the row before it.
	TOCPageRowFlagGoesBackward TOCPageRowFlag = "goes_backward"
	// TOCPageRowFlagCorrectedDigits is a row whose Printed page had
	// look-alike characters read as digits.
	TOCPageRowFlagCorrectedDigits TOCPageRowFlag = "corrected_digits"
	// TOCPageRowFlagUnreadablePage is a row whose Printed page text
	// recognition couldn't read as a number. It's kept as read.
	TOCPageRowFlagUnreadablePage TOCPageRowFlag = "unreadable_page"
)

// TOCPageOffsetSource is where the starting Page offset came from.
type TOCPageOffsetSource string

const (
	// TOCPageOffsetSourceAfterTOCPages is the smallest offset that
	// puts the first numbered row after the last table of contents page.
	TOCPageOffsetSourceAfterTOCPages TOCPageOffsetSource = "after_toc_pages"
	// TOCPageOffsetSourcePageLabels is the offset of the first row a PDF's
	// page labels placed. They place each row they label exactly, so rows
	// can start on pages the offset alone wouldn't give.
	TOCPageOffsetSourcePageLabels TOCPageOffsetSource = "page_labels"
)

// TOCPageResult says where one table of contents page's lines came from.
// Unclear is set when a page read once parses into too few rows, rows out
// of order, or a page that couldn't be read, so a client that can read it
// another way should send that reading as its alternate lines.
// AlternateUsed is set when the rows come from the alternate lines, so a
// client showing what was read shows those. Lines are the lines read from a
// page's text layer, which the client doesn't have; rows' lines index them.
type TOCPageResult struct {
	Page          int           `json:"page"`
	Source        TOCPageSource `json:"source"`
	Unclear       bool          `json:"unclear"`
	AlternateUsed bool          `json:"alternate_used"`
	Lines         []TOCPageLine `json:"lines,omitempty"`
}

// TOCPageLineRef is one line a row was read from: its File page and its
// index among the lines of the reading kept for that page.
type TOCPageLineRef struct {
	Page  int `json:"page"`
	Index int `json:"index"`
}

// TOCPageRow is one chapter row parsed from the table of contents pages. A
// field it has no value for is left out, as its generated type says.
type TOCPageRow struct {
	// Title is the title as read.
	Title string `json:"title"`
	// TitleCase is the title in title case when it was printed in capitals.
	TitleCase *string `json:"title_case,omitempty"`
	// PrintedPage is the Printed page as read.
	PrintedPage *string `json:"printed_page,omitempty"`
	// PrintedPageNumber is the Printed page's number, when it is one.
	PrintedPageNumber *int `json:"printed_page_number,omitempty"`
	// StartPage is the suggested 0-indexed start page in the File.
	StartPage *int `json:"start_page,omitempty"`
	// Checked is whether the row starts checked for applying.
	Checked bool             `json:"checked"`
	Flags   []TOCPageRowFlag `json:"flags"`
	// FrontMatter marks the Cover and the Table of Contents, which the table
	// of contents doesn't list. They're placed by StartPage, not by a
	// Printed page, so they don't move with the Page offset.
	FrontMatter bool `json:"front_matter"`
	// Lines are the lines the row was read from.
	Lines []TOCPageLineRef `json:"lines"`
}

// ParseTOCPagesResponse is the chapter rows parsed from table of contents
// pages.
type ParseTOCPagesResponse struct {
	Pages []TOCPageResult `json:"pages"`
	// Rows start with the front matter rows, the same ones in every response
	// for the same first page, then the rows read from the pages in order. A
	// response whose rows are all front matter read no chapters.
	Rows             []TOCPageRow        `json:"rows"`
	PageOffset       int                 `json:"page_offset"`
	PageOffsetSource TOCPageOffsetSource `json:"page_offset_source"`
	// SpreadPages are the 0-indexed pages that hold two printed pages side
	// by side. Each counts as two pages when a Printed page plus the Page
	// offset is placed.
	SpreadPages []int `json:"spread_pages"`
	// SkippedLines are lines left out of every row on purpose, as a
	// chapter's label above its title or artwork read as text, which a
	// client doesn't outline.
	SkippedLines []TOCPageLineRef `json:"skipped_lines"`
}
