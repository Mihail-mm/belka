package telegram

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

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

// A review goes on in two messages once a project's next step is added: the project is shown
// again in a new one. When the review is finished in one, the other's buttons change nothing.
func TestFinishedReviewButtonsChangeNothing(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	move, garden := uuid.New(), uuid.New()
	x.gtd.projects = []gtd.ProjectSummary{{ID: move, Title: "move"}, {ID: garden, Title: "garden"}}
	x.gtd.put(gtd.ListSomeday, "kite", gtd.Entry{})
	old := last(x.reviewCmd())
	for range 2 {
		old = *x.press(old, en(i18n.NextButton)).Replace
	}
	x.press(old, en(i18n.AddStepButton))
	r := *x.press(last(x.answer("call the movers")), "Calls").Replace
	wantText(t, r, "(1 of 2) move")
	old = *x.press(old, en(i18n.NextButton)).Replace
	wantText(t, old, "(2 of 2) garden")

	r = *x.press(r, en(i18n.SkipStepButton)).Replace
	wantText(t, *x.press(r, en(i18n.SkipStepButton)).Replace, en(i18n.ReviewDone))

	for _, label := range []string{en(i18n.ProjectDoneButton), en(i18n.AddStepButton), en(i18n.SkipStepButton)} {
		got := x.press(old, label)
		if got.Replace == nil || !strings.Contains(got.Replace.Text, en(i18n.ReviewDone)) || len(got.Replace.Keyboard) > 0 || len(got.Send) > 0 {
			t.Errorf("%q of a finished review: %+v, want only its end", label, got)
		}
	}
	if _, err := x.gtd.project(garden); err != nil {
		t.Error("a finished review completed a project")
	}
	if _, open := x.dialogs.m[u.ID]; open {
		t.Error("a finished review asked for a next step")
	}
	if len(x.gtd.reviews) != 1 {
		t.Errorf("reviews recorded: %d, want 1", len(x.gtd.reviews))
	}
}

// Every act of a finished review changes nothing, whatever stale message it comes from.
func TestFinishedReviewActsChangeNothing(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	p := uuid.New()
	x.gtd.projects = []gtd.ProjectSummary{{ID: p, Title: "move"}}
	parcel := x.gtd.put(gtd.ListWaiting, "parcel", gtd.Entry{WaitingFor: "post", WaitingSince: x.h.now()})
	kite := x.gtd.put(gtd.ListSomeday, "kite", gtd.Entry{})
	r := last(x.reviewCmd())
	for _, label := range []string{en(i18n.NextButton), en(i18n.NextButton), en(i18n.SkipStepButton), en(i18n.SkipStepButton)} {
		r = *x.press(r, label).Replace
	}
	wantText(t, *x.press(r, en(i18n.SkipStepButton)).Replace, en(i18n.ReviewDone))

	s := reviewSession{id: x.gtd.reviewIDs[0]}
	for _, data := range []string{
		s.data(reviewWaiting, 0, "d", encodeID(parcel)),
		s.data(reviewProjects, 0, "a", encodeID(p)),
		s.data(reviewProjects, 0, "c", encodeID(p)),
		s.data(reviewSomeday, 0, "a", encodeID(kite)),
		s.data(reviewSomeday, 0, "t", encodeID(kite)),
	} {
		got := x.must(x.h.Callback(t.Context(), tgUser, data))
		if got.Replace == nil || !strings.Contains(got.Replace.Text, en(i18n.ReviewDone)) || len(got.Replace.Keyboard) > 0 || len(got.Send) > 0 {
			t.Errorf("%q of a finished review: %+v, want only its end", data, got)
		}
	}
	if x.gtd.items[parcel].Done {
		t.Error("a finished review completed a waiting item")
	}
	if _, err := x.gtd.project(p); err != nil {
		t.Error("a finished review completed a project")
	}
	if _, open := x.dialogs.m[u.ID]; open {
		t.Error("a finished review asked for a next step")
	}
	if x.gtd.items[kite].List != gtd.ListSomeday {
		t.Error("a finished review moved a someday item")
	}
}

// A next step typed is kept: answered after the review is finished, it is still added.
func TestStepTypedAfterTheReviewIsFinishedIsAdded(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	p := uuid.New()
	x.gtd.projects = []gtd.ProjectSummary{{ID: p, Title: "move"}}
	r := last(x.reviewCmd())
	for range 2 {
		r = *x.press(r, en(i18n.NextButton)).Replace
	}
	x.press(r, en(i18n.AddStepButton))
	wantText(t, *x.press(r, en(i18n.SkipStepButton)).Replace, en(i18n.ReviewDone))

	choice := last(x.answer("call the movers"))
	wantText(t, choice, en(i18n.AskContext))
	got := x.press(choice, "Calls")
	if steps := x.gtd.projectSteps[p]; !slices.Equal(steps, []string{"call the movers"}) {
		t.Fatalf("steps = %v, want [call the movers]", steps)
	}
	if got.Replace == nil || len(got.Replace.Keyboard) > 0 {
		t.Fatalf("answer: %+v, want the step added and the review's end", got)
	}
	wantText(t, *got.Replace, fmt.Sprintf(en(i18n.StepAdded), "call the movers"))
	wantText(t, *got.Replace, en(i18n.ReviewDone))
	if _, open := x.dialogs.m[u.ID]; open {
		t.Error("the question is still open")
	}
}

// staleDialogs returns the first loaded dialog to every Load, as when both handlers
// of a double tap load the dialog before either clears it.
type staleDialogs struct {
	*fakeDialogs
	first *Dialog
}

func (s *staleDialogs) Load(ctx context.Context, userID uuid.UUID) (Dialog, error) {
	if s.first == nil {
		d, err := s.fakeDialogs.Load(ctx, userID)
		if err != nil {
			return Dialog{}, err
		}
		s.first = &d
	}
	return *s.first, nil
}

// A double tap on a context button adds the typed step once.
func TestReviewDoubleTapAddsTheStepOnce(t *testing.T) {
	x := newHarness(t)
	x.registered()
	p := uuid.New()
	x.gtd.projects = []gtd.ProjectSummary{{ID: p, Title: "move"}}
	r := last(x.reviewCmd())
	for range 2 {
		r = *x.press(r, en(i18n.NextButton)).Replace
	}
	x.press(r, en(i18n.AddStepButton))
	choice := last(x.answer("call the movers"))

	x.h.dialogs = &staleDialogs{fakeDialogs: x.dialogs}
	x.press(choice, "Calls")
	x.press(choice, "Calls")
	if steps := x.gtd.projectSteps[p]; !slices.Equal(steps, []string{"call the movers"}) {
		t.Fatalf("steps = %v, want [call the movers] once", steps)
	}
}

// A context deleted before its button is pressed: the typed step is kept, the contexts are asked again.
func TestReviewStepContextDeletedMeanwhile(t *testing.T) {
	x := newHarness(t)
	u := x.registered()
	p := uuid.New()
	x.gtd.projects = []gtd.ProjectSummary{{ID: p, Title: "move"}}
	r := last(x.reviewCmd())
	for range 2 {
		r = *x.press(r, en(i18n.NextButton)).Replace
	}
	x.press(r, en(i18n.AddStepButton))
	choice := last(x.answer("call the movers"))
	calls := slices.IndexFunc(x.gtd.contexts, func(c gtd.Context) bool { return c.Name == "Calls" })
	if err := x.gtd.DeleteContext(t.Context(), u.ID, x.gtd.contexts[calls].ID); err != nil {
		t.Fatal(err)
	}

	again := x.press(choice, "Calls")
	if again.Replace == nil || hasButton(*again.Replace, "Calls") || !hasButton(*again.Replace, "Home") {
		t.Fatalf("after the context was deleted: %+v, want the contexts left", again)
	}
	wantText(t, *again.Replace, en(i18n.AskContext))
	x.press(*again.Replace, "Home")
	if steps := x.gtd.projectSteps[p]; !slices.Equal(steps, []string{"call the movers"}) {
		t.Fatalf("steps = %v, want [call the movers]", steps)
	}
}

// A long "who" of a waiting item is shortened, so the step fits into one Telegram message.
func TestReviewWaitingStepFitsOneMessage(t *testing.T) {
	x := newHarness(t)
	x.registered()
	x.gtd.put(gtd.ListWaiting, "parcel", gtd.Entry{WaitingFor: strings.Repeat("я", 4000), WaitingSince: x.h.now()})
	r := last(x.reviewCmd())
	for range 2 {
		r = *x.press(r, en(i18n.NextButton)).Replace
	}
	wantText(t, r, "parcel")
	if n := len(utf16.Encode([]rune(r.Text))); n > 4096 {
		t.Fatalf("waiting step is %d UTF-16 units, Telegram allows 4096", n)
	}
}

// A context button of an earlier next-step question does not add the step typed for another project.
func TestReviewStaleContextButtonOfAnotherProject(t *testing.T) {
	x := newHarness(t)
	x.registered()
	a, b := uuid.New(), uuid.New()
	x.gtd.projects = []gtd.ProjectSummary{{ID: a, Title: "move"}, {ID: b, Title: "garden"}}
	r := last(x.reviewCmd())
	for range 2 {
		r = *x.press(r, en(i18n.NextButton)).Replace
	}
	wantText(t, r, "(1 of 2) move")

	x.press(r, en(i18n.AddStepButton))
	choiceA := last(x.answer("call the movers"))
	r = *x.press(r, en(i18n.NextButton)).Replace
	wantText(t, r, "(2 of 2) garden")
	x.press(r, en(i18n.AddStepButton))
	choiceB := last(x.answer("buy seeds"))

	stale := x.press(choiceA, "Calls").Replace
	if len(x.gtd.projectSteps[a]) != 0 || len(x.gtd.projectSteps[b]) != 0 {
		t.Fatalf("a stale button added steps: move %v, garden %v", x.gtd.projectSteps[a], x.gtd.projectSteps[b])
	}
	if stale.Text != en(i18n.AlreadySorted) {
		t.Fatalf("stale button answered %q", stale.Text)
	}
	x.press(choiceB, "Home")
	if steps := x.gtd.projectSteps[b]; !slices.Equal(steps, []string{"buy seeds"}) {
		t.Fatalf("garden steps = %v, want [buy seeds]", steps)
	}
}

// Two reviews started one after another are two reviews: both are recorded when finished.
func TestTwoReviewsStartedTogetherAreBothRecorded(t *testing.T) {
	x := newHarness(t)
	x.registered()
	first, second := last(x.reviewCmd()), last(x.reviewCmd())
	for _, r := range []Reply{first, second} {
		r = *x.press(r, en(i18n.NextButton)).Replace
		wantText(t, *x.press(r, en(i18n.NextButton)).Replace, en(i18n.ReviewDone)) // empty lists: finished
	}
	if len(x.gtd.reviews) != 2 {
		t.Fatalf("reviews recorded: %d, want 2", len(x.gtd.reviews))
	}
}

// Replying to the next-step question again replaces the step and shows the contexts again.
func TestReviewReplyAgainReplacesTheStep(t *testing.T) {
	x := newHarness(t)
	x.registered()
	p := uuid.New()
	x.gtd.projects = []gtd.ProjectSummary{{ID: p, Title: "move"}}
	r := last(x.reviewCmd())
	for range 2 {
		r = *x.press(r, en(i18n.NextButton)).Replace
	}
	x.press(r, en(i18n.AddStepButton))
	oldChoice := last(x.answer("call the movers"))
	again := x.answer("book a van")
	if len(again.Send) == 0 {
		t.Fatalf("second reply: %+v, want the contexts again", again)
	}
	wantText(t, last(again), en(i18n.AskContext))
	stale := x.press(oldChoice, "Calls").Replace
	if stale == nil || stale.Text != en(i18n.AlreadySorted) {
		t.Fatalf("stale button answered %+v", stale)
	}
	if steps := x.gtd.projectSteps[p]; len(steps) != 0 {
		t.Fatalf("stale button added steps: %v", steps)
	}
	x.press(last(again), "Calls")
	if steps := x.gtd.projectSteps[p]; !slices.Equal(steps, []string{"book a van"}) {
		t.Fatalf("steps = %v, want [book a van]", steps)
	}
}
