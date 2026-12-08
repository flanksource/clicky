package memory

import (
	"context"

	"github.com/flanksource/clicky/cache"
	"github.com/flanksource/clicky/cache/internal/zset"
	"github.com/maypok86/otter/v2"
)

func (s *Store) ZAdd(ctx context.Context, key string, score float64, member string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	limit := s.cache.capacity
	unlock := limit.lockWrites()
	defer unlock()
	memberBytes := sortedMemberBytes(member)
	var sizeErr error
	s.cache.values.Compute(key, func(entry *record[storeValue], ok bool) (*record[storeValue], otter.ComputeOp) {
		if ok && entry.value.members != nil {
			if _, exists := entry.value.members[member]; !exists {
				sizeErr = limit.resize(key, func(bytes uint64) uint64 { return bytes + memberBytes })
				if sizeErr != nil {
					return nil, otter.CancelOp
				}
			}
			entry.value.members[member] = score
			return nil, otter.CancelOp
		}
		if sizeErr = limit.checkSize(key, memberBytes); sizeErr != nil {
			return nil, otter.CancelOp
		}
		entry = &record[storeValue]{value: storeValue{members: zset.Members{member: score}}, bytes: memberBytes}
		return entry, otter.WriteOp
	})
	if sizeErr != nil {
		return sizeErr
	}
	s.cache.trackExpiry(key)
	s.cache.trim()
	return nil
}

func sortedMemberBytes(member string) uint64 { return uint64(len(member)) + 8 }

func (s *Store) ZRevRange(ctx context.Context, key string, start, stop int64) ([]string, error) {
	return s.readSortedSet(ctx, key, func(members zset.Members) []string {
		return members.ByRank(start, stop, true)
	})
}

func (s *Store) ZRangeByScore(ctx context.Context, key string, lower, upper cache.Bound) ([]string, error) {
	return s.readSortedSet(ctx, key, func(members zset.Members) []string {
		return members.ByScore(func(score float64) bool { return lower.Includes(score, upper) })
	})
}

func (s *Store) ZRem(ctx context.Context, key, member string) error {
	return s.removeFromSortedSet(ctx, key, func(members zset.Members) uint64 {
		if _, exists := members[member]; !exists {
			return 0
		}
		delete(members, member)
		return sortedMemberBytes(member)
	})
}

func (s *Store) ZRemRangeByScore(ctx context.Context, key string, lower, upper cache.Bound) error {
	return s.removeFromSortedSet(ctx, key, func(members zset.Members) uint64 {
		var removed uint64
		members.RemoveByScore(func(score float64) bool { return lower.Includes(score, upper) }, func(member string) {
			removed += sortedMemberBytes(member)
		})
		return removed
	})
}

func (s *Store) ZRemRangeByRank(ctx context.Context, key string, start, stop int64) error {
	return s.removeFromSortedSet(ctx, key, func(members zset.Members) uint64 {
		var removed uint64
		for _, member := range members.ByRank(start, stop, false) {
			delete(members, member)
			removed += sortedMemberBytes(member)
		}
		return removed
	})
}

func (s *Store) readSortedSet(ctx context.Context, key string, read func(zset.Members) []string) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := []string{}
	// Otter's per-key compute lock also protects the mutable member map.
	s.cache.values.ComputeIfPresent(key, func(entry *record[storeValue]) (*record[storeValue], otter.ComputeOp) {
		out = read(entry.value.members)
		return nil, otter.CancelOp
	})
	return out, nil
}

func (s *Store) removeFromSortedSet(ctx context.Context, key string, remove func(zset.Members) uint64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	limit := s.cache.capacity
	unlock := limit.lockWrites()
	defer unlock()
	var sizeErr error
	s.cache.values.ComputeIfPresent(key, func(entry *record[storeValue]) (*record[storeValue], otter.ComputeOp) {
		members := entry.value.members
		if members == nil {
			return nil, otter.CancelOp
		}
		removed := remove(members)
		if len(members) == 0 {
			return nil, otter.InvalidateOp
		}
		if removed > 0 {
			sizeErr = limit.resize(key, func(bytes uint64) uint64 { return bytes - removed })
		}
		return nil, otter.CancelOp
	})
	return sizeErr
}
