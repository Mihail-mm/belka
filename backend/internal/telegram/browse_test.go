package telegram

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
)

func (x *harness) browse(v view) Response { return x.must(x.h.Browse(x.t.Context(), tgUser, v)) }

func wantNoText(t *testing.T, got Reply, unwanted string) {
	t.Helper()
	if strings.Contains(got.Text, unwanted) {
		t.Fatalf("reply %q contains %q", got.Text, unwanted)
	}
}

func TestBrowseNeedsRegistration(t *testing.T) {
	x := newHarness(t)
	wantText(t, last(x.browse(viewNext)), i18n.StartFirst)
}

func TestBrowseEmptyList(t *testing.T) {
	x := newHarness(t)
	x.registered()
	r := last(x.browse(viewSomeday))
	wantText(t, r, i18n.T(i18n.EN, i18n.DestSomeday))
	wantText(t, r, i18n.T(i18n.EN, i18n.ListEmpty))
	if len(r.Keyboard) != 0 {
		t.Fatalf("empty list has buttons: %v", r.Keyboard)
	}
}

func TestBrowseNextGroupsByContextAndCompletes(t *testing.T) {
	x := newHarness(t)
	x.registered()
	x.gtd.put(gtd.ListNext, "buy milk", gtd.Entry{ContextName: "Home"})
	call := x.gtd.put(gtd.ListNext, "call the bank", gtd.Entry{ContextName: "Calls"})
	x.gtd.put(gtd.ListNext, "call the designer", gtd.Entry{ContextName: "Calls", ProjectTitle: "kitchen"})

	list := last(x.browse(viewNext))
	want := "Next actions\n\nHome:\n1. buy milk\n\nCalls:\n2. call the bank\n3. call the designer · kitchen"
	if list.Text != want {
		t.Fatalf("text =\n%s\nwant\n%s", list.Text, want)
	}

	r := x.press(list, "✓ 2")
	if !x.gtd.items[call].Done {
		t.Fatal("the item was not completed")
	}
	wantText(t, *r.Replace, fmt.Sprintf(i18n.T(i18n.EN, i18n.Completed), "call the bank"))
	wantNoText(t, *r.Replace, "2. call the bank")
	wantText(t, *r.Replace, "2. call the designer")

	// The same button again (e.g. a second tap): the page is refreshed without a confirmation.
	again := x.press(list, "✓ 2")
	wantNoText(t, *again.Replace, "✓ Done")
}

func TestBrowsePages(t *testing.T) {
	x := newHarness(t)
	x.registered()
	for i := range pageSize + 2 {
		x.gtd.put(gtd.ListSomeday, fmt.Sprintf("idea %d", i+1), gtd.Entry{})
	}

	first := last(x.browse(viewSomeday))
	wantText(t, first, "10. idea 10")
	wantNoText(t, first, "idea 11")
	if len(first.Keyboard) != 1 || len(first.Keyboard[0]) != 1 || first.Keyboard[0][0].Text != "▶" {
		t.Fatalf("someday keyboard = %v, want only ▶", first.Keyboard)
	}

	second := x.press(first, "▶").Replace
	wantText(t, *second, "11. idea 11")
	wantText(t, *second, "12. idea 12")
	back := x.press(*second, "◀").Replace
	wantText(t, *back, "1. idea 1")
}

func TestCompletingTheLastItemOfAPageShowsThePreviousPage(t *testing.T) {
	x := newHarness(t)
	x.registered()
	for i := range pageSize + 1 {
		x.gtd.put(gtd.ListNext, fmt.Sprintf("task %d", i+1), gtd.Entry{ContextName: "Home"})
	}
	second := x.press(last(x.browse(viewNext)), "▶").Replace

	r := x.press(*second, "✓ 11")
	wantText(t, *r.Replace, "10. task 10")
	wantNoText(t, *r.Replace, "11. task 11")
}

func TestBrowseCalendarAndWaitingFormat(t *testing.T) {
	x := newHarness(t) // now: 06.12.2026 15:00 in Asia/Tbilisi, the user's timezone
	x.registered()
	tbilisi, _ := time.LoadLocation("Asia/Tbilisi")
	at := func(y int, m time.Month, d, h, minute int) time.Time {
		return time.Date(y, m, d, h, minute, 0, 0, tbilisi)
	}
	x.gtd.put(gtd.ListCalendar, "missed call", gtd.Entry{DueAt: at(2026, 12, 6, 10, 0)})
	x.gtd.put(gtd.ListCalendar, "today all day", gtd.Entry{DueAt: at(2026, 12, 6, 0, 0), DueAllDay: true})
	x.gtd.put(gtd.ListCalendar, "dentist", gtd.Entry{DueAt: at(2026, 12, 25, 14, 30).UTC()})
	x.gtd.put(gtd.ListCalendar, "new year trip", gtd.Entry{DueAt: at(2027, 1, 5, 0, 0), DueAllDay: true})

	cal := last(x.browse(viewCalendar))
	for _, line := range []string{
		"1. ⚠ 06.12 10:00 — missed call",
		"2. 06.12 — today all day",
		"3. 25.12 14:30 — dentist",
		"4. 05.01.2027 — new year trip",
	} {
		wantText(t, cal, line)
	}

	x.gtd.put(gtd.ListWaiting, "report", gtd.Entry{WaitingFor: "Nino", WaitingSince: at(2026, 12, 1, 9, 0)})
	wantText(t, last(x.browse(viewWaiting)), "1. report — Nino, since 01.12")
}

// An all-day item is overdue from the user's next local midnight, also when that day
// is 23 hours long (the switch to summer time) and DueAt comes from the database in UTC.
func TestAllDayItemIsOverdueAtLocalMidnightAfterDSTSwitch(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	la, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		t.Fatal(err)
	}
	u.Timezone = la.String()
	x.ids.users[tgUser] = u
	// 14.03.2027: clocks go forward at 02:00, the day lasts 23 hours.
	x.gtd.put(gtd.ListCalendar, "tax forms", gtd.Entry{DueAt: time.Date(2027, 3, 14, 0, 0, 0, 0, la).UTC(), DueAllDay: true})
	x.h.now = func() time.Time { return time.Date(2027, 3, 15, 0, 30, 0, 0, la) }

	wantText(t, last(x.browse(viewCalendar)), "1. ⚠ 14.03 — tax forms")
}

func TestBrowseProjectsMarksProjectsWithoutNextAction(t *testing.T) {
	x := newHarness(t)
	x.registered()
	x.gtd.projects = []gtd.ProjectSummary{{Title: "kitchen", NextActions: 1}, {Title: "garden", NextActions: 0}}

	r := last(x.browse(viewProjects))
	wantText(t, r, "1. kitchen")
	wantText(t, r, "2. ⚠ garden")
	wantText(t, r, i18n.T(i18n.EN, i18n.NoNextAction))
	if len(r.Keyboard) != 0 {
		t.Fatalf("projects have no buttons yet, got %v", r.Keyboard)
	}
}

func TestMenuCoversEveryCommand(t *testing.T) {
	for _, l := range i18n.Locales {
		cmds := menu(l)
		if len(cmds) != len(browseCommands)+8 { // + /inbox, /today, /board, /review, /contexts, /settings, /cancel, /help
			t.Fatalf("%s menu has %d commands", l, len(cmds))
		}
		for _, c := range cmds {
			if c.Description == "" || strings.ToLower(c.Command) != c.Command || len(c.Command) > 32 {
				t.Fatalf("%s: bad menu command %+v", l, c)
			}
			if !slices.Contains([]string{"inbox", "today", "board", "review", "contexts", "settings", "cancel", "help"}, c.Command) {
				if _, ok := browseView("/" + c.Command); !ok {
					t.Fatalf("menu command /%s is not handled", c.Command)
				}
			}
		}
	}
}

// An event copied from the user's main Google calendar is read-only: no "✓ N" button,
// and a past one is not overdue — there is nothing to do about it in Belka.
func TestBrowseCalendarReadOnlyEvents(t *testing.T) {
	x := newHarness(t) // now: 06.12.2026 15:00 in Asia/Tbilisi
	x.registered()
	tbilisi, _ := time.LoadLocation("Asia/Tbilisi")
	x.gtd.put(gtd.ListCalendar, "standup", gtd.Entry{DueAt: time.Date(2026, 12, 6, 10, 0, 0, 0, tbilisi), ReadOnly: true})
	x.gtd.put(gtd.ListCalendar, "dentist", gtd.Entry{DueAt: time.Date(2026, 12, 25, 14, 30, 0, 0, tbilisi)})

	cal := last(x.browse(viewCalendar))

	wantText(t, cal, "1. 06.12 10:00 — standup")
	wantText(t, cal, "2. 25.12 14:30 — dentist")
	var labels []string
	for _, row := range cal.Keyboard {
		for _, b := range row {
			labels = append(labels, b.Text)
		}
	}
	if strings.Join(labels, ",") != "✓ 2" {
		t.Fatalf("buttons = %v, want only the Belka item's", labels)
	}
}

// A Google event with a video call gets a "🎥 N" link to it.
func TestBrowseCalendarCallLinks(t *testing.T) {
	x := newHarness(t)
	x.registered()
	tbilisi, _ := time.LoadLocation("Asia/Tbilisi")
	x.gtd.put(gtd.ListCalendar, "standup", gtd.Entry{
		DueAt: time.Date(2026, 12, 7, 10, 0, 0, 0, tbilisi), ReadOnly: true, MeetingURL: "https://zoom.us/j/1",
	})

	cal := last(x.browse(viewCalendar))

	wantText(t, cal, "1. 07.12 10:00 — 🎥 standup")
	if call := cal.Keyboard[0][0]; call.Text != "🎥 1" || call.URL != "https://zoom.us/j/1" {
		t.Fatalf("keyboard = %v, want the call link first", cal.Keyboard)
	}
}
