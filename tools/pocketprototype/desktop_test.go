//go:build pocket

package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type screen struct {
	MetricsHits                                             int `json:"metrics_hits"`
	Section, Mode, Engine                                   string
	Sections, Tones, Hint, Stroke, Contrast, Density, Rules int
	FontHeap                                                int `json:"font_heap_peak"`

	Dictzip                        bool
	Part, Parts                    int
	Definition                     string
	Faces, Repairs                 int
	DictBytes                      int `json:"dict_index_bytes"`
	LookupUs                       int `json:"lookup_us"`
	Missing                        int `json:"missing_glyphs"`
	Spacing                        int
	Clock, View, Word              string
	Chapter, Chapters, Page, Pages int
	Anchor, First, End             int
	Seconds, Visits, Size          int
	LastPage                       int `json:"last_page"`
	LastPages                      int `json:"last_pages"`
	Cache                          int `json:"cache_disk_bytes"`
	Index                          int `json:"index_peak"`
	FrameBytes                     int `json:"frame_bytes"`
	Scratch                        int `json:"scratch_peak"`
	Finished, Sleeping, Pending    bool
	Retry                          int   `json:"retry_in"`
	Attempts                       int   `json:"attempts"`
	LastStart                      int64 `json:"last_start"`
	LastDuration                   int   `json:"last_duration"`
}

func drive(t *testing.T, dir, book, commands string, options ...string) []screen {
	t.Helper()
	args := []string{"--headless", "--file", book, "--state", dir, "--start", "1780200000"}
	cmd := exec.CommandContext(t.Context(), "../../tmp/pocket/reader", append(args, options...)...)
	cmd.Dir = "../../tmp/pocket"
	cmd.Stdin = strings.NewReader(commands + "\n")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
	var result []screen
	for _, line := range bytes.Split(bytes.TrimSpace(out), []byte("\n")) {
		var s screen
		require.NoError(t, json.Unmarshal(line, &s), "%s", line)
		result = append(result, s)
	}
	require.Len(t, result, strings.Count(commands, "\n")+1)
	return result
}

func TestReaderReflow(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := drive(t, dir, "fixture.epub", "seek 9246\nsize 32\nscreenshot\nsleep")
	for _, p := range s {
		require.Equal(t, 9246, p.Anchor)
		require.LessOrEqual(t, p.First, p.Anchor)
		require.Greater(t, p.End, p.Anchor)
		require.Zero(t, p.Visits)
	}
	require.NotEqual(t, s[0].Page, s[1].Page)
	require.Equal(t, 52992, s[2].FrameBytes)
	require.Positive(t, s[2].Scratch)
	require.LessOrEqual(t, s[2].Scratch, 256*1024)
	frame, err := os.ReadFile(filepath.Join(dir, "screen.pbm"))
	require.NoError(t, err)
	pixels, ok := bytes.CutPrefix(frame, []byte("P4\n552 768\n"))
	require.True(t, ok)
	require.Len(t, pixels, 52992)
	require.Greater(t, bytes.Count(pixels, []byte{0}), 1000)
	require.Less(t, bytes.Count(pixels, []byte{0}), 50000)
	again := drive(t, dir, "fixture.epub", "state\nsize 24")
	require.Equal(t, 32, again[0].Size)
	require.Equal(t, 9246, again[0].Anchor)
	require.Equal(t, s[0].Page, again[1].Page)
}

func TestReaderVisits(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := drive(t, dir, "fixture.epub", "wait 2\nnext\nwait 130\nnext\nwait 19\nprev\nwait 37\nsleep\nwait 7200\nsleep\nwake")
	require.True(t, s[7].Sleeping)
	require.False(t, s[10].Sleeping)
	require.Equal(t, 146, s[10].Seconds)
	require.Equal(t, 3, s[10].Visits)
	require.Equal(t, 2, s[10].Page)
	reopened := drive(t, dir, "fixture.epub", "wait 3\nsize 30\nwait 4\nsleep")
	require.Equal(t, 153, reopened[3].Seconds)
	require.Equal(t, 4, reopened[3].Visits)
	require.Equal(t, reopened[0].Page, reopened[3].LastPage)
	require.Equal(t, reopened[0].Pages, reopened[3].LastPages)
}

func TestReaderSpineAndFinish(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := drive(t, dir, "sample.epub", "last\nnext\nprev\nchapter 3\nlast\nnext\nprev")
	require.Equal(t, 3, s[0].Chapters)
	require.Equal(t, 2, s[1].Chapter)
	require.Equal(t, 1, s[2].Chapter)
	require.Equal(t, s[0].Page, s[2].Page)
	require.False(t, s[4].Finished)
	require.True(t, s[5].Finished)
	require.True(t, s[6].Finished)
	require.True(t, drive(t, dir, "sample.epub", "state")[0].Finished)
	require.False(t, drive(t, dir, "fixture.epub", "state")[0].Finished)
}

func TestReaderMemoryLimit(t *testing.T) {
	t.Parallel()
	cmd := exec.CommandContext(t.Context(), "../../tmp/pocket/reader", "--headless", "--file", "fixture.epub", "--state", t.TempDir(), "--scratch-kib", "8")
	cmd.Dir = "../../tmp/pocket"
	out, err := cmd.CombinedOutput()
	require.Error(t, err)
	require.Contains(t, string(out), "scratch")
}

func TestReaderSleepRetries(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := drive(t, dir, "fixture.epub", "sleep\nwake\nwait 37\nsleep\nwait 899\nwait 1\nwait 1800\nlow\nwait 7200\ncharged\nwait 3600\nack\nwait 86400")
	require.Zero(t, s[0].Retry)
	require.True(t, s[3].Pending)
	require.Equal(t, 900, s[3].Retry)
	require.Equal(t, 1, s[4].Retry)
	require.Equal(t, 1800, s[5].Retry)
	require.Equal(t, 3600, s[6].Retry)
	require.Zero(t, s[7].Retry)
	require.Equal(t, s[6].Attempts, s[8].Attempts)
	require.Equal(t, 7200, s[10].Retry)
	require.False(t, s[11].Pending)
	require.Zero(t, s[12].Retry)
	require.Equal(t, s[10].Attempts, s[12].Attempts)
	require.Equal(t, 37, s[12].Seconds)
	again := drive(t, dir, "fixture.epub", "state")
	require.False(t, again[0].Pending)
	require.Equal(t, int64(1780200000), again[0].LastStart)
	require.Equal(t, 37, again[0].LastDuration)
}

func TestReaderLimits(t *testing.T) {
	t.Parallel()
	s := drive(t, t.TempDir(), "fixture.epub", "wait 4\nnext\nwait 120\nsleep", "--retry-min", "0", "--idle", "60", "--minimum", "5", "--scratch-kib", "128")
	require.Zero(t, s[3].Retry)
	require.True(t, s[3].Pending)
	require.Equal(t, 60, s[3].Seconds)
	require.Equal(t, 1, s[3].Visits)
	require.LessOrEqual(t, s[3].Scratch, 128*1024)
}

func TestReaderBookIdentity(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a, err := os.ReadFile("../../tmp/pocket/fixture.epub")
	require.NoError(t, err)
	first := filepath.Join(dir, "copy.epub")
	require.NoError(t, os.WriteFile(first, a, 0600))
	drive(t, dir, first, "next\nwait 37\nsleep")
	// ZIP comment bytes do not affect any file's CRC.
	other := append(bytes.Clone(a), 0)
	other[len(other)-3] = 1
	other[len(other)-1] = 'a'
	require.NoError(t, os.WriteFile(first, other, 0600))
	drive(t, dir, first, "finish")
	other[len(other)-1] = 'b'
	require.NoError(t, os.WriteFile(first, other, 0600))
	require.False(t, drive(t, dir, first, "state")[0].Finished)
}

// A compressed chapter many times larger than the layout arena, followed by
// two image-only pages with the same text offset.
func TestReaderLargeChapterAndImages(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	name := filepath.Join(dir, "large.epub")
	file, err := os.Create(name)
	require.NoError(t, err)
	z := zip.NewWriter(file)
	add := func(path, body string) {
		t.Helper()
		w, err := z.Create(path)
		require.NoError(t, err)
		_, err = w.Write([]byte(body))
		require.NoError(t, err)
	}
	add("mimetype", "application/epub+zip")
	add("META-INF/container.xml", `<container xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	add("book.opf", `<package xmlns="http://www.idpf.org/2007/opf" version="2.0"><metadata/><manifest><item id="large" href="large.xhtml" media-type="application/xhtml+xml"/><item id="art" href="art.xhtml" media-type="application/xhtml+xml"/><item id="pic" href="pic.png" media-type="image/png"/></manifest><spine><itemref idref="large"/><itemref idref="art"/></spine></package>`)
	para := "<p>" + strings.Repeat("The train crossed the river. ", 20) + "</p>"
	add("large.xhtml", "<html><body>"+strings.Repeat(para, 1600)+"</body></html>")
	add("art.xhtml", `<html><body><p><img src="pic.png"/></p><p><img src="pic.png"/></p></body></html>`)
	pic, err := z.Create("pic.png")
	require.NoError(t, err)
	require.NoError(t, png.Encode(pic, image.NewGray(image.Rect(0, 0, 400, 550))))
	require.NoError(t, z.Close())
	require.NoError(t, file.Close())
	s := drive(t, dir, name, "state\nlast\nnext\nwait 5\nnext\nscreenshot\nsleep")
	require.Greater(t, s[0].Pages, 800)
	require.Greater(t, s[0].Cache, 900000)
	require.LessOrEqual(t, s[0].Scratch, 256*1024)
	require.LessOrEqual(t, s[0].Index, 64*1024)
	require.Equal(t, 2, s[2].Pages)
	require.Equal(t, 2, s[4].Page)
	require.Equal(t, s[2].Anchor, s[4].Anchor)
	frame, err := os.ReadFile(filepath.Join(dir, "screen.pbm"))
	require.NoError(t, err)
	require.Greater(t, bytes.Count(frame, []byte{255}), 20000)
	require.Equal(t, 2, drive(t, dir, name, "state")[0].Page)
	t.Logf("Pages %d, peak scratch %d, peak index %d, disk cache %d", s[0].Pages, s[0].Scratch, s[0].Index, s[0].Cache)
}

func TestReaderInterruptedWrite(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	drive(t, dir, "fixture.epub", "next\nwait 37\nsleep")
	files, err := filepath.Glob(filepath.Join(dir, "*.log"))
	require.NoError(t, err)
	require.Len(t, files, 1)
	file, err := os.OpenFile(files[0], os.O_WRONLY|os.O_APPEND, 0600)
	require.NoError(t, err)
	_, err = fmt.Fprint(file, "\n1780200050 1 4 981 32 0 17802")
	require.NoError(t, err)
	require.NoError(t, file.Close())
	s := drive(t, dir, "fixture.epub", "state\nnext")
	require.Equal(t, 2, s[0].Page)
	require.Equal(t, 37, s[0].Seconds)
	require.Equal(t, 3, drive(t, dir, "fixture.epub", "state")[0].Page)
}

func TestReaderWindow(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("sdl2-config"); err != nil {
		t.Skip("SDL2 is optional for headless tests")
	}
	cmd := exec.CommandContext(t.Context(), "../../tmp/pocket/reader", "--check-window", "--state", t.TempDir())
	cmd.Env = append(os.Environ(), "SDL_VIDEODRIVER=dummy")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
	require.Contains(t, string(out), "423936 matching pixels")
}

func TestReaderPowerLoss(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// Kill only this test's child, while it's waiting for the next command.
	cmd := exec.CommandContext(t.Context(), "../../tmp/pocket/reader", "--headless", "--file", "fixture.epub", "--state", dir, "--start", "1780200000")
	cmd.Dir = "../../tmp/pocket"
	in, err := cmd.StdinPipe()
	require.NoError(t, err)
	out, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	decoder := json.NewDecoder(out)
	var live screen
	for _, op := range []string{"wait 17", "next", "wait 15", "size 32", "wait 22"} {
		_, err = fmt.Fprintln(in, op)
		require.NoError(t, err)
		require.NoError(t, decoder.Decode(&live))
	}
	require.NoError(t, cmd.Process.Kill())
	require.Error(t, cmd.Wait())
	require.Equal(t, 17, live.Seconds)
	// Even a torn next write must leave the previous checkpoint usable.
	names, err := filepath.Glob(filepath.Join(dir, "*.log"))
	require.NoError(t, err)
	require.Len(t, names, 1)
	file, err := os.OpenFile(names[0], os.O_APPEND|os.O_WRONLY, 0600)
	require.NoError(t, err)
	_, err = fmt.Fprint(file, "\n1780200055 1 3")
	require.NoError(t, err)
	require.NoError(t, file.Close())
	for _, now := range []string{"0", "1780300000"} {
		s := drive(t, dir, "fixture.epub", "state", "--start", now)[0]
		require.Equal(t, 47, s.Seconds)
		require.Equal(t, 2, s.Visits)
		require.Equal(t, int64(1780200017), s.LastStart)
		require.Equal(t, 30, s.LastDuration)
		require.Equal(t, 2, s.LastPage)
		require.Equal(t, 32, s.Size)
		require.Equal(t, live.Anchor, s.Anchor)
		require.True(t, s.Pending)
	}
	drive(t, dir, "fixture.epub", "ack")
	s := drive(t, dir, "fixture.epub", "state")[0]
	require.False(t, s.Pending)
	require.Equal(t, 47, s.Seconds)
}

func TestReaderCheckpointBounds(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	drive(t, dir, "fixture.epub", "wait 2")
	require.Zero(t, drive(t, dir, "fixture.epub", "state")[0].Visits)
	drive(t, dir, "fixture.epub", "wait 300\nwait 300", "--idle", "38")
	s := drive(t, dir, "fixture.epub", "state")[0]
	require.Equal(t, 38, s.Seconds)
	require.Equal(t, 1, s.Visits)
	require.True(t, s.Pending)
	drive(t, dir, "fixture.epub", "wait 37\nack")
	s = drive(t, dir, "fixture.epub", "state")[0]
	require.Equal(t, 75, s.Seconds)
	require.Equal(t, 2, s.Visits)
	require.True(t, s.Pending, "acknowledging old visits must not clear the active visit")
	drive(t, dir, "fixture.epub", "wait 16\nwait 21\nsleep\nack")
	s = drive(t, dir, "fixture.epub", "state")[0]
	require.Equal(t, 112, s.Seconds)
	require.Equal(t, 3, s.Visits)
	require.False(t, s.Pending)
}

// Headless sync requests must interrupt a long simulated wait at the actual
// deadline. The driver controls only the response, never when to try again.
func TestReaderSyncDriver(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cmd := exec.CommandContext(t.Context(), "../../tmp/pocket/reader", "--headless", "--sync-driver", "--file", "fixture.epub", "--state", dir, "--start", "1780200000")
	cmd.Dir = "../../tmp/pocket"
	cmd.Stdin = strings.NewReader("ok\nwait 37\nsleep\nretry\nwait 86400\nretry\nok\nwake\nok\nsync\nok\nsleep\nwait 86400\n")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
	var requests []string
	var last screen
	for _, line := range bytes.Split(bytes.TrimSpace(out), []byte("\n")) {
		var event struct {
			Sync string
			At   int64
		}
		require.NoError(t, json.Unmarshal(line, &event))
		if event.Sync != "" {
			requests = append(requests, fmt.Sprintf("%s +%d", event.Sync, event.At-1780200000))
		} else {
			require.NoError(t, json.Unmarshal(line, &last))
		}
	}
	require.Equal(t, []string{"open +0", "sleep +37", "timer +937", "timer +2737", "wake +86437", "manual +86437"}, requests)
	require.False(t, last.Pending)
	require.Equal(t, 2, last.Attempts)
	require.Zero(t, last.Retry)
	require.Equal(t, 37, last.Seconds)
	require.False(t, drive(t, dir, "fixture.epub", "state")[0].Pending)
}

func TestSyncDriverDisconnect(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cmd := exec.CommandContext(t.Context(), "../../tmp/pocket/reader", "--headless", "--sync-driver", "--file", "fixture.epub", "--state", dir)
	cmd.Dir = "../../tmp/pocket"
	cmd.Stdin = strings.NewReader("ok\nwait 37\nsleep\n")
	out, err := cmd.CombinedOutput()
	require.Error(t, err)
	require.Contains(t, string(out), "Missing sync reply")
	recovered := drive(t, dir, "fixture.epub", "state")[0]
	require.True(t, recovered.Pending)
	require.Equal(t, 37, recovered.Seconds)
}

func TestSyncDriverReplaysOnlyUnacknowledgedVisits(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	drive(t, dir, "fixture.epub", "wait 11\nnext\nack\nwait 19\nprev\nwait 23\nsleep")
	// A second day ends with a power loss between checkpoints.
	drive(t, dir, "fixture.epub", "wait 37", "--start", "1780286400")
	cmd := exec.CommandContext(t.Context(), "../../tmp/pocket/reader", "--headless", "--sync-driver", "--file", "fixture.epub", "--state", dir, "--start", "1780287000")
	cmd.Dir = "../../tmp/pocket"
	cmd.Stdin = strings.NewReader("retry\nsync\nok\nwait 9\nnext\nsync\nok\nsync\nok\n")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%s", out)
	type visit struct {
		Page, Duration int
		Start          int64 `json:"start_time"`
	}
	var batches [][]visit
	for _, line := range bytes.Split(bytes.TrimSpace(out), []byte("\n")) {
		var f struct {
			Sync string
			Rows []visit `json:"pending_visits"`
		}
		require.NoError(t, json.Unmarshal(line, &f))
		if f.Sync != "" {
			batches = append(batches, f.Rows)
		}
	}
	require.Len(t, batches, 4)
	require.Equal(t, []visit{{2, 19, 1780200011}, {1, 23, 1780200030}, {1, 30, 1780286400}}, batches[0])
	require.Equal(t, batches[0], batches[1])
	require.Equal(t, []visit{{1, 9, 1780287000}}, batches[2])
	require.Empty(t, batches[3])
}

func TestExportLayoutPreservesPlace(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	f := drive(t, dir, "sample.epub", "chapter 2\nwait 17\nexport 32\nsleep")
	require.Equal(t, 2, f[2].Chapter)
	require.Equal(t, 24, f[2].Size)
	require.Equal(t, 17, f[3].Seconds)
	data, err := os.ReadFile(filepath.Join(dir, "layout-32.tsv"))
	require.NoError(t, err)
	require.Contains(t, string(data), "Lost property")
	require.Contains(t, string(data), "The return")
}

func TestClockRecovery(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	drive(t, dir, "fixture.epub", "wait 12\nnext")
	cmd := exec.CommandContext(t.Context(), "../../tmp/pocket/reader", "--headless", "--sync-driver", "--file", "fixture.epub", "--state", dir, "--start", "0")
	cmd.Dir = "../../tmp/pocket"
	cmd.Stdin = strings.NewReader("wait 37\nnext\nwait 17\nclock 1780300054\nwait 3\nsleep\nretry\n")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "%.300s", out)
	var requests int
	for _, line := range bytes.Split(bytes.TrimSpace(out), []byte("\n")) {
		var s struct {
			Sync   string
			Visits []struct {
				Start    int64 `json:"start_time"`
				Duration int
			} `json:"pending_visits"`
		}
		require.NoError(t, json.Unmarshal(line, &s))
		if s.Sync == "" {
			continue
		}
		requests++
		require.Equal(t, "sleep", s.Sync)
		require.Len(t, s.Visits, 3)
		for i, start := range []int64{1780200000, 1780300000, 1780300037} {
			require.Equal(t, start, s.Visits[i].Start)
			require.Equal(t, []int{12, 37, 20}[i], s.Visits[i].Duration)
		}
	}
	require.Equal(t, 1, requests)
	s := drive(t, dir, "fixture.epub", "state")[0]
	require.Equal(t, int64(1780300037), s.LastStart)
	require.Equal(t, "trusted", s.Clock)
	require.Equal(t, 69, s.Seconds)
}

func TestClockInterrupted(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := drive(t, dir, "fixture.epub", "wait 41", "--start", "0")[0]
	require.Equal(t, "unset", s.Clock)
	s = drive(t, dir, "fixture.epub", "wait 7\nsleep\nwait 3600")[2]
	require.Equal(t, "held", s.Clock)
	require.True(t, s.Pending)
	require.Equal(t, 37, s.Seconds)
	require.Zero(t, s.Attempts)
	require.Equal(t, "held", drive(t, dir, "fixture.epub", "state")[0].Clock)
}

func TestReaderPanels(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := drive(t, dir, "sample.epub", "wait 8\nlibrary\nwait 200\nsettings\nright\ndown\nright\ndictionary clock\nscreenshot\nsync-info\nback\nwait 7\nsleep")
	require.Equal(t, "library", s[1].View)
	require.Equal(t, 8, s[2].Seconds)
	require.Equal(t, "settings", s[3].View)
	require.Equal(t, 26, s[4].Size)
	require.Equal(t, 120, s[6].Spacing)
	require.Equal(t, "dictionary", s[7].View)
	require.Equal(t, "clock", s[7].Word)
	require.Equal(t, "sync-info", s[9].View)
	require.Equal(t, "reader", s[10].View)
	require.Equal(t, 15, s[12].Seconds)
	require.Equal(t, 2, s[12].Visits)
	resume := drive(t, dir, "sample.epub", "state")[0]
	require.Equal(t, 26, resume.Size)
	require.Equal(t, 120, resume.Spacing)
}

func TestSwitchBooks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := drive(t, dir, "sample.epub", "wait 14\nlibrary\ndown\nselect\nnext\nlibrary\ndown\nselect")
	require.Equal(t, 1, s[3].Chapters)
	require.Equal(t, 2, s[4].Page)
	require.Equal(t, 3, s[7].Chapters)
	require.Equal(t, 14, s[7].Seconds)
	require.Equal(t, 2, drive(t, dir, "fixture.epub", "state")[0].Page)
}

func TestClockRecoveryAfterAnotherBoot(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	drive(t, dir, "fixture.epub", "wait 38\nsleep", "--start", "0")
	s := drive(t, dir, "fixture.epub", "state\nrecover-clock 1780100000")
	require.Equal(t, "held", s[0].Clock)
	require.Equal(t, "trusted", s[1].Clock)
	require.Equal(t, int64(1780100000), s[1].LastStart)
	require.True(t, s[1].Pending)
	require.Equal(t, 38, s[1].Seconds)
	require.Equal(t, int64(1780100000), drive(t, dir, "fixture.epub", "state")[0].LastStart)
}

func TestClockCheckpoint(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	drive(t, dir, "fixture.epub", "wait 38\nclock 1780100038", "--start", "0")
	s := drive(t, dir, "fixture.epub", "state")[0]
	require.Equal(t, int64(1780100000), s.LastStart)
	require.Equal(t, 30, s.Seconds)
	require.Equal(t, "trusted", s.Clock)
}

func TestUnsetClockWithoutActivity(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	drive(t, dir, "fixture.epub", "wait 1\nsleep", "--start", "0")
	s := drive(t, dir, "fixture.epub", "state")[0]
	require.Equal(t, "trusted", s.Clock)
	require.False(t, s.Pending)
}

func TestPocketTones(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for i, tones := range []int{3, 4, 256} {
		frames := drive(t, dir, "fixture.epub", fmt.Sprintf("seek 9246\nwait 8\ntones %d\nscreenshot\nsleep", tones))
		require.Equal(t, 9246, frames[3].Anchor)
		require.Equal(t, frames[0].Page, frames[3].Page)
		require.Equal(t, 8*(i+1), frames[4].Seconds)
		buf, err := os.ReadFile(filepath.Join(dir, "screen.pgm"))
		require.NoError(t, err)
		pixels, ok := bytes.CutPrefix(buf, []byte("P5\n552 768\n255\n"))
		require.True(t, ok)
		require.Len(t, pixels, 552*768)
		found := map[byte]bool{}
		for _, px := range pixels {
			found[px] = true
		}
		if tones == 256 {
			require.Greater(t, len(found), 180)
		} else {
			require.Len(t, found, tones)
		}
	}
}

func TestIntegerScale(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("sdl2-config"); err != nil {
		t.Skip("SDL2 required for window verification")
	}
	for _, check := range []string{"--check-resize", "--check-detail"} {
		cmd := exec.CommandContext(t.Context(), "../../tmp/pocket/reader", check, "--tones", "3", "--state", t.TempDir())
		cmd.Env = append(os.Environ(), "SDL_VIDEODRIVER=dummy")
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", out)
		require.Contains(t, string(out), "2x")
		require.Contains(t, string(out), "1695744 matching pixels")
	}
}

func TestSectionNavigationAndStyles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	name := filepath.Join(dir, "sections.epub")
	file, err := os.Create(name)
	require.NoError(t, err)
	z := zip.NewWriter(file)
	add := func(name, body string) {
		t.Helper()
		w, e := z.Create(name)
		require.NoError(t, e)
		_, e = w.Write([]byte(body))
		require.NoError(t, e)
	}
	add("mimetype", "application/epub+zip")
	add("META-INF/container.xml", `<container><rootfiles><rootfile full-path="book.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`)
	add("book.opf", `<package version="3.0"><metadata/><manifest>
<item id="nav" href="nav.xhtml" properties="nav" media-type="application/xhtml+xml"/>
<item id="css" href="book.css" media-type="text/css"/>
<item id="a" href="text/a.xhtml" media-type="application/xhtml+xml"/>
<item id="b" href="text/b.xhtml" media-type="application/xhtml+xml"/>
</manifest><spine><itemref idref="a"/><itemref idref="b"/></spine></package>`)
	add("nav.xhtml", `<html xmlns:epub="http://www.idpf.org/2007/ops"><body><nav epub:type="toc"><ol><li><a href="text/a.xhtml">Arrival</a></li><li><a href="text/b.xhtml#later">Departure</a></li></ol></nav></body></html>`)
	add("book.css", `.opening {text-indent: 0} .body {text-indent: 1em; text-align: right}`)
	add("text/a.xhtml", `<html><head><link rel="stylesheet" href="../book.css"/></head><body><p class="opening">Hello</p><p class="body">Hello</p></body></html>`)
	add("text/b.xhtml", "<html><body>"+strings.Repeat("<p>A pause before departure.</p>", 40)+`<p id="later">Gone.</p></body></html>`)
	require.NoError(t, z.Close())
	require.NoError(t, file.Close())
	starts := func(cmd string) []int {
		t.Helper()
		s := drive(t, dir, name, cmd+"\nscreenshot")
		require.Equal(t, 2, s[0].Rules)
		b, e := os.ReadFile(filepath.Join(dir, "screen.pbm"))
		require.NoError(t, e)
		b = bytes.TrimPrefix(b, []byte("P4\n552 768\n"))
		var left []int
		blank := true
		for y := 52; y < 710; y++ {
			x := 0
			for x < 552 && b[y*69+x/8]&(128>>(x%8)) == 0 {
				x++
			}
			if x < 552 {
				if blank {
					left = append(left, x)
				} else {
					left[len(left)-1] = min(left[len(left)-1], x)
				}
			}
			blank = x == 552
		}
		require.Len(t, left, 2)
		return left
	}
	reader := starts("state")
	require.Equal(t, 24, reader[1]-reader[0])
	publisher := starts("mode 1")
	require.Greater(t, publisher[1], 400)
	custom := starts("mode 2\nindent 2")
	require.Equal(t, 48, custom[1]-custom[0])
	s := drive(t, dir, name, "state\nchapter 2\nwait 7\ncontents\ndown\nselect\nprevious-section\nnext-section")
	require.Equal(t, "Custom", s[0].Mode)
	require.Equal(t, "Arrival", s[1].Section)
	require.Zero(t, s[1].Rules)
	require.Equal(t, 2, s[1].Sections)
	require.Equal(t, "Departure", s[5].Section)
	require.Positive(t, s[5].Anchor)
	require.Equal(t, 7, s[5].Seconds)
	require.Equal(t, 1, s[6].Chapter)
	require.Equal(t, s[5].Anchor, s[7].Anchor)
}

func TestRenderingControls(t *testing.T) {
	t.Parallel()
	if err := exec.CommandContext(t.Context(), "pkg-config", "--exists", "freetype2").Run(); err != nil {
		t.Skip("FreeType required for comparing font engines")
	}
	dir := t.TempDir()
	s := drive(t, dir, "fixture.epub", "seek 9246\nwait 5\nrendering\nright\ndown\nright\nstroke 2\ncontrast 1\ntones 4\nwait 100\nback\nscreenshot")
	require.Equal(t, "FreeType", s[3].Engine)
	require.Positive(t, s[11].FontHeap)
	require.Greater(t, s[11].MetricsHits, 1000)
	require.Equal(t, 5, s[11].Seconds)
	require.Equal(t, 9246, s[11].Anchor)
	require.Equal(t, 4, s[11].Tones)
	require.NotZero(t, s[5].Hint)
	require.Zero(t, s[11].Missing)
	s = drive(t, dir, "fixture.epub", "state\nretina 1\nscreenshot\nretina 0\nengine 0")
	require.Equal(t, "FreeType", s[0].Engine)
	require.Equal(t, 2, s[0].Stroke)
	require.Equal(t, 1, s[0].Contrast)
	require.Equal(t, 4, s[0].Tones)
	require.Equal(t, 2, s[1].Density)
	require.Equal(t, s[0].First, s[1].First)
	require.Equal(t, s[0].End, s[1].End)
	require.Equal(t, 4, s[3].Tones)
	require.Equal(t, "stb", s[4].Engine)
	require.Equal(t, 9246, s[4].Anchor)
	b, err := os.ReadFile(filepath.Join(dir, "screen.pgm"))
	require.NoError(t, err)
	pixels, ok := bytes.CutPrefix(b, []byte("P5\n1104 1536\n255\n"))
	require.True(t, ok)
	require.Len(t, pixels, 1104*1536)
	details := 0
	for i := 0; i < len(pixels); i += 2 {
		if pixels[i] != pixels[i+1] {
			details++
		}
	}
	require.Greater(t, details, 5000)
}
