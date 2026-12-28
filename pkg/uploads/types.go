package uploads

import (
	"time"

	"github.com/shishobooks/shisho/pkg/models"
)

// CreateUploadPayload lists the files the browser is about to send, so the
// page can show every one before it arrives. Names and folders are only
// information: files are held under Shisho's own ids.
type CreateUploadPayload struct {
	// LibraryID is the library the user came from, where new Books start.
	LibraryID *int `json:"library_id,omitempty" tstype:"number"`
	// BookID is the Book "Add files" was chosen on: every file goes to it,
	// and files Shisho can't open become its supplements.
	BookID *int               `json:"book_id,omitempty" tstype:"number"`
	Files  []CreateUploadFile `json:"files" validate:"required,min=1,max=10000,dive"`
}

// CreateUploadFile is one file the browser will send.
type CreateUploadFile struct {
	Name string `json:"name" validate:"required,max=1024"`
	// Folder is the folder path the file was chosen in, "" for a file
	// chosen on its own.
	Folder string `json:"folder,omitempty" validate:"max=4096"`
	// Size is capped at 1 TiB, far past any book, so sums of sizes can't
	// overflow.
	Size       int64      `json:"size" validate:"min=0,max=1099511627776"`
	ModifiedAt *time.Time `json:"modified_at,omitempty" tstype:"string"`
}

// ChangePayload is every change to an open Upload: the Upload and the
// revision of it the change was made against, so a change made against an
// outdated copy, or one of an Upload that has since ended, is refused.
type ChangePayload struct {
	UploadID int `json:"upload_id" validate:"required,min=1"`
	Revision int `json:"revision" validate:"min=0"`
}

// SetDestinationPayload sends one Book, or every Book in the review, to a
// Library path.
type SetDestinationPayload struct {
	ChangePayload `tstype:",extends"`
	LibraryID     int `json:"library_id" validate:"required,min=1"`
	LibraryPathID int `json:"library_path_id" validate:"required,min=1"`
}

// AnswerPayload answers whether a Book is the one Shisho found in a
// library.
type AnswerPayload struct {
	ChangePayload `tstype:",extends"`
	Answer        string `json:"answer" validate:"required,oneof=existing new" tstype:"UploadBookAnswer"`
	// MatchBookID is the Book in a library the question was about, so an
	// answer to a question Shisho has asked differently since isn't saved.
	MatchBookID int `json:"match_book_id" validate:"required,min=1"`
	// BookID is another Book in a library the user chose to add the files
	// to instead, with the answer "existing".
	BookID *int `json:"book_id,omitempty" validate:"omitempty,min=1" tstype:"number"`
}

// CopyAnswerPayload answers whether an exact copy is added.
type CopyAnswerPayload struct {
	ChangePayload `tstype:",extends"`
	Answer        string `json:"answer" validate:"required,oneof=leave_out add" tstype:"UploadCopyAnswer"`
}

// MovePayload moves a file to another Book: one of the Upload's
// (UploadBookID), one in a library (BookID), or a new Book of its own
// (Separate). A file Shisho can't open goes as a supplement.
type MovePayload struct {
	ChangePayload `tstype:",extends"`
	UploadBookID  *int `json:"upload_book_id,omitempty" tstype:"number"`
	BookID        *int `json:"book_id,omitempty" tstype:"number"`
	Separate      bool `json:"separate,omitempty"`
}

// CombineAudiobooksPayload names the audiobooks whose Tracks join one, of
// the same Book and File Type.
type CombineAudiobooksPayload struct {
	ChangePayload `tstype:",extends"`
	AudiobookIDs  []int `json:"audiobook_ids" validate:"required,min=1,max=10000"`
}

// TrackOrderPayload is every Track of an audiobook, by file id, in the
// order they play.
type TrackOrderPayload struct {
	ChangePayload `tstype:",extends"`
	FileIDs       []int `json:"file_ids" validate:"required,min=1,max=10000"`
}

// UploadAudiobookAnswerNew answers that an audiobook, and the files of its
// Book, make a new Book rather than join the library Book Shisho found.
const (
	//tygo:emit export type AudiobookAnswer = UploadAudiobookAnswer | typeof UploadAudiobookAnswerNew;
	UploadAudiobookAnswerNew = "new"
)

// AudiobookAnswerPayload answers whether an audiobook's Tracks join the
// library audiobook File Shisho found.
type AudiobookAnswerPayload struct {
	ChangePayload `tstype:",extends"`
	Answer        string `json:"answer" validate:"required,oneof=tracks separate new" tstype:"AudiobookAnswer"`
	// JoinFileID is the library File the question was about, so an answer
	// to a question Shisho has asked differently since isn't saved.
	JoinFileID int `json:"join_file_id" validate:"required,min=1"`
	// Order places the audiobook's Tracks among the File's, with the answer
	// "tracks". The File's own keep their order. Left out, they go where
	// Shisho proposes.
	Order []UploadTrackSlot `json:"order,omitempty" validate:"max=20000,dive"`
}

// UploadTrackSlot is one place in the order of an audiobook joining a
// library File: one of the File's Tracks, or one of the Upload's files.
type UploadTrackSlot struct {
	TrackID *int `json:"track_id" validate:"omitempty,min=1" tstype:"number | null,required"`
	FileID  *int `json:"file_id" validate:"omitempty,min=1" tstype:"number | null,required"`
}

// RolePayload makes a file a supplement of its Book, or a main file.
type RolePayload struct {
	ChangePayload `tstype:",extends"`
	Supplement    bool `json:"supplement"`
}

// What Shisho asks about a Book: whether it's the Book it found in the
// Library the Book is going to, or in another the user can access.
const (
	//tygo:emit export type UploadBookQuestion = typeof QuestionInLibrary | typeof QuestionOtherLibrary;
	QuestionInLibrary    = "in_library"
	QuestionOtherLibrary = "other_library"
)

// UploadResponse is an Upload with its Books and files.
type UploadResponse struct {
	models.Upload `tstype:",extends"`
	Books         []UploadBookResponse `json:"books"`
	Files         []UploadFileResponse `json:"files"`
	// Audiobooks are the audiobook Files its Books would have, each made
	// of several of its files as Tracks.
	Audiobooks []UploadAudiobookResponse `json:"audiobooks"`
	// LibraryBooks are the Books in libraries that the Upload's questions
	// are about and its files are going to.
	LibraryBooks []UploadLibraryBook `json:"library_books"`
	// Matches are the Files its Books made once added, listed for
	// Identify or to be filled in automatically, and what happened to each.
	Matches []UploadMetadataResponse `json:"matches"`
	// QuestionsLeft counts the questions to answer before Books can be
	// added.
	QuestionsLeft int `json:"questions_left"`
	// Pending is true while a file is still to arrive, be checked or
	// converted, or join a Book, or a Book is still to be added: until
	// then the Upload isn't done.
	Pending bool `json:"pending"`
	// Complete is true once an Add, the user's last change, left the Upload
	// nothing to do, not even a copy left out that can still be added.
	// Taking out what's left doesn't complete it, so what was taken out can
	// still be put back until the user finishes it.
	Complete bool `json:"complete"`
}

// UploadBookResponse is one of an Upload's Books.
type UploadBookResponse struct {
	models.UploadBook `tstype:",extends"`
	// Question is what Shisho asks about the Book, answered or not, null
	// when it asks nothing.
	Question *string `json:"question" tstype:"UploadBookQuestion | null,required"`
	// Asking is true while the question is unanswered.
	Asking bool `json:"asking"`
	// LeftOut is true when every file it had is left out as a copy, so
	// there's nothing of it to add.
	LeftOut bool `json:"left_out"`
	// Converting is true while a file of it is converted for its Library.
	Converting bool `json:"converting"`
	// Blocked says why it can't be added as it is, null when it can.
	Blocked *string `json:"blocked" tstype:"string | null,required"`
	// Addable is true when Add books adds it now.
	Addable bool `json:"addable"`
	// TargetLost is true when the Book in a library it was to join is in
	// one the user can no longer access, so it's added as a new Book.
	TargetLost bool `json:"target_lost"`
	// TakesCopies is true when a copy left out of it can still be added: to
	// it while it's in review, or once it's added, to the library's Book it
	// became, while the user can reach that Book.
	TakesCopies bool `json:"takes_copies"`
}

// UploadFileResponse is one file of an Upload.
type UploadFileResponse struct {
	models.UploadFile `tstype:",extends"`
	// ReceivedBytes is how much of a file still arriving the server holds,
	// null before its transfer started. The browser continues from there.
	ReceivedBytes *int64 `json:"received_bytes" tstype:"number | null,required"`
	// CanBeMain is false for a file Shisho can only keep as a supplement.
	CanBeMain bool `json:"can_be_main"`
	// AskingCopy is true for an exact copy of a library's File the user
	// hasn't said whether to add.
	AskingCopy bool `json:"asking_copy"`
	// CopyOfBookID is the Book whose File it's an exact copy of.
	CopyOfBookID *int `json:"copy_of_book_id" tstype:"number | null,required"`
	// ConvertedName is the name a converted file is added under, null when
	// it isn't converted.
	ConvertedName *string `json:"converted_name" tstype:"string | null,required"`
	// ConvertedFrom is what a converted file was, as a type such as rar for
	// a .cbz that's really a RAR. Null when it isn't converted.
	ConvertedFrom *string `json:"converted_from" tstype:"string | null,required"`
	// KeepsOriginal is true when a converted file's original is added
	// beside it as a supplement.
	KeepsOriginal bool `json:"keeps_original"`
}

// UploadAudiobookResponse is an audiobook File an Upload proposes.
type UploadAudiobookResponse struct {
	models.UploadAudiobook `tstype:",extends"`
	UploadBookID           int `json:"upload_book_id"`
	// FileIDs are its Tracks, the Upload's files, in the order they play.
	FileIDs  []int  `json:"file_ids"`
	FileType string `json:"file_type" tstype:"FileType"`
	// AsksOrder is true when neither tags nor names number every Track,
	// so Shisho asks the user to check the order, and AskingOrder while
	// the user hasn't.
	AsksOrder   bool `json:"asks_order"`
	AskingOrder bool `json:"asking_order"`
	// Arriving is true while files that could join it are still arriving,
	// until when it can't be split, combined, or ordered.
	Arriving bool `json:"arriving"`
	// Join is the audiobook File of the same File Type and narrators in
	// the library Book its Book is or goes to, which Shisho asks whether
	// its Tracks join. Null when there's none.
	Join       *UploadJoinFile `json:"join" tstype:"UploadJoinFile | null,required"`
	AskingJoin bool            `json:"asking_join"`
	// JoinOrder is where its Tracks go among Join's: the user's order, or
	// the one Shisho suggests. JoinPaths are where each of its Tracks would
	// go in the Book's folder, as FileIDs lists them.
	JoinOrder []UploadTrackSlot `json:"join_order"`
	JoinPaths []string          `json:"join_paths"`
	// Joined is where its Tracks went once its Book was added and they
	// joined a library's audiobook File. Null when they didn't join one.
	Joined *UploadJoined `json:"joined" tstype:"UploadJoined | null,required"`
}

// UploadJoined is where an added audiobook's Tracks are in the library's
// audiobook File they joined.
type UploadJoined struct {
	// Places are each Track's place in the File, counting from 1, and
	// Paths each one's path in the Book's folder, as FileIDs lists them.
	// Of is how many Tracks the File has.
	Places []int    `json:"places"`
	Paths  []string `json:"paths"`
	Of     int      `json:"of"`
}

// UploadJoinFile is an audiobook File in a library an Upload's audiobook
// could join as Tracks.
type UploadJoinFile struct {
	ID        int               `json:"id"`
	BookID    int               `json:"book_id"`
	FileType  string            `json:"file_type" tstype:"FileType"`
	Narrators []string          `json:"narrators"`
	Tracks    []UploadJoinTrack `json:"tracks"`
}

// UploadJoinTrack is one Track of an audiobook File an Upload's audiobook
// could join.
type UploadJoinTrack struct {
	ID int `json:"id"`
	// RelativePath is its path within its Book folder.
	RelativePath    string  `json:"relative_path"`
	Title           *string `json:"title" tstype:"string | null,required"`
	DurationSeconds float64 `json:"duration_seconds"`
}

// UploadLibraryBook is a Book in a library an Upload refers to.
type UploadLibraryBook struct {
	ID          int      `json:"id"`
	Title       string   `json:"title"`
	Authors     []string `json:"authors"`
	LibraryID   int      `json:"library_id"`
	LibraryName string   `json:"library_name"`
	// FileTypes are its main Files' types, in order.
	FileTypes []string `json:"file_types"`
}

// UploadOptionsResponse is what the upload page needs before an Upload:
// whether uploading is on, and where Books can go.
type UploadOptionsResponse struct {
	// DisabledReason says why uploading is off, null when it's on.
	DisabledReason *string `json:"disabled_reason" tstype:"string | null,required"`
	// Destinations are the paths of every Library the user can access.
	Destinations []UploadDestination `json:"destinations"`
}

// UploadDestination is a Library path Books can be added to.
type UploadDestination struct {
	LibraryID     int    `json:"library_id"`
	LibraryName   string `json:"library_name"`
	LibraryPathID int    `json:"library_path_id"`
	Path          string `json:"path"`
	// OrganizesFiles is the Library's organize setting, which names and
	// places the Books added there.
	OrganizesFiles bool `json:"organizes_files"`
	// Identifies is true when the Library has a metadata plugin Identify
	// would search, so there's a choice of how Books added there get their
	// metadata.
	Identifies bool `json:"identifies"`
	// UnavailableReason says why Shisho can't add Books there, null when
	// it can.
	UnavailableReason *string `json:"unavailable_reason" tstype:"string | null,required"`
}

// UploadMetadataResponse is a File an Upload added, and how its metadata
// is filled in.
type UploadMetadataResponse struct {
	models.UploadMetadata `tstype:",extends"`
	// BookID is the library Book the File is in.
	BookID int `json:"book_id"`
}

// SetMetadataPayload chooses how Books get their metadata once added.
type SetMetadataPayload struct {
	ChangePayload `tstype:",extends"`
	Metadata      string `json:"metadata" validate:"required,oneof=identify automatic" tstype:"UploadMetadataMode"`
}

// SetFileMetadataPayload chooses how one File gets its metadata, or with
// null, has it follow its Book.
type SetFileMetadataPayload struct {
	ChangePayload `tstype:",extends"`
	Metadata      *string `json:"metadata" validate:"omitempty,oneof=identify automatic" tstype:"UploadMetadataMode | null"`
}

// SettlePayload says what the user did with a File waiting to be
// identified. It carries no revision, since matches are accepted many at a
// time: only that it's this Upload's.
type SettlePayload struct {
	UploadID int `json:"upload_id" validate:"required,min=1"`
	// Outcome is accepted after a match was applied, skipped to keep the
	// File's metadata as it came, or edited after the user edited it by
	// hand.
	Outcome string `json:"outcome" validate:"required,oneof=accepted skipped edited" tstype:"\"accepted\" | \"skipped\" | \"edited\""`
}

// SkipAllPayload ends the list of matches, keeping the metadata of every
// File still in it that the user was shown. One listed since stays.
type SkipAllPayload struct {
	UploadID int   `json:"upload_id" validate:"required,min=1"`
	FileIDs  []int `json:"file_ids" validate:"required,min=1"`
}
