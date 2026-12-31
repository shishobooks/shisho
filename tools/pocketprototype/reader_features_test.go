//go:build pocket

package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStarDict(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	base := filepath.Join(dir, "words")
	var idx, data bytes.Buffer
	add := func(word, meaning string) {
		idx.WriteString(word)
		idx.WriteByte(0)
		idx.Write(binary.BigEndian.AppendUint32(nil, uint32(data.Len())))
		idx.Write(binary.BigEndian.AppendUint32(nil, uint32(len(meaning))))
		data.WriteString(meaning)
	}
	add("clock", "A test definition from disk.")
	for i := range 100000 {
		add(fmt.Sprintf("token%06d", i), fmt.Sprintf("Meaning number %d", i))
	}
	add("école", "School")
	write := func(ext string, p []byte) { t.Helper(); require.NoError(t, os.WriteFile(base+ext, p, 0600)) }
	write(".ifo", fmt.Appendf(nil, "StarDict's dict ifo file\nversion=2.4.2\nwordcount=100002\nidxfilesize=%d\nbookname=Large test\nsametypesequence=m\n", idx.Len()))
	write(".idx", idx.Bytes())
	write(".dict", data.Bytes())
	for _, compressed := range []bool{false, true} {
		if compressed {
			var gz bytes.Buffer
			w := gzip.NewWriter(&gz)
			_, err := w.Write(data.Bytes())
			require.NoError(t, err)
			require.NoError(t, w.Close())
			write(".dict.dz", gz.Bytes())
			require.NoError(t, os.Remove(base+".dict"))
		}
		s := drive(t, dir, "sample.epub", "dictionary clock\ndictionary token099999\ndictionary école\ndictionary missing", "--dictionary", base+".ifo")
		require.Equal(t, "A test definition from disk.", s[0].Definition)
		require.Equal(t, "Meaning number 99999", s[1].Definition)
		require.Equal(t, "School", s[2].Definition)
		require.Contains(t, s[3].Definition, "No entry")
		require.Positive(t, s[1].DictBytes)
		require.LessOrEqual(t, s[1].DictBytes, 32768)
		t.Logf("compressed %t, index %d B / %d B, late lookup %d us", compressed, s[1].DictBytes, idx.Len(), s[1].LookupUs)
	}
	write(".idx", idx.Bytes()[:40])
	expectFailure(t, dir, "state", "StarDict", "--dictionary", base+".ifo")
}

func expectFailure(t *testing.T, dir, commands, want string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "../../tmp/pocket/reader", append([]string{"--headless", "--file", "fixture.epub", "--state", dir}, args...)...)
	cmd.Dir = "../../tmp/pocket"
	cmd.Stdin = strings.NewReader(commands + "\n")
	out, err := cmd.CombinedOutput()
	require.Error(t, err)
	require.Contains(t, string(out), want)
}

func TestResourceFaults(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ flag, value, want string }{
		{"--cache-limit", "128", "cache"},
		{"--journal-limit", "1", "history"},
		{"--index-kib", "1", "index"},
		{"--scratch-kib", "8", "scratch"},
	} {
		dir := t.TempDir()
		saved := drive(t, dir, "fixture.epub", "next\nwait 37\nsleep")[2]
		expectFailure(t, dir, "next", tc.want, tc.flag, tc.value)
		restored := drive(t, dir, "fixture.epub", "state")[0]
		require.Equal(t, saved.Anchor, restored.Anchor, tc.flag)
		require.Equal(t, 37, restored.Seconds)
		require.True(t, restored.Pending)
	}
	dir := t.TempDir()
	s := drive(t, dir, "fixture.epub", "next\nwait 9\ncorrupt-cache\nscreenshot\nsleep")
	require.Equal(t, 1, s[3].Repairs)
	require.Equal(t, s[0].Anchor, s[3].Anchor)
	require.Equal(t, 9, s[4].Seconds)
}

func TestPageTurner(t *testing.T) {
	t.Parallel()
	s := drive(t, t.TempDir(), "fixture.epub", "wait 10\nhid 7 78\nhid 7 78\nhid 7 0\nhid 12 233\nhid 12 0\nhid 7 80\nhid 7 0\nhid 7 4\nsleep\nhid 7 79\nwake\nhid 7 79\nhid 7 0\nhid 7 79")
	for i, n := range []int{1, 2, 2, 2, 3, 3, 2, 2, 2, 2, 2, 2, 2, 2, 3} {
		require.Equal(t, n, s[i].Page, "report %d", i)
	}
	require.Equal(t, 10, s[14].Seconds)
}

func TestTypography(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	render := func(cmd string) (screen, []byte) {
		t.Helper()
		s := drive(t, dir, "fixture.epub", cmd+"\nscreenshot")
		b, err := os.ReadFile(filepath.Join(dir, "screen.pbm"))
		require.NoError(t, err)
		return s[len(s)-1], b
	}
	original, last := render("seek 9246")
	for _, cmd := range []string{"justify 1", "indent 2", "paragraph 50", "hyphenate 1"} {
		s, frame := render(cmd)
		require.Equal(t, original.Anchor, s.Anchor)
		require.LessOrEqual(t, s.First, s.Anchor)
		require.Greater(t, s.End, s.Anchor)
		require.False(t, bytes.Equal(last, frame), cmd)
		last = frame
	}
	s, again := render("state")
	require.Equal(t, 0, s.Visits)
	require.True(t, bytes.Equal(last, again))
}

func TestFamily(t *testing.T) {
	t.Parallel()
	const fontdir = "/System/Library/Fonts/Supplemental/"
	const variable = "/System/Library/Fonts/NewYork.ttf"
	if _, err := os.Stat(variable); err != nil {
		t.Skip("macOS built-in font sample")
	}
	dir := t.TempDir()
	run := func(args ...string) (screen, []byte) {
		t.Helper()
		s := drive(t, dir, "fixture.epub", "screenshot", args...)[0]
		b, err := os.ReadFile(filepath.Join(dir, "screen.pbm"))
		require.NoError(t, err)
		return s, b
	}
	drive(t, dir, "fixture.epub", "seek 9246")
	family, _ := run("--font", fontdir+"Georgia.ttf", "--bold", fontdir+"Georgia Bold.ttf", "--italic", fontdir+"Georgia Italic.ttf", "--bold-italic", fontdir+"Georgia Bold Italic.ttf", "--fallback", "sdk/libs/book/FreeInkBook/test/fixtures/fonts/DejaVuSans.ttf")
	require.Equal(t, 5, family.Faces)
	require.Equal(t, 9246, family.Anchor)
	light, a := run("--variable", variable, "--weight", "300")
	heavy, b := run("--variable", variable, "--weight", "700")
	require.False(t, bytes.Equal(a, b))
	require.Equal(t, light.Anchor, heavy.Anchor)
	require.Equal(t, 9246, heavy.Anchor)
	require.Zero(t, heavy.Missing)
}

func TestFallbackCoverage(t *testing.T) {
	t.Parallel()
	const primary = "/System/Library/Fonts/Supplemental/Georgia.ttf"
	if _, err := os.Stat(primary); err != nil {
		t.Skip("macOS example family")
	}
	dir := t.TempDir()
	makeBook(dir, "sample.epub", []string{"Font coverage"}, []string{"<p><b>École</b> <i>Αθήνα</i> Москва. Երևան. ♞</p>"})
	path := filepath.Join(dir, "sample.epub")
	base := drive(t, dir, path, "state", "--font", primary)[0]
	require.Positive(t, base.Missing)
	fallback := drive(t, dir, path, "state", "--font", primary, "--fallback", "sdk/libs/book/FreeInkBook/test/fixtures/fonts/DejaVuSans.ttf")[0]
	require.Zero(t, fallback.Missing)
	t.Logf("missing glyphs %d before and %d after", base.Missing, fallback.Missing)
}

func TestKOReaderDictionary(t *testing.T) {
	t.Parallel()
	if _, err := os.Stat("../../tmp/pocket/gcide/stardict.ifo"); os.IsNotExist(err) {
		t.Skip("run mise test:pocket:dictionary for the KOReader GCIDE corpus")
	}
	dir := t.TempDir()
	s := drive(t, dir, "sample.epub", "dictionary clock\ndown\nup\ndictionary zebra\ndictionary train\nback\nword-at 400 122", "--dictionary", "gcide/stardict.ifo")
	require.True(t, s[0].Dictzip)
	require.Contains(t, strings.ToLower(s[0].Definition), "time")
	require.Greater(t, s[0].Parts, 1)
	require.Equal(t, 2, s[1].Part)
	require.Equal(t, 1, s[2].Part)
	require.Contains(t, strings.ToLower(s[3].Definition), "zebra")
	require.Contains(t, strings.ToLower(s[4].Definition), "train")
	require.Zero(t, s[5].Visits)
	require.Equal(t, "station", s[6].Word)
	require.NotContains(t, s[6].Definition, "&amp;")
	t.Logf("GCIDE direct compressed lookup, %d B sparse index, %d / %d / %d us", s[0].DictBytes, s[0].LookupUs, s[3].LookupUs, s[4].LookupUs)
}

func TestWordAt(t *testing.T) {
	t.Parallel()
	s := drive(t, t.TempDir(), "sample.epub", "wait 12\nword-at 482 122\nwait 200\nback\nword-at 4 5")
	require.Equal(t, "clock", s[1].Word)
	require.Contains(t, s[1].Definition, "time")
	require.Equal(t, 12, s[2].Seconds)
	require.Equal(t, "reader", s[4].View)
	require.Equal(t, s[0].Anchor, s[4].Anchor)
}
