package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/pkg/errors"
)

// emulatorPrefix names the base emulator image every run's emulator starts
// from, read-only, followed by a hash of what it's made from. `mise
// android:run --emulator` refuses it.
const emulatorPrefix = "shisho-harness-"

// emulatorSnapshot is the base's saved state, booted and settled, that a
// run's emulator starts in.
const emulatorSnapshot = "harness"

// The console ports runs take emulators from; each also takes the port
// above it. They start past the ones adb and other tools look for emulators
// on.
const (
	firstEmulatorPort = 5600
	lastEmulatorPort  = 5680
)

// emulatorReadyTimeout is how long an emulator may take to boot: a cold boot
// on a busy machine takes minutes.
const emulatorReadyTimeout = 10 * time.Minute

// staleEmulatorBase is how long a base from before a change to how it's made
// stays, for other worktrees that don't have the change yet.
const staleEmulatorBase = 14 * 24 * time.Hour

// emulatorConfig is what the base sets in its AVD's config.ini.
var emulatorConfig = []string{
	"disk.dataPartition.size=3G",
	"hw.audioInput=no",
	"hw.camera.back=none",
	"hw.camera.front=none",
	"hw.cpu.ncore=4",
	// With a hardware keyboard the screen's own wouldn't show.
	"hw.keyboard=no",
	"hw.ramSize=2560",
	"PlayStore.enabled=no",
}

// emulatorSettings are what the base sets on the device, so nothing covers
// the app or moves on its own.
var emulatorSettings = [][]string{
	{"global", "window_animation_scale", "0"},
	{"global", "transition_animation_scale", "0"},
	{"global", "animator_duration_scale", "0"},
	// No Save Password prompt after each sign-in.
	{"secure", "autofill_service", "null"},
	// No dialog saying a system app isn't responding, as on a busy machine.
	{"global", "hide_error_dialogs", "1"},
	// No introduction to writing with a stylus over the first text field.
	{"secure", "stylus_handwriting_enabled", "0"},
	{"secure", "show_ime_with_hard_keyboard", "1"},
	{"system", "screen_off_timeout", "2147483647"},
}

// emulatorImage is the system image the base is made from, for this
// machine's own processor.
func emulatorImage() string {
	abi := "x86_64"
	if runtime.GOARCH == "arm64" {
		abi = "arm64-v8a"
	}
	return "system-images;android-36;google_apis;" + abi
}

// emulatorGPU draws the same on every machine, with no display.
const emulatorGPU = "swiftshader_indirect"

// emulatorBaseName names the base made from image and the settings above, so
// a change to them makes a new one.
func emulatorBaseName(image string) string {
	sum := sha256.Sum256(fmt.Append(nil, image, emulatorConfig, emulatorSettings, emulatorGPU))
	return emulatorPrefix + hex.EncodeToString(sum[:])[:8]
}

// androidLocalProperties is where Gradle and Android Studio keep this
// checkout's SDK folder, in a file git ignores.
const androidLocalProperties = "mobile/android/local.properties"

// androidSDK is the Android SDK's folder: local.properties' sdk.dir, as
// Gradle prefers it, then ANDROID_HOME, or where Android Studio puts it.
func androidSDK() (string, error) {
	if data, err := os.ReadFile(androidLocalProperties); err == nil {
		if sdk := sdkDir(string(data)); sdk != "" {
			return sdk, nil
		}
	}
	if sdk := os.Getenv("ANDROID_HOME"); sdk != "" {
		return sdk, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", errors.WithStack(err)
	}
	sdk := filepath.Join(home, "Android", "Sdk")
	if runtime.GOOS == "darwin" {
		sdk = filepath.Join(home, "Library", "Android", "sdk")
	}
	if _, err := os.Stat(sdk); err != nil {
		return "", errors.Errorf("no Android SDK at %s; set ANDROID_HOME to its folder", sdk)
	}
	return sdk, nil
}

// sdkDir is the sdk.dir in a local.properties file, or "".
func sdkDir(properties string) string {
	for line := range strings.Lines(properties) {
		if key, value, ok := strings.Cut(line, "="); ok && strings.TrimSpace(key) == "sdk.dir" {
			// A properties file escapes these.
			return strings.NewReplacer(`\:`, ":", `\\`, `\`, `\ `, " ").Replace(strings.TrimSpace(value))
		}
	}
	return ""
}

// sdkEnv is the environment the SDK's tools run in, which otherwise each
// look for the SDK and the images by rules of their own.
func sdkEnv() ([]string, error) {
	sdk, err := androidSDK()
	if err != nil {
		return nil, err
	}
	avds, err := avdHome()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(avds, 0o755); err != nil {
		return nil, errors.WithStack(err)
	}
	return append(os.Environ(), "ANDROID_HOME="+sdk, "ANDROID_SDK_ROOT="+sdk, "ANDROID_AVD_HOME="+avds), nil
}

// sdkTool is the path of one of the SDK's own tools.
func sdkTool(tool string) (string, error) {
	sdk, err := androidSDK()
	if err != nil {
		return "", err
	}
	path := filepath.Join(sdk, filepath.FromSlash(tool))
	if _, err := os.Stat(path); err != nil {
		return "", errors.Errorf("the Android SDK at %s has no %s; install it with Android Studio or sdkmanager", sdk, tool)
	}
	return path, nil
}

// avdHome is the folder the emulator keeps its images in.
func avdHome() (string, error) {
	if home := os.Getenv("ANDROID_AVD_HOME"); home != "" {
		return home, nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".android", "avd"), errors.WithStack(err)
}

func emulatorStateDir() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", errors.WithStack(err)
	}
	dir := filepath.Join(cache, "shisho-appharness", "emulators")
	return dir, errors.WithStack(os.MkdirAll(dir, 0o755))
}

// baseEmulator returns the base image's name, first making it: an AVD booted
// once, with the settings above, and saved running. It's never booted again
// but read-only, so worktrees share it.
func baseEmulator(ctx context.Context) (string, error) {
	dir, err := emulatorStateDir()
	if err != nil {
		return "", err
	}
	unlock, err := waitForLock(ctx, filepath.Join(dir, "base.lock"))
	if err != nil {
		return "", err
	}
	defer unlock()
	// One a killed run left may be running on the base about to be made.
	sweepLeftoverEmulators()
	name := emulatorBaseName(emulatorImage())
	avds, err := avdHome()
	if err != nil {
		return "", err
	}
	if readyBase(dir, avds, name) {
		return name, nil
	}
	fmt.Fprintln(logOut(ctx), "appharness: making the harness's base emulator, once")
	if err := makeBaseEmulator(ctx, avds, name); err != nil {
		_ = removeAVD(avds, name)
		return "", errors.Wrap(err, "make the base emulator")
	}
	return name, errors.WithStack(os.WriteFile(filepath.Join(dir, name+".ready"), nil, 0o600))
}

// readyBase says whether the base name is made, marking it used, and removes
// the bases it replaced. They go on every call, not only when one is made:
// the base a new one replaces was in use moments before, so it's never
// stale yet then.
func readyBase(dir, avds, name string) bool {
	removeStaleEmulatorBases(dir, avds, name)
	ready := filepath.Join(dir, name+".ready")
	now := time.Now()
	_, err := os.Stat(filepath.Join(avds, name+".avd", "snapshots", emulatorSnapshot))
	return err == nil && os.Chtimes(ready, now, now) == nil
}

func makeBaseEmulator(ctx context.Context, avds, name string) error {
	image := emulatorImage()
	sdk, err := androidSDK()
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(append([]string{sdk}, strings.Split(image, ";")...)...)); err != nil {
		return errors.Errorf("the Android SDK at %s has no system image for the emulator; install it with `sdkmanager --install emulator %q`", sdk, image)
	}
	manager, err := sdkTool("cmdline-tools/latest/bin/avdmanager")
	if err != nil {
		return err
	}
	create := exec.CommandContext(ctx, manager, "create", "avd", "--force", "--name", name, "--package", image, "--device", "pixel_7") //nolint:gosec // The SDK's own tool.
	if create.Env, err = sdkEnv(); err != nil {
		return err
	}
	if out, err := create.CombinedOutput(); err != nil {
		return errors.Wrapf(err, "avdmanager: %s", strings.TrimSpace(string(out)))
	}
	config := filepath.Join(avds, name+".avd", "config.ini")
	data, err := os.ReadFile(config) //nolint:gosec // The AVD just made.
	if err != nil {
		return errors.WithStack(err)
	}
	if err := os.WriteFile(config, []byte(withConfig(string(data), emulatorConfig)), 0o600); err != nil {
		return errors.WithStack(err)
	}

	emulator, err := startEmulator(ctx, name, "-no-snapshot-load", "-no-snapshot-save")
	if err != nil {
		return err
	}
	defer emulator.Stop()
	for _, setting := range emulatorSettings {
		if _, err := emulator.shell(ctx, append([]string{"settings", "put"}, setting...)...); err != nil {
			return err
		}
	}
	if _, err := emulator.shell(ctx, "locksettings", "set-disabled", "true"); err != nil {
		return err
	}
	// Past the first boot's own work, so a run doesn't start in the middle
	// of it.
	select {
	case <-ctx.Done():
		return errors.WithStack(ctx.Err())
	case <-time.After(30 * time.Second):
	}
	out, err := emulator.adb(ctx, "emu", "avd", "snapshot", "save", emulatorSnapshot)
	if err != nil {
		return err
	}
	if !strings.Contains(out, "OK") {
		return errors.Errorf("save the emulator's state: %s", out)
	}
	return nil
}

// withConfig returns an AVD's config.ini with settings in place of its own.
func withConfig(config string, settings []string) string {
	own := map[string]bool{}
	for _, setting := range settings {
		key, _, _ := strings.Cut(setting, "=")
		own[key] = true
	}
	var lines []string
	for line := range strings.Lines(config) {
		key, _, _ := strings.Cut(line, "=")
		if line = strings.TrimSpace(line); line != "" && !own[strings.TrimSpace(key)] {
			lines = append(lines, line)
		}
	}
	return strings.Join(append(lines, settings...), "\n") + "\n"
}

// removeStaleEmulatorBases removes the bases made before a change to how
// they're made, once no worktree has used one in a while.
func removeStaleEmulatorBases(dir, avds, current string) {
	markers, _ := filepath.Glob(filepath.Join(dir, emulatorPrefix+"*.ready"))
	for _, marker := range markers {
		name := strings.TrimSuffix(filepath.Base(marker), ".ready")
		info, err := os.Stat(marker)
		if name == current || err != nil || time.Since(info.ModTime()) < staleEmulatorBase {
			continue
		}
		// The marker stays until the files go, so a later call tries again.
		if removeAVD(avds, name) == nil {
			_ = os.Remove(marker)
		}
	}
}

// removeAVD deletes the AVD name's files, and the copies of it a swap left
// (worktreeemulator.go).
func removeAVD(avds, name string) error {
	for _, path := range []string{name + ".avd", name + ".avd.new", name + ".avd.old", name + ".ini"} {
		if err := os.RemoveAll(filepath.Join(avds, path)); err != nil {
			return errors.WithStack(err)
		}
	}
	return nil
}

// emulator is a running emulator. Stop it when the run ends.
type emulator struct {
	serial string
	cmd    *exec.Cmd
	exited chan struct{}
	unlock func()
}

// startRunEmulator starts an emulator of the run's own from base, which it
// never changes, so runs in other worktrees can start theirs at once.
func startRunEmulator(ctx context.Context, base string) (*emulator, error) {
	return startEmulator(ctx, base, "-read-only", "-snapshot", emulatorSnapshot, "-no-snapshot-save")
}

// startEmulator starts the AVD name with no window and waits until it has
// booted.
func startEmulator(ctx context.Context, name string, args ...string) (*emulator, error) {
	tool, err := sdkTool("emulator/emulator")
	if err != nil {
		return nil, err
	}
	port, unlock, err := takeEmulatorPort(ctx)
	if err != nil {
		return nil, err
	}
	args = append([]string{
		"-avd", name, "-port", strconv.Itoa(port),
		"-no-window", "-no-audio", "-no-boot-anim", "-no-metrics", "-gpu", emulatorGPU,
	}, args...)
	cmd := exec.Command(tool, args...) //nolint:noctx,gosec // The SDK's own tool; Stop ends it, with its process group.
	if cmd.Env, err = sdkEnv(); err != nil {
		unlock()
		return nil, err
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var out tail
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		unlock()
		return nil, errors.Wrap(err, "start the emulator")
	}
	e := &emulator{serial: fmt.Sprintf("emulator-%d", port), cmd: cmd, exited: make(chan struct{}), unlock: unlock}
	go func() {
		_ = cmd.Wait()
		close(e.exited)
	}()
	if err := e.waitBooted(ctx); err != nil {
		e.Stop()
		return nil, errors.Wrapf(err, "the emulator said: %s", out.String())
	}
	return e, nil
}

// waitBooted waits until the device has booted, its package manager answers,
// and its shared storage can be read. An install can still fail for a while
// after, so installWhenReady retries it. Storage is mounted after the boot is
// reported, and a push into it before then fails with an I/O error.
func (e *emulator) waitBooted(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, emulatorReadyTimeout)
	defer cancel()
	for {
		if booted, err := e.shell(ctx, "getprop", "sys.boot_completed"); err == nil && strings.TrimSpace(booted) == "1" {
			_, pmErr := e.shell(ctx, "pm", "path", "android")
			_, storageErr := e.shell(ctx, "ls", androidDownloads)
			if pmErr == nil && storageErr == nil {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return errors.Wrap(ctx.Err(), "wait for the emulator to boot")
		case <-e.exited:
			return errors.New("the emulator stopped")
		case <-time.After(time.Second):
		}
	}
}

// adb runs an adb command on this emulator, and no other device.
func (e *emulator) adb(ctx context.Context, args ...string) (string, error) {
	tool, err := sdkTool("platform-tools/adb")
	if err != nil {
		return "", err
	}
	// A device that's still booting can leave a command waiting for good.
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, tool, append([]string{"-s", e.serial}, args...)...).CombinedOutput() //nolint:gosec // The SDK's own tool.
	return string(out), errors.Wrapf(err, "adb %s: %s", strings.Join(args, " "), strings.TrimSpace(string(out)))
}

func (e *emulator) shell(ctx context.Context, args ...string) (string, error) {
	return e.adb(ctx, append([]string{"shell"}, args...)...)
}

// androidApp is the app's process on an emulator. The debug build lets
// run-as act as the app, so it can end its own process.
type androidApp struct {
	emulator *emulator
	id       string
}

// pid is the app's process id, or "" when it isn't running.
func (a androidApp) pid(ctx context.Context) (string, error) {
	// pidof fails when nothing runs, which isn't an error here.
	out, err := a.emulator.shell(ctx, "pidof "+a.id+" || true")
	return strings.TrimSpace(out), err
}

// end leaves the app with no process, so a media button that follows starts
// it cold. Android can restart a started service it ended at once, as it
// does after ending one to free memory, so a process that comes back is
// ended again.
func (a androidApp) end(ctx context.Context) error {
	pid, err := a.pid(ctx)
	if err != nil {
		return err
	}
	if pid == "" {
		return errors.Errorf("%s isn't running", a.id)
	}
	for range 100 {
		if pid != "" {
			if _, err := a.emulator.shell(ctx, "run-as", a.id, "kill", "-9", pid); err != nil {
				return err
			}
		}
		select {
		case <-time.After(200 * time.Millisecond):
		case <-ctx.Done():
			return ctx.Err()
		}
		if pid, err = a.pid(ctx); err != nil {
			return err
		}
		if pid == "" {
			return nil
		}
	}
	return errors.Errorf("%s (pid %s) didn't end", a.id, pid)
}

func (a androidApp) playing(ctx context.Context) (bool, error) {
	dump, err := a.emulator.shell(ctx, "dumpsys", "media_session")
	if err != nil {
		return false, err
	}
	return sessionPlaying(dump, a.id), nil
}

// mediaSessionStateRE is a session's state in `dumpsys media_session`, which
// names it beside its number on newer Androids: "state=PlaybackState
// {state=PLAYING(3), ...", or "{state=3, ...".
var mediaSessionStateRE = regexp.MustCompile(`state=PlaybackState \{state=(?:[A-Z_]+\()?(\d+)`)

// sessionPlaying says whether a media session of appID plays in dump, the
// output of `dumpsys media_session`, where each session lists its package
// before its state.
func sessionPlaying(dump, appID string) bool {
	owner := ""
	for _, line := range strings.Split(dump, "\n") {
		line = strings.TrimSpace(line)
		if pkg, ok := strings.CutPrefix(line, "package="); ok {
			owner = pkg
			continue
		}
		if match := mediaSessionStateRE.FindStringSubmatch(line); match != nil && owner == appID && match[1] == "3" {
			return true
		}
	}
	return false
}

// Stop ends the emulator, and what it wrote with it.
func (e *emulator) Stop() {
	// Asked first, so it removes the files it ran on.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _ = e.adb(ctx, "emu", "kill")
	select {
	case <-e.exited:
	case <-time.After(20 * time.Second):
	}
	_ = syscall.Kill(-e.cmd.Process.Pid, syscall.SIGKILL)
	<-e.exited
	e.unlock()
}

// takeEmulatorPort takes a console port no other run holds and nothing
// listens on, until the function it returns lets go of it.
func takeEmulatorPort(ctx context.Context) (int, func(), error) {
	dir, err := emulatorStateDir()
	if err != nil {
		return 0, nil, err
	}
	for port := firstEmulatorPort; port <= lastEmulatorPort; port += 2 {
		lock, err := lockFile(emulatorPortLock(dir, port))
		if err != nil {
			continue
		}
		if portFree(ctx, port) && portFree(ctx, port+1) {
			return port, func() { unlockFile(lock) }, nil
		}
		unlockFile(lock)
	}
	return 0, nil, errors.Errorf("no free port for an emulator from %d to %d", firstEmulatorPort, lastEmulatorPort)
}

func emulatorPortLock(dir string, port int) string {
	return filepath.Join(dir, fmt.Sprintf("port-%d.lock", port))
}

func portFree(ctx context.Context, port int) bool {
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	_ = listener.Close()
	return true
}

var emulatorCommandRE = regexp.MustCompile(`(?:^|/)(?:qemu-system-\S+|emulator) .*-avd ` + emulatorPrefix + `\S+ -port (\d+) `)

// sweepLeftoverEmulators ends the emulators of runs killed outright, which
// skip their own cleanup. One is left over when its parent is gone too and
// no run holds its port.
func sweepLeftoverEmulators() {
	dir, err := emulatorStateDir()
	if err != nil {
		return
	}
	running, err := listProcesses()
	if err != nil {
		return
	}
	for _, p := range running {
		match := emulatorCommandRE.FindStringSubmatch(p.Command)
		if match == nil || p.PPID != 1 {
			continue
		}
		port, err := strconv.Atoi(match[1])
		if err != nil {
			continue
		}
		lock, err := lockFile(emulatorPortLock(dir, port))
		if err != nil {
			continue
		}
		fmt.Fprintf(os.Stderr, "appharness: ending the emulator on port %d, left by a run that was killed\n", port)
		killProcess(p.PID)
		unlockFile(lock)
	}
}

// tail keeps the last of what's written to it.
type tail struct{ data []byte }

var _ io.Writer = (*tail)(nil)

func (t *tail) Write(p []byte) (int, error) {
	t.data = append(t.data, p...)
	if over := len(t.data) - 4096; over > 0 {
		t.data = t.data[over:]
	}
	return len(p), nil
}

func (t *tail) String() string { return strings.TrimSpace(string(t.data)) }
