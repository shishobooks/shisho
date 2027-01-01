package uploads_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/libraries"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/uploads"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// These tests cover what an Upload asks before adding Books, the
// corrections the user makes, files added to Books already in a library,
// supplements, and Input Conversions.

// change posts a change to the current Upload and returns it after.
func (f *fixture) change(path string, payload any) uploads.UploadResponse {
	f.t.Helper()
	rec := f.do(f.user, http.MethodPost, "/api/uploads/current"+path, payload)
	require.Equal(f.t, http.StatusOK, rec.Code, rec.Body.String())
	f.service().Wait()
	return f.current()
}

// patch is change for the PATCH routes.
func (f *fixture) patch(path string, payload any) uploads.UploadResponse {
	f.t.Helper()
	rec := f.do(f.user, http.MethodPatch, "/api/uploads/current"+path, payload)
	require.Equal(f.t, http.StatusOK, rec.Code, rec.Body.String())
	f.service().Wait()
	return f.current()
}

func (f *fixture) answer(resp uploads.UploadResponse, bookID int, answer string) uploads.UploadResponse {
	f.t.Helper()
	payload := uploads.AnswerPayload{ChangePayload: at(resp), Answer: answer}
	for _, b := range resp.Books {
		if b.ID == bookID && b.MatchBookID != nil {
			payload.MatchBookID = *b.MatchBookID
		}
	}
	return f.change(fmt.Sprintf("/books/%d/answer", bookID), payload)
}

func (f *fixture) answerCopy(resp uploads.UploadResponse, fileID int, answer string) uploads.UploadResponse {
	f.t.Helper()
	return f.change(fmt.Sprintf("/files/%d/copy", fileID), uploads.CopyAnswerPayload{ChangePayload: at(resp), Answer: answer})
}

func (f *fixture) move(resp uploads.UploadResponse, fileID int, payload uploads.MovePayload) uploads.UploadResponse {
	f.t.Helper()
	payload.ChangePayload = at(resp)
	return f.change(fmt.Sprintf("/files/%d/move", fileID), payload)
}

// addLibrary makes another Library the fixture's user can access.
func (f *fixture) addLibrary(name string, organize bool) *models.Library {
	f.t.Helper()
	lib := &models.Library{
		Name:                  name,
		CoverAspectRatio:      "book",
		OrganizeFileStructure: organize,
		LibraryPaths:          []*models.LibraryPath{{Filepath: f.t.TempDir()}},
	}
	require.NoError(f.t, libraries.NewService(f.db).CreateLibrary(f.ctx, lib))
	return lib
}

// seed puts files in a library folder and scans them in, as the operator
// adding books by hand does, and returns the Book with title.
func (f *fixture) seed(dir string, title string, write func(dir string)) *models.Book {
	f.t.Helper()
	require.NoError(f.t, os.MkdirAll(dir, 0o755))
	write(dir)
	f.scan()
	for _, b := range f.libraryBooks() {
		if b.Title == title {
			return b
		}
	}
	f.t.Fatalf("no book %q after the scan", title)
	return nil
}

func (f *fixture) libraryBook(id int) *models.Book {
	f.t.Helper()
	b := &models.Book{}
	require.NoError(f.t, f.db.NewSelect().Model(b).Relation("Files").Relation("Files.Publisher").Where("b.id = ?", id).Scan(f.ctx))
	return b
}

func fileNames(files []*models.File) []string {
	var names []string
	for _, file := range files {
		names = append(names, filepath.Base(file.Filepath)+":"+file.FileRole)
	}
	slices.Sort(names)
	return names
}

func dune(t *testing.T, dir string) string {
	return testgen.GenerateEPUB(t, dir, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})
}

func TestUpload_AsksAboutCopiesOfLibraryFiles(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	path := dune(t, src)
	seeded := f.seed(filepath.Join(f.libDir, "Dune"), "Dune", func(dir string) {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "Dune.epub"), data, 0o644))
	})

	neuromancer := testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})
	sources := []source{{path: path, folder: "A"}, {path: neuromancer}}
	resp := f.create(sources...)
	resp = f.sendAll(resp, sources...)

	copied := file(t, resp, "Dune.epub")
	assert.True(t, copied.AskingCopy)
	require.NotNil(t, copied.CopyOfBookID)
	assert.Equal(t, seeded.ID, *copied.CopyOfBookID)
	assert.Equal(t, 1, resp.QuestionsLeft)
	// The copy's question comes first: nothing is asked about its Book yet.
	assert.Nil(t, book(t, resp, "Dune").Question)
	// Still asked while the file converts again for another Library.
	_, err := f.db.NewUpdate().Model((*models.UploadFile)(nil)).Set("status = ?", models.UploadFileStatusConverting).Where("id = ?", copied.ID).Exec(f.ctx)
	require.NoError(t, err)
	assert.True(t, file(t, f.current(), "Dune.epub").AskingCopy)
	assert.Equal(t, 1, f.current().QuestionsLeft)
	// And it can be answered then.
	assert.Equal(t, 0, f.answerCopy(f.current(), copied.ID, models.UploadCopyAnswerLeaveOut).QuestionsLeft)
	_, err = f.db.NewUpdate().Model((*models.UploadFile)(nil)).Set("status = ?", models.UploadFileStatusReady).Set("copy_answer = NULL").Where("id = ?", copied.ID).Exec(f.ctx)
	require.NoError(t, err)
	resp = f.current()

	// Add books waits for every answer.
	rec := f.do(f.user, http.MethodPost, "/api/uploads/current/add", at(resp))
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())

	resp = f.answerCopy(resp, copied.ID, models.UploadCopyAnswerLeaveOut)
	assert.Equal(t, 0, resp.QuestionsLeft)
	assert.True(t, book(t, resp, "Dune").LeftOut)
	resp = f.add()
	assert.Equal(t, models.UploadBookStatusAdded, book(t, resp, "Neuromancer").Status)
	assert.Equal(t, models.UploadBookStatusReview, book(t, resp, "Dune").Status)
	assert.Len(t, f.libraryBook(seeded.ID).Files, 1)

	// Added anyway, it's a file of the Book it's a copy of, unless the user
	// says otherwise.
	resp = f.answerCopy(resp, copied.ID, models.UploadCopyAnswerAdd)
	b := book(t, resp, "Dune")
	require.NotNil(t, b.Question)
	assert.Equal(t, uploads.QuestionInLibrary, *b.Question)
	assert.True(t, b.Asking)
	assert.Equal(t, seeded.ID, *b.MatchBookID)
	assert.Equal(t, 1, resp.QuestionsLeft)
	resp = f.answer(resp, b.ID, models.UploadBookAnswerExisting)
	assert.Equal(t, 0, resp.QuestionsLeft)
	assert.False(t, book(t, resp, "Dune").Asking)
	resp = f.add()
	assert.Equal(t, models.UploadBookStatusAdded, book(t, resp, "Dune").Status)
	assert.Equal(t, seeded.ID, *book(t, resp, "Dune").BookID)
	assert.Len(t, f.libraryBook(seeded.ID).Files, 2)
}

func TestUpload_LeavesOutAFileChosenTwice(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	path := dune(t, t.TempDir())
	again := filepath.Join(t.TempDir(), "Dune again.epub")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(again, data, 0o644))
	sources := []source{{path: path}, {path: again}}
	resp := f.sendAll(f.create(sources...), sources...)

	// The two are checked at once, so either may be the one left out.
	kept, twice := file(t, resp, "Dune.epub"), file(t, resp, "Dune again.epub")
	if twice.CopyOfUploadFileID == nil {
		kept, twice = twice, kept
	}
	require.NotNil(t, twice.CopyOfUploadFileID)
	assert.Equal(t, kept.ID, *twice.CopyOfUploadFileID)
	assert.Nil(t, kept.CopyOfUploadFileID)
	assert.Equal(t, models.UploadCopyAnswerLeaveOut, *twice.CopyAnswer)
	assert.Equal(t, 0, resp.QuestionsLeft)
	f.add()
	books := f.libraryBooks()
	require.Len(t, books, 1)
	assert.Len(t, books[0].Files, 1)
}

func TestUpload_AsksWhetherABookIsOneInALibrary(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	seeded := f.seed(filepath.Join(f.libDir, "Dune"), "Dune", func(dir string) { dune(t, dir) })
	src := t.TempDir()
	edition := testgen.GenerateEPUB(t, src, "Dune (Ace).epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, Description: "Another edition"})
	neuromancer := testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})
	sources := []source{{path: neuromancer}, {path: edition}}
	resp := f.create(sources...)

	// Nothing to ask until the file arrives, and then Add books waits.
	resp = f.sendAll(resp, sources[0])
	assert.Equal(t, 0, resp.QuestionsLeft)
	resp = f.sendAll(resp, sources[1])
	assert.Equal(t, 1, resp.QuestionsLeft)
	b := book(t, resp, "Dune")
	require.NotNil(t, b.Question)
	assert.Equal(t, uploads.QuestionInLibrary, *b.Question)
	assert.Equal(t, seeded.ID, *b.MatchBookID)
	require.Len(t, resp.LibraryBooks, 1)
	assert.Equal(t, seeded.ID, resp.LibraryBooks[0].ID)
	assert.Equal(t, []string{"Frank Herbert"}, resp.LibraryBooks[0].Authors)
	assert.Equal(t, "Books", resp.LibraryBooks[0].LibraryName)
	rec := f.do(f.user, http.MethodPost, "/api/uploads/current/add", at(resp))
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)

	// Answered, the question stays, and can be changed.
	resp = f.answer(resp, b.ID, models.UploadBookAnswerExisting)
	assert.Equal(t, models.UploadBookAnswerExisting, *book(t, resp, "Dune").Answer)
	resp = f.answer(resp, b.ID, models.UploadBookAnswerNew)
	b = book(t, resp, "Dune")
	assert.Equal(t, models.UploadBookAnswerNew, *b.Answer)
	assert.NotNil(t, b.Question)
	assert.False(t, b.Asking)
	assert.Nil(t, b.TargetBookID)

	f.add()
	assert.Len(t, f.libraryBooks(), 3)
	assert.Len(t, f.libraryBook(seeded.ID).Files, 1)
}

func TestUpload_AddsFilesToABookAndKeepsItsDetails(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{notOrganized: true})
	seeded := f.seed(filepath.Join(f.libDir, "Dune"), "Dune", func(dir string) { dune(t, dir) })
	folder := f.libraryBook(seeded.ID).Filepath

	edition := testgen.GenerateEPUB(t, t.TempDir(), "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, Description: "Another edition"})
	resp := f.sendAll(f.create(source{path: edition}), source{path: edition})
	b := book(t, resp, "Dune")
	f.answer(resp, b.ID, models.UploadBookAnswerExisting)

	// Someone renames the Book meanwhile.
	_, err := f.db.NewUpdate().Model((*models.Book)(nil)).
		Set("title = ?", "Dune: Deluxe").Set("title_source = ?", models.DataSourceManual).
		Where("id = ?", seeded.ID).Exec(f.ctx)
	require.NoError(t, err)

	resp = f.add()
	assert.Equal(t, seeded.ID, *book(t, resp, "Dune").BookID)
	after := f.libraryBook(seeded.ID)
	assert.Equal(t, "Dune: Deluxe", after.Title)
	require.Len(t, after.Files, 2)
	for _, file := range after.Files {
		assert.Equal(t, folder, filepath.Dir(file.Filepath))
	}
	// Its own name is taken, so it's numbered.
	assert.Contains(t, treeOf(t, folder), "Dune (2).epub")
	assert.Len(t, f.libraryBooks(), 1)
}

func TestUpload_AddsBesideTheFilesOfABookWithNoFolderInAnotherLibrary(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	annex := f.addLibrary("Annex", false)
	root := annex.LibraryPaths[0].Filepath
	seeded := f.seed(root, "Dune", func(dir string) { dune(t, dir) })

	pdf := testgen.GeneratePDF(t, t.TempDir(), "Dune.pdf", testgen.PDFOptions{})
	resp := f.sendAll(f.create(source{path: pdf}), source{path: pdf})
	b := book(t, resp, "Dune")
	require.NotNil(t, b.Question)
	assert.Equal(t, uploads.QuestionOtherLibrary, *b.Question)
	f.answer(resp, b.ID, models.UploadBookAnswerExisting)
	resp = f.add()
	assert.Equal(t, seeded.ID, *book(t, resp, "Dune").BookID)
	assert.ElementsMatch(t, []string{"Dune.epub", "Dune.pdf", "Dune.pdf.cover.jpg"}, treeOf(t, root))
	assert.Len(t, f.libraryBook(seeded.ID).Files, 2)
	assert.Empty(t, treeOf(t, f.libDir))
}

func TestUpload_AsksAgainWhenALibraryChangesBeforeAdding(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	path := dune(t, t.TempDir())
	resp := f.sendAll(f.create(source{path: path}), source{path: path})
	assert.Equal(t, 0, resp.QuestionsLeft)

	// A Scan adds the book meanwhile.
	seeded := f.seed(filepath.Join(f.libDir, "Dune"), "Dune", func(dir string) {
		testgen.GenerateEPUB(t, dir, "Dune (Ace).epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, Description: "Another edition"})
	})
	resp = f.add()
	b := book(t, resp, "Dune")
	assert.Equal(t, models.UploadBookStatusReview, b.Status)
	require.NotNil(t, b.Error)
	assert.Contains(t, *b.Error, "A library has this book now")
	assert.True(t, b.Asking)
	assert.Equal(t, seeded.ID, *b.MatchBookID)

	// The Book chosen is deleted before the files are added to it.
	resp = f.answer(resp, b.ID, models.UploadBookAnswerExisting)
	_, err := f.db.NewDelete().Model((*models.File)(nil)).Where("book_id = ?", seeded.ID).Exec(f.ctx)
	require.NoError(t, err)
	_, err = f.db.NewDelete().Model((*models.Book)(nil)).Where("id = ?", seeded.ID).Exec(f.ctx)
	require.NoError(t, err)
	// Said before adding, as for one in a library the user lost.
	assert.True(t, book(t, f.current(), "Dune").TargetLost)
	resp = f.add()
	b = book(t, resp, "Dune")
	assert.Equal(t, models.UploadBookStatusReview, b.Status)
	require.NotNil(t, b.Error)
	assert.Contains(t, *b.Error, "is gone")
	assert.Nil(t, b.Answer)
	assert.False(t, b.TargetLost, "a new Book now")

	resp = f.add()
	assert.Equal(t, models.UploadBookStatusAdded, book(t, resp, "Dune").Status)
}

func TestUpload_AsksAgainWhenALibraryGetsACopyBeforeAdding(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	path := dune(t, t.TempDir())
	f.sendAll(f.create(source{path: path}), source{path: path})
	// A copy of the file arrives in another Library.
	annex := f.addLibrary("Annex", false)
	f.seed(annex.LibraryPaths[0].Filepath, "Dune", func(dir string) {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "Mine.epub"), data, 0o644))
	})
	resp := f.add()
	assert.Contains(t, *book(t, resp, "Dune").Error, "copy")
	assert.True(t, file(t, resp, "Dune.epub").AskingCopy)
}

func TestUpload_AddFilesSendsEverythingToTheBook(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{notOrganized: true})
	seeded := f.seed(filepath.Join(f.libDir, "Dune"), "Dune", func(dir string) { dune(t, dir) })
	src := t.TempDir()
	sources := []source{
		// Its metadata says another book, but the user chose this one.
		{path: testgen.GenerateEPUB(t, src, "Messiah.epub", testgen.EPUBOptions{Title: "Dune Messiah", Authors: []string{"Frank Herbert"}})},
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

	require.Len(t, resp.Books, 1)
	b := resp.Books[0]
	assert.Equal(t, seeded.ID, *b.TargetBookID)
	assert.Equal(t, "Dune", b.Title)
	assert.Equal(t, 0, resp.QuestionsLeft)
	lit := file(t, resp, "Old.lit")
	assert.True(t, lit.Supplement)
	assert.False(t, lit.CanBeMain)
	assert.False(t, file(t, resp, "Messiah.epub").Supplement)

	f.add()
	assert.Equal(t, []string{"Dune.epub:main", "Messiah.epub:main", "Old.lit:supplement"}, fileNames(f.libraryBook(seeded.ID).Files))
	assert.Len(t, f.libraryBooks(), 1)

	// A Book the user can't reach can't be chosen.
	f.service().Wait()
	require.Equal(t, http.StatusNoContent, f.do(f.user, http.MethodPost, "/api/uploads/current/finish", at(f.current())).Code)
	missing := 9999
	rec = f.do(f.user, http.MethodPost, "/api/uploads", uploads.CreateUploadPayload{BookID: &missing, Files: []uploads.CreateUploadFile{{Name: "A.epub", Size: 10}}})
	assert.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
}

func TestUpload_FolderFilesBecomeSupplements(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: dune(t, src), folder: "Dune"},
		{path: testgen.GeneratePDF(t, src, "Map.pdf", testgen.PDFOptions{}), folder: "Dune"},
		{path: writeFile(t, src, "Notes.lit", "a LIT file"), folder: "Dune/Extras"},
		// A PDF named like a map with no other book beside it is a book.
		{path: testgen.GeneratePDF(t, t.TempDir(), "map.pdf", testgen.PDFOptions{PageCount: 5}), folder: "Atlas"},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	b := book(t, resp, "Dune")
	var supplements []string
	for _, fr := range resp.Files {
		if fr.UploadBookID != nil && *fr.UploadBookID == b.ID && fr.Supplement {
			supplements = append(supplements, fr.Name+"/"+fr.Folder)
		}
	}
	assert.ElementsMatch(t, []string{"Map.pdf/Dune", "Notes.lit/Dune/Extras"}, supplements)
	require.Len(t, resp.Books, 2)

	f.add()
	var duneBook *models.Book
	for _, lb := range f.libraryBooks() {
		if lb.Title == "Dune" {
			duneBook = lb
		}
	}
	require.NotNil(t, duneBook)
	// Organizing names supplements after the Book.
	assert.Equal(t, []string{"Dune.epub:main", "Dune.lit:supplement", "Dune.pdf:supplement"}, fileNames(duneBook.Files))
}

// supplementPDF is a PDF named like a supplement whose metadata names it
// as Dune, so it goes into Dune's Book by title and author.
func supplementPDF(t *testing.T, dir string) string {
	return testgen.GeneratePDF(t, dir, "Supplement.pdf", testgen.PDFOptions{Title: "Dune", Author: "Frank Herbert"})
}

func TestUpload_LooseSupplementPDFsBecomeSupplements(t *testing.T) {
	t.Parallel()
	for _, pdfFirst := range []bool{false, true} {
		t.Run(fmt.Sprintf("pdf first %v", pdfFirst), func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, fixtureOptions{})
			src := t.TempDir()
			epub := source{path: dune(t, src)}
			pdf := source{path: supplementPDF(t, src)}
			resp := f.create(epub, pdf)
			first, second := epub, pdf
			if pdfFirst {
				first, second = pdf, epub
			}
			resp = f.sendAll(resp, first)
			resp = f.sendAll(resp, second)
			b := book(t, resp, "Dune")
			s := file(t, resp, "Supplement.pdf")
			require.NotNil(t, s.UploadBookID)
			assert.Equal(t, b.ID, *s.UploadBookID)
			assert.True(t, s.Supplement)
			assert.False(t, file(t, resp, "Dune.epub").Supplement)
			require.Len(t, resp.Books, 1)
		})
	}
}

func TestUpload_LooseSupplementPDFAloneStaysABook(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	pdf := source{path: supplementPDF(t, t.TempDir())}
	resp := f.sendAll(f.create(pdf), pdf)
	s := file(t, resp, "Supplement.pdf")
	require.NotNil(t, s.UploadBookID)
	assert.False(t, s.Supplement)
}

func TestUpload_LooseSupplementPDFMadeMainStaysMain(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{{path: dune(t, src)}, {path: supplementPDF(t, src)}, {path: writeFile(t, src, "Late.txt", "x")}}
	resp := f.create(sources...)
	resp = f.sendAll(resp, sources[:2]...)
	s := file(t, resp, "Supplement.pdf")
	require.True(t, s.Supplement)
	resp = f.change(fmt.Sprintf("/files/%d/role", s.ID), uploads.RolePayload{ChangePayload: at(resp), Supplement: false})
	require.False(t, file(t, resp, "Supplement.pdf").Supplement)
	// Another file arriving regroups the Upload, which leaves it as the
	// user made it.
	resp = f.sendAll(resp, sources[2])
	assert.False(t, file(t, resp, "Supplement.pdf").Supplement)

	// Added, it's a main file read as one, with its cover and pages, as
	// the preview said.
	preview, added := f.previewThenAdd(resp)
	for name, b := range map[string]*models.Book{"preview": preview, "added": added} {
		var pdf *models.File
		for _, lf := range b.Files {
			if lf.FileType == models.FileTypePDF {
				pdf = lf
			}
		}
		require.NotNil(t, pdf, name)
		assert.Equal(t, models.FileRoleMain, pdf.FileRole, name)
		assert.NotNil(t, pdf.CoverImageFilename, "%s: its cover", name)
		assert.NotNil(t, pdf.PageCount, "%s: its pages", name)
	}
}

func TestUpload_SupplementPDFMovedIntoABookBecomesOne(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	// Named like a supplement, but of another title, so it's a Book of its
	// own until the user moves it.
	sources := []source{
		{path: dune(t, src)},
		{path: testgen.GeneratePDF(t, src, "Supplement.pdf", testgen.PDFOptions{Title: "Workbook"})},
		{path: testgen.GeneratePDF(t, src, "Bonus.pdf", testgen.PDFOptions{Title: "Extras"})},
		{path: testgen.GeneratePDF(t, src, "Atlas.pdf", testgen.PDFOptions{Title: "Atlas"})},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	duneBook := book(t, resp, "Dune")
	s := file(t, resp, "Supplement.pdf")
	require.NotEqual(t, duneBook.ID, *s.UploadBookID)
	require.False(t, s.Supplement)

	resp = f.move(resp, s.ID, uploads.MovePayload{UploadBookID: &duneBook.ID})
	s = file(t, resp, "Supplement.pdf")
	assert.Equal(t, duneBook.ID, *s.UploadBookID)
	assert.True(t, s.Supplement)

	// Moving a whole Book does the same.
	bonus := file(t, resp, "Bonus.pdf")
	resp = f.moveBook(resp, *bonus.UploadBookID, uploads.MoveBookPayload{UploadBookID: &duneBook.ID})
	assert.True(t, file(t, resp, "Bonus.pdf").Supplement)

	// One moved into a Book of PDFs alone has nothing to be a supplement
	// of, and a PDF named like a book stays a main file.
	resp = f.move(resp, file(t, resp, "Bonus.pdf").ID, uploads.MovePayload{Separate: true})
	require.False(t, file(t, resp, "Bonus.pdf").Supplement)
	atlas := file(t, resp, "Atlas.pdf")
	resp = f.move(resp, file(t, resp, "Bonus.pdf").ID, uploads.MovePayload{UploadBookID: atlas.UploadBookID})
	assert.False(t, file(t, resp, "Bonus.pdf").Supplement)
	resp = f.move(resp, atlas.ID, uploads.MovePayload{UploadBookID: &duneBook.ID})
	assert.False(t, file(t, resp, "Atlas.pdf").Supplement)
}

func TestUpload_SupplementPDFAddedToALibraryBookBecomesOne(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{notOrganized: true})
	seeded := f.seed(filepath.Join(f.libDir, "Dune"), "Dune", func(dir string) { dune(t, dir) })
	path := testgen.GeneratePDF(t, t.TempDir(), "Supplement.pdf", testgen.PDFOptions{Title: "Workbook"})
	info, err := os.Stat(path)
	require.NoError(t, err)
	// From "Add files" on the Book's page.
	rec := f.do(f.user, http.MethodPost, "/api/uploads", uploads.CreateUploadPayload{BookID: &seeded.ID, Files: []uploads.CreateUploadFile{{Name: "Supplement.pdf", Size: info.Size()}}})
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	resp := f.sendAll(decode[uploads.UploadResponse](t, rec), source{path: path})
	assert.True(t, file(t, resp, "Supplement.pdf").Supplement)
}

func TestUpload_SupplementPDFOfABookSaidToBeALibraryBookBecomesOne(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{notOrganized: true})
	f.seed(filepath.Join(f.libDir, "Dune"), "Dune", func(dir string) { dune(t, dir) })
	src := t.TempDir()
	sources := []source{
		{path: testgen.GeneratePDF(t, src, "Dune.pdf", testgen.PDFOptions{Title: "Dune", Author: "Frank Herbert"})},
		{path: supplementPDF(t, src)},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	b := book(t, resp, "Dune")
	require.NotNil(t, b.MatchBookID)
	// A Book of PDFs alone has nothing for it to be a supplement of.
	require.False(t, file(t, resp, "Supplement.pdf").Supplement)

	resp = f.answer(resp, b.ID, models.UploadBookAnswerExisting)
	assert.True(t, file(t, resp, "Supplement.pdf").Supplement)
	assert.False(t, file(t, resp, "Dune.pdf").Supplement)
}

func TestUpload_SupplementPDFIsMainAgainWhenItsBookIsNewAfterAll(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{notOrganized: true})
	f.seed(filepath.Join(f.libDir, "Dune"), "Dune", func(dir string) { dune(t, dir) })
	src := t.TempDir()
	pdf := source{path: supplementPDF(t, src)}
	resp := f.sendAll(f.create(pdf), pdf)
	b := book(t, resp, "Dune")
	require.NotNil(t, b.MatchBookID)
	resp = f.answer(resp, b.ID, models.UploadBookAnswerExisting)
	require.True(t, file(t, resp, "Supplement.pdf").Supplement)

	// A new Book after all has nothing for it to be a supplement of.
	resp = f.change(fmt.Sprintf("/books/%d/answer", b.ID), uploads.AnswerPayload{ChangePayload: at(resp), Answer: models.UploadBookAnswerNew, MatchBookID: *b.MatchBookID})
	assert.False(t, file(t, resp, "Supplement.pdf").Supplement)
	assert.True(t, bookByID(t, resp, b.ID).Addable)
}

func TestUpload_SupplementPDFMadeMainStaysMainWhenItsBookMoves(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: dune(t, src)},
		{path: supplementPDF(t, src)},
		{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	s := file(t, resp, "Supplement.pdf")
	require.True(t, s.Supplement)
	resp = f.change(fmt.Sprintf("/files/%d/role", s.ID), uploads.RolePayload{ChangePayload: at(resp), Supplement: false})

	neuromancer := book(t, resp, "Neuromancer")
	resp = f.moveBook(resp, *s.UploadBookID, uploads.MoveBookPayload{UploadBookID: &neuromancer.ID})
	s = file(t, resp, "Supplement.pdf")
	assert.Equal(t, neuromancer.ID, *s.UploadBookID)
	assert.False(t, s.Supplement)
}

func TestUpload_LeftOutCopyIsNoMainFileForASupplementPDF(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{notOrganized: true})
	seedDir := filepath.Join(f.libDir, "Dune")
	f.seed(seedDir, "Dune", func(dir string) { dune(t, dir) })
	src := t.TempDir()
	// An exact copy of the library's EPUB, left out, beside PDFs alone.
	copied := filepath.Join(src, "Dune.epub")
	data, err := os.ReadFile(filepath.Join(seedDir, "Dune.epub"))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(copied, data, 0o644))
	sources := []source{
		{path: copied},
		{path: testgen.GeneratePDF(t, src, "Dune.pdf", testgen.PDFOptions{Title: "Dune", Author: "Frank Herbert"})},
		{path: supplementPDF(t, src)},
	}
	resp := f.create(sources...)
	resp = f.sendAll(resp, sources[:2]...)
	epub := file(t, resp, "Dune.epub")
	require.True(t, epub.AskingCopy)
	resp = f.answerCopy(resp, epub.ID, models.UploadCopyAnswerLeaveOut)
	b := bookByID(t, resp, *file(t, resp, "Dune.pdf").UploadBookID)
	require.Equal(t, b.ID, *file(t, resp, "Dune.epub").UploadBookID)
	resp = f.answer(resp, b.ID, models.UploadBookAnswerNew)

	// Arriving after, it joins a Book whose one main file is a PDF, which
	// it can't be a supplement of.
	resp = f.sendAll(resp, sources[2])
	require.Equal(t, b.ID, *file(t, resp, "Supplement.pdf").UploadBookID)
	assert.False(t, file(t, resp, "Supplement.pdf").Supplement)
}

func TestUpload_FolderFilesArrivingAfterTheirBookIsAddedJoinIt(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: dune(t, src), folder: "Dune"},
		{path: testgen.GeneratePDF(t, src, "Map.pdf", testgen.PDFOptions{}), folder: "Dune"},
		{path: writeFile(t, src, "Notes.lit", "a LIT file"), folder: "Dune/Extras"},
	}
	resp := f.create(sources...)
	// The Book is added while the rest of its folder is still arriving.
	f.send(file(t, resp, "Dune.epub"), sources[0].path, 1<<20)
	f.service().Wait()
	f.addArriving("Map.pdf", "Notes.lit")
	books := f.libraryBooks()
	require.Len(t, books, 1)
	duneID := books[0].ID

	resp = f.sendAll(f.current(), sources[1:]...)
	for _, name := range []string{"Map.pdf", "Notes.lit"} {
		fr := file(t, resp, name)
		require.NotNil(t, fr.UploadBookID, name)
		assert.True(t, fr.Supplement, name)
		for _, b := range resp.Books {
			if b.ID == *fr.UploadBookID {
				assert.Equal(t, &duneID, b.TargetBookID, name)
			}
		}
	}
	f.add()
	require.Len(t, f.libraryBooks(), 1)
	assert.Equal(t, []string{"Dune.epub:main", "Dune.lit:supplement", "Dune.pdf:supplement"}, fileNames(f.libraryBook(duneID).Files))
}

func TestUpload_FolderFilesArrivingAfterTheirBookIsDeletedAreOnTheirOwn(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: dune(t, src), folder: "Dune"},
		{path: testgen.GeneratePDF(t, src, "Map.pdf", testgen.PDFOptions{}), folder: "Dune"},
		{path: writeFile(t, src, "Notes.lit", "a LIT file"), folder: "Dune/Extras"},
	}
	resp := f.create(sources...)
	f.send(file(t, resp, "Dune.epub"), sources[0].path, 1<<20)
	f.service().Wait()
	f.addArriving("Map.pdf", "Notes.lit")
	books := f.libraryBooks()
	require.Len(t, books, 1)
	// The Book is deleted from the library before the rest arrives.
	_, err := f.db.NewDelete().Model((*models.Book)(nil)).Where("id = ?", books[0].ID).Exec(f.ctx)
	require.NoError(t, err)

	resp = f.sendAll(f.current(), sources[1:]...)
	// As though the folder had no Book: the map is a Book of its own, and
	// the notes can't be added.
	m := file(t, resp, "Map.pdf")
	assert.Equal(t, models.UploadFileStatusReady, m.Status)
	require.NotNil(t, m.UploadBookID)
	assert.False(t, m.Supplement)
	for _, b := range resp.Books {
		if b.ID == *m.UploadBookID {
			assert.Nil(t, b.TargetBookID)
		}
	}
	notes := file(t, resp, "Notes.lit")
	assert.Equal(t, models.UploadFileStatusProblem, notes.Status)
}

func TestUpload_FolderFilesArrivingAfterTheUserLostTheirBooksLibraryAreOnTheirOwn(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	annex := f.addLibrary("Annex", false)
	f.user = f.insertUser("both", models.RoleLibrarian, &f.lib.ID)
	_, err := f.db.NewInsert().Model(&models.UserLibraryAccess{UserID: f.user.ID, LibraryID: &annex.ID}).Exec(f.ctx)
	require.NoError(t, err)
	src := t.TempDir()
	sources := []source{
		{path: dune(t, src), folder: "Dune"},
		{path: testgen.GeneratePDF(t, src, "Map.pdf", testgen.PDFOptions{}), folder: "Dune"},
	}
	resp := f.create(sources...)
	f.send(file(t, resp, "Dune.epub"), sources[0].path, 1<<20)
	f.service().Wait()
	resp = f.current()
	b := book(t, resp, "Dune")
	f.patch(fmt.Sprintf("/books/%d", b.ID), uploads.SetDestinationPayload{ChangePayload: at(resp), LibraryID: annex.ID, LibraryPathID: annex.LibraryPaths[0].ID})
	resp = f.addArriving("Map.pdf")
	b = bookByID(t, resp, b.ID)
	require.NotNil(t, b.BookID)
	added := *b.BookID
	// Access to the Annex goes, and its Book is renamed there.
	_, err = f.db.NewDelete().Model((*models.UserLibraryAccess)(nil)).Where("user_id = ?", f.user.ID).Where("library_id = ?", annex.ID).Exec(f.ctx)
	require.NoError(t, err)
	_, err = f.db.NewUpdate().Model((*models.Book)(nil)).Set("title = ?", "Hidden Title").Where("id = ?", added).Exec(f.ctx)
	require.NoError(t, err)

	resp = f.sendAll(f.current(), sources[1])
	m := file(t, resp, "Map.pdf")
	assert.False(t, m.Supplement)
	for _, ub := range resp.Books {
		assert.NotEqual(t, &added, ub.TargetBookID)
		assert.NotEqual(t, "Hidden Title", ub.Title)
	}
}

func TestUpload_AnotherFileOfABookArrivingAfterItIsAddedJoinsIt(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: dune(t, src), folder: "Dune"},
		{path: testgen.GenerateEPUB(t, t.TempDir(), "Dune (Ace).epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, Description: "Another edition"}), folder: "Dune"},
		{path: testgen.GeneratePDF(t, src, "Map.pdf", testgen.PDFOptions{}), folder: "Dune"},
	}
	resp := f.create(sources...)
	f.send(file(t, resp, "Dune.epub"), sources[0].path, 1<<20)
	f.service().Wait()
	f.addArriving("Dune (Ace).epub", "Map.pdf")
	books := f.libraryBooks()
	require.Len(t, books, 1)

	resp = f.sendAll(f.current(), sources[1:]...)
	for _, name := range []string{"Dune (Ace).epub", "Map.pdf"} {
		fr := file(t, resp, name)
		require.NotNil(t, fr.UploadBookID, name)
		assert.Equal(t, name == "Map.pdf", fr.Supplement, name)
		assert.Equal(t, &books[0].ID, bookByID(t, resp, *fr.UploadBookID).TargetBookID, name)
	}
	f.add()
	assert.Len(t, f.libraryBooks(), 1)
}

func TestUpload_AnotherFileOfABookArrivingWhileItIsAddedJoinsIt(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: dune(t, src), folder: "Dune"},
		{path: testgen.GenerateEPUB(t, t.TempDir(), "Dune (Ace).epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, Description: "Another edition"}), folder: "Dune"},
	}
	resp := f.create(sources...)
	f.send(file(t, resp, "Dune.epub"), sources[0].path, 1<<20)
	f.service().Wait()
	release := f.addHeldArriving("Dune (Ace).epub")
	// The other edition arrives and is checked while the Book is being
	// added, and waits for it.
	f.send(file(t, f.current(), "Dune (Ace).epub"), sources[1].path, 1<<20)
	ace := f.readyWhileAdding("Dune (Ace).epub")
	assert.Nil(t, ace.UploadBookID)
	release()
	f.service().Wait()

	books := f.libraryBooks()
	require.Len(t, books, 1)
	resp = f.current()
	ace = file(t, resp, "Dune (Ace).epub")
	require.NotNil(t, ace.UploadBookID)
	assert.Equal(t, &books[0].ID, bookByID(t, resp, *ace.UploadBookID).TargetBookID)
}

func TestUpload_SupplementsOfAFileWaitingForItsBookWaitWithIt(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: dune(t, src), folder: "Books"},
		{path: testgen.GenerateEPUB(t, src, "Dune (Ace).epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, Description: "Another edition"}), folder: "Other"},
		{path: writeFile(t, src, "Notes.lit", "a LIT file"), folder: "Other"},
	}
	resp := f.create(sources...)
	f.sendAll(resp, sources[0])
	release := f.addHeldArriving("Dune (Ace).epub", "Notes.lit")
	// Another edition and its folder's notes arrive while the first is
	// being added: the edition waits for it, and the notes for the edition.
	f.send(file(t, f.current(), "Dune (Ace).epub"), sources[1].path, 1<<20)
	f.send(file(t, f.current(), "Notes.lit"), sources[2].path, 1<<20)
	f.readyWhileAdding("Dune (Ace).epub")
	assert.Nil(t, f.readyWhileAdding("Notes.lit").UploadBookID)
	release()
	f.service().Wait()

	books := f.libraryBooks()
	require.Len(t, books, 1)
	resp = f.current()
	ace, m := file(t, resp, "Dune (Ace).epub"), file(t, resp, "Notes.lit")
	require.NotNil(t, m.UploadBookID)
	assert.True(t, m.Supplement)
	assert.Equal(t, ace.UploadBookID, m.UploadBookID)
	assert.Equal(t, &books[0].ID, bookByID(t, resp, *m.UploadBookID).TargetBookID)
}

func TestUpload_AFolderFileWaitsForAnotherOfItsBooksFilesBeingAdded(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: dune(t, src), folder: "Dune"},
		{path: testgen.GenerateEPUB(t, src, "Dune (Ace).epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, Description: "Another edition"}), folder: "Dune"},
		{path: writeFile(t, src, "Notes.lit", "a LIT file"), folder: "Dune"},
	}
	resp := f.create(sources...)
	f.sendAll(resp, sources[0])
	f.addArriving("Dune (Ace).epub", "Notes.lit")
	books := f.libraryBooks()
	require.Len(t, books, 1)
	// The other edition joins the Book added, and is being added to it
	// when the notes arrive.
	f.sendAll(f.current(), sources[1])
	release := f.addHeldArriving("Notes.lit")
	f.send(file(t, f.current(), "Notes.lit"), sources[2].path, 1<<20)
	assert.Nil(t, f.readyWhileAdding("Notes.lit").UploadBookID)
	release()
	f.service().Wait()

	resp = f.current()
	m := file(t, resp, "Notes.lit")
	require.NotNil(t, m.UploadBookID)
	assert.True(t, m.Supplement)
	assert.Equal(t, &books[0].ID, bookByID(t, resp, *m.UploadBookID).TargetBookID)
}

func TestUpload_AFileOfABookAddedTwiceAsSeparateBooksIsAskedAbout(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: dune(t, src)},
		{path: testgen.GenerateEPUB(t, src, "Dune (Ace).epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, Description: "Another edition"})},
		{path: testgen.GenerateEPUB(t, src, "Dune (Gollancz).epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, Description: "A third edition"})},
	}
	resp := f.sendAll(f.create(sources...), sources[:2]...)
	// The user made the two editions separate Books.
	f.move(resp, file(t, resp, "Dune (Ace).epub").ID, uploads.MovePayload{Separate: true})
	f.addArriving("Dune (Gollancz).epub")
	require.Len(t, f.libraryBooks(), 2)

	resp = f.sendAll(f.current(), sources[2])
	third := file(t, resp, "Dune (Gollancz).epub")
	require.NotNil(t, third.UploadBookID)
	assert.Nil(t, bookByID(t, resp, *third.UploadBookID).TargetBookID, "which of the two isn't chosen for the user")
}

func TestUpload_AnAudiobookStillArrivingJoinsNoBookAddedByItsAlbum(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(src, "Audio"), 0o755))
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Chronicles.epub", testgen.EPUBOptions{Title: "Dune Chronicles", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GenerateM4B(t, filepath.Join(src, "Audio"), "Messiah.m4b", testgen.M4BOptions{Title: "Dune Messiah", Album: "Dune Chronicles", Artist: "Frank Herbert", Composer: "Scott Brick", Duration: 1}), folder: "Audio"},
		{path: writeFile(t, filepath.Join(src, "Audio"), "Notes.txt", "notes"), folder: "Audio"},
	}
	f.sendAll(f.create(sources...), sources[0])
	f.addArriving("Messiah.m4b", "Notes.txt")
	// Titled by its album only until the rest of its folder arrives.
	resp := f.sendAll(f.current(), sources[1])
	m := file(t, resp, "Messiah.m4b")
	require.NotNil(t, m.UploadBookID)
	assert.Nil(t, bookByID(t, resp, *m.UploadBookID).TargetBookID)
}

// addHeld adds the Upload's Books and holds the first one's import until
// release is called, which cleanup also does so a failed test can't leave
// the adder waiting.
func (f *fixture) addHeld() (release func()) {
	f.t.Helper()
	importing := make(chan struct{})
	held := make(chan struct{})
	var holding, releasing sync.Once
	release = func() { releasing.Do(func() { close(held) }) }
	f.t.Cleanup(release)
	f.service().SetBeforeImport(func(string) {
		holding.Do(func() {
			close(importing)
			<-held
		})
	})
	rec := f.do(f.user, http.MethodPost, "/api/uploads/current/add", at(f.current()))
	require.Equal(f.t, http.StatusOK, rec.Code, rec.Body.String())
	select {
	case <-importing:
	case <-time.After(10 * time.Second):
		f.t.Fatal("no Book's import started")
	}
	return release
}

func TestUpload_AFileArrivingWhileItsBookIsAddedIsConvertedForItsLibrary(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installConverter("qa-wrap", false, false)
	f.noConverters(f.lib)
	other := f.addLibrary("Converts", true)
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Story.epub", testgen.EPUBOptions{Title: "Story"}), folder: "Story"},
		{path: writeFile(t, src, "Story.qaw", "Once upon a time"), folder: "Story"},
	}
	resp := f.create(sources...)
	f.send(file(t, resp, "Story.epub"), sources[0].path, 1<<20)
	f.service().Wait()
	resp = f.current()
	f.patch(fmt.Sprintf("/books/%d", book(t, resp, "Story").ID), uploads.SetDestinationPayload{ChangePayload: at(resp), LibraryID: other.ID, LibraryPathID: other.LibraryPaths[0].ID})
	release := f.addHeldArriving("Story.qaw")
	// It arrives in the Upload's library, which can't convert it, while
	// its Book is being added to one that can.
	f.send(file(t, f.current(), "Story.qaw"), sources[1].path, 1<<20)
	f.readyWhileAdding("Story.qaw")
	release()
	f.service().Wait()

	resp = f.current()
	q := file(t, resp, "Story.qaw")
	require.NotNil(t, q.UploadBookID)
	assert.NotNil(t, q.ConvertedFileType)
	assert.Nil(t, bookByID(t, resp, *q.UploadBookID).Blocked)
	assert.Equal(t, 1, f.conversions("qa-wrap"))
}

// addArriving adds the Upload's Books while the files named are still to
// arrive: they're taken out for the Add, which waits for every file, and
// put back after it, as a user can.
func (f *fixture) addArriving(names ...string) uploads.UploadResponse {
	f.t.Helper()
	f.takeOut(names...)
	f.add()
	return f.putBack(names...)
}

// addHeldArriving is addHeld while the files named are still to arrive.
func (f *fixture) addHeldArriving(names ...string) (release func()) {
	f.t.Helper()
	f.takeOut(names...)
	release = f.addHeld()
	f.putBack(names...)
	return release
}

func (f *fixture) takeOut(names ...string) {
	f.t.Helper()
	for _, name := range names {
		f.change(fmt.Sprintf("/files/%d/remove", file(f.t, f.current(), name).ID), at(f.current()))
	}
}

func (f *fixture) putBack(names ...string) uploads.UploadResponse {
	f.t.Helper()
	for _, name := range names {
		rec := f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/files/%d/restore", file(f.t, f.current(), name).ID), at(f.current()))
		require.Equal(f.t, http.StatusOK, rec.Code, rec.Body.String())
	}
	return f.current()
}

// readyWhileAdding waits for the file named name to be checked while a Book
// is held mid-add, when Wait would wait for the held Book too. Give it a
// file that's quick to check, not a PDF, whose check under -race can take
// longer than the wait.
func (f *fixture) readyWhileAdding(name string) uploads.UploadFileResponse {
	f.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	fr := file(f.t, f.current(), name)
	for fr.Status != models.UploadFileStatusReady && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		fr = file(f.t, f.current(), name)
	}
	require.Equal(f.t, models.UploadFileStatusReady, fr.Status, "checked while the Book is being added")
	return fr
}

func TestUpload_FolderFilesLeftWaitingWhenShishoStoppedJoinTheirBook(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: dune(t, src), folder: "Dune"},
		{path: testgen.GeneratePDF(t, src, "Map.pdf", testgen.PDFOptions{}), folder: "Dune"},
	}
	resp := f.create(sources...)
	f.send(file(t, resp, "Dune.epub"), sources[0].path, 1<<20)
	f.service().Wait()
	f.addArriving("Map.pdf")
	books := f.libraryBooks()
	require.Len(t, books, 1)
	f.sendAll(f.current(), sources[1])
	// As if Shisho stopped after adding the Book and before placing the map
	// that waited for it.
	_, err := f.db.ExecContext(f.ctx, `UPDATE upload_files SET upload_book_id = NULL, supplement = false WHERE name = 'Map.pdf'`)
	require.NoError(t, err)
	f.service().Close()
	f.start()
	f.service().Recover(f.ctx)
	f.service().Wait()

	m := file(t, f.current(), "Map.pdf")
	require.NotNil(t, m.UploadBookID)
	assert.True(t, m.Supplement)
	for _, b := range f.current().Books {
		if b.ID == *m.UploadBookID {
			assert.Equal(t, &books[0].ID, b.TargetBookID)
		}
	}
}

func TestUpload_FolderFilesLeftWaitingForADeactivatedUserArePlacedOnRestart(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: dune(t, src), folder: "Dune"},
		{path: testgen.GeneratePDF(t, src, "Map.pdf", testgen.PDFOptions{}), folder: "Dune"},
	}
	resp := f.create(sources...)
	f.send(file(t, resp, "Dune.epub"), sources[0].path, 1<<20)
	f.service().Wait()
	f.addArriving("Map.pdf")
	f.sendAll(f.current(), sources[1])
	_, err := f.db.ExecContext(f.ctx, `UPDATE upload_files SET upload_book_id = NULL, supplement = false WHERE name = 'Map.pdf'`)
	require.NoError(t, err)
	// Its owner is deactivated before Shisho starts again.
	_, err = f.db.ExecContext(f.ctx, `UPDATE users SET is_active = false WHERE id = ?`, f.user.ID)
	require.NoError(t, err)
	f.service().Close()
	f.start()
	f.service().Recover(f.ctx)
	f.service().Wait()

	// Placed, as though the folder had no Book, since an owner who can't
	// sign in reaches no library's Books.
	m := &models.UploadFile{}
	require.NoError(t, f.db.NewSelect().Model(m).Where("name = ?", "Map.pdf").Scan(f.ctx))
	assert.NotNil(t, m.UploadBookID)
}

func TestUpload_AFolderFileCheckedWhileItsBookIsAddedJoinsIt(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: dune(t, src), folder: "Dune"},
		{path: writeFile(t, src, "Notes.lit", "a LIT file"), folder: "Dune"},
	}
	resp := f.create(sources...)
	f.send(file(t, resp, "Dune.epub"), sources[0].path, 1<<20)
	f.service().Wait()
	release := f.addHeldArriving("Notes.lit")
	// The notes arrive and are checked while the Book is being added, and
	// wait for it.
	f.send(file(t, f.current(), "Notes.lit"), sources[1].path, 1<<20)
	assert.Nil(t, f.readyWhileAdding("Notes.lit").UploadBookID)
	release()
	f.service().Wait()
	books := f.libraryBooks()
	require.Len(t, books, 1)
	resp = f.current()
	m := file(t, resp, "Notes.lit")
	require.NotNil(t, m.UploadBookID)
	assert.True(t, m.Supplement)
	for _, b := range resp.Books {
		if b.ID == *m.UploadBookID {
			assert.Equal(t, &books[0].ID, b.TargetBookID)
		}
	}
}

func TestUpload_CorrectsWhichBookAFileIsIn(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{notOrganized: true})
	seeded := f.seed(filepath.Join(f.libDir, "Neuromancer"), "Neuromancer", func(dir string) {
		testgen.GenerateEPUB(t, dir, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})
	})
	src := t.TempDir()
	sources := []source{
		{path: dune(t, src)},
		{path: testgen.GeneratePDF(t, src, "Dune.pdf", testgen.PDFOptions{})},
		{path: testgen.GenerateEPUB(t, src, "Saga.epub", testgen.EPUBOptions{Title: "Saga", Authors: []string{"Brian K. Vaughan"}})},
		{path: writeFile(t, src, "Old.lit", "a LIT file")},
		{path: writeFile(t, src, "Other.lit", "another LIT file")},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	duneBook := book(t, resp, "Dune")
	pdf := file(t, resp, "Dune.pdf")
	assert.Equal(t, duneBook.ID, *pdf.UploadBookID)

	// A separate Book of its own, then back.
	resp = f.move(resp, pdf.ID, uploads.MovePayload{Separate: true})
	require.Len(t, resp.Books, 3)
	separate := *file(t, resp, "Dune.pdf").UploadBookID
	assert.NotEqual(t, duneBook.ID, separate)
	resp = f.move(resp, pdf.ID, uploads.MovePayload{UploadBookID: &duneBook.ID})
	assert.Equal(t, duneBook.ID, *file(t, resp, "Dune.pdf").UploadBookID)
	for _, b := range resp.Books {
		if b.ID == separate {
			assert.Equal(t, models.UploadBookStatusRemoved, b.Status)
		}
	}

	// Main and supplement, while the Book keeps a main file.
	resp = f.change(fmt.Sprintf("/files/%d/role", pdf.ID), uploads.RolePayload{ChangePayload: at(resp), Supplement: true})
	assert.True(t, file(t, resp, "Dune.pdf").Supplement)
	assert.Nil(t, book(t, resp, "Dune").Blocked)
	epub := file(t, resp, "Dune.epub")
	resp = f.change(fmt.Sprintf("/files/%d/role", epub.ID), uploads.RolePayload{ChangePayload: at(resp), Supplement: true})
	assert.NotNil(t, book(t, resp, "Dune").Blocked)
	resp = f.change(fmt.Sprintf("/files/%d/role", epub.ID), uploads.RolePayload{ChangePayload: at(resp), Supplement: false})
	assert.Nil(t, book(t, resp, "Dune").Blocked)

	// A file Shisho can't open is only ever a supplement.
	lit := file(t, resp, "Old.lit")
	assert.Equal(t, models.UploadFileStatusProblem, lit.Status)
	rec := f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/files/%d/move", lit.ID), uploads.MovePayload{ChangePayload: at(resp), Separate: true})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	resp = f.move(resp, lit.ID, uploads.MovePayload{UploadBookID: &duneBook.ID})
	lit = file(t, resp, "Old.lit")
	assert.Equal(t, models.UploadFileStatusReady, lit.Status)
	assert.True(t, lit.Supplement)
	rec = f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/files/%d/role", lit.ID), uploads.RolePayload{ChangePayload: at(resp), Supplement: false})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())

	// Saga goes to a Book in the library instead.
	saga := file(t, resp, "Saga.epub")
	resp = f.move(resp, saga.ID, uploads.MovePayload{BookID: &seeded.ID})
	sagaBook := *file(t, resp, "Saga.epub").UploadBookID
	for _, b := range resp.Books {
		if b.ID == sagaBook {
			assert.Equal(t, seeded.ID, *b.TargetBookID)
			// Chosen by the user, so nothing is asked about it.
			assert.Nil(t, b.Question)
		}
	}
	resp = f.add()
	assert.Equal(t, []string{"Neuromancer.epub:main", "Saga.epub:main"}, fileNames(f.libraryBook(seeded.ID).Files))
	added := book(t, resp, "Dune")
	require.Equal(t, models.UploadBookStatusAdded, added.Status)

	// A file Shisho can't open can still join a Book that's been added.
	other := file(t, resp, "Other.lit")
	resp = f.move(resp, other.ID, uploads.MovePayload{UploadBookID: &added.ID})
	f.add()
	assert.Equal(t, []string{"Dune.epub:main", "Dune.pdf:supplement", "Old.lit:supplement", "Other.lit:supplement"}, fileNames(f.libraryBook(*added.BookID).Files))
}

// installConverter installs the qa-wrap test converter, which wraps .qaw
// text into an EPUB, under id. replaces has it promise its output replaces
// the source, and deletes has Shisho delete the originals then.
func (f *fixture) installConverter(id string, replaces, deletes bool) {
	f.t.Helper()
	mainJS, err := os.ReadFile(filepath.Join("..", "worker", "testdata", "plugins", "qa-wrap", "main.js"))
	require.NoError(f.t, err)
	manifest := fmt.Sprintf(`{
  "manifestVersion": 1,
  "id": %q,
  "name": %q,
  "version": "1.0.0",
  "capabilities": {"inputConverter": {"sourceTypes": ["qaw"], "targetTypes": ["epub"], "replacesSource": %t}}
}`, id, id, replaces)
	dir := filepath.Join(f.pluginDir, "local", id)
	require.NoError(f.t, os.MkdirAll(dir, 0o755))
	require.NoError(f.t, os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o644))
	require.NoError(f.t, os.WriteFile(filepath.Join(dir, "main.js"), mainJS, 0o644))
	require.NoError(f.t, f.plugins.InstallPlugin(f.ctx, &models.Plugin{
		Scope: "local", ID: id, Name: id, Version: "1.0.0", Status: models.PluginStatusActive,
		InstalledAt: time.Now(), DeleteOriginals: deletes,
	}))
	require.NoError(f.t, f.plugins.AppendToOrder(f.ctx, models.PluginHookInputConverter, "local", id))
	require.NoError(f.t, f.pm.LoadPlugin(f.ctx, "local", id))
}

// installTestPlugin installs the worker's test converter name as it is,
// from its testdata.
func (f *fixture) installTestPlugin(name string) {
	f.t.Helper()
	dir := filepath.Join(f.pluginDir, "local", name)
	require.NoError(f.t, os.MkdirAll(dir, 0o755))
	for _, file := range []string{"manifest.json", "main.js"} {
		data, err := os.ReadFile(filepath.Join("..", "worker", "testdata", "plugins", name, file))
		require.NoError(f.t, err)
		require.NoError(f.t, os.WriteFile(filepath.Join(dir, file), data, 0o644))
	}
	require.NoError(f.t, f.plugins.InstallPlugin(f.ctx, &models.Plugin{
		Scope: "local", ID: name, Name: name, Version: "1.0.0", Status: models.PluginStatusActive, InstalledAt: time.Now(),
	}))
	require.NoError(f.t, f.plugins.AppendToOrder(f.ctx, models.PluginHookInputConverter, "local", name))
	require.NoError(f.t, f.pm.LoadPlugin(f.ctx, "local", name))
}

// conversions counts the calls the test converter id had.
func (f *fixture) conversions(id string) int {
	f.t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dataDir, "local", id, "calls.log"))
	if os.IsNotExist(err) {
		return 0
	}
	require.NoError(f.t, err)
	return strings.Count(string(data), "\n")
}

// noConverters gives lib an input converter order of its own with none.
func (f *fixture) noConverters(lib *models.Library) {
	f.t.Helper()
	require.NoError(f.t, f.plugins.SetLibraryOrder(f.ctx, lib.ID, models.PluginHookInputConverter, []models.LibraryPluginHookConfig{}))
}

func TestUpload_ConvertsBeforeTheReviewAndKeepsTheOriginal(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installConverter("qa-wrap", false, false)
	path := writeFile(t, t.TempDir(), "Story.qaw", "Once upon a time")
	resp := f.sendAll(f.create(source{path: path}), source{path: path})

	fr := file(t, resp, "Story.qaw")
	assert.True(t, fr.Convertible)
	assert.True(t, fr.CanBeMain)
	assert.Equal(t, models.FileTypeEPUB, *fr.ConvertedFileType)
	require.NotNil(t, fr.ConvertedName)
	assert.Equal(t, "Story.epub", *fr.ConvertedName)
	require.NotNil(t, fr.ConvertedFrom)
	assert.Equal(t, "qaw", *fr.ConvertedFrom)
	assert.True(t, fr.KeepsOriginal)
	b := book(t, resp, "Story")
	assert.Nil(t, b.Blocked)
	assert.Equal(t, 1, f.conversions("qa-wrap"))

	resp = f.add()
	added := f.libraryBook(*book(t, resp, "Story").BookID)
	assert.Equal(t, []string{"Story.epub:main", "Story.qaw:supplement"}, fileNames(added.Files))
	assert.Empty(t, f.heldFiles())
	// No Scan converts the original again.
	f.scan()
	assert.Equal(t, 1, f.conversions("qa-wrap"))
	assert.Len(t, f.libraryBook(added.ID).Files, 2)
	assert.Len(t, f.libraryBooks(), 1)
}

func TestUpload_DeletesTheOriginalWhenItsConverterDoes(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installConverter("qa-replace", true, true)
	path := writeFile(t, t.TempDir(), "Story.qaw", "Once upon a time")
	resp := f.sendAll(f.create(source{path: path}), source{path: path})
	assert.False(t, file(t, resp, "Story.qaw").KeepsOriginal)
	resp = f.add()
	added := f.libraryBook(*book(t, resp, "Story").BookID)
	assert.Equal(t, []string{"Story.epub:main"}, fileNames(added.Files))
	assert.Empty(t, f.heldFiles())
}

func TestUpload_ConvertsAgainOnlyForOtherConverters(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installConverter("qa-wrap", false, false)
	same := f.addLibrary("Same converters", true)
	none := f.addLibrary("No converters", true)
	f.noConverters(none)
	src := t.TempDir()
	sources := []source{{path: writeFile(t, src, "Story.qaw", "Once upon a time")}, {path: dune(t, src)}}
	resp := f.sendAll(f.create(sources...), sources...)
	story := book(t, resp, "Story")
	assert.Equal(t, 1, f.conversions("qa-wrap"))

	// The same converters in the same order: nothing to convert again.
	resp = f.patch(fmt.Sprintf("/books/%d", story.ID), uploads.SetDestinationPayload{ChangePayload: at(resp), LibraryID: same.ID, LibraryPathID: same.LibraryPaths[0].ID})
	assert.Equal(t, 1, f.conversions("qa-wrap"))
	assert.Nil(t, book(t, resp, "Story").Blocked)

	// None there: it can't be added there, and Dune is added without it.
	resp = f.patch(fmt.Sprintf("/books/%d", story.ID), uploads.SetDestinationPayload{ChangePayload: at(resp), LibraryID: none.ID, LibraryPathID: none.LibraryPaths[0].ID})
	blocked := book(t, resp, "Story").Blocked
	require.NotNil(t, blocked)
	assert.Equal(t, "No converters can't convert .qaw files. Choose a library that can.", *blocked)
	assert.Nil(t, file(t, resp, "Story.qaw").ConvertedFileType)
	assert.True(t, resp.ReviewReady)
	resp = f.add()
	assert.Equal(t, models.UploadBookStatusAdded, book(t, resp, "Dune").Status)
	assert.Equal(t, models.UploadBookStatusReview, book(t, resp, "Story").Status)

	// Back to a Library that converts it.
	resp = f.patch(fmt.Sprintf("/books/%d", story.ID), uploads.SetDestinationPayload{ChangePayload: at(resp), LibraryID: f.lib.ID, LibraryPathID: f.lib.LibraryPaths[0].ID})
	assert.Equal(t, 2, f.conversions("qa-wrap"))
	assert.Nil(t, book(t, resp, "Story").Blocked)
	resp = f.add()
	assert.Equal(t, models.UploadBookStatusAdded, book(t, resp, "Story").Status)
}

func TestUpload_KeepsAFileOnlyAnotherLibraryConverts(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installConverter("qa-wrap", false, false)
	f.noConverters(f.lib)
	other := f.addLibrary("Converts", true)
	path := writeFile(t, t.TempDir(), "Story.qaw", "Once upon a time")
	resp := f.sendAll(f.create(source{path: path}), source{path: path})
	fr := file(t, resp, "Story.qaw")
	assert.Equal(t, models.UploadFileStatusReady, fr.Status)
	assert.True(t, fr.Convertible)
	b := book(t, resp, "Story")
	require.NotNil(t, b.Blocked)

	resp = f.patch(fmt.Sprintf("/books/%d", b.ID), uploads.SetDestinationPayload{ChangePayload: at(resp), LibraryID: other.ID, LibraryPathID: other.LibraryPaths[0].ID})
	assert.Nil(t, book(t, resp, "Story").Blocked)
	resp = f.add()
	assert.Equal(t, models.UploadBookStatusAdded, book(t, resp, "Story").Status)
}

func TestUpload_AnswersOnlyWhatWasAsked(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	seeded := f.seed(filepath.Join(f.libDir, "Dune"), "Dune", func(dir string) { dune(t, dir) })
	path := testgen.GenerateEPUB(t, t.TempDir(), "Dune (Ace).epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, Description: "Another edition"})
	resp := f.sendAll(f.create(source{path: path}), source{path: path})
	b := book(t, resp, "Dune")
	require.True(t, b.Asking)

	rec := f.do(f.user, http.MethodPost, "/api/uploads/current/add", at(resp))
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), "Answer every question first.")

	// An answer about another Book than the one asked about isn't saved.
	answerPath := fmt.Sprintf("/api/uploads/current/books/%d/answer", b.ID)
	rec = f.do(f.user, http.MethodPost, answerPath, uploads.AnswerPayload{ChangePayload: at(resp), Answer: models.UploadBookAnswerExisting, MatchBookID: seeded.ID + 100})
	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())

	// The Book asked about is deleted before the answer: the answer is
	// saved, and adding says why the files make a new Book instead.
	_, err := f.db.NewDelete().Model((*models.File)(nil)).Where("book_id = ?", seeded.ID).Exec(f.ctx)
	require.NoError(t, err)
	_, err = f.db.NewDelete().Model((*models.Book)(nil)).Where("id = ?", seeded.ID).Exec(f.ctx)
	require.NoError(t, err)
	rec = f.do(f.user, http.MethodPost, answerPath, uploads.AnswerPayload{ChangePayload: at(f.current()), Answer: models.UploadBookAnswerExisting, MatchBookID: seeded.ID})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	resp = f.add()
	b = book(t, resp, "Dune")
	assert.Equal(t, models.UploadBookStatusReview, b.Status)
	require.NotNil(t, b.Error)
	assert.Contains(t, *b.Error, "is gone")
	resp = f.add()
	assert.Equal(t, models.UploadBookStatusAdded, book(t, resp, "Dune").Status)
}

func TestUpload_AddsBooksSplitFromEachOtherWithoutAsking(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: dune(t, src)},
		{path: testgen.GenerateEPUB(t, src, "Dune (Ace).epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, Description: "Another edition"})},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	require.Len(t, resp.Books, 1)
	resp = f.move(resp, file(t, resp, "Dune (Ace).epub").ID, uploads.MovePayload{Separate: true})
	require.Len(t, resp.Books, 2)

	// The first one added is this Upload's own, not a Book to ask about.
	resp = f.add()
	for _, b := range resp.Books {
		assert.Equal(t, models.UploadBookStatusAdded, b.Status, "%+v", b.Error)
	}
	assert.Len(t, f.libraryBooks(), 2)
}

func TestUpload_AddsACopyOfAFileDeletedSince(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	path := dune(t, t.TempDir())
	seeded := f.seed(filepath.Join(f.libDir, "Dune"), "Dune", func(dir string) {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "Dune.epub"), data, 0o644))
	})
	resp := f.sendAll(f.create(source{path: path}), source{path: path})
	resp = f.answerCopy(resp, file(t, resp, "Dune.epub").ID, models.UploadCopyAnswerLeaveOut)
	assert.True(t, book(t, resp, "Dune").LeftOut)

	_, err := f.db.NewDelete().Model((*models.File)(nil)).Where("book_id = ?", seeded.ID).Exec(f.ctx)
	require.NoError(t, err)
	_, err = f.db.NewDelete().Model((*models.Book)(nil)).Where("id = ?", seeded.ID).Exec(f.ctx)
	require.NoError(t, err)
	resp = f.current()
	assert.False(t, book(t, resp, "Dune").LeftOut)
	resp = f.add()
	assert.Equal(t, models.UploadBookStatusAdded, book(t, resp, "Dune").Status)
}

func TestUpload_FolderFilesJoinTheirBookWhenTheLastOneFails(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{notOrganized: true})
	src := t.TempDir()
	sources := []source{
		{path: dune(t, src), folder: "Dune"},
		{path: writeFile(t, src, "Notes.lit", "a LIT file"), folder: "Dune"},
		{path: writeFile(t, src, "Broken.epub", "not an EPUB"), folder: "Dune"},
	}
	resp := f.create(sources...)
	resp = f.sendAll(resp, sources[0], sources[1])
	assert.Nil(t, file(t, resp, "Notes.lit").UploadBookID, "waits for the rest of its folder")
	assert.True(t, resp.Pending)

	resp = f.sendAll(resp, sources[2])
	assert.Equal(t, models.UploadFileStatusProblem, file(t, resp, "Broken.epub").Status)
	notes := file(t, resp, "Notes.lit")
	require.NotNil(t, notes.UploadBookID)
	assert.Equal(t, book(t, resp, "Dune").ID, *notes.UploadBookID)
	assert.True(t, notes.Supplement)
}

func TestUpload_NeverAddsToABookInALibraryTheUserCantAccess(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	annex := f.addLibrary("Annex", false)
	hidden := f.seed(filepath.Join(annex.LibraryPaths[0].Filepath, "Neuromancer"), "Neuromancer", func(dir string) {
		testgen.GenerateEPUB(t, dir, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})
	})
	f.user = f.insertUser("lib-only", models.RoleLibrarian, &f.lib.ID)
	path := dune(t, t.TempDir())
	info, err := os.Stat(path)
	require.NoError(t, err)
	files := []uploads.CreateUploadFile{{Name: "Dune.epub", Size: info.Size()}}

	rec := f.do(f.user, http.MethodPost, "/api/uploads", uploads.CreateUploadPayload{LibraryID: &f.lib.ID, BookID: &hidden.ID, Files: files})
	assert.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())

	resp := f.sendAll(f.create(source{path: path}), source{path: path})
	rec = f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/files/%d/move", file(t, resp, "Dune.epub").ID), uploads.MovePayload{ChangePayload: at(resp), BookID: &hidden.ID})
	assert.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
}

func TestUpload_SaysWhenALibraryCantConvertAMisnamedFile(t *testing.T) {
	t.Parallel()
	misnamed := testgen.WriteRARFixture(t, testgen.RAR5Comic, t.TempDir(), "Comic.cbz")
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installTestPlugin("qa-comic")
	none := f.addLibrary("No converters", false)
	f.noConverters(none)
	resp := f.sendAll(f.create(source{path: misnamed}), source{path: misnamed})
	b := resp.Books[0]
	resp = f.patch(fmt.Sprintf("/books/%d", b.ID), uploads.SetDestinationPayload{ChangePayload: at(resp), LibraryID: none.ID, LibraryPathID: none.LibraryPaths[0].ID})
	blocked := book(t, resp, b.Title).Blocked
	require.NotNil(t, blocked)
	assert.Equal(t, "No converters can't convert Comic.cbz, which isn't really a .cbz file. Choose a library that can.", *blocked)
}

func TestUpload_ConvertsAComicThatIsReallyARAR(t *testing.T) {
	t.Parallel()
	src := t.TempDir()
	misnamed := testgen.WriteRARFixture(t, testgen.RAR5Comic, src, "Comic.cbz")

	// With nothing to convert it, it can't be opened.
	f := newFixture(t, fixtureOptions{plugins: true})
	resp := f.sendAll(f.create(source{path: misnamed}), source{path: misnamed})
	assert.Equal(t, models.UploadFileStatusProblem, file(t, resp, "Comic.cbz").Status)

	// A converter that reads RARs makes it a CBZ, as a Scan does.
	f = newFixture(t, fixtureOptions{plugins: true, notOrganized: true})
	f.installTestPlugin("qa-comic")
	resp = f.sendAll(f.create(source{path: misnamed}), source{path: misnamed})
	comic := file(t, resp, "Comic.cbz")
	require.Equal(t, models.UploadFileStatusReady, comic.Status, "%v", comic.Problem)
	assert.True(t, comic.Convertible)
	require.NotNil(t, comic.ConvertedFileType)
	assert.Equal(t, models.FileTypeCBZ, *comic.ConvertedFileType)
	// The review names what it really is, and the original it keeps.
	require.NotNil(t, comic.ConvertedFrom)
	assert.Equal(t, "rar", *comic.ConvertedFrom)
	require.NotNil(t, comic.ConvertedName)
	assert.Equal(t, "Comic.cbz", *comic.ConvertedName)
	assert.True(t, comic.KeepsOriginal)
	resp = f.add()
	b := book(t, resp, resp.Books[0].Title)
	assert.Equal(t, models.UploadBookStatusAdded, b.Status, "%+v", b.Error)
	require.NotNil(t, b.BookID)
	added := f.libraryBook(*b.BookID)
	mains := 0
	for _, lf := range added.Files {
		if lf.FileRole != models.FileRoleSupplement {
			mains++
			assert.Equal(t, models.FileTypeCBZ, lf.FileType)
		}
	}
	assert.Equal(t, 1, mains)
	// The original is kept as a supplement, a RAR under a .cbz name, which
	// no Scan converts again or reads as a Book.
	assert.Len(t, added.Files, 2)
	conversions := f.conversions("qa-comic")
	require.Positive(t, conversions)
	f.scan()
	assert.Equal(t, conversions, f.conversions("qa-comic"))
	assert.Equal(t, fileNames(added.Files), fileNames(f.libraryBook(added.ID).Files))
	assert.Len(t, f.libraryBooks(), 1)
}

func TestUpload_StopsAskingAboutABookInALibraryTheUserLost(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	annex := f.addLibrary("Annex", false)
	seeded := f.seed(filepath.Join(annex.LibraryPaths[0].Filepath, "Dune"), "Dune", func(dir string) { dune(t, dir) })
	f.user = f.insertUser("both", models.RoleLibrarian, &f.lib.ID)
	_, err := f.db.NewInsert().Model(&models.UserLibraryAccess{UserID: f.user.ID, LibraryID: &annex.ID}).Exec(f.ctx)
	require.NoError(t, err)
	path := testgen.GenerateEPUB(t, t.TempDir(), "Dune (Ace).epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, Description: "Another edition"})
	resp := f.sendAll(f.create(source{path: path}), source{path: path})
	b := book(t, resp, "Dune")
	require.True(t, b.Asking)
	f.answer(resp, b.ID, models.UploadBookAnswerExisting)

	// Access to the Annex goes: nothing is asked about its Book, or shown
	// of it. The page says so before Add, which then makes a new Book.
	_, err = f.db.NewDelete().Model((*models.UserLibraryAccess)(nil)).Where("user_id = ?", f.user.ID).Where("library_id = ?", annex.ID).Exec(f.ctx)
	require.NoError(t, err)
	resp = f.current()
	b = book(t, resp, "Dune")
	assert.Nil(t, b.Question)
	assert.True(t, b.TargetLost)
	assert.True(t, b.Addable)
	assert.Equal(t, 0, resp.QuestionsLeft)
	for _, lb := range resp.LibraryBooks {
		assert.NotEqual(t, seeded.ID, lb.ID)
	}
	resp = f.add()
	b = book(t, resp, "Dune")
	assert.Equal(t, models.UploadBookStatusAdded, b.Status, "%+v", b.Error)
	require.NotNil(t, b.BookID)
	assert.NotEqual(t, seeded.ID, *b.BookID)
	assert.Equal(t, f.lib.ID, f.libraryBook(*b.BookID).LibraryID)
	assert.False(t, b.TargetLost)
}

func TestUpload_StopsAskingAboutACopyInALibraryTheUserLost(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	annex := f.addLibrary("Annex", false)
	path := dune(t, t.TempDir())
	f.seed(filepath.Join(annex.LibraryPaths[0].Filepath, "Dune"), "Dune", func(dir string) {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "Dune.epub"), data, 0o644))
	})
	f.user = f.insertUser("both", models.RoleLibrarian, &f.lib.ID)
	_, err := f.db.NewInsert().Model(&models.UserLibraryAccess{UserID: f.user.ID, LibraryID: &annex.ID}).Exec(f.ctx)
	require.NoError(t, err)
	resp := f.sendAll(f.create(source{path: path}), source{path: path})
	require.True(t, file(t, resp, "Dune.epub").AskingCopy)

	_, err = f.db.NewDelete().Model((*models.UserLibraryAccess)(nil)).Where("user_id = ?", f.user.ID).Where("library_id = ?", annex.ID).Exec(f.ctx)
	require.NoError(t, err)
	resp = f.current()
	copied := file(t, resp, "Dune.epub")
	assert.False(t, copied.AskingCopy)
	assert.Nil(t, copied.CopyOfBookID)
	assert.Equal(t, 0, resp.QuestionsLeft)
	resp = f.add()
	b := book(t, resp, "Dune")
	assert.Equal(t, models.UploadBookStatusAdded, b.Status, "%+v", b.Error)
	assert.Equal(t, f.lib.ID, f.libraryBook(*b.BookID).LibraryID)
}

func TestUpload_AsksAboutAnotherCopyWhenTheOneAskedAboutIsLost(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{notOrganized: true})
	annex := f.addLibrary("Annex", false)
	path := dune(t, t.TempDir())
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	place := func(dir string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "Dune.epub"), data, 0o644))
	}
	inAnnex := f.seed(filepath.Join(annex.LibraryPaths[0].Filepath, "Dune"), "Dune", place)
	require.NoError(t, os.MkdirAll(filepath.Join(f.libDir, "Dune"), 0o755))
	place(filepath.Join(f.libDir, "Dune"))
	f.scan()
	f.user = f.insertUser("both", models.RoleLibrarian, &f.lib.ID)
	_, err = f.db.NewInsert().Model(&models.UserLibraryAccess{UserID: f.user.ID, LibraryID: &annex.ID}).Exec(f.ctx)
	require.NoError(t, err)
	resp := f.sendAll(f.create(source{path: path}), source{path: path})
	copied := file(t, resp, "Dune.epub")
	require.True(t, copied.AskingCopy)
	require.NotNil(t, copied.CopyOfBookID)
	require.Equal(t, inAnnex.ID, *copied.CopyOfBookID)

	// The Annex goes; adding finds the copy in the library still reached.
	_, err = f.db.NewDelete().Model((*models.UserLibraryAccess)(nil)).Where("user_id = ?", f.user.ID).Where("library_id = ?", annex.ID).Exec(f.ctx)
	require.NoError(t, err)
	resp = f.add()
	b := book(t, resp, "Dune")
	assert.Equal(t, models.UploadBookStatusReview, b.Status)
	copied = file(t, resp, "Dune.epub")
	assert.True(t, copied.AskingCopy)
	require.NotNil(t, copied.CopyOfBookID)
	assert.NotEqual(t, inAnnex.ID, *copied.CopyOfBookID)
}

func TestUpload_AsksWhereABookGoesWhenItsLibraryIsLost(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	annex := f.addLibrary("Annex", false)
	seeded := f.seed(filepath.Join(annex.LibraryPaths[0].Filepath, "Dune"), "Dune", func(dir string) { dune(t, dir) })
	f.user = f.insertUser("both", models.RoleLibrarian, &f.lib.ID)
	_, err := f.db.NewInsert().Model(&models.UserLibraryAccess{UserID: f.user.ID, LibraryID: &annex.ID}).Exec(f.ctx)
	require.NoError(t, err)
	path := testgen.GenerateEPUB(t, t.TempDir(), "Atlas.epub", testgen.EPUBOptions{Title: "Atlas", Authors: []string{"Ann Author"}})
	resp := f.sendAll(f.create(source{path: path}), source{path: path})
	resp = f.move(resp, file(t, resp, "Atlas.epub").ID, uploads.MovePayload{BookID: &seeded.ID})
	// It joins Dune, in the Annex.
	b := book(t, resp, "Dune")
	require.NotNil(t, b.LibraryID)
	assert.Equal(t, annex.ID, *b.LibraryID)

	// Its Book and its Library both go: it's asked where it goes instead.
	_, err = f.db.NewDelete().Model((*models.UserLibraryAccess)(nil)).Where("user_id = ?", f.user.ID).Where("library_id = ?", annex.ID).Exec(f.ctx)
	require.NoError(t, err)
	_, err = f.db.NewUpdate().Model((*models.UploadBook)(nil)).Set("error = ?", "You can no longer add books to this library.").Where("id = ?", b.ID).Exec(f.ctx)
	require.NoError(t, err)
	resp = f.current()
	b = book(t, resp, "Dune")
	assert.True(t, b.TargetLost)
	assert.False(t, b.Addable)
	require.NotNil(t, b.Blocked)
	assert.Equal(t, "You can no longer add books to Annex. Choose another library.", *b.Blocked)

	// Choosing one it can reach is all it takes, and the old error goes.
	// It's a new Book of its own file now, named for it.
	resp = f.patch(fmt.Sprintf("/books/%d", b.ID), uploads.SetDestinationPayload{ChangePayload: at(resp), LibraryID: f.lib.ID, LibraryPathID: f.lib.LibraryPaths[0].ID})
	b = bookByID(t, resp, b.ID)
	assert.Equal(t, "Atlas", b.Title)
	assert.Equal(t, models.StringList{"Ann Author"}, b.Authors)
	assert.Nil(t, b.Blocked)
	assert.Nil(t, b.Error)
	assert.True(t, b.Addable)
	// The choice holds if the Annex comes back before Add.
	_, err = f.db.NewInsert().Model(&models.UserLibraryAccess{UserID: f.user.ID, LibraryID: &annex.ID}).Exec(f.ctx)
	require.NoError(t, err)
	resp = f.add()
	b = bookByID(t, resp, b.ID)
	assert.Equal(t, models.UploadBookStatusAdded, b.Status, "%+v", b.Error)
	require.NotNil(t, b.BookID)
	assert.NotEqual(t, seeded.ID, *b.BookID)
	assert.Len(t, f.libraryBook(seeded.ID).Files, 1)
	added := f.libraryBook(*b.BookID)
	assert.Equal(t, f.lib.ID, added.LibraryID)
	assert.Equal(t, "Atlas", added.Title)
	assert.Contains(t, added.Filepath, "Atlas")
}

func TestUpload_AsksAgainWhenTheChosenBookIsLost(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	annex := f.addLibrary("Annex", false)
	seeded := f.seed(filepath.Join(f.libDir, "Dune"), "Dune", func(dir string) { dune(t, dir) })
	other := f.seed(filepath.Join(annex.LibraryPaths[0].Filepath, "Neuromancer"), "Neuromancer", func(dir string) {
		testgen.GenerateEPUB(t, dir, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})
	})
	f.user = f.insertUser("both", models.RoleLibrarian, &f.lib.ID)
	path := testgen.GenerateEPUB(t, t.TempDir(), "Dune (Ace).epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, Description: "Another edition"})
	resp := f.sendAll(f.create(source{path: path}), source{path: path})
	b := book(t, resp, "Dune")
	require.True(t, b.Asking)

	// A Book in a library the user can't access isn't one to choose.
	rec := f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/books/%d/answer", b.ID), uploads.AnswerPayload{ChangePayload: at(resp), Answer: models.UploadBookAnswerExisting, MatchBookID: seeded.ID, BookID: &other.ID})
	assert.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())

	_, err := f.db.NewInsert().Model(&models.UserLibraryAccess{UserID: f.user.ID, LibraryID: &annex.ID}).Exec(f.ctx)
	require.NoError(t, err)
	resp = f.change(fmt.Sprintf("/books/%d/answer", b.ID), uploads.AnswerPayload{ChangePayload: at(resp), Answer: models.UploadBookAnswerExisting, MatchBookID: seeded.ID, BookID: &other.ID})
	require.False(t, book(t, resp, "Dune").Asking)

	// The chosen Book goes out of reach: the question is asked again.
	_, err = f.db.NewDelete().Model((*models.UserLibraryAccess)(nil)).Where("user_id = ?", f.user.ID).Where("library_id = ?", annex.ID).Exec(f.ctx)
	require.NoError(t, err)
	resp = f.current()
	b = book(t, resp, "Dune")
	assert.True(t, b.Asking)
	assert.True(t, b.TargetLost)
	assert.False(t, b.Addable)
	assert.Equal(t, 1, resp.QuestionsLeft)
}

func TestUpload_MovesNothingIntoAnAddedBookTheUserLost(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	annex := f.addLibrary("Annex", false)
	f.user = f.insertUser("both", models.RoleLibrarian, &f.lib.ID)
	_, err := f.db.NewInsert().Model(&models.UserLibraryAccess{UserID: f.user.ID, LibraryID: &annex.ID}).Exec(f.ctx)
	require.NoError(t, err)
	src := t.TempDir()
	sources := []source{
		{path: dune(t, src)},
		{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})},
	}
	duneBook := book(t, f.sendAll(f.create(sources...), sources[0]), "Dune")
	f.patch(fmt.Sprintf("/books/%d", duneBook.ID), uploads.SetDestinationPayload{ChangePayload: at(f.current()), LibraryID: annex.ID, LibraryPathID: annex.LibraryPaths[0].ID})
	f.addArriving("Neuromancer.epub")
	resp := f.sendAll(f.current(), sources[1])
	require.Equal(t, models.UploadBookStatusAdded, bookByID(t, resp, duneBook.ID).Status)

	_, err = f.db.NewDelete().Model((*models.UserLibraryAccess)(nil)).Where("user_id = ?", f.user.ID).Where("library_id = ?", annex.ID).Exec(f.ctx)
	require.NoError(t, err)
	resp = f.current()
	path := fmt.Sprintf("/api/uploads/current/files/%d/move", file(t, resp, "Neuromancer.epub").ID)
	rec := f.do(f.user, http.MethodPost, path, uploads.MovePayload{ChangePayload: at(resp), UploadBookID: &duneBook.ID})
	assert.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
	path = fmt.Sprintf("/api/uploads/current/books/%d/move", *file(t, resp, "Neuromancer.epub").UploadBookID)
	rec = f.do(f.user, http.MethodPost, path, uploads.MoveBookPayload{ChangePayload: at(resp), UploadBookID: &duneBook.ID})
	assert.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
}

func TestUpload_AsksAboutTheBookItsCopyIsIn(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{notOrganized: true})
	src := t.TempDir()
	path := dune(t, src)
	// Two Books titled Dune; the second holds a copy of the file.
	f.seed(filepath.Join(f.libDir, "Dune Audio"), "Dune", func(dir string) {
		testgen.GenerateEPUB(t, dir, "Dune Audio.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, Description: "Another"})
	})
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(f.libDir, "Dune Copy"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(f.libDir, "Dune Copy", "Dune.epub"), data, 0o644))
	f.scan()
	books := f.libraryBooks()
	require.Len(t, books, 2)
	var holder *models.Book
	for _, b := range books {
		if filepath.Base(b.Filepath) == "Dune Copy" {
			holder = b
		}
	}
	require.NotNil(t, holder)

	resp := f.sendAll(f.create(source{path: path}), source{path: path})
	resp = f.answerCopy(resp, file(t, resp, "Dune.epub").ID, models.UploadCopyAnswerAdd)
	b := book(t, resp, "Dune")
	require.NotNil(t, b.MatchBookID)
	assert.Equal(t, holder.ID, *b.MatchBookID)
}

func TestUpload_AddsToAnotherBookThanTheOneAskedAbout(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	seeded := f.seed(filepath.Join(f.libDir, "Dune"), "Dune", func(dir string) { dune(t, dir) })
	other := f.seed(filepath.Join(f.libDir, "Neuromancer"), "Neuromancer", func(dir string) {
		testgen.GenerateEPUB(t, dir, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})
	})
	path := testgen.GenerateEPUB(t, t.TempDir(), "Dune (Ace).epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}, Description: "Another edition"})
	resp := f.sendAll(f.create(source{path: path}), source{path: path})
	b := book(t, resp, "Dune")
	require.True(t, b.Asking)

	// Only a Book the user can reach.
	missing := other.ID + 1000
	rec := f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/books/%d/answer", b.ID), uploads.AnswerPayload{ChangePayload: at(resp), Answer: models.UploadBookAnswerExisting, MatchBookID: seeded.ID, BookID: &missing})
	assert.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())

	resp = f.change(fmt.Sprintf("/books/%d/answer", b.ID), uploads.AnswerPayload{ChangePayload: at(resp), Answer: models.UploadBookAnswerExisting, MatchBookID: seeded.ID, BookID: &other.ID})
	b = book(t, resp, "Dune")
	assert.False(t, b.Asking)
	require.NotNil(t, b.TargetBookID)
	assert.Equal(t, other.ID, *b.TargetBookID)
	resp = f.add()
	assert.Equal(t, models.UploadBookStatusAdded, book(t, resp, "Dune").Status)
	assert.Len(t, f.libraryBook(other.ID).Files, 2)
	assert.Len(t, f.libraryBook(seeded.ID).Files, 1)
}

func bookByID(t *testing.T, resp uploads.UploadResponse, id int) uploads.UploadBookResponse {
	t.Helper()
	for _, b := range resp.Books {
		if b.ID == id {
			return b
		}
	}
	t.Fatalf("no book %d in the upload", id)
	return uploads.UploadBookResponse{}
}

func TestUpload_KeepsTheBooksNameWhenAFileLeftOutIsConverted(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installConverter("qa-wrap", false, false)
	f.installConverter("qa-wrap-2", false, false)
	other := f.addLibrary("Other", true)
	require.NoError(t, f.plugins.SetLibraryOrder(f.ctx, other.ID, models.PluginHookInputConverter, []models.LibraryPluginHookConfig{
		{Scope: "local", PluginID: "qa-wrap-2", Mode: models.PluginModeEnabled},
	}))
	seeded := f.seed(filepath.Join(f.libDir, "Neuromancer"), "Neuromancer", func(dir string) {
		testgen.GenerateEPUB(t, dir, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})
	})
	src := t.TempDir()
	story := writeFile(t, src, "Story.qaw", "Once upon a time")
	dunePath := dune(t, src)
	sources := []source{{path: story}, {path: dunePath}}
	resp := f.sendAll(f.create(sources...), sources...)
	b := book(t, resp, "Dune")
	resp = f.move(resp, file(t, resp, "Story.qaw").ID, uploads.MovePayload{UploadBookID: &b.ID})

	// Story.qaw is left out as a copy, and converted again for another
	// Library: Dune keeps its name, its one main file's.
	_, err := f.db.NewUpdate().Model((*models.UploadFile)(nil)).
		Set("copy_of_file_id = ?", seeded.Files[0].ID).
		Set("copy_answer = ?", models.UploadCopyAnswerLeaveOut).
		Where("id = ?", file(t, resp, "Story.qaw").ID).Exec(f.ctx)
	require.NoError(t, err)
	resp = f.patch(fmt.Sprintf("/books/%d", b.ID), uploads.SetDestinationPayload{ChangePayload: at(f.current()), LibraryID: other.ID, LibraryPathID: other.LibraryPaths[0].ID})
	assert.Equal(t, 1, f.conversions("qa-wrap-2"))
	assert.Equal(t, "Dune", bookByID(t, resp, b.ID).Title)
}

func (f *fixture) moveBook(resp uploads.UploadResponse, bookID int, payload uploads.MoveBookPayload) uploads.UploadResponse {
	f.t.Helper()
	payload.ChangePayload = at(resp)
	return f.change(fmt.Sprintf("/books/%d/move", bookID), payload)
}

func TestUpload_MovesEveryFileOfABookIntoAnother(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{notOrganized: true})
	seeded := f.seed(filepath.Join(f.libDir, "Saga"), "Saga", func(dir string) {
		testgen.GenerateEPUB(t, dir, "Saga.epub", testgen.EPUBOptions{Title: "Saga", Authors: []string{"Brian K. Vaughan"}})
	})
	src := t.TempDir()
	sources := audiobook(t, src, "", 2)
	sources = append(sources,
		source{path: dune(t, src)},
		source{path: testgen.GenerateEPUB(t, src, "Neuromancer.epub", testgen.EPUBOptions{Title: "Neuromancer", Authors: []string{"William Gibson"}})},
		source{path: testgen.GeneratePDF(t, src, "Neuromancer.pdf", testgen.PDFOptions{})},
		source{path: testgen.GenerateEPUB(t, src, "Count Zero.epub", testgen.EPUBOptions{Title: "Count Zero", Authors: []string{"William Gibson"}})},
	)
	resp := f.sendAll(f.create(sources...), sources[:5]...)
	require.Len(t, resp.Books, 2)
	duneBook := book(t, resp, "Dune")
	neuromancer := book(t, resp, "Neuromancer")
	pdf := file(t, resp, "Neuromancer.pdf")
	resp = f.change(fmt.Sprintf("/files/%d/role", pdf.ID), uploads.RolePayload{ChangePayload: at(resp), Supplement: true})

	// Nowhere, or two places, is refused.
	rec := f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/books/%d/move", duneBook.ID), uploads.MoveBookPayload{ChangePayload: at(resp)})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
	rec = f.do(f.user, http.MethodPost, fmt.Sprintf("/api/uploads/current/books/%d/move", duneBook.ID), uploads.MoveBookPayload{ChangePayload: at(resp), UploadBookID: &neuromancer.ID, BookID: &seeded.ID})
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())

	// Into itself changes nothing, not even the revision.
	before := resp.Revision
	resp = f.moveBook(resp, duneBook.ID, uploads.MoveBookPayload{UploadBookID: &duneBook.ID})
	assert.Equal(t, duneBook.ID, *file(t, resp, "Dune.epub").UploadBookID)
	assert.Equal(t, before, resp.Revision)

	// Every file of Dune goes to Neuromancer's Book, its Tracks together,
	// and the supplement stays one.
	resp = f.moveBook(resp, duneBook.ID, uploads.MoveBookPayload{UploadBookID: &neuromancer.ID})
	for _, name := range []string{"01 Dune.mp3", "02 Dune.mp3", "Dune.epub", "Neuromancer.epub", "Neuromancer.pdf"} {
		assert.Equal(t, neuromancer.ID, *file(t, resp, name).UploadBookID, name)
	}
	assert.True(t, file(t, resp, "Neuromancer.pdf").Supplement)
	assert.False(t, file(t, resp, "Dune.epub").Supplement)
	assert.Equal(t, models.UploadBookStatusRemoved, bookByID(t, resp, duneBook.ID).Status)
	ab := audiobookOf(t, resp, "01 Dune.mp3")
	assert.Equal(t, neuromancer.ID, ab.UploadBookID)
	assert.Len(t, ab.FileIDs, 2)
	assert.True(t, ab.Pinned)

	// Another file arriving regroups the Upload, which keeps them there.
	resp = f.sendAll(resp, sources[5])
	assert.Equal(t, neuromancer.ID, *file(t, resp, "Dune.epub").UploadBookID)
	assert.Equal(t, neuromancer.ID, audiobookOf(t, resp, "01 Dune.mp3").UploadBookID)

	// Count Zero goes to a Book in the library instead.
	countZero := *file(t, resp, "Count Zero.epub").UploadBookID
	resp = f.moveBook(resp, countZero, uploads.MoveBookPayload{BookID: &seeded.ID})
	to := bookByID(t, resp, *file(t, resp, "Count Zero.epub").UploadBookID)
	require.NotNil(t, to.TargetBookID)
	assert.Equal(t, seeded.ID, *to.TargetBookID)
	assert.Nil(t, to.Question)
}

// A Book moved into another takes that Book's details: its files set them,
// and its folder is named after it, whichever Book's files came first.
func TestUpload_MovingABookIntoAnotherKeepsThatBooksDetails(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Deep Work.epub", testgen.EPUBOptions{Title: "Deep Work", Authors: []string{"Cal Newport"}})},
		{path: testgen.GenerateEPUB(t, src, "Atomic Habits.epub", testgen.EPUBOptions{Title: "Atomic Habits", Authors: []string{"James Clear"}})},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	require.Len(t, resp.Books, 2)
	atomic := book(t, resp, "Atomic Habits")
	resp = f.moveBook(resp, book(t, resp, "Deep Work").ID, uploads.MoveBookPayload{UploadBookID: &atomic.ID})
	moved := bookByID(t, resp, atomic.ID)
	assert.Equal(t, "Atomic Habits", moved.Title)
	require.NotEmpty(t, moved.DetailsOrder)
	assert.Equal(t, file(t, resp, "Atomic Habits.epub").ID, moved.DetailsOrder[0])

	resp = f.add()
	added := f.libraryBook(*bookByID(t, resp, atomic.ID).BookID)
	assert.Equal(t, "Atomic Habits", added.Title)
	assert.Equal(t, "[James Clear] Atomic Habits", filepath.Base(added.Filepath))
}

// A pin left naming a file that has since gone to another Book is no pin:
// the next files moved in keep the details of what the Book has now.
func TestUpload_MovingIntoABookWhoseLeadLeftKeepsItsDetails(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: testgen.GeneratePDF(t, src, "Atlas.pdf", testgen.PDFOptions{Title: "Atlas", Author: "Ann Author"})},
		{path: testgen.GenerateEPUB(t, src, "Atlas.epub", testgen.EPUBOptions{Title: "Atlas", Authors: []string{"Ann Author"}})},
		{path: testgen.GenerateEPUB(t, src, "Emma.epub", testgen.EPUBOptions{Title: "Emma", Authors: []string{"Jane Austen"}})},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	atlas := *file(t, resp, "Atlas.epub").UploadBookID
	require.Equal(t, atlas, *file(t, resp, "Atlas.pdf").UploadBookID)
	// The EPUB, chosen, goes off on its own.
	epub := file(t, resp, "Atlas.epub").ID
	resp = f.chooseDetails(resp, atlas, &epub)
	require.Equal(t, &epub, bookByID(t, resp, atlas).DetailsFileID)
	resp = f.move(resp, epub, uploads.MovePayload{Separate: true})
	require.Nil(t, bookByID(t, resp, atlas).DetailsFileID)

	resp = f.moveBook(resp, *file(t, resp, "Emma.epub").UploadBookID, uploads.MoveBookPayload{UploadBookID: &atlas})
	assert.Equal(t, file(t, resp, "Atlas.pdf").ID, bookByID(t, resp, atlas).DetailsOrder[0])
}

// Files moved in keep the details of the file the review lists first,
// one to identify before an automatic one.
func TestUpload_MovingIntoABookKeepsTheFileToIdentifyFirst(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GeneratePDF(t, src, "Dune.pdf", testgen.PDFOptions{Title: "Dune", Author: "Frank Herbert"})},
		{path: testgen.GenerateEPUB(t, src, "Emma.epub", testgen.EPUBOptions{Title: "Emma", Authors: []string{"Jane Austen"}})},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	dune := book(t, resp, "Dune")
	pdf := file(t, resp, "Dune.pdf").ID
	resp = f.change(fmt.Sprintf("/files/%d/metadata", file(t, resp, "Dune.epub").ID), uploads.SetFileMetadataPayload{ChangePayload: at(resp), Metadata: ptrTo(models.UploadMetadataAutomatic)})
	require.Equal(t, pdf, bookByID(t, resp, dune.ID).DetailsOrder[0])

	resp = f.moveBook(resp, book(t, resp, "Emma").ID, uploads.MoveBookPayload{UploadBookID: &dune.ID})
	assert.Equal(t, pdf, bookByID(t, resp, dune.ID).DetailsOrder[0])
}

// An audiobook that sets its Book's details names the Book, with no match
// to set them: it's imported before the ebooks, as the preview says, and
// whichever of its Tracks is first.
func TestUpload_AnAudiobookSettingTheDetailsNamesTheBook(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := append(audiobook(t, src, "", 2),
		source{path: testgen.GenerateEPUB(t, src, "Arrakis.epub", testgen.EPUBOptions{Title: "Arrakis", Authors: []string{"Ann Author"}})})
	resp := f.sendAll(f.create(sources...), sources...)
	require.Len(t, resp.Books, 2)
	dune := *file(t, resp, "01 Dune.mp3").UploadBookID
	resp = f.moveBook(resp, *file(t, resp, "Arrakis.epub").UploadBookID, uploads.MoveBookPayload{UploadBookID: &dune})
	ab := audiobookOf(t, resp, "01 Dune.mp3")
	resp = f.audiobookChange(ab.ID, "order", uploads.TrackOrderPayload{ChangePayload: at(resp), FileIDs: []int{ab.FileIDs[1], ab.FileIDs[0]}})
	resp = f.setAllAutomatic(resp)

	assert.Equal(t, "Dune", f.preview(dune).Title)
	resp = f.add()
	assert.Equal(t, "Dune", f.libraryBook(*bookByID(t, resp, dune).BookID).Title)
}

// Files moved in that wouldn't set the Book's details leave it to Shisho,
// so a file arriving later can still set them as it would have.
func TestUpload_MovingInFilesThatDontLeadChoosesNothing(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GeneratePDF(t, src, "Atlas.pdf", testgen.PDFOptions{Title: "Atlas", Author: "Ann Author"})},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	dune := book(t, resp, "Dune")
	resp = f.move(resp, file(t, resp, "Atlas.pdf").ID, uploads.MovePayload{UploadBookID: &dune.ID})
	assert.Nil(t, bookByID(t, resp, dune.ID).DetailsFileID)
}

// A file to identify sets its Book's details before an automatic one, so
// adding imports it first, as the review lists it, even where ebook
// covers come first.
func TestUpload_AFileToIdentifyNamesTheBookBeforeAnAutomaticOne(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := append(audiobook(t, src, "", 2),
		source{path: testgen.GenerateEPUB(t, src, "Arrakis.epub", testgen.EPUBOptions{Title: "Arrakis", Authors: []string{"Ann Author"}})})
	resp := f.sendAll(f.create(sources...), sources...)
	dune := *file(t, resp, "01 Dune.mp3").UploadBookID
	epub := file(t, resp, "Arrakis.epub").ID
	resp = f.change(fmt.Sprintf("/files/%d/metadata", epub), uploads.SetFileMetadataPayload{ChangePayload: at(resp), Metadata: ptrTo(models.UploadMetadataAutomatic)})
	resp = f.moveBook(resp, *file(t, resp, "Arrakis.epub").UploadBookID, uploads.MoveBookPayload{UploadBookID: &dune})
	require.Equal(t, file(t, resp, "01 Dune.mp3").ID, bookByID(t, resp, dune).DetailsOrder[0])

	assert.Equal(t, "Dune", f.preview(dune).Title)
	f.review(resp)
	resp = f.addTaking()
	assert.Equal(t, "Dune", f.libraryBook(*bookByID(t, resp, dune).BookID).Title)
}
