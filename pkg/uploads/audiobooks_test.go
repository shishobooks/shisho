package uploads_test

import (
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/uploads"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
)

// audiobook makes the Tracks of an MP3 audiobook of Dune narrated by Scott
// Brick in dir, numbered 1 to n in their names and tags, chosen in folder.
func audiobook(t *testing.T, dir, folder string, n int) []source {
	t.Helper()
	var out []source
	for i := 1; i <= n; i++ {
		o := testgen.MP3Options{
			Title:    fmt.Sprintf("Chapter %d", i),
			Album:    "Dune",
			Artist:   "Frank Herbert",
			Composer: "Scott Brick",
			Track:    strconv.Itoa(i),
		}
		name := fmt.Sprintf("%02d Dune.mp3", i)
		sub := filepath.Join(dir, folder)
		require.NoError(t, os.MkdirAll(sub, 0o755))
		out = append(out, source{path: testgen.GenerateMP3(t, sub, name, o), folder: folder})
	}
	return out
}

// audiobookOf is the Upload's audiobook with a Track named name.
func audiobookOf(t *testing.T, resp uploads.UploadResponse, name string) uploads.UploadAudiobookResponse {
	t.Helper()
	id := file(t, resp, name).ID
	for _, a := range resp.Audiobooks {
		for _, fid := range a.FileIDs {
			if fid == id {
				return a
			}
		}
	}
	t.Fatalf("no audiobook has %q", name)
	return uploads.UploadAudiobookResponse{}
}

// trackNames are the names of an audiobook's files, in play order.
func trackNames(resp uploads.UploadResponse, a uploads.UploadAudiobookResponse) []string {
	names := []string{}
	for _, id := range a.FileIDs {
		for _, f := range resp.Files {
			if f.ID == id {
				names = append(names, f.Name)
			}
		}
	}
	return names
}

// fileTracks are a library File's Tracks in play order.
func (f *fixture) fileTracks(fileID int) []*models.FileTrack {
	f.t.Helper()
	var tracks []*models.FileTrack
	require.NoError(f.t, f.db.NewSelect().Model(&tracks).Where("file_id = ?", fileID).Order("sort_order").Scan(f.ctx))
	return tracks
}

// audioFiles are a library Book's main audiobook Files.
func (f *fixture) audioFiles(bookID int) []*models.File {
	f.t.Helper()
	var files []*models.File
	require.NoError(f.t, f.db.NewSelect().Model(&files).
		Where("book_id = ?", bookID).
		Where("file_role = ?", models.FileRoleMain).
		Where("file_type IN (?)", bun.List([]string{models.FileTypeMP3, models.FileTypeM4B})).
		Order("id").Scan(f.ctx))
	return files
}

func TestUpload_AudiobookAndEbookMakeOneBook(t *testing.T) {
	t.Parallel()
	for _, folder := range []string{"Dune", ""} {
		t.Run("folder "+strconv.Quote(folder), func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, fixtureOptions{})
			src := t.TempDir()
			tracks := audiobook(t, src, folder, 3)
			// Listed out of order.
			sources := []source{tracks[2], tracks[0], tracks[1]}
			sources = append(sources, source{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}}), folder: folder})

			resp := f.sendAll(f.create(sources...), sources...)
			require.Len(t, resp.Books, 1)
			dune := book(t, resp, "Dune")
			require.Len(t, resp.Audiobooks, 1)
			ab := resp.Audiobooks[0]
			assert.Equal(t, dune.ID, ab.UploadBookID)
			assert.Equal(t, []string{"01 Dune.mp3", "02 Dune.mp3", "03 Dune.mp3"}, trackNames(resp, ab))
			assert.False(t, ab.AsksOrder)
			assert.Zero(t, resp.QuestionsLeft)

			resp = f.add()
			assert.Equal(t, models.UploadBookStatusAdded, book(t, resp, "Dune").Status, book(t, resp, "Dune").Error)
			books := f.libraryBooks()
			require.Len(t, books, 1)
			assert.Len(t, books[0].Files, 2)
			audio := f.audioFiles(books[0].ID)
			require.Len(t, audio, 1)
			// Ordered as a Scan orders them, so nothing is pinned.
			assert.Equal(t, models.FileGroupingAutomatic, audio[0].Grouping)
			got := f.fileTracks(audio[0].ID)
			require.Len(t, got, 3)
			for i, track := range got {
				require.NotNil(t, track.Title)
				assert.Equal(t, fmt.Sprintf("Chapter %d", i+1), *track.Title)
			}
			// The record names the Track each file became.
			for _, s := range tracks {
				var row models.UploadFile
				require.NoError(t, f.db.NewSelect().Model(&row).Where("name = ?", filepath.Base(s.path)).Scan(f.ctx))
				require.NotNil(t, row.TrackID, row.Name)
				require.NotNil(t, row.FileID)
				assert.Equal(t, audio[0].ID, *row.FileID)
			}
			rec := f.do(f.user, http.MethodPost, "/api/uploads/current/finish", at(f.current()))
			require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
		})
	}
}

// mp3 makes one MP3 named name in dir/folder, chosen in folder.
func mp3(t *testing.T, dir, folder, name string, o testgen.MP3Options) source {
	t.Helper()
	sub := filepath.Join(dir, folder)
	require.NoError(t, os.MkdirAll(sub, 0o755))
	if o.Artist == "" {
		o.Artist = "Frank Herbert"
	}
	return source{path: testgen.GenerateMP3(t, sub, name, o), folder: folder}
}

func (f *fixture) audiobookChange(id int, action string, payload any) uploads.UploadResponse {
	f.t.Helper()
	return f.change(fmt.Sprintf("/audiobooks/%d/%s", id, action), payload)
}

func TestUpload_UntaggedTracksJoinTheirEbooksBookOnceNamed(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	// No album: the first alone names its Book after itself, and only the
	// folder the rest share names it Dune.
	sources := []source{
		mp3(t, src, "Dune", "Prologue.mp3", testgen.MP3Options{Title: "Prologue", Composer: "Scott Brick"}),
		{path: testgen.GenerateEPUB(t, filepath.Join(src, "Dune"), "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}}), folder: "Dune"},
		mp3(t, src, "Dune", "Epilogue.mp3", testgen.MP3Options{Title: "Epilogue", Composer: "Scott Brick"}),
	}
	resp := f.sendAll(f.create(sources...), sources...)
	require.Len(t, resp.Books, 1, "%+v", resp.Books)
	assert.Equal(t, "Dune", resp.Books[0].Title)
	require.Len(t, resp.Audiobooks, 1)
	assert.Len(t, resp.Audiobooks[0].FileIDs, 2)
}

func TestUpload_AnAudiobookMadeASeparateBookStaysOne(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := audiobook(t, src, "", 2)
	sources = append(sources,
		source{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		source{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})},
	)
	resp := f.sendAll(f.create(sources...), sources[:3]...)
	require.Len(t, resp.Books, 1)
	resp = f.change(fmt.Sprintf("/files/%d/move", file(t, resp, "01 Dune.mp3").ID), uploads.MovePayload{ChangePayload: at(resp), Separate: true})
	require.Len(t, resp.Books, 2)

	// Another file arriving regroups the Upload, which keeps the user's.
	resp = f.sendAll(resp, sources[3])
	require.Len(t, resp.Books, 3)
	ab := audiobookOf(t, resp, "01 Dune.mp3")
	assert.Len(t, ab.FileIDs, 2)
	assert.NotEqual(t, *file(t, resp, "Dune.epub").UploadBookID, ab.UploadBookID)
}

func TestUpload_AFileThatBridgesTwoAudiobooksJoinsThem(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	tagged := mp3(t, src, "Other", "01 Dune.mp3", testgen.MP3Options{Title: "One", Album: "Dune", Composer: "Scott Brick", Track: "1"})
	untagged := []source{
		mp3(t, src, "Recorded", "02 Dune.mp3", testgen.MP3Options{Title: "Two", Composer: "Scott Brick", Track: "2"}),
		mp3(t, src, "Recorded", "03 Dune.mp3", testgen.MP3Options{Title: "Three", Composer: "Scott Brick", Track: "3"}),
	}
	// Tagged as the first, in the folder of the others.
	bridge := mp3(t, src, "Recorded", "04 Dune.mp3", testgen.MP3Options{Title: "Four", Album: "Dune", Composer: "Scott Brick", Track: "4"})
	created := f.create(tagged, untagged[0], untagged[1], bridge)
	resp := f.sendAll(created, tagged, untagged[0], untagged[1])
	require.Len(t, resp.Audiobooks, 2)

	require.Len(t, resp.Books, 2, "the untagged ones are named after their folder")

	resp = f.sendAll(resp, bridge)
	require.Len(t, resp.Books, 1)
	assert.Equal(t, "Dune", resp.Books[0].Title)
	require.Len(t, resp.Audiobooks, 1)
	assert.Len(t, resp.Audiobooks[0].FileIDs, 4)
	var left int
	require.NoError(t, f.db.NewSelect().Model((*models.UploadAudiobook)(nil)).ColumnExpr("count(*)").Scan(f.ctx, &left))
	assert.Equal(t, 1, left)
}

func TestUpload_DiscFoldersMakeOneAudiobook(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		mp3(t, src, "Dune/Disc 2", "01 Dune.mp3", testgen.MP3Options{Title: "Three", Album: "Dune", Composer: "Scott Brick"}),
		mp3(t, src, "Dune/Disc 1", "02 Dune.mp3", testgen.MP3Options{Title: "Two", Album: "Dune", Composer: "Scott Brick"}),
		mp3(t, src, "Dune/Disc 1", "01 Dune.mp3", testgen.MP3Options{Title: "One", Album: "Dune", Composer: "Scott Brick"}),
	}
	resp := f.sendAll(f.create(sources...), sources...)
	require.Len(t, resp.Books, 1)
	require.Len(t, resp.Audiobooks, 1)
	assert.False(t, resp.Audiobooks[0].AsksOrder)
	assert.Zero(t, resp.QuestionsLeft)

	resp = f.add()
	assert.Equal(t, models.UploadBookStatusAdded, resp.Books[0].Status, resp.Books[0].Error)
	books := f.libraryBooks()
	require.Len(t, books, 1)
	audio := f.audioFiles(books[0].ID)
	require.Len(t, audio, 1)
	var titles []string
	for _, track := range f.fileTracks(audio[0].ID) {
		titles = append(titles, *track.Title)
	}
	assert.Equal(t, []string{"One", "Two", "Three"}, titles)
	f.scan()
	assert.Len(t, f.audioFiles(books[0].ID), 1)
}

func TestUpload_StoppingWhileAddingDiscsTakesBackTheirFolders(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{notOrganized: true})
	src := t.TempDir()
	sources := []source{
		mp3(t, src, "Dune/Disc 1", "01 Dune.mp3", testgen.MP3Options{Title: "One", Album: "Dune", Composer: "Scott Brick", Track: "1", Disc: "1"}),
		mp3(t, src, "Dune/Disc 2", "01 Dune.mp3", testgen.MP3Options{Title: "Two", Album: "Dune", Composer: "Scott Brick", Track: "1", Disc: "2"}),
	}
	resp := f.sendAll(f.create(sources...), sources...)
	require.Len(t, resp.Audiobooks, 1)
	held := slices.DeleteFunc(f.heldFiles(), func(name string) bool { return strings.HasSuffix(name, ".info") })
	imports := 0
	service := f.service()
	var placed []string
	service.SetBeforeImport(func(path string) {
		placed = append(placed, path)
		// Shisho stops once the first disc is imported.
		if imports++; imports == 2 {
			service.Stop()
		}
	})
	rec := f.do(f.user, http.MethodPost, "/api/uploads/current/add", at(resp))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	service.Wait()

	f.start()
	resp = f.current()
	dune := book(t, resp, "Dune")
	assert.Equal(t, models.UploadBookStatusReview, dune.Status)
	require.NotNil(t, dune.Error)
	assert.Contains(t, *dune.Error, "Shisho stopped")
	assert.Empty(t, f.libraryBooks())
	assert.Empty(t, treeOf(t, f.libDir), "placed at %v", placed)
	assert.ElementsMatch(t, held, f.heldFiles())
}

func TestUpload_TwoAudiobooksByOneNarratorInOneFolderMakeTwoBooks(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	var sources []source
	for i := 1; i <= 2; i++ {
		sources = append(sources,
			mp3(t, src, "Audio", fmt.Sprintf("Dune %d.mp3", i), testgen.MP3Options{Album: "Dune", Composer: "Scott Brick", Track: strconv.Itoa(i)}),
			mp3(t, src, "Audio", fmt.Sprintf("Messiah %d.mp3", i), testgen.MP3Options{Album: "Dune Messiah", Composer: "Scott Brick", Track: strconv.Itoa(i)}))
	}
	resp := f.sendAll(f.create(sources...), sources...)
	require.Len(t, resp.Books, 2)
	require.Len(t, resp.Audiobooks, 2)
	assert.Equal(t, []string{"Dune 1.mp3", "Dune 2.mp3"}, trackNames(resp, audiobookOf(t, resp, "Dune 1.mp3")))
	assert.Equal(t, []string{"Messiah 1.mp3", "Messiah 2.mp3"}, trackNames(resp, audiobookOf(t, resp, "Messiah 1.mp3")))
	assert.Equal(t, book(t, resp, "Dune").ID, audiobookOf(t, resp, "Dune 1.mp3").UploadBookID)
	assert.Equal(t, book(t, resp, "Dune Messiah").ID, audiobookOf(t, resp, "Messiah 2.mp3").UploadBookID)

	f.add()
	books := f.libraryBooks()
	require.Len(t, books, 2)
	for _, b := range books {
		audio := f.audioFiles(b.ID)
		require.Len(t, audio, 1, b.Title)
		assert.Len(t, f.fileTracks(audio[0].ID), 2, b.Title)
	}
}

func TestUpload_AsksToCheckTheOrderOfUnnumberedTracks(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		mp3(t, src, "Dune", "Prologue.mp3", testgen.MP3Options{Title: "Prologue", Composer: "Scott Brick"}),
		mp3(t, src, "Dune", "Arrakis.mp3", testgen.MP3Options{Title: "Arrakis", Composer: "Scott Brick"}),
		mp3(t, src, "Dune", "Epilogue.mp3", testgen.MP3Options{Title: "Epilogue", Composer: "Scott Brick"}),
	}
	// Asked once the last can take its place among them, and not ordered
	// before, since an ordered audiobook takes no more files.
	resp := f.sendAll(f.create(sources...), sources[:2]...)
	require.Len(t, resp.Audiobooks, 1)
	ab := resp.Audiobooks[0]
	assert.True(t, ab.Arriving)
	assert.False(t, ab.AskingOrder)
	rec := f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/audiobooks/%d/order", ab.ID),
		uploads.TrackOrderPayload{ChangePayload: at(resp), FileIDs: ab.FileIDs})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "invalid_state")
	assert.False(t, book(t, resp, "Dune").Addable, "the third would be left out")

	resp = f.sendAll(resp, sources[2])
	require.Len(t, resp.Audiobooks, 1)
	ab = resp.Audiobooks[0]
	assert.False(t, ab.Arriving)
	assert.True(t, ab.AsksOrder)
	assert.True(t, ab.AskingOrder)
	assert.Equal(t, 1, resp.QuestionsLeft)
	assert.False(t, book(t, resp, "Dune").Addable)
	// Proposed by name, as a Scan orders them.
	assert.Equal(t, []string{"Arrakis.mp3", "Epilogue.mp3", "Prologue.mp3"}, trackNames(resp, ab))

	order := []int{file(t, resp, "Prologue.mp3").ID, file(t, resp, "Arrakis.mp3").ID, file(t, resp, "Epilogue.mp3").ID}
	resp = f.audiobookChange(ab.ID, "order", uploads.TrackOrderPayload{ChangePayload: at(resp), FileIDs: order})
	ab = resp.Audiobooks[0]
	assert.True(t, ab.AsksOrder)
	assert.False(t, ab.AskingOrder)
	assert.Zero(t, resp.QuestionsLeft)
	assert.Equal(t, []string{"Prologue.mp3", "Arrakis.mp3", "Epilogue.mp3"}, trackNames(resp, ab))

	resp = f.add()
	assert.Equal(t, models.UploadBookStatusAdded, book(t, resp, "Dune").Status, book(t, resp, "Dune").Error)
	books := f.libraryBooks()
	require.Len(t, books, 1)
	audio := f.audioFiles(books[0].ID)
	require.Len(t, audio, 1)
	titles := func() []string {
		var out []string
		for _, track := range f.fileTracks(audio[0].ID) {
			out = append(out, *track.Title)
		}
		return out
	}
	assert.Equal(t, []string{"Prologue", "Arrakis", "Epilogue"}, titles())
	// Titled as the review showed it, not by its first Track's title.
	assert.Equal(t, "Dune", f.libraryBook(books[0].ID).Title)
	assert.NotEqual(t, "Prologue", ptrValue(f.audioFiles(books[0].ID)[0].Name))
	f.scan()
	assert.Equal(t, []string{"Prologue", "Arrakis", "Epilogue"}, titles())
	assert.Equal(t, "Dune", f.libraryBook(books[0].ID).Title)
}

func TestUpload_SplitAndCombinedAudiobooksStayAfterAScan(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := audiobook(t, src, "Dune", 3)
	resp := f.sendAll(f.create(sources...), sources...)
	require.Len(t, resp.Audiobooks, 1)

	resp = f.audiobookChange(resp.Audiobooks[0].ID, "split", at(resp))
	require.Len(t, resp.Audiobooks, 3)
	first, third := audiobookOf(t, resp, "01 Dune.mp3"), audiobookOf(t, resp, "03 Dune.mp3")
	resp = f.audiobookChange(first.ID, "combine", uploads.CombineAudiobooksPayload{ChangePayload: at(resp), AudiobookIDs: []int{third.ID}})
	require.Len(t, resp.Audiobooks, 2)
	assert.Equal(t, []string{"01 Dune.mp3", "03 Dune.mp3"}, trackNames(resp, audiobookOf(t, resp, "01 Dune.mp3")))
	assert.Equal(t, []string{"02 Dune.mp3"}, trackNames(resp, audiobookOf(t, resp, "02 Dune.mp3")))

	resp = f.add()
	assert.Equal(t, models.UploadBookStatusAdded, resp.Books[0].Status, resp.Books[0].Error)
	books := f.libraryBooks()
	require.Len(t, books, 1)
	shape := func() [][]string {
		var out [][]string
		for _, file := range f.audioFiles(books[0].ID) {
			var titles []string
			for _, track := range f.fileTracks(file.ID) {
				titles = append(titles, *track.Title)
			}
			out = append(out, titles)
		}
		return out
	}
	want := [][]string{{"Chapter 1", "Chapter 3"}, {"Chapter 2"}}
	assert.ElementsMatch(t, want, shape())
	f.scan()
	assert.ElementsMatch(t, want, shape())
}

func TestUpload_SplitAudiobookKeepsItsTrackOrder(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := audiobook(t, src, "Dune", 3)
	resp := f.sendAll(f.create(sources...), sources...)
	require.Len(t, resp.Audiobooks, 1)
	ab := resp.Audiobooks[0]
	order := []int{file(t, resp, "03 Dune.mp3").ID, file(t, resp, "01 Dune.mp3").ID, file(t, resp, "02 Dune.mp3").ID}
	resp = f.audiobookChange(ab.ID, "order", uploads.TrackOrderPayload{ChangePayload: at(resp), FileIDs: order})

	resp = f.audiobookChange(ab.ID, "split", at(resp))
	require.Len(t, resp.Audiobooks, 3)
	names := func(ids []int) []string {
		var out []string
		for _, id := range ids {
			for _, file := range resp.Files {
				if file.ID == id {
					out = append(out, file.Name)
				}
			}
		}
		return out
	}
	// The Files it makes come in the order its Tracks played, on the page
	// and in the library.
	assert.Equal(t, []string{"03 Dune.mp3", "01 Dune.mp3", "02 Dune.mp3"}, names(book(t, resp, "Dune").DetailsOrder))
	var listed []int
	for _, file := range resp.Files {
		listed = append(listed, file.ID)
	}
	assert.Equal(t, []string{"03 Dune.mp3", "01 Dune.mp3", "02 Dune.mp3"}, names(listed))

	resp = f.add()
	assert.Equal(t, models.UploadBookStatusAdded, resp.Books[0].Status, resp.Books[0].Error)
	books := f.libraryBooks()
	require.Len(t, books, 1)
	var titles []string
	for _, file := range f.audioFiles(books[0].ID) {
		for _, track := range f.fileTracks(file.ID) {
			titles = append(titles, *track.Title)
		}
	}
	assert.Equal(t, []string{"Chapter 3", "Chapter 1", "Chapter 2"}, titles)
}

func TestUpload_OnlyAudiobooksOfOneFileTypeCombine(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := audiobook(t, src, "", 2)
	sources = append(sources, source{path: testgen.GenerateM4B(t, src, "Dune.m4b", testgen.M4BOptions{Title: "Dune", Artist: "Frank Herbert", Composer: "Scott Brick", Duration: 1})})
	resp := f.sendAll(f.create(sources...), sources...)
	require.Len(t, resp.Books, 1)
	require.Len(t, resp.Audiobooks, 2)
	mp3s, m4b := audiobookOf(t, resp, "01 Dune.mp3"), audiobookOf(t, resp, "Dune.m4b")
	rec := f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/audiobooks/%d/combine", mp3s.ID),
		uploads.CombineAudiobooksPayload{ChangePayload: at(resp), AudiobookIDs: []int{m4b.ID}})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "Only audiobooks of one book and file type can be combined.")
}

func TestUpload_SingleM4BAsksNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	s := source{path: testgen.GenerateM4B(t, src, "Dune.m4b", testgen.M4BOptions{Title: "Dune", Artist: "Frank Herbert", Composer: "Scott Brick", Duration: 1})}
	resp := f.sendAll(f.create(s), s)
	require.Len(t, resp.Audiobooks, 1)
	assert.False(t, resp.Audiobooks[0].AsksOrder)
	assert.Zero(t, resp.QuestionsLeft)
	assert.True(t, book(t, resp, "Dune").Addable)
	resp = f.add()
	assert.Equal(t, models.UploadBookStatusAdded, book(t, resp, "Dune").Status, book(t, resp, "Dune").Error)
	books := f.libraryBooks()
	require.Len(t, books, 1)
	require.Len(t, f.audioFiles(books[0].ID), 1)
}

// seedDiscs puts an audiobook of the discs given, one 2 second Track each,
// in a library Book's folder and scans it in.
func (f *fixture) seedDiscs(discs ...int) *models.Book {
	f.t.Helper()
	dir := filepath.Join(f.libDir, "[Frank Herbert] Dune")
	return f.seed(dir, "Dune", func(dir string) {
		for _, d := range discs {
			mp3(f.t, dir, fmt.Sprintf("Disc %d", d), "01 Dune.mp3", testgen.MP3Options{
				Title: fmt.Sprintf("Disc %d", d), Album: "Dune", Composer: "Scott Brick",
				Track: "1", Disc: strconv.Itoa(d), Duration: 2,
			})
		}
	})
}

func TestUpload_AddsAMissingDiscAsTracksAndMovesBookmarks(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	seeded := f.seedDiscs(1, 3)
	audio := f.audioFiles(seeded.ID)
	require.Len(t, audio, 1)
	before := f.fileTracks(audio[0].ID)
	require.Len(t, before, 2)
	// Half a second into Disc 3.
	mark := &models.Bookmark{UserID: f.user.ID, FileID: audio[0].ID, Kind: models.AnnotationKindBookmark, Source: models.AnnotationSourceWeb, Seconds: before[0].DurationSeconds + 0.5}
	_, err := f.db.NewInsert().Model(mark).Exec(f.ctx)
	require.NoError(t, err)

	src := t.TempDir()
	disc := []source{mp3(t, src, "Disc 2", "01 Dune.mp3", testgen.MP3Options{Title: "Disc 2", Album: "Dune", Composer: "Scott Brick", Track: "1", Disc: "2", Duration: 2})}
	resp := f.sendAll(f.create(disc...), disc...)
	require.Len(t, resp.Audiobooks, 1)
	ab := resp.Audiobooks[0]
	assert.True(t, ab.AskingJoin)
	require.NotNil(t, ab.Join)
	assert.Equal(t, audio[0].ID, ab.Join.ID)
	assert.Len(t, ab.Join.Tracks, 2)
	// Placed by disc number between the File's Tracks.
	upFile := file(t, resp, "01 Dune.mp3").ID
	trackSlot := func(id int) uploads.UploadTrackSlot { return uploads.UploadTrackSlot{TrackID: &id} }
	fileSlot := func(id int) uploads.UploadTrackSlot { return uploads.UploadTrackSlot{FileID: &id} }
	want := []uploads.UploadTrackSlot{trackSlot(before[0].ID), fileSlot(upFile), trackSlot(before[1].ID)}
	assert.Equal(t, want, ab.JoinOrder)
	// The question about the Book is this one.
	assert.Nil(t, book(t, resp, "Dune").Question)
	assert.Equal(t, 1, resp.QuestionsLeft)

	// Reordering the File's own Tracks needs Books Write, so an order that
	// does isn't saved.
	path := fmt.Sprintf("/api/uploads/current/audiobooks/%d/answer", ab.ID)
	swapped := []uploads.UploadTrackSlot{trackSlot(before[1].ID), fileSlot(upFile), trackSlot(before[0].ID)}
	rec := f.do(f.user, http.MethodPost, path, uploads.AudiobookAnswerPayload{ChangePayload: at(resp), Answer: models.UploadAudiobookAnswerTracks, JoinFileID: ab.Join.ID, Order: swapped})
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())

	resp = f.audiobookChange(ab.ID, "answer", uploads.AudiobookAnswerPayload{ChangePayload: at(f.current()), Answer: models.UploadAudiobookAnswerTracks, JoinFileID: ab.Join.ID})
	assert.Zero(t, resp.QuestionsLeft)
	resp = f.add()
	assert.Equal(t, models.UploadBookStatusAdded, resp.Books[0].Status, resp.Books[0].Error)
	// The record says where it went.
	require.Len(t, resp.Audiobooks, 1)
	joined := resp.Audiobooks[0].Joined
	require.NotNil(t, joined)
	assert.Equal(t, []int{2}, joined.Places)
	assert.Equal(t, 3, joined.Of)
	require.Len(t, joined.Paths, 1)
	assert.Equal(t, filepath.Base(f.fileTracks(audio[0].ID)[1].Filepath), joined.Paths[0])

	require.Len(t, f.libraryBooks(), 1)
	require.Len(t, f.audioFiles(seeded.ID), 1)
	after := f.fileTracks(audio[0].ID)
	var titles []string
	for _, track := range after {
		titles = append(titles, *track.Title)
	}
	assert.Equal(t, []string{"Disc 1", "Disc 2", "Disc 3"}, titles)
	require.NoError(t, f.db.NewSelect().Model(mark).WherePK().Scan(f.ctx))
	assert.InDelta(t, after[0].DurationSeconds+after[1].DurationSeconds+0.5, mark.Seconds, 0.01)
	var row models.UploadFile
	require.NoError(t, f.db.NewSelect().Model(&row).Where("id = ?", upFile).Scan(f.ctx))
	require.NotNil(t, row.TrackID)
	assert.Equal(t, after[1].ID, *row.TrackID)
	f.scan()
	assert.Len(t, f.fileTracks(audio[0].ID), 3)

	// Uploaded again, it's a copy of what the File has.
	rec = f.do(f.user, http.MethodPost, "/api/uploads/current/finish", at(f.current()))
	require.Equal(t, http.StatusNoContent, rec.Code, rec.Body.String())
	resp = f.sendAll(f.create(disc...), disc...)
	again := file(t, resp, "01 Dune.mp3")
	assert.True(t, again.AskingCopy)
	require.NotNil(t, again.CopyOfFileID)
	assert.Equal(t, audio[0].ID, *again.CopyOfFileID)
	// Not also offered as another Track of the File that has it.
	require.Len(t, resp.Audiobooks, 1)
	assert.Nil(t, resp.Audiobooks[0].Join)
	assert.Equal(t, 1, resp.QuestionsLeft)

	// Taken back, as when adding fails after the join, the Track goes and
	// the Bookmark returns to where it was.
	held := filepath.Join(t.TempDir(), "held.mp3")
	require.NoError(t, f.w.RemoveUploadedTracks(f.ctx, audio[0].ID, map[int]string{*row.TrackID: held}, ""))
	assert.FileExists(t, held)
	assert.Len(t, f.fileTracks(audio[0].ID), 2)
	require.NoError(t, f.db.NewSelect().Model(mark).WherePK().Scan(f.ctx))
	assert.InDelta(t, before[0].DurationSeconds+0.5, mark.Seconds, 0.01)
}

// A disc joining a File whose Tracks are in disc folders goes in a folder
// of its own beside them.
func TestUpload_AJoinedDiscGoesInItsFolder(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{notOrganized: true})
	seeded := f.seedDiscs(1, 3)
	audio := f.audioFiles(seeded.ID)
	require.Len(t, audio, 1)

	src := t.TempDir()
	disc := []source{mp3(t, src, "Disc 2", "01 Dune.mp3", testgen.MP3Options{Title: "Disc 2", Album: "Dune", Composer: "Scott Brick", Track: "1", Disc: "2", Duration: 2})}
	resp := f.sendAll(f.create(disc...), disc...)
	ab := resp.Audiobooks[0]
	// The question shows where it goes.
	assert.Equal(t, []string{"Disc 2/01 Dune.mp3"}, ab.JoinPaths)
	resp = f.audiobookChange(ab.ID, "answer", uploads.AudiobookAnswerPayload{ChangePayload: at(resp), Answer: models.UploadAudiobookAnswerTracks, JoinFileID: ab.Join.ID})
	resp = f.add()
	require.Equal(t, models.UploadBookStatusAdded, resp.Books[0].Status, resp.Books[0].Error)
	// And the record where it went.
	require.NotNil(t, resp.Audiobooks[0].Joined)
	assert.Equal(t, []string{"Disc 2/01 Dune.mp3"}, resp.Audiobooks[0].Joined.Paths)

	dir := filepath.Join(f.libDir, "[Frank Herbert] Dune")
	var paths []string
	for _, track := range f.fileTracks(audio[0].ID) {
		rel, err := filepath.Rel(dir, track.Filepath)
		require.NoError(t, err)
		paths = append(paths, rel)
	}
	assert.Equal(t, []string{"Disc 1/01 Dune.mp3", "Disc 2/01 Dune.mp3", "Disc 3/01 Dune.mp3"}, paths)

	// Taken back, as when Shisho stopped before the Book was recorded as
	// added, the disc's folder goes with it.
	_, err := f.db.NewUpdate().Model((*models.UploadBook)(nil)).Set("status = ?", models.UploadBookStatusAdding).Where("id = ?", resp.Books[0].ID).Exec(f.ctx)
	require.NoError(t, err)
	_, err = f.db.NewUpdate().Model((*models.UploadFile)(nil)).Set("status = ?", models.UploadFileStatusReady).Where("upload_id = ?", resp.ID).Exec(f.ctx)
	require.NoError(t, err)
	f.service().Stop()
	f.start()
	assert.Equal(t, models.UploadBookStatusReview, f.current().Books[0].Status)
	assert.Len(t, f.fileTracks(audio[0].ID), 2)
	assert.NoDirExists(t, filepath.Join(dir, "Disc 2"))
	assert.DirExists(t, filepath.Join(dir, "Disc 3"))
}

// Shisho can stop while taking back a join, after the Track left the File
// and before the record says so: taking it back again on the next start
// must leave the library's File alone.
func TestUpload_TakingBackAJoinAgainKeepsTheLibrarysFile(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	seeded := f.seedDiscs(1, 3)
	audio := f.audioFiles(seeded.ID)
	require.Len(t, audio, 1)
	before := f.fileTracks(audio[0].ID)
	mark := &models.Bookmark{UserID: f.user.ID, FileID: audio[0].ID, Kind: models.AnnotationKindBookmark, Source: models.AnnotationSourceWeb, Seconds: before[0].DurationSeconds + 0.5}
	_, err := f.db.NewInsert().Model(mark).Exec(f.ctx)
	require.NoError(t, err)

	src := t.TempDir()
	disc := []source{mp3(t, src, "Disc 2", "01 Dune.mp3", testgen.MP3Options{Title: "Disc 2", Album: "Dune", Composer: "Scott Brick", Track: "1", Disc: "2", Duration: 2})}
	resp := f.sendAll(f.create(disc...), disc...)
	ab := resp.Audiobooks[0]
	resp = f.audiobookChange(ab.ID, "answer", uploads.AudiobookAnswerPayload{ChangePayload: at(resp), Answer: models.UploadAudiobookAnswerTracks, JoinFileID: ab.Join.ID})
	resp = f.add()
	require.Equal(t, models.UploadBookStatusAdded, resp.Books[0].Status, resp.Books[0].Error)
	require.Len(t, f.fileTracks(audio[0].ID), 3)

	// Taking it back got as far as the Track leaving the File.
	var row models.UploadFile
	require.NoError(t, f.db.NewSelect().Model(&row).Where("name = ?", "01 Dune.mp3").Scan(f.ctx))
	require.NotNil(t, row.TrackID)
	held := f.service().HeldPath(&row)
	require.NoError(t, f.w.RemoveUploadedTracks(f.ctx, audio[0].ID, map[int]string{*row.TrackID: held}, ""))
	_, err = f.db.NewUpdate().Model((*models.UploadBook)(nil)).Set("status = ?", models.UploadBookStatusAdding).Where("id = ?", resp.Books[0].ID).Exec(f.ctx)
	require.NoError(t, err)
	_, err = f.db.NewUpdate().Model((*models.UploadFile)(nil)).Set("status = ?", models.UploadFileStatusReady).Where("id = ?", row.ID).Exec(f.ctx)
	require.NoError(t, err)
	f.service().Stop()

	f.start()
	resp = f.current()
	assert.Equal(t, models.UploadBookStatusReview, resp.Books[0].Status)
	assert.FileExists(t, held)
	after := f.fileTracks(audio[0].ID)
	require.Len(t, after, 2)
	for _, track := range after {
		assert.FileExists(t, track.Filepath)
	}
	require.NoError(t, f.db.NewSelect().Model(mark).WherePK().Scan(f.ctx))
	assert.InDelta(t, before[0].DurationSeconds+0.5, mark.Seconds, 0.01)
	// What a Scan makes again, so it's no longer pinned.
	assert.Equal(t, models.FileGroupingAutomatic, f.audioFiles(seeded.ID)[0].Grouping)
}

// A library File the user pinned stays pinned when Tracks that joined it
// are taken back, even though a Scan would make the Tracks it's left with.
func TestUpload_TakingBackAJoinKeepsTheFilesPin(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	seeded := f.seedDiscs(1, 3)
	audio := f.audioFiles(seeded.ID)
	require.Len(t, audio, 1)
	_, err := f.db.NewUpdate().Model((*models.File)(nil)).Set("grouping = ?", models.FileGroupingCombined).Where("id = ?", audio[0].ID).Exec(f.ctx)
	require.NoError(t, err)

	src := t.TempDir()
	disc := []source{mp3(t, src, "Disc 2", "01 Dune.mp3", testgen.MP3Options{Title: "Disc 2", Album: "Dune", Composer: "Scott Brick", Track: "1", Disc: "2", Duration: 2})}
	resp := f.sendAll(f.create(disc...), disc...)
	ab := resp.Audiobooks[0]
	resp = f.audiobookChange(ab.ID, "answer", uploads.AudiobookAnswerPayload{ChangePayload: at(resp), Answer: models.UploadAudiobookAnswerTracks, JoinFileID: ab.Join.ID})
	resp = f.add()
	require.Equal(t, models.UploadBookStatusAdded, resp.Books[0].Status, resp.Books[0].Error)
	require.Len(t, f.fileTracks(audio[0].ID), 3)

	// Shisho stopped before the Book was recorded as added, so the next
	// start takes the Tracks back.
	_, err = f.db.NewUpdate().Model((*models.UploadBook)(nil)).Set("status = ?", models.UploadBookStatusAdding).Where("id = ?", resp.Books[0].ID).Exec(f.ctx)
	require.NoError(t, err)
	_, err = f.db.NewUpdate().Model((*models.UploadFile)(nil)).Set("status = ?", models.UploadFileStatusReady).Where("upload_id = ?", resp.ID).Exec(f.ctx)
	require.NoError(t, err)
	f.service().Stop()

	f.start()
	assert.Equal(t, models.UploadBookStatusReview, f.current().Books[0].Status)
	require.Len(t, f.fileTracks(audio[0].ID), 2)
	assert.Equal(t, models.FileGroupingCombined, f.audioFiles(seeded.ID)[0].Grouping)
}

func TestUpload_ACopyLeftOutIsAddedOnceItsAudiobookIsntACopy(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	seeded := f.seedDiscs(1, 3)
	tracks := f.fileTracks(f.audioFiles(seeded.ID)[0].ID)
	data, err := os.ReadFile(tracks[0].Filepath)
	require.NoError(t, err)
	src := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(src, "Disc 1"), 0o755))
	copied := source{path: filepath.Join(src, "Disc 1", "01 Dune.mp3"), folder: "Disc 1"}
	require.NoError(t, os.WriteFile(copied.path, data, 0o600))
	missing := mp3(t, src, "Disc 2", "01 Dune.mp3", testgen.MP3Options{Title: "Disc 2", Album: "Dune", Composer: "Scott Brick", Track: "1", Disc: "2", Duration: 2})

	resp := f.sendAll(f.create(copied, missing), copied)
	var copyFile uploads.UploadFileResponse
	for _, fr := range resp.Files {
		if fr.Folder == "Disc 1" {
			copyFile = fr
		}
	}
	require.True(t, copyFile.AskingCopy)
	resp = f.change(fmt.Sprintf("/files/%d/copy", copyFile.ID), uploads.CopyAnswerPayload{ChangePayload: at(resp), Answer: models.UploadCopyAnswerLeaveOut})

	// The missing disc joins it, so the audiobook isn't a copy anymore.
	resp = f.sendAll(resp, missing)
	require.Len(t, resp.Audiobooks, 1)
	assert.Len(t, resp.Audiobooks[0].FileIDs, 2)
	for _, fr := range resp.Files {
		if fr.ID == copyFile.ID {
			assert.Nil(t, fr.CopyAnswer)
			assert.False(t, fr.AskingCopy)
		}
	}
}

// A Track can be a copy of Tracks of two library Files. An audiobook every
// Track of which one of them holds is still a copy of that one.
func TestUpload_AnAudiobookIsACopyOfTheFileWithEveryTrack(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{notOrganized: true})
	// An earlier File has Disc 1 too, so it's found first.
	f.seed(filepath.Join(f.libDir, "[Frank Herbert] Dune Sampler"), "Dune", func(dir string) {
		mp3(t, dir, "Disc 1", "01 Dune.mp3", testgen.MP3Options{Title: "Disc 1", Album: "Dune", Composer: "Scott Brick", Track: "1", Disc: "1", Duration: 2})
		mp3(t, dir, "Disc 1", "02 Extra.mp3", testgen.MP3Options{Title: "Extra", Album: "Dune", Composer: "Scott Brick", Track: "2", Disc: "1", Duration: 3})
	})
	f.seedDiscs(1, 2)
	var whole, sampler *models.File
	for _, b := range f.libraryBooks() {
		for _, file := range f.audioFiles(b.ID) {
			if strings.Contains(file.Filepath, "Dune Sampler") {
				sampler = file
			} else {
				whole = file
			}
		}
	}
	require.NotNil(t, whole)
	require.NotNil(t, sampler)
	require.Less(t, sampler.ID, whole.ID)
	require.Len(t, f.fileTracks(sampler.ID), 2)
	tracks := f.fileTracks(whole.ID)
	require.Len(t, tracks, 2)

	src := t.TempDir()
	var sources []source
	for i, track := range tracks {
		data, err := os.ReadFile(track.Filepath)
		require.NoError(t, err)
		folder := fmt.Sprintf("Dune/Disc %d", i+1)
		require.NoError(t, os.MkdirAll(filepath.Join(src, folder), 0o755))
		sources = append(sources, source{path: filepath.Join(src, folder, "01 Dune.mp3"), folder: folder})
		require.NoError(t, os.WriteFile(sources[i].path, data, 0o600))
	}
	// Nothing is asked while a Track is still arriving: it could make the
	// audiobook a copy of another File, or one that isn't a copy.
	resp := f.sendAll(f.create(sources...), sources[0])
	require.Len(t, resp.Audiobooks, 1)
	assert.True(t, resp.Audiobooks[0].Arriving)
	assert.Nil(t, resp.Audiobooks[0].Join)
	assert.Nil(t, resp.Books[0].Question)
	for _, fr := range resp.Files {
		assert.False(t, fr.AskingCopy, fr.Folder)
	}
	assert.Zero(t, resp.QuestionsLeft)

	resp = f.sendAll(resp, sources[1])
	require.Len(t, resp.Audiobooks, 1)
	var askers []string
	for _, fr := range resp.Files {
		require.NotNil(t, fr.CopyOfFileID, fr.Folder)
		assert.Equal(t, whole.ID, *fr.CopyOfFileID, fr.Folder)
		if fr.AskingCopy {
			askers = append(askers, fr.Folder)
		}
	}
	// Asked once, of the first Track.
	assert.Equal(t, []string{"Dune/Disc 1"}, askers)
	// A copy as a whole is never asked about joining a File, and its Book is
	// the one with the File it copies.
	assert.Nil(t, resp.Audiobooks[0].Join)
	assert.False(t, resp.Audiobooks[0].AskingJoin)
	require.NotNil(t, resp.Books[0].MatchBookID)
	assert.Equal(t, whole.BookID, *resp.Books[0].MatchBookID)
	assert.Equal(t, 1, resp.QuestionsLeft)
}

// An audiobook that's a copy as a whole, added anyway, is another recording,
// not Tracks of the File that has them.
func TestUpload_ACopiedAudiobookAddedAnywayIsAnotherRecording(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	seeded := f.seedDiscs(1, 2)
	audio := f.audioFiles(seeded.ID)
	require.Len(t, audio, 1)
	tracks := f.fileTracks(audio[0].ID)
	data, err := os.ReadFile(tracks[1].Filepath)
	require.NoError(t, err)
	src := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(src, "Disc 2"), 0o755))
	copied := source{path: filepath.Join(src, "Disc 2", "01 Dune.mp3"), folder: "Disc 2"}
	require.NoError(t, os.WriteFile(copied.path, data, 0o600))

	resp := f.sendAll(f.create(copied), copied)
	fr := file(t, resp, "01 Dune.mp3")
	require.True(t, fr.AskingCopy)
	resp = f.change(fmt.Sprintf("/files/%d/copy", fr.ID), uploads.CopyAnswerPayload{ChangePayload: at(resp), Answer: models.UploadCopyAnswerAdd})
	require.Len(t, resp.Audiobooks, 1)
	assert.Nil(t, resp.Audiobooks[0].Join)
	b := book(t, resp, "Dune")
	require.NotNil(t, b.Question)
	resp = f.answer(resp, b.ID, models.UploadBookAnswerExisting)
	resp = f.add()
	require.Equal(t, models.UploadBookStatusAdded, resp.Books[0].Status, resp.Books[0].Error)

	assert.Len(t, f.fileTracks(audio[0].ID), 2)
	assert.Len(t, f.audioFiles(seeded.ID), 2)
}

// A copy left out of a Book that's then added can still be added anyway, to
// the Book it became.
func TestUpload_ACopyLeftOutOfAnAddedBookCanStillBeAdded(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	path := dune(t, src)
	seeded := f.seed(filepath.Join(f.libDir, "Dune"), "Dune", func(dir string) {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "Dune.epub"), data, 0o644))
	})
	require.NoError(t, os.MkdirAll(filepath.Join(src, "Dune"), 0o755))
	epub := source{path: filepath.Join(src, "Dune", "Dune.epub"), folder: "Dune"}
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(epub.path, data, 0o644))
	audio := mp3(t, src, "Dune", "01 Dune.mp3", testgen.MP3Options{Title: "One", Album: "Dune", Composer: "Scott Brick", Track: "1"})

	resp := f.sendAll(f.create(epub, audio), epub, audio)
	require.Len(t, resp.Books, 1)
	copied := file(t, resp, "Dune.epub")
	require.True(t, copied.AskingCopy)
	resp = f.answerCopy(resp, copied.ID, models.UploadCopyAnswerLeaveOut)
	b := book(t, resp, "Dune")
	require.NotNil(t, b.Question)
	resp = f.answer(resp, b.ID, models.UploadBookAnswerExisting)
	resp = f.add()
	require.Equal(t, models.UploadBookStatusAdded, book(t, resp, "Dune").Status)
	assert.Len(t, f.libraryBook(seeded.ID).Files, 2)
	assert.False(t, resp.Pending)
	// Not complete while the copy can still be added.
	assert.False(t, resp.Complete)

	resp = f.answerCopy(resp, copied.ID, models.UploadCopyAnswerAdd)
	assert.True(t, resp.Pending)
	var going *uploads.UploadBookResponse
	for i := range resp.Books {
		if resp.Books[i].Status == models.UploadBookStatusReview {
			going = &resp.Books[i]
		}
	}
	require.NotNil(t, going)
	require.NotNil(t, going.TargetBookID)
	assert.Equal(t, seeded.ID, *going.TargetBookID)
	assert.Zero(t, resp.QuestionsLeft)
	// Only the copy goes in it; what was added stays in its own Book.
	for _, fr := range resp.Files {
		require.NotNil(t, fr.UploadBookID)
		if fr.ID == copied.ID {
			assert.Equal(t, going.ID, *fr.UploadBookID)
		} else {
			assert.NotEqual(t, going.ID, *fr.UploadBookID, fr.Name)
		}
	}
	require.Len(t, resp.Audiobooks, 1)
	assert.NotEqual(t, going.ID, resp.Audiobooks[0].UploadBookID)
	resp = f.add()
	assert.Len(t, f.libraryBook(seeded.ID).Files, 3)
	assert.False(t, resp.Pending)
	assert.True(t, resp.Complete)
}

// The order of a copy's Tracks isn't asked while whether to add it is.
func TestUpload_TheOrderOfACopyWaitsForItsCopyQuestion(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{notOrganized: true})
	seeded := f.seed(filepath.Join(f.libDir, "[Frank Herbert] Hours"), "Hours", func(dir string) {
		mp3(t, dir, "", "Opening.mp3", testgen.MP3Options{Title: "Opening", Composer: "Scott Brick", Duration: 2})
		mp3(t, dir, "", "Closing.mp3", testgen.MP3Options{Title: "Closing", Composer: "Scott Brick", Duration: 3})
	})
	audio := f.audioFiles(seeded.ID)
	require.Len(t, audio, 1)
	src := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(src, "Hours"), 0o755))
	var sources []source
	for _, track := range f.fileTracks(audio[0].ID) {
		data, err := os.ReadFile(track.Filepath)
		require.NoError(t, err)
		s := source{path: filepath.Join(src, "Hours", filepath.Base(track.Filepath)), folder: "Hours"}
		require.NoError(t, os.WriteFile(s.path, data, 0o600))
		sources = append(sources, s)
	}

	resp := f.sendAll(f.create(sources...), sources...)
	require.Len(t, resp.Audiobooks, 1)
	assert.False(t, resp.Audiobooks[0].AsksOrder)
	assert.False(t, resp.Audiobooks[0].AskingOrder)
	assert.Equal(t, 1, resp.QuestionsLeft)
	var asker int
	for _, fr := range resp.Files {
		if fr.AskingCopy {
			asker = fr.ID
		}
	}
	require.NotZero(t, asker)

	resp = f.answerCopy(resp, asker, models.UploadCopyAnswerAdd)
	assert.True(t, resp.Audiobooks[0].AsksOrder)
	assert.True(t, resp.Audiobooks[0].AskingOrder)
}

func TestUpload_AddsAnotherRecordingBesideTheBooksAudiobook(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	seeded := f.seedDiscs(1, 2)
	require.Len(t, f.audioFiles(seeded.ID), 1)

	src := t.TempDir()
	sources := audiobook(t, src, "Dune", 2)
	resp := f.sendAll(f.create(sources...), sources...)
	require.Len(t, resp.Audiobooks, 1)
	ab := resp.Audiobooks[0]
	require.True(t, ab.AskingJoin)
	resp = f.audiobookChange(ab.ID, "answer", uploads.AudiobookAnswerPayload{ChangePayload: at(resp), Answer: models.UploadAudiobookAnswerSeparate, JoinFileID: ab.Join.ID})
	assert.Zero(t, resp.QuestionsLeft)
	resp = f.add()
	assert.Equal(t, models.UploadBookStatusAdded, resp.Books[0].Status, resp.Books[0].Error)
	require.Len(t, f.libraryBooks(), 1)
	assert.Len(t, f.audioFiles(seeded.ID), 2)
	f.scan()
	files := f.audioFiles(seeded.ID)
	require.Len(t, files, 2)
	for _, file := range files {
		assert.Len(t, f.fileTracks(file.ID), 2)
	}
}

func TestUpload_AnAudiobookCanMakeANewBookInstead(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	seeded := f.seedDiscs(1)
	src := t.TempDir()
	sources := audiobook(t, src, "Dune", 2)
	resp := f.sendAll(f.create(sources...), sources...)
	ab := resp.Audiobooks[0]
	require.True(t, ab.AskingJoin)
	resp = f.audiobookChange(ab.ID, "answer", uploads.AudiobookAnswerPayload{ChangePayload: at(resp), Answer: uploads.UploadAudiobookAnswerNew, JoinFileID: ab.Join.ID})
	assert.Zero(t, resp.QuestionsLeft)
	assert.False(t, resp.Audiobooks[0].AskingJoin)
	f.add()
	books := f.libraryBooks()
	require.Len(t, books, 2)
	assert.Len(t, f.audioFiles(seeded.ID), 1)
}

func ptrValue(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// An audiobook answered to join a library File as Tracks, then left a copy
// as a whole when its new Track is taken out, is another recording once
// added anyway, not a join that no longer fits.
func TestUpload_AJoinAnswerDoesntBlockAddingAWholeCopy(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	seeded := f.seedDiscs(1, 3)
	audio := f.audioFiles(seeded.ID)
	require.Len(t, audio, 1)
	src := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(src, "Dune", "Disc 1"), 0o755))
	data, err := os.ReadFile(f.fileTracks(audio[0].ID)[0].Filepath)
	require.NoError(t, err)
	copied := source{path: filepath.Join(src, "Dune", "Disc 1", "01 Dune.mp3"), folder: "Dune/Disc 1"}
	require.NoError(t, os.WriteFile(copied.path, data, 0o600))
	disc := mp3(t, src, "Dune/Disc 2", "01 Dune.mp3", testgen.MP3Options{Title: "Disc 2", Album: "Dune", Composer: "Scott Brick", Track: "1", Disc: "2", Duration: 2})

	resp := f.sendAll(f.create(copied, disc), copied, disc)
	require.Len(t, resp.Audiobooks, 1)
	ab := resp.Audiobooks[0]
	require.True(t, ab.AskingJoin)
	resp = f.audiobookChange(ab.ID, "answer", uploads.AudiobookAnswerPayload{ChangePayload: at(resp), Answer: models.UploadAudiobookAnswerTracks, JoinFileID: ab.Join.ID})
	require.Zero(t, resp.QuestionsLeft)

	var newID, copyID int
	for _, fr := range resp.Files {
		if fr.Folder == "Dune/Disc 2" {
			newID = fr.ID
		} else {
			copyID = fr.ID
		}
	}
	rec := f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/files/%d/remove", newID), at(resp))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	resp = decode[uploads.UploadResponse](t, rec)
	require.True(t, file(t, resp, "01 Dune.mp3").AskingCopy)
	resp = f.answerCopy(resp, copyID, models.UploadCopyAnswerAdd)
	require.Zero(t, resp.QuestionsLeft)

	resp = f.add()
	b := resp.Books[0]
	require.Equal(t, models.UploadBookStatusAdded, b.Status, b.Error)
	assert.Len(t, f.audioFiles(seeded.ID), 2)
}

// A Track chosen twice, added once and then added anyway, is an audiobook
// of its own in the review, leaving the added one's record alone.
func TestUpload_ATrackChosenTwiceAddedAnywayIsItsOwnAudiobook(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	first := mp3(t, src, "A", "01 Dune.mp3", testgen.MP3Options{Title: "One", Album: "Dune", Composer: "Scott Brick", Track: "1"})
	require.NoError(t, os.MkdirAll(filepath.Join(src, "B"), 0o755))
	data, err := os.ReadFile(first.path)
	require.NoError(t, err)
	again := source{path: filepath.Join(src, "B", "01 Dune.mp3"), folder: "B"}
	require.NoError(t, os.WriteFile(again.path, data, 0o600))

	f.sendAll(f.create(first, again), first, again)
	resp := f.add()
	require.False(t, resp.Pending)
	// Either copy can be the one added: its Book is first when its file
	// is inspected first.
	var keptID, twiceID int
	for _, fr := range resp.Files {
		if fr.Status == models.UploadFileStatusAdded {
			keptID = fr.ID
		} else {
			twiceID = fr.ID
		}
	}
	require.NotZero(t, keptID)
	require.NotZero(t, twiceID)
	added := uploadFileResp(t, resp, keptID)
	require.NotNil(t, added.UploadAudiobookID)

	resp = f.answerCopy(resp, twiceID, models.UploadCopyAnswerAdd)
	twice := uploadFileResp(t, resp, twiceID)
	require.NotNil(t, twice.UploadAudiobookID)
	assert.NotEqual(t, *added.UploadAudiobookID, *twice.UploadAudiobookID)
	for _, a := range resp.Audiobooks {
		switch a.ID {
		case *added.UploadAudiobookID:
			assert.Equal(t, *added.UploadBookID, a.UploadBookID)
			assert.Equal(t, []int{keptID}, a.FileIDs)
		case *twice.UploadAudiobookID:
			assert.Equal(t, *twice.UploadBookID, a.UploadBookID)
			assert.Equal(t, []int{twiceID}, a.FileIDs)
		}
	}
}

func uploadFileResp(t *testing.T, resp uploads.UploadResponse, id int) uploads.UploadFileResponse {
	t.Helper()
	for _, fr := range resp.Files {
		if fr.ID == id {
			return fr
		}
	}
	require.Failf(t, "no such file", "file %d", id)
	return uploads.UploadFileResponse{}
}

// An audiobook left out as a copy of a Book's, whose Book is then added with
// the rest, can still be added anyway from any of its Tracks: they all go,
// as one more recording.
func TestUpload_AnAudiobookLeftOutOfAnAddedBookCanStillBeAdded(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	seeded := f.seed(filepath.Join(f.libDir, "[Frank Herbert] Dune"), "Dune", func(dir string) {
		mp3(t, dir, "", "01 Dune.mp3", testgen.MP3Options{Title: "One", Album: "Dune", Composer: "Scott Brick", Track: "1", Duration: 2})
		mp3(t, dir, "", "02 Dune.mp3", testgen.MP3Options{Title: "Two", Album: "Dune", Composer: "Scott Brick", Track: "2", Duration: 2})
	})
	audio := f.audioFiles(seeded.ID)
	require.Len(t, audio, 1)
	src := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(src, "Dune"), 0o755))
	sources := []source{{path: dune(t, filepath.Join(src, "Dune")), folder: "Dune"}}
	for _, track := range f.fileTracks(audio[0].ID) {
		data, err := os.ReadFile(track.Filepath)
		require.NoError(t, err)
		s := source{path: filepath.Join(src, "Dune", filepath.Base(track.Filepath)), folder: "Dune"}
		require.NoError(t, os.WriteFile(s.path, data, 0o600))
		sources = append(sources, s)
	}

	resp := f.sendAll(f.create(sources...), sources...)
	var asker, other int
	for _, fr := range resp.Files {
		switch {
		case fr.AskingCopy:
			asker = fr.ID
		case fr.FileType != nil && *fr.FileType == models.FileTypeMP3:
			other = fr.ID
		}
	}
	require.NotZero(t, asker)
	require.NotZero(t, other)
	resp = f.answerCopy(resp, asker, models.UploadCopyAnswerLeaveOut)
	resp = f.answer(resp, book(t, resp, "Dune").ID, models.UploadBookAnswerExisting)
	resp = f.add()
	require.Len(t, f.libraryBook(seeded.ID).Files, 2)
	assert.False(t, resp.Complete)

	resp = f.answerCopy(resp, other, models.UploadCopyAnswerAdd)
	require.Zero(t, resp.QuestionsLeft)
	resp = f.add()
	assert.True(t, resp.Complete)
	added := f.audioFiles(seeded.ID)
	require.Len(t, added, 2)
	for _, a := range added {
		assert.Len(t, f.fileTracks(a.ID), 2)
	}
}

// An audiobook left out as a copy and added anyway keeps the order the user
// gave its Tracks, though a Track chosen twice stays left out.
func TestUpload_AnAudiobookAddedAnywayKeepsItsOrder(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	seeded := f.seed(filepath.Join(f.libDir, "[Frank Herbert] Dune"), "Dune", func(dir string) {
		mp3(t, dir, "", "01 Dune.mp3", testgen.MP3Options{Title: "One", Album: "Dune", Composer: "Scott Brick", Track: "1", Duration: 2})
		mp3(t, dir, "", "02 Dune.mp3", testgen.MP3Options{Title: "Two", Album: "Dune", Composer: "Scott Brick", Track: "2", Duration: 2})
	})
	audio := f.audioFiles(seeded.ID)
	require.Len(t, audio, 1)
	src := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(src, "Dune"), 0o755))
	sources := []source{{path: dune(t, filepath.Join(src, "Dune")), folder: "Dune"}}
	for _, track := range f.fileTracks(audio[0].ID) {
		data, err := os.ReadFile(track.Filepath)
		require.NoError(t, err)
		s := source{path: filepath.Join(src, "Dune", filepath.Base(track.Filepath)), folder: "Dune"}
		require.NoError(t, os.WriteFile(s.path, data, 0o600))
		sources = append(sources, s)
	}
	data, err := os.ReadFile(sources[1].path)
	require.NoError(t, err)
	again := source{path: filepath.Join(src, "Dune", "Again.mp3"), folder: "Dune"}
	require.NoError(t, os.WriteFile(again.path, data, 0o600))
	sources = append(sources, again)

	resp := f.sendAll(f.create(sources...), sources...)
	require.Len(t, resp.Audiobooks, 1)
	ab := resp.Audiobooks[0]
	require.Len(t, ab.FileIDs, 2)
	one, two := ab.FileIDs[0], ab.FileIDs[1]
	// Either copy of the first Track can be the one in the audiobook: it's
	// the one checked first.
	twiceID := file(t, resp, "Again.mp3").ID
	if twiceID == one {
		twiceID = file(t, resp, filepath.Base(sources[1].path)).ID
	}
	resp = f.audiobookChange(ab.ID, "order", uploads.TrackOrderPayload{ChangePayload: at(resp), FileIDs: []int{two, one}})
	resp = f.answerCopy(resp, two, models.UploadCopyAnswerLeaveOut)
	resp = f.answer(resp, book(t, resp, "Dune").ID, models.UploadBookAnswerExisting)
	resp = f.add()
	require.Len(t, f.libraryBook(seeded.ID).Files, 2)

	resp = f.answerCopy(resp, one, models.UploadCopyAnswerAdd)
	moved := uploadFileResp(t, resp, one)
	require.NotNil(t, moved.UploadAudiobookID)
	for _, a := range resp.Audiobooks {
		if a.ID == *moved.UploadAudiobookID {
			assert.True(t, a.Pinned)
			assert.Equal(t, []int{two, one}, a.FileIDs)
		}
	}
	twice := uploadFileResp(t, resp, twiceID)
	assert.NotEqual(t, moved.UploadAudiobookID, twice.UploadAudiobookID)
}

// Once the user can't reach the library a disc joined a File in, the record
// shows nothing of that File, and a copy left out can't go to its Book.
func TestUpload_NothingOfALibraryTheUserLostShowsOrTakesCopies(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	annex := f.addLibrary("Annex", false)
	f.user = f.insertUser("both", models.RoleLibrarian, &f.lib.ID)
	_, err := f.db.NewInsert().Model(&models.UserLibraryAccess{UserID: f.user.ID, LibraryID: &annex.ID}).Exec(f.ctx)
	require.NoError(t, err)
	src := t.TempDir()
	epub := dune(t, src)
	seeded := f.seed(filepath.Join(annex.LibraryPaths[0].Filepath, "[Frank Herbert] Dune"), "Dune", func(dir string) {
		data, err := os.ReadFile(epub)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "Dune.epub"), data, 0o644))
		for _, d := range []int{1, 3} {
			mp3(t, dir, fmt.Sprintf("Disc %d", d), "01 Dune.mp3", testgen.MP3Options{Title: fmt.Sprintf("Disc %d", d), Album: "Dune", Composer: "Scott Brick", Track: "1", Disc: strconv.Itoa(d), Duration: 2})
		}
	})
	require.NoError(t, os.MkdirAll(filepath.Join(src, "Dune"), 0o755))
	copied := source{path: filepath.Join(src, "Dune", "Dune.epub"), folder: "Dune"}
	data, err := os.ReadFile(epub)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(copied.path, data, 0o600))
	disc := mp3(t, src, "Dune/Disc 2", "01 Dune.mp3", testgen.MP3Options{Title: "Disc 2", Album: "Dune", Composer: "Scott Brick", Track: "1", Disc: "2", Duration: 2})

	resp := f.sendAll(f.create(copied, disc), copied, disc)
	copyID := file(t, resp, "Dune.epub").ID
	resp = f.answerCopy(resp, copyID, models.UploadCopyAnswerLeaveOut)
	require.Len(t, resp.Audiobooks, 1)
	ab := resp.Audiobooks[0]
	require.True(t, ab.AskingJoin)
	resp = f.audiobookChange(ab.ID, "answer", uploads.AudiobookAnswerPayload{ChangePayload: at(resp), Answer: models.UploadAudiobookAnswerTracks, JoinFileID: ab.Join.ID})
	require.Zero(t, resp.QuestionsLeft)
	resp = f.add()
	require.Equal(t, models.UploadBookStatusAdded, resp.Books[0].Status, resp.Books[0].Error)
	require.NotNil(t, resp.Audiobooks[0].Joined)
	require.Len(t, f.audioFiles(seeded.ID), 1)

	_, err = f.db.NewDelete().Model((*models.UserLibraryAccess)(nil)).Where("user_id = ?", f.user.ID).Where("library_id = ?", annex.ID).Exec(f.ctx)
	require.NoError(t, err)
	resp = f.current()
	assert.Nil(t, resp.Audiobooks[0].Joined)
	// Nor can the copy be added there, so the Upload is done.
	assert.False(t, resp.Books[0].TakesCopies)
	assert.True(t, resp.Complete)
	rec := f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/files/%d/copy", copyID), uploads.CopyAnswerPayload{ChangePayload: at(resp), Answer: models.UploadCopyAnswerAdd})
	assert.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
}

// A disc folder the library already had, as one holding only junk, stays
// with what it holds when a join into it is taken back.
func TestUpload_TakingBackAJoinKeepsADiscFolderTheLibraryHad(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{notOrganized: true})
	seeded := f.seedDiscs(1, 3)
	dir := filepath.Join(f.libDir, "[Frank Herbert] Dune")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "Disc 2"), 0o755))
	junk := filepath.Join(dir, "Disc 2", ".DS_Store")
	require.NoError(t, os.WriteFile(junk, []byte("x"), 0o600))

	src := t.TempDir()
	disc := []source{mp3(t, src, "Disc 2", "01 Dune.mp3", testgen.MP3Options{Title: "Disc 2", Album: "Dune", Composer: "Scott Brick", Track: "1", Disc: "2", Duration: 2})}
	resp := f.sendAll(f.create(disc...), disc...)
	ab := resp.Audiobooks[0]
	resp = f.audiobookChange(ab.ID, "answer", uploads.AudiobookAnswerPayload{ChangePayload: at(resp), Answer: models.UploadAudiobookAnswerTracks, JoinFileID: ab.Join.ID})
	resp = f.add()
	require.Equal(t, models.UploadBookStatusAdded, resp.Books[0].Status, resp.Books[0].Error)
	assert.FileExists(t, filepath.Join(dir, "Disc 2", "01 Dune.mp3"))

	_, err := f.db.NewUpdate().Model((*models.UploadBook)(nil)).Set("status = ?", models.UploadBookStatusAdding).Where("id = ?", resp.Books[0].ID).Exec(f.ctx)
	require.NoError(t, err)
	_, err = f.db.NewUpdate().Model((*models.UploadFile)(nil)).Set("status = ?", models.UploadFileStatusReady).Where("upload_id = ?", resp.ID).Exec(f.ctx)
	require.NoError(t, err)
	f.service().Stop()
	f.start()
	assert.Equal(t, models.UploadBookStatusReview, f.current().Books[0].Status)
	assert.Len(t, f.fileTracks(f.audioFiles(seeded.ID)[0].ID), 2)
	assert.FileExists(t, junk)
}

// A disc folder that's a link elsewhere isn't one to put a joined disc in.
func TestUpload_AJoinedDiscNeverGoesThroughALinkedFolder(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{notOrganized: true})
	f.seedDiscs(1, 3)
	dir := filepath.Join(f.libDir, "[Frank Herbert] Dune")
	outside := t.TempDir()
	require.NoError(t, os.Symlink(outside, filepath.Join(dir, "Disc 2")))

	src := t.TempDir()
	disc := []source{mp3(t, src, "Disc 2", "01 Dune.mp3", testgen.MP3Options{Title: "Disc 2", Album: "Dune", Composer: "Scott Brick", Track: "1", Disc: "2", Duration: 2})}
	resp := f.sendAll(f.create(disc...), disc...)
	ab := resp.Audiobooks[0]
	assert.Equal(t, []string{"01 Dune.mp3"}, ab.JoinPaths)
	resp = f.audiobookChange(ab.ID, "answer", uploads.AudiobookAnswerPayload{ChangePayload: at(resp), Answer: models.UploadAudiobookAnswerTracks, JoinFileID: ab.Join.ID})
	resp = f.add()
	require.Equal(t, models.UploadBookStatusAdded, resp.Books[0].Status, resp.Books[0].Error)
	entries, err := os.ReadDir(outside)
	require.NoError(t, err)
	assert.Empty(t, entries)
	assert.FileExists(t, filepath.Join(dir, "01 Dune.mp3"))
}

// A joined Track named like one of the File's own is shown with the name it
// gets beside it, and gets that name.
func TestUpload_AJoinedTrackNamedLikeTheFilesOwnShowsItsNewName(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{notOrganized: true})
	seeded := f.seed(filepath.Join(f.libDir, "[Frank Herbert] Dune"), "Dune", func(dir string) {
		mp3(t, dir, "", "01 Dune.mp3", testgen.MP3Options{Title: "One", Album: "Dune", Composer: "Scott Brick", Track: "1", Duration: 2})
		mp3(t, dir, "", "03 Dune.mp3", testgen.MP3Options{Title: "Three", Album: "Dune", Composer: "Scott Brick", Track: "3", Duration: 2})
	})
	audio := f.audioFiles(seeded.ID)
	require.Len(t, audio, 1)

	src := t.TempDir()
	track := []source{mp3(t, src, "Dune", "01 Dune.mp3", testgen.MP3Options{Title: "Two", Album: "Dune", Composer: "Scott Brick", Track: "2", Duration: 3})}
	resp := f.sendAll(f.create(track...), track...)
	require.Len(t, resp.Audiobooks, 1)
	ab := resp.Audiobooks[0]
	require.True(t, ab.AskingJoin)
	assert.Equal(t, []string{"01 Dune (2).mp3"}, ab.JoinPaths)
	resp = f.audiobookChange(ab.ID, "answer", uploads.AudiobookAnswerPayload{ChangePayload: at(resp), Answer: models.UploadAudiobookAnswerTracks, JoinFileID: ab.Join.ID})
	resp = f.add()
	require.Equal(t, models.UploadBookStatusAdded, resp.Books[0].Status, resp.Books[0].Error)
	require.NotNil(t, resp.Audiobooks[0].Joined)
	assert.Equal(t, []string{"01 Dune (2).mp3"}, resp.Audiobooks[0].Joined.Paths)
}

// Joined Tracks that share a name are numbered in the order they join, as
// shown before they're added, whatever order the user put them in.
func TestUpload_JoinedTracksSharingANameShowTheNamesTheyGet(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{notOrganized: true})
	f.seed(filepath.Join(f.libDir, "[Frank Herbert] Dune"), "Dune", func(dir string) {
		mp3(t, dir, "", "01 Dune.mp3", testgen.MP3Options{Title: "One", Album: "Dune", Composer: "Scott Brick", Track: "1", Duration: 2})
		mp3(t, dir, "", "05 Dune.mp3", testgen.MP3Options{Title: "Five", Album: "Dune", Composer: "Scott Brick", Track: "5", Duration: 2})
	})

	src := t.TempDir()
	tracks := []source{
		mp3(t, src, "Dune/A", "Part.mp3", testgen.MP3Options{Title: "Two", Album: "Dune", Composer: "Scott Brick", Track: "2", Duration: 3}),
		mp3(t, src, "Dune/B", "Part.mp3", testgen.MP3Options{Title: "Three", Album: "Dune", Composer: "Scott Brick", Track: "3", Duration: 4}),
	}
	resp := f.sendAll(f.create(tracks...), tracks...)
	require.Len(t, resp.Audiobooks, 1)
	ab := resp.Audiobooks[0]
	require.NotNil(t, ab.Join)
	require.Len(t, ab.FileIDs, 2)
	trackSlot := func(id int) uploads.UploadTrackSlot { return uploads.UploadTrackSlot{TrackID: &id} }
	fileSlot := func(id int) uploads.UploadTrackSlot { return uploads.UploadTrackSlot{FileID: &id} }
	order := []uploads.UploadTrackSlot{trackSlot(ab.Join.Tracks[0].ID), fileSlot(ab.FileIDs[1]), fileSlot(ab.FileIDs[0]), trackSlot(ab.Join.Tracks[1].ID)}
	resp = f.audiobookChange(ab.ID, "answer", uploads.AudiobookAnswerPayload{ChangePayload: at(resp), Answer: models.UploadAudiobookAnswerTracks, JoinFileID: ab.Join.ID, Order: order})
	ab = resp.Audiobooks[0]
	shown := map[int]string{}
	for i, id := range ab.FileIDs {
		shown[id] = ab.JoinPaths[i]
	}

	resp = f.add()
	require.Equal(t, models.UploadBookStatusAdded, resp.Books[0].Status, resp.Books[0].Error)
	ab = resp.Audiobooks[0]
	require.NotNil(t, ab.Joined)
	got := map[int]string{}
	for i, id := range ab.FileIDs {
		got[id] = ab.Joined.Paths[i]
	}
	assert.Equal(t, got, shown)
}

// A CD rip whose album tags name each disc ("Skeleton Key (Disc 01)") makes
// one audiobook of one Book named for the book, as a Scan of the folder does.
func TestUpload_DiscsTaggedAsAlbumsOfTheirOwnAreOneAudiobook(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	var sources []source
	for _, disc := range []string{"01", "02"} {
		for _, tr := range []string{"2", "1"} {
			sources = append(sources, mp3(t, src, "Skeleton Key by Anthony Horowitz/Skeleton Key (Disc "+disc+")", "Track0"+tr+".mp3",
				testgen.MP3Options{Title: "Track " + tr, Album: "Skeleton Key (Disc " + disc + ")", Composer: "Simon Prebble", Track: tr, Duration: 1}))
		}
	}

	resp := f.sendAll(f.create(sources...), sources...)
	require.Len(t, resp.Books, 1)
	assert.Equal(t, "Skeleton Key", resp.Books[0].Title)
	require.Len(t, resp.Audiobooks, 1)
	var order []string
	for _, id := range resp.Audiobooks[0].FileIDs {
		fr := uploadFileResp(t, resp, id)
		order = append(order, path.Base(fr.Folder)+"/"+fr.Name)
	}
	assert.Equal(t, []string{
		"Skeleton Key (Disc 01)/Track01.mp3", "Skeleton Key (Disc 01)/Track02.mp3",
		"Skeleton Key (Disc 02)/Track01.mp3", "Skeleton Key (Disc 02)/Track02.mp3",
	}, order)

	resp = f.add()
	require.Equal(t, models.UploadBookStatusAdded, resp.Books[0].Status, resp.Books[0].Error)
	books := f.libraryBooks()
	require.Len(t, books, 1)
	assert.Equal(t, "Skeleton Key", books[0].Title)
}

// One disc's album keeps its disc marker, as a Scan titles it, since
// nothing says the Book has more discs.
func TestUpload_OneDiscTaggedAsItsDiscKeepsItsAlbum(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		mp3(t, src, "Skeleton Key", "01.mp3", testgen.MP3Options{Title: "Track 1", Album: "Skeleton Key (Disc 01)", Composer: "Simon Prebble", Track: "1", Duration: 1}),
		mp3(t, src, "Skeleton Key", "02.mp3", testgen.MP3Options{Title: "Track 2", Album: "Skeleton Key (Disc 01)", Composer: "Simon Prebble", Track: "2", Duration: 1}),
	}
	resp := f.sendAll(f.create(sources...), sources...)
	require.Len(t, resp.Books, 1)
	assert.Equal(t, "Skeleton Key (Disc 01)", resp.Books[0].Title)

	resp = f.add()
	require.Equal(t, models.UploadBookStatusAdded, resp.Books[0].Status, resp.Books[0].Error)
	books := f.libraryBooks()
	require.Len(t, books, 1)
	assert.Equal(t, "Skeleton Key (Disc 01)", books[0].Title)
}

// Album tags that are only disc markers say nothing of the book, so the
// added Book keeps the title the review showed, its folder's name, rather
// than its first Track's title.
func TestUpload_AlbumsOfOnlyADiscMarkerTitleTheBookByItsFolder(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		mp3(t, src, "Dune", "01.mp3", testgen.MP3Options{Title: "Prologue", Album: "Disc 1", Composer: "Scott Brick", Track: "1", Duration: 1}),
		mp3(t, src, "Dune", "02.mp3", testgen.MP3Options{Title: "Arrakis", Album: "Disc 2", Composer: "Scott Brick", Track: "2", Duration: 1}),
	}
	resp := f.sendAll(f.create(sources...), sources...)
	require.Len(t, resp.Books, 1)
	require.Len(t, resp.Audiobooks, 1)
	assert.Equal(t, "Dune", resp.Books[0].Title)

	resp = f.add()
	require.Equal(t, models.UploadBookStatusAdded, resp.Books[0].Status, resp.Books[0].Error)
	books := f.libraryBooks()
	require.Len(t, books, 1)
	assert.Equal(t, "Dune", books[0].Title)
}

// One M4B is titled by its title tag, as a Scan titles it: its album may
// name its series rather than the book.
func TestUpload_OneM4BIsTitledByItsTitle(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	s := source{path: testgen.GenerateM4B(t, src, "Dune.m4b", testgen.M4BOptions{Title: "Dune Messiah", Album: "Dune Chronicles", Artist: "Frank Herbert", Composer: "Scott Brick", Duration: 1})}
	resp := f.sendAll(f.create(s), s)
	require.Len(t, resp.Books, 1)
	assert.Equal(t, "Dune Messiah", resp.Books[0].Title)

	resp = f.add()
	require.Equal(t, models.UploadBookStatusAdded, resp.Books[0].Status, resp.Books[0].Error)
	books := f.libraryBooks()
	require.Len(t, books, 1)
	assert.Equal(t, "Dune Messiah", books[0].Title)
}

// One M4B chosen twice adds one file, so it's titled as one M4B is.
func TestUpload_OneM4BChosenTwiceIsTitledByItsTitle(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	p := testgen.GenerateM4B(t, src, "Dune.m4b", testgen.M4BOptions{Title: "Dune Messiah", Album: "Dune Chronicles", Artist: "Frank Herbert", Composer: "Scott Brick", Duration: 1})
	sources := []source{{path: p}, {path: p, folder: "Backup"}}
	resp := f.sendAll(f.create(sources...), sources...)
	require.Len(t, resp.Books, 1, "%+v", resp.Books)
	assert.Equal(t, "Dune Messiah", resp.Books[0].Title)
}

// The first part of an M4B in several parts, arriving alone, is titled by
// the album the rest will share, not its own title, so it doesn't join an
// ebook named like that part before the rest arrive.
func TestUpload_AnM4BPartArrivingAloneIsTitledByItsAlbum(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	dir := filepath.Join(src, "Dune Chronicles")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	part := func(name, title string) source {
		return source{path: testgen.GenerateM4B(t, dir, name, testgen.M4BOptions{Title: title, Album: "Dune Chronicles", Artist: "Frank Herbert", Composer: "Scott Brick", Duration: 1}), folder: "Dune Chronicles"}
	}
	epub := source{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}
	sources := []source{epub, part("01 Dune.m4b", "Dune"), part("02 Dune Messiah.m4b", "Dune Messiah")}
	resp := f.sendAll(f.create(sources...), sources[:2]...)
	resp = f.sendAll(resp, sources[2])

	require.Len(t, resp.Books, 2, "%+v", resp.Books)
	ab := audiobookOf(t, resp, "01 Dune.m4b")
	assert.Len(t, ab.FileIDs, 2)
	assert.NotEqual(t, *file(t, resp, "Dune.epub").UploadBookID, ab.UploadBookID)
	for _, b := range resp.Books {
		if b.ID == ab.UploadBookID {
			assert.Equal(t, "Dune Chronicles", b.Title)
		}
	}
}

// An audiobook is titled by its first Track's album, in the order the
// Tracks play, as a Scan titles it, whatever order the files were chosen
// in: here the first has none, so its folder names it.
func TestUpload_AnAudiobookIsTitledByItsFirstTracksAlbum(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		mp3(t, src, "Collected Stories", "02.mp3", testgen.MP3Options{Title: "Two", Album: "Dune (Disc 02)", Composer: "Scott Brick", Track: "2", Duration: 1}),
		mp3(t, src, "Collected Stories", "01.mp3", testgen.MP3Options{Title: "One", Composer: "Scott Brick", Track: "1", Duration: 1}),
	}
	resp := f.sendAll(f.create(sources...), sources...)
	require.Len(t, resp.Books, 1, "%+v", resp.Books)
	require.Len(t, resp.Audiobooks, 1)
	assert.Equal(t, "Collected Stories", resp.Books[0].Title)
}

// An audiobook answered to join the library's File no longer joins it once
// another of its Book's makes a new Book instead, and says so.
func TestUpload_AnAudiobookNoLongerJoinsOnceItsBookIsNew(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	f.seedDiscs(1)
	src := t.TempDir()
	sources := audiobook(t, src, "Dune", 2)
	resp := f.sendAll(f.create(sources...), sources...)
	resp = f.audiobookChange(resp.Audiobooks[0].ID, "split", at(resp))
	one, two := audiobookOf(t, resp, "01 Dune.mp3"), audiobookOf(t, resp, "02 Dune.mp3")
	require.NotNil(t, one.Join)
	require.NotNil(t, two.Join)

	resp = f.audiobookChange(one.ID, "answer", uploads.AudiobookAnswerPayload{ChangePayload: at(resp), Answer: models.UploadAudiobookAnswerTracks, JoinFileID: one.Join.ID})
	assert.True(t, audiobookOf(t, resp, "01 Dune.mp3").Joins)
	assert.False(t, audiobookOf(t, resp, "02 Dune.mp3").Joins, "not answered yet")

	resp = f.audiobookChange(two.ID, "answer", uploads.AudiobookAnswerPayload{ChangePayload: at(resp), Answer: uploads.UploadAudiobookAnswerNew, JoinFileID: two.Join.ID})
	first := audiobookOf(t, resp, "01 Dune.mp3")
	assert.False(t, first.Joins)
	assert.False(t, audiobookOf(t, resp, "02 Dune.mp3").Joins)
}
