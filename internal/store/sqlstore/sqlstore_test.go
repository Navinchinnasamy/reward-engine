package sqlstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"rewardengine/internal/domain"
)

var ctx = context.Background()

// newStore opens SQLite in a temp dir, or the database in DB_TEST_DRIVER /
// DB_TEST_DSN (integration run against MySQL), with clean tables.
func newStore(t *testing.T) *Store {
	t.Helper()
	cfg := Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "test.db") + "?_pragma=busy_timeout(5000)"}
	if d := os.Getenv("DB_TEST_DRIVER"); d != "" {
		cfg = Config{Driver: d, DSN: os.Getenv("DB_TEST_DSN"), MaxOpenConns: 10}
	}
	s, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Driver != "sqlite" {
		for _, tbl := range []string{"rewards", "evaluations", "campaign_audits", "campaigns", "schema_migrations"} {
			s.db.Exec("DROP TABLE IF EXISTS " + tbl)
		}
	}
	if _, err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func sampleCampaign(code string) *domain.Campaign {
	now := time.Now().UTC().Truncate(time.Millisecond)
	end := now.Add(30 * 24 * time.Hour)
	return &domain.Campaign{Code: code, Name: "Test " + code, Status: domain.StatusDraft, Priority: 5, Exclusive: true, EndAt: &end,
		Conditions: &domain.Condition{Type: "group", Logic: "AND", Children: []domain.Condition{{Type: "rule", Field: "amount", Operator: "gte", Value: 100.0}}},
		Reward:     domain.RewardConfig{Type: domain.RewardCashbackPercent, Percent: 5, MaxAmount: 5000},
		Budget:     domain.BudgetConfig{TotalBudget: domain.Rupees(10000), UserDailyBudget: domain.Rupees(100)},
		Nth:        domain.NthConfig{Mode: domain.NthEvery, N: 3, Scope: domain.ScopeMonthly},
		Expiry:     domain.ExpiryConfig{Mode: domain.ExpiryDaysAfter, Days: 30},
		Tags:       []string{"upi"}, Version: 1, CreatedBy: "maker", UpdatedBy: "maker", CreatedAt: now, UpdatedAt: now}
}

func TestMigrate_Idempotent(t *testing.T) {
	s := newStore(t)
	applied, err := s.Migrate(ctx)
	if err != nil || len(applied) != 0 {
		t.Fatalf("second migrate should apply nothing: %v %v", applied, err)
	}
	if s.Ping(ctx) != nil {
		t.Fatal("ping")
	}
}

func TestOpen_UnknownDriver(t *testing.T) {
	if _, err := Open(Config{Driver: "oracle"}); err == nil {
		t.Fatal("expected error")
	}
}

func TestCampaignCRUD_AndOptimisticLock(t *testing.T) {
	s := newStore(t)
	c := sampleCampaign("UPI-CB")
	if err := s.CreateCampaign(ctx, c); err != nil || c.ID == 0 {
		t.Fatalf("create: %v", err)
	}
	if err := s.CreateCampaign(ctx, sampleCampaign("UPI-CB")); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("duplicate code should conflict, got %v", err)
	}
	got, err := s.GetCampaign(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Reward.Percent != 5 || got.Budget.UserDailyBudget != domain.Rupees(100) || got.Nth.N != 3 || !got.Exclusive || got.Conditions == nil || got.EndAt == nil || got.Tags[0] != "upi" {
		t.Fatalf("round trip lost data: %+v", got)
	}
	got.Name = "Renamed"
	got.Status = domain.StatusActive
	if err := s.UpdateCampaign(ctx, got, 1); err != nil || got.Version != 2 {
		t.Fatalf("update: %v v%d", err, got.Version)
	}
	stale := *got
	if err := s.UpdateCampaign(ctx, &stale, 1); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("stale update should conflict, got %v", err)
	}
	missing := *got
	missing.ID = 99999
	if err := s.UpdateCampaign(ctx, &missing, 1); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing should be not found, got %v", err)
	}
	if _, err := s.GetCampaign(ctx, 4242); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("get missing")
	}
	s.CreateCampaign(ctx, sampleCampaign("CARD-PTS"))
	all, _ := s.ListCampaigns(ctx, CampaignFilter{})
	act, _ := s.ListCampaigns(ctx, CampaignFilter{Statuses: []domain.CampaignStatus{domain.StatusActive}})
	srch, _ := s.ListCampaigns(ctx, CampaignFilter{Search: "renam"})
	if len(all) != 2 || len(act) != 1 || len(srch) != 1 {
		t.Fatalf("list: %d %d %d", len(all), len(act), len(srch))
	}
}

func TestAudit(t *testing.T) {
	s := newStore(t)
	c := sampleCampaign("AUD-1")
	s.CreateCampaign(ctx, c)
	s.AddAudit(ctx, &AuditEntry{CampaignID: c.ID, Action: "CREATED", Actor: "maker", CreatedAt: time.Now()})
	s.AddAudit(ctx, &AuditEntry{CampaignID: c.ID, Action: "APPROVED", Actor: "checker", Note: "ok", CreatedAt: time.Now()})
	list, err := s.ListAudit(ctx, c.ID)
	if err != nil || len(list) != 2 || list[0].Action != "APPROVED" {
		t.Fatalf("audit: %+v %v", list, err)
	}
}

func evalResult(txnID, user string, campaignID int64, status domain.RewardStatus, avail time.Time, exp *time.Time) (*domain.Transaction, *domain.EvaluationResult) {
	now := time.Now().UTC().Truncate(time.Millisecond)
	txn := &domain.Transaction{TransactionID: txnID, UserID: user, Amount: 50000, TxnType: "UPI", Timestamp: now}
	res := &domain.EvaluationResult{TransactionID: txnID, UserID: user, EvaluatedAt: now,
		Decisions: []domain.Decision{{CampaignID: campaignID, Outcome: domain.DecisionRewarded}},
		Rewards: []domain.Reward{{TransactionID: txnID, UserID: user, CampaignID: campaignID, CampaignCode: "C", CampaignName: "Camp",
			RewardType: domain.RewardCashbackFixed, Value: domain.RewardValue{Cashback: 2500, Cost: 2500, Label: "₹25 cashback"},
			Status: status, AvailableAt: avail, ExpiresAt: exp, CreatedAt: now,
			BudgetLines: []domain.BudgetLine{{Key: "re:{c1}:b:total", Kind: "amount", Amount: 2500}}}}}
	res.Recalculate()
	return txn, res
}

func TestEvaluationSaveFindAndDuplicate(t *testing.T) {
	s := newStore(t)
	now := time.Now().UTC()
	txn, res := evalResult("TXN-1", "U1", 1, domain.RewardAvailable, now, nil)
	if err := s.SaveEvaluation(ctx, txn, res, 1500*time.Microsecond, "20261216"); err != nil {
		t.Fatal(err)
	}
	if res.Rewards[0].ID == 0 {
		t.Fatal("reward id not set")
	}
	if err := s.SaveEvaluation(ctx, txn, res, 0, "20261216"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("duplicate should conflict: %v", err)
	}
	got, err := s.FindEvaluation(ctx, "TXN-1")
	if err != nil || len(got.Rewards) != 1 || got.TotalCashback != 2500 || got.Rewards[0].BudgetLines[0].Amount != 2500 || len(got.Decisions) != 1 {
		t.Fatalf("find: %+v %v", got, err)
	}
	if _, err := s.FindEvaluation(ctx, "NOPE"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal("missing evaluation")
	}
	// no-reward evaluation
	txn2, res2 := evalResult("TXN-2", "U1", 1, domain.RewardAvailable, now, nil)
	res2.Rewards = nil
	res2.Recalculate()
	if err := s.SaveEvaluation(ctx, txn2, res2, 0, "20261216"); err != nil {
		t.Fatal(err)
	}
}

func TestRewardLifecycle_ReleaseExpireReverseSearch(t *testing.T) {
	s := newStore(t)
	now := time.Now().UTC()
	past := now.Add(-time.Hour)
	future := now.Add(24 * time.Hour)
	t1, r1 := evalResult("P1", "U1", 1, domain.RewardPending, past, &future) // due for release
	t2, r2 := evalResult("P2", "U1", 1, domain.RewardPending, future, nil)   // not yet
	t3, r3 := evalResult("A1", "U2", 2, domain.RewardAvailable, past, &past) // due for expiry
	t4, r4 := evalResult("A2", "U2", 2, domain.RewardAvailable, past, nil)   // to reverse
	for _, p := range []struct {
		t *domain.Transaction
		r *domain.EvaluationResult
	}{{t1, r1}, {t2, r2}, {t3, r3}, {t4, r4}} {
		if err := s.SaveEvaluation(ctx, p.t, p.r, 0, "20261216"); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := s.ReleaseDue(ctx, now); err != nil || n != 1 {
		t.Fatalf("release %d %v", n, err)
	}
	if n, err := s.ExpireDue(ctx, now); err != nil || n != 1 {
		t.Fatalf("expire %d %v", n, err)
	}
	if n, err := s.MarkReversed(ctx, []int64{r4.Rewards[0].ID, r3.Rewards[0].ID}, "refund", now); err != nil || n != 1 {
		t.Fatalf("reverse should touch only the available one: %d %v", n, err)
	}
	if n, _ := s.MarkReversed(ctx, nil, "", now); n != 0 {
		t.Fatal("empty reverse")
	}
	list, total, err := s.SearchRewards(ctx, RewardFilter{UserID: "U2"})
	if err != nil || total != 2 || len(list) != 2 {
		t.Fatalf("search user: %d %v", total, err)
	}
	_, total, _ = s.SearchRewards(ctx, RewardFilter{Status: string(domain.RewardAvailable)})
	if total != 1 {
		t.Fatalf("available count %d", total)
	}
	_, total, _ = s.SearchRewards(ctx, RewardFilter{CampaignID: 1, TransactionID: "P2", Limit: 1000})
	if total != 1 {
		t.Fatalf("filter %d", total)
	}

	days, err := s.DailyStats(ctx, "20261201")
	if err != nil || len(days) != 1 || days[0].Evaluations != 4 || days[0].Rewards != 3 || days[0].Cashback != 7500 {
		t.Fatalf("daily stats %+v %v", days, err)
	}
	cs, err := s.CampaignStats(ctx, "")
	if err != nil || len(cs) != 2 {
		t.Fatalf("campaign stats %+v %v", cs, err)
	}
	byType, err := s.GroupedRewards(ctx, "reward_type", "20261201")
	if err != nil || len(byType) != 1 || byType[0].Count != 4 || byType[0].Key != "CASHBACK_FIXED" {
		t.Fatalf("by type %+v %v", byType, err)
	}
	byStatus, err := s.GroupedRewards(ctx, "status", "")
	if err != nil || len(byStatus) != 4 {
		t.Fatalf("by status %+v %v", byStatus, err)
	}
	if _, err := s.GroupedRewards(ctx, "user_id; DROP TABLE x", ""); err == nil {
		t.Fatal("unsafe column must be rejected")
	}
	if n, _ := s.CountEvaluations(ctx, "20261216"); n != 4 {
		t.Fatalf("count evaluations %d", n)
	}
}
