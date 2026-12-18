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

// nobodyElse is a cover check for which no other File names the cover.
func nobodyElse(string) bool { return false }

func TestFollowMovedFile(t *testing.T) {
	t.Parallel()
	cover := "Old.epub.cover.png"

	t.Run("a folder renamed with its file takes them from under the old name", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		newPath := filepath.Join(root, "B", "New.epub")
		writeFiles(t, newPath, filepath.Join(root, "B", cover), filepath.Join(root, "B", "Old.epub.metadata.json"))
		file := &models.File{Filepath: filepath.Join(root, "A", "Old.epub"), CoverImageFilename: &cover}

		got, _ := followMovedFile(context.Background(), file, newPath, nobodyElse)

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

		got, _ := followMovedFile(context.Background(), file, newPath, nobodyElse)

		assert.Nil(t, got, "the old name in the new folder is another file's cover")
		assert.FileExists(t, other)
		assert.NoFileExists(t, filepath.Join(root, "B", "New.epub.cover.png"))
	})

	t.Run("a cover already at the new name is kept, and the old one left", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		newPath := filepath.Join(dir, "New.epub")
		writeFiles(t, newPath, filepath.Join(dir, cover), filepath.Join(dir, "New.epub.cover.png"))
		file := &models.File{Filepath: filepath.Join(dir, "Old.epub"), CoverImageFilename: &cover}

		got, _ := followMovedFile(context.Background(), file, newPath, nobodyElse)

		require.NotNil(t, got)
		assert.Equal(t, "New.epub.cover.png", *got)
		assert.FileExists(t, filepath.Join(dir, cover))
	})

	t.Run("undo moves them back", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		newPath := filepath.Join(dir, "New.epub")
		oldCover, oldSidecar := filepath.Join(dir, cover), filepath.Join(dir, "Old.epub.metadata.json")
		writeFiles(t, newPath, oldCover, oldSidecar)
		file := &models.File{Filepath: filepath.Join(dir, "Old.epub"), CoverImageFilename: &cover}

		_, undo := followMovedFile(context.Background(), file, newPath, nobodyElse)
		require.FileExists(t, filepath.Join(dir, "New.epub.cover.png"))
		undo()

		assert.FileExists(t, oldCover)
		assert.FileExists(t, oldSidecar)
		assert.NoFileExists(t, filepath.Join(dir, "New.epub.cover.png"))
		assert.NoFileExists(t, newPath+".metadata.json")
	})
	t.Run("a file still at its old path was copied, so nothing moves", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		oldPath, newPath := filepath.Join(dir, "Old.epub"), filepath.Join(dir, "New.epub")
		writeFiles(t, oldPath, newPath, filepath.Join(dir, cover), oldPath+".metadata.json")
		file := &models.File{Filepath: oldPath, CoverImageFilename: &cover}

		got, _ := followMovedFile(context.Background(), file, newPath, nobodyElse)

		assert.Equal(t, cover, *got)
		assert.FileExists(t, filepath.Join(dir, cover))
		assert.FileExists(t, oldPath+".metadata.json")
		assert.NoFileExists(t, newPath+".metadata.json")
	})

	t.Run("a file of the old name in the new folder keeps its own", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		b := filepath.Join(root, "B")
		newPath := filepath.Join(b, "Old 2.epub")
		writeFiles(t, filepath.Join(b, "Old.epub"), newPath, filepath.Join(b, cover), filepath.Join(b, "Old.epub.metadata.json"))
		file := &models.File{Filepath: filepath.Join(root, "A", "Old.epub"), CoverImageFilename: &cover}

		got, _ := followMovedFile(context.Background(), file, newPath, nobodyElse)

		assert.Nil(t, got, "the old name in the new folder is another file's cover")
		assert.FileExists(t, filepath.Join(b, cover))
		assert.FileExists(t, filepath.Join(b, "Old.epub.metadata.json"))
		assert.NoFileExists(t, newPath+".metadata.json")
	})

	t.Run("a cover already at the new name is taken as the File's", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		newPath := filepath.Join(dir, "New.epub")
		writeFiles(t, newPath, filepath.Join(dir, "New.epub.cover.png"))
		file := &models.File{Filepath: filepath.Join(dir, "Old.epub"), CoverImageFilename: &cover}

		got, _ := followMovedFile(context.Background(), file, newPath, nobodyElse)

		require.NotNil(t, got)
		assert.Equal(t, "New.epub.cover.png", *got)
	})

	t.Run("a cover another File names is copied, and undo removes the copy", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		newPath := filepath.Join(dir, "New.epub")
		oldCover := filepath.Join(dir, cover)
		writeFiles(t, newPath, oldCover)
		file := &models.File{Filepath: filepath.Join(dir, "Old.epub"), CoverImageFilename: &cover}
		var askedAbout string
		named := func(dir string) bool { askedAbout = dir; return true }

		got, undo := followMovedFile(context.Background(), file, newPath, named)

		assert.Equal(t, dir, askedAbout)
		require.NotNil(t, got)
		assert.Equal(t, "New.epub.cover.png", *got)
		assert.FileExists(t, oldCover)
		assert.FileExists(t, filepath.Join(dir, "New.epub.cover.png"))
		undo()
		assert.FileExists(t, oldCover)
		assert.NoFileExists(t, filepath.Join(dir, "New.epub.cover.png"))
	})
	t.Run("undo leaves a cover written over the copy", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		newPath := filepath.Join(dir, "New.epub")
		writeFiles(t, newPath, filepath.Join(dir, cover))
		file := &models.File{Filepath: filepath.Join(dir, "Old.epub"), CoverImageFilename: &cover}
		named := func(string) bool { return true }

		_, undo := followMovedFile(context.Background(), file, newPath, named)
		copied := filepath.Join(dir, "New.epub.cover.png")
		require.NoError(t, os.Remove(copied))
		require.NoError(t, os.WriteFile(copied, []byte("someone else's"), 0o644))
		undo()

		assert.FileExists(t, copied)
	})
}
