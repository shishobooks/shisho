package plugins

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// These tests call shisho.archive.extract, listEntries, and readEntry from
// plugin code, as a converter does, on ZIPs the tests write and the committed
// RAR fixtures (internal/testgen/testdata/rar).

// comicEntries is what listEntries returns for each fixture comic.
var comicEntries = []map[string]any{
	{"path": "ComicInfo.xml", "isDirectory": false},
	{"path": "Chapter 1/001.png", "isDirectory": false},
	{"path": "Chapter 2/002.png", "isDirectory": false},
	{"path": "Chapter 1", "isDirectory": true},
	{"path": "Chapter 2", "isDirectory": true},
}

// writeFixtureZIP writes a ZIP with the fixture comic's entries, in the order
// the RAR fixtures hold them.
func writeFixtureZIP(t *testing.T, dir, name string) string {
	t.Helper()
	rar := filepath.Join(t.TempDir(), "comic.rar")
	require.NoError(t, os.WriteFile(rar, testgen.RARFixtureBytes(t, testgen.RAR5Comic), 0o644))
	out := filepath.Join(dir, name)
	f, err := os.Create(out)
	require.NoError(t, err)
	w := zip.NewWriter(f)
	for _, name := range []string{testgen.RARFixtureComicInfo, testgen.RARFixtureFirstPage, testgen.RARFixtureSecondPage} {
		var data []byte
		require.NoError(t, readArchiveEntry(rar, name, defaultArchiveLimits, writerFunc(func(p []byte) { data = append(data, p...) })))
		fw, err := w.Create(name)
		require.NoError(t, err)
		_, err = fw.Write(data)
		require.NoError(t, err)
	}
	for _, dir := range []string{"Chapter 1/", "Chapter 2/"} {
		_, err := w.Create(dir)
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	require.NoError(t, f.Close())
	return out
}

type writerFunc func(p []byte)

func (f writerFunc) Write(p []byte) (int, error) { f(p); return len(p), nil }

// archiveRuntime returns a runtime whose plugin may read and write dir.
func archiveRuntime(t *testing.T, dir string) *Runtime {
	t.Helper()
	return newFSTestRuntime(t, NewFSContext(t.TempDir(), "", []string{dir}, nil))
}

// runJSON runs code, which must evaluate to a value JSON can hold, and
// returns it decoded.
func runJSON(t *testing.T, rt *Runtime, code string) any {
	t.Helper()
	v, err := rt.vm.RunString("JSON.stringify(" + code + ")")
	require.NoError(t, err)
	var out any
	require.NoError(t, json.Unmarshal([]byte(v.String()), &out))
	return out
}

// archiveErrorCode runs code, which must throw, and returns the thrown
// error's code and message.
func archiveErrorCode(t *testing.T, rt *Runtime, code string) (string, string) {
	t.Helper()
	v, err := rt.vm.RunString(`(function() {
  try { ` + code + `; return { threw: false }; }
  catch (e) { return { threw: true, code: e.code, message: e.message, isError: e instanceof Error }; }
})()`)
	require.NoError(t, err)
	obj := v.Export().(map[string]any)
	require.Equal(t, true, obj["threw"], "expected %s to throw", code)
	assert.Equal(t, true, obj["isError"])
	codeVal, _ := obj["code"].(string)
	return codeVal, obj["message"].(string)
}

func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestArchive_ReadsEachFormat(t *testing.T) {
	t.Parallel()
	formats := map[string]func(t *testing.T, dir string) string{
		"zip": func(t *testing.T, dir string) string { return writeFixtureZIP(t, dir, "comic.cbz") },
		"rar4": func(t *testing.T, dir string) string {
			return testgen.WriteRARFixture(t, testgen.RAR4Comic, dir, "comic.cbr")
		},
		"rar5": func(t *testing.T, dir string) string {
			return testgen.WriteRARFixture(t, testgen.RAR5Comic, dir, "comic.cbr")
		},
		"solid": func(t *testing.T, dir string) string {
			return testgen.WriteRARFixture(t, testgen.RARSolidComic, dir, "comic.cbr")
		},
		// The format comes from the contents, not the extension.
		"rar named cbz": func(t *testing.T, dir string) string {
			return testgen.WriteRARFixture(t, testgen.RAR5Comic, dir, "comic.cbz")
		},
	}
	// Every format holds the same pages.
	var wantPage []byte
	require.NoError(t, readArchiveEntry(testgen.WriteRARFixture(t, testgen.RAR5Comic, t.TempDir(), "comic.cbr"),
		testgen.RARFixtureSecondPage, defaultArchiveLimits, writerFunc(func(p []byte) { wantPage = append(wantPage, p...) })))
	for name, write := range formats {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			archive := write(t, dir)
			rt := archiveRuntime(t, dir)

			entries := runJSON(t, rt, `shisho.archive.listEntries(`+jsString(archive)+`).map(function(e) { return { path: e.path, isDirectory: e.isDirectory }; })`)
			want := make([]any, len(comicEntries))
			for i, e := range comicEntries {
				want[i] = e
			}
			assert.ElementsMatch(t, want, entries)

			info := runJSON(t, rt, `String.fromCharCode.apply(null, new Uint8Array(shisho.archive.readEntry(`+jsString(archive)+`, "ComicInfo.xml")))`)
			assert.Equal(t, "<ComicInfo><Title>Fixture Comic</Title></ComicInfo>\n", info)

			dest := filepath.Join(dir, "out")
			_, err := rt.vm.RunString(`shisho.archive.extract(` + jsString(archive) + `, ` + jsString(dest) + `)`)
			require.NoError(t, err)
			var files []string
			require.NoError(t, filepath.WalkDir(dest, func(path string, d fs.DirEntry, err error) error {
				require.NoError(t, err)
				rel, _ := filepath.Rel(dest, path)
				if d.IsDir() {
					rel += "/"
				}
				files = append(files, rel)
				return nil
			}))
			assert.ElementsMatch(t, []string{"./", "ComicInfo.xml", "Chapter 1/", "Chapter 1/001.png", "Chapter 2/", "Chapter 2/002.png"}, files)
			page, err := os.ReadFile(filepath.Join(dest, "Chapter 2", "002.png"))
			require.NoError(t, err)
			assert.Equal(t, wantPage, page)
		})
	}
}

func TestArchive_ListEntriesReportsSizes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	archive := testgen.WriteRARFixture(t, testgen.RAR5Comic, dir, "comic.cbr")
	rt := archiveRuntime(t, dir)
	sizes := runJSON(t, rt, `shisho.archive.listEntries(`+jsString(archive)+`).filter(function(e) { return e.path === "ComicInfo.xml"; }).map(function(e) { return e.size; })`)
	assert.Equal(t, []any{float64(len("<ComicInfo><Title>Fixture Comic</Title></ComicInfo>\n"))}, sizes)
}

func TestArchive_ErrorCodes(t *testing.T) {
	t.Parallel()
	truncated := func(name string) func(t *testing.T, dir string) string {
		return func(t *testing.T, dir string) string {
			data := testgen.RARFixtureBytes(t, name)
			path := filepath.Join(dir, "damaged.cbr")
			require.NoError(t, os.WriteFile(path, data[:len(data)*2/3], 0o644))
			return path
		}
	}
	fixture := func(name string) func(t *testing.T, dir string) string {
		return func(t *testing.T, dir string) string { return testgen.WriteRARFixture(t, name, dir, "comic.cbr") }
	}
	written := func(content string) func(t *testing.T, dir string) string {
		return func(t *testing.T, dir string) string {
			path := filepath.Join(dir, "comic.cbr")
			require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
			return path
		}
	}
	tests := []struct {
		name    string
		archive func(t *testing.T, dir string) string
		call    string
		code    string
	}{
		{"unknown file", written("just some text, not an archive"), "extract", archiveErrUnsupported},
		{"empty file", written(""), "listEntries", archiveErrUnsupported},
		{"encrypted contents on extract", fixture(testgen.RAREncryptedComic), "extract", archiveErrPassword},
		{"encrypted contents on read", fixture(testgen.RAREncryptedComic), "readEntry", archiveErrPassword},
		{"encrypted names on list", fixture(testgen.RAREncryptedHeaders), "listEntries", archiveErrPassword},
		{"first of several parts", fixture(testgen.RARMultiPartFirst), "listEntries", archiveErrMultiPart},
		{"second of several parts", fixture(testgen.RARMultiPartSecond), "extract", archiveErrMultiPart},
		{"split ZIP", written("PK\x07\x08PK\x03\x04"), "listEntries", archiveErrMultiPart},
		{"RAR 5 cut short", truncated(testgen.RAR5Comic), "extract", archiveErrDamaged},
		{"RAR 4 cut short", truncated(testgen.RAR4Comic), "extract", archiveErrDamaged},
		{"solid RAR cut short", truncated(testgen.RARSolidComic), "extract", archiveErrDamaged},
		{"ZIP cut short", func(t *testing.T, dir string) string {
			path := writeFixtureZIP(t, dir, "comic.cbz")
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(path, data[:len(data)/2], 0o644))
			return path
		}, "listEntries", archiveErrDamaged},
		{"ZIP page that fails its checksum on extract", corruptZIPPage, "extract", archiveErrDamaged},
		{"ZIP entry that points past the end", func(t *testing.T, dir string) string {
			path := filepath.Join(dir, "comic.cbz")
			writeZIPEntries(t, path, map[string][]byte{testgen.RARFixtureSecondPage: []byte("page")})
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			// The central directory entry's local header offset.
			at := bytes.Index(data, []byte("PK\x01\x02"))
			require.Positive(t, at)
			binary.LittleEndian.PutUint32(data[at+42:], uint32(len(data)+100))
			require.NoError(t, os.WriteFile(path, data, 0o644))
			return path
		}, "readEntry", archiveErrDamaged},
		{"ZIP page that fails its checksum on read", corruptZIPPage, "readEntry", archiveErrDamaged},
		{"ZIP compressed with a method Shisho lacks", func(t *testing.T, dir string) string {
			path := filepath.Join(dir, "comic.cbz")
			f, err := os.Create(path)
			require.NoError(t, err)
			w := zip.NewWriter(f)
			// 12 is bzip2.
			fw, err := w.CreateRaw(&zip.FileHeader{Name: "001.png", Method: 12, CompressedSize64: 4, UncompressedSize64: 4})
			require.NoError(t, err)
			_, err = fw.Write([]byte("BZh9"))
			require.NoError(t, err)
			require.NoError(t, w.Close())
			require.NoError(t, f.Close())
			return path
		}, "extract", archiveErrUnsupported},
		{"missing entry", fixture(testgen.RAR5Comic), "readEntry", archiveErrEntryNotFound},
		{"missing ZIP entry", func(t *testing.T, dir string) string { return writeFixtureZIP(t, dir, "comic.cbz") }, "readEntry", archiveErrEntryNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			archive := tt.archive(t, dir)
			rt := archiveRuntime(t, dir)
			var call string
			switch tt.call {
			case "extract":
				call = `shisho.archive.extract(` + jsString(archive) + `, ` + jsString(filepath.Join(dir, "out")) + `)`
			case "listEntries":
				call = `shisho.archive.listEntries(` + jsString(archive) + `)`
			case "readEntry":
				entry := testgen.RARFixtureSecondPage
				if tt.code == archiveErrEntryNotFound {
					entry = "Chapter 3/003.png"
				}
				call = `shisho.archive.readEntry(` + jsString(archive) + `, ` + jsString(entry) + `)`
			}
			code, msg := archiveErrorCode(t, rt, call)
			assert.Equal(t, tt.code, code, msg)
			assert.Contains(t, msg, "shisho.archive."+tt.call+": ")
		})
	}
}

// corruptZIPPage writes a ZIP whose directory is intact but whose second
// page's stored bytes were changed, so it fails its checksum when read.
func corruptZIPPage(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "comic.cbz")
	page := []byte("page bytes that a bad disk changed")
	writeZIPEntries(t, path, map[string][]byte{testgen.RARFixtureSecondPage: page})
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	at := bytes.Index(data, page)
	require.Positive(t, at)
	data[at] ^= 0xff
	require.NoError(t, os.WriteFile(path, data, 0o644))
	return path
}

// writeZIPEntries writes a ZIP at path holding each file, stored without
// compression, in the order of names.
func writeZIPEntries(t *testing.T, path string, files map[string][]byte, names ...string) {
	t.Helper()
	if len(names) == 0 {
		for name := range files {
			names = append(names, name)
		}
	}
	f, err := os.Create(path)
	require.NoError(t, err)
	w := zip.NewWriter(f)
	for _, name := range names {
		fw, err := w.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		require.NoError(t, err)
		_, err = fw.Write(files[name])
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	require.NoError(t, f.Close())
}

// A password-protected RAR whose names are readable still lists, so a
// plugin can say what's in it.
func TestArchive_ListsEncryptedContents(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	archive := testgen.WriteRARFixture(t, testgen.RAREncryptedComic, dir, "comic.cbr")
	rt := archiveRuntime(t, dir)
	count := runJSON(t, rt, `shisho.archive.listEntries(`+jsString(archive)+`).length`)
	assert.InDelta(t, float64(len(comicEntries)), count, 0)
}

func TestArchive_RefusesUnsafeEntries(t *testing.T) {
	t.Parallel()
	zipWith := func(header *zip.FileHeader, content string) func(t *testing.T, dir string) string {
		return func(t *testing.T, dir string) string {
			path := filepath.Join(dir, "unsafe.cbz")
			f, err := os.Create(path)
			require.NoError(t, err)
			w := zip.NewWriter(f)
			fw, err := w.CreateHeader(header)
			require.NoError(t, err)
			_, err = fw.Write([]byte(content))
			require.NoError(t, err)
			require.NoError(t, w.Close())
			require.NoError(t, f.Close())
			return path
		}
	}
	link := &zip.FileHeader{Name: "link.png", Method: zip.Store}
	link.SetMode(fs.ModeSymlink | 0o777)
	tests := []struct {
		name    string
		archive func(t *testing.T, dir string) string
	}{
		{"ZIP entry leaving the folder", zipWith(&zip.FileHeader{Name: "../../escaped.png"}, "x")},
		{"ZIP entry with a .. inside", zipWith(&zip.FileHeader{Name: "a/../../escaped.png"}, "x")},
		{"ZIP entry with an absolute path", zipWith(&zip.FileHeader{Name: "/tmp/escaped.png"}, "x")},
		{"ZIP entry with a Windows path", zipWith(&zip.FileHeader{Name: "..\\escaped.png"}, "x")},
		{"ZIP symlink", zipWith(link, "/etc/hosts")},
		{"RAR entry leaving the folder", func(t *testing.T, dir string) string {
			return testgen.WriteRARFixture(t, testgen.RARTraversal, dir, "unsafe.cbr")
		}},
		{"RAR symlink", func(t *testing.T, dir string) string {
			return testgen.WriteRARFixture(t, testgen.RARSymlink, dir, "unsafe.cbr")
		}},
		// Two pages of one name would leave one page where the archive has
		// two.
		{"two ZIP entries of one name", func(t *testing.T, dir string) string {
			path := filepath.Join(dir, "unsafe.cbz")
			writeZIPEntries(t, path, map[string][]byte{"001.png": []byte("first")}, "001.png", "001.png")
			return path
		}},
		{"a ZIP file and folder of one name", func(t *testing.T, dir string) string {
			path := filepath.Join(dir, "unsafe.cbz")
			writeZIPEntries(t, path, map[string][]byte{"pages": []byte("x"), "pages/001.png": []byte("y")}, "pages", "pages/001.png")
			return path
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			archive := tt.archive(t, dir)
			dest := filepath.Join(dir, "deep", "out")
			rt := archiveRuntime(t, dir)
			code, msg := archiveErrorCode(t, rt, `shisho.archive.extract(`+jsString(archive)+`, `+jsString(dest)+`)`)
			assert.Equal(t, archiveErrUnsafeEntry, code, msg)
			_, err := os.Lstat(filepath.Join(dir, "escaped.png"))
			assert.True(t, os.IsNotExist(err), "nothing is written outside the destination")
			_, err = os.Lstat(filepath.Join(dest, "link.png"))
			assert.True(t, os.IsNotExist(err), "no link is written")
		})
	}

	// A link already in the destination, as a plugin with broad file access
	// might extract into a library folder holding one, doesn't lead out.
	t.Run("link already in the destination", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		outside := t.TempDir()
		archive := writeFixtureZIP(t, dir, "comic.cbz")
		dest := filepath.Join(dir, "out")
		require.NoError(t, os.MkdirAll(dest, 0o755))
		require.NoError(t, os.Symlink(outside, filepath.Join(dest, "Chapter 1")))
		rt := archiveRuntime(t, dir)
		code, msg := archiveErrorCode(t, rt, `shisho.archive.extract(`+jsString(archive)+`, `+jsString(dest)+`)`)
		assert.Equal(t, archiveErrUnsafeEntry, code, msg)
		left, err := os.ReadDir(outside)
		require.NoError(t, err)
		assert.Empty(t, left, "nothing is written through the link")
	})

	// A file already in the destination, here a hard link to one outside
	// it, isn't written through or replaced.
	t.Run("file already in the destination", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		outside := filepath.Join(t.TempDir(), "keep.txt")
		require.NoError(t, os.WriteFile(outside, []byte("keep"), 0o644))
		archive := writeFixtureZIP(t, dir, "comic.cbz")
		dest := filepath.Join(dir, "out")
		require.NoError(t, os.MkdirAll(dest, 0o755))
		require.NoError(t, os.Link(outside, filepath.Join(dest, "ComicInfo.xml")))
		rt := archiveRuntime(t, dir)
		code, msg := archiveErrorCode(t, rt, `shisho.archive.extract(`+jsString(archive)+`, `+jsString(dest)+`)`)
		assert.Equal(t, archiveErrUnsafeEntry, code, msg)
		kept, err := os.ReadFile(outside)
		require.NoError(t, err)
		assert.Equal(t, "keep", string(kept))
	})

	t.Run("reading a link", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		archive := testgen.WriteRARFixture(t, testgen.RARSymlink, dir, "unsafe.cbr")
		rt := archiveRuntime(t, dir)
		code, msg := archiveErrorCode(t, rt, `shisho.archive.readEntry(`+jsString(archive)+`, "link.png")`)
		assert.Equal(t, archiveErrUnsafeEntry, code, msg)
	})
}

func TestArchive_PathAccess(t *testing.T) {
	t.Parallel()
	allowed := t.TempDir()
	elsewhere := t.TempDir()
	inside := testgen.WriteRARFixture(t, testgen.RAR5Comic, allowed, "comic.cbr")
	outside := testgen.WriteRARFixture(t, testgen.RAR5Comic, elsewhere, "comic.cbr")
	rt := archiveRuntime(t, allowed)
	tests := []struct{ name, call, message string }{
		{"extract from outside", `shisho.archive.extract(` + jsString(outside) + `, ` + jsString(filepath.Join(allowed, "out")) + `)`, "read access denied"},
		{"extract to outside", `shisho.archive.extract(` + jsString(inside) + `, ` + jsString(filepath.Join(elsewhere, "out")) + `)`, "write access denied"},
		{"list outside", `shisho.archive.listEntries(` + jsString(outside) + `)`, "read access denied"},
		{"read outside", `shisho.archive.readEntry(` + jsString(outside) + `, "ComicInfo.xml")`, "read access denied"},
		{"detect outside", `shisho.fs.detectMimeType(` + jsString(outside) + `)`, "read access denied"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := rt.vm.RunString(tt.call)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.message)
		})
	}
	_, err := os.Stat(filepath.Join(elsewhere, "out"))
	assert.True(t, os.IsNotExist(err))
}

func TestArchive_Limits(t *testing.T) {
	t.Parallel()
	big := func(t *testing.T, dir string) string {
		path := filepath.Join(dir, "big.cbz")
		f, err := os.Create(path)
		require.NoError(t, err)
		w := zip.NewWriter(f)
		for i := range 3 {
			fw, err := w.Create(fmt.Sprintf("%03d.png", i))
			require.NoError(t, err)
			_, err = fw.Write(make([]byte, 1000))
			require.NoError(t, err)
		}
		require.NoError(t, w.Close())
		require.NoError(t, f.Close())
		return path
	}
	rar := func(t *testing.T, dir string) string {
		return testgen.WriteRARFixture(t, testgen.RAR5Comic, dir, "comic.cbr")
	}
	tests := []struct {
		name    string
		archive func(t *testing.T, dir string) string
		limits  func(l *archiveLimits)
		op      string
	}{
		{"ZIP entry", big, func(l *archiveLimits) { l.MaxEntrySize = 999 }, archiveOpExtract},
		{"ZIP entry read", big, func(l *archiveLimits) { l.MaxEntrySize = 999 }, archiveOpRead},
		{"ZIP total", big, func(l *archiveLimits) { l.MaxTotalSize = 2500 }, archiveOpExtract},
		{"ZIP entry count", big, func(l *archiveLimits) { l.MaxEntries = 2 }, archiveOpList},
		{"RAR entry", rar, func(l *archiveLimits) { l.MaxEntrySize = 60 }, archiveOpExtract},
		{"RAR total", rar, func(l *archiveLimits) { l.MaxTotalSize = 100 }, archiveOpExtract},
		{"RAR entry count", rar, func(l *archiveLimits) { l.MaxEntries = 4 }, archiveOpList},
		{"RAR dictionary", rar, func(l *archiveLimits) { l.MaxDictionarySize = 1 }, archiveOpExtract},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			archive := tt.archive(t, dir)
			limits := defaultArchiveLimits
			tt.limits(&limits)
			req := archiveRequest{Op: tt.op, Archive: archive, Dest: filepath.Join(dir, "out"), Entry: "001.png", Limits: limits}
			_, _, err := callArchiveHelper(context.Background(), req, nil)
			var ae *archiveError
			require.ErrorAs(t, err, &ae)
			assert.Equal(t, archiveErrTooLarge, ae.Code, ae.Message)

			// Within the limits, the same call works, into a fresh folder.
			req.Limits = defaultArchiveLimits
			req.Dest = filepath.Join(dir, "out2")
			if tt.op == archiveOpRead {
				req.Entry = "000.png"
			}
			_, _, err = callArchiveHelper(context.Background(), req, nil)
			require.NoError(t, err)
		})
	}
}

// A panic in a decoder is reported as a damaged archive.
func TestArchive_PanicIsDamaged(t *testing.T) {
	t.Parallel()
	resp, data := func() (resp archiveResponse, data []byte) {
		defer recoverArchivePanic(&resp, &data)
		panic("decoder bug")
	}()
	require.NotNil(t, resp.Error)
	assert.Equal(t, archiveErrDamaged, resp.Error.Code)
	assert.Contains(t, resp.Error.Message, "decoder bug")
	assert.Nil(t, data)
}

// A helper that dies without answering, as one does when the decoder runs
// out of memory, is a damaged archive, not a server error. The server log
// says which plugin's call it was.
func TestArchive_HelperThatDiesIsDamaged(t *testing.T) {
	t.Setenv("LOG_LEVEL", "info")
	var out bytes.Buffer
	previous := logger.Output()
	logger.SetOutput(&out)
	t.Cleanup(func() { logger.SetOutput(previous) })

	dir := t.TempDir()
	archive := testgen.WriteRARFixture(t, testgen.RAR5Comic, dir, "comic.cbr")
	archiveHelperStarted = func(pid int) { _ = syscall.Kill(pid, syscall.SIGKILL) }
	t.Cleanup(func() { archiveHelperStarted = nil })
	_, _, err := callArchiveHelper(context.Background(), archiveRequest{Op: archiveOpList, Archive: archive, Limits: defaultArchiveLimits}, LogData("shisho", "cbr-converter"))
	var ae *archiveError
	require.ErrorAs(t, err, &ae)
	assert.Equal(t, archiveErrDamaged, ae.Code)

	var found bool
	for _, raw := range bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n")) {
		var line struct {
			Message string         `json:"message"`
			Data    map[string]any `json:"data"`
		}
		if json.Unmarshal(raw, &line) != nil || line.Message != "archive helper failed" {
			continue
		}
		found = true
		assert.Equal(t, "cbr-converter", line.Data["plugin"])
		assert.Equal(t, "shisho", line.Data["plugin_scope"])
		assert.Equal(t, archive, line.Data["archive"])
	}
	assert.True(t, found, "the failure reached the server log: %s", out.String())
}

// An archive that never finishes decoding, here a pipe that sends a RAR
// signature and then nothing, stops with the hook, and its helper is gone.
func TestArchive_StopsWithItsHook(t *testing.T) {
	dir := t.TempDir()
	fifo := stalledPipe(t, dir, rar5Magic)

	// The hook ends once the helper has had time to start waiting on the
	// pipe, not on a timer that could fire before the helper starts.
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	var pid int
	archiveHelperStarted = func(p int) {
		pid = p
		time.AfterFunc(200*time.Millisecond, cancel)
	}
	t.Cleanup(func() { archiveHelperStarted = nil })

	rt := archiveRuntime(t, dir)
	rt.hookCtx = ctx
	start := time.Now()
	_, err := rt.vm.RunString(`shisho.archive.listEntries(` + jsString(fifo) + `); "finished"`)
	var interrupted *goja.InterruptedError
	require.ErrorAs(t, err, &interrupted)
	assert.Less(t, time.Since(start), 10*time.Second)
	require.NotZero(t, pid)
	require.Eventually(t, func() bool {
		return syscall.Kill(pid, 0) != nil
	}, 5*time.Second, 50*time.Millisecond, "the helper is killed")
}

// stalledPipe makes a pipe in dir that sends data and then nothing. The test
// holds it open for writing, so opening it never blocks and a reader waits
// for more until the test ends.
func stalledPipe(t *testing.T, dir string, data []byte) string {
	t.Helper()
	fifo := filepath.Join(dir, "stalled.cbr")
	require.NoError(t, syscall.Mkfifo(fifo, 0o644))
	w, err := os.OpenFile(fifo, os.O_RDWR, 0)
	require.NoError(t, err)
	t.Cleanup(func() { _ = w.Close() })
	_, err = w.Write(data)
	require.NoError(t, err)
	return fifo
}

func TestFS_DetectMimeType(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	rar := testgen.WriteRARFixture(t, testgen.RAR5Comic, dir, "comic.cbz")
	rar4 := testgen.WriteRARFixture(t, testgen.RAR4Comic, dir, "comic4.cbz")
	zipPath := writeFixtureZIP(t, dir, "comic.cbr")
	text := filepath.Join(dir, "notes.cbz")
	require.NoError(t, os.WriteFile(text, []byte("hello"), 0o644))
	rt := archiveRuntime(t, dir)

	for path, want := range map[string]string{
		rar:     "application/vnd.rar",
		rar4:    "application/vnd.rar",
		zipPath: "application/zip",
		text:    "text/plain; charset=utf-8",
	} {
		got, err := rt.vm.RunString(`shisho.fs.detectMimeType(` + jsString(path) + `)`)
		require.NoError(t, err)
		assert.Equal(t, want, got.String(), filepath.Base(path))
	}

	// A pipe isn't read, as reading it could wait forever.
	fifo := filepath.Join(dir, "pipe.cbr")
	require.NoError(t, syscall.Mkfifo(fifo, 0o644))
	_, err := rt.vm.RunString(`shisho.fs.detectMimeType(` + jsString(fifo) + `)`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "is not a file")

	_, err = rt.vm.RunString(`shisho.fs.detectMimeType(` + jsString(filepath.Join(dir, "missing.cbr")) + `)`)
	require.Error(t, err)
}
