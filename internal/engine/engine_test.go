package engine

import (
	"context"
	"testing"
	"time"

	"rewardengine/internal/budget"
	"rewardengine/internal/counter"
	"rewardengine/internal/domain"
	"rewardengine/internal/reward"
	"rewardengine/internal/schedule"
)

var ist, _ = time.LoadLocation("Asia/Kolkata")
var fixedNow = time.Date(2026, 12, 16, 12, 0, 0, 0, ist)

type fixedRandom int

func (f fixedRandom) Intn(n int) int { return int(f) % n }

func newEngine() *Engine {
	return &Engine{Rewards: reward.NewRegistry(), Budgets: budget.NewMemoryStore(), Counters: counter.NewMemoryStore(),
		Random: fixedRandom(0), Schedule: schedule.Calculator{Loc: ist}, Loc: ist, Now: func() time.Time { return fixedNow }}
}

func compiled(t *testing.T, cs ...*domain.Campaign) []*CompiledCampaign {
	t.Helper()
	out := []*CompiledCampaign{}
	for _, c := range cs {
		if c.Status == "" {
			c.Status = domain.StatusActive
		}
		cc, err := Compile(c)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, cc)
	}
	SortByPriority(out)
	return out
}

func upiRule() *domain.Condition {
	return &domain.Condition{Type: "group", Children: []domain.Condition{{Type: "rule", Field: "txnType", Operator: "eq", Value: "UPI"}}}
}

func txn(id, user string, rupees int64, typ string) *domain.Transaction {
	return &domain.Transaction{TransactionID: id, UserID: user, Amount: domain.Rupees(rupees), TxnType: typ, Timestamp: fixedNow}
}

var ctx = context.Background()

func TestEvaluate_RewardsMatchingCampaign(t *testing.T) {
	e := newEngine()
	c := &domain.Campaign{ID: 1, Code: "UPI5", Name: "UPI 5%", Conditions: upiRule(),
		Reward:   domain.RewardConfig{Type: domain.RewardCashbackPercent, Percent: 5, MaxAmount: domain.Rupees(50)},
		Schedule: domain.ScheduleConfig{Mode: domain.ReleaseDelayed, DelayDays: 7},
		Expiry:   domain.ExpiryConfig{Mode: domain.ExpiryDaysAfter, Days: 30}}
	res, err := e.Evaluate(ctx, txn("T1", "U1", 400, "UPI"), compiled(t, c), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rewards) != 1 || res.TotalCashback != domain.Rupees(20) {
		t.Fatalf("%+v", res)
	}
	r := res.Rewards[0]
	if r.Status != domain.RewardPending || !r.AvailableAt.Equal(fixedNow.AddDate(0, 0, 7)) || !r.ExpiresAt.Equal(fixedNow.AddDate(0, 0, 37)) {
		t.Fatalf("schedule: %+v", r)
	}
	if res.Decisions[0].Outcome != domain.DecisionRewarded {
		t.Fatal(res.Decisions)
	}
}

func TestEvaluate_NotEligibleAndInactive(t *testing.T) {
	e := newEngine()
	c1 := &domain.Campaign{ID: 1, Conditions: upiRule(), Reward: domain.RewardConfig{Type: domain.RewardCashbackFixed, FixedAmount: 100}}
	c2 := &domain.Campaign{ID: 2, Status: domain.StatusPaused, Reward: domain.RewardConfig{Type: domain.RewardCashbackFixed, FixedAmount: 100}}
	end := fixedNow.Add(-time.Hour)
	c3 := &domain.Campaign{ID: 3, EndAt: &end, Reward: domain.RewardConfig{Type: domain.RewardCashbackFixed, FixedAmount: 100}}
	res, _ := e.Evaluate(ctx, txn("T1", "U1", 400, "CARD"), compiled(t, c1, c2, c3), Options{})
	if len(res.Rewards) != 0 {
		t.Fatalf("no reward expected: %+v", res.Rewards)
	}
	if len(res.Decisions) != 2 || res.Decisions[0].Outcome != domain.DecisionNotEligible || res.Decisions[1].Outcome != domain.DecisionNotInWindow {
		t.Fatalf("decisions %+v", res.Decisions)
	}
	// dry run of a paused campaign with IgnoreStatus
	res, _ = e.Evaluate(ctx, txn("T2", "U1", 400, "CARD"), compiled(t, c2), Options{IgnoreStatus: true})
	if len(res.Rewards) != 1 {
		t.Fatal("IgnoreStatus should evaluate paused campaign")
	}
}

func TestEvaluate_EveryFifthTransaction(t *testing.T) {
	e := newEngine()
	c := &domain.Campaign{ID: 5, Conditions: upiRule(), Nth: domain.NthConfig{Mode: domain.NthEvery, N: 5, Scope: domain.ScopeMonthly},
		Reward: domain.RewardConfig{Type: domain.RewardCashbackFixed, FixedAmount: domain.Rupees(25)}}
	cs := compiled(t, c)
	rewarded := 0
	for i := 1; i <= 12; i++ {
		res, _ := e.Evaluate(ctx, txn("T", "U1", 100, "UPI"), cs, Options{})
		if len(res.Rewards) == 1 {
			rewarded++
			if i != 5 && i != 10 {
				t.Errorf("rewarded on #%d", i)
			}
		} else if res.Decisions[0].Outcome != domain.DecisionNthNotMatched || res.Decisions[0].NthCount != int64(i) {
			t.Errorf("#%d decision %+v", i, res.Decisions[0])
		}
	}
	// non-qualifying transactions do not move the counter
	e.Evaluate(ctx, txn("X", "U1", 100, "CARD"), cs, Options{})
	res, _ := e.Evaluate(ctx, txn("T13", "U1", 100, "UPI"), cs, Options{})
	if rewarded != 2 || res.Decisions[0].NthCount != 13 {
		t.Fatalf("rewarded %d, count %d", rewarded, res.Decisions[0].NthCount)
	}
	// other users have their own counter
	res, _ = e.Evaluate(ctx, txn("T", "U2", 100, "UPI"), cs, Options{})
	if res.Decisions[0].NthCount != 1 {
		t.Fatal("per-user counter")
	}
}

func TestEvaluate_FirstTransactionBonus(t *testing.T) {
	e := newEngine()
	c := &domain.Campaign{ID: 6, Nth: domain.NthConfig{Mode: domain.NthExact, N: 1}, Reward: domain.RewardConfig{Type: domain.RewardPointsFixed, Points: 100}}
	cs := compiled(t, c)
	r1, _ := e.Evaluate(ctx, txn("T1", "U1", 10, "UPI"), cs, Options{})
	r2, _ := e.Evaluate(ctx, txn("T2", "U1", 10, "UPI"), cs, Options{})
	if r1.TotalPoints != 100 || r2.TotalPoints != 0 {
		t.Fatalf("first-txn bonus: %d %d", r1.TotalPoints, r2.TotalPoints)
	}
}

func TestEvaluate_BudgetsPerUserAndCampaign(t *testing.T) {
	e := newEngine()
	c := &domain.Campaign{ID: 7, Reward: domain.RewardConfig{Type: domain.RewardCashbackFixed, FixedAmount: domain.Rupees(40)},
		Budget: domain.BudgetConfig{TotalBudget: domain.Rupees(200), UserDailyBudget: domain.Rupees(100)}}
	cs := compiled(t, c)
	got := map[string]int{}
	for _, u := range []string{"A", "A", "A", "B", "B", "C", "C"} {
		res, _ := e.Evaluate(ctx, txn("T", u, 500, "UPI"), cs, Options{})
		if len(res.Rewards) == 1 {
			got[u]++
		} else {
			got[u+":"+res.Decisions[0].Detail]++
		}
	}
	// A: 2 rewards (80) then user daily cap; B: 2 (160 total... 80+80=160) ; C: 1 more (200) then total budget
	if got["A"] != 2 || got["A:user daily budget used up"] != 1 || got["B"] != 2 || got["C"] != 1 || got["C:campaign total budget used up"] != 1 {
		t.Fatalf("budget outcomes %v", got)
	}
}

func TestEvaluate_DailyWindowResetsInDryRun(t *testing.T) {
	e := newEngine()
	c := &domain.Campaign{ID: 8, Reward: domain.RewardConfig{Type: domain.RewardCashbackFixed, FixedAmount: domain.Rupees(10)},
		Budget: domain.BudgetConfig{MaxRewardsPerUserDaily: 1}}
	cs := compiled(t, c)
	day1 := txn("T1", "U", 100, "UPI")
	day1b := txn("T2", "U", 100, "UPI")
	day2 := txn("T3", "U", 100, "UPI")
	day2.Timestamp = fixedNow.AddDate(0, 0, 1)
	n := 0
	for _, tx := range []*domain.Transaction{day1, day1b, day2} {
		res, _ := e.Evaluate(ctx, tx, cs, Options{})
		n += len(res.Rewards)
	}
	if n != 2 {
		t.Fatalf("one reward per day expected, got %d", n)
	}
}

func TestEvaluate_PartialBudget(t *testing.T) {
	e := newEngine()
	c := &domain.Campaign{ID: 9, Reward: domain.RewardConfig{Type: domain.RewardCashbackFixed, FixedAmount: domain.Rupees(30)},
		Budget: domain.BudgetConfig{TotalBudget: domain.Rupees(50), AllowPartial: true}}
	cs := compiled(t, c)
	e.Evaluate(ctx, txn("T1", "U", 100, "UPI"), cs, Options{})
	res, _ := e.Evaluate(ctx, txn("T2", "U", 100, "UPI"), cs, Options{})
	if len(res.Rewards) != 1 || !res.Rewards[0].Partial || res.TotalCashback != domain.Rupees(20) {
		t.Fatalf("partial: %+v", res.Rewards)
	}
	// points scale down to whole points
	p := &domain.Campaign{ID: 10, Reward: domain.RewardConfig{Type: domain.RewardPointsPerAmount, PointsPerUnit: 10, UnitAmount: domain.Rupees(100), PointValue: 100},
		Budget: domain.BudgetConfig{TotalBudget: domain.Rupees(15), AllowPartial: true}}
	cp := compiled(t, p)
	e.Evaluate(ctx, txn("T3", "U", 1000, "UPI"), cp, Options{}) // 100 pts = ₹100 > ₹15 → partial 15 pts
	res, _ = e.Evaluate(ctx, txn("T4", "U", 1000, "UPI"), cp, Options{})
	if len(res.Rewards) != 0 {
		t.Fatal("budget should be exhausted after partial")
	}
}

func TestEvaluate_PriorityExclusiveAndMaxPerTxn(t *testing.T) {
	e := newEngine()
	low := &domain.Campaign{ID: 1, Code: "LOW", Priority: 1, Reward: domain.RewardConfig{Type: domain.RewardCashbackFixed, FixedAmount: 100}}
	high := &domain.Campaign{ID: 2, Code: "HIGH", Priority: 10, Exclusive: true, Reward: domain.RewardConfig{Type: domain.RewardCashbackFixed, FixedAmount: 500}}
	res, _ := e.Evaluate(ctx, txn("T1", "U", 100, "UPI"), compiled(t, low, high), Options{})
	if len(res.Rewards) != 1 || res.Rewards[0].CampaignCode != "HIGH" || res.Decisions[1].Outcome != domain.DecisionSkippedByExcl {
		t.Fatalf("exclusive: %+v", res.Decisions)
	}
	high.Exclusive = false
	mid := &domain.Campaign{ID: 3, Code: "MID", Priority: 5, Reward: domain.RewardConfig{Type: domain.RewardCashbackFixed, FixedAmount: 200}}
	e.MaxRewardsPerTxn = 2
	res, _ = e.Evaluate(ctx, txn("T2", "U", 100, "UPI"), compiled(t, low, high, mid), Options{})
	if len(res.Rewards) != 2 || res.Decisions[2].Outcome != domain.DecisionMaxPerTxn || res.TotalCashback != 700 {
		t.Fatalf("max per txn: %+v", res.Decisions)
	}
}

func TestEvaluate_ScratchNoWinAndRelease(t *testing.T) {
	e := newEngine()
	c := &domain.Campaign{ID: 11, Reward: domain.RewardConfig{Type: domain.RewardScratchCard, Options: []domain.ScratchOption{{Label: "Better luck", Weight: 1}, {Label: "₹10", Amount: 1000, Weight: 1}}},
		Budget: domain.BudgetConfig{TotalBudget: 1000}}
	res, _ := e.Evaluate(ctx, txn("T1", "U", 100, "UPI"), compiled(t, c), Options{})
	if res.Decisions[0].Outcome != domain.DecisionNoWin {
		t.Fatalf("no-win: %+v", res.Decisions)
	}
	e.Random = fixedRandom(1)
	res, _ = e.Evaluate(ctx, txn("T2", "U", 100, "UPI"), compiled(t, c), Options{})
	if res.TotalCashback != 1000 {
		t.Fatal("win expected")
	}
	if err := e.ReleaseAll(ctx, res); err != nil {
		t.Fatal(err)
	}
	res, _ = e.Evaluate(ctx, txn("T3", "U", 100, "UPI"), compiled(t, c), Options{})
	if res.TotalCashback != 1000 {
		t.Fatal("budget should be free again after release")
	}
}

func TestCompile_InvalidConditions(t *testing.T) {
	_, err := Compile(&domain.Campaign{Conditions: &domain.Condition{Type: "rule", Field: "amount", Operator: "zz"}})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestDescribeKey(t *testing.T) {
	cases := map[string]string{
		"":                    "budget limit reached",
		"re:{c1}:u:U:n:total": "user reward-count limit reached",
		"re:{c1}:u:U:b:d:1":   "user daily budget used up",
		"re:{c1}:u:U:b:m:1":   "user monthly budget used up",
		"re:{c1}:u:U:b:total": "user total budget used up",
		"re:{c1}:n:total":     "campaign reward-count limit reached",
		"re:{c1}:b:d:1":       "campaign daily budget used up",
		"re:{c1}:b:m:1":       "campaign monthly budget used up",
		"re:{c1}:b:total":     "campaign total budget used up",
	}
	for k, want := range cases {
		if got := describeKey(k); got != want {
			t.Errorf("%q: %q", k, got)
		}
	}
}

func BenchmarkEvaluate(b *testing.B) {
	e := newEngine()
	var cs []*CompiledCampaign
	for i := 1; i <= 20; i++ {
		c := &domain.Campaign{ID: int64(i), Status: domain.StatusActive, Conditions: upiRule(), Reward: domain.RewardConfig{Type: domain.RewardCashbackPercent, Percent: 1}}
		cc, _ := Compile(c)
		cs = append(cs, cc)
	}
	tx := txn("T", "U", 500, "UPI")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		e.Evaluate(ctx, tx, cs, Options{})
	}
}
