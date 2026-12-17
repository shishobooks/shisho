package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type hookLogLine struct {
	level, msg string
	data       logger.Data
}

// recordingHookLog is a HookLog that keeps the lines it receives. When
// dropsDebug is set, it says it doesn't keep debug lines, as a job log does
// while the server doesn't log debug, but still records any it is handed.
type recordingHookLog struct {
	mu         sync.Mutex
	lines      []hookLogLine
	dropsDebug bool
}

func (r *recordingHookLog) Keeps(level string) bool {
	return !r.dropsDebug || level != models.LogLevelDebug
}

func (r *recordingHookLog) Log(level, msg string, data logger.Data) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lines = append(r.lines, hookLogLine{level: level, msg: msg, data: data})
}

func (r *recordingHookLog) messages() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	msgs := make([]string, 0, len(r.lines))
	for _, l := range r.lines {
		msgs = append(msgs, l.msg)
	}
	return msgs
}

func TestShishoLog_ReachesTheHookLogWithLevelAndPlugin(t *testing.T) {
	t.Parallel()
	mgr, rt := installCancelTestPlugin(t, "log-parser", `
		shisho.log.debug("debug line");
		shisho.log.info("info line");
		shisho.log.warn("warn line");
		shisho.log.error("error line");
		return { title: "x" };`)

	hookLog := &recordingHookLog{}
	ctx := WithHookLog(context.Background(), hookLog)
	_, err := mgr.RunFileParser(ctx, rt, "/some/file.bin", "bin")
	require.NoError(t, err)

	require.Len(t, hookLog.lines, 4)
	// The plugin column a job log stores holds the bare ID, and the scope
	// travels beside it so the server log tells same-ID plugins apart.
	tag := logger.Data{"plugin": "log-parser", "plugin_scope": "test"}
	assert.Equal(t, []hookLogLine{
		{level: models.LogLevelDebug, msg: "debug line", data: tag},
		{level: models.LogLevelInfo, msg: "info line", data: tag},
		{level: models.LogLevelWarn, msg: "warn line", data: tag},
		{level: models.LogLevelError, msg: "error line", data: tag},
	}, hookLog.lines)
}

// lockCheckingHookLog records whether the runtime's hook lock was free when
// each line arrived.
type lockCheckingHookLog struct {
	rt       *Runtime
	msgs     []string
	lockFree []bool
}

func (l *lockCheckingHookLog) Keeps(string) bool { return true }

func (l *lockCheckingHookLog) Log(_, msg string, _ logger.Data) {
	free := l.rt.mu.TryLock()
	if free {
		l.rt.mu.Unlock()
	}
	l.msgs = append(l.msgs, msg)
	l.lockFree = append(l.lockFree, free)
}

func TestShishoLog_HookLogGetsLinesInOrderAfterTheLockIsReleased(t *testing.T) {
	t.Parallel()
	mgr, rt := installCancelTestPlugin(t, "unlocked-log-parser", `
		shisho.log.info("first");
		shisho.log.warn("second");
		shisho.log.error("third");
		return { title: "x" };`)

	// A job log stores each line with a database write, which must not hold
	// up other calls to the plugin.
	hookLog := &lockCheckingHookLog{rt: rt}
	_, err := mgr.RunFileParser(WithHookLog(context.Background(), hookLog), rt, "/some/file.bin", "bin")
	require.NoError(t, err)

	assert.Equal(t, []string{"first", "second", "third"}, hookLog.msgs)
	assert.Equal(t, []bool{true, true, true}, hookLog.lockFree)
}

func TestShishoLog_HookLogGetsLinesOfAFailedCall(t *testing.T) {
	t.Parallel()
	mgr, rt := installCancelTestPlugin(t, "throwing-log-parser", `
		shisho.log.warn("about to fail");
		throw new Error("boom");`)

	hookLog := &recordingHookLog{}
	_, err := mgr.RunFileParser(WithHookLog(context.Background(), hookLog), rt, "/some/file.bin", "bin")
	require.Error(t, err)

	assert.Equal(t, []string{"about to fail"}, hookLog.messages())
}

func TestShishoLog_HookLogDoesNotLeakIntoAnotherCall(t *testing.T) {
	t.Parallel()
	mgr, rt := installCancelTestPlugin(t, "leak-parser", `
		shisho.log.info("parsing " + context.filePath);
		return { title: "x" };`)

	first := &recordingHookLog{}
	_, err := mgr.RunFileParser(WithHookLog(context.Background(), first), rt, "/first.bin", "bin")
	require.NoError(t, err)

	// A call without a hook log, and concurrent calls with their own, on the
	// same runtime.
	_, err = mgr.RunFileParser(context.Background(), rt, "/none.bin", "bin")
	require.NoError(t, err)

	a, b := &recordingHookLog{}, &recordingHookLog{}
	var wg sync.WaitGroup
	for i := 0; i < 5; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, err := mgr.RunFileParser(WithHookLog(context.Background(), a), rt, "/a.bin", "bin")
			assert.NoError(t, err)
		}()
		go func() {
			defer wg.Done()
			_, err := mgr.RunFileParser(WithHookLog(context.Background(), b), rt, "/b.bin", "bin")
			assert.NoError(t, err)
		}()
	}
	wg.Wait()

	assert.Equal(t, []string{"parsing /first.bin"}, first.messages())
	assert.Equal(t, []string{"parsing /a.bin", "parsing /a.bin", "parsing /a.bin", "parsing /a.bin", "parsing /a.bin"}, a.messages())
	assert.Equal(t, []string{"parsing /b.bin", "parsing /b.bin", "parsing /b.bin", "parsing /b.bin", "parsing /b.bin"}, b.messages())
}

func TestShishoLog_LinesTheHookLogDoesNotKeepAreNeverBuffered(t *testing.T) {
	t.Parallel()
	mgr, rt := installCancelTestPlugin(t, "debug-drop-parser", `
		for (var i = 0; i < 1000; i++) { shisho.log.debug("debug line " + i); }
		shisho.log.info("info line");
		return { title: "x" };`)

	// The HookLog would record a debug line if it were handed one, so none
	// arriving means they were dropped when logged, not held until the flush.
	hookLog := &recordingHookLog{dropsDebug: true}
	_, err := mgr.RunFileParser(WithHookLog(context.Background(), hookLog), rt, "/some/file.bin", "bin")
	require.NoError(t, err)

	assert.Equal(t, []string{"info line"}, hookLog.messages())
}

func TestShishoLog_HookLogBufferStopsAtItsCapWithOneTruncationLine(t *testing.T) {
	t.Parallel()
	// Each line is 64 KiB, and the plugin writes twice the cap's worth.
	const lineLen = 64 << 10
	lines := 2 * maxHookLogBytes / lineLen
	mgr, rt := installCancelTestPlugin(t, "verbose-parser", `
		var line = new Array(`+strconv.Itoa(lineLen+1)+`).join("x");
		for (var i = 0; i < `+strconv.Itoa(lines)+`; i++) { shisho.log.info(line); }
		return { title: "x" };`)

	hookLog := &recordingHookLog{}
	_, err := mgr.RunFileParser(WithHookLog(context.Background(), hookLog), rt, "/some/file.bin", "bin")
	require.NoError(t, err)

	require.Greater(t, len(hookLog.lines), 1)
	kept := hookLog.lines[:len(hookLog.lines)-1]
	last := hookLog.lines[len(hookLog.lines)-1]

	total := 0
	for _, l := range kept {
		assert.Equal(t, models.LogLevelInfo, l.level)
		assert.Len(t, l.msg, lineLen)
		total += len(l.msg)
	}
	assert.LessOrEqual(t, total, maxHookLogBytes)
	assert.Less(t, len(kept), lines)

	assert.Equal(t, models.LogLevelWarn, last.level)
	assert.Contains(t, last.msg, strconv.Itoa(lines-len(kept))+" more lines")
	assert.Equal(t, logger.Data{"plugin": "verbose-parser", "plugin_scope": "test"}, last.data)
}

func TestShishoLog_HookLogBufferChargesEmptyLines(t *testing.T) {
	t.Parallel()
	// Empty lines still take memory to hold, so enough of them hit the cap.
	lines := maxHookLogBytes/hookLogLineOverhead + 1000
	mgr, rt := installCancelTestPlugin(t, "empty-line-parser", `
		for (var i = 0; i < `+strconv.Itoa(lines)+`; i++) { shisho.log.info(""); }
		return { title: "x" };`)

	hookLog := &recordingHookLog{}
	_, err := mgr.RunFileParser(WithHookLog(context.Background(), hookLog), rt, "/some/file.bin", "bin")
	require.NoError(t, err)

	require.NotEmpty(t, hookLog.lines)
	assert.Less(t, len(hookLog.lines), lines)
	assert.Equal(t, models.LogLevelWarn, hookLog.lines[len(hookLog.lines)-1].level)
}

// Without a HookLog, a line goes to the server log tagged as a HookLog line
// is, with the plugin's ID and scope apart. Not parallel: it swaps the
// logger's global output.
func TestShishoLog_ServerLineNamesThePluginAndItsScope(t *testing.T) {
	t.Setenv("LOG_LEVEL", "info")
	var out bytes.Buffer
	previous := logger.Output()
	logger.SetOutput(&out)
	t.Cleanup(func() { logger.SetOutput(previous) })

	mgr, rt := installCancelTestPlugin(t, "server-log-parser", `
		shisho.log.info("server line");
		return { title: "x" };`)
	_, err := mgr.RunFileParser(context.Background(), rt, "/some/file.bin", "bin")
	require.NoError(t, err)

	var found bool
	for _, raw := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var line map[string]any
		if json.Unmarshal([]byte(raw), &line) != nil || line["message"] != "server line" {
			continue
		}
		found = true
		data, _ := line["data"].(map[string]any)
		assert.Equal(t, "server-log-parser", data["plugin"], raw)
		assert.Equal(t, "test", data["plugin_scope"], raw)
	}
	assert.True(t, found, "the line reached the server log: %s", out.String())
}
