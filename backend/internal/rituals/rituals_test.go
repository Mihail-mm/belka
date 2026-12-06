package rituals

import (
	"testing"
	"time"
)

func load(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestParseClock(t *testing.T) {
	for in, want := range map[string]Clock{"21:30": {21, 30}, "9:05": {9, 5}, "00:00": {0, 0}, "23:59": {23, 59}} {
		got, err := ParseClock(in)
		if err != nil || got != want {
			t.Errorf("ParseClock(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "21", "24:00", "12:60", "21.30", "21:5", "в 21:00", "123:00"} {
		if _, err := ParseClock(in); err == nil {
			t.Errorf("ParseClock(%q): expected an error", in)
		}
	}
	if s := (Clock{9, 5}).String(); s != "09:05" {
		t.Errorf("String() = %q", s)
	}
}

func TestNextDaily(t *testing.T) {
	tbilisi := load(t, "Asia/Tbilisi")
	at := Clock{21, 0}
	cases := []struct{ now, want time.Time }{
		{time.Date(2026, 12, 6, 15, 0, 0, 0, tbilisi), time.Date(2026, 12, 6, 21, 0, 0, 0, tbilisi)}, // later today
		{time.Date(2026, 12, 6, 21, 0, 0, 0, tbilisi), time.Date(2026, 12, 7, 21, 0, 0, 0, tbilisi)}, // just fired
		{time.Date(2026, 12, 31, 22, 0, 0, 0, tbilisi), time.Date(2027, 1, 1, 21, 0, 0, 0, tbilisi)}, // next year
		// The local day counts, not the UTC one: 01:00 in Tbilisi is still the previous day in UTC.
		{time.Date(2026, 12, 7, 1, 0, 0, 0, tbilisi).UTC(), time.Date(2026, 12, 7, 21, 0, 0, 0, tbilisi)},
	}
	for _, c := range cases {
		if got := NextDaily(c.now, tbilisi, at); !got.Equal(c.want) {
			t.Errorf("NextDaily(%v) = %v, want %v", c.now, got.In(tbilisi), c.want)
		}
	}
}

func TestNextDailyKeepsLocalTimeAcrossDST(t *testing.T) {
	berlin := load(t, "Europe/Berlin")
	// Clocks go forward on 28.03.2027: 21:00 is 20:00 UTC before and 19:00 UTC after.
	now := time.Date(2027, 3, 27, 22, 0, 0, 0, berlin)
	got := NextDaily(now, berlin, Clock{21, 0})
	if want := time.Date(2027, 3, 28, 19, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("NextDaily = %v, want %v", got.UTC(), want)
	}
}

func TestNextWeekly(t *testing.T) {
	tbilisi := load(t, "Asia/Tbilisi")
	at := Clock{18, 0}
	sunday := time.Date(2026, 12, 6, 15, 0, 0, 0, tbilisi) // 06.12.2026 is a Sunday
	cases := []struct {
		now  time.Time
		day  time.Weekday
		want time.Time
	}{
		{sunday, time.Sunday, time.Date(2026, 12, 6, 18, 0, 0, 0, tbilisi)},                                             // later today
		{sunday.Add(3 * time.Hour), time.Sunday, time.Date(2026, 12, 13, 18, 0, 0, 0, tbilisi)},                         // just fired
		{sunday, time.Monday, time.Date(2026, 12, 7, 18, 0, 0, 0, tbilisi)},                                             // tomorrow
		{sunday, time.Saturday, time.Date(2026, 12, 12, 18, 0, 0, 0, tbilisi)},                                          // end of week
		{time.Date(2026, 12, 7, 1, 0, 0, 0, tbilisi).UTC(), time.Sunday, time.Date(2026, 12, 13, 18, 0, 0, 0, tbilisi)}, // Monday locally
	}
	for _, c := range cases {
		if got := NextWeekly(c.now, tbilisi, c.day, at); !got.Equal(c.want) {
			t.Errorf("NextWeekly(%v, %v) = %v, want %v", c.now, c.day, got.In(tbilisi), c.want)
		}
	}
}
