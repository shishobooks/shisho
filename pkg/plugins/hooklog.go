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
	// the plugin's ID under "plugin".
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
