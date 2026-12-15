package mp4

import (
	"io"
	"os"
	"time"

	gomp4 "github.com/abema/go-mp4"
	"github.com/pkg/errors"
)

// AudioSampleDuration returns how much audio the file's first sound track
// holds: its number of samples times their usual length. Unlike the
// movie's duration it isn't lengthened by a chapter track running past the
// audio, or by a gap in the audio's timestamps, which a join that skipped
// part of a damaged input leaves behind.
func AudioSampleDuration(path string) (time.Duration, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, errors.WithStack(err)
	}
	defer f.Close()
	return audioSampleDuration(f)
}

func audioSampleDuration(r io.ReadSeeker) (time.Duration, error) {
	type track struct {
		sound     bool
		timescale uint32
		entries   []gomp4.SttsEntry
	}
	var current *track
	var audio *track

	_, err := gomp4.ReadBoxStructure(r, func(h *gomp4.ReadHandle) (interface{}, error) {
		switch h.BoxInfo.Type {
		case BoxTypeMoov, BoxTypeMdia, gomp4.BoxTypeMinf(), gomp4.BoxTypeStbl():
			if audio != nil && h.BoxInfo.Type != BoxTypeMoov {
				return nil, nil
			}
			return h.Expand()
		case BoxTypeTrak:
			if audio != nil {
				return nil, nil
			}
			current = &track{}
			_, err := h.Expand()
			if current.sound && current.timescale > 0 {
				audio = current
			}
			return nil, err
		case gomp4.BoxTypeMdhd():
			payload, _, err := h.ReadPayload()
			if err != nil {
				return nil, err
			}
			if mdhd, ok := payload.(*gomp4.Mdhd); ok && current != nil {
				current.timescale = mdhd.Timescale
			}
			return nil, nil
		case gomp4.BoxTypeHdlr():
			payload, _, err := h.ReadPayload()
			if err != nil {
				return nil, err
			}
			if hdlr, ok := payload.(*gomp4.Hdlr); ok && current != nil {
				current.sound = string(hdlr.HandlerType[:]) == "soun"
			}
			return nil, nil
		case gomp4.BoxTypeStts():
			payload, _, err := h.ReadPayload()
			if err != nil {
				return nil, err
			}
			if stts, ok := payload.(*gomp4.Stts); ok && current != nil {
				current.entries = stts.Entries
			}
			return nil, nil
		}
		return nil, nil
	})
	if err != nil {
		return 0, errors.WithStack(err)
	}
	if audio == nil {
		return 0, errors.New("no audio track")
	}

	// The usual sample length is the one most samples have; a longer one
	// is a gap, counted as an ordinary sample.
	var usual, usualCount uint32
	for _, e := range audio.entries {
		if e.SampleCount > usualCount {
			usual, usualCount = e.SampleDelta, e.SampleCount
		}
	}
	var units uint64
	for _, e := range audio.entries {
		units += uint64(e.SampleCount) * uint64(min(e.SampleDelta, usual))
	}
	return time.Duration(float64(units) / float64(audio.timescale) * float64(time.Second)), nil
}
