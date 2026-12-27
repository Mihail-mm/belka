package telegram

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
)

// Browsing lists. Callback data:
//
//	"pg:<view>:<page>"         show a page of a list
//	"dn:<view>:<page>:<item>"  complete the item, then show that page again

// view is a browsable list; its value is the code used in callback data.
type view string

const (
	viewNext     view = "n"
	viewWaiting  view = "w"
	viewCalendar view = "c"
	viewSomeday  view = "s"
	viewNotes    view = "o"
	viewProjects view = "p"
	viewTrash    view = "t"
)

// browseCommands are the list commands, in menu order.
var browseCommands = []struct {
	command string
	view    view
}{
	{"/next", viewNext},
	{"/waiting", viewWaiting},
	{"/calendar", viewCalendar},
	{"/someday", viewSomeday},
	{"/notes", viewNotes},
	{"/projects", viewProjects},
	{"/trash", viewTrash},
}

// browseView returns the view a command opens.
func browseView(command string) (view, bool) {
	for _, c := range browseCommands {
		if c.command == command {
			return c.view, true
		}
	}
	return "", false
}

var (
	viewTitles = map[view]i18n.Key{
		viewNext:     i18n.DestNext,
		viewWaiting:  i18n.DestWaiting,
		viewCalendar: i18n.DestCalendar,
		viewSomeday:  i18n.DestSomeday,
		viewNotes:    i18n.DestNotes,
		viewProjects: i18n.DestProject,
		viewTrash:    i18n.DestTrash,
	}
	viewLists = map[view]gtd.List{
		viewNext:     gtd.ListNext,
		viewWaiting:  gtd.ListWaiting,
		viewCalendar: gtd.ListCalendar,
		viewSomeday:  gtd.ListSomeday,
		viewNotes:    gtd.ListNotes,
		viewTrash:    gtd.ListTrash,
	}
	// completable views get a "✓ N" button per item.
	completable = map[view]bool{viewNext: true, viewWaiting: true, viewCalendar: true}
)

const (
	pagePrefix       = "pg:"
	donePrefix       = "dn:"
	pageSize         = 10
	maxListedContent = 100 // a page must fit into one Telegram message (4096 characters)
	buttonsInRow     = 5
)

// Browse shows the first page of a list.
func (h *Handlers) Browse(ctx context.Context, telegramID int64, v view) (Response, error) {
	u, ok, err := h.user(ctx, telegramID)
	if err != nil || !ok {
		return startFirst(err)
	}
	r, err := h.listPage(ctx, u, v, 0)
	if err != nil {
		return Response{}, err
	}
	return send(r), nil
}

// showPage turns the page of a list on a ◀ / ▶ press.
func (h *Handlers) showPage(ctx context.Context, u identity.User, data string) (Response, error) {
	parts := strings.Split(strings.TrimPrefix(data, pagePrefix), ":")
	if len(parts) != 2 {
		return Response{}, fmt.Errorf("bad page callback %q", data)
	}
	v, page, err := parseViewPage(parts[0], parts[1])
	if err != nil {
		return Response{}, err
	}
	r, err := h.listPage(ctx, u, v, page)
	if err != nil {
		return Response{}, err
	}
	return Response{Replace: &r}, nil
}

// complete marks an item done on a "✓ N" press and shows the page again.
// An item already done or deleted elsewhere just refreshes the page.
func (h *Handlers) complete(ctx context.Context, u identity.User, data string) (Response, error) {
	parts := strings.Split(strings.TrimPrefix(data, donePrefix), ":")
	if len(parts) != 3 {
		return Response{}, fmt.Errorf("bad done callback %q", data)
	}
	v, page, err := parseViewPage(parts[0], parts[1])
	if err != nil {
		return Response{}, err
	}
	if !completable[v] {
		return Response{}, fmt.Errorf("view %q has no done buttons: %q", v, data)
	}
	itemID, err := decodeID(parts[2])
	if err != nil {
		return Response{}, err
	}

	notice, err := h.completeItem(ctx, u, itemID)
	if err != nil {
		return Response{}, err
	}
	r, err := h.listPage(ctx, u, v, page)
	if err != nil {
		return Response{}, err
	}
	if notice != "" {
		r.Text = notice + "\n\n" + r.Text
	}
	return Response{Replace: &r}, nil
}

// completeItem completes the item and returns the confirmation, or "" if it was not open.
func (h *Handlers) completeItem(ctx context.Context, u identity.User, itemID uuid.UUID) (string, error) {
	item, err := h.gtd.Item(ctx, u.ID, itemID)
	if errors.Is(err, gtd.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	err = h.gtd.Complete(ctx, u.ID, itemID)
	if errors.Is(err, gtd.ErrNotOpen) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(i18n.T(u.Locale, i18n.Completed), shorten(item.Content, maxListedContent)), nil
}

func parseViewPage(code, pageText string) (view, int, error) {
	v := view(code)
	if _, ok := viewTitles[v]; !ok {
		return "", 0, fmt.Errorf("unknown view %q", code)
	}
	page, err := strconv.Atoi(pageText)
	if err != nil || page < 0 {
		return "", 0, fmt.Errorf("bad page %q", pageText)
	}
	return v, page, nil
}

// listPage renders page of a view. A page emptied meanwhile falls back to the previous one.
func (h *Handlers) listPage(ctx context.Context, u identity.User, v view, page int) (Reply, error) {
	if v == viewProjects {
		return h.projectsPage(ctx, u, page)
	}
	entries, more, err := h.gtd.ListPage(ctx, u.ID, viewLists[v], page, pageSize)
	if err != nil {
		return Reply{}, err
	}
	if len(entries) == 0 && page > 0 {
		return h.listPage(ctx, u, v, page-1)
	}
	loc, err := time.LoadLocation(u.Timezone)
	if err != nil {
		return Reply{}, fmt.Errorf("load timezone %q: %w", u.Timezone, err)
	}
	now := h.now()

	var b strings.Builder
	b.WriteString(i18n.T(u.Locale, viewTitles[v]) + "\n")
	if len(entries) == 0 {
		b.WriteString("\n" + i18n.T(u.Locale, i18n.ListEmpty))
	}
	var done, restores, removes, stops, shows, calls []Button
	for i, e := range entries {
		if v == viewNext && (i == 0 || e.ContextName != entries[i-1].ContextName) {
			if i > 0 {
				b.WriteString("\n")
			}
			b.WriteString("\n" + e.ContextName + ":")
		}
		n := strconv.Itoa(page*pageSize + i + 1)
		b.WriteString("\n" + n + ". " + entryLine(u, v, e, now, loc))
		if completable[v] && !e.ReadOnly {
			done = append(done, Button{Text: "✓ " + n, Data: donePrefix + string(v) + ":" + strconv.Itoa(page) + ":" + encodeID(e.ID)})
		}
		if v == viewCalendar && e.Recurrence != "" && !e.ReadOnly {
			stops = append(stops, stopRepeatButton(page, e, n))
		}
		if v == viewTrash {
			restore, remove := trashButtons(page, e, n)
			restores, removes = append(restores, restore), append(removes, remove)
		}
		if e.Cover != nil {
			shows = append(shows, Button{Text: "🖼 " + n, Data: showMediaPrefix + encodeID(e.ID)})
		}
		if e.MeetingURL != "" {
			calls = append(calls, Button{Text: "🎥 " + n, URL: e.MeetingURL})
		}
	}

	keyboard := append(buttonRows(done), buttonRows(restores)...)
	keyboard = append(keyboard, buttonRows(removes)...)
	keyboard = append(keyboard, buttonRows(stops)...)
	keyboard = append(keyboard, buttonRows(shows)...)
	keyboard = append(keyboard, buttonRows(calls)...)
	if nav := navRow(v, page, more); nav != nil {
		keyboard = append(keyboard, nav)
	}
	if v == viewCalendar {
		sync, err := h.syncRow(ctx, u, page)
		if err != nil {
			return Reply{}, err
		}
		if sync != nil {
			keyboard = append(keyboard, sync)
		}
	}
	return Reply{Text: b.String(), Keyboard: h.withBoard(keyboard, u.Locale)}, nil
}

// buttonRows lays buttons out buttonsInRow per row.
func buttonRows(buttons []Button) [][]Button {
	var rows [][]Button
	for len(buttons) > 0 {
		row := buttons[:min(buttonsInRow, len(buttons))]
		rows = append(rows, row)
		buttons = buttons[len(row):]
	}
	return rows
}

func entryLine(u identity.User, v view, e gtd.Entry, now time.Time, loc *time.Location) string {
	content := shorten(e.Content, maxListedContent)
	if e.Cover != nil {
		content = "🖼 " + content
	}
	if e.MeetingURL != "" {
		content = "🎥 " + content
	}
	switch v {
	case viewNext:
		if e.ProjectTitle != "" {
			return content + " · " + shorten(e.ProjectTitle, maxListedContent)
		}
		return content
	case viewWaiting:
		who, since := shorten(e.WaitingFor, maxListedContent), formatDate(e.WaitingSince, false, now, loc)
		if e.WaitingExpectedAt.IsZero() {
			return fmt.Sprintf(i18n.T(u.Locale, i18n.WaitingLine), content, who, since)
		}
		line := fmt.Sprintf(i18n.T(u.Locale, i18n.WaitingLineExpected), content, who, since,
			formatDate(e.WaitingExpectedAt, false, now, loc))
		if dayPassed(e.WaitingExpectedAt, now, loc) {
			return "⚠ " + line
		}
		return line
	case viewTrash:
		return content + " · " + formatDate(e.TrashedAt, false, now, loc)
	case viewCalendar:
		line := formatDate(e.DueAt, !e.DueAllDay, now, loc) + " — " + content
		if e.Recurrence != "" {
			line += " · ↻ " + recurrenceLabel(u.Locale, e.Recurrence)
		}
		if !e.ReadOnly && overdue(e, now, loc) { // a past Google event needs no action
			return "⚠ " + line
		}
		return line
	default:
		return content
	}
}

func recurrenceLabel(locale i18n.Locale, rule string) string {
	switch rule {
	case "daily":
		return i18n.T(locale, i18n.RepeatDaily)
	case "weekly":
		return i18n.T(locale, i18n.RepeatWeekly)
	case "monthly":
		return i18n.T(locale, i18n.RepeatMonthly)
	}
	return ""
}

// formatDate shows t as DD.MM[.YYYY][ HH:MM] in loc; the year only if it is not the current one.
func formatDate(t time.Time, withTime bool, now time.Time, loc *time.Location) string {
	t = t.In(loc)
	layout := "02.01"
	if t.Year() != now.In(loc).Year() {
		layout = "02.01.2006"
	}
	if withTime {
		layout += " 15:04"
	}
	return t.Format(layout)
}

// overdue reports whether a calendar entry's time has passed; an all-day entry lasts
// until the next midnight in loc (a local day may be 23 or 25 hours long).
func overdue(e gtd.Entry, now time.Time, loc *time.Location) bool {
	if e.DueAllDay {
		return dayPassed(e.DueAt, now, loc)
	}
	return e.DueAt.Before(now)
}

// dayPassed reports whether the local day starting at midnight day is over.
func dayPassed(day, now time.Time, loc *time.Location) bool {
	return !now.Before(day.In(loc).AddDate(0, 0, 1))
}

func (h *Handlers) projectsPage(ctx context.Context, u identity.User, page int) (Reply, error) {
	projects, more, err := h.gtd.ActiveProjects(ctx, u.ID, page, pageSize)
	if err != nil {
		return Reply{}, err
	}
	if len(projects) == 0 && page > 0 {
		return h.projectsPage(ctx, u, page-1)
	}
	var b strings.Builder
	b.WriteString(i18n.T(u.Locale, i18n.DestProject) + "\n")
	if len(projects) == 0 {
		b.WriteString("\n" + i18n.T(u.Locale, i18n.ListEmpty))
	}
	stuck := false
	for i, p := range projects {
		mark := ""
		if p.NextActions == 0 {
			mark, stuck = "⚠ ", true
		}
		b.WriteString("\n" + strconv.Itoa(page*pageSize+i+1) + ". " + mark + shorten(p.Title, maxListedContent))
	}
	if stuck {
		b.WriteString("\n\n" + i18n.T(u.Locale, i18n.NoNextAction))
	}
	var keyboard [][]Button
	if nav := navRow(viewProjects, page, more); nav != nil {
		keyboard = append(keyboard, nav)
	}
	return Reply{Text: b.String(), Keyboard: h.withBoard(keyboard, u.Locale)}, nil
}

// navRow returns the ◀ / ▶ buttons, or nil if the list has a single page.
func navRow(v view, page int, more bool) []Button {
	var row []Button
	if page > 0 {
		row = append(row, Button{Text: "◀", Data: pagePrefix + string(v) + ":" + strconv.Itoa(page-1)})
	}
	if more {
		row = append(row, Button{Text: "▶", Data: pagePrefix + string(v) + ":" + strconv.Itoa(page+1)})
	}
	return row
}
