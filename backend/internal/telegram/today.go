package telegram

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
)

// The day plan and the time log (/today). Callback data:
//
//	"td:v"                       show the day
//	"td:s:<item>"                start the timer on an item
//	"td:x"                       stop the timer
//	"td:d:<item>"                complete an item of the plan
//	"td:P"                       choose the day's next actions in a new message;
//	"td:p:<page>"                in place; "td:t:<page>:<item>" adds or removes one
//	"td:L"                       ask, in a new message, how long the items done today
//	"td:l:<skip>"                took (skipping the first skip of those without time);
//	"td:l:<skip>:<item>:<min>"   logs the answer
const todayPrefix = "td:"

// spentChoices are the durations offered when logging time afterwards, in minutes.
var spentChoices = []int{15, 30, 45, 60, 90, 120, 180}

// Today shows the day plan, the running timer and the time logged today.
func (h *Handlers) Today(ctx context.Context, telegramID int64) (Response, error) {
	u, ok, err := h.user(ctx, telegramID)
	if err != nil || !ok {
		return startFirst(err)
	}
	r, err := h.todayView(ctx, u, "")
	if err != nil {
		return Response{}, err
	}
	return send(r), nil
}

// today handles the buttons of the day plan and the time log.
func (h *Handlers) today(ctx context.Context, u identity.User, data string) (Response, error) {
	parts := strings.Split(strings.TrimPrefix(data, todayPrefix), ":")
	day, err := h.localDay(u)
	if err != nil {
		return Response{}, err
	}
	switch {
	case parts[0] == "v" && len(parts) == 1:
		return h.replaceToday(ctx, u, "")
	case parts[0] == "s" && len(parts) == 2:
		return h.startTimer(ctx, u, parts[1], day)
	case parts[0] == "x" && len(parts) == 1:
		return h.stopTimer(ctx, u)
	case parts[0] == "d" && len(parts) == 2:
		itemID, err := decodeID(parts[1])
		if err != nil {
			return Response{}, err
		}
		notice, err := h.completeItem(ctx, u, itemID)
		if err != nil {
			return Response{}, err
		}
		return h.replaceToday(ctx, u, notice)
	case parts[0] == "P" && len(parts) == 1:
		r, err := h.planPicker(ctx, u, day, 0)
		return send(r), err
	case parts[0] == "p" && len(parts) == 2:
		page, err := strconv.Atoi(parts[1])
		if err != nil || page < 0 {
			return Response{}, fmt.Errorf("bad plan page in %q", data)
		}
		r, err := h.planPicker(ctx, u, day, page)
		return Response{Replace: &r}, err
	case parts[0] == "t" && len(parts) == 3:
		return h.togglePlan(ctx, u, day, parts[1], parts[2])
	case parts[0] == "L" && len(parts) == 1:
		r, err := h.askSpent(ctx, u, day, 0)
		return send(r), err
	case parts[0] == "l" && (len(parts) == 2 || len(parts) == 4):
		return h.logSpent(ctx, u, day, parts[1:])
	default:
		return Response{}, fmt.Errorf("unknown today callback %q", data)
	}
}

func (h *Handlers) localDay(u identity.User) (gtd.Day, error) {
	loc, err := time.LoadLocation(u.Timezone)
	if err != nil {
		return gtd.Day{}, fmt.Errorf("load timezone %q: %w", u.Timezone, err)
	}
	return gtd.LocalDay(h.now(), loc), nil
}

func (h *Handlers) replaceToday(ctx context.Context, u identity.User, notice string) (Response, error) {
	r, err := h.todayView(ctx, u, notice)
	if err != nil {
		return Response{}, err
	}
	return Response{Replace: &r}, nil
}

// todayView renders the day plan: the day's calendar and the chosen next actions,
// each with the time spent on it today, and buttons to start the timer (▶ N), to
// complete (✓ N), to stop the timer and to choose the day's next actions.
func (h *Handlers) todayView(ctx context.Context, u identity.User, notice string) (Reply, error) {
	loc, err := time.LoadLocation(u.Timezone)
	if err != nil {
		return Reply{}, fmt.Errorf("load timezone %q: %w", u.Timezone, err)
	}
	now := h.now()
	day := gtd.LocalDay(now, loc)
	plan, err := h.gtd.DayPlan(ctx, u.ID, day, now)
	if err != nil {
		return Reply{}, err
	}
	timer, running, err := h.gtd.RunningTimer(ctx, u.ID)
	if err != nil {
		return Reply{}, err
	}
	total, err := h.gtd.TimeOn(ctx, u.ID, day, now)
	if err != nil {
		return Reply{}, err
	}

	var b strings.Builder
	if notice != "" {
		b.WriteString(notice + "\n\n")
	}
	fmt.Fprintf(&b, i18n.T(u.Locale, i18n.TodayTitle), dayName(u.Locale, day.From))
	if len(plan) == 0 {
		b.WriteString("\n" + i18n.T(u.Locale, i18n.TodayEmpty))
	}
	var starts, dones, calls []Button
	for i, it := range plan {
		n := strconv.Itoa(i + 1)
		b.WriteString("\n" + n + ". " + planLine(u.Locale, it, loc))
		if !it.Done && !it.Running {
			starts = append(starts, Button{Text: "▶ " + n, Data: todayPrefix + "s:" + encodeID(it.ID)})
		}
		if !it.Done && !it.ReadOnly {
			dones = append(dones, Button{Text: "✓ " + n, Data: todayPrefix + "d:" + encodeID(it.ID)})
		}
		if it.MeetingURL != "" && !it.Done {
			calls = append(calls, Button{Text: "🎥 " + n, URL: it.MeetingURL})
		}
	}
	if running {
		b.WriteString("\n\n" + fmt.Sprintf(i18n.T(u.Locale, i18n.TodayRunning),
			shorten(timer.Content, maxListedContent), formatSpent(u.Locale, now.Sub(timer.StartedAt))))
	}
	if total > 0 {
		b.WriteString("\n" + fmt.Sprintf(i18n.T(u.Locale, i18n.TodayTotal), formatSpent(u.Locale, total)))
	}

	keyboard := append(buttonRows(starts), buttonRows(dones)...)
	if running {
		keyboard = append(keyboard, []Button{{Text: i18n.T(u.Locale, i18n.StopButton), Data: todayPrefix + "x"}})
	}
	keyboard = append(keyboard, buttonRows(calls)...)
	keyboard = append(keyboard, []Button{{Text: i18n.T(u.Locale, i18n.PlanButton), Data: todayPrefix + "p:0"}})
	return Reply{Text: strings.TrimSpace(b.String()), Keyboard: h.withBoard(keyboard, u.Locale)}, nil
}

// planLine is "✓ 10:00 — standup · 25 min": done, running (⏱) or not (☐), the time
// of a calendar item, the text and the time spent today.
func planLine(l i18n.Locale, it gtd.PlanItem, loc *time.Location) string {
	mark := "☐ "
	switch {
	case it.Done:
		mark = "✓ "
	case it.Running:
		mark = "⏱ "
	}
	line := mark
	if it.List == gtd.ListCalendar {
		when := it.DueAt.In(loc).Format("15:04")
		if it.DueAllDay {
			when = i18n.T(l, i18n.AgendaAllDay)
		}
		line += when + " — "
	}
	line += shorten(it.Content, maxListedContent)
	if it.Spent > 0 {
		line += " · " + formatSpent(l, it.Spent)
	}
	return line
}

func (h *Handlers) startTimer(ctx context.Context, u identity.User, id string, day gtd.Day) (Response, error) {
	itemID, err := decodeID(id)
	if err != nil {
		return Response{}, err
	}
	// An item done or deleted meanwhile just refreshes the day.
	if err := h.gtd.StartTimer(ctx, u.ID, itemID, day); err != nil && !errors.Is(err, gtd.ErrNotOpen) {
		return Response{}, err
	}
	return h.replaceToday(ctx, u, "")
}

func (h *Handlers) stopTimer(ctx context.Context, u identity.User) (Response, error) {
	timer, running, err := h.gtd.RunningTimer(ctx, u.ID)
	if err != nil {
		return Response{}, err
	}
	if !running {
		return h.replaceToday(ctx, u, "")
	}
	if _, err := h.gtd.StopTimer(ctx, u.ID); err != nil {
		return Response{}, err
	}
	notice := fmt.Sprintf(i18n.T(u.Locale, i18n.TimerStopped),
		shorten(timer.Content, maxListedContent), formatSpent(u.Locale, h.now().Sub(timer.StartedAt)))
	return h.replaceToday(ctx, u, notice)
}

// planPicker lists a page of the next actions with a ☑/☐ button each: pressing one
// adds it to the day's plan or takes it out.
func (h *Handlers) planPicker(ctx context.Context, u identity.User, day gtd.Day, page int) (Reply, error) {
	entries, more, err := h.gtd.ListPage(ctx, u.ID, gtd.ListNext, page, pageSize)
	if err != nil {
		return Reply{}, err
	}
	if len(entries) == 0 && page > 0 {
		return h.planPicker(ctx, u, day, page-1)
	}
	plan, err := h.gtd.DayPlan(ctx, u.ID, day, h.now())
	if err != nil {
		return Reply{}, err
	}
	planned := make(map[uuid.UUID]bool, len(plan))
	for _, it := range plan {
		planned[it.ID] = true
	}

	text := i18n.T(u.Locale, i18n.PlanPick)
	if len(entries) == 0 {
		text = i18n.T(u.Locale, i18n.PlanNoNext)
	}
	var toggles []Button
	for i, e := range entries {
		n := strconv.Itoa(page*pageSize + i + 1)
		mark := "☐ "
		if planned[e.ID] {
			mark = "☑ "
		}
		text += "\n" + n + ". " + mark + entryLine(u, viewNext, e, h.now(), day.From.Location())
		toggles = append(toggles, Button{Text: mark + n, Data: todayPrefix + "t:" + strconv.Itoa(page) + ":" + encodeID(e.ID)})
	}
	keyboard := buttonRows(toggles)
	var nav []Button
	if page > 0 {
		nav = append(nav, Button{Text: "◀", Data: todayPrefix + "p:" + strconv.Itoa(page-1)})
	}
	if more {
		nav = append(nav, Button{Text: "▶", Data: todayPrefix + "p:" + strconv.Itoa(page+1)})
	}
	if nav != nil {
		keyboard = append(keyboard, nav)
	}
	keyboard = append(keyboard, []Button{{Text: i18n.T(u.Locale, i18n.PlanReady), Data: todayPrefix + "v"}})
	return Reply{Text: text, Keyboard: keyboard}, nil
}

func (h *Handlers) togglePlan(ctx context.Context, u identity.User, day gtd.Day, pageText, id string) (Response, error) {
	page, err := strconv.Atoi(pageText)
	if err != nil || page < 0 {
		return Response{}, fmt.Errorf("bad plan page %q", pageText)
	}
	itemID, err := decodeID(id)
	if err != nil {
		return Response{}, err
	}
	// A next action done or moved meanwhile just refreshes the page.
	if _, err := h.gtd.TogglePlan(ctx, u.ID, itemID, day); err != nil && !errors.Is(err, gtd.ErrNotOpen) {
		return Response{}, err
	}
	r, err := h.planPicker(ctx, u, day, page)
	if err != nil {
		return Response{}, err
	}
	return Response{Replace: &r}, nil
}

// unlogged returns the items done on day that have no time logged.
func (h *Handlers) unlogged(ctx context.Context, u identity.User, day gtd.Day) ([]gtd.DoneItem, error) {
	done, err := h.gtd.DoneOn(ctx, u.ID, day)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(done, func(d gtd.DoneItem) bool { return d.Spent > 0 }), nil
}

// askSpent asks how long the item done today without time took, skipping the first
// skip of them; with none left it says the time is logged.
func (h *Handlers) askSpent(ctx context.Context, u identity.User, day gtd.Day, skip int) (Reply, error) {
	pending, err := h.unlogged(ctx, u, day)
	if err != nil {
		return Reply{}, err
	}
	if skip >= len(pending) {
		total, err := h.gtd.TimeOn(ctx, u.ID, day, h.now())
		if err != nil {
			return Reply{}, err
		}
		return Reply{Text: fmt.Sprintf(i18n.T(u.Locale, i18n.TimeLogged), formatSpent(u.Locale, total))}, nil
	}
	item := pending[skip]
	prefix := todayPrefix + "l:" + strconv.Itoa(skip) + ":" + encodeID(item.ID) + ":"
	choices := make([]Button, 0, len(spentChoices))
	for _, minutes := range spentChoices {
		choices = append(choices, Button{
			Text: formatSpent(u.Locale, time.Duration(minutes)*time.Minute),
			Data: prefix + strconv.Itoa(minutes),
		})
	}
	keyboard := append(buttonRows(choices), []Button{
		{Text: i18n.T(u.Locale, i18n.SkipButton), Data: todayPrefix + "l:" + strconv.Itoa(skip+1)},
		{Text: i18n.T(u.Locale, i18n.EnoughButton), Data: todayPrefix + "v"},
	})
	return Reply{
		Text:     fmt.Sprintf(i18n.T(u.Locale, i18n.AskSpent), shorten(item.Content, maxListedContent)),
		Keyboard: keyboard,
	}, nil
}

// logSpent records an answer of askSpent ([skip, item, minutes]) or skips ([skip]),
// and asks about the next item in place.
func (h *Handlers) logSpent(ctx context.Context, u identity.User, day gtd.Day, args []string) (Response, error) {
	skip, err := strconv.Atoi(args[0])
	if err != nil || skip < 0 {
		return Response{}, fmt.Errorf("bad time log skip %q", args[0])
	}
	if len(args) == 3 {
		itemID, err := decodeID(args[1])
		if err != nil {
			return Response{}, err
		}
		minutes, err := strconv.Atoi(args[2])
		if err != nil || !slices.Contains(spentChoices, minutes) {
			return Response{}, fmt.Errorf("bad time log minutes %q", args[2])
		}
		if err := h.gtd.LogTime(ctx, u.ID, itemID, day, time.Duration(minutes)*time.Minute); err != nil && !errors.Is(err, gtd.ErrNotFound) {
			return Response{}, err
		}
	}
	r, err := h.askSpent(ctx, u, day, skip)
	if err != nil {
		return Response{}, err
	}
	return Response{Replace: &r}, nil
}

// formatSpent is "25 min", "2 h" or "1 h 5 min", rounded to the minute.
func formatSpent(l i18n.Locale, d time.Duration) string {
	minutes := int(d.Round(time.Minute) / time.Minute)
	switch {
	case minutes < 60:
		return fmt.Sprintf(i18n.T(l, i18n.SpentMinutes), minutes)
	case minutes%60 == 0:
		return fmt.Sprintf(i18n.T(l, i18n.SpentHours), minutes/60)
	default:
		return fmt.Sprintf(i18n.T(l, i18n.SpentHoursMinutes), minutes/60, minutes%60)
	}
}

// dayName is "Su 06.12".
func dayName(l i18n.Locale, d time.Time) string {
	return i18n.WeekdaysShort[l][d.Weekday()] + " " + d.Format("02.01")
}
