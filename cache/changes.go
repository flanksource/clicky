package cache

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	rpchttp "github.com/flanksource/clicky/rpc/http"
)

type ChangeKind string

const (
	Added   ChangeKind = "added"
	Updated ChangeKind = "updated"
	Removed ChangeKind = "removed"
	// Touched records an access to records without changing them: followers
	// re-rank what they hold, and listeners of record changes skip it.
	Touched ChangeKind = "touched"
	// Dropped records that a group of records was deleted at once, such as a
	// collection's scope: its key is "<scope>/<id>,<id>…" (each part
	// query-escaped) for the ids one batch deleted, or "<scope>/" once the
	// whole scope is gone.
	Dropped ChangeKind = "dropped"
)

// Change describes a logical change. Consumers can refresh the record by key.
type Change struct {
	// ServerTiming describes delivery through a measured feed, never the original write.
	ServerTiming string     `json:"serverTiming,omitempty"`
	Kind         ChangeKind `json:"kind"`
	Key          string     `json:"key"`
	Revision     string     `json:"revision,omitempty"`
	At           time.Time  `json:"at"`
}

type ChangeEntry struct {
	Cursor string       `json:"cursor"`
	Change Change       `json:"change"`
	Reset  *ChangeReset `json:"reset,omitempty"`

	partitionScope string
}

// ChangeBatch appends events in order and retains the last Limit events at Key.
type ChangeBatch struct {
	Key    string
	Limit  int
	Events []Change
}

func (b ChangeBatch) Validate() error {
	if b.Key == "" || b.Limit < 1 || len(b.Events) == 0 || len(b.Events) > 256 {
		return fmt.Errorf("change batch requires a key, a positive retention limit, and 1 to 256 events")
	}
	for _, change := range b.Events {
		if err := change.Validate(); err != nil {
			return err
		}
	}
	return nil
}

func (c Change) Validate() error {
	if c.Key == "" || c.At.IsZero() || (c.Kind != Added && c.Kind != Updated && c.Kind != Removed && c.Kind != Touched && c.Kind != Dropped) {
		return fmt.Errorf("change requires an added, updated, removed, touched or dropped kind, a key, and a timestamp")
	}
	return nil
}

// ChangeRead reads up to Limit events after an exclusive cursor. An omitted
// cursor starts at the earliest retained event.
type ChangeRead struct {
	Key   string
	After string
	Limit int
	// FromEmpty resumes a snapshot that saw an empty changelog. It expires if
	// the beginning of that changelog has since been trimmed.
	FromEmpty bool
}

var (
	ErrInvalidChangeCursor = errors.New("invalid change cursor")
	ErrChangeCursorExpired = errors.New("change cursor is outside the retained changelog")
	changeCursor           = regexp.MustCompile(`^(0|[1-9][0-9]{0,19})-(0|[1-9][0-9]{0,19})$`)
)

func (r ChangeRead) Validate() error {
	if r.Key == "" || r.Limit < 1 || r.Limit > 256 {
		return fmt.Errorf("change read requires a key and a limit between 1 and 256")
	}
	if r.FromEmpty && r.After != "" {
		return ErrInvalidChangeCursor
	}
	return validateChangePosition(r.After)
}

func validateChangePosition(position string) error {
	if position == "" {
		return nil
	}
	if !changeCursor.MatchString(position) {
		return ErrInvalidChangeCursor
	}
	millis, sequence, _ := strings.Cut(position, "-")
	if _, err := strconv.ParseUint(millis, 10, 64); err != nil {
		return ErrInvalidChangeCursor
	}
	if _, err := strconv.ParseUint(sequence, 10, 64); err != nil {
		return ErrInvalidChangeCursor
	}
	return nil
}

// ChangeLog stores ordered mutations and supports replay across connections.
type ChangeLog interface {
	AppendChanges(context.Context, ChangeBatch) error
	ReadChanges(context.Context, ChangeRead) ([]ChangeEntry, error)
}

// ChangeWatcher is the optional capability of a ChangeLog that can wait for
// changes: WatchChanges reads like ReadChanges, but when nothing follows the
// cursor it blocks up to block for the next change instead of returning empty
// (Redis XREAD BLOCK). An empty result means block elapsed. Followers detect
// it by type assertion and poll ReadChanges without it.
type ChangeWatcher interface {
	WatchChanges(ctx context.Context, read ChangeRead, block time.Duration) ([]ChangeEntry, error)
}

// ChangeTailer is the optional capability of a ChangeLog that reads the
// cursor of its last retained event in one step (Redis XREVRANGE COUNT 1),
// "" for an empty log, so a follower starts at the tail without reading the
// whole log.
type ChangeTailer interface {
	ChangeTail(ctx context.Context, key string) (string, error)
}

// ChangeStore can append changes atomically with a guarded state publication.
type ChangeStore interface {
	ConditionalStore
	ChangeLog
}

// ChangeFeed binds a log to a specific authorized scope. Allow can further
// authorize individual changes before they are delivered to the caller.
type ChangeFeed struct {
	MeasureDelivery bool
	Store           ChangeLog
	Key             string
	Allow           func(context.Context, Change) (bool, error)
	// Expand, when set, replaces each allowed change with the changes it
	// returns, every one at that change's cursor; none drops it. It lets a
	// feed restate a change for its callers, such as one event naming many
	// records as a change per record, so a page may exceed its limit.
	Expand func(context.Context, Change) ([]Change, error)
	// AllowPartition can check a change in the context of its bound stream.
	// ErrChangeVisibilityChanged emits a scope reset with no record key.
	AllowPartition func(context.Context, string, Change) (bool, error)
	partitions     *partitionChanges
}

var ErrChangeVisibilityChanged = errors.New("change visibility changed")

// Read reads pages from after until it has limit changes or reaches the end
// of the log; an expanded page may take it past limit.
func (f ChangeFeed) Read(ctx context.Context, after string, limit int) ([]ChangeEntry, error) {
	var result []ChangeEntry
	for {
		entries, next, err := f.ReadPage(ctx, after, limit-len(result))
		if err != nil {
			return nil, err
		}
		result = append(result, entries...)
		if next == after || len(result) >= limit {
			return result, nil
		}
		after = next
	}
}

// ReadPage scans up to limit changes and returns the authorized entries and
// the last scanned cursor. The cursor advances even if Allow rejects every
// entry. Expand applies after Allow.
func (f ChangeFeed) ReadPage(ctx context.Context, after string, limit int) ([]ChangeEntry, string, error) {
	if f.Store == nil {
		return nil, "", fmt.Errorf("change feed requires a store")
	}
	var start time.Time
	if f.MeasureDelivery {
		start = time.Now()
	}
	entries, next, err := f.scan(ctx, after, limit)
	if err != nil || len(entries) == 0 {
		return nil, next, err
	}
	var delivered []ChangeEntry
	if f.MeasureDelivery {
		delivered, err = f.measuredDelivery(ctx, entries, time.Since(start))
	} else {
		delivered, err = f.deliver(ctx, entries)
	}
	if err != nil {
		return nil, "", err
	}
	if f.AllowPartition != nil || f.Allow != nil {
		var resetScopes map[string]bool
		delivered = slices.DeleteFunc(delivered, func(entry ChangeEntry) bool {
			if entry.Reset == nil || entry.Reset.Reason != "visibility" {
				return false
			}
			var scope string
			if entry.Reset.Scope != nil {
				scope = *entry.Reset.Scope
			}
			if resetScopes == nil {
				resetScopes = make(map[string]bool)
			}
			if resetScopes[scope] {
				return true
			}
			resetScopes[scope] = true
			return false
		})
	}
	return delivered, next, nil
}

func (f ChangeFeed) scan(ctx context.Context, after string, limit int) ([]ChangeEntry, string, error) {
	if f.partitions != nil {
		if limit < 1 || limit > 256 {
			return nil, "", fmt.Errorf("change feed page requires a limit between 1 and 256")
		}
		return f.scanPartitions(ctx, after, limit)
	}
	read := ChangeRead{Key: f.Key, After: after, Limit: limit}
	if err := read.Validate(); err != nil {
		return nil, "", err
	}
	var start time.Time
	if f.MeasureDelivery {
		start = time.Now()
	}
	entries, err := f.Store.ReadChanges(ctx, read)
	if len(entries) > 0 {
		after = entries[len(entries)-1].Cursor
	}
	next := entries[len(entries)-1].Cursor
	var delivered []ChangeEntry
	if f.MeasureDelivery {
		delivered, err = f.measuredDelivery(ctx, entries, time.Since(start))
	} else {
		delivered, err = f.deliver(ctx, entries)
	}
	if err != nil {
		return nil, "", err
	}
	return out, nil
}

// Each event shares its page read but has its own authorization and expansion.
// Never stamp the store's retained entries in place.
func (f ChangeFeed) measuredDelivery(ctx context.Context, entries []ChangeEntry, read time.Duration) ([]ChangeEntry, error) {
	out := make([]ChangeEntry, 0, len(entries))
	for _, entry := range entries {
		eventCtx, timings := rpchttp.WithTimings(ctx)
		rpchttp.AddTiming(eventCtx, rpchttp.TimingMetric{Name: "changelog.read", Duration: read})
		start := time.Now()
		visible, err := f.deliver(eventCtx, []ChangeEntry{entry})
		if err != nil {
			return nil, err
		}
		if len(visible) == 0 {
			continue
		}
		header := timings.ServerTiming(read + time.Since(start))
		for _, change := range visible {
			change.Change.ServerTiming = header
			out = append(out, change)
		}
	}
	return out, nil
}

// deliver is what the caller receives of entries: those Allow admits, each
// replaced by what Expand makes of it.
func (f ChangeFeed) deliver(ctx context.Context, entries []ChangeEntry) ([]ChangeEntry, error) {
	if f.Allow == nil && f.Expand == nil && f.AllowPartition == nil {
		return entries, nil
	}
	out := make([]ChangeEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.Reset != nil {
			out = append(out, entry)
			continue
		}
		if f.AllowPartition != nil {
			ok, err := f.AllowPartition(ctx, entry.partitionScope, entry.Change)
			if errors.Is(err, ErrChangeVisibilityChanged) {
				out = append(out, ChangeEntry{Cursor: entry.Cursor, Reset: &ChangeReset{Scope: &entry.partitionScope, Reason: "visibility"}})
				continue
			}
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
		}
		if f.Allow != nil {
			ok, err := f.Allow(ctx, entry.Change)
			if errors.Is(err, ErrChangeVisibilityChanged) {
				out = append(out, ChangeEntry{Cursor: entry.Cursor, Reset: &ChangeReset{Reason: "visibility"}})
				continue
			}
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
		}
		if f.Expand == nil {
			out = append(out, entry)
			continue
		}
		changes, err := f.Expand(ctx, entry.Change)
		if err != nil {
			return nil, err
		}
		for _, change := range changes {
			out = append(out, ChangeEntry{Cursor: entry.Cursor, Change: change})
		}
	}
	return out, nil
}
