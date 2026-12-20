package models

import (
	"time"

	"github.com/uptrace/bun"
)

type Book struct {
	bun.BaseModel `bun:"table:books,alias:b" tstype:"-"`

	ID                int           `bun:",pk,nullzero" json:"id"`
	CreatedAt         time.Time     `json:"created_at"`
	UpdatedAt         time.Time     `json:"updated_at"`
	LibraryID         int           `bun:",nullzero" json:"library_id"`
	Library           *Library      `bun:"rel:belongs-to" json:"library" tstype:"Library"`
	Filepath          string        `bun:",nullzero" json:"filepath"`
	Title             string        `bun:",nullzero" json:"title"`
	TitleSource       string        `bun:",nullzero" json:"title_source" tstype:"DataSource"`
	SortTitle         string        `bun:",notnull" json:"sort_title"`
	SortTitleSource   string        `bun:",notnull" json:"sort_title_source" tstype:"DataSource"`
	Subtitle          *string       `json:"subtitle"`
	SubtitleSource    *string       `json:"subtitle_source" tstype:"DataSource"`
	Description       *string       `json:"description"`
	DescriptionSource *string       `json:"description_source" tstype:"DataSource"`
	Authors           []*Author     `bun:"rel:has-many,join:id=book_id" json:"authors,omitempty" tstype:"Author[]"`
	AuthorSource      string        `bun:",nullzero" json:"author_source" tstype:"DataSource"`
	BookSeries        []*BookSeries `bun:"rel:has-many,join:id=book_id" json:"book_series,omitempty" tstype:"BookSeries[]"`
	// SeriesSource is aggregate provenance for the ordered membership
	// collection and its Series Number groups. It never describes a Series
	// resource's name; see Series.NameSource for that.
	SeriesSource  *string      `json:"series_source" tstype:"DataSource"`
	BookGenres    []*BookGenre `bun:"rel:has-many,join:id=book_id" json:"book_genres,omitempty" tstype:"BookGenre[]"`
	GenreSource   *string      `json:"genre_source" tstype:"DataSource"`
	BookTags      []*BookTag   `bun:"rel:has-many,join:id=book_id" json:"book_tags,omitempty" tstype:"BookTag[]"`
	TagSource     *string      `json:"tag_source" tstype:"DataSource"`
	Files         []*File      `bun:"rel:has-many" json:"files" tstype:"File[]"`
	CoverCacheKey string       `bun:"-" json:"cover_cache_key"`
	// ReadingStatus and Rating are the signed-in user's Reading Status and
	// Rating (in stars), set only by listings that attach them
	// (reading.AttachReading). They are private to that user, so nothing
	// that serves another user may set them.
	ReadingStatus *string  `bun:"-" json:"reading_status,omitempty" tstype:"ReadingStatus"`
	Rating        *float64 `bun:"-" json:"rating,omitempty"`
	// ReadingProgress is how far through the Book the user is, from 0 to 1:
	// the furthest of its main Files' positions, while a Read-through is
	// underway.
	ReadingProgress *float64 `bun:"-" json:"reading_progress,omitempty"`
	// LastReadAt is the latest reading in the Read-through underway, set by the
	// same listings and just as private. See reading.LastReadExpr.
	LastReadAt *time.Time `bun:"-" json:"last_read_at,omitempty"`
	// LastReadDay is the day of that latest reading when it knows only its
	// day (ADR 0039), and LastReadAt is then a placeholder on that day, so
	// nothing shows its time. Set only with LastReadAt.
	LastReadDay *string `bun:"-" json:"last_read_day,omitempty"`

	// SidecarsStaleAt is when a rename or merge left the Book's sidecars
	// naming a resource by an old name; nil once they are rewritten (ADR
	// 0027). Internal: the API never shows it.
	SidecarsStaleAt *time.Time `bun:",nullzero" json:"-"`

	// MetadataFileID is the main File whose embedded metadata supplies the
	// Book's title, subtitle, description, authors, series, genres, and
	// tags; nil means the oldest main File. Triggers on files keep it
	// current, and books.recordMetadataFile hands it to another File. A Bun
	// write of a Book must never list it, or a stale value read earlier
	// overwrites what the triggers set. Internal: the API never shows it.
	MetadataFileID *int `json:"-"`
}
