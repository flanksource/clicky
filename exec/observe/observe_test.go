package observe_test

import (
	"context"
	"os/exec"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/flanksource/clicky/exec/observe"
)

func TestObserve(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Exec observation")
}

var _ = Describe("a command run through os/exec", func() {
	watch := func() *[]observe.Event {
		events := &[]observe.Event{}
		DeferCleanup(observe.Exec(func(event observe.Event) { *events = append(*events, event) }))
		return events
	}

	It("is reported with its arguments, environment names, exit code and error output", func() {
		events := watch()
		cmd := exec.Command("sh", "-c", "exit 3")
		cmd.Env = []string{"TOKEN=secret-value", "A=1", "TOKEN=other"}
		command := observe.Cmd(cmd)
		err := cmd.Run()
		command.Exited(err, "failed")

		Expect(*events).To(HaveLen(1))
		event := (*events)[0]
		Expect([]any{event.Phase, event.Command, event.Args, event.EnvKeys, event.ExitCode, event.Err, event.Stderr, event.PID}).
			To(Equal([]any{observe.Exit, "sh", []string{"-c", "exit 3"}, []string{"A", "TOKEN"}, 3, err, "failed", cmd.Process.Pid}))
		Expect(event.Duration).To(BeNumerically(">", 0))
	})

	It("is reported when it never started", func() {
		events := watch()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		cmd := exec.CommandContext(ctx, "sh", "-c", "true")
		command := observe.Cmd(cmd)
		command.Exited(cmd.Run(), "")

		Expect(*events).To(ConsistOf(And(HaveField("ExitCode", -1), HaveField("PID", 0), HaveField("Err", MatchError(context.Canceled)))))
	})

	It("is reported at its exit to an observer that arrived after it started", func() {
		cmd := exec.Command("sh", "-c", "true")
		command := observe.Cmd(cmd)
		Expect(cmd.Start()).To(Succeed())
		events := watch()
		command.Exited(cmd.Wait(), "")

		Expect(*events).To(ConsistOf(HaveField("Phase", observe.Exit)))
	})

	It("is reported without the credentials of its URLs", func() {
		events := watch()
		cmd := exec.Command("true", "https://token@example.com/a", "https://user:pass@example.com/b")
		observe.Cmd(cmd).Exited(cmd.Run(), "cannot read https://token@example.com/a")

		Expect(*events).To(ConsistOf(And(
			HaveField("Args", []string{"https://example.com/a", "https://example.com/b"}),
			HaveField("Stderr", "cannot read https://example.com/a"),
		)))
	})

	It("costs no allocation when nobody observes", func() {
		command := observe.Cmd(exec.Command("true"))
		Expect(testing.AllocsPerRun(100, func() { command.Exited(nil, "") })).To(BeZero())
	})
})
