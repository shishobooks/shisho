package annotations

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/bookmarks"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reflowable"
	"github.com/uptrace/bun"
)

// Errors a handler tells apart. The message a reader shows for each is in
// handlers.go.
var (
	// ErrDeleted is an edit of an Annotation that was deleted. A delete
	// wins over any edit, so the edit is taken in and ignored.
	ErrDeleted = errors.New("annotation was deleted")
	// ErrNoHighlights is a Highlight in a File whose readers offer only
	// Bookmarks.
	ErrNoHighlights = errors.New("file offers only bookmarks")
	// ErrAudiobook is an Annotation in an audiobook, whose Bookmarks are
	// made in the player.
	ErrAudiobook = errors.New("audiobook bookmarks are made in the player")
	// ErrPlaceNeeded is an Annotation without the place its File Type needs.
	ErrPlaceNeeded = errors.New("annotation has no place")
	// ErrPlaceNotInFile is a place the File doesn't have.
	ErrPlaceNotInFile = errors.New("place is not in the file")
	// ErrNoText is a Highlight whose range marks no text: a point, or ends
	// given in the wrong order.
	ErrNoText = errors.New("highlight marks no text")
	// ErrColorNeeded is a Highlight without a color.
	ErrColorNeeded = errors.New("highlight has no color")
	// ErrBookmarkColor is a Bookmark given a color.
	ErrBookmarkColor = errors.New("bookmark was given a color")
)

// contextLength is how many characters of text on each side of a passage an
// Annotation keeps, to find it again. snippetLength is how much text from a
// Bookmark's place it keeps, to show in lists and to find it by.
const (
	contextLength = 48
	snippetLength = 120
)

// Service reads and writes users' Annotations. Every method is scoped to one
// user, so no user reaches another's.
type Service struct {
	db  *bun.DB
	now func() time.Time
}

func NewService(db *bun.DB) *Service {
	return &Service{db: db, now: time.Now}
}

// HighlightsOffered reports whether readers of a File of fileType offer
// Highlights: only where the translator can place one exactly, EPUB and
// KePub today. Every reader decides by this, never by File Type, so the
// ticket that teaches the translator MOBI and AZW3 only changes this.
func HighlightsOffered(fileType string) bool {
	return fileType == models.FileTypeEPUB || fileType == models.FileTypeKePub
}

// translatable reports whether Shisho reads a File of fileType's text, to
// keep its Annotations' anchor and text.
func translatable(fileType string) bool {
	return fileType == models.FileTypeEPUB || fileType == models.FileTypeKePub
}

// File is what the Service needs to know about an Annotation's File.
type File struct {
	ID        int    `bun:"id"`
	LibraryID int    `bun:"library_id"`
	BookID    int    `bun:"book_id"`
	FileType  string `bun:"file_type"`
	Filepath  string `bun:"filepath"`
	PageCount *int   `bun:"page_count"`
}

// RetrieveFile returns the File id, or sql.ErrNoRows.
func (svc *Service) RetrieveFile(ctx context.Context, id int) (*File, error) {
	file := &File{}
	err := svc.db.NewSelect().Model((*models.File)(nil)).
		Column("f.id", "f.library_id", "f.book_id", "f.file_type", "f.filepath", "f.page_count").
		Where("f.id = ?", id).
		Scan(ctx, file)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	return file, errors.WithStack(err)
}

// BookLibrary returns the library Book id is in, or sql.ErrNoRows.
func (svc *Service) BookLibrary(ctx context.Context, id int) (int, error) {
	var libraryID int
	err := svc.db.NewSelect().Model((*models.Book)(nil)).Column("b.library_id").Where("b.id = ?", id).Scan(ctx, &libraryID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	return libraryID, errors.WithStack(err)
}

// Source is where a write came from: a reader, and, for one that keeps ids
// of its own, its Device or install and its id for the record. Source ids
// are kept per user, per Device or install, and per File (ADR 0042).
type Source struct {
	Name     string
	DeviceID *int
	// ID is the source's own id for the record, or "" for a source that
	// names records by Shisho's ids alone.
	ID string
}

// Create is a new Annotation, as a source sent it.
type Create struct {
	Kind  string
	Color *string
	Note  *string
	// CFI places it in a Reflowable File, in the copy of fileType the web
	// reader opens; Page in a Page-based File.
	CFI  *string
	Page *int
	// MadeAt is when the source made it.
	MadeAt time.Time
	// Text, Chapter, and Fraction are the source's own description of the
	// place, kept only where Shisho can't read the File.
	Text     *string
	Chapter  *string
	Fraction *float64
	// Fields are the source's own fields, as JSON, kept as they came and
	// returned only to it.
	Fields *string
}

// Edit is a change to an Annotation. A nil field stays as it is; an empty
// Note clears it.
type Edit struct {
	Note  *string
	Color *string
	CFI   *string
	// EditedAt is when the source made the edit.
	EditedAt time.Time
}

// at is t as Shisho takes a source's time: no later than now, so a clock
// running ahead can't win every conflict (ADR 0042).
func (svc *Service) at(t time.Time) time.Time {
	now := svc.now()
	if t.IsZero() || t.After(now) {
		return now
	}
	return t
}

// lock takes the database's write lock in tx before it reads, so the
// transaction never has to upgrade from reading to writing, which SQLite
// refuses once another connection has written. It changes nothing.
func lock(ctx context.Context, tx bun.Tx, userID int) error {
	_, err := tx.ExecContext(ctx, `UPDATE annotation_sources SET id = id WHERE user_id = ? AND id = 0`, userID)
	return errors.WithStack(err)
}

// Create makes an Annotation for userID in file, or, for a source record
// sent again, returns the one it made: a write sent again changes nothing.
// A source that reuses an id after a delete makes a new Annotation only when
// the create is newer than the delete; an older one is taken in and
// ignored, returning nil. created reports whether it made one.
func (svc *Service) Create(ctx context.Context, userID int, file *File, source Source, in Create) (annotation *models.Annotation, created bool, err error) {
	// A record sent again gets what it made, or nothing when it was deleted
	// since, even when the File has changed so that it couldn't be made
	// again. The transaction below decides again for a write meanwhile.
	if source.ID != "" {
		existing, settled, err := svc.sentBefore(ctx, userID, file.ID, source, svc.at(in.MadeAt))
		if err != nil || settled {
			return existing, false, err
		}
	}
	annotation, err = svc.build(ctx, file, source, in)
	if err != nil {
		return nil, false, err
	}
	annotation.UserID = userID
	err = svc.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := lock(ctx, tx, userID); err != nil {
			return err
		}
		var record *models.AnnotationSource
		if source.ID != "" {
			record = &models.AnnotationSource{}
			err := tx.NewSelect().Model(record).
				Where("ans.user_id = ? AND ans.source = ? AND IFNULL(ans.device_id, 0) = ? AND ans.file_id = ? AND ans.source_id = ?",
					userID, source.Name, deviceKey(source.DeviceID), file.ID, source.ID).
				Scan(ctx)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				record = nil
			case err != nil:
				return errors.WithStack(err)
			case record.AnnotationID != nil:
				// Sent again: the Annotation it made stands.
				existing := &models.Annotation{}
				if err := tx.NewSelect().Model(existing).Where("an.id = ?", *record.AnnotationID).Scan(ctx); err != nil {
					return errors.WithStack(err)
				}
				annotation = existing
				return nil
			case record.DeletedAt != nil && !annotation.CreatedAt.After(*record.DeletedAt):
				// Made before it was deleted: the delete wins.
				annotation = nil
				return nil
			}
		}
		if _, err := tx.NewInsert().Model(annotation).Exec(ctx); err != nil {
			return errors.WithStack(err)
		}
		created = true
		if source.ID == "" {
			return nil
		}
		if record == nil {
			_, err := tx.NewInsert().Model(&models.AnnotationSource{
				UserID: userID, FileID: file.ID, DeviceID: source.DeviceID, Source: source.Name, SourceID: source.ID,
				AnnotationID: &annotation.ID, Fields: in.Fields, CreatedAt: annotation.CreatedAt,
			}).Exec(ctx)
			return errors.WithStack(err)
		}
		record.AnnotationID = &annotation.ID
		record.CreatedAt = annotation.CreatedAt
		record.Fields = in.Fields
		_, err := tx.NewUpdate().Model(record).Column("annotation_id", "created_at", "fields").WherePK().Exec(ctx)
		return errors.WithStack(err)
	})
	if err != nil {
		return nil, false, err
	}
	return annotation, created, nil
}

// sentBefore settles a create of source's record made at made without
// building it: the Annotation a create sent before made, or nil when a
// delete since wins. settled is false when it must be made.
func (svc *Service) sentBefore(ctx context.Context, userID, fileID int, source Source, made time.Time) (annotation *models.Annotation, settled bool, err error) {
	record := &models.AnnotationSource{}
	err = svc.db.NewSelect().Model(record).
		Where("ans.user_id = ? AND ans.source = ? AND IFNULL(ans.device_id, 0) = ? AND ans.file_id = ? AND ans.source_id = ?",
			userID, source.Name, deviceKey(source.DeviceID), fileID, source.ID).
		Scan(ctx)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, false, nil
	case err != nil:
		return nil, false, errors.WithStack(err)
	case record.AnnotationID != nil:
		existing := &models.Annotation{}
		err := svc.db.NewSelect().Model(existing).Where("an.id = ?", *record.AnnotationID).Scan(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, false, nil
		}
		return existing, err == nil, errors.WithStack(err)
	case record.DeletedAt != nil && !made.After(*record.DeletedAt):
		return nil, true, nil
	}
	return nil, false, nil
}

func deviceKey(id *int) int {
	if id == nil {
		return 0
	}
	return *id
}

// build makes the Annotation in as a source sent it describes, with every
// layer its File Type keeps, ready to store.
func (svc *Service) build(ctx context.Context, file *File, source Source, in Create) (*models.Annotation, error) {
	if models.IsAudiobookFileType(file.FileType) {
		return nil, ErrAudiobook
	}
	switch in.Kind {
	case models.AnnotationKindHighlight:
		if !HighlightsOffered(file.FileType) {
			return nil, ErrNoHighlights
		}
		if in.Color == nil {
			return nil, ErrColorNeeded
		}
	case models.AnnotationKindBookmark:
		if in.Color != nil {
			return nil, ErrBookmarkColor
		}
	}
	made := svc.at(in.MadeAt)
	annotation := &models.Annotation{
		CreatedAt: made, UpdatedAt: svc.now(), FileID: file.ID, Kind: in.Kind, Color: in.Color,
		Note:         bookmarks.NormalizeNote(in.Note),
		NoteEditedAt: made, ColorEditedAt: made, RangeEditedAt: made,
		Source: source.Name,
	}
	if models.IsPageBasedFileType(file.FileType) {
		if in.Page == nil {
			return nil, ErrPlaceNeeded
		}
		if file.PageCount != nil && *in.Page >= *file.PageCount {
			return nil, ErrPlaceNotInFile
		}
		annotation.Page = in.Page
		if file.PageCount != nil && *file.PageCount > 0 {
			fraction := float64(*in.Page) / float64(*file.PageCount)
			annotation.Fraction = &fraction
		}
		chapter, err := svc.pageChapter(ctx, file.ID, *in.Page)
		if err != nil {
			return nil, err
		}
		annotation.Chapter = chapter
		return annotation, nil
	}
	if in.CFI == nil {
		return nil, ErrPlaceNeeded
	}
	if err := svc.place(ctx, file, annotation, *in.CFI); err != nil {
		return nil, err
	}
	if !translatable(file.FileType) {
		// The anchor waits for the translator; the source's own description
		// of the place is all there is to list it by.
		annotation.Text, annotation.Chapter, annotation.Fraction = in.Text, in.Chapter, in.Fraction
	}
	return annotation, nil
}

// storedRange is an anchor as it's kept.
func storedRange(r reflowable.Range) (start, end *string, err error) {
	s, err := json.Marshal(r.Start)
	if err != nil {
		return nil, nil, errors.WithStack(err)
	}
	e, err := json.Marshal(r.End)
	if err != nil {
		return nil, nil, errors.WithStack(err)
	}
	startText, endText := string(s), string(e)
	return &startText, &endText, nil
}

// anchorOf is the anchor annotation keeps, or false when it has none.
func anchorOf(annotation *models.Annotation) (reflowable.Range, bool) {
	if annotation.StartPlace == nil || annotation.EndPlace == nil {
		return reflowable.Range{}, false
	}
	var r reflowable.Range
	if json.Unmarshal([]byte(*annotation.StartPlace), &r.Start) != nil || json.Unmarshal([]byte(*annotation.EndPlace), &r.End) != nil {
		return reflowable.Range{}, false
	}
	return r, true
}

// place sets every layer of annotation's place from cfi, a place in file's
// own copy: the source's form and the copy's fingerprint, and, where Shisho
// reads the File, the anchor, text, chapter, and fraction. A range edit
// replaces them all.
func (svc *Service) place(ctx context.Context, file *File, annotation *models.Annotation, cfi string) error {
	copyType := file.FileType
	annotation.Locator, annotation.LocatorCopy = &cfi, &copyType
	annotation.LocatorFingerprint, annotation.StartPlace, annotation.EndPlace = nil, nil, nil
	annotation.Text, annotation.TextBefore, annotation.TextAfter = nil, nil, nil
	if !translatable(file.FileType) {
		return nil
	}
	book, err := reflowable.Open(ctx, file.Filepath, file.FileType, copyType)
	if err != nil {
		return err
	}
	r, err := book.FromCFIRange(cfi)
	if errors.Is(err, reflowable.ErrNotFound) {
		return ErrPlaceNotInFile
	}
	if err != nil {
		return errors.Wrap(ErrPlaceNotInFile, err.Error())
	}
	if annotation.Kind == models.AnnotationKindBookmark {
		r.End = r.Start
	}
	fingerprint := book.Fingerprint()
	annotation.LocatorFingerprint = &fingerprint
	start, end, err := storedRange(r)
	if err != nil {
		return err
	}
	annotation.StartPlace, annotation.EndPlace = start, end
	marked := r
	if annotation.Kind == models.AnnotationKindBookmark {
		marked.End = book.Advance(r.Start, snippetLength)
	}
	text, before, after := book.Passage(marked, contextLength)
	if annotation.Kind == models.AnnotationKindHighlight && strings.TrimSpace(text) == "" {
		return ErrNoText
	}
	if annotation.Kind == models.AnnotationKindBookmark {
		text, after = wholeWords(text, after)
	}
	annotation.Text, annotation.TextBefore, annotation.TextAfter = &text, &before, &after
	fraction := book.FractionOf(r.Start)
	annotation.Fraction = &fraction
	chapter, err := svc.textChapter(ctx, file.ID, book, r.Start)
	if err != nil {
		return err
	}
	annotation.Chapter = chapter
	return nil
}

// wholeWords cuts a Bookmark's text back to its last whole word where it
// would end inside one, moving the rest into the text after it, so the list
// never shows half a word and the two still read together as the book
// does, for Find. Writing without spaces between words, and a cut that
// would lose more than half the text, keep the text as it is.
func wholeWords(text, after string) (string, string) {
	cut := len(text)
	last, _ := utf8.DecodeLastRuneInString(text)
	next, _ := utf8.DecodeRuneInString(after)
	if inSpacedWord(last) && inSpacedWord(next) {
		if i := strings.LastIndexByte(text, ' '); i > 0 && utf8.RuneCountInString(text[:i]) > utf8.RuneCountInString(text)/2 {
			cut = i
		}
	}
	kept := strings.TrimRight(text[:cut], " ")
	return kept, text[len(kept):] + after
}

// inSpacedWord reports whether r is part of a word in writing that puts
// spaces between words.
func inSpacedWord(r rune) bool {
	if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
		return false
	}
	return !unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao,
		unicode.Khmer, unicode.Myanmar)
}

// RetrieveFor returns userID's Annotation id, or sql.ErrNoRows when userID
// has none by that id, whether or not another user does, or ErrDeleted
// when it was theirs and was deleted.
func (svc *Service) RetrieveFor(ctx context.Context, userID, id int) (*models.Annotation, error) {
	annotation := &models.Annotation{}
	err := svc.db.NewSelect().Model(annotation).
		Where("an.id = ? AND an.user_id = ?", id, userID).
		Where("an.seconds IS NULL").
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		deleted, err := svc.db.NewSelect().Model((*models.AnnotationDeletion)(nil)).
			Where("ad.annotation_id = ? AND ad.user_id = ?", id, userID).
			Exists(ctx)
		if err != nil {
			return nil, errors.WithStack(err)
		}
		if deleted {
			return nil, ErrDeleted
		}
		return nil, sql.ErrNoRows
	}
	return annotation, errors.WithStack(err)
}

// Apply edits annotation field by field: each field takes the edit only
// when the edit is the latest that field has seen, by the edit's own time,
// and ties break the same way everywhere, by the greater value (ADR 0042).
// A range edit replaces the text and context too. It returns the
// Annotation as stored after, and ErrDeleted when it was deleted meanwhile:
// a delete wins over any edit.
func (svc *Service) Apply(ctx context.Context, file *File, annotation *models.Annotation, edit Edit) (*models.Annotation, error) {
	editedAt := svc.at(edit.EditedAt)
	if edit.Color != nil && annotation.Kind != models.AnnotationKindHighlight {
		return nil, ErrBookmarkColor
	}
	// A new range is read from the File before the write, which holds the
	// database while it runs.
	var moved *models.Annotation
	if edit.CFI != nil && !models.IsPageBasedFileType(file.FileType) {
		moved = &models.Annotation{Kind: annotation.Kind}
		if err := svc.place(ctx, file, moved, *edit.CFI); err != nil {
			return nil, err
		}
	}
	var result *models.Annotation
	err := svc.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := lock(ctx, tx, annotation.UserID); err != nil {
			return err
		}
		current := &models.Annotation{}
		err := tx.NewSelect().Model(current).Where("an.id = ? AND an.user_id = ?", annotation.ID, annotation.UserID).Scan(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDeleted
		}
		if err != nil {
			return errors.WithStack(err)
		}
		var columns []string
		if edit.Note != nil {
			note := bookmarks.NormalizeNote(edit.Note)
			if wins(editedAt, current.NoteEditedAt, value(note), value(current.Note)) {
				current.Note, current.NoteEditedAt = note, editedAt
				columns = append(columns, "note", "note_edited_at")
			}
		}
		if edit.Color != nil && wins(editedAt, current.ColorEditedAt, *edit.Color, value(current.Color)) {
			current.Color, current.ColorEditedAt = edit.Color, editedAt
			columns = append(columns, "color", "color_edited_at")
		}
		if moved != nil && wins(editedAt, current.RangeEditedAt, *edit.CFI, value(current.Locator)) {
			current.Locator, current.LocatorCopy, current.LocatorFingerprint = moved.Locator, moved.LocatorCopy, moved.LocatorFingerprint
			current.StartPlace, current.EndPlace = moved.StartPlace, moved.EndPlace
			current.Text, current.TextBefore, current.TextAfter = moved.Text, moved.TextBefore, moved.TextAfter
			current.Fraction, current.RangeEditedAt = moved.Fraction, editedAt
			if moved.Chapter != nil || translatable(file.FileType) {
				current.Chapter = moved.Chapter
			}
			columns = append(columns, "locator", "locator_copy", "locator_fingerprint", "start_place", "end_place",
				"text", "text_before", "text_after", "chapter", "fraction", "range_edited_at")
		}
		result = current
		if len(columns) == 0 {
			return nil
		}
		current.UpdatedAt = svc.now()
		_, err = tx.NewUpdate().Model(current).Column(append(columns, "updated_at")...).WherePK().Exec(ctx)
		return errors.WithStack(err)
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// wins reports whether an edit made at editedAt, to candidate, takes over a
// field last edited at current, holding stored. The later edit wins; on a
// tie the greater value does, so every copy settles on the same one.
func wins(editedAt, current time.Time, candidate, stored string) bool {
	if editedAt.Equal(current) {
		return candidate > stored
	}
	return editedAt.After(current)
}

func value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Delete deletes annotation, keeping the record that it was deleted for
// good. A delete wins over every edit.
func (svc *Service) Delete(ctx context.Context, annotation *models.Annotation) error {
	return svc.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := lock(ctx, tx, annotation.UserID); err != nil {
			return err
		}
		return bookmarks.RecordDeletion(ctx, tx, annotation.ID, svc.now())
	})
}

// DeleteBySource deletes what source's record names in fileID for userID,
// as the source deleted it at deletedAt. A delete applies only to what was
// created before it or at the same moment, so a late delete can't take an Annotation the source
// made again since. A record the server hasn't seen is remembered as
// deleted, since its create can arrive after.
func (svc *Service) DeleteBySource(ctx context.Context, userID, fileID int, source Source, deletedAt time.Time) error {
	deletedAt = svc.at(deletedAt)
	return svc.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := lock(ctx, tx, userID); err != nil {
			return err
		}
		record := &models.AnnotationSource{}
		err := tx.NewSelect().Model(record).
			Where("ans.user_id = ? AND ans.source = ? AND IFNULL(ans.device_id, 0) = ? AND ans.file_id = ? AND ans.source_id = ?",
				userID, source.Name, deviceKey(source.DeviceID), fileID, source.ID).
			Scan(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			_, err := tx.NewInsert().Model(&models.AnnotationSource{
				UserID: userID, FileID: fileID, DeviceID: source.DeviceID, Source: source.Name, SourceID: source.ID,
				CreatedAt: deletedAt, DeletedAt: &deletedAt,
			}).Exec(ctx)
			return errors.WithStack(err)
		}
		if err != nil {
			return errors.WithStack(err)
		}
		if record.AnnotationID == nil {
			if record.DeletedAt == nil || deletedAt.After(*record.DeletedAt) {
				_, err := tx.NewUpdate().Model(record).Set("deleted_at = ?", deletedAt).WherePK().Exec(ctx)
				return errors.WithStack(err)
			}
			return nil
		}
		// Made at the moment of the delete, it goes, as it does when the
		// delete arrives first.
		if record.CreatedAt.After(deletedAt) {
			return nil
		}
		return bookmarks.RecordDeletion(ctx, tx, *record.AnnotationID, deletedAt)
	})
}

// FindBySource returns the Annotation source's record names in fileID for
// userID, or nil when it names none: never sent, or deleted.
func (svc *Service) FindBySource(ctx context.Context, userID, fileID int, source Source) (*models.Annotation, error) {
	annotation := &models.Annotation{}
	err := svc.db.NewSelect().Model(annotation).
		Join("JOIN annotation_sources AS ans ON ans.annotation_id = an.id").
		Where("ans.user_id = ? AND ans.source = ? AND IFNULL(ans.device_id, 0) = ? AND ans.file_id = ? AND ans.source_id = ?",
			userID, source.Name, deviceKey(source.DeviceID), fileID, source.ID).
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return annotation, errors.WithStack(err)
}

// SourceFields returns the fields source kept with its record of
// annotationID, as it sent them, or nil. Only that source is given them.
func (svc *Service) SourceFields(ctx context.Context, userID, annotationID int, source Source) (*string, error) {
	var fields []*string
	err := svc.db.NewSelect().Model((*models.AnnotationSource)(nil)).Column("ans.fields").
		Where("ans.user_id = ? AND ans.annotation_id = ? AND ans.source = ? AND IFNULL(ans.device_id, 0) = ?",
			userID, annotationID, source.Name, deviceKey(source.DeviceID)).
		Scan(ctx, &fields)
	if err != nil || len(fields) == 0 {
		return nil, errors.WithStack(err)
	}
	return fields[0], nil
}

// List returns userID's Annotations in fileID in the order they come.
func (svc *Service) List(ctx context.Context, userID, fileID int) ([]*models.Annotation, error) {
	list := []*models.Annotation{}
	err := svc.db.NewSelect().Model(&list).
		Where("an.user_id = ? AND an.file_id = ?", userID, fileID).
		Order("an.fraction ASC", "an.page ASC", "an.seconds ASC", "an.created_at ASC", "an.id ASC").
		Scan(ctx)
	return list, errors.WithStack(err)
}

// ListForBook returns userID's Annotations in each of bookID's Files, by
// File, audiobook Bookmarks included, each placed as the File's reader
// would place it.
func (svc *Service) ListForBook(ctx context.Context, userID, bookID int) ([]*BookFileAnnotations, error) {
	var files []*File
	err := svc.db.NewSelect().Model((*models.File)(nil)).
		Column("f.id", "f.library_id", "f.book_id", "f.file_type", "f.filepath", "f.page_count").
		Where("f.book_id = ?", bookID).
		Where("EXISTS (SELECT 1 FROM annotations a WHERE a.file_id = f.id AND a.user_id = ?)", userID).
		Order("f.id ASC").
		Scan(ctx, &files)
	if err != nil {
		return nil, errors.WithStack(err)
	}
	out := make([]*BookFileAnnotations, 0, len(files))
	for _, f := range files {
		list, err := svc.List(ctx, userID, f.ID)
		if err != nil {
			return nil, err
		}
		annotations, err := svc.Respond(ctx, f, list)
		if err != nil {
			return nil, err
		}
		out = append(out, &BookFileAnnotations{FileID: f.ID, FileType: f.FileType, Annotations: annotations})
	}
	return out, nil
}
