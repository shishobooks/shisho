package plugins

import (
	"context"
	"fmt"
	"slices"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
)

// Resolve the entire collection before deleting anything. Aliases and Primary
// Names compare by resource identity; an unsuccessful lookup must not turn
// a partial result into an attributed collection.
//
// A Person is credited once per role: names that resolve to one Person (a
// different case, an Alias) are one entry, kept where it first appears, as
// the book edit form stores them. Repeats are dropped before the delete,
// since the unique index would refuse the second row only after the stored
// ones were gone, and would let a second roleless row through, as it treats
// NULL roles as distinct. The comparison drops them on both sides, so
// repeating a stored author is no change. Stored rows that repeat a credit
// lose only the repeats, which changes neither the collection nor its source.
func (h *handler) applyAuthors(ctx context.Context, book *models.Book, proposed []mediafile.ParsedAuthor, attr applyAttribution, log logger.Logger) error {
	all := make([]*models.Author, 0, len(proposed))
	for _, entry := range proposed {
		if entry.Name == "" {
			continue
		}
		person, err := h.enrich.personFinder.FindOrCreatePerson(ctx, entry.Name, book.LibraryID)
		if err != nil {
			return errors.Wrap(err, "failed to resolve author")
		}
		var role *string
		if entry.Role != "" {
			role = &entry.Role
		}
		all = append(all, &models.Author{BookID: book.ID, PersonID: person.ID, Person: person, Role: role})
	}
	resolved := uniqueCredits(all)
	for i, author := range resolved {
		author.SortOrder = i + 1
	}
	stored := uniqueCredits(book.Authors)
	same := slices.EqualFunc(stored, resolved, func(a, b *models.Author) bool { return creditOf(a) == creditOf(b) })
	if same && (len(resolved) > 0 || emptySlotSettled(&book.AuthorSource)) {
		return h.deleteRepeatedAuthors(ctx, book, stored)
	}
	if !same {
		if err := h.enrich.relStore.DeleteAuthors(ctx, book.ID); err != nil {
			return errors.Wrap(err, "failed to delete authors")
		}
		for _, author := range resolved {
			if err := h.enrich.relStore.CreateAuthor(ctx, author); err != nil {
				return errors.Wrap(err, "failed to create author")
			}
			if h.enrich.searchIndexer != nil && !slices.ContainsFunc(book.Authors, func(old *models.Author) bool { return old.PersonID == author.PersonID }) {
				if err := h.enrich.searchIndexer.IndexPerson(ctx, author.Person); err != nil {
					log.Warn("failed to index author", logger.Data{"error": err.Error()})
				}
			}
		}
	}
	// A complete clear leaves a protected empty collection (see
	// clearedSource).
	book.AuthorSource = *collectionSource(len(resolved), attr.sourceFor("authors"))
	if err := h.enrich.bookStore.UpdateBook(ctx, book, []string{"author_source"}); err != nil {
		return errors.Wrap(err, "failed to update author source")
	}
	return nil
}

// deleteRepeatedAuthors deletes the book's author rows that are not in
// unique, in one statement, so the rows that stay are never missing. Those
// keep their sort order, which may leave a gap, as the scan's does.
func (h *handler) deleteRepeatedAuthors(ctx context.Context, book *models.Book, unique []*models.Author) error {
	if len(unique) == len(book.Authors) {
		return nil
	}
	var repeated []int
	for _, a := range book.Authors {
		if !slices.Contains(unique, a) {
			repeated = append(repeated, a.ID)
		}
	}
	return errors.Wrap(h.enrich.relStore.DeleteAuthorsByID(ctx, book.ID, repeated), "failed to delete repeated authors")
}

// authorCredit identifies an author entry: a Person in a role, where no role
// and an empty role are the same.
type authorCredit struct {
	personID int
	role     string
}

func creditOf(a *models.Author) authorCredit {
	return authorCredit{personID: a.PersonID, role: roleValue(a.Role)}
}

// uniqueCredits keeps the first author entry for each credit, in order.
func uniqueCredits(authors []*models.Author) []*models.Author {
	seen := make(map[authorCredit]struct{}, len(authors))
	unique := make([]*models.Author, 0, len(authors))
	for _, a := range authors {
		if _, dup := seen[creditOf(a)]; dup {
			continue
		}
		seen[creditOf(a)] = struct{}{}
		unique = append(unique, a)
	}
	return unique
}

func roleValue(role *string) string {
	if role == nil {
		return ""
	}
	return *role
}

func (h *handler) applyGenres(ctx context.Context, book *models.Book, proposed []string, attr applyAttribution, log logger.Logger) error {
	old := make(map[int]struct{}, len(book.BookGenres))
	for _, entry := range book.BookGenres {
		old[entry.GenreID] = struct{}{}
	}
	resolved := make(map[int]*models.Genre, len(proposed))
	for _, name := range proposed {
		if name == "" {
			continue
		}
		genre, err := h.enrich.genreFinder.FindOrCreateGenre(ctx, name, book.LibraryID)
		if err != nil {
			return errors.Wrap(err, "failed to resolve genre")
		}
		resolved[genre.ID] = genre
	}
	ids := make(map[int]struct{}, len(resolved))
	for id := range resolved {
		ids[id] = struct{}{}
	}
	same := equalIntSets(old, ids)
	if same && (len(resolved) > 0 || emptySlotSettled(book.GenreSource)) {
		return nil
	}
	if !same {
		if err := h.enrich.relStore.DeleteBookGenres(ctx, book.ID); err != nil {
			return errors.Wrap(err, "failed to delete genres")
		}
		for id, genre := range resolved {
			if err := h.enrich.relStore.CreateBookGenre(ctx, &models.BookGenre{BookID: book.ID, GenreID: id}); err != nil {
				return errors.Wrap(err, "failed to create book genre")
			}
			if _, attached := old[id]; !attached && h.enrich.searchIndexer != nil {
				if err := h.enrich.searchIndexer.IndexGenre(ctx, genre); err != nil {
					log.Warn("failed to index genre", logger.Data{"error": err.Error()})
				}
			}
		}
	}
	book.GenreSource = collectionSource(len(resolved), attr.sourceFor("genres"))
	if err := h.enrich.bookStore.UpdateBook(ctx, book, []string{"genre_source"}); err != nil {
		return errors.Wrap(err, "failed to update genre source")
	}
	return nil
}

func (h *handler) applyTags(ctx context.Context, book *models.Book, proposed []string, attr applyAttribution, log logger.Logger) error {
	old := make(map[int]struct{}, len(book.BookTags))
	for _, entry := range book.BookTags {
		old[entry.TagID] = struct{}{}
	}
	resolved := make(map[int]*models.Tag, len(proposed))
	for _, name := range proposed {
		if name == "" {
			continue
		}
		tag, err := h.enrich.tagFinder.FindOrCreateTag(ctx, name, book.LibraryID)
		if err != nil {
			return errors.Wrap(err, "failed to resolve tag")
		}
		resolved[tag.ID] = tag
	}
	ids := make(map[int]struct{}, len(resolved))
	for id := range resolved {
		ids[id] = struct{}{}
	}
	same := equalIntSets(old, ids)
	if same && (len(resolved) > 0 || emptySlotSettled(book.TagSource)) {
		return nil
	}
	if !same {
		if err := h.enrich.relStore.DeleteBookTags(ctx, book.ID); err != nil {
			return errors.Wrap(err, "failed to delete tags")
		}
		for id, tag := range resolved {
			if err := h.enrich.relStore.CreateBookTag(ctx, &models.BookTag{BookID: book.ID, TagID: id}); err != nil {
				return errors.Wrap(err, "failed to create book tag")
			}
			if _, attached := old[id]; !attached && h.enrich.searchIndexer != nil {
				if err := h.enrich.searchIndexer.IndexTag(ctx, tag); err != nil {
					log.Warn("failed to index tag", logger.Data{"error": err.Error()})
				}
			}
		}
	}
	book.TagSource = collectionSource(len(resolved), attr.sourceFor("tags"))
	if err := h.enrich.bookStore.UpdateBook(ctx, book, []string{"tag_source"}); err != nil {
		return errors.Wrap(err, "failed to update tag source")
	}
	return nil
}

// The caller flushes narrator_source with the other file-level columns.
// Names that resolve to one Person are one narrator, as in applyAuthors.
func (h *handler) applyNarrators(ctx context.Context, libraryID int, file *models.File, proposed []string, attr applyAttribution, log logger.Logger) (bool, error) {
	resolved := make([]*models.Narrator, 0, len(proposed))
	seen := make(map[int]struct{}, len(proposed))
	for _, name := range proposed {
		if name == "" {
			continue
		}
		person, err := h.enrich.personFinder.FindOrCreatePerson(ctx, name, libraryID)
		if err != nil {
			return false, errors.Wrap(err, "failed to resolve narrator")
		}
		if _, dup := seen[person.ID]; dup {
			continue
		}
		seen[person.ID] = struct{}{}
		resolved = append(resolved, &models.Narrator{FileID: file.ID, PersonID: person.ID, Person: person, SortOrder: len(resolved) + 1})
	}
	same := slices.EqualFunc(file.Narrators, resolved, func(a, b *models.Narrator) bool { return a.PersonID == b.PersonID })
	if same && (len(resolved) > 0 || emptySlotSettled(file.NarratorSource)) {
		return false, nil
	}
	if !same {
		if _, err := h.enrich.bookStore.DeleteNarratorsForFile(ctx, file.ID); err != nil {
			return false, errors.Wrap(err, "failed to delete narrators")
		}
		for _, narrator := range resolved {
			if err := h.enrich.bookStore.CreateNarrator(ctx, narrator); err != nil {
				return false, errors.Wrap(err, "failed to create narrator")
			}
			if h.enrich.searchIndexer != nil && !slices.ContainsFunc(file.Narrators, func(old *models.Narrator) bool { return old.PersonID == narrator.PersonID }) {
				if err := h.enrich.searchIndexer.IndexPerson(ctx, narrator.Person); err != nil {
					log.Warn("failed to index narrator", logger.Data{"error": err.Error()})
				}
			}
		}
	}
	file.NarratorSource = collectionSource(len(resolved), attr.sourceFor("narrators"))
	return true, nil
}

// collectionSource is the source a collection of length entries is stored
// with: an empty one, a complete clear, leaves a protected empty collection.
func collectionSource(length int, source string) *string {
	if length == 0 {
		return clearedSource()
	}
	return &source
}

// sameSeriesMembership reports whether two memberships attach the same Series
// at the same Series Number group. The group is atomic (ADR 0005), so start,
// end, and unit all take part in identity.
func sameSeriesMembership(a, b *models.BookSeries) bool {
	return a.SeriesID == b.SeriesID &&
		equalFloatPointers(a.SeriesNumber, b.SeriesNumber) &&
		equalFloatPointers(a.SeriesNumberEnd, b.SeriesNumberEnd) &&
		equalStringPointers(a.SeriesNumberUnit, b.SeriesNumberUnit)
}

func equalFloatPointers(a, b *float64) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func equalStringPointers(a, b *string) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// applySeries replaces the book's ordered Series memberships when the resolved
// collection differs from the stored one, and attributes books.series_source
// from the submitted intent. Series identity is resolved through
// FindOrCreateSeries, so an Alias of an attached Series is the same
// membership. The source passed to FindOrCreateSeries only concerns the Series
// name and is unchanged here; never read Series.NameSource as membership
// provenance.
func (h *handler) applySeries(ctx context.Context, book *models.Book, entries []SeriesEntry, attr applyAttribution) error {
	resolved := make([]*models.BookSeries, 0, len(entries))
	seen := make(map[int]struct{}, len(entries))
	for _, entry := range entries {
		seriesRecord, err := h.enrich.relStore.FindOrCreateSeries(ctx, entry.Name, book.LibraryID, attr.pluginSource)
		if err != nil {
			return errors.Wrap(err, "failed to resolve series")
		}
		// Duplicates are known only after resolution, since an Alias and its
		// Primary Name are one Series. A rejected apply may therefore have
		// already created a Series resource; the orphan is harmless.
		if _, dup := seen[seriesRecord.ID]; dup {
			return errcodes.ValidationError(fmt.Sprintf("series %q is listed more than once", seriesRecord.Name))
		}
		seen[seriesRecord.ID] = struct{}{}
		bs := &models.BookSeries{BookID: book.ID, SeriesID: seriesRecord.ID, Series: seriesRecord, SortOrder: len(resolved) + 1}
		if entry.Number != nil {
			bs.SeriesNumber = entry.Number
			bs.SeriesNumberEnd = entry.NumberEnd
			bs.SeriesNumberUnit = entry.SeriesNumberUnit
		}
		resolved = append(resolved, bs)
	}

	same := slices.EqualFunc(book.BookSeries, resolved, sameSeriesMembership)
	if same && (len(resolved) > 0 || emptySlotSettled(book.SeriesSource)) {
		return nil
	}
	if !same {
		if err := h.enrich.relStore.DeleteBookSeries(ctx, book.ID); err != nil {
			return errors.Wrap(err, "failed to delete series")
		}
		for _, bs := range resolved {
			if err := h.enrich.relStore.CreateBookSeries(ctx, bs); err != nil {
				return errors.Wrap(err, "failed to create book series")
			}
		}
		book.BookSeries = resolved
	}
	book.SeriesSource = collectionSource(len(resolved), attr.sourceFor("series"))
	if err := h.enrich.bookStore.UpdateBook(ctx, book, []string{"series_source"}); err != nil {
		return errors.Wrap(err, "failed to update series source")
	}
	return nil
}
