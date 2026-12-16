package telegram

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
	"github.com/Mihail-mm/belka/backend/internal/scheduler"
)

// askExpected clarifies a new item of u as waiting for who and returns the expected date question.
func (x *harness) askExpected(u identity.User, content, who string) (uuid.UUID, Reply) {
	x.t.Helper()
	id := x.capture(u, content)
	r := x.inbox()
	r = x.press(last(r), en(i18n.Yes)) // actionable
	x.press(last(r), en(i18n.No))      // not mine → "who?"
	return id, last(x.answer(who))
}

// tbilisiDay returns the local midnight of a day of December 2026, the harness's month.
func tbilisiDay(t *testing.T, day int) time.Time {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Tbilisi")
	if err != nil {
		t.Fatal(err)
	}
	return time.Date(2026, time.December, day, 0, 0, 0, 0, loc)
}

// The harness's now is 06.12.2026 15:00 in Tbilisi; the buttons count days from today.
func TestClarifyWaitingExpectedByButton(t *testing.T) {
	for _, tt := range []struct {
		button i18n.Key
		day    int
	}{
		{i18n.ExpectedTomorrow, 7},
		{i18n.ExpectedIn3Days, 9},
		{i18n.ExpectedInAWeek, 13},
	} {
		t.Run(string(tt.button), func(t *testing.T) {
			x := newHarness(t)
			u := x.registered()
			id, choice := x.askExpected(u, "report", "Nino")
			assertCallbackData(t, Response{Send: []Reply{choice}})

			r := x.press(choice, en(tt.button))
			got, ok := x.gtd.decisions[id].(gtd.Waiting)
			if want := tbilisiDay(t, tt.day); !ok || got.For != "Nino" || !got.ExpectedAt.Equal(want) {
				t.Fatalf("decision = %#v, want waiting for Nino expected %v", x.gtd.decisions[id], want)
			}
			if r.Replace == nil {
				t.Fatal("want the question replaced with the result")
			}
			wantText(t, *r.Replace, en(i18n.DestWaiting))
			wantText(t, last(Response{Send: r.Send}), en(i18n.InboxEmpty))
			if _, open := x.dialogs.m[u.ID]; open {
				t.Fatal("dialog was not cleared")
			}
		})
	}
}

func TestClarifyWaitingExpectedTyped(t *testing.T) {
	x := newHarness(t)
	id, choice := x.askExpected(x.registered(), "report", "Nino")
	r := x.press(choice, en(i18n.OtherDateButton))
	wantText(t, *r.Replace, "report")
	wantText(t, last(r), en(i18n.AskExpectedDate))

	wantText(t, last(x.answer("next week")), en(i18n.BadDate))
	wantText(t, last(x.answer("01.01.2020")), en(i18n.PastDate))
	if _, decided := x.gtd.decisions[id]; decided {
		t.Fatal("decided on an invalid date")
	}

	x.answer("20.12 14:30") // the time is ignored: the follow-up comes at 09:00 of the day
	got, ok := x.gtd.decisions[id].(gtd.Waiting)
	if want := tbilisiDay(t, 20); !ok || got.For != "Nino" || !got.ExpectedAt.Equal(want) {
		t.Fatalf("decision = %#v, want waiting for Nino expected %v", x.gtd.decisions[id], want)
	}
}

// Another reply to "who?" while the date is being chosen replaces the name.
func TestClarifyWaitingNameReplaced(t *testing.T) {
	x := newHarness(t)
	id, _ := x.askExpected(x.registered(), "report", "Nina")
	choice := last(x.answer("Nino"))
	wantText(t, choice, en(i18n.AskExpected))
	x.press(choice, en(i18n.NoDateButton))
	if got, want := x.gtd.decisions[id], (gtd.Waiting{For: "Nino"}); got != want {
		t.Fatalf("decision = %#v, want %#v", got, want)
	}
}

// A date button of an item already sorted changes nothing; once the name is gone, it asks for it again.
func TestClarifyWaitingStaleDateButton(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	first, firstChoice := x.askExpected(u, "report", "Nino")
	x.press(firstChoice, en(i18n.NoDateButton))
	if r := x.press(firstChoice, en(i18n.ExpectedTomorrow)); r.Replace == nil || r.Replace.Text != en(i18n.AlreadySorted) {
		t.Fatalf("a sorted item's date button: %+v", r)
	}
	if got, want := x.gtd.decisions[first], (gtd.Waiting{For: "Nino"}); got != want {
		t.Fatalf("decision changed to %#v", got)
	}

	second, choice := x.askExpected(u, "invoice", "Levan")
	x.must(x.h.Cancel(t.Context(), tgUser))
	r := x.press(choice, en(i18n.ExpectedTomorrow))
	if _, decided := x.gtd.decisions[second]; decided {
		t.Fatal("decided without the name")
	}
	wantText(t, last(r), en(i18n.AskWaitingFor))
	x.press(last(x.answer("Ana")), en(i18n.NoDateButton))
	if got, want := x.gtd.decisions[second], (gtd.Waiting{For: "Ana"}); got != want {
		t.Fatalf("decision = %#v, want %#v", got, want)
	}
}

func followupFor(x *harness, id uuid.UUID, expected time.Time) Reply {
	x.t.Helper()
	msg, err := notificationText(scheduler.Reminder{
		Kind: scheduler.KindWaitingFollowup, Locale: i18n.EN, Timezone: "Asia/Tbilisi",
		ItemID: id, ItemContent: "report", WaitingFor: "Nino", WaitingExpectedAt: expected,
	}, x.h.now())
	if err != nil {
		x.t.Fatal(err)
	}
	return msg
}

func TestFollowupSnooze(t *testing.T) {
	x := newHarness(t)
	x.registered()
	today := tbilisiDay(t, 6)
	id := x.gtd.put(gtd.ListWaiting, "report", gtd.Entry{WaitingFor: "Nino", WaitingSince: today, WaitingExpectedAt: today})

	msg := followupFor(x, id, today)
	wantText(t, msg, "Expected by 06.12: report — Nino")
	assertCallbackData(t, Response{Send: []Reply{msg}})

	r := x.press(msg, en(i18n.Postpone3Days))
	if got, want := x.gtd.items[id].entry.WaitingExpectedAt, tbilisiDay(t, 9); !got.Equal(want) {
		t.Fatalf("expected = %v, want %v", got, want)
	}
	wantText(t, *r.Replace, "remind you on 09.12: report")

	x.gtd.items[id].Done = true // answered meanwhile
	if r := x.press(msg, en(i18n.PostponeDay)); r.Replace == nil || r.Replace.Text != en(i18n.AlreadySorted) {
		t.Fatalf("snooze of a done item: %+v", r)
	}
}

func TestFollowupReceived(t *testing.T) {
	x := newHarness(t)
	x.registered()
	today := tbilisiDay(t, 6)
	id := x.gtd.put(gtd.ListWaiting, "report", gtd.Entry{WaitingFor: "Nino", WaitingSince: today, WaitingExpectedAt: today})

	r := x.press(followupFor(x, id, today), en(i18n.ReceivedButton))
	if !x.gtd.items[id].Done {
		t.Fatal("received item is not done")
	}
	wantText(t, *r.Replace, "✓ Done: “report”")
	wantText(t, *r.Replace, en(i18n.DestWaiting))
}

// The waiting list shows the expected date, and marks it once that day is over.
func TestWaitingListShowsExpectedDate(t *testing.T) {
	x := newHarness(t)
	x.registered()
	since := tbilisiDay(t, 1)
	x.gtd.put(gtd.ListWaiting, "report", gtd.Entry{WaitingFor: "Nino", WaitingSince: since, WaitingExpectedAt: tbilisiDay(t, 6)})
	x.gtd.put(gtd.ListWaiting, "invoice", gtd.Entry{WaitingFor: "Levan", WaitingSince: since, WaitingExpectedAt: tbilisiDay(t, 5)})
	x.gtd.put(gtd.ListWaiting, "keys", gtd.Entry{WaitingFor: "Ana", WaitingSince: since})

	r := last(x.browse(viewWaiting))
	wantText(t, r, "1. report — Nino, since 01.12, expected by 06.12") // today: not overdue yet
	wantText(t, r, "2. ⚠ invoice — Levan, since 01.12, expected by 05.12")
	if !strings.HasSuffix(r.Text, "3. keys — Ana, since 01.12") {
		t.Fatalf("an item without an expected date: %q", r.Text)
	}
}
