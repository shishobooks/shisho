package reach

const (
	//tygo:emit export type NotDeliveredReason = typeof NotDeliveredOutsideScope | typeof NotDeliveredNoRule | typeof NotDeliveredTrackZip | typeof NotDeliveredNeedsFFmpeg | typeof NotDeliveredNeedsNewerApp;
	// NotDeliveredOutsideScope is a book outside the Device's scope.
	NotDeliveredOutsideScope = "outside_scope"
	// NotDeliveredNoRule is a book in scope none of whose main Files the
	// Device's Delivery Rules deliver.
	NotDeliveredNoRule = "no_rule"
	// NotDeliveredTrackZip is a book in scope whose rules match only Files
	// that would go as a zip of their Tracks, which no Device opens.
	NotDeliveredTrackZip = "track_zip"
	// NotDeliveredNeedsFFmpeg is a book in scope whose rules would deliver
	// a main File through a Conversion that needs ffmpeg, which isn't
	// installed (ADR 0036).
	NotDeliveredNeedsFFmpeg = "needs_ffmpeg"
	// NotDeliveredNeedsNewerApp is a book in scope whose main Files are all
	// audiobooks a Shisho app Device on an older app protocol can't open:
	// Files of several Tracks, and MP3s (ADR 0037).
	NotDeliveredNeedsNewerApp = "needs_newer_app"
)

// BookDevice is what one of the current user's Devices gets of a book, for
// the book page's Devices tab, which lists every Device.
type BookDevice struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	DeviceType string `json:"device_type" tstype:"DeviceType"`
	// AppPlatform is a Shisho app Device's platform, once the app has
	// reported it.
	AppPlatform *string `json:"app_platform,omitempty" tstype:"AppPlatform"`
	// Deliveries are the book's Files the Device gets, each with the File
	// Type it gets it as. Empty when it gets none, and NotDeliveredReason
	// says why.
	Deliveries         []BookDelivery `json:"deliveries"`
	NotDeliveredReason string         `json:"not_delivered_reason,omitempty" tstype:"NotDeliveredReason"`
	// EditionMoves are, on a Kobo, the books on it that its next sync moves
	// to another of this book's Files. The Kobo may reopen the book at the
	// start.
	EditionMoves []EditionMove `json:"edition_moves"`
	// TypeSwitch is set, on a Kobo, when its next sync switches the book on
	// it to another File Type, such as KePub to EPUB. The Kobo adds it again
	// as a new book, without its reading position or highlights.
	TypeSwitch *TypeSwitch `json:"type_switch,omitempty"`
}

// TypeSwitch is a book on a Kobo moving from one delivered File Type to
// another.
type TypeSwitch struct {
	FromFileType string `json:"from_file_type" tstype:"DeliveredFileType"`
	ToFileType   string `json:"to_file_type" tstype:"DeliveredFileType"`
}

// BookDelivery is one File a Device gets, and the File Type it gets it as.
type BookDelivery struct {
	FileID            int    `json:"file_id"`
	SourceFileType    string `json:"source_file_type" tstype:"FileType"`
	DeliveredFileType string `json:"delivered_file_type" tstype:"DeliveredFileType"`
}

// EditionMove is a book on a Kobo that its next sync moves from one File to
// another. FromFileID is null when the File it held was deleted.
type EditionMove struct {
	FromFileID *int `json:"from_file_id" tstype:"number | null"`
	ToFileID   int  `json:"to_file_id"`
}

// DeliveryPreviewQuery is the query for GET
// /user/devices/:id/delivery-preview. With no Mode, it previews the rules
// the Device follows now; with one, the rules it would follow in that mode,
// and Rules, read only for a custom list, are "source:delivered" pairs
// separated by commas, in order ("epub:kepub,cbz:epub"). It is a GET so
// it stays read-only in Demo Mode.
type DeliveryPreviewQuery struct {
	Mode  string `query:"mode" json:"mode,omitempty" tstype:"DeliveryRulesMode"`
	Rules string `query:"rules" json:"rules,omitempty"`
}

// DeliveryPreviewResponse is what a Device would receive within its scope.
type DeliveryPreviewResponse struct {
	// ReceivedBooks counts the books it gets something of.
	ReceivedBooks int `json:"received_books"`
	// NotReceived counts the books it gets nothing of, by the File Types of
	// their main Files, in the built-in rules' order. A book with Files of
	// two types counts under both.
	NotReceived []NotReceivedCount `json:"not_received"`
	// MovedBooks counts, on a Kobo, the books on it the change moves to
	// another edition, which may reopen at the start.
	MovedBooks int `json:"moved_books"`
	// RetypedBooks counts, on a Kobo, the books on it the change switches
	// to another File Type, such as KePub to EPUB. They lose their reading
	// position and highlights.
	RetypedBooks int `json:"retyped_books"`
}

// NotReceivedCount is how many books a Device gets nothing of that have a
// main File of SourceFileType.
type NotReceivedCount struct {
	SourceFileType string `json:"source_file_type" tstype:"FileType"`
	Books          int    `json:"books"`
}
