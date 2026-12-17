package web

import (
	"net/http"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
)

type propertyJSON struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

func propertiesJSON(props []gtd.Property) []propertyJSON {
	out := make([]propertyJSON, 0, len(props))
	for _, p := range props {
		out = append(out, propertyJSON(p))
	}
	return out
}

// setTags replaces an item's tags: {"tags": ["trip", "work"]}.
func (s *Server) setTags(w http.ResponseWriter, r *http.Request, sess Session) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	var body struct {
		Tags []string `json:"tags"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	tags, err := s.gtd.SetTags(r.Context(), sess.User.ID, id, body.Tags)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]string{"tags": tags})
}

// setProperties replaces an item's properties: {"properties": [{"key": "area", "value": "Work"}]}.
func (s *Server) setProperties(w http.ResponseWriter, r *http.Request, sess Session) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	var body struct {
		Properties []propertyJSON `json:"properties"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	props := make([]gtd.Property, 0, len(body.Properties))
	for _, p := range body.Properties {
		props = append(props, gtd.Property(p))
	}
	stored, err := s.gtd.SetProperties(r.Context(), sess.User.ID, id, props)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]propertyJSON{"properties": propertiesJSON(stored)})
}
