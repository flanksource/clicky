package ordered

import (
	"container/list"
	"context"
	"fmt"
	"reflect"
	"slices"
	"sync"

	"github.com/flanksource/clicky/cache"
)

const (
	DefaultLookback    = 100
	defaultPartitions  = 64
	defaultChangeLimit = 256
)

// Options bounds the per-process active windows and their changelogs.
type Options[T any] struct {
	Lookback      int
	MaxPartitions int
	ChangeLimit   int
	Equal         func(T, T) bool
}

// Materializer retains recent immutable rows and emits per-partition metadata
// changes as the source advances. History is read directly from the source.
type Materializer[T any] struct {
	source  Source[T]
	options Options[T]
	mu      sync.Mutex
	active  map[string]*window[T]
	recent  list.List
}

type changeWindow interface {
	cache.ChangeLog
	cache.ChangeTailer
}

type window[T any] struct {
	mu       sync.Mutex
	users    int
	position *list.Element
	log      changeWindow
	valid    bool
	page     Page[T]
}

func New[T any](source Source[T], options Options[T]) (*Materializer[T], error) {
	if source == nil || options.Lookback < 0 || options.Lookback > MaxPageSize || options.MaxPartitions < 0 || options.ChangeLimit < 0 {
		return nil, fmt.Errorf("ordered materializer requires a source, a lookback no greater than %d, and positive bounds", MaxPageSize)
	}
	if options.Lookback == 0 {
		options.Lookback = DefaultLookback
	}
	if options.MaxPartitions == 0 {
		options.MaxPartitions = defaultPartitions
	}
	if options.ChangeLimit == 0 {
		options.ChangeLimit = defaultChangeLimit
	}
	if options.Equal == nil {
		options.Equal = func(a, b T) bool { return reflect.DeepEqual(a, b) }
	}
	return &Materializer[T]{source: source, options: options, active: make(map[string]*window[T])}, nil
}

// Read pages the authoritative source. A generation can be supplied with a
// historical cursor to reject accidentally paging a replacement partition.
func (m *Materializer[T]) Read(ctx context.Context, req ReadRequest) (Page[T], error) {
	if err := req.Validate(); err != nil {
		return Page[T]{}, err
	}
	page, err := m.source.Read(ctx, req)
	if err != nil {
		return Page[T]{}, err
	}
	if err := page.validate(req); err != nil {
		return Page[T]{}, err
	}
	return page, nil
}

// Replay refreshes a partition's active window. Updates supplements the source
// window with changes the caller confirmed independently, including revisions
// to older records. Values returned by Replay must be treated as immutable.
func (m *Materializer[T]) Replay(ctx context.Context, partition string, updates ...Record[T]) (Page[T], error) {
	if partition == "" {
		return Page[T]{}, fmt.Errorf("ordered replay requires a partition")
	}
	for _, update := range updates {
		if update.Cursor.ID == "" {
			return Page[T]{}, fmt.Errorf("partition %q: replay update requires a record ID", partition)
		}
	}
	state, err := m.pin(partition)
	if err != nil {
		return Page[T]{}, err
	}
	defer m.unpin(state)
	state.mu.Lock()
	defer state.mu.Unlock()
	page, err := m.Read(ctx, ReadRequest{Partition: partition, Limit: m.options.Lookback})
	if err != nil {
		return Page[T]{}, err
	}
	if err := m.reconcile(ctx, partition, state, &page, updates); err != nil {
		return Page[T]{}, err
	}
	state.page = Page[T]{
		Generation: page.Generation, Rows: slices.Clone(page.Rows), ChangeCursor: page.ChangeCursor,
		Total: page.Total, TotalKnown: page.TotalKnown,
	}
	state.valid = true
	return page, nil
}

// Active reads the last successfully materialized window, if retained.
func (m *Materializer[T]) Active(partition string) (Page[T], bool) {
	m.mu.Lock()
	state := m.active[partition]
	if state != nil {
		m.recent.MoveToFront(state.position)
	}
	m.mu.Unlock()
	if state == nil {
		return Page[T]{}, false
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	page := state.page
	page.Rows = slices.Clone(page.Rows)
	return page, state.valid
}

func (m *Materializer[T]) pin(partition string) (*window[T], error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if state := m.active[partition]; state != nil {
		state.users++
		m.recent.MoveToFront(state.position)
		return state, nil
	}
	if len(m.active) >= m.options.MaxPartitions {
		oldest := m.recent.Back()
		for oldest != nil && m.active[oldest.Value.(string)].users > 0 {
			oldest = oldest.Prev()
		}
		if oldest == nil {
			return nil, fmt.Errorf("ordered materializer: all %d partitions are refreshing", m.options.MaxPartitions)
		}
		delete(m.active, oldest.Value.(string))
		m.recent.Remove(oldest)
	}
	state := &window[T]{users: 1, position: m.recent.PushFront(partition), log: cache.NewMemory().(changeWindow)}
	m.active[partition] = state
	return state, nil
}

func (m *Materializer[T]) unpin(state *window[T]) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state.users--
}
