package books

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/fileutils"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// addNarrator gives file a narrator.
func addNarrator(t *testing.T, db *bun.DB, file *models.File, name string) {
	t.Helper()
	ctx := context.Background()
	person := &models.Person{LibraryID: file.LibraryID, Name: name, SortName: name}
	_, err := db.NewInsert().Model(person).Exec(ctx)
	require.NoError(t, err)
	_, err = db.NewInsert().Model(&models.Narrator{FileID: file.ID, PersonID: person.ID, SortOrder: 1}).Exec(ctx)
	require.NoError(t, err)
}

func setCover(t *testing.T, db *bun.DB, file *models.File, name string) {
	t.Helper()
	mime := "image/jpeg"
	file.CoverImageFilename = &name
	file.CoverMimeType = &mime
	_, err := db.NewUpdate().Model(file).Column("cover_image_filename", "cover_mime_type").WherePK().Exec(context.Background())
	require.NoError(t, err)
}

func organizeBook(t *testing.T, db *bun.DB, bookID int) {
	t.Helper()
	svc := NewService(db, appsettings.NewService(db))
	book, err := svc.RetrieveBook(context.Background(), RetrieveBookOptions{ID: &bookID})
	require.NoError(t, err)
	require.NoError(t, svc.OrganizeBookFiles(context.Background(), book))
}

func storedFile(t *testing.T, db *bun.DB, id int) *models.File {
	t.Helper()
	var f models.File
	require.NoError(t, db.NewSelect().Model(&f).Where("id = ?", id).Scan(context.Background()))
	return &f
}

// A single-Track MP3 is named like an M4B: its title and narrator.
func TestOrganizeBookFiles_SingleTrackMP3TakesNarratorNaming(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	_, book, bookDir := organizedAudioBook(t, db)
	file := setupTrackFile(t, db, book, models.FileTypeMP3, testTrack{"whatever.mp3", "mp3"})
	addNarrator(t, db, file, "Nan Narrator")

	organizeBook(t, db, book.ID)

	want := filepath.Join(filepath.Dir(bookDir), "[Ann Author] The Title", "The Title {Nan Narrator}.mp3")
	assert.FileExists(t, want)
	assert.Equal(t, want, storedFile(t, db, file.ID).Filepath)
	assert.Equal(t, []string{want}, trackPathsOf(t, db, file.ID))
}

// The Tracks of a multi-Track File are renamed `Title {Narrator} - NN` in
// play order, padded to the Track count, straight into the Book folder. The
// disc folders they leave are removed, and the cover and Sidecar follow the
// first Track.
func TestOrganizeBookFiles_MultiTrackRenamesAndFlattens(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	_, book, bookDir := organizedAudioBook(t, db)
	file := setupTrackFile(t, db, book, models.FileTypeMP3,
		testTrack{"CD 1/b.mp3", "one"},
		testTrack{"CD 1/a.mp3", "two"},
		testTrack{"CD 2/01.mp3", "three"},
	)
	addNarrator(t, db, file, "Nan Narrator")
	testgen.WriteFile(t, filepath.Join(bookDir, "CD 1"), "b.mp3.cover.jpg", []byte("cover"))
	testgen.WriteFile(t, filepath.Join(bookDir, "CD 1"), "b.mp3.metadata.json", []byte("{}"))
	setCover(t, db, file, "b.mp3.cover.jpg")
	require.NoError(t, os.WriteFile(filepath.Join(bookDir, "CD 2", ".DS_Store"), nil, 0o644))

	organizeBook(t, db, book.ID)

	folder := filepath.Join(filepath.Dir(bookDir), "[Ann Author] The Title")
	want := []string{
		filepath.Join(folder, "The Title {Nan Narrator} - 01.mp3"),
		filepath.Join(folder, "The Title {Nan Narrator} - 02.mp3"),
		filepath.Join(folder, "The Title {Nan Narrator} - 03.mp3"),
	}
	assert.Equal(t, want, trackPathsOf(t, db, file.ID))
	for i, content := range []string{"one", "two", "three"} {
		data, err := os.ReadFile(want[i])
		require.NoError(t, err)
		assert.Equal(t, content, string(data), "Track %d keeps its place", i+1)
	}
	stored := storedFile(t, db, file.ID)
	assert.Equal(t, want[0], stored.Filepath)
	require.NotNil(t, stored.CoverImageFilename)
	assert.Equal(t, "The Title {Nan Narrator} - 01.mp3.cover.jpg", *stored.CoverImageFilename)
	assert.FileExists(t, want[0]+".cover.jpg")
	assert.FileExists(t, want[0]+".metadata.json")
	assertGone(t, filepath.Join(folder, "CD 1"))
	assertGone(t, filepath.Join(folder, "CD 2"))
}

// With ten or more Tracks, the numbers are padded to the Track count.
func TestOrganizeBookFiles_MultiTrackPadsToTheTrackCount(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	_, book, bookDir := organizedAudioBook(t, db)
	tracks := make([]testTrack, 0, 100)
	for i := range 100 {
		tracks = append(tracks, testTrack{fmt.Sprintf("track %d.mp3", i+1), "x"})
	}
	file := setupTrackFile(t, db, book, models.FileTypeMP3, tracks...)

	organizeBook(t, db, book.ID)

	folder := filepath.Join(filepath.Dir(bookDir), "[Ann Author] The Title")
	paths := trackPathsOf(t, db, file.ID)
	require.Len(t, paths, 100)
	assert.Equal(t, filepath.Join(folder, "The Title - 001.mp3"), paths[0])
	assert.Equal(t, filepath.Join(folder, "The Title - 100.mp3"), paths[99])
}

// Tracks whose order changed trade names without one overwriting another.
func TestOrganizeBookFiles_MultiTrackTradesNames(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	_, book, bookDir := organizedAudioBook(t, db)
	// Already organized, but the Track at "- 02" now plays first.
	file := setupTrackFile(t, db, book, models.FileTypeMP3,
		testTrack{"The Title - 02.mp3", "first"},
		testTrack{"The Title - 01.mp3", "second"},
	)
	// The folder is already organized too, so only the Tracks move.
	folder := filepath.Join(filepath.Dir(bookDir), "[Ann Author] The Title")
	require.NoError(t, os.Rename(bookDir, folder))
	_, err := db.NewUpdate().Model((*models.Book)(nil)).Set("filepath = ?", folder).Where("id = ?", book.ID).Exec(context.Background())
	require.NoError(t, err)
	_, err = db.NewUpdate().Model((*models.FileTrack)(nil)).
		Set("filepath = replace(filepath, ?, ?)", bookDir, folder).Where("file_id = ?", file.ID).Exec(context.Background())
	require.NoError(t, err)
	_, err = db.NewUpdate().Model((*models.File)(nil)).
		Set("filepath = replace(filepath, ?, ?)", bookDir, folder).Where("id = ?", file.ID).Exec(context.Background())
	require.NoError(t, err)

	// Each Track came out of a converter, whose record follows its output.
	_, err = db.ExecContext(context.Background(), `INSERT INTO plugins (scope, id, name, version) VALUES ('library', 'converter', 'Converter', '1.0.0')`)
	require.NoError(t, err)
	for _, name := range []string{"The Title - 02.mp3", "The Title - 01.mp3"} {
		output := filepath.Join(folder, name)
		_, err = db.NewInsert().Model(&models.PluginConversion{
			Scope: "library", PluginID: "converter", SourcePath: output + ".src", SourceModifiedAt: time.Now(),
			Outcome: models.PluginConversionConverted, OutputPath: &output,
		}).Exec(context.Background())
		require.NoError(t, err)
	}

	organizeBook(t, db, book.ID)

	paths := trackPathsOf(t, db, file.ID)
	assert.Equal(t, []string{filepath.Join(folder, "The Title - 01.mp3"), filepath.Join(folder, "The Title - 02.mp3")}, paths)
	for i, content := range []string{"first", "second"} {
		data, err := os.ReadFile(paths[i])
		require.NoError(t, err)
		assert.Equal(t, content, string(data))
	}
	var conversions []*models.PluginConversion
	require.NoError(t, db.NewSelect().Model(&conversions).Order("source_path").Scan(context.Background()))
	require.Len(t, conversions, 2)
	outputs := map[string]string{}
	for _, c := range conversions {
		require.NotNil(t, c.OutputPath)
		outputs[filepath.Base(c.SourcePath)] = filepath.Base(*c.OutputPath)
	}
	assert.Equal(t, map[string]string{
		"The Title - 02.mp3.src": "The Title - 01.mp3",
		"The Title - 01.mp3.src": "The Title - 02.mp3",
	}, outputs, "each record follows the Track it made")
}

// A multi-Track File at a library root moves into its organized folder with
// organized Track names, and its Book follows.
func TestOrganizeBookFiles_RootLevelMultiTrackMovesIntoAFolder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := testdb.New(t)
	root := t.TempDir()
	library := &models.Library{Name: "Organized", CoverAspectRatio: "audiobook", OrganizeFileStructure: true}
	_, err := db.NewInsert().Model(library).Exec(ctx)
	require.NoError(t, err)
	_, err = db.NewInsert().Model(&models.LibraryPath{LibraryID: library.ID, Filepath: root}).Exec(ctx)
	require.NoError(t, err)
	book := &models.Book{
		LibraryID: library.ID, Title: "Loose", TitleSource: models.DataSourceFilepath,
		SortTitle: "Loose", SortTitleSource: models.DataSourceFilepath,
		AuthorSource: models.DataSourceFilepath, Filepath: filepath.Join(root, "part1.mp3"),
	}
	_, err = db.NewInsert().Model(book).Exec(ctx)
	require.NoError(t, err)
	file := setupTrackFile(t, db, &models.Book{ID: book.ID, LibraryID: library.ID, Filepath: root}, models.FileTypeMP3,
		testTrack{"part1.mp3", "one"},
		testTrack{"part2.mp3", "two"},
	)
	testgen.WriteFile(t, root, "part1.mp3.cover.jpg", []byte("cover"))
	setCover(t, db, file, "part1.mp3.cover.jpg")

	organizeBook(t, db, book.ID)

	folder := filepath.Join(root, "Loose")
	want := []string{filepath.Join(folder, "Loose - 01.mp3"), filepath.Join(folder, "Loose - 02.mp3")}
	assert.Equal(t, want, trackPathsOf(t, db, file.ID))
	assert.FileExists(t, want[1])
	assert.FileExists(t, want[0]+".cover.jpg")
	var stored models.Book
	require.NoError(t, db.NewSelect().Model(&stored).Where("id = ?", book.ID).Scan(ctx))
	assert.Equal(t, folder, stored.Filepath)
	assert.DirExists(t, root)
}

// With Organize file structure off, nothing on disk moves.
func TestOrganizeBookFiles_OffLeavesTracksAlone(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	library, book := setupTestLibraryAndBook(t, db)
	require.False(t, library.OrganizeFileStructure)
	file := setupTrackFile(t, db, book, models.FileTypeMP3,
		testTrack{"CD 1/01.mp3", "one"},
		testTrack{"CD 2/01.mp3", "two"},
	)
	before := trackPathsOf(t, db, file.ID)

	organizeBook(t, db, book.ID)

	assert.Equal(t, before, trackPathsOf(t, db, file.ID))
	for _, p := range before {
		assert.FileExists(t, p)
	}
}

// Moving only later Tracks still moves the File's updated_at, so a Split or
// Combine planned from the old paths is refused as stale.
func TestOrganizeTrackFile_LaterTracksMovingChangeTheFile(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := context.Background()
	_, book, bookDir := organizedAudioBook(t, db)
	file := setupTrackFile(t, db, book, models.FileTypeMP3,
		testTrack{"The Title - 01.mp3", "one"},
		testTrack{"CD 2/x.mp3", "two"},
	)
	before := storedFile(t, db, file.ID).UpdatedAt
	time.Sleep(10 * time.Millisecond)

	svc := NewService(db, appsettings.NewService(db))
	opts := fileutils.OrganizedNameOptions{Title: "The Title", FileType: models.FileTypeMP3}
	require.NoError(t, svc.OrganizeTrackFile(ctx, file, bookDir, opts, false))

	assert.Equal(t, []string{
		filepath.Join(bookDir, "The Title - 01.mp3"),
		filepath.Join(bookDir, "The Title - 02.mp3"),
	}, trackPathsOf(t, db, file.ID))
	assert.True(t, storedFile(t, db, file.ID).UpdatedAt.After(before))
}
