package main

import (
	"bytes"
	"context"
	"crypto/md5" //nolint:gosec // The checksum App Store Connect asks for.
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/color"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/pkg/errors"

	"github.com/shishobooks/shisho/tools/internal/apprelease"
)

const (
	bundleID = "com.shishobooks.shisho"
	locale   = "en-US"
)

// editable are the states a version takes changes in.
var editable = []string{"PREPARE_FOR_SUBMISSION", "DEVELOPER_REJECTED", "REJECTED", "METADATA_REJECTED", "INVALID_BINARY"}

// staged is the state of a version in a submission that wasn't sent, as when
// a run stopped before its last request. Apple takes no more changes to it.
const staged = "READY_FOR_REVIEW"

// done are the states a version that's out of the way is in.
var done = []string{"READY_FOR_DISTRIBUTION", "REPLACED_WITH_NEW_VERSION", "REMOVED_FROM_SALE", "DEVELOPER_REMOVED_FROM_SALE"}

// approvedStates are those of a version Apple approved that isn't on the App
// Store yet. App Store Connect takes no more builds of it, as of one done.
var approvedStates = []string{"ACCEPTED", "PENDING_APPLE_RELEASE", "PENDING_DEVELOPER_RELEASE", "PROCESSING_FOR_DISTRIBUTION"}

// displayTypes are App Store Connect's names for the devices' screenshots,
// by the folder `mise ios:screenshots` writes them to, with the portrait
// sizes Apple takes for each; it takes them turned sideways too.
var displayTypes = []struct {
	folder, name string
	sizes        [][2]int
}{
	{"iphone", "APP_IPHONE_67", [][2]int{{1320, 2868}, {1290, 2796}, {1260, 2736}}},
	{"ipad", "APP_IPAD_PRO_3GEN_129", [][2]int{{2064, 2752}, {2048, 2732}}},
}

// store is the app's record in App Store Connect.
type store struct {
	*client
	appID string
}

func openStore(ctx context.Context, c *client) (*store, error) {
	found, err := c.list(ctx, "/v1/apps?filter[bundleId]="+bundleID)
	if err != nil {
		return nil, err
	}
	// The filter can match more than the one id, such as a debug app's.
	var apps []resource
	for _, app := range found {
		if app.attr("bundleId") == bundleID {
			apps = append(apps, app)
		}
	}
	if len(apps) != 1 {
		return nil, errors.Errorf("found %d apps with the bundle id %s", len(apps), bundleID)
	}
	return &store{client: c, appID: apps[0].ID}, nil
}

func (s *store) versions(ctx context.Context) ([]resource, error) {
	return s.list(ctx, "/v1/apps/"+s.appID+"/appStoreVersions?filter[platform]=IOS&limit=50")
}

// draft picks the version to submit from the app's versions: the one that
// takes changes or is staged, or nil when a new one has to be made. One
// that's with Apple, or approved and not released, has to be settled first.
func draft(versions []resource) (*resource, error) {
	var found *resource
	for i, v := range versions {
		state := v.attr("appVersionState")
		switch {
		case slices.Contains(editable, state), state == staged:
			found = &versions[i]
		case slices.Contains(done, state):
		default:
			return nil, errors.Errorf("version %s is %s, so there's nothing to submit yet", v.attr("versionString"), state)
		}
	}
	return found, nil
}

// sent are the states of a version App Review has: waiting for it, in it,
// approved, or released and since replaced or pulled.
var sent = slices.Concat([]string{"WAITING_FOR_REVIEW", "IN_REVIEW"}, approvedStates, done)

// submitted is the newest version sent to App Review, or nil before the
// first. One being prepared, staged without being sent, rejected, or in a
// state this doesn't know isn't: its build can still change.
func submitted(versions []resource) (*resource, error) {
	var found *resource
	for i, v := range versions {
		if !slices.Contains(sent, v.attr("appVersionState")) {
			continue
		}
		if found != nil {
			later, err := apprelease.IsLater(v.attr("versionString"), found.attr("versionString"))
			if err != nil {
				return nil, err
			}
			if !later {
				continue
			}
		}
		found = &versions[i]
	}
	return found, nil
}

// submittedBuild is the newest version sent to App Review and its build's
// number, or "" for both before the first.
func (s *store) submittedBuild(ctx context.Context) (version, number string, err error) {
	versions, err := s.versions(ctx)
	if err != nil {
		return "", "", err
	}
	v, err := submitted(versions)
	if v == nil || err != nil {
		return "", "", err
	}
	build, err := s.buildOf(ctx, *v)
	if err != nil {
		return "", "", err
	}
	version = v.attr("versionString")
	if number = build.attr("version"); number == "" {
		return "", "", errors.Errorf("version %s's build has no number", version)
	}
	return version, number, nil
}

// buildOf is the build attached to a version.
func (s *store) buildOf(ctx context.Context, v resource) (*resource, error) {
	build, err := s.get(ctx, "/v1/appStoreVersions/"+v.ID+"/build")
	if err == nil && build == nil {
		return nil, errors.Errorf("version %s has no build", v.attr("versionString"))
	}
	return build, err
}

// prepareVersion makes the draft, or renames the one there is, as version,
// released by hand once approved.
func (s *store) prepareVersion(ctx context.Context, existing *resource, version string) (string, error) {
	attrs := map[string]any{"versionString": version, "releaseType": "MANUAL"}
	if existing != nil {
		return existing.ID, s.update(ctx, resource{Type: "appStoreVersions", ID: existing.ID, Attributes: attrs})
	}
	attrs["platform"] = "IOS"
	created, err := s.create(ctx, resource{Type: "appStoreVersions", Attributes: attrs,
		Relationships: map[string]relationship{"app": to("apps", s.appID)}})
	if err != nil {
		return "", err
	}
	return created.ID, nil
}

// newestBuild is the newest processed build of version.
func (s *store) newestBuild(ctx context.Context, version string) (*resource, error) {
	builds, _, err := s.page(ctx, "/v1/builds?filter[app]="+s.appID+"&filter[preReleaseVersion.version]="+url.QueryEscape(version)+
		"&filter[processingState]=VALID&filter[expired]=false&sort=-uploadedDate&limit=1")
	if err != nil {
		return nil, err
	}
	if len(builds) == 0 {
		return nil, errors.Errorf("no processed build of %s in App Store Connect; TestFlight's workflow uploads them", version)
	}
	return &builds[0], nil
}

// build is the processed build of version with the given number, the run
// number of TestFlight's workflow that uploaded it.
func (s *store) build(ctx context.Context, version, number string) (*resource, error) {
	builds, _, err := s.page(ctx, "/v1/builds?filter[app]="+s.appID+"&filter[preReleaseVersion.version]="+url.QueryEscape(version)+
		"&filter[version]="+url.QueryEscape(number)+"&filter[processingState]=VALID&filter[expired]=false&limit=1")
	if err != nil {
		return nil, err
	}
	if len(builds) == 0 {
		return nil, errors.Errorf("no processed build %s of %s in App Store Connect", number, version)
	}
	return &builds[0], nil
}

// pickBuild is the build to submit: the one in a submission that wasn't
// sent, which goes as it is, else the one numbered, else the newest.
func (s *store) pickBuild(ctx context.Context, staged *resource, version, number string) (*resource, error) {
	switch {
	case staged != nil:
		build, err := s.stagedBuild(ctx, staged, version)
		if err == nil && number != "" && build.attr("version") != number {
			return nil, errors.Errorf("build %s is in a submission that wasn't sent, not %s%s", build.attr("version"), number, takeOut(true))
		}
		return build, err
	case number != "":
		return s.build(ctx, version, number)
	default:
		return s.newestBuild(ctx, version)
	}
}

// stagedBuild is the build attached to a version in a submission that wasn't
// sent, which must be the one in development.
func (s *store) stagedBuild(ctx context.Context, staged *resource, version string) (*resource, error) {
	if got := staged.attr("versionString"); got != version {
		return nil, errors.Errorf("version %s is in a submission that wasn't sent, but the one in development is %s", got, version)
	}
	return s.buildOf(ctx, *staged)
}

func (s *store) attachBuild(ctx context.Context, versionID, buildID string) error {
	return s.update(ctx, resource{Type: "appStoreVersions", ID: versionID,
		Relationships: map[string]relationship{"build": to("builds", buildID)}})
}

// localized finds the locale's resource in a list of localizations.
func (s *store) localized(ctx context.Context, path string) (*resource, error) {
	all, err := s.list(ctx, path)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].attr("locale") == locale {
			return &all[i], nil
		}
	}
	return nil, errors.Errorf("no %s text at %s", locale, path)
}

// uploadText writes the listing, and What's New unless notes is "", which it
// is for the first version: App Store Connect takes none for it.
func (s *store) uploadText(ctx context.Context, versionID string, l listing, notes string) (string, error) {
	local, err := s.localized(ctx, "/v1/appStoreVersions/"+versionID+"/appStoreVersionLocalizations")
	if err != nil {
		return "", err
	}
	attrs := map[string]any{
		"description": l.description, "keywords": l.keywords,
		"promotionalText": l.promotionalText, "supportUrl": l.supportURL,
		"marketingUrl": l.marketingURL,
	}
	if notes != "" {
		attrs["whatsNew"] = notes
	}
	if err := s.update(ctx, resource{Type: local.Type, ID: local.ID, Attributes: attrs}); err != nil {
		return "", err
	}
	infos, err := s.list(ctx, "/v1/apps/"+s.appID+"/appInfos")
	if err != nil {
		return "", err
	}
	for _, info := range infos {
		if !slices.Contains(editable, info.attr("state")) {
			continue
		}
		infoLocal, err := s.localized(ctx, "/v1/appInfos/"+info.ID+"/appInfoLocalizations")
		if err != nil {
			return "", err
		}
		return local.ID, s.update(ctx, resource{Type: infoLocal.Type, ID: infoLocal.ID, Attributes: map[string]any{
			"subtitle": l.subtitle, "privacyPolicyUrl": l.privacyURL,
		}})
	}
	return "", errors.New("no app information that takes changes")
}

// screenshotFiles are the PNGs in each device's folder of dir, in their
// names' order, by App Store Connect's name for the device.
func screenshotFiles(dir string) (map[string][]string, error) {
	files := map[string][]string{}
	for _, display := range displayTypes {
		found, err := filepath.Glob(filepath.Join(dir, display.folder, "*.png"))
		if err != nil {
			return nil, errors.WithStack(err)
		}
		if len(found) == 0 || len(found) > 10 {
			return nil, errors.Errorf("%s has %d screenshots; App Store Connect takes 1 to 10", filepath.Join(dir, display.folder), len(found))
		}
		// Checked here, since a set is replaced by deleting what's there
		// before Apple sees the new ones.
		for _, file := range found {
			if err := checkScreenshot(file, display.sizes); err != nil {
				return nil, err
			}
		}
		files[display.name] = found
	}
	return files, nil
}

// checkScreenshot fails on a PNG Apple would refuse: one that doesn't
// decode, one of a size it doesn't take for the device, or one with an alpha
// channel or a transparent color.
func checkScreenshot(file string, sizes [][2]int) error {
	f, err := os.Open(file) //nolint:gosec // The maintainer's own screenshots.
	if err != nil {
		return errors.WithStack(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return errors.Wrapf(err, "%s isn't a whole PNG", file)
	}
	if model := img.ColorModel(); model == color.NRGBAModel || model == color.NRGBA64Model {
		return errors.Errorf("%s has an alpha channel, which App Store Connect refuses", file)
	}
	if opaque, ok := img.(interface{ Opaque() bool }); !ok || !opaque.Opaque() {
		return errors.Errorf("%s has transparent colors, which App Store Connect refuses", file)
	}
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	for _, size := range sizes {
		if width == size[0] && height == size[1] || width == size[1] && height == size[0] {
			return nil
		}
	}
	return errors.Errorf("%s is %dx%d, a size App Store Connect doesn't take for this device", file, width, height)
}

// uploadScreenshots makes each device's screenshots these, leaving a set
// that already is.
func (s *store) uploadScreenshots(ctx context.Context, localID string, files map[string][]string) error {
	sets, err := s.list(ctx, "/v1/appStoreVersionLocalizations/"+localID+"/appScreenshotSets")
	if err != nil {
		return err
	}
	for _, display := range displayTypes {
		if err := s.uploadSet(ctx, localID, display.name, files[display.name], sets); err != nil {
			return err
		}
	}
	return nil
}

func (s *store) uploadSet(ctx context.Context, localID, displayType string, files []string, sets []resource) error {
	var setID string
	for _, set := range sets {
		if set.attr("screenshotDisplayType") == displayType {
			setID = set.ID
		}
	}
	if setID == "" {
		set, err := s.create(ctx, resource{Type: "appScreenshotSets",
			Attributes:    map[string]any{"screenshotDisplayType": displayType},
			Relationships: map[string]relationship{"appStoreVersionLocalization": to("appStoreVersionLocalizations", localID)}})
		if err != nil {
			return err
		}
		setID = set.ID
	}
	current, err := s.list(ctx, "/v1/appScreenshotSets/"+setID+"/appScreenshots")
	if err != nil {
		return err
	}
	var want, have []string
	images := make([][]byte, len(files))
	for i, file := range files {
		if images[i], err = os.ReadFile(file); err != nil { //nolint:gosec // The maintainer's own screenshots.
			return errors.WithStack(err)
		}
		want = append(want, checksum(images[i]))
	}
	for _, shot := range current {
		sum := shot.attr("sourceFileChecksum")
		if deliveryState(shot) == "FAILED" {
			sum = "" // The checksum is the file's, whatever Apple made of it.
		}
		have = append(have, sum)
	}
	if slices.Equal(want, have) {
		// An earlier run may have stopped before Apple had checked them.
		for _, shot := range current {
			if err := s.waitForScreenshot(ctx, shot.ID); err != nil {
				return err
			}
		}
		fmt.Println(displayType, "screenshots are unchanged")
		return nil
	}
	for _, shot := range current {
		if err := s.delete(ctx, "appScreenshots", shot.ID); err != nil {
			return err
		}
	}
	for i, file := range files {
		if err := s.uploadScreenshot(ctx, setID, filepath.Base(file), images[i]); err != nil {
			return errors.Wrap(err, file)
		}
	}
	fmt.Println("Uploaded", len(files), displayType, "screenshots")
	return nil
}

func checksum(data []byte) string {
	sum := md5.Sum(data) //nolint:gosec // The checksum App Store Connect asks for.
	return hex.EncodeToString(sum[:])
}

// uploadScreenshot reserves a place for the image, sends it in the parts
// Apple asks for, and marks it uploaded.
func (s *store) uploadScreenshot(ctx context.Context, setID, name string, image []byte) error {
	shot, err := s.create(ctx, resource{Type: "appScreenshots",
		Attributes:    map[string]any{"fileName": name, "fileSize": len(image)},
		Relationships: map[string]relationship{"appScreenshotSet": to("appScreenshotSets", setID)}})
	if err != nil {
		return err
	}
	raw, err := json.Marshal(shot.Attributes["uploadOperations"])
	if err != nil {
		return errors.WithStack(err)
	}
	var parts []struct {
		Method  string `json:"method"`
		URL     string `json:"url"`
		Offset  int    `json:"offset"`
		Length  int    `json:"length"`
		Headers []struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		} `json:"requestHeaders"`
	}
	if err := json.Unmarshal(raw, &parts); err != nil {
		return errors.WithStack(err)
	}
	for _, part := range parts {
		if part.Offset < 0 || part.Length < 0 || part.Offset+part.Length > len(image) {
			return errors.New("Apple asked for a part outside the image")
		}
		req, err := http.NewRequestWithContext(ctx, part.Method, part.URL, bytes.NewReader(image[part.Offset:part.Offset+part.Length]))
		if err != nil {
			return errors.WithStack(err)
		}
		for _, h := range part.Headers {
			req.Header.Set(h.Name, h.Value)
		}
		resp, err := s.http.Do(req)
		if err != nil {
			return errors.WithStack(err)
		}
		resp.Body.Close()
		if resp.StatusCode >= 300 {
			return errors.Errorf("send the image: %s", resp.Status)
		}
	}
	if err := s.update(ctx, resource{Type: "appScreenshots", ID: shot.ID,
		Attributes: map[string]any{"uploaded": true, "sourceFileChecksum": checksum(image)}}); err != nil {
		return err
	}
	return s.waitForScreenshot(ctx, shot.ID)
}

func deliveryState(shot resource) string {
	state, _ := shot.Attributes["assetDeliveryState"].(map[string]any)
	name, _ := state["state"].(string)
	return name
}

// waitForScreenshot waits for Apple to check an image: a version with one
// still being checked can't be submitted.
func (s *store) waitForScreenshot(ctx context.Context, id string) error {
	for range 60 {
		shot, err := s.get(ctx, "/v1/appScreenshots/"+id)
		if err != nil {
			return err
		}
		switch deliveryState(*shot) {
		case "COMPLETE":
			return nil
		case "FAILED":
			state, _ := shot.Attributes["assetDeliveryState"].(map[string]any)
			return errors.Errorf("Apple refused it: %v", state["errors"])
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return errors.New("Apple is still checking it; run this again later")
}

// submit sends the version to App Review: in the submission it's already in,
// when a run stopped before sending it or Apple rejected it, or else in a new
// one. Submissions of anything else are left alone.
func (s *store) submit(ctx context.Context, versionID string) error {
	submissionID, item, err := s.findSubmission(ctx, versionID)
	if err != nil {
		return err
	}
	if item != nil {
		if item.attr("state") == "REJECTED" {
			if err := s.update(ctx, resource{Type: "reviewSubmissionItems", ID: item.ID, Attributes: map[string]any{"resolved": true}}); err != nil {
				return err
			}
		}
		return s.send(ctx, submissionID)
	}
	if submissionID == "" {
		submission, err := s.create(ctx, resource{Type: "reviewSubmissions", Attributes: map[string]any{"platform": "IOS"},
			Relationships: map[string]relationship{"app": to("apps", s.appID)}})
		if err != nil {
			return err
		}
		submissionID = submission.ID
	}
	if _, err := s.create(ctx, resource{Type: "reviewSubmissionItems", Relationships: map[string]relationship{
		"reviewSubmission": to("reviewSubmissions", submissionID), "appStoreVersion": to("appStoreVersions", versionID),
	}}); err != nil {
		return err
	}
	return s.send(ctx, submissionID)
}

// findSubmission finds, changing nothing, the open submission the version
// goes in: the one holding its item, or else an empty one a run made before
// it stopped, or none. It fails on a submission that holds more than the
// version, since sending it sends everything in it.
func (s *store) findSubmission(ctx context.Context, versionID string) (submissionID string, item *resource, err error) {
	open, err := s.list(ctx, "/v1/reviewSubmissions?filter[app]="+s.appID+"&filter[platform]=IOS&filter[state]=READY_FOR_REVIEW,UNRESOLVED_ISSUES")
	if err != nil {
		return "", nil, err
	}
	for _, submission := range open {
		items, err := s.list(ctx, "/v1/reviewSubmissions/"+submission.ID+"/items?include=appStoreVersion")
		if err != nil {
			return "", nil, err
		}
		if len(items) == 0 && submission.attr("state") == "READY_FOR_REVIEW" {
			submissionID = submission.ID // Made by a run that stopped before adding the version.
		}
		for i, found := range items {
			if found.related("appStoreVersion") != versionID || found.attr("state") == "REMOVED" {
				continue
			}
			for _, other := range items {
				if other.ID != found.ID && other.attr("state") != "REMOVED" {
					return "", nil, errors.New("the version's submission has other items in it; send it in App Store Connect")
				}
			}
			return submission.ID, &items[i], nil
		}
	}
	return submissionID, nil, nil
}

func (s *store) send(ctx context.Context, submissionID string) error {
	return s.update(ctx, resource{Type: "reviewSubmissions", ID: submissionID, Attributes: map[string]any{"submitted": true}})
}

// takesBuilds fails once Apple has approved version, which App Store Connect
// then takes no more builds of, so TestFlight's uploads fail until
// `mise ios:publish` moves the marketing version on. Its push of the new
// version starts TestFlight's next run.
func takesBuilds(versions []resource, version string) error {
	for _, v := range versions {
		if v.attr("versionString") != version {
			continue
		}
		state := v.attr("appVersionState")
		if !slices.Contains(approvedStates, state) && !slices.Contains(done, state) {
			continue
		}
		if _, _, err := approved(versions, version); err != nil {
			// Such as one Apple holds for an OS release, or whose
			// submission has items still to settle.
			return errors.Errorf("App Store Connect takes no more builds of %s, which is %s, and `mise ios:publish` can't release it yet; "+
				"settle it in App Store Connect, then run `mise ios:publish` once it's Pending Developer Release or on the App Store", version, state)
		}
		return errors.Errorf("Apple approved %s (%s), so App Store Connect takes no more builds of it; "+
			"`mise ios:publish` releases it, if it isn't out yet, and moves MARKETING_VERSION on", version, state)
	}
	return nil
}

// approved finds version among the app's, and says whether it's on the App
// Store already, as when a run stopped after releasing it or it was done by
// hand. It fails on one Apple hasn't approved.
func approved(versions []resource, version string) (found resource, released bool, err error) {
	for _, v := range versions {
		if v.attr("versionString") != version {
			continue
		}
		switch state := v.attr("appVersionState"); state {
		case "READY_FOR_DISTRIBUTION", "PROCESSING_FOR_DISTRIBUTION":
			return v, true, nil
		case "PENDING_DEVELOPER_RELEASE":
			return v, false, nil
		default:
			return v, false, errors.Errorf("version %s is %s; Apple hasn't approved it", version, state)
		}
	}
	return found, false, errors.Errorf("App Store Connect has no version %s", version)
}
