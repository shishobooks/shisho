package worker

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/chapters"
	"github.com/shishobooks/shisho/pkg/covers"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/fingerprint"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp3"
	"github.com/shishobooks/shisho/pkg/mp4"
	"github.com/shishobooks/shisho/pkg/search"
	"github.com/shishobooks/shisho/pkg/sidecar"
	"github.com/shishobooks/shisho/pkg/sortname"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// audioPlans holds what a Scan decided when it regrouped Book directories'
// audio files, so the scan of each File finds its Tracks. It travels in the
// context, which every entry point into the scan passes along.
type audioPlans struct {
	mu         sync.Mutex
	byPath     map[string]*audioGroupPlan
	byFileID   map[int]*audioGroupPlan
	mergedInto map[int]int
	dirs       map[string]bool
	// movesClaimed are Files a Book directory found moved into it.
	movesClaimed map[int]bool
	// parsed holds what a regroup read of Tracks whose Files the Scan reads
	// next, so each audio file is parsed once.
	parsed *parsedTracks
}

// parsedTracks holds what was read of Tracks for the scans that read them
// next. Each entry is taken once. A Split keeps one for the scans of the
// Files it makes, which each get audio plans of their own, since the scan
// of one can move the others' Tracks.
type parsedTracks struct {
	mu     sync.Mutex
	byPath map[string]*parsedTrack
	// coverBytes is the size of the covers held, which stays within the
	// Worker's parsedCoverBudget.
	coverBytes int
}

// defaultParsedCoverBudget caps the cover bytes a Scan's regroups hold for
// the Files it scans next. A regroup of a whole library runs before any of
// its Files is scanned, so a first Scan would otherwise hold a cover for
// every new File at once.
const defaultParsedCoverBudget = 64 << 20

// parsedTrack is a Track's metadata as a regroup read it, with the size
// and mtime it had then. Cover bytes are kept only for the first Track of
// its File with art, the one the File's cover comes from.
type parsedTrack struct {
	md      *mediafile.ParsedMetadata
	size    int64
	modTime time.Time
}

// takeParsed returns what was read of path, if the file hasn't changed
// since, and forgets it.
func (p *audioPlans) takeParsed(path string) *mediafile.ParsedMetadata {
	if p == nil {
		return nil
	}
	return p.parsed.take(path)
}

func (c *parsedTracks) take(path string) *mediafile.ParsedMetadata {
	c.mu.Lock()
	entry := c.byPath[path]
	delete(c.byPath, path)
	if entry != nil {
		c.coverBytes -= len(entry.md.CoverData)
	}
	c.mu.Unlock()
	if entry == nil {
		return nil
	}
	stat, err := os.Stat(path)
	if err != nil || stat.Size() != entry.size || !stat.ModTime().Equal(entry.modTime) {
		return nil
	}
	return entry.md
}

// keep holds what was read of path for the scan that reads it next, in
// place of anything held for it already. A cover past budget isn't held,
// so that Track is read again.
func (c *parsedTracks) keep(path string, parsed *parsedTrack, budget int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if old := c.byPath[path]; old != nil {
		c.coverBytes -= len(old.md.CoverData)
		delete(c.byPath, path)
	}
	if n := len(parsed.md.CoverData); n > 0 {
		if c.coverBytes+n > budget {
			return
		}
		c.coverBytes += n
	}
	c.byPath[path] = parsed
}

// coverBudget is the most cover bytes a Scan's audio plans hold at once.
func (w *Worker) coverBudget() int {
	return cmp.Or(w.parsedCoverBudget, defaultParsedCoverBudget)
}

type audioPlansKey struct{}

type parsedTracksKey struct{}

// withParsedTracks gives ctx a place for what is read of Tracks before
// their scans, which audio plans made from ctx share.
func withParsedTracks(ctx context.Context) context.Context {
	return context.WithValue(ctx, parsedTracksKey{}, newParsedTracks())
}

func newParsedTracks() *parsedTracks {
	return &parsedTracks{byPath: map[string]*parsedTrack{}}
}

// withAudioPlans gives ctx a place for regroup results, keeping one it
// already has.
func withAudioPlans(ctx context.Context) context.Context {
	if audioPlansFrom(ctx) != nil {
		return ctx
	}
	parsed, _ := ctx.Value(parsedTracksKey{}).(*parsedTracks)
	if parsed == nil {
		parsed = newParsedTracks()
	}
	return context.WithValue(ctx, audioPlansKey{}, &audioPlans{
		byPath:       map[string]*audioGroupPlan{},
		byFileID:     map[int]*audioGroupPlan{},
		mergedInto:   map[int]int{},
		dirs:         map[string]bool{},
		movesClaimed: map[int]bool{},
		parsed:       parsed,
	})
}

func audioPlansFrom(ctx context.Context) *audioPlans {
	plans, _ := ctx.Value(audioPlansKey{}).(*audioPlans)
	return plans
}

func (p *audioPlans) forPath(path string) *audioGroupPlan {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.byPath[path]
}

func (p *audioPlans) forFile(id int) *audioGroupPlan {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if target, ok := p.mergedInto[id]; ok {
		id = target
	}
	return p.byFileID[id]
}

// mergedTarget returns the File a File was merged into by this Scan.
func (p *audioPlans) mergedTarget(id int) (int, bool) {
	if p == nil {
		return 0, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	target, ok := p.mergedInto[id]
	return target, ok
}

// claimMove records that a Book directory took a moved File, and reports
// false when another already did.
func (p *audioPlans) claimMove(id int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.movesClaimed[id] {
		return false
	}
	p.movesClaimed[id] = true
	return true
}

func (p *audioPlans) regrouped(dir string) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.dirs[dir]
}

// libraryRoots returns a Library's root paths.
func libraryRoots(library *models.Library) []string {
	roots := make([]string, 0, len(library.LibraryPaths))
	for _, lp := range library.LibraryPaths {
		roots = append(roots, filepath.Clean(lp.Filepath))
	}
	return roots
}

func isLibraryRoot(dir string, roots []string) bool {
	return slices.Contains(roots, filepath.Clean(dir))
}

// withinRoots reports whether path is inside one of a library's roots.
func withinRoots(path string, roots []string) bool {
	return slices.ContainsFunc(roots, func(root string) bool { return fileutils.IsWithin(path, root) })
}

// listAudioPathsForBookDir lists the audio files of a Book directory: those
// directly in it and in its disc folders, which pass the content check the
// library walk applies. Known paths skip the check, as in the walk, so a
// known Track that can't be read for a moment stays its File's.
func listAudioPathsForBookDir(bookDir string, roots []string, known map[string]bool) ([]string, error) {
	var paths []string
	var walk func(dir string, top bool) error
	walk = func(dir string, top bool) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return errors.WithStack(err)
		}
		for _, e := range entries {
			path := filepath.Join(dir, e.Name())
			if e.IsDir() {
				if top && models.IsDiscFolder(e.Name(), filepath.Base(bookDir)) && fileutils.AudioBookDir(filepath.Join(path, "x"), roots) == bookDir {
					if err := walk(path, false); err != nil {
						return err
					}
				}
				continue
			}
			if !isAudioPath(path) {
				continue
			}
			if !known[path] {
				if _, ok, err := checkExpectedMimeType(path); err != nil || !ok {
					continue
				}
			}
			paths = append(paths, path)
		}
		return nil
	}
	if err := walk(bookDir, true); err != nil {
		return nil, err
	}
	return paths, nil
}

// regroupAudioBookDirs regroups the audio files of every Book directory
// found among paths, as a full Scan does before scanning Files. It returns
// the paths that are no longer a File's own: every Track but each File's
// first, which the scan of that File covers. Supplements stay scanned.
func (w *Worker) regroupAudioBookDirs(ctx context.Context, library *models.Library, paths []string, cache *ScanCache, logInfo, logWarn func(string, logger.Data)) map[string]struct{} {
	roots := libraryRoots(library)
	byDir := map[string][]string{}
	var dirs []string
	for _, p := range paths {
		if !isAudioPath(p) {
			continue
		}
		dir := fileutils.AudioBookDir(p, roots)
		if isLibraryRoot(dir, roots) {
			continue
		}
		if _, ok := byDir[dir]; !ok {
			dirs = append(dirs, dir)
		}
		byDir[dir] = append(byDir[dir], p)
	}

	var cacheMu sync.Mutex
	sem := make(chan struct{}, scanWorkerCount())
	var wg sync.WaitGroup
	for _, dir := range dirs {
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(dir string) {
			defer wg.Done()
			defer func() { <-sem }()
			if _, err := w.regroupAudioBookDir(ctx, library, dir, byDir[dir], cache, &cacheMu, logInfo, logWarn); err != nil && !errors.Is(err, books.ErrStaleAudioRegroup) {
				logWarn("failed to group audio files into Files", logger.Data{"dir": dir, "error": err.Error()})
			}
		}(dir)
	}
	wg.Wait()

	skip := map[string]struct{}{}
	plans := audioPlansFrom(ctx)
	if plans == nil {
		return skip
	}
	plans.mu.Lock()
	defer plans.mu.Unlock()
	for primary, plan := range plans.byPath {
		for _, p := range trackPathsOf(plan.tracks) {
			if p != primary {
				skip[p] = struct{}{}
			}
		}
	}
	return skip
}

// regroupAudioBookDir decides the audiobook Files of one Book directory
// from its audio files (paths, or what is on disk when paths is nil) and
// stores the result: Track lists, merges, and Files moving to the Book of
// the directory. The decisions go into ctx's audioPlans for the scans of
// those Files, and are returned. Disk reads come first, outside any
// transaction. A plan the Files changed under stores nothing and returns
// books.ErrStaleAudioRegroup.
func (w *Worker) regroupAudioBookDir(ctx context.Context, library *models.Library, bookDir string, paths []string, cache *ScanCache, cacheMu *sync.Mutex, logInfo, logWarn func(string, logger.Data)) ([]*audioGroupPlan, error) {
	plans := audioPlansFrom(ctx)
	if plans == nil {
		return nil, errors.New("regroup needs a context from withAudioPlans")
	}
	roots := libraryRoots(library)
	stored, err := w.bookService.ListAudioFilesUnder(ctx, library.ID, bookDir)
	if err != nil {
		return nil, err
	}
	if paths == nil {
		known := map[string]bool{}
		for _, f := range stored {
			for _, row := range fileTrackRows(f) {
				known[row.Filepath] = true
			}
		}
		listed, err := listAudioPathsForBookDir(bookDir, roots, known)
		if err != nil && !os.IsNotExist(errors.Cause(err)) {
			return nil, err
		}
		paths = listed
	}
	return w.regroupAudioFiles(ctx, library, bookDir, stored, paths, cache, cacheMu, logInfo, logWarn)
}

// regroupAudioFiles regroups stored, the audiobook Files with Tracks in
// bookDir, and the audio files at paths, as regroupAudioBookDir describes.
// bookDir may be a library folder only when stored is one File the user
// combined there: its Tracks gone from disk are dropped.
func (w *Worker) regroupAudioFiles(ctx context.Context, library *models.Library, bookDir string, stored []*models.File, paths []string, cache *ScanCache, cacheMu *sync.Mutex, logInfo, logWarn func(string, logger.Data)) ([]*audioGroupPlan, error) {
	plans := audioPlansFrom(ctx)
	roots := libraryRoots(library)
	atRoot := isLibraryRoot(bookDir, roots)
	var mains []*models.File
	keptSupplements := map[string]bool{}
	var legacySupplements []*models.File
	// foreign Files have Tracks here but belong to another Book, as after
	// the user moved them to it. They keep their Tracks, like pinned ones.
	foreign := map[int]bool{}
	for _, f := range stored {
		inDir := false
		for _, row := range fileTrackRows(f) {
			if fileutils.AudioBookDir(row.Filepath, roots) == bookDir {
				inDir = true
				break
			}
		}
		if !inDir {
			continue
		}
		ownBook := f.Book == nil || bookBelongsToDir(f.Book.Filepath, bookDir)
		if f.FileRole == models.FileRoleSupplement {
			// MP3s were supplements until they became an audiobook File
			// Type. Those of this directory's Book the user didn't make one
			// become Tracks again.
			if ownBook && isLegacyAudioSupplement(f) {
				legacySupplements = append(legacySupplements, f)
			} else {
				keptSupplements[f.Filepath] = true
			}
			continue
		}
		if !ownBook {
			foreign[f.ID] = true
		}
		mains = append(mains, f)
	}

	// A File's stored Tracks claim their paths before a File with none
	// stored yet claims its own path, which another File may hold.
	rows := map[string]*models.FileTrack{}
	owners := map[string]*models.File{}
	for _, f := range mains {
		for _, row := range f.Tracks {
			rows[row.Filepath] = row
			owners[row.Filepath] = f
		}
	}
	withTracks := mains[:0]
	for _, f := range mains {
		if len(f.Tracks) == 0 {
			if owners[f.Filepath] != nil {
				logWarn("audiobook File's path is another File's Track", logger.Data{"file_id": f.ID, "path": f.Filepath})
				continue
			}
			rows[f.Filepath] = &models.FileTrack{Filepath: f.Filepath}
			owners[f.Filepath] = f
		}
		withTracks = append(withTracks, f)
	}
	mains = withTracks

	// A File the user split or combined keeps its Tracks in other folders
	// of the library, as after combining parts that were Books of their own
	// folders. They are read here with this directory's, so its plan holds
	// them all.
	listed := make(map[string]bool, len(paths))
	for _, path := range paths {
		listed[path] = true
	}
	for _, f := range mains {
		if !isPinnedFile(f) {
			continue
		}
		for _, row := range f.Tracks {
			if !listed[row.Filepath] && fileutils.AudioBookDir(row.Filepath, roots) != bookDir && withinRoots(row.Filepath, roots) {
				listed[row.Filepath] = true
				paths = append(paths, row.Filepath)
			}
		}
	}

	// Files whose folder moved: their Tracks are gone from where they were
	// and here under the same names and sizes.
	var unowned []string
	for _, path := range paths {
		if !keptSupplements[path] && rows[path] == nil {
			unowned = append(unowned, path)
		}
	}
	movedFrom := map[int]string{}
	movedPaths := map[string]bool{}
	if len(unowned) > 0 {
		moved, err := w.matchMovedAudioFiles(ctx, library.ID, roots, bookDir, unowned, plans, logWarn)
		if err != nil {
			logWarn("failed to look for moved audiobook Files", logger.Data{"dir": bookDir, "error": err.Error()})
		}
		for _, m := range moved {
			movedFrom[m.file.ID] = m.oldPath
			mains = append(mains, m.file)
			for _, row := range m.file.Tracks {
				rows[row.Filepath] = row
				owners[row.Filepath] = m.file
				movedPaths[row.Filepath] = true
			}
			logInfo("audiobook File moved with its folder", logger.Data{"file_id": m.file.ID, "from": m.oldPath, "to": m.file.Tracks[0].Filepath})
		}
	}

	var tracks []*diskTrack
	var stale []*models.FileTrack
	for _, path := range paths {
		if keptSupplements[path] {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, errors.WithStack(err)
		}
		stat, err := os.Stat(path)
		if err != nil {
			// A known Track that can't be looked at for now, rather than
			// gone, leaves the directory as it is, so no File loses it.
			if rows[path] != nil && !os.IsNotExist(err) {
				return nil, errors.WithStack(err)
			}
			continue
		}
		row := rows[path]
		t := &diskTrack{path: path, fileType: models.FileTypeForPath(path), owner: owners[path]}
		statChanged := trackStatChanged(stat.Size(), stat.ModTime(), row)
		t.changed = row == nil || statChanged || movedPaths[path]
		t.track = &models.FileTrack{Filepath: path}
		if row != nil {
			copied := *row
			t.track = &copied
		}
		if row == nil || row.ID == 0 || statChanged || row.Narrators == nil {
			md, err := w.parseAudioTrack(ctx, path, t.fileType)
			if err != nil {
				logWarn("failed to read audio file", logger.Data{"path": path, "error": err.Error()})
				if row == nil {
					// A new file that can't be read joins no File; its own
					// scan reports it.
					continue
				}
				// Group by what was read before.
				if t.track.Narrators == nil {
					t.track.Narrators = &models.StringList{}
				}
			} else {
				modTime := stat.ModTime()
				t.track.FilesizeBytes = stat.Size()
				t.track.FileModifiedAt = &modTime
				applyTrackMetadata(t.track, md, row == nil || statChanged)
				t.parsed = &parsedTrack{md: md, size: stat.Size(), modTime: stat.ModTime()}
				if row != nil && row.ID != 0 && !statChanged && !movedPaths[path] {
					stale = append(stale, t.track)
				}
			}
		}
		tracks = append(tracks, t)
	}

	if err := ctx.Err(); err != nil {
		return nil, errors.WithStack(err)
	}

	if len(legacySupplements) > 0 {
		ids := make([]int, 0, len(legacySupplements))
		for _, f := range legacySupplements {
			ids = append(ids, f.ID)
			logInfo("MP3 supplement becomes an audiobook Track", logger.Data{"file_id": f.ID, "path": f.Filepath})
		}
		if err := w.bookService.DeleteFilesByIDs(ctx, ids); err != nil {
			return nil, errors.Wrap(err, "delete MP3 supplements")
		}
		if cache != nil {
			cacheMu.Lock()
			for _, f := range legacySupplements {
				cache.RemoveKnownFile(f.Filepath)
			}
			cacheMu.Unlock()
		}
	}

	groups := planAudioGroups(bookDir, tracks, mains, func(f *models.File) bool {
		return (foreign[f.ID] && movedFrom[f.ID] == "") || keptByUpload(ctx, f.ID)
	})

	// What merges carry over is read before the transaction.
	type mergeContext struct {
		target  *models.File
		sources []*models.File
	}
	var merging []mergeContext
	affectedBooks := map[int]struct{}{}
	var lists []books.AudioTrackList
	var freed []string
	for _, plan := range groups {
		if plan.file == nil {
			for _, t := range plan.tracks {
				if t.owner != nil {
					freed = append(freed, t.path)
				}
			}
			continue
		}
		affectedBooks[plan.file.BookID] = struct{}{}
		if !plan.changed {
			continue
		}
		list := books.AudioTrackList{
			FileID:          plan.file.ID,
			BookID:          plan.file.BookID,
			Tracks:          plan.trackRows(),
			DurationSeconds: plan.file.AudiobookDurationSeconds,
			UpdatedAt:       plan.file.UpdatedAt,
		}
		if len(plan.merges) > 0 {
			mc := mergeContext{}
			target, err := w.bookService.RetrieveFileWithRelations(ctx, plan.file.ID)
			if err != nil {
				return nil, err
			}
			mc.target = target
			for _, m := range plan.merges {
				src, err := w.bookService.RetrieveFileWithRelations(ctx, m.file.ID)
				if err != nil {
					return nil, err
				}
				mc.sources = append(mc.sources, src)
				affectedBooks[src.BookID] = struct{}{}
				// The merge is checked against the File as planned, so one
				// split or combined since is refused as stale.
				dur := 0.0
				if m.file.AudiobookDurationSeconds != nil {
					dur = *m.file.AudiobookDurationSeconds
				}
				list.Merges = append(list.Merges, books.AudioMerge{FileID: m.file.ID, BookID: m.file.BookID, ShiftSeconds: m.shift, DurationSeconds: dur, UpdatedAt: m.file.UpdatedAt})
			}
			shifts := map[int]float64{target.ID: 0}
			for _, m := range plan.merges {
				shifts[m.file.ID] = m.shift
			}
			list.JoinedChapters, list.ChapterSource = joinEditedChapters(append([]*models.File{target}, mc.sources...), shifts)
			merging = append(merging, mc)
		}
		lists = append(lists, list)
	}

	// A File merged into one of another Book takes the role of supplying
	// its Book's details with it (books.metadata_file_id), which the kept
	// File takes up when it joins that Book below. The regroup's delete of
	// the merged File has already handed the role to another File there.
	takesDetailsOf := map[int]int{}
	for _, plan := range groups {
		if plan.file == nil {
			continue
		}
		for _, m := range plan.merges {
			if m.file.BookID != plan.file.BookID && m.file.Book != nil &&
				m.file.Book.MetadataFileID != nil && *m.file.Book.MetadataFileID == m.file.ID {
				takesDetailsOf[plan.file.ID] = m.file.BookID
			}
		}
	}

	if w.searchService != nil && !searchRebuildPending(ctx) && len(groups) > 0 {
		ids := make([]int, 0, len(affectedBooks))
		for id := range affectedBooks {
			ids = append(ids, id)
		}
		affected := w.searchService.CollectAffected(ctx, search.Affected{BookIDs: ids})
		defer w.searchService.ReindexAffected(ctx, affected)
	}

	deletedBooks, err := w.bookService.ApplyAudioRegroup(ctx, books.AudioRegroup{
		LibraryID:       library.ID,
		Lists:           lists,
		FreedPaths:      freed,
		ReplaceChapters: chapters.ReplaceChaptersWithSourceTx,
	})
	if err != nil {
		if errors.Is(err, books.ErrStaleAudioRegroup) {
			// Another scan or an edit changed these Files first; the next
			// Scan plans again from what was stored. The caller learns of
			// it, since what it would do with the Files assumed the plan.
			logInfo("audiobook Files changed while being regrouped", logger.Data{"dir": bookDir})
		}
		return nil, err
	}
	if err := w.bookService.UpdateTrackRows(ctx, stale); err != nil {
		logWarn("failed to store audio file tags", logger.Data{"dir": bookDir, "error": err.Error()})
	}

	for _, mc := range merging {
		for _, src := range mc.sources {
			logInfo("merged audiobook File", logger.Data{"file_id": src.ID, "into_file_id": mc.target.ID})
			w.removeMergedFileArtifacts(src, cache, cacheMu, logWarn)
		}
	}
	for _, b := range deletedBooks {
		logInfo("Book merged into the Book of its audiobook", logger.Data{"book_id": b.ID})
		removeBookSidecar(&models.Book{ID: b.ID, Filepath: b.Filepath}, logWarn)
	}

	for _, plan := range groups {
		if plan.file == nil {
			continue
		}
		oldPath := plan.file.Filepath
		newPath := plan.primaryPath()
		if oldPath != newPath {
			w.moveFileArtifacts(ctx, plan.file, newPath, logWarn)
			if cache != nil {
				cacheMu.Lock()
				cache.RenameKnownFile(oldPath, newPath)
				cacheMu.Unlock()
			}
			plan.file.Filepath = newPath
		}
		if from, ok := movedFrom[plan.file.ID]; ok {
			if err := w.syncBookFilepathAfterMove(ctx, plan.file, from, newPath, cache); err != nil {
				logWarn("failed to move Book with its audiobook File", logger.Data{"file_id": plan.file.ID, "error": err.Error()})
			}
			continue
		}
		// The Book of a File whose first Track was directly in a library
		// folder is kept beside that Track, so it follows the File.
		if oldPath != newPath && isLibraryRoot(fileutils.AudioBookDir(oldPath, roots), roots) {
			if err := w.syncBookFilepathAfterMove(ctx, plan.file, oldPath, newPath, cache); err != nil {
				logWarn("failed to move Book with its audiobook File", logger.Data{"file_id": plan.file.ID, "error": err.Error()})
			}
		}
		if atRoot {
			continue
		}
		if err := w.moveFileToBookDir(ctx, plan.file, bookDir, takesDetailsOf[plan.file.ID], logInfo, logWarn); err != nil {
			logWarn("failed to move audiobook File to its Book", logger.Data{"file_id": plan.file.ID, "error": err.Error()})
		}
	}

	plans.mu.Lock()
	defer plans.mu.Unlock()
	if !atRoot {
		plans.dirs[bookDir] = true
	}
	// A File combined across Book folders is regrouped with each. The one
	// regrouped after another stored its changed Tracks finds nothing
	// changed, but the File's scan still has to read them.
	for _, plan := range groups {
		if plan.file == nil {
			continue
		}
		if prev := plans.byFileID[plan.file.ID]; prev != nil && prev.changed {
			plan.changed = true
		}
	}
	// The Files whose Tracks changed are read next; what the regroup read
	// of their Tracks spares parsing them again. Only the first Track with
	// art keeps its cover bytes, since the File's cover is that one, and
	// only within the budget: past it, that Track is read again. The plans
	// last the whole Scan, so they let go of what they read, and the cache,
	// which hands each entry out once, holds the only reference.
	for _, plan := range groups {
		coverKept := false
		for _, t := range plan.tracks {
			parsed := t.parsed
			t.parsed = nil
			if parsed == nil || !plan.changed {
				continue
			}
			if len(parsed.md.CoverData) > 0 {
				if coverKept {
					md := *parsed.md
					md.CoverData, md.CoverMimeType = nil, ""
					parsed.md = &md
				}
				coverKept = true
			}
			plans.parsed.keep(t.path, parsed, w.coverBudget())
		}
	}
	for _, plan := range groups {
		plans.byPath[plan.primaryPath()] = plan
		if plan.file != nil {
			plans.byFileID[plan.file.ID] = plan
			for _, m := range plan.merges {
				plans.mergedInto[m.file.ID] = plan.file.ID
			}
		}
	}
	return groups, nil
}

// bookBelongsToDir reports whether a Book is the directory-based Book of
// bookDir: keyed by the directory itself, or by one of its disc folders, as
// Books were before disc folders joined their parent's.
func bookBelongsToDir(bookPath, bookDir string) bool {
	bookPath = filepath.Clean(bookPath)
	bookDir = filepath.Clean(bookDir)
	if bookPath == bookDir {
		return true
	}
	return filepath.Dir(bookPath) == bookDir && models.IsDiscFolder(filepath.Base(bookPath), filepath.Base(bookDir))
}

// movedAudioFile is a File found to have moved with its folder: its Tracks
// carry their new paths, and oldPath is the path its record still has.
type movedAudioFile struct {
	file    *models.File
	oldPath string
}

// matchMovedAudioFiles finds the audiobook Files of several Tracks whose
// folder moved or was renamed outside Shisho: every Track is gone from its
// stored path, and most of them, at least two, are among paths at the same
// place within the Book folder (as `CD1/01.mp3`) with the same size. Tracks
// that didn't come along are dropped. Single-Track Files are matched by
// content when a Scan starts instead. A File is claimed by one Book
// directory only.
func (w *Worker) matchMovedAudioFiles(ctx context.Context, libraryID int, roots []string, bookDir string, paths []string, plans *audioPlans, logWarn func(string, logger.Data)) ([]movedAudioFile, error) {
	type key struct {
		rel  string
		size int64
	}
	byKey := map[key]string{}
	var sizes []int64
	for _, p := range paths {
		stat, err := os.Stat(p)
		if err != nil {
			continue
		}
		byKey[key{relativeTrackPath(p, bookDir), stat.Size()}] = p
		sizes = append(sizes, stat.Size())
	}
	if len(sizes) == 0 {
		return nil, nil
	}
	candidates, err := w.bookService.ListMultiTrackFilesWithTrackSizes(ctx, libraryID, slices.Compact(slices.Sorted(slices.Values(sizes))))
	if err != nil {
		return nil, err
	}
	var matches []audioMoveMatch
	for _, f := range candidates {
		var kept []*models.FileTrack
		var newPaths []string
		gone := true
		for _, t := range f.Tracks {
			if _, err := os.Stat(t.Filepath); !os.IsNotExist(err) {
				gone = false
				break
			}
			k := key{relativeTrackPath(t.Filepath, fileutils.AudioBookDir(t.Filepath, roots)), t.FilesizeBytes}
			if p, ok := byKey[k]; ok {
				kept = append(kept, t)
				newPaths = append(newPaths, p)
			}
		}
		if !gone || len(kept) < 2 || len(kept)*2 <= len(f.Tracks) {
			continue
		}
		matches = append(matches, audioMoveMatch{file: f, kept: kept, newPaths: newPaths})
	}
	matches = w.orderMovesByContent(ctx, matches, logWarn)

	var moved []movedAudioFile
	for _, m := range matches {
		free := true
		for i, t := range m.kept {
			if _, ok := byKey[key{relativeTrackPath(m.newPaths[i], bookDir), t.FilesizeBytes}]; !ok {
				free = false
			}
		}
		if !free || !plans.claimMove(m.file.ID) {
			continue
		}
		for i, t := range m.kept {
			delete(byKey, key{relativeTrackPath(m.newPaths[i], bookDir), t.FilesizeBytes})
			t.Filepath = m.newPaths[i]
		}
		oldPath := m.file.Filepath
		m.file.Tracks = m.kept
		moved = append(moved, movedAudioFile{file: m.file, oldPath: oldPath})
	}
	return moved, nil
}

// audioMoveMatch is a File whose Tracks a moved folder holds: kept are its
// Tracks that came along, at newPaths.
type audioMoveMatch struct {
	file     *models.File
	kept     []*models.FileTrack
	newPaths []string
}

// orderMovesByContent sorts out the Files that fit one moved folder. Several
// fit only when their Tracks share names and sizes, as copies of one
// recording do, and one File can fit two folders the same way. A File whose
// stored SHA-256, its first Track's, matches the folder's copy of that Track
// comes first, and one whose hash differs is dropped. One with no hash yet,
// or whose first Track didn't come along, keeps its place after them.
func (w *Worker) orderMovesByContent(ctx context.Context, matches []audioMoveMatch, logWarn func(string, logger.Data)) []audioMoveMatch {
	if w.fingerprintService == nil {
		return matches
	}
	hashes := map[string]string{}
	var same, unknown []audioMoveMatch
	for _, m := range matches {
		if m.kept[0].Filepath != m.file.Filepath {
			unknown = append(unknown, m)
			continue
		}
		stored, err := w.fingerprintService.ListForFile(ctx, m.file.ID, models.FingerprintAlgorithmSHA256)
		if err != nil {
			logWarn("failed to read a moved audiobook File's hash", logger.Data{"file_id": m.file.ID, "error": err.Error()})
		}
		if err != nil || len(stored) == 0 {
			unknown = append(unknown, m)
			continue
		}
		path := m.newPaths[0]
		hash, ok := hashes[path]
		if !ok {
			hash, err = fingerprint.ComputeSHA256(ctx, path)
			if err != nil {
				logWarn("failed to hash a moved audio file", logger.Data{"path": path, "error": err.Error()})
				unknown = append(unknown, m)
				continue
			}
			hashes[path] = hash
		}
		if hash == stored[0].Value {
			same = append(same, m)
		}
	}
	return append(same, unknown...)
}

// parseAudioTrack reads one audio file's metadata.
func (w *Worker) parseAudioTrack(ctx context.Context, path, fileType string) (*mediafile.ParsedMetadata, error) {
	if w.beforeParseAudioTrack != nil {
		w.beforeParseAudioTrack(path)
	}
	switch fileType {
	case models.FileTypeMP3:
		return mp3.ParseContext(ctx, path)
	case models.FileTypeM4B:
		md, err := mp4.Parse(path)
		return md, errors.WithStack(err)
	}
	return nil, errors.Errorf("not an audio file type: %s", fileType)
}

// applyTrackMetadata stores what a Track's tags and audio say on its row.
//
// contentRead is true when the regroup read the Track because it is new or
// its content changed; a File's own scan passes false.
func applyTrackMetadata(t *models.FileTrack, md *mediafile.ParsedMetadata, contentRead bool) {
	t.DurationSeconds = max(md.Duration.Seconds(), 0)
	t.Codec = optionalString(md.Codec)
	t.BitrateBps = optionalInt(md.BitrateBps)
	t.SampleRateHz = optionalInt(md.SampleRateHz)
	t.Channels = optionalInt(md.Channels)
	t.Title = optionalString(strings.TrimSpace(md.TrackTitle))
	t.DiscNumber = md.DiscNumber
	t.TrackNumber = md.TrackNumber
	narrators := models.StringList{}
	for _, n := range md.Narrators {
		if n = strings.TrimSpace(n); n != "" {
			narrators = append(narrators, n)
		}
	}
	// Tags without narrators take those `{Narrator}` names in the Track's
	// path when its content is read anew. They're stored, so the path
	// changing later (as organizing does after a narrator edit) doesn't
	// regroup the Track until its content changes.
	if len(narrators) == 0 {
		if !contentRead && t.Narrators != nil {
			return
		}
		narrators = models.StringList(extractNarratorsFromFilepath(t.Filepath, fileutils.AudioBookDir(t.Filepath, nil), false))
	}
	t.Narrators = &narrators
}

func optionalString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func optionalInt(n int) *int {
	if n <= 0 {
		return nil
	}
	return &n
}

// hasEditedChapters reports whether a File's chapters came from anywhere
// but its own audio, as an edit in Shisho does.
func hasEditedChapters(f *models.File) bool {
	if f.ChapterSource == nil {
		return false
	}
	return models.GetDataSourcePriority(*f.ChapterSource) < models.DataSourceFileMetadataPriority
}

// joinEditedChapters returns the chapters a File gets from the Files
// merged into it, each shifted to where it now starts (shifts, by File id),
// with their source, when any of them had edited chapters. Otherwise it
// returns no source, and the File's scan rebuilds its default chapters.
func joinEditedChapters(files []*models.File, shifts map[int]float64) ([]mediafile.ParsedChapter, string) {
	all := slices.Clone(files)
	source := ""
	for _, f := range all {
		if hasEditedChapters(f) {
			if source == "" || models.GetDataSourcePriority(*f.ChapterSource) < models.GetDataSourcePriority(source) {
				source = *f.ChapterSource
			}
		}
	}
	if source == "" {
		return nil, ""
	}
	slices.SortStableFunc(all, func(a, b *models.File) int {
		switch {
		case shifts[a.ID] < shifts[b.ID]:
			return -1
		case shifts[a.ID] > shifts[b.ID]:
			return 1
		}
		return 0
	})
	joined := []mediafile.ParsedChapter{}
	for _, f := range all {
		joined = append(joined, shiftChapters(models.ChapterTree(f.Chapters), shifts[f.ID])...)
	}
	return joined, source
}

// shiftChapters turns stored chapters into parsed ones starting shift
// seconds later.
func shiftChapters(chapters []*models.Chapter, shift float64) []mediafile.ParsedChapter {
	out := make([]mediafile.ParsedChapter, 0, len(chapters))
	shiftMs := int64(shift * 1000)
	for _, ch := range chapters {
		parsed := mediafile.ParsedChapter{Title: ch.Title}
		if ch.StartTimestampMs != nil {
			start := *ch.StartTimestampMs + shiftMs
			parsed.StartTimestampMs = &start
		}
		parsed.Children = shiftChapters(ch.Children, shift)
		out = append(out, parsed)
	}
	return out
}

// removeMergedFileArtifacts removes what a File merged into another left
// on disk and in the scan's cache: its own cover and Sidecar. Its record is
// already gone with the merge.
func (w *Worker) removeMergedFileArtifacts(file *models.File, cache *ScanCache, cacheMu *sync.Mutex, logWarn func(string, logger.Data)) {
	if file.CoverImageFilename != nil && *file.CoverImageFilename != "" {
		if err := os.Remove(covers.FileCoverPath(file)); err != nil && !os.IsNotExist(err) {
			logWarn("failed to delete cover of merged File", logger.Data{"file_id": file.ID, "error": err.Error()})
		}
	}
	removeFileSidecar(file.Filepath, logWarn)
	if cache != nil {
		cacheMu.Lock()
		cache.RemoveKnownFileByID(file.ID)
		cacheMu.Unlock()
	}
}

// moveFileArtifacts follows a File's first Track to a new path with its
// cover and per-file Sidecar, which are named after it.
func (w *Worker) moveFileArtifacts(ctx context.Context, file *models.File, newPath string, logWarn func(string, logger.Data)) {
	oldPath := file.Filepath
	if file.CoverImageFilename != nil && *file.CoverImageFilename != "" {
		oldCover := covers.FileCoverPath(file)
		ext := strings.TrimPrefix(filepath.Base(oldCover), filepath.Base(oldPath)+".cover")
		newName := filepath.Base(newPath) + ".cover" + ext
		newCover := filepath.Join(filepath.Dir(newPath), newName)
		if _, err := os.Stat(oldCover); err == nil {
			if err := fileutils.MoveFile(oldCover, newCover); err != nil {
				logWarn("failed to move cover with first Track", logger.Data{"file_id": file.ID, "error": err.Error()})
			} else {
				file.CoverImageFilename = &newName
				if err := w.bookService.UpdateFile(ctx, file, books.UpdateFileOptions{Columns: []string{"cover_image_filename"}}); err != nil {
					logWarn("failed to record moved cover", logger.Data{"file_id": file.ID, "error": err.Error()})
				}
			}
		}
	}
	oldSidecar := sidecar.FileSidecarPath(oldPath)
	if _, err := os.Stat(oldSidecar); err == nil {
		if err := fileutils.MoveFile(oldSidecar, sidecar.FileSidecarPath(newPath)); err != nil {
			logWarn("failed to move Sidecar with first Track", logger.Data{"file_id": file.ID, "error": err.Error()})
		}
	}
}

// moveFileToBookDir puts an audiobook File in the Book of the directory
// its Tracks belong to. A Book made of one disc folder before disc folders
// joined their parent's Book moves to the parent directory, or its File
// joins the Book already there, which takes the Book's reading data when it
// is left with no main File. file.Book is the File's Book as loaded with it.
// When the File joins detailsOf, the Book whose details a File merged into
// it supplied, it supplies them from then on.
func (w *Worker) moveFileToBookDir(ctx context.Context, file *models.File, bookDir string, detailsOf int, logInfo, logWarn func(string, logger.Data)) error {
	book := file.Book
	if book == nil || book.ID != file.BookID {
		return nil
	}
	if filepath.Clean(book.Filepath) == filepath.Clean(bookDir) {
		return nil
	}
	// Only Books in this directory's disc folders are moved; a root-level
	// or organized Book keyed elsewhere stays.
	if !bookBelongsToDir(book.Filepath, bookDir) {
		return nil
	}
	existing, err := w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{Filepath: &bookDir, LibraryID: &file.LibraryID})
	if err != nil && !errors.Is(err, errcodes.NotFound("Book")) {
		return err
	}
	ids := []int{book.ID}
	if existing != nil {
		ids = append(ids, existing.ID)
	}
	if w.searchService != nil && !searchRebuildPending(ctx) {
		affected := w.searchService.CollectAffected(ctx, search.Affected{BookIDs: ids})
		defer w.searchService.ReindexAffected(ctx, affected)
	}
	if existing == nil {
		book.Filepath = bookDir
		columns := []string{"filepath"}
		// A title taken from the disc folder's name now comes from its
		// parent's.
		if book.TitleSource == models.DataSourceFilepath {
			if title := deriveInitialTitle(file.Filepath, false, nil); title != "" && title != book.Title {
				book.Title = title
				columns = append(columns, "title")
				if book.SortTitleSource == models.DataSourceFilepath {
					book.SortTitle = sortname.ForTitle(title)
					columns = append(columns, "sort_title")
				}
			}
		}
		logInfo("disc folder Book moves to its parent directory", logger.Data{"book_id": book.ID, "path": bookDir})
		return w.bookService.UpdateBook(ctx, book, books.UpdateBookOptions{Columns: columns})
	}
	deleted, err := w.bookService.MoveAudioFileToBook(ctx, file.ID, book.ID, existing.ID, detailsOf == existing.ID)
	if err != nil {
		return err
	}
	file.BookID = existing.ID
	file.Book = existing
	logInfo("audiobook File joins the Book of its parent directory", logger.Data{"file_id": file.ID, "book_id": existing.ID})
	if deleted != nil {
		logInfo("Book merged into the Book of its audiobook", logger.Data{"book_id": deleted.ID})
		removeBookSidecar(&models.Book{ID: deleted.ID, Filepath: deleted.Filepath}, logWarn)
	}
	return nil
}

// audioFileTracks returns the Tracks a File is scanned with: the regroup's
// plan when there is one, else its stored Tracks, else its own path.
func audioFileTracks(ctx context.Context, file *models.File) []*models.FileTrack {
	if plan := audioPlansFrom(ctx).forFile(file.ID); plan != nil {
		return plan.trackRows()
	}
	return fileTrackRows(file)
}

// audioTracksChanged reports whether any of a File's Tracks differs on disk
// from what was stored, for scans without a regroup's plan.
func audioTracksChanged(tracks []*models.FileTrack) bool {
	for _, t := range tracks {
		stat, err := os.Stat(t.Filepath)
		if err != nil || trackStatChanged(stat.Size(), stat.ModTime(), t) {
			return true
		}
	}
	return false
}

// tracksSize and tracksModTime are what an audiobook File stores as its size
// and mtime: its Tracks' total, and the latest.
func tracksSize(tracks []*models.FileTrack) int64 {
	var size int64
	for _, t := range tracks {
		size += t.FilesizeBytes
	}
	return size
}

func tracksModTime(tracks []*models.FileTrack) *time.Time {
	var latest *time.Time
	for _, t := range tracks {
		if t.FileModifiedAt != nil && (latest == nil || t.FileModifiedAt.After(*latest)) {
			mt := *t.FileModifiedAt
			latest = &mt
		}
	}
	return latest
}

// parseAudioFile reads an audiobook File's metadata from its Tracks, in
// order, and refreshes what each Track's row says of it.
func (w *Worker) parseAudioFile(ctx context.Context, fileType string, tracks []*models.FileTrack) (*mediafile.ParsedMetadata, error) {
	return w.parseAudioFileFrom(ctx, fileType, tracks, nil)
}

// parseAudioFileFrom is parseAudioFile reading each Track from sources,
// when given, rather than its path, as for an Upload's held files read for
// the paths they'd have in a Library.
func (w *Worker) parseAudioFileFrom(ctx context.Context, fileType string, tracks []*models.FileTrack, sources []string) (*mediafile.ParsedMetadata, error) {
	if len(tracks) == 0 {
		return nil, errors.New("audiobook File has no Tracks")
	}
	parsed := make([]*mediafile.ParsedMetadata, len(tracks))
	for i, t := range tracks {
		source := t.Filepath
		if sources != nil {
			source = sources[i]
		}
		if stat, err := os.Stat(source); err == nil {
			modTime := stat.ModTime()
			t.FilesizeBytes = stat.Size()
			t.FileModifiedAt = &modTime
		}
		md := audioPlansFrom(ctx).takeParsed(source)
		var err error
		if md == nil {
			md, err = w.parseAudioTrack(ctx, source, fileType)
		}
		if err != nil {
			if len(tracks) == 1 {
				return nil, err
			}
			return nil, errors.Wrapf(err, "track %d (%s)", i+1, filepath.Base(t.Filepath))
		}
		parsed[i] = md
		applyTrackMetadata(t, md, false)
	}
	md := combineAudioMetadata(fileType, tracks, parsed)
	// An Upload imports an audiobook's Tracks one by one, and the first
	// alone isn't titled by its title tag, as the whole isn't.
	if ui := uploadImportFrom(ctx); ui != nil && ui.oneOfTracks && len(tracks) == 1 && fileType == models.FileTypeMP3 && models.TrimDiscMarker(md.Album) == "" {
		md.Title = ""
	}
	return md, nil
}

// combineAudioMetadata makes one File's metadata from its Tracks' (ADR
// 0035). Tags come from the first Track, the duration is the sum, the cover
// is the first Track's with art, and the chapters are each Track's own,
// shifted to where it starts, or else one chapter per Track named by its
// title tag or file name, a File of one Track included. An MP3 is titled by
// its album (models.BookAlbum), or for one Track by its title tag; a File of
// several M4B Tracks prefers its album too, since each part has its own
// title.
func combineAudioMetadata(fileType string, tracks []*models.FileTrack, parsed []*mediafile.ParsedMetadata) *mediafile.ParsedMetadata {
	first := *parsed[0]
	md := &first
	multi := len(parsed) > 1

	albums := make([]string, len(parsed))
	for i, p := range parsed {
		albums[i] = p.Album
	}
	album := models.BookAlbum(albums)
	switch {
	case fileType == models.FileTypeMP3:
		md.Title = album
		if md.Title == "" && !multi {
			md.Title = strings.TrimSpace(first.TrackTitle)
		}
	case multi && album != "":
		md.Title = album
	}

	var duration time.Duration
	var bits float64
	for _, p := range parsed {
		duration += p.Duration
		bits += float64(p.BitrateBps) * p.Duration.Seconds()
	}
	md.Duration = duration
	if multi && duration > 0 {
		md.BitrateBps = int(bits / duration.Seconds())
	}

	md.CoverData, md.CoverMimeType = nil, ""
	for _, p := range parsed {
		if len(p.CoverData) > 0 {
			md.CoverData, md.CoverMimeType = p.CoverData, p.CoverMimeType
			break
		}
	}

	// Without chapters of its own a File gets one per Track, even a File
	// of one Track.
	hasOwn := false
	for _, p := range parsed {
		hasOwn = hasOwn || len(p.Chapters) > 0
	}
	if multi || !hasOwn {
		var chapters []mediafile.ParsedChapter
		var start time.Duration
		organized := organizedTrackNumbers(models.TrackPaths(tracks))
		organizedNumber := func(i int) int {
			if organized == nil {
				return 0
			}
			return organized[i]
		}
		// A title tag every Track shares names the whole, such as the
		// Book's title on each part of a split M4B, so it names no chapter.
		shared := sharedTrackTitle(parsed)
		titleTag := func(i int) string {
			if shared {
				return ""
			}
			return parsed[i].TrackTitle
		}
		for i, p := range parsed {
			startMs := start.Milliseconds()
			if len(p.Chapters) > 0 {
				for _, ch := range p.Chapters {
					shifted := ch
					ms := startMs
					if ch.StartTimestampMs != nil {
						ms += *ch.StartTimestampMs
					}
					shifted.StartTimestampMs = &ms
					if strings.TrimSpace(shifted.Title) == "" {
						shifted.Title = trackChapterTitle(tracks[i].Filepath, titleTag(i), organizedNumber(i))
					}
					chapters = append(chapters, shifted)
				}
			} else {
				chapters = append(chapters, mediafile.ParsedChapter{
					Title:            trackChapterTitle(tracks[i].Filepath, titleTag(i), organizedNumber(i)),
					StartTimestampMs: &startMs,
				})
			}
			start += p.Duration
		}
		md.Chapters = chapters
	}
	return md
}

// sharedTrackTitle reports whether the Tracks of a File of several all have
// the same title tag.
func sharedTrackTitle(parsed []*mediafile.ParsedMetadata) bool {
	if len(parsed) < 2 {
		return false
	}
	first := titleKey(parsed[0].TrackTitle)
	if first == "" {
		return false
	}
	for _, p := range parsed[1:] {
		if titleKey(p.TrackTitle) != first {
			return false
		}
	}
	return true
}

// titleKey is what two titles that differ only in case, spacing at their
// ends, or Unicode form have in common.
func titleKey(s string) string {
	return cases.Fold().String(norm.NFC.String(strings.TrimSpace(s)))
}

// isLegacyAudioSupplement reports whether a supplement is an MP3 the scanner
// made one before MP3 was an audiobook File Type, rather than one its user
// chose.
func isLegacyAudioSupplement(f *models.File) bool {
	return f.FileRole == models.FileRoleSupplement && f.FileType == models.FileTypeMP3 &&
		(f.FileRoleSource == nil || *f.FileRoleSource != models.DataSourceManual)
}

// regroupOwnsHash reports whether a regroup in ctx decided file's Tracks,
// and so kept or cleared its hash by its first Track's content.
func regroupOwnsHash(ctx context.Context, file *models.File) bool {
	return isMainAudioFile(file) && audioPlansFrom(ctx).forFile(file.ID) != nil
}

// isMainAudioFile reports whether a File is a main audiobook File, the kind
// made of Tracks.
func isMainAudioFile(file *models.File) bool {
	return file.FileRole == models.FileRoleMain && models.IsAudiobookFileType(file.FileType)
}

// knownFileChanged reports whether a File already in the library changed on
// disk. An audiobook File changed when its Track list or a Track did.
func (w *Worker) knownFileChanged(ctx context.Context, path string, file *models.File, force bool) (bool, error) {
	if force {
		return true, nil
	}
	if isMainAudioFile(file) {
		if file.ScanError != nil || file.FileModifiedAt == nil {
			return true, nil
		}
		if plan := audioPlansFrom(ctx).forFile(file.ID); plan != nil {
			return plan.changed, nil
		}
		return audioTracksChanged(fileTrackRows(file)), nil
	}
	return fileContentChanged(path, file, false)
}

// scanAudioPathOutsidePlan handles an audio path no regroup in ctx covered:
// it regroups the path's Book directory, then scans the path's File through
// its first Track. It reports handled when it scanned something other than
// the path itself; otherwise the caller scans the path. Files directly in a
// library root are each their own File and aren't regrouped.
func (w *Worker) scanAudioPathOutsidePlan(ctx context.Context, opts ScanOptions, cache *ScanCache) (context.Context, *ScanResult, bool, error) {
	path := opts.FilePath
	if audioPlansFrom(ctx).forPath(path) != nil {
		return ctx, nil, false, nil
	}
	library, err := w.libraryService.RetrieveLibrary(ctx, libraries.RetrieveLibraryOptions{ID: &opts.LibraryID})
	if err != nil {
		return ctx, nil, true, errors.Wrap(err, "failed to retrieve library")
	}
	roots := libraryRoots(library)
	dir := fileutils.AudioBookDir(path, roots)
	if isLibraryRoot(dir, roots) {
		return w.scanRootTrackOfAFile(ctx, opts, roots, cache)
	}
	ctx = withAudioPlans(ctx)
	plans := audioPlansFrom(ctx)
	if !plans.regrouped(dir) {
		log := logger.FromContext(ctx)
		var mu sync.Mutex
		groups, err := w.regroupAudioBookDir(ctx, library, dir, nil, nil, &mu, scanInfo(log, opts.JobLog), scanWarn(ctx, log, opts.JobLog))
		if errors.Is(err, books.ErrStaleAudioRegroup) {
			// Whoever changed the directory's Files scans them; the path
			// is left to the next Scan rather than made a File meanwhile.
			return ctx, nil, true, nil
		}
		if err != nil {
			return ctx, nil, true, err
		}
		w.scanChangedAudioGroups(ctx, opts, groups, path, nil, cache)
	}
	if plans.forPath(path) != nil {
		return ctx, nil, false, nil
	}
	plans.mu.Lock()
	var primary string
	for p, plan := range plans.byPath {
		if slices.Contains(trackPathsOf(plan.tracks), path) {
			primary = p
			break
		}
	}
	plans.mu.Unlock()
	if primary == "" {
		return ctx, nil, false, nil
	}
	opts.FilePath = primary
	result, err := w.scanFileByPath(ctx, opts, cache)
	return ctx, result, true, err
}

// scanRootTrackOfAFile handles an audio path directly in a library root
// that is a Track of a File other than its first, as when the user combined
// Files there: it scans that File rather than making the Track a File. A
// Scan of the whole library scans the File through its first Track's path
// or its Book directory's regroup, so it skips the path, unless that first
// Track is gone or out of the library: then the File's first Track left in
// the library scans it. So does a File's first Track when another of its
// Tracks left the library, which an unchanged File's scan would miss. It
// reports handled false for any other path, which the caller scans as its
// own File.
func (w *Worker) scanRootTrackOfAFile(ctx context.Context, opts ScanOptions, roots []string, cache *ScanCache) (context.Context, *ScanResult, bool, error) {
	path := opts.FilePath
	if cache != nil {
		scan := func(file *models.File) (context.Context, *ScanResult, bool, error) {
			result, err := w.scanFileByID(ctx, ScanOptions{FileID: file.ID, ForceRefresh: opts.ForceRefresh, JobLog: opts.JobLog}, cache)
			return ctx, result, true, err
		}
		if file := cache.GetKnownFile(path); file != nil {
			if isPinnedFile(file) && slices.ContainsFunc(file.Tracks, func(t *models.FileTrack) bool { return !withinRoots(t.Filepath, roots) }) {
				return scan(file)
			}
			return ctx, nil, false, nil
		}
		if !cache.IsKnownPath(path) {
			return ctx, nil, false, nil
		}
		if file := cache.KnownTrackOwner(path); file != nil && trackToScanFrom(file, roots) == path {
			return scan(file)
		}
		return ctx, nil, true, nil
	}
	file, err := w.bookService.RetrieveFile(ctx, books.RetrieveFileOptions{Filepath: &path, LibraryID: &opts.LibraryID})
	if err == nil && file != nil {
		return ctx, nil, false, nil
	}
	if err != nil && !errors.Is(err, errcodes.NotFound("File")) {
		return ctx, nil, true, errors.Wrap(err, "failed to check if file exists")
	}
	fileID, err := w.bookService.RetrieveFileIDByTrackPath(ctx, opts.LibraryID, path)
	if errors.Is(err, errcodes.NotFound("File")) {
		return ctx, nil, false, nil
	}
	if err != nil {
		return ctx, nil, true, err
	}
	result, err := w.scanFileByID(ctx, ScanOptions{FileID: fileID, ForceRefresh: opts.ForceRefresh, JobLog: opts.JobLog}, nil)
	return ctx, result, true, err
}

// trackToScanFrom returns the path a Scan of the whole library scans a
// File from: its own when that is on disk in the library, or else its first
// Track that is, or "" when none is.
func trackToScanFrom(file *models.File, roots []string) string {
	paths := append([]string{file.Filepath}, models.TrackPaths(file.Tracks)...)
	for _, p := range paths {
		if _, err := os.Stat(p); err == nil && withinRoots(p, roots) {
			return p
		}
	}
	return ""
}

// scanChangedAudioGroups scans the Files a regroup outside a full Scan
// changed, which no one else would scan: Files made of Tracks that left
// another File, and Files that gained or lost Tracks. The caller scans the
// group holding except, or the File exceptFileID, itself.
func (w *Worker) scanChangedAudioGroups(ctx context.Context, opts ScanOptions, groups []*audioGroupPlan, except string, exceptFileIDs []int, cache *ScanCache) {
	for _, plan := range groups {
		if !plan.changed || slices.Contains(trackPathsOf(plan.tracks), except) {
			continue
		}
		scanOpts := ScanOptions{FilePath: plan.primaryPath(), LibraryID: opts.LibraryID, JobLog: opts.JobLog}
		var err error
		if plan.file == nil {
			_, err = w.scanFileByPath(ctx, scanOpts, cache)
		} else {
			if slices.Contains(exceptFileIDs, plan.file.ID) {
				continue
			}
			_, err = w.scanFileByID(ctx, ScanOptions{FileID: plan.file.ID, JobLog: opts.JobLog}, cache)
		}
		if err != nil {
			logger.FromContext(ctx).Warn("failed to scan regrouped audiobook File", logger.Data{"path": scanOpts.FilePath, "error": err.Error()})
		}
	}
}

// ensureAudioRegroup regroups the Book directory of an audiobook File that
// no regroup in ctx covered yet, and returns the id of the File it is after
// that: its own, or the one it was merged into.
func (w *Worker) ensureAudioRegroup(ctx context.Context, file *models.File, logInfo, logWarn func(string, logger.Data)) (context.Context, int, error) {
	ctx = withAudioPlans(ctx)
	plans := audioPlansFrom(ctx)
	if target, ok := plans.mergedTarget(file.ID); ok {
		return ctx, target, nil
	}
	if plans.forFile(file.ID) != nil {
		return ctx, file.ID, nil
	}
	library, err := w.libraryService.RetrieveLibrary(ctx, libraries.RetrieveLibraryOptions{ID: &file.LibraryID})
	if err != nil {
		return ctx, file.ID, errors.Wrap(err, "failed to retrieve library")
	}
	roots := libraryRoots(library)
	dir := fileutils.AudioBookDir(file.Filepath, roots)
	var mu sync.Mutex
	var groups []*audioGroupPlan
	combined := isPinnedFile(file) && len(file.Tracks) > 1
	switch {
	case isLibraryRoot(dir, roots) || (combined && !withinRoots(file.Filepath, roots)):
		// Files directly in a library folder are never grouped, so only
		// one the user combined there has Tracks to look after, as does
		// one whose first Track's folder left the library: its Tracks
		// still in the library stay.
		if !combined {
			return ctx, file.ID, nil
		}
		var paths []string
		for _, row := range file.Tracks {
			if fileutils.AudioBookDir(row.Filepath, roots) == dir && withinRoots(row.Filepath, roots) {
				paths = append(paths, row.Filepath)
			}
		}
		groups, err = w.regroupAudioFiles(ctx, library, dir, []*models.File{file}, paths, nil, &mu, logInfo, logWarn)
	case plans.regrouped(dir):
		return ctx, file.ID, nil
	default:
		groups, err = w.regroupAudioBookDir(ctx, library, dir, nil, nil, &mu, logInfo, logWarn)
	}
	if err != nil {
		return ctx, file.ID, err
	}
	target, merged := plans.mergedTarget(file.ID)
	if !merged {
		target = file.ID
	}
	w.scanChangedAudioGroups(ctx, ScanOptions{LibraryID: file.LibraryID}, groups, "", []int{file.ID, target}, nil)
	return ctx, target, nil
}

// audioFileChanged reports whether an audiobook File's Tracks changed since
// it was last scanned: the regroup's verdict, or else a stat of each Track.
func (w *Worker) audioFileChanged(ctx context.Context, file *models.File, tracks []*models.FileTrack) bool {
	if plan := audioPlansFrom(ctx).forFile(file.ID); plan != nil {
		return plan.changed
	}
	return audioTracksChanged(tracks)
}
