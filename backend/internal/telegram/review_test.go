package telegram

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/rituals"
	"github.com/Mihail-mm/belka/backend/internal/scheduler"
)

func (x *harness) reviewCmd() Response { return x.must(x.h.Review(x.t.Context(), tgUser)) }

func en(k i18n.Key) string { return i18n.T(i18n.EN, k) }

func header(step int, title i18n.Key) string {
	return fmt.Sprintf(en(i18n.ReviewHeader), step, 5, en(title))
}

// A whole review: every step, every kind of act.
func TestWeeklyReviewWalkthrough(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	now := x.h.now()
	x.capture(u, "buy a lamp")
	x.gtd.put(gtd.ListCalendar, "overdue tax", gtd.Entry{DueAt: now.Add(-48 * time.Hour)})
	x.gtd.put(gtd.ListCalendar, "dentist", gtd.Entry{DueAt: now.Add(72 * time.Hour)})
	x.gtd.put(gtd.ListCalendar, "far trip", gtd.Entry{DueAt: now.Add(30 * 24 * time.Hour)})
	parcel := x.gtd.put(gtd.ListWaiting, "parcel", gtd.Entry{WaitingFor: "post", WaitingSince: now})
	x.gtd.put(gtd.ListWaiting, "invoice", gtd.Entry{WaitingFor: "Nino", WaitingSince: now})
	stuck, busy := uuid.New(), uuid.New()
	x.gtd.projects = []gtd.ProjectSummary{{ID: stuck, Title: "move"}, {ID: busy, Title: "website", NextActions: 2}}
	italian := x.gtd.put(gtd.ListSomeday, "learn Italian", gtd.Entry{})
	kite := x.gtd.put(gtd.ListSomeday, "build a kite", gtd.Entry{})

	// 1. Inbox.
	r := last(x.reviewCmd())
	wantText(t, r, header(1, i18n.DestInbox))
	wantText(t, r, en(i18n.ReviewFirst))
	wantText(t, r, fmt.Sprintf(en(i18n.ReviewInbox), 1))

	// 2. Calendar: overdue and the next two weeks.
	r = *x.press(r, en(i18n.NextButton)).Replace
	wantText(t, r, header(2, i18n.DestCalendar))
	wantText(t, r, "⚠ 04.12 15:00 — overdue tax")
	wantText(t, r, "dentist")
	wantNoText(t, r, "far trip")

	// 3. Waiting: one by one.
	r = *x.press(r, en(i18n.NextButton)).Replace
	wantText(t, r, header(3, i18n.DestWaiting))
	wantText(t, r, "(1 of 2) parcel")
	r = *x.press(r, en(i18n.ReceivedButton)).Replace
	if !x.gtd.items[parcel].Done {
		t.Fatal("received item is not done")
	}
	wantText(t, r, fmt.Sprintf(en(i18n.Completed), "parcel"))
	wantText(t, r, "(1 of 1) invoice")

	// 4. Projects: the last waiting item kept moves on.
	r = *x.press(r, en(i18n.KeepWaitingButton)).Replace
	wantText(t, r, header(4, i18n.DestProject))
	wantText(t, r, "(1 of 2) move")
	wantText(t, r, en(i18n.ReviewStuck))

	wantText(t, last(x.press(r, en(i18n.AddStepButton))), en(i18n.AskProjectStep))
	choice := last(x.answer("call the movers"))
	wantText(t, choice, en(i18n.AskContext))
	r = *x.press(choice, "Calls").Replace
	if steps := x.gtd.projectSteps[stuck]; !slices.Equal(steps, []string{"call the movers"}) {
		t.Fatalf("project steps = %v", steps)
	}
	wantText(t, r, fmt.Sprintf(en(i18n.StepAdded), "call the movers"))
	wantText(t, r, fmt.Sprintf(en(i18n.ReviewSteps), 1))
	if _, open := x.dialogs.m[u.ID]; open {
		t.Fatal("dialog was not cleared")
	}
	if again := x.press(choice, "Calls").Replace; again.Text != en(i18n.AlreadySorted) {
		t.Fatalf("a stale context button: %q", again.Text)
	}

	r = *x.press(r, en(i18n.NextButton)).Replace
	wantText(t, r, "(2 of 2) website")
	r = *x.press(r, en(i18n.ProjectDoneButton)).Replace
	wantText(t, r, en(i18n.ProjectHasOpen))

	// 5. Someday.
	r = *x.press(r, en(i18n.NextButton)).Replace
	wantText(t, r, header(5, i18n.DestSomeday))
	wantText(t, r, "(1 of 2) learn Italian")
	r = *x.press(r, en(i18n.StartButton)).Replace
	if x.gtd.items[italian].List != gtd.ListInbox {
		t.Fatal("started item is not back in the inbox")
	}
	wantText(t, r, fmt.Sprintf(en(i18n.Moved), "learn Italian", en(i18n.DestInbox)))
	wantText(t, r, "(1 of 1) build a kite")

	// The last act finishes the review.
	r = *x.press(r, en(i18n.TrashButton)).Replace
	if x.gtd.items[kite].List != gtd.ListTrash {
		t.Fatal("deleted item is not in the trash")
	}
	wantText(t, r, en(i18n.ReviewDone))
	wantText(t, r, fmt.Sprintf(en(i18n.ReviewDoneInbox), 2)) // the lamp and Italian
	if len(x.gtd.reviews) != 1 {
		t.Fatalf("reviews recorded: %d, want 1", len(x.gtd.reviews))
	}

	wantText(t, last(x.reviewCmd()), "Last review:")
}

// Empty lists are skipped; skipping a step moves on.
func TestReviewSkipsEmptySteps(t *testing.T) {
	x := newHarness(t)
	x.registered()
	r := last(x.reviewCmd())
	wantText(t, r, en(i18n.ReviewInboxEmpty))
	r = *x.press(r, en(i18n.NextButton)).Replace
	wantText(t, r, en(i18n.ReviewCalendarNone))
	r = *x.press(r, en(i18n.NextButton)).Replace // waiting, projects and someday are empty
	wantText(t, r, en(i18n.ReviewDone))
	wantNoText(t, r, "/inbox")

	x.gtd.put(gtd.ListWaiting, "parcel", gtd.Entry{WaitingFor: "post", WaitingSince: x.h.now()})
	x.gtd.put(gtd.ListSomeday, "kite", gtd.Entry{})
	r = *x.press(*x.press(last(x.reviewCmd()), en(i18n.NextButton)).Replace, en(i18n.NextButton)).Replace
	wantText(t, r, "parcel")
	r = *x.press(r, en(i18n.SkipStepButton)).Replace
	wantText(t, r, header(5, i18n.DestSomeday))
}

func TestReviewCompletesAProjectWithoutSteps(t *testing.T) {
	x := newHarness(t)
	x.registered()
	x.gtd.projects = []gtd.ProjectSummary{{ID: uuid.New(), Title: "taxes"}}
	r := *x.press(*x.press(last(x.reviewCmd()), en(i18n.NextButton)).Replace, en(i18n.NextButton)).Replace
	wantText(t, r, "(1 of 1) taxes")
	r = *x.press(r, en(i18n.ProjectDoneButton)).Replace
	if len(x.gtd.projects) != 0 {
		t.Fatal("project was not completed")
	}
	wantText(t, r, en(i18n.ProjectDone))
	wantText(t, r, en(i18n.ReviewDone))
}

func TestWeeklyNudgeStartsTheReview(t *testing.T) {
	x := newHarness(t)
	x.registered()
	msg, err := notification(scheduler.Reminder{Kind: rituals.KindWeekly, Locale: i18n.EN}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	wantText(t, msg, en(i18n.WeeklyNudge))
	r := x.press(msg, en(i18n.StartReviewButton))
	wantText(t, *r.Replace, header(1, i18n.DestInbox))
}

// The calendar step shows every item up to two weeks ahead, however many there are.
func TestReviewCalendarShowsEveryItemWithinTwoWeeks(t *testing.T) {
	x := newHarness(t)
	x.registered()
	now := x.h.now()
	const inRange = pageSize + 1
	for i := range inRange {
		x.gtd.put(gtd.ListCalendar, fmt.Sprintf("event %02d", i+1), gtd.Entry{DueAt: now.Add(time.Duration(i+1) * time.Hour)})
	}
	x.gtd.put(gtd.ListCalendar, "far trip", gtd.Entry{DueAt: now.Add(30 * 24 * time.Hour)})

	r := *x.press(last(x.reviewCmd()), en(i18n.NextButton)).Replace
	shown := r.Text
	for pages := 1; hasButton(r, "▶"); pages++ {
		if pages > inRange {
			t.Fatal("too many pages")
		}
		r = *x.press(r, "▶").Replace
		shown += "\n" + r.Text
	}
	for i := range inRange {
		if want := fmt.Sprintf("event %02d", i+1); !strings.Contains(shown, want) {
			t.Errorf("%q is not shown in the calendar step:\n%s", want, shown)
		}
	}
	if strings.Contains(shown, "far trip") {
		t.Error("an item beyond two weeks is shown")
	}
}

func hasButton(r Reply, label string) bool {
	for _, row := range r.Keyboard {
		for _, b := range row {
			if b.Text == label {
				return true
			}
		}
	}
	return false
}

// Pressing the last act again (a stale message, a double tap) does not record a second review.
func TestStaleButtonDoesNotRecordTheReviewTwice(t *testing.T) {
	x := newHarness(t)
	x.registered()
	x.gtd.put(gtd.ListSomeday, "kite", gtd.Entry{})
	r := last(x.reviewCmd())
	for range 2 {
		r = *x.press(r, en(i18n.NextButton)).Replace
	}
	wantText(t, r, "(1 of 1) kite")

	wantText(t, *x.press(r, en(i18n.TrashButton)).Replace, en(i18n.ReviewDone))
	x.press(r, en(i18n.TrashButton)) // the same message again
	if len(x.gtd.reviews) != 1 {
		t.Fatalf("reviews recorded: %d, want 1", len(x.gtd.reviews))
	}

	// The next review is a new session and is recorded.
	next := last(x.reviewCmd())
	wantText(t, next, "Last review:")
	x.press(*x.press(next, en(i18n.NextButton)).Replace, en(i18n.NextButton)) // nothing left: finished
	if len(x.gtd.reviews) != 2 {
		t.Fatalf("reviews recorded after a new review: %d, want 2", len(x.gtd.reviews))
	}
}
