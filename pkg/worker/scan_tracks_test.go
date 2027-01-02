package worker

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/fingerprint"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/mediafile"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mainAudioFiles returns the main audiobook Files of the library, with their
// Tracks, ordered by id.
func (tc *testContext) mainAudioFiles() []*models.File {
	tc.t.Helper()
	var out []*models.File
	for _, f := range tc.listFiles() {
		if f.FileRole == models.FileRoleMain && models.IsAudiobookFileType(f.FileType) {
			out = append(out, f)
		}
	}
	return out
}

func trackNames(f *models.File) []string {
	names := make([]string, len(f.Tracks))
	for i, t := range f.Tracks {
		names[i] = filepath.Base(t.Filepath)
	}
	return names
}

func chapterTitles(chapters []*models.Chapter) []string {
	titles := make([]string, len(chapters))
	for i, c := range chapters {
		titles[i] = c.Title
	}
	return titles
}

func chapterStartsSeconds(chapters []*models.Chapter) []float64 {
	starts := make([]float64, len(chapters))
	for i, c := range chapters {
		if c.StartTimestampMs != nil {
			starts[i] = float64(*c.StartTimestampMs) / 1000
		}
	}
	return starts
}

func narratorNames(f *models.File) []string {
	names := make([]string, 0, len(f.Narrators))
	for _, n := range f.Narrators {
		names = append(names, n.Person.Name)
	}
	return names
}

// Several MP3s of one Book directory become one audiobook File of Tracks,
// ordered by their disc and track tags, titled by the album, with authors from the
// artist, narrators from the composer, a total duration, the first Track's
// cover, and one chapter per Track named by its title tag.
func TestScanTracks_MP3sBecomeOneFile(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Some Folder")
	common := testgen.MP3Options{Album: "The Album", Artist: "An Author", Composer: "A Narrator", Duration: 2}
	// File names sort against the track tags, so the order must come from
	// the tags.
	for _, tr := range []struct{ name, title, track string }{
		{"b.mp3", "Opening", "1/3"},
		{"a.mp3", "Middle", "2/3"},
		{"c.mp3", "Ending", "3/3"},
	} {
		opts := common
		opts.Title = tr.title
		opts.Track = tr.track
		opts.Disc = "1/1"
		opts.HasCover = tr.track == "1/3"
		testgen.GenerateMP3(t, dir, tr.name, opts)
	}

	require.NoError(t, tc.runScan())

	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	book := allBooks[0]
	assert.Equal(t, "The Album", book.Title)
	assert.Equal(t, dir, book.Filepath)
	require.Len(t, book.Authors, 1)
	assert.Equal(t, "An Author", book.Authors[0].Person.Name)

	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	file := files[0]
	assert.Equal(t, models.FileTypeMP3, file.FileType)
	assert.Equal(t, []string{"b.mp3", "a.mp3", "c.mp3"}, trackNames(file))
	assert.Equal(t, filepath.Join(dir, "b.mp3"), file.Filepath)
	assert.Equal(t, []string{"A Narrator"}, narratorNames(file))
	require.NotNil(t, file.AudiobookDurationSeconds)
	assert.InDelta(t, 6, *file.AudiobookDurationSeconds, 0.3)
	var total int64
	for _, tr := range file.Tracks {
		total += tr.FilesizeBytes
	}
	assert.Equal(t, total, file.FilesizeBytes)
	require.NotNil(t, file.CoverImageFilename)
	assert.Equal(t, "b.mp3.cover.png", *file.CoverImageFilename)

	chapters := tc.listChapters(file.ID)
	assert.Equal(t, []string{"Opening", "Middle", "Ending"}, chapterTitles(chapters))
	starts := chapterStartsSeconds(chapters)
	require.Len(t, starts, 3)
	assert.InDelta(t, 0, starts[0], 0.01)
	assert.InDelta(t, 2, starts[1], 0.2)
	assert.InDelta(t, 4, starts[2], 0.3)
}

// A Track's own chapters are shifted to where it starts in the File, and a
// Track without chapters or a title tag contributes one chapter named after
// its file, without its leading number.
func TestScanTracks_ChaptersShiftAndFallBackToFileName(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Chaptered")
	testgen.GenerateMP3(t, dir, "01 Part One.mp3", testgen.MP3Options{
		Album: "Chaptered", Track: "1", Duration: 4,
		Chapters: []testgen.M4BChapter{{Title: "One A", Start: 0}, {Title: "One B", Start: 2}},
	})
	testgen.GenerateMP3(t, dir, "02 Part Two.mp3", testgen.MP3Options{Album: "Chaptered", Track: "2", Duration: 2})

	require.NoError(t, tc.runScan())

	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	chapters := tc.listChapters(files[0].ID)
	assert.Equal(t, []string{"One A", "One B", "Part Two"}, chapterTitles(chapters))
	starts := chapterStartsSeconds(chapters)
	require.Len(t, starts, 3)
	assert.InDelta(t, 2, starts[1], 0.1)
	assert.InDelta(t, 4, starts[2], 0.3)
}

// A title tag every Track shares names the whole, not a part, so it doesn't
// name their chapters: they are named as if untagged, after the file names
// or as "Track N" once organized. Tracks with titles of their own keep them.
func TestScanTracks_ASharedTitleTagDoesNotNameChapters(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	for name, tc := range map[string]struct {
		files  []string
		titles []string
		want   []string
	}{
		"file names": {
			files:  []string{"Tidewater - Part 1.m4b", "Tidewater - Part 2.m4b"},
			titles: []string{"Tidewater", "Tidewater"},
			want:   []string{"Tidewater - Part 1", "Tidewater - Part 2"},
		},
		"organized names": {
			files:  []string{"Tidewater {Ned} - 01.m4b", "Tidewater {Ned} - 02.m4b"},
			titles: []string{"Tidewater", "Tidewater"},
			want:   []string{"Track 1", "Track 2"},
		},
		"titles of their own": {
			files:  []string{"Tidewater - Part 1.m4b", "Tidewater - Part 2.m4b"},
			titles: []string{"Low Tide", "High Water"},
			want:   []string{"Low Tide", "High Water"},
		},
		"one untagged": {
			files:  []string{"01 Departure.m4b", "02 The Crossing.m4b"},
			titles: []string{"Departure", ""},
			want:   []string{"Departure", "The Crossing"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := newTestContext(t)
			libraryPath := testgen.TempLibraryDir(t)
			ctx.createLibrary([]string{libraryPath})
			dir := testgen.CreateSubDir(t, libraryPath, "Tidewater")
			for i, file := range tc.files {
				testgen.GenerateM4B(t, dir, file, testgen.M4BOptions{Title: tc.titles[i], Composer: "Ned", Duration: 1})
			}

			require.NoError(t, ctx.runScan())

			files := ctx.mainAudioFiles()
			require.Len(t, files, 1)
			assert.Equal(t, tc.want, chapterTitles(ctx.listChapters(files[0].ID)))
		})
	}
}

// A fresh Scan of an organized folder whose Tracks have no title tags names
// their chapters "Track N", not after the organized file names.
func TestScanTracks_OrganizedNamesGiveTrackChapters(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "[Ann Author] The Title")
	for _, name := range []string{"The Title {Nan Narrator} - 01.mp3", "The Title {Nan Narrator} - 02.mp3"} {
		testgen.GenerateMP3(t, dir, name, testgen.MP3Options{Album: "The Title", Duration: 1})
	}

	require.NoError(t, tc.runScan())

	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, []string{"Track 1", "Track 2"}, chapterTitles(tc.listChapters(files[0].ID)))
}

// A single MP3 in its directory is a File of one Track titled by its album,
// and a single MP3 without an album takes its title tag.
func TestScanTracks_SingleMP3TitleFallbacks(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	testgen.GenerateMP3(t, testgen.CreateSubDir(t, libraryPath, "No Album"), "track.mp3", testgen.MP3Options{Title: "Title Tag", Duration: 1})
	testgen.GenerateMP3(t, testgen.CreateSubDir(t, libraryPath, "Untagged Folder"), "x.mp3", testgen.MP3Options{Duration: 1})

	require.NoError(t, tc.runScan())

	titles := map[string]string{}
	for _, b := range tc.listBooks() {
		titles[filepath.Base(b.Filepath)] = b.Title
		require.Len(t, b.Files, 1)
		assert.Len(t, b.Files[0].Tracks, 1)
	}
	assert.Equal(t, map[string]string{"No Album": "Title Tag", "Untagged Folder": "Untagged Folder"}, titles)
}

// Disc folders belong to their parent's Book, ordered by disc then track;
// another subfolder is a Book of its own.
func TestScanTracks_DiscFoldersJoinParentBook(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	bookDir := testgen.CreateSubDir(t, libraryPath, "Discs Book")
	cd1 := testgen.CreateSubDir(t, bookDir, "CD1")
	cd2 := testgen.CreateSubDir(t, bookDir, "disc 2")
	extras := testgen.CreateSubDir(t, bookDir, "Extras")
	opts := func(disc, track string) testgen.MP3Options {
		return testgen.MP3Options{Album: "Discs Book", Disc: disc, Track: track, Duration: 1}
	}
	testgen.GenerateMP3(t, cd2, "01.mp3", opts("2", "1"))
	testgen.GenerateMP3(t, cd1, "02.mp3", opts("1", "2"))
	testgen.GenerateMP3(t, cd1, "01.mp3", opts("1", "1"))
	testgen.GenerateMP3(t, extras, "bonus.mp3", testgen.MP3Options{Album: "Bonus", Duration: 1})

	require.NoError(t, tc.runScan())

	byDir := map[string]*models.Book{}
	for _, b := range tc.listBooks() {
		byDir[b.Filepath] = b
	}
	require.Len(t, byDir, 2)
	require.Contains(t, byDir, bookDir)
	require.Contains(t, byDir, extras)

	var main *models.File
	for _, f := range tc.mainAudioFiles() {
		if f.BookID == byDir[bookDir].ID {
			main = f
		}
	}
	require.NotNil(t, main)
	got := make([]string, len(main.Tracks))
	for i, tr := range main.Tracks {
		got[i], _ = filepath.Rel(bookDir, tr.Filepath)
	}
	assert.Equal(t, []string{"CD1/01.mp3", "CD1/02.mp3", "disc 2/01.mp3"}, got)
}

// Without track tags on every file, Tracks go in natural order of their
// path, so 2 comes before 10.
func TestScanTracks_OrderByPathWithoutTags(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Natural")
	testgen.GenerateMP3(t, dir, "Part 10.mp3", testgen.MP3Options{Album: "Natural", Track: "1", Duration: 1})
	testgen.GenerateMP3(t, dir, "Part 2.mp3", testgen.MP3Options{Album: "Natural", Duration: 1})
	testgen.GenerateMP3(t, dir, "Part 1.mp3", testgen.MP3Options{Album: "Natural", Duration: 1})

	require.NoError(t, tc.runScan())

	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, []string{"Part 1.mp3", "Part 2.mp3", "Part 10.mp3"}, trackNames(files[0]))
}

// Audio files are grouped by File Type and by narrators: an M4B beside the
// MP3s, and MP3s of another narrator, are Files of their own in the Book.
// Narrators in the file name count when the tags name none.
func TestScanTracks_GroupsByTypeAndNarrators(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Many Versions")
	testgen.GenerateMP3(t, dir, "01.mp3", testgen.MP3Options{Album: "Many Versions", Composer: "Narrator A", Track: "1", Duration: 1})
	testgen.GenerateMP3(t, dir, "02.mp3", testgen.MP3Options{Album: "Many Versions", Composer: "Narrator A", Track: "2", Duration: 1})
	testgen.GenerateMP3(t, dir, "b1.mp3", testgen.MP3Options{Album: "Many Versions", Composer: "Narrator B", Track: "1", Duration: 1})
	testgen.GenerateMP3(t, dir, "c1 {Narrator C}.mp3", testgen.MP3Options{Album: "Many Versions", Track: "1", Duration: 1})
	testgen.GenerateMP3(t, dir, "c2 {Narrator C}.mp3", testgen.MP3Options{Album: "Many Versions", Track: "2", Duration: 1})
	testgen.GenerateM4B(t, dir, "Many Versions.m4b", testgen.M4BOptions{Title: "Many Versions", Composer: "Narrator A", Duration: 1})

	require.NoError(t, tc.runScan())

	require.Len(t, tc.listBooks(), 1)
	got := map[string][]string{}
	for _, f := range tc.mainAudioFiles() {
		got[f.FileType+" "+filepath.Base(f.Filepath)] = trackNames(f)
	}
	assert.Equal(t, map[string][]string{
		"mp3 01.mp3":              {"01.mp3", "02.mp3"},
		"mp3 b1.mp3":              {"b1.mp3"},
		"mp3 c1 {Narrator C}.mp3": {"c1 {Narrator C}.mp3", "c2 {Narrator C}.mp3"},
		"m4b Many Versions.m4b":   {"Many Versions.m4b"},
	}, got)
}

// Audio files directly in a library root are each a File and Book of their
// own.
func TestScanTracks_RootLevelFilesStayApart(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	testgen.GenerateMP3(t, libraryPath, "One.mp3", testgen.MP3Options{Album: "One", Duration: 1})
	testgen.GenerateMP3(t, libraryPath, "Two.mp3", testgen.MP3Options{Album: "Two", Duration: 1})

	require.NoError(t, tc.runScan())

	files := tc.mainAudioFiles()
	require.Len(t, files, 2)
	for _, f := range files {
		assert.Len(t, f.Tracks, 1)
	}
	assert.Len(t, tc.listBooks(), 2)
}

// MP3s the scanner made supplements before MP3 was an audiobook File Type
// become Tracks of a main File; one the user made a supplement stays one.
func TestScanTracks_MP3SupplementsBecomeMain(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "With EPUB")
	testgen.GenerateEPUB(t, dir, "book.epub", testgen.EPUBOptions{Title: "With EPUB"})
	require.NoError(t, tc.runScan())
	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	book := allBooks[0]

	// The state an older Shisho left: the MP3s are supplements.
	scanner := testgen.GenerateMP3(t, dir, "01.mp3", testgen.MP3Options{Album: "With EPUB", Track: "1", Duration: 1})
	testgen.GenerateMP3(t, dir, "02.mp3", testgen.MP3Options{Album: "With EPUB", Track: "2", Duration: 1})
	userMade := testgen.GenerateMP3(t, dir, "interview.mp3", testgen.MP3Options{Album: "Interview", Duration: 1})
	manual := models.DataSourceManual
	for _, s := range []struct {
		path   string
		source *string
	}{{scanner, nil}, {filepath.Join(dir, "02.mp3"), nil}, {userMade, &manual}} {
		stat, err := os.Stat(s.path)
		require.NoError(t, err)
		require.NoError(t, tc.bookService.CreateFile(tc.ctx, &models.File{
			LibraryID: book.LibraryID, BookID: book.ID, Filepath: s.path, FileType: models.FileTypeMP3,
			FileRole: models.FileRoleSupplement, FileRoleSource: s.source, FilesizeBytes: stat.Size(),
		}))
	}

	require.NoError(t, tc.runScan())

	var mains, supplements []*models.File
	for _, f := range tc.listFiles() {
		if f.FileType != models.FileTypeMP3 {
			continue
		}
		if f.FileRole == models.FileRoleMain {
			mains = append(mains, f)
		} else {
			supplements = append(supplements, f)
		}
	}
	require.Len(t, mains, 1)
	assert.Equal(t, []string{"01.mp3", "02.mp3"}, trackNames(mains[0]))
	assert.Equal(t, book.ID, mains[0].BookID)
	require.Len(t, supplements, 1)
	assert.Equal(t, userMade, supplements[0].Filepath)
	assert.Empty(t, supplements[0].Tracks)
}

// An MP3 the scanner made a supplement of a Book directly in a library root
// becomes a main File of that Book, since root-level files aren't grouped.
func TestScanTracks_RootLevelMP3SupplementBecomesMain(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	testgen.GenerateEPUB(t, libraryPath, "Root Book.epub", testgen.EPUBOptions{Title: "Root Book"})
	require.NoError(t, tc.runScan())
	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	book := allBooks[0]

	mp3 := testgen.GenerateMP3(t, libraryPath, "Root Book.mp3", testgen.MP3Options{Album: "Root Book", Duration: 1})
	stat, err := os.Stat(mp3)
	require.NoError(t, err)
	supplement := &models.File{
		LibraryID: book.LibraryID, BookID: book.ID, Filepath: mp3, FileType: models.FileTypeMP3,
		FileRole: models.FileRoleSupplement, FilesizeBytes: stat.Size(),
	}
	require.NoError(t, tc.bookService.CreateFile(tc.ctx, supplement))

	require.NoError(t, tc.runScan())

	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, supplement.ID, files[0].ID)
	assert.Equal(t, book.ID, files[0].BookID)
	assert.Equal(t, []string{"Root Book.mp3"}, trackNames(files[0]))
	require.NotNil(t, files[0].AudiobookDurationSeconds)
	assert.InDelta(t, 1, *files[0].AudiobookDurationSeconds, 0.3)
}

type readingRecordFixture struct {
	userID int
}

func (tc *testContext) newReader() readingRecordFixture {
	tc.t.Helper()
	user := &models.User{Username: "listener", PasswordHash: "x", RoleID: 2, IsActive: true}
	_, err := tc.db.NewInsert().Model(user).Exec(tc.ctx)
	require.NoError(tc.t, err)
	return readingRecordFixture{userID: user.ID}
}

func (tc *testContext) exec(query string, args ...any) {
	tc.t.Helper()
	_, err := tc.db.ExecContext(tc.ctx, query, args...)
	require.NoError(tc.t, err)
}

// Files of one Book directory that now belong together merge into the File
// with the earliest Track. The merged File's Bookmarks, Reading Sessions and
// edited chapters shift by where its first Track now starts, and each user
// keeps the most recently updated Reading Position, shifted the same way.
func TestScanTracks_SplitM4BMergesWithReadingRecord(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Split Book")
	// Different narrators keep the parts apart at first, as two Files.
	part1 := testgen.GenerateM4B(t, dir, "Part 1.m4b", testgen.M4BOptions{Title: "Split Book", Composer: "Narrator", Duration: 4})
	part2 := testgen.GenerateM4B(t, dir, "Part 2.m4b", testgen.M4BOptions{Title: "Split Book", Composer: "Someone Else", Duration: 4})
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 2)
	byPath := map[string]*models.File{}
	for _, f := range files {
		byPath[f.Filepath] = f
	}
	first, second := byPath[part1], byPath[part2]
	require.NotNil(t, first)
	require.NotNil(t, second)
	firstDuration := *first.AudiobookDurationSeconds

	reader := tc.newReader()
	now := time.Now().UTC()
	older, newer := now.Add(-time.Hour), now
	tc.exec(`INSERT INTO annotations (user_id, file_id, seconds, kind, source) VALUES (?, ?, 1, 'bookmark', 'web')`, reader.userID, second.ID)
	tc.exec(`INSERT INTO reading_sessions (user_id, file_id, source, started_at, ended_at, start_percentage, end_percentage, measured, kind)
		VALUES (?, ?, 'web', ?, ?, 0, 0.5, 1, 'listening')`, reader.userID, second.ID, older, older)
	tc.exec(`INSERT INTO reading_positions (user_id, file_id, seconds, percentage, source, occurred_at) VALUES (?, ?, 1, 0.25, 'web', ?)`, reader.userID, first.ID, older)
	tc.exec(`INSERT INTO reading_positions (user_id, file_id, seconds, percentage, source, occurred_at) VALUES (?, ?, 2, 0.5, 'web', ?)`, reader.userID, second.ID, newer)
	// The second part's chapters were edited in Shisho.
	tc.exec(`DELETE FROM chapters WHERE file_id = ?`, second.ID)
	tc.exec(`INSERT INTO chapters (file_id, title, sort_order, start_timestamp_ms, created_at, updated_at) VALUES (?, 'Edited', 0, 1000, ?, ?)`, second.ID, now, now)
	tc.exec(`UPDATE files SET chapter_source = ? WHERE id = ?`, models.DataSourceManual, second.ID)

	// Now the second part names the same narrator.
	require.NoError(t, os.Remove(part2))
	testgen.GenerateM4B(t, dir, "Part 2.m4b", testgen.M4BOptions{Title: "Split Book", Composer: "Narrator", Duration: 4})
	require.NoError(t, tc.runScan())

	files = tc.mainAudioFiles()
	require.Len(t, files, 1)
	merged := files[0]
	assert.Equal(t, first.ID, merged.ID)
	assert.Equal(t, []string{"Part 1.m4b", "Part 2.m4b"}, trackNames(merged))
	require.Len(t, tc.listBooks(), 1)

	var bookmarkSeconds float64
	require.NoError(t, tc.db.NewSelect().Table("annotations").Column("seconds").Where("file_id = ?", merged.ID).Scan(tc.ctx, &bookmarkSeconds))
	assert.InDelta(t, firstDuration+1, bookmarkSeconds, 0.01)

	var sessionFileID int
	var sessionStart float64
	require.NoError(t, tc.db.QueryRowContext(tc.ctx, `SELECT file_id, start_percentage FROM reading_sessions`).Scan(&sessionFileID, &sessionStart))
	assert.Equal(t, merged.ID, sessionFileID)
	assert.InDelta(t, firstDuration / *merged.AudiobookDurationSeconds, sessionStart, 0.01)

	var positions []*models.ReadingPosition
	require.NoError(t, tc.db.NewSelect().Model(&positions).Scan(tc.ctx))
	require.Len(t, positions, 1)
	assert.Equal(t, merged.ID, positions[0].FileID)
	require.NotNil(t, positions[0].Seconds)
	assert.InDelta(t, firstDuration+2, *positions[0].Seconds, 0.01)

	chapters := tc.listChapters(merged.ID)
	titles := chapterTitles(chapters)
	require.Contains(t, titles, "Edited")
	for _, c := range chapters {
		if c.Title == "Edited" {
			require.NotNil(t, c.StartTimestampMs)
			assert.InDelta(t, (firstDuration+1)*1000, float64(*c.StartTimestampMs), 20)
		}
	}
}

// A Track added, removed or replaced rebuilds the File's Track list,
// duration and unedited chapters, and leaves positions alone.
func TestScanTracks_TracksAddedRemovedReplaced(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Growing")
	gen := func(name, title, track string, duration float64) string {
		return testgen.GenerateMP3(t, dir, name, testgen.MP3Options{Album: "Growing", Title: title, Track: track, Duration: duration})
	}
	gen("01.mp3", "One", "1", 1)
	gen("02.mp3", "Two", "2", 1)
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	id := files[0].ID

	reader := tc.newReader()
	tc.exec(`INSERT INTO reading_positions (user_id, file_id, seconds, percentage, source, occurred_at) VALUES (?, ?, 1.5, 0.75, 'web', ?)`, reader.userID, id, time.Now().UTC())

	// Added.
	gen("03.mp3", "Three", "3", 1)
	require.NoError(t, tc.runScan())
	files = tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, id, files[0].ID)
	assert.Equal(t, []string{"01.mp3", "02.mp3", "03.mp3"}, trackNames(files[0]))
	assert.InDelta(t, 3, *files[0].AudiobookDurationSeconds, 0.3)
	assert.Equal(t, []string{"One", "Two", "Three"}, chapterTitles(tc.listChapters(id)))

	// Removed.
	require.NoError(t, os.Remove(filepath.Join(dir, "02.mp3")))
	require.NoError(t, tc.runScan())
	files = tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, []string{"01.mp3", "03.mp3"}, trackNames(files[0]))
	assert.InDelta(t, 2, *files[0].AudiobookDurationSeconds, 0.3)
	assert.Equal(t, []string{"One", "Three"}, chapterTitles(tc.listChapters(id)))

	// Replaced with a longer recording under a new title.
	require.NoError(t, os.Remove(filepath.Join(dir, "03.mp3")))
	replaced := gen("03.mp3", "Three Again", "3", 3)
	future := time.Now().Add(time.Minute)
	require.NoError(t, os.Chtimes(replaced, future, future))
	require.NoError(t, tc.runScan())
	files = tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.InDelta(t, 4, *files[0].AudiobookDurationSeconds, 0.3)
	assert.Equal(t, []string{"One", "Three Again"}, chapterTitles(tc.listChapters(id)))

	var seconds float64
	require.NoError(t, tc.db.QueryRowContext(tc.ctx, `SELECT seconds FROM reading_positions WHERE file_id = ?`, id).Scan(&seconds))
	assert.InDelta(t, 1.5, seconds, 0.001)
}

// An automatic File whose Tracks no longer belong together keeps the group
// of its first Track, and the rest leave for a new File.
func TestScanTracks_AutomaticFileBreaksApart(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Breaking")
	gen := func(name, track, narrator string) {
		testgen.GenerateMP3(t, dir, name, testgen.MP3Options{Album: "Breaking", Composer: narrator, Track: track, Duration: 1})
	}
	gen("01.mp3", "1", "Narrator")
	gen("02.mp3", "2", "Narrator")
	gen("03.mp3", "3", "Narrator")
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	id := files[0].ID

	for _, name := range []string{"02.mp3", "03.mp3"} {
		require.NoError(t, os.Remove(filepath.Join(dir, name)))
	}
	gen("02.mp3", "2", "Other Narrator")
	gen("03.mp3", "3", "Other Narrator")
	require.NoError(t, tc.runScan())

	files = tc.mainAudioFiles()
	require.Len(t, files, 2)
	got := map[int][]string{}
	for _, f := range files {
		got[f.ID] = trackNames(f)
	}
	assert.Equal(t, []string{"01.mp3"}, got[id])
	for fid, names := range got {
		if fid != id {
			assert.Equal(t, []string{"02.mp3", "03.mp3"}, names)
		}
	}
}

// A Book an older Shisho made of a disc folder joins its parent's Book. The
// Book left with no File gives the other its reading data, and a title
// taken from the disc folder's name comes from the parent's.
func TestScanTracks_DiscFolderBooksJoinParent(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	bookDir := testgen.CreateSubDir(t, libraryPath, "Old Discs")
	cd1 := testgen.CreateSubDir(t, bookDir, "CD1")
	cd2 := testgen.CreateSubDir(t, bookDir, "CD2")
	p1 := testgen.GenerateM4B(t, cd1, "Part.m4b", testgen.M4BOptions{Title: "Old Discs", Composer: "Narrator", Duration: 2})
	p2 := testgen.GenerateM4B(t, cd2, "Part.m4b", testgen.M4BOptions{Title: "Old Discs", Composer: "Narrator", Duration: 2})

	// The state an older Shisho left: one Book per disc folder, titled by
	// the folder's name.
	var bookIDs []int
	for _, p := range []string{p1, p2} {
		stat, err := os.Stat(p)
		require.NoError(t, err)
		title := filepath.Base(filepath.Dir(p))
		book := &models.Book{LibraryID: 1, Filepath: filepath.Dir(p), Title: title, TitleSource: models.DataSourceFilepath, SortTitle: title, SortTitleSource: models.DataSourceFilepath, AuthorSource: models.DataSourceFilepath}
		require.NoError(t, tc.bookService.CreateBook(tc.ctx, book))
		bookIDs = append(bookIDs, book.ID)
		mod := stat.ModTime()
		duration := 2.0
		file := &models.File{LibraryID: 1, BookID: book.ID, Filepath: p, FileType: models.FileTypeM4B, FileRole: models.FileRoleMain, FilesizeBytes: stat.Size(), FileModifiedAt: &mod, AudiobookDurationSeconds: &duration}
		require.NoError(t, tc.bookService.CreateFileWithTracks(tc.ctx, file, []*models.FileTrack{{Filepath: p, FilesizeBytes: stat.Size(), FileModifiedAt: &mod, DurationSeconds: 2}}))
	}
	reader := tc.newReader()
	tc.exec(`INSERT INTO user_books (user_id, book_id, rating) VALUES (?, ?, 16)`, reader.userID, bookIDs[1])

	require.NoError(t, tc.runScan())

	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	assert.Equal(t, bookDir, allBooks[0].Filepath)
	assert.Equal(t, "Old Discs", allBooks[0].Title)
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Len(t, files[0].Tracks, 2)

	var rating int
	require.NoError(t, tc.db.QueryRowContext(tc.ctx, `SELECT rating FROM user_books WHERE user_id = ? AND book_id = ?`, reader.userID, allBooks[0].ID).Scan(&rating))
	assert.Equal(t, 16, rating)
}

// A Book of disc folders whose Book still has the first disc's folder name
// moves to the parent directory; one already there takes the File and the
// reading data of the Book it leaves.
func TestScanTracks_DiscFolderFileJoinsExistingBook(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	bookDir := testgen.CreateSubDir(t, libraryPath, "With Ebook")
	testgen.GenerateEPUB(t, bookDir, "With Ebook.epub", testgen.EPUBOptions{Title: "With Ebook", Authors: []string{"Someone"}})
	require.NoError(t, tc.runScan())
	parent := tc.listBooks()
	require.Len(t, parent, 1)

	cd1 := testgen.CreateSubDir(t, bookDir, "CD1")
	p := testgen.GenerateM4B(t, cd1, "Part.m4b", testgen.M4BOptions{Title: "With Ebook", Composer: "Narrator", Duration: 2})
	stat, err := os.Stat(p)
	require.NoError(t, err)
	old := &models.Book{LibraryID: 1, Filepath: cd1, Title: "CD1", TitleSource: models.DataSourceFilepath, SortTitle: "CD1", SortTitleSource: models.DataSourceFilepath, AuthorSource: models.DataSourceFilepath}
	require.NoError(t, tc.bookService.CreateBook(tc.ctx, old))
	mod := stat.ModTime()
	file := &models.File{LibraryID: 1, BookID: old.ID, Filepath: p, FileType: models.FileTypeM4B, FileRole: models.FileRoleMain, FilesizeBytes: stat.Size(), FileModifiedAt: &mod}
	require.NoError(t, tc.bookService.CreateFileWithTracks(tc.ctx, file, []*models.FileTrack{{Filepath: p, FilesizeBytes: stat.Size(), FileModifiedAt: &mod, DurationSeconds: 2}}))
	reader := tc.newReader()
	tc.exec(`INSERT INTO user_books (user_id, book_id, rating) VALUES (?, ?, 12)`, reader.userID, old.ID)

	require.NoError(t, tc.runScan())

	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	assert.Equal(t, parent[0].ID, allBooks[0].ID)
	assert.Len(t, allBooks[0].Files, 2)
	var rating int
	require.NoError(t, tc.db.QueryRowContext(tc.ctx, `SELECT rating FROM user_books WHERE user_id = ? AND book_id = ?`, reader.userID, parent[0].ID).Scan(&rating))
	assert.Equal(t, 12, rating)
}

// A Book of one disc folder titled by the folder's name takes the parent's
// name when it moves there, though its File is unchanged and isn't read
// again.
func TestScanTracks_DiscFolderBookTakesParentTitle(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	bookDir := testgen.CreateSubDir(t, libraryPath, "Only Disc")
	cd1 := testgen.CreateSubDir(t, bookDir, "CD1")
	p := testgen.GenerateM4B(t, cd1, "Part.m4b", testgen.M4BOptions{Composer: "Narrator", Duration: 2})
	stat, err := os.Stat(p)
	require.NoError(t, err)
	book := &models.Book{LibraryID: 1, Filepath: cd1, Title: "CD1", TitleSource: models.DataSourceFilepath, SortTitle: "CD1", SortTitleSource: models.DataSourceFilepath, AuthorSource: models.DataSourceFilepath}
	require.NoError(t, tc.bookService.CreateBook(tc.ctx, book))
	mod := stat.ModTime()
	duration := 2.0
	file := &models.File{LibraryID: 1, BookID: book.ID, Filepath: p, FileType: models.FileTypeM4B, FileRole: models.FileRoleMain, FilesizeBytes: stat.Size(), FileModifiedAt: &mod, AudiobookDurationSeconds: &duration}
	require.NoError(t, tc.bookService.CreateFileWithTracks(tc.ctx, file, []*models.FileTrack{{Filepath: p, FilesizeBytes: stat.Size(), FileModifiedAt: &mod, DurationSeconds: 2}}))

	require.NoError(t, tc.runScan())

	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	assert.Equal(t, bookDir, allBooks[0].Filepath)
	assert.Equal(t, "Only Disc", allBooks[0].Title)
	assert.Equal(t, "Only Disc", allBooks[0].SortTitle)
}

// Titled disc folders in an author's folder, not one named for their title,
// are each a Book of their own, so two books' CD rips don't join one File.
func TestScanTracks_TitledDiscFoldersOfSeveralBooks(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	authorDir := testgen.CreateSubDir(t, libraryPath, "Anthony Horowitz")
	var discDirs []string
	for _, title := range []string{"Skeleton Key", "Stormbreaker"} {
		dir := testgen.CreateSubDir(t, authorDir, title+" (Disc 1)")
		discDirs = append(discDirs, dir)
		testgen.GenerateMP3(t, dir, "01.mp3", testgen.MP3Options{Album: title, Track: "1", Duration: 1})
	}

	require.NoError(t, tc.runScan())

	var bookDirs []string
	for _, b := range tc.listBooks() {
		bookDirs = append(bookDirs, b.Filepath)
	}
	assert.ElementsMatch(t, discDirs, bookDirs)
	assert.Len(t, tc.mainAudioFiles(), 2)
}

// Discs whose album tags name each disc ("Skeleton Key (Disc 01)") title the
// Book for the book, not its first disc.
func TestScanTracks_DiscsTaggedAsAlbumsOfTheirOwnTitleTheBook(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	bookDir := testgen.CreateSubDir(t, libraryPath, "Skeleton Key by Anthony Horowitz")
	for _, disc := range []string{"01", "02"} {
		dir := testgen.CreateSubDir(t, bookDir, "Skeleton Key (Disc "+disc+")")
		testgen.GenerateMP3(t, dir, "Track01.mp3", testgen.MP3Options{Album: "Skeleton Key (Disc " + disc + ")", Track: "1", Duration: 1})
	}

	require.NoError(t, tc.runScan())

	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	assert.Equal(t, "Skeleton Key", allBooks[0].Title)
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Len(t, files[0].Tracks, 2)
}

// One disc's album keeps its disc marker, since nothing says the Book has
// more discs.
func TestScanTracks_OneDiscTaggedAsItsDiscKeepsItsAlbum(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	bookDir := testgen.CreateSubDir(t, libraryPath, "Skeleton Key by Anthony Horowitz")
	for _, tr := range []string{"1", "2"} {
		testgen.GenerateMP3(t, bookDir, "Track0"+tr+".mp3", testgen.MP3Options{Album: "Skeleton Key (Disc 01)", Track: tr, Duration: 1})
	}

	require.NoError(t, tc.runScan())

	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	assert.Equal(t, "Skeleton Key (Disc 01)", allBooks[0].Title)
}

// Disc folders named after the book, as many CD rips are, join the book in
// the folder above them; a scan from before they counted as disc folders left
// a Book per disc, which the next Scan folds into one.
func TestScanTracks_TitledDiscFolders(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)

	layout := func(t *testing.T, tc *testContext) (string, []string) {
		libraryPath := testgen.TempLibraryDir(t)
		tc.createLibrary([]string{libraryPath})
		bookDir := testgen.CreateSubDir(t, libraryPath, "Skeleton Key by Anthony Horowitz")
		var paths []string
		for _, disc := range []string{"Skeleton Key (Disc 02)", "Skeleton Key (Disc 01)"} {
			dir := testgen.CreateSubDir(t, bookDir, disc)
			for _, tr := range []string{"2", "1"} {
				// Untagged discs: each disc numbers its tracks from 1.
				paths = append(paths, testgen.GenerateMP3(t, dir, "Track0"+tr+".mp3", testgen.MP3Options{Album: "Skeleton Key", Track: tr, Duration: 1}))
			}
		}
		return bookDir, paths
	}
	check := func(t *testing.T, tc *testContext, bookDir string) {
		allBooks := tc.listBooks()
		require.Len(t, allBooks, 1)
		assert.Equal(t, bookDir, allBooks[0].Filepath)
		assert.Equal(t, "Skeleton Key", allBooks[0].Title)
		files := tc.mainAudioFiles()
		require.Len(t, files, 1)
		var order []string
		for _, tr := range files[0].Tracks {
			rel, err := filepath.Rel(bookDir, tr.Filepath)
			require.NoError(t, err)
			order = append(order, rel)
		}
		assert.Equal(t, []string{
			"Skeleton Key (Disc 01)/Track01.mp3", "Skeleton Key (Disc 01)/Track02.mp3",
			"Skeleton Key (Disc 02)/Track01.mp3", "Skeleton Key (Disc 02)/Track02.mp3",
		}, order)
	}

	t.Run("new", func(t *testing.T) {
		t.Parallel()
		tc := newTestContext(t)
		bookDir, _ := layout(t, tc)
		require.NoError(t, tc.runScan())
		check(t, tc, bookDir)
	})

	t.Run("a Book per disc from an earlier Scan", func(t *testing.T) {
		t.Parallel()
		tc := newTestContext(t)
		bookDir, paths := layout(t, tc)
		byDisc := map[string][]string{}
		for _, p := range paths {
			byDisc[filepath.Dir(p)] = append(byDisc[filepath.Dir(p)], p)
		}
		for dir, discPaths := range byDisc {
			title := filepath.Base(dir)
			book := &models.Book{LibraryID: 1, Filepath: dir, Title: title, TitleSource: models.DataSourceFilepath, SortTitle: title, SortTitleSource: models.DataSourceFilepath, AuthorSource: models.DataSourceFilepath}
			require.NoError(t, tc.bookService.CreateBook(tc.ctx, book))
			var tracks []*models.FileTrack
			var size int64
			for _, p := range discPaths {
				stat, err := os.Stat(p)
				require.NoError(t, err)
				mod := stat.ModTime()
				size += stat.Size()
				tracks = append(tracks, &models.FileTrack{Filepath: p, FilesizeBytes: stat.Size(), FileModifiedAt: &mod, DurationSeconds: 1})
			}
			duration := float64(len(tracks))
			file := &models.File{LibraryID: 1, BookID: book.ID, Filepath: discPaths[0], FileType: models.FileTypeMP3, FileRole: models.FileRoleMain, FilesizeBytes: size, FileModifiedAt: tracks[0].FileModifiedAt, AudiobookDurationSeconds: &duration}
			require.NoError(t, tc.bookService.CreateFileWithTracks(tc.ctx, file, tracks))
		}

		require.NoError(t, tc.runScan())
		check(t, tc, bookDir)
	})
}

// A File of several Tracks whose folder is renamed outside Shisho keeps its
// id, and with it its reading record.
func TestScanTracks_RenamedFolderKeepsMultiTrackFile(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Before")
	for _, tr := range []string{"1", "2"} {
		testgen.GenerateMP3(t, dir, "0"+tr+".mp3", testgen.MP3Options{Album: "Moving", Track: tr, Duration: 1})
	}
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	id := files[0].ID
	reader := tc.newReader()
	tc.exec(`INSERT INTO annotations (user_id, file_id, seconds, kind, source) VALUES (?, ?, 1.5, 'bookmark', 'web')`, reader.userID, id)

	after := filepath.Join(libraryPath, "After")
	require.NoError(t, os.Rename(dir, after))
	require.NoError(t, tc.runScan())

	files = tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, id, files[0].ID)
	assert.Equal(t, filepath.Join(after, "01.mp3"), files[0].Filepath)
	assert.Equal(t, []string{filepath.Join(after, "01.mp3"), filepath.Join(after, "02.mp3")}, models.TrackPaths(files[0].Tracks))
	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	assert.Equal(t, after, allBooks[0].Filepath)
	var bookmarks int
	require.NoError(t, tc.db.QueryRowContext(tc.ctx, `SELECT COUNT(*) FROM annotations WHERE file_id = ?`, id).Scan(&bookmarks))
	assert.Equal(t, 1, bookmarks)
}

// An audiobook File the user moved to another Book keeps its Tracks where
// they are, rather than merging into the File of the folder's own Book.
func TestScanTracks_FileOfAnotherBookStaysApart(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Shared Folder")
	testgen.GenerateMP3(t, dir, "01.mp3", testgen.MP3Options{Album: "Shared", Track: "1", Duration: 1})
	require.NoError(t, tc.runScan())
	require.Len(t, tc.mainAudioFiles(), 1)

	// 02.mp3 belongs to a File the user moved to another Book.
	p := testgen.GenerateMP3(t, dir, "02.mp3", testgen.MP3Options{Album: "Shared", Track: "2", Duration: 1})
	stat, err := os.Stat(p)
	require.NoError(t, err)
	other := &models.Book{LibraryID: 1, Filepath: filepath.Join(libraryPath, "Other"), Title: "Other", TitleSource: models.DataSourceManual, SortTitle: "Other", SortTitleSource: models.DataSourceManual, AuthorSource: models.DataSourceManual}
	require.NoError(t, tc.bookService.CreateBook(tc.ctx, other))
	mod := stat.ModTime()
	moved := &models.File{LibraryID: 1, BookID: other.ID, Filepath: p, FileType: models.FileTypeMP3, FileRole: models.FileRoleMain, FilesizeBytes: stat.Size(), FileModifiedAt: &mod, Grouping: models.FileGroupingAutomatic}
	require.NoError(t, tc.bookService.CreateFileWithTracks(tc.ctx, moved, []*models.FileTrack{{Filepath: p, FilesizeBytes: stat.Size(), FileModifiedAt: &mod, DurationSeconds: 1}}))

	require.NoError(t, tc.runScan())

	files := tc.mainAudioFiles()
	require.Len(t, files, 2)
	assert.Len(t, tc.listBooks(), 2)
	for _, f := range files {
		assert.Len(t, f.Tracks, 1)
	}
}

// A multi-Track File's SHA-256 is its first Track's: a folder move keeps
// it, for telling lookalike moves apart later, and new content in the first
// Track clears it, whether a full Scan or a rescan of the File finds it.
func TestScanTracks_HashFollowsTheFirstTracksContent(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Hashed")
	for _, tr := range []string{"1", "2"} {
		testgen.GenerateMP3(t, dir, "0"+tr+".mp3", testgen.MP3Options{Album: "Hashed", Track: tr, Duration: 1})
	}
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	id := files[0].ID
	// setHash stores the first Track's SHA-256, as the hash job would.
	var hash string
	setHash := func(first string) {
		t.Helper()
		var err error
		hash, err = fingerprint.ComputeSHA256(tc.ctx, first)
		require.NoError(t, err)
		require.NoError(t, tc.fingerprintService.DeleteForFile(tc.ctx, id))
		require.NoError(t, tc.fingerprintService.Insert(tc.ctx, id, models.FingerprintAlgorithmSHA256, hash))
	}
	hashKept := func() bool {
		t.Helper()
		stored, err := tc.fingerprintService.ListForFile(tc.ctx, id, models.FingerprintAlgorithmSHA256)
		require.NoError(t, err)
		return len(stored) == 1 && stored[0].Value == hash
	}

	setHash(filepath.Join(dir, "01.mp3"))
	moved := filepath.Join(libraryPath, "Hashed (Renamed)")
	require.NoError(t, os.Rename(dir, moved))
	require.NoError(t, tc.runScan())
	require.Equal(t, id, tc.mainAudioFiles()[0].ID)
	assert.True(t, hashKept(), "a folder move")

	testgen.GenerateMP3(t, moved, "01.mp3", testgen.MP3Options{Album: "Hashed", Track: "1", Duration: 2})
	_, err := tc.worker.scanInternal(tc.ctx, ScanOptions{FileID: id}, nil)
	require.NoError(t, err)
	assert.False(t, hashKept(), "a rescan of the File")

	setHash(filepath.Join(moved, "01.mp3"))
	testgen.GenerateMP3(t, moved, "01.mp3", testgen.MP3Options{Album: "Hashed", Track: "1", Duration: 3})
	require.NoError(t, tc.runScan())
	assert.False(t, hashKept(), "a full Scan")
}

// A disc-like folder directly in a library root is its own Book's folder,
// so renaming it keeps its File, as renaming any Book folder does.
func TestScanTracks_RenamedDiscLikeFolderInARootKeepsFile(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.CreateSubDir(t, testgen.TempLibraryDir(t), "Skeleton Key")
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Skeleton Key (Disc 1)")
	for _, tr := range []string{"1", "2"} {
		testgen.GenerateMP3(t, dir, "0"+tr+".mp3", testgen.MP3Options{Album: "Skeleton Key", Track: tr, Duration: 1})
	}
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	require.Len(t, files[0].Tracks, 2)
	id := files[0].ID

	require.NoError(t, os.Rename(dir, filepath.Join(libraryPath, "Archive")))
	require.NoError(t, tc.runScan())

	files = tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, id, files[0].ID)
}

// Narrators a Track's path named when it was first read stay its own, so a
// name later given to its file doesn't move it to another File.
func TestScanTracks_PathNarratorsAreKept(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Kept")
	first := testgen.GenerateMP3(t, dir, "01.mp3", testgen.MP3Options{Album: "Kept", Track: "1", Duration: 1})
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	id := files[0].ID

	// Organizing renamed the file after a narrator edited in Shisho.
	renamed := filepath.Join(dir, "01 {Edited Narrator}.mp3")
	require.NoError(t, os.Rename(first, renamed))
	tc.exec(`UPDATE files SET filepath = ? WHERE id = ?`, renamed, id)
	tc.exec(`UPDATE file_tracks SET filepath = ? WHERE file_id = ?`, renamed, id)
	testgen.GenerateMP3(t, dir, "02.mp3", testgen.MP3Options{Album: "Kept", Track: "2", Duration: 1})
	require.NoError(t, tc.runScan())

	files = tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, id, files[0].ID)
	assert.Len(t, files[0].Tracks, 2)
}

// Rescanning one File whose Tracks no longer belong together creates the
// File the rest leave for, which no full Scan is there to create.
func TestScanTracks_FileRescanCreatesSplitFile(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Splitting")
	gen := func(name, track, narrator string) {
		testgen.GenerateMP3(t, dir, name, testgen.MP3Options{Album: "Splitting", Composer: narrator, Track: track, Duration: 1})
	}
	gen("01.mp3", "1", "Narrator")
	gen("02.mp3", "2", "Narrator")
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	id := files[0].ID

	require.NoError(t, os.Remove(filepath.Join(dir, "02.mp3")))
	gen("02.mp3", "2", "Other Narrator")
	_, err := tc.worker.scanInternal(tc.ctx, ScanOptions{FileID: id}, nil)
	require.NoError(t, err)

	files = tc.mainAudioFiles()
	require.Len(t, files, 2)
	got := map[int][]string{}
	for _, f := range files {
		got[f.ID] = trackNames(f)
	}
	assert.Equal(t, []string{"01.mp3"}, got[id])
}

// Book folders whose names aren't ASCII are regrouped like any other: a
// second Scan finds the File it made.
func TestScanTracks_NonASCIIFolder(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Café Ünïcode 書")
	for _, tr := range []string{"1", "2"} {
		testgen.GenerateMP3(t, dir, "0"+tr+".mp3", testgen.MP3Options{Album: "Café", Track: tr, Duration: 1})
	}
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	id := files[0].ID

	testgen.GenerateMP3(t, dir, "03.mp3", testgen.MP3Options{Album: "Café", Track: "3", Duration: 1})
	require.NoError(t, tc.runScan())
	files = tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, id, files[0].ID)
	assert.Equal(t, []string{"01.mp3", "02.mp3", "03.mp3"}, trackNames(files[0]))
}

// Rescanning one File regroups its Book directory first, so a Track added
// beside it joins.
func TestScanTracks_FileRescanRegroups(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Rescan")
	testgen.GenerateMP3(t, dir, "01.mp3", testgen.MP3Options{Album: "Rescan", Track: "1", Duration: 1})
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)

	testgen.GenerateMP3(t, dir, "02.mp3", testgen.MP3Options{Album: "Rescan", Track: "2", Duration: 1})
	_, err := tc.worker.scanInternal(tc.ctx, ScanOptions{FileID: files[0].ID}, nil)
	require.NoError(t, err)

	file, err := tc.bookService.RetrieveFileWithRelations(tc.ctx, files[0].ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"01.mp3", "02.mp3"}, trackNames(file))
	all, err := tc.bookService.ListFiles(tc.ctx, books.ListFilesOptions{})
	require.NoError(t, err)
	assert.Len(t, all, 1)
}

// The monitor sends a new or deleted Track to its File: a Track added
// beside a File joins it, and deleting a Track other than the first
// leaves the rest.
func TestScanTracks_MonitorTrackEvents(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Watched")
	gen := func(name, track string) string {
		return testgen.GenerateMP3(t, dir, name, testgen.MP3Options{Album: "Watched", Track: track, Duration: 1})
	}
	gen("01.mp3", "1")
	gen("02.mp3", "2")
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	id := files[0].ID
	m := newMonitor(tc.worker)

	added := gen("03.mp3", "3")
	m.processEvent(withAudioPlans(tc.ctx), added, pendingEvent{Op: fsnotify.Create, LibraryID: files[0].LibraryID})
	files = tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, id, files[0].ID)
	assert.Equal(t, []string{"01.mp3", "02.mp3", "03.mp3"}, trackNames(files[0]))

	removed := filepath.Join(dir, "02.mp3")
	require.NoError(t, os.Remove(removed))
	m.processEvent(withAudioPlans(tc.ctx), removed, pendingEvent{Op: fsnotify.Remove, LibraryID: files[0].LibraryID})
	files = tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, []string{"01.mp3", "03.mp3"}, trackNames(files[0]))

	// Deleting the first Track moves the File to the next one.
	first := filepath.Join(dir, "01.mp3")
	require.NoError(t, os.Remove(first))
	m.processEvent(withAudioPlans(tc.ctx), first, pendingEvent{Op: fsnotify.Remove, LibraryID: files[0].LibraryID})
	files = tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, id, files[0].ID)
	assert.Equal(t, filepath.Join(dir, "03.mp3"), files[0].Filepath)
	assert.Equal(t, []string{"03.mp3"}, trackNames(files[0]))
}

// A Track whose narrator tag is removed is grouped by what its path says
// now, so it joins the Tracks it matches.
func TestScanTracks_NarratorTagRemovedRegroups(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Retagged")
	gen := func(name, track, narrator string) string {
		return testgen.GenerateMP3(t, dir, name, testgen.MP3Options{Album: "Retagged", Composer: narrator, Track: track, Duration: 1})
	}
	gen("01.mp3", "1", "")
	gen("02.mp3", "2", "")
	tagged := gen("03.mp3", "3", "Alice")
	require.NoError(t, tc.runScan())
	require.Len(t, tc.mainAudioFiles(), 2)

	require.NoError(t, os.Remove(tagged))
	untagged := gen("03.mp3", "3", "")
	future := time.Now().Add(time.Minute)
	require.NoError(t, os.Chtimes(untagged, future, future))
	require.NoError(t, tc.runScan())

	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, []string{"01.mp3", "02.mp3", "03.mp3"}, trackNames(files[0]))
}

// When the monitor sees a Track leave its File, the File it left is read
// again too: its duration and chapters lose the Track.
func TestScanTracks_MonitorRescansFileATrackLeft(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Leaving")
	gen := func(name, title, track, narrator string) string {
		return testgen.GenerateMP3(t, dir, name, testgen.MP3Options{Album: "Leaving", Title: title, Composer: narrator, Track: track, Duration: 1})
	}
	gen("01.mp3", "One", "1", "Narrator")
	second := gen("02.mp3", "Two", "2", "Narrator")
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	id := files[0].ID

	require.NoError(t, os.Remove(second))
	second = gen("02.mp3", "Two", "2", "Someone Else")
	future := time.Now().Add(time.Minute)
	require.NoError(t, os.Chtimes(second, future, future))
	m := newMonitor(tc.worker)
	m.processEvent(withAudioPlans(tc.ctx), second, pendingEvent{Op: fsnotify.Create, LibraryID: files[0].LibraryID})

	file, err := tc.bookService.RetrieveFileWithRelations(tc.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, []string{"01.mp3"}, trackNames(file))
	require.NotNil(t, file.AudiobookDurationSeconds)
	assert.InDelta(t, 1, *file.AudiobookDurationSeconds, 0.3)
	assert.Equal(t, []string{"One"}, chapterTitles(tc.listChapters(id)))
	assert.Len(t, tc.mainAudioFiles(), 2)
}

// A folder renamed while one of its Tracks was deleted still carries its
// File, matched by the Tracks that came along.
func TestScanTracks_RenamedFolderMissingATrackKeepsFile(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Before")
	cd1 := testgen.CreateSubDir(t, dir, "CD1")
	cd2 := testgen.CreateSubDir(t, dir, "CD2")
	for _, d := range []string{cd1, cd2} {
		testgen.GenerateMP3(t, d, "01.mp3", testgen.MP3Options{Album: "Moving", Duration: 1})
	}
	testgen.GenerateMP3(t, cd2, "02.mp3", testgen.MP3Options{Album: "Moving", Duration: 2})
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	id := files[0].ID

	after := filepath.Join(libraryPath, "After")
	require.NoError(t, os.Rename(dir, after))
	require.NoError(t, os.Remove(filepath.Join(after, "CD2", "02.mp3")))
	require.NoError(t, tc.runScan())

	files = tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Equal(t, id, files[0].ID)
	assert.Equal(t, []string{filepath.Join(after, "CD1", "01.mp3"), filepath.Join(after, "CD2", "01.mp3")}, models.TrackPaths(files[0].Tracks))
}

// Resyncing a Book whose only File merges into another Book's scans the
// Book it merged into.
func TestScanTracks_BookResyncFollowsMerge(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	bookDir := testgen.CreateSubDir(t, libraryPath, "Resynced")
	var bookIDs []int
	for _, disc := range []string{"CD1", "CD2"} {
		d := testgen.CreateSubDir(t, bookDir, disc)
		p := testgen.GenerateM4B(t, d, "Part.m4b", testgen.M4BOptions{Title: "Resynced", Composer: "Narrator", Duration: 2})
		stat, err := os.Stat(p)
		require.NoError(t, err)
		book := &models.Book{LibraryID: 1, Filepath: d, Title: "Resynced", TitleSource: models.DataSourceFilepath, SortTitle: "Resynced", SortTitleSource: models.DataSourceFilepath, AuthorSource: models.DataSourceFilepath}
		require.NoError(t, tc.bookService.CreateBook(tc.ctx, book))
		bookIDs = append(bookIDs, book.ID)
		mod := stat.ModTime()
		duration := 2.0
		file := &models.File{LibraryID: 1, BookID: book.ID, Filepath: p, FileType: models.FileTypeM4B, FileRole: models.FileRoleMain, FilesizeBytes: stat.Size(), FileModifiedAt: &mod, AudiobookDurationSeconds: &duration}
		require.NoError(t, tc.bookService.CreateFileWithTracks(tc.ctx, file, []*models.FileTrack{{Filepath: p, FilesizeBytes: stat.Size(), FileModifiedAt: &mod, DurationSeconds: 2}}))
	}

	result, err := tc.worker.scanInternal(tc.ctx, ScanOptions{BookID: bookIDs[1]}, nil)
	require.NoError(t, err)
	require.NotNil(t, result)

	allBooks := tc.listBooks()
	require.Len(t, allBooks, 1)
	assert.Equal(t, bookIDs[0], allBooks[0].ID)
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Len(t, files[0].Tracks, 2)
}

// An audiobook File directly in a library root with no Track stored, as
// after its user made it a supplement and then main again, gets its Track
// when it is scanned.
func TestScanTracks_RootFileWithoutTrackGetsOne(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	testgen.GenerateMP3(t, libraryPath, "Loose.mp3", testgen.MP3Options{Album: "Loose", Duration: 1})
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	id := files[0].ID
	require.NoError(t, tc.bookService.DeleteFileTracks(tc.ctx, id))

	_, err := tc.worker.scanInternal(tc.ctx, ScanOptions{FileID: id}, nil)
	require.NoError(t, err)

	file, err := tc.bookService.RetrieveFileWithRelations(tc.ctx, id)
	require.NoError(t, err)
	assert.Equal(t, []string{"Loose.mp3"}, trackNames(file))
}

// A forced rescan of a File that its scan merges into another, as the
// monitor runs when the file is written, keeps the chapters the merge
// joined from edits.
func TestScanTracks_ForcedRescanOfMergedFileKeepsEditedChapters(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Forced")
	testgen.GenerateM4B(t, dir, "Part 1.m4b", testgen.M4BOptions{Title: "Forced", Composer: "Narrator", Duration: 2})
	part2 := testgen.GenerateM4B(t, dir, "Part 2.m4b", testgen.M4BOptions{Title: "Forced", Composer: "Someone Else", Duration: 2})
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 2)
	var second *models.File
	for _, f := range files {
		if f.Filepath == part2 {
			second = f
		}
	}
	require.NotNil(t, second)
	now := time.Now()
	tc.exec(`DELETE FROM chapters WHERE file_id = ?`, second.ID)
	tc.exec(`INSERT INTO chapters (file_id, title, sort_order, start_timestamp_ms, created_at, updated_at) VALUES (?, 'Edited', 0, 500, ?, ?)`, second.ID, now, now)
	tc.exec(`UPDATE files SET chapter_source = ? WHERE id = ?`, models.DataSourceManual, second.ID)

	require.NoError(t, os.Remove(part2))
	testgen.GenerateM4B(t, dir, "Part 2.m4b", testgen.M4BOptions{Title: "Forced", Composer: "Narrator", Duration: 2})
	_, err := tc.worker.scanInternal(tc.ctx, ScanOptions{FileID: second.ID, ForceRefresh: true}, nil)
	require.NoError(t, err)

	files = tc.mainAudioFiles()
	require.Len(t, files, 1)
	assert.Contains(t, chapterTitles(tc.listChapters(files[0].ID)), "Edited")
}

// A Scan reads each new audio file once: the File's scan uses what the
// regroup read, the cover included.
func TestScanTracks_NewTracksAreParsedOnce(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)
	var mu sync.Mutex
	parses := map[string]int{}
	tc.worker.beforeParseAudioTrack = func(path string) {
		mu.Lock()
		defer mu.Unlock()
		parses[filepath.Base(path)]++
	}

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Once")
	for _, tr := range []string{"1", "2", "3"} {
		testgen.GenerateMP3(t, dir, "0"+tr+".mp3", testgen.MP3Options{Album: "Once", Track: tr, Disc: "1", Duration: 1, HasCover: tr == "2"})
	}
	require.NoError(t, tc.runScan())

	assert.Equal(t, map[string]int{"01.mp3": 1, "02.mp3": 1, "03.mp3": 1}, parses)
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	require.NotNil(t, files[0].CoverImageFilename)
	assert.Len(t, files[0].Tracks, 3)
}

// Cover bytes a regroup read wait in memory until their File is scanned, up
// to a budget, so a first Scan of a large library doesn't hold every new
// File's cover at once. Past it, the Track with the cover is read again.
func TestScanTracks_ParsedCoversKeepToABudget(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)
	tc.worker.parsedCoverBudget = 1
	var mu sync.Mutex
	parses := map[string]int{}
	tc.worker.beforeParseAudioTrack = func(path string) {
		mu.Lock()
		defer mu.Unlock()
		parses[filepath.Base(path)]++
	}

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Budget")
	for _, tr := range []string{"1", "2"} {
		testgen.GenerateMP3(t, dir, "0"+tr+".mp3", testgen.MP3Options{Album: "Budget", Track: tr, Disc: "1", Duration: 1, HasCover: tr == "2"})
	}
	require.NoError(t, tc.runScan())

	assert.Equal(t, map[string]int{"01.mp3": 1, "02.mp3": 2}, parses)
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	require.NotNil(t, files[0].CoverImageFilename)
}

// What a regroup read stays reachable only through the cache, which takes
// each entry once, so the plans a Scan keeps to its end hold no covers.
func TestRegroupAudioBookDir_PlansHoldNoParsedTracks(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Held")
	for _, tr := range []string{"1", "2"} {
		testgen.GenerateMP3(t, dir, "0"+tr+".mp3", testgen.MP3Options{Album: "Held", Track: tr, Disc: "1", Duration: 1, HasCover: true})
	}
	library, err := tc.libraryService.RetrieveLibrary(tc.ctx, libraries.RetrieveLibraryOptions{ID: &[]int{1}[0]})
	require.NoError(t, err)

	ctx := withAudioPlans(tc.ctx)
	var mu sync.Mutex
	noLog := func(string, logger.Data) {}
	groups, err := tc.worker.regroupAudioBookDir(ctx, library, dir, nil, nil, &mu, noLog, noLog)
	require.NoError(t, err)
	require.Len(t, groups, 1)
	for _, track := range groups[0].tracks {
		assert.Nil(t, track.parsed, track.path)
	}
	assert.Len(t, audioPlansFrom(ctx).parsed.byPath, 2, "the cache has both")
}

// A Track Shisho already has stays its File's when it can't be read for a
// while, as on a mount that drops out: only a Track gone from its folder
// leaves. A full Scan skips it as unchanged; a rescan of the File fails to
// read it, as one of a single file does, and keeps it.
func TestScanTracks_UnreadableKnownTrackStays(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	if os.Geteuid() == 0 {
		t.Skip("root reads a file whatever its mode")
	}
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	dir := testgen.CreateSubDir(t, libraryPath, "Flaky")
	for i, name := range []string{"01.mp3", "02.mp3", "03.mp3"} {
		testgen.GenerateMP3(t, dir, name, testgen.MP3Options{Album: "Flaky", Track: strconv.Itoa(i + 1), Duration: 1})
	}
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	id := files[0].ID

	second := filepath.Join(dir, "02.mp3")
	require.NoError(t, os.Chmod(second, 0))
	t.Cleanup(func() { _ = os.Chmod(second, 0o644) })

	tracksNow := func() []string {
		t.Helper()
		file, err := tc.bookService.RetrieveFileWithRelations(tc.ctx, id)
		require.NoError(t, err)
		return trackNames(file)
	}
	require.NoError(t, tc.runScan())
	assert.Equal(t, []string{"01.mp3", "02.mp3", "03.mp3"}, tracksNow(), "a full Scan")
	_, err := tc.worker.scanInternal(tc.ctx, ScanOptions{FileID: id}, nil)
	require.ErrorIs(t, err, os.ErrPermission)
	assert.Equal(t, []string{"01.mp3", "02.mp3", "03.mp3"}, tracksNow(), "a rescan of the File")
}

// A Track whose file can't be looked at, not one that is gone, stays its
// File's: a folder that can be listed but not entered, as on a share whose
// permissions are being changed, mustn't drop a disc's Tracks.
func TestScanTracks_KnownTrackThatCantBeStatedStays(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	if os.Geteuid() == 0 {
		t.Skip("root enters a directory whatever its mode")
	}
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	bookDir := testgen.CreateSubDir(t, libraryPath, "Locked")
	for _, disc := range []string{"CD1", "CD2"} {
		dir := testgen.CreateSubDir(t, bookDir, disc)
		testgen.GenerateMP3(t, dir, "01.mp3", testgen.MP3Options{Album: "Locked", Disc: disc[2:], Track: "1", Duration: 1})
	}
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	require.Len(t, files[0].Tracks, 2)

	locked := filepath.Join(bookDir, "CD2")
	require.NoError(t, os.Chmod(locked, 0o444))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	_ = tc.runScan()
	file, err := tc.bookService.RetrieveFileWithRelations(tc.ctx, files[0].ID)
	require.NoError(t, err)
	assert.Equal(t, []string{"01.mp3", "01.mp3"}, trackNames(file))
}

// addLookalikeFile stores a File of Tracks in dir, which isn't on disk, as
// a folder since moved: one Track per content, with that content's size, and
// the SHA-256 of the first.
func addLookalikeFile(t *testing.T, tc *testContext, dir string, contents ...string) *models.File {
	t.Helper()
	book := &models.Book{LibraryID: 1, Filepath: dir, Title: filepath.Base(dir), TitleSource: models.DataSourceFilepath, SortTitle: filepath.Base(dir), SortTitleSource: models.DataSourceFilepath, AuthorSource: models.DataSourceFilepath}
	require.NoError(t, tc.bookService.CreateBook(tc.ctx, book))
	var tracks []*models.FileTrack
	var size int64
	for i, content := range contents {
		tracks = append(tracks, &models.FileTrack{Filepath: filepath.Join(dir, fmt.Sprintf("%02d.mp3", i+1)), FilesizeBytes: int64(len(content)), DurationSeconds: 1})
		size += int64(len(content))
	}
	file := &models.File{LibraryID: 1, BookID: book.ID, Filepath: tracks[0].Filepath, FileType: models.FileTypeMP3, FileRole: models.FileRoleMain, FilesizeBytes: size}
	require.NoError(t, tc.bookService.CreateFile(tc.ctx, file))
	require.NoError(t, tc.bookService.CreateFileTracks(tc.ctx, file, tracks))
	hash := sha256.Sum256([]byte(contents[0]))
	require.NoError(t, tc.fingerprintService.Insert(tc.ctx, file.ID, models.FingerprintAlgorithmSHA256, hex.EncodeToString(hash[:])))
	return file
}

// writeLookalikeFolder writes a folder of Tracks named as addLookalikeFile
// names them, and returns their paths.
func writeLookalikeFolder(t *testing.T, dir string, contents ...string) []string {
	t.Helper()
	var paths []string
	for i, content := range contents {
		path := filepath.Join(dir, fmt.Sprintf("%02d.mp3", i+1))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
		paths = append(paths, path)
	}
	return paths
}

// A Scan whose regroup of a File's folder fails doesn't go on to treat the
// File as gone because its first Track is: its other Tracks may still be
// there.
func TestScanTracks_FailedRegroupKeepsTheFile(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	if os.Geteuid() == 0 {
		t.Skip("root enters a directory whatever its mode")
	}
	tc := newTestContext(t)

	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})
	bookDir := testgen.CreateSubDir(t, libraryPath, "Half Gone")
	var firsts []string
	for _, disc := range []string{"CD1", "CD2"} {
		dir := testgen.CreateSubDir(t, bookDir, disc)
		firsts = append(firsts, testgen.GenerateMP3(t, dir, "01.mp3", testgen.MP3Options{Album: "Half Gone", Disc: disc[2:], Track: "1", Duration: 1}))
	}
	require.NoError(t, tc.runScan())
	files := tc.mainAudioFiles()
	require.Len(t, files, 1)
	id := files[0].ID

	require.NoError(t, os.Remove(firsts[0]))
	locked := filepath.Join(bookDir, "CD2")
	require.NoError(t, os.Chmod(locked, 0o444))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	_, err := tc.worker.scanInternal(tc.ctx, ScanOptions{FileID: id}, nil)
	require.ErrorIs(t, err, os.ErrPermission)
	_, err = tc.bookService.RetrieveFileWithRelations(tc.ctx, id)
	require.NoError(t, err, "a rescan of the File keeps it")

	_ = tc.runScan()
	_, err = tc.bookService.RetrieveFileWithRelations(tc.ctx, id)
	require.NoError(t, err, "a full Scan keeps it")
}

// Two folders moved at once can hold Tracks of the same names and sizes,
// as copies of one recording do. Each moved folder keeps the File whose
// first Track's content it holds, by its SHA-256, so the two don't trade
// their reading records.
func TestMatchMovedAudioFiles_ContentTellsLookalikesApart(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})

	// Both old folders are gone; their Tracks have equal names and sizes.
	addLookalikeFile(t, tc, filepath.Join(libraryPath, "Alpha"), "alpha-1", "alpha-2")
	bravo := addLookalikeFile(t, tc, filepath.Join(libraryPath, "Bravo"), "bravo-1", "bravo-2")

	// Bravo's folder, under its new name.
	moved := testgen.CreateSubDir(t, libraryPath, "Bravo (Moved)")
	paths := writeLookalikeFolder(t, moved, "bravo-1", "bravo-2")

	ctx := withAudioPlans(tc.ctx)
	found, err := tc.worker.matchMovedAudioFiles(ctx, 1, []string{libraryPath}, moved, paths, audioPlansFrom(ctx), func(string, logger.Data) {})
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, bravo.ID, found[0].file.ID)
}

// One moved File that two new folders both fit goes to the folder holding
// its first Track's content, whichever folder a Scan regroups first.
func TestMatchMovedAudioFiles_ContentPicksTheFolderOfOneFile(t *testing.T) {
	t.Parallel()
	tc := newTestContext(t)
	libraryPath := testgen.TempLibraryDir(t)
	tc.createLibrary([]string{libraryPath})

	bravo := addLookalikeFile(t, tc, filepath.Join(libraryPath, "Bravo"), "bravo-1", "bravo-2")
	other := testgen.CreateSubDir(t, libraryPath, "Alpha")
	otherPaths := writeLookalikeFolder(t, other, "alpha-1", "alpha-2")
	moved := testgen.CreateSubDir(t, libraryPath, "Bravo (Moved)")
	movedPaths := writeLookalikeFolder(t, moved, "bravo-1", "bravo-2")

	ctx := withAudioPlans(tc.ctx)
	found, err := tc.worker.matchMovedAudioFiles(ctx, 1, []string{libraryPath}, other, otherPaths, audioPlansFrom(ctx), func(string, logger.Data) {})
	require.NoError(t, err)
	assert.Empty(t, found, "a folder with other content")
	found, err = tc.worker.matchMovedAudioFiles(ctx, 1, []string{libraryPath}, moved, movedPaths, audioPlansFrom(ctx), func(string, logger.Data) {})
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, bravo.ID, found[0].file.ID)
}

func TestSharedTrackTitle_IgnoresCase(t *testing.T) {
	t.Parallel()
	parsed := []*mediafile.ParsedMetadata{{TrackTitle: "Tidewater"}, {TrackTitle: " TIDEWATER "}}
	assert.True(t, sharedTrackTitle(parsed))
}

// Reading a Track again replaces what was held for it, cover bytes included.
func TestParsedTracks_KeepReplacesAnEntry(t *testing.T) {
	t.Parallel()
	c := newParsedTracks()
	cover := &mediafile.ParsedMetadata{CoverData: make([]byte, 10)}
	c.keep("/a.mp3", &parsedTrack{md: cover}, 100)
	c.keep("/a.mp3", &parsedTrack{md: cover}, 100)
	assert.Equal(t, 10, c.coverBytes)
	c.keep("/a.mp3", &parsedTrack{md: &mediafile.ParsedMetadata{}}, 100)
	assert.Equal(t, 0, c.coverBytes)
}
