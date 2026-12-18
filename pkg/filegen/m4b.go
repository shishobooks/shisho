package filegen

import (
	"context"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/shishobooks/shisho/pkg/covers"
	"github.com/shishobooks/shisho/pkg/identifiers"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp4"
)

// M4BGenerator generates M4B audiobook files with modified metadata.
type M4BGenerator struct{}

// SupportedType returns the file type this generator handles.
func (g *M4BGenerator) SupportedType() string {
	return models.FileTypeM4B
}

// Generate creates a modified M4B at destPath with updated metadata.
func (g *M4BGenerator) Generate(ctx context.Context, srcPath, destPath string, book *models.Book, file *models.File) error {
	return generateFile(ctx, g, models.FileTypeM4B, srcPath, destPath, book, file)
}

// Prepare parses the source and plans the rewrite: the new moov with its
// metadata, chapters, cover, and rebuilt chapter track, and the exact output
// size. Only the box headers and moov are read; the audio is copied by
// Write.
func (g *M4BGenerator) Prepare(ctx context.Context, src Source, book *models.Book, file *models.File) (Prepared, error) {
	if err := ctx.Err(); err != nil {
		return nil, NewGenerationError(models.FileTypeM4B, err, "context cancelled")
	}

	// Parse source file to preserve existing metadata (description, genre, chapters, etc.)
	srcMeta, err := mp4.ParseFullReaderContext(ctx, src, src.Size())
	if err != nil {
		return nil, NewGenerationError(models.FileTypeM4B, err, "failed to parse source file")
	}

	// Build new metadata from book/file models
	newMeta := g.buildMetadata(book, file, srcMeta)

	// Handle cover replacement
	if err := g.loadCover(file, newMeta); err != nil {
		return nil, NewGenerationError(models.FileTypeM4B, err, "failed to load cover image")
	}

	rewrite, err := mp4.PrepareRewrite(ctx, src, src.Size(), newMeta)
	if err != nil {
		return nil, NewGenerationError(models.FileTypeM4B, err, "failed to write file")
	}
	return &m4bPrepared{rewrite: rewrite}, nil
}

type m4bPrepared struct {
	rewrite *mp4.Rewrite
}

func (p *m4bPrepared) Size() (int64, bool) {
	return p.rewrite.Size(), true
}

// Write writes the rewritten file, copying the audio from the source.
func (p *m4bPrepared) Write(ctx context.Context, w io.Writer) error {
	if err := p.rewrite.WriteTo(ctx, w); err != nil {
		return NewGenerationError(models.FileTypeM4B, err, "failed to write file")
	}
	return nil
}

// buildMetadata constructs new Metadata from book/file models while preserving source metadata.
func (g *M4BGenerator) buildMetadata(book *models.Book, file *models.File, src *mp4.Metadata) *mp4.Metadata {
	title := file.ResolveTitle(book.Title)
	cleared := models.ClearedFieldsOf(book, file)

	meta := &mp4.Metadata{
		// From book/file model
		Title:    title,
		Subtitle: "",
		// Album tracks the book title. Audiobook players commonly use ©alb as
		// the canonical "book title" atom, so we always emit it. Series info
		// is written to ©grp + SERIES/SERIES-PART freeforms by the writer.
		Album: title,

		// Preserve from source (will be overwritten if we have new values)
		Description: src.Description,
		Comment:     src.Comment,
		Year:        src.Year,
		Copyright:   src.Copyright,
		Encoder:     src.Encoder,
		Duration:    src.Duration,
		Bitrate:     src.Bitrate,
		Chapters:    src.Chapters,
		Freeform:    maps.Clone(src.Freeform),

		// From Shisho alone, so one the user removed doesn't come back
		ReleaseDate: file.ReleaseDate,

		// Always tag as audiobook. Some source files have no stik atom,
		// which causes audiobook players to treat them as generic music.
		MediaType: 2,

		// Preserve cover from source initially (may be replaced below)
		CoverData:     src.CoverData,
		CoverMimeType: src.CoverMimeType,

		// Preserve unknown atoms for complete tag preservation
		UnknownAtoms: src.UnknownAtoms,
	}

	// Use database chapters if available, otherwise preserve source chapters,
	// unless the user deleted them
	if len(file.Chapters) > 0 {
		meta.Chapters = convertModelChaptersToMP4(file.Chapters, src.Duration)
	} else if cleared.Chapters {
		meta.Chapters = nil
	}

	// Set description from book if available. Mirror into ©cmt (Comment) too
	// so audiobook taggers/players that prefer the comment field see it.
	if book.Description != nil && *book.Description != "" {
		meta.Description = *book.Description
		meta.Comment = *book.Description
	} else if cleared.Description {
		meta.Description = ""
		meta.Comment = ""
	}

	// The source's date, when Shisho has none, is one the user removed.
	// Text that isn't a date was never Shisho's to remove.
	if file.ReleaseDate == nil && src.ReleaseDate != nil {
		meta.Year = ""
	}

	// The source's publisher stays until Shisho has read it or the user
	// removed it: Shisho used not to read every tag that holds one.
	if file.Publisher != nil {
		meta.Publisher = file.Publisher.Name
	} else if !cleared.Publisher {
		meta.Publisher = src.Publisher
	}

	// URL comes from Shisho alone, as the release date does
	if file.URL != nil {
		meta.URL = *file.URL
	}

	// A cleared language, abridged flag, or series goes from every freeform
	// atom a scan reads it from. ©grp is never carried over.
	if cleared.Language {
		delete(meta.Freeform, "com.pilabor.tone:LANGUAGE")
		delete(meta.Freeform, "com.apple.iTunes:LANGUAGE")
	}
	if cleared.Abridged {
		delete(meta.Freeform, "com.pilabor.tone:ABRIDGED")
	}
	if cleared.Series {
		delete(meta.Freeform, "com.apple.iTunes:SERIES")
		delete(meta.Freeform, "com.apple.iTunes:SERIES-PART")
	}

	// Set language from file if available
	if file.Language != nil && *file.Language != "" {
		if meta.Freeform == nil {
			meta.Freeform = make(map[string]string)
		}
		meta.Freeform["com.pilabor.tone:LANGUAGE"] = *file.Language
	}

	// Set abridged from file if available
	if file.Abridged != nil {
		if meta.Freeform == nil {
			meta.Freeform = make(map[string]string)
		}
		if *file.Abridged {
			meta.Freeform["com.pilabor.tone:ABRIDGED"] = "true"
		} else {
			meta.Freeform["com.pilabor.tone:ABRIDGED"] = "false"
		}
	}

	// Build genres from book model, or preserve source genres if none in book
	if len(book.BookGenres) > 0 {
		for _, bg := range book.BookGenres {
			if bg.Genre != nil {
				meta.Genres = append(meta.Genres, bg.Genre.Name)
			}
		}
		// Set Genre field as comma-separated for compatibility
		meta.Genre = strings.Join(meta.Genres, ", ")
	} else if !cleared.Genres {
		// Preserve source genres
		meta.Genre = src.Genre
		meta.Genres = src.Genres
	}

	// Build tags from book model, or preserve source tags if none in book
	if len(book.BookTags) > 0 {
		for _, bt := range book.BookTags {
			if bt.Tag != nil {
				meta.Tags = append(meta.Tags, bt.Tag.Name)
			}
		}
	} else if !cleared.Tags {
		// Preserve source tags
		meta.Tags = src.Tags
	}

	// Set subtitle from book model
	if book.Subtitle != nil && *book.Subtitle != "" {
		meta.Subtitle = *book.Subtitle
	}

	// Authors sorted by SortOrder
	if len(book.Authors) > 0 {
		authors := make([]*models.Author, len(book.Authors))
		copy(authors, book.Authors)
		sort.Slice(authors, func(i, j int) bool {
			return authors[i].SortOrder < authors[j].SortOrder
		})
		for _, a := range authors {
			if a.Person != nil {
				// M4B doesn't support author roles, so we just store the name
				meta.Authors = append(meta.Authors, mediafile.ParsedAuthor{
					Name: a.Person.Name,
					Role: "",
				})
			}
		}
	}

	// Narrators sorted by SortOrder (from file, not book)
	if len(file.Narrators) > 0 {
		narrators := make([]*models.Narrator, len(file.Narrators))
		copy(narrators, file.Narrators)
		sort.Slice(narrators, func(i, j int) bool {
			return narrators[i].SortOrder < narrators[j].SortOrder
		})
		for _, n := range narrators {
			if n.Person != nil {
				meta.Narrators = append(meta.Narrators, n.Person.Name)
			}
		}
	}

	// Series from book (first by SortOrder)
	if len(book.BookSeries) > 0 {
		series := make([]*models.BookSeries, len(book.BookSeries))
		copy(series, book.BookSeries)
		sort.Slice(series, func(i, j int) bool {
			return series[i].SortOrder < series[j].SortOrder
		})
		if series[0].Series != nil {
			meta.Series = series[0].Series.Name
			meta.SeriesNumber = series[0].SeriesNumber
			meta.SeriesNumberEnd = series[0].SeriesNumberEnd
		}
	}

	// The source's ISBN tag is carried over with its other freeform atoms
	// when Shisho has no ISBN. That is for one Shisho never read, so one it
	// read goes once the identifiers were changed.
	if file.IdentifiersReplaced() && slices.ContainsFunc(src.Identifiers, isISBN) {
		delete(meta.Freeform, "com.apple.iTunes:ISBN")
	}

	// Convert file identifiers to parsed identifiers for writing
	if len(file.Identifiers) > 0 {
		for _, id := range file.Identifiers {
			meta.Identifiers = append(meta.Identifiers, mediafile.ParsedIdentifier{
				Type:  id.Type,
				Value: id.Value,
			})
		}
	}

	return meta
}

func isISBN(id mediafile.ParsedIdentifier) bool {
	return id.Type == string(identifiers.TypeISBN13) || id.Type == string(identifiers.TypeISBN10)
}

// loadCover reads the cover image from the file system and sets it on the metadata.
func (g *M4BGenerator) loadCover(file *models.File, meta *mp4.Metadata) error {
	if file.CoverImageFilename == nil || *file.CoverImageFilename == "" {
		return nil
	}
	// Resolve via the file's parent dir — book.Filepath may be a synthetic
	// organized-folder path that doesn't exist on disk for root-level files.
	coverPath := covers.FileCoverPath(file)

	data, err := os.ReadFile(coverPath)
	if os.IsNotExist(err) {
		// A cover missing from disk keeps the source's embedded cover, as
		// the EPUB generator does; any other read failure is a fault.
		return nil
	}
	if err != nil {
		return err
	}

	meta.CoverData = data

	// Determine MIME type
	if file.CoverMimeType != nil && *file.CoverMimeType != "" {
		meta.CoverMimeType = *file.CoverMimeType
	} else {
		// Detect from extension
		ext := filepath.Ext(coverPath)
		switch ext {
		case ".jpg", ".jpeg":
			meta.CoverMimeType = "image/jpeg"
		case ".png":
			meta.CoverMimeType = "image/png"
		default:
			meta.CoverMimeType = "image/jpeg" // default
		}
	}

	return nil
}

// convertModelChaptersToMP4 converts database chapters to MP4 format.
// M4B doesn't support nested chapters, so only top-level chapters are used.
// duration is the total file duration, used to calculate the End time of the last chapter.
//
// Sorts by StartTimestampMs so the generated file plays chapters in temporal
// order even if the DB's SortOrder disagrees with the timestamps (e.g. a user
// reordered chapters in the UI without re-normalizing). Ties break on SortOrder
// for stability.
func convertModelChaptersToMP4(chapters []*models.Chapter, duration time.Duration) []mp4.Chapter {
	if len(chapters) == 0 {
		return nil
	}

	// Sort by StartTimestampMs (nil == 0), fall back to SortOrder for ties.
	sorted := make([]*models.Chapter, len(chapters))
	copy(sorted, chapters)
	sort.SliceStable(sorted, func(i, j int) bool {
		ai := int64(0)
		if sorted[i].StartTimestampMs != nil {
			ai = *sorted[i].StartTimestampMs
		}
		aj := int64(0)
		if sorted[j].StartTimestampMs != nil {
			aj = *sorted[j].StartTimestampMs
		}
		if ai != aj {
			return ai < aj
		}
		return sorted[i].SortOrder < sorted[j].SortOrder
	})

	result := make([]mp4.Chapter, len(sorted))
	for i, ch := range sorted {
		// Handle nil StartTimestampMs - default to 0
		start := time.Duration(0)
		if ch.StartTimestampMs != nil {
			start = time.Duration(*ch.StartTimestampMs) * time.Millisecond
		}

		// Calculate End: next chapter start or total duration
		var end time.Duration
		if i+1 < len(sorted) {
			if sorted[i+1].StartTimestampMs != nil {
				end = time.Duration(*sorted[i+1].StartTimestampMs) * time.Millisecond
			} else {
				end = duration
			}
		} else {
			end = duration
		}

		result[i] = mp4.Chapter{
			Title: ch.Title,
			Start: start,
			End:   end,
		}
	}
	return result
}
