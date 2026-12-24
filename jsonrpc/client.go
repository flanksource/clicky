package jsonrpc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"sync"
	"sync/atomic"
)

// ErrClosed is returned to in-flight Call/Notify once the client's read loop has
// stopped (process exit, EOF, or Close) or the peer no longer reads.
var ErrClosed = errors.New("jsonrpc: client closed")

// ErrNotAFrame ends a StrictFrames client whose peer wrote something else.
var ErrNotAFrame = errors.New("not a JSON-RPC frame")

// MaxFrameBytes bounds one line of either side.
const MaxFrameBytes = 10 << 20

// Options are a client's streams and how it treats its peer.
type Options struct {
	// Out is what the client writes to: a child's stdin.
	Out io.Writer
	// In is what the client reads from: a child's stdout.
	In io.Reader
	// OmitVersion drops the "jsonrpc":"2.0" field on outbound frames, as codex
	// app-server requires.
	OmitVersion bool
	// CancelRequests sends CancelMethod for a Call whose context ends before its
	// answer, so the peer can stop working on it.
	CancelRequests bool
	// StrictFrames closes the client on a line that is not a frame. The error
	// gives the line's length, never its text, which may hold a secret. Without
	// it such a line is ignored.
	StrictFrames bool
	Handlers     Handlers
}

// Client speaks newline-delimited JSON-RPC 2.0. A single Run goroutine owns the
// read side; Call/Notify are safe for concurrent use and serialize writes
// internally.
type Client struct {
	options Options

	wmu     sync.Mutex // serializes frame writes (one JSON object per line)
	pending sync.Map   // idKey(string) -> chan Frame
	nextID  atomic.Int64

	closeOnce sync.Once
	closed    chan struct{}
	closeErr  error // published by closing closed
}

// New builds a client over options' streams. Call Run to start the read loop.
func New(options Options) *Client {
	return &Client{options: options, closed: make(chan struct{})}
}

// Run reads frames until the reader hits EOF/error or ctx is cancelled, routing
// responses to their waiting Call, and peer-initiated traffic to Handlers. It
// returns the terminating error (nil on clean EOF). Run also runs Close on exit
// so pending calls unblock.
func (c *Client) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer func() { _ = c.Close() }()

	lines := make(chan []byte)
	scanErr := make(chan error, 1)
	go func() {
		scanner := newScanner(c.options.In)
		for scanner.Scan() {
			// Copy: scanner reuses its buffer between Scan calls.
			b := append([]byte(nil), scanner.Bytes()...)
			select {
			case lines <- b:
			case <-ctx.Done():
				return
			}
		}
		scanErr <- scanner.Err()
	}()

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-scanErr:
			err = explainScan(err)
			if err != nil {
				c.closeWithError(fmt.Errorf("%w: %w", ErrClosed, err))
			}
			return err
		case line := <-lines:
			if err := c.dispatch(line); err != nil {
				c.closeWithError(fmt.Errorf("%w: %w", ErrClosed, err))
				return err
			}
		}
	}
}

func newScanner(in io.Reader) *bufio.Scanner {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), MaxFrameBytes)
	return scanner
}

func explainScan(err error) error {
	if errors.Is(err, bufio.ErrTooLong) {
		return fmt.Errorf("JSON-RPC frame exceeds the %d MiB limit: %w", MaxFrameBytes>>20, err)
	}
	return err
}

func (c *Client) dispatch(line []byte) error {
	var f Frame
	if err := json.Unmarshal(line, &f); err != nil {
		if c.options.StrictFrames {
			return fmt.Errorf("a line of %d bytes on the peer's output is %w", len(line), ErrNotAFrame)
		}
		return nil // heartbeat noise
	}
	switch {
	case f.isResponse():
		if chAny, ok := c.pending.LoadAndDelete(idKey(f.ID)); ok {
			chAny.(chan Frame) <- f
		}
	case f.isRequest():
		// Handle on its own goroutine: a request handler may block (e.g. a
		// tool-permission round-trip awaiting a human), and the read loop must
		// keep flowing so responses to in-flight Calls (such as the interrupt
		// that unblocks a pending approval) are still delivered. Writes are
		// serialized by wmu, so concurrent replies are safe.
		go c.handleServerRequest(f)
	case f.isNotification():
		if c.options.Handlers.OnNotification != nil {
			c.options.Handlers.OnNotification(f.Method, f.Params)
		}
	}
	return nil
}

func (c *Client) handleServerRequest(f Frame) {
	if c.options.Handlers.OnRequest == nil {
		_ = c.write(Frame{ID: f.ID, Error: MethodNotFound(f.Method)})
		return
	}
	result, rpcErr := c.options.Handlers.OnRequest(ServerRequest{ID: f.ID, Method: f.Method, Params: f.Params})
	_ = c.write(replyTo(f.ID, result, rpcErr))
}

// replyTo is the response frame to id: rpcErr when set, else result.
func replyTo(id json.RawMessage, result any, rpcErr *RPCError) Frame {
	if rpcErr != nil {
		return Frame{ID: id, Error: rpcErr}
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return Frame{ID: id, Error: &RPCError{Code: CodeInternal, Message: "marshal result: " + err.Error()}}
	}
	return Frame{ID: id, Result: raw}
}

// Call issues a request and blocks until the matching response arrives, ctx is
// cancelled, or the client closes. An RPCError in the response is returned
// wrapped, for errors.As.
func (c *Client) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	key := strconv.FormatInt(c.nextID.Add(1), 10)
	id := json.RawMessage(key)

	ch := make(chan Frame, 1)
	c.pending.Store(key, ch)
	defer c.pending.Delete(key)

	f := Frame{ID: id, Method: method}
	if err := encodeParams(&f, params); err != nil {
		return nil, err
	}
	if err := c.write(f); err != nil {
		return nil, err
	}

	select {
	case resp := <-ch:
		if resp.Error != nil {
			return nil, fmt.Errorf("jsonrpc %q: error %d: %w", method, resp.Error.Code, resp.Error)
		}
		return resp.Result, nil
	case <-ctx.Done():
		if c.options.CancelRequests {
			// On its own goroutine: a peer that stopped reading must not hold a
			// caller that already gave up.
			go func() { _ = c.Notify(CancelMethod, cancelParams{ID: id}) }()
		}
		return nil, ctx.Err()
	case <-c.closed:
		return nil, c.closeErr
	}
}

// Notify sends an id-less notification and returns once it is written.
func (c *Client) Notify(method string, params any) error {
	f := Frame{Method: method}
	if err := encodeParams(&f, params); err != nil {
		return err
	}
	return c.write(f)
}

// Close stops the client and unblocks any pending Call with ErrClosed. It is
// idempotent and safe to call from any goroutine.
func (c *Client) Close() error {
	c.closeWithError(ErrClosed)
	return nil
}

func (c *Client) closeWithError(err error) {
	c.closeOnce.Do(func() {
		c.closeErr = err
		close(c.closed)
	})
}

func (c *Client) write(f Frame) error {
	select {
	case <-c.closed:
		return c.closeErr
	default:
	}
	if !c.options.OmitVersion {
		f.JSONRPC = "2.0"
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return writeLine(c.options.Out, f)
}

func encodeParams(f *Frame, params any) error {
	if params == nil {
		return nil
	}
	raw, err := json.Marshal(params)
	if err != nil {
		return fmt.Errorf("jsonrpc marshal params: %w", err)
	}
	f.Params = raw
	return nil
}

func writeLine(w io.Writer, f Frame) error {
	raw, err := json.Marshal(f)
	if err != nil {
		return fmt.Errorf("jsonrpc marshal frame: %w", err)
	}
	if _, err := w.Write(append(raw, '\n')); err != nil {
		return fmt.Errorf("%w: write: %w", ErrClosed, err)
	}
	return nil
}

// idKey normalizes a raw JSON id (number or string) to a stable map key so a
// response matches the request that allocated the id, regardless of how the peer
// re-serialized it.
func idKey(raw json.RawMessage) string {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return string(raw)
	}
	switch n := v.(type) {
	case float64:
		return strconv.FormatInt(int64(n), 10)
	case string:
		return n
	default:
		return string(raw)
	}
}
