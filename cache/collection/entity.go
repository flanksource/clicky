package collection

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"github.com/flanksource/clicky/api"
	"github.com/flanksource/clicky/entity"
)

// Binding lists a collection as a clicky entity whose list options type is
// O. Every entity.MultiFilter field of O filters the index its `index:` tag
// names, else the index named by its `flag:` tag; int fields flagged "limit"
// and "offset" page; an embedded entity.SortOptions orders by the
// collection's sort index (Direction "asc" reverses the default).
type Binding[T, O any] struct {
	// Scopes are the scopes a caller may read, from its context and options;
	// nil reads every scope. It is the place to authorize.
	Scopes func(ctx context.Context, opts O) ([]string, error)
	// Match narrows by what no index covers, such as free text.
	Match func(opts O) func(T) bool
	// Ascending orders oldest first when opts names no direction.
	Ascending bool
}

type boundField struct {
	path  []int
	index string
	flag  string
}

type binding[T, O any] struct {
	Binding[T, O]
	c       *Collection[T]
	filters []boundField
	limit   []int
	offset  []int
	sort    []int
}

// List returns the entity list function for c, to pass to
// entity.EntityBuilder.ListPagedWithContext. A filter field naming no index is
// an error here, not a silent scan.
func List[T, O any](c *Collection[T], b Binding[T, O]) (func(context.Context, O) (entity.PagedResult[T], error), error) {
	bound, err := bind(c, b)
	if err != nil {
		return nil, err
	}
	return bound.list, nil
}

func bind[T, O any](c *Collection[T], b Binding[T, O]) (*binding[T, O], error) {
	out := &binding[T, O]{Binding: b, c: c}
	t := reflect.TypeFor[O]()
	if t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("collection %s: list options %s must be a struct", c.opts.Namespace, t)
	}
	err := walkFields(t, nil, func(field reflect.StructField, path []int) (bool, error) {
		flag, _, _ := strings.Cut(field.Tag.Get("flag"), ",")
		switch {
		case field.Type == reflect.TypeFor[entity.SortOptions]():
			out.sort = path
		case field.Type == reflect.TypeFor[entity.MultiFilter]():
			index := field.Tag.Get(indexTag)
			if index == "" {
				index = flag
			}
			if !c.indexes.has(index) {
				return true, fmt.Errorf("collection %s: filter %s of %s names no index (%q)", c.opts.Namespace, field.Name, t, index)
			}
			out.filters = append(out.filters, boundField{path: path, index: index, flag: flag})
		case flag == "limit" && field.Type.Kind() == reflect.Int:
			out.limit = path
		case flag == "offset" && field.Type.Kind() == reflect.Int:
			out.offset = path
		default:
			return false, nil
		}
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// query is the collection query opts select, without the paging.
func (b *binding[T, O]) query(ctx context.Context, opts O) (Query[T], error) {
	v := reflect.ValueOf(opts)
	q := Query[T]{Filters: map[string][]string{}, Desc: !b.Ascending}
	for _, f := range b.filters {
		if values := v.FieldByIndex(f.path).Interface().(entity.MultiFilter); len(values) != 0 {
			q.Filters[f.index] = append(q.Filters[f.index], values...)
		}
	}
	if b.sort != nil {
		switch v.FieldByIndex(b.sort).Interface().(entity.SortOptions).Direction {
		case entity.SortDirectionAsc:
			q.Desc = false
		case entity.SortDirectionDesc:
			q.Desc = true
		}
	}
	if b.Match != nil {
		q.Match = b.Match(opts)
	}
	if b.Scopes != nil {
		scopes, err := b.Scopes(ctx, opts)
		if err != nil {
			return Query[T]{}, err
		}
		q.Scopes = append([]string{}, scopes...)
	}
	return q, nil
}

func (b *binding[T, O]) list(ctx context.Context, opts O) (entity.PagedResult[T], error) {
	q, err := b.query(ctx, opts)
	if err != nil {
		return entity.PagedResult[T]{}, err
	}
	v := reflect.ValueOf(opts)
	if b.limit != nil {
		q.Limit = int(v.FieldByIndex(b.limit).Int())
	}
	if b.offset != nil {
		q.Offset = int(v.FieldByIndex(b.offset).Int())
	}
	if q.Limit < 0 || q.Offset < 0 {
		return entity.PagedResult[T]{}, entity.NewStatusError(http.StatusBadRequest, "invalid_page", "limit and offset cannot be negative")
	}
	page, err := b.c.Query(ctx, q)
	if err != nil {
		return entity.PagedResult[T]{}, err
	}
	return entity.NewPagedResult(page.Items, q.Limit, q.Offset, int64(page.Total)), nil
}

// Filters returns an entity.Filter for every filter field of O, whose options
// are its index's values with how many records each selects under the other
// filters, so a dropdown never lists an empty choice.
func Filters[T, O any](c *Collection[T], b Binding[T, O]) ([]entity.Filter[O], error) {
	bound, err := bind(c, b)
	if err != nil {
		return nil, err
	}
	out := make([]entity.Filter[O], 0, len(bound.filters))
	for _, f := range bound.filters {
		out = append(out, indexFilter[T, O]{binding: bound, field: f})
	}
	return out, nil
}

type indexFilter[T, O any] struct {
	binding *binding[T, O]
	field   boundField
}

func (f indexFilter[T, O]) Key() string   { return f.field.flag }
func (f indexFilter[T, O]) Label() string { return f.field.flag }

// Lookup labels the selected values as themselves.
func (f indexFilter[T, O]) Lookup(opts *O) (map[string]api.Textable, error) {
	out := map[string]api.Textable{}
	for _, value := range reflect.ValueOf(*opts).FieldByIndex(f.field.path).Interface().(entity.MultiFilter) {
		out[value] = api.Text{Content: strings.TrimPrefix(value, "!")}
	}
	return out, nil
}

// Options is LookupOptions without a request context. The lookup handler and
// completion prefer LookupOptions; a failure here panics rather than offering
// an empty, wrong set.
func (f indexFilter[T, O]) Options(opts O) map[string]api.Textable {
	options, err := f.LookupOptions(context.Background(), opts)
	if err != nil {
		panic(fmt.Sprintf("collection filter %s: %v", f.field.flag, err))
	}
	return options
}

// LookupOptions implements entity.FallibleFilter from the index's counts.
func (f indexFilter[T, O]) LookupOptions(ctx context.Context, opts O) (map[string]api.Textable, error) {
	q, err := f.binding.query(ctx, opts)
	if err != nil {
		return nil, err
	}
	counts, err := f.binding.c.Counts(ctx, q, f.field.index)
	if err != nil {
		return nil, err
	}
	out := make(map[string]api.Textable, len(counts))
	for value, n := range counts {
		out[value] = api.Text{Content: fmt.Sprintf("%s (%d)", value, n)}
	}
	return out, nil
}
