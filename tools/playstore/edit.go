package main

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/pkg/errors"
)

// app is the API's path for the app.
const app = "/androidpublisher/v3/applications/" + packageName

// edit is an open edit of the app on Play: changes in it reach Play only
// when it's committed. Play keeps one open edit per account, so opening one
// cancels any other the service account has open, such as an upload Google
// Play's workflow is making, and committing one cancels everyone's.
type edit struct {
	c    *client
	path string
}

func openEdit(ctx context.Context, c *client) (*edit, error) {
	var opened struct {
		ID string `json:"id"`
	}
	if err := c.call(ctx, http.MethodPost, app+"/edits", struct{}{}, &opened); err != nil {
		return nil, err
	}
	return &edit{c: c, path: app + "/edits/" + opened.ID}, nil
}

// put replaces the track's releases with t's.
func (e *edit) put(ctx context.Context, t track) error {
	return e.c.call(ctx, http.MethodPut, e.path+"/tracks/"+t.Track, t, nil)
}

// commit sends the edit's changes to Play, along with whatever Play Console
// has ready for review. Play's default cancels a review in progress and
// sends everything again, which would restart a review on every change.
func (e *edit) commit(ctx context.Context) error {
	return e.c.call(ctx, http.MethodPost, e.path+":commit?changesInReviewBehavior=ERROR_IF_IN_REVIEW", nil, nil)
}

// commitUnsent commits the edit's changes without sending them for review,
// which the maintainer then does in Play Console. Play takes only this after
// a rejection.
func (e *edit) commitUnsent(ctx context.Context) error {
	return e.c.call(ctx, http.MethodPost, e.path+":commit?changesInReviewBehavior=ERROR_IF_IN_REVIEW&changesNotSentForReview=true", nil, nil)
}

// discard deletes the edit, so the console shows no half-made changes, even
// after an interruption.
func (e *edit) discard(ctx context.Context) {
	_ = e.c.call(context.WithoutCancel(ctx), http.MethodDelete, e.path, nil, nil)
}

// track is a track's releases, which an update replaces.
type track struct {
	Track    string    `json:"track"`
	Releases []release `json:"releases"`
}

// release is one release on a track. Play shows its name, which is the
// version a production release is of, only in Play Console.
type release struct {
	Name         string          `json:"name,omitempty"`
	VersionCodes []string        `json:"versionCodes"`
	Status       string          `json:"status"`
	ReleaseNotes []localizedText `json:"releaseNotes,omitempty"`
}

// localizedText is a release's notes in one language.
type localizedText struct {
	Language string `json:"language"`
	Text     string `json:"text"`
}

// Where a release is in Play's review, as releases.list says.
const (
	inReview  = "RELEASE_LIFECYCLE_STATE_IN_REVIEW"
	approved  = "RELEASE_LIFECYCLE_STATE_APPROVED_NOT_PUBLISHED"
	rejected  = "RELEASE_LIFECYCLE_STATE_NOT_APPROVED"
	published = "RELEASE_LIFECYCLE_STATE_PUBLISHED"
)

// summary is a release as releases.list has it.
type summary struct {
	Name      string `json:"releaseName"`
	State     string `json:"releaseLifecycleState"`
	Artifacts []struct {
		VersionCode int64 `json:"versionCode"`
	} `json:"activeArtifacts"`
}

// state is where the release is in review, in words.
func (s summary) state() string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(s.State, "RELEASE_LIFECYCLE_STATE_"), "_", " "))
}

// codes are the version codes the release serves.
func (s summary) codes() []string {
	var codes []string
	for _, a := range s.Artifacts {
		codes = append(codes, strconv.FormatInt(a.VersionCode, 10))
	}
	return codes
}

// listLimit is the most releases releases.list returns, in no set order.
const listLimit = 20

// releases are a track's releases that aren't obsolete, with where each is in
// review. Reading them needs no edit, so it never cancels one.
func releases(ctx context.Context, c *client, name string) ([]summary, error) {
	var listed struct {
		Releases []summary `json:"releases"`
	}
	err := c.call(ctx, http.MethodGet, app+"/tracks/"+name+"/releases", nil, &listed)
	// A track that never had a release may be missing.
	var refused *statusError
	if errors.As(err, &refused) && refused.code == http.StatusNotFound {
		return nil, nil
	}
	if err == nil && len(listed.Releases) >= listLimit {
		// Some may be missing, so nothing decided from them would be sure.
		return nil, errors.Errorf("Play lists only %d of the %s track's releases, so some may be missing; have Play Console's release pages show fewer", listLimit, name)
	}
	return listed.Releases, err
}

// newest is the release with the highest version code among those in
// states, or in any state when none are given, and that code, or "" when
// there's none.
func newest(list []summary, states ...string) (summary, string) {
	var found summary
	var highest int64
	for _, s := range list {
		if len(states) > 0 && !slices.Contains(states, s.State) {
			continue
		}
		for _, a := range s.Artifacts {
			if a.VersionCode > highest {
				found, highest = s, a.VersionCode
			}
		}
	}
	if highest == 0 {
		return summary{}, ""
	}
	return found, strconv.FormatInt(highest, 10)
}
