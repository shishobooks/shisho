package fileutils

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAudioBookDir(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "/lib/Book", AudioBookDir("/lib/Book/01.mp3", nil))
	assert.Equal(t, "/lib/Book", AudioBookDir("/lib/Book/CD1/01.mp3", nil))
	assert.Equal(t, "/lib/Book/Extras", AudioBookDir("/lib/Book/Extras/01.mp3", nil))
	// A disc folder right in a library root holds a Book of its own.
	assert.Equal(t, "/lib/CD1", AudioBookDir("/lib/CD1/01.mp3", []string{"/lib"}))
}
