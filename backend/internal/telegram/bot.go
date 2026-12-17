package telegram

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
)

// Bot connects Handlers to the Telegram Bot API via long polling.
type Bot struct {
	api        *bot.Bot
	usernames  []string // the bot's own usernames, for matching "/command@<username>"
	handlers   *Handlers
	logger     *slog.Logger
	fileClient *http.Client // downloads voice messages
}

// NewBot validates the token with getMe, learns the bot's usernames and prepares the bot.
// Call Run to start polling.
func NewBot(ctx context.Context, token string, handlers *Handlers, logger *slog.Logger) (*Bot, error) {
	b := &Bot{handlers: handlers, logger: logger, fileClient: &http.Client{Timeout: time.Minute}}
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
	if err := b.setDescriptions(ctx); err != nil {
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

// setDescriptions publishes the bot's descriptions in every locale; English is the default for other languages.
func (b *Bot) setDescriptions(ctx context.Context) error {
	for _, l := range i18n.Locales {
		if err := b.setDescription(ctx, l, string(l)); err != nil {
			return err
		}
	}
	return b.setDescription(ctx, i18n.EN, "")
}

func (b *Bot) setDescription(ctx context.Context, l i18n.Locale, languageCode string) error {
	if _, err := b.api.SetMyDescription(ctx, &bot.SetMyDescriptionParams{Description: i18n.T(l, i18n.BotDescription), LanguageCode: languageCode}); err != nil {
		return fmt.Errorf("telegram setMyDescription %q: %w", languageCode, err)
	}
	if _, err := b.api.SetMyShortDescription(ctx, &bot.SetMyShortDescriptionParams{ShortDescription: i18n.T(l, i18n.BotShortDescription), LanguageCode: languageCode}); err != nil {
		return fmt.Errorf("telegram setMyShortDescription %q: %w", languageCode, err)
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
		models.BotCommand{Command: "today", Description: i18n.T(l, i18n.CmdToday)},
		models.BotCommand{Command: "board", Description: i18n.T(l, i18n.CmdBoard)},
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
	// go-telegram/bot runs handlers in goroutines without recover, so a panic would
	// crash the bot for every user, and the update would crash it again after a restart.
	defer func() {
		if p := recover(); p != nil {
			b.logger.Error("panic handling update", "update_id", update.ID, "panic", p, "stack", string(debug.Stack()))
		}
	}()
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
	case len(msg.Photo) > 0 || msg.Video != nil:
		resp, err = b.handlers.Message(ctx, userID, mediaMessage(msg))
	case msg.ForwardOrigin != nil && msg.Text != "":
		resp, err = b.handlers.Message(ctx, userID, gtd.Message{Content: msg.Text, MessageID: msg.ID, Forward: forwardOf(msg.ForwardOrigin)})
	case msg.Voice != nil:
		resp, err = b.handlers.Voice(ctx, userID, msg.Voice.FileID, msg.Voice.FileSize, msg.ID)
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
	case cmd == "/board":
		resp, err = b.handlers.Board(ctx, userID)
	case cmd == "/today":
		resp, err = b.handlers.Today(ctx, userID)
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

// mediaMessage describes a photo or a video for capturing; of a photo's sizes the
// largest, which Telegram lists last, is kept.
func mediaMessage(msg *models.Message) gtd.Message {
	m := gtd.Message{Content: msg.Caption, MessageID: msg.ID, MediaGroupID: msg.MediaGroupID}
	if len(msg.Photo) > 0 {
		m.Media = &gtd.Media{Kind: gtd.MediaPhoto, FileID: msg.Photo[len(msg.Photo)-1].FileID}
	} else {
		m.Media = &gtd.Media{Kind: gtd.MediaVideo, FileID: msg.Video.FileID}
		if msg.Video.Thumbnail != nil {
			m.Media.ThumbFileID = msg.Video.Thumbnail.FileID
		}
	}
	if msg.ForwardOrigin != nil {
		m.Forward = forwardOf(msg.ForwardOrigin)
	}
	return m
}

// forwardOf names where a forwarded message came from; a public channel's post also
// gets its link.
func forwardOf(o *models.MessageOrigin) gtd.Forward {
	switch o.Type {
	case models.MessageOriginTypeUser:
		u := o.MessageOriginUser.SenderUser
		name := strings.TrimSpace(u.FirstName + " " + u.LastName)
		if u.Username != "" {
			name += " (@" + u.Username + ")"
		}
		return gtd.Forward{From: name}
	case models.MessageOriginTypeHiddenUser:
		return gtd.Forward{From: o.MessageOriginHiddenUser.SenderUserName}
	case models.MessageOriginTypeChat:
		return gtd.Forward{From: o.MessageOriginChat.SenderChat.Title}
	case models.MessageOriginTypeChannel:
		c := o.MessageOriginChannel
		f := gtd.Forward{From: c.Chat.Title}
		if c.Chat.Username != "" {
			f.URL = "https://t.me/" + c.Chat.Username + "/" + strconv.Itoa(c.MessageID)
		}
		return f
	default:
		return gtd.Forward{}
	}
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
// A caption question is sent and recorded the same way.
func (b *Bot) send(ctx context.Context, chatID int64, r Reply) {
	if len(r.Media) > 0 {
		if err := b.sendMedia(ctx, chatID, r.Media); err != nil {
			b.logger.Error("send media", "telegram_user_id", chatID, "err", err)
		}
		return
	}
	params := &bot.SendMessageParams{ChatID: chatID, Text: r.Text}
	switch {
	case r.Prompt || r.CaptionFor != uuid.Nil:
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
	if r.CaptionFor != uuid.Nil {
		if err := b.handlers.CaptionPrompted(ctx, chatID, r.CaptionFor, msg.ID); err != nil {
			b.logger.Error("record caption prompt", "telegram_user_id", chatID, "err", err)
		}
	}
}

// sendMedia sends photos and videos by their file IDs: one as itself, several as an album.
func (b *Bot) sendMedia(ctx context.Context, chatID int64, media []gtd.Media) error {
	if len(media) == 1 {
		return b.sendOneMedia(ctx, chatID, media[0])
	}
	group := make([]models.InputMedia, 0, len(media))
	for _, m := range media {
		if m.Kind == gtd.MediaVideo {
			group = append(group, &models.InputMediaVideo{Media: m.FileID})
		} else {
			group = append(group, &models.InputMediaPhoto{Media: m.FileID})
		}
	}
	_, err := b.api.SendMediaGroup(ctx, &bot.SendMediaGroupParams{ChatID: chatID, Media: group})
	return err
}

func (b *Bot) sendOneMedia(ctx context.Context, chatID int64, m gtd.Media) error {
	file := &models.InputFileString{Data: m.FileID}
	if m.Kind == gtd.MediaVideo {
		_, err := b.api.SendVideo(ctx, &bot.SendVideoParams{ChatID: chatID, Video: file})
		return err
	}
	_, err := b.api.SendPhoto(ctx, &bot.SendPhotoParams{ChatID: chatID, Photo: file})
	return err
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

// DownloadFile downloads a file sent to the bot, such as a voice message; the caller closes it.
func (b *Bot) DownloadFile(ctx context.Context, fileID string) (io.ReadCloser, error) {
	file, err := b.api.GetFile(ctx, &bot.GetFileParams{FileID: fileID})
	if err != nil {
		return nil, fmt.Errorf("telegram getFile: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.api.FileDownloadLink(file), nil)
	if err != nil {
		return nil, err
	}
	resp, err := b.fileClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download telegram file: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("download telegram file: HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}

// Reply sends text as a reply to a message of the chat (still sent if that message is deleted).
func (b *Bot) Reply(ctx context.Context, chatID int64, messageID int, text string) error {
	_, err := b.api.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:          chatID,
		Text:            text,
		ReplyParameters: &models.ReplyParameters{MessageID: messageID, AllowSendingWithoutReply: true},
	})
	if err != nil {
		return fmt.Errorf("telegram reply: %w", err)
	}
	return nil
}

// SendText sends a plain message to the user's chat (for a private chat, the chat ID is the user ID).
func (b *Bot) SendText(ctx context.Context, telegramID int64, text string) error {
	if _, err := b.api.SendMessage(ctx, &bot.SendMessageParams{ChatID: telegramID, Text: text}); err != nil {
		return fmt.Errorf("telegram send: %w", err)
	}
	return nil
}

func inlineKeyboard(rows [][]Button) *models.InlineKeyboardMarkup {
	kb := make([][]models.InlineKeyboardButton, 0, len(rows))
	for _, row := range rows {
		r := make([]models.InlineKeyboardButton, 0, len(row))
		for _, btn := range row {
			b := models.InlineKeyboardButton{Text: btn.Text, CallbackData: btn.Data, URL: btn.URL}
			if btn.WebApp != "" {
				b.WebApp = &models.WebAppInfo{URL: btn.WebApp}
			}
			r = append(r, b)
		}
		kb = append(kb, r)
	}
	return &models.InlineKeyboardMarkup{InlineKeyboard: kb}
}

// Username is the bot's username, which the Telegram Login Widget needs.
func (b *Bot) Username() string { return b.usernames[0] }

// FileLink returns where to download a file kept in Telegram. The link holds the bot
// token: it must never reach a user or a log. tooBig means the Bot API refuses to
// hand out files of this size (over 20 MB).
func (b *Bot) FileLink(ctx context.Context, fileID string) (string, bool, error) {
	file, err := b.api.GetFile(ctx, &bot.GetFileParams{FileID: fileID})
	if errors.Is(err, bot.ErrorBadRequest) && strings.Contains(err.Error(), "file is too big") {
		return "", true, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("telegram getFile: %w", err)
	}
	return b.api.FileDownloadLink(file), false, nil
}

// SendMedia sends photos and videos to the user's chat.
func (b *Bot) SendMedia(ctx context.Context, telegramID int64, media []gtd.Media) error {
	if err := b.sendMedia(ctx, telegramID, media); err != nil {
		return fmt.Errorf("telegram send media: %w", err)
	}
	return nil
}

// SetBoardButton makes the menu button next to the message field open the board
// at url as a Mini App, in every chat with the bot.
func (b *Bot) SetBoardButton(ctx context.Context, url string) error {
	_, err := b.api.SetChatMenuButton(ctx, &bot.SetChatMenuButtonParams{
		MenuButton: models.MenuButtonWebApp{Type: models.MenuButtonTypeWebApp, Text: "Belka", WebApp: models.WebAppInfo{URL: url}},
	})
	if err != nil {
		return fmt.Errorf("telegram setChatMenuButton: %w", err)
	}
	return nil
}
