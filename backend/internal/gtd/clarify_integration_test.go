//go:build integration

package gtd

import (
	"context"
	"errors"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Mihail-mm/belka/backend/internal/i18n"
	"github.com/Mihail-mm/belka/backend/internal/identity"
	"github.com/Mihail-mm/belka/backend/internal/postgres/postgrestest"
)

// newUser registers a fresh user (with default contexts) and removes it after the test.
func newUser(t *testing.T, pool *pgxpool.Pool) uuid.UUID {
	t.Helper()
	u, err := identity.NewService(pool, &wakes{}).RegisterTelegram(t.Context(), rand.Int64(), i18n.EN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, u.ID) })
	return u.ID
}

func capture(t *testing.T, s *Service, userID uuid.UUID, content string) uuid.UUID {
	t.Helper()
	id, err := s.CaptureText(t.Context(), userID, content)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func firstContext(t *testing.T, s *Service, userID uuid.UUID) uuid.UUID {
	t.Helper()
	contexts, err := s.Contexts(t.Context(), userID)
	if err != nil {
		t.Fatal(err)
	}
	if len(contexts) == 0 {
		t.Fatal("user has no contexts")
	}
	return contexts[0].ID
}

func TestOldestInboxSkipsClarifiedAndCompleted(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	user := newUser(t, pool)

	if _, err := s.OldestInbox(ctx, user); !errors.Is(err, ErrInboxEmpty) {
		t.Fatalf("empty inbox: got %v, want ErrInboxEmpty", err)
	}

	first := capture(t, s, user, "first")
	second := capture(t, s, user, "second")
	third := capture(t, s, user, "third")

	if err := s.Clarify(ctx, user, first, Note{}); err != nil {
		t.Fatal(err)
	}
	if err := s.Clarify(ctx, user, second, DoneNow{}); err != nil {
		t.Fatal(err)
	}

	it, err := s.OldestInbox(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	if it.ID != third {
		t.Fatalf("oldest inbox = %q, want %q", it.Content, "third")
	}
}

func TestClarifyDecisions(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	user := newUser(t, pool)
	homeID := firstContext(t, s, user)
	due := time.Date(2027, 1, 15, 10, 0, 0, 0, time.UTC)

	tests := []struct {
		name     string
		decision Decision
		wantList List
		check    string // extra SQL condition that must hold for the item
	}{
		{"trash", Trash{}, ListTrash, "true"},
		{"note", Note{}, ListNotes, "true"},
		{"someday", Someday{}, ListSomeday, "true"},
		{"done now", DoneNow{}, ListInbox, "completed_at IS NOT NULL"},
		{"next", Next{ContextID: homeID}, ListNext, "context_id IS NOT NULL"},
		{"waiting", Waiting{For: "  Nino  "}, ListWaiting, "waiting_for = 'Nino' AND waiting_since IS NOT NULL"},
		{"calendar", Calendar{DueAt: due, AllDay: false}, ListCalendar, "due_at = '2027-01-15T10:00:00Z' AND NOT due_all_day"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id := capture(t, s, user, tt.name)
			if err := s.Clarify(ctx, user, id, tt.decision); err != nil {
				t.Fatal(err)
			}
			var ok bool
			if err := pool.QueryRow(ctx,
				`SELECT list = $3 AND `+tt.check+` FROM items WHERE id = $1 AND user_id = $2`,
				id, user, string(tt.wantList),
			).Scan(&ok); err != nil {
				t.Fatal(err)
			}
			if !ok {
				t.Fatalf("item after %s: want list %s and %s", tt.name, tt.wantList, tt.check)
			}
		})
	}
}

func TestClarifyProjectMakesItemTheFirstStep(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	user := newUser(t, pool)
	callsID := firstContext(t, s, user)
	id := capture(t, s, user, "Renovate the kitchen")

	err := s.Clarify(ctx, user, id, Project{
		Outcome: "New kitchen installed", Plan: "measure, order, install",
		FirstStep: "Call the designer", FirstContextID: callsID,
	})
	if err != nil {
		t.Fatal(err)
	}

	var title, outcome, plan, list, content string
	if err := pool.QueryRow(ctx, `
		SELECT p.title, p.outcome, p.plan, i.list, i.content
		FROM items i JOIN projects p ON p.id = i.project_id
		WHERE i.id = $1 AND i.user_id = $2`, id, user,
	).Scan(&title, &outcome, &plan, &list, &content); err != nil {
		t.Fatal(err)
	}
	if title != "Renovate the kitchen" || outcome != "New kitchen installed" || plan != "measure, order, install" {
		t.Errorf("project = (%q, %q, %q)", title, outcome, plan)
	}
	if list != "next" || content != "Call the designer" {
		t.Errorf("first step = (%s, %q), want (next, %q)", list, content, "Call the designer")
	}
}

func TestClarifyTwiceFails(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	user := newUser(t, pool)
	id := capture(t, s, user, "x")

	if err := s.Clarify(t.Context(), user, id, Note{}); err != nil {
		t.Fatal(err)
	}
	if err := s.Clarify(t.Context(), user, id, Trash{}); !errors.Is(err, ErrNotInInbox) {
		t.Fatalf("second clarify: got %v, want ErrNotInInbox", err)
	}
}

func TestClarifyRejectsOtherUsersItemAndContext(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	alice, bob := newUser(t, pool), newUser(t, pool)
	alicesItem := capture(t, s, alice, "alice's")
	bobsContext := firstContext(t, s, bob)

	if err := s.Clarify(ctx, bob, alicesItem, Trash{}); !errors.Is(err, ErrNotInInbox) {
		t.Fatalf("bob clarifies alice's item: got %v, want ErrNotInInbox", err)
	}
	if err := s.Clarify(ctx, alice, alicesItem, Next{ContextID: bobsContext}); !errors.Is(err, ErrContextNotFound) {
		t.Fatalf("alice used bob's context: got %v, want ErrContextNotFound", err)
	}
}

// A context deleted after it was offered: nothing changes, so the user can choose again.
func TestClarifyToDeletedContext(t *testing.T) {
	pool := postgrestest.Open(t)
	s := NewService(pool, &wakes{})
	ctx := t.Context()
	user := newUser(t, pool)
	garden, err := s.AddContext(ctx, user, "Garden")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteContext(ctx, user, garden.ID); err != nil {
		t.Fatal(err)
	}
	id := capture(t, s, user, "dig the beds")

	for _, d := range []Decision{
		Next{ContextID: garden.ID},
		Project{Outcome: "garden planted", FirstStep: "dig the beds", FirstContextID: garden.ID},
	} {
		if err := s.Clarify(ctx, user, id, d); !errors.Is(err, ErrContextNotFound) {
			t.Errorf("%T: got %v, want ErrContextNotFound", d, err)
		}
	}
	if it, err := s.OldestInbox(ctx, user); err != nil || it.ID != id {
		t.Fatalf("inbox = %+v, %v; want the item still there", it, err)
	}
	var projects int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM projects WHERE user_id = $1`, user).Scan(&projects); err != nil {
		t.Fatal(err)
	}
	if projects != 0 {
		t.Fatalf("projects = %d, want 0: the failed clarify must not leave one", projects)
	}
}
