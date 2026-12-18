package models

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestClearedFieldsOf(t *testing.T) {
	t.Parallel()
	manual := DataSourceManual
	plugin := DataSourcePlugin
	empty := ""

	t.Run("an empty field with source manual is cleared", func(t *testing.T) {
		t.Parallel()
		book := &Book{
			SubtitleSource: &manual, DescriptionSource: &manual, AuthorSource: manual,
			SeriesSource: &manual, GenreSource: &manual, TagSource: &manual,
		}
		file := &File{
			NarratorSource: &manual, IdentifierSource: &manual, URLSource: &manual,
			ReleaseDateSource: &manual, PublisherSource: &manual, ChapterSource: &manual,
			LanguageSource: &manual, AbridgedSource: &manual, ReadingDirectionSource: &manual,
		}
		assert.Equal(t, ClearedFields{
			Subtitle: true, Description: true, Authors: true, Series: true, Genres: true, Tags: true,
			Narrators: true, Identifiers: true, URL: true, ReleaseDate: true, Publisher: true,
			Language: true, Abridged: true, ReadingDirection: true, Chapters: true,
		}, ClearedFieldsOf(book, file))
	})

	t.Run("an empty string counts as empty", func(t *testing.T) {
		t.Parallel()
		cleared := ClearedFieldsOf(
			&Book{Description: &empty, DescriptionSource: &manual},
			&File{Language: &empty, LanguageSource: &manual},
		)
		assert.True(t, cleared.Description)
		assert.True(t, cleared.Language)
	})

	t.Run("an empty field with another source or none is not", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, ClearedFields{}, ClearedFieldsOf(&Book{}, &File{}))
		assert.Equal(t, ClearedFields{}, ClearedFieldsOf(
			&Book{DescriptionSource: &plugin, AuthorSource: DataSourceEPUBMetadata},
			&File{LanguageSource: &plugin, ChapterSource: &plugin},
		))
	})

	t.Run("a field with a value is not", func(t *testing.T) {
		t.Parallel()
		desc := "A book."
		cleared := ClearedFieldsOf(
			&Book{Description: &desc, DescriptionSource: &manual, Authors: []*Author{{}}, AuthorSource: manual},
			&File{Chapters: []*Chapter{{}}, ChapterSource: &manual, Publisher: &Publisher{Name: "P"}, PublisherSource: &manual},
		)
		assert.Equal(t, ClearedFields{}, cleared)
	})

	t.Run("a nil book or file clears nothing of it", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, ClearedFields{}, ClearedFieldsOf(nil, nil))
	})
}

func TestClearedFields_Names(t *testing.T) {
	t.Parallel()
	assert.Empty(t, ClearedFields{}.Names())
	assert.Equal(t, []string{"description", "chapters"}, ClearedFields{Description: true, Chapters: true}.Names())
}
