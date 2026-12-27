package pdf

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/fault"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/types"
	"github.com/pkg/errors"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
)

func init() {
	// Disable pdfcpu's on-disk config so NewDefaultConfiguration() returns its
	// in-memory defaults instead of reading/creating $HOME/.config/pdfcpu/config.yml.
	//
	// That shared file is the source of a cross-process race: `go test` runs
	// package binaries concurrently, and more than one package initializes pdfcpu
	// (pkg/pdf, pkg/filegen). On a fresh runner where the file doesn't exist yet,
	// one process can read it mid-write from another and pdfcpu panics with
	// "config problem: EOF" (it calls fault.Fail on any config load error in
	// 0.12.x). A per-process sync.Once can't guard a file shared across processes.
	//
	// We don't use anything the on-disk config provides: ValidationMode is set
	// explicitly at each call site, and we never fill PDF forms (Roboto font) or
	// validate signatures (EU certs), which are the only other things the config
	// dir bootstraps. Setting this in init() guarantees it runs before any
	// NewDefaultConfiguration() call in the process.
	model.ConfigPath = "disable"
}

// pdfcpuInit ensures pdfcpu's global configuration is initialized exactly once.
// With the on-disk config disabled (see init), NewDefaultConfiguration() is pure
// and this Once is belt-and-suspenders, but it remains cheap and harmless.
var pdfcpuInit sync.Once

// EnsurePdfcpuInit initializes pdfcpu's global state exactly once. This must be
// called before any concurrent use of pdfcpu's NewDefaultConfiguration().
// Safe to call from multiple goroutines; only the first call does work.
func EnsurePdfcpuInit() {
	pdfcpuInit.Do(func() { model.NewDefaultConfiguration() })
}

// Parse reads metadata from a PDF file and returns it in the
// mediafile.ParsedMetadata format for compatibility with the existing scanner.
// It returns mediafile.ErrDRMProtected for a DRM-protected PDF (see CheckDRM).
func Parse(path string) (*mediafile.ParsedMetadata, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	defer f.Close()

	// Parse has no context to take a logger from, so it builds its own for
	// the best-effort warnings below.
	log := logger.New()

	// pdfcpu would turn a DRM-protected PDF down as one it can't read, or
	// read one whose trailer holds its encryption dictionary as unencrypted.
	// Without PDFium the check is best-effort, as the cover and outline are.
	if err := CheckDRM(path); errors.Is(err, mediafile.ErrDRMProtected) {
		return nil, err
	} else if err != nil {
		log.Warn("failed to check PDF for DRM, continuing without the check", logger.Data{
			"path":  path,
			"error": err.Error(),
		})
	}

	// Ensure pdfcpu global state is initialized before creating a configuration.
	// This avoids data races when Parse is called concurrently.
	EnsurePdfcpuInit()

	ctx, err := readContext(f)
	if err != nil {
		return nil, errors.Wrap(err, "failed to read PDF")
	}

	xrt := ctx.XRefTable

	// Validation walks the whole file, including page resources Parse never
	// reads, and refuses a file over a defect there that viewers ignore, such
	// as a shading's malformed /BBox. PDFium renders and outlines such files
	// fine, so read the metadata without validation rather than skip the file.
	if err := validateContext(ctx); err != nil {
		data := logger.Data{"path": path, "error": err.Error()}
		var validationErr *model.ValidationError
		if errors.As(err, &validationErr) {
			data["object"] = validationErr.ObjectNumber()
		}
		log.Warn("PDF failed validation, reading its metadata without it", data)
		// A validation that fails partway leaves the objects it walked
		// rewritten, such as page tree nodes with their /Kids cleared, so
		// read the file again before reading anything from it.
		if ctx, err = readContext(f); err != nil {
			return nil, errors.Wrap(err, "failed to read PDF")
		}
		xrt = ctx.XRefTable
		if err := readUnvalidatedMetadata(xrt); err != nil {
			return nil, errors.Wrap(err, "failed to read PDF")
		}
	}

	// The catalog holds Lang and the viewer preferences read below.
	// Validation loads it, and the page count above does without validation.
	if _, err := xrt.Catalog(); err != nil {
		return nil, errors.Wrap(err, "failed to read PDF catalog")
	}

	// Extract title
	title := bookTitle(xrt.Title)

	// Extract authors (split on comma, ampersand, or semicolon)
	var authors []mediafile.ParsedAuthor
	authorStr := strings.TrimSpace(xrt.Author)
	if authorStr != "" {
		authors = splitAuthors(authorStr)
	}

	// Extract description from Subject
	description := strings.TrimSpace(xrt.Subject)

	// Extract tags from Keywords
	var tags []string
	keywords := strings.TrimSpace(xrt.Keywords)
	if keywords != "" {
		tags = splitKeywords(keywords)
	}

	// Extract release date from CreationDate
	var releaseDate *time.Time
	if xrt.CreationDate != "" {
		if t, ok := parsePDFDate(xrt.CreationDate); ok {
			releaseDate = &t
		}
	}

	// Extract page count
	var pageCount *int
	if xrt.PageCount > 0 {
		pc := xrt.PageCount
		pageCount = &pc
	}

	// Extract cover image (best-effort: don't fail Parse if cover extraction fails).
	// PDF is a page-based format — always set CoverPage to 0 regardless of whether
	// cover extraction succeeds. This ensures the frontend shows the page picker
	// and the file type guard blocks external covers consistently.
	page0 := 0
	coverPage := &page0
	var coverData []byte
	var coverMime string
	if cd, cm, err := extractCover(path); err != nil {
		log.Warn("failed to extract PDF cover, continuing without it", logger.Data{
			"path":  path,
			"error": err.Error(),
		})
	} else {
		coverData = cd
		coverMime = cm
	}

	// Extract language from the PDF document catalog (Lang entry, BCP 47).
	// The pdfcpu XRefTable does not expose Lang as a dedicated field, but the
	// catalog dict is in RootDict once Catalog() has loaded it.
	var language *string
	if xrt.RootDict != nil {
		if langObj, ok := xrt.RootDict["Lang"]; ok {
			if langLit, ok := langObj.(types.StringLiteral); ok {
				langStr := strings.TrimSpace(langLit.Value())
				if langStr != "" {
					language = mediafile.NormalizeLanguage(langStr)
				}
			}
		}
	}

	readingDirection := readingDirectionFromCatalog(xrt)

	// Extract outline (bookmarks) as chapters. Best-effort: don't fail Parse.
	var chapters []mediafile.ParsedChapter
	outlineEntries, outlineErr := ExtractOutline(path)
	if outlineErr != nil {
		log.Warn("failed to extract PDF outline, continuing without chapters", logger.Data{
			"path":  path,
			"error": outlineErr.Error(),
		})
	} else {
		for _, entry := range outlineEntries {
			startPage := entry.StartPage
			chapters = append(chapters, mediafile.ParsedChapter{
				Title:     entry.Title,
				StartPage: &startPage,
			})
		}
	}

	return &mediafile.ParsedMetadata{
		Title:            title,
		Authors:          authors,
		Description:      description,
		Tags:             tags,
		ReleaseDate:      releaseDate,
		PageCount:        pageCount,
		Language:         language,
		CoverData:        coverData,
		CoverMimeType:    coverMime,
		CoverPage:        coverPage,
		Chapters:         chapters,
		DataSource:       models.DataSourcePDFMetadata,
		ReadingDirection: readingDirection,
	}, nil
}

// readContext reads f from its start into a pdfcpu context, without
// validating it.
func readContext(f *os.File) (*model.Context, error) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, errors.WithStack(err)
	}
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	return api.ReadContext(context.Background(), f, conf)
}

// validateContext validates ctx as api.ReadAndValidate does, turning
// pdfcpu's internal panics into errors.
func validateContext(ctx *model.Context) (err error) {
	defer fault.Catch(&err)
	return api.ValidateContext(context.Background(), ctx)
}

// readUnvalidatedMetadata fills the fields of xrt, a context no validation
// has touched, that Parse reads and that pdfcpu only sets while validating:
// the page count, and the document info dictionary's entries. Validation also lets XMP metadata override the info
// dictionary; this reads the info dictionary alone, and skips any entry it
// can't decode.
func readUnvalidatedMetadata(xrt *model.XRefTable) error {
	pageCount, err := countPages(xrt)
	if err != nil {
		return errors.Wrap(err, "failed to count pages")
	}
	xrt.PageCount = pageCount

	if xrt.Info == nil {
		return nil
	}
	info, err := xrt.DereferenceDict(*xrt.Info)
	if err != nil || info == nil {
		return nil //nolint:nilerr // the info dictionary is optional, so an unreadable one is the same as none
	}
	fields := map[string]*string{
		"Title":        &xrt.Title,
		"Author":       &xrt.Author,
		"Subject":      &xrt.Subject,
		"Keywords":     &xrt.Keywords,
		"CreationDate": &xrt.CreationDate,
	}
	for key, field := range fields {
		if value, err := xrt.DereferenceStringOrHexLiteral(info[key], model.V10, nil); err == nil {
			*field = value
		}
	}
	return nil
}

// maxPageTreeDepth bounds how deep countPages walks. Real page trees are a
// few levels deep; this only stops a malformed one from running away.
const maxPageTreeDepth = 64

// countPages counts the pages in xrt's page tree by walking it. It never
// trusts /Count, which validation would have checked against the tree. It
// counts as PDFium, which renders the pages, does: a node with no /Kids is
// a page, and a page listed twice counts twice. A branch reached twice, a
// child that isn't an indirect reference, or a tree with no pages fails.
func countPages(xrt *model.XRefTable) (int, error) {
	catalog, err := xrt.Catalog()
	if err != nil {
		return 0, errors.WithStack(err)
	}
	// The catalog's /Pages is read directly rather than through xrt.Pages(),
	// which turns down a tree written into the catalog that validation would
	// have repaired.
	rootObj, _ := catalog.Find("Pages")
	root, err := xrt.DereferenceDict(rootObj)
	if err != nil {
		return 0, errors.WithStack(err)
	}
	if root == nil {
		return 0, errors.New("no page tree")
	}

	visited := map[int]bool{}
	if ref, ok := rootObj.(types.IndirectRef); ok {
		visited[ref.ObjectNumber.Value()] = true
	}
	var walk func(node types.Dict, depth int) (int, error)
	walk = func(node types.Dict, depth int) (int, error) {
		kidsObj, ok := node.Find("Kids")
		if !ok {
			return 1, nil
		}
		if depth >= maxPageTreeDepth {
			return 0, errors.New("page tree is too deep")
		}
		kids, err := xrt.DereferenceArray(kidsObj)
		if err != nil {
			return 0, errors.WithStack(err)
		}
		count := 0
		for i, kidObj := range kids {
			if kidObj == nil {
				continue
			}
			ref, ok := kidObj.(types.IndirectRef)
			if !ok {
				return 0, errors.Errorf("page tree kid %d is a %T, not an indirect reference", i, kidObj)
			}
			kid, err := xrt.DereferenceDict(ref)
			if err != nil {
				return 0, errors.WithStack(err)
			}
			if kid == nil {
				continue
			}
			if _, isBranch := kid.Find("Kids"); isBranch {
				if visited[ref.ObjectNumber.Value()] {
					return 0, errors.Errorf("page tree holds node %d twice", ref.ObjectNumber.Value())
				}
				visited[ref.ObjectNumber.Value()] = true
			}
			n, err := walk(kid, depth+1)
			if err != nil {
				return 0, err
			}
			count += n
		}
		return count, nil
	}
	count, err := walk(root, 0)
	if err != nil {
		return 0, err
	}
	if count == 0 {
		return 0, errors.New("page tree has no pages")
	}
	return count, nil
}

// readingDirectionFromCatalog is the Reading Direction a PDF's viewer
// preferences state: /Direction /R2L runs right to left, /L2R left to right,
// and anything else, or no preferences, says nothing. Some PDFs write the
// value as a string, which a relaxed read accepts too.
func readingDirectionFromCatalog(xrt *model.XRefTable) *string {
	if xrt.RootDict == nil {
		return nil
	}
	prefsObj, ok := xrt.RootDict["ViewerPreferences"]
	if !ok {
		return nil
	}
	prefs, err := xrt.DereferenceDict(prefsObj)
	if err != nil || prefs == nil {
		return nil
	}
	value, err := xrt.Dereference(prefs["Direction"])
	if err != nil {
		return nil
	}
	var stated string
	switch v := value.(type) {
	case types.Name:
		stated = v.Value()
	case types.StringLiteral:
		stated = v.Value()
	default:
		return nil
	}
	var direction string
	switch stated {
	case "R2L":
		direction = models.ReadingDirectionRTL
	case "L2R":
		direction = models.ReadingDirectionLTR
	default:
		return nil
	}
	return &direction
}

// splitAuthors splits an author string on comma, ampersand, or semicolon
// delimiters and returns a slice of ParsedAuthor entries.
func splitAuthors(s string) []mediafile.ParsedAuthor {
	// Split on comma, ampersand, or semicolon
	parts := splitOnDelimiters(s)
	authors := make([]mediafile.ParsedAuthor, 0, len(parts))
	for _, p := range parts {
		name := strings.TrimSpace(p)
		if name != "" {
			authors = append(authors, mediafile.ParsedAuthor{Name: name})
		}
	}
	return authors
}

// splitKeywords splits a keywords string on comma or semicolon delimiters.
func splitKeywords(s string) []string {
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == ';'
	})
	tags := make([]string, 0, len(parts))
	for _, p := range parts {
		tag := strings.TrimSpace(p)
		if tag != "" {
			tags = append(tags, tag)
		}
	}
	return tags
}

// splitOnDelimiters splits a string on comma, ampersand, or semicolon.
func splitOnDelimiters(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == '&' || r == ';'
	})
}

// parsePDFDate attempts to parse a PDF date string using pdfcpu's DateTime parser,
// with fallback formats for non-standard dates.
func parsePDFDate(s string) (time.Time, bool) {
	// Use pdfcpu's built-in date parser which handles the standard PDF date format
	// D:YYYYMMDDHHmmSSOHH'mm' and many variants
	if t, ok := types.DateTime(s, true); ok {
		return t, true
	}

	// Fallback: try common date formats
	fallbackFormats := []string{
		"2006-01-02T15:04:05Z",
		"2006-01-02T15:04:05-07:00",
		"2006-01-02",
		"2006",
	}
	for _, format := range fallbackFormats {
		if t, err := time.Parse(format, s); err == nil {
			return t, true
		}
	}

	return time.Time{}, false
}

// sourceDocumentExts are extensions of the documents PDFs are exported
// from: layout programs, word processors, and the like. Endings that are
// also words or web addresses, such as .ai, .fm, and .key, aren't among
// them, so a title like "A Guide to fast.ai" is kept.
var sourceDocumentExts = map[string]bool{
	".doc": true, ".docx": true, ".dot": true, ".dotx": true, ".htm": true,
	".html": true, ".idml": true, ".indd": true, ".odp": true, ".odt": true,
	".p65": true, ".pages": true, ".pdf": true, ".pm6": true, ".ppt": true,
	".pptx": true, ".psd": true, ".qxd": true, ".qxp": true, ".rtf": true,
	".txt": true, ".wpd": true,
}

// bookTitle is the book's title from a PDF's Title, "" when it's the name
// of the document the PDF was exported from, as InDesign and Word leave
// ("TempFilePDF.indd", "Microsoft Word - Dune.docx"), so the file's name is
// used instead.
func bookTitle(raw string) string {
	title := strings.TrimSpace(raw)
	if sourceDocumentExts[strings.ToLower(filepath.Ext(title))] {
		return ""
	}
	return title
}
