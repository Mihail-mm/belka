//go:build integration

package gtd

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
)

func TestSetText(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	user, stranger := newUser(t, pool), newUser(t, pool)
	id := capture(t, s, user, "call the bank about the card")

	if err := s.SetText(ctx, user, id, " call the bank ", " the card \n"); err != nil {
		t.Fatal(err)
	}
	if it, err := s.Item(ctx, user, id); err != nil || it.Content != "call the bank" || it.Description != "the card" {
		t.Fatalf("item = %+v, %v", it, err)
	}
	if err := s.SetText(ctx, user, id, "call the bank", ""); err != nil {
		t.Fatal(err)
	}
	if it, _ := s.Item(ctx, user, id); it.Description != "" {
		t.Fatalf("description after clearing = %q", it.Description)
	}
	if err := s.SetText(ctx, user, id, " ", "x"); !errors.Is(err, ErrEmptyContent) {
		t.Fatalf("empty title: err = %v", err)
	}
	if err := s.SetText(ctx, stranger, id, "mine", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another user's item: err = %v", err)
	}
}

func TestSetTextOfCalendarItems(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	user := newUser(t, pool)
	marked := func(itemID uuid.UUID) bool {
		t.Helper()
		var marked bool
		if err := pool.QueryRow(ctx, `SELECT google_push_at IS NOT NULL FROM items WHERE id = $1`, itemID).Scan(&marked); err != nil {
			t.Fatal(err)
		}
		return marked
	}

	calendar := clarified(t, s, user, "dentist", Calendar{DueAt: time.Now().Add(time.Hour)})
	if _, err := pool.Exec(ctx, `UPDATE items SET google_push_at = NULL WHERE id = $1`, calendar); err != nil {
		t.Fatal(err) // as if the worker pushed it
	}
	if err := s.SetText(ctx, user, calendar, "dentist", "bring the X-ray"); err != nil {
		t.Fatal(err)
	}
	if marked(calendar) {
		t.Fatal("a new description alone is marked for a push")
	}
	if err := s.SetText(ctx, user, calendar, "dentist Dr. Nino", "bring the X-ray"); err != nil {
		t.Fatal(err)
	}
	if !marked(calendar) {
		t.Fatal("a new title is not marked for a push")
	}

	var google uuid.UUID
	if err := pool.QueryRow(ctx, `
		INSERT INTO items (id, user_id, list, content, source, due_at, google_event_id, google_calendar, google_synced_at)
		VALUES (gen_random_uuid(), $1, 'calendar', 'team sync', 'google', now(), 'evt1', 'primary', now())
		RETURNING id`, user,
	).Scan(&google); err != nil {
		t.Fatal(err)
	}
	if err := s.SetText(ctx, user, google, "sync", ""); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("main calendar event: err = %v", err)
	}
}

func TestRetitle(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	user := newUser(t, pool)

	cases := []struct{ content, description, title, want string }{
		{"Call the bank. Ask about the card and the loan", "", "Call the bank", "Ask about the card and the loan"},
		{"Call the bank. Ask about the card", "old notes", "Call the bank", "Ask about the card\n\nold notes"},
		{"long text about the trip", "", "Trip", "long text about the trip"},
		{"Trip", "", "Trip", ""},
	}
	for _, c := range cases {
		id := capture(t, s, user, c.content)
		if err := s.SetText(ctx, user, id, c.content, c.description); err != nil {
			t.Fatal(err)
		}
		if err := s.Retitle(ctx, user, id, " "+c.title+" "); err != nil {
			t.Fatal(err)
		}
		it, err := s.Item(ctx, user, id)
		if err != nil || it.Content != c.title || it.Description != c.want {
			t.Errorf("retitle %q to %q: got %q / %q, want description %q (%v)", c.content, c.title, it.Content, it.Description, c.want, err)
		}
	}
	if err := s.Retitle(ctx, newUser(t, pool), capture(t, s, user, "x"), "y"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another user's item: err = %v", err)
	}
}
