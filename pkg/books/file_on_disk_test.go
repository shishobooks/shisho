package books

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/labstack/echo/v4"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// RequireFileOnDisk warn-logs the file ID and path when a GET finds the file
// missing, stays quiet on HEAD, and returns nil when the file exists.
//
// Not parallel: it swaps the process-wide logger output to capture the line.
func TestRequireFileOnDisk(t *testing.T) {
	t.Setenv("LOG_LEVEL", "")
	var buf bytes.Buffer
	prev := logger.Output()
	logger.SetOutput(&buf)
	t.Cleanup(func() { logger.SetOutput(prev) })

	dir := t.TempDir()
	present := filepath.Join(dir, "present.epub")
	require.NoError(t, os.WriteFile(present, []byte("epub"), 0o644))
	missing := filepath.Join(dir, "missing.epub")

	tests := []struct {
		name    string
		method  string
		path    string
		wantErr bool
		wantLog bool
	}{
		{"missing GET", http.MethodGet, missing, true, true},
		{"missing HEAD", http.MethodHead, missing, true, false},
		{"present GET", http.MethodGet, present, false, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			buf.Reset()
			c := echo.New().NewContext(httptest.NewRequest(tt.method, "/", nil), httptest.NewRecorder())
			file := &models.File{ID: 42, Filepath: tt.path}

			err := RequireFileOnDisk(c, file)

			if tt.wantErr {
				var codeErr *errcodes.Error
				require.ErrorAs(t, err, &codeErr)
				assert.Equal(t, http.StatusNotFound, codeErr.HTTPCode)
				assert.Equal(t, "This file is missing from its library folder.", codeErr.Message)
			} else {
				require.NoError(t, err)
			}

			type logLine struct {
				Level   string         `json:"level"`
				Message string         `json:"message"`
				Data    map[string]any `json:"data"`
			}
			var lines []logLine
			scanner := bufio.NewScanner(bytes.NewReader(buf.Bytes()))
			for scanner.Scan() {
				var line logLine
				require.NoError(t, json.Unmarshal(scanner.Bytes(), &line))
				lines = append(lines, line)
			}

			if !tt.wantLog {
				assert.Empty(t, lines)
				return
			}
			require.Len(t, lines, 1)
			assert.Equal(t, "warn", lines[0].Level)
			assert.Equal(t, "file not found on disk", lines[0].Message)
			assert.InDelta(t, 42, lines[0].Data["file_id"], 0)
			assert.Equal(t, tt.path, lines[0].Data["path"])
		})
	}
}

// A File of several Tracks with one missing says it is one of the
// audiobook's files, not the whole File, that is gone.
func TestRequireFileOnDisk_MissingTrack(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	present := filepath.Join(dir, "01.mp3")
	require.NoError(t, os.WriteFile(present, []byte("mp3"), 0o644))
	file := &models.File{ID: 42, Filepath: present, Tracks: []*models.FileTrack{
		{Filepath: present},
		{Filepath: filepath.Join(dir, "02.mp3")},
	}}
	c := echo.New().NewContext(httptest.NewRequest(http.MethodHead, "/", nil), httptest.NewRecorder())

	var codeErr *errcodes.Error
	require.ErrorAs(t, RequireFileOnDisk(c, file), &codeErr)
	assert.Equal(t, http.StatusNotFound, codeErr.HTTPCode)
	assert.Equal(t, "not_found", codeErr.Code)
	assert.Equal(t, "One of this audiobook's files is missing from its library folder.", codeErr.Message)
}

// An Original gone between being resolved and being served answers the same
// missing-file 404 as one RequireFileOnDisk catches.
func TestOriginalDownload_GoneBeforeServing(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "book.epub")
	require.NoError(t, os.WriteFile(path, []byte("epub"), 0o600))
	file := &models.File{ID: 7, Filepath: path, FileType: models.FileTypeEPUB}
	download := originalDownload(&models.Book{Title: "Gone"}, file, ".epub")
	require.NoError(t, os.Remove(path))

	c := echo.New().NewContext(httptest.NewRequest(http.MethodGet, "/", nil), httptest.NewRecorder())
	var codeErr *errcodes.Error
	require.ErrorAs(t, download.Serve(c), &codeErr)
	assert.Equal(t, http.StatusNotFound, codeErr.HTTPCode)
	assert.Equal(t, "This file is missing from its library folder.", codeErr.Message)
}

// The Track of a File of one Track, gone from disk, says the file is
// missing, not one of several.
func TestStreamFileTrack_SingleTrackGoneSaysTheFileIsMissing(t *testing.T) {
	t.Parallel()
	f := newServingFixture(t, "Single")
	file := setupTrackFile(t, f.db, f.book, models.FileTypeMP3, testTrack{"01.mp3", "one"})
	ids := trackIDs(t, f.db, file.ID)
	require.NoError(t, os.Remove(filepath.Join(f.book.Filepath, "01.mp3")))

	requireErrcodesNotFound(t, f.get(trackStreamURL(file.ID, ids[0])), "This file is missing from its library folder.")
}
