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
		assert.Equal(t, want, IsDiscFolder(name), name)
	}
}
