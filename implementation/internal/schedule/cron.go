// Package schedule implements a small bounded five-field cron parser used by
// M9 scheduled maintenance jobs. It supports *, */n, ranges and comma lists.
package schedule

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata"
)

type Spec struct {
	minute, hour, dom, month, dow [64]bool
	domRestricted, dowRestricted  bool
}

func parseField(field string, min, max int, allowSeven bool) ([64]bool, bool, error) {
	var set [64]bool
	if field == "" {
		return set, false, errors.New("empty cron field")
	}
	restricted := field != "*"
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return set, false, errors.New("empty cron list item")
		}
		step := 1
		if idx := strings.Index(part, "/"); idx >= 0 {
			rawStep := part[idx+1:]
			v, err := strconv.Atoi(rawStep)
			if err != nil || v < 1 || v > 60 {
				return set, false, errors.New("invalid cron step")
			}
			step = v
			part = part[:idx]
		}
		var start, end int
		if part == "*" {
			start, end = min, max
		} else if strings.Contains(part, "-") {
			bounds := strings.SplitN(part, "-", 2)
			a, err1 := strconv.Atoi(bounds[0])
			b, err2 := strconv.Atoi(bounds[1])
			if err1 != nil || err2 != nil || a > b {
				return set, false, errors.New("invalid cron range")
			}
			start, end = a, b
		} else {
			v, err := strconv.Atoi(part)
			if err != nil {
				return set, false, errors.New("invalid cron value")
			}
			start, end = v, v
		}
		if start < min || end > max || (allowSeven && start == 7) {
			if !(allowSeven && start == 7 && end == 7) {
				return set, false, fmt.Errorf("cron value out of range %d-%d", min, max)
			}
		}
		for v := start; v <= end; v += step {
			value := v
			if allowSeven && value == 7 {
				value = 0
			}
			set[value] = true
		}
	}
	return set, restricted, nil
}

// Parse validates a five-field cron expression.
func Parse(expr string) (Spec, error) {
	var spec Spec
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return spec, errors.New("cron must have five fields: minute hour day-of-month month day-of-week")
	}
	var err error
	if spec.minute, _, err = parseField(fields[0], 0, 59, false); err != nil {
		return spec, fmt.Errorf("minute: %w", err)
	}
	if spec.hour, _, err = parseField(fields[1], 0, 23, false); err != nil {
		return spec, fmt.Errorf("hour: %w", err)
	}
	if spec.dom, spec.domRestricted, err = parseField(fields[2], 1, 31, false); err != nil {
		return spec, fmt.Errorf("day-of-month: %w", err)
	}
	if spec.month, _, err = parseField(fields[3], 1, 12, false); err != nil {
		return spec, fmt.Errorf("month: %w", err)
	}
	if spec.dow, spec.dowRestricted, err = parseField(fields[4], 0, 6, true); err != nil {
		return spec, fmt.Errorf("day-of-week: %w", err)
	}
	return spec, nil
}

// Next returns the next scheduled time strictly after from in the location.
func Next(expr string, loc *time.Location, from time.Time) (time.Time, error) {
	spec, err := Parse(expr)
	if err != nil {
		return time.Time{}, err
	}
	if loc == nil {
		loc = time.UTC
	}
	t := from.In(loc).Truncate(time.Minute).Add(time.Minute)
	limit := t.AddDate(2, 0, 0)
	for t.Before(limit) {
		if !spec.month[int(t.Month())] {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, loc)
			continue
		}
		domMatch := spec.dom[t.Day()]
		dowMatch := spec.dow[int(t.Weekday())]
		dayMatch := false
		switch {
		case spec.domRestricted && spec.dowRestricted:
			dayMatch = domMatch || dowMatch
		case spec.domRestricted:
			dayMatch = domMatch
		case spec.dowRestricted:
			dayMatch = dowMatch
		default:
			dayMatch = true
		}
		if !dayMatch {
			t = t.AddDate(0, 0, 1)
			t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
			continue
		}
		if !spec.hour[t.Hour()] {
			t = t.Add(time.Hour).Truncate(time.Hour)
			continue
		}
		if !spec.minute[t.Minute()] {
			t = t.Add(time.Minute)
			continue
		}
		return t, nil
	}
	return time.Time{}, errors.New("cron expression has no occurrence within two years")
}

// ValidateTimezone validates an IANA timezone name (empty defaults to UTC).
func ValidateTimezone(tz string) (*time.Location, error) {
	tz = strings.TrimSpace(tz)
	if tz == "" || strings.EqualFold(tz, "UTC") {
		return time.UTC, nil
	}
	if len(tz) > 64 || strings.ContainsAny(tz, " \t\r\n/../") && strings.Contains(tz, "..") {
		return nil, errors.New("invalid timezone")
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, errors.New("invalid timezone")
	}
	return loc, nil
}
