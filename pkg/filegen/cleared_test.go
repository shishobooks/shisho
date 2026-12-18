package filegen_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/robinjoseph08/golib/pointerutil"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/cbz"
	"github.com/shishobooks/shisho/pkg/epub"
	"github.com/shishobooks/shisho/pkg/filegen"
	"github.com/shishobooks/shisho/pkg/identifiers"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/mobi"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp3"
	"github.com/shishobooks/shisho/pkg/mp4"
	"github.com/shishobooks/shisho/pkg/pdf"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// clearedFieldPresent reports whether a parsed file holds each field.
var clearedFieldPresent = map[string]func(*mediafile.ParsedMetadata) bool{
	"subtitle":          func(m *mediafile.ParsedMetadata) bool { return m.Subtitle != "" },
	"description":       func(m *mediafile.ParsedMetadata) bool { return m.Description != "" },
	"authors":           func(m *mediafile.ParsedMetadata) bool { return len(m.Authors) > 0 },
	"narrators":         func(m *mediafile.ParsedMetadata) bool { return len(m.Narrators) > 0 },
	"series":            func(m *mediafile.ParsedMetadata) bool { return m.Series != "" || m.SeriesNumber != nil },
	"genres":            func(m *mediafile.ParsedMetadata) bool { return len(m.Genres) > 0 },
	"tags":              func(m *mediafile.ParsedMetadata) bool { return len(m.Tags) > 0 },
	"publisher":         func(m *mediafile.ParsedMetadata) bool { return m.Publisher != "" },
	"release date":      func(m *mediafile.ParsedMetadata) bool { return m.ReleaseDate != nil },
	"url":               func(m *mediafile.ParsedMetadata) bool { return m.URL != "" },
	"language":          func(m *mediafile.ParsedMetadata) bool { return m.Language != nil },
	"abridged":          func(m *mediafile.ParsedMetadata) bool { return m.Abridged != nil },
	"reading direction": func(m *mediafile.ParsedMetadata) bool { return m.ReadingDirection != nil },
	"identifiers":       func(m *mediafile.ParsedMetadata) bool { return len(m.Identifiers) > 0 },
	"chapters":          func(m *mediafile.ParsedMetadata) bool { return len(m.Chapters) > 0 },
}

// clearedCase is a File Type delivered from a source File Type, the fields
// the delivered file holds, and how to make and read one.
type clearedCase struct {
	name      string
	fileType  string
	delivered string
	fields    []string
	// source writes a file of fileType with little metadata, for the
	// generator to fill.
	source func(t *testing.T, dir string) string
	// chapters are a File's chapters that fit the source.
	chapters []*models.Chapter
	parse    func(path string) (*mediafile.ParsedMetadata, error)
	// serial is set when parsing holds the process-wide PDFium instance.
	serial bool
}

// fullClearedBook is a Book with every field a user can clear set.
func fullClearedBook() *models.Book {
	return &models.Book{
		Title:       "Full Title",
		Subtitle:    pointerutil.String("Full Subtitle"),
		Description: pointerutil.String("Full description."),
		Authors:     []*models.Author{{SortOrder: 1, Person: &models.Person{Name: "Ann Author", SortName: "Author, Ann"}}},
		BookSeries:  []*models.BookSeries{{SortOrder: 1, SeriesNumber: pointerutil.Float64(2), Series: &models.Series{Name: "Full Series"}}},
		BookGenres:  []*models.BookGenre{{Genre: &models.Genre{Name: "Fantasy"}}},
		BookTags:    []*models.BookTag{{Tag: &models.Tag{Name: "Favorite"}}},
	}
}

// fullClearedFile is a File of c's at path with every field a user can
// clear set.
func fullClearedFile(c clearedCase, path string) *models.File {
	released := time.Date(2019, time.March, 4, 0, 0, 0, 0, time.UTC)
	duration := 2.0
	return &models.File{
		FileType: c.fileType, FileRole: models.FileRoleMain, Filepath: path,
		AudiobookDurationSeconds: &duration,
		Narrators:                []*models.Narrator{{SortOrder: 1, Person: &models.Person{Name: "Ned Narrator"}}},
		Identifiers: []*models.FileIdentifier{
			{Type: string(identifiers.TypeISBN13), Value: "9780141036144"},
			{Type: string(identifiers.TypeASIN), Value: "B00TEST123"},
		},
		URL:              pointerutil.String("https://example.com/book"),
		ReleaseDate:      &released,
		Publisher:        &models.Publisher{Name: "Full Press"},
		Language:         pointerutil.String("fr"),
		Abridged:         pointerutil.Bool(true),
		ReadingDirection: pointerutil.String(models.ReadingDirectionRTL),
		Chapters:         c.chapters,
	}
}

// clearedBook is a Book whose every field a user cleared in Edit.
func clearedBook() *models.Book {
	manual := models.DataSourceManual
	return &models.Book{
		Title:             "Full Title",
		SubtitleSource:    &manual,
		DescriptionSource: &manual,
		AuthorSource:      manual,
		SeriesSource:      &manual,
		GenreSource:       &manual,
		TagSource:         &manual,
	}
}

// clearedFile is a File of c's at path whose every field a user cleared.
func clearedFile(c clearedCase, path string) *models.File {
	manual := models.DataSourceManual
	return &models.File{
		FileType: c.fileType, FileRole: models.FileRoleMain, Filepath: path,
		NarratorSource:         &manual,
		IdentifierSource:       &manual,
		URLSource:              &manual,
		ReleaseDateSource:      &manual,
		PublisherSource:        &manual,
		ChapterSource:          &manual,
		LanguageSource:         &manual,
		AbridgedSource:         &manual,
		ReadingDirectionSource: &manual,
	}
}

func clearedCases() []clearedCase {
	pageChapters := func(starts ...int) []*models.Chapter {
		var chapters []*models.Chapter
		for i, start := range starts {
			chapters = append(chapters, &models.Chapter{Title: "Part " + string(rune('A'+i)), SortOrder: i, StartPage: pointerutil.Int(start)})
		}
		return chapters
	}
	timeChapters := []*models.Chapter{
		{Title: "Part A", SortOrder: 0, StartTimestampMs: new(int64)},
		{Title: "Part B", SortOrder: 1, StartTimestampMs: ptrInt64(1000)},
	}
	epubSource := func(t *testing.T, dir string) string {
		return testgen.GenerateEPUB(t, dir, "source.epub", testgen.EPUBOptions{Title: "Source"})
	}
	epubFields := []string{
		"subtitle", "description", "authors", "series", "genres", "tags",
		"publisher", "release date", "url", "language", "identifiers",
	}
	return []clearedCase{
		{
			name: "EPUB", fileType: models.FileTypeEPUB, delivered: models.FileTypeEPUB,
			fields: epubFields, source: epubSource, parse: epub.Parse,
		},
		{
			name: "EPUB as KePub", fileType: models.FileTypeEPUB, delivered: models.FileTypeKePub,
			fields: epubFields, source: epubSource, parse: epub.Parse,
		},
		{
			name: "EPUB as AZW3", fileType: models.FileTypeEPUB, delivered: models.FileTypeAZW3,
			fields: []string{"description", "authors", "genres", "publisher", "release date", "language", "identifiers"},
			source: epubSource, parse: mobi.Parse,
		},
		{
			name: "CBZ", fileType: models.FileTypeCBZ, delivered: models.FileTypeCBZ,
			fields: []string{
				"description", "authors", "series", "genres", "tags", "publisher", "release date",
				"url", "language", "reading direction", "identifiers", "chapters",
			},
			source: func(t *testing.T, dir string) string {
				return testgen.GenerateCBZ(t, dir, "source.cbz", testgen.CBZOptions{Title: "Source", PageCount: 3})
			},
			chapters: pageChapters(0, 2),
			parse:    cbz.Parse,
		},
		{
			name: "PDF", fileType: models.FileTypePDF, delivered: models.FileTypePDF,
			fields: []string{"description", "authors", "tags", "language", "reading direction", "chapters"},
			source: func(t *testing.T, dir string) string {
				return testgen.GeneratePDF(t, dir, "source.pdf", testgen.PDFOptions{PageCount: 3})
			},
			chapters: pageChapters(0, 1),
			parse:    pdf.Parse,
			serial:   true,
		},
		{
			name: "AZW3", fileType: models.FileTypeAZW3, delivered: models.FileTypeAZW3,
			fields: []string{"description", "authors", "genres", "publisher", "release date", "language", "identifiers"},
			source: func(t *testing.T, dir string) string {
				return testgen.GenerateMOBI(t, dir, "source.azw3", testgen.KF8Sample(testgen.MOBIKindKF8))
			},
			parse: mobi.Parse,
		},
		{
			name: "M4B", fileType: models.FileTypeM4B, delivered: models.FileTypeM4B,
			fields: []string{
				"subtitle", "description", "authors", "narrators", "series", "genres", "tags", "publisher",
				"release date", "url", "language", "abridged", "identifiers", "chapters",
			},
			source: func(t *testing.T, dir string) string {
				testgen.SkipIfNoFFmpeg(t)
				return testgen.GenerateM4B(t, dir, "source.m4b", testgen.M4BOptions{Duration: 2})
			},
			chapters: timeChapters,
			parse:    mp4.Parse,
		},
		{
			name: "MP3", fileType: models.FileTypeMP3, delivered: models.FileTypeMP3,
			// Its subtitle comes from Shisho alone, and a scan doesn't read it.
			fields: []string{
				"description", "authors", "narrators", "series", "genres", "tags", "publisher",
				"release date", "url", "language", "identifiers", "chapters",
			},
			source: func(t *testing.T, dir string) string {
				path, _ := writeSourceMP3(t, dir, "source.mp3", nil, 100)
				return path
			},
			chapters: timeChapters,
			parse:    mp3.Parse,
		},
	}
}

// generateClearedCase writes file, whose source is srcPath, delivered as
// c's File Type, and reads it back.
func generateClearedCase(t *testing.T, c clearedCase, srcPath string, book *models.Book, file *models.File) *mediafile.ParsedMetadata {
	t.Helper()
	gen, err := filegen.GeneratorFor(c.fileType, c.delivered)
	require.NoError(t, err)
	destPath := filepath.Join(t.TempDir(), "out."+c.delivered)
	require.NoError(t, gen.Generate(context.Background(), srcPath, destPath, book, file))
	meta, err := c.parse(destPath)
	require.NoError(t, err)
	return meta
}

// A field the user cleared stays out of a download, though the file it is
// made from holds it: the file is written with every field set, then
// written again with every field cleared. One Shisho never read stays as
// the file has it.
func TestGenerate_ClearedFieldsStayCleared(t *testing.T) { //nolint:paralleltest // the PDF case holds PDFium
	for _, c := range clearedCases() {
		t.Run(c.name, func(t *testing.T) {
			if !c.serial {
				t.Parallel()
			}
			// The full file is written by the File's own generator, as a
			// download of a book with every field set would be.
			dir := t.TempDir()
			source := c.source(t, dir)
			fullGen, err := filegen.GeneratorFor(c.fileType, c.fileType)
			require.NoError(t, err)
			fullPath := filepath.Join(dir, "full."+c.fileType)
			require.NoError(t, fullGen.Generate(context.Background(), source, fullPath, fullClearedBook(), fullClearedFile(c, source)))
			if c.fileType == c.delivered {
				full, err := c.parse(fullPath)
				require.NoError(t, err)
				for _, field := range c.fields {
					require.True(t, clearedFieldPresent[field](full), "the full %s holds its %s", c.name, field)
				}
			}

			t.Run("cleared", func(t *testing.T) {
				meta := generateClearedCase(t, c, fullPath, clearedBook(), clearedFile(c, fullPath))
				for _, field := range c.fields {
					assert.False(t, clearedFieldPresent[field](meta), "the cleared %s came back", field)
				}
				assert.Equal(t, "Full Title", meta.Title)
			})

			t.Run("never read", func(t *testing.T) {
				file := &models.File{FileType: c.fileType, FileRole: models.FileRoleMain, Filepath: fullPath}
				meta := generateClearedCase(t, c, fullPath, &models.Book{Title: "Full Title"}, file)
				assert.Equal(t, "Full description.", meta.Description)
				require.NotNil(t, meta.Language)
				assert.Equal(t, "fr", *meta.Language)
			})
		})
	}
}

// Clearing one field leaves out only that one.
func TestGenerate_ClearingOneFieldKeepsTheRest(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	c := clearedCases()[0]
	source := c.source(t, dir)
	fullPath := filepath.Join(dir, "full.epub")
	gen, err := filegen.GeneratorFor(models.FileTypeEPUB, models.FileTypeEPUB)
	require.NoError(t, err)
	require.NoError(t, gen.Generate(context.Background(), source, fullPath, fullClearedBook(), fullClearedFile(c, source)))

	book := fullClearedBook()
	book.Description = nil
	book.DescriptionSource = pointerutil.String(models.DataSourceManual)
	meta := generateClearedCase(t, c, fullPath, book, fullClearedFile(c, fullPath))
	assert.Empty(t, meta.Description)
	for _, field := range c.fields {
		if field != "description" {
			assert.True(t, clearedFieldPresent[field](meta), "the %s stays", field)
		}
	}
}

func ptrInt64(v int64) *int64 { return &v }

// A scan reads a file's imprint over its publisher, so the publisher
// Shisho writes replaces both. With no publisher in Shisho, both stay.
func TestGenerate_PublisherReplacesImprint(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		fileType string
		source   func(t *testing.T, dir string) string
		parse    func(path string) (*mediafile.ParsedMetadata, error)
	}{
		{
			name: "EPUB", fileType: models.FileTypeEPUB, parse: epub.Parse,
			source: func(t *testing.T, dir string) string {
				return testgen.GenerateEPUB(t, dir, "source.epub", testgen.EPUBOptions{
					Title: "Source", Publisher: "Old Press", Imprint: "Old Imprint",
				})
			},
		},
		{
			name: "CBZ", fileType: models.FileTypeCBZ, parse: cbz.Parse,
			source: func(t *testing.T, dir string) string {
				return testgen.GenerateCBZ(t, dir, "source.cbz", testgen.CBZOptions{
					Title: "Source", HasComicInfo: true, Publisher: "Old Press", Imprint: "Old Imprint",
				})
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			source := c.source(t, t.TempDir())
			generate := func(t *testing.T, publisher *models.Publisher) *mediafile.ParsedMetadata {
				t.Helper()
				gen, err := filegen.GeneratorFor(c.fileType, c.fileType)
				require.NoError(t, err)
				destPath := filepath.Join(t.TempDir(), "out."+c.fileType)
				file := &models.File{FileType: c.fileType, FileRole: models.FileRoleMain, Filepath: source, Publisher: publisher}
				require.NoError(t, gen.Generate(context.Background(), source, destPath, &models.Book{Title: "Title"}, file))
				meta, err := c.parse(destPath)
				require.NoError(t, err)
				return meta
			}

			t.Run("set", func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, "New Press", generate(t, &models.Publisher{Name: "New Press"}).Publisher)
			})
			t.Run("never read", func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, "Old Imprint", generate(t, nil).Publisher)
			})
		})
	}
}
