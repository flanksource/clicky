//go:build darwin || linux

package process

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Table", func() {
	It("lists a group leader and its grandchild with their parents, group and owner", func() {
		cmd := exec.Command("sh", "-c", "sleep 60 & echo $!; wait")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		output, err := cmd.StdoutPipe()
		Expect(err).NotTo(HaveOccurred())
		Expect(cmd.Start()).To(Succeed())
		DeferCleanup(func() {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			_ = cmd.Wait()
		})
		line, err := bufio.NewReader(output).ReadString('\n')
		Expect(err).NotTo(HaveOccurred())
		grandchild, err := strconv.Atoi(strings.TrimSpace(line))
		Expect(err).NotTo(HaveOccurred())

		table, err := Table(context.Background())
		Expect(err).NotTo(HaveOccurred())
		member := func(pid, ppid int) OmegaMatcher {
			return And(HaveField("PID", pid), HaveField("PPID", ppid), HaveField("PGID", cmd.Process.Pid),
				HaveField("UID", os.Getuid()), HaveField("Active", true),
				HaveField("StartedAt", HaveValue(BeTemporally("~", time.Now(), 5*time.Second))))
		}
		both := ConsistOf(member(cmd.Process.Pid, os.Getpid()), member(grandchild, cmd.Process.Pid))
		Expect(table.Subtree(cmd.Process.Pid)).To(both)
		Expect(table.Group(cmd.Process.Pid)).To(both)
	})

	It("lists other users' processes and marks zombies", func() {
		cmd := exec.Command("true")
		Expect(cmd.Start()).To(Succeed())
		DeferCleanup(func() { _ = cmd.Wait() })
		Eventually(func() (Process, error) {
			table, err := Table(context.Background())
			if err != nil {
				return Process{}, err
			}
			first, _ := table.Get(1)
			Expect(first).To(And(HaveField("UID", 0), HaveField("Name", Not(BeEmpty()))))
			child, _ := table.Get(cmd.Process.Pid)
			return child, nil
		}, 5*time.Second, 20*time.Millisecond).Should(And(HaveField("Status", "zombie"), HaveField("Active", false)))
	})
})

var _ = Describe("ReadUsage", func() {
	It("agrees with ps on this process", func() {
		spent := time.Now()
		for time.Since(spent) < 200*time.Millisecond { //nolint:revive // spends CPU time to measure
		}
		usage, err := ReadUsage(context.Background(), os.Getpid())
		Expect(err).NotTo(HaveOccurred())
		listed, err := Discover(context.Background(), SnapshotOptions{})
		Expect(err).NotTo(HaveOccurred())
		self, _ := listed.Get(os.Getpid())
		Expect(usage.CPUTime).To(And(BeNumerically(">", 100*time.Millisecond), BeNumerically("~", self.CPUTime, 500*time.Millisecond)))
		Expect(float64(usage.RSSBytes)).To(BeNumerically("~", float64(self.RSSBytes), float64(self.RSSBytes)/4))
	})

	DescribeTable("tells a busy process from an idle one", func(script, state string) {
		cmd := exec.Command("sh", "-c", script)
		Expect(cmd.Start()).To(Succeed())
		DeferCleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		Eventually(func() (string, error) {
			usage, err := ReadUsage(context.Background(), cmd.Process.Pid)
			return usage.State, err
		}, 5*time.Second, 20*time.Millisecond).Should(Equal(state))
	},
		Entry("busy", "while :; do :; done", "running"),
		Entry("idle", "exec sleep 30", "sleep"),
	)

	It("fails for a process that is gone, rather than reading zero", func() {
		cmd := exec.Command("true")
		Expect(cmd.Run()).To(Succeed())
		_, err := ReadUsage(context.Background(), cmd.Process.Pid)
		Expect(err).To(HaveOccurred())
	})
})
