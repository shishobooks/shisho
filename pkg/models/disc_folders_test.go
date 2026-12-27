package models

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsDiscFolder(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"CD1": true, "cd 2": true, "Disc 3": true, "disk_04": true, "DISC-5": true, "Disc.6": true,
		"Disc": false, "CD": false, "Discography": false, "Extras": false, "Part 1": false, "1": false,
		// The book's title, then the disc marker, as CD rips are often named.
		"Skeleton Key (Disc 05)": true, "Skeleton Key - CD1": true, "Skeleton Key [Disk 2]": true,
		"Skeleton Key Disc 3": true, "Skeleton Key (Disc 1 of 6)": true, "Skeleton Key_CD_02": true,
		"CD Collection": false, "Disc 1 Extras": false, "Abcd1": false, "Skeleton Key (Disc)": false,
	} {
		assert.Equal(t, want, IsDiscFolder(name, "Anthony Horowitz - Skeleton Key"), name)
	}
}

// A titled disc folder is one only in a folder named for its title, so an
// author's folder of CD rips stays a Book per title.
func TestIsDiscFolder_TitleMustBeInTheParentName(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, parent string
		want         bool
	}{
		{"CD1", "Anthony Horowitz", true},
		{"Skeleton Key (Disc 01)", "Skeleton Key", true},
		{"Skeleton Key (Disc 01)", "skeleton-key [Unabridged]", true},
		{"Skeleton Key (Disc 01)", "Anthony Horowitz", false},
		{"Anthony Horowitz - Skeleton Key - CD1", "Anthony Horowitz", false},
		{"Skeleton Key (Disc 01)", "", false},
	} {
		assert.Equal(t, tc.want, IsDiscFolder(tc.name, tc.parent), "%q in %q", tc.name, tc.parent)
	}
}

// An album tagged per disc, as CD rips often are, names the book without
// its disc marker.
func TestTrimDiscMarker(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"Skeleton Key (Disc 01)":     "Skeleton Key",
		"Skeleton Key - CD 2":        "Skeleton Key",
		"Skeleton Key, Disc 3":       "Skeleton Key",
		"Skeleton Key [Disk 4 of 6]": "Skeleton Key",
		"Skeleton Key CD5":           "Skeleton Key",
		" Skeleton Key ":             "Skeleton Key",
		"Skeleton Key":               "Skeleton Key",
		"Monsters, Inc. (Disc 01)":   "Monsters, Inc.",
		"Disc 1":                     "",
		"Discography":                "Discography",
		"Disc 1 Extras":              "Disc 1 Extras",
		"Abcd1":                      "Abcd1",
	} {
		assert.Equal(t, want, TrimDiscMarker(in), in)
	}
}

func TestBookAlbum(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		albums []string
		want   string
	}{
		{"no Tracks", nil, ""},
		{"one album", []string{"Dune", "Dune"}, "Dune"},
		{"each disc's album names its disc", []string{"Skeleton Key (Disc 01)", "skeleton key (Disc 02)"}, "Skeleton Key"},
		{"a disc's album beside the album it names", []string{"Monsters, Inc. (Disc 01)", "Monsters, Inc."}, "Monsters, Inc."},
		{"one disc keeps its album", []string{"Skeleton Key (Disc 01)", "Skeleton Key (Disc 01)"}, "Skeleton Key (Disc 01)"},
		{"one Track keeps its album", []string{"Skeleton Key (Disc 01)"}, "Skeleton Key (Disc 01)"},
		{"an album that's only a marker names none", []string{"Disc 1", "Disc 2"}, ""},
		{"albums that differ otherwise keep the first", []string{"Dune (Disc 1)", "Foundation (Disc 2)"}, "Dune (Disc 1)"},
		{"blank albums say nothing", []string{" Dune (Disc 1) ", "", "Dune (Disc 2)"}, "Dune"},
		{"albums that differ by spacing are one", []string{"Skeleton Key (Disc 01)", "Skeleton  Key (Disc 02)"}, "Skeleton Key"},
		{"one disc's album spaced differently keeps its marker", []string{"Skeleton Key (Disc 01)", "Skeleton  Key  (Disc 01)"}, "Skeleton Key (Disc 01)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, BookAlbum(tt.albums))
		})
	}
}
