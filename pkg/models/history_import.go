package models

import (
	"time"

	"github.com/uptrace/bun"
)

// History Import services: where an export came from.
const (
	//tygo:emit export type HistoryImportService = typeof HistoryImportServiceGoodreads | typeof HistoryImportServiceStoryGraph;
	HistoryImportServiceGoodreads  = "goodreads"
	HistoryImportServiceStoryGraph = "storygraph"
)

// History Import statuses: a draft the user is reviewing, or applied.
const (
	HistoryImportStatusDraft   = "draft"
	HistoryImportStatusApplied = "applied"
)

// HistoryImport is one upload of a Goodreads or StoryGraph export. See
// "History Import" in CONTEXT.md. While it's a draft its rows hold the
// export and the user's decisions; once applied it keeps only the service,
// when it was applied, and counts of what it created. A user has at most
// one draft.
type HistoryImport struct {
	bun.BaseModel `bun:"table:history_imports,alias:hi" tstype:"-"`

	ID        int        `bun:",pk,nullzero" json:"id"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	UserID    int        `bun:",nullzero" json:"-"`
	Service   string     `bun:",nullzero" json:"service" tstype:"HistoryImportService"`
	Status    string     `bun:",nullzero" json:"-"`
	AppliedAt *time.Time `json:"applied_at" tstype:"string | null,required"`
	// ReadThroughsCreated counts the Read-throughs applying made, on Books
	// or unlinked, and UnlinkedCreated those of them that are unlinked.
	ReadThroughsCreated int `bun:",notnull" json:"read_throughs_created"`
	UnlinkedCreated     int `bun:",notnull" json:"unlinked_created"`
	// ReadThroughsUpdated counts existing Read-throughs whose days applying
	// filled in or replaced, and ReadThroughsLinked earlier Unlinked
	// Read-throughs it linked to the Book their row was linked to.
	ReadThroughsUpdated int `bun:",notnull" json:"read_throughs_updated"`
	ReadThroughsLinked  int `bun:",notnull" json:"read_throughs_linked"`
	RatingsSet          int `bun:",notnull" json:"ratings_set"`
	RowsSkipped         int `bun:",notnull" json:"rows_skipped"`
	// ToReadAdded counts the Books applying put on To Read, ListsCreated
	// the Lists it made from shelves, and ListEntriesAdded the Books it
	// added to Lists, new or the user's own.
	ToReadAdded      int `bun:",notnull" json:"to_read_added"`
	ListsCreated     int `bun:",notnull" json:"lists_created"`
	ListEntriesAdded int `bun:",notnull" json:"list_entries_added"`
	// ExcludedShelves are the shelves the user unticked in the draft,
	// lowercased, which applying leaves out.
	ExcludedShelves []string `bun:",type:json,notnull" json:"-"`
}

// History Import To Read plans: what applying a row on the export's To Read
// does with To Read. Only add adds the Book; the rest say why it doesn't.
const (
	//tygo:emit export type HistoryImportToRead = typeof HistoryImportToReadAdd | typeof HistoryImportToReadQueued | typeof HistoryImportToReadRead | typeof HistoryImportToReadUnderway | typeof HistoryImportToReadReference | typeof HistoryImportToReadUnlinked;
	HistoryImportToReadAdd = "add"
	// HistoryImportToReadQueued is a Book on To Read already, which keeps
	// its place.
	HistoryImportToReadQueued = "queued"
	// HistoryImportToReadRead is a Book with a Read-through, or one the row
	// brings, so the import doesn't plan a reread.
	HistoryImportToReadRead      = "read"
	HistoryImportToReadUnderway  = "underway"
	HistoryImportToReadReference = "reference"
	// HistoryImportToReadUnlinked is a row staying unlinked: To Read needs
	// a Book.
	HistoryImportToReadUnlinked = "unlinked"
)

// History Import row groups: how sure the match is, which the review page
// lists them by.
const (
	//tygo:emit export type HistoryImportGroup = typeof HistoryImportGroupNeedsChoice | typeof HistoryImportGroupSuggested | typeof HistoryImportGroupConfident | typeof HistoryImportGroupUnlinked;
	HistoryImportGroupNeedsChoice = "needs_choice"
	HistoryImportGroupSuggested   = "suggested"
	HistoryImportGroupConfident   = "confident"
	HistoryImportGroupUnlinked    = "unlinked"
)

// History Import row targets: where a row's history goes. A row with none
// yet needs the user to choose.
const (
	//tygo:emit export type HistoryImportTarget = typeof HistoryImportTargetBook | typeof HistoryImportTargetUnlinked | typeof HistoryImportTargetSkip;
	HistoryImportTargetBook     = "book"
	HistoryImportTargetUnlinked = "unlinked"
	HistoryImportTargetSkip     = "skip"
)

// History Import duplicate choices: what a pass the row brings does with a
// pass the Book has of the same outcome whose days don't overlap.
const (
	//tygo:emit export type HistoryImportDuplicate = typeof HistoryImportDuplicateSeparate | typeof HistoryImportDuplicateSameBookDays | typeof HistoryImportDuplicateSameImportedDays;
	HistoryImportDuplicateSeparate         = "separate"
	HistoryImportDuplicateSameBookDays     = "same_book_days"
	HistoryImportDuplicateSameImportedDays = "same_imported_days"
)

// History Import combine kinds: what a row's pass, or several rows'
// passes, did to a Read-through the user has.
const (
	//tygo:emit export type HistoryImportCombineKind = typeof HistoryImportCombineImported | typeof HistoryImportCombineFilled | typeof HistoryImportCombineKept | typeof HistoryImportCombineMatched;
	// HistoryImportCombineImported is a Read-through that takes the
	// export's days where the two differ.
	HistoryImportCombineImported = "imported"
	// HistoryImportCombineFilled is a Read-through that takes days it
	// didn't know from the export, keeping its own where they differ.
	HistoryImportCombineFilled = "filled"
	// HistoryImportCombineKept is a Read-through whose days differ from the
	// export's and stay as they are.
	HistoryImportCombineKept = "kept"
	// HistoryImportCombineMatched is a Read-through the export agrees with,
	// which stays as it is.
	HistoryImportCombineMatched = "matched"
)

// HistoryImportRow is one book of a draft History Import: what the export
// said of it, the Books it matched, and the user's decisions so far.
type HistoryImportRow struct {
	bun.BaseModel `bun:"table:history_import_rows,alias:hir" tstype:"-"`

	ID              int                  `bun:",pk,nullzero" json:"id"`
	HistoryImportID int                  `bun:",nullzero" json:"-"`
	Position        int                  `bun:",notnull" json:"position"`
	Data            HistoryImportRowData `bun:",type:json,notnull" json:"-"`
	Group           string               `bun:"match_group,nullzero" json:"-"`
	// CandidateBookIDs are the Books the row matched, after the format
	// narrowed them, in the order they're offered.
	CandidateBookIDs []int `bun:"candidate_book_ids,type:json,notnull" json:"-"`
	// Target is where the row goes, nil until it's chosen or proposed.
	Target *string `json:"-"`
	// TargetBookID is the Book a row whose Target is book goes to, and the
	// one a row skipped from a Book was going to, which undoing the skip
	// puts it back on.
	TargetBookID *int `json:"-"`
	// TargetReadThroughID is an Unlinked Read-through whose identity an
	// unlinked row joins, nil for the row's own identity.
	TargetReadThroughID *int `json:"-"`
	// JoinsUnlinked is whether the row was pointed at an Unlinked
	// Read-through, which stays true when deleting that Read-through clears
	// TargetReadThroughID, so the row waits for a new choice.
	JoinsUnlinked bool `bun:",notnull" json:"-"`
	Confirmed     bool `bun:",notnull" json:"-"`
	// PassChoices are the choices for each of the row's passes, by its
	// place in Data.Passes. A pass past the end has the defaults.
	PassChoices []HistoryImportRowPassChoice `bun:",type:json,notnull" json:"-"`
	Reference   *string                      `json:"-"`
}

// HistoryImportRowPassChoice is what the user chose for one pass of a row:
// whose days it keeps where they conflict with a Read-through Shisho has
// (a reading.KeepDays), and whether it's the same pass as a possible
// duplicate (a HistoryImportDuplicate). About names the pass the choice
// was made about, another row's or a Read-through's the user has, so one
// whose pass pairs with another since is set aside. A choice made before
// choices named theirs has none, and holds.
type HistoryImportRowPassChoice struct {
	KeepDays  string `json:"keep_days" tstype:"KeepDays"`
	Duplicate string `json:"duplicate" tstype:"HistoryImportDuplicate"`
	About     string `json:"about,omitempty"`
}

// HistoryImportRowData is one book of an export as Shisho reads it,
// whichever service it came from.
type HistoryImportRowData struct {
	Title       string                  `json:"title"`
	Authors     []string                `json:"authors"`
	Identifiers []ReadThroughIdentifier `json:"identifiers"`
	// Format is what the export says the book was read as: audio, ebook,
	// print, or empty when it doesn't say.
	Format string `json:"format" tstype:"HistoryImportFormat"`
	// Status is the export's shelf or status, as a Reading Status, or empty
	// for one Shisho has no counterpart for.
	Status string `json:"status"`
	// Passes are the Read-throughs the row stands for, earliest first.
	Passes    []HistoryImportPass `json:"passes"`
	ReadCount int                 `json:"read_count"`
	// RatingUnits is the Rating in quarter stars, nil when unrated.
	RatingUnits *int `json:"rating_units" tstype:"number | null,required"`
	// Shelves and ToReadOrder are the custom shelves or tags, and the place
	// on the export's to-read shelf, for To Read and Lists.
	Shelves     []string `json:"shelves"`
	ToReadOrder *int     `json:"to_read_order" tstype:"number | null,required"`
}

// History Import formats: what the export says a book was read as.
const (
	//tygo:emit export type HistoryImportFormat = typeof HistoryImportFormatAudio | typeof HistoryImportFormatEbook | typeof HistoryImportFormatPrint | "";
	HistoryImportFormatAudio = "audio"
	HistoryImportFormatEbook = "ebook"
	HistoryImportFormatPrint = "print"
)

// HistoryImportPass is one Read-through an export row stands for.
type HistoryImportPass struct {
	Outcome  string  `json:"outcome" tstype:"ReadThroughOutcome"`
	BeginDay *string `json:"begin_day" tstype:"string | null,required"`
	EndDay   *string `json:"end_day" tstype:"string | null,required"`
	Paused   bool    `json:"paused"`
}
