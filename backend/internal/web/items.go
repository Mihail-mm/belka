package web

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
)

// addItem captures {"content": "..."} into the Inbox, as a text message to the bot does.
func (s *Server) addItem(w http.ResponseWriter, r *http.Request, sess Session) {
	var body struct {
		Content string `json:"content"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	id, err := s.gtd.CaptureText(r.Context(), sess.User.ID, body.Content)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]uuid.UUID{"id": id})
}

// completeItem marks a next action, waiting-for or calendar item done; other lists
// are done with the move "done_now".
func (s *Server) completeItem(w http.ResponseWriter, r *http.Request, sess Session) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	if err := s.gtd.Complete(r.Context(), sess.User.ID, id); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// moveItem puts an item into another list: {"decision": {...}}, see decisionJSON.
func (s *Server) moveItem(w http.ResponseWriter, r *http.Request, sess Session) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	var body struct {
		Decision decisionJSON `json:"decision"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	loc, err := time.LoadLocation(sess.User.Timezone)
	if err != nil {
		s.fail(w, r, fmt.Errorf("load timezone %q: %w", sess.User.Timezone, err))
		return
	}
	d, err := body.Decision.decision(loc)
	if err != nil {
		problem(w, http.StatusUnprocessableEntity, "invalid_decision", err.Error())
		return
	}
	if err := s.gtd.Move(r.Context(), sess.User.ID, id, d); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// sendMedia asks the bot to send the item's photos and videos to the user's chat:
// the way to watch a video too large for the board.
func (s *Server) sendMedia(w http.ResponseWriter, r *http.Request, sess Session) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	media, err := s.gtd.Media(r.Context(), sess.User.ID, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if len(media) == 0 {
		problem(w, http.StatusNotFound, "not_found", "The item has no media.")
		return
	}
	if err := s.telegram.SendMedia(r.Context(), sess.TelegramID, media); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// decisionJSON is where a card is moved, a union on "type" (docs/design/api.md):
//
//	{"type": "inbox" | "trash" | "note" | "someday" | "done_now"}
//	{"type": "next", "context_id": "…"}
//	{"type": "waiting", "waiting_for": "Nino", "expected_on": "2026-12-20"}   expected_on is optional
//	{"type": "calendar", "due_on": "2026-12-20", "due_time": "10:00"}           without due_time: all day
//	{"type": "project", "outcome": "…", "plan": "…", "first_step": {"content": "…", "context_id": "…"}}
//
// Days and times are the user's local ones: the board need not know timezone rules.
type decisionJSON struct {
	Type       string    `json:"type"`
	ContextID  uuid.UUID `json:"context_id"`
	WaitingFor string    `json:"waiting_for"`
	ExpectedOn string    `json:"expected_on"`
	Recurrence string    `json:"recurrence"`
	DueOn      string    `json:"due_on"`
	DueTime    string    `json:"due_time"`
	Outcome    string    `json:"outcome"`
	Plan       string    `json:"plan"`
	FirstStep  struct {
		Content   string    `json:"content"`
		ContextID uuid.UUID `json:"context_id"`
	} `json:"first_step"`
}

func (d decisionJSON) decision(loc *time.Location) (gtd.Decision, error) {
	switch d.Type {
	case "inbox":
		return gtd.Inbox{}, nil
	case "trash":
		return gtd.Trash{}, nil
	case "note":
		return gtd.Note{}, nil
	case "someday":
		return gtd.Someday{}, nil
	case "done_now":
		return gtd.DoneNow{}, nil
	case "next":
		if d.ContextID == uuid.Nil {
			return nil, errors.New("context_id is required")
		}
		return gtd.Next{ContextID: d.ContextID}, nil
	case "waiting":
		return d.waiting(loc)
	case "calendar":
		return d.calendar(loc)
	case "project":
		if strings.TrimSpace(d.Outcome) == "" || strings.TrimSpace(d.FirstStep.Content) == "" || d.FirstStep.ContextID == uuid.Nil {
			return nil, errors.New("outcome and first_step with content and context_id are required")
		}
		return gtd.Project{Outcome: d.Outcome, Plan: d.Plan, FirstStep: d.FirstStep.Content, FirstContextID: d.FirstStep.ContextID}, nil
	default:
		return nil, fmt.Errorf("unknown decision type %q", d.Type)
	}
}

func (d decisionJSON) waiting(loc *time.Location) (gtd.Decision, error) {
	if strings.TrimSpace(d.WaitingFor) == "" {
		return nil, errors.New("waiting_for is required")
	}
	w := gtd.Waiting{For: d.WaitingFor}
	if d.ExpectedOn != "" {
		day, err := time.ParseInLocation(time.DateOnly, d.ExpectedOn, loc)
		if err != nil {
			return nil, errors.New("expected_on must be a date like 2026-12-20")
		}
		w.ExpectedAt = day
	}
	return w, nil
}

func (d decisionJSON) calendar(loc *time.Location) (gtd.Decision, error) {
	if !gtd.ValidRecurrence(d.Recurrence) {
		return nil, errors.New("invalid recurrence")
	}
	if d.DueTime == "" {
		day, err := time.Parse(time.DateOnly, d.DueOn)
		if err != nil {
			return nil, errors.New("due_on must be a date like 2026-12-20")
		}
		at, _ := gtd.LocalTime(day, loc)
		return gtd.Calendar{DueAt: at, AllDay: true, Recurrence: d.Recurrence}, nil
	}
	wall, err := time.Parse(time.DateOnly+" 15:04", d.DueOn+" "+d.DueTime)
	if err != nil {
		return nil, errors.New("due_on and due_time must be like 2026-12-20 and 10:00")
	}
	at, exact := gtd.LocalTime(wall, loc)
	if !exact {
		return nil, errors.New("due_time does not exist on this date in your timezone")
	}
	return gtd.Calendar{DueAt: at, Recurrence: d.Recurrence}, nil
}

// setText replaces an item's title and description: {"content": "…", "description": "…"}.
func (s *Server) setText(w http.ResponseWriter, r *http.Request, sess Session) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	var body struct {
		Content     string `json:"content"`
		Description string `json:"description"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if err := s.gtd.SetText(r.Context(), sess.User.ID, id, body.Content, body.Description); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setRecurrence changes how a calendar item repeats after completion: {"recurrence": "weekly"};
// "" stops it repeating.
func (s *Server) setRecurrence(w http.ResponseWriter, r *http.Request, sess Session) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	var body struct {
		Recurrence *string `json:"recurrence"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Recurrence == nil {
		s.fail(w, r, gtd.ErrBadRecurrence)
		return
	}
	if err := s.gtd.SetRecurrence(r.Context(), sess.User.ID, id, *body.Recurrence); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
