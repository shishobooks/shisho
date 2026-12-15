package models

import (
	"cmp"
	"context"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/uptrace/bun"
)

const (
	//tygo:emit export type FileType = typeof FileTypeAZW3 | typeof FileTypeCBZ | typeof FileTypeEPUB | typeof FileTypeKePub | typeof FileTypeM4B | typeof FileTypeMOBI | typeof FileTypeMP3 | typeof FileTypePDF;
	//tygo:emit export type DeliveredFileType = FileType;
	FileTypeAZW3 = "azw3"
	FileTypeCBZ  = "cbz"
	FileTypeEPUB = "epub"
	// FileTypeKePub is Kobo's EPUB: an EPUB with Kobo markup, named
	// .kepub.epub. Kobo readers and KOReader tell it from an EPUB by that
	// name alone, and so does Shisho. A Calibre library stores one as a
	// bare .kepub, which is a KePub too.
	FileTypeKePub = "kepub"
	FileTypeM4B   = "m4b"
	FileTypeMOBI  = "mobi"
	// FileTypeMP3 is an audiobook File of one or more .mp3 Tracks (ADR 0035).
	FileTypeMP3 = "mp3"
	FileTypePDF = "pdf"
)

// kepubExtension is a KePub's extension. filepath.Ext sees only its last
// part, which is an EPUB's.
const kepubExtension = ".kepub.epub"

// builtInFileTypesByExtension maps every extension Shisho parses itself
// (lowercase, no dot) to its file type. A file type is not always its
// extension: .azw and .prc files are MOBI, and .m4a files are M4B (ADR
// 0018). This set can grow in any release (ADR 0019); a plugin file parser
// that declares an extension here is not used for it. A .kepub.epub, whose last
// extension is an EPUB's, is matched by isKePubPath instead.
var builtInFileTypesByExtension = map[string]string{
	"azw3":  FileTypeAZW3,
	"cbz":   FileTypeCBZ,
	"epub":  FileTypeEPUB,
	"kepub": FileTypeKePub,
	"m4b":   FileTypeM4B,
	"m4a":   FileTypeM4B,
	"mobi":  FileTypeMOBI,
	"mp3":   FileTypeMP3,
	"azw":   FileTypeMOBI,
	"prc":   FileTypeMOBI,
	"pdf":   FileTypePDF,
}

// FileTypeForPath returns the file type for a path: KePub for a .kepub.epub,
// the built-in type its extension maps to (KePub for a bare .kepub too), or
// else the lowercase extension without the dot, which is how plugin-parsed
// files and supplements are typed.
func FileTypeForPath(path string) string {
	if isKePubPath(path) {
		return FileTypeKePub
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(path), "."))
	if fileType, ok := builtInFileTypesByExtension[ext]; ok {
		return fileType
	}
	return ext
}

// FileExtensionForPath returns a path's extension with its leading dot, as
// filepath.Ext does, except that a KePub's is the whole .kepub.epub. Code
// that renames a file keeps this, so a KePub stays one.
func FileExtensionForPath(path string) string {
	if isKePubPath(path) {
		return path[len(path)-len(kepubExtension):]
	}
	return filepath.Ext(path)
}

func isKePubPath(path string) bool {
	return strings.HasSuffix(strings.ToLower(filepath.Base(path)), kepubExtension)
}

// IsBuiltInFileExtension reports whether an extension (lowercase, no dot)
// belongs to a built-in file type. Plugin file parsers are not used for
// these, and the set can grow in any release (ADR 0019).
func IsBuiltInFileExtension(ext string) bool {
	_, ok := builtInFileTypesByExtension[ext]
	return ok
}

// BuiltInFileExtensions returns every extension (lowercase, no dot) of a
// built-in file type, sorted.
func BuiltInFileExtensions() []string {
	return slices.Sorted(maps.Keys(builtInFileTypesByExtension))
}

// BuiltInFileTypes are the file types Shisho parses itself. Each is eligible
// to be a main file.
var BuiltInFileTypes = []string{FileTypeAZW3, FileTypeCBZ, FileTypeEPUB, FileTypeKePub, FileTypeM4B, FileTypeMOBI, FileTypeMP3, FileTypePDF}

// IsBuiltInFileType reports whether Shisho parses this file type itself.
// These are also the File Types a File can be delivered as, which is why
// the generated DeliveredFileType is FileType.
func IsBuiltInFileType(fileType string) bool {
	return slices.Contains(BuiltInFileTypes, fileType)
}

// CompareFilesInBookOrder orders a Book's Files as its loaders return them:
// by File Type, then oldest first. Code that takes a Book's first File sorts
// by it, so two Files of one type don't trade places between loads.
func CompareFilesInBookOrder(a, b *File) int {
	return cmp.Or(cmp.Compare(a.FileType, b.FileType), cmp.Compare(a.ID, b.ID))
}

// EbookFileTypes are the file types in the ebook cover category, as opposed
// to audiobooks. Preferred Cover is exclusive within a category.
var EbookFileTypes = []string{FileTypeEPUB, FileTypeKePub, FileTypeAZW3, FileTypeMOBI, FileTypeCBZ, FileTypePDF}

// IsEbookFileType reports whether a file type is in the ebook cover category.
func IsEbookFileType(fileType string) bool {
	return slices.Contains(EbookFileTypes, fileType)
}

// AudiobookFileTypes are the audio File Types: the category opposite the
// ebook File Types. Their Files are made of Tracks (ADR 0035).
var AudiobookFileTypes = []string{FileTypeM4B, FileTypeMP3}

// IsAudiobookFileType reports whether a file type is an audiobook (M4B or
// MP3), the category opposite the ebook File Types. Check it rather than
// comparing with FileTypeM4B, so every audio File Type is treated alike.
func IsAudiobookFileType(fileType string) bool {
	return slices.Contains(AudiobookFileTypes, fileType)
}

// CoverRank orders a Book's Files when none is the Preferred Cover: ebooks go
// EPUB, KePub, AZW3, MOBI, CBZ, then PDF, and audiobooks go M4B, then MP3.
// The cover pick ranks ebooks and audiobooks in separate lists. Types
// without a rank of their own share the last, and the pick breaks every tie
// by File id, so each page picks the same cover. app/utils/fileTypes.ts
// mirrors it.
func CoverRank(fileType string) int {
	switch fileType {
	case FileTypeEPUB:
		return 0
	case FileTypeKePub:
		return 1
	case FileTypeAZW3:
		return 2
	case FileTypeMOBI:
		return 3
	case FileTypeCBZ:
		return 4
	case FileTypePDF:
		return 5
	case FileTypeM4B:
		return 6
	case FileTypeMP3:
		return 7
	}
	return 8
}

// Reading Directions: the order a Page-based File's pages run in. A File
// with none runs left to right.
const (
	//tygo:emit export type ReadingDirection = typeof ReadingDirectionLTR | typeof ReadingDirectionRTL;
	ReadingDirectionLTR = "ltr"
	ReadingDirectionRTL = "rtl"
)

// IsReadingDirection reports whether s is a Reading Direction.
func IsReadingDirection(s string) bool {
	return s == ReadingDirectionLTR || s == ReadingDirectionRTL
}

const (
	//tygo:emit export type FileRole = typeof FileRoleMain | typeof FileRoleSupplement;
	FileRoleMain       = "main"
	FileRoleSupplement = "supplement"
)

const (
	//tygo:emit export type ReviewOverride = typeof ReviewOverrideReviewed | typeof ReviewOverrideUnreviewed;
	ReviewOverrideReviewed   = "reviewed"
	ReviewOverrideUnreviewed = "unreviewed"
)

// ReviewedFilter values for the book list endpoint's reviewed_filter query
// param. "" and "all" both mean "all books"; the other two scope to
// needs-review or reviewed books respectively.
const (
	//tygo:emit export type ReviewedFilter = typeof ReviewedFilterAll | typeof ReviewedFilterNeedsReview | typeof ReviewedFilterReviewed;
	ReviewedFilterAll         = "all"
	ReviewedFilterNeedsReview = "needs_review"
	ReviewedFilterReviewed    = "reviewed"
)

type File struct {
	bun.BaseModel `bun:"table:files,alias:f" tstype:"-"`

	ID                       int               `bun:",pk,nullzero" json:"id"`
	CreatedAt                time.Time         `json:"created_at"`
	UpdatedAt                time.Time         `json:"updated_at"`
	LibraryID                int               `bun:",nullzero" json:"library_id"`
	BookID                   int               `bun:",nullzero" json:"book_id"`
	Book                     *Book             `bun:"rel:belongs-to" json:"book" tstype:"Book"`
	Filepath                 string            `bun:",nullzero" json:"filepath"`
	FileType                 string            `bun:",nullzero" json:"file_type" tstype:"FileType"`
	FileRole                 string            `bun:",nullzero,default:'main'" json:"file_role" tstype:"FileRole"`
	FilesizeBytes            int64             `json:"filesize_bytes"`
	FileModifiedAt           *time.Time        `json:"file_modified_at"`
	ScanError                *string           `json:"scan_error"` // Why the last scan could not parse the file; nil when it parsed fine
	CoverImageFilename       *string           `json:"cover_image_filename"`
	CoverMimeType            *string           `json:"cover_mime_type"`
	CoverSource              *string           `json:"cover_source" tstype:"DataSource"`
	CoverPage                *int              `json:"cover_page"` // 0-indexed page number for CBZ/PDF cover, NULL for EPUB/M4B
	Name                     *string           `json:"name"`
	NameSource               *string           `json:"name_source" tstype:"DataSource"`
	PageCount                *int              `json:"page_count"` // Number of pages for CBZ/PDF files, NULL for EPUB/M4B
	AudiobookDurationSeconds *float64          `json:"audiobook_duration_seconds"`
	WordCount                *int              `json:"word_count"`       // Words in a reflowable ebook's text (EPUB, KePub, MOBI, AZW3), NULL until counted and for other file types
	WordCountFailed          bool              `bun:",notnull" json:"-"` // The file's current content couldn't be counted, so scans don't try again until it changes
	DRMCheckPending          bool              `bun:",notnull" json:"-"` // A scan checks the file for DRM even while it's unchanged: it was imported before every EPUB and PDF was checked (ADR 0031)
	AudiobookBitrateBps      *int              `json:"audiobook_bitrate_bps"`
	AudiobookCodec           *string           `json:"audiobook_codec"`
	Narrators                []*Narrator       `bun:"rel:has-many,join:id=file_id" json:"narrators,omitempty" tstype:"Narrator[]"`
	NarratorSource           *string           `json:"narrator_source" tstype:"DataSource"`
	Identifiers              []*FileIdentifier `bun:"rel:has-many,join:id=file_id" json:"identifiers,omitempty" tstype:"FileIdentifier[]"`
	IdentifierSource         *string           `json:"identifier_source" tstype:"DataSource"`
	Chapters                 []*Chapter        `bun:"rel:has-many,join:id=file_id" json:"chapters,omitempty" tstype:"Chapter[]"`
	URL                      *string           `json:"url"`
	URLSource                *string           `json:"url_source" tstype:"DataSource"`
	ReleaseDate              *time.Time        `json:"release_date"`
	ReleaseDateSource        *string           `json:"release_date_source" tstype:"DataSource"`
	PublisherID              *int              `json:"publisher_id"`
	PublisherSource          *string           `json:"publisher_source" tstype:"DataSource"`
	Publisher                *Publisher        `bun:"rel:belongs-to,join:publisher_id=id" json:"publisher,omitempty" tstype:"Publisher"`
	ChapterSource            *string           `json:"chapter_source" tstype:"DataSource"`
	Language                 *string           `json:"language"`
	LanguageSource           *string           `json:"language_source" tstype:"DataSource"`
	Abridged                 *bool             `json:"abridged"`
	AbridgedSource           *string           `json:"abridged_source" tstype:"DataSource"`
	ReadingDirection         *string           `json:"reading_direction" tstype:"ReadingDirection | null"` // Page-based Files only; nil runs left to right
	ReadingDirectionSource   *string           `json:"reading_direction_source" tstype:"DataSource"`
	ReviewOverride           *string           `json:"review_override" tstype:"ReviewOverride"`
	// Grouping is how an audiobook File's Tracks were decided (ADR 0035):
	// by the Scan, or by a user splitting or combining Files, which later
	// Scans keep.
	Grouping string `bun:",notnull,default:'automatic'" json:"grouping" tstype:"FileGrouping"`
	// FileRoleSource is manual once a user set the File's role, so a Scan
	// never promotes an audio supplement the user made one.
	FileRoleSource *string `json:"-"`
	// Tracks are an audiobook File's audio files in play order (ADR 0035):
	// one for a single-file audiobook, none for any other File.
	Tracks             []*FileTrack `bun:"rel:has-many,join:id=file_id" json:"tracks,omitempty" tstype:"FileTrack[]"`
	ReviewOverriddenAt *time.Time   `json:"review_overridden_at"`
	Reviewed           *bool        `json:"reviewed"`
	IsPreferredCover   bool         `bun:",default:false" json:"is_preferred_cover"`
	// DisplayName is the label the UI shows for the file. It is not stored:
	// AfterScanRow fills it for files loaded directly, and the book loaders
	// call ResolveBookFileDisplayNames for Book.Files, which Bun loads as a
	// has-many relation without row hooks.
	DisplayName string `bun:"-" json:"display_name"`
	// ReachableFileTypes are the File Types the file can be downloaded as:
	// its own first, then every one reachable through Conversion. A
	// supplement downloads only as itself. Like DisplayName it is not
	// stored, and is resolved alongside it.
	ReachableFileTypes []string `bun:"-" json:"reachable_file_types" tstype:"DeliveredFileType[]"`
}

// ResolveDisplayName returns the label for the file. A main file shows its
// name (the edition title), falling back to the filename. A supplement shows
// its filename unless the user set a name (source manual): the scanner stores
// the filename stem as the name when it first sees a supplement, and that
// stored value goes stale when the book is renamed or reorganized. A sidecar
// source does not count, because book edits write every file's sidecar with
// its stored name, so a rescan can restore the stale stem as sidecar. As in
// ResolveTitle, a whitespace-only name does not count as set.
func (f *File) ResolveDisplayName() string {
	if f.HasName() {
		manual := f.NameSource != nil && *f.NameSource == DataSourceManual
		if f.FileRole != FileRoleSupplement || manual {
			return *f.Name
		}
	}
	if f.Filepath == "" {
		return ""
	}
	return filepath.Base(f.Filepath)
}

// ResolveTitle returns the title a reader sees for this file: its name when
// set, otherwise the book's title, even when the book has only one file.
// Unlike ResolveDisplayName it never falls back to the filename. A
// whitespace-only name does not count as set. A nil file gives the book's
// title.
func (f *File) ResolveTitle(bookTitle string) string {
	if f.HasName() {
		return *f.Name
	}
	return bookTitle
}

// HasName reports whether the file has a name. A whitespace-only name does
// not count. Check it rather than comparing Name with "".
func (f *File) HasName() bool {
	return f != nil && f.Name != nil && strings.TrimSpace(*f.Name) != ""
}

// ChaptersCleared reports whether a user deleted every chapter of the file,
// rather than none having been found: an empty list saved as a manual edit.
// Chapters must be loaded.
func (f *File) ChaptersCleared() bool {
	return f != nil && len(f.Chapters) == 0 && f.ChapterSource != nil && *f.ChapterSource == DataSourceManual
}

// PublisherCleared reports whether a user removed the file's publisher,
// rather than none having been found.
func (f *File) PublisherCleared() bool {
	return f != nil && f.PublisherID == nil && f.Publisher == nil &&
		f.PublisherSource != nil && *f.PublisherSource == DataSourceManual
}

// IdentifiersReplaced reports whether the file's identifiers were last set by
// a user, a sidecar or a plugin, not read from the file. One the file holds
// and Shisho doesn't was then left out on purpose, not just never read.
func (f *File) IdentifiersReplaced() bool {
	return f != nil && f.IdentifierSource != nil && *f.IdentifierSource != "" &&
		GetDataSourcePriority(*f.IdentifierSource) < DataSourceFileMetadataPriority
}

func (f *File) CoverExtension() string {
	if f.CoverMimeType == nil {
		return ""
	}
	ext := ""
	switch *f.CoverMimeType {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	}
	return ext
}

// FileTypeMimeType returns the media type a file of this type is served as,
// or "" for a type Shisho does not know (a supplement's extension or a format
// only a plugin parses), which is typed by its extension instead. Downloads
// use it rather than the host's mime table, which in the Alpine image has no
// entry for .epub, .cbz, or .m4b.
func FileTypeMimeType(fileType string) string {
	switch fileType {
	case FileTypeEPUB:
		return "application/epub+zip"
	case FileTypeKePub:
		// A KePub keeps the registered EPUB type: it is an EPUB with Kobo's
		// span markup, and KOReader recognizes downloads by it.
		return "application/epub+zip"
	case FileTypeCBZ:
		return "application/vnd.comicbook+zip"
	case FileTypeM4B:
		return "audio/mp4"
	case FileTypeMP3:
		return "audio/mpeg"
	case FileTypePDF:
		return "application/pdf"
	case FileTypeMOBI:
		return "application/x-mobipocket-ebook"
	case FileTypeAZW3:
		return "application/vnd.amazon.mobi8-ebook"
	}
	return ""
}

// IsPageBasedFileType returns true for file types that derive covers from page
// content (CBZ, PDF). These formats should never have their covers replaced by
// external sources (plugins, uploads).
func IsPageBasedFileType(fileType string) bool {
	return fileType == FileTypeCBZ || fileType == FileTypePDF
}

// IsReflowableFileType reports whether a file type is an ebook whose text
// flows to fit the screen (EPUB, KePub, MOBI, AZW3): the types with a word
// count.
func IsReflowableFileType(fileType string) bool {
	switch fileType {
	case FileTypeEPUB, FileTypeKePub, FileTypeMOBI, FileTypeAZW3:
		return true
	}
	return false
}

// AfterScanRow is a Bun hook that resolves DisplayName and
// ReachableFileTypes for files loaded by a direct query (a single file, or a
// slice of files). It does not run for Book.Files: Bun scans has-many
// relations without row hooks.
func (f *File) AfterScanRow(_ context.Context) error {
	f.resolveUnstored()
	return nil
}

// resolveUnstored sets the fields computed rather than stored.
func (f *File) resolveUnstored() {
	f.DisplayName = f.ResolveDisplayName()
	if f.FileRole == FileRoleSupplement {
		f.ReachableFileTypes = []string{f.FileType}
	} else {
		f.ReachableFileTypes = ReachableFileTypes(f.FileType)
	}
}

// ResolveFileDisplayNames sets DisplayName and ReachableFileTypes on each
// file.
func ResolveFileDisplayNames(files []*File) {
	for _, f := range files {
		if f != nil {
			f.resolveUnstored()
		}
	}
}

// ResolveBookFileDisplayNames sets DisplayName and ReachableFileTypes on
// every file of each book.
// Call it wherever books are loaded with their Files relation.
func ResolveBookFileDisplayNames(books ...*Book) {
	for _, b := range books {
		if b != nil {
			ResolveFileDisplayNames(b.Files)
		}
	}
}
