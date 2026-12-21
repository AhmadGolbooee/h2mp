// Package monitor collects bounded, non-root local host metrics for M9.
// Linux uses /proc and statfs; other platforms report unsupported metrics
// explicitly instead of fabricating values.
package monitor

import (
	"context"
	"sync"
	"time"
)

// Sample is one bounded host metrics snapshot.
type Sample struct {
	TS          time.Time
	Metrics     map[string]float64
	Unsupported []string
	DurationMS  float64
}

// Collector collects one sample at a time.
type Collector struct {
	mu      sync.Mutex
	lastCPU cpuTimes
	haveCPU bool
}

type cpuTimes struct {
	total uint64
	idle  uint64
}

// DefaultInterval is the bounded default sampling interval.
const DefaultInterval = 15 * time.Second

// Collect returns one host sample. The call is bounded by ctx.
func (c *Collector) Collect(ctx context.Context) (Sample, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	start := time.Now()
	s := Sample{TS: start.UTC(), Metrics: map[string]float64{}, Unsupported: []string{}}
	if err := ctx.Err(); err != nil {
		return s, err
	}
	if err := c.collectPlatform(ctx, &s); err != nil {
		return s, err
	}
	s.DurationMS = float64(time.Since(start).Microseconds()) / 1000.0
	s.Metrics["collector_duration_ms"] = s.DurationMS
	s.Metrics["collector_up"] = 1
	return s, nil
}
