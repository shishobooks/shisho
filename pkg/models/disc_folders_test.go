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
	} {
		assert.Equal(t, want, IsDiscFolder(name), name)
	}
}
