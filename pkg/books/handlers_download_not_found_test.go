package books

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"

	"github.com/shishobooks/shisho/pkg/testutils/testdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A File missing from disk gets a 404 that says so, the same on every route
// that serves its bytes, so the download dialog can show it as it is.
func TestDownloadHandlers_MissingFileOnDisk_SaysItIsMissing(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		method   string
		fileType string
		path     string
		message  string
	}{
		{"download", http.MethodGet, "epub", "/download", "This file is missing from its library folder."},
		{"download HEAD", http.MethodHead, "epub", "/download", "This file is missing from its library folder."},
		{"download original", http.MethodGet, "epub", "/download/original", "This file is missing from its library folder."},
		{"download kepub", http.MethodGet, "epub", "/download/kepub", "This file is missing from its library folder."},
		{"download kepub HEAD", http.MethodHead, "epub", "/download/kepub", "This file is missing from its library folder."},
		// Stream only accepts M4B; other types 404 before the disk check.
		{"stream", http.MethodGet, "m4b", "/stream", "This file is missing from its library folder."},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			db := testdb.New(t)
			library, book := setupTestLibraryAndBook(t, db)
			var filePath string
			if tt.fileType == "m4b" {
				filePath = createTestM4BFile(t, 1000)
			} else {
				filePath = createTestEPUBFile(t)
			}
			file := setupTestFile(t, db, book, tt.fileType, filePath)
			user := setupTestUser(t, db, library.ID, true)
			require.NoError(t, os.Remove(filePath))

			e := setupTestServer(t, db)
			req := httptest.NewRequest(tt.method, "/books/files/"+strconv.Itoa(file.ID)+tt.path, nil)
			rr := executeRequestWithUser(t, e, req, user)

			require.Equal(t, http.StatusNotFound, rr.Code)
			var body struct {
				Error struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			}
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &body))
			assert.Equal(t, "not_found", body.Error.Code)
			assert.Equal(t, tt.message, body.Error.Message)
		})
	}
}
