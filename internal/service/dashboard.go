package service

import (
	"context"
	"sort"
	"time"

	"rewardengine/internal/budget"
	"rewardengine/internal/domain"
	"rewardengine/internal/schedule"
	"rewardengine/internal/store"
)

// StatsRepo is the reporting storage a DashboardService needs.
type StatsRepo interface {
	DailyStats(ctx context.Context, fromDay string) ([]store.DayStat, error)
	CampaignStats(ctx context.Context, fromDay string) ([]store.CampaignStat, error)
	GroupedRewards(ctx context.Context, column, fromDay string) ([]store.GroupStat, error)
	SearchRewards(ctx context.Context, f store.RewardFilter) ([]domain.Reward, int64, error)
	ListCampaigns(ctx context.Context, f store.CampaignFilter) ([]*domain.Campaign, error)
}

// DashboardService builds the home screen figures.
type DashboardService struct {
	Repo    StatsRepo
	Budgets budget.Store // live usage of budget windows
	Loc     *time.Location
	Now     func() time.Time
	Days    int // length of the daily series, default 14
}

// BudgetMeter shows one budget limit against its live usage.
type BudgetMeter struct {
	Label string       `json:"label"`
	Used  domain.Money `json:"used"`
	Limit domain.Money `json:"limit"`
}

// CampaignCard is one campaign on the dashboard.
type CampaignCard struct {
	ID         int64         `json:"id"`
	Code       string        `json:"code"`
	Name       string        `json:"name"`
	Status     string        `json:"status"`
	RewardType string        `json:"rewardType"`
	Rewards    int64         `json:"rewards"`
	Cost       domain.Money  `json:"cost"`
	TodayCost  domain.Money  `json:"todayCost"`
	Meters     []BudgetMeter `json:"meters"`
}

// SeriesPoint is one day of the chart.
type SeriesPoint struct {
	Day         string       `json:"day"`
	Evaluations int64        `json:"evaluations"`
	Rewards     int64        `json:"rewards"`
	Cashback    domain.Money `json:"cashback"`
	Points      int64        `json:"points"`
	Cost        domain.Money `json:"cost"`
}

// Slice is one part of a breakdown.
type Slice struct {
	Key   string       `json:"key"`
	Count int64        `json:"count"`
	Cost  domain.Money `json:"cost"`
}

// Dashboard is the home screen payload.
type Dashboard struct {
	GeneratedAt     time.Time       `json:"generatedAt"`
	Today           SeriesPoint     `json:"today"`
	HitRate         float64         `json:"hitRate"` // rewarded share of today's evaluations
	ActiveCampaigns int             `json:"activeCampaigns"`
	PendingApproval int             `json:"pendingApproval"`
	Series          []SeriesPoint   `json:"series"`
	Campaigns       []CampaignCard  `json:"campaigns"`
	ByType          []Slice         `json:"byType"`
	ByStatus        []Slice         `json:"byStatus"`
	Recent          []domain.Reward `json:"recent"`
}

// Get builds the dashboard.
func (s *DashboardService) Get(ctx context.Context) (*Dashboard, error) {
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	days := s.Days
	if days <= 0 {
		days = 14
	}
	today, month := schedule.WindowKeys(now, s.Loc)
	from := now.In(s.Loc).AddDate(0, 0, -(days - 1)).Format("20060102")

	daily, err := s.Repo.DailyStats(ctx, from)
	if err != nil {
		return nil, err
	}
	byDay := map[string]store.DayStat{}
	for _, d := range daily {
		byDay[d.Day] = d
	}
	out := &Dashboard{GeneratedAt: now.UTC()}
	for i := days - 1; i >= 0; i-- {
		day := now.In(s.Loc).AddDate(0, 0, -i).Format("20060102")
		d := byDay[day]
		out.Series = append(out.Series, SeriesPoint{Day: day, Evaluations: d.Evaluations, Rewards: d.Rewards,
			Cashback: domain.Money(d.Cashback), Points: d.Points, Cost: domain.Money(d.Cost)})
	}
	out.Today = out.Series[len(out.Series)-1]
	if out.Today.Evaluations > 0 {
		out.HitRate = float64(out.Today.Rewards) / float64(out.Today.Evaluations)
	}

	camps, err := s.Repo.ListCampaigns(ctx, store.CampaignFilter{})
	if err != nil {
		return nil, err
	}
	life, err := s.Repo.CampaignStats(ctx, "")
	if err != nil {
		return nil, err
	}
	todayStats, err := s.Repo.CampaignStats(ctx, today)
	if err != nil {
		return nil, err
	}
	lifeBy := map[int64]store.CampaignStat{}
	for _, c := range life {
		lifeBy[c.CampaignID] = c
	}
	todayBy := map[int64]store.CampaignStat{}
	for _, c := range todayStats {
		todayBy[c.CampaignID] = c
	}
	for _, c := range camps {
		switch c.Status {
		case domain.StatusActive:
			out.ActiveCampaigns++
		case domain.StatusPendingApproval:
			out.PendingApproval++
		case domain.StatusArchived:
			continue
		}
		card := CampaignCard{ID: c.ID, Code: c.Code, Name: c.Name, Status: string(c.Status), RewardType: string(c.Reward.Type),
			Rewards: lifeBy[c.ID].Rewards, Cost: domain.Money(lifeBy[c.ID].Cost), TodayCost: domain.Money(todayBy[c.ID].Cost), Meters: []BudgetMeter{}}
		card.Meters = s.meters(ctx, c, today, month)
		out.Campaigns = append(out.Campaigns, card)
	}
	sort.SliceStable(out.Campaigns, func(i, j int) bool {
		a, b := out.Campaigns[i], out.Campaigns[j]
		if (a.Status == string(domain.StatusActive)) != (b.Status == string(domain.StatusActive)) {
			return a.Status == string(domain.StatusActive)
		}
		return a.Cost > b.Cost
	})

	for col, dst := range map[string]*[]Slice{"reward_type": &out.ByType, "status": &out.ByStatus} {
		groups, err := s.Repo.GroupedRewards(ctx, col, "")
		if err != nil {
			return nil, err
		}
		*dst = []Slice{}
		for _, g := range groups {
			*dst = append(*dst, Slice{Key: g.Key, Count: g.Count, Cost: domain.Money(g.Cost)})
		}
	}
	recent, _, err := s.Repo.SearchRewards(ctx, store.RewardFilter{Limit: 10})
	if err != nil {
		return nil, err
	}
	out.Recent = recent
	if out.Recent == nil {
		out.Recent = []domain.Reward{}
	}
	return out, nil
}

// meters reads live usage of the campaign-wide budget windows.
func (s *DashboardService) meters(ctx context.Context, c *domain.Campaign, day, month string) []BudgetMeter {
	type m struct {
		label string
		key   string
		limit domain.Money
	}
	var want []m
	if c.Budget.TotalBudget > 0 {
		want = append(want, m{"Total budget", budget.TotalKey(c.ID), c.Budget.TotalBudget})
	}
	if c.Budget.MonthlyBudget > 0 {
		want = append(want, m{"This month", budget.MonthlyKey(c.ID, month), c.Budget.MonthlyBudget})
	}
	if c.Budget.DailyBudget > 0 {
		want = append(want, m{"Today", budget.DailyKey(c.ID, day), c.Budget.DailyBudget})
	}
	out := []BudgetMeter{}
	if len(want) == 0 || s.Budgets == nil {
		return out
	}
	keys := make([]string, len(want))
	for i, w := range want {
		keys[i] = w.key
	}
	usage, err := s.Budgets.Usage(ctx, keys)
	if err != nil {
		return out
	}
	for _, w := range want {
		out = append(out, BudgetMeter{Label: w.label, Used: domain.Money(usage[w.key]), Limit: w.limit})
	}
	return out
}
