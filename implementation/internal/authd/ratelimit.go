package authd

import (
	"strings"
	"sync"
	"time"
)

// RateLimiter is a bounded in-memory fixed-window limiter scoped to one
// instance listener. One instance's buckets never affect another instance.
type RateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	maxKeys int
	buckets map[string]rateBucket
}

type rateBucket struct {
	count int
	reset time.Time
}

// NewRateLimiter returns a per-instance limiter. limit <= 0 disables limiting.
func NewRateLimiter(limit int, window time.Duration, maxKeys int) *RateLimiter {
	if window <= 0 {
		window = time.Minute
	}
	if maxKeys <= 0 || maxKeys > 100000 {
		maxKeys = 4096
	}
	return &RateLimiter{limit: limit, window: window, maxKeys: maxKeys, buckets: make(map[string]rateBucket)}
}

// Allow consumes one attempt for key and reports whether it is allowed.
func (l *RateLimiter) Allow(key string, now time.Time) bool {
	if l == nil || l.limit <= 0 {
		return true
	}
	now = now.UTC()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.buckets) >= l.maxKeys {
		l.pruneLocked(now)
		if len(l.buckets) >= l.maxKeys {
			// Bounded memory: fail closed for new keys until old windows expire.
			return false
		}
	}
	bucket, ok := l.buckets[key]
	if !ok || !now.Before(bucket.reset) {
		bucket = rateBucket{count: 0, reset: now.Add(l.window)}
	}
	if bucket.count >= l.limit {
		l.buckets[key] = bucket
		return false
	}
	bucket.count++
	l.buckets[key] = bucket
	return true
}

// Check applies both the per-source-address and per-username buckets.
func (l *RateLimiter) Check(addr, auth string, now time.Time) bool {
	if l == nil || l.limit <= 0 {
		return true
	}
	if !l.Allow("addr:"+addr, now) {
		return false
	}
	if username, _, ok := strings.Cut(auth, ":"); ok {
		name := strings.ToLower(strings.TrimSpace(username))
		if name != "" && len(name) <= 64 {
			if !l.Allow("user:"+name, now) {
				return false
			}
		}
	}
	return true
}

func (l *RateLimiter) pruneLocked(now time.Time) {
	for key, bucket := range l.buckets {
		if !now.Before(bucket.reset) {
			delete(l.buckets, key)
		}
	}
}

// Reset clears all buckets (tests/reconfiguration).
func (l *RateLimiter) Reset() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buckets = make(map[string]rateBucket)
}
