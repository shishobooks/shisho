package ereader

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/shishobooks/shisho/pkg/appsettings"
	"github.com/shishobooks/shisho/pkg/books"
	"github.com/shishobooks/shisho/pkg/devices"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/reach"
	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A file whose path is missing from disk returns a 404 saying it is missing
// from its library folder on both eReader file routes, for GET and HEAD alike.
func TestDownloadFileHandlers_MissingFileOnDisk_SaysItIsMissing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		method string
		kepub  bool
	}{
		{"file", http.MethodGet, false},
		{"file HEAD", http.MethodHead, false},
		{"file kepub", http.MethodGet, true},
		{"file kepub HEAD", http.MethodHead, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			db := testdb.New(t)
			ctx := context.Background()

			var roleID int
			require.NoError(t, db.QueryRow("SELECT id FROM roles WHERE name = 'admin'").Scan(&roleID))
			user := &models.User{Username: "missing_file_user", PasswordHash: "hash", RoleID: roleID, IsActive: true}
			_, err := db.NewInsert().Model(user).Exec(ctx)
			require.NoError(t, err)
			_, err = db.ExecContext(ctx, "INSERT INTO user_library_access (user_id, library_id) VALUES (?, NULL)", user.ID)
			require.NoError(t, err)
			device, err := devices.NewService(db).Create(ctx, user.ID, "Test Key", devices.DeviceTypeBrowser)
			require.NoError(t, err)

			lib := &models.Library{
				Name:             "Lib",
				CoverAspectRatio: "book",
			}
			_, err = db.NewInsert().Model(lib).Exec(ctx)
			require.NoError(t, err)

			dir := t.TempDir()
			book := &models.Book{
				LibraryID:       lib.ID,
				Title:           "Missing",
				TitleSource:     models.DataSourceFilepath,
				SortTitle:       "Missing",
				SortTitleSource: models.DataSourceFilepath,
				AuthorSource:    models.DataSourceFilepath,
				Filepath:        dir,
			}
			_, err = db.NewInsert().Model(book).Exec(ctx)
			require.NoError(t, err)

			file := &models.File{
				LibraryID:     lib.ID,
				BookID:        book.ID,
				Filepath:      filepath.Join(dir, "missing.epub"),
				FileType:      models.FileTypeEPUB,
				FileRole:      models.FileRoleMain,
				FilesizeBytes: 4,
			}
			_, err = db.NewInsert().Model(file).Exec(ctx)
			require.NoError(t, err)

			bookService := books.NewService(db, appsettings.NewService(db))
			h := &handler{bookService: bookService, reachService: reach.NewService(db, bookService)}

			e := echo.New()
			req := httptest.NewRequest(tt.method, "/", nil)
			c := e.NewContext(req, httptest.NewRecorder())
			withDevice(c, t, db, device)
			c.SetParamNames("credential", "fileId", "deliveredType")
			c.SetParamValues(device.Credential, strconv.Itoa(file.ID), models.FileTypeKePub)

			if tt.kepub {
				err = h.DownloadFileAs(c)
			} else {
				err = h.DownloadFile(c)
			}

			var codeErr *errcodes.Error
			require.ErrorAs(t, err, &codeErr)
			assert.Equal(t, http.StatusNotFound, codeErr.HTTPCode)
			assert.Equal(t, "not_found", codeErr.Code)
			assert.Equal(t, "This file is missing from its library folder.", codeErr.Message)
		})
	}
}
