package worker

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gabriel-vasile/mimetype"
	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/plugins"
	"github.com/shishobooks/shisho/pkg/reading"
	"github.com/shishobooks/shisho/pkg/search"
	"github.com/shishobooks/shisho/pkg/uploads"
)

// The worker is how an Upload reads its files and adds them (ADR 0040): it
// parses them with the parsers a Scan uses, plugins' included, and imports
// them through the Scan's own path with enrichers off. While a Book is being
// added its folder is claimed, so neither a Scan nor the folder monitor
// imports a file there first, groups it by folder, or enriches it.

// ParseUpload reads the metadata of a file held for an Upload, as a Scan
// would read it in a Library. A DRM-protected file returns
// mediafile.ErrDRMProtected, and one whose contents aren't the type its
// name says returns uploads.ErrMislabeled, as a Scan checks before
// converting it.
// Its Title is the one a Scan would give a Book of it on its own: the
// metadata's, else one from name, the file's name as chosen.
func (w *Worker) ParseUpload(ctx context.Context, path, name, fileType string) (*mediafile.ParsedMetadata, error) {
	if _, expected, err := checkExpectedMimeType(path); err != nil {
		return nil, err
	} else if !expected {
		return nil, uploads.ErrMislabeled
	}
	metadata, err := w.parseFileMetadata(ctx, path, fileType)
	if err != nil {
		return nil, err
	}
	if metadata == nil {
		metadata = &mediafile.ParsedMetadata{}
	}
	metadata.Title = deriveInitialTitle(name, true, metadata)
	if models.IsAudiobookFileType(fileType) && len(metadata.Narrators) == 0 {
		// As a Track's narrators are when its tags have none.
		metadata.Narrators = extractNarratorsFromFilepath(name, "", true)
	}
	return metadata, nil
}

// UploadFileTypeSupported reports whether a file of fileType can be added
// as a Book's main file: a built-in ebook or comic type, or one a plugin's
// file parser opens.
func (w *Worker) UploadFileTypeSupported(fileType string) bool {
	if models.IsBuiltInFileType(fileType) {
		return true
	}
	if w.pluginManager == nil {
		return false
	}
	_, ok := w.pluginManager.RegisteredFileExtensions()[fileType]
	return ok
}

// ImportUpload imports a file an Upload placed in a Library, through the
// Scan's import path with enrichers off, and returns the File and Book it
// made. Files placed in one folder join one Book, or the Book opts names. A
// supplement is recorded as one of that Book's, as a Scan records the
// supplements in a Book's folder, and a main file the Scan's rules would
// make a supplement, as a PDF named like a map, stays a main file.
//
// An audio file joins a File of its Book's folder as a Track, as a Scan
// groups them, except the Files opts.KeepFileIDs names, which keep their
// Tracks. Nothing is organized: OrganizeUploadedBook does that once the
// Book's files are in.
func (w *Worker) ImportUpload(ctx context.Context, libraryID int, path string, opts uploads.ImportOptions) (fileID, bookID int, err error) {
	if opts.Supplement {
		return w.importUploadedSupplement(ctx, libraryID, path, opts.IntoBookID)
	}
	ctx = withUploadImport(ctx, uploadImport{oneOfTracks: opts.OneOfTracks, readFolderAs: opts.ReadFolderAs}, opts.KeepFileIDs...)
	result, err := w.scanInternal(ctx, ScanOptions{FilePath: path, LibraryID: libraryID, IntoBookID: opts.IntoBookID, SkipPlugins: true}, nil)
	if err != nil {
		return 0, 0, err
	}
	if result == nil || result.File == nil || result.Book == nil {
		return 0, 0, errors.Errorf("%s wasn't imported", path)
	}
	if result.File.FileRole == models.FileRoleSupplement {
		if err := w.bookService.PromoteSupplementToMain(ctx, result.File.ID); err != nil {
			return 0, 0, err
		}
	}
	return result.File.ID, result.Book.ID, nil
}

// uploadImportKey marks a context in which an Upload adds files: no
// enricher runs, however the scan was reached, the Book is organized only
// once its files are in, and a regroup leaves the Files in keep as they
// are.
type uploadImportKey struct{}

type uploadImport struct {
	keep map[int]bool
	// oneOfTracks marks a file imported as one of several Tracks of its
	// audiobook, which isn't titled as a File of one Track.
	oneOfTracks bool
	// readFolderAs is the name the Book's folder would have had, had the
	// Upload not numbered it to keep it apart from another, which a file
	// naming no title is titled after.
	readFolderAs string
}

func withUploadImport(ctx context.Context, ui uploadImport, keep ...int) context.Context {
	ui.keep = map[int]bool{}
	for _, id := range keep {
		ui.keep[id] = true
	}
	return withBookOrganizeDeferred(context.WithValue(ctx, uploadImportKey{}, &ui))
}

func uploadImportFrom(ctx context.Context) *uploadImport {
	ui, _ := ctx.Value(uploadImportKey{}).(*uploadImport)
	return ui
}

// keptByUpload reports whether an Upload adding files keeps a File's
// Tracks as they are.
func keptByUpload(ctx context.Context, fileID int) bool {
	ui := uploadImportFrom(ctx)
	return ui != nil && ui.keep[fileID]
}

// ArrangeUploadedAudio makes the audiobook Files of Book bookID hold the
// Tracks in groups, each group one File with its Tracks in the order
// given, as the user's corrections in an Upload said: Files are combined
// and reordered as a user's Combine and Reorder Tracks do, which pins them.
// A File a Scan would then group or order differently, such as one
// recording beside another of the same narrators, is pinned too, so later
// Scans keep it (ADR 0035).
func (w *Worker) ArrangeUploadedAudio(ctx context.Context, bookID int, groups [][]int) error {
	ctx = withUploadImport(ctx, uploadImport{})
	owners := func() (map[int]*models.File, []*models.File, error) {
		book, err := w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &bookID})
		if err != nil {
			return nil, nil, err
		}
		owner := map[int]*models.File{}
		var audio []*models.File
		for _, f := range book.Files {
			if !isMainAudioFile(f) {
				continue
			}
			full, err := w.bookService.RetrieveFileWithRelations(ctx, f.ID)
			if err != nil {
				return nil, nil, err
			}
			audio = append(audio, full)
			for _, t := range full.Tracks {
				owner[t.ID] = full
			}
		}
		return owner, audio, nil
	}

	// Combine each group spread over several Files, one at a time, since
	// each changes the Files.
	for range len(groups) + 1 {
		owner, _, err := owners()
		if err != nil {
			return err
		}
		var combine []int
		for _, g := range groups {
			var ids []int
			for _, trackID := range g {
				if f := owner[trackID]; f != nil && !slices.Contains(ids, f.ID) {
					ids = append(ids, f.ID)
				}
			}
			if len(ids) > 1 {
				combine = ids
				break
			}
		}
		if combine == nil {
			break
		}
		if err := w.CombineAudioFiles(ctx, bookID, combine); err != nil {
			return err
		}
	}

	owner, _, err := owners()
	if err != nil {
		return err
	}
	for _, g := range groups {
		if len(g) == 0 {
			continue
		}
		f := owner[g[0]]
		if f == nil {
			return errors.Errorf("uploaded Track %d isn't in an audiobook File of book %d", g[0], bookID)
		}
		current := make([]int, 0, len(f.Tracks))
		for _, t := range fileTrackRows(f) {
			current = append(current, t.ID)
		}
		if slices.Equal(current, g) {
			continue
		}
		if !sameIDs(current, g) {
			return errors.Errorf("file %d holds other Tracks than an uploaded audiobook's", f.ID)
		}
		if err := w.ReorderAudioTracks(ctx, f.ID, current, g); err != nil {
			return err
		}
	}

	owner, audio, err := owners()
	if err != nil {
		return err
	}
	for _, g := range groups {
		if len(g) == 0 {
			continue
		}
		f := owner[g[0]]
		if f == nil {
			return errors.Errorf("uploaded Track %d isn't in an audiobook File of book %d", g[0], bookID)
		}
		if isPinnedFile(f) || !scanRegroups(f, audio) {
			continue
		}
		f.Grouping = models.FileGroupingCombined
		if len(f.Tracks) < 2 {
			f.Grouping = models.FileGroupingSplit
		}
		if err := w.bookService.UpdateFile(ctx, f, books.UpdateFileOptions{Columns: []string{"grouping"}}); err != nil {
			return err
		}
	}
	return nil
}

func sameIDs(a, b []int) bool {
	return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
}

// scanRegroups reports whether a Scan would give an audiobook File other
// Tracks, or another order, than it has, beside the other audiobook Files
// of its Book as they're stored: as when it would merge with another of
// the same File Type and narrators.
func scanRegroups(file *models.File, files []*models.File) bool {
	bookDir := fileutils.AudioBookDir(file.Filepath, nil)
	var tracks []*diskTrack
	var stored []*models.File
	for _, f := range files {
		clone := *f
		if f.ID == file.ID {
			clone.Grouping = models.FileGroupingAutomatic
		}
		stored = append(stored, &clone)
		for _, row := range fileTrackRows(f) {
			if fileutils.AudioBookDir(row.Filepath, nil) != bookDir && f.ID != file.ID {
				continue
			}
			copied := *row
			tracks = append(tracks, &diskTrack{path: row.Filepath, fileType: f.FileType, track: &copied, owner: f})
		}
	}
	for _, plan := range planAudioGroups(bookDir, tracks, stored, nil) {
		if plan.file == nil || plan.file.ID != file.ID {
			continue
		}
		return len(plan.merges) > 0 || !slices.Equal(trackPathsOf(plan.tracks), models.TrackPaths(fileTrackRows(file)))
	}
	return true
}

// JoinUploadedTracks adds the audio files an Upload placed beside an
// audiobook File to it as Tracks. order is every Track the File is to
// have, in play order: its own by id, and the new ones by path. listed are
// the File's Tracks in the order the user saw them, so a File changed since
// isn't joined on a stale plan (books.ErrStaleAudioRegroup). Everything
// stored as a time in the File moves with its Track, as when Tracks are
// reordered, and the File is pinned unless a Scan would give it these
// Tracks in this order too. stored is given the new Tracks' ids, in order's
// order, as soon as they're stored and before organizing renames them, and
// they're returned too.
func (w *Worker) JoinUploadedTracks(ctx context.Context, fileID int, listed []int, order []uploads.TrackSlot, stored func(trackIDs []int) error) ([]int, error) {
	ctx = withUploadImport(ctx, uploadImport{})
	file, err := w.bookService.RetrieveFileWithRelations(ctx, fileID)
	if err != nil {
		return nil, err
	}
	if !isMainAudioFile(file) {
		return nil, books.ErrReorderNeedsTracks
	}
	before, err := w.combineTrackRows(ctx, file)
	if err != nil {
		return nil, err
	}
	byID := make(map[int]*models.FileTrack, len(before))
	current := make([]int, len(before))
	for i, t := range before {
		current[i] = t.ID
		byID[t.ID] = t
		if t.DurationSeconds <= 0 {
			return nil, books.ErrReorderUnknownLength
		}
	}
	if !slices.Equal(current, listed) {
		return nil, books.ErrStaleAudioRegroup
	}
	after := make([]*models.FileTrack, 0, len(order))
	var added []*models.FileTrack
	for _, slot := range order {
		if slot.Path == "" {
			t, ok := byID[slot.TrackID]
			if !ok {
				return nil, books.ErrStaleAudioRegroup
			}
			row := *t
			after = append(after, &row)
			continue
		}
		stat, err := os.Stat(slot.Path)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		md, err := w.parseAudioTrack(ctx, slot.Path, file.FileType)
		if err != nil {
			return nil, err
		}
		modTime := stat.ModTime()
		row := &models.FileTrack{Filepath: slot.Path, FilesizeBytes: stat.Size(), FileModifiedAt: &modTime}
		applyTrackMetadata(row, md, true)
		after = append(after, row)
		added = append(added, row)
	}
	if len(after) != len(before)+len(added) {
		return nil, books.ErrStaleAudioRegroup
	}
	wasPinned := isPinnedFile(file)
	ids := make([]int, len(added))
	record := func() error {
		for i, t := range added {
			ids[i] = t.ID
		}
		return stored(ids)
	}
	grouping := file.Grouping
	if !wasPinned {
		grouping = models.FileGroupingCombined
	}
	if err := w.applyTrackList(ctx, file, before, after, books.TrackMoves(before, after), grouping, nil, record); err != nil {
		return nil, err
	}
	if !wasPinned {
		if err := w.unpinIfScanAgrees(ctx, fileID); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

// unpinIfScanAgrees makes a combined File automatic again when a Scan would
// give it the same Tracks in the same order anyway, as after an Upload's
// Tracks join it.
func (w *Worker) unpinIfScanAgrees(ctx context.Context, fileID int) error {
	file, err := w.bookService.RetrieveFileWithRelations(ctx, fileID)
	if err != nil {
		return err
	}
	if file.Grouping != models.FileGroupingCombined {
		return nil
	}
	book, err := w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &file.BookID})
	if err != nil {
		return err
	}
	var audio []*models.File
	for _, f := range book.Files {
		if !isMainAudioFile(f) {
			continue
		}
		full, err := w.bookService.RetrieveFileWithRelations(ctx, f.ID)
		if err != nil {
			return err
		}
		audio = append(audio, full)
	}
	if scanRegroups(file, audio) {
		return nil
	}
	file.Grouping = models.FileGroupingAutomatic
	return w.bookService.UpdateFile(ctx, file, books.UpdateFileOptions{Columns: []string{"grouping"}})
}

// RemoveUploadedTracks takes back Tracks an Upload added when their Book
// can't be finished: it moves each to its held path (trackID to path).
// Taken from a File that keeps other Tracks, as ones that joined a library's
// File, everything the File stores as a time moves back with the Tracks it
// falls in, undoing the join, and the File gets grouping, as the join found
// it, when grouping is set. A File left with none is scanned, which removes
// it and, with its last File, the Book.
func (w *Worker) RemoveUploadedTracks(ctx context.Context, fileID int, held map[int]string, grouping string) error {
	ctx = withUploadImport(ctx, uploadImport{})
	file, err := w.bookService.RetrieveFileWithRelations(ctx, fileID)
	if errors.Is(err, errcodes.NotFound("File")) {
		return nil
	}
	if err != nil {
		return err
	}
	before, err := w.combineTrackRows(ctx, file)
	if err != nil {
		return err
	}
	var after, removed []*models.FileTrack
	for _, t := range before {
		if _, ok := held[t.ID]; ok {
			removed = append(removed, t)
		} else {
			row := *t
			after = append(after, &row)
		}
	}
	for _, t := range before {
		dest, ok := held[t.ID]
		if !ok {
			continue
		}
		if _, err := os.Stat(t.Filepath); err == nil {
			if err := fileutils.MoveFile(t.Filepath, dest); err != nil {
				return err
			}
		} else if !os.IsNotExist(err) {
			return errors.WithStack(err)
		}
	}
	if len(removed) == 0 {
		return nil
	}
	if len(after) == 0 {
		_, err = w.scanInternal(ctx, ScanOptions{FileID: fileID}, nil)
		return err
	}
	if grouping == "" {
		grouping = file.Grouping
	}
	return w.applyTrackList(ctx, file, before, after, removalMoves(before, held), grouping, removed, nil)
}

// removalMoves are where each of before's Tracks plays once the Tracks in
// removed are taken out: a kept Track moves up past those, and what falls in
// a removed Track lands as far into the next kept one.
func removalMoves(before []*models.FileTrack, removed map[int]string) []reading.AudioTrackMove {
	starts := models.TrackStarts(before)
	moves := make([]reading.AudioTrackMove, len(before))
	gone := 0.0
	for i, t := range before {
		moves[i] = reading.AudioTrackMove{FromSeconds: starts[i], ToSeconds: starts[i] - gone}
		if _, ok := removed[t.ID]; ok {
			gone += t.DurationSeconds
		}
	}
	return moves
}

// importUploadedSupplement records the file at path as a supplement of
// bookID, or finds the one importing a main file beside it recorded.
func (w *Worker) importUploadedSupplement(ctx context.Context, libraryID int, path string, bookID int) (int, int, error) {
	if bookID == 0 {
		return 0, 0, errors.Errorf("%s is a supplement of no book", path)
	}
	existing, err := w.bookService.RetrieveFile(ctx, books.RetrieveFileOptions{Filepath: &path, LibraryID: &libraryID})
	if err == nil {
		if existing.BookID != bookID {
			return 0, 0, errors.Errorf("%s was imported into book %d, not %d", path, existing.BookID, bookID)
		}
		return existing.ID, existing.BookID, nil
	}
	if !errors.Is(err, errcodes.NotFound("File")) {
		return 0, 0, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return 0, 0, errors.WithStack(err)
	}
	modTime := info.ModTime()
	file := &models.File{
		LibraryID:      libraryID,
		BookID:         bookID,
		Filepath:       path,
		FileType:       models.FileTypeForPath(path),
		FileRole:       models.FileRoleSupplement,
		FilesizeBytes:  info.Size(),
		FileModifiedAt: &modTime,
	}
	if err := w.bookService.CreateFile(ctx, file); err != nil {
		return 0, 0, err
	}
	return file.ID, bookID, nil
}

// UploadConverters names the input converters of a Library that a held
// file named name, at path, is offered to, in the Library's order, as
// scope/id.
func (w *Worker) UploadConverters(ctx context.Context, libraryID int, name, path string) ([]string, error) {
	if w.pluginManager == nil {
		return []string{}, nil
	}
	runtimes, err := w.pluginManager.GetOrderedRuntimes(ctx, models.PluginHookInputConverter, libraryID)
	if err != nil {
		return nil, err
	}
	converters, err := uploadConverters(runtimes, name, path)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, c := range converters {
		names = append(names, c.key)
	}
	return names, nil
}

// uploadConverters are the converters among runtimes, in order, that an
// uploaded file named name, at path, is offered to: those that read its
// extension, as in a Scan. One with a built-in extension is converted only
// when its contents aren't of that type, such as a .cbz that is really a
// RAR, so it goes only to converters that read what it really is.
// It fails when the file can't be read to tell what it is.
func uploadConverters(runtimes []*plugins.Runtime, name, path string) ([]*inputConverter, error) {
	ext := fileExtension(name)
	expected, builtIn := extensionsToScan["."+ext]
	mislabeled := ""
	if builtIn {
		mtype, err := mimetype.DetectFile(path)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		if _, ok := expected[mtype.String()]; !ok {
			mislabeled = mtype.String()
		}
	}
	var out []*inputConverter
	for _, c := range newInputConverters(runtimes) {
		if c.handles(ext) && (!builtIn || (mislabeled != "" && c.readsMIME(mislabeled))) {
			out = append(out, c)
		}
	}
	return out, nil
}

// ConvertUpload offers the file at source to a Library's input converters
// that read its type, in order, and moves the first file one makes, of a
// type Shisho opens, into a folder in dir. It returns that file and the
// converter, or "" for both when none made one. Nothing is recorded: the
// file is held for an Upload, and RecordUploadConversion records it once
// it's added.
func (w *Worker) ConvertUpload(ctx context.Context, libraryID int, source, dir string) (string, string, error) {
	if w.pluginManager == nil {
		return "", "", nil
	}
	runtimes, err := w.pluginManager.GetOrderedRuntimes(ctx, models.PluginHookInputConverter, libraryID)
	if err != nil {
		return "", "", err
	}
	log := logger.FromContext(ctx)
	converters, err := uploadConverters(runtimes, source, source)
	if err != nil {
		return "", "", err
	}
	for _, c := range converters {
		output, err := w.convertUploadWith(ctx, c, source, dir)
		if err != nil {
			log.Warn("converter failed on an uploaded file", plugins.LogData(c.rt.Scope(), c.rt.PluginID(), logger.Data{"path": source, "error": err.Error()}))
			continue
		}
		if output != "" {
			return output, c.key, nil
		}
	}
	return "", "", nil
}

// convertUploadWith runs one converter on source, as a Scan does, and moves
// what it made into dir when Shisho opens it. Nothing is recorded, a time
// out included: a converter is offered an uploaded file only when it's
// checked and when its Book goes to a Library with other converters.
func (w *Worker) convertUploadWith(ctx context.Context, c *inputConverter, source, dir string) (string, error) {
	targetDir, err := fileutils.MkdirTemp(dir, ".convert-*", 0o700)
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(targetDir)
	run := w.runConverter(ctx, c, source, targetDir)
	switch run.outcome {
	case runMade:
	case runNoMIME, runFailed:
		return "", run.err
	case runStrayOutput:
		return "", errors.Errorf("the converter's output %s isn't a file it made", run.output)
	case runUndeclaredType:
		return "", errors.Errorf("the converter made %s, which isn't a type it declares", filepath.Base(run.output))
	case runWrongMIME, runNothingToDo, runDeclined:
		return "", nil
	}
	if !w.UploadFileTypeSupported(models.FileTypeForPath(run.output)) {
		return "", errors.Errorf("the converter made %s, which Shisho doesn't open", filepath.Base(run.output))
	}
	// A folder of its own, since what it made may have the source's name,
	// as when a RAR named .cbz is repacked as a .cbz.
	outDir, err := fileutils.MkdirTemp(dir, ".converted-*", 0o700)
	if err != nil {
		return "", err
	}
	dest := filepath.Join(outDir, filepath.Base(run.output))
	if err := fileutils.MoveNoReplace(run.output, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// RecordUploadConversion records that converter (scope/id) made output
// from source, both placed in a Library by an Upload, as a Scan records a
// conversion it made: no later Scan converts source again.
func (w *Worker) RecordUploadConversion(ctx context.Context, converter, source, output string) error {
	if w.pluginManager == nil || w.pluginService == nil {
		return nil
	}
	scope, id, _ := strings.Cut(converter, "/")
	rt := w.pluginManager.GetRuntime(scope, id)
	if rt == nil {
		return errors.Errorf("converter %s isn't loaded", converter)
	}
	attempt, err := w.pluginService.CurrentConversionAttempt(ctx, rt)
	if err != nil {
		return err
	}
	stat, err := os.Stat(source)
	if err != nil {
		return errors.WithStack(err)
	}
	record := &models.PluginConversion{
		Scope:            scope,
		PluginID:         id,
		SourcePath:       source,
		SourceSize:       stat.Size(),
		SourceModifiedAt: stat.ModTime(),
		PluginVersion:    attempt.Version,
		CodeHash:         attempt.CodeHash,
		SettingsHash:     attempt.SettingsHash,
		Outcome:          models.PluginConversionConverted,
		OutputPath:       &output,
		OutputPlaced:     new(true),
	}
	if placed, err := os.Stat(output); err == nil {
		record.SetOutput(placed)
	}
	w.conversionMu.Lock()
	defer w.conversionMu.Unlock()
	return w.pluginService.SaveConversion(ctx, record)
}

// DeletesConvertedOriginals reports whether converter's originals are
// deleted once converted, by its setting.
func (w *Worker) DeletesConvertedOriginals(ctx context.Context, converter string) (bool, error) {
	if w.pluginManager == nil {
		return false, nil
	}
	scope, id, _ := strings.Cut(converter, "/")
	return w.pluginManager.DeletesOriginals(ctx, scope, id)
}

// OrganizeUploadedBook names and places a Book an Upload added the way a
// Scan would in a Library that organizes its files, indexes it for search,
// and queues the hashes a Scan queues for new Files.
func (w *Worker) OrganizeUploadedBook(ctx context.Context, bookID int, organize bool) error {
	book, err := w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &bookID})
	if err != nil {
		return err
	}
	if organize {
		if err := w.bookService.UpdateBook(ctx, book, books.UpdateBookOptions{OrganizeFiles: true}); err != nil {
			return err
		}
		book, err = w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &bookID})
		if err != nil {
			return err
		}
		for _, f := range book.Files {
			w.ignoreMonitorPath(f.Filepath)
		}
	}
	if w.searchService != nil {
		// Importing a new file leaves its indexing to the caller, as the
		// monitor does for a Book it creates. With no earlier relations,
		// every one the Book has is indexed.
		log := logger.FromContext(ctx)
		w.indexBookRelations(ctx, book, bookRelationsSnapshot{}, func(msg string, data logger.Data) { log.Warn(msg, data) })
		w.searchService.ReindexAffected(ctx, &search.Affected{BookIDs: []int{book.ID}})
	}
	if err := EnsureHashGenerationJob(ctx, w.jobService, book.LibraryID); err != nil {
		logger.FromContext(ctx).Warn("failed to ensure hash generation job", logger.Data{"error": err.Error()})
	}
	return nil
}

// RemoveUploadedFile takes back a File an Upload added when its Book can't
// be finished: it moves the file to heldPath and removes the File through
// the Scan's path for a file gone from disk, which deletes the Book with
// its last File and cleans up the folder.
func (w *Worker) RemoveUploadedFile(ctx context.Context, fileID int, heldPath string) error {
	file, err := w.bookService.RetrieveFile(ctx, books.RetrieveFileOptions{ID: &fileID})
	if errors.Is(err, errcodes.NotFound("File")) {
		// Removed already, as by a Scan.
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := os.Stat(file.Filepath); err == nil {
		if err := fileutils.MoveFile(file.Filepath, heldPath); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return errors.WithStack(err)
	}
	_, err = w.scanInternal(ctx, ScanOptions{FileID: fileID}, nil)
	return err
}

// uploadClaims are the folders Uploads are adding Books to.
type uploadClaims struct {
	mu   sync.RWMutex
	dirs map[string]int
}

// ClaimUploadFolder keeps Scans and the folder monitor out of dir until
// release is called: a Scan counts the files there as present but leaves
// them alone, and the monitor ignores them.
func (w *Worker) ClaimUploadFolder(dir string) (release func()) {
	dir = filepath.Clean(dir)
	w.uploadClaims.mu.Lock()
	if w.uploadClaims.dirs == nil {
		w.uploadClaims.dirs = map[string]int{}
	}
	w.uploadClaims.dirs[dir]++
	w.uploadClaims.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			w.uploadClaims.mu.Lock()
			defer w.uploadClaims.mu.Unlock()
			if w.uploadClaims.dirs[dir]--; w.uploadClaims.dirs[dir] <= 0 {
				delete(w.uploadClaims.dirs, dir)
			}
		})
	}
}

// claimedByUpload reports whether path is in, or is, a folder an Upload is
// adding a Book to.
func (w *Worker) claimedByUpload(path string) bool {
	w.uploadClaims.mu.RLock()
	defer w.uploadClaims.mu.RUnlock()
	if len(w.uploadClaims.dirs) == 0 {
		return false
	}
	path = filepath.Clean(path)
	for dir := range w.uploadClaims.dirs {
		if path == dir || strings.HasPrefix(path, dir+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// uploadExpiryInterval is how often Uploads idle too long are ended.
const uploadExpiryInterval = time.Hour

// startUploads picks up the Uploads Shisho stopped partway through, says
// why uploading is off when it is, and ends idle Uploads from then on.
func (w *Worker) startUploads() {
	if w.uploads == nil {
		return
	}
	w.uploads.Recover(w.ctx)
	if reason, err := w.uploads.DisabledReason(w.ctx); err != nil {
		w.log.Err(err).Warn("failed to check the upload folder")
	} else if reason != nil {
		w.log.Warn(*reason)
	}
	go func() {
		ticker := time.NewTicker(uploadExpiryInterval)
		defer ticker.Stop()
		for {
			if err := w.uploads.Expire(w.ctx); err != nil && w.ctx.Err() == nil {
				w.log.Err(err).Error("failed to end idle uploads")
			}
			select {
			case <-w.ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

// enrichOutcomeKey marks a context in which an Upload fills in a File's
// metadata automatically, which records what the enrichers came to.
type enrichOutcomeKey struct{}

func enrichOutcomeFrom(ctx context.Context) *uploads.EnrichOutcome {
	outcome, _ := ctx.Value(enrichOutcomeKey{}).(*uploads.EnrichOutcome)
	return outcome
}

// pluginLabel is the name a plugin is shown by.
func pluginLabel(rt *plugins.Runtime) string {
	if name := rt.Manifest().Name; name != "" {
		return name
	}
	return rt.PluginID()
}

// IdentifiesInLibrary reports whether a Library has a metadata plugin that
// Identify would search: one that runs for every new file, or only when
// identifying.
func (w *Worker) IdentifiesInLibrary(ctx context.Context, libraryID int) (bool, error) {
	if w.pluginManager == nil {
		return false, nil
	}
	runtimes, err := w.pluginManager.GetManualRuntimes(ctx, models.PluginHookMetadataEnricher, libraryID)
	if err != nil {
		return false, errors.WithStack(err)
	}
	return len(runtimes) > 0, nil
}

// EnrichUploadedFile fills in the metadata of a File an Upload added, with
// the one plugin result a Scan would pick (ADR 0041), searching with its
// Book's title and authors as they are now. It goes through the Scan's own
// path for a File already in the library, so the overwrite rules keep what
// a plugin or a person gave the Book (ADR 0027), and the Book is organized
// as a rescan organizes it.
func (w *Worker) EnrichUploadedFile(ctx context.Context, fileID int) (uploads.EnrichOutcome, error) {
	outcome := &uploads.EnrichOutcome{}
	ctx = context.WithValue(ctx, enrichOutcomeKey{}, outcome)
	result, err := w.scanInternal(ctx, ScanOptions{FileID: fileID}, nil)
	if err != nil {
		return *outcome, err
	}
	if result != nil && result.Book != nil {
		book, err := w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &result.Book.ID})
		if err != nil {
			// Filled in all the same; the monitor may only scan its files
			// again.
			logger.FromContext(ctx).Err(err).Warn("failed to load an uploaded book after filling it in", logger.Data{"book_id": result.Book.ID})
		} else {
			for _, f := range book.Files {
				w.ignoreMonitorPath(f.Filepath)
			}
		}
	}
	return *outcome, nil
}

// SearchUpload searches a Library's metadata plugins as Identify does, for
// a File of a Book an Upload hasn't added yet.
func (w *Worker) SearchUpload(ctx context.Context, libraryID int, params plugins.IdentifySearch, file *models.File) (*plugins.PluginSearchResponse, error) {
	if w.identify == nil {
		return &plugins.PluginSearchResponse{Results: []plugins.EnrichSearchResult{}}, nil
	}
	return w.identify.Search(ctx, libraryID, params, file)
}

// ValidateUploadMatch checks a match the user took in an Upload as
// Identify's apply does.
func (w *Worker) ValidateUploadMatch(payload *plugins.PluginApplyPayload) error {
	if w.identify == nil {
		return errors.New("identify isn't available")
	}
	return w.identify.Validate(payload)
}

// ApplyUploadMatch applies a match the user took in an Upload once its
// Book is added, as Identify's apply does.
func (w *Worker) ApplyUploadMatch(ctx context.Context, payload plugins.PluginApplyPayload) ([]string, error) {
	if w.identify == nil {
		return nil, errors.New("identify isn't available")
	}
	return w.identify.Apply(ctx, payload)
}
