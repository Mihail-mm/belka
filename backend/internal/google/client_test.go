package google

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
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
	itemID := uuid.MustParse("0193f1c2-7a4b-7c3d-9e8f-0a1b2c3d4e5f")
	id := EventID(itemID)
	if id != "0193f1c27a4b7c3d9e8f0a1b2c3d4e5f" {
		t.Fatalf("EventID = %q", id)
	}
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
	if got["summary"] != "dentist" ||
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

func TestUpdateEventDoesNotCreate(t *testing.T) {
	f := &fakeGoogle{events: map[string]map[string]any{}}
	found, err := f.client(t).UpdateEvent(t.Context(), "refresh-1", "belka-cal",
		Event{ID: "abcde", Summary: "✓ x", Start: time.Now(), Location: time.UTC})
	if err != nil || found {
		t.Fatalf("UpdateEvent of a missing event = %v, %v; want not found", found, err)
	}
	if len(f.events) != 0 {
		t.Fatalf("events = %v: UpdateEvent created one", f.events)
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
