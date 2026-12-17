package plugins

import (
	"context"
	"fmt"

	"github.com/robinjoseph08/golib/logger"
	"github.com/shishobooks/shisho/pkg/models"
)

// HookLog receives the shisho.log lines a plugin writes during a hook call,
// such as the log of the job that made the call. It is responsible for the
// server log line too.
type HookLog interface {
	// Keeps reports whether Log does anything with a line at level. Lines
	// it doesn't keep are dropped when the plugin logs them, so they never
	// take memory while the call runs.
	Keeps(level string) bool
	// Log writes msg at level, one of the models.LogLevel values. data holds
	// the plugin's ID under "plugin" and its scope under "plugin_scope". It
	// is called after the hook call has released the plugin's runtime, so it
	// may block (on a database write, say) without holding up the plugin.
	Log(level, msg string, data logger.Data)
}

type hookLogKey struct{}

// WithHookLog returns a context whose hook calls send their shisho.log
// lines to log instead of only the server log. It travels with the call's
// context, never the runtime, because one runtime serves concurrent calls
// from different jobs.
func WithHookLog(ctx context.Context, log HookLog) context.Context {
	return context.WithValue(ctx, hookLogKey{}, log)
}

// hookLogFrom returns the HookLog ctx carries, or nil.
func hookLogFrom(ctx context.Context) HookLog {
	if ctx == nil {
		return nil
	}
	log, _ := ctx.Value(hookLogKey{}).(HookLog)
	return log
}

const (
	// maxHookLogBytes caps what one hook call's shisho.log lines may hold
	// while the call runs, which can be minutes for a converter. A plugin
	// logs a few short lines per call, so this holds thousands of them, and
	// a scan's workers each hold at most this much at once.
	maxHookLogBytes = 1 << 20
	// hookLogLineOverhead is what each buffered line is charged on top of
	// its message, so a flood of empty lines reaches the cap too.
	hookLogLineOverhead = 64
)

// hookLogBuffer holds a hook call's shisho.log lines for its HookLog until
// the call releases rt.mu, because a HookLog may write to the database (a
// job log stores each line as a row), and other calls to the plugin wait on
// rt.mu.
type hookLogBuffer struct {
	log             HookLog
	pluginID, scope string
	lines           []bufferedLogLine
	bytes           int
	// dropped counts the lines past maxHookLogBytes.
	dropped int
}

type bufferedLogLine struct {
	level, msg string
}

func (b *hookLogBuffer) add(level, msg string) {
	if !b.log.Keeps(level) {
		return
	}
	size := len(msg) + hookLogLineOverhead
	if b.dropped > 0 || b.bytes+size > maxHookLogBytes {
		b.dropped++
		return
	}
	b.bytes += size
	b.lines = append(b.lines, bufferedLogLine{level: level, msg: msg})
}

func (b *hookLogBuffer) flush() {
	for _, line := range b.lines {
		b.log.Log(line.level, line.msg, b.data())
	}
	if b.dropped > 0 {
		b.log.Log(models.LogLevelWarn, fmt.Sprintf(
			"plugin logged more than %d KiB in one hook call; dropped its %d more lines",
			maxHookLogBytes>>10, b.dropped), b.data())
	}
	b.lines = nil
	b.bytes = 0
	b.dropped = 0
}

// data is the plugin's tag for each line, a new map each time because a
// HookLog may keep or change the one it is handed.
func (b *hookLogBuffer) data() logger.Data {
	return logger.Data{"plugin": b.pluginID, "plugin_scope": b.scope}
}

// lockForHook takes rt.mu for a hook call made with ctx and returns the
// function that releases it. When ctx carries a HookLog, the call's
// shisho.log lines are buffered and handed to it, in order, right after the
// release, so they still land before anything the caller logs once the hook
// returns.
func (rt *Runtime) lockForHook(ctx context.Context) (unlock func()) {
	if !rt.mu.TryLock() {
		if rt.onLockWait != nil {
			rt.onLockWait()
		}
		rt.mu.Lock()
	}
	var buf *hookLogBuffer
	if log := hookLogFrom(ctx); log != nil {
		buf = &hookLogBuffer{log: log, pluginID: rt.pluginID, scope: rt.scope}
	}
	rt.hookLog = buf
	return func() {
		rt.hookLog = nil
		rt.mu.Unlock()
		if buf != nil {
			buf.flush()
		}
	}
}
