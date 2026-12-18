package main

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

const flowsDir = "../../mobile/harness/flows"

// flowDocs returns the YAML documents of the Maestro flow at path: its
// header, when it has one, then its commands.
func flowDocs(t *testing.T, path string) []*yaml.Node {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // The repository's own flows.
	require.NoError(t, err)
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var docs []*yaml.Node
	for {
		var doc yaml.Node
		err := decoder.Decode(&doc)
		if errors.Is(err, io.EOF) {
			break
		}
		require.NoError(t, err, path)
		docs = append(docs, &doc)
	}
	require.NotEmpty(t, docs, path)
	return docs
}

// commandName returns a command's name, such as "launchApp", and its
// arguments' mapping, or nil.
func commandName(command *yaml.Node) (string, *yaml.Node) {
	if command.Kind == yaml.ScalarNode {
		return command.Value, nil
	}
	if command.Kind == yaml.MappingNode && len(command.Content) == 2 {
		if command.Content[1].Kind == yaml.MappingNode {
			return command.Content[0].Value, command.Content[1]
		}
		return command.Content[0].Value, nil
	}
	return "", nil
}

func argument(args *yaml.Node, key string) *yaml.Node {
	if args == nil {
		return nil
	}
	for i := 0; i+1 < len(args.Content); i += 2 {
		if args.Content[i].Value == key {
			return args.Content[i+1]
		}
	}
	return nil
}

// Every launch skips Maestro's permission grants, which take seconds on CI,
// and one after the flow stopped the app doesn't stop it again.
func TestFlowLaunchesSkipPermissionsAndASecondStop(t *testing.T) {
	t.Parallel()
	var paths []string
	for _, dir := range []string{flowsDir, filepath.Join(flowsDir, "subflows")} {
		flows, err := topLevelFlows(dir)
		require.NoError(t, err)
		for _, flow := range flows {
			paths = append(paths, filepath.Join(dir, flow))
		}
	}
	launches := 0
	for _, path := range paths {
		stopped := false
		flowSteps(t, path, func(command *yaml.Node, _ bool) {
			name, args := commandName(command)
			switch name {
			case "stopApp", "killApp":
				stopped = true
			case "launchApp":
				launches++
				permissions := argument(args, "permissions")
				assert.True(t, permissions != nil && permissions.Kind == yaml.MappingNode && len(permissions.Content) == 0,
					"%s: launchApp passes permissions: {}", path)
				if stopped {
					stop := argument(args, "stopApp")
					assert.True(t, stop != nil && stop.Value == "false",
						"%s: launchApp after stopApp passes stopApp: false", path)
				}
				stopped = false
			}
		})
	}
	assert.Positive(t, launches)
}

// platformSelection selects the flows platform's runs take, leaving out
// those its app can't run yet, as the runs do before sharding.
func platformSelection(platform string) flowSelection {
	sel := flowSelection{platform: platform}
	if platform == "android" {
		sel.waiting = waitingOnAndroid
	}
	return sel
}

// flowSeconds names every flow, and only flows that exist: a flow missing
// from it, or renamed, counts as the median and unbalances the shards.
func TestFlowSecondsNameEveryFlow(t *testing.T) {
	t.Parallel()
	flows, err := topLevelFlows(flowsDir)
	require.NoError(t, err)
	for name := range flowSeconds {
		assert.Contains(t, flows, name, "flowSeconds in tools/appharness/shard.go names %s, which isn't a flow; rename or remove it", name)
	}
	for _, platform := range []string{"ios", "android"} {
		seconds := platformSeconds(platform)
		paths, _, err := selectFlows(flowsDir, platformSelection(platform))
		require.NoError(t, err)
		for _, path := range paths {
			name := filepath.Base(path)
			assert.Positive(t, seconds[name], "%s needs a %s time in flowSeconds in tools/appharness/shard.go; estimate it locally until CI reports a [Passed] time", name, platform)
		}
	}
}

// The harness finds the flows Maestro would, .yml as well as .yaml.
func TestTopLevelFlowsFindsBothExtensions(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, name := range []string{"a.yaml", "b.yml", "config.yaml", "notes.md"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("appId: x\n---\n"), 0o600))
	}
	require.NoError(t, os.Mkdir(filepath.Join(dir, "subflows"), 0o755))
	flows, err := topLevelFlows(dir)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"a.yaml", "b.yml"}, flows)
}

// A flow for a feature behind a capability declares it and branches on its
// OFFERS_ variable, which the harness sets from what the run's server
// lists: against a release from before the feature, the flow checks the
// feature is hidden. A declared capability the server doesn't know would
// send every run down the hidden branch, so each is one this server lists.
func TestCapabilityFlowsDeclareWhatTheyBranchOn(t *testing.T) {
	t.Parallel()
	offered := map[string]bool{}
	for _, capability := range appCapabilities() {
		offered[capability] = true
	}
	// Every flow file, subflows at any depth included.
	var paths []string
	require.NoError(t, filepath.WalkDir(flowsDir, func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && (filepath.Ext(path) == ".yaml" || filepath.Ext(path) == ".yml") && entry.Name() != "config.yaml" {
			paths = append(paths, path)
		}
		return err
	}))
	for _, path := range paths {
		dir := filepath.Dir(path)
		header, err := readFlowHeader(path)
		require.NoError(t, err)
		declared := header.Capabilities
		data, err := os.ReadFile(path) //nolint:gosec // The repository's own flows.
		require.NoError(t, err)
		for _, capability := range declared {
			assert.True(t, offered[capability], "%s declares capability:%s, which pkg/shishoapp/contract.go doesn't list", path, capability)
			assert.Contains(t, string(data), offersVariable(capability), "%s declares capability:%s, so it checks the feature works when %s is true and is hidden when it isn't", path, capability, offersVariable(capability))
		}
		if filepath.Clean(dir) != filepath.Clean(flowsDir) {
			// The release check picks flows by their own headers, so a
			// subflow's check could leave it unnoticed.
			assert.Empty(t, declared, "%s: capability: goes on the flows that run this subflow, and they branch on it", path)
			assert.Empty(t, offersVariableRE.FindAllString(string(data), -1), "%s: a subflow doesn't read OFFERS_ variables; the flow that runs it branches on them", path)
			continue
		}
		// Held back, the flow's check that the app hides the feature
		// would never run against the release.
		assert.False(t, len(declared) > 0 && header.Since != "", "%s: a flow with capability: can't wait for a release with since:; put the server change's check in a flow of its own", path)
		for _, variable := range offersVariableRE.FindAllString(string(data), -1) {
			found := false
			for _, capability := range declared {
				found = found || offersVariable(capability) == variable
			}
			assert.True(t, found, "%s reads %s, so it declares the capability in its header's tags (capability:name)", path, variable)
		}
	}
}

func TestReadFlowHeader_ReadsItsCapabilitiesAndRelease(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "flow.yaml")
	require.NoError(t, os.WriteFile(path, []byte("appId: x\ntags:\n  - offline\n  - capability:page_lists\n  - since:v0.10.1\n  - release-check\n---\n- launchApp\n"), 0o600))
	header, err := readFlowHeader(path)
	require.NoError(t, err)
	assert.Equal(t, flowHeader{Capabilities: []string{"page_lists"}, Since: "v0.10.1", ReleaseCheck: true}, header)

	bare := filepath.Join(dir, "subflow.yaml")
	require.NoError(t, os.WriteFile(bare, []byte("- launchApp\n"), 0o600))
	header, err = readFlowHeader(bare)
	require.NoError(t, err, "a subflow without a header declares nothing")
	assert.Equal(t, flowHeader{}, header)

	broken := filepath.Join(dir, "broken.yaml")
	require.NoError(t, os.WriteFile(broken, []byte("appId: [x\n"), 0o600))
	_, err = readFlowHeader(broken)
	require.Error(t, err)
}

// Against the release, a run takes the flows in the release check, and
// any flow that branches on a capability, so its check that the app hides
// the feature runs; a flow for a server change from a later release waits
// for it, even when every flow runs.
func TestSelectFlows_TakesTheReleaseCheckAgainstTheRelease(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, header string) string {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte("appId: x\n"+header+"---\n- launchApp\n"), 0o600))
		return path
	}
	plain := write("a_plain.yaml", "")
	checked := write("b_checked.yaml", "tags:\n  - release-check\n")
	gated := write("c_gated.yaml", "tags:\n  - capability:page_lists\n")
	later := write("d_later.yaml", "tags:\n  - release-check\n  - since:v0.11.0\n")
	now := write("e_now.yaml", "tags:\n  - release-check\n  - since:v0.10.0\n")

	paths, held, err := selectFlows(dir, flowSelection{})
	require.NoError(t, err)
	assert.Equal(t, []string{plain, checked, gated, later, now}, paths, "this checkout's server runs every flow")
	assert.Empty(t, held)

	paths, held, err = selectFlows(dir, flowSelection{releaseTag: "v0.10.2"})
	require.NoError(t, err)
	assert.Equal(t, []string{checked, gated, now}, paths)
	assert.Equal(t, []string{later}, held)

	paths, held, err = selectFlows(dir, flowSelection{releaseTag: "v0.10.2", everyFlow: true})
	require.NoError(t, err)
	assert.Equal(t, []string{plain, checked, gated, now}, paths)
	assert.Equal(t, []string{later}, held)
}

// A flow tagged with a platform, such as one driving Android's media
// notification, runs only on that platform's app.
func TestSelectFlows_PlatformOnlyFlows(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, header string) string {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte("appId: x\n"+header+"---\n- launchApp\n"), 0o600))
		return path
	}
	both := write("a_both.yaml", "")
	android := write("b_android.yaml", "tags:\n  - platform:android\n")

	paths, _, err := selectFlows(dir, flowSelection{platform: "android"})
	require.NoError(t, err)
	assert.Equal(t, []string{both, android}, paths)

	paths, _, err = selectFlows(dir, flowSelection{platform: "ios"})
	require.NoError(t, err)
	assert.Equal(t, []string{both}, paths)

	paths, _, err = selectFlows(dir, flowSelection{platform: "ios", releaseTag: "v0.10.0", everyFlow: true})
	require.NoError(t, err)
	assert.Equal(t, []string{both}, paths, "a release run keeps to its platform too")
}

// A platform tag names ios or android, so a misspelled one fails the run
// rather than leaving the flow out of both.
func TestReadFlowHeader_RefusesAnUnknownPlatform(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "flow.yaml")
	require.NoError(t, os.WriteFile(path, []byte("appId: x\ntags:\n  - platform:windows\n---\n- launchApp\n"), 0o600))
	_, err := readFlowHeader(path)
	require.ErrorContains(t, err, "platform:windows")
}

// Shards split the flows the run takes, so the release check's few flows
// spread across them rather than following the whole suite's split.
func TestSelectFlows_ShardsTheFlowsTheRunTakes(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, name := range []string{"a.yaml", "b.yaml", "c.yaml", "d.yaml"} {
		header := ""
		// Split with the whole suite, a and c would share a shard.
		if name == "a.yaml" || name == "c.yaml" {
			header = "tags:\n  - release-check\n"
		}
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("appId: x\n"+header+"---\n- launchApp\n"), 0o600))
	}
	var all []string
	for _, shard := range []string{"1/2", "2/2"} {
		paths, _, err := selectFlows(dir, flowSelection{releaseTag: "v0.10.0", shard: shard})
		require.NoError(t, err)
		assert.Len(t, paths, 1, shard)
		all = append(all, paths...)
	}
	assert.ElementsMatch(t, []string{filepath.Join(dir, "a.yaml"), filepath.Join(dir, "c.yaml")}, all)
}

// Each job computes its own plan. Together they must cover exactly the
// platform's suite, with the shortest flow on each runner going first.
func TestSelectFlows_PlatformShards(t *testing.T) {
	t.Parallel()
	for _, platform := range []string{"android", "ios"} {
		sel := platformSelection(platform)
		all, _, err := selectFlows(flowsDir, sel)
		require.NoError(t, err)
		var combined []string
		for i := 1; i <= 4; i++ {
			sel.shard = fmt.Sprintf("%d/4", i)
			paths, _, err := selectFlows(flowsDir, sel)
			require.NoError(t, err)
			require.NotEmpty(t, paths)
			combined = append(combined, paths...)
			var previous float64
			for _, path := range paths {
				seconds := flowSeconds[filepath.Base(path)].ios
				if platform == "android" {
					seconds = flowSeconds[filepath.Base(path)].android
				}
				assert.GreaterOrEqual(t, seconds, previous, "%s %s: %s", platform, sel.shard, path)
				previous = seconds
			}
		}
		assert.ElementsMatch(t, all, combined, platform)
	}
}

// The release check has flows of its own, not only ones that branch on a
// capability (releaseCheckTag says which to pick).
func TestTheReleaseCheckHasFlows(t *testing.T) {
	t.Parallel()
	paths, err := topLevelFlowPaths(flowsDir)
	require.NoError(t, err)
	tagged := 0
	for _, path := range paths {
		header, err := readFlowHeader(path)
		require.NoError(t, err)
		if header.ReleaseCheck {
			tagged++
		}
	}
	assert.Positive(t, tagged, "tag the flows the release check runs with release-check")
}

// A since: tag names a release, after the first with the app, on a flow
// the harness runs.
func TestFlowsNameARealReleaseInSince(t *testing.T) {
	t.Parallel()
	for _, dir := range []string{flowsDir, filepath.Join(flowsDir, "subflows")} {
		paths, err := topLevelFlowPaths(dir)
		require.NoError(t, err)
		for _, path := range paths {
			header, err := readFlowHeader(path)
			require.NoError(t, err, path)
			if header.Since == "" {
				continue
			}
			// The harness holds back only the flows it runs, so on a subflow
			// the tag would hold nothing back.
			assert.NotEqual(t, "subflows", filepath.Base(dir), "%s: since: goes on the flows that run this subflow, not on the subflow", path)
			assert.Regexp(t, releaseTagRE, header.Since, "%s: since: takes a release's tag, such as v0.11.0", path)
			assert.True(t, versionLess(firstAppRelease[1:], header.Since[1:]), "%s: since:%s is no later than %s, the first release with the app, so it holds nothing back; remove it", path, header.Since, firstAppRelease)
		}
	}
}

// A release check with no flows would pass having checked nothing.
func TestReleaseCheckFlows_RefusesAnEmptyCheck(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "plain.yaml"), []byte("appId: x\n---\n- launchApp\n"), 0o600))
	err := releaseCheckHasFlows(dir, flowSelection{releaseTag: "v0.10.0"})
	require.Error(t, err)
	require.NoError(t, releaseCheckHasFlows(dir, flowSelection{releaseTag: "v0.10.0", everyFlow: true}))
}

// A simulator cloned for the run opens the keyboard once before the flows,
// from the flows folder; one that's run flows before goes straight to them.
func TestWarmUpKeyboard_RunsFirstOnAClonedSimulator(t *testing.T) {
	t.Parallel()
	flows, err := filepath.Abs(flowsDir)
	require.NoError(t, err)
	paths := []string{filepath.Join(flows, "a.yaml"), filepath.Join(flows, "b.yaml")}

	args, warmUp := warmUpKeyboard(flows, paths, []string{flows}, true)
	assert.Equal(t, filepath.Join(flows, warmUpFlow), warmUp)
	assert.Equal(t, append([]string{warmUp}, paths...), args)

	args, warmUp = warmUpKeyboard(flows, paths, []string{flows}, false)
	assert.Empty(t, warmUp)
	assert.Equal(t, []string{flows}, args)
}

// flowFiles returns every flow and subflow in the suite, at any depth.
func flowFiles(t *testing.T) []string {
	t.Helper()
	var flows []string
	err := filepath.WalkDir(flowsDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := entry.Name()
		ext := filepath.Ext(name)
		if !entry.IsDir() && (ext == ".yaml" || ext == ".yml") && name != "config.yaml" && name != "config.yml" {
			flows = append(flows, path)
		}
		return nil
	})
	require.NoError(t, err)
	require.NotEmpty(t, flows)
	return flows
}

// minStallWait is the shortest wait for the app that outlasts a stall.
const minStallWait = 30000

// minStallScroll is the shortest scroll for the app that outlasts a stall.
const minStallScroll = 60000

// minStallCenteredScroll is the shortest centerElement scroll that outlasts
// a stall: Maestro swipes up to five more times to center the element.
const minStallCenteredScroll = 90000

// flowSteps calls visit with every command of the flow at path, its
// onFlowStart and onFlowComplete hooks included, in order, and whether it
// sits inside a retry loop: a repeat with a while that checks the app, run
// more than once, whose commands wait for the app long enough to outlast a
// stall.
func flowSteps(t *testing.T, path string, visit func(command *yaml.Node, inRetry bool)) {
	t.Helper()
	docs := flowDocs(t, path)
	var walk func(list *yaml.Node, inRetry bool)
	walk = func(list *yaml.Node, inRetry bool) {
		if list == nil || list.Kind != yaml.SequenceNode {
			return
		}
		for _, command := range list.Content {
			visit(command, inRetry)
			name, args := commandName(command)
			commands := argument(args, "commands")
			walk(commands, inRetry || name == "repeat" && isRetryLoop(args, commands))
		}
	}
	var header *yaml.Node
	if len(docs) > 1 {
		header = docs[0].Content[0]
	}
	walk(argument(header, "onFlowStart"), false)
	walk(docs[len(docs)-1].Content[0], false)
	walk(argument(header, "onFlowComplete"), false)
}

// isRetryLoop reports whether a repeat's arguments make it a retry loop, as
// flowSteps describes.
func isRetryLoop(args, commands *yaml.Node) bool {
	while := argument(args, "while")
	if while == nil || while.Kind != yaml.MappingNode {
		return false
	}
	if check := argument(while, "true"); check != nil && (!strings.Contains(check.Value, "${") || strings.ReplaceAll(check.Value, " ", "") == "${true}") {
		return false
	}
	if times := argument(args, "times"); times != nil && times.Value == "1" {
		return false
	}
	waits := false
	var find func(list *yaml.Node)
	find = func(list *yaml.Node) {
		if list == nil || list.Kind != yaml.SequenceNode {
			return
		}
		for _, command := range list.Content {
			name, args := commandName(command)
			if name == "extendedWaitUntil" {
				if timeout := argument(args, "timeout"); timeout != nil {
					if ms, err := strconv.Atoi(timeout.Value); err == nil && ms >= minStallWait {
						waits = true
					}
				}
			}
			find(argument(args, "commands"))
		}
	}
	find(commands)
	return waits
}

// A stall on CI's simulators can drop a tap, and the step after it then
// fails though the app is fine: the most common way a flow has flaked. So
// every tap is tapped again until what it does shows, or says why it isn't.
func TestFlowTapsAreRetried(t *testing.T) {
	t.Parallel()
	for _, path := range flowFiles(t) {
		name, _ := filepath.Rel(flowsDir, path)
		var lines []int
		flowSteps(t, path, func(command *yaml.Node, inRetry bool) {
			step, args := commandName(command)
			if step != "tapOn" || inRetry {
				return
			}
			if v := argument(args, "optional"); v != nil && v.Value == "true" {
				return
			}
			// A tap that a second tap would undo or double, such as one
			// adding a Bookmark, says so with retryTapIfNoChange: false and
			// why above it.
			if v := argument(args, "retryTapIfNoChange"); v != nil && v.Value == "false" && strings.TrimSpace(command.HeadComment) != "" {
				return
			}
			lines = append(lines, command.Line)
		})
		for _, line := range lines {
			t.Errorf("%s:%d: nothing taps again if a stall drops this tap. "+
				"Tap through subflows/tap_until.yaml, naming what the tap shows or takes away; "+
				"or, where that needs a check it can't make, in a repeat with a while that taps again only while the result hasn't shown "+
				"after a wait of at least 30 s, as subflows/show_reader_controls.yaml does; "+
				"or make a tap whose result nothing needs optional: true; or, for one a second tap would undo or double, "+
				"set retryTapIfNoChange: false under a comment saying why (mobile/AGENTS.md, \"A stall can drop a tap\")",
				name, line)
		}
	}
}

// A stall can freeze a screen read or a swipe for 20 s, so a wait for the
// app that gives up sooner fails a flow the app passes, and a scroll, which
// may swipe more than once, needs room for a stall on top of its swipes. A
// wait on "__never__" is a pause, and an optional one in a retry loop is one
// of the loop's tries, so either may be shorter.
func TestFlowWaitsOutlastAStall(t *testing.T) {
	t.Parallel()
	for _, path := range flowFiles(t) {
		name, _ := filepath.Rel(flowsDir, path)
		flowSteps(t, path, func(command *yaml.Node, inRetry bool) {
			step, args := commandName(command)
			if step != "extendedWaitUntil" && step != "scrollUntilVisible" {
				return
			}
			if visible := argument(args, "visible"); visible != nil && visible.Value == "__never__" {
				return
			}
			least, short := minStallWait, "less than a stall can last"
			if step == "scrollUntilVisible" {
				least, short = minStallScroll, "too soon for its swipes and a stall"
				if center := argument(args, "centerElement"); center != nil && center.Value == "true" {
					least, short = minStallCenteredScroll, "too soon for its swipes, the ones centering takes, and a stall"
				}
			}
			timeout := argument(args, "timeout")
			if timeout == nil {
				t.Errorf("%s:%d: %s has no timeout; give it one of at least %d (mobile/AGENTS.md)", name, command.Line, step, least)
				return
			}
			ms, err := strconv.Atoi(timeout.Value)
			if err != nil {
				t.Errorf("%s:%d: %s's timeout %q isn't a number of ms; write one of at least %d so this can check it (mobile/AGENTS.md)", name, command.Line, step, timeout.Value, least)
				return
			}
			if optional := argument(args, "optional"); inRetry && optional != nil && optional.Value == "true" {
				return
			}
			if ms < least {
				t.Errorf("%s:%d: %s gives up after %d ms, %s; give it at least %d (mobile/AGENTS.md)", name, command.Line, step, ms, short, least)
			}
		})
	}
}

// Maestro's retry taps again without checking whether the first tap
// landed, and only retries Maestro's own failures. retryTapIfNoChange
// does nothing on iOS: Maestro 2.12.1 sees a change in every screen read,
// so it never taps again.
func TestFlowsDontRetry(t *testing.T) {
	t.Parallel()
	for _, path := range flowFiles(t) {
		name, _ := filepath.Rel(flowsDir, path)
		flowSteps(t, path, func(command *yaml.Node, _ bool) {
			step, args := commandName(command)
			if step == "retry" {
				t.Errorf("%s:%d: use a repeat with while, checking before each try, rather than retry (mobile/AGENTS.md)", name, command.Line)
			}
			if v := argument(args, "retryTapIfNoChange"); step == "tapOn" && v != nil && v.Value == "true" {
				t.Errorf("%s:%d: retryTapIfNoChange never taps again on iOS; tap through subflows/tap_until.yaml (mobile/AGENTS.md)", name, command.Line)
			}
		})
	}
}
