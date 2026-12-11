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
	Ready     bool    `json:"ready"`
	KeepDays  string  `json:"keep_days" tstype:"KeepDays"`
	Duplicate string  `json:"duplicate" tstype:"HistoryImportDuplicate"`
	Reference *string `json:"reference" tstype:"ReferenceChoice | null,required"`
	// Plan is what applying the row would do now, null for a row that's
	// skipped or has no target.
	Plan *HistoryImportRowPlan `json:"plan" tstype:"HistoryImportRowPlan | null,required"`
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
	// UnderwayAfterEnded flags a pass underway on a Book whose Read-through
	// ended after it began, or that has any ended one when the pass has no
	// begin day.
	UnderwayAfterEnded bool `json:"underway_after_ended"`
}

// HistoryImportCombine is an imported pass and a Read-through the user has
// that are the same pass.
//
//nolint:revive // named for History Import, as generated TS types are global
type HistoryImportCombine struct {
	Existing models.HistoryImportPass `json:"existing" tstype:"HistoryImportPass"`
	Imported models.HistoryImportPass `json:"imported" tstype:"HistoryImportPass"`
	// Conflict is true when a day both know differs.
	Conflict bool `json:"conflict"`
	// ShishoDays and ImportedDays are the combined pass's days keeping the
	// Read-through's or the imported pass's.
	ShishoDays   reading.PassDays `json:"shisho_days" tstype:"PassDays"`
	ImportedDays reading.PassDays `json:"imported_days" tstype:"PassDays"`
}

// UpdateHistoryImportRowPayload changes one row's decisions. Choosing a
// target confirms the row unless Confirmed says otherwise.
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
	KeepDays      *string `json:"keep_days,omitempty" validate:"omitempty,oneof=book read_through" tstype:"KeepDays"`
	Duplicate     *string `json:"duplicate,omitempty" validate:"omitempty,oneof=separate same_book_days same_imported_days" tstype:"HistoryImportDuplicate"`
	// Reference is the choice for a pass underway on a Reference Book; an
	// empty string clears it.
	Reference *string `json:"reference,omitempty" validate:"omitempty,oneof=finish abandon remove_reference" tstype:"ReferenceChoice | \"\""`
	// Today is the user's date, which a Reference choice that ends a pass
	// ends it on, for the plan returned.
	Today string `json:"today" validate:"required"`
}

// UpdateHistoryImportRowsPayload changes the decisions of every row in
// Group, or of every row when it's omitted: Confirm confirms each that has
// a target and needs no choice the user hasn't made, KeepDays sets whose
// days each conflict keeps, Skip skips each, and Unskip undoes each skip.
//
//nolint:revive // named for History Import, as generated TS types are global
type UpdateHistoryImportRowsPayload struct {
	// ID is the draft the user reviewed, so a page left open on a draft
	// discarded since can't change another.
	ID      int     `json:"id" validate:"required"`
	Group   *string `json:"group,omitempty" validate:"omitempty,oneof=needs_choice suggested confident unlinked" tstype:"HistoryImportGroup"`
	Confirm bool    `json:"confirm,omitempty"`
	// Skip skips every row not skipped yet, leaving each out of the import.
	Skip bool `json:"skip,omitempty"`
	// Unskip puts every skipped row back where it matched, still to be
	// confirmed.
	Unskip   bool    `json:"unskip,omitempty"`
	KeepDays *string `json:"keep_days,omitempty" validate:"omitempty,oneof=book read_through" tstype:"KeepDays"`
	Today    string  `json:"today" validate:"required"`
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
