package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// request is one request the fake Play received.
type request struct {
	method, path, query, auth, contentType string
	length                                 int64
	body                                   []byte
}

// fakePlay is a client of a fake Play, with handler answering the API's
// requests, and the requests it got, the token's included.
func fakePlay(t *testing.T, handler func(w http.ResponseWriter, r request)) (*client, *rsa.PrivateKey, func() []request) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	var mu sync.Mutex
	var got []request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		req := request{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), r.Header.Get("Content-Type"), r.ContentLength, body}
		mu.Lock()
		got = append(got, req)
		mu.Unlock()
		if r.URL.Path == "/token" {
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "access", "expires_in": 3600, "token_type": "Bearer"})
			return
		}
		handler(w, req)
	}))
	t.Cleanup(srv.Close)

	pemKey := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: must(x509.MarshalPKCS8PrivateKey(key))})
	path := filepath.Join(t.TempDir(), "key.json")
	data, err := json.Marshal(map[string]string{
		"type": "service_account", "client_email": "uploader@shisho.iam.gserviceaccount.com",
		"private_key": string(pemKey), "token_uri": srv.URL + "/token",
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0o600))
	c, err := newClient(path)
	require.NoError(t, err)
	c.api = srv.URL
	c.http = srv.Client()
	return c, key, func() []request {
		mu.Lock()
		defer mu.Unlock()
		return append([]request(nil), got...)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// play answers the edit's requests as Play does, the bundle as version
// code 42.
func play(w http.ResponseWriter, r request) {
	switch {
	case r.method == http.MethodPost && strings.HasSuffix(r.path, "/edits"):
		_, _ = io.WriteString(w, `{"id":"edit1","expiryTimeSeconds":"1900000000"}`)
	case r.method == http.MethodPost && strings.HasSuffix(r.path, "/bundles"):
		_, _ = io.WriteString(w, `{"versionCode":42,"sha256":"abc"}`)
	case r.method == http.MethodPut && strings.Contains(r.path, "/tracks/"):
		_, _ = w.Write(r.body)
	case r.method == http.MethodPost && strings.HasSuffix(r.path, ":commit"):
		_, _ = io.WriteString(w, `{"id":"edit1"}`)
	default:
		http.Error(w, "unexpected", http.StatusNotFound)
	}
}

func writeBundle(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "app-release.aab")
	require.NoError(t, os.WriteFile(path, []byte("the bundle"), 0o600))
	return path
}

func TestAssertionIsWhatGoogleTakes(t *testing.T) {
	t.Parallel()
	c, key, requests := fakePlay(t, play)
	_, err := upload(context.Background(), c, writeBundle(t), []string{"internal"})
	require.NoError(t, err)

	token := requests()[0]
	require.Equal(t, "/token", token.path)
	form := must(url.ParseQuery(string(token.body)))
	assert.Equal(t, "urn:ietf:params:oauth:grant-type:jwt-bearer", form.Get("grant_type"))
	parsed, err := jwt.Parse(form.Get("assertion"), func(*jwt.Token) (any, error) { return &key.PublicKey, nil },
		jwt.WithIssuer("uploader@shisho.iam.gserviceaccount.com"), jwt.WithAudience(c.account.TokenURI), jwt.WithExpirationRequired())
	require.NoError(t, err)
	assert.Equal(t, "RS256", parsed.Method.Alg())
	claims, _ := parsed.Claims.(jwt.MapClaims)
	assert.Equal(t, "https://www.googleapis.com/auth/androidpublisher", claims["scope"])
}

func TestUploadPutsTheBundleOnEachTrack(t *testing.T) {
	t.Parallel()
	c, _, requests := fakePlay(t, play)
	code, err := upload(context.Background(), c, writeBundle(t), []string{"internal", "alpha"})
	require.NoError(t, err)
	assert.Equal(t, int64(42), code)

	var calls []string
	for _, r := range requests()[1:] {
		calls = append(calls, r.method+" "+r.path)
		assert.Equal(t, "Bearer access", r.auth, r.path)
	}
	app := "/androidpublisher/v3/applications/com.shishobooks.shisho"
	assert.Equal(t, []string{
		"POST " + app + "/edits",
		"POST /upload" + app + "/edits/edit1/bundles",
		"PUT " + app + "/edits/edit1/tracks/internal",
		"PUT " + app + "/edits/edit1/tracks/alpha",
		"POST " + app + "/edits/edit1:commit",
	}, calls)

	bundle := requests()[2]
	assert.Equal(t, "uploadType=media", bundle.query)
	assert.Equal(t, "application/octet-stream", bundle.contentType)
	assert.Equal(t, "the bundle", string(bundle.body))
	assert.Equal(t, int64(len("the bundle")), bundle.length)

	// Never cancels a review in progress, such as a release promoted to the
	// closed test by hand.
	assert.Equal(t, "changesInReviewBehavior=ERROR_IF_IN_REVIEW", requests()[len(requests())-1].query)

	for i, track := range []string{"internal", "alpha"} {
		var body map[string]any
		require.NoError(t, json.Unmarshal(requests()[3+i].body, &body))
		assert.Equal(t, map[string]any{
			"track":    track,
			"releases": []any{map[string]any{"versionCodes": []any{"42"}, "status": "completed"}},
		}, body)
	}
}

func TestAFailedUploadDeletesItsEdit(t *testing.T) {
	t.Parallel()
	c, _, requests := fakePlay(t, func(w http.ResponseWriter, r request) {
		if r.method == http.MethodPut {
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"error":{"code":403,"message":"The caller does not have permission","status":"PERMISSION_DENIED"}}`)
			return
		}
		play(w, r)
	})
	_, err := upload(context.Background(), c, writeBundle(t), []string{"internal"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "The caller does not have permission")

	last := requests()[len(requests())-1]
	assert.Equal(t, "DELETE /androidpublisher/v3/applications/com.shishobooks.shisho/edits/edit1", last.method+" "+last.path)
	for _, r := range requests() {
		assert.NotContains(t, r.path, ":commit")
	}
}

func TestADraftAppSaysToRollOutTheFirstReleaseByHand(t *testing.T) {
	t.Parallel()
	c, _, _ := fakePlay(t, func(w http.ResponseWriter, r request) {
		if r.method == http.MethodPut {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"code":400,"message":"Only releases with status draft may be created on draft app.","status":"INVALID_ARGUMENT"}}`)
			return
		}
		play(w, r)
	})
	_, err := upload(context.Background(), c, writeBundle(t), []string{"alpha"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Only releases with status draft")
	assert.Contains(t, err.Error(), "roll out the app's first release by hand in Play Console")
}

func TestAMissingBundleFailsBeforeAnEdit(t *testing.T) {
	t.Parallel()
	c, _, requests := fakePlay(t, play)
	_, err := upload(context.Background(), c, filepath.Join(t.TempDir(), "missing.aab"), []string{"internal"})
	require.Error(t, err)
	assert.Empty(t, requests())
}

// failing answers as play does, except that the request match picks fails
// with Play's error message and, when there's one, the reason Google's
// errors carry in their details.
func failing(match func(request) bool, status int, message string, reason ...string) func(http.ResponseWriter, request) {
	return func(w http.ResponseWriter, r request) {
		if match(r) {
			details := []any{}
			for _, reason := range reason {
				details = append(details, map[string]any{"@type": "type.googleapis.com/google.rpc.ErrorInfo", "reason": reason})
			}
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": status, "message": message, "details": details}})
			return
		}
		play(w, r)
	}
}

func isCommit(r request) bool { return strings.HasSuffix(r.path, ":commit") }

func TestAFailedCommitDeletesItsEdit(t *testing.T) {
	t.Parallel()
	c, _, requests := fakePlay(t, failing(isCommit, http.StatusBadRequest, "Something else."))
	_, err := upload(context.Background(), c, writeBundle(t), []string{"internal"})
	require.Error(t, err)
	last := requests()[len(requests())-1]
	assert.Equal(t, "DELETE /androidpublisher/v3/applications/com.shishobooks.shisho/edits/edit1", last.method+" "+last.path)
}

func TestErrorsSayWhatToDo(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		match   func(request) bool
		message string
		reason  string
		hint    string
	}{
		{"a review in progress", isCommit, "Precondition check failed.", "CHANGES_ALREADY_IN_REVIEW", "Play is reviewing earlier changes"},
		{"changes from the console", isCommit, "Changes cannot be sent for review automatically. Please set the query parameter changesNotSentForReview to true.", "", "send or discard them in Play Console"},
		{"an app Play doesn't know yet", func(r request) bool { return strings.HasSuffix(r.path, "/edits") }, "Package not found: com.shishobooks.shisho.", "", "its first bundle, which is uploaded by hand"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var reasons []string
			if tc.reason != "" {
				reasons = append(reasons, tc.reason)
			}
			c, _, _ := fakePlay(t, failing(tc.match, http.StatusBadRequest, tc.message, reasons...))
			_, err := upload(context.Background(), c, writeBundle(t), []string{"internal"})
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.message)
			assert.Contains(t, err.Error(), tc.hint)
		})
	}
}

func TestABundleWithNoVersionCodeFails(t *testing.T) {
	t.Parallel()
	c, _, requests := fakePlay(t, func(w http.ResponseWriter, r request) {
		if strings.HasSuffix(r.path, "/bundles") {
			_, _ = io.WriteString(w, `{"sha256":"abc"}`)
			return
		}
		play(w, r)
	})
	_, err := upload(context.Background(), c, writeBundle(t), []string{"internal"})
	require.Error(t, err)
	for _, r := range requests() {
		assert.NotEqual(t, http.MethodPut, r.method)
	}
}

func TestTracksAreNamed(t *testing.T) {
	t.Parallel()
	_, err := parseTracks("internal,")
	require.Error(t, err)
	tracks, err := parseTracks("internal, alpha")
	require.NoError(t, err)
	assert.Equal(t, []string{"internal", "alpha"}, tracks)
}

func TestTheBundleIsSentAgainWhenPlayRedirects(t *testing.T) {
	t.Parallel()
	c, _, requests := fakePlay(t, func(w http.ResponseWriter, r request) {
		if strings.HasSuffix(r.path, "/bundles") && !strings.Contains(r.query, "again") {
			w.Header().Set("Location", r.path+"?uploadType=media&again=1")
			w.WriteHeader(http.StatusTemporaryRedirect)
			return
		}
		play(w, r)
	})
	_, err := upload(context.Background(), c, writeBundle(t), []string{"internal"})
	require.NoError(t, err)
	var sent []string
	for _, r := range requests() {
		if strings.HasSuffix(r.path, "/bundles") {
			sent = append(sent, string(r.body))
		}
	}
	assert.Equal(t, []string{"the bundle", "the bundle"}, sent)
}
