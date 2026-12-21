package schedule

import (
	"testing"
	"time"
)

func TestParseAndNext(t *testing.T) {
	loc := time.UTC
	base := time.Date(2026, 12, 21, 12, 3, 0, 0, time.UTC)
	next, err := Next("*/5 * * * *", loc, base)
	if err != nil {
		t.Fatalf("next */5: %v", err)
	}
	if !next.Equal(time.Date(2026, 12, 21, 12, 5, 0, 0, time.UTC)) {
		t.Fatalf("next=%v", next)
	}
	next, err = Next("0 2 * * *", loc, base)
	if err != nil {
		t.Fatalf("next daily: %v", err)
	}
	if !next.Equal(time.Date(2026, 12, 22, 2, 0, 0, 0, time.UTC)) {
		t.Fatalf("daily next=%v", next)
	}
	next, err = Next("30 1 1 1 *", loc, base)
	if err != nil {
		t.Fatalf("next yearly: %v", err)
	}
	if !next.Equal(time.Date(2027, 1, 1, 1, 30, 0, 0, time.UTC)) {
		t.Fatalf("yearly next=%v", next)
	}
	for _, expr := range []string{"", "* * * *", "60 * * * *", "* 24 * * *", "* * 0 * *", "*/0 * * * *", "bad * * * *"} {
		if _, err := Parse(expr); err == nil {
			t.Fatalf("invalid cron %q accepted", expr)
		}
	}
}

func TestTimezoneAndWeekday(t *testing.T) {
	loc, err := ValidateTimezone("America/New_York")
	if err != nil {
		t.Fatalf("timezone: %v", err)
	}
	base := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	next, err := Next("0 9 * * 1", loc, base)
	if err != nil {
		t.Fatalf("weekday next: %v", err)
	}
	if next.Weekday() != time.Monday || next.Hour() != 9 {
		t.Fatalf("weekday next=%v", next)
	}
	if _, err := ValidateTimezone("Not/AZone"); err == nil {
		t.Fatal("invalid timezone accepted")
	}
}
