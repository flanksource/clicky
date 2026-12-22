package task

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/flanksource/clicky/api"
	"golang.org/x/term"
)

type viewport struct{ width, height int }

func (tm *Manager) viewport() viewport {
	// StartCapturingOutput replaces os.Stderr with a pipe. The renderer
	// retains the terminal, including its updated size after a resize.
	if f, ok := tm.renderer.Output().Writer().(*os.File); ok {
		if w, h, err := term.GetSize(int(f.Fd())); err == nil && w > 0 && h > 0 {
			return viewport{w, h}
		}
	}
	return viewport{api.GetTerminalWidth(), api.GetTerminalLines()}
}

func (v viewport) fit(out string) string {
	lines := strings.SplitN(out, "\n", v.height+1)
	lines = lines[:min(len(lines), v.height)]
	for i, line := range lines {
		lines[i] = ansi.Truncate(displayLine(line), v.width, "…")
	}
	return strings.Join(lines, "\n")
}

// displayLine keeps the text and colours of a line and drops what would move the
// cursor or erase inside the frame. Like a terminal, it shows only what a
// progress bar wrote after its last carriage return.
func displayLine(line string) string {
	line = strings.ReplaceAll(strings.TrimRight(line, " \r"), "\t", "    ")
	if at := strings.LastIndexByte(line, '\r'); at >= 0 {
		indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
		line = indent + line[at+1:]
	}
	var b strings.Builder
	var state byte
	for len(line) > 0 {
		seq, width, n, next := ansi.DecodeSequence(line, state, nil)
		colour := strings.HasPrefix(seq, "\x1b[") && strings.HasSuffix(seq, "m")
		if width > 0 || colour || strings.HasPrefix(seq, "\x1b]8;") {
			b.WriteString(seq)
		}
		line, state = line[n:], next
	}
	return b.String()
}

type liveRow struct {
	title api.Text
	logs  []api.Text
	shown int
}

// Fill only rows selected for this frame. A long queue should not allocate
// a buffered logger or format a progress bar for every waiting task.
func (q liveQueue) fill(idx, limit int) {
	if q.rows[idx] != nil {
		return
	}
	t := q.tasks[idx]
	t.mu.Lock()
	defer t.mu.Unlock()
	r := &liveRow{title: t.taskTitle()}
	q.rows[idx] = r
	r.title.Content, _, _ = strings.Cut(r.title.Content, "\n")
	if limit == 0 || t.status == StatusPending {
		return
	}
	level := t.ctx.Logger.GetLevel()
	logs := t.getBufferedLogger().GetLogs()
	for i := len(logs) - 1; i >= 0 && len(r.logs) < limit; i-- {
		style := t.logStyle(logs[i].Level, level)
		if style == "" {
			continue
		}
		message := strings.TrimSuffix(logs[i].Message, "\n")
		for len(r.logs) < limit {
			at := strings.LastIndexByte(message, '\n')
			r.logs = append(r.logs, api.Text{Content: message[at+1:], Style: style})
			if at < 0 {
				break
			}
			message = message[:at]
		}
	}
}

type liveQueue struct {
	tasks                                []*Task
	rows                                 map[int]*liveRow
	active, problems, completed, pending []int
}

func queueForDisplay(tasks []*Task) liveQueue {
	q := liveQueue{tasks: tasks, rows: make(map[int]*liveRow)}
	for idx, t := range tasks {
		t.mu.Lock()
		result, custom := t.prettyResult()
		t.mu.Unlock()
		if custom {
			if result.IsEmpty() {
				continue
			}
			if first, _, multi := strings.Cut(result.String(), "\n"); multi {
				result = api.Text{Content: first + " …", Style: result.Style}
			}
			q.rows[idx] = &liveRow{title: result}
		}
		switch t.Status() {
		case StatusRunning:
			q.active = append(q.active, idx)
		case StatusPending:
			q.pending = append(q.pending, idx)
		case StatusFailed, StatusFAIL, StatusERR, StatusWarning, StatusCancelled:
			q.problems = append(q.problems, idx)
		default:
			q.completed = append(q.completed, idx)
		}
	}
	return q
}

// Reserve one line for each visible task before sharing the spare space.
// When the queue overflows, keep recent completions and the next tasks
// around the running work. Restore registration order after selection.
func (q liveQueue) selectRows(height int) ([]int, string) {
	overflow := len(q.active)+len(q.problems)+len(q.pending)+len(q.completed) > height
	budget := height
	if overflow && height > 1 {
		budget--
	}
	running := min(len(q.active), budget)
	if len(q.problems) > 0 && budget > 1 {
		running = min(running, budget-1)
	}
	problems := min(len(q.problems), budget-running)
	visible := append(slices.Clone(q.active[:running]), q.problems[:problems]...)
	demand := 0
	for _, idx := range visible {
		q.fill(idx, height-1)
		demand += len(q.rows[idx].logs)
	}
	free := budget - len(visible)
	if overflow {
		free -= min(free, height/3, demand)
	}
	done := min(len(q.completed), max(free/2, free-len(q.pending)))
	next := min(len(q.pending), free-done)
	visible = append(visible, q.completed[len(q.completed)-done:]...)
	visible = append(visible, q.pending[:next]...)
	for _, idx := range visible[running+problems:] {
		q.fill(idx, height-len(visible))
	}
	slices.Sort(visible)
	if !overflow || height == 1 {
		return visible, ""
	}
	var hidden []string
	for _, count := range []struct {
		n     int
		label string
	}{
		{len(q.problems) - problems, "problems"}, {len(q.active) - running, "running"},
		{len(q.completed) - done, "completed"}, {len(q.pending) - next, "pending"},
	} {
		if count.n > 0 {
			hidden = append(hidden, fmt.Sprintf("%d %s", count.n, count.label))
		}
	}
	return visible, "… " + strings.Join(hidden, " · ")
}

func (tm *Manager) liveTasks(tasks []*Task, height int) api.Text {
	q := queueForDisplay(tasks)
	visible, summary := q.selectRows(height)
	free := height - len(visible)
	if summary != "" {
		free--
	}
	withLogs := 0
	for _, idx := range visible {
		if len(q.rows[idx].logs) > 0 {
			withLogs++
		}
	}
	// Leave each task one diagnostic before reserving a capture header and tail.
	tail := tm.captureTailText(tasks, min(captureTailLines, max(0, free-withLogs-1)))
	if !tail.IsEmpty() {
		free -= 1 + len(tail.Children)
	}
	for free > 0 {
		before := free
		for _, i := range visible {
			row := q.rows[i]
			if free > 0 && row.shown < len(row.logs) {
				row.shown++
				free--
			}
		}
		if before == free {
			break
		}
	}
	var frame api.Text
	for _, idx := range visible {
		row := q.rows[idx]
		if len(frame.Children) > 0 {
			frame = frame.Append("\n", "")
		}
		frame = frame.Add(row.title)
		for i := row.shown - 1; i >= 0; i-- {
			frame = frame.Append("\n    ", "").Add(row.logs[i])
		}
	}
	if summary != "" {
		frame = frame.Append("\n"+summary, "text-gray-400")
	}
	if !tail.IsEmpty() {
		frame = frame.Append("\n", "").Add(tail)
	}
	return frame
}
