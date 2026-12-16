package service

import (
	"context"
	"fmt"
	"time"

	"rewardengine/internal/domain"
	"rewardengine/internal/store"
)

func rule(field, op string, value any) domain.Condition {
	return domain.Condition{Type: "rule", Field: field, Operator: op, Value: value}
}

func all(children ...domain.Condition) *domain.Condition {
	return &domain.Condition{Type: "group", Logic: "AND", Children: children}
}

// DemoCampaigns returns the seven campaigns used in the live demo. They cover
// every reward type, budget level, Nth rule and release schedule.
func DemoCampaigns(now time.Time, loc *time.Location) []*domain.Campaign {
	monthStart := time.Date(now.In(loc).Year(), now.In(loc).Month(), 1, 0, 0, 0, 0, loc).UTC()
	in90 := now.Add(90 * 24 * time.Hour).UTC()
	return []*domain.Campaign{
		{Code: "UPI-CASHBACK-5", Name: "5% UPI cashback", Description: "5% back on UPI payments of ₹100 or more, up to ₹50 a payment.", Priority: 50,
			StartAt: &monthStart, EndAt: &in90, Tags: []string{"upi", "always-on"},
			Conditions: all(rule("txnType", "eq", "UPI"), rule("amount", "gte", 100.0)),
			Reward:     domain.RewardConfig{Type: domain.RewardCashbackPercent, Percent: 5, MaxAmount: domain.Rupees(50)},
			Budget: domain.BudgetConfig{TotalBudget: domain.Rupees(50000), DailyBudget: domain.Rupees(5000), UserDailyBudget: domain.Rupees(100),
				UserMonthlyBudget: domain.Rupees(500), AllowPartial: true}},
		{Code: "BILLPAY-EVERY-5TH", Name: "Every 5th bill payment gets ₹25", Description: "Fixed ₹25 on every 5th bill payment, unlocked after 7 days.", Priority: 60,
			StartAt: &monthStart, EndAt: &in90, Tags: []string{"bill-pay", "nth"},
			Conditions: all(rule("txnType", "eq", "BILL_PAY")),
			Reward:     domain.RewardConfig{Type: domain.RewardCashbackFixed, FixedAmount: domain.Rupees(25)},
			Budget:     domain.BudgetConfig{TotalBudget: domain.Rupees(20000), MaxRewardsPerUserMonthly: 4},
			Nth:        domain.NthConfig{Mode: domain.NthEvery, N: 5, Scope: domain.ScopeLifetime},
			Schedule:   domain.ScheduleConfig{Mode: domain.ReleaseDelayed, DelayDays: 7},
			Expiry:     domain.ExpiryConfig{Mode: domain.ExpiryDaysAfter, Days: 90}},
		{Code: "WELCOME-100-POINTS", Name: "Welcome: 100 points on first payment", Description: "New users get 100 points on their first payment.", Priority: 90,
			StartAt: &monthStart, Tags: []string{"onboarding"},
			Conditions: all(rule("isNewUser", "eq", "true")),
			Reward:     domain.RewardConfig{Type: domain.RewardPointsFixed, Points: 100},
			Budget:     domain.BudgetConfig{MaxRewardsTotal: 10000, MaxRewardsPerUser: 1},
			Nth:        domain.NthConfig{Mode: domain.NthFirstN, N: 1, Scope: domain.ScopeLifetime},
			Expiry:     domain.ExpiryConfig{Mode: domain.ExpiryDaysAfter, Days: 365}},
		{Code: "WEEKEND-DINING", Name: "Weekend dining: 10 points per ₹100", Description: "Restaurants and fast food on Saturday and Sunday, up to 500 points.", Priority: 40,
			StartAt: &monthStart, EndAt: &in90, Tags: []string{"dining", "weekend"},
			Conditions: all(rule("mcc", "in", []any{"5812", "5814"}), rule("dayOfWeek", "in", []any{"SAT", "SUN"})),
			Reward:     domain.RewardConfig{Type: domain.RewardPointsPerAmount, PointsPerUnit: 10, UnitAmount: domain.Rupees(100), MaxPoints: 500},
			Budget:     domain.BudgetConfig{MonthlyBudget: domain.Rupees(15000)},
			Expiry:     domain.ExpiryConfig{Mode: domain.ExpiryEndOfMonth}},
		{Code: "RECHARGE-SCRATCH", Name: "Recharge scratch card", Description: "Mobile recharges of ₹199 or more win a scratch card, 3 per user.", Priority: 30,
			StartAt: &monthStart, EndAt: &in90, Tags: []string{"recharge", "gamified"},
			Conditions: all(rule("txnType", "eq", "RECHARGE"), rule("amount", "gte", 199.0)),
			Reward: domain.RewardConfig{Type: domain.RewardScratchCard, Options: []domain.ScratchOption{
				{Label: "Better luck next time", Weight: 40}, {Label: "₹10 cashback", Amount: domain.Rupees(10), Weight: 40},
				{Label: "₹50 cashback", Amount: domain.Rupees(50), Weight: 15}, {Label: "₹100 cashback", Amount: domain.Rupees(100), Weight: 5}}},
			Budget: domain.BudgetConfig{TotalBudget: domain.Rupees(10000), MaxRewardsPerUser: 3},
			Expiry: domain.ExpiryConfig{Mode: domain.ExpiryDaysAfter, Days: 30}},
		{Code: "GOLD-CARD-TIERED", Name: "Gold and Platinum card spends", Description: "Tiered cashback on card spends for Gold and Platinum users, paid at month end.", Priority: 70,
			StartAt: &monthStart, EndAt: &in90, Exclusive: true, Tags: []string{"cards", "loyalty"},
			Conditions: all(rule("txnType", "eq", "CARD"), rule("tier", "in", []any{"GOLD", "PLATINUM"})),
			Reward: domain.RewardConfig{Type: domain.RewardCashbackTiered, MaxAmount: domain.Rupees(300), Tiers: []domain.Tier{
				{MinAmount: domain.Rupees(500), MaxAmount: domain.Rupees(1999), Percent: 1},
				{MinAmount: domain.Rupees(2000), MaxAmount: domain.Rupees(9999), Percent: 2},
				{MinAmount: domain.Rupees(10000), Percent: 3}}},
			Budget:   domain.BudgetConfig{MonthlyBudget: domain.Rupees(25000), UserMonthlyBudget: domain.Rupees(1000)},
			Schedule: domain.ScheduleConfig{Mode: domain.ReleaseEndOfMonth},
			Expiry:   domain.ExpiryConfig{Mode: domain.ExpiryDaysAfter, Days: 180}},
		{Code: "NEW-YEAR-VOUCHER", Name: "New Year ₹200 voucher (draft)", Description: "Draft for the demo: a ₹200 voucher on spends of ₹5,000 or more.", Priority: 20,
			Tags:       []string{"seasonal"},
			Conditions: all(rule("amount", "gte", 5000.0)),
			Reward:     domain.RewardConfig{Type: domain.RewardVoucher, VoucherPrefix: "NY27", VoucherValue: domain.Rupees(200)},
			Budget:     domain.BudgetConfig{TotalBudget: domain.Rupees(20000), MaxRewardsPerUser: 1}},
	}
}

// SeedDemo adds the demo campaigns when there are none. Every campaign but the
// last is made live through the normal maker-checker flow.
func SeedDemo(ctx context.Context, s *CampaignService, now time.Time, loc *time.Location) (int, error) {
	existing, err := s.List(ctx, store.CampaignFilter{})
	if err != nil {
		return 0, err
	}
	if len(existing) > 0 {
		return 0, nil
	}
	camps := DemoCampaigns(now, loc)
	for i, c := range camps {
		saved, err := s.Create(ctx, "demo-maker", c)
		if err != nil {
			return i, fmt.Errorf("seed %s: %w", c.Code, err)
		}
		if i == len(camps)-1 {
			continue // leave the voucher as a draft to show the approval flow
		}
		saved, err = s.Transition(ctx, "demo-maker", saved.ID, ActionSubmit, "demo seed", 0)
		if err != nil {
			return i, fmt.Errorf("seed %s: %w", c.Code, err)
		}
		if saved.Status == domain.StatusPendingApproval {
			if _, err := s.Transition(ctx, "demo-checker", saved.ID, ActionApprove, "demo seed", 0); err != nil {
				return i, fmt.Errorf("seed %s: %w", c.Code, err)
			}
		}
	}
	return len(camps), nil
}
