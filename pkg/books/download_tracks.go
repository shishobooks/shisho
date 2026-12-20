package books

import (
	"archive/zip"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/httputil"
	"github.com/shishobooks/shisho/pkg/models"
)

// TrackZipContentType is the media type of a zip of a File's Tracks: its
// Original, or an MP3 File's Generated File.
const TrackZipContentType = "application/zip"

// errZipAbandoned stops building a zip of Tracks once its response has
// ended early.
var errZipAbandoned = errors.New("the zip's response ended")

// zipTrack is one Track in a zip of a File's Tracks: where it is on disk and
// its name in the zip.
type zipTrack struct {
	path string
	name string
}

// TrackEntry is one Track of a zip of a File's Tracks: its path on disk and
// its name in the zip.
type TrackEntry struct {
	Path string
	Name string
}

// TrackEntries returns the Tracks of a Download that is a zip of a File's
// Tracks, in play order, and nil for a Download of one file.
func (d *Download) TrackEntries() []TrackEntry {
	if d.tracks == nil {
		return nil
	}
	entries := make([]TrackEntry, len(d.tracks))
	for i, track := range d.tracks {
		entries[i] = TrackEntry{Path: track.path, Name: track.name}
	}
	return entries
}

// zipTracks names each of tracks, in play order, by its path within its
// Book folder, as the app shows it: its file name, after its disc folder
// when it is in one, since disc folders often repeat a file name, and after
// its Book folder when that isn't the first Track's. A name taken already,
// as by folders of one name in two library folders, gets a number.
func zipTracks(tracks []*models.FileTrack) []zipTrack {
	names := models.TrackPathsInBook(tracks)
	used := make(map[string]bool, len(names))
	out := make([]zipTrack, len(tracks))
	for i, t := range tracks {
		name := names[i]
		ext := path.Ext(name)
		for n := 2; used[name]; n++ {
			name = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(names[i], ext), n, ext)
		}
		used[name] = true
		out[i] = zipTrack{path: t.Filepath, name: name}
	}
	return out
}

// serveTrackZip sends a zip of tracks, in order and stored rather than
// compressed, since audio doesn't compress. Every Track is checked before
// anything is sent, so one missing from disk is a 404 and one that can't be
// read a 500, as httputil.ServeFile answers them, for HEAD too, which the web
// app sends before the GET. A canceled request stops checking. Each Track is
// then opened only while it is written, so a File of hundreds of Tracks holds
// one open at a time. The zip is built as it is sent, so its
// size isn't known up front and Range is ignored.
func serveTrackZip(c echo.Context, tracks []zipTrack, opts ...httputil.ServeOption) error {
	head := c.Request().Method == http.MethodHead
	modTimes := make([]time.Time, len(tracks))
	for i, track := range tracks {
		if err := c.Request().Context().Err(); err != nil {
			return errors.WithStack(err)
		}
		info, err := os.Stat(track.path)
		if os.IsNotExist(err) {
			return missingTrack()
		}
		if err != nil {
			return errors.WithStack(err)
		}
		if info.IsDir() {
			return missingTrack()
		}
		modTimes[i] = info.ModTime()
		if err := checkReadable(track.path); err != nil {
			return err
		}
	}
	if head {
		return httputil.ServeStream(c, nil, -1, opts...)
	}

	pr, pw := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		pw.CloseWithError(writeTrackZip(pw, tracks, modTimes))
	}()
	err := httputil.ServeStream(c, pr, -1, opts...)
	// A response that ended early leaves the writer blocked on the pipe.
	pr.CloseWithError(errZipAbandoned)
	<-done
	return err
}

// checkReadable opens path and closes it again, so a Track that can't be
// read fails the request before the zip starts.
func checkReadable(path string) error {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return missingTrack()
	}
	if err != nil {
		return errors.WithStack(err)
	}
	return errors.WithStack(f.Close())
}

// writeTrackZip writes a zip of tracks to w, opening each in turn.
func writeTrackZip(w io.Writer, tracks []zipTrack, modTimes []time.Time) error {
	zw := zip.NewWriter(w)
	for i, track := range tracks {
		entry, err := zw.CreateHeader(&zip.FileHeader{Name: track.name, Method: zip.Store, Modified: modTimes[i]})
		if err != nil {
			return errors.WithStack(err)
		}
		if err := copyTrack(entry, track.path); err != nil {
			return err
		}
	}
	return errors.WithStack(zw.Close())
}

// copyTrack copies the Track at path to w.
func copyTrack(w io.Writer, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return errors.WithStack(err)
	}
	defer f.Close()
	if _, err := io.Copy(w, f); err != nil {
		return errors.Wrapf(err, "failed to add %s to the zip", path)
	}
	return nil
}
