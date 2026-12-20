package models

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"time"

	"github.com/uptrace/bun"
)

// File groupings: how an audiobook File's Tracks were decided (ADR 0035). A
// Scan regroups only automatic Files; a user's split or combine is kept.
const (
	//tygo:emit export type FileGrouping = typeof FileGroupingAutomatic | typeof FileGroupingSplit | typeof FileGroupingCombined;
	FileGroupingAutomatic = "automatic"
	FileGroupingSplit     = "split"
	FileGroupingCombined  = "combined"
)

// FileTrack is one audio file on disk that is a piece of an audiobook File,
// played in SortOrder (ADR 0035). A time in the File counts from the start
// of its first Track. See "Track" in CONTEXT.md.
type FileTrack struct {
	bun.BaseModel `bun:"table:file_tracks,alias:ft" tstype:"-"`

	ID        int       `bun:",pk,autoincrement" json:"id"`
	CreatedAt time.Time `bun:",nullzero,notnull,default:current_timestamp" json:"-"`
	UpdatedAt time.Time `bun:",nullzero,notnull,default:current_timestamp" json:"-"`
	LibraryID int       `bun:",nullzero,notnull" json:"-"`
	FileID    int       `bun:",nullzero,notnull" json:"file_id"`
	// SortOrder is the Track's place in its File, from 1.
	SortOrder       int        `bun:",nullzero,notnull" json:"sort_order"`
	Filepath        string     `bun:",nullzero,notnull" json:"-"`
	FilesizeBytes   int64      `bun:",notnull" json:"filesize_bytes"`
	FileModifiedAt  *time.Time `json:"-"`
	DurationSeconds float64    `bun:",notnull" json:"duration_seconds"`
	Codec           *string    `json:"codec"`
	BitrateBps      *int       `json:"bitrate_bps"`
	SampleRateHz    *int       `json:"sample_rate_hz"`
	Channels        *int       `json:"channels"`
	// Title is the Track's own title tag, nil when it has none.
	Title       *string `json:"title"`
	DiscNumber  *int    `json:"disc_number"`
	TrackNumber *int    `json:"track_number"`
	// Narrators are the narrators the Track's tags name, or else those its
	// path named when a Scan first read it, which decide with its File Type
	// which File it belongs to. Nil until a Scan reads them.
	Narrators *StringList `json:"-"`

	// RelativePath is the Track's path within its Book folder, which the UI
	// shows: its file name, after its disc folder when it is in one, so
	// CD1's "01" and CD2's "01" tell apart, and after its own Book folder
	// when that isn't its File's. It is not stored: MarshalJSON fills it,
	// since Bun runs no row hooks for a has-many relation.
	RelativePath string `bun:"-" json:"relative_path"`
}

// MarshalJSON writes the Track with its path within its Book folder, empty
// when its path was blanked, as for a Share Link recipient. A File sets the
// path first for a Track outside its first Track's Book folder.
func (t FileTrack) MarshalJSON() ([]byte, error) {
	type plain FileTrack
	p := plain(t)
	if p.RelativePath == "" {
		p.RelativePath = t.PathInBook()
	}
	return json.Marshal(p)
}

// PathInBook is the Track's path within its Book folder: its file name,
// after its disc folder when it is in one. Empty when its path is.
func (t FileTrack) PathInBook() string {
	if t.Filepath == "" {
		return ""
	}
	path := filepath.Base(t.Filepath)
	if disc := t.discFolder(); disc != "" {
		path = disc + "/" + path
	}
	return path
}

// discFolder returns the name of the disc folder the Track is in, or "".
func (t FileTrack) discFolder() string {
	dir := filepath.Dir(t.Filepath)
	if disc := filepath.Base(dir); IsDiscFolder(disc, filepath.Base(filepath.Dir(dir))) {
		return disc
	}
	return ""
}

// bookFolder returns the Book folder the Track is in: its folder, or the one
// above its disc folder.
func (t FileTrack) bookFolder() string {
	dir := filepath.Dir(t.Filepath)
	if t.discFolder() != "" {
		return filepath.Dir(dir)
	}
	return dir
}

// TrackPathsInBook returns where each of a File's Tracks, given in play
// order, sits within the File's Book folder, its first Track's. A Track in
// another Book folder, as when the user combined Books of other folders, is
// named after that folder too.
func TrackPathsInBook(tracks []*FileTrack) []string {
	paths := make([]string, len(tracks))
	home := ""
	for i, t := range tracks {
		if t.Filepath == "" {
			continue
		}
		if home == "" {
			home = t.bookFolder()
		}
		paths[i] = t.PathInBook()
		if folder := t.bookFolder(); folder != home {
			paths[i] = filepath.Base(folder) + "/" + paths[i]
		}
	}
	return paths
}

// withPathsInBook returns copies of tracks, in their own order, whose
// RelativePath names any Book folder other than the first Track's.
func withPathsInBook(tracks []*FileTrack) []*FileTrack {
	ordered := slices.Clone(tracks)
	SortTracks(ordered)
	paths := TrackPathsInBook(ordered)
	byTrack := make(map[*FileTrack]string, len(ordered))
	for i, t := range ordered {
		byTrack[t] = paths[i]
	}
	out := make([]*FileTrack, len(tracks))
	for i, t := range tracks {
		c := *t
		c.RelativePath = byTrack[t]
		out[i] = &c
	}
	return out
}

// SortTracks puts Tracks in play order.
func SortTracks(tracks []*FileTrack) {
	slices.SortStableFunc(tracks, func(a, b *FileTrack) int { return a.SortOrder - b.SortOrder })
}

// TrackStarts returns where each Track starts in its File, in seconds, for
// Tracks in play order.
func TrackStarts(tracks []*FileTrack) []float64 {
	starts := make([]float64, len(tracks))
	var at float64
	for i, t := range tracks {
		starts[i] = at
		at += t.DurationSeconds
	}
	return starts
}

// TrackPaths returns the Tracks' paths in play order.
func TrackPaths(tracks []*FileTrack) []string {
	paths := make([]string, len(tracks))
	for i, t := range tracks {
		paths[i] = t.Filepath
	}
	return paths
}

// IsMultiTrack reports whether the File is an audiobook of more than one
// Track, which released Shisho apps can't open (ADR 0037).
func (f *File) IsMultiTrack() bool {
	return f != nil && len(f.Tracks) > 1
}
