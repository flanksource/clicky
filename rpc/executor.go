package rpc

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
	"syscall"

	"github.com/flanksource/clicky/entity"
)

// CommandExecutor handles dynamic execution of Cobra commands via HTTP requests
type CommandExecutor struct {
	service    *RPCService              // Pre-converted command tree
	operations map[string]*RPCOperation // path+method -> operation lookup
	config     *ExecutorConfig          // Execution configuration
}

// ExecutionRequest represents parameters for command execution
type ExecutionRequest struct {
	Args  []string          `json:"args,omitempty"`  // Positional arguments
	Flags map[string]string `json:"flags,omitempty"` // Flag values

	// Context carries the request's context.Context to a ContextDataFunc. On the
	// HTTP path it is r.Context(); on the CLI path it is cmd.Context(). It is
	// never serialized — it is transport state, not part of the wire contract.
	Context context.Context `json:"-"`

	// uploadDir holds the files a multipart request uploaded; Cleanup removes it.
	uploadDir string
	uploads   int
}

// ctx returns the request context, falling back to context.Background() when
// the request was built without one (older callers, tests).
func (r *ExecutionRequest) ctx() context.Context {
	if r != nil && r.Context != nil {
		return r.Context
	}
	return context.Background()
}

// ExecutionResponse represents the result of command execution
type ExecutionResponse struct {
	Success  bool              `json:"success"`
	Message  string            `json:"message,omitempty"`
	Output   string            `json:"output,omitempty"` // Combined stdout+stderr for backward compatibility
	Stdout   string            `json:"stdout,omitempty"` // Standard output only
	Stderr   string            `json:"stderr,omitempty"` // Standard error only
	ExitCode int               `json:"exit_code"`        // Command exit code (0 = success)
	Error    string            `json:"error,omitempty"`  // Error description
	Input    *ExecutionRequest `json:"input,omitempty"`  // Processed input parameters (included on errors for debugging)
	CLI      string            `json:"cli,omitempty"`    // Equivalent CLI command to reproduce this execution

	// DataIsStructured is true when the operation returned data via a DataFunc
	// (entity list/get) rather than captured stdout. The HTTP layer uses it to
	// serialize the data payload directly for structured wire formats instead of
	// substituting this (output-less) envelope. Not serialized — it's transport
	// metadata, not part of the response contract.
	DataIsStructured bool `json:"-"`
}

// NewCommandExecutor creates a new command executor
func NewCommandExecutor(service *RPCService, config *ExecutorConfig) *CommandExecutor {
	if config == nil {
		config = &ExecutorConfig{
			Enabled:    false,
			SkipPreRun: true,
			PathPrefix: "/api/v1",
		}
	}

	// Build operation lookup map
	operations := make(map[string]*RPCOperation)
	for i := range service.Operations {
		op := &service.Operations[i]
		// Create lookup key: method:path
		key := strings.ToUpper(op.Method) + ":" + op.Path
		operations[key] = op
	}

	return &CommandExecutor{
		service:    service,
		operations: operations,
		config:     config,
	}
}

// FindOperation finds an RPC operation by HTTP method and path.
// Supports templated paths like /api/v1/policy/{id} matched against
// concrete paths like /api/v1/policy/12345.
func (e *CommandExecutor) FindOperation(method, path string) *RPCOperation {
	return e.findOperationForMethod(method, path)
}

func (e *CommandExecutor) findOperationForMethod(method, path string) *RPCOperation {
	key := strings.ToUpper(method) + ":" + path
	if op := e.operations[key]; op != nil {
		return op
	}

	for _, op := range e.operations {
		if !strings.EqualFold(op.Method, method) {
			continue
		}
		if matchTemplatePath(op.Path, path) {
			return op
		}
	}

	return nil
}

func (e *CommandExecutor) FindLookupOperation(method, path string) *RPCOperation {
	if strings.EqualFold(method, http.MethodHead) {
		if op := e.findLookupOperationForMethod(http.MethodGet, path); op != nil {
			return op
		}
	}

	for _, candidateMethod := range []string{
		http.MethodGet,
		http.MethodPost,
		http.MethodPut,
		http.MethodDelete,
		http.MethodPatch,
	} {
		if op := e.findLookupOperationForMethod(candidateMethod, path); op != nil {
			return op
		}
	}

	return nil
}

func (e *CommandExecutor) findLookupOperationForMethod(method, path string) *RPCOperation {
	preferredMethods := []string{
		method,
	}

	for _, preferredMethod := range preferredMethods {
		for i := range e.service.Operations {
			op := &e.service.Operations[i]
			if !hasLookup(op) || !strings.EqualFold(op.Method, preferredMethod) {
				continue
			}
			if matchTemplatePath(op.Path, path) {
				return op
			}
		}
	}

	return nil
}

// matchTemplatePath checks if a concrete path matches a templated path pattern.
// e.g., "/api/v1/policy/{id}" matches "/api/v1/policy/12345"
// e.g., "/api/v1/policy/{id}/recalculate" matches "/api/v1/policy/12345/recalculate"
// The ServeMux special forms are honored in the final segment: "{name...}"
// captures one or more remaining segments and "{$}" matches only the exact
// path ending in "/".
func matchTemplatePath(template, concrete string) bool {
	tParts := strings.Split(strings.Trim(template, "/"), "/")
	cParts := strings.Split(strings.Trim(concrete, "/"), "/")
	last := len(tParts) - 1
	switch {
	case strings.HasPrefix(tParts[last], "{") && strings.HasSuffix(tParts[last], "...}"):
		return len(cParts) >= len(tParts) && templateSegmentsMatch(tParts[:last], cParts[:last])
	case tParts[last] == "{$}":
		return strings.HasSuffix(concrete, "/") && templateSegmentsMatch(tParts[:last], cParts)
	}
	return templateSegmentsMatch(tParts, cParts)
}

func templateSegmentsMatch(tParts, cParts []string) bool {
	if len(tParts) != len(cParts) {
		return false
	}
	for i, t := range tParts {
		if strings.HasPrefix(t, "{") && strings.HasSuffix(t, "}") {
			continue // template segment matches anything
		}
		if t != cParts[i] {
			return false
		}
	}
	return true
}

// extractPathParams extracts parameter values from a concrete path using the template.
// e.g., template="/api/v1/policy/{id}", path="/api/v1/policy/12345" → {"id": "12345"}
// A final "{name...}" captures the joined remaining segments; "{$}" binds nothing.
func extractPathParams(template, path string) (map[string]string, error) {
	result := make(map[string]string)
	tParts := strings.Split(strings.Trim(template, "/"), "/")
	pParts := strings.Split(strings.Trim(path, "/"), "/")
	for i, t := range tParts {
		if i >= len(pParts) {
			break
		}
		if !strings.HasPrefix(t, "{") || !strings.HasSuffix(t, "}") {
			continue
		}
		name := t[1 : len(t)-1]
		if name == "$" {
			continue
		}
		if base, multi := strings.CutSuffix(name, "..."); multi {
			if i == len(tParts)-1 {
				value, err := url.PathUnescape(strings.Join(pParts[i:], "/"))
				if err != nil {
					return nil, fmt.Errorf("decode path parameter %s: %w", base, err)
				}
				result[base] = value
			}
			break
		}
		value, err := url.PathUnescape(pParts[i])
		if err != nil {
			return nil, fmt.Errorf("decode path parameter %s: %w", name, err)
		}
		result[name] = value
	}
	return result, nil
}

// ExtractRequestFromHTTP extracts execution parameters from HTTP request. When
// only a required parameter is missing it returns the extracted request together
// with the error; any other failure returns a nil request.
func (e *CommandExecutor) ExtractRequestFromHTTP(r *http.Request, op *RPCOperation) (*ExecutionRequest, error) {
	// Buffer the body once so the raw (nested) JSON stays available to
	// context-based entity handlers via RequestFromContext, even though the
	// flag-flattening below also reads it. The internal decode reads from
	// bodyBytes; r.Body is reset to a fresh reader for the handler. A multipart
	// upload is streamed to disk instead, under the upload size cap.
	bodyMethod := r.Method == http.MethodPost || r.Method == http.MethodPut
	multipartBody := bodyMethod && isMultipartRequest(r)
	var bodyBytes []byte
	if r.Body != nil && !multipartBody {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, fmt.Errorf("read request body: %w", err)
		}
		_ = r.Body.Close()
		bodyBytes = b
		r.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	}

	req := &ExecutionRequest{
		Flags:   make(map[string]string),
		Context: ContextWithRequest(entity.ContextWithOperationSurface(r.Context(), "http"), r),
	}

	// Extract path parameters from URL using the template.
	// Path param values may be comma-delimited for bulk operations.
	pathParams, err := extractPathParams(op.Path, r.URL.EscapedPath())
	if err != nil {
		return nil, err
	}
	for _, param := range op.Parameters {
		if param.In == "path" {
			if value, ok := pathParams[param.Name]; ok {
				// Split comma-delimited IDs into separate args
				for _, id := range strings.Split(value, ",") {
					req.Args = append(req.Args, strings.TrimSpace(id))
				}
				req.Flags[param.Name] = value
			}
		}
	}

	// Extract the body for POST/PUT requests FIRST (so query params can override).
	// Parse the media type so a charset/boundary param (e.g. "application/json;
	// charset=utf-8") still matches.
	if multipartBody {
		if err := e.readMultipart(r, op, req); err != nil {
			return nil, errors.Join(err, req.Cleanup())
		}
	} else if bodyMethod {
		mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mediaType == "application/json" && len(bodyBytes) > 0 {
			if err := readJSONBody(op, req, bodyBytes); err != nil {
				return nil, err
			}
		}
	}

	// Extract query parameters LAST (so they take precedence over JSON body).
	// The positional argument — "args" or the name Use gives it — replaces the
	// body's args; its value may be comma-separated.
	query := r.URL.Query()
	for name := range query {
		if !IsPositionalArgument(op, name) {
			continue
		}
		req.Args = []string{}
		for _, value := range query[name] {
			if value == "" {
				continue
			}
			for _, arg := range strings.Split(value, ",") {
				req.Args = append(req.Args, strings.TrimSpace(arg))
			}
		}
	}

	// Then handle all other query parameters defined in the operation
	for _, param := range op.Parameters {
		if param.In == "query" && !IsPositionalArgument(op, param.Name) && query.Has(param.Name) {
			value, err := queryFlagValue(param, query[param.Name])
			if err != nil {
				return nil, err
			}
			req.Flags[param.Name] = value // Override body value, even if empty
		}
	}

	// A missing required parameter still returns the extracted request, so the
	// error response can echo the input the caller actually sent.
	return req, missingRequiredParameter(req, op)
}

// readJSONBody applies a flat JSON body: each field is a flag, or the
// positional args, or the nested "flags" object older clients send.
func readJSONBody(op *RPCOperation, req *ExecutionRequest, bodyBytes []byte) error {
	var bodyData map[string]interface{}
	if err := json.Unmarshal(bodyBytes, &bodyData); err != nil {
		return fmt.Errorf("failed to parse JSON body: %w", err)
	}
	positionalKey := ""
	for key, value := range bodyData {
		switch {
		case IsPositionalArgument(op, key):
			// Two keys both carrying the positional would merge in random map order.
			if positionalKey != "" {
				return fmt.Errorf("request body sets positional arguments twice: %q and %q", positionalKey, key)
			}
			positionalKey = key
			req.Args = append(req.Args, operationArgs(value)...)
		case key == "flags":
			if flagsMap, ok := value.(map[string]interface{}); ok {
				for flagName, flagValue := range flagsMap {
					text, err := FlagValue(op, flagName, flagValue)
					if err != nil {
						return fmt.Errorf("flag %s: %w", flagName, err)
					}
					req.Flags[flagName] = text
				}
			}
		default:
			text, err := FlagValue(op, key, value)
			if err != nil {
				return fmt.Errorf("flag %s: %w", key, err)
			}
			req.Flags[key] = text
		}
	}
	return nil
}

// queryFlagValue reads a query parameter the way the CLI reads a repeated flag.
// An array parameter keeps every value, joined into one CSV record that the
// slice flag (pflag's stringSlice, MultiFilter, the request binder) splits back
// apart, so ?kind=a&kind=b is --kind a --kind b and a single ?kind=a,b splits as
// it always has. A scalar given twice has no CLI meaning and is refused rather
// than silently resolved to one of its values.
func queryFlagValue(param RPCParameter, values []string) (string, error) {
	if len(values) > 1 && param.Type != "array" {
		return "", entity.NewStatusErrorf(http.StatusBadRequest, "invalid_parameters",
			"query parameter %s takes a single value but was given %d: %q", param.Name, len(values), values)
	}
	return strings.Join(values, ","), nil
}

// IsPositionalArgument reports whether a request field carries the operation's
// positional args: the generic "args", or a non-path parameter marked Positional.
// Path parameters reach Args through the URL template instead.
func IsPositionalArgument(op *RPCOperation, name string) bool {
	if name == "args" {
		return true
	}
	for _, param := range op.Parameters {
		if param.Name == name {
			return param.Positional && param.In != "path"
		}
	}
	return false
}

func missingRequiredParameter(req *ExecutionRequest, op *RPCOperation) error {
	for _, param := range op.Parameters {
		if !param.Required {
			continue
		}
		if param.Positional || param.Name == "args" {
			if len(req.Args) == 0 {
				return fmt.Errorf("required parameter %s is missing", param.Name)
			}
			continue
		}
		if _, exists := req.Flags[param.Name]; !exists {
			return fmt.Errorf("required parameter %s is missing", param.Name)
		}
	}
	return nil
}

// ValidateParameters validates request parameters against operation schema
func (e *CommandExecutor) ValidateParameters(req *ExecutionRequest, op *RPCOperation) error {
	if err := missingRequiredParameter(req, op); err != nil {
		return err
	}
	for _, param := range op.Parameters {
		// Type validation for flags
		if value, exists := req.Flags[param.Name]; exists {
			if err := e.validateParameterType(value, param.Type); err != nil {
				return fmt.Errorf("invalid type for parameter %s: %w", param.Name, err)
			}
		}
	}

	return nil
}

// validateParameterType validates a parameter value against its expected type
func (e *CommandExecutor) validateParameterType(value, paramType string) error {
	switch paramType {
	case "boolean":
		if _, err := strconv.ParseBool(value); err != nil {
			return fmt.Errorf("expected boolean, got %s", value)
		}
	case "integer":
		if _, err := strconv.Atoi(value); err != nil {
			return fmt.Errorf("expected integer, got %s", value)
		}
	case "number":
		if _, err := strconv.ParseFloat(value, 64); err != nil {
			return fmt.Errorf("expected number, got %s", value)
		}
	case "string":
		// Strings are always valid
	case "array":
		// For arrays, we expect JSON array format or comma-separated values
		// This is a simple validation - could be enhanced
		// Single value arrays are acceptable (no validation needed for simple cases)
	default:
		// Unknown types are treated as strings
	}

	return nil
}

// FlagValue encodes a request value for the operation's flag name. A JSON-backed
// flag (json-object, json-array, json-value) parses its value as JSON, so a
// structured value is sent as JSON rather than as the CSV record a repeatable
// flag expects; a string is taken to be JSON text already.
func FlagValue(op *RPCOperation, name string, value any) (string, error) {
	property, ok := Property{}, false
	if op != nil {
		property, ok = op.Schema.Properties[name]
	}
	if ok && isJSONProperty(property) {
		return jsonFlagText(value)
	}
	return convertValueToString(value), nil
}

// isJSONProperty mirrors flagParameter's projection of the json-* flag types.
func isJSONProperty(property Property) bool {
	switch property.Type {
	case "object", "":
		return true
	case "array":
		return property.Items != nil && property.Items.Type == ""
	}
	return false
}

func jsonFlagText(value any) (string, error) {
	if text, ok := value.(string); ok {
		return text, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("encode JSON flag value: %w", err)
	}
	return string(encoded), nil
}

// convertValueToString converts interface{} values to strings for flag usage
func convertValueToString(value interface{}) string {
	switch v := value.(type) {
	case string:
		return v
	case bool:
		if v {
			return "true"
		}
		return "false"
	case float64:
		// JSON numbers are decoded as float64
		if v == float64(int64(v)) {
			// If it's a whole number, format as integer
			return fmt.Sprintf("%.0f", v)
		}
		return fmt.Sprintf("%g", v)
	case nil:
		return "null"
	case []interface{}:
		return csvRecord(v)
	case []string:
		return csvRecord(v)
	case map[string]interface{}:
		return jsonRecord(v)
	default:
		return fmt.Sprintf("%v", v)
	}
}

// jsonRecord encodes a nested object as JSON. For the same reason as csvRecord:
// without it a body's {"a":1} reaches the handler as Go's bracket form `map[a:1]`,
// which is not valid JSON and cannot be decoded back into anything. A flag value
// is a string, so JSON is the only lossless encoding available here.
func jsonRecord(value map[string]interface{}) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%v", value)
	}
	return string(encoded)
}

// csvRecord encodes a JSON array the way the CLI encodes a repeatable flag, so
// a slice-typed flag decodes identically over HTTP and on the command line.
// Without this a JSON body's ["a=1","b=2"] reaches the handler as Go's bracket
// form `[a=1 b=2]` — one unparseable string instead of two values.
func csvRecord[T any](values []T) string {
	if len(values) == 0 {
		return ""
	}
	items := make([]string, len(values))
	for i, value := range values {
		items[i] = convertValueToString(value)
	}
	var encoded strings.Builder
	writer := csv.NewWriter(&encoded)
	if err := writer.Write(items); err != nil {
		return fmt.Sprintf("%v", values)
	}
	writer.Flush()
	return strings.TrimSuffix(encoded.String(), "\n")
}

// extractExitCode extracts the exit code from a command execution error
func extractExitCode(err error) int {
	if err == nil {
		return 0
	}

	// Try to extract exit code from exec.ExitError
	if exitError, ok := err.(*exec.ExitError); ok {
		if status, ok := exitError.Sys().(syscall.WaitStatus); ok {
			return status.ExitStatus()
		}
	}

	// For cobra command errors, we don't have a direct exit code
	// Return 1 as a generic error code
	return 1
}

// buildCLICommand constructs the equivalent CLI command string from the operation and request
func buildCLICommand(op *RPCOperation, req *ExecutionRequest) string {
	if op == nil || op.Command == nil {
		return ""
	}

	// Start with the base command name (usually "clicky")
	baseCmd := "clicky"

	// Get the command path (e.g., "pretty", "user create")
	cmdPath := op.Command.Path()

	// Build the command parts
	parts := []string{baseCmd}

	// Add command path if it's not the root command
	if cmdPath != "" && cmdPath != "clicky" {
		parts = append(parts, cmdPath)
	}

	// Add positional arguments
	if req != nil && len(req.Args) > 0 {
		for _, arg := range req.Args {
			parts = append(parts, shellescape(arg))
		}
	}

	// Add flags
	if req != nil && len(req.Flags) > 0 {
		for flagName, flagValue := range req.Flags {
			// Check if this is a boolean flag by looking at the command's flag definition
			if op.Command.IsBoolFlag(flagName) {
				// For boolean flags
				if flagValue == "true" {
					parts = append(parts, "--"+flagName)
				}
				// Skip false boolean flags (default behavior) - don't add anything
				continue
			}

			// For non-boolean flags
			if flagValue == "" {
				// For non-boolean empty flags, include them with empty value
				parts = append(parts, "--"+flagName+"=")
			} else {
				// For flags with values, use --flag=value format
				parts = append(parts, "--"+flagName+"="+shellescape(flagValue))
			}
		}
	}

	return strings.Join(parts, " ")
}

// shellescape escapes a string for safe use in shell commands
func shellescape(s string) string {
	// If string is empty, return empty quotes
	if s == "" {
		return `""`
	}

	// If string contains no special characters, return as-is
	if !strings.ContainsAny(s, " \t\n\r\"'\\$`|&;()<>") {
		return s
	}

	// Otherwise, escape with double quotes and escape internal quotes and backslashes
	escaped := strings.ReplaceAll(s, "\\", "\\\\")      // Escape backslashes first
	escaped = strings.ReplaceAll(escaped, "\"", "\\\"") // Escape double quotes
	return `"` + escaped + `"`
}
