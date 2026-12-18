package telegram

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/rituals"
)

// DayPlan returns the day's calendar items by time, then the chosen next actions;
// the real queries are tested against Postgres.
func (f *fakeGTD) DayPlan(_ context.Context, _ uuid.UUID, day gtd.Day, _ time.Time) ([]gtd.PlanItem, error) {
	var calendar []*fakeItem
	for _, it := range f.items {
		if it.List == gtd.ListCalendar && !it.entry.DueAt.Before(day.From) && it.entry.DueAt.Before(day.To) {
			calendar = append(calendar, it)
		}
	}
	slices.SortFunc(calendar, func(a, b *fakeItem) int { return a.entry.DueAt.Compare(b.entry.DueAt) })
	for _, id := range f.plan[day.Date] {
		calendar = append(calendar, f.items[id])
	}
	plan := make([]gtd.PlanItem, 0, len(calendar))
	for _, it := range calendar {
		plan = append(plan, gtd.PlanItem{
			ID: it.ID, Content: it.Content, List: it.List, DueAt: it.entry.DueAt, DueAllDay: it.entry.DueAllDay,
			MeetingURL: it.entry.MeetingURL, ReadOnly: it.entry.ReadOnly, Done: it.Done,
			Spent: f.spent[it.ID], Running: f.running == it.ID,
		})
	}
	return plan, nil
}

func (f *fakeGTD) TogglePlan(_ context.Context, _ uuid.UUID, itemID uuid.UUID, day gtd.Day) (bool, error) {
	if i := slices.Index(f.plan[day.Date], itemID); i >= 0 {
		f.plan[day.Date] = slices.Delete(f.plan[day.Date], i, i+1)
		return false, nil
	}
	it, ok := f.items[itemID]
	if !ok || it.Done || it.List != gtd.ListNext {
		return false, gtd.ErrNotOpen
	}
	f.plan[day.Date] = append(f.plan[day.Date], itemID)
	return true, nil
}

func (f *fakeGTD) StartTimer(_ context.Context, _ uuid.UUID, itemID uuid.UUID, _ gtd.Day) error {
	it, ok := f.items[itemID]
	if !ok || it.Done {
		return gtd.ErrNotOpen
	}
	f.running, f.runningSince = itemID, time.Date(2026, 12, 6, 10, 30, 0, 0, time.UTC) // 30 minutes before the harness's now
	return nil
}

func (f *fakeGTD) StopTimer(context.Context, uuid.UUID) (bool, error) {
	stopped := f.running != uuid.Nil
	f.running = uuid.Nil
	return stopped, nil
}

func (f *fakeGTD) RunningTimer(context.Context, uuid.UUID) (gtd.Timer, bool, error) {
	if f.running == uuid.Nil {
		return gtd.Timer{}, false, nil
	}
	return gtd.Timer{ItemID: f.running, Content: f.items[f.running].Content, StartedAt: f.runningSince}, true, nil
}

func (f *fakeGTD) LogTime(_ context.Context, _ uuid.UUID, itemID uuid.UUID, _ gtd.Day, spent time.Duration) error {
	if _, ok := f.items[itemID]; !ok {
		return gtd.ErrNotFound
	}
	f.spent[itemID] += spent
	return nil
}

// DoneOn returns every completed item, whenever it was completed.
func (f *fakeGTD) DoneOn(context.Context, uuid.UUID, gtd.Day) ([]gtd.DoneItem, error) {
	var done []*fakeItem
	for _, it := range f.items {
		if it.Done {
			done = append(done, it)
		}
	}
	slices.SortFunc(done, func(a, b *fakeItem) int { return a.created - b.created })
	items := make([]gtd.DoneItem, 0, len(done))
	for _, it := range done {
		items = append(items, gtd.DoneItem{ID: it.ID, Content: it.Content, Spent: f.spent[it.ID]})
	}
	return items, nil
}

func (f *fakeGTD) TimeOn(context.Context, uuid.UUID, gtd.Day, time.Time) (time.Duration, error) {
	var total time.Duration
	for _, d := range f.spent {
		total += d
	}
	return total, nil
}

func (x *harness) todayCmd() Reply { return last(x.must(x.h.Today(x.t.Context(), tgUser))) }

func buttonData(r Reply, label string) string {
	for _, row := range r.Keyboard {
		for _, b := range row {
			if b.Text == label {
				return b.Data
			}
		}
	}
	return ""
}

func TestTodayPlanAndTimer(t *testing.T) {
	x := newHarness(t) // now: Sunday 06.12.2026 15:00 in Asia/Tbilisi
	x.registered()
	tbilisi, _ := time.LoadLocation("Asia/Tbilisi")
	x.gtd.put(gtd.ListCalendar, "standup", gtd.Entry{DueAt: time.Date(2026, 12, 6, 10, 0, 0, 0, tbilisi), ReadOnly: true, MeetingURL: "https://zoom.us/j/1"})
	report := x.gtd.put(gtd.ListNext, "report", gtd.Entry{ContextName: "Work"})
	x.gtd.put(gtd.ListNext, "call bank", gtd.Entry{ContextName: "Calls"})

	r := x.todayCmd()
	wantText(t, r, "📋 Today, Su 06.12\n1. ☐ 10:00 — standup")
	if hasButton(r, "✓ 1") || !hasButton(r, "▶ 1") || !hasButton(r, "🎥 1") {
		t.Fatalf("keyboard = %v, want ▶ and 🎥 for the read-only event, no ✓", r.Keyboard)
	}

	// Choose a next action for the day.
	picker := x.press(r, "📝 Choose tasks").Replace
	wantText(t, *picker, "1. ☐ report")
	picker = x.press(*picker, "☐ 1").Replace
	wantText(t, *picker, "1. ☑ report")
	r = *x.press(*picker, "Done →").Replace
	wantText(t, r, "2. ☐ report")

	// The timer: start, then stop.
	r = *x.press(r, "▶ 2").Replace
	wantText(t, r, "2. ⏱ report")
	wantText(t, r, "⏱ Running: report — 30 min")
	if x.gtd.running != report || !hasButton(r, "⏹ Stop") || hasButton(r, "▶ 2") {
		t.Fatalf("running = %v, keyboard = %v", x.gtd.running, r.Keyboard)
	}
	r = *x.press(r, "⏹ Stop").Replace
	wantText(t, r, "⏹ Logged: report")
	if x.gtd.running != uuid.Nil {
		t.Fatal("the timer still runs")
	}

	// Completing a planned item.
	r = *x.press(r, "✓ 2").Replace
	wantText(t, r, "2. ✓ report")
}

func TestLogTimeAfterwards(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	for _, content := range []string{"report", "invoice", "email"} {
		id := x.gtd.put(gtd.ListNext, content, gtd.Entry{})
		if err := x.gtd.Complete(t.Context(), u.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	evening := x.agenda(rituals.KindEvening)
	wantText(t, evening, "✓ Done today: 3")
	start := buttonData(evening, "⏱ Log time")
	if start == "" {
		t.Fatalf("keyboard = %v, want the log time button", evening.Keyboard)
	}

	ask := last(x.must(x.h.Callback(t.Context(), tgUser, start)))
	wantText(t, ask, "How long did “report” take?")
	ask = *x.press(ask, "1 h 30 min").Replace
	wantText(t, ask, "How long did “invoice” take?")
	ask = *x.press(ask, "Skip").Replace
	wantText(t, ask, "How long did “email” take?")
	ask = *x.press(ask, "15 min").Replace
	wantText(t, ask, "✓ Time logged. Today: 1 h 45 min.")

	evening = x.agenda(rituals.KindEvening)
	for _, line := range []string{"• report · 1 h 30 min", "• invoice\n", "• email · 15 min", "⏱ Time today: 1 h 45 min"} {
		wantText(t, evening, line)
	}
}

func TestEveningPlanReview(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	tbilisi, _ := time.LoadLocation("Asia/Tbilisi")
	day := gtd.LocalDay(x.h.now(), tbilisi)
	done := x.gtd.put(gtd.ListNext, "report", gtd.Entry{})
	open := x.gtd.put(gtd.ListNext, "call bank", gtd.Entry{})
	x.gtd.put(gtd.ListCalendar, "team sync", gtd.Entry{DueAt: time.Date(2026, 12, 6, 12, 0, 0, 0, tbilisi), ReadOnly: true})
	x.gtd.plan[day.Date] = []uuid.UUID{done, open}
	if err := x.gtd.Complete(t.Context(), u.ID, done); err != nil {
		t.Fatal(err)
	}
	x.gtd.running, x.gtd.runningSince = open, time.Date(2026, 12, 6, 11, 0, 0, 0, time.UTC)

	r := x.agenda(rituals.KindEvening)

	want := strings.Join([]string{
		"🌙 The day in review",
		"📋 Plan: 1 of 2 done",
		"⏱ call bank",
		"",
		"✓ Done today: 1",
		"• report",
		"⏱ The timer is still running: call bank (since 15:00). Stop it in /today.",
	}, "\n")
	wantText(t, r, want)
}
