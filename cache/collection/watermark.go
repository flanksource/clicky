package collection

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/flanksource/clicky/cache"
)

// watermark is what a scope's {ns}:refresh:<scope>:watermark holds: when its
// last full scan started, and the coverage the last seeding scan proved.
type watermark struct {
	// At is when the last full scan started, in unix milliseconds.
	At int64 `json:"at"`
	// Seed is what the last seeding scan proved about the scope's ranks; nil
	// when no seed recorded it.
	Seed *seedCoverage `json:"seed,omitempty"`
}

// seedCoverage is what one seeding scan proved about a scope's ranks: every
// record whose ref is at or after Since (MinInt64: every record) is ranked,
// and, when the scan returned its full Limit (Capped), only those at or above
// Floor, the lowest ref it returned plus one. Schema is the index set's hash
// the ranks were taken under.
type seedCoverage struct {
	Schema string `json:"schema"`
	Since  int64  `json:"since"`
	Limit  int    `json:"limit,omitempty"`
	Capped bool   `json:"capped,omitempty"`
	Floor  int64  `json:"floor,omitempty"`
}

// floor is the lowest last_ref at and above which the seed proved the ranks
// complete.
func (s seedCoverage) floor() int64 {
	if s.Capped {
		return max(s.Since, s.Floor)
	}
	return s.Since
}

// covers reports whether the seed proved every record p keeps at now: a
// capped seed its top Limit records, which hold p's Count highest-ranked when
// Count is at most Limit, whatever p's Since; an uncapped one every record
// inside its window, which must start at or before p's.
func (s seedCoverage) covers(p Prewarm, now time.Time) bool {
	if s.Capped {
		return p.Count > 0 && p.Count <= s.Limit
	}
	return s.Since <= p.sinceFloor(now)
}

// proof is the seed coverage the watermark records under schema; nil when it
// records none, or one taken under other index declarations.
func (m watermark) proof(schema string) *seedCoverage {
	if m.Seed == nil || m.Seed.Schema != schema {
		return nil
	}
	return m.Seed
}

// seedCoverageOf is what a seeding scan started with since (zero: every
// record) under p proved, from the rows it returned.
func (c *Collection[T]) seedCoverageOf(p Prewarm, since time.Time, rows []T) seedCoverage {
	s := seedCoverage{Schema: c.indexes.hash, Since: math.MinInt64, Limit: p.Count}
	if !since.IsZero() {
		s.Since = since.UnixMilli()
	}
	if p.Count > 0 && len(rows) >= p.Count {
		s.Capped, s.Floor = true, math.MaxInt64
		for _, row := range rows {
			s.Floor = min(s.Floor, c.refAt(row)+1)
		}
	}
	return s
}

// readWatermark reads the scope's watermark; found is false when it has none.
// A plain integer is the scan start a watermark held before it recorded the
// seed's coverage: it proves no coverage.
func (c *Collection[T]) readWatermark(ctx context.Context, scope string) (watermark, bool, error) {
	raw, err := c.opts.Store.Get(ctx, c.watermarkKey(scope))
	switch {
	case errors.Is(err, cache.ErrKeyNotFound):
		return watermark{}, false, nil
	case err != nil:
		return watermark{}, false, fmt.Errorf("collection %s: read refresh watermark of %q: %w", c.opts.Namespace, scope, err)
	}
	if millis, err := strconv.ParseInt(string(raw), 10, 64); err == nil {
		return watermark{At: millis}, true, nil
	}
	var m watermark
	if err := json.Unmarshal(raw, &m); err != nil {
		return watermark{}, false, fmt.Errorf("collection %s: refresh watermark of %q is %q: %w", c.opts.Namespace, scope, raw, err)
	}
	return m, true, nil
}

// refreshSince is when the scope's last full scan started; without a
// watermark, the start of the prewarm window (zero without Since).
func (c *Collection[T]) refreshSince(ctx context.Context, scope string) (watermark, time.Time, error) {
	m, found, err := c.readWatermark(ctx, scope)
	switch {
	case err != nil:
		return watermark{}, time.Time{}, err
	case found:
		return m, time.UnixMilli(m.At), nil
	case c.opts.Prewarm.Since > 0:
		return m, c.now().Add(-c.opts.Prewarm.Since), nil
	}
	return m, time.Time{}, nil
}

// seedProof is the coverage a seeding scan of the scope proved, in any
// process, under this index schema; nil when none did. DropScope deletes it.
func (c *Collection[T]) seedProof(ctx context.Context, scope string) (*seedCoverage, error) {
	m, _, err := c.readWatermark(ctx, scope)
	if err != nil {
		return nil, err
	}
	return m.proof(c.indexes.hash), nil
}

func (c *Collection[T]) writeWatermark(ctx context.Context, scope string, m watermark) error {
	raw, err := json.Marshal(m)
	if err != nil {
		return fmt.Errorf("collection %s: encode refresh watermark of %q: %w", c.opts.Namespace, scope, err)
	}
	if err := c.opts.Store.Set(ctx, c.watermarkKey(scope), raw, c.opts.TTL); err != nil {
		return fmt.Errorf("collection %s: write refresh watermark of %q: %w", c.opts.Namespace, scope, err)
	}
	return nil
}
