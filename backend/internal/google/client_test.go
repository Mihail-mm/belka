package google

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeGoogle serves the token, calendar and revoke endpoints the client uses.
type fakeGoogle struct {
	grantedScope string
	revokeStatus int
	revokeBody   string
	calendarBody map[string]string // the last created calendar
	deleted      string            // the last deleted calendar
	revoked      string
	events       map[string]map[string]any // event ID → the last body written
	inserted     []string                  // event IDs created with POST
	calendarGone bool                      // the user deleted the «Belka» calendar
	remote       []map[string]any          // events GET returns, two per page
	listQueries  []url.Values              // queries of the event list requests
}

func (f *fakeGoogle) client(t *testing.T) *Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			if r.Form.Get("code") != "the-code" || r.Form.Get("client_secret") != "secret" {
				w.WriteHeader(http.StatusBadRequest) // JSON, as Google answers
				_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "access-1", "refresh_token": "refresh-1", "token_type": "Bearer",
				"expires_in": 3600, "scope": f.grantedScope,
			})
		case "refresh_token":
			if r.Form.Get("refresh_token") != "refresh-1" {
				w.WriteHeader(http.StatusBadRequest) // JSON, as Google answers
				_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "access-2", "token_type": "Bearer", "expires_in": 3600})
		}
	})
	mux.HandleFunc("POST /calendar/v3/calendars", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-2" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&f.calendarBody); err != nil {
			t.Error(err)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "belka-cal@group.calendar.google.com"})
	})
	mux.HandleFunc("DELETE /calendar/v3/calendars/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-2" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		f.deleted = r.PathValue("id")
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("PUT /calendar/v3/calendars/{cal}/events/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-2" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if _, ok := f.events[r.PathValue("id")]; f.calendarGone || !ok {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		f.events[r.PathValue("id")] = body
		_ = json.NewEncoder(w).Encode(body)
	})
	mux.HandleFunc("DELETE /calendar/v3/calendars/{cal}/events/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-2" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if _, ok := f.events[r.PathValue("id")]; !ok {
			http.Error(w, "gone", http.StatusGone) // as Google answers for a deleted event
			return
		}
		delete(f.events, r.PathValue("id"))
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("PATCH /calendar/v3/calendars/{cal}/events/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-2" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		event, ok := f.events[r.PathValue("id")]
		if f.calendarGone || !ok {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		var patch map[string]any
		if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
			t.Error(err)
		}
		for k, v := range patch {
			event[k] = v
		}
		_ = json.NewEncoder(w).Encode(event)
	})
	mux.HandleFunc("GET /calendar/v3/calendars/{cal}/events", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-2" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if f.calendarGone {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		f.listQueries = append(f.listQueries, r.URL.Query())
		start, _ := strconv.Atoi(r.URL.Query().Get("pageToken"))
		end := min(start+2, len(f.remote))
		page := map[string]any{"items": f.remote[start:end]}
		if end < len(f.remote) {
			page["nextPageToken"] = strconv.Itoa(end)
		}
		_ = json.NewEncoder(w).Encode(page)
	})
	mux.HandleFunc("GET /calendar/v3/calendars/{cal}/events/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-2" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		for _, e := range f.remote {
			if e["id"] == r.PathValue("id") {
				_ = json.NewEncoder(w).Encode(e)
				return
			}
		}
		http.Error(w, "not found", http.StatusNotFound)
	})
	mux.HandleFunc("POST /calendar/v3/calendars/{cal}/events", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-2" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if f.calendarGone {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		id, _ := body["id"].(string)
		f.events[id] = body
		f.inserted = append(f.inserted, id)
		_ = json.NewEncoder(w).Encode(body)
	})
	mux.HandleFunc("POST /revoke", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		f.revoked = r.Form.Get("token")
		w.WriteHeader(f.revokeStatus)
		_, _ = w.Write([]byte(f.revokeBody))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	c := NewClient("client-id", "secret", "https://belka.example/oauth/google/callback")
	c.oauth.Endpoint.AuthURL = srv.URL + "/auth"
	c.oauth.Endpoint.TokenURL = srv.URL + "/token"
	c.apiBase = srv.URL + "/calendar/v3"
	c.revokeURL = srv.URL + "/revoke"
	return c
}

func TestAuthURLAsksForOfflineAccessAndBothScopes(t *testing.T) {
	c := NewClient("client-id", "secret", "https://belka.example/oauth/google/callback")
	u, err := url.Parse(c.AuthURL("st-1"))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("state") != "st-1" || q.Get("access_type") != "offline" || q.Get("prompt") != "consent" ||
		q.Get("redirect_uri") != "https://belka.example/oauth/google/callback" || q.Get("scope") != strings.Join(scopes, " ") {
		t.Fatalf("auth URL query = %v", q)
	}
}

func TestExchangeAndCreateCalendar(t *testing.T) {
	f := &fakeGoogle{grantedScope: strings.Join(scopes, " ")}
	c := f.client(t)
	refresh, err := c.Exchange(t.Context(), "the-code")
	if err != nil || refresh != "refresh-1" {
		t.Fatalf("Exchange = %q, %v", refresh, err)
	}
	id, err := c.CreateCalendar(t.Context(), refresh, "Asia/Tbilisi")
	if err != nil || id != "belka-cal@group.calendar.google.com" {
		t.Fatalf("CreateCalendar = %q, %v", id, err)
	}
	if f.calendarBody["summary"] != "Belka" || f.calendarBody["timeZone"] != "Asia/Tbilisi" {
		t.Fatalf("created calendar = %v", f.calendarBody)
	}

	if err := c.DeleteCalendar(t.Context(), refresh, id); err != nil {
		t.Fatal(err)
	}
	if f.deleted != id {
		t.Fatalf("deleted calendar %q, want %q", f.deleted, id)
	}
}

func TestExchangeRejectsMissingScope(t *testing.T) {
	f := &fakeGoogle{grantedScope: scopes[0]} // the user unticked reading other calendars
	if _, err := f.client(t).Exchange(t.Context(), "the-code"); !errors.Is(err, ErrScopesMissing) {
		t.Fatalf("Exchange = %v, want ErrScopesMissing", err)
	}
}

func TestRevoke(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		ok     bool
	}{
		{"revoked", http.StatusOK, "", true},
		{"already invalid", http.StatusBadRequest, `{"error":"invalid_token"}`, true},
		{"google error", http.StatusInternalServerError, "boom", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeGoogle{revokeStatus: tc.status, revokeBody: tc.body}
			err := f.client(t).Revoke(t.Context(), "refresh-1")
			if (err == nil) != tc.ok {
				t.Fatalf("Revoke = %v, want ok=%v", err, tc.ok)
			}
			if f.revoked != "refresh-1" {
				t.Fatalf("revoked %q", f.revoked)
			}
		})
	}
}

func TestPutEvent(t *testing.T) {
	tbilisi, err := time.LoadLocation("Asia/Tbilisi")
	if err != nil {
		t.Fatal(err)
	}
	const id = "0193f1c27a4b7c3d9e8f0a1b2c3d4e5f"
	f := &fakeGoogle{events: map[string]map[string]any{}}
	c := f.client(t)
	ctx := t.Context()

	timed := Event{ID: id, Summary: "dentist", Start: time.Date(2026, 12, 20, 9, 30, 0, 0, tbilisi), Location: tbilisi}
	if err := c.PutEvent(ctx, "refresh-1", "belka-cal", timed); err != nil {
		t.Fatal(err)
	}
	if len(f.inserted) != 1 || f.inserted[0] != id {
		t.Fatalf("inserted = %v, want the new event created with its own ID", f.inserted)
	}
	got := f.events[id]
	if got["summary"] != "dentist" || got["status"] != "confirmed" ||
		got["start"].(map[string]any)["dateTime"] != "2026-12-20T09:30:00+04:00" ||
		got["end"].(map[string]any)["dateTime"] != "2026-12-20T10:00:00+04:00" ||
		got["start"].(map[string]any)["timeZone"] != "Asia/Tbilisi" ||
		got["reminders"].(map[string]any)["useDefault"] != false {
		t.Fatalf("timed event = %v", got)
	}

	allDay := Event{ID: id, Summary: "✓ dentist", Start: time.Date(2026, 12, 20, 0, 0, 0, 0, tbilisi), AllDay: true, Location: tbilisi}
	if err := c.PutEvent(ctx, "refresh-1", "belka-cal", allDay); err != nil {
		t.Fatal(err)
	}
	if len(f.inserted) != 1 {
		t.Fatalf("inserted = %v: an existing event was created again", f.inserted)
	}
	got = f.events[id]
	if got["summary"] != "✓ dentist" ||
		got["start"].(map[string]any)["date"] != "2026-12-20" ||
		got["end"].(map[string]any)["date"] != "2026-12-21" {
		t.Fatalf("all-day event = %v", got)
	}
}

func TestDeleteEvent(t *testing.T) {
	f := &fakeGoogle{events: map[string]map[string]any{"evt1": {"summary": "dentist"}}}
	c := f.client(t)
	if err := c.DeleteEvent(t.Context(), "refresh-1", "belka-cal", "evt1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.events["evt1"]; ok {
		t.Fatal("the event is still there")
	}
	if err := c.DeleteEvent(t.Context(), "refresh-1", "belka-cal", "evt1"); err != nil {
		t.Fatalf("deleting a deleted event: %v; want it counted as deleted", err)
	}
}

func TestRenameEventKeepsTheRest(t *testing.T) {
	f := &fakeGoogle{events: map[string]map[string]any{
		"evt1": {"summary": "team sync", "description": "agenda", "end": map[string]any{"dateTime": "2026-12-20T11:00:00Z"}},
	}}
	c := f.client(t)

	found, err := c.RenameEvent(t.Context(), "refresh-1", "belka-cal", "evt1", "✓ team sync")
	if err != nil || !found {
		t.Fatalf("RenameEvent = %v, %v", found, err)
	}
	got := f.events["evt1"]
	if got["summary"] != "✓ team sync" || got["description"] != "agenda" || got["end"] == nil {
		t.Fatalf("event = %v, want only the title changed", got)
	}

	found, err = c.RenameEvent(t.Context(), "refresh-1", "belka-cal", "missing", "✓ x")
	if err != nil || found {
		t.Fatalf("RenameEvent of a missing event = %v, %v; want not found", found, err)
	}
	if len(f.events) != 1 || len(f.inserted) != 0 {
		t.Fatalf("events = %v: RenameEvent created one", f.events)
	}
}

func TestListEvents(t *testing.T) {
	tbilisi, err := time.LoadLocation("Asia/Tbilisi")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeGoogle{remote: []map[string]any{
		{"id": "timed", "summary": "dentist", "start": map[string]any{"dateTime": "2026-12-20T09:30:00+03:00"}},
		{"id": "day", "summary": "trip", "start": map[string]any{"date": "2026-12-21"}},
		{"id": "gone", "status": "cancelled"},
		{
			"id": "declined", "summary": "party", "start": map[string]any{"dateTime": "2026-12-22T19:00:00Z"},
			"attendees": []any{map[string]any{"email": "a@x", "responseStatus": "accepted"}, map[string]any{"self": true, "responseStatus": "declined"}},
		},
		{"id": "untitled", "start": map[string]any{"dateTime": "2026-12-23T08:00:00Z"}},
	}}
	from := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 30)

	events, err := f.client(t).ListEvents(t.Context(), "refresh-1", "primary", from, to, tbilisi)
	if err != nil {
		t.Fatal(err)
	}
	want := []RemoteEvent{
		{ID: "timed", Summary: "dentist", Start: time.Date(2026, 12, 20, 6, 30, 0, 0, time.UTC)},
		{ID: "day", Summary: "trip", Start: time.Date(2026, 12, 21, 0, 0, 0, 0, tbilisi), AllDay: true},
		{ID: "untitled", Start: time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)},
	}
	if len(events) != len(want) {
		t.Fatalf("events = %+v, want %+v", events, want)
	}
	for i, e := range events {
		w := want[i]
		if e.ID != w.ID || e.Summary != w.Summary || !e.Start.Equal(w.Start) || e.AllDay != w.AllDay {
			t.Errorf("event %d = %+v, want %+v", i, e, w)
		}
	}
	if len(f.listQueries) != 3 {
		t.Fatalf("%d list requests, want all 3 pages", len(f.listQueries))
	}
	q := f.listQueries[0]
	if q.Get("singleEvents") != "true" || q.Get("eventTypes") != "default" ||
		q.Get("timeMin") != "2026-12-19T12:00:00Z" || q.Get("timeMax") != "2027-01-18T12:00:00Z" {
		t.Fatalf("query = %v", q)
	}
}

func TestListEventsAccessLost(t *testing.T) {
	now := time.Now()
	gone := &fakeGoogle{calendarGone: true}
	if _, err := gone.client(t).ListEvents(t.Context(), "refresh-1", "belka-cal", now, now.Add(time.Hour), time.UTC); !errors.Is(err, ErrAccessLost) {
		t.Fatalf("deleted calendar: err = %v, want ErrAccessLost", err)
	}
	revoked := &fakeGoogle{}
	if _, err := revoked.client(t).ListEvents(t.Context(), "revoked-token", "belka-cal", now, now.Add(time.Hour), time.UTC); !errors.Is(err, ErrAccessLost) {
		t.Fatalf("revoked token: err = %v, want ErrAccessLost", err)
	}
}

func TestGetEvent(t *testing.T) {
	f := &fakeGoogle{remote: []map[string]any{
		{"id": "moved", "summary": "dentist", "start": map[string]any{"dateTime": "2027-03-01T09:00:00Z"}},
		{"id": "deleted", "status": "cancelled"},
	}}
	c := f.client(t)

	e, found, err := c.GetEvent(t.Context(), "refresh-1", "belka-cal", "moved", time.UTC)
	if err != nil || !found || e.Summary != "dentist" || !e.Start.Equal(time.Date(2027, 3, 1, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("GetEvent = %+v, %v, %v", e, found, err)
	}
	for _, id := range []string{"deleted", "never-existed"} {
		if _, found, err := c.GetEvent(t.Context(), "refresh-1", "belka-cal", id, time.UTC); err != nil || found {
			t.Fatalf("GetEvent(%s) = %v, %v; want not found", id, found, err)
		}
	}
}

func TestPutEventAccessLost(t *testing.T) {
	e := Event{ID: "abcde", Summary: "x", Start: time.Now(), Location: time.UTC}

	gone := &fakeGoogle{events: map[string]map[string]any{}, calendarGone: true}
	if err := gone.client(t).PutEvent(t.Context(), "refresh-1", "belka-cal", e); !errors.Is(err, ErrAccessLost) {
		t.Fatalf("deleted calendar: err = %v, want ErrAccessLost", err)
	}

	revoked := &fakeGoogle{events: map[string]map[string]any{}}
	if err := revoked.client(t).PutEvent(t.Context(), "revoked-token", "belka-cal", e); !errors.Is(err, ErrAccessLost) {
		t.Fatalf("revoked token: err = %v, want ErrAccessLost", err)
	}
}
