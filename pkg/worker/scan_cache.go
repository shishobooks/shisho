package worker

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/orphanguard"
)

// PersonFinder is an interface for finding or creating persons.
type PersonFinder interface {
	FindOrCreatePerson(ctx context.Context, name string, libraryID int) (*models.Person, error)
}

// GenreFinder is an interface for finding or creating genres.
type GenreFinder interface {
	FindOrCreateGenre(ctx context.Context, name string, libraryID int) (*models.Genre, error)
}

// TagFinder is an interface for finding or creating tags.
type TagFinder interface {
	FindOrCreateTag(ctx context.Context, name string, libraryID int) (*models.Tag, error)
}

// SeriesFinder is an interface for finding or creating series.
type SeriesFinder interface {
	FindOrCreateSeries(ctx context.Context, name string, libraryID int, nameSource string) (*models.Series, error)
}

// PublisherFinder is an interface for finding or creating publishers.
type PublisherFinder interface {
	FindOrCreatePublisher(ctx context.Context, name string, libraryID int) (*models.Publisher, error)
}

// AliasLister fetches alias names for resolved resources so the cache can
// pre-populate entries for every name variant (canonical + aliases).
type AliasLister interface {
	ListPersonAliases(ctx context.Context, personID int) ([]string, error)
	ListGenreAliases(ctx context.Context, genreID int) ([]string, error)
	ListTagAliases(ctx context.Context, tagID int) ([]string, error)
	ListSeriesAliases(ctx context.Context, seriesID int) ([]string, error)
	ListPublisherAliases(ctx context.Context, publisherID int) ([]string, error)
}

// ScanCache provides thread-safe caching for entity lookups during parallel file processing.
// It uses sync.Map for cache storage and per-key mutexes to prevent duplicate concurrent DB calls.
type ScanCache struct {
	// Entity caches
	persons    *entityCache[*models.Person]
	genres     *entityCache[*models.Genre]
	tags       *entityCache[*models.Tag]
	series     *entityCache[*models.Series]
	publishers *entityCache[*models.Publisher]

	// Per-path mutexes to prevent concurrent book creation for same path
	bookPathMu sync.Map // map[string]*sync.Mutex

	// Per-book mutexes to prevent concurrent relationship updates for same book
	bookMu sync.Map // map[int]*sync.Mutex

	// Pre-loaded file lookup for fast path during batch scans.
	// Written during LoadKnownFiles at init and again via AddKnownFile in the
	// move reconciliation phase — both of which happen single-threaded before
	// the parallel worker pool starts. During the parallel scan itself the
	// map is read-only, so a regular map is safe without synchronization.
	knownFiles map[string]*models.File
	// trackOwners maps the path of each known File's Tracks other than its
	// first to the File.
	trackOwners map[string]*models.File
	// knownTracks holds the paths of every File's Tracks, loaded with
	// knownFiles and read-only after.
	knownTracks map[string]struct{}

	// movedOrphanIDs holds file IDs matched by the move reconciliation phase.
	// Written once (single-threaded) before the parallel worker pool starts,
	// then read-only during orphan cleanup. Nil means reconciliation did not run.
	movedOrphanIDs map[int]struct{}

	// movedBookIDs holds book IDs whose files were matched by the move
	// reconciliation phase. The parent scan loop merges this into its
	// booksToOrganize set so organize_file_structure runs on these books
	// after the scan (renaming folders back into the structured layout).
	movedBookIDs map[int]struct{}

	aliasLister AliasLister

	// libraryRootPaths caches the library's root paths (from
	// library.LibraryPaths) so syncBookFilepathAfterMove can enforce its
	// "don't set Book.Filepath to a library root" guard without a DB
	// lookup per call. Populated by the scan before reconciliation runs.
	// Nil means the caller should fall back to RetrieveLibrary.
	libraryRootPaths []string
}

// NewScanCache creates a new ScanCache.
func NewScanCache() *ScanCache {
	return &ScanCache{
		knownFiles: make(map[string]*models.File),
		persons: newEntityCache(orphanguard.Person,
			func(v *models.Person) int { return v.ID }, func(v *models.Person) string { return v.Name }),
		genres: newEntityCache(orphanguard.Genre,
			func(v *models.Genre) int { return v.ID }, func(v *models.Genre) string { return v.Name }),
		tags: newEntityCache(orphanguard.Tag,
			func(v *models.Tag) int { return v.ID }, func(v *models.Tag) string { return v.Name }),
		series: newEntityCache(orphanguard.Series,
			func(v *models.Series) int { return v.ID }, func(v *models.Series) string { return v.Name }),
		publishers: newEntityCache(orphanguard.Publisher,
			func(v *models.Publisher) int { return v.ID }, func(v *models.Publisher) string { return v.Name }),
	}
}

// SetAliasLister configures alias lookup so that cache misses pre-populate
// entries for the canonical name and every alias of the resolved resource.
func (c *ScanCache) SetAliasLister(lister AliasLister) {
	c.aliasLister = lister
}

// LoadKnownFiles populates the known files cache from a list of existing files.
// Replaces any previously-set knownFiles map (e.g. from NewScanCache).
func (c *ScanCache) LoadKnownFiles(files []*models.File) {
	c.knownFiles = make(map[string]*models.File, len(files))
	c.trackOwners = map[string]*models.File{}
	for _, f := range files {
		c.knownFiles[f.Filepath] = f
		for _, t := range f.Tracks {
			if t.Filepath != f.Filepath {
				c.trackOwners[t.Filepath] = f
			}
		}
	}
}

// KnownTrackOwner returns the known File one of whose Tracks other than its
// first is at path, as the File was when the Scan started, or nil.
func (c *ScanCache) KnownTrackOwner(path string) *models.File {
	return c.trackOwners[path]
}

// LoadKnownTrackPaths records the paths of the library's Tracks.
func (c *ScanCache) LoadKnownTrackPaths(paths []string) {
	c.knownTracks = make(map[string]struct{}, len(paths))
	for _, p := range paths {
		c.knownTracks[p] = struct{}{}
	}
}

// IsKnownPath reports whether path is a File's or one of its Tracks'.
func (c *ScanCache) IsKnownPath(path string) bool {
	if _, ok := c.knownFiles[path]; ok {
		return true
	}
	_, ok := c.knownTracks[path]
	return ok
}

// GetKnownFile returns a known file by path, or nil if not found.
func (c *ScanCache) GetKnownFile(path string) *models.File {
	return c.knownFiles[path]
}

// cacheKey generates a unique key for an entity based on name and library ID.
func cacheKey(name string, libraryID int) string {
	return fmt.Sprintf("%s|%d", name, libraryID)
}

// getMutex retrieves or creates a mutex for the given key.
func getMutex(mutexMap *sync.Map, key any) *sync.Mutex {
	mu, _ := mutexMap.LoadOrStore(key, &sync.Mutex{})
	return mu.(*sync.Mutex)
}

// cached is an entity a Scan found, with orphanguard.Cleanups when it was
// found, so a later file can tell whether a cleanup since may have deleted
// it.
type cached[T any] struct {
	value T
	at    uint64
}

// entityCache caches one kind of entity a Scan finds or creates by name.
type entityCache[T any] struct {
	kind    orphanguard.Kind
	entries sync.Map // map[string]cached[T]
	mu      sync.Map // map[string]*sync.Mutex, so one name is resolved once
	counted sync.Map // map[string]struct{}, the names counted
	count   atomic.Int64
	idOf    func(T) int
	nameOf  func(T) string
}

func newEntityCache[T any](kind orphanguard.Kind, idOf func(T) int, nameOf func(T) string) *entityCache[T] {
	return &entityCache[T]{kind: kind, idOf: idOf, nameOf: nameOf}
}

// load is the cached entity for key, pinned for ctx's import. One a cleanup
// may have deleted since it was found is dropped instead.
func (e *entityCache[T]) load(ctx context.Context, key string) (T, bool) {
	val, ok := e.entries.Load(key)
	if ok {
		entry := val.(cached[T])
		if orphanguard.PinCached(ctx, e.kind, e.idOf(entry.value), entry.at) {
			return entry.value, true
		}
		e.entries.CompareAndDelete(key, val)
	}
	var zero T
	return zero, false
}

// getOrCreate is the entity named name in the library, from the cache or
// from resolve, which finds or creates it. When aliases is set, the entity
// is cached under each of its alias names too.
func (e *entityCache[T]) getOrCreate(ctx context.Context, name string, libraryID int, resolve func() (T, error), aliases func(id int) ([]string, error)) (T, error) {
	key := cacheKey(name, libraryID)
	if v, ok := e.load(ctx, key); ok {
		return v, nil
	}
	mu := getMutex(&e.mu, key)
	mu.Lock()
	defer mu.Unlock()
	if v, ok := e.load(ctx, key); ok {
		return v, nil
	}
	// Read first: a cleanup while resolving then makes the entry stale
	// rather than going unnoticed.
	at := orphanguard.Cleanups(ctx)
	v, err := resolve()
	if err != nil {
		var zero T
		return zero, err
	}
	entry := cached[T]{value: v, at: at}
	e.entries.Store(key, entry)
	// A name found again after a cleanup counts once.
	if _, again := e.counted.LoadOrStore(key, struct{}{}); !again {
		e.count.Add(1)
	}
	if aliases != nil {
		if names, err := aliases(e.idOf(v)); err == nil {
			// Under its canonical name and every alias, so later lookups
			// of any variant are cache hits.
			e.entries.LoadOrStore(cacheKey(e.nameOf(v), libraryID), entry)
			for _, alias := range names {
				e.entries.LoadOrStore(cacheKey(alias, libraryID), entry)
			}
		}
	}
	return v, nil
}

// GetOrCreatePerson retrieves a person from the cache or calls the service to find/create one.
func (c *ScanCache) GetOrCreatePerson(ctx context.Context, name string, libraryID int, svc PersonFinder) (*models.Person, error) {
	var aliases func(int) ([]string, error)
	if c.aliasLister != nil {
		aliases = func(id int) ([]string, error) { return c.aliasLister.ListPersonAliases(ctx, id) }
	}
	return c.persons.getOrCreate(ctx, name, libraryID, func() (*models.Person, error) {
		return svc.FindOrCreatePerson(ctx, name, libraryID)
	}, aliases)
}

// GetOrCreateGenre retrieves a genre from the cache or calls the service to find/create one.
func (c *ScanCache) GetOrCreateGenre(ctx context.Context, name string, libraryID int, svc GenreFinder) (*models.Genre, error) {
	var aliases func(int) ([]string, error)
	if c.aliasLister != nil {
		aliases = func(id int) ([]string, error) { return c.aliasLister.ListGenreAliases(ctx, id) }
	}
	return c.genres.getOrCreate(ctx, name, libraryID, func() (*models.Genre, error) {
		return svc.FindOrCreateGenre(ctx, name, libraryID)
	}, aliases)
}

// GetOrCreateTag retrieves a tag from the cache or calls the service to find/create one.
func (c *ScanCache) GetOrCreateTag(ctx context.Context, name string, libraryID int, svc TagFinder) (*models.Tag, error) {
	var aliases func(int) ([]string, error)
	if c.aliasLister != nil {
		aliases = func(id int) ([]string, error) { return c.aliasLister.ListTagAliases(ctx, id) }
	}
	return c.tags.getOrCreate(ctx, name, libraryID, func() (*models.Tag, error) {
		return svc.FindOrCreateTag(ctx, name, libraryID)
	}, aliases)
}

// GetOrCreateSeries retrieves a series from the cache or calls the service to find/create one.
func (c *ScanCache) GetOrCreateSeries(ctx context.Context, name string, libraryID int, nameSource string, svc SeriesFinder) (*models.Series, error) {
	var aliases func(int) ([]string, error)
	if c.aliasLister != nil {
		aliases = func(id int) ([]string, error) { return c.aliasLister.ListSeriesAliases(ctx, id) }
	}
	return c.series.getOrCreate(ctx, name, libraryID, func() (*models.Series, error) {
		return svc.FindOrCreateSeries(ctx, name, libraryID, nameSource)
	}, aliases)
}

// GetOrCreatePublisher retrieves a publisher from the cache or calls the service to find/create one.
func (c *ScanCache) GetOrCreatePublisher(ctx context.Context, name string, libraryID int, svc PublisherFinder) (*models.Publisher, error) {
	var aliases func(int) ([]string, error)
	if c.aliasLister != nil {
		aliases = func(id int) ([]string, error) { return c.aliasLister.ListPublisherAliases(ctx, id) }
	}
	return c.publishers.getOrCreate(ctx, name, libraryID, func() (*models.Publisher, error) {
		return svc.FindOrCreatePublisher(ctx, name, libraryID)
	}, aliases)
}

// PersonCount returns the number of unique persons in the cache.
func (c *ScanCache) PersonCount() int { return int(c.persons.count.Load()) }

// GenreCount returns the number of unique genres in the cache.
func (c *ScanCache) GenreCount() int { return int(c.genres.count.Load()) }

// TagCount returns the number of unique tags in the cache.
func (c *ScanCache) TagCount() int { return int(c.tags.count.Load()) }

// SeriesCount returns the number of unique series in the cache.
func (c *ScanCache) SeriesCount() int { return int(c.series.count.Load()) }

// PublisherCount returns the number of unique publishers in the cache.
func (c *ScanCache) PublisherCount() int { return int(c.publishers.count.Load()) }

// LockBookPath acquires a lock for the given book path to prevent concurrent book creation.
// Multiple files in the same directory would have the same book path, so we need to serialize
// their book creation to avoid unique constraint violations.
// Returns an unlock function that must be called when done.
func (c *ScanCache) LockBookPath(path string, libraryID int) func() {
	key := cacheKey(path, libraryID)
	mu := getMutex(&c.bookPathMu, key)
	mu.Lock()
	return mu.Unlock
}

// LockBook acquires a lock for the given book ID to prevent concurrent relationship updates.
// Multiple files belonging to the same book may be processed in parallel, so we need to
// serialize their relationship updates (authors, series, genres, tags) to avoid race conditions.
// Returns an unlock function that must be called when done.
func (c *ScanCache) LockBook(bookID int) func() {
	mu := getMutex(&c.bookMu, bookID)
	mu.Lock()
	return mu.Unlock
}

// SetMovedOrphanIDs stores the set of file IDs identified as moved orphans.
// Must be called before the parallel worker pool starts (not thread-safe for writes).
func (c *ScanCache) SetMovedOrphanIDs(ids map[int]struct{}) {
	c.movedOrphanIDs = ids
}

// IsMovedOrphan returns true if the given file ID was matched by the move
// reconciliation phase and should be skipped by orphan cleanup.
func (c *ScanCache) IsMovedOrphan(id int) bool {
	if c.movedOrphanIDs == nil {
		return false
	}
	_, ok := c.movedOrphanIDs[id]
	return ok
}

// SetMovedBookIDs stores the set of book IDs whose files were matched by the
// move reconciliation phase. The scan loop reads this after processing to
// ensure organize_file_structure runs on the moved books.
func (c *ScanCache) SetMovedBookIDs(ids map[int]struct{}) {
	c.movedBookIDs = ids
}

// MovedBookIDs returns the set of book IDs whose files were matched as moves.
// Returns nil if reconciliation did not run or found no matches.
func (c *ScanCache) MovedBookIDs() map[int]struct{} {
	return c.movedBookIDs
}

// SetLibraryRootPaths caches the library's root paths so downstream helpers
// (currently syncBookFilepathAfterMove) can check "is this a library root?"
// without a per-call DB lookup.
func (c *ScanCache) SetLibraryRootPaths(paths []string) {
	c.libraryRootPaths = paths
}

// LibraryRootPaths returns the cached library root paths. Returns nil if
// SetLibraryRootPaths was not called for this scan.
func (c *ScanCache) LibraryRootPaths() []string {
	return c.libraryRootPaths
}

// AddKnownFile adds a file to the known-files cache at its new path. Used after
// move reconciliation updates a file's filepath so the parallel processing loop
// treats the new path as already known (skipping it instead of creating a duplicate).
// NewScanCache guarantees the map is initialized, so no nil check is needed.
func (c *ScanCache) AddKnownFile(f *models.File) {
	c.knownFiles[f.Filepath] = f
}

// RemoveKnownFile forgets the file known at path, as when a Scan deletes
// its record.
func (c *ScanCache) RemoveKnownFile(path string) {
	delete(c.knownFiles, path)
}

// RemoveKnownFileByID forgets a file by its id, as when a regroup merges it
// into another File.
func (c *ScanCache) RemoveKnownFileByID(id int) {
	for path, f := range c.knownFiles {
		if f.ID == id {
			delete(c.knownFiles, path)
			return
		}
	}
}

// RenameKnownFile moves a known file to a new path, as when an audiobook
// File's first Track changes. The file the cache holds, which orphan
// cleanup also reads, gets the new path too.
func (c *ScanCache) RenameKnownFile(oldPath, newPath string) {
	f, ok := c.knownFiles[oldPath]
	if !ok {
		return
	}
	delete(c.knownFiles, oldPath)
	f.Filepath = newPath
	c.knownFiles[newPath] = f
}
