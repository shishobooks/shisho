package cbz

import (
	"archive/zip"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/htmlutil"
	"github.com/shishobooks/shisho/pkg/identifiers"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/seriesnum"
)

type ComicInfo struct {
	XMLName         xml.Name `xml:"ComicInfo"`
	Title           string   `xml:"Title"`
	Series          string   `xml:"Series"`
	Number          string   `xml:"Number"`
	Volume          string   `xml:"Volume"`
	Year            string   `xml:"Year"`
	Month           string   `xml:"Month"`
	Day             string   `xml:"Day"`
	Writer          string   `xml:"Writer"`
	Penciller       string   `xml:"Penciller"`
	Inker           string   `xml:"Inker"`
	Colorist        string   `xml:"Colorist"`
	Letterer        string   `xml:"Letterer"`
	CoverArtist     string   `xml:"CoverArtist"`
	Editor          string   `xml:"Editor"`
	Translator      string   `xml:"Translator"`
	Publisher       string   `xml:"Publisher"`
	Imprint         string   `xml:"Imprint"`
	Summary         string   `xml:"Summary"`
	Web             string   `xml:"Web"`
	Genre           string   `xml:"Genre"`
	Tags            string   `xml:"Tags"`
	Characters      string   `xml:"Characters"`
	Teams           string   `xml:"Teams"`
	Locations       string   `xml:"Locations"`
	StoryArc        string   `xml:"StoryArc"`
	AgeRating       string   `xml:"AgeRating"`
	CommunityRating string   `xml:"CommunityRating"`
	PageCount       string   `xml:"PageCount"`
	LanguageISO     string   `xml:"LanguageISO"`
	Format          string   `xml:"Format"`
	BlackAndWhite   string   `xml:"BlackAndWhite"`
	Manga           string   `xml:"Manga"`
	GTIN            string   `xml:"GTIN"`
	Pages           struct {
		Page []ComicPageInfo `xml:"Page"`
	} `xml:"Pages"`
}

type ComicPageInfo struct {
	Image       string `xml:"Image,attr"`
	Type        string `xml:"Type,attr"`
	DoublePage  string `xml:"DoublePage,attr"`
	ImageSize   string `xml:"ImageSize,attr"`
	ImageWidth  string `xml:"ImageWidth,attr"`
	ImageHeight string `xml:"ImageHeight,attr"`
}

func Parse(path string) (*mediafile.ParsedMetadata, error) {
	return ParseNamed(path, filepath.Base(path))
}

// ParseNamed is Parse of a file read at path that is to be named name,
// which a series number missing from its ComicInfo is read from, as when a
// file held elsewhere is read for the name it's given in a Library.
func ParseNamed(path, name string) (*mediafile.ParsedMetadata, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	defer f.Close()

	stats, err := f.Stat()
	if err != nil {
		return nil, errors.WithStack(err)
	}
	size := stats.Size()

	zipReader, err := zip.NewReader(f, size)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	// Parse ComicInfo.xml if it exists
	var comicInfo *ComicInfo
	for _, file := range zipReader.File {
		if strings.ToLower(file.Name) == "comicinfo.xml" {
			r, err := file.Open()
			if err != nil {
				return nil, errors.WithStack(err)
			}
			comicInfo, err = ParseComicInfo(r)
			if err != nil {
				return nil, errors.WithStack(err)
			}
			break
		}
	}

	imageFiles := PageImages(zipReader)

	// Extract image file paths for chapter detection
	imagePaths := make([]string, len(imageFiles))
	for i, f := range imageFiles {
		imagePaths[i] = f.Name
	}

	// Detect chapters from image file paths
	chapters := DetectChapters(imagePaths)

	// Extract cover image, page index, and page count
	coverData, coverMimeType, coverPage, pageCount, err := extractCoverImage(imageFiles, comicInfo)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	// Build metadata from ComicInfo
	title := ""
	authors := []mediafile.ParsedAuthor{}
	series := ""
	var seriesNumber *float64
	var seriesNumberEnd *float64
	var seriesNumberUnit *string

	if comicInfo != nil {
		title = comicInfo.Title
		series = comicInfo.Series

		// ComicInfo Number may contain either a single number or an omnibus range.
		if start, end, ok := seriesnum.ParseRange(comicInfo.Number); ok {
			seriesNumber = &start
			seriesNumberEnd = end
		}

		// Collect all creator fields with their roles
		// Track seen names per role to avoid duplicates within the same role
		seenByRole := make(map[string]map[string]bool)

		addCreators := func(creatorStr, role string) {
			if creatorStr == "" {
				return
			}
			if seenByRole[role] == nil {
				seenByRole[role] = make(map[string]bool)
			}
			for _, name := range splitCreators(creatorStr) {
				if !seenByRole[role][name] {
					authors = append(authors, mediafile.ParsedAuthor{Name: name, Role: role})
					seenByRole[role][name] = true
				}
			}
		}

		addCreators(comicInfo.Writer, models.AuthorRoleWriter)
		addCreators(comicInfo.Penciller, models.AuthorRolePenciller)
		addCreators(comicInfo.Inker, models.AuthorRoleInker)
		addCreators(comicInfo.Colorist, models.AuthorRoleColorist)
		addCreators(comicInfo.Letterer, models.AuthorRoleLetterer)
		addCreators(comicInfo.CoverArtist, models.AuthorRoleCoverArtist)
		addCreators(comicInfo.Editor, models.AuthorRoleEditor)
		addCreators(comicInfo.Translator, models.AuthorRoleTranslator)
	}

	// Extract genres and tags from ComicInfo
	var genres []string
	var tags []string
	if comicInfo != nil {
		if comicInfo.Genre != "" {
			genres = fileutils.SplitNames(comicInfo.Genre)
		}
		if comicInfo.Tags != "" {
			tags = fileutils.SplitNames(comicInfo.Tags)
		}
	}

	// Extract description from Summary (strip HTML tags for clean display)
	var description string
	if comicInfo != nil && comicInfo.Summary != "" {
		description = htmlutil.StripTags(comicInfo.Summary)
	}

	// Extract URL from Web
	var url string
	if comicInfo != nil && comicInfo.Web != "" {
		url = comicInfo.Web
	}

	// Extract publisher — prefer Imprint over Publisher when both present (more specific)
	var publisher string
	if comicInfo != nil {
		if comicInfo.Imprint != "" {
			publisher = comicInfo.Imprint
		} else if comicInfo.Publisher != "" {
			publisher = comicInfo.Publisher
		}
	}

	// Extract release date from Year/Month/Day
	var releaseDate *time.Time
	if comicInfo != nil && comicInfo.Year != "" {
		year, err := strconv.Atoi(comicInfo.Year)
		if err == nil {
			month := 1
			day := 1
			if comicInfo.Month != "" {
				if m, err := strconv.Atoi(comicInfo.Month); err == nil && m >= 1 && m <= 12 {
					month = m
				}
			}
			if comicInfo.Day != "" {
				if d, err := strconv.Atoi(comicInfo.Day); err == nil && d >= 1 && d <= 31 {
					day = d
				}
			}
			t := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
			releaseDate = &t
		}
	}

	// The filename provides a fallback atomic number group only when ComicInfo
	// does not provide one. Never combine endpoints and units from two sources.
	if seriesNumber == nil {
		filenameStart, filenameEnd, filenameUnit := extractSeriesNumberFromFilename(name)
		if filenameStart != nil {
			seriesNumber = filenameStart
			seriesNumberEnd = filenameEnd
			seriesNumberUnit = filenameUnit
		}
	}

	// Extract language from LanguageISO
	var language *string
	if comicInfo != nil && comicInfo.LanguageISO != "" {
		language = mediafile.NormalizeLanguage(comicInfo.LanguageISO)
	}

	var readingDirection *string
	if comicInfo != nil {
		readingDirection = ReadingDirectionFromManga(comicInfo.Manga)
	}

	// Parse GTIN as identifier
	var identifiersList []mediafile.ParsedIdentifier
	if comicInfo != nil && comicInfo.GTIN != "" {
		gtin := strings.TrimSpace(comicInfo.GTIN)
		idType := identifiers.DetectType(gtin, "")
		if idType == identifiers.TypeUnknown {
			// For CBZ, unknown GTIN is stored as "other"
			idType = identifiers.TypeOther
		}
		identifiersList = append(identifiersList, mediafile.ParsedIdentifier{
			Type:  string(idType),
			Value: gtin,
		})
	}

	return &mediafile.ParsedMetadata{
		Title:            title,
		Authors:          authors,
		Series:           series,
		SeriesNumber:     seriesNumber,
		SeriesNumberEnd:  seriesNumberEnd,
		SeriesNumberUnit: seriesNumberUnit,
		Genres:           genres,
		Tags:             tags,
		Description:      description,
		Publisher:        publisher,
		URL:              url,
		ReleaseDate:      releaseDate,
		Language:         language,
		ReadingDirection: readingDirection,
		CoverMimeType:    coverMimeType,
		CoverData:        coverData,
		CoverPage:        coverPage,
		PageCount:        pageCount,
		DataSource:       models.DataSourceCBZMetadata,
		Identifiers:      identifiersList,
		Chapters:         chapters,
	}, nil
}

// ComicInfo's Manga values: Yes is manga that reads left to right, and
// YesAndRightToLeft is manga that reads right to left.
const (
	MangaYes               = "Yes"
	MangaNo                = "No"
	MangaYesAndRightToLeft = "YesAndRightToLeft"
)

// ReadingDirectionFromManga is the Reading Direction a ComicInfo Manga value
// states: right to left for YesAndRightToLeft, left to right for Yes and No,
// and nil for Unknown, an empty value, or anything else.
func ReadingDirectionFromManga(manga string) *string {
	var direction string
	switch strings.ToLower(strings.TrimSpace(manga)) {
	case strings.ToLower(MangaYesAndRightToLeft):
		direction = models.ReadingDirectionRTL
	case strings.ToLower(MangaYes), strings.ToLower(MangaNo):
		direction = models.ReadingDirectionLTR
	default:
		return nil
	}
	return &direction
}

func ParseComicInfo(r io.ReadCloser) (*ComicInfo, error) {
	defer r.Close()

	b, err := io.ReadAll(r)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	comicInfo := &ComicInfo{}
	err = xml.Unmarshal(b, comicInfo)
	if err != nil {
		return nil, errors.WithStack(err)
	}

	return comicInfo, nil
}

// extractCoverImage extracts the cover image data and returns the page index and total page count.
// Returns coverData, mimeType, pageIndex, pageCount, error.
func extractCoverImage(imageFiles []*zip.File, comicInfo *ComicInfo) ([]byte, string, *int, *int, error) {
	// Calculate page count from actual image files
	pageCount := len(imageFiles)

	if len(imageFiles) == 0 {
		return nil, "", nil, nil, nil
	}

	var targetFile *zip.File
	var coverPageIndex *int

	// Strategy 1: Look for FrontCover in ComicInfo.xml
	if comicInfo != nil && len(comicInfo.Pages.Page) > 0 {
		for _, page := range comicInfo.Pages.Page {
			if strings.ToLower(page.Type) == "frontcover" {
				// Find the image file corresponding to this page
				pageNum, err := strconv.Atoi(page.Image)
				if err == nil && pageNum >= 0 && pageNum < len(imageFiles) {
					targetFile = imageFiles[pageNum]
					coverPageIndex = &pageNum
					break
				}
			}
		}

		// Strategy 2: Look for InnerCover if no FrontCover found
		if targetFile == nil {
			for _, page := range comicInfo.Pages.Page {
				if strings.ToLower(page.Type) == "innercover" {
					pageNum, err := strconv.Atoi(page.Image)
					if err == nil && pageNum >= 0 && pageNum < len(imageFiles) {
						targetFile = imageFiles[pageNum]
						coverPageIndex = &pageNum
						break
					}
				}
			}
		}
	}

	// Strategy 3: Use the first image file
	if targetFile == nil {
		targetFile = imageFiles[0]
		zero := 0
		coverPageIndex = &zero
	}

	// Extract the cover image data
	r, err := targetFile.Open()
	if err != nil {
		return nil, "", nil, nil, errors.WithStack(err)
	}
	defer r.Close()

	coverData, err := io.ReadAll(r)
	if err != nil {
		return nil, "", nil, nil, errors.WithStack(err)
	}

	// Determine MIME type from extension
	ext := strings.ToLower(filepath.Ext(targetFile.Name))
	mimeType := ""
	switch ext {
	case ".jpg", ".jpeg":
		mimeType = "image/jpeg"
	case ".png":
		mimeType = "image/png"
	case ".gif":
		mimeType = "image/gif"
	case ".webp":
		mimeType = "image/webp"
	}

	return coverData, mimeType, coverPageIndex, &pageCount, nil
}

func splitCreators(creators string) []string {
	return fileutils.SplitNames(creators)
}

// cbzParensRE matches parenthesized metadata sections like (2020), (Digital), (group).
var cbzParensRE = regexp.MustCompile(`\([^)]*\)`)

func extractSeriesNumberFromFilename(filename string) (start, end *float64, unit *string) {
	nameWithoutExt := strings.TrimSuffix(filename, filepath.Ext(filename))
	nameWithoutExt = strings.TrimSpace(cbzParensRE.ReplaceAllString(nameWithoutExt, ""))

	normalized, parsedUnit, ok := fileutils.NormalizeSeriesNumberInTitle(nameWithoutExt, models.FileTypeCBZ)
	if !ok {
		return nil, nil, nil
	}
	_, start, end, parsedUnit, ok = fileutils.ExtractSeriesFromTitle(normalized, models.FileTypeCBZ)
	if !ok {
		return nil, nil, nil
	}
	return start, end, &parsedUnit
}
