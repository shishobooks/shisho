package books

import (
	"slices"

	"github.com/shishobooks/shisho/pkg/natsort"
)

// TrackPlayOrder is the order a Scan plays audio files in as one File's
// Tracks, as indexes into discs, tracks, and paths, which describe each
// file: by disc and track number when every file has a track number, every
// one or none has a disc number, and no two share a pair; otherwise by a
// natural sort of paths, each a file's path within its Book's folder.
// byTags says which.
func TrackPlayOrder(discs, tracks []*int, paths []string) (order []int, byTags bool) {
	order = make([]int, len(paths))
	for i := range order {
		order[i] = i
	}
	if tracksByTags(discs, tracks) {
		slices.SortStableFunc(order, func(a, b int) int {
			if d := intOr0(discs[a]) - intOr0(discs[b]); d != 0 {
				return d
			}
			return *tracks[a] - *tracks[b]
		})
		return order, true
	}
	slices.SortStableFunc(order, func(a, b int) int { return natsort.CompareFold(paths[a], paths[b]) })
	return order, false
}

func tracksByTags(discs, tracks []*int) bool {
	if len(tracks) < 2 {
		return false
	}
	// Disc numbers count only when every Track has one, so a Track without
	// one can't be placed against those with one.
	withDiscs := discs[0] != nil
	seen := map[[2]int]bool{}
	for i, track := range tracks {
		if track == nil || (discs[i] != nil) != withDiscs {
			return false
		}
		pair := [2]int{intOr0(discs[i]), *track}
		if seen[pair] {
			return false
		}
		seen[pair] = true
	}
	return true
}

func intOr0(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}
