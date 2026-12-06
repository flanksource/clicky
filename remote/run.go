package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/flanksource/clicky/api"
	"github.com/flanksource/clicky/entity"
	"github.com/flanksource/clicky/rpc"
)

// ErrUnauthorized is returned when the server rejects the request's
// credentials; the target's LoginHint says how to recover.
var ErrUnauthorized = errors.New("not authenticated")

// Error is a failed remote execution.
type Error struct {
	Target     string
	Operation  string
	StatusCode int
	ExitCode   int
	Code       string
	Message    string
	Hint       string
}

func (e *Error) Error() string {
	msg := fmt.Sprintf("%s on %s failed (HTTP %d)", e.Operation, e.Target, e.StatusCode)
	if e.Code != "" {
		msg += " " + e.Code
	}
	if e.Message != "" {
		msg += ": " + e.Message
	}
	if e.Hint != "" {
		msg += " (" + e.Hint + ")"
	}
	return msg
}

// Unwrap lets callers test a 401 with errors.Is(err, ErrUnauthorized).
func (e *Error) Unwrap() error {
	if e.StatusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	return nil
}

// CallOptions tunes one remote execution.
type CallOptions struct {
	// NoWait returns an entity.TaskHandle for a background run the server
	// started instead of following the run to its result.
	NoWait bool
}

// Run executes cmd with its parsed args on target and renders the result.
func Run(ctx context.Context, target *Target, cmd *cobra.Command, args []string, opts CallOptions) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if entity.PreflightOutput != nil {
		if err := entity.PreflightOutput(); err != nil {
			return err
		}
	}
	result, err := Call(ctx, target, cmd, args, opts)
	if err != nil {
		return err
	}
	if output, ok := result.(*rpc.ExecutionResponse); ok {
		_, _ = io.WriteString(cmd.ErrOrStderr(), output.Stderr)
		_, err := io.WriteString(cmd.OutOrStdout(), output.Stdout)
		return err
	}
	return entity.RenderResult(ctx, result)
}

// Call executes cmd with its parsed args on target and returns the decoded
// result: a value of the command's declared response type, or the execution
// envelope (with captured stdout) for a command that declares none. When the
// server answers with entity.TaskIDHeader the command started a background
// run: Call follows it (see Follow) and returns the run's result, or, with
// opts.NoWait, returns its entity.TaskHandle at once.
func Call(ctx context.Context, target *Target, cmd *cobra.Command, args []string, opts CallOptions) (any, error) {
	config := rpc.DefaultConfig()
	config.PathPrefix = strings.TrimRight(target.pathPrefix(), "/")
	op, err := rpc.NewConverter(config).ConvertCommand(cmd)
	if err != nil {
		return nil, err
	}
	if op.StreamFunc != nil {
		return nil, fmt.Errorf("%s streams its result over server-sent events, which remote execution does not support yet", op.Name)
	}
	encoded, err := rpc.EncodeRequest(op, cmd, args)
	if err != nil {
		return nil, err
	}
	req, err := encoded.HTTPRequest(ctx, target.BaseURL)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if err := target.authorize(ctx, req); err != nil {
		return nil, err
	}

	resp, err := target.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s on %s: %w", op.Name, target.Name, err)
	}
	defer resp.Body.Close() //nolint:errcheck
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("%s on %s: read response: %w", op.Name, target.Name, err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, responseError(target, op, resp, body)
	}
	if runID := resp.Header.Get(entity.TaskIDHeader); runID != "" {
		if opts.NoWait {
			return entity.TaskHandle{TaskID: runID}, nil
		}
		return Follow(ctx, target, runID)
	}
	if op.ContextDataFunc == nil && op.DataFunc == nil {
		var envelope rpc.ExecutionResponse
		if err := json.Unmarshal(body, &envelope); err != nil {
			return nil, fmt.Errorf("%s on %s: decode execution response: %w", op.Name, target.Name, err)
		}
		return &envelope, nil
	}
	return decodeResult(op, body)
}

// decodeResult decodes the JSON the executor marshalled from the command's
// typed result back into that type, so local formatting sees what a local run
// would have produced.
func decodeResult(op *rpc.RPCOperation, body []byte) (any, error) {
	resultType := op.ResponseType
	if resultType == nil || (resultType.Kind() == reflect.Interface && resultType.NumMethod() > 0) {
		resultType = reflect.TypeOf((*any)(nil)).Elem()
	}
	// A list whose value implements api.Paged is written as {data, page} even
	// when its metadata declares a plain slice, so the wire shape decides.
	if rowType := listRowType(op, resultType); rowType != nil &&
		(op.ResponsePaged || bytes.HasPrefix(bytes.TrimSpace(body), []byte("{"))) {
		return decodePaged(op, rowType, body)
	}
	if op.ResponseArray {
		resultType = reflect.SliceOf(resultType)
	}
	value := reflect.New(resultType)
	if err := json.Unmarshal(body, value.Interface()); err != nil {
		return nil, fmt.Errorf("%s: decode response as %s: %w", op.Name, resultType, err)
	}
	return entityRows(op, value.Elem().Interface()), nil
}

// listRowType is the row type of a list operation — the declared element of an
// array or paged response, or of a declared slice type — and nil otherwise.
func listRowType(op *rpc.RPCOperation, resultType reflect.Type) reflect.Type {
	switch {
	case op.ResponseArray || op.ResponsePaged:
		return resultType
	case resultType.Kind() == reflect.Slice:
		return resultType.Elem()
	}
	return nil
}

// entityRows restores the _id an entity list adds to each row, which decoding
// into the row type drops, so remote output matches a local run's.
func entityRows(op *rpc.RPCOperation, rows any) any {
	if op.Clicky == nil || op.Clicky.Entity == "" || op.Clicky.Verb != "list" {
		return rows
	}
	if wrapped, ok := entity.WithEntityIDs(rows); ok {
		return wrapped
	}
	return rows
}

// pagedResult stands in for entity.PagedResult[T], whose type argument is only
// known at run time: it carries the decoded []T and the page facts through the
// same api.Paged interface the formatters read.
type pagedResult struct {
	Data any          `json:"data"`
	Page api.PageInfo `json:"page"`
}

func (p pagedResult) PageMetadata() api.PageInfo { return p.Page }
func (p pagedResult) PageRows() any              { return p.Data }

func decodePaged(op *rpc.RPCOperation, rowType reflect.Type, body []byte) (any, error) {
	var envelope struct {
		Data json.RawMessage `json:"data"`
		Page api.PageInfo    `json:"page"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("%s: decode paged response: %w", op.Name, err)
	}
	rows := reflect.New(reflect.SliceOf(rowType))
	if err := json.Unmarshal(envelope.Data, rows.Interface()); err != nil {
		return nil, fmt.Errorf("%s: decode paged rows as []%s: %w", op.Name, rowType, err)
	}
	return pagedResult{Data: entityRows(op, rows.Elem().Interface()), Page: envelope.Page}, nil
}

func responseError(target *Target, op *rpc.RPCOperation, resp *http.Response, body []byte) error {
	remoteErr := &Error{Target: target.Name, Operation: op.Name, StatusCode: resp.StatusCode, ExitCode: 1}
	if code, err := strconv.Atoi(resp.Header.Get("X-Exit-Code")); err == nil && code != 0 {
		remoteErr.ExitCode = code
	}
	var envelope struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Error   string `json:"error"`
		Hint    string `json:"hint"`
	}
	if json.Unmarshal(body, &envelope) == nil {
		remoteErr.Code, remoteErr.Hint = envelope.Code, envelope.Hint
		remoteErr.Message = envelope.Error
		if remoteErr.Message == "" {
			remoteErr.Message = envelope.Message
		}
	}
	if remoteErr.Message == "" {
		remoteErr.Message = strings.TrimSpace(resp.Header.Get("X-Error"))
	}
	if remoteErr.Message == "" {
		remoteErr.Message = strings.TrimSpace(string(body))
	}
	if resp.StatusCode == http.StatusUnauthorized && target.LoginHint != "" {
		remoteErr.Hint = "run: " + target.LoginHint
	}
	return remoteErr
}
