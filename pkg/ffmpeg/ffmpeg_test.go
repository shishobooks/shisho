package ffmpeg

import (
	"context"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Override swaps the process-wide binary and the transcode limiter is
// process-wide too, so these tests run one at a time.

func TestAvailable_FollowsTheBinaryOnPath(t *testing.T) {
	restore := Override("shisho-no-such-ffmpeg")
	assert.False(t, Available(), "a binary missing from PATH is unavailable")
	restore()

	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}
	assert.True(t, Available())
	assert.Equal(t, "ffmpeg", Binary())
}

func TestRun_ReportsFFmpegsOwnError(t *testing.T) {
	if !Available() {
		t.Skip("ffmpeg not available")
	}
	err := Run(t.Context(), "-i", "/shisho/no/such/input.m4b", "-f", "null", "-")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "No such file or directory")
}

func TestRun_WithoutFFmpegIsErrUnavailable(t *testing.T) {
	defer Override("shisho-no-such-ffmpeg")()
	err := Run(t.Context(), "-version")
	require.ErrorIs(t, err, ErrUnavailable)
}

func TestAcquireTranscode_OneAtATime(t *testing.T) {
	release, err := AcquireTranscode(t.Context())
	require.NoError(t, err)

	second := make(chan func(), 1)
	go func() {
		r, err := AcquireTranscode(context.Background())
		if err == nil {
			second <- r
		}
	}()
	select {
	case <-second:
		t.Fatal("a second transcode started while the first ran")
	case <-time.After(50 * time.Millisecond):
	}

	release()
	select {
	case r := <-second:
		r()
	case <-time.After(5 * time.Second):
		t.Fatal("the second transcode never started after the first ended")
	}
}

func TestAcquireTranscode_StopsWaitingWhenCanceled(t *testing.T) {
	release, err := AcquireTranscode(t.Context())
	require.NoError(t, err)
	defer release()

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	_, err = AcquireTranscode(ctx)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}
