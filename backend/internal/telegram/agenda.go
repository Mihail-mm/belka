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
// by today) or the evening one (what was done today, tomorrow's calendar). Calendar
// entries are numbered across the message, and each video call gets a "🎥 N" link.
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
	l := now.In(loc)
	today := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
	a := agendaWriter{u: u, now: now, loc: loc}
	switch kind {
	case rituals.KindMorning:
		err = h.morningAgenda(ctx, &a, today)
	case rituals.KindEvening:
		err = h.eveningAgenda(ctx, &a, today)
	default:
		err = fmt.Errorf("not an agenda: %q", kind)
	}
	if err != nil {
		return Reply{}, err
	}
	return Reply{Text: strings.TrimSpace(a.text.String()), Keyboard: h.withBoard(buttonRows(a.calls), u.Locale)}, nil
}

func (h *Handlers) morningAgenda(ctx context.Context, a *agendaWriter, today time.Time) error {
	tomorrow := today.AddDate(0, 0, 1)
	calendar, more, err := h.dueBetween(ctx, a.u, gtd.ListCalendar, today, tomorrow)
	if err != nil {
		return err
	}
	a.title(fmt.Sprintf(i18n.T(a.u.Locale, i18n.AgendaMorning), a.day(today)))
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
	return nil
}

func (h *Handlers) eveningAgenda(ctx context.Context, a *agendaWriter, today time.Time) error {
	tomorrow := today.AddDate(0, 0, 1)
	done, err := h.gtd.CompletedBetween(ctx, a.u.ID, today, tomorrow)
	if err != nil {
		return err
	}
	a.title(i18n.T(a.u.Locale, i18n.AgendaEvening))
	if len(done) == 0 {
		a.line(i18n.T(a.u.Locale, i18n.AgendaNothingDone))
	} else {
		a.line(fmt.Sprintf(i18n.T(a.u.Locale, i18n.AgendaDone), len(done)))
		for _, content := range done[:min(len(done), agendaSize)] {
			a.line("• " + shorten(content, maxListedContent))
		}
		a.more(len(done) > agendaSize)
	}

	calendar, more, err := h.dueBetween(ctx, a.u, gtd.ListCalendar, tomorrow, tomorrow.AddDate(0, 0, 1))
	if err != nil {
		return err
	}
	a.title(fmt.Sprintf(i18n.T(a.u.Locale, i18n.AgendaTomorrow), a.day(tomorrow)))
	a.calendar(calendar, more, i18n.AgendaNothingTomorrow)
	return nil
}

// dueBetween returns the open items of list due (or expected) in [from, to); a zero
// from is open.
func (h *Handlers) dueBetween(ctx context.Context, u identity.User, list gtd.List, from, to time.Time) ([]gtd.Entry, bool, error) {
	return h.gtd.FilteredPage(ctx, u.ID, list, gtd.Filter{TimeBy: gtd.ByDue, From: from, To: to}, agendaSize)
}

// agendaWriter builds an agenda message and the links to its calls.
type agendaWriter struct {
	u     identity.User
	now   time.Time
	loc   *time.Location
	text  strings.Builder
	n     int // calendar entries numbered so far
	calls []Button
}

func (a *agendaWriter) title(s string) { a.text.WriteString("\n\n" + s) }

func (a *agendaWriter) line(s string) { a.text.WriteString("\n" + s) }

func (a *agendaWriter) more(more bool) {
	if more {
		a.line("…")
	}
}

// day is "Thu 17.12".
func (a *agendaWriter) day(d time.Time) string {
	return i18n.WeekdaysShort[a.u.Locale][d.Weekday()] + " " + d.Format("02.01")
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
