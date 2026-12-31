//go:build unix

package observe_test

import (
	"os/exec"
	"syscall"

	"github.com/flanksource/clicky/exec/observe"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = DescribeTable("reporting a process group leader", func(attr syscall.SysProcAttr) {
	var event observe.Event
	DeferCleanup(observe.Exec(func(e observe.Event) { event = e }))
	cmd := exec.Command("true")
	cmd.SysProcAttr = &attr
	command := observe.Cmd(cmd)
	Expect(cmd.Run()).To(Succeed())
	command.Exited(nil, "")
	Expect(event.PGID).To(Equal(cmd.Process.Pid))
},
	Entry("new session", syscall.SysProcAttr{Setsid: true}),
	Entry("new group", syscall.SysProcAttr{Setpgid: true}),
)
