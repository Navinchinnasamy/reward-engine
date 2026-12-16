// Package cache keeps the active campaigns compiled in memory. Each pod polls
// a shared version number and reloads when it changes, so a campaign edit
// reaches every pod within the refresh interval without a database read per
// request.
package cache

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"rewardengine/internal/domain"
	"rewardengine/internal/engine"
	"rewardengine/internal/store"
)

// Loader reads campaigns from storage.
type Loader interface {
	ListCampaigns(ctx context.Context, f store.CampaignFilter) ([]*domain.Campaign, error)
}

// VersionSource returns the shared configuration version.
type VersionSource interface {
	Current(ctx context.Context) (int64, error)
}

// Cache holds an immutable snapshot of compiled active campaigns.
type Cache struct {
	loader      Loader
	versions    VersionSource
	interval    time.Duration
	fullReload  time.Duration
	log         *slog.Logger
	snap        atomic.Pointer[[]*engine.CompiledCampaign]
	mu          sync.Mutex
	lastVersion int64
	lastLoad    time.Time
}

// New returns a cache; call Load before serving traffic.
func New(loader Loader, versions VersionSource, interval time.Duration, log *slog.Logger) *Cache {
	if interval <= 0 {
		interval = 2 * time.Second
	}
	if log == nil {
		log = slog.Default()
	}
	c := &Cache{loader: loader, versions: versions, interval: interval, fullReload: time.Minute, log: log}
	empty := []*engine.CompiledCampaign{}
	c.snap.Store(&empty)
	return c
}

// Active returns the current snapshot (safe for concurrent readers).
func (c *Cache) Active() []*engine.CompiledCampaign { return *c.snap.Load() }

// Load reads and compiles active campaigns now.
func (c *Cache) Load(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, _ := c.versions.Current(ctx)
	list, err := c.loader.ListCampaigns(ctx, store.CampaignFilter{Statuses: []domain.CampaignStatus{domain.StatusActive}})
	if err != nil {
		return err
	}
	compiled := make([]*engine.CompiledCampaign, 0, len(list))
	for _, cmp := range list {
		cc, err := engine.Compile(cmp)
		if err != nil {
			c.log.Error("skipping campaign with invalid rules", "campaign", cmp.Code, "err", err)
			continue
		}
		compiled = append(compiled, cc)
	}
	engine.SortByPriority(compiled)
	c.snap.Store(&compiled)
	c.lastVersion = v
	c.lastLoad = time.Now()
	return nil
}

// Refresh reloads when the shared version changed or the full-reload period passed.
func (c *Cache) Refresh(ctx context.Context) {
	v, err := c.versions.Current(ctx)
	if err != nil {
		c.log.Warn("campaign version check failed", "err", err)
		return
	}
	c.mu.Lock()
	stale := v != c.lastVersion || time.Since(c.lastLoad) > c.fullReload
	c.mu.Unlock()
	if stale {
		if err := c.Load(ctx); err != nil {
			c.log.Error("campaign cache reload failed", "err", err)
		}
	}
}

// Run polls until ctx is cancelled.
func (c *Cache) Run(ctx context.Context) {
	t := time.NewTicker(c.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			c.Refresh(ctx)
		}
	}
}
