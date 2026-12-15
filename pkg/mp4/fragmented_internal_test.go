package mp4

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"math"
	"os/exec"
	"testing"
	"time"

	gomp4 "github.com/abema/go-mp4"
	"github.com/shishobooks/shisho/internal/testgen"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A gap where ffmpeg skipped part of a damaged input doesn't count as
// audio.
func TestFragmentedAudio_DurationLeavesOutGaps(t *testing.T) {
	t.Parallel()
	a := &FragmentedAudio{timescale: 1000, allSync: true}
	add := func(at uint64) {
		f := &audioFragment{time: at}
		for range 10 {
			f.samples = append(f.samples, fragmentSample{duration: 100, size: 1})
		}
		require.NoError(t, a.addFragment(f, 10))
	}
	add(0)
	add(5000)
	assert.Equal(t, 2*time.Second, a.AudioDuration())
	assert.Equal(t, []sampleRun{{9, 100}, {1, 4100}, {10, 100}}, a.deltas)
	assert.Equal(t, uint64(6000), a.next)
}

// A source whose sample times were rounded alternates between two lengths;
// all of it is audio.
func TestFragmentedAudio_DurationCountsUnevenSamples(t *testing.T) {
	t.Parallel()
	a := &FragmentedAudio{timescale: 1000, allSync: true}
	f := &audioFragment{}
	for range 100 {
		f.samples = append(f.samples, fragmentSample{duration: 23, size: 1}, fragmentSample{duration: 23, size: 1}, fragmentSample{duration: 24, size: 1})
	}
	require.NoError(t, a.addFragment(f, 300))
	assert.Equal(t, 7*time.Second, a.AudioDuration())
}

// Audio at 44.1 kHz outgrows a 32-bit duration in 27 hours, and an index
// past 4 GiB a 32-bit offset.
func TestFragmentedAudio_LongAudio(t *testing.T) {
	t.Parallel()
	testgen.SkipIfNoFFmpeg(t)
	input, err := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "sine=d=3:r=44100", "-c:a", "aac",
		"-movflags", "+delay_moov+default_base_moof", "-frag_duration", "2000000", "-f", "mp4", "pipe:1").Output()
	require.NoError(t, err)
	audio, err := CopyFragments(context.Background(), io.Discard, bytes.NewReader(input))
	require.NoError(t, err)

	// Stand in for 40 hours of audio without writing it.
	frames := uint32(40 * 3600 * 44100 / 1024)
	audio.deltas = []sampleRun{{frames, 1024}}
	audio.next = audio.start + uint64(frames)*1024
	audio.chunks[len(audio.chunks)-1].offset = math.MaxUint32 + 1
	var index bytes.Buffer
	require.NoError(t, audio.WriteIndex(&index, &Metadata{Title: "T"}))

	var seconds float64
	var offsets []uint64
	_, err = gomp4.ReadBoxStructure(bytes.NewReader(index.Bytes()), func(h *gomp4.ReadHandle) (any, error) {
		switch h.BoxInfo.Type {
		case gomp4.BoxTypeMoov(), gomp4.BoxTypeTrak(), gomp4.BoxTypeMdia(), gomp4.BoxTypeMinf(), gomp4.BoxTypeStbl():
			return h.Expand()
		case gomp4.BoxTypeMdhd(), gomp4.BoxTypeCo64():
			payload, _, err := h.ReadPayload()
			switch box := payload.(type) {
			case *gomp4.Mdhd:
				seconds = float64(box.GetDuration()) / float64(box.Timescale)
			case *gomp4.Co64:
				offsets = box.ChunkOffset
			}
			return nil, err
		}
		return nil, nil
	})
	require.NoError(t, err)
	assert.InDelta(t, 40*3600, seconds, 1)
	require.NotEmpty(t, offsets)
	assert.Equal(t, uint64(math.MaxUint32+1), offsets[len(offsets)-1])
}

func TestCheckComplete(t *testing.T) {
	t.Parallel()
	whole := append(buildBox("ftyp", []byte("isom")), buildBox("moov", nil)...)
	whole = append(whole, buildBox("mdat", make([]byte, 100))...)
	check := func(b []byte) error {
		return CheckComplete(context.Background(), bytes.NewReader(b), int64(len(b)))
	}
	require.NoError(t, check(whole))
	require.NoError(t, check(append(bytes.Clone(whole), "TAG an ID3v1 tag some tool added"...)), "junk after the last box")
	toEnd := bytes.Clone(whole)
	copy(toEnd[len(toEnd)-108:], []byte{0, 0, 0, 0})
	require.NoError(t, check(toEnd), "an mdat that runs to the end of the file")
	require.Error(t, check(whole[:len(whole)-50]), "cut short")
	indexLast := append(buildBox("mdat", make([]byte, 100)), buildBox("moov", make([]byte, 100))...)
	require.NoError(t, check(indexLast))
	require.Error(t, check(indexLast[:len(indexLast)-50]), "cut short in the index")
	require.Error(t, check(indexLast[:110]), "cut short before the index")
	require.Error(t, check(buildBox("mdat", nil)), "no index")
	require.Error(t, check(binary.BigEndian.AppendUint32(nil, 7)), "not an MP4")
}
