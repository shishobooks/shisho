package filegen_test

import (
	"context"
	"io"
	"path/filepath"
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/filegen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/require"
)

// chainSamples returns a sample file of every File Type a Conversion
// starts from. The audio Conversions need ffmpeg, which makes the M4B, and
// reach nothing without it.
func chainSamples(t *testing.T) map[string]string {
	t.Helper()
	dir := t.TempDir()
	samples := map[string]string{
		models.FileTypeEPUB:  testgen.GenerateEPUB(t, dir, "book.epub", testgen.EPUBOptions{Title: "Book"}),
		models.FileTypeCBZ:   testgen.GenerateCBZ(t, dir, "book.cbz", testgen.CBZOptions{Title: "Book"}),
		models.FileTypeKePub: testgen.GenerateEPUB(t, dir, "book.kepub.epub", testgen.EPUBOptions{Title: "Book", KoboMarkup: true}),
		models.FileTypeAZW3:  testgen.GenerateMOBI(t, dir, "book.azw3", testgen.KF8Sample(testgen.MOBIKindKF8)),
		models.FileTypeMOBI:  testgen.GenerateMOBI(t, dir, "book.mobi", testgen.KF8Sample(testgen.MOBIKindCombo)),
	}
	if testgen.FFmpegAvailable() {
		samples[models.FileTypeMP3], _ = writeSourceMP3(t, dir, "book.mp3", nil, 100)
		samples[models.FileTypeM4B] = testgen.GenerateM4B(t, dir, "book.m4b", testgen.M4BOptions{Duration: 2})
	}
	return samples
}

// chainFile is a main File of fileType at path, as a Scan stores it: an
// audiobook File is one Track.
func chainFile(fileType, path string) *models.File {
	file := &models.File{FileType: fileType, FileRole: models.FileRoleMain, Filepath: path}
	if models.IsAudiobookFileType(fileType) {
		file.Tracks = []*models.FileTrack{{SortOrder: 1, Filepath: path}}
	}
	return file
}

// Every File Type a File is offered as can be delivered: a chain the graph
// finds but whose steps cannot feed each other would be offered in the
// download menu and fail every download.
func TestReachableFileTypes_EveryChainRuns(t *testing.T) {
	t.Parallel()
	samples := chainSamples(t)
	for _, fileType := range models.BuiltInFileTypes {
		for _, to := range models.ReachableFileTypes(fileType)[1:] {
			t.Run(fileType+" to "+to, func(t *testing.T) {
				t.Parallel()
				sample, ok := samples[fileType]
				require.True(t, ok, "add a %s sample: it now reaches %s", fileType, to)
				gen, err := filegen.GeneratorFor(fileType, to)
				require.NoError(t, err)
				book, file := &models.Book{Title: "Book"}, chainFile(fileType, sample)
				sg, ok := gen.(filegen.StreamGenerator)
				if !ok {
					// A File Type that can't stream is built in full.
					require.NoError(t, gen.Generate(context.Background(), sample, filepath.Join(t.TempDir(), "out."+to), book, file))
					return
				}
				src, err := filegen.OpenSource(sample)
				require.NoError(t, err)
				defer src.Close()
				prepared, err := sg.Prepare(context.Background(), src, book, file)
				require.NoError(t, err)
				require.NoError(t, prepared.Write(context.Background(), io.Discard))
			})
		}
	}
}
