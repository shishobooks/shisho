package models

import (
	"time"

	"github.com/uptrace/bun"
)

// Reading Statuses. A status is derived from a user's Read-throughs, To
// Read membership, and Reference mark on every read and never stored (ADRs
// 0013 and 0028); see reading.StatusExpr for the order.
const (
	//tygo:emit export type ReadingStatus = typeof ReadingStatusCurrentlyReading | typeof ReadingStatusPaused | typeof ReadingStatusToRead | typeof ReadingStatusRead | typeof ReadingStatusDidNotFinish | typeof ReadingStatusReference;
	ReadingStatusCurrentlyReading = "currently_reading"
	ReadingStatusPaused           = "paused"
	ReadingStatusToRead           = "to_read"
	ReadingStatusRead             = "read"
	ReadingStatusDidNotFinish     = "did_not_finish"
	ReadingStatusReference        = "reference"
)

// ReadingStatusFilterNone filters book listings to Books with no Reading
// Status. It's a filter value only; no Book has it as its status.
const (
	//tygo:emit export type ReadingStatusFilter = ReadingStatus | typeof ReadingStatusFilterNone;
	ReadingStatusFilterNone = "none"
)

// Read-through outcomes.
const (
	//tygo:emit export type ReadThroughOutcome = typeof ReadThroughOutcomeUnderway | typeof ReadThroughOutcomeFinished | typeof ReadThroughOutcomeAbandoned;
	ReadThroughOutcomeUnderway  = "underway"
	ReadThroughOutcomeFinished  = "finished"
	ReadThroughOutcomeAbandoned = "abandoned"
)

// ReadThrough is one pass a user makes through a Book. See "Read-through" in
// CONTEXT.md. BeginDay and EndDay are calendar days (YYYY-MM-DD), each
// optional. Paused means something only while the outcome is underway.
//
// A Read-through outlives its Book (ADR 0015): deleting the Book clears
// BookID and leaves BookTitle, BookAuthors, and BookIdentifiers, copied as
// the Book was then. A Read-through with no Book is an Unlinked
// Read-through (ADR 0034), which nothing that reads a Book's Read-throughs
// sees until the user links it to one.
type ReadThrough struct {
	bun.BaseModel `bun:"table:read_throughs,alias:rt" tstype:"-"`

	ID        int       `bun:",pk,nullzero" json:"id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	UserID    int       `bun:",nullzero" json:"-"`
	BookID    *int      `json:"book_id" tstype:"number | null,required"`
	// BookTitle, BookAuthors, and BookIdentifiers are the title, author
	// names, and File identifiers of the Book it was unlinked from, or that it
	// came with, null while it has a Book.
	BookTitle       *string                 `json:"book_title" tstype:"string | null,required"`
	BookAuthors     []string                `bun:",type:json,nullzero" json:"book_authors" tstype:"string[] | null,required"`
	BookIdentifiers []ReadThroughIdentifier `bun:",type:json,nullzero" json:"book_identifiers" tstype:"ReadThroughIdentifier[] | null,required"`
	// Rating is an Unlinked Read-through's Rating, in quarter stars from 1 to
	// 20, which linking it gives the Book when the Book has none. Null while
	// it has a Book.
	Rating   *int    `json:"rating_units" tstype:"number | null,required"`
	BeginDay *string `json:"begin_day"`
	EndDay   *string `json:"end_day"`
	Outcome  string  `bun:",nullzero" json:"outcome" tstype:"ReadThroughOutcome"`
	Paused   bool    `bun:",notnull" json:"paused"`
	// LeftToReadPosition is the To Read position the Book left when this
	// Read-through started, which deleting it while underway restores.
	LeftToReadPosition *int `json:"-"`
	// HistoryOnly is a finish or abandon the Shisho app made offline before
	// a later Reference choice (ADR 0028): it shows in Reading History and
	// counts as ended, but never takes Reading Sessions.
	HistoryOnly bool `bun:",notnull" json:"-"`
	// KOReaderDocument is the document hash of the KOReader copy whose
	// reading this Unlinked Read-through holds, a copy the user dismissed
	// (ADR 0034): what KOReader sends for the copy later lands on it, and
	// linking the copy to a File links it. Nil for any other, and once it
	// has a Book.
	KOReaderDocument *string `bun:"koreader_document" json:"-"`
	// OutlivesCopy is a KOReader copy's Read-through that also holds a pass
	// from somewhere else, such as a History Import, so deleting the copy's
	// reading history unties it from the copy rather than deleting it.
	OutlivesCopy bool `bun:",notnull" json:"-"`
	// BeganAt and StateChangedAt are when the pass began, and when it last
	// paused, resumed, or ended, by when that happened, which orders the
	// Shisho app's late changes (ADR 0024); nil is CreatedAt and UpdatedAt.
	// UpdatedAt stays when the server changed it, which device sync finds
	// changes by.
	BeganAt        *time.Time `json:"-"`
	StateChangedAt *time.Time `json:"-"`
	// KnownAs are the identities the user matched to it by hand, besides
	// its Book's or the copy it keeps: an import row they chose its Book
	// for, or an Unlinked Read-through they linked to it or pointed a row
	// at. A later History Import of the same book finds it by them.
	KnownAs []ReadThroughIdentity `bun:",type:json,nullzero" json:"-"`
	// MergedPasses are passes the user said are this one but whose days it
	// didn't keep, which a later History Import pairs with it rather than
	// adding again.
	MergedPasses []ReadThroughPass `bun:",type:json,nullzero" json:"-"`
}

// ReadThroughIdentity is what a record said about which book it's of, as
// a Read-through keeps it in KnownAs.
type ReadThroughIdentity struct {
	Title       string                  `json:"title"`
	Authors     []string                `json:"authors"`
	Identifiers []ReadThroughIdentifier `json:"identifiers"`
	// Format is the import row's format (a HistoryImportFormat), empty for
	// one that has none and for a KOReader copy's identity.
	Format string `json:"format,omitempty"`
}

// ReadThroughPass is a pass a Read-through keeps in MergedPasses.
type ReadThroughPass struct {
	Outcome  string  `json:"outcome"`
	BeginDay *string `json:"begin_day"`
	EndDay   *string `json:"end_day"`
}

// ReadThroughIdentifier is one identifier an Unlinked Read-through keeps,
// such as an ISBN of a File of the Book it was unlinked from.
type ReadThroughIdentifier struct {
	Type  string `json:"type" tstype:"IdentifierType"`
	Value string `json:"value"`
}

// RejectedSuggestion is a Book a user said "Not this Book" to for an
// Unlinked Read-through. It keeps the Read-through's identity, its title,
// authors, and identifiers, so it holds for every Read-through of that
// identity rather than only the one it was said on.
type RejectedSuggestion struct {
	bun.BaseModel `bun:"table:rejected_suggestions,alias:rjs" tstype:"-"`

	ID          int                     `bun:",pk,nullzero" json:"id"`
	CreatedAt   time.Time               `bun:",nullzero,notnull,default:current_timestamp" json:"created_at"`
	UserID      int                     `bun:",nullzero" json:"user_id"`
	BookID      int                     `bun:",nullzero" json:"book_id"`
	Title       string                  `bun:",notnull" json:"title"`
	Authors     []string                `bun:",type:json,notnull" json:"authors"`
	Identifiers []ReadThroughIdentifier `bun:",type:json,notnull" json:"identifiers"`
}

// Began is when rt began, by when it happened.
func (rt *ReadThrough) Began() time.Time {
	if rt.BeganAt != nil {
		return *rt.BeganAt
	}
	return rt.CreatedAt
}

// StateChanged is when rt last paused, resumed, or ended, by when it
// happened.
func (rt *ReadThrough) StateChanged() time.Time {
	if rt.StateChangedAt != nil {
		return *rt.StateChangedAt
	}
	return rt.UpdatedAt
}

// Page flows: how the Page-based reader lays out a Book's pages, one at a
// time or as one continuous scroll.
const (
	//tygo:emit export type PageFlow = typeof PageFlowPaginated | typeof PageFlowScrolled;
	PageFlowPaginated = "paginated"
	PageFlowScrolled  = "scrolled"
)

// UserBook is one user's record for one Book of what doesn't belong to a
// Read-through: the Rating, in quarter stars from 1 to 20, the position on
// To Read, and the Page flow the user chose for reading it. Nil means
// unrated, not on To Read, and no flow chosen.
type UserBook struct {
	bun.BaseModel `bun:"table:user_books,alias:ub" tstype:"-"`

	UserID    int       `bun:",pk" json:"-"`
	BookID    int       `bun:",pk" json:"book_id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Rating    *int      `json:"rating_units"`
	// RatingUpdatedAt is when Rating last changed, set or cleared.
	RatingUpdatedAt *time.Time `json:"-"`
	ToReadPosition  *int       `json:"to_read_position"`
	PageFlow        *string    `json:"page_flow" tstype:"PageFlow | null"`
	// PageFlowUpdatedAt is when PageFlow last changed, set or cleared.
	PageFlowUpdatedAt *time.Time `json:"-"`
	// Reference is the user's choice to dip into the Book rather than read
	// it through (ADR 0028). It never holds alongside a Read-through underway
	// or a place on To Read.
	Reference bool `bun:",notnull" json:"-"`
	// StatusChosenAt is the user's latest explicit status choice for the
	// Book, of any kind, made whether or not it was Reference then: marking
	// or removing Reference, starting, Mark as read, Mark as Did Not Finish,
	// or Add to To Read. Nil when they've made none since it was recorded.
	StatusChosenAt *time.Time `json:"-"`
	// ToReadChangedAt is when the Book last joined, left, or moved on To
	// Read, which orders the Shisho app's late To Read changes: the latest
	// change of each Book wins (ADR 0024).
	ToReadChangedAt *time.Time `json:"-"`
}

// Reading sources: what reported a Reading Position update or a Reading
// Session.
const (
	//tygo:emit export type ReadingSource = typeof ReadingSourceWebReader | typeof ReadingSourceKOReader | typeof ReadingSourceKobo | typeof ReadingSourceShishoApp | typeof ReadingSourceAudible | typeof ReadingSourceCrossPoint | typeof ReadingSourceCrossInk;
	ReadingSourceWebReader = "web_reader"
	ReadingSourceKOReader  = "koreader"
	ReadingSourceKobo      = "kobo"
	// ReadingSourceShishoApp is the Shisho app, through its journal (ADR 0024).
	ReadingSourceShishoApp = "shisho_app"
	// ReadingSourceAudible is listening a History Import brought from
	// Audible's export, whose Sessions know only their day (ADR 0039).
	ReadingSourceAudible = "audible"
	// ReadingSourceCrossPoint and ReadingSourceCrossInk are a CrossPoint or
	// CrossInk Device's Sessions. Their positions arrive through KOReader's
	// sync as KOReader's locators, so they keep ReadingSourceKOReader, which
	// says how to translate them.
	ReadingSourceCrossPoint = "crosspoint"
	ReadingSourceCrossInk   = "crossink"
)

// ReadingLocator is where in a File a reader is, in exactly one form: an
// EPUB CFI from the web ebook reader, a KOReader XPointer, a 0-based page
// for comics and PDFs, seconds into an audiobook, or a Kobo span, stored as
// the chapter's path in the KePub and the span's id ("OEBPS/ch1.xhtml#kobo.4.1",
// reflowable.KoboSpan). Each source writes the form it reads.
type ReadingLocator struct {
	CFI      *string  `bun:"cfi" json:"cfi"`
	XPointer *string  `bun:"xpointer" json:"xpointer"`
	Page     *int     `json:"page"`
	Seconds  *float64 `json:"seconds"`
	KoboSpan *string  `json:"kobo_span"`
}

// IsZero reports whether l holds no position at all.
func (l ReadingLocator) IsZero() bool {
	return l.CFI == nil && l.XPointer == nil && l.Page == nil && l.Seconds == nil && l.KoboSpan == nil
}

// Equal reports whether l and o are the same position in the same form.
func (l ReadingLocator) Equal(o ReadingLocator) bool {
	return equalPtr(l.CFI, o.CFI) && equalPtr(l.XPointer, o.XPointer) && equalPtr(l.Page, o.Page) &&
		equalPtr(l.Seconds, o.Seconds) && equalPtr(l.KoboSpan, o.KoboSpan)
}

func equalPtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// ReadingPosition is one user's place in one File: the latest update by
// the instant it happened (OccurredAt), whichever source sent it.
// Percentage is how far through the File that is, from 0 to 1. See
// "Reading Position" in CONTEXT.md.
type ReadingPosition struct {
	bun.BaseModel `bun:"table:reading_positions,alias:rp" tstype:"-"`

	UserID         int       `bun:",pk" json:"-"`
	FileID         int       `bun:",pk" json:"file_id"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
	ReadingLocator `tstype:",extends"`
	// LocatorFileType is the File Type of the copy the locator points into,
	// when it isn't the File's own, such as the KePub a KOReader holds of an
	// EPUB: span markup gives a KePub's XPointers different paths.
	LocatorFileType *string `json:"-"`
	Percentage      float64 `bun:",notnull" json:"percentage"`
	// ChapterPercentage is how far through its chapter the position is, from
	// 0 to 1, when the source said: a Kobo does, which places its span when
	// the span itself can't be found.
	ChapterPercentage *float64 `json:"-"`
	Source            string   `bun:",nullzero" json:"source" tstype:"ReadingSource"`
	// SourceDeviceID is the Device that reported the position, when a Device
	// did and still exists.
	SourceDeviceID *string `json:"-"`
	// ReportedDevice and ReportedDeviceID are how the source named itself,
	// when it did. KOReader gets them back with its own position, and
	// ignores a position carrying them.
	ReportedDevice   *string   `json:"-"`
	ReportedDeviceID *string   `json:"-"`
	OccurredAt       time.Time `json:"occurred_at"`
}

// ReadingPositionUpdate is one accepted update in the append-only log. It
// belongs to the Read-through underway when it arrived, or the one it
// finished (AutoFinished), and outlives its File with FileID cleared.
type ReadingPositionUpdate struct {
	bun.BaseModel `bun:"table:reading_position_updates,alias:rpu" tstype:"-"`

	ID             int       `bun:",pk,nullzero" json:"id"`
	CreatedAt      time.Time `json:"created_at"`
	UserID         int       `bun:",nullzero" json:"-"`
	FileID         *int      `json:"file_id"`
	ReadThroughID  *int      `json:"read_through_id"`
	ReadingLocator `tstype:",extends"`
	Percentage     float64   `bun:",notnull" json:"percentage"`
	Source         string    `bun:",nullzero" json:"source" tstype:"ReadingSource"`
	SourceDeviceID *string   `json:"-"`
	OccurredAt     time.Time `json:"occurred_at"`
	AtEnd          bool      `bun:",notnull" json:"at_end"`
	AutoFinished   bool      `bun:",notnull" json:"auto_finished"`
	// Opened marks a place a link opened, which isn't reading.
	Opened bool `bun:",notnull" json:"opened"`
}

// Reading kinds: whether a Reading Session was reading or listening, by the
// File it was in. An audiobook is listening; everything else is reading.
const (
	//tygo:emit export type ReadingKind = typeof ReadingKindReading | typeof ReadingKindListening;
	ReadingKindReading   = "reading"
	ReadingKindListening = "listening"
)

// ReadingKindForFileType is the kind of reading done in a File of fileType.
func ReadingKindForFileType(fileType string) string {
	if IsAudiobookFileType(fileType) {
		return ReadingKindListening
	}
	return ReadingKindReading
}

// ReadingSession is one stretch of reading or listening to a File. See
// "Reading Session" in CONTEXT.md. Measured is false for a session a source
// estimated rather than timed.
type ReadingSession struct {
	bun.BaseModel `bun:"table:reading_sessions,alias:rs" tstype:"-"`

	ID              int       `bun:",pk,nullzero" json:"id"`
	CreatedAt       time.Time `json:"created_at"`
	UserID          int       `bun:",nullzero" json:"-"`
	FileID          *int      `json:"file_id"`
	ReadThroughID   *int      `json:"read_through_id"`
	Source          string    `bun:",nullzero" json:"source" tstype:"ReadingSource"`
	StartedAt       time.Time `json:"started_at"`
	EndedAt         time.Time `json:"ended_at"`
	StartPercentage float64   `bun:",notnull" json:"start_percentage"`
	EndPercentage   float64   `bun:",notnull" json:"end_percentage"`
	Measured        bool      `bun:",notnull" json:"measured"`
	// Kind is whether this was reading or listening, recorded when the
	// Session is written so it survives its File.
	Kind string `bun:",nullzero" json:"kind" tstype:"ReadingKind"`
	// Duration is the seconds spent, which is the span from StartedAt to
	// EndedAt unless the source counted less, as readers that cap the time on
	// one page do.
	Duration int `bun:",notnull" json:"duration"`
	// SourceDeviceID is the Device that reported the Session, when a Device
	// did and still exists. A browser isn't a Device.
	SourceDeviceID *string `json:"-"`
	// KOReaderDocument is the document hash of the KOReader copy the user
	// dismissed that this Session, with no File, was read in (ADR 0034), so
	// later reading in the copy extends it and linking the copy gives it the
	// File. Nil for any other, and once it has a File or its Read-through a
	// Book.
	KOReaderDocument *string `bun:"koreader_document" json:"-"`
	// Day is the calendar day (YYYY-MM-DD) of a Session that knows only its
	// day, nil for one whose times are real (ADR 0039). It's the record:
	// anything that works out which day the Session fell on uses it, and its
	// StartedAt and EndedAt are placeholders, laid out on the day in UTC
	// (reading.LayOutDays) and moved into the user's zone when sent.
	Day *string `bun:"session_day" json:"-"`
	// ImportKey names the stretch of listening a History Import made this
	// Session of, so importing it again skips it. Nil for any other.
	ImportKey *string `json:"-"`
}
