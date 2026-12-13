package collection

import (
	"sync/atomic"
	"time"
)

// Hits counts how a scope's reads were answered since the collection opened.
type Hits struct {
	// L0, L1, L2 and Source count the Gets each tier served; Miss counts the
	// Gets that found no record anywhere.
	L0     int64 `json:"l0"`
	L1     int64 `json:"l1"`
	L2     int64 `json:"l2"`
	Source int64 `json:"source"`
	Miss   int64 `json:"miss"`
	// Ratio is the share of Gets served without the source: L0, L1 and L2
	// over every Get; 0 before any.
	Ratio float64 `json:"ratio"`
	// QueryL0 counts the queries L0 answered exactly, QueryPartial those it
	// answered with Page.Partial for want of a QuerySource, QuerySource those
	// the QuerySource answered, and QueryIndex those the resident indexes of a
	// collection without Prewarm answered.
	QueryL0      int64 `json:"queryL0"`
	QueryPartial int64 `json:"queryPartial"`
	QuerySource  int64 `json:"querySource"`
	QueryIndex   int64 `json:"queryIndex"`
}

// tier is what served a Get.
type tier uint8

const (
	tierL0 tier = iota
	tierL1
	tierL2
	tierSource
	tierMiss
)

// answer is what answered a Query.
type answer uint8

const (
	answeredL0 answer = iota
	answeredPartial
	answeredSource
	answeredIndex
)

// hitCounters are one scope's Hits as atomic counters.
type hitCounters struct {
	elapsed [tierMiss + 1]atomic.Int64
	gets    [tierMiss + 1]atomic.Int64
	queries [answeredIndex + 1]atomic.Int64
}

// counters are scope's hit counters, created on first use.
func (c *Collection[T]) counters(scope string) *hitCounters {
	if h, ok := c.hits.Load(scope); ok {
		return h.(*hitCounters)
	}
	h, _ := c.hits.LoadOrStore(scope, &hitCounters{})
	return h.(*hitCounters)
}

func (c *Collection[T]) countGet(scope string, served tier, start time.Time) {
	h := c.counters(scope)
	h.elapsed[served].Add(int64(time.Since(start)))
	h.gets[served].Add(1)
}

func (c *Collection[T]) countQuery(scopes []string, by answer) {
	for _, scope := range scopes {
		c.counters(scope).queries[by].Add(1)
	}
}

// hitsOf reads scope's counters; a scope never read reports zeros.
func (c *Collection[T]) hitsOf(scope string) Hits {
	v, ok := c.hits.Load(scope)
	if !ok {
		return Hits{}
	}
	h := v.(*hitCounters)
	out := Hits{
		L0: h.gets[tierL0].Load(), L1: h.gets[tierL1].Load(), L2: h.gets[tierL2].Load(),
		Source: h.gets[tierSource].Load(), Miss: h.gets[tierMiss].Load(),
		QueryL0: h.queries[answeredL0].Load(), QueryPartial: h.queries[answeredPartial].Load(),
		QuerySource: h.queries[answeredSource].Load(), QueryIndex: h.queries[answeredIndex].Load(),
	}
	if total := out.L0 + out.L1 + out.L2 + out.Source + out.Miss; total > 0 {
		out.Ratio = float64(out.L0+out.L1+out.L2) / float64(total)
	}
	return out
}
