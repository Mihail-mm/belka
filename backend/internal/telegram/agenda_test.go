package telegram

import (
	"strings"
	"testing"
	"time"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/rituals"
)

func (x *harness) agenda(kind string) Reply {
	x.t.Helper()
	r, err := x.h.agenda(x.t.Context(), tgUser, kind)
	if err != nil {
		x.t.Fatal(err)
	}
	return r
}

func TestMorningAgenda(t *testing.T) {
	x := newHarness(t) // now: Sunday 06.12.2026 15:00 in Asia/Tbilisi
	x.registered()
	tbilisi, _ := time.LoadLocation("Asia/Tbilisi")
	day := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, tbilisi) }
	x.gtd.put(gtd.ListCalendar, "standup", gtd.Entry{
		DueAt: day(6, 10, 0), ReadOnly: true, MeetingURL: "https://zoom.us/j/1", Location: "Room 4",
	})
	x.gtd.put(gtd.ListCalendar, "trip", gtd.Entry{DueAt: day(6, 0, 0), DueAllDay: true})
	x.gtd.put(gtd.ListCalendar, "dentist", gtd.Entry{DueAt: day(4, 14, 30)})
	x.gtd.put(gtd.ListCalendar, "old meeting", gtd.Entry{DueAt: day(5, 9, 0), ReadOnly: true})
	x.gtd.put(gtd.ListCalendar, "tomorrow's call", gtd.Entry{DueAt: day(7, 9, 0)})
	x.gtd.put(gtd.ListWaiting, "contract", gtd.Entry{WaitingFor: "Nino", WaitingSince: day(1, 0, 0), WaitingExpectedAt: day(5, 0, 0)})
	x.gtd.put(gtd.ListWaiting, "invoice", gtd.Entry{WaitingFor: "Gia", WaitingSince: day(1, 0, 0), WaitingExpectedAt: day(9, 0, 0)})

	r := x.agenda(rituals.KindMorning)

	want := strings.Join([]string{
		"☀️ Good morning! Today, Su 06.12:",
		"1. all day — trip",
		"2. 10:00 — 🎥 standup · 📍 Room 4",
		"",
		"⚠ Overdue:",
		"3. 04.12 14:30 — dentist",
		"",
		"⏳ Answers expected:",
		"• ⚠ contract — Nino, since 01.12, expected by 05.12",
	}, "\n")
	if r.Text != want {
		t.Fatalf("text:\n%s\nwant:\n%s", r.Text, want)
	}
	if call := r.Keyboard[0][0]; call.Text != "🎥 2" || call.URL != "https://zoom.us/j/1" {
		t.Fatalf("keyboard = %v, want the call of entry 2", r.Keyboard)
	}
}

func TestMorningAgendaEmpty(t *testing.T) {
	x := newHarness(t)
	x.registered()
	r := x.agenda(rituals.KindMorning)
	if r.Text != "☀️ Good morning! Today, Su 06.12:\nNothing in the calendar today." || buttonData(r, "📝 Choose today's tasks") != "td:P" {
		t.Fatalf("reply = %+v", r)
	}
}

func TestEveningAgenda(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	tbilisi, _ := time.LoadLocation("Asia/Tbilisi")
	report := x.gtd.put(gtd.ListNext, "report", gtd.Entry{})
	if err := x.gtd.Complete(t.Context(), u.ID, report); err != nil {
		t.Fatal(err)
	}
	x.gtd.put(gtd.ListCalendar, "standup", gtd.Entry{
		DueAt: time.Date(2026, 12, 7, 10, 0, 0, 0, tbilisi), MeetingURL: "https://meet.google.com/abc",
	})
	x.gtd.put(gtd.ListCalendar, "later", gtd.Entry{DueAt: time.Date(2026, 12, 8, 10, 0, 0, 0, tbilisi)})

	r := x.agenda(rituals.KindEvening)

	want := strings.Join([]string{
		"🌙 The day in review",
		"✓ Done today: 1",
		"• report",
		"",
		"📅 Tomorrow, Mo 07.12:",
		"1. 10:00 — 🎥 standup",
	}, "\n")
	if r.Text != want {
		t.Fatalf("text:\n%s\nwant:\n%s", r.Text, want)
	}
	if call := r.Keyboard[0][0]; call.Text != "🎥 1" || call.URL != "https://meet.google.com/abc" {
		t.Fatalf("keyboard = %v", r.Keyboard)
	}
}

func TestEveningAgendaEmpty(t *testing.T) {
	x := newHarness(t)
	x.registered()
	r := x.agenda(rituals.KindEvening)
	if r.Text != "🌙 The day in review\nNothing was marked done today.\n\n📅 Tomorrow, Mo 07.12:\nNothing in the calendar tomorrow." {
		t.Fatalf("text = %q", r.Text)
	}
}
