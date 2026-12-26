package worker

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/chapters"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/shishobooks/shisho/pkg/search"
	"github.com/shishobooks/shisho/pkg/sidecar"
	"golang.org/x/text/unicode/norm"
)

// SplitAudioFile splits a main audiobook File of several Tracks into one
// File per Track, each pinned split so no later Scan groups it with
// anything (ADR 0035). The first Track's File keeps the File's id; the
// reading record and edited chapters move by time to the File of the Track
// they fall in. Every resulting File is scanned again, which gives it the
// cover and default chapters of its own Track and organizes it. A File whose
// embedded title can't tell it apart is named after its file on disk first
// (splitFileNames). It returns the Files' ids in play order.
func (w *Worker) SplitAudioFile(ctx context.Context, fileID int) ([]int, error) {
	file, err := w.bookService.RetrieveFileWithRelations(ctx, fileID)
	if err != nil {
		return nil, err
	}
	if !isMainAudioFile(file) || len(file.Tracks) < 2 {
		return nil, books.ErrSplitNeedsTracks
	}
	if w.searchService != nil {
		affected := w.searchService.CollectAffected(ctx, search.Affected{BookIDs: []int{file.BookID}})
		defer w.searchService.ReindexAffected(ctx, affected)
	}

	// What is read to name the Files is kept for their scans.
	ctx = withParsedTracks(ctx)
	names, err := w.namesForSplit(ctx, file)
	if err != nil {
		return nil, err
	}
	parts, source := splitEditedChapters(file)
	ids, err := w.bookService.SplitAudioFile(ctx, books.AudioSplit{
		File:            file,
		Names:           names,
		Chapters:        parts,
		ChapterSource:   source,
		ReplaceChapters: chapters.ReplaceChaptersWithSourceTx,
	})
	if err != nil {
		return nil, err
	}
	logger.FromContext(ctx).Info("split audiobook File", logger.Data{"file_id": file.ID, "files": ids})
	w.rescanRegroupedFiles(ctx, ids)
	return ids, nil
}

// CombineAudioFiles combines main audiobook Files of one Book and File Type
// into one File pinned combined, whose Tracks are theirs in the
// order given (ADR 0035). The first File keeps its id and the others merge
// into it, giving it their reading record, as an automatic merge does. The
// File is scanned again, which rebuilds its default chapters and organizes
// it.
func (w *Worker) CombineAudioFiles(ctx context.Context, bookID int, fileIDs []int) error {
	files := make([]*models.File, 0, len(fileIDs))
	for _, id := range fileIDs {
		f, err := w.bookService.RetrieveFileWithRelations(ctx, id)
		if err != nil {
			return err
		}
		files = append(files, f)
	}
	if err := checkCombinable(bookID, files); err != nil {
		return err
	}
	target := files[0]

	list := books.AudioTrackList{
		FileID:          target.ID,
		BookID:          target.BookID,
		DurationSeconds: target.AudiobookDurationSeconds,
		UpdatedAt:       target.UpdatedAt,
		Grouping:        models.FileGroupingCombined,
	}
	shifts := map[int]float64{}
	var at float64
	for i, f := range files {
		shifts[f.ID] = at
		rows, err := w.combineTrackRows(ctx, f)
		if err != nil {
			return err
		}
		var duration float64
		unknown := false
		for _, t := range rows {
			list.Tracks = append(list.Tracks, t)
			duration += t.DurationSeconds
			unknown = unknown || t.DurationSeconds <= 0
		}
		// Where the next File starts is where its reading record goes, so
		// only the last File may be of a length no one can read.
		if unknown && i < len(files)-1 {
			return books.ErrCombineUnknownLength
		}
		// A length read from disk stands in for one never stored, so the
		// File's positions kept as percentages alone turn into times.
		before := duration
		if f.AudiobookDurationSeconds != nil && *f.AudiobookDurationSeconds > 0 {
			before = *f.AudiobookDurationSeconds
		}
		if i == 0 {
			list.ReadDurationSeconds = before
		} else {
			list.Merges = append(list.Merges, books.AudioMerge{FileID: f.ID, BookID: f.BookID, ShiftSeconds: at, DurationSeconds: before, UpdatedAt: f.UpdatedAt})
		}
		at += duration
	}
	list.JoinedChapters, list.ChapterSource = joinEditedChapters(files, shifts)
	list.ClearName = namedAsPart(files)

	if w.searchService != nil {
		affected := w.searchService.CollectAffected(ctx, search.Affected{BookIDs: []int{bookID}})
		defer w.searchService.ReindexAffected(ctx, affected)
	}
	if _, err := w.bookService.ApplyAudioRegroup(ctx, books.AudioRegroup{
		LibraryID:       target.LibraryID,
		Lists:           []books.AudioTrackList{list},
		ReplaceChapters: chapters.ReplaceChaptersWithSourceTx,
	}); err != nil {
		return err
	}

	log := logger.FromContext(ctx)
	var mu sync.Mutex
	for _, f := range files[1:] {
		log.Info("combined audiobook File", logger.Data{"file_id": f.ID, "into_file_id": target.ID})
		w.removeMergedFileArtifacts(f, nil, &mu, scanWarn(ctx, log, nil))
	}
	w.rescanRegroupedFiles(ctx, []int{target.ID})
	return nil
}

// ReorderAudioTracks plays the Tracks of a main audiobook File of several
// Tracks in the order of trackIDs (ADR 0035). listedTrackIDs are its
// Tracks in the order the user's list showed them, and trackIDs gives each
// of them a place, which the handler checks. A File whose Tracks are no
// longer those, in that order, was changed since the list was made, as by
// another reorder, a Split, or a Scan, so the list is stale and nothing
// changes. See applyTrackOrder for what a new order changes.
func (w *Worker) ReorderAudioTracks(ctx context.Context, fileID int, listedTrackIDs, trackIDs []int) error {
	file, err := w.bookService.RetrieveFileWithRelations(ctx, fileID)
	if err != nil {
		return err
	}
	if !isMainAudioFile(file) {
		return books.ErrReorderNeedsTracks
	}
	before, err := w.combineTrackRows(ctx, file)
	if err != nil {
		return err
	}
	current := make([]int, len(before))
	byID := make(map[int]*models.FileTrack, len(before))
	for i, t := range before {
		current[i] = t.ID
		byID[t.ID] = t
	}
	if !slices.Equal(current, listedTrackIDs) {
		return books.ErrStaleAudioRegroup
	}
	if len(before) < 2 {
		return books.ErrReorderNeedsTracks
	}
	for _, t := range before {
		if t.DurationSeconds <= 0 {
			return books.ErrReorderUnknownLength
		}
	}
	if slices.Equal(listedTrackIDs, trackIDs) {
		return nil
	}
	after := make([]*models.FileTrack, len(trackIDs))
	for i, id := range trackIDs {
		t, ok := byID[id]
		if !ok {
			return books.ErrStaleAudioRegroup
		}
		row := *t
		after[i] = &row
	}
	if err := w.applyTrackOrder(ctx, file, before, after); err != nil {
		return err
	}
	logger.FromContext(ctx).Info("reordered audiobook Tracks", logger.Data{"file_id": file.ID, "tracks": trackIDs})
	return nil
}

// applyTrackOrder gives a main audiobook File a new order of Tracks.
// before are its Tracks as stored, in play order with their lengths, and
// after the Tracks it is to have, in play order: before's, and any new one
// without an id. Everything the File stores as a time moves with the Track
// it falls in: its Bookmarks, Reading Sessions (by where each started),
// every user's Reading Position, and its edited chapters. The File is
// pinned, as a Combine pins it, so Scans keep the order. Its cover and
// Sidecar follow a new first Track, a library that organizes renames the
// Tracks so their numbers follow the order, and the File is scanned again,
// which rebuilds its default chapters.
func (w *Worker) applyTrackOrder(ctx context.Context, file *models.File, before, after []*models.FileTrack) error {
	grouping := file.Grouping
	if !isPinnedFile(file) {
		grouping = models.FileGroupingCombined
	}
	return w.applyTrackList(ctx, file, before, after, books.TrackMoves(before, after), grouping, nil, nil)
}

// applyTrackList stores after as file's Tracks, moving what the File stores
// as a time by moves, and deleting the rows of removed, Tracks of before
// that after leaves out. stored, when set, runs once they're stored, with
// after's new rows given their ids, before anything moves on disk. The
// rest is as applyTrackOrder says.
func (w *Worker) applyTrackList(ctx context.Context, file *models.File, before, after []*models.FileTrack, moves []reading.AudioTrackMove, grouping string, removed []*models.FileTrack, stored func() error) error {
	list := books.AudioTrackList{
		FileID:              file.ID,
		BookID:              file.BookID,
		Tracks:              after,
		DurationSeconds:     file.AudiobookDurationSeconds,
		ReadDurationSeconds: sumTrackDurations(before),
		UpdatedAt:           file.UpdatedAt,
		Grouping:            grouping,
		Moves:               moves,
	}
	var freed []string
	for _, t := range removed {
		list.Removed = append(list.Removed, t.ID)
		freed = append(freed, t.Filepath)
	}
	list.JoinedChapters, list.ChapterSource = moveEditedChapters(file, moves)

	if w.searchService != nil {
		affected := w.searchService.CollectAffected(ctx, search.Affected{BookIDs: []int{file.BookID}})
		defer w.searchService.ReindexAffected(ctx, affected)
	}
	oldPath := file.Filepath
	// A Book with no folder of its own names its Sidecar after a File of
	// it, which can be this one's first Track, so where it is now is kept
	// to move it from.
	oldBookSidecar := ""
	if after[0].Filepath != oldPath {
		if book, err := w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &file.BookID}); err == nil {
			oldBookSidecar = sidecar.BookSidecarPathForBook(book)
		}
	}
	if _, err := w.bookService.ApplyAudioRegroup(ctx, books.AudioRegroup{
		LibraryID:       file.LibraryID,
		Lists:           []books.AudioTrackList{list},
		FreedPaths:      freed,
		ReplaceChapters: chapters.ReplaceChaptersWithSourceTx,
	}); err != nil {
		return err
	}
	if stored != nil {
		if err := stored(); err != nil {
			return err
		}
	}

	// The order is stored, so what follows it on disk happens even when the
	// request that made it goes away.
	ctx = context.WithoutCancel(ctx)
	logWarn := scanWarn(ctx, logger.FromContext(ctx), nil)
	library, err := w.libraryService.RetrieveLibrary(ctx, libraries.RetrieveLibraryOptions{ID: &file.LibraryID})
	if err != nil {
		logWarn("failed to retrieve library of reordered audiobook File", logger.Data{"file_id": file.ID, "error": err.Error()})
	}
	if newPath := after[0].Filepath; newPath != oldPath {
		// The cover and Sidecar are named after the first Track, as is a
		// Book kept beside a File directly in a library folder. Left behind,
		// the scan would read the cover again from the audio, over one the
		// user chose, and organizing would find the old Sidecar in its way.
		w.moveFileArtifacts(ctx, file, newPath, logWarn)
		if library != nil {
			roots := libraryRoots(library)
			if isLibraryRoot(fileutils.AudioBookDir(oldPath, roots), roots) {
				if err := w.syncBookFilepathAfterMove(ctx, file, oldPath, newPath, nil); err != nil {
					logWarn("failed to move Book with its audiobook File", logger.Data{"file_id": file.ID, "error": err.Error()})
				} else if book, err := w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &file.BookID}); err != nil {
					logWarn("failed to reload Book of reordered audiobook File", logger.Data{"file_id": file.ID, "error": err.Error()})
				} else if oldBookSidecar != "" {
					// The old first Track is still there, which the sync
					// takes for a copy keeping its Sidecar, so the Book's
					// Sidecar is moved here.
					w.moveBookSidecarFrom(ctx, book, []string{oldBookSidecar})
				}
			}
		}
	}
	// Organized before the scan, so default chapters named after organized
	// Track numbers are numbered in the new order.
	if library != nil && library.OrganizeFileStructure {
		w.organizeTrackFile(ctx, file.ID, library, logWarn)
	}
	w.rescanRegroupedFiles(ctx, []int{file.ID})
	return nil
}

// organizeTrackFile renames the Tracks of an audiobook File of several, in
// a library that organizes its files, so their numbers follow their order.
func (w *Worker) organizeTrackFile(ctx context.Context, fileID int, library *models.Library, logWarn func(string, logger.Data)) {
	file, err := w.bookService.RetrieveFileWithRelations(ctx, fileID)
	if err != nil {
		logWarn("failed to reload audiobook File to organize", logger.Data{"file_id": fileID, "error": err.Error()})
		return
	}
	if file.Book == nil || !file.IsMultiTrack() {
		return
	}
	opts := w.fileOrganizeOptions(ctx, file, file.Book)
	if err := w.bookService.OrganizeTrackFile(ctx, file, fileutils.AudioBookDir(file.Filepath, libraryRoots(library)), opts, false); err != nil {
		logWarn("failed to rename reordered Tracks", logger.Data{"file_id": fileID, "error": err.Error()})
	}
}

func sumTrackDurations(tracks []*models.FileTrack) float64 {
	var total float64
	for _, t := range tracks {
		total += t.DurationSeconds
	}
	return total
}

// moveEditedChapters returns a File's edited chapters moved with its
// Tracks: each goes as far as the Track it starts in (moves, from
// books.TrackMoves). A chapter keeps its children that move as far as it
// does; one whose Track moved apart from its parent's becomes a chapter of
// its own. Chapters read from the File's own audio come back from its scan,
// so for them it returns no source.
func moveEditedChapters(file *models.File, moves []reading.AudioTrackMove) ([]mediafile.ParsedChapter, string) {
	if !hasEditedChapters(file) {
		return nil, ""
	}
	// A chapter keeps its place within its Track. Track starts are cut down
	// to whole milliseconds as chapter starts are, so one at a Track's
	// start stays at it.
	shiftMs := func(ms int64) int64 {
		m, ok := reading.TrackMoveAt(moves, float64(ms)/1000)
		if !ok {
			return 0
		}
		return wholeMs(m.ToSeconds) - wholeMs(m.FromSeconds)
	}
	var top []mediafile.ParsedChapter
	// place returns ch, which starts at start, moved, with the children
	// that move with it; the others join the top level.
	var place func(ch *models.Chapter, start int64) mediafile.ParsedChapter
	place = func(ch *models.Chapter, start int64) mediafile.ParsedChapter {
		shift := shiftMs(start)
		moved := start + shift
		parsed := mediafile.ParsedChapter{Title: ch.Title, StartTimestampMs: &moved}
		for _, child := range ch.Children {
			childStart := chapterStartMs(child, start)
			placed := place(child, childStart)
			if shiftMs(childStart) == shift {
				parsed.Children = append(parsed.Children, placed)
			} else {
				top = append(top, placed)
			}
		}
		sortParsedChapters(parsed.Children)
		return parsed
	}
	for _, ch := range models.ChapterTree(file.Chapters) {
		top = append(top, place(ch, chapterStartMs(ch, 0)))
	}
	sortParsedChapters(top)
	return top, *file.ChapterSource
}

// wholeMs cuts seconds down to whole milliseconds, as a chapter start built
// from them is.
func wholeMs(seconds float64) int64 {
	return int64(math.Floor(seconds * 1000))
}

func sortParsedChapters(chapters []mediafile.ParsedChapter) {
	slices.SortStableFunc(chapters, func(a, b mediafile.ParsedChapter) int {
		return cmp.Compare(deref(a.StartTimestampMs), deref(b.StartTimestampMs))
	})
}

// namedAsPart reports whether the first of the Files a Combine joins has a
// name a Split gave it, such as "Tidewater - Part 1", which doesn't name
// the whole. A name every File has is the whole's already. A name its user
// typed after the Split looks the same and goes too.
func namedAsPart(files []*models.File) bool {
	target := files[0]
	if target.Grouping != models.FileGroupingSplit || deref(target.NameSource) != models.DataSourceManual {
		return false
	}
	return slices.ContainsFunc(files[1:], func(f *models.File) bool {
		return deref(f.Name) != deref(target.Name)
	})
}

// namesForSplit returns the name each Track's File takes in a Split of file,
// or "" for one its own scan names well. What it reads of each Track is
// kept in ctx's audio plans for that scan.
func (w *Worker) namesForSplit(ctx context.Context, file *models.File) ([]string, error) {
	embedded := make([]string, len(file.Tracks))
	same := true
	for i, t := range file.Tracks {
		if err := ctx.Err(); err != nil {
			return nil, errors.WithStack(err)
		}
		// A Track that can't be read gets no title, so its file names it.
		title, err := w.splitTrackTitle(ctx, file.FileType, t.Filepath)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, errors.WithStack(ctxErr)
			}
			logger.FromContext(ctx).Warn("failed to read the title of a Track to split", logger.Data{"file_id": file.ID, "path": t.Filepath, "error": err.Error()})
		}
		embedded[i] = title
		same = same && titleKey(embedded[i]) == titleKey(embedded[0])
	}
	bookTitle := ""
	if file.Book != nil {
		bookTitle = file.Book.Title
	}
	// A title the user gave the whole stands in for the one its Tracks share.
	if same && deref(file.NameSource) == models.DataSourceManual && file.HasName() {
		for i := range embedded {
			embedded[i] = *file.Name
		}
	}
	return splitFileNames(models.TrackPaths(file.Tracks), embedded, bookTitle), nil
}

// splitTrackTitle returns the title a scan of the Track at path gives it as
// a File of its own, and keeps what it read for that scan.
func (w *Worker) splitTrackTitle(ctx context.Context, fileType, path string) (string, error) {
	stat, err := os.Stat(path)
	if err != nil {
		return "", errors.WithStack(err)
	}
	md, err := w.parseAudioTrack(ctx, path, fileType)
	if err != nil {
		return "", err
	}
	// Not every parser stops when ctx does.
	if err := ctx.Err(); err != nil {
		return "", errors.WithStack(err)
	}
	if parsed, _ := ctx.Value(parsedTracksKey{}).(*parsedTracks); parsed != nil {
		parsed.keep(path, &parsedTrack{md: md, size: stat.Size(), modTime: stat.ModTime()}, w.coverBudget())
	}
	row := &models.FileTrack{Filepath: path}
	return strings.TrimSpace(combineAudioMetadata(fileType, []*models.FileTrack{row}, []*mediafile.ParsedMetadata{md}).Title), nil
}

// bracedNarratorRE matches the `{Narrator}` an audiobook's file name holds,
// which organizing adds again.
var bracedNarratorRE = regexp.MustCompile(`\s*\{[^}]*\}`)

// splitFileNames names the Files a Split makes, given each Track's path and
// embedded title. A title no other Track has already names its File, so it
// gets "" and its scan names it. The parts of one audiobook share a title,
// which would leave identical Files that organizing can only number
// "(1)", so each is named after its file: its name when that holds the
// title, else the title and its name, as in "Tidewater - Part 2". When those
// clash too, as "01" from two discs do, they are numbered in play order.
// bookTitle stands in for a missing title.
func splitFileNames(paths, embedded []string, bookTitle string) []string {
	titles := make(map[string]int, len(embedded))
	for _, t := range embedded {
		titles[titleKey(t)]++
	}
	names := make([]string, len(paths))
	titleOf := func(i int) string {
		return cmp.Or(embedded[i], bookTitle)
	}
	used := map[string]bool{}
	clash := false
	for i, p := range paths {
		if embedded[i] != "" && titles[titleKey(embedded[i])] == 1 {
			used[titleKey(embedded[i])] = true
			continue
		}
		stem := strings.TrimSuffix(filepath.Base(p), models.FileExtensionForPath(p))
		names[i] = titledStem(strings.TrimSpace(bracedNarratorRE.ReplaceAllString(stem, "")), titleOf(i), bookTitle)
	}
	for _, name := range names {
		if name == "" {
			continue
		}
		clash = clash || used[titleKey(name)]
		used[titleKey(name)] = true
	}
	if !clash {
		return names
	}
	width := max(2, len(strconv.Itoa(len(paths))))
	for i := range names {
		if names[i] != "" {
			names[i] = fmt.Sprintf("%s - %0*d", titleOf(i), width, i+1)
		}
	}
	return names
}

// titledStem returns a file name without its extension that holds title,
// or the Book's, adding title in front when it holds neither. The name may
// hold a title as written, as organizing spelled it, or by its words alone,
// so "Dune - Part One" holds "Dune: Part One". A name that starts with the
// title gets it back as written, with the characters a file name can't
// hold, such as a colon.
func titledStem(stem, title, bookTitle string) string {
	if title == "" || stem == "" {
		return cmp.Or(stem, title)
	}
	stem = norm.NFC.String(stem)
	for _, t := range []string{title, bookTitle} {
		if t == "" {
			continue
		}
		t = norm.NFC.String(t)
		for _, spelling := range []string{t, fileutils.GenerateOrganizedFolderName(fileutils.OrganizedNameOptions{Title: t})} {
			if rest, ok := afterTitle(stem, spelling); ok {
				return t + rest
			}
			if holdsWords(stem, spelling) {
				return stem
			}
		}
	}
	return title + " - " + stem
}

// afterTitle returns what follows spelling at the start of stem, if stem
// starts with it as written or by its words.
func afterTitle(stem, spelling string) (string, bool) {
	if n := len(spelling); len(stem) >= n && strings.EqualFold(stem[:n], spelling) {
		if r, _ := utf8.DecodeRuneInString(stem[n:]); n == len(stem) || !isWordRune(r) {
			return stem[n:], true
		}
	}
	have, want := words(stem), words(spelling)
	if len(want) == 0 || len(have) < len(want) || have[0].start != 0 || !wordsMatch(have[:len(want)], want) {
		return "", false
	}
	// What follows the title's last word, such as a closing parenthesis,
	// goes as far as the name has it too.
	rest := stem[have[len(want)-1].end:]
	tail := spelling[want[len(want)-1].end:]
	for _, r := range tail {
		next, size := utf8.DecodeRuneInString(rest)
		if size == 0 || next != r {
			break
		}
		rest = rest[size:]
	}
	return rest, true
}

// holdsWords reports whether stem holds spelling's words in a row.
func holdsWords(stem, spelling string) bool {
	have, want := words(stem), words(spelling)
	if len(want) == 0 {
		return false
	}
	for k := 0; k+len(want) <= len(have); k++ {
		if wordsMatch(have[k:k+len(want)], want) {
			return true
		}
	}
	return false
}

func wordsMatch(a, b []word) bool {
	return slices.EqualFunc(a, b, func(x, y word) bool { return titleKey(x.text) == titleKey(y.text) })
}

// word is a run of letters and digits in a string, with where it starts
// and ends.
type word struct {
	text       string
	start, end int
}

// isWordRune reports whether r is part of a word: a letter, a digit, or a
// mark such as a vowel sign.
func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r)
}

func words(s string) []word {
	var out []word
	start := -1
	for i, r := range s {
		inWord := isWordRune(r)
		switch {
		case inWord && start < 0:
			start = i
		case !inWord && start >= 0:
			out = append(out, word{s[start:i], start, i})
			start = -1
		}
	}
	if start >= 0 {
		out = append(out, word{s[start:], start, len(s)})
	}
	return out
}

// checkCombinable refuses Files a Combine can't join: any that isn't a main
// audiobook File of the Book, and Files of different File Types. Files in
// different Book folders, or directly in a library folder, may be joined:
// the File is pinned, and each folder's regroup keeps its Tracks elsewhere.
func checkCombinable(bookID int, files []*models.File) error {
	for _, f := range files {
		if f.BookID != bookID {
			return books.ErrCombineOtherBook
		}
		if !isMainAudioFile(f) {
			return books.ErrCombineNotAudiobook
		}
		if f.FileType != files[0].FileType {
			return books.ErrCombineMixedTypes
		}
	}
	return nil
}

// combineTrackRows returns a File's Tracks in play order, or one standing
// for the File itself when it has none stored yet. A Track whose length
// isn't stored is read for it, since the Files after it start where it
// ends.
func (w *Worker) combineTrackRows(ctx context.Context, f *models.File) ([]*models.FileTrack, error) {
	rows := fileTrackRows(f)
	if len(f.Tracks) == 0 {
		t := &models.FileTrack{Filepath: f.Filepath, FilesizeBytes: f.FilesizeBytes, FileModifiedAt: f.FileModifiedAt}
		if f.AudiobookDurationSeconds != nil {
			t.DurationSeconds = *f.AudiobookDurationSeconds
		}
		rows = []*models.FileTrack{t}
	}
	for i, t := range rows {
		if t.DurationSeconds > 0 {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, errors.WithStack(err)
		}
		md, err := w.parseAudioTrack(ctx, t.Filepath, f.FileType)
		if err != nil {
			logger.FromContext(ctx).Warn("failed to read the length of a Track to combine", logger.Data{"file_id": f.ID, "path": t.Filepath, "error": err.Error()})
			continue
		}
		if md.Duration <= 0 {
			continue
		}
		read := *t
		read.DurationSeconds = md.Duration.Seconds()
		rows[i] = &read
	}
	return rows, nil
}

// splitEditedChapters returns each Track's share of a File's edited
// chapters, shifted to where the Track starts, with their source. A chapter
// goes to the Track it starts in, with the children that start there too; a
// child that starts in a later Track becomes a chapter of that Track's own.
// Chapters read from the File's own audio come back from each File's scan,
// so for them it returns no source.
func splitEditedChapters(file *models.File) ([][]mediafile.ParsedChapter, string) {
	if !hasEditedChapters(file) {
		return nil, ""
	}
	s := chapterSplit{parts: make([][]mediafile.ParsedChapter, len(file.Tracks))}
	var at float64
	for _, t := range file.Tracks {
		s.startsMs = append(s.startsMs, int64(at*1000))
		at += t.DurationSeconds
	}
	for _, ch := range models.ChapterTree(file.Chapters) {
		start := chapterStartMs(ch, 0)
		part := s.partOf(start)
		s.parts[part] = append(s.parts[part], s.place(ch, start, part))
	}
	for _, part := range s.parts {
		slices.SortStableFunc(part, func(a, b mediafile.ParsedChapter) int {
			return cmp.Compare(deref(a.StartTimestampMs), deref(b.StartTimestampMs))
		})
	}
	return s.parts, *file.ChapterSource
}

// chapterSplit places a File's chapters in the Files its split makes.
type chapterSplit struct {
	startsMs []int64
	parts    [][]mediafile.ParsedChapter
}

// partOf returns the Track a time in the File falls in.
func (s *chapterSplit) partOf(ms int64) int {
	part := 0
	for i, start := range s.startsMs {
		if start <= ms {
			part = i
		}
	}
	return part
}

// place returns ch, which starts at start in part, shifted to the part's
// start, with the children that start in the part. The others go to their
// own parts.
func (s *chapterSplit) place(ch *models.Chapter, start int64, part int) mediafile.ParsedChapter {
	shifted := start - s.startsMs[part]
	parsed := mediafile.ParsedChapter{Title: ch.Title, StartTimestampMs: &shifted}
	for _, child := range ch.Children {
		childStart := chapterStartMs(child, start)
		childPart := s.partOf(childStart)
		if childPart == part {
			parsed.Children = append(parsed.Children, s.place(child, childStart, part))
			continue
		}
		s.parts[childPart] = append(s.parts[childPart], s.place(child, childStart, childPart))
	}
	return parsed
}

// chapterStartMs is a chapter's start, or its parent's when it has none.
func chapterStartMs(ch *models.Chapter, parentMs int64) int64 {
	if ch.StartTimestampMs == nil {
		return parentMs
	}
	return *ch.StartTimestampMs
}

// rescanRegroupedFiles scans Files a Split or Combine changed. A failure
// leaves the File to the next Scan, so it is only logged.
//
// Each File's Sidecar is written again first. It still holds the chapters
// of the File as it was, which the scan would otherwise put back over the
// File's own, since a Sidecar outranks the audio. Edited chapters, already
// moved, go in as stored; the others are left out for the scan to rebuild.
func (w *Worker) rescanRegroupedFiles(ctx context.Context, ids []int) {
	// The regroup is stored, so its Files are read even when the request
	// that made it goes away.
	ctx = context.WithoutCancel(ctx)
	logWarn := scanWarn(ctx, logger.FromContext(ctx), nil)
	scan := make([]int, 0, len(ids))
	for _, id := range ids {
		file, err := w.bookService.RetrieveFileWithRelations(ctx, id)
		if err != nil {
			logWarn("failed to reload regrouped audiobook File", logger.Data{"file_id": id, "error": err.Error()})
			continue
		}
		write := sidecar.WriteFileSidecarFromModel
		if !hasEditedChapters(file) {
			write = func(f *models.File) error { return sidecar.WriteFileSidecarWithChapters(f, nil) }
		}
		if err := write(file); err != nil {
			// The old Sidecar would give the File chapters that aren't its
			// own, so it goes, or the File is not scanned now.
			path := sidecar.FileSidecarPath(file.Filepath)
			if rmErr := os.Remove(path); rmErr != nil && !os.IsNotExist(rmErr) {
				logWarn("failed to write or remove the Sidecar of a regrouped audiobook File, so it is not scanned now", logger.Data{"file_id": id, "error": err.Error(), "remove_error": rmErr.Error()})
				continue
			}
			logWarn("failed to write Sidecar of regrouped audiobook File, so it was removed", logger.Data{"file_id": id, "error": err.Error()})
		}
		scan = append(scan, id)
	}
	for _, id := range scan {
		if _, err := w.scanInternal(ctx, ScanOptions{FileID: id}, nil); err != nil {
			logger.FromContext(ctx).Warn("failed to scan regrouped audiobook File", logger.Data{"file_id": id, "error": err.Error()})
		}
	}
}
