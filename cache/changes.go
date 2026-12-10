package cache

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type ChangeKind string

const (
	Added   ChangeKind = "added"
	Updated ChangeKind = "updated"
	Removed ChangeKind = "removed"
)

// Change describes a logical change. Consumers can refresh the record by key.
type Change struct {
	Kind     ChangeKind `json:"kind"`
	Key      string     `json:"key"`
	Revision string     `json:"revision,omitempty"`
	At       time.Time  `json:"at"`
}

type ChangeEntry struct {
	Cursor string `json:"cursor"`
	Change Change `json:"change"`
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
	if c.Key == "" || c.At.IsZero() || (c.Kind != Added && c.Kind != Updated && c.Kind != Removed) {
		return fmt.Errorf("change requires an added, updated, or removed kind, a key, and a timestamp")
	}
	return nil
}

// ChangeRead reads up to Limit events after an exclusive cursor. An omitted
// cursor starts at the earliest retained event.
type ChangeRead struct {
	Key   string
	After string
	Limit int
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
	if r.After == "" {
		return nil
	}
	if !changeCursor.MatchString(r.After) {
		return ErrInvalidChangeCursor
	}
	millis, sequence, _ := strings.Cut(r.After, "-")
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

// ChangeStore can append changes atomically with a guarded state publication.
type ChangeStore interface {
	ConditionalStore
	ChangeLog
}

// ChangeFeed binds a log to a specific authorized scope. Allow can further
// authorize individual changes before they are delivered to the caller.
type ChangeFeed struct {
	Store ChangeLog
	Key   string
	Allow func(context.Context, Change) (bool, error)
}

func (f ChangeFeed) Read(ctx context.Context, after string, limit int) ([]ChangeEntry, error) {
	var result []ChangeEntry
	for {
		entries, next, err := f.ReadPage(ctx, after, limit-len(result))
		if err != nil {
			return nil, err
		}
		result = append(result, entries...)
		if next == after || len(result) == limit {
			return result, nil
		}
		after = next
	}
}

// ReadPage scans up to limit changes and returns the authorized entries and
// the last scanned cursor. The cursor advances even if Allow rejects every entry.
func (f ChangeFeed) ReadPage(ctx context.Context, after string, limit int) ([]ChangeEntry, string, error) {
	if f.Store == nil {
		return nil, "", fmt.Errorf("change feed requires a store")
	}
	read := ChangeRead{Key: f.Key, After: after, Limit: limit}
	if err := read.Validate(); err != nil {
		return nil, "", err
	}
	entries, err := f.Store.ReadChanges(ctx, read)
	if err != nil || len(entries) == 0 {
		return nil, after, err
	}
	next := entries[len(entries)-1].Cursor
	if f.Allow == nil {
		return entries, next, nil
	}
	allowed := make([]ChangeEntry, 0, len(entries))
	for _, entry := range entries {
		ok, err := f.Allow(ctx, entry.Change)
		if err != nil {
			return nil, "", err
		}
		if ok {
			allowed = append(allowed, entry)
		}
	}
	return allowed, next, nil
}
