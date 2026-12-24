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
	LibraryID *int               `json:"library_id,omitempty" tstype:"number"`
	Files     []CreateUploadFile `json:"files" validate:"required,min=1,max=10000,dive"`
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

// UploadResponse is an Upload with its Books and files.
type UploadResponse struct {
	models.Upload `tstype:",extends"`
	Books         []*models.UploadBook `json:"books" tstype:"UploadBook[]"`
	Files         []UploadFileResponse `json:"files"`
}

// UploadFileResponse is one file of an Upload.
type UploadFileResponse struct {
	models.UploadFile `tstype:",extends"`
	// ReceivedBytes is how much of a file still arriving the server holds,
	// null before its transfer started. The browser continues from there.
	ReceivedBytes *int64 `json:"received_bytes" tstype:"number | null,required"`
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
	// UnavailableReason says why Shisho can't add Books there, null when
	// it can.
	UnavailableReason *string `json:"unavailable_reason" tstype:"string | null,required"`
}
