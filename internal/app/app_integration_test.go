package app

// Integration tests against real MySQL (or SQL Server) and Redis. They run
// only when IT_DB_DSN is set, for example:
//
//	IT_DB_DRIVER=mysql IT_DB_DSN='reward:reward_pass@tcp(127.0.0.1:3306)/reward_engine_it?parseTime=true&loc=UTC' \
//	IT_REDIS_ADDR=localhost:6379 go test ./internal/app/ -run Integration -v

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/redis/go-redis/v9"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"

	"rewardengine/internal/config"
	"rewardengine/internal/domain"
)

func itConfig(t *testing.T) config.Config {
	dsn := os.Getenv("IT_DB_DSN")
	if dsn == "" {
		t.Skip("set IT_DB_DSN (and IT_REDIS_ADDR) to run integration tests")
	}
	cfg := config.Default()
	cfg.Mode = "full"
	cfg.Database.Driver = os.Getenv("IT_DB_DRIVER")
	if cfg.Database.Driver == "" {
		cfg.Database.Driver = "mysql"
	}
	cfg.Database.DSN = dsn
	cfg.Redis.Enabled = true
	cfg.Redis.Addr = os.Getenv("IT_REDIS_ADDR")
	if cfg.Redis.Addr == "" {
		cfg.Redis.Addr = "localhost:6379"
	}
	cfg.Redis.DB = 14
	cfg.Security.ApprovalRequired = false
	cfg.Demo.Seed = true
	return cfg
}

// reset empties the test database and Redis DB 14 so every run starts clean.
func reset(t *testing.T, cfg config.Config) {
	if cfg.Database.Driver == "mysql" {
		db, err := gorm.Open(mysql.Open(cfg.Database.DSN), &gorm.Config{})
		if err != nil {
			t.Fatal(err)
		}
		for _, tbl := range []string{"rewards", "evaluations", "campaign_audits", "campaigns", "schema_migrations"} {
			db.Exec("DROP TABLE IF EXISTS " + tbl)
		}
		if s, _ := db.DB(); s != nil {
			s.Close()
		}
	}
	rdb := redis.NewClient(&redis.Options{Addr: cfg.Redis.Addr, DB: 14})
	rdb.FlushDB(context.Background())
	rdb.Close()
}

func post(t *testing.T, url string, body any) (int, map[string]any) {
	raw, _ := json.Marshal(body)
	resp, err := http.Post(url, "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Error(err)
		return 0, nil
	}
	defer resp.Body.Close()
	out := map[string]any{}
	b, _ := io.ReadAll(resp.Body)
	json.Unmarshal(b, &out)
	return resp.StatusCode, out
}

// Two "pods" share MySQL and Redis. Parallel payments for one user must never
// exceed the per-user daily cap, and retries of one transaction id on both
// pods must reward once.
func TestIntegration_TwoPodsShareBudgetsAndIdempotency(t *testing.T) {
	cfg := itConfig(t)
	reset(t, cfg)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx := context.Background()
	a1, err := Build(ctx, cfg, log, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a1.Close()
	cfg.Demo.Seed = false
	a2, err := Build(ctx, cfg, log, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer a2.Close()
	pods := []*httptest.Server{httptest.NewServer(a1.Handler), httptest.NewServer(a2.Handler)}
	defer pods[0].Close()
	defer pods[1].Close()

	// UPI-CASHBACK-5: 5% capped at ₹50 per payment, ₹100 per user per day.
	var wg sync.WaitGroup
	var rewarded atomic.Int64
	var cashbackPaise atomic.Int64
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			st, body := post(t, pods[i%2].URL+"/api/v1/evaluate", map[string]any{"transactionId": fmt.Sprintf("IT-%d", i), "userId": "IT-USER", "amount": 1000, "txnType": "UPI"})
			if st != 200 {
				t.Errorf("status %d %v", st, body)
				return
			}
			if c := body["totalCashback"].(float64); c > 0 {
				rewarded.Add(1)
				cashbackPaise.Add(int64(c * 100))
			}
		}(i)
	}
	wg.Wait()
	if got := cashbackPaise.Load(); got != int64(domain.Rupees(100)) || rewarded.Load() != 2 {
		t.Fatalf("user daily cap ₹100 broken across pods: %d paise in %d rewards", got, rewarded.Load())
	}

	var fresh atomic.Int64
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			st, body := post(t, pods[i%2].URL+"/api/v1/evaluate", map[string]any{"transactionId": "IT-RETRY", "userId": "IT-USER-2", "amount": 400, "txnType": "UPI"})
			if st == 200 && body["duplicate"] != true {
				fresh.Add(1)
			} else if st != 200 && st != 409 {
				t.Errorf("retry status %d %v", st, body)
			}
		}(i)
	}
	wg.Wait()
	if fresh.Load() != 1 {
		t.Fatalf("one transaction id must be evaluated once across pods, got %d", fresh.Load())
	}
	n, err := a1.DB.CountEvaluations(ctx, "")
	if err != nil || n != 201 {
		t.Fatalf("stored evaluations %d %v", n, err)
	}

	// A campaign approved on pod 1 reaches pod 2 through the Redis version bump.
	c, err := a1.Campaigns.Create(ctx, "it", &domain.Campaign{Code: "IT-P2P", Name: "P2P test", Priority: 5,
		Conditions: &domain.Condition{Type: "group", Logic: "AND", Children: []domain.Condition{{Type: "rule", Field: "txnType", Operator: "eq", Value: "P2P"}}},
		Reward:     domain.RewardConfig{Type: domain.RewardCashbackFixed, FixedAmount: domain.Rupees(7)}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a1.Campaigns.Transition(ctx, "it", c.ID, "submit", "", 0); err != nil {
		t.Fatal(err)
	}
	a2.Cache.Refresh(ctx)
	_, body := post(t, pods[1].URL+"/api/v1/evaluate", map[string]any{"transactionId": "IT-P2P-1", "userId": "U", "amount": 50, "txnType": "P2P"})
	if body["totalCashback"].(float64) != 7 {
		t.Fatalf("pod 2 did not pick up the new campaign: %v", body)
	}
}
