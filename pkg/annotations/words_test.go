package annotations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// A Bookmark's text stops at a whole word only where it would end inside
// one, and only in writing that puts spaces between words. The two parts
// always join back into the text as the book has it.
func TestWholeWords(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, text, after, kept string
	}{
		{"inside a word", "The sea was ca", "lm. The gulls", "The sea was"},
		{"at a space", "The sea was", " calm.", "The sea was"},
		{"after a space", "The sea was ", "calm.", "The sea was"},
		{"before punctuation", "Nobody spoke", ". The sea", "Nobody spoke"},
		{"before a closing quote", "he said", "’ and left", "he said"},
		{"at the end of the text", "The sea was calm.", "", "The sea was calm."},
		{"one long word", "Pneumonoultramicroscopic", "silicovolcanoconiosis", "Pneumonoultramicroscopic"},
		{"writing without spaces", "第一章 彼は海を見ていた", "。波は静かだった", "第一章 彼は海を見ていた"},
		{"a word between characters", "Python を使う方法を学", "ぶ", "Python を使う方法を学"},
		{"half the characters, not the bytes", strings.Repeat("海", 40) + " " + strings.Repeat("a", 79), "b",
			strings.Repeat("海", 40) + " " + strings.Repeat("a", 79)},
		{"most of it in one word", "A Pneumonoultramicroscopicsilico", "volcanoconiosis", "A Pneumonoultramicroscopicsilico"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			kept, rest := wholeWords(tc.text, tc.after)
			assert.Equal(t, tc.kept, kept)
			assert.Equal(t, tc.text+tc.after, kept+rest)
		})
	}
}
