package telegram

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-telegram/bot"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/rituals"
	"github.com/Mihail-mm/belka/backend/internal/scheduler"
)

// processInboxData is the callback data of the daily nudge's button: it starts
// clarifying like /inbox.
const processInboxData = "ib"

// notification renders a reminder of any kind.
func notification(r scheduler.Reminder, now time.Time) (Reply, error) {
	switch r.Kind {
	case scheduler.KindItemDue:
		return reminderMessage(r, now)
	case scheduler.KindWaitingFollowup:
		return followupMessage(r, now)
	case rituals.KindDaily:
		return dailyNudge(r), nil
	case rituals.KindWeekly:
		return Reply{
			Text:     i18n.T(r.Locale, i18n.WeeklyNudge),
			Keyboard: [][]Button{{{Text: i18n.T(r.Locale, i18n.StartReviewButton), Data: reviewStartData}}},
		}, nil
	default:
		return Reply{}, fmt.Errorf("unknown reminder kind %q", r.Kind)
	}
}

// dailyNudge asks to process the Inbox, or praises an empty one.
func dailyNudge(r scheduler.Reminder) Reply {
	if r.InboxCount == 0 {
		return Reply{Text: i18n.T(r.Locale, i18n.DailyNudgeEmpty)}
	}
	return Reply{
		Text:     fmt.Sprintf(i18n.T(r.Locale, i18n.DailyNudge), r.InboxCount),
		Keyboard: [][]Button{{{Text: i18n.T(r.Locale, i18n.ProcessButton), Data: processInboxData}}},
	}
}

// reminderMessage renders a due calendar item with a done button. The button is the
// calendar's "✓": pressing it completes the item and shows the calendar in its place.
// A read-only Google event gets no button.
func reminderMessage(r scheduler.Reminder, now time.Time) (Reply, error) {
	loc, err := time.LoadLocation(r.Timezone)
	if err != nil {
		return Reply{}, fmt.Errorf("load timezone %q: %w", r.Timezone, err)
	}
	when := formatDate(r.DueAt, !r.DueAllDay, now, loc)
	reply := Reply{Text: fmt.Sprintf(i18n.T(r.Locale, i18n.ReminderDue), when, shown(r.ItemContent))}
	if !r.ReadOnly {
		reply.Keyboard = [][]Button{{{
			Text: i18n.T(r.Locale, i18n.DoneButton),
			Data: donePrefix + string(viewCalendar) + ":0:" + encodeID(r.ItemID),
		}}}
	}
	return reply, nil
}

// Notify sends a reminder; it implements scheduler.Notifier.
func (b *Bot) Notify(ctx context.Context, r scheduler.Reminder) error {
	reply, err := notification(r, time.Now())
	if err != nil {
		return err
	}
	_, err = b.api.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:      r.TelegramID, // a private chat's ID is the user's ID
		Text:        reply.Text,
		ReplyMarkup: inlineKeyboard(reply.Keyboard),
	})
	if errors.Is(err, bot.ErrorForbidden) {
		return scheduler.ErrRecipientGone
	}
	return err
}
