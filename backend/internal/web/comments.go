package web

import (
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
)

type commentJSON struct {
	ID        uuid.UUID  `json:"id"`
	Body      string     `json:"body"`
	CreatedAt time.Time  `json:"created_at"`
	EditedAt  *time.Time `json:"edited_at"`
}

func commentOf(c gtd.Comment) commentJSON {
	return commentJSON{ID: c.ID, Body: c.Body, CreatedAt: c.CreatedAt, EditedAt: c.EditedAt}
}

func commentsJSON(comments []gtd.Comment) []commentJSON {
	out := make([]commentJSON, 0, len(comments))
	for _, c := range comments {
		out = append(out, commentOf(c))
	}
	return out
}

// addComment comments on an item: {"body": "..."}.
func (s *Server) addComment(w http.ResponseWriter, r *http.Request, sess Session) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	var body struct {
		Body string `json:"body"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	c, err := s.gtd.AddComment(r.Context(), sess.User.ID, id, body.Body)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, commentOf(c))
}

// editComment replaces a comment's text: {"body": "..."}.
func (s *Server) editComment(w http.ResponseWriter, r *http.Request, sess Session) {
	id, ok := commentID(w, r)
	if !ok {
		return
	}
	var body struct {
		Body string `json:"body"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	c, err := s.gtd.EditComment(r.Context(), sess.User.ID, id, body.Body)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, commentOf(c))
}

func (s *Server) deleteComment(w http.ResponseWriter, r *http.Request, sess Session) {
	id, ok := commentID(w, r)
	if !ok {
		return
	}
	if err := s.gtd.DeleteComment(r.Context(), sess.User.ID, id); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func commentID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		problem(w, http.StatusNotFound, "not_found", "No such comment.")
		return uuid.Nil, false
	}
	return id, true
}
