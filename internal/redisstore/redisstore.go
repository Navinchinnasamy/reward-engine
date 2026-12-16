// Package redisstore implements the budget, counter, idempotency and
// cache-version ports on Redis. Budget checks run as one Lua script, so the
// check and the charge are atomic even with many pods.
package redisstore

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"rewardengine/internal/budget"
	"rewardengine/internal/domain"
)

// reserveScript: KEYS = budget keys.
// ARGV[1] allowPartial (0/1), ARGV[2] amount, then per key: kind, limit, ttlSeconds.
// Returns {ok, granted, failedIndex}.
var reserveScript = redis.NewScript(`
local allow = tonumber(ARGV[1])
local grant = tonumber(ARGV[2])
local n = #KEYS
for i = 1, n do
  local base = 3 + (i - 1) * 3
  local kind = ARGV[base]
  local limit = tonumber(ARGV[base + 1])
  local cur = tonumber(redis.call('GET', KEYS[i]) or '0')
  if kind == 'count' then
    if cur + 1 > limit then return {0, 0, i} end
  else
    local rem = limit - cur
    if rem < grant then
      if allow == 1 and rem > 0 then grant = rem else return {0, 0, i} end
    end
  end
end
for i = 1, n do
  local base = 3 + (i - 1) * 3
  local kind = ARGV[base]
  local ttl = tonumber(ARGV[base + 2])
  local inc = grant
  if kind == 'count' then inc = 1 end
  redis.call('INCRBY', KEYS[i], inc)
  if ttl > 0 and redis.call('TTL', KEYS[i]) < 0 then redis.call('EXPIRE', KEYS[i], ttl) end
end
return {1, grant, 0}
`)

// releaseScript: KEYS = keys, ARGV = amounts. Decrements existing keys, floored at 0.
var releaseScript = redis.NewScript(`
for i = 1, #KEYS do
  local cur = redis.call('GET', KEYS[i])
  if cur then
    local v = tonumber(cur) - tonumber(ARGV[i])
    if v < 0 then v = 0 end
    redis.call('SET', KEYS[i], v, 'KEEPTTL')
  end
end
return 1
`)

// incrScript increments a counter and sets its TTL only on creation.
var incrScript = redis.NewScript(`
local v = redis.call('INCR', KEYS[1])
local ttl = tonumber(ARGV[1])
if ttl > 0 and v == 1 then redis.call('EXPIRE', KEYS[1], ttl) end
return v
`)

// BudgetStore is a budget.Store backed by Redis.
type BudgetStore struct{ rdb redis.UniversalClient }

// NewBudgetStore returns a Redis budget store.
func NewBudgetStore(rdb redis.UniversalClient) *BudgetStore { return &BudgetStore{rdb: rdb} }

// Reserve runs the atomic check-and-charge script.
func (s *BudgetStore) Reserve(ctx context.Context, req budget.Request) (budget.Result, error) {
	if req.Amount < 0 {
		return budget.Result{}, errors.New("negative amount")
	}
	if len(req.Lines) == 0 {
		return budget.Result{OK: true, Granted: req.Amount}, nil
	}
	keys := make([]string, len(req.Lines))
	args := make([]any, 0, 2+3*len(req.Lines))
	allow := 0
	if req.AllowPartial {
		allow = 1
	}
	args = append(args, allow, req.Amount)
	for i, l := range req.Lines {
		keys[i] = l.Key
		args = append(args, l.Kind, l.Limit, int64(l.TTL/time.Second))
	}
	res, err := reserveScript.Run(ctx, s.rdb, keys, args...).Int64Slice()
	if err != nil {
		return budget.Result{}, err
	}
	if res[0] == 1 {
		return budget.Result{OK: true, Granted: res[1]}, nil
	}
	failed := ""
	if idx := int(res[2]); idx >= 1 && idx <= len(keys) {
		failed = keys[idx-1]
	}
	return budget.Result{FailedKey: failed}, nil
}

// Release returns reserved amounts.
func (s *BudgetStore) Release(ctx context.Context, lines []domain.BudgetLine) error {
	if len(lines) == 0 {
		return nil
	}
	keys := make([]string, len(lines))
	args := make([]any, len(lines))
	for i, l := range lines {
		keys[i] = l.Key
		args[i] = l.Amount
	}
	return releaseScript.Run(ctx, s.rdb, keys, args...).Err()
}

// Usage reads current counter values (missing keys are 0).
func (s *BudgetStore) Usage(ctx context.Context, keys []string) (map[string]int64, error) {
	out := make(map[string]int64, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	pipe := s.rdb.Pipeline()
	cmds := make([]*redis.StringCmd, len(keys))
	for i, k := range keys {
		cmds[i] = pipe.Get(ctx, k)
	}
	_, err := pipe.Exec(ctx)
	if err != nil && !errors.Is(err, redis.Nil) {
		return nil, err
	}
	for i, c := range cmds {
		v, err := c.Int64()
		if err == nil {
			out[keys[i]] = v
		} else {
			out[keys[i]] = 0
		}
	}
	return out, nil
}

// CounterStore is a counter.Store backed by Redis.
type CounterStore struct{ rdb redis.UniversalClient }

// NewCounterStore returns a Redis counter store.
func NewCounterStore(rdb redis.UniversalClient) *CounterStore { return &CounterStore{rdb: rdb} }

// Incr adds one, setting the TTL on first use.
func (s *CounterStore) Incr(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	return incrScript.Run(ctx, s.rdb, []string{key}, int64(ttl/time.Second)).Int64()
}

// Get returns the counter value.
func (s *CounterStore) Get(ctx context.Context, key string) (int64, error) {
	v, err := s.rdb.Get(ctx, key).Int64()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	return v, err
}

// Locker gives a short-lived lock per transaction ID so concurrent retries of
// the same transaction are processed once.
type Locker struct {
	rdb redis.UniversalClient
	ttl time.Duration
}

// NewLocker returns a Redis-backed transaction locker.
func NewLocker(rdb redis.UniversalClient, ttl time.Duration) *Locker {
	return &Locker{rdb: rdb, ttl: ttl}
}

// Acquire returns true when the caller now owns the transaction.
func (l *Locker) Acquire(ctx context.Context, txnID string) (bool, error) {
	return l.rdb.SetNX(ctx, "re:lock:txn:"+txnID, "1", l.ttl).Result()
}

// Release frees the lock.
func (l *Locker) Release(ctx context.Context, txnID string) error {
	return l.rdb.Del(ctx, "re:lock:txn:"+txnID).Err()
}

// Versioner publishes and reads the campaign configuration version, so every
// pod reloads its campaign cache shortly after a change.
type Versioner struct{ rdb redis.UniversalClient }

// NewVersioner returns a Redis versioner.
func NewVersioner(rdb redis.UniversalClient) *Versioner { return &Versioner{rdb: rdb} }

const versionKey = "re:campaigns:version"

// Bump increments the version after a campaign change.
func (v *Versioner) Bump(ctx context.Context) error { return v.rdb.Incr(ctx, versionKey).Err() }

// Current returns the version (0 if unset).
func (v *Versioner) Current(ctx context.Context) (int64, error) {
	s, err := v.rdb.Get(ctx, versionKey).Result()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(s, 10, 64)
}

// Ping checks connectivity (readiness probe).
func Ping(ctx context.Context, rdb redis.UniversalClient) error { return rdb.Ping(ctx).Err() }
