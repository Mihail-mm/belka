package telegram

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
)

// Bot connects Handlers to the Telegram Bot API via long polling.
type Bot struct {
	api       *bot.Bot
	usernames []string // the bot's own usernames, for matching "/command@<username>"
	handlers  *Handlers
	logger    *slog.Logger
}

// NewBot validates the token with getMe, learns the bot's usernames and prepares the bot.
// Call Run to start polling.
func NewBot(ctx context.Context, token string, handlers *Handlers, logger *slog.Logger) (*Bot, error) {
	b := &Bot{handlers: handlers, logger: logger}
	api, err := bot.New(token,
		bot.WithSkipGetMe(), // called below, once, to keep the result
		bot.WithDefaultHandler(b.dispatch),
		bot.WithErrorsHandler(func(err error) { logger.Error("telegram polling", "err", err) }),
	)
	if err != nil {
		return nil, fmt.Errorf("create telegram bot: %w", err)
	}
	me, err := api.GetMe(ctx)
	if err != nil {
		return nil, fmt.Errorf("telegram getMe: %w", err)
	}
	b.api = api
	b.usernames = append([]string{me.Username}, me.ActiveUsernames...)
	return b, nil
}

// Run polls for updates until ctx is cancelled.
func (b *Bot) Run(ctx context.Context) {
	b.api.Start(ctx)
}

func (b *Bot) dispatch(ctx context.Context, _ *bot.Bot, update *models.Update) {
	switch {
	case update.Message != nil:
		b.onMessage(ctx, update.Message)
	case update.CallbackQuery != nil:
		b.onCallback(ctx, update.CallbackQuery)
	}
}

func (b *Bot) onMessage(ctx context.Context, msg *models.Message) {
	if msg.Chat.Type != models.ChatTypePrivate || msg.From == nil {
		return // the bot works in private chats only
	}
	userID := msg.From.ID

	var (
		reply Reply
		err   error
	)
	switch {
	case isStartCommand(msg.Text, b.usernames):
		reply, err = b.handlers.Start(ctx, userID)
	case msg.Text != "":
		reply, err = b.handlers.Text(ctx, userID, msg.Text)
	default:
		reply, err = b.handlers.Unsupported(ctx, userID)
	}
	b.respond(ctx, userID, reply, err)
}

// isStartCommand matches "/start" and "/start@<one of usernames>", optionally followed by a payload.
// A mention of another bot does not match. Usernames are compared case-insensitively, as in Telegram.
func isStartCommand(text string, usernames []string) bool {
	command, _, _ := strings.Cut(text, " ")
	command, mention, mentioned := strings.Cut(command, "@")
	if command != "/start" {
		return false
	}
	if !mentioned {
		return true
	}
	for _, u := range usernames {
		if strings.EqualFold(mention, u) {
			return true
		}
	}
	return false
}

func (b *Bot) onCallback(ctx context.Context, q *models.CallbackQuery) {
	if _, err := b.api.AnswerCallbackQuery(ctx, &bot.AnswerCallbackQueryParams{CallbackQueryID: q.ID}); err != nil {
		b.logger.Error("answer callback query", "err", err)
	}
	userID := q.From.ID

	if !strings.HasPrefix(q.Data, languageCallbackPrefix) {
		b.respond(ctx, userID, Reply{}, fmt.Errorf("unknown callback data %q", q.Data))
		return
	}
	reply, err := b.handlers.ChooseLanguage(ctx, userID, q.Data)
	b.respond(ctx, userID, reply, err)
}

// respond sends the reply, or a generic error message if handling failed.
// In private chats the chat ID equals the user ID.
func (b *Bot) respond(ctx context.Context, chatID int64, reply Reply, handleErr error) {
	if handleErr != nil {
		b.logger.Error("handle update", "telegram_user_id", chatID, "err", handleErr)
		reply = Reply{Text: i18n.InternalError}
	}
	params := &bot.SendMessageParams{ChatID: chatID, Text: reply.Text}
	if len(reply.Keyboard) > 0 {
		params.ReplyMarkup = inlineKeyboard(reply.Keyboard)
	}
	if _, err := b.api.SendMessage(ctx, params); err != nil {
		b.logger.Error("send message", "telegram_user_id", chatID, "err", err)
	}
}

func inlineKeyboard(rows [][]Button) *models.InlineKeyboardMarkup {
	kb := make([][]models.InlineKeyboardButton, 0, len(rows))
	for _, row := range rows {
		r := make([]models.InlineKeyboardButton, 0, len(row))
		for _, btn := range row {
			r = append(r, models.InlineKeyboardButton{Text: btn.Text, CallbackData: btn.Data})
		}
		kb = append(kb, r)
	}
	return &models.InlineKeyboardMarkup{InlineKeyboard: kb}
}
