package task

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/flanksource/clicky/api"
)

type outputChannel uint8

const (
	taskLogs    outputChannel = 1 << iota // task.Infof, rendered inside the frame
	loggerLines                           // commons logger, buffered by logSerializer
	captured                              // stdout/stderr under StartCapturingOutput
	uncaptured                            // stdout/stderr through the renderer's liveStream
)

// outputLines are the shapes subprocesses and loggers print: short, wrapping,
// wide, coloured, tabbed, and progress bars that rewrite their own line.
var outputLines = []string{
	"", "short", strings.Repeat("x", 90), strings.Repeat("界", 40), "\x1b[31mred\x1b[0m", "a\tb",
	"10%\r50%\r100%", "\x1b[2K\rprogress",
}

type flickerScenario struct {
	height, tasks int
	channels      outputChannel
	ops           []byte
	// unsynchronized plays on a terminal that ignores synchronized output.
	unsynchronized bool
}

type flickerReport struct {
	ticks      int
	writes     int
	blankTicks int      // ticks that showed a row blank although it held text before and after
	blankRows  int      // most such rows in one visible state
	flashTicks int      // ticks that showed text from neither the old nor the new screen
	idleMoves  int      // ticks that moved or dropped a task though nothing had happened
	ghosts     []string // tasks left on screen or in scrollback more than once
	logs       int
	badLogs    []string // logger and stdout lines not kept exactly once
	hiddenLogs int      // logger and stdout lines that ended up off screen
}

// run plays ops, two bytes each, against a renderer drawing on a vtScreen.
func (sc flickerScenario) run(tb testing.TB) flickerReport {
	tb.Helper()
	const width = 60
	api.SetTerminalLines(sc.height)
	api.SetTerminalWidth(width)
	tb.Cleanup(api.InvalidateTerminalSize)

	screen := newVTScreen(width, sc.height)
	screen.unsynchronized = sc.unsynchronized
	tm := &Manager{renderer: lipgloss.NewRenderer(screen), capturingOutput: sc.channels&captured != 0}
	tm.isInteractive.Store(true)
	tm.noColor.Store(true)
	tm.logSerializer = newLogSerializingWriter(&tm.bufferMutex, screen, true)
	for i := range sc.tasks {
		tm.tasks = append(tm.tasks, tm.newTask(fmt.Sprintf("task-%03d", i)))
	}
	capture := &bufferingWriter{stream: "stdout", manager: tm}
	stdout := &liveStream{owner: tm}

	var report flickerReport
	var tokens []string
	token := func() string {
		tokens = append(tokens, fmt.Sprintf("line-%04d", len(tokens)))
		return tokens[len(tokens)-1]
	}
	idle := true
	lastLines := tm.interactiveRender(-1, false)
	tick := func() {
		before := screen.lines()
		screen.frames = nil
		lastLines = tm.interactiveRender(lastLines, false)
		report.observe(before, screen, idle)
		idle = true
	}
	for i := 0; i+1 < len(sc.ops); i += 2 {
		op, arg := sc.ops[i]%8, int(sc.ops[i+1])
		if op > 4 {
			tick()
			continue
		}
		idle = false
		t := tm.tasks[arg%len(tm.tasks)]
		if op == 0 {
			advance(t, arg)
			continue
		}
		channel, line := outputChannel(1<<(op-1)), outputLines[arg%len(outputLines)]
		switch sc.channels & channel {
		case taskLogs:
			t.Infof("detail %s", line)
		case loggerLines:
			_, _ = fmt.Fprintf(tm.logSerializer, "%s %s\n", line, token())
		case captured:
			_, _ = fmt.Fprintf(capture, "captured %s\n", line)
		case uncaptured:
			stdout.deliver([]byte(line + " "))
			stdout.deliver([]byte(token() + "\n"))
		}
	}
	tick()
	report.settle(tm.tasks, tokens, screen)
	return report
}

func advance(t *Task, arg int) {
	switch t.Status() {
	case StatusPending:
		t.SetStatus(StatusRunning)
	case StatusRunning:
		t.SetStatus([]Status{StatusSuccess, StatusSuccess, StatusFailed}[arg%3])
	}
}

// observe compares every state visible during one tick with the screens before
// and after it.
func (r *flickerReport) observe(before []string, screen *vtScreen, idle bool) {
	after := screen.lines()
	r.ticks++
	r.writes += len(screen.frames)
	blank, flash := 0, false
	for _, frame := range screen.frames {
		rows := 0
		for i, line := range frame {
			if line == "" && before[i] != "" && after[i] != "" {
				rows++
			}
			flash = flash || line != "" && line != before[i] && line != after[i]
		}
		blank = max(blank, rows)
	}
	if blank > 0 {
		r.blankTicks++
	}
	r.blankRows = max(r.blankRows, blank)
	if flash {
		r.flashTicks++
	}
	if idle && !sameTaskRows(before, after) {
		r.idleMoves++
	}
}

var taskNamePattern = regexp.MustCompile(`task-\d{3}`)

func sameTaskRows(before, after []string) bool {
	for i := range before {
		if taskNamePattern.FindString(before[i]) != taskNamePattern.FindString(after[i]) {
			return false
		}
	}
	return true
}

func (r *flickerReport) settle(tasks []*Task, tokens []string, screen *vtScreen) {
	history, visible := screen.history(), strings.Join(screen.lines(), "\n")
	for _, t := range tasks {
		if n := strings.Count(history, t.Name()); n > 1 {
			r.ghosts = append(r.ghosts, fmt.Sprintf("%s×%d", t.Name(), n))
		}
	}
	// A token can wrap across rows, so look for it with the row breaks removed.
	history, visible = strings.ReplaceAll(history, "\n", ""), strings.ReplaceAll(visible, "\n", "")
	r.logs = len(tokens)
	for _, token := range tokens {
		if strings.Count(history, token) != 1 {
			r.badLogs = append(r.badLogs, token)
		}
		if !strings.Contains(visible, token) {
			r.hiddenLogs++
		}
	}
}

func randomOps(seed uint64, n int) []byte {
	rng := rand.New(rand.NewPCG(seed, 0))
	ops := make([]byte, n)
	for i := range ops {
		ops[i] = byte(rng.UintN(256))
	}
	return ops
}

func fuzzRender(f *testing.F, channels outputChannel, check func(*testing.T, flickerReport)) {
	fuzzScenario(f, flickerScenario{channels: channels}, check)
}

func fuzzScenario(f *testing.F, scenario flickerScenario, check func(*testing.T, flickerReport)) {
	for seed := range uint64(4) {
		f.Add(uint8(15), uint8(5), randomOps(seed, 80))  // every task fits
		f.Add(uint8(15), uint8(59), randomOps(seed, 80)) // more tasks than rows
	}
	f.Fuzz(func(t *testing.T, height, tasks uint8, ops []byte) {
		sc := scenario
		sc.height, sc.tasks, sc.ops = 1+int(height)%50, 1+int(tasks)%100, ops
		check(t, sc.run(t))
	})
}

// A row that holds text before and after a tick must not go blank in between:
// that blank is the flicker.
func FuzzRenderNeverBlanksOccupiedRows(f *testing.F) {
	fuzzRender(f, taskLogs|loggerLines|captured|uncaptured, func(t *testing.T, r flickerReport) {
		if r.blankTicks > 0 {
			t.Errorf("%d of %d ticks blanked occupied rows, up to %d rows at once (%.1f writes per tick)",
				r.blankTicks, r.ticks, r.blankRows, float64(r.writes)/float64(r.ticks))
		}
	})
}

// A row may show its old or its new text during a tick, nothing else. Logger
// lines painted where the frame goes and then scrolled away break this.
func FuzzRenderNeverFlashesLogsOverFrame(f *testing.F) {
	fuzzRender(f, loggerLines|uncaptured, func(t *testing.T, r flickerReport) {
		if r.flashTicks > 0 {
			t.Errorf("%d of %d ticks flashed text from neither the old nor the new screen; %d of %d printed lines ended off screen",
				r.flashTicks, r.ticks, r.hiddenLogs, r.logs)
		}
	})
}

// Without synchronized output a terminal can repaint halfway through a write,
// so rows have to be overwritten in place, never erased first. Ticks that print
// lines above the frame redraw the screen and are left out.
func FuzzRenderOverwritesInPlaceWithoutSynchronizedOutput(f *testing.F) {
	fuzzScenario(f, flickerScenario{channels: taskLogs | captured, unsynchronized: true}, func(t *testing.T, r flickerReport) {
		if r.blankTicks > 0 {
			t.Errorf("%d of %d ticks blanked occupied rows, up to %d rows at once", r.blankTicks, r.ticks, r.blankRows)
		}
	})
}

// Every kind of output must settle into one copy of each task and one of each
// printed line, and a tick with nothing new must not move any task.
func FuzzRenderManagedOutputSettlesCleanly(f *testing.F) {
	fuzzRender(f, taskLogs|loggerLines|captured|uncaptured, func(t *testing.T, r flickerReport) {
		if len(r.ghosts) > 0 {
			t.Errorf("stale copies of task rows left behind: %v", r.ghosts)
		}
		if len(r.badLogs) > 0 {
			t.Errorf("printed lines lost or duplicated: %v", r.badLogs)
		}
		if r.idleMoves > 0 {
			t.Errorf("%d idle ticks moved task rows", r.idleMoves)
		}
	})
}

// BenchmarkRenderFlicker attributes the flicker: it drives one output channel
// at a time and reports how often a tick exposes each defect.
func BenchmarkRenderFlicker(b *testing.B) {
	for _, tasks := range []int{6, 60} {
		for _, output := range []struct {
			name     string
			channels outputChannel
		}{
			{"quiet", 0}, {"task-logs", taskLogs}, {"logger", loggerLines},
			{"captured", captured}, {"uncaptured", uncaptured},
		} {
			b.Run(fmt.Sprintf("tasks=%d/%s", tasks, output.name), func(b *testing.B) {
				var total flickerReport
				ghosted := 0
				for i := range b.N {
					r := flickerScenario{height: 16, tasks: tasks, channels: output.channels, ops: randomOps(uint64(i), 160)}.run(b)
					total.ticks += r.ticks
					total.writes += r.writes
					total.blankTicks += r.blankTicks
					total.flashTicks += r.flashTicks
					total.blankRows = max(total.blankRows, r.blankRows)
					if len(r.ghosts) > 0 {
						ghosted++
					}
				}
				ticks := float64(total.ticks)
				b.ReportMetric(float64(total.writes)/ticks, "writes/tick")
				b.ReportMetric(100*float64(total.blankTicks)/ticks, "%blank-ticks")
				b.ReportMetric(float64(total.blankRows), "max-blank-rows")
				b.ReportMetric(100*float64(total.flashTicks)/ticks, "%flash-ticks")
				b.ReportMetric(100*float64(ghosted)/float64(b.N), "%ghosted-runs")
			})
		}
	}
}
