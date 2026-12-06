package telegram

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/go-telegram/bot"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/scheduler"
)

// reminderMessage renders a due calendar item with a done button. The button is the
// calendar's "✓": pressing it completes the item and shows the calendar in its place.
func reminderMessage(r scheduler.Reminder, now time.Time) (Reply, error) {
	loc, err := time.LoadLocation(r.Timezone)
	if err != nil {
		return Reply{}, fmt.Errorf("load timezone %q: %w", r.Timezone, err)
	}
	when := formatDate(r.DueAt, !r.DueAllDay, now, loc)
	return Reply{
		Text: fmt.Sprintf(i18n.T(r.Locale, i18n.ReminderDue), when, shown(r.ItemContent)),
		Keyboard: [][]Button{{{
			Text: i18n.T(r.Locale, i18n.DoneButton),
			Data: donePrefix + string(viewCalendar) + ":0:" + encodeID(r.ItemID),
		}}},
	}, nil
}

// Notify sends a reminder; it implements scheduler.Notifier.
func (b *Bot) Notify(ctx context.Context, r scheduler.Reminder) error {
	reply, err := reminderMessage(r, time.Now())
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
