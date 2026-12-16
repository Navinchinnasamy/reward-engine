// Package rules compiles a campaign's condition tree into a fast predicate.
// Compilation validates the tree once, so evaluation at request time does no
// parsing or reflection on rule definitions.
package rules

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"rewardengine/internal/domain"
)

// Kind is the data type of a field.
type Kind string

const (
	KindMoney  Kind = "money"
	KindNumber Kind = "number"
	KindString Kind = "string"
	KindDay    Kind = "day"
	KindAny    Kind = "any" // custom attribute, typed at runtime
)

// FieldSpec describes a field rules can reference (also used by the UI).
type FieldSpec struct {
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Kind    Kind     `json:"kind"`
	Options []string `json:"options,omitempty"`
}

// BuiltinFields are the transaction fields known to the engine. Any other
// field name is looked up in Transaction.Attributes.
var BuiltinFields = []FieldSpec{
	{Name: "amount", Label: "Transaction amount (₹)", Kind: KindMoney},
	{Name: "txnType", Label: "Transaction type", Kind: KindString, Options: []string{"UPI", "CARD", "BILL_PAY", "RECHARGE", "WALLET_LOAD", "P2P", "LOAN_REPAYMENT", "INSURANCE"}},
	{Name: "channel", Label: "Channel", Kind: KindString, Options: []string{"APP", "WEB", "POS", "QR"}},
	{Name: "paymentMethod", Label: "Payment method", Kind: KindString, Options: []string{"UPI", "DEBIT_CARD", "CREDIT_CARD", "WALLET", "NETBANKING"}},
	{Name: "merchantId", Label: "Merchant ID", Kind: KindString},
	{Name: "mcc", Label: "Merchant category code (MCC)", Kind: KindString, Options: []string{"5411", "5812", "5814", "4900", "4814", "5541", "5999"}},
	{Name: "currency", Label: "Currency", Kind: KindString, Options: []string{"INR"}},
	{Name: "userId", Label: "User ID", Kind: KindString},
	{Name: "dayOfWeek", Label: "Day of week", Kind: KindDay, Options: []string{"MON", "TUE", "WED", "THU", "FRI", "SAT", "SUN"}},
	{Name: "hour", Label: "Hour of day (0-23)", Kind: KindNumber},
	{Name: "dayOfMonth", Label: "Day of month (1-31)", Kind: KindNumber},
	{Name: "userSegment", Label: "User segment (attribute)", Kind: KindAny, Options: []string{"NEW", "REGULAR", "DORMANT", "HNI"}},
	{Name: "tier", Label: "Loyalty tier (attribute)", Kind: KindAny, Options: []string{"SILVER", "GOLD", "PLATINUM"}},
	{Name: "city", Label: "City (attribute)", Kind: KindAny},
	{Name: "isNewUser", Label: "Is new user (attribute)", Kind: KindAny, Options: []string{"true", "false"}},
}

// OperatorSpec describes an operator for the UI.
type OperatorSpec struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Arity string `json:"arity"` // "none" | "single" | "list" | "range"
}

// Operators supported in rules.
var Operators = []OperatorSpec{
	{"eq", "equals", "single"}, {"neq", "not equals", "single"},
	{"gt", "greater than", "single"}, {"gte", "greater or equal", "single"},
	{"lt", "less than", "single"}, {"lte", "less or equal", "single"},
	{"in", "is one of", "list"}, {"not_in", "is not one of", "list"},
	{"between", "between (inclusive)", "range"},
	{"contains", "contains", "single"}, {"starts_with", "starts with", "single"},
	{"exists", "is present", "none"}, {"not_exists", "is missing", "none"},
}

const (
	maxDepth = 8
	maxNodes = 200
)

// Fields gives rule access to the values being evaluated.
type Fields interface {
	Get(name string) (any, bool)
}

// Predicate is a compiled rule tree.
type Predicate func(Fields) bool

// AlwaysTrue matches everything (campaign without conditions).
var AlwaysTrue Predicate = func(Fields) bool { return true }

var specByName = func() map[string]FieldSpec {
	m := make(map[string]FieldSpec, len(BuiltinFields))
	for _, f := range BuiltinFields {
		m[f.Name] = f
	}
	return m
}()

var arityByOp = func() map[string]string {
	m := map[string]string{}
	for _, o := range Operators {
		m[o.Name] = o.Arity
	}
	return m
}()

// Compile validates the condition tree and returns a predicate.
// A nil tree or an empty root group matches every transaction.
func Compile(c *domain.Condition) (Predicate, []domain.FieldError) {
	if c == nil {
		return AlwaysTrue, nil
	}
	v := &domain.ValidationError{}
	count := 0
	p := compileNode(c, "conditions", 0, true, &count, v)
	if count > maxNodes {
		v.Add("conditions", "too many conditions (max %d)", maxNodes)
	}
	if len(v.Errors) > 0 {
		return nil, v.Errors
	}
	return p, nil
}

func compileNode(c *domain.Condition, path string, depth int, root bool, count *int, v *domain.ValidationError) Predicate {
	*count++
	if depth > maxDepth {
		v.Add(path, "nesting too deep (max %d)", maxDepth)
		return nil
	}
	switch strings.ToLower(c.Type) {
	case "group":
		return compileGroup(c, path, depth, root, count, v)
	case "rule":
		return compileRule(c, path, v)
	default:
		v.Add(path+".type", "must be 'group' or 'rule'")
		return nil
	}
}

func compileGroup(c *domain.Condition, path string, depth int, root bool, count *int, v *domain.ValidationError) Predicate {
	logic := strings.ToUpper(c.Logic)
	if logic == "" {
		logic = "AND"
	}
	if logic != "AND" && logic != "OR" {
		v.Add(path+".logic", "must be AND or OR")
		return nil
	}
	if len(c.Children) == 0 {
		if !root {
			v.Add(path, "group has no conditions")
			return nil
		}
		if c.Negate {
			return func(Fields) bool { return false }
		}
		return AlwaysTrue
	}
	children := make([]Predicate, 0, len(c.Children))
	for i := range c.Children {
		p := compileNode(&c.Children[i], fmt.Sprintf("%s.children[%d]", path, i), depth+1, false, count, v)
		children = append(children, p)
	}
	if len(v.Errors) > 0 {
		return nil
	}
	var p Predicate
	if logic == "AND" {
		p = func(f Fields) bool {
			for _, ch := range children {
				if !ch(f) {
					return false
				}
			}
			return true
		}
	} else {
		p = func(f Fields) bool {
			for _, ch := range children {
				if ch(f) {
					return true
				}
			}
			return false
		}
	}
	if c.Negate {
		inner := p
		p = func(f Fields) bool { return !inner(f) }
	}
	return p
}

func compileRule(c *domain.Condition, path string, v *domain.ValidationError) Predicate {
	field := strings.TrimSpace(c.Field)
	if field == "" {
		v.Add(path+".field", "is required")
		return nil
	}
	op := strings.ToLower(c.Operator)
	arity, ok := arityByOp[op]
	if !ok {
		v.Add(path+".operator", "unknown operator %q", c.Operator)
		return nil
	}
	spec, builtin := specByName[field]
	if !builtin {
		spec = FieldSpec{Name: field, Kind: KindAny}
	}
	if strings.HasPrefix(field, "attributes.") {
		spec.Name = strings.TrimPrefix(field, "attributes.")
	}
	name := spec.Name

	switch arity {
	case "none":
		if op == "exists" {
			return func(f Fields) bool { x, ok := f.Get(name); return ok && x != nil && x != "" }
		}
		return func(f Fields) bool { x, ok := f.Get(name); return !ok || x == nil || x == "" }
	case "single":
		if c.Value == nil {
			v.Add(path+".value", "is required")
			return nil
		}
		if (op == "contains" || op == "starts_with") && (spec.Kind == KindMoney || spec.Kind == KindNumber) {
			v.Add(path+".operator", "%s works only on text fields", op)
			return nil
		}
		val, err := normalize(spec.Kind, c.Value)
		if err != nil {
			v.Add(path+".value", "%v", err)
			return nil
		}
		if (op == "gt" || op == "gte" || op == "lt" || op == "lte") && (spec.Kind == KindString || spec.Kind == KindDay) {
			v.Add(path+".operator", "%s needs a numeric field", op)
			return nil
		}
		return singlePredicate(name, spec.Kind, op, val)
	case "list":
		list, ok := c.Value.([]any)
		if !ok {
			if s, isStr := c.Value.(string); isStr && strings.TrimSpace(s) != "" {
				for _, part := range strings.Split(s, ",") {
					list = append(list, strings.TrimSpace(part))
				}
			} else {
				v.Add(path+".value", "must be a non-empty list")
				return nil
			}
		}
		if len(list) == 0 {
			v.Add(path+".value", "must be a non-empty list")
			return nil
		}
		vals := make([]value, 0, len(list))
		for i, item := range list {
			nv, err := normalize(spec.Kind, item)
			if err != nil {
				v.Add(fmt.Sprintf("%s.value[%d]", path, i), "%v", err)
				return nil
			}
			vals = append(vals, nv)
		}
		in := func(f Fields) bool {
			x, ok := f.Get(name)
			if !ok {
				return false
			}
			for _, cand := range vals {
				if equal(spec.Kind, x, cand) {
					return true
				}
			}
			return false
		}
		if op == "in" {
			return in
		}
		return func(f Fields) bool { return !in(f) }
	case "range":
		list, ok := c.Value.([]any)
		if !ok || len(list) != 2 {
			v.Add(path+".value", "between needs [min, max]")
			return nil
		}
		if spec.Kind == KindString || spec.Kind == KindDay {
			v.Add(path+".operator", "between needs a numeric field")
			return nil
		}
		lo, err1 := normalize(spec.Kind, list[0])
		hi, err2 := normalize(spec.Kind, list[1])
		if err1 != nil || err2 != nil {
			v.Add(path+".value", "between needs two numbers")
			return nil
		}
		if lo.num > hi.num {
			v.Add(path+".value", "min must not exceed max")
			return nil
		}
		return func(f Fields) bool {
			x, ok := f.Get(name)
			if !ok {
				return false
			}
			n, ok := toNumber(spec.Kind, x)
			return ok && n >= lo.num && n <= hi.num
		}
	}
	return nil
}

// value is a normalized rule operand.
type value struct {
	num   float64 // for money: paise; for numbers: the number
	str   string  // lower-cased text
	isNum bool
}

func normalize(kind Kind, raw any) (value, error) {
	switch kind {
	case KindMoney:
		var m domain.Money
		var err error
		switch x := raw.(type) {
		case float64:
			m, err = domain.ParseMoney(strconv.FormatFloat(x, 'f', -1, 64))
		case int:
			m = domain.Rupees(int64(x))
		case int64:
			m = domain.Rupees(x)
		case string:
			m, err = domain.ParseMoney(x)
		default:
			err = fmt.Errorf("expected an amount")
		}
		if err != nil {
			return value{}, fmt.Errorf("expected an amount in rupees")
		}
		return value{num: float64(m), isNum: true}, nil
	case KindNumber:
		n, ok := anyToFloat(raw)
		if !ok {
			return value{}, fmt.Errorf("expected a number")
		}
		return value{num: n, isNum: true}, nil
	case KindDay:
		s := strings.ToUpper(strings.TrimSpace(fmt.Sprint(raw)))
		if len(s) > 3 {
			s = s[:3]
		}
		switch s {
		case "MON", "TUE", "WED", "THU", "FRI", "SAT", "SUN":
			return value{str: strings.ToLower(s)}, nil
		}
		return value{}, fmt.Errorf("expected a day like MON or SAT")
	case KindString:
		s, ok := raw.(string)
		if !ok {
			if n, isNum := anyToFloat(raw); isNum {
				s = strconv.FormatFloat(n, 'f', -1, 64)
			} else {
				return value{}, fmt.Errorf("expected text")
			}
		}
		return value{str: strings.ToLower(strings.TrimSpace(s))}, nil
	default: // KindAny
		val := value{str: strings.ToLower(strings.TrimSpace(fmt.Sprint(raw)))}
		if n, ok := anyToFloat(raw); ok {
			val.num, val.isNum = n, true
		}
		return val, nil
	}
}

func anyToFloat(raw any) (float64, bool) {
	switch x := raw.(type) {
	case float64:
		return x, !math.IsNaN(x)
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case domain.Money:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	case interface{ Float64() (float64, error) }:
		f, err := x.Float64()
		return f, err == nil
	}
	return 0, false
}

func toNumber(kind Kind, x any) (float64, bool) {
	if m, ok := x.(domain.Money); ok {
		return float64(m), true
	}
	return anyToFloat(x)
}

func toText(x any) string {
	switch s := x.(type) {
	case string:
		return strings.ToLower(strings.TrimSpace(s))
	case float64:
		return strconv.FormatFloat(s, 'f', -1, 64)
	}
	return strings.ToLower(strings.TrimSpace(fmt.Sprint(x)))
}

func equal(kind Kind, x any, v value) bool {
	switch kind {
	case KindMoney, KindNumber:
		n, ok := toNumber(kind, x)
		return ok && n == v.num
	case KindAny:
		if v.isNum {
			if n, ok := anyToFloat(x); ok {
				return n == v.num
			}
		}
		return toText(x) == v.str
	default:
		return toText(x) == v.str
	}
}

func singlePredicate(name string, kind Kind, op string, v value) Predicate {
	cmp := func(f Fields, test func(n float64) bool) bool {
		x, ok := f.Get(name)
		if !ok {
			return false
		}
		n, ok := toNumber(kind, x)
		return ok && test(n)
	}
	switch op {
	case "eq":
		return func(f Fields) bool { x, ok := f.Get(name); return ok && equal(kind, x, v) }
	case "neq":
		return func(f Fields) bool { x, ok := f.Get(name); return !ok || !equal(kind, x, v) }
	case "gt":
		return func(f Fields) bool { return cmp(f, func(n float64) bool { return n > v.num }) }
	case "gte":
		return func(f Fields) bool { return cmp(f, func(n float64) bool { return n >= v.num }) }
	case "lt":
		return func(f Fields) bool { return cmp(f, func(n float64) bool { return n < v.num }) }
	case "lte":
		return func(f Fields) bool { return cmp(f, func(n float64) bool { return n <= v.num }) }
	case "contains":
		return func(f Fields) bool { x, ok := f.Get(name); return ok && strings.Contains(toText(x), v.str) }
	case "starts_with":
		return func(f Fields) bool { x, ok := f.Get(name); return ok && strings.HasPrefix(toText(x), v.str) }
	}
	return func(Fields) bool { return false }
}

// TxnFields exposes a transaction to rules. Time-based fields use loc.
type TxnFields struct {
	Txn *domain.Transaction
	Loc *time.Location
}

var dayNames = [...]string{"SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"}

// Get returns the value of a builtin field or a custom attribute.
func (t TxnFields) Get(name string) (any, bool) {
	tx := t.Txn
	switch name {
	case "amount":
		return tx.Amount, true
	case "txnType":
		return tx.TxnType, tx.TxnType != ""
	case "channel":
		return tx.Channel, tx.Channel != ""
	case "paymentMethod":
		return tx.PaymentMethod, tx.PaymentMethod != ""
	case "merchantId":
		return tx.MerchantID, tx.MerchantID != ""
	case "mcc":
		return tx.MCC, tx.MCC != ""
	case "currency":
		return tx.Currency, tx.Currency != ""
	case "userId":
		return tx.UserID, true
	case "dayOfWeek":
		return dayNames[t.localTime().Weekday()], true
	case "hour":
		return float64(t.localTime().Hour()), true
	case "dayOfMonth":
		return float64(t.localTime().Day()), true
	}
	if tx.Attributes == nil {
		return nil, false
	}
	x, ok := tx.Attributes[name]
	return x, ok
}

func (t TxnFields) localTime() time.Time {
	loc := t.Loc
	if loc == nil {
		loc = time.UTC
	}
	return t.Txn.Timestamp.In(loc)
}
