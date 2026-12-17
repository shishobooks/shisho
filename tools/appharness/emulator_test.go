package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWithConfig(t *testing.T) {
	t.Parallel()
	config := "hw.keyboard = yes\nhw.lcd.width=1080\n\nhw.ramSize=1536M\n"
	assert.Equal(t, "hw.lcd.width=1080\nhw.keyboard=no\nhw.ramSize=2560\n", withConfig(config, []string{"hw.keyboard=no", "hw.ramSize=2560"}))
}

func TestEmulatorBaseNameFollowsWhatItsMadeFrom(t *testing.T) {
	t.Parallel()
	arm, intel := emulatorBaseName("system-images;android-36;google_apis;arm64-v8a"), emulatorBaseName("system-images;android-36;google_apis;x86_64")
	assert.Regexp(t, `^shisho-harness-[0-9a-f]{8}$`, arm)
	assert.NotEqual(t, arm, intel)
}

// A base replaced by a newer one goes once it's gone unused long enough,
// even when the newer one was made before then.
func TestReadyBaseRemovesStaleBases(t *testing.T) {
	t.Parallel()
	dir, avds := t.TempDir(), t.TempDir()
	makeBase := func(name string, lastUsed time.Time) {
		require.NoError(t, os.MkdirAll(filepath.Join(avds, name+".avd", "snapshots", emulatorSnapshot), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(avds, name+".ini"), nil, 0o600))
		ready := filepath.Join(dir, name+".ready")
		require.NoError(t, os.WriteFile(ready, nil, 0o600))
		require.NoError(t, os.Chtimes(ready, lastUsed, lastUsed))
	}
	makeBase("shisho-harness-current", time.Now().Add(-time.Hour))
	makeBase("shisho-harness-stale", time.Now().Add(-staleEmulatorBase-time.Hour))
	makeBase("shisho-harness-recent", time.Now().Add(-time.Hour))

	assert.True(t, readyBase(dir, avds, "shisho-harness-current"))
	assert.NoDirExists(t, filepath.Join(avds, "shisho-harness-stale.avd"))
	assert.NoFileExists(t, filepath.Join(avds, "shisho-harness-stale.ini"))
	assert.NoFileExists(t, filepath.Join(dir, "shisho-harness-stale.ready"))
	// Another worktree may still use it.
	assert.DirExists(t, filepath.Join(avds, "shisho-harness-recent.avd"))
	assert.DirExists(t, filepath.Join(avds, "shisho-harness-current.avd"))

	assert.False(t, readyBase(dir, avds, "shisho-harness-unmade"))

	// One that can't be removed keeps its marker, so a later call tries
	// again.
	makeBase("shisho-harness-stuck", time.Now().Add(-staleEmulatorBase-time.Hour))
	stuck := filepath.Join(avds, "shisho-harness-stuck.avd")
	require.NoError(t, os.WriteFile(filepath.Join(stuck, "userdata-qemu.img"), nil, 0o600))
	require.NoError(t, os.Chmod(stuck, 0o500))
	t.Cleanup(func() { _ = os.Chmod(stuck, 0o755) })
	assert.True(t, readyBase(dir, avds, "shisho-harness-current"))
	assert.FileExists(t, filepath.Join(dir, "shisho-harness-stuck.ready"))
}

// Only the harness's own emulators are ever ended, and only by port.
func TestEmulatorCommand(t *testing.T) {
	t.Parallel()
	for command, port := range map[string]string{
		"/sdk/emulator/qemu/darwin-aarch64/qemu-system-aarch64-headless -avd shisho-harness-1a2b3c4d -port 5602 -no-window": "5602",
		"/sdk/emulator/emulator -avd shisho-harness-1a2b3c4d -port 5600 -no-window":                                         "5600",
		"/sdk/emulator/qemu/darwin-aarch64/qemu-system-aarch64 -avd Pixel_9 -port 5602 -no-window":                          "",
		"/sdk/emulator/qemu/darwin-aarch64/qemu-system-aarch64 -avd shisho-proto":                                           "",
		"vim notes-about -avd shisho-harness-1a2b3c4d -port 5600 .txt":                                                      "",
	} {
		match := emulatorCommandRE.FindStringSubmatch(command)
		if port == "" {
			assert.Empty(t, match, command)
		} else if assert.Len(t, match, 2, command) {
			assert.Equal(t, port, match[1])
		}
	}
}

func TestTailKeepsTheEnd(t *testing.T) {
	t.Parallel()
	var out tail
	_, err := out.Write(make([]byte, 8192))
	require.NoError(t, err)
	_, err = out.Write([]byte("the end\n"))
	require.NoError(t, err)
	assert.Len(t, out.data, 4096)
	assert.Contains(t, out.String(), "the end")
}

func TestInstallWhenReady(t *testing.T) {
	t.Parallel()
	const crashed = "Performing Streamed Install\nadb: failed to install app-debug.apk: \nException occurred while executing 'install':\njava.lang.NullPointerException"
	for name, tc := range map[string]struct {
		outs  []string // what each install says; the last one repeats
		tries int
		fails bool
	}{
		"installs at once":            {outs: []string{"Success"}, tries: 1},
		"waits out a starting device": {outs: []string{crashed, crashed, "Success"}, tries: 3},
		"gives up in the end":         {outs: []string{crashed}, tries: installTries, fails: true},
		"an app Android refuses":      {outs: []string{"Failure [INSTALL_FAILED_OLDER_SDK]"}, tries: 1, fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tries := 0
			err := installWhenReady(context.Background(), time.Millisecond, func() (string, error) {
				out := tc.outs[min(tries, len(tc.outs)-1)]
				tries++
				if out != "Success" {
					return out, errors.New(out)
				}
				return out, nil
			})
			assert.Equal(t, tc.fails, err != nil)
			assert.Equal(t, tc.tries, tries)
		})
	}
}

func TestBuiltAPK(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	_, _, err := builtAPK(dir)
	require.ErrorContains(t, err, "mise android:build")

	require.NoError(t, os.WriteFile(filepath.Join(dir, "output-metadata.json"),
		[]byte(`{"applicationId": "com.shishobooks.shisho.dev", "elements": [{"outputFile": "app-debug.apk"}]}`), 0o600))
	path, id, err := builtAPK(dir)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, "app-debug.apk"), path)
	assert.Equal(t, "com.shishobooks.shisho.dev", id)
}

// A flow that waits on Android is one there is, so a renamed or deleted one
// isn't left here, and those that don't wait run.
func TestWaitingOnAndroidNamesFlows(t *testing.T) {
	t.Parallel()
	all, err := topLevelFlows(flowsDir)
	require.NoError(t, err)
	for flow := range waitingOnAndroid {
		assert.Contains(t, all, flow)
	}
	paths, held, err := selectFlows(flowsDir, flowSelection{waiting: waitingOnAndroid})
	require.NoError(t, err)
	assert.Empty(t, held)
	assert.Len(t, paths, len(all)-len(waitingOnAndroid))
	assert.Contains(t, paths, filepath.Join(flowsDir, "browse_offline.yaml"))
}

func TestSDKDir(t *testing.T) {
	t.Parallel()
	for properties, want := range map[string]string{
		"# Local\nsdk.dir=/opt/android sdk\n":  "/opt/android sdk",
		"sdk.dir = /opt/sdk":                   "/opt/sdk",
		"sdk.dir=C\\:\\\\Users\\\\me\\\\sdk\n": `C:\Users\me\sdk`,
		"ndk.dir=/opt/ndk\n":                   "",
	} {
		if got := sdkDir(properties); got != want {
			t.Errorf("sdkDir(%q) = %q, want %q", properties, got, want)
		}
	}
}
