package uploads_test

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/aliases"
	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/people"
	"github.com/shishobooks/shisho/pkg/uploads"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The preview of a Book in the review must be the Book adding it makes.
// Each case fetches the preview, adds the Book, and compares the two, so
// any way the preview reads the files differently from the import shows
// here. When a field differs, the preview is what's wrong.

// bookView is what the preview must agree with the added Book on.
type bookView struct {
	Title       string
	Subtitle    string
	Description string
	Authors     []string
	Series      []string
	Genres      []string
	Tags        []string
	Files       []fileView
}

type fileView struct {
	Name        string
	Type        string
	Role        string
	Narrators   []string
	Publisher   string
	ReleaseDate string
	Language    string
	URL         string
	Abridged    string
	Identifiers []string
	PageCount   string
	Duration    string
	HasCover    bool
	CoverPage   string
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func num[T int | float64](p *T) string {
	if p == nil {
		return ""
	}
	return fmt.Sprint(*p)
}

func viewOf(b *models.Book) bookView {
	v := bookView{Title: b.Title, Subtitle: str(b.Subtitle), Description: str(b.Description)}
	for _, a := range b.Authors {
		v.Authors = append(v.Authors, fmt.Sprintf("%s|%s|%d", a.Person.Name, str(a.Role), a.SortOrder))
	}
	for _, s := range b.BookSeries {
		v.Series = append(v.Series, fmt.Sprintf("%s|%s|%s", s.Series.Name, num(s.SeriesNumber), str(s.SeriesNumberUnit)))
	}
	for _, g := range b.BookGenres {
		v.Genres = append(v.Genres, g.Genre.Name)
	}
	for _, t := range b.BookTags {
		v.Tags = append(v.Tags, t.Tag.Name)
	}
	for _, f := range b.Files {
		fv := fileView{
			Name:      str(f.Name),
			Type:      f.FileType,
			Role:      f.FileRole,
			Language:  str(f.Language),
			URL:       str(f.URL),
			PageCount: num(f.PageCount),
			Duration:  num(f.AudiobookDurationSeconds),
			HasCover:  f.CoverImageFilename != nil,
			CoverPage: num(f.CoverPage),
		}
		for _, n := range f.Narrators {
			fv.Narrators = append(fv.Narrators, n.Person.Name)
		}
		if f.Publisher != nil {
			fv.Publisher = f.Publisher.Name
		}
		if f.ReleaseDate != nil {
			fv.ReleaseDate = f.ReleaseDate.Format("2006-01-02")
		}
		if f.Abridged != nil {
			fv.Abridged = strconv.FormatBool(*f.Abridged)
		}
		for _, id := range f.Identifiers {
			fv.Identifiers = append(fv.Identifiers, id.Type+":"+id.Value)
		}
		v.Files = append(v.Files, fv)
	}
	return v
}

// preview fetches the preview of the Upload's Book bookID.
func (f *fixture) preview(bookID int) *models.Book {
	f.t.Helper()
	rec := f.do(f.user, http.MethodGet, fmt.Sprintf("/api/uploads/current/books/%d/preview", bookID), nil)
	require.Equal(f.t, http.StatusOK, rec.Code, rec.Body.String())
	p := decode[uploads.UploadBookPreview](f.t, rec)
	return &p.Book
}

// previewThenAdd previews the Upload's only Book, adds it, and checks the
// preview against the Book it made. It returns both.
func (f *fixture) previewThenAdd(resp uploads.UploadResponse) (preview, added *models.Book) {
	f.t.Helper()
	require.Len(f.t, resp.Books, 1)
	bookID := resp.Books[0].ID
	preview = f.preview(bookID)

	resp = f.add()
	require.Len(f.t, resp.Books, 1)
	require.NotNil(f.t, resp.Books[0].BookID, "the Book wasn't added: %v", resp.Books[0].Error)
	added, err := books.NewService(f.db, appsettings.NewService(f.db)).RetrieveBook(f.ctx, books.RetrieveBookOptions{ID: resp.Books[0].BookID})
	require.NoError(f.t, err)

	assert.Equal(f.t, viewOf(added), viewOf(preview))
	assert.Equal(f.t, added.LibraryID, preview.LibraryID)
	return preview, added
}

func TestPreview_IsTheBookAddingMakes(t *testing.T) {
	t.Parallel()
	seven := 7.0
	three := 3.0
	cases := []struct {
		name    string
		ffmpeg  bool
		sources func(t *testing.T, dir string) []source
	}{
		{
			name: "rich EPUB",
			sources: func(t *testing.T, dir string) []source {
				return []source{{path: testgen.GenerateEPUB(t, dir, "Dune.epub", testgen.EPUBOptions{
					Title:        "Dune",
					Authors:      []string{"Frank Herbert", "Brian Herbert"},
					Series:       "Dune Chronicles",
					SeriesNumber: &seven,
					Description:  "<p>A desert <b>planet</b>.</p>",
					Publisher:    "Chilton",
					Imprint:      "Ace",
					Language:     "fr",
					Date:         "1965-08-01",
					HasCover:     true,
					Identifiers:  []testgen.EPUBIdentifier{{Scheme: "ISBN", Value: "9780441172719"}},
				})}}
			},
		},
		{
			name: "CBZ with ComicInfo",
			sources: func(t *testing.T, dir string) []source {
				return []source{{path: testgen.GenerateCBZ(t, dir, "Saga 003.cbz", testgen.CBZOptions{
					Title:          "Chapter Three",
					Series:         "Saga",
					SeriesNumber:   &three,
					Writer:         "Brian K. Vaughan",
					Penciller:      "Fiona Staples",
					Publisher:      "Image",
					HasComicInfo:   true,
					PageCount:      4,
					CoverPageType:  "FrontCover",
					CoverPageIndex: 1,
				})}}
			},
		},
		{
			name: "PDF",
			sources: func(t *testing.T, dir string) []source {
				return []source{{path: testgen.GeneratePDF(t, dir, "Field Notes.pdf", testgen.PDFOptions{PageCount: 2})}}
			},
		},
		{
			name:   "M4B with narrators",
			ffmpeg: true,
			sources: func(t *testing.T, dir string) []source {
				return []source{{path: testgen.GenerateM4B(t, dir, "Dune.m4b", testgen.M4BOptions{
					Title:    "Dune",
					Artist:   "Frank Herbert",
					Composer: "Scott Brick, Euan Morton",
					Genre:    "Science Fiction",
					Duration: 2,
					HasCover: true,
				})}}
			},
		},
		{
			name:   "MP3 Tracks in disc folders",
			ffmpeg: true,
			sources: func(t *testing.T, dir string) []source {
				return []source{
					mp3(t, dir, "Dune/Disc 1", "01 Dune.mp3", testgen.MP3Options{Title: "One", Album: "Dune", Composer: "Scott Brick", Track: "1", Disc: "1", HasCover: true}),
					mp3(t, dir, "Dune/Disc 1", "02 Dune.mp3", testgen.MP3Options{Title: "Two", Album: "Dune", Composer: "Scott Brick", Track: "2", Disc: "1"}),
					mp3(t, dir, "Dune/Disc 2", "01 Dune.mp3", testgen.MP3Options{Title: "Three", Album: "Dune", Composer: "Scott Brick", Track: "1", Disc: "2"}),
				}
			},
		},
		{
			name:   "EPUB and M4B",
			ffmpeg: true,
			sources: func(t *testing.T, dir string) []source {
				sub := filepath.Join(dir, "Project Hail Mary")
				require.NoError(t, os.MkdirAll(sub, 0o755))
				return []source{
					{path: testgen.GenerateEPUB(t, sub, "Project Hail Mary.epub", testgen.EPUBOptions{Title: "Project Hail Mary", Authors: []string{"Andy Weir"}, Description: "From the ebook"}), folder: "Project Hail Mary"},
					{path: testgen.GenerateM4B(t, sub, "Project Hail Mary.m4b", testgen.M4BOptions{Title: "Project Hail Mary", Artist: "Andy Weir", Composer: "Ray Porter", Comment: "From the audiobook", Duration: 2}), folder: "Project Hail Mary"},
				}
			},
		},
		{
			name: "no title metadata",
			sources: func(t *testing.T, dir string) []source {
				return []source{{path: testgen.GenerateEPUB(t, dir, "[Andy Weir] The Martian v2.epub", testgen.EPUBOptions{})}}
			},
		},
		{
			name: "CBZ without ComicInfo",
			sources: func(t *testing.T, dir string) []source {
				return []source{{path: testgen.GenerateCBZ(t, dir, "Paper Girls 012.cbz", testgen.CBZOptions{PageCount: 2})}}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.ffmpeg {
				testgen.SkipIfNoFFmpeg(t)
			}
			f := newFixture(t, fixtureOptions{})
			sources := tc.sources(t, t.TempDir())
			resp := f.sendAll(f.create(sources...), sources...)
			preview, _ := f.previewThenAdd(resp)
			assert.Equal(t, 0, preview.ID)
			for _, file := range preview.Files {
				assert.Negative(t, file.ID)
			}
		})
	}
}

func TestPreview_FindsPeopleByAlias(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	person := &models.Person{LibraryID: f.lib.ID, Name: "Frank Herbert", SortName: "Herbert, Frank", SortNameSource: models.DataSourceFilepath}
	require.NoError(t, people.NewService(f.db).CreatePerson(f.ctx, person))
	require.NoError(t, aliases.NewService(f.db).AddAlias(f.ctx, aliases.PersonConfig, person.ID, "F. Herbert", f.lib.ID))

	src := testgen.GenerateEPUB(t, t.TempDir(), "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"F. Herbert", "Kevin J. Anderson", "f. herbert"}})
	resp := f.sendAll(f.create(source{path: src}), source{path: src})
	preview, _ := f.previewThenAdd(resp)
	require.NotEmpty(t, preview.Authors)
	assert.Equal(t, person.ID, preview.Authors[0].Person.ID)
	assert.Equal(t, 0, preview.Authors[1].Person.ID, "a person adding would create has no id yet")
}

func TestPreview_JoiningABookShowsItWithTheFilesAdded(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	f := newFixture(t, fixtureOptions{})
	seeded := f.seed(filepath.Join(f.libDir, "Dune"), "Dune", func(dir string) { dune(t, dir) })

	src := t.TempDir()
	edition := testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, Description: "Another edition", Publisher: "Ace", HasCover: true})
	audio := testgen.GenerateM4B(t, src, "Dune.m4b", testgen.M4BOptions{Title: "Dune", Artist: "Frank Herbert", Composer: "Scott Brick", Genre: "Classics", Duration: 2})
	sources := []source{{path: edition}, {path: audio}}
	resp := f.sendAll(f.create(sources...), sources...)
	b := book(t, resp, "Dune")
	resp = f.answer(resp, b.ID, models.UploadBookAnswerExisting)

	preview, added := f.previewThenAdd(resp)
	assert.Equal(t, seeded.ID, preview.ID)
	assert.Len(t, added.Files, 3)
}

func TestPreview_AddFilesShowsTheBookWithItsSupplements(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	seeded := f.seed(filepath.Join(f.libDir, "Dune"), "Dune", func(dir string) { dune(t, dir) })
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Messiah.epub", testgen.EPUBOptions{Title: "Dune Messiah", Authors: []string{"Frank Herbert"}, Language: "de"})},
		{path: testgen.GenerateCBZ(t, src, "Dune 001.cbz", testgen.CBZOptions{Title: "Dune", Series: "Dune", Writer: "Brian Herbert", HasComicInfo: true})},
		{path: writeFile(t, src, "Old.lit", "a LIT file")},
	}
	payload := uploads.CreateUploadPayload{BookID: &seeded.ID}
	for _, s := range sources {
		info, err := os.Stat(s.path)
		require.NoError(t, err)
		payload.Files = append(payload.Files, uploads.CreateUploadFile{Name: filepath.Base(s.path), Size: info.Size()})
	}
	rec := f.do(f.user, http.MethodPost, "/api/uploads", payload)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	resp := f.sendAll(decode[uploads.UploadResponse](t, rec), sources...)

	preview, _ := f.previewThenAdd(resp)
	assert.Equal(t, seeded.ID, preview.ID)
}

func TestPreview_ReadsWhatAFileWasConvertedTo(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installConverter("qa-replace", true, true)
	path := writeFile(t, t.TempDir(), "Story.qaw", "Once upon a time")
	resp := f.sendAll(f.create(source{path: path}), source{path: path})
	preview, _ := f.previewThenAdd(resp)
	require.Len(t, preview.Files, 1)
	assert.Equal(t, models.FileTypeEPUB, preview.Files[0].FileType)
	assert.Equal(t, -file(t, resp, "Story.qaw").ID, preview.Files[0].ID)
}

// heldPathOf is where the Upload's file id is held.
func (f *fixture) heldPathOf(id int) string {
	f.t.Helper()
	uf := &models.UploadFile{}
	require.NoError(f.t, f.db.NewSelect().Model(uf).Where("uf.id = ?", id).Scan(f.ctx))
	return f.service().HeldPath(uf)
}

func (f *fixture) get(path string) *httptest.ResponseRecorder {
	f.t.Helper()
	return f.do(f.user, http.MethodGet, "/api/uploads/current"+path, nil)
}

func TestPreview_CoverIsTheOneAddingGives(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(src, "Dune"), 0o755))
	sources := []source{
		{path: testgen.GenerateEPUB(t, filepath.Join(src, "Dune"), "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, HasCover: true}), folder: "Dune"},
		{path: writeFile(t, filepath.Join(src, "Dune"), "Map.lit", "a LIT file"), folder: "Dune"},
		{path: testgen.GenerateEPUB(t, src, "Emma.epub", testgen.EPUBOptions{Title: "Emma", Authors: []string{"Jane Austen"}})},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	duneID := file(t, resp, "Dune.epub").ID

	rec := f.get(fmt.Sprintf("/files/%d/cover", duneID))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "image/png", rec.Header().Get("Content-Type"))
	assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
	cover := rec.Body.Bytes()

	// Each preview File is keyed on its held file, so its cover and pages
	// are fetched again when the file is.
	for _, pf := range f.preview(book(t, resp, "Dune").ID).Files {
		assert.False(t, pf.UpdatedAt.IsZero(), "File %d", pf.ID)
	}

	// A size asks for a thumbnail, as the library's cover route gives.
	rec = f.get(fmt.Sprintf("/files/%d/cover?size=256&aspect=book", duneID))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "image/jpeg", rec.Header().Get("Content-Type"))
	assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
	thumb, _, err := image.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
	require.NoError(t, err)
	assert.Equal(t, []int{67, 100}, []int{thumb.Width, thumb.Height}, "cropped to a book's shape")
	assert.Equal(t, http.StatusUnprocessableEntity, f.get(fmt.Sprintf("/files/%d/cover?size=7", duneID)).Code)

	assert.Equal(t, http.StatusNotFound, f.get(fmt.Sprintf("/files/%d/cover", file(t, resp, "Emma.epub").ID)).Code, "a File with no cover")
	assert.Equal(t, http.StatusNotFound, f.get(fmt.Sprintf("/files/%d/cover", file(t, resp, "Map.lit").ID)).Code, "a supplement")
	assert.Equal(t, http.StatusNotFound, f.get("/files/99999/cover").Code)
	other := f.insertUser("other", models.RoleLibrarian, nil)
	assert.Equal(t, http.StatusNotFound, f.do(other, http.MethodGet, fmt.Sprintf("/api/uploads/current/files/%d/cover", duneID), nil).Code, "only the user's own")

	resp = f.add()
	added, err := books.NewService(f.db, appsettings.NewService(f.db)).RetrieveBook(f.ctx, books.RetrieveBookOptions{ID: book(t, resp, "Dune").BookID})
	require.NoError(t, err)
	var epub *models.File
	for _, file := range added.Files {
		if file.FileType == models.FileTypeEPUB {
			epub = file
		}
	}
	require.NotNil(t, epub)
	require.NotNil(t, epub.CoverImageFilename)
	stored, err := os.ReadFile(filepath.Join(filepath.Dir(epub.Filepath), *epub.CoverImageFilename))
	require.NoError(t, err)
	assert.Equal(t, stored, cover)
}

func TestPreview_ServesPagesOfHeldComicsAndPDFs(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateCBZ(t, src, "Saga 001.cbz", testgen.CBZOptions{Title: "Saga", Writer: "Brian K. Vaughan", HasComicInfo: true, PageCount: 3})},
		{path: testgen.GeneratePDF(t, src, "Field Notes.pdf", testgen.PDFOptions{PageCount: 2})},
		{path: testgen.GenerateEPUB(t, src, "Emma.epub", testgen.EPUBOptions{Title: "Emma", Authors: []string{"Jane Austen"}})},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	cbzID := file(t, resp, "Saga 001.cbz").ID
	pdfID := file(t, resp, "Field Notes.pdf").ID

	rec := f.get(fmt.Sprintf("/files/%d/pages/2", cbzID))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "image/png", rec.Header().Get("Content-Type"))
	assert.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
	assert.NotEmpty(t, rec.Body.Bytes())
	assert.Equal(t, http.StatusNotFound, f.get(fmt.Sprintf("/files/%d/pages/3", cbzID)).Code)
	assert.Equal(t, http.StatusNotFound, f.get(fmt.Sprintf("/files/%d/pages/-1", cbzID)).Code)
	assert.Equal(t, http.StatusUnprocessableEntity, f.get(fmt.Sprintf("/files/%d/pages/first", cbzID)).Code)

	rec = f.get(fmt.Sprintf("/files/%d/pages/1", pdfID))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "image/jpeg", rec.Header().Get("Content-Type"))
	rec = f.get(fmt.Sprintf("/files/%d/pages/1?size=128", pdfID))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, http.StatusUnprocessableEntity, f.get(fmt.Sprintf("/files/%d/pages/1?size=7", pdfID)).Code)
	assert.Equal(t, http.StatusNotFound, f.get(fmt.Sprintf("/files/%d/pages/2", pdfID)).Code)

	assert.Equal(t, http.StatusUnprocessableEntity, f.get(fmt.Sprintf("/files/%d/pages/0", file(t, resp, "Emma.epub").ID)).Code)
	assert.Equal(t, http.StatusNotFound, f.get("/files/99999/pages/0").Code)
	other := f.insertUser("other", models.RoleLibrarian, nil)
	assert.Equal(t, http.StatusNotFound, f.do(other, http.MethodGet, fmt.Sprintf("/api/uploads/current/files/%d/pages/0", cbzID), nil).Code, "only the user's own")
}

func TestPreview_WaitsForFilesToArrive(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	dune := source{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}
	comic := source{path: testgen.GenerateCBZ(t, src, "Saga 001.cbz", testgen.CBZOptions{PageCount: 2})}
	resp := f.create(dune, comic)
	assert.Equal(t, http.StatusUnprocessableEntity, f.get(fmt.Sprintf("/files/%d/pages/0", file(t, resp, "Saga 001.cbz").ID)).Code)
	assert.Equal(t, http.StatusUnprocessableEntity, f.get(fmt.Sprintf("/files/%d/cover", file(t, resp, "Dune.epub").ID)).Code)

	// Dune is in, but the comic chosen with it could still join its Book.
	f.send(file(t, resp, "Dune.epub"), dune.path, 4096)
	f.service().Wait()
	resp = f.current()
	duneBook := book(t, resp, "Dune")
	assert.Equal(t, http.StatusUnprocessableEntity, f.get(fmt.Sprintf("/books/%d/preview", duneBook.ID)).Code)
	assert.Equal(t, http.StatusUnprocessableEntity, f.get(fmt.Sprintf("/files/%d/cover", file(t, resp, "Dune.epub").ID)).Code)

	f.sendAll(resp, comic)
	assert.Equal(t, http.StatusOK, f.get(fmt.Sprintf("/books/%d/preview", duneBook.ID)).Code)
	assert.Equal(t, http.StatusNotFound, f.get("/books/99999/preview").Code)
}

func TestPreview_HeldFilesThatCantBeReadAreServerErrors(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root reads files without permission")
	}
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, HasCover: true})},
		{path: testgen.GenerateCBZ(t, src, "Saga 001.cbz", testgen.CBZOptions{PageCount: 2})},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	for _, name := range []string{"Dune.epub", "Saga 001.cbz"} {
		held := f.heldPathOf(file(t, resp, name).ID)
		require.NoError(t, os.Chmod(held, 0o000))
		t.Cleanup(func() { _ = os.Chmod(held, 0o644) })
	}
	assert.Equal(t, http.StatusInternalServerError, f.get(fmt.Sprintf("/files/%d/cover", file(t, resp, "Dune.epub").ID)).Code)
	assert.Equal(t, http.StatusInternalServerError, f.get(fmt.Sprintf("/files/%d/pages/0", file(t, resp, "Saga 001.cbz").ID)).Code)

	// One gone is not found.
	require.NoError(t, os.Remove(f.heldPathOf(file(t, resp, "Saga 001.cbz").ID)))
	assert.Equal(t, http.StatusNotFound, f.get(fmt.Sprintf("/files/%d/pages/0", file(t, resp, "Saga 001.cbz").ID)).Code)
}
