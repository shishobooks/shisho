package downloadcache

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/robinjoseph08/golib/pointerutil"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/shishobooks/shisho/pkg/mp4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeSilentMP3 writes about a second of silent MP3 audio, which the MP3 parser
// accepts without an encoder, to dir/name and returns its path.
func writeSilentMP3(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, testgen.SilentMP3(30), 0o600))
	return path
}

// newTrackCache returns a cache in a new directory under tmpDir.
func newTrackCache(t *testing.T, tmpDir string) *Cache {
	t.Helper()
	cacheDir := filepath.Join(tmpDir, "cache")
	require.NoError(t, os.MkdirAll(cacheDir, 0o755))
	cache := NewCache(cacheDir, 1<<30)
	t.Cleanup(cache.Wait)
	return cache
}

// Hold the first write until Open attaches its reader. Otherwise a small
// Track can already be a cache hit, which has a Path instead of a Body.
type pausedPartial struct {
	partialFile
	attached <-chan struct{}
}

func (p pausedPartial) Write(data []byte) (int, error) {
	<-p.attached
	return p.partialFile.Write(data)
}

func openTrackStream(t *testing.T, cache *Cache, book *models.Book, file *models.File) *Generated {
	t.Helper()
	attached := make(chan struct{})
	defer close(attached)
	cache.createPartial = func(dir string) (partialFile, error) {
		f, err := createPartial(dir)
		if err != nil {
			return nil, err
		}
		return pausedPartial{f, attached}, nil
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	generated, err := cache.Open(ctx, book, file, file.FileType)
	require.NoError(t, err)
	require.NotNil(t, generated.Body, "the first download streams while the file builds")
	return generated
}

func tracksOf(fileType string, paths ...string) *models.File {
	file := &models.File{ID: 9, FileType: fileType, FileRole: models.FileRoleMain, Filepath: paths[0]}
	for i, path := range paths {
		file.Tracks = append(file.Tracks, &models.FileTrack{SortOrder: i + 1, Filepath: path, DurationSeconds: 1})
	}
	return file
}

// An MP3 File of several Tracks is a zip of them, streamed while it builds
// and named .zip, and cached for the next download.
func TestCache_MultiTrackMP3IsACachedZip(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()
	cache := newTrackCache(t, tmpDir)
	file := tracksOf(models.FileTypeMP3,
		writeSilentMP3(t, tmpDir, "CD1/01.mp3"),
		writeSilentMP3(t, tmpDir, "CD2/01.mp3"),
	)
	book := &models.Book{Title: "Tracks"}
	ctx := context.Background()

	generated := openTrackStream(t, cache, book, file)
	assert.Equal(t, "Tracks.zip", generated.Filename)
	assert.Equal(t, int64(-1), generated.Size, "a zip's size isn't known up front")
	body := readGenerated(t, generated)
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	require.NoError(t, err)
	require.Len(t, zr.File, 2)
	assert.Equal(t, "01 - Tracks.mp3", zr.File[0].Name)
	assert.Equal(t, "02 - Tracks.mp3", zr.File[1].Name)

	cache.Wait()
	again, err := cache.Open(ctx, book, file, models.FileTypeMP3)
	require.NoError(t, err)
	require.NotEmpty(t, again.Path, "the next download comes from the cache")
	cached, err := os.ReadFile(again.Path)
	require.NoError(t, err)
	assert.Equal(t, body, cached)

	// A Track added later changes what the zip holds.
	file.Tracks = append(file.Tracks, &models.FileTrack{SortOrder: 3, Filepath: writeSilentMP3(t, tmpDir, "CD2/02.mp3"), DurationSeconds: 1})
	path, _, err := cache.GetOrGenerate(ctx, book, file, models.FileTypeMP3)
	require.NoError(t, err)
	rebuilt, err := os.ReadFile(path)
	require.NoError(t, err)
	zr, err = zip.NewReader(bytes.NewReader(rebuilt), int64(len(rebuilt)))
	require.NoError(t, err)
	assert.Len(t, zr.File, 3, "a Track change rebuilds the cached zip")
}

// A single-Track MP3 is a retagged .mp3 sent with its size.
func TestCache_SingleTrackMP3HasItsSize(t *testing.T) {
	t.Parallel()
	tmpDir := t.TempDir()
	cache := newTrackCache(t, tmpDir)
	file := tracksOf(models.FileTypeMP3, writeSilentMP3(t, tmpDir, "book.mp3"))

	generated := openTrackStream(t, cache, &models.Book{Title: "One"}, file)
	assert.Equal(t, "One.mp3", generated.Filename)
	body := readGenerated(t, generated)
	assert.Equal(t, int64(len(body)), generated.Size, "the first download carries Content-Length")
}

// An M4B File of several Tracks is one joined .m4b, streamed while it is
// joined and then cached.
func TestCache_MultiTrackM4BIsJoined(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	tmpDir := t.TempDir()
	cache := newTrackCache(t, tmpDir)
	codec := "aac"
	var paths []string
	for _, name := range []string{"Part 1.m4b", "Part 2.m4b"} {
		paths = append(paths, testgen.GenerateM4B(t, tmpDir, name, testgen.M4BOptions{Duration: 2, SampleRate: 44100, Channels: 1}))
	}
	file := tracksOf(models.FileTypeM4B, paths...)
	for _, track := range file.Tracks {
		track.Codec, track.SampleRateHz, track.Channels = &codec, pointerutil.Int(44100), pointerutil.Int(1)
	}

	ctx, book := context.Background(), &models.Book{Title: "Joined"}

	head, err := cache.Head(ctx, book, file, models.FileTypeM4B)
	require.NoError(t, err)
	assert.Equal(t, int64(-1), head.Size)
	cache.Wait()
	head, err = cache.Head(ctx, book, file, models.FileTypeM4B)
	require.NoError(t, err)
	assert.Empty(t, head.Path, "HEAD joins nothing")

	generated := openTrackStream(t, cache, book, file)
	assert.Equal(t, "Joined.m4b", generated.Filename)
	body := readGenerated(t, generated)

	path, _, err := cache.GetOrGenerate(ctx, book, file, models.FileTypeM4B)
	require.NoError(t, err)
	cached, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, body, cached)
	meta, err := mp4.ParseFull(path)
	require.NoError(t, err)
	assert.Equal(t, "Joined", meta.Title)
	assert.InDelta(t, 4, meta.Duration.Seconds(), 0.3)
}
