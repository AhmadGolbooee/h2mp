package monitor

import (
	"context"
	"runtime"
	"testing"
	"time"
)

func TestCollectorReportsRealMetricsOrExplicitUnsupported(t *testing.T) {
	collector := &Collector{}
	sample, err := collector.Collect(context.Background())
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if sample.TS.IsZero() || sample.DurationMS < 0 || sample.Metrics["collector_up"] != 1 {
		t.Fatalf("unexpected sample: %+v", sample)
	}
	if sample.Unsupported == nil {
		t.Fatal("unsupported list must never be nil")
	}
	switch runtime.GOOS {
	case "linux":
		// CPU utilization needs a previous /proc/stat sample and at least one
		// kernel tick of elapsed time; the second collection must expose a real delta.
		time.Sleep(1200 * time.Millisecond)
		second, err := collector.Collect(context.Background())
		if err != nil {
			t.Fatalf("second collect: %v", err)
		}
		for _, key := range []string{"cpu_percent", "memory_percent", "memory_total_bytes", "uptime_seconds"} {
			if _, ok := second.Metrics[key]; !ok {
				t.Fatalf("linux sample missing %s: %+v", key, second)
			}
		}
	default:
		if len(sample.Unsupported) == 0 {
			t.Fatalf("non-linux collector must report unsupported metrics explicitly: %+v", sample)
		}
		for _, fabricated := range []string{"cpu_percent", "memory_percent", "disk_percent"} {
			if _, ok := sample.Metrics[fabricated]; ok {
				t.Fatalf("collector fabricated unsupported metric %s: %+v", fabricated, sample)
			}
		}
	}
	// Cancelled contexts abort before collecting anything.
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := collector.Collect(cancelled); err == nil {
		t.Fatal("cancelled collection accepted")
	}
}
