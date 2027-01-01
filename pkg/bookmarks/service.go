package bookmarks

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// Service reads and writes users' Bookmarks. Every method is scoped to one
// user, so no user reaches another's.
type Service struct {
	db *bun.DB
}

func NewService(db *bun.DB) *Service {
	return &Service{db: db}
}

// FileTarget is what a handler needs to know about a File before touching
// its Bookmarks.
type FileTarget struct {
	LibraryID int
	FileType  string
}

// RetrieveFileTarget returns the library and type of fileID, or
// sql.ErrNoRows when there is no such File.
func (svc *Service) RetrieveFileTarget(ctx context.Context, fileID int) (FileTarget, error) {
	var target FileTarget
	err := svc.db.NewSelect().
		Model((*models.File)(nil)).
		Column("f.library_id", "f.file_type").
		Where("f.id = ?", fileID).
		Scan(ctx, &target.LibraryID, &target.FileType)
	if errors.Is(err, sql.ErrNoRows) {
		return FileTarget{}, err
	}
	return target, errors.WithStack(err)
}

// List returns userID's Bookmarks in fileID in time order.
func (svc *Service) List(ctx context.Context, userID, fileID int) ([]*models.Bookmark, error) {
	bookmarks := []*models.Bookmark{}
	err := svc.db.NewSelect().
		Model(&bookmarks).
		Where("bm.user_id = ?", userID).
		Where("bm.file_id = ?", fileID).
		Where("bm.seconds IS NOT NULL").
		Order("bm.seconds ASC", "bm.id ASC").
		Scan(ctx)
	return bookmarks, errors.WithStack(err)
}

// Create adds a Bookmark for userID at seconds into fileID, made now in the
// web player.
func (svc *Service) Create(ctx context.Context, userID, fileID int, seconds float64, note *string) (*models.Bookmark, error) {
	return svc.CreateIn(ctx, svc.db, models.AnnotationSourceWeb, userID, fileID, seconds, note, time.Now())
}

// CreateIn adds a Bookmark through db, such as a transaction, made in source
// at madeAt, which can be earlier than now for one made offline.
func (svc *Service) CreateIn(ctx context.Context, db bun.IDB, source string, userID, fileID int, seconds float64, note *string,
	madeAt time.Time) (*models.Bookmark, error) {
	bookmark := &models.Bookmark{
		CreatedAt:     madeAt,
		UpdatedAt:     madeAt,
		UserID:        userID,
		FileID:        fileID,
		Kind:          models.AnnotationKindBookmark,
		Source:        source,
		Seconds:       seconds,
		Note:          NormalizeNote(note),
		NoteEditedAt:  madeAt,
		ColorEditedAt: madeAt,
		RangeEditedAt: madeAt,
	}
	_, err := db.NewInsert().Model(bookmark).Exec(ctx)
	return bookmark, errors.WithStack(err)
}

// Retrieve returns userID's Bookmark id, or sql.ErrNoRows when userID has no
// such Bookmark, whether or not another user does.
func (svc *Service) Retrieve(ctx context.Context, userID, id int) (*models.Bookmark, error) {
	return svc.RetrieveIn(ctx, svc.db, userID, id)
}

// RetrieveIn is Retrieve through db, such as a transaction.
func (svc *Service) RetrieveIn(ctx context.Context, db bun.IDB, userID, id int) (*models.Bookmark, error) {
	bookmark := &models.Bookmark{}
	err := db.NewSelect().
		Model(bookmark).
		Where("bm.id = ?", id).
		Where("bm.user_id = ?", userID).
		Where("bm.seconds IS NOT NULL").
		Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	return bookmark, errors.WithStack(err)
}

// UpdateNote replaces bookmark's note. A nil or blank note clears it.
func (svc *Service) UpdateNote(ctx context.Context, bookmark *models.Bookmark, note *string) error {
	return svc.UpdateNoteIn(ctx, svc.db, bookmark, note, time.Now())
}

// UpdateNoteIn replaces bookmark's note through db, such as a transaction,
// as changed at changedAt.
func (svc *Service) UpdateNoteIn(ctx context.Context, db bun.IDB, bookmark *models.Bookmark, note *string, changedAt time.Time) error {
	bookmark.Note = NormalizeNote(note)
	bookmark.UpdatedAt = changedAt
	bookmark.NoteEditedAt = changedAt
	_, err := db.NewUpdate().
		Model(bookmark).
		Column("note", "updated_at", "note_edited_at").
		WherePK().
		Exec(ctx)
	return errors.WithStack(err)
}

// Delete removes bookmark.
func (svc *Service) Delete(ctx context.Context, bookmark *models.Bookmark) error {
	return errors.WithStack(svc.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		return svc.DeleteIn(ctx, tx, bookmark)
	}))
}

// DeleteIn removes bookmark through db, such as a transaction, leaving the
// record of its delete every Annotation leaves.
func (svc *Service) DeleteIn(ctx context.Context, db bun.IDB, bookmark *models.Bookmark) error {
	return errors.WithStack(RecordDeletion(ctx, db, bookmark.ID, time.Now()))
}

// RecordDeletion deletes the Annotation id, keeping the record that it was
// deleted at deletedAt for good (ADR 0042), and marks each source's id for
// it deleted then too. It's in this package, which pkg/annotations uses,
// so every path that deletes one keeps the record.
func RecordDeletion(ctx context.Context, db bun.IDB, id int, deletedAt time.Time) error {
	// Taken from the row itself, so a delete that finds it gone already,
	// as a second of two at once does, records nothing.
	_, err := db.NewRaw(`INSERT INTO annotation_deletions (annotation_id, user_id, file_id, deleted_at)
		SELECT id, user_id, file_id, ? FROM annotations WHERE id = ?
		ON CONFLICT (annotation_id) DO NOTHING`, deletedAt, id).Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	_, err = db.NewUpdate().Model((*models.AnnotationSource)(nil)).
		Set("deleted_at = ?", deletedAt).
		Set("annotation_id = NULL").
		Where("annotation_id = ?", id).
		Exec(ctx)
	if err != nil {
		return errors.WithStack(err)
	}
	_, err = db.NewDelete().Model((*models.Annotation)(nil)).Where("id = ?", id).Exec(ctx)
	return errors.WithStack(err)
}

// NormalizeNote is a note as stored: trimmed, and none when blank.
func NormalizeNote(note *string) *string {
	if note == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*note)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}
