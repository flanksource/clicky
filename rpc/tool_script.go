package rpc

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/flanksource/clicky/entity"
)

// ScriptParam is the argument a scriptable tool takes its script in.
const ScriptParam = "celscript"

const (
	scriptRowsVariable   = "rows"
	scriptResultVariable = "result"
	// maxScriptFields bounds the row fields a tool description lists.
	maxScriptFields = 40
)

// ToolScriptEngine runs the scripts a model sends with a tool call. It is an
// interface so that rpc, and every host that leaves scripts off, does not
// compile the expression engine; package celscript implements it.
type ToolScriptEngine interface {
	// Check compiles script against the names of its variables without running it.
	Check(ctx context.Context, script string, variables ...string) error
	// Run evaluates script and returns its value as JSON. A ScriptRows variable
	// is read lazily, and Run closes it.
	Run(ctx context.Context, script string, variables map[string]any) (json.RawMessage, error)
	// Operations are the engine's own tools: language help and evaluation.
	Operations() []RPCOperation
}

// ScriptRows feeds a script one list row at a time.
type ScriptRows interface {
	Next() bool
	Row() any
	Err() error
	Close() error
}

// ToolScript is a script and the engine that runs it.
type ToolScript struct {
	Engine ToolScriptEngine
	Source string
}

// ToolScriptResult is what a scripted tool call returns in place of the tool's output.
type ToolScriptResult struct {
	Result json.RawMessage `json:"result"`
	// Notice says that the script did not see everything the tool matched.
	Notice string `json:"notice,omitempty"`
}

// Scriptable reports whether a tool takes a script: it returns structured data
// and is read-only, unless hints.CELScript overrides that. hints are the
// operation's effective hints. A command that only prints has no value to run
// a script over, so opting one in is an error.
func Scriptable(op *RPCOperation, hints entity.MCPToolHints) (bool, error) {
	structured := op.StreamFunc == nil && (op.PagedFunc != nil || op.ContextDataFunc != nil || op.DataFunc != nil)
	if hints.CELScript != nil {
		if *hints.CELScript && !structured {
			return false, fmt.Errorf("operation %q opts in to %s but returns no structured data", op.Name, ScriptParam)
		}
		return *hints.CELScript, nil
	}
	isTrue := func(hint *bool) bool { return hint != nil && *hint }
	return structured && isTrue(hints.ReadOnlyHint) && !isTrue(hints.DestructiveHint), nil
}

// AddScriptProperty adds the script argument to a tool's input properties.
func AddScriptProperty(op *RPCOperation, properties map[string]Property) error {
	if _, declared := properties[ScriptParam]; declared {
		return fmt.Errorf("operation %q declares its own %q flag, which collides with the tool script argument", op.Name, ScriptParam)
	}
	fields, err := scriptFields(op)
	if err != nil {
		return err
	}
	var description strings.Builder
	description.WriteString("Optional CEL Script run over this tool's structured result. Its value replaces the normal output, as {result, notice?}. ")
	if IsListOperation(op) {
		description.WriteString("`rows` iterates over every matching row on all pages, once; `limit` caps the rows read. Example: let n = 0; for r in rows { n += 1 }; return n. ")
	} else {
		description.WriteString("`result` is the value this tool returns. ")
	}
	if len(fields) > 0 {
		fmt.Fprintf(&description, "Fields: %s. ", strings.Join(fields, ", "))
	}
	description.WriteString("Read a field that can be absent with r.?field.orValue(default). See celscript_help.")
	properties[ScriptParam] = Property{Type: "string", Description: description.String()}
	return nil
}

// scriptFields lists the fields of a row or result with their JSON types.
func scriptFields(op *RPCOperation) ([]string, error) {
	schema, err := ResponseSchema(*op)
	if err != nil {
		return nil, fmt.Errorf("operation %q response schema: %w", op.Name, err)
	}
	child := func(schema map[string]any, key string) map[string]any {
		nested, _ := schema[key].(map[string]any)
		return nested
	}
	if IsListOperation(op) {
		if data := child(child(schema, "properties"), "data"); op.ResponsePaged && data != nil {
			schema = data
		}
		if items := child(schema, "items"); items != nil {
			schema = items
		}
	}
	var fields []string
	for name, property := range child(schema, "properties") {
		if typed, ok := property.(map[string]any); ok {
			if kind, ok := typed["type"].(string); ok {
				name += " " + kind
			}
		}
		fields = append(fields, name)
	}
	slices.Sort(fields)
	if len(fields) > maxScriptFields {
		fields = append(fields[:maxScriptFields], fmt.Sprintf("and %d more", len(fields)-maxScriptFields))
	}
	return fields, nil
}

// ScriptOutputSchema is the output schema of a scriptable tool whose output
// without a script is described by schema. An undescribed output stays undescribed.
func ScriptOutputSchema(schema map[string]any) map[string]any {
	if schema == nil {
		return nil
	}
	return map[string]any{"anyOf": []any{schema, map[string]any{
		"type": "object", "description": "Returned when " + ScriptParam + " is given",
		"properties": map[string]any{
			"result": map[string]any{"description": "The value the script returned"},
			"notice": map[string]any{"type": "string", "description": "Why the script did not see every row"},
		},
		"required": []string{"result"},
	}}}
}

// TakeScript splits the script from a tool call's arguments. A missing or blank
// script is no script. The caller's input is not modified.
func TakeScript(input map[string]any) (string, map[string]any, error) {
	value, sent := input[ScriptParam]
	if !sent {
		return "", input, nil
	}
	rest := make(map[string]any, len(input))
	for name, argument := range input {
		if name != ScriptParam {
			rest[name] = argument
		}
	}
	if value == nil {
		return "", rest, nil
	}
	script, ok := value.(string)
	if !ok {
		return "", nil, fmt.Errorf("argument %q must be a string, got %T", ScriptParam, value)
	}
	return strings.TrimSpace(script), rest, nil
}

// ExecuteToolScript runs an operation and then a script over its structured
// result. The script is compiled first, so a mistake in it never runs the command.
func (e *CommandExecutor) ExecuteToolScript(op *RPCOperation, req *ExecutionRequest, script ToolScript) (*ToolScriptResult, error) {
	if !e.config.Enabled {
		return nil, fmt.Errorf("command execution is disabled")
	}
	variable := scriptResultVariable
	if IsListOperation(op) {
		variable = scriptRowsVariable
	}
	if err := script.Engine.Check(req.ctx(), script.Source, variable); err != nil {
		return nil, fmt.Errorf("%s does not compile, so %s was not run: %w", ScriptParam, op.Name, err)
	}

	// Cancelled on return, so that a query behind an abandoned script stops.
	ctx, cancel := context.WithCancel(req.ctx())
	defer cancel()
	call := *req
	call.Context = ctx

	var value any
	notice := func() string { return "" }
	if IsListOperation(op) {
		rows, err := e.openScriptRows(op, &call)
		if err != nil {
			return nil, err
		}
		value, notice = rows, rows.notice
	} else {
		data, err := e.executeForScript(op, &call)
		if err != nil {
			return nil, err
		}
		value = data
	}

	result, err := script.Engine.Run(ctx, script.Source, map[string]any{variable: value})
	if err != nil {
		return nil, fmt.Errorf("%s failed over the result of %s: %w", ScriptParam, op.Name, err)
	}
	return &ToolScriptResult{Result: result, Notice: notice()}, nil
}

func (e *CommandExecutor) executeForScript(op *RPCOperation, req *ExecutionRequest) (any, error) {
	data, response, err := e.ExecuteCommand(op, req)
	if err != nil {
		return nil, fmt.Errorf("execute %s: %w%s", op.Name, err, FailureDetail(data, response))
	}
	if response != nil && !response.Success {
		return nil, fmt.Errorf("operation %s failed (exit %d): %s", op.Name, response.ExitCode, response.Error)
	}
	return data, nil
}

// maxFailureDetailBytes caps what a failure appends to its message. A
// validator's diagnostics are a few hundred bytes; a listing that fails after
// producing a page of rows is not a finding and must not become the error.
const maxFailureDetailBytes = 8 << 10

// FailureDetail renders what a command produced alongside its error, as a suffix
// for the error message. A failed tool call reaches the model as a single
// string, so a command that fails *by* reporting findings — a validator, a
// linter, a check — loses all of them unless they travel in that string.
//
// The executor echoes its own ExecutionResponse in the data slot when the
// command returned nothing of its own; that is bookkeeping, and appending it
// would bury the message in a JSON envelope.
func FailureDetail(data any, response *ExecutionResponse) string {
	if data == nil || (response != nil && data == any(response)) {
		return ""
	}
	body, err := json.Marshal(data)
	if err != nil || len(body) == 0 || string(body) == "null" {
		return ""
	}
	if len(body) > maxFailureDetailBytes {
		return fmt.Sprintf(": %s… (%d bytes truncated)", body[:maxFailureDetailBytes], len(body)-maxFailureDetailBytes)
	}
	return ": " + string(body)
}
