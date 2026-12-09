// Package swr caches typed, revisioned observations in a local Otter cache and a
// shared Clicky store. Callers authorize reads and supply authoritative loaders.
package swr

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/maypok86/otter/v2"
	"golang.org/x/sync/singleflight"
)

const BatchSize = 100

const metadataReadBatchSize = 1000

type metadataReader interface {
	MGetMetadata(context.Context, iter.Seq[string]) iter.Seq2[cache.Entry, error]
}

type State string

const (
	Fresh State = "fresh"
	Stale State = "stale"
)

var ErrSuperseded = errors.New("cache publication superseded")

type Scope struct {
	Prefix string
	Group  string
}

func (s Scope) validate() error {
	if s.Prefix == "" || s.Group == "" || strings.ContainsAny(s.Prefix, "{}\x00") {
		return fmt.Errorf("cache scope requires a prefix and group without a prefix hash tag")
	}
	return nil
}

func (s Scope) ControlKey(name string) string {
	return s.Prefix + ":{" + digest(s.Prefix+"\x00"+s.Group) + "}:" + name
}

func (s Scope) headKey(id string) string {
	return s.ControlKey("head:" + digest(id))
}

func (s Scope) dataKey(id string, h head) string {
	return s.Prefix + ":data:" + digest(s.Group+"\x00"+id) + ":" + digest(h.Revision) + ":" + h.Publication
}

func digest(value string) string {
	d := sha256.Sum256([]byte(value))
	return hex.EncodeToString(d[:])
}

type Value[T any] struct {
	Data        T
	Revision    string
	State       State
	Tier        string
	ValidatedAt time.Time
	FreshUntil  time.Time
	ServeUntil  time.Time
}

type Config struct {
	Shared         cache.ConditionalStore
	Policy         Policy
	Codec          CodecConfig
	LocalWeight    uint64
	Now            func() time.Time
	ReadTimeout    time.Duration
	ChangeLogLimit int
}

type Cache[T any] struct {
	shared      cache.ConditionalStore
	local       *otter.Cache[string, localValue[T]]
	policy      Policy
	codec       codec
	now         func() time.Time
	readTimeout time.Duration
	changeLog   cache.ChangeLog
	changeLimit int
	preload     map[Tier]Preload[T]
	warming     singleflight.Group
}

type localValue[T any] struct {
	data     T
	weight   uint32
	deadline time.Time
}

type head struct {
	observation
	Revision    string `json:"revision"`
	Publication string `json:"publication"`
	Fence       string `json:"fence,omitempty"`
	Deleted     bool   `json:"deleted,omitempty"`
}

type headRecord struct {
	head
	raw []byte
}

func New[T any](cfg Config, policies ...Preload[T]) (*Cache[T], error) {
	if cfg.Shared == nil {
		return nil, fmt.Errorf("a conditional shared store is required")
	}
	if err := cfg.Policy.validate(); err != nil {
		return nil, err
	}
	preload, err := preloadPolicies(policies)
	if err != nil {
		return nil, err
	}
	var changeLog cache.ChangeLog
	if cfg.ChangeLogLimit < 0 {
		return nil, fmt.Errorf("cache change log limit must be nonnegative")
	}
	if cfg.ChangeLogLimit > 0 {
		store, ok := cfg.Shared.(cache.ChangeStore)
		if !ok {
			return nil, fmt.Errorf("cache change log requires a shared change store")
		}
		changeLog = store
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.LocalWeight == 0 {
		cfg.LocalWeight = 64 << 20
	}
	local, err := otter.New(&otter.Options[string, localValue[T]]{
		MaximumWeight: cfg.LocalWeight,
		Weigher: func(key string, value localValue[T]) uint32 {
			return uint32(len(key)) + value.weight
		},
		ExpiryCalculator: otter.ExpiryWritingFunc(func(entry otter.Entry[string, localValue[T]]) time.Duration {
			return max(0, entry.Value.deadline.Sub(cfg.Now()))
		}),
	})
	if err != nil {
		return nil, err
	}
	codec, err := newCodec(cfg.Codec)
	if err != nil {
		return nil, err
	}
	cfg.Policy.Bands = slices.Clone(cfg.Policy.Bands)
	return &Cache[T]{shared: cfg.Shared, local: local, policy: cfg.Policy, codec: codec, now: cfg.Now,
		readTimeout: cfg.ReadTimeout, changeLog: changeLog, changeLimit: cfg.ChangeLogLimit, preload: preload}, nil
}

func (c *Cache[T]) heads(ctx context.Context, scope Scope, ids []string) (map[string]headRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := scope.validate(); err != nil {
		return nil, err
	}
	keys := make(map[string]string, len(ids))
	prefix := scope.ControlKey("head:")
	for _, id := range ids {
		if id == "" {
			return nil, fmt.Errorf("empty cache identity")
		}
		keys[prefix+digest(id)] = id
	}
	result := make(map[string]headRecord, len(keys))
	mget := c.shared.MGet
	if reader, ok := c.shared.(metadataReader); ok {
		mget = reader.MGetMetadata
	}
	for entry, err := range mget(ctx, maps.Keys(keys)) {
		if err != nil {
			return nil, err
		}
		if !entry.Found {
			continue
		}
		record := headRecord{raw: entry.Value}
		if json.Unmarshal(entry.Value, &record.head) != nil {
			record.head = head{}
		}
		result[keys[entry.Key]] = record
	}
	return result, nil
}

func (c *Cache[T]) readBatchSize() int {
	if _, ok := c.shared.(metadataReader); ok {
		return metadataReadBatchSize
	}
	return BatchSize
}

// Lookup returns only the eligible records. An omitted identity is a miss.
func (c *Cache[T]) Lookup(ctx context.Context, scope Scope, ids []string) (map[string]Value[T], error) {
	if len(ids) > BatchSize {
		return nil, fmt.Errorf("lookup accepts at most %d keys", BatchSize)
	}
	return c.lookupResults(ctx, scope, ids, nil)
}

func (c *Cache[T]) lookupResults(ctx context.Context, scope Scope, ids []string, warmed map[Tier]bool) (map[string]Value[T], error) {
	result, heads, err := c.lookup(ctx, scope, ids)
	if err == nil && len(c.preload) != 0 {
		result, err = c.preloadMisses(ctx, scope, ids, heads, result, warmed)
	}
	for id, value := range result {
		value.Data = cloneSnapshot(value.Data)
		result[id] = value
	}
	return result, err
}

func (c *Cache[T]) lookup(ctx context.Context, scope Scope, ids []string) (map[string]Value[T], map[string]headRecord, error) {
	heads, err := c.heads(ctx, scope, ids)
	if err != nil {
		return nil, nil, err
	}
	values, err := c.readBodies(ctx, scope, heads, Memory)
	return values, heads, err
}

func (c *Cache[T]) readBodies(ctx context.Context, scope Scope, heads map[string]headRecord, from Tier) (map[string]Value[T], error) {
	now := c.now()
	result := make(map[string]Value[T], len(heads))
	remaining := make(map[string]string, len(heads))
	for id, record := range heads {
		if record.Deleted || record.Revision == "" || record.Publication == "" || !now.Before(record.ServeUntil) {
			continue
		}
		key := scope.dataKey(id, record.head)
		if from == Memory {
			if value, ok := c.readLocal(key, record.head, now); ok {
				result[id] = value
				continue
			}
		}
		remaining[key] = id
	}
	return result, c.readShared(ctx, heads, remaining, result)
}

func (c *Cache[T]) readLocal(key string, h head, now time.Time) (Value[T], bool) {
	local, ok := c.local.GetIfPresent(key)
	if !ok || !now.Before(local.deadline) {
		return Value[T]{}, false
	}
	return snapshotValue(local.data, h, now, Memory), true
}

func (c *Cache[T]) readShared(ctx context.Context, heads map[string]headRecord, remaining map[string]string, result map[string]Value[T]) error {
	if len(remaining) == 0 {
		return nil
	}
	for entry, err := range c.shared.MGet(ctx, func(yield func(string) bool) {
		for key := range remaining {
			if !yield(key) {
				return
			}
		}
	}) {
		if err != nil {
			return err
		}
		if !entry.Found {
			continue
		}
		id := remaining[entry.Key]
		record, now := heads[id], c.now()
		raw, err := c.codec.decode(entry.Key, entry.Value, now)
		if err != nil || !now.Before(record.ServeUntil) {
			continue
		}
		var data T
		if err := json.Unmarshal(raw, &data); err != nil {
			continue
		}
		result[id] = snapshotValue(data, record.head, now, Shared)
		deadline := record.ValidatedAt.Add(c.policy.MaxLocalAge)
		if record.ServeUntil.Before(deadline) {
			deadline = record.ServeUntil
		}
		if now.Before(deadline) {
			c.local.Set(entry.Key, localValue[T]{data: data, deadline: deadline, weight: uint32(len(raw))})
		}
	}
	return nil
}

func snapshotValue[T any](data T, h head, now time.Time, tier Tier) Value[T] {
	result := Value[T]{Data: data, Tier: string(tier), Revision: h.Revision, State: Fresh, ValidatedAt: h.ValidatedAt,
		FreshUntil: h.FreshUntil, ServeUntil: h.ServeUntil}
	if !now.Before(h.FreshUntil) {
		result.State = Stale
	}
	return result
}
