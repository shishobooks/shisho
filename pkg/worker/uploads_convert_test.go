package worker

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sameNameComic repacks a comic archive as a CBZ of the source's own name,
// as a converter may for a .cbz that is really a RAR.
const sameNameComic = `var plugin = (function () {
  return {
    inputConverter: {
      convert: function (ctx) {
        var name = ctx.sourcePath.substring(ctx.sourcePath.lastIndexOf("/") + 1);
        var pages = shisho.fs.tempDir() + "/pages";
        shisho.archive.extract(ctx.sourcePath, pages);
        var targetPath = ctx.targetDir + "/" + name;
        shisho.archive.createZip(pages, targetPath);
        return { success: true, targetPath: targetPath };
      },
    },
  };
})();`

func comicManifest(id, mimeTypes string) string {
	return `{
  "manifestVersion": 1,
  "id": "` + id + `",
  "name": "` + id + `",
  "version": "1.0.0",
  "capabilities": {
    "inputConverter": {
      "sourceTypes": ["cbr", "cbz"],
      "mimeTypes": [` + mimeTypes + `],
      "targetType": "cbz",
      "replacesSource": true
    }
  }
}`
}

func TestConvertUpload_KeepsOutputOfTheSourcesName(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installPlugin("same-name", comicManifest("same-name", `"application/vnd.rar"`), sameNameComic)
	libraryID := e.listLibraryIDs()[0]

	// As an Upload converts it: the source in a folder of its own, and the
	// output put in that folder too.
	work := t.TempDir()
	source := testgen.WriteRARFixture(t, testgen.RAR5Comic, work, "Comic.cbz")
	output, by, err := e.worker.ConvertUpload(context.Background(), libraryID, source, work)
	require.NoError(t, err)
	require.NotEmpty(t, output)
	assert.NotEqual(t, source, output)
	assert.Equal(t, "Comic.cbz", filepath.Base(output))
	assert.Equal(t, convertTestScope+"/same-name", by)
	_, err = os.Stat(source)
	assert.NoError(t, err, "the source stays")
}

func TestUploadConverters_OffersAMisnamedFileOnlyToConvertersThatReadIt(t *testing.T) {
	t.Parallel()
	e := newConvertEnv(t)
	e.installPlugin("reads-zip", comicManifest("reads-zip", `"application/zip"`), sameNameComic)
	e.installPlugin("reads-rar", comicManifest("reads-rar", `"application/vnd.rar"`), sameNameComic)
	libraryID := e.listLibraryIDs()[0]
	dir := t.TempDir()

	rar := testgen.WriteRARFixture(t, testgen.RAR5Comic, dir, "held-rar")
	names, err := e.worker.UploadConverters(context.Background(), libraryID, "Comic.cbz", rar)
	require.NoError(t, err)
	assert.Equal(t, []string{convertTestScope + "/reads-rar"}, names)

	// A .cbz that is a CBZ needs no converter.
	zip := testgen.GenerateCBZ(t, dir, "held-zip.cbz", testgen.CBZOptions{Title: "Comic", PageCount: 1})
	names, err = e.worker.UploadConverters(context.Background(), libraryID, "Comic.cbz", zip)
	require.NoError(t, err)
	assert.Empty(t, names)

	// A file that can't be read isn't one no converter reads.
	_, err = e.worker.UploadConverters(context.Background(), libraryID, "Comic.cbz", filepath.Join(dir, "gone"))
	require.Error(t, err)

	// A CBR goes to both, as in a Scan.
	names, err = e.worker.UploadConverters(context.Background(), libraryID, "Comic.cbr", rar)
	require.NoError(t, err)
	assert.Equal(t, []string{convertTestScope + "/reads-zip", convertTestScope + "/reads-rar"}, names)
}
