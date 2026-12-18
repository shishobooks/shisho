package main

import (
	"testing"

	"github.com/shishobooks/shisho/internal/audiblesample"
	"github.com/stretchr/testify/assert"
)

// The sample Audible exports the QA server writes find their Books there:
// each Book they're meant to match is an audiobook the QA server seeds, by
// the same title and author.
func TestAudibleSampleMatchesTheQAServersAudiobooks(t *testing.T) {
	t.Parallel()
	audiobooks := map[string]string{}
	for _, f := range append(append([]Fixture{}, fixtures...), qaFixtures...) {
		if f.FileType == "m4b" || f.FileType == "mp3" {
			audiobooks[f.Title] = f.Author
		}
	}
	for _, b := range audiblesample.Books {
		author, ok := audiobooks[b.Title]
		if assert.True(t, ok, "%s isn't an audiobook the QA server seeds", b.Title) {
			assert.Equal(t, author, b.Author, b.Title)
		}
	}
}
