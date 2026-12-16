package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"rewardengine/internal/budget"
	"rewardengine/internal/cache"
	"rewardengine/internal/counter"
	"rewardengine/internal/domain"
	"rewardengine/internal/engine"
	"rewardengine/internal/local"
	"rewardengine/internal/reward"
	"rewardengine/internal/schedule"
	"rewardengine/internal/store"
	"rewardengine/internal/store/sqlstore"
)

var ctx = context.Background()

var ist, _ = time.LoadLocation("Asia/Kolkata")

type fixture struct {
	db       *sqlstore.Store
	camps    *CampaignService
	evals    *EvaluationService
	budgets  *budget.MemoryStore
	cache    *cache.Cache
	versions *local.Versioner
	now      time.Time
}

func newFixture(t *testing.T, approval bool) *fixture {
	t.Helper()
	db, err := sqlstore.Open(sqlstore.Config{Driver: "sqlite", DSN: filepath.Join(t.TempDir(), "svc.db") + "?_pragma=busy_timeout(5000)"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	reg := reward.NewRegistry()
	f := &fixture{db: db, budgets: budget.NewMemoryStore(), versions: &local.Versioner{}, now: time.Date(2026, 12, 16, 6, 0, 0, 0, time.UTC)}
	f.cache = cache.New(db, f.versions, time.Second, nil)
	f.camps = &CampaignService{Repo: db, Validator: Validator{Rewards: reg}, Approval: ApprovalPolicy{Required: approval},
		Notifier: f.versions, Reloader: f.cache, Now: func() time.Time { return f.now }}
	eng := &engine.Engine{Rewards: reg, Budgets: f.budgets, Counters: counter.NewMemoryStore(), Random: reward.CryptoRandom{},
		Schedule: schedule.Calculator{Loc: ist}, Loc: ist, Now: func() time.Time { return f.now }}
	f.evals = &EvaluationService{Engine: eng, Campaigns: f.cache, Evals: db, Rewards: db, Budgets: f.budgets, Lock: local.NewLocker(time.Minute)}
	return f
}

func upiCampaign(code string) *domain.Campaign {
	return &domain.Campaign{Code: code, Name: "UPI cashback " + code, Priority: 10,
		Conditions: &domain.Condition{Type: "group", Logic: "AND", Children: []domain.Condition{
			{Type: "rule", Field: "txnType", Operator: "eq", Value: "UPI"},
			{Type: "rule", Field: "amount", Operator: "gte", Value: 100.0}}},
		Reward: domain.RewardConfig{Type: domain.RewardCashbackPercent, Percent: 5, MaxAmount: domain.Rupees(50)},
		Budget: domain.BudgetConfig{TotalBudget: domain.Rupees(1000), UserDailyBudget: domain.Rupees(60)}}
}

func (f *fixture) activate(t *testing.T, c *domain.Campaign) *domain.Campaign {
	t.Helper()
	saved, err := f.camps.Create(ctx, "maker", c)
	if err != nil {
		t.Fatal(err)
	}
	saved, err = f.camps.Transition(ctx, "maker", saved.ID, ActionSubmit, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Status == domain.StatusPendingApproval {
		if saved, err = f.camps.Transition(ctx, "checker", saved.ID, ActionApprove, "", 0); err != nil {
			t.Fatal(err)
		}
	}
	return saved
}

func txn(id, user string, rupees int64, typ string) *domain.Transaction {
	return &domain.Transaction{TransactionID: id, UserID: user, Amount: domain.Rupees(rupees), TxnType: typ}
}

// ---------- CampaignService ----------

func TestCreate_SavesDraftAndAudits(t *testing.T) {
	f := newFixture(t, true)
	c, err := f.camps.Create(ctx, "maker", upiCampaign(" upi-5 "))
	if err != nil {
		t.Fatal(err)
	}
	if c.Status != domain.StatusDraft || c.Version != 1 || c.Code != "UPI-5" || c.Schedule.Mode != domain.ReleaseInstant {
		t.Fatalf("unexpected %+v", c)
	}
	audit, _ := f.camps.Audit(ctx, c.ID)
	if len(audit) != 1 || audit[0].Action != "CREATED" {
		t.Fatalf("audit %+v", audit)
	}
}

func TestCreate_RejectsInvalidCampaign(t *testing.T) {
	f := newFixture(t, true)
	c := upiCampaign("x") // code too short
	c.Name = ""
	c.Reward.Percent = 0
	c.Conditions.Children[0].Operator = "nope"
	_, err := f.camps.Create(ctx, "maker", c)
	var ve *domain.ValidationError
	if !errors.As(err, &ve) || len(ve.Errors) < 3 {
		t.Fatalf("want 3+ field errors, got %v", err)
	}
}

func TestCreate_DuplicateCodeConflicts(t *testing.T) {
	f := newFixture(t, true)
	if _, err := f.camps.Create(ctx, "maker", upiCampaign("DUP1")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.camps.Create(ctx, "maker", upiCampaign("dup1")); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("want conflict, got %v", err)
	}
}

func TestMakerChecker(t *testing.T) {
	f := newFixture(t, true)
	c, _ := f.camps.Create(ctx, "maker", upiCampaign("MC1"))
	c, err := f.camps.Transition(ctx, "maker", c.ID, ActionSubmit, "", 0)
	if err != nil || c.Status != domain.StatusPendingApproval {
		t.Fatalf("submit: %v %v", c, err)
	}
	if _, err := f.camps.Transition(ctx, "MAKER", c.ID, ActionApprove, "", 0); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("self approval must be forbidden, got %v", err)
	}
	c, err = f.camps.Transition(ctx, "checker", c.ID, ActionApprove, "looks good", 0)
	if err != nil || c.Status != domain.StatusActive || c.ApprovedBy != "checker" {
		t.Fatalf("approve: %+v %v", c, err)
	}
	if len(f.cache.Active()) != 1 {
		t.Fatal("approved campaign should be live in the cache right away")
	}
}

func TestApprovalOff_SubmitActivates(t *testing.T) {
	f := newFixture(t, false)
	c, _ := f.camps.Create(ctx, "maker", upiCampaign("NOAPP"))
	c, err := f.camps.Transition(ctx, "maker", c.ID, ActionSubmit, "", 0)
	if err != nil || c.Status != domain.StatusActive {
		t.Fatalf("%v %v", c, err)
	}
}

func TestTransitions_ValidAndInvalid(t *testing.T) {
	f := newFixture(t, true)
	c := f.activate(t, upiCampaign("LIFE1"))
	steps := []struct {
		action string
		want   domain.CampaignStatus
		ok     bool
	}{
		{ActionApprove, "", false}, // already active
		{ActionResume, "", false},  // not paused
		{ActionPause, domain.StatusPaused, true},
		{ActionPause, "", false},
		{ActionResume, domain.StatusActive, true},
		{ActionArchive, "", false}, // active cannot be archived
		{ActionEnd, domain.StatusEnded, true},
		{ActionSubmit, "", false},
		{ActionArchive, domain.StatusArchived, true},
		{"explode", "", false},
	}
	for _, s := range steps {
		got, err := f.camps.Transition(ctx, "ops", c.ID, s.action, "", 0)
		if s.ok {
			if err != nil || got.Status != s.want {
				t.Fatalf("%s: %v %v", s.action, got, err)
			}
		} else if !errors.Is(err, domain.ErrInvalidState) {
			t.Fatalf("%s should fail with invalid state, got %v", s.action, err)
		}
	}
}

func TestReject_ReturnsToDraft(t *testing.T) {
	f := newFixture(t, true)
	c, _ := f.camps.Create(ctx, "maker", upiCampaign("REJ1"))
	f.camps.Transition(ctx, "maker", c.ID, ActionSubmit, "", 0)
	c, err := f.camps.Transition(ctx, "checker", c.ID, ActionReject, "budget too high", 0)
	if err != nil || c.Status != domain.StatusDraft {
		t.Fatalf("%v %v", c, err)
	}
}

func TestUpdate_LiveEditNeedsApprovalAgain(t *testing.T) {
	f := newFixture(t, true)
	c := f.activate(t, upiCampaign("EDIT1"))
	in := *c
	in.Reward.Percent = 10
	upd, err := f.camps.Update(ctx, "maker", c.ID, &in, c.Version)
	if err != nil {
		t.Fatal(err)
	}
	if upd.Status != domain.StatusPendingApproval || upd.ApprovedBy != "" || upd.Version != c.Version+1 {
		t.Fatalf("unexpected %+v", upd)
	}
	if len(f.cache.Active()) != 0 {
		t.Fatal("edited live campaign must leave the live set until approved")
	}
}

func TestUpdate_StaleVersionConflicts(t *testing.T) {
	f := newFixture(t, true)
	c, _ := f.camps.Create(ctx, "maker", upiCampaign("VER1"))
	in := *c
	in.Name = "first edit"
	if _, err := f.camps.Update(ctx, "maker", c.ID, &in, 1); err != nil {
		t.Fatal(err)
	}
	in.Name = "stale edit"
	if _, err := f.camps.Update(ctx, "other", c.ID, &in, 1); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("want conflict, got %v", err)
	}
}

func TestUpdate_EndedAndMissing(t *testing.T) {
	f := newFixture(t, false)
	c := f.activate(t, upiCampaign("END1"))
	f.camps.Transition(ctx, "ops", c.ID, ActionEnd, "", 0)
	if _, err := f.camps.Update(ctx, "maker", c.ID, upiCampaign("END1"), 0); !errors.Is(err, domain.ErrInvalidState) {
		t.Fatalf("ended campaign edit: %v", err)
	}
	if _, err := f.camps.Update(ctx, "maker", 9999, upiCampaign("NONE"), 1); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}

func TestActivate_RejectsPastEndDate(t *testing.T) {
	f := newFixture(t, false)
	c := upiCampaign("PAST1")
	start := f.now.Add(-72 * time.Hour)
	end := f.now.Add(-time.Hour)
	c.StartAt, c.EndAt = &start, &end
	saved, err := f.camps.Create(ctx, "maker", c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.camps.Transition(ctx, "maker", saved.ID, ActionSubmit, "", 0); !errors.Is(err, domain.ErrInvalidState) {
		t.Fatalf("want invalid state, got %v", err)
	}
}

func TestClone(t *testing.T) {
	f := newFixture(t, false)
	c := f.activate(t, upiCampaign("SRC1"))
	cp, err := f.camps.Clone(ctx, "maker", c.ID, "src1-copy", "")
	if err != nil || cp.Status != domain.StatusDraft || cp.Code != "SRC1-COPY" || !strings.HasSuffix(cp.Name, "(copy)") {
		t.Fatalf("%+v %v", cp, err)
	}
	if _, err := f.camps.Clone(ctx, "maker", c.ID, "SRC1-COPY", ""); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("second clone with same code: %v", err)
	}
}

// ---------- EvaluationService ----------

func TestEvaluate_RewardsAndPersists(t *testing.T) {
	f := newFixture(t, false)
	f.activate(t, upiCampaign("UPI5"))
	res, err := f.evals.Evaluate(ctx, txn("T1", "U1", 400, "UPI"))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rewards) != 1 || res.TotalCashback != domain.Rupees(20) || res.Rewards[0].ID == 0 {
		t.Fatalf("unexpected %+v", res)
	}
	stored, err := f.db.RewardsByTransaction(ctx, "T1")
	if err != nil || len(stored) != 1 || stored[0].Value.Cashback != domain.Rupees(20) {
		t.Fatalf("stored %+v %v", stored, err)
	}
}

func TestEvaluate_NoMatchStillRecorded(t *testing.T) {
	f := newFixture(t, false)
	f.activate(t, upiCampaign("UPI5"))
	res, err := f.evals.Evaluate(ctx, txn("T2", "U1", 50, "UPI"))
	if err != nil || len(res.Rewards) != 0 || res.Decisions[0].Outcome != domain.DecisionNotEligible {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := f.db.FindEvaluation(ctx, "T2"); err != nil {
		t.Fatal("evaluation without a reward should still be recorded", err)
	}
}

func TestEvaluate_IdempotentReplay(t *testing.T) {
	f := newFixture(t, false)
	f.activate(t, upiCampaign("UPI5"))
	first, _ := f.evals.Evaluate(ctx, txn("T3", "U1", 400, "UPI"))
	again, err := f.evals.Evaluate(ctx, txn("T3", "U1", 400, "UPI"))
	if err != nil || !again.Duplicate || again.TotalCashback != first.TotalCashback {
		t.Fatalf("replay %+v %v", again, err)
	}
	usage, _ := f.budgets.Usage(ctx, []string{budget.TotalKey(first.Rewards[0].CampaignID)})
	if usage[budget.TotalKey(first.Rewards[0].CampaignID)] != int64(domain.Rupees(20)) {
		t.Fatalf("replay must not spend budget twice: %v", usage)
	}
}

func TestEvaluate_ConcurrentSameIDRewardsOnce(t *testing.T) {
	f := newFixture(t, false)
	f.activate(t, upiCampaign("UPI5"))
	var wg sync.WaitGroup
	var mu sync.Mutex
	fresh, total := 0, 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := f.evals.Evaluate(ctx, txn("SAME", "U1", 400, "UPI"))
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				total++
				if !res.Duplicate {
					fresh++
				}
			} else if !errors.Is(err, domain.ErrDuplicateInProg) {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if fresh != 1 {
		t.Fatalf("exactly one fresh evaluation expected, got %d of %d", fresh, total)
	}
}

func TestEvaluate_InvalidAndFuture(t *testing.T) {
	f := newFixture(t, false)
	var ve *domain.ValidationError
	if _, err := f.evals.Evaluate(ctx, &domain.Transaction{TransactionID: "", UserID: "", Amount: -1}); !errors.As(err, &ve) {
		t.Fatalf("invalid txn: %v", err)
	}
	future := txn("TF", "U1", 400, "UPI")
	future.Timestamp = f.now.Add(time.Hour)
	if _, err := f.evals.Evaluate(ctx, future); !errors.As(err, &ve) {
		t.Fatalf("future txn: %v", err)
	}
}

func TestEvaluate_UserDailyBudgetCapsRewards(t *testing.T) {
	f := newFixture(t, false)
	f.activate(t, upiCampaign("UPI5")) // ₹50 cap per txn, ₹60 per user per day
	r1, _ := f.evals.Evaluate(ctx, txn("B1", "U7", 2000, "UPI"))
	r2, _ := f.evals.Evaluate(ctx, txn("B2", "U7", 2000, "UPI"))
	if r1.TotalCashback != domain.Rupees(50) || len(r2.Rewards) != 0 || r2.Decisions[0].Outcome != domain.DecisionBudgetExhausted {
		t.Fatalf("r1=%v r2=%+v", r1.TotalCashback, r2.Decisions)
	}
}

type failingRepo struct{ *sqlstore.Store }

func (failingRepo) SaveEvaluation(context.Context, *domain.Transaction, *domain.EvaluationResult, time.Duration, string) error {
	return errors.New("db down")
}

func TestEvaluate_SaveFailureReleasesBudget(t *testing.T) {
	f := newFixture(t, false)
	c := f.activate(t, upiCampaign("UPI5"))
	f.evals.Evals = failingRepo{f.db}
	if _, err := f.evals.Evaluate(ctx, txn("SF1", "U1", 400, "UPI")); err == nil {
		t.Fatal("expected error")
	}
	usage, _ := f.budgets.Usage(ctx, []string{budget.TotalKey(c.ID)})
	if usage[budget.TotalKey(c.ID)] != 0 {
		t.Fatalf("budget should be released after a failed save: %v", usage)
	}
}

func TestReverse_ReleasesBudget(t *testing.T) {
	f := newFixture(t, false)
	c := f.activate(t, upiCampaign("UPI5"))
	f.evals.Evaluate(ctx, txn("R1", "U1", 400, "UPI"))
	out, err := f.evals.Reverse(ctx, "R1", "refund")
	if err != nil || out.Reversed != 1 || out.Released != domain.Rupees(20) {
		t.Fatalf("%+v %v", out, err)
	}
	usage, _ := f.budgets.Usage(ctx, []string{budget.TotalKey(c.ID)})
	if usage[budget.TotalKey(c.ID)] != 0 {
		t.Fatalf("budget not released: %v", usage)
	}
	again, err := f.evals.Reverse(ctx, "R1", "refund")
	if err != nil || again.Reversed != 0 {
		t.Fatalf("second reversal should change nothing: %+v %v", again, err)
	}
	if _, err := f.evals.Reverse(ctx, "NOPE", "x"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown txn: %v", err)
	}
}

func TestLifecycleJob(t *testing.T) {
	f := newFixture(t, false)
	c := upiCampaign("LOCK1")
	c.Schedule = domain.ScheduleConfig{Mode: domain.ReleaseDelayed, DelayDays: 7}
	c.Expiry = domain.ExpiryConfig{Mode: domain.ExpiryDaysAfter, Days: 10}
	f.activate(t, c)
	res, _ := f.evals.Evaluate(ctx, txn("L1", "U1", 400, "UPI"))
	if res.Rewards[0].Status != domain.RewardPending {
		t.Fatalf("want pending, got %s", res.Rewards[0].Status)
	}
	job := &LifecycleJob{Rewards: f.db, Now: func() time.Time { return f.now.Add(8 * 24 * time.Hour) }}
	rel, exp, err := job.Tick(ctx)
	if err != nil || rel != 1 || exp != 0 {
		t.Fatalf("day 8: %d %d %v", rel, exp, err)
	}
	job.Now = func() time.Time { return f.now.Add(20 * 24 * time.Hour) }
	rel, exp, _ = job.Tick(ctx)
	if rel != 0 || exp != 1 {
		t.Fatalf("day 20: %d %d", rel, exp)
	}
}

// ---------- DryRunService ----------

func newDryRun(f *fixture) *DryRunService {
	reg := reward.NewRegistry()
	return &DryRunService{Campaigns: f.db, Rewards: reg, Validator: Validator{Rewards: reg}, Loc: ist}
}

func TestDryRun_DraftCampaignNothingPersisted(t *testing.T) {
	f := newFixture(t, false)
	d := newDryRun(f)
	draft := upiCampaign("")
	draft.Nth = domain.NthConfig{Mode: domain.NthEvery, N: 2}
	var txns []domain.Transaction
	for i := 0; i < 6; i++ {
		txns = append(txns, domain.Transaction{UserID: "U1", Amount: domain.Rupees(200), TxnType: "UPI", Timestamp: f.now})
	}
	rep, err := d.Run(ctx, DryRunRequest{Draft: draft, Transactions: txns})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Summary.Transactions != 6 || rep.Summary.Rewards != 3 || rep.Campaigns[0].NthSkipped != 3 || rep.Summary.TotalCashback != domain.Rupees(30) {
		t.Fatalf("summary %+v camp %+v", rep.Summary, rep.Campaigns)
	}
	if n, _ := f.db.CountEvaluations(ctx, ""); n != 0 {
		t.Fatal("dry run must not write evaluations")
	}
}

func TestDryRun_DraftsAndSavedCampaignsTogether(t *testing.T) {
	f := newFixture(t, false)
	saved := f.activate(t, upiCampaign("LIVE1"))
	d := newDryRun(f)
	rep, err := d.Run(ctx, DryRunRequest{IncludeActive: true, CampaignIDs: []int64{saved.ID},
		Transactions: []domain.Transaction{{UserID: "U1", Amount: domain.Rupees(400), TxnType: "UPI"}, {UserID: "U2", Amount: domain.Rupees(400), TxnType: "CARD"}}})
	if err != nil || len(rep.Campaigns) != 1 || rep.Campaigns[0].Rewarded != 1 || rep.Campaigns[0].NotEligible != 1 || rep.Summary.UniqueUsers != 2 {
		t.Fatalf("%+v %v", rep, err)
	}
}

func TestDryRun_Negative(t *testing.T) {
	f := newFixture(t, false)
	d := newDryRun(f)
	var ve *domain.ValidationError
	if _, err := d.Run(ctx, DryRunRequest{Draft: upiCampaign("")}); !errors.As(err, &ve) {
		t.Fatalf("no transactions: %v", err)
	}
	one := []domain.Transaction{{UserID: "U1", Amount: domain.Rupees(1)}}
	if _, err := d.Run(ctx, DryRunRequest{Transactions: one}); !errors.As(err, &ve) {
		t.Fatalf("no campaigns: %v", err)
	}
	bad := upiCampaign("")
	bad.Reward.Percent = 0
	if _, err := d.Run(ctx, DryRunRequest{Draft: bad, Transactions: one}); !errors.As(err, &ve) {
		t.Fatalf("invalid draft: %v", err)
	}
	if _, err := d.Run(ctx, DryRunRequest{CampaignIDs: []int64{404}, Transactions: one}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing campaign: %v", err)
	}
	d.MaxRows = 1
	if _, err := d.Run(ctx, DryRunRequest{Draft: upiCampaign(""), Transactions: append(one, one...)}); !errors.As(err, &ve) {
		t.Fatalf("too many rows: %v", err)
	}
}

func TestDryRun_BadRowsReportedAndTruncation(t *testing.T) {
	f := newFixture(t, false)
	d := newDryRun(f)
	d.MaxReturn = 1
	txns := []domain.Transaction{{UserID: "U1", Amount: domain.Rupees(400), TxnType: "UPI"}, {UserID: "", Amount: domain.Rupees(400)}, {UserID: "U2", Amount: domain.Rupees(400), TxnType: "UPI"}}
	rep, err := d.Run(ctx, DryRunRequest{Draft: upiCampaign(""), Transactions: txns})
	if err != nil || rep.Summary.RowsSkipped != 1 || len(rep.Errors) != 1 || rep.Errors[0].Row != 2 || len(rep.Rows) != 1 || !rep.Truncated {
		t.Fatalf("%+v %v", rep, err)
	}
}

// ---------- CSV ----------

func TestParseCSV_Valid(t *testing.T) {
	in := "\ufefftransaction_id,User_Id,amount,txnType,channel,timestamp,city,isNewUser\n" +
		"A1,U1,\"1,250.50\",upi,app,2026-12-16 10:30:00,Pune,true\n" +
		",U2,99,CARD,,2026-12-16,,\n" +
		",,,,,,,\n"
	txns, errs, err := ParseTransactionsCSV(strings.NewReader(in), ist, 0)
	if err != nil || len(errs) != 0 || len(txns) != 2 {
		t.Fatalf("%v %v %v", txns, errs, err)
	}
	a := txns[0]
	if a.TransactionID != "A1" || a.Amount != 125050 || a.TxnType != "UPI" || a.Channel != "APP" || a.Attributes["city"] != "Pune" || a.Attributes["isNewUser"] != true {
		t.Fatalf("row 1 %+v", a)
	}
	if a.Timestamp.UTC().Hour() != 5 || a.Timestamp.UTC().Minute() != 0 {
		t.Fatalf("timestamp should be read as IST: %v", a.Timestamp.UTC())
	}
	if txns[1].TransactionID != "ROW-3" {
		t.Fatalf("auto id %q", txns[1].TransactionID)
	}
}

func TestParseCSV_Negative(t *testing.T) {
	if _, _, err := ParseTransactionsCSV(strings.NewReader(""), ist, 0); err == nil {
		t.Fatal("empty file")
	}
	if _, _, err := ParseTransactionsCSV(strings.NewReader("user,value\nU1,10\n"), ist, 0); err == nil {
		t.Fatal("missing required columns")
	}
	in := "userId,amount,timestamp\nU1,abc,\nU2,10.555,\nU3,10,yesterday\n,10,\nU5,10,\n"
	txns, errs, err := ParseTransactionsCSV(strings.NewReader(in), ist, 0)
	if err != nil || len(txns) != 1 || len(errs) != 4 || errs[0].Row != 2 {
		t.Fatalf("%v %+v %v", txns, errs, err)
	}
	big := "userId,amount\nU1,1\nU2,2\nU3,3\n"
	if _, _, err := ParseTransactionsCSV(strings.NewReader(big), ist, 2); err == nil {
		t.Fatal("row limit")
	}
}

var _ store.CampaignFilter

// ---------- Seed and dashboard ----------

func TestSeedDemo_OnceAndAllValid(t *testing.T) {
	f := newFixture(t, true)
	n, err := SeedDemo(ctx, f.camps, f.now, ist)
	if err != nil || n != 7 {
		t.Fatalf("%d %v", n, err)
	}
	if n, _ := SeedDemo(ctx, f.camps, f.now, ist); n != 0 {
		t.Fatal("seed must not run twice")
	}
	if len(f.cache.Active()) != 6 {
		t.Fatalf("want 6 live campaigns, got %d", len(f.cache.Active()))
	}
}

func TestDemoCampaigns_OnSampleData(t *testing.T) {
	f := newFixture(t, false)
	SeedDemo(ctx, f.camps, f.now, ist)
	d := newDryRun(f)
	raw, _ := os.ReadFile("../sampledata/data/mixed-500.csv")
	txns, errs, err := ParseTransactionsCSV(strings.NewReader(string(raw)), ist, 0)
	if err != nil || len(errs) != 0 || len(txns) != 500 {
		t.Fatalf("%d %v %v", len(txns), errs, err)
	}
	rep, err := d.Run(ctx, DryRunRequest{IncludeActive: true, Transactions: txns})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range rep.Campaigns {
		if c.Rewarded == 0 && c.Code != "WEEKEND-DINING" && c.Code != "BILLPAY-EVERY-5TH" {
			t.Errorf("%s gave no rewards on the sample data: %+v", c.Code, c)
		}
	}
	if rep.Summary.Rewards < 100 {
		t.Fatalf("too few rewards: %+v", rep.Summary)
	}
	raw, _ = os.ReadFile("../sampledata/data/nth-bill-pay-12.csv")
	txns, _, _ = ParseTransactionsCSV(strings.NewReader(string(raw)), ist, 0)
	rep, _ = d.Run(ctx, DryRunRequest{IncludeActive: true, Transactions: txns})
	if rep.Summary.Rewards != 2 || rep.Rows[4].TotalCashback != domain.Rupees(25) || rep.Rows[9].TotalCashback != domain.Rupees(25) {
		t.Fatalf("every 5th of 12 bill payments should reward the 5th and 10th: %+v", rep.Summary)
	}
}

func TestDashboard(t *testing.T) {
	f := newFixture(t, true)
	SeedDemo(ctx, f.camps, f.now, ist)
	for i := 0; i < 5; i++ {
		f.evals.Evaluate(ctx, txn(fmt.Sprintf("D%d", i), "U1", 400, "UPI"))
	}
	ds := &DashboardService{Repo: f.db, Budgets: f.budgets, Loc: ist, Now: func() time.Time { return f.now }}
	dash, err := ds.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(dash.Series) != 14 || dash.Today.Evaluations != 5 || dash.Today.Rewards != 5 || dash.ActiveCampaigns != 6 || dash.PendingApproval != 0 {
		t.Fatalf("%+v", dash.Today)
	}
	var upi *CampaignCard
	for i := range dash.Campaigns {
		if dash.Campaigns[i].Code == "UPI-CASHBACK-5" {
			upi = &dash.Campaigns[i]
		}
	}
	// 5 x ₹20 = ₹100 but the user's daily cap is ₹100, so all five fit.
	if upi == nil || upi.Cost != domain.Rupees(100) || len(upi.Meters) != 2 || upi.Meters[1].Used != domain.Rupees(100) {
		t.Fatalf("%+v", upi)
	}
	if len(dash.Recent) != 5 || len(dash.ByType) == 0 {
		t.Fatalf("recent %d types %v", len(dash.Recent), dash.ByType)
	}
}

func TestDashboard_EmptyDatabase(t *testing.T) {
	f := newFixture(t, true)
	ds := &DashboardService{Repo: f.db, Loc: ist, Now: func() time.Time { return f.now }}
	dash, err := ds.Get(ctx)
	if err != nil || dash.Today.Evaluations != 0 || dash.HitRate != 0 || len(dash.Campaigns) != 0 || dash.Recent == nil {
		t.Fatalf("%+v %v", dash, err)
	}
}
