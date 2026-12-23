package task

import (
	"fmt"
	"slices"
	"strings"

	"github.com/flanksource/commons/logger"
)

// contextLogger returns the Logger to install on the task's context: the task
// itself, so lines logged through ctx.Logger land in the task's buffered
// logger and render under the task's line in the tree instead of interleaving
// with global logger output. It initializes the buffered logger first (while
// ctx.Logger still points at the previous logger, whose level seeds the
// buffer's level).
func (t *Task) contextLogger() logger.Logger {
	t.getBufferedLogger()
	return t
}

// taskVerbose is the verbose logger for Info and more-severe levels. It calls
// markLogForStreaming for each write that reaches the task's buffer.
type taskVerbose struct {
	logger.Verbose
	task    *Task
	filters []string
}

// buffers reports whether the buffered logger keeps message: the level is
// enabled, and message is neither blank nor filtered.
func (v taskVerbose) buffers(message string) bool {
	if !v.Enabled() || strings.TrimSpace(message) == "" {
		return false
	}
	for _, filter := range v.filters {
		if strings.Contains(message, filter) {
			return false
		}
	}
	return true
}

func (v taskVerbose) Infof(format string, args ...interface{}) {
	message := fmt.Sprintf(format, args...)
	v.Verbose.Infof("%s", message)
	if v.buffers(message) {
		v.task.markLogForStreaming()
	}
}

func (v taskVerbose) Write(p []byte) (int, error) {
	n, err := v.Verbose.Write(p)
	if slices.ContainsFunc(strings.Split(string(p), "\n"), v.buffers) {
		v.task.markLogForStreaming()
	}
	return n, err
}

func (v taskVerbose) WithValues(keysAndValues ...interface{}) logger.Verbose {
	v.Verbose = v.Verbose.WithValues(keysAndValues...)
	return v
}

func (v taskVerbose) WithFilter(filters ...string) logger.Verbose {
	v.Verbose = v.Verbose.WithFilter(filters...)
	v.filters = slices.Concat(v.filters, filters)
	return v
}

func (v taskVerbose) Always() logger.Verbose {
	v.Verbose = v.Verbose.Always()
	return v
}
