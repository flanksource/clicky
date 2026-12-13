package entity

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// OperationEvent describes one completed registered operation. Parameters are
// raw transport values, not resolved model identifiers.
// Duration excludes listeners; Error is only the operation's error.
type OperationEvent struct {
	Entity     string
	Verb       string
	Admin      bool
	TargetID   string
	Parameters map[string]string
	Args       []string
	// ReadOnly is what the registration declared about the operation's effect.
	// It is nil when nothing declared it, which is every generated operation: a
	// listener classifies those by Verb. Routes registered through rpc.Router
	// always set it, so a listener never has to guess whether an event-stream
	// subscription or a probe changed anything.
	ReadOnly *bool
	// Result is borrowed from the operation, not cloned or made immutable.
	// Listeners must not mutate it or any data reachable through it: those
	// changes would be visible to the caller and subsequent listeners.
	Result   any
	Error    error
	Duration time.Duration
}

// OperationListener observes completion synchronously, including failures.
// Callbacks own their failure handling and must not panic. Keep them fast:
// their execution delays the caller. Clicky returns the original result and
// error; listeners must respect the borrowed Result contract above.
type OperationListener func(context.Context, OperationEvent)

type operationListenersKey struct{}

// ContextWithOperationListener observes only operations run in this context
// and its children, alongside any process-wide listeners.
func ContextWithOperationListener(ctx context.Context, listener OperationListener) context.Context {
	if listener == nil {
		panic("entity.ContextWithOperationListener: nil listener")
	}
	current, _ := ctx.Value(operationListenersKey{}).([]*OperationListener)
	return context.WithValue(ctx, operationListenersKey{}, append(slices.Clip(current), &listener))
}

var operationListeners struct {
	sync.RWMutex
	entries []*OperationListener
}

// RegisterOperationListener adds an independent subscription and returns an
// idempotent unsubscribe function. Duplicates run twice, in registration order.
// Each invocation snapshots subscriptions before running the operation, so init
// registration of entities does not depend on when listeners are installed.
// Unsubscribe does not wait for in-flight snapshots. Nil listeners are invalid.
func RegisterOperationListener(listener OperationListener) func() {
	if listener == nil {
		panic("entity.RegisterOperationListener: nil listener")
	}
	entry := &listener
	operationListeners.Lock()
	operationListeners.entries = append(operationListeners.entries, entry)
	operationListeners.Unlock()
	return func() {
		operationListeners.Lock()
		operationListeners.entries = slices.DeleteFunc(operationListeners.entries, func(v *OperationListener) bool { return v == entry })
		operationListeners.Unlock()
	}
}

type operationSurfaceKey struct{}

// ContextWithOperationSurface identifies the invocation transport (cli/http/mcp).
func ContextWithOperationSurface(ctx context.Context, surface string) context.Context {
	return context.WithValue(ctx, operationSurfaceKey{}, surface)
}

// OperationSurfaceFromContext returns an empty string for direct invocations.
func OperationSurfaceFromContext(ctx context.Context) string {
	surface, _ := ctx.Value(operationSurfaceKey{}).(string)
	return surface
}

// notifyOperation runs one operation and delivers a single event to every
// listener subscribed when it started. The caller's result and error are
// returned unchanged. build is consulted only once a subscriber exists, so an
// unobserved operation allocates nothing.
func notifyOperation(ctx context.Context, build func() OperationEvent, run func() (any, error)) (any, error) {
	operationListeners.RLock()
	listeners := slices.Clone(operationListeners.entries)
	operationListeners.RUnlock()
	if local, ok := ctx.Value(operationListenersKey{}).([]*OperationListener); ok {
		listeners = append(listeners, local...)
	}
	if len(listeners) == 0 {
		return run()
	}
	event := build()
	start := time.Now()
	result, err := run()
	event.Result, event.Error, event.Duration = result, err, time.Since(start)
	for _, listener := range listeners {
		copy := event
		copy.Parameters, copy.Args = maps.Clone(event.Parameters), slices.Clone(event.Args)
		(*listener)(ctx, copy)
	}
	return result, err
}

// ObserveOperation runs one operation and delivers a single event to every
// listener subscribed when it started, returning the operation's own result and
// error unchanged. It is the seam for surfaces clicky does not generate: a host
// application serving its own HTTP routes calls it so those invocations join the
// same trail as generated ones. build is consulted only once a subscriber
// exists, so an unobserved operation allocates nothing.
func ObserveOperation(ctx context.Context, build func() OperationEvent, run func() (any, error)) (any, error) {
	return notifyOperation(ctx, build, run)
}

// CommandIdentity names a command the way the operation seam names it.
// Annotations name it when the command was projected onto an entity surface;
// otherwise its group names the entity and its leaf names the verb, and a
// top-level command names itself instead of borrowing the application's own
// name. It is exported so a host application observing a command clicky did not
// generate describes it identically, keeping one trail legible.
func CommandIdentity(cmd *cobra.Command) (entityName, verb string) {
	entityName, verb = cmd.Name(), cmd.Name()
	if parent := cmd.Parent(); parent != nil && parent.Parent() != nil {
		entityName = parent.Name()
	}
	if annotated := cmd.Annotations[annotationClickyEntityName]; annotated != "" {
		entityName = annotated
	}
	if annotated := cmd.Annotations[annotationClickyOperationAction]; annotated != "" {
		verb = annotated
	}
	return entityName, verb
}

// commandOperationEvent describes one invocation of a command generated from an
// opts struct rather than from an entity registration.
func commandOperationEvent(cmd *cobra.Command, flags map[string]string, args []string) OperationEvent {
	entityName, verb := CommandIdentity(cmd)
	return OperationEvent{Entity: entityName, Verb: verb, Parameters: maps.Clone(flags), Args: slices.Clone(args)}
}

// observeGeneratedCommand wraps one invocation of a generated command's
// handler. Both the CLI RunE and the registered transport closure call it, each
// with its own argument population, so an invocation is observed exactly once
// whichever entry point dispatched it.
func observeGeneratedCommand(ctx context.Context, cmd *cobra.Command, flags map[string]string, args []string, run func() (any, error)) (any, error) {
	return notifyOperation(ctx, func() OperationEvent {
		return commandOperationEvent(cmd, flags, args)
	}, run)
}

// changedFlagMap renders the flags cobra actually parsed, matching the flag map
// the transport closures receive so both surfaces report the same parameters.
func changedFlagMap(cmd *cobra.Command) map[string]string {
	flagMap := map[string]string{}
	cmd.Flags().Visit(func(f *pflag.Flag) {
		flagMap[f.Name] = FlagRequestValue(f)
	})
	return flagMap
}

// observeDataFuncs wraps only registration-owned closures, never transport
// dispatch. Both entry points share one observed invocation; legacy handlers
// get a context-aware adapter so their listeners retain the caller's context.
func observeDataFuncs(info EntityInfo, verb string, target bool, data *func(map[string]string, []string) (any, error), contextual *ContextDataFunc) {
	legacy, execute := *data, *contextual
	if execute == nil {
		if legacy == nil {
			return
		}
		execute = func(_ context.Context, flags map[string]string, args []string) (any, error) {
			return legacy(flags, args)
		}
	}
	observed := func(ctx context.Context, flags map[string]string, args []string) (any, error) {
		return notifyOperation(ctx, func() OperationEvent {
			event := OperationEvent{Entity: info.Name, Verb: verb, Admin: info.IsAdmin, Parameters: maps.Clone(flags), Args: slices.Clone(args)}
			if target {
				event.TargetID, _ = entityIDFrom(flags, args)
			}
			return event
		}, func() (any, error) {
			return execute(ctx, flags, args)
		})
	}
	*contextual = observed
	*data = func(flags map[string]string, args []string) (any, error) {
		return observed(context.Background(), flags, args)
	}
}

// observeEntity wraps registration-owned handlers once so every generated
// transport uses the same notification boundary.
func observeEntity(info *EntityInfo) {
	for i := range info.Operations {
		op := &info.Operations[i]
		observeDataFuncs(*info, op.Verb, op.Verb == "get" || op.Verb == "update" || op.Verb == "delete", &op.DataFunc, &op.ContextDataFunc)
	}
	if op := info.PrimaryAction; op != nil {
		observeDataFuncs(*info, op.Name, false, &op.DataFunc, &op.ContextDataFunc)
	}
	for i := range info.Actions {
		op := &info.Actions[i]
		observeDataFuncs(*info, op.Name, true, &op.DataFunc, &op.ContextDataFunc)
	}
	for i := range info.BulkActions {
		op := &info.BulkActions[i]
		observeDataFuncs(*info, op.Name, false, &op.DataFunc, &op.ContextDataFunc)
		observeDataFuncs(*info, op.Name, false, &op.FilterFunc, &op.ContextFilterFunc)
	}
}
