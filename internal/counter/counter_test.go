package counter

import (
	"context"
	"sync"
	"testing"
	"time"

	"rewardengine/internal/domain"
)

var ist, _ = time.LoadLocation("Asia/Kolkata")

func TestMatches(t *testing.T) {
	every5 := domain.NthConfig{Mode: domain.NthEvery, N: 5}
	exact1 := domain.NthConfig{Mode: domain.NthExact, N: 1}
	first3 := domain.NthConfig{Mode: domain.NthFirstN, N: 3}
	cases := []struct {
		cfg   domain.NthConfig
		count int64
		want  bool
	}{
		{every5, 5, true}, {every5, 10, true}, {every5, 4, false}, {every5, 6, false},
		{exact1, 1, true}, {exact1, 2, false},
		{first3, 1, true}, {first3, 3, true}, {first3, 4, false},
		{domain.NthConfig{}, 99, true}, {domain.NthConfig{Mode: domain.NthNone}, 1, true},
		{domain.NthConfig{Mode: domain.NthEvery, N: 0}, 5, false},
		{every5, 0, false}, {domain.NthConfig{Mode: "ODD", N: 2}, 2, false},
	}
	for _, tc := range cases {
		if got := Matches(tc.cfg, tc.count); got != tc.want {
			t.Errorf("%+v count %d: got %v", tc.cfg, tc.count, got)
		}
	}
}

func TestKey_Scopes(t *testing.T) {
	ts := time.Date(2026, 12, 16, 10, 0, 0, 0, ist)
	c := &domain.Campaign{ID: 3}
	if k, ttl := Key(c, "U9", ts, ist); k != "re:{c3}:nth:u:U9:all" || ttl != 0 {
		t.Errorf("lifetime %s %v", k, ttl)
	}
	c.Nth.Scope = domain.ScopeDaily
	if k, ttl := Key(c, "U9", ts, ist); k != "re:{c3}:nth:u:U9:d:20261216" || ttl == 0 {
		t.Errorf("daily %s", k)
	}
	c.Nth.Scope = domain.ScopeMonthly
	if k, _ := Key(c, "U9", ts, ist); k != "re:{c3}:nth:u:U9:m:202612" {
		t.Errorf("monthly %s", k)
	}
}

func TestMemoryStore(t *testing.T) {
	s := NewMemoryStore()
	now := time.Now()
	s.now = func() time.Time { return now }
	ctx := context.Background()
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); s.Incr(ctx, "k", time.Hour) }()
	}
	wg.Wait()
	if v, _ := s.Get(ctx, "k"); v != 100 {
		t.Fatalf("got %d", v)
	}
	now = now.Add(2 * time.Hour)
	if v, _ := s.Get(ctx, "k"); v != 0 {
		t.Fatalf("expired counter should reset, got %d", v)
	}
	if v, _ := s.Incr(ctx, "k", 0); v != 1 {
		t.Fatalf("after reset %d", v)
	}
}
