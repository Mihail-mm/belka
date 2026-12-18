package telegram

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
	"github.com/Mihail-mm/belka/backend/internal/rituals"
)

// agendaSize caps each part of an agenda, so that it fits into one message.
const agendaSize = 15

// agenda renders the morning agenda (today's calendar, overdue items, answers expected
// by today, a button to plan the day) or the evening one (the plan against what was
// done, the time spent, tomorrow's calendar). Calendar entries are numbered across the
// message, and each video call gets a "🎥 N" link.
func (h *Handlers) agenda(ctx context.Context, telegramID int64, kind string) (Reply, error) {
	u, ok, err := h.user(ctx, telegramID)
	if err != nil {
		return Reply{}, err
	}
	if !ok {
		return Reply{}, fmt.Errorf("agenda for unregistered telegram user %d", telegramID)
	}
	loc, err := time.LoadLocation(u.Timezone)
	if err != nil {
		return Reply{}, fmt.Errorf("load timezone %q: %w", u.Timezone, err)
	}
	now := h.now()
	a := agendaWriter{u: u, now: now, loc: loc}
	day := gtd.LocalDay(now, loc)
	switch kind {
	case rituals.KindMorning:
		err = h.morningAgenda(ctx, &a, day)
	case rituals.KindEvening:
		err = h.eveningAgenda(ctx, &a, day)
	default:
		err = fmt.Errorf("not an agenda: %q", kind)
	}
	if err != nil {
		return Reply{}, err
	}
	keyboard := buttonRows(a.calls)
	if a.action != nil {
		keyboard = append(keyboard, []Button{*a.action})
	}
	return Reply{Text: strings.TrimSpace(a.text.String()), Keyboard: h.withBoard(keyboard, u.Locale)}, nil
}

func (h *Handlers) morningAgenda(ctx context.Context, a *agendaWriter, day gtd.Day) error {
	today, tomorrow := day.From, day.To
	calendar, more, err := h.dueBetween(ctx, a.u, gtd.ListCalendar, today, tomorrow)
	if err != nil {
		return err
	}
	a.title(fmt.Sprintf(i18n.T(a.u.Locale, i18n.AgendaMorning), dayName(a.u.Locale, today)))
	a.calendar(calendar, more, i18n.AgendaNothingToday)

	overdue, more, err := h.dueBetween(ctx, a.u, gtd.ListCalendar, time.Time{}, today)
	if err != nil {
		return err
	}
	// A past event of the main Google calendar needs nothing from the user.
	overdue = slices.DeleteFunc(overdue, func(e gtd.Entry) bool { return e.ReadOnly })
	if len(overdue) > 0 {
		a.title(i18n.T(a.u.Locale, i18n.AgendaOverdue))
		a.calendar(overdue, more, "")
	}

	waiting, more, err := h.dueBetween(ctx, a.u, gtd.ListWaiting, time.Time{}, tomorrow)
	if err != nil {
		return err
	}
	if len(waiting) > 0 {
		a.title(i18n.T(a.u.Locale, i18n.AgendaWaiting))
		for _, e := range waiting {
			a.line("• " + entryLine(a.u, viewWaiting, e, a.now, a.loc))
		}
		a.more(more)
	}
	a.action = &Button{Text: i18n.T(a.u.Locale, i18n.PlanMorningButton), Data: todayPrefix + "P"}
	return nil
}

func (h *Handlers) eveningAgenda(ctx context.Context, a *agendaWriter, day gtd.Day) error {
	a.title(i18n.T(a.u.Locale, i18n.AgendaEvening))
	if err := h.planReview(ctx, a, day); err != nil {
		return err
	}
	if err := h.doneReview(ctx, a, day); err != nil {
		return err
	}
	if err := h.timeReview(ctx, a, day); err != nil {
		return err
	}

	tomorrow := day.To
	calendar, more, err := h.dueBetween(ctx, a.u, gtd.ListCalendar, tomorrow, gtd.LocalDay(tomorrow, a.loc).To)
	if err != nil {
		return err
	}
	a.title(fmt.Sprintf(i18n.T(a.u.Locale, i18n.AgendaTomorrow), dayName(a.u.Locale, tomorrow)))
	a.calendar(calendar, more, i18n.AgendaNothingTomorrow)
	return nil
}

// planReview is "📋 Plan: 2 of 4 done" and the planned items not done. Events of the
// main Google calendar are not counted: there is nothing to complete about them.
func (h *Handlers) planReview(ctx context.Context, a *agendaWriter, day gtd.Day) error {
	plan, err := h.gtd.DayPlan(ctx, a.u.ID, day, a.now)
	if err != nil {
		return err
	}
	plan = slices.DeleteFunc(plan, func(it gtd.PlanItem) bool { return it.ReadOnly })
	if len(plan) == 0 {
		return nil
	}
	done := 0
	for _, it := range plan {
		if it.Done {
			done++
		}
	}
	a.line(fmt.Sprintf(i18n.T(a.u.Locale, i18n.AgendaPlanDone), done, len(plan)))
	for _, it := range plan {
		if !it.Done {
			a.line(planLine(a.u.Locale, it, a.loc))
		}
	}
	a.text.WriteString("\n")
	return nil
}

// doneReview lists what was done today with the time spent on each; if some has no
// time, the agenda offers to log it.
func (h *Handlers) doneReview(ctx context.Context, a *agendaWriter, day gtd.Day) error {
	done, err := h.gtd.DoneOn(ctx, a.u.ID, day)
	if err != nil {
		return err
	}
	if len(done) == 0 {
		a.line(i18n.T(a.u.Locale, i18n.AgendaNothingDone))
		return nil
	}
	a.line(fmt.Sprintf(i18n.T(a.u.Locale, i18n.AgendaDone), len(done)))
	unlogged := false
	for i, d := range done {
		unlogged = unlogged || d.Spent == 0
		if i >= agendaSize {
			continue
		}
		line := "• " + shorten(d.Content, maxListedContent)
		if d.Spent > 0 {
			line += " · " + formatSpent(a.u.Locale, d.Spent)
		}
		a.line(line)
	}
	a.more(len(done) > agendaSize)
	if unlogged {
		a.action = &Button{Text: i18n.T(a.u.Locale, i18n.LogTimeButton), Data: todayPrefix + "L"}
	}
	return nil
}

// timeReview is the time logged today and the timer left running, if any.
func (h *Handlers) timeReview(ctx context.Context, a *agendaWriter, day gtd.Day) error {
	total, err := h.gtd.TimeOn(ctx, a.u.ID, day, a.now)
	if err != nil {
		return err
	}
	if total > 0 {
		a.line(fmt.Sprintf(i18n.T(a.u.Locale, i18n.AgendaTime), formatSpent(a.u.Locale, total)))
	}
	timer, running, err := h.gtd.RunningTimer(ctx, a.u.ID)
	if err != nil {
		return err
	}
	if running {
		a.line(fmt.Sprintf(i18n.T(a.u.Locale, i18n.AgendaTimerRunning),
			shorten(timer.Content, maxListedContent), timer.StartedAt.In(a.loc).Format("15:04")))
	}
	return nil
}

// dueBetween returns the open items of list due (or expected) in [from, to); a zero
// from is open.
func (h *Handlers) dueBetween(ctx context.Context, u identity.User, list gtd.List, from, to time.Time) ([]gtd.Entry, bool, error) {
	return h.gtd.FilteredPage(ctx, u.ID, list, gtd.Filter{TimeBy: gtd.ByDue, From: from, To: to}, agendaSize)
}

// agendaWriter builds an agenda message and the links to its calls.
type agendaWriter struct {
	u      identity.User
	now    time.Time
	loc    *time.Location
	text   strings.Builder
	n      int // calendar entries numbered so far
	calls  []Button
	action *Button // under the calls: plan the day (morning) or log time (evening)
}

func (a *agendaWriter) title(s string) { a.text.WriteString("\n\n" + s) }

func (a *agendaWriter) line(s string) { a.text.WriteString("\n" + s) }

func (a *agendaWriter) more(more bool) {
	if more {
		a.line("…")
	}
}

// calendar lists calendar entries, or empty if there are none (and empty is set).
func (a *agendaWriter) calendar(entries []gtd.Entry, more bool, empty i18n.Key) {
	if len(entries) == 0 && empty != "" {
		a.line(i18n.T(a.u.Locale, empty))
		return
	}
	for _, e := range entries {
		a.n++
		n := strconv.Itoa(a.n)
		a.line(n + ". " + a.calendarLine(e))
		if e.MeetingURL != "" {
			a.calls = append(a.calls, Button{Text: "🎥 " + n, URL: e.MeetingURL})
		}
	}
	a.more(more)
}

// calendarLine is "10:00 — 🎥 standup · 📍 Room 4"; an entry of another day shows its date.
func (a *agendaWriter) calendarLine(e gtd.Entry) string {
	due := e.DueAt.In(a.loc)
	var when string
	switch {
	case !sameDay(due, a.now.In(a.loc)) && !sameDay(due, a.now.In(a.loc).AddDate(0, 0, 1)):
		when = formatDate(e.DueAt, !e.DueAllDay, a.now, a.loc)
	case e.DueAllDay:
		when = i18n.T(a.u.Locale, i18n.AgendaAllDay)
	default:
		when = due.Format("15:04")
	}
	line := when + " — " + shorten(e.Content, maxListedContent)
	if e.MeetingURL != "" {
		line = when + " — 🎥 " + shorten(e.Content, maxListedContent)
	}
	if e.Location != "" {
		line += " · 📍 " + shorten(e.Location, maxListedContent)
	}
	return line
}

func sameDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.YearDay() == b.YearDay()
}
