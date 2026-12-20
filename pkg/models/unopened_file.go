package models

import "github.com/uptrace/bun"

// LibraryUnopenedFile counts the files of one extension that Shisho can't
// open, as a Library's last Scan found them. Each Scan replaces a Library's
// rows. Storage only; the HTTP shape is libraries.UnopenedFileCount.
type LibraryUnopenedFile struct {
	bun.BaseModel `bun:"table:library_unopened_files,alias:luf" tstype:"-"`

	LibraryID int    `bun:",pk"`
	Extension string `bun:",pk"`
	// MIMEType is the type the files' contents were found to be when Shisho
	// reads their extension but the contents are another type, and ""
	// otherwise.
	MIMEType  string `bun:"mime_type,pk"`
	FileCount int    `bun:",notnull"`
}

// UnopenedFileDismissal records that a user dismissed the library page's
// notice for one extension in one Library. Storage only.
type UnopenedFileDismissal struct {
	bun.BaseModel `bun:"table:unopened_file_dismissals,alias:ufd" tstype:"-"`

	UserID    int    `bun:",pk"`
	LibraryID int    `bun:",pk"`
	Extension string `bun:",pk"`
}
