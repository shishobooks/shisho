package models

import "strings"

// ClearedFields are the fields of a Book and one of its Files that a user
// cleared in Edit or Identify: empty, with source manual (ADR 0027). A
// field that is empty with any other source, or none, was never found, so a
// Generated File keeps the file's own value for it; a cleared one is left
// out of the Generated File in every place the format holds it.
type ClearedFields struct {
	Subtitle         bool
	Description      bool
	Authors          bool
	Series           bool
	Genres           bool
	Tags             bool
	Narrators        bool
	Identifiers      bool
	URL              bool
	ReleaseDate      bool
	Publisher        bool
	Language         bool
	Abridged         bool
	ReadingDirection bool
	Chapters         bool
}

// ClearedFieldsOf returns the fields of book and file a user cleared. The
// file's Narrators, Identifiers, Chapters, and Publisher, and the book's
// Authors, Series, Genres, and Tags, must be loaded, or a field that has a
// value reads as cleared.
func ClearedFieldsOf(book *Book, file *File) ClearedFields {
	var c ClearedFields
	if book != nil {
		c.Subtitle = cleared(emptyText(book.Subtitle), book.SubtitleSource)
		c.Description = cleared(emptyText(book.Description), book.DescriptionSource)
		c.Authors = cleared(len(book.Authors) == 0, &book.AuthorSource)
		c.Series = cleared(len(book.BookSeries) == 0, book.SeriesSource)
		c.Genres = cleared(len(book.BookGenres) == 0, book.GenreSource)
		c.Tags = cleared(len(book.BookTags) == 0, book.TagSource)
	}
	if file != nil {
		c.Narrators = cleared(len(file.Narrators) == 0, file.NarratorSource)
		c.Identifiers = cleared(len(file.Identifiers) == 0, file.IdentifierSource)
		c.URL = cleared(emptyText(file.URL), file.URLSource)
		c.ReleaseDate = cleared(file.ReleaseDate == nil, file.ReleaseDateSource)
		c.Publisher = cleared(file.PublisherID == nil && file.Publisher == nil, file.PublisherSource)
		c.Language = cleared(emptyText(file.Language), file.LanguageSource)
		c.Abridged = cleared(file.Abridged == nil, file.AbridgedSource)
		c.ReadingDirection = cleared(emptyText(file.ReadingDirection), file.ReadingDirectionSource)
		c.Chapters = cleared(len(file.Chapters) == 0, file.ChapterSource)
	}
	return c
}

// Names lists the cleared fields by name, in a fixed order, for the download
// cache's fingerprint.
func (c ClearedFields) Names() []string {
	var names []string
	for _, f := range []struct {
		name    string
		cleared bool
	}{
		{"subtitle", c.Subtitle},
		{"description", c.Description},
		{"authors", c.Authors},
		{"series", c.Series},
		{"genres", c.Genres},
		{"tags", c.Tags},
		{"narrators", c.Narrators},
		{"identifiers", c.Identifiers},
		{"url", c.URL},
		{"release_date", c.ReleaseDate},
		{"publisher", c.Publisher},
		{"language", c.Language},
		{"abridged", c.Abridged},
		{"reading_direction", c.ReadingDirection},
		{"chapters", c.Chapters},
	} {
		if f.cleared {
			names = append(names, f.name)
		}
	}
	return names
}

func cleared(empty bool, source *string) bool {
	return empty && source != nil && *source == DataSourceManual
}

func emptyText(s *string) bool {
	return s == nil || strings.TrimSpace(*s) == ""
}
