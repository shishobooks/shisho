package worker

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/natsort"
)

// isAudioPath reports whether a path is of an audio File Type, whose Files
// are made of Tracks.
func isAudioPath(path string) bool {
	return models.IsAudiobookFileType(models.FileTypeForPath(path))
}

// diskTrack is one audio file a Scan found in a Book directory, with what
// it knows of it: its stored Track, if any, and its tags.
type diskTrack struct {
	path     string
	fileType string
	// track holds what the Scan stores for the file: stat, audio
	// properties, and the tags used for grouping and ordering.
	track *models.FileTrack
	// owner is the File whose Track the file was before this Scan.
	owner *models.File
	// changed is true when the file is new to its File's Track list or
	// its content differs from what was stored.
	changed bool
	// parsed is what the regroup read of the file, when it read it.
	parsed *parsedTrack
}

// groupingNarrators are the narrators that decide which File a Track
// belongs to: those stored on it when it was first read, from its tags or
// else the `{Narrator}` names in its path, or else its path's.
func (t *diskTrack) groupingNarrators(bookDir string) []string {
	if t.track.Narrators != nil {
		return *t.track.Narrators
	}
	return extractNarratorsFromFilepath(t.path, bookDir, false)
}

// narratorKey is a set of narrators as one comparable string.
func narratorKey(names []string) string {
	keys := make([]string, 0, len(names))
	for _, n := range names {
		n = strings.ToLower(strings.TrimSpace(n))
		if n != "" {
			keys = append(keys, n)
		}
	}
	slices.Sort(keys)
	return strings.Join(slices.Compact(keys), "\x1f")
}

// audioGroupPlan is one audiobook File after a Scan regroups its Book
// directory: its Tracks in order, and which existing File keeps its id.
type audioGroupPlan struct {
	tracks []*diskTrack
	// file keeps its id; nil when the group becomes a new File.
	file *models.File
	// merges are the Files merged into file, with where each now starts.
	merges []audioMergePlan
	// changed is true when the File's Track list or a Track's content
	// changed, so its metadata is read again.
	changed bool
	// pinned marks a File the user split or combined, which keeps its
	// Tracks.
	pinned bool
}

type audioMergePlan struct {
	file  *models.File
	shift float64
}

// primaryPath is the path of the group's first Track, which is its File's
// path.
func (p *audioGroupPlan) primaryPath() string {
	return p.tracks[0].path
}

// trackRows returns the Tracks to store for the group, in play order.
func (p *audioGroupPlan) trackRows() []*models.FileTrack {
	rows := make([]*models.FileTrack, len(p.tracks))
	for i, t := range p.tracks {
		rows[i] = t.track
	}
	return rows
}

// planAudioGroups decides the audiobook Files of one Book directory from
// the audio files on disk and the Files that hold them now (ADR 0035). It
// makes the smallest change: a file joins the File it belongs with, Files
// that belong together merge into the one with the earliest Track, and a
// File whose Tracks no longer belong together keeps the group of its first
// Track while the rest leave for new Files. Files the user split or
// combined, and those keep reports true for, keep their Tracks, losing only
// those gone from disk. A File with no Track left on disk gets no plan; the
// scan of its path, or orphan cleanup, removes it.
func planAudioGroups(bookDir string, tracks []*diskTrack, files []*models.File, keep func(*models.File) bool) []*audioGroupPlan {
	var plans []*audioGroupPlan
	onDisk := make(map[string]*diskTrack, len(tracks))
	for _, t := range tracks {
		onDisk[t.path] = t
	}

	// Pinned Files keep what they have that's still on disk.
	pinnedPaths := map[string]bool{}
	var automatic []*models.File
	for _, f := range files {
		if !isPinnedFile(f) && (keep == nil || !keep(f)) {
			automatic = append(automatic, f)
			continue
		}
		plan := &audioGroupPlan{file: f, pinned: true}
		for _, row := range fileTrackRows(f) {
			if t, ok := onDisk[row.Filepath]; ok {
				plan.tracks = append(plan.tracks, t)
				pinnedPaths[row.Filepath] = true
				plan.changed = plan.changed || t.changed
			} else {
				plan.changed = true
			}
		}
		if len(plan.tracks) == 0 {
			continue
		}
		plans = append(plans, plan)
	}

	// Group the rest by File Type and narrators.
	type bucket struct {
		key    string
		tracks []*diskTrack
	}
	var buckets []*bucket
	byKey := map[string]*bucket{}
	for _, t := range tracks {
		if pinnedPaths[t.path] {
			continue
		}
		key := t.fileType + "\x00" + narratorKey(t.groupingNarrators(bookDir))
		b, ok := byKey[key]
		if !ok {
			b = &bucket{key: key}
			byKey[key] = b
			buckets = append(buckets, b)
		}
		b.tracks = append(b.tracks, t)
	}
	groupOf := map[string]int{}
	groups := make([][]*diskTrack, len(buckets))
	for i, b := range buckets {
		groups[i] = orderTracks(b.tracks, bookDir)
	}
	slices.SortStableFunc(groups, func(a, b []*diskTrack) int {
		return natsort.CompareFold(relativeTrackPath(a[0].path, bookDir), relativeTrackPath(b[0].path, bookDir))
	})
	for i, g := range groups {
		for _, t := range g {
			groupOf[t.path] = i
		}
	}

	// Each automatic File's home is the group of its first Track on disk.
	members := make([][]*models.File, len(groups))
	for _, f := range automatic {
		home := -1
		for _, row := range fileTrackRows(f) {
			if gi, ok := groupOf[row.Filepath]; ok {
				home = gi
				break
			}
		}
		if home < 0 {
			continue
		}
		members[home] = append(members[home], f)
	}

	for gi, g := range groups {
		index := make(map[string]int, len(g))
		for i, t := range g {
			index[t.path] = i
		}
		starts := make([]float64, len(g))
		var at float64
		for i, t := range g {
			starts[i] = at
			at += t.track.DurationSeconds
		}
		earliest := func(f *models.File) int {
			first := len(g)
			for _, row := range fileTrackRows(f) {
				if i, ok := index[row.Filepath]; ok && i < first {
					first = i
				}
			}
			return first
		}

		plan := &audioGroupPlan{tracks: g}
		ms := members[gi]
		slices.SortStableFunc(ms, func(a, b *models.File) int { return earliest(a) - earliest(b) })
		if len(ms) > 0 {
			plan.file = ms[0]
			for _, m := range ms[1:] {
				plan.merges = append(plan.merges, audioMergePlan{file: m, shift: starts[earliest(m)]})
			}
		}
		plan.changed = plan.file == nil || len(plan.merges) > 0 || !slices.Equal(trackPathsOf(g), models.TrackPaths(fileTrackRows(plan.file)))
		for _, t := range g {
			plan.changed = plan.changed || t.changed
		}
		plans = append(plans, plan)
	}
	return plans
}

// isPinnedFile reports whether the user split or combined a File, so Scans
// keep its Tracks rather than group them (ADR 0035).
func isPinnedFile(f *models.File) bool {
	return f.Grouping != models.FileGroupingAutomatic && f.Grouping != ""
}

// fileTrackRows returns a File's Tracks in play order, or its own path as
// its one Track when it has none stored yet (a File made main by its user).
func fileTrackRows(f *models.File) []*models.FileTrack {
	if f == nil {
		return nil
	}
	if len(f.Tracks) > 0 {
		rows := slices.Clone(f.Tracks)
		models.SortTracks(rows)
		return rows
	}
	return []*models.FileTrack{{Filepath: f.Filepath}}
}

func trackPathsOf(tracks []*diskTrack) []string {
	paths := make([]string, len(tracks))
	for i, t := range tracks {
		paths[i] = t.path
	}
	return paths
}

// orderTracks puts a group's files in play order: by disc and track number
// when every file has a track number, every file or none has a disc number,
// and no two share a pair; otherwise by a natural sort of the path within
// the Book directory.
func orderTracks(tracks []*diskTrack, bookDir string) []*diskTrack {
	ordered := slices.Clone(tracks)
	if byTags(ordered) {
		slices.SortStableFunc(ordered, func(a, b *diskTrack) int {
			if d := ptrValue(a.track.DiscNumber) - ptrValue(b.track.DiscNumber); d != 0 {
				return d
			}
			return *a.track.TrackNumber - *b.track.TrackNumber
		})
		return ordered
	}
	slices.SortStableFunc(ordered, func(a, b *diskTrack) int {
		return natsort.CompareFold(relativeTrackPath(a.path, bookDir), relativeTrackPath(b.path, bookDir))
	})
	return ordered
}

func byTags(tracks []*diskTrack) bool {
	if len(tracks) < 2 {
		return false
	}
	// Disc numbers count only when every Track has one, so a Track without
	// one can't be placed against those with one.
	withDiscs := tracks[0].track.DiscNumber != nil
	seen := map[[2]int]bool{}
	for _, t := range tracks {
		if t.track.TrackNumber == nil || (t.track.DiscNumber != nil) != withDiscs {
			return false
		}
		pair := [2]int{ptrValue(t.track.DiscNumber), *t.track.TrackNumber}
		if seen[pair] {
			return false
		}
		seen[pair] = true
	}
	return true
}

func relativeTrackPath(path, bookDir string) string {
	rel, err := filepath.Rel(bookDir, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(rel)
}

// leadingTrackNumberRE matches a file name's leading track number and the
// separator after it, as in "01 - ", "3. " or "12_".
var leadingTrackNumberRE = regexp.MustCompile(`^\d+\s*[-._)]*\s*`)

// organizedTrackNameRE matches a Track's name in the organized
// `Title {Narrator} - NN` pattern (fileutils.GenerateOrganizedTrackFileName),
// without its extension. Once split, such a Track is `Title - NN {Narrator}`,
// and stays so until a Combine's File is organized.
var organizedTrackNameRE = regexp.MustCompile(`^(.+) - (\d+)(?: \{[^}]*\})?$`)

// organizedTrackNumbers returns each Track's number when the Tracks of a
// File of several are named in the organized pattern, all with the same name
// before the number, as Organize file structure names them; otherwise nil.
func organizedTrackNumbers(paths []string) []int {
	if len(paths) < 2 {
		return nil
	}
	numbers := make([]int, len(paths))
	prefix := ""
	for i, p := range paths {
		name := strings.TrimSuffix(filepath.Base(p), models.FileExtensionForPath(p))
		m := organizedTrackNameRE.FindStringSubmatch(name)
		if m == nil || (i > 0 && m[1] != prefix) {
			return nil
		}
		prefix = m[1]
		n, err := strconv.Atoi(m[2])
		if err != nil {
			return nil
		}
		numbers[i] = n
	}
	return numbers
}

// trackChapterTitle names the chapter a Track without embedded chapters
// contributes: its title tag, else "Track N" when its name is an organized
// Track name (organizedNumber, 0 when it isn't), else its file name without
// the extension and leading number.
func trackChapterTitle(path, titleTag string, organizedNumber int) string {
	if t := strings.TrimSpace(titleTag); t != "" {
		return t
	}
	if organizedNumber > 0 {
		return "Track " + strconv.Itoa(organizedNumber)
	}
	name := strings.TrimSuffix(filepath.Base(path), models.FileExtensionForPath(path))
	if trimmed := strings.TrimSpace(leadingTrackNumberRE.ReplaceAllString(name, "")); trimmed != "" {
		return trimmed
	}
	return name
}

// trackStatChanged reports whether a file's size or mtime differs from its
// stored Track's, truncating mtime to seconds as SQLite stores it.
func trackStatChanged(size int64, modTime time.Time, row *models.FileTrack) bool {
	if row == nil || row.FileModifiedAt == nil {
		return true
	}
	return size != row.FilesizeBytes || !modTime.Truncate(time.Second).Equal(row.FileModifiedAt.Truncate(time.Second))
}
