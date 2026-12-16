// Package domain holds the core business types of the reward engine.
// It has no dependencies on storage, HTTP or Redis (Dependency Inversion).
package domain

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Money is an amount in minor units (paise for INR). Using integers avoids
// floating point rounding errors in budgets and payouts.
type Money int64

// Rupees builds Money from whole rupees and paise.
func Rupees(r int64) Money { return Money(r * 100) }

// ParseMoney parses a decimal string such as "12", "12.5" or "12.50" into Money.
// More than two decimal places is rejected rather than silently rounded.
func ParseMoney(s string) (Money, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty amount")
	}
	neg := false
	if strings.HasPrefix(s, "-") {
		neg = true
		s = s[1:]
	} else if strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	whole, frac, hasFrac := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if hasFrac && len(frac) > 2 {
		// allow trailing zeros like 10.500
		trimmed := strings.TrimRight(frac, "0")
		if len(trimmed) > 2 {
			return 0, fmt.Errorf("amount %q has more than 2 decimal places", s)
		}
		frac = trimmed
	}
	for len(frac) < 2 {
		frac += "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid amount %q", s)
	}
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid amount %q", s)
	}
	v := w*100 + f
	if neg {
		v = -v
	}
	return Money(v), nil
}

// String renders Money as a decimal rupee string, e.g. "12.50".
func (m Money) String() string {
	sign := ""
	v := int64(m)
	if v < 0 {
		sign = "-"
		v = -v
	}
	return fmt.Sprintf("%s%d.%02d", sign, v/100, v%100)
}

// Float returns the rupee value as float64 for display and charts only.
func (m Money) Float() float64 { return float64(m) / 100 }

// MarshalJSON writes Money as a JSON number in rupees (e.g. 12.5).
func (m Money) MarshalJSON() ([]byte, error) {
	s := m.String()
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "" || s == "-" {
		s = "0"
	}
	return []byte(s), nil
}

// UnmarshalJSON accepts a JSON number or string in rupees without float conversion.
func (m *Money) UnmarshalJSON(b []byte) error {
	raw := strings.TrimSpace(string(b))
	if raw == "null" {
		*m = 0
		return nil
	}
	if strings.HasPrefix(raw, `"`) {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		raw = s
	}
	if strings.ContainsAny(raw, "eE") {
		f, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return fmt.Errorf("invalid amount %q", raw)
		}
		raw = strconv.FormatFloat(f, 'f', 2, 64)
	}
	v, err := ParseMoney(raw)
	if err != nil {
		return err
	}
	*m = v
	return nil
}

// MinMoney returns the smaller of two amounts.
func MinMoney(a, b Money) Money {
	if a < b {
		return a
	}
	return b
}
