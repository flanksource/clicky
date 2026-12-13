package collection

import (
	"container/heap"
	"sync"
	"time"
)

// ewmaWeight is how much one new measurement moves an estimate.
const ewmaWeight = 0.3

// ewma is an exponentially weighted moving average of a duration, seeded by
// its first measurement.
type ewma struct {
	value  time.Duration
	seeded bool
}

func (e *ewma) observe(d time.Duration) {
	if !e.seeded {
		e.value, e.seeded = d, true
		return
	}
	e.value = time.Duration(float64(e.value)*(1-ewmaWeight) + float64(d)*ewmaWeight)
}

// Refresh and warm paths, as Stats and Server-Timing name them.
const (
	PathL2        = "l2"
	PathSelective = "selective"
	PathFull      = "full"
)

// costs is the one cost model warm planning and the refresh scheduler share:
// the measured wall time of an L2 read per KB, of SourceMany per id and of
// one SourceChanged scan.
type costs struct {
	mu      sync.Mutex
	perKB   ewma
	perID   ewma
	perScan ewma
}

// Costs are the current estimates; zero until measured.
type Costs struct {
	PerKB   time.Duration `json:"perKB"`
	PerID   time.Duration `json:"perID"`
	PerScan time.Duration `json:"perScan"`
}

func (m *costs) snapshot() Costs {
	m.mu.Lock()
	defer m.mu.Unlock()
	return Costs{PerKB: m.perKB.value, PerID: m.perID.value, PerScan: m.perScan.value}
}

func (m *costs) observeL2(d time.Duration, bytes int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.perKB.observe(time.Duration(float64(d) / max(float64(bytes)/1024, 1)))
}

func (m *costs) observeMany(d time.Duration, ids int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.perID.observe(d / time.Duration(max(ids, 1)))
}

func (m *costs) observeScan(d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.perScan.observe(d)
}

// choose picks the cheaper way to re-read n ids: selective (SourceMany) or
// full (one SourceChanged scan), by n×perID against perScan. Each path is
// tried once before the estimates decide, full first.
func (m *costs) choose(n int, many, changed bool) (string, time.Duration, time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	selective, full := time.Duration(n)*m.perID.value, m.perScan.value
	switch {
	case !changed:
		return PathSelective, selective, full
	case !many, !m.perScan.seeded:
		return PathFull, selective, full
	case !m.perID.seeded, selective <= full:
		return PathSelective, selective, full
	default:
		return PathFull, selective, full
	}
}

// projectMany is the estimated time of reading n ids with SourceMany.
func (m *costs) projectMany(n int) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	return time.Duration(n) * m.perID.value
}

func (m *costs) projectL2(bytes int64) time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	return time.Duration(float64(m.perKB.value) * float64(bytes) / 1024)
}

func (m *costs) projectScan() time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.perScan.value
}

// dueQueue orders a scope's L0 records by when they are due for a refresh;
// at is authoritative and the heap holds superseded items until popped.
type dueQueue struct {
	at    map[string]time.Time
	items dueHeap
}

type dueItem struct {
	due time.Time
	id  string
}

type dueHeap []dueItem

func (h dueHeap) Len() int           { return len(h) }
func (h dueHeap) Less(i, j int) bool { return h[i].due.Before(h[j].due) }
func (h dueHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *dueHeap) Push(x any)        { *h = append(*h, x.(dueItem)) }
func (h *dueHeap) Pop() any {
	old := *h
	item := old[len(old)-1]
	*h = old[:len(old)-1]
	return item
}

func newDueQueue() dueQueue { return dueQueue{at: map[string]time.Time{}} }

// set schedules id at due; a zero due unschedules it.
func (q *dueQueue) set(id string, due time.Time) {
	if due.IsZero() {
		delete(q.at, id)
		return
	}
	if q.at[id].Equal(due) {
		return
	}
	q.at[id] = due
	heap.Push(&q.items, dueItem{due: due, id: id})
}

// next is the earliest due time; false when nothing is scheduled.
func (q *dueQueue) next() (time.Time, bool) {
	for q.items.Len() > 0 {
		top := q.items[0]
		if due, ok := q.at[top.id]; ok && due.Equal(top.due) {
			return top.due, true
		}
		heap.Pop(&q.items)
	}
	return time.Time{}, false
}

// popDue unschedules and returns the ids due at now, earliest first.
func (q *dueQueue) popDue(now time.Time) []string {
	var out []string
	for {
		due, ok := q.next()
		if !ok || due.After(now) {
			return out
		}
		item := heap.Pop(&q.items).(dueItem)
		delete(q.at, item.id)
		out = append(out, item.id)
	}
}
