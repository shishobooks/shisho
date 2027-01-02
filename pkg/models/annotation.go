package models

import (
	"time"

	"github.com/uptrace/bun"
)

// Annotation kinds.
const (
	//tygo:emit export type AnnotationKind = typeof AnnotationKindBookmark | typeof AnnotationKindHighlight;
	AnnotationKindBookmark  = "bookmark"
	AnnotationKindHighlight = "highlight"
)

// Highlight colors, the same four in every reader.
const (
	//tygo:emit export type AnnotationColor = typeof AnnotationColorYellow | typeof AnnotationColorPink | typeof AnnotationColorBlue | typeof AnnotationColorGreen;
	AnnotationColorYellow = "yellow"
	AnnotationColorPink   = "pink"
	AnnotationColorBlue   = "blue"
	AnnotationColorGreen  = "green"
)

// AnnotationColors are the Highlight colors, in the order readers offer them.
var AnnotationColors = []string{AnnotationColorYellow, AnnotationColorPink, AnnotationColorBlue, AnnotationColorGreen}

// Annotation sources: the readers an Annotation can come from.
const (
	// AnnotationSourceWeb is Shisho's web reader and the audiobook player.
	AnnotationSourceWeb = "web"
	// AnnotationSourceApp is the Shisho app.
	AnnotationSourceApp = "app"
)

// Annotation is a Bookmark or a Highlight one user made in one File (ADR
// 0042). It keeps what applies to its File Type of: the place exactly as its
// source sent it, Shisho's anchor in the File's text, the text it marks with
// some on each side, and its chapter and how far through the File it is. See
// "Annotation" in CONTEXT.md.
type Annotation struct {
	bun.BaseModel `bun:"table:annotations,alias:an" tstype:"-"`

	ID int `bun:",pk,autoincrement" json:"id"`
	// CreatedAt is when it was made, by its source's clock.
	CreatedAt time.Time `bun:",nullzero,notnull,default:current_timestamp" json:"created_at"`
	// UpdatedAt is when anything of it last changed.
	UpdatedAt time.Time `bun:",nullzero,notnull,default:current_timestamp" json:"updated_at"`
	UserID    int       `bun:",notnull" json:"-"`
	FileID    int       `bun:",notnull" json:"file_id"`
	Kind      string    `bun:",notnull" json:"kind" tstype:"AnnotationKind"`
	// Color is a Highlight's, and nil for a Bookmark.
	Color *string `json:"color" tstype:"AnnotationColor | null,required"`
	// Note is nil when the user left none.
	Note *string `json:"note" tstype:"string | null,required"`
	// NoteEditedAt, ColorEditedAt, and RangeEditedAt are when each field was
	// last edited, by the edit's own time: the latest edit of each wins.
	NoteEditedAt  time.Time `bun:",notnull" json:"-"`
	ColorEditedAt time.Time `bun:",notnull" json:"-"`
	RangeEditedAt time.Time `bun:",notnull" json:"-"`
	// Source is the reader it was made in.
	Source string `bun:",notnull" json:"-"`
	// Locator is the place exactly as its source sent it, such as a CFI,
	// in the copy LocatorCopy names (a File Type), whose content had
	// LocatorFingerprint. Nil for a page or a moment.
	Locator            *string `json:"-"`
	LocatorCopy        *string `json:"-"`
	LocatorFingerprint *string `json:"-"`
	// Page is a Bookmark's page in a Page-based File, from 0.
	Page *int `json:"page" tstype:"number | null,required"`
	// Seconds is a Bookmark's moment in an audiobook.
	Seconds *float64 `json:"seconds" tstype:"number | null,required"`
	// StartPlace and EndPlace are Shisho's anchor in a Reflowable File, as
	// JSON reflowable places, and nil while the translator can't read it.
	StartPlace *string `json:"-"`
	EndPlace   *string `json:"-"`
	// Text is what a Highlight marks, or the text at a Bookmark, with some
	// of the text before and after it.
	Text       *string `json:"text" tstype:"string | null,required"`
	TextBefore *string `json:"-"`
	TextAfter  *string `json:"-"`
	// Chapter is the title of the chapter it's in, when known.
	Chapter *string `json:"chapter" tstype:"string | null,required"`
	// Fraction is how far through the File it is, from 0 to 1.
	Fraction *float64 `json:"fraction" tstype:"number | null,required"`
}

// AnnotationSource is one source's own id for an Annotation, per user, per
// Device or install, and per File. AnnotationID is nil once the Annotation
// was deleted, and DeletedAt is when, by the delete's own time.
type AnnotationSource struct {
	bun.BaseModel `bun:"table:annotation_sources,alias:ans" tstype:"-"`

	ID           int        `bun:",pk,autoincrement" json:"id"`
	UserID       int        `bun:",notnull" json:"user_id"`
	FileID       int        `bun:",notnull" json:"file_id"`
	DeviceID     *int       `json:"device_id"`
	Source       string     `bun:",notnull" json:"source"`
	SourceID     string     `bun:",notnull" json:"source_id"`
	AnnotationID *int       `json:"annotation_id"`
	Fields       *string    `json:"fields"`
	CreatedAt    time.Time  `bun:",notnull" json:"created_at"`
	DeletedAt    *time.Time `json:"deleted_at"`
}

// AnnotationDeletion records that an Annotation was deleted, for good.
type AnnotationDeletion struct {
	bun.BaseModel `bun:"table:annotation_deletions,alias:ad" tstype:"-"`

	ID           int       `bun:",pk,autoincrement" json:"id"`
	AnnotationID int       `bun:",notnull" json:"annotation_id"`
	UserID       int       `bun:",notnull" json:"user_id"`
	FileID       *int      `json:"file_id"`
	DeletedAt    time.Time `bun:",notnull" json:"deleted_at"`
}
