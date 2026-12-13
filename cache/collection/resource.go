package collection

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"slices"
	"strings"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/registry"
)

// ResourceOptions bind a collection to the caller of a registry resource.
type ResourceOptions[T any] struct {
	// Scopes are the scopes the caller in ctx may read; nil reads every
	// scope. It is the place to authorize.
	Scopes func(ctx context.Context) ([]string, error)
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
			scopes, match, err := opts.bind(ctx)
			if err != nil {
				return nil, err
			}
			q := Query[T]{Scopes: scopes, Match: match, Desc: true}
			if field := c.sinceField(); field != "" {
				q.Since = req.Since(field)
			}
			page, err := c.Query(ctx, q)
			if err != nil {
				return nil, err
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
			k := Key{ID: id}
			if strings.Contains(id, "/") {
				parsed, err := parseChangeKey(id)
				if err != nil {
					return zero, fmt.Errorf("%w: %w", fs.ErrNotExist, err)
				}
				k = parsed
			}
			scopes, match, err := opts.bind(ctx)
			if err != nil {
				return zero, err
			}
			if scopes != nil && !slices.Contains(scopes, k.Scope) {
				return zero, fmt.Errorf("collection %s: %s: %w", c.opts.Namespace, id, fs.ErrNotExist)
			}
			item, err := c.Get(ctx, k)
			if errors.Is(err, ErrNotFound) {
				return zero, fmt.Errorf("%w: %w", fs.ErrNotExist, err)
			}
			if err != nil {
				return zero, err
			}
			if match != nil && !match(item) {
				return zero, fmt.Errorf("collection %s: %s: %w", c.opts.Namespace, id, fs.ErrNotExist)
			}
			return item, nil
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

// resourceChanges is the change feed a caller of Resource follows: the
// changes to the scopes it may read, without access touches.
func (c *Collection[T]) resourceChanges(ctx context.Context, opts ResourceOptions[T]) (cache.ChangeFeed, error) {
	feed := c.Changes()
	var scopes []string
	if opts.Scopes != nil {
		var err error
		if scopes, err = opts.Scopes(ctx); err != nil {
			return cache.ChangeFeed{}, err
		}
	}
	feed.Allow = func(_ context.Context, change cache.Change) (bool, error) {
		if change.Kind == cache.Touched {
			return false, nil
		}
		if opts.Scopes == nil {
			return true, nil
		}
		k, err := parseChangeKey(change.Key)
		if err != nil {
			return false, err
		}
		return slices.Contains(scopes, k.Scope), nil
	}
	feed.Expand = removedPerRecord
	return feed, nil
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

func (o ResourceOptions[T]) bind(ctx context.Context) ([]string, func(T) bool, error) {
	var scopes []string
	if o.Scopes != nil {
		var err error
		if scopes, err = o.Scopes(ctx); err != nil {
			return nil, nil, err
		}
		if scopes == nil {
			scopes = []string{}
		}
	}
	if o.Match == nil {
		return scopes, nil, nil
	}
	match, err := o.Match(ctx)
	return scopes, match, err
}
