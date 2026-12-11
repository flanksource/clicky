package cache

import (
	"context"
	"time"
)

// ExpiryExtender is the optional capability of a Store that moves many keys'
// expiry out in one round trip (pipelined PEXPIREAT … GT): a key that expires
// before its deadline expires at the deadline instead. A missing key, a key
// without an expiry, and a key that already expires at or after its deadline
// are left as they are, so a deadline never shortens a key's life. Callers
// detect it by type assertion.
type ExpiryExtender interface {
	ExtendExpiry(ctx context.Context, deadlines map[string]time.Time) error
}

var _ ExpiryExtender = (*memory)(nil)

func (m *memory) ExtendExpiry(ctx context.Context, deadlines map[string]time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	for key, deadline := range deadlines {
		if m.dropIfExpiredAt(key, now) {
			continue
		}
		if current, ok := m.expiry[key]; ok && deadline.After(current) {
			m.expiry[key] = deadline
		}
	}
	return nil
}
