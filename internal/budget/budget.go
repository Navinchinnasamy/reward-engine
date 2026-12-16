// Package budget enforces campaign and user budgets and reward-count caps.
// The Store port has an in-memory adapter (tests, dry runs, lite mode) and a
// Redis adapter (production, atomic across pods).
package budget

import (
	"context"
	"fmt"
	"sync"
	"time"

	"rewardengine/internal/domain"
	"rewardengine/internal/schedule"
)

// Line kinds.
const (
	KindAmount = "amount" // money budget, charged with the reward cost
	KindCount  = "count"  // reward-count cap, charged with 1
)

// Line is one counter with a limit.
type Line struct {
	Key   string
	Kind  string
	Limit int64
	TTL   time.Duration // 0 = no expiry
}

// Request asks to reserve Amount against all lines atomically.
type Request struct {
	Lines        []Line
	Amount       int64 // reward cost in paise
	AllowPartial bool  // grant less than Amount if a money budget is nearly used up
}

// Result of a reservation.
type Result struct {
	OK        bool
	Granted   int64  // amount actually reserved (may be < requested when partial)
	FailedKey string // first line that blocked the reservation
}

// Store reserves and releases budget atomically.
type Store interface {
	Reserve(ctx context.Context, req Request) (Result, error)
	Release(ctx context.Context, lines []domain.BudgetLine) error
	Usage(ctx context.Context, keys []string) (map[string]int64, error)
}

// Key prefix; the {c<ID>} hash tag keeps every key of a campaign in one
// Redis Cluster slot so the Lua script can touch them together.
func campaignTag(id int64) string { return fmt.Sprintf("re:{c%d}", id) }

// TotalKey returns the key of the campaign's lifetime money budget.
func TotalKey(id int64) string { return campaignTag(id) + ":b:total" }

// DailyKey returns the key of the campaign's money budget for a day (yyyymmdd).
func DailyKey(id int64, day string) string { return campaignTag(id) + ":b:d:" + day }

// MonthlyKey returns the key of the campaign's money budget for a month (yyyymm).
func MonthlyKey(id int64, month string) string { return campaignTag(id) + ":b:m:" + month }

// CountKey returns the key of the campaign's reward-count cap.
func CountKey(id int64) string { return campaignTag(id) + ":n:total" }

const (
	dayTTL   = 3 * 24 * time.Hour
	monthTTL = 70 * 24 * time.Hour
)

// Lines builds the budget lines that apply to a campaign for a user at time t.
// Only configured (non-zero) limits produce a line.
func Lines(c *domain.Campaign, userID string, t time.Time, loc *time.Location) []Line {
	day, month := schedule.WindowKeys(t, loc)
	tag := campaignTag(c.ID)
	b := c.Budget
	var out []Line
	add := func(limit int64, key, kind string, ttl time.Duration) {
		if limit > 0 {
			out = append(out, Line{Key: key, Kind: kind, Limit: limit, TTL: ttl})
		}
	}
	add(int64(b.TotalBudget), TotalKey(c.ID), KindAmount, 0)
	add(int64(b.DailyBudget), DailyKey(c.ID, day), KindAmount, dayTTL)
	add(int64(b.MonthlyBudget), MonthlyKey(c.ID, month), KindAmount, monthTTL)
	add(int64(b.UserTotalBudget), tag+":u:"+userID+":b:total", KindAmount, 0)
	add(int64(b.UserDailyBudget), tag+":u:"+userID+":b:d:"+day, KindAmount, dayTTL)
	add(int64(b.UserMonthlyBudget), tag+":u:"+userID+":b:m:"+month, KindAmount, monthTTL)
	add(b.MaxRewardsTotal, CountKey(c.ID), KindCount, 0)
	add(b.MaxRewardsPerUser, tag+":u:"+userID+":n:total", KindCount, 0)
	add(b.MaxRewardsPerUserDaily, tag+":u:"+userID+":n:d:"+day, KindCount, dayTTL)
	add(b.MaxRewardsPerUserMonthly, tag+":u:"+userID+":n:m:"+month, KindCount, monthTTL)
	return out
}

// ToBudgetLines converts reserved lines to records kept with the reward.
func ToBudgetLines(lines []Line, granted int64) []domain.BudgetLine {
	out := make([]domain.BudgetLine, 0, len(lines))
	for _, l := range lines {
		amt := granted
		if l.Kind == KindCount {
			amt = 1
		}
		out = append(out, domain.BudgetLine{Key: l.Key, Kind: l.Kind, Amount: amt})
	}
	return out
}

// MemoryStore is a goroutine-safe in-memory Store.
type MemoryStore struct {
	mu      sync.Mutex
	values  map[string]int64
	expires map[string]time.Time
	now     func() time.Time
}

// NewMemoryStore returns an empty in-memory store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{values: map[string]int64{}, expires: map[string]time.Time{}, now: time.Now}
}

func (m *MemoryStore) get(key string) int64 {
	if exp, ok := m.expires[key]; ok && !m.now().Before(exp) {
		delete(m.values, key)
		delete(m.expires, key)
	}
	return m.values[key]
}

// Reserve checks every line and charges all of them, or none.
func (m *MemoryStore) Reserve(_ context.Context, req Request) (Result, error) {
	if req.Amount < 0 {
		return Result{}, fmt.Errorf("negative amount")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	grant := req.Amount
	for _, l := range req.Lines {
		cur := m.get(l.Key)
		if l.Kind == KindCount {
			if cur+1 > l.Limit {
				return Result{FailedKey: l.Key}, nil
			}
			continue
		}
		rem := l.Limit - cur
		if rem < grant {
			if req.AllowPartial && rem > 0 {
				grant = rem
			} else {
				return Result{FailedKey: l.Key}, nil
			}
		}
	}
	for _, l := range req.Lines {
		inc := grant
		if l.Kind == KindCount {
			inc = 1
		}
		m.values[l.Key] = m.get(l.Key) + inc
		if l.TTL > 0 {
			if _, ok := m.expires[l.Key]; !ok {
				m.expires[l.Key] = m.now().Add(l.TTL)
			}
		}
	}
	return Result{OK: true, Granted: grant}, nil
}

// Release gives back what a reward reserved (floored at zero).
func (m *MemoryStore) Release(_ context.Context, lines []domain.BudgetLine) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, l := range lines {
		if _, ok := m.values[l.Key]; !ok {
			continue
		}
		v := m.get(l.Key) - l.Amount
		if v < 0 {
			v = 0
		}
		m.values[l.Key] = v
	}
	return nil
}

// Usage returns the current value of each key.
func (m *MemoryStore) Usage(_ context.Context, keys []string) (map[string]int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]int64, len(keys))
	for _, k := range keys {
		out[k] = m.get(k)
	}
	return out, nil
}
