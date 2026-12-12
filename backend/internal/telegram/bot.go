package telegram

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/voice"
)

// Bot connects Handlers to the Telegram Bot API via long polling.
type Bot struct {
	api        *bot.Bot
	usernames  []string // the bot's own usernames, for matching "/command@<username>"
	handlers   *Handlers
	logger     *slog.Logger
	voiceStore voice.ObjectStore
	fileClient *http.Client
}

// NewBot validates the token with getMe, learns the bot's usernames and prepares the bot.
// Call Run to start polling.
func NewBot(ctx context.Context, token string, handlers *Handlers, logger *slog.Logger, voiceStore voice.ObjectStore) (*Bot, error) {
	b := &Bot{handlers: handlers, logger: logger, voiceStore: voiceStore, fileClient: &http.Client{Timeout: time.Minute}}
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
	if err := b.setMenu(ctx); err != nil {
		return nil, err
	}
	return b, nil
}

// setMenu publishes the command menu in every locale; English is the default for other languages.
func (b *Bot) setMenu(ctx context.Context) error {
	for _, l := range i18n.Locales {
		if _, err := b.api.SetMyCommands(ctx, &bot.SetMyCommandsParams{Commands: menu(l), LanguageCode: string(l)}); err != nil {
			return fmt.Errorf("telegram setMyCommands %s: %w", l, err)
		}
	}
	if _, err := b.api.SetMyCommands(ctx, &bot.SetMyCommandsParams{Commands: menu(i18n.EN)}); err != nil {
		return fmt.Errorf("telegram setMyCommands default: %w", err)
	}
	return nil
}

// menu lists the bot's commands with descriptions in locale l.
func menu(l i18n.Locale) []models.BotCommand {
	cmds := []models.BotCommand{{Command: "inbox", Description: i18n.T(l, i18n.CmdInbox)}}
	for _, c := range browseCommands {
		cmds = append(cmds, models.BotCommand{Command: strings.TrimPrefix(c.command, "/"), Description: i18n.T(l, viewTitles[c.view])})
	}
	return append(cmds,
		models.BotCommand{Command: "review", Description: i18n.T(l, i18n.CmdReview)},
		models.BotCommand{Command: "contexts", Description: i18n.T(l, i18n.ContextsTitle)},
		models.BotCommand{Command: "settings", Description: i18n.T(l, i18n.SettingsTitle)},
		models.BotCommand{Command: "cancel", Description: i18n.T(l, i18n.CmdCancel)},
		models.BotCommand{Command: "help", Description: i18n.T(l, i18n.CmdHelp)},
	)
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
	case update.MyChatMember != nil:
		b.onMembership(ctx, update.MyChatMember)
	}
}

// onMembership resumes reminders when the user unblocks the bot. Blocking is noticed
// by the scheduler when a reminder cannot be delivered.
func (b *Bot) onMembership(ctx context.Context, m *models.ChatMemberUpdated) {
	if m.Chat.Type != models.ChatTypePrivate || m.NewChatMember.Type != models.ChatMemberTypeMember {
		return
	}
	if err := b.handlers.Unblocked(ctx, m.From.ID); err != nil {
		b.logger.Error("unblock user", "telegram_user_id", m.From.ID, "err", err)
	}
}

func (b *Bot) onMessage(ctx context.Context, msg *models.Message) {
	if msg.Chat.Type != models.ChatTypePrivate || msg.From == nil {
		return // the bot works in private chats only
	}
	userID := msg.From.ID

	var (
		resp Response
		err  error
	)
	cmd := command(msg.Text, b.usernames)
	v, browse := browseView(cmd)
	switch {
	case msg.Voice != nil:
		resp, err = b.onVoice(ctx, userID, msg.Voice.FileID, msg.Voice.FileSize)
	case cmd == "/start":
		resp, err = b.handlers.Start(ctx, userID)
	case cmd == "/inbox":
		resp, err = b.handlers.Inbox(ctx, userID)
	case cmd == "/cancel":
		resp, err = b.handlers.Cancel(ctx, userID)
	case cmd == "/contexts":
		resp, err = b.handlers.Contexts(ctx, userID)
	case cmd == "/settings":
		resp, err = b.handlers.Settings(ctx, userID)
	case cmd == "/review":
		resp, err = b.handlers.Review(ctx, userID)
	case cmd == "/help":
		resp, err = b.handlers.Help(ctx, userID)
	case browse:
		resp, err = b.handlers.Browse(ctx, userID, v)
	case msg.Text != "":
		replyTo := 0
		if msg.ReplyToMessage != nil {
			replyTo = msg.ReplyToMessage.ID
		}
		resp, err = b.handlers.Text(ctx, userID, msg.Text, replyTo)
	default:
		resp, err = b.handlers.Unsupported(ctx, userID)
	}
	b.respond(ctx, userID, 0, resp, err)
}

const maxVoiceFileSize = 20_000_000

func (b *Bot) onVoice(ctx context.Context, telegramID int64, fileID string, messageSize int64) (Response, error) {
	if b.voiceStore == nil {
		return b.handlers.Unsupported(ctx, telegramID)
	}
	if messageSize > maxVoiceFileSize {
		return b.handlers.VoiceTooLarge(ctx, telegramID)
	}
	file, err := b.api.GetFile(ctx, &bot.GetFileParams{FileID: fileID})
	if err != nil {
		return Response{}, fmt.Errorf("get Telegram voice file metadata: %w", err)
	}
	size := file.FileSize
	if size == 0 {
		size = messageSize
	}
	if size <= 0 || size > maxVoiceFileSize {
		return b.handlers.VoiceTooLarge(ctx, telegramID)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, b.api.FileDownloadLink(file), nil)
	if err != nil {
		return Response{}, fmt.Errorf("create Telegram voice download request: %w", err)
	}
	response, err := b.fileClient.Do(request)
	if err != nil {
		return Response{}, fmt.Errorf("download Telegram voice file: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return Response{}, fmt.Errorf("download Telegram voice file: HTTP %d", response.StatusCode)
	}
	objectID, err := uuid.NewV7()
	if err != nil {
		return Response{}, fmt.Errorf("generate voice object key: %w", err)
	}
	objectKey := "voice/" + objectID.String() + ".ogg"
	if err := b.voiceStore.Put(ctx, objectKey, io.LimitReader(response.Body, size), size, "audio/ogg"); err != nil {
		return Response{}, err
	}
	resp, err := b.handlers.Voice(ctx, telegramID, objectKey)
	if err != nil {
		if deleteErr := b.voiceStore.Delete(ctx, objectKey); deleteErr != nil {
			b.logger.Error("delete uncommitted voice object", "err", deleteErr)
		}
		return Response{}, err
	}
	return resp, nil
}

// command returns the command name ("/start") if text is a command addressed to this bot:
// "/name" or "/name@<one of usernames>", optionally followed by a payload. Otherwise "".
// Usernames are compared case-insensitively, as in Telegram.
func command(text string, usernames []string) string {
	if !strings.HasPrefix(text, "/") {
		return ""
	}
	cmd, _, _ := strings.Cut(text, " ")
	cmd, mention, mentioned := strings.Cut(cmd, "@")
	if !mentioned {
		return cmd
	}
	for _, u := range usernames {
		if strings.EqualFold(mention, u) {
			return cmd
		}
	}
	return ""
}

func (b *Bot) onCallback(ctx context.Context, q *models.CallbackQuery) {
	if _, err := b.api.AnswerCallbackQuery(ctx, &bot.AnswerCallbackQueryParams{CallbackQueryID: q.ID}); err != nil {
		b.logger.Error("answer callback query", "err", err)
	}
	userID := q.From.ID
	// The message with the pressed button; nil if Telegram no longer gives access to it.
	messageID := 0
	if q.Message.Message != nil {
		messageID = q.Message.Message.ID
	}
	resp, err := b.handlers.Callback(ctx, userID, q.Data)
	b.respond(ctx, userID, messageID, resp, err)
}

// respond performs the response, or sends a generic error message if handling failed.
// messageID is the message whose button was pressed (0 for plain messages); Replace edits it,
// or is sent as a new message when there is nothing to edit.
// In private chats the chat ID equals the user ID.
func (b *Bot) respond(ctx context.Context, chatID int64, messageID int, resp Response, handleErr error) {
	if handleErr != nil {
		b.logger.Error("handle update", "telegram_user_id", chatID, "err", handleErr)
		resp = send(Reply{Text: i18n.InternalError})
	}
	if resp.Replace != nil {
		if messageID != 0 {
			b.edit(ctx, chatID, messageID, *resp.Replace)
		} else {
			b.send(ctx, chatID, *resp.Replace)
		}
	}
	for _, r := range resp.Send {
		b.send(ctx, chatID, r)
	}
}

// send sends a new message. A Prompt is sent with ForceReply, so the client opens
// a reply to it, and its ID is recorded: only replies to it answer the dialog.
func (b *Bot) send(ctx context.Context, chatID int64, r Reply) {
	params := &bot.SendMessageParams{ChatID: chatID, Text: r.Text}
	switch {
	case r.Prompt:
		params.ReplyMarkup = &models.ForceReply{ForceReply: true}
	case len(r.Keyboard) > 0:
		params.ReplyMarkup = inlineKeyboard(r.Keyboard)
	}
	msg, err := b.api.SendMessage(ctx, params)
	if err != nil {
		b.logger.Error("send message", "telegram_user_id", chatID, "err", err)
		return
	}
	if r.Prompt {
		if err := b.handlers.Prompted(ctx, chatID, msg.ID); err != nil {
			b.logger.Error("record prompt", "telegram_user_id", chatID, "err", err)
		}
	}
	if r.CaptureItemID != uuid.Nil {
		if err := b.handlers.VoiceAcknowledged(ctx, chatID, r.CaptureItemID, msg.ID); err != nil {
			b.logger.Error("record voice acknowledgement", "telegram_user_id", chatID, "err", err)
		}
	}
}

// edit replaces a message's text and buttons; without Keyboard the buttons are removed.
func (b *Bot) edit(ctx context.Context, chatID int64, messageID int, r Reply) {
	params := &bot.EditMessageTextParams{ChatID: chatID, MessageID: messageID, Text: r.Text}
	if len(r.Keyboard) > 0 {
		params.ReplyMarkup = inlineKeyboard(r.Keyboard)
	}
	if _, err := b.api.EditMessageText(ctx, params); err != nil {
		b.logger.Error("edit message", "telegram_user_id", chatID, "err", err)
	}
}

// EditVoiceAcknowledgement replaces a voice capture acknowledgement with its transcript or failure.
func (b *Bot) EditVoiceAcknowledgement(ctx context.Context, chatID int64, messageID int, text string) error {
	if _, err := b.api.EditMessageText(ctx, &bot.EditMessageTextParams{ChatID: chatID, MessageID: messageID, Text: text}); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "message is not modified") {
			return nil
		}
		return fmt.Errorf("edit voice acknowledgement: %w", err)
	}
	return nil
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
