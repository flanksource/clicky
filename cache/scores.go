package cache

import "context"

// ScoreRaiser is the optional capability of a Store that ranks members by a
// score which only ever rises, such as a last-access time: ZAddGT is Redis
// ZADD GT (a member's score is raised, never lowered; a new member is added),
// and ZMScore reads members' scores in one round trip (ZMSCORE), leaving out
// the members the set does not hold. Callers detect it by type assertion.
type ScoreRaiser interface {
	ZAddGT(ctx context.Context, key string, members map[string]float64) error
	ZMScore(ctx context.Context, key string, members []string) (map[string]float64, error)
}

var _ ScoreRaiser = (*memory)(nil)

func (m *memory) ZAddGT(_ context.Context, key string, members map[string]float64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.dropIfExpired(key)
	delete(m.strings, key)
	delete(m.changes, key)
	z := m.zsets[key]
	if z == nil {
		z = make(map[string]float64, len(members))
		m.zsets[key] = z
	}
	for member, score := range members {
		if held, ok := z[member]; !ok || score > held {
			z[member] = score
		}
	}
	return nil
}

func (m *memory) ZMScore(_ context.Context, key string, members []string) (map[string]float64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.dropIfExpired(key)
	z := m.zsets[key]
	out := make(map[string]float64, len(members))
	for _, member := range members {
		if score, ok := z[member]; ok {
			out[member] = score
		}
	}
	return out, nil
}
