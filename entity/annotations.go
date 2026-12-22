package entity

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

const (
	annotationClickyEntityName         = "clicky/entity-name"
	annotationClickyEntityParent       = "clicky/entity-parent"
	annotationClickyEntityAliases      = "clicky/entity-aliases"
	annotationClickyEntityAdmin        = "clicky/entity-admin"
	annotationClickyEntityIcon         = "clicky/entity-icon"
	annotationClickyEntityPath         = "clicky/entity-path"
	annotationClickyEntityTitle        = "clicky/entity-title"
	annotationClickyOperationVerb      = "clicky/operation-verb"
	annotationClickyOperationMethod    = "clicky/operation-method"
	annotationClickyOperationPath      = "clicky/operation-path"
	annotationClickyOperationScope     = "clicky/operation-scope"
	annotationClickyOperationAction    = "clicky/operation-action-name"
	annotationClickyOperationIDParam   = "clicky/operation-id-param"
	annotationClickySupportsLookup     = "clicky/supports-lookup"
	annotationClickySupportsFilterMode = "clicky/supports-filter-mode"
	annotationClickyOptionalID         = "clicky/operation-optional-id"
	annotationClickyOperationSchedule  = "clicky/operation-schedule"
	annotationClickyToolGroup          = "clicky/tool-group"
	annotationClickyToolTitle          = "clicky/tool-title"
	annotationClickyToolIcon           = "clicky/tool-icon"
	annotationClickyToolParent         = "clicky/tool-parent"
	annotationClickyToolReadOnlyHint   = "clicky/tool-read-only-hint"
	annotationClickyToolDestructive    = "clicky/tool-destructive-hint"
	annotationClickyToolIdempotent     = "clicky/tool-idempotent-hint"
	annotationClickyToolOpenWorld      = "clicky/tool-open-world-hint"
	annotationClickyToolPermission     = "clicky/tool-default-permission"
	annotationClickyToolStrict         = "clicky/tool-strict"
	annotationClickyToolCELScript      = "clicky/tool-cel-script"
	annotationClickyLocalOnly          = "clicky/local-only"
	annotationClickyPlain              = "clicky/plain"
	annotationClickyServedOnly         = "clicky/served-only"
	annotationClickyPositionalArgs     = "clicky/positional-args"
)

// annotatePositionalArgs records whether a generated command's options declare
// a positional-args field. The cobra Args validator alone cannot answer that
// reliably (cobra.NoArgs is a func value), so the RPC converter reads this.
func annotatePositionalArgs(cmd *cobra.Command, accepts bool) {
	setCommandAnnotation(cmd, annotationClickyPositionalArgs, strconv.FormatBool(accepts))
}

// AcceptsPositionalArgs reports whether cmd takes positional arguments. A
// command with no Args validator, or one generated from options without a
// positional field, does not. Plain cobra commands with any validator are
// assumed to accept them.
func AcceptsPositionalArgs(cmd *cobra.Command) bool {
	if cmd == nil || cmd.Args == nil {
		return false
	}
	declared, ok := cmd.Annotations[annotationClickyPositionalArgs]
	if !ok {
		return true
	}
	accepts, err := strconv.ParseBool(declared)
	if err != nil {
		panic(fmt.Sprintf("command %q has invalid %s annotation %q: %v", cmd.CommandPath(), annotationClickyPositionalArgs, declared, err))
	}
	return accepts
}

// MarkLocalOnly keeps a command off the generated HTTP surface.
//
// Publishing a CLI as an API publishes every runnable command in the tree, which
// is wrong for the ones that administer the process rather than serve a
// resource: `serve` would start a nested server, and `migrate` would let an
// unauthenticated request alter the schema. Such commands stay in `--help` and
// on the CLI — they are simply not routes.
//
// It marks the whole subtree: marking a parent covers every subcommand under it.
func MarkLocalOnly(cmd *cobra.Command) {
	if cmd == nil {
		return
	}
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[annotationClickyLocalOnly] = "true"
}

// IsLocalOnly reports whether a command, or any command it is nested under, is
// marked local-only.
func IsLocalOnly(cmd *cobra.Command) bool {
	return hasInheritedAnnotation(cmd, annotationClickyLocalOnly)
}

// markPlain records that a command was mounted as a Plain sub command
// (SubCommandOptions.Plain). Unlike local-only it is not about safety: the
// command is not an HTTP route, but it is still a CLI command and a tool.
func markPlain(cmd *cobra.Command) {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[annotationClickyPlain] = "true"
}

// IsPlain reports whether a command, or any command it is nested under, was
// mounted as a Plain sub command: off HTTP and OpenAPI, still a CLI command and
// an MCP/chat tool.
func IsPlain(cmd *cobra.Command) bool {
	return hasInheritedAnnotation(cmd, annotationClickyPlain)
}

func hasInheritedAnnotation(cmd *cobra.Command, key string) bool {
	for c := cmd; c != nil; c = c.Parent() {
		if c.Annotations != nil && parseAnnotationBool(c.Annotations[key]) {
			return true
		}
	}
	return false
}

const (
	AnnotationClickyToolGroup             = annotationClickyToolGroup
	AnnotationClickyToolTitle             = annotationClickyToolTitle
	AnnotationClickyToolIcon              = annotationClickyToolIcon
	AnnotationClickyToolParent            = annotationClickyToolParent
	AnnotationClickyToolReadOnlyHint      = annotationClickyToolReadOnlyHint
	AnnotationClickyToolDestructiveHint   = annotationClickyToolDestructive
	AnnotationClickyToolIdempotentHint    = annotationClickyToolIdempotent
	AnnotationClickyToolOpenWorldHint     = annotationClickyToolOpenWorld
	AnnotationClickyToolDefaultPermission = annotationClickyToolPermission
	AnnotationClickyToolStrict            = annotationClickyToolStrict
	AnnotationClickyToolCELScript         = annotationClickyToolCELScript
)

// CommandOpenAPIMeta is the clicky-specific metadata attached to generated
// Cobra commands so the RPC/OpenAPI layer can expose entity semantics without
// guessing from paths or operationIds.
type CommandOpenAPIMeta struct {
	Entity  string
	Parent  string
	Aliases []string
	Admin   bool
	// Icon is an opaque UI icon name (e.g. "database"); clicky never interprets
	// it — it is emitted verbatim on the surface for the frontend to resolve.
	Icon string
	// Path is the entity's hierarchy position within Parent, PathSeparator-joined.
	Path string
	// Title overrides the auto-generated surface title when non-empty.
	Title  string
	Verb   string
	Method string
	// RoutePath overrides the REST path the naming algorithm would derive for
	// this operation. An absolute path is used verbatim; anything else is taken
	// as relative to the configured prefix. Empty keeps the derived path.
	//
	// It exists so an operation can be published at a URL its callers already
	// use — a route being converted from a hand-written handler, or one an
	// earlier release established — rather than at the one its command tree
	// happens to imply.
	RoutePath          string
	Scope              string
	ActionName         string
	IDParam            string
	SupportsLookup     bool
	SupportsFilterMode bool
	// OptionalID is true when the operation's positional id is optional
	// (WithOptionalID). Such operations are invocable without an id, so the
	// generated REST path must NOT carry an {id} segment — otherwise the no-id
	// call collides with the entity's get-by-id route.
	OptionalID bool
	// ToolGroup names the group an operation belongs to. It is set on the entity
	// and inherited by every operation (a per-action override may replace it).
	// AI tool-preference layers use it to enable/disable a set of related tools
	// as one unit.
	ToolGroup string
	ToolHints MCPToolHints
	Schedule  *OperationScheduleMeta
}

func GetCommandOpenAPIMeta(cmd *cobra.Command) *CommandOpenAPIMeta {
	if cmd == nil || cmd.Annotations == nil {
		return nil
	}

	toolIcon := cmd.Annotations[annotationClickyToolIcon]
	if toolIcon == "" {
		toolIcon = cmd.Annotations[annotationClickyEntityIcon]
	}
	toolTitle := cmd.Annotations[annotationClickyToolTitle]
	if toolTitle == "" {
		toolTitle = cmd.Annotations[annotationClickyEntityTitle]
	}
	toolParent := cmd.Annotations[annotationClickyToolParent]
	if toolParent == "" {
		toolParent = cmd.Annotations[annotationClickyEntityParent]
	}
	toolHints := MCPToolHints{
		Title:             toolTitle,
		ReadOnlyHint:      parseAnnotationBoolPtr(cmd.Annotations[annotationClickyToolReadOnlyHint]),
		DestructiveHint:   parseAnnotationBoolPtr(cmd.Annotations[annotationClickyToolDestructive]),
		IdempotentHint:    parseAnnotationBoolPtr(cmd.Annotations[annotationClickyToolIdempotent]),
		OpenWorldHint:     parseAnnotationBoolPtr(cmd.Annotations[annotationClickyToolOpenWorld]),
		Icon:              toolIcon,
		Group:             cmd.Annotations[annotationClickyToolGroup],
		Parent:            toolParent,
		DefaultPermission: normalizeToolPermission(ToolPermission(cmd.Annotations[annotationClickyToolPermission])),
		Strict:            parseAnnotationBoolPtr(cmd.Annotations[annotationClickyToolStrict]),
		CELScript:         parseAnnotationBoolPtr(cmd.Annotations[annotationClickyToolCELScript]),
	}

	meta := &CommandOpenAPIMeta{
		Entity:             cmd.Annotations[annotationClickyEntityName],
		Parent:             cmd.Annotations[annotationClickyEntityParent],
		Aliases:            splitAnnotationList(cmd.Annotations[annotationClickyEntityAliases]),
		Admin:              parseAnnotationBool(cmd.Annotations[annotationClickyEntityAdmin]),
		Icon:               cmd.Annotations[annotationClickyEntityIcon],
		Path:               cmd.Annotations[annotationClickyEntityPath],
		Title:              cmd.Annotations[annotationClickyEntityTitle],
		Verb:               cmd.Annotations[annotationClickyOperationVerb],
		Method:             cmd.Annotations[annotationClickyOperationMethod],
		RoutePath:          cmd.Annotations[annotationClickyOperationPath],
		Scope:              cmd.Annotations[annotationClickyOperationScope],
		ActionName:         cmd.Annotations[annotationClickyOperationAction],
		IDParam:            cmd.Annotations[annotationClickyOperationIDParam],
		SupportsLookup:     parseAnnotationBool(cmd.Annotations[annotationClickySupportsLookup]),
		SupportsFilterMode: parseAnnotationBool(cmd.Annotations[annotationClickySupportsFilterMode]),
		OptionalID:         parseAnnotationBool(cmd.Annotations[annotationClickyOptionalID]),
		ToolGroup:          toolHints.Group,
		ToolHints:          toolHints,
	}
	if encoded := cmd.Annotations[annotationClickyOperationSchedule]; encoded != "" {
		meta.Schedule = &OperationScheduleMeta{}
		if err := json.Unmarshal([]byte(encoded), meta.Schedule); err != nil {
			panic(fmt.Sprintf("command %q has invalid scheduling metadata: %v", cmd.CommandPath(), err))
		}
	}

	// A declared route path is meaningful on its own: a command may name where
	// it is served without belonging to an entity or carrying tool hints.
	if meta.Entity == "" && meta.RoutePath == "" && meta.ToolHints.isZero() && meta.Schedule == nil {
		return nil
	}

	return meta
}

// AnnotateSchedule marks a Cobra command as schedulable and carries editor
// suggestions into its OpenAPI x-clicky metadata.
func AnnotateSchedule(cmd *cobra.Command, meta OperationScheduleMeta) {
	encoded, err := json.Marshal(meta)
	if err != nil {
		panic(fmt.Sprintf("marshal scheduling metadata for command %q: %v", cmd.CommandPath(), err))
	}
	setCommandAnnotation(cmd, annotationClickyOperationSchedule, string(encoded))
}

func annotateEntityCommand(cmd *cobra.Command, entity EntityInfo) {
	if cmd == nil {
		return
	}

	setCommandAnnotation(cmd, annotationClickyEntityName, entity.Name)
	setCommandAnnotation(cmd, annotationClickyEntityParent, entity.Parent)
	setCommandAnnotation(cmd, annotationClickyEntityAliases, strings.Join(entity.Aliases, ","))
	setCommandAnnotation(cmd, annotationClickyEntityAdmin, strconv.FormatBool(entity.IsAdmin))
	setCommandAnnotation(cmd, annotationClickyEntityIcon, entity.Icon)
	setCommandAnnotation(cmd, annotationClickyEntityPath, entity.Path)
	setCommandAnnotation(cmd, annotationClickyEntityTitle, entity.Title)
	hints := entity.ToolHints
	if hints.Group == "" {
		hints.Group = entity.ToolGroup
	}
	if hints.Parent == "" {
		hints.Parent = entity.Parent
	}
	if hints.Icon == "" {
		hints.Icon = entity.Icon
	}
	if hints.Title == "" {
		hints.Title = entity.Title
	}
	AnnotateTool(cmd, hints)
}

func annotateEntityOperationCommand(
	cmd *cobra.Command,
	parent *cobra.Command,
	verb string,
	method string,
	scope string,
	actionName string,
	idParam string,
	supportsLookup bool,
	supportsFilterMode bool,
	optionalID bool,
	toolHints MCPToolHints,
) {
	if cmd == nil {
		return
	}

	inheritEntityAnnotations(cmd, parent)
	setCommandAnnotation(cmd, annotationClickyOperationVerb, verb)
	setCommandAnnotation(cmd, annotationClickyOperationMethod, strings.ToUpper(method))
	setCommandAnnotation(cmd, annotationClickyOperationScope, scope)
	setCommandAnnotation(cmd, annotationClickyOperationAction, actionName)
	setCommandAnnotation(cmd, annotationClickyOperationIDParam, idParam)
	setCommandAnnotation(cmd, annotationClickySupportsLookup, strconv.FormatBool(supportsLookup))
	setCommandAnnotation(cmd, annotationClickySupportsFilterMode, strconv.FormatBool(supportsFilterMode))
	setCommandAnnotation(cmd, annotationClickyOptionalID, strconv.FormatBool(optionalID))
	// Applied after inheritance: non-empty per-action hints replace inherited
	// entity hints; empty values are no-ops.
	AnnotateTool(cmd, toolHints)
}

func inheritEntityAnnotations(cmd *cobra.Command, parent *cobra.Command) {
	meta := GetCommandOpenAPIMeta(parent)
	if meta == nil {
		return
	}

	setCommandAnnotation(cmd, annotationClickyEntityName, meta.Entity)
	setCommandAnnotation(cmd, annotationClickyEntityParent, meta.Parent)
	setCommandAnnotation(cmd, annotationClickyEntityAliases, strings.Join(meta.Aliases, ","))
	setCommandAnnotation(cmd, annotationClickyEntityAdmin, strconv.FormatBool(meta.Admin))
	setCommandAnnotation(cmd, annotationClickyEntityIcon, meta.Icon)
	setCommandAnnotation(cmd, annotationClickyEntityPath, meta.Path)
	setCommandAnnotation(cmd, annotationClickyEntityTitle, meta.Title)
	AnnotateTool(cmd, meta.ToolHints)
}

// AnnotateRoutePath publishes cmd's operation at path (see
// CommandOpenAPIMeta.RoutePath) instead of the route its command tree would
// derive. It is the public helper for commands that are not generated from an
// EntityBuilder, such as one that gains a positional argument but must keep
// the route its callers already use.
func AnnotateRoutePath(cmd *cobra.Command, path string) {
	if cmd == nil {
		return
	}
	setCommandAnnotation(cmd, annotationClickyOperationPath, path)
}

// AnnotateTool attaches MCP-facing tool hints to cmd. It is the public helper
// for commands that are not generated from an EntityBuilder.
func AnnotateTool(cmd *cobra.Command, hints MCPToolHints) {
	if cmd == nil {
		return
	}
	setCommandAnnotation(cmd, annotationClickyToolTitle, hints.Title)
	setCommandAnnotation(cmd, annotationClickyToolIcon, hints.Icon)
	setCommandAnnotation(cmd, annotationClickyToolParent, hints.Parent)
	setCommandAnnotation(cmd, annotationClickyToolGroup, hints.Group)
	if hints.ReadOnlyHint != nil {
		setCommandAnnotation(cmd, annotationClickyToolReadOnlyHint, strconv.FormatBool(*hints.ReadOnlyHint))
	}
	if hints.DestructiveHint != nil {
		setCommandAnnotation(cmd, annotationClickyToolDestructive, strconv.FormatBool(*hints.DestructiveHint))
	}
	if hints.IdempotentHint != nil {
		setCommandAnnotation(cmd, annotationClickyToolIdempotent, strconv.FormatBool(*hints.IdempotentHint))
	}
	if hints.OpenWorldHint != nil {
		setCommandAnnotation(cmd, annotationClickyToolOpenWorld, strconv.FormatBool(*hints.OpenWorldHint))
	}
	setCommandAnnotation(cmd, annotationClickyToolPermission, string(normalizeToolPermission(hints.DefaultPermission)))
	if hints.Strict != nil {
		setCommandAnnotation(cmd, annotationClickyToolStrict, strconv.FormatBool(*hints.Strict))
	}
	if hints.CELScript != nil {
		setCommandAnnotation(cmd, annotationClickyToolCELScript, strconv.FormatBool(*hints.CELScript))
	}
}

func setCommandAnnotation(cmd *cobra.Command, key string, value string) {
	if cmd == nil || value == "" {
		return
	}
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[key] = value
}

func parseAnnotationBool(value string) bool {
	parsed, err := strconv.ParseBool(value)
	return err == nil && parsed
}

func parseAnnotationBoolPtr(value string) *bool {
	if value == "" {
		return nil
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return nil
	}
	return &parsed
}

func splitAnnotationList(value string) []string {
	if value == "" {
		return nil
	}

	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
