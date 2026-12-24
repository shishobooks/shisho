package models

import (
	"time"

	"github.com/uptrace/bun"
)

// Upload statuses. An open Upload is one the user is still working on; a
// finished one is the record of what it added. An Upload that's discarded,
// or finished having added nothing, is deleted.
const (
	UploadStatusOpen     = "open"
	UploadStatusFinished = "finished"
)

// Upload Book statuses: in the review, waiting its turn to be added, being
// added, in a Library, or taken out of the Upload by the user.
const (
	//tygo:emit export type UploadBookStatus = typeof UploadBookStatusReview | typeof UploadBookStatusQueued | typeof UploadBookStatusAdding | typeof UploadBookStatusAdded | typeof UploadBookStatusRemoved;
	UploadBookStatusReview  = "review"
	UploadBookStatusQueued  = "queued"
	UploadBookStatusAdding  = "adding"
	UploadBookStatusAdded   = "added"
	UploadBookStatusRemoved = "removed"
)

// Upload file statuses: listed and still arriving, arrived and being
// checked, ready to be added, unable to be added (see Problem), taken out by
// the user, or added to a Library.
const (
	//tygo:emit export type UploadFileStatus = typeof UploadFileStatusWaiting | typeof UploadFileStatusChecking | typeof UploadFileStatusReady | typeof UploadFileStatusProblem | typeof UploadFileStatusRemoved | typeof UploadFileStatusAdded;
	UploadFileStatusWaiting  = "waiting"
	UploadFileStatusChecking = "checking"
	UploadFileStatusReady    = "ready"
	UploadFileStatusProblem  = "problem"
	UploadFileStatusRemoved  = "removed"
	UploadFileStatusAdded    = "added"
)

// Why an uploaded file can't be added.
const (
	//tygo:emit export type UploadFileProblem = typeof UploadFileProblemDRM | typeof UploadFileProblemDamaged | typeof UploadFileProblemUnsupported | typeof UploadFileProblemAudio;
	UploadFileProblemDRM         = "drm"
	UploadFileProblemDamaged     = "damaged"
	UploadFileProblemUnsupported = "unsupported"
	// UploadFileProblemAudio is an audio file, which can't be uploaded yet.
	UploadFileProblemAudio = "audio"
)

// Upload is one user's batch of files sent from their browser (ADR 0040).
// See "Upload" in CONTEXT.md. A user has at most one open.
type Upload struct {
	bun.BaseModel `bun:"table:uploads,alias:u" tstype:"-"`

	ID        int       `bun:",pk,nullzero" json:"id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	UserID    int       `bun:",nullzero" json:"-"`
	Status    string    `bun:",nullzero" json:"-"`
	// Revision counts the user's changes, so a change made against an
	// outdated copy is refused.
	Revision int `bun:",notnull" json:"revision"`
	// ActiveAt is the last transfer or change. An Upload idle for 7 days
	// ends by itself.
	ActiveAt   time.Time  `json:"-"`
	FinishedAt *time.Time `json:"finished_at" tstype:"string | null,required"`
	// LibraryID and LibraryPathID are where new Books start.
	LibraryID     *int `json:"library_id" tstype:"number | null,required"`
	LibraryPathID *int `json:"library_path_id" tstype:"number | null,required"`
}

// UploadBook is a Book an Upload proposes, and where it goes.
type UploadBook struct {
	bun.BaseModel `bun:"table:upload_books,alias:ub" tstype:"-"`

	ID            int        `bun:",pk,nullzero" json:"id"`
	CreatedAt     time.Time  `json:"-"`
	UpdatedAt     time.Time  `json:"-"`
	UploadID      int        `bun:",nullzero" json:"-"`
	Title         string     `bun:",notnull" json:"title"`
	Authors       StringList `bun:",notnull" json:"authors" tstype:"string[]"`
	Status        string     `bun:",nullzero" json:"status" tstype:"UploadBookStatus"`
	LibraryID     *int       `json:"library_id" tstype:"number | null,required"`
	LibraryPathID *int       `json:"library_path_id" tstype:"number | null,required"`
	// Error is why the Book couldn't be added the last time it was tried.
	Error *string `json:"error" tstype:"string | null,required"`
	// Folder is the folder made for the Book while it's added.
	Folder *string `json:"-"`
	BookID *int    `json:"book_id" tstype:"number | null,required"`
}

// UploadFile is one file of an Upload: while the Upload is open, a file
// held in upload_dir under StorageID; once it's finished, the record of a
// file that was added.
type UploadFile struct {
	bun.BaseModel `bun:"table:upload_files,alias:uf" tstype:"-"`

	ID           int       `bun:",pk,nullzero" json:"id"`
	CreatedAt    time.Time `json:"-"`
	UpdatedAt    time.Time `json:"-"`
	UploadID     int       `bun:",nullzero" json:"-"`
	UploadBookID *int      `json:"upload_book_id" tstype:"number | null,required"`
	Position     int       `bun:",nullzero" json:"position"`
	StorageID    string    `bun:",nullzero" json:"storage_id"`
	// Name and Folder are what the browser said: the file's name and the
	// folder path it was chosen in.
	Name       string     `bun:",nullzero" json:"name"`
	Folder     string     `bun:",notnull" json:"folder"`
	Size       int64      `bun:",notnull" json:"size"`
	ModifiedAt *time.Time `json:"modified_at" tstype:"string | null,required"`
	Status     string     `bun:",nullzero" json:"status" tstype:"UploadFileStatus"`
	Problem    *string    `json:"problem" tstype:"UploadFileProblem | null,required"`
	FileType   *string    `json:"file_type" tstype:"string | null,required"`
	// Title, Authors, and Identifiers are what the file's metadata says.
	Title       *string    `json:"title" tstype:"string | null,required"`
	Authors     StringList `bun:",notnull" json:"-"`
	Identifiers StringList `bun:",notnull" json:"-"`
	Sha256      *string    `json:"-"`
	PlacedPath  *string    `json:"-"`
	FileID      *int       `json:"file_id" tstype:"number | null,required"`
}
