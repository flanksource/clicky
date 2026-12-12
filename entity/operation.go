package entity

import (
	"context"
	"reflect"
	"time"

	"github.com/flanksource/clicky/api"
)

// DataFunc is a function that returns structured data directly, bypassing stdout
// capture. Used by commands registered via AddCommand to provide data to the HTTP
// handler. (ContextDataFunc / ContextLookupFunc — the context-aware variants —
// are defined alongside the command registry in command.go.)
type DataFunc func(flags map[string]string, args []string) (any, error)

// RPCOperation represents a generic RPC operation that can be converted to
// various formats (OpenAPI, MCP tools, …).
type RPCOperation struct {
	Name              string               `json:"name"`
	Description       string               `json:"description"`
	Parameters        []RPCParameter       `json:"parameters"`
	Schema            Schema               `json:"schema"`
	Command           ExecutableCommand    `json:"-"`                // Transport-neutral handle to the original command
	Path              string               `json:"path,omitempty"`   // For REST APIs
	Method            string               `json:"method,omitempty"` // HTTP method
	Tags              []string             `json:"tags,omitempty"`   // OpenAPI tags (auto-derived from the parent command)
	Group             string               `json:"group,omitempty"`  // tool-group this operation belongs to (clicky/tool-group)
	ToolHints         MCPToolHints         `json:"-"`                // MCP annotations and Clicky-specific tool metadata
	DataFunc          DataFunc             `json:"-"`                // Direct data provider, bypasses stdout capture
	ContextDataFunc   ContextDataFunc      `json:"-"`                // Context-aware data provider; preferred over DataFunc when set
	RequestMedia      *MediaSpec           `json:"-"`                // Declared non-JSON request body; the OpenAPI document describes this instead of the assumed JSON one.
	ResponseMedia     *MediaSpec           `json:"-"`                // Declared non-JSON success response.
	StreamFunc        StreamFunc           `json:"-"`                // Event producer for operations that stream over time rather than answer once; preferred over every other provider when set. Clicky owns the transport: SSE over HTTP, events printed as they arrive on the CLI.
	PagedFunc         PagedFunc            `json:"-"`                // Paging/export data provider returning a PageResponse; preferred over ContextDataFunc when set. The operation supplies rows and the paging facts about them, and clicky owns the response: headers, content negotiation, streaming and the download name.
	LookupFunc        DataFunc             `json:"-"`                // Direct filter metadata provider
	ContextLookupFunc ContextLookupFunc    `json:"-"`                // Context-aware filter metadata provider; preferred over LookupFunc when set
	Clicky            *ClickyOperationMeta `json:"-"`                // Entity semantics used for OpenAPI extensions
	ResponseType      reflect.Type         `json:"-"`                // Static response type for OpenAPI generation
	ResponseArray     bool                 `json:"-"`                // Response body is an array of ResponseType
	ResponsePaged     bool                 `json:"-"`                // Response body is a paged envelope around ResponseType rows
	ResponseEntityID  bool                 `json:"-"`                // Array item schema should include Clicky _id metadata
}

// ClickySpecMeta is emitted as the OpenAPI-level x-clicky extension.
type ClickySpecMeta struct {
	Surfaces []ClickySurface `json:"surfaces,omitempty"`
}

// ClickySurface describes a UI surface resolved from clicky entity metadata.
type ClickySurface struct {
	Key         string `json:"key"`
	Entity      string `json:"entity"`
	Title       string `json:"title"`
	Parent      string `json:"parent,omitempty"`
	Admin       bool   `json:"admin,omitempty"`
	Description string `json:"description,omitempty"`
	// Icon is an opaque UI icon name (e.g. "database") the frontend resolves to
	// a glyph. Emitted verbatim from the entity's x-clicky-icon annotation.
	Icon string `json:"icon,omitempty"`
	// Path is this surface's position within its Parent group, always separated
	// by PathSeparator (e.g. "jms/incoming/disbursements"). Producers split
	// their own naming convention with SplitPath before emitting it, so the
	// frontend never guesses a delimiter. Empty — the default for every surface
	// that does not opt in — means the group renders as a flat list.
	Path  string `json:"path,omitempty"`
	Order int    `json:"-"`
}

// ClickyOperationMeta is emitted as the OpenAPI operation-level x-clicky
// extension. SurfaceID/Aliases are internal-only fields used while building
// the final surface list.
type ClickyOperationMeta struct {
	SurfaceID          string                 `json:"-"`
	Command            string                 `json:"command,omitempty"`
	Surface            string                 `json:"surface,omitempty"`
	Entity             string                 `json:"-"`
	Parent             string                 `json:"-"`
	Aliases            []string               `json:"-"`
	Admin              bool                   `json:"-"`
	Icon               string                 `json:"-"`
	Path               string                 `json:"-"`
	Title              string                 `json:"-"`
	Verb               string                 `json:"verb,omitempty"`
	Scope              string                 `json:"scope,omitempty"`
	ActionName         string                 `json:"actionName,omitempty"`
	IDParam            string                 `json:"idParam,omitempty"`
	SupportsLookup     bool                   `json:"supportsLookup,omitempty"`
	SupportsFilterMode bool                   `json:"supportsFilterMode,omitempty"`
	Group              string                 `json:"group,omitempty"`
	ToolHints          MCPToolHints           `json:"-"`
	OpenAPIToolHints   *MCPToolHints          `json:"toolHints,omitempty"`
	Export             *ExportMeta            `json:"export,omitempty"`
	Schedule           *OperationScheduleMeta `json:"schedule,omitempty"`
	Order              int                    `json:"-"`
}

// OperationScheduleMeta opts an operation into recurring scheduling surfaces.
// Suggestions are conveniences for editors, not schedules created by default.
type OperationScheduleMeta struct {
	Suggestions []ScheduleSuggestion `json:"suggestions,omitempty"`
	Timeout     time.Duration        `json:"timeout,omitempty"`
}

// ScheduleSuggestion is a named cron expression presented by schedule editors.
type ScheduleSuggestion struct {
	Label       string `json:"label"`
	Cron        string `json:"cron"`
	Description string `json:"description,omitempty"`
}

// ExportMeta advertises the representations and scopes an operation can
// download. UI consumers preserve legacy download behavior when this metadata
// is absent.
type ExportMeta struct {
	Formats       []string       `json:"formats,omitempty"`
	Scopes        []string       `json:"scopes,omitempty"`
	AllRowsMode   string         `json:"allRowsMode,omitempty"`
	FormatMaxRows map[string]int `json:"formatMaxRows,omitempty"`
}

// RPCParameter represents a parameter in an RPC operation.
type RPCParameter struct {
	Name        string      `json:"name"`
	Type        string      `json:"type"`
	Description string      `json:"description"`
	Required    bool        `json:"required"`
	Default     interface{} `json:"default,omitempty"`
	In          string      `json:"in,omitempty"` // "query", "path", "header" for REST
	Enum        []string    `json:"enum,omitempty"`
	// Positional marks the command's positional argument ("args", or the name
	// Use gives it); its values are passed as args, never as a --flag.
	Positional bool `json:"positional,omitempty"`
	// Items distinguishes typed repeatable flags from opaque JSON arrays.
	Items *Property `json:"items,omitempty"`
	// File marks a parameter whose values name local files: a remote client
	// uploads them as multipart parts (flags.MarkFileInput, flags.MarkFileArgs).
	File bool `json:"file,omitempty"`
}

// RPCService represents a collection of RPC operations.
type RPCService struct {
	Name        string         `json:"name"`
	Version     string         `json:"version"`
	Description string         `json:"description"`
	Operations  []RPCOperation `json:"operations"`
}

// Schema represents a JSON schema for operation input/output.
type Schema struct {
	Type       string              `json:"type"`
	Properties map[string]Property `json:"properties"`
	Required   []string            `json:"required"`
}

// Property represents a JSON schema property.
type Property struct {
	Type        string         `json:"type,omitempty"`
	Description string         `json:"description"`
	Enum        []string       `json:"enum,omitempty"`
	Default     interface{}    `json:"default,omitempty"`
	Extensions  map[string]any `json:"-"`
	// Items is the array element schema; an empty property accepts any JSON value.
	Items *Property `json:"items,omitempty"`
}

// Config holds configuration for RPC conversion.
type Config struct {
	// DefaultMethod is the default HTTP method for operations.
	DefaultMethod string
	// PathPrefix is the path prefix for REST APIs.
	PathPrefix string
	// AutoGeneratePaths controls whether REST paths are generated from the
	// command hierarchy.
	AutoGeneratePaths bool
	// DefaultTags are applied to all operations.
	DefaultTags []string
	// Include, when set, keeps only the operations it accepts. Everything built
	// from the converted tree — executor routes, the OpenAPI document and the
	// /api/entities route annotations — sees the same filtered set, so a host
	// can serve part of a mixed tree (e.g. only entity operations) consistently.
	Include func(*RPCOperation) bool
	// Tools converts for a tool surface (in-process chat) rather than for HTTP:
	// Plain sub commands (IsPlain) become operations, though no route or OpenAPI
	// path is built for them. Local-only commands stay out either way.
	Tools bool
}

// DefaultConfig returns a sensible default configuration.
func DefaultConfig() *Config {
	return &Config{
		DefaultMethod:     "POST",
		PathPrefix:        "/api/v1",
		AutoGeneratePaths: true,
		DefaultTags:       []string{},
	}
}

// Help is implemented by options structs that supply their own long-form command
// help. The generated command sets cmd.Long from Help().ANSI().
type Help interface {
	Help() api.Textable
}

// ExecuteOptions controls how an ExecutableCommand runs one invocation. It is the
// transport-neutral subset of what the RPC executor and MCP server previously
// poked directly onto a *cobra.Command.
type ExecuteOptions struct {
	// Args are the positional arguments.
	Args []string
	// Flags maps flag name -> string value. A flag absent on the command is
	// silently skipped (path params and other non-flag keys may appear here);
	// a present flag whose value fails to parse returns an error.
	Flags map[string]string
	// FormatOverrides are best-effort flag values applied before execution
	// (e.g. {"format":"markdown","no-color":"true"}). A flag absent on the
	// command is silently skipped. Used by the MCP server's format forcing.
	FormatOverrides map[string]string
	// WorkingDirFlag names the flag satisfied through WorkingDirFromContext.
	WorkingDirFlag string
}

// ExecutableCommand is the transport-neutral handle an RPCOperation holds onto in
// place of a concrete *cobra.Command. It encapsulates everything the execution
// path (RPC executor, MCP server) and the tool-surfacing layers (aichat) need, so
// those packages no longer reference cobra directly.
//
// The cobra-specific machinery — the global os.Stdout/os.Stderr pipe swap, flag
// copying, state reset — lives entirely inside the CobraExecutableCommand
// implementation (rpc package).
type ExecutableCommand interface {
	// Execute runs the command with the given options, capturing everything
	// written to os.Stdout / os.Stderr (including direct writes, not just the
	// cobra writers). It is safe for concurrent callers: implementations that
	// swap process-global file descriptors serialize internally.
	Execute(ctx context.Context, opts ExecuteOptions) (stdout, stderr string, err error)

	// Path is the full space-joined command path ("user create").
	Path() string
	// Name is the leaf command name ("create").
	Name() string
	// RootName is the top-level application command name ("xero-cli"), used for
	// the MCP tool title.
	RootName() string

	// Runnable reports whether the command has a Run/RunE (not a pure group).
	Runnable() bool
	// Hidden reports whether the command is hidden from help/listing.
	Hidden() bool
	// ServedOnly reports whether the command, or a command it is nested under,
	// is marked served-only (see MarkServedOnly). Such a command is hidden from
	// the CLI but still belongs on the served surfaces: routes, MCP and AI tools.
	ServedOnly() bool

	// IsBoolFlag reports whether the named flag is a boolean flag. Used by the
	// CLI-string reconstruction to render "--flag" vs "--flag=value".
	IsBoolFlag(name string) bool
}
