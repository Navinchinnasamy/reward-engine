package rules

import (
	"encoding/json"
	"testing"
	"time"

	"rewardengine/internal/domain"
)

var ist, _ = time.LoadLocation("Asia/Kolkata")

func cond(t *testing.T, js string) *domain.Condition {
	t.Helper()
	var c domain.Condition
	if err := json.Unmarshal([]byte(js), &c); err != nil {
		t.Fatal(err)
	}
	return &c
}

func txn() *domain.Transaction {
	// Saturday 14 Dec 2026, 13:30 IST
	ts := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC)
	return &domain.Transaction{TransactionID: "T1", UserID: "U1", Amount: domain.Rupees(500), TxnType: "UPI",
		Channel: "APP", MCC: "5812", Timestamp: ts,
		Attributes: map[string]any{"tier": "GOLD", "age": 31.0, "isNewUser": true, "city": "Chennai"}}
}

func eval(t *testing.T, js string) bool {
	t.Helper()
	p, errs := Compile(cond(t, js))
	if errs != nil {
		t.Fatalf("compile errors: %v", errs)
	}
	return p(TxnFields{Txn: txn(), Loc: ist})
}

func TestCompile_PositiveCases(t *testing.T) {
	cases := []struct {
		name string
		js   string
		want bool
	}{
		{"amount gte", `{"type":"rule","field":"amount","operator":"gte","value":100}`, true},
		{"amount lt", `{"type":"rule","field":"amount","operator":"lt","value":"499.99"}`, false},
		{"amount between", `{"type":"rule","field":"amount","operator":"between","value":[100,500]}`, true},
		{"type eq case-insensitive", `{"type":"rule","field":"txnType","operator":"eq","value":"upi"}`, true},
		{"type neq", `{"type":"rule","field":"txnType","operator":"neq","value":"CARD"}`, true},
		{"mcc in", `{"type":"rule","field":"mcc","operator":"in","value":["5812","5814"]}`, true},
		{"mcc in comma string", `{"type":"rule","field":"mcc","operator":"in","value":"5411, 5812"}`, true},
		{"mcc not in", `{"type":"rule","field":"mcc","operator":"not_in","value":["5411"]}`, true},
		{"weekend", `{"type":"rule","field":"dayOfWeek","operator":"in","value":["SAT","SUNDAY"]}`, true},
		{"hour IST", `{"type":"rule","field":"hour","operator":"eq","value":13}`, true},
		{"day of month", `{"type":"rule","field":"dayOfMonth","operator":"gte","value":10}`, true},
		{"custom string attr", `{"type":"rule","field":"tier","operator":"eq","value":"gold"}`, true},
		{"custom numeric attr", `{"type":"rule","field":"age","operator":"gt","value":30}`, true},
		{"custom bool attr", `{"type":"rule","field":"isNewUser","operator":"eq","value":"true"}`, true},
		{"attributes prefix", `{"type":"rule","field":"attributes.city","operator":"starts_with","value":"Che"}`, true},
		{"contains", `{"type":"rule","field":"city","operator":"contains","value":"enna"}`, true},
		{"exists", `{"type":"rule","field":"tier","operator":"exists"}`, true},
		{"not exists", `{"type":"rule","field":"referrer","operator":"not_exists"}`, true},
		{"missing attr eq false", `{"type":"rule","field":"referrer","operator":"eq","value":"x"}`, false},
		{"and group", `{"type":"group","logic":"AND","children":[{"type":"rule","field":"txnType","operator":"eq","value":"UPI"},{"type":"rule","field":"amount","operator":"gte","value":1000}]}`, false},
		{"or group", `{"type":"group","logic":"OR","children":[{"type":"rule","field":"txnType","operator":"eq","value":"CARD"},{"type":"rule","field":"amount","operator":"gte","value":100}]}`, true},
		{"not group", `{"type":"group","negate":true,"children":[{"type":"rule","field":"txnType","operator":"eq","value":"UPI"}]}`, false},
		{"nested", `{"type":"group","children":[{"type":"group","logic":"OR","children":[{"type":"rule","field":"tier","operator":"eq","value":"PLATINUM"},{"type":"rule","field":"tier","operator":"eq","value":"GOLD"}]},{"type":"rule","field":"channel","operator":"eq","value":"APP"}]}`, true},
		{"empty root", `{"type":"group","children":[]}`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := eval(t, tc.js); got != tc.want {
				t.Errorf("got %v want %v", got, tc.want)
			}
		})
	}
}

func TestCompile_NilIsAlwaysTrue(t *testing.T) {
	p, errs := Compile(nil)
	if errs != nil || !p(TxnFields{Txn: txn()}) {
		t.Fatal("nil condition should match")
	}
}

func TestCompile_NegativeCases(t *testing.T) {
	cases := map[string]string{
		"bad type":           `{"type":"thing"}`,
		"bad logic":          `{"type":"group","logic":"XOR","children":[{"type":"rule","field":"amount","operator":"gt","value":1}]}`,
		"empty nested group": `{"type":"group","children":[{"type":"group","children":[]}]}`,
		"missing field":      `{"type":"rule","operator":"eq","value":1}`,
		"unknown operator":   `{"type":"rule","field":"amount","operator":"approx","value":1}`,
		"missing value":      `{"type":"rule","field":"amount","operator":"gt"}`,
		"amount not number":  `{"type":"rule","field":"amount","operator":"gt","value":"lots"}`,
		"gt on text":         `{"type":"rule","field":"txnType","operator":"gt","value":"UPI"}`,
		"contains on number": `{"type":"rule","field":"amount","operator":"contains","value":"5"}`,
		"in not list":        `{"type":"rule","field":"mcc","operator":"in","value":5}`,
		"in empty list":      `{"type":"rule","field":"mcc","operator":"in","value":[]}`,
		"between one value":  `{"type":"rule","field":"amount","operator":"between","value":[1]}`,
		"between reversed":   `{"type":"rule","field":"amount","operator":"between","value":[500,100]}`,
		"between on text":    `{"type":"rule","field":"mcc","operator":"between","value":[1,2]}`,
		"bad day":            `{"type":"rule","field":"dayOfWeek","operator":"eq","value":"FUNDAY"}`,
		"hour not number":    `{"type":"rule","field":"hour","operator":"eq","value":"noon"}`,
		"bad item in list":   `{"type":"rule","field":"amount","operator":"in","value":[1,"x"]}`,
	}
	for name, js := range cases {
		t.Run(name, func(t *testing.T) {
			if _, errs := Compile(cond(t, js)); len(errs) == 0 {
				t.Errorf("expected validation error")
			}
		})
	}
}

func TestCompile_DepthLimit(t *testing.T) {
	c := &domain.Condition{Type: "rule", Field: "amount", Operator: "gt", Value: 1.0}
	for i := 0; i < 10; i++ {
		c = &domain.Condition{Type: "group", Children: []domain.Condition{*c}}
	}
	if _, errs := Compile(c); len(errs) == 0 {
		t.Fatal("expected depth error")
	}
}

func TestTxnFields_BuiltinsMissing(t *testing.T) {
	f := TxnFields{Txn: &domain.Transaction{UserID: "U", Timestamp: time.Now()}}
	for _, n := range []string{"txnType", "channel", "paymentMethod", "merchantId", "mcc", "currency", "custom"} {
		if _, ok := f.Get(n); ok {
			t.Errorf("%s should be missing", n)
		}
	}
	if v, _ := f.Get("dayOfWeek"); v == "" {
		t.Error("dayOfWeek should default to UTC")
	}
}

func BenchmarkPredicate(b *testing.B) {
	c := &domain.Condition{Type: "group", Children: []domain.Condition{
		{Type: "rule", Field: "txnType", Operator: "in", Value: []any{"UPI", "CARD"}},
		{Type: "rule", Field: "amount", Operator: "gte", Value: 100.0},
		{Type: "rule", Field: "tier", Operator: "eq", Value: "GOLD"},
	}}
	p, _ := Compile(c)
	f := TxnFields{Txn: txn(), Loc: ist}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p(f)
	}
}
