package reading

import (
	"time"

	"github.com/shishobooks/shisho/pkg/models"
)

// BookReadingResponse is the signed-in user's reading record for one Book:
// the derived Reading Status, every Read-through, the Rating, and whether
// and where the Book is on To Read. Read-throughs come newest first: the one underway,
// then ended ones by end day, undated ones last.
type BookReadingResponse struct {
	BookID       int                   `json:"book_id"`
	Status       *string               `json:"status" tstype:"ReadingStatus | null"`
	Rating       *float64              `json:"rating" tstype:"number | null"` // Stars, in quarter steps from 0.25 to 5
	OnToRead     bool                  `json:"on_to_read"`
	ToReadPlace  *int                  `json:"to_read_place" tstype:"number | null"` // 1-based place on To Read as the To Read page shows it, among Books in libraries the user can reach
	ReadThroughs []*models.ReadThrough `json:"read_throughs" tstype:"ReadThrough[]"`
	// SessionCounts is how many Reading Sessions each Read-through has, by
	// its id.
	SessionCounts map[int]int `json:"session_counts"`
	// Paces is the pace of each Read-through that has one, by its id.
	Paces map[int]ReadingPace `json:"paces" tstype:"{ [id: number]: ReadingPace | undefined }"`
	// OtherSessionCount is how many of the user's Reading Sessions of the
	// Book's Files are on no Read-through, such as listening again after
	// finishing it.
	OtherSessionCount int     `json:"other_session_count"`
	PageFlow          *string `json:"page_flow" tstype:"PageFlow | null"` // The flow chosen for the Page-based reader; null lets the reader pick
	// Progress is how far through the Book the user is, from 0 to 1: the
	// furthest of its main Files' positions, while a Read-through is underway.
	Progress *float64 `json:"progress" tstype:"number | null"`
	// Positions is the Reading Position of each of the Book's Files that has
	// one, whatever its status. Progress is what says the Book is in progress.
	Positions []*models.ReadingPosition `json:"positions" tstype:"ReadingPosition[]"`
	// LastReadAt is the latest reading in the Read-through underway, on any of
	// the Book's main Files, including listening imported from Audible. Null
	// with nothing underway or no reading yet.
	LastReadAt *time.Time `json:"last_read_at" tstype:"string | null"`
	// LastReadDay is the day of that latest reading when it knows only its
	// day, as listening imported from Audible does (ADR 0039). LastReadAt is
	// then a placeholder on that day, so nothing shows its time. Null
	// otherwise.
	LastReadDay *string `json:"last_read_day" tstype:"string | null"`
}

// ReadThroughChangeResponse answers a change to one of the user's
// Read-throughs: the Read-through as the change left it (as it was, for a
// delete), and its Book's reading record, which is null when it's unlinked
// or its Book is in a library the user can no longer reach.
type ReadThroughChangeResponse struct {
	ReadThrough *models.ReadThrough  `json:"read_through" tstype:"ReadThrough,required"`
	Reading     *BookReadingResponse `json:"reading" tstype:"BookReadingResponse | null,required"`
}

// DayPayload carries the user's "today" for a transition that dates
// a Read-through. It is the browser's local date, since a day is in the
// user's time zone.
type DayPayload struct {
	Today string `json:"today" validate:"required,date"`
}

// UpdateReadThroughPayload replaces both days of a Read-through. Null
// clears a day. A Read-through still underway has no end day.
type UpdateReadThroughPayload struct {
	BeginDay *string `json:"begin_day" validate:"omitempty,date" tstype:"string | null"`
	EndDay   *string `json:"end_day" validate:"omitempty,date" tstype:"string | null"`
}

// What to do with a Read-through underway linked to a Book the user marked
// Reference, which can't have one underway (ADR 0028): end it as finished or
// Did Not Finish, remove Reference, or keep only its Reading Sessions, as
// choosing Reference does with one.
const (
	//tygo:emit export type ReferenceChoice = typeof ReferenceChoiceFinish | typeof ReferenceChoiceAbandon | typeof ReferenceChoiceRemoveReference | typeof ReferenceChoiceSessionsOnly;
	ReferenceChoiceFinish          = "finish"
	ReferenceChoiceAbandon         = "abandon"
	ReferenceChoiceRemoveReference = "remove_reference"
	ReferenceChoiceSessionsOnly    = "sessions_only"
)

// Whose days a Read-through combined with the Book's keeps when their days
// conflict: the Book's own, or those of the Read-through linked to it.
const (
	//tygo:emit export type KeepDays = typeof KeepDaysBook | typeof KeepDaysReadThrough;
	KeepDaysBook        = "book"
	KeepDaysReadThrough = "read_through"
)

// ChangeReadThroughBookPayload links a Read-through to BookID, or unlinks it
// when BookID is null. Linking combines it with a pass the Book already
// has, by the pairing rule (ADR 0034): KeepDays is needed when their days
// conflict, and Reference when it's underway and the Book is Reference.
// Today is the user's local date, which dates a pass that choice ends.
type ChangeReadThroughBookPayload struct {
	BookID    *int    `json:"book_id" validate:"omitempty,min=1" tstype:"number | null,required"`
	Today     string  `json:"today" validate:"required,date"`
	KeepDays  *string `json:"keep_days,omitempty" validate:"omitempty,oneof=book read_through" tstype:"KeepDays"`
	Reference *string `json:"reference,omitempty" validate:"omitempty,oneof=finish abandon remove_reference sessions_only" tstype:"ReferenceChoice"`
}

// LinkReadThroughPreviewQuery asks what linking a Read-through to BookID
// would do, with the Reference choice the user made so far, if any.
type LinkReadThroughPreviewQuery struct {
	BookID    int     `query:"book_id" json:"book_id" validate:"required,min=1"`
	Today     string  `query:"today" json:"today" validate:"required,date"`
	Reference *string `query:"reference" json:"reference,omitempty" validate:"omitempty,oneof=finish abandon remove_reference sessions_only" tstype:"ReferenceChoice"`
}

// LinkReadThroughPreviewResponse is what linking a Read-through to a Book
// would do, so the picker can ask for the choices it needs.
type LinkReadThroughPreviewResponse struct {
	// NeedsReferenceChoice is true for a Read-through underway and a Book
	// marked Reference, and CanKeepSessionsOnly when the Read-through has
	// Reading Sessions to keep. Until a choice is made, the rest is unknown.
	NeedsReferenceChoice bool `json:"needs_reference_choice"`
	CanKeepSessionsOnly  bool `json:"can_keep_sessions_only"`
	// CombinesWith is the Book's Read-through it would combine with, or null
	// when it would be a pass of its own.
	CombinesWith *models.ReadThrough `json:"combines_with" tstype:"ReadThrough | null,required"`
	// DaysConflict is true when the two passes' days conflict, and BookDays
	// and ReadThroughDays are the days the combined pass gets for keeping the
	// Book's days or the linked Read-through's.
	DaysConflict    bool      `json:"days_conflict"`
	BookDays        *PassDays `json:"book_days" tstype:"PassDays | null,required"`
	ReadThroughDays *PassDays `json:"read_through_days" tstype:"PassDays | null,required"`
}

// PassDays are a Read-through's begin and end days, either unknown.
type PassDays struct {
	BeginDay *string `json:"begin_day" tstype:"string | null,required"`
	EndDay   *string `json:"end_day" tstype:"string | null,required"`
}

// SetRatingPayload sets the Rating in stars, in quarter steps from 0.25 to
// 5. Null clears it.
type SetRatingPayload struct {
	Rating *float64 `json:"rating" validate:"omitempty,min=0.25,max=5" tstype:"number | null"`
}

// ReorderToReadPayload puts the named Books, all on To Read, in this order.
// Books on To Read it leaves out keep their places, so a page showing only
// the Books in libraries the user can reach can reorder those.
type ReorderToReadPayload struct {
	BookIDs []int `json:"book_ids" validate:"required,min=1,max=500,dive,min=1"`
	// MovedBookID is the Book the user dragged, which orders the Shisho
	// app's late moves against this one (ADR 0024). Without it, the Books
	// outside the longest run left in order count as moved, which can't
	// tell a Book dragged one place from its neighbor.
	MovedBookID *int `json:"moved_book_id,omitempty" validate:"omitempty,min=1" tstype:"number"`
}

// BulkFinishPayload marks each of the named Books read, as marking one
// read does. Today is the user's local date, for a Book with nothing
// underway.
type BulkFinishPayload struct {
	BookIDs []int  `json:"book_ids" validate:"required,min=1,max=500,dive,min=1"`
	Today   string `json:"today" validate:"required,date"`
}

// BulkNotStartedPayload marks each of the named Books not started, as
// marking one does: its Read-through underway is deleted.
type BulkNotStartedPayload struct {
	BookIDs []int `json:"book_ids" validate:"required,min=1,max=500,dive,min=1"`
}

// MarkReferencePayload marks a Book Reference. ReadThroughID is the
// Read-through underway the user confirmed deleting, or null when they saw
// none, so a Read-through started elsewhere since isn't deleted unasked.
type MarkReferencePayload struct {
	ReadThroughID *int `json:"read_through_id" tstype:"number | null"`
}

// BulkReferencePayload marks each of the named Books Reference, or removes
// the mark, as doing so for one does.
type BulkReferencePayload struct {
	BookIDs []int `json:"book_ids" validate:"required,min=1,max=500,dive,min=1"`
}

// BulkReadingResponse says how many of the named Books a bulk reading
// change changed and how many it skipped because they were already in the
// state it sets. A Book named twice counts once.
type BulkReadingResponse struct {
	Changed int `json:"changed"`
	Skipped int `json:"skipped"`
}

// SetPageFlowPayload saves the flow the Page-based reader uses for the
// Book. Null clears it, so the reader picks one from the page shapes again.
type SetPageFlowPayload struct {
	PageFlow *string `json:"page_flow" validate:"omitempty,oneof=paginated scrolled" tstype:"PageFlow | null"`
}

// UpdatePositionPayload is a web reader reporting where the user is in a
// File. It carries the position in the one form the reader keeps (a CFI for
// the ebook reader, a 0-based page for comics and PDFs, seconds for
// audiobooks), and optionally a Reading Session the reader just finished. A
// reader that hasn't moved since opening sends only the session, which
// changes no position or status.
type UpdatePositionPayload struct {
	CFI     *string  `json:"cfi,omitempty" validate:"omitempty,min=1,max=4096"`
	Page    *int     `json:"page,omitempty" validate:"omitempty,min=0"`
	Seconds *float64 `json:"seconds,omitempty" validate:"omitempty,min=0"`
	// Percentage is required with a position.
	Percentage *float64 `json:"percentage,omitempty" validate:"omitempty,min=0,max=1"`
	// AtEnd is the reader at the end of the File, or playback ending, which
	// finishes the Read-through underway.
	AtEnd bool `json:"at_end,omitempty"`
	// ListenedSeconds is how long the player has played in this sitting,
	// including any session sent with the update. Five seconds of it start
	// or resume a Read-through.
	ListenedSeconds *float64 `json:"listened_seconds,omitempty" validate:"omitempty,min=0"`
	// ListeningSince is when this sitting began: a Read-through it starts
	// begins that day and takes what it already recorded. Out of range, more
	// than a day ago or in the future, it's ignored.
	ListeningSince *time.Time `json:"listening_since,omitempty"`
	// Opened is the reader opened at this place by a link, which saves it as
	// the place without counting as reading.
	Opened bool `json:"opened,omitempty"`
	// OccurredAt is when the reader was at the position, so an update that
	// arrives late can't replace a newer one. Omitted is now.
	OccurredAt *time.Time      `json:"occurred_at,omitempty"`
	Session    *SessionPayload `json:"session,omitempty"`
}

// SessionPayload is a finished Reading Session the web reader timed.
type SessionPayload struct {
	StartedAt       time.Time `json:"started_at" validate:"required"`
	EndedAt         time.Time `json:"ended_at" validate:"required"`
	StartPercentage *float64  `json:"start_percentage" validate:"required,min=0,max=1" tstype:",required"`
	EndPercentage   *float64  `json:"end_percentage" validate:"required,min=0,max=1" tstype:",required"`
	// Duration is the seconds the reader counted, which caps each page; none
	// counts the whole span.
	Duration *int `json:"duration,omitempty" validate:"omitempty,min=0"`
}

// UpdatePositionResponse says what a position update did, so the reader
// can show the finish toast. The update service returns it for every
// source.
type UpdatePositionResponse struct {
	BookID int `json:"book_id"`
	// Accepted is false for an update older than the saved position, or
	// one that carried only a session: neither changed the position.
	Accepted bool `json:"accepted"`
	// Started is true when the update started a Read-through.
	Started bool `json:"started"`
	// Resumed is true when the update resumed a paused Read-through.
	Resumed bool `json:"resumed"`
	// Reverted is true when the update undid an automatic finish.
	Reverted bool `json:"reverted"`
	// FinishedReadThroughID is the Read-through the update finished, which
	// the toast's Undo names.
	FinishedReadThroughID *int `json:"finished_read_through_id" tstype:"number | null,required"`
}

// FilePositionResponse is the signed-in user's Reading Position in a File,
// or null when they have none. The wrapper keeps "no position yet" a 200
// the reader can open at the start from, rather than an error.
type FilePositionResponse struct {
	Position *models.ReadingPosition `json:"position" tstype:"ReadingPosition | null,required"`
}

// FileTextLengthsResponse is how much text each content document of an EPUB
// or KePub File holds, in code points, by its path in the archive, or null
// for a File whose text the server can't count. The web reader measures how
// far through the book it is by these, as the server and the Shisho app do,
// rather than by each document's size in the archive, which counts markup.
type FileTextLengthsResponse struct {
	Lengths map[string]int `json:"lengths" tstype:"{ [path: string]: number } | null,required"`
}

// ListReadingHistoryQuery pages through the signed-in user's Read-throughs
// for all time. Outcome keeps only Read-throughs with that outcome,
// Unlinked only Unlinked Read-throughs, and Suggested only Unlinked
// Read-throughs with a Book suggested for them.
type ListReadingHistoryQuery struct {
	Limit     int     `query:"limit" json:"limit,omitempty" default:"50" validate:"min=1,max=100"`
	Offset    int     `query:"offset" json:"offset,omitempty" validate:"min=0"`
	Outcome   *string `query:"outcome" json:"outcome,omitempty" validate:"omitempty,oneof=underway finished abandoned" tstype:"ReadThroughOutcome"`
	Unlinked  bool    `query:"unlinked" json:"unlinked,omitempty"`
	Suggested bool    `query:"suggested" json:"suggested,omitempty"`
	// Year lists the Read-throughs that ended in it, or began in it when
	// they have no end, and those underway that began in it or before.
	Year *int `query:"year" json:"year,omitempty" validate:"omitempty,min=1,max=9999"`
}

// ListReadingHistoryResponse is a page of Reading History, newest first,
// with Years, every year it can be filtered to, newest first.
type ListReadingHistoryResponse struct {
	Items []*ReadingHistoryEntry `json:"items" tstype:"ReadingHistoryEntry[]"`
	Total int                    `json:"total"`
	Years []int                  `json:"years"`
}

// ReadingHistoryEntry is one Read-through on Reading History, with what it
// takes to show it.
//
//nolint:revive // named for the Reading History page, as generated TS types are global
type ReadingHistoryEntry struct {
	ReadThroughEntry `tstype:",extends"`
	// CanReread is whether "Start a reread" applies: the user can reach the
	// Book and has no Read-through of it underway.
	CanReread bool `json:"can_reread"`
	// SessionCount is how many Reading Sessions the Read-through has.
	SessionCount int `json:"session_count"`
	// RatingUnits is the user's Rating in quarter stars: the Book's, or an
	// Unlinked Read-through's own. Null when unrated.
	RatingUnits *int `json:"rating_units" tstype:"number | null,required"`
	// Suggestions are the Books an Unlinked Read-through might be of, in
	// libraries the user can reach, leaving out those they rejected, up to
	// five. Empty for a Read-through with a Book.
	Suggestions []*ReadThroughSuggestion `json:"suggestions" tstype:"ReadThroughSuggestion[]"`
}

// ReadThroughSuggestion is a Book suggested for an Unlinked Read-through: one
// with an identifier it kept, or the same title and an author.
type ReadThroughSuggestion struct {
	Book ReadingHistoryBook `json:"book"`
	// Title and Subtitle are the Book's, apart, as its page shows them.
	Title       string   `json:"title"`
	Subtitle    *string  `json:"subtitle" tstype:"string | null,required"`
	Authors     []string `json:"authors"`
	LibraryName string   `json:"library_name"`
	// SortTitle is the Book's, which a History Import review lists cards
	// by, and Rating the user's, in quarter stars, which a card shows. Only
	// DescribeBooks fills them in.
	SortTitle string `json:"-"`
	Rating    *int   `json:"-"`
}

// ReadingSuggestionCountResponse is how many of the user's Unlinked
// Read-throughs have a Book suggested, counting each identity once, so
// rereads of one Book count as one.
//
//nolint:revive // named for the Reading History page, as generated TS types are global
type ReadingSuggestionCountResponse struct {
	Count int `json:"count"`
}

// ReadThroughSessionsResponse is every Reading Session of one of the
// user's Read-throughs, in the order they started. It's every one, so it
// isn't paged.
type ReadThroughSessionsResponse struct {
	// TimeZone is the IANA zone to show the Sessions in: the user's, or UTC
	// when they set none.
	TimeZone string               `json:"time_zone"`
	Items    []ReadThroughSession `json:"items"`
}

// ReadThroughSession is one Reading Session of a Read-through. Seconds is
// the time it recorded, which can be less than its span.
type ReadThroughSession struct {
	ID int `json:"id"`
	// StartedAt and EndedAt are placeholders, on the Session's day in the
	// user's zone, when DayOnly says it knows only its day (ADR 0039).
	StartedAt       time.Time `json:"started_at"`
	EndedAt         time.Time `json:"ended_at"`
	DayOnly         bool      `json:"day_only"`
	Seconds         int       `json:"seconds"`
	StartPercentage float64   `json:"start_percentage"`
	EndPercentage   float64   `json:"end_percentage"`
	Kind            string    `json:"kind" tstype:"ReadingKind"`
	Source          string    `json:"source" tstype:"ReadingSource"`
	// Measured is false for a Session its source estimated.
	Measured bool `json:"measured"`
	// DeviceID and DeviceName are the user's Device it came from, null for
	// the web reader or a Device since deleted.
	DeviceID   *string `json:"device_id" tstype:"string | null,required"`
	DeviceName *string `json:"device_name" tstype:"string | null,required"`
	// Pace is how fast it went, by its File's kind; null when it doesn't
	// count toward pace.
	Pace *ReadingPace `json:"pace" tstype:"ReadingPace | null,required"`
}

// ReadThroughEntry is one of the user's Read-throughs with what it takes to
// show it, wherever Read-throughs are listed.
type ReadThroughEntry struct {
	ReadThrough *models.ReadThrough `json:"read_through" tstype:"ReadThrough,required"`
	// Title and Authors are the Book's, or for an Unlinked Read-through the
	// copy it keeps.
	Title   string   `json:"title"`
	Authors []string `json:"authors"`
	// Unlinked is true for an Unlinked Read-through, which has no Book.
	Unlinked bool `json:"unlinked"`
	// Book is the Book when the user can still reach it: null when it's
	// unlinked or sits in a library they no longer have access to.
	Book *ReadingHistoryBook `json:"book" tstype:"ReadingHistoryBook | null,required"`
	// Pace is how fast it went; null when none of its Sessions count toward
	// pace.
	Pace *ReadingPace `json:"pace" tstype:"ReadingPace | null,required"`
}

// ReadingHistoryBook is what a Reading History row needs to link to its
// Book and show its cover.
//
//nolint:revive // named for the Reading History page, as generated TS types are global
type ReadingHistoryBook struct {
	ID            int    `json:"id"`
	LibraryID     int    `json:"library_id"`
	CoverCacheKey string `json:"cover_cache_key"`
}

// ReadingStatsQuery picks the range Reading Stats covers: one calendar
// year, or all time when Year is omitted.
//
//nolint:revive // named for the Reading Stats page, as generated TS types are global
type ReadingStatsQuery struct {
	Year *int `query:"year" json:"year,omitempty" validate:"omitempty,min=1,max=9999"`
}

// Kinds of reading a finished Book is counted under on Reading Stats, from
// the Files its Read-through was read in.
const (
	//tygo:emit export type ReadingStatsKind = typeof ReadingStatsKindEbook | typeof ReadingStatsKindComic | typeof ReadingStatsKindAudiobook | typeof ReadingStatsKindUnknown;
	ReadingStatsKindEbook     = "ebook"
	ReadingStatsKindComic     = "comic"
	ReadingStatsKindAudiobook = "audiobook"
	ReadingStatsKindUnknown   = "unknown"
)

// ReadingStatsResponse is the signed-in user's Reading Stats for one range.
// Session time is grouped into days in the user's time zone; Read-throughs
// count by the day they ended, as stored.
//
//nolint:revive // named for the Reading Stats page, as generated TS types are global
type ReadingStatsResponse struct {
	// Year is the year covered, or null for all time.
	Year *int `json:"year" tstype:"number | null,required"`
	// TimeZone is the user's time zone the days were counted in: theirs, or
	// UTC when they set none.
	TimeZone string `json:"time_zone"`
	// TimeZoneSet is whether the user chose TimeZone.
	TimeZoneSet bool `json:"time_zone_set"`
	// Years are the years with any reading activity, newest first.
	Years  []int              `json:"years"`
	Totals ReadingStatsTotals `json:"totals"`
	Pace   ReadingPace        `json:"pace"`
	// Periods are the months of Year, or for all time each year from the
	// first with activity to the last.
	Periods []ReadingStatsPeriod `json:"periods"`
	// Genres, Tags, and Authors count the distinct finished Books under each
	// name. An Unlinked Read-through isn't counted (Totals.UnlinkedFinished
	// says how many); a Book in a library the user can no longer reach is, as
	// Reading History still shows its title and authors.
	// Each lists every name, most Books first, then by name.
	Genres  []ReadingStatsCount     `json:"genres"`
	Tags    []ReadingStatsCount     `json:"tags"`
	Authors []ReadingStatsCount     `json:"authors"`
	Kinds   []ReadingStatsKindCount `json:"kinds"`
	// Ratings counts the finished Books at each current Rating, lowest
	// first, each Book once.
	Ratings []ReadingStatsRatingCount `json:"ratings"`
	// Places is reading and listening time by where it happened, most first.
	// The finished Read-throughs themselves page separately, through
	// ListReadingStatsFinishedQuery.
	Places []ReadingStatsPlace `json:"places"`
}

// ReadingStatsTotals are the summary figures for the range.
//
//nolint:revive // named for the Reading Stats page, as generated TS types are global
type ReadingStatsTotals struct {
	// Finished counts finished Read-throughs, every reread included, and
	// Rereads how many of those were of a Book already finished before.
	Finished int `json:"finished"`
	Rereads  int `json:"rereads"`
	// FinishedBooks is how many distinct Books the breakdowns (Genres, Tags,
	// Authors, Kinds, Ratings) count from: each finished Book once, leaving
	// out Unlinked Read-throughs. Each breakdown row's share is of this.
	FinishedBooks int `json:"finished_books"`
	// UnlinkedFinished counts the finished Unlinked Read-throughs, which have
	// no Book for the breakdowns to describe, so the page can say how many
	// finished books they leave out.
	UnlinkedFinished int `json:"unlinked_finished"`
	DidNotFinish     int `json:"did_not_finish"`
	// ReadingSeconds and ListeningSeconds are Session time, estimated
	// Sessions included.
	ReadingSeconds   int `json:"reading_seconds"`
	ListeningSeconds int `json:"listening_seconds"`
	// WordsRead is how far forward the user read through Reflowable Files
	// with a word count, in words. A skip ahead counts its time at the
	// user's average pace rather than the stretch skipped (see paceNorms).
	WordsRead int `json:"words_read"`
	// AverageRating is the mean current Rating, in stars, of the finished
	// Books the user rated. Null with none.
	AverageRating *float64 `json:"average_rating" tstype:"number | null,required"`
}

// ReadingPace is how fast the user read and listened, over one Reading
// Session, one Read-through, or a range on Reading Stats: for each kind of
// File, what the Sessions that count covered of their Files' lengths over
// the time they took, added up, so long Sessions weigh most. Which Sessions
// count is one rule everywhere (see stats_pace.go). Each kind is null with no
// Session of it that counts.
//
//nolint:revive // named for the reading it measures, as generated TS types are global
type ReadingPace struct {
	// WordsPerMinute is for Reflowable Files with a word count.
	WordsPerMinute *float64 `json:"words_per_minute" tstype:"number | null,required"`
	// ComicPagesPerHour and PDFPagesPerHour are for Page-based Files, each
	// judged on its own, as they read at such different paces.
	ComicPagesPerHour *float64 `json:"comic_pages_per_hour" tstype:"number | null,required"`
	PDFPagesPerHour   *float64 `json:"pdf_pages_per_hour" tstype:"number | null,required"`
	// ListeningSpeed is audiobook time covered per second spent: 1.5 is half
	// again as fast as the recording.
	ListeningSpeed *float64 `json:"listening_speed" tstype:"number | null,required"`
}

// ReadingStatsPeriod is one month, or one year under all time.
//
//nolint:revive // named for the Reading Stats page, as generated TS types are global
type ReadingStatsPeriod struct {
	Year int `json:"year"`
	// Month is 1 to 12, or null when the period is the whole year.
	Month            *int `json:"month" tstype:"number | null,required"`
	Finished         int  `json:"finished"`
	ReadingSeconds   int  `json:"reading_seconds"`
	ListeningSeconds int  `json:"listening_seconds"`
}

// ReadingStatsCount is how many finished Books fall under one name.
//
//nolint:revive // named for the Reading Stats page, as generated TS types are global
type ReadingStatsCount struct {
	Name  string `json:"name"`
	Books int    `json:"books"`
}

// ReadingStatsKindCount is how many distinct finished Books were read as
// one kind. A Book read as two kinds counts under each.
//
//nolint:revive // named for the Reading Stats page, as generated TS types are global
type ReadingStatsKindCount struct {
	Kind  string `json:"kind" tstype:"ReadingStatsKind"`
	Books int    `json:"books"`
}

// ReadingStatsRatingCount is how many finished Books have one Rating.
//
//nolint:revive // named for the Reading Stats page, as generated TS types are global
type ReadingStatsRatingCount struct {
	Rating float64 `json:"rating"` // Stars, in quarter steps from 0.25 to 5
	Books  int     `json:"books"`
}

// ReadingStatsPlace is the time spent reading in one place: the Shisho
// reader, one of the user's Devices, or a Kobo or KOReader that is no longer
// a Device (DeviceName null).
//
//nolint:revive // named for the Reading Stats page, as generated TS types are global
type ReadingStatsPlace struct {
	Source string `json:"source" tstype:"ReadingSource"`
	// DeviceID is the Device's id when DeviceName is set, so the Shisho app
	// knows its own.
	DeviceID         *string `json:"device_id" tstype:"string | null,required"`
	DeviceName       *string `json:"device_name" tstype:"string | null,required"`
	ReadingSeconds   int     `json:"reading_seconds"`
	ListeningSeconds int     `json:"listening_seconds"`
}

// ListReadingStatsFinishedQuery pages through the finished Read-throughs on
// Reading Stats: those that ended in Year, or for all time when it's
// omitted. The other filters narrow it to what one row of a breakdown
// counts, and combine: a Genre, Tag, or author name (in any case), a kind,
// or a current Rating in stars. An Unlinked Read-through has no Book to
// match any of them.
type ListReadingStatsFinishedQuery struct {
	Year   *int     `query:"year" json:"year,omitempty" validate:"omitempty,min=1,max=9999"`
	Genre  *string  `query:"genre" json:"genre,omitempty" validate:"omitempty,max=500"`
	Tag    *string  `query:"tag" json:"tag,omitempty" validate:"omitempty,max=500"`
	Author *string  `query:"author" json:"author,omitempty" validate:"omitempty,max=500"`
	Kind   *string  `query:"kind" json:"kind,omitempty" validate:"omitempty,oneof=ebook comic audiobook unknown" tstype:"ReadingStatsKind"`
	Rating *float64 `query:"rating" json:"rating,omitempty" validate:"omitempty,min=0.25,max=5"`
	Limit  int      `query:"limit" json:"limit,omitempty" default:"50" validate:"min=1,max=100"`
	Offset int      `query:"offset" json:"offset,omitempty" validate:"min=0"`
}

// ListReadingStatsFinishedResponse is a page of the finished Read-throughs
// on Reading Stats, latest first.
type ListReadingStatsFinishedResponse struct {
	Items []ReadingStatsFinishedBook `json:"items"`
	Total int                        `json:"total"`
}

// ReadingStatsFinishedBook is one finished Read-through on Reading Stats.
//
//nolint:revive // named for the Reading Stats page, as generated TS types are global
type ReadingStatsFinishedBook struct {
	ReadThroughEntry `tstype:",extends"`
	// DaysTaken counts begin day to end day inclusively; null without both.
	DaysTaken *int `json:"days_taken" tstype:"number | null,required"`
	// Seconds is the Read-through's Session time; null with no Sessions.
	Seconds *int `json:"seconds" tstype:"number | null,required"`
	// Rating is the Book's current Rating in stars, or an Unlinked
	// Read-through's own; null when unrated.
	Rating *float64 `json:"rating" tstype:"number | null,required"`
}

// ReadingStatsHeatmapQuery picks the heatmap's year, or the last 12 months
// when Year is omitted.
//
//nolint:revive // named for the Reading Stats page, as generated TS types are global
type ReadingStatsHeatmapQuery struct {
	Year *int `query:"year" json:"year,omitempty" validate:"omitempty,min=1,max=9999"`
}

// ReadingStatsHeatmapResponse is the signed-in user's reading for a year,
// a day at a time, for the heatmap on Reading Stats' Calendar
// tab. Days are in the user's time zone, a Session past midnight split
// between both.
//
//nolint:revive // named for the Reading Stats page, as generated TS types are global
type ReadingStatsHeatmapResponse struct {
	// Today is the user's today.
	Today string `json:"today"`
	// From and To are the heatmap's first and last days: the last 12 months
	// up to Today, or the whole year asked for, the current one included.
	From string `json:"from"`
	To   string `json:"to"`
	// FirstDay is the earliest day the user read or began or ended a
	// Read-through, however long ago, which the calendar goes back to. Null
	// with no reading at all.
	FirstDay *string `json:"first_day" tstype:"string | null,required"`
	// Days are the days from From to To with Session time, in order.
	Days []ReadingStatsDay `json:"days"`
}

// ReadingStatsDay is the Session time that fell on one day, in the user's
// time zone, for the Reading Stats heatmap.
//
//nolint:revive // named for the Reading Stats page, as generated TS types are global
type ReadingStatsDay struct {
	Day              string `json:"day"`
	ReadingSeconds   int    `json:"reading_seconds"`
	ListeningSeconds int    `json:"listening_seconds"`
}

// ReadingStatsCalendarQuery picks the month the Reading Stats calendar
// shows.
//
//nolint:revive // named for the Reading Stats page, as generated TS types are global
type ReadingStatsCalendarQuery struct {
	Year  int `query:"year" json:"year" validate:"required,min=1,max=9999"`
	Month int `query:"month" json:"month" validate:"required,min=1,max=12"`
}

// ReadingStatsCalendarResponse is one month of the Reading Stats calendar:
// each day with reading or a finish, and the Books on them. Days are in the
// user's time zone, and a Session that ran past midnight is on both days.
//
//nolint:revive // named for the Reading Stats page, as generated TS types are global
type ReadingStatsCalendarResponse struct {
	Year  int `json:"year"`
	Month int `json:"month"`
	// Books are every Book read or finished in the month, by title.
	Books []ReadingStatsBookRef `json:"books"`
	// Days are the days with anything on them, in order.
	Days []ReadingStatsCalendarDay `json:"days"`
}

// ReadingStatsCalendarDay is one day of the calendar and the Books on it.
//
//nolint:revive // named for the Reading Stats page, as generated TS types are global
type ReadingStatsCalendarDay struct {
	Day   string                        `json:"day"`
	Books []ReadingStatsCalendarDayBook `json:"books"`
}

// ReadingStatsCalendarDayBook is one Book on one calendar day: the Session
// time spent on it that day, and whether a Read-through of it finished that
// day. A Read-through logged by hand finishes with no time.
//
//nolint:revive // named for the Reading Stats page, as generated TS types are global
type ReadingStatsCalendarDayBook struct {
	Key      string `json:"key"`
	Seconds  int    `json:"seconds"`
	Finished bool   `json:"finished"`
}

// ReadingStatsBookRef names a Book on the calendar and in a day's detail.
//
//nolint:revive // named for the Reading Stats page, as generated TS types are global
type ReadingStatsBookRef struct {
	// Key stays the same for a Book in every month, so it can pick the
	// Book's colour: "book-<id>"; for an Unlinked Read-through, which keeps no
	// link to a Book, "read-through-<id>", which a dismissed KOReader copy's
	// Sessions with no Read-through go by too, its first; "copy-<document>"
	// for those of a copy with no Read-through at all; or "session-<id>" for
	// a Session of a deleted Book with no Read-through to name it.
	Key   string `json:"key"`
	Title string `json:"title"`
	// Unlinked is true for an Unlinked Read-through, a dismissed KOReader
	// copy, or a Session of a deleted Book.
	Unlinked bool `json:"unlinked"`
	// Book is the Book when the user can still reach it: null when it's
	// unlinked or sits in a library they no longer have access to.
	Book *ReadingHistoryBook `json:"book" tstype:"ReadingHistoryBook | null,required"`
}

// ReadingStatsDayQuery picks the day whose Sessions Reading Stats lists.
//
//nolint:revive // named for the Reading Stats page, as generated TS types are global
type ReadingStatsDayQuery struct {
	Day string `query:"day" json:"day" validate:"required,date"`
}

// ReadingStatsDayResponse is one day's Reading Sessions, in the user's time
// zone, and the Read-throughs finished that day.
//
//nolint:revive // named for the Reading Stats page, as generated TS types are global
type ReadingStatsDayResponse struct {
	Day string `json:"day"`
	// TimeZone is the IANA zone the day is in: the user's, or UTC when
	// they set none.
	TimeZone string                   `json:"time_zone"`
	Sessions []ReadingStatsDaySession `json:"sessions"`
	Finished []ReadingStatsBookRef    `json:"finished"`
}

// ReadingStatsDaySession is one Reading Session that touched the day, in
// the order they started. StartedAt and EndedAt are the whole Session, which
// may begin the day before or end the day after; Seconds is its time on
// this day.
//
//nolint:revive // named for the Reading Stats page, as generated TS types are global
type ReadingStatsDaySession struct {
	ID   int                 `json:"id"`
	Book ReadingStatsBookRef `json:"book"`
	// StartedAt and EndedAt are placeholders, on the day in the user's zone,
	// when DayOnly says the Session knows only its day (ADR 0039).
	StartedAt       time.Time `json:"started_at"`
	EndedAt         time.Time `json:"ended_at"`
	DayOnly         bool      `json:"day_only"`
	Seconds         int       `json:"seconds"`
	StartPercentage float64   `json:"start_percentage"`
	EndPercentage   float64   `json:"end_percentage"`
	Kind            string    `json:"kind" tstype:"ReadingKind"`
	Source          string    `json:"source" tstype:"ReadingSource"`
	// Measured is false for a Session its source estimated.
	Measured bool `json:"measured"`
	// DeviceID and DeviceName are the user's Device it came from, null for
	// the web reader or a Device since deleted.
	DeviceID   *string `json:"device_id" tstype:"string | null,required"`
	DeviceName *string `json:"device_name" tstype:"string | null,required"`
	// Pace is how fast it went, by its File's kind; null when it doesn't
	// count toward pace.
	Pace *ReadingPace `json:"pace" tstype:"ReadingPace | null,required"`
}
