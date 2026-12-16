// Package local provides in-process versions of the transaction lock and
// campaign version, used in lite mode (single instance, no Redis) and tests.
package local

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// Locker is an in-process transaction lock with expiry.
type Locker struct {
	mu    sync.Mutex
	held  map[string]time.Time
	ttl   time.Duration
	clock func() time.Time
}

// NewLocker returns a Locker whose locks expire after ttl.
func NewLocker(ttl time.Duration) *Locker {
	return &Locker{held: map[string]time.Time{}, ttl: ttl, clock: time.Now}
}

// Acquire returns true if the caller now owns id.
func (l *Locker) Acquire(_ context.Context, id string) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock()
	if exp, ok := l.held[id]; ok && now.Before(exp) {
		return false, nil
	}
	l.held[id] = now.Add(l.ttl)
	if len(l.held) > 10000 { // opportunistic cleanup
		for k, exp := range l.held {
			if !now.Before(exp) {
				delete(l.held, k)
			}
		}
	}
	return true, nil
}

// Release frees id.
func (l *Locker) Release(_ context.Context, id string) error {
	l.mu.Lock()
	delete(l.held, id)
	l.mu.Unlock()
	return nil
}

// Versioner is an in-process configuration version counter.
type Versioner struct{ v atomic.Int64 }

// Bump increments the version.
func (v *Versioner) Bump(context.Context) error { v.v.Add(1); return nil }

// Current returns the version.
func (v *Versioner) Current(context.Context) (int64, error) { return v.v.Load(), nil }
