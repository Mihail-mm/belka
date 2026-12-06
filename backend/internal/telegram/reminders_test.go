package telegram

import (
	"fmt"
	"testing"
	"time"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/scheduler"
)

func TestReminderMessageInTheUsersLanguageAndTimezone(t *testing.T) {
	r := scheduler.Reminder{
		Locale: i18n.RU, Timezone: "Asia/Tbilisi", ItemContent: "стоматолог",
		DueAt: time.Date(2026, 12, 25, 10, 30, 0, 0, time.UTC), // 14:30 in Tbilisi
	}
	msg, err := reminderMessage(r, time.Date(2026, 12, 25, 10, 30, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf(i18n.T(i18n.RU, i18n.ReminderDue), "25.12 14:30", "стоматолог"); msg.Text != want {
		t.Fatalf("text = %q, want %q", msg.Text, want)
	}

	r.DueAllDay = true
	r.DueAt = time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC) // midnight 25.12 in Tbilisi
	msg, err = reminderMessage(r, r.DueAt)
	if err != nil {
		t.Fatal(err)
	}
	wantText(t, msg, "25.12 — стоматолог")
}

func TestReminderDoneButtonCompletesTheItem(t *testing.T) {
	x := newHarness(t)
	x.registered()
	id := x.gtd.put(gtd.ListCalendar, "dentist", gtd.Entry{DueAt: time.Date(2026, 12, 25, 10, 30, 0, 0, time.UTC)})
	msg, err := reminderMessage(scheduler.Reminder{
		Locale: i18n.EN, Timezone: "Asia/Tbilisi", ItemID: id, ItemContent: "dentist",
		DueAt: time.Date(2026, 12, 25, 10, 30, 0, 0, time.UTC),
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	assertCallbackData(t, Response{Send: []Reply{msg}})

	r := x.press(msg, i18n.T(i18n.EN, i18n.DoneButton))

	if !x.gtd.items[id].Done {
		t.Fatal("the reminder's button did not complete the item")
	}
	wantText(t, *r.Replace, fmt.Sprintf(i18n.T(i18n.EN, i18n.Completed), "dentist"))
}
