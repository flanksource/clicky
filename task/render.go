package task

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/flanksource/commons/text"

	"github.com/flanksource/clicky/api"
)

// PlainRender outputs the current task statuses in plain text without any interactive / ANSI / console features
func (tm *Manager) PlainRender() {
	if tm.noRender.Load() {
		return
	}
	// A custom LiveRenderer owns the whole block; render it once per tick
	// rather than the per-task dirty loop so its layout (e.g. a status table)
	// stays coherent in non-interactive / piped output.
	if r := tm.getLiveRenderer(); r != nil {
		tm.plainRenderLive(r)
		return
	}

	tm.mu.RLock()
	defer tm.mu.RUnlock()
	taskSnapshot := renderedTasks(tm.tasks)
	if len(taskSnapshot) == 0 {
		return
	}

	// noProgress mode: only print dirty tasks, never clear screen. Route
	// writes through the renderer's Output (original stderr captured at
	// manager init) so live progress stays out of StartCapturingOutput's
	// buffer and appears in real time. Guard each line with bufferMutex so
	// a concurrent log-serializer write cannot split a single line write.
	// prettyPlainDelta renders only log entries new since the last tick and
	// advances the per-task cursor, keeping the buffer intact for snapshots
	// and the final tree.
	output := tm.renderer.Output()
	for _, task := range taskSnapshot {
		if task.PopDirty() {
			rendered := task.prettyPlainDelta()
			if rendered.IsEmpty() {
				continue
			}
			tm.bufferMutex.Lock()
			if tm.noColor.Load() {
				fmt.Fprintf(output, "%s\n", rendered.String())
			} else {
				fmt.Fprintf(output, "%s\n", rendered.ANSI())
			}
			tm.bufferMutex.Unlock()
		}
	}
}

// plainRenderLive prints a custom LiveRenderer's block for one non-interactive
// tick, guarded by bufferMutex so a concurrent log-serializer write can't split
// the block.
func (tm *Manager) plainRenderLive(r LiveRenderer) {
	rendered := r.RenderLive(tm.snapshotTasks())
	if rendered.IsEmpty() {
		return
	}
	output := tm.renderer.Output()
	tm.bufferMutex.Lock()
	defer tm.bufferMutex.Unlock()
	if tm.noColor.Load() {
		fmt.Fprintf(output, "%s\n", rendered.String())
	} else {
		fmt.Fprintf(output, "%s\n", rendered.ANSI())
	}
}

func (tm *Manager) Pretty() api.Text {
	if tm == nil {
		return api.Text{}
	}
	return tm.prettyFromTasks(tm.snapshotTasks())
}

// renderLiveText produces the content for one live tick: the installed
// LiveRenderer's output when set, otherwise the default task-tree formatting.
// While output capture is active and work is still running, a tail of the
// newest captured lines is appended below either block so a long-running
// capture isn't a black hole until the stop flush.
func (tm *Manager) renderLiveText() api.Text {
	tasks := tm.snapshotTasks()
	r := tm.getLiveRenderer()
	if r == nil {
		return tm.liveTasks(tasks, tm.viewport().height)
	}
	text := r.RenderLive(tasks)
	if tail := tm.captureTailText(tasks, captureTailLines); tail.Content != "" {
		text.Children = append(text.Children, tail)
	}
	return text
}

// captureTailText renders the last captureTailLines captured stdout/stderr
// lines as a dim block for the live frame. Empty unless capture is active
// and at least one task is running — the running gate keeps the final frame
// free of lines StopCapturingOutput is about to replay in full, and the
// header's "last N of M" total includes lines already dropped by the
// bounded buffer.
func (tm *Manager) captureTailText(tasks []*Task, limit int) api.Text {
	running := false
	for _, t := range tasks {
		if t.Status() == StatusRunning {
			running = true
			break
		}
	}
	if !running {
		return api.Text{}
	}

	tm.bufferMutex.Lock()
	capturing := tm.capturingOutput
	total := tm.outputDropped + len(tm.outputBuffer)
	n := min(limit, len(tm.outputBuffer))
	entries := make([]OutputEntry, n)
	copy(entries, tm.outputBuffer[len(tm.outputBuffer)-n:])
	tm.bufferMutex.Unlock()

	if !capturing || n == 0 {
		return api.Text{}
	}

	header := "captured output"
	if total > n {
		header = fmt.Sprintf("captured output (last %d of %d lines)", n, total)
	}
	text := api.Text{Content: header + "\n", Style: "text-gray-400"}.Indent(2)
	for _, e := range entries {
		text.Children = append(text.Children, api.Text{Content: e.Line + "\n", Style: "text-gray-500"}.Indent(4))
	}
	return text
}

// prettyFromTasks formats a snapshot of tasks without needing locks.
//
// Row selection follows a priority order so long task lists stay useful:
//
//  1. Problem tasks (failed / warning / cancelled) — always shown, never
//     truncated. Hiding a failure behind "... N more" is the opposite of
//     what the user needs at a glance.
//  2. Running tasks — always shown, never truncated. The user almost
//     always cares what's still in flight right now.
//  3. Success tasks — filled in with whatever vertical budget is left
//     after problem + running + pending. Collapsed with a "first + …
//     N more + last" summary when they don't all fit.
//  4. Pending tasks — up to 5 plus a summary line.
//
// The budget is the terminal height reported by api.GetTerminalLines().
// When problem + running alone exceed the budget we still render all of
// them (overflow is preferable to hiding signal the user can act on).
func (tm *Manager) prettyFromTasks(tasks []*Task) api.Text {
	if len(tasks) == 0 {
		return api.Text{}
	}

	var problemTasks, runningTasks, successTasks, pendingTasks []api.Text
	for _, task := range tasks {
		rendered := task.Pretty()
		if rendered.IsEmpty() {
			continue
		}
		switch task.Status() {
		case StatusPending:
			pendingTasks = append(pendingTasks, rendered)
		case StatusRunning:
			runningTasks = append(runningTasks, rendered)
		case StatusFailed, StatusWarning, StatusCancelled, StatusFAIL, StatusERR:
			problemTasks = append(problemTasks, rendered)
		default:
			successTasks = append(successTasks, rendered)
		}
	}

	text := api.Text{Content: ""}

	const maxPending = 5
	pendingLines := len(pendingTasks)
	if pendingLines > maxPending {
		pendingLines = maxPending + 1 // visible + summary line
	}

	termHeight := api.GetTerminalLines()
	// Room left for success tasks after we reserve lines for the always-
	// shown buckets. Keep at least 3 so the success block can still show
	// first + summary + last when it overflows.
	successBudget := termHeight - len(problemTasks) - len(runningTasks) - pendingLines
	successBudget = max(successBudget, 3)

	appendTask := func(rendered api.Text) {
		text.Children = append(text.Children, rendered.Append("\n", "").Indent(2))
	}
	appendSummary := func(content string) {
		text.Children = append(text.Children, api.Text{
			Content: content,
			Style:   "text-gray-400",
		}.Indent(2))
	}

	// 1. Problems first — users should see failures at the top of the pane.
	for _, t := range problemTasks {
		appendTask(t)
	}

	// 2. Running next — current in-flight work.
	for _, t := range runningTasks {
		appendTask(t)
	}

	// 3. Success tasks, collapsed if they don't fit.
	if len(successTasks) > successBudget {
		appendTask(successTasks[0])
		appendSummary(fmt.Sprintf("... and %d more\n", len(successTasks)-2))
		appendTask(successTasks[len(successTasks)-1])
	} else {
		for _, t := range successTasks {
			appendTask(t)
		}
	}

	// 4. Pending last — queued work that hasn't started.
	if len(pendingTasks) > maxPending {
		for i := range maxPending {
			appendTask(pendingTasks[i])
		}
		appendSummary(fmt.Sprintf("... %d more pending\n", len(pendingTasks)-maxPending))
	} else {
		for _, t := range pendingTasks {
			appendTask(t)
		}
	}

	return text
}

// plainSummaryText builds the one-line gray closing summary emitted after a
// plain render loop ran, e.g. "12 tasks: 10 ok, 2 failed in 3.4s" — the
// per-tick PlainRender output already printed every task line.
func plainSummaryText(tasks []*Task) api.Text {
	var ok, failed int
	var start, end time.Time
	for _, t := range tasks {
		switch t.Status() {
		case StatusFailed, StatusWarning, StatusCancelled, StatusFAIL, StatusERR:
			failed++
		case StatusPending, StatusRunning:
			// not counted; final summaries normally see only terminal tasks
		default:
			ok++
		}
		t.mu.Lock()
		if !t.startTime.IsZero() && (start.IsZero() || t.startTime.Before(start)) {
			start = t.startTime
		}
		if t.endTime.After(end) {
			end = t.endTime
		}
		t.mu.Unlock()
	}

	label := "tasks"
	if len(tasks) == 1 {
		label = "task"
	}
	summary := fmt.Sprintf("%d %s: %d ok", len(tasks), label, ok)
	if failed > 0 {
		summary += fmt.Sprintf(", %d failed", failed)
	}
	if !start.IsZero() && end.After(start) {
		summary += " in " + text.HumanizeDuration(end.Sub(start))
	}
	return api.Text{Content: summary, Style: "text-gray-400"}
}

// interactiveRender renders tasks in place over the previous frame.
// Returns how many rows the cursor must move up to reach the top of the frame,
// or -1 when no frame was rendered: zero is a frame of one row.
// Live ticks are capped to the terminal height so the in-place redraw fits
// the screen; the final frame (final=true) is uncapped — rendering has
// stopped, scrollback can hold everything, and clipping failed tasks at
// exit hides exactly what the user needs most.
func (tm *Manager) interactiveRender(lastLines int, final bool) int {
	size := tm.viewport()
	var rendered api.Text
	if final {
		if renderer := tm.getLiveRenderer(); renderer != nil {
			rendered = renderer.RenderFinal(tm.snapshotTasks())
		} else {
			rendered = tm.Pretty()
		}
	} else {
		rendered = tm.renderLiveText()
	}
	var out string
	if tm.noColor.Load() {
		out = rendered.String()
	} else {
		out = rendered.ANSI()
	}

	if !final {
		out = size.fit(strings.TrimRight(out, " \n"))
	}

	// Strip trailing whitespace that lipgloss adds for line normalization.
	// This prevents bloated output in .cast recordings and piped output.
	lines := strings.Split(out, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	out = strings.Join(lines, "\n")

	if size != tm.frameSize {
		tm.frameSize = size
		resizeStreams(size)
	}
	tm.writeFrame(lines, size, lastLines, final)
	if out == "" {
		return -1
	}

	// Return PHYSICAL rows, not logical lines. A line wider than the terminal
	// soft-wraps onto multiple rows; counting newlines (strings.Count) would
	// undercount, so the next tick would move the cursor up too few rows and
	// frames would stack.
	return physicalRows(out, size.width) - 1
}

// writeFrame replaces the previous frame, whose top is lastLines rows up, with
// lines. The terminal may repaint between any two writes, so the whole tick is
// one synchronized update sent in one write. Terminals without synchronized
// output can still repaint halfway through it, so rows are overwritten rather
// than erased first.
//
// Queued log and stream output is printed where the frame was and stays in
// scrollback above the new one.
func (tm *Manager) writeFrame(lines []string, size viewport, lastLines int, final bool) {
	tm.bufferMutex.Lock()
	defer tm.bufferMutex.Unlock()
	output := tm.renderer.Output()
	above := tm.takeAbove()
	logs := tm.logSerializer != nil && tm.logSerializer.pending.Len() > 0
	empty := len(lines) == 1 && lines[0] == ""
	if empty && lastLines < 0 && above == "" && !logs {
		return
	}

	var b strings.Builder
	b.WriteString(ansi.SetModeSynchronizedOutput)
	if lastLines >= 0 {
		b.WriteString(strings.Repeat("\x1b[1A", lastLines) + "\r")
	}
	if empty || final || logs || above != "" {
		b.WriteString(ansi.EraseScreenBelow)
	}
	b.WriteString(above)
	if logs {
		// The logger targets a writer other than this terminal, so it gets its
		// own write, still inside the synchronized update.
		_, _ = output.WriteString(b.String())
		b.Reset()
		tm.logSerializer.FlushPending()
	}
	if !empty {
		if !final && (lastLines < 0 || logs || above != "") {
			// Scroll prior output into history before homing. Clearing the
			// screen or entering the alternate buffer would hide it.
			b.WriteString(strings.Repeat("\n", size.height-1) + ansi.CursorHomePosition)
		}
		for i, line := range lines {
			if i > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(line)
			// Erasing after a full row would erase its last cell: the cursor
			// is still on it until the next character wraps.
			if !final && lipgloss.Width(line) < size.width {
				b.WriteString(ansi.EraseLineRight)
			}
		}
		if !final && lastLines >= len(lines) {
			b.WriteString("\n" + ansi.EraseScreenBelow + "\x1b[1A")
		}
	}
	b.WriteString(ansi.ResetModeSynchronizedOutput)
	_, _ = output.WriteString(b.String())
}

// takeAbove drains the output bound for the renderer's own terminal: stream
// output, and log lines when the logger writes to the same terminal. Caller
// holds bufferMutex.
func (tm *Manager) takeAbove() string {
	var above strings.Builder
	queues := []*bytes.Buffer{&tm.outputAbove}
	if ser := tm.logSerializer; ser != nil && sameTerminal(ser.next, tm.renderer.Output().Writer()) {
		queues = append(queues, &ser.pending)
	}
	for _, queue := range queues {
		if queue.Len() == 0 {
			continue
		}
		above.Write(queue.Bytes())
		if queue.Bytes()[queue.Len()-1] != '\n' {
			above.WriteByte('\n')
		}
		queue.Reset()
	}
	return above.String()
}

// physicalRows returns how many terminal rows out occupies when printed at the
// given width, accounting for soft-wrapping of lines wider than width.
func physicalRows(out string, width int) int {
	if width <= 0 {
		width = 120
	}
	rows := 0
	for _, line := range strings.Split(out, "\n") {
		w := lipgloss.Width(line)
		if w <= width {
			rows++
		} else {
			rows += (w-1)/width + 1
		}
	}
	return rows
}
