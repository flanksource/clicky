package collection

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/memory"
)

// member is one record as a scope's index files it.
type member struct {
	Revision uint64              `json:"revision"`
	Values   map[string][]string `json:"values,omitempty"`
	Sort     float64             `json:"sort,omitempty"`
	// Anchor is the record's expiry anchor in unix milliseconds.
	Anchor int64 `json:"anchor,omitempty"`
}

// scopeState is one scope's index. load serializes loading; mu guards the
// rest. While a load runs, the changes the follower or a writer sees are
// queued in pending and re-read once the load installs.
type scopeState struct {
	load     sync.Mutex
	mu       sync.RWMutex
	loaded   bool
	loading  bool
	members  map[string]member
	postings map[string]map[string]map[string]struct{}
	pending  map[string]struct{}
	changed  int
}

func (c *Collection[T]) scope(name string) *scopeState {
	c.mu.Lock()
	defer c.mu.Unlock()
	st, ok := c.scopes[name]
	if !ok {
		st = &scopeState{}
		c.scopes[name] = st
	}
	return st
}

func (c *Collection[T]) loadedScopes() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for name, st := range c.scopes {
		st.mu.RLock()
		if st.loaded {
			out = append(out, name)
		}
		st.mu.RUnlock()
	}
	slices.Sort(out)
	return out
}

// ensure loads a scope's index once: from a snapshot whose schema matches
// plus the changes after it, else rebuilt from the scope's records.
func (c *Collection[T]) ensure(ctx context.Context, name string) (*scopeState, error) {
	st := c.scope(name)
	st.load.Lock()
	defer st.load.Unlock()
	st.mu.RLock()
	loaded := st.loaded
	st.mu.RUnlock()
	if loaded {
		return st, nil
	}
	st.mu.Lock()
	st.loading, st.pending = true, map[string]struct{}{}
	st.mu.Unlock()
	members, replay, rebuilt, err := c.loadMembers(ctx, name)
	st.mu.Lock()
	pending := st.pending
	st.loading, st.pending = false, nil
	if err == nil {
		st.install(members)
	}
	st.mu.Unlock()
	if err != nil {
		return nil, err
	}
	for id := range maps.Keys(pending) {
		replay[id] = struct{}{}
	}
	for _, id := range slices.Sorted(maps.Keys(replay)) {
		if err := c.refresh(ctx, Key{Scope: name, ID: id}); err != nil {
			st.mu.Lock()
			st.loaded, st.members, st.postings = false, nil, nil
			st.mu.Unlock()
			return nil, err
		}
	}
	if rebuilt && c.opts.Snapshot.enabled() {
		if err := c.persistSnapshot(ctx, name); err != nil {
			c.opts.OnError(err)
		}
	}
	return st, nil
}

// loadMembers returns the scope's members and the ids to re-read after they
// install; rebuilt reports that no snapshot served them.
func (c *Collection[T]) loadMembers(ctx context.Context, scope string) (map[string]member, map[string]struct{}, bool, error) {
	if c.opts.Snapshot.enabled() {
		snap, ok, err := c.readSnapshot(ctx, scope)
		if err != nil {
			return nil, nil, false, err
		}
		if ok {
			replay, err := c.changedSince(ctx, scope, snap.Cursor)
			if err == nil {
				return c.residentMembers(snap.Members), replay, false, nil
			}
			if !errors.Is(err, cache.ErrChangeCursorExpired) {
				return nil, nil, false, err
			}
		}
	}
	members, err := c.rebuild(ctx, scope)
	return members, map[string]struct{}{}, true, err
}

// rebuild files every resident record the scope's membership set names. With
// an expiry anchor it reads only the members in their L1 window, by score.
func (c *Collection[T]) rebuild(ctx context.Context, scope string) (map[string]member, error) {
	ids, err := c.residentIDs(ctx, scope)
	if err != nil {
		return nil, err
	}
	records, err := c.readScope(ctx, scope, ids)
	if err != nil {
		return nil, err
	}
	members := make(map[string]member, len(records))
	for id, record := range records {
		resident, err := c.hold(ctx, Key{Scope: scope, ID: id}, record)
		if err != nil {
			return nil, err
		}
		if resident {
			members[id] = c.member(record.value, record.revision)
		}
	}
	return members, nil
}

func (c *Collection[T]) residentIDs(ctx context.Context, scope string) ([]string, error) {
	var ids []string
	var err error
	if c.indexes.anchor == nil {
		ids, err = c.store.ZRevRange(ctx, c.membersKey(scope), 0, -1)
	} else {
		now := time.Now()
		if err := c.pruneExpired(ctx, scope, now); err != nil {
			return nil, err
		}
		ids, err = c.store.ZRangeByScore(ctx, c.membersKey(scope), c.residentFloor(now), cache.PosInf)
	}
	if err != nil {
		return nil, fmt.Errorf("collection %s: list scope %q: %w", c.opts.Namespace, scope, err)
	}
	return ids, nil
}

// readScope reads the scope's records ids name from L2 in one MGET pass,
// pruning the members whose payload expired.
func (c *Collection[T]) readScope(ctx context.Context, scope string, ids []string) (map[string]stored[T], error) {
	keys := func(yield func(string) bool) {
		for _, id := range ids {
			if !yield(c.key("r", Key{Scope: scope, ID: id})) {
				return
			}
		}
	}
	records := make(map[string]stored[T], len(ids))
	i := 0
	for found, err := range c.store.MGet(ctx, keys) {
		if err != nil {
			return nil, fmt.Errorf("collection %s: read scope %q: %w", c.opts.Namespace, scope, err)
		}
		k := Key{Scope: scope, ID: ids[i]}
		i++
		if !found.Found {
			// A Put commits payload and membership together, so a member still
			// without a payload is an orphan; the guard keeps a Put that lands
			// meanwhile from losing its membership.
			if _, err := c.store.Apply(ctx, cache.ConditionalBatch{
				Guards: []cache.Guard{{Key: c.key("r", k)}},
				Sets:   []cache.SetOp{{Key: c.membersKey(scope), Member: k.ID, Remove: true}},
			}); err != nil {
				return nil, fmt.Errorf("collection %s: prune %s/%s: %w", c.opts.Namespace, scope, k.ID, err)
			}
			continue
		}
		record, err := c.decode(k, found.Value)
		if err != nil {
			return nil, err
		}
		if record.found {
			records[k.ID] = record
		}
	}
	return records, nil
}

func (c *Collection[T]) member(value T, revision uint64) member {
	m := member{Revision: revision, Values: c.indexes.values(value), Sort: c.indexes.score(value)}
	if a := c.indexes.anchor; a != nil {
		m.Anchor = a.at(value).UnixMilli()
	}
	return m
}

// changedSince lists the scope's record ids the changelog names after cursor.
func (c *Collection[T]) changedSince(ctx context.Context, scope, cursor string) (map[string]struct{}, error) {
	ids := map[string]struct{}{}
	for {
		entries, err := c.store.ReadChanges(ctx, cache.ChangeRead{Key: c.changesKey(), After: cursor, Limit: 256})
		if err != nil {
			return nil, err
		}
		if len(entries) == 0 {
			return ids, nil
		}
		for _, e := range entries {
			k, err := parseChangeKey(e.Change.Key)
			if err != nil {
				return nil, err
			}
			if k.Scope == scope {
				ids[k.ID] = struct{}{}
			}
		}
		cursor = entries[len(entries)-1].Cursor
	}
}

func (st *scopeState) install(members map[string]member) {
	st.loaded, st.members, st.postings = true, map[string]member{}, map[string]map[string]map[string]struct{}{}
	for id, m := range members {
		st.put(id, m)
	}
}

func (st *scopeState) put(id string, m member) {
	st.drop(id)
	st.members[id] = m
	for index, values := range m.Values {
		byValue := st.postings[index]
		if byValue == nil {
			byValue = map[string]map[string]struct{}{}
			st.postings[index] = byValue
		}
		for _, value := range values {
			if byValue[value] == nil {
				byValue[value] = map[string]struct{}{}
			}
			byValue[value][id] = struct{}{}
		}
	}
}

func (st *scopeState) drop(id string) {
	old, ok := st.members[id]
	if !ok {
		return
	}
	delete(st.members, id)
	for index, values := range old.Values {
		for _, value := range values {
			delete(st.postings[index][value], id)
			if len(st.postings[index][value]) == 0 {
				delete(st.postings[index], value)
			}
		}
	}
}

// index files a record in its scope's index when the scope is loaded, and
// queues it when the scope is loading.
func (c *Collection[T]) index(k Key, value T, revision uint64) {
	st := c.scope(k.Scope)
	st.mu.Lock()
	defer st.mu.Unlock()
	switch {
	case st.loading:
		st.pending[k.ID] = struct{}{}
	case st.loaded:
		st.put(k.ID, c.member(value, revision))
		st.changed++
	}
}

func (c *Collection[T]) unindex(k Key) {
	st := c.scope(k.Scope)
	st.mu.Lock()
	defer st.mu.Unlock()
	switch {
	case st.loading:
		st.pending[k.ID] = struct{}{}
	case st.loaded:
		if _, ok := st.members[k.ID]; ok {
			st.drop(k.ID)
			st.changed++
		}
	}
}

// indexedRevision reports k's revision in its scope's index; loaded is false
// when the scope's index is not loaded.
func (c *Collection[T]) indexedRevision(k Key) (revision uint64, indexed, loaded bool) {
	st := c.scope(k.Scope)
	st.mu.RLock()
	defer st.mu.RUnlock()
	if !st.loaded {
		return 0, false, false
	}
	m, ok := st.members[k.ID]
	return m.Revision, ok, true
}

// unload forgets every scope's index and L1, after the changelog lost events
// this process had not read: the next read rebuilds from L2.
func (c *Collection[T]) unload(ctx context.Context) error {
	c.mu.Lock()
	c.scopes = map[string]*scopeState{}
	c.mu.Unlock()
	for e, err := range c.values.Range(ctx, memory.RangeRequest{Prefix: "{" + c.opts.Namespace + "}:r:"}) {
		if err != nil {
			return err
		}
		if err := c.values.Del(ctx, e.Key); err != nil {
			return err
		}
	}
	return nil
}
