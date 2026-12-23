//go:build !windows

package process

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/types"
)

var _ = Describe("process descriptors", func() {
	It("lists the open files of many processes, leaving out a pid that is not running", func() {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		defer listener.Close()
		child := exec.Command("sleep", "30")
		Expect(child.Start()).To(Succeed())
		defer child.Process.Kill() //nolint:errcheck
		exited := exec.Command("true")
		Expect(exited.Run()).To(Succeed())

		byPID, err := Descriptors(context.Background(), os.Getpid(), child.Process.Pid, exited.Process.Pid)
		Expect(err).NotTo(HaveOccurred())
		Expect(byPID).To(HaveLen(2))
		Expect(byPID[os.Getpid()]).To(ContainElement(HaveField("Port", listener.Addr().(*net.TCPAddr).Port)))
		Expect(byPID[child.Process.Pid]).To(ContainElement(HaveField("FD", "cwd")))
	})

	It("lists a live process's open files and listening ports", func() {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		defer listener.Close()
		path := filepath.Join(GinkgoT().TempDir(), "held-open.txt")
		file, err := os.Create(path)
		Expect(err).NotTo(HaveOccurred())
		defer file.Close()
		resolved, err := filepath.EvalSymlinks(path)
		Expect(err).NotTo(HaveOccurred())

		byPID, err := Descriptors(context.Background(), os.Getpid())
		Expect(err).NotTo(HaveOccurred())
		descriptors := byPID[os.Getpid()]
		Expect(descriptors).To(ContainElement(HaveField("Name", Or(Equal(path), Equal(resolved)))))
		Expect(descriptors).To(ContainElement(And(
			HaveField("Port", listener.Addr().(*net.TCPAddr).Port),
			HaveField("State", "LISTEN"),
		)))
	})

	DescribeTable("reads a live process's environment, limited by options",
		func(options EnvironmentOptions, want types.GomegaMatcher) {
			cmd := exec.Command("sleep", "30")
			cmd.Env = []string{"ACME_PROBE=left=right", "ACME_OTHER=1", "PATH=" + os.Getenv("PATH")}
			Expect(cmd.Start()).To(Succeed())
			defer cmd.Process.Kill() //nolint:errcheck

			Eventually(func() (map[string]string, error) {
				return Environment(context.Background(), cmd.Process.Pid, options)
			}).Should(want)
		},
		// darwin appends the kernel's own apple_* entries to every environment.
		Entry("every variable when no keys or prefixes are given", EnvironmentOptions{},
			And(HaveKeyWithValue("ACME_PROBE", "left=right"), HaveKeyWithValue("ACME_OTHER", "1"), HaveKey("PATH"))),
		Entry("only the named keys and prefixes", EnvironmentOptions{Keys: []string{"PATH"}, Prefixes: []string{"ACME_P"}},
			Equal(map[string]string{"ACME_PROBE": "left=right", "PATH": os.Getenv("PATH")})),
	)
})
