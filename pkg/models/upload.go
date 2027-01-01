package models

import (
	"encoding/json"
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
// checked, ready to be added, being converted again for another Library,
// unable to be added (see Problem), taken out by the user, or added to a
// Library.
const (
	//tygo:emit export type UploadFileStatus = typeof UploadFileStatusWaiting | typeof UploadFileStatusChecking | typeof UploadFileStatusReady | typeof UploadFileStatusConverting | typeof UploadFileStatusProblem | typeof UploadFileStatusRemoved | typeof UploadFileStatusAdded;
	UploadFileStatusWaiting    = "waiting"
	UploadFileStatusChecking   = "checking"
	UploadFileStatusReady      = "ready"
	UploadFileStatusConverting = "converting"
	UploadFileStatusProblem    = "problem"
	UploadFileStatusRemoved    = "removed"
	UploadFileStatusAdded      = "added"
)

// Why an uploaded file can't be added.
const (
	//tygo:emit export type UploadFileProblem = typeof UploadFileProblemDRM | typeof UploadFileProblemDamaged | typeof UploadFileProblemUnsupported;
	UploadFileProblemDRM         = "drm"
	UploadFileProblemDamaged     = "damaged"
	UploadFileProblemUnsupported = "unsupported"
)

// Answers to whether an Upload's Book is one already in a library: add its
// files to that Book, or make a new Book.
const (
	//tygo:emit export type UploadBookAnswer = typeof UploadBookAnswerExisting | typeof UploadBookAnswerNew;
	UploadBookAnswerExisting = "existing"
	UploadBookAnswerNew      = "new"
)

// Answers to whether an exact copy of a file already in a library, or
// chosen twice, is added.
const (
	//tygo:emit export type UploadCopyAnswer = typeof UploadCopyAnswerLeaveOut | typeof UploadCopyAnswerAdd;
	UploadCopyAnswerLeaveOut = "leave_out"
	UploadCopyAnswerAdd      = "add"
)

// Answers to whether an Upload's audiobook joins an audiobook File of the
// same File Type and narrators in its Book: as Tracks of that File, or as a
// separate recording beside it. Making a new Book instead is the Book's
// answer, UploadBookAnswerNew.
const (
	//tygo:emit export type UploadAudiobookAnswer = typeof UploadAudiobookAnswerTracks | typeof UploadAudiobookAnswerSeparate;
	UploadAudiobookAnswerTracks   = "tracks"
	UploadAudiobookAnswerSeparate = "separate"
)

// How an Upload's Books get their metadata once they're added: Identify,
// where the user goes through the matches, or Automatic, which applies the
// result a Scan would pick.
const (
	//tygo:emit export type UploadMetadataMode = typeof UploadMetadataIdentify | typeof UploadMetadataAutomatic;
	UploadMetadataIdentify  = "identify"
	UploadMetadataAutomatic = "automatic"
)

// What happened to the metadata of a File an Upload added: waiting its turn
// to be filled in automatically or being filled in, filled in from a
// plugin's result, left as it came because no result passed or was found
// or a plugin failed, or as the user settled it in Identify: a match taken
// and applied, or skipped.
const (
	//tygo:emit export type UploadMetadataState = typeof UploadMetadataStateWaiting | typeof UploadMetadataStateFilling | typeof UploadMetadataStateFilled | typeof UploadMetadataStateNoMatch | typeof UploadMetadataStateFailed | typeof UploadMetadataStateAccepted | typeof UploadMetadataStateSkipped;
	UploadMetadataStateWaiting  = "waiting"
	UploadMetadataStateFilling  = "filling"
	UploadMetadataStateFilled   = "filled"
	UploadMetadataStateNoMatch  = "no_match"
	UploadMetadataStateFailed   = "failed"
	UploadMetadataStateAccepted = "accepted"
	UploadMetadataStateSkipped  = "skipped"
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
	// AddedLast is whether the user's last change was an Add. The Upload is
	// complete once that Add leaves it nothing to do, so taking out what's
	// left never completes it.
	AddedLast bool `bun:",notnull" json:"-"`
	// LibraryID and LibraryPathID are where new Books start.
	LibraryID     *int `json:"library_id" tstype:"number | null,required"`
	LibraryPathID *int `json:"library_path_id" tstype:"number | null,required"`
	// BookID is the Book "Add files" was chosen on, which every file joins.
	BookID *int `json:"book_id" tstype:"number | null,required"`
	// Metadata is the user's last choice of how Books get their metadata,
	// which new Books, and the user's next Upload, start on.
	Metadata string `bun:",nullzero,notnull,default:'identify'" json:"metadata" tstype:"UploadMetadataMode"`
	// Reviewing is whether the user is going through the matches, the step
	// after arranging the Upload and before adding its Books.
	Reviewing bool `bun:",notnull" json:"reviewing"`
	// MatchesSkipped is whether the user skipped every match, so each File
	// keeps its own metadata. Each match keeps its own choice for when they
	// take the matches again.
	MatchesSkipped bool `bun:",notnull" json:"matches_skipped"`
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
	// TargetBookID is the Book in a library its files join, null for a new
	// Book.
	TargetBookID *int `json:"target_book_id" tstype:"number | null,required"`
	// MatchBookID is the Book in a library Shisho found this one to be,
	// which it asks about, and Answer is the user's.
	MatchBookID *int    `json:"match_book_id" tstype:"number | null,required"`
	Answer      *string `json:"answer" tstype:"UploadBookAnswer | null,required"`
	// Metadata is how its Files get their metadata once it's added, unless
	// a File has its own.
	Metadata string `bun:",nullzero,notnull,default:'identify'" json:"metadata" tstype:"UploadMetadataMode"`
	// DetailsFileID is the file whose match the user chose to set the
	// Book's details, an audiobook's first Track for it, or the one that
	// set them when files were moved into the Book. Null leaves it to
	// Shisho, which picks the file the Book's cover would come from.
	DetailsFileID *int `json:"details_file_id" tstype:"number | null,required"`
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
	// Supplement marks a file its Book keeps beside its main files.
	Supplement bool `bun:",notnull" json:"supplement"`
	// CopyOfFileID is the library's File this is an exact copy of, and
	// CopyOfUploadFileID the earlier file of the Upload it is. CopyAnswer
	// is the user's answer, set for them on a file chosen twice.
	CopyOfFileID       *int    `json:"copy_of_file_id" tstype:"number | null,required"`
	CopyOfUploadFileID *int    `json:"copy_of_upload_file_id" tstype:"number | null,required"`
	CopyAnswer         *string `json:"copy_answer" tstype:"UploadCopyAnswer | null,required"`
	// CopyOfFileIDs are all the library Files it's an exact copy of, or of
	// one of whose Tracks, CopyOfFileID first.
	CopyOfFileIDs []int `bun:"copy_of_file_ids,type:json,notnull" json:"-"`
	// Convertible marks a file only an input converter makes a Book's
	// file of. What its Book's Library's converters made is held under
	// ConvertedStorageID; ConvertedWith names those converters in order, so
	// a Library with the same ones doesn't convert it again.
	Convertible        bool    `bun:",notnull" json:"convertible"`
	ConvertedStorageID *string `json:"-"`
	ConvertedFileType  *string `json:"converted_file_type" tstype:"string | null,required"`
	ConvertedSize      *int64  `json:"converted_size" tstype:"number | null,required"`
	ConvertedWith      *string `json:"-"`
	// OriginalPlacedPath is where a converted file's original was put
	// beside its copy while its Book was added, and OriginalFileID the
	// File it became.
	OriginalPlacedPath *string `json:"-"`
	OriginalFileID     *int    `json:"-"`

	// UploadAudiobookID is the audiobook an audio file is a Track of, and
	// TrackPosition its place there once the user set the order.
	UploadAudiobookID *int `json:"upload_audiobook_id" tstype:"number | null,required"`
	TrackPosition     *int `json:"-"`
	// What an audio file's tags say: its album, its narrators (else those
	// its name gives in braces), its disc and track numbers, its length,
	// and its own title.
	Album           *string    `json:"-"`
	Narrators       StringList `bun:",notnull" json:"-"`
	DiscNumber      *int       `json:"disc_number" tstype:"number | null,required"`
	TrackNumber     *int       `json:"track_number" tstype:"number | null,required"`
	DurationSeconds *float64   `json:"duration_seconds" tstype:"number | null,required"`
	TrackTitle      *string    `json:"track_title" tstype:"string | null,required"`
	// TrackID is the Track an added audio file became.
	TrackID *int `json:"track_id" tstype:"number | null,required"`
	// Metadata is the file's own choice of how it gets its metadata, null
	// when it follows its Book's. An audiobook's Tracks share one.
	Metadata *string `json:"metadata" tstype:"UploadMetadataMode | null,required"`
}

// UploadAudiobook is an audiobook File an Upload proposes, made of the
// files whose UploadAudiobookID it is, as its Tracks.
type UploadAudiobook struct {
	bun.BaseModel `bun:"table:upload_audiobooks,alias:ua" tstype:"-"`

	ID        int       `bun:",pk,nullzero" json:"id"`
	CreatedAt time.Time `json:"-"`
	UpdatedAt time.Time `json:"-"`
	UploadID  int       `bun:",nullzero" json:"-"`
	// Pinned marks one the user split, combined, or reordered: Shisho never
	// regroups it, and its Tracks play in their TrackPosition order.
	Pinned bool `bun:",notnull" json:"pinned"`
	// OrderConfirmed is the user's answer when Shisho asked them to check
	// the order of its Tracks.
	OrderConfirmed bool `bun:",notnull" json:"order_confirmed"`
	// Answer says what it does when its Book has an audiobook File of the
	// same File Type and narrators, JoinFileID. TrackOrder is where its
	// Tracks go among that File's, as "track:<id>" for the File's own and
	// "file:<id>" for an upload file.
	Answer     *string    `json:"answer" tstype:"UploadAudiobookAnswer | null,required"`
	JoinFileID *int       `json:"join_file_id" tstype:"number | null,required"`
	TrackOrder StringList `bun:",notnull" json:"-"`
	// JoinGrouping is the Grouping of the File its Tracks joined, as the
	// join found it, which taking them back restores.
	JoinGrouping *string `json:"-"`
}

// Upload match statuses: being searched for, searched, or the search
// failed.
const (
	//tygo:emit export type UploadMatchStatus = typeof UploadMatchStatusSearching | typeof UploadMatchStatusFound | typeof UploadMatchStatusFailed;
	UploadMatchStatusSearching = "searching"
	UploadMatchStatusFound     = "found"
	UploadMatchStatusFailed    = "failed"
)

// UploadMatch is a File of a Book waiting to be added that the user goes
// through Identify for, by the upload file it's made of: an audiobook's
// first Track in play order. It holds what was searched for in which
// Library and found, and what the user chose, which is applied once the
// Book is added (ADR 0040). The JSON columns hold the plugins' and the
// browser's own shapes, which the uploads package reads.
type UploadMatch struct {
	bun.BaseModel `bun:"table:upload_matches,alias:uma" tstype:"-"`

	ID           int       `bun:",pk,nullzero" json:"id"`
	CreatedAt    time.Time `bun:",nullzero,notnull,default:current_timestamp" json:"-"`
	UpdatedAt    time.Time `bun:",nullzero,notnull,default:current_timestamp" json:"updated_at"`
	UploadID     int       `bun:",nullzero" json:"-"`
	UploadFileID int       `bun:",nullzero" json:"upload_file_id"`
	LibraryID    int       `bun:",nullzero" json:"library_id"`
	// SetsBook, Joins and TargetBookID are what the choice was made for:
	// whether the File sets its Book's fields, and which Book in a library
	// the Book joins, if any.
	SetsBook     bool            `bun:",notnull" json:"sets_book"`
	Joins        bool            `bun:",notnull" json:"joins"`
	TargetBookID *int            `json:"-"`
	Query        string          `bun:",notnull" json:"-"`
	Author       *string         `json:"-"`
	Identifiers  json.RawMessage `bun:",notnull,type:json" json:"-"`
	Status       string          `bun:",nullzero" json:"status" tstype:"UploadMatchStatus"`
	Results      json.RawMessage `bun:",nullzero,type:json" json:"-"`
	Error        *string         `json:"error" tstype:"string | null,required"`
	Picked       json.RawMessage `bun:",nullzero,type:json" json:"-"`
	Draft        json.RawMessage `bun:",nullzero,type:json" json:"-"`
	Reviewed     bool            `bun:",notnull" json:"reviewed"`
	Skipped      bool            `bun:",notnull" json:"skipped"`
	// Payload is the match as the user took it, applied once the Book is
	// added. Each JSON column here is nullzero, so one left unset is NULL
	// rather than the JSON null it would read back as a value.
	Payload json.RawMessage `bun:",nullzero,type:json" json:"-"`
}

// UploadMetadata is a File an Upload added, and how it gets its metadata:
// listed for the user to identify, or filled in automatically in its turn.
type UploadMetadata struct {
	bun.BaseModel `bun:"table:upload_metadata,alias:um" tstype:"-"`

	ID           int       `bun:",pk,nullzero" json:"id"`
	CreatedAt    time.Time `json:"-"`
	UpdatedAt    time.Time `json:"-"`
	UploadID     int       `bun:",nullzero" json:"-"`
	UploadBookID int       `bun:",nullzero" json:"upload_book_id"`
	FileID       int       `bun:",nullzero" json:"file_id"`
	// Position is its turn within its Book: Files to identify first, then
	// in the order the review listed them.
	Position int    `bun:",notnull" json:"position"`
	Mode     string `bun:",nullzero" json:"mode" tstype:"UploadMetadataMode"`
	State    string `bun:",nullzero" json:"state" tstype:"UploadMetadataState"`
	// SetsBook marks the first File of a new Book, which can set the Book's
	// fields. The others change only their own by default.
	SetsBook bool `bun:",notnull" json:"sets_book"`
	// The plugin whose result filled it in automatically, with its score,
	// or why no result could.
	PluginScope *string  `json:"plugin_scope" tstype:"string | null,required"`
	PluginID    *string  `json:"plugin_id" tstype:"string | null,required"`
	PluginName  *string  `json:"plugin_name" tstype:"string | null,required"`
	Confidence  *float64 `json:"confidence" tstype:"number | null,required"`
	Error       *string  `json:"error" tstype:"string | null,required"`
}

// UploadMetadataSettled reports whether a File's metadata needs nothing more
// from the user or Shisho.
func UploadMetadataSettled(state string) bool {
	switch state {
	case UploadMetadataStateWaiting, UploadMetadataStateFilling:
		return false
	}
	return true
}
