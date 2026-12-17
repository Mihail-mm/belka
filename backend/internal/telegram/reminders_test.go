package telegram

import (
	"fmt"
	"testing"
	"time"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/rituals"
	"github.com/Mihail-mm/belka/backend/internal/scheduler"
)

func TestReminderMessageInTheUsersLanguageAndTimezone(t *testing.T) {
	r := scheduler.Reminder{
		Locale: i18n.RU, Timezone: "Asia/Tbilisi", ItemContent: "стоматолог",
		DueAt: time.Date(2026, 12, 25, 10, 30, 0, 0, time.UTC), // 14:30 in Tbilisi
	}
	r.Kind = scheduler.KindItemDue
	msg, err := notificationText(r, time.Date(2026, 12, 25, 10, 30, 0, 0, time.UTC))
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

func TestDailyNudgeStartsClarifying(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	x.capture(u, "call mom")

	msg, err := notificationText(scheduler.Reminder{Kind: rituals.KindDaily, Locale: i18n.EN, InboxCount: 1}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	wantText(t, msg, fmt.Sprintf(i18n.T(i18n.EN, i18n.DailyNudge), 1))

	r := x.press(msg, i18n.T(i18n.EN, i18n.ProcessButton))
	wantText(t, last(r), "call mom") // the first Inbox item, as after /inbox
	if r.Replace != nil {
		t.Fatal("the nudge was replaced; it should stay")
	}
}

func TestEmptyInboxNudgeHasNoButtons(t *testing.T) {
	for _, c := range []struct {
		r    scheduler.Reminder
		want i18n.Key
	}{
		{scheduler.Reminder{Kind: rituals.KindDaily, Locale: i18n.RU}, i18n.DailyNudgeEmpty},
	} {
		msg, err := notificationText(c.r, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if msg.Text != i18n.T(i18n.RU, c.want) || len(msg.Keyboard) != 0 {
			t.Errorf("%s: %+v, want %q without buttons", c.r.Kind, msg, i18n.T(i18n.RU, c.want))
		}
	}
	if _, err := notificationText(scheduler.Reminder{Kind: "no_such_kind"}, time.Now()); err == nil {
		t.Error("an unknown kind is rendered")
	}
}

func TestUnblockedResumesARegisteredUser(t *testing.T) {
	x := newHarness(t)
	if err := x.h.Unblocked(t.Context(), tgUser); err != nil || len(x.ids.unblocked) != 0 {
		t.Fatalf("unregistered: err %v, unblocked %v; want nothing", err, x.ids.unblocked)
	}
	u := x.registered()
	if err := x.h.Unblocked(t.Context(), tgUser); err != nil {
		t.Fatal(err)
	}
	if len(x.ids.unblocked) != 1 || x.ids.unblocked[0] != u.ID {
		t.Fatalf("unblocked = %v, want [%v]", x.ids.unblocked, u.ID)
	}
}

func TestReminderOfReadOnlyEventHasNoButton(t *testing.T) {
	msg, err := reminderMessage(scheduler.Reminder{
		Kind: scheduler.KindItemDue, Locale: i18n.EN, Timezone: "Asia/Tbilisi", ItemContent: "standup",
		DueAt: time.Date(2026, 12, 25, 10, 30, 0, 0, time.UTC), ReadOnly: true,
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	wantText(t, msg, "standup")
	if len(msg.Keyboard) != 0 {
		t.Fatalf("keyboard = %v, want none for a read-only event", msg.Keyboard)
	}
}

func TestReminderShowsTheEventsPlaceAndCall(t *testing.T) {
	msg, err := reminderMessage(scheduler.Reminder{
		Kind: scheduler.KindItemDue, Locale: i18n.RU, Timezone: "Asia/Tbilisi", ItemContent: "standup",
		DueAt:      time.Date(2026, 12, 25, 10, 30, 0, 0, time.UTC),
		MeetingURL: "https://zoom.us/j/1", Location: "Room 4",
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	wantText(t, msg, "\n📍 Room 4")
	if len(msg.Keyboard) != 2 {
		t.Fatalf("keyboard = %v, want the call and the done button", msg.Keyboard)
	}
	if call := msg.Keyboard[0][0]; call.Text != "🎥 Подключиться" || call.URL != "https://zoom.us/j/1" {
		t.Fatalf("call button = %+v", call)
	}
	if done := msg.Keyboard[1][0]; done.Data == "" {
		t.Fatalf("done button = %+v", done)
	}
}
