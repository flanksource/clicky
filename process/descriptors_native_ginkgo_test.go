//go:build darwin || linux

package process

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("native descriptors", func() {
	var ctx = context.Background()

	DescribeTable("names an endpoint as lsof does", func(local, remote string, want Descriptor) {
		var got Descriptor
		setEndpoints(&got, netip.MustParseAddrPort(local), netip.MustParseAddrPort(remote))
		Expect(got).To(Equal(want))
	},
		Entry("a listener", "127.0.0.1:8080", "0.0.0.0:0", Descriptor{Name: "127.0.0.1:8080", LocalAddr: "127.0.0.1:8080", Port: 8080}),
		Entry("any address", "[::]:5353", "[::]:0", Descriptor{Name: "*:5353", LocalAddr: "*:5353", Port: 5353}),
		Entry("a socket not bound yet", "0.0.0.0:0", "0.0.0.0:0", Descriptor{Name: "*:*", LocalAddr: "*:*"}),
		Entry("a connection", "[::1]:5432", "[::1]:62805",
			Descriptor{Name: "[::1]:5432->[::1]:62805", LocalAddr: "[::1]:5432", RemoteAddr: "[::1]:62805", Port: 5432}),
	)

	It("reads files, pipes and sockets as lsof does", func() {
		if _, err := exec.LookPath("lsof"); err != nil {
			Skip("lsof not installed")
		}
		dir := GinkgoT().TempDir()
		for name, flags := range map[string]int{"read": os.O_RDONLY, "write": os.O_WRONLY, "both": os.O_RDWR} {
			file, err := os.OpenFile(filepath.Join(dir, name), flags|os.O_CREATE, 0o600)
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(file.Close)
		}
		reader, writer, err := os.Pipe()
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(reader.Close)
		DeferCleanup(writer.Close)
		for _, address := range []string{"127.0.0.1:0", "[::1]:0", ":0"} {
			listener, err := net.Listen("tcp", address)
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(listener.Close)
			client, err := net.Dial("tcp", listener.Addr().String())
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(client.Close)
			server, err := listener.Accept()
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(server.Close)
		}
		packets, err := net.ListenPacket("udp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(packets.Close)
		peer, err := net.Dial("udp", packets.LocalAddr().String())
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(peer.Close)

		descriptors, err := ReadDescriptors(ctx, os.Getpid())
		Expect(err).NotTo(HaveOccurred())
		got := map[string]Descriptor{}
		for _, d := range descriptors {
			got[d.FD] = d
		}
		want := lsofDescriptors(os.Getpid())
		compared := map[string]int{}
		for fd, expected := range want {
			actual, held := got[fd]
			if !held {
				continue // lsof's own pipe to this test, or closed in between
			}
			switch expected.Type {
			case "REG", "DIR", "IPv4", "IPv6":
				Expect(actual).To(Equal(expected), "descriptor "+fd)
				compared[expected.Type+expected.Protocol+expected.State]++
			}
		}
		Expect(compared).To(And(
			HaveKeyWithValue("REG", BeNumerically(">=", 3)), HaveKey("DIR"),
			HaveKey("IPv4TCPLISTEN"), HaveKey("IPv4TCPESTABLISHED"), HaveKey("IPv6TCPLISTEN"), HaveKey("IPv6TCPESTABLISHED"),
			HaveKeyWithValue("IPv4UDP", 2),
		))
		Expect(got[strconv.Itoa(int(reader.Fd()))]).To(And(HaveField("Type", Or(Equal("PIPE"), Equal("FIFO"))), HaveField("Access", AccessRead)))
	})

	It("counts what it lists, and lists more than fit a first guess", func() {
		before, err := OpenFileCount(ctx, os.Getpid())
		Expect(err).NotTo(HaveOccurred())
		for range 100 {
			file, err := os.Open(os.DevNull)
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(file.Close)
		}
		Expect(OpenFileCount(ctx, os.Getpid())).To(BeNumerically("~", before+100, 5))
	})

	It("finds the ports of a process and the process of a port", func() {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		Expect(err).NotTo(HaveOccurred())
		port := listener.Addr().(*net.TCPAddr).Port
		Expect(ListeningPorts(ctx, os.Getpid())).To(ContainElement(port))
		found, err := Listeners(ctx, port)
		Expect(err).NotTo(HaveOccurred())
		Expect(found.Holders).To(ConsistOf(And(
			HaveField("Process.PID", os.Getpid()),
			HaveField("Descriptor", And(HaveField("Port", port), HaveField("State", "LISTEN"))),
		)))

		Expect(listener.Close()).To(Succeed())
		found, err = Listeners(ctx, port)
		Expect(err).NotTo(HaveOccurred())
		Expect(found.Holders).To(BeEmpty())
	})

	It("finds who holds a file by any of its names, and with what access", func() {
		dir := GinkgoT().TempDir()
		path, link := filepath.Join(dir, "index.lock"), filepath.Join(dir, "hardlink")
		Expect(os.WriteFile(path, nil, 0o600)).To(Succeed())
		Expect(os.Link(path, link)).To(Succeed())
		reader, err := os.Open(path)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(reader.Close)
		writer := exec.Command("sh", "-c", `exec 9>>"$0"; echo ready; exec sleep 30`, link)
		output, err := writer.StdoutPipe()
		Expect(err).NotTo(HaveOccurred())
		Expect(writer.Start()).To(Succeed())
		DeferCleanup(func() { _ = writer.Process.Kill(); _ = writer.Wait() })
		_, err = bufio.NewReader(output).ReadString('\n')
		Expect(err).NotTo(HaveOccurred())

		found, err := Holders(ctx, path)
		Expect(err).NotTo(HaveOccurred())
		held := func(pid int, access string) OmegaMatcher {
			return And(HaveField("Process.PID", pid), HaveField("Descriptor", And(HaveField("Access", access), HaveField("Type", "REG"), HaveField("Name", path))))
		}
		Expect(found.Holders).To(ConsistOf(held(os.Getpid(), AccessRead), held(writer.Process.Pid, AccessWrite)))
	})

	It("tells a process it may not inspect from one that is gone", func() {
		if os.Getuid() == 0 {
			Skip("root may inspect every process")
		}
		_, err := ReadDescriptors(ctx, 1)
		Expect(err).To(MatchError(os.ErrPermission))
		_, err = OpenFileCount(ctx, 1)
		Expect(err).To(MatchError(os.ErrPermission))
		Expect(Descriptors(ctx, 1)).To(BeEmpty())

		gone := exec.Command("true")
		Expect(gone.Run()).To(Succeed())
		_, err = ReadDescriptors(ctx, gone.Process.Pid)
		Expect(err).To(Or(MatchError(syscall.ESRCH), MatchError(os.ErrNotExist)))

		found, err := Listeners(ctx, 1)
		Expect(err).NotTo(HaveOccurred())
		Expect(found.Unreadable).To(ContainElement(HaveField("PID", 1)))
	})
})

// lsofDescriptors is lsof's own account of pid's descriptors, by descriptor.
func lsofDescriptors(pid int) map[string]Descriptor {
	GinkgoHelper()
	output, err := exec.Command("lsof", "-nP", "-a", "-p", strconv.Itoa(pid), "-F", "fatPnT").Output()
	Expect(err).NotTo(HaveOccurred())
	byFD := map[string]Descriptor{}
	var current Descriptor
	flush := func() {
		if current.FD != "" {
			byFD[current.FD] = current
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		value := line[1:]
		switch line[0] {
		case 'f':
			flush()
			current = Descriptor{FD: value}
		case 'a':
			current.Access = strings.TrimSpace(value)
		case 't':
			current.Type = value
		case 'P':
			current.Protocol = value
		case 'T':
			if state, ok := strings.CutPrefix(value, "ST="); ok {
				current.State = state
			}
		case 'n':
			current.Name = value
			if current.Type != "IPv4" && current.Type != "IPv6" {
				continue
			}
			current.LocalAddr, current.RemoteAddr, _ = strings.Cut(value, "->")
			_, err := fmt.Sscan(current.LocalAddr[strings.LastIndexByte(current.LocalAddr, ':')+1:], &current.Port)
			Expect(err).NotTo(HaveOccurred())
		}
	}
	flush()
	return byFD
}
