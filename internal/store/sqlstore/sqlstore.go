// Package sqlstore persists campaigns, evaluations and rewards with GORM.
// One code path serves MySQL, Microsoft SQL Server and SQLite; the driver is
// chosen by configuration and each database gets its own migration scripts.
package sqlstore

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/mysql"
	"gorm.io/driver/sqlserver"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"rewardengine/internal/domain"
	"rewardengine/internal/store"
)

// Shared types live in package store; aliases keep this package readable.
type (
	CampaignFilter = store.CampaignFilter
	AuditEntry     = store.AuditEntry
	RewardFilter   = store.RewardFilter
	DayStat        = store.DayStat
	CampaignStat   = store.CampaignStat
	GroupStat      = store.GroupStat
)

//go:embed migrations
var migrationsFS embed.FS

// Config selects and tunes the database.
type Config struct {
	Driver          string        `yaml:"driver"` // mysql | sqlserver | sqlite
	DSN             string        `yaml:"dsn"`
	MaxOpenConns    int           `yaml:"maxOpenConns"`
	MaxIdleConns    int           `yaml:"maxIdleConns"`
	ConnMaxLifetime time.Duration `yaml:"connMaxLifetime"`
	LogSQL          bool          `yaml:"logSql"`
}

// Store implements the repository interfaces used by the services.
type Store struct {
	db     *gorm.DB
	driver string
}

// Open connects, configures the pool and returns a Store.
func Open(cfg Config) (*Store, error) {
	var dial gorm.Dialector
	switch cfg.Driver {
	case "mysql":
		dial = mysql.Open(cfg.DSN)
	case "sqlserver", "mssql":
		cfg.Driver = "sqlserver"
		dial = sqlserver.Open(cfg.DSN)
	case "sqlite":
		dial = sqlite.Open(cfg.DSN)
	default:
		return nil, fmt.Errorf("unsupported database driver %q (use mysql, sqlserver or sqlite)", cfg.Driver)
	}
	lvl := logger.Silent
	if cfg.LogSQL {
		lvl = logger.Info
	}
	db, err := gorm.Open(dial, &gorm.Config{
		Logger:                 logger.Default.LogMode(lvl),
		SkipDefaultTransaction: true,
		PrepareStmt:            cfg.Driver != "sqlite",
		TranslateError:         true,
		NowFunc:                func() time.Time { return time.Now().UTC() },
	})
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", cfg.Driver, err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	if cfg.Driver == "sqlite" {
		sqlDB.SetMaxOpenConns(1) // SQLite allows one writer
	} else {
		if cfg.MaxOpenConns > 0 {
			sqlDB.SetMaxOpenConns(cfg.MaxOpenConns)
		}
		if cfg.MaxIdleConns > 0 {
			sqlDB.SetMaxIdleConns(cfg.MaxIdleConns)
		}
		if cfg.ConnMaxLifetime > 0 {
			sqlDB.SetConnMaxLifetime(cfg.ConnMaxLifetime)
		}
	}
	return &Store{db: db, driver: cfg.Driver}, nil
}

// Driver returns the active driver name.
func (s *Store) Driver() string { return s.driver }

// Ping checks the connection (readiness probe).
func (s *Store) Ping(ctx context.Context) error {
	sqlDB, err := s.db.DB()
	if err != nil {
		return err
	}
	return sqlDB.PingContext(ctx)
}

// Close closes the pool.
func (s *Store) Close() error {
	sqlDB, err := s.db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

type schemaMigration struct {
	Version   string    `gorm:"column:version;primaryKey;size:50"`
	AppliedAt time.Time `gorm:"column:applied_at"`
}

func (schemaMigration) TableName() string { return "schema_migrations" }

// Migrate applies pending migration scripts for the active driver, in order.
func (s *Store) Migrate(ctx context.Context) ([]string, error) {
	db := s.db.WithContext(ctx)
	if err := db.AutoMigrate(&schemaMigration{}); err != nil {
		return nil, fmt.Errorf("schema_migrations: %w", err)
	}
	dir := "migrations/" + s.driver
	entries, err := fs.ReadDir(migrationsFS, dir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	var applied []string
	for _, name := range names {
		var n int64
		db.Model(&schemaMigration{}).Where("version = ?", name).Count(&n)
		if n > 0 {
			continue
		}
		body, err := migrationsFS.ReadFile(dir + "/" + name)
		if err != nil {
			return applied, err
		}
		err = db.Transaction(func(tx *gorm.DB) error {
			for _, stmt := range splitSQL(string(body)) {
				if err := tx.Exec(stmt).Error; err != nil {
					return fmt.Errorf("%s: %w\n%s", name, err, stmt)
				}
			}
			return tx.Create(&schemaMigration{Version: name, AppliedAt: time.Now().UTC()}).Error
		})
		if err != nil {
			return applied, err
		}
		applied = append(applied, name)
	}
	return applied, nil
}

func splitSQL(body string) []string {
	var out []string
	for _, part := range strings.Split(body, ";") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func isDuplicate(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "duplicate") || strings.Contains(msg, "unique constraint")
}

// ---------------- campaigns ----------------

type campaignRow struct {
	ID          int64      `gorm:"column:id;primaryKey;autoIncrement"`
	Code        string     `gorm:"column:code"`
	Name        string     `gorm:"column:name"`
	Description string     `gorm:"column:description"`
	Status      string     `gorm:"column:status"`
	Priority    int        `gorm:"column:priority"`
	IsExclusive bool       `gorm:"column:is_exclusive"`
	RewardType  string     `gorm:"column:reward_type"`
	StartAt     *time.Time `gorm:"column:start_at"`
	EndAt       *time.Time `gorm:"column:end_at"`
	ConfigJSON  string     `gorm:"column:config_json"`
	Version     int        `gorm:"column:version"`
	CreatedBy   string     `gorm:"column:created_by"`
	UpdatedBy   string     `gorm:"column:updated_by"`
	ApprovedBy  string     `gorm:"column:approved_by"`
	CreatedAt   time.Time  `gorm:"column:created_at"`
	UpdatedAt   time.Time  `gorm:"column:updated_at"`
}

func (campaignRow) TableName() string { return "campaigns" }

// campaignConfig is the JSON part of a campaign row.
type campaignConfig struct {
	Conditions *domain.Condition     `json:"conditions,omitempty"`
	Reward     domain.RewardConfig   `json:"reward"`
	Budget     domain.BudgetConfig   `json:"budget"`
	Nth        domain.NthConfig      `json:"nth"`
	Schedule   domain.ScheduleConfig `json:"schedule"`
	Expiry     domain.ExpiryConfig   `json:"expiry"`
	Tags       []string              `json:"tags,omitempty"`
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func toCampaignRow(c *domain.Campaign) (*campaignRow, error) {
	cfg, err := json.Marshal(campaignConfig{Conditions: c.Conditions, Reward: c.Reward, Budget: c.Budget, Nth: c.Nth, Schedule: c.Schedule, Expiry: c.Expiry, Tags: c.Tags})
	if err != nil {
		return nil, err
	}
	return &campaignRow{ID: c.ID, Code: c.Code, Name: c.Name, Description: c.Description, Status: string(c.Status),
		Priority: c.Priority, IsExclusive: c.Exclusive, RewardType: string(c.Reward.Type), StartAt: utcPtr(c.StartAt), EndAt: utcPtr(c.EndAt),
		ConfigJSON: string(cfg), Version: c.Version, CreatedBy: c.CreatedBy, UpdatedBy: c.UpdatedBy, ApprovedBy: c.ApprovedBy,
		CreatedAt: c.CreatedAt.UTC(), UpdatedAt: c.UpdatedAt.UTC()}, nil
}

func fromCampaignRow(r *campaignRow) (*domain.Campaign, error) {
	var cfg campaignConfig
	if err := json.Unmarshal([]byte(r.ConfigJSON), &cfg); err != nil {
		return nil, fmt.Errorf("campaign %d config: %w", r.ID, err)
	}
	return &domain.Campaign{ID: r.ID, Code: r.Code, Name: r.Name, Description: r.Description, Status: domain.CampaignStatus(r.Status),
		Priority: r.Priority, Exclusive: r.IsExclusive, StartAt: utcPtr(r.StartAt), EndAt: utcPtr(r.EndAt),
		Conditions: cfg.Conditions, Reward: cfg.Reward, Budget: cfg.Budget, Nth: cfg.Nth, Schedule: cfg.Schedule, Expiry: cfg.Expiry, Tags: cfg.Tags,
		Version: r.Version, CreatedBy: r.CreatedBy, UpdatedBy: r.UpdatedBy, ApprovedBy: r.ApprovedBy,
		CreatedAt: r.CreatedAt.UTC(), UpdatedAt: r.UpdatedAt.UTC()}, nil
}

// CreateCampaign inserts a campaign and sets its ID.
func (s *Store) CreateCampaign(ctx context.Context, c *domain.Campaign) error {
	row, err := toCampaignRow(c)
	if err != nil {
		return err
	}
	if err := s.db.WithContext(ctx).Create(row).Error; err != nil {
		if isDuplicate(err) {
			return fmt.Errorf("campaign code %q already exists: %w", c.Code, domain.ErrConflict)
		}
		return err
	}
	c.ID = row.ID
	return nil
}

// UpdateCampaign saves a campaign if its stored version still equals
// expectedVersion (optimistic locking) and bumps the version.
func (s *Store) UpdateCampaign(ctx context.Context, c *domain.Campaign, expectedVersion int) error {
	row, err := toCampaignRow(c)
	if err != nil {
		return err
	}
	row.Version = expectedVersion + 1
	res := s.db.WithContext(ctx).Model(&campaignRow{}).
		Where("id = ? AND version = ?", c.ID, expectedVersion).
		Select("code", "name", "description", "status", "priority", "is_exclusive", "reward_type", "start_at", "end_at",
			"config_json", "version", "updated_by", "approved_by", "updated_at").
		Updates(row)
	if res.Error != nil {
		if isDuplicate(res.Error) {
			return fmt.Errorf("campaign code %q already exists: %w", c.Code, domain.ErrConflict)
		}
		return res.Error
	}
	if res.RowsAffected == 0 {
		if _, err := s.GetCampaign(ctx, c.ID); err != nil {
			return err
		}
		return fmt.Errorf("campaign was changed by someone else, reload and try again: %w", domain.ErrConflict)
	}
	c.Version = row.Version
	return nil
}

// GetCampaign loads one campaign.
func (s *Store) GetCampaign(ctx context.Context, id int64) (*domain.Campaign, error) {
	var row campaignRow
	err := s.db.WithContext(ctx).First(&row, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("campaign %d: %w", id, domain.ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	return fromCampaignRow(&row)
}

// ListCampaigns returns campaigns ordered by priority then ID.
func (s *Store) ListCampaigns(ctx context.Context, f CampaignFilter) ([]*domain.Campaign, error) {
	q := s.db.WithContext(ctx).Model(&campaignRow{})
	if len(f.Statuses) > 0 {
		st := make([]string, len(f.Statuses))
		for i, x := range f.Statuses {
			st[i] = string(x)
		}
		q = q.Where("status IN ?", st)
	}
	if f.Search != "" {
		like := "%" + strings.ToLower(f.Search) + "%"
		q = q.Where("LOWER(name) LIKE ? OR LOWER(code) LIKE ?", like, like)
	}
	var rows []campaignRow
	if err := q.Order("priority DESC").Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*domain.Campaign, 0, len(rows))
	for i := range rows {
		c, err := fromCampaignRow(&rows[i])
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// AddAudit records a change.
func (s *Store) AddAudit(ctx context.Context, e *AuditEntry) error {
	e.CreatedAt = e.CreatedAt.UTC()
	return s.db.WithContext(ctx).Table("campaign_audits").Create(e).Error
}

// ListAudit returns a campaign's history, newest first.
func (s *Store) ListAudit(ctx context.Context, campaignID int64) ([]AuditEntry, error) {
	var out []AuditEntry
	err := s.db.WithContext(ctx).Table("campaign_audits").Where("campaign_id = ?", campaignID).Order("id DESC").Find(&out).Error
	return out, err
}

// ---------------- evaluations & rewards ----------------

type evaluationRow struct {
	ID                 int64     `gorm:"column:id;primaryKey;autoIncrement"`
	TransactionID      string    `gorm:"column:transaction_id"`
	UserID             string    `gorm:"column:user_id"`
	AmountMinor        int64     `gorm:"column:amount_minor"`
	TxnType            string    `gorm:"column:txn_type"`
	Outcome            string    `gorm:"column:outcome"`
	TotalCashbackMinor int64     `gorm:"column:total_cashback_minor"`
	TotalPoints        int64     `gorm:"column:total_points"`
	RewardCount        int       `gorm:"column:reward_count"`
	DecisionsJSON      string    `gorm:"column:decisions_json"`
	LatencyUS          int       `gorm:"column:latency_us"`
	EvalDay            string    `gorm:"column:eval_day"`
	CreatedAt          time.Time `gorm:"column:created_at"`
}

func (evaluationRow) TableName() string { return "evaluations" }

type rewardRow struct {
	ID              int64      `gorm:"column:id;primaryKey;autoIncrement"`
	EvaluationID    int64      `gorm:"column:evaluation_id"`
	TransactionID   string     `gorm:"column:transaction_id"`
	UserID          string     `gorm:"column:user_id"`
	CampaignID      int64      `gorm:"column:campaign_id"`
	CampaignCode    string     `gorm:"column:campaign_code"`
	CampaignName    string     `gorm:"column:campaign_name"`
	RewardType      string     `gorm:"column:reward_type"`
	CashbackMinor   int64      `gorm:"column:cashback_minor"`
	Points          int64      `gorm:"column:points"`
	VoucherCode     string     `gorm:"column:voucher_code"`
	Label           string     `gorm:"column:label"`
	CostMinor       int64      `gorm:"column:cost_minor"`
	Status          string     `gorm:"column:status"`
	IsPartial       bool       `gorm:"column:is_partial"`
	AvailableAt     time.Time  `gorm:"column:available_at"`
	ExpiresAt       *time.Time `gorm:"column:expires_at"`
	RewardDay       string     `gorm:"column:reward_day"`
	BudgetLinesJSON string     `gorm:"column:budget_lines_json"`
	CreatedAt       time.Time  `gorm:"column:created_at"`
	ReversedAt      *time.Time `gorm:"column:reversed_at"`
	ReverseReason   string     `gorm:"column:reverse_reason"`
}

func (rewardRow) TableName() string { return "rewards" }

func fromRewardRow(r *rewardRow) domain.Reward {
	var lines []domain.BudgetLine
	if r.BudgetLinesJSON != "" {
		_ = json.Unmarshal([]byte(r.BudgetLinesJSON), &lines)
	}
	return domain.Reward{ID: r.ID, TransactionID: r.TransactionID, UserID: r.UserID, CampaignID: r.CampaignID,
		CampaignCode: r.CampaignCode, CampaignName: r.CampaignName, RewardType: domain.RewardType(r.RewardType),
		Value:  domain.RewardValue{Cashback: domain.Money(r.CashbackMinor), Points: r.Points, VoucherCode: r.VoucherCode, Label: r.Label, Cost: domain.Money(r.CostMinor)},
		Status: domain.RewardStatus(r.Status), AvailableAt: r.AvailableAt.UTC(), ExpiresAt: utcPtr(r.ExpiresAt), Partial: r.IsPartial,
		BudgetLines: lines, CreatedAt: r.CreatedAt.UTC(), ReversedAt: utcPtr(r.ReversedAt)}
}

// SaveEvaluation stores the evaluation and its rewards in one database
// transaction. A duplicate transaction ID returns domain.ErrConflict.
func (s *Store) SaveEvaluation(ctx context.Context, txn *domain.Transaction, res *domain.EvaluationResult, latency time.Duration, day string) error {
	dec, _ := json.Marshal(res.Decisions)
	ev := &evaluationRow{TransactionID: txn.TransactionID, UserID: txn.UserID, AmountMinor: int64(txn.Amount), TxnType: txn.TxnType,
		Outcome: res.Outcome(), TotalCashbackMinor: int64(res.TotalCashback), TotalPoints: res.TotalPoints, RewardCount: len(res.Rewards),
		DecisionsJSON: string(dec), LatencyUS: int(latency / time.Microsecond), EvalDay: day, CreatedAt: res.EvaluatedAt.UTC()}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(ev).Error; err != nil {
			if isDuplicate(err) {
				return fmt.Errorf("transaction %s: %w", txn.TransactionID, domain.ErrConflict)
			}
			return err
		}
		if len(res.Rewards) == 0 {
			return nil
		}
		rows := make([]rewardRow, len(res.Rewards))
		for i, r := range res.Rewards {
			lines, _ := json.Marshal(r.BudgetLines)
			rows[i] = rewardRow{EvaluationID: ev.ID, TransactionID: r.TransactionID, UserID: r.UserID, CampaignID: r.CampaignID,
				CampaignCode: r.CampaignCode, CampaignName: r.CampaignName, RewardType: string(r.RewardType),
				CashbackMinor: int64(r.Value.Cashback), Points: r.Value.Points, VoucherCode: r.Value.VoucherCode, Label: truncate(r.Value.Label, 120),
				CostMinor: int64(r.Value.Cost), Status: string(r.Status), IsPartial: r.Partial, AvailableAt: r.AvailableAt.UTC(),
				ExpiresAt: utcPtr(r.ExpiresAt), RewardDay: day, BudgetLinesJSON: string(lines), CreatedAt: r.CreatedAt.UTC()}
		}
		if err := tx.Create(&rows).Error; err != nil {
			return err
		}
		for i := range rows {
			res.Rewards[i].ID = rows[i].ID
		}
		return nil
	})
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// FindEvaluation rebuilds a stored result (for idempotent replays).
func (s *Store) FindEvaluation(ctx context.Context, txnID string) (*domain.EvaluationResult, error) {
	var ev evaluationRow
	err := s.db.WithContext(ctx).Where("transaction_id = ?", txnID).Take(&ev).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	res := &domain.EvaluationResult{TransactionID: ev.TransactionID, UserID: ev.UserID, EvaluatedAt: ev.CreatedAt.UTC(), Rewards: []domain.Reward{}}
	_ = json.Unmarshal([]byte(ev.DecisionsJSON), &res.Decisions)
	rewards, err := s.RewardsByTransaction(ctx, txnID)
	if err != nil {
		return nil, err
	}
	res.Rewards = rewards
	res.Recalculate()
	return res, nil
}

// RewardsByTransaction lists rewards issued for one transaction.
func (s *Store) RewardsByTransaction(ctx context.Context, txnID string) ([]domain.Reward, error) {
	var rows []rewardRow
	if err := s.db.WithContext(ctx).Where("transaction_id = ?", txnID).Order("id").Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]domain.Reward, len(rows))
	for i := range rows {
		out[i] = fromRewardRow(&rows[i])
	}
	return out, nil
}

// SearchRewards returns a page of rewards, newest first, and the total count.
func (s *Store) SearchRewards(ctx context.Context, f RewardFilter) ([]domain.Reward, int64, error) {
	q := s.db.WithContext(ctx).Model(&rewardRow{})
	if f.UserID != "" {
		q = q.Where("user_id = ?", f.UserID)
	}
	if f.TransactionID != "" {
		q = q.Where("transaction_id = ?", f.TransactionID)
	}
	if f.CampaignID > 0 {
		q = q.Where("campaign_id = ?", f.CampaignID)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 50
	}
	var rows []rewardRow
	if err := q.Order("id DESC").Limit(f.Limit).Offset(f.Offset).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]domain.Reward, len(rows))
	for i := range rows {
		out[i] = fromRewardRow(&rows[i])
	}
	return out, total, nil
}

// MarkReversed sets PENDING/AVAILABLE rewards to REVERSED; returns rows changed.
func (s *Store) MarkReversed(ctx context.Context, ids []int64, reason string, at time.Time) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	at = at.UTC()
	res := s.db.WithContext(ctx).Model(&rewardRow{}).
		Where("id IN ? AND status IN ?", ids, []string{string(domain.RewardPending), string(domain.RewardAvailable)}).
		Updates(map[string]any{"status": string(domain.RewardReversed), "reversed_at": &at, "reverse_reason": truncate(reason, 200)})
	return res.RowsAffected, res.Error
}

// ReleaseDue makes pending rewards available once their release time passes.
// Safe to run on every pod: the UPDATE is idempotent.
func (s *Store) ReleaseDue(ctx context.Context, now time.Time) (int64, error) {
	res := s.db.WithContext(ctx).Model(&rewardRow{}).
		Where("status = ? AND available_at <= ?", string(domain.RewardPending), now.UTC()).
		Update("status", string(domain.RewardAvailable))
	return res.RowsAffected, res.Error
}

// ExpireDue expires available rewards past their expiry time.
func (s *Store) ExpireDue(ctx context.Context, now time.Time) (int64, error) {
	res := s.db.WithContext(ctx).Model(&rewardRow{}).
		Where("status = ? AND expires_at IS NOT NULL AND expires_at <= ?", string(domain.RewardAvailable), now.UTC()).
		Update("status", string(domain.RewardExpired))
	return res.RowsAffected, res.Error
}

// ---------------- statistics ----------------

// DailyStats returns activity per day from fromDay (yyyymmdd) onward.
func (s *Store) DailyStats(ctx context.Context, fromDay string) ([]DayStat, error) {
	type evAgg struct {
		Day string
		N   int64
	}
	var evs []evAgg
	if err := s.db.WithContext(ctx).Model(&evaluationRow{}).Select("eval_day AS day, COUNT(*) AS n").
		Where("eval_day >= ?", fromDay).Group("eval_day").Scan(&evs).Error; err != nil {
		return nil, err
	}
	type rwAgg struct {
		Day      string
		N        int64
		Cashback int64
		Points   int64
		Cost     int64
	}
	var rws []rwAgg
	if err := s.db.WithContext(ctx).Model(&rewardRow{}).
		Select("reward_day AS day, COUNT(*) AS n, COALESCE(SUM(cashback_minor),0) AS cashback, COALESCE(SUM(points),0) AS points, COALESCE(SUM(cost_minor),0) AS cost").
		Where("reward_day >= ? AND status <> ?", fromDay, string(domain.RewardReversed)).Group("reward_day").Scan(&rws).Error; err != nil {
		return nil, err
	}
	m := map[string]*DayStat{}
	for _, e := range evs {
		m[e.Day] = &DayStat{Day: e.Day, Evaluations: e.N}
	}
	for _, r := range rws {
		d, ok := m[r.Day]
		if !ok {
			d = &DayStat{Day: r.Day}
			m[r.Day] = d
		}
		d.Rewards, d.Cashback, d.Points, d.Cost = r.N, r.Cashback, r.Points, r.Cost
	}
	out := make([]DayStat, 0, len(m))
	for _, d := range m {
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Day < out[j].Day })
	return out, nil
}

// CampaignStats returns spend per campaign from fromDay ("" = lifetime).
func (s *Store) CampaignStats(ctx context.Context, fromDay string) ([]CampaignStat, error) {
	var out []CampaignStat
	q := s.db.WithContext(ctx).Model(&rewardRow{}).
		Select("campaign_id, COUNT(*) AS rewards, COALESCE(SUM(cashback_minor),0) AS cashback, COALESCE(SUM(points),0) AS points, COALESCE(SUM(cost_minor),0) AS cost").
		Where("status <> ?", string(domain.RewardReversed))
	if fromDay != "" {
		q = q.Where("reward_day >= ?", fromDay)
	}
	err := q.Group("campaign_id").Scan(&out).Error
	return out, err
}

// GroupedRewards counts rewards by column ("reward_type" or "status") from fromDay.
func (s *Store) GroupedRewards(ctx context.Context, column, fromDay string) ([]GroupStat, error) {
	if column != "reward_type" && column != "status" {
		return nil, fmt.Errorf("unsupported group column %q", column)
	}
	var out []GroupStat
	q := s.db.WithContext(ctx).Model(&rewardRow{}).
		Select(column + " AS grp_key, COUNT(*) AS cnt, COALESCE(SUM(cost_minor),0) AS cost")
	if fromDay != "" {
		q = q.Where("reward_day >= ?", fromDay)
	}
	err := q.Group(column).Scan(&out).Error
	return out, err
}

// CountEvaluations returns the number of evaluations on or after fromDay.
func (s *Store) CountEvaluations(ctx context.Context, fromDay string) (int64, error) {
	var n int64
	err := s.db.WithContext(ctx).Model(&evaluationRow{}).Where("eval_day >= ?", fromDay).Count(&n).Error
	return n, err
}
