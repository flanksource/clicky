package registry

import (
	"context"
	"fmt"
	"iter"
	"reflect"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/internal/query"
	rpchttp "github.com/flanksource/clicky/rpc/http"
)

// RowsFunc yields the rows the caller in ctx may read, for the registry to
// filter, order and page by the query req describes. It authorizes: return
// an error wrapping fs.ErrPermission to answer 403.
type RowsFunc[T any] func(ctx context.Context, req Request) (iter.Seq2[T, error], error)

// Request is what a query requires of a resource's rows, for a source that
// can read fewer rows than all of them. The registry still applies the whole
// query to the rows yielded, so a source may yield more.
type Request struct{ q query.Query }

// Since is the latest lower bound the query's filters require of field on
// every row, from a gt or gte timestamp or date math joined by and alone; zero
// when they require none.
func (r Request) Since(field string) time.Time { return r.q.Since(field) }

// LookupFunc returns the row id names. Return an error wrapping
// fs.ErrNotExist to answer 404, and for a row the caller may not read, so a
// lookup does not reveal what the rows hide.
type LookupFunc[T any] func(ctx context.Context, id string) (T, error)

// ChangesFunc binds the caller in ctx to the change feed it may follow.
type ChangesFunc func(ctx context.Context) (cache.ChangeFeed, error)

// Source supplies a resource's operations at once, as an adapter such as
// collection.Collection.Resource builds them. Nil fields are not served.
type Source[T any] struct {
	Inspect InspectFunc
	Rows    RowsFunc[T]
	Lookup  LookupFunc[T]
	Changes ChangesFunc
}

// ResourceBuilder registers a cache resource fluently, the way
// entity.EntityBuilder registers an entity:
//
//	registry.NewResource[Repo]("repos").Rows(listRepos).Changes(repoChanges).Register()
type ResourceBuilder[T any] struct {
	inspect InspectFunc
	name    string
	rows    RowsFunc[T]
	lookup  LookupFunc[T]
	changes ChangesFunc
}

// Resource is a built resource, ready for Registry.Add.
type Resource struct{ r *resource }

// Info describes the resource.
func (r Resource) Info() ResourceInfo { return r.r.info }

type resource struct {
	inspect InspectFunc
	info    ResourceInfo
	rows    func(context.Context, query.Query) (query.Result, error)
	lookup  func(context.Context, string) (any, error)
	changes ChangesFunc
}

// NewResource starts the registration of the resource served at
// {prefix}/{name}. The name matches [a-zA-Z_][a-zA-Z0-9_-]*.
func NewResource[T any](name string) *ResourceBuilder[T] {
	return &ResourceBuilder[T]{name: name}
}

// Rows sets the resource's rows. Every resource needs them.
func (b *ResourceBuilder[T]) Rows(fn RowsFunc[T]) *ResourceBuilder[T] {
	b.rows = fn
	return b
}

// Lookup serves GET {prefix}/{name}/{id}.
func (b *ResourceBuilder[T]) Lookup(fn LookupFunc[T]) *ResourceBuilder[T] {
	b.lookup = fn
	return b
}

// Changes serves GET {prefix}/{name}/changes.
func (b *ResourceBuilder[T]) Changes(fn ChangesFunc) *ResourceBuilder[T] {
	b.changes = fn
	return b
}

// From sets every operation src supplies.
func (b *ResourceBuilder[T]) From(src Source[T]) *ResourceBuilder[T] {
	if src.Inspect != nil {
		b.inspect = src.Inspect
	}
	if src.Rows != nil {
		b.rows = src.Rows
	}
	if src.Lookup != nil {
		b.lookup = src.Lookup
	}
	if src.Changes != nil {
		b.changes = src.Changes
	}
	return b
}

// Build validates the resource without registering it.
func (b *ResourceBuilder[T]) Build() (Resource, error) {
	if !resourceName.MatchString(b.name) {
		return Resource{}, fmt.Errorf("cache resource name %q must match %s", b.name, resourceName)
	}
	if b.rows == nil {
		return Resource{}, fmt.Errorf("cache resource %q has no rows", b.name)
	}
	name, rows := b.name, b.rows
	res := &resource{
		inspect: b.inspect,
		info:    ResourceInfo{Name: name, Type: reflect.TypeFor[T](), Lookup: b.lookup != nil, Changes: b.changes != nil},
		rows: func(ctx context.Context, q query.Query) (query.Result, error) {
			stopRows := rpchttp.TrackUnmeasured(ctx, "query.rows")
			seq, err := rows(ctx, Request{q: q})
			stopRows()
			if err != nil {
				return query.Result{}, err
			}
			if seq == nil {
				return query.Result{}, fmt.Errorf("cache resource %q returned a nil row iterator", name)
			}
			defer rpchttp.TrackUnmeasured(ctx, "query.evaluate")()
			return query.Run(ctx, q, seq)
		},
		changes: b.changes,
	}
	if lookup := b.lookup; lookup != nil {
		res.lookup = func(ctx context.Context, id string) (any, error) { return lookup(ctx, id) }
	}
	return Resource{r: res}, nil
}

// RegisterIn builds the resource and adds it to r.
func (b *ResourceBuilder[T]) RegisterIn(r *Registry) error {
	res, err := b.Build()
	if err != nil {
		return err
	}
	return r.Add(res)
}

// Register builds the resource and adds it to Default.
func (b *ResourceBuilder[T]) Register() error {
	return b.RegisterIn(Default)
}
