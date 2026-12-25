package people

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/aliases"
	"github.com/shishobooks/shisho/pkg/database"
	"github.com/shishobooks/shisho/pkg/delivery"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/merge"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/orphanguard"
	"github.com/shishobooks/shisho/pkg/sortname"
	"github.com/shishobooks/shisho/pkg/sortspec"
	"github.com/uptrace/bun"
)

type RetrievePersonOptions struct {
	ID        *int
	Name      *string
	LibraryID *int
}

type ListPeopleOptions struct {
	Limit      *int
	Offset     *int
	LibraryID  *int
	LibraryIDs []int // Filter by multiple library IDs (for access control)
	ListID     *int  // Filter to authors of a book on this list
	// MainFileRules keeps only people who author a book with a main file
	// one of these rules delivers (delivery.BooksWithMainFiles). Nil means
	// no filter; an empty list matches no one.
	MainFileRules []delivery.Rule
	Search        *string
	Sort          []sortspec.SortLevel // Defaults to name ascending

	includeTotal bool
}

// personSortFields are the sort fields the person list accepts.
var personSortFields = sortspec.ResourceFields{
	sortspec.FieldName:              "p.sort_name",
	sortspec.FieldAuthoredBookCount: "(SELECT COUNT(DISTINCT a.book_id) FROM authors a WHERE a.person_id = p.id)",
	sortspec.FieldNarratedFileCount: "(SELECT COUNT(*) FROM narrators n WHERE n.person_id = p.id)",
	sortspec.FieldDateAdded:         "p.created_at",
}

var defaultPeopleSort = []sortspec.SortLevel{{Field: sortspec.FieldName, Direction: sortspec.DirAsc}}

type UpdatePersonOptions struct {
	Columns []string
}

type Service struct {
	db *bun.DB
}

func NewService(db *bun.DB) *Service {
	return &Service{db}
}

func (svc *Service) CreatePerson(ctx context.Context, person *models.Person) error {
	now := time.Now()
	if person.CreatedAt.IsZero() {
		person.CreatedAt = now
	}
	person.UpdatedAt = person.CreatedAt

	// Generate sort name if not provided
	if person.SortName == "" {
		person.SortName = sortname.ForPerson(person.Name)
		person.SortNameSource = models.DataSourceFilepath // Auto-generated
	}
	// Ensure source is set if not already
	if person.SortNameSource == "" {
		person.SortNameSource = models.DataSourceFilepath
	}

	_, err := svc.db.
		NewInsert().
		Model(person).
		Returning("*").
		Exec(ctx)
	return errors.WithStack(err)
}

func (svc *Service) RetrievePerson(ctx context.Context, opts RetrievePersonOptions) (*models.Person, error) {
	person := &models.Person{}

	q := svc.db.
		NewSelect().
		Model(person)

	if opts.ID != nil {
		q = q.Where("p.id = ?", *opts.ID)
	}
	if opts.Name != nil {
		// Case-insensitive match
		q = q.Where("p.name = ? COLLATE NOCASE", *opts.Name)
	}
	if opts.LibraryID != nil {
		q = q.Where("p.library_id = ?", *opts.LibraryID)
	}

	err := q.Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errcodes.NotFound("Person")
		}
		return nil, errors.WithStack(err)
	}

	return person, nil
}

// FindOrCreatePerson finds an existing person or creates a new one (case-insensitive match).
func (svc *Service) FindOrCreatePerson(ctx context.Context, name string, libraryID int) (*models.Person, error) {
	// Pinned inside an import, so orphan cleanup doesn't delete it before
	// the import links it.
	return orphanguard.Resolve(ctx, orphanguard.Person, func() (*models.Person, error) {
		return svc.findOrCreatePerson(ctx, name, libraryID)
	}, func(v *models.Person) int { return v.ID })
}

func (svc *Service) findOrCreatePerson(ctx context.Context, name string, libraryID int) (*models.Person, error) {
	// Normalize the name by trimming whitespace
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("person name cannot be empty")
	}

	person, err := svc.RetrievePerson(ctx, RetrievePersonOptions{
		Name:      &name,
		LibraryID: &libraryID,
	})
	if err == nil {
		return person, nil
	}
	if !errors.Is(err, errcodes.NotFound("Person")) {
		return nil, err
	}

	// Check aliases
	if resourceID, aliasErr := aliases.FindResourceIDByAlias(ctx, svc.db, aliases.PersonConfig, name, libraryID); aliasErr == nil {
		return svc.RetrievePerson(ctx, RetrievePersonOptions{ID: &resourceID})
	}

	// Create new person
	person = &models.Person{
		LibraryID:      libraryID,
		Name:           name,
		SortName:       sortname.ForPerson(name),
		SortNameSource: models.DataSourceFilepath,
	}
	// Another request may have created the same person between the lookup
	// and the insert; fetch that row instead.
	err = svc.CreatePerson(ctx, person)
	return database.RetrieveOnUniqueViolation(person, err, func() (*models.Person, error) {
		return svc.RetrievePerson(ctx, RetrievePersonOptions{
			Name:      &name,
			LibraryID: &libraryID,
		})
	})
}

func (svc *Service) ListPeople(ctx context.Context, opts ListPeopleOptions) ([]*models.Person, error) {
	p, _, err := svc.listPeopleWithTotal(ctx, opts)
	return p, errors.WithStack(err)
}

func (svc *Service) ListPeopleWithTotal(ctx context.Context, opts ListPeopleOptions) ([]*models.Person, int, error) {
	opts.includeTotal = true
	return svc.listPeopleWithTotal(ctx, opts)
}

func (svc *Service) listPeopleWithTotal(ctx context.Context, opts ListPeopleOptions) ([]*models.Person, int, error) {
	var people []*models.Person
	var total int64
	var err error

	q := svc.db.
		NewSelect().
		Model(&people)

	if opts.LibraryID != nil {
		q = q.Where("p.library_id = ?", *opts.LibraryID)
	}
	if len(opts.LibraryIDs) > 0 {
		q = q.Where("p.library_id IN (?)", bun.List(opts.LibraryIDs))
	}
	// Both filters apply to the same book, so an author shown for a list
	// has a deliverable book on it, not one book on the list and another
	// deliverable elsewhere.
	if opts.ListID != nil || opts.MainFileRules != nil {
		authored := svc.db.NewSelect().TableExpr("authors AS a").Column("a.person_id")
		if opts.ListID != nil {
			authored = authored.Where("a.book_id IN (SELECT book_id FROM list_books WHERE list_id = ?)", *opts.ListID)
		}
		if opts.MainFileRules != nil {
			authored = authored.Where("a.book_id IN (?)", delivery.BooksWithMainFiles(svc.db, opts.MainFileRules))
		}
		q = q.Where("p.id IN (?)", authored)
	}
	// Search using FTS5
	if opts.Search != nil && *opts.Search != "" {
		ftsQuery := buildFTSPrefixQuery(*opts.Search)
		if ftsQuery != "" {
			q = q.Where("p.id IN (SELECT person_id FROM persons_fts WHERE persons_fts MATCH ?)", ftsQuery)
		}
	}
	sortLevels := opts.Sort
	if len(sortLevels) == 0 {
		sortLevels = defaultPeopleSort
	}
	for _, clause := range personSortFields.OrderClauses(sortLevels, "p.id") {
		q = q.OrderExpr(clause.Expression)
	}
	if opts.Limit != nil {
		q = q.Limit(int64(*opts.Limit))
	}
	if opts.Offset != nil {
		q = q.Offset(int64(*opts.Offset))
	}

	if opts.includeTotal {
		total, err = q.ScanAndCount(ctx)
	} else {
		err = q.Scan(ctx)
	}
	if err != nil {
		return nil, 0, errors.WithStack(err)
	}

	return people, int(total), nil
}

func (svc *Service) UpdatePerson(ctx context.Context, person *models.Person, opts UpdatePersonOptions) error {
	if len(opts.Columns) == 0 {
		return nil
	}

	now := time.Now()
	person.UpdatedAt = now
	columns := append(opts.Columns, "updated_at")

	_, err := svc.db.
		NewUpdate().
		Model(person).
		Column(columns...).
		WherePK().
		Exec(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errcodes.NotFound("Person")
		}
		return errors.WithStack(err)
	}
	return nil
}

// DeletePerson deletes a person and all their associations. Every book the
// person authored gets author_source = manual and every file the person
// narrated gets narrator_source = manual first, whatever the prior source was
// and even when other people remain, the same state the Edit form leaves
// after removing them. The delete is a deliberate user action, so an
// ordinary Scan must not bring the person back from a sidecar or the file,
// while Refresh all metadata and Reset to file metadata still may
// (ADR 0006). Only this service path is supported.
//
// Returns the IDs of the books the person authored plus the books that own
// a file the person narrated, each once, so the caller can recompute their
// review state after the transaction commits.
func (svc *Service) DeletePerson(ctx context.Context, personID int) ([]int, error) {
	var affectedBookIDs []int
	err := svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		var err error
		affectedBookIDs, err = personBookIDs(ctx, tx, personID)
		if err != nil {
			return err
		}

		// Stamp the owners before the join rows that identify them are gone.
		_, err = tx.NewUpdate().
			Model((*models.Book)(nil)).
			Set("author_source = ?", models.DataSourceManual).
			Where("b.id IN (?)", tx.NewSelect().
				Model((*models.Author)(nil)).
				Column("a.book_id").
				Where("a.person_id = ?", personID)).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		_, err = tx.NewUpdate().
			Model((*models.File)(nil)).
			Set("narrator_source = ?", models.DataSourceManual).
			Where("f.id IN (?)", tx.NewSelect().
				Model((*models.Narrator)(nil)).
				Column("n.file_id").
				Where("n.person_id = ?", personID)).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		// Delete authors associations
		_, err = tx.NewDelete().
			Model((*models.Author)(nil)).
			Where("person_id = ?", personID).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		// Delete narrators associations
		_, err = tx.NewDelete().
			Model((*models.Narrator)(nil)).
			Where("person_id = ?", personID).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		// Delete the person
		_, err = tx.NewDelete().
			Model((*models.Person)(nil)).
			Where("id = ?", personID).
			Exec(ctx)
		return errors.WithStack(err)
	})
	if err != nil {
		return nil, err
	}
	return affectedBookIDs, nil
}

// GetAuthoredBooks returns all books authored by this person.
func (svc *Service) GetAuthoredBooks(ctx context.Context, personID int) ([]*models.Book, error) {
	var books []*models.Book

	err := svc.db.NewSelect().
		Model(&books).
		Distinct().
		Join("INNER JOIN authors a ON a.book_id = b.id").
		Where("a.person_id = ?", personID).
		Order("b.title ASC").
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	return books, nil
}

// GetNarratedFiles returns all files narrated by this person.
func (svc *Service) GetNarratedFiles(ctx context.Context, personID int) ([]*models.File, error) {
	var files []*models.File

	err := svc.db.NewSelect().
		Model(&files).
		Relation("Book").
		Join("INNER JOIN narrators n ON n.file_id = f.id").
		Where("n.person_id = ?", personID).
		Order("f.filepath ASC").
		Scan(ctx)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	return files, nil
}

// GetNarratedFilesPaginated returns a paginated list of files narrated by this person.
func (svc *Service) GetNarratedFilesPaginated(ctx context.Context, personID, limit, offset int) ([]*models.File, int, error) {
	var files []*models.File

	total, err := svc.db.NewSelect().
		Model(&files).
		Relation("Book").
		Relation("Book.Authors", func(sq *bun.SelectQuery) *bun.SelectQuery {
			return sq.Order("a.sort_order ASC")
		}).
		Relation("Book.Authors.Person").
		Join("INNER JOIN narrators n ON n.file_id = f.id").
		Where("n.person_id = ?", personID).
		Order("f.filepath ASC").
		Limit(int64(limit)).
		Offset(int64(offset)).
		ScanAndCount(ctx)
	if err != nil {
		return nil, 0, errors.WithStack(err)
	}

	return files, int(total), nil
}

// GetAuthoredBookCount returns the count of books authored by this person.
// A person has an author row per role on a book, so it counts distinct books.
func (svc *Service) GetAuthoredBookCount(ctx context.Context, personID int) (int, error) {
	var count int
	err := svc.db.NewSelect().
		Model((*models.Author)(nil)).
		ColumnExpr("COUNT(DISTINCT a.book_id)").
		Where("a.person_id = ?", personID).
		Scan(ctx, &count)
	return count, errors.WithStack(err)
}

// GetNarratedFileCount returns the count of files narrated by this person.
func (svc *Service) GetNarratedFileCount(ctx context.Context, personID int) (int, error) {
	count, err := svc.db.NewSelect().
		Model((*models.Narrator)(nil)).
		Where("person_id = ?", personID).
		Count(ctx)
	return int(count), errors.WithStack(err)
}

// personBookIDs returns the IDs of the books the person authored plus the
// books that own a file the person narrated, each once.
func personBookIDs(ctx context.Context, db bun.IDB, personID int) ([]int, error) {
	var bookIDs []int
	// UNION removes duplicates, so a book the person both authored and
	// narrated appears once. Raw SQL because bun parenthesizes each side of a
	// Union, which SQLite rejects.
	err := db.NewRaw(`
		SELECT a.book_id FROM authors AS a WHERE a.person_id = ?
		UNION
		SELECT f.book_id FROM narrators AS n
		INNER JOIN files AS f ON f.id = n.file_id
		WHERE n.person_id = ?`, personID, personID).
		Scan(ctx, &bookIDs)
	return bookIDs, errors.WithStack(err)
}

// MergePeople merges sourcePerson into targetPerson (moves all associations,
// transfers aliases, deletes source).
//
// A Person cannot be merged into itself. Where the source and the target
// already author the same Book in the same role, or narrate the same File,
// the source's row is dropped instead of re-pointed, so the merge never
// violates ux_authors_book_person_role or ux_narrators_file_person and never
// lists the target twice.
func (svc *Service) MergePeople(ctx context.Context, targetID, sourceID int) error {
	if targetID == sourceID {
		return merge.SelfMergeError("person")
	}

	return svc.db.RunInTx(ctx, &sql.TxOptions{}, func(ctx context.Context, tx bun.Tx) error {
		// Drop the source's author rows that duplicate one of the target's.
		// IS compares NULL roles as equal; the unique index does not, so a
		// generic author would otherwise be listed twice.
		_, err := tx.NewDelete().
			Model((*models.Author)(nil)).
			Where("a.person_id = ?", sourceID).
			Where("EXISTS (SELECT 1 FROM authors AS t WHERE t.person_id = ? AND t.book_id = a.book_id AND t.role IS a.role)", targetID).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		// Drop the source's narrator rows for Files the target also narrates.
		_, err = tx.NewDelete().
			Model((*models.Narrator)(nil)).
			Where("n.person_id = ?", sourceID).
			Where("EXISTS (SELECT 1 FROM narrators AS t WHERE t.person_id = ? AND t.file_id = n.file_id)", targetID).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		// Update all authors from source to target
		_, err = tx.NewUpdate().
			Model((*models.Author)(nil)).
			Set("person_id = ?", targetID).
			Where("person_id = ?", sourceID).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		// Update all narrators from source to target
		_, err = tx.NewUpdate().
			Model((*models.Narrator)(nil)).
			Set("person_id = ?", targetID).
			Where("person_id = ?", sourceID).
			Exec(ctx)
		if err != nil {
			return errors.WithStack(err)
		}

		if err := aliases.TransferAliasesOnMerge(ctx, tx, aliases.PersonConfig, sourceID, targetID); err != nil {
			return err
		}

		// Delete the source person
		_, err = tx.NewDelete().
			Model((*models.Person)(nil)).
			Where("id = ?", sourceID).
			Exec(ctx)
		return errors.WithStack(err)
	})
}

// CleanupOrphanedPeople deletes people with no authors or narrators and
// returns the IDs of deleted people. Callers must pass the returned IDs to
// searchService.DeleteFromPersonIndex to keep persons_fts in sync —
// persons_fts is a virtual FTS5 table not tied to persons via foreign keys,
// so it is not cleaned up automatically.
func (svc *Service) CleanupOrphanedPeople(ctx context.Context) ([]int, error) {
	deletedIDs := []int{}
	// What an import has found or created and not linked yet is left
	// alone (orphanguard).
	err := orphanguard.Exclude(svc.db, orphanguard.Person, func(pinned []int) error {
		q := svc.db.NewDelete().
			Model((*models.Person)(nil)).
			Where("id NOT IN (SELECT DISTINCT person_id FROM authors)").
			Where("id NOT IN (SELECT DISTINCT person_id FROM narrators)")
		if len(pinned) > 0 {
			q = q.Where("id NOT IN (?)", bun.List(pinned))
		}
		return q.Returning("id").Scan(ctx, &deletedIDs)
	})
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return deletedIDs, nil
}

// buildFTSPrefixQuery builds an FTS5 query for prefix/typeahead search.
// It sanitizes the input to prevent FTS5 injection and appends a wildcard.
func buildFTSPrefixQuery(input string) string {
	const maxQueryLength = 100

	// Trim and limit length
	input = strings.TrimSpace(input)
	if len(input) > maxQueryLength {
		input = input[:maxQueryLength]
	}
	if input == "" {
		return ""
	}

	// Escape double quotes (used for phrase matching in FTS5)
	input = strings.ReplaceAll(input, `"`, `""`)

	// Wrap in double quotes and add prefix wildcard: "query"*
	return `"` + input + `"*`
}
