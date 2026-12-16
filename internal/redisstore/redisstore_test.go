package redisstore

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"rewardengine/internal/budget"
	"rewardengine/internal/domain"
)

var ctx = context.Background()

// client returns a real Redis when REDIS_TEST_ADDR is set (integration), else miniredis.
func client(t *testing.T) (redis.UniversalClient, *miniredis.Miniredis) {
	t.Helper()
	if addr := os.Getenv("REDIS_TEST_ADDR"); addr != "" {
		c := redis.NewClient(&redis.Options{Addr: addr, DB: 15})
		if err := c.FlushDB(ctx).Err(); err != nil {
			t.Fatalf("redis: %v", err)
		}
		return c, nil
	}
	m := miniredis.RunT(t)
	return redis.NewClient(&redis.Options{Addr: m.Addr()}), m
}

func TestBudgetStore_ReserveRejectPartialRelease(t *testing.T) {
	c, _ := client(t)
	s := NewBudgetStore(c)
	lines := []budget.Line{{Key: "re:{c1}:b:total", Kind: budget.KindAmount, Limit: 100}, {Key: "re:{c1}:n:total", Kind: budget.KindCount, Limit: 3, TTL: time.Hour}}
	r, err := s.Reserve(ctx, budget.Request{Lines: lines, Amount: 70})
	if err != nil || !r.OK || r.Granted != 70 {
		t.Fatalf("reserve: %+v %v", r, err)
	}
	r, _ = s.Reserve(ctx, budget.Request{Lines: lines, Amount: 70})
	if r.OK || r.FailedKey != "re:{c1}:b:total" {
		t.Fatalf("expected rejection: %+v", r)
	}
	r, _ = s.Reserve(ctx, budget.Request{Lines: lines, Amount: 70, AllowPartial: true})
	if !r.OK || r.Granted != 30 {
		t.Fatalf("partial: %+v", r)
	}
	u, _ := s.Usage(ctx, []string{lines[0].Key, lines[1].Key, "nope"})
	if u[lines[0].Key] != 100 || u[lines[1].Key] != 2 || u["nope"] != 0 {
		t.Fatalf("usage %v", u)
	}
	if err := s.Release(ctx, budget.ToBudgetLines(lines, 30)); err != nil {
		t.Fatal(err)
	}
	u, _ = s.Usage(ctx, []string{lines[0].Key, lines[1].Key})
	if u[lines[0].Key] != 70 || u[lines[1].Key] != 1 {
		t.Fatalf("after release %v", u)
	}
	if ttl := c.TTL(ctx, lines[1].Key).Val(); ttl <= 0 {
		t.Fatalf("count key should keep its TTL, got %v", ttl)
	}
	s.Release(ctx, []domain.BudgetLine{{Key: lines[0].Key, Amount: 1000}})
	if u, _ := s.Usage(ctx, []string{lines[0].Key}); u[lines[0].Key] != 0 {
		t.Fatal("release should floor at 0")
	}
}

func TestBudgetStore_CountCapAndNoLines(t *testing.T) {
	c, _ := client(t)
	s := NewBudgetStore(c)
	lines := []budget.Line{{Key: "re:{c2}:u:U:n:total", Kind: budget.KindCount, Limit: 1}}
	if r, _ := s.Reserve(ctx, budget.Request{Lines: lines, Amount: 5}); !r.OK {
		t.Fatal("first should pass")
	}
	if r, _ := s.Reserve(ctx, budget.Request{Lines: lines, Amount: 5}); r.OK {
		t.Fatal("second should hit count cap")
	}
	if r, _ := s.Reserve(ctx, budget.Request{Amount: 5}); !r.OK || r.Granted != 5 {
		t.Fatal("no lines = unlimited")
	}
	if _, err := s.Reserve(ctx, budget.Request{Amount: -5}); err == nil {
		t.Fatal("negative should error")
	}
}

func TestBudgetStore_ConcurrentNeverOverspends(t *testing.T) {
	c, _ := client(t)
	s := NewBudgetStore(c)
	lines := []budget.Line{{Key: "re:{c3}:b:total", Kind: budget.KindAmount, Limit: 5000}, {Key: "re:{c3}:b:d:x", Kind: budget.KindAmount, Limit: 4000, TTL: time.Hour}}
	var granted, ok int64
	var wg sync.WaitGroup
	for i := 0; i < 300; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if r, err := s.Reserve(ctx, budget.Request{Lines: lines, Amount: 25}); err == nil && r.OK {
				atomic.AddInt64(&granted, r.Granted)
				atomic.AddInt64(&ok, 1)
			}
		}()
	}
	wg.Wait()
	if granted != 4000 || ok != 160 {
		t.Fatalf("granted %d in %d rewards; want exactly the daily limit 4000", granted, ok)
	}
}

func TestCounterStore(t *testing.T) {
	c, m := client(t)
	s := NewCounterStore(c)
	for i := 1; i <= 3; i++ {
		if v, err := s.Incr(ctx, "re:{c1}:nth:u:U:d:x", time.Hour); err != nil || v != int64(i) {
			t.Fatalf("incr %d: %d %v", i, v, err)
		}
	}
	if v, _ := s.Get(ctx, "re:{c1}:nth:u:U:d:x"); v != 3 {
		t.Fatal("get")
	}
	if v, _ := s.Get(ctx, "missing"); v != 0 {
		t.Fatal("missing should be 0")
	}
	if m != nil {
		m.FastForward(2 * time.Hour)
		if v, _ := s.Get(ctx, "re:{c1}:nth:u:U:d:x"); v != 0 {
			t.Fatal("daily counter should expire")
		}
	}
}

func TestLockerAndVersioner(t *testing.T) {
	c, _ := client(t)
	l := NewLocker(c, time.Minute)
	if ok, _ := l.Acquire(ctx, "T1"); !ok {
		t.Fatal("first acquire")
	}
	if ok, _ := l.Acquire(ctx, "T1"); ok {
		t.Fatal("second acquire must fail")
	}
	l.Release(ctx, "T1")
	if ok, _ := l.Acquire(ctx, "T1"); !ok {
		t.Fatal("acquire after release")
	}
	v := NewVersioner(c)
	if n, _ := v.Current(ctx); n != 0 {
		t.Fatal("initial version")
	}
	v.Bump(ctx)
	v.Bump(ctx)
	if n, _ := v.Current(ctx); n != 2 {
		t.Fatalf("version %d", n)
	}
	if err := Ping(ctx, c); err != nil {
		t.Fatal(err)
	}
}
