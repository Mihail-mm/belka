package gtd

import (
	"testing"
	"time"
)

func TestMidnightGap(t *testing.T) {
	loc, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Fatal(err)
	}
	due := time.Date(2027, 9, 4, 0, 0, 0, 0, loc)
	next := nextOccurrence(due, due, due, "daily", 0)
	if want := time.Date(2027, 9, 5, 1, 0, 0, 0, loc); !next.Equal(want) {
		t.Fatalf("got %v, want %v", next, want)
	}
	if got := nextOccurrence(next, next, due, "daily", 0); !got.Equal(time.Date(2027, 9, 6, 0, 0, 0, 0, loc)) {
		t.Fatalf("midnight not restored: %v", got)
	}
}

func TestRepeatedHour(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	due := time.Date(2027, 10, 31, 0, 30, 0, 0, time.UTC).In(loc)
	for rule, want := range map[string]time.Time{
		"daily":   time.Date(2027, 11, 1, 2, 30, 0, 0, loc),
		"weekly":  time.Date(2027, 11, 7, 2, 30, 0, 0, loc),
		"monthly": time.Date(2027, 11, 30, 2, 30, 0, 0, loc),
	} {
		if got := nextOccurrence(due, due, due, rule, 31); !got.Equal(want) {
			t.Errorf("%s: got %v, want %v", rule, got, want)
		}
	}
}

func TestWeeklySpringGap(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	due := time.Date(2026, 3, 1, 2, 30, 0, 0, loc)
	gap := nextOccurrence(due, due, due, "weekly", 0)
	if want := time.Date(2026, 3, 8, 3, 30, 0, 0, loc); !gap.Equal(want) {
		t.Fatalf("got %v, want %v", gap, want)
	}
	next := nextOccurrence(gap, gap, due, "weekly", 0)
	if want := time.Date(2026, 3, 15, 2, 30, 0, 0, loc); !next.Equal(want) {
		t.Fatalf("got %v, want %v", next, want)
	}
}

func TestNextOccurrence(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	at := func(y int, m time.Month, d, h int) time.Time { return time.Date(y, m, d, h, 0, 0, 0, berlin) }
	cases := []struct {
		name      string
		due, done time.Time
		rule      string
		anchor    int
		want      time.Time
	}{
		{"daily, done early", at(2026, 3, 28, 9), at(2026, 3, 28, 8), "daily", 0, at(2026, 3, 29, 9)},
		{"daily keeps the hour over DST", at(2026, 3, 28, 9), at(2026, 3, 28, 10), "daily", 0, at(2026, 3, 29, 9)},
		{"daily, done days late", at(2026, 3, 20, 9), at(2026, 3, 28, 10), "daily", 0, at(2026, 3, 29, 9)},
		{"daily all day", at(2026, 12, 19, 0), at(2026, 12, 19, 15), "daily", 0, at(2026, 12, 20, 0)},
		{"weekly, done early", at(2026, 12, 21, 9), at(2026, 12, 19, 10), "weekly", 0, at(2026, 12, 28, 9)},
		{"weekly, done late after the hour", at(2026, 12, 7, 9), at(2026, 12, 21, 10), "weekly", 0, at(2026, 12, 28, 9)},
		{"weekly, done late before the hour", at(2026, 12, 7, 9), at(2026, 12, 21, 8), "weekly", 0, at(2026, 12, 21, 9)},
		{"monthly from Jan 31 to Feb 28", at(2027, 1, 31, 9), at(2027, 1, 30, 9), "monthly", 31, at(2027, 2, 28, 9)},
		{"monthly back to the 31st", at(2027, 2, 28, 9), at(2027, 2, 28, 10), "monthly", 31, at(2027, 3, 31, 9)},
		{"monthly over the new year", at(2026, 12, 15, 0), at(2026, 12, 19, 10), "monthly", 15, at(2027, 1, 15, 0)},
		{"monthly, done months late", at(2026, 10, 15, 9), at(2026, 12, 19, 10), "monthly", 15, at(2027, 1, 15, 9)},
	}
	for _, c := range cases {
		if got := nextOccurrence(c.due, c.done, c.due, c.rule, c.anchor); !got.Equal(c.want) {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}
