package fileutils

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

func TestAudioBookDir(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "/lib/Book", AudioBookDir("/lib/Book/01.mp3", nil))
	assert.Equal(t, "/lib/Book", AudioBookDir("/lib/Book/CD1/01.mp3", nil))
	assert.Equal(t, "/lib/Book/Extras", AudioBookDir("/lib/Book/Extras/01.mp3", nil))
	// A disc folder right in a library root holds a Book of its own.
	assert.Equal(t, "/lib/CD1", AudioBookDir("/lib/CD1/01.mp3", []string{"/lib"}))
}
