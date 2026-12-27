package main

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUploadSamplesHoldEveryCaseToTry(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	library := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(library, "Paper Compass"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(library, "Paper Compass", "novel.epub"), []byte("the seeded file"), 0o600))
	require.NoError(t, writeUploadSamples(context.Background(), dir, library, 2<<20))

	var files []string
	sizes := map[string]int64{}
	require.NoError(t, filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		info, _ := d.Info()
		files = append(files, rel)
		sizes[rel] = info.Size()
		return nil
	}))
	for _, want := range []string{
		"Unrelated ebooks/The Salt Road.epub",
		"Two formats/EPUB/The Quiet Orchard.epub",
		"Two formats/PDF/The Quiet Orchard.pdf",
		"Comics/Starling Vol. 1.cbz",
		"Large/The Long Voyage.epub",
		"Can't be added/Locked.epub",
		"Can't be added/Damaged.epub",
		"Can't be added/Old Book.lit",
		"Can't be added/.hidden.epub",
		"With a map and notes/The Tide Atlas.epub",
		"With a map and notes/Map.pdf",
		"With a map and notes/Notes.lit",
		"To convert/Harbor Lights.qaw",
		"Already in a library/Orchard Ledger.epub",
		"Already in a library/Paper Compass.epub",
		"Audiobooks/Glass Harbor/Glass Harbor.epub",
		"Audiobooks/Glass Harbor/08 Glass Harbor.mp3",
		"Audiobooks/Two Rivers/Disc 1/Track 01.mp3",
		"Audiobooks/Two Rivers/Disc 2/Track 01.mp3",
		"Audiobooks/The Quiet Hours/Midnight.mp3",
		"Audiobooks/One narrator/North Wind 1.mp3",
		"Audiobooks/One narrator/South Wind 2.mp3",
		"Audiobooks/Single M4B/Low Fog.m4b",
		"Audiobooks/Missing disc/Ember Coast/CD2/01 The Crossing Fire.mp3",
	} {
		assert.Contains(t, files, want)
	}
	assert.Greater(t, sizes["Large/The Long Voyage.epub"], int64(2<<20))
	copied, err := os.ReadFile(filepath.Join(dir, "Already in a library", "Paper Compass.epub"))
	require.NoError(t, err)
	assert.Equal(t, "the seeded file", string(copied))
}

func TestUploadSamplesCopyNothingWithoutASeededLibrary(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, writeUploadSamples(context.Background(), dir, "", 1<<10))
	assert.NoFileExists(t, filepath.Join(dir, "Already in a library", "Paper Compass.epub"))
	assert.FileExists(t, filepath.Join(dir, "Already in a library", "Orchard Ledger.epub"))
}

func TestQAConverterIsTheWorkersTestConverter(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	require.NoError(t, err)
	plugins := t.TempDir()
	require.NoError(t, writeQAConverter(root, plugins))

	want, err := os.ReadFile(filepath.Join(root, "pkg", "worker", "testdata", "plugins", "qa-wrap", "main.js"))
	require.NoError(t, err)
	got, err := os.ReadFile(filepath.Join(plugins, "local", "qa-wrap", "main.js"))
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got))
	manifest, err := os.ReadFile(filepath.Join(plugins, "local", "qa-wrap", "manifest.json"))
	require.NoError(t, err)
	assert.Contains(t, string(manifest), `"replacesSource": true`)
}

func TestBodyLimitProxyRefusesLargeBodiesAsNginxDoes(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = w.Write([]byte(r.Host + " " + r.Header.Get("X-Forwarded-Proto")))
	}))
	defer server.Close()
	p, err := startBodyLimitProxy(withLog(context.Background(), io.Discard), "127.0.0.1", server.URL, 1<<20)
	require.NoError(t, err)
	defer p.Close()

	send := func(size int) (int, string) {
		//nolint:noctx // A test's own loopback request.
		response, err := http.Post(p.URL+"/api/uploads/transfers/x", "application/offset+octet-stream", bytes.NewReader(make([]byte, size)))
		require.NoError(t, err)
		defer response.Body.Close()
		body, _ := io.ReadAll(response.Body)
		return response.StatusCode, string(body)
	}
	status, body := send(1 << 20)
	assert.Equal(t, http.StatusOK, status)
	// The browser's own address and scheme go on, as a proxy sends them.
	assert.Equal(t, p.URL[len("http://"):]+" http", body)

	status, _ = send(1<<20 + 1)
	assert.Equal(t, http.StatusRequestEntityTooLarge, status)
}
