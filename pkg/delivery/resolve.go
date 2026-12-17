package delivery

import (
	"slices"

	"github.com/shishobooks/shisho/pkg/ffmpeg"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// Delivery is one File that goes to a reader: the File, the File Type it is
// delivered as, and the Conversions that reach that type (none when it is
// delivered as itself).
type Delivery struct {
	File              *models.File
	DeliveredFileType string
	Chain             []models.ConversionStep
}

// Result is what a list of Delivery Rules delivers from one book, per
// category. Each category is decided on its own, so a book with an ebook and
// an audiobook delivers the best of each.
type Result struct {
	Ebook     []Delivery
	Audiobook []Delivery
	// OnlyTrackZips is set when nothing goes and only because every File
	// the rules matched would go as a zip of its Tracks.
	OnlyTrackZips bool
}

// All returns every Delivery, ebooks first.
func (r Result) All() []Delivery {
	return append(append([]Delivery{}, r.Ebook...), r.Audiobook...)
}

// Resolve is the one place that decides what a book delivers under a list of
// Delivery Rules. In each category, the earliest rule matching one of the
// book's main Files wins, and every File it matches goes, so Files tied on
// that rule all go. A rule matches a File of its source File Type only when
// a chain of Conversions reaches its delivered File Type; a rule with no
// path counts as unmatched. A File Type with no rule is never delivered, and
// neither is a supplement. Nor is a File that would go as a zip of its
// Tracks (DeliversTrackZip), which no Device can open, so the next rule gets
// its chance; a book's Files need their Tracks loaded.
func Resolve(rules []Rule, book *models.Book) Result {
	ebooks, ebookZips := resolveCategory(rules, book.Files, models.IsEbookFileType)
	audiobooks, audiobookZips := resolveCategory(rules, book.Files, models.IsAudiobookFileType)
	return Result{
		Ebook:         ebooks,
		Audiobook:     audiobooks,
		OnlyTrackZips: len(ebooks) == 0 && len(audiobooks) == 0 && (ebookZips || audiobookZips),
	}
}

// DeliversTrackZip reports whether file delivered as deliveredType reaches a
// reader as a zip of its Tracks: an MP3 of several Tracks delivered as MP3,
// and an M4B of several Tracks delivered as M4B without ffmpeg to join them
// (ADR 0036). file needs its Tracks loaded.
func DeliversTrackZip(file *models.File, deliveredType string) bool {
	if !file.IsMultiTrack() || deliveredType != file.FileType {
		return false
	}
	return file.FileType == models.FileTypeMP3 || JoinUnavailable(file, deliveredType)
}

// JoinUnavailable reports whether file delivered as deliveredType is an M4B
// joined from several Tracks while ffmpeg, which joins them, is missing.
// file needs its Tracks loaded.
func JoinUnavailable(file *models.File, deliveredType string) bool {
	return file.IsMultiTrack() && file.FileType == models.FileTypeM4B &&
		deliveredType == models.FileTypeM4B && !ffmpeg.Available()
}

// BooksWithMainFiles returns a query selecting the book_id of every main
// File of one of fileTypes that could be delivered, so a listing that
// filters by the types its rules deliver leaves out a book Resolve sends
// nothing of. It skips a File that would go as a zip of its Tracks
// (DeliversTrackZip), counting the Tracks in SQL since a listing loads no
// Tracks. No Conversion starts from an audiobook File Type, so such a File
// is delivered as its own type by any rule that delivers it.
func BooksWithMainFiles(db bun.IDB, fileTypes []string) *bun.SelectQuery {
	zipTypes := []string{models.FileTypeMP3}
	if !ffmpeg.Available() {
		zipTypes = append(zipTypes, models.FileTypeM4B)
	}
	return db.NewSelect().
		TableExpr("files AS dmf").
		Column("dmf.book_id").
		Where("dmf.file_type IN (?)", bun.List(fileTypes)).
		Where("dmf.file_role = ?", models.FileRoleMain).
		Where("NOT (dmf.file_type IN (?) AND (SELECT COUNT(*) FROM file_tracks AS dmt WHERE dmt.file_id = dmf.id) > 1)", bun.List(zipTypes))
}

// resolveCategory returns the Files the earliest matching rule delivers, and
// whether a rule passed over a File because it would go as a zip of its
// Tracks.
func resolveCategory(rules []Rule, files []*models.File, inCategory func(string) bool) (deliveries []Delivery, passedOverZips bool) {
	for _, rule := range rules {
		if !inCategory(rule.SourceFileType) {
			continue
		}
		chain, ok := models.ConversionChain(rule.SourceFileType, rule.DeliveredFileType)
		if !ok {
			continue
		}
		for _, file := range files {
			if file.FileRole == models.FileRoleSupplement || file.FileType != rule.SourceFileType {
				continue
			}
			if DeliversTrackZip(file, rule.DeliveredFileType) {
				passedOverZips = true
				continue
			}
			deliveries = append(deliveries, Delivery{File: file, DeliveredFileType: rule.DeliveredFileType, Chain: chain})
		}
		if len(deliveries) > 0 {
			return deliveries, passedOverZips
		}
	}
	return nil, passedOverZips
}

// SourceMatch is one way a book can be delivered as a File Type: it has a
// main File of SourceFileType and no main File of any type in Unless,
// counting only Files that could be delivered (BooksWithMainFiles).
type SourceMatch struct {
	SourceFileType string
	Unless         []string
}

// DeliveredAs returns the ways a book can be delivered as fileType under
// rules, so a listing can filter on the File Type a reader receives before
// paging. A book Resolve delivers some File of as fileType meets exactly one
// of them: in each category, the earliest rule with a chain whose source File
// Type the book has goes, so a rule delivering fileType counts only for
// books with none of the earlier rules' source File Types in its category.
// The result is never nil, so a File Type nothing is delivered as matches no
// book. Keep it in step with resolveCategory. A File that would go as a zip
// of its Tracks counts as absent, as BooksWithMainFiles applies the matches.
func DeliveredAs(rules []Rule, fileType string) []SourceMatch {
	matches := []SourceMatch{}
	var earlierEbooks, earlierAudiobooks []string
	for _, rule := range rules {
		if _, ok := models.ConversionChain(rule.SourceFileType, rule.DeliveredFileType); !ok {
			continue
		}
		var earlier *[]string
		switch {
		case models.IsEbookFileType(rule.SourceFileType):
			earlier = &earlierEbooks
		case models.IsAudiobookFileType(rule.SourceFileType):
			earlier = &earlierAudiobooks
		default:
			continue
		}
		if rule.DeliveredFileType == fileType {
			matches = append(matches, SourceMatch{SourceFileType: rule.SourceFileType, Unless: slices.Clone(*earlier)})
		}
		*earlier = append(*earlier, rule.SourceFileType)
	}
	return matches
}
