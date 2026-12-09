package zset

import "sort"

// Members stores the score of each sorted-set member.
type Members map[string]float64

// ByRank returns the inclusive Redis rank range, optionally in reverse order.
func (m Members) ByRank(start, stop int64, reverse bool) []string {
	lo, hi := normRank(start, stop, int64(len(m)))
	out := make([]string, 0, hi-lo)
	if lo < hi {
		for _, entry := range m.sorted(reverse, nil)[lo:hi] {
			out = append(out, entry.member)
		}
	}
	return out
}

// ByScore returns matching members in ascending score order.
func (m Members) ByScore(matches func(float64) bool) []string {
	entries := m.sorted(false, matches)
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry.member)
	}
	return out
}

// RemoveByScore deletes all members whose scores match and reports each deletion
// to onRemove if supplied.
func (m Members) RemoveByScore(matches func(float64) bool, onRemove func(string)) {
	for member, score := range m {
		if matches(score) {
			delete(m, member)
			if onRemove != nil {
				onRemove(member)
			}
		}
	}
}

type scoredMember struct {
	member string
	score  float64
}

func (m Members) sorted(reverse bool, matches func(float64) bool) []scoredMember {
	out := make([]scoredMember, 0, len(m))
	for member, score := range m {
		if matches == nil || matches(score) {
			out = append(out, scoredMember{member: member, score: score})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if reverse {
			a, b = b, a
		}
		if a.score != b.score {
			return a.score < b.score
		}
		return a.member < b.member
	})
	return out
}

func normRank(start, stop, n int64) (int64, int64) {
	if n == 0 {
		return 0, 0
	}
	if start < 0 {
		start += n
	}
	if stop < 0 {
		stop += n
	}
	start = max(start, 0)
	stop = min(stop, n-1)
	if start > stop {
		return 0, 0
	}
	return start, stop + 1
}
