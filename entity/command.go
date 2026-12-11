package entity

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"

	"github.com/flanksource/clicky/api"
	"github.com/flanksource/clicky/flags"
	"github.com/flanksource/commons/logger"
	"github.com/samber/lo"
	"github.com/spf13/cobra"
)

// ContextDataFunc is the context-aware data closure stored for a command. Its
// signature matches rpc.ContextDataFunc structurally; the RPC converter
// converts it when wiring RPCOperation.ContextDataFunc. Defined here (the root
// package) to avoid a clicky -> clicky/rpc import cycle.
type ContextDataFunc = func(ctx context.Context, flags map[string]string, args []string) (any, error)

// ContextLookupFunc is the context-aware variant of a filter lookup closure.
// When present, the RPC executor prefers it over LookupFunc and feeds the
// request's context.Context (r.Context() over HTTP, cmd.Context() on the CLI)
// so a filter's Options/OptionsWithQuery can resolve request-scoped state
// (e.g. the per-request database handle) instead of a process global.
type ContextLookupFunc = func(ctx context.Context, flags map[string]string, args []string) (any, error)

// dataFuncRegistry maps cobra commands created by AddCommand to closures
// that can invoke the user function directly with flag values.
var dataFuncRegistry sync.Map // map[*cobra.Command]func(flags map[string]string, args []string) (any, error)

// contextDataFuncRegistry maps cobra commands to context-aware data closures.
// When present, both the CLI run path and the RPC converter prefer it.
var contextDataFuncRegistry sync.Map // map[*cobra.Command]ContextDataFunc

// lookupFuncRegistry maps cobra commands to filter metadata lookup closures.
var lookupFuncRegistry sync.Map // map[*cobra.Command]func(flags map[string]string, args []string) (any, error)

// contextLookupFuncRegistry maps cobra commands to context-aware filter
// lookup closures. When present, the RPC converter wires it onto
// RPCOperation.ContextLookupFunc and the executor prefers it over LookupFunc.
var contextLookupFuncRegistry sync.Map // map[*cobra.Command]ContextLookupFunc

// GetDataFunc returns the direct data function registered for a command, if any.
// Used by the RPC converter to wire DataFunc on RPCOperation.
func GetDataFunc(cmd *cobra.Command) func(flags map[string]string, args []string) (any, error) {
	if v, ok := dataFuncRegistry.Load(cmd); ok {
		return v.(func(flags map[string]string, args []string) (any, error))
	}
	return nil
}

// GetContextDataFunc returns the context-aware data function registered for a
// command, if any. Used by the RPC converter to wire ContextDataFunc.
func GetContextDataFunc(cmd *cobra.Command) ContextDataFunc {
	if v, ok := contextDataFuncRegistry.Load(cmd); ok {
		return v.(ContextDataFunc)
	}
	return nil
}

// GetLookupFunc returns the direct lookup function registered for a command, if any.
func GetLookupFunc(cmd *cobra.Command) func(flags map[string]string, args []string) (any, error) {
	if v, ok := lookupFuncRegistry.Load(cmd); ok {
		return v.(func(flags map[string]string, args []string) (any, error))
	}
	return nil
}

// GetContextLookupFunc returns the context-aware lookup function registered for
// a command, if any. Used by the RPC converter to wire ContextLookupFunc.
func GetContextLookupFunc(cmd *cobra.Command) ContextLookupFunc {
	if v, ok := contextLookupFuncRegistry.Load(cmd); ok {
		return v.(ContextLookupFunc)
	}
	return nil
}

// AddCommand creates a Cobra command with automatic flag parsing from struct tags,
// execution, and result formatting.
//
// Type parameter T must be a struct with tags defining flags:
//   - flag:"name" - flag name (required)
//   - help:"description" - flag help text
//   - default:"value" - default value
//   - short:"x" - short flag variant
//   - required:"true" - mark flag as required
//   - stdin:"true" - mark field as default for stdin input (only one field)
//   - clicky:"cli-file-read" - allow @file/@url expansion on the CLI
//   - clicky:"rpc-file-read" - allow it for values arriving over HTTP too
//
// Supports @ prefix for file/URL loading, but only on fields that opt in.
// Expanding an @ value reads whatever it names on whichever machine does the
// expanding — the operator's disk on the CLI, the *server's* disk for a value
// off the wire — so it is a capability a field asks for, not a default. Without
// the tag an @ value is passed through as the literal string it is, which is
// also correct for content that legitimately starts with one (a Java
// annotation, an email address, an npm scope). Protected paths and instance
// metadata stay blocked even for a field that opted in; see flags/fileaccess.go.
//
//		Source string `flag:"source" clicky:"cli-file-read"`
//
//	  - @file.txt - read from file
//	  - @https://... - fetch from URL
//	  - For slices: one value per line (skip empty lines and # comments)
//	  - For slices: @file.csv:ColumnName reads a named column from a CSV
//	    (first row is the header, empty cells are skipped)
//	  - For slices: @file.xlsx:ColumnName / @file.xls:ColumnName reads a named
//	    column from the first worksheet (case-insensitive header match)
//
// Supported types:
//   - string, int, bool
//   - duration.Duration (supports "30d", "2w", etc.)
//   - time.Time (supports datamath like "now-7d", "now/d", "now-1M/M")
//   - []string, []int (slices)
//
// Datamath expressions for time.Time fields (Elasticsearch compatible):
//   - now         : current time
//   - now-7d      : 7 days ago
//   - now+2h      : 2 hours from now
//   - now/d       : start of current day
//   - now-7d/d    : start of day 7 days ago
//   - now/w       : start of this week
//   - now-1M/M    : start of last month
//   - now/y       : start of this year
//   - Units: y (year), M (month), w (week), d (day), h (hour), m (minute), s (second)
//
// Example:
//
//	type ListOptions struct {
//	    Role   string            `flag:"role" help:"Filter by role" short:"r"`
//	    Limit  int               `flag:"limit" help:"Max results" default:"50"`
//	    Since  time.Time         `flag:"since" help:"Created since" default:"now-30d"`
//	    Tags   []string          `flag:"tags" help:"Filter tags" stdin:"true"`
//	    MaxAge duration.Duration `flag:"max-age" help:"Max age" default:"365d"`
//	}
//
//	cmd := &cobra.Command{Use: "list", Short: "List users"}
//	clicky.AddCommand(cmd, ListOptions{}, func(opts ListOptions) (any, error) {
//	    return fetchUsers(opts)
//	})
//
// Usage examples:
//
//	myapp list --tags @tags.txt              # load from file
//	myapp list --since now-30d               # datamath
//	echo -e "tag1\ntag2" | myapp list        # stdin
//	myapp list --max-age 60d --json          # with formatting
func AddCommand[T any, R any](parent *cobra.Command, opts T, fn func(opts T) (R, error)) *cobra.Command {
	optsType := reflect.TypeOf(opts)
	if optsType.Kind() != reflect.Struct {
		panic("AddCommand requires a struct type for opts parameter")
	}
	name := lo.KebabCase(strings.TrimSuffix(optsType.Name(), "Options"))
	return AddNamedCommand(name, parent, opts, fn)
}

func AddNamedCommand[T any, R any](name string, parent *cobra.Command, opts T, fn func(opts T) (R, error)) *cobra.Command {
	return addNamedCommand(name, parent, opts, fn, nil)
}

// AddCommandWithContext is AddCommand whose closure receives the request-scoped
// context (cmd.Context() on the CLI, r.Context() over HTTP). It derives the
// command name from the opts struct exactly like AddCommand, then delegates to
// AddNamedCommandWithContext so the subcommand can resolve a per-request
// database/config instead of a process global.
func AddCommandWithContext[T any, R any](parent *cobra.Command, opts T, fn func(ctx context.Context, opts T) (R, error)) *cobra.Command {
	optsType := reflect.TypeOf(opts)
	if optsType.Kind() != reflect.Struct {
		panic("AddCommandWithContext requires a struct type for opts parameter")
	}
	name := lo.KebabCase(strings.TrimSuffix(optsType.Name(), "Options"))
	return AddNamedCommandWithContext(name, parent, opts, fn)
}

// AddNamedCommandWithContext is AddNamedCommand whose closure receives the
// request-scoped context (cmd.Context() on the CLI, r.Context() over HTTP), so
// the subcommand can resolve a per-request database/config instead of a process
// global. Same flag/arg binding and rendering as AddNamedCommand.
func AddNamedCommandWithContext[T any, R any](name string, parent *cobra.Command, opts T, fn func(ctx context.Context, opts T) (R, error)) *cobra.Command {
	return addNamedCommand(name, parent, opts, nil, fn)
}

// addNamedCommand is the shared implementation. Exactly one of fn / fnCtx is
// non-nil; fnCtx, when set, is preferred and is fed cmd.Context() (CLI) or
// r.Context() (HTTP, via the stored ContextDataFunc).
func addNamedCommand[T any, R any](
	name string,
	parent *cobra.Command,
	opts T,
	fn func(opts T) (R, error),
	fnCtx func(ctx context.Context, opts T) (R, error),
) *cobra.Command {

	optsType := reflect.TypeOf(opts)
	if optsType.Kind() != reflect.Struct {
		panic("AddCommand requires a struct type for opts parameter")
	}

	name = strings.TrimPrefix(name, parent.Use+"-")
	optsValue := reflect.New(optsType).Elem()
	cmd := &cobra.Command{
		Use: name,
	}
	parent.AddCommand(cmd)
	SetCommandResponseMeta(cmd, ResponseOpenAPIMeta{Type: responseTypeOf[R]()})

	// Filterable opts contribute the same lookup/completion surface as an
	// Entity's Filters slice — typed dropdowns / typeaheads on the web UI and
	// shell completions on the CLI — but scoped to one subcommand. Subcommand
	// pages on the entity explorer share the entity's Filters by default; this
	// hook lets a subcommand publish a *different* filter set when its CLI
	// flag surface differs from the parent list view (e.g. a
	// `<entity> activities` listing that drops identifier filters its parent
	// list exposes, because they are already pinned by the positional id).
	var subFilters []Filter[T]
	if carrier, ok := optsValue.Interface().(Filterable[T]); ok {
		subFilters = carrier.Filters()
	}
	entityAction := GetCommandOpenAPIMeta(parent) != nil && !isPlainMount(parent)
	if entityAction {
		annotateEntityOperationCommand(cmd, parent, "action", "", "collection", name, "", len(subFilters) > 0, false, false, MCPToolHints{})
	}
	if len(subFilters) > 0 {
		lookupFuncRegistry.Store(cmd, buildLookupFunc[T](subFilters))
		contextLookupFuncRegistry.Store(cmd, buildLookupFuncWithContext[T](subFilters))
	}

	if namer, ok := optsValue.Interface().(Name); ok {
		cmd.Use = namer.GetName()
		if entityAction {
			actionName := strings.Fields(cmd.Use)
			if len(actionName) > 0 {
				setCommandAnnotation(cmd, annotationClickyOperationAction, actionName[0])
			}
		}
	}

	cmd.SilenceUsage = true
	if h, ok := optsValue.Interface().(Help); ok {
		cmd.Long = h.Help().ANSI()
	}

	// Parse struct fields including embedded structs
	fieldInfos, err := flags.ParseStructFields(optsType)
	if err != nil {
		panic(fmt.Sprintf("failed to parse struct fields: %v", err))
	}

	// Track stdin field
	var stdinFieldCount int
	for _, info := range fieldInfos {
		if info.IsStdin {
			stdinFieldCount++
		}
	}
	if stdinFieldCount > 1 {
		panic("multiple stdin fields defined")
	}

	// Create flag storage
	flagValues := make(map[string]*flags.FlagValue)

	// Bind all flags
	var argsField *flags.FlagValue
	for _, info := range fieldInfos {
		fv := flags.BindFlag(cmd, info)
		if fv != nil {
			// Use special key for args-only fields (no flag name)
			key := info.FlagName
			if key == "" && info.IsArgs {
				key = flags.ARGS
			}
			flagValues[key] = fv
			// Track the args-accepting field regardless of whether it
			// also has a flag name. A field tagged both `flag:"x"` and
			// `args:"true"` should accept the positional OR the flag;
			// the binder in flags/assignment.go already handles that
			// precedence.
			if info.IsArgs {
				argsField = fv
			}
		}
	}

	if argsField != nil {
		if argsField.Required {
			cmd.Args = cobra.MinimumNArgs(1)
		} else {
			cmd.Args = cobra.MinimumNArgs(0)
		}
	} else {
		cmd.Args = cobra.NoArgs
	}
	annotatePositionalArgs(cmd, argsField != nil)

	// Wire shell completions for any Filterable subcommand. The binder skips
	// flag names the opts struct does not actually expose, so a filter list
	// can over-declare without breaking less-restrictive subcommands.
	if len(subFilters) > 0 {
		if binder := buildFilterCompletionBinder[T](subFilters); binder != nil {
			binder(cmd)
		}
	}

	// Register data func for RPC direct invocation (bypasses stdout capture).
	//
	// The HTTP path parses each request directly into a fresh opts struct
	// rather than routing through the cobra command's pflag pointers. Pflag
	// pointers are shared across every invocation of the same command, and
	// pflag slice values append on Set once flag.Changed is true — so the
	// shared path would leak state and corrupt concurrent requests. The
	// CLI path (cmd.RunE below) keeps pflag because cobra owns its
	// lifecycle and one process invocation == one Run.
	capturedFields := append([]flags.FieldInfo(nil), fieldInfos...)
	if fnCtx != nil {
		contextDataFuncRegistry.Store(cmd, func(ctx context.Context, flagMap map[string]string, args []string) (any, error) {
			return observeGeneratedCommand(ctx, cmd, flagMap, args, func() (any, error) {
				optsValue := reflect.New(optsType).Elem()
				if err := flags.PopulateFromRequest(optsValue, capturedFields, flagMap, args, flags.WithRequestContext(ctx)); err != nil {
					return nil, err
				}
				return dataOrError(fnCtx(ctx, optsValue.Interface().(T)))
			})
		})
	} else {
		dataFuncRegistry.Store(cmd, func(flagMap map[string]string, args []string) (any, error) {
			return observeGeneratedCommand(context.Background(), cmd, flagMap, args, func() (any, error) {
				optsValue := reflect.New(optsType).Elem()
				if err := flags.PopulateFromRequest(optsValue, capturedFields, flagMap, args); err != nil {
					return nil, err
				}
				return dataOrError(fn(optsValue.Interface().(T)))
			})
		})
	}

	// Set RunE function
	cmd.RunE = func(c *cobra.Command, args []string) error {
		// The CLI is one surface of this command; the registered closure above
		// serves the others. Marking it here — rather than in every host
		// application's root command — keeps a listener's view of the surface
		// correct without the host knowing the seam exists. A dispatcher that
		// already named the surface keeps it.
		ctx := c.Context()
		if ctx == nil {
			ctx = context.Background()
		}
		if OperationSurfaceFromContext(ctx) == "" {
			ctx = ContextWithOperationSurface(ctx, "cli")
		}
		if err := PreflightOutput(); err != nil {
			return err
		}

		result, err := observeGeneratedCommand(ctx, cmd, changedFlagMap(c), args, func() (any, error) {
			// Create new instance of opts
			optsValue := reflect.New(optsType).Elem()

			// First pass: Find the field with args:"true"
			var argsFieldValue *flags.FlagValue
			for _, fv := range flagValues {
				if fv.IsArgs {
					argsFieldValue = fv
					break
				}
			}

			// Process flags and populate struct
			for _, fv := range flagValues {
				// Only pass args to the field with args:"true", pass nil to all others
				argsToPass := []string(nil)
				if fv.IsArgs && argsFieldValue == fv {
					argsToPass = args
				}

				if err := flags.AssignFieldValue(optsValue, fv, argsToPass, isStdinAvailable()); err != nil {
					return nil, err
				}
			}

			// Call the function, preferring the context-aware variant (fed the
			// command's context so the closure sees cmd.Context()).
			if fnCtx != nil {
				return dataOrError(fnCtx(ctx, optsValue.Interface().(T)))
			}
			return dataOrError(fn(optsValue.Interface().(T)))
		})
		if err != nil {
			if result != nil {
				err = errors.Join(err, RenderResult(ctx, result))
			}
			return renderCommandError(ctx, name, err)
		}

		return RenderResult(ctx, result)
	}

	return cmd
}

func renderCommandError(ctx context.Context, name string, err error) error {
	if rich, ok := renderableError(err); ok {
		if renderErr := RenderResult(ctx, rich); renderErr != nil {
			return renderErr
		}
	} else {
		// The commons Logger interface provides both caller skipping and Errorf;
		// its slog adapter does not.
		logger.GetLogger().WithSkipReportLevel(2).Errorf("Command %s failed: %v", name, err)
	}
	return err
}

// isStdinAvailable checks if stdin has data available
func isStdinAvailable() bool {
	stat, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return (stat.Mode() & os.ModeCharDevice) == 0
}

// renderableError reports whether err — or any error it wraps — carries a
// clicky rendering interface (Pretty / Textable / Tree*), so the command
// runner can render it through the format pipeline instead of just logging
// Error(). The tree is walked depth-first, through both fmt-style wrapping and
// errors.Join: a command that fails with a partial result has its error
// joined with the result's render error, and errors.Unwrap returns nil for a
// join. The returned value is the first matched error, ready to hand to
// PrintAndWriteSinks.
func renderableError(err error) (any, bool) {
	if err == nil {
		return nil, false
	}
	if api.TryTypedValue(err) != nil {
		return err, true
	}
	switch wrapped := err.(type) {
	case interface{ Unwrap() []error }:
		for _, inner := range wrapped.Unwrap() {
			if rich, ok := renderableError(inner); ok {
				return rich, true
			}
		}
	case interface{ Unwrap() error }:
		return renderableError(wrapped.Unwrap())
	}
	return nil, false
}

type Name interface {
	GetName() string
}
