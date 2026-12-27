package uploads

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestGroupTracks(t *testing.T) {
	t.Parallel()
	mp3 := func(folder, album string, narrators ...string) trackInfo {
		return trackInfo{fileType: "mp3", folder: folder, album: album, narrators: narrators}
	}
	tests := []struct {
		name   string
		tracks []trackInfo
		want   []int
	}{
		{
			name:   "one folder of untagged files is one audiobook",
			tracks: []trackInfo{mp3("Dune", ""), mp3("Dune", ""), mp3("Dune", "")},
			want:   []int{0, 0, 0},
		},
		{
			name:   "files chosen on their own share an album tag",
			tracks: []trackInfo{mp3("", "Dune"), mp3("", "Dune"), mp3("", "dune ")},
			want:   []int{0, 0, 0},
		},
		{
			name:   "files chosen on their own with no album stay apart",
			tracks: []trackInfo{mp3("", ""), mp3("", "")},
			want:   []int{0, 1},
		},
		{
			name:   "an album tag joins files across folders",
			tracks: []trackInfo{mp3("A", "Dune"), mp3("B", "Dune")},
			want:   []int{0, 0},
		},
		{
			name:   "disc folders count as their parent",
			tracks: []trackInfo{mp3("Dune/CD 1", ""), mp3("Dune/CD 2", ""), mp3("Dune/Disc 3", "")},
			want:   []int{0, 0, 0},
		},
		{
			name:   "a disc folder chosen alone is its own folder",
			tracks: []trackInfo{mp3("CD 1", ""), mp3("CD 1", "")},
			want:   []int{0, 0},
		},
		{
			name:   "a folder never joins files whose album tags disagree",
			tracks: []trackInfo{mp3("Narrated", "Dune", "Scott Brick"), mp3("Narrated", "Foundation", "Scott Brick"), mp3("Narrated", "Dune", "Scott Brick")},
			want:   []int{0, 1, 0},
		},
		{
			name:   "album tags that differ only by a disc marker are one album",
			tracks: []trackInfo{mp3("Skeleton Key/Skeleton Key (Disc 01)", "Skeleton Key (Disc 01)"), mp3("Skeleton Key/Skeleton Key (Disc 02)", "Skeleton Key (Disc 02)")},
			want:   []int{0, 0},
		},
		{
			name:   "an album tag with a disc marker joins the same album without one",
			tracks: []trackInfo{mp3("", "Monsters, Inc. (Disc 01)"), mp3("", "Monsters, Inc.")},
			want:   []int{0, 0},
		},
		{
			name:   "files chosen on their own join across disc markers in their album tags",
			tracks: []trackInfo{mp3("", "Dune - CD1"), mp3("", "Dune - CD2"), mp3("", "Dune")},
			want:   []int{0, 0, 0},
		},
		{
			name:   "album tags that differ by a disc marker don't join disc folders chosen without their parent",
			tracks: []trackInfo{mp3("Disc 1", "Skeleton Key (Disc 01)"), mp3("Disc 2", "Skeleton Key (Disc 02)")},
			want:   []int{0, 1},
		},
		{
			name:   "album tags that differ by a disc marker don't join folders that are Books of their own",
			tracks: []trackInfo{mp3("Anthony Horowitz/Skeleton Key (Disc 01)", "Skeleton Key (Disc 01)"), mp3("Anthony Horowitz/Skeleton Key (Disc 02)", "Skeleton Key (Disc 02)")},
			want:   []int{0, 1},
		},
		{
			name:   "an album tag joins its folder's tags that differ by a disc marker",
			tracks: []trackInfo{mp3("Dune", "Dune (Disc 1)"), mp3("Dune", "Dune (Disc 2)"), mp3("Dune", "")},
			want:   []int{0, 0, 0},
		},
		{
			name:   "untagged files join the one album of their folder",
			tracks: []trackInfo{mp3("Dune", "Dune"), mp3("Dune", "")},
			want:   []int{0, 0},
		},
		{
			name:   "untagged files beside two albums stay apart from both",
			tracks: []trackInfo{mp3("Mixed", "Dune"), mp3("Mixed", "Foundation"), mp3("Mixed", ""), mp3("Mixed", "")},
			want:   []int{0, 1, 2, 2},
		},
		{
			name:   "different narrators are different recordings",
			tracks: []trackInfo{mp3("Dune", "", "Scott Brick"), mp3("Dune", "", "Simon Vance"), mp3("Dune", "", "scott brick")},
			want:   []int{0, 1, 0},
		},
		{
			name:   "different File Types are different Files",
			tracks: []trackInfo{mp3("Dune", "Dune"), {fileType: "m4b", folder: "Dune", album: "Dune"}},
			want:   []int{0, 1},
		},
		{
			name:   "narrators in another order are the same",
			tracks: []trackInfo{mp3("", "Dune", "A", "B"), mp3("", "Dune", "B", "A")},
			want:   []int{0, 0},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, groupTracks(tt.tracks))
		})
	}
}

func TestOrderTracks(t *testing.T) {
	t.Parallel()
	n := func(v int) *int { return &v }
	tests := []struct {
		name     string
		tracks   []trackInfo
		want     []int
		numbered bool
	}{
		{
			name: "track numbers order the Tracks",
			tracks: []trackInfo{
				{name: "b.mp3", track: n(2)}, {name: "a.mp3", track: n(3)}, {name: "c.mp3", track: n(1)},
			},
			want:     []int{2, 0, 1},
			numbered: true,
		},
		{
			name: "disc then track numbers",
			tracks: []trackInfo{
				{name: "x", disc: n(2), track: n(1)}, {name: "y", disc: n(1), track: n(2)}, {name: "z", disc: n(1), track: n(1)},
			},
			want:     []int{2, 1, 0},
			numbered: true,
		},
		{
			name: "repeated track numbers fall back to the names",
			tracks: []trackInfo{
				{name: "02.mp3", track: n(1)}, {name: "01.mp3", track: n(1)},
			},
			want:     []int{1, 0},
			numbered: true,
		},
		{
			name: "names in natural order",
			tracks: []trackInfo{
				{name: "Chapter 10.mp3"}, {name: "Chapter 2.mp3"}, {name: "Chapter 1.mp3"},
			},
			want:     []int{2, 1, 0},
			numbered: true,
		},
		{
			name: "disc folders come before the name",
			tracks: []trackInfo{
				{folder: "Dune/CD 2", name: "01.mp3"}, {folder: "Dune/CD 1", name: "02.mp3"}, {folder: "Dune/CD 1", name: "01.mp3"},
			},
			want:     []int{2, 1, 0},
			numbered: true,
		},
		{
			name: "a name without a number doesn't say its place",
			tracks: []trackInfo{
				{name: "Opening.mp3"}, {name: "Chapter 1.mp3"},
			},
			want:     []int{1, 0},
			numbered: false,
		},
		{
			name: "names whose numbers repeat don't say their place",
			tracks: []trackInfo{
				{name: "Part 1 - a.mp3"}, {name: "Part 1 - b.mp3"},
			},
			want:     []int{0, 1},
			numbered: false,
		},
		{
			name:     "one Track needs no order",
			tracks:   []trackInfo{{name: "Dune.m4b"}},
			want:     []int{0},
			numbered: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			order, numbered := orderTracks(tt.tracks)
			assert.Equal(t, tt.want, order)
			assert.Equal(t, tt.numbered, numbered)
		})
	}
}
