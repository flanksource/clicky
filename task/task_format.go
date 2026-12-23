package task

import (
	"github.com/flanksource/clicky/api"
	"github.com/flanksource/commons/logger"
	"github.com/flanksource/commons/text"
	"log/slog"
	"time"
)

// getDuration returns formatted duration string
func (t *Task) getDuration() string {
	if t.status == StatusPending || t.startTime.IsZero() {
		return ""
	}
	// Note: This should be called with mutex already locked
	var end time.Time
	if t.endTime.IsZero() {
		end = time.Now()
	} else {
		end = t.endTime
	}

	return text.HumanizeDuration(end.Sub(t.startTime))
}

// Pretty returns a formatted task status with a log preview, or all buffered
// logs for a failure.
func (t *Task) Pretty() api.Text {
	t.mu.Lock()
	defer t.mu.Unlock()
	text, _ := t.prettyWithLogsAfter(0, true)
	return text
}

// prettyPlainDelta renders the task line and new logs without a preview limit
// before advancing the cursor past them.
func (t *Task) prettyPlainDelta() api.Text {
	t.mu.Lock()
	defer t.mu.Unlock()
	text, lastSeq := t.prettyWithLogsAfter(t.plainLogSeq, false)
	t.plainLogSeq = lastSeq
	return text
}

// Logger interface implementation methods

// getBufferedLogger ensures the buffered logger is initialized
func (t *Task) getBufferedLogger() *logger.BufferedLogger {
	t.loggerOnce.Do(func() {
		t.bufferedLogger = logger.NewBufferedLogger(1000)
		if t.ctx.Logger != nil {
			t.bufferedLogger.SetLogLevel(t.ctx.Logger.GetLevel())
		}
	})
	return t.bufferedLogger
}

// Tracef logs a trace message (implements Logger interface)
func (t *Task) Tracef(format string, args ...interface{}) {
	t.getBufferedLogger().Tracef(format, args...)
}

// Fatalf logs a fatal message (implements Logger interface)
func (t *Task) Fatalf(format string, args ...interface{}) {
	t.getBufferedLogger().Fatalf(format, args...)
	t.markLogForStreaming()
}

// WithValues returns the task itself (implements Logger interface - noop). The
// buffered logger ignores values and names, and returning it instead would
// skip markLogForStreaming.
func (t *Task) WithValues(_ ...interface{}) logger.Logger {
	return t
}

// IsTraceEnabled checks if trace level is enabled (implements Logger interface)
func (t *Task) IsTraceEnabled() bool {
	return t.getBufferedLogger().IsTraceEnabled()
}

// IsDebugEnabled checks if debug level is enabled (implements Logger interface)
func (t *Task) IsDebugEnabled() bool {
	return t.getBufferedLogger().IsDebugEnabled()
}

// IsLevelEnabled checks if a specific level is enabled (implements Logger interface)
func (t *Task) IsLevelEnabled(level logger.LogLevel) bool {
	return t.getBufferedLogger().IsLevelEnabled(level)
}

// GetLevel returns the current log level (implements Logger interface)
func (t *Task) GetLevel() logger.LogLevel {
	return t.getBufferedLogger().GetLevel()
}

// ClearLogs clears all buffered logs for this task
func (t *Task) ClearLogs() {
	t.logCursor.mu.Lock()
	defer t.logCursor.mu.Unlock()
	t.getBufferedLogger().ClearLogs()
	t.logCursor.last++
	t.logCursor.cleared = t.logCursor.last
	t.logCursor.entries = nil
}

// SetLogLevel sets the log level (implements Logger interface)
func (t *Task) SetLogLevel(level any) {
	t.getBufferedLogger().SetLogLevel(level)
}

// SetMinLogLevel sets the minimum log level (implements Logger interface)
func (t *Task) SetMinLogLevel(level any) {
	t.getBufferedLogger().SetMinLogLevel(level)
}

// V returns a verbose logger (implements Logger interface). Like Debugf and
// Tracef, levels above Info stay batched and do not count as activity.
func (t *Task) V(level any) logger.Verbose {
	parsed := logger.ParseLevel(t, level)
	verbose := t.getBufferedLogger().V(parsed)
	if parsed > logger.Info {
		return verbose
	}
	return taskVerbose{Verbose: verbose, task: t}
}

// WithV returns the task itself (implements Logger interface - noop)
func (t *Task) WithV(_ any) logger.Logger {
	return t
}

// Named returns the task itself (implements Logger interface - noop)
func (t *Task) Named(_ string) logger.Logger {
	return t
}

// WithoutName returns the task itself (implements Logger interface - noop)
func (t *Task) WithoutName() logger.Logger {
	return t
}

// WithSkipReportLevel returns the task itself (implements Logger interface - noop)
func (t *Task) WithSkipReportLevel(_ int) logger.Logger {
	return t
}

// GetSlogLogger returns the slog logger (implements Logger interface - unsupported)
func (t *Task) GetSlogLogger() *slog.Logger {
	return t.getBufferedLogger().GetSlogLogger()
}
