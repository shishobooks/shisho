package main

import (
	"context"
	"net/http"
	"strconv"

	"github.com/pkg/errors"
)

// edit is an open edit of the app on Play: changes in it reach Play only
// when it's committed.
type edit struct {
	c    *client
	path string
}

func openEdit(ctx context.Context, c *client) (*edit, error) {
	app := "/androidpublisher/v3/applications/" + packageName
	var opened struct {
		ID string `json:"id"`
	}
	if err := c.call(ctx, http.MethodPost, app+"/edits", struct{}{}, &opened); err != nil {
		return nil, err
	}
	return &edit{c: c, path: app + "/edits/" + opened.ID}, nil
}

// track is the track's releases. One that never had any may be missing.
func (e *edit) track(ctx context.Context, name string) (track, error) {
	t := track{Track: name}
	err := e.c.call(ctx, http.MethodGet, e.path+"/tracks/"+name, nil, &t)
	var refused *statusError
	if errors.As(err, &refused) && refused.code == http.StatusNotFound {
		return track{Track: name}, nil
	}
	return t, err
}

// put replaces the track's releases with t's.
func (e *edit) put(ctx context.Context, t track) error {
	return e.c.call(ctx, http.MethodPut, e.path+"/tracks/"+t.Track, t, nil)
}

// commit sends the edit's changes to Play. Play's default cancels a review
// in progress and sends everything again, which would restart a review on
// every change.
func (e *edit) commit(ctx context.Context) error {
	return e.c.call(ctx, http.MethodPost, e.path+":commit?changesInReviewBehavior=ERROR_IF_IN_REVIEW", nil, nil)
}

// discard deletes the edit. An edit left open blocks nothing, but it's
// deleted so the console shows no half-made changes, even after an
// interruption.
func (e *edit) discard(ctx context.Context) {
	_ = e.c.call(context.WithoutCancel(ctx), http.MethodDelete, e.path, nil, nil)
}

// readTracks reads tracks in an edit it then discards, so a later edit
// isn't held up by one open while the maintainer edits the notes.
func readTracks(ctx context.Context, c *client, names ...string) (map[string]track, error) {
	e, err := openEdit(ctx, c)
	if err != nil {
		return nil, err
	}
	defer e.discard(ctx)
	tracks := map[string]track{}
	for _, name := range names {
		if tracks[name], err = e.track(ctx, name); err != nil {
			return nil, err
		}
	}
	return tracks, nil
}

// newest is the track's release with the highest version code, and that
// code, or "" when it has none.
func (t track) newest() (release, string) {
	var found release
	var newest int64
	for _, r := range t.Releases {
		for _, code := range r.VersionCodes {
			if n, err := strconv.ParseInt(code, 10, 64); err == nil && n > newest {
				found, newest = r, n
			}
		}
	}
	if newest == 0 {
		return release{}, ""
	}
	return found, strconv.FormatInt(newest, 10)
}

// named is the track's release named name, and its build's version code.
func (t track) named(name string) (release, string, error) {
	for _, r := range t.Releases {
		if r.Name != name {
			continue
		}
		if len(r.VersionCodes) != 1 {
			return release{}, "", errors.Errorf("%s's release %s has version codes %v, not one", t.Track, name, r.VersionCodes)
		}
		return r, r.VersionCodes[0], nil
	}
	return release{}, "", errors.Errorf("Play's %s track has no release %s", t.Track, name)
}
