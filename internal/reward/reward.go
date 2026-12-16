// Package reward calculates reward values. Each reward type is a separate
// Calculator (Strategy pattern); new types are added by registering a new
// calculator without touching the engine (Open/Closed principle).
package reward

import (
	"crypto/rand"
	"fmt"
	"math"
	"math/big"
	"strings"

	"rewardengine/internal/domain"
)

// Random is the source of randomness for scratch cards and voucher codes.
// Injected so tests are deterministic.
type Random interface {
	Intn(n int) int
}

// CryptoRandom uses crypto/rand; safe for concurrent use.
type CryptoRandom struct{}

// Intn returns a uniform random int in [0, n).
func (CryptoRandom) Intn(n int) int {
	if n <= 1 {
		return 0
	}
	v, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0
	}
	return int(v.Int64())
}

// Calculator computes a reward for one reward type.
type Calculator interface {
	Type() domain.RewardType
	Validate(cfg domain.RewardConfig) []domain.FieldError
	Calculate(txn *domain.Transaction, cfg domain.RewardConfig, rnd Random) (domain.RewardValue, error)
	// SupportsPartial reports whether a smaller amount can be awarded when a
	// budget is nearly used up.
	SupportsPartial() bool
}

// Registry maps reward types to calculators.
type Registry struct {
	calcs map[domain.RewardType]Calculator
}

// NewRegistry returns a registry with all built-in calculators.
func NewRegistry() *Registry {
	r := &Registry{calcs: map[domain.RewardType]Calculator{}}
	for _, c := range []Calculator{fixedCashback{}, percentCashback{}, tieredCashback{}, fixedPoints{}, pointsPerAmount{}, scratchCard{}, voucher{}} {
		r.Register(c)
	}
	return r
}

// Register adds or replaces a calculator.
func (r *Registry) Register(c Calculator) { r.calcs[c.Type()] = c }

// Get returns the calculator for a type.
func (r *Registry) Get(t domain.RewardType) (Calculator, error) {
	c, ok := r.calcs[t]
	if !ok {
		return nil, fmt.Errorf("unknown reward type %q", t)
	}
	return c, nil
}

// Validate checks a reward configuration.
func (r *Registry) Validate(cfg domain.RewardConfig) []domain.FieldError {
	c, err := r.Get(cfg.Type)
	if err != nil {
		return []domain.FieldError{{Field: "type", Message: err.Error()}}
	}
	errs := c.Validate(cfg)
	if cfg.PointValue < 0 {
		errs = append(errs, domain.FieldError{Field: "pointValue", Message: "cannot be negative"})
	}
	return errs
}

// DefaultPointValue is the budget cost of one point when not configured (25 paise).
const DefaultPointValue domain.Money = 25

func pointCost(cfg domain.RewardConfig, points int64) domain.Money {
	pv := cfg.PointValue
	if pv <= 0 {
		pv = DefaultPointValue
	}
	return domain.Money(points) * pv
}

// PointsForCost converts a granted budget amount back to whole points.
func PointsForCost(cfg domain.RewardConfig, cost domain.Money) int64 {
	pv := cfg.PointValue
	if pv <= 0 {
		pv = DefaultPointValue
	}
	return int64(cost / pv)
}

func percentOf(amount domain.Money, pct float64) domain.Money {
	// round half up to the nearest paisa
	return domain.Money(math.Floor(float64(amount)*pct/100 + 0.5))
}

func fe(field, msg string) domain.FieldError { return domain.FieldError{Field: field, Message: msg} }

// ---- CASHBACK_FIXED ----
type fixedCashback struct{}

func (fixedCashback) Type() domain.RewardType { return domain.RewardCashbackFixed }
func (fixedCashback) SupportsPartial() bool   { return true }
func (fixedCashback) Validate(c domain.RewardConfig) []domain.FieldError {
	if c.FixedAmount <= 0 {
		return []domain.FieldError{fe("fixedAmount", "must be greater than 0")}
	}
	return nil
}
func (fixedCashback) Calculate(_ *domain.Transaction, c domain.RewardConfig, _ Random) (domain.RewardValue, error) {
	return domain.RewardValue{Cashback: c.FixedAmount, Cost: c.FixedAmount, Label: "₹" + c.FixedAmount.String() + " cashback"}, nil
}

// ---- CASHBACK_PERCENT ----
type percentCashback struct{}

func (percentCashback) Type() domain.RewardType { return domain.RewardCashbackPercent }
func (percentCashback) SupportsPartial() bool   { return true }
func (percentCashback) Validate(c domain.RewardConfig) []domain.FieldError {
	var errs []domain.FieldError
	if c.Percent <= 0 || c.Percent > 100 {
		errs = append(errs, fe("percent", "must be between 0 and 100"))
	}
	if c.MaxAmount < 0 {
		errs = append(errs, fe("maxAmount", "cannot be negative"))
	}
	return errs
}
func (percentCashback) Calculate(t *domain.Transaction, c domain.RewardConfig, _ Random) (domain.RewardValue, error) {
	v := percentOf(t.Amount, c.Percent)
	if c.MaxAmount > 0 && v > c.MaxAmount {
		v = c.MaxAmount
	}
	return domain.RewardValue{Cashback: v, Cost: v, Label: fmt.Sprintf("%g%% cashback", c.Percent)}, nil
}

// ---- CASHBACK_TIERED ----
type tieredCashback struct{}

func (tieredCashback) Type() domain.RewardType { return domain.RewardCashbackTiered }
func (tieredCashback) SupportsPartial() bool   { return true }
func (tieredCashback) Validate(c domain.RewardConfig) []domain.FieldError {
	var errs []domain.FieldError
	if len(c.Tiers) == 0 {
		return []domain.FieldError{fe("tiers", "add at least one tier")}
	}
	for i, t := range c.Tiers {
		p := fmt.Sprintf("tiers[%d]", i)
		if t.MinAmount < 0 {
			errs = append(errs, fe(p+".minAmount", "cannot be negative"))
		}
		if t.MaxAmount != 0 && t.MaxAmount <= t.MinAmount {
			errs = append(errs, fe(p+".maxAmount", "must be greater than minAmount"))
		}
		if (t.Percent <= 0 || t.Percent > 100) && t.Fixed <= 0 {
			errs = append(errs, fe(p, "set a percent (0-100) or a fixed amount"))
		}
		if i > 0 {
			prev := c.Tiers[i-1]
			if prev.MaxAmount == 0 || t.MinAmount < prev.MaxAmount {
				errs = append(errs, fe(p+".minAmount", "tiers must be in ascending order without overlap"))
			}
		}
	}
	return errs
}
func (tieredCashback) Calculate(t *domain.Transaction, c domain.RewardConfig, _ Random) (domain.RewardValue, error) {
	for _, tier := range c.Tiers {
		if t.Amount >= tier.MinAmount && (tier.MaxAmount == 0 || t.Amount < tier.MaxAmount) {
			v := tier.Fixed
			label := "₹" + tier.Fixed.String() + " cashback"
			if tier.Percent > 0 {
				v = percentOf(t.Amount, tier.Percent)
				label = fmt.Sprintf("%g%% cashback", tier.Percent)
			}
			if c.MaxAmount > 0 && v > c.MaxAmount {
				v = c.MaxAmount
			}
			return domain.RewardValue{Cashback: v, Cost: v, Label: label}, nil
		}
	}
	return domain.RewardValue{}, nil // no tier matched: nothing to award
}

// ---- POINTS_FIXED ----
type fixedPoints struct{}

func (fixedPoints) Type() domain.RewardType { return domain.RewardPointsFixed }
func (fixedPoints) SupportsPartial() bool   { return false }
func (fixedPoints) Validate(c domain.RewardConfig) []domain.FieldError {
	if c.Points <= 0 {
		return []domain.FieldError{fe("points", "must be greater than 0")}
	}
	return nil
}
func (fixedPoints) Calculate(_ *domain.Transaction, c domain.RewardConfig, _ Random) (domain.RewardValue, error) {
	return domain.RewardValue{Points: c.Points, Cost: pointCost(c, c.Points), Label: fmt.Sprintf("%d points", c.Points)}, nil
}

// ---- POINTS_PER_AMOUNT ----
type pointsPerAmount struct{}

func (pointsPerAmount) Type() domain.RewardType { return domain.RewardPointsPerAmount }
func (pointsPerAmount) SupportsPartial() bool   { return true }
func (pointsPerAmount) Validate(c domain.RewardConfig) []domain.FieldError {
	var errs []domain.FieldError
	if c.PointsPerUnit <= 0 {
		errs = append(errs, fe("pointsPerUnit", "must be greater than 0"))
	}
	if c.UnitAmount <= 0 {
		errs = append(errs, fe("unitAmount", "must be greater than 0"))
	}
	if c.MaxPoints < 0 {
		errs = append(errs, fe("maxPoints", "cannot be negative"))
	}
	return errs
}
func (pointsPerAmount) Calculate(t *domain.Transaction, c domain.RewardConfig, _ Random) (domain.RewardValue, error) {
	pts := int64(t.Amount/c.UnitAmount) * c.PointsPerUnit
	if c.MaxPoints > 0 && pts > c.MaxPoints {
		pts = c.MaxPoints
	}
	return domain.RewardValue{Points: pts, Cost: pointCost(c, pts), Label: fmt.Sprintf("%d points", pts)}, nil
}

// ---- SCRATCH_CARD ----
type scratchCard struct{}

func (scratchCard) Type() domain.RewardType { return domain.RewardScratchCard }
func (scratchCard) SupportsPartial() bool   { return false }
func (scratchCard) Validate(c domain.RewardConfig) []domain.FieldError {
	var errs []domain.FieldError
	if len(c.Options) < 2 {
		return []domain.FieldError{fe("options", "add at least two outcomes")}
	}
	total := 0
	for i, o := range c.Options {
		p := fmt.Sprintf("options[%d]", i)
		if strings.TrimSpace(o.Label) == "" {
			errs = append(errs, fe(p+".label", "is required"))
		}
		if o.Weight <= 0 {
			errs = append(errs, fe(p+".weight", "must be greater than 0"))
		}
		if o.Amount < 0 || o.Points < 0 {
			errs = append(errs, fe(p, "amount and points cannot be negative"))
		}
		total += o.Weight
	}
	if total > 1_000_000 {
		errs = append(errs, fe("options", "total weight too large"))
	}
	return errs
}
func (scratchCard) Calculate(_ *domain.Transaction, c domain.RewardConfig, rnd Random) (domain.RewardValue, error) {
	total := 0
	for _, o := range c.Options {
		total += o.Weight
	}
	if total <= 0 {
		return domain.RewardValue{}, fmt.Errorf("scratch card has no weights")
	}
	pick := rnd.Intn(total)
	for _, o := range c.Options {
		if pick < o.Weight {
			return domain.RewardValue{Cashback: o.Amount, Points: o.Points, Cost: o.Amount + pointCost(c, o.Points), Label: o.Label}, nil
		}
		pick -= o.Weight
	}
	return domain.RewardValue{}, nil
}

// ---- VOUCHER ----
type voucher struct{}

const voucherAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // no 0/O/1/I

func (voucher) Type() domain.RewardType { return domain.RewardVoucher }
func (voucher) SupportsPartial() bool   { return false }
func (voucher) Validate(c domain.RewardConfig) []domain.FieldError {
	var errs []domain.FieldError
	if c.VoucherValue <= 0 {
		errs = append(errs, fe("voucherValue", "must be greater than 0"))
	}
	if len(c.VoucherPrefix) > 12 {
		errs = append(errs, fe("voucherPrefix", "must be at most 12 characters"))
	}
	return errs
}
func (voucher) Calculate(_ *domain.Transaction, c domain.RewardConfig, rnd Random) (domain.RewardValue, error) {
	b := make([]byte, 10)
	for i := range b {
		b[i] = voucherAlphabet[rnd.Intn(len(voucherAlphabet))]
	}
	code := string(b)
	if c.VoucherPrefix != "" {
		code = strings.ToUpper(c.VoucherPrefix) + "-" + code
	}
	return domain.RewardValue{VoucherCode: code, Cost: c.VoucherValue, Label: "₹" + c.VoucherValue.String() + " voucher"}, nil
}
