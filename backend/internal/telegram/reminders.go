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

// notification renders a reminder: an item's photos and videos go before its text.
func notification(r scheduler.Reminder, now time.Time) ([]Reply, error) {
	reply, err := notificationText(r, now)
	if err != nil {
		return nil, err
	}
	if len(r.Media) == 0 {
		return []Reply{reply}, nil
	}
	return []Reply{{Media: r.Media}, reply}, nil
}

// notificationText renders a reminder of any kind.
func notificationText(r scheduler.Reminder, now time.Time) (Reply, error) {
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

// reminderMessage renders a due calendar item with the place and video call of its
// Google event, if any, and a done button. The button is the calendar's "✓": pressing
// it completes the item and shows the calendar in its place. A read-only Google event
// gets no done button.
func reminderMessage(r scheduler.Reminder, now time.Time) (Reply, error) {
	loc, err := time.LoadLocation(r.Timezone)
	if err != nil {
		return Reply{}, fmt.Errorf("load timezone %q: %w", r.Timezone, err)
	}
	when := formatDate(r.DueAt, !r.DueAllDay, now, loc)
	reply := Reply{Text: fmt.Sprintf(i18n.T(r.Locale, i18n.ReminderDue), when, shown(r.ItemContent))}
	if r.Location != "" {
		reply.Text += "\n📍 " + r.Location
	}
	if r.MeetingURL != "" {
		reply.Keyboard = append(reply.Keyboard, []Button{{Text: i18n.T(r.Locale, i18n.JoinCall), URL: r.MeetingURL}})
	}
	if !r.ReadOnly {
		reply.Keyboard = append(reply.Keyboard, []Button{{
			Text: i18n.T(r.Locale, i18n.DoneButton),
			Data: donePrefix + string(viewCalendar) + ":0:" + encodeID(r.ItemID),
		}})
	}
	return reply, nil
}

// Notify sends a reminder; it implements scheduler.Notifier.
func (b *Bot) Notify(ctx context.Context, r scheduler.Reminder) error {
	replies, err := b.render(ctx, r)
	if err != nil {
		return err
	}
	for _, reply := range replies {
		err := b.sendReminderPart(ctx, r.TelegramID, reply)
		if errors.Is(err, bot.ErrorForbidden) {
			return scheduler.ErrRecipientGone
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// render turns a reminder into messages; an agenda is read from the lists as they are now.
func (b *Bot) render(ctx context.Context, r scheduler.Reminder) ([]Reply, error) {
	if r.Kind == rituals.KindMorning || r.Kind == rituals.KindEvening {
		reply, err := b.handlers.agenda(ctx, r.TelegramID, r.Kind)
		return []Reply{reply}, err
	}
	return notification(r, time.Now())
}

// sendReminderPart sends one message of a reminder; a private chat's ID is the user's ID.
func (b *Bot) sendReminderPart(ctx context.Context, chatID int64, reply Reply) error {
	if len(reply.Media) > 0 {
		return b.sendMedia(ctx, chatID, reply.Media)
	}
	_, err := b.api.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:      chatID,
		Text:        reply.Text,
		ReplyMarkup: inlineKeyboard(reply.Keyboard),
	})
	return err
}
