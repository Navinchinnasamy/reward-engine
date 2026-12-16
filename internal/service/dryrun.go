package service

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"rewardengine/internal/budget"
	"rewardengine/internal/counter"
	"rewardengine/internal/domain"
	"rewardengine/internal/engine"
	"rewardengine/internal/reward"
	"rewardengine/internal/schedule"
	"rewardengine/internal/store"
)

// CampaignReader loads campaigns for a dry run.
type CampaignReader interface {
	GetCampaign(ctx context.Context, id int64) (*domain.Campaign, error)
	ListCampaigns(ctx context.Context, f store.CampaignFilter) ([]*domain.Campaign, error)
}

// DryRunService evaluates transactions in a sandbox: fresh in-memory budgets
// and counters, nothing written to the ledger or to Redis.
type DryRunService struct {
	Campaigns CampaignReader
	Rewards   *reward.Registry
	Validator Validator
	Loc       *time.Location
	MaxRows   int // maximum transactions per run
	MaxReturn int // maximum per-transaction rows returned
}

// DryRunRequest selects campaigns and transactions.
type DryRunRequest struct {
	CampaignIDs   []int64              `json:"campaignIds,omitempty"`
	IncludeActive bool                 `json:"includeActive,omitempty"`
	Draft         *domain.Campaign     `json:"draft,omitempty"` // unsaved campaign from the editor
	Transactions  []domain.Transaction `json:"transactions"`
}

// DryRunCampaignStat aggregates outcomes per campaign.
type DryRunCampaignStat struct {
	CampaignID      int64        `json:"campaignId"`
	Code            string       `json:"code"`
	Name            string       `json:"name"`
	Status          string       `json:"status"`
	Matched         int          `json:"matched"`
	Rewarded        int          `json:"rewarded"`
	NotEligible     int          `json:"notEligible"`
	NthSkipped      int          `json:"nthSkipped"`
	BudgetExhausted int          `json:"budgetExhausted"`
	NoWin           int          `json:"noWin"`
	Skipped         int          `json:"skipped"`
	Cashback        domain.Money `json:"cashback"`
	Points          int64        `json:"points"`
	Cost            domain.Money `json:"cost"`
}

// DryRunRow is the outcome for one transaction.
type DryRunRow struct {
	Index         int               `json:"index"`
	TransactionID string            `json:"transactionId"`
	UserID        string            `json:"userId"`
	Amount        domain.Money      `json:"amount"`
	TxnType       string            `json:"txnType,omitempty"`
	Timestamp     time.Time         `json:"timestamp"`
	TotalCashback domain.Money      `json:"totalCashback"`
	TotalPoints   int64             `json:"totalPoints"`
	Rewards       []domain.Reward   `json:"rewards"`
	Decisions     []domain.Decision `json:"decisions"`
}

// RowError reports a CSV row that could not be used.
type RowError struct {
	Row     int    `json:"row"`
	Message string `json:"message"`
}

// DryRunSummary totals a run.
type DryRunSummary struct {
	Transactions         int          `json:"transactions"`
	RewardedTransactions int          `json:"rewardedTransactions"`
	Rewards              int          `json:"rewards"`
	TotalCashback        domain.Money `json:"totalCashback"`
	TotalPoints          int64        `json:"totalPoints"`
	TotalCost            domain.Money `json:"totalCost"`
	UniqueUsers          int          `json:"uniqueUsers"`
	DurationMs           int64        `json:"durationMs"`
	RowsSkipped          int          `json:"rowsSkipped"`
}

// DryRunReport is the full answer.
type DryRunReport struct {
	Summary   DryRunSummary        `json:"summary"`
	Campaigns []DryRunCampaignStat `json:"campaigns"`
	Rows      []DryRunRow          `json:"rows"`
	Truncated bool                 `json:"truncated"`
	Errors    []RowError           `json:"errors"`
}

// ErrNoCampaigns means the request selected nothing to evaluate.
var ErrNoCampaigns = errors.New("select at least one campaign, include active campaigns, or provide a draft")

// Run evaluates the request's transactions.
func (s *DryRunService) Run(ctx context.Context, req DryRunRequest) (*DryRunReport, error) {
	if len(req.Transactions) == 0 {
		return nil, &domain.ValidationError{Errors: []domain.FieldError{{Field: "transactions", Message: "provide at least one transaction"}}}
	}
	maxRows := s.MaxRows
	if maxRows <= 0 {
		maxRows = 50000
	}
	if len(req.Transactions) > maxRows {
		return nil, &domain.ValidationError{Errors: []domain.FieldError{{Field: "transactions", Message: fmt.Sprintf("at most %d transactions per dry run", maxRows)}}}
	}
	campaigns, err := s.collect(ctx, req)
	if err != nil {
		return nil, err
	}
	eng := &engine.Engine{Rewards: s.Rewards, Budgets: budget.NewMemoryStore(), Counters: counter.NewMemoryStore(),
		Random: reward.CryptoRandom{}, Schedule: schedule.Calculator{Loc: s.Loc}, Loc: s.Loc}

	stats := make(map[int64]*DryRunCampaignStat, len(campaigns))
	order := make([]int64, 0, len(campaigns))
	for _, cc := range campaigns {
		c := cc.Campaign
		stats[c.ID] = &DryRunCampaignStat{CampaignID: c.ID, Code: c.Code, Name: c.Name, Status: string(c.Status)}
		order = append(order, c.ID)
	}
	maxReturn := s.MaxReturn
	if maxReturn <= 0 {
		maxReturn = 2000
	}
	rep := &DryRunReport{Rows: []DryRunRow{}, Errors: []RowError{}}
	users := map[string]struct{}{}
	start := time.Now()
	for i := range req.Transactions {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		txn := req.Transactions[i]
		if txn.TransactionID == "" {
			txn.TransactionID = fmt.Sprintf("DRY-%d", i+1)
		}
		if errs := txn.Validate(); len(errs) > 0 {
			rep.Errors = append(rep.Errors, RowError{Row: i + 1, Message: (&domain.ValidationError{Errors: errs}).Error()})
			rep.Summary.RowsSkipped++
			continue
		}
		res, err := eng.Evaluate(ctx, &txn, campaigns, engine.Options{IgnoreStatus: true})
		if err != nil {
			return nil, err
		}
		users[txn.UserID] = struct{}{}
		rep.Summary.Transactions++
		if len(res.Rewards) > 0 {
			rep.Summary.RewardedTransactions++
		}
		for _, d := range res.Decisions {
			st := stats[d.CampaignID]
			if st == nil {
				continue
			}
			switch d.Outcome {
			case domain.DecisionRewarded:
				st.Matched++
				st.Rewarded++
			case domain.DecisionNotEligible, domain.DecisionNotInWindow:
				st.NotEligible++
			case domain.DecisionNthNotMatched:
				st.Matched++
				st.NthSkipped++
			case domain.DecisionBudgetExhausted:
				st.Matched++
				st.BudgetExhausted++
			case domain.DecisionNoWin:
				st.Matched++
				st.NoWin++
			default:
				st.Skipped++
			}
		}
		for _, r := range res.Rewards {
			rep.Summary.Rewards++
			rep.Summary.TotalCashback += r.Value.Cashback
			rep.Summary.TotalPoints += r.Value.Points
			rep.Summary.TotalCost += r.Value.Cost
			st := stats[r.CampaignID]
			st.Cashback += r.Value.Cashback
			st.Points += r.Value.Points
			st.Cost += r.Value.Cost
		}
		if len(rep.Rows) < maxReturn {
			rep.Rows = append(rep.Rows, DryRunRow{Index: i + 1, TransactionID: txn.TransactionID, UserID: txn.UserID, Amount: txn.Amount,
				TxnType: txn.TxnType, Timestamp: txn.Timestamp, TotalCashback: res.TotalCashback, TotalPoints: res.TotalPoints,
				Rewards: res.Rewards, Decisions: res.Decisions})
		} else {
			rep.Truncated = true
		}
	}
	rep.Summary.UniqueUsers = len(users)
	rep.Summary.DurationMs = time.Since(start).Milliseconds()
	for _, id := range order {
		rep.Campaigns = append(rep.Campaigns, *stats[id])
	}
	return rep, nil
}

func (s *DryRunService) collect(ctx context.Context, req DryRunRequest) ([]*engine.CompiledCampaign, error) {
	seen := map[int64]bool{}
	var out []*engine.CompiledCampaign
	add := func(c *domain.Campaign) error {
		if seen[c.ID] {
			return nil
		}
		cc, err := engine.Compile(c)
		if err != nil {
			return fmt.Errorf("campaign %s: %w", c.Code, err)
		}
		seen[c.ID] = true
		out = append(out, cc)
		return nil
	}
	if req.Draft != nil {
		d := *req.Draft
		normalize(&d)
		if d.ID == 0 {
			d.ID = -1
		}
		if d.Code == "" {
			d.Code = "DRAFT"
		}
		if d.Name == "" {
			d.Name = "Unsaved draft"
		}
		if d.Status == "" {
			d.Status = domain.StatusDraft
		}
		if err := s.Validator.Validate(&d); err != nil {
			return nil, err
		}
		if err := add(&d); err != nil {
			return nil, err
		}
	}
	for _, id := range req.CampaignIDs {
		c, err := s.Campaigns.GetCampaign(ctx, id)
		if err != nil {
			return nil, err
		}
		if err := add(c); err != nil {
			return nil, err
		}
	}
	if req.IncludeActive {
		list, err := s.Campaigns.ListCampaigns(ctx, store.CampaignFilter{Statuses: []domain.CampaignStatus{domain.StatusActive}})
		if err != nil {
			return nil, err
		}
		for _, c := range list {
			if err := add(c); err != nil {
				return nil, err
			}
		}
	}
	if len(out) == 0 {
		return nil, &domain.ValidationError{Errors: []domain.FieldError{{Field: "campaignIds", Message: ErrNoCampaigns.Error()}}}
	}
	engine.SortByPriority(out)
	return out, nil
}

// Known CSV columns; any other column becomes a transaction attribute.
var knownColumns = map[string]string{
	"transactionid": "transactionId", "txnid": "transactionId", "userid": "userId", "amount": "amount",
	"currency": "currency", "txntype": "txnType", "type": "txnType", "channel": "channel",
	"paymentmethod": "paymentMethod", "merchantid": "merchantId", "mcc": "mcc", "timestamp": "timestamp", "time": "timestamp",
}

// ParseTransactionsCSV reads transactions from CSV. Required columns: userId,
// amount (rupees). Bad rows are reported in RowError and skipped.
func ParseTransactionsCSV(r io.Reader, loc *time.Location, maxRows int) ([]domain.Transaction, []RowError, error) {
	if loc == nil {
		loc = time.UTC
	}
	cr := csv.NewReader(r)
	cr.TrimLeadingSpace = true
	cr.FieldsPerRecord = -1
	header, err := cr.Read()
	if err == io.EOF {
		return nil, nil, errors.New("the file is empty")
	}
	if err != nil {
		return nil, nil, fmt.Errorf("cannot read CSV header: %w", err)
	}
	cols := make([]string, len(header))
	have := map[string]bool{}
	for i, h := range header {
		h = strings.TrimSpace(strings.TrimPrefix(h, "\ufeff"))
		if k, ok := knownColumns[strings.ToLower(strings.ReplaceAll(h, "_", ""))]; ok {
			cols[i] = k
			have[k] = true
		} else {
			cols[i] = "attr:" + h
		}
	}
	if !have["userId"] || !have["amount"] {
		return nil, nil, errors.New("CSV must have the columns userId and amount (transactionId, txnType, channel, paymentMethod, merchantId, mcc, timestamp are optional; other columns become attributes)")
	}
	if maxRows <= 0 {
		maxRows = 50000
	}
	var out []domain.Transaction
	var rowErrs []RowError
	line := 1
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		line++
		if err != nil {
			rowErrs = append(rowErrs, RowError{Row: line, Message: err.Error()})
			continue
		}
		if len(out) >= maxRows {
			return nil, nil, fmt.Errorf("the file has more than %d rows", maxRows)
		}
		if isBlank(rec) {
			continue
		}
		txn := domain.Transaction{Attributes: map[string]any{}}
		var problems []string
		for i, v := range rec {
			if i >= len(cols) {
				break
			}
			v = strings.TrimSpace(v)
			switch cols[i] {
			case "transactionId":
				txn.TransactionID = v
			case "userId":
				txn.UserID = v
			case "amount":
				m, err := domain.ParseMoney(strings.ReplaceAll(v, ",", ""))
				if err != nil {
					problems = append(problems, "amount: "+err.Error())
				}
				txn.Amount = m
			case "currency":
				txn.Currency = strings.ToUpper(v)
			case "txnType":
				txn.TxnType = strings.ToUpper(v)
			case "channel":
				txn.Channel = strings.ToUpper(v)
			case "paymentMethod":
				txn.PaymentMethod = strings.ToUpper(v)
			case "merchantId":
				txn.MerchantID = v
			case "mcc":
				txn.MCC = v
			case "timestamp":
				if v == "" {
					continue
				}
				ts, err := parseTime(v, loc)
				if err != nil {
					problems = append(problems, "timestamp: "+err.Error())
				}
				txn.Timestamp = ts
			default:
				if v != "" {
					txn.Attributes[strings.TrimPrefix(cols[i], "attr:")] = attrValue(v)
				}
			}
		}
		if txn.TransactionID == "" {
			txn.TransactionID = fmt.Sprintf("ROW-%d", line)
		}
		if errs := txn.Validate(); len(errs) > 0 {
			for _, e := range errs {
				problems = append(problems, e.Field+" "+e.Message)
			}
		}
		if len(problems) > 0 {
			rowErrs = append(rowErrs, RowError{Row: line, Message: strings.Join(problems, "; ")})
			continue
		}
		out = append(out, txn)
	}
	return out, rowErrs, nil
}

func isBlank(rec []string) bool {
	for _, v := range rec {
		if strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}

func attrValue(v string) any {
	switch strings.ToLower(v) {
	case "true":
		return true
	case "false":
		return false
	}
	if f, err := strconv.ParseFloat(v, 64); err == nil {
		return f
	}
	return v
}

var timeLayouts = []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02", "02-01-2006 15:04", "02/01/2006 15:04", "02/01/2006"}

func parseTime(v string, loc *time.Location) (time.Time, error) {
	for _, l := range timeLayouts {
		if t, err := time.ParseInLocation(l, v, loc); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unrecognised date %q (use 2026-12-16 14:30:00 or RFC3339)", v)
}
