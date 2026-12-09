package query

import (
	"context"
	"iter"
	"reflect"
	"slices"
)

type queryRow struct {
	data row
	keys []sortValue
}

type Result struct {
	Rows   []any
	Offset int
	Total  int
}

func Run[T any](ctx context.Context, q Query, data iter.Seq2[T, error]) (Result, error) {
	result := Result{Offset: q.offset, Rows: make([]any, 0)}
	plans := make(map[reflect.Type]rowPlan)
	activation := filterActivation{filters: q.filters, dateBounds: q.dateBounds}
	var ordered []queryRow
	for value, err := range data {
		if err != nil {
			return Result{}, err
		}
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		row, err := readRow(value, plans)
		if err != nil {
			return Result{}, err
		}
		m, err := activation.match(row)
		if err != nil {
			return Result{}, err
		}
		if !m {
			continue
		}
		if len(q.order) > 0 && q.limit > 0 {
			value, err := q.sortRow(row)
			if err != nil {
				return Result{}, err
			}
			ordered = append(ordered, value)
		} else if result.Total >= q.offset && len(result.Rows) < q.limit {
			result.Rows = append(result.Rows, q.project(row))
		}
		result.Total++
	}
	if len(ordered) > q.offset {
		slices.SortStableFunc(ordered, q.compareRows)
		for _, row := range ordered[q.offset:][:min(q.limit, len(ordered)-q.offset)] {
			result.Rows = append(result.Rows, q.project(row.data))
		}
	}
	return result, ctx.Err()
}

func (q Query) sortRow(row row) (queryRow, error) {
	result := queryRow{data: row, keys: make([]sortValue, len(q.order))}
	for i, order := range q.order {
		key, err := sortField(row, order.field)
		if err != nil {
			return queryRow{}, err
		}
		result.keys[i] = key
	}
	return result, nil
}

func (q Query) compareRows(a, b queryRow) int {
	for i, order := range q.order {
		if cmp := order.compare(a.keys[i], b.keys[i]); cmp != 0 {
			return cmp
		}
	}
	return 0
}

func (q Query) project(row row) any {
	if q.columns == nil {
		return row.original
	}
	result := make(map[string]any, len(q.columns))
	for _, col := range q.columns {
		result[col.alias] = row.field(col.name)
	}
	return result
}
