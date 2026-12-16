// Package counter counts a user's qualifying transactions per campaign for
// Nth-transaction rules.
package counter

import (
	"context"
	"fmt"
	"sync"
	"time"

	"rewardengine/internal/domain"
	"rewardengine/internal/schedule"
)

// Store increments counters atomically.
type Store interface {
	Incr(ctx context.Context, key string, ttl time.Duration) (int64, error)
	Get(ctx context.Context, key string) (int64, error)
}

// Key returns the counter key and TTL for a campaign's Nth rule.
func Key(c *domain.Campaign, userID string, t time.Time, loc *time.Location) (string, time.Duration) {
	day, month := schedule.WindowKeys(t, loc)
	base := fmt.Sprintf("re:{c%d}:nth:u:%s", c.ID, userID)
	switch c.Nth.Scope {
	case domain.ScopeDaily:
		return base + ":d:" + day, 3 * 24 * time.Hour
	case domain.ScopeMonthly:
		return base + ":m:" + month, 70 * 24 * time.Hour
	default:
		return base + ":all", 0
	}
}

// Matches reports whether the count-th qualifying transaction earns a reward.
func Matches(n domain.NthConfig, count int64) bool {
	if !n.Enabled() {
		return true
	}
	if n.N < 1 || count < 1 {
		return false
	}
	switch n.Mode {
	case domain.NthEvery:
		return count%n.N == 0
	case domain.NthExact:
		return count == n.N
	case domain.NthFirstN:
		return count <= n.N
	}
	return false
}

// MemoryStore is a goroutine-safe in-memory counter store.
type MemoryStore struct {
	mu      sync.Mutex
	values  map[string]int64
	expires map[string]time.Time
	now     func() time.Time
}

// NewMemoryStore returns an empty store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{values: map[string]int64{}, expires: map[string]time.Time{}, now: time.Now}
}

func (m *MemoryStore) evict(key string) {
	if exp, ok := m.expires[key]; ok && !m.now().Before(exp) {
		delete(m.values, key)
		delete(m.expires, key)
	}
}

// Incr adds one and returns the new value.
func (m *MemoryStore) Incr(_ context.Context, key string, ttl time.Duration) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.evict(key)
	m.values[key]++
	if ttl > 0 {
		if _, ok := m.expires[key]; !ok {
			m.expires[key] = m.now().Add(ttl)
		}
	}
	return m.values[key], nil
}

// Get returns the current value.
func (m *MemoryStore) Get(_ context.Context, key string) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.evict(key)
	return m.values[key], nil
}
