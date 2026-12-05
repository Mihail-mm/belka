// Package telegram is the Telegram bot adapter: it turns updates into
// application calls and the results into replies.
package telegram

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
)

const languageCallbackPrefix = "lang:"

// Identity finds and registers users.
type Identity interface {
	FindByTelegramID(ctx context.Context, telegramID int64) (identity.User, error)
	RegisterTelegram(ctx context.Context, telegramID int64, locale i18n.Locale) (identity.User, error)
}

// Capture stores captured thoughts.
type Capture interface {
	CaptureText(ctx context.Context, userID uuid.UUID, content string) (uuid.UUID, error)
}

// Button is an inline keyboard button.
type Button struct {
	Text string
	Data string
}

// Reply is what the bot sends back.
type Reply struct {
	Text     string
	Keyboard [][]Button
}

// Handlers implement the bot's behaviour independently of the Telegram transport.
type Handlers struct {
	identity Identity
	capture  Capture
}

// NewHandlers returns Handlers using the given services.
func NewHandlers(id Identity, c Capture) *Handlers {
	return &Handlers{identity: id, capture: c}
}

// Start greets a registered user or asks a new one to choose a language.
func (h *Handlers) Start(ctx context.Context, telegramID int64) (Reply, error) {
	u, err := h.identity.FindByTelegramID(ctx, telegramID)
	if errors.Is(err, identity.ErrNotFound) {
		return languageChoice(), nil
	}
	if err != nil {
		return Reply{}, err
	}
	return Reply{Text: i18n.T(u.Locale, i18n.Welcome)}, nil
}

// ChooseLanguage registers the user with the language from callback data "lang:<locale>".
func (h *Handlers) ChooseLanguage(ctx context.Context, telegramID int64, data string) (Reply, error) {
	locale, err := i18n.ParseLocale(strings.TrimPrefix(data, languageCallbackPrefix))
	if err != nil {
		return Reply{}, err
	}
	u, err := h.identity.RegisterTelegram(ctx, telegramID, locale)
	if errors.Is(err, identity.ErrAlreadyRegistered) {
		return h.Start(ctx, telegramID)
	}
	if err != nil {
		return Reply{}, err
	}
	return Reply{Text: i18n.T(u.Locale, i18n.Welcome)}, nil
}

// Text captures a text message into the Inbox. Unknown commands are not captured.
func (h *Handlers) Text(ctx context.Context, telegramID int64, text string) (Reply, error) {
	u, err := h.identity.FindByTelegramID(ctx, telegramID)
	if errors.Is(err, identity.ErrNotFound) {
		return Reply{Text: i18n.StartFirst}, nil
	}
	if err != nil {
		return Reply{}, err
	}
	if strings.HasPrefix(text, "/") {
		return Reply{Text: i18n.T(u.Locale, i18n.UnknownCommand)}, nil
	}
	if _, err := h.capture.CaptureText(ctx, u.ID, text); err != nil {
		return Reply{}, err
	}
	return Reply{Text: i18n.T(u.Locale, i18n.Captured)}, nil
}

// Unsupported answers messages the bot cannot handle yet (voice, photos, ...).
func (h *Handlers) Unsupported(ctx context.Context, telegramID int64) (Reply, error) {
	u, err := h.identity.FindByTelegramID(ctx, telegramID)
	if errors.Is(err, identity.ErrNotFound) {
		return Reply{Text: i18n.StartFirst}, nil
	}
	if err != nil {
		return Reply{}, err
	}
	return Reply{Text: i18n.T(u.Locale, i18n.OnlyText)}, nil
}

func languageChoice() Reply {
	row := make([]Button, 0, len(i18n.Locales))
	for _, l := range i18n.Locales {
		row = append(row, Button{Text: i18n.LanguageNames[l], Data: languageCallbackPrefix + string(l)})
	}
	return Reply{Text: i18n.ChooseLanguage, Keyboard: [][]Button{row}}
}
