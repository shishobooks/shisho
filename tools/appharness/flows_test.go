package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

const flowsDir = "../../mobile/harness/flows"

// flowCommands returns the commands of the Maestro flow at path, after its
// header, and of every nested command list in them, in order.
func flowCommands(t *testing.T, path string) []*yaml.Node {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // The repository's own flows.
	require.NoError(t, err)
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var docs []*yaml.Node
	for {
		var doc yaml.Node
		if err := decoder.Decode(&doc); err != nil {
			break
		}
		docs = append(docs, &doc)
	}
	require.NotEmpty(t, docs, path)
	var commands []*yaml.Node
	var walk func(list *yaml.Node)
	walk = func(list *yaml.Node) {
		for _, command := range list.Content {
			commands = append(commands, command)
			if command.Kind != yaml.MappingNode {
				continue
			}
			for _, args := range command.Content {
				if args.Kind != yaml.MappingNode {
					continue
				}
				for i := 0; i+1 < len(args.Content); i += 2 {
					if args.Content[i].Value == "commands" {
						walk(args.Content[i+1])
					}
				}
			}
		}
	}
	walk(docs[len(docs)-1].Content[0])
	return commands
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
		for _, command := range flowCommands(t, path) {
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
		}
	}
	assert.Positive(t, launches)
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
	for _, name := range flows {
		assert.Contains(t, flowSeconds, name, "%s has no time in flowSeconds in tools/appharness/shard.go: add it, estimated from its local time until CI times it, then replace the estimate with its [Passed] time from a CI run on GitHub's runners", name)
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
	for _, dir := range []string{flowsDir, filepath.Join(flowsDir, "subflows")} {
		flows, err := topLevelFlows(dir)
		require.NoError(t, err)
		for _, flow := range flows {
			path := filepath.Join(dir, flow)
			header, err := readFlowHeader(path)
			require.NoError(t, err)
			declared := header.Capabilities
			data, err := os.ReadFile(path) //nolint:gosec // The repository's own flows.
			require.NoError(t, err)
			for _, capability := range declared {
				assert.True(t, offered[capability], "%s declares capability:%s, which pkg/shishoapp/contract.go doesn't list", path, capability)
				assert.Contains(t, string(data), offersVariable(capability), "%s declares capability:%s, so it checks the feature works when %s is true and is hidden when it isn't", path, capability, offersVariable(capability))
			}
			for _, variable := range offersVariableRE.FindAllString(string(data), -1) {
				found := false
				for _, capability := range declared {
					found = found || offersVariable(capability) == variable
				}
				assert.True(t, found, "%s reads %s, so it declares the capability in its header's tags (capability:name)", path, variable)
			}
		}
	}
}

func TestReadFlowHeader_ReadsItsCapabilitiesAndRelease(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "flow.yaml")
	require.NoError(t, os.WriteFile(path, []byte("appId: x\ntags:\n  - offline\n  - capability:page_lists\n  - since:v0.10.1\n---\n- launchApp\n"), 0o600))
	header, err := readFlowHeader(path)
	require.NoError(t, err)
	assert.Equal(t, flowHeader{Capabilities: []string{"page_lists"}, Since: "v0.10.1"}, header)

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

// A flow that checks a server change, such as a fix, that no release has
// yet says which release first has it, and runs against the release only
// from then on.
func TestFlowsForRelease_HoldsBackFlowsForALaterRelease(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, header string) string {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, []byte("appId: x\n"+header+"---\n- launchApp\n"), 0o600))
		return path
	}
	always := write("always.yaml", "")
	now := write("now.yaml", "tags:\n  - since:v0.10.0\n")
	later := write("later.yaml", "tags:\n  - since:v0.11.0\n")

	run, held, err := flowsForRelease([]string{always, now, later}, "v0.10.2")
	require.NoError(t, err)
	assert.Equal(t, []string{always, now}, run)
	assert.Equal(t, []string{later}, held)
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
