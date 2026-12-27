package telegram

import (
	"errors"
	"testing"
	"time"
)

func TestParseDueSpringGap(t *testing.T) {
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, loc)
	for _, text := range []string{"28.03.2027 02:30", "28.03 02:30"} {
		if got, _, err := parseDue(text, now, loc); !errors.Is(err, errBadDate) {
			t.Errorf("%s: got %v, %v", text, got, err)
		}
	}
}

func TestParseDue(t *testing.T) {
	tbilisi, err := time.LoadLocation("Asia/Tbilisi")
	if err != nil {
		t.Fatal(err)
	}
	// 2026-12-06 15:00 in Tbilisi.
	now := time.Date(2026, 12, 6, 15, 0, 0, 0, tbilisi)
	at := func(y, mo, d, h, mi int) time.Time { return time.Date(y, time.Month(mo), d, h, mi, 0, 0, tbilisi) }

	tests := []struct {
		in         string
		wantAt     time.Time
		wantAllDay bool
		wantErr    error
	}{
		{"25.12", at(2026, 12, 25, 0, 0), true, nil},
		{"  25.12  ", at(2026, 12, 25, 0, 0), true, nil},
		{"6.12", at(2026, 12, 6, 0, 0), true, nil},             // today, all-day: still valid
		{"5.12", at(2027, 12, 5, 0, 0), true, nil},             // passed this year → next year
		{"25.12 14:30", at(2026, 12, 25, 14, 30), false, nil},  // date and time
		{"6.12 16:00", at(2026, 12, 6, 16, 0), false, nil},     // later today
		{"6.12 14:00", at(2027, 12, 6, 14, 0), false, nil},     // earlier today → next year
		{"10.01.2027", at(2027, 1, 10, 0, 0), true, nil},       // explicit year
		{"10.01.2027 9:05", at(2027, 1, 10, 9, 5), false, nil}, // explicit year and time
		{"29.02", at(2028, 2, 29, 0, 0), true, nil},            // next leap year
		{"01.01.2026", time.Time{}, false, errPastDate},
		{"31.02", time.Time{}, false, errBadDate},
		{"25.13", time.Time{}, false, errBadDate},
		{"25.12 24:00", time.Time{}, false, errBadDate},
		{"25.12 14:60", time.Time{}, false, errBadDate},
		{"завтра", time.Time{}, false, errBadDate},
		{"2026-12-25", time.Time{}, false, errBadDate},
		{"", time.Time{}, false, errBadDate},
	}
	for _, tt := range tests {
		gotAt, gotAllDay, err := parseDue(tt.in, now, tbilisi)
		if !errors.Is(err, tt.wantErr) {
			t.Errorf("parseDue(%q) error = %v, want %v", tt.in, err, tt.wantErr)
			continue
		}
		if !gotAt.Equal(tt.wantAt) || gotAllDay != tt.wantAllDay {
			t.Errorf("parseDue(%q) = %v, allDay=%v; want %v, allDay=%v", tt.in, gotAt, gotAllDay, tt.wantAt, tt.wantAllDay)
		}
	}
}
