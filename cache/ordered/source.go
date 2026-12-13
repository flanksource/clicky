// Package ordered reads immutable records from a partitioned ordered source.
package ordered

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/flanksource/clicky/cache"
)

const MaxPageSize = 256

var (
	ErrGenerationChanged = errors.New("ordered source generation changed")
	ErrPageCursorExpired = errors.New("ordered page cursor expired")
)

// Cursor identifies a position by order, tie breaker, and stable record ID.
type Cursor struct {
	Order int64  `json:"order"`
	Tie   string `json:"tie,omitempty"`
	ID    string `json:"id"`
}

func (c Cursor) Compare(other Cursor) int {
	if order := cmp.Compare(c.Order, other.Order); order != 0 {
		return order
	}
	if tie := cmp.Compare(c.Tie, other.Tie); tie != 0 {
		return tie
	}
	return cmp.Compare(c.ID, other.ID)
}

type Record[T any] struct {
	Cursor   Cursor
	Revision string
	Value    T
}

// ReadRequest selects the nearest rows before or after an exclusive cursor.
// Without a cursor it selects the latest rows. All pages are in ascending order.
type ReadRequest struct {
	Partition  string
	Generation string
	Before     *Cursor
	After      *Cursor
	Limit      int
}

func (r ReadRequest) Validate() error {
	if r.Partition == "" || r.Limit < 1 || r.Limit > MaxPageSize {
		return fmt.Errorf("ordered read requires a partition and a limit between 1 and %d", MaxPageSize)
	}
	if r.Before != nil && r.After != nil {
		return fmt.Errorf("ordered read cannot specify both before and after")
	}
	if (r.Before != nil && r.Before.ID == "") || (r.After != nil && r.After.ID == "") {
		return fmt.Errorf("ordered read cursor requires a record ID")
	}
	return nil
}

// Page is one source generation. An empty generation with no rows represents
// an absent partition. Replay also fills the changelog fields.
type Page[T any] struct {
	Generation   string
	Rows         []Record[T]
	Total        int64
	TotalKnown   bool
	Updates      []Record[T]
	Changes      []cache.Change
	ChangeCursor string
	Reset        bool
}

// Source returns a bounded page from a single generation. Rows and values are
// immutable snapshots. The source may use Revision to identify value changes.
type Source[T any] interface {
	Read(context.Context, ReadRequest) (Page[T], error)
}

func (p Page[T]) validate(req ReadRequest) error {
	if req.Generation != "" && req.Generation != p.Generation {
		return fmt.Errorf("partition %q: %w", req.Partition, ErrGenerationChanged)
	}
	if len(p.Rows) > req.Limit || (p.Generation == "" && len(p.Rows) != 0) ||
		(p.TotalKnown && p.Total < int64(len(p.Rows))) {
		return fmt.Errorf("partition %q: invalid ordered page size or generation", req.Partition)
	}
	seen := make(map[string]struct{}, len(p.Rows))
	for i, row := range p.Rows {
		if _, duplicate := seen[row.Cursor.ID]; row.Cursor.ID == "" || duplicate {
			return fmt.Errorf("partition %q: missing or duplicate record ID %q", req.Partition, row.Cursor.ID)
		}
		seen[row.Cursor.ID] = struct{}{}
		if (i > 0 && p.Rows[i-1].Cursor.Compare(row.Cursor) >= 0) ||
			(req.Before != nil && row.Cursor.Compare(*req.Before) >= 0) ||
			(req.After != nil && row.Cursor.Compare(*req.After) <= 0) {
			return fmt.Errorf("partition %q: record %q is out of order or outside the requested bounds", req.Partition, row.Cursor.ID)
		}
	}
	return nil
}
