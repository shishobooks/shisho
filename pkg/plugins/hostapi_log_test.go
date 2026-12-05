package plugins

import (
	"context"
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

// recordingHookLog is a HookLog that keeps the lines it receives.
type recordingHookLog struct {
	mu    sync.Mutex
	lines []hookLogLine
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
