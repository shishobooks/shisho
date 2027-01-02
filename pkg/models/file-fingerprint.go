package models

import (
	"time"

	"github.com/uptrace/bun"
)

// Fingerprint algorithm identifiers stored in FileFingerprint.Algorithm.
const (
	// FingerprintAlgorithmSHA256 is the exact-content sha256 hash over the
	// file's raw bytes. Used for move/rename detection.
	FingerprintAlgorithmSHA256 = "sha256"
	// FingerprintAlgorithmKOReaderPartialMD5 is KOReader's partial MD5 of the
	// file's current bytes. Its row says those bytes are in the document hash
	// map (DocumentHash); a change to the file deletes the row, not the map's.
	FingerprintAlgorithmKOReaderPartialMD5 = "koreader_partial_md5"
)

// FileFingerprint is a content fingerprint for a file. A single file may have
// multiple fingerprints, one per algorithm (e.g. sha256 for exact matching,
// phash for cover similarity, simhash for text similarity).
type FileFingerprint struct {
	bun.BaseModel `bun:"table:file_fingerprints,alias:ffp" tstype:"-"`

	ID        int       `bun:",pk,nullzero" json:"id"`
	CreatedAt time.Time `json:"created_at"`
	FileID    int       `bun:",nullzero" json:"file_id"`
	Algorithm string    `bun:",nullzero" json:"algorithm"`
	Value     string    `bun:",nullzero" json:"value"`

	File *File `bun:"rel:belongs-to" json:"-"`
}

// DocumentHash maps a KOReader document hash to a File and the File Type it
// was delivered as: the Original File, or a Generated File the download cache
// published (ADR 0014). One hash can map to several Files, when identical
// bytes exist more than once. A row lasts as long as its File, since a copy on
// a device keeps its hash after the File's bytes or metadata change.
type DocumentHash struct {
	bun.BaseModel `bun:"table:koreader_document_hashes,alias:kdh" tstype:"-"`

	Hash              string    `bun:",pk" json:"hash"`
	FileID            int       `bun:",pk" json:"file_id"`
	DeliveredFileType string    `bun:",pk" json:"delivered_file_type"`
	CreatedAt         time.Time `json:"created_at"`
	// UserMade marks a hash the requesting user linked to the File
	// (KOReaderDocumentLink), of a copy Shisho never produced (ADR 0017). Its
	// locators may not line up with the File's, so it syncs by percentage
	// only.
	UserMade bool `bun:"-" json:"-"`

	File *File `bun:"rel:belongs-to,join:file_id=id" json:"-"`
}

// KOReaderPull is a KOReader Device's latest pull of one document. KOReader
// pulls when it opens or wakes with a book, and pushes when it closes or
// sleeps, and as you read, so the pushes of the same document that follow
// make an estimated Reading Session from the pull. PairedAt is when the
// first did, and SessionID the session they make.
type KOReaderPull struct {
	bun.BaseModel `bun:"table:koreader_pulls,alias:kp" tstype:"-"`

	DeviceID string    `bun:",pk" json:"device_id"`
	Document string    `bun:",pk" json:"document"`
	FileID   int       `bun:",nullzero" json:"file_id"`
	PulledAt time.Time `bun:",notnull" json:"pulled_at"`
	// Percentage is the position the pull found, which the session starts
	// from, or nil when there was none.
	Percentage *float64   `json:"percentage"`
	PairedAt   *time.Time `json:"paired_at"`
	SessionID  *int       `json:"session_id"`
	// EndedAt and EndPercentage are the session's end as the pushes last set
	// it. PreviousEndedAt and PreviousEndPercentage are its end before the
	// push at ExtendedAt moved it, which a replay puts back.
	EndedAt               *time.Time `json:"ended_at"`
	EndPercentage         *float64   `json:"end_percentage"`
	ExtendedAt            *time.Time `json:"extended_at"`
	PreviousEndedAt       *time.Time `json:"previous_ended_at"`
	PreviousEndPercentage *float64   `json:"previous_end_percentage"`
	// For CrossPoint and CrossInk, whose sync pulls moments before it
	// pushes, PulledAt and Percentage are instead the Device's last push,
	// and LastPullAt and PriorPullAt its two latest pulls since, which say
	// when it opened the book again.
	LastPullAt  *time.Time `json:"last_pull_at"`
	PriorPullAt *time.Time `json:"prior_pull_at"`
}

// KOReaderPageRow is one row of a KOReader Device's statistics, sent through
// the KOReader plugin: one visit to one page (ADR 0016). Device, Document,
// Page, and StartTime are KOReader's own key. FileID is nil for a document
// Shisho didn't recognize. A Grouped row belongs to ReadingSessionID, or,
// once that's nil, to a session the user deleted, and is never grouped
// again.
type KOReaderPageRow struct {
	bun.BaseModel `bun:"table:koreader_page_rows,alias:kpr" tstype:"-"`

	ID         int       `bun:",pk,autoincrement"`
	CreatedAt  time.Time `bun:",notnull"`
	UserID     int       `bun:",notnull"`
	DeviceID   string    `bun:",notnull"`
	Document   string    `bun:",notnull"`
	Page       int       `bun:",notnull"`
	TotalPages int       `bun:",notnull"`
	// StartTime is the Unix time on the device's clock, as KOReader keys the
	// row, and StartedAt the instant after correcting that clock.
	StartTime        int64     `bun:",notnull"`
	StartedAt        time.Time `bun:",notnull"`
	Duration         int       `bun:",notnull"`
	FileID           *int
	Grouped          bool `bun:",notnull"`
	ReadingSessionID *int
	// History marks a row held for an unrecognized copy that came from the
	// history KOReader recorded before signing in, so linking the copy
	// groups it by history's rules.
	History bool `bun:",notnull"`
}

// EndedAt is when the visit ended.
func (r *KOReaderPageRow) EndedAt() time.Time {
	return r.StartedAt.Add(time.Duration(r.Duration) * time.Second)
}

// CrossInkSession is one session a CrossInk Device's stats sync sent, by
// the Device and the reader's id for it. CrossInk starts a new session
// whenever more than a moment passes between the pages it counts, so the
// sessions of one sitting make one measured Reading Session
// (reading.Service.RecordSessionPiece), ReadingSessionID, or, once that's
// nil, one the user deleted. StartedAt and EndedAt are by the reader's
// clock as Shisho corrected it.
type CrossInkSession struct {
	bun.BaseModel `bun:"table:crossink_sessions,alias:cis" tstype:"-"`

	DeviceID         string `bun:",pk"`
	SessionID        string `bun:",pk"`
	ReadingSessionID *int
	Document         string    `bun:",notnull"`
	StartedAt        time.Time `bun:",notnull"`
	EndedAt          time.Time `bun:",notnull"`
	Seconds          int       `bun:",notnull"`
	StartPercentage  float64   `bun:",notnull"`
	EndPercentage    float64   `bun:",notnull"`
	CreatedAt        time.Time `bun:",notnull"`
}

// KOReaderPluginEvent records that a Device's journal event was taken in, so
// a repeat is ignored.
type KOReaderPluginEvent struct {
	bun.BaseModel `bun:"table:koreader_plugin_events,alias:kpe" tstype:"-"`

	DeviceID  string    `bun:",pk"`
	EventID   string    `bun:",pk"`
	CreatedAt time.Time `bun:",notnull"`
}

// KOReaderUnrecognizedBook is a copy a KOReader Device holds data for that no
// server the KOReader plugin signed in to recognized (ADR 0017), with what
// KOReader knows about it. Its data is held until the user links it to a
// File. Dismissing it (DismissedAt) only sets it aside, still held. Deleting
// its reading history (ReadingDeletedAt) drops what was held, and the record
// stays, so the Device's data for it keeps being dropped.
type KOReaderUnrecognizedBook struct {
	bun.BaseModel `bun:"table:koreader_unrecognized_books,alias:kub" tstype:"-"`

	DeviceID    string    `bun:",pk"`
	Document    string    `bun:",pk"`
	UserID      int       `bun:",notnull"`
	CreatedAt   time.Time `bun:",notnull"`
	UpdatedAt   time.Time `bun:",notnull"`
	Title       *string
	Authors     []string `bun:",type:json,notnull"`
	Identifiers []string `bun:",type:json,notnull"`
	Language    *string
	// FileType is the copy's File Type, from its file's extension.
	FileType         *string
	ReadingSeconds   int `bun:",notnull"`
	FirstReadAt      *time.Time
	LastReadAt       *time.Time
	DismissedAt      *time.Time
	ReadingDeletedAt *time.Time
	LinkedAt         *time.Time
	LinkedFileID     *int

	LinkedFile *File `bun:"rel:belongs-to,join:linked_file_id=id"`
}

// KOReaderHeldEvent is a journal event about an unrecognized copy, held until
// the copy is linked (ADR 0017). Its times are already corrected for the
// device's clock: OccurredAt is a position's instant, and ChangedDay the day
// a status or Rating changed, in the user's time zone.
type KOReaderHeldEvent struct {
	bun.BaseModel `bun:"table:koreader_held_events,alias:khe" tstype:"-"`

	ID             int       `bun:",pk,autoincrement"`
	CreatedAt      time.Time `bun:",notnull"`
	DeviceID       string    `bun:",notnull"`
	Document       string    `bun:",notnull"`
	EventID        string    `bun:",notnull"`
	Type           string    `bun:",notnull"`
	History        bool      `bun:",notnull"`
	OccurredAt     *time.Time
	ChangedDay     *string
	Percentage     *float64
	Status         *string
	PreviousStatus *string
	Rating         int `bun:",notnull"`
	PreviousRating int `bun:",notnull"`
}

// KOReaderDocumentLink is a KOReader copy a user linked to a File, of bytes
// Shisho never produced (ADR 0017). It's the user's own: it resolves the
// hash only for them, after any hash Shisho produced.
type KOReaderDocumentLink struct {
	bun.BaseModel `bun:"table:koreader_document_links,alias:kdl" tstype:"-"`

	UserID            int       `bun:",pk"`
	Hash              string    `bun:",pk"`
	FileID            int       `bun:",notnull"`
	DeliveredFileType string    `bun:",notnull"`
	CreatedAt         time.Time `bun:",notnull"`

	File *File `bun:"rel:belongs-to,join:file_id=id"`
}
