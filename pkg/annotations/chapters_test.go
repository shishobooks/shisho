package annotations

import (
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
)

// An audiobook Bookmark at a chapter's start is in that chapter, counted in
// seconds as the player counts them.
func TestTimeChapterAtAChaptersStart(t *testing.T) {
	t.Parallel()
	ms := func(n int64) *int64 { return &n }
	list := []*models.Chapter{
		{Title: "One", StartTimestampMs: ms(0)},
		{Title: "Two", StartTimestampMs: ms(1001)},
	}
	assert.Equal(t, ptr("Two"), timeChapter(list, 1.001))
	assert.Equal(t, ptr("One"), timeChapter(list, 1.0))
}
