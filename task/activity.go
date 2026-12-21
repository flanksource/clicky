package task

import (
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// lastActivity is the UnixNano time a task last changed visibly in this
// process. A stall watchdog reads it to tell a hung run from a busy one.
var lastActivity atomic.Int64

func markActivity() { lastActivity.Store(time.Now().UnixNano()) }

// LastActivity is when any task in the process last changed status, progress
// or description, or logged at Info or above; zero before the first change.
func LastActivity() time.Time {
	nanos := lastActivity.Load()
	if nanos == 0 {
		return time.Time{}
	}
	return time.Unix(0, nanos)
}

// ExpectedWait is idle time declared on purpose, such as polling a readiness
// probe or sleeping before a retry, that lasts until Until.
type ExpectedWait struct {
	Reason string
	Until  time.Time
}

var expectedWaits = struct {
	mu    sync.Mutex
	next  uint64
	waits map[uint64]ExpectedWait
}{waits: map[uint64]ExpectedWait{}}

// ExpectWait declares that the process may show no task activity until until,
// so a stall watchdog does not mistake the wait for a hang. Call done when the
// wait ends; ending it counts as activity. done is idempotent.
func ExpectWait(reason string, until time.Time) (done func()) {
	expectedWaits.mu.Lock()
	expectedWaits.next++
	id := expectedWaits.next
	expectedWaits.waits[id] = ExpectedWait{Reason: reason, Until: until}
	expectedWaits.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			expectedWaits.mu.Lock()
			delete(expectedWaits.waits, id)
			expectedWaits.mu.Unlock()
			markActivity()
		})
	}
}

// ExpectedWaits lists the declared waits whose deadline is still after now,
// soonest deadline first. A wait past its deadline is overdue: a watchdog
// should treat it as a possible hang.
func ExpectedWaits(now time.Time) []ExpectedWait {
	expectedWaits.mu.Lock()
	var active []ExpectedWait
	for _, wait := range expectedWaits.waits {
		if wait.Until.After(now) {
			active = append(active, wait)
		}
	}
	expectedWaits.mu.Unlock()
	sort.Slice(active, func(i, j int) bool { return active[i].Until.Before(active[j].Until) })
	return active
}
