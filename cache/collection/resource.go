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
		Rows: func(ctx context.Context) (iter.Seq2[T, error], error) {
			scopes, match, err := opts.bind(ctx)
			if err != nil {
				return nil, err
			}
			page, err := c.Query(ctx, Query[T]{Scopes: scopes, Match: match, Desc: true})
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
		Changes: func(ctx context.Context) (cache.ChangeFeed, error) {
			feed := c.Changes()
			if opts.Scopes == nil {
				return feed, nil
			}
			scopes, err := opts.Scopes(ctx)
			if err != nil {
				return cache.ChangeFeed{}, err
			}
			feed.Allow = func(_ context.Context, change cache.Change) (bool, error) {
				k, err := parseChangeKey(change.Key)
				if err != nil {
					return false, err
				}
				return slices.Contains(scopes, k.Scope), nil
			}
			return feed, nil
		},
	}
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
