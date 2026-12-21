package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The hold proxy holds a File's download until it's let go, and passes
// everything else on meanwhile.
func TestHoldProxyHoldsDownloadsUntilLetGo(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.URL.Path)
	}))
	defer server.Close()
	p, err := startHoldProxy(withLog(context.Background(), io.Discard), server.URL)
	require.NoError(t, err)
	defer p.Close()

	get := func(path string) <-chan string {
		got := make(chan string, 1)
		go func() {
			response, err := http.Get(p.URL + path) //nolint:noctx // A test's own loopback request.
			if err != nil {
				got <- err.Error()
				return
			}
			defer response.Body.Close()
			body, _ := io.ReadAll(response.Body)
			got <- string(body)
		}()
		return got
	}

	assert.Equal(t, "/mobile/files/1/download", <-get("/mobile/files/1/download"), "nothing held yet")
	p.hold()
	held := get("/mobile/files/1/download")
	heldTrack := get("/mobile/files/1/tracks/2/download")
	assert.Equal(t, "/mobile/feed", <-get("/mobile/feed"), "only downloads are held")
	select {
	case body := <-held:
		t.Fatalf("a held download answered: %q", body)
	case <-time.After(200 * time.Millisecond):
	}
	p.letGo()
	assert.Equal(t, "/mobile/files/1/download", <-held)
	assert.Equal(t, "/mobile/files/1/tracks/2/download", <-heldTrack)
}
