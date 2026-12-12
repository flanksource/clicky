package rpc

import (
	"fmt"
	"maps"
	"slices"
)

// ToolInputSchema is the input schema an operation publishes as a tool (MCP,
// chat) or form: its body schema plus every query-only positional — an
// optional entity id — as an optional property. A tool call is one flat
// argument object with no query string, so without it `pr status [id]` could
// not be given its id.
func ToolInputSchema(op *RPCOperation) Schema {
	schema := Schema{Type: op.Schema.Type, Properties: maps.Clone(op.Schema.Properties), Required: slices.Clone(op.Schema.Required)}
	if schema.Properties == nil {
		schema.Properties = map[string]Property{}
	}
	for _, param := range op.Parameters {
		if _, declared := schema.Properties[param.Name]; declared || !param.Positional || param.In != "query" {
			continue
		}
		schema.Properties[param.Name] = positionalProperty(param)
		if param.Required {
			schema.Required = append(schema.Required, param.Name)
		}
	}
	return schema
}

// ToolExecutionRequest maps one tool call's flat argument object onto the
// command as the CLI reads it. Positional parameters — a named positional, an
// entity <id> — become args in operation order, followed by the generic "args"
// slot. Every other input is a flag, including an id HTTP carries in the path
// that the command declares as a flag (`resource scan --id`). op may be nil.
func ToolExecutionRequest(op *RPCOperation, input map[string]any) (*ExecutionRequest, error) {
	request := &ExecutionRequest{Flags: map[string]string{}}
	positional := map[string]bool{"args": true}
	if op != nil {
		for _, param := range op.Parameters {
			if param.Positional && param.Name != "args" {
				positional[param.Name] = true
				request.Args = append(request.Args, toolArgs(input[param.Name])...)
			}
		}
	}
	request.Args = append(request.Args, toolArgs(input["args"])...)
	for _, key := range slices.Sorted(maps.Keys(input)) {
		if positional[key] {
			continue
		}
		text, err := FlagValue(op, key, input[key])
		if err != nil {
			return nil, fmt.Errorf("argument %q: %w", key, err)
		}
		request.Flags[key] = text
	}
	return request, nil
}

// toolArgs renders one positional input as args. A model sends the array the
// schema declares, but routinely sends a bare scalar for a single argument, so
// both are accepted; an absent or empty scalar is no argument.
func toolArgs(value any) []string {
	switch typed := value.(type) {
	case nil:
		return nil
	case string:
		if typed == "" {
			return nil
		}
		return []string{typed}
	case []string:
		return slices.Clone(typed)
	case []any:
		args := make([]string, 0, len(typed))
		for _, item := range typed {
			args = append(args, fmt.Sprint(item))
		}
		return args
	default:
		return []string{fmt.Sprint(value)}
	}
}
