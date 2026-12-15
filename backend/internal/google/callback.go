package google

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"time"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
)

// CallbackPath is where Google redirects after sign-in; Caddy exposes only /oauth/google/*.
const CallbackPath = "/oauth/google/callback"

// Connector finishes or cancels signing in (Service).
type Connector interface {
	Connect(ctx context.Context, state, code string) (Owner, error)
	Cancel(ctx context.Context, state string) error
}

// Messenger tells the user in Telegram that the calendar is connected.
type Messenger interface {
	SendText(ctx context.Context, telegramID int64, text string) error
}

// Pages are in both languages: before the state is checked we do not know the user.
var (
	pageConnected = page("✓ Google Calendar подключён", "Вернитесь в Telegram.",
		"✓ Google Calendar connected", "Go back to Telegram.")
	pageCancelled = page("Подключение отменено", "Вернитесь в Telegram и попробуйте ещё раз в /settings.",
		"Connection cancelled", "Go back to Telegram and try again in /settings.")
	pageExpired = page("Ссылка устарела", "Откройте /settings в Telegram и нажмите «Google Calendar» ещё раз.",
		"The link has expired", "Open /settings in Telegram and press «Google Calendar» again.")
	pageScopes = page("Нужны оба разрешения", "Belka работает с календарём, только если разрешить оба пункта. Попробуйте ещё раз из /settings.",
		"Both permissions are needed", "Belka works with your calendar only if you allow both items. Try again from /settings.")
	pageAlready = page("Google Calendar уже подключён", "Другое подключение завершилось раньше этого, и подключённым осталось оно. Если нужен другой аккаунт, отключите Google Calendar в /settings и подключите снова.",
		"Google Calendar is already connected", "Another sign-in finished before this one, and that one stays connected. If you need another account, disconnect Google Calendar in /settings and connect again.")
	pageFailed = page("Не получилось подключить календарь", "Попробуйте ещё раз из /settings чуть позже.",
		"Could not connect the calendar", "Try again from /settings a bit later.")
)

// NewCallbackHandler serves CallbackPath.
func NewCallbackHandler(c Connector, m Messenger, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("error") != "" { // the user pressed Cancel on Google's consent screen
			if err := c.Cancel(r.Context(), q.Get("state")); err != nil {
				logger.Error("cancel google sign-in", "err", err)
			}
			writePage(w, http.StatusOK, pageCancelled)
			return
		}
		owner, err := c.Connect(r.Context(), q.Get("state"), q.Get("code"))
		switch {
		case errors.Is(err, ErrStateNotFound):
			writePage(w, http.StatusBadRequest, pageExpired)
			return
		case errors.Is(err, ErrAlreadyConnected):
			writePage(w, http.StatusConflict, pageAlready)
			return
		case errors.Is(err, ErrScopesMissing):
			writePage(w, http.StatusBadRequest, pageScopes)
			return
		case err != nil:
			logger.Error("connect google calendar", "err", err)
			writePage(w, http.StatusInternalServerError, pageFailed)
			return
		}
		// The account is connected even if the browser has gone, so tell the user anyway.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Second)
		defer cancel()
		if err := m.SendText(ctx, owner.TelegramID, i18n.T(owner.Locale, i18n.GoogleConnected)); err != nil {
			logger.Error("tell user google is connected", "telegram_user_id", owner.TelegramID, "err", err)
		}
		writePage(w, http.StatusOK, pageConnected)
	})
}

func page(ruTitle, ruText, enTitle, enText string) string {
	return fmt.Sprintf(`<!doctype html><html><head><meta charset="utf-8">`+
		`<meta name="viewport" content="width=device-width, initial-scale=1"><title>Belka</title></head>`+
		`<body style="font-family: sans-serif; max-width: 32rem; margin: 3rem auto; padding: 0 1rem">`+
		`<h2>%s</h2><p>%s</p><hr><h2>%s</h2><p>%s</p></body></html>`,
		html.EscapeString(ruTitle), html.EscapeString(ruText), html.EscapeString(enTitle), html.EscapeString(enText))
}

func writePage(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}
