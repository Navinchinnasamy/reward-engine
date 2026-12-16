// Package engine decides which rewards a transaction earns. It depends only
// on ports (budget.Store, counter.Store, reward.Random), so the same engine
// runs live against Redis and in dry runs against in-memory stores.
package engine

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"rewardengine/internal/budget"
	"rewardengine/internal/counter"
	"rewardengine/internal/domain"
	"rewardengine/internal/reward"
	"rewardengine/internal/rules"
	"rewardengine/internal/schedule"
)

// CompiledCampaign is a campaign with its rule tree compiled once.
type CompiledCampaign struct {
	Campaign  *domain.Campaign
	Predicate rules.Predicate
}

// Compile validates and compiles a campaign's conditions.
func Compile(c *domain.Campaign) (*CompiledCampaign, error) {
	p, errs := rules.Compile(c.Conditions)
	if len(errs) > 0 {
		v := &domain.ValidationError{}
		v.Merge("", errs)
		return nil, v
	}
	return &CompiledCampaign{Campaign: c, Predicate: p}, nil
}

// SortByPriority orders campaigns by priority (high first), then ID.
func SortByPriority(cs []*CompiledCampaign) {
	sort.SliceStable(cs, func(i, j int) bool {
		if cs[i].Campaign.Priority != cs[j].Campaign.Priority {
			return cs[i].Campaign.Priority > cs[j].Campaign.Priority
		}
		return cs[i].Campaign.ID < cs[j].Campaign.ID
	})
}

// Engine evaluates transactions against campaigns.
type Engine struct {
	Rewards          *reward.Registry
	Budgets          budget.Store
	Counters         counter.Store
	Random           reward.Random
	Schedule         schedule.Calculator
	Loc              *time.Location
	Now              func() time.Time
	MaxRewardsPerTxn int // 0 = unlimited
}

// Options change how one evaluation runs.
type Options struct {
	// WindowTime picks the day and month used for budget and Nth windows.
	// Live traffic uses processing time; dry runs use each transaction's own time.
	WindowTime time.Time
	// IgnoreStatus evaluates campaigns whatever their status (dry runs of drafts).
	IgnoreStatus bool
}

// Evaluate runs every campaign (already sorted by priority) for one transaction.
// Budgets and counters are charged as it goes; the caller must persist the
// result or release the reserved budget lines on failure.
func (e *Engine) Evaluate(ctx context.Context, txn *domain.Transaction, campaigns []*CompiledCampaign, opt Options) (*domain.EvaluationResult, error) {
	now := e.now()
	if txn.Timestamp.IsZero() {
		txn.Timestamp = now
	}
	window := opt.WindowTime
	if window.IsZero() {
		window = txn.Timestamp
	}
	res := &domain.EvaluationResult{TransactionID: txn.TransactionID, UserID: txn.UserID, EvaluatedAt: now,
		Rewards: []domain.Reward{}, Decisions: make([]domain.Decision, 0, len(campaigns))}
	fields := rules.TxnFields{Txn: txn, Loc: e.Loc}
	stop := ""

	for _, cc := range campaigns {
		c := cc.Campaign
		d := domain.Decision{CampaignID: c.ID, CampaignCode: c.Code, CampaignName: c.Name}
		if stop != "" {
			d.Outcome = stop
			res.Decisions = append(res.Decisions, d)
			continue
		}
		if !opt.IgnoreStatus && c.Status != domain.StatusActive {
			continue
		}
		if !c.ActiveAt(txn.Timestamp) {
			d.Outcome = domain.DecisionNotInWindow
			res.Decisions = append(res.Decisions, d)
			continue
		}
		if !cc.Predicate(fields) {
			d.Outcome = domain.DecisionNotEligible
			res.Decisions = append(res.Decisions, d)
			continue
		}
		if c.Nth.Enabled() {
			key, ttl := counter.Key(c, txn.UserID, window, e.Loc)
			n, err := e.Counters.Incr(ctx, key, ttl)
			if err != nil {
				return res, fmt.Errorf("nth counter: %w", err)
			}
			d.NthCount = n
			if !counter.Matches(c.Nth, n) {
				d.Outcome = domain.DecisionNthNotMatched
				d.Detail = fmt.Sprintf("qualifying transaction #%d", n)
				res.Decisions = append(res.Decisions, d)
				continue
			}
		}
		calc, err := e.Rewards.Get(c.Reward.Type)
		if err != nil {
			d.Outcome, d.Detail = domain.DecisionError, err.Error()
			res.Decisions = append(res.Decisions, d)
			continue
		}
		val, err := calc.Calculate(txn, c.Reward, e.Random)
		if err != nil {
			d.Outcome, d.Detail = domain.DecisionError, err.Error()
			res.Decisions = append(res.Decisions, d)
			continue
		}
		if val.IsZero() {
			d.Outcome, d.Detail = domain.DecisionNoWin, val.Label
			res.Decisions = append(res.Decisions, d)
			continue
		}

		lines := budget.Lines(c, txn.UserID, window, e.Loc)
		partialOK := c.Budget.AllowPartial && calc.SupportsPartial()
		br, err := e.Budgets.Reserve(ctx, budget.Request{Lines: lines, Amount: int64(val.Cost), AllowPartial: partialOK})
		if err != nil {
			return res, fmt.Errorf("budget: %w", err)
		}
		if !br.OK {
			d.Outcome, d.Detail = domain.DecisionBudgetExhausted, describeKey(br.FailedKey)
			res.Decisions = append(res.Decisions, d)
			continue
		}
		partial := br.Granted < int64(val.Cost)
		if partial {
			val = scaleDown(c.Reward, val, domain.Money(br.Granted))
		}

		availableAt := e.Schedule.ReleaseAt(c, now)
		expiresAt := e.Schedule.ExpiresAt(c, availableAt)
		res.Rewards = append(res.Rewards, domain.Reward{
			TransactionID: txn.TransactionID, UserID: txn.UserID,
			CampaignID: c.ID, CampaignCode: c.Code, CampaignName: c.Name,
			RewardType: c.Reward.Type, Value: val,
			Status:      schedule.InitialStatus(now, availableAt, expiresAt),
			AvailableAt: availableAt, ExpiresAt: expiresAt, Partial: partial,
			BudgetLines: budget.ToBudgetLines(lines, br.Granted), CreatedAt: now,
		})
		d.Outcome, d.Detail = domain.DecisionRewarded, val.Label
		res.Decisions = append(res.Decisions, d)

		if c.Exclusive {
			stop = domain.DecisionSkippedByExcl
		} else if e.MaxRewardsPerTxn > 0 && len(res.Rewards) >= e.MaxRewardsPerTxn {
			stop = domain.DecisionMaxPerTxn
		}
	}
	res.Recalculate()
	return res, nil
}

// ReleaseAll returns the budget reserved for every reward in a result
// (used when persisting fails, so no budget leaks).
func (e *Engine) ReleaseAll(ctx context.Context, res *domain.EvaluationResult) error {
	var lines []domain.BudgetLine
	for _, r := range res.Rewards {
		lines = append(lines, r.BudgetLines...)
	}
	return e.Budgets.Release(ctx, lines)
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

// scaleDown adjusts a reward to the partially granted budget.
func scaleDown(cfg domain.RewardConfig, v domain.RewardValue, granted domain.Money) domain.RewardValue {
	if v.Points > 0 && v.Cashback == 0 {
		v.Points = reward.PointsForCost(cfg, granted)
		v.Label = fmt.Sprintf("%d points (partial)", v.Points)
	} else {
		v.Cashback = granted
		v.Label = "₹" + granted.String() + " cashback (partial)"
	}
	v.Cost = granted
	return v
}

// describeKey turns a budget key into words for the decision detail.
func describeKey(key string) string {
	switch {
	case key == "":
		return "budget limit reached"
	case contains(key, ":u:") && contains(key, ":n:"):
		return "user reward-count limit reached"
	case contains(key, ":u:") && contains(key, ":b:d:"):
		return "user daily budget used up"
	case contains(key, ":u:") && contains(key, ":b:m:"):
		return "user monthly budget used up"
	case contains(key, ":u:"):
		return "user total budget used up"
	case contains(key, ":n:"):
		return "campaign reward-count limit reached"
	case contains(key, ":b:d:"):
		return "campaign daily budget used up"
	case contains(key, ":b:m:"):
		return "campaign monthly budget used up"
	default:
		return "campaign total budget used up"
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }

// CurrentTime returns the engine clock's time.
func (e *Engine) CurrentTime() time.Time { return e.now() }
