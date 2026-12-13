package collection

import (
	"context"
	"fmt"
	"io/fs"
	"slices"

	rpchttp "github.com/flanksource/clicky/rpc/http"
)

// ResourceOperation names the action a ResourceOptions authorization hook checks.
type ResourceOperation string

const (
	ResourceList    ResourceOperation = "list"
	ResourceLookup  ResourceOperation = "lookup"
	ResourceCounts  ResourceOperation = "counts"
	ResourceChanges ResourceOperation = "changes"
	ResourceInspect ResourceOperation = "inspect"
	ResourcePut     ResourceOperation = "put"
	ResourceUpdate  ResourceOperation = "update"
	ResourceDelete  ResourceOperation = "delete"
	ResourceMove    ResourceOperation = "move"
	ResourceRefresh ResourceOperation = "refresh"
	ResourceTouch   ResourceOperation = "touch"
)

type resourceAccess[T any] struct {
	scopes   []string
	visible  func(T) bool
	project  func(T) T
	revision string
}

func (c *Collection[T]) bindResource(ctx context.Context, opts ResourceOptions[T], op ResourceOperation) (resourceAccess[T], error) {
	defer rpchttp.TrackUnmeasured(ctx, "cache.access")()
	var access resourceAccess[T]
	if opts.Authorize != nil {
		if err := opts.Authorize(ctx, op); err != nil {
			return access, err
		}
	}
	if opts.Scopes == nil && c.opts.Partitioned {
		return access, fmt.Errorf("collection %s: partition access requires a scope resolver: %w", c.opts.Namespace, fs.ErrPermission)
	}
	if opts.Scopes != nil {
		scopes, err := opts.Scopes(ctx)
		if err != nil {
			return access, err
		}
		access.scopes = append([]string{}, scopes...)
		slices.Sort(access.scopes)
		access.scopes = slices.Compact(access.scopes)
	}
	visible, err := resourceVisibility(ctx, opts)
	if err != nil {
		return access, err
	}
	access.visible = visible
	if opts.Project != nil && (op == ResourceList || op == ResourceLookup || op == ResourceUpdate) {
		access.project, err = opts.Project(ctx)
	}
	if opts.AuthorizationRevision != nil && op == ResourceChanges {
		access.revision, err = opts.AuthorizationRevision(ctx)
	}
	return access, err
}

func resourceVisibility[T any](ctx context.Context, opts ResourceOptions[T]) (func(T) bool, error) {
	var visible, match func(T) bool
	var err error
	if opts.Visible != nil {
		if visible, err = opts.Visible(ctx); err != nil {
			return nil, err
		}
	}
	if opts.Match != nil {
		if match, err = opts.Match(ctx); err != nil {
			return nil, err
		}
	}
	return allVisible(visible, match), nil
}

func allVisible[T any](a, b func(T) bool) func(T) bool {
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	default:
		return func(value T) bool { return a(value) && b(value) }
	}
}

func (a resourceAccess[T]) allows(scope string) bool {
	return a.scopes == nil || slices.Contains(a.scopes, scope)
}

func (a resourceAccess[T]) query(q Query[T]) Query[T] {
	if q.Scopes == nil {
		q.Scopes = a.scopes
	} else if a.scopes != nil {
		q.Scopes = slices.DeleteFunc(append([]string{}, q.Scopes...), func(scope string) bool {
			return !a.allows(scope)
		})
	}
	q.Match = allVisible(a.visible, q.Match)
	return q
}

func (a resourceAccess[T]) writeKey(k Key) error {
	if !a.allows(k.Scope) {
		return fs.ErrPermission
	}
	return nil
}

func (c *Collection[T]) accessGet(ctx context.Context, access resourceAccess[T], k Key) (T, error) {
	var zero T
	if !access.allows(k.Scope) {
		return zero, ErrNotFound
	}
	value, err := c.get(ctx, k)
	if err != nil {
		return zero, err
	}
	if access.visible != nil && !access.visible(value) {
		return zero, ErrNotFound
	}
	c.touchRead(k)
	if access.project != nil {
		defer rpchttp.TrackUnmeasured(ctx, "cache.project")()
		value = access.project(value)
	}
	return value, nil
}

// Access scopes collection operations to the caller of each operation.
// Collection methods provide system access and should be used by trusted code.
type Access[T any] struct {
	c    *Collection[T]
	opts ResourceOptions[T]
}

func (c *Collection[T]) Access(opts ResourceOptions[T]) Access[T] {
	return Access[T]{c: c, opts: opts}
}

func (a Access[T]) Get(ctx context.Context, k Key) (T, error) {
	access, err := a.c.bindResource(ctx, a.opts, ResourceLookup)
	if err != nil {
		var zero T
		return zero, err
	}
	if access.allows(k.Scope) {
		if err := a.c.awaitReplication(ctx, []string{k.Scope}); err != nil {
			var zero T
			return zero, err
		}
	}
	return a.c.accessGet(ctx, access, k)
}

func (a Access[T]) Query(ctx context.Context, q Query[T]) (Page[T], error) {
	access, err := a.c.bindResource(ctx, a.opts, ResourceList)
	if err != nil {
		return Page[T]{}, err
	}
	q = access.query(q)
	if err := a.c.awaitReplication(ctx, q.Scopes); err != nil {
		return Page[T]{}, err
	}
	page, err := a.c.Query(ctx, q)
	if err == nil && access.project != nil {
		for i, value := range page.Items {
			page.Items[i] = access.project(value)
		}
	}
	return page, err
}

func (a Access[T]) Counts(ctx context.Context, q Query[T], index string) (map[string]int, error) {
	access, err := a.c.bindResource(ctx, a.opts, ResourceCounts)
	if err != nil {
		return nil, err
	}
	q = access.query(q)
	if err := a.c.awaitReplication(ctx, q.Scopes); err != nil {
		return nil, err
	}
	return a.c.Counts(ctx, q, index)
}

func (a Access[T]) Put(ctx context.Context, value T) error {
	access, err := a.c.bindResource(ctx, a.opts, ResourcePut)
	if err != nil {
		return err
	}
	k, err := a.c.keyOf(value)
	if err != nil {
		return err
	}
	if err := access.writeKey(k); err != nil {
		return err
	}
	if access.visible == nil {
		return a.c.Put(ctx, value)
	}
	return a.c.putVisible(ctx, k, value, access.visible)
}

func (c *Collection[T]) putVisible(ctx context.Context, k Key, value T, visible func(T) bool) error {
	if !visible(value) {
		return fs.ErrPermission
	}
	return c.retry(ctx, k, func() (bool, error) {
		current, err := c.readL2(ctx, k)
		if err != nil {
			return false, err
		}
		previous := current.revision
		if current.found {
			if !visible(current.value) {
				return false, ErrNotFound
			}
		} else {
			previous, err = c.revisionL2(ctx, k)
			if err != nil {
				return false, err
			}
		}
		out, err := c.writeL2(ctx, mutation[T]{key: k, value: &value, previous: previous, requireAbsent: !current.found})
		if err != nil || !out.ok {
			return out.ok, err
		}
		c.rankWritten(k, value)
		return true, c.observe(ctx, k, stored[T]{value: value, found: true, revision: out.revision, size: out.size}, true)
	})
}

func (a Access[T]) Update(ctx context.Context, k Key, change func(*T) error) (T, error) {
	var zero T
	access, err := a.c.bindResource(ctx, a.opts, ResourceUpdate)
	if err != nil {
		return zero, err
	}
	if err := access.writeKey(k); err != nil {
		return zero, err
	}
	if access.visible != nil {
		apply := change
		change = func(value *T) error {
			if !access.visible(*value) {
				return ErrNotFound
			}
			if err := apply(value); err != nil {
				return err
			}
			if !access.visible(*value) {
				return fs.ErrPermission
			}
			return nil
		}
	}
	value, err := a.c.Update(ctx, k, change)
	if err == nil && access.project != nil {
		value = access.project(value)
	}
	return value, err
}

func (a Access[T]) Delete(ctx context.Context, k Key) error {
	access, err := a.c.bindResource(ctx, a.opts, ResourceDelete)
	if err != nil {
		return err
	}
	if err := access.writeKey(k); err != nil {
		return err
	}
	return a.c.delete(ctx, k, access.visible)
}

func (a Access[T]) Move(ctx context.Context, from Key, value T) error {
	access, err := a.c.bindResource(ctx, a.opts, ResourceMove)
	if err != nil {
		return err
	}
	to, err := a.c.keyOf(value)
	if err != nil {
		return err
	}
	if !access.allows(from.Scope) || !access.allows(to.Scope) || (access.visible != nil && !access.visible(value)) {
		return fs.ErrPermission
	}
	return a.c.move(ctx, from, to, value, access.visible)
}

func (a Access[T]) Refresh(ctx context.Context, keys ...Key) error {
	if err := a.checkKeys(ctx, ResourceRefresh, keys); err != nil {
		return err
	}
	return a.c.Refresh(ctx, keys...)
}

func (a Access[T]) Touch(ctx context.Context, keys ...Key) error {
	if err := a.checkKeys(ctx, ResourceTouch, keys); err != nil {
		return err
	}
	return a.c.Touch(ctx, keys...)
}

func (a Access[T]) checkKeys(ctx context.Context, op ResourceOperation, keys []Key) error {
	access, err := a.c.bindResource(ctx, a.opts, op)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if err := access.writeKey(k); err != nil {
			return err
		}
	}
	if access.visible == nil || len(keys) == 0 {
		return nil
	}
	if err := a.c.awaitReplication(ctx, access.scopes); err != nil {
		return err
	}
	for _, k := range keys {
		if _, err := a.c.accessGet(ctx, access, k); err != nil {
			return err
		}
	}
	return nil
}
