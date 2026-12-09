//go:build unix

package exec

import (
	"bufio"
	"bytes"
	"io"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Process capture limits", func() {
	It("preserves unbounded capture by default", func() {
		process := NewExec("/bin/sh", "-c", "printf 0123456789; printf abcdefghij >&2").Run()

		Expect(process.GetStdout()).To(Equal("0123456789"))
		Expect(process.GetStderr()).To(Equal("abcdefghij"))
	})

	It("retains only the newest bytes from each captured stream", func() {
		process := NewExec("/bin/sh", "-c", "printf 0123456789; printf abcdefghij >&2").
			WithCaptureLimit(5).
			Run()

		Expect(process.GetStdout()).To(Equal("56789"))
		Expect(process.GetStderr()).To(Equal("fghij"))
		Expect(cap(process.captureOutput.stdout.data)).To(BeNumerically("<=", 5))
		Expect(cap(process.captureOutput.stderr.data)).To(BeNumerically("<=", 5))
	})

	It("retains the newest bytes across incremental writes", func() {
		capture := NewExecLogger()
		capture.setCaptureLimit(5)
		writer := capture.GetStderrWriter()

		_, err := writer.Write([]byte("012"))
		Expect(err).ToNot(HaveOccurred())
		_, err = writer.Write([]byte("345"))
		Expect(err).ToNot(HaveOccurred())
		_, err = writer.Write([]byte("6789"))

		Expect(err).ToNot(HaveOccurred())
		Expect(capture.GetStderr()).To(Equal("56789"))
		Expect(cap(capture.stderr.data)).To(BeNumerically("<=", 5))
	})

	It("tees complete streams while bounding only the captured snapshots", func() {
		var stdout bytes.Buffer
		var stderr bytes.Buffer
		process := NewExec("/bin/sh", "-c", "printf 0123456789; printf abcdefghij >&2").
			Stream(&stdout, &stderr).
			WithCaptureLimit(5).
			Run()

		Expect(stdout.String()).To(Equal("0123456789"))
		Expect(stderr.String()).To(Equal("abcdefghij"))
		Expect(process.GetStdout()).To(Equal("56789"))
		Expect(process.GetStderr()).To(Equal("fghij"))
	})

	It("exposes each captured tail before writing to its synchronous destination", func() {
		stdoutReader, stdoutWriter := io.Pipe()
		stderrReader, stderrWriter := io.Pipe()
		DeferCleanup(stdoutReader.Close)
		DeferCleanup(stderrReader.Close)
		DeferCleanup(stdoutWriter.Close)
		DeferCleanup(stderrWriter.Close)
		process := NewExec("/bin/sh", "-c", "printf 0123456789; printf abcdefghij >&2").
			Stream(stdoutWriter, stderrWriter).WithCaptureLimit(5)
		finished := make(chan *ExecResult, 1)
		go func() { finished <- process.Run().Result() }()

		Eventually(func() []StreamTail {
			stdout, stderr := process.OutputTail()
			return []StreamTail{stdout, stderr}
		}).Should(Equal([]StreamTail{{Data: "56789", Offset: 5}, {Data: "fghij", Offset: 5}}))
		Consistently(finished, 50*time.Millisecond).ShouldNot(Receive())
		for reader, expected := range map[*io.PipeReader]string{stdoutReader: "0123456789", stderrReader: "abcdefghij"} {
			got := make([]byte, len(expected))
			_, err := io.ReadFull(reader, got)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(got)).To(Equal(expected))
		}
		var result *ExecResult
		Eventually(finished).Should(Receive(&result))
		Expect(result.Error).NotTo(HaveOccurred())
	})

	It("completes with bounded tails when there is no live reader", func() {
		process := NewExec("/bin/sh", "-c", "printf 0123456789; printf abcdefghij >&2").
			WithProcessGroup().WithCaptureLimit(5).Run()
		Expect(process.Result().Error).NotTo(HaveOccurred())
		stdout, stderr := process.OutputTail()
		Expect([]StreamTail{stdout, stderr}).To(Equal([]StreamTail{{Data: "56789", Offset: 5}, {Data: "fghij", Offset: 5}}))
	})

	It("preserves the limit on wrapper clones", func() {
		run := NewExec("printf").WithCaptureLimit(4).AsWrapper()

		result, err := run("abcdefgh")

		Expect(err).ToNot(HaveOccurred())
		Expect(result.Stdout).To(Equal("efgh"))
	})

	It("reports how many bytes a rollover has discarded", func() {
		capture := NewExecLogger()
		capture.setCaptureLimit(5)
		writer := capture.GetStdoutWriter()

		_, err := writer.Write([]byte("012"))
		Expect(err).ToNot(HaveOccurred())
		stdout, _ := capture.Tail()
		Expect(stdout).To(Equal(StreamTail{Data: "012", Offset: 0}))

		_, err = writer.Write([]byte("3456789"))
		Expect(err).ToNot(HaveOccurred())

		stdout, _ = capture.Tail()
		Expect(stdout).To(Equal(StreamTail{Data: "56789", Offset: 5}))
		Expect(stdout.End()).To(BeEquivalentTo(10), "every byte written is accounted for")
	})

	It("keeps the discarded count across a re-cap and clears it on reset", func() {
		capture := NewExecLogger()
		capture.setCaptureLimit(4)
		_, err := capture.GetStdoutWriter().Write([]byte("0123456789"))
		Expect(err).ToNot(HaveOccurred())

		// Re-capping changes what is retained, not what the stream has carried.
		capture.setCaptureLimit(2)
		stdout, _ := capture.Tail()
		Expect(stdout).To(Equal(StreamTail{Data: "89", Offset: 8}))

		// A re-Run is a new stream, so its offsets start over.
		capture.Reset()
		stdout, _ = capture.Tail()
		Expect(stdout).To(Equal(StreamTail{Data: "", Offset: 0}))
	})

	It("rejects non-positive limits", func() {
		Expect(func() {
			NewExec("true").WithCaptureLimit(0)
		}).To(Panic())
		Expect(func() {
			NewExecLogger().setCaptureLimit(0)
		}).To(Panic())
	})

	It("delivers complete piped stdout while bounding its captured snapshot", func() {
		ready := make(chan *Process, 1)
		s := NewExec("cat").WithStdioPipe().WithCaptureLimit(5).Supervise(SuperviseOptions{
			RestartPolicy: RestartNo,
			OnStarted:     func(p *Process) { ready <- p },
		})
		s.Start()
		DeferCleanup(s.Stop)

		var proc *Process
		Eventually(ready, 5*time.Second).Should(Receive(&proc))
		_, err := io.WriteString(proc.Stdin(), "0123456789\n")
		Expect(err).ToNot(HaveOccurred())

		lineCh := make(chan string, 1)
		go func() {
			scanner := bufio.NewScanner(proc.StdoutReader())
			if scanner.Scan() {
				lineCh <- scanner.Text()
			}
		}()
		Eventually(lineCh, 5*time.Second).Should(Receive(Equal("0123456789")))
		Eventually(proc.GetStdout, 5*time.Second).Should(Equal("6789\n"))
	})
})
