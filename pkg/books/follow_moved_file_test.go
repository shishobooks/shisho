package books

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeFiles(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(filepath.Base(path)), 0o644))
	}
}

func TestFollowMovedFile(t *testing.T) {
	t.Parallel()
	cover := "Old.epub.cover.png"

	t.Run("a folder renamed with its file takes them from under the old name", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		newPath := filepath.Join(root, "B", "New.epub")
		writeFiles(t, newPath, filepath.Join(root, "B", cover), filepath.Join(root, "B", "Old.epub.metadata.json"))
		file := &models.File{Filepath: filepath.Join(root, "A", "Old.epub"), CoverImageFilename: &cover}

		got, _ := followMovedFile(context.Background(), file, newPath)

		require.NotNil(t, got)
		assert.Equal(t, "New.epub.cover.png", *got)
		assert.FileExists(t, filepath.Join(root, "B", "New.epub.cover.png"))
		assert.FileExists(t, newPath+".metadata.json")
	})

	t.Run("an old name in a folder that still exists belongs to another file", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		newPath := filepath.Join(root, "B", "New.epub")
		other := filepath.Join(root, "B", cover)
		writeFiles(t, filepath.Join(root, "A", "Kept.epub"), newPath, other)
		file := &models.File{Filepath: filepath.Join(root, "A", "Old.epub"), CoverImageFilename: &cover}

		got, _ := followMovedFile(context.Background(), file, newPath)

		assert.Equal(t, cover, *got)
		assert.FileExists(t, other)
		assert.NoFileExists(t, filepath.Join(root, "B", "New.epub.cover.png"))
	})

	t.Run("a cover name another file holds is left alone", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		newPath := filepath.Join(dir, "New.epub")
		writeFiles(t, newPath, filepath.Join(dir, cover), filepath.Join(dir, "New.epub.cover.png"))
		file := &models.File{Filepath: filepath.Join(dir, "Old.epub"), CoverImageFilename: &cover}

		got, _ := followMovedFile(context.Background(), file, newPath)

		assert.Equal(t, cover, *got)
		assert.FileExists(t, filepath.Join(dir, cover))
	})

	t.Run("undo moves them back", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		newPath := filepath.Join(dir, "New.epub")
		oldCover, oldSidecar := filepath.Join(dir, cover), filepath.Join(dir, "Old.epub.metadata.json")
		writeFiles(t, newPath, oldCover, oldSidecar)
		file := &models.File{Filepath: filepath.Join(dir, "Old.epub"), CoverImageFilename: &cover}

		_, undo := followMovedFile(context.Background(), file, newPath)
		require.FileExists(t, filepath.Join(dir, "New.epub.cover.png"))
		undo()

		assert.FileExists(t, oldCover)
		assert.FileExists(t, oldSidecar)
		assert.NoFileExists(t, filepath.Join(dir, "New.epub.cover.png"))
		assert.NoFileExists(t, newPath+".metadata.json")
	})
}
