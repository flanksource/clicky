package jsonrpc

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestJSONRPC(t *testing.T) {
	if at := slices.Index(os.Args, "plugin"); at >= 0 {
		pretend(os.Args[at+1])
		return
	}
	RegisterFailHandler(Fail)
	RunSpecs(t, "JSON-RPC")
}

// peer is the other end of a client: the frames it sent, and a way to answer.
type peer struct {
	in  *bufio.Scanner
	out io.WriteCloser
}

func (p peer) read() Frame {
	GinkgoHelper()
	Expect(p.in.Scan()).To(BeTrue(), "expected a frame from the client")
	var f Frame
	Expect(json.Unmarshal(p.in.Bytes(), &f)).To(Succeed())
	return f
}

func (p peer) write(f Frame) {
	GinkgoHelper()
	f.JSONRPC = "2.0"
	Expect(writeLine(p.out, f)).To(Succeed())
}

func connect(ctx context.Context, options Options) (*Client, peer) {
	requests, out := io.Pipe()
	in, answers := io.Pipe()
	DeferCleanup(func() { _ = out.Close(); _ = answers.Close() })
	options.Out, options.In = out, in
	client := New(options)
	go func() { _ = client.Run(ctx) }()
	return client, peer{in: newScanner(requests), out: answers}
}

var _ = Describe("a client", func() {
	type outcome struct {
		result json.RawMessage
		err    error
	}
	call := func(ctx context.Context, client *Client, method string, params any) chan outcome {
		done := make(chan outcome, 1)
		go func() {
			result, err := client.Call(ctx, method, params)
			done <- outcome{result, err}
		}()
		return done
	}

	It("matches answers to their calls, whatever their order", func(ctx SpecContext) {
		client, peer := connect(ctx, Options{})
		first := call(ctx, client, "a", map[string]int{"n": 1})
		a := peer.read()
		second := call(ctx, client, "b", nil)
		b := peer.read()
		peer.write(Frame{ID: b.ID, Result: json.RawMessage(`"b"`)})
		peer.write(Frame{ID: a.ID, Result: json.RawMessage(`"a"`)})
		Expect(string((<-first).result)).To(Equal(`"a"`))
		Expect(string((<-second).result)).To(Equal(`"b"`))
	}, SpecTimeout(5*time.Second))

	It("returns the peer's error with its data", func(ctx SpecContext) {
		client, peer := connect(ctx, Options{})
		done := call(ctx, client, "turn/start", nil)
		peer.write(Frame{ID: peer.read().ID, Error: &RPCError{Code: -32001, Message: "overloaded", Data: json.RawMessage(`{"reason":"unavailable"}`)}})
		var refused *RPCError
		Expect((<-done).err).To(And(MatchError(ContainSubstring("overloaded")), MatchError(ContainSubstring("-32001")), Satisfy(func(err error) bool {
			return AsRPCError(err, &refused)
		})))
		Expect(string(refused.Data)).To(MatchJSON(`{"reason":"unavailable"}`))
	}, SpecTimeout(5*time.Second))

	It("delivers notifications and answers the peer's requests", func(ctx SpecContext) {
		got := make(chan string, 1)
		_, peer := connect(ctx, Options{Handlers: Handlers{
			OnNotification: func(method string, _ json.RawMessage) { got <- method },
			OnRequest: func(request ServerRequest) (any, *RPCError) {
				return map[string]string{"decision": "approve " + request.Method}, nil
			},
		}})
		peer.write(Frame{Method: "turn/completed"})
		Eventually(got).Should(Receive(Equal("turn/completed")))
		peer.write(Frame{ID: json.RawMessage(`"r1"`), Method: "permission"})
		reply := peer.read()
		Expect(string(reply.ID)).To(Equal(`"r1"`))
		Expect(string(reply.Result)).To(MatchJSON(`{"decision":"approve permission"}`))
	}, SpecTimeout(5*time.Second))

	It("refuses a request it has no handler for", func(ctx SpecContext) {
		_, peer := connect(ctx, Options{})
		peer.write(Frame{ID: json.RawMessage(`1`), Method: "permission"})
		Expect(peer.read().Error).To(Equal(MethodNotFound("permission")))
	}, SpecTimeout(5*time.Second))

	DescribeTable("a call given up on", func(ctx SpecContext, cancels bool) {
		client, peer := connect(ctx, Options{CancelRequests: cancels})
		short, cancel := context.WithCancel(ctx)
		done := call(short, client, "slow", nil)
		request := peer.read()
		cancel()
		Expect((<-done).err).To(MatchError(context.Canceled))
		go func() { _ = client.Notify("next", nil) }()
		next := peer.read()
		if !cancels {
			Expect(next.Method).To(Equal("next"))
			return
		}
		if next.Method == "next" {
			next = peer.read()
		}
		Expect(next.Method).To(Equal(CancelMethod))
		Expect(string(next.Params)).To(MatchJSON(`{"id":` + string(request.ID) + `}`))
	},
		Entry("tells the peer when asked to", SpecTimeout(5*time.Second), true),
		Entry("says nothing otherwise", SpecTimeout(5*time.Second), false),
	)

	It("ignores a line that is not a frame", func(ctx SpecContext) {
		client, peer := connect(ctx, Options{})
		done := call(ctx, client, "a", nil)
		request := peer.read()
		_, err := io.WriteString(peer.out, "heartbeat\n")
		Expect(err).NotTo(HaveOccurred())
		peer.write(Frame{ID: request.ID, Result: json.RawMessage(`1`)})
		Expect((<-done).err).NotTo(HaveOccurred())
	}, SpecTimeout(5*time.Second))

	It("closes on one when strict, without repeating it", func(ctx SpecContext) {
		client, peer := connect(ctx, Options{StrictFrames: true})
		done := call(ctx, client, "a", nil)
		peer.read()
		_, err := io.WriteString(peer.out, "password=hunter2\n")
		Expect(err).NotTo(HaveOccurred())
		Expect((<-done).err).To(And(MatchError(ErrClosed), MatchError(ErrNotAFrame), MatchError(ContainSubstring("16 bytes")),
			Not(MatchError(ContainSubstring("hunter2")))))
	}, SpecTimeout(5*time.Second))

	It("unblocks its calls when closed", func(ctx SpecContext) {
		client, peer := connect(ctx, Options{})
		done := call(ctx, client, "a", nil)
		peer.read()
		Expect(client.Close()).To(Succeed())
		Expect((<-done).err).To(MatchError(ErrClosed))
	}, SpecTimeout(5*time.Second))

	DescribeTable("delivers large frames and continues reading", func(ctx SpecContext, omitVersion bool, prefix string) {
		large := strings.Repeat("x", MaxFrameBytes-256)
		stream := strings.NewReader(prefix + `"method":"item","params":"` + large + "\"}\n" + prefix + "\"method\":\"done\"}\n")
		var methods []string
		client := New(Options{Out: io.Discard, In: stream, OmitVersion: omitVersion, Handlers: Handlers{OnNotification: func(method string, params json.RawMessage) {
			methods = append(methods, method)
			if method == "item" {
				Expect(params).To(HaveLen(len(large) + 2))
			}
		}}})
		Expect(client.Run(ctx)).To(Succeed())
		Expect(methods).To(Equal([]string{"item", "done"}))
	}, Entry("Codex", true, "{"), Entry("Claude", false, `{"jsonrpc":"2.0",`))

	It("reports the frame limit to the waiting call", func(ctx SpecContext) {
		requests, w := io.Pipe()
		defer func() { _ = requests.Close(); _ = w.Close() }()
		client := New(Options{Out: w, In: strings.NewReader(strings.Repeat("x", MaxFrameBytes+1)), OmitVersion: true})
		go func() {
			if bufio.NewScanner(requests).Scan() {
				_ = client.Run(ctx)
			}
		}()
		_, err := client.Call(ctx, "thread/resume", nil)
		Expect(err).To(And(MatchError(ErrClosed), MatchError(bufio.ErrTooLong), MatchError(ContainSubstring("10 MiB"))))
	}, SpecTimeout(10*time.Second))

	DescribeTable("normalizes ids", func(raw, key string) { Expect(idKey(json.RawMessage(raw))).To(Equal(key)) },
		Entry("a number", `5`, "5"), Entry("a string", `"abc"`, "abc"))
})
