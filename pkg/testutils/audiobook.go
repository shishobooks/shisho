package testutils

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/errcodes"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/search"
)

// createAudiobookTrack is one Track of a seeded audiobook.
type createAudiobookTrack struct {
	Title   string  `json:"title"`
	Seconds float64 `json:"seconds"`
}

// createAudiobookRequest is the request body for POST /test/audiobooks.
type createAudiobookRequest struct {
	LibraryID int                    `json:"libraryId" validate:"required"`
	Title     string                 `json:"title" validate:"required"`
	Tracks    []createAudiobookTrack `json:"tracks"`
}

// Silent MP3 frames: MPEG-1 Layer III, 128 kbps, 44.1 kHz, mono, no CRC.
// A frame of zero side information and main data decodes as silence, so
// no encoder is needed to make audio a browser plays.
const (
	silentFrameBytes   = 417
	silentFrameSamples = 1152
	silentSampleRate   = 44100
)

var silentFrameHeader = []byte{0xFF, 0xFB, 0x90, 0xC0}

// writeSilentMP3 writes about seconds of silence to path and returns its
// exact length in seconds.
func writeSilentMP3(path string, seconds float64) (float64, error) {
	frames := max(1, int(seconds*silentSampleRate/silentFrameSamples+0.5))
	frame := make([]byte, silentFrameBytes)
	copy(frame, silentFrameHeader)
	data := bytes.Repeat(frame, frames)
	if err := os.WriteFile(path, data, 0o644); err != nil { //nolint:gosec // test-mode fixture, read by the server
		return 0, errors.WithStack(err)
	}
	return float64(frames*silentFrameSamples) / silentSampleRate, nil
}

// createAudiobook seeds an MP3 audiobook File of several Tracks with real,
// silent audio on disk, one Track per disc folder (CD1, CD2, ...) and one
// chapter per Track, as a Scan would store it.
// POST /test/audiobooks.
func (h *handler) createAudiobook(c echo.Context) error {
	ctx := c.Request().Context()

	var req createAudiobookRequest
	if err := c.Bind(&req); err != nil {
		return errors.WithStack(err)
	}
	if req.LibraryID == 0 || req.Title == "" || len(req.Tracks) == 0 {
		return errcodes.ValidationError("libraryId, title and tracks are required.")
	}
	base, err := tempFilePath(h.fileRoot, req.Title)
	if err != nil {
		return err
	}

	now := time.Now()
	tracks := make([]*models.FileTrack, len(req.Tracks))
	var size int64
	var total float64
	for i, t := range req.Tracks {
		dir := filepath.Join(base, fmt.Sprintf("CD%d", i+1))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return errors.WithStack(err)
		}
		path := filepath.Join(dir, fmt.Sprintf("%02d.mp3", i+1))
		seconds, err := writeSilentMP3(path, t.Seconds)
		if err != nil {
			return err
		}
		stat, err := os.Stat(path)
		if err != nil {
			return errors.WithStack(err)
		}
		mod := stat.ModTime()
		codec := "mp3"
		title := t.Title
		disc, track := i+1, 1
		tracks[i] = &models.FileTrack{
			CreatedAt: now, UpdatedAt: now, LibraryID: req.LibraryID, SortOrder: i + 1,
			Filepath: path, FilesizeBytes: stat.Size(), FileModifiedAt: &mod, DurationSeconds: seconds,
			Codec: &codec, Title: &title, DiscNumber: &disc, TrackNumber: &track,
		}
		size += stat.Size()
		total += seconds
	}

	book := &models.Book{
		LibraryID: req.LibraryID, Title: req.Title, SortTitle: req.Title, Filepath: base,
		TitleSource: "test", SortTitleSource: "test", AuthorSource: "test", CreatedAt: now, UpdatedAt: now,
	}
	if _, err := h.db.NewInsert().Model(book).Exec(ctx); err != nil {
		return errors.Wrap(err, "failed to create book")
	}
	file := &models.File{
		LibraryID: req.LibraryID, BookID: book.ID, Filepath: tracks[0].Filepath, FileType: models.FileTypeMP3,
		FileRole: models.FileRoleMain, Grouping: models.FileGroupingAutomatic, FilesizeBytes: size,
		AudiobookDurationSeconds: &total, CreatedAt: now, UpdatedAt: now,
	}
	if _, err := h.db.NewInsert().Model(file).Exec(ctx); err != nil {
		return errors.Wrap(err, "failed to create file")
	}
	chapters := make([]*models.Chapter, len(tracks))
	var start float64
	for i, t := range tracks {
		t.FileID = file.ID
		startMs := int64(start * 1000)
		chapters[i] = &models.Chapter{
			CreatedAt: now, UpdatedAt: now, FileID: file.ID, SortOrder: i, Title: *t.Title, StartTimestampMs: &startMs,
		}
		start += t.DurationSeconds
	}
	if _, err := h.db.NewInsert().Model(&tracks).Exec(ctx); err != nil {
		return errors.Wrap(err, "failed to create tracks")
	}
	if _, err := h.db.NewInsert().Model(&chapters).Exec(ctx); err != nil {
		return errors.Wrap(err, "failed to create chapters")
	}

	search.NewService(h.db).ReindexAffected(ctx, &search.Affected{BookIDs: []int{book.ID}})
	return c.JSON(http.StatusCreated, createBookResponse{ID: book.ID, FileID: file.ID})
}
