package mcp

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/flanksource/clicky/entity"
	"github.com/flanksource/clicky/rpc"
	"github.com/spf13/cobra"
)

// ToolRegistry manages the mapping between cobra commands and MCP tools
type ToolRegistry struct {
	config       *Config
	tools        map[string]*ToolDefinition
	rpcConverter *rpc.Converter
}

// ToolDefinition represents an MCP tool definition
type ToolDefinition struct {
	Name         string                   `json:"name"`
	Title        string                   `json:"title"`
	Description  string                   `json:"description"`
	InputSchema  Schema                   `json:"inputSchema"`
	OutputSchema *Schema                  `json:"outputSchema,omitempty"`
	Annotations  *ToolAnnotations         `json:"annotations,omitempty"`
	Meta         map[string]any           `json:"_meta,omitempty"`
	Command      entity.ExecutableCommand `json:"-"` // Internal reference
	Operation    *rpc.RPCOperation        `json:"-"`

	// takesScript is set when InputSchema offers rpc.ScriptParam.
	takesScript bool
}

// ToolAnnotations are the well-known MCP tool annotations.
type ToolAnnotations struct {
	Title           string `json:"title,omitempty"`
	ReadOnlyHint    *bool  `json:"readOnlyHint,omitempty"`
	DestructiveHint *bool  `json:"destructiveHint,omitempty"`
	IdempotentHint  *bool  `json:"idempotentHint,omitempty"`
	OpenWorldHint   *bool  `json:"openWorldHint,omitempty"`
}

// Schema represents a JSON schema for tool input/output
type Schema struct {
	Type       string              `json:"type"`
	Properties map[string]Property `json:"properties"`
	Required   []string            `json:"required"`
}

// Property represents a JSON schema property. An empty Type is a property that
// takes any JSON value; it is omitted because "type": "" is not a JSON Schema type.
type Property = rpc.Property

// NewMcpTool creates an MCP ToolDefinition from a generic RPC operation
func NewMcpTool(rpcOp *rpc.RPCOperation) *ToolDefinition {
	toolSchema := rpc.ToolInputSchema(rpcOp)
	inputSchema := Schema{Type: toolSchema.Type, Properties: toolSchema.Properties, Required: toolSchema.Required}

	// Get application name for title
	appName := "app"
	if rpcOp.Command != nil {
		appName = rpcOp.Command.RootName()
	}

	return &ToolDefinition{
		Name:        rpcOp.Name,
		Title:       fmt.Sprintf("%s %s", appName, rpcOp.Name),
		Description: rpcOp.Description,
		InputSchema: inputSchema,
		Annotations: toolAnnotations(rpcOp),
		Meta:        clickyToolMeta(rpcOp),
		Command:     rpcOp.Command,
		Operation:   rpcOp,
	}
}

const clickyToolMetaKey = "com.flanksource.clicky/tool"

func toolAnnotations(rpcOp *rpc.RPCOperation) *ToolAnnotations {
	hints := EffectiveToolHints(rpcOp)
	annotations := &ToolAnnotations{
		Title:           hints.Title,
		ReadOnlyHint:    hints.ReadOnlyHint,
		DestructiveHint: hints.DestructiveHint,
		IdempotentHint:  hints.IdempotentHint,
		OpenWorldHint:   hints.OpenWorldHint,
	}

	if annotations.Title == "" &&
		annotations.ReadOnlyHint == nil &&
		annotations.DestructiveHint == nil &&
		annotations.IdempotentHint == nil &&
		annotations.OpenWorldHint == nil {
		return nil
	}
	return annotations
}

func inferredToolSemantics(rpcOp *rpc.RPCOperation) (readOnly *bool, destructive *bool, idempotent *bool) {
	if rpcOp == nil {
		return nil, nil, nil
	}
	method := strings.ToUpper(rpcOp.Method)
	verb := ""
	if rpcOp.Clicky != nil {
		verb = strings.ToLower(rpcOp.Clicky.Verb)
	}

	switch {
	case method == "GET" || method == "HEAD" || verb == "list" || verb == "get":
		return boolPtr(true), boolPtr(false), boolPtr(true)
	case method == "DELETE" || verb == "delete":
		return boolPtr(false), boolPtr(true), boolPtr(true)
	case method == "PUT" || verb == "update":
		return boolPtr(false), boolPtr(true), boolPtr(true)
	case method == "PATCH":
		return boolPtr(false), boolPtr(true), boolPtr(false)
	case method == "POST" || verb == "create":
		return boolPtr(false), boolPtr(false), boolPtr(false)
	case verb == "action":
		return boolPtr(false), boolPtr(true), nil
	default:
		return nil, nil, nil
	}
}

func clickyToolMeta(rpcOp *rpc.RPCOperation) map[string]any {
	hints := EffectiveToolHints(rpcOp)
	meta := map[string]any{}
	if hints.Icon != "" {
		meta["icon"] = hints.Icon
	}
	if hints.Group != "" {
		meta["group"] = hints.Group
	}
	if hints.Parent != "" {
		meta["parent"] = hints.Parent
	}
	if hints.DefaultPermission != "" {
		meta["defaultPermission"] = string(hints.DefaultPermission)
	}
	if hints.Strict != nil {
		meta["strict"] = *hints.Strict
	}
	if len(meta) == 0 {
		return nil
	}
	return map[string]any{clickyToolMetaKey: meta}
}

// EffectiveToolHints returns the explicit MCP/Clicky hints for an operation,
// filling in missing safety semantics from its HTTP method and Clicky verb.
// Keeping this inference shared ensures MCP exposure and in-process AI chat rank
// tools from the same read-only/destructive/idempotent signals.
func EffectiveToolHints(rpcOp *rpc.RPCOperation) entity.MCPToolHints {
	if rpcOp == nil {
		return entity.MCPToolHints{}
	}
	hints := rpcOp.ToolHints
	if rpcOp.Clicky != nil {
		clickyHints := rpcOp.Clicky.ToolHints
		if hints.Title == "" {
			hints.Title = clickyHints.Title
		}
		if hints.ReadOnlyHint == nil {
			hints.ReadOnlyHint = clickyHints.ReadOnlyHint
		}
		if hints.DestructiveHint == nil {
			hints.DestructiveHint = clickyHints.DestructiveHint
		}
		if hints.IdempotentHint == nil {
			hints.IdempotentHint = clickyHints.IdempotentHint
		}
		if hints.OpenWorldHint == nil {
			hints.OpenWorldHint = clickyHints.OpenWorldHint
		}
		if hints.Icon == "" {
			hints.Icon = clickyHints.Icon
		}
		if hints.Group == "" {
			hints.Group = clickyHints.Group
		}
		if hints.Parent == "" {
			hints.Parent = clickyHints.Parent
		}
		if hints.DefaultPermission == "" {
			hints.DefaultPermission = clickyHints.DefaultPermission
		}
		if hints.Strict == nil {
			hints.Strict = clickyHints.Strict
		}
		if hints.CELScript == nil {
			hints.CELScript = clickyHints.CELScript
		}
		if hints.Group == "" {
			hints.Group = rpcOp.Clicky.Group
		}
	}
	if hints.Group == "" {
		hints.Group = rpcOp.Group
	}
	readOnly, destructive, idempotent := inferredToolSemantics(rpcOp)
	if hints.ReadOnlyHint == nil {
		hints.ReadOnlyHint = readOnly
	}
	if hints.DestructiveHint == nil {
		hints.DestructiveHint = destructive
	}
	if hints.IdempotentHint == nil {
		hints.IdempotentHint = idempotent
	}
	return hints
}

func boolPtr(v bool) *bool {
	return &v
}

// NewMcpToolWithConfig creates an MCP ToolDefinition from a generic RPC operation with config overrides
func (r *ToolRegistry) NewMcpToolWithConfig(rpcOp *rpc.RPCOperation) *ToolDefinition {
	tool := NewMcpTool(rpcOp)

	// Apply config-specific overrides
	if override, exists := r.config.Tools.Descriptions[rpcOp.Name]; exists {
		tool.Description = override
	}

	applyIgnoredParams(tool, r.config.Tools.IgnoredParams)

	return tool
}

// applyIgnoredParams strips matched parameter names from tool.InputSchema's
// Properties and Required, in place. Names in rules may carry a leading
// "--" (CLI form) or be bare; both are normalised to bare keys, matching
// how the RPC converter populates Schema.Properties.
func applyIgnoredParams(tool *ToolDefinition, rules []IgnoredParamRule) {
	if len(rules) == 0 || tool == nil {
		return
	}
	ignored := map[string]bool{}
	for _, rule := range rules {
		matched, err := path.Match(rule.ToolGlob, tool.Name)
		if err != nil || !matched {
			continue
		}
		for _, p := range rule.Params {
			ignored[strings.TrimPrefix(p, "--")] = true
		}
	}
	if len(ignored) == 0 {
		return
	}
	for name := range ignored {
		delete(tool.InputSchema.Properties, name)
	}
	if len(tool.InputSchema.Required) > 0 {
		filtered := tool.InputSchema.Required[:0]
		for _, r := range tool.InputSchema.Required {
			if !ignored[r] {
				filtered = append(filtered, r)
			}
		}
		tool.InputSchema.Required = filtered
	}
}

// NewToolRegistry creates a new tool registry
func NewToolRegistry(config *Config) *ToolRegistry {
	// Create RPC converter with default config
	rpcConfig := rpc.DefaultConfig()

	return &ToolRegistry{
		config:       config,
		tools:        make(map[string]*ToolDefinition),
		rpcConverter: rpc.NewConverter(rpcConfig),
	}
}

// RegisterCommand registers a cobra command as an MCP tool
func (r *ToolRegistry) RegisterCommand(cmd *cobra.Command) error {
	// Check if command should be exposed (MCP-specific filtering)
	if !r.shouldExposeCommand(cmd) {
		return nil
	}

	// Convert to RPC operation first
	rpcOp, err := r.rpcConverter.ConvertCommand(cmd)
	if err != nil {
		return fmt.Errorf("failed to convert command to RPC operation: %w", err)
	}

	return r.registerOperation(rpcOp)
}

func (r *ToolRegistry) registerOperation(rpcOp *rpc.RPCOperation) error {
	// Create MCP tool from RPC operation with config overrides
	tool := r.NewMcpToolWithConfig(rpcOp)
	if err := r.offerScript(tool); err != nil {
		return err
	}

	if existing, taken := r.tools[tool.Name]; taken {
		return fmt.Errorf("duplicate MCP tool name %q: command %s collides with command %s",
			tool.Name, describeToolCommand(existing.Operation), describeToolCommand(rpcOp))
	}
	r.tools[tool.Name] = tool
	return nil
}

// offerScript adds the script argument to a tool that can take one. A host
// withholds it from a tool as it does any parameter, with IgnoredParams.
func (r *ToolRegistry) offerScript(tool *ToolDefinition) error {
	if r.config.Tools.Scripts == nil {
		return nil
	}
	scriptable, err := rpc.Scriptable(tool.Operation, EffectiveToolHints(tool.Operation))
	if err != nil || !scriptable {
		return err
	}
	if err := rpc.AddScriptProperty(tool.Operation, tool.InputSchema.Properties); err != nil {
		return err
	}
	applyIgnoredParams(tool, r.config.Tools.IgnoredParams)
	_, tool.takesScript = tool.InputSchema.Properties[rpc.ScriptParam]
	return nil
}

// registerScriptTools registers the script engine's own tools, unless excluded by name.
func (r *ToolRegistry) registerScriptTools() error {
	if r.config.Tools.Scripts == nil {
		return nil
	}
	for _, op := range r.config.Tools.Scripts.Operations() {
		if r.excluded(op.Name) {
			continue
		}
		if err := r.registerOperation(&op); err != nil {
			return err
		}
	}
	return nil
}

// describeToolCommand names the command behind an operation for a collision
// error; two colliding commands can share a path, so the summary tells them apart.
func describeToolCommand(op *rpc.RPCOperation) string {
	path := op.Name
	if op.Command != nil {
		path = op.Command.Path()
	}
	if op.Description == "" {
		return fmt.Sprintf("%q", path)
	}
	return fmt.Sprintf("%q (%s)", path, op.Description)
}

// RegisterCommandTree recursively registers a command and its subcommands, and
// the script tools when scripts are enabled.
func (r *ToolRegistry) RegisterCommandTree(cmd *cobra.Command) error {
	if err := r.registerCommands(cmd); err != nil {
		return err
	}
	return r.registerScriptTools()
}

func (r *ToolRegistry) registerCommands(cmd *cobra.Command) error {
	// Register the command itself
	if err := r.RegisterCommand(cmd); err != nil {
		return err
	}

	// Register subcommands
	for _, subCmd := range cmd.Commands() {
		if err := r.registerCommands(subCmd); err != nil {
			return err
		}
	}

	return nil
}

// GetTools returns all registered tools
func (r *ToolRegistry) GetTools() map[string]*ToolDefinition {
	return r.tools
}

// GetTool returns a specific tool by name
func (r *ToolRegistry) GetTool(name string) (*ToolDefinition, bool) {
	tool, exists := r.tools[name]
	return tool, exists
}

var autoExcluded = map[string]bool{
	"help":       true,
	"completion": true,
	"version":    true,
	"mcp":        true,
}

// shouldExposeCommand determines if a command should be exposed as an MCP tool
func (r *ToolRegistry) shouldExposeCommand(cmd *cobra.Command) bool {
	cmdPath := getCommandPath(cmd)

	// Skip root command and commands without Run function
	if cmd.Parent() == nil || (cmd.Run == nil && cmd.RunE == nil) {
		return false
	}

	// Skip built-in commands
	topLevel := strings.SplitN(cmdPath, " ", 2)[0]
	if autoExcluded[topLevel] {
		return false
	}

	// Check blocked commands
	if r.excluded(cmdPath) {
		return false
	}

	// If auto-expose is enabled, expose all non-blocked commands
	if r.config.Tools.AutoExpose {
		return true
	}

	// Check allowed commands
	for _, allowed := range r.config.Tools.Include {
		if matched, _ := regexp.MatchString(allowed, cmdPath); matched {
			return true
		}
	}

	return false
}

func (r *ToolRegistry) excluded(name string) bool {
	for _, blocked := range r.config.Tools.Exclude {
		if matched, _ := regexp.MatchString(blocked, name); matched {
			return true
		}
	}
	return false
}

// getCommandPath returns the full command path (e.g., "status", "ai cache")
func getCommandPath(cmd *cobra.Command) string {
	if cmd.Parent() == nil {
		return cmd.Name()
	}

	parts := []string{}
	for c := cmd; c.Parent() != nil; c = c.Parent() {
		parts = append([]string{c.Name()}, parts...)
	}

	return strings.Join(parts, " ")
}

// ListToolsResponse represents the MCP tools/list response
type ListToolsResponse struct {
	Tools []ToolDefinition `json:"tools"`
}

// ToListResponse converts the registry to an MCP tools/list response
func (r *ToolRegistry) ToListResponse() *ListToolsResponse {
	tools := make([]ToolDefinition, 0, len(r.tools))
	for _, tool := range r.tools {
		// Create a copy without the internal Command field
		toolCopy := *tool
		toolCopy.Command = nil
		toolCopy.Operation = nil
		tools = append(tools, toolCopy)
	}

	return &ListToolsResponse{
		Tools: tools,
	}
}
