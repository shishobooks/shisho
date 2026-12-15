package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/shishobooks/shisho/pkg/shishoapp"
	"gopkg.in/yaml.v3"
)

// A flow for a feature behind a capability (ADR 0020) declares it in its
// header, as a Maestro tag:
//
//	tags:
//	  - capability:page_lists
//
// and branches on its OFFERS_ variable, which the harness sets to "true"
// when the run's server lists the capability and "false" when it doesn't:
// the flow checks the feature works, or, against a release from before it,
// that the app hides it.
//
//	- runFlow:
//	    when:
//	      true: ${OFFERS_PAGE_LISTS == 'true'}
//	    file: subflows/...
//
// A flow in the release check (or run with -every-flow) that checks a
// server change no release has yet, such as a fix, names the release that
// will first have it (the next one), so runs against an older release
// leave it out until that release ships. On a flow outside the release
// check it changes nothing:
//
//	tags:
//	  - since:v0.11.0

// capabilityTag is the prefix of the tag a flow declares a capability with.
const capabilityTag = "capability:"

var offersVariableRE = regexp.MustCompile(`\bOFFERS_[A-Z0-9_]+\b`)

// appCapabilities is everything this checkout's server lists to any
// protocol the app speaks, which the app may turn features on for.
func appCapabilities() []string {
	contract, _ := shishoapp.NewContract("") // Only a range given can be wrong.
	var all []string
	for protocol := shishoapp.ProtocolMin; protocol <= shishoapp.Protocol; protocol++ {
		for _, capability := range contract.Capabilities(protocol) {
			if !slices.Contains(all, capability) {
				all = append(all, capability)
			}
		}
	}
	return all
}

// offersVariable is the Maestro variable saying whether the server lists
// capability, such as OFFERS_PAGE_LISTS for page_lists.
func offersVariable(capability string) string {
	return "OFFERS_" + strings.ToUpper(capability)
}

// offersEnv is the OFFERS_ variable of each of the app's capabilities,
// "NAME=true" for those the server lists and "NAME=false" for the rest.
func offersEnv(app, listed []string) []string {
	env := make([]string, len(app))
	for i, capability := range app {
		env[i] = offersVariable(capability) + "=" + strconv.FormatBool(slices.Contains(listed, capability))
	}
	return env
}

// serverCapabilities asks the server what it offers the app: what it lists
// to the protocol the app speaks to it.
func serverCapabilities(ctx context.Context, url string) ([]string, error) {
	_, offered, err := serverOffers(ctx, url)
	return offered, err
}

// serverOffers asks the server which app protocol the app speaks to it,
// the newest both accept, as the app chooses (ADR 0037), and what it offers
// an app speaking that: what it lists, and from protocol 2 on, what each
// earlier protocol listed, which the later one's baseline folds in.
func serverOffers(ctx context.Context, url string) (int, []string, error) {
	info, err := serverInfo(ctx, url, shishoapp.Protocol)
	if err != nil {
		return 0, nil, err
	}
	speaks := min(shishoapp.Protocol, info.ProtocolMax)
	if speaks < max(shishoapp.ProtocolMin, info.ProtocolMin) {
		return 0, nil, errors.Errorf("the server accepts app protocols %d to %d, none of this app's %d to %d (ADR 0020)",
			info.ProtocolMin, info.ProtocolMax, shishoapp.ProtocolMin, shishoapp.Protocol)
	}
	// What the server lists depends on the protocol asked with.
	if speaks != shishoapp.Protocol {
		if info, err = serverInfo(ctx, url, speaks); err != nil {
			return 0, nil, err
		}
	}
	offered := slices.Clone(info.Capabilities)
	contract, _ := shishoapp.NewContract("")
	for earlier := shishoapp.ProtocolMin; earlier < speaks; earlier++ {
		for _, capability := range contract.Capabilities(earlier) {
			if !slices.Contains(offered, capability) {
				offered = append(offered, capability)
			}
		}
	}
	return speaks, offered, nil
}

// serverInfo is the server info, asked for by an app speaking protocol. It
// answers any protocol, with the range the server takes.
func serverInfo(ctx context.Context, url string, protocol int) (shishoapp.ServerInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url+"/mobile/server", nil)
	req.Header.Set(shishoapp.HeaderAppProtocol, strconv.Itoa(protocol))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return shishoapp.ServerInfo{}, errors.WithStack(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return shishoapp.ServerInfo{}, errors.Errorf("GET /mobile/server: %s", resp.Status)
	}
	var info shishoapp.ServerInfo
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return shishoapp.ServerInfo{}, errors.Wrap(err, "read the server info")
	}
	return info, nil
}

// flowHeader is what a flow declares in its header's tags: the
// capabilities it branches on, and the release that first has the server
// change it checks (since:vX.Y.Z), when no release had it when it was
// written.
type flowHeader struct {
	Capabilities []string
	Since        string
	// ReleaseCheck puts the flow in the few that run against the release
	// (release-check).
	ReleaseCheck bool
	// Platform is the one platform whose app runs the flow
	// (platform:android), for one that drives something only it has, or ""
	// for both.
	Platform string
}

// releaseCheckTag marks the flows a run against the release takes, unless
// it takes every flow: a few that between them sign in, sync the feed,
// download, stream, and send the journal, which is where a request the
// release doesn't know mostly shows. A flow that branches on a capability
// is in them without the tag.
const releaseCheckTag = "release-check"

// sinceTag is the prefix of the tag naming the first release a flow runs
// against, for a flow that checks a server change, such as a fix, that the
// release doesn't have: a capability is for a feature the app hides, not a
// fix.
const sinceTag = "since:"

// platformTag is the prefix of the tag naming the one platform a flow runs
// on, ios or android, for a flow that drives something only that platform
// has, such as Android's media notification.
const platformTag = "platform:"

// readFlowHeader reads the header of the flow at path. A subflow without
// one, only commands, declares nothing.
func readFlowHeader(path string) (flowHeader, error) {
	data, err := os.ReadFile(path) //nolint:gosec // The repository's own flows.
	if err != nil {
		return flowHeader{}, errors.WithStack(err)
	}
	var doc yaml.Node
	if err := yaml.NewDecoder(bytes.NewReader(data)).Decode(&doc); err != nil {
		return flowHeader{}, errors.Wrapf(err, "read %s's header", path)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return flowHeader{}, nil
	}
	var raw struct {
		Tags []string `yaml:"tags"`
	}
	if err := doc.Content[0].Decode(&raw); err != nil {
		return flowHeader{}, errors.Wrapf(err, "read %s's tags", path)
	}
	var header flowHeader
	for _, tag := range raw.Tags {
		if capability, ok := strings.CutPrefix(tag, capabilityTag); ok {
			header.Capabilities = append(header.Capabilities, capability)
		} else if since, ok := strings.CutPrefix(tag, sinceTag); ok {
			header.Since = since
		} else if platform, ok := strings.CutPrefix(tag, platformTag); ok {
			if platform != "ios" && platform != "android" {
				return flowHeader{}, errors.Errorf("%s's tag %s names neither ios nor android", path, tag)
			}
			header.Platform = platform
		} else if tag == releaseCheckTag {
			header.ReleaseCheck = true
		}
	}
	return header, nil
}

// flowSelection is which of the flows a run takes.
type flowSelection struct {
	// retry limits a signoff to the named failures, before sharding.
	retry []string
	// shard is "i/n", or "" for every flow selected.
	shard string
	// releaseTag is the release's tag, for a run against a server built from
	// one; everyFlow then takes every flow, not only the release check.
	releaseTag string
	everyFlow  bool
	// waiting names the flows the platform's app can't run yet.
	waiting map[string]string
	// platform is the app's platform, ios or android, which leaves out the
	// other's own flows.
	platform string
}

// selectFlows returns the paths of the flows in dir that a run takes, and
// those held back for a release later than the run's. A shard splits the
// flows selected, not the whole suite.
func selectFlows(dir string, sel flowSelection) (paths, held []string, err error) {
	all, err := topLevelFlowPaths(dir)
	if err != nil {
		return nil, nil, err
	}
	for _, path := range all {
		if _, ok := sel.waiting[filepath.Base(path)]; ok {
			continue
		}
		header, err := readFlowHeader(path)
		if err != nil {
			return nil, nil, err
		}
		if header.Platform != "" && sel.platform != "" && header.Platform != sel.platform {
			continue
		}
		if sel.releaseTag == "" {
			paths = append(paths, path)
			continue
		}
		switch {
		case header.Since != "" && versionLess(strings.TrimPrefix(sel.releaseTag, "v"), strings.TrimPrefix(header.Since, "v")):
			held = append(held, path)
		case sel.everyFlow || header.ReleaseCheck || len(header.Capabilities) > 0:
			paths = append(paths, path)
		}
	}
	if len(sel.retry) > 0 {
		paths = slices.DeleteFunc(paths, func(path string) bool {
			return !slices.Contains(sel.retry, filepath.Base(path))
		})
		if len(paths) != len(sel.retry) {
			return nil, nil, errors.New("the recorded failures don't match this suite; run mise ios:signoff in full")
		}
	}
	if sel.shard == "" {
		return paths, held, nil
	}
	var index, total int
	if n, err := fmt.Sscanf(sel.shard, "%d/%d", &index, &total); err != nil || n != 2 {
		return nil, nil, errors.Errorf("-shard %q: want i/n, such as 1/3", sel.shard)
	}
	byName := map[string]string{}
	names := make([]string, len(paths))
	for i, path := range paths {
		names[i] = filepath.Base(path)
		byName[names[i]] = path
	}
	mine, err := shardFlows(names, index, total, platformSeconds(sel.platform))
	if err != nil {
		return nil, nil, err
	}
	paths = make([]string, len(mine))
	for i, name := range mine {
		paths[i] = byName[name]
	}
	return paths, held, nil
}

// releaseCheckHasFlows fails when sel takes none of the flows in dir, as a
// release check with none of its flows would pass having checked nothing.
// A shard can still come up empty.
func releaseCheckHasFlows(dir string, sel flowSelection) error {
	sel.shard = ""
	paths, held, err := selectFlows(dir, sel)
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		return errors.Errorf("no flows in %s to run against %s: tag the release check's with %s (%d wait for a later release)", dir, sel.releaseTag, releaseCheckTag, len(held))
	}
	return nil
}
