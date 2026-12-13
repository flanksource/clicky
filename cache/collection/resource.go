package collection

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"strings"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/registry"
	rpchttp "github.com/flanksource/clicky/rpc/http"
)

// ResourceOptions bind a collection to the caller of a registry resource.
type ResourceOptions[T any] struct {
	// Authorize enforces operation-level access before resolving scopes.
	Authorize func(ctx context.Context, operation ResourceOperation) error
	// Scopes resolves the allowed scopes. An absent resolver is allowed
	// only for unpartitioned collections. A resolver returning nil grants none.
	Scopes func(ctx context.Context) ([]string, error)
	// Visible resolves an optional predicate over the caller's allowed rows.
	Visible func(ctx context.Context) (func(T) bool, error)
	// Project resolves an optional projection of rows returned to the caller.
	// It must preserve identity and ordering fields, including the ref.
	Project func(ctx context.Context) (func(T) T, error)
	// AuthorizationRevision identifies changes to the caller's feed policy
	// within the same set of scopes.
	AuthorizationRevision func(ctx context.Context) (string, error)
	// Match narrows the records the caller in ctx sees.
	Match func(ctx context.Context) (func(T) bool, error)
}

// Resource serves c as a registry resource:
//
//	registry.NewResource[Run]("runs").From(runs.Resource(collection.ResourceOptions[Run]{Scopes: envs})).Register()
//
// Rows are the caller's records, highest sort first, for the registry to
// filter and page. A lookup id is a record's change key, scope/id with each
// part query-escaped as Changes reports it, or a bare id in the empty scope;
// a record the caller may not read is not found. The change feed drops
// changes to scopes the caller may not read.
func (c *Collection[T]) Resource(opts ResourceOptions[T]) registry.Source[T] {
	return registry.Source[T]{
		Inspect: func(ctx context.Context) ([]registry.ScopeStats, error) {
			return c.inspect(ctx, opts)
		},
		Rows: func(ctx context.Context, req registry.Request) (iter.Seq2[T, error], error) {
			access, err := c.bindResource(ctx, opts, ResourceList)
			if err != nil {
				return nil, err
			}
			q := Query[T]{Scopes: access.scopes, Match: access.visible, Desc: true}
			if field := c.sinceField(); field != "" {
				q.Since = req.Since(field)
			}
			if err := c.awaitReplication(ctx, q.Scopes); err != nil {
				return nil, err
			}
			page, err := c.Query(ctx, q)
			if err != nil {
				return nil, err
			}
			if access.project != nil {
				stop := rpchttp.TrackUnmeasured(ctx, "cache.project")
				for i, item := range page.Items {
					page.Items[i] = access.project(item)
				}
				stop()
			}
			return func(yield func(T, error) bool) {
				for _, item := range page.Items {
					if !yield(item, nil) {
						return
					}
				}
			}, nil
		},
		Lookup: func(ctx context.Context, id string) (T, error) {
			var zero T
			access, err := c.bindResource(ctx, opts, ResourceLookup)
			if err != nil {
				return zero, err
			}
			k := Key{ID: id}
			if strings.Contains(id, "/") {
				parsed, err := parseChangeKey(id)
				if err != nil {
					return zero, fmt.Errorf("%w: %w", fs.ErrNotExist, err)
				}
				k = parsed
			}
			if access.allows(k.Scope) {
				if err := c.awaitReplication(ctx, []string{k.Scope}); err != nil {
					return zero, err
				}
			}
			item, err := c.accessGet(ctx, access, k)
			if errors.Is(err, ErrNotFound) {
				return zero, fmt.Errorf("%w: %w", fs.ErrNotExist, err)
			}
			return item, err
		},
		Changes: func(ctx context.Context) (cache.ChangeFeed, error) { return c.resourceChanges(ctx, opts) },
	}
}

// sinceField is the row field whose lower bound in a request becomes the
// query's Since, so a request bounded inside L0 is answered from it: the
// expiry anchor, or a sort index that is the ref time. "" without either.
func (c *Collection[T]) sinceField() string {
	switch {
	case c.indexes.anchor != nil:
		return c.indexes.anchor.name
	case c.indexes.sortIsRef():
		return c.indexes.sort.Name
	}
	return ""
}

// removedPerRecord keeps a resource feed to added, updated and removed: a
// DropScope batch becomes one removed change per record it names, and the
// event naming the scope alone becomes none, since the batches before it
// named every record. Every other change passes as it is.
func removedPerRecord(_ context.Context, change cache.Change) ([]cache.Change, error) {
	if change.Kind != cache.Dropped {
		return []cache.Change{change}, nil
	}
	scope, ids, err := parseIDs(change.Key)
	if err != nil {
		return nil, err
	}
	removed := make([]cache.Change, len(ids))
	for i, id := range ids {
		removed[i] = cache.Change{Kind: cache.Removed, Key: changeKey(Key{Scope: scope, ID: id}), At: change.At}
	}
	return removed, nil
}
