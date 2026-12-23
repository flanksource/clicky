//go:build unix

package exec

import (
	"net"
	"strconv"
	"syscall"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("ListeningPorts", func() {
	It("returns nil for a non-positive pgid", func() {
		got, err := ListeningPorts(0)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(BeNil())
	})

	It("detects multiple ports opened in the current process group", func() {
		ln1, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		defer ln1.Close()
		ln2, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		defer ln2.Close()
		p1 := ln1.Addr().(*net.TCPAddr).Port
		p2 := ln2.Addr().(*net.TCPAddr).Port

		pgid, err := syscall.Getpgid(syscall.Getpid())
		Expect(err).NotTo(HaveOccurred())

		Eventually(func() []int {
			ports, perr := ListeningPorts(pgid)
			Expect(perr).NotTo(HaveOccurred())
			return ports
		}, "3s", "100ms").Should(And(ContainElement(p1), ContainElement(p2)),
			"expected to detect both bound ports "+strconv.Itoa(p1)+" and "+strconv.Itoa(p2))
	})
})
