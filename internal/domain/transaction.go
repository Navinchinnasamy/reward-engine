package domain

import (
	"errors"
	"strings"
	"time"
)

// Transaction is the event evaluated by the engine (a payment, recharge,
// bill payment and so on). Attributes carries any extra field, for example
// userSegment, tier, city or isNewUser, which rules can reference by name.
type Transaction struct {
	TransactionID string         `json:"transactionId"`
	UserID        string         `json:"userId"`
	Amount        Money          `json:"amount"`
	Currency      string         `json:"currency,omitempty"`
	TxnType       string         `json:"txnType,omitempty"`
	Channel       string         `json:"channel,omitempty"`
	PaymentMethod string         `json:"paymentMethod,omitempty"`
	MerchantID    string         `json:"merchantId,omitempty"`
	MCC           string         `json:"mcc,omitempty"`
	Timestamp     time.Time      `json:"timestamp"`
	Attributes    map[string]any `json:"attributes,omitempty"`
}

// ErrInvalidTransaction wraps transaction validation failures.
var ErrInvalidTransaction = errors.New("invalid transaction")

// Validate checks the mandatory fields of a transaction.
func (t *Transaction) Validate() []FieldError {
	v := &ValidationError{}
	if strings.TrimSpace(t.TransactionID) == "" {
		v.Add("transactionId", "is required")
	} else if len(t.TransactionID) > 64 {
		v.Add("transactionId", "must be at most 64 characters")
	}
	if strings.TrimSpace(t.UserID) == "" {
		v.Add("userId", "is required")
	} else if len(t.UserID) > 64 {
		v.Add("userId", "must be at most 64 characters")
	}
	if t.Amount <= 0 {
		v.Add("amount", "must be greater than 0")
	}
	if t.Amount > Rupees(100_000_000) {
		v.Add("amount", "is above the allowed maximum")
	}
	if t.Currency != "" && len(t.Currency) != 3 {
		v.Add("currency", "must be a 3-letter code")
	}
	return v.Errors
}

// RewardStatus is the lifecycle state of an issued reward.
type RewardStatus string

const (
	RewardPending   RewardStatus = "PENDING"
	RewardAvailable RewardStatus = "AVAILABLE"
	RewardExpired   RewardStatus = "EXPIRED"
	RewardReversed  RewardStatus = "REVERSED"
)

// RewardValue is what a calculator produced for one transaction.
type RewardValue struct {
	Cashback    Money  `json:"cashback"`
	Points      int64  `json:"points"`
	VoucherCode string `json:"voucherCode,omitempty"`
	Label       string `json:"label,omitempty"`
	Cost        Money  `json:"cost"` // value charged against budgets
}

// IsZero reports whether nothing of value was produced.
func (r RewardValue) IsZero() bool {
	return r.Cashback == 0 && r.Points == 0 && r.VoucherCode == ""
}

// BudgetLine records one budget counter charged for a reward, so a reversal
// can release exactly what was reserved.
type BudgetLine struct {
	Key    string `json:"key"`
	Kind   string `json:"kind"` // "amount" | "count"
	Amount int64  `json:"amount"`
}

// Reward is one reward issued (or simulated) for a transaction and campaign.
type Reward struct {
	ID            int64        `json:"id,omitempty"`
	TransactionID string       `json:"transactionId"`
	UserID        string       `json:"userId"`
	CampaignID    int64        `json:"campaignId"`
	CampaignCode  string       `json:"campaignCode"`
	CampaignName  string       `json:"campaignName"`
	RewardType    RewardType   `json:"rewardType"`
	Value         RewardValue  `json:"value"`
	Status        RewardStatus `json:"status"`
	AvailableAt   time.Time    `json:"availableAt"`
	ExpiresAt     *time.Time   `json:"expiresAt,omitempty"`
	Partial       bool         `json:"partial,omitempty"`
	BudgetLines   []BudgetLine `json:"-"`
	CreatedAt     time.Time    `json:"createdAt"`
	ReversedAt    *time.Time   `json:"reversedAt,omitempty"`
}

// Decision outcomes for one campaign on one transaction.
const (
	DecisionRewarded        = "REWARDED"
	DecisionNotInWindow     = "NOT_IN_DATE_WINDOW"
	DecisionNotEligible     = "CONDITIONS_NOT_MET"
	DecisionNthNotMatched   = "NTH_NOT_MATCHED"
	DecisionNoWin           = "NO_REWARD_VALUE"
	DecisionBudgetExhausted = "BUDGET_EXHAUSTED"
	DecisionSkippedByExcl   = "SKIPPED_BY_EXCLUSIVE"
	DecisionMaxPerTxn       = "MAX_REWARDS_PER_TRANSACTION"
	DecisionError           = "ERROR"
)

// Decision explains what happened for one campaign.
type Decision struct {
	CampaignID   int64  `json:"campaignId"`
	CampaignCode string `json:"campaignCode"`
	CampaignName string `json:"campaignName"`
	Outcome      string `json:"outcome"`
	Detail       string `json:"detail,omitempty"`
	NthCount     int64  `json:"nthCount,omitempty"`
}

// EvaluationResult is the engine's answer for one transaction.
type EvaluationResult struct {
	TransactionID string     `json:"transactionId"`
	UserID        string     `json:"userId"`
	Rewards       []Reward   `json:"rewards"`
	Decisions     []Decision `json:"decisions"`
	TotalCashback Money      `json:"totalCashback"`
	TotalPoints   int64      `json:"totalPoints"`
	Duplicate     bool       `json:"duplicate,omitempty"`
	EvaluatedAt   time.Time  `json:"evaluatedAt"`
}

// Outcome summarises the result as REWARDED or NO_REWARD.
func (r *EvaluationResult) Outcome() string {
	if len(r.Rewards) > 0 {
		return "REWARDED"
	}
	return "NO_REWARD"
}

// Recalculate refreshes the totals from the reward list.
func (r *EvaluationResult) Recalculate() {
	r.TotalCashback, r.TotalPoints = 0, 0
	for _, rw := range r.Rewards {
		r.TotalCashback += rw.Value.Cashback
		r.TotalPoints += rw.Value.Points
	}
}

// Domain errors used across services.
var (
	ErrNotFound        = errors.New("not found")
	ErrConflict        = errors.New("conflict")
	ErrInvalidState    = errors.New("invalid state transition")
	ErrForbidden       = errors.New("forbidden")
	ErrDuplicateInProg = errors.New("transaction is already being processed")
)
