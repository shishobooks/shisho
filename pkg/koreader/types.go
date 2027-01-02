package koreader

import "encoding/json"

// UpdateProgressPayload is KOReader pushing its position in a document.
type UpdateProgressPayload struct {
	// Document is the document hash.
	Document string `json:"document" validate:"required,max=64"`
	// Progress is an XPointer, or the 1-based page as a string for page-based
	// documents.
	Progress   string   `json:"progress" validate:"required,max=4096"`
	Percentage *float64 `json:"percentage" validate:"required,min=0,max=1" tstype:",required"`
	// Device and DeviceID are how KOReader names itself. Shisho knows the
	// Device from its credential; it stores these with the position and sends
	// them back to the same Device, which then knows the position as its own.
	Device   string `json:"device,omitempty" validate:"max=256"`
	DeviceID string `json:"device_id,omitempty" validate:"max=256"`
	// Metadata is what KOReader knows about the book, when its "send
	// metadata" option is on. It's only logged, to name a book Shisho doesn't
	// recognize.
	Metadata json.RawMessage `json:"metadata,omitempty" tstype:"unknown"`
	// Timestamp is when KOReader was at the position, in Unix seconds. No
	// KOReader release sends it yet; one that does dates its offline pushes.
	Timestamp *int64 `json:"timestamp,omitempty" validate:"omitempty,min=1"`
}

// UpdateProgressResponse answers a push. Timestamp is in Unix seconds.
type UpdateProgressResponse struct {
	Document  string `json:"document"`
	Timestamp int64  `json:"timestamp"`
}

// ProgressResponse answers a pull. With no position to give, every field is
// absent: an empty object is KOReader's "no progress".
type ProgressResponse struct {
	Document   string   `json:"document,omitempty"`
	Progress   string   `json:"progress,omitempty"`
	Percentage *float64 `json:"percentage,omitempty"`
	Device     string   `json:"device,omitempty"`
	DeviceID   string   `json:"device_id,omitempty"`
	// Timestamp is when the position was reported, in Unix seconds. KOReader
	// compares it to its own clock.
	Timestamp *int64 `json:"timestamp,omitempty"`
}

// AuthorizeResponse answers a successful login.
type AuthorizeResponse struct {
	Authorized string `json:"authorized"`
}

// ProtocolErrorResponse is an error in the protocol's shape, not Shisho's
// usual one. KOReader shows Message to the user as it stands.
type ProtocolErrorResponse struct {
	Message string `json:"message"`
}

// CrossInkSessionsPayload is CrossInk's stats sync sending the Reading
// Sessions its reader measured, one to a request in version 2.1.0. The
// requests also carry the reader's own id, its hardware address, which
// Shisho leaves unread: the Device's credential says which Device it is.
type CrossInkSessionsPayload struct {
	Items []CrossInkSessionPayload `json:"items" validate:"required,min=1,max=20,dive"`
}

// CrossInkSessionPayload is one measured Reading Session. SessionID names
// it across retries, and across the checkpoints CrossInk sends of a session
// still running, each with more time. Times are in Unix seconds, in UTC.
//
// Only the ids are validated: a request the server refuses stays at the
// head of the reader's queue, so an item with times or progress that can't
// be right is acknowledged and left out (crossInkStore.recordSession). The
// reader's time zone is left unread, since Shisho dates sessions in the
// user's own.
type CrossInkSessionPayload struct {
	SessionID string `json:"session_id" validate:"required,len=32,hexadecimal"`
	Document  string `json:"document" validate:"required,len=32,hexadecimal"`
	StartedAt int64  `json:"started_at"`
	EndedAt   int64  `json:"ended_at"`
	Seconds   int    `json:"seconds"`
	// StartProgressPermille and EndProgressPermille are how far through the
	// book, in thousandths, or null when the reader doesn't know.
	StartProgressPermille *int `json:"start_progress_permille"`
	EndProgressPermille   *int `json:"end_progress_permille"`
}

// CrossInkSessionsResponse acknowledges sessions. CrossInk deletes a session
// only once its id is listed. Until is the server's time, in Unix seconds.
type CrossInkSessionsResponse struct {
	Until              int64    `json:"until"`
	AcceptedSessionIDs []string `json:"accepted_session_ids"`
}

// CrossInkBookCountersPayload is CrossInk's stats sync sending each book's
// running totals.
type CrossInkBookCountersPayload struct {
	Items []CrossInkBookCounterPayload `json:"items" validate:"required,min=1,max=20,dive"`
}

// CrossInkBookCounterPayload is one book's totals on the reader. Shisho
// counts none of them as reading time, since they add up every session,
// including ones it has from the sessions themselves. It reads them for a
// finish: Completed is the reader's Mark as Finished, and FinishedDate the
// calendar day it's dated, as midnight UTC in Unix seconds, or 0 with no
// date. CounterID names the set of totals, which a reset replaces. Whether
// the user set the date by hand changes nothing, so it's left unread. Only
// the ids are validated, as for sessions.
type CrossInkBookCounterPayload struct {
	Document     string `json:"document" validate:"required,len=32,hexadecimal"`
	Sessions     int    `json:"sessions"`
	Seconds      int    `json:"seconds"`
	Pages        int    `json:"pages"`
	Completed    bool   `json:"completed"`
	FinishedDate int64  `json:"finished_date"`
	CounterID    string `json:"counter_id" validate:"required,len=32,hexadecimal"`
}

// CrossInkGlobalCountersPayload is CrossInk's stats sync sending the
// reader's all-time totals, and its reading time on up to two days. Shisho
// acknowledges them and keeps none, since the sessions carry the same time.
type CrossInkGlobalCountersPayload struct {
	Daily []CrossInkDailyCounterPayload `json:"daily,omitempty" validate:"max=2,dive"`
}

// CrossInkDailyCounterPayload is the reader's reading time on one day,
// which is only counted for the acknowledgment.
type CrossInkDailyCounterPayload struct {
	Date string `json:"date"`
}

// CrossInkCountersResponse acknowledges counters. CrossInk checks that
// CounterIDs is 1, and that Accepted and AcceptedDaily match what it sent.
type CrossInkCountersResponse struct {
	Until         int64 `json:"until"`
	CounterIDs    int   `json:"counter_ids"`
	Accepted      int   `json:"accepted,omitempty"`
	AcceptedDaily int   `json:"accepted_daily,omitempty"`
}

// CrossInkDocumentsPayload is CrossInk describing a book it finished with no
// position to send, when its Send Document Metadata option is on. Shisho
// names books by their document and keeps none of it.
type CrossInkDocumentsPayload struct {
	Items []CrossInkDocumentPayload `json:"items" validate:"required,min=1,max=20,dive"`
}

// CrossInkDocumentPayload is one finished book's details, of which Shisho
// reads only the document, to count it for the acknowledgment.
type CrossInkDocumentPayload struct {
	Document string `json:"document"`
}

// CrossInkDocumentsResponse acknowledges the details.
type CrossInkDocumentsResponse struct {
	Until    int64 `json:"until"`
	Accepted int   `json:"accepted"`
}

// CrossInkSummaryResponse answers CrossInk's check for reading stats
// support, which only needs a JSON object. It gives the Device's Reading
// Sessions in Shisho: the ones its reader measured, and the ones Shisho
// estimated from its syncs, each as a count and seconds.
type CrossInkSummaryResponse struct {
	MeasuredSessions  int `json:"measured_sessions"`
	MeasuredSeconds   int `json:"measured_seconds"`
	EstimatedSessions int `json:"estimated_sessions"`
	EstimatedSeconds  int `json:"estimated_seconds"`
}
