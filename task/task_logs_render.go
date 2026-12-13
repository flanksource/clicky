package task

import (
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/flanksource/commons/logger"
	"github.com/samber/lo"

	"github.com/flanksource/clicky/api"
)

// prettyResult returns the result's own rendering, including intentionally empty results.
// Caller holds t.mu.
func (t *Task) prettyResult() (api.Text, bool) {
	if pretty, ok := t.result.(api.PrettyShort); ok {
		rv := reflect.ValueOf(pretty)
		if rv.Kind() != reflect.Pointer || (!rv.IsNil() && rv.Pointer() != reflect.ValueOf(t).Pointer()) {
			return api.Text{}.Add(pretty.PrettyShort()), true
		}
	}

	if pretty, ok := t.result.(api.Pretty); ok {
		rv := reflect.ValueOf(pretty)
		if rv.Kind() != reflect.Pointer || (!rv.IsNil() && rv.Pointer() != reflect.ValueOf(t).Pointer()) {
			return pretty.Pretty(), true
		}
	}

	return api.Text{}, false
}

func (t *Task) taskTitle() api.Text {
	var text api.Text

	duration := t.getDuration()
	displayName := t.name
	if t.modelName != "" {
		displayName = t.modelName + " " + displayName
	}
	if t.prompt != "" {
		truncatedPrompt := t.prompt
		displayName += fmt.Sprintf(" %q", truncatedPrompt)
	}
	if t.description != "" {
		displayName += ": " + t.description
	}

	text.Content = displayName
	text.Style = "max-w-[tw-20ch] truncate-suffix"
	text = text.Space().Append(fmt.Sprintf("%-10s", duration), "")
	// t.mu is held by the caller, so read the fields instead of t.Progress().
	if t.maxValue > 0 {
		text = text.Space().Append(progressBar(t.progress, t.maxValue), "text-gray-500")
	}
	if t.progressMetrics != nil {
		if t.maxValue == 0 {
			text = text.Space().Append(fmt.Sprint(t.progress), "text-gray-500")
		}
		text = text.Space().Append(t.progressMetrics.String(), "text-gray-500")
	}

	// Note: We can't call t.Status() here since it would try to acquire the same mutex
	// So we directly access t.status and handle the health check inline
	if health, ok := t.result.(HealthMixin); ok {
		switch health.Health() {
		case HealthOK:
			t.status = StatusSuccess
		case HealthWarning:
			t.status = StatusWarning
		case HealthError:
			t.status = StatusFailed
		case HealthPending:
			t.status = StatusPending
		}
	}
	return t.status.Apply(text)
}

// prettyWithLogsAfter renders the task's status line with buffered entries
// newer than after and returns the latest sequence seen by the renderer.
// Caller must hold t.mu.
func (t *Task) prettyWithLogsAfter(after uint64, preview bool) (api.Text, uint64) {
	if result, ok := t.prettyResult(); ok {
		return result, after
	}
	text := t.taskTitle()

	level := t.ctx.Logger.GetLevel()
	// Add logs as children if present from bufferedLogger
	bufferedLogs := t.getBufferedLogger().GetLogs()
	first := sort.Search(len(bufferedLogs), func(i int) bool { return bufferedLogs[i].Seq > after })
	bufferedLogs = bufferedLogs[first:]
	lastSeq := after
	if len(bufferedLogs) > 0 {
		lastSeq = bufferedLogs[len(bufferedLogs)-1].Seq
	}
	preview = preview && t.status.Health() != HealthError
	if preview {
		bufferedLogs = logPreview(bufferedLogs, level)
	}
	if len(bufferedLogs) > 0 {
		// Apply the task title's width constraint to the title alone in plain text.
		text = api.Text{}.Add(text)
	}
	for _, log := range bufferedLogs {
		style := t.logStyle(log.Level, level)
		if style == "" {
			continue
		}

		message := log.Message
		if preview {
			message = lo.Ellipsis(message, 500)
		}
		text.Children = append(text.Children, api.Text{
			Content: "\n" + message,
			Style:   style,
		})
	}

	return text, lastSeq
}

func (t *Task) logStyle(level, verbosity logger.LogLevel) string {
	if level > verbosity || (t.status == StatusSuccess && verbosity <= logger.Info && level == logger.Info) {
		return ""
	}
	switch level {
	case logger.Error:
		return "text-red-600"
	case logger.Warn:
		return "text-yellow-600"
	default:
		return "text-gray-400"
	}
}

func logPreview(logs []logger.BufferedLogEntry, level logger.LogLevel) []logger.BufferedLogEntry {
	maxLogs := 5
	switch {
	case level >= logger.Trace2:
		maxLogs = 1000
	case level >= logger.Trace1:
		maxLogs = 100
	case level >= logger.Trace:
		maxLogs = 50
	case level >= logger.Debug:
		maxLogs = 20
	}
	if len(logs) <= maxLogs {
		return logs
	}
	excess := len(logs) - maxLogs
	return append(logs[excess:], logger.BufferedLogEntry{Message: fmt.Sprintf("\t... %d more log lines ...", excess)})
}

const progressBarCells = 10

// progressBar renders a bounded progress as "value/maximum ▰▰▱▱…". The count
// is always the true value; only the bar's filled cells are clamped to its width.
func progressBar(value, maximum int) string {
	filled := min(max((value*progressBarCells+maximum/2)/maximum, 0), progressBarCells)
	return fmt.Sprintf("%d/%d %s%s", value, maximum,
		strings.Repeat("▰", filled), strings.Repeat("▱", progressBarCells-filled))
}
