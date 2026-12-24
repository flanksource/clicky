package jsonrpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// pretend is this test binary run as a program that serves JSON-RPC.
func pretend(mode string) {
	if mode == "broken" {
		fmt.Fprintln(os.Stderr, "no such model")
		os.Exit(3)
	}
	server := NewServer(os.Stdout, func(ctx context.Context, method string, _ json.RawMessage) (any, error) {
		switch method {
		case "initialize", "pid":
			return os.Getpid(), nil
		case "env":
			_, found := os.LookupEnv("JSONRPC_TEST_SECRET")
			return found, nil
		case "die":
			fmt.Fprintln(os.Stderr, "out of memory")
			os.Exit(9)
		case "leave":
			os.Exit(0)
		case "chatter":
			fmt.Println("password=hunter2")
			<-ctx.Done()
		case "hang":
			<-ctx.Done()
			fmt.Fprintln(os.Stderr, "cancelled")
			return nil, ctx.Err()
		case "refuse":
			return nil, &RPCError{Code: 1, Message: "refused"}
		}
		return nil, MethodNotFound(method)
	})
	if err := server.Serve(context.Background(), os.Stdin); err != nil {
		os.Exit(1)
	}
	if mode == "stubborn" {
		time.Sleep(time.Hour) // select {} would end as a deadlock
	}
	os.Exit(0)
}

var _ = Describe("a process", func() {
	open := func(mode string, change func(*ProcessOptions)) *Process {
		GinkgoHelper()
		options := ProcessOptions{Command: []string{os.Args[0], "-test.run=^TestJSONRPC$", "plugin", mode}}
		if change != nil {
			change(&options)
		}
		process, err := NewProcess(options)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(process.Close)
		return process
	}
	pid := func(ctx context.Context, process *Process) int {
		GinkgoHelper()
		var id int
		Expect(process.Call(ctx, "pid", nil, &id)).To(Succeed())
		return id
	}

	It("starts once, seeing only the environment it is given", func(ctx SpecContext) {
		Expect(os.Setenv("JSONRPC_TEST_SECRET", "secret")).To(Succeed())
		DeferCleanup(os.Unsetenv, "JSONRPC_TEST_SECRET")
		process := open("ok", nil)
		first := pid(ctx, process)
		Expect(first).NotTo(Equal(os.Getpid()))
		Expect(pid(ctx, process)).To(Equal(first))
		var inherited bool
		Expect(process.Call(ctx, "env", nil, &inherited)).To(Succeed())
		Expect(inherited).To(BeFalse())
		given := open("ok", func(o *ProcessOptions) { o.Env = InheritEnv([]string{"PATH"}, []string{"JSONRPC_TEST_"}) })
		Expect(given.Call(ctx, "env", nil, &inherited)).To(Succeed())
		Expect(inherited).To(BeTrue())
	}, SpecTimeout(20*time.Second))

	It("greets the program each time it starts", func(ctx SpecContext) {
		var greeted []int
		process := open("ok", func(o *ProcessOptions) {
			o.Initialize = func(ctx context.Context, call Call) error {
				var id int
				defer func() { greeted = append(greeted, id) }()
				return call(ctx, "initialize", nil, &id)
			}
		})
		Expect(process.Start(ctx)).To(Succeed())
		Expect(greeted).To(HaveLen(1), "Start greets it without another call")
		first := pid(ctx, process)
		Expect(process.Call(ctx, "die", nil, nil)).To(MatchError(And(ContainSubstring("exit status 9"), ContainSubstring("out of memory"))))
		second := pid(ctx, process)
		Expect(second).NotTo(Equal(first))
		Expect(greeted).To(Equal([]int{first, second}))
	}, SpecTimeout(20*time.Second))

	It("stops a program it cannot greet", func(ctx SpecContext) {
		process := open("ok", func(o *ProcessOptions) {
			o.Initialize = func(context.Context, Call) error { return errors.New("speaks v9, not v1") }
		})
		Expect(process.Call(ctx, "pid", nil, nil)).To(MatchError(ContainSubstring("speaks v9, not v1")))
	}, SpecTimeout(20*time.Second))

	It("passes on a refusal and keeps the program", func(ctx SpecContext) {
		process := open("ok", nil)
		first := pid(ctx, process)
		var refused *RPCError
		Expect(AsRPCError(process.Call(ctx, "refuse", nil, nil), &refused)).To(BeTrue())
		Expect(refused.Message).To(Equal("refused"))
		Expect(process.Call(ctx, "pid", make(chan int), nil)).To(MatchError(ContainSubstring("marshal params")))
		Expect(pid(ctx, process)).To(Equal(first))
	}, SpecTimeout(20*time.Second))

	It("gives up with its caller, and says a clean exit is not the caller's", func(ctx SpecContext) {
		process := open("ok", nil)
		first := pid(ctx, process)
		short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
		defer cancel()
		Expect(process.Call(short, "hang", nil, nil)).To(MatchError(context.DeadlineExceeded))
		Expect(pid(ctx, process)).To(Equal(first))
		Expect(process.Call(ctx, "leave", nil, nil)).To(And(MatchError(ErrClosed), Not(MatchError(context.Canceled)), MatchError(ContainSubstring("without answering leave"))))
	}, SpecTimeout(20*time.Second))

	It("stops a program that prints something else, without repeating it", func(ctx SpecContext) {
		Expect(open("ok", nil).Call(ctx, "chatter", nil, nil)).To(And(MatchError(ErrNotAFrame), Not(MatchError(ContainSubstring("hunter2")))))
	}, SpecTimeout(20*time.Second))

	It("does not repeat an answer it cannot decode", func(ctx SpecContext) {
		var wrong []string
		Expect(open("ok", nil).Call(ctx, "pid", nil, &wrong)).To(MatchError(MatchRegexp(`its answer to pid, \d+ bytes, does not decode as \*\[\]string`)))
	}, SpecTimeout(20*time.Second))

	It("stops when unused, and starts again when asked", func(ctx SpecContext) {
		process := open("ok", func(o *ProcessOptions) { o.Idle = 50 * time.Millisecond })
		first := pid(ctx, process)
		Eventually(func() bool { process.mu.Lock(); defer process.mu.Unlock(); return process.running == nil }).Should(BeTrue())
		Expect(pid(ctx, process)).NotTo(Equal(first))
	}, SpecTimeout(20*time.Second))

	It("kills a program that outlives its input", func(ctx SpecContext) {
		process := open("stubborn", func(o *ProcessOptions) { o.Grace = 100 * time.Millisecond })
		pid(ctx, process)
		running, began := process.running, time.Now()
		Expect(process.Close()).To(Succeed(), "Close waits for the exit")
		Expect(time.Since(began)).To(BeNumerically(">=", 100*time.Millisecond), "it was given its grace")
		Expect(running.err).To(MatchError(ContainSubstring("killed")))
	}, SpecTimeout(10*time.Second))

	It("fails when its program does, is missing, or is closed", func(ctx SpecContext) {
		Expect(open("broken", nil).Call(ctx, "pid", nil, nil)).To(MatchError(ContainSubstring("no such model")))
		missing, err := NewProcess(ProcessOptions{Command: []string{"/nowhere/" + strconv.Itoa(os.Getpid())}})
		Expect(err).NotTo(HaveOccurred())
		Expect(missing.Call(ctx, "pid", nil, nil)).To(MatchError(os.ErrNotExist))
		_, err = NewProcess(ProcessOptions{})
		Expect(err).To(HaveOccurred())
		closed := open("ok", nil)
		Expect(closed.Close()).To(Succeed())
		Expect(closed.Call(ctx, "pid", nil, nil)).To(MatchError(ContainSubstring("closed")))
	}, SpecTimeout(20*time.Second))
})
