//go:build !linux

package monitor

import (
	"context"
	"runtime"
)

func (c *Collector) collectPlatform(ctx context.Context, s *Sample) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// Host CPU/memory/disk/network metrics require platform-specific APIs not
	// available through the standard library on this platform. Report them as
	// unsupported rather than fabricating values; runtime process metrics are
	// still useful and real.
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	s.Metrics["process_goroutines"] = float64(runtime.NumGoroutine())
	s.Metrics["process_heap_bytes"] = float64(mem.HeapAlloc)
	s.Metrics["process_alloc_bytes"] = float64(mem.TotalAlloc)
	s.Unsupported = append(s.Unsupported,
		"cpu_percent", "memory_percent", "memory_used_bytes", "memory_total_bytes",
		"disk_percent", "disk_used_bytes", "disk_total_bytes", "load1", "load5", "load15",
		"uptime_seconds", "network_rx_bytes", "network_tx_bytes", "network_rx_packets", "network_tx_packets",
	)
	return nil
}
