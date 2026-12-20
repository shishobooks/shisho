package historyimport

import (
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
)

// HistoryImportResponse is the user's draft History Import: every row of
// the export with where it goes and what applying it would do.
//
//nolint:revive // named for History Import, as generated TS types are global
type HistoryImportResponse struct {
	models.HistoryImport `tstype:",extends"`
	Rows                 []HistoryImportRowResponse `json:"rows"`
	// Undecided is how many rows are neither confirmed nor skipped, which
	// Apply waits on.
	Undecided int `json:"undecided"`
	// Shelves are the export's custom shelves or tags, in the order they
	// first appear, each of which can become a List.
	Shelves []HistoryImportShelf `json:"shelves"`
	// Cards are the review's cards, in the order of their first rows: the
	// rows going to one place, a Book or the Unlinked Read-throughs of one
	// identity, with what applying them does there together.
	Cards []HistoryImportCard `json:"cards"`
}

// HistoryImportCard is the rows of a draft going to one place: a Book, or
// the Unlinked Read-throughs of one identity. A row skipped from a Book
// stays on its card. A row with nowhere to go yet has a card of its own.
//
//nolint:revive // named for History Import, as generated TS types are global
type HistoryImportCard struct {
	// ID is the card's first row's, which a bulk change names it by.
	ID int `json:"id"`
	// Section is the group the review lists the card in: its least sure
	// row's, whose Confirm all and Skip all take in the whole card.
	Section string `json:"section" tstype:"HistoryImportGroup"`
	// RowIDs are the card's rows, in the export's order.
	RowIDs []int `json:"row_ids"`
	// BookID is the Book the card's rows go to, null when none does. A bulk
	// change to the card names it, so one made after a row moved is refused.
	BookID *int `json:"book_id" tstype:"number | null,required"`
	// Rating is the user's Rating of the card's Book now, in quarter stars,
	// null when unrated or the card has no Book.
	Rating *int `json:"rating" tstype:"number | null,required"`
	// Outcome is what applying the card's rows does, null when none goes
	// anywhere.
	Outcome *HistoryImportOutcome `json:"outcome" tstype:"HistoryImportOutcome | null,required"`
	// Parts is whether the card's Audible titles combine as parts of one
	// book, null unless several go to its Book.
	Parts *HistoryImportCardParts `json:"parts" tstype:"HistoryImportCardParts | null,required"`
}

// HistoryImportCardParts is several Audible titles going to one Book, which
// combine into one Read-through by default when their titles say which
// part of a book each is, and stay separate otherwise.
//
//nolint:revive // named for History Import, as generated TS types are global
type HistoryImportCardParts struct {
	Combined bool `json:"combined"`
	// Numbered is whether every title says which part it is.
	Numbered bool `json:"numbered"`
	// RowID is the row that leads the titles, the earliest part, whose
	// outcome choices are for the combined passes.
	RowID int `json:"row_id"`
	// Passes are the combined passes, each finished only when every part
	// is, empty unless Combined.
	Passes []HistoryImportListeningPass `json:"passes"`
}

// HistoryImportOutcome is what applying a card's rows does to the Book, or
// to the Unlinked Read-throughs of the identity, once every one of them is
// in.
//
//nolint:revive // named for History Import, as generated TS types are global
type HistoryImportOutcome struct {
	// Created are the new Read-throughs, with their days once every row is
	// in, each with the rows whose passes it holds.
	Created []HistoryImportOutcomePass `json:"created"`
	// Combined are the Read-throughs the user has that rows' passes
	// combine with.
	Combined []HistoryImportOutcomeCombined `json:"combined"`
	// Linked are the user's Unlinked Read-throughs that link to the Book.
	Linked []models.HistoryImportPass `json:"linked" tstype:"HistoryImportPass[]"`
	// Apart are the user's ended Read-throughs with no days that nothing
	// pairs with, beside the ones the rows add: what may look like one of
	// them stays a Read-through of its own.
	Apart []models.HistoryImportPass `json:"apart" tstype:"HistoryImportPass[]"`
	// Joins is how many Unlinked Read-throughs the identity has already.
	Joins int `json:"joins"`
	// RatingBefore and RatingAfter are the Rating, in quarter stars, now
	// and once applied. RatingRowID is the row whose Rating it takes, null
	// when it keeps its own or takes a linked Read-through's.
	RatingBefore *int `json:"rating_before" tstype:"number | null,required"`
	RatingAfter  *int `json:"rating_after" tstype:"number | null,required"`
	RatingRowID  *int `json:"rating_row_id" tstype:"number | null,required"`
	// StatusBefore and StatusAfter are the Book's Reading Status now and
	// once every row is in, null for none and for Unlinked Read-throughs.
	StatusBefore *string `json:"status_before" tstype:"ReadingStatus | null,required"`
	StatusAfter  *string `json:"status_after" tstype:"ReadingStatus | null,required"`
}

// HistoryImportOutcomePass is a Read-through applying a card creates.
//
//nolint:revive // named for History Import, as generated TS types are global
type HistoryImportOutcomePass struct {
	Pass   models.HistoryImportPass `json:"pass" tstype:"HistoryImportPass"`
	RowIDs []int                    `json:"row_ids"`
}

// HistoryImportOutcomeCombined is a Read-through the user has that a
// card's rows combine with: its days before and after, and what the
// combine did (a models.HistoryImportCombineKind).
//
//nolint:revive // named for History Import, as generated TS types are global
type HistoryImportOutcomeCombined struct {
	Before models.HistoryImportPass `json:"before" tstype:"HistoryImportPass"`
	After  models.HistoryImportPass `json:"after" tstype:"HistoryImportPass"`
	RowIDs []int                    `json:"row_ids"`
	Kind   string                   `json:"kind" tstype:"HistoryImportCombineKind"`
	// Conflict is whether a day both knew differed, which Shisho's days
	// won.
	Conflict bool `json:"conflict"`
}

// HistoryImportShelf is one of an export's custom shelves or tags, which
// applying turns into a List of the Books its rows go to, or adds to the
// user's List of the same name.
//
//nolint:revive // named for History Import, as generated TS types are global
type HistoryImportShelf struct {
	Name string `json:"name"`
	// Included is whether applying brings the shelf in; the user can untick
	// it.
	Included bool `json:"included"`
	// Rows is how many rows of the export are on the shelf, and Books how
	// many Books applying adds to its List now: those its rows go to that
	// aren't on the List yet. A row staying unlinked or skipped adds none.
	Rows  int `json:"rows"`
	Books int `json:"books"`
	// List is the user's List the shelf adds to, matched by name ignoring
	// case, null when applying creates one.
	List *HistoryImportShelfList `json:"list" tstype:"HistoryImportShelfList | null,required"`
}

// HistoryImportShelfList is the user's List a shelf adds to.
//
//nolint:revive // named for History Import, as generated TS types are global
type HistoryImportShelfList struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// UpdateHistoryImportShelfPayload ticks or unticks one of the draft's
// shelves, by name, ignoring case.
//
//nolint:revive // named for History Import, as generated TS types are global
type UpdateHistoryImportShelfPayload struct {
	// ID is the draft the user reviewed, so a page left open on a draft
	// discarded since can't change another.
	ID       int    `json:"id" validate:"required"`
	Name     string `json:"name" validate:"required"`
	Included bool   `json:"included"`
	Today    string `json:"today" validate:"required"`
}

// HistoryImportRowResponse is one row of a draft History Import.
//
//nolint:revive // named for History Import, as generated TS types are global
type HistoryImportRowResponse struct {
	ID       int                         `json:"id"`
	Position int                         `json:"position"`
	Data     models.HistoryImportRowData `json:"data" tstype:"HistoryImportRowData"`
	Group    string                      `json:"group" tstype:"HistoryImportGroup"`
	// Candidates are the Books the row matched, after its format narrowed
	// them, which the review offers first.
	Candidates []*reading.ReadThroughSuggestion `json:"candidates" tstype:"ReadThroughSuggestion[]"`
	// Target is where the row goes, null until it's proposed or chosen.
	Target *string `json:"target" tstype:"HistoryImportTarget | null,required"`
	// Book is the Book a row whose target is book goes to.
	Book *reading.ReadThroughSuggestion `json:"book" tstype:"ReadThroughSuggestion | null,required"`
	// Unlinked is the Unlinked Read-through whose identity an unlinked row
	// was pointed at, null for the row's own identity.
	Unlinked *HistoryImportUnlinked `json:"unlinked" tstype:"HistoryImportUnlinked | null,required"`
	// Confirmed is whether the row is confirmed and still ready: one whose
	// Book has since gone, or that now needs a Reference choice, isn't.
	Confirmed bool `json:"confirmed"`
	// Ready is whether the row can be confirmed now: it has somewhere to
	// go, and needs no choice the user hasn't made.
	Ready bool `json:"ready"`
	// PassChoices are the choices for each of the row's passes, by its
	// place in data.passes.
	PassChoices []models.HistoryImportRowPassChoice `json:"pass_choices" tstype:"HistoryImportRowPassChoice[]"`
	Reference   *string                             `json:"reference" tstype:"ReferenceChoice | null,required"`
	// ToReadPlace is the row's place on the export's To Read, from 1, in
	// the order applying adds the Books to the user's To Read; null for a
	// row not on it.
	ToReadPlace *int `json:"to_read_place" tstype:"number | null,required"`
	// Plan is what applying the row would do now, null for a row that's
	// skipped or has no target.
	Plan *HistoryImportRowPlan `json:"plan" tstype:"HistoryImportRowPlan | null,required"`
	// Listening is what an Audible row's listening comes to, null for other
	// services.
	Listening *HistoryImportRowListening `json:"listening" tstype:"HistoryImportRowListening | null,required"`
	// LeftOut is an Audible title with too little listening to count,
	// which the review lists apart and applying leaves out.
	LeftOut bool `json:"left_out"`
}

// HistoryImportRowListening is an Audible title's listening: its days and
// time, how many stretches of listening it has, and how many of them the
// user has no Reading Session of yet, which applying adds.
//
//nolint:revive // named for History Import, as generated TS types are global
type HistoryImportRowListening struct {
	FirstDay    string `json:"first_day"`
	LastDay     string `json:"last_day"`
	Seconds     int    `json:"seconds"`
	Sessions    int    `json:"sessions"`
	NewSessions int    `json:"new_sessions"`
	// Passes are each pass's, by its place in data.passes, then the
	// listening after a finish when the user made it a pass of its own.
	Passes []HistoryImportListeningPass `json:"passes"`
	// Extra is the listening after a finish that isn't a pass of its own.
	Extra HistoryImportListeningTime `json:"extra"`
}

// HistoryImportListeningTime is an amount of listening.
//
//nolint:revive // named for History Import, as generated TS types are global
type HistoryImportListeningTime struct {
	Seconds  int `json:"seconds"`
	Sessions int `json:"sessions"`
}

// HistoryImportRowSession is one stretch of an Audible row's listening, a
// Reading Session applying brings: its
// day, its time, and where in the Audible title it started and stopped, as
// shares of the title's length, so the review can show whether a pass began
// with a start that went nowhere.
//
//nolint:revive // named for History Import, as generated TS types are global
type HistoryImportRowSession struct {
	Day             string  `json:"day"`
	Seconds         int     `json:"seconds"`
	StartPercentage float64 `json:"start_percentage"`
	EndPercentage   float64 `json:"end_percentage"`
	// Pass is its pass's place in data.passes, or -1 for listening after
	// a finish that isn't a pass of its own.
	Pass int `json:"pass"`
}

// HistoryImportListeningPass is one pass of an Audible title: its
// listening, how Shisho decided it ended, and for one that stopped partway,
// how it went.
//
//nolint:revive // named for History Import, as generated TS types are global
type HistoryImportListeningPass struct {
	HistoryImportListeningTime `tstype:",extends"`
	BeginDay                   *string `json:"begin_day" tstype:"string | null,required"`
	EndDay                     *string `json:"end_day" tstype:"string | null,required"`
	Finish                     string  `json:"finish" tstype:"HistoryImportFinish"`
	// Outcome is the pass's outcome, empty while the user hasn't said how a
	// pass that stopped partway went. One the user chose for a finish
	// Shisho worked out replaces it.
	Outcome string `json:"outcome" tstype:"ReadThroughOutcome | \"\""`
	// Extra is listening after a finish the user made a pass of its own.
	Extra bool `json:"extra"`
	// Asks is whether the user says how it went, Did Not Finish or still
	// listening, which holds back confirming the row until they answer.
	Asks bool `json:"asks"`
	// FromShisho is an outcome taken from a Read-through the user has, an
	// earlier import's of the same listening or one over the same days,
	// which they aren't asked about.
	FromShisho bool `json:"from_shisho"`
}

// HistoryImportUnlinked is one of the user's Unlinked Read-throughs, by
// identity, which a row can join.
//
//nolint:revive // named for History Import, as generated TS types are global
type HistoryImportUnlinked struct {
	ReadThroughID int      `json:"read_through_id"`
	Title         string   `json:"title"`
	Authors       []string `json:"authors"`
	// Count is how many Unlinked Read-throughs the identity has.
	Count int `json:"count"`
}

// HistoryImportRowPlan is what applying a row would do now.
//
//nolint:revive // named for History Import, as generated TS types are global
type HistoryImportRowPlan struct {
	// Creates are the passes that become Read-throughs.
	Creates []models.HistoryImportPass `json:"creates" tstype:"HistoryImportPass[]"`
	// Combines are passes that combine with a Read-through the user has.
	Combines []HistoryImportCombine `json:"combines"`
	// Duplicates are passes the Book may already have with other days,
	// which the row's duplicate choice decides.
	Duplicates []HistoryImportCombine `json:"duplicates"`
	// Links is how many of the user's Unlinked Read-throughs of the row's
	// identity link to its Book along with it.
	Links int `json:"links"`
	// Joins is how many Unlinked Read-throughs the identity an unlinked
	// row joins has.
	Joins int `json:"joins"`
	// RatingApplies is whether the row's Rating is brought in: the Book,
	// or the identity, has none.
	RatingApplies bool `json:"rating_applies"`
	// LinksRating is whether linking the Unlinked Read-throughs gives the
	// Book their Rating: the user hasn't rated the Book.
	LinksRating bool `json:"links_rating"`
	// Status and StatusAfter are the Book's Reading Status now and once the
	// row is applied, null for none and for an unlinked row. StatusAfter
	// assumes the Reference choice made, if one is needed.
	Status      *string `json:"status" tstype:"ReadingStatus | null"`
	StatusAfter *string `json:"status_after" tstype:"ReadingStatus | null"`
	// NeedsReferenceChoice is a pass underway landing on a Reference Book.
	NeedsReferenceChoice bool `json:"needs_reference_choice"`
	// Ended is the Book's Read-through that ended after the row's pass
	// underway began, or the latest to end when the pass has no begin day:
	// the services disagree about whether it's underway. Null for none.
	Ended *HistoryImportEnded `json:"ended" tstype:"HistoryImportEnded | null,required"`
	// ToRead is what applying a row on the export's To Read does with To
	// Read: add the Book, or why it doesn't. Null for a row not on it.
	ToRead *string `json:"to_read" tstype:"HistoryImportToRead | null,required"`
	// ToReadPosition is the place on the user's To Read, from 1, that the
	// Book is at once applied: where it lands when the row adds it, or the
	// place it keeps when it's on To Read already. Null for neither.
	ToReadPosition *int `json:"to_read_position" tstype:"number | null,required"`
}

// HistoryImportEnded is a Read-through that ended, which a row's pass
// underway clashes with.
//
//nolint:revive // named for History Import, as generated TS types are global
type HistoryImportEnded struct {
	Pass models.HistoryImportPass `json:"pass" tstype:"HistoryImportPass"`
	// RowID is the row of the export the Read-through comes from, null for
	// one the user has.
	RowID *int `json:"row_id" tstype:"number | null,required"`
}

// HistoryImportCombine is an imported pass and a Read-through the user has
// that are the same pass.
//
//nolint:revive // named for History Import, as generated TS types are global
type HistoryImportCombine struct {
	Existing models.HistoryImportPass `json:"existing" tstype:"HistoryImportPass"`
	// ExistingRowID is the row of the export an earlier pass of the Book
	// comes from, null for a Read-through the user has.
	ExistingRowID *int                     `json:"existing_row_id" tstype:"number | null,required"`
	Imported      models.HistoryImportPass `json:"imported" tstype:"HistoryImportPass"`
	// Pass is the imported pass's place in the row's data.passes, which its
	// choices are by.
	Pass int `json:"pass"`
	// Conflict is true when a day both know differs.
	Conflict bool `json:"conflict"`
	// Undated is a possible duplicate where one of the two has no days,
	// which pairs unless the user keeps them separate (the note on ADR 0034).
	Undated bool `json:"undated"`
	// ShishoDays and ImportedDays are the combined pass's days keeping the
	// Read-through's or the imported pass's.
	ShishoDays   reading.PassDays `json:"shisho_days" tstype:"PassDays"`
	ImportedDays reading.PassDays `json:"imported_days" tstype:"PassDays"`
}

// UpdateHistoryImportRowPayload changes one row's decisions. Choosing a
// target confirms the row unless Confirmed says otherwise. KeepDays and
// Duplicate are for the pass at Pass, by its place in data.passes, or for
// every pass of the row when it's omitted.
//
//nolint:revive // named for History Import, as generated TS types are global
type UpdateHistoryImportRowPayload struct {
	Target *string `json:"target,omitempty" validate:"omitempty,oneof=book unlinked skip" tstype:"HistoryImportTarget"`
	// BookID is the Book for the book target.
	BookID *int `json:"book_id,omitempty"`
	// ReadThroughID is an Unlinked Read-through whose identity the unlinked
	// target joins, omitted for the row's own.
	ReadThroughID *int    `json:"read_through_id,omitempty"`
	Confirmed     *bool   `json:"confirmed,omitempty"`
	Pass          *int    `json:"pass,omitempty" validate:"omitempty,min=0"`
	KeepDays      *string `json:"keep_days,omitempty" validate:"omitempty,oneof=book read_through" tstype:"KeepDays"`
	Duplicate     *string `json:"duplicate,omitempty" validate:"omitempty,oneof=separate same_book_days same_imported_days" tstype:"HistoryImportDuplicate"`
	// Reference is the choice for a pass underway on a Reference Book; an
	// empty string clears it.
	Reference *string `json:"reference,omitempty" validate:"omitempty,oneof=finish abandon remove_reference" tstype:"ReferenceChoice | \"\""`
	// Outcome is how the Audible pass at Pass went, the last when it's
	// omitted: abandoned (Did Not Finish), or underway (still listening),
	// which only the last can be; an empty string goes back to what Shisho
	// worked out. For the row leading titles that combine as parts, it's
	// for the combined pass.
	Outcome *string `json:"outcome,omitempty" validate:"omitempty,oneof='' abandoned underway" tstype:"ReadThroughOutcome | \"\""`
	// ExtraPass makes an Audible row's listening after a finish a
	// Read-through of its own, or not.
	ExtraPass *bool `json:"extra_pass,omitempty"`
	// LeftOut leaves out an Audible title too brief to count, or brings it
	// in.
	LeftOut *bool `json:"left_out,omitempty"`
	// Today is the user's date, which a Reference choice that ends a pass
	// ends it on, for the plan returned.
	Today string `json:"today" validate:"required"`
}

// UpdateHistoryImportRowsPayload changes the decisions of every row on the
// cards in Group, or on Card, or of every row when both are omitted:
// Confirm confirms each that has a target and needs no choice the user
// hasn't made, Unconfirm undoes each confirm, Skip skips each, and Unskip
// undoes each skip.
//
//nolint:revive // named for History Import, as generated TS types are global
type UpdateHistoryImportRowsPayload struct {
	// ID is the draft the user reviewed, so a page left open on a draft
	// discarded since can't change another.
	ID int `json:"id" validate:"required"`
	// Group limits the change to the cards the review lists in it, and
	// Card to one card, by its ID.
	Group *string `json:"group,omitempty" validate:"omitempty,oneof=needs_choice suggested confident unlinked" tstype:"HistoryImportGroup"`
	Card  *int    `json:"card,omitempty"`
	// RowIDs are the card's rows as the user saw them, and CardBookID its
	// BookID then. A change to a card is refused when it has other rows or
	// goes elsewhere now, as one of them moved since.
	RowIDs     []int `json:"row_ids,omitempty" validate:"required_with=Card"`
	CardBookID *int  `json:"card_book_id,omitempty"`
	Confirm    bool  `json:"confirm,omitempty"`
	// Unconfirm puts every confirmed row back to be confirmed.
	Unconfirm bool `json:"unconfirm,omitempty"`
	// Skip skips every row not skipped yet, leaving each out of the import.
	Skip bool `json:"skip,omitempty"`
	// Unskip puts every skipped row back on the Book it was skipped from,
	// or else where it matched, still to be confirmed.
	Unskip bool `json:"unskip,omitempty"`
	// CombineParts combines the Audible titles on Card as parts of one
	// book, or keeps them separate.
	CombineParts *bool  `json:"combine_parts,omitempty"`
	Today        string `json:"today" validate:"required"`
}

// RetrieveHistoryImportQuery is the user's date, which a Reference choice
// that ends a pass ends it on, for the plans shown.
//
//nolint:revive // named for History Import, as generated TS types are global
type RetrieveHistoryImportQuery struct {
	Today string `query:"today" json:"today" validate:"required"`
}

// ApplyHistoryImportPayload applies the draft the user reviewed, named by
// ID, so a page left open on a draft discarded since can't apply another.
// Today is the user's date, which a Reference choice that ends a pass ends
// it on.
//
//nolint:revive // named for History Import, as generated TS types are global
type ApplyHistoryImportPayload struct {
	ID    int    `json:"id" validate:"required"`
	Today string `json:"today" validate:"required"`
}

// ListHistoryImportUnlinkedQuery searches the user's Unlinked
// Read-throughs, by identity, for the review's picker.
//
//nolint:revive // named for History Import, as generated TS types are global
type ListHistoryImportUnlinkedQuery struct {
	Search string `query:"search" json:"search,omitempty" mod:"trim"`
}
