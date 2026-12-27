// Package web serves the HTTP API of the board, the Telegram Mini App and site that
// show the GTD lists as columns of cards (docs/design/api.md).
package web

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/google"
	"github.com/Mihail-mm/belka/backend/internal/gtd"
	"github.com/Mihail-mm/belka/backend/internal/identity"
)

// Users finds the users registered with the bot (identity.Service).
type Users interface {
	FindByTelegramID(ctx context.Context, telegramID int64) (identity.User, error)
}

// Sessions keeps sign-ins (PGSessions).
type Sessions interface {
	Create(ctx context.Context, userID uuid.UUID, telegramID int64) (string, error)
	Session(ctx context.Context, token string) (Session, error)
	Delete(ctx context.Context, token string) error
}

// GTD is what the board reads and changes (gtd.Service).
type GTD interface {
	FilteredPage(ctx context.Context, userID uuid.UUID, list gtd.List, f gtd.Filter, size int) ([]gtd.Entry, bool, error)
	ActiveProjects(ctx context.Context, userID uuid.UUID, page, size int) ([]gtd.ProjectSummary, bool, error)
	Contexts(ctx context.Context, userID uuid.UUID) ([]gtd.Context, error)
	Item(ctx context.Context, userID, itemID uuid.UUID) (gtd.Item, error)
	Media(ctx context.Context, userID, itemID uuid.UUID) ([]gtd.Media, error)
	CaptureText(ctx context.Context, userID uuid.UUID, content string) (uuid.UUID, error)
	Comments(ctx context.Context, userID, itemID uuid.UUID) ([]gtd.Comment, error)
	AddComment(ctx context.Context, userID, itemID uuid.UUID, body string) (gtd.Comment, error)
	EditComment(ctx context.Context, userID, commentID uuid.UUID, body string) (gtd.Comment, error)
	DeleteComment(ctx context.Context, userID, commentID uuid.UUID) error
	ItemTags(ctx context.Context, userID, itemID uuid.UUID) ([]string, error)
	ListPage(ctx context.Context, userID uuid.UUID, list gtd.List, page, size int) ([]gtd.Entry, bool, error)
	Restore(ctx context.Context, userID, itemID uuid.UUID) error
	DeleteForever(ctx context.Context, userID, itemID uuid.UUID) error
	SetRecurrence(ctx context.Context, userID, itemID uuid.UUID, rule string) error
	SetText(ctx context.Context, userID, itemID uuid.UUID, title, description string) error
	SetTags(ctx context.Context, userID, itemID uuid.UUID, tags []string) ([]string, error)
	ItemProperties(ctx context.Context, userID, itemID uuid.UUID) ([]gtd.Property, error)
	SetProperties(ctx context.Context, userID, itemID uuid.UUID, props []gtd.Property) ([]gtd.Property, error)
	TagNames(ctx context.Context, userID uuid.UUID) ([]string, error)
	PropertyValues(ctx context.Context, userID uuid.UUID) (map[string][]string, error)
	Complete(ctx context.Context, userID, itemID uuid.UUID) error
	Move(ctx context.Context, userID, itemID uuid.UUID, d gtd.Decision) error
}

// Telegram reaches the files kept in Telegram and the user's chat (telegram.Bot).
type Telegram interface {
	// FileLink returns where to download a file; tooBig if the Bot API refuses
	// files of its size (over 20 MB).
	FileLink(ctx context.Context, fileID string) (link string, tooBig bool, err error)
	SendMedia(ctx context.Context, telegramID int64, media []gtd.Media) error
}

// CalendarSync reads the user's Google calendars at once (google.Puller).
type CalendarSync interface {
	// PullNow returns google.ErrNotConnected if the user has no working connection.
	PullNow(ctx context.Context, userID uuid.UUID) error
}

// Server is the board's HTTP API under /api/v1.
type Server struct {
	users       Users
	sessions    Sessions
	gtd         GTD
	telegram    Telegram
	calendar    CalendarSync // nil: Google Calendar is off
	botToken    string
	botUsername string
	media       *mediaSigner
	files       *http.Client // downloads from Telegram's file server
	logger      *slog.Logger
	now         func() time.Time
}

// NewServer returns a Server; a nil calendar turns Google Calendar off, botToken checks
// the Telegram sign-ins, botUsername is shown by the Login Widget.
func NewServer(users Users, sessions Sessions, g GTD, tg Telegram, calendar CalendarSync, botToken, botUsername string, logger *slog.Logger) (*Server, error) {
	signer, err := newMediaSigner()
	if err != nil {
		return nil, err
	}
	return &Server{
		users: users, sessions: sessions, gtd: g, telegram: tg, calendar: calendar,
		botToken: botToken, botUsername: botUsername,
		media: signer, files: &http.Client{}, logger: logger, now: time.Now,
	}, nil
}

// Routes registers the API on mux.
func (s *Server) Routes(mux interface{ Handle(string, http.Handler) }) {
	handle := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, h) }
	signedIn := func(pattern string, h func(http.ResponseWriter, *http.Request, Session)) {
		mux.Handle(pattern, s.withSession(h))
	}
	handle("POST /api/v1/auth/webapp", s.signInWebApp)
	handle("POST /api/v1/auth/widget", s.signInWidget)
	handle("GET /api/v1/config", s.config)
	handle("GET /api/v1/media/{user}/{item}/{n}", s.serveMedia)
	signedIn("POST /api/v1/auth/logout", s.signOut)
	signedIn("GET /api/v1/me", s.me)
	signedIn("GET /api/v1/board", s.board)
	signedIn("GET /api/v1/items/{id}", s.item)
	signedIn("POST /api/v1/items", s.addItem)
	signedIn("PUT /api/v1/items/{id}/text", s.setText)
	signedIn("PUT /api/v1/items/{id}/recurrence", s.setRecurrence)
	signedIn("POST /api/v1/items/{id}/complete", s.completeItem)
	signedIn("GET /api/v1/trash", s.trash)
	signedIn("POST /api/v1/items/{id}/restore", s.restoreItem)
	signedIn("DELETE /api/v1/items/{id}", s.deleteItem)
	signedIn("POST /api/v1/items/{id}/move", s.moveItem)
	signedIn("POST /api/v1/items/{id}/send-media", s.sendMedia)
	signedIn("POST /api/v1/items/{id}/comments", s.addComment)
	signedIn("PATCH /api/v1/comments/{id}", s.editComment)
	signedIn("DELETE /api/v1/comments/{id}", s.deleteComment)
	signedIn("PUT /api/v1/items/{id}/tags", s.setTags)
	signedIn("PUT /api/v1/items/{id}/properties", s.setProperties)
	signedIn("POST /api/v1/calendar/sync", s.syncCalendar)
}

// withSession passes the request on with the session of its bearer token.
func (s *Server) withSession(h func(http.ResponseWriter, *http.Request, Session)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			problem(w, http.StatusUnauthorized, "unauthorized", "Sign in first.")
			return
		}
		sess, err := s.sessions.Session(r.Context(), token)
		if errors.Is(err, ErrNoSession) {
			problem(w, http.StatusUnauthorized, "unauthorized", "The session has expired. Sign in again.")
			return
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		h(w, r, sess)
	})
}

// problem writes an RFC 9457 error with a stable code the board can act on.
func problem(w http.ResponseWriter, status int, code, title string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"type": "about:blank", "status": status, "code": code, "title": title})
}

// fail answers an error of the domain with its code, anything else with 500.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, gtd.ErrNotFound):
		problem(w, http.StatusNotFound, "not_found", "No such item.")
	case errors.Is(err, gtd.ErrCommentNotFound):
		problem(w, http.StatusNotFound, "not_found", "No such comment.")
	case errors.Is(err, gtd.ErrBadFilter):
		problem(w, http.StatusUnprocessableEntity, "invalid_filter", err.Error())
	case errors.Is(err, gtd.ErrBadTag):
		problem(w, http.StatusUnprocessableEntity, "invalid_tag", err.Error())
	case errors.Is(err, gtd.ErrBadProperty):
		problem(w, http.StatusUnprocessableEntity, "invalid_property", err.Error())
	case errors.Is(err, gtd.ErrNotOpen):
		problem(w, http.StatusConflict, "not_open", "The item is already done or deleted.")
	case errors.Is(err, gtd.ErrBadRecurrence):
		problem(w, http.StatusUnprocessableEntity, "invalid_recurrence", err.Error())
	case errors.Is(err, gtd.ErrNotInTrash):
		problem(w, http.StatusConflict, "not_in_trash", "The item is not in the trash.")
	case errors.Is(err, gtd.ErrPushPending):
		problem(w, http.StatusConflict, "google_push_pending", "The Google event is still being deleted. Try again in a minute.")
	case errors.Is(err, gtd.ErrReadOnly):
		problem(w, http.StatusConflict, "read_only", "An event of your Google calendar can only be changed in Google.")
	case errors.Is(err, gtd.ErrContextNotFound):
		problem(w, http.StatusConflict, "context_not_found", "The context was deleted.")
	case errors.Is(err, gtd.ErrEmptyContent):
		problem(w, http.StatusUnprocessableEntity, "empty_content", "The text is empty.")
	case errors.Is(err, google.ErrNotConnected):
		problem(w, http.StatusConflict, "google_not_connected", "Google Calendar is not connected. Connect it in the bot's /settings.")
	default:
		s.logger.Error("web api", "method", r.Method, "path", r.URL.Path, "err", err)
		problem(w, http.StatusInternalServerError, "internal", "Something went wrong.")
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// maxBody limits request bodies: the API takes only short JSON.
const maxBody = 64 << 10

// readJSON decodes the body into v; a malformed body is answered with 400.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v); err != nil {
		problem(w, http.StatusBadRequest, "bad_request", "The request body is not valid JSON.")
		return false
	}
	return true
}

// itemID reads the {id} of the path; a malformed one is answered with 404.
func itemID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problem(w, http.StatusNotFound, "not_found", "No such item.")
		return uuid.Nil, false
	}
	return id, true
}
