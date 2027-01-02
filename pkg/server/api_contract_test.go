package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/auth"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/config"
	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/downloadcache"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/plugins"
	"github.com/shishobooks/shisho/pkg/reflowable"
	"github.com/shishobooks/shisho/pkg/roles"
	"github.com/shishobooks/shisho/pkg/shishoapp"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/shishobooks/shisho/pkg/worker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// errorResponse is the body the errcodes handler renders for a failed request.
type errorResponse struct {
	Error struct {
		Code       string `json:"code"`
		Message    string `json:"message"`
		StatusCode int    `json:"status_code"`
	} `json:"error"`
}

// requestError sends an authenticated admin request, with any headers
// given, and returns the status code and the wire error code and message of
// the response. It takes the calling test's t, so a subtest's failure stays
// in that subtest.
func (f *resourceDeleteFixture) requestError(t *testing.T, method, path, body string, headers ...map[string]string) (int, string, string) {
	t.Helper()
	token, err := f.authSvc.GenerateToken(f.admin)
	require.NoError(t, err)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	}
	for _, set := range headers {
		for name, value := range set {
			req.Header.Set(name, value)
		}
	}
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	rec := httptest.NewRecorder()
	f.handler.ServeHTTP(rec, req)
	var resp errorResponse
	if rec.Code >= http.StatusBadRequest {
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp), "response body: %s", rec.Body.String())
	}
	return rec.Code, resp.Error.Code, resp.Error.Message
}

// Every rejected request follows one rule through the real routes: payload
// validation is 422, a missing related entity is 404, and the binder's own
// error (400 for a malformed body, 422 for an unknown parameter) reaches the
// client unchanged.
func TestAPIContract_StatusCodes(t *testing.T) {
	t.Parallel()
	f := newResourceDeleteFixture(t)
	seeded := f.seedReviewedBook(models.FileTypeEPUB, nil)
	parent := &models.Publisher{LibraryID: f.lib.ID, Name: "Parent House"}
	f.insert(parent)
	child := &models.Publisher{LibraryID: f.lib.ID, Name: "Child Imprint", ParentID: &parent.ID}
	f.insert(child)
	f.insert(&models.Plugin{Scope: "contract", ID: "installed", Name: "Installed", Version: "1.0.0", Status: models.PluginStatusActive, InstalledAt: time.Now()})
	insertPermissionTestUser(f.ctx, t, f.db, "Émile", models.RoleViewer, nil)
	appReader := insertPermissionTestUser(f.ctx, t, f.db, "appreader", models.RoleViewer, nil)
	appReaderHash, err := auth.HashPassword("app-reader-password")
	require.NoError(t, err)
	_, err = f.db.NewUpdate().Model(appReader).Set("password_hash = ?", appReaderHash).WherePK().Exec(f.ctx)
	require.NoError(t, err)
	// A user whose password is a temporary one, which the Shisho app
	// replaces as it signs in.
	appResetter := insertPermissionTestUser(f.ctx, t, f.db, "appresetter", models.RoleViewer, nil)
	appResetterHash, err := auth.HashPassword("app-reset-temporary")
	require.NoError(t, err)
	_, err = f.db.NewUpdate().Model(appResetter).
		Set("password_hash = ?", appResetterHash).
		Set("must_change_password = ?", true).
		WherePK().Exec(f.ctx)
	require.NoError(t, err)
	// Files on disk for the download and page rejections: a main file of a
	// type with no generator, a PDF that needs a password, and a CBZ with no
	// stored page count.
	fileBook := &models.Book{
		LibraryID: f.lib.ID, Title: "Served Files", TitleSource: models.DataSourceManual,
		SortTitle: "Served Files", SortTitleSource: models.DataSourceFilepath,
		AuthorSource: models.DataSourceFilepath, Filepath: t.TempDir(),
	}
	f.insert(fileBook)
	pluginPath := filepath.Join(fileBook.Filepath, "book.fb2")
	require.NoError(t, os.WriteFile(pluginPath, []byte("fb2"), 0o644))
	pluginFile := &models.File{LibraryID: f.lib.ID, BookID: fileBook.ID, FileType: "fb2", FileRole: models.FileRoleMain, Filepath: pluginPath, FilesizeBytes: 3}
	f.insert(pluginFile)
	lockedPath := testgen.GeneratePDF(t, fileBook.Filepath, "locked.pdf", testgen.PDFOptions{UserPassword: "secret"})
	lockedFile := &models.File{LibraryID: f.lib.ID, BookID: fileBook.ID, FileType: models.FileTypePDF, FileRole: models.FileRoleMain, Filepath: lockedPath, FilesizeBytes: 1}
	f.insert(lockedFile)
	bareKF8Path := testgen.GenerateMOBI(t, fileBook.Filepath, "bare.azw3", testgen.MOBIOptions{Kind: testgen.MOBIKindKF8, Title: "Bare"})
	bareKF8File := &models.File{LibraryID: f.lib.ID, BookID: fileBook.ID, FileType: models.FileTypeAZW3, FileRole: models.FileRoleMain, Filepath: bareKF8Path, FilesizeBytes: 1}
	f.insert(bareKF8File)
	var emptyEPUB bytes.Buffer
	zw := zip.NewWriter(&emptyEPUB)
	for _, entry := range [][2]string{
		{"mimetype", "application/epub+zip"},
		{"OEBPS/content.opf", `<package version="3.0" xmlns="http://www.idpf.org/2007/opf"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>Empty</dc:title></metadata><manifest/><spine/></package>`},
	} {
		w, err := zw.Create(entry[0])
		require.NoError(t, err)
		_, err = w.Write([]byte(entry[1]))
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	emptyEPUBFile := &models.File{LibraryID: f.lib.ID, BookID: fileBook.ID, FileType: models.FileTypeEPUB, FileRole: models.FileRoleMain, Filepath: testgen.WriteFile(t, fileBook.Filepath, "empty.epub", emptyEPUB.Bytes()), FilesizeBytes: 1}
	f.insert(emptyEPUBFile)
	novelPath := testgen.GenerateEPUB(t, fileBook.Filepath, "novel.epub", testgen.EPUBOptions{Title: "Novel"})
	novelFile := &models.File{LibraryID: f.lib.ID, BookID: fileBook.ID, FileType: models.FileTypeEPUB, FileRole: models.FileRoleMain, Filepath: novelPath, FilesizeBytes: 1}
	f.insert(novelFile)
	novel, err := reflowable.Open(context.Background(), novelPath, models.FileTypeEPUB, models.FileTypeEPUB)
	require.NoError(t, err)
	sentence, ok := novel.Find("a test chapter", "", "")
	require.True(t, ok)
	pointInNovel := novel.CFI(sentence.Start)
	cbzPath := testgen.GenerateCBZ(t, fileBook.Filepath, "comic.cbz", testgen.CBZOptions{Title: "Comic"})
	cbzFile := &models.File{LibraryID: f.lib.ID, BookID: fileBook.ID, FileType: models.FileTypeCBZ, FileRole: models.FileRoleMain, Filepath: cbzPath, FilesizeBytes: 1}
	f.insert(cbzFile)
	countedPages := 5
	countedCBZPath := testgen.GenerateCBZ(t, fileBook.Filepath, "counted.cbz", testgen.CBZOptions{Title: "Counted"})
	countedCBZFile := &models.File{LibraryID: f.lib.ID, BookID: fileBook.ID, FileType: models.FileTypeCBZ, FileRole: models.FileRoleMain, Filepath: countedCBZPath, FilesizeBytes: 1, PageCount: &countedPages}
	f.insert(countedCBZFile)
	mp3File := &models.File{LibraryID: f.lib.ID, BookID: fileBook.ID, FileType: models.FileTypeMP3, FileRole: models.FileRoleMain, Filepath: testgen.WriteFile(t, fileBook.Filepath, "interview.mp3", []byte("mp3")), FilesizeBytes: 3}
	f.insert(mp3File)
	supplementFile := &models.File{LibraryID: f.lib.ID, BookID: fileBook.ID, FileType: models.FileTypeEPUB, FileRole: models.FileRoleSupplement, Filepath: testgen.WriteFile(t, fileBook.Filepath, "extras.epub", emptyEPUB.Bytes()), FilesizeBytes: 1}
	f.insert(supplementFile)
	// Audiobook Files of two Tracks, in a Book of their own: one whole, one
	// whose second Track is gone from disk, and another whose Tracks aren't
	// the first's.
	trackBook := &models.Book{
		LibraryID: f.lib.ID, Title: "Track Files", TitleSource: models.DataSourceManual,
		SortTitle: "Track Files", SortTitleSource: models.DataSourceFilepath,
		AuthorSource: models.DataSourceFilepath, Filepath: t.TempDir(),
	}
	f.insert(trackBook)
	insertTrackFile := func(names ...string) (*models.File, []*models.FileTrack) {
		file := &models.File{LibraryID: f.lib.ID, BookID: trackBook.ID, FileType: models.FileTypeMP3, FileRole: models.FileRoleMain, Filepath: filepath.Join(trackBook.Filepath, names[0]), FilesizeBytes: int64(3 * len(names))}
		f.insert(file)
		tracks := make([]*models.FileTrack, len(names))
		for i, name := range names {
			path := testgen.WriteFile(t, trackBook.Filepath, name, []byte("mp3"))
			tracks[i] = &models.FileTrack{LibraryID: f.lib.ID, FileID: file.ID, SortOrder: i + 1, Filepath: path, FilesizeBytes: 3, DurationSeconds: 1}
			f.insert(tracks[i])
		}
		return file, tracks
	}
	multiTrackFile, multiTracks := insertTrackFile("01.mp3", "02.mp3")
	gappedFile, gappedTracks := insertTrackFile("gap 01.mp3", "gap 02.mp3")
	require.NoError(t, os.Remove(gappedTracks[1].Filepath))
	_, otherTracks := insertTrackFile("other 01.mp3", "other 02.mp3")
	var kindle struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal([]byte(f.request(http.MethodPost, "/api/user/devices", `{"name":"Kindle","device_type":"kindle"}`, http.StatusCreated)), &kindle))
	appDevice, err := devices.NewService(f.db).SignInApp(f.ctx, f.admin.ID, devices.AppDeviceOptions{Name: "iPhone", InstallationID: "i", AppVersion: "1.0.0"})
	require.NoError(t, err)
	// The headers the Shisho app sends on every /mobile request.
	appHeaders := map[string]string{
		echo.HeaderAuthorization:    "Bearer " + appDevice.Credential,
		shishoapp.HeaderAppProtocol: strconv.Itoa(shishoapp.Protocol),
	}
	// The headers of an app of the first protocol, which can't open a File of
	// several Tracks.
	firstProtocolHeaders := map[string]string{
		echo.HeaderAuthorization:    "Bearer " + appDevice.Credential,
		shishoapp.HeaderAppProtocol: "1",
	}
	var koreader struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal([]byte(f.request(http.MethodPost, "/api/user/devices", `{"name":"KOReader","device_type":"koreader"}`, http.StatusCreated)), &koreader))
	var underway struct {
		ReadThroughs []struct {
			ID int `json:"id"`
		} `json:"read_throughs"`
	}
	require.NoError(t, json.Unmarshal([]byte(f.request(http.MethodPost, fmt.Sprintf("/api/reading/books/%d/start", seeded.bookID), `{"today":"2026-03-01"}`, http.StatusOK)), &underway))
	require.Len(t, underway.ReadThroughs, 1)
	var finished struct {
		ReadThroughs []struct {
			ID int `json:"id"`
		} `json:"read_throughs"`
	}
	require.NoError(t, json.Unmarshal([]byte(f.request(http.MethodPost, fmt.Sprintf("/api/reading/books/%d/finish", fileBook.ID), `{"today":"2026-03-01"}`, http.StatusOK)), &finished))
	require.Len(t, finished.ReadThroughs, 1)
	f.request(http.MethodPost, fmt.Sprintf("/api/reading/books/%d/reference", fileBook.ID), `{"read_through_id":null}`, http.StatusOK)
	f.request(http.MethodPost, "/api/lists", `{"name":"Favorites"}`, http.StatusCreated)
	var classics struct {
		ID int `json:"id"`
	}
	require.NoError(t, json.Unmarshal([]byte(f.request(http.MethodPost, "/api/lists", `{"name":"Classics"}`, http.StatusCreated)), &classics))

	noHistoryBody, noHistoryHeader := importUpload(t, "Audible.zip", zipOf(t, map[string]string{"Your Audible Billing/Purchase History.csv": "Order ID,Total\nD01,12.99\n"}))
	tooLargeBody, tooLargeHeader := importUpload(t, "Audible.zip", oversizedHistoryZip(t))
	var manyStretches strings.Builder
	manyStretches.WriteString(audibleHistoryHeader + "\n")
	// One more stretch than Shisho imports from one export.
	for i := range 100_001 {
		fmt.Fprintf(&manyStretches, "B0CONTRACT,3.93.2,Yes,FullTitle,36000000,0,Download,2026-03-01,%d,1000,Offline,UTC,1.00,Many,2026-03-01,%d,Audible\n", i+1000, i)
	}
	tooManyBody, tooManyHeader := importUpload(t, "Listening History.csv", []byte(manyStretches.String()))
	// An Upload with one file still to arrive.
	var upload struct {
		ID       int `json:"id"`
		Revision int `json:"revision"`
		Files    []struct {
			ID int `json:"id"`
		} `json:"files"`
	}
	require.NoError(t, json.Unmarshal([]byte(f.request(http.MethodPost, "/api/uploads", `{"files":[{"name":"Dune.epub","size":10},{"name":"Old.lit","size":10}]}`, http.StatusCreated)), &upload))
	uploadAt := fmt.Sprintf(`{"upload_id":%d,"revision":%d}`, upload.ID, upload.Revision)
	// The LIT file as it is once it has arrived: one Shisho can't open.
	_, err = f.db.NewUpdate().Model((*models.UploadFile)(nil)).
		Set("status = ?", models.UploadFileStatusProblem).
		Set("problem = ?", models.UploadFileProblemUnsupported).
		Where("id = ?", upload.Files[1].ID).
		Exec(f.ctx)
	require.NoError(t, err)
	// A Book of the Upload that Shisho asks about.
	asked := &models.UploadBook{UploadID: upload.ID, Title: "Dune", Authors: models.StringList{}, Status: models.UploadBookStatusReview, MatchBookID: &seeded.bookID, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	_, err = f.db.NewInsert().Model(asked).Exec(f.ctx)
	require.NoError(t, err)

	const tooLongPassword = "Password must be at most 72 bytes. Accented letters and emoji take more than one byte each."
	tests := []struct {
		name   string
		method string
		path   string
		body   string
		// header, when set, is sent with the request.
		header map[string]string
		status int
		code   string
		// message, when set, is the expected error message.
		message string
	}{
		{
			name:   "Shisho app sync for an account made on another server instance",
			method: http.MethodGet, path: "/mobile/changes?cursor=0",
			header: map[string]string{shishoapp.HeaderInstance: "another-instance"},
			status: http.StatusConflict, code: "server_replaced",
		},
		{
			name:   "Shisho app sign-in with a new password when none is due",
			method: http.MethodPost, path: "/mobile/sign-in",
			body:   `{"username":"appreader","password":"app-reader-password","new_password":"a-new-password","installation_id":"i","device_name":"iPhone","app_version":"1.0.0"}`,
			header: map[string]string{shishoapp.HeaderAppProtocol: strconv.Itoa(shishoapp.Protocol)},
			status: http.StatusUnprocessableEntity, code: "invalid_state",
		},
		{
			name:   "Shisho app sign-in replacing a temporary password with one over the 72 bytes bcrypt uses",
			method: http.MethodPost, path: "/mobile/sign-in",
			body: fmt.Sprintf(`{"username":"appresetter","password":"app-reset-temporary","new_password":%q,"installation_id":"i","device_name":"iPhone","app_version":"1.0.0"}`,
				strings.Repeat("é", 37)),
			header: map[string]string{shishoapp.HeaderAppProtocol: strconv.Itoa(shishoapp.Protocol)},
			status: http.StatusUnprocessableEntity, code: "validation_error", message: tooLongPassword,
		},
		{
			name:   "detecting file types in no folders",
			method: http.MethodPost, path: "/api/filesystem/detect",
			body:   `{"paths":[]}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "pausing a book nobody is reading",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/books/%d/pause", fileBook.ID),
			status: http.StatusUnprocessableEntity, code: "invalid_state", message: "This book isn't being read.",
		},
		{
			name:   "linking a Read-through underway to a Reference book with no choice",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/read-throughs/%d/book", underway.ReadThroughs[0].ID),
			body:   fmt.Sprintf(`{"book_id":%d,"today":"2026-03-02"}`, fileBook.ID),
			status: http.StatusUnprocessableEntity, code: "invalid_state",
			message: "This book is Reference. Choose what to do with the Read-through underway.",
		},
		{
			name:   "linking a Read-through to the book it's on",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/read-throughs/%d/book", finished.ReadThroughs[0].ID),
			body:   fmt.Sprintf(`{"book_id":%d,"today":"2026-03-02"}`, fileBook.ID),
			status: http.StatusUnprocessableEntity, code: "invalid_state", message: "This Read-through is already on that book.",
		},
		{
			name:   "rejecting a suggestion for a Read-through on a book",
			method: http.MethodDelete, path: fmt.Sprintf("/api/reading/read-throughs/%d/suggestions/%d", finished.ReadThroughs[0].ID, fileBook.ID),
			status: http.StatusUnprocessableEntity, code: "invalid_state",
			message: "This Read-through is on a book, so nothing is suggested for it.",
		},
		{
			name:   "starting a book already being read",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/books/%d/start", seeded.bookID),
			body:   `{"today":"2026-03-02"}`,
			status: http.StatusUnprocessableEntity, code: "invalid_state", message: "This book is already being read.",
		},
		{
			name:   "adding a book being read to To Read",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/books/%d/to-read", seeded.bookID),
			status: http.StatusUnprocessableEntity, code: "invalid_state", message: "This book is already being read.",
		},
		{
			name:   "bookmarking an ebook",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/files/%d/bookmarks", emptyEPUBFile.ID),
			body:   `{"seconds":83}`,
			status: http.StatusUnprocessableEntity, code: "invalid_state", message: "Only audiobooks have bookmarks.",
		},
		{
			name:   "highlighting a comic",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/files/%d/annotations", countedCBZFile.ID),
			body:   `{"kind":"highlight","color":"yellow","page":1}`,
			status: http.StatusUnprocessableEntity, code: "invalid_state", message: "This File's readers offer only Bookmarks.",
		},
		{
			name:   "highlighting no text",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/files/%d/annotations", novelFile.ID),
			body:   fmt.Sprintf(`{"kind":"highlight","color":"yellow","cfi":%q}`, pointInNovel),
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "A Highlight needs some text to mark.",
		},
		{
			name:   "bookmarking a page past a comic's last page",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/files/%d/annotations", countedCBZFile.ID),
			body:   `{"kind":"bookmark","page":99}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "That place isn't in this File.",
		},
		{
			name:   "editing an annotation that doesn't exist",
			method: http.MethodPatch, path: "/api/reading/annotations/999999",
			body:   `{"note":"x"}`,
			status: http.StatusNotFound, code: "not_found", message: "Annotation not found.",
		},
		{
			name:   "reading the table of contents page of an ebook",
			method: http.MethodPost, path: fmt.Sprintf("/api/books/files/%d/chapters/from-toc-pages", emptyEPUBFile.ID),
			body:   `{"pages":[{"page":0,"lines":[]}]}`,
			status: http.StatusUnprocessableEntity, code: "invalid_state", message: "Only CBZ and PDF files have table of contents pages.",
		},
		{
			name:   "reading the table of contents page of a CBZ whose pages aren't counted",
			method: http.MethodPost, path: fmt.Sprintf("/api/books/files/%d/chapters/from-toc-pages", cbzFile.ID),
			body:   `{"pages":[{"page":0,"lines":[]}]}`,
			status: http.StatusUnprocessableEntity, code: "invalid_state", message: "This file's pages haven't been counted.",
		},
		{
			name:   "reading a table of contents page past a CBZ's last page",
			method: http.MethodPost, path: fmt.Sprintf("/api/books/files/%d/chapters/from-toc-pages", countedCBZFile.ID),
			body:   `{"pages":[{"page":5,"lines":[]}]}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "A table of contents page is past the file's last page.",
		},
		{
			name:   "reading table of contents pages that aren't consecutive",
			method: http.MethodPost, path: fmt.Sprintf("/api/books/files/%d/chapters/from-toc-pages", countedCBZFile.ID),
			body:   `{"pages":[{"page":1,"lines":[]},{"page":3,"lines":[]}]}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "Table of contents pages must be consecutive and in the file's order.",
		},
		{
			name:   "trying again a skipped file that doesn't exist",
			method: http.MethodPost, path: fmt.Sprintf("/api/libraries/%d/skipped-files/999999/retry", f.lib.ID),
			status: http.StatusNotFound, code: "not_found", message: "Skipped file not found.",
		},
		{
			name:   "dismissing the notice about files of a type that isn't an extension",
			method: http.MethodPost, path: fmt.Sprintf("/api/libraries/%d/unopened-files/c-b-r/dismiss", f.lib.ID),
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "extension must be a file extension without its dot",
		},
		{
			name:   "dismissing the notice about files in a library that doesn't exist",
			method: http.MethodPost, path: "/api/libraries/999999/unopened-files/cbr/dismiss",
			status: http.StatusNotFound, code: "not_found", message: "Library not found.",
		},
		{
			name:   "editing a bookmark that doesn't exist",
			method: http.MethodPatch, path: "/api/reading/bookmarks/999999",
			body:   `{"note":"x"}`,
			status: http.StatusNotFound, code: "not_found", message: "Bookmark not found.",
		},
		{
			name:   "position update with no position",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/files/%d/position", emptyEPUBFile.ID),
			body:   `{"percentage":0.5}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "A position is required.",
		},
		{
			name:   "reading session that ends before it starts",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/files/%d/position", emptyEPUBFile.ID),
			body:   `{"cfi":"epubcfi(/6/4!/4/2)","percentage":0.5,"session":{"started_at":"2026-03-01T12:00:00Z","ended_at":"2026-03-01T11:00:00Z","start_percentage":0.4,"end_percentage":0.5}}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "A reading session can't end before it starts.",
		},
		{
			name:   "reading session longer than a day",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/files/%d/position", emptyEPUBFile.ID),
			body:   `{"session":{"started_at":"2026-03-01T00:00:00Z","ended_at":"2026-03-03T00:00:00Z","start_percentage":0.4,"end_percentage":0.5}}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "A reading session must be in the past and last at most a day.",
		},
		{
			name:   "reading session that counts negative time",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/files/%d/position", emptyEPUBFile.ID),
			body:   `{"session":{"started_at":"2026-03-01T11:00:00Z","ended_at":"2026-03-01T12:00:00Z","start_percentage":0.4,"end_percentage":0.5,"duration":-1}}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: `"duration" must be greater than or equal to 0`,
		},
		{
			name:   "position update in two forms",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/files/%d/position", emptyEPUBFile.ID),
			body:   `{"cfi":"epubcfi(/6/4!/4/2)","page":3,"percentage":0.5}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "A position has one form.",
		},
		{
			name:   "Reading Stats for a year that can't exist",
			method: http.MethodGet, path: "/api/reading/stats?year=0",
			status: http.StatusUnprocessableEntity, code: "validation_error", message: `"year" must be greater than or equal to 1`,
		},
		{
			name:   "Reading History for a year that can't exist",
			method: http.MethodGet, path: "/api/reading/history?year=10000",
			status: http.StatusUnprocessableEntity, code: "validation_error", message: `"year" must be less than or equal to 9999`,
		},
		{
			name:   "a page of finished Read-throughs too large",
			method: http.MethodGet, path: "/api/reading/stats/finished?limit=101",
			status: http.StatusUnprocessableEntity, code: "validation_error", message: `"limit" must be less than or equal to 100`,
		},
		{
			name:   "a Reading Stats calendar month that can't exist",
			method: http.MethodGet, path: "/api/reading/stats/calendar?year=2026&month=13",
			status: http.StatusUnprocessableEntity, code: "validation_error", message: `"month" must be less than or equal to 12`,
		},
		{
			name:   "a Reading Stats day that isn't on the calendar",
			method: http.MethodGet, path: "/api/reading/stats/day?day=2026-02-30",
			status: http.StatusUnprocessableEntity, code: "validation_error", message: `"day" should be a calendar day as YYYY-MM-DD`,
		},
		{
			name:   "a Shisho app calendar month that can't exist",
			method: http.MethodGet, path: "/mobile/stats/calendar?year=2026&month=13",
			header: appHeaders,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: `"month" must be less than or equal to 12`,
		},
		{
			name:   "a Shisho app calendar day that isn't on the calendar",
			method: http.MethodGet, path: "/mobile/stats/day?day=2026-02-30",
			header: appHeaders,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: `"day" should be a calendar day as YYYY-MM-DD`,
		},
		{
			name:   "position update with no percentage",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/files/%d/position", emptyEPUBFile.ID),
			body:   `{"cfi":"epubcfi(/6/4!/4/2)"}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "A position needs its percentage.",
		},
		{
			name:   "time zone that does not exist",
			method: http.MethodPut, path: "/api/settings/user",
			body:   `{"time_zone":"Mars/Olympus_Mons"}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "position of a file that does not exist",
			method: http.MethodGet, path: "/api/reading/files/999999/position",
			status: http.StatusNotFound, code: "not_found", message: "File not found.",
		},
		{
			name:   "text lengths of a file that does not exist",
			method: http.MethodGet, path: "/api/reading/files/999999/text-lengths",
			status: http.StatusNotFound, code: "not_found", message: "File not found.",
		},
		{
			name:   "clearing the position of a file that does not exist",
			method: http.MethodDelete, path: "/api/reading/files/999999/position",
			status: http.StatusNotFound, code: "not_found", message: "File not found.",
		},
		{
			name:   "undoing a finish no position update made",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/read-throughs/%d/undo-finish", underway.ReadThroughs[0].ID),
			status: http.StatusUnprocessableEntity, code: "invalid_state", message: "This finish can't be undone.",
		},
		{
			name:   "marking Reference a book that already is",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/books/%d/reference", fileBook.ID),
			body:   `{"read_through_id":null}`,
			status: http.StatusUnprocessableEntity, code: "invalid_state", message: "This book is already Reference.",
		},
		{
			name:   "marking Reference without confirming the Read-through underway",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/books/%d/reference", seeded.bookID),
			body:   `{"read_through_id":null}`,
			status: http.StatusUnprocessableEntity, code: "invalid_state", message: "This book was started or finished since you looked. Check its status and try again.",
		},
		{
			name:   "removing Reference from a book that isn't",
			method: http.MethodDelete, path: fmt.Sprintf("/api/reading/books/%d/reference", seeded.bookID),
			status: http.StatusUnprocessableEntity, code: "invalid_state", message: "This book isn't Reference.",
		},
		{
			name:   "undoing a finish of a book marked Reference since",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/read-throughs/%d/undo-finish", finished.ReadThroughs[0].ID),
			status: http.StatusUnprocessableEntity, code: "invalid_state", message: "This finish can't be undone because the book is Reference now.",
		},
		{
			name:   "ending a Read-through that already ended",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/read-throughs/%d/abandon", finished.ReadThroughs[0].ID),
			body:   `{"today":"2026-03-02"}`,
			status: http.StatusUnprocessableEntity, code: "invalid_state", message: "This Read-through has already ended.",
		},
		{
			name:   "list named like one the user already has",
			method: http.MethodPost, path: "/api/lists",
			body:   `{"name":"favorites"}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "You already have a list with this name.",
		},
		{
			name:   "list renamed to one the user already has",
			method: http.MethodPatch, path: fmt.Sprintf("/api/lists/%d", classics.ID),
			body:   `{"name":"Favorites"}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "You already have a list with this name.",
		},
		{
			name:   "list template the user already made",
			method: http.MethodPost, path: "/api/lists/templates/favorites",
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "You already have a list with this name.",
		},
		{
			name:   "list template that no longer exists",
			method: http.MethodPost, path: "/api/lists/templates/tbr",
			status: http.StatusNotFound, code: "not_found", message: "Template not found.",
		},
		{
			name:   "end date on a Read-through still underway",
			method: http.MethodPatch, path: fmt.Sprintf("/api/reading/read-throughs/%d", underway.ReadThroughs[0].ID),
			body:   `{"begin_day":"2026-03-01","end_day":"2026-03-05"}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "A Read-through still underway can't have an end date.",
		},
		{
			name:   "reading day in the future",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/books/%d/finish", fileBook.ID),
			body:   `{"today":"2999-01-01"}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: `"2999-01-01" is in the future.`,
		},
		{
			name:   "reading day that isn't a calendar day",
			method: http.MethodPost, path: fmt.Sprintf("/api/reading/books/%d/finish", fileBook.ID),
			body:   `{"today":"2026-02-30"}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "rating off the quarter-star scale",
			method: http.MethodPut, path: fmt.Sprintf("/api/reading/books/%d/rating", fileBook.ID),
			body:   `{"rating":3.3}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "A rating is in quarter stars from 0.25 to 5.",
		},
		{
			name:   "book listing with an unknown reading status",
			method: http.MethodGet, path: "/api/books?reading_status=finished",
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "sidecar impact of an unknown kind",
			method: http.MethodGet, path: "/api/books/sidecar-impact?kind=shelf&id=1",
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "sidecar impact of a missing genre",
			method: http.MethodGet, path: "/api/books/sidecar-impact?kind=genre&id=999999",
			status: http.StatusNotFound, code: "not_found",
		},
		{
			name:   "book listing with a rating range upside down",
			method: http.MethodGet, path: "/api/books?rating_min=4&rating_max=3",
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "The minimum rating is above the maximum.",
		},
		{
			name:   "list books with a rating outside the scale",
			method: http.MethodGet, path: "/api/lists/999999/books?rating_min=0",
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "page flow that isn't paginated or scrolled",
			method: http.MethodPut, path: fmt.Sprintf("/api/reading/books/%d/page-flow", fileBook.ID),
			body:   `{"page_flow":"sideways"}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "reading record of a book that does not exist",
			method: http.MethodGet, path: "/api/reading/books/999999",
			status: http.StatusNotFound, code: "not_found", message: "Book not found.",
		},
		{
			name:   "marking read in bulk a book that does not exist",
			method: http.MethodPost, path: "/api/reading/books/bulk/finish",
			body:   fmt.Sprintf(`{"book_ids":[%d,999999],"today":"2026-03-02"}`, fileBook.ID),
			status: http.StatusNotFound, code: "not_found", message: "Book not found.",
		},
		{
			name:   "marking not started in bulk a book that does not exist",
			method: http.MethodPost, path: "/api/reading/books/bulk/not-started",
			body:   `{"book_ids":[999999]}`,
			status: http.StatusNotFound, code: "not_found", message: "Book not found.",
		},
		{
			name:   "sessions on no Read-through of a book that does not exist",
			method: http.MethodGet, path: "/api/reading/books/999999/other-sessions",
			status: http.StatusNotFound, code: "not_found", message: "Book not found.",
		},
		{
			name:   "read-through that does not exist",
			method: http.MethodDelete, path: "/api/reading/read-throughs/999999",
			status: http.StatusNotFound, code: "not_found", message: "Read-through not found.",
		},
		{
			name:   "sessions of a read-through that does not exist",
			method: http.MethodGet, path: "/api/reading/read-throughs/999999/sessions",
			status: http.StatusNotFound, code: "not_found", message: "Read-through not found.",
		},
		{
			name:   "sessions of an import row when there is no draft",
			method: http.MethodGet, path: "/api/reading/imports/draft/rows/999999/sessions",
			status: http.StatusNotFound, code: "not_found", message: "Import not found.",
		},
		{
			name:   "uploading an import that isn't a multipart file",
			method: http.MethodPost, path: "/api/reading/imports",
			body:   `{"today":"2026-03-02"}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "Choose a Goodreads, StoryGraph, or Audible export to upload.",
		},
		{
			name:   "uploading an Audible zip with no listening history",
			method: http.MethodPost, path: "/api/reading/imports",
			header: noHistoryHeader, body: noHistoryBody,
			status: http.StatusUnprocessableEntity, code: "validation_error",
			message: "This zip has no Audible listening history. Upload the Audible.zip Amazon sent you as it came, or the Listening History.csv inside it.",
		},
		{
			name:   "uploading an Audible zip whose listening history unpacks too large",
			method: http.MethodPost, path: "/api/reading/imports",
			header: tooLargeHeader, body: tooLargeBody,
			status: http.StatusUnprocessableEntity, code: "validation_error",
			message: "A file in this zip is too large to import. Upload the Audible.zip Amazon sent you as it came.",
		},
		{
			name:   "uploading an Audible listening history with too many stretches",
			method: http.MethodPost, path: "/api/reading/imports",
			header: tooManyHeader, body: tooManyBody,
			status: http.StatusUnprocessableEntity, code: "validation_error",
			message: "This listening history logs more than 100000 stretches of listening, more than Shisho imports at once.",
		},
		{
			name:   "applying an import draft when there is none",
			method: http.MethodPost, path: "/api/reading/imports/draft/apply",
			body:   `{"id":1,"today":"2026-03-02"}`,
			status: http.StatusNotFound, code: "not_found", message: "Import not found.",
		},
		{
			name:   "discarding an import draft when there is none",
			method: http.MethodDelete, path: "/api/reading/imports/draft",
			status: http.StatusNotFound, code: "not_found", message: "Import not found.",
		},
		{
			name:   "an import row with no draft",
			method: http.MethodPatch, path: "/api/reading/imports/draft/rows/999999",
			body:   `{"confirmed":true,"today":"2026-03-02"}`,
			status: http.StatusNotFound, code: "not_found", message: "Import not found.",
		},
		{
			name:   "a bulk import change with no draft",
			method: http.MethodPost, path: "/api/reading/imports/draft/rows/bulk",
			body:   `{"id":1,"skip":true,"today":"2026-03-02"}`,
			status: http.StatusNotFound, code: "not_found", message: "Import not found.",
		},
		{
			name:   "an import shelf with no draft",
			method: http.MethodPatch, path: "/api/reading/imports/draft/shelves",
			body:   `{"id":1,"name":"favorites","included":false,"today":"2026-03-02"}`,
			status: http.StatusNotFound, code: "not_found", message: "Import not found.",
		},
		{
			name:   "reading session that does not exist",
			method: http.MethodDelete, path: "/api/reading/sessions/999999",
			status: http.StatusNotFound, code: "not_found", message: "Reading Session not found.",
		},
		{
			name:   "device with an unknown type",
			method: http.MethodPost, path: "/api/user/devices",
			body:   `{"name":"Tablet","device_type":"tablet"}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "device that does not exist",
			method: http.MethodPatch, path: "/api/user/devices/missing",
			body:   `{"name":"Renamed"}`,
			status: http.StatusNotFound, code: "not_found", message: "Device not found.",
		},
		{
			name:   "Shisho app device's type",
			method: http.MethodPatch, path: "/api/user/devices/" + appDevice.ID,
			body:   `{"device_type":"kobo"}`,
			status: http.StatusUnprocessableEntity, code: "invalid_state",
		},
		{
			name:   "Shisho app device's credential",
			method: http.MethodPost, path: "/api/user/devices/" + appDevice.ID + "/credential",
			status: http.StatusUnprocessableEntity, code: "invalid_state",
		},
		{
			name:   "device rules delivering a File Type its type can't receive",
			method: http.MethodPatch, path: "/api/user/devices/" + kindle.ID,
			body:   `{"delivery_rules":{"mode":"custom","rules":[{"source_file_type":"epub","delivered_file_type":"epub"}]}}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "A Kindle Device can't receive EPUB.",
		},
		{
			name:   "delivery preview of rules delivering a File Type its type can't receive",
			method: http.MethodGet, path: "/api/user/devices/" + kindle.ID + "/delivery-preview?mode=custom&rules=epub:epub",
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "A Kindle Device can't receive EPUB.",
		},
		{
			name:   "KOReader plugin download for a Device that isn't KOReader",
			method: http.MethodPost, path: "/api/user/devices/" + kindle.ID + "/koreader-plugin",
			status: http.StatusUnprocessableEntity, code: "invalid_state", message: "Only a KOReader Device can use the KOReader plugin.",
		},
		{
			name:   "KOReader plugin download for a device that does not exist",
			method: http.MethodPost, path: "/api/user/devices/missing/koreader-plugin",
			status: http.StatusNotFound, code: "not_found", message: "Device not found.",
		},
		{
			name:   "unrecognized books of a Device that isn't KOReader",
			method: http.MethodGet, path: "/api/user/devices/" + kindle.ID + "/koreader-unrecognized",
			status: http.StatusUnprocessableEntity, code: "invalid_state", message: "Only a KOReader Device can use the KOReader plugin.",
		},
		{
			name:   "unrecognized books of a device that does not exist",
			method: http.MethodGet, path: "/api/user/devices/missing/koreader-unrecognized",
			status: http.StatusNotFound, code: "not_found", message: "Device not found.",
		},
		{
			name:   "link of an unrecognized book the Device doesn't hold",
			method: http.MethodPost, path: "/api/user/devices/" + koreader.ID + "/koreader-unrecognized/0ddc0b7a11c0b7a11c0b7a11c0b7a11c/link",
			body:   `{"file_id":1}`,
			status: http.StatusNotFound, code: "not_found", message: "Unrecognized book not found.",
		},
		{
			name:   "link of an unrecognized book with no File",
			method: http.MethodPost, path: "/api/user/devices/" + koreader.ID + "/koreader-unrecognized/0ddc0b7a11c0b7a11c0b7a11c0b7a11c/link",
			body:   `{}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "dismissal of every unrecognized book of a device that does not exist",
			method: http.MethodPost, path: "/api/user/devices/missing/koreader-unrecognized/dismiss-all",
			status: http.StatusNotFound, code: "not_found", message: "Device not found.",
		},
		{
			name:   "unlink of a book that isn't linked",
			method: http.MethodPost, path: "/api/user/devices/" + koreader.ID + "/koreader-unrecognized/0ddc0b7a11c0b7a11c0b7a11c0b7a11c/unlink",
			status: http.StatusNotFound, code: "not_found", message: "Linked book not found.",
		},
		{
			name:   "dismissal of an unrecognized book the Device doesn't hold",
			method: http.MethodPost, path: "/api/user/devices/" + koreader.ID + "/koreader-unrecognized/0ddc0b7a11c0b7a11c0b7a11c0b7a11c/dismiss",
			status: http.StatusNotFound, code: "not_found", message: "Unrecognized book not found.",
		},
		{
			name:   "restore of an unrecognized book that isn't dismissed",
			method: http.MethodPost, path: "/api/user/devices/" + koreader.ID + "/koreader-unrecognized/0ddc0b7a11c0b7a11c0b7a11c0b7a11c/restore",
			status: http.StatusNotFound, code: "not_found", message: "Unrecognized book not found.",
		},
		{
			name:   "deleting the reading history of an unrecognized book the Device doesn't hold",
			method: http.MethodPost, path: "/api/user/devices/" + koreader.ID + "/koreader-unrecognized/0ddc0b7a11c0b7a11c0b7a11c0b7a11c/delete-reading",
			status: http.StatusNotFound, code: "not_found", message: "Unrecognized book not found.",
		},
		{
			name:   "search for a File to link with no query",
			method: http.MethodGet, path: "/api/user/devices/" + koreader.ID + "/koreader-unrecognized/candidates",
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "delivery preview of a device that does not exist",
			method: http.MethodGet, path: "/api/user/devices/missing/delivery-preview",
			status: http.StatusNotFound, code: "not_found", message: "Device not found.",
		},
		{
			name:   "device revoke for a device that does not exist",
			method: http.MethodDelete, path: "/api/devices/missing",
			status: http.StatusNotFound, code: "not_found", message: "Device not found.",
		},
		{
			name:   "empty Delivery Rules",
			method: http.MethodPut, path: "/api/user/delivery-rules",
			body:   `{"rules":[]}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
			message: "Delivery Rules need at least one rule.",
		},
		{
			name:   "a Delivery Rule to a File Type no Conversion reaches",
			method: http.MethodPut, path: "/api/user/delivery-rules",
			body:   `{"rules":[{"source_file_type":"pdf","delivered_file_type":"epub"}]}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "cache settings with a negative limit",
			method: http.MethodPut, path: "/api/settings/cache",
			body:   `{"cover_thumbnails":{"max_size_gb":-1,"unlimited":false}}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "cover thumbnail with an unsupported size",
			method: http.MethodGet, path: fmt.Sprintf("/api/books/%d/cover?size=300", seeded.bookID),
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "cover thumbnail with an unsupported aspect",
			method: http.MethodGet, path: fmt.Sprintf("/api/books/files/%d/cover?size=256&aspect=wide", seeded.fileID),
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "book update with an invalid series range",
			method: http.MethodPost, path: fmt.Sprintf("/api/books/%d", seeded.bookID),
			body:   `{"series":[{"name":"Saga","number":3,"number_end":2}]}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "file update with an invalid language tag",
			method: http.MethodPost, path: fmt.Sprintf("/api/books/files/%d", seeded.fileID),
			body:   `{"language":"!!not a language!!"}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "file update with a Reading Direction for an EPUB",
			method: http.MethodPost, path: fmt.Sprintf("/api/books/files/%d", seeded.fileID),
			body:   `{"reading_direction":"rtl"}`,
			status: http.StatusUnprocessableEntity, code: "invalid_state",
			message: "Only CBZ and PDF files have a Reading Direction.",
		},
		{
			name:   "review criteria with a field the section does not allow",
			method: http.MethodPut, path: "/api/settings/review-criteria",
			body:   `{"book_fields":["narrators"],"audio_fields":[]}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "bulk download with no file IDs",
			method: http.MethodPost, path: "/api/jobs",
			body:   `{"type":"bulk_download","data":{"file_ids":[]}}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "bulk download with file IDs of the wrong type",
			method: http.MethodPost, path: "/api/jobs",
			body:   `{"type":"bulk_download","data":{"file_ids":"one"}}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "scan naming a plugin without Scan for new metadata",
			method: http.MethodPost, path: "/api/jobs",
			body:   `{"type":"scan","data":{"plugin_scope":"shisho","plugin_id":"goodreads"}}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
			message: "A plugin can be named only with Scan for new metadata.",
		},
		{
			name:   "scan naming only a plugin's id",
			method: http.MethodPost, path: "/api/jobs",
			body:   `{"type":"scan","data":{"scan_for_new_metadata":true,"plugin_id":"goodreads"}}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
			message: "Name a plugin by both its scope and its id.",
		},
		{
			name:   "scan data that isn't valid",
			method: http.MethodPost, path: "/api/jobs",
			body:   `{"type":"scan","data":{"scan_for_new_metadata":"yes"}}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
			message: "The scan data isn't valid.",
		},
		{
			name:   "scan of a library that does not exist",
			method: http.MethodPost, path: "/api/jobs",
			body:   `{"type":"scan","library_id":999999,"data":{}}`,
			status: http.StatusNotFound, code: "not_found", message: "Library not found.",
		},
		{
			name:   "tags list with a sort field it does not offer",
			method: http.MethodGet, path: "/api/tags?sort=title:asc",
			status: http.StatusUnprocessableEntity, code: "validation_error", message: `Unknown sort field "title".`,
		},
		{
			name:   "tags list with both namespace filters",
			method: http.MethodGet, path: "/api/tags?namespace=Circle&exclude_namespaces=true&library_id=1",
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "Pass namespace or exclude_namespaces, not both.",
		},
		{
			name:   "tags list excluding namespaces without a library",
			method: http.MethodGet, path: "/api/tags?exclude_namespaces=true",
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "Pass library_id with exclude_namespaces.",
		},
		{
			name:   "tag namespace counts for a library that does not exist",
			method: http.MethodGet, path: "/api/tags/namespaces?library_id=999999",
			status: http.StatusNotFound, code: "not_found",
		},
		{
			name:   "library with a folder holding the upload folder",
			method: http.MethodPost, path: "/api/libraries",
			body:   fmt.Sprintf(`{"name":"Overlapping","library_paths":[%q]}`, filepath.Dir(f.cfg.UploadDirectory())),
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "upload change made against an earlier revision",
			method: http.MethodPost, path: "/api/uploads/current/add",
			body:   fmt.Sprintf(`{"upload_id":%d,"revision":%d}`, upload.ID, upload.Revision+1),
			status: http.StatusConflict, code: "conflict",
		},
		{
			name:   "removing a file the upload doesn't have",
			method: http.MethodPost, path: "/api/uploads/current/files/999999/remove",
			body:   uploadAt,
			status: http.StatusNotFound, code: "not_found",
		},
		{
			name:   "putting back a file that's still in the upload",
			method: http.MethodPost, path: fmt.Sprintf("/api/uploads/current/files/%d/restore", upload.Files[0].ID),
			body:   uploadAt,
			status: http.StatusUnprocessableEntity, code: "invalid_state",
		},
		{
			name:   "adding an upload's book to a book that doesn't exist",
			method: http.MethodPost, path: fmt.Sprintf("/api/uploads/current/books/%d/answer", asked.ID),
			body:   fmt.Sprintf(`{"upload_id":%d,"revision":%d,"answer":"existing","match_book_id":%d,"book_id":999999}`, upload.ID, upload.Revision, seeded.bookID),
			status: http.StatusNotFound, code: "not_found",
		},
		{
			name:   "answering about a copy that isn't one",
			method: http.MethodPost, path: fmt.Sprintf("/api/uploads/current/files/%d/copy", upload.Files[0].ID),
			body:   fmt.Sprintf(`{"upload_id":%d,"revision":%d,"answer":"add"}`, upload.ID, upload.Revision),
			status: http.StatusUnprocessableEntity, code: "invalid_state", message: "Shisho isn't asking about this.",
		},
		{
			name:   "moving an upload's file nowhere",
			method: http.MethodPost, path: fmt.Sprintf("/api/uploads/current/files/%d/move", upload.Files[0].ID),
			body:   uploadAt,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "This file can't be moved there.",
		},
		{
			name:   "making a file Shisho can't open a book of its own",
			method: http.MethodPost, path: fmt.Sprintf("/api/uploads/current/files/%d/move", upload.Files[1].ID),
			body:   fmt.Sprintf(`{"upload_id":%d,"revision":%d,"separate":true}`, upload.ID, upload.Revision),
			status: http.StatusUnprocessableEntity, code: "invalid_state", message: "Shisho can't open this file, so it can only be a supplement.",
		},
		{
			name:   "moving an upload's file to a book that doesn't exist",
			method: http.MethodPost, path: fmt.Sprintf("/api/uploads/current/files/%d/move", upload.Files[0].ID),
			body:   fmt.Sprintf(`{"upload_id":%d,"revision":%d,"book_id":999999}`, upload.ID, upload.Revision),
			status: http.StatusNotFound, code: "not_found", message: "Book not found.",
		},
		{
			name:   "splitting an audiobook the upload doesn't have",
			method: http.MethodPost, path: "/api/uploads/current/audiobooks/999999/split",
			body:   uploadAt,
			status: http.StatusNotFound, code: "not_found", message: "Upload audiobook not found.",
		},
		{
			name:   "answering about an audiobook with an answer it doesn't offer",
			method: http.MethodPost, path: "/api/uploads/current/audiobooks/999999/answer",
			body:   fmt.Sprintf(`{"upload_id":%d,"revision":%d,"answer":"maybe","join_file_id":1}`, upload.ID, upload.Revision),
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "choosing a way to fill in metadata that isn't offered",
			method: http.MethodPost, path: "/api/uploads/current/metadata",
			body:   fmt.Sprintf(`{"upload_id":%d,"revision":%d,"metadata":"maybe"}`, upload.ID, upload.Revision),
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "choosing metadata for a book the upload doesn't have",
			method: http.MethodPost, path: "/api/uploads/current/books/999999/metadata",
			body:   fmt.Sprintf(`{"upload_id":%d,"revision":%d,"metadata":"automatic"}`, upload.ID, upload.Revision),
			status: http.StatusNotFound, code: "not_found",
		},
		{
			name:   "choosing the details file of a book the upload doesn't have",
			method: http.MethodPost, path: "/api/uploads/current/books/999999/details-file",
			body:   fmt.Sprintf(`{"upload_id":%d,"revision":%d,"file_id":null}`, upload.ID, upload.Revision),
			status: http.StatusNotFound, code: "not_found",
		},
		{
			name:   "choosing the details file with an id below one",
			method: http.MethodPost, path: "/api/uploads/current/books/999999/details-file",
			body:   fmt.Sprintf(`{"upload_id":%d,"revision":%d,"file_id":0}`, upload.ID, upload.Revision),
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "moving a book's files nowhere",
			method: http.MethodPost, path: fmt.Sprintf("/api/uploads/current/books/%d/move", asked.ID),
			body:   uploadAt,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "This book's files can't be moved there.",
		},
		{
			name:   "moving a book's files to a book that doesn't exist",
			method: http.MethodPost, path: fmt.Sprintf("/api/uploads/current/books/%d/move", asked.ID),
			body:   fmt.Sprintf(`{"upload_id":%d,"revision":%d,"book_id":999999}`, upload.ID, upload.Revision),
			status: http.StatusNotFound, code: "not_found", message: "Book not found.",
		},
		{
			name:   "moving the files of a book the upload doesn't have",
			method: http.MethodPost, path: "/api/uploads/current/books/999999/move",
			body:   fmt.Sprintf(`{"upload_id":%d,"revision":%d,"upload_book_id":%d}`, upload.ID, upload.Revision, asked.ID),
			status: http.StatusNotFound, code: "not_found",
		},
		{
			name:   "choosing metadata for a file the upload doesn't have",
			method: http.MethodPost, path: "/api/uploads/current/files/999999/metadata",
			body:   fmt.Sprintf(`{"upload_id":%d,"revision":%d,"metadata":"automatic"}`, upload.ID, upload.Revision),
			status: http.StatusNotFound, code: "not_found",
		},
		{
			name:   "saving a match for a file the upload's matches don't list",
			method: http.MethodPut, path: "/api/uploads/current/matches/999999",
			body:   fmt.Sprintf(`{"upload_id":%d,"skipped":true}`, upload.ID),
			status: http.StatusNotFound, code: "not_found", message: "Match not found.",
		},
		{
			name:   "adding an upload's books before any arrive",
			method: http.MethodPost, path: "/api/uploads/current/add",
			body:   uploadAt,
			status: http.StatusUnprocessableEntity, code: "invalid_state",
		},
		{
			name:   "previewing an upload's book with no files in yet",
			method: http.MethodGet, path: fmt.Sprintf("/api/uploads/current/books/%d/preview", asked.ID),
			status: http.StatusUnprocessableEntity, code: "invalid_state",
		},
		{
			name:   "an upload file's cover at a size thumbnails don't come in",
			method: http.MethodGet, path: fmt.Sprintf("/api/uploads/current/files/%d/cover?size=7", upload.Files[0].ID),
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "an upload file's cover in an aspect thumbnails don't come in",
			method: http.MethodGet, path: fmt.Sprintf("/api/uploads/current/files/%d/cover?aspect=wide", upload.Files[0].ID),
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "previewing a book the upload doesn't have",
			method: http.MethodGet, path: "/api/uploads/current/books/999999/preview",
			status: http.StatusNotFound, code: "not_found", message: "Upload book not found.",
		},
		{
			name:   "a page of an upload's file still arriving",
			method: http.MethodGet, path: fmt.Sprintf("/api/uploads/current/files/%d/pages/0", upload.Files[0].ID),
			status: http.StatusUnprocessableEntity, code: "invalid_state",
		},
		{
			name:   "a page of an upload's file by something other than a number",
			method: http.MethodGet, path: fmt.Sprintf("/api/uploads/current/files/%d/pages/first", upload.Files[0].ID),
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "Invalid page number",
		},
		{
			name:   "the cover of a file the upload doesn't have",
			method: http.MethodGet, path: "/api/uploads/current/files/999999/cover",
			status: http.StatusNotFound, code: "not_found", message: "Upload file not found.",
		},
		{
			name:   "library update with a tag namespace holding a colon",
			method: http.MethodPost, path: "/api/libraries/1",
			body:   `{"tag_namespaces":["Circle: Foo"]}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: `Tag namespace "Circle: Foo" cannot contain a colon.`,
		},
		{
			name:   "library update with a repeated tag namespace",
			method: http.MethodPost, path: "/api/libraries/1",
			body:   `{"tag_namespaces":["Circle","circle"]}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: `Tag namespace "circle" is listed more than once.`,
		},
		{
			name:   "tag namespace counts without a library",
			method: http.MethodGet, path: "/api/tags/namespaces",
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "genres list with a sort field it does not offer",
			method: http.MethodGet, path: "/api/genres?sort=title:asc",
			status: http.StatusUnprocessableEntity, code: "validation_error", message: `Unknown sort field "title".`,
		},
		{
			name:   "series list with a sort field it does not offer",
			method: http.MethodGet, path: "/api/series?sort=title:asc",
			status: http.StatusUnprocessableEntity, code: "validation_error", message: `Unknown sort field "title".`,
		},
		{
			name:   "people list with a sort field it does not offer",
			method: http.MethodGet, path: "/api/people?sort=title:asc",
			status: http.StatusUnprocessableEntity, code: "validation_error", message: `Unknown sort field "title".`,
		},
		{
			name:   "publishers list with a sort field it does not offer",
			method: http.MethodGet, path: "/api/publishers?sort=title:asc",
			status: http.StatusUnprocessableEntity, code: "validation_error", message: `Unknown sort field "title".`,
		},
		{
			name:   "series books with a sort field books do not offer",
			method: http.MethodGet, path: "/api/series/999999/books?sort=book_count:desc",
			status: http.StatusUnprocessableEntity, code: "validation_error", message: `Unknown sort field "book_count".`,
		},
		{
			name:   "books list with a person id below 1",
			method: http.MethodGet, path: "/api/books?person_id=0",
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "publisher set-child with a child that does not exist",
			method: http.MethodPost, path: fmt.Sprintf("/api/publishers/%d/set-child", parent.ID),
			body:   `{"child_id":999999}`,
			status: http.StatusNotFound, code: "not_found", message: "Child publisher not found.",
		},
		{
			name:   "user settings with a default library that does not exist",
			method: http.MethodPut, path: "/api/settings/user",
			body:   `{"default_library_id":999999}`,
			status: http.StatusNotFound, code: "not_found", message: "Library not found.",
		},
		{
			name:   "publisher update with a parent that does not exist",
			method: http.MethodPatch, path: fmt.Sprintf("/api/publishers/%d", child.ID),
			body:   `{"parent_id":999999}`,
			status: http.StatusNotFound, code: "not_found", message: "Parent publisher not found.",
		},
		{
			name:   "publisher set-child that would form a cycle",
			method: http.MethodPost, path: fmt.Sprintf("/api/publishers/%d/set-child", child.ID),
			body:   fmt.Sprintf(`{"child_id":%d}`, parent.ID),
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "move files to a target book that does not exist",
			method: http.MethodPost, path: fmt.Sprintf("/api/books/%d/move-files", seeded.bookID),
			body:   fmt.Sprintf(`{"file_ids":[%d],"target_book_id":999999}`, seeded.fileID),
			status: http.StatusNotFound, code: "not_found",
		},
		{
			name:   "split of a File that is not an audiobook of several Tracks",
			method: http.MethodPost, path: fmt.Sprintf("/api/books/files/%d/split", seeded.fileID),
			status: http.StatusUnprocessableEntity, code: "invalid_state",
			message: "Only an audiobook File of several Tracks can be split.",
		},
		{
			name:   "reorder of the Tracks of a File that is not an audiobook of several Tracks",
			method: http.MethodPost, path: fmt.Sprintf("/api/books/files/%d/reorder-tracks", seeded.fileID),
			body:   `{"listed_track_ids":[1,2],"track_ids":[2,1]}`,
			status: http.StatusUnprocessableEntity, code: "invalid_state",
			message: "Only the Tracks of an audiobook File of several Tracks can be reordered.",
		},
		{
			name:   "reorder that lists a Track twice",
			method: http.MethodPost, path: fmt.Sprintf("/api/books/files/%d/reorder-tracks", multiTrackFile.ID),
			body:   `{"listed_track_ids":[1,2],"track_ids":[1,1]}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "combine of a File listed twice",
			method: http.MethodPost, path: fmt.Sprintf("/api/books/%d/combine-files", seeded.bookID),
			body:   fmt.Sprintf(`{"file_ids":[%d,%d]}`, seeded.fileID, seeded.fileID),
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "combine of a single File",
			method: http.MethodPost, path: fmt.Sprintf("/api/books/%d/combine-files", seeded.bookID),
			body:   fmt.Sprintf(`{"file_ids":[%d]}`, seeded.fileID),
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "split of a File that does not exist",
			method: http.MethodPost, path: "/api/books/files/999999/split",
			status: http.StatusNotFound, code: "not_found", message: "File not found.",
		},
		{
			name:   "combine of Files of a Book that does not exist",
			method: http.MethodPost, path: "/api/books/999999/combine-files",
			body:   fmt.Sprintf(`{"file_ids":[%d,%d]}`, multiTrackFile.ID, gappedFile.ID),
			status: http.StatusNotFound, code: "not_found", message: "Book not found.",
		},
		{
			name:   "combine of a File of another Book",
			method: http.MethodPost, path: fmt.Sprintf("/api/books/%d/combine-files", trackBook.ID),
			body:   fmt.Sprintf(`{"file_ids":[%d,%d]}`, multiTrackFile.ID, mp3File.ID),
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "File does not belong to this book.",
		},
		{
			name:   "combine of a File that is not an audiobook",
			method: http.MethodPost, path: fmt.Sprintf("/api/books/%d/combine-files", fileBook.ID),
			body:   fmt.Sprintf(`{"file_ids":[%d,%d]}`, mp3File.ID, emptyEPUBFile.ID),
			status: http.StatusUnprocessableEntity, code: "invalid_state", message: "Only audiobook Files can be combined.",
		},
		{
			name:   "streaming a Track of a File that does not exist",
			method: http.MethodGet, path: "/api/books/files/999999/tracks/1/stream",
			status: http.StatusNotFound, code: "not_found", message: "File not found.",
		},
		{
			name:   "streaming a Track of another File",
			method: http.MethodGet, path: fmt.Sprintf("/api/books/files/%d/tracks/%d/stream", multiTrackFile.ID, otherTracks[0].ID),
			status: http.StatusNotFound, code: "not_found", message: "Track not found.",
		},
		{
			name:   "streaming a Track gone from disk",
			method: http.MethodGet, path: fmt.Sprintf("/api/books/files/%d/tracks/%d/stream", gappedFile.ID, gappedTracks[1].ID),
			status: http.StatusNotFound, code: "not_found", message: "One of this audiobook's files is missing from its library folder.",
		},
		{
			name:   "Shisho app download of a Track of a File that does not exist",
			method: http.MethodGet, path: "/mobile/files/999999/tracks/1/download",
			header: appHeaders,
			status: http.StatusNotFound, code: "not_found", message: "File not found.",
		},
		{
			name:   "Shisho app download of a Track of another File",
			method: http.MethodGet, path: fmt.Sprintf("/mobile/files/%d/tracks/%d/download", multiTrackFile.ID, otherTracks[0].ID),
			header: appHeaders,
			status: http.StatusNotFound, code: "not_found", message: "Track not found.",
		},
		{
			name:   "Shisho app stream of a Track of another File",
			method: http.MethodGet, path: fmt.Sprintf("/mobile/files/%d/tracks/%d/stream", multiTrackFile.ID, otherTracks[0].ID),
			header: appHeaders,
			status: http.StatusNotFound, code: "not_found", message: "Track not found.",
		},
		{
			name:   "Shisho app download of a Track of a File with a Track gone from disk",
			method: http.MethodGet, path: fmt.Sprintf("/mobile/files/%d/tracks/%d/download", gappedFile.ID, gappedTracks[0].ID),
			header: appHeaders,
			status: http.StatusNotFound, code: "not_found", message: "One of this audiobook's files is missing from its library folder.",
		},
		{
			name:   "Shisho app stream of a whole File of several Tracks",
			method: http.MethodGet, path: fmt.Sprintf("/mobile/files/%d/stream", multiTrackFile.ID),
			header: appHeaders,
			status: http.StatusNotFound, code: "not_found", message: "File not found.",
		},
		{
			name:   "Shisho app of the first protocol downloading a File of several Tracks",
			method: http.MethodGet, path: fmt.Sprintf("/mobile/files/%d/download", multiTrackFile.ID),
			header: firstProtocolHeaders,
			status: http.StatusNotFound, code: "not_found", message: "File not found.",
		},
		{
			name:   "Shisho app of the first protocol downloading a Track",
			method: http.MethodGet, path: fmt.Sprintf("/mobile/files/%d/tracks/%d/download", multiTrackFile.ID, multiTracks[0].ID),
			header: firstProtocolHeaders,
			status: http.StatusNotFound, code: "not_found", message: "File not found.",
		},
		{
			name:   "generated download of a type with no generator",
			method: http.MethodGet, path: fmt.Sprintf("/api/books/files/%d/download", pluginFile.ID),
			status: http.StatusUnprocessableEntity, code: "invalid_state",
			message: "Generated downloads are not supported for fb2 files",
		},
		{
			name:   "generated download of a PDF that needs a password",
			method: http.MethodGet, path: fmt.Sprintf("/api/books/files/%d/download", lockedFile.ID),
			status: http.StatusUnprocessableEntity, code: "invalid_state",
			message: books.CannotDecryptMessage,
		},
		{
			name:   "download as a File Type whose Conversion declines the file",
			method: http.MethodGet, path: fmt.Sprintf("/api/books/files/%d/download/epub", bareKF8File.ID),
			status: http.StatusUnprocessableEntity, code: "invalid_state",
			message: "This Kindle book can't be converted: it has no skeleton or fragment index, so its documents can't be found.",
		},
		{
			name:   "download as AZW3 of an EPUB with no documents",
			method: http.MethodGet, path: fmt.Sprintf("/api/books/files/%d/download/azw3", emptyEPUBFile.ID),
			status: http.StatusUnprocessableEntity, code: "invalid_state",
			message: "This book can't be converted to AZW3: its EPUB has no documents.",
		},
		{
			name:   "download as a File Type no Conversion reaches",
			method: http.MethodGet, path: fmt.Sprintf("/api/books/files/%d/download/epub", lockedFile.ID),
			status: http.StatusUnprocessableEntity, code: "invalid_state",
			message: "PDF files can't be downloaded as EPUB",
		},
		{
			name:   "download of an MP3 as an ebook File Type",
			method: http.MethodGet, path: fmt.Sprintf("/api/books/files/%d/download/epub", mp3File.ID),
			status: http.StatusUnprocessableEntity, code: "invalid_state",
			message: "MP3 files can't be downloaded as EPUB",
		},
		{
			name:   "download as a value that is not a File Type",
			method: http.MethodGet, path: fmt.Sprintf("/api/books/files/%d/download/nonsense", cbzFile.ID),
			status: http.StatusUnprocessableEntity, code: "validation_error",
			message: `Unknown file type "nonsense".`,
		},
		{
			name:   "page past the end of a file with no stored page count",
			method: http.MethodGet, path: fmt.Sprintf("/api/books/files/%d/page/99", cbzFile.ID),
			status: http.StatusNotFound, code: "not_found", message: "Page not found.",
		},
		{
			name:   "page thumbnail at a size that is not a tier",
			method: http.MethodGet, path: fmt.Sprintf("/api/books/files/%d/page/0?size=300", cbzFile.ID),
			status: http.StatusUnprocessableEntity, code: "validation_error",
			message: "Thumbnail size must be 128, 256, 512, 1024, or 2048.",
		},
		{
			name:   "bulk book delete with a malformed body",
			method: http.MethodPost, path: "/api/books/delete",
			body:   `{`,
			status: http.StatusBadRequest, code: "malformed_payload",
		},
		{
			name:   "bulk book delete with an unknown parameter",
			method: http.MethodPost, path: "/api/books/delete",
			body:   `{"bogus":1}`,
			status: http.StatusUnprocessableEntity, code: "unknown_parameter",
		},
		{
			name:   "file cover page with a malformed body",
			method: http.MethodPut, path: fmt.Sprintf("/api/books/files/%d/cover-page", seeded.fileID),
			body:   `{`,
			status: http.StatusBadRequest, code: "malformed_payload",
		},
		{
			name:   "file cover from a URL with a malformed body",
			method: http.MethodPost, path: fmt.Sprintf("/api/books/files/%d/cover-url", seeded.fileID),
			body:   `{`,
			status: http.StatusBadRequest, code: "malformed_payload",
		},
		{
			name:   "file cover upload for a supplement",
			method: http.MethodPost, path: fmt.Sprintf("/api/books/files/%d/cover", supplementFile.ID),
			header: map[string]string{"Content-Type": "multipart/form-data; boundary=b"},
			body:   "--b\r\nContent-Disposition: form-data; name=\"cover\"; filename=\"c.png\"\r\nContent-Type: image/png\r\n\r\npng\r\n--b--\r\n",
			status: http.StatusUnprocessableEntity, code: "invalid_state",
			message: "Supplements don't have covers.",
		},
		{
			name:   "file cover from a URL for a supplement",
			method: http.MethodPost, path: fmt.Sprintf("/api/books/files/%d/cover-url", supplementFile.ID),
			body:   `{"url":"https://example.com/cover.jpg"}`,
			status: http.StatusUnprocessableEntity, code: "invalid_state",
			message: "Supplements don't have covers.",
		},
		{
			name:   "file cover from a URL that is not http",
			method: http.MethodPost, path: fmt.Sprintf("/api/books/files/%d/cover-url", seeded.fileID),
			body:   `{"url":"file:///etc/passwd"}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
			message: "Cover URLs must start with http:// or https://.",
		},
		{
			name:   "plugin search with a malformed body",
			method: http.MethodPost, path: "/api/plugins/search",
			body:   `{`,
			status: http.StatusBadRequest, code: "malformed_payload",
		},
		{
			name:   "plugin apply with a malformed body",
			method: http.MethodPost, path: "/api/plugins/apply",
			body:   `{`,
			status: http.StatusBadRequest, code: "malformed_payload",
		},
		{
			name:   "plugin install of an installed plugin",
			method: http.MethodPost, path: "/api/plugins/installed",
			body:   `{"scope":"contract","id":"installed"}`,
			status: http.StatusUnprocessableEntity, code: "invalid_state", message: "Plugin is already installed.",
		},
		{
			name:   "plugin install with an unsafe id",
			method: http.MethodPost, path: "/api/plugins/installed",
			body:   `{"scope":"contract","id":"a/b"}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "Invalid scope or plugin ID",
		},
		{
			name:   "plugin repository over plain http",
			method: http.MethodPost, path: "/api/plugins/repositories",
			body:   `{"url":"http://forge.example.lan/repository.json","scope":"forge"}`,
			status: http.StatusUnprocessableEntity, code: "invalid_repo_url",
			message: "Invalid repository URL. Enter an https:// URL, without a username or password; the repository can be on any host.",
		},
		{
			name:   "plugin repository with credentials in its URL",
			method: http.MethodPost, path: "/api/plugins/repositories",
			body:   `{"url":"https://admin:hunter2@forge.example.lan/repository.json","scope":"forge"}`,
			status: http.StatusUnprocessableEntity, code: "invalid_repo_url",
			message: "Invalid repository URL. Enter an https:// URL, without a username or password; the repository can be on any host.",
		},
		{
			name:   "plugin uninstall with an unsafe scope",
			method: http.MethodDelete, path: "/api/plugins/installed/.hidden/installed",
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "Invalid scope or plugin ID",
		},
		{
			name:   "plugin reload with an unsafe scope",
			method: http.MethodPost, path: "/api/plugins/installed/.hidden/installed/reload",
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "Invalid scope or plugin ID",
		},
		{
			name:   "deletable originals of a plugin that is not installed",
			method: http.MethodGet, path: "/api/plugins/installed/contract/missing/deletable-originals",
			status: http.StatusNotFound, code: "not_found", message: "Plugin not found.",
		},
		{
			name:   "plugin order for an unknown hook type",
			method: http.MethodPut, path: "/api/plugins/order/outputGenerator",
			body:   `{"order":[{"scope":"contract","id":"installed"}]}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: `Unknown hook type "outputGenerator".`,
		},
		{
			name:   "library plugin order for an unknown hook type",
			method: http.MethodPut, path: fmt.Sprintf("/api/libraries/%d/plugins/order/outputGenerator", f.lib.ID),
			body:   `{"plugins":[{"scope":"contract","id":"installed"}]}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: `Unknown hook type "outputGenerator".`,
		},
		{
			name:   "library plugin order for a library that does not exist",
			method: http.MethodPut, path: "/api/libraries/999999/plugins/order/metadataEnricher",
			body:   `{"plugins":[{"scope":"contract","id":"installed"}]}`,
			status: http.StatusNotFound, code: "not_found", message: "Library not found.",
		},
		{
			name:   "plugin order naming a plugin that isn't installed",
			method: http.MethodPut, path: "/api/plugins/order/metadataEnricher",
			body:   `{"order":[{"scope":"contract","id":"gone"}]}`,
			status: http.StatusNotFound, code: "not_found", message: "Plugin not found.",
		},
		{
			name:   "library plugin order naming a plugin that isn't installed",
			method: http.MethodPut, path: fmt.Sprintf("/api/libraries/%d/plugins/order/metadataEnricher", f.lib.ID),
			body:   `{"plugins":[{"scope":"contract","id":"gone"}]}`,
			status: http.StatusNotFound, code: "not_found", message: "Plugin not found.",
		},
		{
			name:   "users list with a limit above the bound",
			method: http.MethodGet, path: "/api/users?limit=1000",
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "Getting Started step that doesn't exist",
			method: http.MethodPost, path: "/api/getting-started/steps/nope/not-for-me",
			status: http.StatusUnprocessableEntity, code: "validation_error", message: `Unknown Getting Started step "nope".`,
		},
		{
			name:   "Show Getting Started for a user that doesn't exist",
			method: http.MethodPost, path: "/api/users/999999/show-getting-started",
			status: http.StatusNotFound, code: "not_found", message: "User not found.",
		},
		{
			name:   "Invite Link with an unknown role",
			method: http.MethodPost, path: "/api/invite-links",
			body:   `{"role_id":999999}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "That role doesn't exist.",
		},
		{
			name:   "Add User with a colon in the username",
			method: http.MethodPost, path: "/api/users",
			body:   `{"username":"rob:in","password":"password123","role_id":1}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
			message: `"username" can only contain letters, numbers, and . _ - @`,
		},
		{
			name:   "renaming a user to a username with a space",
			method: http.MethodPost, path: fmt.Sprintf("/api/users/%d", f.admin.ID),
			body:   `{"username":"rob in"}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
			message: `"username" can only contain letters, numbers, and . _ - @`,
		},
		{
			name:   "accepting an Invite Link with a colon in the username",
			method: http.MethodPost, path: "/api/invites/not-a-token/accept",
			body:   `{"username":"rob:in","password":"password123"}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
			message: `"username" can only contain letters, numbers, and . _ - @`,
		},
		{
			name:   "Add User with a password over the 72 bytes bcrypt uses",
			method: http.MethodPost, path: "/api/users",
			body:   fmt.Sprintf(`{"username":"longpassword","password":%q,"role_id":1}`, strings.Repeat("é", 37)),
			status: http.StatusUnprocessableEntity, code: "validation_error", message: tooLongPassword,
		},
		{
			// A well-formed token reaches the password, which is checked
			// before the Invite Link is looked up.
			name:   "accepting an Invite Link with a password over the 72 bytes bcrypt uses",
			method: http.MethodPost, path: "/api/invites/" + strings.Repeat("A", 43) + "/accept",
			body:   fmt.Sprintf(`{"username":"longpassword","password":%q}`, strings.Repeat("é", 37)),
			status: http.StatusUnprocessableEntity, code: "validation_error", message: tooLongPassword,
		},
		{
			name:   "resetting a password to one over the 72 bytes bcrypt uses",
			method: http.MethodPost, path: fmt.Sprintf("/api/users/%d/reset-password", appReader.ID),
			body:   fmt.Sprintf(`{"new_password":%q}`, strings.Repeat("é", 37)),
			status: http.StatusUnprocessableEntity, code: "validation_error", message: tooLongPassword,
		},
		{
			name:   "Add User with a username another user has",
			method: http.MethodPost, path: "/api/users",
			body:   `{"username":"ADMIN","password":"password123","role_id":1}`,
			status: http.StatusUnprocessableEntity, code: "username_taken", message: "That username is already taken.",
		},
		{
			name:   "renaming a user to another user's username in another case",
			method: http.MethodPost, path: fmt.Sprintf("/api/users/%d", f.admin.ID),
			body:   `{"username":"ÉMILE"}`,
			status: http.StatusUnprocessableEntity, code: "username_taken", message: "That username is already taken.",
		},
		{
			name:   "Invite Link with a library that doesn't exist",
			method: http.MethodPost, path: "/api/invite-links",
			body:   `{"role_id":1,"library_ids":[999999]}`,
			status: http.StatusUnprocessableEntity, code: "validation_error", message: "One of those libraries doesn't exist.",
		},
		{
			name:   "revoking an Invite Link that doesn't exist",
			method: http.MethodPost, path: "/api/invite-links/999999/revoke",
			status: http.StatusNotFound, code: "not_found", message: "Invite Link not found.",
		},
		{
			name:   "looking up an Invite Link that doesn't exist",
			method: http.MethodGet, path: "/api/invites/not-a-token",
			status: http.StatusNotFound, code: "not_found", message: "Invite Link not found.",
		},
		{
			name:   "accepting an Invite Link that doesn't exist",
			method: http.MethodPost, path: "/api/invites/not-a-token/accept",
			body:   `{"username":"someone","password":"password123"}`,
			status: http.StatusNotFound, code: "not_found", message: "Invite Link not found.",
		},
		{
			name:   "roles list with a limit above the bound",
			method: http.MethodGet, path: "/api/roles?limit=1000",
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
		{
			name:   "a role description past its limit",
			method: http.MethodPost, path: "/api/roles/1",
			body:   `{"description":"` + strings.Repeat("a", roles.MaxRoleDescriptionLength+1) + `"}`,
			status: http.StatusUnprocessableEntity, code: "validation_error",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, code, message := f.requestError(t, tt.method, tt.path, tt.body, tt.header)
			assert.Equal(t, tt.status, status)
			assert.Equal(t, tt.code, code)
			if tt.message != "" {
				assert.Equal(t, tt.message, message)
			}
		})
	}
}

// An import draft's rejections, which need a draft that the cases above
// check isn't there.
func TestAPIContract_ImportDraftStatusCodes(t *testing.T) {
	t.Parallel()
	f := newResourceDeleteFixture(t)
	type draftResponse struct {
		ID   int `json:"id"`
		Rows []struct {
			ID int `json:"id"`
		} `json:"rows"`
		Cards []struct {
			ID     int   `json:"id"`
			RowIDs []int `json:"row_ids"`
		} `json:"cards"`
	}
	send := func(method, path, contentType, body string, want int) draftResponse {
		t.Helper()
		token, err := f.authSvc.GenerateToken(f.admin)
		require.NoError(t, err)
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set(echo.HeaderContentType, contentType)
		req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, req)
		require.Equal(t, want, rec.Code, rec.Body.String())
		var draft draftResponse
		if rec.Body.Len() > 0 {
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &draft))
		}
		return draft
	}
	upload := func(name, content string) draftResponse {
		t.Helper()
		body, header := importUpload(t, name, []byte(content))
		return send(http.MethodPost, "/api/reading/imports", header[echo.HeaderContentType], body, http.StatusCreated)
	}
	rowPath := func(id int) string { return fmt.Sprintf("/api/reading/imports/draft/rows/%d", id) }
	refused := func(method, path, body string, status int, code, message string) {
		t.Helper()
		gotStatus, gotCode, gotMessage := f.requestError(t, method, path, body)
		assert.Equal(t, status, gotStatus, path+" "+body)
		assert.Equal(t, code, gotCode, path+" "+body)
		assert.Equal(t, message, gotMessage, path+" "+body)
	}

	draft := upload("goodreads.csv", "Book Id,Title,Author,Author l-f,Additional Authors,ISBN,ISBN13,My Rating,Average Rating,Publisher,Binding,Number of Pages,Year Published,Original Publication Year,Date Read,Date Added,Bookshelves,Bookshelves with positions,Exclusive Shelf,My Review,Spoiler,Private Notes,Read Count,Owned Copies\n"+
		"1,Heard Through,Ann Author,,,,,0,0,,,,,,2026/03/01,2026/03/01,,,read,,,,1,0\n")
	require.Len(t, draft.Rows, 1)
	refused(http.MethodPatch, rowPath(draft.Rows[0].ID), `{"extra_pass":true,"today":"2026-03-02"}`,
		http.StatusUnprocessableEntity, "invalid_state", "This entry has no listening history.")
	send(http.MethodDelete, "/api/reading/imports/draft", echo.MIMEApplicationJSON, "", http.StatusNoContent)

	// One title heard through twice.
	history := audibleHistoryHeader +
		"\nB0CONTRACT,3.93.2,Yes,FullTitle,36000000,0,Download,2026-03-01,36000000,36000000,Offline,UTC,1.00,Heard Through,2026-03-01,0,Audible" +
		"\nB0CONTRACT,3.93.2,Yes,FullTitle,36000000,0,Download,2026-05-01,36000000,36000000,Offline,UTC,1.00,Heard Through,2026-05-01,0,Audible\n"
	draft = upload("Listening History.csv", history)
	require.Len(t, draft.Rows, 1)
	row := draft.Rows[0].ID
	refused(http.MethodPatch, rowPath(row), `{"pass":0,"outcome":"underway","today":"2026-03-02"}`,
		http.StatusUnprocessableEntity, "validation_error", "Only the latest Read-through of a book can still be going.")
	refused(http.MethodPatch, rowPath(row), `{"left_out":true,"today":"2026-03-02"}`,
		http.StatusUnprocessableEntity, "invalid_state", "Only a title with under 5 minutes of listening can be left out.")
	bulk := "/api/reading/imports/draft/rows/bulk"
	refused(http.MethodPost, bulk, fmt.Sprintf(`{"id":%d,"combine_parts":true,"today":"2026-03-02"}`, draft.ID),
		http.StatusUnprocessableEntity, "validation_error", "Choose the book whose titles combine.")
	refused(http.MethodPost, bulk, fmt.Sprintf(`{"id":%d,"card":%d,"row_ids":[%d],"combine_parts":true,"today":"2026-03-02"}`, draft.ID, draft.Cards[0].ID, row),
		http.StatusUnprocessableEntity, "invalid_state", "This book has no titles that can combine.")

	// Once applied, its Read-throughs are Shisho's, which Reading History
	// changes.
	send(http.MethodPost, bulk, echo.MIMEApplicationJSON, fmt.Sprintf(`{"id":%d,"confirm":true,"today":"2026-03-02"}`, draft.ID), http.StatusOK)
	send(http.MethodPost, "/api/reading/imports/draft/apply", echo.MIMEApplicationJSON, fmt.Sprintf(`{"id":%d,"today":"2026-03-02"}`, draft.ID), http.StatusOK)
	draft = upload("Listening History.csv", history)
	refused(http.MethodPatch, rowPath(draft.Rows[0].ID), `{"pass":0,"outcome":"abandoned","today":"2026-03-02"}`,
		http.StatusUnprocessableEntity, "invalid_state", "This Read-through is already in Shisho. Change how it ended in Reading History.")
	send(http.MethodDelete, "/api/reading/imports/draft", echo.MIMEApplicationJSON, "", http.StatusNoContent)

	// A title heard through and still going in Shisho, then heard through
	// again.
	going := audibleHistoryHeader +
		"\nB0CONTRAC2,3.93.2,Yes,FullTitle,36000000,0,Download,2026-03-01,36000000,36000000,Offline,UTC,1.00,Still Going,2026-03-01,0,Audible\n"
	draft = upload("Listening History.csv", going)
	send(http.MethodPatch, rowPath(draft.Rows[0].ID), echo.MIMEApplicationJSON, `{"pass":0,"outcome":"underway","today":"2026-03-02"}`, http.StatusOK)
	send(http.MethodPost, bulk, echo.MIMEApplicationJSON, fmt.Sprintf(`{"id":%d,"confirm":true,"today":"2026-03-02"}`, draft.ID), http.StatusOK)
	send(http.MethodPost, "/api/reading/imports/draft/apply", echo.MIMEApplicationJSON, fmt.Sprintf(`{"id":%d,"today":"2026-03-02"}`, draft.ID), http.StatusOK)
	draft = upload("Listening History.csv", going+
		"B0CONTRAC2,3.93.2,Yes,FullTitle,36000000,0,Download,2026-04-01,36000000,36000000,Offline,UTC,1.00,Still Going,2026-04-01,0,Audible\n")
	refused(http.MethodPatch, rowPath(draft.Rows[0].ID), `{"pass":1,"outcome":"underway","today":"2026-04-02"}`,
		http.StatusUnprocessableEntity, "invalid_state", "Shisho already has a Read-through of this book that's still going. End it in Reading History first.")
}

// audibleHistoryHeader is the header row of Audible's listening history.
const audibleHistoryHeader = "ASIN,App Version,Asin Owned,Audio Type,Book Length Milliseconds,Bookmark,Delivery Type,End Date,End Position Milliseconds,Event Duration Milliseconds,Listening Mode,Local Timezone,Narration Speed,Product Name,Start Date,Start Position Milliseconds,Store"

// importUpload is a History Import upload of content as a file named
// name: its multipart body, and the header that says so.
func importUpload(t *testing.T, name string, content []byte) (string, map[string]string) {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	require.NoError(t, w.WriteField("today", "2026-03-02"))
	part, err := w.CreateFormFile("file", name)
	require.NoError(t, err)
	_, err = part.Write(content)
	require.NoError(t, err)
	require.NoError(t, w.Close())
	return body.String(), map[string]string{echo.HeaderContentType: w.FormDataContentType()}
}

// zipOf is a zip of files, by path.
func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, content := range files {
		f, err := w.Create(name)
		require.NoError(t, err)
		_, err = f.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	return buf.Bytes()
}

// oversizedHistoryZip is an Audible zip whose listening history claims to
// unpack to more than the 64 MB Shisho unpacks.
func oversizedHistoryZip(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	content := []byte(audibleHistoryHeader + "\n")
	f, err := w.CreateRaw(&zip.FileHeader{
		Name: "Your Audible Library & Listening/Listening History.csv", Method: zip.Store,
		CRC32: crc32.ChecksumIEEE(content), CompressedSize64: uint64(len(content)), UncompressedSize64: 64<<20 + 1,
	})
	require.NoError(t, err)
	_, err = f.Write(content)
	require.NoError(t, err)
	require.NoError(t, w.Close())
	return buf.Bytes()
}

// newPluginContractFixture builds a server with a plugin manager, which the
// shared fixture leaves out, and loads the plugin contract/id from the
// manifest and script it writes, returning the plugin's directory.
func newPluginContractFixture(t *testing.T, id, manifest, script string) (*resourceDeleteFixture, string) {
	t.Helper()
	db := testdb.New(t)
	cfg := newPermissionTestConfig(t)
	cfg.PluginDir = t.TempDir()
	pluginService := plugins.NewService(db)
	pm := plugins.NewManager(pluginService, cfg.PluginDir, t.TempDir())
	srv, err := New(cfg, db, worker.New(&config.Config{WorkerProcesses: 1}, db, nil, nil, nil, nil, nil, nil), pluginService, pm, nil, downloadcache.NewCache(t.TempDir(), 1<<30), nil, nil, nil)
	require.NoError(t, err)
	f := &resourceDeleteFixture{t: t, ctx: context.Background(), db: db, handler: srv.Handler, authSvc: auth.NewService(db, cfg.JWTSecret, cfg.SessionDuration())}
	f.admin = insertPermissionTestUser(f.ctx, t, db, "admin", models.RoleAdmin, nil)

	dir := filepath.Join(cfg.PluginDir, "contract", id)
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.js"), []byte(script), 0o644))
	f.insert(&models.Plugin{Scope: "contract", ID: id, Name: id, Version: "1.0.0", Status: models.PluginStatusActive, InstalledAt: time.Now()})
	require.NoError(t, pm.LoadPlugin(f.ctx, "contract", id))
	return f, dir
}

// A plugin reload whose files no longer load is a 422 plugin_load_failure
// through the real route.
func TestAPIContract_PluginReloadLoadFailure(t *testing.T) {
	t.Parallel()
	f, dir := newPluginContractFixture(t, "rl",
		`{"manifestVersion":1,"id":"rl","name":"Reload","version":"1.0.0","capabilities":{"fileParser":{"types":["rlx"]}}}`,
		`var plugin={fileParser:{parse:function(){return{}}}};`)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.js"), []byte(`var plugin = (;`), 0o644))

	status, code, _ := f.requestError(t, http.MethodPost, "/api/plugins/installed/contract/rl/reload", "")
	assert.Equal(t, http.StatusUnprocessableEntity, status)
	assert.Equal(t, "plugin_load_failure", code)
}

// An enricher's field settings saved for a library that doesn't exist are
// a 404 through the real route, like the library plugin order in
// TestAPIContract_StatusCodes. The route needs a loaded enricher, which the
// shared fixture there can't load.
func TestAPIContract_LibraryFieldSettingsForMissingLibrary(t *testing.T) {
	t.Parallel()
	f, _ := newPluginContractFixture(t, "en",
		`{"manifestVersion":1,"id":"en","name":"Enricher","version":"1.0.0","capabilities":{"metadataEnricher":{"fileTypes":["epub"],"fields":["title"]}}}`,
		`var plugin={metadataEnricher:{search:function(){return{results:[]}}}};`)

	status, code, message := f.requestError(t, http.MethodPut, "/api/libraries/999999/plugins/contract/en/fields", `{"fields":{"title":false}}`)
	assert.Equal(t, http.StatusNotFound, status)
	assert.Equal(t, "not_found", code)
	assert.Equal(t, "Library not found.", message)
}

// Turning on "Delete originals after converting" for a plugin that isn't an
// input converter declaring replacesSource is refused. It is not in
// TestAPIContract_StatusCodes, whose shared fixture has no plugin manager.
func TestAPIContract_DeleteOriginalsForAPluginThatCantReplace(t *testing.T) {
	t.Parallel()
	f, _ := newPluginContractFixture(t, "en",
		`{"manifestVersion":1,"id":"en","name":"Enricher","version":"1.0.0","capabilities":{"metadataEnricher":{"fileTypes":["epub"],"fields":["title"]}}}`,
		`var plugin={metadataEnricher:{search:function(){return{results:[]}}}};`)

	status, code, message := f.requestError(t, http.MethodPatch, "/api/plugins/installed/contract/en", `{"delete_originals":true}`)
	assert.Equal(t, http.StatusUnprocessableEntity, status)
	assert.Equal(t, "invalid_state", code)
	assert.Equal(t, "Plugin is not an input converter whose copies can replace the originals.", message)
}

// The unpaginated chapters and caches lists are bare arrays, and a library
// is the bare model, per the two-tier collection and bare-model rules.
func TestAPIContract_ResponseShapes(t *testing.T) {
	t.Parallel()
	f := newResourceDeleteFixture(t)
	seeded := f.seedReviewedBook(models.FileTypeEPUB, nil)

	chapters := f.request(http.MethodGet, fmt.Sprintf("/api/books/files/%d/chapters", seeded.fileID), "", http.StatusOK)
	var chapterList []json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(chapters), &chapterList), "chapters list must be a bare array: %s", chapters)

	replaced := f.request(http.MethodPut, fmt.Sprintf("/api/books/files/%d/chapters", seeded.fileID), `{"chapters":[{"title":"One","href":"one.xhtml","children":[]}]}`, http.StatusOK)
	require.NoError(t, json.Unmarshal([]byte(replaced), &chapterList), "chapters replace must return a bare array: %s", replaced)
	assert.Len(t, chapterList, 1)

	caches := f.request(http.MethodGet, "/api/cache", "", http.StatusOK)
	var cacheList []map[string]any
	require.NoError(t, json.Unmarshal([]byte(caches), &cacheList), "cache list must be a bare array: %s", caches)
	assert.Len(t, cacheList, 4)

	library := f.request(http.MethodGet, fmt.Sprintf("/api/libraries/%d", f.lib.ID), "", http.StatusOK)
	var lib map[string]any
	require.NoError(t, json.Unmarshal([]byte(library), &lib))
	assert.InDelta(t, float64(f.lib.ID), lib["id"], 0)
	assert.Equal(t, "Library", lib["name"])
}

// Devices serialize with snake_case keys like every other /api payload, and
// the admin listing never carries a credential.
func TestAPIContract_DeviceJSONIsSnakeCase(t *testing.T) {
	t.Parallel()
	f := newResourceDeleteFixture(t)

	created := f.request(http.MethodPost, "/api/user/devices", `{"name":"Reader","device_type":"kobo"}`, http.StatusCreated)
	var device map[string]any
	require.NoError(t, json.Unmarshal([]byte(created), &device))
	for _, k := range []string{"id", "user_id", "name", "device_type", "credential", "scope_type", "scope_library_id", "scope_list_id", "url_scope_pending", "connections", "created_at", "updated_at", "last_accessed_at"} {
		assert.Contains(t, device, k)
	}
	for _, k := range []string{"userId", "deviceType", "createdAt", "updatedAt", "lastAccessedAt", "urlScopePending"} {
		assert.NotContains(t, device, k)
	}

	id, ok := device["id"].(string)
	require.True(t, ok)
	shortURL := f.request(http.MethodPost, fmt.Sprintf("/api/user/devices/%s/short-url", id), "", http.StatusCreated)
	var short map[string]any
	require.NoError(t, json.Unmarshal([]byte(shortURL), &short))
	for _, k := range []string{"id", "device_id", "short_code", "expires_at", "created_at"} {
		assert.Contains(t, short, k)
	}

	all := f.request(http.MethodGet, "/api/devices", "", http.StatusOK)
	var listed []map[string]any
	require.NoError(t, json.Unmarshal([]byte(all), &listed))
	require.Len(t, listed, 1)
	assert.Contains(t, listed[0], "owner")
	assert.NotContains(t, listed[0], "credential")
	assert.NotContains(t, all, device["credential"])
}

// A failed count or alias lookup fails the request with a 500 rather than
// rendering a zero count or an empty alias list. Each case drops the table
// the lookup reads, after seeding, on a fixture of its own.
func TestAPIContract_CountAndAliasFailuresSurface(t *testing.T) {
	t.Parallel()

	type ids struct {
		genre, tag, series, person, publisher, list int
	}
	tests := []struct {
		table string
		paths func(ids) []string
	}{
		{"book_genres", func(i ids) []string {
			return []string{fmt.Sprintf("/api/genres/%d", i.genre), "/api/genres", fmt.Sprintf("PATCH /api/genres/%d", i.genre)}
		}},
		{"genre_aliases", func(i ids) []string {
			return []string{fmt.Sprintf("/api/genres/%d", i.genre), "/api/genres", fmt.Sprintf("PATCH /api/genres/%d", i.genre)}
		}},
		{"book_tags", func(i ids) []string {
			return []string{fmt.Sprintf("/api/tags/%d", i.tag), "/api/tags", fmt.Sprintf("PATCH /api/tags/%d", i.tag)}
		}},
		{"tag_aliases", func(i ids) []string {
			return []string{fmt.Sprintf("/api/tags/%d", i.tag), "/api/tags", fmt.Sprintf("PATCH /api/tags/%d", i.tag)}
		}},
		{"book_series", func(i ids) []string {
			return []string{fmt.Sprintf("/api/series/%d", i.series), "/api/series", fmt.Sprintf("PATCH /api/series/%d", i.series)}
		}},
		{"series_aliases", func(i ids) []string {
			return []string{fmt.Sprintf("/api/series/%d", i.series), "/api/series", fmt.Sprintf("PATCH /api/series/%d", i.series)}
		}},
		{"person_aliases", func(i ids) []string {
			return []string{fmt.Sprintf("/api/people/%d", i.person), "/api/people", fmt.Sprintf("PATCH /api/people/%d", i.person)}
		}},
		{"authors", func(i ids) []string {
			return []string{fmt.Sprintf("/api/people/%d", i.person), "/api/people", fmt.Sprintf("PATCH /api/people/%d", i.person)}
		}},
		{"narrators", func(i ids) []string {
			return []string{fmt.Sprintf("/api/people/%d", i.person), "/api/people", fmt.Sprintf("PATCH /api/people/%d", i.person)}
		}},
		{"publisher_aliases", func(i ids) []string {
			return []string{fmt.Sprintf("/api/publishers/%d", i.publisher), "/api/publishers"}
		}},
		{"list_books", func(i ids) []string {
			return []string{fmt.Sprintf("/api/lists/%d", i.list), "/api/lists"}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.table, func(t *testing.T) {
			t.Parallel()
			f := newResourceDeleteFixture(t)
			seeded := f.seedReviewedBook(models.FileTypeEPUB, nil)
			series := f.seriesWithBooks("Tidewater", seeded.bookID)
			publisher := &models.Publisher{LibraryID: f.lib.ID, Name: "Harbor Press"}
			f.insert(publisher)
			list := &models.List{CreatedAt: time.Now(), UpdatedAt: time.Now(), UserID: f.admin.ID, Name: "Favorites", DefaultSort: models.ListSortAddedAtDesc}
			f.insert(list)
			paths := tt.paths(ids{
				genre: seeded.genre.ID, tag: seeded.tag.ID, series: series.ID,
				person: seeded.author.ID, publisher: publisher.ID, list: list.ID,
			})

			_, err := f.db.ExecContext(f.ctx, "DROP TABLE "+tt.table)
			require.NoError(t, err)

			for _, path := range paths {
				method, body := http.MethodGet, ""
				if rest, ok := strings.CutPrefix(path, "PATCH "); ok {
					method, path, body = http.MethodPatch, rest, `{}`
				}
				status, code, _ := f.requestError(t, method, path, body)
				assert.Equal(t, http.StatusInternalServerError, status, "%s %s", method, path)
				assert.Equal(t, "internal_server_error", code, "%s %s", method, path)
			}
		})
	}
}

// Deleting a Genre, Tag, or Publisher drops its own FTS row through the
// deferred ReindexAffected, like every other mutation.
func TestAPIContract_DeleteDropsResourceFTSRow(t *testing.T) {
	t.Parallel()
	f := newResourceDeleteFixture(t)
	seeded := f.seedReviewedBook(models.FileTypeEPUB, nil)
	publisher := &models.Publisher{LibraryID: f.lib.ID, Name: "Lighthouse Press"}
	f.insert(publisher)
	require.NoError(t, f.searchSvc.IndexPublisher(f.ctx, publisher))
	require.NoError(t, f.searchSvc.IndexGenre(f.ctx, seeded.genre))
	require.NoError(t, f.searchSvc.IndexTag(f.ctx, seeded.tag))

	tests := []struct {
		table, path string
		id          int
	}{
		{"genres_fts", fmt.Sprintf("/api/genres/%d", seeded.genre.ID), seeded.genre.ID},
		{"tags_fts", fmt.Sprintf("/api/tags/%d", seeded.tag.ID), seeded.tag.ID},
		{"publishers_fts", fmt.Sprintf("/api/publishers/%d", publisher.ID), publisher.ID},
	}
	for _, tt := range tests {
		var before int
		require.NoError(t, f.db.NewRaw("SELECT COUNT(*) FROM "+tt.table+" WHERE rowid = ?", tt.id).Scan(f.ctx, &before))
		require.Equal(t, 1, before, "precondition: %s holds the row", tt.table)

		f.delete(tt.path)

		var after int
		require.NoError(t, f.db.NewRaw("SELECT COUNT(*) FROM "+tt.table+" WHERE rowid = ?", tt.id).Scan(f.ctx, &after))
		assert.Zero(t, after, "%s drops the deleted row", tt.table)
	}
}

// A target book lookup that fails for any reason but a missing row is a
// server fault, not a 404. The target's created_at holds a value that cannot
// scan into a time, so only the target's lookup fails.
func TestAPIContract_MoveFilesTargetLookupFaultIsServerError(t *testing.T) {
	t.Parallel()
	f := newResourceDeleteFixture(t)
	source := f.seedReviewedBook(models.FileTypeEPUB, nil)
	target := f.seedReviewedBook(models.FileTypeEPUB, &source)
	_, err := f.db.ExecContext(f.ctx, "UPDATE books SET created_at = 'not a time' WHERE id = ?", target.bookID)
	require.NoError(t, err)

	status, code, _ := f.requestError(t, http.MethodPost, fmt.Sprintf("/api/books/%d/move-files", source.bookID),
		fmt.Sprintf(`{"file_ids":[%d],"target_book_id":%d}`, source.fileID, target.bookID))
	assert.Equal(t, http.StatusInternalServerError, status)
	assert.Equal(t, "internal_server_error", code)
}

// A publisher whose parent_id names no row still lists, with no parent name,
// instead of failing the whole page with a 404.
func TestAPIContract_PublisherListToleratesDanglingParent(t *testing.T) {
	t.Parallel()
	f := newResourceDeleteFixture(t)
	missing := 999999
	_, err := f.db.ExecContext(f.ctx, "PRAGMA foreign_keys = OFF")
	require.NoError(t, err)
	f.insert(&models.Publisher{LibraryID: f.lib.ID, Name: "Orphaned Imprint", ParentID: &missing})
	_, err = f.db.ExecContext(f.ctx, "PRAGMA foreign_keys = ON")
	require.NoError(t, err)

	body := f.request(http.MethodGet, "/api/publishers", "", http.StatusOK)
	var resp struct {
		Items []struct {
			Name       string  `json:"name"`
			ParentName *string `json:"parent_name"`
		} `json:"items"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &resp))
	require.Len(t, resp.Items, 1)
	assert.Equal(t, "Orphaned Imprint", resp.Items[0].Name)
	assert.Nil(t, resp.Items[0].ParentName)
}

// MoveFilesToBook's own validation (a file outside the library) is a 422,
// and any other failure, here a missing library_paths table it reads after
// validating the files, is a 500 for both the move and the merge routes.
func TestAPIContract_MoveFilesServiceErrors(t *testing.T) {
	t.Parallel()

	t.Run("file outside the library", func(t *testing.T) {
		t.Parallel()
		f := newResourceDeleteFixture(t)
		source := f.seedReviewedBook(models.FileTypeEPUB, nil)
		target := f.seedReviewedBook(models.FileTypeEPUB, &source)
		status, code, _ := f.requestError(t, http.MethodPost, fmt.Sprintf("/api/books/%d/move-files", source.bookID),
			fmt.Sprintf(`{"file_ids":[%d,999999],"target_book_id":%d}`, source.fileID, target.bookID))
		assert.Equal(t, http.StatusUnprocessableEntity, status)
		assert.Equal(t, "validation_error", code)
	})

	for _, route := range []string{"move", "merge"} {
		t.Run(route+" with a database fault", func(t *testing.T) {
			t.Parallel()
			f := newResourceDeleteFixture(t)
			source := f.seedReviewedBook(models.FileTypeEPUB, nil)
			target := f.seedReviewedBook(models.FileTypeEPUB, &source)
			_, err := f.db.ExecContext(f.ctx, "DROP TABLE library_paths")
			require.NoError(t, err)

			path := fmt.Sprintf("/api/books/%d/move-files", source.bookID)
			body := fmt.Sprintf(`{"file_ids":[%d],"target_book_id":%d}`, source.fileID, target.bookID)
			if route == "merge" {
				path = "/api/books/merge"
				body = fmt.Sprintf(`{"target_book_id":%d,"source_book_ids":[%d]}`, target.bookID, source.bookID)
			}
			status, code, _ := f.requestError(t, http.MethodPost, path, body)
			assert.Equal(t, http.StatusInternalServerError, status)
			assert.Equal(t, "internal_server_error", code)
		})
	}
}

// A user lookup that fails for any reason but a missing or deactivated user
// is a server fault on every authenticating path, not a 401 that signs the
// user out or prompts an OPDS reader for credentials again. The admin's
// created_at holds a value that cannot scan into a time.
func TestAPIContract_UserLookupFaultIsServerError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		req  func(f *resourceDeleteFixture) *http.Request
	}{
		{"/api/auth/me", func(f *resourceDeleteFixture) *http.Request {
			return f.sessionRequest("/api/auth/me")
		}},
		{"a session route", func(f *resourceDeleteFixture) *http.Request {
			return f.sessionRequest("/api/libraries")
		}},
		{"OPDS Basic Auth", func(f *resourceDeleteFixture) *http.Request {
			req := httptest.NewRequest(http.MethodGet, "/opds/v1/catalog", nil)
			req.SetBasicAuth(f.admin.Username, "any password")
			return req
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newResourceDeleteFixture(t)
			req := tt.req(f)
			_, err := f.db.ExecContext(f.ctx, "UPDATE users SET created_at = 'not a time' WHERE id = ?", f.admin.ID)
			require.NoError(t, err)

			rec := httptest.NewRecorder()
			f.handler.ServeHTTP(rec, req)
			assert.Equal(t, http.StatusInternalServerError, rec.Code, "response body: %s", rec.Body.String())
			assert.Empty(t, rec.Header().Get("WWW-Authenticate"))
		})
	}
}

// A session whose user has been deactivated gets the shared 401 on
// /api/auth/me, the same code and message as every other session route.
func TestAPIContract_MeWithDeactivatedUser(t *testing.T) {
	t.Parallel()
	f := newResourceDeleteFixture(t)
	req := f.sessionRequest("/api/auth/me")
	_, err := f.db.ExecContext(f.ctx, "UPDATE users SET is_active = 0 WHERE id = ?", f.admin.ID)
	require.NoError(t, err)

	for _, r := range []*http.Request{req, f.sessionRequest("/api/libraries")} {
		rec := httptest.NewRecorder()
		f.handler.ServeHTTP(rec, r)
		var resp errorResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp), "response body: %s", rec.Body.String())
		assert.Equal(t, http.StatusUnauthorized, rec.Code, r.URL.Path)
		assert.Equal(t, "unauthorized", resp.Error.Code, r.URL.Path)
		assert.Equal(t, "User not found or inactive", resp.Error.Message, r.URL.Path)
	}
}

// A merge source whose lookup fails for any reason but a missing row is a
// server fault, not a 404. The source's created_at cannot scan into a time.
func TestAPIContract_MergeSourceLookupFaultIsServerError(t *testing.T) {
	t.Parallel()
	f := newResourceDeleteFixture(t)
	target := f.seedReviewedBook(models.FileTypeEPUB, nil)
	source := f.seedReviewedBook(models.FileTypeEPUB, &target)
	_, err := f.db.ExecContext(f.ctx, "UPDATE books SET created_at = 'not a time' WHERE id = ?", source.bookID)
	require.NoError(t, err)

	status, code, _ := f.requestError(t, http.MethodPost, "/api/books/merge",
		fmt.Sprintf(`{"target_book_id":%d,"source_book_ids":[%d]}`, target.bookID, source.bookID))
	assert.Equal(t, http.StatusInternalServerError, status)
	assert.Equal(t, "internal_server_error", code)

	status, code, message := f.requestError(t, http.MethodPost, "/api/books/merge",
		fmt.Sprintf(`{"target_book_id":%d,"source_book_ids":[999999]}`, target.bookID))
	assert.Equal(t, http.StatusNotFound, status)
	assert.Equal(t, "not_found", code)
	assert.Equal(t, "Book not found.", message)
}

// sessionRequest builds a GET request carrying the admin's session cookie.
func (f *resourceDeleteFixture) sessionRequest(path string) *http.Request {
	f.t.Helper()
	token, err := f.authSvc.GenerateToken(f.admin)
	require.NoError(f.t, err)
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	return req
}

// A gallery asks for whole rows of covers, up to 100 per page on a wide
// screen, so every list a gallery or resource list pages through accepts a
// limit of 100 and rejects more.
func TestAPIContract_ListLimitBound(t *testing.T) {
	t.Parallel()
	f := newResourceDeleteFixture(t)
	for _, path := range []string{
		"/api/books",
		"/api/series",
		"/api/people",
		"/api/genres",
		"/api/tags",
		"/api/publishers",
	} {
		t.Run(path, func(t *testing.T) {
			url := fmt.Sprintf("%s?library_id=%d&limit=", path, f.lib.ID)
			status, _, _ := f.requestError(t, http.MethodGet, url+"100", "")
			assert.Equal(t, http.StatusOK, status)
			status, code, _ := f.requestError(t, http.MethodGet, url+"101", "")
			assert.Equal(t, http.StatusUnprocessableEntity, status)
			assert.Equal(t, "validation_error", code)
		})
	}
}
