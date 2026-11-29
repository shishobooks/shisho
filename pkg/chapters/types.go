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

// ContentsPageBox is where a line sits on its page, as fractions of the
// page's width and height measured from its top left corner.
type ContentsPageBox struct {
	Left   float64 `json:"left" validate:"min=0,max=1"`
	Top    float64 `json:"top" validate:"min=0,max=1"`
	Right  float64 `json:"right" validate:"min=0,max=1"`
	Bottom float64 `json:"bottom" validate:"min=0,max=1"`
}

// ContentsPageLine is one line a client's text recognition read from a
// Contents page.
type ContentsPageLine struct {
	Text string           `json:"text" validate:"max=500"`
	Box  *ContentsPageBox `json:"box" validate:"required" tstype:"ContentsPageBox,required"`
}

// ContentsPageInput is one Contents page: its 0-indexed page in the File
// and, when the client has read it, its lines. Lines left out means the
// page hasn't been read; an empty list means recognition found nothing.
type ContentsPageInput struct {
	Page  *int               `json:"page" validate:"required,min=0" tstype:"number,required"`
	Lines []ContentsPageLine `json:"lines,omitempty" validate:"omitempty,max=1000,dive"`
}

// ParseContentsPagesPayload is the request body for turning a File's
// Contents pages into chapter rows. It carries every Contents page read so
// far, consecutive and in the File's order, since the server keeps nothing
// between requests (ADR 0030).
type ParseContentsPagesPayload struct {
	Pages []ContentsPageInput `json:"pages" validate:"required,min=1,max=20,dive"`
}

// ContentsPageSource is where a Contents page's lines came from.
type ContentsPageSource string

const (
	// ContentsPageSourceClient is lines the client's text recognition read.
	ContentsPageSourceClient ContentsPageSource = "client"
	// ContentsPageSourceNeedsRecognition is a page sent without lines that
	// the client has to read and send again.
	ContentsPageSourceNeedsRecognition ContentsPageSource = "needs_recognition"
)

// ContentsPageRowFlag marks a row that needs a look before it's applied.
type ContentsPageRowFlag string

const (
	// ContentsPageRowFlagNoPage is a row with no Printed page, as a part
	// heading.
	ContentsPageRowFlagNoPage ContentsPageRowFlag = "no_page"
	// ContentsPageRowFlagRomanNumeral is a row whose Printed page is a Roman
	// numeral, which the Page offset doesn't place.
	ContentsPageRowFlagRomanNumeral ContentsPageRowFlag = "roman_numeral"
	// ContentsPageRowFlagGoesBackward is a row whose Printed page is lower
	// than the row before it.
	ContentsPageRowFlagGoesBackward ContentsPageRowFlag = "goes_backward"
	// ContentsPageRowFlagCorrectedDigits is a row whose Printed page had
	// look-alike characters read as digits.
	ContentsPageRowFlagCorrectedDigits ContentsPageRowFlag = "corrected_digits"
)

// ContentsPageOffsetSource is where the starting Page offset came from.
type ContentsPageOffsetSource string

const (
	// ContentsPageOffsetSourceAfterContentsPages is the smallest offset that
	// puts the first numbered row after the last Contents page.
	ContentsPageOffsetSourceAfterContentsPages ContentsPageOffsetSource = "after_contents_pages"
)

// ContentsPageResult says where one Contents page's lines came from.
type ContentsPageResult struct {
	Page   int                `json:"page"`
	Source ContentsPageSource `json:"source"`
}

// ContentsPageRow is one chapter row parsed from the Contents pages.
type ContentsPageRow struct {
	// Title is the title as read.
	Title string `json:"title"`
	// TitleCase is the title in title case when it was printed in capitals.
	TitleCase *string `json:"title_case"`
	// PrintedPage is the Printed page as read.
	PrintedPage *string `json:"printed_page"`
	// PrintedPageNumber is the Printed page's number, when it is one.
	PrintedPageNumber *int `json:"printed_page_number"`
	// StartPage is the suggested 0-indexed start page in the File.
	StartPage *int `json:"start_page"`
	// Checked is whether the row starts checked for applying.
	Checked bool                  `json:"checked"`
	Flags   []ContentsPageRowFlag `json:"flags"`
}

// ParseContentsPagesResponse is the chapter rows parsed from Contents pages.
type ParseContentsPagesResponse struct {
	Pages            []ContentsPageResult     `json:"pages"`
	Rows             []ContentsPageRow        `json:"rows"`
	PageOffset       int                      `json:"page_offset"`
	PageOffsetSource ContentsPageOffsetSource `json:"page_offset_source"`
}
