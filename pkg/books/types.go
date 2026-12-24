package books

import "github.com/shishobooks/shisho/pkg/models"

type ListBooksQuery struct {
	Limit          int      `query:"limit" json:"limit,omitempty" default:"24" validate:"min=1,max=100"`
	Offset         int      `query:"offset" json:"offset,omitempty" validate:"min=0"`
	LibraryID      *int     `query:"library_id" json:"library_id,omitempty" validate:"omitempty,min=1" tstype:"number"`
	SeriesID       *int     `query:"series_id" json:"series_id,omitempty" validate:"omitempty,min=1" tstype:"number"`
	PersonID       *int     `query:"person_id" json:"person_id,omitempty" validate:"omitempty,min=1" tstype:"number"` // Filter to books this person authored
	Search         *string  `query:"search" json:"search,omitempty" validate:"omitempty,max=100" tstype:"string"`
	FileTypes      []string `query:"file_types" json:"file_types,omitempty"`                                         // Filter by file types (e.g., ["epub", "m4b"])
	GenreIDs       []int    `query:"genre_ids" json:"genre_ids,omitempty"`                                           // Filter by genre IDs
	TagIDs         []int    `query:"tag_ids" json:"tag_ids,omitempty"`                                               // Filter by tag IDs
	Language       *string  `query:"language" json:"language,omitempty" validate:"omitempty,max=35" tstype:"string"` // Filter by language tag
	IDs            []int    `query:"ids" json:"ids,omitempty"`                                                       // Filter by specific book IDs
	Sort           string   `query:"sort" json:"sort,omitempty" validate:"omitempty,max=200"`
	ReviewedFilter string   `query:"reviewed_filter" json:"reviewed_filter,omitempty" validate:"omitempty,oneof=all needs_review reviewed" tstype:"ReviewedFilter"` // "" or "all" = all books, "needs_review", "reviewed"
	ToRead         bool     `query:"to_read" json:"to_read,omitempty"`                                                                                              // Only the caller's To Read, in queue order, whatever the sort
	// Only Books whose caller's Reading Status is any of these; "none"
	// matches Books with no status.
	ReadingStatuses []string `query:"reading_status" json:"reading_status,omitempty" validate:"omitempty,max=7,dive,oneof=currently_reading paused to_read read did_not_finish reference none" tstype:"ReadingStatusFilter[]"`
	// Only Books the caller rated in this range of stars, both ends included.
	RatingMin *float64 `query:"rating_min" json:"rating_min,omitempty" validate:"omitempty,min=0.25,max=5" tstype:"number"`
	RatingMax *float64 `query:"rating_max" json:"rating_max,omitempty" validate:"omitempty,min=0.25,max=5" tstype:"number"`
}

// ListBooksResponse is the list-endpoint envelope for books.
type ListBooksResponse struct {
	Items []*models.Book `json:"items" tstype:"Book[]"`
	Total int            `json:"total"`
}

// SetReviewPayload is the request body for the file and book review-override
// endpoints (PATCH /books/files/:id/review, PATCH /books/:id/review).
type SetReviewPayload struct {
	Override *string `json:"override" validate:"omitempty,oneof=reviewed unreviewed" tstype:"ReviewOverride"`
}

// BulkSetReviewPayload is the request body for POST /books/bulk/review.
type BulkSetReviewPayload struct {
	BookIDs  []int   `json:"book_ids" validate:"required,min=1,max=500"`
	Override *string `json:"override" validate:"omitempty,oneof=reviewed unreviewed" tstype:"ReviewOverride"`
}

type UpdateBookPayload struct {
	Title       *string       `json:"title,omitempty" mod:"trim" validate:"omitempty,min=1,max=300"`
	SortTitle   *string       `json:"sort_title,omitempty" validate:"omitempty,max=300"`
	Subtitle    *string       `json:"subtitle,omitempty" validate:"omitempty,max=500"`
	Description *string       `json:"description,omitempty" validate:"omitempty,max=10000"`
	Authors     []AuthorInput `json:"authors,omitempty"`
	Series      []SeriesInput `json:"series,omitempty" validate:"omitempty,dive"`
	Genres      []string      `json:"genres,omitempty" validate:"omitempty,dive,max=100"` // Genre names
	Tags        []string      `json:"tags,omitempty" validate:"omitempty,dive,max=100"`   // Tag names
}

// AuthorInput represents an author with an optional role (for CBZ files).
type AuthorInput struct {
	Name string  `json:"name" validate:"required,max=200"`
	Role *string `json:"role,omitempty" validate:"omitempty,oneof=writer penciller inker colorist letterer cover_artist editor translator" tstype:"AuthorRole"`
}

// SeriesInput represents a series association with optional number.
type SeriesInput struct {
	Name             string   `json:"name" validate:"required,max=200"`
	Number           *float64 `json:"number,omitempty"`
	NumberEnd        *float64 `json:"number_end,omitempty"`
	SeriesNumberUnit *string  `json:"series_number_unit,omitempty" validate:"omitempty,oneof=volume chapter" tstype:"SeriesNumberUnit"`
}

// IdentifierPayload represents an identifier in update requests.
type IdentifierPayload struct {
	Type  string `json:"type" mod:"trim" validate:"required,min=1,max=50"`
	Value string `json:"value" mod:"trim" validate:"required,max=100"`
}

// UpdateFilePayload is the payload for updating a file's metadata.
type UpdateFilePayload struct {
	FileRole         *string              `json:"file_role,omitempty" validate:"omitempty,oneof=main supplement" tstype:"FileRole"`
	Name             *string              `json:"name,omitempty" mod:"trim" validate:"omitempty,max=500"`
	Narrators        []string             `json:"narrators,omitempty" validate:"omitempty,dive,max=200"`
	URL              *string              `json:"url,omitempty" validate:"omitempty,max=500,url"`
	Publisher        *string              `json:"publisher,omitempty" validate:"omitempty,max=200"`
	ReleaseDate      *string              `json:"release_date,omitempty" validate:"omitempty"` // ISO 8601 date string
	Language         *string              `json:"language,omitempty" validate:"omitempty,max=35"`
	Abridged         *string              `json:"abridged,omitempty" validate:"omitempty,eq=|oneof=true false"` // "true", "false", or "" to clear
	Identifiers      *[]IdentifierPayload `json:"identifiers,omitempty" mod:"dive" validate:"omitempty,dive"`
	IsPreferredCover *bool                `json:"is_preferred_cover,omitempty"`
	// ReadingDirection applies only to Page-based Files (CBZ, PDF).
	ReadingDirection *string `json:"reading_direction,omitempty" validate:"omitempty,oneof=ltr rtl" tstype:"ReadingDirection"`
}

// ResyncMode is the scan mode for resync operations: "scan" (default),
// "refresh", or "reset".
const (
	//tygo:emit export type ResyncMode = typeof ResyncModeScan | typeof ResyncModeRefresh | typeof ResyncModeReset;
	ResyncModeScan    = "scan"
	ResyncModeRefresh = "refresh"
	ResyncModeReset   = "reset"
)

// ResyncPayload contains the request parameters for resync operations. An
// invalid mode is rejected at bind time; an omitted mode defaults to "scan".
// The json `omitempty` is purely for tygo optionality (`mode?: ResyncMode`)
// since omission is a legal wire value; requests are never marshaled by us.
type ResyncPayload struct {
	Mode string `json:"mode,omitempty" validate:"omitempty,oneof=scan refresh reset" tstype:"ResyncMode"`
}

// resolveScanMode converts a ResyncPayload into ForceRefresh, SkipPlugins, and
// Reset flags. Supports three modes: "scan" (default), "refresh", and "reset".
func (p ResyncPayload) resolveScanMode() (forceRefresh, skipPlugins, reset bool) {
	switch p.Mode {
	case ResyncModeRefresh:
		return true, false, false
	case ResyncModeReset:
		return true, true, true
	default: // ResyncModeScan or empty
		return false, false, false
	}
}

// MoveFilesPayload is the payload for moving files to another book.
type MoveFilesPayload struct {
	FileIDs      []int `json:"file_ids" validate:"required,min=1,dive,min=1"`
	TargetBookID *int  `json:"target_book_id,omitempty" validate:"omitempty,min=1" tstype:"number"`
}

// CombineFilesPayload is the payload for combining a Book's audiobook Files
// into one, whose Tracks are theirs in the order listed (ADR 0035).
type CombineFilesPayload struct {
	FileIDs []int `json:"file_ids" validate:"required,min=2,dive,min=1"`
}

// ReorderTracksPayload is the payload for reordering the Tracks of an
// audiobook File (ADR 0035): its Tracks by id in the order the list showed
// them, and the same Tracks in the order they are to play. A list made
// before another change to the Tracks, a reorder included, is refused.
type ReorderTracksPayload struct {
	ListedTrackIDs []int `json:"listed_track_ids" validate:"required,min=2,dive,min=1"`
	TrackIDs       []int `json:"track_ids" validate:"required,min=2,dive,min=1"`
}

// MoveFilesResponse is the response from a move files operation.
type MoveFilesResponse struct {
	TargetBook        *models.Book `json:"target_book" tstype:"Book"`
	FilesMoved        int          `json:"files_moved"`
	SourceBookDeleted bool         `json:"source_book_deleted"`
}

// MergeBooksPayload is the payload for merging multiple books.
type MergeBooksPayload struct {
	SourceBookIDs []int `json:"source_book_ids" validate:"required,min=1,dive,min=1"`
	TargetBookID  int   `json:"target_book_id" validate:"required,min=1"`
}

// MergeBooksResponse is the response from a merge books operation.
type MergeBooksResponse struct {
	TargetBook   *models.Book `json:"target_book" tstype:"Book"`
	FilesMoved   int          `json:"files_moved"`
	BooksDeleted int          `json:"books_deleted"`
}

// DeleteBooksPayload is the request body for bulk book deletion.
type DeleteBooksPayload struct {
	BookIDs []int `json:"book_ids"`
}

// DeleteBooksResponse is the response for bulk book deletion. It reports the
// cascade consequences (counts of deleted books and files).
type DeleteBooksResponse struct {
	BooksDeleted int `json:"books_deleted"`
	FilesDeleted int `json:"files_deleted"`
}

// RemovedEntities lists the Series, People, Genres, Tags, and Publishers a
// Book was linked to that no longer exist after the Book or one of its Files
// was deleted, whether this request's orphan cleanup removed them or another
// one did. The book page reads it to avoid going Back to one of their pages.
type RemovedEntities struct {
	SeriesIDs    []int `json:"series_ids"`
	PersonIDs    []int `json:"person_ids"`
	GenreIDs     []int `json:"genre_ids"`
	TagIDs       []int `json:"tag_ids"`
	PublisherIDs []int `json:"publisher_ids"`
}

// DeleteBookResponse is the response for deleting a single book. It reports the
// number of files that cascaded with the book and which of its linked entities
// are gone.
type DeleteBookResponse struct {
	FilesDeleted int             `json:"files_deleted"`
	Removed      RemovedEntities `json:"removed"`
}

// DeleteFileResponse is the response for deleting a single file. It reports
// whether deleting the file's last file also deleted the parent book, and which
// of the book's linked entities are gone.
type DeleteFileResponse struct {
	BookDeleted bool            `json:"book_deleted"`
	Removed     RemovedEntities `json:"removed"`
}

// ResyncFileResponse is returned by the file resync endpoint when the resync
// removed the file: it no longer exists on disk, or it was replaced by a
// DRM-protected copy. It reports the cascade
// consequences (the file was deleted, and possibly its parent book). When the
// file still exists, the endpoint returns the refreshed File model instead.
type ResyncFileResponse struct {
	FileDeleted bool            `json:"file_deleted"`
	BookDeleted bool            `json:"book_deleted"`
	Removed     RemovedEntities `json:"removed"`
}

// ResyncBookResponse is returned by the book resync endpoint when the resync
// determined the book no longer exists on disk. It reports the cascade
// consequence (the book was deleted). When the book still exists, the endpoint
// returns the refreshed Book model instead.
type ResyncBookResponse struct {
	BookDeleted bool            `json:"book_deleted"`
	Removed     RemovedEntities `json:"removed"`
}

// UpdateFileCoverPagePayload is the request body for PUT
// /books/files/:id/cover-page, which sets a page-based file's cover page.
type UpdateFileCoverPagePayload struct {
	Page int `json:"page"` // 0-indexed page number
}

// UpdateFileCoverFromURLPayload is the request body for POST
// /books/files/:id/cover-url, which downloads an image from a URL and sets it
// as the file's cover.
type UpdateFileCoverFromURLPayload struct {
	URL string `json:"url" mod:"trim" validate:"required,max=2048"`
}

// SidecarImpactKind names the kind of resource a rename or merge changes the
// name of, for GET /books/sidecar-impact.
const (
	//tygo:emit export type SidecarImpactKind = typeof SidecarImpactPerson | typeof SidecarImpactSeries | typeof SidecarImpactGenre | typeof SidecarImpactTag | typeof SidecarImpactPublisher;
	SidecarImpactPerson    = "person"
	SidecarImpactSeries    = "series"
	SidecarImpactGenre     = "genre"
	SidecarImpactTag       = "tag"
	SidecarImpactPublisher = "publisher"
)

// SidecarImpactQuery asks how many Books' sidecars renaming the resource, or
// merging it into another, would rewrite: the Books whose sidecars name it.
type SidecarImpactQuery struct {
	Kind string `query:"kind" json:"kind" validate:"required,oneof=person series genre tag publisher" tstype:"SidecarImpactKind"`
	ID   int    `query:"id" json:"id" validate:"required,min=1"`
}

// SidecarImpactResponse is the number of distinct Books whose sidecars the
// rename or merge rewrites in the background (ADR 0027).
type SidecarImpactResponse struct {
	BookCount int `json:"book_count"`
}
