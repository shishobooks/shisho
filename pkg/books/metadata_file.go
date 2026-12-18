package books

import (
	"context"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/uptrace/bun"
)

// recordMetadataFile records fileID as the File whose embedded metadata
// supplies bookID's details (books.metadata_file_id), when it is a main File
// of the Book. With replacing, it does so only when the File recorded now is
// one of them.
//
// Triggers on files (migration 20261218040241) keep the record current
// otherwise: the first main File to arrive in a Book takes the role and
// keeps it, and when it leaves, is deleted, or becomes a supplement, the
// oldest main File left takes over. A write where some other File should
// take the role records it here: a Combine, a new Book named after one of
// the Files moved into it, and a disc folder's File joining its parent's
// Book after the parent's audiobook File merged into it.
func recordMetadataFile(ctx context.Context, tx bun.Tx, bookID, fileID int, replacing ...int) error {
	q := tx.NewUpdate().Model((*models.Book)(nil)).
		Set("metadata_file_id = ?", fileID).
		Where("b.id = ?", bookID).
		Where("EXISTS (SELECT 1 FROM files AS f WHERE f.id = ? AND f.book_id = b.id AND f.file_role = ?)", fileID, models.FileRoleMain)
	if len(replacing) > 0 {
		q = q.Where("b.metadata_file_id IN (?)", bun.List(replacing))
	}
	_, err := q.Exec(ctx)
	return errors.Wrap(err, "failed to record the File that supplies the book's details")
}
