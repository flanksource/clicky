package jsonrpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

// Handler answers one request. An *RPCError it returns, wrapped or not, is sent
// as is; any other error is an internal one. ctx ends when the peer cancels the
// request or stops the server.
type Handler func(ctx context.Context, method string, params json.RawMessage) (any, error)

// Server answers a peer's requests, each on its own goroutine, until the peer
// closes its stream. A program serving on stdout must print nothing else there.
type Server struct {
	handle Handler

	wmu sync.Mutex
	out io.Writer

	mu      sync.Mutex
	running map[string]context.CancelFunc
}

// NewServer answers requests with handle, writing to out.
func NewServer(out io.Writer, handle Handler) *Server {
	return &Server{handle: handle, out: out, running: map[string]context.CancelFunc{}}
}

// Serve reads requests from in until it ends, then cancels those still running
// and waits for them.
func (s *Server) Serve(ctx context.Context, in io.Reader) error {
	ctx, cancel := context.WithCancel(ctx)
	var requests sync.WaitGroup
	defer requests.Wait()
	defer cancel()

	lines := newScanner(in)
	for lines.Scan() {
		var f Frame
		if err := json.Unmarshal(lines.Bytes(), &f); err != nil {
			// The line's text stays out of the answer: it may hold a secret.
			reply := Frame{ID: json.RawMessage("null"), Error: &RPCError{Code: CodeParse, Message: fmt.Sprintf("a line of %d bytes is %v", len(lines.Bytes()), ErrNotAFrame)}}
			if err := s.write(reply); err != nil {
				return err
			}
			continue
		}
		switch {
		case f.isRequest():
			running := s.begin(ctx, f.ID)
			requests.Go(func() { s.answer(running, f) })
		case f.Method == CancelMethod:
			var params cancelParams
			if json.Unmarshal(f.Params, &params) == nil {
				s.end(params.ID)
			}
		}
	}
	if err := explainScan(lines.Err()); err != nil {
		return fmt.Errorf("read a request: %w", err)
	}
	return nil
}

// Notify sends the peer an id-less notification.
func (s *Server) Notify(method string, params any) error {
	f := Frame{Method: method}
	if err := encodeParams(&f, params); err != nil {
		return err
	}
	return s.write(f)
}

func (s *Server) begin(ctx context.Context, id json.RawMessage) context.Context {
	ctx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running[idKey(id)] = cancel
	return ctx
}

func (s *Server) end(id json.RawMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cancel, ok := s.running[idKey(id)]; ok {
		cancel()
		delete(s.running, idKey(id))
	}
}

func (s *Server) answer(ctx context.Context, f Frame) {
	defer s.end(f.ID)
	result, err := s.handle(ctx, f.Method, f.Params)
	var rpcErr *RPCError
	if err != nil && !errors.As(err, &rpcErr) {
		rpcErr = &RPCError{Code: CodeInternal, Message: err.Error()}
	}
	// A peer that is gone cannot be answered; Serve ends with its stream.
	_ = s.write(replyTo(f.ID, result, rpcErr))
}

func (s *Server) write(f Frame) error {
	f.JSONRPC = "2.0"
	s.wmu.Lock()
	defer s.wmu.Unlock()
	return writeLine(s.out, f)
}
