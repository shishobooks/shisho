package mp4_test

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/shishobooks/shisho/pkg/mp4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runFFmpeg(t *testing.T, stdin string, args ...string) []byte {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "ffmpeg", append([]string{"-y", "-v", "error"}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	require.NoError(t, err, stderr.String())
	return out
}

// probePackets lists a file's packets as ffprobe reads them through its
// index: when each plays, how long, its size, and whether playback can start
// there.
func probePackets(t *testing.T, path string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "ffprobe", "-v", "error", "-select_streams", "0",
		"-show_entries", "packet=pts,dts,duration,size,flags:stream=codec_name,start_pts,nb_frames", "-of", "csv", path).Output()
	require.NoError(t, err)
	return string(out)
}

var fragmentedArgs = []string{"-map_metadata", "-1", "-movflags", "+delay_moov+default_base_moof", "-frag_duration", "2000000", "-f", "mp4", "pipe:1"}

// What comes out matches the file ffmpeg writes when it can seek, for audio
// of constant and varying sample sizes, for parts whose timestamps overlap
// where they meet, and for samples that depend on others, which xHE-AAC
// has (a video stands in, since ffmpeg can't encode it).
func TestCopyFragments_MatchesFFmpegsOwnIndex(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	for name, encode := range map[string][]string{
		"AAC parts joined": {"-f", "lavfi", "-i", "anoisesrc=d=5.3:r=44100", "-c:a", "aac"},
		"AC-3":             {"-f", "lavfi", "-i", "anoisesrc=d=5.3:r=48000", "-c:a", "ac3"},
		"ALAC":             {"-f", "lavfi", "-i", "anoisesrc=d=5.3:r=44100", "-c:a", "alac"},
		// Late against another track, as ffmpeg takes a lone one's start as
		// the file's.
		"audio that starts late": {
			"-itsoffset", "1.2", "-f", "lavfi", "-i", "anoisesrc=d=5.3:r=44100", "-f", "lavfi", "-i", "testsrc=d=6:s=64x64:r=10",
			"-map", "0", "-map", "1", "-c:a", "aac", "-c:v", "mpeg4",
		},
		"not all samples sync": {"-f", "lavfi", "-i", "testsrc=d=5.3:s=64x64:r=10", "-c:v", "mpeg4", "-g", "7"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			part := filepath.Join(dir, "part.mp4")
			runFFmpeg(t, "", append(encode, part)...)
			list := strings.Repeat("file 'file:"+part+"'\n", 3)
			input := []string{"-f", "concat", "-safe", "0", "-protocol_whitelist", "file,pipe", "-i", "pipe:0", "-map", "0:0", "-c", "copy"}
			want := filepath.Join(dir, "want.mp4")
			runFFmpeg(t, list, append(input, "-f", "mp4", want)...)

			var out bytes.Buffer
			audio, err := mp4.CopyFragments(context.Background(), &out, bytes.NewReader(runFFmpeg(t, list, append(input, fragmentedArgs...)...)))
			require.NoError(t, err)
			require.NoError(t, audio.WriteIndex(&out, &mp4.Metadata{Title: "T", Chapters: []mp4.Chapter{
				{Title: "One", Start: 0, End: 5 * time.Second}, {Title: "Two", Start: 5 * time.Second, End: 15 * time.Second},
			}}))
			got := filepath.Join(dir, "got.mp4")
			require.NoError(t, os.WriteFile(got, out.Bytes(), 0o600))

			assert.Equal(t, probePackets(t, want), probePackets(t, got))
			assert.InDelta(t, 15.9, audio.AudioDuration().Seconds(), 0.2)
			assert.Equal(t, []string{"One", "Two"}, readChaptersWithFFprobe(t, got))
			assertDecodesCleanly(t, got)
			require.NoError(t, mp4.CheckComplete(context.Background(), bytes.NewReader(out.Bytes()), int64(out.Len())))
		})
	}
}

// Fragments that stop early are an error wherever they stop, except between
// two, where only the program writing them can tell.
func TestCopyFragments_EndsEarly(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	input := runFFmpeg(t, "", append([]string{"-f", "lavfi", "-i", "sine=d=5", "-c:a", "aac"}, fragmentedArgs...)...)
	audioStart := bytes.Index(input, []byte("mdat")) + 4
	for name, end := range map[string]int{
		"in the setup": 100,
		"in the audio": audioStart + 100,
	} {
		_, err := mp4.CopyFragments(context.Background(), io.Discard, bytes.NewReader(input[:end]))
		require.ErrorIs(t, err, io.ErrUnexpectedEOF, name)
	}
	_, err := mp4.CopyFragments(context.Background(), io.Discard, bytes.NewReader(nil))
	require.Error(t, err, "no audio at all")
}

// Audio copied from raw AAC carries no edit list that skips its encoder's
// priming. Told how long that is, the index skips it as the index ffmpeg
// writes for the same audio does. (Raw AAC can't say where in its last
// frame the audio ends either, so the audio here fills its frames.)
func TestCopyFragments_SkipsPrimingItIsToldOf(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	dir := t.TempDir()
	encode := []string{"-f", "lavfi", "-i", "sine=f=440:r=44100,atrim=end_sample=233472", "-c:a", "aac"}
	want := filepath.Join(dir, "want.mp4")
	runFFmpeg(t, "", append(encode, want)...)
	raw := runFFmpeg(t, "", append(encode, "-f", "adts", "pipe:1")...)
	fragments := runFFmpeg(t, string(raw), append([]string{"-f", "aac", "-i", "pipe:0", "-c", "copy", "-bsf:a", "aac_adtstoasc"}, fragmentedArgs...)...)

	var out bytes.Buffer
	audio, err := mp4.CopyFragments(context.Background(), &out, bytes.NewReader(fragments))
	require.NoError(t, err)
	audio.SkipPriming(1024, 44100)
	require.NoError(t, audio.WriteIndex(&out, &mp4.Metadata{Title: "T"}))
	got := filepath.Join(dir, "got.mp4")
	require.NoError(t, os.WriteFile(got, out.Bytes(), 0o600))

	assert.Equal(t, probePackets(t, want), probePackets(t, got))
	assertDecodesCleanly(t, got)
}
