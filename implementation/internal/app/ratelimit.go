package app

import (
	"sync"
	"time"

	"h2mp.local/h2mp/internal/domain"
)

// RateLimiter is a small in-memory fixed-window limiter for M2 login/TOTP/API limits.
// Multi-replica shared limits are deferred with centralized CP HA (M12).
type RateLimiter struct {
	mu      sync.Mutex
	clock   domain.Clock
	buckets map[string]*rateBucket
}

type rateBucket struct {
	count int
	reset time.Time
}

// NewRateLimiter returns a limiter using clock (or SystemClock).
func NewRateLimiter(clock domain.Clock) *RateLimiter {
	if clock == nil {
		clock = domain.SystemClock{}
	}
	return &RateLimiter{clock: clock, buckets: make(map[string]*rateBucket)}
}

// Allow records one attempt for key and reports allowed/remaining/retry-after.
func (l *RateLimiter) Allow(key string, limit int, window time.Duration) (allowed bool, remaining int, retryAfter time.Duration) {
	if limit <= 0 || window <= 0 {
		return true, limit, 0
	}
	now := l.clock.Now().UTC()
	l.mu.Lock()
	defer l.mu.Unlock()
	bucket, ok := l.buckets[key]
	if !ok || !now.Before(bucket.reset) {
		bucket = &rateBucket{count: 0, reset: now.Add(window)}
		l.buckets[key] = bucket
	}
	if bucket.count >= limit {
		return false, 0, bucket.reset.Sub(now)
	}
	bucket.count++
	remaining = limit - bucket.count
	return true, remaining, 0
}

// Reset clears all buckets (tests/config reload).
func (l *RateLimiter) Reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buckets = make(map[string]*rateBucket)
}
