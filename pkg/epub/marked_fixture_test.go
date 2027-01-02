package epub

import (
	"bytes"
	"fmt"
	"os"
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The marked EPUB, which people put on devices to compare passages by eye,
// names its chapters in its table of contents and writes the same bytes each
// time, so its document hash is the same on every machine.
func TestMarkedEPUB_NamesItsChapters(t *testing.T) {
	t.Parallel()
	path := testgen.GenerateMarkedEPUB(t, t.TempDir(), "marked.epub")
	parsed, err := Parse(path)
	require.NoError(t, err)
	assert.Equal(t, testgen.MarkedEPUBTitle, parsed.Title)
	require.Len(t, parsed.Chapters, len(testgen.MarkedEPUBChapters))
	for i, chapter := range parsed.Chapters {
		assert.Equal(t, fmt.Sprintf("%d. %s", i+1, testgen.MarkedEPUBChapters[i]), chapter.Title)
	}

	again := testgen.GenerateMarkedEPUB(t, t.TempDir(), "marked.epub")
	first, err := os.ReadFile(path)
	require.NoError(t, err)
	second, err := os.ReadFile(again)
	require.NoError(t, err)
	assert.True(t, bytes.Equal(first, second), "the same bytes each time")
}
