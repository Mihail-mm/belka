package telegram

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
	"github.com/Mihail-mm/belka/backend/internal/scheduler"
)

// Waiting follow-ups. Clarifying an item as someone else's asks whom it waits for, then
// by when the answer is expected; a follow-up reminder comes at 09:00 of that day.
// Callback data:
//
//	"we:<days>:<item>"   the answer is expected in that many days (1, 3 or 7); 0: no date
//	"we:o:<item>"        another date: asks to type it
//	"wp:<days>:<item>"   the follow-up's snooze: expected in that many days (1, 3 or 7)
//
// "we" buttons finish the dialog that holds the name. Once the item is sorted they answer
// "already sorted"; if the dialog is gone or about something else, they ask for the name again.
const (
	expectedPrefix = "we:"
	postponePrefix = "wp:"
	otherDate      = "o"
)

// expectedDays are the choices of the expected date and of the follow-up's snooze.
var expectedDays = []int{1, 3, 7}

var (
	expectedLabels = map[int]i18n.Key{1: i18n.ExpectedTomorrow, 3: i18n.ExpectedIn3Days, 7: i18n.ExpectedInAWeek}
	postponeLabels = map[int]i18n.Key{1: i18n.PostponeDay, 3: i18n.Postpone3Days, 7: i18n.PostponeWeek}
)

// expectedIn returns the local midnight days after the day of now.
func expectedIn(now time.Time, loc *time.Location, days int) time.Time {
	t := now.In(loc)
	return time.Date(t.Year(), t.Month(), t.Day()+days, 0, 0, 0, 0, loc)
}

// answerWaitingFor takes whom the item waits for and asks by when the answer is expected.
func (h *Handlers) answerWaitingFor(ctx context.Context, u identity.User, d Dialog, item gtd.Item, who string) (Response, error) {
	d.WaitingFor, d.Step = who, stepWaitingChoice
	if err := h.dialogs.Save(ctx, u.ID, d); err != nil {
		return Response{}, err
	}
	data := func(choice string) string { return expectedPrefix + choice + ":" + encodeID(item.ID) }
	days := make([]Button, 0, len(expectedDays))
	for _, n := range expectedDays {
		days = append(days, Button{Text: i18n.T(u.Locale, expectedLabels[n]), Data: data(strconv.Itoa(n))})
	}
	return send(Reply{
		Text: shown(item.Content) + "\n\n" + i18n.T(u.Locale, i18n.AskExpected),
		Keyboard: [][]Button{
			days,
			{
				{Text: i18n.T(u.Locale, i18n.NoDateButton), Data: data("0")},
				{Text: i18n.T(u.Locale, i18n.OtherDateButton), Data: data(otherDate)},
			},
		},
	}), nil
}

// chooseExpected finishes a waiting item with the chosen expected date, or asks to type one.
func (h *Handlers) chooseExpected(ctx context.Context, u identity.User, data string) (Response, error) {
	choice, itemCode, ok := strings.Cut(strings.TrimPrefix(data, expectedPrefix), ":")
	if !ok {
		return Response{}, fmt.Errorf("bad expected date callback %q", data)
	}
	itemID, err := decodeID(itemCode)
	if err != nil {
		return Response{}, err
	}
	days := 0
	if choice != otherDate {
		if days, err = strconv.Atoi(choice); err != nil || (days != 0 && !slices.Contains(expectedDays, days)) {
			return Response{}, fmt.Errorf("bad expected date callback %q", data)
		}
	}

	d, err := h.dialogs.Load(ctx, u.ID)
	if err != nil {
		return Response{}, err
	}
	item, open, err := h.openInboxItem(ctx, u, itemID)
	if err != nil {
		return Response{}, err
	}
	if !open {
		return alreadySorted(u, h.dialogs.Clear(ctx, u.ID))
	}
	if (d.Step != stepWaitingChoice && d.Step != stepWaitingDate) || d.ItemID != itemID {
		// The name is gone (/cancel, another question): like any clarify button, start over with this item.
		return h.expectInput(ctx, u, item, Dialog{Step: stepWaitingFor}, i18n.AskWaitingFor)
	}
	if choice == otherDate {
		d.Step = stepWaitingDate
		return h.expectInput(ctx, u, item, d, i18n.AskExpectedDate)
	}

	var expectedAt time.Time
	if days > 0 {
		loc, err := time.LoadLocation(u.Timezone)
		if err != nil {
			return Response{}, fmt.Errorf("load timezone %q: %w", u.Timezone, err)
		}
		expectedAt = expectedIn(h.now(), loc, days)
	}
	resp, err := h.decide(ctx, u, item, gtd.Waiting{For: d.WaitingFor, ExpectedAt: expectedAt}, i18n.DestWaiting, true)
	if err != nil {
		return Response{}, err
	}
	if err := h.dialogs.Clear(ctx, u.ID); err != nil {
		return Response{}, err
	}
	return resp, nil
}

// answerExpectedDate finishes a waiting item with the typed expected date; a typed time is ignored.
func (h *Handlers) answerExpectedDate(ctx context.Context, u identity.User, d Dialog, item gtd.Item, text string) (Response, error) {
	loc, err := time.LoadLocation(u.Timezone)
	if err != nil {
		return Response{}, fmt.Errorf("load timezone %q: %w", u.Timezone, err)
	}
	at, _, err := parseDue(text, h.now(), loc)
	switch {
	case errors.Is(err, errBadDate):
		return send(promptFor(u, i18n.BadDate)), nil
	case errors.Is(err, errPastDate):
		return send(promptFor(u, i18n.PastDate)), nil
	case err != nil:
		return Response{}, err
	}
	at = at.In(loc)
	expectedAt := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, loc)
	return h.finishInput(ctx, u, item, gtd.Waiting{For: d.WaitingFor, ExpectedAt: expectedAt}, i18n.DestWaiting)
}

// followupMessage asks whether the answer to a waiting item has come, on its expected day.
// "Received" is the waiting list's "✓": it completes the item and shows the list in its place.
func followupMessage(r scheduler.Reminder, now time.Time) (Reply, error) {
	loc, err := time.LoadLocation(r.Timezone)
	if err != nil {
		return Reply{}, fmt.Errorf("load timezone %q: %w", r.Timezone, err)
	}
	snooze := make([]Button, 0, len(expectedDays))
	for _, n := range expectedDays {
		snooze = append(snooze, Button{
			Text: i18n.T(r.Locale, postponeLabels[n]),
			Data: postponePrefix + strconv.Itoa(n) + ":" + encodeID(r.ItemID),
		})
	}
	return Reply{
		Text: fmt.Sprintf(i18n.T(r.Locale, i18n.FollowupDue), formatDate(r.WaitingExpectedAt, false, now, loc),
			shown(r.ItemContent), shorten(r.WaitingFor, maxListedContent)),
		Keyboard: [][]Button{
			{{Text: i18n.T(r.Locale, i18n.ReceivedButton), Data: donePrefix + string(viewWaiting) + ":0:" + encodeID(r.ItemID)}},
			snooze,
		},
	}, nil
}

// postponeFollowup moves a waiting item's expected date on a snooze press and says when
// the follow-up comes again. An item no longer waiting answers "already sorted".
func (h *Handlers) postponeFollowup(ctx context.Context, u identity.User, data string) (Response, error) {
	daysText, itemCode, ok := strings.Cut(strings.TrimPrefix(data, postponePrefix), ":")
	if !ok {
		return Response{}, fmt.Errorf("bad postpone callback %q", data)
	}
	days, err := strconv.Atoi(daysText)
	if err != nil || !slices.Contains(expectedDays, days) {
		return Response{}, fmt.Errorf("bad postpone callback %q", data)
	}
	itemID, err := decodeID(itemCode)
	if err != nil {
		return Response{}, err
	}
	item, err := h.gtd.Item(ctx, u.ID, itemID)
	if errors.Is(err, gtd.ErrNotFound) {
		return alreadySorted(u, nil)
	}
	if err != nil {
		return Response{}, err
	}
	loc, err := time.LoadLocation(u.Timezone)
	if err != nil {
		return Response{}, fmt.Errorf("load timezone %q: %w", u.Timezone, err)
	}
	now := h.now()
	expectedAt := expectedIn(now, loc, days)
	err = h.gtd.SetWaitingExpected(ctx, u.ID, itemID, expectedAt)
	if errors.Is(err, gtd.ErrNotOpen) {
		return alreadySorted(u, nil)
	}
	if err != nil {
		return Response{}, err
	}
	r := Reply{Text: fmt.Sprintf(i18n.T(u.Locale, i18n.FollowupPostponed),
		formatDate(expectedAt, false, now, loc), shown(item.Content))}
	return Response{Replace: &r}, nil
}
