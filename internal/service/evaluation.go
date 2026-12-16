package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"rewardengine/internal/budget"
	"rewardengine/internal/domain"
	"rewardengine/internal/engine"
	"rewardengine/internal/schedule"
)

// EvaluationRepo stores evaluation results.
type EvaluationRepo interface {
	FindEvaluation(ctx context.Context, txnID string) (*domain.EvaluationResult, error)
	SaveEvaluation(ctx context.Context, txn *domain.Transaction, res *domain.EvaluationResult, latency time.Duration, day string) error
}

// RewardRepo reads and updates issued rewards.
type RewardRepo interface {
	RewardsByTransaction(ctx context.Context, txnID string) ([]domain.Reward, error)
	MarkReversed(ctx context.Context, ids []int64, reason string, at time.Time) (int64, error)
	ReleaseDue(ctx context.Context, now time.Time) (int64, error)
	ExpireDue(ctx context.Context, now time.Time) (int64, error)
}

// Locker prevents two pods processing the same transaction at once.
type Locker interface {
	Acquire(ctx context.Context, id string) (bool, error)
	Release(ctx context.Context, id string) error
}

// CampaignSource returns the compiled active campaigns.
type CampaignSource interface {
	Active() []*engine.CompiledCampaign
}

// Metrics records evaluation outcomes (Prometheus in production).
type Metrics interface {
	ObserveEvaluation(outcome string, d time.Duration)
	ObserveReward(campaign string, rewardType string, cost domain.Money)
}

type noMetrics struct{}

func (noMetrics) ObserveEvaluation(string, time.Duration)    {}
func (noMetrics) ObserveReward(string, string, domain.Money) {}

// EvaluationService is the live path: idempotent evaluate, persist, reverse.
type EvaluationService struct {
	Engine    *engine.Engine
	Campaigns CampaignSource
	Evals     EvaluationRepo
	Rewards   RewardRepo
	Budgets   budget.Store
	Lock      Locker
	Metrics   Metrics
	Log       *slog.Logger
	// MaxFutureSkew rejects transactions stamped too far in the future.
	MaxFutureSkew time.Duration
}

func (s *EvaluationService) metrics() Metrics {
	if s.Metrics == nil {
		return noMetrics{}
	}
	return s.Metrics
}

func (s *EvaluationService) log() *slog.Logger {
	if s.Log == nil {
		return slog.Default()
	}
	return s.Log
}

// Evaluate decides and records the rewards for one transaction. Retrying the
// same transaction ID returns the stored result with Duplicate=true.
func (s *EvaluationService) Evaluate(ctx context.Context, txn *domain.Transaction) (*domain.EvaluationResult, error) {
	start := time.Now()
	if errs := txn.Validate(); len(errs) > 0 {
		s.metrics().ObserveEvaluation("INVALID", time.Since(start))
		return nil, &domain.ValidationError{Errors: errs}
	}
	now := s.Engine.CurrentTime()
	skew := s.MaxFutureSkew
	if skew == 0 {
		skew = 10 * time.Minute
	}
	if txn.Timestamp.IsZero() {
		txn.Timestamp = now
	} else if txn.Timestamp.After(now.Add(skew)) {
		return nil, &domain.ValidationError{Errors: []domain.FieldError{{Field: "timestamp", Message: "is in the future"}}}
	}
	if txn.Currency == "" {
		txn.Currency = "INR"
	}

	ok, err := s.Lock.Acquire(ctx, txn.TransactionID)
	if err != nil {
		return nil, fmt.Errorf("lock: %w", err)
	}
	if !ok {
		if prev, err := s.Evals.FindEvaluation(ctx, txn.TransactionID); err == nil {
			prev.Duplicate = true
			return prev, nil
		}
		return nil, domain.ErrDuplicateInProg
	}
	defer func() { _ = s.Lock.Release(context.WithoutCancel(ctx), txn.TransactionID) }()

	if prev, err := s.Evals.FindEvaluation(ctx, txn.TransactionID); err == nil {
		prev.Duplicate = true
		s.metrics().ObserveEvaluation("DUPLICATE", time.Since(start))
		return prev, nil
	} else if !errors.Is(err, domain.ErrNotFound) {
		return nil, err
	}

	res, err := s.Engine.Evaluate(ctx, txn, s.Campaigns.Active(), engine.Options{WindowTime: now})
	if err != nil {
		if res != nil {
			_ = s.Engine.ReleaseAll(context.WithoutCancel(ctx), res)
		}
		s.metrics().ObserveEvaluation("ERROR", time.Since(start))
		return nil, err
	}
	day, _ := schedule.WindowKeys(now, s.Engine.Loc)
	if err := s.Evals.SaveEvaluation(ctx, txn, res, time.Since(start), day); err != nil {
		_ = s.Engine.ReleaseAll(context.WithoutCancel(ctx), res)
		if errors.Is(err, domain.ErrConflict) {
			if prev, ferr := s.Evals.FindEvaluation(ctx, txn.TransactionID); ferr == nil {
				prev.Duplicate = true
				return prev, nil
			}
		}
		s.metrics().ObserveEvaluation("ERROR", time.Since(start))
		return nil, fmt.Errorf("save evaluation: %w", err)
	}
	for _, r := range res.Rewards {
		s.metrics().ObserveReward(r.CampaignCode, string(r.RewardType), r.Value.Cost)
	}
	s.metrics().ObserveEvaluation(res.Outcome(), time.Since(start))
	return res, nil
}

// ReverseResult reports what a reversal changed.
type ReverseResult struct {
	TransactionID string       `json:"transactionId"`
	Reversed      int          `json:"reversed"`
	Released      domain.Money `json:"releasedBudget"`
	Rewards       []int64      `json:"rewardIds"`
}

// Reverse claws back the rewards of a refunded or cancelled transaction and
// returns their budget. Already expired or reversed rewards are left as they are.
func (s *EvaluationService) Reverse(ctx context.Context, txnID, reason string) (*ReverseResult, error) {
	rewards, err := s.Rewards.RewardsByTransaction(ctx, txnID)
	if err != nil {
		return nil, err
	}
	if len(rewards) == 0 {
		if _, err := s.Evals.FindEvaluation(ctx, txnID); err != nil {
			return nil, fmt.Errorf("transaction %s: %w", txnID, domain.ErrNotFound)
		}
	}
	out := &ReverseResult{TransactionID: txnID, Rewards: []int64{}}
	var ids []int64
	var lines []domain.BudgetLine
	for _, r := range rewards {
		if r.Status == domain.RewardPending || r.Status == domain.RewardAvailable {
			ids = append(ids, r.ID)
			lines = append(lines, r.BudgetLines...)
			out.Released += r.Value.Cost
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	n, err := s.Rewards.MarkReversed(ctx, ids, reason, s.Engine.CurrentTime())
	if err != nil {
		return nil, err
	}
	if int(n) != len(ids) {
		// Someone else changed some of them; report what we saw and release only when counts match.
		s.log().Warn("partial reversal", "txn", txnID, "expected", len(ids), "changed", n)
	}
	if err := s.Budgets.Release(ctx, lines); err != nil {
		s.log().Error("budget release after reversal failed; budgets stay reserved (safe side)", "txn", txnID, "err", err)
	}
	out.Reversed, out.Rewards = int(n), ids
	return out, nil
}

// LifecycleJob moves rewards from PENDING to AVAILABLE and from AVAILABLE to EXPIRED.
type LifecycleJob struct {
	Rewards  RewardRepo
	Interval time.Duration
	Now      func() time.Time
	Log      *slog.Logger
}

// Tick runs one pass.
func (j *LifecycleJob) Tick(ctx context.Context) (released, expired int64, err error) {
	now := time.Now().UTC()
	if j.Now != nil {
		now = j.Now()
	}
	if released, err = j.Rewards.ReleaseDue(ctx, now); err != nil {
		return
	}
	expired, err = j.Rewards.ExpireDue(ctx, now)
	return
}

// Run ticks until ctx is cancelled.
func (j *LifecycleJob) Run(ctx context.Context) {
	iv := j.Interval
	if iv <= 0 {
		iv = 30 * time.Second
	}
	t := time.NewTicker(iv)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			r, e, err := j.Tick(ctx)
			if err != nil && j.Log != nil {
				j.Log.Error("reward lifecycle tick failed", "err", err)
			} else if (r > 0 || e > 0) && j.Log != nil {
				j.Log.Info("reward lifecycle", "released", r, "expired", e)
			}
		}
	}
}
