// Package jsonrpc speaks newline-delimited JSON-RPC 2.0 over a pair of streams,
// normally a child process's stdin and stdout: a bidirectional Client, a Server
// for the program on the other end, and a Process that starts such a program
// when it is first asked and again after it exits.
//
// Either side may issue id-correlated requests and id-less notifications. Some
// peers (codex app-server) omit the "jsonrpc" field, so Options can too.
package jsonrpc

import (
	"encoding/json"
	"errors"
)

// Error codes JSON-RPC 2.0 reserves.
const (
	CodeParse          = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternal       = -32603
)

// CancelMethod is the notification that abandons a request, as the language
// server protocol spells it: params {"id": <request id>}.
const CancelMethod = "$/cancelRequest"

// Frame is the union wire shape. A frame is a request/notification when Method
// is set, and a response when Result or Error is set. ID is absent for
// notifications and present for requests and their responses.
type Frame struct {
	JSONRPC string          `json:"jsonrpc,omitempty"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// isResponse reports whether the frame carries a response payload for a prior
// request (it has an id and either a result or an error, and no method).
func (f Frame) isResponse() bool {
	return f.Method == "" && len(f.ID) > 0 && (len(f.Result) > 0 || f.Error != nil)
}

// isRequest reports whether the frame is a peer's request (method + id).
func (f Frame) isRequest() bool { return f.Method != "" && len(f.ID) > 0 }

// isNotification reports whether the frame is a peer's notification (method,
// no id).
func (f Frame) isNotification() bool { return f.Method != "" && len(f.ID) == 0 }

// RPCError is the JSON-RPC error object. Data carries what a caller needs
// beyond the message, such as a machine-readable reason.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *RPCError) Error() string { return e.Message }

// AsRPCError reports whether err is the peer's refusal, setting refused to it.
func AsRPCError(err error, refused **RPCError) bool { return errors.As(err, refused) }

// MethodNotFound is the answer to a method the peer does not serve.
func MethodNotFound(method string) *RPCError {
	return &RPCError{Code: CodeMethodNotFound, Message: "method not found: " + method}
}

// InvalidParams is the answer to params the method cannot read.
func InvalidParams(err error) *RPCError {
	return &RPCError{Code: CodeInvalidParams, Message: err.Error()}
}

// Handlers receives peer-initiated traffic. Either field may be nil, in which
// case that traffic is ignored (a request with no handler is answered with a
// method-not-found error so the peer is not left waiting).
type Handlers struct {
	// OnNotification is invoked for every id-less message from the peer.
	OnNotification func(method string, params json.RawMessage)
	// OnRequest is invoked for every id-bearing request from the peer (e.g. an
	// approval prompt). The returned value is marshalled as the result; a
	// non-nil *RPCError is sent as the error instead. It runs on its own goroutine
	// (one per request), so it may block — awaiting a human approval, say — without
	// stalling the read loop or other concurrent requests.
	OnRequest func(req ServerRequest) (any, *RPCError)
}

// ServerRequest is one id-bearing request from the peer. ID is the peer's own
// request identity, stable for the life of the connection.
type ServerRequest struct {
	ID     json.RawMessage
	Method string
	Params json.RawMessage
}

type cancelParams struct {
	ID json.RawMessage `json:"id"`
}
