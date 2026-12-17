package filegen_test

import (
	"testing"

	"github.com/robinjoseph08/golib/pointerutil"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Chapters the user deleted stay out of a download. A player reads them
// from the source's chapter track as well as its Nero list, so both go, and
// the audio after a smaller index still plays.
func TestM4BGenerator_ClearedChaptersStayCleared(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	for name, faststart := range map[string]bool{"mdat first": false, "faststart": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srcPath := testgen.GenerateM4B(t, t.TempDir(), "source.m4b", testgen.M4BOptions{
				Duration: 3, Faststart: faststart,
				Chapters: []testgen.M4BChapter{{Title: "Source One", Start: 0}, {Title: "Source Two", Start: 2}},
			})
			require.Len(t, probeChapters(t, srcPath), 2)
			file := &models.File{
				FileType: models.FileTypeM4B, FileRole: models.FileRoleMain, Filepath: srcPath,
				ChapterSource: pointerutil.String(models.DataSourceManual),
			}

			out := writeOutput(t, "out.m4b", generateToBytes(t, models.FileTypeM4B, srcPath, &models.Book{Title: "T"}, file))
			meta, err := mp4.ParseFull(out)
			require.NoError(t, err)
			assert.Empty(t, meta.Chapters)
			assert.Empty(t, probeChapters(t, out))
			assertDecodesCleanly(t, out)
		})
	}
}
