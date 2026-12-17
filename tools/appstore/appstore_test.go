package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeStore is a store on handler, recording "METHOD path" of each request.
func fakeStore(t *testing.T, handler http.HandlerFunc) (*store, *[]string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	var requests []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return &store{appID: "app", client: &client{url: srv.URL, key: key, keyID: "KEY", issuerID: "issuer", http: srv.Client()}}, &requests
}

func reply(w http.ResponseWriter, body any) { _ = json.NewEncoder(w).Encode(body) }

func version(number, state string) resource {
	return resource{Type: "appStoreVersions", ID: number, Attributes: map[string]any{"versionString": number, "appVersionState": state}}
}

func TestTokenIsWhatAppleTakes(t *testing.T) {
	t.Parallel()
	s, _ := fakeStore(t, func(http.ResponseWriter, *http.Request) {})
	signed, err := s.token()
	require.NoError(t, err)
	parsed, err := jwt.Parse(signed, func(*jwt.Token) (any, error) { return &s.key.PublicKey, nil },
		jwt.WithAudience("appstoreconnect-v1"), jwt.WithIssuer("issuer"), jwt.WithExpirationRequired())
	require.NoError(t, err)
	assert.Equal(t, "ES256", parsed.Method.Alg())
	assert.Equal(t, "KEY", parsed.Header["kid"])
}

func TestDraft(t *testing.T) {
	t.Parallel()
	found, err := draft([]resource{version("0.1.0", "READY_FOR_DISTRIBUTION"), version("0.2.0", "REJECTED")})
	require.NoError(t, err)
	assert.Equal(t, "0.2.0", found.ID)

	found, err = draft([]resource{version("0.1.0", "READY_FOR_DISTRIBUTION")})
	require.NoError(t, err)
	assert.Nil(t, found, "a new version is made")

	found, err = draft([]resource{version("0.1.0", "READY_FOR_REVIEW")})
	require.NoError(t, err)
	assert.Equal(t, "0.1.0", found.ID, "a run that stopped before sending it can finish")

	for _, state := range []string{"IN_REVIEW", "WAITING_FOR_REVIEW", "PENDING_DEVELOPER_RELEASE"} {
		_, err = draft([]resource{version("0.1.0", state)})
		require.ErrorContains(t, err, state)
	}
}

func TestListFollowsPages(t *testing.T) {
	t.Parallel()
	var base string
	s, _ := fakeStore(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("cursor") == "" {
			reply(w, map[string]any{"data": []resource{{ID: "a"}}, "links": map[string]string{"next": base + "/v1/x?cursor=2"}})
			return
		}
		reply(w, map[string]any{"data": []resource{{ID: "b"}}})
	})
	base = s.url
	all, err := s.list(context.Background(), "/v1/x")
	require.NoError(t, err)
	assert.Len(t, all, 2)
}

func TestErrorsSayWhatAppleRefused(t *testing.T) {
	t.Parallel()
	s, _ := fakeStore(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = io.WriteString(w, `{"errors":[{"title":"Not ready","detail":"Missing pieces","meta":{"associatedErrors":{"/v1/x":[{"title":"Required","detail":"Set a category"}]}}}]}`)
	})
	err := s.update(context.Background(), resource{Type: "x", ID: "1"})
	require.ErrorContains(t, err, "Missing pieces")
	require.ErrorContains(t, err, "Set a category")
}

// writePNG writes a w by h PNG of one shade, with an alpha channel or
// without, and returns its bytes.
func writePNG(t *testing.T, path string, w, h int, alpha bool, shade uint8) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	opacity := uint8(255)
	if alpha {
		opacity = 128
	}
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = shade, shade, shade, opacity
	}
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	f, err := os.Create(path) //nolint:gosec // The test's own folder.
	require.NoError(t, err)
	require.NoError(t, (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(f, img))
	require.NoError(t, f.Close())
	data, err := os.ReadFile(path) //nolint:gosec // The file just written.
	require.NoError(t, err)
	return data
}

func TestScreenshotFilesTakeOnlyWhatAppleTakes(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		iphone  [2]int
		alpha   bool
		replace func(t *testing.T, path string)
		fails   string
	}{
		"a transparent palette entry": {iphone: [2]int{1320, 2868}, fails: "transparen", replace: func(t *testing.T, path string) {
			t.Helper()
			img := image.NewPaletted(image.Rect(0, 0, 1320, 2868), color.Palette{color.Transparent, color.Black})
			f, err := os.Create(path) //nolint:gosec // The test's own folder.
			require.NoError(t, err)
			require.NoError(t, png.Encode(f, img))
			require.NoError(t, f.Close())
		}},
		"a file cut short": {iphone: [2]int{1320, 2868}, fails: "PNG", replace: func(t *testing.T, path string) {
			t.Helper()
			data, err := os.ReadFile(path) //nolint:gosec // The test's own folder.
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(path, data[:len(data)/2], 0o644))
		}},
		"the framed sizes":         {iphone: [2]int{1320, 2868}},
		"another size Apple takes": {iphone: [2]int{1290, 2796}},
		"a size it doesn't":        {iphone: [2]int{1170, 2532}, fails: "1170x2532"},
		"an alpha channel":         {iphone: [2]int{1320, 2868}, alpha: true, fails: "alpha"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writePNG(t, filepath.Join(dir, "iphone", "1.png"), tc.iphone[0], tc.iphone[1], tc.alpha, 1)
			writePNG(t, filepath.Join(dir, "ipad", "1.png"), 2064, 2752, false, 1)
			if tc.replace != nil {
				tc.replace(t, filepath.Join(dir, "iphone", "1.png"))
			}
			_, err := screenshotFiles(dir)
			if tc.fails == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.fails)
			require.ErrorContains(t, err, filepath.Join("iphone", "1.png"))
		})
	}
}

func TestUploadScreenshots(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	iphoneImage := writePNG(t, filepath.Join(dir, "iphone", "1.png"), 1320, 2868, false, 10)
	ipadImage := writePNG(t, filepath.Join(dir, "ipad", "1.png"), 2064, 2752, false, 20)
	var sent strings.Builder
	var uploaded map[string]any
	sameState := "UPLOAD_COMPLETE"
	var s *store
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/appScreenshotSets"):
			reply(w, map[string]any{"data": []resource{
				{ID: "iphone-set", Attributes: map[string]any{"screenshotDisplayType": "APP_IPHONE_67"}},
				{ID: "ipad-set", Attributes: map[string]any{"screenshotDisplayType": "APP_IPAD_PRO_3GEN_129"}},
			}})
		case r.URL.Path == "/v1/appScreenshotSets/iphone-set/appScreenshots":
			reply(w, map[string]any{"data": []resource{{ID: "old", Attributes: map[string]any{"sourceFileChecksum": "stale"}}}})
		case r.URL.Path == "/v1/appScreenshotSets/ipad-set/appScreenshots":
			reply(w, map[string]any{"data": []resource{{ID: "same", Attributes: map[string]any{
				"sourceFileChecksum": checksum(ipadImage), "assetDeliveryState": map[string]any{"state": sameState}}}}})
		case r.Method == http.MethodPost:
			reply(w, map[string]any{"data": resource{ID: "new", Attributes: map[string]any{"uploadOperations": []map[string]any{
				{"method": "PUT", "url": s.url + "/part", "offset": 0, "length": 6},
				{"method": "PUT", "url": s.url + "/part", "offset": 6, "length": 6},
			}}}})
		case r.URL.Path == "/part":
			_, _ = io.Copy(&sent, r.Body)
			assert.Empty(t, r.Header.Get("Authorization"), "the token is only for Apple's API")
		case r.Method == http.MethodPatch:
			var body struct{ Data resource }
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			uploaded = body.Data.Attributes
		case r.Method == http.MethodGet:
			reply(w, map[string]any{"data": resource{ID: "new", Attributes: map[string]any{"assetDeliveryState": map[string]any{"state": "COMPLETE"}}}})
		}
	}
	var requests *[]string
	s, requests = fakeStore(t, handler)

	files, err := screenshotFiles(dir)
	require.NoError(t, err)
	require.NoError(t, s.uploadScreenshots(context.Background(), "local", files))
	assert.Equal(t, string(iphoneImage[:12]), sent.String())
	assert.Equal(t, checksum(iphoneImage), uploaded["sourceFileChecksum"])
	assert.Contains(t, *requests, "DELETE /v1/appScreenshots/old")
	assert.NotContains(t, *requests, "DELETE /v1/appScreenshots/same", "an unchanged set is left alone")
	assert.Contains(t, *requests, "GET /v1/appScreenshots/same", "once Apple has checked it")

	// Apple's refusal leaves the file's checksum in place.
	sameState = "FAILED"
	require.NoError(t, s.uploadScreenshots(context.Background(), "local", files))
	assert.Contains(t, *requests, "DELETE /v1/appScreenshots/same", "a refused one is sent again")

	_, err = screenshotFiles(t.TempDir())
	require.Error(t, err)
}

// reviewItem is the item of a review submission that holds the version.
func reviewItem(version, state string) map[string]any {
	return map[string]any{"type": "reviewSubmissionItems", "id": "item", "attributes": map[string]any{"state": state},
		"relationships": map[string]any{"appStoreVersion": map[string]any{"data": map[string]string{"type": "appStoreVersions", "id": version}}}}
}

func TestSubmit(t *testing.T) {
	t.Parallel()
	submission := func(id, state string) resource {
		return resource{Type: "reviewSubmissions", ID: id, Attributes: map[string]any{"state": state}}
	}
	event := map[string]any{"type": "reviewSubmissionItems", "id": "event", "attributes": map[string]any{"state": "READY_FOR_REVIEW"}}
	for name, tc := range map[string]struct {
		open  []resource
		items map[string][]map[string]any
		want  []string
		fails bool
	}{
		"one a run didn't send is sent": {
			open:  []resource{submission("a", "READY_FOR_REVIEW")},
			items: map[string][]map[string]any{"a": {reviewItem("version", "READY_FOR_REVIEW")}},
			want:  []string{"GET /v1/reviewSubmissions/a/items", "PATCH /v1/reviewSubmissions/a"},
		},
		"a rejected one is resolved and sent again": {
			open:  []resource{submission("a", "UNRESOLVED_ISSUES")},
			items: map[string][]map[string]any{"a": {reviewItem("version", "REJECTED")}},
			want:  []string{"GET /v1/reviewSubmissions/a/items", "PATCH /v1/reviewSubmissionItems/item", "PATCH /v1/reviewSubmissions/a"},
		},
		"another thing's submission is left alone": {
			open:  []resource{submission("a", "READY_FOR_REVIEW"), submission("b", "UNRESOLVED_ISSUES")},
			items: map[string][]map[string]any{"a": {event}, "b": {reviewItem("other", "REJECTED")}},
			want: []string{"GET /v1/reviewSubmissions/a/items", "GET /v1/reviewSubmissions/b/items",
				"POST /v1/reviewSubmissions", "POST /v1/reviewSubmissionItems", "PATCH /v1/reviewSubmissions/new"},
		},
		"one with more in it is left to the maintainer": {
			open:  []resource{submission("a", "READY_FOR_REVIEW")},
			items: map[string][]map[string]any{"a": {reviewItem("version", "READY_FOR_REVIEW"), event}},
			want:  []string{"GET /v1/reviewSubmissions/a/items"},
			fails: true,
		},
		"one with an accepted event in it is left to the maintainer": {
			open: []resource{submission("a", "UNRESOLVED_ISSUES")},
			items: map[string][]map[string]any{"a": {reviewItem("version", "REJECTED"),
				{"type": "reviewSubmissionItems", "id": "event", "attributes": map[string]any{"state": "ACCEPTED"}}}},
			want:  []string{"GET /v1/reviewSubmissions/a/items"},
			fails: true,
		},
		"an empty one is used": {
			open:  []resource{submission("a", "READY_FOR_REVIEW")},
			items: map[string][]map[string]any{},
			want:  []string{"GET /v1/reviewSubmissions/a/items", "POST /v1/reviewSubmissionItems", "PATCH /v1/reviewSubmissions/a"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, requests := fakeStore(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodPost:
					reply(w, map[string]any{"data": resource{ID: "new"}})
				case r.URL.Path == "/v1/reviewSubmissions":
					reply(w, map[string]any{"data": tc.open})
				case r.Method == http.MethodGet:
					assert.Equal(t, "appStoreVersion", r.URL.Query().Get("include"), "Apple sends what an item holds only when asked")
					reply(w, map[string]any{"data": tc.items[strings.Split(r.URL.Path, "/")[3]]})
				}
			})
			_, _, err := s.findSubmission(context.Background(), "version")
			assert.Equal(t, tc.fails, err != nil, "-check refuses what sending would: %v", err)
			for _, request := range *requests {
				assert.True(t, strings.HasPrefix(request, "GET "), "-check changes nothing: %s", request)
			}
			*requests = (*requests)[:0]

			err = s.submit(context.Background(), "version")
			assert.Equal(t, tc.fails, err != nil, err)
			assert.Equal(t, append([]string{"GET /v1/reviewSubmissions"}, tc.want...), *requests)
		})
	}
}

func TestPrepareVersion(t *testing.T) {
	t.Parallel()
	var sent resource
	s, requests := fakeStore(t, func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Data resource }
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		sent = body.Data
		reply(w, map[string]any{"data": resource{ID: "new"}})
	})
	ctx := context.Background()
	existing := version("1.0", "PREPARE_FOR_SUBMISSION")
	id, err := s.prepareVersion(ctx, &existing, "0.1.0")
	require.NoError(t, err)
	assert.Equal(t, "1.0", id)
	assert.Equal(t, map[string]any{"versionString": "0.1.0", "releaseType": "MANUAL"}, sent.Attributes)

	id, err = s.prepareVersion(ctx, nil, "0.2.0")
	require.NoError(t, err)
	assert.Equal(t, "new", id)
	assert.Equal(t, map[string]any{"versionString": "0.2.0", "releaseType": "MANUAL", "platform": "IOS"}, sent.Attributes)
	assert.Equal(t, []string{"PATCH /v1/appStoreVersions/1.0", "POST /v1/appStoreVersions"}, *requests)
}

func TestUploadText(t *testing.T) {
	t.Parallel()
	sent := map[string]resource{}
	s, _ := fakeStore(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPatch:
			var body struct{ Data resource }
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			sent[r.URL.Path] = body.Data
		case strings.HasSuffix(r.URL.Path, "/appInfos"):
			reply(w, map[string]any{"data": []resource{
				{ID: "live", Attributes: map[string]any{"state": "READY_FOR_DISTRIBUTION"}},
				{ID: "next", Attributes: map[string]any{"state": "PREPARE_FOR_SUBMISSION"}},
			}})
		default:
			id := strings.Split(r.URL.Path, "/")[3]
			reply(w, map[string]any{"data": []resource{
				{Type: "texts", ID: id + "-fr", Attributes: map[string]any{"locale": "fr-FR"}},
				{Type: "texts", ID: id + "-en", Attributes: map[string]any{"locale": locale}},
			}})
		}
	})
	ctx := context.Background()
	local, err := s.uploadText(ctx, "version", listing{description: "About", subtitle: "Books", marketingURL: "https://example.com"}, "")
	require.NoError(t, err)
	assert.Equal(t, "version-en", local)
	assert.Equal(t, "About", sent["/v1/texts/version-en"].Attributes["description"])
	assert.Equal(t, "https://example.com", sent["/v1/texts/version-en"].Attributes["marketingUrl"], "the listing's Developer Website link")
	assert.NotContains(t, sent["/v1/texts/version-en"].Attributes, "whatsNew", "the first version takes none")
	assert.Equal(t, "Books", sent["/v1/texts/next-en"].Attributes["subtitle"], "the listing that takes changes, not the one in the store")

	_, err = s.uploadText(ctx, "version", listing{}, "- New.")
	require.NoError(t, err)
	assert.Equal(t, "- New.", sent["/v1/texts/version-en"].Attributes["whatsNew"])
}

func TestNewestBuildReadsOnePage(t *testing.T) {
	t.Parallel()
	s, requests := fakeStore(t, func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]any{"data": []resource{{ID: "newest"}}, "links": map[string]string{"next": "http://" + r.Host + "/v1/builds?cursor=2"}})
	})
	build, err := s.newestBuild(context.Background(), "0.1.0")
	require.NoError(t, err)
	assert.Equal(t, "newest", build.ID)
	assert.Len(t, *requests, 1)
}

func TestBuildFindsTheNumber(t *testing.T) {
	t.Parallel()
	var query url.Values
	s, _ := fakeStore(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		if query.Get("filter[version]") == "82" {
			reply(w, map[string]any{"data": []resource{{ID: "picked"}}})
			return
		}
		reply(w, map[string]any{"data": []resource{}})
	})
	build, err := s.build(context.Background(), "0.2.0", "82")
	require.NoError(t, err)
	assert.Equal(t, "picked", build.ID)
	assert.Equal(t, "0.2.0", query.Get("filter[preReleaseVersion.version]"), "a build of the version in development")
	assert.Equal(t, "app", query.Get("filter[app]"))
	assert.Equal(t, "VALID", query.Get("filter[processingState]"))
	assert.Equal(t, "false", query.Get("filter[expired]"))

	_, err = s.build(context.Background(), "0.2.0", "81")
	require.ErrorContains(t, err, "81")
}

func TestPickBuild(t *testing.T) {
	t.Parallel()
	s, _ := fakeStore(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/build"):
			reply(w, map[string]any{"data": resource{ID: "staged", Attributes: map[string]any{"version": "80"}}})
		case r.URL.Query().Get("filter[version]") != "":
			reply(w, map[string]any{"data": []resource{{ID: "numbered", Attributes: map[string]any{"version": r.URL.Query().Get("filter[version]")}}}})
		default:
			reply(w, map[string]any{"data": []resource{{ID: "newest", Attributes: map[string]any{"version": "85"}}}})
		}
	})
	ctx := context.Background()
	staged := version("0.2.0", "READY_FOR_REVIEW")
	for name, tc := range map[string]struct {
		staged *resource
		number string
		want   string
	}{
		"the newest":                     {want: "newest"},
		"the one numbered":               {number: "82", want: "numbered"},
		"the one in a submission":        {staged: &staged, want: "staged"},
		"the one in a submission, named": {staged: &staged, number: "80", want: "staged"},
	} {
		build, err := s.pickBuild(ctx, tc.staged, "0.2.0", tc.number)
		require.NoError(t, err, name)
		assert.Equal(t, tc.want, build.ID, name)
	}
	_, err := s.pickBuild(ctx, &staged, "0.2.0", "82")
	require.ErrorContains(t, err, "80", "a submission holds its build")
	require.ErrorContains(t, err, "take it out")
}

func TestStagedBuild(t *testing.T) {
	t.Parallel()
	s, _ := fakeStore(t, func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"data": resource{ID: "attached"}})
	})
	staged := version("0.1.0", "READY_FOR_REVIEW")
	build, err := s.stagedBuild(context.Background(), &staged, "0.1.0")
	require.NoError(t, err)
	assert.Equal(t, "attached", build.ID)
	_, err = s.stagedBuild(context.Background(), &staged, "0.2.0")
	require.ErrorContains(t, err, "0.1.0")
}

func TestApproved(t *testing.T) {
	t.Parallel()
	for state, released := range map[string]bool{"PENDING_DEVELOPER_RELEASE": false, "READY_FOR_DISTRIBUTION": true, "PROCESSING_FOR_DISTRIBUTION": true} {
		found, got, err := approved([]resource{version("0.2.0", "IN_REVIEW"), version("0.1.0", state)}, "0.1.0")
		require.NoError(t, err)
		assert.Equal(t, "0.1.0", found.ID)
		assert.Equal(t, released, got, state)
	}
	_, _, err := approved([]resource{version("0.1.0", "IN_REVIEW")}, "0.1.0")
	require.ErrorContains(t, err, "IN_REVIEW")
	_, _, err = approved(nil, "0.1.0")
	require.Error(t, err)
}

// testRepo is a checkout with an origin, on master, with one commit.
func testRepo(t *testing.T) (r repo, head string) {
	t.Helper()
	ctx := context.Background()
	origin, root := t.TempDir(), t.TempDir()
	_, err := repo{origin}.git(ctx, "init", "-q", "--bare", "-b", "master")
	require.NoError(t, err)
	r = repo{root}
	for _, args := range [][]string{
		{"init", "-q", "-b", "master"},
		{"config", "user.name", "Test"},
		{"config", "user.email", "test@example.com"},
		{"config", "commit.gpgsign", "false"},
		{"config", "tag.gpgsign", "false"},
		{"remote", "add", "origin", origin},
		{"commit", "-q", "--allow-empty", "-m", "First"},
		{"push", "-q", "origin", "master"},
	} {
		_, err := r.git(ctx, args...)
		require.NoError(t, err)
	}
	head, err = r.git(ctx, "rev-parse", "HEAD")
	require.NoError(t, err)
	return r, head
}

func TestPushTag(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, commit := testRepo(t)
	_, err := r.git(ctx, "commit", "-q", "--allow-empty", "-m", "Second")
	require.NoError(t, err)

	require.NoError(t, r.pushTag(ctx, "ios-v0.1.0", commit))
	require.NoError(t, r.pushTag(ctx, "ios-v0.1.0", commit), "a run again finds it done")
	remote, err := r.git(ctx, "ls-remote", "origin", "refs/tags/ios-v0.1.0^{}")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(remote, commit), "the build's commit is tagged, not HEAD")

	head, err := r.git(ctx, "rev-parse", "HEAD")
	require.NoError(t, err)
	require.ErrorContains(t, r.checkTag(ctx, "ios-v0.1.0", head), "ios-v0.1.0")
	last, err := r.lastRelease(ctx, "HEAD")
	require.NoError(t, err)
	assert.Equal(t, "ios-v0.1.0", last)
}

func TestCommitAndPush(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, _ := testRepo(t)
	require.NoError(t, writeFile(r.path("notes.txt"), []byte("- New.\n")))
	require.NoError(t, r.commitAndPush(ctx, "[Release] ios-v0.1.0", "notes.txt"))
	require.NoError(t, r.ready(ctx))
	head, err := r.git(ctx, "rev-parse", "HEAD")
	require.NoError(t, err)
	require.NoError(t, r.commitAndPush(ctx, "[Release] ios-v0.1.0", "notes.txt"), "a run again makes no second commit")
	again, err := r.git(ctx, "rev-parse", "HEAD")
	require.NoError(t, err)
	assert.Equal(t, head, again)

	require.NoError(t, writeFile(r.path("stray.txt"), nil))
	require.ErrorContains(t, r.ready(ctx), "stray.txt")
}

func TestCommitAndPushAfterMasterMoved(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, _ := testRepo(t)
	origin, err := r.git(ctx, "remote", "get-url", "origin")
	require.NoError(t, err)
	other := repo{t.TempDir()}
	for _, args := range [][]string{
		{"clone", "-q", origin, "."},
		{"-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false",
			"commit", "-q", "--allow-empty", "-m", "Merged meanwhile"},
		{"push", "-q", "origin", "master"},
	} {
		_, err := other.git(ctx, args...)
		require.NoError(t, err)
	}

	require.NoError(t, writeFile(r.path("notes.txt"), []byte("- New.\n")))
	require.NoError(t, r.commitAndPush(ctx, "[Release] ios-v0.1.0", "notes.txt"))
	require.NoError(t, r.ready(ctx), "master matches origin's again")
	log, err := r.git(ctx, "log", "--format=%s", "origin/master")
	require.NoError(t, err)
	assert.Equal(t, "[Release] ios-v0.1.0\nMerged meanwhile\nFirst", log)
}

func TestOnMaster(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, first := testRepo(t)
	_, err := r.git(ctx, "commit", "-q", "--allow-empty", "-m", "Not pushed")
	require.NoError(t, err)
	unpushed, err := r.git(ctx, "rev-parse", "HEAD")
	require.NoError(t, err)

	require.NoError(t, r.onMaster(ctx, first), "a commit of origin's master")
	require.ErrorContains(t, r.onMaster(ctx, unpushed), "isn't on master", "master as origin has it, not this checkout's")
	require.ErrorContains(t, r.onMaster(ctx, strings.Repeat("ab", 20)), "fetch", "a commit this clone doesn't have")

	alone := repo{t.TempDir()}
	for _, args := range [][]string{
		{"init", "-q", "-b", "master"},
		{"-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "First"},
	} {
		_, err := alone.git(ctx, args...)
		require.NoError(t, err)
	}
	head, err := alone.git(ctx, "rev-parse", "HEAD")
	require.NoError(t, err)
	require.ErrorContains(t, alone.onMaster(ctx, head), "origin/master", "git's own word on a clone with no origin")
}

func TestDraftsAreTheBuilds(t *testing.T) {
	t.Parallel()
	r := repo{t.TempDir()}
	assert.NotEqual(t, r.draftPath("0.2.0", "82"), r.draftPath("0.2.0", "85"), "a draft for one build isn't another's")
}

func TestMinimumServerAtTheBuild(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, _ := testRepo(t)
	commit := func(server string) string {
		t.Helper()
		require.NoError(t, writeFile(r.path(installFile), []byte(`static let minimumServerVersion = "`+server+`"`)))
		_, err := r.git(ctx, "add", "--", installFile)
		require.NoError(t, err)
		_, err = r.git(ctx, "commit", "-q", "-m", "Need "+server)
		require.NoError(t, err)
		head, err := r.git(ctx, "rev-parse", "HEAD")
		require.NoError(t, err)
		return head
	}
	built := commit("0.10.0")
	commit("0.11.0")
	server, err := r.minimumServer(ctx, built)
	require.NoError(t, err)
	assert.Equal(t, "0.10.0", server, "what the build needs, not master's newer app")
}

func TestReleaseRefusesStrayArguments(t *testing.T) {
	t.Parallel()
	err := release(context.Background(), nil, repo{t.TempDir()}, []string{"-build", "82", "--", "-screenshots", "framed"})
	require.ErrorContains(t, err, "-screenshots", "a second -- would drop the flags after it")
}

func TestChangesStopAtTheBuild(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, _ := testRepo(t)
	_, err := r.git(ctx, "tag", "ios-v0.1.0")
	require.NoError(t, err)
	built := appCommit(t, r, "mobile/ios/Shisho/A.swift", "In the build")
	appCommit(t, r, "mobile/ios/Shisho/B.swift", "After the build")

	changes, err := r.changes(ctx, "ios-v0.1.0", built)
	require.NoError(t, err)
	assert.Contains(t, changes, "In the build")
	assert.NotContains(t, changes, "After the build")
}

func TestChangesLeaveOutReleaseCommits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, _ := testRepo(t)
	_, err := r.git(ctx, "tag", "ios-v0.1.0")
	require.NoError(t, err)
	appCommit(t, r, "mobile/ios/Config/Shisho.xcconfig", "[Release] Move on from ios-v0.1.0 to 0.2.0")
	appCommit(t, r, "mobile/ios/Shisho/B.swift", "[Fix] Quote a release\n\n[Release] ios-v0.1.0 shipped this bug.")
	head := appCommit(t, r, "mobile/ios/Shisho/A.swift", "[Feature] A change")

	changes, err := r.changes(ctx, "ios-v0.1.0", head)
	require.NoError(t, err)
	assert.Contains(t, changes, "A change")
	assert.Contains(t, changes, "Quote a release", "only the subject marks a release commit")
	assert.Contains(t, changes, "shipped this bug", "bodies stay in the changes")
	assert.NotContains(t, changes, "Move on from", "a release commit says nothing What's New should")

	list, err := r.appLog(ctx, "--format=%s", "ios-v0.1.0", head)
	require.NoError(t, err)
	assert.Equal(t, "[Feature] A change\n[Fix] Quote a release", list, "the preview counts only real changes, newest first")
}

func TestChangesIgnoreShowSignature(t *testing.T) {
	t.Parallel()
	keygen, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Skip("signing a commit needs ssh-keygen")
	}
	ctx := context.Background()
	r, _ := testRepo(t)
	_, err = r.git(ctx, "tag", "ios-v0.1.0")
	require.NoError(t, err)
	key := filepath.Join(t.TempDir(), "key")
	require.NoError(t, exec.CommandContext(ctx, keygen, "-q", "-t", "ed25519", "-N", "", "-f", key).Run())
	for _, args := range [][]string{
		{"config", "gpg.format", "ssh"},
		// Pinned, so a signing program in someone's own config isn't used.
		{"config", "gpg.ssh.program", keygen},
		{"config", "user.signingkey", key},
		{"config", "commit.gpgsign", "true"},
		// Someone's own git config can show signatures in every log, which
		// prints lines among the commits.
		{"config", "log.showSignature", "true"},
	} {
		_, err := r.git(ctx, args...)
		require.NoError(t, err)
	}
	head := appCommit(t, r, "mobile/ios/Shisho/A.swift", "[Feature] A signed change")

	list, err := r.appLog(ctx, "--format=%s", "ios-v0.1.0", head)
	require.NoError(t, err)
	assert.Equal(t, "[Feature] A signed change", list)
	changes, err := r.changes(ctx, "ios-v0.1.0", head)
	require.NoError(t, err)
	assert.Equal(t, "[Feature] A signed change\n\n\n---", changes)
}

// appCommit commits file in r, named subject, and returns its hash.
func appCommit(t *testing.T, r repo, file, subject string) string {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, writeFile(r.path(file), []byte(subject)))
	_, err := r.git(ctx, "add", "--", file)
	require.NoError(t, err)
	_, err = r.git(ctx, "commit", "-q", "-m", subject)
	require.NoError(t, err)
	head, err := r.git(ctx, "rev-parse", "HEAD")
	require.NoError(t, err)
	return head
}

func TestResolveTakesBuildsAndRefs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, first := testRepo(t)
	_, err := r.git(ctx, "tag", "ios-v0.1.0")
	require.NoError(t, err)
	builds := func(_ context.Context, number string) (string, error) {
		if number == "84" {
			return first, nil
		}
		return "", errors.Errorf("no TestFlight run %s", number)
	}

	commit, name, err := r.resolve(ctx, "84", builds)
	require.NoError(t, err)
	assert.Equal(t, first, commit, "a number is a TestFlight build")
	assert.Equal(t, "build 84", name)
	_, _, err = r.resolve(ctx, "86", builds)
	require.ErrorContains(t, err, "86")
	_, err = r.git(ctx, "tag", "85")
	require.NoError(t, err)
	commit, name, err = r.resolve(ctx, "85", builds)
	require.NoError(t, err)
	assert.Equal(t, first, commit, "a number that's no build but git knows, such as a short hash")
	assert.Equal(t, "85", name, "not called a build")

	commit, _, err = r.resolve(ctx, "ios-v0.1.0", builds)
	require.NoError(t, err)
	assert.Equal(t, first, commit, "a tag is its commit")
	_, _, err = r.resolve(ctx, "no-such-ref", builds)
	require.ErrorContains(t, err, "no-such-ref")
}

// previewRepo has a release tag and, pushed after it, an app commit that
// build 84 came from, a server one, a test one, and another app one, then
// an app commit, build 99's, that isn't pushed.
func previewRepo(t *testing.T) (r repo, sources changeSources, prompts *[]string) {
	t.Helper()
	ctx := context.Background()
	r, _ = testRepo(t)
	appCommit(t, r, installFile, `static let minimumServerVersion = "0.10.0"`)
	_, err := r.git(ctx, "tag", "ios-v0.1.0")
	require.NoError(t, err)
	inBuild := appCommit(t, r, "mobile/ios/Shisho/A.swift", "In build 84")
	appCommit(t, r, "pkg/server.go", "Only the server")
	appCommit(t, r, "mobile/ios/ShishoTests/ATests.swift", "Only the tests")
	appCommit(t, r, "mobile/ios/Shisho/B.swift", "After build 84")
	_, err = r.git(ctx, "push", "-q", "origin", "master")
	require.NoError(t, err)
	unpushed := appCommit(t, r, "mobile/ios/Shisho/C.swift", "Not pushed")
	prompts = &[]string{}
	sources = changeSources{
		build: func(_ context.Context, number string) (string, error) {
			switch number {
			case "84":
				return inBuild, nil
			case "99":
				return unpushed, nil
			}
			return "", errors.Errorf("no TestFlight build %s", number)
		},
		draft: func(_ context.Context, prompt, changes string) (string, error) {
			*prompts = append(*prompts, prompt)
			return "Drafted from:\n" + changes, nil
		},
	}
	return r, sources, prompts
}

func TestPreviewListsTheAppsChanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, sources, prompts := previewRepo(t)

	var out bytes.Buffer
	require.NoError(t, previewChanges(ctx, r, nil, sources, &out))
	listed, drafted, _ := strings.Cut(out.String(), "Drafted from:")
	assert.Contains(t, listed, "ios-v0.1.0", "the last release by default, with no API key")
	assert.Contains(t, listed, "2 commits")
	assert.Contains(t, listed, "In build 84")
	assert.Contains(t, listed, "After build 84")
	assert.NotContains(t, out.String(), "Only the server", "the paths TestFlight builds the app from")
	assert.NotContains(t, out.String(), "Only the tests")
	assert.NotContains(t, out.String(), "Not pushed", "up to origin's master, not this checkout")
	assert.Contains(t, drafted, "In build 84", "What's New is drafted from the same commits")
	assert.Len(t, *prompts, 1)

	out.Reset()
	require.NoError(t, previewChanges(ctx, r, []string{"-since", "84"}, sources, &out))
	assert.Contains(t, out.String(), "1 commit")
	assert.NotContains(t, out.String(), "In build 84", "after the build, not including it")
	assert.Contains(t, out.String(), "After build 84")

	out.Reset()
	require.NoError(t, previewChanges(ctx, r, []string{"-since", "origin/master"}, sources, &out))
	assert.Contains(t, out.String(), "No app changes")
	assert.Len(t, *prompts, 2, "nothing to draft")

	require.ErrorContains(t, previewChanges(ctx, r, []string{"-since", "99"}, sources, &out), "isn't before",
		"a start after the end, or off its history, isn't an empty range")

	require.ErrorContains(t, previewChanges(ctx, r, []string{"-since", "84", "--", "-until", "84"}, sources, &out), "-until")
}

func TestPreviewStartsAfterTheSubmittedBuild(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, sources, _ := previewRepo(t)
	inBuild, err := sources.build(ctx, "84")
	require.NoError(t, err)
	sources.submitted = func(context.Context) (string, string, string, error) { return "0.2.0", "84", inBuild, nil }

	var out bytes.Buffer
	require.NoError(t, previewChanges(ctx, r, nil, sources, &out))
	assert.Contains(t, out.String(), "0.2.0, build 84", "the version sent to Apple, though it isn't tagged until it's published")
	assert.Contains(t, out.String(), "After build 84")
	assert.NotContains(t, out.String(), "In build 84")

	out.Reset()
	require.NoError(t, previewChanges(ctx, r, []string{"-until", "ios-v0.1.0"}, sources, &out))
	assert.Contains(t, out.String(), "No app changes after ios-v0.1.0", "the last release before the end, when the submitted build is after it")

	sources.submitted = func(context.Context) (string, string, string, error) { return "", "", "", nil }
	out.Reset()
	require.NoError(t, previewChanges(ctx, r, nil, sources, &out))
	assert.Contains(t, out.String(), "ios-v0.1.0", "the last release, when App Store Connect has none")

	sources.submitted = func(context.Context) (string, string, string, error) {
		return "", "", "", errors.New("App Store Connect is down")
	}
	require.ErrorContains(t, previewChanges(ctx, r, nil, sources, &out), "down", "not the tag, which may hide what's in review")
}

// Not parallel: it sets the environment.
func TestSubmittedSourceNeedsTheKey(t *testing.T) {
	t.Setenv("APP_STORE_CONNECT_KEY_ID", "")
	t.Setenv("APP_STORE_CONNECT_ISSUER_ID", "")
	assert.Nil(t, submittedSource(), "no key, so the last release's tag")

	t.Setenv("APP_STORE_CONNECT_KEY_ID", "KEY")
	source := submittedSource()
	require.NotNil(t, source, "half a key is a broken one, not none")
	_, number, _, err := source(context.Background())
	require.ErrorContains(t, err, "APP_STORE_CONNECT_ISSUER_ID")
	assert.Empty(t, number)
}

func TestSubmittedBuildNeedsANumber(t *testing.T) {
	t.Parallel()
	s, _ := fakeStore(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/build") {
			reply(w, map[string]any{"data": resource{ID: "attached"}})
			return
		}
		reply(w, map[string]any{"data": []resource{version("0.2.0", "IN_REVIEW")}})
	})
	_, _, err := s.submittedBuild(context.Background())
	require.ErrorContains(t, err, "0.2.0", "not the tag, as if nothing were in review")
}

func TestServersBeforeTheApp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, before := testRepo(t)
	appCommit(t, r, installFile, `static let minimumServerVersion = "0.10.0"`)
	head, err := r.git(ctx, "rev-parse", "HEAD")
	require.NoError(t, err)
	got, err := r.servers(ctx, before, head)
	require.NoError(t, err)
	assert.Equal(t, servers{was: "0.10.0", now: "0.10.0"}, got, "a range from before the app names no server")
	got, err = r.servers(ctx, before, before)
	require.NoError(t, err)
	assert.Equal(t, servers{}, got, "nor does one that ends before it")
}

func TestIsBuildNumber(t *testing.T) {
	t.Parallel()
	assert.True(t, isBuildNumber("84"))
	assert.False(t, isBuildNumber("123456789"), "a short hash of only digits, as the list prints them")
	assert.False(t, isBuildNumber("ios-v0.1.0"))
	assert.False(t, isBuildNumber(""))
}

func TestUploaded(t *testing.T) {
	t.Parallel()
	view := func(upload, step string) []byte {
		return []byte(`{"jobs":[{"name":"iOS app changes","conclusion":"success","steps":[]},` +
			`{"name":"Upload to TestFlight","conclusion":"` + upload + `","steps":[{"name":"Archive","conclusion":"success"},{"name":"Sign and upload","conclusion":"` + step + `"},{"name":"Summarize","conclusion":"failure"}]}]}`)
	}
	ran, err := uploaded(view("failure", "success"))
	require.NoError(t, err)
	assert.True(t, ran, "the upload went through, whatever failed after it")
	ran, err = uploaded(view("skipped", "skipped"))
	require.NoError(t, err)
	assert.False(t, ran, "a run that found no app change made no build")
	ran, err = uploaded(view("failure", "failure"))
	require.NoError(t, err)
	assert.False(t, ran)
}

func TestSubmitted(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		versions []resource
		want     string
	}{
		"in review":            {[]resource{version("0.1.0", "READY_FOR_DISTRIBUTION"), version("0.2.0", "WAITING_FOR_REVIEW")}, "0.2.0"},
		"approved":             {[]resource{version("0.2.0", "PENDING_DEVELOPER_RELEASE"), version("0.1.0", "READY_FOR_DISTRIBUTION")}, "0.2.0"},
		"in preparation":       {[]resource{version("0.1.0", "READY_FOR_DISTRIBUTION"), version("0.2.0", "PREPARE_FOR_SUBMISSION")}, "0.1.0"},
		"rejected":             {[]resource{version("0.1.0", "READY_FOR_DISTRIBUTION"), version("0.2.0", "REJECTED")}, "0.1.0"},
		"staged and not sent":  {[]resource{version("0.1.0", "READY_FOR_DISTRIBUTION"), version("0.2.0", staged)}, "0.1.0"},
		"by version, not text": {[]resource{version("0.10.0", "READY_FOR_DISTRIBUTION"), version("0.9.0", "READY_FOR_DISTRIBUTION")}, "0.10.0"},
		"none":                 {[]resource{version("0.1.0", "PREPARE_FOR_SUBMISSION")}, ""},
		"not with Apple yet":   {[]resource{version("0.1.0", "READY_FOR_DISTRIBUTION"), version("0.2.0", "WAITING_FOR_EXPORT_COMPLIANCE")}, "0.1.0"},
		"a state Apple adds":   {[]resource{version("0.1.0", "READY_FOR_DISTRIBUTION"), version("0.2.0", "SOMETHING_NEW")}, "0.1.0"},
	} {
		got, err := submitted(tc.versions)
		require.NoError(t, err, name)
		if tc.want == "" {
			assert.Nil(t, got, name)
			continue
		}
		require.NotNil(t, got, name)
		assert.Equal(t, tc.want, got.attr("versionString"), name)
	}
}

func TestPreviewNeedsARelease(t *testing.T) {
	t.Parallel()
	r, _ := testRepo(t)
	err := previewChanges(context.Background(), r, nil, changeSources{}, io.Discard)
	require.ErrorContains(t, err, "-since", "before the first release, it asks where to start")
}

func TestTakesBuilds(t *testing.T) {
	t.Parallel()
	for state, takes := range map[string]bool{
		"PREPARE_FOR_SUBMISSION": true, "WAITING_FOR_REVIEW": true, "IN_REVIEW": true, "REJECTED": true,
		"PENDING_DEVELOPER_RELEASE": false, "PROCESSING_FOR_DISTRIBUTION": false, "READY_FOR_DISTRIBUTION": false,
	} {
		err := takesBuilds([]resource{version("0.1.0", "READY_FOR_DISTRIBUTION"), version("0.2.0", state)}, "0.2.0")
		if takes {
			require.NoError(t, err, state)
		} else {
			require.ErrorContains(t, err, "mise ios:publish", state)
		}
	}
	for state, publishes := range map[string]bool{
		"PENDING_DEVELOPER_RELEASE": true, "READY_FOR_DISTRIBUTION": true, "PROCESSING_FOR_DISTRIBUTION": true,
		"ACCEPTED": false, "PENDING_APPLE_RELEASE": false, "REPLACED_WITH_NEW_VERSION": false,
	} {
		err := takesBuilds([]resource{version("0.2.0", state)}, "0.2.0")
		_, _, refused := approved([]resource{version("0.2.0", state)}, "0.2.0")
		assert.Equal(t, publishes, refused == nil, "ios:publish takes %s", state)
		if publishes {
			assert.NotContains(t, err.Error(), "can't release", state)
		} else {
			require.ErrorContains(t, err, "can't release it yet", "ios:publish refuses %s, so the advice can't stop at it", state)
		}
	}
	require.NoError(t, takesBuilds([]resource{version("0.1.0", "READY_FOR_DISTRIBUTION")}, "0.2.0"), "a version App Store Connect hasn't heard of yet")
}

func TestIsLater(t *testing.T) {
	t.Parallel()
	for next, want := range map[string]bool{"0.2.0": true, "0.1.1": true, "1.0.0": true, "0.10.0": true, "0.1.0": false, "0.0.9": false} {
		got, err := isLater(next, "0.1.0")
		require.NoError(t, err)
		assert.Equal(t, want, got, next)
	}
	for _, next := range []string{"v0.2.0", "0.2.0-beta", "a.5.b", "0.2"} {
		_, err := isLater(next, "0.1.0")
		require.Error(t, err, next)
	}
}

func TestVersions(t *testing.T) {
	t.Parallel()
	r := repo{t.TempDir()}
	require.NoError(t, writeFile(r.path(xcconfig), []byte("// 1.2.3\nMARKETING_VERSION = 0.1.0\nCURRENT_PROJECT_VERSION = 1\n")))
	got, err := r.version()
	require.NoError(t, err)
	assert.Equal(t, "0.1.0", got)
	next, err := nextMinor(got)
	require.NoError(t, err)
	assert.Equal(t, "0.2.0", next)
	require.NoError(t, r.setVersion(next))
	data, err := os.ReadFile(r.path(xcconfig))
	require.NoError(t, err)
	assert.Equal(t, "// 1.2.3\nMARKETING_VERSION = 0.2.0\nCURRENT_PROJECT_VERSION = 1\n", string(data))
}

func TestCheckNotes(t *testing.T) {
	t.Parallel()
	same := servers{was: "0.10.0", now: "0.10.0"}
	require.NoError(t, checkNotes("- Faster.", same), "no need to name a server that hasn't changed")
	for _, notes := range []string{"", "- Faster " + string(rune(0x2014)) + " and smoother.", strings.Repeat("x", maxNotes+1)} {
		require.Error(t, checkNotes(notes, same))
	}

	raised := servers{was: "0.10.0", now: "0.12.1", raised: true}
	require.ErrorContains(t, checkNotes("- Faster.", raised), "Shisho 0.12.1", "a release that raises it says so, even in notes edited or kept from a rejected build")
	require.Error(t, checkNotes("- Fixed syncing with Shisho 0.12.1 libraries.", raised), "a passing mention isn't the requirement")
	require.Error(t, checkNotes("- Faster.\n\nNeeds Shisho 0.12.10 or newer on your server.", raised), "another version that starts the same")
	require.NoError(t, checkNotes("- Faster.\n\nNeeds Shisho 0.12.1 or newer on your server.", raised))
	require.NoError(t, checkNotes("- Faster.", servers{was: "0.12.0", now: "0.10.0"}), "a lowered one needn't be said")
}

func TestNewServers(t *testing.T) {
	t.Parallel()
	for was, raised := range map[string]bool{"0.10.0": false, "0.9.0": true, "0.12.0": false} {
		got, err := newServers(was, "0.10.0")
		require.NoError(t, err)
		assert.Equal(t, servers{was: was, now: "0.10.0", raised: raised}, got, "from %s", was)
	}
}

func TestNotesPromptNamesOnlyAChangedServer(t *testing.T) {
	t.Parallel()
	same := notesPrompt(servers{was: "0.10.0", now: "0.10.0"})
	assert.NotContains(t, same, "0.10.0", "an unchanged server goes unsaid")
	assert.Contains(t, same, strconv.Itoa(maxNotes), "Claude knows App Store Connect's limit")
	assert.Contains(t, notesPrompt(servers{was: "0.10.0", now: "0.12.0", raised: true}), "Shisho 0.12.0 or newer")
	lowered := notesPrompt(servers{was: "0.12.0", now: "0.10.0"})
	assert.Contains(t, lowered, "Shisho 0.10.0")
	assert.NotContains(t, lowered, "up from", "a lowered one isn't a raise")
}

func TestCommittedListingFits(t *testing.T) {
	t.Parallel()
	r := repo{filepath.Join("..", "..")}
	_, err := r.version()
	require.NoError(t, err)
	_, err = r.listing()
	require.NoError(t, err)
}

func TestCommitOfRun(t *testing.T) {
	t.Parallel()
	listing := []byte(`[{"databaseId":1028,"headSha":"aaa","number":28},{"databaseId":1027,"headSha":"bbb","number":27}]`)
	run, err := runOf(listing, "27")
	require.NoError(t, err)
	assert.Equal(t, "bbb", run.HeadSHA)
	assert.Equal(t, json.Number("1027"), run.DatabaseID)
	_, err = runOf(listing, "2")
	require.Error(t, err)
}

func TestOpenStoreTakesTheExactBundleID(t *testing.T) {
	t.Parallel()
	s, _ := fakeStore(t, func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"data": []resource{
			{ID: "dev", Attributes: map[string]any{"bundleId": bundleID + ".dev"}},
			{ID: "app", Attributes: map[string]any{"bundleId": bundleID}},
		}})
	})
	opened, err := openStore(context.Background(), s.client)
	require.NoError(t, err)
	assert.Equal(t, "app", opened.appID)
}

func TestConfirmStopsOnInterrupt(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	in, out := io.Pipe()
	defer out.Close()
	cancel()
	assert.False(t, confirmFrom(ctx, in, "Submit?"), "Ctrl-C answers no without waiting for Enter")
	assert.True(t, confirmFrom(context.Background(), strings.NewReader("y\n"), "Submit?"))
	assert.False(t, confirmFrom(context.Background(), strings.NewReader("\n"), "Submit?"))
	assert.False(t, confirmFrom(ctx, strings.NewReader("y\n"), "Submit?"), "an answer racing Ctrl-C is no")
}
