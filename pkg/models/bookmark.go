package models

import (
	"time"

	"github.com/uptrace/bun"
)

// Bookmark is an audiobook Bookmark: an Annotation of the Bookmark kind at a
// moment in one audiobook File, with an optional note. It reads and writes
// the annotations table under the shape the Bookmark routes and the Shisho
// app have always had, so a released app sees no change. See "Bookmark" in
// CONTEXT.md, and Annotation for every other kind.
type Bookmark struct {
	bun.BaseModel `bun:"table:annotations,alias:bm" tstype:"-"`

	ID        int       `bun:",pk,autoincrement" json:"id"`
	CreatedAt time.Time `bun:",nullzero,notnull,default:current_timestamp" json:"created_at"`
	UpdatedAt time.Time `bun:",nullzero,notnull,default:current_timestamp" json:"updated_at"`
	UserID    int       `bun:",notnull" json:"-"`
	FileID    int       `bun:",notnull" json:"file_id"`
	// Kind is always AnnotationKindBookmark.
	Kind string `bun:",notnull" json:"-" tstype:"-"`
	// Source is where it was made: AnnotationSourceWeb or AnnotationSourceApp.
	Source string `bun:",notnull" json:"-" tstype:"-"`
	// Seconds is the moment, in seconds from the start of the File.
	Seconds float64 `bun:",notnull" json:"seconds"`
	// Note is nil when the user left none.
	Note *string `json:"note" tstype:"string | null,required"`
	// NoteEditedAt, ColorEditedAt, and RangeEditedAt are when each field was
	// last edited, which an Annotation converges by.
	NoteEditedAt  time.Time `bun:",notnull" json:"-" tstype:"-"`
	ColorEditedAt time.Time `bun:",notnull" json:"-" tstype:"-"`
	RangeEditedAt time.Time `bun:",notnull" json:"-" tstype:"-"`
}
