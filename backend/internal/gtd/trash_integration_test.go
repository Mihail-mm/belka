//go:build integration

package gtd

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
)

func TestTrash(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	user, stranger := newUser(t, pool), newUser(t, pool)

	older := clarified(t, s, user, "old junk", Trash{})
	newer := clarified(t, s, user, "new junk", Trash{})
	if _, err := pool.Exec(ctx, `UPDATE items SET trashed_at = trashed_at - interval '1 day' WHERE id = $1`, older); err != nil {
		t.Fatal(err)
	}
	kept := capture(t, s, user, "still in the inbox")
	trashed, _, err := s.ListPage(ctx, user, ListTrash, 0, 10)
	if err != nil || !slices.Equal(contents(trashed), []string{"new junk", "old junk"}) || trashed[0].TrashedAt.IsZero() {
		t.Fatalf("trash = %v, %v; want the newest first", contents(trashed), err)
	}

	if err := s.Restore(ctx, stranger, newer); !errors.Is(err, ErrNotInTrash) {
		t.Fatalf("another user's item: err = %v", err)
	}
	if err := s.Restore(ctx, user, kept); !errors.Is(err, ErrNotInTrash) {
		t.Fatalf("an item not in the trash: err = %v", err)
	}
	if err := s.Restore(ctx, user, newer); err != nil {
		t.Fatal(err)
	}
	if it, err := s.Item(ctx, user, newer); err != nil || it.List != ListInbox {
		t.Fatalf("restored item = %+v, %v", it, err)
	}
	// Editing a trashed item does not move it in the trash.
	if err := s.SetText(ctx, user, older, "old junk", "why it went"); err != nil {
		t.Fatal(err)
	}
	clarified(t, s, user, "newest junk", Trash{})
	trashed, _, err = s.ListPage(ctx, user, ListTrash, 0, 10)
	if err != nil || !slices.Equal(contents(trashed), []string{"newest junk", "old junk"}) {
		t.Fatalf("trash after an edit = %v, %v", contents(trashed), err)
	}

	if _, err := s.AddComment(ctx, user, older, "why"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteForever(ctx, stranger, older); !errors.Is(err, ErrNotInTrash) {
		t.Fatalf("another user's item: err = %v", err)
	}
	if err := s.DeleteForever(ctx, user, kept); !errors.Is(err, ErrNotInTrash) {
		t.Fatalf("an item not in the trash: err = %v", err)
	}
	if err := s.DeleteForever(ctx, user, older); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Item(ctx, user, older); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted item: err = %v", err)
	}
}

func TestDeleteForeverWaitsForTheGooglePush(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	user := newUser(t, pool)

	// Trashing a calendar item marks it for a push that deletes its Google event.
	calendar := clarified(t, s, user, "dentist", Calendar{DueAt: time.Now().Add(time.Hour)})
	if err := s.Move(ctx, user, calendar, Trash{}); err != nil {
		t.Fatal(err)
	}
	// Without a Google account nothing is pushed, so nothing is waited for.
	if err := s.DeleteForever(ctx, user, calendar); err != nil {
		t.Fatalf("without Google: err = %v", err)
	}

	other := clarified(t, s, user, "dentist again", Calendar{DueAt: time.Now().Add(time.Hour)})
	if err := s.Move(ctx, user, other, Trash{}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO google_accounts (user_id, refresh_token, calendar_id) VALUES ($1, '\x00', 'cal')`, user,
	); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteForever(ctx, user, other); !errors.Is(err, ErrPushPending) {
		t.Fatalf("event not deleted yet: err = %v", err)
	}
	if _, err := pool.Exec(ctx, // as if the worker deleted the event
		`UPDATE items SET google_push_at = NULL, google_event_id = NULL, google_calendar = NULL WHERE id = $1`, other,
	); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteForever(ctx, user, other); err != nil {
		t.Fatal(err)
	}
}
