package worker

import (
	"cmp"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/aliases"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/genres"
	"github.com/shishobooks/shisho/pkg/htmlutil"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/people"
	"github.com/shishobooks/shisho/pkg/publishers"
	"github.com/shishobooks/shisho/pkg/series"
	"github.com/shishobooks/shisho/pkg/seriesnum"
	"github.com/shishobooks/shisho/pkg/sortname"
	"github.com/shishobooks/shisho/pkg/tags"
	"github.com/shishobooks/shisho/pkg/uploads"
)

// An Upload's preview (uploads.PreviewRequest) is read here as ImportUpload
// imports its files: each parsed as scanFileCreateNew parses it, at the
// path it would be placed at, and settled into its Book by the rules
// scanFileCore applies, in the same order. It only reads. People, genres,
// tags, series, and publishers are found as the import finds them, by name
// or Alias, and one the import would create has id 0. Sidecars are left
// out: a new Book has none, and a library Book's are Shisho's own copy of
// what's stored, which a scan drops. Neither enrichers, which an import
// skips, nor organizing, which only renames, change what's shown.

// uploadPreview is one preview being worked out.
type uploadPreview struct {
	w       *Worker
	library *models.Library
	// readFolderAs is the name the Book's folder would have had when it's
	// numbered, as the import's uploadImport.readFolderAs.
	readFolderAs string
	// ownerID is the File whose metadata owns the Book's fields, 0 until a
	// Book has a main File.
	ownerID int
	// names hold what each lookup found, so a name the import would create
	// once is one record however many Files name it.
	persons    map[string]*models.Person
	genres     map[string]*models.Genre
	tags       map[string]*models.Tag
	series     map[string]*models.Series
	publishers map[string]*models.Publisher
}

// PreviewUpload is the Book importing req's files would make, or the
// library's Book they join as importing them would leave it.
func (w *Worker) PreviewUpload(ctx context.Context, req uploads.PreviewRequest) (*models.Book, error) {
	library, err := w.libraryService.RetrieveLibrary(ctx, libraries.RetrieveLibraryOptions{ID: &req.LibraryID})
	if err != nil {
		return nil, err
	}
	p := &uploadPreview{
		w:            w,
		library:      library,
		readFolderAs: req.ReadFolderAs,
		persons:      map[string]*models.Person{},
		genres:       map[string]*models.Genre{},
		tags:         map[string]*models.Tag{},
		series:       map[string]*models.Series{},
		publishers:   map[string]*models.Publisher{},
	}
	var book *models.Book
	if req.TargetBookID != 0 {
		if book, err = w.bookService.RetrieveBook(ctx, books.RetrieveBookOptions{ID: &req.TargetBookID}); err != nil {
			return nil, err
		}
		p.ownerID = bookMetadataOwnerID(book, nil)
	}
	for _, pf := range req.Files {
		switch {
		case pf.JoinFileID != 0:
			if err := p.join(ctx, book, pf); err != nil {
				return nil, err
			}
		case pf.Supplement:
			if book == nil {
				return nil, errors.New("a supplement of no book")
			}
			if err := p.supplement(book, pf); err != nil {
				return nil, err
			}
		default:
			if book, err = p.mainFile(ctx, book, pf); err != nil {
				return nil, err
			}
		}
	}
	if book == nil {
		return nil, errors.New("the upload adds no file")
	}
	book.Library = library
	// As a Book is read back: Files by type, then in the order they were
	// made, which is the order they're imported in.
	slices.SortStableFunc(book.Files, func(a, b *models.File) int {
		return cmp.Or(cmp.Compare(a.FileType, b.FileType), cmp.Compare(newFile(a), newFile(b)), cmp.Compare(max(a.ID, 0), max(b.ID, 0)))
	})
	models.ResolveBookFileDisplayNames(book)
	return book, nil
}

// newFile is 1 for a File the preview makes and 0 for one in the library.
func newFile(f *models.File) int {
	if f.ID < 0 {
		return 1
	}
	return 0
}

// UploadCover is the cover importing req's File fileID would give it: one
// beside the path it would be placed at, else the one its parser reads.
func (w *Worker) UploadCover(ctx context.Context, req uploads.PreviewRequest, fileID int) ([]byte, string, error) {
	library, err := w.libraryService.RetrieveLibrary(ctx, libraries.RetrieveLibraryOptions{ID: &req.LibraryID})
	if err != nil {
		return nil, "", err
	}
	bookExists := req.TargetBookID != 0
	for _, pf := range req.Files {
		if pf.ID != fileID {
			if !pf.Supplement && pf.JoinFileID == 0 {
				bookExists = true
			}
			continue
		}
		if pf.Supplement || pf.JoinFileID != 0 {
			return nil, "", nil
		}
		path := pf.Tracks[0].Path
		if bookExists && classifiedAsSupplement(w, path, library) {
			return nil, "", nil
		}
		if existing := fileutils.CoverExistsWithBaseName(filepath.Dir(path), filepath.Base(path)+".cover"); existing != "" {
			data, err := os.ReadFile(existing)
			if err != nil {
				return nil, "", errors.WithStack(err)
			}
			return data, fileutils.MimeTypeFromExtension(filepath.Ext(existing)), nil
		}
		metadata, _, err := w.parsePreviewFile(ctx, pf)
		if err != nil {
			return nil, "", err
		}
		data, mimeType, _ := parsedCover(metadata)
		return data, mimeType, nil
	}
	return nil, "", nil
}

// classifiedAsSupplement reports whether importing a main file at path
// into a Book that exists makes it a supplement first, as a PDF named like
// a map is, which keeps it from the Book's fields and from a cover.
func classifiedAsSupplement(w *Worker, path string, library *models.Library) bool {
	return models.FileTypeForPath(path) == models.FileTypePDF &&
		!isLibraryRoot(filepath.Dir(path), libraryRoots(library)) &&
		looksLikePDFSupplement(filepath.Base(path), w.config.PDFSupplementFilenames)
}

// parsePreviewFile reads pf's held files as the import reads them at the
// paths they'd be placed at, with an audiobook's Tracks as rows.
func (w *Worker) parsePreviewFile(ctx context.Context, pf uploads.PreviewFile) (*mediafile.ParsedMetadata, []*models.FileTrack, error) {
	path := pf.Tracks[0].Path
	fileType := models.FileTypeForPath(path)
	if !models.IsAudiobookFileType(fileType) {
		metadata, err := w.parseFileMetadataNamed(ctx, pf.Tracks[0].Held, filepath.Base(path), fileType)
		return metadata, nil, err
	}
	rows := make([]*models.FileTrack, len(pf.Tracks))
	sources := make([]string, len(pf.Tracks))
	for i, t := range pf.Tracks {
		rows[i] = &models.FileTrack{ID: t.ID, FileID: pf.ID, SortOrder: i + 1, Filepath: t.Path}
		sources[i] = t.Held
	}
	metadata, err := w.parseAudioFileFrom(ctx, fileType, rows, sources)
	return metadata, rows, err
}

// mainFile adds a main file to the Book, making the Book when book is nil,
// as scanFileCreateNew does.
func (p *uploadPreview) mainFile(ctx context.Context, book *models.Book, pf uploads.PreviewFile) (*models.Book, error) {
	w := p.w
	path := pf.Tracks[0].Path
	fileType := models.FileTypeForPath(path)
	metadata, tracks, err := w.parsePreviewFile(ctx, pf)
	if err != nil {
		return nil, err
	}

	tempBookPath := filepath.Dir(path)
	if tracks != nil {
		tempBookPath = fileutils.AudioBookDir(path, libraryRoots(p.library))
	}
	isRootLevelFile := isLibraryRoot(tempBookPath, libraryRoots(p.library))
	fpBookPath := tempBookPath
	if isRootLevelFile {
		fpBookPath = path
	}
	if p.readFolderAs != "" && !isRootLevelFile && metadata != nil && strings.TrimSpace(metadata.Title) == "" {
		// As the import reads it: from the name the folder would have had.
		metadata.Title = deriveInitialTitle(filepath.Join(filepath.Dir(tempBookPath), p.readFolderAs, filepath.Base(path)), false, nil)
		if metadata.FieldDataSources == nil {
			metadata.FieldDataSources = map[string]string{}
		}
		metadata.FieldDataSources["title"] = models.DataSourceFilepath
	}
	applyFilepathFallbacks(metadata, path, fpBookPath, fileType, isRootLevelFile)

	bookKnown := book != nil
	if book == nil {
		title := deriveInitialTitle(path, isRootLevelFile, metadata)
		titleSource := models.DataSourceFilepath
		if metadata != nil && strings.TrimSpace(metadata.Title) != "" {
			titleSource = metadata.SourceForField("title")
		}
		book = &models.Book{
			LibraryID:       p.library.ID,
			Filepath:        tempBookPath,
			Title:           title,
			TitleSource:     titleSource,
			SortTitle:       sortname.ForTitle(title),
			SortTitleSource: titleSource,
			AuthorSource:    models.DataSourceFilepath,
		}
	}

	file := &models.File{
		ID:        pf.ID,
		LibraryID: p.library.ID,
		BookID:    book.ID,
		Filepath:  path,
		FileType:  fileType,
		FileRole:  models.FileRoleMain,
		Tracks:    tracks,
		UpdatedAt: lastChanged(pf),
	}
	file.CreatedAt = file.UpdatedAt
	if tracks != nil {
		file.FilesizeBytes = tracksSize(tracks)
	} else if info, err := os.Stat(pf.Tracks[0].Held); err == nil {
		file.FilesizeBytes = info.Size()
	}
	// One that looks like a map beside the Book's other files is read as a
	// supplement, then made a main file once imported.
	classified := bookKnown && classifiedAsSupplement(w, path, p.library)
	if classified {
		file.FileRole = models.FileRoleSupplement
	} else {
		coverBase := filepath.Base(path) + ".cover"
		if existing := fileutils.CoverExistsWithBaseName(filepath.Dir(path), coverBase); existing != "" {
			name, mimeType, source := filepath.Base(existing), fileutils.MimeTypeFromExtension(filepath.Ext(existing)), models.DataSourceExistingCover
			file.CoverImageFilename, file.CoverMimeType, file.CoverSource = &name, &mimeType, &source
		} else if data, mimeType, ext := parsedCover(metadata); data != nil {
			name, source := coverBase+ext, metadata.SourceForField("cover")
			file.CoverImageFilename, file.CoverMimeType, file.CoverSource = &name, &mimeType, &source
		}
		if metadata != nil && metadata.CoverPage != nil {
			file.CoverPage = metadata.CoverPage
		}
	}
	if metadata != nil {
		if metadata.Duration > 0 {
			seconds := metadata.Duration.Seconds()
			file.AudiobookDurationSeconds = &seconds
		}
		if metadata.BitrateBps > 0 {
			file.AudiobookBitrateBps = &metadata.BitrateBps
		}
		if metadata.Codec != "" {
			file.AudiobookCodec = &metadata.Codec
		}
		file.PageCount = metadata.PageCount
		file.WordCount = metadata.WordCount
	}
	book.Files = append(book.Files, file)
	if !classified && p.ownerID == 0 {
		p.ownerID = file.ID
	}

	if metadata != nil {
		state := fileScanState{bookKnown: bookKnown, parserSource: metadata.DataSource}
		if err := p.settle(ctx, book, file, metadata, state); err != nil {
			return nil, err
		}
	}
	file.FileRole = models.FileRoleMain
	return book, nil
}

// supplement adds a supplement to the Book, as importUploadedSupplement
// records one.
func (p *uploadPreview) supplement(book *models.Book, pf uploads.PreviewFile) error {
	t := pf.Tracks[0]
	file := &models.File{
		ID:        pf.ID,
		LibraryID: p.library.ID,
		BookID:    book.ID,
		Filepath:  t.Path,
		FileType:  models.FileTypeForPath(t.Path),
		FileRole:  models.FileRoleSupplement,
		UpdatedAt: t.UpdatedAt,
		CreatedAt: t.UpdatedAt,
	}
	info, err := os.Stat(t.Held)
	if err != nil {
		return errors.WithStack(err)
	}
	file.FilesizeBytes = info.Size()
	book.Files = append(book.Files, file)
	return nil
}

// join adds Tracks to a library's audiobook File, which keeps the rest of
// what it has.
func (p *uploadPreview) join(ctx context.Context, book *models.Book, pf uploads.PreviewFile) error {
	if book == nil {
		return errors.New("tracks joining a file of no book")
	}
	var file *models.File
	for _, f := range book.Files {
		if f.ID == pf.JoinFileID {
			file = f
		}
	}
	if file == nil {
		return errors.Errorf("file %d isn't one of book %d's", pf.JoinFileID, book.ID)
	}
	duration := 0.0
	if file.AudiobookDurationSeconds != nil {
		duration = *file.AudiobookDurationSeconds
	}
	for _, t := range pf.Tracks {
		md, err := p.w.parseAudioTrack(ctx, t.Held, file.FileType)
		if err != nil {
			return err
		}
		row := &models.FileTrack{ID: t.ID, FileID: file.ID, SortOrder: len(file.Tracks) + 1, Filepath: t.Path}
		if info, err := os.Stat(t.Held); err == nil {
			row.FilesizeBytes = info.Size()
		}
		applyTrackMetadata(row, md, true)
		file.Tracks = append(file.Tracks, row)
		file.FilesizeBytes += row.FilesizeBytes
		duration += row.DurationSeconds
	}
	file.AudiobookDurationSeconds = &duration
	return nil
}

// settle applies a new File's metadata to it and, for a main File, to its
// Book, by scanFileCore's rules.
func (p *uploadPreview) settle(ctx context.Context, book *models.Book, file *models.File, metadata *mediafile.ParsedMetadata, state fileScanState) error {
	bookRules, fileRules := state.rules(false)
	if file.FileRole != models.FileRoleSupplement {
		if err := p.settleBook(ctx, book, file, metadata, bookRules); err != nil {
			return err
		}
	}

	var name string
	if file.FileType == models.FileTypeCBZ {
		name = generateCBZFileName(metadata, filepath.Base(file.Filepath))
	} else if metadata.Title != "" {
		name = strings.TrimSpace(metadata.Title)
	}
	if name != "" {
		source := metadata.SourceForField("title")
		if shouldUpdateScalar(name, deref(file.Name), source, deref(file.NameSource), fileRules) {
			file.Name, file.NameSource = &name, &source
		}
	}
	if metadata.URL != "" {
		source := metadata.SourceForField("url")
		if shouldUpdateScalar(metadata.URL, deref(file.URL), source, deref(file.URLSource), fileRules) {
			file.URL, file.URLSource = &metadata.URL, &source
		}
	}
	if metadata.ReleaseDate != nil {
		existing := ""
		if file.ReleaseDate != nil {
			existing = file.ReleaseDate.Format("2006-01-02")
		}
		source := metadata.SourceForField("releaseDate")
		if shouldUpdateScalar(metadata.ReleaseDate.Format("2006-01-02"), existing, source, deref(file.ReleaseDateSource), fileRules) {
			file.ReleaseDate, file.ReleaseDateSource = metadata.ReleaseDate, &source
		}
	}
	if metadata.Language != nil && *metadata.Language != "" {
		source := metadata.SourceForField("language")
		if shouldUpdateScalar(*metadata.Language, deref(file.Language), source, deref(file.LanguageSource), fileRules) {
			file.Language, file.LanguageSource = metadata.Language, &source
		}
	}
	if metadata.Abridged != nil {
		existing := ""
		if file.Abridged != nil {
			existing = strconv.FormatBool(*file.Abridged)
		}
		source := metadata.SourceForField("abridged")
		if shouldUpdateScalar(strconv.FormatBool(*metadata.Abridged), existing, source, deref(file.AbridgedSource), fileRules) {
			file.Abridged, file.AbridgedSource = metadata.Abridged, &source
		}
	}
	if models.IsPageBasedFileType(file.FileType) && metadata.ReadingDirection != nil && models.IsReadingDirection(*metadata.ReadingDirection) {
		source := metadata.SourceForField("readingDirection")
		if shouldUpdateScalar(*metadata.ReadingDirection, deref(file.ReadingDirection), source, deref(file.ReadingDirectionSource), fileRules) {
			file.ReadingDirection, file.ReadingDirectionSource = metadata.ReadingDirection, &source
		}
	}
	if publisherName := strings.TrimSpace(metadata.Publisher); publisherName != "" {
		existing := ""
		if file.Publisher != nil {
			existing = file.Publisher.Name
		}
		source := metadata.SourceForField("publisher")
		if shouldUpdateScalar(publisherName, existing, source, deref(file.PublisherSource), fileRules) {
			publisher, err := p.publisher(ctx, publisherName)
			if err != nil {
				return err
			}
			file.Publisher, file.PublisherID, file.PublisherSource = publisher, &publisher.ID, &source
		}
	}

	if len(metadata.Narrators) > 0 {
		source := metadata.SourceForField("narrators")
		if shouldUpdateRelationship(metadata.Narrators, fileNarratorNames(file), source, deref(file.NarratorSource), fileRules) {
			file.Narrators = nil
			seen := map[*models.Person]bool{}
			for i, name := range metadata.Narrators {
				person, err := p.person(ctx, name)
				if err != nil {
					continue
				}
				if seen[person] {
					continue
				}
				seen[person] = true
				file.Narrators = append(file.Narrators, &models.Narrator{FileID: file.ID, PersonID: person.ID, Person: person, SortOrder: i + 1})
			}
			file.NarratorSource = &source
		}
	}

	if len(metadata.Identifiers) > 0 {
		source := metadata.SourceForField("identifiers")
		if shouldUpdateRelationship(parsedIdentifierKeys(metadata.Identifiers), fileIdentifierKeys(file.Identifiers), source, deref(file.IdentifierSource), fileRules) {
			ids := make([]*models.FileIdentifier, 0, len(metadata.Identifiers))
			for _, id := range metadata.Identifiers {
				entrySource := id.Source
				if entrySource == "" {
					entrySource = source
				}
				ids = append(ids, &models.FileIdentifier{FileID: file.ID, Type: id.Type, Value: id.Value, Source: entrySource})
			}
			file.Identifiers = books.NormalizeFileIdentifiers(ids, nil)
			file.IdentifierSource = &source
		}
	}

	// A plugin's cover page, from a plugin file parser, replaces the
	// parser default.
	coverSource := metadata.SourceForField("cover")
	if metadata.CoverPage != nil && models.IsPageBasedFileType(file.FileType) && strings.HasPrefix(coverSource, models.DataSourcePluginPrefix) {
		newPriority, existingPriority := fileRules.priority(coverSource), fileRules.priority(deref(file.CoverSource))
		page := *metadata.CoverPage
		if newPriority <= existingPriority && !fileRules.keepsStoredPluginValue(newPriority, existingPriority) &&
			page >= 0 && file.PageCount != nil && page < *file.PageCount {
			file.CoverPage, file.CoverSource = &page, &coverSource
		}
	}
	return nil
}

// settleBook applies a main File's metadata to its Book.
func (p *uploadPreview) settleBook(ctx context.Context, book *models.Book, file *models.File, metadata *mediafile.ParsedMetadata, rules scanRules) error {
	ownsBook := p.ownerID == file.ID

	title := strings.TrimSpace(metadata.Title)
	titleSource := metadata.SourceForField("title")
	if models.GetDataSourcePriority(titleSource) >= models.DataSourceFileMetadataPriority {
		if normalized, unit, hasNumber := fileutils.NormalizeSeriesNumberInTitle(title, file.FileType); hasNumber {
			title = normalized
			applySeriesNumberUnit(metadata, unit, titleSource)
		}
	}
	if !rules.keepsOwnersBookValue(ownsBook, titleSource, book.TitleSource) && shouldUpdateScalar(title, book.Title, titleSource, book.TitleSource, rules) {
		book.Title, book.TitleSource = title, titleSource
		sortTitle := sortname.ForTitle(title)
		if !rules.keepsOwnersBookValue(ownsBook, titleSource, book.SortTitleSource) && shouldUpdateScalar(sortTitle, book.SortTitle, titleSource, book.SortTitleSource, rules) {
			book.SortTitle, book.SortTitleSource = sortTitle, titleSource
		}
	}
	if subtitle := strings.TrimSpace(metadata.Subtitle); subtitle != "" {
		source := metadata.SourceForField("subtitle")
		if !rules.keepsOwnersBookValue(ownsBook, source, deref(book.SubtitleSource)) && shouldUpdateScalar(subtitle, deref(book.Subtitle), source, deref(book.SubtitleSource), rules) {
			book.Subtitle, book.SubtitleSource = &subtitle, &source
		}
	}
	if description := htmlutil.StripTags(strings.TrimSpace(metadata.Description)); description != "" {
		source := metadata.SourceForField("description")
		if !rules.keepsOwnersBookValue(ownsBook, source, deref(book.DescriptionSource)) && shouldUpdateScalar(description, deref(book.Description), source, deref(book.DescriptionSource), rules) {
			book.Description, book.DescriptionSource = &description, &source
		}
	}

	if len(metadata.Authors) > 0 {
		names := make([]string, 0, len(metadata.Authors))
		for _, a := range metadata.Authors {
			names = append(names, a.Name)
		}
		existing := make([]string, 0, len(book.Authors))
		for _, a := range book.Authors {
			if a.Person != nil {
				existing = append(existing, a.Person.Name)
			}
		}
		source := metadata.SourceForField("authors")
		if !rules.keepsOwnersBookValue(ownsBook, source, book.AuthorSource) && shouldUpdateRelationship(names, existing, source, book.AuthorSource, rules) {
			type authorKey struct {
				person *models.Person
				role   string
			}
			book.Authors = nil
			seen := map[authorKey]bool{}
			for i, a := range metadata.Authors {
				person, err := p.person(ctx, a.Name)
				if err != nil {
					continue
				}
				if seen[authorKey{person, a.Role}] {
					continue
				}
				seen[authorKey{person, a.Role}] = true
				var role *string
				if a.Role != "" {
					r := a.Role
					role = &r
				}
				book.Authors = append(book.Authors, &models.Author{BookID: book.ID, PersonID: person.ID, Person: person, Role: role, SortOrder: i + 1})
			}
			book.AuthorSource = source
		}
	}

	if metadata.Series != "" {
		existingSource := deref(book.SeriesSource)
		metadata.Series = p.w.canonicalAttachedSeriesName(ctx, metadata.Series, book)
		source := metadata.SourceForField("series")
		if !rules.keepsOwnersBookValue(ownsBook, source, existingSource) && shouldUpdateParsedSeries(metadata, book.BookSeries, existingSource, rules) {
			s, err := p.seriesNamed(ctx, metadata.Series, source)
			if err == nil {
				number, numberEnd, unit := seriesnum.Group(metadata.SeriesNumber, metadata.SeriesNumberEnd, metadata.SeriesNumberUnit)
				book.BookSeries = []*models.BookSeries{{
					BookID:           book.ID,
					SeriesID:         s.ID,
					Series:           s,
					SeriesNumber:     number,
					SeriesNumberEnd:  numberEnd,
					SeriesNumberUnit: unit,
					SortOrder:        1,
				}}
				book.SeriesSource = &source
			}
		}
	}

	if len(metadata.Genres) > 0 {
		existing := make([]string, 0, len(book.BookGenres))
		for _, bg := range book.BookGenres {
			if bg.Genre != nil {
				existing = append(existing, bg.Genre.Name)
			}
		}
		slices.Sort(metadata.Genres)
		slices.Sort(existing)
		source := metadata.SourceForField("genres")
		if !rules.keepsOwnersBookValue(ownsBook, source, deref(book.GenreSource)) && shouldUpdateRelationship(metadata.Genres, existing, source, deref(book.GenreSource), rules) {
			book.BookGenres = nil
			seen := map[*models.Genre]bool{}
			for _, name := range metadata.Genres {
				genre, err := p.genre(ctx, name)
				if err != nil || seen[genre] {
					continue
				}
				seen[genre] = true
				book.BookGenres = append(book.BookGenres, &models.BookGenre{BookID: book.ID, GenreID: genre.ID, Genre: genre})
			}
			// As a Book is read back.
			slices.SortStableFunc(book.BookGenres, func(a, b *models.BookGenre) int {
				return strings.Compare(asciiLower(a.Genre.Name), asciiLower(b.Genre.Name))
			})
			book.GenreSource = &source
		}
	}

	if len(metadata.Tags) > 0 {
		existing := make([]string, 0, len(book.BookTags))
		for _, bt := range book.BookTags {
			if bt.Tag != nil {
				existing = append(existing, bt.Tag.Name)
			}
		}
		slices.Sort(metadata.Tags)
		slices.Sort(existing)
		source := metadata.SourceForField("tags")
		if !rules.keepsOwnersBookValue(ownsBook, source, deref(book.TagSource)) && shouldUpdateRelationship(metadata.Tags, existing, source, deref(book.TagSource), rules) {
			book.BookTags = nil
			seen := map[*models.Tag]bool{}
			for _, name := range metadata.Tags {
				tag, err := p.tag(ctx, name)
				if err != nil || seen[tag] {
					continue
				}
				seen[tag] = true
				book.BookTags = append(book.BookTags, &models.BookTag{BookID: book.ID, TagID: tag.ID, Tag: tag})
			}
			slices.SortStableFunc(book.BookTags, func(a, b *models.BookTag) int {
				return strings.Compare(asciiLower(a.Tag.Name), asciiLower(b.Tag.Name))
			})
			book.TagSource = &source
		}
	}
	return nil
}

// fileNarratorNames are the names of a File's narrators.
func fileNarratorNames(file *models.File) []string {
	names := make([]string, 0, len(file.Narrators))
	for _, n := range file.Narrators {
		if n.Person != nil {
			names = append(names, n.Person.Name)
		}
	}
	return names
}

// previewLookup finds what the import's find-or-create would attach for
// name: the record of that name or Alias, or a new one with id 0. Found
// records are kept in cache by id and by name, as SQLite's NOCASE compares
// them, so every File naming one gets the same record.
func previewLookup[T any](ctx context.Context, w *Worker, cache map[string]*T, cfg aliases.ResourceConfig, libraryID int, name string, retrieve func(id int) (*T, error), create func(name string) *T) (*T, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("name cannot be empty")
	}
	nameKey := "name:" + asciiLower(name)
	if v := cache[nameKey]; v != nil {
		return v, nil
	}
	id, _, err := w.aliasService.FindCanonical(ctx, cfg, name, libraryID)
	var v *T
	switch {
	case errors.Is(err, sql.ErrNoRows):
		v = create(name)
	case err != nil:
		return nil, err
	default:
		idKey := "id:" + strconv.Itoa(id)
		if v = cache[idKey]; v == nil {
			if v, err = retrieve(id); err != nil {
				return nil, err
			}
			cache[idKey] = v
		}
	}
	cache[nameKey] = v
	return v, nil
}

func (p *uploadPreview) person(ctx context.Context, name string) (*models.Person, error) {
	return previewLookup(ctx, p.w, p.persons, aliases.PersonConfig, p.library.ID, name, func(id int) (*models.Person, error) {
		return p.w.personService.RetrievePerson(ctx, people.RetrievePersonOptions{ID: &id})
	}, func(name string) *models.Person {
		return &models.Person{LibraryID: p.library.ID, Name: name, SortName: sortname.ForPerson(name), SortNameSource: models.DataSourceFilepath}
	})
}

func (p *uploadPreview) genre(ctx context.Context, name string) (*models.Genre, error) {
	return previewLookup(ctx, p.w, p.genres, aliases.GenreConfig, p.library.ID, name, func(id int) (*models.Genre, error) {
		return p.w.genreService.RetrieveGenre(ctx, genres.RetrieveGenreOptions{ID: &id})
	}, func(name string) *models.Genre {
		return &models.Genre{LibraryID: p.library.ID, Name: name}
	})
}

func (p *uploadPreview) tag(ctx context.Context, name string) (*models.Tag, error) {
	return previewLookup(ctx, p.w, p.tags, aliases.TagConfig, p.library.ID, name, func(id int) (*models.Tag, error) {
		return p.w.tagService.RetrieveTag(ctx, tags.RetrieveTagOptions{ID: &id})
	}, func(name string) *models.Tag {
		return &models.Tag{LibraryID: p.library.ID, Name: name}
	})
}

func (p *uploadPreview) seriesNamed(ctx context.Context, name, nameSource string) (*models.Series, error) {
	return previewLookup(ctx, p.w, p.series, aliases.SeriesConfig, p.library.ID, name, func(id int) (*models.Series, error) {
		return p.w.seriesService.RetrieveSeries(ctx, series.RetrieveSeriesOptions{ID: &id})
	}, func(name string) *models.Series {
		return &models.Series{LibraryID: p.library.ID, Name: name, NameSource: nameSource, SortName: sortname.ForTitle(name), SortNameSource: models.DataSourceFilepath}
	})
}

func (p *uploadPreview) publisher(ctx context.Context, name string) (*models.Publisher, error) {
	return previewLookup(ctx, p.w, p.publishers, aliases.PublisherConfig, p.library.ID, name, func(id int) (*models.Publisher, error) {
		return p.w.publisherService.RetrievePublisher(ctx, publishers.RetrievePublisherOptions{ID: &id})
	}, func(name string) *models.Publisher {
		return &models.Publisher{LibraryID: p.library.ID, Name: name}
	})
}

// asciiLower lowercases ASCII letters only, as SQLite's NOCASE compares.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// lastChanged is when the latest of a preview File's held files changed,
// which the web keys its cover and pages on.
func lastChanged(pf uploads.PreviewFile) time.Time {
	var last time.Time
	for _, t := range pf.Tracks {
		if t.UpdatedAt.After(last) {
			last = t.UpdatedAt
		}
	}
	return last
}
