package domain

import (
	"fmt"
	"strings"
	"time"
)

// CampaignStatus is the lifecycle state of a campaign.
type CampaignStatus string

const (
	StatusDraft           CampaignStatus = "DRAFT"
	StatusPendingApproval CampaignStatus = "PENDING_APPROVAL"
	StatusActive          CampaignStatus = "ACTIVE"
	StatusPaused          CampaignStatus = "PAUSED"
	StatusEnded           CampaignStatus = "ENDED"
	StatusArchived        CampaignStatus = "ARCHIVED"
)

// RewardType identifies how a reward value is calculated.
type RewardType string

const (
	RewardCashbackFixed   RewardType = "CASHBACK_FIXED"
	RewardCashbackPercent RewardType = "CASHBACK_PERCENT"
	RewardCashbackTiered  RewardType = "CASHBACK_TIERED"
	RewardPointsFixed     RewardType = "POINTS_FIXED"
	RewardPointsPerAmount RewardType = "POINTS_PER_AMOUNT"
	RewardScratchCard     RewardType = "SCRATCH_CARD"
	RewardVoucher         RewardType = "VOUCHER"
)

// AllRewardTypes lists every supported reward type (for metadata endpoints).
var AllRewardTypes = []RewardType{
	RewardCashbackFixed, RewardCashbackPercent, RewardCashbackTiered,
	RewardPointsFixed, RewardPointsPerAmount, RewardScratchCard, RewardVoucher,
}

// Condition is a node of the eligibility rule tree. A node is either a group
// (Type "group") combining children with AND / OR, optionally negated, or a
// rule (Type "rule") comparing one field with a value.
type Condition struct {
	Type     string      `json:"type"`               // "group" | "rule"
	Logic    string      `json:"logic,omitempty"`    // group: "AND" | "OR"
	Negate   bool        `json:"negate,omitempty"`   // group: NOT
	Children []Condition `json:"children,omitempty"` // group
	Field    string      `json:"field,omitempty"`    // rule
	Operator string      `json:"operator,omitempty"` // rule
	Value    any         `json:"value,omitempty"`    // rule
}

// Tier is one slab of a tiered cashback. MaxAmount 0 means no upper bound.
type Tier struct {
	MinAmount Money   `json:"minAmount"`
	MaxAmount Money   `json:"maxAmount,omitempty"`
	Percent   float64 `json:"percent,omitempty"`
	Fixed     Money   `json:"fixed,omitempty"`
}

// ScratchOption is one possible outcome of a scratch card with a relative weight.
type ScratchOption struct {
	Label  string `json:"label"`
	Amount Money  `json:"amount,omitempty"`
	Points int64  `json:"points,omitempty"`
	Weight int    `json:"weight"`
}

// RewardConfig describes the reward a campaign gives.
type RewardConfig struct {
	Type          RewardType      `json:"type"`
	FixedAmount   Money           `json:"fixedAmount,omitempty"`   // CASHBACK_FIXED
	Percent       float64         `json:"percent,omitempty"`       // CASHBACK_PERCENT
	MaxAmount     Money           `json:"maxAmount,omitempty"`     // cap for percent / tiered
	Points        int64           `json:"points,omitempty"`        // POINTS_FIXED
	PointsPerUnit int64           `json:"pointsPerUnit,omitempty"` // POINTS_PER_AMOUNT
	UnitAmount    Money           `json:"unitAmount,omitempty"`    // POINTS_PER_AMOUNT, e.g. every 100 rupees
	MaxPoints     int64           `json:"maxPoints,omitempty"`     // cap for points per amount
	PointValue    Money           `json:"pointValue,omitempty"`    // cost of one point, for budgets
	Tiers         []Tier          `json:"tiers,omitempty"`         // CASHBACK_TIERED
	Options       []ScratchOption `json:"options,omitempty"`       // SCRATCH_CARD
	VoucherPrefix string          `json:"voucherPrefix,omitempty"` // VOUCHER
	VoucherValue  Money           `json:"voucherValue,omitempty"`  // VOUCHER
}

// BudgetConfig holds the money and count caps. Zero means unlimited.
type BudgetConfig struct {
	TotalBudget              Money `json:"totalBudget,omitempty"`
	DailyBudget              Money `json:"dailyBudget,omitempty"`
	MonthlyBudget            Money `json:"monthlyBudget,omitempty"`
	UserTotalBudget          Money `json:"userTotalBudget,omitempty"`
	UserDailyBudget          Money `json:"userDailyBudget,omitempty"`
	UserMonthlyBudget        Money `json:"userMonthlyBudget,omitempty"`
	MaxRewardsTotal          int64 `json:"maxRewardsTotal,omitempty"`
	MaxRewardsPerUser        int64 `json:"maxRewardsPerUser,omitempty"`
	MaxRewardsPerUserDaily   int64 `json:"maxRewardsPerUserDaily,omitempty"`
	MaxRewardsPerUserMonthly int64 `json:"maxRewardsPerUserMonthly,omitempty"`
	AllowPartial             bool  `json:"allowPartial,omitempty"`
}

// Nth transaction modes.
const (
	NthNone   = "NONE"
	NthEvery  = "EVERY_NTH" // every Nth qualifying transaction: N, 2N, 3N ...
	NthExact  = "EXACT_NTH" // only the Nth qualifying transaction
	NthFirstN = "FIRST_N"   // each of the first N qualifying transactions
)

// Counting windows for Nth rules.
const (
	ScopeLifetime = "LIFETIME"
	ScopeDaily    = "DAILY"
	ScopeMonthly  = "MONTHLY"
)

// NthConfig rewards a user's Nth qualifying transaction.
type NthConfig struct {
	Mode  string `json:"mode,omitempty"`
	N     int64  `json:"n,omitempty"`
	Scope string `json:"scope,omitempty"`
}

// Enabled reports whether an Nth rule applies.
func (n NthConfig) Enabled() bool { return n.Mode != "" && n.Mode != NthNone }

// Schedule (release) modes.
const (
	ReleaseInstant       = "INSTANT"
	ReleaseDelayed       = "DELAYED"
	ReleaseFixedDate     = "FIXED_DATE"
	ReleaseEndOfMonth    = "END_OF_MONTH"
	ReleaseEndOfCampaign = "END_OF_CAMPAIGN"
)

// ScheduleConfig says when an issued reward becomes available to the user.
type ScheduleConfig struct {
	Mode      string     `json:"mode,omitempty"`
	DelayDays int        `json:"delayDays,omitempty"`
	Date      *time.Time `json:"date,omitempty"`
}

// Expiry modes.
const (
	ExpiryNever      = "NEVER"
	ExpiryDaysAfter  = "DAYS_AFTER"
	ExpiryFixedDate  = "FIXED_DATE"
	ExpiryEndOfMonth = "END_OF_MONTH"
)

// ExpiryConfig says when an available reward expires.
type ExpiryConfig struct {
	Mode string     `json:"mode,omitempty"`
	Days int        `json:"days,omitempty"`
	Date *time.Time `json:"date,omitempty"`
}

// Campaign is a reward campaign with its rules.
type Campaign struct {
	ID          int64          `json:"id"`
	Code        string         `json:"code"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	Status      CampaignStatus `json:"status"`
	Priority    int            `json:"priority"`
	Exclusive   bool           `json:"exclusive"`
	StartAt     *time.Time     `json:"startAt,omitempty"`
	EndAt       *time.Time     `json:"endAt,omitempty"`
	Conditions  *Condition     `json:"conditions,omitempty"`
	Reward      RewardConfig   `json:"reward"`
	Budget      BudgetConfig   `json:"budget"`
	Nth         NthConfig      `json:"nth"`
	Schedule    ScheduleConfig `json:"schedule"`
	Expiry      ExpiryConfig   `json:"expiry"`
	Tags        []string       `json:"tags,omitempty"`
	Version     int            `json:"version"`
	CreatedBy   string         `json:"createdBy,omitempty"`
	UpdatedBy   string         `json:"updatedBy,omitempty"`
	ApprovedBy  string         `json:"approvedBy,omitempty"`
	CreatedAt   time.Time      `json:"createdAt"`
	UpdatedAt   time.Time      `json:"updatedAt"`
}

// ActiveAt reports whether the campaign's date window covers t.
func (c *Campaign) ActiveAt(t time.Time) bool {
	if c.StartAt != nil && t.Before(*c.StartAt) {
		return false
	}
	if c.EndAt != nil && !t.Before(*c.EndAt) {
		return false
	}
	return true
}

// FieldError is one validation problem.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ValidationError groups field errors; returned as HTTP 422.
type ValidationError struct {
	Errors []FieldError `json:"errors"`
}

func (v *ValidationError) Error() string {
	parts := make([]string, 0, len(v.Errors))
	for _, e := range v.Errors {
		parts = append(parts, e.Field+": "+e.Message)
	}
	return "validation failed: " + strings.Join(parts, "; ")
}

// Add appends a field error.
func (v *ValidationError) Add(field, format string, args ...any) {
	v.Errors = append(v.Errors, FieldError{Field: field, Message: fmt.Sprintf(format, args...)})
}

// Merge appends errors from another list under a field prefix.
func (v *ValidationError) Merge(prefix string, errs []FieldError) {
	for _, e := range errs {
		f := prefix
		if e.Field != "" {
			if f != "" {
				f += "."
			}
			f += e.Field
		}
		v.Errors = append(v.Errors, FieldError{Field: f, Message: e.Message})
	}
}

// OrNil returns nil when there are no errors.
func (v *ValidationError) OrNil() error {
	if len(v.Errors) == 0 {
		return nil
	}
	return v
}

// ValidateBasics checks campaign fields that do not depend on other packages.
// Rule trees and reward configs are validated by their own packages.
func (c *Campaign) ValidateBasics() []FieldError {
	v := &ValidationError{}
	if strings.TrimSpace(c.Name) == "" {
		v.Add("name", "is required")
	} else if len(c.Name) > 150 {
		v.Add("name", "must be at most 150 characters")
	}
	if strings.TrimSpace(c.Code) == "" {
		v.Add("code", "is required")
	} else if !validCode(c.Code) {
		v.Add("code", "use 3 to 50 letters, digits, '-' or '_'")
	}
	if c.Priority < 0 || c.Priority > 1000 {
		v.Add("priority", "must be between 0 and 1000")
	}
	if c.StartAt != nil && c.EndAt != nil && !c.EndAt.After(*c.StartAt) {
		v.Add("endAt", "must be after startAt")
	}
	b := c.Budget
	for name, m := range map[string]Money{
		"totalBudget": b.TotalBudget, "dailyBudget": b.DailyBudget, "monthlyBudget": b.MonthlyBudget,
		"userTotalBudget": b.UserTotalBudget, "userDailyBudget": b.UserDailyBudget, "userMonthlyBudget": b.UserMonthlyBudget,
	} {
		if m < 0 {
			v.Add("budget."+name, "cannot be negative")
		}
	}
	for name, n := range map[string]int64{
		"maxRewardsTotal": b.MaxRewardsTotal, "maxRewardsPerUser": b.MaxRewardsPerUser,
		"maxRewardsPerUserDaily": b.MaxRewardsPerUserDaily, "maxRewardsPerUserMonthly": b.MaxRewardsPerUserMonthly,
	} {
		if n < 0 {
			v.Add("budget."+name, "cannot be negative")
		}
	}
	if b.DailyBudget > 0 && b.TotalBudget > 0 && b.DailyBudget > b.TotalBudget {
		v.Add("budget.dailyBudget", "cannot exceed totalBudget")
	}
	if b.MonthlyBudget > 0 && b.TotalBudget > 0 && b.MonthlyBudget > b.TotalBudget {
		v.Add("budget.monthlyBudget", "cannot exceed totalBudget")
	}
	if b.UserDailyBudget > 0 && b.UserTotalBudget > 0 && b.UserDailyBudget > b.UserTotalBudget {
		v.Add("budget.userDailyBudget", "cannot exceed userTotalBudget")
	}

	switch c.Nth.Mode {
	case "", NthNone:
	case NthEvery, NthExact, NthFirstN:
		if c.Nth.N < 1 || c.Nth.N > 10000 {
			v.Add("nth.n", "must be between 1 and 10000")
		}
		switch c.Nth.Scope {
		case "", ScopeLifetime, ScopeDaily, ScopeMonthly:
		default:
			v.Add("nth.scope", "unknown scope %q", c.Nth.Scope)
		}
	default:
		v.Add("nth.mode", "unknown mode %q", c.Nth.Mode)
	}

	switch c.Schedule.Mode {
	case "", ReleaseInstant, ReleaseEndOfMonth:
	case ReleaseDelayed:
		if c.Schedule.DelayDays < 1 || c.Schedule.DelayDays > 365 {
			v.Add("schedule.delayDays", "must be between 1 and 365")
		}
	case ReleaseFixedDate:
		if c.Schedule.Date == nil {
			v.Add("schedule.date", "is required for FIXED_DATE")
		}
	case ReleaseEndOfCampaign:
		if c.EndAt == nil {
			v.Add("schedule.mode", "END_OF_CAMPAIGN needs a campaign end date")
		}
	default:
		v.Add("schedule.mode", "unknown mode %q", c.Schedule.Mode)
	}

	switch c.Expiry.Mode {
	case "", ExpiryNever, ExpiryEndOfMonth:
	case ExpiryDaysAfter:
		if c.Expiry.Days < 1 || c.Expiry.Days > 3650 {
			v.Add("expiry.days", "must be between 1 and 3650")
		}
	case ExpiryFixedDate:
		if c.Expiry.Date == nil {
			v.Add("expiry.date", "is required for FIXED_DATE")
		} else if c.Schedule.Mode == ReleaseFixedDate && c.Schedule.Date != nil && !c.Expiry.Date.After(*c.Schedule.Date) {
			v.Add("expiry.date", "must be after the release date")
		}
	default:
		v.Add("expiry.mode", "unknown mode %q", c.Expiry.Mode)
	}
	return v.Errors
}

func validCode(s string) bool {
	if len(s) < 3 || len(s) > 50 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}
