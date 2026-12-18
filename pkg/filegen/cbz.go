package filegen

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/cbz"
	"github.com/shishobooks/shisho/pkg/fixedlayout"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/seriesnum"
)

// CBZGenerator generates CBZ comic book files with modified metadata.
type CBZGenerator struct{}

// SupportedType returns the file type this generator handles.
func (g *CBZGenerator) SupportedType() string {
	return models.FileTypeCBZ
}

// Generate creates a modified CBZ at destPath with updated metadata.
// Pages are resized to fit e-reader screens, and PNG pages become JPEGs.
// Chapters are written as folders of pages (cbz.ChapterPagePaths), the way
// KOReader reads a CBZ's chapters.
func (g *CBZGenerator) Generate(ctx context.Context, srcPath, destPath string, book *models.Book, file *models.File) error {
	src, err := OpenSource(srcPath)
	if err != nil {
		return NewGenerationError(models.FileTypeCBZ, err, "failed to open source file")
	}
	defer src.Close()

	prepared, err := g.Prepare(ctx, src, book, file)
	if err != nil {
		return err
	}

	// Create temporary output file
	tmpPath := destPath + ".tmp"
	destFile, err := os.Create(tmpPath)
	if err != nil {
		return NewGenerationError(models.FileTypeCBZ, err, "failed to create destination file")
	}
	defer func() {
		destFile.Close()
		os.Remove(tmpPath) // Clean up temp file if we don't rename it
	}()

	if err := prepared.Write(ctx, destFile); err != nil {
		return err
	}

	// Close the file before renaming
	if err := destFile.Close(); err != nil {
		return NewGenerationError(models.FileTypeCBZ, err, "failed to close destination file")
	}

	// Atomic rename
	if err := os.Rename(tmpPath, destPath); err != nil {
		return NewGenerationError(models.FileTypeCBZ, err, "failed to finalize destination file")
	}

	return nil
}

// Prepare reads the source's zip directory and ComicInfo.xml and builds the
// rewritten ComicInfo.xml. Pages are read only while writing.
func (g *CBZGenerator) Prepare(_ context.Context, src Source, book *models.Book, file *models.File) (Prepared, error) {
	srcZip, err := zip.NewReader(src, src.Size())
	if err != nil {
		return nil, NewGenerationError(models.FileTypeCBZ, err, "failed to read source CBZ as zip")
	}

	// Find existing ComicInfo.xml and separate image files from other files
	p := &cbzPrepared{}
	var existingComicInfo *cbzComicInfo
	hasComicInfo := false
	for _, f := range srcZip.File {
		if err := cbz.CheckReadable(f); err != nil {
			return nil, NewGenerationError(models.FileTypeCBZ, err, err.Error()+" from source CBZ")
		}
		lowerName := strings.ToLower(f.Name)
		if lowerName == "comicinfo.xml" {
			existingComicInfo, err = parseComicInfoFromZip(f)
			if err != nil {
				existingComicInfo = nil
			}
			hasComicInfo = true
			p.otherFiles = append(p.otherFiles, f)
		} else if !cbz.IsPageImage(f.Name) {
			p.otherFiles = append(p.otherFiles, f)
		}
	}

	p.imageFiles = cbz.PageImages(srcZip)
	p.pagePaths = cbzChapterPagePaths(p.imageFiles, file)
	if p.pagePaths != nil {
		// Folder entries would be left empty, and KOReader would count macOS
		// metadata such as "._page1.jpg" as a page in the old folder's
		// chapter.
		p.otherFiles = slices.DeleteFunc(p.otherFiles, func(f *zip.File) bool {
			return strings.HasSuffix(f.Name, "/") || cbz.HasImageExt(f.Name)
		})
	}

	p.comicInfo, err = marshalComicInfo(modifyCBZComicInfo(existingComicInfo, book, file))
	if err != nil {
		return nil, NewGenerationError(models.FileTypeCBZ, err, "failed to marshal ComicInfo.xml")
	}
	p.appendComicInfo = !hasComicInfo
	return p, nil
}

// cbzPrepared writes a CBZ: the non-image entries with ComicInfo.xml
// replaced, then the processed pages in order, then ComicInfo.xml if the
// source had none.
type cbzPrepared struct {
	otherFiles []*zip.File
	imageFiles []*zip.File
	// pagePaths names each page of imageFiles in the output, or is nil to
	// keep the source's names.
	pagePaths       []string
	comicInfo       []byte
	appendComicInfo bool
}

// cbzChapterPagePaths returns the paths that write the file's top-level
// chapters as folders, or nil to keep the pages' names. Chapters the user
// deleted take the source's folders with them.
func cbzChapterPagePaths(pages []*zip.File, file *models.File) []string {
	if file == nil {
		return nil
	}
	if len(file.Chapters) == 0 {
		if !models.ClearedFieldsOf(nil, file).Chapters {
			return nil
		}
		names := make([]string, len(pages))
		for i, f := range pages {
			names[i] = f.Name
		}
		return cbz.FlatPagePaths(names)
	}
	topLevel := slices.Clone(models.ChapterTree(file.Chapters))
	slices.SortStableFunc(topLevel, func(a, b *models.Chapter) int {
		return cmp.Compare(a.SortOrder, b.SortOrder)
	})
	chapters := make([]mediafile.ParsedChapter, len(topLevel))
	for i, ch := range topLevel {
		chapters[i] = mediafile.ParsedChapter{Title: ch.Title, StartPage: ch.StartPage}
	}
	names := make([]string, len(pages))
	for i, f := range pages {
		names[i] = f.Name
	}
	return cbz.ChapterPagePaths(names, chapters)
}

// Size reports no size: processed pages are only measured once written.
func (p *cbzPrepared) Size() (int64, bool) {
	return 0, false
}

// Write writes the CBZ to w. The zip writer is flushed after every entry so
// bytes reach a download about once per page.
func (p *cbzPrepared) Write(ctx context.Context, w io.Writer) error {
	destZip := zip.NewWriter(w)
	// Entries copied from the source keep its dates, and the ComicInfo.xml
	// Shisho writes is dated now: an entry without a date reads as
	// 1 January 1980.
	written := time.Now()

	// Process non-image files (including existing ComicInfo.xml)
	for _, srcZipFile := range p.otherFiles {
		header := &zip.FileHeader{Name: srcZipFile.Name, Method: srcZipFile.Method}
		if strings.ToLower(srcZipFile.Name) == "comicinfo.xml" {
			header.Modified = written
		} else {
			dateLikeSource(header, srcZipFile)
		}
		destZipFile, err := destZip.CreateHeader(header)
		if err != nil {
			return NewGenerationError(models.FileTypeCBZ, err, "failed to create file in destination CBZ")
		}
		if strings.ToLower(srcZipFile.Name) == "comicinfo.xml" {
			_, err = destZipFile.Write(p.comicInfo)
		} else {
			err = copyCBZZipFile(destZipFile, srcZipFile)
		}
		if err != nil {
			return NewGenerationError(models.FileTypeCBZ, err, "failed to write file to destination CBZ")
		}
		if err := destZip.Flush(); err != nil {
			return NewGenerationError(models.FileTypeCBZ, err, "failed to write file to destination CBZ")
		}
	}

	if err := p.writePages(ctx, destZip); err != nil {
		return err
	}

	// If no ComicInfo.xml existed, add one
	if p.appendComicInfo {
		destZipFile, err := destZip.CreateHeader(&zip.FileHeader{
			Name:     "ComicInfo.xml",
			Method:   zip.Deflate,
			Modified: written,
		})
		if err != nil {
			return NewGenerationError(models.FileTypeCBZ, err, "failed to create ComicInfo.xml in destination CBZ")
		}
		if _, err := destZipFile.Write(p.comicInfo); err != nil {
			return NewGenerationError(models.FileTypeCBZ, err, "failed to write ComicInfo.xml to destination CBZ")
		}
	}

	if err := destZip.Close(); err != nil {
		return NewGenerationError(models.FileTypeCBZ, err, "failed to finalize destination CBZ")
	}
	return nil
}

// processedPage is a page ready to be written.
type processedPage struct {
	name   string
	data   []byte
	source *zip.File
}

// writePages processes pages in parallel and writes them in order, holding
// a bounded number of processed pages at a time.
func (p *cbzPrepared) writePages(ctx context.Context, destZip *zip.Writer) error {
	err := cbz.ProcessInOrder(ctx, p.imageFiles, processCBZPage, func(i int, page processedPage) error {
		name := page.name
		if p.pagePaths != nil {
			// Keep the extension processing gave the page.
			name = strings.TrimSuffix(p.pagePaths[i], path.Ext(p.pagePaths[i])) + path.Ext(page.name)
		}
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		dateLikeSource(header, page.source)
		destZipFile, err := destZip.CreateHeader(header)
		if err != nil {
			return errors.Wrap(err, "failed to create image file in destination CBZ")
		}
		if _, err := destZipFile.Write(page.data); err != nil {
			return errors.Wrap(err, "failed to write image file to destination CBZ")
		}
		return errors.Wrap(destZip.Flush(), "failed to write image file to destination CBZ")
	})
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return NewGenerationError(models.FileTypeCBZ, ctx.Err(), "generation cancelled")
	}
	return NewGenerationError(models.FileTypeCBZ, err, err.Error())
}

// processCBZPage reads a page and processes it for e-readers.
func processCBZPage(imgFile *zip.File) (processedPage, error) {
	data, err := readCBZZipFile(imgFile)
	if err != nil {
		return processedPage{}, fmt.Errorf("failed to read image %s: %w", imgFile.Name, err)
	}

	ext := strings.ToLower(filepath.Ext(imgFile.Name))
	processed := fixedlayout.ProcessImageForEreader(data, ext)

	// Determine the new filename (may change extension if PNG→JPEG)
	newName := imgFile.Name
	if processed.Ext != ext {
		newName = strings.TrimSuffix(imgFile.Name, filepath.Ext(imgFile.Name)) + processed.Ext
	}
	return processedPage{name: newName, data: processed.Data, source: imgFile}, nil
}

// undatedZipEntry is the time archive/zip reads for an entry with no date
// at all: MS-DOS date and time zero.
var undatedZipEntry = time.Date(1979, 11, 30, 0, 0, 0, 0, time.UTC)

// dateLikeSource dates header as the source entry src is dated. An entry
// without a date reads as 30 November 1979, MS-DOS date zero, and gets
// none, as does one dated before 1970, which no date a zip writes can hold. One dated only in MS-DOS form holds a wall-clock time in a zone the
// zip doesn't record, which archive/zip reads as UTC, so it keeps just those
// fields: through Modified it would gain an extended timestamp claiming UTC,
// shown shifted by the reader's time zone. archive/zip gives an entry with an
// extended timestamp and an MS-DOS date the zone between them, never UTC
// itself.
func dateLikeSource(header *zip.FileHeader, src *zip.File) {
	switch {
	case src.ModifiedDate == 0 && src.ModifiedTime == 0 && src.Modified.Equal(undatedZipEntry): //nolint:staticcheck // the MS-DOS fields tell an undated entry from one with an extended timestamp
	case src.Modified.Unix() < 0:
		// archive/zip writes an extended timestamp as unsigned seconds since
		// 1970, so an earlier one would wrap into the future.
	case src.Modified.Location() == time.UTC && (src.ModifiedDate != 0 || src.ModifiedTime != 0): //nolint:staticcheck // the MS-DOS fields are the only date such an entry has
		header.ModifiedDate, header.ModifiedTime = src.ModifiedDate, src.ModifiedTime //nolint:staticcheck // as above
	default:
		header.Modified = src.Modified
	}
}

// cbzComicInfo represents ComicInfo.xml structure for CBZ generation.
// The generator unmarshals the source ComicInfo.xml into it and marshals it
// back. Elements it declares are the ones Shisho writes or reads; extra
// keeps every other element as the source has it.
type cbzComicInfo struct {
	XMLName     xml.Name `xml:"ComicInfo"`
	Title       string   `xml:"Title,omitempty"`
	Series      string   `xml:"Series,omitempty"`
	Number      string   `xml:"Number,omitempty"`
	Volume      string   `xml:"Volume,omitempty"`
	Summary     string   `xml:"Summary,omitempty"`
	Year        string   `xml:"Year,omitempty"`
	Month       string   `xml:"Month,omitempty"`
	Day         string   `xml:"Day,omitempty"`
	Writer      string   `xml:"Writer,omitempty"`
	Penciller   string   `xml:"Penciller,omitempty"`
	Inker       string   `xml:"Inker,omitempty"`
	Colorist    string   `xml:"Colorist,omitempty"`
	Letterer    string   `xml:"Letterer,omitempty"`
	CoverArtist string   `xml:"CoverArtist,omitempty"`
	Editor      string   `xml:"Editor,omitempty"`
	Translator  string   `xml:"Translator,omitempty"`
	Publisher   string   `xml:"Publisher,omitempty"`
	// Imprint is kept for XML round-trip deserialization of existing ComicInfo.xml
	// files that contain <Imprint>. Generation never sets it: a scan folds the
	// imprint into Publisher, so it is dropped whenever Publisher is written.
	Imprint         string    `xml:"Imprint,omitempty"`
	Genre           string    `xml:"Genre,omitempty"`
	Tags            string    `xml:"Tags,omitempty"`
	Web             string    `xml:"Web,omitempty"`
	Characters      string    `xml:"Characters,omitempty"`
	Teams           string    `xml:"Teams,omitempty"`
	Locations       string    `xml:"Locations,omitempty"`
	StoryArc        string    `xml:"StoryArc,omitempty"`
	AgeRating       string    `xml:"AgeRating,omitempty"`
	CommunityRating string    `xml:"CommunityRating,omitempty"`
	PageCount       string    `xml:"PageCount,omitempty"`
	LanguageISO     string    `xml:"LanguageISO,omitempty"`
	Format          string    `xml:"Format,omitempty"`
	BlackAndWhite   string    `xml:"BlackAndWhite,omitempty"`
	Manga           string    `xml:"Manga,omitempty"`
	GTIN            string    `xml:"GTIN,omitempty"`
	Pages           *cbzPages `xml:"Pages,omitempty"`

	// rootAttrs is the source root's attributes as written, namespace
	// declarations included, which encoding/xml can't write back. A kept
	// element written with a prefix needs its declaration.
	rootAttrs string
	// extra holds the elements the struct has no field for, such as Notes
	// or AlternateSeries, as the source wrote them. Re-encoding them through
	// encoding/xml would lose their namespace prefixes.
	extra []string
}

// cbzComicInfoFields is the element names cbzComicInfo has a field for.
var cbzComicInfoFields = func() map[string]bool {
	fields := map[string]bool{}
	typ := reflect.TypeFor[cbzComicInfo]()
	for i := range typ.NumField() {
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("xml"), ",")
		if name != "" && name != "-" {
			fields[name] = true
		}
	}
	return fields
}()

type cbzPages struct {
	Page []cbzPageInfo `xml:"Page"`
}

type cbzPageInfo struct {
	Image       string `xml:"Image,attr,omitempty"`
	Type        string `xml:"Type,attr,omitempty"`
	DoublePage  string `xml:"DoublePage,attr,omitempty"`
	ImageSize   string `xml:"ImageSize,attr,omitempty"`
	ImageWidth  string `xml:"ImageWidth,attr,omitempty"`
	ImageHeight string `xml:"ImageHeight,attr,omitempty"`
	// Attrs keeps the page attributes the generator has no field for, such
	// as Bookmark and Key.
	Attrs opfAttrs `xml:",any,attr"`
}

// parseComicInfoFromZip reads and parses ComicInfo.xml from a zip file entry.
func parseComicInfoFromZip(f *zip.File) (*cbzComicInfo, error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()

	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}

	// The kept elements are left out of what encoding/xml binds, which
	// would otherwise put an extension's <x:Summary> in Summary.
	extra, rest := undeclaredComicInfoElements(data)
	var comicInfo cbzComicInfo
	if err := xml.Unmarshal(rest, &comicInfo); err != nil {
		return nil, err
	}
	comicInfo.rootAttrs = rootStartTagAttrs(data)
	comicInfo.extra = extra

	return &comicInfo, nil
}

// undeclaredComicInfoElements splits out the root's child elements that
// cbzComicInfo has no field for, each as the source wrote it, and returns
// data without them. An element with a namespace prefix is an extension's
// even when its local name is a ComicInfo field's.
func undeclaredComicInfoElements(data []byte) (extra []string, rest []byte) {
	d := xml.NewDecoder(bytes.NewReader(data))
	depth := 0
	var start, from int64
	var keep bool
	for {
		offset := d.InputOffset()
		tok, err := d.RawToken()
		if err != nil {
			break
		}
		switch el := tok.(type) {
		case xml.StartElement:
			depth++
			if depth == 2 {
				start = offset
				keep = el.Name.Space != "" || !cbzComicInfoFields[el.Name.Local]
			}
		case xml.EndElement:
			if depth == 2 && keep {
				end := d.InputOffset()
				extra = append(extra, string(data[start:end]))
				rest = append(rest, data[from:start]...)
				from = end
			}
			depth--
		}
	}
	return extra, append(rest, data[from:]...)
}

// rootStartTagAttrs returns the attributes of data's root start tag as
// written, with the space before them, or "" when it has none.
func rootStartTagAttrs(data []byte) string {
	d := xml.NewDecoder(bytes.NewReader(data))
	for {
		start := d.InputOffset()
		tok, err := d.Token()
		if err != nil {
			return ""
		}
		if _, ok := tok.(xml.StartElement); !ok {
			continue
		}
		tag := strings.TrimSuffix(strings.TrimSuffix(string(data[start:d.InputOffset()]), ">"), "/")
		// The attributes follow the root's name, prefix and all.
		if i := strings.IndexAny(tag, " \t\r\n"); i >= 0 {
			return strings.TrimRight(tag[i:], " \t\r\n")
		}
		return ""
	}
}

// modifyCBZComicInfo updates a ComicInfo structure with book metadata.
// Only modifies tracked fields; preserves all others.
func modifyCBZComicInfo(existing *cbzComicInfo, book *models.Book, file *models.File) *cbzComicInfo {
	// Start with existing or empty struct
	var comicInfo cbzComicInfo
	if existing != nil {
		comicInfo = *existing
	}

	comicInfo.Title = file.ResolveTitle(book.Title)
	cleared := models.ClearedFieldsOf(book, file)

	// Update series
	if len(book.BookSeries) > 0 {
		// Sort by sort order and use primary series
		series := make([]*models.BookSeries, len(book.BookSeries))
		copy(series, book.BookSeries)
		sort.Slice(series, func(i, j int) bool {
			return series[i].SortOrder < series[j].SortOrder
		})

		first := series[0]
		if first.Series != nil {
			comicInfo.Series = first.Series.Name
		}
		if first.SeriesNumber != nil {
			comicInfo.Number = seriesnum.FormatRange(*first.SeriesNumber, first.SeriesNumberEnd)
		} else {
			comicInfo.Number = ""
		}
	} else {
		comicInfo.Series = ""
		comicInfo.Number = ""
	}

	// Update author roles from book's authors
	// First, collect authors by role
	authorsByRole := make(map[string][]string)
	if len(book.Authors) > 0 {
		authors := make([]*models.Author, len(book.Authors))
		copy(authors, book.Authors)
		sort.Slice(authors, func(i, j int) bool {
			return authors[i].SortOrder < authors[j].SortOrder
		})

		for _, a := range authors {
			if a.Person == nil {
				continue
			}
			role := ""
			if a.Role != nil {
				role = *a.Role
			}
			authorsByRole[role] = append(authorsByRole[role], a.Person.Name)
		}
	}

	// Map roles to ComicInfo fields
	comicInfo.Writer = strings.Join(authorsByRole[models.AuthorRoleWriter], ", ")
	comicInfo.Penciller = strings.Join(authorsByRole[models.AuthorRolePenciller], ", ")
	comicInfo.Inker = strings.Join(authorsByRole[models.AuthorRoleInker], ", ")
	comicInfo.Colorist = strings.Join(authorsByRole[models.AuthorRoleColorist], ", ")
	comicInfo.Letterer = strings.Join(authorsByRole[models.AuthorRoleLetterer], ", ")
	comicInfo.CoverArtist = strings.Join(authorsByRole[models.AuthorRoleCoverArtist], ", ")
	comicInfo.Editor = strings.Join(authorsByRole[models.AuthorRoleEditor], ", ")
	comicInfo.Translator = strings.Join(authorsByRole[models.AuthorRoleTranslator], ", ")

	// Authors with no role go to Writer field (if no explicit writers)
	if comicInfo.Writer == "" && len(authorsByRole[""]) > 0 {
		comicInfo.Writer = strings.Join(authorsByRole[""], ", ")
	}

	// Update genres (comma-separated) or preserve existing
	if len(book.BookGenres) > 0 {
		var genreNames []string
		for _, bg := range book.BookGenres {
			if bg.Genre != nil {
				genreNames = append(genreNames, bg.Genre.Name)
			}
		}
		comicInfo.Genre = strings.Join(genreNames, ", ")
	} else if cleared.Genres {
		comicInfo.Genre = ""
	}
	// If no book genres, preserve existing Genre from comicInfo (already copied from existing)

	// Update tags (comma-separated) or preserve existing
	if len(book.BookTags) > 0 {
		var tagNames []string
		for _, bt := range book.BookTags {
			if bt.Tag != nil {
				tagNames = append(tagNames, bt.Tag.Name)
			}
		}
		comicInfo.Tags = strings.Join(tagNames, ", ")
	} else if cleared.Tags {
		comicInfo.Tags = ""
	}
	// If no book tags, preserve existing Tags from comicInfo (already copied from existing)

	// Update description (Summary in ComicInfo.xml)
	if book.Description != nil && *book.Description != "" {
		comicInfo.Summary = *book.Description
	} else if cleared.Description {
		comicInfo.Summary = ""
	}

	// Update URL (Web in ComicInfo.xml)
	if file.URL != nil && *file.URL != "" {
		comicInfo.Web = *file.URL
	} else if cleared.URL {
		comicInfo.Web = ""
	}

	// Update publisher. A scan reads the imprint over the publisher, so the
	// imprint goes whenever the publisher is replaced or cleared.
	if file.Publisher != nil {
		comicInfo.Publisher, comicInfo.Imprint = file.Publisher.Name, ""
	} else if cleared.Publisher {
		comicInfo.Publisher, comicInfo.Imprint = "", ""
	}

	// Update release date (Year, Month, Day)
	if file.ReleaseDate != nil {
		comicInfo.Year = strconv.Itoa(file.ReleaseDate.Year())
		comicInfo.Month = strconv.Itoa(int(file.ReleaseDate.Month()))
		comicInfo.Day = strconv.Itoa(file.ReleaseDate.Day())
	} else if cleared.ReleaseDate {
		comicInfo.Year, comicInfo.Month, comicInfo.Day = "", "", ""
	}

	// Update language (LanguageISO in ComicInfo.xml)
	if file.Language != nil && *file.Language != "" {
		comicInfo.LanguageISO = *file.Language
	} else if cleared.Language {
		comicInfo.LanguageISO = ""
	}

	// Update Reading Direction (Manga in ComicInfo.xml). Left to right only
	// changes a value that says right to left: whether a left to right book
	// is manga at all isn't something Shisho knows.
	if file.ReadingDirection != nil {
		switch *file.ReadingDirection {
		case models.ReadingDirectionRTL:
			comicInfo.Manga = cbz.MangaYesAndRightToLeft
		case models.ReadingDirectionLTR:
			if rd := cbz.ReadingDirectionFromManga(comicInfo.Manga); rd != nil && *rd == models.ReadingDirectionRTL {
				comicInfo.Manga = cbz.MangaYes
			}
		}
	} else if cleared.ReadingDirection {
		// Every Manga value a scan knows states a direction.
		comicInfo.Manga = ""
	}

	// Update cover page in Pages section
	if file.CoverPage != nil {
		updateCoverPage(&comicInfo, *file.CoverPage)
	}

	// Write GTIN from file identifiers (priority: ISBN-13 > ISBN-10 > Other > ASIN)
	if file != nil && len(file.Identifiers) > 0 {
		if gtin := selectGTIN(file.Identifiers); gtin != "" {
			comicInfo.GTIN = gtin
		}
	} else if cleared.Identifiers {
		comicInfo.GTIN = ""
	}

	return &comicInfo
}

// updateCoverPage sets the FrontCover type on the specified page index.
func updateCoverPage(comicInfo *cbzComicInfo, coverPageIndex int) {
	if comicInfo.Pages == nil {
		// No Pages section exists - create one with the cover page
		comicInfo.Pages = &cbzPages{
			Page: []cbzPageInfo{
				{Image: strconv.Itoa(coverPageIndex), Type: "FrontCover"},
			},
		}
		return
	}

	// Clear existing FrontCover types
	for i := range comicInfo.Pages.Page {
		if strings.ToLower(comicInfo.Pages.Page[i].Type) == "frontcover" {
			comicInfo.Pages.Page[i].Type = ""
		}
	}

	// Find the page with matching index and set FrontCover
	found := false
	for i := range comicInfo.Pages.Page {
		pageNum, err := strconv.Atoi(comicInfo.Pages.Page[i].Image)
		if err == nil && pageNum == coverPageIndex {
			comicInfo.Pages.Page[i].Type = "FrontCover"
			found = true
			break
		}
	}

	// If not found, add the page entry
	if !found {
		comicInfo.Pages.Page = append(comicInfo.Pages.Page, cbzPageInfo{
			Image: strconv.Itoa(coverPageIndex),
			Type:  "FrontCover",
		})
	}
}

// marshalComicInfo serializes ComicInfo to XML with proper formatting.
func marshalComicInfo(comicInfo *cbzComicInfo) ([]byte, error) {
	output, err := xml.MarshalIndent(comicInfo, "", "  ")
	if err != nil {
		return nil, err
	}
	if comicInfo.rootAttrs != "" {
		output = bytes.Replace(output, []byte("<ComicInfo>"), []byte("<ComicInfo"+comicInfo.rootAttrs+">"), 1)
	}
	if len(comicInfo.extra) > 0 {
		var kept bytes.Buffer
		for _, el := range comicInfo.extra {
			kept.WriteString("\n  " + el)
		}
		// Kept elements go before Pages, or else last.
		at := bytes.Index(output, []byte("\n  <Pages>"))
		if at < 0 {
			at = bytes.LastIndex(output, []byte("</ComicInfo>"))
			if at > 0 && output[at-1] == '\n' {
				at--
			} else {
				// A root with no children closes on the same line.
				kept.WriteString("\n")
			}
		}
		output = slices.Concat(output[:at], kept.Bytes(), output[at:])
	}

	// Add XML declaration
	result := append([]byte(xml.Header), output...)
	return result, nil
}

// copyCBZZipFile copies the contents of a zip file entry to w.
func copyCBZZipFile(w io.Writer, f *zip.File) error {
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()

	// The zip reader fails an entry longer than its declared size.
	_, err = io.CopyN(w, r, int64(f.UncompressedSize64)) //nolint:gosec // a zip entry's size fits in int64
	return err
}

// readCBZZipFile reads the contents of a zip file entry.
func readCBZZipFile(f *zip.File) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()

	return io.ReadAll(r)
}

// selectGTIN selects the best identifier to use as GTIN (priority: ISBN-13 > ISBN-10 > Other > ASIN).
func selectGTIN(identifiers []*models.FileIdentifier) string {
	priorityOrder := []string{"isbn_13", "isbn_10", "other", "asin"}
	for _, priority := range priorityOrder {
		for _, id := range identifiers {
			if id.Type == priority {
				return id.Value
			}
		}
	}
	return ""
}
