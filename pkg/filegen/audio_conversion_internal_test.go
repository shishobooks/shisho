package filegen

import (
	"testing"
	"time"

	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
)

// An audiobook's length counts in samples without overflowing, even for
// one far longer than any book.
func TestSamplesDuration(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 1500*time.Millisecond, samplesDuration(66150, 44100))
	week := 7 * 24 * time.Hour
	assert.Equal(t, week, samplesDuration(int64(week/time.Second)*48000, 48000))
}

// An MP3 gets the standard bitrate nearest its source's, from the table of
// the MPEG version its sample rate makes it.
func TestMP3Bitrate(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ bitrate, sampleRate, want int }{
		{70000, 44100, 64000},
		{100000, 44100, 96000},
		// A lossless source, which an MP3 can't match, gets the most an
		// MP3 is given.
		{500000, 48000, 192000},
		{256000, 44100, 192000},
		{1000, 44100, 32000},
		{0, 44100, 64000},
		{150000, 22050, 144000},
		{150000, 11025, 64000},
	} {
		assert.Equal(t, tt.want, mp3Bitrate(tt.bitrate, tt.sampleRate), "%d bps at %d Hz", tt.bitrate, tt.sampleRate)
	}
}

// A transcode keeps the highest sample rate and up to two channels of its
// Tracks, at their average bitrate held to 32 to 128 kbps, or 64 kbps when
// none is known.
func TestTranscodeTarget(t *testing.T) {
	t.Parallel()
	track := func(rate, channels, bitrate int) *models.FileTrack {
		return &models.FileTrack{SampleRateHz: &rate, Channels: &channels, BitrateBps: &bitrate}
	}
	for name, tt := range map[string]struct {
		tracks                        []*models.FileTrack
		sampleRate, channels, bitrate int
	}{
		"the Tracks' own":       {[]*models.FileTrack{track(22050, 2, 64000)}, 22050, 2, 64000},
		"the highest rate":      {[]*models.FileTrack{track(22050, 1, 48000), track(44100, 2, 80000)}, 44100, 2, 64000},
		"a high bitrate capped": {[]*models.FileTrack{track(44100, 1, 320000)}, 44100, 1, 128000},
		"a low bitrate raised":  {[]*models.FileTrack{track(44100, 1, 8000)}, 44100, 1, 32000},
		"surround to stereo":    {[]*models.FileTrack{track(48000, 6, 64000)}, 48000, 2, 64000},
		"nothing known":         {[]*models.FileTrack{{}}, 44100, 1, 64000},
		"estimated from size":   {[]*models.FileTrack{{FilesizeBytes: 16000 * 600, DurationSeconds: 600}}, 44100, 1, 128000},
		// The rate is the source's, which an MP3 can take (aacSampleRate
		// rounds it for AAC).
		"a rate AAC lacks": {[]*models.FileTrack{track(25000, 2, 64000)}, 25000, 2, 64000},
	} {
		sampleRate, channels, bitrate := transcodeTarget(tt.tracks)
		assert.Equal(t, []int{tt.sampleRate, tt.channels, tt.bitrate}, []int{sampleRate, channels, bitrate}, name)
	}
}

// A Track whose file doesn't say its bitrate, as some encoders leave out,
// counts at its size over its length, so its Conversion keeps its quality.
func TestAverageBitrate(t *testing.T) {
	t.Parallel()
	bitrate, low := 96000, 64000
	for name, tt := range map[string]struct {
		tracks []*models.FileTrack
		want   int
	}{
		"the file's own":      {[]*models.FileTrack{{BitrateBps: &bitrate, FilesizeBytes: 16000 * 600, DurationSeconds: 600}}, 96000},
		"estimated from size": {[]*models.FileTrack{{FilesizeBytes: 16000 * 600, DurationSeconds: 600}}, 128000},
		"averaged":            {[]*models.FileTrack{{BitrateBps: &bitrate, DurationSeconds: 60}, {FilesizeBytes: 20000 * 60, DurationSeconds: 60}}, 128000},
		// A short intro whose size is mostly its cover art counts for its
		// length, not as much as the hour after it.
		"weighted by length": {[]*models.FileTrack{{FilesizeBytes: 1000000, DurationSeconds: 20}, {BitrateBps: &low, DurationSeconds: 3600}}, 65856},
		"lengths unknown":    {[]*models.FileTrack{{BitrateBps: &bitrate}, {BitrateBps: &low}}, 80000},
		// Weighting only the Tracks whose length is known would drop the
		// others, so none are.
		"some lengths unknown": {[]*models.FileTrack{{BitrateBps: &bitrate}, {FilesizeBytes: 20000 * 60, DurationSeconds: 60}}, 128000},
		"nothing known":        {[]*models.FileTrack{{FilesizeBytes: 1000}}, 0},
	} {
		assert.Equal(t, tt.want, averageBitrate(tt.tracks), name)
	}
}

// AAC takes only some sample rates, and ffmpeg would pick one itself, out
// of step with the parts encodeInParts cuts at the source's.
func TestAACSampleRate(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ rate, want int }{
		{44100, 44100},
		{37800, 44100},
		{43500, 44100},
		{25000, 32000},
		{192000, 96000},
	} {
		assert.Equal(t, tt.want, aacSampleRate(tt.rate), "%d Hz", tt.rate)
	}
}
