package filegen

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/require"
)

// The marked EPUB is loaded on real readers to compare passages, as the
// copy Shisho sends them, so it and that copy are both valid EPUBs.
func TestEPUBGenerator_MarkedFixtureIsValid(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := testgen.GenerateMarkedEPUB(t, dir, "marked.epub")
	assertEPUBCheckClean(t, src)

	dest := filepath.Join(dir, "out.epub")
	file := &models.File{FileType: models.FileTypeEPUB, Filepath: src}
	require.NoError(t, (&EPUBGenerator{}).Generate(context.Background(), src, dest, coverBook(), file))
	assertEPUBCheckClean(t, dest)
}
