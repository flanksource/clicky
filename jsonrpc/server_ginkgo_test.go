package jsonrpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("a server", func() {
	// serve is a client of a server running handle, and what Serve returned.
	serve := func(ctx context.Context, handle Handler, options Options) (*Client, *Server, func() error) {
		requests, out := io.Pipe()
		in, answers := io.Pipe()
		server := NewServer(answers, handle)
		ended := make(chan error, 1)
		go func() {
			ended <- server.Serve(ctx, requests)
			_ = answers.Close()
		}()
		options.Out, options.In = out, in
		client := New(options)
		go func() { _ = client.Run(ctx) }()
		return client, server, func() error { _ = out.Close(); return <-ended }
	}

	It("answers requests at once and ends with its input", func(ctx SpecContext) {
		release := make(chan struct{})
		client, _, end := serve(ctx, func(_ context.Context, method string, params json.RawMessage) (any, error) {
			if method == "slow" {
				<-release
			}
			return map[string]any{"method": method, "params": params}, nil
		}, Options{})
		slow := make(chan error, 1)
		go func() { _, err := client.Call(ctx, "slow", nil); slow <- err }()
		result, err := client.Call(ctx, "quick", []int{1})
		Expect(err).NotTo(HaveOccurred())
		Expect(string(result)).To(MatchJSON(`{"method":"quick","params":[1]}`))
		close(release)
		Expect(<-slow).NotTo(HaveOccurred())
		Expect(end()).To(Succeed())
	}, SpecTimeout(5*time.Second))

	It("cancels the request its client gave up on, and no other", func(ctx SpecContext) {
		started, cancelled := make(chan string, 2), make(chan string, 2)
		client, _, end := serve(ctx, func(ctx context.Context, method string, _ json.RawMessage) (any, error) {
			started <- method
			<-ctx.Done()
			cancelled <- method
			return nil, ctx.Err()
		}, Options{CancelRequests: true})
		short, cancel := context.WithCancel(ctx)
		go func() { _, _ = client.Call(short, "a", nil) }()
		Eventually(started).Should(Receive(Equal("a")))
		go func() { _, _ = client.Call(ctx, "b", nil) }()
		Eventually(started).Should(Receive(Equal("b")))
		cancel()
		Eventually(cancelled).Should(Receive(Equal("a")))
		Consistently(cancelled, "50ms").ShouldNot(Receive())
		Expect(end()).To(Succeed(), "the end of its input cancels the rest")
		Expect(cancelled).To(Receive(Equal("b")))
	}, SpecTimeout(5*time.Second))

	It("passes on an RPC error it wraps, and calls any other internal", func(ctx SpecContext) {
		client, _, end := serve(ctx, func(_ context.Context, method string, _ json.RawMessage) (any, error) {
			if method == "refuse" {
				return nil, fmt.Errorf("resolve: %w", &RPCError{Code: 7, Message: "denied"})
			}
			return nil, errors.New("broken")
		}, Options{})
		var refused *RPCError
		_, err := client.Call(ctx, "refuse", nil)
		Expect(AsRPCError(err, &refused)).To(BeTrue())
		Expect(refused).To(Equal(&RPCError{Code: 7, Message: "denied"}))
		_, err = client.Call(ctx, "break", nil)
		Expect(AsRPCError(err, &refused)).To(BeTrue())
		Expect(refused).To(Equal(&RPCError{Code: CodeInternal, Message: "broken"}))
		Expect(end()).To(Succeed())
	}, SpecTimeout(5*time.Second))

	It("notifies its client", func(ctx SpecContext) {
		got := make(chan string, 1)
		_, server, end := serve(ctx, nil, Options{Handlers: Handlers{OnNotification: func(method string, params json.RawMessage) { got <- method + string(params) }}})
		Expect(server.Notify("changed", []string{"a"})).To(Succeed())
		Eventually(got).Should(Receive(Equal(`changed["a"]`)))
		Expect(end()).To(Succeed())
	}, SpecTimeout(5*time.Second))

	It("refuses a line that is not a frame without repeating it", func(ctx SpecContext) {
		var out strings.Builder
		Expect(NewServer(&out, nil).Serve(ctx, strings.NewReader("password=hunter2\n"))).To(Succeed())
		Expect(out.String()).To(And(ContainSubstring("-32700"), ContainSubstring("16 bytes"), Not(ContainSubstring("hunter2"))))
	})
})
