package plugins

import (
	"context"

	"github.com/robinjoseph08/golib/logger"
)

// HookLog receives the shisho.log lines a plugin writes during a hook call,
// such as the log of the job that made the call. It is responsible for the
// server log line too.
type HookLog interface {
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

// hookLogBuffer holds a hook call's shisho.log lines for its HookLog until
// the call releases rt.mu, because a HookLog may write to the database (a
// job log stores each line as a row), and other calls to the plugin wait on
// rt.mu.
type hookLogBuffer struct {
	log   HookLog
	lines []bufferedLogLine
}

type bufferedLogLine struct {
	level, msg string
	data       logger.Data
}

func (b *hookLogBuffer) add(level, msg string, data logger.Data) {
	b.lines = append(b.lines, bufferedLogLine{level: level, msg: msg, data: data})
}

func (b *hookLogBuffer) flush() {
	for _, line := range b.lines {
		b.log.Log(line.level, line.msg, line.data)
	}
	b.lines = nil
}

// lockForHook takes rt.mu for a hook call made with ctx and returns the
// function that releases it. When ctx carries a HookLog, the call's
// shisho.log lines are buffered and handed to it, in order, right after the
// release, so they still land before anything the caller logs once the hook
// returns.
func (rt *Runtime) lockForHook(ctx context.Context) (unlock func()) {
	rt.mu.Lock()
	var buf *hookLogBuffer
	if log := hookLogFrom(ctx); log != nil {
		buf = &hookLogBuffer{log: log}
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
