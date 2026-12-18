// Package ffmpegtest sets whether ffmpeg is installed for a test.
package ffmpegtest

import (
	"os"
	"testing"

	"github.com/shishobooks/shisho/pkg/ffmpeg"
)

// Use makes ffmpeg installed, or missing, for the rest of the test. When
// installed it is the test binary, which is enough for whatever only looks
// ffmpeg up, such as the Conversions offered, but runs nothing. It changes
// the whole process, so a test calling it doesn't run in parallel.
func Use(t *testing.T, installed bool) {
	t.Helper()
	path := "shisho-no-such-ffmpeg"
	if installed {
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		path = self
	}
	t.Cleanup(ffmpeg.Override(path))
}
