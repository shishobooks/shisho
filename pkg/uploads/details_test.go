package uploads_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/uploads"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// chooseDetails picks the file whose match sets a Book's details, nil to
// leave it to Shisho.
func (f *fixture) chooseDetails(resp uploads.UploadResponse, bookID int, fileID *int) uploads.UploadResponse {
	f.t.Helper()
	return f.change(fmt.Sprintf("/books/%d/details-file", bookID), uploads.DetailsFilePayload{ChangePayload: at(resp), FileID: fileID})
}

func matchIDs(matches []uploads.UploadMatchResponse) []int {
	ids := make([]int, len(matches))
	for i, m := range matches {
		ids[i] = m.UploadFileID
	}
	return ids
}

// The File a Book's cover comes from sets its details, whatever order the
// files arrived in: an EPUB before a PDF.
func TestUpload_TheFileTheCoverComesFromSetsTheBooksDetails(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", nil, false)
	src := t.TempDir()
	sources := []source{
		{path: testgen.GeneratePDF(t, src, "Dune.pdf", testgen.PDFOptions{})},
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
	}
	resp := f.review(f.sendAll(f.create(sources...), sources...))
	require.Len(t, resp.Books, 1)
	epub, pdf := file(t, resp, "Dune.epub").ID, file(t, resp, "Dune.pdf").ID
	matches := f.matches()
	assert.Equal(t, []int{epub, pdf}, matchIDs(matches), "listed in the order they set the Book's details")
	assert.Equal(t, []int{epub, pdf}, book(t, resp, "Dune").DetailsOrder)
	assert.True(t, matches[0].SetsBook)
	assert.False(t, matches[1].SetsBook)

	resp = f.addTaking()
	added := libraryFile(t, resp, "Dune.epub")
	assert.True(t, metadataOf(t, resp, added).SetsBook)
	assert.False(t, metadataOf(t, resp, libraryFile(t, resp, "Dune.pdf")).SetsBook)
	b := f.libraryBook(*book(t, resp, "Dune").BookID)
	require.NotNil(t, b.MetadataFileID)
	assert.Equal(t, added, *b.MetadataFileID, "the Book is named after the EPUB")
}

// In a Library whose covers come from audiobooks, the audiobook sets the
// Book's details.
func TestUpload_AnAudiobookSetsTheDetailsWhereCoversComeFromAudiobooks(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	_, err := f.db.NewUpdate().Model(f.lib).Set("cover_aspect_ratio = ?", models.CoverAspectRatioAudiobookFallbackBook).WherePK().Exec(f.ctx)
	require.NoError(t, err)
	f.installEnricher("alpha", nil, false)
	src := t.TempDir()
	sources := append([]source{{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}}, audiobook(t, src, "", 2)...)
	resp := f.review(f.sendAll(f.create(sources...), sources...))
	require.Len(t, resp.Books, 1)
	matches := f.matches()
	assert.Equal(t, []int{file(t, resp, "01 Dune.mp3").ID, file(t, resp, "Dune.epub").ID}, matchIDs(matches))
	assert.Equal(t, matchIDs(matches), resp.Books[0].DetailsOrder)
	assert.True(t, matches[0].SetsBook)
	assert.False(t, matches[1].SetsBook)
}

// The user can choose which file sets the Book's details, which redoes the
// review of the two files whose role changed. A choice that no longer
// stands, as for a file made a supplement, is let go.
func TestUpload_ChoosingTheFileThatSetsTheBooksDetails(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", nil, false)
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GeneratePDF(t, src, "Dune.pdf", testgen.PDFOptions{})},
	}
	resp := f.review(f.sendAll(f.create(sources...), sources...))
	b := book(t, resp, "Dune")
	assert.Nil(t, b.DetailsFileID)
	epub, pdf := file(t, resp, "Dune.epub").ID, file(t, resp, "Dune.pdf").ID
	for _, id := range []int{epub, pdf} {
		rec := f.do(f.user, http.MethodPut, fmt.Sprintf("/api/uploads/current/matches/%d", id), uploads.SaveMatchPayload{UploadID: resp.ID, Reviewed: true})
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	}
	searched := len(f.searches())

	resp = f.chooseDetails(f.current(), b.ID, &pdf)
	b = book(t, resp, "Dune")
	require.NotNil(t, b.DetailsFileID)
	assert.Equal(t, pdf, *b.DetailsFileID)
	matches := f.matches()
	assert.Equal(t, []int{pdf, epub}, matchIDs(matches))
	assert.Equal(t, []int{pdf, epub}, book(t, resp, "Dune").DetailsOrder)
	assert.True(t, matches[0].SetsBook)
	assert.False(t, matches[0].Reviewed, "made for the file's own details only")
	assert.False(t, matches[1].SetsBook)
	assert.False(t, matches[1].Reviewed)
	assert.Len(t, f.searches(), searched, "not searched again")

	resp = f.change(fmt.Sprintf("/files/%d/role", pdf), uploads.RolePayload{ChangePayload: at(resp), Supplement: true})
	assert.Nil(t, book(t, resp, "Dune").DetailsFileID)
	matches = f.matches()
	require.Len(t, matches, 1)
	assert.True(t, matches[0].SetsBook)

	resp = f.chooseDetails(resp, b.ID, &epub)
	resp = f.chooseDetails(resp, b.ID, nil)
	assert.Nil(t, book(t, resp, "Dune").DetailsFileID)
}

// The choice the user makes stays with the files once the Book is added.
func TestUpload_TheChosenFileSetsTheDetailsOnceAdded(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", nil, false)
	src := t.TempDir()
	sources := append([]source{{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}}, audiobook(t, src, "", 2)...)
	resp := f.review(f.sendAll(f.create(sources...), sources...))
	track := file(t, resp, "01 Dune.mp3").ID
	f.chooseDetails(resp, book(t, resp, "Dune").ID, &track)
	matches := f.matches()
	require.Len(t, matches, 2)
	assert.Equal(t, track, matches[0].UploadFileID)
	assert.True(t, matches[0].SetsBook)

	resp = f.addTaking()
	assert.True(t, metadataOf(t, resp, libraryFile(t, resp, "01 Dune.mp3")).SetsBook)
	assert.False(t, metadataOf(t, resp, libraryFile(t, resp, "Dune.epub")).SetsBook)
}

// Only one of a Book's main files can set its details: an audiobook by its
// first Track.
func TestUpload_ChoosingTheDetailsFileRefusesOthers(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", nil, false)
	src := t.TempDir()
	sources := append([]source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GenerateEPUB(t, src, "Emma.epub", testgen.EPUBOptions{Title: "Emma", Authors: []string{"Jane Austen"}})},
	}, audiobook(t, src, "", 2)...)
	resp := f.review(f.sendAll(f.create(sources...), sources...))
	dune := book(t, resp, "Dune")
	path := fmt.Sprintf("/api/uploads/current/books/%d/details-file", dune.ID)
	for name, id := range map[string]int{
		"another Book's file":            file(t, resp, "Emma.epub").ID,
		"an audiobook's second Track":    file(t, resp, "02 Dune.mp3").ID,
		"a file the Upload doesn't have": 999999,
	} {
		rec := f.do(f.user, http.MethodPost, path, uploads.DetailsFilePayload{ChangePayload: at(resp), FileID: &id})
		assert.Equal(t, http.StatusUnprocessableEntity, rec.Code, "%s: %s", name, rec.Body.String())
		assert.Contains(t, rec.Body.String(), "validation_error", name)
	}
	rec := f.do(f.user, http.MethodPost, "/api/uploads/current/books/999999/details-file", uploads.DetailsFilePayload{ChangePayload: at(resp)})
	assert.Equal(t, http.StatusNotFound, rec.Code, rec.Body.String())
}

// Files to identify set the Book's details before automatic ones, so the
// order the files are listed in puts them first.
func TestUpload_FilesToIdentifyComeFirstInTheDetailsOrder(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{})
	src := t.TempDir()
	sources := []source{
		{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})},
		{path: testgen.GeneratePDF(t, src, "Dune.pdf", testgen.PDFOptions{Title: "Dune", Author: "Frank Herbert"})},
	}
	resp := f.sendAll(f.create(sources...), sources...)
	require.Len(t, resp.Books, 1)
	epub, pdf := file(t, resp, "Dune.epub").ID, file(t, resp, "Dune.pdf").ID
	assert.Equal(t, []int{epub, pdf}, resp.Books[0].DetailsOrder)

	resp = f.setAllAutomatic(resp)
	resp = f.change(fmt.Sprintf("/files/%d/metadata", pdf), uploads.SetFileMetadataPayload{ChangePayload: at(resp), Metadata: ptrTo(models.UploadMetadataIdentify)})
	assert.Equal(t, []int{pdf, epub}, resp.Books[0].DetailsOrder)
}

// An audiobook chosen to set the Book's details goes on setting them when
// its Tracks are put in another order, by whichever Track is first.
func TestUpload_AChosenAudiobookStillSetsTheDetailsWhenItsTracksAreReordered(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", nil, false)
	src := t.TempDir()
	sources := append([]source{{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}}, audiobook(t, src, "", 2)...)
	resp := f.review(f.sendAll(f.create(sources...), sources...))
	one, two := file(t, resp, "01 Dune.mp3").ID, file(t, resp, "02 Dune.mp3").ID
	resp = f.chooseDetails(resp, book(t, resp, "Dune").ID, &one)

	ab := audiobookOf(t, resp, "01 Dune.mp3")
	resp = f.audiobookChange(ab.ID, "order", uploads.TrackOrderPayload{ChangePayload: at(resp), FileIDs: []int{two, one}})
	b := book(t, resp, "Dune")
	require.NotNil(t, b.DetailsFileID)
	assert.Equal(t, two, *b.DetailsFileID, "the audiobook is still the one chosen")
	assert.Equal(t, []int{two, file(t, resp, "Dune.epub").ID}, b.DetailsOrder)

	resp = f.addTaking()
	assert.True(t, metadataOf(t, resp, libraryFile(t, resp, "02 Dune.mp3")).SetsBook)
	assert.False(t, metadataOf(t, resp, libraryFile(t, resp, "Dune.epub")).SetsBook)
}

// Split after its Tracks were reordered, a chosen audiobook's first Track
// is the File that goes on setting the details, not the Track first chosen.
func TestUpload_AChosenAudiobookSplitAfterReorderingKeepsItsFirstTrackChosen(t *testing.T) {
	t.Parallel()
	f := newFixture(t, fixtureOptions{plugins: true})
	f.installEnricher("alpha", nil, false)
	src := t.TempDir()
	sources := append([]source{{path: testgen.GenerateEPUB(t, src, "Dune.epub", testgen.EPUBOptions{Title: "Dune", Authors: []string{"Frank Herbert"}})}}, audiobook(t, src, "", 2)...)
	resp := f.review(f.sendAll(f.create(sources...), sources...))
	one, two := file(t, resp, "01 Dune.mp3").ID, file(t, resp, "02 Dune.mp3").ID
	resp = f.chooseDetails(resp, book(t, resp, "Dune").ID, &one)

	ab := audiobookOf(t, resp, "01 Dune.mp3")
	resp = f.audiobookChange(ab.ID, "order", uploads.TrackOrderPayload{ChangePayload: at(resp), FileIDs: []int{two, one}})
	resp = f.audiobookChange(ab.ID, "split", at(resp))
	b := book(t, resp, "Dune")
	require.NotNil(t, b.DetailsFileID)
	assert.Equal(t, two, *b.DetailsFileID, "the Track that was first is the one chosen")
	assert.Equal(t, two, b.DetailsOrder[0])

	resp = f.addTaking()
	assert.True(t, metadataOf(t, resp, libraryFile(t, resp, "02 Dune.mp3")).SetsBook)
	assert.False(t, metadataOf(t, resp, libraryFile(t, resp, "01 Dune.mp3")).SetsBook)
}
