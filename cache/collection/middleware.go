package collection

import (
	"context"
	"fmt"
	"time"
)

// SourceOp names the source callback a collection invokes.
type SourceOp string

const (
	SourceOpOne     SourceOp = "one"
	SourceOpMany    SourceOp = "many"
	SourceOpChanged SourceOp = "changed"
	SourceOpAll     SourceOp = "all"
	SourceOpQuery   SourceOp = "query"
)

// SourceCall describes one invocation of a source callback. Scope is empty for
// a query over several scopes, and IDs is set for SourceOpOne and SourceOpMany.
type SourceCall struct {
	Namespace string
	Op        SourceOp
	Scope     string
	IDs       []string
	Reason    LoadReason
}

// SourceMiddleware runs around every source callback. It may change the context
// next receives, or return an error without calling next. Returning a *RefreshDeferred
// postpones a scheduled refresh without reporting a failure.
type SourceMiddleware func(ctx context.Context, call SourceCall, next func(context.Context) error) error

// guardSources wraps every source callback in Options.Middleware, so no path
// that reads the source can skip it.
func (o Options[T]) guardSources() Options[T] {
	if len(o.Middleware) == 0 {
		return o
	}
	if read := o.Source; read != nil {
		o.Source = func(ctx context.Context, k Key) (T, error) {
			return guarded(ctx, o, SourceCall{Op: SourceOpOne, Scope: k.Scope, IDs: []string{k.ID}},
				func(ctx context.Context) (T, error) { return read(ctx, k) })
		}
	}
	if many := o.SourceMany; many != nil {
		o.SourceMany = func(ctx context.Context, scope string, ids []string) ([]T, error) {
			return guarded(ctx, o, SourceCall{Op: SourceOpMany, Scope: scope, IDs: ids},
				func(ctx context.Context) ([]T, error) { return many(ctx, scope, ids) })
		}
	}
	if changed := o.SourceChanged; changed != nil {
		o.SourceChanged = func(ctx context.Context, scope string, since time.Time) ([]T, error) {
			return guarded(ctx, o, SourceCall{Op: SourceOpChanged, Scope: scope},
				func(ctx context.Context) ([]T, error) { return changed(ctx, scope, since) })
		}
	}
	if all := o.SourceAll; all != nil {
		o.SourceAll = func(ctx context.Context, scope string) ([]T, error) {
			return guarded(ctx, o, SourceCall{Op: SourceOpAll, Scope: scope},
				func(ctx context.Context) ([]T, error) { return all(ctx, scope) })
		}
	}
	if query := o.QuerySource; query != nil {
		o.QuerySource = func(ctx context.Context, q Query[T]) (Page[T], error) {
			call := SourceCall{Op: SourceOpQuery}
			if len(q.Scopes) == 1 {
				call.Scope = q.Scopes[0]
			}
			return guarded(ctx, o, call, func(ctx context.Context) (Page[T], error) { return query(ctx, q) })
		}
	}
	return o
}

func guarded[T, R any](ctx context.Context, o Options[T], call SourceCall, read func(context.Context) (R, error)) (R, error) {
	call.Namespace, call.Reason = o.Namespace, SourceReason(ctx)
	var out R
	var loaded bool
	next := func(ctx context.Context) error {
		value, err := read(ctx)
		out, loaded = value, err == nil
		return err
	}
	for i := len(o.Middleware) - 1; i >= 0; i-- {
		middleware, inner := o.Middleware[i], next
		next = func(ctx context.Context) error { return middleware(ctx, call, inner) }
	}
	if err := next(ctx); err != nil {
		var zero R
		return zero, err
	}
	// An empty result would delete the records it leaves out.
	if !loaded {
		return out, fmt.Errorf("collection %s: middleware reported success for a %s read that did not succeed", o.Namespace, call.Op)
	}
	return out, nil
}
