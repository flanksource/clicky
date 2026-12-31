package observe_test

import (
	"context"
	"os"
	"os/exec"
	"runtime"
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
		wantKeys := []string{"A", "TOKEN"}
		if runtime.GOOS == "windows" {
			wantKeys = []string{"A", "SYSTEMROOT", "TOKEN"}
		}
		Expect([]any{event.Phase, event.Command, event.Args, event.EnvKeys, event.ExitCode, event.Err, event.Stderr, event.PID}).
			To(Equal([]any{observe.Exit, "sh", []string{"-c", "exit 3"}, wantKeys, 3, err, "failed", cmd.Process.Pid}))
		Expect(event.Duration).To(BeNumerically(">", 0))
		Expect(event.PGID).To(BeZero())
	})

	It("captures inherited keys at start even for late observers", func() {
		const key = "CLICKY_OBSERVE_INHERITED"
		GinkgoT().Setenv(key, "inherited")
		cmd := exec.Command("true")
		command := observe.Cmd(cmd)
		Expect(cmd.Start()).To(Succeed())
		Expect(os.Unsetenv(key)).To(Succeed())
		events := watch()
		command.Exited(cmd.Wait(), "")
		Expect(*events).To(ConsistOf(HaveField("EnvKeys", ContainElement(key))))
	})

	It("does not inherit keys for an explicitly empty environment", func() {
		events := watch()
		cmd := exec.Command("true")
		cmd.Env = []string{}
		observe.Cmd(cmd).Exited(cmd.Run(), "")
		var wantKeys []string
		if runtime.GOOS == "windows" {
			wantKeys = []string{"SYSTEMROOT"}
		}
		Expect(*events).To(ConsistOf(HaveField("EnvKeys", ConsistOf(wantKeys))))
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

	It("removes userinfo through the last @ only within the authority", func() {
		events := watch()
		const url = "https://user:p@ss@example.com/repo@ref"
		cmd := exec.Command("true", url, "https://example.com?q=@name", "https://example.com#@ref")
		observe.Cmd(cmd).Exited(cmd.Run(), "cannot read "+url)
		Expect(*events).To(ConsistOf(And(
			HaveField("Args", []string{"https://example.com/repo@ref", "https://example.com?q=@name", "https://example.com#@ref"}),
			HaveField("Stderr", "cannot read https://example.com/repo@ref"),
		)))
	})

	It("costs no allocation when nobody observes", func() {
		command := observe.Cmd(exec.Command("true"))
		Expect(testing.AllocsPerRun(100, func() { command.Exited(nil, "") })).To(BeZero())
	})
})
