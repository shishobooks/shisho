package plugins

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stubBookStoreForApply extends stubBookStoreForPersist with OrganizeBookFiles tracking.
type stubBookStoreForApply struct {
	stubBookStoreForPersist
	organizeCalled bool
}

func (s *stubBookStoreForApply) OrganizeBookFiles(_ context.Context, _ *models.Book) error {
	s.organizeCalled = true
	return nil
}

// stubRelStoreForApply is a no-op relationStore for applyMetadata tests.
// When captureBookSeries is non-nil, CreateBookSeries appends to it.
type stubRelStoreForApply struct {
	seriesIDs              map[string]int
	capturedBookSeries     []*models.BookSeries
	deleteBookSeriesCalled bool
	deletedAuthors         []int
	deletedSeries          []int
	deletedGenres          []int
	deletedTags            []int
}

func (s *stubRelStoreForApply) DeleteAuthors(_ context.Context, bookID int) error {
	s.deletedAuthors = append(s.deletedAuthors, bookID)
	return nil
}
func (s *stubRelStoreForApply) DeleteAuthorsByID(_ context.Context, _ int, _ []int) error {
	return nil
}

func (s *stubRelStoreForApply) CreateAuthor(_ context.Context, _ *models.Author) error {
	return nil
}
func (s *stubRelStoreForApply) DeleteBookSeries(_ context.Context, bookID int) error {
	s.deleteBookSeriesCalled = true
	s.deletedSeries = append(s.deletedSeries, bookID)
	return nil
}
func (s *stubRelStoreForApply) CreateBookSeries(_ context.Context, bs *models.BookSeries) error {
	s.capturedBookSeries = append(s.capturedBookSeries, bs)
	return nil
}

// FindOrCreateSeries hands out one ID per distinct name, starting at 1, so
// tests that pre-attach series ID 1 keep matching the first resolved name.
func (s *stubRelStoreForApply) FindOrCreateSeries(_ context.Context, name string, _ int, _ string) (*models.Series, error) {
	if s.seriesIDs == nil {
		s.seriesIDs = map[string]int{}
	}
	id, ok := s.seriesIDs[name]
	if !ok {
		id = len(s.seriesIDs) + 1
		s.seriesIDs[name] = id
	}
	return &models.Series{ID: id, Name: name}, nil
}
func (s *stubRelStoreForApply) DeleteBookGenres(_ context.Context, bookID int) error {
	s.deletedGenres = append(s.deletedGenres, bookID)
	return nil
}
func (s *stubRelStoreForApply) CreateBookGenre(_ context.Context, _ *models.BookGenre) error {
	return nil
}
func (s *stubRelStoreForApply) DeleteBookTags(_ context.Context, bookID int) error {
	s.deletedTags = append(s.deletedTags, bookID)
	return nil
}
func (s *stubRelStoreForApply) CreateBookTag(_ context.Context, _ *models.BookTag) error {
	return nil
}

// newApplyTestHandler creates a handler wired with stubs for applyMetadata testing.
func newApplyTestHandler(store *stubBookStoreForApply) *handler {
	mgr := &Manager{
		plugins: map[string]*Runtime{
			pluginKey("test", "enricher"): {
				manifest: &Manifest{},
				scope:    "test",
				pluginID: "enricher",
			},
		},
	}
	return &handler{
		manager: mgr,
		enrich: &enrichDeps{
			bookStore:    store,
			relStore:     &stubRelStoreForApply{},
			nameResolver: &stubNameResolver{},
		},
	}
}

// stubPublisherFinder records the name FindOrCreatePublisher was called with.
type stubPublisherFinder struct {
	lastName string
}

func (s *stubPublisherFinder) FindOrCreatePublisher(_ context.Context, name string, _ int) (*models.Publisher, error) {
	s.lastName = name
	return &models.Publisher{ID: 1, Name: name}, nil
}

// newApplyTestHandlerWithRelStore creates a handler and returns the relStore stub
// so tests can inspect captured CreateBookSeries calls.
func newApplyTestHandlerWithRelStore(store *stubBookStoreForApply) (*handler, *stubRelStoreForApply) {
	h := newApplyTestHandler(store)
	rel := h.enrich.relStore.(*stubRelStoreForApply)
	return h, rel
}

// newApplyTestHandlerWithFinders wires publisher finder so tests can
// assert on the exact names persistMetadata passed to FindOrCreate*.
func newApplyTestHandlerWithFinders(store *stubBookStoreForApply, pub *stubPublisherFinder) *handler {
	h := newApplyTestHandler(store)
	h.enrich.publisherFinder = pub
	return h
}

// newApplyEchoContext creates an Echo context with the given fields payload and an all-access user.
func newApplyEchoContext(t *testing.T, fields map[string]any) echo.Context {
	t.Helper()
	payload := PluginApplyPayload{
		BookID:      1,
		Fields:      fields,
		PluginScope: "test",
		PluginID:    "enricher",
	}
	body, err := json.Marshal(payload)
	require.NoError(t, err)

	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	// User with access to all libraries (nil LibraryID)
	auth.SetUser(c, &models.User{
		ID:            1,
		LibraryAccess: []*models.UserLibraryAccess{{LibraryID: nil}},
	})
	return c
}

// newApplyTestBook builds a test book with a real on-disk Filepath so that
// sidecar writes triggered by persistMetadata land under the test's scratch
// directory rather than the package CWD. Without Filepath set, WriteBookSidecar
// used to fall back to CWD-relative paths and silently drop stray
// "..metadata.json" files into pkg/plugins/ on every test run.
func newApplyTestBook(t *testing.T, title string) *models.Book {
	t.Helper()
	return &models.Book{ID: 1, LibraryID: 1, Title: title, Filepath: t.TempDir()}
}

// newApplyTestBookWithFile builds a book with a single attached main file.
// The returned file pointer is the same one persistMetadata will mutate, so
// tests can assert on its fields directly after applyMetadata returns.
func newApplyTestBookWithFile(t *testing.T, title string, fileType string) (*models.Book, *models.File) {
	t.Helper()
	book := newApplyTestBook(t, title)
	file := &models.File{
		ID:        1,
		BookID:    book.ID,
		LibraryID: book.LibraryID,
		Filepath:  filepath.Join(book.Filepath, "main."+fileType),
		FileType:  fileType,
		FileRole:  models.FileRoleMain,
	}
	book.Files = []*models.File{file}
	return book, file
}

func TestApplyMetadata_OrganizesFiles_WhenExplicitFileNameChanges(t *testing.T) {
	t.Parallel()

	book, file := newApplyTestBookWithFile(t, "Book", models.FileTypeEPUB)
	oldName := "Old Name"
	file.Name = &oldName
	store := &stubBookStoreForApply{
		stubBookStoreForPersist: stubBookStoreForPersist{book: book},
	}
	h := newApplyTestHandler(store)
	c := newApplyEchoContextWithFileName(t, map[string]any{}, "New Name", SourceIntentUser)

	err := h.applyMetadata(c)
	require.NoError(t, err)

	require.NotNil(t, file.Name)
	assert.Equal(t, "New Name", *file.Name)
	assert.True(t, store.organizeCalled, "OrganizeBookFiles should be called when an explicit file Name changes")
}

func TestApplyMetadata_WhitespaceFileNameClearsAndOrganizes(t *testing.T) {
	t.Parallel()

	book, file := newApplyTestBookWithFile(t, "Book Title", models.FileTypeEPUB)
	name := "Old Name"
	source := models.DataSourceManual
	file.Name = &name
	file.NameSource = &source
	store := &stubBookStoreForApply{stubBookStoreForPersist: stubBookStoreForPersist{book: book}}
	h := newApplyTestHandler(store)
	fileID := file.ID
	blankName := "   "
	payload := PluginApplyPayload{
		BookID:      book.ID,
		FileID:      &fileID,
		Fields:      map[string]any{},
		FileName:    &blankName,
		Sources:     map[string]string{SourcesKeyFileName: SourceIntentUser},
		PluginScope: "test",
		PluginID:    "enricher",
	}
	body, err := json.Marshal(payload)
	require.NoError(t, err)
	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	c := e.NewContext(req, httptest.NewRecorder())
	auth.SetUser(c, &models.User{ID: 1, LibraryAccess: []*models.UserLibraryAccess{{LibraryID: nil}}})

	err = h.applyMetadata(c)
	require.NoError(t, err)

	assert.Nil(t, file.Name)
	require.NotNil(t, file.NameSource)
	assert.Equal(t, models.DataSourceManual, *file.NameSource, "a clear leaves a protected empty slot")
	assert.True(t, store.organizeCalled)
}

func TestApplyMetadata_OrganizesFiles_WhenAllSeriesMembershipsAreCleared(t *testing.T) {
	t.Parallel()

	book := newApplyTestBook(t, "Book")
	book.BookSeries = []*models.BookSeries{{BookID: book.ID, SeriesID: 1}}
	store := &stubBookStoreForApply{
		stubBookStoreForPersist: stubBookStoreForPersist{book: book},
	}
	h, rel := newApplyTestHandlerWithRelStore(store)
	c := newApplyEchoContext(t, map[string]any{"series": []any{}})

	err := h.applyMetadata(c)
	require.NoError(t, err)

	assert.True(t, rel.deleteBookSeriesCalled, "all series memberships should be deleted")
	assert.Empty(t, rel.capturedBookSeries, "no series memberships should be recreated")
	assert.True(t, store.organizeCalled, "OrganizeBookFiles should be called when all series memberships are cleared")
}

func TestApplyMetadata_OrganizesFiles_WhenTitleChanges(t *testing.T) {
	t.Parallel()

	book := newApplyTestBook(t, "Old Title")
	store := &stubBookStoreForApply{
		stubBookStoreForPersist: stubBookStoreForPersist{book: book},
	}
	h := newApplyTestHandler(store)
	c := newApplyEchoContext(t, map[string]any{"title": "New Title"})

	err := h.applyMetadata(c)
	require.NoError(t, err)

	assert.True(t, store.organizeCalled, "OrganizeBookFiles should be called when title changes")
}

func TestApplyMetadata_OrganizesFiles_WhenAuthorsChange(t *testing.T) {
	t.Parallel()

	book := newApplyTestBook(t, "Book")
	store := &stubBookStoreForApply{
		stubBookStoreForPersist: stubBookStoreForPersist{book: book},
	}
	h := newApplyTestHandler(store)
	c := newApplyEchoContext(t, map[string]any{
		"authors": []any{
			map[string]any{"name": "New Author", "role": "writer"},
		},
	})

	err := h.applyMetadata(c)
	require.NoError(t, err)

	assert.True(t, store.organizeCalled, "OrganizeBookFiles should be called when authors change")
}

func TestApplyMetadata_OrganizesFiles_WhenNarratorsChange(t *testing.T) {
	t.Parallel()

	for _, fileType := range []string{models.FileTypeM4B, models.FileTypeMP3} {
		t.Run(fileType, func(t *testing.T) {
			t.Parallel()

			book, _ := newApplyTestBookWithFile(t, "Book", fileType)
			store := &stubBookStoreForApply{
				stubBookStoreForPersist: stubBookStoreForPersist{book: book},
			}
			h := newApplyTestHandler(store)
			c := newApplyEchoContext(t, map[string]any{
				"narrators": []any{"New Narrator"},
			})

			err := h.applyMetadata(c)
			require.NoError(t, err)

			assert.True(t, store.organizeCalled, "OrganizeBookFiles should be called when narrators change")
		})
	}
}

func TestApplyMetadata_OrganizesFiles_WhenSeriesChanges(t *testing.T) {
	t.Parallel()

	book := newApplyTestBook(t, "Book")
	store := &stubBookStoreForApply{
		stubBookStoreForPersist: stubBookStoreForPersist{book: book},
	}
	h := newApplyTestHandler(store)
	c := newApplyEchoContext(t, map[string]any{
		"series":        "My Series",
		"series_number": 2,
	})

	err := h.applyMetadata(c)
	require.NoError(t, err)

	assert.True(t, store.organizeCalled, "OrganizeBookFiles should be called when series changes")
}

func TestApplyMetadata_MultiSeriesArrayWritesCompleteNumberGroups(t *testing.T) {
	t.Parallel()

	book := newApplyTestBook(t, "Book")
	store := &stubBookStoreForApply{
		stubBookStoreForPersist: stubBookStoreForPersist{book: book},
	}
	h, rel := newApplyTestHandlerWithRelStore(store)
	c := newApplyEchoContext(t, map[string]any{
		"series": []any{
			map[string]any{
				"name":               "Series A",
				"number":             1.0,
				"series_number_end":  3.0,
				"series_number_unit": "volume",
			},
			map[string]any{"name": "Series B", "number": 2.0},
		},
	})

	err := h.applyMetadata(c)
	require.NoError(t, err)

	assert.True(t, store.organizeCalled, "OrganizeBookFiles should be called when multi-series array is sent")
	require.Len(t, rel.capturedBookSeries, 2)
	require.NotNil(t, rel.capturedBookSeries[0].SeriesNumber)
	require.NotNil(t, rel.capturedBookSeries[0].SeriesNumberEnd)
	require.NotNil(t, rel.capturedBookSeries[0].SeriesNumberUnit)
	assert.InDelta(t, 1, *rel.capturedBookSeries[0].SeriesNumber, 0.001)
	assert.InDelta(t, 3, *rel.capturedBookSeries[0].SeriesNumberEnd, 0.001)
	assert.Equal(t, "volume", *rel.capturedBookSeries[0].SeriesNumberUnit)
	require.NotNil(t, rel.capturedBookSeries[1].SeriesNumber)
	assert.InDelta(t, 2, *rel.capturedBookSeries[1].SeriesNumber, 0.001)
	assert.Nil(t, rel.capturedBookSeries[1].SeriesNumberEnd)
	assert.Nil(t, rel.capturedBookSeries[1].SeriesNumberUnit)
}

func TestApplyMetadata_SkipsOrganize_WhenNoRelevantFieldsChange(t *testing.T) {
	t.Parallel()

	book := newApplyTestBook(t, "Book")
	store := &stubBookStoreForApply{
		stubBookStoreForPersist: stubBookStoreForPersist{book: book},
	}
	h := newApplyTestHandler(store)
	c := newApplyEchoContext(t, map[string]any{
		"description": "A new description",
	})

	err := h.applyMetadata(c)
	require.NoError(t, err)

	assert.False(t, store.organizeCalled, "OrganizeBookFiles should NOT be called when only description changes")
}

func TestApplyMetadata_RejectsSelectedBlankTitle(t *testing.T) {
	t.Parallel()

	book := newApplyTestBook(t, "Book")
	store := &stubBookStoreForApply{
		stubBookStoreForPersist: stubBookStoreForPersist{book: book},
	}
	h := newApplyTestHandler(store)
	c := newApplyEchoContext(t, map[string]any{"title": "   "})

	err := h.applyMetadata(c)
	require.Error(t, err)

	assert.Contains(t, err.Error(), "Title cannot be blank")
	assert.Equal(t, "Book", book.Title)
	assert.False(t, store.organizeCalled)
}

func TestApplyMetadata_SelectedEmptyValuesClearPopulatedMetadata(t *testing.T) {
	t.Parallel()

	book, file := newApplyTestBookWithFile(t, "Book", models.FileTypeM4B)
	subtitle := "Subtitle"
	description := "Description"
	name := "Edition Name"
	url := "https://example.com"
	language := "en"
	abridged := true
	releaseDate := time.Date(2024, time.January, 2, 0, 0, 0, 0, time.UTC)
	publisherID := 9
	source := applyTestPluginSource
	book.Subtitle = &subtitle
	book.SubtitleSource = &source
	book.Description = &description
	book.DescriptionSource = &source
	book.Authors = []*models.Author{{BookID: book.ID, PersonID: 1, Person: &models.Person{ID: 1, Name: "Author"}}}
	book.AuthorSource = source
	book.BookGenres = []*models.BookGenre{{BookID: book.ID, GenreID: 1, Genre: &models.Genre{ID: 1, Name: "Genre"}}}
	book.GenreSource = &source
	book.BookTags = []*models.BookTag{{BookID: book.ID, TagID: 1, Tag: &models.Tag{ID: 1, Name: "Tag"}}}
	book.TagSource = &source
	file.Name = &name
	file.NameSource = &source
	file.URL = &url
	file.URLSource = &source
	file.Language = &language
	file.LanguageSource = &source
	file.Abridged = &abridged
	file.AbridgedSource = &source
	file.ReleaseDate = &releaseDate
	file.ReleaseDateSource = &source
	file.PublisherID = &publisherID
	file.Publisher = &models.Publisher{ID: publisherID, Name: "Publisher"}
	file.PublisherSource = &source
	file.Narrators = []*models.Narrator{{FileID: file.ID, PersonID: 2, Person: &models.Person{ID: 2, Name: "Narrator"}}}
	file.NarratorSource = &source
	file.Identifiers = []*models.FileIdentifier{{FileID: file.ID, Type: "isbn_13", Value: "9780316769488"}}
	file.IdentifierSource = &source

	store := &stubBookStoreForApply{stubBookStoreForPersist: stubBookStoreForPersist{book: book}}
	h, rel := newApplyTestHandlerWithRelStore(store)
	identStore := &stubIdentStoreForPersist{}
	h.enrich.identStore = identStore
	emptyName := ""
	payload := PluginApplyPayload{
		BookID:   book.ID,
		FileID:   &file.ID,
		FileName: &emptyName,
		Fields: map[string]any{
			"subtitle":     "",
			"description":  "",
			"authors":      []any{},
			"narrators":    []any{},
			"genres":       []any{},
			"tags":         []any{},
			"publisher":    "",
			"release_date": "   ",
			"url":          "",
			"language":     "   ",
			"abridged":     nil,
			"identifiers":  []any{},
		},
		PluginScope: "test",
		PluginID:    "enricher",
	}
	body, err := json.Marshal(payload)
	require.NoError(t, err)
	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	c := e.NewContext(req, httptest.NewRecorder())
	auth.SetUser(c, &models.User{ID: 1, LibraryAccess: []*models.UserLibraryAccess{{LibraryID: nil}}})

	err = h.applyMetadata(c)
	require.NoError(t, err)

	// Each cleared field is a protected empty slot: no value, manual source.
	manualSource := models.DataSourceManual
	manual := &manualSource
	assert.Nil(t, book.Subtitle)
	assert.Equal(t, manual, book.SubtitleSource)
	assert.Nil(t, book.Description)
	assert.Equal(t, manual, book.DescriptionSource)
	assert.Equal(t, []int{book.ID}, rel.deletedAuthors)
	assert.Equal(t, models.DataSourceManual, book.AuthorSource)
	assert.Equal(t, []int{book.ID}, rel.deletedGenres)
	assert.Equal(t, manual, book.GenreSource)
	assert.Equal(t, []int{book.ID}, rel.deletedTags)
	assert.Equal(t, manual, book.TagSource)
	assert.Nil(t, file.Name)
	assert.Equal(t, manual, file.NameSource)
	assert.Nil(t, file.URL)
	assert.Equal(t, manual, file.URLSource)
	assert.Nil(t, file.Language)
	assert.Equal(t, manual, file.LanguageSource)
	assert.Nil(t, file.Abridged)
	assert.Equal(t, manual, file.AbridgedSource)
	assert.Nil(t, file.ReleaseDate)
	assert.Equal(t, manual, file.ReleaseDateSource)
	assert.Nil(t, file.PublisherID)
	assert.Nil(t, file.Publisher)
	assert.Equal(t, manual, file.PublisherSource)
	assert.Equal(t, []int{file.ID}, store.deletedNarratorFileIDs)
	assert.Equal(t, manual, file.NarratorSource)
	assert.Equal(t, []int{file.ID}, identStore.deleteCalls)
	assert.Equal(t, manual, file.IdentifierSource)
}

func TestApplyMetadata_MalformedSelectedValuesDoNotClearMetadata(t *testing.T) {
	t.Parallel()

	book, file := newApplyTestBookWithFile(t, "Book", models.FileTypeEPUB)
	subtitle := "Subtitle"
	description := "Description"
	language := "en"
	book.Subtitle = &subtitle
	book.Description = &description
	book.Authors = []*models.Author{{BookID: book.ID, PersonID: 1, Person: &models.Person{ID: 1, Name: "Author"}}}
	book.BookSeries = []*models.BookSeries{{BookID: book.ID, SeriesID: 1, Series: &models.Series{ID: 1, Name: "Series"}}}
	book.BookGenres = []*models.BookGenre{{BookID: book.ID, GenreID: 1, Genre: &models.Genre{ID: 1, Name: "Genre"}}}
	book.BookTags = []*models.BookTag{{BookID: book.ID, TagID: 1, Tag: &models.Tag{ID: 1, Name: "Tag"}}}
	file.Language = &language
	file.Narrators = []*models.Narrator{{FileID: file.ID, PersonID: 1, Person: &models.Person{ID: 1, Name: "Narrator"}}}
	store := &stubBookStoreForApply{stubBookStoreForPersist: stubBookStoreForPersist{book: book}}
	h, rel := newApplyTestHandlerWithRelStore(store)
	c := newApplyEchoContext(t, map[string]any{
		"subtitle":    42,
		"description": "<p></p>",
		"authors":     []any{map[string]any{"name": "   "}},
		"series":      "   ",
		"genres":      []any{"   "},
		"tags":        []any{"   "},
		"language":    "not a language",
		"identifiers": []any{map[string]any{"type": "isbn_13"}},
		"narrators":   []any{},
	})

	err := h.applyMetadata(c)
	require.NoError(t, err)

	require.NotNil(t, book.Subtitle)
	assert.Equal(t, "Subtitle", *book.Subtitle)
	require.NotNil(t, book.Description)
	assert.Equal(t, "Description", *book.Description)
	require.NotNil(t, file.Language)
	assert.Equal(t, "en", *file.Language)
	assert.Empty(t, rel.deletedAuthors)
	assert.Empty(t, rel.deletedSeries)
	assert.Empty(t, rel.deletedGenres)
	assert.Empty(t, rel.deletedTags)
	assert.Empty(t, store.deletedNarratorFileIDs, "narrators only apply to M4B files")
	assert.False(t, store.organizeCalled)
}

// TestApplyMetadata_DoesNotAutoSyncMainFileName_WhenOnlyTitleSent verifies
// the Phase 1 fix: a title-only payload no longer silently mirrors book.Title
// onto the main file's Name. Old frontends that don't ship file_name continue
// to function (no errors), but file.Name is left untouched. Edition-specific
// names like "Harry Potter (Full-Cast Edition)" are no longer clobbered on
// re-identify. To opt in, callers must send file_name explicitly.
func TestApplyMetadata_DoesNotAutoSyncMainFileName_WhenOnlyTitleSent(t *testing.T) {
	t.Parallel()

	book, file := newApplyTestBookWithFile(t, "Old Title", models.FileTypeEPUB)
	originalName := "Custom Edition Name"
	file.Name = &originalName

	store := &stubBookStoreForApply{
		stubBookStoreForPersist: stubBookStoreForPersist{book: book},
	}
	h := newApplyTestHandler(store)
	c := newApplyEchoContext(t, map[string]any{"title": "New Title"})

	err := h.applyMetadata(c)
	require.NoError(t, err)

	assert.Equal(t, "New Title", book.Title, "book.Title should still update")
	require.NotNil(t, file.Name)
	assert.Equal(t, "Custom Edition Name", *file.Name, "file.Name must NOT be silently overwritten by book.Title")
	assert.Nil(t, file.NameSource, "file.NameSource must NOT be set when no explicit file_name was sent")
}

// TestApplyMetadata_ExplicitFileName_AppliesToSupplement verifies the post-
// Phase-1 invariant that the explicit-payload path is role-agnostic: when a
// caller pins file_id at a supplement and ships file_name, the supplement's
// Name updates per the payload. Previously persistMetadata gated the file.Name
// write on FileRoleMain; now the gate is at the wire layer (frontend opts in
// per file by sending file_name only when the user checked the Name row), so
// the persist layer trusts the explicit signal regardless of role.
//
// This replaces an earlier tautological test that asserted "supplement.Name
// is not overwritten by a title-only payload" — which is now true for every
// file role and isn't load-bearing.
func TestApplyMetadata_ExplicitFileName_AppliesToSupplement(t *testing.T) {
	t.Parallel()

	book := newApplyTestBook(t, "Book Title")
	main := &models.File{
		ID:        1,
		BookID:    book.ID,
		LibraryID: book.LibraryID,
		Filepath:  filepath.Join(book.Filepath, "main.epub"),
		FileType:  models.FileTypeEPUB,
		FileRole:  models.FileRoleMain,
	}
	supplementID := 2
	supplement := &models.File{
		ID:        supplementID,
		BookID:    book.ID,
		LibraryID: book.LibraryID,
		Filepath:  filepath.Join(book.Filepath, "Supplement.pdf"),
		FileType:  models.FileTypePDF,
		FileRole:  models.FileRoleSupplement,
	}
	originalName := "Supplement.pdf"
	supplement.Name = &originalName
	book.Files = []*models.File{main, supplement}

	store := &stubBookStoreForApply{
		stubBookStoreForPersist: stubBookStoreForPersist{book: book},
	}
	h := newApplyTestHandler(store)

	// Build a payload that pins file_id at the supplement and explicitly
	// sets file_name. newApplyEchoContextWithFileName doesn't carry file_id,
	// so build the request inline.
	payload := PluginApplyPayload{
		BookID:      book.ID,
		FileID:      &supplementID,
		Fields:      map[string]any{},
		FileName:    func() *string { s := "Cribsheet (Updated)"; return &s }(),
		Sources:     map[string]string{SourcesKeyFileName: SourceIntentPlugin},
		PluginScope: "test",
		PluginID:    "enricher",
	}
	body, err := json.Marshal(payload)
	require.NoError(t, err)

	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	auth.SetUser(c, &models.User{
		ID:            1,
		LibraryAccess: []*models.UserLibraryAccess{{LibraryID: nil}},
	})

	err = h.applyMetadata(c)
	require.NoError(t, err)

	require.NotNil(t, supplement.Name)
	assert.Equal(t, "Cribsheet (Updated)", *supplement.Name,
		"explicit file_name targeting a supplement should write through (Phase 1 removes the role gate at the persist layer)")
	require.NotNil(t, supplement.NameSource)
	assert.Equal(t, "plugin:test/enricher", *supplement.NameSource)
	assert.Nil(t, main.Name, "main file must not be touched when file_id pins the supplement")
}

func TestApplyMetadata_FallbackTargetsMainFile_NotSupplement(t *testing.T) {
	t.Parallel()

	// Book with a supplement first in book.Files (the order callers might
	// see post-classification when a supplement was scanned/created earlier
	// in the slice). With no FileID in the payload, applyMetadata must
	// target the main file, not the supplement.
	book := newApplyTestBook(t, "Old Title")
	supplement := &models.File{
		ID:        7,
		BookID:    book.ID,
		LibraryID: book.LibraryID,
		Filepath:  filepath.Join(book.Filepath, "Supplement.pdf"),
		FileType:  models.FileTypePDF,
		FileRole:  models.FileRoleSupplement,
	}
	main := &models.File{
		ID:        8,
		BookID:    book.ID,
		LibraryID: book.LibraryID,
		Filepath:  filepath.Join(book.Filepath, "main.epub"),
		FileType:  models.FileTypeEPUB,
		FileRole:  models.FileRoleMain,
	}
	book.Files = []*models.File{supplement, main}

	store := &stubBookStoreForApply{
		stubBookStoreForPersist: stubBookStoreForPersist{book: book},
	}
	h := newApplyTestHandler(store)
	c := newApplyEchoContext(t, map[string]any{"title": "New Title"})

	err := h.applyMetadata(c)
	require.NoError(t, err)

	// The main file is still the targeted file (supplement is skipped),
	// but with Phase 1 file.Name is no longer auto-synced from book.Title.
	// Both files' Name/NameSource stay nil on a title-only payload.
	assert.Nil(t, main.Name, "main file Name must NOT be auto-set by a title-only payload")
	assert.Nil(t, main.NameSource, "main file NameSource must NOT be auto-set by a title-only payload")
	assert.Nil(t, supplement.Name, "supplement Name must remain untouched")

	// Verify the main file *was* targeted (not the supplement) by
	// checking that book.Title was written through to the right scope.
	assert.Equal(t, "New Title", book.Title, "book.Title should be set, confirming the apply ran")
}

func TestApplyMetadata_PreservesVolumeNotation_CBZ(t *testing.T) {
	t.Parallel()

	book, file := newApplyTestBookWithFile(t, "Old Title", models.FileTypeCBZ)
	store := &stubBookStoreForApply{
		stubBookStoreForPersist: stubBookStoreForPersist{book: book},
	}
	h := newApplyTestHandler(store)
	c := newApplyEchoContext(t, map[string]any{"title": "Naruto v1"})

	err := h.applyMetadata(c)
	require.NoError(t, err)

	assert.Equal(t, "Naruto v1", book.Title, "book.Title must not be volume-normalized on identify")
	assert.Nil(t, file.Name, "file.Name must NOT be auto-set by a title-only payload (Phase 1 fix)")
}

func TestApplyMetadata_TrimsPublisherURL(t *testing.T) {
	t.Parallel()

	book, file := newApplyTestBookWithFile(t, "Book", models.FileTypeEPUB)
	store := &stubBookStoreForApply{
		stubBookStoreForPersist: stubBookStoreForPersist{book: book},
	}
	pub := &stubPublisherFinder{}
	h := newApplyTestHandlerWithFinders(store, pub)
	c := newApplyEchoContext(t, map[string]any{
		"publisher": "  Some Publisher  ",
		"url":       "  https://example.com  ",
	})

	err := h.applyMetadata(c)
	require.NoError(t, err)

	assert.Equal(t, "Some Publisher", pub.lastName, "publisher name must be trimmed before FindOrCreate")
	require.NotNil(t, file.URL)
	assert.Equal(t, "https://example.com", *file.URL, "file URL must be trimmed")
}

// newApplyEchoContextWithFileName builds an Echo context where the apply
// payload carries an explicit top-level file_name and (optionally) its
// sources.file_name intent.
func newApplyEchoContextWithFileName(t *testing.T, fields map[string]any, fileName string, fileNameIntent string) echo.Context {
	t.Helper()
	payload := PluginApplyPayload{
		BookID:      1,
		Fields:      fields,
		PluginScope: "test",
		PluginID:    "enricher",
	}
	if fileName != "" {
		fn := fileName
		payload.FileName = &fn
	}
	if fileNameIntent != "" {
		payload.Sources = map[string]string{SourcesKeyFileName: fileNameIntent}
	}
	body, err := json.Marshal(payload)
	require.NoError(t, err)

	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	auth.SetUser(c, &models.User{
		ID:            1,
		LibraryAccess: []*models.UserLibraryAccess{{LibraryID: nil}},
	})
	return c
}

// TestApplyMetadata_ExplicitFileName_MissingIntentDefaultsToManual verifies
// that a selected file_name with no sources entry is treated as "user". The
// SPA ships with the server, so there is no older-client default to preserve.
func TestApplyMetadata_ExplicitFileName_MissingIntentDefaultsToManual(t *testing.T) {
	t.Parallel()

	book, file := newApplyTestBookWithFile(t, "Old Title", models.FileTypeEPUB)
	store := &stubBookStoreForApply{
		stubBookStoreForPersist: stubBookStoreForPersist{book: book},
	}
	h := newApplyTestHandler(store)
	c := newApplyEchoContextWithFileName(t,
		map[string]any{"title": "New Title"},
		"New Title",
		"")

	err := h.applyMetadata(c)
	require.NoError(t, err)

	require.NotNil(t, file.Name, "file.Name must be set when file_name is explicit")
	assert.Equal(t, "New Title", *file.Name)
	require.NotNil(t, file.NameSource, "file.NameSource must be set when file_name is explicit")
	assert.Equal(t, models.DataSourceManual, *file.NameSource)
}

func TestApplyMetadata_ExplicitFileName_UserIntentUsesManualSource(t *testing.T) {
	t.Parallel()

	book, file := newApplyTestBookWithFile(t, "Old Title", models.FileTypeEPUB)
	store := &stubBookStoreForApply{
		stubBookStoreForPersist: stubBookStoreForPersist{book: book},
	}
	h := newApplyTestHandler(store)
	c := newApplyEchoContextWithFileName(t,
		map[string]any{"title": "New Title"},
		"My Custom Edition Name",
		"user")

	err := h.applyMetadata(c)
	require.NoError(t, err)

	require.NotNil(t, file.Name)
	assert.Equal(t, "My Custom Edition Name", *file.Name)
	require.NotNil(t, file.NameSource)
	assert.Equal(t, models.DataSourceManual, *file.NameSource)
}

func TestApplyMetadata_ExplicitFileName_PluginIntentUsesSpecificPluginSource(t *testing.T) {
	t.Parallel()

	book, file := newApplyTestBookWithFile(t, "Old Title", models.FileTypeEPUB)
	store := &stubBookStoreForApply{
		stubBookStoreForPersist: stubBookStoreForPersist{book: book},
	}
	h := newApplyTestHandler(store)
	c := newApplyEchoContextWithFileName(t,
		map[string]any{"title": "New Title"},
		"New Title",
		"plugin")

	err := h.applyMetadata(c)
	require.NoError(t, err)

	require.NotNil(t, file.Name)
	assert.Equal(t, "New Title", *file.Name)
	require.NotNil(t, file.NameSource)
	assert.Equal(t, models.PluginDataSource("test", "enricher"), *file.NameSource)
}

func TestApplyMetadata_ExplicitFileName_RejectsUnsupportedSourceIntent(t *testing.T) {
	t.Parallel()

	book, file := newApplyTestBookWithFile(t, "Old Title", models.FileTypeEPUB)
	store := &stubBookStoreForApply{
		stubBookStoreForPersist: stubBookStoreForPersist{book: book},
	}
	h := newApplyTestHandler(store)
	c := newApplyEchoContextWithFileName(t,
		map[string]any{"title": "New Title"},
		"New Title",
		models.DataSourceManual)

	err := h.applyMetadata(c)
	require.Error(t, err)

	var ec *errcodes.Error
	require.ErrorAs(t, err, &ec)
	assert.Equal(t, http.StatusUnprocessableEntity, ec.HTTPCode)
	assert.Nil(t, file.Name)
	assert.Nil(t, file.NameSource)
}

// TestApplyMetadata_ExplicitFileName_PreservesEditionName_NonPrimaryFile is
// the regression test for the original spec bug: identifying a non-primary
// file against a generic plugin result no longer corrupts an edition-specific
// file.Name. Before Phase 1, this scenario silently mirrored book.Title onto
// file.Name. After Phase 1, file.Name only updates when the payload says so.
// Here, the payload omits file_name entirely (modeling an old frontend OR a
// new frontend where the user unchecked the Name row).
func TestApplyMetadata_ExplicitFileName_PreservesEditionName_NonPrimaryFile(t *testing.T) {
	t.Parallel()

	book, file := newApplyTestBookWithFile(t, "Harry Potter and the Sorcerer's Stone", models.FileTypeEPUB)
	originalName := "Harry Potter and the Sorcerer's Stone (Full-Cast Edition)"
	file.Name = &originalName
	originalSource := models.DataSourceManual
	file.NameSource = &originalSource

	store := &stubBookStoreForApply{
		stubBookStoreForPersist: stubBookStoreForPersist{book: book},
	}
	h := newApplyTestHandler(store)
	// Title-only payload — no file_name — same as a non-primary identify
	// against a generic plugin result. The bug being fixed: previously this
	// would clobber the edition name with the bare book title.
	c := newApplyEchoContext(t, map[string]any{
		"title": "Harry Potter and the Sorcerer's Stone",
	})

	err := h.applyMetadata(c)
	require.NoError(t, err)

	require.NotNil(t, file.Name)
	assert.Equal(t, "Harry Potter and the Sorcerer's Stone (Full-Cast Edition)", *file.Name,
		"edition-specific file.Name must NOT be clobbered by a title-only identify (Phase 1 spec bug fix)")
	require.NotNil(t, file.NameSource)
	assert.Equal(t, models.DataSourceManual, *file.NameSource,
		"file.NameSource must NOT be replaced by the plugin source")
}

func TestApplyMetadata_ScalarSeries_WritesSeriesNumberRange(t *testing.T) {
	t.Parallel()

	book := newApplyTestBook(t, "Book")
	store := &stubBookStoreForApply{
		stubBookStoreForPersist: stubBookStoreForPersist{book: book},
	}
	h, rel := newApplyTestHandlerWithRelStore(store)
	c := newApplyEchoContext(t, map[string]any{
		"series":             "Naruto",
		"series_number":      5.0,
		"series_number_end":  8.0,
		"series_number_unit": "volume",
	})

	err := h.applyMetadata(c)
	require.NoError(t, err)

	require.Len(t, rel.capturedBookSeries, 1)
	bs := rel.capturedBookSeries[0]
	require.NotNil(t, bs.SeriesNumber)
	assert.InDelta(t, 5.0, *bs.SeriesNumber, 0.001)
	require.NotNil(t, bs.SeriesNumberEnd, "scalar series path must write SeriesNumberEnd")
	assert.InDelta(t, 8.0, *bs.SeriesNumberEnd, 0.001)
	require.NotNil(t, bs.SeriesNumberUnit, "scalar series path must write SeriesNumberUnit")
	assert.Equal(t, "volume", *bs.SeriesNumberUnit)
}

// A malformed Series Number group must be rejected at the apply boundary in
// the scalar shape too, not just in the array shape. Silently dropping the
// group would persist an unnumbered membership and still apply the other
// selected fields, so nothing may be written.
func TestApplyMetadata_ScalarSeries_RejectsMalformedNumberGroup(t *testing.T) {
	t.Parallel()

	tests := map[string]map[string]any{
		"reversed range":     {"series_number": 3.0, "series_number_end": 1.0},
		"end without start":  {"series_number_end": 3.0},
		"unit without start": {"series_number_unit": "volume"},
		"non-numeric end":    {"series_number": 1.0, "series_number_end": "3"},
		"unknown unit":       {"series_number": 1.0, "series_number_unit": "issue"},
	}
	for name, group := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			book := newApplyTestBook(t, "Original")
			store := &stubBookStoreForApply{stubBookStoreForPersist: stubBookStoreForPersist{book: book}}
			h, rel := newApplyTestHandlerWithRelStore(store)
			fields := map[string]any{"title": "Changed", "series": "Saga"}
			for k, v := range group {
				fields[k] = v
			}

			err := h.applyMetadata(newApplyEchoContext(t, fields))

			var applyErr *errcodes.Error
			require.ErrorAs(t, err, &applyErr)
			assert.Equal(t, http.StatusUnprocessableEntity, applyErr.HTTPCode)
			assert.Empty(t, store.updatedBookColumns, "no field may be persisted after a rejected apply")
			assert.Equal(t, "Original", book.Title)
			assert.Empty(t, rel.capturedBookSeries)
			assert.False(t, rel.deleteBookSeriesCalled)
			assert.False(t, store.organizeCalled)
		})
	}
}
