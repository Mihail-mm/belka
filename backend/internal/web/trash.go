package web

import (
	"net/http"
	"strconv"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
)

// trashPageSize is how many trashed cards one page of the trash shows.
const trashPageSize = 50

// trash returns a page of the trash, the latest trashed first: ?page=0.
func (s *Server) trash(w http.ResponseWriter, r *http.Request, sess Session) {
	page := 0
	if p := r.URL.Query().Get("page"); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			problem(w, http.StatusUnprocessableEntity, "invalid_page", "The page is a number from 0.")
			return
		}
		page = n
	}
	entries, more, err := s.gtd.ListPage(r.Context(), sess.User.ID, gtd.ListTrash, page, trashPageSize)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	cards := make([]cardJSON, 0, len(entries))
	for _, e := range entries {
		c := s.card(sess.User.ID, e)
		c.TrashedAt = optionalTime(e.TrashedAt)
		cards = append(cards, c)
	}
	writeJSON(w, http.StatusOK, columnJSON{Cards: cards, More: more})
}

// restoreItem takes an item out of the trash back into the Inbox.
func (s *Server) restoreItem(w http.ResponseWriter, r *http.Request, sess Session) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	if err := s.gtd.Restore(r.Context(), sess.User.ID, id); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// deleteItem deletes an item in the trash for good.
func (s *Server) deleteItem(w http.ResponseWriter, r *http.Request, sess Session) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	if err := s.gtd.DeleteForever(r.Context(), sess.User.ID, id); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
