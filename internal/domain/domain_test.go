package domain

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestParseMoney_Valid(t *testing.T) {
	cases := map[string]Money{"12": 1200, "12.5": 1250, "12.50": 1250, "0.01": 1, ".5": 50, "-3.25": -325, "10.500": 1050, "+7": 700}
	for in, want := range cases {
		got, err := ParseMoney(in)
		if err != nil || got != want {
			t.Errorf("ParseMoney(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
}

func TestParseMoney_Invalid(t *testing.T) {
	for _, in := range []string{"", "abc", "1.234", "1.2.3", "12a"} {
		if _, err := ParseMoney(in); err == nil {
			t.Errorf("ParseMoney(%q) expected error", in)
		}
	}
}

func TestMoneyJSON_RoundTrip(t *testing.T) {
	type wrap struct {
		A Money `json:"a"`
	}
	b, _ := json.Marshal(wrap{A: 1250})
	if string(b) != `{"a":12.5}` {
		t.Fatalf("marshal = %s", b)
	}
	var w wrap
	for _, in := range []string{`{"a":12.5}`, `{"a":"12.50"}`, `{"a":1.25e1}`} {
		if err := json.Unmarshal([]byte(in), &w); err != nil || w.A != 1250 {
			t.Errorf("unmarshal %s = %v %v", in, w.A, err)
		}
	}
	if err := json.Unmarshal([]byte(`{"a":"x"}`), &w); err == nil {
		t.Error("expected error for non-numeric string")
	}
	if err := json.Unmarshal([]byte(`{"a":1.999}`), &w); err == nil {
		t.Error("expected error for 3 decimals")
	}
	b, _ = json.Marshal(wrap{A: 0})
	if string(b) != `{"a":0}` {
		t.Errorf("zero marshal = %s", b)
	}
}

func TestMoneyString(t *testing.T) {
	if Money(-5).String() != "-0.05" || Money(100005).String() != "1000.05" {
		t.Error("unexpected String()")
	}
}

func validCampaign() Campaign {
	return Campaign{Code: "UPI-5", Name: "UPI 5%", Reward: RewardConfig{Type: RewardCashbackFixed, FixedAmount: 100}}
}

func TestCampaignValidate_OK(t *testing.T) {
	c := validCampaign()
	end := time.Now().Add(48 * time.Hour)
	c.EndAt = &end
	c.Nth = NthConfig{Mode: NthEvery, N: 5, Scope: ScopeMonthly}
	c.Schedule = ScheduleConfig{Mode: ReleaseDelayed, DelayDays: 7}
	c.Expiry = ExpiryConfig{Mode: ExpiryDaysAfter, Days: 30}
	c.Budget = BudgetConfig{TotalBudget: Rupees(1000), DailyBudget: Rupees(100)}
	if errs := c.ValidateBasics(); len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
}

func TestCampaignValidate_Errors(t *testing.T) {
	start := time.Now()
	end := start.Add(-time.Hour)
	c := Campaign{Code: "a b", Priority: -1, StartAt: &start, EndAt: &end,
		Budget:   BudgetConfig{TotalBudget: 100, DailyBudget: 200, UserTotalBudget: -1, MaxRewardsPerUser: -2},
		Nth:      NthConfig{Mode: NthEvery, N: 0, Scope: "WEEKLY"},
		Schedule: ScheduleConfig{Mode: ReleaseFixedDate},
		Expiry:   ExpiryConfig{Mode: ExpiryDaysAfter, Days: 0},
	}
	errs := c.ValidateBasics()
	want := []string{"name", "code", "priority", "endAt", "budget.dailyBudget", "budget.userTotalBudget", "budget.maxRewardsPerUser", "nth.n", "nth.scope", "schedule.date", "expiry.days"}
	got := map[string]bool{}
	for _, e := range errs {
		got[e.Field] = true
	}
	for _, f := range want {
		if !got[f] {
			t.Errorf("expected error on %s; got %v", f, errs)
		}
	}
}

func TestCampaignValidate_UnknownModesAndEndOfCampaign(t *testing.T) {
	c := validCampaign()
	c.Nth.Mode = "SOMETIMES"
	c.Schedule.Mode = ReleaseEndOfCampaign
	c.Expiry.Mode = "LATER"
	errs := c.ValidateBasics()
	if len(errs) != 3 {
		t.Fatalf("want 3 errors, got %v", errs)
	}
}

func TestCampaignActiveAt(t *testing.T) {
	now := time.Now()
	s, e := now.Add(-time.Hour), now.Add(time.Hour)
	c := Campaign{StartAt: &s, EndAt: &e}
	if !c.ActiveAt(now) || c.ActiveAt(now.Add(2*time.Hour)) || c.ActiveAt(now.Add(-2*time.Hour)) {
		t.Error("ActiveAt window wrong")
	}
	if !(&Campaign{}).ActiveAt(now) {
		t.Error("open campaign should be active")
	}
}

func TestTransactionValidate(t *testing.T) {
	ok := Transaction{TransactionID: "T1", UserID: "U1", Amount: 100, Currency: "INR"}
	if errs := ok.Validate(); len(errs) != 0 {
		t.Fatalf("unexpected %v", errs)
	}
	bad := Transaction{TransactionID: strings.Repeat("x", 65), Amount: -1, Currency: "RUPEE"}
	if errs := bad.Validate(); len(errs) != 4 {
		t.Fatalf("want 4 errors, got %v", errs)
	}
}

func TestValidationErrorHelpers(t *testing.T) {
	v := &ValidationError{}
	if v.OrNil() != nil {
		t.Fatal("empty should be nil")
	}
	v.Merge("reward", []FieldError{{Field: "percent", Message: "bad"}, {Message: "root"}})
	if v.Errors[0].Field != "reward.percent" || v.Errors[1].Field != "reward" || v.OrNil() == nil || !strings.Contains(v.Error(), "reward.percent: bad") {
		t.Fatalf("merge wrong: %+v", v.Errors)
	}
}

func TestEvaluationResultTotals(t *testing.T) {
	r := EvaluationResult{Rewards: []Reward{{Value: RewardValue{Cashback: 100, Points: 5}}, {Value: RewardValue{Cashback: 50}}}}
	r.Recalculate()
	if r.TotalCashback != 150 || r.TotalPoints != 5 || r.Outcome() != "REWARDED" {
		t.Fatalf("totals wrong %+v", r)
	}
	if (&EvaluationResult{}).Outcome() != "NO_REWARD" {
		t.Fatal("empty outcome")
	}
}
