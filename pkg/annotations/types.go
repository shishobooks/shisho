package annotations

import (
	"time"

	"github.com/shishobooks/shisho/pkg/models"
)

// Placements: where an Annotation lands in the copy a reader opened.
const (
	//tygo:emit export type AnnotationPlacement = typeof PlacementExact | typeof PlacementFound | typeof PlacementEstimated | typeof PlacementNotFound;
	// PlacementExact is its stored place, in the content it was made in.
	PlacementExact = "exact"
	// PlacementFound is where its text, with the text around it, was found
	// again, exactly once, in content that changed.
	PlacementFound = "found"
	// PlacementEstimated is a Bookmark placed only roughly, by how far
	// through the File it was: an approximate Bookmark.
	PlacementEstimated = "estimated"
	// PlacementNotFound is a Highlight whose passage couldn't be found. It
	// isn't drawn, and lists as a passage that can't be found.
	PlacementNotFound = "not_found"
)

// CreateAnnotationPayload makes a Bookmark or a Highlight in a File. A
// Reflowable File's is placed by a CFI in the File's own copy, which the web
// reader opens (the Generated File shares its content); a Page-based File's
// Bookmark by its page.
type CreateAnnotationPayload struct {
	Kind string `json:"kind" validate:"required,oneof=bookmark highlight" tstype:"AnnotationKind"`
	// Color is a Highlight's, and left out for a Bookmark.
	Color *string `json:"color,omitempty" validate:"omitempty,oneof=yellow pink blue green" tstype:"AnnotationColor"`
	// Note is optional; a blank one is no note.
	Note *string `json:"note,omitempty" mod:"trim" validate:"omitempty,max=2000"`
	// CFI is where it is in a Reflowable File: a range for a Highlight, a
	// point for a Bookmark.
	CFI *string `json:"cfi,omitempty" validate:"omitempty,max=4000"`
	// Page is a Bookmark's page in a Page-based File, from 0.
	Page *int `json:"page,omitempty" validate:"omitempty,gte=0"`
	// ClientID is the reader's own id for it, so a write sent again after a
	// lost answer makes nothing new.
	ClientID *string `json:"client_id,omitempty" validate:"omitempty,max=100"`
	// MadeAt is when it was made, now when left out. A time later than now
	// counts as now.
	MadeAt *time.Time `json:"made_at,omitempty"`
	// Text, Chapter, and Fraction are what the reader shows at the place,
	// kept only where Shisho can't read the File itself, as a MOBI's.
	Text     *string  `json:"text,omitempty" mod:"trim" validate:"omitempty,max=4000"`
	Chapter  *string  `json:"chapter,omitempty" mod:"trim" validate:"omitempty,max=500"`
	Fraction *float64 `json:"fraction,omitempty" validate:"omitempty,gte=0,lte=1"`
}

// UpdateAnnotationPayload edits an Annotation. A field left out stays as it
// is, and an empty note clears it. Each field takes the edit only when its
// time is the latest that field has seen, so an old edit sent late loses.
type UpdateAnnotationPayload struct {
	Note  *string `json:"note,omitempty" mod:"trim" validate:"omitempty,max=2000"`
	Color *string `json:"color,omitempty" validate:"omitempty,oneof=yellow pink blue green" tstype:"AnnotationColor"`
	// CFI moves a Highlight's range, and its text with it.
	CFI *string `json:"cfi,omitempty" validate:"omitempty,max=4000"`
	// EditedAt is when the edit was made, now when left out. A time later
	// than now counts as now.
	EditedAt *time.Time `json:"edited_at,omitempty"`
}

// AnnotationResponse is one of the user's Annotations, placed in the copy of
// its File the reader opened.
type AnnotationResponse struct {
	models.Annotation `tstype:",extends"`
	// CFI is where it is in the File's copy, for a Reflowable File: a range
	// for a Highlight. Null when its passage couldn't be found.
	CFI *string `json:"cfi" tstype:"string | null,required"`
	// Placement says how it was placed, for a Reflowable File.
	Placement *string `json:"placement" tstype:"AnnotationPlacement | null,required"`
}

// FileAnnotationsResponse is the user's Annotations in one File, in the
// order they come in it, and whether the File's readers offer Highlights,
// which readers decide by rather than by File Type.
type FileAnnotationsResponse struct {
	Highlights  bool                  `json:"highlights"`
	Annotations []*AnnotationResponse `json:"annotations" tstype:"AnnotationResponse[]"`
}

// BookFileAnnotations is the user's Annotations in one of a Book's Files.
type BookFileAnnotations struct {
	FileID      int                   `json:"file_id"`
	FileType    string                `json:"file_type" tstype:"FileType"`
	Annotations []*AnnotationResponse `json:"annotations" tstype:"AnnotationResponse[]"`
}
