// Package config loads settings from an optional YAML file, then environment
// variables (RE_*), so the same binary runs on a laptop, a VM or Kubernetes.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Config is the whole application configuration.
type Config struct {
	Mode     string         `yaml:"mode"` // "full" (MySQL/MSSQL + Redis) or "lite" (SQLite file, in-process stores)
	Server   ServerConfig   `yaml:"server"`
	Database DatabaseConfig `yaml:"database"`
	Redis    RedisConfig    `yaml:"redis"`
	Security SecurityConfig `yaml:"security"`
	Engine   EngineConfig   `yaml:"engine"`
	Log      LogConfig      `yaml:"log"`
	Demo     DemoConfig     `yaml:"demo"`
}

type ServerConfig struct {
	Addr            string        `yaml:"addr"`
	ReadTimeout     time.Duration `yaml:"readTimeout"`
	WriteTimeout    time.Duration `yaml:"writeTimeout"`
	ShutdownTimeout time.Duration `yaml:"shutdownTimeout"`
	CORSOrigins     []string      `yaml:"corsOrigins"`
	ServeUI         bool          `yaml:"serveUI"` // serve the embedded dashboard (off when Nginx serves it)
}

type DatabaseConfig struct {
	Driver          string        `yaml:"driver"` // mysql | sqlserver | sqlite
	DSN             string        `yaml:"dsn"`
	MaxOpenConns    int           `yaml:"maxOpenConns"`
	MaxIdleConns    int           `yaml:"maxIdleConns"`
	ConnMaxLifetime time.Duration `yaml:"connMaxLifetime"`
	AutoMigrate     bool          `yaml:"autoMigrate"`
	LogSQL          bool          `yaml:"logSQL"`
}

type RedisConfig struct {
	Enabled      bool     `yaml:"enabled"`
	Addr         string   `yaml:"addr"`
	ClusterAddrs []string `yaml:"clusterAddrs"` // Redis Cluster / ElastiCache cluster mode / Azure Cache clustered
	Username     string   `yaml:"username"`
	Password     string   `yaml:"password"`
	DB           int      `yaml:"db"`
	TLS          bool     `yaml:"tls"`
	PoolSize     int      `yaml:"poolSize"`
}

type SecurityConfig struct {
	Enabled           bool     `yaml:"enabled"`
	AdminKeys         []string `yaml:"adminKeys"`  // dashboard and campaign management
	ClientKeys        []string `yaml:"clientKeys"` // payment systems calling /evaluate and /reverse
	ApprovalRequired  bool     `yaml:"approvalRequired"`
	AllowSelfApproval bool     `yaml:"allowSelfApproval"`
}

type EngineConfig struct {
	Timezone          string        `yaml:"timezone"`
	MaxRewardsPerTxn  int           `yaml:"maxRewardsPerTxn"`
	CacheRefresh      time.Duration `yaml:"cacheRefresh"`
	LifecycleInterval time.Duration `yaml:"lifecycleInterval"`
	LockTTL           time.Duration `yaml:"lockTTL"`
	DryRunMaxRows     int           `yaml:"dryRunMaxRows"`
}

type LogConfig struct {
	Level  string `yaml:"level"`
	Format string `yaml:"format"` // json | text
}

type DemoConfig struct {
	Seed bool `yaml:"seed"`
}

// Default returns lite-mode defaults that run anywhere with no services.
func Default() Config {
	return Config{
		Mode:     "lite",
		Server:   ServerConfig{Addr: ":8080", ReadTimeout: 15 * time.Second, WriteTimeout: 60 * time.Second, ShutdownTimeout: 15 * time.Second, ServeUI: true},
		Database: DatabaseConfig{Driver: "sqlite", DSN: "reward-engine.db", MaxOpenConns: 50, MaxIdleConns: 25, ConnMaxLifetime: 30 * time.Minute, AutoMigrate: true},
		Redis:    RedisConfig{Addr: "localhost:6379", PoolSize: 100},
		Security: SecurityConfig{ApprovalRequired: true},
		Engine:   EngineConfig{Timezone: "Asia/Kolkata", MaxRewardsPerTxn: 3, CacheRefresh: 2 * time.Second, LifecycleInterval: 30 * time.Second, LockTTL: 30 * time.Second, DryRunMaxRows: 50000},
		Log:      LogConfig{Level: "info", Format: "json"},
		Demo:     DemoConfig{Seed: false},
	}
}

// Load reads the YAML file (if path is not empty) and then the environment.
func Load(path string, env func(string) string) (Config, error) {
	cfg := Default()
	if env == nil {
		env = os.Getenv
	}
	if path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return cfg, fmt.Errorf("read config: %w", err)
		}
		if err := yaml.Unmarshal(raw, &cfg); err != nil {
			return cfg, fmt.Errorf("parse config %s: %w", path, err)
		}
	}
	if err := applyEnv(&cfg, env); err != nil {
		return cfg, err
	}
	cfg.normalize()
	return cfg, cfg.Validate()
}

func applyEnv(c *Config, env func(string) string) error {
	var errs []string
	str := func(name string, dst *string) {
		if v := env(name); v != "" {
			*dst = v
		}
	}
	boolean := func(name string, dst *bool) {
		if v := env(name); v != "" {
			b, err := strconv.ParseBool(v)
			if err != nil {
				errs = append(errs, name+" must be true or false")
				return
			}
			*dst = b
		}
	}
	integer := func(name string, dst *int) {
		if v := env(name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				errs = append(errs, name+" must be a whole number")
				return
			}
			*dst = n
		}
	}
	list := func(name string, dst *[]string) {
		if v := env(name); v != "" {
			*dst = splitList(v)
		}
	}
	str("RE_MODE", &c.Mode)
	str("RE_SERVER_ADDR", &c.Server.Addr)
	boolean("RE_SERVE_UI", &c.Server.ServeUI)
	list("RE_CORS_ORIGINS", &c.Server.CORSOrigins)
	str("RE_DB_DRIVER", &c.Database.Driver)
	str("RE_DB_DSN", &c.Database.DSN)
	integer("RE_DB_MAX_OPEN", &c.Database.MaxOpenConns)
	integer("RE_DB_MAX_IDLE", &c.Database.MaxIdleConns)
	boolean("RE_DB_AUTO_MIGRATE", &c.Database.AutoMigrate)
	boolean("RE_REDIS_ENABLED", &c.Redis.Enabled)
	str("RE_REDIS_ADDR", &c.Redis.Addr)
	list("RE_REDIS_CLUSTER_ADDRS", &c.Redis.ClusterAddrs)
	str("RE_REDIS_USERNAME", &c.Redis.Username)
	str("RE_REDIS_PASSWORD", &c.Redis.Password)
	integer("RE_REDIS_DB", &c.Redis.DB)
	boolean("RE_REDIS_TLS", &c.Redis.TLS)
	integer("RE_REDIS_POOL", &c.Redis.PoolSize)
	boolean("RE_SECURITY_ENABLED", &c.Security.Enabled)
	list("RE_ADMIN_KEYS", &c.Security.AdminKeys)
	list("RE_CLIENT_KEYS", &c.Security.ClientKeys)
	boolean("RE_APPROVAL_REQUIRED", &c.Security.ApprovalRequired)
	boolean("RE_ALLOW_SELF_APPROVAL", &c.Security.AllowSelfApproval)
	str("RE_TIMEZONE", &c.Engine.Timezone)
	integer("RE_MAX_REWARDS_PER_TXN", &c.Engine.MaxRewardsPerTxn)
	str("RE_LOG_LEVEL", &c.Log.Level)
	str("RE_LOG_FORMAT", &c.Log.Format)
	boolean("RE_SEED_DEMO", &c.Demo.Seed)
	if len(errs) > 0 {
		return fmt.Errorf("configuration: %s", strings.Join(errs, "; "))
	}
	return nil
}

func splitList(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (c *Config) normalize() {
	c.Mode = strings.ToLower(strings.TrimSpace(c.Mode))
	c.Database.Driver = strings.ToLower(strings.TrimSpace(c.Database.Driver))
	if c.Database.Driver == "mssql" {
		c.Database.Driver = "sqlserver"
	}
	if c.Mode == "lite" {
		c.Redis.Enabled = false
	}
}

// Validate reports settings that cannot work.
func (c Config) Validate() error {
	var errs []string
	switch c.Mode {
	case "lite", "full":
	default:
		errs = append(errs, fmt.Sprintf("mode must be lite or full, not %q", c.Mode))
	}
	switch c.Database.Driver {
	case "mysql", "sqlserver", "sqlite":
	default:
		errs = append(errs, fmt.Sprintf("database.driver must be mysql, sqlserver or sqlite, not %q", c.Database.Driver))
	}
	if c.Database.DSN == "" {
		errs = append(errs, "database.dsn is required")
	}
	if c.Mode == "full" {
		if c.Database.Driver == "sqlite" {
			errs = append(errs, "full mode needs mysql or sqlserver; use lite mode for sqlite")
		}
		if !c.Redis.Enabled {
			errs = append(errs, "full mode needs Redis (budgets and counters are shared between servers); set redis.enabled")
		}
	}
	if c.Redis.Enabled && c.Redis.Addr == "" && len(c.Redis.ClusterAddrs) == 0 {
		errs = append(errs, "redis.addr or redis.clusterAddrs is required")
	}
	if c.Security.Enabled && len(c.Security.AdminKeys) == 0 {
		errs = append(errs, "security is on but no admin keys are set")
	}
	if _, err := time.LoadLocation(c.Engine.Timezone); err != nil {
		errs = append(errs, fmt.Sprintf("engine.timezone %q is not a known time zone", c.Engine.Timezone))
	}
	if c.Engine.MaxRewardsPerTxn < 0 {
		errs = append(errs, "engine.maxRewardsPerTxn cannot be negative")
	}
	if len(errs) > 0 {
		return fmt.Errorf("configuration: %s", strings.Join(errs, "; "))
	}
	return nil
}

// Redacted returns a copy safe to log.
func (c Config) Redacted() Config {
	r := c
	if r.Redis.Password != "" {
		r.Redis.Password = "***"
	}
	r.Database.DSN = redactDSN(r.Database.DSN)
	r.Security.AdminKeys = maskKeys(r.Security.AdminKeys)
	r.Security.ClientKeys = maskKeys(r.Security.ClientKeys)
	return r
}

func maskKeys(keys []string) []string {
	out := make([]string, len(keys))
	for i := range keys {
		out[i] = "***"
	}
	return out
}

// redactDSN hides passwords in user:pass@host and password=... forms.
func redactDSN(dsn string) string {
	if i := strings.Index(dsn, "@"); i > 0 {
		head := dsn[:i]
		if j := strings.LastIndex(head, ":"); j >= 0 {
			return head[:j+1] + "***" + dsn[i:]
		}
	}
	lower := strings.ToLower(dsn)
	if i := strings.Index(lower, "password="); i >= 0 {
		end := strings.IndexAny(dsn[i:], ";&")
		if end < 0 {
			return dsn[:i] + "password=***"
		}
		return dsn[:i] + "password=***" + dsn[i+end:]
	}
	return dsn
}
