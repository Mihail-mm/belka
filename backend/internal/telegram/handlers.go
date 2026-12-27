// Package telegram is the Telegram bot adapter: it turns updates into
// application calls and the results into replies.
package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
	"github.com/Mihail-mm/belka/backend/internal/rituals"
)

// Identity finds and registers users.
type Identity interface {
	FindByTelegramID(ctx context.Context, telegramID int64) (identity.User, error)
	RegisterTelegram(ctx context.Context, telegramID int64, locale i18n.Locale) (identity.User, error)
	Unblock(ctx context.Context, userID uuid.UUID) error
}

// GTD captures, clarifies, lists and completes items.
type GTD interface {
	CaptureText(ctx context.Context, userID uuid.UUID, content string) (uuid.UUID, error)
	CaptureVoice(ctx context.Context, userID uuid.UUID, fileID string, messageID int) (uuid.UUID, error)
	CaptureMessage(ctx context.Context, userID uuid.UUID, m gtd.Message) (id uuid.UUID, created bool, err error)
	SetCaptionPrompt(ctx context.Context, userID, itemID uuid.UUID, promptID int) error
	Caption(ctx context.Context, userID uuid.UUID, promptID int, text string) (bool, error)
	Media(ctx context.Context, userID, itemID uuid.UUID) ([]gtd.Media, error)
	OldestInbox(ctx context.Context, userID uuid.UUID) (gtd.Item, error)
	Item(ctx context.Context, userID, itemID uuid.UUID) (gtd.Item, error)
	Contexts(ctx context.Context, userID uuid.UUID) ([]gtd.Context, error)
	Clarify(ctx context.Context, userID, itemID uuid.UUID, d gtd.Decision) error
	Retitle(ctx context.Context, userID, itemID uuid.UUID, title string) error
	Restore(ctx context.Context, userID, itemID uuid.UUID) error
	SetRecurrence(ctx context.Context, userID, itemID uuid.UUID, rule string) error
	DeleteForever(ctx context.Context, userID, itemID uuid.UUID) error
	ListPage(ctx context.Context, userID uuid.UUID, list gtd.List, page, size int) ([]gtd.Entry, bool, error)
	FilteredPage(ctx context.Context, userID uuid.UUID, list gtd.List, f gtd.Filter, size int) ([]gtd.Entry, bool, error)
	DayPlan(ctx context.Context, userID uuid.UUID, day gtd.Day, now time.Time) ([]gtd.PlanItem, error)
	TogglePlan(ctx context.Context, userID, itemID uuid.UUID, day gtd.Day) (bool, error)
	StartTimer(ctx context.Context, userID, itemID uuid.UUID, day gtd.Day) error
	StopTimer(ctx context.Context, userID uuid.UUID) (bool, error)
	RunningTimer(ctx context.Context, userID uuid.UUID) (gtd.Timer, bool, error)
	LogTime(ctx context.Context, userID, itemID uuid.UUID, day gtd.Day, spent time.Duration) error
	DoneOn(ctx context.Context, userID uuid.UUID, day gtd.Day) ([]gtd.DoneItem, error)
	TimeOn(ctx context.Context, userID uuid.UUID, day gtd.Day, now time.Time) (time.Duration, error)
	Complete(ctx context.Context, userID, itemID uuid.UUID) error
	ActiveProjects(ctx context.Context, userID uuid.UUID, page, size int) ([]gtd.ProjectSummary, bool, error)
	Context(ctx context.Context, userID, contextID uuid.UUID) (gtd.Context, error)
	AddContext(ctx context.Context, userID uuid.UUID, name string) (gtd.Context, error)
	RenameContext(ctx context.Context, userID, contextID uuid.UUID, name string) error
	DeleteContext(ctx context.Context, userID, contextID uuid.UUID) error
	CalendarUntil(ctx context.Context, userID uuid.UUID, until time.Time, page, size int) ([]gtd.Entry, bool, error)
	Count(ctx context.Context, userID uuid.UUID, list gtd.List) (int, error)
	ActiveProjectCount(ctx context.Context, userID uuid.UUID) (int, error)
	AddProjectStep(ctx context.Context, userID, projectID, stepID uuid.UUID, content string, contextID uuid.UUID) error
	CompleteProject(ctx context.Context, userID, projectID uuid.UUID) error
	ReconsiderSomeday(ctx context.Context, userID, itemID uuid.UUID, to gtd.List) error
	SetWaitingExpected(ctx context.Context, userID, itemID uuid.UUID, expectedAt time.Time) error
	CompleteReview(ctx context.Context, userID, reviewID uuid.UUID) error
	ReviewFinished(ctx context.Context, userID, reviewID uuid.UUID) (bool, error)
	LastReview(ctx context.Context, userID uuid.UUID) (at time.Time, ok bool, err error)
}

// Settings changes user preferences.
type Settings interface {
	SetLocale(ctx context.Context, userID uuid.UUID, locale i18n.Locale) error
	SetTimezone(ctx context.Context, userID uuid.UUID, timezone string) error
	Rituals(ctx context.Context, userID uuid.UUID) (rituals.Schedule, error)
	ChangeRituals(ctx context.Context, userID uuid.UUID, change func(*rituals.Schedule)) (rituals.Schedule, error)
}

// Dialogs stores per-user dialog state between messages.
type Dialogs interface {
	Load(ctx context.Context, userID uuid.UUID) (Dialog, error)
	Save(ctx context.Context, userID uuid.UUID, d Dialog) error
	Clear(ctx context.Context, userID uuid.UUID) error
}

// Google connects and disconnects the user's Google Calendar.
type Google interface {
	ConnectURL(ctx context.Context, userID uuid.UUID) (string, error)
	// Connection returns the ID of the user's connection; ok is false if not connected.
	Connection(ctx context.Context, userID uuid.UUID) (id uuid.UUID, ok bool, err error)
	// Disconnect forgets the connection accountID, or returns google.ErrNotConnected if it is gone;
	// revokeManually: Belka could not revoke its access at Google.
	Disconnect(ctx context.Context, userID, accountID uuid.UUID) (revokeManually bool, err error)
}

// Button is an inline keyboard button: it sends Data back to the bot, opens URL in a
// browser, or opens WebApp as a Mini App inside Telegram.
type Button struct {
	Text   string
	Data   string
	URL    string
	WebApp string
}

// Reply is one bot message.
type Reply struct {
	Text     string
	Keyboard [][]Button
	// Prompt asks for a free-text answer: the message is sent with ForceReply,
	// and its ID is reported back with Handlers.Prompted. Only in Response.Send.
	Prompt bool
	// CaptionFor asks for the caption of the item: sent with ForceReply, its ID is
	// reported back with Handlers.CaptionPrompted. Only in Response.Send.
	CaptionFor uuid.UUID
	// Media are photos and videos sent as their own message, without Text.
	// Only in Response.Send.
	Media []gtd.Media
}

// Response is what the bot does in answer to an update.
type Response struct {
	// Replace replaces the message whose button was pressed (callbacks only).
	// Replacing also removes its buttons, so they cannot be pressed twice.
	// Never a Prompt: Telegram cannot add ForceReply to an edited message.
	Replace *Reply
	// Send are new messages, in order.
	Send []Reply
}

func send(replies ...Reply) Response { return Response{Send: replies} }

// Handlers implement the bot's behaviour independently of the Telegram transport.
type Handlers struct {
	identity Identity
	gtd      GTD
	settings Settings
	dialogs  Dialogs
	voice    bool   // voice messages are transcribed
	google   Google // nil: Google Calendar is off
	boardURL string // the web board; empty: the board is off
	// calendarSync reads Google at the user's request; nil: no "⟳" button (see SetCalendarSync).
	calendarSync CalendarSync
	now          func() time.Time
	// albumWait is how long media without a caption waits for the other messages of
	// its album, one of which may carry the caption, before the caption is asked for.
	albumWait time.Duration
}

// NewHandlers returns Handlers using the given services; voice tells whether voice messages
// are transcribed, a nil google turns Google Calendar off, and an empty boardURL the web board.
func NewHandlers(id Identity, g GTD, s Settings, d Dialogs, voice bool, google Google, boardURL string) *Handlers {
	return &Handlers{
		identity: id, gtd: g, settings: s, dialogs: d, voice: voice, google: google, boardURL: boardURL, now: time.Now,
		albumWait: 1500 * time.Millisecond,
	}
}

// user returns the registered user, or ok == false if the Telegram account is not registered.
func (h *Handlers) user(ctx context.Context, telegramID int64) (u identity.User, ok bool, err error) {
	u, err = h.identity.FindByTelegramID(ctx, telegramID)
	if errors.Is(err, identity.ErrNotFound) {
		return identity.User{}, false, nil
	}
	if err != nil {
		return identity.User{}, false, err
	}
	return u, true, nil
}

// Start greets a registered user or asks a new one to choose a language.
func (h *Handlers) Start(ctx context.Context, telegramID int64) (Response, error) {
	u, ok, err := h.user(ctx, telegramID)
	if err != nil {
		return Response{}, err
	}
	if !ok {
		return send(languageChoice()), nil
	}
	return send(Reply{Text: i18n.T(u.Locale, i18n.Welcome), Keyboard: h.withBoard(nil, u.Locale)}), nil
}

// Board answers /board with the button that opens the web board.
func (h *Handlers) Board(ctx context.Context, telegramID int64) (Response, error) {
	u, ok, err := h.user(ctx, telegramID)
	if err != nil || !ok {
		return startFirst(err)
	}
	if h.boardURL == "" {
		return send(Reply{Text: i18n.T(u.Locale, i18n.BoardOff)}), nil
	}
	return send(Reply{Text: i18n.T(u.Locale, i18n.BoardText), Keyboard: h.withBoard(nil, u.Locale)}), nil
}

// withBoard adds the row that opens the web board to keyboard, if the board is on.
func (h *Handlers) withBoard(keyboard [][]Button, l i18n.Locale) [][]Button {
	if h.boardURL == "" {
		return keyboard
	}
	return append(keyboard, []Button{{Text: i18n.T(l, i18n.OpenBoard), WebApp: h.boardURL}})
}

// Help explains how to use the bot.
func (h *Handlers) Help(ctx context.Context, telegramID int64) (Response, error) {
	u, ok, err := h.user(ctx, telegramID)
	if err != nil || !ok {
		return startFirst(err)
	}
	return send(Reply{Text: i18n.T(u.Locale, i18n.Help), Keyboard: h.withBoard(nil, u.Locale)}), nil
}

// Inbox starts clarifying from the oldest Inbox item, abandoning any unfinished dialog.
func (h *Handlers) Inbox(ctx context.Context, telegramID int64) (Response, error) {
	u, ok, err := h.user(ctx, telegramID)
	if err != nil || !ok {
		return startFirst(err)
	}
	if err := h.dialogs.Clear(ctx, u.ID); err != nil {
		return Response{}, err
	}
	next, err := h.nextInboxItem(ctx, u)
	if err != nil {
		return Response{}, err
	}
	return send(next...), nil
}

// Cancel stops clarifying.
func (h *Handlers) Cancel(ctx context.Context, telegramID int64) (Response, error) {
	u, ok, err := h.user(ctx, telegramID)
	if err != nil || !ok {
		return startFirst(err)
	}
	if err := h.dialogs.Clear(ctx, u.ID); err != nil {
		return Response{}, err
	}
	return send(Reply{Text: i18n.T(u.Locale, i18n.ClarifyStopped)}), nil
}

// Text handles a text message: an answer to the bot's question, an unknown command, or a capture.
// replyTo is the ID of the message this one replies to, 0 if it is not a reply.
func (h *Handlers) Text(ctx context.Context, telegramID int64, text string, replyTo int) (Response, error) {
	u, ok, err := h.user(ctx, telegramID)
	if err != nil || !ok {
		return startFirst(err)
	}
	if strings.HasPrefix(text, "/") {
		return send(Reply{Text: i18n.T(u.Locale, i18n.UnknownCommand)}), nil
	}
	if replyTo != 0 {
		captioned, err := h.gtd.Caption(ctx, u.ID, replyTo, text)
		if err != nil {
			return Response{}, err
		}
		if captioned {
			return send(Reply{Text: i18n.T(u.Locale, i18n.Captured)}), nil
		}
	}
	d, err := h.dialogs.Load(ctx, u.ID)
	if err != nil {
		return Response{}, err
	}
	if d.Step != stepNone && replyTo != 0 && replyTo == d.PromptID {
		return h.answerInput(ctx, u, d, text)
	}
	if _, err := h.gtd.CaptureText(ctx, u.ID, text); err != nil {
		return Response{}, err
	}
	if d.Step != stepNone {
		return send(Reply{Text: i18n.T(u.Locale, i18n.CapturedNotAnswer)}), nil
	}
	return send(Reply{Text: i18n.T(u.Locale, i18n.Captured)}), nil
}

// Prompted records the Telegram message ID of a sent Prompt, so that replies to it answer the dialog.
func (h *Handlers) Prompted(ctx context.Context, telegramID int64, messageID int) error {
	u, ok, err := h.user(ctx, telegramID)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("prompt sent to an unregistered user")
	}
	d, err := h.dialogs.Load(ctx, u.ID)
	if err != nil {
		return err
	}
	if d.Step == stepNone {
		return nil // the dialog ended (button, /inbox, /cancel) before the prompt was recorded
	}
	d.PromptID = messageID
	return h.dialogs.Save(ctx, u.ID, d)
}

// Unblocked is called when the user unblocks the bot (or starts it again after blocking).
func (h *Handlers) Unblocked(ctx context.Context, telegramID int64) error {
	u, ok, err := h.user(ctx, telegramID)
	if err != nil || !ok {
		return err // an unregistered user has nothing to resume
	}
	return h.identity.Unblock(ctx, u.ID)
}

// Unsupported answers messages the bot cannot handle (photos, stickers, ...).
func (h *Handlers) Unsupported(ctx context.Context, telegramID int64) (Response, error) {
	u, ok, err := h.user(ctx, telegramID)
	if err != nil || !ok {
		return startFirst(err)
	}
	if h.voice {
		return send(Reply{Text: i18n.T(u.Locale, i18n.Supported)}), nil
	}
	return send(Reply{Text: i18n.T(u.Locale, i18n.OnlyText)}), nil
}

// maxVoiceBytes is the largest file a bot can download from Telegram.
const maxVoiceBytes = 20_000_000

// Voice captures a voice message to the Inbox; it is transcribed in the background.
// messageID is the user's message, which the transcript replies to.
func (h *Handlers) Voice(ctx context.Context, telegramID int64, fileID string, size int64, messageID int) (Response, error) {
	if !h.voice {
		return h.Unsupported(ctx, telegramID)
	}
	u, ok, err := h.user(ctx, telegramID)
	if err != nil || !ok {
		return startFirst(err)
	}
	if size > maxVoiceBytes {
		return send(Reply{Text: i18n.T(u.Locale, i18n.VoiceTooLarge)}), nil
	}
	if _, err := h.gtd.CaptureVoice(ctx, u.ID, fileID, messageID); err != nil {
		return Response{}, err
	}
	return send(Reply{Text: i18n.T(u.Locale, i18n.VoiceProcessing)}), nil
}

// Callback handles an inline button press.
func (h *Handlers) Callback(ctx context.Context, telegramID int64, data string) (Response, error) {
	if locale, ok := strings.CutPrefix(data, languagePrefix); ok {
		return h.chooseLanguage(ctx, telegramID, locale)
	}
	if data == processInboxData {
		return h.Inbox(ctx, telegramID)
	}
	u, ok, err := h.user(ctx, telegramID)
	if err != nil || !ok {
		return startFirst(err)
	}
	switch {
	case strings.HasPrefix(data, questionPrefix):
		return h.answerQuestion(ctx, u, data)
	case strings.HasPrefix(data, contextPrefix):
		return h.chooseContext(ctx, u, data)
	case strings.HasPrefix(data, stopRepeatPrefix):
		return h.stopRepeat(ctx, u, data)
	case strings.HasPrefix(data, trashPrefix):
		return h.trashAction(ctx, u, data)
	case strings.HasPrefix(data, retitlePrefix):
		return h.askTitle(ctx, u, data)
	case strings.HasPrefix(data, expectedPrefix):
		return h.chooseExpected(ctx, u, data)
	case strings.HasPrefix(data, postponePrefix):
		return h.postponeFollowup(ctx, u, data)
	case strings.HasPrefix(data, pagePrefix):
		return h.showPage(ctx, u, data)
	case strings.HasPrefix(data, donePrefix):
		return h.complete(ctx, u, data)
	case strings.HasPrefix(data, showMediaPrefix):
		return h.showMedia(ctx, u, data)
	case strings.HasPrefix(data, todayPrefix):
		return h.today(ctx, u, data)
	case strings.HasPrefix(data, syncPrefix):
		return h.syncCalendar(ctx, u, data)
	case strings.HasPrefix(data, contextsPrefix):
		return h.manageContext(ctx, u, data)
	case strings.HasPrefix(data, settingsPrefix):
		return h.changeSettings(ctx, u, data)
	case strings.HasPrefix(data, reviewPrefix) || data == reviewStartData:
		return h.review(ctx, u, data)
	case strings.HasPrefix(data, reviewStepContextPrefix):
		return h.addProjectStep(ctx, u, data)
	default:
		return Response{}, fmt.Errorf("unknown callback data %q", data)
	}
}

const languagePrefix = "lang:"

// chooseLanguage registers the user with the chosen locale.
func (h *Handlers) chooseLanguage(ctx context.Context, telegramID int64, code string) (Response, error) {
	locale, err := i18n.ParseLocale(code)
	if err != nil {
		return Response{}, err
	}
	u, err := h.identity.RegisterTelegram(ctx, telegramID, locale)
	if errors.Is(err, identity.ErrAlreadyRegistered) {
		u, err = h.identity.FindByTelegramID(ctx, telegramID)
	}
	if err != nil {
		return Response{}, err
	}
	welcome := Reply{Text: i18n.T(u.Locale, i18n.Welcome), Keyboard: h.withBoard(nil, u.Locale)}
	return Response{Replace: &welcome}, nil
}

func languageChoice() Reply {
	row := make([]Button, 0, len(i18n.Locales))
	for _, l := range i18n.Locales {
		row = append(row, Button{Text: i18n.LanguageNames[l], Data: languagePrefix + string(l)})
	}
	return Reply{Text: i18n.ChooseLanguage, Keyboard: [][]Button{row}}
}

// startFirst is the answer to an unregistered user, or passes err through.
func startFirst(err error) (Response, error) {
	if err != nil {
		return Response{}, err
	}
	return send(Reply{Text: i18n.StartFirst}), nil
}
