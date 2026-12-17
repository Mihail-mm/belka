package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/Mihail-mm/belka/backend/internal/identity"
)

// signInWebApp signs in from the Telegram Mini App: {"init_data": "<Telegram.WebApp.initData>"}.
func (s *Server) signInWebApp(w http.ResponseWriter, r *http.Request) {
	var body struct {
		InitData string `json:"init_data"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	telegramID, err := checkInitData(body.InitData, s.botToken, s.now())
	s.signIn(w, r, telegramID, err)
}

// signInWidget signs in from the browser with the fields the Telegram Login Widget
// passes to its callback, as they are. Numbers are kept as sent: the hash covers their text.
func (s *Server) signInWidget(w http.ResponseWriter, r *http.Request) {
	var raw map[string]any
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		problem(w, http.StatusBadRequest, "bad_request", "The request body is not valid JSON.")
		return
	}
	fields := make(map[string]string, len(raw))
	for k, v := range raw {
		switch v := v.(type) {
		case string:
			fields[k] = v
		case json.Number:
			fields[k] = v.String()
		}
	}
	telegramID, err := checkWidget(fields, s.botToken, s.now())
	s.signIn(w, r, telegramID, err)
}

// signIn starts a session for a user registered with the bot. Telegram data that
// fails the check is answered with 401; a stranger is asked to start the bot first,
// which picks the language and creates the account.
func (s *Server) signIn(w http.ResponseWriter, r *http.Request, telegramID int64, checkErr error) {
	if checkErr != nil {
		s.logger.Warn("web sign-in refused", "err", checkErr)
		problem(w, http.StatusUnauthorized, "bad_login", "Telegram did not confirm the sign-in.")
		return
	}
	u, err := s.users.FindByTelegramID(r.Context(), telegramID)
	if errors.Is(err, identity.ErrNotFound) {
		problem(w, http.StatusForbidden, "start_bot_first", "Open the bot and press Start first.")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	token, err := s.sessions.Create(r.Context(), u.ID, telegramID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token})
}

func (s *Server) signOut(w http.ResponseWriter, r *http.Request, _ Session) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if err := s.sessions.Delete(r.Context(), token); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// config is what the board needs before signing in.
func (s *Server) config(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"bot_username": s.botUsername})
}

func (s *Server) me(w http.ResponseWriter, _ *http.Request, sess Session) {
	writeJSON(w, http.StatusOK, map[string]any{
		"locale":          string(sess.User.Locale),
		"timezone":        sess.User.Timezone,
		"google_calendar": s.calendar != nil,
	})
}

// syncCalendar reads the user's Google calendars into Belka at once.
func (s *Server) syncCalendar(w http.ResponseWriter, r *http.Request, sess Session) {
	if s.calendar == nil {
		problem(w, http.StatusNotFound, "google_off", "Google Calendar is off on this server.")
		return
	}
	if err := s.calendar.PullNow(r.Context(), sess.User.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
