// Package app wires configuration to concrete adapters (composition root).
package app

import (
	"context"
	"crypto/tls"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/redis/go-redis/v9"

	"rewardengine/internal/budget"
	"rewardengine/internal/cache"
	"rewardengine/internal/config"
	"rewardengine/internal/counter"
	"rewardengine/internal/engine"
	"rewardengine/internal/httpapi"
	"rewardengine/internal/local"
	"rewardengine/internal/metrics"
	"rewardengine/internal/redisstore"
	"rewardengine/internal/reward"
	"rewardengine/internal/schedule"
	"rewardengine/internal/service"
	"rewardengine/internal/store/sqlstore"
)

// Version is set at build time with -ldflags.
var Version = "1.0.0-dev"

// App is a fully wired server.
type App struct {
	Cfg       config.Config
	DB        *sqlstore.Store
	Redis     redis.UniversalClient
	Cache     *cache.Cache
	Campaigns *service.CampaignService
	Evals     *service.EvaluationService
	Lifecycle *service.LifecycleJob
	Handler   http.Handler
	Log       *slog.Logger
	Loc       *time.Location
}

// versionSource is what both the cache and campaign service use for change notification.
type versionSource interface {
	Bump(ctx context.Context) error
	Current(ctx context.Context) (int64, error)
}

// Build connects to storage, migrates, seeds (if asked) and builds the HTTP handler.
func Build(ctx context.Context, cfg config.Config, log *slog.Logger, ui fs.FS) (*App, error) {
	loc, err := time.LoadLocation(cfg.Engine.Timezone)
	if err != nil {
		return nil, err
	}
	a := &App{Cfg: cfg, Log: log, Loc: loc}
	db, err := sqlstore.Open(sqlstore.Config{Driver: cfg.Database.Driver, DSN: cfg.Database.DSN, MaxOpenConns: cfg.Database.MaxOpenConns,
		MaxIdleConns: cfg.Database.MaxIdleConns, ConnMaxLifetime: cfg.Database.ConnMaxLifetime, LogSQL: cfg.Database.LogSQL})
	if err != nil {
		return nil, fmt.Errorf("database: %w", err)
	}
	a.DB = db
	if err := db.Ping(ctx); err != nil {
		a.Close()
		return nil, fmt.Errorf("database %s is not reachable: %w", cfg.Database.Driver, err)
	}
	if cfg.Database.AutoMigrate {
		applied, err := db.Migrate(ctx)
		if err != nil {
			a.Close()
			return nil, fmt.Errorf("migrate: %w", err)
		}
		if len(applied) > 0 {
			log.Info("database migrated", "applied", applied)
		}
	}

	var (
		budgets  budget.Store
		counters counter.Store
		locker   service.Locker
		versions versionSource
	)
	if cfg.Redis.Enabled {
		a.Redis = newRedis(cfg.Redis)
		if err := redisstore.Ping(ctx, a.Redis); err != nil {
			a.Close()
			return nil, fmt.Errorf("redis is not reachable: %w", err)
		}
		budgets = redisstore.NewBudgetStore(a.Redis)
		counters = redisstore.NewCounterStore(a.Redis)
		locker = redisstore.NewLocker(a.Redis, cfg.Engine.LockTTL)
		versions = redisstore.NewVersioner(a.Redis)
	} else {
		budgets = budget.NewMemoryStore()
		counters = counter.NewMemoryStore()
		locker = local.NewLocker(cfg.Engine.LockTTL)
		versions = &local.Versioner{}
	}

	reg := reward.NewRegistry()
	validator := service.Validator{Rewards: reg}
	a.Cache = cache.New(db, versions, cfg.Engine.CacheRefresh, log)
	a.Campaigns = &service.CampaignService{Repo: db, Validator: validator, Notifier: versions, Reloader: a.Cache,
		Approval: service.ApprovalPolicy{Required: cfg.Security.ApprovalRequired, AllowSelfApproval: cfg.Security.AllowSelfApproval}}
	if cfg.Demo.Seed {
		n, err := service.SeedDemo(ctx, a.Campaigns, time.Now(), loc)
		if err != nil {
			a.Close()
			return nil, err
		}
		if n > 0 {
			log.Info("demo campaigns added", "count", n)
		}
	}
	if err := a.Cache.Load(ctx); err != nil {
		a.Close()
		return nil, fmt.Errorf("load campaigns: %w", err)
	}

	m := metrics.New()
	eng := &engine.Engine{Rewards: reg, Budgets: budgets, Counters: counters, Random: reward.CryptoRandom{},
		Schedule: schedule.Calculator{Loc: loc}, Loc: loc, MaxRewardsPerTxn: cfg.Engine.MaxRewardsPerTxn}
	a.Evals = &service.EvaluationService{Engine: eng, Campaigns: a.Cache, Evals: db, Rewards: db, Budgets: budgets, Lock: locker, Metrics: m, Log: log}
	a.Lifecycle = &service.LifecycleJob{Rewards: db, Interval: cfg.Engine.LifecycleInterval, Log: log}

	checks := []httpapi.Check{{Name: "database", Fn: db.Ping}}
	if a.Redis != nil {
		checks = append(checks, httpapi.Check{Name: "redis", Fn: func(ctx context.Context) error { return redisstore.Ping(ctx, a.Redis) }})
	}
	if !cfg.Server.ServeUI {
		ui = nil
	}
	srv := &httpapi.Server{
		Campaigns:   a.Campaigns,
		Evaluations: a.Evals,
		DryRuns:     &service.DryRunService{Campaigns: db, Rewards: reg, Validator: validator, Loc: loc, MaxRows: cfg.Engine.DryRunMaxRows},
		Dashboard:   &service.DashboardService{Repo: db, Budgets: budgets, Loc: loc},
		Ledger:      db,
		Metrics:     m,
		Checks:      checks,
		Info: httpapi.Info{Version: Version, Mode: cfg.Mode, Database: cfg.Database.Driver, Redis: cfg.Redis.Enabled,
			ApprovalRequired: cfg.Security.ApprovalRequired, SecurityEnabled: cfg.Security.Enabled, Timezone: cfg.Engine.Timezone},
		Security:    httpapi.Security{Enabled: cfg.Security.Enabled, AdminKeys: cfg.Security.AdminKeys, ClientKeys: cfg.Security.ClientKeys},
		CORSOrigins: cfg.Server.CORSOrigins,
		UI:          ui,
		Log:         log,
		Loc:         loc,
		MaxRows:     cfg.Engine.DryRunMaxRows,
	}
	a.Handler = srv.Handler()
	return a, nil
}

func newRedis(c config.RedisConfig) redis.UniversalClient {
	var tlsCfg *tls.Config
	if c.TLS {
		tlsCfg = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	if len(c.ClusterAddrs) > 0 {
		return redis.NewClusterClient(&redis.ClusterOptions{Addrs: c.ClusterAddrs, Username: c.Username, Password: c.Password, TLSConfig: tlsCfg, PoolSize: c.PoolSize})
	}
	return redis.NewClient(&redis.Options{Addr: c.Addr, Username: c.Username, Password: c.Password, DB: c.DB, TLSConfig: tlsCfg, PoolSize: c.PoolSize})
}

// RunBackground starts the cache refresher and reward lifecycle job until ctx ends.
func (a *App) RunBackground(ctx context.Context) {
	go a.Cache.Run(ctx)
	go a.Lifecycle.Run(ctx)
}

// Close releases connections.
func (a *App) Close() {
	if a.Redis != nil {
		_ = a.Redis.Close()
	}
	if a.DB != nil {
		_ = a.DB.Close()
	}
}
