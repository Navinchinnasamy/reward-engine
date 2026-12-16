package budget

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"rewardengine/internal/domain"
)

var ctx = context.Background()
var ist, _ = time.LoadLocation("Asia/Kolkata")

func TestLines_OnlyConfiguredLimits(t *testing.T) {
	c := &domain.Campaign{ID: 7, Budget: domain.BudgetConfig{TotalBudget: 1000, UserDailyBudget: 50, MaxRewardsPerUserMonthly: 3}}
	ls := Lines(c, "U1", time.Date(2026, 12, 16, 12, 0, 0, 0, ist), ist)
	if len(ls) != 3 {
		t.Fatalf("want 3 lines, got %+v", ls)
	}
	if ls[0].Key != "re:{c7}:b:total" || ls[1].Key != "re:{c7}:u:U1:b:d:20261216" || ls[2].Key != "re:{c7}:u:U1:n:m:202612" || ls[2].Kind != KindCount {
		t.Fatalf("keys: %+v", ls)
	}
	if len(Lines(&domain.Campaign{ID: 1}, "U", time.Now(), ist)) != 0 {
		t.Fatal("no limits should mean no lines")
	}
	full := &domain.Campaign{ID: 2, Budget: domain.BudgetConfig{TotalBudget: 1, DailyBudget: 1, MonthlyBudget: 1, UserTotalBudget: 1, UserDailyBudget: 1, UserMonthlyBudget: 1, MaxRewardsTotal: 1, MaxRewardsPerUser: 1, MaxRewardsPerUserDaily: 1, MaxRewardsPerUserMonthly: 1}}
	if len(Lines(full, "U", time.Now(), ist)) != 10 {
		t.Fatal("all ten limits should produce lines")
	}
}

func TestMemory_ReserveWithinAndBeyondLimit(t *testing.T) {
	s := NewMemoryStore()
	lines := []Line{{Key: "a", Kind: KindAmount, Limit: 100}, {Key: "n", Kind: KindCount, Limit: 2}}
	if r, _ := s.Reserve(ctx, Request{Lines: lines, Amount: 60}); !r.OK || r.Granted != 60 {
		t.Fatalf("first: %+v", r)
	}
	if r, _ := s.Reserve(ctx, Request{Lines: lines, Amount: 60}); r.OK || r.FailedKey != "a" {
		t.Fatalf("second should fail on amount: %+v", r)
	}
	if r, _ := s.Reserve(ctx, Request{Lines: lines, Amount: 40}); !r.OK {
		t.Fatalf("exact fill should pass: %+v", r)
	}
	if r, _ := s.Reserve(ctx, Request{Lines: []Line{{Key: "n", Kind: KindCount, Limit: 2}}, Amount: 0}); r.OK || r.FailedKey != "n" {
		t.Fatalf("count cap: %+v", r)
	}
	u, _ := s.Usage(ctx, []string{"a", "n", "missing"})
	if u["a"] != 100 || u["n"] != 2 || u["missing"] != 0 {
		t.Fatalf("usage %v", u)
	}
}

func TestMemory_AllOrNothing(t *testing.T) {
	s := NewMemoryStore()
	lines := []Line{{Key: "big", Kind: KindAmount, Limit: 1000}, {Key: "small", Kind: KindAmount, Limit: 10}}
	if r, _ := s.Reserve(ctx, Request{Lines: lines, Amount: 50}); r.OK {
		t.Fatal("should fail")
	}
	if u, _ := s.Usage(ctx, []string{"big"}); u["big"] != 0 {
		t.Fatal("failed reservation must not charge any line")
	}
}

func TestMemory_PartialGrant(t *testing.T) {
	s := NewMemoryStore()
	lines := []Line{{Key: "a", Kind: KindAmount, Limit: 100}}
	s.Reserve(ctx, Request{Lines: lines, Amount: 80})
	r, _ := s.Reserve(ctx, Request{Lines: lines, Amount: 50, AllowPartial: true})
	if !r.OK || r.Granted != 20 {
		t.Fatalf("partial: %+v", r)
	}
	if r, _ := s.Reserve(ctx, Request{Lines: lines, Amount: 50, AllowPartial: true}); r.OK {
		t.Fatal("nothing left should fail even with partial")
	}
}

func TestMemory_ReleaseAndExpiry(t *testing.T) {
	s := NewMemoryStore()
	now := time.Now()
	s.now = func() time.Time { return now }
	lines := []Line{{Key: "d", Kind: KindAmount, Limit: 100, TTL: time.Hour}, {Key: "n", Kind: KindCount, Limit: 1}}
	r, _ := s.Reserve(ctx, Request{Lines: lines, Amount: 70})
	s.Release(ctx, ToBudgetLines(lines, r.Granted))
	u, _ := s.Usage(ctx, []string{"d", "n"})
	if u["d"] != 0 || u["n"] != 0 {
		t.Fatalf("release: %v", u)
	}
	s.Release(ctx, []domain.BudgetLine{{Key: "d", Amount: 999}, {Key: "never", Amount: 1}})
	if u, _ := s.Usage(ctx, []string{"d"}); u["d"] != 0 {
		t.Fatal("release must floor at zero")
	}
	s.Reserve(ctx, Request{Lines: lines[:1], Amount: 100})
	now = now.Add(2 * time.Hour)
	if r, _ := s.Reserve(ctx, Request{Lines: lines[:1], Amount: 100}); !r.OK {
		t.Fatal("window should have reset after TTL")
	}
	if _, err := s.Reserve(ctx, Request{Amount: -1}); err == nil {
		t.Fatal("negative amount should error")
	}
}

func TestMemory_ConcurrentNeverOverspends(t *testing.T) {
	s := NewMemoryStore()
	lines := []Line{{Key: "a", Kind: KindAmount, Limit: 10_000}}
	var granted int64
	var wg sync.WaitGroup
	for i := 0; i < 500; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if r, _ := s.Reserve(ctx, Request{Lines: lines, Amount: 30}); r.OK {
				atomic.AddInt64(&granted, r.Granted)
			}
		}()
	}
	wg.Wait()
	if granted > 10_000 || granted < 9_990 {
		t.Fatalf("granted %d", granted)
	}
}
