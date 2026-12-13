package cache

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	rpchttp "github.com/flanksource/clicky/rpc/http"
)

// ChangePartition binds a caller-visible scope to its internal changelog key.
type ChangePartition struct {
	Scope string
	Key   string
}

type ChangeReset struct {
	Scope  *string `json:"scope,omitempty"`
	Reason string  `json:"reason"`
}

const partitionCursorPrefix = "p1."

type partitionCursor struct {
	Binding   string   `json:"b"`
	Positions []string `json:"p"`
	Next      int      `json:"n,omitempty"`
}

type partitionChanges struct {
	streams []ChangePartition
	tail    ChangeTailer
	binding string
}

// NewPartitionChangeFeed binds a feed to an authorized set of streams and
// an optional stable authorization identifier for the principal and policy.
func NewPartitionChangeFeed(store ChangeLog, partitions []ChangePartition, authorization string) (ChangeFeed, error) {
	tail, ok := store.(ChangeTailer)
	if !ok {
		return ChangeFeed{}, fmt.Errorf("partition change feed requires a store with change tails")
	}
	streams := append([]ChangePartition{}, partitions...)
	slices.SortFunc(streams, func(a, b ChangePartition) int { return strings.Compare(a.Key, b.Key) })
	scopes := make(map[string]bool, len(streams))
	for i, p := range streams {
		if p.Key == "" || scopes[p.Scope] || (i > 0 && streams[i-1].Key == p.Key) {
			return ChangeFeed{}, fmt.Errorf("partition change feed requires distinct scopes and distinct log keys")
		}
		scopes[p.Scope] = true
	}
	binding, err := json.Marshal(struct {
		Streams       []ChangePartition
		Authorization string
	}{streams, authorization})
	if err != nil {
		return ChangeFeed{}, err
	}
	digest := sha256.Sum256(binding)
	return ChangeFeed{Store: store, partitions: &partitionChanges{
		streams: streams, tail: tail, binding: base64.RawURLEncoding.EncodeToString(digest[:]),
	}}, nil
}

func (f ChangeFeed) IsPartitioned() bool { return f.partitions != nil }

// SamePartitionAuthorization compares the bound scopes and policy of two feeds.
func (f ChangeFeed) SamePartitionAuthorization(other ChangeFeed) bool {
	return f.partitions != nil && other.partitions != nil && f.partitions.binding == other.partitions.binding
}

// SnapshotCursor captures the feed tail before its rows are read. For a
// partitioned feed, each authorized stream has an independent position.
func (f ChangeFeed) SnapshotCursor(ctx context.Context) (string, error) {
	defer rpchttp.TrackUnmeasured(ctx, "changelog.cursor")()
	if p := f.partitions; p != nil {
		cursor := p.origin()
		for i, stream := range p.streams {
			position, err := p.streamTail(ctx, stream.Key)
			if err != nil {
				return "", err
			}
			cursor.Positions[i] = position
		}
		return cursor.encode()
	}
	if f.Store == nil || f.Key == "" {
		return "", fmt.Errorf("change feed requires a store and key")
	}
	if tail, ok := f.Store.(ChangeTailer); ok {
		return tail.ChangeTail(ctx, f.Key)
	}
	var cursor string
	for {
		entries, err := f.Store.ReadChanges(ctx, ChangeRead{Key: f.Key, After: cursor, Limit: 100})
		if err != nil || len(entries) == 0 {
			return cursor, err
		}
		cursor = entries[len(entries)-1].Cursor
	}
}

func (p *partitionChanges) streamTail(ctx context.Context, key string) (string, error) {
	position, err := p.tail.ChangeTail(ctx, key)
	if position == "" {
		position = "0-0"
	}
	return position, err
}

func (p *partitionChanges) origin() partitionCursor {
	return partitionCursor{Binding: p.binding, Positions: make([]string, len(p.streams))}
}

func (c partitionCursor) encode() (string, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	return partitionCursorPrefix + base64.RawURLEncoding.EncodeToString(data), nil
}

func (p *partitionChanges) decode(after string) (partitionCursor, error) {
	if after == "" {
		return p.origin(), nil
	}
	encoded, ok := strings.CutPrefix(after, partitionCursorPrefix)
	if !ok {
		return partitionCursor{}, ErrInvalidChangeCursor
	}
	data, err := base64.RawURLEncoding.DecodeString(encoded)
	var cursor partitionCursor
	if err != nil || json.Unmarshal(data, &cursor) != nil || cursor.Positions == nil ||
		cursor.Next < 0 || cursor.Next >= max(1, len(cursor.Positions)) {
		return partitionCursor{}, ErrInvalidChangeCursor
	}
	binding, err := base64.RawURLEncoding.DecodeString(cursor.Binding)
	if err != nil || len(binding) != sha256.Size {
		return partitionCursor{}, ErrInvalidChangeCursor
	}
	for _, pos := range cursor.Positions {
		if err := validateChangePosition(pos); err != nil {
			return partitionCursor{}, err
		}
	}
	if cursor.Binding == p.binding && len(cursor.Positions) != len(p.streams) {
		return partitionCursor{}, ErrInvalidChangeCursor
	}
	return cursor, nil
}

func (f ChangeFeed) scanPartitions(ctx context.Context, after string, limit int) ([]ChangeEntry, string, error) {
	p := f.partitions
	cursor, err := p.decode(after)
	if err != nil {
		return nil, "", err
	}
	if cursor.Binding != p.binding {
		next, err := f.SnapshotCursor(ctx)
		return []ChangeEntry{{Cursor: next, Reset: &ChangeReset{Reason: "permissions"}}}, next, err
	}
	var out []ChangeEntry
	count, start := len(p.streams), cursor.Next
	for offset := 0; offset < count && len(out) < limit; offset++ {
		i := (start + offset) % count
		share := (limit + count - 1) / count
		entries, err := f.readPartition(ctx, i, cursor.Positions[i], min(share, limit-len(out)))
		if err != nil {
			return nil, "", err
		}
		for _, entry := range entries {
			cursor.Next = (i + 1) % count
			cursor.Positions[i] = entry.Cursor
			entry.Cursor, err = cursor.encode()
			if err != nil {
				return nil, "", err
			}
			out = append(out, entry)
		}
	}
	if len(out) > 0 {
		return out, out[len(out)-1].Cursor, nil
	}
	if after != "" {
		return nil, after, nil
	}
	next, err := cursor.encode()
	return nil, next, err
}

func (f ChangeFeed) readPartition(ctx context.Context, i int, after string, limit int) ([]ChangeEntry, error) {
	stream := f.partitions.streams[i]
	read := ChangeRead{Key: stream.Key, After: after, Limit: limit, FromEmpty: after == "0-0"}
	if read.FromEmpty {
		read.After = ""
	}
	entries, err := f.Store.ReadChanges(ctx, read)
	if errors.Is(err, ErrChangeCursorExpired) {
		tail, err := f.partitions.streamTail(ctx, stream.Key)
		return []ChangeEntry{{Cursor: tail, Reset: &ChangeReset{Scope: &stream.Scope, Reason: "expired"}}}, err
	}
	for i := range entries {
		entries[i].partitionScope = stream.Scope
	}
	return entries, err
}
