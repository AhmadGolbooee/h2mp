package domain

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// MaxHoppingPorts is the maximum number of distinct ports a hopping port set
// may contain. It matches the historical single-range bound (4096) and keeps
// client-side expansion (sing-box/Mihomo/Xray expand port lists) bounded.
const MaxHoppingPorts = 4096

// MaxPortSetTokens bounds the number of comma-separated tokens accepted in a
// single port set to keep request/parser work bounded.
const MaxPortSetTokens = 512

// PortInterval is one inclusive UDP port interval.
type PortInterval struct {
	Start int
	End   int
}

// ParsePortSet parses a comma-separated set of individual ports and/or
// inclusive ranges (for example "443,8443,2053-2096"). It validates bounds and
// reverses, eliminates duplicates/overlaps, merges adjacent intervals, sorts
// ascending, and returns the normalized canonical set.
func ParsePortSet(raw string) ([]PortInterval, error) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 4096 {
		return nil, ValidationError("port_set", "must be a non-empty list of UDP ports/ranges up to 4096 characters")
	}
	tokens := strings.Split(s, ",")
	if len(tokens) > MaxPortSetTokens {
		return nil, ValidationError("port_set", "may contain at most %d comma-separated tokens", MaxPortSetTokens)
	}
	intervals := make([]PortInterval, 0, len(tokens))
	for _, rawToken := range tokens {
		token := strings.TrimSpace(rawToken)
		if token == "" {
			return nil, ValidationError("port_set", "contains an empty token")
		}
		var start, end int
		var err error
		if strings.Contains(token, "-") {
			parts := strings.Split(token, "-")
			if len(parts) != 2 {
				return nil, ValidationError("port_set", "invalid range %q", token)
			}
			start, err = parsePortToken(parts[0])
			if err != nil {
				return nil, ValidationError("port_set", "invalid range start in %q", token)
			}
			end, err = parsePortToken(parts[1])
			if err != nil {
				return nil, ValidationError("port_set", "invalid range end in %q", token)
			}
			if start > end {
				return nil, ValidationError("port_set", "range start must not exceed range end in %q", token)
			}
		} else {
			port, parseErr := parsePortToken(token)
			if parseErr != nil {
				return nil, ValidationError("port_set", "invalid port %q", token)
			}
			start, end = port, port
		}
		intervals = append(intervals, PortInterval{Start: start, End: end})
	}
	normalized := normalizePortIntervals(intervals)
	if PortSetCount(normalized) > MaxHoppingPorts {
		return nil, ValidationError("port_set", "may contain at most %d ports", MaxHoppingPorts)
	}
	if len(normalized) == 0 {
		return nil, ValidationError("port_set", "must contain at least one port")
	}
	return normalized, nil
}

func parsePortToken(token string) (int, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return 0, fmt.Errorf("empty port")
	}
	for _, ch := range token {
		if ch < '0' || ch > '9' {
			return 0, fmt.Errorf("non-digit")
		}
	}
	value, err := strconv.Atoi(token)
	if err != nil || value < 1 || value > 65535 {
		return 0, fmt.Errorf("out of range")
	}
	return value, nil
}

func normalizePortIntervals(intervals []PortInterval) []PortInterval {
	if len(intervals) == 0 {
		return nil
	}
	sorted := append([]PortInterval(nil), intervals...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Start == sorted[j].Start {
			return sorted[i].End < sorted[j].End
		}
		return sorted[i].Start < sorted[j].Start
	})
	out := []PortInterval{sorted[0]}
	for _, current := range sorted[1:] {
		last := &out[len(out)-1]
		if current.Start <= last.End+1 {
			if current.End > last.End {
				last.End = current.End
			}
		} else {
			out = append(out, current)
		}
	}
	return out
}

// FormatPortSet returns the canonical comma-separated representation:
// individual ports use "N" and multi-port intervals use "start-end".
func FormatPortSet(intervals []PortInterval) string {
	normalized := normalizePortIntervals(intervals)
	parts := make([]string, 0, len(normalized))
	for _, interval := range normalized {
		if interval.Start == interval.End {
			parts = append(parts, strconv.Itoa(interval.Start))
		} else {
			parts = append(parts, strconv.Itoa(interval.Start)+"-"+strconv.Itoa(interval.End))
		}
	}
	return strings.Join(parts, ",")
}

// PortSetCount returns the number of distinct ports in intervals.
func PortSetCount(intervals []PortInterval) int {
	total := 0
	for _, interval := range intervals {
		if interval.End >= interval.Start {
			total += interval.End - interval.Start + 1
		}
	}
	return total
}

// PortSetContains reports whether port is in intervals.
func PortSetContains(intervals []PortInterval, port int) bool {
	for _, interval := range intervals {
		if port >= interval.Start && port <= interval.End {
			return true
		}
	}
	return false
}

// SubtractPort removes one port from the set, splitting an interval if needed.
func SubtractPort(intervals []PortInterval, port int) []PortInterval {
	out := make([]PortInterval, 0, len(intervals)+1)
	for _, interval := range intervals {
		if port < interval.Start || port > interval.End {
			out = append(out, interval)
			continue
		}
		if interval.Start < port {
			out = append(out, PortInterval{Start: interval.Start, End: port - 1})
		}
		if port < interval.End {
			out = append(out, PortInterval{Start: port + 1, End: interval.End})
		}
	}
	return out
}

// PortSetFromRange builds a canonical single-range port set.
func PortSetFromRange(start, end int) string {
	if start == end {
		return strconv.Itoa(start)
	}
	return strconv.Itoa(start) + "-" + strconv.Itoa(end)
}
