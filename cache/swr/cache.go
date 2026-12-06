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
	"slices"
	"strings"
	"time"

	"github.com/flanksource/clicky/cache"
	"github.com/maypok86/otter/v2"
)

const BatchSize = 100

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
	Shared      cache.ConditionalStore
	Policy      Policy
	Codec       CodecConfig
	LocalWeight uint64
	Now         func() time.Time
	ReadTimeout time.Duration
}

type Cache[T any] struct {
	shared      cache.ConditionalStore
	local       *otter.Cache[string, localValue]
	policy      Policy
	codec       codec
	now         func() time.Time
	readTimeout time.Duration
}

type localValue struct {
	json     []byte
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

func New[T any](cfg Config) (*Cache[T], error) {
	if cfg.Shared == nil {
		return nil, fmt.Errorf("a conditional shared store is required")
	}
	if err := cfg.Policy.validate(); err != nil {
		return nil, err
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.LocalWeight == 0 {
		cfg.LocalWeight = 64 << 20
	}
	local, err := otter.New(&otter.Options[string, localValue]{
		MaximumWeight: cfg.LocalWeight,
		Weigher: func(key string, value localValue) uint32 {
			return uint32(len(key) + len(value.json))
		},
		ExpiryCalculator: otter.ExpiryWritingFunc(func(entry otter.Entry[string, localValue]) time.Duration {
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
		readTimeout: cfg.ReadTimeout}, nil
}

func (c *Cache[T]) heads(ctx context.Context, scope Scope, ids []string) (map[string]headRecord, error) {
	if err := scope.validate(); err != nil {
		return nil, err
	}
	keys := make(map[string]string, len(ids))
	for _, id := range ids {
		if id == "" {
			return nil, fmt.Errorf("empty cache identity")
		}
		keys[scope.headKey(id)] = id
	}
	result := make(map[string]headRecord, len(keys))
	for entry, err := range c.shared.MGet(ctx, func(yield func(string) bool) {
		for key := range keys {
			if !yield(key) {
				return
			}
		}
	}) {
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

// Lookup returns only the eligible records. An omitted identity is a miss.
func (c *Cache[T]) Lookup(ctx context.Context, scope Scope, ids []string) (map[string]Value[T], error) {
	if len(ids) > BatchSize {
		return nil, fmt.Errorf("lookup accepts at most %d keys", BatchSize)
	}
	heads, err := c.heads(ctx, scope, ids)
	if err != nil {
		return nil, err
	}
	now := c.now()
	result := make(map[string]Value[T], len(heads))
	remaining := make(map[string]string, len(heads))
	for id, record := range heads {
		if record.Deleted || record.Revision == "" || record.Publication == "" || !now.Before(record.ServeUntil) {
			continue
		}
		key := scope.dataKey(id, record.head)
		if local, ok := c.local.GetIfPresent(key); ok && now.Before(local.deadline) {
			if value, ok := readValue[T](local.json, record.head, now); ok {
				value.Tier = "memory"
				result[id] = value
				continue
			}
		}
		remaining[key] = id
	}
	err = c.readShared(ctx, heads, remaining, result)
	return result, err
}

func (c *Cache[T]) readShared(ctx context.Context, heads map[string]headRecord, remaining map[string]string, result map[string]Value[T]) error {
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
		value, ok := readValue[T](raw, record.head, now)
		if !ok {
			continue
		}
		value.Tier = "shared"
		result[id] = value
		deadline := record.ValidatedAt.Add(c.policy.MaxLocalAge)
		if record.ServeUntil.Before(deadline) {
			deadline = record.ServeUntil
		}
		if now.Before(deadline) {
			c.local.Set(entry.Key, localValue{json: raw, deadline: deadline})
		}
	}
	return nil
}

func readValue[T any](raw []byte, h head, now time.Time) (Value[T], bool) {
	result := Value[T]{Revision: h.Revision, State: Fresh, ValidatedAt: h.ValidatedAt,
		FreshUntil: h.FreshUntil, ServeUntil: h.ServeUntil}
	if !now.Before(h.FreshUntil) {
		result.State = Stale
	}
	err := json.Unmarshal(raw, &result.Data)
	return result, err == nil
}
