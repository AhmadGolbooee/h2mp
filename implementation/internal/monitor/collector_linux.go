//go:build linux

package monitor

import (
	"bufio"
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"syscall"
)

func readCPU() (cpuTimes, error) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return cpuTimes{}, err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)[1:]
		var vals []uint64
		for _, field := range fields {
			v, err := strconv.ParseUint(field, 10, 64)
			if err != nil {
				return cpuTimes{}, err
			}
			vals = append(vals, v)
		}
		if len(vals) < 4 {
			return cpuTimes{}, errors.New("short /proc/stat cpu line")
		}
		var total uint64
		for _, v := range vals {
			total += v
		}
		idle := vals[3]
		if len(vals) > 4 {
			idle += vals[4]
		}
		return cpuTimes{total: total, idle: idle}, nil
	}
	return cpuTimes{}, errors.New("cpu line not found")
}

func (c *Collector) collectPlatform(ctx context.Context, s *Sample) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if cur, err := readCPU(); err == nil {
		if c.haveCPU && cur.total > c.lastCPU.total {
			totalDelta := cur.total - c.lastCPU.total
			idleDelta := cur.idle - c.lastCPU.idle
			if totalDelta > 0 && idleDelta <= totalDelta {
				s.Metrics["cpu_percent"] = float64(totalDelta-idleDelta) * 100 / float64(totalDelta)
			}
		}
		c.lastCPU = cur
		c.haveCPU = true
	} else {
		s.Unsupported = append(s.Unsupported, "cpu_percent")
	}

	if data, err := os.ReadFile("/proc/meminfo"); err == nil {
		vals := map[string]uint64{}
		for _, line := range strings.Split(string(data), "\n") {
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				v, _ := strconv.ParseUint(parts[1], 10, 64)
				vals[strings.TrimSuffix(parts[0], ":")] = v * 1024
			}
		}
		total := vals["MemTotal"]
		available := vals["MemAvailable"]
		if total > 0 {
			used := total
			if available <= total {
				used = total - available
			}
			s.Metrics["memory_total_bytes"] = float64(total)
			s.Metrics["memory_used_bytes"] = float64(used)
			s.Metrics["memory_percent"] = float64(used) * 100 / float64(total)
		} else {
			s.Unsupported = append(s.Unsupported, "memory_percent")
		}
	} else {
		s.Unsupported = append(s.Unsupported, "memory_percent")
	}

	if data, err := os.ReadFile("/proc/loadavg"); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) >= 3 {
			if v, err := strconv.ParseFloat(fields[0], 64); err == nil {
				s.Metrics["load1"] = v
			}
			if v, err := strconv.ParseFloat(fields[1], 64); err == nil {
				s.Metrics["load5"] = v
			}
			if v, err := strconv.ParseFloat(fields[2], 64); err == nil {
				s.Metrics["load15"] = v
			}
		}
	} else {
		s.Unsupported = append(s.Unsupported, "load1", "load5", "load15")
	}

	if data, err := os.ReadFile("/proc/uptime"); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) > 0 {
			if v, err := strconv.ParseFloat(fields[0], 64); err == nil {
				s.Metrics["uptime_seconds"] = v
			}
		}
	} else {
		s.Unsupported = append(s.Unsupported, "uptime_seconds")
	}

	var stat syscall.Statfs_t
	if err := syscall.Statfs("/", &stat); err == nil && stat.Blocks > 0 {
		total := float64(stat.Blocks) * float64(stat.Bsize)
		free := float64(stat.Bavail) * float64(stat.Bsize)
		used := total - free
		if used < 0 {
			used = 0
		}
		s.Metrics["disk_total_bytes"] = total
		s.Metrics["disk_used_bytes"] = used
		s.Metrics["disk_percent"] = used * 100 / total
	} else {
		s.Unsupported = append(s.Unsupported, "disk_percent")
	}

	if f, err := os.Open("/proc/net/dev"); err == nil {
		defer f.Close()
		var rxBytes, txBytes, rxPackets, txPackets uint64
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			idx := strings.Index(line, ":")
			if idx < 0 {
				continue
			}
			iface := strings.TrimSpace(line[:idx])
			if iface == "lo" {
				continue
			}
			fields := strings.Fields(line[idx+1:])
			if len(fields) < 10 {
				continue
			}
			rxB, _ := strconv.ParseUint(fields[0], 10, 64)
			rxP, _ := strconv.ParseUint(fields[1], 10, 64)
			txB, _ := strconv.ParseUint(fields[8], 10, 64)
			txP, _ := strconv.ParseUint(fields[9], 10, 64)
			rxBytes += rxB
			txBytes += txB
			rxPackets += rxP
			txPackets += txP
		}
		s.Metrics["network_rx_bytes"] = float64(rxBytes)
		s.Metrics["network_tx_bytes"] = float64(txBytes)
		s.Metrics["network_rx_packets"] = float64(rxPackets)
		s.Metrics["network_tx_packets"] = float64(txPackets)
	} else {
		s.Unsupported = append(s.Unsupported, "network_rx_bytes", "network_tx_bytes", "network_rx_packets", "network_tx_packets")
	}
	return nil
}
