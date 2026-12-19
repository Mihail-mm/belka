package web

import (
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/gtd"
)

// columnSize caps a column: a personal list longer than this is a sign to clean up.
const columnSize = 300

// boardLists are the board's columns besides Projects, left to right.
var boardLists = []gtd.List{gtd.ListInbox, gtd.ListNext, gtd.ListWaiting, gtd.ListCalendar, gtd.ListSomeday, gtd.ListNotes}

type mediaJSON struct {
	Kind     string  `json:"kind"`
	URL      string  `json:"url"`
	ThumbURL *string `json:"thumb_url"`
}

type cardJSON struct {
	ID                uuid.UUID  `json:"id"`
	Content           string     `json:"content"`
	ContextName       string     `json:"context_name,omitempty"`
	ProjectTitle      string     `json:"project_title,omitempty"`
	DueAt             *time.Time `json:"due_at"`
	Recurrence        string     `json:"recurrence,omitempty"`
	DueAllDay         bool       `json:"due_all_day"`
	ReadOnly          bool       `json:"read_only"`
	MeetingURL        string     `json:"meeting_url,omitempty"`
	WaitingFor        string     `json:"waiting_for,omitempty"`
	WaitingSince      *time.Time `json:"waiting_since"`
	WaitingExpectedAt *time.Time `json:"waiting_expected_at"`
	Comments          int        `json:"comments"`
	Tags              []string   `json:"tags"`
	Cover             *mediaJSON `json:"cover"`
	TrashedAt         *time.Time `json:"trashed_at,omitempty"` // only in the trash
}

type columnJSON struct {
	Cards []cardJSON `json:"cards"`
	More  bool       `json:"more"` // the list is longer than the column shows
}

type projectJSON struct {
	ID          uuid.UUID `json:"id"`
	Title       string    `json:"title"`
	NextActions int       `json:"next_actions"`
}

type contextJSON struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

func optionalTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// mediaOf links the n-th photo or video of an item, and its thumbnail if it has one.
func (s *Server) mediaOf(userID, itemID uuid.UUID, n int, m gtd.Media) mediaJSON {
	now := s.now()
	j := mediaJSON{Kind: m.Kind, URL: s.media.url(userID, itemID, n, false, now)}
	if m.ThumbFileID != "" {
		thumb := s.media.url(userID, itemID, n, true, now)
		j.ThumbURL = &thumb
	}
	return j
}

func (s *Server) card(userID uuid.UUID, e gtd.Entry) cardJSON {
	c := cardJSON{
		ID: e.ID, Content: e.Content, ContextName: e.ContextName, ProjectTitle: e.ProjectTitle,
		DueAt: optionalTime(e.DueAt), DueAllDay: e.DueAllDay, Recurrence: e.Recurrence, ReadOnly: e.ReadOnly, MeetingURL: e.MeetingURL,
		WaitingFor: e.WaitingFor, WaitingSince: optionalTime(e.WaitingSince),
		WaitingExpectedAt: optionalTime(e.WaitingExpectedAt), Comments: e.Comments, Tags: e.Tags,
	}
	if e.Cover != nil {
		cover := s.mediaOf(userID, e.ID, 0, *e.Cover)
		c.Cover = &cover
	}
	return c
}

// board returns every column with the cards that pass the filter in the query
// (see parseFilter), the projects and the contexts.
func (s *Server) board(w http.ResponseWriter, r *http.Request, sess Session) {
	ctx, userID := r.Context(), sess.User.ID
	loc, err := time.LoadLocation(sess.User.Timezone)
	if err != nil {
		s.fail(w, r, fmt.Errorf("load timezone %q: %w", sess.User.Timezone, err))
		return
	}
	filter, err := parseFilter(r.URL.Query(), loc)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	lists := make(map[gtd.List]columnJSON, len(boardLists))
	for _, list := range boardLists {
		entries, more, err := s.gtd.FilteredPage(ctx, userID, list, filter, columnSize)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		cards := make([]cardJSON, 0, len(entries))
		for _, e := range entries {
			cards = append(cards, s.card(userID, e))
		}
		lists[list] = columnJSON{Cards: cards, More: more}
	}
	projects, _, err := s.gtd.ActiveProjects(ctx, userID, 0, columnSize)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	contexts, err := s.gtd.Contexts(ctx, userID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	tags, err := s.gtd.TagNames(ctx, userID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	props, err := s.gtd.PropertyValues(ctx, userID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	resp := struct {
		Lists      map[gtd.List]columnJSON `json:"lists"`
		Projects   []projectJSON           `json:"projects"`
		Contexts   []contextJSON           `json:"contexts"`
		Tags       []string                `json:"tags"`       // every tag in use, for autocomplete
		Properties map[string][]string     `json:"properties"` // every property key with its values
	}{
		Lists: lists, Projects: make([]projectJSON, 0, len(projects)), Contexts: make([]contextJSON, 0, len(contexts)),
		Tags: tags, Properties: props,
	}
	for _, p := range projects {
		resp.Projects = append(resp.Projects, projectJSON{ID: p.ID, Title: p.Title, NextActions: p.NextActions})
	}
	for _, c := range contexts {
		resp.Contexts = append(resp.Contexts, contextJSON{ID: c.ID, Name: c.Name})
	}
	writeJSON(w, http.StatusOK, resp)
}

// item returns what the card dialog adds to a card: the forward, the Google event's
// details, all media and the comments.
func (s *Server) item(w http.ResponseWriter, r *http.Request, sess Session) {
	id, ok := itemID(w, r)
	if !ok {
		return
	}
	it, err := s.gtd.Item(r.Context(), sess.User.ID, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	media, err := s.gtd.Media(r.Context(), sess.User.ID, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	comments, err := s.gtd.Comments(r.Context(), sess.User.ID, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	tags, err := s.gtd.ItemTags(r.Context(), sess.User.ID, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	props, err := s.gtd.ItemProperties(r.Context(), sess.User.ID, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	links := make([]mediaJSON, 0, len(media))
	for n, m := range media {
		links = append(links, s.mediaOf(sess.User.ID, id, n, m))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id": it.ID, "list": it.List, "content": it.Content, "description": it.Description, "done": it.Done,
		"forward_from": it.Forward.From, "forward_url": it.Forward.URL, "media": links,
		"comments": commentsJSON(comments), "tags": tags, "properties": propertiesJSON(props),
		"meeting_url": it.Event.MeetingURL, "location": it.Event.Location, "google_description": it.Event.Description,
	})
}
