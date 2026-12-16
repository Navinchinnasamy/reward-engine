package reward

import (
	"strings"
	"testing"

	"rewardengine/internal/domain"
)

type seqRandom struct {
	vals []int
	i    int
}

func (s *seqRandom) Intn(n int) int { v := s.vals[s.i%len(s.vals)] % n; s.i++; return v }

func calc(t *testing.T, cfg domain.RewardConfig, amount domain.Money, rnd Random) domain.RewardValue {
	t.Helper()
	r := NewRegistry()
	if errs := r.Validate(cfg); len(errs) > 0 {
		t.Fatalf("validate: %v", errs)
	}
	c, _ := r.Get(cfg.Type)
	v, err := c.Calculate(&domain.Transaction{Amount: amount}, cfg, rnd)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestFixedCashback(t *testing.T) {
	v := calc(t, domain.RewardConfig{Type: domain.RewardCashbackFixed, FixedAmount: 2500}, 100000, nil)
	if v.Cashback != 2500 || v.Cost != 2500 {
		t.Fatalf("%+v", v)
	}
}

func TestPercentCashback_CapAndRounding(t *testing.T) {
	cfg := domain.RewardConfig{Type: domain.RewardCashbackPercent, Percent: 5, MaxAmount: domain.Rupees(50)}
	if v := calc(t, cfg, domain.Rupees(500), nil); v.Cashback != domain.Rupees(25) {
		t.Errorf("5%% of 500 = %v", v.Cashback)
	}
	if v := calc(t, cfg, domain.Rupees(5000), nil); v.Cashback != domain.Rupees(50) {
		t.Errorf("cap not applied: %v", v.Cashback)
	}
	if v := calc(t, domain.RewardConfig{Type: domain.RewardCashbackPercent, Percent: 1.5}, 3333, nil); v.Cashback != 50 {
		t.Errorf("rounding: 1.5%% of 33.33 = %v want 0.50", v.Cashback)
	}
}

func TestTieredCashback(t *testing.T) {
	cfg := domain.RewardConfig{Type: domain.RewardCashbackTiered, MaxAmount: domain.Rupees(500), Tiers: []domain.Tier{
		{MinAmount: domain.Rupees(1000), MaxAmount: domain.Rupees(5000), Percent: 1},
		{MinAmount: domain.Rupees(5000), MaxAmount: domain.Rupees(50000), Percent: 2},
		{MinAmount: domain.Rupees(50000), Fixed: domain.Rupees(800)},
	}}
	cases := map[domain.Money]domain.Money{
		domain.Rupees(999): 0, domain.Rupees(1000): domain.Rupees(10), domain.Rupees(4999): 4999,
		domain.Rupees(5000): domain.Rupees(100), domain.Rupees(30000): domain.Rupees(500), domain.Rupees(60000): domain.Rupees(500),
	}
	for amt, want := range cases {
		if v := calc(t, cfg, amt, nil); v.Cashback != want {
			t.Errorf("amount %v: got %v want %v", amt, v.Cashback, want)
		}
	}
}

func TestPoints(t *testing.T) {
	v := calc(t, domain.RewardConfig{Type: domain.RewardPointsFixed, Points: 100}, 1, nil)
	if v.Points != 100 || v.Cost != 2500 {
		t.Errorf("fixed points %+v", v)
	}
	cfg := domain.RewardConfig{Type: domain.RewardPointsPerAmount, PointsPerUnit: 2, UnitAmount: domain.Rupees(100), MaxPoints: 50, PointValue: 10}
	if v := calc(t, cfg, domain.Rupees(750), nil); v.Points != 14 || v.Cost != 140 {
		t.Errorf("per amount %+v", v)
	}
	if v := calc(t, cfg, domain.Rupees(10000), nil); v.Points != 50 {
		t.Errorf("max points %+v", v)
	}
	if v := calc(t, cfg, domain.Rupees(99), nil); v.Points != 0 || !v.IsZero() {
		t.Errorf("below unit %+v", v)
	}
	if PointsForCost(domain.RewardConfig{}, 100) != 4 || PointsForCost(cfg, 95) != 9 {
		t.Error("PointsForCost")
	}
}

func TestScratchCard_WeightedPick(t *testing.T) {
	cfg := domain.RewardConfig{Type: domain.RewardScratchCard, Options: []domain.ScratchOption{
		{Label: "Better luck next time", Weight: 50}, {Label: "₹10", Amount: 1000, Weight: 40}, {Label: "50 points", Points: 50, Weight: 10},
	}}
	if v := calc(t, cfg, 1, &seqRandom{vals: []int{0}}); !v.IsZero() || v.Label != "Better luck next time" {
		t.Errorf("pick 0: %+v", v)
	}
	if v := calc(t, cfg, 1, &seqRandom{vals: []int{50}}); v.Cashback != 1000 {
		t.Errorf("pick 50: %+v", v)
	}
	if v := calc(t, cfg, 1, &seqRandom{vals: []int{95}}); v.Points != 50 || v.Cost != 1250 {
		t.Errorf("pick 95: %+v", v)
	}
	// distribution sanity with crypto random
	counts := map[string]int{}
	c, _ := NewRegistry().Get(domain.RewardScratchCard)
	for i := 0; i < 5000; i++ {
		v, _ := c.Calculate(&domain.Transaction{}, cfg, CryptoRandom{})
		counts[v.Label]++
	}
	if counts["Better luck next time"] < 2200 || counts["50 points"] > 800 {
		t.Errorf("distribution off: %v", counts)
	}
}

func TestVoucher(t *testing.T) {
	v := calc(t, domain.RewardConfig{Type: domain.RewardVoucher, VoucherPrefix: "fest", VoucherValue: domain.Rupees(100)}, 1, CryptoRandom{})
	if !strings.HasPrefix(v.VoucherCode, "FEST-") || len(v.VoucherCode) != 15 || v.Cost != domain.Rupees(100) {
		t.Errorf("%+v", v)
	}
	if strings.ContainsAny(v.VoucherCode[5:], "0O1I") {
		t.Error("ambiguous characters in code")
	}
}

func TestValidate_Negative(t *testing.T) {
	r := NewRegistry()
	bad := []domain.RewardConfig{
		{Type: "MYSTERY"},
		{Type: domain.RewardCashbackFixed},
		{Type: domain.RewardCashbackPercent, Percent: 150},
		{Type: domain.RewardCashbackPercent, Percent: 5, MaxAmount: -1},
		{Type: domain.RewardCashbackTiered},
		{Type: domain.RewardCashbackTiered, Tiers: []domain.Tier{{MinAmount: 100, MaxAmount: 50, Percent: 1}}},
		{Type: domain.RewardCashbackTiered, Tiers: []domain.Tier{{MinAmount: 0, MaxAmount: 500, Percent: 1}, {MinAmount: 400, Percent: 2}}},
		{Type: domain.RewardCashbackTiered, Tiers: []domain.Tier{{MinAmount: 0}}},
		{Type: domain.RewardPointsFixed},
		{Type: domain.RewardPointsPerAmount, PointsPerUnit: 1},
		{Type: domain.RewardScratchCard, Options: []domain.ScratchOption{{Label: "x", Weight: 1}}},
		{Type: domain.RewardScratchCard, Options: []domain.ScratchOption{{Label: "", Weight: 0}, {Label: "y", Weight: 1, Amount: -5}}},
		{Type: domain.RewardVoucher, VoucherPrefix: "WAYTOOLONGPREFIX"},
		{Type: domain.RewardPointsFixed, Points: 5, PointValue: -1},
	}
	for i, cfg := range bad {
		if errs := r.Validate(cfg); len(errs) == 0 {
			t.Errorf("case %d (%s): expected errors", i, cfg.Type)
		}
	}
}

func TestRegistry_RegisterCustom(t *testing.T) {
	r := NewRegistry()
	if _, err := r.Get("NOPE"); err == nil {
		t.Fatal("expected error")
	}
	r.Register(fixedCashback{})
	if c, err := r.Get(domain.RewardCashbackFixed); err != nil || !c.SupportsPartial() {
		t.Fatal("register failed")
	}
}
