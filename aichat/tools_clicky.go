package aichat

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	captools "github.com/flanksource/captain/pkg/ai/tools"
	capchat "github.com/flanksource/captain/pkg/aichat"
	"github.com/flanksource/captain/pkg/api"
	"github.com/flanksource/clicky/entity"
	"github.com/flanksource/clicky/formatters"
	clickymcp "github.com/flanksource/clicky/mcp"
	"github.com/flanksource/clicky/rpc"
	"github.com/spf13/cobra"
)

type CobraToolFilter func(captools.ToolInfo) bool

type CobraToolProviderOptions struct {
	Root   *cobra.Command
	Filter CobraToolFilter
	// Policy and Strategies are the caller's permission model, carried to captain
	// rather than applied here. This is the seam where a command tree is handed
	// over, and so the place its authority layering is stated: Strategies derive
	// an answer for the tools no rule mentions (nil takes captain's default of
	// HTTP method, then safety hints), and Policy is the ordered rule list —
	// preset first, user last — that overrides them.
	Policy     api.PermissionPolicy
	Strategies []api.PermissionStrategy
	// WorkingDirFlag adds this property to every tool and routes its value to
	// the call's context (entity.WorkingDirFromContext) instead of the command's
	// flag variable; see rpc.ExecutorConfig.WorkingDirFlag.
	WorkingDirFlag string
	// WorkingDirRoot is the trusted absolute root required for WorkingDirFlag.
	WorkingDirRoot string
}

// CobraToolProvider projects Clicky RPC operations into Captain's provider-
// neutral tool contract. Provider execution and transport remain in Captain.
type CobraToolProvider struct {
	service    *rpc.RPCService
	executor   *rpc.CommandExecutor
	filter     CobraToolFilter
	policy     api.PermissionPolicy
	strategies []api.PermissionStrategy
	workingDir string
}

// ToolPolicy and Strategies are the permission model this provider was built
// with, for the caller to pass into captools.ResolveOptions alongside the tool
// set. They are returned rather than applied because resolution belongs to
// captain, which sees every tool source at once.
func (p *CobraToolProvider) ToolPolicy() api.PermissionPolicy { return p.policy }

func (p *CobraToolProvider) Strategies() []api.PermissionStrategy { return p.strategies }

func NewCobraToolProvider(options CobraToolProviderOptions) (*CobraToolProvider, error) {
	if options.Root == nil {
		return nil, fmt.Errorf("cobra tool provider root command is required")
	}
	config := rpc.DefaultConfig()
	service, err := rpc.NewConverter(config).ConvertCommandTree(options.Root)
	if err != nil {
		return nil, fmt.Errorf("convert command tree: %w", err)
	}
	return &CobraToolProvider{
		service: service,
		executor: rpc.NewCommandExecutor(service, &rpc.ExecutorConfig{
			Enabled: true, SkipPreRun: true, PathPrefix: config.PathPrefix,
			WorkingDirFlag: options.WorkingDirFlag, WorkingDirRoot: options.WorkingDirRoot,
		}),
		filter:     options.Filter,
		policy:     options.Policy,
		strategies: options.Strategies,
		workingDir: options.WorkingDirFlag,
	}, nil
}

// ToolSet builds the executable tool set. Its context is not just a cancellation
// handle: it is the last point at which the caller's request-scoped values are in
// hand, so each handler captures them (see scopedContext).
func (p *CobraToolProvider) ToolSet(ctx context.Context) (capchat.ToolSet, error) {
	if p == nil || p.service == nil || p.executor == nil {
		return capchat.ToolSet{}, fmt.Errorf("cobra tool provider is not initialized")
	}
	if ctx == nil {
		return capchat.ToolSet{}, fmt.Errorf("cobra tool provider requires a context to scope its tools")
	}
	set := capchat.ToolSet{}
	seen := map[string]bool{}
	for i := range p.service.Operations {
		op := &p.service.Operations[i]
		if !toolableOperation(op) {
			continue
		}
		name := toolName(op.Name)
		if name == "" {
			return capchat.ToolSet{}, fmt.Errorf("operation %q has no provider-safe tool name", op.Name)
		}
		if seen[name] {
			return capchat.ToolSet{}, fmt.Errorf("operations resolve to duplicate tool name %q", name)
		}
		seen[name] = true
		info, err := toolInfo(name, op)
		if err != nil {
			return capchat.ToolSet{}, err
		}
		if p.filter != nil && !p.filter(info) {
			continue
		}
		schema := jsonSchema(rpc.ToolInputSchema(op))
		if idOnlyBulkAction(op) {
			properties := schema["properties"].(map[string]any)
			delete(properties, op.Clicky.IDParam)
			delete(properties, "args")
			properties["ids"] = map[string]any{
				"type": "array", "items": map[string]any{"type": "string"},
				"minItems": 1, "description": "One or more entity IDs to act on",
			}
			schema["required"] = appendRequired(op.Schema.Required, "ids", op.Clicky.IDParam)
		} else if op.Clicky != nil && op.Clicky.Scope == "entity" && op.Clicky.IDParam != "" {
			schema["required"] = appendRequired(op.Schema.Required, op.Clicky.IDParam, "")
		}
		if err := p.addWorkingDirProperty(op, schema); err != nil {
			return capchat.ToolSet{}, err
		}
		definition := api.ToolDefinition{
			Name: name, Description: op.Description, InputSchema: schema,
			Group: info.Group, Parent: info.Parent, Icon: info.Icon,
			DefaultPermission: info.DefaultPermission, Strict: info.Strict,
			ReadOnlyHint: info.ReadOnlyHint, DestructiveHint: info.DestructiveHint,
			IdempotentHint: info.IdempotentHint, Annotations: info.Annotations,
			Operation: info.Operation,
			Handler:   p.handlerFor(op, ctx),
		}
		outputSchema, err := rpc.ResponseSchema(*op)
		if err != nil {
			return capchat.ToolSet{}, fmt.Errorf("operation %q response schema: %w", op.Name, err)
		}
		if rpc.IsListOperation(op) {
			outputSchema = map[string]any{"type": "string", "description": "Markdown list preview, up to 25 full rows, with paging information"}
		}
		set.Definitions = append(set.Definitions, definition)
		set.Catalog = append(set.Catalog, catalogEntry(definition, outputSchema))
	}
	return set, nil
}

func (p *CobraToolProvider) addWorkingDirProperty(op *rpc.RPCOperation, schema map[string]any) error {
	if p.workingDir == "" {
		return nil
	}
	properties := schema["properties"].(map[string]any)
	if _, declared := properties[p.workingDir]; declared {
		return fmt.Errorf("operation %q declares its own %q flag, which collides with the per-call working directory", op.Name, p.workingDir)
	}
	properties[p.workingDir] = map[string]any{
		"type": "string", "description": "Absolute directory within the configured working directory root",
	}
	return nil
}

func toolInfo(name string, op *rpc.RPCOperation) (captools.ToolInfo, error) {
	info := captools.ToolInfo{Name: name}
	if op == nil {
		return info, nil
	}
	hints := clickymcp.EffectiveToolHints(op)
	permission, err := declaredToolPermission(op, hints)
	if err != nil {
		return captools.ToolInfo{}, err
	}
	info.Group = hints.Group
	info.Parent = hints.Parent
	info.Icon = hints.Icon
	info.DefaultPermission = permission
	info.Strict = hints.Strict
	info.ReadOnlyHint = hints.ReadOnlyHint
	info.DestructiveHint = hints.DestructiveHint
	info.IdempotentHint = hints.IdempotentHint
	// The operation travels whole. Flattening its entity, verb, scope, method and
	// path into strings here is what obliged captain to parse them back, and left
	// the key names to be kept in step by hand at both ends.
	info.Operation = op
	return info, nil
}

// declaredToolPermission returns the authority an operation's author registered,
// and nothing else. An operation that registered none returns empty, which is
// how it reaches captain's strategies: derived authority is captain's to decide,
// from the method and hints this bridge hands over. Deciding it here is what made
// a consumer's `auto` rule unable to hand a tool back to its own hints, because
// the slot it would defer to had already been filled.
func declaredToolPermission(op *rpc.RPCOperation, hints entity.MCPToolHints) (api.ToolPolicy, error) {
	if hints.DefaultPermission == "" {
		return "", nil
	}
	// Captain owns the mapping, including how the legacy `on` spelling resolves
	// in this encoding. A private copy of that rule here is how the two spellings
	// came to disagree in the first place.
	policy, ok := api.ParseToolPolicy(string(hints.DefaultPermission), api.ParseToolPolicyOptions{
		LegacyOn: api.ToolPolicyAllow,
	})
	if !ok {
		return "", fmt.Errorf("operation %q has invalid default tool permission %q", op.Name, hints.DefaultPermission)
	}
	return policy, nil
}

// catalogEntry builds the frontend-facing DTO. outputSchema is applied raw
// rather than through captools.ObjectSchema: an operation returning an array
// publishes a top-level array, which coercing to an object would corrupt. A nil
// schema leaves the field unset so it drops out of the payload entirely.
func catalogEntry(definition api.ToolDefinition, outputSchema map[string]any) captools.ToolCatalogEntry {
	entry := captools.CustomCatalogEntry(captools.ToolDefinition{
		Name: definition.Name, Description: definition.Description,
		InputSchema: definition.InputSchema, Group: definition.Group,
		Parent: definition.Parent, Icon: definition.Icon,
		DefaultPermission: definition.DefaultPermission, Strict: definition.Strict,
		ReadOnlyHint: definition.ReadOnlyHint, DestructiveHint: definition.DestructiveHint,
		IdempotentHint: definition.IdempotentHint, Annotations: definition.Annotations,
		Operation: definition.Operation,
	}, definition.Name, definition.InputSchema)
	entry.Source = "clicky"
	if outputSchema != nil {
		entry.OutputSchema = outputSchema
	}
	return entry
}

// scopedContext takes its lifetime from the active call and its values from the
// context that built the tool set. Agent backends invoke tools over a loopback
// MCP server rooted at context.Background(), so without this the handler sees
// none of the caller's request-scoped values (auth identity, tenant, session).
type scopedContext struct {
	context.Context
	values context.Context
}

func (c scopedContext) Value(key any) any {
	if v := c.Context.Value(key); v != nil {
		return v
	}
	return c.values.Value(key)
}

func (p *CobraToolProvider) handlerFor(op *rpc.RPCOperation, scope context.Context) api.ToolHandler {
	positional := positionalParams(op)
	// Detached from the scope's cancellation: an agent turn outlives the HTTP
	// request that built the tool set, so its values must survive that request
	// ending without its deadline cutting the tool call short.
	values := context.WithoutCancel(scope)
	return func(ctx context.Context, input map[string]any) (any, error) {
		var request *rpc.ExecutionRequest
		var err error
		if idOnlyBulkAction(op) {
			ids, err := requiredBulkIDs(op, input, p.workingDir)
			if err != nil {
				return nil, err
			}
			if request, err = toExecutionRequest(op, input, nil); err != nil {
				return nil, err
			}
			delete(request.Flags, "ids")
			request.Args = ids
		} else {
			if op.Clicky != nil && op.Clicky.Scope == "entity" && op.Clicky.IDParam != "" {
				id, ok := input[op.Clicky.IDParam].(string)
				if !ok || strings.TrimSpace(id) == "" {
					return nil, fmt.Errorf("operation %s requires %s", op.Name, op.Clicky.IDParam)
				}
			}
			if request, err = toExecutionRequest(op, input, positional); err != nil {
				return nil, err
			}
		}
		request.Context = entity.ContextWithOperationSurface(scopedContext{Context: ctx, values: values}, "mcp")
		if rpc.IsListOperation(op) {
			request.Flags["format"] = "llm"
		}
		data, response, err := p.executor.ExecuteCommand(op, request)
		if err != nil {
			return nil, fmt.Errorf("execute %s: %w%s", op.Name, err, findings(data, response))
		}
		if response != nil && !response.Success {
			return nil, fmt.Errorf("operation %s failed (exit %d): %s", op.Name, response.ExitCode, response.Error)
		}
		if rpc.IsListOperation(op) {
			if op.PagedFunc != nil {
				return data, nil
			}
			return formatters.NewFormatManager().FormatWithOptions(formatters.FormatOptions{Format: "llm"}, data)
		}
		return data, nil
	}
}

func idOnlyBulkAction(op *rpc.RPCOperation) bool {
	return op != nil && op.Clicky != nil && op.Clicky.Verb == "action" &&
		op.Clicky.Scope == "collection" && op.Clicky.IDParam != "" && !op.Clicky.SupportsFilterMode
}

func appendRequired(current []string, name, removed string) []string {
	required := make([]string, 0, len(current)+1)
	for _, item := range current {
		if item != removed && item != name {
			required = append(required, item)
		}
	}
	return append(required, name)
}

func requiredBulkIDs(op *rpc.RPCOperation, input map[string]any, workingDirFlag string) ([]string, error) {
	for key := range input {
		if key == "ids" || (workingDirFlag != "" && key == workingDirFlag) {
			continue
		}
		if key == op.Clicky.IDParam || key == "args" {
			return nil, fmt.Errorf("operation %s requires ids, not %s", op.Name, key)
		}
		if _, ok := op.Schema.Properties[key]; !ok {
			return nil, fmt.Errorf("operation %s does not accept %s", op.Name, key)
		}
	}
	var values []string
	switch ids := input["ids"].(type) {
	case []string:
		values = ids
	case []any:
		for _, id := range ids {
			value, ok := id.(string)
			if !ok {
				return nil, fmt.Errorf("operation %s requires string ids", op.Name)
			}
			values = append(values, value)
		}
	default:
		return nil, fmt.Errorf("operation %s requires one or more ids", op.Name)
	}
	if len(values) == 0 {
		return nil, fmt.Errorf("operation %s requires one or more ids", op.Name)
	}
	cleaned := make([]string, len(values))
	for i, id := range values {
		cleaned[i] = strings.TrimSpace(id)
		if cleaned[i] == "" {
			return nil, fmt.Errorf("operation %s has blank ids[%d]", op.Name, i)
		}
	}
	return cleaned, nil
}

// maxFindingsBytes caps what a failure appends to its message. A validator's
// diagnostics are a few hundred bytes; a listing that fails after producing a
// page of rows is not a finding and must not become the error.
const maxFindingsBytes = 8 << 10

// findings renders what the command produced alongside its error, as a suffix
// for the error message. A failed tool call reaches the model as a single
// string, so a command that fails *by* reporting findings — a validator, a
// linter, a check — loses all of them unless they travel in that string.
//
// The executor echoes its own ExecutionResponse in the data slot when the
// command returned nothing of its own; that is bookkeeping, and appending it
// would bury the message in a JSON envelope.
func findings(data any, response *rpc.ExecutionResponse) string {
	if data == nil || (response != nil && data == any(response)) {
		return ""
	}
	body, err := json.Marshal(data)
	if err != nil || len(body) == 0 || string(body) == "null" {
		return ""
	}
	if len(body) > maxFindingsBytes {
		return fmt.Sprintf(": %s… (%d bytes truncated)", body[:maxFindingsBytes], len(body)-maxFindingsBytes)
	}
	return ": " + string(body)
}

func toolableOperation(op *rpc.RPCOperation) bool {
	// A served-only command is hidden from the CLI only; like the MCP registry,
	// offer it as a tool. Any other hidden command stays out.
	if op == nil || op.Command == nil || !op.Command.Runnable() || (op.Command.Hidden() && !op.Command.ServedOnly()) {
		return false
	}
	for _, candidate := range operationCommandNames(op) {
		fields := strings.Fields(strings.ToLower(strings.ReplaceAll(candidate, "/", " ")))
		if len(fields) > 0 && (fields[0] == "completion" || fields[0] == "help") {
			return false
		}
	}
	return true
}

func operationCommandNames(op *rpc.RPCOperation) []string {
	names := []string{op.Name}
	if op.Clicky != nil {
		names = append(names, op.Clicky.Command)
	}
	if op.Command != nil {
		names = append(names, op.Command.Path(), op.Command.Name())
	}
	return names
}

func toolName(raw string) string {
	var name strings.Builder
	for _, char := range raw {
		switch {
		case char >= 'a' && char <= 'z', char >= 'A' && char <= 'Z',
			char >= '0' && char <= '9', char == '_', char == '-':
			name.WriteRune(char)
		default:
			name.WriteByte('_')
		}
	}
	value := name.String()
	if value == "" {
		return ""
	}
	if first := value[0]; first != '_' && (first < 'a' || first > 'z') && (first < 'A' || first > 'Z') {
		value = "_" + value
	}
	if len(value) > 64 {
		value = value[:64]
	}
	return value
}

func positionalParams(op *rpc.RPCOperation) []string {
	var names []string
	for _, parameter := range op.Parameters {
		// The generic "args" array is expanded by toExecutionRequest itself.
		if parameter.In == "path" || (parameter.Positional && parameter.Name != "args") {
			names = append(names, parameter.Name)
		}
	}
	return names
}

func toExecutionRequest(op *rpc.RPCOperation, input map[string]any, positional []string) (*rpc.ExecutionRequest, error) {
	request := &rpc.ExecutionRequest{Flags: map[string]string{}}
	positionalSet := make(map[string]bool, len(positional))
	for _, name := range positional {
		positionalSet[name] = true
		if value, ok := input[name]; ok {
			request.Args = append(request.Args, stringify(value))
		}
	}
	// A command whose Use string names no positional parameter is projected with
	// the converter's generic "args" array instead, and for such a tool that is
	// the model's only argument slot. It has to land in Args: as a flag the
	// command runs with no positional arguments and reports its own required
	// argument as missing. The HTTP body path and the MCP server already split
	// it out this way; this is the third caller.
	if !positionalSet["args"] {
		request.Args = append(request.Args, stringifyArgs(input["args"])...)
	}
	positionalSet["args"] = true
	keys := make([]string, 0, len(input))
	for key := range input {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if positionalSet[key] {
			continue
		}
		text, err := rpc.FlagValue(op, key, input[key])
		if err != nil {
			return nil, fmt.Errorf("argument %q: %w", key, err)
		}
		request.Flags[key] = text
	}
	return request, nil
}

// stringifyArgs renders the generic "args" slot as positional arguments. A
// model sends the array the schema declares, but routinely sends a bare scalar
// when there is one argument, so both are accepted.
func stringifyArgs(value any) []string {
	switch typed := value.(type) {
	case nil:
		return nil
	case []any:
		args := make([]string, 0, len(typed))
		for _, item := range typed {
			args = append(args, stringify(item))
		}
		return args
	case []string:
		return append([]string(nil), typed...)
	default:
		if text := stringify(value); text != "" {
			return []string{text}
		}
		return nil
	}
}

func stringify(value any) string {
	if value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return text
	}
	return fmt.Sprintf("%v", value)
}

// jsonSchema projects command properties into a tool schema, preserving opaque
// JSON values and array element types supplied by the converter.
func jsonSchema(schema rpc.Schema) map[string]any {
	properties := map[string]any{}
	for name, property := range schema.Properties {
		entry := map[string]any{}
		// An empty type is a flag that takes any JSON value (json.RawMessage);
		// "type": "" is not a JSON Schema type and fails metaschema validation.
		if property.Type != "" {
			entry["type"] = property.Type
		}
		if property.Items != nil && property.Items.Type != "" {
			entry["items"] = map[string]any{"type": property.Items.Type}
		}
		if property.Description != "" {
			entry["description"] = property.Description
		}
		if len(property.Enum) > 0 {
			entry["enum"] = append([]string(nil), property.Enum...)
		}
		if property.Default != nil {
			entry["default"] = property.Default
		}
		properties[name] = entry
	}
	result := map[string]any{"type": "object", "properties": properties}
	if len(schema.Required) > 0 {
		result["required"] = append([]string(nil), schema.Required...)
	}
	return result
}
