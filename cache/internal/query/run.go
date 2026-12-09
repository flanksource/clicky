package query

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"iter"
	"slices"
)

type queryRow struct {
	data map[string]any
	keys []sortValue
}

type Result struct {
	Rows   []map[string]any
	Offset int
	Total  int
}

func (q Query) Run(ctx context.Context, data iter.Seq2[json.RawMessage, error]) (Result, error) {
	result := Result{Offset: q.offset, Rows: make([]map[string]any, 0)}
	var ordered []queryRow
	for raw, err := range data {
		if err != nil {
			return Result{}, err
		}
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		var row map[string]any
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&row); err != nil || row == nil {
			return Result{}, fmt.Errorf("cache row must be a JSON object")
		}
		m, err := matchGroup(row, q.filters, false)
		if err != nil {
			return Result{}, err
		}
		if m != yes {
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

func (q Query) sortRow(row map[string]any) (queryRow, error) {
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

func (q Query) project(row map[string]any) map[string]any {
	if q.columns == nil {
		return row
	}
	result := make(map[string]any, len(q.columns))
	for _, col := range q.columns {
		result[col.alias] = row[col.name]
	}
	return result
}
