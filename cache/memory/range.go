package memory

import (
	"context"
	"iter"
	"strings"
)

// RangeRequest intersects a literal prefix with optional full-key bounds.
// Start is inclusive and End is exclusive. Empty fields leave that constraint open.
type RangeRequest struct {
	Prefix string
	Start  string
	End    string
}

// Range yields live entries in ascending bytewise key order. It takes a
// snapshot of the ordered key index when iteration starts and reads values as it
// visits each key. Concurrent writes may replace values or remove keys. Range
// reads leave Otter's admission and eviction policy untouched.
func (c *Cache[V]) Range(ctx context.Context, req RangeRequest) iter.Seq2[Entry[V], error] {
	return func(yield func(Entry[V], error) bool) {
		if err := ctx.Err(); err != nil {
			yield(Entry[V]{}, err)
			return
		}
		// Copy-on-write lets a caller mutate the store while consuming results.
		c.keys.mu.Lock()
		keys := c.keys.tree.Copy()
		c.keys.mu.Unlock()

		keys.Ascend(max(req.Start, req.Prefix), func(key string, _ uint64) bool {
			if !strings.HasPrefix(key, req.Prefix) || (req.End != "" && key >= req.End) {
				return false
			}
			if err := ctx.Err(); err != nil {
				yield(Entry[V]{}, err)
				return false
			}
			entry, ok := c.values.GetEntryQuietly(key)
			if !ok || !entry.Value.searchable {
				return true
			}
			return yield(Entry[V]{Key: key, Value: entry.Value.value, Found: true}, nil)
		})
	}
}
