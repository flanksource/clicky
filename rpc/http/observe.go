package rpchttp

import (
	"context"
	"sync"
	"sync/atomic"
)

// TimingsObserver sees request/command timing phases as they happen.
type TimingsObserver interface {
	// StartPhase is called when Track starts a phase; the returned func is called when the phase stops.
	StartPhase(ctx context.Context, name string) (end func())
	// Report receives the accumulated metrics once a request (TimingMiddleware) or CLI command (StopTimings) finishes.
	Report(ctx context.Context, metrics []TimingMetric)
}

var timingsObservers = struct {
	mu        sync.RWMutex
	next      uint64
	count     atomic.Int64
	observers map[uint64]TimingsObserver
}{observers: make(map[uint64]TimingsObserver)}

// ObserveTimings registers a process-wide observer. Delivery is synchronous on
// the timed goroutine, so observer methods must not block.
func ObserveTimings(observer TimingsObserver) (release func()) {
	if observer == nil {
		panic("timings observer must not be nil")
	}
	timingsObservers.mu.Lock()
	timingsObservers.next++
	id := timingsObservers.next
	timingsObservers.observers[id] = observer
	timingsObservers.count.Add(1)
	timingsObservers.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			timingsObservers.mu.Lock()
			delete(timingsObservers.observers, id)
			timingsObservers.count.Add(-1)
			timingsObservers.mu.Unlock()
		})
	}
}

// ReportTimings hands the accumulated metrics to every observer. It is a no-op
// when timings is nil or nothing observes.
func ReportTimings(ctx context.Context, timings *Timings) {
	if timings == nil {
		return
	}
	observers := currentTimingsObservers()
	if len(observers) == 0 {
		return
	}
	metrics := timings.Metrics()
	for _, observer := range observers {
		observer.Report(ctx, metrics)
	}
}

func startObservedPhase(ctx context.Context, name string) []func() {
	observers := currentTimingsObservers()
	ends := make([]func(), 0, len(observers))
	for _, observer := range observers {
		ends = append(ends, observer.StartPhase(ctx, name))
	}
	return ends
}

func currentTimingsObservers() []TimingsObserver {
	if timingsObservers.count.Load() == 0 {
		return nil
	}
	timingsObservers.mu.RLock()
	defer timingsObservers.mu.RUnlock()
	observers := make([]TimingsObserver, 0, len(timingsObservers.observers))
	for _, observer := range timingsObservers.observers {
		observers = append(observers, observer)
	}
	return observers
}
