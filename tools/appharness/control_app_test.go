package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeApp is an app a test ends and starts playing.
type fakeApp struct {
	mu    sync.Mutex
	plays bool
	ended int
}

func (a *fakeApp) end(context.Context) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.plays = false
	a.ended++
	return nil
}

func (a *fakeApp) playing(context.Context) (bool, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.plays, nil
}

func (a *fakeApp) play() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.plays = true
}

func controlRequest(t *testing.T, method, url string) (int, string) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), method, url, nil)
	require.NoError(t, err)
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	return response.StatusCode, string(body)
}

// A flow ends the app as Android does in the background, then waits for a
// media button to play it again.
func TestControl_EndsTheAppAndWaitsForItToPlay(t *testing.T) {
	t.Parallel()
	c, err := startControl(withLog(context.Background(), io.Discard), &server{dir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(c.Close)
	app := &fakeApp{plays: true}
	c.setApp(app)

	status, _ := controlRequest(t, http.MethodPost, c.URL+"/app/end")
	assert.Equal(t, http.StatusNoContent, status)
	assert.Equal(t, 1, app.ended)

	status, body := controlRequest(t, http.MethodGet, c.URL+"/app/playing?ms=0")
	require.Equal(t, http.StatusOK, status)
	var answer appPlaying
	require.NoError(t, json.Unmarshal([]byte(body), &answer))
	assert.False(t, answer.Playing)

	time.AfterFunc(300*time.Millisecond, app.play)
	status, body = controlRequest(t, http.MethodGet, c.URL+"/app/playing?ms=5000")
	require.Equal(t, http.StatusOK, status)
	require.NoError(t, json.Unmarshal([]byte(body), &answer))
	assert.True(t, answer.Playing)
}

// iOS flows have no way to reach the app's process, and say so.
func TestControl_RefusesTheAppRoutesWithoutAnApp(t *testing.T) {
	t.Parallel()
	c, err := startControl(withLog(context.Background(), io.Discard), &server{dir: t.TempDir()})
	require.NoError(t, err)
	t.Cleanup(c.Close)

	status, _ := controlRequest(t, http.MethodPost, c.URL+"/app/end")
	assert.Equal(t, http.StatusNotImplemented, status)
	status, _ = controlRequest(t, http.MethodGet, c.URL+"/app/playing?ms=0")
	assert.Equal(t, http.StatusNotImplemented, status)
}

// Only a session of the app's own that plays counts, whether the dump names
// the state or only numbers it.
func TestSessionPlaying(t *testing.T) {
	t.Parallel()
	dump := `MEDIA SESSION SERVICE (dumpsys media_session)
  Sessions Stack - have 2 sessions:
    androidx.media3.session.id. com.example.music/androidx.media3.session.id. (userId=0)
      ownerPid=100, ownerUid=10100, userId=0
      package=com.example.music
      active=true
      state=PlaybackState {state=PLAYING(3), position=1000, buffered position=0, speed=1.0}
    androidx.media3.session.id. com.shishobooks.shisho.dev/androidx.media3.session.id. (userId=0)
      ownerPid=200, ownerUid=10213, userId=0
      package=com.shishobooks.shisho.dev
      active=true
      state=PlaybackState {state=PAUSED(2), position=12100, buffered position=12100, speed=0.0}
`
	assert.False(t, sessionPlaying(dump, "com.shishobooks.shisho.dev"))
	assert.True(t, sessionPlaying(dump, "com.example.music"))
	playing := `      package=com.shishobooks.shisho.dev
      state=PlaybackState {state=3, position=12100}`
	assert.True(t, sessionPlaying(playing, "com.shishobooks.shisho.dev"))
	assert.False(t, sessionPlaying("", "com.shishobooks.shisho.dev"))
}
