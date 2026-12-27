package uploads

import (
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/models"
)

// How an Upload makes audiobook Files of audio files (ADR 0035): files of
// one File Type and narrators that share an album tag or a folder are the
// Tracks of one File, in the order a Scan would play them.

// trackInfo is what grouping and ordering know of one audio file.
type trackInfo struct {
	fileType  string
	narrators []string
	album     string
	// folder is the folder path it was chosen in, "" for a file chosen on
	// its own, and name its file name.
	folder string
	name   string
	disc   *int
	track  *int
}

// trackOf is what grouping and ordering know of an uploaded audio file.
func trackOf(f *models.UploadFile) trackInfo {
	t := trackInfo{
		fileType:  mainType(f),
		narrators: f.Narrators,
		folder:    f.Folder,
		name:      f.Name,
		disc:      f.DiscNumber,
		track:     f.TrackNumber,
	}
	if f.Album != nil {
		t.album = *f.Album
	}
	return t
}

// narratorKey is a set of narrators as one comparable string, as a Scan
// compares them.
func narratorKey(names []string) string {
	keys := make([]string, 0, len(names))
	for _, n := range names {
		if n = strings.ToLower(strings.TrimSpace(n)); n != "" {
			keys = append(keys, n)
		}
	}
	slices.Sort(keys)
	return strings.Join(slices.Compact(keys), "\x1f")
}

// recordingKey is the File Type and narrators: files that differ in either
// are never Tracks of one File.
func (t trackInfo) recordingKey() string {
	return t.fileType + "\x00" + narratorKey(t.narrators)
}

// albumKey is what an album tag says, so tags that differ only by case or
// spacing name one album.
func albumKey(album string) string {
	return strings.Join(strings.Fields(strings.ToLower(album)), " ")
}

// discAlbumKey is albumKey without a disc marker, as a CD rip tags each
// disc. Empty for a tag that is only a marker, which names no album.
func discAlbumKey(album string) string {
	return albumKey(models.TrimDiscMarker(album))
}

// audioFolder is the folder an audio file chosen in folder belongs to: a
// disc folder counts as its parent, as in a Scan.
func audioFolder(folder string) string {
	parent := parentFolder(folder)
	if parent != "" && models.IsDiscFolder(path.Base(folder), path.Base(parent)) {
		return parent
	}
	return folder
}

// groupTracks returns the audiobook File each track is a Track of, as
// indexes numbered by first appearance. Tracks of one File Type and
// narrators join when their album tags match, or when they share a folder
// (disc folders counting as their parent) and their album tags don't
// disagree: an untagged file joins its folder's one album, and stays apart
// from a folder with several. Within a folder, or among files chosen on
// their own, tags that differ only by a disc marker agree; across folders
// they don't, since folders of one title's discs that aren't disc folders
// are Books of their own in a Scan.
func groupTracks(tracks []trackInfo) []int {
	parent := make([]int, len(tracks))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		if parent[i] != i {
			parent[i] = find(parent[i])
		}
		return parent[i]
	}
	union := func(a, b int) {
		if ra, rb := find(a), find(b); ra != rb {
			parent[max(ra, rb)] = min(ra, rb)
		}
	}

	byAlbum := map[string]int{}
	type folderKey struct{ recording, folder string }
	type folderAlbum struct {
		folderKey
		album string
	}
	byFolderAlbum := map[folderAlbum]int{}
	albums := map[folderKey][]string{}
	firstAlbum := map[folderKey]int{}
	untagged := map[folderKey]int{}
	for i, t := range tracks {
		album := discAlbumKey(t.album)
		if album == "" {
			continue
		}
		key := t.recordingKey() + "\x00" + albumKey(t.album)
		if first, ok := byAlbum[key]; ok {
			union(first, i)
		} else {
			byAlbum[key] = i
		}
		folder := audioFolder(t.folder)
		fk := folderKey{t.recordingKey(), folder}
		if first, ok := byFolderAlbum[folderAlbum{fk, album}]; ok {
			union(first, i)
		} else {
			byFolderAlbum[folderAlbum{fk, album}] = i
		}
		if folder != "" {
			if !slices.Contains(albums[fk], album) {
				albums[fk] = append(albums[fk], album)
			}
			if _, ok := firstAlbum[fk]; !ok {
				firstAlbum[fk] = i
			}
		}
	}
	for i, t := range tracks {
		folder := audioFolder(t.folder)
		if discAlbumKey(t.album) != "" || folder == "" {
			continue
		}
		fk := folderKey{t.recordingKey(), folder}
		if len(albums[fk]) == 1 {
			union(firstAlbum[fk], i)
			continue
		}
		if first, ok := untagged[fk]; ok {
			union(first, i)
		} else {
			untagged[fk] = i
		}
	}

	out := make([]int, len(tracks))
	numbers := map[int]int{}
	for i := range tracks {
		root := find(i)
		n, ok := numbers[root]
		if !ok {
			n = len(numbers)
			numbers[root] = n
		}
		out[i] = n
	}
	return out
}

// digitsRE finds the numbers in a name.
var digitsRE = regexp.MustCompile(`\d+`)

// orderTracks returns the tracks of one audiobook File in the order a Scan
// plays them: by disc and track number when every track has a track number,
// every one or none has a disc number, and no two share a pair; otherwise
// by a natural sort of their paths within their folder, disc folders
// first. numbered is false when neither tags nor names number every track,
// so the order is a guess.
func orderTracks(tracks []trackInfo) (order []int, numbered bool) {
	if len(tracks) < 2 {
		return make([]int, len(tracks)), true
	}
	discs := make([]*int, len(tracks))
	numbers := make([]*int, len(tracks))
	paths := make([]string, len(tracks))
	for i, t := range tracks {
		discs[i], numbers[i], paths[i] = t.disc, t.track, relativeTrackPath(t)
	}
	order, byTags := books.TrackPlayOrder(discs, numbers, paths)
	return order, byTags || namesNumbered(tracks, paths)
}

// namesNumbered reports whether every track's name has a number and no
// two paths have the same numbers, so their names say their order.
func namesNumbered(tracks []trackInfo, paths []string) bool {
	seen := map[string]bool{}
	for i, t := range tracks {
		stem := strings.TrimSuffix(t.name, models.FileExtensionForPath(t.name))
		if !digitsRE.MatchString(stem) {
			return false
		}
		key := strings.Join(digitsRE.FindAllString(paths[i], -1), ".")
		if seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}

// relativeTrackPath is a track's path within its audiobook's folder: its
// name, after its disc folder when it was in one.
func relativeTrackPath(t trackInfo) string {
	if base := audioFolder(t.folder); base != t.folder {
		return path.Base(t.folder) + "/" + t.name
	}
	return t.name
}
