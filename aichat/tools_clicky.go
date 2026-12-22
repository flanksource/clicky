package aichat

import (
	"context"
	"fmt"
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
	// Scripts lets the model send a CEL Script with a read-only tool call, to
	// total, filter or reshape the full result instead of paging through it, and
	// adds the celscript_help and celscript_eval tools. Pass
	// celscript.New(celscript.Options{}); scripts are off when it is nil.
	Scripts rpc.ToolScriptEngine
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
	scripts    rpc.ToolScriptEngine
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
	config.Tools = true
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
		scripts:    options.Scripts,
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
	for _, op := range p.toolOperations() {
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
		scriptable, err := p.takesScript(op)
		if err != nil {
			return capchat.ToolSet{}, err
		}
		inputSchema := rpc.ToolInputSchema(op)
		if scriptable {
			if err := rpc.AddScriptProperty(op, inputSchema.Properties); err != nil {
				return capchat.ToolSet{}, err
			}
		}
		schema := jsonSchema(inputSchema)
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
		if scriptable {
			outputSchema = rpc.ScriptOutputSchema(outputSchema)
		}
		set.Definitions = append(set.Definitions, definition)
		set.Catalog = append(set.Catalog, catalogEntry(definition, outputSchema))
	}
	return set, nil
}

// toolOperations are the commands offered as tools, then the script engine's own tools.
func (p *CobraToolProvider) toolOperations() []*rpc.RPCOperation {
	var operations []*rpc.RPCOperation
	for i := range p.service.Operations {
		if op := &p.service.Operations[i]; toolableOperation(op) {
			operations = append(operations, op)
		}
	}
	if p.scripts != nil {
		for _, op := range p.scripts.Operations() {
			operations = append(operations, &op)
		}
	}
	return operations
}

func (p *CobraToolProvider) takesScript(op *rpc.RPCOperation) (bool, error) {
	if p.scripts == nil {
		return false, nil
	}
	return rpc.Scriptable(op, clickymcp.EffectiveToolHints(op))
}

func (p *CobraToolProvider) addWorkingDirProperty(op *rpc.RPCOperation, schema map[string]any) error {
	if p.workingDir == "" || op.Command == nil || !rpc.TakesWorkingDir(op) {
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
	// Detached from the scope's cancellation: an agent turn outlives the HTTP
	// request that built the tool set, so its values must survive that request
	// ending without its deadline cutting the tool call short.
	values := context.WithoutCancel(scope)
	return func(ctx context.Context, input map[string]any) (any, error) {
		scriptable, err := p.takesScript(op)
		if err != nil {
			return nil, err
		}
		script := ""
		if scriptable {
			if script, input, err = rpc.TakeScript(input); err != nil {
				return nil, err
			}
		}
		var request *rpc.ExecutionRequest
		if idOnlyBulkAction(op) {
			ids, err := requiredBulkIDs(op, input, p.workingDir)
			if err != nil {
				return nil, err
			}
			if request, err = rpc.ToolExecutionRequest(op, input); err != nil {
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
			if request, err = rpc.ToolExecutionRequest(op, input); err != nil {
				return nil, err
			}
		}
		request.Context = entity.ContextWithOperationSurface(scopedContext{Context: ctx, values: values}, "mcp")
		if script != "" {
			result, err := p.executor.ExecuteToolScript(op, request, rpc.ToolScript{Engine: p.scripts, Source: script})
			if err != nil {
				return nil, err // not a nil *ToolScriptResult in a non-nil any
			}
			return result, nil
		}
		if rpc.IsListOperation(op) {
			request.Flags["format"] = "llm"
		}
		data, response, err := p.executor.ExecuteCommand(op, request)
		if err != nil {
			return nil, fmt.Errorf("execute %s: %w%s", op.Name, err, rpc.FailureDetail(data, response))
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
